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
	workoutmessage "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/workout_execution/v1/message"
	workoutservice "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/workout_execution/v1/service"
	authmessage "github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/auth/v1/message"
	authservice "github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/auth/v1/service"
	exercisemessage "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/exercise/v1/message"
	exerciseservice "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/exercise/v1/service"
	profilemessage "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/profile/v1/message"
	profileservice "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/profile/v1/service"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestFixtureNativeRPCsOverTLSProxy(t *testing.T) {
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
	connection, err := grpc.NewClient(strings.TrimPrefix(server.URL, "https://"),
		grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12})))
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
	client := authservice.NewAuthServiceClient(connection)
	tokens, err := client.Login(ctx, &authmessage.LoginRequest{Identifier: mobilefixture.Identifier, Password: mobilefixture.Password})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Logout(ctx, &authmessage.LogoutRequest{RefreshToken: tokens.GetRefreshToken()})
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("got error %v, want bearer rejection", err)
	}
	ctx = metadata.NewOutgoingContext(ctx, metadata.Pairs("authorization", "Bearer "+tokens.GetAccessToken()))
	profiles := profileservice.NewProfileServiceClient(connection)
	_, err = profiles.SaveHealthProfile(ctx, &profilemessage.SaveHealthProfileRequest{WeightKg: 75, FinishOnboarding: true})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := profiles.GetProfile(ctx, &profilemessage.GetProfileRequest{})
	if err != nil || profile.GetWeightKg() != 75 || profile.GetOnboardingFinishedAt() == "" {
		t.Fatalf("got profile %v, error %v; want saved fixture profile", profile, err)
	}
	exercises, err := exerciseservice.NewExerciseServiceClient(connection).SearchExercises(ctx, &exercisemessage.SearchExercisesRequest{})
	if err != nil || len(exercises.GetExercises()) != 1 || exercises.GetExercises()[0].GetName() != "Squat · tập chậm" {
		t.Fatalf("got exercises %+v, error %v; want UTF-8 fixture exercise", exercises, err)
	}
	workouts := workoutservice.NewWorkoutExecutionServiceClient(connection)
	stream, err := workouts.StreamSoloMatchTracking(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"xin chào", "second"} {
		if err := stream.Send(&workoutmessage.StreamSoloMatchTrackingRequest{Payload: &workoutmessage.StreamSoloMatchTrackingRequest_Abort{Abort: &workoutmessage.SoloTrackingAbort{Reason: value}}}); err != nil {
			t.Fatal(err)
		}
		response, err := stream.Recv()
		if err != nil || response.GetRepPhase() != value {
			t.Fatalf("got response %+v, error %v", response, err)
		}
	}
	if err := stream.CloseSend(); err != nil {
		t.Fatal(err)
	}
	invalid, err := workouts.StreamSoloMatchTracking(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := invalid.Send(&workoutmessage.StreamSoloMatchTrackingRequest{Payload: &workoutmessage.StreamSoloMatchTrackingRequest_Abort{Abort: &workoutmessage.SoloTrackingAbort{Reason: "invalid"}}}); err != nil {
		t.Fatal(err)
	}
	_, err = invalid.Recv()
	if status.Code(err) != codes.FailedPrecondition || !strings.Contains(status.Convert(err).Message(), "form không hợp lệ") {
		t.Fatalf("got early error %v, want FailedPrecondition with UTF-8", err)
	}
	result, err := client.Logout(ctx, &authmessage.LogoutRequest{RefreshToken: tokens.GetRefreshToken()})
	if err != nil || !result.GetSuccess() {
		t.Fatalf("got logout %+v, error %v", result, err)
	}
}

func TestFixtureRejectsExternalListener(t *testing.T) {
	if _, err := mobilefixture.Start(t.TempDir(), "0.0.0.0:8443"); err == nil {
		t.Fatal("external listener accepted")
	}
}
