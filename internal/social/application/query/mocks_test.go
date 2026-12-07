package query

import (
	"context"
	"slices"
	"time"

	"github.com/viethung213/gym-companion/internal/social/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/social/domain/entity"
	"github.com/viethung213/gym-companion/internal/social/domain/repository"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
)

type mockUserSnapshotRepo struct {
	users map[string]*entity.UserSnapshot
}

func (m *mockUserSnapshotRepo) GetByID(ctx context.Context, id string) (*entity.UserSnapshot, error) {
	if m.users != nil {
		if u, ok := m.users[id]; ok {
			return u, nil
		}
	}
	return nil, nil
}

func (m *mockUserSnapshotRepo) GetByIDs(ctx context.Context, ids []string) (map[string]*entity.UserSnapshot, error) {
	res := make(map[string]*entity.UserSnapshot)
	for _, id := range ids {
		if u, ok := m.users[id]; ok {
			res[id] = u
		}
	}
	return res, nil
}

func (m *mockUserSnapshotRepo) Upsert(ctx context.Context, user *entity.UserSnapshot) error {
	if m.users == nil {
		m.users = make(map[string]*entity.UserSnapshot)
	}
	m.users[user.ID()] = user
	return nil
}

func (m *mockUserSnapshotRepo) UpsertIdentity(
	_ context.Context,
	userID, fullName, avatarURL string,
) error {
	if m.users == nil {
		m.users = make(map[string]*entity.UserSnapshot)
	}
	m.users[userID] = entity.NewUserSnapshot(userID, fullName, avatarURL, "user", time.Now().UTC())
	return nil
}

func (m *mockUserSnapshotRepo) UpdateRole(ctx context.Context, userID, newRole string) error {
	if m.users != nil {
		if u, ok := m.users[userID]; ok {
			u.UpdateRole(newRole)
		}
	}
	return nil
}

func (m *mockUserSnapshotRepo) UpdateFollowCounts(ctx context.Context, followerID, followingID string, delta int) error {
	if m.users != nil {
		if u, ok := m.users[followerID]; ok {
			newCount := u.FollowingCount() + int32(delta)
			if newCount < 0 {
				newCount = 0
			}
			m.users[followerID] = entity.NewUserSnapshotWithCounts(
				u.ID(), u.FullName(), u.AvatarURL(), u.Role(),
				u.FollowerCount(), newCount, u.UpdatedAt(),
			)
		}
		if u, ok := m.users[followingID]; ok {
			newCount := u.FollowerCount() + int32(delta)
			if newCount < 0 {
				newCount = 0
			}
			m.users[followingID] = entity.NewUserSnapshotWithCounts(
				u.ID(), u.FullName(), u.AvatarURL(), u.Role(),
				newCount, u.FollowingCount(), u.UpdatedAt(),
			)
		}
	}
	return nil
}

func (m *mockUserSnapshotRepo) SearchUsers(ctx context.Context, query string, role string, limit int, cursor string) ([]*entity.UserSnapshot, string, int32, error) {
	list := make([]*entity.UserSnapshot, 0, len(m.users))
	for _, u := range m.users {
		if u.Role() == "admin" {
			continue
		}
		if role != "" && u.Role() != role {
			continue
		}
		list = append(list, u)
	}
	return list, "", int32(len(list)), nil
}

type queryMockFollowRepo struct {
	followingIDs []string
	followers    []*aggregate.Follow
	following    []*aggregate.Follow
}

func (m *queryMockFollowRepo) Follow(ctx context.Context, follow *aggregate.Follow) error { return nil }
func (m *queryMockFollowRepo) Unfollow(ctx context.Context, followerID, followingID string) error {
	return nil
}
func (m *queryMockFollowRepo) IsFollowing(ctx context.Context, followerID, followingID string) (bool, error) {
	return true, nil
}
func (m *queryMockFollowRepo) GetFollowers(ctx context.Context, userID string, limit int, cursor string) ([]*aggregate.Follow, string, int32, error) {
	if m.followers != nil {
		return m.followers, "", int32(len(m.followers)), nil
	}
	return nil, "", 0, nil
}
func (m *queryMockFollowRepo) GetFollowing(ctx context.Context, userID string, limit int, cursor string) ([]*aggregate.Follow, string, int32, error) {
	if m.following != nil {
		return m.following, "", int32(len(m.following)), nil
	}
	return nil, "", 0, nil
}
func (m *queryMockFollowRepo) GetFollowingIDs(ctx context.Context, followerID string) ([]string, error) {
	return m.followingIDs, nil
}
func (m *queryMockFollowRepo) FilterFollowingIDs(ctx context.Context, followerID string, targetUserIDs []string) (map[string]bool, error) {
	res := make(map[string]bool)
	for _, id := range m.followingIDs {
		for _, targetID := range targetUserIDs {
			if id == targetID {
				res[targetID] = true
				break
			}
		}
	}
	return res, nil
}

type queryMockFeedItemRepo struct {
	items             []*aggregate.FeedItem
	visibilities      []vo.Visibility
	profileNextCursor string
}

func (m *queryMockFeedItemRepo) Create(ctx context.Context, item *aggregate.FeedItem) error {
	return nil
}
func (m *queryMockFeedItemRepo) GetByID(ctx context.Context, id string) (*aggregate.FeedItem, error) {
	for _, it := range m.items {
		if it.ID() == id {
			return it, nil
		}
	}
	return nil, nil
}
func (m *queryMockFeedItemRepo) GetByIDs(ctx context.Context, ids []string) ([]*aggregate.FeedItem, error) {
	var res []*aggregate.FeedItem
	idMap := make(map[string]bool)
	for _, id := range ids {
		idMap[id] = true
	}
	for _, it := range m.items {
		if idMap[it.ID()] {
			res = append(res, it)
		}
	}
	return res, nil
}
func (m *queryMockFeedItemRepo) Delete(ctx context.Context, id, userID string) error { return nil }
func (m *queryMockFeedItemRepo) GetByUserID(ctx context.Context, userID string, visibilities []vo.Visibility, limit int, cursor string) ([]*aggregate.FeedItem, string, error) {
	m.visibilities = visibilities
	var res []*aggregate.FeedItem
	for _, it := range m.items {
		if slices.Contains(visibilities, it.Visibility()) {
			res = append(res, it)
		}
	}
	return res, m.profileNextCursor, nil
}
func (m *queryMockFeedItemRepo) GetByAuthorIDs(ctx context.Context, viewerID string, authorIDs []string, limit int, cursor string) ([]*aggregate.FeedItem, string, error) {
	authorMap := make(map[string]bool, len(authorIDs))
	for _, a := range authorIDs {
		authorMap[a] = true
	}
	cursorTime, cursorID, _ := repository.ParseFeedCursor(cursor)

	var res []*aggregate.FeedItem
	for _, it := range m.items {
		if authorMap[it.UserID()] && it.VisibleTo(viewerID, true) {
			if !cursorTime.IsZero() && (it.CreatedAt().After(cursorTime) ||
				(it.CreatedAt().Equal(cursorTime) && (cursorID == "" || it.ID() >= cursorID))) {
				continue
			}
			res = append(res, it)
			if limit > 0 && len(res) == limit {
				break
			}
		}
	}

	nextCursor := ""
	if limit > 0 && len(res) == limit {
		nextCursor = repository.FeedCursor(res[len(res)-1].CreatedAt(), res[len(res)-1].ID())
	}
	return res, nextCursor, nil
}
func (m *queryMockFeedItemRepo) GetTrendingCandidateIDs(ctx context.Context, limit, hours int) ([]string, error) {
	ids := make([]string, 0, len(m.items))
	for _, it := range m.items {
		ids = append(ids, it.ID())
	}
	return ids, nil
}
func (m *queryMockFeedItemRepo) GetPublicFeedItems(ctx context.Context, limit int, cursor string) ([]*aggregate.FeedItem, string, error) {
	return m.items, "", nil
}

func (m *queryMockFeedItemRepo) CountByUserID(ctx context.Context, userID string) (int32, error) {
	return int32(len(m.items)), nil
}
func (m *queryMockFeedItemRepo) UpdateReactionCount(ctx context.Context, id string, delta int) error {
	return nil
}
func (m *queryMockFeedItemRepo) UpdateCommentCount(ctx context.Context, id string, delta int) error {
	return nil
}
func (m *queryMockFeedItemRepo) SearchPosts(ctx context.Context, filter repository.SearchPostsFilter) ([]*aggregate.FeedItem, string, int32, error) {
	return m.items, "", int32(len(m.items)), nil
}

type queryMockInteractionRepo struct {
	comments  []*entity.Comment
	reactions []*entity.Reaction
}

func (m *queryMockInteractionRepo) SaveReaction(ctx context.Context, reaction *entity.Reaction) error {
	return nil
}
func (m *queryMockInteractionRepo) DeleteReaction(ctx context.Context, userID, feedItemID string) error {
	return nil
}
func (m *queryMockInteractionRepo) GetReaction(ctx context.Context, userID, feedItemID string) (*entity.Reaction, error) {
	return nil, nil
}
func (m *queryMockInteractionRepo) GetReactionsByFeedItem(ctx context.Context, feedItemID string) ([]*entity.Reaction, error) {
	return m.reactions, nil
}
func (m *queryMockInteractionRepo) GetUserReactions(ctx context.Context, userID string, feedItemIDs []string) (map[string]*entity.Reaction, error) {
	res := make(map[string]*entity.Reaction)
	for _, r := range m.reactions {
		if r.UserID() == userID {
			for _, fid := range feedItemIDs {
				if r.FeedItemID() == fid {
					res[fid] = r
					break
				}
			}
		}
	}
	return res, nil
}
func (m *queryMockInteractionRepo) AddComment(ctx context.Context, comment *entity.Comment) error {
	return nil
}
func (m *queryMockInteractionRepo) GetCommentByID(ctx context.Context, id string) (*entity.Comment, error) {
	return nil, nil
}
func (m *queryMockInteractionRepo) DeleteComment(ctx context.Context, id, userID string) (int, error) {
	return 0, nil
}
func (m *queryMockInteractionRepo) ListComments(ctx context.Context, feedItemID string, limit int, cursor string) ([]*entity.Comment, string, int32, error) {
	return m.comments, "", int32(len(m.comments)), nil
}
