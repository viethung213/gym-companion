package i18n

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	defaultGeminiModel = "gemini-2.0-flash-lite"
	defaultGroqBaseURL = "https://api.groq.com/openai/v1"
	defaultGroqModel   = "llama-3.1-8b-instant"
	defaultTimeout     = 10 * time.Second
)

// AutoTranslatorConfig selects the lazy-translation LLM provider based on .env.ai.
type AutoTranslatorConfig struct {
	Provider    string // "groq" or "gemini"
	GroqAPIKey  string
	GroqBaseURL string
	GroqModel   string
	GeminiKey   string
	GeminiModel string
}

// NewTranslatorFromEnv constructs a TextTranslator directly from standard
// AI service environment variables (AI_PROVIDER, GROQ_*, GEMINI_MODEL, and the
// module-specific geminiKeyEnv such as GOOGLE_API_KEY_COACHING).
func NewTranslatorFromEnv(geminiKeyEnv string) TextTranslator {
	return NewAutoTranslator(&AutoTranslatorConfig{
		Provider:    os.Getenv("AI_PROVIDER"),
		GroqAPIKey:  os.Getenv("GROQ_API_KEY"),
		GroqBaseURL: os.Getenv("GROQ_BASE_URL"),
		GroqModel:   os.Getenv("GROQ_MODEL"),
		GeminiKey:   os.Getenv(geminiKeyEnv),
		GeminiModel: os.Getenv("GEMINI_MODEL"),
	})
}

// NewAutoTranslator constructs a GroqTranslator or GeminiTranslator based on
// cfg.Provider, falling back to the other configured key or NoopTranslator.
func NewAutoTranslator(cfg *AutoTranslatorConfig) TextTranslator {
	if cfg == nil {
		return NoopTranslator{}
	}
	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if provider == "groq" && strings.TrimSpace(cfg.GroqAPIKey) != "" {
		return NewGroqTranslator(cfg.GroqAPIKey, cfg.GroqBaseURL, cfg.GroqModel)
	}
	if strings.TrimSpace(cfg.GeminiKey) != "" {
		return NewGeminiTranslator(cfg.GeminiKey, cfg.GeminiModel)
	}
	if strings.TrimSpace(cfg.GroqAPIKey) != "" {
		return NewGroqTranslator(cfg.GroqAPIKey, cfg.GroqBaseURL, cfg.GroqModel)
	}
	return NoopTranslator{}
}

// GroqTranslator calls an OpenAI-compatible Groq endpoint for lightweight lazy
// translation of AI-generated fitness and nutrition text.
type GroqTranslator struct {
	apiKey     string
	baseURL    string
	model      string
	httpClient *http.Client
}

var _ TextTranslator = (*GroqTranslator)(nil)

// NewGroqTranslator constructs a GroqTranslator, returning NoopTranslator if apiKey is empty.
func NewGroqTranslator(apiKey, baseURL, model string) TextTranslator {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return NoopTranslator{}
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = defaultGroqBaseURL
	}
	model = strings.TrimSpace(model)
	if model == "" {
		model = defaultGroqModel
	}
	return &GroqTranslator{
		apiKey:  apiKey,
		baseURL: baseURL,
		model:   model,
		httpClient: &http.Client{
			Timeout: defaultTimeout,
		},
	}
}

// Translate translates a single fitness/nutrition text snippet from one locale to another.
func (g *GroqTranslator) Translate(ctx context.Context, text string, from, to Locale) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" || Normalize(string(from)) == Normalize(string(to)) {
		return text, nil
	}

	prompt := fmt.Sprintf(
		"Translate the following fitness/nutrition text from %s to %s. "+
			"Keep common gym terms natural (e.g. set, rep, RPE, Squat, Deadlift). "+
			"Return ONLY the translated text with no quotes or explanation:\n\n%s",
		localeDisplayName(from),
		localeDisplayName(to),
		text,
	)

	out, err := g.generate(ctx, prompt)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// TranslateList translates a list of steps/sentences while preserving item order.
func (g *GroqTranslator) TranslateList(ctx context.Context, items []string, from, to Locale) ([]string, error) {
	if len(items) == 0 || Normalize(string(from)) == Normalize(string(to)) {
		return copyStrings(items), nil
	}

	encoded, err := json.Marshal(items)
	if err != nil {
		return nil, fmt.Errorf("marshal items for translation: %w", err)
	}

	prompt := fmt.Sprintf(
		"Translate each string in this JSON array from %s to %s. "+
			"Keep common gym/cooking terms natural. "+
			"Return ONLY a valid JSON array of strings with the exact same length:\n\n%s",
		localeDisplayName(from),
		localeDisplayName(to),
		string(encoded),
	)

	out, err := g.generate(ctx, prompt)
	if err != nil {
		return nil, err
	}

	cleaned := strings.TrimSpace(out)
	cleaned = strings.TrimPrefix(cleaned, "```json")
	cleaned = strings.TrimPrefix(cleaned, "```")
	cleaned = strings.TrimSuffix(cleaned, "```")
	cleaned = strings.TrimSpace(cleaned)

	var result []string
	if err := json.Unmarshal([]byte(cleaned), &result); err != nil {
		return nil, fmt.Errorf("decode translated list: %w", err)
	}
	if len(result) != len(items) {
		return nil, fmt.Errorf("translated list length mismatch: got %d want %d", len(result), len(items))
	}
	return result, nil
}

func (g *GroqTranslator) generate(ctx context.Context, prompt string) (string, error) {
	payload := map[string]any{
		"model":       g.model,
		"temperature": 0.1,
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal groq request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("build groq request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+g.apiKey)

	resp, err := g.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("call groq translate: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("read groq response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("groq translate status %d", resp.StatusCode)
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", fmt.Errorf("decode groq response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return "", errors.New("empty groq translation response")
	}
	return parsed.Choices[0].Message.Content, nil
}

// GeminiTranslator calls a lightweight Gemini model for on-demand lazy
// translation of AI-generated fitness and nutrition text.
type GeminiTranslator struct {
	apiKey     string
	model      string
	httpClient *http.Client
}

var _ TextTranslator = (*GeminiTranslator)(nil)

// NewGeminiTranslator constructs a GeminiTranslator. Returns NoopTranslator if
// apiKey is empty so callers always receive a usable TextTranslator.
func NewGeminiTranslator(apiKey, model string) TextTranslator {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return NoopTranslator{}
	}
	model = strings.TrimSpace(model)
	if model == "" {
		model = defaultGeminiModel
	}
	return &GeminiTranslator{
		apiKey: apiKey,
		model:  model,
		httpClient: &http.Client{
			Timeout: defaultTimeout,
		},
	}
}

// Translate translates a single fitness/nutrition text snippet from one locale to another.
func (g *GeminiTranslator) Translate(ctx context.Context, text string, from, to Locale) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" || Normalize(string(from)) == Normalize(string(to)) {
		return text, nil
	}

	prompt := fmt.Sprintf(
		"Translate the following fitness/nutrition text from %s to %s. "+
			"Keep common gym terms natural (e.g. set, rep, RPE, Squat, Deadlift). "+
			"Return ONLY the translated text with no quotes or explanation:\n\n%s",
		localeDisplayName(from),
		localeDisplayName(to),
		text,
	)

	out, err := g.generate(ctx, prompt)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// TranslateList translates a list of steps/sentences while preserving item order.
func (g *GeminiTranslator) TranslateList(ctx context.Context, items []string, from, to Locale) ([]string, error) {
	if len(items) == 0 || Normalize(string(from)) == Normalize(string(to)) {
		return copyStrings(items), nil
	}

	encoded, err := json.Marshal(items)
	if err != nil {
		return nil, fmt.Errorf("marshal items for translation: %w", err)
	}

	prompt := fmt.Sprintf(
		"Translate each string in this JSON array from %s to %s. "+
			"Keep common gym/cooking terms natural. "+
			"Return ONLY a valid JSON array of strings with the exact same length:\n\n%s",
		localeDisplayName(from),
		localeDisplayName(to),
		string(encoded),
	)

	out, err := g.generate(ctx, prompt)
	if err != nil {
		return nil, err
	}

	cleaned := strings.TrimSpace(out)
	cleaned = strings.TrimPrefix(cleaned, "```json")
	cleaned = strings.TrimPrefix(cleaned, "```")
	cleaned = strings.TrimSuffix(cleaned, "```")
	cleaned = strings.TrimSpace(cleaned)

	var result []string
	if err := json.Unmarshal([]byte(cleaned), &result); err != nil {
		return nil, fmt.Errorf("decode translated list: %w", err)
	}
	if len(result) != len(items) {
		return nil, fmt.Errorf("translated list length mismatch: got %d want %d", len(result), len(items))
	}
	return result, nil
}

func (g *GeminiTranslator) generate(ctx context.Context, prompt string) (string, error) {
	url := fmt.Sprintf(
		"https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent?key=%s",
		g.model,
		g.apiKey,
	)

	payload := map[string]any{
		"contents": []map[string]any{
			{
				"parts": []map[string]string{
					{"text": prompt},
				},
			},
		},
		"generationConfig": map[string]any{
			"temperature": 0.1,
		},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal gemini request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("build gemini request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := g.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("call gemini translate: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("read gemini response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("gemini translate status %d", resp.StatusCode)
	}

	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", fmt.Errorf("decode gemini response: %w", err)
	}
	if len(parsed.Candidates) == 0 || len(parsed.Candidates[0].Content.Parts) == 0 {
		return "", errors.New("empty gemini translation response")
	}
	return parsed.Candidates[0].Content.Parts[0].Text, nil
}

func localeDisplayName(locale Locale) string {
	switch Normalize(string(locale)) {
	case LocaleVI:
		return "Vietnamese"
	default:
		return "English"
	}
}
