package i18n

import (
	"context"
	"testing"
)

type spyTranslator struct {
	calls int
	last  []string
	dict  map[string]string
}

func (s *spyTranslator) Translate(_ context.Context, text string, _, _ Locale) (string, error) {
	s.calls++
	if v, ok := s.dict[text]; ok {
		return v, nil
	}
	return text, nil
}

func (s *spyTranslator) TranslateList(_ context.Context, items []string, _, _ Locale) ([]string, error) {
	s.calls++
	s.last = append([]string(nil), items...)
	out := make([]string, len(items))
	for i, item := range items {
		if v, ok := s.dict[item]; ok {
			out[i] = v
		} else {
			out[i] = item
		}
	}
	return out, nil
}

func TestBatchLocalizer_DeduplicatesAndApplies(t *testing.T) {
	tr := &spyTranslator{
		dict: map[string]string{
			"Squat":      "Gánh đùi",
			"Step 1":     "Bước 1",
			"Upper body": "Thân trên",
		},
	}

	var f1, f2 *LocalizedText
	var steps *LocalizedList
	val := SingleLocaleText(LocaleEN, "Upper body")

	updatedCount := 0
	b := NewBatchLocalizer(LocaleEN, LocaleVI, tr)
	b.AddText(&f1, "Squat", func() { updatedCount++ })
	b.AddText(&f2, "Squat", func() { updatedCount++ }) // duplicate
	b.AddList(&steps, []string{"Step 1"}, func() { updatedCount++ })
	b.AddValue(&val, func() { updatedCount++ })

	if !b.Execute(context.Background()) {
		t.Fatal("expected Execute to report updates")
	}
	if tr.calls != 1 {
		t.Fatalf("expected 1 batched call, got %d", tr.calls)
	}
	if len(tr.last) != 3 {
		t.Fatalf("expected 3 deduplicated strings, got %d (%v)", len(tr.last), tr.last)
	}
	if updatedCount != 4 {
		t.Errorf("expected 4 callbacks, got %d", updatedCount)
	}
	if got := f1.Resolve(LocaleVI); got != "Gánh đùi" {
		t.Errorf("f1 VI = %q", got)
	}
	if got := f2.Resolve(LocaleVI); got != "Gánh đùi" {
		t.Errorf("f2 VI = %q", got)
	}
	if got := steps.Resolve(LocaleVI); len(got) != 1 || got[0] != "Bước 1" {
		t.Errorf("steps VI = %v", got)
	}
	if got := val.Resolve(LocaleVI); got != "Thân trên" {
		t.Errorf("val VI = %q", got)
	}

	// Second run for VI must be a no-op (0 translator calls).
	b2 := NewBatchLocalizer(LocaleEN, LocaleVI, tr)
	b2.AddText(&f1, "Squat")
	b2.AddList(&steps, []string{"Step 1"})
	b2.AddValue(&val)
	if b2.Execute(context.Background()) || tr.calls != 1 {
		t.Fatalf("expected no-op on cached VI, calls=%d", tr.calls)
	}
}
