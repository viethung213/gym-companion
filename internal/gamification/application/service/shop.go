package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/gamification/application/command"
	"github.com/viethung213/gym-companion/internal/gamification/application/port"
	"github.com/viethung213/gym-companion/internal/gamification/domain/repository"
	"github.com/viethung213/gym-companion/internal/gamification/domain/vo"
)

const (
	relayFrame        = "relay"
	streakFreezePrice = 30
)

var (
	ErrShopItem      = errors.New("unknown shop item")
	ErrShopOwned     = errors.New("shop item already owned")
	ErrShopPrice     = errors.New("shop price changed")
	ErrShopReplay    = errors.New("request key already used for a different purchase")
	ErrFrameNotOwned = errors.New("avatar frame is not owned")
)

type ShopItem struct {
	SKU   string
	Price int64
	Frame string
	Owned bool
}

type ShopAccount struct {
	UserID           string
	FreezeAcquiredAt *time.Time
	FreezePrice      int64
	OwnedFrame       string
	ActiveFrame      string
	Revision         int64
}

type ShopOrder struct {
	UserID        string
	Key           string
	SKU           string
	Price         int64
	TransactionID string
}

type FreezeCredit struct {
	AcquiredAt time.Time
	Price      int64
}

type CoinCreditor interface {
	AwardCoins(context.Context, port.AwardCoinsInput) (*port.AwardCoinsOutput, error)
}

type ShopRepository interface {
	GetAccounts(context.Context, []string) (map[string]ShopAccount, error)
	GetOverview(context.Context, string) (ShopAccount, int64, error)
	SaveAccount(context.Context, ShopAccount) error
	FindOrder(context.Context, string, string) (*ShopOrder, error)
	SaveOrder(context.Context, ShopOrder) error
}

type Shop struct {
	streaks repository.UserStreakRepository
	repo    ShopRepository
	spend   *command.SpendCoinsHandler
	credits CoinCreditor
	tx      port.TransactionManager
}

func NewShop(
	streaks repository.UserStreakRepository,
	repo ShopRepository,
	spend *command.SpendCoinsHandler,
	credits CoinCreditor,
	tx port.TransactionManager,
) *Shop {
	return &Shop{streaks: streaks, repo: repo, spend: spend, credits: credits, tx: tx}
}

func (s *Shop) Get(ctx context.Context, userID string) ([]ShopItem, ShopAccount, int64, error) {
	account, balance, err := s.repo.GetOverview(ctx, userID)
	if err != nil {
		return nil, ShopAccount{}, 0, err
	}
	return shopItems(account), account, balance, nil
}

func (s *Shop) Redeem(ctx context.Context, userID, sku, key string, expectedPrice int64) (string, error) {
	var receipt string
	err := s.tx.WithTransaction(ctx, func(txCtx context.Context) error {
		if _, err := s.streaks.FindByIDForUpdate(txCtx, userID); err != nil {
			return fmt.Errorf("lock shop user: %w", err)
		}
		order, err := s.repo.FindOrder(txCtx, userID, key)
		if err != nil {
			return err
		}
		if order != nil {
			if order.SKU != sku || order.Price != expectedPrice {
				return ErrShopReplay
			}
			receipt = order.TransactionID
			return nil
		}
		account, err := s.account(txCtx, userID)
		if err != nil {
			return err
		}
		item, err := findShopItem(account, sku, expectedPrice)
		if err != nil {
			return err
		}
		reason := vo.ReasonSpendStreakFreeze
		if item.Frame != "" {
			reason = vo.ReasonSpendCosmetic
		}
		result, err := s.spend.Handle(txCtx, command.SpendCoinsCommand{
			UserID: userID, Amount: item.Price, Reason: reason, ReferenceID: &item.SKU,
			IdempotencyKey: "shop:" + key, SpentAt: time.Now().UTC(),
		})
		if err != nil {
			return err
		}
		if item.Frame == "" {
			acquired := time.Now().UTC()
			account.FreezeAcquiredAt = &acquired
			account.FreezePrice = item.Price
		} else {
			account.OwnedFrame = item.Frame
		}
		if err := s.repo.SaveAccount(txCtx, account); err != nil {
			return err
		}
		receipt = result.TransactionID
		return s.repo.SaveOrder(txCtx, ShopOrder{
			UserID: userID, Key: key, SKU: sku, Price: item.Price, TransactionID: receipt,
		})
	})
	return receipt, err
}

func (s *Shop) SetFrame(ctx context.Context, userID, key string) (ShopAccount, error) {
	var result ShopAccount
	err := s.tx.WithTransaction(ctx, func(txCtx context.Context) error {
		if _, err := s.streaks.FindByIDForUpdate(txCtx, userID); err != nil {
			return fmt.Errorf("lock avatar appearance: %w", err)
		}
		account, err := s.account(txCtx, userID)
		if err != nil {
			return err
		}
		if key != "" && account.OwnedFrame != key {
			return ErrFrameNotOwned
		}
		if account.ActiveFrame != key {
			account.ActiveFrame = key
			account.Revision++
			if err := s.repo.SaveAccount(txCtx, account); err != nil {
				return err
			}
		}
		result = account
		return nil
	})
	return result, err
}

func (s *Shop) Appearances(ctx context.Context, userIDs []string) ([]ShopAccount, error) {
	accounts, err := s.repo.GetAccounts(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	result := make([]ShopAccount, 0, len(userIDs))
	for _, id := range userIDs {
		account := accounts[id]
		account.UserID = id
		result = append(result, account)
	}
	return result, nil
}

func (s *Shop) ConsumeFreeze(ctx context.Context, userID string, cutoff time.Time) (*FreezeCredit, error) {
	account, err := s.account(ctx, userID)
	if err != nil {
		return nil, err
	}
	if account.FreezeAcquiredAt == nil || !account.FreezeAcquiredAt.Before(cutoff) {
		return nil, nil
	}
	credit := &FreezeCredit{AcquiredAt: *account.FreezeAcquiredAt, Price: account.FreezePrice}
	account.FreezeAcquiredAt = nil
	return credit, s.repo.SaveAccount(ctx, account)
}

func (s *Shop) RestoreFreeze(
	ctx context.Context, userID, date string, credit FreezeCredit, now time.Time,
) error {
	account, err := s.account(ctx, userID)
	if err != nil {
		return err
	}
	if account.FreezeAcquiredAt == nil {
		account.FreezeAcquiredAt = &credit.AcquiredAt
		account.FreezePrice = credit.Price
		return s.repo.SaveAccount(ctx, account)
	}
	// The replacement keeps the inventory limit in place.
	_, err = s.credits.AwardCoins(ctx, port.AwardCoinsInput{
		UserID: userID, Amount: credit.Price, Reason: vo.ReasonRefundStreakFreeze,
		ReferenceID: &date, IdempotencyKey: "shop:freeze-refund:" + date,
		ActivityDate: date, OccurredAt: now,
	})
	return err
}

func (s *Shop) account(ctx context.Context, userID string) (ShopAccount, error) {
	accounts, err := s.repo.GetAccounts(ctx, []string{userID})
	account := accounts[userID]
	account.UserID = userID
	return account, err
}

func shopItems(account ShopAccount) []ShopItem {
	return []ShopItem{
		{SKU: "streak-freeze", Price: streakFreezePrice, Owned: account.FreezeAcquiredAt != nil},
		{SKU: "avatar-frame-relay", Price: 50, Frame: relayFrame, Owned: account.OwnedFrame == relayFrame},
	}
}

func findShopItem(account ShopAccount, sku string, expectedPrice int64) (ShopItem, error) {
	for _, item := range shopItems(account) {
		if item.SKU != sku {
			continue
		}
		if expectedPrice != item.Price {
			return ShopItem{}, ErrShopPrice
		}
		if item.Owned {
			return ShopItem{}, ErrShopOwned
		}
		return item, nil
	}
	return ShopItem{}, ErrShopItem
}
