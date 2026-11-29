package query

import (
	"context"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/domain/generation"
)

// GetRoadmapGenerationHandler returns the athlete's latest roadmap generation.
type GetRoadmapGenerationHandler struct {
	queue port.GenerationQueue
}

// NewGetRoadmapGenerationHandler wires the handler.
func NewGetRoadmapGenerationHandler(queue port.GenerationQueue) *GetRoadmapGenerationHandler {
	return &GetRoadmapGenerationHandler{queue: queue}
}

// Handle returns nil when the athlete never asked for one.
func (h *GetRoadmapGenerationHandler) Handle(ctx context.Context, userID string) (*generation.Generation, error) {
	return h.queue.Latest(ctx, userID)
}
