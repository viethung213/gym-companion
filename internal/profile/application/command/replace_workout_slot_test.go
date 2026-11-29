//go:build unit

package command_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/viethung213/gym-companion/internal/profile/application/command"
	"github.com/viethung213/gym-companion/internal/profile/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/profile/domain/derror"
	"github.com/viethung213/gym-companion/internal/profile/domain/event"
	"github.com/viethung213/gym-companion/internal/profile/domain/vo"
)

func seedSlotProfile(t *testing.T, repo *mockRepo, userID string, times ...string) {
	t.Helper()
	bio, err := vo.NewBiologicalMetrics(70, 172, 25, "MALE")
	require.NoError(t, err)
	p, err := aggregate.NewUserProfile(userID, bio, "BEGINNER", nil, times, nil, nil, "", 0, 0, nil)
	require.NoError(t, err)
	p.PopEvents()
	require.NoError(t, repo.Save(context.Background(), p))
}

func TestReplaceWorkoutSlotHandler_SavesAndRecordsProfileUpdated(t *testing.T) {
	repo := newMockRepo()
	seedSlotProfile(t, repo, "u-slot", "mon:06:00-07:00", "wed:17:30-19:00")
	recorder := &mockEventRecorder{}
	h := command.NewReplaceWorkoutSlotHandler(repo, recorder, &mockTxManager{})

	err := h.Handle(context.Background(), command.ReplaceWorkoutSlotCommand{
		UserID: "u-slot", FromSlot: "wed:17:30-19:00", ToSlot: "thu:17:30-19:00",
	})
	require.NoError(t, err)

	saved, err := repo.FindByUserID(context.Background(), "u-slot")
	require.NoError(t, err)
	assert.Equal(t, []string{"mon:06:00-07:00", "thu:17:30-19:00"}, saved.PreferredWorkoutTimes())
	require.NotEmpty(t, recorder.recorded)
	_, ok := recorder.recorded[0].(*event.ProfileUpdatedEvent)
	assert.True(t, ok, "want ProfileUpdated, got %T", recorder.recorded[0])
}

func TestReplaceWorkoutSlotHandler_Errors(t *testing.T) {
	repo := newMockRepo()
	seedSlotProfile(t, repo, "u-one", "wed:17:30-19:00")
	recorder := &mockEventRecorder{}
	h := command.NewReplaceWorkoutSlotHandler(repo, recorder, &mockTxManager{})

	err := h.Handle(context.Background(), command.ReplaceWorkoutSlotCommand{UserID: "u-one", FromSlot: "wed:17:30-19:00"})
	require.ErrorIs(t, err, derror.ErrLastWorkoutSlot)

	err = h.Handle(context.Background(), command.ReplaceWorkoutSlotCommand{UserID: "nobody", FromSlot: "wed:17:30-19:00"})
	require.ErrorIs(t, err, derror.ErrProfileNotFound)
	assert.Empty(t, recorder.recorded)
}
