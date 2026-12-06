package worker

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/viethung213/gym-companion/internal/gamification/application/service"
)

type DueStreaks interface {
	Due(context.Context, string, time.Time, int) ([]string, error)
	RetryClosingAfter(context.Context, string, time.Time) error
}

const (
	streakActivityPollInterval = 5 * time.Second
	streakClosingPollInterval  = time.Minute
	streakInboxPruneInterval   = time.Hour
	streakInboxRetention       = 14 * 24 * time.Hour
)

type StreakWorker struct {
	inbox       service.ActivityInbox
	coordinator *service.ActivityIngestionCoordinator
	due         DueStreaks
	days        *service.StreakDays
	wake        chan struct{}
	lastPruned  time.Time
}

func NewStreakWorker(
	inbox service.ActivityInbox, coordinator *service.ActivityIngestionCoordinator,
	due DueStreaks, days *service.StreakDays,
) *StreakWorker {
	return &StreakWorker{
		inbox:       inbox,
		coordinator: coordinator,
		due:         due,
		days:        days,
		wake:        make(chan struct{}, 1),
	}
}

// NotifyActivity wakes the activity loop immediately after a new inbox item is persisted.
func (w *StreakWorker) NotifyActivity() {
	if w == nil {
		return
	}
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (w *StreakWorker) Start(ctx context.Context) {
	var running sync.WaitGroup
	running.Go(func() { pollStreakWork(ctx, "activity", streakActivityPollInterval, w.wake, w.processActivity) })
	pollStreakWork(ctx, "closing", streakClosingPollInterval, nil, w.processClosing)
	running.Wait()
}

func pollStreakWork(
	ctx context.Context, name string, interval time.Duration, wake <-chan struct{}, process func(context.Context, time.Time),
) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		func() {
			defer func() {
				if r := recover(); r != nil {
					slog.ErrorContext(ctx, "recovered panic in streak worker", "loop", name, "panic", r)
				}
			}()
			process(ctx, time.Now().UTC())
		}()
		select {
		case <-ctx.Done():
			return
		case <-wake:
		case <-ticker.C:
		}
	}
}

func (w *StreakWorker) processActivity(ctx context.Context, now time.Time) {
	if now.Sub(w.lastPruned) >= streakInboxPruneInterval {
		if err := w.inbox.PruneProcessed(ctx, now.Add(-streakInboxRetention)); err != nil {
			slog.WarnContext(ctx, "prune processed streak activities", "error", err)
		} else {
			w.lastPruned = now
		}
	}
	jobs, err := w.inbox.Pending(ctx, now, 100)
	if err != nil {
		slog.ErrorContext(ctx, "read pending streak activity", "error", err)
		return
	}
	for _, job := range jobs {
		if ctx.Err() != nil {
			return
		}
		if err := w.coordinator.IngestPending(ctx, w.inbox, job); err != nil {
			if recoverErr := service.RecoverStreakActivities(ctx, w.inbox, err); recoverErr != nil {
				slog.ErrorContext(ctx, "queue streak activity from source", "error", recoverErr)
			}
			if errors.Is(err, service.ErrStreakDayPending) {
				if retryErr := w.inbox.RetryAfter(ctx, job.ID, now.Add(3*time.Second)); retryErr != nil {
					slog.ErrorContext(ctx, "schedule queued activity retry", "event_id", job.ID, "error", retryErr)
				}
				continue
			}
			slog.ErrorContext(ctx, "apply queued streak activity", "event_id", job.ID, "error", err)
			if failErr := w.inbox.RecordFailure(ctx, job.ID, now.Add(time.Minute), err.Error()); failErr != nil {
				slog.ErrorContext(ctx, "record queued activity failure", "event_id", job.ID, "error", failErr)
			}
		}
	}
}

func (w *StreakWorker) processClosing(ctx context.Context, now time.Time) {
	before := now.Add(-service.DayCloseGrace).AddDate(0, 0, -1).Format(time.DateOnly)
	ids, err := w.due.Due(ctx, before, now, 100)
	if err != nil {
		slog.ErrorContext(ctx, "read due streak days", "error", err)
		return
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		if err := w.days.Close(ctx, id, now); err != nil {
			if recoverErr := service.RecoverStreakActivities(ctx, w.inbox, err); recoverErr != nil {
				slog.ErrorContext(ctx, "queue streak activity from source", "error", recoverErr)
			} else if errors.Is(err, service.ErrStreakDayPending) {
				w.NotifyActivity()
			}
			if !errors.Is(err, service.ErrStreakDayPending) {
				slog.ErrorContext(ctx, "close streak day", "user_id", id, "error", err)
			}
			if err := w.due.RetryClosingAfter(ctx, id, now.Add(time.Minute)); err != nil {
				slog.ErrorContext(ctx, "schedule streak day retry", "user_id", id, "error", err)
			}
		}
	}
}
