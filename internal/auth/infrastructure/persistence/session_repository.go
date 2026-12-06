package persistence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/auth/application/apperror"
	"github.com/viethung213/gym-companion/internal/auth/application/port"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SessionRepository implements port.SessionRepository using GORM over PostgreSQL.
type SessionRepository struct {
	db *gorm.DB
}

// Compile-time interface verification
var _ port.SessionRepository = (*SessionRepository)(nil)

// NewSessionRepository creates a new instance of SessionRepository.
func NewSessionRepository(db *gorm.DB) *SessionRepository {
	return &SessionRepository{db: db}
}

// Save inserts a new session token under a freshly generated token family.
func (r *SessionRepository) Save(ctx context.Context, token string, userID string, expiresAt time.Time) error {
	return r.SaveInFamily(ctx, token, userID, uuid.NewString(), expiresAt)
}

// SaveInFamily inserts or updates a session token belonging to a specific token family.
func (r *SessionRepository) SaveInFamily(
	ctx context.Context,
	token string,
	userID string,
	familyID string,
	expiresAt time.Time,
) error {
	dbSess := &SessionModel{
		Token:     hashToken(token),
		UserID:    userID,
		FamilyID:  familyID,
		CreatedAt: time.Now().UTC(),
		ExpiresAt: expiresAt.UTC(),
	}
	err := GetDB(ctx, r.db).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "token"}},
		DoUpdates: clause.AssignmentColumns([]string{"expires_at", "family_id", "revoked_at"}),
	}).Create(dbSess).Error

	if err != nil {
		return fmt.Errorf("gorm save session: %w", err)
	}
	return nil
}

// FindByToken retrieves a session by its token string.
func (r *SessionRepository) FindByToken(
	ctx context.Context,
	token string,
) (*port.SessionRecord, error) {
	var dbSess SessionModel
	err := GetDB(ctx, r.db).First(&dbSess, "token = ?", hashToken(token)).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperror.ErrSessionNotFound
		}
		return nil, fmt.Errorf("gorm find session: %w", err)
	}
	return dbSess.ToRepositoryRecord(), nil
}

// FindByTokenForUpdate retrieves a session with a row-level lock (SELECT FOR UPDATE).
func (r *SessionRepository) FindByTokenForUpdate(
	ctx context.Context,
	token string,
) (*port.SessionRecord, error) {
	var dbSess SessionModel
	err := GetDB(ctx, r.db).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		First(&dbSess, "token = ?", hashToken(token)).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperror.ErrSessionNotFound
		}
		return nil, fmt.Errorf("gorm find session for update: %w", err)
	}
	return dbSess.ToRepositoryRecord(), nil
}

// Revoke marks a session token as rotated/revoked while retaining it for reuse detection.
func (r *SessionRepository) Revoke(ctx context.Context, token string, revokedAt time.Time) error {
	ts := revokedAt.UTC()
	tx := GetDB(ctx, r.db).
		Model(&SessionModel{}).
		Where("token = ?", hashToken(token)).
		Update("revoked_at", ts)
	if tx.Error != nil {
		return fmt.Errorf("gorm revoke session: %w", tx.Error)
	}
	if tx.RowsAffected == 0 {
		return apperror.ErrSessionNotFound
	}
	return nil
}

// Delete removes a session token.
func (r *SessionRepository) Delete(ctx context.Context, token string) error {
	tx := GetDB(ctx, r.db).Where("token = ?", hashToken(token)).Delete(&SessionModel{})
	if tx.Error != nil {
		return fmt.Errorf("gorm delete session: %w", tx.Error)
	}
	if tx.RowsAffected == 0 {
		return apperror.ErrSessionNotFound
	}
	return nil
}

// DeleteByFamilyID revokes all sessions belonging to a token family.
func (r *SessionRepository) DeleteByFamilyID(ctx context.Context, familyID string) error {
	if familyID == "" {
		return nil
	}
	if err := GetDB(ctx, r.db).Where("family_id = ?", familyID).Delete(&SessionModel{}).Error; err != nil {
		return fmt.Errorf("gorm delete sessions by family: %w", err)
	}
	return nil
}

// DeleteAllByUserID revokes all active sessions for a user (e.g. force logout).
func (r *SessionRepository) DeleteAllByUserID(ctx context.Context, userID string) error {
	err := GetDB(ctx, r.db).Where("user_id = ?", userID).Delete(&SessionModel{}).Error
	if err != nil {
		return fmt.Errorf("gorm delete all user sessions: %w", err)
	}
	return nil
}

func hashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}
