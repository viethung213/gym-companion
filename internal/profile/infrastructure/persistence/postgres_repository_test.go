//go:build unit

package persistence_test

import (
	"context"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/viethung213/gym-companion/internal/profile/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/profile/domain/derror"
	"github.com/viethung213/gym-companion/internal/profile/domain/entity"
	"github.com/viethung213/gym-companion/internal/profile/domain/vo"
	"github.com/viethung213/gym-companion/internal/profile/infrastructure/persistence"
	"gorm.io/gorm"
)

func setupTestDB(t *testing.T) *gorm.DB {
	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{
		SkipDefaultTransaction: true,
	})
	require.NoError(t, err)

	err = db.Exec("ATTACH DATABASE ':memory:' AS profile;").Error
	require.NoError(t, err)

	err = db.Exec(`
		CREATE TABLE profile.users (
			user_id TEXT PRIMARY KEY,
			full_name TEXT,
			avatar_url TEXT,
			date_of_birth DATETIME,
			gender TEXT,
			experience_level TEXT,
			goals BLOB,
			preferred_workout_times BLOB,
			available_equipment BLOB,
			preferred_muscle_groups BLOB,
			coach_style TEXT,
			target_weight_kg REAL,
			target_body_fat_percent REAL,
			completion_rate REAL,
			ai_coach_activated INTEGER,
			timezone TEXT NOT NULL DEFAULT 'UTC',
			preferred_locale TEXT NOT NULL DEFAULT 'en',
			height_cm REAL NOT NULL DEFAULT 0,
			onboarding_finished_at DATETIME,
			created_at DATETIME,
			updated_at DATETIME
		);
		CREATE TABLE profile.body_metrics (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			weight_kg REAL,
			height_cm REAL,
			body_fat_percent REAL,
			progress_photo_url TEXT,
			logged_at DATETIME
		);
		CREATE TABLE profile.injuries (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			region TEXT NOT NULL,
			muscle TEXT,
			side TEXT NOT NULL DEFAULT 'BOTH',
			severity TEXT NOT NULL,
			notes TEXT,
			reported_at DATETIME,
			is_recovered INTEGER,
			recovered_at DATETIME,
			created_at DATETIME,
			updated_at DATETIME
		);
		CREATE TABLE profile.outbox (
			id TEXT PRIMARY KEY,
			event_id TEXT UNIQUE NOT NULL,
			aggregate_type TEXT,
			aggregate_id TEXT,
			event_type TEXT NOT NULL,
			payload BLOB NOT NULL,
			partition_key TEXT NOT NULL,
			created_at DATETIME,
			published INTEGER DEFAULT 0,
			published_at DATETIME,
			status TEXT DEFAULT 'PENDING',
			locked_until DATETIME,
			retry_count INTEGER DEFAULT 0,
			max_retries INTEGER DEFAULT 3,
			last_error TEXT
		);
	`).Error
	require.NoError(t, err)

	return db
}

func TestPostgresUserProfileRepository(t *testing.T) {
	db := setupTestDB(t)
	repo := persistence.NewPostgresUserProfileRepository(db)
	outboxRepo := persistence.NewGormOutboxRepository(db)
	txManager := persistence.NewSQLTransactionManager(db)

	ctx := context.Background()

	// 1. Record Not Found Test
	_, err := repo.FindByUserID(ctx, "non-existent")
	assert.ErrorIs(t, err, derror.ErrProfileNotFound)

	// 2. Save and Update Profile
	dob := time.Date(1998, 5, 20, 0, 0, 0, 0, time.UTC)
	bio, err := vo.NewBiologicalMetricsWithDOB(72.0, 175.0, dob, "MALE")
	require.NoError(t, err)

	inj, err := entity.NewInjury("inj-101", vo.JointRegionShoulder, "", vo.BodySideBoth, vo.InjurySeverityModerate, "Rotator cuff pain", time.Now())
	require.NoError(t, err)

	p, err := aggregate.NewUserProfile(
		"user-infra-1",
		bio,
		"INTERMEDIATE",
		[]string{"MUSCLE_GAIN"},
		[]string{"MORNING"},
		[]vo.Equipment{vo.EquipmentDumbbell},
		[]vo.MuscleGroup{vo.MuscleGroupChest},
		"FRIENDLY",
		70.0,
		15.0,
		[]*entity.Injury{inj},
	)
	require.NoError(t, err)

	tz, err := vo.ParseTimezone("Asia/Ho_Chi_Minh")
	require.NoError(t, err)
	p.SetTimezone(tz)

	// Save inside transaction
	err = txManager.WithTransaction(ctx, func(txCtx context.Context) error {
		return repo.Save(txCtx, p)
	})
	require.NoError(t, err)

	// UpdateProfile call
	err = repo.UpdateProfile(ctx, p)
	require.NoError(t, err)

	// FindByUserID
	fetched, err := repo.FindByUserID(ctx, "user-infra-1")
	require.NoError(t, err)
	assert.Equal(t, "user-infra-1", fetched.UserID())
	assert.Equal(t, 72.0, fetched.BiologicalMetrics().WeightKg())
	assert.Equal(t, 175.0, fetched.BiologicalMetrics().HeightCm())
	assert.Equal(t, "Asia/Ho_Chi_Minh", fetched.Timezone().String())
	assert.Len(t, fetched.Injuries(), 1)
	assert.Equal(t, vo.JointRegionShoulder, fetched.Injuries()[0].Region())
	assert.False(t, fetched.Injuries()[0].IsRecovered())

	// Recover injury and update in db via surgical RecoverInjury
	recTime := time.Now()
	err = fetched.RecoverInjury("inj-101", recTime)
	require.NoError(t, err)
	err = repo.RecoverInjury(ctx, "user-infra-1", "inj-101")
	require.NoError(t, err)

	// FindByUserID must still reconstitute recovered injury
	fetchedAfterRecover, err := repo.FindByUserID(ctx, "user-infra-1")
	require.NoError(t, err)
	assert.Len(t, fetchedAfterRecover.Injuries(), 1)
	assert.True(t, fetchedAfterRecover.Injuries()[0].IsRecovered())

	// FindBodyMetricsHistory
	metricsHist, err := repo.FindBodyMetricsHistory(ctx, "user-infra-1")
	require.NoError(t, err)
	assert.NotEmpty(t, metricsHist)

	// FindInjuryHistory
	injuriesHist, err := repo.FindInjuryHistory(ctx, "user-infra-1")
	require.NoError(t, err)
	assert.Len(t, injuriesHist, 1)

	// Outbox Save & Fetch
	record := &persistence.OutboxModel{
		ID:           "out-1",
		EventID:      "evt-1",
		EventType:    "ProfileCompleted",
		Payload:      []byte(`{"user_id":"user-infra-1"}`),
		PartitionKey: "user-infra-1",
		CreatedAt:    time.Now(),
	}
	err = db.Create(record).Error
	require.NoError(t, err)

	unpub, err := outboxRepo.FetchUnpublished(ctx, 10)
	require.NoError(t, err)
	assert.Len(t, unpub, 1)

	err = outboxRepo.MarkAsPublished(ctx, []string{"out-1"})
	require.NoError(t, err)

	unpubAfter, err := outboxRepo.FetchUnpublished(ctx, 10)
	require.NoError(t, err)
	assert.Len(t, unpubAfter, 0)
}

func TestMapper_ToDomainAggregate_EdgeCases(t *testing.T) {
	// Test unmarshal errors and fallback in ToDomainAggregate
	userModel := &persistence.UserProfileModel{
		UserID:                "user-mapper-1",
		Gender:                "FEMALE",
		Goals:                 []byte(`invalid-json-goals`),
		PreferredWorkoutTimes: []byte(`["MORNING"]`),
		AvailableEquipment:    []byte(`["OTHER"]`),
		PreferredMuscleGroups: []byte(`["QUADRICEPS"]`),
	}

	_, err := persistence.ToDomainAggregate(userModel, nil, nil)
	assert.Error(t, err)

	userModel2 := &persistence.UserProfileModel{
		UserID:                "user-mapper-2",
		Gender:                "FEMALE",
		Goals:                 []byte(`["FAT_LOSS"]`),
		PreferredWorkoutTimes: []byte(`invalid-json-times`),
	}

	_, err = persistence.ToDomainAggregate(userModel2, nil, nil)
	assert.Error(t, err)

	// Invalid periodic metric
	badMetric := &persistence.BodyMetricModel{ID: ""}
	_, err = persistence.ToDomainAggregate(userModel, []*persistence.BodyMetricModel{badMetric}, nil)
	assert.Error(t, err)
}

func TestRepository_HeightLivesOnUsers(t *testing.T) {
	db := setupTestDB(t)
	repo := persistence.NewPostgresUserProfileRepository(db)
	ctx := context.Background()

	p, err := aggregate.NewBlankUserProfile("user-height-only", time.Now())
	require.NoError(t, err)
	bio, err := vo.NewBiologicalMetrics(0, 182, 0, "")
	require.NoError(t, err)
	require.NoError(t, p.UpdateProfile(bio, "", nil, nil, nil, nil, "", 0, 0))
	finished := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	p.FinishOnboarding(finished)
	require.NoError(t, repo.Save(ctx, p))

	got, err := repo.FindByUserID(ctx, "user-height-only")
	require.NoError(t, err)
	assert.Equal(t, 182.0, got.BiologicalMetrics().HeightCm(), "height is kept without a weight row")
	assert.Zero(t, got.BiologicalMetrics().WeightKg())
	assert.True(t, finished.Equal(got.OnboardingFinishedAt()))
	assert.Empty(t, got.CoachStyle())
}

func TestRepository_CreateIfAbsentKeepsExisting(t *testing.T) {
	db := setupTestDB(t)
	repo := persistence.NewPostgresUserProfileRepository(db)
	ctx := context.Background()

	saved, err := aggregate.NewBlankUserProfile("user-race", time.Now())
	require.NoError(t, err)
	require.NoError(t, saved.UpdateProfile(vo.BiologicalMetrics{}, "ADVANCED", nil, nil, nil, nil, "", 0, 0))
	require.NoError(t, repo.Save(ctx, saved))

	late, err := aggregate.NewBlankUserProfile("user-race", time.Now())
	require.NoError(t, err)
	require.NoError(t, repo.CreateIfAbsent(ctx, late))

	got, err := repo.FindByUserID(ctx, "user-race")
	require.NoError(t, err)
	assert.Equal(t, "ADVANCED", got.ExperienceLevel(), "a late registration event keeps onboarding data")
}

func TestRepository_UpdateProfilePersistsBodyMetrics(t *testing.T) {
	db := setupTestDB(t)
	repo := persistence.NewPostgresUserProfileRepository(db)
	ctx := context.Background()

	dob := time.Date(1998, 5, 20, 0, 0, 0, 0, time.UTC)
	bio, err := vo.NewBiologicalMetricsWithDOB(70.0, 175.0, dob, "MALE")
	require.NoError(t, err)

	p, err := aggregate.NewUserProfile("user-upd-metrics", bio, "INTERMEDIATE", nil, nil, nil, nil, "", 0, 0, nil)
	require.NoError(t, err)
	require.NoError(t, repo.Save(ctx, p))

	// 1. Update both weight and body fat via UpdateProfile
	loaded, err := repo.FindByUserID(ctx, "user-upd-metrics")
	require.NoError(t, err)

	newBio, err := vo.NewBiologicalMetrics(75.5, 0, 0, "")
	require.NoError(t, err)
	require.NoError(t, loaded.UpdateProfile(newBio, "", nil, nil, nil, nil, "", 0, 0, 19.2))
	require.NoError(t, repo.UpdateProfile(ctx, loaded))

	afterWeightUpdate, err := repo.FindByUserID(ctx, "user-upd-metrics")
	require.NoError(t, err)
	assert.Equal(t, 75.5, afterWeightUpdate.BiologicalMetrics().WeightKg())
	require.Len(t, afterWeightUpdate.PeriodicMetrics(), 1)
	assert.Equal(t, 19.2, afterWeightUpdate.PeriodicMetrics()[0].BodyFatPercent())

	// 2. Update only body fat via UpdateProfile
	require.NoError(t, afterWeightUpdate.UpdateProfile(vo.BiologicalMetrics{}, "", nil, nil, nil, nil, "", 0, 0, 17.8))
	require.NoError(t, repo.UpdateProfile(ctx, afterWeightUpdate))

	afterBodyFatOnly, err := repo.FindByUserID(ctx, "user-upd-metrics")
	require.NoError(t, err)
	assert.Equal(t, 75.5, afterBodyFatOnly.BiologicalMetrics().WeightKg())
	require.Len(t, afterBodyFatOnly.PeriodicMetrics(), 1)
	assert.Equal(t, 17.8, afterBodyFatOnly.PeriodicMetrics()[0].BodyFatPercent())
}
