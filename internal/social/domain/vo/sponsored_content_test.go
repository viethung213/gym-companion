package vo_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/social/domain/derror"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
)

func adNow() time.Time { return time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC) }

type adFields struct {
	title, cover, ctaLabel, ctaURL, description, promo string
	endsAt                                             *time.Time
}

func validAd() adFields {
	return adFields{
		title: "Winter sale", cover: "https://cdn.example.com/a.jpg", ctaLabel: "Shop now",
		ctaURL: "https://shop.example.com/winter", description: "Warm gear", promo: "FITAI30",
	}
}

func (f adFields) build() (*vo.SponsoredContent, error) {
	return vo.NewSponsoredContent(f.title, f.cover, f.ctaLabel, f.ctaURL, f.description, f.promo, f.endsAt, adNow())
}

func TestNewSponsoredContent_Validates(t *testing.T) {
	past := adNow().Add(-time.Second)
	future := adNow().Add(48 * time.Hour)
	cases := map[string]func(*adFields){
		"empty title":          func(f *adFields) { f.title = "  " },
		"title too long":       func(f *adFields) { f.title = strings.Repeat("a", 81) },
		"cover over http":      func(f *adFields) { f.cover = "http://cdn.example.com/a.jpg" },
		"cover javascript":     func(f *adFields) { f.cover = "javascript:alert(1)" },
		"cover missing":        func(f *adFields) { f.cover = "" },
		"cta label too long":   func(f *adFields) { f.ctaLabel = strings.Repeat("b", 25) },
		"cta label empty":      func(f *adFields) { f.ctaLabel = "" },
		"cta url ftp":          func(f *adFields) { f.ctaURL = "ftp://shop.example.com" },
		"cta url no host":      func(f *adFields) { f.ctaURL = "https://" },
		"description too long": func(f *adFields) { f.description = strings.Repeat("c", 501) },
		"promo with space":     func(f *adFields) { f.promo = "FIT AI" },
		"promo too long":       func(f *adFields) { f.promo = strings.Repeat("D", 33) },
		"ends in the past":     func(f *adFields) { f.endsAt = &past },
	}
	for name, mutate := range cases {
		f := validAd()
		mutate(&f)
		if _, err := f.build(); !errors.Is(err, derror.ErrInvalidSponsoredContent) {
			t.Errorf("%s: err = %v, want ErrInvalidSponsoredContent", name, err)
		}
	}

	f := validAd()
	f.endsAt = &future
	c, err := f.build()
	if err != nil {
		t.Fatalf("valid content refused: %v", err)
	}
	if c.Title() != "Winter sale" || c.PromoCode() != "FITAI30" || c.EndsAt() == nil {
		t.Errorf("content not kept: %+v", c)
	}

	bare := validAd()
	bare.description, bare.promo = "", ""
	if _, err := bare.build(); err != nil {
		t.Errorf("optional fields left empty must be accepted: %v", err)
	}
}

func TestSponsoredContent_Running(t *testing.T) {
	open, _ := validAd().build()
	if !open.Running(adNow().Add(365 * 24 * time.Hour)) {
		t.Error("no end date: runs until ended")
	}
	end := adNow().Add(time.Hour)
	f := validAd()
	f.endsAt = &end
	timed, _ := f.build()
	if !timed.Running(adNow()) || timed.Running(end) {
		t.Error("runs before its end, not at or after it")
	}
	if ended := timed.EndedAt(adNow()); ended.Running(adNow()) {
		t.Error("an ended ad no longer runs")
	}
}
