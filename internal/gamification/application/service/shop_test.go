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
	"github.com/viethung213/gym-companion/internal/gamification/domain/repository"
	"github.com/viethung213/gym-companion/internal/gamification/domain/vo"
)

type fakeTxManager struct{}

func (fakeTxManager) WithTransaction(ctx context.Context, fn func(txCtx context.Context) error) error {
	return fn(ctx)
}

type fakeOutboxWriter struct{}

func (fakeOutboxWriter) WriteEvents(context.Context, string, string, []any) error { return nil }

type fakeStreakRepo struct {
	repository.UserStreakRepository

	streaks map[string]*aggregate.UserStreak
}

func (r *fakeStreakRepo) FindByID(_ context.Context, id string) (*aggregate.UserStreak, error) {
	return r.streaks[id], nil
}

func (r *fakeStreakRepo) FindByIDForUpdate(_ context.Context, id string) (*aggregate.UserStreak, error) {
	return r.streaks[id], nil
}

type fakeWalletRepo struct {
	repository.UserWalletRepository

	wallets map[string]*aggregate.UserWallet
	ledger  map[string]*entity.CoinLedgerEntry
}

func (r *fakeWalletRepo) FindByIDForUpdate(_ context.Context, id string) (*aggregate.UserWallet, error) {
	return r.wallets[id], nil
}

func (r *fakeWalletRepo) Save(_ context.Context, w *aggregate.UserWallet) error {
	r.wallets[w.UserID()] = w
	return nil
}

func (r *fakeWalletRepo) SaveLedgerEntry(_ context.Context, e *entity.CoinLedgerEntry) error {
	r.ledger[e.UserID+"|"+e.IdempotencyKey] = e
	return nil
}

func (r *fakeWalletRepo) FindLedgerEntryByIdempotencyKey(_ context.Context, id, key string) (*entity.CoinLedgerEntry, error) {
	return r.ledger[id+"|"+key], nil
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
	var balance int64
	if w := r.wallets.wallets[id]; w != nil {
		balance = w.Balance()
	}
	return acc, balance, err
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

type fakeCreditor struct{ awarded []port.AwardCoinsInput }

func (c *fakeCreditor) AwardCoins(_ context.Context, in port.AwardCoinsInput) (*port.AwardCoinsOutput, error) {
	c.awarded = append(c.awarded, in)
	return &port.AwardCoinsOutput{TransactionID: "tx-refund"}, nil
}

type countingDaySource struct{ calls int }

func (s *countingDaySource) Activities(context.Context, string, time.Time, time.Time) ([]service.PendingActivity, error) {
	s.calls++
	return nil, nil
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
	return service.NewShop(streaks, shopRepo, spend, creditor, fakeTxManager{}), shopRepo, creditor
}

func TestShopRedeemValidation(t *testing.T) {
	type give struct {
		balance, expectedPrice int64
		preOwned               bool
		sku                    string
	}
	tests := []struct {
		name    string
		give    give
		wantErr error
	}{
		{"unknown sku", give{balance: 100, expectedPrice: 30, sku: "mystery-box"}, service.ErrShopItem},
		{"price mismatch", give{balance: 100, expectedPrice: 25, sku: "streak-freeze"}, service.ErrShopPrice},
		{"already owned", give{balance: 100, expectedPrice: 30, preOwned: true, sku: "streak-freeze"}, service.ErrShopOwned},
		{"insufficient funds", give{balance: 15, expectedPrice: 30, sku: "streak-freeze"}, aggregate.ErrInsufficientFunds},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			shop, repo, _ := newTestShop(t, "user-1", tt.give.balance)
			if tt.give.preOwned {
				acquired := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
				repo.accounts["user-1"] = service.ShopAccount{UserID: "user-1", FreezeAcquiredAt: &acquired, FreezePrice: 30}
			}
			_, err := shop.Redeem(context.Background(), "user-1", tt.give.sku, "key-1", tt.give.expectedPrice)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Redeem() error got %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestShopRedeemIdempotentAndReplayGuard(t *testing.T) {
	shop, _, _ := newTestShop(t, "user-1", 100)
	ctx := context.Background()

	first, err := shop.Redeem(ctx, "user-1", "streak-freeze", "idem-1", 30)
	if err != nil {
		t.Fatalf("first Redeem() got %v, want nil", err)
	}
	second, err := shop.Redeem(ctx, "user-1", "streak-freeze", "idem-1", 30)
	if err != nil || first == "" || first != second {
		t.Fatalf("replay Redeem() got (%q, %v), want %q", second, err, first)
	}
	if _, err := shop.Redeem(ctx, "user-1", "streak-freeze", "idem-1", 50); !errors.Is(err, service.ErrShopReplay) {
		t.Fatalf("mismatched replay got %v, want %v", err, service.ErrShopReplay)
	}
	overview, err := shop.Get(ctx, "user-1")
	if err != nil || overview.Balance != 70 || len(overview.Items) != 1 || !overview.Items[0].Owned {
		t.Fatalf("Get() got (%+v, %v), want balance 70 and 1 owned freeze", overview, err)
	}
}

func TestShopConsumeAndRestoreFreeze(t *testing.T) {
	cutoff := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	t.Run("skips freeze acquired at cutoff", func(t *testing.T) {
		shop, repo, _ := newTestShop(t, "user-1", 100)
		acquired := cutoff
		repo.accounts["user-1"] = service.ShopAccount{UserID: "user-1", FreezeAcquiredAt: &acquired, FreezePrice: 30}
		if credit, err := shop.ConsumeFreeze(context.Background(), "user-1", cutoff); err != nil || credit != nil {
			t.Fatalf("ConsumeFreeze() got (%+v, %v), want (nil, nil)", credit, err)
		}
	})
	t.Run("restores freeze when slot empty and refunds when replacement exists", func(t *testing.T) {
		shop, repo, creditor := newTestShop(t, "user-1", 100)
		acquired := cutoff.Add(-time.Hour)
		repo.accounts["user-1"] = service.ShopAccount{UserID: "user-1", FreezeAcquiredAt: &acquired, FreezePrice: 30}
		credit, err := shop.ConsumeFreeze(context.Background(), "user-1", cutoff)
		if err != nil || credit == nil {
			t.Fatalf("ConsumeFreeze() got (%+v, %v), want non-nil credit", credit, err)
		}
		if err := shop.RestoreFreeze(context.Background(), "user-1", "2026-12-05", *credit, cutoff.Add(time.Minute)); err != nil {
			t.Fatalf("RestoreFreeze() empty slot got %v", err)
		}
		if got := repo.accounts["user-1"].FreezeAcquiredAt; got == nil || !got.Equal(acquired) {
			t.Fatalf("restored FreezeAcquiredAt got %v, want %v", got, acquired)
		}
		if err := shop.RestoreFreeze(context.Background(), "user-1", "2026-12-05", *credit, cutoff.Add(2*time.Minute)); err != nil {
			t.Fatalf("RestoreFreeze() replacement slot got %v", err)
		}
		if len(creditor.awarded) != 1 || creditor.awarded[0].Reason != vo.ReasonRefundStreakFreeze || creditor.awarded[0].Amount != 30 {
			t.Fatalf("refunds got %+v, want 1 refund of 30", creditor.awarded)
		}
	})
}

func TestStreakDaysVerifyBeforeBoundsDormantGap(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	streaks := &fakeStreakRepo{
		streaks: map[string]*aggregate.UserStreak{
			"dormant": aggregate.ReconstituteUserStreak("dormant", 5, 5, "2026-10-01", now),
		},
	}
	source := &countingDaySource{}
	days := service.NewStreakDays(streaks, fakeTxManager{}, fakeOutboxWriter{}, nil, source, nil)
	if err := days.VerifyBefore(context.Background(), "dormant", "2026-12-06", now); err != nil {
		t.Fatalf("VerifyBefore() got %v, want nil", err)
	}
	if source.calls > 3 {
		t.Fatalf("source lookups for 66-day gap got %d, want <= 3", source.calls)
	}
}
