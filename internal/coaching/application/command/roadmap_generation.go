package command

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	domainevent "github.com/viethung213/gym-companion/internal/coaching/domain/event"
	"github.com/viethung213/gym-companion/internal/coaching/domain/generation"
	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
	"github.com/viethung213/gym-companion/internal/shared/i18n"
)

// profileChangeReason marks a profile change that waits on a roadmap generated meanwhile.
const profileChangeReason = "profile_updated"

// StartRoadmapGenerationCommand asks for a roadmap to be generated in the background.
type StartRoadmapGenerationCommand struct {
	UserID        string
	Trigger       generation.Trigger
	SourceEventID string // the event that asked; empty when the athlete did
}

// StartRoadmapGenerationHandler queues a generation; it never calls the model.
type StartRoadmapGenerationHandler struct {
	queue    port.GenerationQueue
	repo     port.RoadmapRepository
	profiles port.UserProfileReader
	clock    port.Clock
}

// NewStartRoadmapGenerationHandler wires the handler.
func NewStartRoadmapGenerationHandler(
	queue port.GenerationQueue, repo port.RoadmapRepository, profiles port.UserProfileReader, clock port.Clock,
) *StartRoadmapGenerationHandler {
	return &StartRoadmapGenerationHandler{queue: queue, repo: repo, profiles: profiles, clock: clock}
}

// Handle returns generation.ErrProfileIncomplete (naming what is missing),
// roadmap.ErrActiveRoadmapExists, generation.ErrDuplicateEvent, or the queued
// (or already unfinished) generation.
//
//nolint:gocritic // command passed by value like the other command handlers
func (h *StartRoadmapGenerationHandler) Handle(ctx context.Context, cmd StartRoadmapGenerationCommand) (generation.Generation, error) {
	if cmd.UserID == "" {
		return generation.Generation{}, errors.New("user_id is required")
	}
	profile, err := h.profiles.GetProfile(ctx, cmd.UserID)
	if errors.Is(err, port.ErrProfileNotFound) {
		return generation.Generation{}, fmt.Errorf("%w: no profile yet", generation.ErrProfileIncomplete)
	}
	if err != nil {
		return generation.Generation{}, fmt.Errorf("read profile: %w", err)
	}
	if len(profile.MissingFields) > 0 {
		return generation.Generation{}, fmt.Errorf("%w: missing %s",
			generation.ErrProfileIncomplete, strings.Join(profile.MissingFields, ","))
	}
	active, err := h.repo.FindActiveByUser(ctx, cmd.UserID)
	if err != nil && !errors.Is(err, roadmap.ErrRoadmapNotFound) {
		return generation.Generation{}, fmt.Errorf("check active roadmap: %w", err)
	}
	if active != nil {
		return generation.Generation{}, roadmap.ErrActiveRoadmapExists
	}
	return h.queue.Enqueue(ctx, cmd.UserID, cmd.Trigger, cmd.SourceEventID, h.clock.Now())
}

// CancelRoadmapGenerationHandler cancels the athlete's queued or running generation.
type CancelRoadmapGenerationHandler struct {
	queue port.GenerationQueue
	clock port.Clock
}

// NewCancelRoadmapGenerationHandler wires the handler.
func NewCancelRoadmapGenerationHandler(queue port.GenerationQueue, clock port.Clock) *CancelRoadmapGenerationHandler {
	return &CancelRoadmapGenerationHandler{queue: queue, clock: clock}
}

// Handle returns the generation as it now stands; one already finished is
// returned unchanged, one the athlete does not own is generation.ErrNotFound.
func (h *CancelRoadmapGenerationHandler) Handle(ctx context.Context, userID, id string) (generation.Generation, error) {
	if _, err := h.queue.Cancel(ctx, id, userID, h.clock.Now()); err != nil {
		return generation.Generation{}, err
	}
	g, err := h.queue.Get(ctx, id)
	if err != nil {
		return generation.Generation{}, err
	}
	if g == nil || g.UserID != userID {
		return generation.Generation{}, generation.ErrNotFound
	}
	return *g, nil
}

// roadmapDrafter plans a vetted roadmap without saving it (InitiateRoadmapHandler.Draft).
type roadmapDrafter interface {
	Draft(ctx context.Context, userID string) (*roadmap.Roadmap, error)
}

// RunRoadmapGenerationHandler runs one claimed generation to its end.
type RunRoadmapGenerationHandler struct {
	tx       port.TransactionManager
	queue    port.GenerationQueue
	repo     port.RoadmapRepository
	drafts   roadmapDrafter
	profiles port.UserProfileReader
	outbox   port.OutboxWriter
	clock    port.Clock
	// retryable reports a model error worth another run later (rate limit, overload).
	retryable func(error) bool
	// jitter returns a value in [-1, 1] that spreads retries.
	jitter func() float64
}

// NewRunRoadmapGenerationHandler wires the handler.
func NewRunRoadmapGenerationHandler(
	tx port.TransactionManager,
	queue port.GenerationQueue,
	repo port.RoadmapRepository,
	drafts roadmapDrafter,
	profiles port.UserProfileReader,
	outbox port.OutboxWriter,
	clock port.Clock,
	retryable func(error) bool,
	jitter func() float64,
) *RunRoadmapGenerationHandler {
	return &RunRoadmapGenerationHandler{
		tx: tx, queue: queue, repo: repo, drafts: drafts, profiles: profiles, outbox: outbox, clock: clock,
		retryable: retryable, jitter: jitter,
	}
}

// Handle runs a RUNNING generation. ctx bounds the model call (the dispatcher
// cancels it when the athlete cancels); state is written regardless, and every
// write applies only while the generation is still RUNNING, so a cancelled
// generation keeps neither its roadmap nor an event.
//
//nolint:gocritic // the claimed generation is a snapshot passed by value
func (h *RunRoadmapGenerationHandler) Handle(ctx context.Context, job generation.Generation) {
	store := context.WithoutCancel(ctx)

	profile, err := h.profiles.GetProfile(ctx, job.UserID)
	if err != nil && !errors.Is(err, port.ErrProfileNotFound) {
		h.retryOrFail(store, &job, fmt.Errorf("read profile: %w", err), true)
		return
	}
	if err != nil || len(profile.MissingFields) > 0 {
		// The profile changed while the generation waited in the queue.
		h.fail(store, &job, generation.ReasonProfileIncomplete)
		return
	}

	userLocale := i18n.ResolveForUser(ctx, profile.PreferredLocale)
	store = i18n.WithLocale(store, userLocale)
	draftCtx, cancel := context.WithTimeout(i18n.WithLocale(ctx, userLocale), initiateTimeout)
	defer cancel()
	draft, err := h.drafts.Draft(draftCtx, job.UserID)
	switch {
	case err != nil && errors.Is(ctx.Err(), context.Canceled):
		// The athlete cancelled it: the generation is already CANCELLED.
		slog.InfoContext(store, "Roadmap generation stopped: cancelled", slog.String("generation_id", job.ID))
	case errors.Is(err, roadmap.ErrActiveRoadmapExists):
		h.adoptActive(store, &job)
	case err != nil:
		h.retryOrFail(store, &job, err, h.retryable != nil && h.retryable(err))
	default:
		if h.restartForProfileChange(store, &job) {
			return
		}
		h.save(store, &job, draft)
	}
}

// restartForProfileChange throws away a draft planned from a profile that
// changed during the run and queues the generation again, so the athlete only
// ever sees a plan of the current profile. At the attempt cap it keeps the
// draft: save then marks the roadmap for regeneration instead.
func (h *RunRoadmapGenerationHandler) restartForProfileChange(ctx context.Context, job *generation.Generation) bool {
	if job.Attempts >= generation.MaxAttempts {
		return false
	}
	restarted, err := h.queue.RestartForProfileChange(ctx, job.ID, h.clock.Now())
	if err != nil {
		// Saving still records the change on the roadmap: nothing is lost.
		slog.ErrorContext(ctx, "Restarting a roadmap generation for a profile change failed",
			slog.String("generation_id", job.ID), slog.Any("error", err))
		return false
	}
	if restarted {
		slog.InfoContext(ctx, "Roadmap generation restarted: the profile changed while it ran",
			slog.String("generation_id", job.ID), slog.Int("attempts", job.Attempts))
	}
	return restarted
}

// errDiscarded rolls back a save whose generation is no longer RUNNING.
var errDiscarded = errors.New("generation no longer running")

func (h *RunRoadmapGenerationHandler) save(ctx context.Context, job *generation.Generation, draft *roadmap.Roadmap) {
	err := h.tx.WithTransaction(ctx, func(txCtx context.Context) error {
		now := h.clock.Now()
		pending, ok, err := h.queue.Succeed(txCtx, job.ID, draft.ID(), now)
		if err != nil {
			return err
		}
		if !ok {
			return errDiscarded
		}
		if pending {
			// Saved with the roadmap: the lifecycle worker regenerates it even if
			// this process stops right after the commit.
			draft.MarkRegenerationDue(now, profileChangeReason)
		}
		if err := h.repo.Save(txCtx, draft); err != nil {
			return err
		}
		return h.outbox.Enqueue(txCtx, draft.UserID(), &domainevent.RoadmapInitiated{
			RoadmapID: draft.ID(), UserID: draft.UserID(), InitiatedAt: draft.Info().CreatedAt, GenerationID: job.ID,
		})
	})
	switch {
	case errors.Is(err, errDiscarded):
		slog.InfoContext(ctx, "Roadmap generation discarded: no longer running", slog.String("generation_id", job.ID))
	case errors.Is(err, roadmap.ErrActiveRoadmapExists):
		h.adoptActive(ctx, job)
	case err != nil:
		slog.ErrorContext(ctx, "Saving a generated roadmap failed", slog.String("generation_id", job.ID), slog.Any("error", err))
		h.fail(ctx, job, generation.ReasonGenerationFailed)
	}
}

// adoptActive settles a generation whose athlete got a roadmap meanwhile (a
// block rollover, another instance): the active roadmap is its result.
func (h *RunRoadmapGenerationHandler) adoptActive(ctx context.Context, job *generation.Generation) {
	err := h.tx.WithTransaction(ctx, func(txCtx context.Context) error {
		active, err := h.repo.FindActiveByUser(txCtx, job.UserID)
		if err != nil {
			return fmt.Errorf("find active roadmap: %w", err)
		}
		now := h.clock.Now()
		pending, ok, err := h.queue.Succeed(txCtx, job.ID, active.ID(), now)
		if err != nil || !ok || !pending {
			return err
		}
		active.MarkRegenerationDue(now, profileChangeReason)
		return h.repo.Save(txCtx, active)
	})
	if err != nil {
		slog.ErrorContext(ctx, "Settling a generation on the active roadmap failed",
			slog.String("generation_id", job.ID), slog.Any("error", err))
		h.fail(ctx, job, generation.ReasonGenerationFailed)
	}
}

func (h *RunRoadmapGenerationHandler) retryOrFail(ctx context.Context, job *generation.Generation, cause error, retryable bool) {
	if retryable && job.Attempts < generation.MaxAttempts {
		jitter := 0.0
		if h.jitter != nil {
			jitter = h.jitter()
		}
		at := h.clock.Now().Add(generation.RetryDelay(job.Attempts, jitter))
		if _, err := h.queue.Requeue(ctx, job.ID, at, generation.ReasonRateLimited); err != nil {
			slog.ErrorContext(ctx, "Requeueing a roadmap generation failed", slog.String("generation_id", job.ID), slog.Any("error", err))
		}
		slog.WarnContext(ctx, "Roadmap generation rate limited; requeued",
			slog.String("generation_id", job.ID), slog.Int("attempts", job.Attempts), slog.Time("next_run_at", at),
			slog.Bool("rate_limited", true), slog.Any("error", cause))
		return
	}
	reason := generation.ReasonGenerationFailed
	switch {
	case retryable:
		reason = generation.ReasonRateLimited
	case errors.Is(cause, context.DeadlineExceeded):
		reason = generation.ReasonTimedOut
	}
	slog.ErrorContext(ctx, "Roadmap generation failed", slog.String("generation_id", job.ID), slog.Any("error", cause))
	h.fail(ctx, job, reason)
}

// fail ends the generation and announces it, both only while it is RUNNING.
func (h *RunRoadmapGenerationHandler) fail(ctx context.Context, job *generation.Generation, reason string) {
	err := h.tx.WithTransaction(ctx, func(txCtx context.Context) error {
		now := h.clock.Now()
		ok, err := h.queue.Fail(txCtx, job.ID, reason, now)
		if err != nil || !ok {
			return err
		}
		return h.outbox.Enqueue(txCtx, job.UserID, failedEvent(job, reason, now))
	})
	if err != nil {
		slog.ErrorContext(ctx, "Recording a failed roadmap generation failed",
			slog.String("generation_id", job.ID), slog.Any("error", err))
	}
}

// ExpireStale fails the generations a dead process left RUNNING and announces them.
func (h *RunRoadmapGenerationHandler) ExpireStale(ctx context.Context) error {
	return h.tx.WithTransaction(ctx, func(txCtx context.Context) error {
		now := h.clock.Now()
		stale, err := h.queue.FailStale(txCtx, now.Add(-generation.StaleAfter), now)
		if err != nil {
			return err
		}
		for i := range stale {
			if err := h.outbox.Enqueue(txCtx, stale[i].UserID, failedEvent(&stale[i], generation.ReasonTimedOut, now)); err != nil {
				return err
			}
		}
		return nil
	})
}

func failedEvent(job *generation.Generation, reason string, at time.Time) *domainevent.RoadmapGenerationFailed {
	return &domainevent.RoadmapGenerationFailed{GenerationID: job.ID, UserID: job.UserID, Reason: reason, FailedAt: at}
}
