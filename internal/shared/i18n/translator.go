package i18n

import (
	"context"
	"log/slog"
)

// TextTranslator translates free-form AI-generated text on demand when a
// requested locale is missing from a JSONB cache.
type TextTranslator interface {
	Translate(ctx context.Context, text string, from, to Locale) (string, error)
	TranslateList(ctx context.Context, items []string, from, to Locale) ([]string, error)
}

// NoopTranslator returns the input unchanged without calling any external service.
type NoopTranslator struct{}

var _ TextTranslator = NoopTranslator{}

// Translate returns text unchanged.
func (NoopTranslator) Translate(_ context.Context, text string, _, _ Locale) (string, error) {
	return text, nil
}

// TranslateList returns a defensive copy of items unchanged.
func (NoopTranslator) TranslateList(_ context.Context, items []string, _, _ Locale) ([]string, error) {
	return copyStrings(items), nil
}

// ResolveOrTranslate resolves target from text. When target is missing and
// translator is non-nil, it translates from the available locale on demand and
// returns updated alongside translated=true so callers can cache the result.
// If translation fails, it degrades gracefully to the available locale.
func ResolveOrTranslate(
	ctx context.Context,
	text LocalizedText,
	target Locale,
	translator TextTranslator,
) (string, LocalizedText, bool) {
	target = Normalize(string(target))
	if text.Has(target) {
		return text.Resolve(target), text, false
	}

	sourceLocale, sourceText, ok := text.FirstAvailable()
	if !ok {
		return "", text, false
	}
	if translator == nil || sourceLocale == target {
		return sourceText, text, false
	}

	translatedText, err := translator.Translate(ctx, sourceText, sourceLocale, target)
	if err != nil || translatedText == "" {
		if err != nil {
			slog.WarnContext(ctx, "lazy text translation failed, falling back to source locale",
				"from", sourceLocale,
				"to", target,
				"error", err,
			)
		}
		return sourceText, text, false
	}

	updated := text.With(target, translatedText)
	return updated.Resolve(target), updated, true
}

// ResolveOrTranslateList resolves target from list. When target is missing and
// translator is non-nil, it translates from the available locale on demand and
// returns updated alongside translated=true so callers can cache the result.
func ResolveOrTranslateList(
	ctx context.Context,
	list LocalizedList,
	target Locale,
	translator TextTranslator,
) ([]string, LocalizedList, bool) {
	target = Normalize(string(target))
	if list.Has(target) {
		return list.Resolve(target), list, false
	}

	sourceLocale, sourceItems, ok := list.FirstAvailable()
	if !ok {
		return nil, list, false
	}
	if translator == nil || sourceLocale == target {
		return sourceItems, list, false
	}

	translatedItems, err := translator.TranslateList(ctx, sourceItems, sourceLocale, target)
	if err != nil || len(translatedItems) == 0 {
		if err != nil {
			slog.WarnContext(ctx, "lazy list translation failed, falling back to source locale",
				"from", sourceLocale,
				"to", target,
				"error", err,
			)
		}
		return sourceItems, list, false
	}

	updated := list.With(target, translatedItems)
	return updated.Resolve(target), updated, true
}
