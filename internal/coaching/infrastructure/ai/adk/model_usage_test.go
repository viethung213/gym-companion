package adk

import (
	"context"
	"errors"
	"iter"
	"testing"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/shared/aiusage"
	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

type modelUsageTestLLM struct {
	name    string
	results []*model.LLMResponse
	err     error
}

func (m modelUsageTestLLM) Name() string { return m.name }

func (m modelUsageTestLLM) GenerateContent(
	context.Context, *model.LLMRequest, bool,
) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		for _, result := range m.results {
			if !yield(result, nil) {
				return
			}
		}
		if m.err != nil {
			yield(nil, m.err)
		}
	}
}

type modelUsageTestRecorder struct {
	records []port.ModelUsage
	err     error
}

func (r *modelUsageTestRecorder) RecordModelUsage(_ context.Context, record port.ModelUsage) error {
	r.records = append(r.records, record)
	return r.err
}

func TestFallbackRecordsEveryModelAttempt(t *testing.T) {
	recorder := &modelUsageTestRecorder{}
	llm := &FallbackLLM{
		models: []model.LLM{
			modelUsageTestLLM{name: "quota-model", err: errors.New("429 quota")},
			modelUsageTestLLM{name: "fallback-alias", results: []*model.LLMResponse{
				{Partial: true, UsageMetadata: &genai.GenerateContentResponseUsageMetadata{PromptTokenCount: 7}},
				{ModelVersion: "fallback-version", UsageMetadata: &genai.GenerateContentResponseUsageMetadata{
					PromptTokenCount: 40, ToolUsePromptTokenCount: 4, CandidatesTokenCount: 12, ThoughtsTokenCount: 3,
				}},
			}},
		},
		usage: recorder,
	}
	ctx := aiusage.WithFeature(t.Context(), FlowInitiate4Week)
	for _, err := range llm.GenerateContent(ctx, &model.LLMRequest{}, true) {
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(recorder.records) != 2 {
		t.Fatalf("records = %+v, want both attempts", recorder.records)
	}
	first, second := recorder.records[0], recorder.records[1]
	if first.Model != "quota-model" || first.Tokens != nil || first.StartedAt.IsZero() {
		t.Errorf("quota attempt = %+v, want unknown token usage", first)
	}
	want := port.ModelTokens{Input: 44, Output: 15}
	if second.Model != "fallback-version" || second.Feature != FlowInitiate4Week ||
		second.Tokens == nil || *second.Tokens != want {
		t.Errorf("fallback attempt = %+v, tokens = %+v, want %+v", second, second.Tokens, want)
	}
}

func TestFallbackRecordsAbandonedReadWithoutChangingModelResult(t *testing.T) {
	recorder := &modelUsageTestRecorder{err: errors.New("usage database down")}
	llm := &FallbackLLM{
		models: []model.LLM{modelUsageTestLLM{name: "groq-model", results: []*model.LLMResponse{{
			UsageMetadata: &genai.GenerateContentResponseUsageMetadata{
				PromptTokenCount: 20, CandidatesTokenCount: 11, ThoughtsTokenCount: 8,
			},
		}}}},
		usage:                  recorder,
		outputIncludesThinking: true,
	}
	seen := false
	for resp, err := range llm.GenerateContent(t.Context(), &model.LLMRequest{}, false) {
		if err != nil || resp == nil {
			t.Fatalf("model result = %+v, error = %v", resp, err)
		}
		seen = true
		break
	}
	if !seen || len(recorder.records) != 1 {
		t.Fatalf("response seen = %v, records = %+v", seen, recorder.records)
	}
	if counts := recorder.records[0].Tokens; counts == nil || counts.Output != 11 || counts.Input != 20 {
		t.Errorf("tokens = %+v, want input 20 and output 11", counts)
	}
}
