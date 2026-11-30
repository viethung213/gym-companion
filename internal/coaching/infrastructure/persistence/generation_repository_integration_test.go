//go:build integration

package persistence_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/viethung213/gym-companion/internal/coaching/domain/generation"
	"github.com/viethung213/gym-companion/internal/coaching/infrastructure/persistence"
	"gorm.io/gorm"
)

func generationQueue(t *testing.T) (*persistence.GenerationRepository, *gorm.DB) {
	t.Helper()
	db := getCoachingTestDB(t)
	ddl, err := os.ReadFile("../../../shared/database/migrations/ai/01-coaching.sql")
	require.NoError(t, err)
	require.NoError(t, db.Exec(string(ddl)).Error)
	return persistence.NewGenerationRepository(db), db
}

func newUser(t *testing.T, db *gorm.DB) string {
	t.Helper()
	id := uuid.NewString()
	t.Cleanup(func() { db.Exec("DELETE FROM coaching.roadmap_generations WHERE user_id = ?", id) })
	return id
}

// genT0 is the fixed instant the queue tests start from.
func genT0() time.Time { return time.Date(2026, 11, 29, 8, 0, 0, 0, time.UTC) }

func TestGenerationQueue_OneUnfinishedJobPerUser(t *testing.T) {
	t0 := genT0()
	q, db := generationQueue(t)
	ctx := context.Background()
	user := newUser(t, db)

	first, err := q.Enqueue(ctx, user, generation.TriggerUser, "", t0)
	require.NoError(t, err)
	assert.Equal(t, generation.StatusQueued, first.Status)

	again, err := q.Enqueue(ctx, user, generation.TriggerProfileReady, uuid.NewString(), t0.Add(time.Second))
	require.NoError(t, err)
	assert.Equal(t, first.ID, again.ID, "an unfinished generation is returned, not duplicated")

	ok, err := q.Cancel(ctx, first.ID, user, t0.Add(2*time.Second))
	require.NoError(t, err)
	require.True(t, ok)

	next, err := q.Enqueue(ctx, user, generation.TriggerUser, "", t0.Add(3*time.Second))
	require.NoError(t, err)
	assert.NotEqual(t, first.ID, next.ID, "a finished generation leaves room for a new one")

	latest, err := q.Latest(ctx, user)
	require.NoError(t, err)
	assert.Equal(t, next.ID, latest.ID)
}

func TestGenerationQueue_DuplicateEventIgnoredAfterCancel(t *testing.T) {
	t0 := genT0()
	q, db := generationQueue(t)
	ctx := context.Background()
	user := newUser(t, db)
	event := uuid.NewString()

	g, err := q.Enqueue(ctx, user, generation.TriggerProfileReady, event, t0)
	require.NoError(t, err)
	_, err = q.Cancel(ctx, g.ID, user, t0.Add(time.Second))
	require.NoError(t, err)

	_, err = q.Enqueue(ctx, user, generation.TriggerProfileReady, event, t0.Add(2*time.Second))
	assert.ErrorIs(t, err, generation.ErrDuplicateEvent)

	latest, err := q.Latest(ctx, user)
	require.NoError(t, err)
	assert.Equal(t, generation.StatusCancelled, latest.Status, "the redelivery created nothing")
}

func TestGenerationQueue_ClaimSkipsFutureAndRunsOnce(t *testing.T) {
	t0 := genT0()
	q, db := generationQueue(t)
	ctx := context.Background()
	user := newUser(t, db)
	db.Exec("UPDATE coaching.roadmap_generations SET next_run_at = next_run_at + interval '100 years' WHERE status = 'QUEUED'")
	t.Cleanup(func() {
		db.Exec("UPDATE coaching.roadmap_generations SET next_run_at = next_run_at - interval '100 years' WHERE next_run_at > now() + interval '50 years'")
	})

	g, err := q.Enqueue(ctx, user, generation.TriggerUser, "", t0)
	require.NoError(t, err)

	claimed, err := q.ClaimNext(ctx, t0.Add(-time.Minute))
	require.NoError(t, err)
	assert.Nil(t, claimed, "not due yet")

	claimed, err = q.ClaimNext(ctx, t0)
	require.NoError(t, err)
	require.NotNil(t, claimed)
	assert.Equal(t, g.ID, claimed.ID)
	assert.Equal(t, generation.StatusRunning, claimed.Status)
	assert.Equal(t, 1, claimed.Attempts)

	again, err := q.ClaimNext(ctx, t0)
	require.NoError(t, err)
	assert.Nil(t, again, "a running generation is not claimed twice")
}

func TestGenerationQueue_TransitionsRequireRunning(t *testing.T) {
	t0 := genT0()
	q, db := generationQueue(t)
	ctx := context.Background()
	user := newUser(t, db)

	g, err := q.Enqueue(ctx, user, generation.TriggerUser, "", t0)
	require.NoError(t, err)
	require.NoError(t, db.Exec("UPDATE coaching.roadmap_generations SET status='RUNNING', started_at=? WHERE id=?", t0, g.ID).Error)

	marked, err := q.MarkPendingChange(ctx, user)
	require.NoError(t, err)
	assert.True(t, marked)

	ok, err := q.Cancel(ctx, g.ID, user, t0.Add(time.Second))
	require.NoError(t, err)
	require.True(t, ok)

	_, ok, err = q.Succeed(ctx, g.ID, uuid.NewString(), t0.Add(2*time.Second))
	require.NoError(t, err)
	assert.False(t, ok, "a cancelled generation cannot succeed")
	ok, err = q.Fail(ctx, g.ID, generation.ReasonGenerationFailed, t0)
	require.NoError(t, err)
	assert.False(t, ok)
	ok, err = q.Requeue(ctx, g.ID, t0, generation.ReasonRateLimited)
	require.NoError(t, err)
	assert.False(t, ok)

	got, err := q.Get(ctx, g.ID)
	require.NoError(t, err)
	assert.Equal(t, generation.StatusCancelled, got.Status)
}

func TestGenerationQueue_SucceedReportsPendingChange(t *testing.T) {
	t0 := genT0()
	q, db := generationQueue(t)
	ctx := context.Background()
	user := newUser(t, db)

	g, err := q.Enqueue(ctx, user, generation.TriggerUser, "", t0)
	require.NoError(t, err)
	require.NoError(t, db.Exec("UPDATE coaching.roadmap_generations SET status='RUNNING', started_at=? WHERE id=?", t0, g.ID).Error)
	_, err = q.MarkPendingChange(ctx, user)
	require.NoError(t, err)

	roadmapID := uuid.NewString()
	pending, ok, err := q.Succeed(ctx, g.ID, roadmapID, t0.Add(time.Minute))
	require.NoError(t, err)
	assert.True(t, ok)
	assert.True(t, pending)

	got, err := q.Get(ctx, g.ID)
	require.NoError(t, err)
	assert.Equal(t, generation.StatusSucceeded, got.Status)
	assert.Equal(t, roadmapID, got.RoadmapID)
	require.NotNil(t, got.FinishedAt)
}

func TestGenerationQueue_RestartForProfileChangeOnlyWhenFlagged(t *testing.T) {
	t0 := genT0()
	q, db := generationQueue(t)
	ctx := context.Background()
	user := newUser(t, db)

	g, err := q.Enqueue(ctx, user, generation.TriggerUser, "", t0)
	require.NoError(t, err)
	claimed, err := q.ClaimNext(ctx, t0)
	require.NoError(t, err)
	require.NotNil(t, claimed)

	restarted, err := q.RestartForProfileChange(ctx, g.ID, t0.Add(time.Minute))
	require.NoError(t, err)
	assert.False(t, restarted, "no profile change: the run keeps going")

	_, err = q.MarkPendingChange(ctx, user)
	require.NoError(t, err)
	restarted, err = q.RestartForProfileChange(ctx, g.ID, t0.Add(time.Minute))
	require.NoError(t, err)
	assert.True(t, restarted)

	got, err := q.Get(ctx, g.ID)
	require.NoError(t, err)
	assert.Equal(t, generation.StatusQueued, got.Status)
	assert.False(t, got.PendingProfileChange, "the next run takes the change")
	assert.Nil(t, got.StartedAt)
	assert.Equal(t, 1, got.Attempts, "the attempt stays counted, so the cap holds")

	again, err := q.ClaimNext(ctx, t0.Add(time.Minute))
	require.NoError(t, err)
	require.NotNil(t, again, "due at once")
	assert.Equal(t, g.ID, again.ID)

	restarted, err = q.RestartForProfileChange(ctx, g.ID, t0.Add(2*time.Minute))
	require.NoError(t, err)
	assert.False(t, restarted, "the flag was cleared")
}

func TestGenerationQueue_CancelChecksOwner(t *testing.T) {
	t0 := genT0()
	q, db := generationQueue(t)
	ctx := context.Background()
	user := newUser(t, db)

	g, err := q.Enqueue(ctx, user, generation.TriggerUser, "", t0)
	require.NoError(t, err)
	ok, err := q.Cancel(ctx, g.ID, uuid.NewString(), t0)
	require.NoError(t, err)
	assert.False(t, ok, "another athlete cannot cancel it")
}

func TestGenerationQueue_FailStaleAndRequeue(t *testing.T) {
	t0 := genT0()
	q, db := generationQueue(t)
	ctx := context.Background()
	stale, fresh := newUser(t, db), newUser(t, db)

	gs, err := q.Enqueue(ctx, stale, generation.TriggerUser, "", t0)
	require.NoError(t, err)
	gf, err := q.Enqueue(ctx, fresh, generation.TriggerUser, "", t0)
	require.NoError(t, err)
	require.NoError(t, db.Exec("UPDATE coaching.roadmap_generations SET status='RUNNING', started_at=? WHERE id=?", t0, gs.ID).Error)
	require.NoError(t, db.Exec("UPDATE coaching.roadmap_generations SET status='RUNNING', started_at=? WHERE id=?",
		t0.Add(5*time.Minute), gf.ID).Error)

	now := t0.Add(generation.StaleAfter + time.Minute)
	failed, err := q.FailStale(ctx, now.Add(-generation.StaleAfter), now)
	require.NoError(t, err)
	ids := make([]string, 0, len(failed))
	for _, g := range failed {
		ids = append(ids, g.ID)
	}
	assert.Contains(t, ids, gs.ID)
	assert.NotContains(t, ids, gf.ID)

	at := t0.Add(7 * time.Minute)
	ok, err := q.Requeue(ctx, gf.ID, at, generation.ReasonRateLimited)
	require.NoError(t, err)
	require.True(t, ok)
	got, err := q.Get(ctx, gf.ID)
	require.NoError(t, err)
	assert.Equal(t, generation.StatusQueued, got.Status)
	assert.True(t, at.Equal(got.NextRunAt))
	assert.Nil(t, got.StartedAt)
}

// The athlete started a generation; the ProfileCompleted event arrives while it
// is unfinished. After a cancel, a redelivery of that event must queue nothing.
func TestGenerationQueue_EventJoiningAnUnfinishedJobIsRemembered(t *testing.T) {
	t0 := genT0()
	q, db := generationQueue(t)
	ctx := context.Background()
	user := newUser(t, db)
	event := uuid.NewString()

	started, err := q.Enqueue(ctx, user, generation.TriggerUser, "", t0)
	require.NoError(t, err)
	joined, err := q.Enqueue(ctx, user, generation.TriggerProfileReady, event, t0.Add(time.Second))
	require.NoError(t, err)
	require.Equal(t, started.ID, joined.ID)

	_, err = q.Cancel(ctx, started.ID, user, t0.Add(2*time.Second))
	require.NoError(t, err)
	_, err = q.Enqueue(ctx, user, generation.TriggerProfileReady, event, t0.Add(3*time.Second))
	assert.ErrorIs(t, err, generation.ErrDuplicateEvent)
}
