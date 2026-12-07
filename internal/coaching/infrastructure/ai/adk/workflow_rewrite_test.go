package adk

import (
	"context"
	"encoding/json"
	"iter"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/workflow"
	"google.golang.org/genai"
)

func stubTextAgentNode(t *testing.T, name, text string, onCall func()) *workflow.AgentNode {
	t.Helper()
	a, err := agent.New(agent.Config{
		Name: name,
		Run: func(ic agent.InvocationContext) iter.Seq2[*session.Event, error] {
			return func(yield func(*session.Event, error) bool) {
				if onCall != nil {
					onCall()
				}
				ev := session.NewEvent(ic, "stub")
				ev.Author = name
				ev.Content = &genai.Content{
					Role:  "model",
					Parts: []*genai.Part{{Text: text}},
				}
				yield(ev, nil)
			}
		},
	})
	if err != nil {
		t.Fatalf("new stub agent %s: %v", name, err)
	}
	node, err := workflow.NewAgentNode(a, workflow.NodeConfig{})
	if err != nil {
		t.Fatalf("new stub agent node %s: %v", name, err)
	}
	return node
}

func TestBuildRewriteAgent_RespectsEnableReviewConfig(t *testing.T) {
	planBytes, err := json.Marshal(validPlan())
	if err != nil {
		t.Fatalf("marshal valid plan: %v", err)
	}
	planJSON := string(planBytes)

	tests := []struct {
		name            string
		envVal          string
		wantReviewCalls int
	}{
		{name: "disabled by default skips reviewer", envVal: "", wantReviewCalls: 0},
		{name: "explicit false skips reviewer", envVal: "false", wantReviewCalls: 0},
		{name: "explicit true invokes reviewer", envVal: "true", wantReviewCalls: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("COACHING_ENABLE_REVIEW", tt.envVal)

			reviewCalls := 0
			verdictJSON := `{"approved":true,"score":90,"confidence":0.9}`

			c := &CoachingContextAgent{
				validator:     newPlanValidator(newFakeCatalog("bench-press")),
				results:       make(map[string]*PlanResult),
				reasons:       make(map[string]string),
				planStarts:    make(map[string]time.Time),
				hints:         make(map[string]*port.AdHocHint),
				generatorNode: stubTextAgentNode(t, "StubGenerator", planJSON, nil),
				reviewerNode:  stubTextAgentNode(t, "StubReviewer", verdictJSON, func() { reviewCalls++ }),
				fetchNode: workflow.NewFunctionNode("stub_fetch", func(_ agent.Context, userID string) (CoachInput, error) {
					return CoachInput{
						Profile: UserProfile{
							UserID:             userID,
							WeightKg:           75,
							AvailableEquipment: []string{"BARBELL"},
						},
					}, nil
				}, workflow.NodeConfig{}),
				pendingNode: workflow.NewFunctionNode("stub_pending", func(_ agent.Context, in CoachInput) (CoachInput, error) {
					return in, nil
				}, workflow.NodeConfig{}),
				parseNode: workflow.NewFunctionNode("stub_parse", func(_ agent.Context, raw string) (*GeneratedPlan, error) {
					var p GeneratedPlan
					if unmarshalErr := json.Unmarshal([]byte(raw), &p); unmarshalErr != nil {
						return nil, unmarshalErr
					}
					return &p, nil
				}, workflow.NodeConfig{}),
			}

			wfAgent, buildErr := c.buildAdaptiveCycleAgent(context.Background())
			if buildErr != nil {
				t.Fatalf("buildAdaptiveCycleAgent: %v", buildErr)
			}

			res, runErr := c.runWorkflow(context.Background(), wfAgent, "user-1", runOptions{reason: "fatigue"})
			if runErr != nil {
				t.Fatalf("runWorkflow: %v", runErr)
			}
			if res == nil || res.Plan == nil {
				t.Fatalf("got nil plan result")
			}
			if reviewCalls != tt.wantReviewCalls {
				t.Errorf("reviewer calls = %d, want %d", reviewCalls, tt.wantReviewCalls)
			}
		})
	}
}
