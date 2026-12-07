package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const defaultOutboxMaxRetries = 3

// OutboxRepository implements port.OutboxRepository.
type OutboxRepository struct {
	db *gorm.DB
}

var _ port.OutboxRepository = (*OutboxRepository)(nil)

// NewOutboxRepository constructs the outbox adapter.
func NewOutboxRepository(db *gorm.DB) *OutboxRepository {
	return &OutboxRepository{db: db}
}

func (r *OutboxRepository) getDB(ctx context.Context) *gorm.DB {
	if tx := GetTx(ctx); tx != nil {
		return tx
	}

	return r.db.WithContext(ctx)
}

// Save persists one outbox record.
func (r *OutboxRepository) Save(ctx context.Context, rec *port.OutboxRecord) error {
	if rec == nil {
		return errors.New("nil outbox record")
	}

	obr := outboxRecord{
		ID:            rec.ID,
		EventID:       rec.EventID,
		AggregateType: rec.AggregateType,
		AggregateID:   rec.AggregateID,
		EventType:     rec.EventType,
		Payload:       rec.Payload,
		PartitionKey:  rec.PartitionKey,
		CreatedAt:     rec.CreatedAt,
		Published:     rec.Published,
		Status:        "PENDING",
		MaxRetries:    defaultOutboxMaxRetries,
	}

	if err := r.getDB(ctx).Create(&obr).Error; err != nil {
		return fmt.Errorf("insert outbox: %w", err)
	}

	return nil
}

// FetchUnpublished returns unpublished events ordered by created_at ASC.
func (r *OutboxRepository) FetchUnpublished(ctx context.Context, limit int) ([]*port.OutboxRecord, error) {
	if limit <= 0 {
		limit = 100
	}

	var recs []outboxRecord

	if err := r.getDB(ctx).
		Where("published = ?", false).
		Order("created_at ASC").
		Limit(limit).
		Find(&recs).Error; err != nil {
		return nil, fmt.Errorf("fetch unpublished: %w", err)
	}

	out := make([]*port.OutboxRecord, 0, len(recs))

	for i := range recs {
		var pubAt *time.Time
		if recs[i].PublishedAt.Valid {
			pubAt = &recs[i].PublishedAt.Time
		}
		out = append(out, &port.OutboxRecord{
			ID:            recs[i].ID,
			EventID:       recs[i].EventID,
			AggregateType: recs[i].AggregateType,
			AggregateID:   recs[i].AggregateID,
			EventType:     recs[i].EventType,
			Payload:       recs[i].Payload,
			PartitionKey:  recs[i].PartitionKey,
			CreatedAt:     recs[i].CreatedAt,
			Published:     recs[i].Published,
			PublishedAt:   pubAt,
		})
	}

	return out, nil
}

// MarkPublished flips published=true for the given ids.
func (r *OutboxRepository) MarkPublished(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}

	err := r.getDB(ctx).
		Model(&outboxRecord{}).
		Where("id IN ?", ids).
		Updates(map[string]any{
			"published":    true,
			"published_at": time.Now().UTC(),
			"status":       "PUBLISHED",
			"locked_until": nil,
		}).Error

	if err != nil {
		return fmt.Errorf("mark published: %w", err)
	}

	return nil
}

// ClaimBatch claims unpublished outbox events using FOR UPDATE SKIP LOCKED,
// updates status='PROCESSING' and locked_until=NOW()+lockDuration in a short transaction,
// and returns the claimed records.
func (r *OutboxRepository) ClaimBatch(
	ctx context.Context,
	limit int,
	lockDuration time.Duration,
) ([]*port.OutboxRecord, error) {
	if limit <= 0 {
		limit = 100
	}
	if lockDuration <= 0 {
		lockDuration = 30 * time.Second
	}

	var records []*port.OutboxRecord
	now := time.Now().UTC()
	lockedUntil := now.Add(lockDuration)

	err := r.getDB(ctx).Transaction(func(tx *gorm.DB) error {
		var dbOutboxes []outboxRecord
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
			Find(&dbOutboxes).
			Error

		if err != nil {
			return fmt.Errorf("fetch outbox for update skip locked: %w", err)
		}

		if len(dbOutboxes) == 0 {
			return nil
		}

		records = make([]*port.OutboxRecord, len(dbOutboxes))
		ids := make([]string, len(dbOutboxes))
		for i := range dbOutboxes {
			rec := &dbOutboxes[i]
			var pubAt *time.Time
			if rec.PublishedAt.Valid {
				pubAt = &rec.PublishedAt.Time
			}
			records[i] = &port.OutboxRecord{
				ID:            rec.ID,
				EventID:       rec.EventID,
				AggregateType: rec.AggregateType,
				AggregateID:   rec.AggregateID,
				EventType:     rec.EventType,
				Payload:       rec.Payload,
				PartitionKey:  rec.PartitionKey,
				CreatedAt:     rec.CreatedAt,
				Published:     rec.Published,
				PublishedAt:   pubAt,
			}
			ids[i] = rec.ID
		}

		err = tx.Model(&outboxRecord{}).
			Where("id IN ?", ids).
			Updates(map[string]any{
				"status":       "PROCESSING",
				"locked_until": lockedUntil,
			}).
			Error

		if err != nil {
			return fmt.Errorf("claim outbox events: %w", err)
		}

		return nil
	})

	if err != nil {
		return nil, err
	}
	return records, nil
}

// MarkAsFailed increments retry_count, records last_error, clears locked_until,
// and moves records to DEAD_LETTER once retry_count reaches max_retries.
func (r *OutboxRepository) MarkAsFailed(ctx context.Context, ids []string, lastErr error) error {
	if len(ids) == 0 {
		return nil
	}
	errMsg := ""
	if lastErr != nil {
		errMsg = lastErr.Error()
	}
	err := r.getDB(ctx).
		Model(&outboxRecord{}).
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
		return fmt.Errorf("mark outbox failed: %w", err)
	}
	return nil
}

// ReleaseClaims unlocks claimed records back to PENDING without incrementing retry_count.
func (r *OutboxRepository) ReleaseClaims(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return r.getDB(ctx).
		Model(&outboxRecord{}).
		Where("id IN ?", ids).
		Updates(map[string]any{
			"status":       "PENDING",
			"locked_until": nil,
		}).Error
}

// ProcessBatch claims unpublished outbox events in a short transaction,
// publishes them via publishFn OUTSIDE the database transaction,
// and marks them as published or failed upon completion.
func (r *OutboxRepository) ProcessBatch(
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

	return r.MarkPublished(ctx, ids)
}

// Inbound event states in coaching.outbox_log.
const (
	eventProcessing = "PROCESSING"
	eventProcessed  = "SUCCESS"
)

// ClaimEvent records an inbound event as PROCESSING. A conflicting PROCESSING
// row is taken over: a partition is read by one consumer at a time, one
// message after the other, and the offset is committed only after handling,
// so an unfinished claim is normally an attempt that never finished (the
// process died) and this delivery is its redelivery. During a consumer-group
// rebalance the previous owner may still be finishing it, so the event can
// run twice; handlers tolerate that (completion is idempotent, roadmap saves
// are version-checked). A SUCCESS row is a duplicate.
func (r *OutboxRepository) ClaimEvent(ctx context.Context, eventID, eventType string, payload []byte) (bool, error) {
	now := time.Now().UTC()
	rec := outboxLogRecord{
		ID:          eventID, // event_id as PK keeps redeliveries on one row
		EventID:     eventID,
		EventType:   eventType,
		Payload:     payload,
		ProcessedAt: now,
		Status:      eventProcessing,
	}

	res := r.getDB(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "event_id"}},
		DoUpdates: clause.Assignments(map[string]any{"status": eventProcessing, "processed_at": now}),
		Where: clause.Where{Exprs: []clause.Expression{
			clause.Expr{SQL: "coaching.outbox_log.status = ?", Vars: []any{eventProcessing}},
		}},
	}).Create(&rec)
	if err := res.Error; err != nil {
		return false, fmt.Errorf("claim event %s: %w", eventID, err)
	}
	return res.RowsAffected > 0, nil
}

// CompleteEvent marks a claimed event processed.
func (r *OutboxRepository) CompleteEvent(ctx context.Context, eventID string) error {
	err := r.getDB(ctx).Model(&outboxLogRecord{}).Where("event_id = ?", eventID).
		Updates(map[string]any{"status": eventProcessed, "processed_at": time.Now().UTC()}).Error
	if err != nil {
		return fmt.Errorf("complete event %s: %w", eventID, err)
	}
	return nil
}

// ReleaseEvent deletes the claim of an event whose handling failed.
func (r *OutboxRepository) ReleaseEvent(ctx context.Context, eventID string) error {
	err := r.getDB(ctx).Where("event_id = ? AND status = ?", eventID, eventProcessing).Delete(&outboxLogRecord{}).Error
	if err != nil {
		return fmt.Errorf("release event %s: %w", eventID, err)
	}
	return nil
}
