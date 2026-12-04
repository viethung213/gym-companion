package event_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	domainEvent "github.com/viethung213/gym-companion/internal/auth/domain/event"
	infraEvent "github.com/viethung213/gym-companion/internal/auth/infrastructure/event"
	notificationv1event "github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/notification/v1/event"
	"google.golang.org/protobuf/encoding/protojson"
)

func unpackNotification(t *testing.T, ev domainEvent.BrandRequestReviewedEvent) (*infraEvent.OutboxRecordData, *notificationv1event.NormalPriorityNotificationRequested) {
	t.Helper()
	rec, err := infraEvent.PackCloudEvent(ev)
	if err != nil {
		t.Fatalf("PackCloudEvent failed: %v", err)
	}
	var envelope infraEvent.CloudEventEnvelope
	if err := json.Unmarshal(rec.Payload, &envelope); err != nil {
		t.Fatalf("unmarshal envelope: %v", err)
	}
	var n notificationv1event.NormalPriorityNotificationRequested
	if err := protojson.Unmarshal(envelope.Data, &n); err != nil {
		t.Fatalf("unmarshal notification: %v", err)
	}
	return rec, &n
}

func TestPackCloudEvent_BrandApproved_NotifiesTheApplicant(t *testing.T) {
	rec, n := unpackNotification(t, domainEvent.BrandRequestReviewedEvent{
		UserID: "usr-9", BrandName: "FitGear", Approved: true, ReviewedAt: time.Now().UTC(),
	})

	if rec.EventType != "contracts.generic.notification.v1.event.NormalPriorityNotificationRequested" {
		t.Fatalf("got event type %s", rec.EventType)
	}
	if rec.PartitionKey != "usr-9" || n.GetTarget().GetUserId() != "usr-9" {
		t.Fatalf("notification must target the applicant, got %q / %q", rec.PartitionKey, n.GetTarget().GetUserId())
	}
	if !strings.Contains(n.GetTitle(), "approved") || !strings.Contains(n.GetBody(), "FitGear") {
		t.Fatalf("unexpected copy: %q / %q", n.GetTitle(), n.GetBody())
	}
	if n.GetData()["type"] != "BRAND_REQUEST_APPROVED" || n.GetData()["url"] != "/partner/login" {
		t.Fatalf("unexpected data: %v", n.GetData())
	}
	if strings.Join(n.GetChannels(), ",") != "IN_APP,PUSH" {
		t.Fatalf("expected the inbox and a push, got %v", n.GetChannels())
	}
}

func TestPackCloudEvent_BrandRejected_CarriesTheReason(t *testing.T) {
	_, n := unpackNotification(t, domainEvent.BrandRequestReviewedEvent{
		UserID: "usr-9", BrandName: "FitGear", Reason: "Missing business licence", ReviewedAt: time.Now().UTC(),
	})

	if !strings.Contains(n.GetTitle(), "not approved") || !strings.Contains(n.GetBody(), "Missing business licence") {
		t.Fatalf("unexpected copy: %q / %q", n.GetTitle(), n.GetBody())
	}
	if n.GetData()["type"] != "BRAND_REQUEST_REJECTED" || n.GetData()["url"] != "/partner#register" {
		t.Fatalf("unexpected data: %v", n.GetData())
	}
}
