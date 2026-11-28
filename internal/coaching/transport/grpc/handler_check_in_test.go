package grpc

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/command"
	"github.com/viethung213/gym-companion/internal/coaching/application/port"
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

func (f *fakeCheckIns) LatestBySlot(context.Context, string, string) (*checkin.CheckIn, error) {
	return nil, nil
}

func (f *fakeCheckIns) DeclineSlot(context.Context, string, string, time.Time) error { return nil }

func (f *fakeCheckIns) DeclinedSlots(context.Context, string) (map[string]bool, error) {
	return map[string]bool{}, nil
}

// twoSlotProfile holds Wednesday and Friday at 17:30.
type twoSlotProfile struct{}

func (twoSlotProfile) GetProfile(_ context.Context, userID string) (port.Profile, error) {
	return port.Profile{UserID: userID, AvailableSlots: []port.Slot{
		{DayOfWeek: time.Wednesday, StartTime: "17:30", EndTime: "19:00"},
		{DayOfWeek: time.Friday, StartTime: "17:30", EndTime: "18:30"},
	}}, nil
}

// slotCalls records profile slot writes.
type slotCalls struct{ calls []string }

func (s *slotCalls) ReplaceSlot(_ context.Context, _, from, to string) error {
	s.calls = append(s.calls, from+">"+to)
	return nil
}

type noRoadmapRepo struct{ testRepo }

func (*noRoadmapRepo) FindActiveByUser(context.Context, string) (*roadmap.Roadmap, error) {
	return nil, roadmap.ErrRoadmapNotFound
}

func newCheckInServer(t *testing.T, repo *fakeCheckIns) *Server {
	t.Helper()
	return newCheckInServerWithSlots(t, repo, &slotCalls{})
}

func newCheckInServerWithSlots(t *testing.T, repo *fakeCheckIns, slots *slotCalls) *Server {
	t.Helper()
	clock := &testClock{now: checkInNow()}
	get := query.NewGetActiveCheckInHandler(repo, &noRoadmapRepo{}, twoSlotProfile{}, clock)
	respond := command.NewRespondToCheckInHandler(&testTx{}, &noRoadmapRepo{}, repo, &testCatalog{},
		twoSlotProfile{}, slots, nil, clock)
	return NewServer(nil, nil, nil, nil).WithCheckIns(get, respond)
}

func newStuckCheckIn(t *testing.T) *checkin.CheckIn {
	t.Helper()
	c, err := checkin.NewStuckSlot("ci-2", "user-1", "wed:17:30-19:00",
		[]time.Time{time.Date(2026, 3, 11, 0, 0, 0, 0, time.UTC)}, checkInNow())
	if err != nil {
		t.Fatal(err)
	}
	return c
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
		{checkin.ErrInvalidChoice, codes.InvalidArgument},
		{checkin.ErrSlotGone, codes.FailedPrecondition},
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

func TestGetActiveCheckIn_StuckSlot(t *testing.T) {
	c := newStuckCheckIn(t)
	server := newCheckInServer(t, &fakeCheckIns{byID: map[string]*checkin.CheckIn{"ci-2": c}, pending: c})
	ctx := middleware.WithActor(context.Background(), "user-1", "User")

	resp, err := server.GetActiveCheckIn(ctx, &pbmsg.GetActiveCheckInRequest{})
	if err != nil {
		t.Fatal(err)
	}
	got := resp.GetCheckIn()
	if got.GetKind() != pbmsg.CheckInKind_CHECK_IN_KIND_STUCK_SLOT || got.GetSlot() != "wed:17:30-19:00" || !got.GetCanRemove() {
		t.Fatalf("unexpected check-in: %v", got)
	}
	want := []int32{1, 2, 4, 6, 0} // Mon, Tue, Thu, Sat, Sun
	if !slices.Equal(got.GetMoveOptions(), want) {
		t.Errorf("move options %v, want %v", got.GetMoveOptions(), want)
	}
}

func TestRespondToCheckIn_MoveSlot(t *testing.T) {
	c := newStuckCheckIn(t)
	repo := &fakeCheckIns{byID: map[string]*checkin.CheckIn{"ci-2": c}, pending: c}
	slots := &slotCalls{}
	server := newCheckInServerWithSlots(t, repo, slots)
	ctx := middleware.WithActor(context.Background(), "user-1", "User")

	thu := int32(time.Thursday)
	_, err := server.RespondToCheckIn(ctx, &pbmsg.RespondToCheckInRequest{
		CheckInId: "ci-2", Choice: pbmsg.CheckInChoice_CHECK_IN_CHOICE_MOVE_SLOT, MoveTo: &thu,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(slots.calls) != 1 || slots.calls[0] != "wed:17:30-19:00>thu:17:30-19:00" {
		t.Errorf("calls %v", slots.calls)
	}
	if info := repo.byID["ci-2"].Info(); info.Status != checkin.StatusAccepted || *info.MoveTo != time.Thursday {
		t.Errorf("stored %+v", info)
	}
}

func TestRespondToCheckIn_RemoveSlot(t *testing.T) {
	c := newStuckCheckIn(t)
	repo := &fakeCheckIns{byID: map[string]*checkin.CheckIn{"ci-2": c}, pending: c}
	slots := &slotCalls{}
	server := newCheckInServerWithSlots(t, repo, slots)
	ctx := middleware.WithActor(context.Background(), "user-1", "User")

	_, err := server.RespondToCheckIn(ctx, &pbmsg.RespondToCheckInRequest{
		CheckInId: "ci-2", Choice: pbmsg.CheckInChoice_CHECK_IN_CHOICE_REMOVE_SLOT,
	})
	if err != nil || len(slots.calls) != 1 || slots.calls[0] != "wed:17:30-19:00>" {
		t.Errorf("err %v calls %v", err, slots.calls)
	}
}

func TestRespondToCheckIn_MoveToOutOfRange(t *testing.T) {
	c := newStuckCheckIn(t)
	server := newCheckInServer(t, &fakeCheckIns{byID: map[string]*checkin.CheckIn{"ci-2": c}, pending: c})
	ctx := middleware.WithActor(context.Background(), "user-1", "User")

	for _, day := range []int32{-1, 7} {
		_, err := server.RespondToCheckIn(ctx, &pbmsg.RespondToCheckInRequest{
			CheckInId: "ci-2", Choice: pbmsg.CheckInChoice_CHECK_IN_CHOICE_MOVE_SLOT, MoveTo: &day,
		})
		if status.Code(err) != codes.InvalidArgument {
			t.Errorf("move_to %d: want InvalidArgument, got %v", day, err)
		}
	}
	_, err := server.RespondToCheckIn(ctx, &pbmsg.RespondToCheckInRequest{
		CheckInId: "ci-2", Choice: pbmsg.CheckInChoice_CHECK_IN_CHOICE_MOVE_SLOT,
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Errorf("missing move_to: want InvalidArgument, got %v", err)
	}
}
