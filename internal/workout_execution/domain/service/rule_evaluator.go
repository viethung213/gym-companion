package service

import (
	"math"
	"strings"

	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
)

// EvaluationContext carries optional stateful frame context (rest baselines, FSM phase).
type EvaluationContext struct {
	BaselinesY  map[int]float64
	ActivePhase string // optional override from FSM ("rest", "transition", "active")
}

// RuleEvaluator defines the interface for evaluating COCO-17 landmarks against v2.0 exercise motion rules.
type RuleEvaluator interface {
	Evaluate(landmarks []vo.SkeletonPoint, rule *vo.ExerciseMotionRule, cameraAngle string) vo.EvaluationResult
	EvaluateFrame(
		landmarks []vo.SkeletonPoint,
		rule *vo.ExerciseMotionRule,
		cameraAngle string,
		evalCtx *EvaluationContext,
	) vo.EvaluationResult
}

// DefaultRuleEvaluator implements RuleEvaluator using the 100% formula-driven v2.0 FormulaEngine.
type DefaultRuleEvaluator struct {
	engine *FormulaEngine
}

var _ RuleEvaluator = (*DefaultRuleEvaluator)(nil)

// NewDefaultRuleEvaluator constructs a DefaultRuleEvaluator with its own FormulaEngine instance.
func NewDefaultRuleEvaluator() *DefaultRuleEvaluator {
	return &DefaultRuleEvaluator{
		engine: NewFormulaEngine(),
	}
}

// Engine returns the underlying FormulaEngine for evaluating auxiliary expressions (such as rep travel).
func (e *DefaultRuleEvaluator) Engine() *FormulaEngine {
	return e.engine
}

// Evaluate applies the v2.0 rules statelessly without rest baselines.
func (e *DefaultRuleEvaluator) Evaluate(
	landmarks []vo.SkeletonPoint,
	rule *vo.ExerciseMotionRule,
	cameraAngle string,
) vo.EvaluationResult {
	return e.EvaluateFrame(landmarks, rule, cameraAngle, nil)
}

// EvaluateFrame evaluates a single frame against a v2.0 ExerciseMotionRule with optional stateful context.
func (e *DefaultRuleEvaluator) EvaluateFrame(
	landmarks []vo.SkeletonPoint,
	rule *vo.ExerciseMotionRule,
	cameraAngle string,
	evalCtx *EvaluationContext,
) vo.EvaluationResult {
	if rule == nil {
		return vo.EvaluationResult{
			Passed:         false,
			FormScore:      0,
			DetectedErrors: []string{"ERR_RULE_NOT_CONFIGURED"},
			OverallStatus:  "Danger",
			WorstSeverity:  2,
			DetectedView:   "unknown",
		}
	}

	if len(landmarks) == 0 {
		return vo.EvaluationResult{
			Passed:         false,
			FormScore:      0,
			DetectedErrors: []string{"ERR_NO_PERSON_DETECTED"},
			OverallStatus:  "Danger",
			WorstSeverity:  2,
			DetectedView:   "unknown",
		}
	}

	var baselines map[int]float64
	var overridePhase string
	if evalCtx != nil {
		baselines = evalCtx.BaselinesY
		overridePhase = strings.ToLower(strings.TrimSpace(evalCtx.ActivePhase))
	}

	landmarkMap := make(map[int]vo.SkeletonPoint, len(landmarks))
	for _, lm := range landmarks {
		landmarkMap[lm.Index] = lm
	}

	minConf := rule.MinConfidence
	if minConf <= 0 {
		minConf = 0.25
	}

	// 1. Verify full-body visibility (at least one shoulder and one hip visible)
	if !hasShoulderAndHipVisibility(landmarkMap, minConf) {
		return vo.EvaluationResult{
			Passed:         false,
			FormScore:      80,
			DetectedErrors: []string{"ERR_LOW_KEYPOINT_VISIBILITY"},
			OverallStatus:  "Warning",
			WorstSeverity:  1,
			DetectedView:   "unknown",
			ActivePhase:    "rest",
			PrereqsPassed:  false,
			ActiveRules: []vo.RuleEvalItem{
				{
					Metric:    "ERR_LOW_KEYPOINT_VISIBILITY",
					ErrorCode: "ERR_LOW_KEYPOINT_VISIBILITY",
					Severity:  1,
					Status:    "Warning",
				},
			},
		}
	}

	fCtx := &FormulaContext{
		ConfThreshold: minConf,
		BaselinesY:    baselines,
		FacingDir:     ComputeFacingDir(landmarkMap, minConf),
		HasFacingDir:  true,
	}

	// 2. Resolve active view (front/side)
	detectedView := DetectView(landmarkMap, minConf)
	activeView := strings.ToLower(strings.TrimSpace(cameraAngle))
	if activeView == "" || activeView == "auto" || activeView == "any" {
		activeView = detectedView
	}

	// 3. Evaluate primary phase_detection metric
	var (
		trajectoryVal float64
		hasTrajectory bool
		detectedPhase = "rest"
	)
	if rule.PhaseDetection != nil && rule.PhaseDetection.Compute.Formula != "" {
		val, ok := e.engine.Evaluate(landmarkMap, rule.PhaseDetection.Compute, fCtx)
		if !ok {
			return vo.EvaluationResult{
				Passed:         false,
				FormScore:      80,
				DetectedErrors: []string{"ERR_MISSING_LANDMARKS"},
				OverallStatus:  "Warning",
				WorstSeverity:  1,
				DetectedView:   activeView,
				ActivePhase:    "rest",
				PrereqsPassed:  false,
				ActiveRules: []vo.RuleEvalItem{
					{
						Metric:    "ERR_MISSING_LANDMARKS",
						ErrorCode: "ERR_MISSING_LANDMARKS",
						Severity:  1,
						Status:    "Warning",
					},
				},
			}
		}
		trajectoryVal = val
		hasTrajectory = true
		detectedPhase = classifyPhase(rule.PhaseDetection.Thresholds, val)
	}

	rulePhase := detectedPhase
	if overridePhase != "" {
		rulePhase = overridePhase
	}

	var (
		activeRules    []vo.RuleEvalItem
		detectedErrors []string
		worstSeverity  int
		totalScore     float32 = 100.0
		prereqsPassed          = true
	)

	// 4. Evaluate prerequisites against detectedPhase
	for _, prereq := range rule.Prerequisites {
		if !matchesViewV2(prereq.ApplyForView, activeView) {
			continue
		}
		if !matchesPrereqPhase(prereq.ApplyInPhases, detectedPhase) {
			continue
		}

		val, ok := e.engine.Evaluate(landmarkMap, prereq.Compute, fCtx)
		if !ok || !prereq.Compare.Matches(val) {
			prereqsPassed = false
			errCode := prereq.ErrorCode
			if errCode == "" {
				errCode = "ERR_PREREQ_VIOLATION"
			}
			activeRules = append(activeRules, vo.RuleEvalItem{
				Metric:    errCode,
				ErrorCode: errCode,
				Value:     round2(val),
				Severity:  2,
				Status:    "Danger",
			})
			detectedErrors = append(detectedErrors, errCode)
			totalScore -= 20.0
			if 2 > worstSeverity {
				worstSeverity = 2
			}
		}
	}

	// 5. Evaluate form criteria rules
	for _, criterion := range rule.Rules {
		if !matchesRulePhase(criterion.ApplyInPhases, rulePhase) {
			continue
		}
		if !matchesViewV2(criterion.ApplyForView, activeView) {
			continue
		}

		val, ok := e.engine.Evaluate(landmarkMap, criterion.Compute, fCtx)
		if !ok {
			continue
		}

		severity := 0
		matchedErrCode := ""
		status := "Correct"

		for _, rng := range criterion.Ranges {
			if !rng.Matches(val) {
				continue
			}
			severity = rng.Severity
			if severity > 0 {
				matchedErrCode = rng.ErrorCode
				if matchedErrCode == "" {
					matchedErrCode = criterion.ErrorCode
				}
				if severity >= 2 {
					status = "Danger"
				} else {
					status = "Warning"
				}
			}
			break
		}

		activeRules = append(activeRules, vo.RuleEvalItem{
			Metric:    criterion.Metric,
			ErrorCode: matchedErrCode,
			Value:     round2(val),
			Severity:  severity,
			Status:    status,
		})

		if severity > 0 {
			errCode := matchedErrCode
			if errCode == "" {
				errCode = "ERR_" + strings.ToUpper(criterion.Metric)
			}
			detectedErrors = append(detectedErrors, errCode)

			penalty := criterion.PenaltyPerError
			if penalty <= 0 {
				penalty = 10.0
			}
			if severity >= 2 {
				totalScore -= penalty * 2.0
			} else {
				totalScore -= penalty
			}

			if severity > worstSeverity {
				worstSeverity = severity
			}
		}
	}

	if totalScore < 0 {
		totalScore = 0
	}

	overallStatus := "Correct"
	if worstSeverity >= 2 {
		overallStatus = "Danger"
	} else if worstSeverity == 1 {
		overallStatus = "Warning"
	}

	return vo.EvaluationResult{
		Passed:             worstSeverity == 0,
		FormScore:          totalScore,
		DetectedErrors:     detectedErrors,
		CalculatedAngle:    float32(trajectoryVal),
		HasCalculatedAngle: hasTrajectory,
		OverallStatus:      overallStatus,
		WorstSeverity:      worstSeverity,
		DetectedView:       activeView,
		ActivePhase:        rulePhase,
		PrereqsPassed:      prereqsPassed,
		ActiveRules:        activeRules,
	}
}

// DetectView determines whether the user is facing "front" or "side" relative to the camera.
// Matches the Python ExerciseEvaluator.detect_view heuristic in a scale-invariant way.
func DetectView(landmarkMap map[int]vo.SkeletonPoint, minConf float32) string {
	lSh, okLS := landmarkMap[5]
	rSh, okRS := landmarkMap[6]
	lHp, okLH := landmarkMap[11]
	rHp, okRH := landmarkMap[12]

	if !okLS || !okRS || !okLH || !okRH {
		return "side"
	}
	if lSh.Visibility < minConf || rSh.Visibility < minConf ||
		lHp.Visibility < minConf || rHp.Visibility < minConf {
		return "side"
	}

	midShX := 0.5 * (float64(lSh.X) + float64(rSh.X))
	midShY := 0.5 * (float64(lSh.Y) + float64(rSh.Y))
	midHpX := 0.5 * (float64(lHp.X) + float64(rHp.X))
	midHpY := 0.5 * (float64(lHp.Y) + float64(rHp.Y))

	torsoLen := math.Hypot(midShX-midHpX, midShY-midHpY)
	if torsoLen < 1e-6 {
		return "front"
	}

	shRatio := math.Abs(float64(lSh.X)-float64(rSh.X)) / torsoLen
	hipRatio := math.Abs(float64(lHp.X)-float64(rHp.X)) / torsoLen

	if shRatio < 0.35 && hipRatio < 0.32 {
		return "side"
	}
	if shRatio >= 0.35 {
		return "front"
	}
	if shRatio < hipRatio {
		return "side"
	}
	return "front"
}

func hasShoulderAndHipVisibility(landmarkMap map[int]vo.SkeletonPoint, minConf float32) bool {
	cSh := maxVisibility(landmarkMap, 5, 6)
	cHp := maxVisibility(landmarkMap, 11, 12)
	return cSh >= minConf && cHp >= minConf
}

func maxVisibility(landmarkMap map[int]vo.SkeletonPoint, i1, i2 int) float32 {
	var best float32
	if p, ok := landmarkMap[i1]; ok && p.Visibility > best {
		best = p.Visibility
	}
	if p, ok := landmarkMap[i2]; ok && p.Visibility > best {
		best = p.Visibility
	}
	return best
}

func classifyPhase(th vo.PhaseThresholds, val float64) string {
	if th.Active.Matches(val) {
		return "active"
	}
	if th.Rest.Matches(val) {
		return "rest"
	}
	return "transition"
}

func matchesViewV2(applyView, activeView string) bool {
	applyView = strings.ToLower(strings.TrimSpace(applyView))
	activeView = strings.ToLower(strings.TrimSpace(activeView))
	if applyView == "" || applyView == "any" || applyView == "all" || activeView == "" || activeView == "unknown" {
		return true
	}
	return applyView == activeView
}

func matchesPrereqPhase(applyPhases []string, targetPhase string) bool {
	if len(applyPhases) == 0 || targetPhase == "" {
		return true
	}
	for _, ph := range applyPhases {
		if ph == "all" || ph == "any" || ph == targetPhase {
			return true
		}
	}
	return false
}

func matchesRulePhase(applyPhases []string, currentPhase string) bool {
	if len(applyPhases) == 0 {
		return currentPhase == "active"
	}
	for _, ph := range applyPhases {
		if ph == "all" || ph == "any" || ph == currentPhase {
			return true
		}
	}
	return false
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
