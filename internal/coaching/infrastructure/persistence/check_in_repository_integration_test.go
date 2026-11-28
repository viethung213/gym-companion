//go:build integration

package persistence_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/viethung213/gym-companion/internal/coaching/domain/checkin"
	"github.com/viethung213/gym-companion/internal/coaching/infrastructure/persistence"
	"gorm.io/gorm"
)

func newCheckIn(t *testing.T, db *gorm.DB, userID string, createdAt time.Time) *checkin.CheckIn {
	t.Helper()
	evidence := []time.Time{
		time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC),
	}
	c, err := checkin.NewMissedStreak(uuid.NewString(), userID, evidence, createdAt)
	require.NoError(t, err)
	t.Cleanup(func() { db.Exec("DELETE FROM coaching.check_ins WHERE user_id = ?", userID) })
	return c
}

func TestCheckInRepository_CreateAndFind(t *testing.T) {
	db := getCoachingTestDB(t)
	repo := persistence.NewCheckInRepository(db)
	ctx := context.Background()
	userID := uuid.NewString()
	now := time.Date(2026, 11, 25, 3, 0, 0, 0, time.UTC)

	c := newCheckIn(t, db, userID, now)
	require.NoError(t, repo.Create(ctx, c))

	got, err := repo.FindByID(ctx, c.Info().ID)
	require.NoError(t, err)
	want := c.Info()
	info := got.Info()
	assert.Equal(t, want.ID, info.ID)
	assert.Equal(t, userID, info.UserID)
	assert.Equal(t, want.Kind, info.Kind)
	assert.Equal(t, checkin.StatusPending, info.Status)
	assert.Equal(t, "", string(info.Choice))
	require.Len(t, info.Evidence, 3)
	for i := range want.Evidence {
		assert.True(t, want.Evidence[i].Equal(info.Evidence[i]), "evidence[%d]", i)
	}
	assert.True(t, want.CreatedAt.Equal(info.CreatedAt))
	assert.Nil(t, info.RespondedAt)

	responded := checkin.Rehydrate(&want)
	require.NoError(t, responded.Respond(checkin.ChoiceEaseNext7Days, nil, now))
	require.NoError(t, repo.Transition(ctx, responded))
	got, err = repo.FindByID(ctx, want.ID)
	require.NoError(t, err)
	info = got.Info()
	assert.Equal(t, checkin.StatusAccepted, info.Status)
	assert.Equal(t, checkin.ChoiceEaseNext7Days, info.Choice)
	require.NotNil(t, info.RespondedAt)
	assert.True(t, now.Equal(*info.RespondedAt))

	_, err = repo.FindByID(ctx, uuid.NewString())
	assert.ErrorIs(t, err, checkin.ErrNotFound)
}

func TestCheckInRepository_SecondPendingRejected(t *testing.T) {
	db := getCoachingTestDB(t)
	repo := persistence.NewCheckInRepository(db)
	ctx := context.Background()
	userID := uuid.NewString()
	now := time.Date(2026, 11, 25, 3, 0, 0, 0, time.UTC)

	require.NoError(t, repo.Create(ctx, newCheckIn(t, db, userID, now)))
	err := repo.Create(ctx, newCheckIn(t, db, userID, now.Add(time.Hour)))
	assert.ErrorIs(t, err, checkin.ErrOpenCheckInExists)
}

func TestCheckInRepository_PendingAfterDeclinedAllowed(t *testing.T) {
	db := getCoachingTestDB(t)
	repo := persistence.NewCheckInRepository(db)
	ctx := context.Background()
	userID := uuid.NewString()
	now := time.Date(2026, 11, 25, 3, 0, 0, 0, time.UTC)

	first := newCheckIn(t, db, userID, now)
	require.NoError(t, repo.Create(ctx, first))
	require.NoError(t, first.Respond(checkin.ChoiceKeep, nil, now))
	require.NoError(t, repo.Transition(ctx, first))

	second := newCheckIn(t, db, userID, now.Add(time.Hour))
	require.NoError(t, repo.Create(ctx, second))
	got, err := repo.FindPendingByUser(ctx, userID)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, second.Info().ID, got.Info().ID)
}

func TestCheckInRepository_LatestByKind(t *testing.T) {
	db := getCoachingTestDB(t)
	repo := persistence.NewCheckInRepository(db)
	ctx := context.Background()
	userID := uuid.NewString()
	now := time.Date(2026, 11, 25, 3, 0, 0, 0, time.UTC)

	older := newCheckIn(t, db, userID, now.Add(-48*time.Hour))
	oi := older.Info()
	oi.Status = checkin.StatusWithdrawn
	require.NoError(t, repo.Create(ctx, checkin.Rehydrate(&oi)))
	newer := newCheckIn(t, db, userID, now)
	require.NoError(t, repo.Create(ctx, newer))

	got, err := repo.LatestByKind(ctx, userID, checkin.KindMissedStreak)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, newer.Info().ID, got.Info().ID)
}

func TestCheckInRepository_FindPendingNone(t *testing.T) {
	db := getCoachingTestDB(t)
	repo := persistence.NewCheckInRepository(db)
	ctx := context.Background()
	userID := uuid.NewString()

	got, err := repo.FindPendingByUser(ctx, userID)
	require.NoError(t, err)
	assert.Nil(t, got)

	latest, err := repo.LatestByKind(ctx, userID, checkin.KindMissedStreak)
	require.NoError(t, err)
	assert.Nil(t, latest)
}

func TestCheckInRepository_TransitionOnlyFromPending(t *testing.T) {
	db := getCoachingTestDB(t)
	repo := persistence.NewCheckInRepository(db)
	ctx := context.Background()
	userID := uuid.NewString()
	now := time.Date(2026, 11, 25, 3, 0, 0, 0, time.UTC)

	c := newCheckIn(t, db, userID, now)
	require.NoError(t, repo.Create(ctx, c))
	stored := c.Info()

	// Two writers loaded the same PENDING row; the second one loses.
	accept := checkin.Rehydrate(&stored)
	decline := checkin.Rehydrate(&stored)
	require.NoError(t, accept.Respond(checkin.ChoiceEaseNext7Days, nil, now))
	require.NoError(t, decline.Respond(checkin.ChoiceKeep, nil, now))
	require.NoError(t, repo.Transition(ctx, accept))
	assert.ErrorIs(t, repo.Transition(ctx, decline), checkin.ErrNotPending)

	// A withdrawal computed from the stale PENDING copy loses too.
	withdraw := checkin.Rehydrate(&stored)
	require.NoError(t, withdraw.Withdraw())
	assert.ErrorIs(t, repo.Transition(ctx, withdraw), checkin.ErrNotPending)

	got, err := repo.FindByID(ctx, stored.ID)
	require.NoError(t, err)
	assert.Equal(t, checkin.StatusAccepted, got.Info().Status)
	assert.Equal(t, checkin.ChoiceEaseNext7Days, got.Info().Choice)
}

func newStuckSlot(t *testing.T, db *gorm.DB, userID, slot string, createdAt time.Time) *checkin.CheckIn {
	t.Helper()
	evidence := []time.Time{time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC)}
	c, err := checkin.NewStuckSlot(uuid.NewString(), userID, slot, evidence, createdAt)
	require.NoError(t, err)
	t.Cleanup(func() { db.Exec("DELETE FROM coaching.check_ins WHERE user_id = ?", userID) })
	return c
}

func TestCheckInRepository_SlotAndMoveToRoundTrip(t *testing.T) {
	db := getCoachingTestDB(t)
	repo := persistence.NewCheckInRepository(db)
	ctx := context.Background()
	userID := uuid.NewString()
	now := time.Date(2026, 11, 25, 3, 0, 0, 0, time.UTC)

	c := newStuckSlot(t, db, userID, "wed:17:30-19:00", now)
	require.NoError(t, repo.Create(ctx, c))
	got, err := repo.FindByID(ctx, c.Info().ID)
	require.NoError(t, err)
	assert.Equal(t, checkin.KindStuckSlot, got.Info().Kind)
	assert.Equal(t, "wed:17:30-19:00", got.Info().Slot)
	assert.Nil(t, got.Info().MoveTo)

	fri := time.Friday
	require.NoError(t, got.Respond(checkin.ChoiceMoveSlot, &fri, now))
	require.NoError(t, repo.Transition(ctx, got))
	got, err = repo.FindByID(ctx, c.Info().ID)
	require.NoError(t, err)
	assert.Equal(t, checkin.ChoiceMoveSlot, got.Info().Choice)
	require.NotNil(t, got.Info().MoveTo)
	assert.Equal(t, time.Friday, *got.Info().MoveTo)

	// Sunday is weekday 0: it must survive as a value, not read back as unset.
	other := newStuckSlot(t, db, uuid.NewString(), "mon:06:00-07:00", now)
	sun := time.Sunday
	require.NoError(t, repo.Create(ctx, other))
	require.NoError(t, other.Respond(checkin.ChoiceMoveSlot, &sun, now))
	require.NoError(t, repo.Transition(ctx, other))
	got, err = repo.FindByID(ctx, other.Info().ID)
	require.NoError(t, err)
	require.NotNil(t, got.Info().MoveTo)
	assert.Equal(t, time.Sunday, *got.Info().MoveTo)
}

func TestCheckInRepository_LatestBySlot(t *testing.T) {
	db := getCoachingTestDB(t)
	repo := persistence.NewCheckInRepository(db)
	ctx := context.Background()
	userID := uuid.NewString()
	now := time.Date(2026, 11, 25, 3, 0, 0, 0, time.UTC)

	older := newStuckSlot(t, db, userID, "wed:17:30-19:00", now.Add(-48*time.Hour))
	oi := older.Info()
	oi.Status = checkin.StatusWithdrawn
	require.NoError(t, repo.Create(ctx, checkin.Rehydrate(&oi)))
	otherSlot := newStuckSlot(t, db, userID, "mon:06:00-07:00", now.Add(-24*time.Hour))
	osi := otherSlot.Info()
	osi.Status = checkin.StatusDeclined
	require.NoError(t, repo.Create(ctx, checkin.Rehydrate(&osi)))
	newer := newStuckSlot(t, db, userID, "wed:17:30-19:00", now)
	require.NoError(t, repo.Create(ctx, newer))

	got, err := repo.LatestBySlot(ctx, userID, "wed:17:30")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, newer.Info().ID, got.Info().ID)

	startOnly := newStuckSlot(t, db, userID, "mon:06:00", now.Add(time.Hour))
	si := startOnly.Info()
	si.Status = checkin.StatusWithdrawn
	require.NoError(t, repo.Create(ctx, checkin.Rehydrate(&si)))
	got, err = repo.LatestBySlot(ctx, userID, "mon:06:00")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, startOnly.Info().ID, got.Info().ID)

	none, err := repo.LatestBySlot(ctx, userID, "fri:06:00")
	require.NoError(t, err)
	assert.Nil(t, none)
}

func TestCheckInRepository_DeclineSlotIdempotent(t *testing.T) {
	db := getCoachingTestDB(t)
	repo := persistence.NewCheckInRepository(db)
	ctx := context.Background()
	userID := uuid.NewString()
	t.Cleanup(func() { db.Exec("DELETE FROM coaching.declined_check_in_slots WHERE user_id = ?", userID) })
	now := time.Date(2026, 11, 25, 3, 0, 0, 0, time.UTC)

	empty, err := repo.DeclinedSlots(ctx, userID)
	require.NoError(t, err)
	assert.Empty(t, empty)

	require.NoError(t, repo.DeclineSlot(ctx, userID, "wed:17:30-19:00", now))
	require.NoError(t, repo.DeclineSlot(ctx, userID, "wed:17:30-19:00", now.Add(time.Hour)))
	require.NoError(t, repo.DeclineSlot(ctx, userID, "mon:06:00-07:00", now))
	require.NoError(t, repo.DeclineSlot(ctx, uuid.NewString(), "fri:06:00-07:00", now))

	got, err := repo.DeclinedSlots(ctx, userID)
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"wed:17:30-19:00": true, "mon:06:00-07:00": true}, got)
}
