package vo

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/viethung213/gym-companion/internal/social/domain/derror"
)

// Limits of a sponsored post, as partners see them in the form.
const (
	SponsoredTitleMax       = 80
	SponsoredCTALabelMax    = 24
	SponsoredDescriptionMax = 500
	SponsoredPromoCodeMax   = 32
)

var promoCodePattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// SponsoredContent is what a brand partner's ad shows: a cover, a title and a
// call to action, optionally a description, a promo code and an end date.
type SponsoredContent struct {
	title         string
	coverImageURL string
	ctaLabel      string
	ctaURL        string
	description   string
	promoCode     string
	endsAt        *time.Time
}

// NewSponsoredContent validates what a partner wrote; endsAt, when set, must be after now.
func NewSponsoredContent(
	title, coverImageURL, ctaLabel, ctaURL, description, promoCode string,
	endsAt *time.Time,
	now time.Time,
) (SponsoredContent, error) {
	c := RestoreSponsoredContent(title, coverImageURL, ctaLabel, ctaURL, description, promoCode, endsAt)
	switch {
	case c.title == "" || utf8.RuneCountInString(c.title) > SponsoredTitleMax:
		return SponsoredContent{}, invalid("title must be 1-%d characters", SponsoredTitleMax)
	case !isHTTPSURL(c.coverImageURL):
		return SponsoredContent{}, invalid("cover image must be an https URL")
	case c.ctaLabel == "" || utf8.RuneCountInString(c.ctaLabel) > SponsoredCTALabelMax:
		return SponsoredContent{}, invalid("button label must be 1-%d characters", SponsoredCTALabelMax)
	case !isHTTPSURL(c.ctaURL):
		return SponsoredContent{}, invalid("button link must be an https URL")
	case utf8.RuneCountInString(c.description) > SponsoredDescriptionMax:
		return SponsoredContent{}, invalid("description must be at most %d characters", SponsoredDescriptionMax)
	case c.promoCode != "" && (len(c.promoCode) > SponsoredPromoCodeMax || !promoCodePattern.MatchString(c.promoCode)):
		return SponsoredContent{}, invalid("promo code must be up to %d letters, digits, - or _", SponsoredPromoCodeMax)
	case c.endsAt != nil && !c.endsAt.After(now):
		return SponsoredContent{}, invalid("end date must be in the future")
	}
	return c, nil
}

// RestoreSponsoredContent rebuilds stored content without validating it (an
// ended ad's end date is in the past by then).
func RestoreSponsoredContent(
	title, coverImageURL, ctaLabel, ctaURL, description, promoCode string,
	endsAt *time.Time,
) SponsoredContent {
	c := SponsoredContent{
		title:         strings.TrimSpace(title),
		coverImageURL: strings.TrimSpace(coverImageURL),
		ctaLabel:      strings.TrimSpace(ctaLabel),
		ctaURL:        strings.TrimSpace(ctaURL),
		description:   strings.TrimSpace(description),
		promoCode:     strings.TrimSpace(promoCode),
	}
	if endsAt != nil {
		at := endsAt.UTC()
		c.endsAt = &at
	}
	return c
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", derror.ErrInvalidSponsoredContent, fmt.Sprintf(format, args...))
}

func isHTTPSURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != ""
}

func (c SponsoredContent) Title() string         { return c.title }
func (c SponsoredContent) CoverImageURL() string { return c.coverImageURL }
func (c SponsoredContent) CTALabel() string      { return c.ctaLabel }
func (c SponsoredContent) CTAURL() string        { return c.ctaURL }
func (c SponsoredContent) Description() string   { return c.description }
func (c SponsoredContent) PromoCode() string     { return c.promoCode }

// EndsAt is when the ad stops showing; nil runs until it is ended.
func (c SponsoredContent) EndsAt() *time.Time {
	if c.endsAt == nil {
		return nil
	}
	at := *c.endsAt
	return &at
}

// Running reports whether the ad still shows in feeds at now.
func (c SponsoredContent) Running(now time.Time) bool {
	return c.endsAt == nil || now.Before(*c.endsAt)
}

// EndedAt returns the content with its end moved to at.
func (c SponsoredContent) EndedAt(at time.Time) SponsoredContent {
	at = at.UTC()
	c.endsAt = &at
	return c
}
