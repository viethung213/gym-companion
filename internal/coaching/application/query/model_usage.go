package query

import (
	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/shared/aiusage"
)

type ModelUsageHandler = aiusage.Report

func NewModelUsageHandler(reader port.ModelUsageReader, clock port.Clock) *ModelUsageHandler {
	return aiusage.NewReport(reader, clock.Now)
}
