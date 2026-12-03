package workoutexecution_test

import (
	"testing"

	workoutexecution "github.com/viethung213/gym-companion/internal/workout_execution"
)

func TestInitialize_RequiresPlanValidationConfig(t *testing.T) {
	t.Parallel()
	for _, deps := range []workoutexecution.ModuleDeps{
		{}, {GatewayURL: "http://gateway.invalid"}, {InternalSecret: "synthetic-secret"},
	} {
		handler, shutdown, err := workoutexecution.Initialize(t.Context(), deps)
		if err == nil || handler != nil || shutdown != nil {
			t.Fatal("expected missing validation config to fail before starting resources")
		}
	}
}
