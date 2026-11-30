//go:build unit

package aggregate_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/viethung213/gym-companion/internal/profile/domain/aggregate"
	domainEvent "github.com/viethung213/gym-companion/internal/profile/domain/event"
	"github.com/viethung213/gym-companion/internal/profile/domain/vo"
)

func blank(t *testing.T) *aggregate.UserProfile {
	t.Helper()
	p, err := aggregate.NewBlankUserProfile("user-1", time.Now())
	require.NoError(t, err)
	return p
}

func bioOf(t *testing.T, weight, height float64, dob time.Time, gender string) vo.BiologicalMetrics {
	t.Helper()
	b, err := vo.NewBiologicalMetricsWithDOB(weight, height, dob, gender)
	require.NoError(t, err)
	return b
}

// complete fills the eight fields a complete profile needs and nothing else.
func complete(t *testing.T, p *aggregate.UserProfile) {
	t.Helper()
	require.NoError(t, p.UpdateProfile(
		bioOf(t, 70, 175, time.Date(1995, 1, 2, 0, 0, 0, 0, time.UTC), "FEMALE"),
		"BEGINNER",
		[]string{"BUILD_MUSCLE"},
		[]string{"mon:17:30-19:00"},
		[]vo.Equipment{vo.EquipmentDumbbell},
		nil, "", 0, 0,
	))
}

func countCompleted(events []any) int {
	n := 0
	for _, e := range events {
		if _, ok := e.(*domainEvent.ProfileCompletedEvent); ok {
			n++
		}
	}
	return n
}

func updatedEvent(t *testing.T, events []any) *domainEvent.ProfileUpdatedEvent {
	t.Helper()
	for _, e := range events {
		if u, ok := e.(*domainEvent.ProfileUpdatedEvent); ok {
			return u
		}
	}
	t.Fatal("no ProfileUpdated event")
	return nil
}

func TestNewBlankUserProfile_HasNoMadeUpValues(t *testing.T) {
	p := blank(t)
	assert.Empty(t, p.ExperienceLevel())
	assert.Empty(t, p.CoachStyle())
	assert.Zero(t, p.BiologicalMetrics().WeightKg())
	assert.Zero(t, p.BiologicalMetrics().HeightCm())
	assert.True(t, p.OnboardingFinishedAt().IsZero())
	assert.Empty(t, p.PopEvents())
}

func TestMissingFields_ListsEveryRequiredField(t *testing.T) {
	p := blank(t)
	assert.Equal(t, []string{
		"goal", "experience_level", "workout_times", "equipment",
		"weight", "height", "date_of_birth", "gender",
	}, p.MissingFields())

	complete(t, p)
	assert.Empty(t, p.MissingFields())
}

func TestMissingFields_TrainingFieldsAloneAreNotEnough(t *testing.T) {
	p := blank(t)
	p.FinishOnboarding(time.Now())
	_ = p.PopEvents()

	require.NoError(t, p.UpdateProfile(
		bioOf(t, 70, 0, time.Time{}, ""), "BEGINNER", []string{"BUILD_MUSCLE"},
		[]string{"mon:17:30-19:00"}, []vo.Equipment{vo.EquipmentDumbbell}, nil, "", 0, 0,
	))
	assert.Equal(t, []string{"height", "date_of_birth", "gender"}, p.MissingFields())
	assert.Zero(t, countCompleted(p.PopEvents()), "no plan and no menu until the body data is in")
}

func TestFinishOnboarding_ReadyProfileEmitsCompletedOnce(t *testing.T) {
	p := blank(t)
	complete(t, p)
	assert.Zero(t, countCompleted(p.PopEvents()), "no ProfileCompleted before onboarding is finished")

	now := time.Now()
	p.FinishOnboarding(now)
	assert.Equal(t, 1, countCompleted(p.PopEvents()))
	assert.Equal(t, now, p.OnboardingFinishedAt())

	p.FinishOnboarding(now.Add(time.Hour))
	assert.Empty(t, p.PopEvents(), "finishing twice changes nothing")
	assert.Equal(t, now, p.OnboardingFinishedAt())
}

func TestFinishOnboarding_IncompleteProfileEmitsNothing(t *testing.T) {
	p := blank(t)
	p.FinishOnboarding(time.Now())
	assert.Zero(t, countCompleted(p.PopEvents()))
	assert.False(t, p.OnboardingFinishedAt().IsZero())
}

func TestUpdateProfile_CompletedOnlyAfterOnboardingWhenBecomingReady(t *testing.T) {
	p := blank(t)
	p.FinishOnboarding(time.Now())
	_ = p.PopEvents()

	complete(t, p)
	assert.Equal(t, 1, countCompleted(p.PopEvents()), "becoming ready after onboarding emits ProfileCompleted")

	require.NoError(t, p.UpdateProfile(vo.BiologicalMetrics{}, "ADVANCED", nil, nil, nil, nil, "", 0, 0))
	assert.Zero(t, countCompleted(p.PopEvents()), "staying ready emits nothing new")
}

func TestUpdateProfile_ChangedFieldsListsOnlyWhatChanged(t *testing.T) {
	p := blank(t)
	complete(t, p)
	_ = p.PopEvents()

	require.NoError(t, p.UpdateProfile(bioOf(t, 72, 0, time.Time{}, ""), "", nil, nil, nil, nil, "", 0, 0))
	assert.Equal(t, []string{"weight"}, updatedEvent(t, p.PopEvents()).ChangedFields())

	require.NoError(t, p.UpdateProfile(vo.BiologicalMetrics{}, "", nil,
		[]string{"tue:06:00-07:00"}, []vo.Equipment{vo.EquipmentBarbell}, nil, "STRICT", 0, 0))
	assert.Equal(t, []string{"workout_times", "equipment", "coach_style"}, updatedEvent(t, p.PopEvents()).ChangedFields())
}

func TestReplaceWorkoutSlot_StayingReadyEmitsNoCompleted(t *testing.T) {
	p := blank(t)
	require.NoError(t, p.UpdateProfile(
		bioOf(t, 70, 0, time.Time{}, ""), "BEGINNER", []string{"BUILD_MUSCLE"},
		[]string{"mon:17:30-19:00", "wed:17:30-19:00"}, []vo.Equipment{vo.EquipmentDumbbell}, nil, "", 0, 0,
	))
	p.FinishOnboarding(time.Now())
	_ = p.PopEvents()

	require.NoError(t, p.ReplaceWorkoutSlot("mon:17:30-19:00", "fri:17:30-19:00"))
	events := p.PopEvents()
	assert.Zero(t, countCompleted(events), "a profile that stays ready emits no ProfileCompleted")
	assert.Equal(t, []string{"workout_times"}, updatedEvent(t, events).ChangedFields())
}

func TestBiologicalMetrics_ZeroMeansUnset(t *testing.T) {
	b, err := vo.NewBiologicalMetrics(0, 0, 0, "")
	require.NoError(t, err)
	assert.Zero(t, b.WeightKg())
	assert.Zero(t, b.HeightCm())

	b, err = vo.NewBiologicalMetricsWithDOB(0, 180, time.Time{}, "")
	require.NoError(t, err)
	assert.Equal(t, 180.0, b.HeightCm())

	_, err = vo.NewBiologicalMetrics(-1, 0, 0, "")
	assert.Error(t, err)
	_, err = vo.NewBiologicalMetrics(0, 301, 0, "")
	assert.Error(t, err)
}
