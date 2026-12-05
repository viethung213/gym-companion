package persistence_test

import (
	"context"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/social/application/port"
	"github.com/viethung213/gym-companion/internal/social/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/social/domain/entity"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
	"github.com/viethung213/gym-companion/internal/social/infrastructure/persistence"
	"github.com/viethung213/gym-companion/internal/social/test/testutil"
)

func seedAdminBrandStatsFixture(t *testing.T, now time.Time) *persistence.GormAdminBrandStatsRepository {
	t.Helper()
	db, repos := testutil.NewTestDB(t)
	ctx := context.Background()

	// Seed users: regular user + 3 brands
	users := []*entity.UserSnapshot{
		entity.NewUserSnapshotWithCounts("user-normal", "Regular Athlete", "https://cdn/u.png", "user", 500, 10, now),
		entity.NewUserSnapshotWithCounts("brand-a", "Alpha Fit", "https://cdn/a.png", "brand", 150, 0, now),
		entity.NewUserSnapshotWithCounts("brand-b", "Beta Nutrition", "https://cdn/b.png", "brand", 300, 0, now),
		entity.NewUserSnapshotWithCounts("brand-c", "Gamma Gear", "https://cdn/c.png", "brand", 50, 0, now),
	}
	for _, u := range users {
		if err := repos.UserSnapshotRepo.Upsert(ctx, u); err != nil {
			t.Fatalf("seed user %s: %v", u.ID(), err)
		}
	}

	// Regular user has a normal POST and even a SPONSORED item (must be excluded because role != 'brand')
	userPost, err := aggregate.NewPostItem("user-post-1", "user-normal", "User post", nil, vo.VisibilityPublic, 10, 4, now.Add(-time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	userSponsoredContent := vo.RestoreSponsoredContent("Not A Brand", "https://cdn/x.png", "Go", "https://ex.com", "", "", nil)
	userSponsored, err := aggregate.RestoreSponsoredItem("user-ad-1", "user-normal", userSponsoredContent, 99, 99, now.Add(-time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}

	// Brand A: 1 regular POST (must be ignored) + 2 SPONSORED posts (A1 running, A2 ended)
	brandAPost, err := aggregate.NewPostItem("brand-a-post", "brand-a", "Brand A organic post", nil, vo.VisibilityPublic, 50, 20, now.Add(-2*time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	futureEnd := now.Add(48 * time.Hour)
	pastEnd := now.Add(-24 * time.Hour)
	// Brand A Ad 1: 5 reactions, 1 comment (running)
	a1Content := vo.RestoreSponsoredContent("Alpha Active Ad", "https://cdn/a1.png", "Shop", "https://alpha.com", "", "ALPHA10", &futureEnd)
	brandAAd1, err := aggregate.RestoreSponsoredItem("brand-a-ad-1", "brand-a", a1Content, 5, 1, now.Add(-3*time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	// Brand A Ad 2: 1 reaction, 2 comments (ended) -> Brand A total = 6 reactions, 3 comments
	a2Content := vo.RestoreSponsoredContent("Alpha Ended Ad", "https://cdn/a2.png", "Shop", "https://alpha.com", "", "OLD", &pastEnd)
	brandAAd2, err := aggregate.RestoreSponsoredItem("brand-a-ad-2", "brand-a", a2Content, 1, 2, now.Add(-72*time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}

	// Brand B: 1 SPONSORED post (running with no ends_at): 2 reactions, 5 comments
	b1Content := vo.RestoreSponsoredContent("Beta Whey Promo", "https://cdn/b1.png", "Buy", "https://beta.com", "", "BETA20", nil)
	brandBAd1, err := aggregate.RestoreSponsoredItem("brand-b-ad-1", "brand-b", b1Content, 2, 5, now.Add(-time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}

	for _, item := range []*aggregate.FeedItem{userPost, userSponsored, brandAPost, brandAAd1, brandAAd2, brandBAd1} {
		if err := repos.FeedItemRepo.Create(ctx, item); err != nil {
			t.Fatalf("seed feed item %s: %v", item.ID(), err)
		}
	}

	return persistence.NewGormAdminBrandStatsRepository(db)
}

func TestGormAdminBrandStatsRepository_ListBrandEngagementStats(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	repo := seedAdminBrandStatsFixture(t, now)
	ctx := context.Background()

	// 1. Default sort (total_reactions DESC): Brand A (6), Brand B (2), Brand C (0)
	items, total, err := repo.ListBrandEngagementStats(ctx, &port.BrandEngagementStatsFilter{
		SortBy:   "total_reactions",
		Page:     1,
		PageSize: 10,
		Now:      now,
	})
	if err != nil {
		t.Fatalf("ListBrandEngagementStats() error: %v", err)
	}
	if total != 3 || len(items) != 3 {
		t.Fatalf("got total=%d len=%d, want 3/3", total, len(items))
	}

	brandA := items[0]
	if brandA.BrandID != "brand-a" || brandA.TotalSponsoredPosts != 2 || brandA.ActiveSponsoredPosts != 1 {
		t.Errorf("brandA posts = %+v, want id=brand-a total=2 active=1", brandA)
	}
	if brandA.TotalReactions != 6 || brandA.TotalComments != 3 {
		t.Errorf("brandA totals = reactions:%d comments:%d, want 6/3", brandA.TotalReactions, brandA.TotalComments)
	}

	brandB := items[1]
	if brandB.BrandID != "brand-b" || brandB.TotalSponsoredPosts != 1 || brandB.ActiveSponsoredPosts != 1 ||
		brandB.TotalReactions != 2 || brandB.TotalComments != 5 {
		t.Errorf("brandB = %+v", brandB)
	}

	brandC := items[2]
	if brandC.BrandID != "brand-c" || brandC.TotalSponsoredPosts != 0 || brandC.TotalReactions != 0 || brandC.TotalComments != 0 {
		t.Errorf("brandC = %+v, want all zeroes", brandC)
	}

	// 2. Sort by total_comments DESC: Brand B (5) should be first
	byComments, _, err := repo.ListBrandEngagementStats(ctx, &port.BrandEngagementStatsFilter{
		SortBy:   "total_comments",
		Page:     1,
		PageSize: 10,
		Now:      now,
	})
	if err != nil || byComments[0].BrandID != "brand-b" {
		t.Fatalf("sort by total_comments: got first=%+v err=%v, want brand-b", byComments[0], err)
	}

	// 3. Sort by followers DESC: Brand B (300) first
	byFollowers, _, err := repo.ListBrandEngagementStats(ctx, &port.BrandEngagementStatsFilter{
		SortBy:   "followers",
		Page:     1,
		PageSize: 10,
		Now:      now,
	})
	if err != nil || byFollowers[0].BrandID != "brand-b" {
		t.Fatalf("sort by followers: got first=%+v err=%v, want brand-b", byFollowers[0], err)
	}

	// 4. Query filter by brand name + date range filter
	from := now.Add(-24 * time.Hour)
	filtered, filteredTotal, err := repo.ListBrandEngagementStats(ctx, &port.BrandEngagementStatsFilter{
		Query:    "Alpha",
		FromDate: &from,
		SortBy:   "total_reactions",
		Page:     1,
		PageSize: 10,
		Now:      now,
	})
	if err != nil {
		t.Fatalf("filtered query error: %v", err)
	}
	if filteredTotal != 1 || len(filtered) != 1 || filtered[0].TotalSponsoredPosts != 1 || filtered[0].TotalReactions != 5 {
		t.Errorf("filtered = total:%d items:%+v, want 1 brand with 1 recent post & 5 reactions", filteredTotal, filtered)
	}

	// 5. Wildcard characters in query must be escaped (should not match all brands)
	wildcardItems, wildcardTotal, err := repo.ListBrandEngagementStats(ctx, &port.BrandEngagementStatsFilter{
		Query:    "%",
		SortBy:   "total_reactions",
		Page:     1,
		PageSize: 10,
		Now:      now,
	})
	if err != nil {
		t.Fatalf("wildcard query error: %v", err)
	}
	if wildcardTotal != 0 || len(wildcardItems) != 0 {
		t.Errorf("wildcard query got total=%d len=%d, want 0/0", wildcardTotal, len(wildcardItems))
	}
}

func TestGormAdminBrandStatsRepository_ListBrandSponsoredPostStats(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	repo := seedAdminBrandStatsFixture(t, now)
	ctx := context.Background()

	// 1. All brands, default sort created_at DESC: B1 (-1h), A1 (-3h), A2 (-72h)
	items, summary, total, err := repo.ListBrandSponsoredPostStats(ctx, &port.BrandSponsoredPostStatsFilter{
		SortBy:   "created_at",
		Page:     1,
		PageSize: 10,
		Now:      now,
	})
	if err != nil {
		t.Fatalf("ListBrandSponsoredPostStats() error: %v", err)
	}
	if total != 3 || summary.TotalPosts != 3 || summary.TotalReactions != 8 || summary.TotalComments != 8 {
		t.Fatalf("got total=%d summary=%+v, want total=3 reactions=8 comments=8", total, summary)
	}
	if items[0].FeedItemID != "brand-b-ad-1" || items[1].FeedItemID != "brand-a-ad-1" || items[2].FeedItemID != "brand-a-ad-2" {
		t.Errorf("order by created_at DESC = [%s, %s, %s]", items[0].FeedItemID, items[1].FeedItemID, items[2].FeedItemID)
	}
	if !items[0].Running || !items[1].Running || items[2].Running {
		t.Errorf("running flags = [%v, %v, %v], want [true, true, false]", items[0].Running, items[1].Running, items[2].Running)
	}
	if items[1].Title != "Alpha Active Ad" || items[1].PromoCode != "ALPHA10" || items[1].EndsAt == nil {
		t.Errorf("item[1] sponsored metadata = %+v", items[1])
	}

	// 2. Filter by brand_id + sort by reaction_count DESC
	brandItems, brandSummary, brandTotal, err := repo.ListBrandSponsoredPostStats(ctx, &port.BrandSponsoredPostStatsFilter{
		BrandID:  "brand-a",
		SortBy:   "reaction_count",
		Page:     1,
		PageSize: 10,
		Now:      now,
	})
	if err != nil {
		t.Fatalf("brand filter error: %v", err)
	}
	if brandTotal != 2 || brandSummary.TotalReactions != 6 || brandItems[0].FeedItemID != "brand-a-ad-1" {
		t.Errorf("brand-a stats = total:%d summary:%+v first:%+v", brandTotal, brandSummary, brandItems[0])
	}

	// 3. Running only + sort by comment_count DESC
	runningItems, runningSummary, runningTotal, err := repo.ListBrandSponsoredPostStats(ctx, &port.BrandSponsoredPostStatsFilter{
		RunningOnly: true,
		SortBy:      "comment_count",
		Page:        1,
		PageSize:    10,
		Now:         now,
	})
	if err != nil {
		t.Fatalf("running_only error: %v", err)
	}
	if runningTotal != 2 || runningSummary.TotalPosts != 2 || runningItems[0].FeedItemID != "brand-b-ad-1" {
		t.Errorf("running_only = total:%d summary:%+v first:%+v", runningTotal, runningSummary, runningItems[0])
	}
}
