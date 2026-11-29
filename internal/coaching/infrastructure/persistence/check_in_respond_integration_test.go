//go:build integration

package persistence_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/viethung213/gym-companion/internal/coaching/application/command"
	"github.com/viethung213/gym-companion/internal/coaching/domain/checkin"
	"github.com/viethung213/gym-companion/internal/coaching/infrastructure/persistence"
)

// staleCheckIns serves the check-in as first read, while the stored row has moved on.
type staleCheckIns struct {
	*persistence.CheckInRepository
	snapshot *checkin.CheckIn
}

func (s staleCheckIns) FindByID(context.Context, string) (*checkin.CheckIn, error) {
	info := s.snapshot.Info()
	return checkin.Rehydrate(&info), nil
}

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

func TestRespond_KeepStuckSlotLostTransition_RollsBackDecline(t *testing.T) {
	db := getCoachingTestDB(t)
	repo := persistence.NewCheckInRepository(db)
	ctx := context.Background()
	userID := uuid.NewString()
	t.Cleanup(func() { db.Exec("DELETE FROM coaching.declined_check_in_slots WHERE user_id = ?", userID) })
	now := time.Date(2026, 11, 25, 3, 0, 0, 0, time.UTC)

	c := newStuckSlot(t, db, userID, "wed:17:30-19:00", now)
	require.NoError(t, repo.Create(ctx, c))
	info := c.Info()
	withdrawn := checkin.Rehydrate(&info)
	require.NoError(t, withdrawn.Withdraw())
	require.NoError(t, repo.Transition(ctx, withdrawn)) // another writer won

	h := command.NewRespondToCheckInHandler(persistence.NewSQLTransactionManager(db), nil,
		staleCheckIns{CheckInRepository: repo, snapshot: c}, nil, nil, nil, nil, fixedClock{t: now})
	_, err := h.Handle(ctx, command.RespondToCheckInCommand{
		UserID: userID, CheckInID: c.Info().ID, Choice: checkin.ChoiceKeep,
	})
	require.ErrorIs(t, err, checkin.ErrNotPending)

	declined, err := repo.DeclinedSlots(ctx, userID)
	require.NoError(t, err)
	assert.Empty(t, declined, "the decline must roll back with the lost transition")
}
