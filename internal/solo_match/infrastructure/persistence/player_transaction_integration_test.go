//go:build integration

package persistence_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/solo_match/infrastructure/persistence"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestPlayerTransaction_HoldsLockUntilRollback(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required for PostgreSQL lock verification")
	}
	db, err := gorm.Open(postgres.Open(dsn))
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := pool.Close(); err != nil {
			t.Error(err)
		}
	})
	manager := persistence.NewSQLTransactionManager(db)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	player := uuid.NewString()
	entered := make(chan struct{})
	rollback := errors.New("force rollback")
	owner := make(chan error, 1)
	go func() {
		owner <- manager.WithPlayers(ctx, []string{player}, func(ctx context.Context) error {
			close(entered)
			<-ctx.Done()
			return rollback
		})
	}()
	select {
	case <-entered:
	case err := <-owner:
		t.Fatalf("first lock: %v", err)
	case <-ctx.Done():
		t.Fatal("first lock timed out")
	}

	contenderCtx, stop := context.WithTimeout(ctx, 100*time.Millisecond)
	defer stop()
	err = manager.WithPlayers(contenderCtx, []string{player}, func(context.Context) error {
		return errors.New("contender entered before rollback")
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("contender: got %v, want deadline exceeded", err)
	}
	cancel()
	if err := <-owner; !errors.Is(err, rollback) {
		t.Fatalf("owner: got %v, want rollback", err)
	}
	if err := manager.WithPlayers(context.Background(), []string{player}, func(context.Context) error {
		return nil
	}); err != nil {
		t.Fatalf("lock after rollback: %v", err)
	}
}
