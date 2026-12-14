package command

import (
	"context"
	"fmt"

	"github.com/viethung213/gym-companion/internal/auth/application/port"
	"github.com/viethung213/gym-companion/internal/auth/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/auth/domain/derror"
	"github.com/viethung213/gym-companion/internal/auth/domain/repository"
	"github.com/viethung213/gym-companion/internal/auth/domain/vo"
)

// ChangePasswordCommand contains parameters for authenticated password change.
type ChangePasswordCommand struct {
	UserID          string
	OldPassword     string
	NewPassword     string
	ConfirmPassword string
}

// ChangePasswordResult contains result of change password operation.
type ChangePasswordResult struct {
	Success      bool
	Message      string
	AccessToken  string
	RefreshToken string
}

// ChangePasswordHandler handles password change for authenticated users.
type ChangePasswordHandler struct {
	userRepo     repository.UserRepository
	hasher       port.Hasher
	sessionRepo  port.SessionRepository
	keyRepo      port.KeyRepository
	tokenService port.TokenService
	txManager    port.TxManager
}

// NewChangePasswordHandler creates a new ChangePasswordHandler.
func NewChangePasswordHandler(
	userRepo repository.UserRepository,
	hasher port.Hasher,
	sessionRepo port.SessionRepository,
	keyRepo port.KeyRepository,
	tokenService port.TokenService,
	txManager port.TxManager,
) *ChangePasswordHandler {
	return &ChangePasswordHandler{
		userRepo:     userRepo,
		hasher:       hasher,
		sessionRepo:  sessionRepo,
		keyRepo:      keyRepo,
		tokenService: tokenService,
		txManager:    txManager,
	}
}

// Handle executes the password change, revokes all prior sessions, and issues fresh tokens.
func (h *ChangePasswordHandler) Handle(ctx context.Context, cmd ChangePasswordCommand) (*ChangePasswordResult, error) {
	if cmd.UserID == "" {
		return nil, derror.ErrUnauthorized
	}

	newPasswordVO, err := vo.NewConfirmedRawPassword(cmd.NewPassword, cmd.ConfirmPassword)
	if err != nil {
		return nil, err
	}

	user, err := h.userRepo.FindByID(ctx, cmd.UserID)
	if err != nil {
		return nil, fmt.Errorf("user not found: %w", err)
	}
	if user == nil {
		return nil, derror.ErrUnauthorized
	}

	if user.Status() == aggregate.UserStatusLocked {
		return nil, derror.ErrUserLocked
	}
	if user.Status() == aggregate.UserStatusSuspended {
		return nil, derror.ErrUserSuspended
	}
	if user.Status() != aggregate.UserStatusActive {
		return nil, derror.ErrUnauthorized
	}

	// Xác thực mật khẩu cũ
	if err := h.hasher.Compare(user.Identity().CredentialData(), cmd.OldPassword); err != nil {
		return nil, derror.ErrUnauthorized
	}

	// Băm mật khẩu mới
	newHashedPassword, err := h.hasher.Hash(newPasswordVO.Value())
	if err != nil {
		return nil, fmt.Errorf("hash new password: %w", err)
	}

	hashedVO, err := vo.NewHashedPassword(newHashedPassword)
	if err != nil {
		return nil, fmt.Errorf("invalid hashed password: %w", err)
	}

	activeKey, err := h.keyRepo.GetActiveKey(ctx)
	if err != nil {
		return nil, fmt.Errorf("retrieve active key: %w", err)
	}

	accessToken, _, err := h.tokenService.GenerateAccessToken(ctx, user, activeKey.ID)
	if err != nil {
		return nil, fmt.Errorf("generate access token: %w", err)
	}

	refreshToken, expiresAt, err := h.tokenService.GenerateRefreshToken(ctx, user)
	if err != nil {
		return nil, fmt.Errorf("generate refresh token: %w", err)
	}

	user.UpdatePassword(hashedVO.Value())

	err = h.txManager.WithTransaction(ctx, func(txCtx context.Context) error {
		if err := h.userRepo.Update(txCtx, user); err != nil {
			return fmt.Errorf("update user password: %w", err)
		}
		if err := h.sessionRepo.DeleteAllByUserID(txCtx, user.ID()); err != nil {
			return fmt.Errorf("revoke user sessions: %w", err)
		}
		if err := h.sessionRepo.Save(txCtx, refreshToken, user.ID(), expiresAt); err != nil {
			return fmt.Errorf("save new session: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	return &ChangePasswordResult{
		Success:      true,
		Message:      "Đổi mật khẩu thành công",
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
	}, nil
}
