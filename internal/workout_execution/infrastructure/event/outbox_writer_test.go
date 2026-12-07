package event_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/application/port"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/event"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
	infraEvent "github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/event"
)

type mockOutboxRepo struct {
	saveErr error

	savedRecord *port.OutboxRecord
}

func (m *mockOutboxRepo) Save(ctx context.Context, record *port.OutboxRecord) error {

	m.savedRecord = record

	return m.saveErr

}

func (m *mockOutboxRepo) FetchUnpublished(ctx context.Context, limit int) ([]*port.OutboxRecord, error) {

	return nil, nil

}

func (m *mockOutboxRepo) ClaimBatch(ctx context.Context, limit int, lockDuration time.Duration) ([]*port.OutboxRecord, error) {
	return nil, nil
}

func (m *mockOutboxRepo) MarkPublished(ctx context.Context, ids []string) error {

	return nil

}

func (m *mockOutboxRepo) ProcessBatch(ctx context.Context, limit int, publishFn func(txCtx context.Context, records []*port.OutboxRecord) error) error {
	return publishFn(ctx, nil)
}

func TestOutboxWriter(t *testing.T) {
	t.Run("RecordEvents with valid domain event automatically extracts metadata", func(t *testing.T) {
		repo := &mockOutboxRepo{}
		writer := infraEvent.NewOutboxWriter(repo)

		ev := &event.WorkoutSessionStarted{
			SessionID: "sess-rec-1",
			UserID:    "user-rec-1",
			PlanID:    "plan-rec-1",
			StartedAt: time.Now().UTC(),
		}

		err := writer.RecordEvents(context.Background(), []any{ev})
		if err != nil {
			t.Fatalf("got err = %v, want nil", err)
		}
		if repo.savedRecord == nil {
			t.Fatal("savedRecord is nil")
		}
		if got, want := repo.savedRecord.AggregateType, "WorkoutSession"; got != want {
			t.Errorf("got AggregateType = %v, want %v", got, want)
		}
		if got, want := repo.savedRecord.AggregateID, "sess-rec-1"; got != want {
			t.Errorf("got AggregateID = %v, want %v", got, want)
		}
		if got, want := repo.savedRecord.PartitionKey, "user-rec-1"; got != want {
			t.Errorf("got PartitionKey = %v, want %v", got, want)
		}
	})

	t.Run("WriteEvents with valid domain event", func(t *testing.T) {

		repo := &mockOutboxRepo{}

		writer := infraEvent.NewOutboxWriter(repo)

		ev := &event.WorkoutSessionStarted{

			SessionID: "sess-1",

			UserID: "user-1",

			PlanID: "plan-1",

			StartedAt: time.Now().UTC(),
		}

		err := writer.WriteEvents(context.Background(), "WorkoutSession", "sess-1", []interface{}{ev})

		if err != nil {

			t.Fatalf("got err = %v, want nil", err)

		}

		if repo.savedRecord == nil {

			t.Fatal("savedRecord is nil")

		}

		if got, want := repo.savedRecord.EventType, "contracts.core.workout_execution.v1.workoutSessionStarted"; got != want {

			t.Errorf("got EventType = %v, want %v", got, want)

		}

		var envelope map[string]interface{}

		if err := json.Unmarshal(repo.savedRecord.Payload, &envelope); err != nil {

			t.Fatalf("failed to unmarshal payload: %v", err)

		}

		if got, want := envelope["type"], "contracts.core.workout_execution.v1.workoutSessionStarted"; got != want {

			t.Errorf("got envelope type = %v, want %v", got, want)

		}

		dataMap, ok := envelope["data"].(map[string]interface{})

		if !ok {

			t.Fatalf("expected data to be map[string]interface{}, got %T", envelope["data"])

		}

		if got, want := dataMap["sessionId"], "sess-1"; got != want {

			t.Errorf("got data.sessionId = %v, want %v", got, want)

		}

		if got, want := dataMap["userId"], "user-1"; got != want {
			t.Errorf("got data.userId = %v, want %v", got, want)
		}
		if got, want := dataMap["planId"], "plan-1"; got != want {
			t.Errorf("got data.planId = %v, want %v", got, want)
		}
	})

	t.Run("WriteEvents with WorkoutSessionCompleted maps planId", func(t *testing.T) {
		repo := &mockOutboxRepo{}
		writer := infraEvent.NewOutboxWriter(repo)
		ev := &event.WorkoutSessionCompleted{
			SessionID:   "sess-2",
			UserID:      "user-2",
			PlanID:      "plan-2",
			CompletedAt: time.Now().UTC(),
		}

		if err := writer.WriteEvents(context.Background(), "WorkoutSession", "sess-2", []interface{}{ev}); err != nil {
			t.Fatalf("got err = %v, want nil", err)
		}

		var envelope map[string]interface{}
		if err := json.Unmarshal(repo.savedRecord.Payload, &envelope); err != nil {
			t.Fatalf("failed to unmarshal payload: %v", err)
		}
		dataMap, ok := envelope["data"].(map[string]interface{})
		if !ok {
			t.Fatalf("expected data to be map[string]interface{}, got %T", envelope["data"])
		}
		if got, want := dataMap["planId"], "plan-2"; got != want {
			t.Errorf("got data.planId = %v, want %v", got, want)
		}
	})

	t.Run("WriteEvents with WorkoutSessionAborted maps planId", func(t *testing.T) {
		repo := &mockOutboxRepo{}
		writer := infraEvent.NewOutboxWriter(repo)
		ev := &event.WorkoutSessionAborted{
			SessionID: "sess-3",
			UserID:    "user-3",
			PlanID:    "plan-3",
			Reason:    "timeout",
			AbortedAt: time.Now().UTC(),
		}

		if err := writer.WriteEvents(context.Background(), "WorkoutSession", "sess-3", []interface{}{ev}); err != nil {
			t.Fatalf("got err = %v, want nil", err)
		}

		var envelope map[string]interface{}
		if err := json.Unmarshal(repo.savedRecord.Payload, &envelope); err != nil {
			t.Fatalf("failed to unmarshal payload: %v", err)
		}
		dataMap, ok := envelope["data"].(map[string]interface{})
		if !ok {
			t.Fatalf("expected data to be map[string]interface{}, got %T", envelope["data"])
		}
		if got, want := dataMap["planId"], "plan-3"; got != want {
			t.Errorf("got data.planId = %v, want %v", got, want)
		}
	})

	t.Run("WriteEvents with unsupported event type returns error", func(t *testing.T) {
		repo := &mockOutboxRepo{}
		writer := infraEvent.NewOutboxWriter(repo)
		genericEv := struct {
			Foo string `json:"foo"`
		}{Foo: "bar"}

		err := writer.WriteEvents(context.Background(), "Aggregate", "id-1", []interface{}{genericEv})
		if err == nil {
			t.Fatal("got nil, want unsupported event error")
		}
	})

	t.Run("WriteEvents unmarshalable payload error", func(t *testing.T) {

		repo := &mockOutboxRepo{}

		writer := infraEvent.NewOutboxWriter(repo)

		unmarshalable := make(chan int)

		err := writer.WriteEvents(context.Background(), "Aggregate", "id-1", []interface{}{unmarshalable})

		if err == nil {

			t.Fatal("got nil, want marshal error")

		}

	})

	t.Run("WriteEvents with WorkoutSessionShared", func(t *testing.T) {
		repo := &mockOutboxRepo{}
		writer := infraEvent.NewOutboxWriter(repo)

		ev := &event.WorkoutSessionShared{
			SessionID:       "s-123",
			UserID:          "u-456",
			Caption:         "Hard work pays off!",
			MediaURLs:       []string{"https://img.com/1.jpg"},
			Visibility:      "PUBLIC",
			DurationSeconds: 1800,
			TotalSets:       12,
			TotalVolumeKg:   3500.0,
			SharedAt:        time.Now().UTC(),
			WorkoutTitle:    "Bench Press",
			ExerciseCount:   1,
		}

		err := writer.WriteEvents(context.Background(), "WorkoutSession", "s-123", []interface{}{ev})
		if err != nil {
			t.Fatalf("got err = %v, want nil", err)
		}

		if repo.savedRecord == nil {
			t.Fatal("expected record to be saved")
		}

		if repo.savedRecord.EventType != "contracts.core.workout_execution.v1.workoutSessionShared" {
			t.Errorf("got EventType = %s, want workoutSessionShared", repo.savedRecord.EventType)
		}
		if repo.savedRecord.PartitionKey != "u-456" {
			t.Errorf("got PartitionKey = %s, want u-456", repo.savedRecord.PartitionKey)
		}

		var envelope map[string]interface{}
		if err := json.Unmarshal(repo.savedRecord.Payload, &envelope); err != nil {
			t.Fatalf("unmarshal envelope: %v", err)
		}
		if envelope["type"] != "contracts.core.workout_execution.v1.workoutSessionShared" {
			t.Errorf("got cloud event type %v", envelope["type"])
		}
		dataMap, ok := envelope["data"].(map[string]interface{})
		if !ok {
			t.Fatalf("expected data to be map[string]interface{}, got %T", envelope["data"])
		}
		if got, want := dataMap["workoutTitle"], "Bench Press"; got != want {
			t.Errorf("got data.workoutTitle = %v, want %v", got, want)
		}
		if got, want := dataMap["exerciseCount"], float64(1); got != want {
			t.Errorf("got data.exerciseCount = %v, want %v", got, want)
		}
	})

	t.Run("WriteEvents with SoloTrackingCompleted", func(t *testing.T) {
		repo := &mockOutboxRepo{}
		writer := infraEvent.NewOutboxWriter(repo)

		ev := &event.SoloTrackingCompleted{
			MatchID:              "match-123",
			UserID:               "user-456",
			ExerciseID:           "plank-01",
			ChallengeType:        vo.ChallengeTypeDuration,
			ConfirmedValue:       35,
			AverageFormScore:     94.5,
			TotalDurationSeconds: 35,
			CompletedAt:          time.Now().UTC(),
		}

		err := writer.WriteEvents(context.Background(), "SoloMatch", "match-123", []interface{}{ev})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if repo.savedRecord == nil {
			t.Fatal("expected record to be saved")
		}
		if repo.savedRecord.PartitionKey != "user-456" {
			t.Errorf("got partition key %s, want user-456", repo.savedRecord.PartitionKey)
		}
		if repo.savedRecord.EventType != "contracts.core.workout_execution.v1.soloTrackingCompleted" {
			t.Errorf("got event type %s", repo.savedRecord.EventType)
		}

		var envelope map[string]interface{}
		if err := json.Unmarshal(repo.savedRecord.Payload, &envelope); err != nil {
			t.Fatalf("unmarshal envelope: %v", err)
		}
		dataMap, ok := envelope["data"].(map[string]interface{})
		if !ok {
			t.Fatalf("expected data map, got %T", envelope["data"])
		}
		if dataMap["matchId"] != "match-123" || dataMap["userId"] != "user-456" {
			t.Errorf("data payload mismatch: %v", dataMap)
		}
		if dataMap["confirmedValue"] != float64(35) {
			t.Errorf("expected confirmedValue 35, got %v", dataMap["confirmedValue"])
		}
	})

	t.Run("WriteEvents with SoloTrackingAborted maps fields", func(t *testing.T) {
		repo := &mockOutboxRepo{}
		writer := infraEvent.NewOutboxWriter(repo)
		ev := &event.SoloTrackingAborted{
			MatchID:              "match-abort-1",
			UserID:               "user-abort-2",
			ExerciseID:           "exercise_plank_01",
			Reason:               "USER_FORFEITED",
			AbortedAt:            time.Now().UTC(),
			PlanID:               "plan-abort-99",
			ConfirmedValue:       10,
			TotalDurationSeconds: 10,
		}

		if err := writer.WriteEvents(context.Background(), "SoloMatch", "match-abort-1", []interface{}{ev}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if repo.savedRecord == nil {
			t.Fatal("expected record to be saved")
		}
		if repo.savedRecord.PartitionKey != "user-abort-2" {
			t.Errorf("got partition key %s, want user-abort-2", repo.savedRecord.PartitionKey)
		}
		if repo.savedRecord.EventType != "contracts.core.workout_execution.v1.soloTrackingAborted" {
			t.Errorf("got event type %s", repo.savedRecord.EventType)
		}

		var envelope map[string]interface{}
		if err := json.Unmarshal(repo.savedRecord.Payload, &envelope); err != nil {
			t.Fatalf("unmarshal envelope: %v", err)
		}
		dataMap, ok := envelope["data"].(map[string]interface{})
		if !ok {
			t.Fatalf("expected data map, got %T", envelope["data"])
		}
		if dataMap["matchId"] != "match-abort-1" || dataMap["userId"] != "user-abort-2" {
			t.Errorf("data payload mismatch: %v", dataMap)
		}
		if dataMap["reason"] != "USER_FORFEITED" {
			t.Errorf("expected reason USER_FORFEITED, got %v", dataMap["reason"])
		}
		if dataMap["planId"] != "plan-abort-99" {
			t.Errorf("expected planId plan-abort-99, got %v", dataMap["planId"])
		}
	})

	t.Run("WriteEvents repo save error", func(t *testing.T) {
		repo := &mockOutboxRepo{saveErr: errors.New("db error")}
		writer := infraEvent.NewOutboxWriter(repo)
		ev := event.WorkoutSessionStarted{SessionID: "sess-1"}
		err := writer.WriteEvents(context.Background(), "WorkoutSession", "sess-1", []interface{}{ev})
		if err == nil {
			t.Fatal("got nil, want error")
		}
	})
}
