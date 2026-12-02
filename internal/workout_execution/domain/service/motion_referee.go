package service

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
)

// ParticipantStatus defines the active stream status of a participant.
type ParticipantStatus string

const (
	ParticipantStatusWaiting    ParticipantStatus = "WAITING"
	ParticipantStatusActive     ParticipantStatus = "ACTIVE"
	ParticipantStatusSpectating ParticipantStatus = "SPECTATING"
	ParticipantStatusCompleted  ParticipantStatus = "COMPLETED"
)

// RepPhase represents the active phase in a rep cycle.
type RepPhase string

const (
	RepPhaseRest       RepPhase = "REST"
	RepPhaseTransition RepPhase = "TRANSITION"
	RepPhaseActive     RepPhase = "ACTIVE"
)

// MotionRefereeSession coordinates state, time ceilings, scores, biomechanics evaluation,
// rest baselines, rep travel checks, and form violation tracking for an exercise set or match participant.
type MotionRefereeSession struct {
	mu sync.RWMutex

	exerciseID       string
	challengeType    vo.ChallengeType
	timeCeiling      time.Duration
	workoutSessionID string
	matchID          string
	planID           string
	cameraAngle      string
	minConfidence    float32

	status           ParticipantStatus
	isCompleted      bool
	isFinalized      bool
	completionReason string

	confirmedValue  int32
	elapsedDuration time.Duration
	startedAt       time.Time
	scoreSum        float32
	scoreCount      int32

	currentAngle   float32
	personDetected bool

	// Persistence filter state for transient form errors (requires >= 3 frames or >= 150ms)
	errorStreakFrames   map[string]int
	errorStreakDuration map[string]time.Duration
	confirmedErrors     []string

	// Duration challenge specific
	accumulatedDuration          time.Duration
	consecutiveViolationDuration time.Duration
	maxViolationThreshold        time.Duration

	// Rep challenge specific - Strict 3-Phase Sequential Progression
	repPhase           RepPhase
	hasTransitionedIn  bool
	hasReachedActive   bool
	hasTransitionedOut bool
	phaseFrames        int
	phaseDuration      time.Duration
	phaseDetection     *vo.PhaseDetectionConfig
	requiredRepTravel  *vo.RepTravelRule

	// v2.0 stateful baselines & rep travel tracking
	baselinesRest  map[int]float64
	maxTravelInRep map[int]float64
}

// SoloRefereeSession is a type alias for MotionRefereeSession for backward compatibility.
type SoloRefereeSession = MotionRefereeSession

// NewSoloRefereeSession is an alias for NewMotionRefereeSession.
func NewSoloRefereeSession(
	exerciseID string,
	challengeType vo.ChallengeType,
	timeCeiling time.Duration,
	rule *vo.ExerciseMotionRule,
) (*MotionRefereeSession, error) {
	return NewMotionRefereeSession(exerciseID, challengeType, timeCeiling, rule)
}

// NewMotionRefereeSession creates a new referee session for a v2.0 ExerciseMotionRule.
func NewMotionRefereeSession(
	exerciseID string,
	challengeType vo.ChallengeType,
	timeCeiling time.Duration,
	rule *vo.ExerciseMotionRule,
) (*MotionRefereeSession, error) {
	if rule == nil {
		return nil, fmt.Errorf("exercise motion rule is required to initialize referee session: %s", exerciseID)
	}

	const (
		fixedDurationCeiling = 30 * time.Minute
		defaultRepCeiling    = 10 * time.Minute
	)

	normChallengeType := challengeType
	if !normChallengeType.IsValid() {
		if rule.ChallengeType.IsValid() {
			normChallengeType = rule.ChallengeType
		} else {
			normChallengeType = vo.ChallengeTypeReps
		}
	} else if rule.ChallengeType == vo.ChallengeTypeDuration {
		normChallengeType = vo.ChallengeTypeDuration
	}

	if normChallengeType == vo.ChallengeTypeReps && rule.PhaseDetection == nil {
		return nil, fmt.Errorf("exercise motion rule must configure phase_detection for rep challenge: %s", exerciseID)
	}
	if normChallengeType == vo.ChallengeTypeDuration && len(rule.Rules) == 0 && rule.PhaseDetection == nil {
		return nil, fmt.Errorf("exercise motion rule must configure rules or phase_detection for duration challenge: %s", exerciseID)
	}

	ceiling := defaultRepCeiling
	if normChallengeType == vo.ChallengeTypeDuration {
		ceiling = fixedDurationCeiling
	} else if timeCeiling > 0 {
		ceiling = timeCeiling
	}

	minConf := rule.MinConfidence
	if minConf <= 0 {
		minConf = 0.25
	}

	maxViolation := rule.ViolationMaxDuration
	if maxViolation <= 0 {
		maxViolation = 5 * time.Second
	}

	return &MotionRefereeSession{
		exerciseID:            exerciseID,
		challengeType:         normChallengeType,
		timeCeiling:           ceiling,
		minConfidence:         minConf,
		status:                ParticipantStatusActive,
		startedAt:             time.Now(),
		maxViolationThreshold: maxViolation,
		repPhase:              RepPhaseRest,
		phaseDetection:        rule.PhaseDetection,
		requiredRepTravel:     rule.RequiredRepTravel,
		errorStreakFrames:     make(map[string]int),
		errorStreakDuration:   make(map[string]time.Duration),
		baselinesRest:         make(map[int]float64),
		maxTravelInRep:        make(map[int]float64),
	}, nil
}

// UpdateLandmarksState updates rest Y baselines (when in REST) or rep travel displacement (when active/transitioning).
func (s *MotionRefereeSession) UpdateLandmarksState(landmarks []vo.SkeletonPoint, engine *FormulaEngine) {
	if len(landmarks) == 0 {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.isCompleted || s.status == ParticipantStatusWaiting {
		return
	}

	landmarkMap := make(map[int]vo.SkeletonPoint, len(landmarks))
	for _, lm := range landmarks {
		landmarkMap[lm.Index] = lm
	}

	if s.repPhase == RepPhaseRest {
		s.updateRestBaselinesLocked(landmarkMap)
		return
	}

	if s.requiredRepTravel != nil && engine != nil {
		fCtx := &FormulaContext{
			ConfThreshold: s.minConfidence,
			BaselinesY:    s.baselinesRest,
			FacingDir:     ComputeFacingDir(landmarkMap, s.minConfidence),
			HasFacingDir:  true,
		}
		if val, ok := engine.Evaluate(landmarkMap, s.requiredRepTravel.Compute, fCtx); ok {
			jIdx := 11
			if s.requiredRepTravel.Compute.Joint != nil {
				jIdx = *s.requiredRepTravel.Compute.Joint
			}
			if cur, exists := s.maxTravelInRep[jIdx]; !exists || val > cur {
				s.maxTravelInRep[jIdx] = val
			}
		}
	}
}

// BaselinesY returns a defensive copy of the current rest Y baselines.
func (s *MotionRefereeSession) BaselinesY() map[int]float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if len(s.baselinesRest) == 0 {
		return nil
	}
	cp := make(map[int]float64, len(s.baselinesRest))
	for k, v := range s.baselinesRest {
		cp[k] = v
	}
	return cp
}

// ProcessFrame updates the session state given the evaluation result and elapsed time since last frame.
func (s *MotionRefereeSession) ProcessFrame(result vo.EvaluationResult, delta time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.isCompleted || s.status == ParticipantStatusWaiting {
		return
	}

	if s.startedAt.IsZero() {
		s.startedAt = time.Now()
	}

	curElapsed := s.getElapsedLocked()
	if curElapsed > s.elapsedDuration {
		s.elapsedDuration = curElapsed
	}

	remaining := s.timeCeiling - s.elapsedDuration
	isLastFrame := false
	effectiveDelta := delta
	if effectiveDelta >= remaining {
		effectiveDelta = remaining
		isLastFrame = true
	}

	s.elapsedDuration += effectiveDelta

	isNoPerson := len(result.DetectedErrors) == 1 && result.DetectedErrors[0] == "ERR_NO_PERSON_DETECTED"
	s.personDetected = !isNoPerson
	if result.HasCalculatedAngle {
		s.currentAngle = result.CalculatedAngle
	}

	filteredResult := s.applyPersistenceFilterLocked(result, effectiveDelta, isNoPerson)

	if filteredResult.FormScore >= 0 && !isNoPerson {
		s.scoreSum += filteredResult.FormScore
		s.scoreCount++
	}

	if s.challengeType == vo.ChallengeTypeDuration {
		s.processDurationFrame(filteredResult, effectiveDelta)
	} else {
		s.processRepFrame(filteredResult, effectiveDelta)
	}

	if isLastFrame || s.elapsedDuration >= s.timeCeiling {
		s.elapsedDuration = s.timeCeiling
		s.isCompleted = true
		s.status = ParticipantStatusCompleted
		if s.completionReason == "" {
			s.completionReason = "TIMEOUT"
		}
		if s.challengeType == vo.ChallengeTypeDuration && isHoldFormAcceptable(filteredResult) {
			if s.accumulatedDuration+delta >= s.timeCeiling {
				s.accumulatedDuration = s.timeCeiling
				s.confirmedValue = int32(s.timeCeiling.Seconds())
			}
		}
	}
}

func (s *MotionRefereeSession) updateRestBaselinesLocked(landmarkMap map[int]vo.SkeletonPoint) {
	pairs := [][2]int{{5, 6}, {9, 10}, {11, 12}, {13, 14}, {15, 16}}
	for _, pair := range pairs {
		pL, okL := landmarkMap[pair[0]]
		pR, okR := landmarkMap[pair[1]]
		vL := okL && pL.Visibility >= s.minConfidence
		vR := okR && pR.Visibility >= s.minConfidence

		var yVal float64
		switch {
		case vL && vR:
			yVal = 0.5 * (float64(pL.Y) + float64(pR.Y))
		case vL:
			yVal = float64(pL.Y)
		case vR:
			yVal = float64(pR.Y)
		default:
			continue
		}

		for _, j := range pair {
			if prev, exists := s.baselinesRest[j]; !exists {
				s.baselinesRest[j] = yVal
			} else {
				s.baselinesRest[j] = 0.9*prev + 0.1*yVal
			}
		}
	}
}

func (s *MotionRefereeSession) applyPersistenceFilterLocked(
	result vo.EvaluationResult,
	delta time.Duration,
	isNoPerson bool,
) vo.EvaluationResult {
	if isNoPerson {
		s.confirmedErrors = copyStringSlice(result.DetectedErrors)
		return result
	}

	if len(result.DetectedErrors) == 0 {
		for k := range s.errorStreakFrames {
			delete(s.errorStreakFrames, k)
			delete(s.errorStreakDuration, k)
		}
		s.confirmedErrors = nil
		return result
	}

	activeSet := make(map[string]bool, len(result.DetectedErrors))
	var persisted []string
	for _, code := range result.DetectedErrors {
		activeSet[code] = true
		s.errorStreakFrames[code]++
		s.errorStreakDuration[code] += delta
		if s.errorStreakFrames[code] >= 3 || s.errorStreakDuration[code] >= 150*time.Millisecond {
			persisted = append(persisted, code)
		}
	}

	for k := range s.errorStreakFrames {
		if !activeSet[k] {
			delete(s.errorStreakFrames, k)
			delete(s.errorStreakDuration, k)
		}
	}

	s.confirmedErrors = persisted
	if len(persisted) == 0 {
		filtered := result
		filtered.Passed = true
		filtered.FormScore = 100.0
		filtered.DetectedErrors = nil
		filtered.WorstSeverity = 0
		filtered.OverallStatus = "Correct"
		return filtered
	}

	filtered := result
	filtered.Passed = false
	filtered.DetectedErrors = persisted
	return filtered
}

func isHoldFormAcceptable(result vo.EvaluationResult) bool {
	if result.OverallStatus != "" {
		return !strings.EqualFold(result.OverallStatus, "Danger") && result.WorstSeverity < 2
	}
	return result.Passed
}

func (s *MotionRefereeSession) processDurationFrame(result vo.EvaluationResult, delta time.Duration) {
	if s.phaseDetection != nil {
		if !result.HasCalculatedAngle {
			s.repPhase = RepPhaseRest
			return
		}
		val := float64(result.CalculatedAngle)
		th := s.phaseDetection.Thresholds
		isActive := th.Active.Matches(val) && result.PrereqsPassed
		if !isActive {
			if th.Rest.Matches(val) {
				s.repPhase = RepPhaseRest
			} else {
				s.repPhase = RepPhaseTransition
			}
			// If prerequisites fail continuously while trying to hold, track violation if Danger.
			if !result.PrereqsPassed && !isHoldFormAcceptable(result) {
				s.consecutiveViolationDuration += delta
				if s.consecutiveViolationDuration >= s.maxViolationThreshold {
					s.isCompleted = true
					s.status = ParticipantStatusSpectating
					s.completionReason = "FORM_VIOLATION_5S"
				}
			}
			return
		}
		s.repPhase = RepPhaseActive
	}

	if isHoldFormAcceptable(result) {
		s.accumulatedDuration += delta
		if s.accumulatedDuration >= s.timeCeiling {
			s.accumulatedDuration = s.timeCeiling
			s.isCompleted = true
			s.status = ParticipantStatusCompleted
			s.completionReason = "TIMEOUT"
		}
		s.consecutiveViolationDuration = 0
		s.confirmedValue = int32(s.accumulatedDuration.Seconds())
	} else {
		s.consecutiveViolationDuration += delta
		if s.consecutiveViolationDuration >= s.maxViolationThreshold {
			s.isCompleted = true
			s.status = ParticipantStatusSpectating
			s.completionReason = "FORM_VIOLATION_5S"
		}
	}
}

func (s *MotionRefereeSession) processRepFrame(result vo.EvaluationResult, delta time.Duration) {
	if !result.HasCalculatedAngle || s.phaseDetection == nil {
		return
	}

	val := float64(result.CalculatedAngle)
	th := s.phaseDetection.Thresholds
	isRest := th.Rest.Matches(val)
	isActive := th.Active.Matches(val) && !isRest && result.PrereqsPassed
	isTransition := !isRest && !isActive

	switch s.repPhase {
	case RepPhaseRest:
		if isTransition {
			s.repPhase = RepPhaseTransition
			s.hasTransitionedIn = true
			s.hasReachedActive = false
			s.hasTransitionedOut = false
			s.phaseFrames = 1
			s.phaseDuration = delta
		} else if isActive {
			s.repPhase = RepPhaseActive
			s.hasTransitionedIn = false
			s.hasReachedActive = false
			s.hasTransitionedOut = false
			s.phaseFrames = 1
			s.phaseDuration = delta
		}

	case RepPhaseTransition:
		s.phaseFrames++
		s.phaseDuration += delta
		if isActive {
			if s.hasTransitionedIn {
				s.hasReachedActive = true
			}
			s.repPhase = RepPhaseActive
		} else if isRest {
			if s.hasTransitionedIn && s.hasReachedActive && s.hasTransitionedOut &&
				result.PrereqsPassed && s.checkRepTravelLocked() {
				s.confirmedValue++
			}
			s.resetRepCycleLocked()
		} else if isTransition {
			if s.hasReachedActive {
				s.hasTransitionedOut = true
			}
		}

	case RepPhaseActive:
		s.phaseFrames++
		s.phaseDuration += delta
		if isTransition {
			if s.hasReachedActive {
				s.hasTransitionedOut = true
			}
			s.repPhase = RepPhaseTransition
		} else if isRest {
			if s.hasTransitionedIn && s.hasReachedActive &&
				s.phaseFrames >= 8 && s.phaseDuration >= 400*time.Millisecond &&
				result.PrereqsPassed && s.checkRepTravelLocked() {
				s.confirmedValue++
			}
			s.resetRepCycleLocked()
		} else if isActive {
			if !s.hasReachedActive && s.phaseFrames >= 15 {
				s.hasTransitionedIn = true
				s.hasReachedActive = true
			}
		}
	}
}

func (s *MotionRefereeSession) checkRepTravelLocked() bool {
	if s.requiredRepTravel == nil {
		return true
	}
	jIdx := 11
	if s.requiredRepTravel.Compute.Joint != nil {
		jIdx = *s.requiredRepTravel.Compute.Joint
	}
	actual := s.maxTravelInRep[jIdx]
	return s.requiredRepTravel.Compare.Matches(actual)
}

func (s *MotionRefereeSession) resetRepCycleLocked() {
	s.repPhase = RepPhaseRest
	s.hasTransitionedIn = false
	s.hasReachedActive = false
	s.hasTransitionedOut = false
	s.phaseFrames = 0
	s.phaseDuration = 0
	clear(s.maxTravelInRep)
}

// RepPhase returns the current active phase of the rep cycle.
func (s *MotionRefereeSession) RepPhase() RepPhase {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.repPhase
}

// CurrentAngle returns the latest calculated primary phase metric value.
func (s *MotionRefereeSession) CurrentAngle() float32 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.currentAngle
}

// PersonDetected returns whether a person was detected in the latest frame.
func (s *MotionRefereeSession) PersonDetected() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.personDetected
}

// ConfirmedErrors returns a defensive copy of the persistence-filtered errors for the latest frame.
func (s *MotionRefereeSession) ConfirmedErrors() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return copyStringSlice(s.confirmedErrors)
}

// MarkCompleted transitions session to COMPLETED.
func (s *MotionRefereeSession) MarkCompleted(reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	curElapsed := s.getElapsedLocked()
	if curElapsed > s.elapsedDuration {
		s.elapsedDuration = curElapsed
	}
	s.isCompleted = true
	s.status = ParticipantStatusCompleted
	if s.completionReason == "" {
		s.completionReason = reason
	}
}

// MarkSpectating transitions session to completed with SPECTATING status.
func (s *MotionRefereeSession) MarkSpectating(reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	curElapsed := s.getElapsedLocked()
	if curElapsed > s.elapsedDuration {
		s.elapsedDuration = curElapsed
	}
	s.isCompleted = true
	s.status = ParticipantStatusSpectating
	if s.completionReason == "" {
		s.completionReason = reason
	}
}

// Status returns current ParticipantStatus.
func (s *MotionRefereeSession) Status() ParticipantStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.status
}

// IsCompleted returns whether this participant has concluded their workout.
func (s *MotionRefereeSession) IsCompleted() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.isCompleted
}

// CompletionReason returns why the session completed.
func (s *MotionRefereeSession) CompletionReason() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.completionReason
}

// SetCompletionReason sets or updates the completion reason.
func (s *MotionRefereeSession) SetCompletionReason(reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.completionReason = reason
}

// ConfirmedValue returns confirmed reps or duration in seconds.
func (s *MotionRefereeSession) ConfirmedValue() int32 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.confirmedValue
}

// AverageFormScore returns the calculated average form score across all frames.
func (s *MotionRefereeSession) AverageFormScore() float32 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.scoreCount == 0 {
		return 100.0
	}
	return s.scoreSum / float32(s.scoreCount)
}

func (s *MotionRefereeSession) getElapsedLocked() time.Duration {
	elapsed := s.elapsedDuration
	if !s.startedAt.IsZero() && (s.status == ParticipantStatusActive || s.status == ParticipantStatusSpectating) {
		wallElapsed := time.Since(s.startedAt)
		if wallElapsed > elapsed {
			elapsed = wallElapsed
		}
	}
	if elapsed > s.timeCeiling {
		elapsed = s.timeCeiling
	}
	return elapsed
}

// TotalDurationSeconds returns total elapsed time in seconds.
func (s *MotionRefereeSession) TotalDurationSeconds() int32 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return int32(s.getElapsedLocked().Seconds())
}

// RemainingCeilingSeconds returns the countdown seconds until the time ceiling expires.
func (s *MotionRefereeSession) RemainingCeilingSeconds() int32 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rem := s.timeCeiling - s.getElapsedLocked()
	if rem <= 0 {
		return 0
	}
	return int32((rem + time.Second - time.Nanosecond) / time.Second)
}

// ChallengeType returns the normalized ChallengeType for this session.
func (s *MotionRefereeSession) ChallengeType() vo.ChallengeType {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.challengeType
}

// ExerciseID returns the exercise ID for this session.
func (s *MotionRefereeSession) ExerciseID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.exerciseID
}

// SetStatus directly assigns the session's participant status.
func (s *MotionRefereeSession) SetStatus(status ParticipantStatus) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = status
	switch status {
	case ParticipantStatusActive:
		if s.startedAt.IsZero() {
			s.startedAt = time.Now()
		}
	case ParticipantStatusWaiting:
		s.startedAt = time.Time{}
	}
}

// Activate transitions a waiting session to ACTIVE.
func (s *MotionRefereeSession) Activate() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status == ParticipantStatusWaiting {
		s.status = ParticipantStatusActive
		if s.startedAt.IsZero() {
			s.startedAt = time.Now()
		}
	}
}

// StartedAt returns the timestamp when the session became active.
func (s *MotionRefereeSession) StartedAt() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.startedAt
}

// SetStartedAt updates the startedAt timestamp.
func (s *MotionRefereeSession) SetStartedAt(t time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.startedAt = t
}

// Tick advances elapsed time by a specific delta.
func (s *MotionRefereeSession) Tick(delta time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if delta > 0 {
		s.elapsedDuration += delta
	}
}

// IsWaiting reports whether the session is currently waiting for opponent.
func (s *MotionRefereeSession) IsWaiting() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.status == ParticipantStatusWaiting
}

// WorkoutSessionID returns the associated workout session aggregate ID in DB.
func (s *MotionRefereeSession) WorkoutSessionID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.workoutSessionID
}

// SetWorkoutSessionID sets the associated workout session aggregate ID in DB.
func (s *MotionRefereeSession) SetWorkoutSessionID(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.workoutSessionID = id
}

// MatchID returns the match identifier if running in a solo match context.
func (s *MotionRefereeSession) MatchID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.matchID
}

// SetMatchID sets the match identifier.
func (s *MotionRefereeSession) SetMatchID(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.matchID = id
}

// PlanID returns the plan identifier for this session.
func (s *MotionRefereeSession) PlanID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.planID
}

// SetPlanID sets the plan identifier.
func (s *MotionRefereeSession) SetPlanID(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.planID = id
}

// CameraAngle returns the active camera view angle.
func (s *MotionRefereeSession) CameraAngle() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cameraAngle
}

// SetCameraAngle updates the active camera view angle.
func (s *MotionRefereeSession) SetCameraAngle(angle string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cameraAngle = angle
}

// RestoreProgress restores score and accumulated metrics upon reconnecting to an active match.
func (s *MotionRefereeSession) RestoreProgress(confirmedValue int32, formScore float32) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if confirmedValue > s.confirmedValue {
		s.confirmedValue = confirmedValue
		if s.challengeType == vo.ChallengeTypeDuration {
			s.accumulatedDuration = time.Duration(confirmedValue) * time.Second
			s.elapsedDuration = s.accumulatedDuration
		}
	}
	if formScore > 0 && s.scoreCount == 0 {
		s.scoreSum = formScore
		s.scoreCount = 1
	}
}

// IsFinalized returns whether the session has already been finalized and cleaned up.
func (s *MotionRefereeSession) IsFinalized() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.isFinalized
}

// MarkFinalized marks the session as finalized.
func (s *MotionRefereeSession) MarkFinalized() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.isFinalized = true
}

func copyStringSlice(src []string) []string {
	if len(src) == 0 {
		return nil
	}
	dst := make([]string, len(src))
	copy(dst, src)
	return dst
}
