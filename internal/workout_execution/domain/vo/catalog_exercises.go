package vo

// UnspecifiedMuscle stands for an exercise whose primary muscle is not known.
const UnspecifiedMuscle = "UNSPECIFIED"

// CatalogExercise is what workout execution reads about an exercise from the catalog.
type CatalogExercise struct {
	// PrimaryMuscle is the catalog muscle group without its enum prefix, such as CHEST.
	PrimaryMuscle string
	// Timed reports that the catalog measures the exercise in seconds.
	Timed bool
}

// CatalogExercises maps exercise ids to their catalog details. An id the
// catalog does not have is absent.
type CatalogExercises map[string]CatalogExercise

// Timed returns the exercises measured in seconds.
func (c CatalogExercises) Timed() TimedExercises {
	timed := make(TimedExercises)
	for id, exercise := range c {
		if exercise.Timed {
			timed[id] = true
		}
	}
	return timed
}

// PrimaryMuscle returns the exercise's primary muscle, or UnspecifiedMuscle
// when the catalog does not know the exercise or its muscle.
func (c CatalogExercises) PrimaryMuscle(exerciseID string) string {
	if exercise, ok := c[exerciseID]; ok && exercise.PrimaryMuscle != "" {
		return exercise.PrimaryMuscle
	}
	return UnspecifiedMuscle
}
