package command_test

import (
	"context"
	"errors"
	"testing"

	"github.com/viethung213/gym-companion/internal/solo_match/application/command"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/aggregate"
)

type releaseQueuePort struct {
	joinQueuePortMock
	enqueueErr error
	canceled   []string
}

func (q *releaseQueuePort) Enqueue(ctx context.Context, ticket *aggregate.MatchmakingTicket) error {
	_ = q.joinQueuePortMock.Enqueue(ctx, ticket)
	return q.enqueueErr
}

func (q *releaseQueuePort) Cancel(ctx context.Context, ticketID, _ string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	q.canceled = append(q.canceled, ticketID)
	return nil
}

type failingCommit struct{ err error }

func (f failingCommit) WithPlayers(ctx context.Context, _ []string, fn func(context.Context) error) error {
	if err := fn(ctx); err != nil {
		return err
	}
	return f.err
}

func TestJoinMatchmakingQueue_ReleasesTicketWhenJoinFails(t *testing.T) {
	errCommit := errors.New("commit failed")
	for name, tc := range map[string]struct{ enqueueErr, commitErr error }{
		"commit fails after enqueue": {commitErr: errCommit},
		"enqueue outcome is unknown": {enqueueErr: context.Canceled},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			queue := &releaseQueuePort{enqueueErr: tc.enqueueErr}
			handler := command.NewJoinMatchmakingQueueHandler(
				queue, &joinMatchRepoMock{}, failingCommit{tc.commitErr}, openInviteReader{},
			)

			result, err := handler.Handle(ctx, command.JoinMatchmakingQueueCommand{UserID: "alice"})
			if err == nil || result != nil {
				t.Fatalf("got result %v, err %v, want only an error", result, err)
			}
			if len(queue.canceled) != 1 || queue.canceled[0] != queue.enqueued[0].ID() {
				t.Fatalf("canceled %v, want the enqueued ticket", queue.canceled)
			}
		})
	}
}
