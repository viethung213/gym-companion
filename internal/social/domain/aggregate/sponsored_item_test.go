package aggregate

import (
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/social/domain/derror"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
)

func sponsoredContent(t *testing.T, title string, now time.Time) *vo.SponsoredContent {
	t.Helper()
	c, err := vo.NewSponsoredContent(title, "https://cdn.example.com/a.jpg", "Shop now",
		"https://shop.example.com", "", "", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSponsoredItem_IsPublicAndTitled(t *testing.T) {
	now := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	item, err := NewSponsoredItem("ad-1", "brand-1", sponsoredContent(t, "Winter sale", now), now)
	if err != nil {
		t.Fatal(err)
	}
	if item.ItemType() != vo.ItemTypeSponsored || item.Visibility() != vo.VisibilityPublic {
		t.Errorf("type %s visibility %s, want SPONSORED PUBLIC", item.ItemType(), item.Visibility())
	}
	if item.Caption() != "Winter sale" || item.Sponsored().Title() != "Winter sale" {
		t.Errorf("caption %q, want the title", item.Caption())
	}
}

func TestSponsoredItem_UpdateAndEnd(t *testing.T) {
	now := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	item, _ := NewSponsoredItem("ad-1", "brand-1", sponsoredContent(t, "Old", now), now)

	later := now.Add(time.Hour)
	if err := item.UpdateSponsored(sponsoredContent(t, "New", later), later); err != nil {
		t.Fatal(err)
	}
	if item.Sponsored().Title() != "New" || item.Caption() != "New" || !item.UpdatedAt().Equal(later) {
		t.Error("update must replace the content and the caption")
	}

	if err := item.EndSponsored(later); err != nil {
		t.Fatal(err)
	}
	if item.Sponsored().Running(later) {
		t.Error("an ended ad must stop running")
	}
	if item.Sponsored().Title() != "New" {
		t.Error("ending keeps the content")
	}
}

func TestSponsoredItem_OnlySponsoredCanBeEdited(t *testing.T) {
	now := time.Now().UTC()
	post, _ := NewPostItem("p-1", "u-1", "hi", nil, vo.VisibilityPublic, 0, 0, now, now)
	if err := post.EndSponsored(now); !errors.Is(err, derror.ErrPostNotFound) {
		t.Errorf("err = %v, want ErrPostNotFound for an ordinary post", err)
	}
}
