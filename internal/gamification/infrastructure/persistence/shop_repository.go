package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/gamification/application/service"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const shopAccounts = "gamification.user_shop"
const shopOrders = "gamification.shop_redemptions"

type ShopRepository struct{ db *gorm.DB }

var _ service.ShopRepository = (*ShopRepository)(nil)

func NewShopRepository(db *gorm.DB) *ShopRepository { return &ShopRepository{db: db} }

func (r *ShopRepository) GetOverview(ctx context.Context, id string) (service.ShopAccount, int64, error) {
	var row struct {
		FreezeAcquiredAt *time.Time
		FreezePrice      int64
		Balance          int64
	}
	err := GetDB(ctx, r.db).Raw(`
		SELECT s.freeze_acquired_at, COALESCE(s.freeze_price, 0) AS freeze_price,
		       COALESCE(w.balance, 0) AS balance
		FROM (SELECT CAST(? AS UUID) AS user_id) AS requested
		LEFT JOIN gamification.user_shop s USING (user_id)
		LEFT JOIN gamification.user_wallet w USING (user_id)`, id).Scan(&row).Error
	if err != nil {
		return service.ShopAccount{}, 0, fmt.Errorf("read shop overview: %w", err)
	}
	return service.ShopAccount{
		UserID: id, FreezeAcquiredAt: row.FreezeAcquiredAt, FreezePrice: row.FreezePrice,
	}, row.Balance, nil
}

func (r *ShopRepository) GetAccount(ctx context.Context, id string) (service.ShopAccount, error) {
	var row service.ShopAccount
	err := GetDB(ctx, r.db).Table(shopAccounts).Where("user_id = ?", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return service.ShopAccount{UserID: id}, nil
	}
	if err != nil {
		return service.ShopAccount{}, fmt.Errorf("get shop account: %w", err)
	}
	return row, nil
}

func (r *ShopRepository) SaveAccount(ctx context.Context, account service.ShopAccount) error {
	values := map[string]any{
		"user_id":            account.UserID,
		"freeze_acquired_at": account.FreezeAcquiredAt,
		"freeze_price":       account.FreezePrice,
	}
	err := GetDB(ctx, r.db).Table(shopAccounts).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"freeze_acquired_at", "freeze_price"}),
	}).Create(values).Error
	if err != nil {
		return fmt.Errorf("save shop account: %w", err)
	}
	return nil
}

func (r *ShopRepository) FindOrder(ctx context.Context, userID, key string) (*service.ShopOrder, error) {
	var row struct {
		UserID         string
		IdempotencyKey string
		SKU            string
		Price          int64
		TransactionID  string
	}
	err := GetDB(ctx, r.db).Table(shopOrders).Where("user_id = ? AND idempotency_key = ?", userID, key).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find shop order: %w", err)
	}
	return &service.ShopOrder{
		UserID: row.UserID, Key: row.IdempotencyKey, SKU: row.SKU, Price: row.Price,
		TransactionID: row.TransactionID,
	}, nil
}

func (r *ShopRepository) SaveOrder(ctx context.Context, order service.ShopOrder) error {
	err := GetDB(ctx, r.db).Table(shopOrders).Create(map[string]any{
		"user_id": order.UserID, "idempotency_key": order.Key, "sku": order.SKU,
		"price": order.Price, "transaction_id": order.TransactionID,
	}).Error
	if err != nil {
		return fmt.Errorf("save shop order: %w", err)
	}
	return nil
}
