package i18n

import (
	"context"
	"log/slog"
	"strings"
	"time"
)

type batchKey struct {
	from Locale
	text string
}

type textTarget struct {
	ptrPtr   **LocalizedText
	valPtr   *LocalizedText
	from     Locale
	srcText  string
	onUpdate func()
}

type listTarget struct {
	ptrPtr   **LocalizedList
	from     Locale
	srcItems []string
	onUpdate func()
}

// BatchLocalizer collects untranslated LocalizedText and LocalizedList fields
// across any module's JSONB structures, deduplicates them by (sourceLocale, text),
// translates them in a single TranslateList call per source locale, and writes
// the results back in place.
type BatchLocalizer struct {
	sourceLocale Locale
	targetLocale Locale
	translator   TextTranslator

	uniqueByFrom map[Locale][]string
	seen         map[batchKey]bool
	textTargets  []textTarget
	listTargets  []listTarget
}

// NewBatchLocalizer constructs a BatchLocalizer for translating missing entries
// into targetLocale. legacyFallback values on nil pointers are seeded under sourceLocale.
func NewBatchLocalizer(sourceLocale, targetLocale Locale, translator TextTranslator) *BatchLocalizer {
	return &BatchLocalizer{
		sourceLocale: Normalize(string(sourceLocale)),
		targetLocale: Normalize(string(targetLocale)),
		translator:   translator,
		uniqueByFrom: make(map[Locale][]string),
		seen:         make(map[batchKey]bool),
	}
}

// AddText registers a **LocalizedText field (e.g. a nullable JSONB DTO field).
// If *field is nil and legacyFallback is non-empty, *field is initialized with
// SingleLocaleText(sourceLocale, legacyFallback).
func (b *BatchLocalizer) AddText(field **LocalizedText, legacyFallback string, onUpdate ...func()) {
	if field == nil {
		return
	}
	if *field == nil && strings.TrimSpace(legacyFallback) != "" {
		loc := SingleLocaleText(b.sourceLocale, legacyFallback)
		*field = &loc
	}
	if *field == nil || (*field).Has(b.targetLocale) {
		return
	}
	fromLoc, srcText, ok := (*field).FirstAvailable()
	if !ok || fromLoc == b.targetLocale {
		return
	}
	srcText = strings.TrimSpace(srcText)
	if srcText == "" {
		return
	}

	b.collect(fromLoc, srcText)
	var cb func()
	if len(onUpdate) > 0 {
		cb = onUpdate[0]
	}
	b.textTargets = append(b.textTargets, textTarget{
		ptrPtr:   field,
		from:     fromLoc,
		srcText:  srcText,
		onUpdate: cb,
	})
}

// AddValue registers a non-pointer *LocalizedText value (e.g. a standalone JSONB column).
func (b *BatchLocalizer) AddValue(field *LocalizedText, onUpdate ...func()) {
	if field == nil || field.Has(b.targetLocale) {
		return
	}
	fromLoc, srcText, ok := field.FirstAvailable()
	if !ok || fromLoc == b.targetLocale {
		return
	}
	srcText = strings.TrimSpace(srcText)
	if srcText == "" {
		return
	}

	b.collect(fromLoc, srcText)
	var cb func()
	if len(onUpdate) > 0 {
		cb = onUpdate[0]
	}
	b.textTargets = append(b.textTargets, textTarget{
		valPtr:   field,
		from:     fromLoc,
		srcText:  srcText,
		onUpdate: cb,
	})
}

// AddList registers a **LocalizedList field (e.g. cooking steps or exercise instructions).
// If *field is nil and legacyFallback is non-empty, *field is initialized with
// SingleLocaleList(sourceLocale, legacyFallback).
func (b *BatchLocalizer) AddList(field **LocalizedList, legacyFallback []string, onUpdate ...func()) {
	if field == nil {
		return
	}
	if *field == nil && len(legacyFallback) > 0 {
		loc := SingleLocaleList(b.sourceLocale, legacyFallback)
		*field = &loc
	}
	if *field == nil || (*field).Has(b.targetLocale) {
		return
	}
	fromLoc, srcItems, ok := (*field).FirstAvailable()
	if !ok || fromLoc == b.targetLocale || len(srcItems) == 0 {
		return
	}

	for _, item := range srcItems {
		b.collect(fromLoc, item)
	}
	var cb func()
	if len(onUpdate) > 0 {
		cb = onUpdate[0]
	}
	b.listTargets = append(b.listTargets, listTarget{
		ptrPtr:   field,
		from:     fromLoc,
		srcItems: srcItems,
		onUpdate: cb,
	})
}

func (b *BatchLocalizer) collect(from Locale, text string) {
	text = strings.TrimSpace(text)
	if text == "" || from == b.targetLocale {
		return
	}
	k := batchKey{from: from, text: text}
	if !b.seen[k] {
		b.seen[k] = true
		b.uniqueByFrom[from] = append(b.uniqueByFrom[from], text)
	}
}

// Execute translates all collected missing strings in batched calls (one per
// source locale), applies them to every registered field, invokes any onUpdate
// callbacks, and reports whether at least one field was updated.
func (b *BatchLocalizer) Execute(ctx context.Context) bool {
	if b.translator == nil || len(b.seen) == 0 {
		return false
	}

	translatedMap := make(map[batchKey]string, len(b.seen))
	for fromLoc, texts := range b.uniqueByFrom {
		start := time.Now()
		translated, err := b.translator.TranslateList(ctx, texts, fromLoc, b.targetLocale)
		if err != nil {
			slog.WarnContext(ctx, "batch lazy translation failed, falling back to source locale",
				"from", fromLoc,
				"to", b.targetLocale,
				"items", len(texts),
				"duration_ms", time.Since(start).Milliseconds(),
				"error", err,
			)
			continue
		}
		if len(translated) != len(texts) {
			slog.WarnContext(ctx, "batch lazy translation count mismatch, falling back to source locale",
				"from", fromLoc,
				"to", b.targetLocale,
				"expected", len(texts),
				"got", len(translated),
				"duration_ms", time.Since(start).Milliseconds(),
			)
			continue
		}
		slog.InfoContext(ctx, "batch lazy translation completed",
			"from", fromLoc,
			"to", b.targetLocale,
			"items", len(texts),
			"duration_ms", time.Since(start).Milliseconds(),
		)
		for i, tr := range translated {
			tr = strings.TrimSpace(tr)
			if tr != "" {
				translatedMap[batchKey{from: fromLoc, text: texts[i]}] = tr
			}
		}
	}
	if len(translatedMap) == 0 {
		return false
	}

	anyUpdated := false
	for _, tgt := range b.textTargets {
		tr, ok := translatedMap[batchKey{from: tgt.from, text: tgt.srcText}]
		if !ok {
			continue
		}
		if tgt.ptrPtr != nil && *tgt.ptrPtr != nil {
			updated := (*tgt.ptrPtr).With(b.targetLocale, tr)
			*tgt.ptrPtr = &updated
		} else if tgt.valPtr != nil {
			*tgt.valPtr = tgt.valPtr.With(b.targetLocale, tr)
		}
		if tgt.onUpdate != nil {
			tgt.onUpdate()
		}
		anyUpdated = true
	}

	for _, tgt := range b.listTargets {
		if tgt.ptrPtr == nil || *tgt.ptrPtr == nil {
			continue
		}
		out := make([]string, len(tgt.srcItems))
		matched := false
		for i, item := range tgt.srcItems {
			if tr, ok := translatedMap[batchKey{from: tgt.from, text: strings.TrimSpace(item)}]; ok {
				out[i] = tr
				matched = true
			} else {
				out[i] = item
			}
		}
		if !matched {
			continue
		}
		updated := (*tgt.ptrPtr).With(b.targetLocale, out)
		*tgt.ptrPtr = &updated
		if tgt.onUpdate != nil {
			tgt.onUpdate()
		}
		anyUpdated = true
	}

	return anyUpdated
}
