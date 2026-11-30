package event_test

import (
	"encoding/json"
	"testing"
	"time"

	domainEvent "github.com/viethung213/gym-companion/internal/social/domain/event"
	infraEvent "github.com/viethung213/gym-companion/internal/social/infrastructure/event"
)

func TestPackNotifications_UserFollowed(t *testing.T) {
	ev := &domainEvent.UserFollowedEvent{
		FollowerID:        "user-follower",
		FollowingID:       "user-following",
		FollowerName:      "Alice",
		FollowerAvatarURL: "https://example.com/avatar.png",
		FollowedAt:        time.Now().UTC(),
	}

	records, err := infraEvent.PackNotifications(ev)
	if err != nil {
		t.Fatalf("PackNotifications failed: %v", err)
	}

	if len(records) != 1 {
		t.Fatalf("expected 1 record, got %d", len(records))
	}

	rec := records[0]
	if rec.PartitionKey != "user-following" {
		t.Errorf("got partitionKey %s, want user-following", rec.PartitionKey)
	}
	if rec.AggregateType != "SocialNotification" {
		t.Errorf("got aggregateType %s, want SocialNotification", rec.AggregateType)
	}

	var envelope infraEvent.CloudEventEnvelope
	if err := json.Unmarshal(rec.Payload, &envelope); err != nil {
		t.Fatalf("unmarshal payload failed: %v", err)
	}
	if envelope.SpecVersion != "1.0" {
		t.Errorf("got specversion %s, want 1.0", envelope.SpecVersion)
	}
	if envelope.Source != "services/social-service" {
		t.Errorf("got source %s, want services/social-service", envelope.Source)
	}
}

func TestPackNotifications_SponsoredPublishedIsAnInAppBroadcast(t *testing.T) {
	recs, err := infraEvent.PackNotifications(&domainEvent.SponsoredPostPublishedEvent{
		PostID: "ad-1", BrandID: "brand-1", BrandName: "Gym Brand", Title: "Winter sale", CreatedAt: time.Now().UTC(),
	})
	if err != nil || len(recs) != 1 {
		t.Fatalf("records = %d, err = %v; want one", len(recs), err)
	}
	rec := recs[0]
	if rec.EventType != "contracts.generic.notification.v1.event.NormalPriorityNotificationRequested" || rec.PartitionKey != "broadcast" {
		t.Errorf("type %s key %s", rec.EventType, rec.PartitionKey)
	}
	var env struct {
		Data struct {
			Target struct {
				AllUsers bool `json:"allUsers"`
			} `json:"target"`
			Title    string            `json:"title"`
			Body     string            `json:"body"`
			Channels []string          `json:"channels"`
			Data     map[string]string `json:"data"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Payload, &env); err != nil {
		t.Fatal(err)
	}
	d := env.Data
	if !d.Target.AllUsers {
		t.Error("an ad is announced to every user")
	}
	if len(d.Channels) != 1 || d.Channels[0] != "IN_APP" {
		t.Errorf("channels = %v, want only IN_APP (no push)", d.Channels)
	}
	if d.Title != "Gym Brand just posted a new offer" || d.Body != "Winter sale" {
		t.Errorf("copy = %q / %q", d.Title, d.Body)
	}
	if d.Data["url"] != "/community/posts/ad-1" || d.Data["feedItemId"] != "ad-1" || d.Data["type"] != "SPONSORED_POST" {
		t.Errorf("data = %v", d.Data)
	}
}
