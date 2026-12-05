package query

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/application/apperror"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/port"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
)

const (
	// MaxTrainingProgressWeeks bounds the weeks one GetTrainingProgress call returns.
	MaxTrainingProgressWeeks = 26
	// strengthExerciseLimit is how many exercises get a strength trend.
	strengthExerciseLimit = 5
)

// TrainingProgressWindow selects one user's completed sessions started in
// [Start, End). Start is a Monday at midnight in the user's time zone, End the
// Monday after the last week; both carry that zone as their location.
type TrainingProgressWindow struct {
	UserID string
	Start  time.Time
	End    time.Time
}

// TrainingWeekRecord sums the completed sessions of one week.
type TrainingWeekRecord struct {
	WeekStart string
	Sessions  int64
	Minutes   int64
}

// TrainingSetGroup counts the sets of one week and exercise lifted with the same weight and reps.
type TrainingSetGroup struct {
	WeekStart  string
	ExerciseID string
	Weight     float32
	Reps       int
	Sets       int64
}

// TrainingExerciseSessions counts the sessions of the window that trained an exercise.
type TrainingExerciseSessions struct {
	ExerciseID string
	Sessions   int64
}

// TrainingProgressRecords is what storage returns for a window; weeks without
// sessions are absent.
type TrainingProgressRecords struct {
	Weeks            []TrainingWeekRecord
	SetGroups        []TrainingSetGroup
	ExerciseSessions []TrainingExerciseSessions
	LifetimeSessions int64
	LifetimeVolumeKg float64
}

// TrainingProgressReader reads a user's training records.
type TrainingProgressReader interface {
	ReadTrainingProgress(context.Context, TrainingProgressWindow) (TrainingProgressRecords, error)
}

// MuscleSets counts the sets that trained one primary muscle.
type MuscleSets struct {
	MuscleGroup string
	Sets        int64
}

// TrainingProgressWeek summarizes one calendar week.
type TrainingProgressWeek struct {
	WeekStart  string
	Sessions   int64
	Sets       int64
	Minutes    int64
	MuscleSets []MuscleSets
}

// StrengthPoint is the best estimated one-rep max of an exercise in one week.
type StrengthPoint struct {
	WeekStart       string
	BestOneRepMaxKg float32
}

// ExerciseStrength is an exercise's estimated one-rep max over the weeks.
type ExerciseStrength struct {
	ExerciseID string
	Points     []StrengthPoint
}

// TrainingProgress is a user's training over the requested weeks.
type TrainingProgress struct {
	Weeks                      []TrainingProgressWeek
	Strength                   []ExerciseStrength
	LifetimeSessions           int64
	LifetimeVolumeKg           float64
	ExerciseDetailsUnavailable bool
}

// GetTrainingProgressQueryHandler builds a user's weekly training progress.
type GetTrainingProgressQueryHandler struct {
	reader  TrainingProgressReader
	catalog port.ExerciseCatalogClient
	zones   port.UserTimeZoneReader
	now     func() time.Time
}

// NewGetTrainingProgressQueryHandler constructs GetTrainingProgressQueryHandler.
func NewGetTrainingProgressQueryHandler(
	reader TrainingProgressReader, catalog port.ExerciseCatalogClient, zones port.UserTimeZoneReader,
) *GetTrainingProgressQueryHandler {
	return &GetTrainingProgressQueryHandler{reader: reader, catalog: catalog, zones: zones, now: time.Now}
}

// Handle returns the user's progress over the last weeks calendar weeks,
// counting the current one, with weeks starting Monday in the user's time zone.
func (h *GetTrainingProgressQueryHandler) Handle(ctx context.Context, userID string, weeks int) (TrainingProgress, error) {
	if userID == "" {
		return TrainingProgress{}, fmt.Errorf("%w: user is required", apperror.ErrInvalidInput)
	}
	if weeks < 1 || weeks > MaxTrainingProgressWeeks {
		return TrainingProgress{}, fmt.Errorf("%w: weeks must be between 1 and %d", apperror.ErrInvalidInput, MaxTrainingProgressWeeks)
	}
	zone, err := h.zones.UserTimeZone(ctx, userID)
	if err != nil {
		return TrainingProgress{}, fmt.Errorf("%w: %w", apperror.ErrUserProfileUnavailable, err)
	}
	window := trainingProgressWindow(h.now(), userID, weeks, zone)
	records, err := h.reader.ReadTrainingProgress(ctx, window)
	if err != nil {
		return TrainingProgress{}, err
	}

	exercises, detailsUnavailable := h.lookupExercises(ctx, records.ExerciseSessions)
	return TrainingProgress{
		Weeks:                      buildWeeks(window, weeks, records, exercises),
		Strength:                   buildStrength(records, exercises, detailsUnavailable),
		LifetimeSessions:           records.LifetimeSessions,
		LifetimeVolumeKg:           records.LifetimeVolumeKg,
		ExerciseDetailsUnavailable: detailsUnavailable,
	}, nil
}

// lookupExercises reads the muscles and units of the trained exercises. The
// counts stay useful without them, so a catalog failure is reported, not returned.
func (h *GetTrainingProgressQueryHandler) lookupExercises(
	ctx context.Context, trained []TrainingExerciseSessions,
) (vo.CatalogExercises, bool) {
	if len(trained) == 0 {
		return vo.CatalogExercises{}, false
	}
	ids := make([]string, 0, len(trained))
	for _, exercise := range trained {
		ids = append(ids, exercise.ExerciseID)
	}
	exercises, err := h.catalog.LookupExercises(ctx, ids)
	if err != nil {
		slog.WarnContext(ctx, "Exercise catalog unavailable; training progress without muscles or strength",
			slog.Any("error", err))
		return vo.CatalogExercises{}, true
	}
	return exercises, false
}

func trainingProgressWindow(now time.Time, userID string, weeks int, zone *time.Location) TrainingProgressWindow {
	year, month, day := now.In(zone).Date()
	today := time.Date(year, month, day, 0, 0, 0, 0, zone)
	// time.Weekday counts from Sunday; weeks here start on Monday.
	monday := today.AddDate(0, 0, -((int(today.Weekday()) + 6) % 7))
	return TrainingProgressWindow{
		UserID: userID,
		Start:  monday.AddDate(0, 0, -7*(weeks-1)),
		End:    monday.AddDate(0, 0, 7),
	}
}

func buildWeeks(
	window TrainingProgressWindow, weeks int, records TrainingProgressRecords, exercises vo.CatalogExercises,
) []TrainingProgressWeek {
	result := make([]TrainingProgressWeek, weeks)
	byStart := make(map[string]*TrainingProgressWeek, weeks)
	for i := range result {
		result[i].WeekStart = window.Start.AddDate(0, 0, 7*i).Format(time.DateOnly)
		byStart[result[i].WeekStart] = &result[i]
	}
	for _, record := range records.Weeks {
		if week, ok := byStart[record.WeekStart]; ok {
			week.Sessions, week.Minutes = record.Sessions, record.Minutes
		}
	}
	muscles := make(map[string]map[string]int64, weeks)
	for _, group := range records.SetGroups {
		week, ok := byStart[group.WeekStart]
		if !ok {
			continue
		}
		week.Sets += group.Sets
		if muscles[group.WeekStart] == nil {
			muscles[group.WeekStart] = make(map[string]int64)
		}
		muscles[group.WeekStart][exercises.PrimaryMuscle(group.ExerciseID)] += group.Sets
	}
	for i := range result {
		for muscle, sets := range muscles[result[i].WeekStart] {
			result[i].MuscleSets = append(result[i].MuscleSets, MuscleSets{MuscleGroup: muscle, Sets: sets})
		}
		slices.SortFunc(result[i].MuscleSets, func(a, b MuscleSets) int {
			return cmp.Or(cmp.Compare(b.Sets, a.Sets), cmp.Compare(a.MuscleGroup, b.MuscleGroup))
		})
	}
	return result
}

// buildStrength follows the weighted exercises trained in the most sessions.
// Without the catalog a timed hold cannot be told from a lift, so it returns none.
func buildStrength(
	records TrainingProgressRecords, exercises vo.CatalogExercises, detailsUnavailable bool,
) []ExerciseStrength {
	if detailsUnavailable {
		return nil
	}
	best := make(map[string]map[string]float32)
	for _, group := range records.SetGroups {
		if exercises[group.ExerciseID].Timed {
			continue
		}
		oneRepMax := aggregate.Calculate1RMEpley(group.Weight, group.Reps)
		if oneRepMax <= 0 {
			continue
		}
		if best[group.ExerciseID] == nil {
			best[group.ExerciseID] = make(map[string]float32)
		}
		best[group.ExerciseID][group.WeekStart] = max(best[group.ExerciseID][group.WeekStart], oneRepMax)
	}

	ranked := slices.Clone(records.ExerciseSessions)
	slices.SortFunc(ranked, func(a, b TrainingExerciseSessions) int {
		return cmp.Or(cmp.Compare(b.Sessions, a.Sessions), cmp.Compare(a.ExerciseID, b.ExerciseID))
	})
	var strength []ExerciseStrength
	for _, exercise := range ranked {
		weeks := best[exercise.ExerciseID]
		if len(weeks) == 0 {
			continue
		}
		trend := ExerciseStrength{ExerciseID: exercise.ExerciseID}
		for week, oneRepMax := range weeks {
			trend.Points = append(trend.Points, StrengthPoint{WeekStart: week, BestOneRepMaxKg: oneRepMax})
		}
		slices.SortFunc(trend.Points, func(a, b StrengthPoint) int { return cmp.Compare(a.WeekStart, b.WeekStart) })
		strength = append(strength, trend)
		if len(strength) == strengthExerciseLimit {
			break
		}
	}
	return strength
}
