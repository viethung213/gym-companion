package consumer_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/segmentio/kafka-go"
	workoutexecutionv1event "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/workout_execution/v1/event"
	"github.com/viethung213/gym-companion/internal/social/application/command"
	"github.com/viethung213/gym-companion/internal/social/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/social/domain/repository"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
	socialConsumer "github.com/viethung213/gym-companion/internal/social/transport/consumer"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type mockFeedRepoForConsumer struct {
	items map[string]*aggregate.FeedItem
}

func (m *mockFeedRepoForConsumer) Create(ctx context.Context, item *aggregate.FeedItem) error {
	m.items[item.ID()] = item
	return nil
}

func (m *mockFeedRepoForConsumer) GetByID(ctx context.Context, id string) (*aggregate.FeedItem, error) {
	return m.items[id], nil
}

func (m *mockFeedRepoForConsumer) GetByIDs(ctx context.Context, ids []string) ([]*aggregate.FeedItem, error) {
	var res []*aggregate.FeedItem
	for _, id := range ids {
		if it, ok := m.items[id]; ok {
			res = append(res, it)
		}
	}
	return res, nil
}

func (m *mockFeedRepoForConsumer) GetTrendingCandidateIDs(ctx context.Context, limit, hours int) ([]string, error) {
	ids := make([]string, 0, len(m.items))
	for id := range m.items {
		ids = append(ids, id)
	}
	return ids, nil
}

func (m *mockFeedRepoForConsumer) GetPublicFeedItems(ctx context.Context, limit int, cursor string) ([]*aggregate.FeedItem, string, error) {
	res := make([]*aggregate.FeedItem, 0, len(m.items))
	for _, it := range m.items {
		res = append(res, it)
	}
	return res, "", nil
}

func (m *mockFeedRepoForConsumer) Delete(ctx context.Context, id, userID string) error {
	delete(m.items, id)
	return nil
}

func (m *mockFeedRepoForConsumer) GetByUserID(ctx context.Context, userID string, visibilities []vo.Visibility, limit int, cursor string) ([]*aggregate.FeedItem, string, error) {
	return nil, "", nil
}

func (m *mockFeedRepoForConsumer) GetByAuthorIDs(ctx context.Context, viewerID string, authorIDs []string, limit int, cursor string) ([]*aggregate.FeedItem, string, error) {
	return nil, "", nil
}

func (m *mockFeedRepoForConsumer) CountByUserID(ctx context.Context, userID string) (int32, error) {
	return int32(len(m.items)), nil
}

func (m *mockFeedRepoForConsumer) UpdateReactionCount(ctx context.Context, id string, delta int) error {
	return nil
}

func (m *mockFeedRepoForConsumer) UpdateCommentCount(ctx context.Context, id string, delta int) error {
	return nil
}

func (m *mockFeedRepoForConsumer) SearchPosts(ctx context.Context, filter repository.SearchPostsFilter) ([]*aggregate.FeedItem, string, int32, error) {
	return nil, "", 0, nil
}

type mockTxForWorkoutConsumer struct{}

func (m *mockTxForWorkoutConsumer) WithTransaction(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

func TestWorkoutSharedConsumer_ProcessMessage(t *testing.T) {
	feedRepo := &mockFeedRepoForConsumer{items: make(map[string]*aggregate.FeedItem)}
	tx := &mockTxForWorkoutConsumer{}
	ingestHandler := command.NewIngestWorkoutActivityHandler(feedRepo, tx)
	consumer := socialConsumer.NewWorkoutSharedConsumer(nil, ingestHandler, nil, tx)

	data := &workoutexecutionv1event.WorkoutSessionShared{
		SessionId:       "sess-123",
		UserId:          "u-athlete-1",
		WorkoutTitle:    "Bench Press",
		Caption:         "Felt awesome today!",
		MediaUrls:       []string{"https://media.com/workout.jpg"},
		Visibility:      "PUBLIC",
		DurationSeconds: 3600,
		TotalSets:       18,
		TotalVolumeKg:   5200.5,
		SharedAt:        timestamppb.New(time.Now().UTC()),
		ExerciseCount:   1,
	}
	dataBytes, _ := protojson.Marshal(data)

	cloudEvent := map[string]any{
		"specversion":     "1.0",
		"id":              "evt-shared-1",
		"source":          "services/workout-service",
		"type":            "contracts.core.workout_execution.v1.workoutSessionShared",
		"datacontenttype": "application/json",
		"data":            json.RawMessage(dataBytes),
	}
	envelopeBytes, _ := json.Marshal(cloudEvent)

	msg := kafka.Message{
		Key:   []byte("u-athlete-1"),
		Value: envelopeBytes,
	}

	err := consumer.ProcessMessage(context.Background(), msg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(feedRepo.items) != 1 {
		t.Fatalf("expected 1 feed item ingested, got %d", len(feedRepo.items))
	}

	for _, item := range feedRepo.items {
		if item.UserID() != "u-athlete-1" {
			t.Errorf("expected user id u-athlete-1, got %s", item.UserID())
		}
		if item.Caption() != "Felt awesome today!" {
			t.Errorf("expected caption, got %s", item.Caption())
		}
		if item.WorkoutData().WorkoutTitle() != "Bench Press" {
			t.Errorf("expected WorkoutTitle 'Bench Press', got %s", item.WorkoutData().WorkoutTitle())
		}
		if item.WorkoutData().ExerciseCount() != 1 {
			t.Errorf("expected ExerciseCount 1, got %d", item.WorkoutData().ExerciseCount())
		}
	}
}

func TestWorkoutSharedConsumer_KeepsChosenVisibility(t *testing.T) {
	tests := []struct {
		name       string
		visibility string
		want       vo.Visibility
	}{
		{name: "public", visibility: "PUBLIC", want: vo.VisibilityPublic},
		{name: "followers only", visibility: "FOLLOWERS_ONLY", want: vo.VisibilityFollowersOnly},
		{name: "private", visibility: "PRIVATE", want: vo.VisibilityPrivate},
		{name: "unset defaults to public", visibility: "", want: vo.VisibilityPublic},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			feedRepo := &mockFeedRepoForConsumer{items: make(map[string]*aggregate.FeedItem)}
			tx := &mockTxForWorkoutConsumer{}
			handler := command.NewIngestWorkoutActivityHandler(feedRepo, tx)
			consumer := socialConsumer.NewWorkoutSharedConsumer(nil, handler, nil, tx)

			data, err := protojson.Marshal(&workoutexecutionv1event.WorkoutSessionShared{
				SessionId:    "sess-123",
				UserId:       "u-athlete-1",
				WorkoutTitle: "Bench Press",
				Visibility:   tt.visibility,
				SharedAt:     timestamppb.New(time.Now().UTC()),
			})
			if err != nil {
				t.Fatalf("marshal event: %v", err)
			}
			envelope, err := json.Marshal(map[string]any{
				"id":   "evt-shared-1",
				"type": "contracts.core.workout_execution.v1.workoutSessionShared",
				"data": json.RawMessage(data),
			})
			if err != nil {
				t.Fatalf("marshal envelope: %v", err)
			}

			if err := consumer.ProcessMessage(context.Background(), kafka.Message{Value: envelope}); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(feedRepo.items) != 1 {
				t.Fatalf("expected 1 feed item, got %d", len(feedRepo.items))
			}
			for _, item := range feedRepo.items {
				if item.Visibility() != tt.want {
					t.Errorf("visibility = %s, want %s", item.Visibility(), tt.want)
				}
			}
		})
	}
}

func TestWorkoutSharedConsumer_StartCancellation(t *testing.T) {
	consumer := socialConsumer.NewWorkoutSharedConsumer(nil, nil, nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	done := make(chan struct{})
	go func() {
		consumer.Start(ctx)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatalf("consumer did not stop upon cancelled context")
	}
}

func TestWorkoutSharedConsumer_EdgeCases(t *testing.T) {
	consumer := socialConsumer.NewWorkoutSharedConsumer(nil, nil, nil, nil)

	// Invalid JSON
	err := consumer.ProcessMessage(context.Background(), kafka.Message{
		Value: []byte("{not-json"),
	})
	if err == nil {
		t.Errorf("expected error for invalid json, got nil")
	}

	// Ignored Event Type
	b, _ := json.Marshal(map[string]any{"type": "other.event"})
	err = consumer.ProcessMessage(context.Background(), kafka.Message{Value: b})
	if err != nil {
		t.Errorf("expected nil for ignored event type, got %v", err)
	}
}
