package social

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/redis/go-redis/v9"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/social/v1/service/socialv1serviceconnect"
	"github.com/viethung213/gym-companion/internal/shared/database"
	sharedKafka "github.com/viethung213/gym-companion/internal/shared/kafka"
	sharedRedis "github.com/viethung213/gym-companion/internal/shared/redis"
	sharedStorage "github.com/viethung213/gym-companion/internal/shared/storage"
	"github.com/viethung213/gym-companion/internal/social/application/command"
	"github.com/viethung213/gym-companion/internal/social/application/port"
	"github.com/viethung213/gym-companion/internal/social/application/query"
	"github.com/viethung213/gym-companion/internal/social/domain/service"
	socialEvent "github.com/viethung213/gym-companion/internal/social/infrastructure/event"
	socialKafka "github.com/viethung213/gym-companion/internal/social/infrastructure/kafka"
	"github.com/viethung213/gym-companion/internal/social/infrastructure/persistence"
	socialRedis "github.com/viethung213/gym-companion/internal/social/infrastructure/redis"
	"github.com/viethung213/gym-companion/internal/social/infrastructure/worker"
	socialConsumer "github.com/viethung213/gym-companion/internal/social/transport/consumer"
	socialGRPC "github.com/viethung213/gym-companion/internal/social/transport/grpc"
)

type ModuleDeps struct {
	DB            *sql.DB
	KafkaRegistry *sharedKafka.Registry
	RedisClient   *redis.Client
}

func Initialize(ctx context.Context, deps ModuleDeps) (*socialGRPC.GRPCHandler, func(), error) {
	gormDB, err := database.OpenGorm(deps.DB, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("wrap social db pool in gorm: %w", err)
	}

	followRepo := persistence.NewGormFollowRepository(gormDB)
	feedItemRepo := persistence.NewGormFeedItemRepository(gormDB)
	interactionRepo := persistence.NewGormInteractionRepository(gormDB)
	outboxRepo := persistence.NewGormOutboxRepository(gormDB)
	outboxLogRepo := persistence.NewGormOutboxLogRepository(gormDB)
	txManager := persistence.NewSQLTransactionManager(gormDB)
	userSnapshotRepo := persistence.NewGormUserSnapshotRepository(gormDB)
	adminBrandStatsRepo := persistence.NewGormAdminBrandStatsRepository(gormDB)

	// Redis Adapters (Bloom filter, Trending pool cache, Debounce buffers & Notification deduplicator)
	var bloomFilter port.FeedBloomFilter
	var trendingCache port.TrendingPoolCache
	var reactionDebounceBuffer port.ReactionDebounceBuffer
	var followDebounceBuffer port.FollowDebounceBuffer
	var notifDeduplicator port.NotificationDeduplicator

	redisClient := deps.RedisClient
	if redisClient == nil {
		var rErr error
		redisClient, rErr = sharedRedis.GetRegistry().GetClient()
		if rErr != nil {
			log.Printf("Warning: failed to get redis client for social caching/debounce: %v", rErr)
		}
	}
	if redisClient != nil {
		bloomFilter = socialRedis.NewBloomFeedFilter(redisClient)
		trendingCache = socialRedis.NewTrendingPoolCache(redisClient)
		reactionDebounceBuffer = socialRedis.NewReactionDebounceBuffer(redisClient)
		followDebounceBuffer = socialRedis.NewFollowDebounceBuffer(redisClient)
		notifDeduplicator = socialRedis.NewNotificationDeduplicator(redisClient)
	}

	var outboxOpts []socialEvent.OutboxWriterOption
	if notifDeduplicator != nil {
		outboxOpts = append(outboxOpts, socialEvent.WithNotificationDeduplicator(notifDeduplicator))
	}
	eventRecorder := socialEvent.NewOutboxWriter(outboxRepo, outboxOpts...)

	// Command Handlers (with optional debounce buffer)
	var followOpts []command.FollowUserOption
	var unfollowOpts []command.UnfollowUserOption
	var reactOpts []command.ReactTargetOption
	if followDebounceBuffer != nil {
		followOpts = append(followOpts, command.WithFollowDebounceBuffer(followDebounceBuffer))
		unfollowOpts = append(unfollowOpts, command.WithUnfollowDebounceBuffer(followDebounceBuffer))
	}
	if reactionDebounceBuffer != nil {
		reactOpts = append(reactOpts, command.WithReactTargetDebounceBuffer(reactionDebounceBuffer))
	}

	followUserHandler := command.NewFollowUserHandler(followRepo, userSnapshotRepo, eventRecorder, txManager, followOpts...)
	unfollowUserHandler := command.NewUnfollowUserHandler(followRepo, userSnapshotRepo, txManager, unfollowOpts...)
	createPostHandler := command.NewCreatePostHandler(
		feedItemRepo,
		eventRecorder,
		txManager,
		command.WithCreatePostFollowRepo(followRepo),
		command.WithCreatePostUserSnapshotRepo(userSnapshotRepo),
	)
	deleteFeedItemHandler := command.NewDeleteFeedItemHandler(feedItemRepo, txManager)
	feedAccess := service.NewFeedAccess(feedItemRepo, followRepo)
	reactTargetHandler := command.NewReactTargetHandler(interactionRepo, feedItemRepo, feedAccess, userSnapshotRepo, eventRecorder, txManager, reactOpts...)
	addCommentHandler := command.NewAddCommentHandler(interactionRepo, feedItemRepo, feedAccess, userSnapshotRepo, eventRecorder, txManager)
	deleteCommentHandler := command.NewDeleteCommentHandler(interactionRepo, feedItemRepo, txManager)
	ingestWorkoutActivityHandler := command.NewIngestWorkoutActivityHandler(feedItemRepo, txManager)
	syncUserSnapshotHandler := command.NewSyncUserSnapshotHandler(userSnapshotRepo, txManager)
	updateUserRoleHandler := command.NewUpdateUserRoleHandler(userSnapshotRepo, txManager)

	// Query Handlers - using local social.users snapshot
	var feedOpts []query.GetActivityFeedOption
	if bloomFilter != nil {
		feedOpts = append(feedOpts, query.WithFeedBloomFilter(bloomFilter))
	}
	if trendingCache != nil {
		feedOpts = append(feedOpts, query.WithTrendingPoolCache(trendingCache))
	}
	feedOpts = append(feedOpts, query.WithSponsoredPosts(feedItemRepo))
	getActivityFeedHandler := query.NewGetActivityFeedHandler(
		followRepo, feedItemRepo, interactionRepo, userSnapshotRepo, feedOpts...,
	)
	getUserProfileFeedHandler := query.NewGetUserProfileFeedHandler(feedItemRepo, userSnapshotRepo, followRepo)
	getSocialSummaryHandler := query.NewGetSocialSummaryHandler(followRepo, feedItemRepo, userSnapshotRepo)
	getFollowersHandler := query.NewGetFollowersHandler(followRepo, userSnapshotRepo)
	getFollowingHandler := query.NewGetFollowingHandler(followRepo, userSnapshotRepo)
	listCommentsHandler := query.NewListCommentsHandler(interactionRepo, feedAccess, userSnapshotRepo)
	listReactionsHandler := query.NewListReactionsHandler(interactionRepo, feedAccess, userSnapshotRepo)
	searchUsersHandler := query.NewSearchUsersHandler(userSnapshotRepo, followRepo)
	searchPostsHandler := query.NewSearchPostsHandler(feedItemRepo, interactionRepo, userSnapshotRepo)

	// Transport Handler
	grpcHandler := socialGRPC.NewGRPCHandler(
		followUserHandler,
		unfollowUserHandler,
		createPostHandler,
		deleteFeedItemHandler,
		reactTargetHandler,
		addCommentHandler,
		deleteCommentHandler,
		getActivityFeedHandler,
		getUserProfileFeedHandler,
		getSocialSummaryHandler,
		getFollowersHandler,
		getFollowingHandler,
		listCommentsHandler,
		listReactionsHandler,
		searchUsersHandler,
		searchPostsHandler,
	).WithSponsoredPosts(socialGRPC.SponsoredHandlers{
		Create: command.NewCreateSponsoredPostHandler(feedItemRepo, userSnapshotRepo, eventRecorder, txManager, time.Now),
		Update: command.NewUpdateSponsoredPostHandler(feedItemRepo, userSnapshotRepo, txManager, time.Now),
		End:    command.NewEndSponsoredPostHandler(feedItemRepo, userSnapshotRepo, txManager, time.Now),
		List:   query.NewListMySponsoredPostsHandler(feedItemRepo, userSnapshotRepo, time.Now),
	}).WithGetFeedItem(query.NewGetFeedItemHandler(feedAccess, interactionRepo, userSnapshotRepo)).
		WithImageUpload(command.NewCreateImageUploadHandler(
			sharedStorage.NewS3Presigner(sharedStorage.S3ConfigFromEnv()).WithPrefix("social"),
		)).
		WithAdminBrandStats(socialGRPC.AdminBrandStatsHandlers{
			ListBrandEngagement:    query.NewAdminListBrandEngagementStatsHandler(adminBrandStatsRepo, time.Now),
			ListBrandSponsoredPost: query.NewAdminListBrandSponsoredPostStatsHandler(adminBrandStatsRepo, time.Now),
		})

	// Background workers (Kafka publisher & consumers)
	var kafkaPub *socialKafka.Publisher
	var consumerMgr *socialConsumer.ConsumerManager

	if deps.KafkaRegistry != nil {
		notifWriter, nErr := deps.KafkaRegistry.GetWriter("notification.events.normal-priority")
		if nErr != nil {
			log.Printf("Warning: failed to get kafka writer for notification topic: %v", nErr)
		} else if notifWriter != nil {
			kafkaPub = socialKafka.NewPublisher(notifWriter)
		}

		consumerMgr = socialConsumer.NewConsumerManager(
			deps.KafkaRegistry,
			outboxLogRepo,
			txManager,
			ingestWorkoutActivityHandler,
			syncUserSnapshotHandler,
			updateUserRoleHandler,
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

	if trendingCache != nil {
		trendingWorker := worker.NewTrendingPoolWorker(feedItemRepo, trendingCache, 5*time.Minute)
		wg.Add(1)
		go func() {
			defer wg.Done()
			trendingWorker.Start(workerCtx)
		}()
	}

	if reactionDebounceBuffer != nil {
		reactionWorker := worker.NewReactionDebounceWorker(
			reactionDebounceBuffer, interactionRepo, feedItemRepo, userSnapshotRepo, eventRecorder, txManager, 500*time.Millisecond,
		)
		wg.Add(1)
		go func() {
			defer wg.Done()
			reactionWorker.Start(workerCtx)
		}()
	}

	if followDebounceBuffer != nil {
		followWorker := worker.NewFollowDebounceWorker(
			followDebounceBuffer, followRepo, userSnapshotRepo, eventRecorder, txManager, 500*time.Millisecond,
		)
		wg.Add(1)
		go func() {
			defer wg.Done()
			followWorker.Start(workerCtx)
		}()
	}

	if consumerMgr != nil {
		consumerMgr.Start(workerCtx)
	}

	shutdown := func() {
		log.Println("Shutting down Social Bounded Context background workers...")
		cancelWorkers()
		if consumerMgr != nil {
			consumerMgr.Wait()
		}
		wg.Wait()
		log.Println("Social Bounded Context successfully shutdown.")
	}

	return grpcHandler, shutdown, nil
}

// RegisterConnectHandler registers the ConnectRPC handlers for the Social module on a connect.Server.
func RegisterConnectHandler(server *connect.Server, handler *socialGRPC.GRPCHandler) []string {
	socialv1serviceconnect.RegisterSocialServiceHandler(server, handler)
	socialv1serviceconnect.RegisterAdminSocialServiceHandler(server, handler)
	return []string{
		"/" + socialv1serviceconnect.SocialServiceName + "/",
		"/" + socialv1serviceconnect.AdminSocialServiceName + "/",
	}
}
