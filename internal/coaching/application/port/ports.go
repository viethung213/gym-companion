// Package port defines all outbound interfaces the Coaching application layer
// depends on. Concrete adapters live under infrastructure/.
package port

import (
	"context"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/domain/checkin"
	"github.com/viethung213/gym-companion/internal/coaching/domain/event"
	"github.com/viethung213/gym-companion/internal/coaching/domain/generation"
	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
)

// Clock abstracts time.Now() for deterministic tests.
type Clock interface {
	Now() time.Time
}

// IDGenerator abstracts UUID/ULID generation.
type IDGenerator interface {
	NewID() string
}

// TransactionManager runs fn inside a database transaction. The context is
// wrapped so that repositories can pick up the tx handle from it.
type TransactionManager interface {
	WithTransaction(ctx context.Context, fn func(txCtx context.Context) error) error
}

// TxManager is an alias kept for parity with other bounded contexts.
type TxManager = TransactionManager

// ScheduledSession is a PENDING session with the instant it starts and the
// zone its wall-clock slot is in.
type ScheduledSession struct {
	Info     roadmap.SessionPlanInfo
	StartsAt time.Time
	Location *time.Location
}

// CheckInRepository persists the CheckIn aggregate.
type CheckInRepository interface {
	// Create inserts a new check-in in the ctx transaction; a second PENDING
	// one for the user fails with checkin.ErrOpenCheckInExists.
	Create(ctx context.Context, c *checkin.CheckIn) error
	// Transition stores an answered or withdrawn check-in only while the stored row is
	// still PENDING; otherwise checkin.ErrNotPending (another writer won).
	Transition(ctx context.Context, c *checkin.CheckIn) error
	// FindByID returns checkin.ErrNotFound when absent.
	FindByID(ctx context.Context, id string) (*checkin.CheckIn, error)
	// FindPendingByUser returns nil, nil when the user has none.
	FindPendingByUser(ctx context.Context, userID string) (*checkin.CheckIn, error)
	// LatestByKind returns the newest check-in of the kind, or nil, nil.
	LatestByKind(ctx context.Context, userID string, kind checkin.Kind) (*checkin.CheckIn, error)
	// LatestBySlot returns the newest B2 check-in whose slot has the checkin.SlotKey key.
	LatestBySlot(ctx context.Context, userID, key string) (*checkin.CheckIn, error)
	// DeclineSlot records that B2 never asks about the slot key again; repeating it is a no-op.
	DeclineSlot(ctx context.Context, userID, key string, at time.Time) error
	// DeclinedSlots returns the user's declined slot keys as a set.
	DeclinedSlots(ctx context.Context, userID string) (map[string]bool, error)
}

// RoadmapRepository persists the Roadmap aggregate tree.
type RoadmapRepository interface {
	Save(ctx context.Context, r *roadmap.Roadmap) error
	FindByID(ctx context.Context, roadmapID string) (*roadmap.Roadmap, error)
	FindActiveByUser(ctx context.Context, userID string) (*roadmap.Roadmap, error)
	// ListByUser lists the user's roadmaps whose status is one of statuses,
	// newest first; an empty list matches every status.
	ListByUser(ctx context.Context, userID string, statuses []roadmap.Status, limit, offset int) ([]*roadmap.Roadmap, error)
	FindSessionByID(ctx context.Context, sessionPlanID string) (*roadmap.Roadmap, error)
	// FindPendingSessionsStarting returns PENDING sessions whose start, in their
	// roadmap's zone, falls within [from, to].
	FindPendingSessionsStarting(ctx context.Context, from, to time.Time) ([]ScheduledSession, error)
}

// StandaloneSessionStore reads and persists session plans directly without
// loading a parent Roadmap aggregate.
type StandaloneSessionStore interface {
	SaveStandaloneSession(ctx context.Context, s *roadmap.SessionPlan) error
	FindSessionPlanByID(ctx context.Context, sessionPlanID string) (*roadmap.SessionPlan, error)
}

// OutboxRecord mirrors coaching.outbox row structure.
type OutboxRecord struct {
	ID            string     `json:"id"`
	EventID       string     `json:"eventId"`
	AggregateType string     `json:"aggregateType"`
	AggregateID   string     `json:"aggregateId"`
	EventType     string     `json:"eventType"`
	Payload       []byte     `json:"payload"`
	PartitionKey  string     `json:"partitionKey"`
	Published     bool       `json:"published"`
	CreatedAt     time.Time  `json:"createdAt"`
	PublishedAt   *time.Time `json:"publishedAt,omitempty"`
}

// OutboxRepository manages rows in coaching.outbox and coaching.outbox_log.
type OutboxRepository interface {
	Save(ctx context.Context, record *OutboxRecord) error
	FetchUnpublished(ctx context.Context, limit int) ([]*OutboxRecord, error)
	ClaimBatch(ctx context.Context, limit int, lockDuration time.Duration) ([]*OutboxRecord, error)
	MarkPublished(ctx context.Context, ids []string) error
	ProcessBatch(ctx context.Context, limit int, publishFn func(ctx context.Context, records []*OutboxRecord) error) error
	// ClaimEvent takes an inbound event for processing (D9 idempotency). It
	// returns true for a new event or one whose earlier attempt never finished
	// (redelivered after a crash), false for one already processed.
	ClaimEvent(ctx context.Context, eventID, eventType string, payload []byte) (claimed bool, err error)
	// CompleteEvent marks a claimed event processed, for good.
	CompleteEvent(ctx context.Context, eventID string) error
	// ReleaseEvent drops a claim whose handling failed, so the event is retried
	// instead of being skipped as a duplicate.
	ReleaseEvent(ctx context.Context, eventID string) error
}

// OutboxWriter is a convenience port for enqueueing domain events into the outbox
// as CloudEvents envelopes, always inside the caller's transaction.
type OutboxWriter interface {
	Enqueue(ctx context.Context, partitionKey string, events ...event.Event) error
}

// BrokerPublisher publishes outbox events to Kafka.
type BrokerPublisher interface {
	PublishBatch(ctx context.Context, records []*OutboxRecord) error
}

// WeekReviewQueue finds the roadmaps that hold a week ready to be closed.
type WeekReviewQueue interface {
	// RoadmapIDsWithOpenWeekEndingBy returns the ACTIVE roadmaps with an
	// unreviewed week whose end_date is on or before the given calendar date.
	// Callers decide the exact cut-off in each roadmap's zone.
	RoadmapIDsWithOpenWeekEndingBy(ctx context.Context, date time.Time) ([]string, error)
}

// RegenerationQueue finds the athletes whose active schedule still has to
// absorb a profile change (roadmap.RegenerationDue).
type RegenerationQueue interface {
	UsersWithRegenerationDue(ctx context.Context) ([]string, error)
}

// ActiveUserQueue lists the athletes who have an ACTIVE roadmap.
type ActiveUserQueue interface {
	ActiveRoadmapUserIDs(ctx context.Context) ([]string, error)
}

// RoadmapRotation drafts each user's next 4-week block ahead of time and
// swaps it in when the active one ends.
type RoadmapRotation interface {
	// FindPlannedByUser returns the user's PLANNED roadmap, or
	// roadmap.ErrRoadmapNotFound.
	FindPlannedByUser(ctx context.Context, userID string) (*roadmap.Roadmap, error)
	// DeletePlannedRoadmap removes a PLANNED roadmap and everything under it.
	// A roadmap that was activated meanwhile is left untouched.
	DeletePlannedRoadmap(ctx context.Context, roadmapID string) error
	// ActiveRoadmapsEndingBy returns the ACTIVE roadmaps whose end_date is on
	// or before date. Callers decide which of them need work.
	ActiveRoadmapsEndingBy(ctx context.Context, date time.Time) ([]RoadmapRef, error)
}

// RoadmapLifecycleStore is the persistence the roadmap lifecycle needs: the
// work that is due, and rotating one block into the next.
type RoadmapLifecycleStore interface {
	WeekReviewQueue
	RoadmapRotation
	RegenerationQueue
	ActiveUserQueue
}

// RoadmapRef identifies a roadmap and the athlete it belongs to.
type RoadmapRef struct {
	RoadmapID string
	UserID    string
}

// GenerationQueue stores roadmap generations: it is both the queue the
// dispatcher draws from and the status the athlete reads. Every transition out
// of RUNNING applies only while the generation is still RUNNING (false
// otherwise: it was cancelled or settled elsewhere).
type GenerationQueue interface {
	// Enqueue queues a generation, or returns the athlete's unfinished one. A
	// sourceEventID already used returns generation.ErrDuplicateEvent.
	Enqueue(ctx context.Context, userID string, trigger generation.Trigger, sourceEventID string, now time.Time) (generation.Generation, error)
	// Latest returns the athlete's newest generation; nil when there is none.
	Latest(ctx context.Context, userID string) (*generation.Generation, error)
	// Get returns a generation by id; nil when there is none.
	Get(ctx context.Context, id string) (*generation.Generation, error)
	// Cancel ends the athlete's queued or running generation.
	Cancel(ctx context.Context, id, userID string, now time.Time) (bool, error)
	// ClaimNext moves the oldest due queued generation to RUNNING; nil when none is due.
	ClaimNext(ctx context.Context, now time.Time) (*generation.Generation, error)
	// Succeed records the roadmap; pending reports a profile change waiting on it.
	Succeed(ctx context.Context, id, roadmapID string, now time.Time) (pending, ok bool, err error)
	Fail(ctx context.Context, id, reason string, now time.Time) (bool, error)
	// Requeue puts a running generation back in the queue until at.
	Requeue(ctx context.Context, id string, at time.Time, reason string) (bool, error)
	// FailStale fails the generations RUNNING since before startedBefore and returns them.
	FailStale(ctx context.Context, startedBefore, now time.Time) ([]generation.Generation, error)
	// RestartForProfileChange puts a running generation flagged with a profile
	// change back in the queue, due at now, and clears the flag; false when it
	// is not running or not flagged.
	RestartForProfileChange(ctx context.Context, id string, now time.Time) (bool, error)
	// MarkPendingChange flags the athlete's running generation; false when none runs.
	MarkPendingChange(ctx context.Context, userID string) (bool, error)
	// QueueStats reports the queued count and the oldest queued creation time.
	QueueStats(ctx context.Context) (queued int, oldest *time.Time, err error)
}
