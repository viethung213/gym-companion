package command

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/social/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/social/domain/derror"
	"github.com/viethung213/gym-companion/internal/social/domain/entity"
	"github.com/viethung213/gym-companion/internal/social/domain/event"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
)

type memSponsoredRepo struct {
	items map[string]*aggregate.FeedItem
}

func (r *memSponsoredRepo) Create(_ context.Context, item *aggregate.FeedItem) error {
	r.items[item.ID()] = item
	return nil
}

func (r *memSponsoredRepo) GetByID(_ context.Context, id string) (*aggregate.FeedItem, error) {
	return r.items[id], nil
}

func (r *memSponsoredRepo) Update(_ context.Context, item *aggregate.FeedItem) error {
	r.items[item.ID()] = item
	return nil
}

func (r *memSponsoredRepo) ListSponsoredByUser(_ context.Context, userID string) ([]*aggregate.FeedItem, error) {
	var out []*aggregate.FeedItem
	for _, it := range r.items {
		if it.UserID() == userID && it.ItemType() == vo.ItemTypeSponsored {
			out = append(out, it)
		}
	}
	return out, nil
}

func (r *memSponsoredRepo) ListRunningSponsored(context.Context, time.Time, int) ([]*aggregate.FeedItem, error) {
	return nil, nil
}

func sponsoredNow() time.Time { return time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC) }

func adInput(title string) *SponsoredPostInput {
	return &SponsoredPostInput{
		Title: title, CoverImageURL: "https://cdn.example.com/a.jpg", CTALabel: "Shop now",
		CTAURL: "https://shop.example.com", PromoCode: "FITAI30",
	}
}

type sponsoredFixture struct {
	repo   *memSponsoredRepo
	events *mockEventRecorder
	create *CreateSponsoredPostHandler
	update *UpdateSponsoredPostHandler
	end    *EndSponsoredPostHandler
}

func newSponsoredFixture() *sponsoredFixture {
	f := &sponsoredFixture{repo: &memSponsoredRepo{items: map[string]*aggregate.FeedItem{}}, events: &mockEventRecorder{}}
	users := &mockUserSnapshotRepo{users: map[string]*entity.UserSnapshot{
		"brand-1": entity.NewUserSnapshot("brand-1", "Gym Brand", "https://img/b.png", "brand", sponsoredNow()),
		"brand-2": entity.NewUserSnapshot("brand-2", "Other Brand", "", "brand", sponsoredNow()),
		"user-1":  entity.NewUserSnapshot("user-1", "Athlete", "", "user", sponsoredNow()),
	}}
	clock := sponsoredNow
	f.create = NewCreateSponsoredPostHandler(f.repo, users, f.events, &mockTxManager{}, clock)
	f.update = NewUpdateSponsoredPostHandler(f.repo, users, &mockTxManager{}, clock)
	f.end = NewEndSponsoredPostHandler(f.repo, users, &mockTxManager{}, clock)
	return f
}

func published(events []any) []*event.SponsoredPostPublishedEvent {
	var out []*event.SponsoredPostPublishedEvent
	for _, e := range events {
		if p, ok := e.(*event.SponsoredPostPublishedEvent); ok {
			out = append(out, p)
		}
	}
	return out
}

func TestCreateSponsored_RefusesNonBrand(t *testing.T) {
	f := newSponsoredFixture()
	for _, who := range []string{"user-1", "ghost"} {
		if _, err := f.create.Handle(context.Background(), who, adInput("Sale")); !errors.Is(err, derror.ErrUnauthorized) {
			t.Errorf("%s: err = %v, want ErrUnauthorized", who, err)
		}
	}
	if len(f.repo.items) != 0 || len(f.events.recorded) != 0 {
		t.Fatal("a refused ad must leave no item and no event")
	}
}

func TestCreateSponsored_InvalidContentRefused(t *testing.T) {
	f := newSponsoredFixture()
	in := adInput("Sale")
	in.CTAURL = "javascript:alert(1)"
	if _, err := f.create.Handle(context.Background(), "brand-1", in); !errors.Is(err, derror.ErrInvalidSponsoredContent) {
		t.Fatalf("err = %v, want ErrInvalidSponsoredContent", err)
	}
}

func TestCreateSponsored_SavesAndAnnouncesOnce(t *testing.T) {
	f := newSponsoredFixture()
	res, err := f.create.Handle(context.Background(), "brand-1", adInput("Winter sale"))
	if err != nil {
		t.Fatal(err)
	}
	item := f.repo.items[res.Item.ID()]
	if item == nil || item.ItemType() != vo.ItemTypeSponsored || item.Sponsored().PromoCode() != "FITAI30" {
		t.Fatalf("saved item = %+v", item)
	}
	if res.UserName != "Gym Brand" {
		t.Errorf("author name = %q", res.UserName)
	}
	evs := published(f.events.recorded)
	if len(evs) != 1 || evs[0].PostID != item.ID() || evs[0].BrandName != "Gym Brand" || evs[0].Title != "Winter sale" {
		t.Fatalf("events = %+v, want one SponsoredPostPublished", f.events.recorded)
	}
}

func TestUpdateSponsored_OnlyAuthorAndNoNewAnnouncement(t *testing.T) {
	f := newSponsoredFixture()
	res, _ := f.create.Handle(context.Background(), "brand-1", adInput("Old"))
	f.events.recorded = nil

	if _, err := f.update.Handle(context.Background(), "brand-2", res.Item.ID(), adInput("Hijack")); !errors.Is(err, derror.ErrUnauthorized) {
		t.Errorf("another brand: err = %v, want ErrUnauthorized", err)
	}
	upd, err := f.update.Handle(context.Background(), "brand-1", res.Item.ID(), adInput("New"))
	if err != nil {
		t.Fatal(err)
	}
	if upd.Item.Sponsored().Title() != "New" || f.repo.items[res.Item.ID()].Sponsored().Title() != "New" {
		t.Error("update not saved")
	}
	if len(f.events.recorded) != 0 {
		t.Errorf("editing announces nothing, got %v", f.events.recorded)
	}
	if _, err := f.update.Handle(context.Background(), "brand-1", "missing", adInput("x")); !errors.Is(err, derror.ErrPostNotFound) {
		t.Errorf("missing ad: err = %v, want ErrPostNotFound", err)
	}
}

func TestEndSponsored_StopsRunning(t *testing.T) {
	f := newSponsoredFixture()
	res, _ := f.create.Handle(context.Background(), "brand-1", adInput("Sale"))
	if _, err := f.end.Handle(context.Background(), "brand-2", res.Item.ID()); !errors.Is(err, derror.ErrUnauthorized) {
		t.Errorf("another brand: err = %v, want ErrUnauthorized", err)
	}
	ended, err := f.end.Handle(context.Background(), "brand-1", res.Item.ID())
	if err != nil {
		t.Fatal(err)
	}
	if ended.Item.Sponsored().Running(sponsoredNow().Add(time.Second)) {
		t.Error("an ended ad must stop running")
	}
}
