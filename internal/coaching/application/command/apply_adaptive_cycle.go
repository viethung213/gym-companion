package command

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	domainevent "github.com/viethung213/gym-companion/internal/coaching/domain/event"
	"github.com/viethung213/gym-companion/internal/coaching/domain/guardrail"
	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
	"github.com/viethung213/gym-companion/internal/coaching/domain/service"
)

// ApplyAdaptiveCycleCommand triggers UC-04.1 (BR-AC-04) evaluation.
type ApplyAdaptiveCycleCommand struct {
	UserID  string
	Metrics []service.WeeklyMetrics
	// ReviewedWeekIDs are the weeks this adaptation answers. They are stamped
	// reviewed in the same save as the rewrite, and if one already is (another
	// run adapted to it), nothing is applied again.
	ReviewedWeekIDs []string
}

// ApplyAdaptiveCycleResult echoes the decision applied.
type ApplyAdaptiveCycleResult struct {
	Decision service.AdaptationDecision
	Roadmap  *roadmap.Roadmap
	// AlreadyApplied is set when the weeks were reviewed by another run.
	AlreadyApplied bool
}

// ApplyAdaptiveCycleHandler orchestrates BR-AC-04 Trigger A.
type ApplyAdaptiveCycleHandler struct {
	tx       port.TransactionManager
	repo     port.RoadmapRepository
	agent    port.CoachAgent
	guard    *guardrail.Engine
	profiles port.UserProfileReader
	outbox   port.OutboxWriter
	clock    port.Clock
	engine   *service.AdaptiveCoachEngine
	// catalog gives each exercise's equipment (its load step); records bound
	// a progressed load to 30% above the athlete's record (BR-AC-02). A nil
	// records lookup progresses without that bound; the guardrail still holds.
	catalog port.ExerciseCatalogReader
	records guardrail.PRLookup
}

// NewApplyAdaptiveCycleHandler wires the handler.
func NewApplyAdaptiveCycleHandler(
	tx port.TransactionManager,
	repo port.RoadmapRepository,
	agent port.CoachAgent,
	guard *guardrail.Engine,
	profiles port.UserProfileReader,
	outbox port.OutboxWriter,
	clock port.Clock,
	engine *service.AdaptiveCoachEngine,
	catalog port.ExerciseCatalogReader,
	records guardrail.PRLookup,
) *ApplyAdaptiveCycleHandler {
	if engine == nil {
		engine = service.NewAdaptiveCoachEngine()
	}

	return &ApplyAdaptiveCycleHandler{
		tx:       tx,
		repo:     repo,
		agent:    agent,
		guard:    guard,
		profiles: profiles,
		outbox:   outbox,
		clock:    clock,
		engine:   engine,
		catalog:  catalog,
		records:  records,
	}
}

// Handle evaluates BR-AC-04 and applies the result via CoachAgent.Adapt.
func (h *ApplyAdaptiveCycleHandler) Handle(ctx context.Context, cmd ApplyAdaptiveCycleCommand) (*ApplyAdaptiveCycleResult, error) {
	if cmd.UserID == "" {
		return nil, errors.New("user_id required")
	}

	decision := h.engine.EvaluateTriggerA(cmd.Metrics)

	if decision.Kind == service.AdaptationNoOp {
		return &ApplyAdaptiveCycleResult{Decision: decision}, nil
	}

	rm, err := h.repo.FindActiveByUser(ctx, cmd.UserID)
	if err != nil {
		return nil, err
	}

	// Read the schedule in the athlete's current zone, as the agent does.
	profile, err := h.profiles.GetProfile(ctx, cmd.UserID)
	if err != nil {
		return nil, fmt.Errorf("load profile for adaptive cycle: %w", err)
	}
	rm.SetTimezone(profile.Zone().String())

	// Checked before the model is paid for, and again after it answers.
	if anyReviewed(rm, cmd.ReviewedWeekIDs) {
		return &ApplyAdaptiveCycleResult{Decision: decision, Roadmap: rm, AlreadyApplied: true}, nil
	}

	// Same set the agent revises (adk pendingNode): PENDING sessions not yet started.
	now := h.clock.Now()
	upcoming := rm.UpcomingPendingSessions(now)
	if len(upcoming) == 0 {
		return &ApplyAdaptiveCycleResult{Decision: decision, Roadmap: rm}, nil
	}

	var anyChanged bool
	switch decision.Kind {
	case service.AdaptationIncreaseLoad:
		linesBefore := make(map[string][]roadmap.PrescribedExercise, len(upcoming))
		for _, s := range upcoming {
			linesBefore[s.ID()] = append([]roadmap.PrescribedExercise(nil), s.Info().Prescription.MainExercises...)
		}
		progressed, progressErr := h.progress(ctx, rm, &profile, linesBefore, now)
		if progressErr != nil {
			return nil, progressErr
		}
		anyChanged = len(progressed) > 0
	case service.AdaptationTriggerDeload:
		eased, deloadErr := h.deloadNextWeek(ctx, rm, decision.Params, now)
		if deloadErr != nil {
			return nil, deloadErr
		}
		anyChanged = len(eased) > 0
	default:
		// ExpressFormat needs model judgment to decide which exercises to keep in 30 minutes.
		drafts, adaptErr := h.agent.Adapt(ctx, cmd.UserID, &decision)
		if adaptErr != nil {
			return nil, fmt.Errorf("agent adapt: %w", adaptErr)
		}

		if rm, err = reloadForRewrite(ctx, h.repo, rm, profile.Zone().String()); err != nil {
			return nil, err
		}
		if anyReviewed(rm, cmd.ReviewedWeekIDs) {
			return &ApplyAdaptiveCycleResult{Decision: decision, Roadmap: rm, AlreadyApplied: true}, nil
		}

		// Generation takes a while; sessions that started meanwhile are left alone.
		now = h.clock.Now()
		pending := rm.UpcomingPendingSessions(now)

		// An adaptation only rewrites prescriptions; it never moves a session.
		aligned, ok := alignDrafts(pending, dropFinished(upcoming, pending, drafts))
		if !ok {
			return nil, fmt.Errorf("agent moved sessions instead of adapting the %d pending ones", len(pending))
		}
		applied, rewriteErr := rewriteInPlace(pending, aligned, now)
		if rewriteErr != nil {
			return nil, rewriteErr
		}
		if applied == 0 {
			return nil, fmt.Errorf("no session was adapted out of %d pending", len(pending))
		}
		anyChanged = true
	}

	deloadFit, fitErr := rm.FitDeloadVolume(now)
	if fitErr != nil {
		return nil, fitErr
	}
	if deloadFit {
		slog.InfoContext(ctx, "DELOAD week trimmed to BR-AC-11 allowance", slog.String("roadmap_id", rm.ID()))
		anyChanged = true
	}
	clamped, clampErr := h.clampUpcomingLoads(ctx, rm, now)
	if clampErr != nil {
		return nil, clampErr
	}
	if len(clamped) > 0 {
		anyChanged = true
	}

	injuries := profile.Athlete().Injuries
	if result := h.guard.Check(ctx, rm, injuries, now); result.Status != guardrail.StatusApproved {
		return nil, fmt.Errorf("guardrail rejected adaptive cycle: %+v", result.Violations)
	}

	err = h.tx.WithTransaction(ctx, func(txCtx context.Context) error {
		if anyChanged {
			rm.Touch(now)
		}
		for _, id := range cmd.ReviewedWeekIDs {
			if markErr := rm.MarkReviewed(id, now); markErr != nil {
				return markErr
			}
		}

		if saveErr := h.repo.Save(txCtx, rm); saveErr != nil {
			return saveErr
		}

		if !anyChanged {
			return nil
		}

		evt := &domainevent.RoadmapAdjusted{
			RoadmapID: rm.ID(),

			UserID: rm.UserID(),

			Reason: "adaptive_cycle:" + decision.Reason,

			AdjustedAt: now,
		}

		return h.outbox.Enqueue(txCtx, rm.UserID(), evt)
	})

	if err != nil {
		return nil, err
	}

	return &ApplyAdaptiveCycleResult{Decision: decision, Roadmap: rm}, nil
}

// anyReviewed reports whether one of the weeks is already stamped reviewed.
func anyReviewed(rm *roadmap.Roadmap, weekIDs []string) bool {
	for _, w := range rm.Weeks() {
		if w.Reviewed() && slices.Contains(weekIDs, w.ID()) {
			return true
		}
	}
	return false
}

// deloadNextWeek applies BR-AC-04 case 2 deterministically to the next upcoming
// non-DELOAD week using the shared comeback ease rules (-30% sets, -10% weight
// snapped down to load step, RPE to phase floor without raising injury caps).
func (h *ApplyAdaptiveCycleHandler) deloadNextWeek(
	ctx context.Context, rm *roadmap.Roadmap, params service.AdaptationParams, now time.Time,
) ([]string, error) {
	setRatio := 1 + params.VolumePctChange
	if setRatio <= 0 || setRatio >= 1 {
		setRatio = roadmap.ComebackSetRatio
	}
	weightRatio := 1 + params.WeightPctChange
	if weightRatio <= 0 || weightRatio >= 1 {
		weightRatio = roadmap.ComebackWeightRatio
	}

	loadSteps := h.lookupLoadSteps(ctx, rm.UpcomingPendingSessions(now))
	eased, err := rm.DeloadNextWeek(setRatio, weightRatio, loadSteps, now)
	if err != nil {
		return nil, err
	}
	if len(eased) > 0 {
		slog.InfoContext(ctx, "Deload applied to next week (BR-AC-04)",
			slog.String("roadmap_id", rm.ID()), slog.Int("sessions", len(eased)))
	}
	return eased, nil
}

// clampUpcomingLoads ensures every upcoming PENDING session (including DELOAD,
// already-eased, and injury-limited lines) sits within the athlete's BR-AC-02
// record ceiling (+30% over PR) before the guardrail runs.
func (h *ApplyAdaptiveCycleHandler) clampUpcomingLoads(
	ctx context.Context, rm *roadmap.Roadmap, now time.Time,
) ([]string, error) {
	if h.records == nil {
		return nil, nil
	}
	records := h.records(ctx, rm.UserID())
	if len(records) == 0 {
		return nil, nil
	}

	overload := service.NewOverloadValidator()
	ceilings := make(map[string]float32, len(records))
	for id, pr := range records {
		if pr > 0 {
			ceilings[id] = float32(overload.Ceiling(pr))
		}
	}
	if len(ceilings) == 0 {
		return nil, nil
	}

	loadSteps := h.lookupLoadSteps(ctx, rm.UpcomingPendingSessions(now))
	clamped, err := rm.ClampUpcomingLoads(ceilings, loadSteps, now)
	if err != nil {
		return nil, err
	}
	if len(clamped) > 0 {
		slog.InfoContext(ctx, "Upcoming loads clamped to BR-AC-02 record ceiling",
			slog.String("roadmap_id", rm.ID()), slog.Int("sessions", len(clamped)))
	}
	return clamped, nil
}

func (h *ApplyAdaptiveCycleHandler) lookupLoadSteps(ctx context.Context, sessions []*roadmap.SessionPlan) map[string]float32 {
	steps := make(map[string]float32)
	if h.catalog == nil {
		return steps
	}
	for _, s := range sessions {
		for _, ex := range s.Info().Prescription.MainExercises {
			if _, seen := steps[ex.ExerciseID]; seen {
				continue
			}
			item, err := h.catalog.GetByID(ctx, ex.ExerciseID)
			if err != nil {
				steps[ex.ExerciseID] = 0
				continue
			}
			steps[ex.ExerciseID] = roadmap.LoadStep(item.Equipment)
		}
	}
	return steps
}

// progress applies progressive overload (BR-AC-04 case 1) deterministically:
// double progression in the rep band of each line's prescribed reps, one real
// load step at the top of it, never past 30% above the athlete's record, nor
// past UnrecordedLoadFactor x bodyweight without a record. An exercise the
// catalog cannot describe, or that an injury limits, keeps its numbers.
func (h *ApplyAdaptiveCycleHandler) progress(
	ctx context.Context, rm *roadmap.Roadmap, profile *port.Profile,
	linesBefore map[string][]roadmap.PrescribedExercise, now time.Time,
) ([]string, error) {
	var records map[string]float64
	if h.records != nil {
		records = h.records(ctx, rm.UserID())
	}
	// A failed read (nil, unlike an athlete with no record) leaves no ceiling
	// to check a load step against, and the guardrail's own read may succeed
	// and refuse the step: hold the loads, progress reps only.
	loadsHeld := h.records != nil && records == nil
	injuries := profile.Athlete().Injuries
	ceiling := service.NewOverloadValidator()

	rules := make(map[string]roadmap.LineProgression)
	for _, lines := range linesBefore {
		for i := range lines {
			id := lines[i].ExerciseID
			if _, seen := rules[id]; seen {
				continue
			}
			ex, err := h.catalog.GetByID(ctx, id)
			if err != nil {
				slog.WarnContext(ctx, "Exercise not progressed: catalog lookup failed",
					slog.String("exercise_id", id), slog.Any("error", err))
				continue
			}
			traits := ex.Traits()
			if v := service.EvaluateInjuries(&traits, injuries); v.Excluded || v.MaxRPE > 0 {
				continue // an injury limits it: hold the load
			}
			rule := roadmap.LineProgression{LoadStep: roadmap.LoadStep(ex.Equipment)}
			if loadsHeld {
				rule.LoadStep = 0
			}
			switch record := records[id]; {
			case record > 0:
				rule.CeilingKg = float32(ceiling.Ceiling(record))
			case profile.WeightKg > 0: // no record: the bound generation uses
				rule.CeilingKg = float32(profile.WeightKg * roadmap.UnrecordedLoadFactor)
			}
			rules[id] = rule
		}
	}

	changed, err := rm.ProgressUpcoming(linesBefore, rules, now)
	if err != nil {
		return nil, err
	}
	slog.InfoContext(ctx, "Progressive overload applied (BR-AC-04)",
		slog.String("roadmap_id", rm.ID()), slog.Int("sessions", len(changed)))
	return changed, nil
}
