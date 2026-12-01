package command

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/profile/application/port"
	"github.com/viethung213/gym-companion/internal/profile/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/profile/domain/derror"
	"github.com/viethung213/gym-companion/internal/profile/domain/entity"
	"github.com/viethung213/gym-companion/internal/profile/domain/repository"
	"github.com/viethung213/gym-companion/internal/profile/domain/vo"
)

type InjuryInput struct {
	ID       string
	Region   vo.JointRegion
	Muscle   vo.MuscleGroup
	Side     vo.BodySide
	Severity vo.InjurySeverity
	Notes    string
}

type SaveHealthProfileCommand struct {
	UserID                string
	WeightKg              float64
	HeightCm              float64
	BodyFatPercent        float64
	DateOfBirth           string
	Age                   int32
	Gender                string
	Goals                 []string
	ExperienceLevel       string
	PreferredWorkoutTimes []string
	AvailableEquipment    []vo.Equipment
	PreferredMuscleGroups []vo.MuscleGroup
	CoachStyle            string
	TargetWeightKg        float64
	TargetBodyFatPercent  float64
	Injuries              []InjuryInput
	Timezone              vo.Timezone // zero keeps the stored zone
	PreferredLocale       string      // empty keeps the stored locale
	FinishOnboarding      bool        // marks onboarding finished (once)
}

type SaveHealthProfileResult struct {
	UserID           string
	CompletionRate   float64
	AICoachActivated bool
	MissingFields    []string
}

type SaveHealthProfileHandler struct {
	repo          repository.UserProfileRepository
	eventRecorder port.EventRecorder
	txManager     port.TransactionManager
}

func NewSaveHealthProfileHandler(
	repo repository.UserProfileRepository,
	eventRecorder port.EventRecorder,
	txManager port.TransactionManager,
) *SaveHealthProfileHandler {
	return &SaveHealthProfileHandler{
		repo:          repo,
		eventRecorder: eventRecorder,
		txManager:     txManager,
	}
}

// Handle saves what the command carries; zero values keep what is stored, so a
// skipped onboarding step sends nothing. A missing profile (the registration
// consumer has not run yet) is created blank first.
//
//nolint:gocritic // Command value object passed by value for CQRS pattern consistency
func (h *SaveHealthProfileHandler) Handle(ctx context.Context, cmd SaveHealthProfileCommand) (*SaveHealthProfileResult, error) {
	bio, err := biologicalMetricsOf(cmd.WeightKg, cmd.HeightCm, cmd.DateOfBirth, cmd.Age, cmd.Gender)
	if err != nil {
		return nil, fmt.Errorf("create biological metrics: %w", err)
	}

	now := time.Now()
	injuries := make([]*entity.Injury, 0, len(cmd.Injuries))
	for _, in := range cmd.Injuries {
		inj, injErr := entity.NewInjury(in.ID, in.Region, in.Muscle, in.Side, in.Severity, in.Notes, now)
		if injErr != nil {
			return nil, fmt.Errorf("create injury: %w", injErr)
		}
		injuries = append(injuries, inj)
	}

	profile, err := h.repo.FindByUserID(ctx, cmd.UserID)
	if errors.Is(err, derror.ErrProfileNotFound) {
		profile, err = aggregate.NewBlankUserProfile(cmd.UserID, now)
	}
	if err != nil {
		return nil, fmt.Errorf("load user profile: %w", err)
	}

	if updateErr := profile.UpdateProfile(
		bio,
		cmd.ExperienceLevel,
		cmd.Goals,
		cmd.PreferredWorkoutTimes,
		cmd.AvailableEquipment,
		cmd.PreferredMuscleGroups,
		cmd.CoachStyle,
		cmd.TargetWeightKg,
		cmd.TargetBodyFatPercent,
		cmd.BodyFatPercent,
	); updateErr != nil {
		return nil, fmt.Errorf("update user profile: %w", updateErr)
	}
	for _, inj := range injuries {
		// An injury already active at the same location is kept as is.
		if addErr := profile.AddInjury(inj); addErr != nil && !errors.Is(addErr, derror.ErrInjuryAlreadyActive) {
			return nil, fmt.Errorf("add injury: %w", addErr)
		}
	}
	if cmd.FinishOnboarding {
		profile.FinishOnboarding(now)
	}

	profile.SetTimezone(cmd.Timezone)
	profile.SetPreferredLocale(cmd.PreferredLocale)

	var eventsToPublish []any
	err = h.txManager.WithTransaction(ctx, func(txCtx context.Context) error {
		if saveErr := h.repo.Save(txCtx, profile); saveErr != nil {
			return fmt.Errorf("save profile: %w", saveErr)
		}
		eventsToPublish = profile.PopEvents()
		if h.eventRecorder != nil && len(eventsToPublish) > 0 {
			if pubErr := h.eventRecorder.RecordEvents(txCtx, eventsToPublish); pubErr != nil {
				return fmt.Errorf("record events: %w", pubErr)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	return &SaveHealthProfileResult{
		UserID:           profile.UserID(),
		CompletionRate:   profile.CompletionRate(),
		AICoachActivated: profile.AICoachActivated(),
		MissingFields:    profile.MissingFields(),
	}, nil
}

// biologicalMetricsOf builds the measurements a command carries; zero means not sent.
func biologicalMetricsOf(weightKg, heightCm float64, dateOfBirth string, age int32, gender string) (vo.BiologicalMetrics, error) {
	if dateOfBirth == "" {
		return vo.NewBiologicalMetrics(weightKg, heightCm, age, gender)
	}
	dob, err := time.Parse("2006-01-02", dateOfBirth)
	if err != nil {
		// Some clients send a full RFC3339 timestamp; its calendar date is the birth date.
		ts, tsErr := time.Parse(time.RFC3339, dateOfBirth)
		if tsErr != nil {
			return vo.BiologicalMetrics{}, fmt.Errorf("%w: date_of_birth must be YYYY-MM-DD", derror.ErrInvalidBiological)
		}
		dob = time.Date(ts.Year(), ts.Month(), ts.Day(), 0, 0, 0, 0, time.UTC)
	}
	return vo.NewBiologicalMetricsWithDOB(weightKg, heightCm, dob, gender)
}
