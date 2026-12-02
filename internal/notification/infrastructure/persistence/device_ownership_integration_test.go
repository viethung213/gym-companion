//go:build integration

package persistence_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/notification/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/notification/domain/vo"
	"github.com/viethung213/gym-companion/internal/notification/infrastructure/persistence"
	"github.com/viethung213/gym-companion/internal/shared/database"
)

func TestDeviceTokenOwnershipConcurrentPostgres(t *testing.T) {
	sqlDB, err := database.GetRegistry().GetPool("notification")
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.OpenGorm(sqlDB, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	repo := persistence.NewDeviceRepository(db)
	token := "owned-installation-" + uuid.NewString()
	t.Cleanup(func() {
		if err := db.Where("device_token = ?", token).Delete(&persistence.DeviceModel{}).Error; err != nil {
			t.Error(err)
		}
	})
	a, err := aggregate.NewDevice(uuid.NewString(), uuid.NewString(), token, vo.DeviceTypeAndroid)
	if err != nil {
		t.Fatal(err)
	}
	b, err := aggregate.NewDevice(uuid.NewString(), uuid.NewString(), token, vo.DeviceTypeAndroid)
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error)
	for _, device := range []*aggregate.Device{a, b} {
		go func(device *aggregate.Device) { <-start; results <- repo.Save(ctx, device) }(device)
	}
	close(start)
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	devices, err := repo.GetActiveDevicesByUserIDs(ctx, []string{a.UserID(), b.UserID()})
	if err != nil || len(devices) != 1 {
		t.Fatalf("expected exactly one active owner, got %d, err=%v", len(devices), err)
	}
	previous := a
	if devices[0].UserID() == a.UserID() {
		previous = b
	}
	previous.Deactivate()
	if err := repo.Save(ctx, previous); err != nil {
		t.Fatal(err)
	}
	stillActive, err := repo.GetActiveDevicesByUserIDs(ctx, []string{a.UserID(), b.UserID()})
	if err != nil || len(stillActive) != 1 || stillActive[0].UserID() != devices[0].UserID() {
		t.Fatalf("previous logout changed the new owner: %v", err)
	}
}
