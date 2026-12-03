package grpc_test

import (
	"context"
	"testing"

	notificationv1message "github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/notification/v1/message"
	"github.com/viethung213/gym-companion/internal/notification/application/command"
	"github.com/viethung213/gym-companion/internal/notification/application/port"
	"github.com/viethung213/gym-companion/internal/notification/application/query"
	"github.com/viethung213/gym-companion/internal/notification/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/notification/domain/derror"
	"github.com/viethung213/gym-companion/internal/notification/transport/grpc"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
)

type mockDeviceRepo struct {
	devices []string
	userIDs []string
}

func (m *mockDeviceRepo) Save(ctx context.Context, device *aggregate.Device) error {
	m.devices = append(m.devices, device.DeviceToken())
	m.userIDs = append(m.userIDs, device.UserID())
	return nil
}

func (m *mockDeviceRepo) GetActiveDevicesByUserID(ctx context.Context, userID string) ([]*aggregate.Device, error) {
	return nil, nil
}

func (m *mockDeviceRepo) GetActiveDevicesByUserIDs(ctx context.Context, userIDs []string) ([]*aggregate.Device, error) {
	return nil, nil
}

func (m *mockDeviceRepo) DeactivateTokens(ctx context.Context, tokens []string) error {
	return nil
}

type mockNotificationRepo struct {
	items []*aggregate.InAppNotification
}

func (m *mockNotificationRepo) Save(ctx context.Context, item *aggregate.InAppNotification) error {
	m.items = append(m.items, item)
	return nil
}

func (m *mockNotificationRepo) BatchSave(ctx context.Context, items []*aggregate.InAppNotification) error {
	m.items = append(m.items, items...)
	return nil
}

func (m *mockNotificationRepo) SaveSystemAnnouncement(ctx context.Context, announcement *aggregate.SystemAnnouncement) error {
	return nil
}

func (m *mockNotificationRepo) MarkAnnouncementAsRead(ctx context.Context, announcementID, userID string) error {
	return nil
}

func (m *mockNotificationRepo) ListByUserID(ctx context.Context, userID string, limit, offset int32) ([]*aggregate.InAppNotification, int32, error) {
	return m.items, int32(len(m.items)), nil
}

func (m *mockNotificationRepo) MarkAsRead(ctx context.Context, userID, notificationID string) error {
	return nil
}

func (m *mockNotificationRepo) MarkAllAsRead(ctx context.Context, userID string) error {
	return nil
}

func (m *mockNotificationRepo) FindByUserAndEventID(ctx context.Context, userID, eventID string) (*aggregate.InAppNotification, error) {
	for _, it := range m.items {
		if it.UserID() == userID && it.EventID() == eventID {
			return it, nil
		}
	}
	return nil, nil
}

type mockSettingRepo struct {
	settings map[string]*aggregate.Setting
}

func (m *mockSettingRepo) GetByUserID(ctx context.Context, userID string) (*aggregate.Setting, error) {
	s, exists := m.settings[userID]
	if !exists {
		return nil, derror.ErrSettingNotFound
	}
	return s, nil
}

func (m *mockSettingRepo) GetByUserIDs(ctx context.Context, userIDs []string) ([]*aggregate.Setting, error) {
	var list []*aggregate.Setting
	for _, uid := range userIDs {
		if s, exists := m.settings[uid]; exists {
			list = append(list, s)
		}
	}
	return list, nil
}

func (m *mockSettingRepo) Save(ctx context.Context, setting *aggregate.Setting) error {
	m.settings[setting.UserID()] = setting
	return nil
}

type mockPushProvider struct{}

func (m *mockPushProvider) SendPush(ctx context.Context, tokens []string, title, body string, data map[string]string) (*port.PushResponse, error) {
	return &port.PushResponse{SuccessCount: len(tokens)}, nil
}

func (m *mockPushProvider) SendPushToTopic(ctx context.Context, topic string, title, body string, data map[string]string) error {
	return nil
}

func (m *mockPushProvider) SubscribeToTopic(ctx context.Context, tokens []string, topic string) error {
	return nil
}

func (m *mockPushProvider) UnsubscribeFromTopic(ctx context.Context, tokens []string, topic string) error {
	return nil
}

type mockTxManager struct{}

func (m *mockTxManager) ExecTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

func (m *mockTxManager) WithTransaction(ctx context.Context, fn func(txCtx context.Context) error) error {
	return fn(ctx)
}

func TestGRPCHandlerAndConnectAdapter(t *testing.T) {
	t.Parallel()

	devRepo := &mockDeviceRepo{}
	initNotif, _ := aggregate.NewInAppNotification("notif-1", "usr-grpc-1", "Test Title", "Test Body", nil)
	notifRepo := &mockNotificationRepo{items: []*aggregate.InAppNotification{initNotif}}
	settingRepo := &mockSettingRepo{settings: make(map[string]*aggregate.Setting)}
	provider := &mockPushProvider{}

	regDeviceH := command.NewRegisterDeviceTokenHandler(devRepo, provider)
	updateSetH := command.NewUpdateNotificationSettingsHandler(settingRepo)
	markReadH := command.NewMarkNotificationAsReadHandler(notifRepo)

	getSetH := query.NewGetNotificationSettingsHandler(settingRepo)
	listNotifH := query.NewListNotificationsHandler(notifRepo)

	grpcHandler := grpc.NewGRPCHandler(
		regDeviceH,
		command.NewUnregisterDeviceTokenHandler(devRepo),
		updateSetH,
		markReadH,
		getSetH,
		listNotifH,
	)

	connectHandler := grpc.NewConnectNotificationHandler(grpcHandler)

	ctx := context.Background()
	authCtx := context.WithValue(ctx, middleware.UserIDKey, "usr-grpc-1")

	t.Run("UnregisterDeviceToken requires authentication", func(t *testing.T) {
		if _, err := grpcHandler.UnregisterDeviceToken(ctx, &notificationv1message.UnregisterDeviceTokenRequest{DeviceToken: "token"}); err == nil {
			t.Fatal("unregister accepted an unauthenticated caller")
		}
	})

	t.Run("RegisterDeviceToken unauthenticated fails", func(t *testing.T) {
		req := &notificationv1message.RegisterDeviceTokenRequest{
			DeviceToken: "token-grpc-1",
			DeviceType:  "IOS",
		}

		_, err := grpcHandler.RegisterDeviceToken(ctx, req)
		if err == nil {
			t.Fatalf("expected unauthenticated error, got nil")
		}

		_, err = connectHandler.RegisterDeviceToken(ctx, req)
		if err == nil {
			t.Fatalf("expected Connect unauthenticated error, got nil")
		}
	})

	t.Run("RegisterDeviceToken authenticated succeeds using token user_id", func(t *testing.T) {
		req := &notificationv1message.RegisterDeviceTokenRequest{
			DeviceToken: "token-grpc-1",
			DeviceType:  "IOS",
		}

		res, err := grpcHandler.RegisterDeviceToken(authCtx, req)
		if err != nil {
			t.Fatalf("gRPC RegisterDeviceToken error: %v", err)
		}
		if !res.GetSuccess() {
			t.Errorf("got success = false, want true")
		}

		connRes, err := connectHandler.RegisterDeviceToken(authCtx, req)
		if err != nil {
			t.Fatalf("Connect RegisterDeviceToken error: %v", err)
		}
		if !connRes.GetSuccess() {
			t.Errorf("got Connect success = false, want true")
		}

		// Verify user_id was retrieved from token context ("usr-grpc-1"), not from request body
		if len(devRepo.userIDs) == 0 || devRepo.userIDs[len(devRepo.userIDs)-1] != "usr-grpc-1" {
			t.Errorf("expected device saved with user_id 'usr-grpc-1' from context, got: %v", devRepo.userIDs)
		}
	})

	t.Run("Get & Update Notification Settings gRPC & Connect", func(t *testing.T) {
		setCtx := context.WithValue(ctx, middleware.UserIDKey, "usr-set-1")
		getReq := &notificationv1message.GetNotificationSettingsRequest{}
		getRes, err := grpcHandler.GetNotificationSettings(setCtx, getReq)
		if err != nil {
			t.Fatalf("gRPC GetNotificationSettings error: %v", err)
		}
		if !getRes.GetEnablePush() {
			t.Errorf("got default EnablePush = false, want true")
		}

		upReq := &notificationv1message.UpdateNotificationSettingsRequest{
			EnablePush:      false,
			EnableEmail:     true,
			EnableSms:       false,
			QuietHoursStart: "22:00",
			QuietHoursEnd:   "07:00",
		}

		upRes, err := grpcHandler.UpdateNotificationSettings(setCtx, upReq)
		if err != nil {
			t.Fatalf("gRPC UpdateNotificationSettings error: %v", err)
		}
		if !upRes.GetSuccess() {
			t.Errorf("got Update success = false, want true")
		}

		connGetRes, err := connectHandler.GetNotificationSettings(setCtx, getReq)
		if err != nil {
			t.Fatalf("Connect GetNotificationSettings error: %v", err)
		}
		if connGetRes.GetEnablePush() {
			t.Errorf("after update, got EnablePush = true, want false")
		}
	})

	t.Run("ListNotifications & MarkNotificationAsRead gRPC & Connect", func(t *testing.T) {
		listReq := &notificationv1message.ListNotificationsRequest{
			Limit:  10,
			Offset: 0,
		}

		listRes, err := grpcHandler.ListNotifications(authCtx, listReq)
		if err != nil {
			t.Fatalf("gRPC ListNotifications error: %v", err)
		}
		if listRes.GetTotalCount() < 1 {
			t.Errorf("got TotalCount = %d, want >= 1", listRes.GetTotalCount())
		}

		markReq := &notificationv1message.MarkNotificationAsReadRequest{
			NotificationId: "all",
		}

		markRes, err := grpcHandler.MarkNotificationAsRead(authCtx, markReq)
		if err != nil {
			t.Fatalf("gRPC MarkNotificationAsRead error: %v", err)
		}
		if !markRes.GetSuccess() {
			t.Errorf("got Mark success = false, want true")
		}

		connListRes, err := connectHandler.ListNotifications(authCtx, listReq)
		if err != nil {
			t.Fatalf("Connect ListNotifications error: %v", err)
		}
		if connListRes.GetTotalCount() < 1 {
			t.Errorf("got Connect TotalCount = %d, want >= 1", connListRes.GetTotalCount())
		}
	})

	t.Run("Unauthenticated requests fail when gateway header missing", func(t *testing.T) {
		if _, err := grpcHandler.GetNotificationSettings(ctx, &notificationv1message.GetNotificationSettingsRequest{}); err == nil {
			t.Errorf("expected error for unauthenticated GetNotificationSettings")
		}
		if _, err := grpcHandler.UpdateNotificationSettings(ctx, &notificationv1message.UpdateNotificationSettingsRequest{}); err == nil {
			t.Errorf("expected error for unauthenticated UpdateNotificationSettings")
		}
		if _, err := grpcHandler.ListNotifications(ctx, &notificationv1message.ListNotificationsRequest{}); err == nil {
			t.Errorf("expected error for unauthenticated ListNotifications")
		}
		if _, err := grpcHandler.MarkNotificationAsRead(ctx, &notificationv1message.MarkNotificationAsReadRequest{}); err == nil {
			t.Errorf("expected error for unauthenticated MarkNotificationAsRead")
		}
	})
}
