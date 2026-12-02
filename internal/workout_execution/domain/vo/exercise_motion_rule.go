package vo

import "time"

// ThresholdCondition defines nullable comparison operators (gt, gte, lt, lte) for phase and rule checks.
type ThresholdCondition struct {
	GT  *float64
	GTE *float64
	LT  *float64
	LTE *float64
}

// IsConfigured reports whether at least one bound is set.
func (c ThresholdCondition) IsConfigured() bool {
	return c.GT != nil || c.GTE != nil || c.LT != nil || c.LTE != nil
}

// Matches checks whether val satisfies all configured bounds.
func (c ThresholdCondition) Matches(val float64) bool {
	if !c.IsConfigured() {
		return false
	}
	if c.GT != nil && val <= *c.GT {
		return false
	}
	if c.GTE != nil && val < *c.GTE {
		return false
	}
	if c.LT != nil && val >= *c.LT {
		return false
	}
	if c.LTE != nil && val > *c.LTE {
		return false
	}
	return true
}

// ComputeSpec describes a v2.0 declarative formula computation and its COCO-17 joint mappings.
type ComputeSpec struct {
	Op                   string
	Formula              string
	SideMode             string
	Unit                 string
	Joint                *int
	MirrorJoint          *int
	Joints               []int
	MirrorJoints         []int
	JointsA              []int
	MirrorJointsA        []int
	JointsB              []int
	MirrorJointsB        []int
	RefJoints            []int
	RefMirrorJoints      []int
	FallbackJoints       []int
	FallbackMirrorJoints []int
}

// PhaseThresholds defines the rest, transition, and active phase boundaries.
type PhaseThresholds struct {
	Rest       ThresholdCondition
	Transition ThresholdCondition
	Active     ThresholdCondition
}

// PhaseDetectionConfig encapsulates the v2.0 declarative configuration for phase & rep tracking.
type PhaseDetectionConfig struct {
	Metric     string
	Compute    ComputeSpec
	Thresholds PhaseThresholds
}

// PrerequisiteRule defines a posture precondition that must hold before counting reps or holding time.
type PrerequisiteRule struct {
	ErrorCode     string
	ApplyForView  string
	ApplyInPhases []string
	Compute       ComputeSpec
	Compare       ThresholdCondition
}

// RepTravelRule defines the minimum joint displacement required for a valid counted rep.
type RepTravelRule struct {
	ErrorCode string
	Compute   ComputeSpec
	Compare   ThresholdCondition
}

// RuleRange defines a severity band (0=Correct, 1=Warning, 2=Danger) for a rule metric.
type RuleRange struct {
	Severity  int
	Min       *float64
	Max       *float64
	ErrorCode string
}

// Matches reports whether val falls within the inclusive [Min, Max] range.
func (r RuleRange) Matches(val float64) bool {
	if r.Min != nil && val < *r.Min {
		return false
	}
	if r.Max != nil && val > *r.Max {
		return false
	}
	return true
}

// RuleCriterion defines a single v2.0 form rule criterion.
type RuleCriterion struct {
	Metric          string
	ErrorCode       string
	EvaluationType  string
	ApplyInPhases   []string
	ApplyForView    string
	Compute         ComputeSpec
	Ranges          []RuleRange
	PenaltyPerError float32
}

// AudioCooldownConfig defines alert cooldown durations for warning and danger feedback.
type AudioCooldownConfig struct {
	Warning time.Duration
	Danger  time.Duration
}

// ExerciseMotionRule encapsulates the v2.0 declarative specification for evaluating exercise form.
type ExerciseMotionRule struct {
	SchemaVersion          string
	ExerciseID             string
	Exercise               string
	ExerciseName           string
	DisplayName            string
	ChallengeType          ChallengeType
	RepType                string // "counted" or "timed"
	MinConfidence          float32
	PhaseDetection         *PhaseDetectionConfig
	Prerequisites          []PrerequisiteRule
	RequiredRepTravel      *RepTravelRule
	Rules                  []RuleCriterion
	AudioCooldown          AudioCooldownConfig
	TimeCeiling            time.Duration
	ViolationMaxDuration   time.Duration
	RecommendedCameraAngle string
}

// SkeletonPoint represents a single COCO-17 joint landmark coordinate.
type SkeletonPoint struct {
	Index      int
	X          float32
	Y          float32
	Z          float32
	Visibility float32
	Presence   float32
}

// RuleEvalItem captures the evaluated metric and severity outcome for one criterion or prerequisite.
type RuleEvalItem struct {
	Metric      string
	ErrorCode   string
	Description string
	Value       float64
	Severity    int
	Status      string
	Comment     string
}

// EvaluationResult captures the outcome of evaluating a frame against an ExerciseMotionRule.
type EvaluationResult struct {
	Passed             bool
	FormScore          float32
	DetectedErrors     []string
	CalculatedAngle    float32
	HasCalculatedAngle bool
	OverallStatus      string // "Correct", "Warning", "Danger", "Unknown"
	WorstSeverity      int    // 0, 1, 2
	DetectedView       string // "front", "side", "unknown"
	ActivePhase        string // "rest", "transition", "active"
	PrereqsPassed      bool
	ActiveRules        []RuleEvalItem
}
