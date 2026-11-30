package query

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/social/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/social/domain/entity"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
)

func posts(t *testing.T, n int, now time.Time) []*aggregate.FeedItem {
	t.Helper()
	out := make([]*aggregate.FeedItem, 0, n)
	for i := range n {
		at := now.Add(-time.Duration(i) * time.Minute)
		p, err := aggregate.NewPostItem(fmt.Sprintf("p-%02d", i), fmt.Sprintf("author-%d", i%5), "post", nil,
			vo.VisibilityPublic, 0, 0, at, at)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

func ids(items []*aggregate.FeedItem) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.ID()
	}
	return out
}

func TestInjectSponsored_Slots(t *testing.T) {
	now := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	ads := []*aggregate.FeedItem{testAd(t, "ad-a", "A", now), testAd(t, "ad-b", "B", now), testAd(t, "ad-c", "C", now)}
	out, used := InjectSponsored(posts(t, 20, now), ads, 0)

	if used != 3 || len(out) != 23 {
		t.Fatalf("used %d len %d, want 3 and 23", used, len(out))
	}
	got := ids(out)
	for idx, want := range map[int]string{2: "ad-a", 11: "ad-b", 20: "ad-c"} {
		if got[idx] != want {
			t.Errorf("index %d = %s, want %s (3rd card, then after every 8 posts)", idx, got[idx], want)
		}
	}
}

func TestInjectSponsored_OffsetContinues(t *testing.T) {
	now := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	ads := []*aggregate.FeedItem{testAd(t, "ad-a", "A", now), testAd(t, "ad-b", "B", now)}
	out, used := InjectSponsored(posts(t, 5, now), ads, 1)
	if used != 2 || ids(out)[2] != "ad-b" {
		t.Fatalf("ids %v used %d: a later page continues with the next ad", ids(out), used)
	}
	out, used = InjectSponsored(posts(t, 5, now), ads, 2)
	if used != 2 || len(out) != 5 {
		t.Fatalf("all ads shown in this chain: none repeats (len %d used %d)", len(out), used)
	}
}

func TestInjectSponsored_FewItems(t *testing.T) {
	now := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	ads := []*aggregate.FeedItem{testAd(t, "ad-a", "A", now)}
	if out, _ := InjectSponsored(nil, ads, 0); len(out) != 1 || out[0].ID() != "ad-a" {
		t.Errorf("empty feed: %v, want the ad alone", ids(out))
	}
	if out, _ := InjectSponsored(posts(t, 1, now), ads, 0); len(out) != 2 || out[1].ID() != "ad-a" {
		t.Errorf("one post: %v, want the ad after it", ids(out))
	}
}

func feedWithAds(t *testing.T, following []string, items []*aggregate.FeedItem, ads []*aggregate.FeedItem) *GetActivityFeedHandler {
	t.Helper()
	return NewGetActivityFeedHandler(
		&queryMockFollowRepo{followingIDs: following},
		&queryMockFeedItemRepo{items: items},
		&queryMockInteractionRepo{},
		&mockUserSnapshotRepo{users: map[string]*entity.UserSnapshot{
			"brand-1": entity.NewUserSnapshot("brand-1", "Gym Brand", "", "brand", time.Time{}),
		}},
		WithSponsoredPosts(&sponsoredListRepo{running: ads}),
	)
}

func countSponsored(items []*FeedItemDTO) int {
	n := 0
	for _, it := range items {
		if it.ItemType == "SPONSORED" {
			n++
			if it.Sponsored == nil {
				panic("sponsored item without content")
			}
		}
	}
	return n
}

func TestActivityFeed_DefaultModeInjectsFollowingDoesNot(t *testing.T) {
	now := time.Now().UTC()
	ad := testAd(t, "ad-1", "Sale", now)
	h := feedWithAds(t, []string{"author-0", "author-1"}, posts(t, 6, now), []*aggregate.FeedItem{ad})

	res, err := h.Handle(context.Background(), GetActivityFeedQuery{CurrentUserID: "me", PageSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	if countSponsored(res.Items) != 1 || res.Items[2].ID != "ad-1" || res.Items[2].AuthorName != "Gym Brand" {
		t.Fatalf("for you: %d ads, third = %s; want the ad third", countSponsored(res.Items), res.Items[2].ID)
	}

	res, err = h.Handle(context.Background(), GetActivityFeedQuery{CurrentUserID: "me", PageSize: 10, FeedMode: "following"})
	if err != nil {
		t.Fatal(err)
	}
	if countSponsored(res.Items) != 0 {
		t.Fatal("the following tab shows only people I follow")
	}
}

func TestActivityFeed_NoDoubleWhenFollowingPartner(t *testing.T) {
	now := time.Now().UTC()
	ad := testAd(t, "ad-1", "Sale", now)
	items := append(posts(t, 4, now), ad)
	h := feedWithAds(t, []string{"brand-1", "author-0"}, items, []*aggregate.FeedItem{ad})

	res, err := h.Handle(context.Background(), GetActivityFeedQuery{CurrentUserID: "me", PageSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	if n := countSponsored(res.Items); n != 1 {
		t.Fatalf("ads = %d, want the partner's ad once", n)
	}
}

func TestActivityFeed_NextPageContinuesAds(t *testing.T) {
	now := time.Now().UTC()
	ads := []*aggregate.FeedItem{testAd(t, "ad-1", "A", now), testAd(t, "ad-2", "B", now)}
	h := feedWithAds(t, []string{"author-0", "author-1", "author-2", "author-3", "author-4"}, posts(t, 30, now), ads)

	first, err := h.Handle(context.Background(), GetActivityFeedQuery{CurrentUserID: "me", PageSize: 5})
	if err != nil || first.NextCursor == "" {
		t.Fatalf("first page: err %v cursor %q", err, first.NextCursor)
	}
	second, err := h.Handle(context.Background(), GetActivityFeedQuery{CurrentUserID: "me", PageSize: 5, Cursor: first.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, page := range [][]*FeedItemDTO{first.Items, second.Items} {
		for _, it := range page {
			if it.ItemType == "SPONSORED" {
				if seen[it.ID] {
					t.Fatalf("%s shown twice in one scroll", it.ID)
				}
				seen[it.ID] = true
			}
		}
	}
	if !seen["ad-1"] || !seen["ad-2"] {
		t.Fatalf("seen %v, want both ads over two pages", seen)
	}
}
