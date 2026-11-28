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
	assert.True(t, want.ExpiresAt.Equal(info.ExpiresAt))
	assert.Nil(t, info.RespondedAt)

	responded := checkin.Rehydrate(&want)
	require.NoError(t, responded.Respond(checkin.ChoiceEaseNext7Days, now))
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
	require.NoError(t, first.Respond(checkin.ChoiceKeep, now))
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
	oi.Status = checkin.StatusExpired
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
	require.NoError(t, accept.Respond(checkin.ChoiceEaseNext7Days, now))
	require.NoError(t, decline.Respond(checkin.ChoiceKeep, now))
	require.NoError(t, repo.Transition(ctx, accept))
	assert.ErrorIs(t, repo.Transition(ctx, decline), checkin.ErrNotPending)

	// An expiry computed from the stale PENDING copy loses too.
	expire := checkin.Rehydrate(&stored)
	require.NoError(t, expire.Expire(stored.ExpiresAt))
	assert.ErrorIs(t, repo.Transition(ctx, expire), checkin.ErrNotPending)

	got, err := repo.FindByID(ctx, stored.ID)
	require.NoError(t, err)
	assert.Equal(t, checkin.StatusAccepted, got.Info().Status)
	assert.Equal(t, checkin.ChoiceEaseNext7Days, got.Info().Choice)
}
