package persistence

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/viethung213/gym-companion/internal/shared/i18n"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/port"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/derror"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/repository"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PostgresWorkoutSessionRepository implements repository.WorkoutSessionRepository.
type PostgresWorkoutSessionRepository struct {
	db *gorm.DB
}

var _ repository.WorkoutSessionRepository = (*PostgresWorkoutSessionRepository)(nil)
var _ port.WorkoutStartRepository = (*PostgresWorkoutSessionRepository)(nil)

// NewPostgresWorkoutSessionRepository constructs repository.
func NewPostgresWorkoutSessionRepository(db *gorm.DB) *PostgresWorkoutSessionRepository {
	return &PostgresWorkoutSessionRepository{db: db}
}

func (r *PostgresWorkoutSessionRepository) Save(ctx context.Context, session *aggregate.WorkoutSession) error {
	db := GetDB(ctx, r.db)
	model := SessionToPersistence(session)

	var count int64
	if err := db.Model(&WorkoutSessionModel{}).Where("id = ?", model.ID).Count(&count).Error; err != nil {
		return fmt.Errorf("failed to check session existence: %w", err)
	}

	if count == 0 {
		err := db.Create(model).Error
		if err != nil {
			if errors.Is(err, gorm.ErrDuplicatedKey) || strings.Contains(err.Error(), "uq_workout_sessions_active_user") {
				return derror.ErrActiveSessionAlreadyExists
			}
			return fmt.Errorf("failed to save workout session: %w", err)
		}
	} else {
		oldVersion := session.Version()
		res := db.Model(&WorkoutSessionModel{}).
			Where("id = ? AND version = ?", model.ID, oldVersion).
			Updates(map[string]interface{}{
				"status":             model.Status,
				"total_sets":         model.TotalSets,
				"total_volume":       model.TotalVolume,
				"average_form_score": model.AverageFormScore,
				"average_rpe":        model.AverageRPE,
				"scheduled_at":       model.ScheduledAt,
				"started_at":         model.StartedAt,
				"ended_at":           model.EndedAt,
				"updated_at":         model.UpdatedAt,
				"version":            oldVersion + 1,
			})
		if res.Error != nil {
			return fmt.Errorf("failed to update workout session: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return derror.ErrOptimisticLocking
		}
	}

	for _, set := range model.Sets {
		result := db.Omit("Reps").Clauses(clause.OnConflict{
			UpdateAll: true,
			Where: clause.Where{Exprs: []clause.Expression{
				clause.Expr{SQL: "workout_set_logs.version < EXCLUDED.version"},
			}},
		}).Create(&set)
		if result.Error != nil {
			return fmt.Errorf("save set log: %w", result.Error)
		}
		if result.RowsAffected == 0 {
			continue
		}
		if err := db.Where("set_log_id = ?", set.ID).Delete(&RepLogModel{}).Error; err != nil {
			return fmt.Errorf("replace set rep logs: %w", err)
		}
		if len(set.Reps) > 0 {
			if err := db.Create(&set.Reps).Error; err != nil {
				return fmt.Errorf("failed to save rep logs: %w", err)
			}
		}
	}

	for _, sessErr := range model.Errors {
		if err := db.Clauses(clause.OnConflict{UpdateAll: true}).Create(&sessErr).Error; err != nil {
			return fmt.Errorf("failed to save session error: %w", err)
		}
	}

	return nil
}

func (r *PostgresWorkoutSessionRepository) FindByID(ctx context.Context, id string) (*aggregate.WorkoutSession, error) {
	db := GetDB(ctx, r.db)
	var model WorkoutSessionModel
	err := db.Preload("Sets.Reps").Preload("Errors").Take(&model, "id = ?", id).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to find session by id: %w", err)
	}
	return SessionToDomain(&model), nil
}

func (r *PostgresWorkoutSessionRepository) FindByIDForUpdate(ctx context.Context, id string) (*aggregate.WorkoutSession, error) {
	db := GetDB(ctx, r.db)
	var model WorkoutSessionModel
	err := db.Clauses(clause.Locking{Strength: "UPDATE"}).Preload("Sets.Reps").Preload("Errors").Take(&model, "id = ?", id).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to find session by id for update: %w", err)
	}
	return SessionToDomain(&model), nil
}

func (r *PostgresWorkoutSessionRepository) FindActiveSessionByUserID(ctx context.Context, userID string) (*aggregate.WorkoutSession, error) {
	db := GetDB(ctx, r.db)
	var model WorkoutSessionModel
	err := db.Preload("Sets.Reps").Preload("Errors").
		First(&model, "user_id = ? AND status = ?", userID, "IN_PROGRESS").Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to find active session: %w", err)
	}
	return SessionToDomain(&model), nil
}

func (r *PostgresWorkoutSessionRepository) FindInProgressBySoloMatchID(
	ctx context.Context, matchID string,
) ([]*aggregate.WorkoutSession, error) {
	if matchID == "" {
		return nil, nil
	}
	var models []WorkoutSessionModel
	err := GetDB(ctx, r.db).
		Where("solo_match_id = ? AND status = ?", matchID, "IN_PROGRESS").
		Find(&models).Error
	if err != nil {
		return nil, fmt.Errorf("failed to find solo match sessions: %w", err)
	}
	res := make([]*aggregate.WorkoutSession, len(models))
	for i := range models {
		res[i] = SessionToDomain(&models[i])
	}
	return res, nil
}

func (r *PostgresWorkoutSessionRepository) LockUserStart(ctx context.Context, userID string) error {
	if GetTx(ctx) == nil {
		return errors.New("workout start lock requires a transaction")
	}
	if err := GetDB(ctx, r.db).Exec(
		"SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", "workout-start:"+userID,
	).Error; err != nil {
		return fmt.Errorf("lock user workout start: %w", err)
	}
	return nil
}

func (r *PostgresWorkoutSessionRepository) FindPlanStartHistory(
	ctx context.Context, userID, planID string,
) ([]*aggregate.WorkoutSession, error) {
	var models []WorkoutSessionModel
	err := GetDB(ctx, r.db).Where("user_id = ? AND plan_id = ?", userID, planID).
		Order("created_at ASC, id ASC").Find(&models).Error
	if err != nil {
		return nil, fmt.Errorf("find workout sessions by plan: %w", err)
	}
	history := make([]*aggregate.WorkoutSession, 0, len(models))
	for i := range models {
		history = append(history, SessionToDomain(&models[i]))
	}
	return history, nil
}

func (r *PostgresWorkoutSessionRepository) FindTimedOutSessions(ctx context.Context, maxDurationMinutes int) ([]*aggregate.WorkoutSession, error) {
	db := GetDB(ctx, r.db)
	threshold := time.Now().UTC().Add(-time.Duration(maxDurationMinutes) * time.Minute)

	var models []WorkoutSessionModel
	err := db.Preload("Errors").
		Where("status = ? AND started_at <= ?", "IN_PROGRESS", threshold).
		Limit(100).
		Find(&models).Error
	if err != nil {
		return nil, fmt.Errorf("failed to find timed out sessions: %w", err)
	}

	res := make([]*aggregate.WorkoutSession, len(models))
	for i := range models {
		res[i] = SessionToDomain(&models[i])
	}
	return res, nil
}

func (r *PostgresWorkoutSessionRepository) FindSessionsWithCriticalInactivity(
	ctx context.Context,
	inactivityThreshold time.Duration,
) ([]*aggregate.WorkoutSession, error) {
	db := GetDB(ctx, r.db)
	cutoff := time.Now().UTC().Add(-inactivityThreshold)
	spanSeconds := int((inactivityThreshold * 6 / 10).Seconds())

	var models []WorkoutSessionModel
	err := db.Preload("Sets").Preload("Errors").
		Where(
			`status = ? AND EXISTS (
				SELECT 1 FROM workout_execution.session_errors se
				WHERE se.session_id = workout_execution.workout_sessions.id
				  AND (se.severity = 'CRITICAL'
				       OR se.error_code IN ('ERR_BAR_TRAPPED', 'ERR_FALL_DETECTED'))
				  AND se.timestamp >= ?
				GROUP BY se.session_id, se.error_code
				HAVING COUNT(*) >= 3
				   AND (MAX(se.timestamp) - MIN(se.timestamp) >= ? * INTERVAL '1 second')
			)`,
			"IN_PROGRESS", cutoff, spanSeconds,
		).
		Limit(100).
		Find(&models).Error
	if err != nil {
		return nil, fmt.Errorf("failed to find sessions with critical inactivity: %w", err)
	}

	res := make([]*aggregate.WorkoutSession, len(models))
	for i := range models {
		res[i] = SessionToDomain(&models[i])
	}
	return res, nil
}

func (r *PostgresWorkoutSessionRepository) FindHistoryByUserID(
	ctx context.Context,
	userID string,
	limit, offset int,
) ([]*aggregate.WorkoutSession, error) {
	if limit <= 0 {
		limit = 20
	} else if limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	db := GetDB(ctx, r.db)
	var models []WorkoutSessionModel
	err := db.
		Where("user_id = ? AND status = ?", userID, "COMPLETED").
		Order("started_at DESC").
		Limit(limit).Offset(offset).
		Find(&models).Error
	if err != nil {
		return nil, fmt.Errorf("failed to find workout history: %w", err)
	}

	res := make([]*aggregate.WorkoutSession, len(models))
	for i := range models {
		res[i] = SessionToDomain(&models[i])
	}
	return res, nil
}

// GetRecentVolumesForMuscleGroup implements service.SessionVolumeHistoryProvider.
func (r *PostgresWorkoutSessionRepository) GetRecentVolumesForMuscleGroup(
	ctx context.Context,
	userID, _ string,
	limit int,
) ([]float32, error) {
	db := GetDB(ctx, r.db)
	var models []WorkoutSessionModel
	err := db.Where("user_id = ? AND status = ?", userID, "COMPLETED").
		Order("ended_at DESC").Limit(limit).Find(&models).Error
	if err != nil {
		return nil, fmt.Errorf("failed to fetch recent session volumes: %w", err)
	}

	vols := make([]float32, len(models))
	for i := range models {
		vols[i] = models[i].TotalVolume
	}
	return vols, nil
}

// PostgresPersonalRecordRepository implements repository.PersonalRecordRepository.
type PostgresPersonalRecordRepository struct {
	db *gorm.DB
}

var _ repository.PersonalRecordRepository = (*PostgresPersonalRecordRepository)(nil)

// NewPostgresPersonalRecordRepository constructs repo.
func NewPostgresPersonalRecordRepository(db *gorm.DB) *PostgresPersonalRecordRepository {
	return &PostgresPersonalRecordRepository{db: db}
}

func (r *PostgresPersonalRecordRepository) Save(ctx context.Context, pr *aggregate.PersonalRecord) error {
	db := GetDB(ctx, r.db)
	model := PersonalRecordToPersistence(pr)
	err := db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "user_id"}, {Name: "exercise_id"}},
		DoUpdates: clause.Assignments(map[string]interface{}{
			"one_rep_max":   gorm.Expr("GREATEST(personal_records.one_rep_max, EXCLUDED.one_rep_max)"),
			"weight":        gorm.Expr("CASE WHEN EXCLUDED.one_rep_max > personal_records.one_rep_max THEN EXCLUDED.weight ELSE personal_records.weight END"),
			"reps":          gorm.Expr("CASE WHEN EXCLUDED.one_rep_max > personal_records.one_rep_max THEN EXCLUDED.reps ELSE personal_records.reps END"),
			"form_verified": gorm.Expr("CASE WHEN EXCLUDED.one_rep_max > personal_records.one_rep_max THEN EXCLUDED.form_verified ELSE personal_records.form_verified END"),
			"achieved_at":   gorm.Expr("CASE WHEN EXCLUDED.one_rep_max > personal_records.one_rep_max THEN EXCLUDED.achieved_at ELSE personal_records.achieved_at END"),
			"updated_at":    gorm.Expr("CASE WHEN EXCLUDED.one_rep_max > personal_records.one_rep_max THEN EXCLUDED.updated_at ELSE personal_records.updated_at END"),
		}),
	}).Create(model).Error
	if err != nil {
		return fmt.Errorf("failed to save personal record: %w", err)
	}
	return nil
}

func (r *PostgresPersonalRecordRepository) FindByUserIDAndExerciseID(
	ctx context.Context,
	userID, exerciseID string,
) (*aggregate.PersonalRecord, error) {
	db := GetDB(ctx, r.db)
	var model PersonalRecordModel
	err := db.Take(&model, "user_id = ? AND exercise_id = ?", userID, exerciseID).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to find personal record: %w", err)
	}
	return PersonalRecordToDomain(&model), nil
}

func (r *PostgresPersonalRecordRepository) FindByUserIDAndExerciseIDForUpdate(
	ctx context.Context,
	userID, exerciseID string,
) (*aggregate.PersonalRecord, error) {
	db := GetDB(ctx, r.db)
	var model PersonalRecordModel
	err := db.Clauses(clause.Locking{Strength: "UPDATE"}).
		First(&model, "user_id = ? AND exercise_id = ?", userID, exerciseID).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to find personal record for update: %w", err)
	}
	return PersonalRecordToDomain(&model), nil
}

func (r *PostgresPersonalRecordRepository) FindByUserIDAndExerciseIDs(
	ctx context.Context,
	userID string,
	exerciseIDs []string,
) ([]*aggregate.PersonalRecord, error) {
	db := GetDB(ctx, r.db)
	var models []PersonalRecordModel
	q := db.Where("user_id = ?", userID)
	if len(exerciseIDs) > 0 {
		q = q.Where("exercise_id IN ?", exerciseIDs)
	}
	err := q.Find(&models).Error
	if err != nil {
		return nil, fmt.Errorf("failed to find personal records: %w", err)
	}

	res := make([]*aggregate.PersonalRecord, len(models))
	for i := range models {
		res[i] = PersonalRecordToDomain(&models[i])
	}
	return res, nil
}

// PostgresMotionSpecificationRepository implements repository.MotionSpecificationRepository.
type PostgresMotionSpecificationRepository struct {
	db *gorm.DB
}

var _ repository.MotionSpecificationRepository = (*PostgresMotionSpecificationRepository)(nil)

// NewPostgresMotionSpecificationRepository constructs repo.
func NewPostgresMotionSpecificationRepository(db *gorm.DB) *PostgresMotionSpecificationRepository {
	return &PostgresMotionSpecificationRepository{db: db}
}

func (r *PostgresMotionSpecificationRepository) Save(ctx context.Context, spec *aggregate.MotionSpecification) error {
	db := GetDB(ctx, r.db)
	nameJSON, _ := i18n.ParseLocalizedText([]byte(spec.ExerciseName())).MarshalJSONB()

	model := &MotionSpecificationModel{
		ExerciseID:             spec.ExerciseID(),
		ExerciseName:           nameJSON,
		OnnxPoseURL:            spec.OnnxPoseURL(),
		OnnxReidURL:            spec.OnnxReidURL(),
		LocalRulesURL:          spec.LocalRulesURL(),
		DialogueEngineURL:      spec.DialogueEngineURL(),
		RecommendedCameraAngle: spec.RecommendedCameraAngle(),
		IsReady:                spec.IsReady(),
		CreatedAt:              spec.CreatedAt(),
		UpdatedAt:              spec.UpdatedAt(),
	}

	err := db.Clauses(clause.OnConflict{UpdateAll: true}).Create(model).Error
	if err != nil {
		return fmt.Errorf("failed to save motion spec: %w", err)
	}
	return nil
}

func (r *PostgresMotionSpecificationRepository) FindByExerciseID(ctx context.Context, exerciseID string) (*aggregate.MotionSpecification, error) {
	db := GetDB(ctx, r.db)
	var model MotionSpecificationModel
	err := db.Take(&model, "exercise_id = ?", exerciseID).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, derror.ErrMotionSpecNotFound
		}
		return nil, fmt.Errorf("failed to find motion specification: %w", err)
	}

	locale := i18n.FromContext(ctx)
	return aggregate.RestoreMotionSpecification(
		model.ExerciseID, i18n.ParseLocalizedText(model.ExerciseName).Resolve(locale), model.OnnxPoseURL, model.OnnxReidURL,
		model.LocalRulesURL, model.DialogueEngineURL, model.RecommendedCameraAngle, model.IsReady,
		model.CreatedAt, model.UpdatedAt,
	), nil
}

func (r *PostgresMotionSpecificationRepository) Delete(ctx context.Context, exerciseID string) error {
	db := GetDB(ctx, r.db)
	res := db.Delete(&MotionSpecificationModel{}, "exercise_id = ?", exerciseID)
	if res.Error != nil {
		return fmt.Errorf("failed to delete motion specification: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return derror.ErrMotionSpecNotFound
	}
	return nil
}

func (r *PostgresMotionSpecificationRepository) List(ctx context.Context, limit, offset int) ([]*aggregate.MotionSpecification, int, error) {
	if limit <= 0 {
		limit = 20
	} else if limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	db := GetDB(ctx, r.db)

	var total int64
	if err := db.Model(&MotionSpecificationModel{}).Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("failed to count motion specifications: %w", err)
	}

	var models []MotionSpecificationModel
	err := db.Limit(limit).Offset(offset).Order("exercise_id ASC").Find(&models).Error
	if err != nil {
		return nil, 0, fmt.Errorf("failed to list motion specifications: %w", err)
	}

	locale := i18n.FromContext(ctx)
	specs := make([]*aggregate.MotionSpecification, len(models))
	for i, m := range models {
		specs[i] = aggregate.RestoreMotionSpecification(
			m.ExerciseID, i18n.ParseLocalizedText(m.ExerciseName).Resolve(locale), m.OnnxPoseURL, m.OnnxReidURL,
			m.LocalRulesURL, m.DialogueEngineURL, m.RecommendedCameraAngle, m.IsReady,
			m.CreatedAt, m.UpdatedAt,
		)
	}

	return specs, int(total), nil
}

func (r *PostgresMotionSpecificationRepository) Search(ctx context.Context, keyword string, limit, offset int) ([]*aggregate.MotionSpecification, int, error) {
	if limit <= 0 {
		limit = 20
	} else if limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	db := GetDB(ctx, r.db)

	query := db.Model(&MotionSpecificationModel{})

	trimmedKW := strings.TrimSpace(keyword)
	if trimmedKW != "" {
		query = query.Where(
			"(exercise_name->>'en' ILIKE '%' || ? || '%' OR exercise_name->>'vi' ILIKE '%' || ? || '%')",
			trimmedKW, trimmedKW,
		)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("failed to count search motion specifications: %w", err)
	}

	var models []MotionSpecificationModel
	err := query.Limit(limit).Offset(offset).Order("exercise_id ASC").Find(&models).Error
	if err != nil {
		return nil, 0, fmt.Errorf("failed to search motion specifications: %w", err)
	}

	locale := i18n.FromContext(ctx)
	specs := make([]*aggregate.MotionSpecification, len(models))
	for i, m := range models {
		specs[i] = aggregate.RestoreMotionSpecification(
			m.ExerciseID, i18n.ParseLocalizedText(m.ExerciseName).Resolve(locale), m.OnnxPoseURL, m.OnnxReidURL,
			m.LocalRulesURL, m.DialogueEngineURL, m.RecommendedCameraAngle, m.IsReady,
			m.CreatedAt, m.UpdatedAt,
		)
	}

	return specs, int(total), nil
}

func (r *PostgresMotionSpecificationRepository) GetStats(ctx context.Context) (total int, activeRules int, activeVoice int, readySpecs int, err error) {
	db := GetDB(ctx, r.db)

	var totalCount int64
	if err := db.Model(&MotionSpecificationModel{}).Count(&totalCount).Error; err != nil {
		return 0, 0, 0, 0, fmt.Errorf("failed counting motion specs: %w", err)
	}

	var activeRulesCount int64
	if err := db.Model(&MotionSpecificationModel{}).Where("local_rules_url IS NOT NULL AND local_rules_url != ''").Count(&activeRulesCount).Error; err != nil {
		return 0, 0, 0, 0, fmt.Errorf("failed counting active rules: %w", err)
	}

	var activeVoiceCount int64
	if err := db.Model(&MotionSpecificationModel{}).Where("dialogue_engine_url IS NOT NULL AND dialogue_engine_url != ''").Count(&activeVoiceCount).Error; err != nil {
		return 0, 0, 0, 0, fmt.Errorf("failed counting active voice files: %w", err)
	}

	var readyCount int64
	if err := db.Model(&MotionSpecificationModel{}).Where("is_ready = ?", true).Count(&readyCount).Error; err != nil {
		return 0, 0, 0, 0, fmt.Errorf("failed counting ready specs: %w", err)
	}

	return int(totalCount), int(activeRulesCount), int(activeVoiceCount), int(readyCount), nil
}
