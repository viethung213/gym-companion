//go:build unit

package command_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/viethung213/gym-companion/internal/profile/application/command"
	"github.com/viethung213/gym-companion/internal/profile/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/profile/domain/derror"
	"github.com/viethung213/gym-companion/internal/profile/domain/entity"
	domainEvent "github.com/viethung213/gym-companion/internal/profile/domain/event"
	"github.com/viethung213/gym-companion/internal/profile/domain/vo"
)

type mockRepo struct {
	profiles map[string]*aggregate.UserProfile
}

func newMockRepo() *mockRepo {
	return &mockRepo{profiles: make(map[string]*aggregate.UserProfile)}
}

func (m *mockRepo) Save(ctx context.Context, p *aggregate.UserProfile) error {
	m.profiles[p.UserID()] = p
	return nil
}

func (m *mockRepo) CreateIfAbsent(ctx context.Context, p *aggregate.UserProfile) error {
	if _, ok := m.profiles[p.UserID()]; !ok {
		m.profiles[p.UserID()] = p
	}
	return nil
}

func (m *mockRepo) FindByUserID(ctx context.Context, userID string) (*aggregate.UserProfile, error) {
	p, ok := m.profiles[userID]
	if !ok {
		return nil, derror.ErrProfileNotFound
	}
	return p, nil
}

func (m *mockRepo) UpdateProfile(ctx context.Context, p *aggregate.UserProfile) error {
	m.profiles[p.UserID()] = p
	return nil
}

func (m *mockRepo) UpdateIdentity(ctx context.Context, userID string, fullName, avatarURL string) error {
	p, ok := m.profiles[userID]
	if !ok {
		return derror.ErrProfileNotFound
	}
	p.SetIdentity(fullName, avatarURL)
	return nil
}

func (m *mockRepo) AddPeriodicMetric(ctx context.Context, userID string, metric vo.PeriodicMetric, updatedBio vo.BiologicalMetrics) error {
	p, ok := m.profiles[userID]
	if !ok {
		return derror.ErrProfileNotFound
	}
	p.AddPeriodicMetric(metric)
	return nil
}

func (m *mockRepo) AddInjury(ctx context.Context, userID string, injury *entity.Injury) error {
	p, ok := m.profiles[userID]
	if !ok {
		return derror.ErrProfileNotFound
	}
	_ = p.AddInjury(injury)
	return nil
}

func (m *mockRepo) RecoverInjury(ctx context.Context, userID string, injuryID string) error {
	p, ok := m.profiles[userID]
	if !ok {
		return derror.ErrProfileNotFound
	}
	for _, inj := range p.Injuries() {
		if inj.ID() == injuryID {
			return nil
		}
	}
	return derror.ErrInjuryNotFound
}

func (m *mockRepo) FindBodyMetricsHistory(ctx context.Context, userID string) ([]vo.PeriodicMetric, error) {
	p, ok := m.profiles[userID]
	if !ok {
		return nil, nil
	}
	return p.PeriodicMetrics(), nil
}

func (m *mockRepo) FindInjuryHistory(ctx context.Context, userID string) ([]*entity.Injury, error) {
	p, ok := m.profiles[userID]
	if !ok {
		return nil, nil
	}
	return p.Injuries(), nil
}

type mockTxManager struct{}

func (m *mockTxManager) WithTransaction(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

type mockEventRecorder struct {
	recorded  []any
	published []any
}

type mockEventPub = mockEventRecorder

func (m *mockEventRecorder) RecordEvents(ctx context.Context, events []any) error {
	m.recorded = append(m.recorded, events...)
	m.published = append(m.published, events...)
	return nil
}

func (m *mockEventRecorder) PublishEvents(ctx context.Context, events []any) error {
	return m.RecordEvents(ctx, events)
}

func TestSaveHealthProfileHandler(t *testing.T) {
	repo := newMockRepo()
	eventRecorder := &mockEventRecorder{}
	txManager := &mockTxManager{}

	handler := command.NewSaveHealthProfileHandler(repo, eventRecorder, txManager)

	cmd := command.SaveHealthProfileCommand{
		UserID:                "user-test-1",
		WeightKg:              70.0,
		HeightCm:              175.0,
		DateOfBirth:           "1998-05-15",
		Age:                   28,
		Gender:                "FEMALE",
		Goals:                 []string{"WEIGHT_LOSS"},
		ExperienceLevel:       "BEGINNER",
		PreferredWorkoutTimes: []string{"EVENING"},
		Injuries: []command.InjuryInput{
			{ID: "inj-1", Region: vo.JointRegionShoulder, Severity: vo.InjurySeverityMild, Notes: "Minor pain"},
		},
	}

	res, err := handler.Handle(context.Background(), cmd)
	require.NoError(t, err)
	assert.Equal(t, "user-test-1", res.UserID)
	assert.Equal(t, 70.0, res.CompletionRate)
	assert.Equal(t, []string{"equipment"}, res.MissingFields)
	require.Len(t, eventRecorder.recorded, 2) // ProfileUpdated + InjuryReported
	assert.IsType(t, &domainEvent.ProfileUpdatedEvent{}, eventRecorder.recorded[0])
	assert.IsType(t, &domainEvent.InjuryReportedEvent{}, eventRecorder.recorded[1])

	saved, err := repo.FindByUserID(context.Background(), "user-test-1")
	require.NoError(t, err)
	assert.Equal(t, "user-test-1", saved.UserID())
	assert.Len(t, saved.Injuries(), 1)
}

func completedEvents(events []any) int {
	n := 0
	for _, e := range events {
		if _, ok := e.(*domainEvent.ProfileCompletedEvent); ok {
			n++
		}
	}
	return n
}

func TestSaveHealthProfile_SkippedEverythingSavesBlankAndFinishes(t *testing.T) {
	repo := newMockRepo()
	rec := &mockEventRecorder{}
	h := command.NewSaveHealthProfileHandler(repo, rec, &mockTxManager{})

	res, err := h.Handle(context.Background(), command.SaveHealthProfileCommand{UserID: "u-skip", FinishOnboarding: true})
	require.NoError(t, err)
	assert.Equal(t, []string{
		"goal", "experience_level", "workout_times", "equipment",
		"weight", "height", "date_of_birth", "gender",
	}, res.MissingFields)
	assert.Zero(t, completedEvents(rec.recorded), "an empty profile never starts a roadmap")

	saved, err := repo.FindByUserID(context.Background(), "u-skip")
	require.NoError(t, err)
	assert.False(t, saved.OnboardingFinishedAt().IsZero())
	assert.Empty(t, saved.ExperienceLevel())
	assert.Empty(t, saved.CoachStyle())
	assert.Zero(t, saved.BiologicalMetrics().WeightKg())
}

func TestSaveHealthProfile_HeightWithoutWeightIsKept(t *testing.T) {
	repo := newMockRepo()
	h := command.NewSaveHealthProfileHandler(repo, &mockEventRecorder{}, &mockTxManager{})

	_, err := h.Handle(context.Background(), command.SaveHealthProfileCommand{UserID: "u-h", HeightCm: 180})
	require.NoError(t, err)

	saved, err := repo.FindByUserID(context.Background(), "u-h")
	require.NoError(t, err)
	assert.Equal(t, 180.0, saved.BiologicalMetrics().HeightCm())
	assert.Zero(t, saved.BiologicalMetrics().WeightKg())
	assert.True(t, saved.OnboardingFinishedAt().IsZero(), "a step save does not finish onboarding")
}

func TestSaveHealthProfile_FinishingAReadyProfileStartsTheRoadmap(t *testing.T) {
	repo := newMockRepo()
	rec := &mockEventRecorder{}
	h := command.NewSaveHealthProfileHandler(repo, rec, &mockTxManager{})
	ctx := context.Background()

	_, err := h.Handle(ctx, command.SaveHealthProfileCommand{
		UserID: "u-ready", WeightKg: 70, HeightCm: 175, DateOfBirth: "1995-01-02", Gender: "FEMALE",
		Goals: []string{"BUILD_MUSCLE"}, ExperienceLevel: "BEGINNER",
		PreferredWorkoutTimes: []string{"mon:17:30-19:00"}, AvailableEquipment: []vo.Equipment{vo.EquipmentDumbbell},
	})
	require.NoError(t, err)
	assert.Zero(t, completedEvents(rec.recorded), "ready but still onboarding")

	res, err := h.Handle(ctx, command.SaveHealthProfileCommand{UserID: "u-ready", FinishOnboarding: true})
	require.NoError(t, err)
	assert.Empty(t, res.MissingFields)
	assert.Equal(t, 1, completedEvents(rec.recorded))

	saved, err := repo.FindByUserID(ctx, "u-ready")
	require.NoError(t, err)
	assert.Equal(t, 70.0, saved.BiologicalMetrics().WeightKg(), "an empty later save keeps stored values")
}

func TestSaveHealthProfile_RejectsImplausibleMeasures(t *testing.T) {
	h := command.NewSaveHealthProfileHandler(newMockRepo(), &mockEventRecorder{}, &mockTxManager{})
	_, err := h.Handle(context.Background(), command.SaveHealthProfileCommand{UserID: "u-bad", HeightCm: 400})
	assert.ErrorIs(t, err, derror.ErrInvalidBiological)
}

func TestSaveHealthProfile_DateOfBirthFormats(t *testing.T) {
	repo := newMockRepo()
	h := command.NewSaveHealthProfileHandler(repo, &mockEventRecorder{}, &mockTxManager{})
	ctx := context.Background()

	_, err := h.Handle(ctx, command.SaveHealthProfileCommand{UserID: "u-dob", DateOfBirth: "1995-05-20T00:00:00Z"})
	require.NoError(t, err)
	saved, _ := repo.FindByUserID(ctx, "u-dob")
	assert.Equal(t, "1995-05-20", saved.BiologicalMetrics().DateOfBirth().Format("2006-01-02"))

	_, err = h.Handle(ctx, command.SaveHealthProfileCommand{UserID: "u-dob", DateOfBirth: "20/05/1995"})
	assert.ErrorIs(t, err, derror.ErrInvalidBiological)
}
