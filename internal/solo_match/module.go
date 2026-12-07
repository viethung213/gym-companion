package solomatch

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/redis/go-redis/v9"
	"github.com/segmentio/kafka-go"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/core/solo_match/v1/service/solomatchv1serviceconnect"
	"github.com/viethung213/gym-companion/internal/shared/database"
	sharedKafka "github.com/viethung213/gym-companion/internal/shared/kafka"
	"github.com/viethung213/gym-companion/internal/solo_match/application/command"
	"github.com/viethung213/gym-companion/internal/solo_match/application/port"
	"github.com/viethung213/gym-companion/internal/solo_match/application/query"
	appService "github.com/viethung213/gym-companion/internal/solo_match/application/service"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/service"
	"github.com/viethung213/gym-companion/internal/solo_match/infrastructure/config"
	infraEvent "github.com/viethung213/gym-companion/internal/solo_match/infrastructure/event"
	exerciseclient "github.com/viethung213/gym-companion/internal/solo_match/infrastructure/exercise_client"
	soloMatchKafka "github.com/viethung213/gym-companion/internal/solo_match/infrastructure/kafka"
	"github.com/viethung213/gym-companion/internal/solo_match/infrastructure/matchmaker"
	"github.com/viethung213/gym-companion/internal/solo_match/infrastructure/persistence"
	"github.com/viethung213/gym-companion/internal/solo_match/infrastructure/worker"
	"github.com/viethung213/gym-companion/internal/solo_match/transport/consumer"
	"github.com/viethung213/gym-companion/internal/solo_match/transport/grpc"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// ModuleDeps contains external dependencies required to boot the Solo Match module.
type ModuleDeps struct {
	DB             *sql.DB
	RedisClient    *redis.Client
	KafkaRegistry  *sharedKafka.Registry
	ExerciseServer exerciseclient.RandomExerciseCaller
}

// Initialize wires dependencies, registers services, and starts background workers.
func Initialize(ctx context.Context, deps ModuleDeps) (*grpc.Handler, func(), error) {
	gormLogger := logger.Default.LogMode(logger.Warn)

	gormDB, err := database.OpenGorm(deps.DB, &gorm.Config{
		Logger:                 gormLogger,
		PrepareStmt:            false,
		SkipDefaultTransaction: true,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("wrap connection pool in gorm for solo_match: %w", err)
	}

	// Redis Client Dependency Injection
	if deps.RedisClient == nil {
		return nil, nil, errors.New("solo_match requires a non-nil RedisClient in ModuleDeps")
	}
	redisClient := deps.RedisClient

	// Repositories & Transaction Manager
	txManager := persistence.NewSQLTransactionManager(gormDB)
	matchRepo := persistence.NewGORMSoloMatchRepository(gormDB)
	snapshotRepo := persistence.NewGORMUserSnapshotRepository(gormDB)
	outboxRepo := persistence.NewGORMOutboxRepository(gormDB)
	outboxLogRepo := persistence.NewGORMOutboxLogRepository(gormDB)
	botRepo := persistence.NewGORMBotRepository(gormDB)

	// Event Recorder Adapter (Outbox)
	eventRecorder := infraEvent.NewOutboxWriter(outboxRepo)

	// Domain Services
	matchResolver := service.NewMatchResolver()

	if deps.ExerciseServer == nil {
		return nil, nil, errors.New("solo_match requires a non-nil ExerciseServer in ModuleDeps")
	}
	exerciseProvider := exerciseclient.NewExerciseClient(deps.ExerciseServer)

	cfg := config.LoadConfig()

	// Matchmaker Queue Port (Pure Redis In-Memory)
	matchStarter := appService.NewStartMatchService(
		matchRepo, exerciseProvider, eventRecorder, txManager, time.Now)
	queuePort := matchmaker.NewRedisMatchmakerAdapter(
		redisClient,
		matchRepo,
		botRepo,
		matchStarter,
		txManager,
		250*time.Millisecond,
		cfg.BotFallbackTimeout,
	)

	// Application Command & Query Handlers
	inviteStore := matchmaker.NewRedisInviteStore(redisClient)
	joinQueueHandler := command.NewJoinMatchmakingQueueHandler(queuePort, matchRepo, txManager, inviteStore)
	cancelQueueHandler := command.NewCancelMatchmakingHandler(queuePort)
	leaveMatchHandler := command.NewLeaveMatchHandler(matchRepo, eventRecorder, txManager)
	recordResultHandler := command.NewRecordParticipantResultHandler(matchRepo, eventRecorder, txManager, matchResolver, botRepo)
	recordAbortHandler := command.NewRecordParticipantAbortHandler(matchRepo, eventRecorder, txManager, botRepo)
	timeoutHandler := command.NewHandleMatchTimeoutHandler(matchRepo, eventRecorder, txManager, botRepo)
	syncSnapshotHandler := command.NewSyncUserSnapshotHandler(snapshotRepo)

	getMatchHandler := query.NewGetSoloMatchByIDHandler(matchRepo, snapshotRepo)
	getHistoryHandler := query.NewGetUserMatchHistoryHandler(matchRepo, snapshotRepo)
	getActiveMatchHandler := query.NewGetActiveMatchHandler(matchRepo, snapshotRepo)
	inviteService := appService.NewInviteService(&appService.InviteDependencies{
		Store: inviteStore, Matches: matchRepo, Snapshots: snapshotRepo,
		Queue: queuePort, Players: txManager, Starter: matchStarter, Now: time.Now,
		Notifier: infraEvent.NewInviteNotifier(outboxRepo),
	})

	// Transport Handlers
	grpcHandler := grpc.NewHandler(
		joinQueueHandler,
		cancelQueueHandler,
		leaveMatchHandler,
		getMatchHandler,
		getHistoryHandler,
		snapshotRepo,
		getActiveMatchHandler,
		inviteService,
	)

	// Kafka Setup
	var kafkaWriter, notificationWriter *kafka.Writer
	if deps.KafkaRegistry != nil {
		writer, wErr := deps.KafkaRegistry.GetWriter("solo_match.events")
		if wErr == nil && writer != nil {
			kafkaWriter = writer
		} else {
			slog.Warn("Failed to obtain solo match kafka writer", slog.Any("error", wErr))
		}
		notificationWriter, wErr = deps.KafkaRegistry.GetWriter("notification.events.normal-priority")
		if wErr != nil {
			slog.Warn("Failed to obtain solo invite notification writer", slog.Any("error", wErr))
		}
	}

	// Workers & Consumers Lifecycle
	workerCtx, cancelWorkers := context.WithCancel(ctx)
	var wg sync.WaitGroup

	// 1. Outbox Publisher Worker
	var kafkaPub port.BrokerPublisher
	if kafkaWriter != nil {
		kafkaPub = soloMatchKafka.NewPublisher(kafkaWriter, notificationWriter)
	}
	var outboxPub *worker.OutboxPublisherWorker
	if kafkaPub != nil {
		outboxPub = worker.NewOutboxPublisherWorker(outboxRepo, kafkaPub, 2*time.Second)
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					slog.Error("PANIC RECOVERED in SoloMatch Outbox Publisher", slog.Any("panic", r))
				}
			}()
			outboxPub.Start(workerCtx)
		}()
	}

	// 2. Fallback Match Timeout Worker (Safety net every 15 seconds)
	matchTimeoutWorker := worker.NewMatchTimeoutWorker(timeoutHandler, 15*time.Second)
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer func() {
			if r := recover(); r != nil {
				slog.Error("PANIC RECOVERED in SoloMatch Match Timeout Worker", slog.Any("panic", r))
			}
		}()
		matchTimeoutWorker.Start(workerCtx)
	}()

	// 3. Kafka Consumers via ConsumerManager
	var consumerMgr *consumer.ConsumerManager
	if deps.KafkaRegistry != nil {
		workoutCompletedConsumer := consumer.NewWorkoutCompletedConsumer(recordResultHandler, outboxLogRepo)
		workoutAbortedConsumer := consumer.NewWorkoutAbortedConsumer(recordAbortHandler, outboxLogRepo)
		soloMatchRoomReadyConsumer := consumer.NewSoloMatchRoomReadyConsumer(command.NewActivateMatchRoomHandler(matchRepo, txManager), outboxLogRepo)
		userRegisteredConsumer := consumer.NewUserRegisteredConsumer(syncSnapshotHandler, outboxLogRepo)
		userIdentityUpdatedConsumer := consumer.NewUserIdentityUpdatedConsumer(syncSnapshotHandler, outboxLogRepo)
		xpEarnedConsumer := consumer.NewXpEarnedConsumer(syncSnapshotHandler, outboxLogRepo)

		consumerMgr = consumer.NewConsumerManager(
			deps.KafkaRegistry,
			workoutCompletedConsumer,
			workoutAbortedConsumer,
			soloMatchRoomReadyConsumer,
			userRegisteredConsumer,
			userIdentityUpdatedConsumer,
			xpEarnedConsumer,
		)
		if consumerMgr != nil {
			consumerMgr.Start(workerCtx)
		}
	}

	shutdown := func() {
		slog.Info("Shutting down Solo Match Bounded Context background workers...")
		if queuePort != nil {
			if qErr := queuePort.Close(); qErr != nil {
				slog.Warn("Error closing matchmaker queue", slog.Any("error", qErr))
			}
		}
		if outboxPub != nil {
			outboxPub.Stop()
		}
		cancelWorkers()
		if consumerMgr != nil {
			consumerMgr.Wait()
		}
		wg.Wait()
		slog.Info("Solo Match Bounded Context background workers stopped successfully.")
	}

	slog.Info("Solo Match Bounded Context initialized successfully.")
	return grpcHandler, shutdown, nil
}

// RegisterConnectHandler registers the ConnectRPC handlers for the Solo Match module on a connect.Server.
func RegisterConnectHandler(
	server *connect.Server,
	grpcHandler *grpc.Handler,
) string {
	connectHandler := grpc.NewConnectSoloMatchHandler(grpcHandler)
	solomatchv1serviceconnect.RegisterSoloMatchServiceHandler(server, connectHandler)
	return "/" + solomatchv1serviceconnect.SoloMatchServiceName + "/"
}
