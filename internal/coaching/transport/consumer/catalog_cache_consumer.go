package consumer

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	segmentio "github.com/segmentio/kafka-go"
	sharedKafka "github.com/viethung213/gym-companion/internal/shared/kafka"
)

const (
	exerciseEventsTopic       = "exercise.events"
	exerciseEventTypePrefix   = "contracts.supporting.exercise.v1."
	catalogCacheGroupIDPrefix = "coaching-catalog-cache-"
)

// CatalogInvalidator drops a cached exercise catalog.
type CatalogInvalidator interface {
	Invalidate()
}

// CatalogCacheConsumer clears this instance's catalog cache when exercises are
// created, approved, archived or restored. Edits to an exercise's details emit
// no event, so those still wait out the cache TTL.
type CatalogCacheConsumer struct {
	reader *segmentio.Reader
	cache  CatalogInvalidator
}

// NewCatalogCacheConsumer builds the consumer; reader may be nil in tests.
func NewCatalogCacheConsumer(reader *segmentio.Reader, cache CatalogInvalidator) *CatalogCacheConsumer {
	return &CatalogCacheConsumer{reader: reader, cache: cache}
}

// CatalogCacheGroupID gives each instance its own consumer group: within one
// group Kafka hands an event to a single member, and every instance holds its
// own cache. Without a hostname a random suffix keeps instances apart.
func CatalogCacheGroupID(hostname string) string {
	if hostname == "" {
		hostname = uuid.NewString()
	}
	return catalogCacheGroupIDPrefix + hostname
}

// Start consumes exercise events until ctx is cancelled.
func (c *CatalogCacheConsumer) Start(ctx context.Context) {
	sharedKafka.RunConsumerLoop(
		ctx,
		c.reader,
		sharedKafka.ConsumerConfig{
			Name:        "CatalogCacheConsumer",
			MaxRetries:  1,
			BaseBackoff: 100 * time.Millisecond,
		},
		func(ctx context.Context, msg *segmentio.Message) error {
			return c.HandleMessage(ctx, msg.Value)
		},
	)
}

// HandleMessage clears the cache for any exercise event. An unreadable message
// clears it too: one extra catalog fetch is cheaper than serving stale data.
func (c *CatalogCacheConsumer) HandleMessage(ctx context.Context, rawValue []byte) error {
	var env cloudEventEnvelope
	if err := json.Unmarshal(rawValue, &env); err != nil {
		slog.WarnContext(ctx, "Unreadable exercise event; clearing catalog cache anyway", slog.String("error", err.Error()))
		c.cache.Invalidate()
		return nil
	}
	if !strings.HasPrefix(env.Type, exerciseEventTypePrefix) {
		return nil
	}
	c.cache.Invalidate()
	slog.InfoContext(ctx, "Exercise catalog cache invalidated", slog.String("event_type", env.Type), slog.String("event_id", env.ID))
	return nil
}
