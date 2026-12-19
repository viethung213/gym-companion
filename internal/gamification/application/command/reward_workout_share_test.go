package command_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/gamification/application/command"
	"github.com/viethung213/gym-companion/internal/gamification/application/port"
	"github.com/viethung213/gym-companion/internal/gamification/domain/event"
	"github.com/viethung213/gym-companion/internal/gamification/domain/vo"
)

type recordingRewarder struct {
	got []port.AwardCoinsInput
	err error
}

func (r *recordingRewarder) AwardCoins(_ context.Context, in port.AwardCoinsInput) (*port.AwardCoinsOutput, error) {
	r.got = append(r.got, in)
	return &port.AwardCoinsOutput{}, r.err
}

func (r *recordingRewarder) AwardCoinsBatch(context.Context, string, []port.AwardCoinsInput) ([]*port.AwardCoinsOutput, error) {
	return nil, nil
}

func (r *recordingRewarder) HandleEvents(context.Context, string, string, time.Time, []event.Event) ([]event.Event, error) {
	return nil, nil
}

func TestRewardWorkoutShare_AwardsSmallDailyCappedReward(t *testing.T) {
	rewarder := &recordingRewarder{}
	h := command.NewRewardWorkoutShareHandler(rewarder)
	sharedAt := time.Date(2026, 11, 30, 23, 30, 0, 0, time.UTC)

	err := h.Handle(context.Background(), &command.RewardWorkoutShareCommand{UserID: "u-1", SessionID: "s-1", SharedAt: sharedAt})
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if len(rewarder.got) != 1 {
		t.Fatalf("AwardCoins calls = %d, want 1", len(rewarder.got))
	}
	in := rewarder.got[0]
	if in.UserID != "u-1" || in.Amount != vo.ShareCoinReward || in.Reason != vo.ReasonEarnShare {
		t.Fatalf("unexpected input %+v", in)
	}
	if in.IdempotencyKey != "SHARE:s-1" || in.ReferenceID == nil || *in.ReferenceID != "s-1" {
		t.Fatalf("key/ref = %q/%v", in.IdempotencyKey, in.ReferenceID)
	}
	if in.ActivityDate != "2026-11-30" || !in.OccurredAt.Equal(sharedAt) {
		t.Fatalf("date/time = %s/%s", in.ActivityDate, in.OccurredAt)
	}
}

func TestRewardWorkoutShare_RejectsMissingIDsAndPropagatesErrors(t *testing.T) {
	rewarder := &recordingRewarder{}
	h := command.NewRewardWorkoutShareHandler(rewarder)
	if err := h.Handle(context.Background(), &command.RewardWorkoutShareCommand{SessionID: "s-1"}); err == nil {
		t.Fatal("expected error for missing user id")
	}
	if err := h.Handle(context.Background(), &command.RewardWorkoutShareCommand{UserID: "u-1"}); err == nil {
		t.Fatal("expected error for missing session id")
	}
	if len(rewarder.got) != 0 {
		t.Fatal("must not award for invalid commands")
	}

	rewarder.err = errors.New("db down")
	err := h.Handle(context.Background(), &command.RewardWorkoutShareCommand{UserID: "u-1", SessionID: "s-1", SharedAt: time.Now()})
	if !errors.Is(err, rewarder.err) {
		t.Fatalf("expected wrapped rewarder error, got %v", err)
	}
}

func TestRewardWorkoutShare_PaysOnlyWhenOthersCanSeeIt(t *testing.T) {
	tests := []struct {
		visibility string
		wantAwards int
	}{
		{visibility: "PUBLIC", wantAwards: 1},
		{visibility: "FOLLOWERS_ONLY", wantAwards: 1},
		{visibility: "", wantAwards: 1},
		{visibility: "PRIVATE", wantAwards: 0},
	}
	for _, tt := range tests {
		t.Run("visibility "+tt.visibility, func(t *testing.T) {
			rewarder := &recordingRewarder{}
			h := command.NewRewardWorkoutShareHandler(rewarder)
			err := h.Handle(context.Background(), &command.RewardWorkoutShareCommand{
				UserID: "u-1", SessionID: "s-1", SharedAt: time.Now(), Visibility: tt.visibility,
			})
			if err != nil {
				t.Fatalf("Handle: %v", err)
			}
			if len(rewarder.got) != tt.wantAwards {
				t.Fatalf("AwardCoins calls = %d, want %d", len(rewarder.got), tt.wantAwards)
			}
		})
	}
}
