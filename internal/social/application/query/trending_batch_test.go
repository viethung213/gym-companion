package query

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/social/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
)

type batchRecordingFeedRepo struct {
	*queryMockFeedItemRepo
	batches [][]string
}

func (r *batchRecordingFeedRepo) GetByIDs(ctx context.Context, ids []string) ([]*aggregate.FeedItem, error) {
	r.batches = append(r.batches, slices.Clone(ids))
	return r.queryMockFeedItemRepo.GetByIDs(ctx, ids)
}

func trendingFixture(t *testing.T, size int) (*GetActivityFeedHandler, *batchRecordingFeedRepo, []string) {
	t.Helper()
	ids := make([]string, size)
	items := make([]*aggregate.FeedItem, size)
	for i := range ids {
		ids[i] = fmt.Sprintf("hot-%03d", i)
		item, err := aggregate.NewPostItem(ids[i], "author", "hot", nil, vo.VisibilityPublic, 0, 0, time.Now(), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		items[i] = item
	}
	repo := &batchRecordingFeedRepo{queryMockFeedItemRepo: &queryMockFeedItemRepo{items: items}}
	handler := NewGetActivityFeedHandler(&queryMockFollowRepo{}, repo, &queryMockInteractionRepo{}, &mockUserSnapshotRepo{},
		WithTrendingPoolCache(&mockTrendingPoolCacheForQuery{trendingPool: ids}))
	return handler, repo, ids
}

func itemIDs(items []*aggregate.FeedItem) []string {
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = item.ID()
	}
	return ids
}

func TestFetchTrendingItems_Batches(t *testing.T) {
	t.Run("trending hydrates one small batch when it is enough", func(t *testing.T) {
		handler, repo, ids := trendingFixture(t, 500)
		got := handler.fetchTrendingItems(context.Background(), "viewer", nil, 5, func(*aggregate.FeedItem) bool { return true })
		if len(repo.batches) != 1 || !slices.Equal(repo.batches[0], ids[:15]) {
			t.Fatalf("hydrated %d batches (first has %d ids), want one batch of the first 15 ids", len(repo.batches), len(repo.batches[0]))
		}
		if !slices.Equal(itemIDs(got), ids[:5]) {
			t.Fatalf("got %v, want the first 5 pool items", itemIDs(got))
		}
	})
	t.Run("trending fetches the next batch when a batch is hidden", func(t *testing.T) {
		handler, repo, ids := trendingFixture(t, 500)
		hidden := map[string]bool{}
		for _, id := range ids[:15] {
			hidden[id] = true
		}
		got := handler.fetchTrendingItems(context.Background(), "viewer", nil, 5, func(item *aggregate.FeedItem) bool { return !hidden[item.ID()] })
		if len(repo.batches) != 2 || !slices.Equal(repo.batches[1], ids[15:30]) {
			t.Fatalf("hydrated batches %d, want a second batch of ids 15..29", len(repo.batches))
		}
		if !slices.Equal(itemIDs(got), ids[15:20]) {
			t.Fatalf("got %v, want pool order from the second batch", itemIDs(got))
		}
	})
	t.Run("trending stops when the pool runs out", func(t *testing.T) {
		handler, repo, ids := trendingFixture(t, 20)
		got := handler.fetchTrendingItems(context.Background(), "viewer", nil, 5, func(item *aggregate.FeedItem) bool { return item.ID() == ids[19] })
		if len(repo.batches) != 2 || !slices.Equal(itemIDs(got), ids[19:]) {
			t.Fatalf("batches %d, got %v; want the last visible item after 2 batches", len(repo.batches), itemIDs(got))
		}
	})
}
