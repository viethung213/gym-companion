package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/segmentio/kafka-go"
	authv1event "github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/auth/v1/event"
	profilev1event "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/profile/v1/event"
	"github.com/viethung213/gym-companion/internal/nutrition/application/command"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/aggregate"
	"google.golang.org/protobuf/encoding/protojson"
)

type mockPlanRepoForConsumer struct {
	savedUserID    string
	savedSchedules map[string]string
}

func (m *mockPlanRepoForConsumer) GetUserMealSchedules(ctx context.Context, userID string) (map[string]string, error) {
	return m.savedSchedules, nil
}

func (m *mockPlanRepoForConsumer) SaveUserMealSchedules(ctx context.Context, userID string, schedules map[string]string) error {
	m.savedUserID = userID
	m.savedSchedules = schedules
	return nil
}

func (m *mockPlanRepoForConsumer) FindByUserIDAndDate(ctx context.Context, userID string, date time.Time) (*aggregate.NutritionPlan, error) {
	return nil, nil
}
func (m *mockPlanRepoForConsumer) FindByUserIDAndDates(ctx context.Context, userID string, dates []time.Time) ([]*aggregate.NutritionPlan, error) {
	return nil, nil
}
func (m *mockPlanRepoForConsumer) Save(ctx context.Context, plan *aggregate.NutritionPlan) error {
	return nil
}
func (m *mockPlanRepoForConsumer) Update(ctx context.Context, plan *aggregate.NutritionPlan) error {
	return nil
}
func (m *mockPlanRepoForConsumer) FindActiveUserIDs(ctx context.Context, withinDays int) ([]string, error) {
	return nil, nil
}
func (m *mockPlanRepoForConsumer) FindPlansForDate(ctx context.Context, targetDate time.Time) ([]*aggregate.NutritionPlan, error) {
	return nil, nil
}

func TestProfileEventConsumer_UserRegistered(t *testing.T) {
	repo := &mockPlanRepoForConsumer{}
	consumer := NewProfileEventConsumer(nil, repo, nil, nil)

	eventData := &authv1event.UserRegistered{
		UserId:       "usr_reg_100",
		IdentityType: "email",
		Identifier:   "test@example.com",
	}

	dataBytes, err := protojson.Marshal(eventData)
	if err != nil {
		t.Fatalf("marshal protojson: %v", err)
	}

	env := CloudEventEnvelope{
		SpecVersion: "1.0",
		ID:          "evt-100",
		Type:        "contracts.generic.auth.v1.userRegistered",
		Data:        dataBytes,
	}

	envBytes, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}

	msg := kafka.Message{
		Value: envBytes,
	}

	if err := consumer.ProcessMessage(context.Background(), msg); err != nil {
		t.Fatalf("unexpected error processing message: %v", err)
	}

	if repo.savedUserID != "usr_reg_100" {
		t.Errorf("savedUserID got %s, want usr_reg_100", repo.savedUserID)
	}
	if len(repo.savedSchedules) != 4 {
		t.Fatalf("savedSchedules count got %d, want 4", len(repo.savedSchedules))
	}
}

type stubTodayPlan struct {
	err   error
	users []string
}

func (s *stubTodayPlan) Handle(_ context.Context, userID string) (*aggregate.NutritionPlan, error) {
	s.users = append(s.users, userID)
	return nil, s.err
}

func profileUpdatedMessage(t *testing.T, userID string) kafka.Message {
	t.Helper()
	data, err := protojson.Marshal(&profilev1event.ProfileUpdated{UserId: userID, WeightKg: 72})
	if err != nil {
		t.Fatalf("marshal protojson: %v", err)
	}
	env, err := json.Marshal(CloudEventEnvelope{
		SpecVersion: "1.0", ID: "evt-" + userID, Type: "contracts.supporting.profile.v1.event.ProfileUpdated", Data: data,
	})
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}
	return kafka.Message{Value: env}
}

func TestProfileUpdated_BuildsTodayMenu(t *testing.T) {
	plans := &stubTodayPlan{}
	consumer := NewProfileEventConsumer(nil, &mockPlanRepoForConsumer{}, nil, plans)

	if err := consumer.ProcessMessage(context.Background(), profileUpdatedMessage(t, "usr_ready")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(plans.users) != 1 || plans.users[0] != "usr_ready" {
		t.Fatalf("today's menu requested for %v, want [usr_ready]", plans.users)
	}
}

func TestProfileUpdated_NotReadyIsAcked(t *testing.T) {
	consumer := NewProfileEventConsumer(nil, &mockPlanRepoForConsumer{}, nil,
		&stubTodayPlan{err: command.ErrProfileNotReadyForMenu})

	if err := consumer.ProcessMessage(context.Background(), profileUpdatedMessage(t, "usr_partial")); err != nil {
		t.Fatalf("an incomplete profile must be acknowledged, got %v", err)
	}
}

func TestProfileUpdated_BuildFailureIsRetried(t *testing.T) {
	consumer := NewProfileEventConsumer(nil, &mockPlanRepoForConsumer{}, nil,
		&stubTodayPlan{err: errors.New("menu generator down")})

	if err := consumer.ProcessMessage(context.Background(), profileUpdatedMessage(t, "usr_retry")); err == nil {
		t.Fatal("a failed build must be returned so the consumer retries")
	}
}
