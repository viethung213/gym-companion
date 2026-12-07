package worker

import (
	"context"
	"errors"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/viethung213/gym-companion/internal/nutrition/application/command"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/nutrition/domain/repository"
)

const (
	// maxConcurrentAICalls giới hạn số lượng AI calls đồng thời lúc 5AM để tránh bottleneck.
	maxConcurrentAICalls = 10
	// activeUserWithinDays xác định user "hoạt động" là đã log bữa ăn trong 7 ngày qua.
	activeUserWithinDays = 7
	// defaultDailyTargetHour là giờ mặc định kích hoạt hằng ngày (05:00 sáng).
	defaultDailyTargetHour = 5
	// defaultDailyTargetMinute là phút mặc định kích hoạt (00).
	defaultDailyTargetMinute = 0
	// defaultUserLockTTL là thời hạn giữ lock Redis cho mỗi user trong 1 đợt cron.
	defaultUserLockTTL = 5 * time.Minute
	// defaultUserTaskTimeout là timeout trần xử lý 1 user (< defaultUserLockTTL để kịp release/complete lock).
	defaultUserTaskTimeout = 4*time.Minute + 30*time.Second
	// defaultCoordOpTimeout là timeout trần cho các thao tác Redis/DB điều phối.
	defaultCoordOpTimeout = 30 * time.Second
)

// DailyMenuCronWorker sinh thực đơn hằng ngày cho các user hoạt động.
type DailyMenuCronWorker struct {
	stopChan        chan struct{}
	stopOnce        sync.Once
	todayPlan       todayPlanEnsurer
	planRepo        repository.NutritionPlanRepository
	coordinator     repository.CronTaskCoordinator
	targetHour      int
	targetMinute    int
	userTaskTimeout time.Duration
}

// todayPlanEnsurer builds today's menu from the athlete's own profile.
type todayPlanEnsurer interface {
	Handle(ctx context.Context, userID string) (*aggregate.NutritionPlan, error)
}

// NewDailyMenuCronWorker khởi tạo DailyMenuCronWorker.
func NewDailyMenuCronWorker(
	todayPlan todayPlanEnsurer,
	planRepo repository.NutritionPlanRepository,
	coordinator repository.CronTaskCoordinator,
	targetHour, targetMinute int,
) *DailyMenuCronWorker {
	if targetHour < 0 || targetHour > 23 {
		targetHour = defaultDailyTargetHour
	}
	if targetMinute < 0 || targetMinute > 59 {
		targetMinute = defaultDailyTargetMinute
	}

	return &DailyMenuCronWorker{
		stopChan:        make(chan struct{}),
		todayPlan:       todayPlan,
		planRepo:        planRepo,
		coordinator:     coordinator,
		targetHour:      targetHour,
		targetMinute:    targetMinute,
		userTaskTimeout: defaultUserTaskTimeout,
	}
}

// WithUserTaskTimeout overrides the per-user execution timeout (must be > 0).
func (w *DailyMenuCronWorker) WithUserTaskTimeout(timeout time.Duration) *DailyMenuCronWorker {
	if timeout > 0 {
		w.userTaskTimeout = timeout
	}
	return w
}

// NextDailyTarget tính thời điểm targetHour:targetMinute tiếp theo tính từ mốc now.
func NextDailyTarget(now time.Time, targetHour, targetMinute int) time.Time {
	targetToday := time.Date(now.Year(), now.Month(), now.Day(), targetHour, targetMinute, 0, 0, now.Location())
	if now.Before(targetToday) {
		return targetToday
	}
	tomorrow := now.AddDate(0, 0, 1)
	return time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), targetHour, targetMinute, 0, 0, now.Location())
}

// DurationUntilNextRun trả về thời gian chờ tới lần kích hoạt tiếp theo.
func (w *DailyMenuCronWorker) DurationUntilNextRun(now time.Time) time.Duration {
	nextRun := NextDailyTarget(now, w.targetHour, w.targetMinute)
	dur := nextRun.Sub(now)
	if dur <= 0 {
		return 24 * time.Hour
	}
	return dur
}

// Start bắt đầu vòng lặp cron thức dậy đúng 1 lần vào targetHour:targetMinute mỗi ngày.
func (w *DailyMenuCronWorker) Start(ctx context.Context) error {
	slog.InfoContext(ctx, "DailyMenuCronWorker started — generates daily menus for active users",
		slog.Int("target_hour", w.targetHour),
		slog.Int("target_minute", w.targetMinute),
	)

	go func() {
		defer func() {
			if r := recover(); r != nil {
				slog.ErrorContext(ctx, "Panic recovered in DailyMenuCronWorker loop",
					slog.Any("panic", r),
					slog.String("stack", string(debug.Stack())),
				)
			}
		}()

		for {
			duration := w.DurationUntilNextRun(time.Now())
			slog.InfoContext(ctx, "DailyMenuCronWorker waiting for next run",
				slog.Duration("time_until_run", duration),
			)

			timer := time.NewTimer(duration)
			select {
			case <-timer.C:
				w.safeRunOnce(ctx)
			case <-w.stopChan:
				timer.Stop()
				return
			case <-ctx.Done():
				timer.Stop()
				return
			}
		}
	}()

	return nil
}

func (w *DailyMenuCronWorker) safeRunOnce(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			slog.ErrorContext(ctx, "Panic recovered in DailyMenuCronWorker.RunOnce",
				slog.Any("panic", r),
				slog.String("stack", string(debug.Stack())),
			)
		}
	}()
	_, _, _ = w.RunOnce(ctx)
}

// RunOnce lấy danh sách user hoạt động và sinh thực đơn song song với semaphore pool thông qua coordinator.
func (w *DailyMenuCronWorker) RunOnce(ctx context.Context) (successCount, failureCount int, err error) {
	slog.InfoContext(ctx, "DailyMenuCronWorker triggered, loading active users")

	if w.planRepo == nil || w.todayPlan == nil {
		slog.WarnContext(ctx, "DailyMenuCronWorker skipped: dependencies not configured")
		return 0, 0, errors.New("daily menu cron dependencies not configured")
	}

	if w.coordinator == nil {
		slog.ErrorContext(ctx, "DailyMenuCronWorker aborted: CronTaskCoordinator is required but nil")
		return 0, 0, errors.New("daily menu cron coordinator is nil")
	}

	targetDate := time.Now().Format("2006-01-02")
	ensureCtx, ensureCancel := context.WithTimeout(ctx, defaultCoordOpTimeout)
	activeUserIDs, err := w.coordinator.EnsureTaskSet(ensureCtx, "daily_menu", targetDate, func() ([]string, error) {
		return w.planRepo.FindActiveUserIDs(ensureCtx, activeUserWithinDays)
	})
	ensureCancel()
	if err != nil {
		slog.ErrorContext(ctx, "Failed to get active users in DailyMenuCronWorker", slog.String("error", err.Error()))
		return 0, 0, err
	}

	if len(activeUserIDs) == 0 {
		slog.InfoContext(ctx, "No active users found in past days, skipping menu generation", slog.Int("days", activeUserWithinDays))
		return 0, 0, nil
	}

	slog.InfoContext(ctx, "Starting daily menu generation",
		slog.Int("total_users", len(activeUserIDs)),
		slog.Int("max_concurrent", maxConcurrentAICalls),
	)

	semaphore := make(chan struct{}, maxConcurrentAICalls)
	var wg sync.WaitGroup
	var mu sync.Mutex
	successCount, failCount := 0, 0

	for _, userID := range activeUserIDs {
		wg.Add(1)
		semaphore <- struct{}{}

		go func(uid string) {
			var claimed bool
			defer wg.Done()
			defer func() { <-semaphore }()
			defer func() {
				if r := recover(); r != nil {
					slog.ErrorContext(ctx, "Panic recovered in DailyMenuCronWorker user task",
						slog.String("user_id", uid),
						slog.Any("panic", r),
						slog.String("stack", string(debug.Stack())),
					)
					mu.Lock()
					failCount++
					mu.Unlock()
					if claimed {
						relCtx, relCancel := context.WithTimeout(context.WithoutCancel(ctx), defaultCoordOpTimeout)
						_ = w.coordinator.ReleaseUserLock(relCtx, "daily_menu", targetDate, uid)
						relCancel()
					}
				}
			}()

			claimCtx, claimCancel := context.WithTimeout(ctx, defaultCoordOpTimeout)
			var claimErr error
			claimed, claimErr = w.coordinator.TryClaimUser(claimCtx, "daily_menu", targetDate, uid, defaultUserLockTTL)
			claimCancel()
			if claimErr != nil {
				slog.ErrorContext(ctx, "Failed to claim daily menu task for user",
					slog.String("user_id", uid),
					slog.String("error", claimErr.Error()),
				)
				return
			}
			if !claimed {
				// Another node is working on this user or user has already completed
				return
			}

			taskCtx, taskCancel := context.WithTimeout(ctx, w.userTaskTimeout)
			_, genErr := w.todayPlan.Handle(taskCtx, uid)
			taskCancel()

			coordCtx, coordCancel := context.WithTimeout(context.WithoutCancel(ctx), defaultCoordOpTimeout)
			defer coordCancel()

			mu.Lock()
			switch {
			case errors.Is(genErr, command.ErrProfileNotReadyForMenu):
				// Nothing real to build from: done for today, never a menu from assumed numbers.
				_ = w.coordinator.CompleteUser(coordCtx, "daily_menu", targetDate, uid)
			case genErr != nil:
				failCount++
				slog.ErrorContext(ctx, "Failed to generate daily plan for user", slog.String("user_id", uid), slog.String("error", genErr.Error()))
				_ = w.coordinator.ReleaseUserLock(coordCtx, "daily_menu", targetDate, uid)
			default:
				successCount++
				_ = w.coordinator.CompleteUser(coordCtx, "daily_menu", targetDate, uid)
			}
			mu.Unlock()
		}(userID)
	}

	wg.Wait()
	slog.InfoContext(ctx, "DailyMenuCronWorker completed",
		slog.Int("success", successCount),
		slog.Int("failed", failCount),
		slog.Int("total", len(activeUserIDs)),
	)

	return successCount, failCount, nil
}

// Stop dừng cron worker.
func (w *DailyMenuCronWorker) Stop() {
	w.stopOnce.Do(func() { close(w.stopChan) })
}
