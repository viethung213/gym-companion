package query

import (
	"context"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/social/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/social/domain/entity"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
)

type sponsoredListRepo struct {
	byUser  map[string][]*aggregate.FeedItem
	running []*aggregate.FeedItem
}

func (r *sponsoredListRepo) Create(context.Context, *aggregate.FeedItem) error { return nil }
func (r *sponsoredListRepo) GetByID(context.Context, string) (*aggregate.FeedItem, error) {
	return nil, nil
}
func (r *sponsoredListRepo) Update(context.Context, *aggregate.FeedItem) error { return nil }
func (r *sponsoredListRepo) ListSponsoredByUser(_ context.Context, userID string) ([]*aggregate.FeedItem, error) {
	return r.byUser[userID], nil
}
func (r *sponsoredListRepo) ListRunningSponsored(context.Context, time.Time, int) ([]*aggregate.FeedItem, error) {
	return r.running, nil
}

func testAd(t *testing.T, id, title string, now time.Time) *aggregate.FeedItem {
	t.Helper()
	c, err := vo.NewSponsoredContent(title, "https://cdn.example.com/"+id+".jpg", "Shop now",
		"https://shop.example.com", "", "", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	item, err := aggregate.NewSponsoredItem(id, "brand-1", c, now)
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func TestListMySponsored_IncludesEndedWithStatus(t *testing.T) {
	now := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	running := testAd(t, "ad-1", "Running", now)
	ended := testAd(t, "ad-2", "Ended", now)
	_ = ended.EndSponsored(now)

	h := NewListMySponsoredPostsHandler(
		&sponsoredListRepo{byUser: map[string][]*aggregate.FeedItem{"brand-1": {running, ended}}},
		&mockUserSnapshotRepo{users: map[string]*entity.UserSnapshot{
			"brand-1": entity.NewUserSnapshot("brand-1", "Gym Brand", "https://img/b.png", "brand", now),
		}},
		func() time.Time { return now.Add(time.Minute) },
	)
	items, err := h.Handle(context.Background(), "brand-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("items = %d, want both ads", len(items))
	}
	if items[0].Sponsored == nil || !items[0].Sponsored.Running || items[0].AuthorName != "Gym Brand" {
		t.Errorf("first = %+v, want a running ad by Gym Brand", items[0])
	}
	if items[1].Sponsored == nil || items[1].Sponsored.Running {
		t.Errorf("second = %+v, want an ended ad", items[1])
	}
}
