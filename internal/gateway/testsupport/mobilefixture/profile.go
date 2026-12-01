package mobilefixture

import (
	"context"
	"sync"
	"time"

	exercisemessage "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/exercise/v1/message"
	profilemessage "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/profile/v1/message"
	"google.golang.org/protobuf/proto"
)

// Synthetic profile storage belongs only to this local UI/transport fixture.
type profileFixture struct {
	mu    sync.Mutex
	value *profilemessage.GetProfileResponse
}

func (h *handler) GetProfile(ctx context.Context, _ *profilemessage.GetProfileRequest) (*profilemessage.GetProfileResponse, error) {
	if err := h.authorized(ctx); err != nil {
		return nil, err
	}
	h.profile.mu.Lock()
	defer h.profile.mu.Unlock()
	return h.profile.current(), nil
}

func (h *handler) SaveHealthProfile(
	ctx context.Context, request *profilemessage.SaveHealthProfileRequest,
) (*profilemessage.SaveHealthProfileResponse, error) {
	if err := h.authorized(ctx); err != nil {
		return nil, err
	}
	h.profile.mu.Lock()
	defer h.profile.mu.Unlock()
	value := h.profile.current()
	if request.WeightKg > 0 {
		value.WeightKg = request.WeightKg
	}
	if request.HeightCm > 0 {
		value.HeightCm = request.HeightCm
	}
	if request.TargetWeightKg > 0 {
		value.TargetWeightKg = request.TargetWeightKg
	}
	if request.BodyFatPercent > 0 {
		value.BodyFatPercent = request.BodyFatPercent
	}
	if request.TargetBodyFatPercent > 0 {
		value.TargetBodyFatPercent = request.TargetBodyFatPercent
	}
	if request.DateOfBirth != "" {
		value.DateOfBirth = request.DateOfBirth
	}
	if request.Gender != "" {
		value.Gender = request.Gender
	}
	if request.ExperienceLevel != "" {
		value.ExperienceLevel = request.ExperienceLevel
	}
	if request.CoachStyle != "" {
		value.CoachStyle = request.CoachStyle
	}
	if request.Timezone != "" {
		value.Timezone = request.Timezone
	}
	if len(request.Goals) > 0 {
		value.Goals = append([]string(nil), request.Goals...)
	}
	if len(request.PreferredWorkoutTimes) > 0 {
		value.PreferredWorkoutTimes = append([]string(nil), request.PreferredWorkoutTimes...)
	}
	if len(request.AvailableEquipment) > 0 {
		value.AvailableEquipment = append([]exercisemessage.Equipment(nil), request.AvailableEquipment...)
	}
	if len(request.PreferredMuscleGroups) > 0 {
		value.PreferredMuscleGroups = append([]exercisemessage.MuscleGroup(nil), request.PreferredMuscleGroups...)
	}
	for _, injury := range request.Injuries {
		value.Injuries = append(value.Injuries, &profilemessage.Injury{
			InjuryId: "fixture-injury", Region: injury.Region, Muscle: injury.Muscle,
			Side: injury.Side, Severity: injury.Severity, Notes: injury.Notes,
		})
	}
	if request.FinishOnboarding {
		value.OnboardingFinishedAt = time.Now().UTC().Format(time.RFC3339)
	}
	h.profile.value = value
	return &profilemessage.SaveHealthProfileResponse{UserId: userID, Message: "Fixture profile saved"}, nil
}

func (p *profileFixture) current() *profilemessage.GetProfileResponse {
	if p.value == nil {
		return &profilemessage.GetProfileResponse{
			UserId: userID, FullName: "Mobile fixture", WeightKg: 70, HeightCm: 170,
			DateOfBirth: "1990-01-01", Gender: "MALE", ExperienceLevel: "BEGINNER",
			Goals: []string{"STRENGTH"}, PreferredWorkoutTimes: []string{"mon:17:30-19:00"},
			AvailableEquipment: []exercisemessage.Equipment{exercisemessage.Equipment_EQUIPMENT_BODY_ONLY},
			Timezone:           "Asia/Ho_Chi_Minh",
		}
	}
	cloned, ok := proto.Clone(p.value).(*profilemessage.GetProfileResponse)
	if !ok {
		return nil
	}
	return cloned
}
