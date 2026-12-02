package rule

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/derror"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
)

const sampleSquatRuleV2JSON = `{
  "schema_version": "2.0",
  "exercise": "squat",
  "rep_type": "counted",
  "phase_detection": {
    "metric": "knee_angle",
    "compute": {
      "op": "ANGLE_3P",
      "joints": [11, 13, 15],
      "mirror_joints": [12, 14, 16],
      "side_mode": "best_conf",
      "unit": "deg",
      "formula": "rad2deg(acos(clamp(dot(P[11]-P[13], P[15]-P[13]) / (norm(P[11]-P[13]) * norm(P[15]-P[13]) + 1e-6), -1, 1)))"
    },
    "thresholds": {
      "rest": { "gt": 160 },
      "transition": { "gt": 100, "lte": 160 },
      "active": { "lte": 100 }
    }
  },
  "prerequisites": [
    {
      "error_code": "ERR_PREREQ_STANDING_UPRIGHT",
      "compute": {
        "op": "BODY_INCLINE",
        "joints": [15, 5],
        "mirror_joints": [16, 6],
        "side_mode": "midpoint",
        "unit": "deg",
        "formula": "rad2deg(asin(clamp(abs(P[5].y - P[15].y) / (norm(P[5] - P[15]) + 1e-6), 0, 1)))",
        "fallback_joints": [13, 5],
        "fallback_mirror_joints": [14, 6]
      },
      "compare": { "gte": 45.0 }
    }
  ],
  "rules": [
    {
      "metric": "squat_depth",
      "error_code": "ERR_SQUAT_DEPTH",
      "evaluation_type": "upper_bound",
      "apply_in_phases": ["active"],
      "apply_for_view": "side",
      "compute": {
        "op": "ANGLE_3P",
        "joints": [11, 13, 15],
        "mirror_joints": [12, 14, 16],
        "side_mode": "best_conf",
        "unit": "deg",
        "formula": "rad2deg(acos(clamp(dot(P[11]-P[13], P[15]-P[13]) / (norm(P[11]-P[13]) * norm(P[15]-P[13]) + 1e-6), -1, 1)))"
      },
      "ranges": [
        { "severity": 0, "min": 70.0, "max": 100.0 },
        { "severity": 1, "min": 100.0, "max": 115.0, "error_code": "ERR_SQUAT_DEPTH" },
        { "severity": 2, "min": 115.0, "max": null, "error_code": "ERR_SQUAT_DEPTH" }
      ]
    }
  ],
  "audio_cooldown_seconds": { "warning": 3.0, "danger": 1.5 }
}`

const samplePlankRuleV2JSON = `{
  "schema_version": "2.0",
  "exercise": "plank",
  "rep_type": "timed",
  "phase_detection": {
    "metric": "body_alignment_angle",
    "compute": {
      "formula": "min(angle3p(P[5], P[11], P[13]), angle3p(P[11], P[13], P[15]))"
    },
    "thresholds": {
      "rest": { "lt": 130 },
      "transition": { "gte": 130, "lt": 155 },
      "active": { "gte": 155 }
    }
  },
  "rules": []
}`

type stubSpecRepo struct {
	spec  *aggregate.MotionSpecification
	err   error
	calls int
}

func (s *stubSpecRepo) Save(_ context.Context, _ *aggregate.MotionSpecification) error { return nil }
func (s *stubSpecRepo) Delete(_ context.Context, _ string) error                       { return nil }
func (s *stubSpecRepo) FindByExerciseID(_ context.Context, _ string) (*aggregate.MotionSpecification, error) {
	s.calls++
	return s.spec, s.err
}
func (s *stubSpecRepo) List(_ context.Context, _, _ int) ([]*aggregate.MotionSpecification, int, error) {
	return nil, 0, nil
}
func (s *stubSpecRepo) Search(_ context.Context, _ string, _, _ int) ([]*aggregate.MotionSpecification, int, error) {
	return nil, 0, nil
}
func (s *stubSpecRepo) GetStats(_ context.Context) (int, int, int, int, error) {
	return 0, 0, 0, 0, nil
}

type stubStorageProvider struct {
	objects map[string][]byte
	calls   int
}

func (s *stubStorageProvider) GeneratePresignedUploadURL(_ context.Context, _, _ string) (string, string, error) {
	return "", "", nil
}

func (s *stubStorageProvider) GetObject(_ context.Context, objectKey string, _ ...string) ([]byte, error) {
	s.calls++
	if data, ok := s.objects[objectKey]; ok {
		return data, nil
	}
	return nil, context.DeadlineExceeded
}

func (s *stubStorageProvider) PutObject(_ context.Context, _ string, _ []byte, _ string) (string, error) {
	return "", nil
}

func TestCachedRuleProvider_StrictDBAndS3FlowWithCache(t *testing.T) {
	ctx := context.Background()

	t.Run("downloads only rule from S3 (skips dialogue) and caches in memory", func(t *testing.T) {
		storage := &stubStorageProvider{
			objects: map[string][]byte{
				"rules/arbitrary_custom_ex_rule.json": []byte(sampleSquatRuleV2JSON),
			},
		}
		spec := aggregate.RestoreMotionSpecification(
			"arbitrary_custom_ex", "Custom Exercise", "", "",
			"rules/arbitrary_custom_ex_rule.json",
			"dialogues/arbitrary_custom_ex_dialogue.json",
			"SIDE", true, time.Now(), time.Now(),
		)
		repo := &stubSpecRepo{spec: spec}
		p := NewCachedRuleProvider(repo, storage)

		// First call fetches only the rule asset from DB + S3 (dialogue is owned by FE)
		r1, err := p.GetRule(ctx, "arbitrary_custom_ex")
		if err != nil {
			t.Fatalf("GetRule error = %v", err)
		}
		if r1.SchemaVersion != "2.0" || r1.ChallengeType != vo.ChallengeTypeReps {
			t.Errorf("unexpected parsed rule: %+v", r1)
		}
		if r1.DisplayName != "Custom Exercise" {
			t.Errorf("got DisplayName=%q, want Custom Exercise", r1.DisplayName)
		}
		if repo.calls != 1 || storage.calls != 1 {
			t.Errorf("got calls (repo=%d, storage=%d), want (1, 1)", repo.calls, storage.calls)
		}

		// Second call hits in-memory cache without touching DB or S3
		r2, err := p.GetRule(ctx, "arbitrary_custom_ex")
		if err != nil {
			t.Fatalf("cached GetRule error = %v", err)
		}
		if r2 != r1 || repo.calls != 1 || storage.calls != 1 {
			t.Errorf("expected cache hit; calls=(repo=%d, storage=%d)", repo.calls, storage.calls)
		}
	})

	t.Run("fetches from HTTP URL when DB stores public S3 URL", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(samplePlankRuleV2JSON))
		}))
		defer srv.Close()

		spec := aggregate.RestoreMotionSpecification(
			"http_plank", "HTTP Plank", "", "",
			srv.URL+"/plank_rule.json", "",
			"SIDE", true, time.Now(), time.Now(),
		)
		p := NewCachedRuleProvider(&stubSpecRepo{spec: spec}, nil)
		r, err := p.GetRule(ctx, "http_plank")
		if err != nil {
			t.Fatalf("GetRule error = %v", err)
		}
		if r.ChallengeType != vo.ChallengeTypeDuration {
			t.Errorf("got ChallengeType %v, want DURATION", r.ChallengeType)
		}
	})

	t.Run("does NOT fall back to local files when DB repo is missing or spec not found", func(t *testing.T) {
		pNoRepo := NewCachedRuleProvider(nil, nil)
		if _, err := pNoRepo.GetRule(ctx, "squat"); err == nil {
			t.Fatal("expected error when specRepo is nil, got nil")
		}

		pNotFound := NewCachedRuleProvider(&stubSpecRepo{err: derror.ErrMotionSpecNotFound}, nil)
		if _, err := pNotFound.GetRule(ctx, "squat"); err == nil {
			t.Fatal("expected error when spec is not found in DB, got nil")
		}
	})

	t.Run("rejects legacy v1 schema without compute.formula", func(t *testing.T) {
		legacyV1 := []byte(`{
			"display_name": "Squat",
			"rep_type": "counted",
			"phase_detection": {
				"metric": "knee_angle",
				"thresholds": { "rest": { "gt": 160 }, "active": { "lte": 100 } },
				"calculation": { "landmarks": ["Hip (P11)", "Knee (P13)", "Ankle (P15)"], "formula": "angle" }
			},
			"rules": []
		}`)
		if _, err := ParseMotionRuleBytes("squat", "Squat", "SIDE", legacyV1); err == nil {
			t.Fatal("expected error for legacy v1 schema, got nil")
		}
	})
}
