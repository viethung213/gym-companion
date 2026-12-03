package command_test

import (
	"context"
	"errors"
	"testing"

	"github.com/viethung213/gym-companion/internal/notification/application/command"
	"github.com/viethung213/gym-companion/internal/notification/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/notification/domain/derror"
	"github.com/viethung213/gym-companion/internal/notification/domain/vo"
)

func TestUnregisterDeviceTokenHandler(t *testing.T) {
	t.Parallel()
	mine, err := aggregate.NewDevice("a", "alice", "shared-token", vo.DeviceTypeAndroid)
	if err != nil {
		t.Fatal(err)
	}
	other, err := aggregate.NewDevice("b", "bob", "other-token", vo.DeviceTypeAndroid)
	if err != nil {
		t.Fatal(err)
	}
	repo := &mockDeviceRepo{devices: []*aggregate.Device{mine, other}}
	handler := command.NewUnregisterDeviceTokenHandler(repo)
	if err := handler.Handle(context.Background(), command.UnregisterDeviceTokenCommand{UserID: "alice", DeviceToken: "other-token"}); err != nil {
		t.Fatal(err)
	}
	if !other.IsActive() {
		t.Fatal("another account's device was deactivated")
	}
	if err := handler.Handle(context.Background(), command.UnregisterDeviceTokenCommand{UserID: "alice", DeviceToken: "shared-token"}); err != nil {
		t.Fatal(err)
	}
	if mine.IsActive() || !other.IsActive() {
		t.Fatal("incorrect device ownership after unregister")
	}
	if err := handler.Handle(context.Background(), command.UnregisterDeviceTokenCommand{UserID: "alice", DeviceToken: "shared-token"}); err != nil {
		t.Fatalf("idempotent retry: %v", err)
	}
	if err := handler.Handle(context.Background(), command.UnregisterDeviceTokenCommand{DeviceToken: "shared-token"}); !errors.Is(err, derror.ErrEmptyUserID) {
		t.Fatalf("missing identity: %v", err)
	}
	if err := handler.Handle(context.Background(), command.UnregisterDeviceTokenCommand{UserID: "alice"}); !errors.Is(err, derror.ErrEmptyDeviceToken) {
		t.Fatalf("missing token: %v", err)
	}
}
