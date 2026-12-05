package adkusage

import (
	"context"
	"iter"
	"log/slog"
	"time"

	"github.com/viethung213/gym-companion/internal/shared/aiusage"
	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

type TokenFormat int

const (
	GeminiTokens TokenFormat = iota + 1
	OpenAICompatibleTokens
)

type trackedModel struct {
	model          model.LLM
	recorder       aiusage.Recorder
	format         TokenFormat
	defaultFeature string
}

var _ model.LLM = (*trackedModel)(nil)

func Track(
	llm model.LLM, recorder aiusage.Recorder, format TokenFormat, defaultFeature string,
) model.LLM {
	if recorder == nil {
		return llm
	}
	return &trackedModel{model: llm, recorder: recorder, format: format, defaultFeature: defaultFeature}
}

func (m *trackedModel) Name() string { return m.model.Name() }

func (m *trackedModel) GenerateContent(
	ctx context.Context, req *model.LLMRequest, stream bool,
) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		call := aiusage.Call{
			StartedAt: time.Now(),
			Model:     m.Name(),
			Feature:   aiusage.Feature(ctx, m.defaultFeature),
		}
		defer func() { m.record(ctx, call) }()

		for resp, err := range m.model.GenerateContent(ctx, req, stream) {
			if resp != nil {
				if resp.ModelVersion != "" {
					call.Model = resp.ModelVersion
				}
				if !resp.Partial && resp.UsageMetadata != nil {
					call.Tokens = measuredTokens(resp.UsageMetadata, m.format)
				}
			}
			if !yield(resp, err) {
				return
			}
		}
	}
}

func (m *trackedModel) record(ctx context.Context, call aiusage.Call) {
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 500*time.Millisecond)
	defer cancel()
	if err := m.recorder.RecordModelUsage(writeCtx, call); err != nil {
		slog.WarnContext(ctx, "model usage write failed", "model", call.Model, "feature", call.Feature, "error", err)
	}
}

func measuredTokens(metadata *genai.GenerateContentResponseUsageMetadata, format TokenFormat) *aiusage.Tokens {
	tokens := &aiusage.Tokens{
		Input:  int64(metadata.PromptTokenCount) + int64(metadata.ToolUsePromptTokenCount),
		Output: int64(metadata.CandidatesTokenCount),
	}
	if format == OpenAICompatibleTokens {
		// The adapter includes reasoning in completion tokens and uses zeros when usage is absent.
		if tokens.Input == 0 && tokens.Output == 0 && metadata.TotalTokenCount == 0 {
			return nil
		}
		return tokens
	}
	tokens.Output += int64(metadata.ThoughtsTokenCount)
	return tokens
}
