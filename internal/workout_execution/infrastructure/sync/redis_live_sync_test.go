package sync

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/apperror"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/port"
)

func setupTestRedis(t *testing.T) (*RedisLiveSyncHub, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{
		Addr: mr.Addr(),
	})
	hub := NewRedisLiveSyncHub(client, time.Hour)
	return hub, mr
}

func TestRedisLiveSyncHub_WaitsForBothConnectedBeforeStarting(t *testing.T) {
	hub, _ := setupTestRedis(t)
	ctx := context.Background()
	const matchID = "match-check-in-reconnect"
	for _, step := range []func() error{
		func() error { return hub.RegisterParticipant(ctx, matchID, "alice", "plank_01") },
		func() error { return hub.UnregisterParticipant(ctx, matchID, "alice") },
		func() error { return hub.RegisterParticipant(ctx, matchID, "bob", "plank_01") },
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	if ready, err := hub.IsMatchReady(ctx, matchID); ready || err != nil {
		t.Fatalf("only Bob is connected: ready=%t, err=%v", ready, err)
	}
	if err := hub.RegisterParticipant(ctx, matchID, "alice", "plank_01"); err != nil {
		t.Fatal(err)
	}
	if ready, err := hub.IsMatchReady(ctx, matchID); !ready || err != nil {
		t.Fatalf("both connected: ready=%t, err=%v", ready, err)
	}
	if err := hub.UnregisterParticipant(ctx, matchID, "bob"); err != nil {
		t.Fatal(err)
	}
	if ready, err := hub.IsMatchReady(ctx, matchID); !ready || err != nil {
		t.Fatalf("started match after one disconnect: ready=%t, err=%v", ready, err)
	}
}

func TestRedisLiveSyncHub_RoomAdmission(t *testing.T) {
	hub, _ := setupTestRedis(t)
	ctx := context.Background()
	matchID := "match-admission-101"

	// 1. Initial count should be 0
	cnt, err := hub.ParticipantCount(ctx, matchID)
	if err != nil {
		t.Fatalf("unexpected error getting participant count: %v", err)
	}
	if cnt != 0 {
		t.Errorf("got %d participants, want 0", cnt)
	}

	ready, err := hub.IsMatchReady(ctx, matchID)
	if err != nil {
		t.Fatalf("unexpected error checking ready: %v", err)
	}
	if ready {
		t.Errorf("got ready true, want false")
	}

	// 2. User 1 joins
	if err := hub.RegisterParticipant(ctx, matchID, "user-1", "plank_01"); err != nil {
		t.Fatalf("failed to register user 1: %v", err)
	}
	cnt, _ = hub.ParticipantCount(ctx, matchID)
	if cnt != 1 {
		t.Errorf("got %d participants, want 1", cnt)
	}
	ready, _ = hub.IsMatchReady(ctx, matchID)
	if ready {
		t.Errorf("got ready true with 1 participant, want false")
	}

	// 3. User 1 re-registers (idempotent)
	if err := hub.RegisterParticipant(ctx, matchID, "user-1", "plank_01"); err != nil {
		t.Fatalf("re-registration should succeed, got: %v", err)
	}
	cnt, _ = hub.ParticipantCount(ctx, matchID)
	if cnt != 1 {
		t.Errorf("got %d participants after re-registration, want 1", cnt)
	}

	// 4. User 2 joins
	if err := hub.RegisterParticipant(ctx, matchID, "user-2", "plank_01"); err != nil {
		t.Fatalf("failed to register user 2: %v", err)
	}
	cnt, _ = hub.ParticipantCount(ctx, matchID)
	if cnt != 2 {
		t.Errorf("got %d participants, want 2", cnt)
	}
	ready, _ = hub.IsMatchReady(ctx, matchID)
	if !ready {
		t.Errorf("got ready false with 2 participants, want true")
	}

	// 5. User 3 joins -> must be rejected with ErrMatchRoomFull
	err = hub.RegisterParticipant(ctx, matchID, "user-3", "plank_01")
	if !errors.Is(err, apperror.ErrMatchRoomFull) {
		t.Errorf("got error %v, want %v", err, apperror.ErrMatchRoomFull)
	}

	// 6. User 1 unregisters -> Room Lock preserves participants set to lock out 3rd party
	if err := hub.UnregisterParticipant(ctx, matchID, "user-1"); err != nil {
		t.Fatalf("failed to unregister user 1: %v", err)
	}
	// ParticipantCount remains 2 because user is not SRem'd
	cnt, _ = hub.ParticipantCount(ctx, matchID)
	if cnt != 2 {
		t.Errorf("got %d participants after unregister, want 2 (room lock)", cnt)
	}
	// User 3 tries to join locked room -> must still be rejected
	err = hub.RegisterParticipant(ctx, matchID, "user-3", "plank_01")
	if !errors.Is(err, apperror.ErrMatchRoomFull) {
		t.Errorf("got error %v, want %v when 3rd party joins locked room", err, apperror.ErrMatchRoomFull)
	}
	// User 1 re-connects (idempotent entry into locked room)
	if err := hub.RegisterParticipant(ctx, matchID, "user-1", "plank_01"); err != nil {
		t.Fatalf("re-registration of user-1 into locked room should succeed, got: %v", err)
	}
}

func TestRedisLiveSyncHub_ExerciseMismatch(t *testing.T) {
	hub, _ := setupTestRedis(t)
	ctx := context.Background()
	matchID := "match-mismatch-exercise"

	// 1. User 1 registers with plank_01
	if err := hub.RegisterParticipant(ctx, matchID, "user-1", "plank_01"); err != nil {
		t.Fatalf("failed to register user-1: %v", err)
	}

	// 2. User 2 registers with a different exercise -> must fail
	err := hub.RegisterParticipant(ctx, matchID, "user-2", "squat_01")
	if !errors.Is(err, apperror.ErrMatchExerciseMismatch) {
		t.Errorf("got error %v, want %v", err, apperror.ErrMatchExerciseMismatch)
	}

	// 3. User 2 registers with the same exercise -> must succeed
	if err := hub.RegisterParticipant(ctx, matchID, "user-2", "plank_01"); err != nil {
		t.Fatalf("failed to register user-2 with matching exercise: %v", err)
	}
}

func TestRedisLiveSyncHub_ProgressAndPubSub(t *testing.T) {
	hub, _ := setupTestRedis(t)
	ctx := context.Background()
	matchID := "match-pubsub-202"

	// Register 2 participants
	if err := hub.RegisterParticipant(ctx, matchID, "user-A", "push_up_01"); err != nil {
		t.Fatalf("register user-A: %v", err)
	}
	if err := hub.RegisterParticipant(ctx, matchID, "user-B", "push_up_01"); err != nil {
		t.Fatalf("register user-B: %v", err)
	}

	// Subscribe User A to match stream
	subCh, unsub, err := hub.SubscribeMatchUpdates(ctx, matchID, "user-A")
	if err != nil {
		t.Fatalf("subscribe user-A: %v", err)
	}
	defer unsub()

	// User B publishes progress
	progB := port.ParticipantProgress{
		UserID:    "user-B",
		Value:     15,
		FormScore: 92.5,
		Status:    "ACTIVE",
	}
	if err := hub.PublishMyProgress(ctx, matchID, progB); err != nil {
		t.Fatalf("publish progress user-B: %v", err)
	}

	// User A publishes own progress (should be ignored by User A's subscription)
	progA := port.ParticipantProgress{
		UserID:    "user-A",
		Value:     10,
		FormScore: 88.0,
		Status:    "ACTIVE",
	}
	if err := hub.PublishMyProgress(ctx, matchID, progA); err != nil {
		t.Fatalf("publish progress user-A: %v", err)
	}

	// User A receives User B's progress
	select {
	case received := <-subCh:
		if received.UserID != "user-B" {
			t.Errorf("got UserID %s, want user-B", received.UserID)
		}
		if received.Value != 15 {
			t.Errorf("got Value %d, want 15", received.Value)
		}
		if received.Status != "ACTIVE" {
			t.Errorf("got Status %s, want ACTIVE", received.Status)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for opponent progress via Redis Pub/Sub")
	}

	// Test GetOpponentProgress for User A
	oppProg, err := hub.GetOpponentProgress(ctx, matchID, "user-A")
	if err != nil {
		t.Fatalf("get opponent progress: %v", err)
	}
	if oppProg == nil {
		t.Fatal("expected opponent progress, got nil")
	}
	if oppProg.UserID != "user-B" {
		t.Errorf("got opponent UserID %s, want user-B", oppProg.UserID)
	}
	if oppProg.Value != 15 {
		t.Errorf("got opponent Value %d, want 15", oppProg.Value)
	}
}

func TestRedisLiveSyncHub_RoomCleanupOnAllFinished(t *testing.T) {
	hub, mr := setupTestRedis(t)
	ctx := context.Background()
	matchID := "match-cleanup-test"

	// 1. Both users join
	if err := hub.RegisterParticipant(ctx, matchID, "user-1", "squat_01"); err != nil {
		t.Fatalf("register user-1: %v", err)
	}
	if err := hub.RegisterParticipant(ctx, matchID, "user-2", "squat_01"); err != nil {
		t.Fatalf("register user-2: %v", err)
	}

	// 2. User 1 completes and unregisters
	prog1 := port.ParticipantProgress{
		UserID:    "user-1",
		Value:     20,
		FormScore: 95.0,
		Status:    "COMPLETED",
	}
	if err := hub.PublishMyProgress(ctx, matchID, prog1); err != nil {
		t.Fatalf("publish user-1 progress: %v", err)
	}
	if err := hub.UnregisterParticipant(ctx, matchID, "user-1"); err != nil {
		t.Fatalf("unregister user-1: %v", err)
	}

	// Room should NOT be cleaned up yet because user-2 is still active
	partKey := "solo_match:" + matchID + ":participants"
	if !mr.Exists(partKey) {
		t.Fatalf("expected participants key to exist while user-2 is active")
	}

	// 3. User 2 completes and unregisters
	prog2 := port.ParticipantProgress{
		UserID:    "user-2",
		Value:     18,
		FormScore: 90.0,
		Status:    "COMPLETED",
	}
	if err := hub.PublishMyProgress(ctx, matchID, prog2); err != nil {
		t.Fatalf("publish user-2 progress: %v", err)
	}
	if err := hub.UnregisterParticipant(ctx, matchID, "user-2"); err != nil {
		t.Fatalf("unregister user-2: %v", err)
	}

	// 4. Now both users are COMPLETED -> all Redis room keys must be purged
	progKey := "solo_match:" + matchID + ":progress"
	metaKey := "solo_match:" + matchID + ":exercise"
	if mr.Exists(partKey) {
		t.Errorf("expected partKey %s to be deleted after all participants finished", partKey)
	}
	if mr.Exists(progKey) {
		t.Errorf("expected progKey %s to be deleted after all participants finished", progKey)
	}
	if mr.Exists(metaKey) {
		t.Errorf("expected metaKey %s to be deleted after all participants finished", metaKey)
	}

	// 5. Test single-user disconnect before match starts preserves room for 60s check-in / reconnect,
	// and explicit DelRoom cleans it up upon match cancellation.
	singleMatchID := "match-single-exit"
	if err := hub.RegisterParticipant(ctx, singleMatchID, "user-solo", "squat_01"); err != nil {
		t.Fatalf("register user-solo: %v", err)
	}
	singlePartKey := "solo_match:" + singleMatchID + ":participants"
	if !mr.Exists(singlePartKey) {
		t.Fatalf("expected single participant key to exist")
	}
	if err := hub.UnregisterParticipant(ctx, singleMatchID, "user-solo"); err != nil {
		t.Fatalf("unregister user-solo: %v", err)
	}
	// Room must be preserved during check-in window to allow reconnect
	if !mr.Exists(singlePartKey) {
		t.Errorf("expected match room to be preserved during check-in window for reconnect")
	}
	// DelRoom explicitly called by cancellation consumer purges the room
	if err := hub.DelRoom(ctx, singleMatchID); err != nil {
		t.Fatalf("del room: %v", err)
	}
	if mr.Exists(singlePartKey) {
		t.Errorf("expected single match room to be cleaned up after DelRoom")
	}
}

func TestRedisLiveSyncHub_ActiveUserMatch(t *testing.T) {
	hub, mr := setupTestRedis(t)
	ctx := context.Background()
	userID := "user-reconnect-pointer"
	matchID := "match-pointer-test"
	sampleConfig := port.ActiveMatchConfig{
		MatchID:            "match-pointer-test",
		PlanID:             "plan-pointer",
		ExerciseID:         "squat_01",
		ChallengeType:      "REPS",
		TimeCeilingSeconds: 600,
	}

	// 1. Initially should be nil
	got, err := hub.GetActiveUserMatch(ctx, userID)
	if err != nil {
		t.Fatalf("unexpected error getting empty active match: %v", err)
	}
	if got != nil {
		t.Errorf("expected empty active match nil, got: %+v", got)
	}

	// 2. Set active user match
	if err := hub.SetActiveUserMatch(ctx, userID, sampleConfig); err != nil {
		t.Fatalf("failed to set active user match: %v", err)
	}

	// 3. Verify key exists in redis and can be retrieved
	userKey := "solo:user:" + userID + ":active_match"
	if !mr.Exists(userKey) {
		t.Errorf("expected redis key %s to exist", userKey)
	}

	got, err = hub.GetActiveUserMatch(ctx, userID)
	if err != nil {
		t.Fatalf("failed to get active user match: %v", err)
	}
	if got == nil || *got != sampleConfig {
		t.Errorf("expected %+v, got %+v", sampleConfig, got)
	}

	// 4. Clear active user match explicitly
	if err := hub.ClearActiveUserMatch(ctx, userID); err != nil {
		t.Fatalf("failed to clear active user match: %v", err)
	}
	if mr.Exists(userKey) {
		t.Errorf("expected redis key %s to be deleted after clear", userKey)
	}

	// 5. Verify DelRoom purges participant's active match pointer
	if err := hub.RegisterParticipant(ctx, matchID, userID, "squat_01"); err != nil {
		t.Fatalf("failed to register participant: %v", err)
	}
	if err := hub.SetActiveUserMatch(ctx, userID, sampleConfig); err != nil {
		t.Fatalf("failed to set active user match before DelRoom: %v", err)
	}
	if !mr.Exists(userKey) {
		t.Fatalf("expected active user key to exist before DelRoom")
	}

	if err := hub.DelRoom(ctx, matchID); err != nil {
		t.Fatalf("failed to DelRoom: %v", err)
	}
	if mr.Exists(userKey) {
		t.Errorf("expected active user match pointer %s to be purged by DelRoom", userKey)
	}
}

func TestRedisLiveSyncHub_MatchClosedMarker(t *testing.T) {
	hub, mr := setupTestRedis(t)
	ctx := context.Background()

	closed, err := hub.IsMatchClosed(ctx, "m1")
	if err != nil || closed {
		t.Fatalf("open match: got %v, %v; want false, nil", closed, err)
	}
	if err := hub.MarkMatchClosed(ctx, "m1"); err != nil {
		t.Fatalf("MarkMatchClosed: %v", err)
	}
	if err := hub.DelRoom(ctx, "m1"); err != nil {
		t.Fatalf("DelRoom: %v", err)
	}
	closed, err = hub.IsMatchClosed(ctx, "m1")
	if err != nil || !closed {
		t.Fatalf("closed match after DelRoom: got %v, %v; want true, nil", closed, err)
	}
	if ttl := mr.TTL("solo_match:m1:closed"); ttl <= defaultRoomTTL {
		t.Fatalf("closed marker TTL = %v; want longer than the room TTL %v", ttl, defaultRoomTTL)
	}
	if other, _ := hub.IsMatchClosed(ctx, "m2"); other {
		t.Fatal("closing m1 must not close m2")
	}
}

func TestRedisLiveSyncHub_ClaimAndReleaseRoomReadyEmit(t *testing.T) {
	hub, mr := setupTestRedis(t)
	ctx := context.Background()
	const matchID = "match-claim-ready"

	claimed, err := hub.ClaimRoomReadyEmit(ctx, matchID)
	if err != nil || !claimed {
		t.Fatalf("first claim: got (%v, %v), want (true, nil)", claimed, err)
	}
	if ttl := mr.TTL(readyEmittedKey(matchID)); ttl <= 0 {
		t.Fatalf("ready_emitted TTL = %v, want > 0", ttl)
	}

	// Second claim (same or different pod) must be rejected
	claimedAgain, err := hub.ClaimRoomReadyEmit(ctx, matchID)
	if err != nil || claimedAgain {
		t.Fatalf("second claim: got (%v, %v), want (false, nil)", claimedAgain, err)
	}

	// Release allows a retry to claim again
	if err := hub.ReleaseRoomReadyEmit(ctx, matchID); err != nil {
		t.Fatalf("release claim: %v", err)
	}
	claimedAfterRelease, err := hub.ClaimRoomReadyEmit(ctx, matchID)
	if err != nil || !claimedAfterRelease {
		t.Fatalf("claim after release: got (%v, %v), want (true, nil)", claimedAfterRelease, err)
	}

	// DelRoom purges the ready_emitted key as well
	if err := hub.DelRoom(ctx, matchID); err != nil {
		t.Fatalf("DelRoom: %v", err)
	}
	if mr.Exists(readyEmittedKey(matchID)) {
		t.Errorf("expected %s to be deleted by DelRoom", readyEmittedKey(matchID))
	}
}
