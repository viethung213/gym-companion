package query

import (
	"context"
	"fmt"

	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/repository"
)

// SearchMotionSpecificationsQuery selects one page of configured motion specs matching Keyword. Page is one-based.
type SearchMotionSpecificationsQuery struct {
	Keyword  string
	Page     int
	PageSize int
}

// SearchMotionSpecificationsQueryResult is one page of matches; NextPage is 0 on the last page.
type SearchMotionSpecificationsQueryResult struct {
	Items      []*aggregate.MotionSpecification
	TotalCount int
	NextPage   int
}

type SearchMotionSpecificationsQueryHandler struct {
	motionRepo repository.MotionSpecificationRepository
}

func NewSearchMotionSpecificationsQueryHandler(
	motionRepo repository.MotionSpecificationRepository,
) *SearchMotionSpecificationsQueryHandler {
	return &SearchMotionSpecificationsQueryHandler{
		motionRepo: motionRepo,
	}
}

func (h *SearchMotionSpecificationsQueryHandler) Handle(
	ctx context.Context,
	q SearchMotionSpecificationsQuery,
) (*SearchMotionSpecificationsQueryResult, error) {
	limit, offset := motionSpecWindow(q.Page, q.PageSize)
	items, total, err := h.motionRepo.Search(ctx, q.Keyword, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("search motion specs query: %w", err)
	}

	return &SearchMotionSpecificationsQueryResult{
		Items:      items,
		TotalCount: total,
		NextPage:   nextMotionSpecPage(q.Page, limit, total),
	}, nil
}
