package grpc_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	socialv1message "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/social/v1/message"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"github.com/viethung213/gym-companion/internal/social/application/command"
	"github.com/viethung213/gym-companion/internal/social/application/query"
	"github.com/viethung213/gym-companion/internal/social/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/social/domain/entity"
	"github.com/viethung213/gym-companion/internal/social/domain/vo"
	socialGRPC "github.com/viethung213/gym-companion/internal/social/transport/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type adRepo struct {
	items map[string]*aggregate.FeedItem
}

func (r *adRepo) Create(_ context.Context, it *aggregate.FeedItem) error {
	r.items[it.ID()] = it
	return nil
}
func (r *adRepo) GetByID(_ context.Context, id string) (*aggregate.FeedItem, error) {
	return r.items[id], nil
}
func (r *adRepo) Update(_ context.Context, it *aggregate.FeedItem) error {
	r.items[it.ID()] = it
	return nil
}
func (r *adRepo) ListSponsoredByUser(_ context.Context, userID string) ([]*aggregate.FeedItem, error) {
	var out []*aggregate.FeedItem
	for _, it := range r.items {
		if it.UserID() == userID {
			out = append(out, it)
		}
	}
	return out, nil
}
func (r *adRepo) ListRunningSponsored(context.Context, time.Time, int) ([]*aggregate.FeedItem, error) {
	return nil, nil
}

type mockUserSnapshotRepoForAds struct {
	users map[string]*entity.UserSnapshot
}

func (m *mockUserSnapshotRepoForAds) GetByID(_ context.Context, id string) (*entity.UserSnapshot, error) {
	return m.users[id], nil
}
func (m *mockUserSnapshotRepoForAds) GetByIDs(context.Context, []string) (map[string]*entity.UserSnapshot, error) {
	return m.users, nil
}
func (m *mockUserSnapshotRepoForAds) Upsert(context.Context, *entity.UserSnapshot) error { return nil }
func (m *mockUserSnapshotRepoForAds) UpsertIdentity(context.Context, string, string, string) error {
	return nil
}
func (m *mockUserSnapshotRepoForAds) UpdateRole(context.Context, string, string) error { return nil }
func (m *mockUserSnapshotRepoForAds) UpdateFollowCounts(context.Context, string, string, int) error {
	return nil
}
func (m *mockUserSnapshotRepoForAds) SearchUsers(context.Context, string, string, int, string) ([]*entity.UserSnapshot, string, int32, error) {
	return nil, "", 0, nil
}

type noEvents struct{}

func (noEvents) RecordEvents(context.Context, []any) error  { return nil }
func (noEvents) PublishEvents(context.Context, []any) error { return nil }

type adSigner struct{}

func (adSigner) PresignImageUpload(_ context.Context, key, _ string) (string, string, error) {
	return "https://up/" + key, "https://cdn/" + key, nil
}

func sponsoredHandler() *socialGRPC.GRPCHandler {
	now := func() time.Time { return time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC) }
	repo := &adRepo{items: map[string]*aggregate.FeedItem{}}
	users := &mockUserSnapshotRepoForAds{users: map[string]*entity.UserSnapshot{
		"brand-1": entity.NewUserSnapshot("brand-1", "Gym Brand", "", "brand", time.Time{}),
		"user-1":  entity.NewUserSnapshot("user-1", "Athlete", "", "user", time.Time{}),
	}}
	h := &socialGRPC.GRPCHandler{}
	return h.WithSponsoredPosts(socialGRPC.SponsoredHandlers{
		Create: command.NewCreateSponsoredPostHandler(repo, users, noEvents{}, &mockTx{}, now),
		Update: command.NewUpdateSponsoredPostHandler(repo, users, &mockTx{}, now),
		End:    command.NewEndSponsoredPostHandler(repo, users, &mockTx{}, now),
		List:   query.NewListMySponsoredPostsHandler(repo, users, now),
	}).WithImageUpload(command.NewCreateImageUploadHandler(adSigner{}))
}

func adRequest(ctaURL string) *socialv1message.CreateSponsoredPostRequest {
	return &socialv1message.CreateSponsoredPostRequest{Input: &socialv1message.SponsoredPostInput{
		Title: "Winter sale", CoverImageUrl: "https://cdn.example.com/a.jpg", CtaLabel: "Shop now",
		CtaUrl: ctaURL, PromoCode: "FITAI30",
		EndsAt: timestamppb.New(time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)),
	}}
}

func connectCode(err error) connect.Code {
	var ce *connect.Error
	if errors.As(err, &ce) {
		return ce.Code()
	}
	return 0
}

func TestSponsoredRPC_CreateMapsContent(t *testing.T) {
	h := sponsoredHandler()
	ctx := middleware.WithActor(context.Background(), "brand-1", "BRAND")
	res, err := h.CreateSponsoredPost(ctx, adRequest("https://shop.example.com"))
	if err != nil {
		t.Fatal(err)
	}
	it := res.GetItem()
	s := it.GetSponsored()
	if it.GetItemType() != socialv1message.FeedItemType_FEED_ITEM_TYPE_SPONSORED || it.GetAuthorName() != "Gym Brand" {
		t.Errorf("item = %v", it)
	}
	if s.GetTitle() != "Winter sale" || s.GetCtaUrl() != "https://shop.example.com" || s.GetPromoCode() != "FITAI30" ||
		!s.GetRunning() || s.GetEndsAt().AsTime().Day() != 5 {
		t.Errorf("sponsored = %v", s)
	}

	list, err := h.ListMySponsoredPosts(ctx, &socialv1message.ListMySponsoredPostsRequest{})
	if err != nil || len(list.GetItems()) != 1 || list.GetItems()[0].GetSponsored() == nil {
		t.Fatalf("list = %v, %v", list, err)
	}
	ended, err := h.EndSponsoredPost(ctx, &socialv1message.EndSponsoredPostRequest{FeedItemId: it.GetId()})
	if err != nil || ended.GetItem().GetSponsored().GetRunning() {
		t.Fatalf("end = %v, %v", ended, err)
	}
}

func TestSponsoredRPC_ErrorCodes(t *testing.T) {
	h := sponsoredHandler()
	brandCtx := middleware.WithActor(context.Background(), "brand-1", "BRAND")
	userCtx := middleware.WithActor(context.Background(), "user-1", "USER")

	if _, err := h.CreateSponsoredPost(brandCtx, adRequest("javascript:alert(1)")); connectCode(err) != connect.CodeInvalidArgument {
		t.Errorf("bad link: %v, want InvalidArgument", err)
	}
	if _, err := h.CreateSponsoredPost(userCtx, adRequest("https://shop.example.com")); connectCode(err) != connect.CodePermissionDenied {
		t.Errorf("non-partner: %v, want PermissionDenied", err)
	}
	if _, err := h.CreateSponsoredPost(context.Background(), adRequest("https://shop.example.com")); connectCode(err) != connect.CodeUnauthenticated {
		t.Errorf("anonymous: %v, want Unauthenticated", err)
	}
	if _, err := h.EndSponsoredPost(brandCtx, &socialv1message.EndSponsoredPostRequest{FeedItemId: "nope"}); connectCode(err) != connect.CodeNotFound {
		t.Errorf("missing ad: %v, want NotFound", err)
	}
	for _, ctx := range []context.Context{brandCtx, userCtx} {
		up, err := h.CreateImageUpload(ctx, &socialv1message.CreateImageUploadRequest{FileName: "a.png", ContentType: "image/png"})
		if err != nil || up.GetUploadUrl() == "" || up.GetPublicUrl() == "" {
			t.Errorf("upload = %v, %v", up, err)
		}
	}
	old, err := h.CreateSponsoredImageUpload(userCtx, &socialv1message.CreateSponsoredImageUploadRequest{FileName: "a.png", ContentType: "image/png"})
	if err != nil || old.GetUploadUrl() == "" || old.GetPublicUrl() == "" {
		t.Errorf("deprecated upload = %v, %v", old, err)
	}
	if _, err := h.CreateImageUpload(context.Background(), &socialv1message.CreateImageUploadRequest{FileName: "a.png", ContentType: "image/png"}); connectCode(err) != connect.CodeUnauthenticated {
		t.Errorf("anonymous upload: %v, want Unauthenticated", err)
	}
}

func TestMapFeedItem_SponsoredFromFeed(t *testing.T) {
	c := vo.RestoreSponsoredContent("Sale", "https://cdn/a.jpg", "Shop", "https://shop", "", "", nil)
	dto := &query.FeedItemDTO{ID: "ad-1", ItemType: "SPONSORED", Sponsored: &query.SponsoredDTO{Content: c, Running: true}}
	pb := socialGRPC.MapFeedItemDTOToProto(dto)
	if pb.GetItemType() != socialv1message.FeedItemType_FEED_ITEM_TYPE_SPONSORED || pb.GetSponsored().GetTitle() != "Sale" {
		t.Errorf("proto = %v", pb)
	}
}
