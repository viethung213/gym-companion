package persistence

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/viethung213/gym-companion/internal/solo_match/application/port"
	"gorm.io/gorm"
)

// SQLTransactionManager implements port.TransactionManager using GORM transaction.
type SQLTransactionManager struct {
	db *gorm.DB
}

var _ port.TransactionManager = (*SQLTransactionManager)(nil)
var _ port.PlayerTransaction = (*SQLTransactionManager)(nil)

// NewSQLTransactionManager creates a new instance of SQLTransactionManager.
func NewSQLTransactionManager(db *gorm.DB) *SQLTransactionManager {
	return &SQLTransactionManager{db: db}
}

// WithTransaction executes the callback function inside a database transaction context.
func (m *SQLTransactionManager) WithTransaction(
	ctx context.Context,
	fn func(txCtx context.Context) error,
) error {
	if existingTx := GetTx(ctx); existingTx != nil {
		return fn(ctx)
	}

	return m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txCtx := WithTx(ctx, tx)
		if err := fn(txCtx); err != nil {
			return err
		}
		return nil
	})
}

func (m *SQLTransactionManager) WithPlayers(
	ctx context.Context,
	userIDs []string,
	fn func(context.Context) error,
) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	keys := make([]int64, 0, len(userIDs))
	for _, userID := range userIDs {
		if userID == "" {
			return errors.New("lock solo player: empty user id")
		}
		sum := sha256.Sum256([]byte("solo_match:player:" + userID))
		keys = append(keys, int64(binary.BigEndian.Uint64(sum[:8])))
	}
	slices.Sort(keys)

	return m.WithTransaction(ctx, func(txCtx context.Context) error {
		for _, key := range slices.Compact(keys) {
			err := GetTx(txCtx).WithContext(txCtx).Exec("SELECT pg_advisory_xact_lock(?)", key).Error
			if err != nil {
				if ctx.Err() != nil {
					return fmt.Errorf("lock solo player: %w", ctx.Err())
				}
				return fmt.Errorf("lock solo player: %w", err)
			}
		}
		return fn(txCtx)
	})
}
