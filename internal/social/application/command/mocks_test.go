package command

import (
	"context"
	"time"

	"github.com/viethung213/gym-companion/internal/social/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/social/domain/entity"
	"github.com/viethung213/gym-companion/internal/social/domain/repository"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
)

type mockTxManager struct{}

func (m *mockTxManager) WithTransaction(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

type mockEventRecorder struct {
	recorded  []any
	published []any
}

type mockEventPublisher = mockEventRecorder

func (m *mockEventRecorder) RecordEvents(ctx context.Context, events []any) error {
	m.recorded = append(m.recorded, events...)
	m.published = append(m.published, events...)
	return nil
}

func (m *mockEventRecorder) PublishEvents(ctx context.Context, events []any) error {
	return m.RecordEvents(ctx, events)
}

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
	if existing, ok := m.users[userID]; ok {
		name := existing.FullName()
		if fullName != "" {
			name = fullName
		}
		avatar := existing.AvatarURL()
		if avatarURL != "" {
			avatar = avatarURL
		}
		m.users[userID] = entity.NewUserSnapshotWithCounts(
			userID, name, avatar, existing.Role(),
			existing.FollowerCount(), existing.FollowingCount(), time.Now().UTC(),
		)
		return nil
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

type mockFollowRepo struct {
	follows map[string]*aggregate.Follow
}

func (m *mockFollowRepo) Follow(ctx context.Context, follow *aggregate.Follow) error {
	m.follows[follow.FollowerID()+":"+follow.FollowingID()] = follow
	return nil
}

func (m *mockFollowRepo) Unfollow(ctx context.Context, followerID, followingID string) error {
	delete(m.follows, followerID+":"+followingID)
	return nil
}

func (m *mockFollowRepo) IsFollowing(ctx context.Context, followerID, followingID string) (bool, error) {
	_, ok := m.follows[followerID+":"+followingID]
	return ok, nil
}

func (m *mockFollowRepo) GetFollowers(ctx context.Context, userID string, limit int, cursor string) ([]*aggregate.Follow, string, int32, error) {
	var list []*aggregate.Follow
	for _, f := range m.follows {
		if f.FollowingID() == userID {
			list = append(list, f)
		}
	}
	return list, "", int32(len(list)), nil
}

func (m *mockFollowRepo) GetFollowing(ctx context.Context, userID string, limit int, cursor string) ([]*aggregate.Follow, string, int32, error) {
	return nil, "", 0, nil
}

func (m *mockFollowRepo) GetFollowingIDs(ctx context.Context, followerID string) ([]string, error) {
	var ids []string
	for _, f := range m.follows {
		if f.FollowerID() == followerID {
			ids = append(ids, f.FollowingID())
		}
	}
	return ids, nil
}

func (m *mockFollowRepo) FilterFollowingIDs(ctx context.Context, followerID string, targetUserIDs []string) (map[string]bool, error) {
	res := make(map[string]bool)
	for _, f := range m.follows {
		if f.FollowerID() == followerID {
			for _, targetID := range targetUserIDs {
				if f.FollowingID() == targetID {
					res[targetID] = true
					break
				}
			}
		}
	}
	return res, nil
}

type mockFeedItemRepo struct {
	items map[string]*aggregate.FeedItem
}

func (m *mockFeedItemRepo) Create(ctx context.Context, item *aggregate.FeedItem) error {
	m.items[item.ID()] = item
	return nil
}

func (m *mockFeedItemRepo) GetByID(ctx context.Context, id string) (*aggregate.FeedItem, error) {
	return m.items[id], nil
}

func (m *mockFeedItemRepo) GetByIDs(ctx context.Context, ids []string) ([]*aggregate.FeedItem, error) {
	var res []*aggregate.FeedItem
	for _, id := range ids {
		if it, ok := m.items[id]; ok {
			res = append(res, it)
		}
	}
	return res, nil
}

func (m *mockFeedItemRepo) GetTrendingCandidateIDs(ctx context.Context, limit, hours int) ([]string, error) {
	ids := make([]string, 0, len(m.items))
	for id := range m.items {
		ids = append(ids, id)
	}
	return ids, nil
}

func (m *mockFeedItemRepo) GetPublicFeedItems(ctx context.Context, limit int, cursor string) ([]*aggregate.FeedItem, string, error) {
	res := make([]*aggregate.FeedItem, 0, len(m.items))
	for _, it := range m.items {
		res = append(res, it)
	}
	return res, "", nil
}

func (m *mockFeedItemRepo) Delete(ctx context.Context, id, userID string) error {
	delete(m.items, id)
	return nil
}

func (m *mockFeedItemRepo) GetByUserID(ctx context.Context, userID string, visibilities []vo.Visibility, limit int, cursor string) ([]*aggregate.FeedItem, string, error) {
	return nil, "", nil
}

func (m *mockFeedItemRepo) GetByAuthorIDs(ctx context.Context, viewerID string, authorIDs []string, limit int, cursor string) ([]*aggregate.FeedItem, string, error) {
	return nil, "", nil
}

func (m *mockFeedItemRepo) CountByUserID(ctx context.Context, userID string) (int32, error) {
	return int32(len(m.items)), nil
}

func (m *mockFeedItemRepo) UpdateReactionCount(ctx context.Context, id string, delta int) error {
	if item, ok := m.items[id]; ok {
		if delta > 0 {
			item.IncrementReaction()
		} else {
			item.DecrementReaction()
		}
	}
	return nil
}

func (m *mockFeedItemRepo) UpdateCommentCount(ctx context.Context, id string, delta int) error {
	if item, ok := m.items[id]; ok {
		if delta > 0 {
			for range delta {
				item.IncrementComment()
			}
		} else {
			for range -delta {
				item.DecrementComment()
			}
		}
	}
	return nil
}

func (m *mockFeedItemRepo) SearchPosts(ctx context.Context, filter repository.SearchPostsFilter) ([]*aggregate.FeedItem, string, int32, error) {
	return nil, "", 0, nil
}

type mockInteractionRepo struct {
	reactions map[string]*entity.Reaction
	comments  map[string]*entity.Comment
}

func (m *mockInteractionRepo) SaveReaction(ctx context.Context, reaction *entity.Reaction) error {
	key := reaction.UserID() + ":" + reaction.FeedItemID()
	m.reactions[key] = reaction
	return nil
}

func (m *mockInteractionRepo) DeleteReaction(ctx context.Context, userID, feedItemID string) error {
	key := userID + ":" + feedItemID
	delete(m.reactions, key)
	return nil
}

func (m *mockInteractionRepo) GetReaction(ctx context.Context, userID, feedItemID string) (*entity.Reaction, error) {
	key := userID + ":" + feedItemID
	return m.reactions[key], nil
}

func (m *mockInteractionRepo) GetReactionsByFeedItem(ctx context.Context, feedItemID string) ([]*entity.Reaction, error) {
	return nil, nil
}

func (m *mockInteractionRepo) GetUserReactions(ctx context.Context, userID string, feedItemIDs []string) (map[string]*entity.Reaction, error) {
	res := make(map[string]*entity.Reaction)
	for _, id := range feedItemIDs {
		key := userID + ":" + id
		if r, ok := m.reactions[key]; ok {
			res[id] = r
		}
	}
	return res, nil
}

func (m *mockInteractionRepo) AddComment(ctx context.Context, comment *entity.Comment) error {
	m.comments[comment.ID()] = comment
	return nil
}

func (m *mockInteractionRepo) GetCommentByID(ctx context.Context, id string) (*entity.Comment, error) {
	return m.comments[id], nil
}

func (m *mockInteractionRepo) DeleteComment(ctx context.Context, id, userID string) (int, error) {
	root, ok := m.comments[id]
	if !ok || root.UserID() != userID {
		return 0, nil
	}

	toDelete := map[string]struct{}{id: {}}
	for {
		added := false
		for cid, c := range m.comments {
			if _, exists := toDelete[cid]; exists {
				continue
			}
			if c.ParentID() != nil {
				if _, parentMarked := toDelete[*c.ParentID()]; parentMarked {
					toDelete[cid] = struct{}{}
					added = true
				}
			}
		}
		if !added {
			break
		}
	}

	for cid := range toDelete {
		delete(m.comments, cid)
	}
	return len(toDelete), nil
}

func (m *mockInteractionRepo) ListComments(ctx context.Context, feedItemID string, limit int, cursor string) ([]*entity.Comment, string, int32, error) {
	return nil, "", 0, nil
}
