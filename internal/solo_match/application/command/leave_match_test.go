package command_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/solo_match/application/command"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/derror"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/entity"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/event"
	valueobject "github.com/viethung213/gym-companion/internal/solo_match/domain/value_object"
)

func TestLeaveMatchHandler(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()

	setup := func(t *testing.T, started bool) (*command.LeaveMatchHandler, *abortMatchRepoMock, *abortEventPubMock) {
		t.Helper()
		repo := &abortMatchRepoMock{matches: make(map[string]*aggregate.SoloMatch)}
		pub := &abortEventPubMock{}
		p1, _ := entity.NewMatchParticipant("p_1", "m_leave", "user_1")
		p2, _ := entity.NewMatchParticipant("p_2", "m_leave", "user_2")
		match, err := aggregate.NewSoloMatchWithSource(
			"m_leave", "ex_pushup", "Push-Up", valueobject.ChallengeTypeReps,
			[]*entity.MatchParticipant{p1, p2}, valueobject.MatchSourceQueue, now,
		)
		if err != nil {
			t.Fatalf("NewSoloMatch err: %v", err)
		}
		if started {
			_ = match.ActivateRoom(now)
		}
		_ = repo.Save(ctx, match)
		return command.NewLeaveMatchHandler(repo, pub, &abortTxManagerMock{}), repo, pub
	}

	t.Run("cancels the match and records SoloMatchCancelled so the room is cleaned up", func(t *testing.T) {
		handler, repo, pub := setup(t, false)
		err := handler.Handle(ctx, command.LeaveMatchCommand{MatchID: "m_leave", UserID: "user_1", Now: now})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got := repo.matches["m_leave"].Status(); got != valueobject.MatchStatusCancelled {
			t.Errorf("expected CANCELLED, got %s", got)
		}
		if len(pub.events) != 1 {
			t.Fatalf("expected 1 event, got %d", len(pub.events))
		}
		ev, ok := pub.events[0].(*event.SoloMatchCancelled)
		if !ok || ev.MatchID != "m_leave" || ev.Reason != command.CancelReasonParticipantLeft || !ev.CancelledAt.Equal(now) {
			t.Errorf("unexpected event %+v", pub.events[0])
		}
	})

	t.Run("refuses once the match has started and records nothing", func(t *testing.T) {
		handler, _, pub := setup(t, true)
		err := handler.Handle(ctx, command.LeaveMatchCommand{MatchID: "m_leave", UserID: "user_1", Now: now})
		if !errors.Is(err, derror.ErrMatchNotPendingReady) {
			t.Fatalf("got %v, want ErrMatchNotPendingReady", err)
		}
		if len(pub.events) != 0 {
			t.Errorf("expected no events, got %d", len(pub.events))
		}
	})

	t.Run("reports a missing match as not found", func(t *testing.T) {
		handler, _, _ := setup(t, false)
		err := handler.Handle(ctx, command.LeaveMatchCommand{MatchID: "nope", UserID: "user_1", Now: now})
		if !errors.Is(err, derror.ErrSoloMatchNotFound) {
			t.Fatalf("got %v, want ErrSoloMatchNotFound", err)
		}
	})
}
