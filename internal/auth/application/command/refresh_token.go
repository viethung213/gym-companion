package command

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/auth/application/apperror"
	"github.com/viethung213/gym-companion/internal/auth/application/port"
	"github.com/viethung213/gym-companion/internal/auth/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/auth/domain/derror"
	"github.com/viethung213/gym-companion/internal/auth/domain/repository"
)

// RefreshTokenCommand represents the command to generate a new access token using a refresh token.
type RefreshTokenCommand struct {
	RefreshToken string
}

// RefreshTokenResult holds the generated token response details.
type RefreshTokenResult struct {
	AccessToken  string
	RefreshToken string
}

// RefreshTokenHandler processes refresh token requests with rotation and reuse detection.
type RefreshTokenHandler struct {
	userRepo  repository.UserRepository
	keyRepo   port.KeyRepository
	sessRepo  port.SessionRepository
	tokenServ port.TokenService
	txManager port.TxManager
}

// NewRefreshTokenHandler constructs a new RefreshTokenHandler.
func NewRefreshTokenHandler(
	userRepo repository.UserRepository,
	keyRepo port.KeyRepository,
	sessRepo port.SessionRepository,
	tokenServ port.TokenService,
	txManager port.TxManager,
) *RefreshTokenHandler {
	return &RefreshTokenHandler{
		userRepo:  userRepo,
		keyRepo:   keyRepo,
		sessRepo:  sessRepo,
		tokenServ: tokenServ,
		txManager: txManager,
	}
}

// Handle validates and rotates the refresh token, revoking the entire token family on reuse detection.
func (h *RefreshTokenHandler) Handle(ctx context.Context, cmd RefreshTokenCommand) (*RefreshTokenResult, error) {
	var result *RefreshTokenResult
	var authErr error

	err := h.txManager.WithTransaction(ctx, func(txCtx context.Context) error {
		// 1. Lock and load session
		sess, err := h.sessRepo.FindByTokenForUpdate(txCtx, cmd.RefreshToken)
		if err != nil {
			authErr = apperror.ErrUnauthorized
			return nil
		}

		// 2. Reuse detection: a previously rotated/revoked token was presented again.
		// Revoke the entire token family and commit the revocation before returning Unauthorized.
		if sess.IsRevoked() {
			if sess.FamilyID != "" {
				if err := h.sessRepo.DeleteByFamilyID(txCtx, sess.FamilyID); err != nil {
					return fmt.Errorf("revoke compromised session family: %w", err)
				}
			}
			authErr = apperror.ErrUnauthorized
			return nil
		}

		// 3. Expiration check
		if sess.IsExpired() {
			if err := h.revokeSessionOrFamily(txCtx, sess, cmd.RefreshToken); err != nil {
				return fmt.Errorf("delete expired session: %w", err)
			}
			authErr = apperror.ErrUnauthorized
			return nil
		}

		// 4. Find user and validate account status
		user, err := h.userRepo.FindByID(txCtx, sess.UserID)
		if err != nil {
			return fmt.Errorf("find user: %w", err)
		}

		if user.Status() == aggregate.UserStatusLocked {
			_ = h.revokeSessionOrFamily(txCtx, sess, cmd.RefreshToken)
			authErr = derror.ErrUserLocked
			return nil
		}
		if user.Status() == aggregate.UserStatusSuspended {
			_ = h.revokeSessionOrFamily(txCtx, sess, cmd.RefreshToken)
			authErr = derror.ErrUserSuspended
			return nil
		}
		if user.Status() != aggregate.UserStatusActive {
			_ = h.revokeSessionOrFamily(txCtx, sess, cmd.RefreshToken)
			authErr = apperror.ErrUnauthorized
			return nil
		}

		// 5. Find active signing key
		activeKey, err := h.keyRepo.GetActiveKey(txCtx)
		if err != nil {
			return fmt.Errorf("active signing key not found: %w", err)
		}

		// 6. Generate fresh access token and rotated refresh token
		newAccessToken, _, err := h.tokenServ.GenerateAccessToken(txCtx, user, activeKey.ID)
		if err != nil {
			return fmt.Errorf("generate access token: %w", err)
		}

		newRefreshToken, newExpiresAt, err := h.tokenServ.GenerateRefreshToken(txCtx, user)
		if err != nil {
			return fmt.Errorf("generate refresh token: %w", err)
		}

		// 7. Mark old token revoked (retained for reuse detection) and save new token in same family
		familyID := sess.FamilyID
		if familyID == "" {
			familyID = uuid.NewString()
		}
		if err := h.sessRepo.Revoke(txCtx, cmd.RefreshToken, time.Now().UTC()); err != nil {
			return fmt.Errorf("revoke previous refresh token: %w", err)
		}
		if err := h.sessRepo.SaveInFamily(txCtx, newRefreshToken, user.ID(), familyID, newExpiresAt); err != nil {
			return fmt.Errorf("save rotated refresh token: %w", err)
		}

		result = &RefreshTokenResult{
			AccessToken:  newAccessToken,
			RefreshToken: newRefreshToken,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if authErr != nil {
		return nil, authErr
	}

	return result, nil
}

func (h *RefreshTokenHandler) revokeSessionOrFamily(
	ctx context.Context,
	sess *port.SessionRecord,
	rawToken string,
) error {
	if sess.FamilyID != "" {
		return h.sessRepo.DeleteByFamilyID(ctx, sess.FamilyID)
	}
	return h.sessRepo.Delete(ctx, rawToken)
}
