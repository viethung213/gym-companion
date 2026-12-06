package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/gamification/application/command"
	"github.com/viethung213/gym-companion/internal/gamification/application/port"
	"github.com/viethung213/gym-companion/internal/gamification/application/service"
	"github.com/viethung213/gym-companion/internal/gamification/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/gamification/domain/entity"
	"github.com/viethung213/gym-companion/internal/gamification/domain/vo"
)

type fakeTxManager struct{}

func (fakeTxManager) WithTransaction(ctx context.Context, fn func(txCtx context.Context) error) error {
	return fn(ctx)
}

type fakeOutboxWriter struct{}

func (fakeOutboxWriter) WriteEvents(context.Context, string, string, []any) error { return nil }

type fakeStreakRepo struct {
	streaks map[string]*aggregate.UserStreak
}

func (r *fakeStreakRepo) FindByID(_ context.Context, userID string) (*aggregate.UserStreak, error) {
	return r.streaks[userID], nil
}

func (r *fakeStreakRepo) FindByIDForUpdate(_ context.Context, userID string) (*aggregate.UserStreak, error) {
	return r.streaks[userID], nil
}

func (r *fakeStreakRepo) Save(_ context.Context, s *aggregate.UserStreak) error {
	r.streaks[s.UserID()] = s
	return nil
}

func (r *fakeStreakRepo) SaveHistory(context.Context, *entity.StreakHistoryEntry) error { return nil }

func (r *fakeStreakRepo) GetHistory(context.Context, string, int, int) ([]*entity.StreakHistoryEntry, int64, error) {
	return nil, 0, nil
}

type fakeWalletRepo struct {
	wallets map[string]*aggregate.UserWallet
	ledger  map[string]*entity.CoinLedgerEntry
}

func (r *fakeWalletRepo) FindByID(_ context.Context, userID string) (*aggregate.UserWallet, error) {
	return r.wallets[userID], nil
}

func (r *fakeWalletRepo) FindByIDForUpdate(_ context.Context, userID string) (*aggregate.UserWallet, error) {
	return r.wallets[userID], nil
}

func (r *fakeWalletRepo) Save(_ context.Context, w *aggregate.UserWallet) error {
	r.wallets[w.UserID()] = w
	return nil
}

func (r *fakeWalletRepo) SaveLedgerEntry(_ context.Context, e *entity.CoinLedgerEntry) error {
	r.ledger[e.UserID+"|"+e.IdempotencyKey] = e
	return nil
}

func (r *fakeWalletRepo) SaveLedgerEntries(_ context.Context, entries []*entity.CoinLedgerEntry) error {
	for _, e := range entries {
		r.ledger[e.UserID+"|"+e.IdempotencyKey] = e
	}
	return nil
}

func (r *fakeWalletRepo) FindLedgerEntryByIdempotencyKey(_ context.Context, userID, key string) (*entity.CoinLedgerEntry, error) {
	return r.ledger[userID+"|"+key], nil
}

func (r *fakeWalletRepo) ListLedgerEntries(context.Context, string, int, string) ([]*entity.CoinLedgerEntry, string, error) {
	return nil, "", nil
}

type fakeShopRepo struct {
	accounts map[string]service.ShopAccount
	orders   map[string]service.ShopOrder
	wallets  *fakeWalletRepo
}

func (r *fakeShopRepo) GetAccount(_ context.Context, id string) (service.ShopAccount, error) {
	if acc, ok := r.accounts[id]; ok {
		return acc, nil
	}
	return service.ShopAccount{UserID: id}, nil
}

func (r *fakeShopRepo) GetOverview(ctx context.Context, id string) (service.ShopAccount, int64, error) {
	acc, err := r.GetAccount(ctx, id)
	if err != nil {
		return service.ShopAccount{}, 0, err
	}
	var balance int64
	if w := r.wallets.wallets[id]; w != nil {
		balance = w.Balance()
	}
	return acc, balance, nil
}

func (r *fakeShopRepo) SaveAccount(_ context.Context, acc service.ShopAccount) error {
	r.accounts[acc.UserID] = acc
	return nil
}

func (r *fakeShopRepo) FindOrder(_ context.Context, userID, key string) (*service.ShopOrder, error) {
	order, ok := r.orders[userID+"|"+key]
	if !ok {
		return nil, nil
	}
	return &order, nil
}

func (r *fakeShopRepo) SaveOrder(_ context.Context, order service.ShopOrder) error {
	r.orders[order.UserID+"|"+order.Key] = order
	return nil
}

type fakeCreditor struct {
	awarded []port.AwardCoinsInput
}

func (c *fakeCreditor) AwardCoins(_ context.Context, in port.AwardCoinsInput) (*port.AwardCoinsOutput, error) {
	c.awarded = append(c.awarded, in)
	return &port.AwardCoinsOutput{TransactionID: "tx-refund"}, nil
}

func newTestShop(t *testing.T, userID string, balance int64) (*service.Shop, *fakeShopRepo, *fakeCreditor) {
	t.Helper()
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	streaks := &fakeStreakRepo{
		streaks: map[string]*aggregate.UserStreak{
			userID: aggregate.ReconstituteUserStreak(userID, 3, 3, "2026-12-05", now),
		},
	}
	wallets := &fakeWalletRepo{
		wallets: map[string]*aggregate.UserWallet{
			userID: aggregate.ReconstituteUserWallet(userID, balance, nil, nil, nil, nil, now),
		},
		ledger: make(map[string]*entity.CoinLedgerEntry),
	}
	shopRepo := &fakeShopRepo{
		accounts: make(map[string]service.ShopAccount),
		orders:   make(map[string]service.ShopOrder),
		wallets:  wallets,
	}
	creditor := &fakeCreditor{}
	spend := command.NewSpendCoinsHandler(wallets, fakeTxManager{}, fakeOutboxWriter{})
	shop := service.NewShop(streaks, shopRepo, spend, creditor, fakeTxManager{})
	return shop, shopRepo, creditor
}

func TestShopRedeemValidation(t *testing.T) {
	type give struct {
		balance       int64
		preOwned      bool
		sku           string
		expectedPrice int64
	}
	tests := []struct {
		name    string
		give    give
		wantErr error
	}{
		{
			name:    "unknown sku",
			give:    give{balance: 100, sku: "mystery-box", expectedPrice: 30},
			wantErr: service.ErrShopItem,
		},
		{
			name:    "price mismatch",
			give:    give{balance: 100, sku: "streak-freeze", expectedPrice: 25},
			wantErr: service.ErrShopPrice,
		},
		{
			name:    "already owned",
			give:    give{balance: 100, preOwned: true, sku: "streak-freeze", expectedPrice: 30},
			wantErr: service.ErrShopOwned,
		},
		{
			name:    "insufficient balance",
			give:    give{balance: 15, sku: "streak-freeze", expectedPrice: 30},
			wantErr: aggregate.ErrInsufficientFunds,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			const userID = "user-1"
			shop, repo, _ := newTestShop(t, userID, tt.give.balance)
			if tt.give.preOwned {
				acquired := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
				repo.accounts[userID] = service.ShopAccount{
					UserID:           userID,
					FreezeAcquiredAt: &acquired,
					FreezePrice:      30,
				}
			}

			_, err := shop.Redeem(context.Background(), userID, tt.give.sku, "key-1", tt.give.expectedPrice)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Redeem() error got %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestShopRedeemIdempotentAndReplayGuard(t *testing.T) {
	const userID = "user-1"
	shop, _, _ := newTestShop(t, userID, 100)
	ctx := context.Background()

	first, err := shop.Redeem(ctx, userID, "streak-freeze", "idem-1", 30)
	if err != nil {
		t.Fatalf("first Redeem() got error %v, want nil", err)
	}
	second, err := shop.Redeem(ctx, userID, "streak-freeze", "idem-1", 30)
	if err != nil {
		t.Fatalf("idempotent replay Redeem() got error %v, want nil", err)
	}
	if first == "" || first != second {
		t.Fatalf("replay receipt got %q, want %q", second, first)
	}

	if _, err := shop.Redeem(ctx, userID, "streak-freeze", "idem-1", 50); !errors.Is(err, service.ErrShopReplay) {
		t.Fatalf("mismatched replay error got %v, want %v", err, service.ErrShopReplay)
	}

	overview, err := shop.Get(ctx, userID)
	if err != nil {
		t.Fatalf("Get() got error %v, want nil", err)
	}
	if overview.Balance != 70 {
		t.Fatalf("balance got %d, want 70", overview.Balance)
	}
	if len(overview.Items) != 1 || !overview.Items[0].Owned || overview.Items[0].Reward != service.ShopRewardStreakFreeze {
		t.Fatalf("items got %+v, want 1 owned streak freeze", overview.Items)
	}
}

func TestShopConsumeAndRestoreFreeze(t *testing.T) {
	const userID = "user-1"
	cutoff := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)

	t.Run("does not consume freeze acquired at or after cutoff", func(t *testing.T) {
		shop, repo, _ := newTestShop(t, userID, 100)
		acquired := cutoff
		repo.accounts[userID] = service.ShopAccount{
			UserID:           userID,
			FreezeAcquiredAt: &acquired,
			FreezePrice:      30,
		}
		credit, err := shop.ConsumeFreeze(context.Background(), userID, cutoff)
		if err != nil {
			t.Fatalf("ConsumeFreeze() got error %v, want nil", err)
		}
		if credit != nil {
			t.Fatalf("ConsumeFreeze() got %+v, want nil", credit)
		}
	})

	t.Run("restores original freeze when slot is empty", func(t *testing.T) {
		shop, repo, creditor := newTestShop(t, userID, 100)
		acquired := cutoff.Add(-time.Hour)
		repo.accounts[userID] = service.ShopAccount{
			UserID:           userID,
			FreezeAcquiredAt: &acquired,
			FreezePrice:      30,
		}
		credit, err := shop.ConsumeFreeze(context.Background(), userID, cutoff)
		if err != nil || credit == nil {
			t.Fatalf("ConsumeFreeze() got (%+v, %v), want non-nil credit", credit, err)
		}
		if err := shop.RestoreFreeze(context.Background(), userID, "2026-12-05", *credit, cutoff.Add(time.Minute)); err != nil {
			t.Fatalf("RestoreFreeze() got error %v, want nil", err)
		}
		if got := repo.accounts[userID].FreezeAcquiredAt; got == nil || !got.Equal(acquired) {
			t.Fatalf("restored FreezeAcquiredAt got %v, want %v", got, acquired)
		}
		if len(creditor.awarded) != 0 {
			t.Fatalf("refunds got %d, want 0", len(creditor.awarded))
		}
	})

	t.Run("refunds coins when replacement freeze already exists", func(t *testing.T) {
		shop, repo, creditor := newTestShop(t, userID, 100)
		replacement := cutoff.Add(time.Minute)
		repo.accounts[userID] = service.ShopAccount{
			UserID:           userID,
			FreezeAcquiredAt: &replacement,
			FreezePrice:      30,
		}
		original := service.FreezeCredit{AcquiredAt: cutoff.Add(-time.Hour), Price: 30}
		if err := shop.RestoreFreeze(context.Background(), userID, "2026-12-05", original, cutoff.Add(2*time.Minute)); err != nil {
			t.Fatalf("RestoreFreeze() got error %v, want nil", err)
		}
		if len(creditor.awarded) != 1 || creditor.awarded[0].Reason != vo.ReasonRefundStreakFreeze || creditor.awarded[0].Amount != 30 {
			t.Fatalf("refunds got %+v, want 1 refund of 30 coins", creditor.awarded)
		}
	})
}
