package persistence

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/viethung213/gym-companion/internal/social/application/port"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
	"gorm.io/gorm"
)

var _ port.AdminBrandStatsRepository = (*GormAdminBrandStatsRepository)(nil)

// GormAdminBrandStatsRepository executes read-only aggregation queries for admin
// brand sponsored post statistics within the social schema.
type GormAdminBrandStatsRepository struct {
	db *gorm.DB
}

// NewGormAdminBrandStatsRepository constructs a new GormAdminBrandStatsRepository.
func NewGormAdminBrandStatsRepository(db *gorm.DB) *GormAdminBrandStatsRepository {
	return &GormAdminBrandStatsRepository{db: db}
}

type brandEngagementRow struct {
	BrandID              string `gorm:"column:brand_id"`
	BrandName            string `gorm:"column:brand_name"`
	AvatarURL            string `gorm:"column:avatar_url"`
	FollowerCount        int32  `gorm:"column:follower_count"`
	TotalSponsoredPosts  int64  `gorm:"column:total_sponsored_posts"`
	ActiveSponsoredPosts int64  `gorm:"column:active_sponsored_posts"`
	TotalReactions       int64  `gorm:"column:total_reactions"`
	TotalComments        int64  `gorm:"column:total_comments"`
}

type sponsoredPostSummaryRow struct {
	TotalPosts     int64 `gorm:"column:total_posts"`
	TotalReactions int64 `gorm:"column:total_reactions"`
	TotalComments  int64 `gorm:"column:total_comments"`
}

type sponsoredPostStatRow struct {
	FeedItemID    string    `gorm:"column:feed_item_id"`
	BrandID       string    `gorm:"column:brand_id"`
	BrandName     string    `gorm:"column:brand_name"`
	Data          []byte    `gorm:"column:data"`
	CreatedAt     time.Time `gorm:"column:created_at"`
	ReactionCount int64     `gorm:"column:reaction_count"`
	CommentCount  int64     `gorm:"column:comment_count"`
}

// ListBrandEngagementStats aggregates sponsored post reactions and comments per brand
// directly from social.feed_items counters.
func (r *GormAdminBrandStatsRepository) ListBrandEngagementStats(
	ctx context.Context,
	filter *port.BrandEngagementStatsFilter,
) ([]port.BrandEngagementStatRecord, int64, error) {
	db := GetDB(ctx, r.db)

	whereClauses := []string{"u.role = 'brand'"}
	var whereArgs []any
	if filter.Query != "" {
		whereClauses = append(whereClauses, `u.full_name ILIKE ? ESCAPE '\'`)
		whereArgs = append(whereArgs, "%"+escapeLikePattern(filter.Query)+"%")
	}
	whereSQL := strings.Join(whereClauses, " AND ")

	var totalBrands int64
	countSQL := "SELECT COUNT(*) FROM social.users u WHERE " + whereSQL
	if err := db.Raw(countSQL, whereArgs...).Scan(&totalBrands).Error; err != nil {
		return nil, 0, fmt.Errorf("count brands: %w", err)
	}
	if totalBrands == 0 {
		return nil, 0, nil
	}

	now := filter.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	runningExpr, nowArg := r.runningCondition(now)

	joinClauses := []string{"f.user_id = u.id", "f.item_type = 'SPONSORED'"}
	var joinArgs []any
	if filter.FromDate != nil {
		joinClauses = append(joinClauses, "f.created_at >= ?")
		joinArgs = append(joinArgs, filter.FromDate.UTC())
	}
	if filter.ToDate != nil {
		joinClauses = append(joinClauses, "f.created_at <= ?")
		joinArgs = append(joinArgs, filter.ToDate.UTC())
	}

	offset := (filter.Page - 1) * filter.PageSize
	orderBy := brandStatsOrderBy(filter.SortBy)

	querySQL := fmt.Sprintf(`
SELECT
	u.id AS brand_id,
	u.full_name AS brand_name,
	u.avatar_url AS avatar_url,
	u.follower_count AS follower_count,
	COUNT(f.id) AS total_sponsored_posts,
	COUNT(f.id) FILTER (WHERE %s) AS active_sponsored_posts,
	CAST(COALESCE(SUM(f.reaction_count), 0) AS BIGINT) AS total_reactions,
	CAST(COALESCE(SUM(f.comment_count), 0) AS BIGINT) AS total_comments
FROM social.users u
LEFT JOIN social.feed_items f ON %s
WHERE %s
GROUP BY u.id, u.full_name, u.avatar_url, u.follower_count
ORDER BY %s
LIMIT ? OFFSET ?
`, runningExpr, strings.Join(joinClauses, " AND "), whereSQL, orderBy)

	args := make([]any, 0, 1+len(joinArgs)+len(whereArgs)+2)
	args = append(args, nowArg)
	args = append(args, joinArgs...)
	args = append(args, whereArgs...)
	args = append(args, filter.PageSize, offset)

	var rows []brandEngagementRow
	if err := db.Raw(querySQL, args...).Scan(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("query brand engagement stats: %w", err)
	}

	records := make([]port.BrandEngagementStatRecord, len(rows))
	for i, row := range rows {
		records[i] = port.BrandEngagementStatRecord{
			BrandID:              row.BrandID,
			BrandName:            row.BrandName,
			AvatarURL:            row.AvatarURL,
			FollowerCount:        row.FollowerCount,
			TotalSponsoredPosts:  row.TotalSponsoredPosts,
			ActiveSponsoredPosts: row.ActiveSponsoredPosts,
			TotalReactions:       row.TotalReactions,
			TotalComments:        row.TotalComments,
		}
	}

	return records, totalBrands, nil
}

// ListBrandSponsoredPostStats returns per-post sponsored stats along with aggregate summary
// directly from social.feed_items counters.
func (r *GormAdminBrandStatsRepository) ListBrandSponsoredPostStats(
	ctx context.Context,
	filter *port.BrandSponsoredPostStatsFilter,
) ([]port.BrandSponsoredPostStatRecord, port.BrandSponsoredPostStatsSummary, int64, error) {
	db := GetDB(ctx, r.db)

	now := filter.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}

	whereClauses := []string{"f.item_type = 'SPONSORED'"}
	var whereArgs []any
	if filter.BrandID != "" {
		whereClauses = append(whereClauses, "f.user_id = ?")
		whereArgs = append(whereArgs, filter.BrandID)
	}
	if filter.RunningOnly {
		runningExpr, nowArg := r.runningCondition(now)
		whereClauses = append(whereClauses, runningExpr)
		whereArgs = append(whereArgs, nowArg)
	}
	if filter.FromDate != nil {
		whereClauses = append(whereClauses, "f.created_at >= ?")
		whereArgs = append(whereArgs, filter.FromDate.UTC())
	}
	if filter.ToDate != nil {
		whereClauses = append(whereClauses, "f.created_at <= ?")
		whereArgs = append(whereArgs, filter.ToDate.UTC())
	}
	whereSQL := strings.Join(whereClauses, " AND ")

	summarySQL := fmt.Sprintf(`
SELECT
	COUNT(f.id) AS total_posts,
	CAST(COALESCE(SUM(f.reaction_count), 0) AS BIGINT) AS total_reactions,
	CAST(COALESCE(SUM(f.comment_count), 0) AS BIGINT) AS total_comments
FROM social.feed_items f
INNER JOIN social.users u ON u.id = f.user_id AND u.role = 'brand'
WHERE %s
`, whereSQL)

	var sumRow sponsoredPostSummaryRow
	if err := db.Raw(summarySQL, whereArgs...).Scan(&sumRow).Error; err != nil {
		return nil, port.BrandSponsoredPostStatsSummary{}, 0, fmt.Errorf("query sponsored post summary: %w", err)
	}

	summary := port.BrandSponsoredPostStatsSummary{
		TotalPosts:     sumRow.TotalPosts,
		TotalReactions: sumRow.TotalReactions,
		TotalComments:  sumRow.TotalComments,
	}
	if sumRow.TotalPosts == 0 {
		return nil, summary, 0, nil
	}

	offset := (filter.Page - 1) * filter.PageSize
	orderBy := sponsoredPostStatsOrderBy(filter.SortBy)

	itemsSQL := fmt.Sprintf(`
SELECT
	f.id AS feed_item_id,
	f.user_id AS brand_id,
	u.full_name AS brand_name,
	f.data AS data,
	f.created_at AS created_at,
	f.reaction_count AS reaction_count,
	f.comment_count AS comment_count
FROM social.feed_items f
INNER JOIN social.users u ON u.id = f.user_id AND u.role = 'brand'
WHERE %s
ORDER BY %s
LIMIT ? OFFSET ?
`, whereSQL, orderBy)

	itemArgs := make([]any, 0, len(whereArgs)+2)
	itemArgs = append(itemArgs, whereArgs...)
	itemArgs = append(itemArgs, filter.PageSize, offset)

	var rows []sponsoredPostStatRow
	if err := db.Raw(itemsSQL, itemArgs...).Scan(&rows).Error; err != nil {
		return nil, port.BrandSponsoredPostStatsSummary{}, 0, fmt.Errorf("query sponsored post stats: %w", err)
	}

	records := make([]port.BrandSponsoredPostStatRecord, len(rows))
	for i, row := range rows {
		var sj sponsoredJSON
		if len(row.Data) > 0 {
			if err := json.Unmarshal(row.Data, &sj); err != nil {
				return nil, port.BrandSponsoredPostStatsSummary{}, 0, fmt.Errorf("unmarshal sponsored post %s data: %w", row.FeedItemID, err)
			}
		}
		content := vo.RestoreSponsoredContent(
			sj.Title,
			sj.CoverImageURL,
			sj.CTALabel,
			sj.CTAURL,
			sj.Description,
			sj.PromoCode,
			sj.EndsAt,
		)
		records[i] = port.BrandSponsoredPostStatRecord{
			FeedItemID:    row.FeedItemID,
			BrandID:       row.BrandID,
			BrandName:     row.BrandName,
			Title:         content.Title(),
			CoverImageURL: content.CoverImageURL(),
			PromoCode:     content.PromoCode(),
			Running:       content.Running(now),
			EndsAt:        content.EndsAt(),
			CreatedAt:     row.CreatedAt,
			ReactionCount: row.ReactionCount,
			CommentCount:  row.CommentCount,
		}
	}

	return records, summary, sumRow.TotalPosts, nil
}

func (r *GormAdminBrandStatsRepository) runningCondition(now time.Time) (expr string, arg any) {
	if r.db != nil && r.db.Dialector != nil && r.db.Dialector.Name() == "sqlite" {
		const sqliteExpr = `(json_extract(CAST(f.data AS TEXT), '$.endsAt') IS NULL OR ` +
			`json_extract(CAST(f.data AS TEXT), '$.endsAt') = '' OR ` +
			`datetime(json_extract(CAST(f.data AS TEXT), '$.endsAt')) > datetime(?))`
		return sqliteExpr, now.UTC().Format(time.RFC3339)
	}
	const postgresExpr = `(f.data->>'endsAt' IS NULL OR f.data->>'endsAt' = '' OR (f.data->>'endsAt')::timestamptz > ?)`
	return postgresExpr, now.UTC()
}

func brandStatsOrderBy(sortBy string) string {
	switch sortBy {
	case "total_comments":
		return "total_comments DESC, total_reactions DESC, u.id ASC"
	case "total_sponsored_posts":
		return "total_sponsored_posts DESC, total_reactions DESC, u.id ASC"
	case "followers":
		return "u.follower_count DESC, total_reactions DESC, u.id ASC"
	default:
		return "total_reactions DESC, total_comments DESC, u.id ASC"
	}
}

func sponsoredPostStatsOrderBy(sortBy string) string {
	switch sortBy {
	case "reaction_count":
		return "f.reaction_count DESC, f.created_at DESC, f.id ASC"
	case "comment_count":
		return "f.comment_count DESC, f.created_at DESC, f.id ASC"
	default:
		return "f.created_at DESC, f.id ASC"
	}
}
