package command_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/gamification/application/command"
	"github.com/viethung213/gym-companion/internal/gamification/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/gamification/domain/entity"
	"github.com/viethung213/gym-companion/internal/gamification/domain/vo"
)

type mockRepairWalletRepo struct {
	wallets map[string]*aggregate.UserWallet
	ledger  []*entity.CoinLedgerEntry
}

func newMockRepairWalletRepo(userID string, balance int64) *mockRepairWalletRepo {
	now := time.Now().UTC()
	return &mockRepairWalletRepo{
		wallets: map[string]*aggregate.UserWallet{
			userID: aggregate.ReconstituteUserWallet(userID, balance, nil, nil, nil, nil, now),
		},
		ledger: make([]*entity.CoinLedgerEntry, 0),
	}
}

func (m *mockRepairWalletRepo) FindByID(_ context.Context, userID string) (*aggregate.UserWallet, error) {
	return m.wallets[userID], nil
}

func (m *mockRepairWalletRepo) FindByIDForUpdate(_ context.Context, userID string) (*aggregate.UserWallet, error) {
	return m.wallets[userID], nil
}

func (m *mockRepairWalletRepo) Save(_ context.Context, wallet *aggregate.UserWallet) error {
	m.wallets[wallet.UserID()] = wallet
	return nil
}

func (m *mockRepairWalletRepo) SaveLedgerEntry(_ context.Context, entry *entity.CoinLedgerEntry) error {
	m.ledger = append(m.ledger, entry)
	return nil
}

func (m *mockRepairWalletRepo) SaveLedgerEntries(_ context.Context, entries []*entity.CoinLedgerEntry) error {
	m.ledger = append(m.ledger, entries...)
	return nil
}

func (m *mockRepairWalletRepo) FindLedgerEntryByIdempotencyKey(_ context.Context, userID, key string) (*entity.CoinLedgerEntry, error) {
	for _, entry := range m.ledger {
		if entry.UserID == userID && entry.IdempotencyKey == key {
			return entry, nil
		}
	}
	return nil, nil
}

func (m *mockRepairWalletRepo) ListLedgerEntries(_ context.Context, _ string, _ int, _ string) ([]*entity.CoinLedgerEntry, string, error) {
	return m.ledger, "", nil
}

func TestRepairStreakHandler_MissedOneAndTwoDays(t *testing.T) {
	now := time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)

	t.Run("repairs 1 missed day for 30 FitCoins and writes REPAIR history", func(t *testing.T) {
		streakRepo := newMockUserStreakRepo()
		streakRepo.streaks["user-1"] = aggregate.ReconstituteUserStreak("user-1", 12, 15, "2026-12-04", now)
		walletRepo := newMockRepairWalletRepo("user-1", 50)
		txMgr := &mockTxManager{}
		outbox := &mockOutboxWriter{}
		spendHandler := command.NewSpendCoinsHandler(walletRepo, txMgr, outbox)
		handler := command.NewRepairStreakHandler(streakRepo, walletRepo, spendHandler, txMgr)

		res, err := handler.Handle(context.Background(), command.RepairStreakCommand{
			UserID:           "user-1",
			CurrentLocalDate: "2026-12-06",
			IdempotencyKey:   "repair-key-1",
			RepairedAt:       now,
		})
		if err != nil {
			t.Fatalf("Handle error: %v", err)
		}

		if res.CurrentStreak != 12 || res.LastActivityDate != "2026-12-05" || res.CanRepair {
			t.Fatalf("unexpected streak result: %+v", res)
		}
		if res.BalanceAfter != 20 || res.TransactionID == "" {
			t.Fatalf("unexpected wallet result: balance=%d tx=%s", res.BalanceAfter, res.TransactionID)
		}
		if len(streakRepo.history) != 1 || streakRepo.history[0].ActivityDate != "2026-12-05" || streakRepo.history[0].ActivityType != "REPAIR" {
			t.Fatalf("unexpected streak history: %+v", streakRepo.history)
		}
		if len(walletRepo.ledger) != 1 || walletRepo.ledger[0].Amount != -30 || walletRepo.ledger[0].Reason != vo.ReasonSpendStreakRepair {
			t.Fatalf("unexpected ledger entry: %+v", walletRepo.ledger)
		}

		// Idempotent replay with the same key returns success without double-charging.
		replay, err := handler.Handle(context.Background(), command.RepairStreakCommand{
			UserID:           "user-1",
			CurrentLocalDate: "2026-12-06",
			IdempotencyKey:   "repair-key-1",
			RepairedAt:       now.Add(time.Minute),
		})
		if err != nil {
			t.Fatalf("idempotent replay error: %v", err)
		}
		if replay.TransactionID != res.TransactionID || replay.BalanceAfter != 20 || len(walletRepo.ledger) != 1 {
			t.Fatalf("idempotent replay mismatch: %+v ledgerLen=%d", replay, len(walletRepo.ledger))
		}

		// A fresh key for the already-repaired streak must fail with ErrStreakNotRepairable.
		_, err = handler.Handle(context.Background(), command.RepairStreakCommand{
			UserID:           "user-1",
			CurrentLocalDate: "2026-12-06",
			IdempotencyKey:   "repair-key-2",
			RepairedAt:       now.Add(2 * time.Minute),
		})
		if !errors.Is(err, aggregate.ErrStreakNotRepairable) {
			t.Fatalf("second repair err = %v, want %v", err, aggregate.ErrStreakNotRepairable)
		}
	})

	t.Run("repairs 2 missed days for 60 FitCoins and writes 2 REPAIR rows", func(t *testing.T) {
		streakRepo := newMockUserStreakRepo()
		streakRepo.streaks["user-2"] = aggregate.ReconstituteUserStreak("user-2", 8, 8, "2026-12-03", now)
		walletRepo := newMockRepairWalletRepo("user-2", 65)
		txMgr := &mockTxManager{}
		outbox := &mockOutboxWriter{}
		spendHandler := command.NewSpendCoinsHandler(walletRepo, txMgr, outbox)
		handler := command.NewRepairStreakHandler(streakRepo, walletRepo, spendHandler, txMgr)

		res, err := handler.Handle(context.Background(), command.RepairStreakCommand{
			UserID:           "user-2",
			CurrentLocalDate: "2026-12-06",
			IdempotencyKey:   "repair-2-days",
			RepairedAt:       now,
		})
		if err != nil {
			t.Fatalf("Handle error: %v", err)
		}
		if res.CurrentStreak != 8 || res.LastActivityDate != "2026-12-05" || res.BalanceAfter != 5 {
			t.Fatalf("unexpected 2-day repair result: %+v", res)
		}
		if len(streakRepo.history) != 2 || streakRepo.history[0].ActivityDate != "2026-12-04" || streakRepo.history[1].ActivityDate != "2026-12-05" {
			t.Fatalf("unexpected 2-day streak history: %+v", streakRepo.history)
		}
	})

	t.Run("rejects insufficient funds without persisting streak or history", func(t *testing.T) {
		streakRepo := newMockUserStreakRepo()
		streakRepo.streaks["user-3"] = aggregate.ReconstituteUserStreak("user-3", 10, 10, "2026-12-03", now)
		walletRepo := newMockRepairWalletRepo("user-3", 50) // Needs 60 for 2 missed days
		txMgr := &mockTxManager{}
		outbox := &mockOutboxWriter{}
		spendHandler := command.NewSpendCoinsHandler(walletRepo, txMgr, outbox)
		handler := command.NewRepairStreakHandler(streakRepo, walletRepo, spendHandler, txMgr)

		_, err := handler.Handle(context.Background(), command.RepairStreakCommand{
			UserID:           "user-3",
			CurrentLocalDate: "2026-12-06",
			IdempotencyKey:   "repair-insufficient",
			RepairedAt:       now,
		})
		if !errors.Is(err, aggregate.ErrInsufficientFunds) {
			t.Fatalf("err = %v, want %v", err, aggregate.ErrInsufficientFunds)
		}
		if len(streakRepo.history) != 0 || len(walletRepo.ledger) != 0 {
			t.Fatalf("expected no persisted history/ledger on failure, got history=%d ledger=%d", len(streakRepo.history), len(walletRepo.ledger))
		}
	})

	t.Run("rejects blank or oversized idempotency keys before touching state", func(t *testing.T) {
		streakRepo := newMockUserStreakRepo()
		walletRepo := newMockRepairWalletRepo("user-4", 100)
		txMgr := &mockTxManager{}
		spendHandler := command.NewSpendCoinsHandler(walletRepo, txMgr, &mockOutboxWriter{})
		handler := command.NewRepairStreakHandler(streakRepo, walletRepo, spendHandler, txMgr)

		for _, badKey := range []string{"   ", strings.Repeat("a", aggregate.MaxIdempotencyKeyLength+1)} {
			_, err := handler.Handle(context.Background(), command.RepairStreakCommand{
				UserID:           "user-4",
				CurrentLocalDate: "2026-12-06",
				IdempotencyKey:   badKey,
				RepairedAt:       now,
			})
			if !errors.Is(err, aggregate.ErrEmptyIdempotencyKey) {
				t.Fatalf("key len=%d err = %v, want %v", len(badKey), err, aggregate.ErrEmptyIdempotencyKey)
			}
		}
	})
}
