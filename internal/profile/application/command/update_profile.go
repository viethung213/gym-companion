package command

import (
	"context"
	"fmt"

	"github.com/viethung213/gym-companion/internal/profile/application/port"
	"github.com/viethung213/gym-companion/internal/profile/domain/derror"
	"github.com/viethung213/gym-companion/internal/profile/domain/repository"
	"github.com/viethung213/gym-companion/internal/profile/domain/vo"
)

type UpdateProfileCommand struct {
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
	Timezone              vo.Timezone // zero keeps the stored zone
	PreferredLocale       string      // empty keeps the stored locale
}

type UpdateProfileHandler struct {
	repo          repository.UserProfileRepository
	eventRecorder port.EventRecorder
	txManager     port.TransactionManager
}

func NewUpdateProfileHandler(
	repo repository.UserProfileRepository,
	eventRecorder port.EventRecorder,
	txManager port.TransactionManager,
) *UpdateProfileHandler {
	return &UpdateProfileHandler{
		repo:          repo,
		eventRecorder: eventRecorder,
		txManager:     txManager,
	}
}

//nolint:gocritic // Command value object passed by value for CQRS pattern consistency
func (h *UpdateProfileHandler) Handle(ctx context.Context, cmd UpdateProfileCommand) error {
	profile, err := h.repo.FindByUserID(ctx, cmd.UserID)
	if err != nil {
		return fmt.Errorf("find profile for update: %w", err)
	}

	if cmd.WeightKg < 0 || cmd.WeightKg > 500 || cmd.HeightCm < 0 || cmd.HeightCm > 300 {
		return fmt.Errorf("invalid bio metrics: %w", derror.ErrInvalidBiological)
	}

	bio, err := biologicalMetricsOf(cmd.WeightKg, cmd.HeightCm, cmd.DateOfBirth, cmd.Age, cmd.Gender)
	if err != nil {
		return fmt.Errorf("invalid bio metrics: %w", err)
	}

	profile.SetTimezone(cmd.Timezone)
	profile.SetPreferredLocale(cmd.PreferredLocale)
	if err := profile.UpdateProfile(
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
	); err != nil {
		return fmt.Errorf("update profile: %w", err)
	}
	events := profile.PopEvents()

	return h.txManager.WithTransaction(ctx, func(txCtx context.Context) error {
		if err := h.repo.UpdateProfile(txCtx, profile); err != nil {
			return err
		}
		if h.eventRecorder != nil && len(events) > 0 {
			if err := h.eventRecorder.RecordEvents(txCtx, events); err != nil {
				return fmt.Errorf("record events on profile update: %w", err)
			}
		}
		return nil
	})
}
