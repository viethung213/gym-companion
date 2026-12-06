package repository

import (
	"context"

	"github.com/viethung213/gym-companion/internal/auth/domain/entity"
)

// PasswordResetTokenRepository defines the persistence port for PasswordResetToken.
// Implementations store and look up tokens by their SHA-256 hash rather than plaintext.
type PasswordResetTokenRepository interface {
	Save(ctx context.Context, token *entity.PasswordResetToken) error
	FindByToken(ctx context.Context, tokenHash string) (*entity.PasswordResetToken, error)
	FindByTokenForUpdate(ctx context.Context, tokenHash string) (*entity.PasswordResetToken, error)
	Update(ctx context.Context, token *entity.PasswordResetToken) error
}
