package query

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/auth/domain/derror"
	"github.com/viethung213/gym-companion/internal/auth/domain/entity"
	"github.com/viethung213/gym-companion/internal/auth/domain/repository"
)

type latestBrandRequestRepo struct {
	repository.BrandRequestRepository
	latest *entity.BrandRequest
	err    error
}

func (r *latestBrandRequestRepo) FindLatestByUserID(_ context.Context, _ string) (*entity.BrandRequest, error) {
	return r.latest, r.err
}

func TestGetMyBrandRequest_ReturnsTheLatestApplication(t *testing.T) {
	req, _ := entity.NewBrandRequest("req-1", "user-1", "FitGear", "Gym gear shop", "0901234567", "1 Le Loi", time.Now())
	h := NewGetMyBrandRequestHandler(&latestBrandRequestRepo{latest: req})

	got, err := h.Handle(context.Background(), "user-1")
	if err != nil || got != req {
		t.Fatalf("expected the latest request, got %v, %v", got, err)
	}
}

func TestGetMyBrandRequest_NoApplicationIsNotAnError(t *testing.T) {
	h := NewGetMyBrandRequestHandler(&latestBrandRequestRepo{err: derror.ErrBrandRequestNotFound})

	got, err := h.Handle(context.Background(), "user-1")
	if err != nil || got != nil {
		t.Fatalf("expected no request and no error, got %v, %v", got, err)
	}
}

func TestGetMyBrandRequest_StorageFailureIsReturned(t *testing.T) {
	boom := errors.New("db down")
	h := NewGetMyBrandRequestHandler(&latestBrandRequestRepo{err: boom})

	if _, err := h.Handle(context.Background(), "user-1"); !errors.Is(err, boom) {
		t.Fatalf("expected storage error, got %v", err)
	}
}

func TestGetMyBrandRequest_RequiresAUser(t *testing.T) {
	h := NewGetMyBrandRequestHandler(&latestBrandRequestRepo{})

	if _, err := h.Handle(context.Background(), ""); !errors.Is(err, derror.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized, got %v", err)
	}
}
