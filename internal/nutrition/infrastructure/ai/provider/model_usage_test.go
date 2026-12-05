//go:build unit

package provider

import (
	"context"
	"errors"
	"iter"
	"testing"

	"github.com/viethung213/gym-companion/internal/shared/aiusage"
	"github.com/viethung213/gym-companion/internal/shared/aiusage/adkusage"
	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

type usageRecorder struct {
	calls []aiusage.Call
}

func (r *usageRecorder) RecordModelUsage(_ context.Context, call aiusage.Call) error {
	r.calls = append(r.calls, call)
	return nil
}

type usageModel struct {
	name     string
	generate func() (*model.LLMResponse, error)
}

func (m usageModel) Name() string { return m.name }

func (m usageModel) GenerateContent(
	_ context.Context, _ *model.LLMRequest, _ bool,
) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		response, err := m.generate()
		yield(response, err)
	}
}

func TestFallbackRecordsEachNutritionModelAttempt(t *testing.T) {
	t.Parallel()
	quota := errors.New("429 quota exceeded")
	finalAttempts := 0
	recorder := &usageRecorder{}
	fallback := NewFallbackLLM([]model.LLM{
		usageModel{name: "primary", generate: func() (*model.LLMResponse, error) {
			return nil, quota
		}},
		usageModel{name: "fallback", generate: func() (*model.LLMResponse, error) {
			finalAttempts++
			if finalAttempts == 1 {
				return nil, quota
			}
			return &model.LLMResponse{
				ModelVersion: "provider-model-version",
				UsageMetadata: &genai.GenerateContentResponseUsageMetadata{
					PromptTokenCount: 110, CandidatesTokenCount: 21,
					ThoughtsTokenCount: 8, TotalTokenCount: 131,
				},
			}, nil
		}},
	}).WithModelUsage(recorder, adkusage.OpenAICompatibleTokens)

	ctx := aiusage.WithFeature(t.Context(), "NUTRITION_DAILY_MENU")
	for _, err := range fallback.GenerateContent(ctx, &model.LLMRequest{}, false) {
		if err != nil {
			t.Fatal(err)
		}
	}

	calls := recorder.calls
	if len(calls) != 3 {
		t.Fatalf("recorded %d calls, want 3", len(calls))
	}
	if calls[0].Model != "primary" || calls[1].Model != "fallback" ||
		calls[0].Tokens != nil || calls[1].Tokens != nil {
		t.Fatalf("quota attempts should count without token measurements: %+v", calls[:2])
	}
	got := calls[2]
	if got.Model != "provider-model-version" || got.Tokens == nil ||
		*got.Tokens != (aiusage.Tokens{Input: 110, Output: 21}) {
		t.Fatalf("unexpected Groq call: %+v", got)
	}
	for _, call := range calls {
		if call.Feature != "NUTRITION_DAILY_MENU" || call.StartedAt.IsZero() {
			t.Fatalf("missing feature or started_at: %+v", call)
		}
	}
}
