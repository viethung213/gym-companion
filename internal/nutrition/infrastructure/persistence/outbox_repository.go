package persistence

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/nutrition/application/port"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const defaultOutboxMaxRetries = 3

type PostgresOutboxRepository struct {
	db *gorm.DB
}

var _ port.OutboxRepository = (*PostgresOutboxRepository)(nil)

func NewPostgresOutboxRepository(db *gorm.DB) *PostgresOutboxRepository {
	return &PostgresOutboxRepository{db: db}
}

func (r *PostgresOutboxRepository) Save(ctx context.Context, record *port.OutboxRecord) error {
	createdAt := record.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	gormRecord := &GormOutbox{
		ID:            record.ID,
		EventID:       record.EventID,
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
	if err := db.Create(gormRecord).Error; err != nil {
		return fmt.Errorf("outbox repo save record: %w", err)
	}
	return nil
}

func (r *PostgresOutboxRepository) SaveEvent(ctx context.Context, eventID, eventType, partitionKey string, payload interface{}) error {
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("outbox repo marshal payload: %w", err)
	}

	record := &port.OutboxRecord{
		ID:           eventID,
		EventID:      eventID,
		EventType:    eventType,
		Payload:      payloadBytes,
		PartitionKey: partitionKey,
	}

	return r.Save(ctx, record)
}

func (r *PostgresOutboxRepository) FetchUnpublished(ctx context.Context, limit int) ([]port.OutboxRecord, error) {
	var gormRecords []GormOutbox
	db := GetDB(ctx, r.db)
	if err := db.Where("published = ?", false).Order("created_at ASC").Limit(limit).Find(&gormRecords).Error; err != nil {
		return nil, fmt.Errorf("outbox repo fetch unpublished: %w", err)
	}

	result := make([]port.OutboxRecord, 0, len(gormRecords))
	for i := range gormRecords {
		rec := &gormRecords[i]
		result = append(result, port.OutboxRecord{
			ID:            rec.ID,
			EventID:       rec.EventID,
			AggregateType: rec.AggregateType,
			AggregateID:   rec.AggregateID,
			EventType:     rec.EventType,
			Payload:       rec.Payload,
			PartitionKey:  rec.PartitionKey,
			CreatedAt:     rec.CreatedAt,
			Published:     rec.Published,
			PublishedAt:   rec.PublishedAt,
		})
	}
	return result, nil
}

func (r *PostgresOutboxRepository) ClaimBatch(
	ctx context.Context,
	limit int,
	lockDuration time.Duration,
) ([]port.OutboxRecord, error) {
	if limit <= 0 {
		limit = 100
	}
	if lockDuration <= 0 {
		lockDuration = 30 * time.Second
	}

	var records []port.OutboxRecord
	now := time.Now()
	lockedUntil := now.Add(lockDuration)

	db := GetDB(ctx, r.db)
	err := db.Transaction(func(tx *gorm.DB) error {
		var models []GormOutbox
		err := tx.
			Clauses(clause.Locking{
				Strength: "UPDATE",
				Options:  "SKIP LOCKED",
			}).
			Where(
				"published = ? AND (status = 'PENDING' OR (status = 'PROCESSING' AND (locked_until IS NULL OR locked_until < ?)))",
				false,
				now,
			).
			Order("created_at ASC").
			Limit(limit).
			Find(&models).
			Error

		if err != nil {
			return fmt.Errorf("fetch unpublished outbox events for update: %w", err)
		}

		if len(models) == 0 {
			return nil
		}

		records = make([]port.OutboxRecord, 0, len(models))
		ids := make([]string, 0, len(models))
		for i := range models {
			m := &models[i]
			records = append(records, port.OutboxRecord{
				ID:            m.ID,
				EventID:       m.EventID,
				AggregateType: m.AggregateType,
				AggregateID:   m.AggregateID,
				EventType:     m.EventType,
				Payload:       m.Payload,
				PartitionKey:  m.PartitionKey,
				CreatedAt:     m.CreatedAt,
				Published:     m.Published,
				PublishedAt:   m.PublishedAt,
			})
			ids = append(ids, m.ID)
		}

		err = tx.Model(&GormOutbox{}).
			Where("id IN ?", ids).
			Updates(map[string]interface{}{
				"status":       "PROCESSING",
				"locked_until": lockedUntil,
			}).
			Error

		if err != nil {
			return fmt.Errorf("claim outbox records: %w", err)
		}

		return nil
	})

	if err != nil {
		return nil, err
	}
	return records, nil
}

func (r *PostgresOutboxRepository) MarkAsPublished(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	db := GetDB(ctx, r.db)
	now := time.Now()
	err := db.Model(&GormOutbox{}).
		Where("id IN ?", ids).
		Updates(map[string]interface{}{
			"published":    true,
			"published_at": sql.NullTime{Time: now, Valid: true},
			"status":       "PUBLISHED",
			"locked_until": nil,
		}).Error
	if err != nil {
		return fmt.Errorf("mark outbox records as published: %w", err)
	}
	return nil
}

func (r *PostgresOutboxRepository) MarkPublished(ctx context.Context, eventID string) error {
	return r.MarkAsPublished(ctx, []string{eventID})
}

func (r *PostgresOutboxRepository) MarkAsFailed(ctx context.Context, ids []string, lastErr error) error {
	if len(ids) == 0 {
		return nil
	}
	errMsg := ""
	if lastErr != nil {
		errMsg = lastErr.Error()
	}
	db := GetDB(ctx, r.db)
	err := db.Model(&GormOutbox{}).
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
		return fmt.Errorf("mark outbox records as failed: %w", err)
	}
	return nil
}

func (r *PostgresOutboxRepository) ReleaseClaims(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	db := GetDB(ctx, r.db)
	return db.Model(&GormOutbox{}).
		Where("id IN ?", ids).
		Updates(map[string]any{
			"status":       "PENDING",
			"locked_until": nil,
		}).Error
}

func (r *PostgresOutboxRepository) ProcessBatch(
	ctx context.Context,
	limit int,
	publishFn func(ctx context.Context, records []port.OutboxRecord) error,
) error {
	records, err := r.ClaimBatch(ctx, limit, 30*time.Second)
	if err != nil {
		return err
	}
	if len(records) == 0 {
		return nil
	}

	ids := make([]string, 0, len(records))
	for i := range records {
		ids = append(ids, records[i].ID)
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
