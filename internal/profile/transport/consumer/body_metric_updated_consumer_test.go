//go:build unit

package consumer_test

import (
	"context"
	"testing"

	"github.com/segmentio/kafka-go"
	"github.com/viethung213/gym-companion/internal/profile/application/command"
	"github.com/viethung213/gym-companion/internal/profile/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/profile/domain/vo"
	"github.com/viethung213/gym-companion/internal/profile/transport/consumer"
)

type mockEventRecorder struct {
	recorded []any
}

func (m *mockEventRecorder) RecordEvents(_ context.Context, events []any) error {
	m.recorded = append(m.recorded, events...)
	return nil
}

func newTestProfile(t *testing.T, userID string, weightKg float64) *aggregate.UserProfile {
	t.Helper()

	bio, err := vo.NewBiologicalMetrics(weightKg, 175, 25, "male")
	if err != nil {
		t.Fatalf("create biological metrics: %v", err)
	}
	profile, err := aggregate.NewUserProfile(
		userID,
		bio,
		"beginner",
		[]string{"muscle_gain"},
		nil,
		nil,
		nil,
		"balanced",
		0,
		0,
		nil,
	)
	if err != nil {
		t.Fatalf("create user profile: %v", err)
	}
	profile.PopEvents()
	return profile
}

func TestBodyMetricUpdatedConsumer_ProcessMessage(t *testing.T) {
	tests := []struct {
		name           string
		seedProfile    bool
		preProcessedID string
		payload        string
		wantErr        bool
		wantWeightKg   float64
		wantProcessed  bool
		wantEvents     int
	}{
		{
			name:        "valid camelCase BodyMetricUpdated updates profile and logs metric",
			seedProfile: true,
			payload: `{
				"specversion": "1.0",
				"id": "evt-bm-1",
				"source": "services/workout-execution-service",
				"type": "contracts.core.workout_execution.v1.bodyMetricUpdated",
				"time": "2026-04-15T10:30:00Z",
				"datacontenttype": "application/json",
				"data": {
					"userId": "user-1",
					"weightKg": 74.5,
					"recordedAt": "2026-04-15T10:30:00Z"
				}
			}`,
			wantErr:       false,
			wantWeightKg:  74.5,
			wantProcessed: true,
			wantEvents:    1,
		},
		{
			name:           "duplicate event is skipped idempotently",
			seedProfile:    true,
			preProcessedID: "evt-bm-dup",
			payload: `{
				"specversion": "1.0",
				"id": "evt-bm-dup",
				"type": "contracts.core.workout_execution.v1.bodyMetricUpdated",
				"data": {"userId": "user-1", "weightKg": 76.0}
			}`,
			wantErr:       false,
			wantWeightKg:  70.0,
			wantProcessed: true,
			wantEvents:    0,
		},
		{
			name:        "unrelated event on shared topic is ignored",
			seedProfile: true,
			payload: `{
				"specversion": "1.0",
				"id": "evt-other-1",
				"type": "contracts.core.workout_execution.v1.workoutSessionCompleted",
				"data": {"sessionId": "s-1", "userId": "user-1"}
			}`,
			wantErr:       false,
			wantWeightKg:  70.0,
			wantProcessed: false,
			wantEvents:    0,
		},
		{
			name:        "non-positive weight is skipped without error",
			seedProfile: true,
			payload: `{
				"specversion": "1.0",
				"id": "evt-bm-zero",
				"type": "contracts.core.workout_execution.v1.bodyMetricUpdated",
				"data": {"userId": "user-1", "weightKg": 0}
			}`,
			wantErr:       false,
			wantWeightKg:  70.0,
			wantProcessed: false,
			wantEvents:    0,
		},
		{
			name:        "missing user profile returns error for retry",
			seedProfile: false,
			payload: `{
				"specversion": "1.0",
				"id": "evt-bm-missing",
				"type": "contracts.core.workout_execution.v1.bodyMetricUpdated",
				"data": {"userId": "unknown-user", "weightKg": 72.0}
			}`,
			wantErr:       true,
			wantProcessed: false,
			wantEvents:    0,
		},
		{
			name:        "invalid json returns error",
			seedProfile: true,
			payload:     `not-json`,
			wantErr:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			userRepo := &mockUserRepo{profiles: make(map[string]*aggregate.UserProfile)}
			if tt.seedProfile {
				userRepo.profiles["user-1"] = newTestProfile(t, "user-1", 70.0)
			}
			outboxLogRepo := &mockOutboxLogRepo{processed: make(map[string]bool)}
			if tt.preProcessedID != "" {
				outboxLogRepo.processed[tt.preProcessedID] = true
			}
			recorder := &mockEventRecorder{}
			txManager := &mockTxManager{}

			handler := command.NewLogPeriodicMetricsHandler(userRepo, recorder, txManager)
			c := consumer.NewBodyMetricUpdatedConsumer(nil, handler, outboxLogRepo)

			err := c.ProcessMessage(context.Background(), kafka.Message{Value: []byte(tt.payload)})
			if (err != nil) != tt.wantErr {
				t.Fatalf("got err = %v, wantErr = %v", err, tt.wantErr)
			}

			if tt.seedProfile {
				gotWeight := userRepo.profiles["user-1"].BiologicalMetrics().WeightKg()
				if tt.wantWeightKg > 0 && gotWeight != tt.wantWeightKg {
					t.Errorf("got weightKg = %v, want %v", gotWeight, tt.wantWeightKg)
				}
			}
			if got := len(recorder.recorded); got != tt.wantEvents {
				t.Errorf("got %d recorded events, want %d", got, tt.wantEvents)
			}
			if tt.wantProcessed && len(outboxLogRepo.processed) == 0 {
				t.Errorf("got empty outboxLogRepo.processed, want event marked processed")
			}
		})
	}
}
