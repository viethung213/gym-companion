package grpc_test

import (
	"context"
	"errors"
	"testing"
	"time"

	solomatchv1message "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/solo_match/v1/message"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"github.com/viethung213/gym-companion/internal/solo_match/application/command"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/entity"
	valueobject "github.com/viethung213/gym-companion/internal/solo_match/domain/value_object"
	transportgrpc "github.com/viethung213/gym-companion/internal/solo_match/transport/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type leaveRecorder struct{ events []any }

func (r *leaveRecorder) RecordEvents(_ context.Context, events []any) error {
	r.events = append(r.events, events...)
	return nil
}

func (r *leaveRecorder) PublishEvents(_ context.Context, events []any) error {
	return r.RecordEvents(context.Background(), events)
}

type failingLeaveRepo struct {
	*mockMatchRepo
	err error
}

func (r failingLeaveRepo) FindByIDForUpdate(context.Context, string) (*aggregate.SoloMatch, error) {
	return nil, r.err
}

func mustSetup(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("setup failed: %v", err)
	}
}

type leaveTx struct{}

func (leaveTx) WithTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

func TestLeaveMatch(t *testing.T) {
	now := time.Now().UTC()
	newHandler := func(t *testing.T, started bool) (*transportgrpc.Handler, *mockMatchRepo) {
		t.Helper()
		repo := &mockMatchRepo{matches: make(map[string]*aggregate.SoloMatch)}
		p1, err := entity.NewMatchParticipant("p1", "m_leave", "user_1")
		mustSetup(t, err)
		p2, err := entity.NewMatchParticipant("p2", "m_leave", "user_2")
		mustSetup(t, err)
		match, err := aggregate.NewSoloMatchWithSource(
			"m_leave", "ex_1", "Push Up", valueobject.ChallengeTypeReps,
			[]*entity.MatchParticipant{p1, p2}, valueobject.MatchSourceQueue, now,
		)
		mustSetup(t, err)
		if started {
			mustSetup(t, match.ActivateRoom(now))
		}
		mustSetup(t, repo.Save(context.Background(), match))
		leave := command.NewLeaveMatchHandler(repo, &leaveRecorder{}, leaveTx{})
		return transportgrpc.NewHandler(nil, nil, leave, nil, nil, nil, nil, nil), repo
	}
	as := func(userID string) context.Context {
		return context.WithValue(context.Background(), middleware.UserIDKey, userID)
	}

	t.Run("a participant leaves a pending match", func(t *testing.T) {
		h, repo := newHandler(t, false)
		if _, err := h.LeaveMatch(as("user_2"), &solomatchv1message.LeaveMatchRequest{MatchId: "m_leave"}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got := repo.matches["m_leave"].Status(); got != valueobject.MatchStatusCancelled {
			t.Errorf("expected CANCELLED, got %s", got)
		}
	})

	cases := []struct {
		name    string
		ctx     context.Context
		matchID string
		started bool
		want    codes.Code
	}{
		{"needs a signed-in user", context.Background(), "m_leave", false, codes.Unauthenticated},
		{"needs a match id", as("user_1"), "", false, codes.InvalidArgument},
		{"unknown match", as("user_1"), "missing", false, codes.NotFound},
		{"someone outside the match", as("stranger"), "m_leave", false, codes.NotFound},
		{"match already started", as("user_1"), "m_leave", true, codes.FailedPrecondition},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, _ := newHandler(t, tc.started)
			_, err := h.LeaveMatch(tc.ctx, &solomatchv1message.LeaveMatchRequest{MatchId: tc.matchID})
			if status.Code(err) != tc.want {
				t.Fatalf("got %v, want %s", err, tc.want)
			}
		})
	}

	for _, tc := range []struct {
		name string
		err  error
		want codes.Code
	}{
		{"client went away", context.Canceled, codes.Canceled},
		{"request timed out", context.DeadlineExceeded, codes.DeadlineExceeded},
		{"storage failed", errors.New("db down"), codes.Internal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := failingLeaveRepo{mockMatchRepo: &mockMatchRepo{matches: map[string]*aggregate.SoloMatch{}}, err: tc.err}
			leave := command.NewLeaveMatchHandler(repo, &leaveRecorder{}, leaveTx{})
			h := transportgrpc.NewHandler(nil, nil, leave, nil, nil, nil, nil, nil)
			_, err := h.LeaveMatch(as("user_1"), &solomatchv1message.LeaveMatchRequest{MatchId: "m_leave"})
			if status.Code(err) != tc.want {
				t.Fatalf("got %v, want %s", err, tc.want)
			}
		})
	}
}
