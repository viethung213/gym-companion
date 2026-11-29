package roadmap

import (
	"fmt"
	"math"
	"time"
)

const (
	// ComebackWindow is how far ahead the "ease me back in" lightening reaches.
	ComebackWindow = 7 * 24 * time.Hour
	// ComebackSetRatio is the share of main sets an eased session keeps.
	ComebackSetRatio = 0.7
	// ComebackWeightRatio is the share of the weight an eased line keeps.
	ComebackWeightRatio = 0.9
)

// easable is a session EaseUpcoming would ease, with the phase of its week.
type easable struct {
	session *SessionPlan
	phase   Phase
}

func (r *Roadmap) easableSessions(now time.Time) []easable {
	upcoming := make(map[string]bool)
	for _, s := range r.UpcomingPendingSessions(now) {
		upcoming[s.ID()] = true
	}

	loc := r.Location()
	out := make([]easable, 0, len(upcoming))
	for _, w := range r.weeks {
		if w.Phase() == PhaseDeload {
			continue
		}
		for _, d := range w.Days() {
			for _, s := range d.Sessions() {
				if !s.IsTrainingVolume() || s.Eased() || !upcoming[s.ID()] {
					continue
				}
				if starts := s.StartsAt(loc); starts.Before(now) || !starts.Before(now.Add(ComebackWindow)) {
					continue
				}
				out = append(out, easable{session: s, phase: w.Phase()})
			}
		}
	}
	return out
}

// EasableUpcoming lists the sessions EaseUpcoming would ease at now, without changing them.
func (r *Roadmap) EasableUpcoming(now time.Time) []*SessionPlan {
	easables := r.easableSessions(now)
	out := make([]*SessionPlan, 0, len(easables))
	for _, e := range easables {
		out = append(out, e.session)
	}
	return out
}

// EaseUpcoming eases the EasableUpcoming sessions once and marks them eased; loadSteps is by
// exercise ID. It returns the eased IDs.
func (r *Roadmap) EaseUpcoming(loadSteps map[string]float32, now time.Time) ([]string, error) {
	easables := r.easableSessions(now)
	eased := make([]string, 0, len(easables))
	for _, e := range easables {
		s := e.session
		p := []WorkoutPrescription{copyPrescription(s.info.Prescription)}

		keep := int(math.Floor(float64(s.mainSets())*ComebackSetRatio + 1e-9))
		trimMainSets(p, s.mainSets()-keep)

		band, hasBand := PhaseRPEBand(e.phase)
		for i := range p[0].MainExercises {
			line := &p[0].MainExercises[i]
			line.TargetWeight = easedWeight(line.TargetWeight, loadSteps[line.ExerciseID])
			if hasBand {
				line.TargetRPE = band.Min
			}
		}

		info := s.Info()
		if err := s.RewritePrescription(p[0], info.TargetMuscleGroups, info.Reasoning, now); err != nil {
			return eased, fmt.Errorf("ease session %s: %w", s.ID(), err)
		}
		at := now
		s.info.EasedAt = &at
		eased = append(eased, s.ID())
	}
	return eased, nil
}

// easedWeight is weight less ComebackWeightRatio, rounded down to step. A
// weight with no step, or one that would fall below a single step, is kept.
func easedWeight(weight, step float32) float32 {
	if step <= 0 || weight <= 0 {
		return weight
	}
	// The epsilon absorbs float error just under a whole number of steps.
	steps := math.Floor(float64(weight)*ComebackWeightRatio/float64(step) + 1e-9)
	if steps < 1 {
		return weight
	}
	return float32(steps) * step
}
