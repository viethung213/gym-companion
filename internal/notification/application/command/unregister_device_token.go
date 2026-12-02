package command

import (
	"context"
	"fmt"
	"strings"

	"github.com/viethung213/gym-companion/internal/notification/domain/derror"
	"github.com/viethung213/gym-companion/internal/notification/domain/repository"
)

type UnregisterDeviceTokenCommand struct {
	UserID      string
	DeviceToken string
}

type UnregisterDeviceTokenHandler struct{ devices repository.DeviceRepository }

func NewUnregisterDeviceTokenHandler(devices repository.DeviceRepository) *UnregisterDeviceTokenHandler {
	return &UnregisterDeviceTokenHandler{devices: devices}
}

func (h *UnregisterDeviceTokenHandler) Handle(ctx context.Context, cmd UnregisterDeviceTokenCommand) error {
	if strings.TrimSpace(cmd.UserID) == "" {
		return derror.ErrEmptyUserID
	}
	if strings.TrimSpace(cmd.DeviceToken) == "" {
		return derror.ErrEmptyDeviceToken
	}
	devices, err := h.devices.GetActiveDevicesByUserID(ctx, cmd.UserID)
	if err != nil {
		return fmt.Errorf("load owned push devices: %w", err)
	}
	for _, device := range devices {
		if device.UserID() != cmd.UserID || device.DeviceToken() != cmd.DeviceToken {
			continue
		}
		device.Deactivate()
		if err := h.devices.Save(ctx, device); err != nil {
			return fmt.Errorf("unregister owned push device: %w", err)
		}
	}
	return nil
}
