package worker_test

import (
	"context"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/nutrition/application/port"
	"github.com/viethung213/gym-companion/internal/nutrition/infrastructure/worker"
)

type mockNutritionOutboxRepo struct {
	records           []port.OutboxRecord
	processBatchCalls int
}

func (m *mockNutritionOutboxRepo) Save(_ context.Context, record *port.OutboxRecord) error {
	if record != nil {
		m.records = append(m.records, *record)
	}
	return nil
}

func (m *mockNutritionOutboxRepo) SaveEvent(_ context.Context, _, _, _ string, _ interface{}) error {
	return nil
}

func (m *mockNutritionOutboxRepo) FetchUnpublished(_ context.Context, _ int) ([]port.OutboxRecord, error) {
	return m.records, nil
}

func (m *mockNutritionOutboxRepo) ClaimBatch(_ context.Context, _ int, _ time.Duration) ([]port.OutboxRecord, error) {
	return m.records, nil
}

func (m *mockNutritionOutboxRepo) MarkAsPublished(_ context.Context, _ []string) error {
	return nil
}

func (m *mockNutritionOutboxRepo) ProcessBatch(
	ctx context.Context,
	_ int,
	publishFn func(ctx context.Context, records []port.OutboxRecord) error,
) error {
	m.processBatchCalls++
	if len(m.records) > 0 {
		return publishFn(ctx, m.records)
	}
	return nil
}

type mockNutritionPublisher struct {
	publishedCount int
}

func (m *mockNutritionPublisher) PublishBatch(_ context.Context, records []port.OutboxRecord) error {
	m.publishedCount += len(records)
	return nil
}

func (m *mockNutritionPublisher) Close() error {
	return nil
}

func TestOutboxWorker_PublishesBatch(t *testing.T) {
	t.Parallel()

	outboxRepo := &mockNutritionOutboxRepo{
		records: []port.OutboxRecord{
			{ID: "1", EventID: "e1", EventType: "test.event", Payload: []byte("{}"), PartitionKey: "u1"},
		},
	}
	publisher := &mockNutritionPublisher{}

	w := worker.NewOutboxWorker(outboxRepo, nil, publisher, 10*time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_ = w.Start(ctx)

	if publisher.publishedCount < 1 {
		t.Errorf("got publishedCount %d, want >= 1", publisher.publishedCount)
	}
}

func TestOutboxWorker_NilPublisherDoesNotProcessBatch(t *testing.T) {
	t.Parallel()

	outboxRepo := &mockNutritionOutboxRepo{
		records: []port.OutboxRecord{
			{ID: "1", EventID: "e1", EventType: "test.event", Payload: []byte("{}"), PartitionKey: "u1"},
		},
	}

	w := worker.NewOutboxWorker(outboxRepo, nil, nil, 10*time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_ = w.Start(ctx)

	if outboxRepo.processBatchCalls != 0 {
		t.Errorf("got processBatchCalls %d, want 0 when publisher is nil", outboxRepo.processBatchCalls)
	}
}
