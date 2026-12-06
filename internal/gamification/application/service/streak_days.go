package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/gamification/application/command"
	"github.com/viethung213/gym-companion/internal/gamification/application/port"
	"github.com/viethung213/gym-companion/internal/gamification/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/gamification/domain/entity"
	"github.com/viethung213/gym-companion/internal/gamification/domain/repository"
)

const DayCloseGrace = 2 * time.Minute

var ErrStreakDayPending = errors.New("previous streak day is awaiting activity")

type StreakDaySource interface {
	Activities(ctx context.Context, userID string, start, end time.Time) ([]PendingActivity, error)
}

type StreakResolution struct {
	Previous int32
	Freeze   *FreezeCredit
}

type StreakResolutions interface {
	FindUncorrected(context.Context, string, string) (*StreakResolution, error)
	SaveResolution(context.Context, string, string, StreakResolution) error
	Timeline(context.Context, string, string) ([]aggregate.StreakDay, error)
	UpdateCheckpoints(context.Context, string, []aggregate.StreakDayCount) error
	AssignFreeze(context.Context, string, string, FreezeCredit) error
	MarkCorrected(context.Context, string, string, time.Time) error
}

type FreezeInventory interface {
	ConsumeFreeze(context.Context, string, time.Time) (*FreezeCredit, error)
	RestoreFreeze(context.Context, string, string, FreezeCredit, time.Time) error
}

type StreakDays struct {
	streaks     repository.UserStreakRepository
	tx          port.TransactionManager
	outbox      port.OutboxWriter
	shop        FreezeInventory
	source      StreakDaySource
	resolutions StreakResolutions
}

func NewStreakDays(
	streaks repository.UserStreakRepository,
	tx port.TransactionManager,
	outbox port.OutboxWriter,
	shop FreezeInventory,
	source StreakDaySource,
	resolutions StreakResolutions,
) *StreakDays {
	return &StreakDays{
		streaks: streaks, tx: tx, outbox: outbox, shop: shop, source: source, resolutions: resolutions,
	}
}

type pendingCloseDay struct {
	start  time.Time
	date   string
	cutoff time.Time
}

func (s *StreakDays) Close(ctx context.Context, userID string, now time.Time) error {
	before := now.UTC().Format(time.DateOnly)
	for {
		streak, err := s.streaks.FindByID(ctx, userID)
		if err != nil {
			return fmt.Errorf("read daily streak: %w", err)
		}
		if streak == nil || streak.CurrentStreak() == 0 {
			return nil
		}
		next, err := nextDayToClose(streak, before, now)
		if err != nil || next == nil {
			return err
		}
		if verifyErr := s.ensurePriorDayApplied(ctx, userID, next.start, next.cutoff); verifyErr != nil {
			return verifyErr
		}
		covered := streak.LastCoveredDate()
		err = s.tx.WithTransaction(ctx, func(txCtx context.Context) error {
			locked, lockErr := s.streaks.FindByIDForUpdate(txCtx, userID)
			if lockErr != nil {
				return fmt.Errorf("lock daily streak: %w", lockErr)
			}
			if locked == nil || locked.CurrentStreak() == 0 || locked.LastCoveredDate() != covered {
				return nil
			}
			return s.settle(txCtx, locked, next.date, next.cutoff, now)
		})
		if err != nil {
			return err
		}
	}
}

func nextDayToClose(streak *aggregate.UserStreak, before string, now time.Time) (*pendingCloseDay, error) {
	covered, err := time.Parse(time.DateOnly, streak.LastCoveredDate())
	if err != nil {
		return nil, fmt.Errorf("parse last covered date: %w", err)
	}
	day := covered.AddDate(0, 0, 1)
	date := day.Format(time.DateOnly)
	if date >= before {
		return nil, nil
	}
	cutoff := day.AddDate(0, 0, 1)
	if now.Before(cutoff.Add(DayCloseGrace)) {
		return nil, ErrStreakDayPending
	}
	return &pendingCloseDay{start: day, date: date, cutoff: cutoff}, nil
}

func (s *StreakDays) ReconcileActivity(
	ctx context.Context, streak *aggregate.UserStreak, cmd command.RecordStreakActivityCommand, now time.Time,
) (*command.RecordStreakActivityResult, error) {
	if cmd.ActivityDate > streak.LastResolvedDate() {
		return nil, nil
	}
	decision, err := s.resolutions.FindUncorrected(ctx, streak.UserID(), cmd.ActivityDate)
	if err != nil || decision == nil {
		return nil, err
	}
	if saveErr := s.streaks.SaveHistory(ctx, entity.NewStreakHistoryEntry(
		uuid.NewString(), streak.UserID(), cmd.ActivityDate, cmd.ActivityType, cmd.RecordedAt,
	)); saveErr != nil {
		return nil, saveErr
	}
	timeline, err := s.resolutions.Timeline(ctx, streak.UserID(), cmd.ActivityDate)
	if err != nil {
		return nil, err
	}
	if len(timeline) == 0 || timeline[0].Date != cmd.ActivityDate {
		return nil, errors.New("corrected activity is missing from streak timeline")
	}
	original := slices.Clone(timeline)
	original[0].Activity = ""
	if decision.Freeze != nil {
		original[0].Activity = aggregate.ProtectedStreakDay
	}
	previous := *streak
	beforeCorrection, err := previous.ReplayResolvedDays(original, decision.Previous, now)
	if err != nil {
		return nil, err
	}
	counts, err := streak.ReplayResolvedDays(timeline, decision.Previous, now)
	if err != nil {
		return nil, err
	}
	if decision.Freeze != nil {
		counts, err = s.reallocateFreeze(ctx, streak, timeline, counts, cmd.ActivityDate, decision, now)
		if err != nil {
			return nil, err
		}
	}
	if err := s.streaks.Save(ctx, streak); err != nil {
		return nil, err
	}
	if err := s.resolutions.UpdateCheckpoints(ctx, streak.UserID(), counts); err != nil {
		return nil, err
	}
	if err := s.resolutions.MarkCorrected(ctx, streak.UserID(), cmd.ActivityDate, now); err != nil {
		return nil, err
	}
	count := counts[0].After
	events := streak.ReconciledActivityEvents(timeline, beforeCorrection, counts, cmd.RecordedAt)
	envelopes := make([]any, len(events))
	for i, ev := range events {
		envelopes[i] = ev
	}
	if err := s.outbox.WriteEvents(ctx, "user_streak", streak.UserID(), envelopes); err != nil {
		return nil, err
	}
	return &command.RecordStreakActivityResult{
		CurrentStreak: count, LongestStreak: streak.LongestStreak(), Advanced: true, Events: events,
	}, nil
}

func (s *StreakDays) reallocateFreeze(
	ctx context.Context, streak *aggregate.UserStreak, timeline []aggregate.StreakDay,
	counts []aggregate.StreakDayCount, date string, decision *StreakResolution, now time.Time,
) ([]aggregate.StreakDayCount, error) {
	for i, day := range timeline {
		if day.Activity != "" || counts[i].Before == 0 {
			continue
		}
		missedAt, err := time.Parse(time.DateOnly, day.Date)
		if err != nil {
			return nil, fmt.Errorf("parse missed streak day: %w", err)
		}
		if !decision.Freeze.AcquiredAt.Before(missedAt.AddDate(0, 0, 1)) {
			continue
		}
		if err := s.resolutions.AssignFreeze(ctx, streak.UserID(), day.Date, *decision.Freeze); err != nil {
			return nil, err
		}
		if err := s.streaks.SaveHistory(ctx, entity.NewStreakHistoryEntry(
			uuid.NewString(), streak.UserID(), day.Date, aggregate.ProtectedStreakDay, now,
		)); err != nil {
			return nil, err
		}
		timeline[i].Activity = aggregate.ProtectedStreakDay
		return streak.ReplayResolvedDays(timeline, decision.Previous, now)
	}
	if err := s.shop.RestoreFreeze(ctx, streak.UserID(), date, *decision.Freeze, now); err != nil {
		return nil, fmt.Errorf("return streak freeze: %w", err)
	}
	return counts, nil
}

// VerifyBefore checks external activity sources for missed days before opening a transaction.
// At most 3 days are checked (the first two missed days after LastCoveredDate plus the day before
// activityDate) so a dormant user returning after months never triggers an unbounded RPC loop.
func (s *StreakDays) VerifyBefore(
	ctx context.Context, userID, before string, now time.Time,
) error {
	streak, err := s.streaks.FindByID(ctx, userID)
	if err != nil {
		return fmt.Errorf("read streak before activity: %w", err)
	}
	if streak == nil || (streak.LastResolvedDate() != "" && before <= streak.LastResolvedDate()) {
		return nil
	}
	target, err := time.Parse(time.DateOnly, before)
	if err != nil {
		return fmt.Errorf("parse activity date: %w", err)
	}
	if streak.CurrentStreak() == 0 {
		previous := target.AddDate(0, 0, -1)
		if streak.LastCoveredDate() < previous.Format(time.DateOnly) {
			return s.ensurePriorDayApplied(ctx, userID, previous, target)
		}
		return nil
	}
	covered, err := time.Parse(time.DateOnly, streak.LastCoveredDate())
	if err != nil {
		return fmt.Errorf("parse last covered date: %w", err)
	}
	var lastChecked time.Time
	for offset := 1; offset <= 2; offset++ {
		day := covered.AddDate(0, 0, offset)
		if !day.Before(target) {
			return nil
		}
		cutoff := day.AddDate(0, 0, 1)
		if now.Before(cutoff.Add(DayCloseGrace)) {
			return ErrStreakDayPending
		}
		if verifyErr := s.ensurePriorDayApplied(ctx, userID, day, cutoff); verifyErr != nil {
			return verifyErr
		}
		lastChecked = day
	}
	if previous := target.AddDate(0, 0, -1); previous.After(lastChecked) {
		if now.Before(target.Add(DayCloseGrace)) {
			return ErrStreakDayPending
		}
		return s.ensurePriorDayApplied(ctx, userID, previous, target)
	}
	return nil
}

// ResolveBefore settles any missed days prior to before inside the caller's locked transaction.
func (s *StreakDays) ResolveBefore(
	ctx context.Context, streak *aggregate.UserStreak, before string, now time.Time,
) error {
	for streak.CurrentStreak() > 0 {
		next, err := nextDayToClose(streak, before, now)
		if err != nil || next == nil {
			return err
		}
		if err := s.settle(ctx, streak, next.date, next.cutoff, now); err != nil {
			return err
		}
	}
	return nil
}

func (s *StreakDays) ensurePriorDayApplied(ctx context.Context, userID string, start, end time.Time) error {
	activities, err := s.source.Activities(ctx, userID, start, end)
	if err != nil {
		return fmt.Errorf("verify activity for %s: %w", start.Format(time.DateOnly), err)
	}
	if len(activities) > 0 {
		return &MissingStreakActivityError{Activities: activities}
	}
	return nil
}

func (s *StreakDays) settle(
	ctx context.Context, streak *aggregate.UserStreak, date string, cutoff, now time.Time,
) error {
	credit, err := s.shop.ConsumeFreeze(ctx, streak.UserID(), cutoff)
	if err != nil {
		return fmt.Errorf("consume streak freeze: %w", err)
	}
	decision := StreakResolution{Previous: streak.CurrentStreak(), Freeze: credit}
	if err := s.resolutions.SaveResolution(ctx, streak.UserID(), date, decision); err != nil {
		return err
	}
	reset := streak.ResolveMissedDay(date, credit != nil, now)
	if err := s.streaks.Save(ctx, streak); err != nil {
		return fmt.Errorf("save resolved streak day: %w", err)
	}
	if reset != nil {
		return s.outbox.WriteEvents(ctx, "user_streak", streak.UserID(), []any{reset})
	}
	return s.streaks.SaveHistory(ctx, entity.NewStreakHistoryEntry(
		uuid.NewString(), streak.UserID(), date, aggregate.ProtectedStreakDay, now,
	))
}
