package aggregate_test

import (
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
)

func TestSummarizePlanHistory(t *testing.T) {
	session := func(t *testing.T, id string, end func(*aggregate.WorkoutSession)) *aggregate.WorkoutSession {
		t.Helper()
		s, err := aggregate.NewWorkoutSession(id, "u1", "p1")
		if err != nil {
			t.Fatal(err)
		}
		end(s)
		return s
	}
	aborted := func(reason string) func(*aggregate.WorkoutSession) {
		return func(s *aggregate.WorkoutSession) { _ = s.Abort(reason) }
	}
	completed := func(s *aggregate.WorkoutSession) { _ = s.Complete(false, false, nil) }
	timedOut := func(s *aggregate.WorkoutSession) { s.CheckTimeoutAndAutoAbort(time.Now().Add(241 * time.Minute)) }

	t.Run("aborted only", func(t *testing.T) {
		got := aggregate.SummarizePlanHistory([]*aggregate.WorkoutSession{session(t, "a", aborted("pain: note"))})
		if !got.RetryAllowed() {
			t.Fatalf("got %+v, want retry allowed", got)
		}
	})
	t.Run("aborted twice", func(t *testing.T) {
		got := aggregate.SummarizePlanHistory([]*aggregate.WorkoutSession{
			session(t, "a", aborted("uncomfortable")), session(t, "b", aborted("")),
		})
		if !got.RetryAllowed() {
			t.Fatalf("got %+v, want retry allowed", got)
		}
	})
	t.Run("completed plan stays closed after an earlier abort", func(t *testing.T) {
		got := aggregate.SummarizePlanHistory([]*aggregate.WorkoutSession{
			session(t, "a", aborted("out-of-time")), session(t, "b", completed),
		})
		if got.RetryAllowed() || !got.Used {
			t.Fatalf("got %+v, want used and no retry", got)
		}
	})
	systemStops := map[string]func(*aggregate.WorkoutSession){
		"timeout":           timedOut,
		"safety stop":       func(s *aggregate.WorkoutSession) { _ = s.AbortAnomalous("critical error") },
		"critical inactive": func(s *aggregate.WorkoutSession) { _ = s.MarkCriticalInactivity(time.Now(), time.Now()) },
	}
	for name, stop := range systemStops {
		t.Run("retry after "+name, func(t *testing.T) {
			s := session(t, "a", stop)
			got := aggregate.SummarizePlanHistory([]*aggregate.WorkoutSession{s})
			if s.Status() != aggregate.StatusAnomalous || !got.RetryAllowed() || got.Used {
				t.Fatalf("got %v %+v, want an anomalous stop that allows a retry", s.Status(), got)
			}
		})
	}
	t.Run("completed plan stays closed after an anomalous stop", func(t *testing.T) {
		got := aggregate.SummarizePlanHistory([]*aggregate.WorkoutSession{
			session(t, "a", timedOut), session(t, "b", completed),
		})
		if got.RetryAllowed() || !got.Used {
			t.Fatalf("got %+v, want used and no retry", got)
		}
	})
	t.Run("scheduled only", func(t *testing.T) {
		scheduled, err := aggregate.NewScheduledWorkoutSession("s", "u1", "p1", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		got := aggregate.SummarizePlanHistory([]*aggregate.WorkoutSession{scheduled})
		if got.Scheduled != scheduled || got.RetryAllowed() || got.Used {
			t.Fatalf("got %+v, want the scheduled session only", got)
		}
	})
	t.Run("empty", func(t *testing.T) {
		if got := aggregate.SummarizePlanHistory(nil); got != (aggregate.PlanHistory{}) {
			t.Fatalf("got %+v, want zero value", got)
		}
	})
}
