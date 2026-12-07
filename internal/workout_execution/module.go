package workoutexecution

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/redis/go-redis/v9"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/core/workout_execution/v1/service/workoutexecutionv1serviceconnect"
	"github.com/viethung213/gym-companion/internal/shared/database"
	sharedKafka "github.com/viethung213/gym-companion/internal/shared/kafka"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/command"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/port"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/query"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/service"
	"github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/cache"
	"github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/catalogclient"
	workoutEvent "github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/event"
	workoutKafka "github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/kafka"
	"github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/persistence"
	"github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/planclient"
	"github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/profileclient"
	workoutRule "github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/rule"
	workoutStorage "github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/storage"
	workoutSync "github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/sync"
	"github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/worker"
	workoutConsumer "github.com/viethung213/gym-companion/internal/workout_execution/transport/consumer"
	workoutGRPC "github.com/viethung213/gym-companion/internal/workout_execution/transport/grpc"
	"github.com/viethung213/gym-companion/internal/workout_execution/transport/webtransport"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// ModuleDeps contains external dependencies required to boot the Workout Execution module.
type ModuleDeps struct {
	DB             *sql.DB
	KafkaRegistry  *sharedKafka.Registry
	RedisClient    *redis.Client
	GatewayURL     string
	InternalSecret string
}

// Initialize wires dependencies, registers gRPC services, and starts background workers.
func Initialize(ctx context.Context, deps ModuleDeps) (*workoutGRPC.GRPCHandler, func(), error) {
	if deps.GatewayURL == "" || deps.InternalSecret == "" {
		return nil, nil, errors.New("workout execution requires gateway URL and internal secret")
	}

	gormLogger := logger.Default.LogMode(logger.Warn)

	gormDB, err := database.OpenGorm(deps.DB, &gorm.Config{
		Logger:                 gormLogger,
		PrepareStmt:            false,
		SkipDefaultTransaction: true,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("wrap connection pool in gorm: %w", err)
	}

	// Initialize Repositories & Storage & Transaction Manager
	txManager := persistence.NewSQLTransactionManager(gormDB)
	sessionRepo := persistence.NewPostgresWorkoutSessionRepository(gormDB)
	prRepo := persistence.NewPostgresPersonalRecordRepository(gormDB)
	motionRepo := persistence.NewPostgresMotionSpecificationRepository(gormDB)
	outboxRepo := persistence.NewPostgresOutboxRepository(gormDB)
	outboxLogRepo := persistence.NewPostgresOutboxLogRepository(gormDB)

	eventRecorder := workoutEvent.NewOutboxWriter(outboxRepo)

	loadGuard := service.NewTrainingLoadGuard(sessionRepo)
	storageProvider := workoutStorage.NewS3StorageProviderFromEnv()

	// Initialize Command Handlers
	planClient := planclient.NewConnectPlanClient(deps.GatewayURL, deps.InternalSecret, nil)
	startSessionHandler := command.NewStartWorkoutSessionHandler(sessionRepo, planClient, eventRecorder, txManager)
	startScheduledSessionHandler := command.NewStartScheduledWorkoutSessionHandler(sessionRepo, eventRecorder, txManager)
	logSetHandler := command.NewLogWorkoutSetHandler(sessionRepo, eventRecorder, txManager)
	catalogClient := catalogclient.NewConnectCatalogClient(deps.GatewayURL, deps.InternalSecret, nil)
	completeSessionHandler := command.NewCompleteWorkoutSessionHandler(sessionRepo, loadGuard, catalogClient, eventRecorder, txManager)
	shareSessionHandler := command.NewShareWorkoutSessionHandler(sessionRepo, motionRepo, eventRecorder, txManager)
	abortSessionHandler := command.NewAbortWorkoutSessionHandler(sessionRepo, eventRecorder, txManager)
	syncLogsHandler := command.NewSyncWorkoutLogsHandler(sessionRepo, eventRecorder, txManager)
	prProcessHandler := command.NewProcessCompletedSessionForPRHandler(sessionRepo, prRepo, eventRecorder, txManager, catalogClient)
	updateMotionSpecHandler := command.NewUpdateMotionSpecificationHandler(motionRepo, eventRecorder, txManager)
	patchMotionSpecAssetHandler := command.NewPatchMotionSpecificationAssetHandler(motionRepo, storageProvider, eventRecorder, txManager)
	deleteMotionSpecHandler := command.NewDeleteMotionSpecificationHandler(motionRepo)

	// Initialize Query Handlers
	getMotionSpecQuery := query.NewGetMotionSpecificationQueryHandler(motionRepo)
	getPRsQuery := query.NewGetPersonalRecordsQueryHandler(prRepo)
	getErrorsQuery := query.NewGetWorkoutSessionErrorsQueryHandler(sessionRepo)
	getHistoryQuery := query.NewGetWorkoutHistoryQueryHandler(sessionRepo)
	getTrainingStatsQuery, err := query.NewGetTrainingStatsQueryHandler(
		cache.NewTrainingStatsCache(sessionRepo, deps.RedisClient),
	)
	if err != nil {
		return nil, nil, err
	}
	profileClient := profileclient.NewConnectProfileClient(deps.GatewayURL, deps.InternalSecret, nil)
	getTrainingProgressQuery := query.NewGetTrainingProgressQueryHandler(sessionRepo, catalogClient, profileClient)
	getSessionDetailQuery := query.NewGetWorkoutSessionDetailQueryHandler(sessionRepo, sessionRepo)
	listMotionSpecsQuery := query.NewListMotionSpecificationsQueryHandler(motionRepo)
	searchMotionSpecsQuery := query.NewSearchMotionSpecificationsQueryHandler(motionRepo)
	getMotionSpecStatsQuery := query.NewGetMotionSpecificationStatsQueryHandler(motionRepo)
	getActiveSessionQuery := query.NewGetActiveWorkoutSessionQueryHandler(sessionRepo)
	getPresignedUploadURLQuery := query.NewGetPresignedUploadURLQueryHandler(storageProvider)

	// Solo Match streaming dependencies (Redis-backed distributed live sync via ModuleDeps)
	ruleProvider := workoutRule.NewCachedRuleProvider(motionRepo, storageProvider)

	var liveSync port.SoloMatchLiveSyncPort
	if deps.RedisClient != nil {
		liveSync = workoutSync.NewRedisLiveSyncHub(deps.RedisClient, 2*time.Hour)
	}
	soloTrackingService := command.NewSoloTrackingService(
		ruleProvider,
		service.NewDefaultRuleEvaluator(),
		liveSync,
		eventRecorder,
		sessionRepo,
		txManager,
	)

	// Initialize gRPC Transport
	grpcHandler := workoutGRPC.NewGRPCHandler(
		startSessionHandler,
		startScheduledSessionHandler,
		logSetHandler,
		completeSessionHandler,
		shareSessionHandler,
		abortSessionHandler,
		syncLogsHandler,
		getMotionSpecQuery,
		getPRsQuery,
		getErrorsQuery,
		getHistoryQuery,
		getSessionDetailQuery,
		updateMotionSpecHandler,
		deleteMotionSpecHandler,
		listMotionSpecsQuery,
		searchMotionSpecsQuery,
		getMotionSpecStatsQuery,
		getPresignedUploadURLQuery,
		patchMotionSpecAssetHandler,
		soloTrackingService,
		getActiveSessionQuery,
		getTrainingStatsQuery,
		getTrainingProgressQuery,
	)

	// Kafka Setup
	var kafkaPub port.BrokerPublisher
	if deps.KafkaRegistry != nil {
		writer, err := deps.KafkaRegistry.GetWriter("workout_execution.events")
		if err != nil {
			return nil, nil, fmt.Errorf("get workout_execution kafka writer: %w", err)
		}
		if writer != nil {
			kafkaPub = workoutKafka.NewPublisher(writer)
		}
	}

	// Initialize Workers
	var outboxWorker *worker.OutboxWorker
	if kafkaPub != nil {
		outboxWorker = worker.NewOutboxWorker(outboxRepo, kafkaPub, 2*time.Second)
	}
	timeoutWorker := worker.NewSessionTimeoutWorker(sessionRepo, eventRecorder, txManager, 5*time.Minute)
	criticalWorker := worker.NewCriticalInactivityWorker(sessionRepo, eventRecorder, txManager, 1*time.Minute, 5*time.Minute)
	soloBotManager := worker.NewSoloBotManager(prRepo, liveSync, eventRecorder)
	exerciseCreatedConsumer := workoutConsumer.NewExerciseCreatedConsumer(motionRepo, outboxLogRepo)
	prConsumer := workoutConsumer.NewPREventConsumer(prProcessHandler)
	soloMatchStartedConsumer := workoutConsumer.NewSoloMatchStartedConsumer(soloBotManager, outboxLogRepo)
	closeSoloMatchHandler := command.NewCloseSoloMatchHandler(liveSync, soloBotManager, sessionRepo, eventRecorder, txManager)
	soloMatchCancelledConsumer := workoutConsumer.NewSoloMatchCancelledConsumer(closeSoloMatchHandler, outboxLogRepo)

	workerCtx, cancelWorkers := context.WithCancel(ctx)
	var wg sync.WaitGroup

	if outboxWorker != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					slog.Error("PANIC RECOVERED in WorkoutExecution Outbox worker", slog.Any("panic", r))
				}
			}()
			outboxWorker.Start(workerCtx)
		}()
	}

	wg.Add(2)

	go func() {
		defer wg.Done()
		defer func() {
			if r := recover(); r != nil {
				slog.Error("PANIC RECOVERED in WorkoutExecution Timeout worker", slog.Any("panic", r))
			}
		}()
		timeoutWorker.Start(workerCtx)
	}()

	go func() {
		defer wg.Done()
		defer func() {
			if r := recover(); r != nil {
				slog.Error("PANIC RECOVERED in WorkoutExecution Critical Inactivity worker", slog.Any("panic", r))
			}
		}()
		criticalWorker.Start(workerCtx)
	}()

	// Start Kafka Consumers via ConsumerManager
	consumerMgr := workoutConsumer.NewConsumerManager(
		deps.KafkaRegistry,
		exerciseCreatedConsumer,
		prConsumer,
		soloMatchStartedConsumer,
		soloMatchCancelledConsumer,
	)
	if consumerMgr != nil {
		consumerMgr.Start(workerCtx)
	}

	var shutdownOnce sync.Once
	shutdown := func() {
		shutdownOnce.Do(func() {
			slog.Info("Shutting down Workout Execution Bounded Context background workers")
			cancelWorkers()
			soloBotManager.StopAll()
			if consumerMgr != nil {
				consumerMgr.Wait()
			}
			wg.Wait()
			if kafkaPub != nil {
				if err := kafkaPub.Close(); err != nil {
					slog.Warn("Failed to close workout_execution Kafka publisher", slog.Any("error", err))
				}
			}
			slog.Info("Workout Execution Bounded Context background workers stopped successfully")
		})
	}

	slog.Info("Workout Execution Bounded Context initialized successfully")
	return grpcHandler, shutdown, nil
}

// RegisterConnectHandler registers the ConnectRPC handlers for the Workout Execution module on a connect.Server.
func RegisterConnectHandler(
	server *connect.Server,
	grpcHandler *workoutGRPC.GRPCHandler,
) []string {
	connectHandler := workoutGRPC.NewConnectWorkoutExecutionHandler(grpcHandler)
	workoutexecutionv1serviceconnect.RegisterWorkoutExecutionServiceHandler(server, connectHandler)
	workoutexecutionv1serviceconnect.RegisterAdminWorkoutExecutionServiceHandler(server, connectHandler)
	return []string{
		"/" + workoutexecutionv1serviceconnect.WorkoutExecutionServiceName + "/",
		"/" + workoutexecutionv1serviceconnect.AdminWorkoutExecutionServiceName + "/",
	}
}

// RegisterWebTransport mounts the WebTransport config endpoint & WebSocket fallback on mux,
// starts the HTTP/3 QUIC WebTransport server in the background, and returns a shutdown function and registered HTTP prefixes.
func RegisterWebTransport(
	mux *http.ServeMux,
	grpcHandler *workoutGRPC.GRPCHandler,
	validator middleware.TokenValidator,
	wtAddr string,
) (func(), []string, error) {
	if grpcHandler == nil || grpcHandler.SoloTrackingService() == nil {
		return func() {}, nil, fmt.Errorf("solo tracking service is not configured")
	}

	if validator == nil {
		return func() {}, nil, errors.New("webtransport: token validator is required")
	}
	wtServer, err := webtransport.New(webtransport.Config{
		Addr:        wtAddr,
		PublicHost:  strings.TrimSpace(os.Getenv("WT_PUBLIC_HOST")),
		Validator:   validator,
		Service:     grpcHandler.SoloTrackingService(),
		IdleTimeout: 30 * time.Second,
	})
	if err != nil {
		return func() {}, nil, fmt.Errorf("create webtransport server: %w", err)
	}

	if err := wtServer.Start(); err != nil {
		return func() {}, nil, fmt.Errorf("start webtransport server on %s: %w", wtAddr, err)
	}

	// Mount HTTP config endpoint and WebSocket fallback on the shared HTTP mux
	mux.Handle(webtransport.ConfigPath, wtServer.ConfigHandler())
	mux.Handle(webtransport.SoloWebSocketPath, wtServer.SoloWebSocketHandler())

	slog.Info("WebTransport HTTP/3 server listening", slog.String("addr", wtAddr))
	slog.Info("WebTransport mounted", slog.String("config_path", webtransport.ConfigPath), slog.String("ws_path", webtransport.SoloWebSocketPath))

	endpoints := []string{
		webtransport.ConfigPath,
		webtransport.SoloWebSocketPath,
	}

	return func() {
		slog.Info("Shutting down WebTransport server")
		_ = wtServer.Close()
		slog.Info("WebTransport server stopped")
	}, endpoints, nil
}
