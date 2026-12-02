// Package i18n provides locale parsing, context propagation, JSONB localized
// text helpers, and lazy translation primitives for EN/VI multi-language support.
package i18n

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Locale represents a supported BCP-47 primary language tag.
type Locale string

const (
	// LocaleEN is the canonical English locale.
	LocaleEN Locale = "en"
	// LocaleVI is the Vietnamese locale.
	LocaleVI Locale = "vi"
	// DefaultLocale is the fallback locale when none is specified or supported.
	DefaultLocale Locale = LocaleEN
)

type localeContextKey struct{}

// String returns the string representation of the locale.
func (l Locale) String() string {
	return string(l)
}

// IsSupported reports whether raw represents a supported locale.
func IsSupported(raw string) bool {
	tag := primaryTag(raw)
	return tag == string(LocaleEN) || tag == string(LocaleVI)
}

// Normalize maps an arbitrary language string to a supported Locale, falling
// back to DefaultLocale if unsupported or empty.
func Normalize(raw string) Locale {
	switch primaryTag(raw) {
	case string(LocaleVI):
		return LocaleVI
	case string(LocaleEN):
		return LocaleEN
	default:
		return DefaultLocale
	}
}

// Parse parses an HTTP Accept-Language header or single locale tag (for example
// "vi-VN,vi;q=0.9,en-US;q=0.8,en;q=0.7") and returns the highest-priority
// supported Locale, defaulting to DefaultLocale.
func Parse(header string) Locale {
	header = strings.TrimSpace(header)
	if header == "" {
		return DefaultLocale
	}

	bestLocale := DefaultLocale
	bestQ := -1.0
	found := false

	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}

		langPart := part
		q := 1.0
		if idx := strings.Index(part, ";"); idx >= 0 {
			langPart = strings.TrimSpace(part[:idx])
			params := part[idx+1:]
			for _, param := range strings.Split(params, ";") {
				param = strings.TrimSpace(param)
				if strings.HasPrefix(strings.ToLower(param), "q=") {
					if parsed, err := strconv.ParseFloat(strings.TrimSpace(param[2:]), 64); err == nil {
						q = parsed
					}
				}
			}
		}

		if q <= 0 {
			continue
		}

		tag := primaryTag(langPart)
		var candidate Locale
		switch tag {
		case string(LocaleVI):
			candidate = LocaleVI
		case string(LocaleEN):
			candidate = LocaleEN
		default:
			continue
		}

		if !found || q > bestQ {
			bestLocale = candidate
			bestQ = q
			found = true
		}
	}

	return bestLocale
}

// WithLocale attaches locale to ctx.
func WithLocale(ctx context.Context, locale Locale) context.Context {
	return context.WithValue(ctx, localeContextKey{}, Normalize(string(locale)))
}

// FromContext extracts the Locale stored in ctx, defaulting to DefaultLocale.
func FromContext(ctx context.Context) Locale {
	if ctx == nil {
		return DefaultLocale
	}
	if locale, ok := ctx.Value(localeContextKey{}).(Locale); ok && IsSupported(string(locale)) {
		return locale
	}
	return DefaultLocale
}

// HasLocale reports whether an explicit locale was attached to ctx (for example
// from an incoming HTTP/ConnectRPC request header). Background workers and cron
// jobs have HasLocale(ctx) == false and should fall back to the user's stored
// profile preferred_locale.
func HasLocale(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	locale, ok := ctx.Value(localeContextKey{}).(Locale)
	return ok && IsSupported(string(locale))
}

// ResolveForUser returns the request locale if present in ctx; otherwise it
// falls back to profileLocale (used by background workers/cron jobs), and
// finally to DefaultLocale.
func ResolveForUser(ctx context.Context, profileLocale string) Locale {
	if HasLocale(ctx) {
		return FromContext(ctx)
	}
	return Normalize(profileLocale)
}

// DisplayName returns the English language name ("Vietnamese" or "English")
// suitable for LLM system prompts.
func (l Locale) DisplayName() string {
	switch Normalize(string(l)) {
	case LocaleVI:
		return "Vietnamese"
	default:
		return "English"
	}
}

func primaryTag(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if idx := strings.IndexAny(s, "-_"); idx >= 0 {
		s = s[:idx]
	}
	return s
}

// LocalizedText stores a short/medium text field in EN and VI for JSONB columns.
type LocalizedText struct {
	EN string `json:"en,omitempty"`
	VI string `json:"vi,omitempty"`
}

// NewLocalizedText constructs a LocalizedText from English and Vietnamese strings.
func NewLocalizedText(en, vi string) LocalizedText {
	return LocalizedText{
		EN: strings.TrimSpace(en),
		VI: strings.TrimSpace(vi),
	}
}

// SingleLocaleText constructs a LocalizedText populated for a single locale.
func SingleLocaleText(locale Locale, value string) LocalizedText {
	var lt LocalizedText
	return lt.With(locale, value)
}

// ParseLocalizedText decodes a JSONB byte slice (or legacy plain JSON string /
// raw text) into LocalizedText.
func ParseLocalizedText(raw []byte) LocalizedText {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return LocalizedText{}
	}

	var lt LocalizedText
	if strings.HasPrefix(trimmed, "{") {
		if err := json.Unmarshal([]byte(trimmed), &lt); err == nil {
			return lt
		}
	}

	var plain string
	if err := json.Unmarshal([]byte(trimmed), &plain); err == nil {
		return LocalizedText{EN: plain}
	}

	return LocalizedText{EN: trimmed}
}

// Resolve returns the text for locale, falling back to EN then VI.
func (t LocalizedText) Resolve(locale Locale) string {
	switch Normalize(string(locale)) {
	case LocaleVI:
		if t.VI != "" {
			return t.VI
		}
		return t.EN
	default:
		if t.EN != "" {
			return t.EN
		}
		return t.VI
	}
}

// Has reports whether a non-empty value exists for locale.
func (t LocalizedText) Has(locale Locale) bool {
	switch Normalize(string(locale)) {
	case LocaleVI:
		return t.VI != ""
	default:
		return t.EN != ""
	}
}

// IsEmpty reports whether both locales are empty.
func (t LocalizedText) IsEmpty() bool {
	return t.EN == "" && t.VI == ""
}

// With returns a copy of t with locale set to value.
func (t LocalizedText) With(locale Locale, value string) LocalizedText {
	value = strings.TrimSpace(value)
	switch Normalize(string(locale)) {
	case LocaleVI:
		t.VI = value
	default:
		t.EN = value
	}
	return t
}

// FirstAvailable returns the first non-empty locale and its text.
func (t LocalizedText) FirstAvailable() (Locale, string, bool) {
	if t.EN != "" {
		return LocaleEN, t.EN, true
	}
	if t.VI != "" {
		return LocaleVI, t.VI, true
	}
	return DefaultLocale, "", false
}

// MarshalJSONB encodes t to a JSONB byte slice.
func (t LocalizedText) MarshalJSONB() ([]byte, error) {
	b, err := json.Marshal(t)
	if err != nil {
		return nil, fmt.Errorf("marshal localized text: %w", err)
	}
	return b, nil
}

// LocalizedList stores a list of strings (such as exercise instructions or
// cooking steps) in EN and VI for JSONB columns.
type LocalizedList struct {
	EN []string `json:"en,omitempty"`
	VI []string `json:"vi,omitempty"`
}

// NewLocalizedList constructs a LocalizedList with defensive copies.
func NewLocalizedList(en, vi []string) LocalizedList {
	return LocalizedList{
		EN: copyStrings(en),
		VI: copyStrings(vi),
	}
}

// SingleLocaleList constructs a LocalizedList populated for a single locale.
func SingleLocaleList(locale Locale, items []string) LocalizedList {
	var ll LocalizedList
	return ll.With(locale, items)
}

// ParseLocalizedList decodes a JSONB object {"en":[...],"vi":[...]} or legacy
// JSON array ["..."] into LocalizedList.
func ParseLocalizedList(raw []byte) LocalizedList {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return LocalizedList{}
	}

	if strings.HasPrefix(trimmed, "{") {
		var ll LocalizedList
		if err := json.Unmarshal([]byte(trimmed), &ll); err == nil {
			return ll
		}
	}

	if strings.HasPrefix(trimmed, "[") {
		var items []string
		if err := json.Unmarshal([]byte(trimmed), &items); err == nil {
			return LocalizedList{EN: items}
		}
	}

	return LocalizedList{}
}

// Resolve returns a defensive copy of the slice for locale, falling back to EN then VI.
func (l LocalizedList) Resolve(locale Locale) []string {
	switch Normalize(string(locale)) {
	case LocaleVI:
		if len(l.VI) > 0 {
			return copyStrings(l.VI)
		}
		return copyStrings(l.EN)
	default:
		if len(l.EN) > 0 {
			return copyStrings(l.EN)
		}
		return copyStrings(l.VI)
	}
}

// Has reports whether a non-empty list exists for locale.
func (l LocalizedList) Has(locale Locale) bool {
	switch Normalize(string(locale)) {
	case LocaleVI:
		return len(l.VI) > 0
	default:
		return len(l.EN) > 0
	}
}

// With returns a copy of l with locale set to a copy of items.
func (l LocalizedList) With(locale Locale, items []string) LocalizedList {
	cp := copyStrings(items)
	switch Normalize(string(locale)) {
	case LocaleVI:
		l.VI = cp
	default:
		l.EN = cp
	}
	return l
}

// FirstAvailable returns the first non-empty locale and a copy of its items.
func (l LocalizedList) FirstAvailable() (Locale, []string, bool) {
	if len(l.EN) > 0 {
		return LocaleEN, copyStrings(l.EN), true
	}
	if len(l.VI) > 0 {
		return LocaleVI, copyStrings(l.VI), true
	}
	return DefaultLocale, nil, false
}

// MarshalJSONB encodes l to a JSONB byte slice.
func (l LocalizedList) MarshalJSONB() ([]byte, error) {
	b, err := json.Marshal(l)
	if err != nil {
		return nil, fmt.Errorf("marshal localized list: %w", err)
	}
	return b, nil
}

func copyStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}
