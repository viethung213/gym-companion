package adk

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"strings"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/infrastructure/config"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/model/gemini"
	"google.golang.org/adk/v2/model/openaimodel"
	"google.golang.org/genai"
)

// Compile-time interface check.
var _ model.LLM = (*FallbackLLM)(nil)

// FallbackLLM wraps a list of model.LLM instances and automatically falls back
// to a secondary model when the current model returns a Rate Limit (429) or
// Quota Exceeded error.
type FallbackLLM struct {
	models                 []model.LLM
	usage                  port.ModelUsageRecorder
	outputIncludesThinking bool
}

type modelUsageFeatureKey struct{}

// NewFallbackLLMFromEnv creates a FallbackLLM reading model list and API Key from Coaching module config.
func NewFallbackLLMFromEnv(ctx context.Context, usage port.ModelUsageRecorder) (model.LLM, error) {
	cfg := config.LoadConfig()
	if cfg.AIProvider == "groq" {
		rawNames := append([]string{cfg.GroqModel}, strings.Split(cfg.GroqFallbackModels, ",")...)
		modelNames := make([]string, 0, len(rawNames))
		seen := make(map[string]bool)

		for _, name := range rawNames {
			trimmed := strings.TrimSpace(name)
			if trimmed != "" && !seen[trimmed] {
				seen[trimmed] = true
				modelNames = append(modelNames, trimmed)
			}
		}

		llm, err := NewGroqFallbackLLM(ctx, modelNames, cfg.GroqAPIKey, cfg.GroqBaseURL)
		if err != nil {
			return nil, err
		}
		llm.usage = usage
		return llm, nil
	}

	rawNames := append([]string{cfg.GeminiModel}, strings.Split(cfg.GeminiFallbackModels, ",")...)
	modelNames := make([]string, 0, len(rawNames))
	seen := make(map[string]bool)

	for _, name := range rawNames {
		trimmed := strings.TrimSpace(name)
		if trimmed != "" && !seen[trimmed] {
			seen[trimmed] = true
			modelNames = append(modelNames, trimmed)
		}
	}

	llm, err := NewFallbackLLM(ctx, modelNames, cfg.GoogleAPIKey)
	if err != nil {
		return nil, err
	}
	llm.usage = usage
	return llm, nil
}

// NewGroqFallbackLLM initializes a FallbackLLM from a slice of Groq model names, API key, and baseURL.
func NewGroqFallbackLLM(ctx context.Context, modelNames []string, apiKey, baseURL string) (*FallbackLLM, error) {
	if len(modelNames) == 0 {
		return nil, errors.New("fallback llm: modelNames list cannot be empty")
	}

	clientCfg := &openaimodel.ClientConfig{
		APIKey:  apiKey,
		BaseURL: baseURL,
	}

	models := make([]model.LLM, 0, len(modelNames))
	for _, name := range modelNames {
		m, err := openaimodel.NewModel(ctx, name, clientCfg)
		if err != nil {
			slog.WarnContext(ctx, "Failed to initialize Groq model", slog.String("model", name), slog.Any("error", err))
			continue
		}
		models = append(models, m)
	}

	if len(models) == 0 {
		return nil, fmt.Errorf("fallback llm: could not initialize any Groq model from %v", modelNames)
	}

	return &FallbackLLM{models: models, outputIncludesThinking: true}, nil
}

// NewFallbackLLM initializes a FallbackLLM from a slice of model names and an API key.
func NewFallbackLLM(ctx context.Context, modelNames []string, apiKey string) (*FallbackLLM, error) {
	if len(modelNames) == 0 {
		return nil, errors.New("fallback llm: modelNames list cannot be empty")
	}

	var clientCfg *genai.ClientConfig
	if apiKey != "" {
		clientCfg = &genai.ClientConfig{APIKey: apiKey}
	}

	models := make([]model.LLM, 0, len(modelNames))
	for _, name := range modelNames {
		m, err := gemini.NewModel(ctx, name, clientCfg)
		if err != nil {
			slog.WarnContext(ctx, "Failed to initialize model", slog.String("model", name), slog.Any("error", err))
			continue
		}
		models = append(models, m)
	}

	if len(models) == 0 {
		return nil, fmt.Errorf("fallback llm: could not initialize any Gemini model from %v", modelNames)
	}

	return &FallbackLLM{models: models}, nil
}

// Name returns the name of the primary model.
func (f *FallbackLLM) Name() string {
	if len(f.models) == 0 {
		return "fallback-llm-empty"
	}
	return f.models[0].Name()
}

// GenerateContent executes LLM generation with automatic fallback if 429 / Quota Exceeded occurs.
func (f *FallbackLLM) GenerateContent(ctx context.Context, req *model.LLMRequest, stream bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		for idx, m := range f.models {
			modelReq := req
			if req != nil {
				reqCopy := *req
				reqCopy.Model = m.Name()
				modelReq = &reqCopy
			}

			var lastErr error
			var receivedAny bool
			var stopped bool
			var metadata *genai.GenerateContentResponseUsageMetadata
			modelName := m.Name()
			callStart := time.Now()
			slog.InfoContext(ctx, "[llm_trace] calling model",
				slog.String("model", m.Name()),
				slog.Int("attempt_idx", idx))

			for resp, err := range m.GenerateContent(ctx, modelReq, stream) {
				if resp != nil {
					if resp.ModelVersion != "" {
						modelName = resp.ModelVersion
					}
					if !resp.Partial && resp.UsageMetadata != nil {
						metadata = resp.UsageMetadata
					}
				}
				if err != nil {
					lastErr = err
					break
				}
				receivedAny = true
				if !yield(resp, nil) {
					stopped = true
					break
				}
			}
			if f.usage != nil {
				f.recordModelUsage(ctx, callStart, modelName, metadata)
			}
			if stopped {
				return
			}

			slog.InfoContext(ctx, "[llm_trace] model call finished",
				slog.String("model", m.Name()),
				slog.Int64("duration_ms", time.Since(callStart).Milliseconds()),
				slog.Bool("ok", lastErr == nil))

			if lastErr == nil {
				return
			}

			if receivedAny {
				yield(nil, lastErr)
				return
			}

			if isQuotaOrRateLimitErr(lastErr) && idx < len(f.models)-1 {
				nextModel := f.models[idx+1]
				slog.WarnContext(ctx, "Model hit quota/rate limit error, auto-falling back",
					slog.String("current_model", m.Name()),
					slog.String("next_model", nextModel.Name()),
					slog.Any("error", lastErr))
				continue
			}

			yield(nil, fmt.Errorf("model %s error: %w", m.Name(), lastErr))
			return
		}
	}
}

func (f *FallbackLLM) recordModelUsage(
	ctx context.Context, startedAt time.Time, modelName string, metadata *genai.GenerateContentResponseUsageMetadata,
) {
	feature, _ := ctx.Value(modelUsageFeatureKey{}).(string)
	if feature == "" {
		feature = "COACHING"
	}
	record := port.ModelUsage{StartedAt: startedAt, Model: modelName, Feature: feature}
	if usage := usageOf(metadata); usage != nil {
		record.Tokens = &port.ModelTokens{
			Input:  int64(usage.PromptTokens) + int64(metadata.ToolUsePromptTokenCount),
			Output: int64(usage.OutputTokens),
		}
		if f.outputIncludesThinking {
			// The OpenAI-compatible adapter already includes reasoning in output.
			record.Tokens.Output = int64(metadata.CandidatesTokenCount)
			if record.Tokens.Input == 0 && record.Tokens.Output == 0 && usage.TotalTokens == 0 {
				record.Tokens = nil
			}
		}
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 500*time.Millisecond)
	defer cancel()
	if err := f.usage.RecordModelUsage(writeCtx, record); err != nil {
		slog.WarnContext(ctx, "coaching model usage write failed", "model", modelName, "feature", feature, "error", err)
	}
}

// IsRetryableModelError reports a model error worth another run later: rate
// limits, quota and overload.
func IsRetryableModelError(err error) bool { return isQuotaOrRateLimitErr(err) }

// isQuotaOrRateLimitErr checks if err is a 429 / 413 / Quota Exceeded / Rate Limit error.
func isQuotaOrRateLimitErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "429") ||
		strings.Contains(msg, "413") ||
		strings.Contains(msg, "503") ||
		strings.Contains(msg, "unavailable") ||
		strings.Contains(msg, "overloaded") ||
		strings.Contains(msg, "high demand") ||
		strings.Contains(msg, "resource_exhausted") ||
		strings.Contains(msg, "quota") ||
		strings.Contains(msg, "rate limit") ||
		strings.Contains(msg, "rate_limit") ||
		strings.Contains(msg, "tokens per minute") ||
		strings.Contains(msg, "tpm") ||
		strings.Contains(msg, "too many requests")
}
