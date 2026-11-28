//go:build integration

package integration

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/profile/application/command"
	"github.com/viethung213/gym-companion/internal/profile/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/profile/domain/vo"
	profileEvent "github.com/viethung213/gym-companion/internal/profile/infrastructure/event"
	infraPostgres "github.com/viethung213/gym-companion/internal/profile/infrastructure/persistence"
)

func TestReplaceWorkoutSlot_PersistsSlotsAndOneProfileUpdated(t *testing.T) {
	db := getTestDB(t)
	truncateTables(db)
	defer truncateTables(db)

	repo := infraPostgres.NewPostgresUserProfileRepository(db)
	outboxRepo := infraPostgres.NewGormOutboxRepository(db)
	ctx := context.Background()

	userID := uuid.NewString()
	bio, err := vo.NewBiologicalMetricsWithDOB(70, 175, time.Date(1995, 1, 1, 0, 0, 0, 0, time.UTC), "MALE")
	if err != nil {
		t.Fatal(err)
	}
	profile, err := aggregate.NewUserProfile(userID, bio, "INTERMEDIATE", []string{"BUILD_MUSCLE"},
		[]string{"wed:17:30-19:00", "fri:17:30-18:30"}, []vo.Equipment{vo.EquipmentBarbell},
		[]vo.MuscleGroup{vo.MuscleGroupChest}, "FRIENDLY", 72, 15, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, profile); err != nil {
		t.Fatal(err)
	}

	h := command.NewReplaceWorkoutSlotHandler(repo, profileEvent.NewOutboxWriter(outboxRepo),
		infraPostgres.NewSQLTransactionManager(db))
	err = h.Handle(ctx, command.ReplaceWorkoutSlotCommand{
		UserID: userID, FromSlot: "wed:17:30-19:00", ToSlot: "thu:17:30-19:00",
	})
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}

	fetched, err := repo.FindByUserID(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := fetched.PreferredWorkoutTimes(), []string{"thu:17:30-19:00", "fri:17:30-18:30"}; !slices.Equal(got, want) {
		t.Errorf("slots %v, want %v", got, want)
	}
	records, err := outboxRepo.FetchUnpublished(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].EventType != "contracts.supporting.profile.v1.event.ProfileUpdated" {
		t.Fatalf("outbox %d rows, want one ProfileUpdated", len(records))
	}
	if records[0].PartitionKey != userID {
		t.Errorf("partition key %q, want %s", records[0].PartitionKey, userID)
	}
}
