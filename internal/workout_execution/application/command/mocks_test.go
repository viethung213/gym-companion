package command_test

import (
	"context"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/application/port"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/repository"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
)

// Helper constructors for test mocks.
func newMockSessionRepo(tb testing.TB) *mockSessionRepo {
	tb.Helper()
	return &mockSessionRepo{}
}

func newMockPRRepo(tb testing.TB) *mockPRRepo {
	tb.Helper()
	return &mockPRRepo{}
}

func newMockTxManager(tb testing.TB) *mockTxManager {
	tb.Helper()
	return &mockTxManager{}
}

func newMockOutboxWriter(tb testing.TB) *mockOutboxWriter {
	tb.Helper()
	return &mockOutboxWriter{}
}

type mockSessionRepo struct {
	session       *aggregate.WorkoutSession
	activeSession *aggregate.WorkoutSession
	planSession   *aggregate.WorkoutSession
	lockErr       error
	findErr       error
	saveErr       error
	saveCalls     int
	historyErr    error
	timedOutErr   error
	recentVolsErr error
	recentVols    []float32
	lockCalls     int
}

var _ repository.WorkoutSessionRepository = (*mockSessionRepo)(nil)

func (m *mockSessionRepo) Save(ctx context.Context, session *aggregate.WorkoutSession) error {
	m.saveCalls++
	return m.saveErr
}

func (m *mockSessionRepo) FindByID(ctx context.Context, id string) (*aggregate.WorkoutSession, error) {
	if m.findErr != nil {
		return nil, m.findErr
	}
	return m.session, nil
}

func (m *mockSessionRepo) FindByIDForUpdate(ctx context.Context, id string) (*aggregate.WorkoutSession, error) {
	m.lockCalls++
	if m.findErr != nil {
		return nil, m.findErr
	}
	return m.session, nil
}

func (m *mockSessionRepo) FindInProgressBySoloMatchID(context.Context, string) ([]*aggregate.WorkoutSession, error) {
	return nil, nil
}

func (m *mockSessionRepo) FindActiveSessionByUserID(ctx context.Context, userID string) (*aggregate.WorkoutSession, error) {
	if m.findErr != nil {
		return nil, m.findErr
	}
	return m.activeSession, nil
}

func (m *mockSessionRepo) LockUserStart(context.Context, string) error { return m.lockErr }

func (m *mockSessionRepo) FindPlanStartHistory(context.Context, string, string) ([]*aggregate.WorkoutSession, error) {
	if m.planSession != nil {
		return []*aggregate.WorkoutSession{m.planSession}, m.historyErr
	}
	return nil, m.historyErr
}

func (m *mockSessionRepo) FindTimedOutSessions(ctx context.Context, maxDurationMinutes int) ([]*aggregate.WorkoutSession, error) {
	if m.timedOutErr != nil {
		return nil, m.timedOutErr
	}
	if m.session != nil {
		return []*aggregate.WorkoutSession{m.session}, nil
	}
	return nil, nil
}

func (m *mockSessionRepo) FindHistoryByUserID(ctx context.Context, userID string, limit, offset int) ([]*aggregate.WorkoutSession, error) {
	if m.historyErr != nil {
		return nil, m.historyErr
	}
	if m.session != nil {
		return []*aggregate.WorkoutSession{m.session}, nil
	}
	return nil, nil
}

func (m *mockSessionRepo) FindSessionsWithCriticalInactivity(ctx context.Context, threshold time.Duration) ([]*aggregate.WorkoutSession, error) {
	if m.session != nil {
		return []*aggregate.WorkoutSession{m.session}, nil
	}
	return nil, nil
}

func (m *mockSessionRepo) GetRecentSessionVolumes(ctx context.Context, userID string, limit int) ([]float32, error) {
	if m.recentVolsErr != nil {
		return nil, m.recentVolsErr
	}
	return m.recentVols, nil
}

type mockPRRepo struct {
	pr      *aggregate.PersonalRecord
	findErr error
	saveErr error
	saved   []*aggregate.PersonalRecord
}

var _ repository.PersonalRecordRepository = (*mockPRRepo)(nil)

func (m *mockPRRepo) Save(ctx context.Context, pr *aggregate.PersonalRecord) error {
	if m.saveErr == nil {
		m.saved = append(m.saved, pr)
	}
	return m.saveErr
}

func (m *mockPRRepo) FindByUserIDAndExerciseID(ctx context.Context, userID, exerciseID string) (*aggregate.PersonalRecord, error) {
	if m.findErr != nil {
		return nil, m.findErr
	}
	return m.pr, nil
}

func (m *mockPRRepo) FindByUserIDAndExerciseIDForUpdate(ctx context.Context, userID, exerciseID string) (*aggregate.PersonalRecord, error) {
	if m.findErr != nil {
		return nil, m.findErr
	}
	return m.pr, nil
}

func (m *mockPRRepo) FindByUserIDAndExerciseIDs(ctx context.Context, userID string, exerciseIDs []string) ([]*aggregate.PersonalRecord, error) {
	if m.findErr != nil {
		return nil, m.findErr
	}
	if m.pr != nil {
		return []*aggregate.PersonalRecord{m.pr}, nil
	}
	return nil, nil
}

type mockPlanClient struct {
	exists bool
	err    error
}

func (m *mockPlanClient) GetPlanStartStatus(ctx context.Context, userID, planID string) (port.PlanStartStatus, error) {
	if m.exists {
		return port.PlanPending, m.err
	}
	return port.PlanCannotStart, m.err
}

type mockExerciseClient struct {
	exercises vo.CatalogExercises
	err       error
	// calls records the ids of each lookup.
	calls [][]string
	// onLookup runs at each lookup, before it answers.
	onLookup func()
}

func (m *mockExerciseClient) LookupExercises(ctx context.Context, exerciseIDs []string) (vo.CatalogExercises, error) {
	m.calls = append(m.calls, exerciseIDs)
	if m.onLookup != nil {
		m.onLookup()
	}
	if m.err != nil {
		return nil, m.err
	}
	found := make(vo.CatalogExercises)
	for _, id := range exerciseIDs {
		if exercise, ok := m.exercises[id]; ok {
			found[id] = exercise
		}
	}
	return found, nil
}

type mockUserClient struct {
	err error
}

func (m *mockUserClient) UpdateBodyWeight(ctx context.Context, userID string, weightKg float32) error {
	return m.err
}

type mockTxManager struct {
	err error
}

func (m *mockTxManager) WithTransaction(ctx context.Context, fn func(ctx context.Context) error) error {
	if m.err != nil {
		return m.err
	}
	return fn(ctx)
}

type mockEventRecorder struct {
	err          error
	writtenCount int
	events       []any
}

func (m *mockEventRecorder) RecordEvents(ctx context.Context, events []any) error {
	if m.err != nil {
		return m.err
	}
	m.events = append(m.events, events...)
	m.writtenCount += len(events)
	return nil
}

func (m *mockEventRecorder) WriteEvents(ctx context.Context, aggregateType, aggregateID string, events []any) error {
	return m.RecordEvents(ctx, events)
}

type mockOutboxWriter = mockEventRecorder
