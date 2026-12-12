package adk

import (
	"github.com/viethung213/gym-companion/internal/coaching/domain/service"
)

// adaptationInstruction turns an AI-handled adaptive decision into what the
// coach must change in the remaining sessions. IncreaseLoad and TriggerDeload
// are applied deterministically in Go and never reach the model.
func adaptationInstruction(d *service.AdaptationDecision) string {
	switch d.Kind {
	case service.AdaptationProposeExpressFormat:
		return d.Reason + ". Shorten: about 30 minutes per session with fewer exercises and sets; " +
			"keep the most important compound movement of each session."
	default:
		return d.Reason
	}
}
