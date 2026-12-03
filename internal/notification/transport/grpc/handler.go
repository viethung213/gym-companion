package grpc

import (
	"context"
	"errors"

	notificationv1message "github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/notification/v1/message"
	notificationv1service "github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/notification/v1/service"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/notification/v1/service/notificationv1serviceconnect"
	"github.com/viethung213/gym-companion/internal/notification/application/command"
	"github.com/viethung213/gym-companion/internal/notification/application/query"
	"github.com/viethung213/gym-companion/internal/notification/domain/derror"
	"github.com/viethung213/gym-companion/internal/notification/domain/vo"
	"github.com/viethung213/gym-companion/internal/shared/i18n"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var _ notificationv1service.NotificationServiceServer = (*GRPCHandler)(nil)

//nolint:revive // GRPCHandler name is consistent across bounded contexts
type GRPCHandler struct {
	notificationv1service.UnimplementedNotificationServiceServer
	registerDeviceHandler   *command.RegisterDeviceTokenHandler
	unregisterDeviceHandler *command.UnregisterDeviceTokenHandler
	updateSettingsHandler   *command.UpdateNotificationSettingsHandler
	markAsReadHandler       *command.MarkNotificationAsReadHandler
	getSettingsHandler      *query.GetNotificationSettingsHandler
	listNotifsHandler       *query.ListNotificationsHandler
}

func NewGRPCHandler(
	registerDeviceHandler *command.RegisterDeviceTokenHandler,
	unregisterDeviceHandler *command.UnregisterDeviceTokenHandler,
	updateSettingsHandler *command.UpdateNotificationSettingsHandler,
	markAsReadHandler *command.MarkNotificationAsReadHandler,
	getSettingsHandler *query.GetNotificationSettingsHandler,
	listNotifsHandler *query.ListNotificationsHandler,
) *GRPCHandler {
	return &GRPCHandler{
		registerDeviceHandler:   registerDeviceHandler,
		unregisterDeviceHandler: unregisterDeviceHandler,
		updateSettingsHandler:   updateSettingsHandler,
		markAsReadHandler:       markAsReadHandler,
		getSettingsHandler:      getSettingsHandler,
		listNotifsHandler:       listNotifsHandler,
	}
}

func toGRPCError(err error) error {
	if err == nil {
		return nil
	}

	switch {
	case errors.Is(err, derror.ErrEmptyUserID),
		errors.Is(err, derror.ErrEmptyDeviceToken),
		errors.Is(err, derror.ErrEmptyTitle),
		errors.Is(err, derror.ErrInvalidTimeFormat):
		return status.Error(codes.InvalidArgument, err.Error())

	case errors.Is(err, derror.ErrDeviceNotFound),
		errors.Is(err, derror.ErrSettingNotFound),
		errors.Is(err, derror.ErrNotificationNotFound):
		return status.Error(codes.NotFound, err.Error())

	default:
		return status.Error(codes.Internal, err.Error())
	}
}

func (h *GRPCHandler) RegisterDeviceToken(
	ctx context.Context,
	req *notificationv1message.RegisterDeviceTokenRequest,
) (*notificationv1message.RegisterDeviceTokenResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}

	err = h.registerDeviceHandler.Handle(ctx, command.RegisterDeviceTokenCommand{
		UserID:      actor.UserID,
		DeviceToken: req.GetDeviceToken(),
		DeviceType:  req.GetDeviceType(),
	})
	if err != nil {
		return nil, toGRPCError(err)
	}

	return &notificationv1message.RegisterDeviceTokenResponse{
		Success: true,
		Message: "Device token registered successfully",
	}, nil
}

func (h *GRPCHandler) UnregisterDeviceToken(
	ctx context.Context,
	req *notificationv1message.UnregisterDeviceTokenRequest,
) (*notificationv1message.UnregisterDeviceTokenResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	if err := h.unregisterDeviceHandler.Handle(ctx, command.UnregisterDeviceTokenCommand{UserID: actor.UserID, DeviceToken: req.GetDeviceToken()}); err != nil {
		return nil, toGRPCError(err)
	}
	return &notificationv1message.UnregisterDeviceTokenResponse{Success: true}, nil
}

func (h *GRPCHandler) GetNotificationSettings(
	ctx context.Context,
	_ *notificationv1message.GetNotificationSettingsRequest,
) (*notificationv1message.GetNotificationSettingsResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}

	setting, err := h.getSettingsHandler.Handle(ctx, query.GetNotificationSettingsQuery{
		UserID: actor.UserID,
	})
	if err != nil {
		return nil, toGRPCError(err)
	}

	return &notificationv1message.GetNotificationSettingsResponse{
		UserId:          setting.UserID(),
		EnablePush:      setting.EnablePush(),
		EnableEmail:     setting.EnableEmail(),
		EnableSms:       setting.EnableSMS(),
		QuietHoursStart: setting.QuietHoursStart(),
		QuietHoursEnd:   setting.QuietHoursEnd(),
		PreferredLocale: setting.PreferredLocale(),
	}, nil
}

func (h *GRPCHandler) UpdateNotificationSettings(
	ctx context.Context,
	req *notificationv1message.UpdateNotificationSettingsRequest,
) (*notificationv1message.UpdateNotificationSettingsResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}

	err = h.updateSettingsHandler.Handle(ctx, command.UpdateNotificationSettingsCommand{
		UserID:          actor.UserID,
		EnablePush:      req.GetEnablePush(),
		EnableEmail:     req.GetEnableEmail(),
		EnableSMS:       req.GetEnableSms(),
		QuietHoursStart: req.GetQuietHoursStart(),
		QuietHoursEnd:   req.GetQuietHoursEnd(),
		PreferredLocale: req.GetPreferredLocale(),
	})
	if err != nil {
		return nil, toGRPCError(err)
	}

	return &notificationv1message.UpdateNotificationSettingsResponse{
		Success: true,
		Message: "Notification settings updated successfully",
	}, nil
}

func (h *GRPCHandler) ListNotifications(
	ctx context.Context,
	req *notificationv1message.ListNotificationsRequest,
) (*notificationv1message.ListNotificationsResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}

	result, err := h.listNotifsHandler.Handle(ctx, query.ListNotificationsQuery{
		UserID: actor.UserID,
		Limit:  req.GetLimit(),
		Offset: req.GetOffset(),
	})
	if err != nil {
		return nil, toGRPCError(err)
	}

	locale := i18n.FromContext(ctx).String()
	pbItems := make([]*notificationv1message.NotificationItem, 0, len(result.Items))
	for _, item := range result.Items {
		title, body := item.Title(), item.Body()
		tplKey := item.TemplateKey()
		data := item.Data()
		if tplKey == "" {
			tplKey = data["templateKey"]
		}
		if tplKey != "" {
			if renderedTitle, renderedBody, ok := vo.RenderTemplate(tplKey, locale, data); ok {
				title = renderedTitle
				body = renderedBody
			}
		}
		pbItems = append(pbItems, &notificationv1message.NotificationItem{
			NotificationId: item.ID(),
			Title:          title,
			Body:           body,
			Data:           data,
			IsRead:         item.IsRead(),
			CreatedAt:      item.CreatedAt().Format("2006-01-02T15:04:05Z07:00"),
			TemplateKey:    tplKey,
		})
	}

	return &notificationv1message.ListNotificationsResponse{
		Notifications: pbItems,
		TotalCount:    result.TotalCount,
	}, nil
}

func (h *GRPCHandler) MarkNotificationAsRead(
	ctx context.Context,
	req *notificationv1message.MarkNotificationAsReadRequest,
) (*notificationv1message.MarkNotificationAsReadResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}

	err = h.markAsReadHandler.Handle(ctx, command.MarkNotificationAsReadCommand{
		UserID:         actor.UserID,
		NotificationID: req.GetNotificationId(),
	})
	if err != nil {
		return nil, toGRPCError(err)
	}

	return &notificationv1message.MarkNotificationAsReadResponse{
		Success: true,
		Message: "Notification marked as read successfully",
	}, nil
}

// --- ConnectRPC Adapter ---

type ConnectNotificationHandler struct {
	grpcHandler *GRPCHandler
}

var _ notificationv1serviceconnect.NotificationServiceHandler = (*ConnectNotificationHandler)(nil)

func NewConnectNotificationHandler(grpcHandler *GRPCHandler) notificationv1serviceconnect.NotificationServiceHandler {
	return &ConnectNotificationHandler{grpcHandler: grpcHandler}
}

func (c *ConnectNotificationHandler) RegisterDeviceToken(
	ctx context.Context,
	req *notificationv1message.RegisterDeviceTokenRequest,
) (*notificationv1message.RegisterDeviceTokenResponse, error) {
	res, err := c.grpcHandler.RegisterDeviceToken(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectNotificationHandler) GetNotificationSettings(
	ctx context.Context,
	req *notificationv1message.GetNotificationSettingsRequest,
) (*notificationv1message.GetNotificationSettingsResponse, error) {
	res, err := c.grpcHandler.GetNotificationSettings(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectNotificationHandler) UpdateNotificationSettings(
	ctx context.Context,
	req *notificationv1message.UpdateNotificationSettingsRequest,
) (*notificationv1message.UpdateNotificationSettingsResponse, error) {
	res, err := c.grpcHandler.UpdateNotificationSettings(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectNotificationHandler) ListNotifications(
	ctx context.Context,
	req *notificationv1message.ListNotificationsRequest,
) (*notificationv1message.ListNotificationsResponse, error) {
	res, err := c.grpcHandler.ListNotifications(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectNotificationHandler) MarkNotificationAsRead(
	ctx context.Context,
	req *notificationv1message.MarkNotificationAsReadRequest,
) (*notificationv1message.MarkNotificationAsReadResponse, error) {
	res, err := c.grpcHandler.MarkNotificationAsRead(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectNotificationHandler) UnregisterDeviceToken(
	ctx context.Context,
	req *notificationv1message.UnregisterDeviceTokenRequest,
) (*notificationv1message.UnregisterDeviceTokenResponse, error) {
	return c.grpcHandler.UnregisterDeviceToken(ctx, req)
}
