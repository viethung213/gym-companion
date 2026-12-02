package service

import (
	"math"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
)

func makeBaseSkeleton(rightSideDominant bool) []vo.SkeletonPoint {
	visL := float32(0.96)
	visR := float32(0.92)
	if rightSideDominant {
		visL = float32(0.10)
		visR = float32(0.98)
	}
	pts := make([]vo.SkeletonPoint, 17)
	for i := 0; i < 17; i++ {
		vis := visL
		if i%2 == 0 && i > 0 {
			vis = visR
		}
		pts[i] = vo.SkeletonPoint{Index: i, X: 0.5, Y: 0.5, Visibility: vis}
	}
	pts[0].Visibility = 0.98
	return pts
}

func setBilateral(pts []vo.SkeletonPoint, leftIdx, rightIdx int, x, y, spreadX float64) {
	pts[leftIdx].X = float32(x - spreadX)
	pts[leftIdx].Y = float32(y)
	pts[rightIdx].X = float32(x + spreadX)
	pts[rightIdx].Y = float32(y)
}

func pointFromAngle(gx, gy, px, py, lenSeg, angleDeg, dirSign float64) (float64, float64) {
	vx := gx - px
	vy := gy - py
	baseAngle := math.Atan2(vy, vx)
	rad := angleDeg * (math.Pi / 180.0)
	targetAngle := baseAngle + dirSign*rad
	return px + lenSeg*math.Cos(targetAngle), py + lenSeg*math.Sin(targetAngle)
}

func TestV2Exercises_EndToEnd(t *testing.T) {
	eval := NewDefaultRuleEvaluator()

	t.Run("squat counts clean reps on both left and right dominant sides", func(t *testing.T) {
		r := buildTestSquatRuleV2()

		for _, rightDom := range []bool{false, true} {
			session, err := NewMotionRefereeSession("squat", vo.ChallengeTypeReps, 5*time.Minute, r)
			if err != nil {
				t.Fatalf("NewMotionRefereeSession error = %v", err)
			}

			for rep := 0; rep < 2; rep++ {
				for _, tVal := range []float64{0.0, 0.3, 0.6, 1.0, 1.0, 0.6, 0.3, 0.0} {
					pts := makeBaseSkeleton(rightDom)
					ax, ay := 0.50, 0.90
					kx, ky := 0.54, 0.70
					setBilateral(pts, 15, 16, ax, ay, 0)
					setBilateral(pts, 13, 14, kx, ky, 0)

					kneeDeg := 172.0 - tVal*(172.0-85.0)
					hx, hy := pointFromAngle(ax, ay, kx, ky, 0.22, kneeDeg, -1.0)
					setBilateral(pts, 11, 12, hx, hy, 0)

					shinAng := math.Atan2(ky-ay, kx-ax)
					sx := hx + 0.28*math.Cos(shinAng)
					sy := hy + 0.28*math.Sin(shinAng)
					setBilateral(pts, 5, 6, sx, sy, 0)

					session.UpdateLandmarksState(pts, eval.Engine())
					res := eval.EvaluateFrame(pts, r, "side", &EvaluationContext{BaselinesY: session.BaselinesY()})
					session.ProcessFrame(res, 100*time.Millisecond)
				}
			}

			if session.ConfirmedValue() != 2 {
				t.Errorf("rightDom=%v: got ConfirmedValue=%d, want 2", rightDom, session.ConfirmedValue())
			}
		}
	})

	t.Run("plank accumulates duration when body horizontal and straight", func(t *testing.T) {
		r := makeTestDurationRuleV2()
		r.Prerequisites = []vo.PrerequisiteRule{
			{
				ErrorCode: "ERR_PREREQ_BODY_HORIZONTAL",
				Compute: vo.ComputeSpec{
					Joints:       []int{15, 5},
					MirrorJoints: []int{16, 6},
					SideMode:     "midpoint",
					Formula:      "rad2deg(asin(clamp(abs(P[5].y - P[15].y) / (norm(P[5] - P[15]) + 1e-6), 0, 1)))",
				},
				Compare: vo.ThresholdCondition{LTE: floatPtr(35)},
			},
		}

		session, err := NewMotionRefereeSession("plank", vo.ChallengeTypeDuration, 0, r)
		if err != nil {
			t.Fatalf("NewMotionRefereeSession error = %v", err)
		}

		pts := makeBaseSkeleton(false)
		setBilateral(pts, 5, 6, 0.25, 0.50, 0)
		setBilateral(pts, 11, 12, 0.55, 0.50, 0)
		setBilateral(pts, 13, 14, 0.72, 0.50, 0)
		setBilateral(pts, 15, 16, 0.88, 0.50, 0)

		for i := 0; i < 6; i++ {
			res := eval.EvaluateFrame(pts, r, "side", nil)
			if !res.PrereqsPassed {
				t.Fatalf("frame %d: expected PrereqsPassed=true, got errors=%v", i, res.DetectedErrors)
			}
			session.ProcessFrame(res, 500*time.Millisecond)
		}
		if session.ConfirmedValue() != 3 {
			t.Errorf("got plank ConfirmedValue=%d, want 3", session.ConfirmedValue())
		}
	})
}
