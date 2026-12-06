package persistence

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/viethung213/gym-companion/internal/auth/application/apperror"
	"gorm.io/gorm"
)

func setupSessionTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.Exec("ATTACH DATABASE ':memory:' AS auth;").Error; err != nil {
		t.Fatalf("attach auth schema: %v", err)
	}
	if err := db.Exec(`
		CREATE TABLE auth.sessions (
			token TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			family_id TEXT NOT NULL DEFAULT '',
			revoked_at DATETIME,
			created_at DATETIME NOT NULL,
			expires_at DATETIME NOT NULL
		);
	`).Error; err != nil {
		t.Fatalf("create sessions table: %v", err)
	}
	return db
}

func TestSessionRepository_RotationAndFamilyRevocation(t *testing.T) {
	db := setupSessionTestDB(t)
	repo := NewSessionRepository(db)
	ctx := context.Background()
	expiresAt := time.Now().UTC().Add(24 * time.Hour)

	// 1. Save creates a new family automatically
	if err := repo.Save(ctx, "rt-1", "user-1", expiresAt); err != nil {
		t.Fatalf("Save() error: %v", err)
	}
	sess1, err := repo.FindByTokenForUpdate(ctx, "rt-1")
	if err != nil {
		t.Fatalf("FindByTokenForUpdate() error: %v", err)
	}
	if sess1.FamilyID == "" {
		t.Fatalf("expected non-empty FamilyID")
	}
	if sess1.IsRevoked() {
		t.Fatalf("expected new session not to be revoked")
	}

	// 2. Rotate: revoke rt-1 and save rt-2 in same family
	if err := repo.Revoke(ctx, "rt-1", time.Now().UTC()); err != nil {
		t.Fatalf("Revoke() error: %v", err)
	}
	if err := repo.SaveInFamily(ctx, "rt-2", "user-1", sess1.FamilyID, expiresAt); err != nil {
		t.Fatalf("SaveInFamily() error: %v", err)
	}

	// Save a second device session in a separate family
	if err := repo.Save(ctx, "rt-other-device", "user-1", expiresAt); err != nil {
		t.Fatalf("Save(other device) error: %v", err)
	}

	revokedSess1, err := repo.FindByToken(ctx, "rt-1")
	if err != nil {
		t.Fatalf("FindByToken(rt-1) error: %v", err)
	}
	if !revokedSess1.IsRevoked() {
		t.Fatalf("expected rt-1 to be marked revoked")
	}

	// 3. DeleteByFamilyID removes rt-1 and rt-2 while keeping other device session
	if err := repo.DeleteByFamilyID(ctx, sess1.FamilyID); err != nil {
		t.Fatalf("DeleteByFamilyID() error: %v", err)
	}
	if _, err := repo.FindByToken(ctx, "rt-1"); !errors.Is(err, apperror.ErrSessionNotFound) {
		t.Errorf("expected rt-1 deleted, got err=%v", err)
	}
	if _, err := repo.FindByToken(ctx, "rt-2"); !errors.Is(err, apperror.ErrSessionNotFound) {
		t.Errorf("expected rt-2 deleted, got err=%v", err)
	}
	if _, err := repo.FindByToken(ctx, "rt-other-device"); err != nil {
		t.Errorf("expected other device session intact, got err=%v", err)
	}
}
