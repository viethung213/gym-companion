package command

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/application/apperror"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/port"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/derror"
	domainEvent "github.com/viethung213/gym-companion/internal/workout_execution/domain/event"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/service"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
)

type mockSoloSessionRepo struct {
	sessions      map[string]*aggregate.WorkoutSession
	activeSession *aggregate.WorkoutSession
}

func newMockSoloSessionRepo() *mockSoloSessionRepo {
	return &mockSoloSessionRepo{sessions: make(map[string]*aggregate.WorkoutSession)}
}

func (m *mockSoloSessionRepo) Save(ctx context.Context, session *aggregate.WorkoutSession) error {
	m.sessions[session.ID()] = session
	if session.Status() == aggregate.StatusInProgress {
		m.activeSession = session
	} else if m.activeSession != nil && m.activeSession.ID() == session.ID() {
		m.activeSession = nil
	}
	return nil
}

func (m *mockSoloSessionRepo) FindByID(ctx context.Context, id string) (*aggregate.WorkoutSession, error) {
	return m.sessions[id], nil
}

func (m *mockSoloSessionRepo) FindByIDForUpdate(ctx context.Context, id string) (*aggregate.WorkoutSession, error) {
	return m.sessions[id], nil
}

func (m *mockSoloSessionRepo) FindInProgressBySoloMatchID(_ context.Context, matchID string) ([]*aggregate.WorkoutSession, error) {
	var found []*aggregate.WorkoutSession
	for _, session := range m.sessions {
		if session.SoloMatchID() == matchID && session.Status() == aggregate.StatusInProgress {
			found = append(found, session)
		}
	}
	return found, nil
}

func (m *mockSoloSessionRepo) FindActiveSessionByUserID(ctx context.Context, userID string) (*aggregate.WorkoutSession, error) {
	return m.activeSession, nil
}

func (m *mockSoloSessionRepo) FindTimedOutSessions(ctx context.Context, maxDurationMinutes int) ([]*aggregate.WorkoutSession, error) {
	return nil, nil
}

func (m *mockSoloSessionRepo) FindHistoryByUserID(ctx context.Context, userID string, limit, offset int) ([]*aggregate.WorkoutSession, error) {
	return nil, nil
}

func (m *mockSoloSessionRepo) FindSessionsWithCriticalInactivity(ctx context.Context, inactivityThreshold time.Duration) ([]*aggregate.WorkoutSession, error) {
	return nil, nil
}

func f64Ptr(v float64) *float64 { return &v }

func sampleRepRule(exerciseID string) *vo.ExerciseMotionRule {
	return &vo.ExerciseMotionRule{
		SchemaVersion: "2.0",
		ExerciseID:    exerciseID,
		ChallengeType: vo.ChallengeTypeReps,
		RepType:       "counted",
		MinConfidence: 0.25,
		PhaseDetection: &vo.PhaseDetectionConfig{
			Metric: "knee_angle",
			Compute: vo.ComputeSpec{
				Formula: "angle3p(P[11], P[13], P[15])",
			},
			Thresholds: vo.PhaseThresholds{
				Rest:       vo.ThresholdCondition{GT: f64Ptr(165.0)},
				Transition: vo.ThresholdCondition{GT: f64Ptr(85.0), LTE: f64Ptr(165.0)},
				Active:     vo.ThresholdCondition{LTE: f64Ptr(85.0)},
			},
		},
		Rules: []vo.RuleCriterion{
			{
				Metric:        "knee_angle",
				ErrorCode:     "ERR_KNEE_ANGLE",
				ApplyInPhases: []string{"active"},
				Compute: vo.ComputeSpec{
					Formula: "angle3p(P[11], P[13], P[15])",
				},
				Ranges: []vo.RuleRange{
					{Severity: 0, Min: f64Ptr(70.0), Max: f64Ptr(180.0)},
				},
			},
		},
	}
}

func TestSoloTrackingPersistence_WorkoutSessionLifecycle(t *testing.T) {
	ctx := context.Background()
	rule := sampleRepRule("squat_01")
	ruleProv := &mockRuleProvider{rule: rule}
	liveSync := &mockLiveSyncPort{isReady: true}
	outbox := &mockOutboxWriter{}
	sessionRepo := newMockSoloSessionRepo()

	svc := NewSoloTrackingService(ruleProv, service.NewDefaultRuleEvaluator(), liveSync, outbox, sessionRepo, nil)

	// 1. Initialize session -> must create WorkoutSession in DB with StatusInProgress
	referee, _, err := svc.InitializeSession(ctx, "match-persist-1", "user-persist", "squat_01", vo.ChallengeTypeReps, 300, "plan-custom-1")
	if err != nil {
		t.Fatalf("initialize session error: %v", err)
	}

	sessionID := referee.WorkoutSessionID()
	if sessionID == "" {
		t.Fatalf("expected referee to have a non-empty WorkoutSessionID")
	}

	dbSession := sessionRepo.sessions[sessionID]
	if dbSession == nil {
		t.Fatalf("expected session to be saved in DB repository")
	}
	if dbSession.Status() != aggregate.StatusInProgress {
		t.Errorf("got status %s, want IN_PROGRESS", dbSession.Status())
	}
	if dbSession.UserID() != "user-persist" {
		t.Errorf("got user %s, want user-persist", dbSession.UserID())
	}
	if dbSession.PlanID() != "plan-custom-1" {
		t.Errorf("got plan %s, want plan-custom-1", dbSession.PlanID())
	}

	// 2. Mark completed and finalize -> must transition to StatusCompleted and log set
	referee.RestoreProgress(8, 92)
	referee.MarkCompleted("GOAL_REACHED")
	err = svc.FinalizeSession(ctx, referee, "match-persist-1", "user-persist", "squat_01", "plan-custom-1")
	if err != nil {
		t.Fatalf("finalize session error: %v", err)
	}

	updatedDBSess := sessionRepo.sessions[sessionID]
	if updatedDBSess.Status() != aggregate.StatusCompleted {
		t.Errorf("got status %s, want COMPLETED", updatedDBSess.Status())
	}
	if len(updatedDBSess.Sets()) != 1 {
		t.Errorf("got %d sets logged in session, want 1", len(updatedDBSess.Sets()))
	}

	// 3. Test Abort on another session
	referee2, _, err := svc.InitializeSession(ctx, "match-persist-2", "user-abort", "squat_01", vo.ChallengeTypeReps, 300, "plan-abort-persist")
	if err != nil {
		t.Fatalf("init session 2 error: %v", err)
	}
	sessID2 := referee2.WorkoutSessionID()
	err = svc.AbortSession(ctx, referee2, "match-persist-2", "user-abort", "squat_01", "GAVE_UP", "plan-abort-persist")
	if err != nil {
		t.Fatalf("abort session error: %v", err)
	}
	abortedSess := sessionRepo.sessions[sessID2]
	if abortedSess.Status() != aggregate.StatusAborted {
		t.Errorf("got status %s, want ABORTED", abortedSess.Status())
	}
}

func TestSoloTrackingPersistence_StoresConfirmedValueAsReps(t *testing.T) {
	for _, challenge := range []vo.ChallengeType{vo.ChallengeTypeReps, vo.ChallengeTypeDuration} {
		for _, aborted := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/abort=%t", challenge, aborted), func(t *testing.T) {
				ctx := context.Background()
				rule := sampleRepRule("exercise")
				rule.ChallengeType = challenge
				repo := newMockSoloSessionRepo()
				svc := NewSoloTrackingService(&mockRuleProvider{rule: rule}, nil, nil, nil, repo, nil)
				referee, _, err := svc.InitializeSession(ctx, "match", "athlete", "exercise", challenge, 300, "plan")
				if err != nil {
					t.Fatal(err)
				}
				referee.RestoreProgress(27, 92)
				if aborted {
					err = svc.AbortSession(ctx, referee, "match", "athlete", "exercise", "GAVE_UP", "plan")
				} else {
					referee.MarkCompleted("GOAL_REACHED")
					err = svc.FinalizeSession(ctx, referee, "match", "athlete", "exercise", "plan")
				}
				if err != nil {
					t.Fatal(err)
				}
				sets := repo.sessions[referee.WorkoutSessionID()].Sets()
				if len(sets) != 1 {
					t.Fatalf("got %d sets; want 1", len(sets))
				}
				// Seconds of a timed challenge share the repetition columns; the plan line gives the unit.
				if set := sets[0]; set.ActualReps != 27 || set.TargetReps != 27 {
					t.Fatalf("confirmed value not stored in the repetition columns: %+v", set)
				}
			})
		}
	}
}

func TestSoloTrackingPersistence_EmptyResultDoesNotInventASet(t *testing.T) {
	repo := newMockSoloSessionRepo()
	svc := NewSoloTrackingService(&mockRuleProvider{rule: sampleRepRule("exercise")}, nil, nil, nil, repo, nil)
	referee, _, err := svc.InitializeSession(context.Background(), "match", "athlete", "exercise", vo.ChallengeTypeReps, 300, "plan")
	if err != nil {
		t.Fatal(err)
	}
	referee.MarkCompleted("TIMEOUT")
	if err := svc.FinalizeSession(context.Background(), referee, "match", "athlete", "exercise", "plan"); err != nil {
		t.Fatal(err)
	}
	if len(repo.sessions[referee.WorkoutSessionID()].Sets()) != 0 {
		t.Fatal("an empty match invented a recorded set")
	}
}

func TestSoloTrackingPersistence_ReuseExistingActiveSessionSamePlan(t *testing.T) {
	ctx := context.Background()
	rule := sampleRepRule("squat_01")
	ruleProv := &mockRuleProvider{rule: rule}
	sessionRepo := newMockSoloSessionRepo()
	outbox := &mockOutboxWriter{}

	existingSess, err := aggregate.NewWorkoutSession("existing-session-123", "user-reuse", "plan-same")
	if err != nil {
		t.Fatalf("create existing session error: %v", err)
	}
	existingSess.WithSoloMatchID("match-reuse")
	_ = sessionRepo.Save(ctx, existingSess)

	svc := NewSoloTrackingService(ruleProv, nil, nil, outbox, sessionRepo, nil)

	referee, _, err := svc.InitializeSession(ctx, "match-reuse", "user-reuse", "squat_01", vo.ChallengeTypeReps, 300, "plan-same")
	if err != nil {
		t.Fatalf("initialize session error: %v", err)
	}

	if referee.WorkoutSessionID() != "existing-session-123" {
		t.Errorf("expected reused session ID existing-session-123, got %s", referee.WorkoutSessionID())
	}
	if existingSess.Status() != aggregate.StatusInProgress {
		t.Errorf("expected session to remain IN_PROGRESS, got %s", existingSess.Status())
	}
}

func TestSoloTrackingPersistence_PreserveExistingActiveSessionDifferentPlan(t *testing.T) {
	ctx := context.Background()
	rule := sampleRepRule("squat_01")
	ruleProv := &mockRuleProvider{rule: rule}
	sessionRepo := newMockSoloSessionRepo()
	outbox := &mockOutboxWriter{}

	oldSess, err := aggregate.NewWorkoutSession("old-session-456", "user-diff", "plan-old")
	if err != nil {
		t.Fatalf("create old session error: %v", err)
	}
	_ = sessionRepo.Save(ctx, oldSess)

	liveSync := &mockLiveSyncPort{isReady: true}
	svc := NewSoloTrackingService(ruleProv, nil, liveSync, outbox, sessionRepo, nil)

	referee, _, err := svc.InitializeSession(ctx, "match-diff", "user-diff", "squat_01", vo.ChallengeTypeReps, 300, "plan-new")
	if !errors.Is(err, derror.ErrActiveSessionAlreadyExists) || referee != nil {
		t.Fatalf("got referee=%v, error=%v; want active-session conflict", referee, err)
	}
	if oldSess.Status() != aggregate.StatusInProgress || len(sessionRepo.sessions) != 1 {
		t.Fatal("match initialization changed the existing workout")
	}
	if len(outbox.events) != 0 {
		t.Fatal("rejected match emitted workout events")
	}
	if len(liveSync.participants) != 0 {
		t.Fatal("rejected match retained a live participant")
	}
}

func TestSoloTrackingPersistence_NilRepo_WritesOutboxDirectly(t *testing.T) {
	ctx := context.Background()
	rule := &vo.ExerciseMotionRule{
		ExerciseID:    "plank_01",
		ChallengeType: vo.ChallengeTypeDuration,
		Rules:         []vo.RuleCriterion{{Metric: "body_incline"}},
	}
	ruleProv := &mockRuleProvider{rule: rule}
	outbox := &mockOutboxWriter{}

	svc := NewSoloTrackingService(ruleProv, nil, nil, outbox, nil, nil)

	referee, err := service.NewSoloRefereeSession("plank_01", vo.ChallengeTypeDuration, 300*time.Second, rule)
	if err != nil {
		t.Fatalf("create referee session error: %v", err)
	}
	referee.MarkCompleted("GOAL_REACHED")

	err = svc.completeWorkoutSessionInDB(ctx, referee, "match-nil-repo", "user-nil", "plank_01", "plan-nil")
	if err != nil {
		t.Fatalf("completeWorkoutSessionInDB error: %v", err)
	}

	if len(outbox.events) != 1 {
		t.Fatalf("expected 1 outbox event, got %d", len(outbox.events))
	}
	soloEv, ok := outbox.events[0].(*domainEvent.SoloTrackingCompleted)
	if !ok {
		t.Fatalf("expected *domainEvent.SoloTrackingCompleted, got %T", outbox.events[0])
	}
	if soloEv.MatchID != "match-nil-repo" {
		t.Errorf("expected MatchID match-nil-repo, got %s", soloEv.MatchID)
	}
}

func TestSoloTrackingPersistence_DoesNotReuseSessionOfAnotherMatch(t *testing.T) {
	ctx := context.Background()
	sessionRepo := newMockSoloSessionRepo()
	other, err := aggregate.NewWorkoutSession("other-match-session", "user-1", "plan-same")
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	other.WithSoloMatchID("match-old")
	_ = sessionRepo.Save(ctx, other)
	svc := NewSoloTrackingService(&mockRuleProvider{rule: sampleRepRule("squat_01")}, nil, nil, &mockOutboxWriter{}, sessionRepo, nil)

	_, _, err = svc.InitializeSession(ctx, "match-new", "user-1", "squat_01", vo.ChallengeTypeReps, 300, "plan-same")
	if !errors.Is(err, derror.ErrActiveSessionAlreadyExists) {
		t.Fatalf("err = %v; want ErrActiveSessionAlreadyExists", err)
	}
}

func TestInitializeSession_LinksSessionToMatch(t *testing.T) {
	ctx := context.Background()
	sessionRepo := newMockSoloSessionRepo()
	svc := NewSoloTrackingService(&mockRuleProvider{rule: sampleRepRule("squat_01")}, nil, &mockLiveSyncPort{}, &mockOutboxWriter{}, sessionRepo, nil)

	referee, _, err := svc.InitializeSession(ctx, "match-1", "user-1", "squat_01", vo.ChallengeTypeReps, 300, "plan-1")
	if err != nil {
		t.Fatalf("InitializeSession: %v", err)
	}
	if got := sessionRepo.sessions[referee.WorkoutSessionID()].SoloMatchID(); got != "match-1" {
		t.Fatalf("session solo match = %q; want match-1", got)
	}
}

func TestInitializeSession_RejectsClosedMatchBeforeWriting(t *testing.T) {
	ctx := context.Background()
	live := &mockLiveSyncPort{closed: map[string]bool{"match-1": true}}
	sessionRepo := newMockSoloSessionRepo()
	svc := NewSoloTrackingService(&mockRuleProvider{rule: sampleRepRule("squat_01")}, nil, live, &mockOutboxWriter{}, sessionRepo, nil)

	_, _, err := svc.InitializeSession(ctx, "match-1", "user-1", "squat_01", vo.ChallengeTypeReps, 300, "plan-1")
	if !errors.Is(err, apperror.ErrSoloMatchClosed) {
		t.Fatalf("err = %v; want ErrSoloMatchClosed", err)
	}
	if len(live.participants) != 0 || len(sessionRepo.sessions) != 0 {
		t.Fatalf("a closed match must not get a room member or a session: participants=%v sessions=%d",
			live.participants, len(sessionRepo.sessions))
	}
}

func TestInitializeSession_AbortsWhenClosedDuringJoin(t *testing.T) {
	ctx := context.Background()
	live := &mockLiveSyncPort{closedAnswers: []bool{false, true}}
	sessionRepo := newMockSoloSessionRepo()
	outbox := &mockOutboxWriter{}
	svc := NewSoloTrackingService(&mockRuleProvider{rule: sampleRepRule("squat_01")}, nil, live, outbox, sessionRepo, nil)

	_, _, err := svc.InitializeSession(ctx, "match-1", "user-1", "squat_01", vo.ChallengeTypeReps, 300, "plan-1")
	if !errors.Is(err, apperror.ErrSoloMatchClosed) {
		t.Fatalf("err = %v; want ErrSoloMatchClosed", err)
	}
	if len(sessionRepo.sessions) != 1 {
		t.Fatalf("sessions = %d; want the one saved before the close was seen", len(sessionRepo.sessions))
	}
	for _, sess := range sessionRepo.sessions {
		if sess.Status() != aggregate.StatusAborted {
			t.Fatalf("session status = %s; want ABORTED", sess.Status())
		}
	}
	if countEvents[*domainEvent.SoloTrackingAborted](outbox.events) != 0 {
		t.Fatal("a cancelled match must not report SoloTrackingAborted back to solo")
	}
	if len(live.participants) != 0 {
		t.Fatalf("participant must be unregistered, got %v", live.participants)
	}
	if _, ok := live.activeMatches["user-1"]; ok {
		t.Fatal("active match pointer must not survive a closed match")
	}
}

func TestInitializeSession_ReconnectToClosedMatchClearsPointer(t *testing.T) {
	ctx := context.Background()
	live := &mockLiveSyncPort{
		closed: map[string]bool{"match-1": true},
		activeMatches: map[string]port.ActiveMatchConfig{
			"user-1": {MatchID: "match-1", PlanID: "plan-1", ExerciseID: "squat_01", ChallengeType: "REPS"},
		},
	}
	svc := NewSoloTrackingService(&mockRuleProvider{rule: sampleRepRule("squat_01")}, nil, live, &mockOutboxWriter{}, newMockSoloSessionRepo(), nil)

	_, _, err := svc.InitializeSession(ctx, "", "user-1", "", "", 0, "")
	if !errors.Is(err, apperror.ErrSoloMatchClosed) {
		t.Fatalf("err = %v; want ErrSoloMatchClosed", err)
	}
	if _, ok := live.activeMatches["user-1"]; ok {
		t.Fatal("reconnect pointer to a closed match must be cleared")
	}
}

func TestMarkMatchCancelled_StopsDisconnectHandling(t *testing.T) {
	ctx := context.Background()
	live := &mockLiveSyncPort{}
	svc := NewSoloTrackingService(&mockRuleProvider{rule: sampleRepRule("squat_01")}, nil, live, &mockOutboxWriter{}, newMockSoloSessionRepo(), nil)
	referee, _, err := svc.InitializeSession(ctx, "match-1", "user-1", "squat_01", vo.ChallengeTypeReps, 300, "plan-1")
	if err != nil {
		t.Fatalf("InitializeSession: %v", err)
	}

	svc.MarkMatchCancelled(referee)

	if !referee.IsFinalized() {
		t.Fatal("a cancelled match must finalize the referee")
	}
	if err := svc.HandleParticipantDisconnect(ctx, referee, "match-1", "user-1", "squat_01", "plan-1"); err != nil {
		t.Fatalf("HandleParticipantDisconnect: %v", err)
	}
	if _, scheduled := svc.disconnectCancelers.Load("match-1:user-1"); scheduled {
		t.Fatal("no grace timer may run for a cancelled match")
	}
}
