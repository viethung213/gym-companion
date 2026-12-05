package test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/viethung213/gym-companion/internal/gamification"
	"github.com/viethung213/gym-companion/internal/gamification/application/query"
	"github.com/viethung213/gym-companion/internal/gamification/infrastructure/persistence"
	gamgrpc "github.com/viethung213/gym-companion/internal/gamification/transport/grpc"
	solopb "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/solo_match/v1/message"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/core/solo_match/v1/service/solomatchv1serviceconnect"
	socialpb "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/social/v1/message"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/social/v1/service/socialv1serviceconnect"
	"github.com/viethung213/gym-companion/internal/shared/database"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestShopBrowserFixture(t *testing.T) {
	port := os.Getenv("FITAI_SHOP_BROWSER_PORT")
	if port == "" {
		t.Skip("manual browser fixture requires FITAI_SHOP_BROWSER_PORT")
	}
	f := newShopFixture(t)
	a := f.seed(t, 5, time.Now().UTC().Format(time.DateOnly), 100)
	b := f.seed(t, 1, time.Now().UTC().Format(time.DateOnly), 15)
	gormDB, err := database.OpenGorm(f.db, nil)
	mustShop(t, err)

	server := connect.NewServer()
	gamification.RegisterConnectHandler(server, gamgrpc.NewHandler(nil, nil,
		query.NewGetStreakHandler(f.streaks).WithDayClosing(), nil, nil, nil,
	).WithShop(f.shop).WithWalletHandlers(
		query.NewGetWalletHandler(persistence.NewGormUserWalletRepository(gormDB)), nil, nil, nil,
	))
	socialv1serviceconnect.RegisterSocialServiceHandler(server, browserShopSocial{author: a})
	solomatchv1serviceconnect.RegisterSoloMatchServiceHandler(server, browserShopSolo{author: a, viewer: b})
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	fixture := http.Server{
		ReadHeaderTimeout: time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			var id string
			switch req.Header.Get("Authorization") {
			case "Bearer shop-check-a":
				id = a
			case "Bearer shop-check-b":
				id = b
			default:
				http.Error(w, "test session is missing", http.StatusUnauthorized)
				return
			}
			ctx := context.WithValue(req.Context(), middleware.UserIDKey, id)
			mux.ServeHTTP(w, req.WithContext(ctx))
		}),
	}
	listener, err := net.Listen("tcp", "127.0.0.1:"+port)
	mustShop(t, err)
	defer listener.Close()
	t.Logf("Shop browser fixture at %s. Author %s, viewer %s", listener.Addr(), a, b)
	if err := fixture.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		mustShop(t, err)
	}
}

type browserShopSocial struct {
	socialv1serviceconnect.UnimplementedSocialServiceHandler
	author string
}

func (s browserShopSocial) GetSocialSummary(_ context.Context, req *socialpb.GetSocialSummaryRequest) (*socialpb.GetSocialSummaryResponse, error) {
	name := "Viewer"
	if req.GetUserId() == s.author {
		name = "Minh Anh"
	}
	return &socialpb.GetSocialSummaryResponse{UserId: req.GetUserId(), FullName: name, Role: "ATHLETE"}, nil
}

func (s browserShopSocial) GetActivityFeed(context.Context, *socialpb.GetActivityFeedRequest) (*socialpb.GetActivityFeedResponse, error) {
	return &socialpb.GetActivityFeedResponse{Items: []*socialpb.FeedItem{s.post()}}, nil
}

func (s browserShopSocial) GetUserProfileFeed(context.Context, *socialpb.GetUserProfileFeedRequest) (*socialpb.GetUserProfileFeedResponse, error) {
	return &socialpb.GetUserProfileFeedResponse{Items: []*socialpb.FeedItem{s.post()}}, nil
}

func (s browserShopSocial) GetFeedItem(_ context.Context, req *socialpb.GetFeedItemRequest) (*socialpb.GetFeedItemResponse, error) {
	post := s.post()
	if req.GetFeedItemId() != post.GetId() {
		return nil, connect.NewError(connect.CodeNotFound, "test post not found")
	}
	return &socialpb.GetFeedItemResponse{Item: post}, nil
}

func (s browserShopSocial) ListComments(_ context.Context, req *socialpb.ListCommentsRequest) (*socialpb.ListCommentsResponse, error) {
	if req.GetFeedItemId() != s.post().GetId() {
		return nil, connect.NewError(connect.CodeNotFound, "test post not found")
	}
	return &socialpb.ListCommentsResponse{}, nil
}

func (s browserShopSocial) post() *socialpb.FeedItem {
	return &socialpb.FeedItem{
		Id: "shop-check-post", UserId: s.author, AuthorName: "Minh Anh", Caption: "Local FitCoins smoke test",
		Visibility: "PUBLIC", CreatedAt: timestamppb.Now(),
	}
}

type browserShopSolo struct {
	solomatchv1serviceconnect.UnimplementedSoloMatchServiceHandler
	author string
	viewer string
}

func (s browserShopSolo) GetMatch(context.Context, *solopb.GetMatchRequest) (*solopb.GetMatchResponse, error) {
	return &solopb.GetMatchResponse{Match: &solopb.SoloMatchView{
		MatchId: "shop-check-match", Status: "COMPLETED", ExerciseName: "Squat", ChallengeType: "REPS",
		WinnerId: s.author, StartedAt: timestamppb.New(time.Now().Add(-time.Minute)), EndedAt: timestamppb.Now(),
		Participants: []*solopb.ParticipantView{
			{User: &solopb.UserSnapshotView{UserId: s.author, DisplayName: "Minh Anh"}, ScoreValue: 15, IsCompleted: true, Result: "WIN"},
			{User: &solopb.UserSnapshotView{UserId: s.viewer, DisplayName: "Viewer"}, ScoreValue: 12, IsCompleted: true, Result: "LOSE"},
		},
	}}, nil
}
