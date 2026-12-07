package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/solo_match/application/port"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const defaultOutboxMaxRetries = 3

type GORMOutboxRepository struct {
	db *gorm.DB
}

var _ port.OutboxRepository = (*GORMOutboxRepository)(nil)

func NewGORMOutboxRepository(db *gorm.DB) *GORMOutboxRepository {
	return &GORMOutboxRepository{db: db}
}

// Save (Application Port) lưu 1 bản ghi OutboxRecord
func (r *GORMOutboxRepository) Save(ctx context.Context, record *port.OutboxRecord) error {
	if record == nil {
		return errors.New("nil outbox record")
	}

	id := record.ID
	if id == "" {
		id = uuid.New().String()
	}
	eventID := record.EventID
	if eventID == "" {
		eventID = uuid.New().String()
	}

	createdAt := record.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	m := OutboxModel{
		ID:            id,
		EventID:       eventID,
		AggregateType: record.AggregateType,
		AggregateID:   record.AggregateID,
		EventType:     record.EventType,
		Payload:       record.Payload,
		PartitionKey:  record.PartitionKey,
		CreatedAt:     createdAt,
		Published:     record.Published,
		PublishedAt:   record.PublishedAt,
		Status:        "PENDING",
		MaxRetries:    defaultOutboxMaxRetries,
	}

	db := GetDB(ctx, r.db)
	err := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "event_id"}},
		DoNothing: true,
	}).Create(&m).Error
	if err != nil {
		return fmt.Errorf("create outbox record: %w", err)
	}
	return nil
}

// FetchUnpublished lấy danh sách sự kiện chưa publish
func (r *GORMOutboxRepository) FetchUnpublished(ctx context.Context, limit int) ([]*port.OutboxRecord, error) {
	if limit <= 0 {
		limit = 100
	}

	db := GetDB(ctx, r.db)
	var models []OutboxModel
	if err := db.Where("published = ?", false).Order("created_at ASC").Limit(limit).Find(&models).Error; err != nil {
		return nil, fmt.Errorf("fetch unpublished outbox events: %w", err)
	}

	records := make([]*port.OutboxRecord, 0, len(models))
	for i := range models {
		m := &models[i]
		records = append(records, &port.OutboxRecord{
			ID:            m.ID,
			EventID:       m.EventID,
			AggregateType: m.AggregateType,
			AggregateID:   m.AggregateID,
			EventType:     m.EventType,
			Payload:       m.Payload,
			PartitionKey:  m.PartitionKey,
			Published:     m.Published,
			CreatedAt:     m.CreatedAt,
			PublishedAt:   m.PublishedAt,
		})
	}
	return records, nil
}

// ClaimBatch khóa và lấy một batch sự kiện bằng cơ chế FOR UPDATE SKIP LOCKED
// Đảm bảo không xảy ra lock contention khi nhiều worker chạy song song
func (r *GORMOutboxRepository) ClaimBatch(ctx context.Context, limit int, lockDuration time.Duration) ([]*port.OutboxRecord, error) {
	if limit <= 0 {
		limit = 100
	}
	if lockDuration <= 0 {
		lockDuration = 30 * time.Second
	}

	db := GetDB(ctx, r.db)
	now := time.Now().UTC()
	lockedUntil := now.Add(lockDuration)

	var claimedModels []OutboxModel
	err := db.Transaction(func(tx *gorm.DB) error {
		var models []OutboxModel

		// SELECT ... FOR UPDATE SKIP LOCKED:
		// Khóa các dòng được chọn, worker khác sẽ BỎ QUA (skip) các dòng này để xử lý các dòng khác song song.
		err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where(
				"published = ? AND (status = 'PENDING' OR (status = 'PROCESSING' AND (locked_until IS NULL OR locked_until < ?)))",
				false,
				now,
			).
			Order("created_at ASC").
			Limit(limit).
			Find(&models).Error
		if err != nil {
			return err
		}

		if len(models) == 0 {
			return nil
		}

		ids := make([]string, len(models))
		for i := range models {
			ids[i] = models[i].ID
		}

		// Đánh dấu trạng thái PROCESSING và gia hạn locked_until
		if err := tx.Model(&OutboxModel{}).Where("id IN ?", ids).
			Updates(map[string]any{
				"status":       "PROCESSING",
				"locked_until": lockedUntil,
			}).Error; err != nil {
			return err
		}

		claimedModels = models
		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("claim batch outbox events: %w", err)
	}

	records := make([]*port.OutboxRecord, 0, len(claimedModels))
	for i := range claimedModels {
		m := &claimedModels[i]
		records = append(records, &port.OutboxRecord{
			ID:            m.ID,
			EventID:       m.EventID,
			AggregateType: m.AggregateType,
			AggregateID:   m.AggregateID,
			EventType:     m.EventType,
			Payload:       m.Payload,
			PartitionKey:  m.PartitionKey,
			Published:     m.Published,
			CreatedAt:     m.CreatedAt,
			PublishedAt:   m.PublishedAt,
		})
	}
	return records, nil
}

// MarkAsPublished đánh dấu đã publish thành công
func (r *GORMOutboxRepository) MarkAsPublished(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	now := time.Now().UTC()
	err := GetDB(ctx, r.db).Model(&OutboxModel{}).Where("id IN ?", ids).
		Updates(map[string]any{
			"published":    true,
			"published_at": &now,
			"status":       "PUBLISHED",
			"locked_until": nil,
		}).Error
	if err != nil {
		return fmt.Errorf("mark outbox as published: %w", err)
	}
	return nil
}

func (r *GORMOutboxRepository) MarkAsFailed(ctx context.Context, ids []string, lastErr error) error {
	if len(ids) == 0 {
		return nil
	}
	errMsg := ""
	if lastErr != nil {
		errMsg = lastErr.Error()
	}
	err := GetDB(ctx, r.db).Model(&OutboxModel{}).
		Where("id IN ?", ids).
		Updates(map[string]any{
			"retry_count":  gorm.Expr("retry_count + 1"),
			"last_error":   errMsg,
			"locked_until": nil,
			"status": gorm.Expr(
				"CASE WHEN retry_count + 1 >= max_retries THEN 'DEAD_LETTER' ELSE 'PENDING' END",
			),
		}).Error
	if err != nil {
		return fmt.Errorf("mark outbox as failed: %w", err)
	}
	return nil
}

func (r *GORMOutboxRepository) ReleaseClaims(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return GetDB(ctx, r.db).Model(&OutboxModel{}).
		Where("id IN ?", ids).
		Updates(map[string]any{
			"status":       "PENDING",
			"locked_until": nil,
		}).Error
}

// ProcessBatch claims unpublished outbox events, invokes publishFn with the batch outside
// the database transaction, and marks the batch as published or failed upon completion.
func (r *GORMOutboxRepository) ProcessBatch(
	ctx context.Context,
	limit int,
	publishFn func(ctx context.Context, records []*port.OutboxRecord) error,
) error {
	records, err := r.ClaimBatch(ctx, limit, 30*time.Second)
	if err != nil {
		return err
	}
	if len(records) == 0 {
		return nil
	}

	ids := make([]string, len(records))
	for i, rec := range records {
		ids[i] = rec.ID
	}

	if pubErr := publishFn(ctx, records); pubErr != nil {
		cleanupCtx := ctx
		if ctx.Err() != nil {
			var cancel context.CancelFunc
			cleanupCtx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
		}

		if errors.Is(pubErr, context.Canceled) || ctx.Err() != nil {
			_ = r.ReleaseClaims(cleanupCtx, ids)
			return fmt.Errorf("publish outbox batch interrupted by shutdown: %w", pubErr)
		}

		if failErr := r.MarkAsFailed(cleanupCtx, ids, pubErr); failErr != nil {
			return fmt.Errorf("publish outbox batch: %w; mark failed: %w", pubErr, failErr)
		}
		return fmt.Errorf("publish outbox batch: %w", pubErr)
	}

	return r.MarkAsPublished(ctx, ids)
}
