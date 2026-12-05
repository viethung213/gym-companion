package query

import (
	"context"
	"errors"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
)

var ErrModelUsageRange = errors.New("range_days must be 7 or 30")

type ModelUsageHandler struct {
	reader port.ModelUsageReader
	clock  port.Clock
}

func NewModelUsageHandler(reader port.ModelUsageReader, clock port.Clock) *ModelUsageHandler {
	return &ModelUsageHandler{reader: reader, clock: clock}
}

func (h *ModelUsageHandler) Handle(ctx context.Context, days int) ([]port.ModelUsageRow, error) {
	if days != 7 && days != 30 {
		return nil, ErrModelUsageRange
	}
	return h.reader.ListModelUsage(ctx, h.clock.Now(), days)
}
