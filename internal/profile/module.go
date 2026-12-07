package profile

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/profile/v1/service/profilev1serviceconnect"
	"github.com/viethung213/gym-companion/internal/profile/application/command"
	"github.com/viethung213/gym-companion/internal/profile/application/query"
	profileEvent "github.com/viethung213/gym-companion/internal/profile/infrastructure/event"
	profileKafka "github.com/viethung213/gym-companion/internal/profile/infrastructure/kafka"
	"github.com/viethung213/gym-companion/internal/profile/infrastructure/persistence"
	"github.com/viethung213/gym-companion/internal/profile/infrastructure/worker"
	profileConsumer "github.com/viethung213/gym-companion/internal/profile/transport/consumer"
	profileGRPC "github.com/viethung213/gym-companion/internal/profile/transport/grpc"
	"github.com/viethung213/gym-companion/internal/shared/database"
	sharedKafka "github.com/viethung213/gym-companion/internal/shared/kafka"
	sharedStorage "github.com/viethung213/gym-companion/internal/shared/storage"
)

type ModuleDeps struct {
	DB            *sql.DB
	KafkaRegistry *sharedKafka.Registry
}

func Initialize(ctx context.Context, deps ModuleDeps) (*profileGRPC.GRPCHandler, func(), error) {
	gormDB, err := database.OpenGorm(deps.DB, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("wrap connection pool in gorm: %w", err)
	}

	userRepo := persistence.NewPostgresUserProfileRepository(gormDB)
	outboxRepo := persistence.NewGormOutboxRepository(gormDB)
	outboxLogRepo := persistence.NewGormOutboxLogRepository(gormDB)
	txManager := persistence.NewSQLTransactionManager(gormDB)
	eventRecorder := profileEvent.NewOutboxWriter(outboxRepo)

	saveHealthProfileHandler := command.NewSaveHealthProfileHandler(userRepo, eventRecorder, txManager)
	updateProfileHandler := command.NewUpdateProfileHandler(userRepo, eventRecorder, txManager)
	updateIdentityHandler := command.NewUpdateIdentityHandler(userRepo, eventRecorder, txManager)
	logPeriodicMetricsHandler := command.NewLogPeriodicMetricsHandler(userRepo, eventRecorder, txManager)
	reportInjuryHandler := command.NewReportInjuryHandler(userRepo, eventRecorder, txManager)
	recoverInjuryHandler := command.NewRecoverInjuryHandler(userRepo, eventRecorder, txManager)
	replaceWorkoutSlotHandler := command.NewReplaceWorkoutSlotHandler(userRepo, eventRecorder, txManager)
	createProfileImageUploadHandler := command.NewCreateProfileImageUploadHandler(
		sharedStorage.NewS3Presigner(sharedStorage.S3ConfigFromEnv()).WithPrefix("profile"),
	)

	getProfileHandler := query.NewGetProfileHandler(userRepo)
	getBodyMetricsHistoryHandler := query.NewGetBodyMetricsHistoryHandler(userRepo)
	getInjuryHistoryHandler := query.NewGetInjuryHistoryHandler(userRepo)

	var kafkaPub *profileKafka.Publisher
	var consumerMgr *profileConsumer.ConsumerManager

	if deps.KafkaRegistry != nil {
		writer, wErr := deps.KafkaRegistry.GetWriter("profile.events")
		if wErr == nil && writer != nil {
			kafkaPub = profileKafka.NewPublisher(writer)
		}

		consumerMgr = profileConsumer.NewConsumerManager(
			deps.KafkaRegistry,
			userRepo,
			logPeriodicMetricsHandler,
			outboxLogRepo,
			txManager,
		)
	}

	workerCtx, cancelWorkers := context.WithCancel(ctx)
	var wg sync.WaitGroup

	if kafkaPub != nil {
		outboxWorker := worker.NewOutboxWorker(outboxRepo, kafkaPub, 5*time.Second)
		wg.Add(1)
		go func() {
			defer wg.Done()
			outboxWorker.Start(workerCtx)
		}()
	}

	if consumerMgr != nil {
		consumerMgr.Start(workerCtx)
	}

	shutdown := func() {
		slog.Info("Shutting down Profile Bounded Context background workers...")
		cancelWorkers()
		if consumerMgr != nil {
			consumerMgr.Wait()
		}
		wg.Wait()
		if kafkaPub != nil {
			_ = kafkaPub.Close()
		}
		slog.Info("Profile Bounded Context background workers stopped.")
	}

	grpcHandler := profileGRPC.NewGRPCHandler(
		saveHealthProfileHandler,
		updateProfileHandler,
		updateIdentityHandler,
		logPeriodicMetricsHandler,
		reportInjuryHandler,
		recoverInjuryHandler,
		getProfileHandler,
		getBodyMetricsHistoryHandler,
		getInjuryHistoryHandler,
		replaceWorkoutSlotHandler,
		createProfileImageUploadHandler,
	)
	slog.Info("Profile Bounded Context initialized successfully.")
	return grpcHandler, shutdown, nil
}

// RegisterConnectHandler registers the ConnectRPC handler for the Profile module on a connect.Server.
func RegisterConnectHandler(
	server *connect.Server,
	grpcHandler *profileGRPC.GRPCHandler,
) string {
	connectHandler := profileGRPC.NewConnectProfileHandler(grpcHandler)
	profilev1serviceconnect.RegisterProfileServiceHandler(server, connectHandler)
	return "/" + profilev1serviceconnect.ProfileServiceName + "/"
}
