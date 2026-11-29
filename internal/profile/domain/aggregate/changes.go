package aggregate

import (
	"slices"
	"time"

	"github.com/viethung213/gym-companion/internal/profile/domain/vo"
)

// Codes of the fields a ProfileUpdated event reports as changed (profile_updated.proto).
const (
	ChangedWeight          = "weight"
	ChangedHeight          = "height"
	ChangedDateOfBirth     = "date_of_birth"
	ChangedGender          = "gender"
	ChangedGoals           = "goals"
	ChangedExperienceLevel = "experience_level"
	ChangedWorkoutTimes    = "workout_times"
	ChangedEquipment       = "equipment"
	ChangedMuscleGroups    = "muscle_groups"
	ChangedCoachStyle      = "coach_style"
	ChangedTargetWeight    = "target_weight"
	ChangedTargetBodyFat   = "target_body_fat"
	ChangedBodyFat         = "body_fat"
)

// profileState is what an update compares before and after.
type profileState struct {
	weightKg, heightCm   float64
	dateOfBirth          time.Time
	age                  int32
	gender               string
	goals                []string
	experienceLevel      string
	workoutTimes         []string
	equipment            []vo.Equipment
	muscleGroups         []vo.MuscleGroup
	coachStyle           string
	targetWeightKg       float64
	targetBodyFatPercent float64
	bodyFatPercent       float64
	readyForPlan         bool
}

func (p *UserProfile) state() *profileState {
	bio := p.biologicalMetrics
	s := &profileState{
		weightKg:             bio.WeightKg(),
		heightCm:             bio.HeightCm(),
		dateOfBirth:          bio.DateOfBirth(),
		age:                  bio.Age(),
		gender:               bio.Gender(),
		goals:                copyStringSlice(p.goals),
		experienceLevel:      p.experienceLevel,
		workoutTimes:         copyStringSlice(p.preferredWorkoutTimes),
		equipment:            copySlice(p.availableEquipment),
		muscleGroups:         copySlice(p.preferredMuscleGroups),
		coachStyle:           p.coachStyle,
		targetWeightKg:       p.targetWeightKg,
		targetBodyFatPercent: p.targetBodyFatPercent,
		readyForPlan:         len(p.MissingForPlan()) == 0,
	}
	if n := len(p.periodicMetrics); n > 0 {
		s.bodyFatPercent = p.periodicMetrics[n-1].BodyFatPercent()
	}
	return s
}

// changedFields lists the codes of the fields that differ, in the order of the constants above.
func changedFields(before, after *profileState) []string {
	var out []string
	add := func(changed bool, code string) {
		if changed {
			out = append(out, code)
		}
	}
	add(before.weightKg != after.weightKg, ChangedWeight)
	add(before.heightCm != after.heightCm, ChangedHeight)
	add(!before.dateOfBirth.Equal(after.dateOfBirth) || before.age != after.age, ChangedDateOfBirth)
	add(before.gender != after.gender, ChangedGender)
	add(!slices.Equal(before.goals, after.goals), ChangedGoals)
	add(before.experienceLevel != after.experienceLevel, ChangedExperienceLevel)
	add(!slices.Equal(before.workoutTimes, after.workoutTimes), ChangedWorkoutTimes)
	add(!slices.Equal(before.equipment, after.equipment), ChangedEquipment)
	add(!slices.Equal(before.muscleGroups, after.muscleGroups), ChangedMuscleGroups)
	add(before.coachStyle != after.coachStyle, ChangedCoachStyle)
	add(before.targetWeightKg != after.targetWeightKg, ChangedTargetWeight)
	add(before.targetBodyFatPercent != after.targetBodyFatPercent, ChangedTargetBodyFat)
	add(before.bodyFatPercent != after.bodyFatPercent, ChangedBodyFat)
	return out
}
