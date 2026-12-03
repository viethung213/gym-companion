package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/viethung213/gym-companion/internal/auth/domain/derror"
	"github.com/viethung213/gym-companion/internal/auth/domain/entity"
	"gorm.io/gorm"
)

func newBrandRequestSQLite(t *testing.T) *BrandRequestRepository {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.Exec("ATTACH DATABASE ':memory:' AS auth;").Error; err != nil {
		t.Fatalf("attach auth schema: %v", err)
	}
	if err := db.Exec(`
		CREATE TABLE auth.brand_requests (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			brand_name TEXT NOT NULL,
			description TEXT,
			contact_phone TEXT NOT NULL,
			address TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending',
			rejection_reason TEXT,
			reviewed_by TEXT,
			reviewed_at DATETIME,
			created_at DATETIME,
			updated_at DATETIME
		);
	`).Error; err != nil {
		t.Fatalf("create brand_requests: %v", err)
	}
	return NewBrandRequestRepository(db)
}

func TestFindLatestByUserID_ReturnsNewestApplicationOfThatUser(t *testing.T) {
	repo := newBrandRequestSQLite(t)
	ctx := context.Background()
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

	rejected, err := entity.NewBrandRequest("req-old", "user-1", "FitGear", "Gym gear shop", "0901234567", "1 Le Loi", start)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if err := rejected.Reject("admin-1", "Missing business licence", start.Add(time.Hour)); err != nil {
		t.Fatalf("reject: %v", err)
	}
	pending, _ := entity.NewBrandRequest("req-new", "user-1", "FitGear VN", "Gym gear shop", "0901234567", "1 Le Loi", start.Add(48*time.Hour))
	other, _ := entity.NewBrandRequest("req-other", "user-2", "Other", "Another brand", "0907654321", "2 Le Loi", start.Add(72*time.Hour))
	for _, r := range []*entity.BrandRequest{rejected, pending, other} {
		if err := repo.Create(ctx, r); err != nil {
			t.Fatalf("create %s: %v", r.ID(), err)
		}
	}

	got, err := repo.FindLatestByUserID(ctx, "user-1")
	if err != nil {
		t.Fatalf("find latest: %v", err)
	}
	if got.ID() != "req-new" || got.Status() != entity.BrandRequestStatusPending {
		t.Fatalf("expected the newer pending request, got %s (%s)", got.ID(), got.Status())
	}
}

func TestFindLatestByUserID_NotFoundForUserWhoNeverApplied(t *testing.T) {
	repo := newBrandRequestSQLite(t)

	_, err := repo.FindLatestByUserID(context.Background(), "user-without-request")
	if err != derror.ErrBrandRequestNotFound {
		t.Fatalf("expected ErrBrandRequestNotFound, got %v", err)
	}
}
