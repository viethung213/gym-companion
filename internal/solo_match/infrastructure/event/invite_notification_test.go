package event_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	notificationpb "github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/notification/v1/event"
	"github.com/viethung213/gym-companion/internal/solo_match/application/port"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/entity"
	"github.com/viethung213/gym-companion/internal/solo_match/infrastructure/event"
	"google.golang.org/protobuf/encoding/protojson"
)

type inviteOutbox struct {
	rows map[string]*port.OutboxRecord
}

func (o inviteOutbox) Save(_ context.Context, row *port.OutboxRecord) error {
	o.rows[row.EventID] = row
	return nil
}

func TestInviteNotification_UsesStableEventIDAndTargetsInvitee(t *testing.T) {
	outbox := inviteOutbox{rows: make(map[string]*port.OutboxRecord)}
	notifier := event.NewInviteNotifier(outbox)
	invite := &entity.Invite{
		Code: "K7Q2M9XA", InviterID: "alice", InviteeID: "bob",
		CreatedAt: time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC),
	}
	for range 2 {
		if err := notifier.QueueInviteNotification(context.Background(), invite, "Alice"); err != nil {
			t.Fatal(err)
		}
	}
	if len(outbox.rows) != 1 {
		t.Fatalf("outbox rows: got %d, want 1 after retry", len(outbox.rows))
	}
	for id, row := range outbox.rows {
		var envelope event.CloudEventEnvelope
		if err := json.Unmarshal(row.Payload, &envelope); err != nil {
			t.Fatal(err)
		}
		if envelope.ID != id || row.PartitionKey != "bob" || envelope.Type != row.EventType {
			t.Fatalf("event metadata: got %+v", row)
		}
		var request notificationpb.NormalPriorityNotificationRequested
		if err := protojson.Unmarshal(envelope.Data, &request); err != nil {
			t.Fatal(err)
		}
		if request.GetTarget().GetUserId() != "bob" || request.GetData()["url"] != "/challenge/invite/K7Q2M9XA" ||
			request.GetData()["type"] != "SOLO_INVITE" || len(request.GetChannels()) != 2 ||
			request.GetChannels()[0] != "IN_APP" || request.GetChannels()[1] != "PUSH" {
			t.Fatalf("notification: got %v", &request)
		}
	}
}
