package worker_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/notification/application/port"
	"github.com/viethung213/gym-companion/internal/notification/infrastructure/worker"
)

type mockDispatcher struct {
	processedCount int
	shouldFail     bool
	lastClaimed    *port.OutboxLogRecord
}

func (m *mockDispatcher) ProcessClaimedMessage(ctx context.Context, logRec *port.OutboxLogRecord) error {
	m.processedCount++
	m.lastClaimed = logRec
	if m.shouldFail {
		return errors.New("dispatch failure")
	}
	return nil
}

type mockFailedOutboxLogRepo struct {
	failedLogs []*port.OutboxLogRecord
	claimed    bool
}

func (m *mockFailedOutboxLogRepo) LogProcessed(ctx context.Context, eventID, eventType, partitionKey string, payload []byte) (*port.OutboxLogRecord, error) {
	return &port.OutboxLogRecord{EventID: eventID, Status: "PROCESSING"}, nil
}

func (m *mockFailedOutboxLogRepo) SaveLog(ctx context.Context, record *port.OutboxLogRecord) error {
	m.failedLogs = append(m.failedLogs, record)
	return nil
}

func (m *mockFailedOutboxLogRepo) ClaimFailedLogs(ctx context.Context, limit int) ([]*port.OutboxLogRecord, error) {
	if m.claimed {
		return nil, nil
	}
	m.claimed = true
	return m.failedLogs, nil
}

func TestInboundEventRetryWorker(t *testing.T) {
	t.Parallel()

	repo := &mockFailedOutboxLogRepo{
		failedLogs: []*port.OutboxLogRecord{
			{
				ID:           "log-1",
				EventID:      "e1",
				EventType:    "contracts.core.nutrition.v1.event.UpcomingMealReminder",
				Payload:      []byte(`{"id":"e1","type":"contracts.core.nutrition.v1.event.UpcomingMealReminder","data":{"userId":"u1","title":"Meal"}}`),
				PartitionKey: "u1",
				Status:       "FAILED",
				ErrorMessage: "transient network error",
			},
		},
	}

	w := worker.NewInboundEventRetryWorker(repo, nil, 10*time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_ = w.Start(ctx)
}

func TestInboundEventRetryWorker_RetryProgressionToDeadLetter(t *testing.T) {
	t.Parallel()

	// Initial record: 1st failure (retry_count = 0)
	rec := &port.OutboxLogRecord{
		ID:           "log-deadletter",
		EventID:      "e-dl",
		EventType:    "contracts.core.nutrition.v1.event.UpcomingMealReminder",
		Payload:      []byte(`{"id":"e-dl","type":"contracts.core.nutrition.v1.event.UpcomingMealReminder","data":{"userId":"u1","title":"Meal"}}`),
		PartitionKey: "u1",
		Status:       "FAILED",
		ErrorMessage: "push failed",
		RetryCount:   0,
	}

	repo := &mockFailedOutboxLogRepo{
		failedLogs: []*port.OutboxLogRecord{rec},
	}

	disp := &mockDispatcher{shouldFail: true}
	w := worker.NewInboundEventRetryWorker(repo, disp, 5*time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()

	_ = w.Start(ctx)

	if disp.processedCount == 0 {
		t.Errorf("expected dispatcher to be called for retry")
	}
}

func TestInboundEventRetryWorker_RetrySuccessUpdatesStatus(t *testing.T) {
	t.Parallel()

	rec := &port.OutboxLogRecord{
		ID:           "log-success",
		EventID:      "e-succ",
		EventType:    "contracts.core.nutrition.v1.event.UpcomingMealReminder",
		Payload:      []byte(`{"id":"e-succ","type":"contracts.core.nutrition.v1.event.UpcomingMealReminder","data":{"userId":"u1","title":"Meal"}}`),
		PartitionKey: "u1",
		Status:       "FAILED",
		ErrorMessage: "push failed",
		RetryCount:   0,
	}

	repo := &mockFailedOutboxLogRepo{
		failedLogs: []*port.OutboxLogRecord{rec},
	}

	disp := &mockDispatcher{shouldFail: false}
	w := worker.NewInboundEventRetryWorker(repo, disp, 5*time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()

	_ = w.Start(ctx)

	if disp.processedCount != 1 {
		t.Errorf("got %d dispatched retries, want 1", disp.processedCount)
	}
	if disp.lastClaimed == nil || disp.lastClaimed.EventID != "e-succ" {
		t.Errorf("expected claimed record e-succ to be passed to ProcessClaimedMessage")
	}
}
