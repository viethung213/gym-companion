//go:build unit

package aggregate_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/viethung213/gym-companion/internal/profile/domain/derror"
	"github.com/viethung213/gym-companion/internal/profile/domain/event"
)

func TestReplaceWorkoutSlot_ReplacesInPlace(t *testing.T) {
	p, err := newSlotProfile(t, []string{"mon:06:00-07:00", "wed:17:30-19:00", "fri:06:00-07:00"})
	require.NoError(t, err)
	p.PopEvents()

	require.NoError(t, p.ReplaceWorkoutSlot("wed:17:30-19:00", "thu:17:30-19:00"))

	assert.Equal(t, []string{"mon:06:00-07:00", "thu:17:30-19:00", "fri:06:00-07:00"}, p.PreferredWorkoutTimes())
	events := p.PopEvents()
	require.NotEmpty(t, events)
	_, ok := events[0].(*event.ProfileUpdatedEvent)
	assert.True(t, ok, "want ProfileUpdated, got %T", events[0])
}

func TestReplaceWorkoutSlot_MatchesStoredFormsCanonically(t *testing.T) {
	p, err := newSlotProfile(t, []string{"mon:06:00-07:00", " WED 17:30-19:00"})
	require.NoError(t, err)

	require.NoError(t, p.ReplaceWorkoutSlot("wed:17:30-19:00", "sat:17:30-19:00"))
	assert.Equal(t, []string{"mon:06:00-07:00", "sat:17:30-19:00"}, p.PreferredWorkoutTimes())
}

func TestReplaceWorkoutSlot_EmptyTargetRemoves(t *testing.T) {
	p, err := newSlotProfile(t, []string{"mon:06:00-07:00", "wed:17:30-19:00", "fri:06:00-07:00"})
	require.NoError(t, err)

	require.NoError(t, p.ReplaceWorkoutSlot("wed:17:30-19:00", ""))
	assert.Equal(t, []string{"mon:06:00-07:00", "fri:06:00-07:00"}, p.PreferredWorkoutTimes())
}

func TestReplaceWorkoutSlot_Errors(t *testing.T) {
	two := []string{"mon:06:00-07:00", "wed:17:30-19:00"}
	cases := []struct {
		name     string
		times    []string
		from, to string
		want     error
	}{
		{"not found", two, "tue:06:00-07:00", "thu:06:00-07:00", derror.ErrWorkoutSlotNotFound},
		{"last slot", []string{"wed:17:30-19:00"}, "wed:17:30-19:00", "", derror.ErrLastWorkoutSlot},
		{"duplicate", two, "wed:17:30-19:00", "mon:06:00-07:00", derror.ErrDuplicateWorkoutSlot},
		{"onto itself", two, "wed:17:30-19:00", "WED 17:30-19:00", derror.ErrDuplicateWorkoutSlot},
		{"unreadable target", two, "wed:17:30-19:00", "someday", derror.ErrInvalidWorkoutSlot},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, err := newSlotProfile(t, tc.times)
			require.NoError(t, err)
			p.PopEvents()

			err = p.ReplaceWorkoutSlot(tc.from, tc.to)
			require.ErrorIs(t, err, tc.want)
			assert.Equal(t, tc.times, p.PreferredWorkoutTimes(), "a rejected change must keep the slots")
			assert.Empty(t, p.PopEvents())
		})
	}
}
