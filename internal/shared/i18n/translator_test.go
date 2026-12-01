//go:build unit

package i18n

import (
	"context"
	"errors"
	"testing"
)

type stubTranslator struct {
	calls     int
	textOut   string
	listOut   []string
	returnErr error
}

func (s *stubTranslator) Translate(_ context.Context, _ string, _, _ Locale) (string, error) {
	s.calls++
	if s.returnErr != nil {
		return "", s.returnErr
	}
	return s.textOut, nil
}

func (s *stubTranslator) TranslateList(_ context.Context, _ []string, _, _ Locale) ([]string, error) {
	s.calls++
	if s.returnErr != nil {
		return nil, s.returnErr
	}
	return s.listOut, nil
}

func TestResolveOrTranslate_LazyAndCached(t *testing.T) {
	t.Parallel()

	tr := &stubTranslator{textOut: "Giảm RPE xuống 7.5"}
	initial := SingleLocaleText(LocaleEN, "Lowered RPE to 7.5")

	// First call for VI triggers translation once.
	got, updated, translated := ResolveOrTranslate(context.Background(), initial, LocaleVI, tr)
	if !translated || got != "Giảm RPE xuống 7.5" || tr.calls != 1 {
		t.Fatalf("first call: got=(%q, %v, calls=%d), want=(Giảm RPE xuống 7.5, true, calls=1)", got, translated, tr.calls)
	}

	// Subsequent calls for VI or EN hit cache with zero translator calls.
	got2, _, translated2 := ResolveOrTranslate(context.Background(), updated, LocaleVI, tr)
	if translated2 || got2 != "Giảm RPE xuống 7.5" || tr.calls != 1 {
		t.Fatalf("second VI call: got=(%q, %v, calls=%d), want cached with calls=1", got2, translated2, tr.calls)
	}

	gotEN, _, translatedEN := ResolveOrTranslate(context.Background(), updated, LocaleEN, tr)
	if translatedEN || gotEN != "Lowered RPE to 7.5" || tr.calls != 1 {
		t.Fatalf("EN call: got=(%q, %v, calls=%d), want cached EN with calls=1", gotEN, translatedEN, tr.calls)
	}
}

func TestResolveOrTranslate_DegradesOnError(t *testing.T) {
	t.Parallel()

	tr := &stubTranslator{returnErr: errors.New("upstream unavailable")}
	initial := SingleLocaleText(LocaleEN, "Lowered RPE to 7.5")

	got, _, translated := ResolveOrTranslate(context.Background(), initial, LocaleVI, tr)
	if translated || got != "Lowered RPE to 7.5" {
		t.Errorf("error fallback: got=(%q, %v), want=(Lowered RPE to 7.5, false)", got, translated)
	}
}

func TestResolveOrTranslateList_LazyAndCached(t *testing.T) {
	t.Parallel()

	tr := &stubTranslator{listOut: []string{"Bước 1", "Bước 2"}}
	initial := SingleLocaleList(LocaleEN, []string{"Step 1", "Step 2"})

	got, updated, translated := ResolveOrTranslateList(context.Background(), initial, LocaleVI, tr)
	if !translated || len(got) != 2 || got[0] != "Bước 1" || tr.calls != 1 {
		t.Fatalf("first list call: got=(%v, %v, calls=%d)", got, translated, tr.calls)
	}

	got2, _, translated2 := ResolveOrTranslateList(context.Background(), updated, LocaleVI, tr)
	if translated2 || len(got2) != 2 || tr.calls != 1 {
		t.Fatalf("second list call should be cached: calls=%d", tr.calls)
	}
}
