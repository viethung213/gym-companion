package persistence_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/viethung213/gym-companion/internal/gamification/application/command"
	"github.com/viethung213/gym-companion/internal/gamification/application/query"
	"github.com/viethung213/gym-companion/internal/gamification/domain/aggregate"
	infraEvent "github.com/viethung213/gym-companion/internal/gamification/infrastructure/event"
	"github.com/viethung213/gym-companion/internal/gamification/infrastructure/persistence"
	"github.com/viethung213/gym-companion/internal/shared/database"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestStreakRepair_PostgresACIDAndConcurrency(t *testing.T) {
	dsn := os.Getenv("GAMIFICATION_TEST_DSN")
	if dsn == "" {
		t.Skip("GAMIFICATION_TEST_DSN not set")
	}

	ctx := context.Background()
	sqlDB, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open sql db: %v", err)
	}
	defer sqlDB.Close()

	if err := database.RunAutoMigrations(ctx, sqlDB, "core"); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	gormDB, err := database.OpenGorm(sqlDB, &gorm.Config{
		Logger:                 logger.Default.LogMode(logger.Silent),
		SkipDefaultTransaction: true,
	})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}

	txMgr := persistence.NewSQLTransactionManager(gormDB)
	streakRepo := persistence.NewGormUserStreakRepository(gormDB)
	walletRepo := persistence.NewGormUserWalletRepository(gormDB)
	outboxRepo := persistence.NewGormOutboxRepository(gormDB)
	outboxWriter := infraEvent.NewOutboxWriter(outboxRepo)

	spendHandler := command.NewSpendCoinsHandler(walletRepo, txMgr, outboxWriter)
	repairHandler := command.NewRepairStreakHandler(streakRepo, walletRepo, spendHandler, txMgr)
	getStreakHandler := query.NewGetStreakHandler(streakRepo)

	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

	t.Run("2-day repair commits streak, 2 REPAIR history rows, and 60-coin ledger atomically", func(t *testing.T) {
		userID := uuid.NewString()
		if err := streakRepo.Save(ctx, aggregate.ReconstituteUserStreak(userID, 14, 20, "2026-12-03", now)); err != nil {
			t.Fatalf("seed streak: %v", err)
		}
		if err := walletRepo.Save(ctx, aggregate.ReconstituteUserWallet(userID, 100, nil, nil, nil, nil, now)); err != nil {
			t.Fatalf("seed wallet: %v", err)
		}

		// Two concurrent repair requests with distinct idempotency keys must serialize under FOR UPDATE:
		// exactly one succeeds and one fails with ErrStreakNotRepairable (no double-charge).
		var wg sync.WaitGroup
		results := make([]*command.RepairStreakResult, 2)
		errs := make([]error, 2)
		for i := range 2 {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				res, rErr := repairHandler.Handle(ctx, command.RepairStreakCommand{
					UserID:           userID,
					CurrentLocalDate: "2026-12-06",
					IdempotencyKey:   uuid.NewString(),
					RepairedAt:       now,
				})
				results[idx] = res
				errs[idx] = rErr
			}(i)
		}
		wg.Wait()

		var succeeded int
		var notRepairable int
		for i := range 2 {
			if errs[i] == nil && results[i] != nil {
				succeeded++
			} else if errors.Is(errs[i], aggregate.ErrStreakNotRepairable) {
				notRepairable++
			} else {
				t.Fatalf("goroutine %d unexpected error: %v", i, errs[i])
			}
		}
		if succeeded != 1 || notRepairable != 1 {
			t.Fatalf("expected 1 success and 1 ErrStreakNotRepairable, got succeeded=%d notRepairable=%d", succeeded, notRepairable)
		}

		afterStreak, err := getStreakHandler.Handle(ctx, query.GetStreakQuery{
			UserID:           userID,
			CurrentLocalDate: "2026-12-06",
		})
		if err != nil {
			t.Fatalf("get streak after repair: %v", err)
		}
		if afterStreak.CurrentStreak != 14 || afterStreak.LastActivityDate != "2026-12-05" || afterStreak.CanRepair {
			t.Fatalf("unexpected streak after repair: %+v", afterStreak)
		}

		wallet, err := walletRepo.FindByID(ctx, userID)
		if err != nil {
			t.Fatalf("find wallet: %v", err)
		}
		if wallet.Balance() != 40 {
			t.Fatalf("wallet balance = %d, want 40", wallet.Balance())
		}

		history, total, err := streakRepo.GetHistory(ctx, userID, 10, 0)
		if err != nil {
			t.Fatalf("get streak history: %v", err)
		}
		if total != 2 || len(history) != 2 || history[0].ActivityType != "REPAIR" || history[1].ActivityType != "REPAIR" {
			t.Fatalf("unexpected streak history: total=%d entries=%+v", total, history)
		}
	})

	t.Run("insufficient funds rolls back user_streak and writes zero history rows", func(t *testing.T) {
		userID := uuid.NewString()
		if err := streakRepo.Save(ctx, aggregate.ReconstituteUserStreak(userID, 7, 7, "2026-12-03", now)); err != nil {
			t.Fatalf("seed streak: %v", err)
		}
		if err := walletRepo.Save(ctx, aggregate.ReconstituteUserWallet(userID, 30, nil, nil, nil, nil, now)); err != nil {
			t.Fatalf("seed wallet: %v", err)
		}

		_, err := repairHandler.Handle(ctx, command.RepairStreakCommand{
			UserID:           userID,
			CurrentLocalDate: "2026-12-06",
			IdempotencyKey:   uuid.NewString(),
			RepairedAt:       now,
		})
		if !errors.Is(err, aggregate.ErrInsufficientFunds) {
			t.Fatalf("err = %v, want %v", err, aggregate.ErrInsufficientFunds)
		}

		streak, err := streakRepo.FindByID(ctx, userID)
		if err != nil {
			t.Fatalf("find streak: %v", err)
		}
		if streak.LastActivityDate() != "2026-12-03" {
			t.Fatalf("expected rollback to keep last_active_date=2026-12-03, got %s", streak.LastActivityDate())
		}
		_, total, err := streakRepo.GetHistory(ctx, userID, 10, 0)
		if err != nil {
			t.Fatalf("get history: %v", err)
		}
		if total != 0 {
			t.Fatalf("expected 0 streak history rows after rollback, got %d", total)
		}
	})
}
