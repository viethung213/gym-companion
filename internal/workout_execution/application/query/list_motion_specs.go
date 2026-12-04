package query

import (
	"context"
	"fmt"

	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/repository"
)

// ListMotionSpecificationsQuery selects one page of configured motion specs. Page is one-based.
type ListMotionSpecificationsQuery struct {
	Page     int
	PageSize int
}

// ListMotionSpecificationsQueryResult is one page of configured motion specs; NextPage is 0 on the last page.
type ListMotionSpecificationsQueryResult struct {
	Items      []*aggregate.MotionSpecification
	TotalCount int
	NextPage   int
}

// ListMotionSpecificationsQueryHandler handles querying paginated MotionSpecifications.
type ListMotionSpecificationsQueryHandler struct {
	motionRepo repository.MotionSpecificationRepository
}

// NewListMotionSpecificationsQueryHandler constructs the handler.
func NewListMotionSpecificationsQueryHandler(
	motionRepo repository.MotionSpecificationRepository,
) *ListMotionSpecificationsQueryHandler {
	return &ListMotionSpecificationsQueryHandler{
		motionRepo: motionRepo,
	}
}

// Handle executes the ListMotionSpecifications query.
func (h *ListMotionSpecificationsQueryHandler) Handle(
	ctx context.Context,
	q ListMotionSpecificationsQuery,
) (*ListMotionSpecificationsQueryResult, error) {
	limit, offset := motionSpecWindow(q.Page, q.PageSize)
	items, total, err := h.motionRepo.List(ctx, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list motion specs query: %w", err)
	}

	return &ListMotionSpecificationsQueryResult{
		Items:      items,
		TotalCount: total,
		NextPage:   nextMotionSpecPage(q.Page, limit, total),
	}, nil
}
