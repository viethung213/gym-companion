package grpc

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/command"
	"github.com/viethung213/gym-companion/internal/coaching/application/query"
	"github.com/viethung213/gym-companion/internal/coaching/domain/checkin"
	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
	pbmsg "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/coaching/v1/message"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func checkInNow() time.Time { return time.Date(2026, 3, 15, 10, 0, 0, 0, time.UTC) }

type fakeCheckIns struct {
	byID    map[string]*checkin.CheckIn
	pending *checkin.CheckIn
}

func (f *fakeCheckIns) Create(_ context.Context, c *checkin.CheckIn) error {
	f.byID[c.Info().ID] = c
	return nil
}

func (f *fakeCheckIns) Transition(_ context.Context, c *checkin.CheckIn) error {
	f.byID[c.Info().ID] = c
	return nil
}

func (f *fakeCheckIns) FindByID(_ context.Context, id string) (*checkin.CheckIn, error) {
	c, ok := f.byID[id]
	if !ok {
		return nil, checkin.ErrNotFound
	}
	return c, nil
}

func (f *fakeCheckIns) FindPendingByUser(context.Context, string) (*checkin.CheckIn, error) {
	return f.pending, nil
}

func (f *fakeCheckIns) LatestByKind(context.Context, string, checkin.Kind) (*checkin.CheckIn, error) {
	return nil, nil
}

type noRoadmapRepo struct{ testRepo }

func (*noRoadmapRepo) FindActiveByUser(context.Context, string) (*roadmap.Roadmap, error) {
	return nil, roadmap.ErrRoadmapNotFound
}

func newCheckInServer(t *testing.T, repo *fakeCheckIns) *Server {
	t.Helper()
	clock := &testClock{now: checkInNow()}
	get := query.NewGetActiveCheckInHandler(repo, &noRoadmapRepo{}, clock)
	respond := command.NewRespondToCheckInHandler(&testTx{}, &noRoadmapRepo{}, repo, &testCatalog{}, nil, clock)
	return NewServer(nil, nil, nil, nil).WithCheckIns(get, respond)
}

func newPendingCheckIn(t *testing.T) *checkin.CheckIn {
	t.Helper()
	evidence := []time.Time{time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 12, 0, 0, 0, 0, time.UTC)}
	c, err := checkin.NewMissedStreak("ci-1", "user-1", evidence, checkInNow())
	if err != nil {
		t.Fatalf("NewMissedStreak: %v", err)
	}
	return c
}

func TestGetActiveCheckIn_Unauthenticated(t *testing.T) {
	server := newCheckInServer(t, &fakeCheckIns{byID: map[string]*checkin.CheckIn{}})
	_, err := server.GetActiveCheckIn(context.Background(), &pbmsg.GetActiveCheckInRequest{})
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("want Unauthenticated, got %v", err)
	}
}

func TestGetActiveCheckIn_NotWired(t *testing.T) {
	ctx := middleware.WithActor(context.Background(), "user-1", "User")
	_, err := NewServer(nil, nil, nil, nil).GetActiveCheckIn(ctx, &pbmsg.GetActiveCheckInRequest{})
	if status.Code(err) != codes.Unimplemented {
		t.Fatalf("want Unimplemented, got %v", err)
	}
}

func TestGetActiveCheckIn_NoneReturnsEmpty(t *testing.T) {
	server := newCheckInServer(t, &fakeCheckIns{byID: map[string]*checkin.CheckIn{}})
	ctx := middleware.WithActor(context.Background(), "user-1", "User")
	resp, err := server.GetActiveCheckIn(ctx, &pbmsg.GetActiveCheckInRequest{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp == nil || resp.GetCheckIn() != nil {
		t.Fatalf("want empty response, got %v", resp)
	}
}

func TestGetActiveCheckIn_ReturnsCheckIn(t *testing.T) {
	c := newPendingCheckIn(t)
	server := newCheckInServer(t, &fakeCheckIns{byID: map[string]*checkin.CheckIn{"ci-1": c}, pending: c})
	ctx := middleware.WithActor(context.Background(), "user-1", "User")
	resp, err := server.GetActiveCheckIn(ctx, &pbmsg.GetActiveCheckInRequest{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got := resp.GetCheckIn()
	if got.GetCheckInId() != "ci-1" || got.GetKind() != pbmsg.CheckInKind_CHECK_IN_KIND_MISSED_STREAK {
		t.Fatalf("unexpected check-in: %v", got)
	}
	if len(got.GetMissedDates()) != 2 || got.GetMissedDates()[0].GetDay() != 10 || got.GetMissedDates()[1].GetMonth() != 3 {
		t.Errorf("unexpected missed dates: %v", got.GetMissedDates())
	}
	if !got.GetExpiresAt().AsTime().Equal(c.Info().ExpiresAt) {
		t.Errorf("unexpected expires_at: %v", got.GetExpiresAt())
	}
}

func TestRespondToCheckIn_Unauthenticated(t *testing.T) {
	server := newCheckInServer(t, &fakeCheckIns{byID: map[string]*checkin.CheckIn{}})
	_, err := server.RespondToCheckIn(context.Background(), &pbmsg.RespondToCheckInRequest{})
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("want Unauthenticated, got %v", err)
	}
}

func TestRespondToCheckIn_UnspecifiedChoice(t *testing.T) {
	server := newCheckInServer(t, &fakeCheckIns{byID: map[string]*checkin.CheckIn{}})
	ctx := middleware.WithActor(context.Background(), "user-1", "User")
	_, err := server.RespondToCheckIn(ctx, &pbmsg.RespondToCheckInRequest{
		CheckInId: "ci-1", Choice: pbmsg.CheckInChoice_CHECK_IN_CHOICE_UNSPECIFIED,
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("want InvalidArgument, got %v", err)
	}
}

func TestRespondToCheckIn_Keep(t *testing.T) {
	c := newPendingCheckIn(t)
	repo := &fakeCheckIns{byID: map[string]*checkin.CheckIn{"ci-1": c}, pending: c}
	server := newCheckInServer(t, repo)
	ctx := middleware.WithActor(context.Background(), "user-1", "User")
	resp, err := server.RespondToCheckIn(ctx, &pbmsg.RespondToCheckInRequest{
		CheckInId: "ci-1", Choice: pbmsg.CheckInChoice_CHECK_IN_CHOICE_KEEP,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.GetEasedSessions() != 0 {
		t.Errorf("want 0 eased, got %d", resp.GetEasedSessions())
	}
	if repo.byID["ci-1"].Info().Status != checkin.StatusDeclined {
		t.Errorf("want DECLINED, got %s", repo.byID["ci-1"].Info().Status)
	}
}

func TestRespondToCheckIn_NotFoundThroughHandler(t *testing.T) {
	server := newCheckInServer(t, &fakeCheckIns{byID: map[string]*checkin.CheckIn{}})
	ctx := middleware.WithActor(context.Background(), "user-1", "User")
	_, err := server.RespondToCheckIn(ctx, &pbmsg.RespondToCheckInRequest{
		CheckInId: "missing", Choice: pbmsg.CheckInChoice_CHECK_IN_CHOICE_KEEP,
	})
	if status.Code(err) != codes.NotFound {
		t.Fatalf("want NotFound, got %v", err)
	}
}

func TestRespondToCheckIn_MapsErrors(t *testing.T) {
	tests := []struct {
		err  error
		want codes.Code
	}{
		{checkin.ErrNotFound, codes.NotFound},
		{checkin.ErrNotPending, codes.FailedPrecondition},
		{checkin.ErrExpired, codes.FailedPrecondition},
		{checkin.ErrInvalidChoice, codes.InvalidArgument},
		{roadmap.ErrRoadmapNotFound, codes.NotFound},
		{roadmap.ErrRoadmapChanged, codes.Aborted},
		{errors.New("boom"), codes.Internal},
	}
	for _, tc := range tests {
		wrapped := fmt.Errorf("respond to check-in: %w", tc.err)
		if got := status.Code(mapDomainErr(wrapped)); got != tc.want {
			t.Errorf("%v: want %v, got %v", tc.err, tc.want, got)
		}
	}
}
