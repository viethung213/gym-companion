package catalogclient

import (
	"slices"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
)

func TestExerciseCacheExpires(t *testing.T) {
	now := time.Date(2026, 12, 5, 8, 0, 0, 0, time.UTC)
	cache := newExerciseCache(10*time.Minute, func() time.Time { return now })
	cache.store(vo.CatalogExercises{"plank": {PrimaryMuscle: "ABDOMINALS", Timed: true}})

	now = now.Add(10*time.Minute - time.Second)
	found, missing := cache.split([]string{"plank", "squat"})
	if !found["plank"].Timed || !slices.Equal(missing, []string{"squat"}) {
		t.Fatalf("before expiry: found %v, missing %v", found, missing)
	}

	now = now.Add(time.Second)
	found, missing = cache.split([]string{"plank"})
	if len(found) != 0 || !slices.Equal(missing, []string{"plank"}) {
		t.Fatalf("at expiry: found %v, missing %v; want plank asked again", found, missing)
	}
	if len(cache.entries) != 0 {
		t.Fatalf("entries = %v, want the expired entry dropped", cache.entries)
	}
}
