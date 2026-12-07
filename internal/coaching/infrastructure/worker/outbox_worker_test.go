package worker_test

import (
	"context"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/infrastructure/worker"
)

type mockCoachingOutboxRepo struct {
	records           []*port.OutboxRecord
	processBatchCalls int
}

func (m *mockCoachingOutboxRepo) Save(_ context.Context, record *port.OutboxRecord) error {
	m.records = append(m.records, record)
	return nil
}

func (m *mockCoachingOutboxRepo) FetchUnpublished(_ context.Context, _ int) ([]*port.OutboxRecord, error) {
	return m.records, nil
}

func (m *mockCoachingOutboxRepo) ClaimBatch(_ context.Context, _ int, _ time.Duration) ([]*port.OutboxRecord, error) {
	return m.records, nil
}

func (m *mockCoachingOutboxRepo) MarkPublished(_ context.Context, _ []string) error {
	return nil
}

func (m *mockCoachingOutboxRepo) ProcessBatch(
	ctx context.Context,
	_ int,
	publishFn func(ctx context.Context, records []*port.OutboxRecord) error,
) error {
	m.processBatchCalls++
	if len(m.records) > 0 {
		return publishFn(ctx, m.records)
	}
	return nil
}

func (m *mockCoachingOutboxRepo) ClaimEvent(_ context.Context, _, _ string, _ []byte) (bool, error) {
	return true, nil
}

func (m *mockCoachingOutboxRepo) CompleteEvent(_ context.Context, _ string) error {
	return nil
}

func (m *mockCoachingOutboxRepo) ReleaseEvent(_ context.Context, _ string) error {
	return nil
}

type mockCoachingPublisher struct {
	publishedCount int
}

func (m *mockCoachingPublisher) PublishBatch(_ context.Context, records []*port.OutboxRecord) error {
	m.publishedCount += len(records)
	return nil
}

func (m *mockCoachingPublisher) Close() error {
	return nil
}

func TestOutboxWorker_PublishesBatch(t *testing.T) {
	t.Parallel()

	outboxRepo := &mockCoachingOutboxRepo{
		records: []*port.OutboxRecord{
			{ID: "1", EventID: "e1", EventType: "test.event", Payload: []byte("{}"), PartitionKey: "u1"},
		},
	}
	publisher := &mockCoachingPublisher{}

	w := worker.NewOutboxWorker(outboxRepo, publisher, 10*time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	w.Start(ctx)

	if publisher.publishedCount < 1 {
		t.Errorf("got publishedCount %d, want >= 1", publisher.publishedCount)
	}
}

func TestOutboxWorker_NilPublisherDoesNotProcessBatch(t *testing.T) {
	t.Parallel()

	outboxRepo := &mockCoachingOutboxRepo{
		records: []*port.OutboxRecord{
			{ID: "1", EventID: "e1", EventType: "test.event", Payload: []byte("{}"), PartitionKey: "u1"},
		},
	}

	w := worker.NewOutboxWorker(outboxRepo, nil, 10*time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	w.Start(ctx)

	if outboxRepo.processBatchCalls != 0 {
		t.Errorf("got processBatchCalls %d, want 0 when publisher is nil", outboxRepo.processBatchCalls)
	}
}
