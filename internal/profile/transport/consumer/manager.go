package consumer

import (
	"context"
	"log/slog"
	"sync"

	"github.com/viethung213/gym-companion/internal/profile/application/command"
	"github.com/viethung213/gym-companion/internal/profile/application/port"
	"github.com/viethung213/gym-companion/internal/profile/domain/repository"
	sharedKafka "github.com/viethung213/gym-companion/internal/shared/kafka"
)

// ConsumerManager coordinates all Kafka consumers for profile.
//
//nolint:revive // ConsumerManager is descriptive across modules
type ConsumerManager struct {
	userRegisteredConsumer    *UserRegisteredConsumer
	bodyMetricUpdatedConsumer *BodyMetricUpdatedConsumer
	wg                        sync.WaitGroup
}

func NewConsumerManager(
	registry *sharedKafka.Registry,
	userRepo repository.UserProfileRepository,
	logMetricsHandler *command.LogPeriodicMetricsHandler,
	outboxLogRepo port.OutboxLogRepository,
	txManager port.TransactionManager,
) *ConsumerManager {
	if registry == nil {
		return nil
	}
	mgr := &ConsumerManager{}
	dlqWriter, _ := registry.GetDLQWriter()

	authReader, err := registry.GetReader("profile-user-registered-group", "auth.events")
	if err == nil && authReader != nil {
		mgr.userRegisteredConsumer = NewUserRegisteredConsumer(
			authReader, userRepo, outboxLogRepo, txManager,
		).WithDLQWriter(dlqWriter)
	} else if err != nil {
		slog.Warn("Failed to obtain profile auth reader", slog.Any("error", err))
	}

	if logMetricsHandler != nil {
		workoutReader, wErr := registry.GetReader(
			"profile-body-metric-updated-group",
			"workout_execution.events",
		)
		if wErr == nil && workoutReader != nil {
			mgr.bodyMetricUpdatedConsumer = NewBodyMetricUpdatedConsumer(
				workoutReader, logMetricsHandler, outboxLogRepo,
			).WithDLQWriter(dlqWriter)
		} else if wErr != nil {
			slog.Warn("Failed to obtain profile workout_execution reader", slog.Any("error", wErr))
		}
	}

	return mgr
}

func (m *ConsumerManager) Start(ctx context.Context) {
	if m == nil {
		return
	}
	if m.userRegisteredConsumer != nil {
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			m.userRegisteredConsumer.Start(ctx)
		}()
	}
	if m.bodyMetricUpdatedConsumer != nil {
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			m.bodyMetricUpdatedConsumer.Start(ctx)
		}()
	}
}

func (m *ConsumerManager) Wait() {
	if m == nil {
		return
	}
	m.wg.Wait()
}
