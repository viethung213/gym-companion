//go:build unit

package i18n

import (
	"context"
	"testing"
)

func TestParse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		give string
		want Locale
	}{
		{name: "empty defaults to en", give: "", want: LocaleEN},
		{name: "simple vi", give: "vi", want: LocaleVI},
		{name: "vi-VN", give: "vi-VN", want: LocaleVI},
		{name: "en-US", give: "en-US", want: LocaleEN},
		{name: "accept-language prefers vi", give: "vi-VN,vi;q=0.9,en-US;q=0.8,en;q=0.7", want: LocaleVI},
		{name: "accept-language q weight prefers vi", give: "en-US;q=0.5,vi-VN;q=0.9", want: LocaleVI},
		{name: "accept-language q weight prefers en", give: "vi;q=0.4,en;q=0.8", want: LocaleEN},
		{name: "unsupported language falls back to en", give: "fr-FR,ja;q=0.9", want: LocaleEN},
		{name: "zero quality ignored", give: "vi;q=0,en;q=0.5", want: LocaleEN},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := Parse(tt.give); got != tt.want {
				t.Errorf("Parse(%q) = %q, want %q", tt.give, got, tt.want)
			}
		})
	}
}

func TestContextLocale(t *testing.T) {
	t.Parallel()

	if got := FromContext(context.Background()); got != DefaultLocale {
		t.Errorf("FromContext(empty) = %q, want %q", got, DefaultLocale)
	}

	ctx := WithLocale(context.Background(), LocaleVI)
	if got := FromContext(ctx); got != LocaleVI {
		t.Errorf("FromContext(vi) = %q, want %q", got, LocaleVI)
	}
	if HasLocale(context.Background()) {
		t.Error("HasLocale(empty) = true, want false")
	}
	if !HasLocale(ctx) {
		t.Error("HasLocale(vi) = false, want true")
	}
	// Request header locale wins over stored profile locale.
	if got := ResolveForUser(ctx, "en"); got != LocaleVI {
		t.Errorf("ResolveForUser(ctx=vi, profile=en) = %q, want %q", got, LocaleVI)
	}
	// Background worker (no ctx locale) falls back to stored profile locale.
	if got := ResolveForUser(context.Background(), "vi"); got != LocaleVI {
		t.Errorf("ResolveForUser(ctx=empty, profile=vi) = %q, want %q", got, LocaleVI)
	}
}

func TestLocalizedText_ResolveAndParse(t *testing.T) {
	t.Parallel()

	lt := ParseLocalizedText([]byte(`{"en":"Push Up","vi":"Hít đất"}`))
	if got := lt.Resolve(LocaleEN); got != "Push Up" {
		t.Errorf("Resolve(en) = %q, want %q", got, "Push Up")
	}
	if got := lt.Resolve(LocaleVI); got != "Hít đất" {
		t.Errorf("Resolve(vi) = %q, want %q", got, "Hít đất")
	}

	// Fallback when VI is missing.
	onlyEN := ParseLocalizedText([]byte(`{"en":"Bench Press"}`))
	if got := onlyEN.Resolve(LocaleVI); got != "Bench Press" {
		t.Errorf("Resolve(vi fallback) = %q, want %q", got, "Bench Press")
	}

	// Legacy plain string fallback.
	plain := ParseLocalizedText([]byte(`"Squat"`))
	if got := plain.Resolve(LocaleEN); got != "Squat" {
		t.Errorf("ParseLocalizedText(plain) = %q, want %q", got, "Squat")
	}
}

func TestLocalizedList_ResolveAndDefensiveCopy(t *testing.T) {
	t.Parallel()

	ll := ParseLocalizedList([]byte(`{"en":["Step 1"],"vi":["Bước 1"]}`))
	vi := ll.Resolve(LocaleVI)
	if len(vi) != 1 || vi[0] != "Bước 1" {
		t.Fatalf("Resolve(vi) = %v, want [Bước 1]", vi)
	}

	// Mutating returned slice must not mutate internal state.
	vi[0] = "Mutated"
	if got := ll.Resolve(LocaleVI)[0]; got != "Bước 1" {
		t.Errorf("internal slice mutated: got %q, want %q", got, "Bước 1")
	}

	// Legacy JSON array fallback.
	legacy := ParseLocalizedList([]byte(`["A","B"]`))
	if got := legacy.Resolve(LocaleVI); len(got) != 2 || got[0] != "A" {
		t.Errorf("legacy array fallback = %v, want [A B]", got)
	}
}
