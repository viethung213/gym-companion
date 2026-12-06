package command

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/auth/application/port"
	"github.com/viethung213/gym-companion/internal/auth/domain/derror"
	"github.com/viethung213/gym-companion/internal/auth/domain/entity"
	"github.com/viethung213/gym-companion/internal/auth/domain/repository"
	"github.com/viethung213/gym-companion/internal/auth/domain/vo"
)

// VerifyOTPCommand contains data to verify an OTP.
type VerifyOTPCommand struct {
	OTPToken string
	Code     string
}

// VerifyOTPResult contains verification status and potential reset token.
type VerifyOTPResult struct {
	RegistrationProof string
	Valid             bool
	ResetToken        string
	Message           string
}

// VerifyOTPHandler handles OTP verification and issuance of reset tokens.
type VerifyOTPHandler struct {
	otpRepo        repository.OTPRepository
	resetTokenRepo repository.PasswordResetTokenRepository
	userRepo       repository.UserRepository
	hasher         port.Hasher
	txManager      port.TxManager
}

// NewVerifyOTPHandler creates a new VerifyOTPHandler.
func NewVerifyOTPHandler(
	otpRepo repository.OTPRepository,
	resetTokenRepo repository.PasswordResetTokenRepository,
	userRepo repository.UserRepository,
	hasher port.Hasher,
	txManager port.TxManager,
) *VerifyOTPHandler {
	return &VerifyOTPHandler{
		otpRepo:        otpRepo,
		resetTokenRepo: resetTokenRepo,
		userRepo:       userRepo,
		hasher:         hasher,
		txManager:      txManager,
	}
}

// Handle verifies the OTP code using otp_token.
func (h *VerifyOTPHandler) Handle(ctx context.Context, cmd VerifyOTPCommand) (*VerifyOTPResult, error) {
	if cmd.OTPToken == "" {
		return nil, fmt.Errorf("otp_token cannot be empty")
	}
	if cmd.Code == "" {
		return nil, fmt.Errorf("otp code cannot be empty")
	}

	if h.txManager == nil {
		return nil, fmt.Errorf("otp verification requires a transaction")
	}
	var result *VerifyOTPResult
	var verifyErr error
	err := h.txManager.WithTransaction(ctx, func(txCtx context.Context) error {
		otp, err := h.otpRepo.FindByIDForUpdate(txCtx, cmd.OTPToken)
		if err != nil {
			return fmt.Errorf("find otp: %w", err)
		}
		verifyErr = otp.Verify(cmd.Code, func(plain, hash string) bool {
			return h.hasher.Compare(hash, plain) == nil
		}, time.Now())
		var proof string
		if verifyErr == nil && otp.Purpose() == entity.OTPPurposeRegister {
			id, err := uuid.NewRandom()
			if err != nil {
				return fmt.Errorf("generate registration proof: %w", err)
			}
			proof = otp.ID() + "." + id.String()
			if err := otp.BindRegistrationProof(registrationProofHash(proof)); err != nil {
				return fmt.Errorf("bind registration proof: %w", err)
			}
		}
		if err := h.otpRepo.Update(txCtx, otp); err != nil {
			return fmt.Errorf("update otp state: %w", err)
		}
		// Invalid attempts must commit while the caller still receives the domain error.
		if verifyErr != nil {
			return nil
		}
		var resetToken string
		if otp.Purpose() == entity.OTPPurposeResetPassword {
			identifier, err := vo.NewIdentifier(otp.Identifier())
			if err != nil {
				verifyErr = derror.ErrNotFound
				return nil
			}
			user, err := h.userRepo.FindByIdentity(txCtx, string(identifier.Kind()), identifier.Value())
			if errors.Is(err, derror.ErrUserNotFound) || errors.Is(err, derror.ErrNotFound) || (err == nil && user == nil) {
				verifyErr = derror.ErrNotFound
				return nil
			}
			if err != nil {
				return fmt.Errorf("find password reset account: %w", err)
			}
			resetToken = uuid.NewString()
			proof := entity.NewPasswordResetToken(hashResetToken(resetToken), user.ID(), 15*time.Minute)
			if err := h.resetTokenRepo.Save(txCtx, proof); err != nil {
				return fmt.Errorf("save reset token: %w", err)
			}
		}
		result = &VerifyOTPResult{
			Valid: true, ResetToken: resetToken, RegistrationProof: proof,
			Message: "Xác thực mã OTP thành công",
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if verifyErr != nil {
		return nil, verifyErr
	}
	return result, nil
}

func registrationProofHash(proof string) string {
	digest := sha256.Sum256([]byte(proof))
	return hex.EncodeToString(digest[:])
}

func hashResetToken(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}
