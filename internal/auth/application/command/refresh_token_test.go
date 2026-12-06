//go:build unit

package command

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/auth/application/apperror"
	"github.com/viethung213/gym-companion/internal/auth/application/port"
	"github.com/viethung213/gym-companion/internal/auth/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/auth/domain/derror"
)

func TestRefreshTokenHandler_Handle(t *testing.T) {
	ctx := context.Background()

	// Setup user
	userID := "e3fa878c-02cf-4b72-9118-8f8319fbc74b"
	ident := aggregate.NewIdentity("id-1", aggregate.IdentityTypeEmail, "test@example.com", "", nil, time.Now(), time.Now())
	user := aggregate.RegisterUser(userID, "Test User", ident, "")

	txMgr := &mockTxManager{}

	t.Run("Success_RotatesTokenInSameFamily", func(t *testing.T) {
		userRepo := &mockUserRepo{users: map[string]*aggregate.User{userID: user}}
		keyRepo := &mockKeyRepo{
			keys: []*port.JWKRecord{
				{ID: "key-1", Status: port.KeyStatusActive, ExpiresAt: time.Now().Add(24 * time.Hour)},
			},
		}
		sessRepo := &mockSessionRepo{
			sessions: map[string]*port.SessionRecord{
				"valid-token": {
					Token:     "valid-token",
					UserID:    userID,
					FamilyID:  "fam-1",
					ExpiresAt: time.Now().Add(24 * time.Hour),
				},
			},
		}
		tokenServ := mockTokenService{}

		handler := NewRefreshTokenHandler(userRepo, keyRepo, sessRepo, tokenServ, txMgr)
		res, err := handler.Handle(ctx, RefreshTokenCommand{RefreshToken: "valid-token"})
		if err != nil {
			t.Fatalf("expected success, got error: %v", err)
		}

		if res.AccessToken != "mock-access-token" {
			t.Errorf("got access token %s, want %s", res.AccessToken, "mock-access-token")
		}
		if res.RefreshToken != "mock-refresh-token" {
			t.Errorf("got refresh token %s, want rotated token %s", res.RefreshToken, "mock-refresh-token")
		}

		oldSess, err := sessRepo.FindByToken(ctx, "valid-token")
		if err != nil {
			t.Fatalf("expected old token to remain for reuse detection, got err=%v", err)
		}
		if !oldSess.IsRevoked() {
			t.Errorf("expected old token to be marked revoked")
		}

		newSess, err := sessRepo.FindByToken(ctx, "mock-refresh-token")
		if err != nil {
			t.Fatalf("expected new rotated token to be saved, got err=%v", err)
		}
		if newSess.FamilyID != "fam-1" {
			t.Errorf("got new token familyID %q, want %q", newSess.FamilyID, "fam-1")
		}
		if newSess.IsRevoked() {
			t.Errorf("expected new token to be active (not revoked)")
		}
	})

	t.Run("ReuseDetected_ShouldRevokeEntireFamilyOnly", func(t *testing.T) {
		revokedAt := time.Now().Add(-5 * time.Minute)
		userRepo := &mockUserRepo{users: map[string]*aggregate.User{userID: user}}
		keyRepo := &mockKeyRepo{
			keys: []*port.JWKRecord{
				{ID: "key-1", Status: port.KeyStatusActive, ExpiresAt: time.Now().Add(24 * time.Hour)},
			},
		}
		sessRepo := &mockSessionRepo{
			sessions: map[string]*port.SessionRecord{
				"rt-1-revoked": {
					Token:     "rt-1-revoked",
					UserID:    userID,
					FamilyID:  "fam-compromised",
					RevokedAt: &revokedAt,
					ExpiresAt: time.Now().Add(24 * time.Hour),
				},
				"rt-2-active": {
					Token:     "rt-2-active",
					UserID:    userID,
					FamilyID:  "fam-compromised",
					ExpiresAt: time.Now().Add(24 * time.Hour),
				},
				"rt-other-device": {
					Token:     "rt-other-device",
					UserID:    userID,
					FamilyID:  "fam-other-device",
					ExpiresAt: time.Now().Add(24 * time.Hour),
				},
			},
		}
		tokenServ := mockTokenService{}

		handler := NewRefreshTokenHandler(userRepo, keyRepo, sessRepo, tokenServ, txMgr)
		_, err := handler.Handle(ctx, RefreshTokenCommand{RefreshToken: "rt-1-revoked"})
		if !errors.Is(err, apperror.ErrUnauthorized) {
			t.Fatalf("got error %v, want %v", err, apperror.ErrUnauthorized)
		}

		if _, err := sessRepo.FindByToken(ctx, "rt-1-revoked"); !errors.Is(err, apperror.ErrSessionNotFound) {
			t.Errorf("expected rt-1-revoked to be deleted, got err=%v", err)
		}
		if _, err := sessRepo.FindByToken(ctx, "rt-2-active"); !errors.Is(err, apperror.ErrSessionNotFound) {
			t.Errorf("expected rt-2-active in compromised family to be revoked, got err=%v", err)
		}
		if _, err := sessRepo.FindByToken(ctx, "rt-other-device"); err != nil {
			t.Errorf("expected session on other device family to remain intact, got err=%v", err)
		}
	})

	t.Run("InvalidToken_SessionNotFound", func(t *testing.T) {
		userRepo := &mockUserRepo{users: map[string]*aggregate.User{userID: user}}
		keyRepo := &mockKeyRepo{
			keys: []*port.JWKRecord{
				{ID: "key-1", Status: port.KeyStatusActive, ExpiresAt: time.Now().Add(24 * time.Hour)},
			},
		}
		sessRepo := &mockSessionRepo{sessions: map[string]*port.SessionRecord{}}
		tokenServ := mockTokenService{}

		handler := NewRefreshTokenHandler(userRepo, keyRepo, sessRepo, tokenServ, txMgr)
		_, err := handler.Handle(ctx, RefreshTokenCommand{RefreshToken: "invalid-token"})
		if !errors.Is(err, apperror.ErrUnauthorized) {
			t.Errorf("got error %v, want %v", err, apperror.ErrUnauthorized)
		}
	})

	t.Run("ExpiredToken_ShouldDeleteSessionAndFail", func(t *testing.T) {
		userRepo := &mockUserRepo{users: map[string]*aggregate.User{userID: user}}
		keyRepo := &mockKeyRepo{
			keys: []*port.JWKRecord{
				{ID: "key-1", Status: port.KeyStatusActive, ExpiresAt: time.Now().Add(24 * time.Hour)},
			},
		}
		sessRepo := &mockSessionRepo{
			sessions: map[string]*port.SessionRecord{
				"expired-token": {
					Token:     "expired-token",
					UserID:    userID,
					FamilyID:  "fam-expired",
					ExpiresAt: time.Now().Add(-1 * time.Hour), // expired
				},
			},
		}
		tokenServ := mockTokenService{}

		handler := NewRefreshTokenHandler(userRepo, keyRepo, sessRepo, tokenServ, txMgr)
		_, err := handler.Handle(ctx, RefreshTokenCommand{RefreshToken: "expired-token"})
		if !errors.Is(err, apperror.ErrUnauthorized) {
			t.Errorf("got error %v, want %v", err, apperror.ErrUnauthorized)
		}

		// Verify session was deleted from repository
		_, err = sessRepo.FindByToken(ctx, "expired-token")
		if !errors.Is(err, apperror.ErrSessionNotFound) {
			t.Errorf("expected session to be deleted, find returned: %v", err)
		}
	})

	t.Run("UserNotFound", func(t *testing.T) {
		userRepo := &mockUserRepo{users: map[string]*aggregate.User{}} // empty
		keyRepo := &mockKeyRepo{
			keys: []*port.JWKRecord{
				{ID: "key-1", Status: port.KeyStatusActive, ExpiresAt: time.Now().Add(24 * time.Hour)},
			},
		}
		sessRepo := &mockSessionRepo{
			sessions: map[string]*port.SessionRecord{
				"valid-token": {
					Token:     "valid-token",
					UserID:    userID,
					FamilyID:  "fam-1",
					ExpiresAt: time.Now().Add(24 * time.Hour),
				},
			},
		}
		tokenServ := mockTokenService{}

		handler := NewRefreshTokenHandler(userRepo, keyRepo, sessRepo, tokenServ, txMgr)
		_, err := handler.Handle(ctx, RefreshTokenCommand{RefreshToken: "valid-token"})
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if !errors.Is(err, derror.ErrUserNotFound) {
			t.Errorf("unexpected error: %v", err)
		}
	})

	t.Run("ActiveKeyNotFound", func(t *testing.T) {
		userRepo := &mockUserRepo{users: map[string]*aggregate.User{userID: user}}
		keyRepo := &mockKeyRepo{keys: []*port.JWKRecord{}} // empty
		sessRepo := &mockSessionRepo{
			sessions: map[string]*port.SessionRecord{
				"valid-token": {
					Token:     "valid-token",
					UserID:    userID,
					FamilyID:  "fam-1",
					ExpiresAt: time.Now().Add(24 * time.Hour),
				},
			},
		}
		tokenServ := mockTokenService{}

		handler := NewRefreshTokenHandler(userRepo, keyRepo, sessRepo, tokenServ, txMgr)
		_, err := handler.Handle(ctx, RefreshTokenCommand{RefreshToken: "valid-token"})
		if err == nil {
			t.Fatal("expected error, got nil")
		}
	})

	t.Run("LockedUser_ShouldDeleteSessionAndFail", func(t *testing.T) {
		lockedUser := aggregate.RegisterUser("locked-uid", "Locked User", ident, "")
		_ = lockedUser.Lock()
		userRepo := &mockUserRepo{users: map[string]*aggregate.User{"locked-uid": lockedUser}}
		keyRepo := &mockKeyRepo{
			keys: []*port.JWKRecord{
				{ID: "key-1", Status: port.KeyStatusActive, ExpiresAt: time.Now().Add(24 * time.Hour)},
			},
		}
		sessRepo := &mockSessionRepo{
			sessions: map[string]*port.SessionRecord{
				"locked-token": {
					Token:     "locked-token",
					UserID:    "locked-uid",
					FamilyID:  "fam-locked",
					ExpiresAt: time.Now().Add(24 * time.Hour),
				},
			},
		}
		tokenServ := mockTokenService{}

		handler := NewRefreshTokenHandler(userRepo, keyRepo, sessRepo, tokenServ, txMgr)
		_, err := handler.Handle(ctx, RefreshTokenCommand{RefreshToken: "locked-token"})
		if !errors.Is(err, derror.ErrUserLocked) {
			t.Errorf("got error %v, want %v", err, derror.ErrUserLocked)
		}

		// Verify session was deleted
		if _, ok := sessRepo.sessions["locked-token"]; ok {
			t.Error("expected locked session to be revoked")
		}
	})
}
