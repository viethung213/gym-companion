package persistence

import (
	"context"
	"errors"
	"fmt"

	"github.com/viethung213/gym-companion/internal/auth/domain/derror"
	"github.com/viethung213/gym-companion/internal/auth/domain/entity"
	domainRepo "github.com/viethung213/gym-companion/internal/auth/domain/repository"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PasswordResetTokenRepository implements domainRepo.PasswordResetTokenRepository using PostgreSQL and GORM.
type PasswordResetTokenRepository struct {
	db *gorm.DB
}

var _ domainRepo.PasswordResetTokenRepository = (*PasswordResetTokenRepository)(nil)

// NewPasswordResetTokenRepository creates a new PasswordResetTokenRepository instance.
func NewPasswordResetTokenRepository(db *gorm.DB) *PasswordResetTokenRepository {
	return &PasswordResetTokenRepository{db: db}
}

func toPasswordResetTokenModel(t *entity.PasswordResetToken) *PasswordResetTokenModel {
	return &PasswordResetTokenModel{
		Token:     t.Token(),
		UserID:    t.UserID(),
		ExpiresAt: t.ExpiresAt(),
		IsUsed:    t.IsUsed(),
		CreatedAt: t.CreatedAt(),
	}
}

func (m *PasswordResetTokenModel) ToDomain() *entity.PasswordResetToken {
	return entity.ReconstitutePasswordResetToken(
		m.Token,
		m.UserID,
		m.ExpiresAt,
		m.IsUsed,
		m.CreatedAt,
	)
}

// Save inserts a new password reset token.
func (r *PasswordResetTokenRepository) Save(ctx context.Context, token *entity.PasswordResetToken) error {
	m := toPasswordResetTokenModel(token)
	if err := GetDB(ctx, r.db).Create(m).Error; err != nil {
		return fmt.Errorf("failed to save password reset token: %w", err)
	}
	return nil
}

// FindByToken retrieves a reset token record by its hashed token digest.
func (r *PasswordResetTokenRepository) FindByToken(ctx context.Context, tokenHash string) (*entity.PasswordResetToken, error) {
	var m PasswordResetTokenModel
	err := GetDB(ctx, r.db).Where("token = ?", tokenHash).First(&m).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, derror.ErrNotFound
		}
		return nil, fmt.Errorf("find password reset token: %w", err)
	}
	return m.ToDomain(), nil
}

// FindByTokenForUpdate retrieves a reset token record with row-level lock (SELECT FOR UPDATE) by its hashed token digest.
func (r *PasswordResetTokenRepository) FindByTokenForUpdate(ctx context.Context, tokenHash string) (*entity.PasswordResetToken, error) {
	var m PasswordResetTokenModel
	err := GetDB(ctx, r.db).Clauses(clause.Locking{Strength: "UPDATE"}).Where("token = ?", tokenHash).First(&m).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, derror.ErrNotFound
		}
		return nil, fmt.Errorf("find password reset token for update: %w", err)
	}
	return m.ToDomain(), nil
}

// Update updates an existing reset token (marking it as used).
func (r *PasswordResetTokenRepository) Update(ctx context.Context, token *entity.PasswordResetToken) error {
	m := toPasswordResetTokenModel(token)
	err := GetDB(ctx, r.db).
		Model(&PasswordResetTokenModel{}).
		Where("token = ?", m.Token).
		Update("is_used", m.IsUsed).Error
	if err != nil {
		return fmt.Errorf("failed to update password reset token: %w", err)
	}
	return nil
}
