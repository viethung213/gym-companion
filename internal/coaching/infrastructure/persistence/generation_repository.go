package persistence

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/domain/generation"
	"gorm.io/gorm"
)

// GenerationRepository keeps coaching.roadmap_generations.
type GenerationRepository struct {
	db *gorm.DB
}

var _ port.GenerationQueue = (*GenerationRepository)(nil)

// NewGenerationRepository wires the repository.
func NewGenerationRepository(db *gorm.DB) *GenerationRepository {
	return &GenerationRepository{db: db}
}

func (r *GenerationRepository) getDB(ctx context.Context) *gorm.DB {
	if tx := GetTx(ctx); tx != nil {
		return tx
	}
	return r.db.WithContext(ctx)
}

type generationRecord struct {
	ID                   string         `gorm:"column:id"`
	UserID               string         `gorm:"column:user_id"`
	Status               string         `gorm:"column:status"`
	Trigger              string         `gorm:"column:trigger"`
	SourceEventID        sql.NullString `gorm:"column:source_event_id"`
	Error                string         `gorm:"column:error"`
	RoadmapID            string         `gorm:"column:roadmap_id"`
	Attempts             int            `gorm:"column:attempts"`
	PendingProfileChange bool           `gorm:"column:pending_profile_change"`
	CreatedAt            time.Time      `gorm:"column:created_at"`
	NextRunAt            time.Time      `gorm:"column:next_run_at"`
	StartedAt            sql.NullTime   `gorm:"column:started_at"`
	FinishedAt           sql.NullTime   `gorm:"column:finished_at"`
}

func (rec *generationRecord) toDomain() generation.Generation {
	g := generation.Generation{
		ID:                   rec.ID,
		UserID:               rec.UserID,
		Status:               generation.Status(rec.Status),
		Trigger:              generation.Trigger(rec.Trigger),
		SourceEventID:        rec.SourceEventID.String,
		Error:                rec.Error,
		RoadmapID:            rec.RoadmapID,
		Attempts:             rec.Attempts,
		PendingProfileChange: rec.PendingProfileChange,
		CreatedAt:            rec.CreatedAt.UTC(),
		NextRunAt:            rec.NextRunAt.UTC(),
	}
	if rec.StartedAt.Valid {
		t := rec.StartedAt.Time.UTC()
		g.StartedAt = &t
	}
	if rec.FinishedAt.Valid {
		t := rec.FinishedAt.Time.UTC()
		g.FinishedAt = &t
	}
	return g
}

const generationColumns = `id, user_id, status, trigger, source_event_id, error, roadmap_id, attempts,
	pending_profile_change, created_at, next_run_at, started_at, finished_at`

// Enqueue inserts a QUEUED generation unless the athlete has an unfinished one
// (returned instead) or the event already asked for one (ErrDuplicateEvent).
func (r *GenerationRepository) Enqueue(
	ctx context.Context, userID string, trigger generation.Trigger, sourceEventID string, now time.Time,
) (generation.Generation, error) {
	source := sql.NullString{String: sourceEventID, Valid: sourceEventID != ""}
	// Two tries: an unfinished generation may finish between the insert and the lookup.
	for range 2 {
		var inserted []generationRecord
		err := r.getDB(ctx).Raw(`
			INSERT INTO coaching.roadmap_generations (id, user_id, status, trigger, source_event_id, created_at, next_run_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT DO NOTHING
			RETURNING `+generationColumns,
			uuid.NewString(), userID, string(generation.StatusQueued), string(trigger), source, now, now,
		).Scan(&inserted).Error
		if err != nil {
			return generation.Generation{}, fmt.Errorf("enqueue roadmap generation: %w", err)
		}
		if len(inserted) == 1 {
			return inserted[0].toDomain(), nil
		}

		unfinished, err := r.one(ctx, `user_id = ? AND status IN ('QUEUED', 'RUNNING')`, userID)
		if err != nil {
			return generation.Generation{}, err
		}
		if unfinished != nil {
			if source.Valid && unfinished.SourceEventID == "" {
				// Remember the event on the job it joined, so its redelivery after a
				// cancel queues nothing. A conflict (another job took this id) is fine.
				if err := r.getDB(ctx).Exec(`UPDATE coaching.roadmap_generations SET source_event_id = ?
					WHERE id = ? AND source_event_id IS NULL
					AND NOT EXISTS (SELECT 1 FROM coaching.roadmap_generations WHERE source_event_id = ?)`,
					source, unfinished.ID, sourceEventID).Error; err != nil {
					return generation.Generation{}, fmt.Errorf("record event on roadmap generation: %w", err)
				}
				unfinished.SourceEventID = sourceEventID
			}
			return *unfinished, nil
		}
		if source.Valid {
			seen, err := r.one(ctx, `source_event_id = ?`, sourceEventID)
			if err != nil {
				return generation.Generation{}, err
			}
			if seen != nil {
				return generation.Generation{}, generation.ErrDuplicateEvent
			}
		}
	}
	return generation.Generation{}, errors.New("enqueue roadmap generation: conflict did not resolve")
}

// one returns the newest generation matching where; nil when none matches.
func (r *GenerationRepository) one(ctx context.Context, where string, args ...any) (*generation.Generation, error) {
	var recs []generationRecord
	err := r.getDB(ctx).Raw(
		`SELECT `+generationColumns+` FROM coaching.roadmap_generations WHERE `+where+` ORDER BY created_at DESC LIMIT 1`,
		args...,
	).Scan(&recs).Error
	if err != nil {
		return nil, fmt.Errorf("find roadmap generation: %w", err)
	}
	if len(recs) == 0 {
		return nil, nil
	}
	g := recs[0].toDomain()
	return &g, nil
}

// Latest returns the athlete's newest generation.
func (r *GenerationRepository) Latest(ctx context.Context, userID string) (*generation.Generation, error) {
	return r.one(ctx, `user_id = ?`, userID)
}

// Get returns a generation by id.
func (r *GenerationRepository) Get(ctx context.Context, id string) (*generation.Generation, error) {
	return r.one(ctx, `id = ?`, id)
}

func (r *GenerationRepository) exec(ctx context.Context, query string, args ...any) (bool, error) {
	res := r.getDB(ctx).Exec(query, args...)
	if res.Error != nil {
		return false, fmt.Errorf("update roadmap generation: %w", res.Error)
	}
	return res.RowsAffected == 1, nil
}

// Cancel ends the athlete's queued or running generation.
func (r *GenerationRepository) Cancel(ctx context.Context, id, userID string, now time.Time) (bool, error) {
	return r.exec(ctx, `UPDATE coaching.roadmap_generations SET status = 'CANCELLED', finished_at = ?
		WHERE id = ? AND user_id = ? AND status IN ('QUEUED', 'RUNNING')`, now, id, userID)
}

// ClaimNext moves the oldest due queued generation to RUNNING; concurrent
// dispatchers skip each other's rows.
func (r *GenerationRepository) ClaimNext(ctx context.Context, now time.Time) (*generation.Generation, error) {
	var recs []generationRecord
	err := r.getDB(ctx).Raw(`
		UPDATE coaching.roadmap_generations
		SET status = 'RUNNING', started_at = ?, attempts = attempts + 1
		WHERE id = (
			SELECT id FROM coaching.roadmap_generations
			WHERE status = 'QUEUED' AND next_run_at <= ?
			ORDER BY next_run_at, created_at
			FOR UPDATE SKIP LOCKED
			LIMIT 1
		)
		RETURNING `+generationColumns, now, now).Scan(&recs).Error
	if err != nil {
		return nil, fmt.Errorf("claim roadmap generation: %w", err)
	}
	if len(recs) == 0 {
		return nil, nil
	}
	g := recs[0].toDomain()
	return &g, nil
}

// Succeed records the roadmap of a running generation.
func (r *GenerationRepository) Succeed(ctx context.Context, id, roadmapID string, now time.Time) (pending, ok bool, err error) {
	var flags []bool
	err = r.getDB(ctx).Raw(`
		UPDATE coaching.roadmap_generations
		SET status = 'SUCCEEDED', roadmap_id = ?, error = '', finished_at = ?
		WHERE id = ? AND status = 'RUNNING'
		RETURNING pending_profile_change`, roadmapID, now, id).Scan(&flags).Error
	if err != nil {
		return false, false, fmt.Errorf("succeed roadmap generation: %w", err)
	}
	if len(flags) == 0 {
		return false, false, nil
	}
	return flags[0], true, nil
}

// Fail ends a running generation without a roadmap.
func (r *GenerationRepository) Fail(ctx context.Context, id, reason string, now time.Time) (bool, error) {
	return r.exec(ctx, `UPDATE coaching.roadmap_generations SET status = 'FAILED', error = ?, finished_at = ?
		WHERE id = ? AND status = 'RUNNING'`, reason, now, id)
}

// Requeue puts a running generation back in the queue until at.
func (r *GenerationRepository) Requeue(ctx context.Context, id string, at time.Time, reason string) (bool, error) {
	return r.exec(ctx, `UPDATE coaching.roadmap_generations
		SET status = 'QUEUED', error = ?, next_run_at = ?, started_at = NULL
		WHERE id = ? AND status = 'RUNNING'`, reason, at, id)
}

// FailStale fails the generations running since before startedBefore.
func (r *GenerationRepository) FailStale(ctx context.Context, startedBefore, now time.Time) ([]generation.Generation, error) {
	var recs []generationRecord
	err := r.getDB(ctx).Raw(`
		UPDATE coaching.roadmap_generations
		SET status = 'FAILED', error = ?, finished_at = ?
		WHERE status = 'RUNNING' AND started_at < ?
		RETURNING `+generationColumns, generation.ReasonTimedOut, now, startedBefore).Scan(&recs).Error
	if err != nil {
		return nil, fmt.Errorf("fail stale roadmap generations: %w", err)
	}
	out := make([]generation.Generation, 0, len(recs))
	for i := range recs {
		out = append(out, recs[i].toDomain())
	}
	return out, nil
}

// RestartForProfileChange requeues a running generation flagged with a profile
// change, clearing the flag, so its next run reads the changed profile.
func (r *GenerationRepository) RestartForProfileChange(ctx context.Context, id string, now time.Time) (bool, error) {
	return r.exec(ctx, `UPDATE coaching.roadmap_generations
		SET status = 'QUEUED', pending_profile_change = FALSE, error = ?, next_run_at = ?, started_at = NULL
		WHERE id = ? AND status = 'RUNNING' AND pending_profile_change`, generation.ReasonProfileChanged, now, id)
}

// MarkPendingChange flags the athlete's running generation.
func (r *GenerationRepository) MarkPendingChange(ctx context.Context, userID string) (bool, error) {
	return r.exec(ctx, `UPDATE coaching.roadmap_generations SET pending_profile_change = TRUE
		WHERE user_id = ? AND status = 'RUNNING'`, userID)
}

// QueueStats reports the queued count and the oldest queued creation time.
func (r *GenerationRepository) QueueStats(ctx context.Context) (int, *time.Time, error) {
	var row struct {
		Queued int          `gorm:"column:queued"`
		Oldest sql.NullTime `gorm:"column:oldest"`
	}
	err := r.getDB(ctx).Raw(`SELECT count(*) AS queued, min(created_at) AS oldest
		FROM coaching.roadmap_generations WHERE status = 'QUEUED'`).Scan(&row).Error
	if err != nil {
		return 0, nil, fmt.Errorf("roadmap generation queue stats: %w", err)
	}
	if !row.Oldest.Valid {
		return row.Queued, nil, nil
	}
	t := row.Oldest.Time.UTC()
	return row.Queued, &t, nil
}
