package adk

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/domain/service"
	"github.com/viethung213/gym-companion/internal/coaching/domain/taxonomy"
)

func exerciseOf(id string, primary taxonomy.MuscleGroup, eq taxonomy.Equipment, cat taxonomy.Category) port.Exercise {
	return port.Exercise{
		ExerciseID:      id,
		Name:            "Name of " + id,
		PrimaryMuscle:   primary,
		Equipment:       eq,
		Category:        cat,
		Level:           taxonomy.LevelBeginner,
		Mechanic:        taxonomy.MechanicCompound,
		MeasurementType: measurementReps,
	}
}

func ids(tuples [][]string) []string {
	out := make([]string, 0, len(tuples))
	for _, t := range tuples {
		out = append(out, t[0])
	}
	return out
}

func TestFilterEligibleExercises(t *testing.T) {
	expert := exerciseOf("expert", taxonomy.MuscleGroupChest, taxonomy.EquipmentBarbell, taxonomy.CategoryStrength)
	expert.Level = taxonomy.LevelExpert
	elbowLoaded := exerciseOf("barbell-curl", taxonomy.MuscleGroupChest, taxonomy.EquipmentBarbell, taxonomy.CategoryStrength)
	elbowLoaded.SecondaryMuscles = []taxonomy.MuscleGroup{taxonomy.MuscleGroupTriceps}
	cableLoaded := exerciseOf("cable-press", taxonomy.MuscleGroupChest, taxonomy.EquipmentCable, taxonomy.CategoryStrength)
	cableLoaded.SecondaryMuscles = []taxonomy.MuscleGroup{taxonomy.MuscleGroupTriceps}

	all := []port.Exercise{
		elbowLoaded,
		exerciseOf("kettlebell", taxonomy.MuscleGroupChest, taxonomy.EquipmentKettlebells, taxonomy.CategoryStrength),
		exerciseOf("other", taxonomy.MuscleGroupChest, taxonomy.EquipmentOther, taxonomy.CategoryStrength),
		exerciseOf("pushup", taxonomy.MuscleGroupChest, taxonomy.EquipmentBodyOnly, taxonomy.CategoryStrength),
		exerciseOf("biceps-curl", taxonomy.MuscleGroupBiceps, taxonomy.EquipmentBarbell, taxonomy.CategoryStrength),
		expert,
		cableLoaded,
	}
	athlete := &service.Athlete{
		Equipment: service.DefaultGymEquipment(),
		Level:     taxonomy.LevelIntermediate,
		Injuries:  []service.Injury{{Region: taxonomy.JointRegionElbow, Severity: taxonomy.InjurySeverityModerate}},
	}

	got := filterEligibleExercises(all, athlete)

	gotIDs := make([]string, 0, len(got))
	for i := range got {
		gotIDs = append(gotIDs, got[i].exercise.ExerciseID)
	}
	// kettlebell/other: not owned; biceps-curl: primary in ELBOW; expert: above level.
	// barbell-curl is kept (secondary load, RPE <= 6) but moves behind guided exercises.
	want := []string{"pushup", "cable-press", "barbell-curl"}
	if !reflect.DeepEqual(gotIDs, want) {
		t.Errorf("got %v, want %v", gotIDs, want)
	}
	if got[2].verdict.MaxRPE != 6 {
		t.Errorf("barbell-curl max RPE = %v, want 6", got[2].verdict.MaxRPE)
	}
}

func TestBuildCandidateLists(t *testing.T) {
	stretch := func(id string, m taxonomy.MuscleGroup) port.Exercise {
		e := exerciseOf(id, m, taxonomy.EquipmentBodyOnly, taxonomy.CategoryStretching)
		e.MeasurementType = measurementDuration
		e.Mechanic = ""
		return e
	}
	isolation := exerciseOf("fly", taxonomy.MuscleGroupChest, taxonomy.EquipmentDumbbell, taxonomy.CategoryStrength)
	isolation.Mechanic = taxonomy.MechanicIsolation
	capped := exerciseOf("dips", taxonomy.MuscleGroupChest, taxonomy.EquipmentBodyOnly, taxonomy.CategoryStrength)
	capped.SecondaryMuscles = []taxonomy.MuscleGroup{taxonomy.MuscleGroupTriceps}

	exercises := []port.Exercise{
		exerciseOf("bench", taxonomy.MuscleGroupChest, taxonomy.EquipmentBarbell, taxonomy.CategoryStrength),
		isolation,
		capped,
		exerciseOf("row-1", taxonomy.MuscleGroupLats, taxonomy.EquipmentCable, taxonomy.CategoryStrength),
		exerciseOf("row-2", taxonomy.MuscleGroupLats, taxonomy.EquipmentCable, taxonomy.CategoryStrength),
		exerciseOf("row-3", taxonomy.MuscleGroupLats, taxonomy.EquipmentCable, taxonomy.CategoryStrength),
		exerciseOf("row-4", taxonomy.MuscleGroupLats, taxonomy.EquipmentCable, taxonomy.CategoryStrength),
		exerciseOf("row-5", taxonomy.MuscleGroupLats, taxonomy.EquipmentCable, taxonomy.CategoryStrength),
		exerciseOf("row-6", taxonomy.MuscleGroupLats, taxonomy.EquipmentCable, taxonomy.CategoryStrength),
		exerciseOf("run", taxonomy.MuscleGroupQuadriceps, taxonomy.EquipmentBodyOnly, taxonomy.CategoryCardio),
		stretch("chest-stretch", taxonomy.MuscleGroupChest),
		stretch("calf-stretch", taxonomy.MuscleGroupCalves),
	}
	athlete := &service.Athlete{
		Equipment: service.DefaultGymEquipment(),
		Level:     taxonomy.LevelBeginner,
		Injuries:  []service.Injury{{Region: taxonomy.JointRegionElbow, Severity: taxonomy.InjurySeverityMild}},
	}

	lists := buildCandidateLists(exercises, &candidatePrefs{
		PreferredMuscles: []taxonomy.MuscleGroup{taxonomy.MuscleGroupChest},
		PrimaryGoal:      "HYPERTROPHY",
	}, athlete)

	if got := ids(lists.main["CHEST"]); !reflect.DeepEqual(got, []string{"bench", "fly", "dips"}) {
		t.Errorf("CHEST main = %v (preferred quota 8, stretching excluded)", got)
	}
	if got := len(lists.main["LATS"]); got != defaultMuscleQuota {
		t.Errorf("LATS main has %d, want default quota %d", got, defaultMuscleQuota)
	}
	if _, ok := lists.main["QUADRICEPS"]; ok {
		t.Error("cardio must be skipped when neither preferred nor wanted by the goal")
	}
	if got := lists.main["CHEST"][1]; got[4] != movementTypeAccessory || got[2] != "DUMBBELL" || got[3] != "BEGINNER" {
		t.Errorf("fly tuple = %v, want DUMBBELL / BEGINNER / Accessory", got)
	}
	if got := ids(lists.recovery["CHEST"]); !reflect.DeepEqual(got, []string{"chest-stretch"}) {
		t.Errorf("CHEST recovery = %v, want chest-stretch", got)
	}
	if _, ok := lists.recovery[generalBucket]; ok {
		t.Errorf("General recovery = %v, want empty when activeMuscles already have stretches", lists.recovery[generalBucket])
	}
	if !strings.Contains(lists.limits["dips"], "max RPE 7") || len(lists.limits) != 1 {
		t.Errorf("limits = %v, want only dips at RPE 7", lists.limits)
	}

	fatLoss := buildCandidateLists(exercises, &candidatePrefs{PrimaryGoal: "FAT_LOSS"}, athlete)
	if got := fatLoss.main["QUADRICEPS"]; len(got) != 1 || got[0][4] != movementTypeCardio {
		t.Errorf("fat-loss QUADRICEPS = %v, want the cardio run", got)
	}
}

func TestSelectMainCandidates_DiversifiedRoundRobin(t *testing.T) {
	legExt := exerciseOf("leg-ext", taxonomy.MuscleGroupQuadriceps, taxonomy.EquipmentMachine, taxonomy.CategoryStrength)
	legExt.Mechanic = taxonomy.MechanicIsolation

	exercises := []port.Exercise{
		exerciseOf("bb-lunge-1", taxonomy.MuscleGroupQuadriceps, taxonomy.EquipmentBarbell, taxonomy.CategoryStrength),
		exerciseOf("bb-lunge-2", taxonomy.MuscleGroupQuadriceps, taxonomy.EquipmentBarbell, taxonomy.CategoryStrength),
		exerciseOf("bb-lunge-3", taxonomy.MuscleGroupQuadriceps, taxonomy.EquipmentBarbell, taxonomy.CategoryStrength),
		exerciseOf("bb-lunge-4", taxonomy.MuscleGroupQuadriceps, taxonomy.EquipmentBarbell, taxonomy.CategoryStrength),
		exerciseOf("bb-lunge-5", taxonomy.MuscleGroupQuadriceps, taxonomy.EquipmentBarbell, taxonomy.CategoryStrength),
		exerciseOf("leg-press", taxonomy.MuscleGroupQuadriceps, taxonomy.EquipmentMachine, taxonomy.CategoryStrength),
		legExt,
		exerciseOf("db-lunge", taxonomy.MuscleGroupQuadriceps, taxonomy.EquipmentDumbbell, taxonomy.CategoryStrength),
		exerciseOf("cable-squat", taxonomy.MuscleGroupQuadriceps, taxonomy.EquipmentCable, taxonomy.CategoryStrength),
	}
	athlete := &service.Athlete{
		Equipment: service.DefaultGymEquipment(),
		Level:     taxonomy.LevelBeginner,
	}

	lists := buildCandidateLists(exercises, &candidatePrefs{PrimaryGoal: "HYPERTROPHY"}, athlete)
	got := ids(lists.main["QUADRICEPS"])
	if len(got) != 5 {
		t.Fatalf("QUADRICEPS main = %v (len %d), want 5 diversified exercises", got, len(got))
	}

	// Must not be filled with 5 barbell lunges: round-robin across (movementType, equipment)
	// must bring in machine compound, machine isolation, dumbbell, and cable candidates.
	gotSet := make(map[string]bool, len(got))
	for _, id := range got {
		gotSet[id] = true
	}
	for _, wantID := range []string{"bb-lunge-1", "leg-press", "leg-ext", "db-lunge", "cable-squat"} {
		if !gotSet[wantID] {
			t.Errorf("QUADRICEPS main = %v, missing diversified candidate %q", got, wantID)
		}
	}

	t.Run("multi-round round-robin balances two buckets 3+2 instead of 4+1", func(t *testing.T) {
		mkIso := func(id string) port.Exercise {
			e := exerciseOf(id, taxonomy.MuscleGroupQuadriceps, taxonomy.EquipmentMachine, taxonomy.CategoryStrength)
			e.Mechanic = taxonomy.MechanicIsolation
			return e
		}
		twoBuckets := []port.Exercise{
			exerciseOf("bb-1", taxonomy.MuscleGroupQuadriceps, taxonomy.EquipmentBarbell, taxonomy.CategoryStrength),
			exerciseOf("bb-2", taxonomy.MuscleGroupQuadriceps, taxonomy.EquipmentBarbell, taxonomy.CategoryStrength),
			exerciseOf("bb-3", taxonomy.MuscleGroupQuadriceps, taxonomy.EquipmentBarbell, taxonomy.CategoryStrength),
			exerciseOf("bb-4", taxonomy.MuscleGroupQuadriceps, taxonomy.EquipmentBarbell, taxonomy.CategoryStrength),
			mkIso("iso-1"),
			mkIso("iso-2"),
			mkIso("iso-3"),
			mkIso("iso-4"),
		}
		res := buildCandidateLists(twoBuckets, &candidatePrefs{PrimaryGoal: "HYPERTROPHY"}, athlete)
		gotTwo := ids(res.main["QUADRICEPS"])
		wantTwo := []string{"bb-1", "iso-1", "bb-2", "iso-2", "bb-3"}
		if !reflect.DeepEqual(gotTwo, wantTwo) {
			t.Errorf("two-bucket round-robin = %v, want %v", gotTwo, wantTwo)
		}
	})
}

func TestFilterEligibleExercises_BeginnerPrefersGuidedOverBodyOnly(t *testing.T) {
	exercises := []port.Exercise{
		exerciseOf("pull-up", taxonomy.MuscleGroupLats, taxonomy.EquipmentBodyOnly, taxonomy.CategoryStrength),
		exerciseOf("dip", taxonomy.MuscleGroupTriceps, taxonomy.EquipmentBodyOnly, taxonomy.CategoryStrength),
		exerciseOf("lat-pulldown", taxonomy.MuscleGroupLats, taxonomy.EquipmentCable, taxonomy.CategoryStrength),
		exerciseOf("chest-press", taxonomy.MuscleGroupChest, taxonomy.EquipmentMachine, taxonomy.CategoryStrength),
	}

	t.Run("beginner with gym equipment ranks machine/cable ahead of body_only without dropping body_only", func(t *testing.T) {
		athlete := &service.Athlete{
			Equipment: service.DefaultGymEquipment(),
			Level:     taxonomy.LevelBeginner,
		}
		got := filterEligibleExercises(exercises, athlete)
		gotIDs := make([]string, len(got))
		for i := range got {
			gotIDs[i] = got[i].exercise.ExerciseID
		}
		want := []string{"lat-pulldown", "chest-press", "pull-up", "dip"}
		if !reflect.DeepEqual(gotIDs, want) {
			t.Errorf("got %v, want %v", gotIDs, want)
		}
	})

	t.Run("beginner with body_only keeps catalog order", func(t *testing.T) {
		athlete := &service.Athlete{
			Equipment: []taxonomy.Equipment{taxonomy.EquipmentBodyOnly},
			Level:     taxonomy.LevelBeginner,
		}
		got := filterEligibleExercises(exercises, athlete)
		gotIDs := make([]string, len(got))
		for i := range got {
			gotIDs[i] = got[i].exercise.ExerciseID
		}
		want := []string{"pull-up", "dip"}
		if !reflect.DeepEqual(gotIDs, want) {
			t.Errorf("got %v, want %v", gotIDs, want)
		}
	})

	t.Run("intermediate with gym equipment keeps catalog order", func(t *testing.T) {
		athlete := &service.Athlete{
			Equipment: service.DefaultGymEquipment(),
			Level:     taxonomy.LevelIntermediate,
		}
		got := filterEligibleExercises(exercises, athlete)
		gotIDs := make([]string, len(got))
		for i := range got {
			gotIDs[i] = got[i].exercise.ExerciseID
		}
		want := []string{"pull-up", "dip", "lat-pulldown", "chest-press"}
		if !reflect.DeepEqual(gotIDs, want) {
			t.Errorf("got %v, want %v", gotIDs, want)
		}
	})

	t.Run("moderate injury guided preference still takes priority over beginner rank", func(t *testing.T) {
		bbBench := exerciseOf("bb-bench", taxonomy.MuscleGroupChest, taxonomy.EquipmentBarbell, taxonomy.CategoryStrength)
		bbBench.SecondaryMuscles = []taxonomy.MuscleGroup{taxonomy.MuscleGroupTriceps}
		cablePress := exerciseOf("cable-press", taxonomy.MuscleGroupChest, taxonomy.EquipmentCable, taxonomy.CategoryStrength)
		cablePress.SecondaryMuscles = []taxonomy.MuscleGroup{taxonomy.MuscleGroupTriceps}
		pushup := exerciseOf("pushup", taxonomy.MuscleGroupChest, taxonomy.EquipmentBodyOnly, taxonomy.CategoryStrength)

		athlete := &service.Athlete{
			Equipment: service.DefaultGymEquipment(),
			Level:     taxonomy.LevelBeginner,
			Injuries:  []service.Injury{{Region: taxonomy.JointRegionElbow, Severity: taxonomy.InjurySeverityModerate}},
		}
		got := filterEligibleExercises([]port.Exercise{bbBench, pushup, cablePress}, athlete)
		gotIDs := make([]string, len(got))
		for i := range got {
			gotIDs[i] = got[i].exercise.ExerciseID
		}
		// cable-press (injury guided, non-body) -> pushup (uninjured, body_only) -> bb-bench (injury non-guided)
		want := []string{"cable-press", "pushup", "bb-bench"}
		if !reflect.DeepEqual(gotIDs, want) {
			t.Errorf("got %v, want %v", gotIDs, want)
		}
	})
}

func TestSelectRecoveryCandidates_ActiveMusclesAndGeneralFallback(t *testing.T) {
	stretch := func(id string, m taxonomy.MuscleGroup) port.Exercise {
		e := exerciseOf(id, m, taxonomy.EquipmentBodyOnly, taxonomy.CategoryStretching)
		e.MeasurementType = measurementDuration
		e.Mechanic = ""
		return e
	}
	athlete := &service.Athlete{
		Equipment: service.DefaultGymEquipment(),
		Level:     taxonomy.LevelBeginner,
	}

	t.Run("active muscle gets up to 5 stretches and unrelated muscles do not pollute General", func(t *testing.T) {
		exercises := []port.Exercise{
			exerciseOf("bench", taxonomy.MuscleGroupChest, taxonomy.EquipmentBarbell, taxonomy.CategoryStrength),
			stretch("chest-s1", taxonomy.MuscleGroupChest),
			stretch("chest-s2", taxonomy.MuscleGroupChest),
			stretch("chest-s3", taxonomy.MuscleGroupChest),
			stretch("chest-s4", taxonomy.MuscleGroupChest),
			stretch("chest-s5", taxonomy.MuscleGroupChest),
			stretch("chest-s6", taxonomy.MuscleGroupChest),
			stretch("neck-stretch", taxonomy.MuscleGroupNeck),
		}
		lists := buildCandidateLists(exercises, &candidatePrefs{PrimaryGoal: "HYPERTROPHY"}, athlete)
		if got := len(lists.recovery["CHEST"]); got != 5 {
			t.Errorf("CHEST recovery count = %d, want 5", got)
		}
		if _, ok := lists.recovery[generalBucket]; ok {
			t.Errorf("General recovery = %v, want absent when active muscles have stretches", lists.recovery[generalBucket])
		}
	})

	t.Run("falls back to General (capped at 6) only when no active muscle has any stretch", func(t *testing.T) {
		exercises := []port.Exercise{
			exerciseOf("shrug", taxonomy.MuscleGroupTraps, taxonomy.EquipmentDumbbell, taxonomy.CategoryStrength),
			stretch("s1", taxonomy.MuscleGroupHamstrings),
			stretch("s2", taxonomy.MuscleGroupQuadriceps),
			stretch("s3", taxonomy.MuscleGroupChest),
			stretch("s4", taxonomy.MuscleGroupLats),
			stretch("s5", taxonomy.MuscleGroupShoulders),
			stretch("s6", taxonomy.MuscleGroupGlutes),
			stretch("s7", taxonomy.MuscleGroupCalves),
		}
		lists := buildCandidateLists(exercises, &candidatePrefs{PrimaryGoal: "HYPERTROPHY"}, athlete)
		want := []string{"s1", "s2", "s3", "s4", "s5", "s6"}
		if got := ids(lists.recovery[generalBucket]); !reflect.DeepEqual(got, want) {
			t.Errorf("General fallback = %v, want %v", got, want)
		}
	})
}

func TestAdHocIntent_ParseDropsUnknownValues(t *testing.T) {
	raw := adHocIntentResult{
		MuscleGroups: []string{"CHEST", "lower back", "Upper Legs"},
		Equipment:    []string{"DUMBBELL", "bench"},
		AvoidMuscles: []string{"TRICEPS"},
		AvoidRegions: []string{"knee", "TOE"},
	}

	got := raw.parse(context.Background())

	if !reflect.DeepEqual(got.MuscleGroups, []taxonomy.MuscleGroup{taxonomy.MuscleGroupChest, taxonomy.MuscleGroupLowerBack}) ||
		!reflect.DeepEqual(got.Equipment, []taxonomy.Equipment{taxonomy.EquipmentDumbbell}) ||
		!reflect.DeepEqual(got.AvoidRegions, []taxonomy.JointRegion{taxonomy.JointRegionKnee}) {
		t.Errorf("parsed intent = %+v", got)
	}

	avoid := got.avoidInjuries()
	want := []service.Injury{
		{Region: taxonomy.JointRegionKnee, Severity: taxonomy.InjurySeverityModerate},
		{Muscle: taxonomy.MuscleGroupTriceps, Severity: taxonomy.InjurySeverityModerate},
	}
	if !reflect.DeepEqual(avoid, want) {
		t.Errorf("avoid injuries = %v, want %v (temporary MODERATE)", avoid, want)
	}
}

type listCatalog struct {
	fakeCatalog
	all []port.Exercise
}

func (c *listCatalog) ListAll(context.Context) ([]port.Exercise, error) {
	return c.all, nil
}

func TestApplyAdHocIntent_AvoidsRegionsLikeInjuries(t *testing.T) {
	cat := &listCatalog{all: []port.Exercise{
		exerciseOf("squat", taxonomy.MuscleGroupQuadriceps, taxonomy.EquipmentDumbbell, taxonomy.CategoryStrength),
		exerciseOf("press", taxonomy.MuscleGroupChest, taxonomy.EquipmentDumbbell, taxonomy.CategoryStrength),
		exerciseOf("machine-press", taxonomy.MuscleGroupChest, taxonomy.EquipmentMachine, taxonomy.CategoryStrength),
	}}
	agent := &CoachingContextAgent{catalog: cat}
	in := CoachInput{Profile: UserProfile{
		ExperienceLevel:    "BEGINNER",
		AvailableEquipment: []string{"DUMBBELL", "MACHINE"},
	}}
	intent := &adHocIntent{
		MuscleGroups: []taxonomy.MuscleGroup{taxonomy.MuscleGroupChest, taxonomy.MuscleGroupQuadriceps},
		Equipment:    []taxonomy.Equipment{taxonomy.EquipmentDumbbell},
		AvoidRegions: []taxonomy.JointRegion{taxonomy.JointRegionKnee},
	}

	if err := agent.applyAdHocIntent(context.Background(), &in, intent, nil); err != nil {
		t.Fatalf("applyAdHocIntent: %v", err)
	}

	if _, ok := in.AvailableExercises["QUADRICEPS"]; ok {
		t.Error("squat must be excluded: KNEE avoid is a temporary MODERATE injury")
	}
	if got := ids(in.AvailableExercises["CHEST"]); !reflect.DeepEqual(got, []string{"press"}) {
		t.Errorf("CHEST = %v, want only the dumbbell press (intent equipment)", got)
	}
	if !reflect.DeepEqual(in.Profile.AvailableEquipment, []string{"DUMBBELL"}) {
		t.Errorf("profile equipment = %v, want the intent equipment for tools and validator", in.Profile.AvailableEquipment)
	}
	if len(in.Profile.ActiveInjuries) != 1 || in.Profile.ActiveInjuries[0].Region != "KNEE" ||
		in.Profile.ActiveInjuries[0].Severity != "MODERATE" {
		t.Errorf("active injuries = %v, want the KNEE avoid", in.Profile.ActiveInjuries)
	}
}

func TestReplaceInjuredExercise(t *testing.T) {
	squat := exerciseOf("squat", taxonomy.MuscleGroupQuadriceps, taxonomy.EquipmentBarbell, taxonomy.CategoryStrength)
	squat.Force = taxonomy.ForcePush
	legPress := exerciseOf("leg-press", taxonomy.MuscleGroupQuadriceps, taxonomy.EquipmentMachine, taxonomy.CategoryStrength)
	legPress.Force = taxonomy.ForcePush
	hipThrust := exerciseOf("hip-thrust", taxonomy.MuscleGroupGlutes, taxonomy.EquipmentBarbell, taxonomy.CategoryStrength)
	hipThrust.Force = taxonomy.ForcePush

	cat := &listCatalog{fakeCatalog: fakeCatalog{byID: map[string]port.Exercise{"squat": squat}, calls: map[string]int{}}}

	tests := []struct {
		name     string
		pool     []port.Exercise
		injuries []service.Injury
		want     string
	}{
		{
			name:     "same primary and force first",
			pool:     []port.Exercise{hipThrust, legPress, squat},
			injuries: []service.Injury{{Region: taxonomy.JointRegionAnkleFoot, Severity: taxonomy.InjurySeverityMild}},
			want:     "leg-press",
		},
		{
			name:     "no safe candidate drops the exercise",
			pool:     []port.Exercise{legPress, squat},
			injuries: []service.Injury{{Region: taxonomy.JointRegionKnee, Severity: taxonomy.InjurySeveritySevere}},
			want:     "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cat.all = tt.pool
			athlete := &service.Athlete{Equipment: service.DefaultGymEquipment(), Injuries: tt.injuries}
			got, err := replaceInjuredExercise(context.Background(), cat, "squat",
				[]taxonomy.MuscleGroup{taxonomy.MuscleGroupGlutes}, athlete)
			if err != nil {
				t.Fatalf("replace: %v", err)
			}
			if got.SubstituteExerciseID != tt.want || got.SafetyReason == "" {
				t.Errorf("got %+v, want substitute %q with a safety reason", got, tt.want)
			}
		})
	}
}

// RankReplacements alone decides what is a safe substitute. Each case adds one
// exercise that exactly one rule must reject, ahead of a safe fallback, so the
// case fails if that rule stops being enforced.
func TestReplaceInjuredExercise_KeepsItsEligibilityRules(t *testing.T) {
	quadOf := func(id string, eq taxonomy.Equipment) port.Exercise {
		e := exerciseOf(id, taxonomy.MuscleGroupQuadriceps, eq, taxonomy.CategoryStrength)
		e.Force = taxonomy.ForcePush
		return e
	}
	squat := quadOf("squat", taxonomy.EquipmentBarbell)
	fallback := quadOf("goblet-squat", taxonomy.EquipmentDumbbell)
	fallback.Force = taxonomy.ForcePull // tier 2, so a wrongly kept tier-1 exercise would win
	cable := quadOf("cable-squat", taxonomy.EquipmentCable)
	bodyweight := quadOf("air-squat", taxonomy.EquipmentBodyOnly)
	expert := quadOf("pistol-squat", taxonomy.EquipmentDumbbell)
	expert.Level = taxonomy.LevelExpert
	stretch := quadOf("quad-stretch", taxonomy.EquipmentBodyOnly)
	stretch.Category = taxonomy.CategoryStretching
	shoulderLoaded := quadOf("thruster", taxonomy.EquipmentDumbbell)
	shoulderLoaded.SecondaryMuscles = []taxonomy.MuscleGroup{taxonomy.MuscleGroupShoulders}
	calfRaise := exerciseOf("calf-raise", taxonomy.MuscleGroupCalves, taxonomy.EquipmentDumbbell, taxonomy.CategoryStrength)
	calfRaise.Force = taxonomy.ForcePush
	hipThrust := exerciseOf("hip-thrust", taxonomy.MuscleGroupGlutes, taxonomy.EquipmentDumbbell, taxonomy.CategoryStrength)
	hipThrust.Force = taxonomy.ForcePush
	// The tool only runs for an injured athlete, so every case carries one; the
	// elbow loads none of these exercises, so it rejects nothing on its own.
	severeElbow := service.Injury{Region: taxonomy.JointRegionElbow, Severity: taxonomy.InjurySeveritySevere}
	severeShoulder := service.Injury{Region: taxonomy.JointRegionShoulder, Severity: taxonomy.InjurySeveritySevere}

	tests := []struct {
		name     string
		pool     []port.Exercise
		targets  []taxonomy.MuscleGroup
		injuries []service.Injury
		want     string
	}{
		{name: "equipment the athlete lacks", pool: []port.Exercise{cable, fallback}, want: "goblet-squat"},
		{name: "bodyweight needs no equipment", pool: []port.Exercise{fallback, bodyweight}, want: "air-squat"},
		{name: "level above the athlete", pool: []port.Exercise{expert, fallback}, want: "goblet-squat"},
		{name: "stretching is not main work", pool: []port.Exercise{stretch, fallback}, want: "goblet-squat"},
		{name: "unrelated muscle", pool: []port.Exercise{calfRaise}, want: ""},
		{
			name: "session target muscle as a last tier", pool: []port.Exercise{calfRaise, hipThrust},
			targets: []taxonomy.MuscleGroup{taxonomy.MuscleGroupGlutes}, want: "hip-thrust",
		},
		{
			name: "severe injury on a secondary muscle", pool: []port.Exercise{shoulderLoaded, fallback},
			injuries: []service.Injury{severeShoulder}, want: "goblet-squat",
		},
		{name: "never the original itself", pool: []port.Exercise{squat}, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cat := &listCatalog{
				fakeCatalog: fakeCatalog{byID: map[string]port.Exercise{"squat": squat}, calls: map[string]int{}},
				all:         tt.pool,
			}
			athlete := &service.Athlete{
				Equipment: []taxonomy.Equipment{taxonomy.EquipmentBarbell, taxonomy.EquipmentDumbbell},
				Level:     taxonomy.LevelIntermediate,
				Injuries:  append([]service.Injury{severeElbow}, tt.injuries...),
			}
			got, err := replaceInjuredExercise(context.Background(), cat, "squat", tt.targets, athlete)
			if err != nil {
				t.Fatalf("replace: %v", err)
			}
			if got.SubstituteExerciseID != tt.want {
				t.Errorf("substitute = %q, want %q (%s)", got.SubstituteExerciseID, tt.want, got.SafetyReason)
			}
		})
	}
}

func TestSearchExercises_HonoursEquipmentLevelAndInjuries(t *testing.T) {
	expert := exerciseOf("expert-press", taxonomy.MuscleGroupChest, taxonomy.EquipmentDumbbell, taxonomy.CategoryStrength)
	expert.Level = taxonomy.LevelExpert
	cat := &listCatalog{all: []port.Exercise{
		exerciseOf("db-press", taxonomy.MuscleGroupChest, taxonomy.EquipmentDumbbell, taxonomy.CategoryStrength),
		exerciseOf("pushup", taxonomy.MuscleGroupChest, taxonomy.EquipmentBodyOnly, taxonomy.CategoryStrength),
		exerciseOf("machine-press", taxonomy.MuscleGroupChest, taxonomy.EquipmentMachine, taxonomy.CategoryStrength),
		exerciseOf("cable-fly", taxonomy.MuscleGroupChest, taxonomy.EquipmentCable, taxonomy.CategoryStrength),
		exerciseOf("atlas-stone", taxonomy.MuscleGroupChest, taxonomy.EquipmentOther, taxonomy.CategoryStrength),
		exerciseOf("db-curl", taxonomy.MuscleGroupBiceps, taxonomy.EquipmentDumbbell, taxonomy.CategoryStrength),
		expert,
	}}
	athlete := &service.Athlete{
		Equipment: []taxonomy.Equipment{taxonomy.EquipmentBodyOnly, taxonomy.EquipmentDumbbell},
		Level:     taxonomy.LevelIntermediate,
		Injuries:  []service.Injury{{Region: taxonomy.JointRegionElbow, Severity: taxonomy.InjurySeveritySevere}},
	}

	got, err := searchExercises(context.Background(), cat, &SearchArgs{MuscleGroups: []string{"CHEST"}}, athlete)
	if err != nil {
		t.Fatalf("search: %v", err)
	}

	gotIDs := make([]string, 0, len(got.Exercises))
	for _, e := range got.Exercises {
		gotIDs = append(gotIDs, e.ID)
	}
	if want := []string{"db-press", "pushup"}; !reflect.DeepEqual(gotIDs, want) {
		t.Errorf("got %v, want %v (no machine/cable/other, no expert, no elbow load)", gotIDs, want)
	}
}

func TestSearchExercises_FindsEligibleExercisesPastTheFirstIneligibleOnes(t *testing.T) {
	pool := make([]port.Exercise, 0, 7)
	for i := range 6 {
		e := exerciseOf(fmt.Sprintf("expert-%d", i), taxonomy.MuscleGroupChest, taxonomy.EquipmentDumbbell, taxonomy.CategoryStrength)
		e.Level = taxonomy.LevelExpert
		pool = append(pool, e)
	}
	pool = append(pool, exerciseOf("db-press", taxonomy.MuscleGroupChest, taxonomy.EquipmentDumbbell, taxonomy.CategoryStrength))
	athlete := &service.Athlete{Equipment: []taxonomy.Equipment{taxonomy.EquipmentDumbbell}, Level: taxonomy.LevelBeginner}

	got, err := searchExercises(context.Background(), &listCatalog{all: pool}, &SearchArgs{MuscleGroups: []string{"CHEST"}}, athlete)
	if err != nil {
		t.Fatalf("search: %v", err)
	}

	// Cutting to the limit before filtering would keep only the expert ones and return nothing.
	if len(got.Exercises) != 1 || got.Exercises[0].ID != "db-press" {
		t.Errorf("got %+v, want [db-press]", got.Exercises)
	}
}

func TestReplaceInjuredExercise_LooksPastManyIneligibleCandidates(t *testing.T) {
	squat := exerciseOf("squat", taxonomy.MuscleGroupQuadriceps, taxonomy.EquipmentBarbell, taxonomy.CategoryStrength)
	pool := make([]port.Exercise, 0, 151)
	for i := range 150 {
		e := exerciseOf(fmt.Sprintf("expert-%03d", i), taxonomy.MuscleGroupQuadriceps, taxonomy.EquipmentMachine, taxonomy.CategoryStrength)
		e.Level = taxonomy.LevelExpert
		pool = append(pool, e)
	}
	pool = append(pool, exerciseOf("leg-press", taxonomy.MuscleGroupQuadriceps, taxonomy.EquipmentMachine, taxonomy.CategoryStrength))
	cat := &listCatalog{
		fakeCatalog: fakeCatalog{byID: map[string]port.Exercise{"squat": squat}, calls: map[string]int{}},
		all:         pool,
	}
	athlete := &service.Athlete{
		Equipment: service.DefaultGymEquipment(),
		Level:     taxonomy.LevelBeginner,
		Injuries:  []service.Injury{{Region: taxonomy.JointRegionAnkleFoot, Severity: taxonomy.InjurySeverityMild}},
	}

	got, err := replaceInjuredExercise(context.Background(), cat, "squat", nil, athlete)
	if err != nil {
		t.Fatalf("replace: %v", err)
	}
	// Ranking only a limited first slice would see none a beginner may do.
	if got.SubstituteExerciseID != "leg-press" {
		t.Errorf("got %+v, want leg-press", got)
	}
}

func TestReplaceInjuredExercise_SkipsExercisesLoadingASeverelyInjuredMuscle(t *testing.T) {
	squat := exerciseOf("squat", taxonomy.MuscleGroupQuadriceps, taxonomy.EquipmentBarbell, taxonomy.CategoryStrength)
	pushup := exerciseOf("pushup", taxonomy.MuscleGroupChest, taxonomy.EquipmentBodyOnly, taxonomy.CategoryStrength)
	pushup.SecondaryMuscles = []taxonomy.MuscleGroup{taxonomy.MuscleGroupTriceps}
	cat := &listCatalog{
		fakeCatalog: fakeCatalog{byID: map[string]port.Exercise{"squat": squat}, calls: map[string]int{}},
		all:         []port.Exercise{pushup},
	}
	athlete := &service.Athlete{
		Equipment: service.DefaultGymEquipment(),
		Level:     taxonomy.LevelBeginner,
		Injuries:  []service.Injury{{Region: taxonomy.JointRegionElbow, Severity: taxonomy.InjurySeveritySevere}},
	}

	got, err := replaceInjuredExercise(context.Background(), cat, "squat", []taxonomy.MuscleGroup{taxonomy.MuscleGroupChest}, athlete)
	if err != nil {
		t.Fatalf("replace: %v", err)
	}
	if got.SubstituteExerciseID != "" {
		t.Errorf("got %q, want no substitute: pushup loads the severely injured triceps", got.SubstituteExerciseID)
	}
}

func TestSearchExercises_KeepsTheLimitPerMuscle(t *testing.T) {
	pool := make([]port.Exercise, 0, 16)
	for i := range 8 {
		pool = append(pool, exerciseOf(fmt.Sprintf("chest-%d", i), taxonomy.MuscleGroupChest, taxonomy.EquipmentDumbbell, taxonomy.CategoryStrength))
		pool = append(pool, exerciseOf(fmt.Sprintf("back-%d", i), taxonomy.MuscleGroupLats, taxonomy.EquipmentDumbbell, taxonomy.CategoryStrength))
	}
	athlete := &service.Athlete{Equipment: []taxonomy.Equipment{taxonomy.EquipmentDumbbell}, Level: taxonomy.LevelBeginner}

	got, err := searchExercises(context.Background(), &listCatalog{all: pool},
		&SearchArgs{MuscleGroups: []string{"CHEST", "LATS"}, Limit: 3}, athlete)
	if err != nil {
		t.Fatalf("search: %v", err)
	}

	var chest, lats int
	for _, e := range got.Exercises {
		switch e.PrimaryMuscle {
		case string(taxonomy.MuscleGroupChest):
			chest++
		case string(taxonomy.MuscleGroupLats):
			lats++
		}
	}
	if chest != 3 || lats != 3 {
		t.Errorf("got %d chest and %d lats, want 3 of each", chest, lats)
	}
}

func TestSearchExercises_HonoursRequestedEquipment(t *testing.T) {
	pool := []port.Exercise{
		exerciseOf("bb-press", taxonomy.MuscleGroupChest, taxonomy.EquipmentBarbell, taxonomy.CategoryStrength),
		exerciseOf("db-press", taxonomy.MuscleGroupChest, taxonomy.EquipmentDumbbell, taxonomy.CategoryStrength),
	}
	athlete := &service.Athlete{Equipment: service.DefaultGymEquipment(), Level: taxonomy.LevelBeginner}

	got, err := searchExercises(context.Background(), &listCatalog{all: pool},
		&SearchArgs{MuscleGroups: []string{"CHEST"}, Equipment: []string{"DUMBBELL"}}, athlete)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(got.Exercises) != 1 || got.Exercises[0].ID != "db-press" {
		t.Errorf("got %+v, want [db-press]", got.Exercises)
	}
}

// An exercise kept despite an injury carries its max RPE in the tuple, beside
// its name, so the cap is in view when the model picks it. Others stay 6 long.
func TestBuildExerciseTuple_CarriesTheInjuryCap(t *testing.T) {
	ex := exerciseOf("squat", taxonomy.MuscleGroupQuadriceps, taxonomy.EquipmentBarbell, taxonomy.CategoryStrength)
	limited := candidate{exercise: ex, verdict: service.Verdict{MaxRPE: 7}}
	free := candidate{exercise: ex}

	if got := buildExerciseTuple(&limited, movementTypeCompound); len(got) != 7 || got[6] != "max RPE 7" {
		t.Errorf("limited tuple = %v, want a 7th element \"max RPE 7\"", got)
	}
	if got := buildExerciseTuple(&free, movementTypeCompound); len(got) != 6 {
		t.Errorf("free tuple = %v, want 6 elements", got)
	}
}
