package query

import (
	"context"
	"errors"
	"fmt"

	"github.com/viethung213/gym-companion/internal/auth/domain/derror"
	"github.com/viethung213/gym-companion/internal/auth/domain/entity"
	"github.com/viethung213/gym-companion/internal/auth/domain/repository"
)

// GetMyBrandRequestHandler returns the latest brand application of the signed-in user.
type GetMyBrandRequestHandler struct {
	brandRepo repository.BrandRequestRepository
}

// NewGetMyBrandRequestHandler creates a new instance of GetMyBrandRequestHandler.
func NewGetMyBrandRequestHandler(brandRepo repository.BrandRequestRepository) *GetMyBrandRequestHandler {
	return &GetMyBrandRequestHandler{brandRepo: brandRepo}
}

// Handle returns nil without error when the user has never applied.
func (h *GetMyBrandRequestHandler) Handle(ctx context.Context, userID string) (*entity.BrandRequest, error) {
	if userID == "" {
		return nil, derror.ErrUnauthorized
	}
	req, err := h.brandRepo.FindLatestByUserID(ctx, userID)
	if errors.Is(err, derror.ErrBrandRequestNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find latest brand request: %w", err)
	}
	return req, nil
}
