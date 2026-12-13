package coaching

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/viethung213/gym-companion/internal/coaching/application/athlete"
	"github.com/viethung213/gym-companion/internal/coaching/application/command"
	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/application/query"
	"github.com/viethung213/gym-companion/internal/coaching/domain/guardrail"
	"github.com/viethung213/gym-companion/internal/coaching/domain/service"
	"github.com/viethung213/gym-companion/internal/coaching/infrastructure/adapters"
	"github.com/viethung213/gym-companion/internal/coaching/infrastructure/ai/adk"
	coachingConfig "github.com/viethung213/gym-companion/internal/coaching/infrastructure/config"
	coachingEvent "github.com/viethung213/gym-companion/internal/coaching/infrastructure/event"
	coachingKafka "github.com/viethung213/gym-companion/internal/coaching/infrastructure/kafka"
	"github.com/viethung213/gym-companion/internal/coaching/infrastructure/persistence"
	"github.com/viethung213/gym-companion/internal/coaching/infrastructure/worker"
	"github.com/viethung213/gym-companion/internal/coaching/transport/consumer"
	coachingGrpc "github.com/viethung213/gym-companion/internal/coaching/transport/grpc"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/core/coaching/v1/service/coachingv1serviceconnect"
	"github.com/viethung213/gym-companion/internal/shared/database"
	"github.com/viethung213/gym-companion/internal/shared/i18n"
	"github.com/viethung213/gym-companion/internal/shared/kafka"
	"gorm.io/gorm"
)

// lifecycleInterval is how often roadmaps are checked for ended blocks,
// finished weeks and blocks to plan ahead.
const lifecycleInterval = 30 * time.Minute

// generationTick is how often the dispatcher claims queued roadmap generations;
// generationCancelWatch how often a running one is checked for cancellation.
const (
	generationTick        = 2 * time.Second
	generationCancelWatch = 5 * time.Second
)

// realClock returns time.Now().UTC() for production use.
type realClock struct{}

func (realClock) Now() time.Time { return time.Now().UTC() }

// ModuleDeps contains dependencies for coaching module initialization.
type ModuleDeps struct {
	DB             *sql.DB
	GormDB         *gorm.DB
	KafkaRegistry  *kafka.Registry
	GatewayURL     string
	InternalSecret string
	ProfileReader  port.UserProfileReader
	SlotWriter     port.WorkoutSlotWriter
	SessionReader  port.WorkoutSessionReader
	CatalogReader  port.ExerciseCatalogReader
	RoadmapRepo    port.RoadmapRepository
	CheckInRepo    port.CheckInRepository
	// Lifecycle stores the roadmap lifecycle (week reviews, block rotation).
	// It defaults to the roadmap repository built from the database; without
	// it the lifecycle worker does not run.
	Lifecycle    port.RoadmapLifecycleStore
	OutboxWriter port.OutboxWriter
	IDGenerator  port.IDGenerator
	Translator   i18n.TextTranslator
}

// Initialize sets up the coaching module (coaching context agent, gRPC services, etc).
func Initialize(ctx context.Context, deps *ModuleDeps) (*coachingGrpc.Server, port.CoachAgent, func(), error) {
	slog.Info("Initializing Coaching Module...")

	if deps.IDGenerator == nil {
		deps.IDGenerator = persistence.UUIDGenerator{}
	}

	var gormDB *gorm.DB = deps.GormDB
	if gormDB == nil && deps.DB != nil {
		var err error
		gormDB, err = database.OpenGorm(deps.DB, nil)
		if err != nil {
			slog.Warn("Failed to wrap *sql.DB into GORM in Coaching Module", slog.String("error", err.Error()))
		}
	}

	if deps.ProfileReader == nil {
		deps.ProfileReader = adapters.NewConnectUserProfileReader(deps.GatewayURL, deps.InternalSecret, nil)
	}
	if deps.SlotWriter == nil {
		deps.SlotWriter = adapters.NewConnectWorkoutSlotWriter(deps.GatewayURL, deps.InternalSecret, nil)
	}
	// Check-ins ask about the slots the athlete chose, never the default ones.
	storedProfiles := deps.ProfileReader
	// Every other flow sees the same assumptions for fields a profile leaves empty.
	deps.ProfileReader = athlete.WithProfileDefaults(deps.ProfileReader)

	if deps.SessionReader == nil {
		deps.SessionReader = adapters.NewConnectWorkoutSessionReader(deps.GatewayURL, deps.InternalSecret, nil)
	}

	var catalogCache consumer.CatalogInvalidator
	if deps.CatalogReader == nil {
		// Every AI run reads the whole catalog; one cached copy per locale serves them all.
		cached := adapters.NewCachedCatalogReader(
			adapters.NewConnectExerciseCatalogReader(deps.GatewayURL, deps.InternalSecret, nil),
			adapters.DefaultCatalogTTL,
		)
		deps.CatalogReader = cached
		catalogCache = cached
	}

	if deps.RoadmapRepo == nil && gormDB != nil {
		translator := deps.Translator
		if translator == nil {
			translator = i18n.NewTranslatorFromEnv("GOOGLE_API_KEY_COACHING")
		}
		repo := persistence.NewRoadmapRepository(gormDB, translator)
		deps.RoadmapRepo = repo
		if deps.Lifecycle == nil {
			deps.Lifecycle = repo
		}
	}

	if deps.CheckInRepo == nil && gormDB != nil {
		deps.CheckInRepo = persistence.NewCheckInRepository(gormDB)
	}

	var outboxRepo port.OutboxRepository
	if gormDB != nil {
		outboxRepo = persistence.NewOutboxRepository(gormDB)
	}

	if deps.OutboxWriter == nil && outboxRepo != nil {
		deps.OutboxWriter = coachingEvent.NewOutboxWriter(outboxRepo)
	}

	clock := realClock{}
	var usageRecorder port.ModelUsageRecorder
	var usageQuery *query.ModelUsageHandler
	if gormDB != nil {
		usageRepo := persistence.NewModelUsageRepository(gormDB)
		usageRecorder = usageRepo
		usageQuery = query.NewModelUsageHandler(usageRepo, clock)
	}

	// Initialize Coaching Context Agent (ADK)
	coachAgent, err := adk.NewCoachingContextAgent(
		ctx,
		deps.ProfileReader,
		deps.SessionReader,
		deps.CatalogReader,
		deps.RoadmapRepo,
		deps.IDGenerator,
		usageRecorder,
	)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("initialize coaching context agent: %w", err)
	}

	var txMgr port.TransactionManager
	if gormDB != nil {
		txMgr = persistence.NewSQLTransactionManager(gormDB)
	}

	// One engine for all users: each Check receives the user's injuries.
	guard := guardrail.NewEngine(service.NewOverloadValidator(), deps.CatalogReader, athlete.PRBaselines(deps.SessionReader))

	// Wire gRPC Command & Query Handlers
	var initiateHandler *command.InitiateRoadmapHandler
	if deps.RoadmapRepo != nil && deps.OutboxWriter != nil && txMgr != nil {
		initiateHandler = command.NewInitiateRoadmapHandler(
			txMgr,
			deps.RoadmapRepo,
			coachAgent,
			guard,
			deps.ProfileReader,
			deps.OutboxWriter,
			clock,
		)
	}

	// Roadmap generations run in the background from a queue (BR: never block the athlete).
	var genQueue port.GenerationQueue
	if gormDB != nil {
		genQueue = persistence.NewGenerationRepository(gormDB)
	}
	var (
		startGenerationHandler  *command.StartRoadmapGenerationHandler
		cancelGenerationHandler *command.CancelRoadmapGenerationHandler
		getGenerationHandler    *query.GetRoadmapGenerationHandler
		generationDispatcher    *worker.GenerationDispatcher
	)
	if initiateHandler != nil && genQueue != nil {
		startGenerationHandler = command.NewStartRoadmapGenerationHandler(genQueue, deps.RoadmapRepo, deps.ProfileReader, clock)
		cancelGenerationHandler = command.NewCancelRoadmapGenerationHandler(genQueue, clock)
		getGenerationHandler = query.NewGetRoadmapGenerationHandler(genQueue)
		runGeneration := command.NewRunRoadmapGenerationHandler(
			txMgr, genQueue, deps.RoadmapRepo, initiateHandler, deps.ProfileReader, deps.OutboxWriter, clock,
			adk.IsRetryableModelError, func() float64 { return rand.Float64()*2 - 1 },
		)
		generationDispatcher = worker.NewGenerationDispatcher(
			genQueue, runGeneration, coachingConfig.LoadConfig().GenerationConcurrency,
			generationTick, generationCancelWatch,
		)
		generationDispatcher.Start(ctx)
	}

	var regenerateHandler *command.RegenerateScheduleHandler
	if deps.RoadmapRepo != nil && deps.OutboxWriter != nil && txMgr != nil {
		regenerateHandler = command.NewRegenerateScheduleHandler(
			txMgr,
			deps.RoadmapRepo,
			coachAgent,
			guard,
			deps.ProfileReader,
			deps.OutboxWriter,
			clock,
			deps.IDGenerator,
		)
	}

	var createAdhocHandler *command.CreateAdhocSessionHandler
	if deps.RoadmapRepo != nil && deps.CatalogReader != nil && txMgr != nil {
		createAdhocHandler = command.NewCreateAdhocSessionHandler(
			txMgr,
			deps.RoadmapRepo,
			deps.CatalogReader,
			deps.ProfileReader,
			deps.IDGenerator,
			clock,
		)
	}

	// Wiring rule: a handler's required collaborators are constructor
	// parameters; an optional one that switches a behaviour on is a WithX setter.
	//
	// Roadmap rotation (command/plan_next_block.go, command/roll_over.go): the
	// next 4-week block is planned during the final week and swapped in when
	// the active one ends.
	lifecycle := deps.Lifecycle
	var rollOverHandler *command.RollOverHandler
	if lifecycle != nil && deps.OutboxWriter != nil && txMgr != nil {
		rollOverHandler = command.NewRollOverHandler(txMgr, deps.RoadmapRepo, lifecycle, deps.OutboxWriter, clock)
		if regenerateHandler != nil {
			regenerateHandler.WithPlannedBlocks(lifecycle)
		}
		if createAdhocHandler != nil {
			createAdhocHandler.WithRollover(rollOverHandler)
			if startGenerationHandler != nil {
				createAdhocHandler.WithFreshStart(startGenerationHandler)
			}
		}
	}

	var queriesHandler *query.Handlers
	if deps.RoadmapRepo != nil {
		queriesHandler = query.NewHandlers(deps.RoadmapRepo)
	}

	var suggestAdHocHandler *query.SuggestAdHocSessionHandler
	if deps.RoadmapRepo != nil {
		suggestAdHocHandler = query.NewSuggestAdHocSessionHandler(deps.RoadmapRepo, coachAgent, clock)
	}

	var completeSessionHandler *command.CompleteSessionHandler
	var abortSessionHandler *command.AbortSessionHandler
	if deps.RoadmapRepo != nil && deps.OutboxWriter != nil && txMgr != nil {
		completeSessionHandler = command.NewCompleteSessionHandler(
			txMgr,
			deps.RoadmapRepo,
			service.NewSCRCalculator(),
			deps.OutboxWriter,
			clock,
		)
		abortSessionHandler = command.NewAbortSessionHandler(
			txMgr,
			deps.RoadmapRepo,
			deps.OutboxWriter,
			clock,
		)
	}

	if store, ok := deps.RoadmapRepo.(port.StandaloneSessionStore); ok {
		if createAdhocHandler != nil {
			createAdhocHandler.WithStandaloneStore(store)
		}
		if queriesHandler != nil {
			queriesHandler.WithStandaloneStore(store)
		}
		if completeSessionHandler != nil {
			completeSessionHandler.WithStandaloneStore(store)
		}
		if abortSessionHandler != nil {
			abortSessionHandler.WithStandaloneStore(store)
		}
	}

	var detectCheckInsHandler *command.DetectCheckInsHandler
	var respondCheckInHandler *command.RespondToCheckInHandler
	var getCheckInHandler *query.GetActiveCheckInHandler
	if deps.RoadmapRepo != nil && deps.CheckInRepo != nil && txMgr != nil {
		getCheckInHandler = query.NewGetActiveCheckInHandler(deps.CheckInRepo, deps.RoadmapRepo, storedProfiles, clock)
		if deps.OutboxWriter != nil {
			detectCheckInsHandler = command.NewDetectCheckInsHandler(
				txMgr, deps.RoadmapRepo, deps.CheckInRepo, storedProfiles, deps.OutboxWriter, clock, deps.IDGenerator,
			)
			if deps.CatalogReader != nil {
				respondCheckInHandler = command.NewRespondToCheckInHandler(
					txMgr, deps.RoadmapRepo, deps.CheckInRepo, deps.CatalogReader, storedProfiles, deps.SlotWriter,
					deps.OutboxWriter, clock,
				)
			}
		}
	}

	coachingServer := coachingGrpc.NewServer(
		initiateHandler,
		regenerateHandler,
		createAdhocHandler,
		queriesHandler,
	).WithSuggestAdHoc(suggestAdHocHandler).
		WithCheckIns(getCheckInHandler, respondCheckInHandler).
		WithGenerations(startGenerationHandler, getGenerationHandler, cancelGenerationHandler).
		WithModelUsage(usageQuery)

	var reminderWorker *worker.UpcomingWorkoutReminderWorker
	if deps.RoadmapRepo != nil && deps.OutboxWriter != nil {
		reminderWorker = worker.NewUpcomingWorkoutReminderWorker(deps.RoadmapRepo, deps.OutboxWriter, 5*time.Minute)
		go func() {
			_ = reminderWorker.Start(ctx)
		}()
		slog.Info("Coaching UpcomingWorkoutReminderWorker started")
	} else {
		slog.Warn("Coaching UpcomingWorkoutReminderWorker not started (missing RoadmapRepo or OutboxWriter)")
	}

	// Keep roadmaps moving: roll over ended blocks, review finished weeks and
	// adapt to them (BR-AC-04), plan the next block during the final week.
	var lifecycleWorker *worker.RoadmapLifecycleWorker
	if rollOverHandler != nil {
		adaptHandler := command.NewApplyAdaptiveCycleHandler(
			txMgr, deps.RoadmapRepo, coachAgent, guard, deps.ProfileReader, deps.OutboxWriter, clock,
			nil, // engine: the default AdaptiveCoachEngine
			deps.CatalogReader, athlete.PRBaselines(deps.SessionReader),
		)
		reviewHandler := command.NewReviewWeeksHandler(txMgr, deps.RoadmapRepo, adaptHandler, clock)
		planHandler := command.NewPlanNextBlockHandler(
			txMgr, deps.RoadmapRepo, lifecycle, coachAgent, guard, deps.ProfileReader, clock,
		)
		lifecycleWorker = worker.NewRoadmapLifecycleWorker(lifecycle, rollOverHandler, reviewHandler, planHandler, lifecycleInterval)
		if startGenerationHandler != nil {
			lifecycleWorker.WithInitiator(startGenerationHandler)
		}
		if regenerateHandler != nil {
			lifecycleWorker.WithRegenerator(regenerateHandler)
		}
		if detectCheckInsHandler != nil {
			lifecycleWorker.WithCheckIns(detectCheckInsHandler)
		}
		lifecycleWorker.Start(ctx)
	} else {
		slog.Warn("Coaching RoadmapLifecycleWorker not started (no Lifecycle store, OutboxWriter or database)")
	}

	var outboxWorker *worker.OutboxWorker
	var consumerMgr *consumer.ConsumerManager

	if deps.KafkaRegistry != nil {
		if outboxRepo != nil {
			writer, wErr := deps.KafkaRegistry.GetWriter("coaching.events")
			if wErr == nil && writer != nil {
				kafkaPub := coachingKafka.NewPublisher(writer)
				outboxWorker = worker.NewOutboxWorker(outboxRepo, kafkaPub, 2*time.Second)
				go outboxWorker.Start(ctx)
				slog.Info("Coaching OutboxWorker started")
			}
		}

		var applyProfileChange *command.ApplyProfileChangeHandler
		if regenerateHandler != nil {
			applyProfileChange = command.NewApplyProfileChangeHandler(genQueue, regenerateHandler)
		}
		consumerMgr = consumer.NewConsumerManager(
			deps.KafkaRegistry,
			startGenerationHandler,
			applyProfileChange,
			completeSessionHandler,
			abortSessionHandler,
			outboxRepo,
		).WithCatalogCache(deps.KafkaRegistry, catalogCache)
		if consumerMgr != nil {
			consumerMgr.Start(ctx)
		}
	}

	slog.Info("Coaching Module initialized successfully")

	shutdown := func() {
		slog.Info("Shutting down Coaching Module...")
		if consumerMgr != nil {
			consumerMgr.Wait()
		}
		if reminderWorker != nil {
			reminderWorker.Stop()
		}
		if lifecycleWorker != nil {
			lifecycleWorker.Stop()
		}
		// Runs in flight finish or are expired by another instance; shutdown does not wait for the model.
		if generationDispatcher != nil {
			generationDispatcher.Stop()
		}
	}

	return coachingServer, coachAgent, shutdown, nil
}

// RegisterConnectHandler registers the ConnectRPC handler for Coaching module on a connect.Server.
func RegisterConnectHandler(
	server *connect.Server,
	coachingServer *coachingGrpc.Server,
) string {
	if coachingServer == nil {
		return ""
	}
	connectHandler := coachingGrpc.NewConnectCoachingHandler(coachingServer)
	coachingv1serviceconnect.RegisterCoachingServiceHandler(server, connectHandler)
	return "/" + coachingv1serviceconnect.CoachingServiceName + "/"
}
