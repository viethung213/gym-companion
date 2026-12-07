package worker_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/nutrition/application/command"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/nutrition/infrastructure/worker"
)

// stubTodayPlan answers per user: an error, ErrProfileNotReadyForMenu, or a menu.
type stubTodayPlan struct {
	mu    sync.Mutex
	errs  map[string]error
	calls []string
}

func (s *stubTodayPlan) Handle(_ context.Context, userID string) (*aggregate.NutritionPlan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, userID)
	return nil, s.errs[userID]
}

// mockPlanRepo là stub triển khai repository.NutritionPlanRepository cho worker test.
type mockPlanRepo struct {
	activeUsers []string
}

func (m *mockPlanRepo) FindActiveUserIDs(_ context.Context, _ int) ([]string, error) {
	return m.activeUsers, nil
}

func (m *mockPlanRepo) FindByUserIDAndDate(_ context.Context, _ string, _ time.Time) (*aggregate.NutritionPlan, error) {
	return nil, nil
}

func (m *mockPlanRepo) FindByUserIDAndDates(_ context.Context, _ string, _ []time.Time) ([]*aggregate.NutritionPlan, error) {
	return nil, nil
}

func (m *mockPlanRepo) Save(_ context.Context, _ *aggregate.NutritionPlan) error   { return nil }
func (m *mockPlanRepo) Update(_ context.Context, _ *aggregate.NutritionPlan) error { return nil }
func (m *mockPlanRepo) FindPlansForDate(_ context.Context, _ time.Time) ([]*aggregate.NutritionPlan, error) {
	return nil, nil
}
func (m *mockPlanRepo) GetUserMealSchedules(_ context.Context, _ string) (map[string]string, error) {
	return nil, nil
}
func (m *mockPlanRepo) SaveUserMealSchedules(_ context.Context, _ string, _ map[string]string) error {
	return nil
}

type mockCronCoordinatorForWorker struct {
	tasks       map[string][]string
	claimed     map[string]bool
	completed   map[string]bool
	mu          sync.Mutex
	ensureCalls int
}

func newMockCronCoordinatorForWorker() *mockCronCoordinatorForWorker {
	return &mockCronCoordinatorForWorker{
		tasks:     make(map[string][]string),
		claimed:   make(map[string]bool),
		completed: make(map[string]bool),
	}
}

func (m *mockCronCoordinatorForWorker) EnsureTaskSet(_ context.Context, jobName, targetDate string, loaderFn func() ([]string, error)) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureCalls++
	key := jobName + ":" + targetDate
	if list, ok := m.tasks[key]; ok {
		return list, nil
	}
	users, err := loaderFn()
	if err != nil {
		return nil, err
	}
	m.tasks[key] = users
	return users, nil
}

func (m *mockCronCoordinatorForWorker) TryClaimUser(_ context.Context, jobName, targetDate, userID string, _ time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := jobName + ":" + targetDate + ":" + userID
	if m.completed[key] || m.claimed[key] {
		return false, nil
	}
	m.claimed[key] = true
	return true, nil
}

func (m *mockCronCoordinatorForWorker) CompleteUser(_ context.Context, jobName, targetDate, userID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := jobName + ":" + targetDate + ":" + userID
	m.completed[key] = true
	delete(m.claimed, key)
	return nil
}

func (m *mockCronCoordinatorForWorker) ReleaseUserLock(_ context.Context, jobName, targetDate, userID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := jobName + ":" + targetDate + ":" + userID
	delete(m.claimed, key)
	return nil
}

func TestNewDailyMenuCronWorker_AcceptsNilDependencies(t *testing.T) {
	t.Parallel()

	if w := worker.NewDailyMenuCronWorker(nil, nil, nil, 5, 0); w == nil {
		t.Fatal("expected non-nil worker")
	}
}

func TestNextDailyTarget(t *testing.T) {
	t.Parallel()

	// 1. Bây giờ là 03:00 sáng -> Mục tiêu 05:00 sáng hôm nay
	morning3am := time.Date(2026, 11, 18, 3, 0, 0, 0, time.UTC)
	targetToday := worker.NextDailyTarget(morning3am, 5, 0)
	if targetToday.Day() != 18 || targetToday.Hour() != 5 || targetToday.Minute() != 0 {
		t.Fatalf("expected today 05:00, got %v", targetToday)
	}

	// 2. Bây giờ là 07:00 sáng (đã qua 05:00) -> Mục tiêu 05:00 sáng ngày mai
	morning7am := time.Date(2026, 11, 18, 7, 0, 0, 0, time.UTC)
	targetTomorrow := worker.NextDailyTarget(morning7am, 5, 0)
	if targetTomorrow.Day() != 19 || targetTomorrow.Hour() != 5 || targetTomorrow.Minute() != 0 {
		t.Fatalf("expected tomorrow 05:00, got %v", targetTomorrow)
	}
}

func TestDailyMenuCronWorker_RunOnce_NilCoordinatorReturnsError(t *testing.T) {
	t.Parallel()

	planRepo := &mockPlanRepo{activeUsers: []string{"user-1"}}
	w := worker.NewDailyMenuCronWorker(&stubTodayPlan{}, planRepo, nil, 5, 0)

	_, _, err := w.RunOnce(context.Background())
	if err == nil {
		t.Fatal("expected error when coordinator is nil, got nil")
	}
}

func TestCron_SkipsUnreadyAndUnreadable(t *testing.T) {
	t.Parallel()

	plans := &stubTodayPlan{errs: map[string]error{
		"not-ready":  command.ErrProfileNotReadyForMenu,
		"unreadable": errors.New("profile service down"),
	}}
	coord := newMockCronCoordinatorForWorker()
	w := worker.NewDailyMenuCronWorker(plans, &mockPlanRepo{activeUsers: []string{"not-ready", "unreadable", "ready"}}, coord, 5, 0)

	success, failed, err := w.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if success != 1 || failed != 1 {
		t.Fatalf("success=%d failed=%d, want 1 and 1", success, failed)
	}
	day := time.Now().Format("2006-01-02")
	done := func(u string) bool { return coord.completed["daily_menu:"+day+":"+u] }
	if !done("ready") || !done("not-ready") {
		t.Error("ready and not-ready users must be done for today")
	}
	if done("unreadable") || coord.claimed["daily_menu:"+day+":unreadable"] {
		t.Error("an unreadable profile must be released for a retry")
	}
}

type panicOrBlockTodayPlan struct {
	panicUser string
	blockUser string
}

func (p *panicOrBlockTodayPlan) Handle(ctx context.Context, userID string) (*aggregate.NutritionPlan, error) {
	if userID == p.panicUser {
		panic("boom in daily menu task")
	}
	if userID == p.blockUser {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return nil, nil
}

func TestDailyMenuCronWorker_RecoversFromUserTaskPanic(t *testing.T) {
	t.Parallel()

	coord := newMockCronCoordinatorForWorker()
	w := worker.NewDailyMenuCronWorker(
		&panicOrBlockTodayPlan{panicUser: "bad-user"},
		&mockPlanRepo{activeUsers: []string{"bad-user", "good-user"}},
		coord,
		5, 0,
	)

	success, failed, err := w.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if success != 1 || failed != 1 {
		t.Fatalf("got success=%d failed=%d, want 1 and 1", success, failed)
	}
	day := time.Now().Format("2006-01-02")
	if coord.claimed["daily_menu:"+day+":bad-user"] {
		t.Error("lock for panicked user must be released")
	}
}

func TestDailyMenuCronWorker_EnforcesUserTaskTimeout(t *testing.T) {
	t.Parallel()

	coord := newMockCronCoordinatorForWorker()
	w := worker.NewDailyMenuCronWorker(
		&panicOrBlockTodayPlan{blockUser: "slow-user"},
		&mockPlanRepo{activeUsers: []string{"slow-user"}},
		coord,
		5, 0,
	).WithUserTaskTimeout(30 * time.Millisecond)

	success, failed, err := w.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if success != 0 || failed != 1 {
		t.Fatalf("got success=%d failed=%d, want 0 and 1", success, failed)
	}
	day := time.Now().Format("2006-01-02")
	if coord.claimed["daily_menu:"+day+":slow-user"] {
		t.Error("lock for timed-out user must be released")
	}
}
