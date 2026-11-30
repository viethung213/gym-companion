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

// A post both trending and among the freshest public posts was added twice to
// the first page (the fresh-public top-up only skipped following items).
func TestActivityFeed_TrendingAndFreshPostShownOnce(t *testing.T) {
	now := time.Now().UTC()
	items := make([]*aggregate.FeedItem, 0, 6)
	for i := range 6 {
		at := now.Add(-time.Duration(i) * time.Minute)
		p, _ := aggregate.NewPostItem(fmt.Sprintf("pub-%d", i), fmt.Sprintf("stranger-%d", i), "hi", nil,
			vo.VisibilityPublic, 0, 0, at, at)
		items = append(items, p)
	}
	h := NewGetActivityFeedHandler(
		&queryMockFollowRepo{followingIDs: nil},
		&queryMockFeedItemRepo{items: items},
		&queryMockInteractionRepo{},
		&mockUserSnapshotRepo{users: map[string]*entity.UserSnapshot{}},
		WithTrendingPoolCache(&mockTrendingPoolCacheForQuery{trendingPool: []string{"pub-0", "pub-1"}}),
	)

	res, err := h.Handle(context.Background(), GetActivityFeedQuery{CurrentUserID: "me", PageSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, it := range res.Items {
		seen[it.ID]++
		if seen[it.ID] > 1 {
			t.Fatalf("%s is on the page twice: %v", it.ID, dtoIDs(res.Items))
		}
	}
}

func dtoIDs(items []*FeedItemDTO) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.ID
	}
	return out
}
