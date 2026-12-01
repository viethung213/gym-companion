// Package consumer routes inbound events (Kafka CloudEvents) to command handlers.
package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	segmentio "github.com/segmentio/kafka-go"
	"github.com/viethung213/gym-companion/internal/coaching/application/command"
	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/domain/generation"
	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
	"github.com/viethung213/gym-companion/internal/shared/i18n"
	sharedKafka "github.com/viethung213/gym-companion/internal/shared/kafka"
)

// CloudEvent types emitted by the Profile module.
const (
	profileCompletedEventType      = "contracts.supporting.profile.v1.event.ProfileCompleted"
	profileCompletedEventTypeShort = "contracts.supporting.profile.v1.profileCompleted"

	profileUpdatedEventType      = "contracts.supporting.profile.v1.event.ProfileUpdated"
	profileUpdatedEventTypeShort = "contracts.supporting.profile.v1.profileUpdated"

	injuryReportedEventType      = "contracts.supporting.profile.v1.event.InjuryReported"
	injuryReportedEventTypeShort = "contracts.supporting.profile.v1.injuryReported"

	injuryRecoveredEventType      = "contracts.supporting.profile.v1.event.InjuryRecovered"
	injuryRecoveredEventTypeShort = "contracts.supporting.profile.v1.injuryRecovered"
)

// ProfileEventPayload mirrors the data field of Profile CloudEvents.
type ProfileEventPayload struct {
	UserID          string   `json:"userId"`
	ChangedFields   []string `json:"changedFields"`
	PreferredLocale string   `json:"preferredLocale"`
}

// UnmarshalJSON supports both camelCase and snake_case for flexibility.
func (p *ProfileEventPayload) UnmarshalJSON(data []byte) error {
	var raw struct {
		UserIDCamel          string   `json:"userId"`
		UserIDSnake          string   `json:"user_id"`
		ChangedFieldsCamel   []string `json:"changedFields"`
		ChangedFieldsSnake   []string `json:"changed_fields"`
		PreferredLocaleCamel string   `json:"preferredLocale"`
		PreferredLocaleSnake string   `json:"preferred_locale"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	p.ChangedFields = raw.ChangedFieldsCamel
	if len(p.ChangedFields) == 0 {
		p.ChangedFields = raw.ChangedFieldsSnake
	}

	if raw.UserIDCamel != "" {
		p.UserID = raw.UserIDCamel
	} else {
		p.UserID = raw.UserIDSnake
	}

	if raw.PreferredLocaleCamel != "" {
		p.PreferredLocale = raw.PreferredLocaleCamel
	} else {
		p.PreferredLocale = raw.PreferredLocaleSnake
	}

	return nil
}

// generationStarter queues a roadmap generation (StartRoadmapGenerationHandler).
type generationStarter interface {
	Handle(ctx context.Context, cmd command.StartRoadmapGenerationCommand) (generation.Generation, error)
}

// profileChangeApplier applies a profile change to the roadmap (ApplyProfileChangeHandler).
type profileChangeApplier interface {
	Handle(ctx context.Context, cmd command.ApplyProfileChangeCommand) error
}

// ProfileCompletedConsumer listens to the "profile.events" Kafka topic: a
// profile ready for a roadmap queues one, a profile change is applied to it.
// Idempotency is enforced through coaching.outbox_log (D9 pattern).
type ProfileCompletedConsumer struct {
	reader    *segmentio.Reader
	dlqWriter sharedKafka.MessageWriter
	start     generationStarter
	apply     profileChangeApplier
	outbox    port.OutboxRepository
}

// WithDLQWriter attaches an optional dead letter queue writer.
func (c *ProfileCompletedConsumer) WithDLQWriter(writer sharedKafka.MessageWriter) *ProfileCompletedConsumer {
	c.dlqWriter = writer
	return c
}

// NewProfileCompletedConsumer wires the consumer.
func NewProfileCompletedConsumer(
	reader *segmentio.Reader,
	start generationStarter,
	apply profileChangeApplier,
	outbox port.OutboxRepository,
) *ProfileCompletedConsumer {
	return &ProfileCompletedConsumer{reader: reader, start: start, apply: apply, outbox: outbox}
}

// Start begins the blocking read loop. It stops when ctx is cancelled.
func (c *ProfileCompletedConsumer) Start(ctx context.Context) {
	slog.InfoContext(ctx, "Starting ProfileCompletedConsumer on topic profile.events")

	sharedKafka.RunConsumerLoop(
		ctx,
		c.reader,
		sharedKafka.ConsumerConfig{
			Name:        "ProfileCompletedConsumer",
			MaxRetries:  3,
			BaseBackoff: 100 * time.Millisecond,
			DLQWriter:   c.dlqWriter,
		},
		func(ctx context.Context, msg *segmentio.Message) error {
			return c.HandleMessage(ctx, msg.Value)
		},
	)
}

// HandleMessage decodes and dispatches one Kafka message. Exported so that
// unit tests can exercise the logic without a running Kafka broker.
func (c *ProfileCompletedConsumer) HandleMessage(ctx context.Context, rawValue []byte) error {
	var env cloudEventEnvelope
	if err := json.Unmarshal(rawValue, &env); err != nil {
		return fmt.Errorf("decode cloud event: %w", err)
	}

	if env.ID == "" {
		return errors.New("missing event id")
	}

	return handleOnce(ctx, c.outbox, &env, rawValue, func() error { return c.dispatch(ctx, &env) })
}

// dispatch routes one decoded profile event to its handler.
func (c *ProfileCompletedConsumer) dispatch(ctx context.Context, env *cloudEventEnvelope) error {
	switch env.Type {
	case profileCompletedEventType, profileCompletedEventTypeShort:
		return c.handleProfileCompleted(ctx, env)

	case profileUpdatedEventType, profileUpdatedEventTypeShort:
		return c.regenerateOn(ctx, env, "profile_updated")

	case injuryReportedEventType, injuryReportedEventTypeShort:
		return c.regenerateOn(ctx, env, "injury_reported")

	case injuryRecoveredEventType, injuryRecoveredEventTypeShort:
		return c.regenerateOn(ctx, env, "injury_recovered")

	default:
		slog.DebugContext(ctx, "ProfileCompletedConsumer ignoring event type", slog.String("event_type", env.Type))
		return nil
	}
}

// handleProfileCompleted queues a roadmap and acknowledges at once: the
// generation runs in the background, so a model failure never redelivers the
// event, and the event id makes a redelivery queue nothing.
func (c *ProfileCompletedConsumer) handleProfileCompleted(ctx context.Context, env *cloudEventEnvelope) error {
	if c.start == nil {
		return nil
	}
	var p ProfileEventPayload
	if err := json.Unmarshal(env.Data, &p); err != nil {
		return fmt.Errorf("decode ProfileCompleted payload: %w", err)
	}
	if p.UserID == "" {
		slog.WarnContext(ctx, "ProfileCompleted event missing user_id; ignored")
		return nil
	}

	g, err := c.start.Handle(ctx, command.StartRoadmapGenerationCommand{
		UserID: p.UserID, Trigger: generation.TriggerProfileReady, SourceEventID: env.ID,
	})
	switch {
	case errors.Is(err, roadmap.ErrActiveRoadmapExists),
		errors.Is(err, generation.ErrProfileIncomplete),
		errors.Is(err, generation.ErrDuplicateEvent):
		slog.InfoContext(ctx, "ProfileCompleted needs no new roadmap", slog.String("user_id", p.UserID), slog.Any("reason", err))
		return nil
	case err != nil:
		return fmt.Errorf("queue roadmap for user %s: %w", p.UserID, err)
	}
	slog.InfoContext(ctx, "Roadmap generation queued on ProfileCompleted",
		slog.String("user_id", p.UserID), slog.String("generation_id", g.ID))
	return nil
}

// regenerateOn applies a profile change to the athlete's roadmap. The event
// time travels with the command: a change made before the active roadmap was
// planned (an injury entered at onboarding) is already in it.
func (c *ProfileCompletedConsumer) regenerateOn(ctx context.Context, env *cloudEventEnvelope, reason string) error {
	if c.apply == nil {
		return nil
	}
	var p ProfileEventPayload
	if err := json.Unmarshal(env.Data, &p); err != nil {
		return fmt.Errorf("decode %s payload: %w", env.Type, err)
	}
	if p.UserID == "" {
		return nil
	}
	if p.PreferredLocale != "" {
		ctx = i18n.WithLocale(ctx, i18n.Normalize(p.PreferredLocale))
	}
	if err := c.apply.Handle(ctx, command.ApplyProfileChangeCommand{
		UserID: p.UserID, Reason: reason, ChangedAt: env.occurredAt(), ChangedFields: p.ChangedFields,
	}); err != nil {
		return fmt.Errorf("apply %s for user %s: %w", reason, p.UserID, err)
	}
	return nil
}
