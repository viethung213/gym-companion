package rule

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/viethung213/gym-companion/internal/shared/telemetry"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/port"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/derror"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/repository"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
)

const (
	defaultMinConfidence    = 0.25
	defaultWarningCooldown  = 3 * time.Second
	defaultDangerCooldown   = 1500 * time.Millisecond
	defaultViolationMaxDur  = 5 * time.Second
	defaultRepsTimeCeiling  = 10 * time.Minute
	defaultTimedTimeCeiling = 30 * time.Minute
)

// CachedRuleProvider implements repository.ExerciseRuleProvider by fetching v2.0 rule and dialogue
// JSON assets strictly from DB-configured S3/HTTP URLs and caching them in memory.
type CachedRuleProvider struct {
	specRepo        repository.MotionSpecificationRepository
	storageProvider port.ObjectStorageProvider
	httpClient      *http.Client
	cache           sync.Map
}

var _ repository.ExerciseRuleProvider = (*CachedRuleProvider)(nil)

// NewCachedRuleProvider creates a new CachedRuleProvider.
func NewCachedRuleProvider(
	specRepo repository.MotionSpecificationRepository,
	storageProvider port.ObjectStorageProvider,
) *CachedRuleProvider {
	return &CachedRuleProvider{
		specRepo:        specRepo,
		storageProvider: storageProvider,
		httpClient:      telemetry.NewHTTPClient(10 * time.Second),
	}
}

// SetRule explicitly populates or overrides an exercise rule in the in-memory cache.
func (p *CachedRuleProvider) SetRule(exerciseID string, rule *vo.ExerciseMotionRule) {
	if exerciseID != "" && rule != nil {
		p.cache.Store(exerciseID, rule)
	}
}

// GetRule returns the v2.0 ExerciseMotionRule for exerciseID.
// Flow: in-memory cache -> MotionSpecification in DB -> download from S3/HTTP -> parse -> cache.
func (p *CachedRuleProvider) GetRule(ctx context.Context, exerciseID string) (*vo.ExerciseMotionRule, error) {
	exerciseID = strings.TrimSpace(exerciseID)
	if exerciseID == "" {
		return nil, fmt.Errorf("exercise_id cannot be empty")
	}

	if val, ok := p.cache.Load(exerciseID); ok {
		if rule, okRule := val.(*vo.ExerciseMotionRule); okRule {
			return rule, nil
		}
	}

	if p.specRepo == nil {
		return nil, fmt.Errorf("motion specification repository is not configured")
	}

	spec, err := p.specRepo.FindByExerciseID(ctx, exerciseID)
	if err != nil {
		if errors.Is(err, derror.ErrMotionSpecNotFound) {
			return nil, fmt.Errorf("motion specification not found for exercise_id %s: %w", exerciseID, err)
		}
		return nil, fmt.Errorf("find motion specification for %s: %w", exerciseID, err)
	}
	if spec == nil {
		return nil, fmt.Errorf("motion specification not found for exercise_id: %s", exerciseID)
	}

	rulesURL := strings.TrimSpace(spec.LocalRulesURL())
	if rulesURL == "" {
		return nil, fmt.Errorf("local_rules_url is not configured for exercise_id: %s", exerciseID)
	}

	ruleBytes, err := p.fetchAsset(ctx, rulesURL, "rules", exerciseID)
	if err != nil {
		return nil, fmt.Errorf("fetch rules asset for exercise %s (%s): %w", exerciseID, rulesURL, err)
	}

	motionRule, err := ParseMotionRuleBytes(
		exerciseID, spec.ExerciseName(), spec.RecommendedCameraAngle(), ruleBytes,
	)
	if err != nil {
		return nil, fmt.Errorf("parse motion rule asset for exercise %s: %w", exerciseID, err)
	}

	p.cache.Store(exerciseID, motionRule)
	return motionRule, nil
}

// ParseMotionRuleBytes parses a v2.0 rule JSON into an ExerciseMotionRule.
// Dialogue assets are owned and resolved client-side by FE via dialogue_engine_url.
func ParseMotionRuleBytes(
	exerciseID string,
	specName string,
	recommendedCameraAngle string,
	ruleBytes []byte,
) (*vo.ExerciseMotionRule, error) {
	var rawRule rawRuleFileV2
	if err := json.Unmarshal(ruleBytes, &rawRule); err != nil {
		return nil, fmt.Errorf("unmarshal v2 rule json: %w", err)
	}

	if rawRule.PhaseDetection == nil || strings.TrimSpace(rawRule.PhaseDetection.Compute.Formula) == "" {
		return nil, fmt.Errorf("v2 rule requires phase_detection.compute.formula")
	}

	exerciseSlug := strings.TrimSpace(rawRule.Exercise)
	if exerciseSlug == "" {
		exerciseSlug = strings.TrimSpace(exerciseID)
	}

	displayName := strings.TrimSpace(specName)
	if displayName == "" {
		displayName = exerciseSlug
	}

	repType := strings.ToLower(strings.TrimSpace(rawRule.RepType))
	if repType == "" {
		repType = "counted"
	}
	challengeType := vo.ChallengeTypeReps
	timeCeiling := defaultRepsTimeCeiling
	if repType == "timed" || repType == "duration" {
		challengeType = vo.ChallengeTypeDuration
		timeCeiling = defaultTimedTimeCeiling
	}

	phaseDetection := rawRule.PhaseDetection.toDomain()

	var prereqs []vo.PrerequisiteRule
	for _, pr := range rawRule.Prerequisites {
		if strings.TrimSpace(pr.Compute.Formula) == "" {
			return nil, fmt.Errorf("prerequisite %q missing compute.formula", pr.ErrorCode)
		}
		prereqs = append(prereqs, pr.toDomain())
	}

	var repTravel *vo.RepTravelRule
	if rawRule.RequiredRepTravel != nil {
		if strings.TrimSpace(rawRule.RequiredRepTravel.Compute.Formula) == "" {
			return nil, fmt.Errorf("required_rep_travel missing compute.formula")
		}
		rt := rawRule.RequiredRepTravel.toDomain()
		repTravel = &rt
	}

	var criteria []vo.RuleCriterion
	for _, r := range rawRule.Rules {
		if strings.TrimSpace(r.Compute.Formula) == "" {
			return nil, fmt.Errorf("rule %q missing compute.formula", r.Metric)
		}
		criteria = append(criteria, r.toDomain())
	}

	cooldown := vo.AudioCooldownConfig{
		Warning: defaultWarningCooldown,
		Danger:  defaultDangerCooldown,
	}
	if sec, ok := rawRule.AudioCooldownSeconds["warning"]; ok && sec > 0 {
		cooldown.Warning = time.Duration(sec * float64(time.Second))
	}
	if sec, ok := rawRule.AudioCooldownSeconds["danger"]; ok && sec > 0 {
		cooldown.Danger = time.Duration(sec * float64(time.Second))
	}

	return &vo.ExerciseMotionRule{
		SchemaVersion:          rawRule.SchemaVersion,
		ExerciseID:             exerciseID,
		Exercise:               exerciseSlug,
		ExerciseName:           displayName,
		DisplayName:            displayName,
		ChallengeType:          challengeType,
		RepType:                repType,
		MinConfidence:          defaultMinConfidence,
		PhaseDetection:         phaseDetection,
		Prerequisites:          prereqs,
		RequiredRepTravel:      repTravel,
		Rules:                  criteria,
		AudioCooldown:          cooldown,
		TimeCeiling:            timeCeiling,
		ViolationMaxDuration:   defaultViolationMaxDur,
		RecommendedCameraAngle: recommendedCameraAngle,
	}, nil
}

func (p *CachedRuleProvider) fetchAsset(ctx context.Context, fileURL, assetType, exerciseID string) ([]byte, error) {
	fileURL = strings.TrimSpace(fileURL)
	if fileURL == "" {
		return nil, fmt.Errorf("empty file URL")
	}

	if p.storageProvider != nil {
		objectKey := deriveObjectKey(fileURL, assetType, exerciseID)
		if objectKey != "" {
			data, err := p.storageProvider.GetObject(ctx, objectKey, fileURL)
			if err == nil && len(data) > 0 {
				return data, nil
			}
		}
	}

	if strings.HasPrefix(fileURL, "http://") || strings.HasPrefix(fileURL, "https://") {
		fetchCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()

		req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, fileURL, nil)
		if err != nil {
			return nil, fmt.Errorf("create http request for %s: %w", fileURL, err)
		}
		client := p.httpClient
		if client == nil {
			client = &http.Client{Timeout: 5 * time.Second}
		}
		resp, doErr := client.Do(req)
		if doErr != nil {
			return nil, fmt.Errorf("http get %s: %w", fileURL, doErr)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("http get %s returned status %d", fileURL, resp.StatusCode)
		}
		data, readErr := io.ReadAll(resp.Body)
		if readErr != nil {
			return nil, fmt.Errorf("read http response body from %s: %w", fileURL, readErr)
		}
		if len(data) == 0 {
			return nil, fmt.Errorf("empty response body from %s", fileURL)
		}
		return data, nil
	}

	return nil, fmt.Errorf("could not fetch asset from S3 or HTTP: %s", fileURL)
}

func deriveObjectKey(fileURL, assetType, exerciseID string) string {
	if fileURL != "" {
		clean := strings.TrimSpace(fileURL)
		if idx := strings.Index(clean, "/gym-companion-assets/"); idx != -1 {
			return strings.TrimPrefix(clean[idx+len("/gym-companion-assets/"):], "/")
		}
		if idx := strings.Index(clean, "/public/"); idx != -1 {
			sub := clean[idx+len("/public/"):]
			parts := strings.SplitN(sub, "/", 2)
			if len(parts) == 2 {
				return strings.TrimPrefix(parts[1], "/")
			}
		}
		if !strings.HasPrefix(clean, "http://") && !strings.HasPrefix(clean, "https://") {
			return strings.TrimPrefix(clean, "/")
		}
	}

	if assetType == "rules" {
		return fmt.Sprintf("rules/%s_rule.json", exerciseID)
	}
	return fmt.Sprintf("dialogues/%s_dialogue.json", exerciseID)
}

// --- v2.0 Rule JSON DTOs ---

type rawThresholdConditionV2 struct {
	GT  *float64 `json:"gt,omitempty"`
	GTE *float64 `json:"gte,omitempty"`
	LT  *float64 `json:"lt,omitempty"`
	LTE *float64 `json:"lte,omitempty"`
}

func (t rawThresholdConditionV2) toDomain() vo.ThresholdCondition {
	return vo.ThresholdCondition{
		GT:  t.GT,
		GTE: t.GTE,
		LT:  t.LT,
		LTE: t.LTE,
	}
}

type rawComputeSpecV2 struct {
	Op                   string `json:"op,omitempty"`
	Formula              string `json:"formula"`
	SideMode             string `json:"side_mode,omitempty"`
	Unit                 string `json:"unit,omitempty"`
	Joint                *int   `json:"joint,omitempty"`
	MirrorJoint          *int   `json:"mirror_joint,omitempty"`
	Joints               []int  `json:"joints,omitempty"`
	MirrorJoints         []int  `json:"mirror_joints,omitempty"`
	JointsA              []int  `json:"joints_a,omitempty"`
	MirrorJointsA        []int  `json:"mirror_joints_a,omitempty"`
	JointsB              []int  `json:"joints_b,omitempty"`
	MirrorJointsB        []int  `json:"mirror_joints_b,omitempty"`
	RefJoints            []int  `json:"ref_joints,omitempty"`
	RefMirrorJoints      []int  `json:"ref_mirror_joints,omitempty"`
	FallbackJoints       []int  `json:"fallback_joints,omitempty"`
	FallbackMirrorJoints []int  `json:"fallback_mirror_joints,omitempty"`
}

func (c rawComputeSpecV2) toDomain() vo.ComputeSpec {
	return vo.ComputeSpec{
		Op:                   c.Op,
		Formula:              strings.TrimSpace(c.Formula),
		SideMode:             strings.ToLower(strings.TrimSpace(c.SideMode)),
		Unit:                 c.Unit,
		Joint:                c.Joint,
		MirrorJoint:          c.MirrorJoint,
		Joints:               copyIntSlice(c.Joints),
		MirrorJoints:         copyIntSlice(c.MirrorJoints),
		JointsA:              copyIntSlice(c.JointsA),
		MirrorJointsA:        copyIntSlice(c.MirrorJointsA),
		JointsB:              copyIntSlice(c.JointsB),
		MirrorJointsB:        copyIntSlice(c.MirrorJointsB),
		RefJoints:            copyIntSlice(c.RefJoints),
		RefMirrorJoints:      copyIntSlice(c.RefMirrorJoints),
		FallbackJoints:       copyIntSlice(c.FallbackJoints),
		FallbackMirrorJoints: copyIntSlice(c.FallbackMirrorJoints),
	}
}

type rawPhaseThresholdsV2 struct {
	Rest       rawThresholdConditionV2 `json:"rest"`
	Transition rawThresholdConditionV2 `json:"transition"`
	Active     rawThresholdConditionV2 `json:"active"`
}

type rawPhaseDetectionV2 struct {
	Metric     string               `json:"metric"`
	Compute    rawComputeSpecV2     `json:"compute"`
	Thresholds rawPhaseThresholdsV2 `json:"thresholds"`
}

func (p *rawPhaseDetectionV2) toDomain() *vo.PhaseDetectionConfig {
	return &vo.PhaseDetectionConfig{
		Metric:  strings.TrimSpace(p.Metric),
		Compute: p.Compute.toDomain(),
		Thresholds: vo.PhaseThresholds{
			Rest:       p.Thresholds.Rest.toDomain(),
			Transition: p.Thresholds.Transition.toDomain(),
			Active:     p.Thresholds.Active.toDomain(),
		},
	}
}

type rawPrerequisiteV2 struct {
	ErrorCode     string                  `json:"error_code"`
	ApplyForView  string                  `json:"apply_for_view,omitempty"`
	ApplyInPhases []string                `json:"apply_in_phases,omitempty"`
	Compute       rawComputeSpecV2        `json:"compute"`
	Compare       rawThresholdConditionV2 `json:"compare"`
}

func (p rawPrerequisiteV2) toDomain() vo.PrerequisiteRule {
	return vo.PrerequisiteRule{
		ErrorCode:     strings.TrimSpace(p.ErrorCode),
		ApplyForView:  strings.ToLower(strings.TrimSpace(p.ApplyForView)),
		ApplyInPhases: normalizeStringSlice(p.ApplyInPhases),
		Compute:       p.Compute.toDomain(),
		Compare:       p.Compare.toDomain(),
	}
}

type rawRepTravelV2 struct {
	ErrorCode string                  `json:"error_code"`
	Compute   rawComputeSpecV2        `json:"compute"`
	Compare   rawThresholdConditionV2 `json:"compare"`
}

func (r rawRepTravelV2) toDomain() vo.RepTravelRule {
	return vo.RepTravelRule{
		ErrorCode: strings.TrimSpace(r.ErrorCode),
		Compute:   r.Compute.toDomain(),
		Compare:   r.Compare.toDomain(),
	}
}

type rawRuleRangeV2 struct {
	Severity  int      `json:"severity"`
	Min       *float64 `json:"min"`
	Max       *float64 `json:"max"`
	ErrorCode string   `json:"error_code,omitempty"`
}

type rawRuleCriterionV2 struct {
	Metric         string           `json:"metric"`
	ErrorCode      string           `json:"error_code"`
	EvaluationType string           `json:"evaluation_type"`
	ApplyInPhases  []string         `json:"apply_in_phases"`
	ApplyForView   string           `json:"apply_for_view"`
	Compute        rawComputeSpecV2 `json:"compute"`
	Ranges         []rawRuleRangeV2 `json:"ranges"`
}

func (r rawRuleCriterionV2) toDomain() vo.RuleCriterion {
	ranges := make([]vo.RuleRange, 0, len(r.Ranges))
	for _, rng := range r.Ranges {
		ranges = append(ranges, vo.RuleRange{
			Severity:  rng.Severity,
			Min:       rng.Min,
			Max:       rng.Max,
			ErrorCode: strings.TrimSpace(rng.ErrorCode),
		})
	}
	return vo.RuleCriterion{
		Metric:          strings.TrimSpace(r.Metric),
		ErrorCode:       strings.TrimSpace(r.ErrorCode),
		EvaluationType:  strings.ToLower(strings.TrimSpace(r.EvaluationType)),
		ApplyInPhases:   normalizeStringSlice(r.ApplyInPhases),
		ApplyForView:    strings.ToLower(strings.TrimSpace(r.ApplyForView)),
		Compute:         r.Compute.toDomain(),
		Ranges:          ranges,
		PenaltyPerError: 10.0,
	}
}

type rawRuleFileV2 struct {
	SchemaVersion        string               `json:"schema_version"`
	Exercise             string               `json:"exercise"`
	RepType              string               `json:"rep_type"`
	PhaseDetection       *rawPhaseDetectionV2 `json:"phase_detection"`
	Prerequisites        []rawPrerequisiteV2  `json:"prerequisites,omitempty"`
	RequiredRepTravel    *rawRepTravelV2      `json:"required_rep_travel,omitempty"`
	Rules                []rawRuleCriterionV2 `json:"rules"`
	AudioCooldownSeconds map[string]float64   `json:"audio_cooldown_seconds,omitempty"`
}

func copyIntSlice(src []int) []int {
	if len(src) == 0 {
		return nil
	}
	dst := make([]int, len(src))
	copy(dst, src)
	return dst
}

func normalizeStringSlice(src []string) []string {
	if len(src) == 0 {
		return nil
	}
	var out []string
	for _, s := range src {
		if clean := strings.ToLower(strings.TrimSpace(s)); clean != "" {
			out = append(out, clean)
		}
	}
	return out
}
