package port

import (
	"context"
	"time"
)

// SessionRecord is a plain data transfer object representing a user session.
type SessionRecord struct {
	Token     string
	UserID    string
	FamilyID  string
	RevokedAt *time.Time
	CreatedAt time.Time
	ExpiresAt time.Time
}

// IsExpired checks if the session is past its expiration time.
func (s *SessionRecord) IsExpired() bool {
	return time.Now().UTC().After(s.ExpiresAt.UTC())
}

// IsRevoked reports whether this refresh token has already been rotated or revoked.
func (s *SessionRecord) IsRevoked() bool {
	return s.RevokedAt != nil
}

// SessionRepository defines the persistence port for session management.
type SessionRepository interface {
	Save(ctx context.Context, token string, userID string, expiresAt time.Time) error
	SaveInFamily(ctx context.Context, token string, userID string, familyID string, expiresAt time.Time) error
	FindByToken(ctx context.Context, token string) (*SessionRecord, error)
	FindByTokenForUpdate(ctx context.Context, token string) (*SessionRecord, error)
	Revoke(ctx context.Context, token string, revokedAt time.Time) error
	Delete(ctx context.Context, token string) error
	DeleteByFamilyID(ctx context.Context, familyID string) error
	DeleteAllByUserID(ctx context.Context, userID string) error
}
