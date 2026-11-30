package persistence

import (
	"context"
	"fmt"
	"time"

	"github.com/viethung213/gym-companion/internal/social/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/social/domain/repository"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
)

// sponsoredScanLimit bounds the ads read to find the running ones; the end date
// sits in jsonb, so it is checked in Go to stay portable across Postgres and SQLite.
const sponsoredScanLimit = 200

var _ repository.SponsoredPostRepository = (*GormFeedItemRepository)(nil)

// Update saves an ad's edited content and end date.
func (r *GormFeedItemRepository) Update(ctx context.Context, item *aggregate.FeedItem) error {
	m := ToPersistenceFeedItem(item)
	err := GetDB(ctx, r.db).Model(&FeedItemModel{}).Where("id = ?", item.ID()).
		Updates(map[string]any{"caption": m.Caption, "data": m.Data, "updated_at": m.UpdatedAt}).Error
	if err != nil {
		return fmt.Errorf("update feed item: %w", err)
	}
	return nil
}

// ListSponsoredByUser returns a partner's ads, newest first.
func (r *GormFeedItemRepository) ListSponsoredByUser(ctx context.Context, userID string) ([]*aggregate.FeedItem, error) {
	var models []FeedItemModel
	err := GetDB(ctx, r.db).Where("user_id = ? AND item_type = ?", userID, string(vo.ItemTypeSponsored)).
		Order("created_at DESC").Limit(sponsoredScanLimit).Find(&models).Error
	if err != nil {
		return nil, fmt.Errorf("list partner ads: %w", err)
	}
	return toDomainItems(models), nil
}

// ListRunningSponsored returns the ads running at now by authors still holding the brand role.
func (r *GormFeedItemRepository) ListRunningSponsored(ctx context.Context, now time.Time, limit int) ([]*aggregate.FeedItem, error) {
	var models []FeedItemModel
	err := GetDB(ctx, r.db).Table("social.feed_items AS f").Select("f.*").
		Joins("JOIN social.users AS u ON u.id = f.user_id").
		Where("f.item_type = ? AND u.role = ?", string(vo.ItemTypeSponsored), "brand").
		Order("f.created_at DESC").Limit(sponsoredScanLimit).Find(&models).Error
	if err != nil {
		return nil, fmt.Errorf("list running ads: %w", err)
	}
	out := make([]*aggregate.FeedItem, 0, limit)
	for _, item := range toDomainItems(models) {
		if len(out) == limit {
			break
		}
		if item.Sponsored().Running(now) {
			out = append(out, item)
		}
	}
	return out, nil
}

func toDomainItems(models []FeedItemModel) []*aggregate.FeedItem {
	out := make([]*aggregate.FeedItem, 0, len(models))
	for i := range models {
		if item, err := ToDomainFeedItem(&models[i]); err == nil {
			out = append(out, item)
		}
	}
	return out
}
