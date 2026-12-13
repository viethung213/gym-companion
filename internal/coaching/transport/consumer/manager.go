package consumer

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sync"

	"github.com/viethung213/gym-companion/internal/coaching/application/command"
	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	sharedKafka "github.com/viethung213/gym-companion/internal/shared/kafka"
)

// ConsumerManager coordinates Kafka consumer loops for the coaching module.
//
//nolint:revive // ConsumerManager is descriptive across modules
type ConsumerManager struct {
	profileConsumer *ProfileCompletedConsumer
	workoutConsumer *WorkoutExecutionConsumer
	catalogConsumer *CatalogCacheConsumer
	wg              sync.WaitGroup
}

func NewConsumerManager(
	registry *sharedKafka.Registry,
	startGenerationHandler *command.StartRoadmapGenerationHandler,
	applyProfileChangeHandler *command.ApplyProfileChangeHandler,
	completeSessionHandler *command.CompleteSessionHandler,
	abortSessionHandler *command.AbortSessionHandler,
	outboxRepo port.OutboxRepository,
) *ConsumerManager {
	if registry == nil {
		return nil
	}
	mgr := &ConsumerManager{}
	dlqWriter, _ := registry.GetDLQWriter()

	if startGenerationHandler != nil && outboxRepo != nil {
		reader, err := registry.GetReader("coaching-profile-completed-group", "profile.events")
		if err == nil && reader != nil {
			mgr.profileConsumer = NewProfileCompletedConsumer(reader, startGenerationHandler, applyProfileChangeHandler, outboxRepo).
				WithDLQWriter(dlqWriter)
		} else if err != nil {
			slog.Warn("Coaching ProfileCompletedConsumer reader error", slog.Any("error", err))
		}
	}

	if completeSessionHandler != nil && abortSessionHandler != nil && outboxRepo != nil {
		reader, err := registry.GetReader("coaching-workout-execution-group", "workout_execution.events")
		if err == nil && reader != nil {
			mgr.workoutConsumer = NewWorkoutExecutionConsumer(reader, completeSessionHandler, abortSessionHandler, outboxRepo).
				WithDLQWriter(dlqWriter)
		} else if err != nil {
			slog.Warn("Coaching WorkoutExecutionConsumer reader error", slog.Any("error", err))
		}
	}

	return mgr
}

// WithCatalogCache subscribes this instance to exercise events so it can clear
// its own catalog cache. The group is per instance and starts at the latest
// offset: past edits are already reflected in a freshly loaded catalog.
func (m *ConsumerManager) WithCatalogCache(registry *sharedKafka.Registry, cache CatalogInvalidator) *ConsumerManager {
	if m == nil || registry == nil || cache == nil {
		return m
	}
	hostname, _ := os.Hostname()
	groupID := CatalogCacheGroupID(fmt.Sprintf("%s-%d", hostname, os.Getpid()))
	reader, err := registry.GetReaderFromLatest(groupID, exerciseEventsTopic)
	if err != nil || reader == nil {
		slog.Warn("Coaching CatalogCacheConsumer reader error; catalog cache relies on its TTL", slog.Any("error", err))
		return m
	}
	m.catalogConsumer = NewCatalogCacheConsumer(reader, cache)
	return m
}

func (m *ConsumerManager) Start(ctx context.Context) {
	if m == nil {
		return
	}
	if m.catalogConsumer != nil {
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			m.catalogConsumer.Start(ctx)
		}()
	}
	if m.profileConsumer != nil {
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			m.profileConsumer.Start(ctx)
		}()
	}
	if m.workoutConsumer != nil {
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			m.workoutConsumer.Start(ctx)
		}()
	}
}

func (m *ConsumerManager) Wait() {
	if m == nil {
		return
	}
	m.wg.Wait()
}
