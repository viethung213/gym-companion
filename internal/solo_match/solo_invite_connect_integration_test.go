//go:build integration

package solomatch_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	pb "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/solo_match/v1/message"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/core/solo_match/v1/service/solomatchv1serviceconnect"
	"github.com/viethung213/gym-companion/internal/shared/database"
	"github.com/viethung213/gym-companion/internal/shared/internaltoken"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	solomatch "github.com/viethung213/gym-companion/internal/solo_match"
)

func TestSoloInviteConnect_RecoversExactMatchForBothPlayers(t *testing.T) {
	dsn, addr := os.Getenv("TEST_SOLO_DATABASE_URL"), os.Getenv("TEST_SOLO_REDIS_ADDR")
	if dsn == "" || addr == "" {
		t.Skip("TEST_SOLO_DATABASE_URL and TEST_SOLO_REDIS_ADDR require dedicated test services")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.RunAutoMigrations(ctx, db, "core"); err != nil {
		t.Fatal(err)
	}
	rdb := redis.NewClient(&redis.Options{Addr: addr})
	defer rdb.Close()
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Fatal(err)
	}

	handler, shutdown, err := solomatch.Initialize(ctx, solomatch.ModuleDeps{
		DB: db, RedisClient: rdb, ExerciseServer: mockTestExerciseCaller{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer shutdown()
	secret := uuid.NewString()
	connectServer := connect.NewServer(
		middleware.NewConnectErrorMappingInterceptor(),
		middleware.NewConnectInternalAuthInterceptor(secret),
	)
	solomatch.RegisterConnectHandler(connectServer, handler)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, connectServer)
	server := httptest.NewServer(mux)
	defer server.Close()
	client := solomatchv1serviceconnect.NewSoloMatchServiceClient(
		connect.NewClient(connecthttp.NewTransport(server.Client(), server.URL)),
	)
	caller := func(parent context.Context, userID, role string) context.Context {
		t.Helper()
		token, err := internaltoken.Generate(userID, role, "solo-invite-test", time.Minute, secret)
		if err != nil {
			t.Fatal(err)
		}
		reqCtx, info := connect.NewClientContext(parent)
		info.RequestHeader().Set(middleware.HeaderInternalToken, token)
		return reqCtx
	}

	inviter, other := uuid.NewString(), uuid.NewString()
	invite, err := client.CreateInvite(caller(ctx, inviter, "USER"), &pb.CreateInviteRequest{})
	if err != nil || invite.GetCode() == "" {
		t.Fatalf("create invite: got %v, %v", invite, err)
	}
	public, err := client.GetInvite(caller(ctx, "guest", "GUEST"), &pb.GetInviteRequest{Code: invite.GetCode()})
	if err != nil || public.GetStatus() != pb.InviteStatus_INVITE_STATUS_OPEN {
		t.Fatalf("public preview: got %v, %v, want OPEN", public, err)
	}
	req := &pb.WatchInviteRequest{Code: invite.GetCode()}
	watchCtx, disconnect := context.WithCancel(ctx)
	stream, err := client.WatchInvite(caller(watchCtx, inviter, "USER"), req)
	if err != nil {
		disconnect()
		t.Fatal(err)
	}
	waiting, err := stream.Receive()
	disconnect()
	if err != nil || waiting.GetWaiting() == nil {
		t.Fatalf("first watch: got %v, %v, want WAITING", waiting, err)
	}
	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}

	type claim struct {
		receiver string
		response *pb.AcceptInviteResponse
		err      error
	}
	start := make(chan struct{})
	claims := make(chan claim, 10)
	for range cap(claims) {
		receiver := uuid.NewString()
		auth := caller(ctx, receiver, "USER")
		go func() {
			<-start
			response, err := client.AcceptInvite(auth, &pb.AcceptInviteRequest{Code: invite.GetCode()})
			claims <- claim{receiver: receiver, response: response, err: err}
		}()
	}
	close(start)
	var winner claim
	succeeded := 0
	for range cap(claims) {
		result := <-claims
		switch connect.CodeOf(result.err) {
		case connect.CodeNotFound:
			continue
		default:
			if result.err != nil {
				t.Fatalf("accept: %v", result.err)
			}
			winner = result
			succeeded++
		}
	}
	if succeeded != 1 {
		t.Fatalf("%d of %d concurrent accept calls succeeded, want 1", succeeded, cap(claims))
	}
	match := winner.response.GetMatch()
	if match.GetSource() != "INVITE" || match.GetCheckInSeconds() != 180 || len(match.GetParticipants()) != 2 {
		t.Fatalf("accepted match: got %v, want 180s INVITE match for two players", match)
	}
	secondWatch, err := client.WatchInvite(caller(ctx, inviter, "USER"), req)
	if err != nil {
		t.Fatal(err)
	}
	defer secondWatch.Close()
	matched, err := secondWatch.Receive()
	if err != nil || matched.GetMatched().GetMatchId() != match.GetMatchId() {
		t.Fatalf("reconnect: got %v, %v, want %s", matched, err, match.GetMatchId())
	}

	var outboxCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM solo_match.outbox WHERE aggregate_id = $1`, match.GetMatchId()).Scan(&outboxCount); err != nil {
		t.Fatal(err)
	}
	if outboxCount != 1 {
		t.Fatalf("created %d outbox records for the match, want 1", outboxCount)
	}

	replay, err := client.AcceptInvite(caller(ctx, winner.receiver, "USER"), &pb.AcceptInviteRequest{Code: invite.GetCode()})
	if err != nil || replay.GetMatch().GetMatchId() != match.GetMatchId() {
		t.Fatalf("accept replay: got %v, %v, want %s", replay, err, match.GetMatchId())
	}
	if _, err := client.AcceptInvite(caller(ctx, other, "USER"), &pb.AcceptInviteRequest{Code: invite.GetCode()}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("accept by another account: got %v, want not found", err)
	}
}
