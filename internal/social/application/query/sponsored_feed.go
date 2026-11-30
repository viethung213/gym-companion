package query

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/viethung213/gym-companion/internal/social/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/social/domain/repository"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
)

// Ads sit at the 3rd card of a scroll, then after every 8 ordinary items.
const (
	firstAdSlot     = 2
	postsBetweenAds = 8
	adCursorPrefix  = "ads:"
)

// WithSponsoredPosts makes the for-you feed carry partners' running ads.
func WithSponsoredPosts(repo repository.SponsoredPostRepository) GetActivityFeedOption {
	return func(h *GetActivityFeedHandler) { h.sponsored = repo }
}

// InjectSponsored places ads[offset:] among ordinary items: the first after
// min(2, len(ordinary)) items, the next ones after every 8. It returns the feed
// and how many ads of the list the scroll has now used.
func InjectSponsored(ordinary, ads []*aggregate.FeedItem, offset int) (feed []*aggregate.FeedItem, used int) {
	used = min(max(offset, 0), len(ads))
	out := make([]*aggregate.FeedItem, 0, len(ordinary)+len(ads))
	next := min(firstAdSlot, len(ordinary))
	for i := 0; i <= len(ordinary); i++ {
		if i == next && used < len(ads) {
			out = append(out, ads[used])
			used++
			next += postsBetweenAds
		}
		if i < len(ordinary) {
			out = append(out, ordinary[i])
		}
	}
	return out, used
}

// splitAdCursor reads "ads:<used>|<feed cursor>"; a plain cursor has used no ad.
func splitAdCursor(cursor string) (used int, inner string) {
	rest, ok := strings.CutPrefix(cursor, adCursorPrefix)
	if !ok {
		return 0, cursor
	}
	n, inner, found := strings.Cut(rest, "|")
	if !found {
		return 0, cursor
	}
	used, err := strconv.Atoi(n)
	if err != nil || used < 0 {
		return 0, inner
	}
	return used, inner
}

func joinAdCursor(used int, inner string) string {
	if inner == "" || used == 0 {
		return inner
	}
	return adCursorPrefix + strconv.Itoa(used) + "|" + inner
}

// withAds drops ads from the ordinary items (a followed partner's ad would come
// twice) and injects the running ones this scroll has not shown yet.
func (h *GetActivityFeedHandler) withAds(ctx context.Context, items []*aggregate.FeedItem, used int) (feed []*aggregate.FeedItem, adsUsed int) {
	ordinary := make([]*aggregate.FeedItem, 0, len(items))
	for _, it := range items {
		if it.ItemType() != vo.ItemTypeSponsored {
			ordinary = append(ordinary, it)
		}
	}
	if h.sponsored == nil {
		return ordinary, used
	}
	ads, err := h.sponsored.ListRunningSponsored(ctx, time.Now(), used+len(ordinary)/postsBetweenAds+1)
	if err != nil {
		return ordinary, used
	}
	return InjectSponsored(ordinary, ads, used)
}
