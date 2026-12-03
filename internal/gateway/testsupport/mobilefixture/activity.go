package mobilefixture

import (
	"context"
	"strconv"
	"sync"
	"time"

	notificationmessage "github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/notification/v1/message"
	gamificationmessage "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/gamification/v1/message"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Synthetic inbox/settings belong only to the loopback UI fixture.
type activityFixture struct {
	mu       sync.Mutex
	read     map[string]bool
	allRead  bool
	settings *notificationmessage.GetNotificationSettingsResponse
}

func (h *handler) ListNotifications(
	ctx context.Context, request *notificationmessage.ListNotificationsRequest,
) (*notificationmessage.ListNotificationsResponse, error) {
	if err := h.authorized(ctx); err != nil {
		return nil, err
	}
	h.activity.mu.Lock()
	defer h.activity.mu.Unlock()
	const total = 23
	limit, offset := request.GetLimit(), request.GetOffset()
	if limit <= 0 || limit > 20 {
		limit = 20
	}
	if offset < 0 {
		return nil, status.Error(codes.InvalidArgument, "negative fixture offset")
	}
	items := make([]*notificationmessage.NotificationItem, 0, limit)
	for index := offset; index < total && index-offset < limit; index++ {
		id := "native-notification-" + strconv.Itoa(int(index+1))
		item := &notificationmessage.NotificationItem{NotificationId: id,
			Title: "Coach update " + strconv.Itoa(int(index+1)), Body: "A synthetic native UI message, not a real coaching update.",
			IsRead: h.activity.allRead || h.activity.read[id], CreatedAt: "2026-12-01T10:00:00Z"}
		switch index {
		case 0:
			item.Title = "Your training plan is ready"
			item.Data = map[string]string{"url": "/roadmap"}
		case 1:
			item.Title = "Your coach has a check-in"
			item.Data = map[string]string{"url": "/home", "checkInId": "fixture-check-in"}
		case 2:
			item.Title = "Message without a mobile link"
			item.Data = map[string]string{"url": "https://example.invalid/unsupported"}
		}
		items = append(items, item)
	}
	return &notificationmessage.ListNotificationsResponse{Notifications: items, TotalCount: total}, nil
}

func (h *handler) MarkNotificationAsRead(
	ctx context.Context, request *notificationmessage.MarkNotificationAsReadRequest,
) (*notificationmessage.MarkNotificationAsReadResponse, error) {
	if err := h.authorized(ctx); err != nil {
		return nil, err
	}
	h.activity.mu.Lock()
	defer h.activity.mu.Unlock()
	if request.GetNotificationId() == "" || request.GetNotificationId() == "all" {
		h.activity.allRead = true
	} else {
		if h.activity.read == nil {
			h.activity.read = make(map[string]bool)
		}
		h.activity.read[request.GetNotificationId()] = true
	}
	return &notificationmessage.MarkNotificationAsReadResponse{Success: true}, nil
}

func (h *handler) GetNotificationSettings(
	ctx context.Context, _ *notificationmessage.GetNotificationSettingsRequest,
) (*notificationmessage.GetNotificationSettingsResponse, error) {
	if err := h.authorized(ctx); err != nil {
		return nil, err
	}
	h.activity.mu.Lock()
	defer h.activity.mu.Unlock()
	if h.activity.settings == nil {
		return &notificationmessage.GetNotificationSettingsResponse{UserId: userID, EnablePush: true, QuietHoursStart: "22:00", QuietHoursEnd: "07:00"}, nil
	}
	return proto.CloneOf(h.activity.settings), nil
}

func (h *handler) UpdateNotificationSettings(
	ctx context.Context, request *notificationmessage.UpdateNotificationSettingsRequest,
) (*notificationmessage.UpdateNotificationSettingsResponse, error) {
	if err := h.authorized(ctx); err != nil {
		return nil, err
	}
	h.activity.mu.Lock()
	defer h.activity.mu.Unlock()
	h.activity.settings = &notificationmessage.GetNotificationSettingsResponse{UserId: userID,
		EnablePush: request.GetEnablePush(), EnableEmail: request.GetEnableEmail(), EnableSms: request.GetEnableSms(),
		QuietHoursStart: request.GetQuietHoursStart(), QuietHoursEnd: request.GetQuietHoursEnd()}
	return &notificationmessage.UpdateNotificationSettingsResponse{Success: true}, nil
}

func (h *handler) GetMyXp(ctx context.Context, _ *gamificationmessage.GetMyXpRequest) (*gamificationmessage.GetMyXpResponse, error) {
	if err := h.authorized(ctx); err != nil {
		return nil, err
	}
	return &gamificationmessage.GetMyXpResponse{XpSummary: &gamificationmessage.UserXpSummary{UserId: userID, Xp: 438, Level: 4, XpToNextLevel: 62}}, nil
}

func (h *handler) GetStreak(ctx context.Context, _ *gamificationmessage.GetStreakRequest) (*gamificationmessage.GetStreakResponse, error) {
	if err := h.authorized(ctx); err != nil {
		return nil, err
	}
	return &gamificationmessage.GetStreakResponse{StreakSummary: &gamificationmessage.StreakSummary{
		UserId: userID, CurrentStreak: 3, LongestStreak: 7, IsActiveToday: true,
	}}, nil
}

func (h *handler) GetWallet(ctx context.Context, _ *gamificationmessage.GetWalletRequest) (*gamificationmessage.GetWalletResponse, error) {
	if err := h.authorized(ctx); err != nil {
		return nil, err
	}
	return &gamificationmessage.GetWalletResponse{UserId: userID, Balance: 9007199254740993}, nil
}

func (h *handler) GetMyBadges(ctx context.Context, _ *gamificationmessage.GetMyBadgesRequest) (*gamificationmessage.GetMyBadgesResponse, error) {
	if err := h.authorized(ctx); err != nil {
		return nil, err
	}
	return &gamificationmessage.GetMyBadgesResponse{TotalAvailable: 2, TotalUnlocked: 1, Badges: []*gamificationmessage.BadgeItem{
		{BadgeCode: "FIRST_WORKOUT", Name: "First workout", Description: "Complete your first workout.", Category: "WORKOUT", IsUnlocked: true,
			UnlockedAt: timestamppb.New(time.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC))},
		{BadgeCode: "STREAK_7", Name: "Seven active days", Description: "Build your rhythm with seven active days in a row.", Category: "STREAK"},
	}}, nil
}

func (h *handler) GetGlobalLeaderboard(
	ctx context.Context, _ *gamificationmessage.GetGlobalLeaderboardRequest,
) (*gamificationmessage.GetGlobalLeaderboardResponse, error) {
	if err := h.authorized(ctx); err != nil {
		return nil, err
	}
	return &gamificationmessage.GetGlobalLeaderboardResponse{TopEntries: []*gamificationmessage.LeaderboardEntry{
		{Rank: 1, UserId: "fixture-leader", DisplayName: "Fixture athlete", Xp: 900, Level: 5},
		{Rank: 2, UserId: "fixture-second", DisplayName: "Another fixture athlete", Xp: 700, Level: 4},
	}, MyStanding: &gamificationmessage.LeaderboardEntry{Rank: 53, UserId: userID, DisplayName: "Mobile fixture", Xp: 438, Level: 4}}, nil
}
