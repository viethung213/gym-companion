package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/auth/domain/derror"
	"github.com/viethung213/gym-companion/internal/auth/domain/entity"
	domainRepo "github.com/viethung213/gym-companion/internal/auth/domain/repository"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// OTPRepository implements domainRepo.OTPRepository using PostgreSQL and GORM.
type OTPRepository struct {
	db *gorm.DB
}

var _ domainRepo.OTPRepository = (*OTPRepository)(nil)

// NewOTPRepository creates a new OTPRepository instance.
func NewOTPRepository(db *gorm.DB) *OTPRepository {
	return &OTPRepository{db: db}
}

func toOTPModel(o *entity.OTP) *OTPModel {
	return &OTPModel{
		ID:                    o.ID(),
		Identifier:            o.Identifier(),
		OTPHash:               o.OTPHash(),
		Purpose:               o.Purpose(),
		Attempts:              o.Attempts(),
		MaxAttempts:           o.MaxAttempts(),
		ExpiresAt:             o.ExpiresAt(),
		ResendAvailableAt:     o.ResendAvailableAt(),
		IsUsed:                o.IsUsed(),
		CreatedAt:             o.CreatedAt(),
		VerifiedAt:            o.VerifiedAt(),
		RegistrationProofHash: o.RegistrationProofHash(),
	}
}

func (m *OTPModel) ToDomain() *entity.OTP {
	return entity.ReconstituteOTP(
		m.ID,
		m.Identifier,
		m.OTPHash,
		m.Purpose,
		m.Attempts,
		m.MaxAttempts,
		m.ExpiresAt,
		m.ResendAvailableAt,
		m.IsUsed,
		m.CreatedAt,
		m.VerifiedAt,
		m.RegistrationProofHash,
	)
}

// Save inserts a new OTP record.
func (r *OTPRepository) Save(ctx context.Context, otp *entity.OTP) error {
	m := toOTPModel(otp)
	if err := GetDB(ctx, r.db).Create(m).Error; err != nil {
		return fmt.Errorf("failed to save otp: %w", err)
	}
	return nil
}

// FindByID retrieves an OTP record by its ID (otp_token).
func (r *OTPRepository) FindByID(ctx context.Context, id string) (*entity.OTP, error) {
	var m OTPModel
	err := GetDB(ctx, r.db).Where("id = ?", id).First(&m).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, derror.ErrNotFound
		}
		return nil, fmt.Errorf("failed to find otp by id: %w", err)
	}
	return m.ToDomain(), nil
}

func (r *OTPRepository) FindByIDForUpdate(ctx context.Context, id string) (*entity.OTP, error) {
	if GetTx(ctx) == nil {
		return nil, errors.New("otp verification requires a transaction")
	}
	var model OTPModel
	err := GetDB(ctx, r.db).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ?", id).First(&model).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, derror.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("lock otp: %w", err)
	}
	return model.ToDomain(), nil
}

func (r *OTPRepository) ConsumeVerifiedRegistration(ctx context.Context, id, identifier, proofHash string) error {
	if GetTx(ctx) == nil {
		return errors.New("registration proof requires a transaction")
	}
	result := GetDB(ctx, r.db).Where("id = ? AND identifier = ? AND purpose = ?", id, identifier, entity.OTPPurposeRegister).
		Where("is_used = true AND registration_proof_hash = ?", proofHash).
		Where("verified_at > ?", time.Now().UTC().Add(-10*time.Minute)).
		Delete(&OTPModel{})
	if result.Error != nil {
		return fmt.Errorf("consume registration proof: %w", result.Error)
	}
	if result.RowsAffected != 1 {
		return derror.ErrOTPInvalidCode
	}
	return nil
}

// FindLatestActive finds the most recent active OTP for an identifier and purpose.
func (r *OTPRepository) FindLatestActive(ctx context.Context, identifier string, purpose string) (*entity.OTP, error) {
	var m OTPModel
	err := GetDB(ctx, r.db).
		Where("identifier = ? AND purpose = ? AND is_used = ?", identifier, purpose, false).
		Order("created_at DESC").
		First(&m).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil // No active OTP found
		}
		return nil, fmt.Errorf("failed to find active otp: %w", err)
	}
	return m.ToDomain(), nil
}

// Update updates an existing OTP record.
func (r *OTPRepository) Update(ctx context.Context, otp *entity.OTP) error {
	m := toOTPModel(otp)
	err := GetDB(ctx, r.db).
		Model(&OTPModel{}).
		Where("id = ?", m.ID).
		Updates(map[string]interface{}{
			"attempts":                m.Attempts,
			"is_used":                 m.IsUsed,
			"verified_at":             m.VerifiedAt,
			"registration_proof_hash": m.RegistrationProofHash,
		}).Error
	if err != nil {
		return fmt.Errorf("failed to update otp: %w", err)
	}
	return nil
}
