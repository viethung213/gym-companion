package aggregate_test

import (
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/solo_match/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/entity"
	valueobject "github.com/viethung213/gym-companion/internal/solo_match/domain/value_object"
)

func twoParticipants(t *testing.T) []*entity.MatchParticipant {
	t.Helper()
	p1, err := entity.NewMatchParticipant("p1", "m1", "u1")
	if err != nil {
		t.Fatal(err)
	}
	p2, err := entity.NewMatchParticipant("p2", "m1", "u2")
	if err != nil {
		t.Fatal(err)
	}
	return []*entity.MatchParticipant{p1, p2}
}

func TestNewSoloMatchWithSource_CheckInWindowBySource(t *testing.T) {
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)

	queue, err := aggregate.NewSoloMatchWithSource("m1", "ex", "Squat", valueobject.ChallengeTypeReps, twoParticipants(t), valueobject.MatchSourceQueue, now)
	if err != nil {
		t.Fatal(err)
	}
	if !queue.ReadyDeadline().Equal(now.Add(60*time.Second)) || queue.Source() != valueobject.MatchSourceQueue {
		t.Fatalf("queue deadline=%s source=%s", queue.ReadyDeadline(), queue.Source())
	}

	invite, err := aggregate.NewSoloMatchWithSource("m2", "ex", "Squat", valueobject.ChallengeTypeReps, twoParticipants(t), valueobject.MatchSourceInvite, now)
	if err != nil {
		t.Fatal(err)
	}
	if !invite.ReadyDeadline().Equal(now.Add(180*time.Second)) || invite.Source() != valueobject.MatchSourceInvite {
		t.Fatalf("invite deadline=%s source=%s", invite.ReadyDeadline(), invite.Source())
	}
	if invite.CheckInWindow() != 180*time.Second {
		t.Fatalf("CheckInWindow = %s", invite.CheckInWindow())
	}

	if _, err := aggregate.NewSoloMatchWithSource("m3", "ex", "Squat", valueobject.ChallengeTypeReps, twoParticipants(t), valueobject.MatchSource("X"), now); err == nil {
		t.Fatal("expected error for invalid source")
	}
}

func TestNewSoloMatch_DefaultsToQueue(t *testing.T) {
	m, err := aggregate.NewSoloMatch("m1", "ex", "Squat", valueobject.ChallengeTypeReps, twoParticipants(t), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if m.Source() != valueobject.MatchSourceQueue {
		t.Fatalf("source = %s", m.Source())
	}
}
