package command_test

import (
	"context"
	"sort"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/command"
	domainEvent "github.com/viethung213/gym-companion/internal/workout_execution/domain/event"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/service"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
	workoutSync "github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/sync"
)

type lifecycleRuleProvider struct {
	rule *vo.ExerciseMotionRule
}

func (p *lifecycleRuleProvider) GetRule(_ context.Context, _ string) (*vo.ExerciseMotionRule, error) {
	return p.rule, nil
}

type lifecycleEventRecorder struct {
	events []any
}

func (r *lifecycleEventRecorder) RecordEvents(_ context.Context, events []any) error {
	r.events = append(r.events, events...)
	return nil
}

func TestSoloTracking_FullLifecycle_TwoPods_CleansUpAllRedisKeys(t *testing.T) {
	ctx := context.Background()
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })

	// Two independent SoloTrackingService instances (Pod A & Pod B) sharing Redis.
	hubPodA := workoutSync.NewRedisLiveSyncHub(client, 2*time.Hour)
	hubPodB := workoutSync.NewRedisLiveSyncHub(client, 2*time.Hour)
	recorder := &lifecycleEventRecorder{}

	rule := &vo.ExerciseMotionRule{
		SchemaVersion: "2.0",
		ExerciseID:    "plank_01",
		ChallengeType: vo.ChallengeTypeDuration,
		MinConfidence: 0.25,
		Rules:         []vo.RuleCriterion{{Metric: "body_incline"}},
	}
	ruleProv := &lifecycleRuleProvider{rule: rule}

	podA := command.NewSoloTrackingService(ruleProv, service.NewDefaultRuleEvaluator(), hubPodA, recorder, nil, nil)
	podB := command.NewSoloTrackingService(ruleProv, service.NewDefaultRuleEvaluator(), hubPodB, recorder, nil, nil)

	const (
		matchID    = "match-e2e-cleanup"
		exerciseID = "plank_01"
	)

	// 1. User 1 joins on Pod A -> WAITING, no ready/ready_emitted yet.
	ref1, r1, err := podA.InitializeSession(ctx, matchID, "user-1", exerciseID, vo.ChallengeTypeDuration, 600, "plan-1")
	if err != nil {
		t.Fatalf("podA InitializeSession user-1: %v", err)
	}
	if !ref1.IsWaiting() {
		t.Fatalf("got user-1 waiting=%v, want true", ref1.IsWaiting())
	}
	if mr.Exists("solo_match:" + matchID + ":ready_emitted") {
		t.Fatal("ready_emitted must not exist with only 1 participant")
	}
	t.Logf("After User 1 joins: redis keys = %v", sortedKeys(mr))

	// 2. User 2 joins on Pod B -> room becomes READY, Pod B emits SoloMatchRoomReady once.
	ref2, _, err := podB.InitializeSession(ctx, matchID, "user-2", exerciseID, vo.ChallengeTypeDuration, 600, "plan-2")
	if err != nil {
		t.Fatalf("podB InitializeSession user-2: %v", err)
	}
	if ref2.IsWaiting() {
		t.Fatal("got user-2 waiting=true, want ACTIVE")
	}

	// 3. Pod A wakes up via CheckMatchReady & ProcessFrame -> must NOT emit duplicate SoloMatchRoomReady.
	ready, err := podA.CheckMatchReady(ctx, matchID)
	if err != nil || !ready {
		t.Fatalf("podA CheckMatchReady: got (%v, %v), want (true, nil)", ready, err)
	}
	if _, err := podA.ProcessFrame(ctx, ref1, r1, nil, time.Second, matchID, "user-1", exerciseID, "plan-1", "side"); err != nil {
		t.Fatalf("podA ProcessFrame: %v", err)
	}

	readyEvents := 0
	for _, ev := range recorder.events {
		if _, ok := ev.(*domainEvent.SoloMatchRoomReady); ok {
			readyEvents++
		}
	}
	if readyEvents != 1 {
		t.Fatalf("got %d SoloMatchRoomReady events across 2 pods, want 1", readyEvents)
	}
	if !mr.Exists("solo_match:" + matchID + ":ready_emitted") {
		t.Fatal("expected ready_emitted key to exist during active match")
	}
	t.Logf("During active match (2 pods): redis keys = %v", sortedKeys(mr))

	// 4. User 1 submits & finalizes on Pod A -> room keys still preserved while User 2 is active.
	if _, err := podA.SubmitSession(ctx, ref1, matchID, "user-1", exerciseID, "plan-1"); err != nil {
		t.Fatalf("podA SubmitSession: %v", err)
	}
	if err := podA.FinalizeSession(ctx, ref1, matchID, "user-1", exerciseID, "plan-1"); err != nil {
		t.Fatalf("podA FinalizeSession: %v", err)
	}
	if !mr.Exists("solo_match:" + matchID + ":participants") {
		t.Fatal("expected room keys to remain while user-2 is still active")
	}
	t.Logf("After User 1 finishes: redis keys = %v", sortedKeys(mr))

	// 5. User 2 submits & finalizes on Pod B -> ALL Redis keys for this match must be purged.
	if _, err := podB.SubmitSession(ctx, ref2, matchID, "user-2", exerciseID, "plan-2"); err != nil {
		t.Fatalf("podB SubmitSession: %v", err)
	}
	if err := podB.FinalizeSession(ctx, ref2, matchID, "user-2", exerciseID, "plan-2"); err != nil {
		t.Fatalf("podB FinalizeSession: %v", err)
	}

	remaining := sortedKeys(mr)
	t.Logf("After both users finish: redis keys = %v", remaining)
	if len(remaining) != 0 {
		t.Fatalf("got remaining redis keys %v after match completed, want 0 keys", remaining)
	}
}

func sortedKeys(mr *miniredis.Miniredis) []string {
	keys := mr.Keys()
	sort.Strings(keys)
	return keys
}
