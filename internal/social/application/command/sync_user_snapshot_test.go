package command

import (
	"context"
	"testing"

	"github.com/viethung213/gym-companion/internal/social/domain/entity"
)

func TestSyncUserSnapshotHandler(t *testing.T) {
	repo := &mockUserSnapshotRepo{users: make(map[string]*entity.UserSnapshot)}
	tx := &mockTxManager{}
	handler := NewSyncUserSnapshotHandler(repo, tx)

	err := handler.Handle(context.Background(), SyncUserSnapshotCommand{
		UserID:    "u-123",
		FullName:  "John Doe",
		AvatarURL: "https://avatar.png",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	u, _ := repo.GetByID(context.Background(), "u-123")
	if u == nil || u.FullName() != "John Doe" || u.AvatarURL() != "https://avatar.png" {
		t.Errorf("unexpected user snapshot: %+v", u)
	}

	err = handler.Handle(context.Background(), SyncUserSnapshotCommand{
		UserID:    "u-456",
		FullName:  "Jane Doe",
		AvatarURL: "",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	u2, _ := repo.GetByID(context.Background(), "u-456")
	if u2 == nil || u2.AvatarURL() != entity.DefaultAvatarURL {
		t.Errorf("expected default avatar url, got %+v", u2)
	}

	// Validation error: empty user
	err = handler.Handle(context.Background(), SyncUserSnapshotCommand{
		UserID: "",
	})
	if err == nil {
		t.Errorf("expected error on empty user id, got nil")
	}
}

func TestSyncUserSnapshotHandler_HandleIdentityPreservesRoleAndAvatar(t *testing.T) {
	repo := &mockUserSnapshotRepo{users: make(map[string]*entity.UserSnapshot)}
	tx := &mockTxManager{}
	handler := NewSyncUserSnapshotHandler(repo, tx)

	// Seed a brand user with custom avatar.
	if err := handler.Handle(context.Background(), SyncUserSnapshotCommand{
		UserID:    "brand-1",
		FullName:  "FitBrand",
		AvatarURL: "https://cdn.example.com/brand.png",
		Role:      "brand",
	}); err != nil {
		t.Fatalf("seed brand user: %v", err)
	}

	// Update identity with empty avatar — must keep brand role and custom avatar.
	if err := handler.HandleIdentity(context.Background(), SyncUserIdentityCommand{
		UserID:    "brand-1",
		FullName:  "FitBrand Official",
		AvatarURL: "",
	}); err != nil {
		t.Fatalf("HandleIdentity failed: %v", err)
	}

	got, _ := repo.GetByID(context.Background(), "brand-1")
	if got.Role() != "brand" {
		t.Errorf("got role %q, want %q", got.Role(), "brand")
	}
	if got.FullName() != "FitBrand Official" {
		t.Errorf("got fullName %q, want %q", got.FullName(), "FitBrand Official")
	}
	if got.AvatarURL() != "https://cdn.example.com/brand.png" {
		t.Errorf("got avatarURL %q, want %q", got.AvatarURL(), "https://cdn.example.com/brand.png")
	}
}
