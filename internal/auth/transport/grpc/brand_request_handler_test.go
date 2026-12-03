//go:build unit

package grpc

import (
	"context"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/auth/application/query"
	"github.com/viethung213/gym-companion/internal/auth/domain/entity"
	"github.com/viethung213/gym-companion/internal/auth/domain/repository"
	authv1message "github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/auth/v1/message"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type ownBrandRequestRepo struct {
	repository.BrandRequestRepository
	byUser map[string]*entity.BrandRequest
}

func (r ownBrandRequestRepo) FindLatestByUserID(_ context.Context, userID string) (*entity.BrandRequest, error) {
	if req, ok := r.byUser[userID]; ok {
		return req, nil
	}
	return nil, nil
}

func TestGRPCHandler_GetMyBrandRequest(t *testing.T) {
	req, _ := entity.NewBrandRequest("req-1", "user-1", "FitGear", "Gym gear shop", "0901234567", "1 Le Loi", time.Now())
	h := &GRPCHandler{getMyBrandRequestHandler: query.NewGetMyBrandRequestHandler(
		ownBrandRequestRepo{byUser: map[string]*entity.BrandRequest{"user-1": req}},
	)}

	t.Run("anonymous caller is refused", func(t *testing.T) {
		_, err := h.GetMyBrandRequest(context.Background(), &authv1message.GetMyBrandRequestRequest{})
		if status.Code(err) != codes.Unauthenticated {
			t.Fatalf("expected Unauthenticated, got %v", err)
		}
	})

	t.Run("caller sees their own pending application", func(t *testing.T) {
		ctx := middleware.WithActor(context.Background(), "user-1", "Member")
		res, err := h.GetMyBrandRequest(ctx, &authv1message.GetMyBrandRequestRequest{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.GetRequest().GetId() != "req-1" ||
			res.GetRequest().GetStatus() != authv1message.BrandRequestStatus_BRAND_REQUEST_STATUS_PENDING {
			t.Fatalf("expected pending req-1, got %v", res.GetRequest())
		}
	})

	t.Run("caller who never applied gets an empty answer", func(t *testing.T) {
		ctx := middleware.WithActor(context.Background(), "user-2", "Member")
		res, err := h.GetMyBrandRequest(ctx, &authv1message.GetMyBrandRequestRequest{})
		if err != nil || res.GetRequest() != nil {
			t.Fatalf("expected empty response, got %v, %v", res, err)
		}
	})
}
