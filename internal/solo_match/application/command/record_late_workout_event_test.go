package command_test

import (
	"context"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/solo_match/application/command"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/entity"
	valueobject "github.com/viethung213/gym-companion/internal/solo_match/domain/value_object"
)

func lateEventMatch(t *testing.T, id string, cancel bool) *aggregate.SoloMatch {
	t.Helper()
	now := time.Now().UTC()
	p1, _ := entity.NewMatchParticipant("p_1", id, "user_1")
	p2, _ := entity.NewMatchParticipant("p_2", id, "user_2")
	match, err := aggregate.NewSoloMatchWithSource(id, "ex_pushup", "Push-Up", valueobject.ChallengeTypeReps,
		[]*entity.MatchParticipant{p1, p2}, valueobject.MatchSourceQueue, now)
	if err != nil {
		t.Fatalf("new match: %v", err)
	}
	if cancel {
		if err := match.LeaveBeforeStart("user_1", now); err != nil {
			t.Fatalf("leave: %v", err)
		}
	}
	return match
}

func TestRecordParticipantAbort_IgnoresEndedMatch(t *testing.T) {
	repo := &abortMatchRepoMock{matches: map[string]*aggregate.SoloMatch{}}
	repo.matches["m1"] = lateEventMatch(t, "m1", true)
	events := &abortEventPubMock{}
	h := command.NewRecordParticipantAbortHandler(repo, events, &abortTxManagerMock{}, &abortBotRepoMock{})

	if err := h.Handle(context.Background(), command.RecordParticipantAbortCommand{MatchID: "m1", UserID: "user_2"}); err != nil {
		t.Fatalf("a late abort for a cancelled match must be dropped, got %v", err)
	}
	if repo.matches["m1"].Status() != valueobject.MatchStatusCancelled || len(events.events) != 0 {
		t.Fatalf("cancelled match must stay untouched: status=%s events=%d", repo.matches["m1"].Status(), len(events.events))
	}
}

func TestRecordParticipantAbort_RetriesMatchNotStartedYet(t *testing.T) {
	repo := &abortMatchRepoMock{matches: map[string]*aggregate.SoloMatch{}}
	repo.matches["m1"] = lateEventMatch(t, "m1", false)
	h := command.NewRecordParticipantAbortHandler(repo, &abortEventPubMock{}, &abortTxManagerMock{}, &abortBotRepoMock{})

	if err := h.Handle(context.Background(), command.RecordParticipantAbortCommand{MatchID: "m1", UserID: "user_2"}); err == nil {
		t.Fatal("an abort that arrives before the room is activated must be retried, not dropped")
	}
}

func TestRecordParticipantResult_IgnoresEndedMatch(t *testing.T) {
	repo := &resultMatchRepoMock{matches: map[string]*aggregate.SoloMatch{}}
	repo.matches["m1"] = lateEventMatch(t, "m1", true)
	events := &resultEventPubMock{}
	h := command.NewRecordParticipantResultHandler(repo, events, &resultTxManagerMock{}, nil, &resultBotRepoMock{})

	if err := h.Handle(context.Background(), command.RecordParticipantResultCommand{MatchID: "m1", UserID: "user_2", ScoreValue: 10}); err != nil {
		t.Fatalf("a late result for a cancelled match must be dropped, got %v", err)
	}
	if repo.matches["m1"].Status() != valueobject.MatchStatusCancelled || len(events.events) != 0 {
		t.Fatalf("cancelled match must stay untouched: status=%s events=%d", repo.matches["m1"].Status(), len(events.events))
	}
}
