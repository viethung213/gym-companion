package mobilefixture_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/gateway/testsupport/mobilefixture"
	authmessage "github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/auth/v1/message"
	authservice "github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/auth/v1/service"
	notificationmessage "github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/notification/v1/message"
	notificationservice "github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/notification/v1/service"
	gamificationmessage "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/gamification/v1/message"
	gamificationservice "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/gamification/v1/service"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestFixtureActivityOverNativeTLS(t *testing.T) {
	server, err := mobilefixture.Start(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := server.Close(); err != nil {
			t.Error(err)
		}
	})
	encoded, err := os.ReadFile(server.CAFile)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(encoded) {
		t.Fatal("fixture CA is invalid")
	}
	connection, err := grpc.NewClient(strings.TrimPrefix(server.URL, "https://"), grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12})))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := connection.Close(); err != nil {
			t.Error(err)
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	notifications := notificationservice.NewNotificationServiceClient(connection)
	gamification := gamificationservice.NewGamificationServiceClient(connection)
	if _, err := notifications.ListNotifications(ctx, &notificationmessage.ListNotificationsRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("got error %v, want unauthenticated inbox", err)
	}
	if _, err := gamification.GetWallet(ctx, &gamificationmessage.GetWalletRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("got error %v, want unauthenticated wallet", err)
	}
	tokens, err := authservice.NewAuthServiceClient(connection).Login(ctx, &authmessage.LoginRequest{Identifier: mobilefixture.Identifier, Password: mobilefixture.Password})
	if err != nil {
		t.Fatal(err)
	}
	ctx = metadata.NewOutgoingContext(ctx, metadata.Pairs("authorization", "Bearer "+tokens.GetAccessToken()))
	first, err := notifications.ListNotifications(ctx, &notificationmessage.ListNotificationsRequest{Limit: 20})
	if err != nil || len(first.GetNotifications()) != 20 || first.GetTotalCount() != 23 {
		t.Fatalf("got first page %v, error %v; want 20 of 23", first, err)
	}
	second, err := notifications.ListNotifications(ctx, &notificationmessage.ListNotificationsRequest{Limit: 20, Offset: 20})
	if err != nil || len(second.GetNotifications()) != 3 {
		t.Fatalf("got second page %v, error %v; want 3", second, err)
	}
	_, err = notifications.MarkNotificationAsRead(ctx, &notificationmessage.MarkNotificationAsReadRequest{NotificationId: first.GetNotifications()[0].GetNotificationId()})
	if err != nil {
		t.Fatal(err)
	}
	read, err := notifications.ListNotifications(ctx, &notificationmessage.ListNotificationsRequest{Limit: 1})
	if err != nil || len(read.GetNotifications()) != 1 || !read.GetNotifications()[0].GetIsRead() {
		t.Fatalf("got read state %v, error %v", read, err)
	}
	_, err = notifications.MarkNotificationAsRead(ctx, &notificationmessage.MarkNotificationAsReadRequest{NotificationId: "all"})
	if err != nil {
		t.Fatal(err)
	}
	readAll, err := notifications.ListNotifications(ctx, &notificationmessage.ListNotificationsRequest{Offset: 20})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range readAll.GetNotifications() {
		if !item.GetIsRead() {
			t.Fatalf("got unread item %s after marking all", item.GetNotificationId())
		}
	}
	_, err = notifications.UpdateNotificationSettings(ctx, &notificationmessage.UpdateNotificationSettingsRequest{EnableEmail: true})
	if err != nil {
		t.Fatal(err)
	}
	settings, err := notifications.GetNotificationSettings(ctx, &notificationmessage.GetNotificationSettingsRequest{})
	if err != nil || settings.GetEnablePush() || !settings.GetEnableEmail() || settings.GetQuietHoursStart() != "" || settings.GetUserId() != tokens.GetUserId() {
		t.Fatalf("got settings %v, error %v", settings, err)
	}
	xp, err := gamification.GetMyXp(ctx, &gamificationmessage.GetMyXpRequest{})
	if err != nil || xp.GetXpSummary().GetXp() != 438 {
		t.Fatalf("got XP %v, error %v", xp, err)
	}
	streak, err := gamification.GetStreak(ctx, &gamificationmessage.GetStreakRequest{})
	if err != nil || streak.GetStreakSummary().GetCurrentStreak() != 3 {
		t.Fatalf("got streak %v, error %v", streak, err)
	}
	wallet, err := gamification.GetWallet(ctx, &gamificationmessage.GetWalletRequest{})
	if err != nil || wallet.GetBalance() != 9007199254740993 {
		t.Fatalf("got wallet %v, error %v; want lossless int64", wallet, err)
	}
	badges, err := gamification.GetMyBadges(ctx, &gamificationmessage.GetMyBadgesRequest{})
	if err != nil || badges.GetTotalUnlocked() != 1 || len(badges.GetBadges()) != 2 {
		t.Fatalf("got badges %v, error %v", badges, err)
	}
	ranking, err := gamification.GetGlobalLeaderboard(ctx, &gamificationmessage.GetGlobalLeaderboardRequest{Limit: 50})
	if err != nil || ranking.GetMyStanding().GetRank() != 53 || len(ranking.GetTopEntries()) != 2 {
		t.Fatalf("got ranking %v, error %v", ranking, err)
	}
}
