package grpc_test

import (
	"context"
	"errors"
	"testing"

	solomatchv1message "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/solo_match/v1/message"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"github.com/viethung213/gym-companion/internal/solo_match/application/command"
	"github.com/viethung213/gym-companion/internal/solo_match/application/port"
	transportgrpc "github.com/viethung213/gym-companion/internal/solo_match/transport/grpc"
)

type releaseQueuePort struct {
	mockQueuePort
	canceled []string
}

func (q *releaseQueuePort) Cancel(ctx context.Context, ticketID, _ string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	q.canceled = append(q.canceled, ticketID)
	return nil
}

type failingStream struct{ mockStreamServer }

func (*failingStream) Send(*solomatchv1message.JoinQueueResponse) error {
	return errors.New("client is gone")
}

func newReleaseHandler(queue port.MatchmakerQueuePort) *transportgrpc.Handler {
	return transportgrpc.NewHandler(
		command.NewJoinMatchmakingQueueHandler(queue, &mockMatchRepo{}, testPlayers{}, noOpenInvites{}),
		command.NewCancelMatchmakingHandler(queue),
		nil, nil, nil, nil, nil, nil,
	)
}

func TestJoinQueueReleasesTicketOnDisconnect(t *testing.T) {
	// The closed event channel and ctx.Done() are both ready, so select picks either one.
	for range 50 {
		ctx, cancel := context.WithCancel(context.WithValue(context.Background(), middleware.UserIDKey, "user_1"))
		cancel()
		events := make(chan *port.MatchFoundEvent)
		close(events)
		queue := &releaseQueuePort{mockQueuePort: mockQueuePort{eventCh: events}}

		err := newReleaseHandler(queue).JoinQueue(&solomatchv1message.JoinQueueRequest{}, &mockStreamServer{ctx: ctx})
		if err == nil || len(queue.canceled) != 1 || queue.canceled[0] == "" {
			t.Fatalf("err %v, canceled %v, want the ticket released once", err, queue.canceled)
		}
	}
}

func TestJoinQueueReleasesTicketWhenSendFails(t *testing.T) {
	ctx := context.WithValue(context.Background(), middleware.UserIDKey, "user_1")
	queue := &releaseQueuePort{mockQueuePort: mockQueuePort{eventCh: make(chan *port.MatchFoundEvent)}}

	err := newReleaseHandler(queue).JoinQueue(
		&solomatchv1message.JoinQueueRequest{}, &failingStream{mockStreamServer{ctx: ctx}},
	)
	if err == nil || len(queue.canceled) != 1 {
		t.Fatalf("err %v, canceled %v, want the ticket released once", err, queue.canceled)
	}
}
