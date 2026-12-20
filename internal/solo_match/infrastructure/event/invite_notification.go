package event

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	notificationpb "github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/notification/v1/event"
	"github.com/viethung213/gym-companion/internal/solo_match/application/port"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/entity"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const InviteNotificationEventType = "contracts.generic.notification.v1.normalPriorityNotificationRequested"

type InviteOutbox interface {
	Save(ctx context.Context, record *port.OutboxRecord) error
}

type InviteNotifier struct {
	outbox InviteOutbox
}

func NewInviteNotifier(outbox InviteOutbox) *InviteNotifier {
	return &InviteNotifier{outbox: outbox}
}

func (n *InviteNotifier) QueueInviteNotification(
	ctx context.Context, invite *entity.Invite, inviterName string,
) error {
	createdAt := invite.CreatedAt.UTC()
	key := "solo-invite:" + invite.InviterID + ":" + invite.Code + ":" + createdAt.Format(time.RFC3339Nano)
	eventID := uuid.NewSHA1(uuid.NameSpaceOID, []byte(key)).String()
	data, err := protojson.Marshal(&notificationpb.NormalPriorityNotificationRequested{
		Target: &notificationpb.NotificationTarget{
			Recipient: &notificationpb.NotificationTarget_UserId{UserId: invite.InviteeID},
		},
		Title: inviterName + " challenged you to a solo match",
		Body:  "Open the invitation to accept the challenge.",
		Data: map[string]string{
			"type": "SOLO_INVITE",
			"url":  "/challenge/invite/" + invite.Code,
		},
		Channels:    []string{"IN_APP", "PUSH"},
		RequestedAt: timestamppb.New(createdAt),
	})
	if err != nil {
		return fmt.Errorf("encode solo invite notification: %w", err)
	}
	payload, err := json.Marshal(CloudEventEnvelope{
		SpecVersion: "1.0", ID: eventID, Source: "services/solo-match-service",
		Type: InviteNotificationEventType, Time: createdAt.Format(time.RFC3339),
		DataContentType: "application/json", Data: data,
	})
	if err != nil {
		return fmt.Errorf("encode solo invite notification envelope: %w", err)
	}
	return n.outbox.Save(ctx, &port.OutboxRecord{
		EventID: eventID, AggregateType: "SoloInvite", AggregateID: invite.InviterID,
		EventType: InviteNotificationEventType, Payload: payload,
		PartitionKey: invite.InviteeID, CreatedAt: createdAt,
	})
}
