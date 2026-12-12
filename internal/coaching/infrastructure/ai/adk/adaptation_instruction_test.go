package adk

import (
	"strings"
	"testing"

	"github.com/viethung213/gym-companion/internal/coaching/domain/service"
)

// Only ExpressFormat still invokes the model; IncreaseLoad and TriggerDeload
// are applied deterministically in Go and fall through to the raw reason.
func TestAdaptationInstruction(t *testing.T) {
	tests := []struct {
		decision service.AdaptationDecision
		want     string
		exact    bool
	}{
		{service.AdaptationDecision{Kind: service.AdaptationIncreaseLoad, Reason: "r"}, "r", true},
		{service.AdaptationDecision{Kind: service.AdaptationTriggerDeload, Reason: "r",
			Params: service.AdaptationParams{VolumePctChange: -0.30, WeightPctChange: -0.10}}, "r", true},
		{service.AdaptationDecision{Kind: service.AdaptationProposeExpressFormat, Reason: "r"}, "about 30 minutes", false},
	}
	for _, tt := range tests {
		got := adaptationInstruction(&tt.decision)
		if tt.exact && got != tt.want {
			t.Errorf("kind %v: got %q, want exact %q", tt.decision.Kind, got, tt.want)
		}
		if !tt.exact && !strings.Contains(got, tt.want) {
			t.Errorf("kind %v: %q does not contain %q", tt.decision.Kind, got, tt.want)
		}
	}
}
