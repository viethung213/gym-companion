package grpc

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	workoutexecutionv1message "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/workout_execution/v1/message"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/core/workout_execution/v1/service/workoutexecutionv1serviceconnect"
	"github.com/viethung213/gym-companion/internal/shared/internaltoken"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/query"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type trainingProgressTestReader struct {
	users []string
	err   error
}

func (r *trainingProgressTestReader) ReadTrainingProgress(
	_ context.Context, window query.TrainingProgressWindow,
) (query.TrainingProgressRecords, error) {
	r.users = append(r.users, window.UserID)
	if r.err != nil {
		return query.TrainingProgressRecords{}, r.err
	}
	week := window.Start.Format(time.DateOnly)
	return query.TrainingProgressRecords{
		Weeks:            []query.TrainingWeekRecord{{WeekStart: week, Sessions: 2, Minutes: 90}},
		SetGroups:        []query.TrainingSetGroup{{WeekStart: week, ExerciseID: "squat", Weight: 100, Reps: 1, Sets: 4}},
		ExerciseSessions: []query.TrainingExerciseSessions{{ExerciseID: "squat", Sessions: 2}},
		LifetimeSessions: 108,
		LifetimeVolumeKg: 438_000,
	}, nil
}

type trainingProgressTestCatalog struct{}

func (trainingProgressTestCatalog) LookupExercises(context.Context, []string) (vo.CatalogExercises, error) {
	return vo.CatalogExercises{"squat": {PrimaryMuscle: "QUADRICEPS"}}, nil
}

type trainingProgressTestZones struct {
	zone *time.Location
	err  error
}

func (z trainingProgressTestZones) UserTimeZone(context.Context, string) (*time.Location, error) {
	return z.zone, z.err
}

func TestGetTrainingProgressConnect_ProfileUnavailable(t *testing.T) {
	progressQuery := query.NewGetTrainingProgressQueryHandler(
		&trainingProgressTestReader{}, trainingProgressTestCatalog{}, trainingProgressTestZones{err: errors.New("profile down")})
	handler := &GRPCHandler{getTrainingProgressQuery: progressQuery}
	ctx := middleware.WithActor(t.Context(), "u1", "User")

	_, err := handler.GetTrainingProgress(ctx, &workoutexecutionv1message.GetTrainingProgressRequest{Weeks: 1})
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("code = %v, want Unavailable so the client can retry", status.Code(err))
	}
}

func TestGetTrainingProgressConnect(t *testing.T) {
	const secret = "training-progress-test-secret"
	reader := &trainingProgressTestReader{}
	progressQuery := query.NewGetTrainingProgressQueryHandler(reader, trainingProgressTestCatalog{}, trainingProgressTestZones{zone: time.UTC})
	handler := NewConnectWorkoutExecutionHandler(&GRPCHandler{getTrainingProgressQuery: progressQuery})
	server := connect.NewServer(middleware.NewConnectInternalAuthInterceptor(secret))
	workoutexecutionv1serviceconnect.RegisterWorkoutExecutionServiceHandler(server, handler)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	httpServer := httptest.NewServer(mux)
	t.Cleanup(httpServer.Close)
	client := workoutexecutionv1serviceconnect.NewWorkoutExecutionServiceClient(
		connect.NewClient(connecthttp.NewTransport(httpServer.Client(), httpServer.URL)))

	call := func(t *testing.T, id, role string, weeks int32) (*workoutexecutionv1message.GetTrainingProgressResponse, error) {
		t.Helper()
		ctx, info := connect.NewClientContext(t.Context())
		if id != "" {
			token, err := internaltoken.Generate(id, role, "training-progress-test", time.Minute, secret)
			if err != nil {
				t.Fatal(err)
			}
			info.RequestHeader().Set(middleware.HeaderInternalToken, token)
		}
		return client.GetTrainingProgress(ctx, &workoutexecutionv1message.GetTrainingProgressRequest{Weeks: weeks})
	}

	for _, tt := range []struct {
		name  string
		id    string
		role  string
		weeks int32
		want  connect.Code
	}{
		{name: "missing token", weeks: 12, want: connect.CodeUnauthenticated},
		{name: "guest", id: "guest", role: "anonymous", weeks: 12, want: connect.CodeUnauthenticated},
		{name: "no weeks", id: "user-a", role: "User", weeks: 0, want: connect.CodeInvalidArgument},
		{name: "too many weeks", id: "user-a", role: "User", weeks: 27, want: connect.CodeInvalidArgument},
	} {
		t.Run(tt.name, func(t *testing.T) {
			res, err := call(t, tt.id, tt.role, tt.weeks)
			if res != nil || connect.CodeOf(err) != tt.want {
				t.Errorf("response = %v, error = %v, want %s", res, err, tt.want)
			}
			if len(reader.users) != 0 {
				t.Errorf("rejected request read storage for %v", reader.users)
			}
		})
	}

	t.Run("a user reads only their own progress", func(t *testing.T) {
		res, err := call(t, "user-a", "User", 12)
		if err != nil {
			t.Fatal(err)
		}
		if len(reader.users) != 1 || reader.users[0] != "user-a" {
			t.Fatalf("storage read for %v, want only the caller", reader.users)
		}
		weeks := res.GetWeeks()
		if len(weeks) != 12 || weeks[0].GetSessions() != 2 || weeks[0].GetSets() != 4 || weeks[0].GetMinutes() != 90 {
			t.Fatalf("weeks = %v", weeks)
		}
		muscle := weeks[0].GetMuscleSets()
		if len(muscle) != 1 || muscle[0].GetMuscleGroup() != "QUADRICEPS" || muscle[0].GetSets() != 4 {
			t.Errorf("muscle sets = %v", muscle)
		}
		strength := res.GetStrength()
		if len(strength) != 1 || strength[0].GetExerciseId() != "squat" ||
			len(strength[0].GetPoints()) != 1 || strength[0].GetPoints()[0].GetBestEstimatedOneRepMaxKg() != 100 {
			t.Errorf("strength = %v", strength)
		}
		if res.GetLifetimeSessions() != 108 || res.GetLifetimeVolumeKg() != 438_000 || res.GetExerciseDetailsUnavailable() {
			t.Errorf("lifetime = %d, %v", res.GetLifetimeSessions(), res.GetLifetimeVolumeKg())
		}
	})

	t.Run("database failure", func(t *testing.T) {
		reader.err = errors.New("database unavailable")
		res, err := call(t, "user-a", "User", 12)
		if res != nil || connect.CodeOf(err) != connect.CodeInternal {
			t.Errorf("response = %v, error = %v, want internal rather than zeros", res, err)
		}
	})
}
