package persistence_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/port"
	"github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/persistence"
	"gorm.io/gorm"
)

func setupWorkoutOutboxSQLiteDB(t *testing.T) *gorm.DB {
	t.Helper()

	db, err := gorm.Open(sqlite.Open("file:workout_outbox_dlq_test?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql.DB: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)

	_ = db.Exec("ATTACH DATABASE ':memory:' AS workout_execution;").Error

	schemaSQL := `
		CREATE TABLE IF NOT EXISTS workout_execution.outbox (
			id TEXT PRIMARY KEY,
			event_id TEXT,
			aggregate_type TEXT,
			aggregate_id TEXT,
			event_type TEXT,
			payload BLOB,
			partition_key TEXT,
			published NUMERIC DEFAULT 0,
			published_at DATETIME,
			created_at DATETIME,
			status TEXT DEFAULT 'PENDING',
			locked_until DATETIME,
			retry_count INTEGER DEFAULT 0,
			max_retries INTEGER DEFAULT 3,
			last_error TEXT
		);
	`
	if err := db.Exec(schemaSQL).Error; err != nil {
		t.Fatalf("create workout_execution.outbox table: %v", err)
	}
	_ = db.Exec("DELETE FROM workout_execution.outbox;").Error
	return db
}

func TestPostgresOutboxRepository_ProcessBatch_RetryAndDeadLetter(t *testing.T) {
	db := setupWorkoutOutboxSQLiteDB(t)
	repo := persistence.NewPostgresOutboxRepository(db)
	ctx := context.Background()

	if err := repo.Save(ctx, &port.OutboxRecord{
		ID:           "we_dlq_1",
		EventID:      "e_we_dlq_1",
		EventType:    "test.workout.completed",
		Payload:      []byte(`{}`),
		PartitionKey: "u1",
		CreatedAt:    time.Now().UTC(),
	}); err != nil {
		t.Fatalf("save outbox record: %v", err)
	}

	pubErr := errors.New("broker message size too large")
	for attempt := 1; attempt <= 3; attempt++ {
		err := repo.ProcessBatch(ctx, 10, func(_ context.Context, _ []*port.OutboxRecord) error {
			return pubErr
		})
		if err == nil {
			t.Fatalf("attempt %d: expected error, got nil", attempt)
		}

		var m persistence.OutboxModel
		if err := db.First(&m, "id = ?", "we_dlq_1").Error; err != nil {
			t.Fatalf("attempt %d: query outbox model: %v", attempt, err)
		}
		if m.RetryCount != attempt {
			t.Errorf("attempt %d: got retry_count %d, want %d", attempt, m.RetryCount, attempt)
		}
		if m.LastError != pubErr.Error() {
			t.Errorf("attempt %d: got last_error %q, want %q", attempt, m.LastError, pubErr.Error())
		}
		wantStatus := "PENDING"
		if attempt == 3 {
			wantStatus = "DEAD_LETTER"
		}
		if m.Status != wantStatus {
			t.Errorf("attempt %d: got status %q, want %q", attempt, m.Status, wantStatus)
		}
	}

	claimed, err := repo.ClaimBatch(ctx, 10, 30*time.Second)
	if err != nil {
		t.Fatalf("ClaimBatch after DEAD_LETTER: %v", err)
	}
	if len(claimed) != 0 {
		t.Errorf("got %d claimed records after DEAD_LETTER, want 0", len(claimed))
	}
}
