package grpc

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	workoutexecutionv1message "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/workout_execution/v1/message"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/core/workout_execution/v1/service/workoutexecutionv1serviceconnect"
	"github.com/viethung213/gym-companion/internal/shared/internaltoken"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/query"
	"github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/cache"
)

type trainingStatsTestReader struct {
	calls atomic.Int32
}

func (r *trainingStatsTestReader) ReadTrainingStats(
	_ context.Context, window query.TrainingStatsWindow,
) (query.TrainingStats, error) {
	r.calls.Add(1)
	if window.RangeDays == 30 {
		return query.TrainingStats{}, errors.New("database unavailable")
	}
	days := make([]query.TrainingDayStats, window.RangeDays)
	for i := range days {
		days[i].Date = window.Start.AddDate(0, 0, i).Format(time.DateOnly)
	}
	days[0].Completed, days[0].Aborted, days[0].Anomalous, days[0].InProgress = 3, 2, 1, 4
	return query.TrainingStats{
		TopExercises: []query.TrainingExerciseStats{{ExerciseID: "squat", WorkoutCount: 3}},
		Days:         days,
	}, nil
}

func TestAdminGetTrainingStatsConnect(t *testing.T) {
	const secret = "training-stats-test-secret"
	redisServer := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: redisServer.Addr(), MaxRetries: -1})
	t.Cleanup(func() {
		if err := redisClient.Close(); err != nil {
			t.Error(err)
		}
	})
	reader := &trainingStatsTestReader{}
	statsQuery, err := query.NewGetTrainingStatsQueryHandler(cache.NewTrainingStatsCache(reader, redisClient))
	if err != nil {
		t.Fatal(err)
	}
	handler := NewConnectWorkoutExecutionHandler(&GRPCHandler{getTrainingStatsQuery: statsQuery})
	server := connect.NewServer(middleware.NewConnectInternalAuthInterceptor(secret))
	workoutexecutionv1serviceconnect.RegisterAdminWorkoutExecutionServiceHandler(server, handler)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	httpServer := httptest.NewServer(mux)
	t.Cleanup(httpServer.Close)
	transport := connecthttp.NewTransport(httpServer.Client(), httpServer.URL)
	client := workoutexecutionv1serviceconnect.NewAdminWorkoutExecutionServiceClient(connect.NewClient(transport))

	call := func(t *testing.T, id, role string, rangeDays int32) (*workoutexecutionv1message.AdminGetTrainingStatsResponse, error) {
		t.Helper()
		ctx, info := connect.NewClientContext(t.Context())
		if id != "" {
			token, err := internaltoken.Generate(id, role, "training-stats-test", time.Minute, secret)
			if err != nil {
				t.Fatal(err)
			}
			info.RequestHeader().Set(middleware.HeaderInternalToken, token)
		}
		return client.AdminGetTrainingStats(ctx, &workoutexecutionv1message.AdminGetTrainingStatsRequest{RangeDays: rangeDays})
	}

	tests := []struct {
		name      string
		id        string
		role      string
		rangeDays int32
		want      connect.Code
	}{
		{name: "missing token", rangeDays: 7, want: connect.CodeUnauthenticated},
		{name: "guest", id: "guest", role: "anonymous", rangeDays: 7, want: connect.CodeUnauthenticated},
		{name: "user", id: "user-id", role: "User", rangeDays: 7, want: connect.CodePermissionDenied},
		{name: "coach", id: "coach-id", role: "Coach", rangeDays: 7, want: connect.CodePermissionDenied},
		{name: "invalid range", id: "admin-id", role: "Admin", rangeDays: 14, want: connect.CodeInvalidArgument},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := call(t, tt.id, tt.role, tt.rangeDays)
			if res != nil || connect.CodeOf(err) != tt.want {
				t.Errorf("response = %v, error = %v, want %s", res, err, tt.want)
			}
			if redisReads, dbReads := redisServer.CommandCount(), reader.calls.Load(); redisReads != 0 || dbReads != 0 {
				t.Errorf("rejected request touched dependencies: Redis = %d, DB = %d", redisReads, dbReads)
			}
		})
	}

	t.Run("admin", func(t *testing.T) {
		res, err := call(t, "admin-id", "Admin", 7)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.GetTopExercises()) != 1 || len(res.GetDays()) != 7 || !res.GetGeneratedAt().IsValid() {
			t.Fatalf("unexpected response: %v", res)
		}
		exercise, day := res.GetTopExercises()[0], res.GetDays()[0]
		if exercise.GetExerciseId() != "squat" || exercise.GetWorkoutCount() != 3 ||
			day.GetCompleted() != 3 || day.GetAborted() != 2 || day.GetAnomalous() != 1 || day.GetInProgress() != 4 ||
			day.GetDate() == "" {
			t.Errorf("exercise = %v, day = %v", exercise, day)
		}
	})
	t.Run("database failure", func(t *testing.T) {
		res, err := call(t, "admin-id", "Admin", 30)
		if res != nil || connect.CodeOf(err) != connect.CodeInternal {
			t.Errorf("response = %v, error = %v, want internal", res, err)
		}
	})
}
