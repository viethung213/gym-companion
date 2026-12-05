package test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/viethung213/gym-companion/internal/gamification/application/command"
	"github.com/viethung213/gym-companion/internal/gamification/application/service"
	"github.com/viethung213/gym-companion/internal/gamification/domain/aggregate"
	eventstore "github.com/viethung213/gym-companion/internal/gamification/infrastructure/event"
	"github.com/viethung213/gym-companion/internal/gamification/infrastructure/persistence"
	"github.com/viethung213/gym-companion/internal/gamification/infrastructure/worker"
	"github.com/viethung213/gym-companion/internal/shared/database"
)

type daySource struct {
	active map[string][]service.PendingActivity
	err    error
}

func (s *daySource) Activities(_ context.Context, userID string, start, _ time.Time) ([]service.PendingActivity, error) {
	return s.active[userID+"/"+start.Format(time.DateOnly)], s.err
}

type shopFixture struct {
	db      *sql.DB
	streaks *persistence.GormUserStreakRepository
	inbox   *persistence.ActivityInbox
	shop    *service.Shop
	days    *service.StreakDays
	ingest  *service.ActivityIngestionCoordinator
	source  *daySource
}

func newShopFixture(t *testing.T) *shopFixture {
	t.Helper()
	dsn := os.Getenv("FITAI_SHOP_TEST_POSTGRES")
	if dsn == "" {
		t.Skip("set FITAI_SHOP_TEST_POSTGRES to a disposable PostgreSQL database")
	}
	db := isolatedShopDatabase(t, dsn)
	mustShop(t, database.RunAutoMigrations(t.Context(), db, "core"))
	gormDB, err := database.OpenGorm(db, nil)
	mustShop(t, err)
	tx := persistence.NewSQLTransactionManager(gormDB)
	streaks := persistence.NewGormUserStreakRepository(gormDB)
	wallets := persistence.NewGormUserWalletRepository(gormDB)
	outbox := eventstore.NewOutboxWriter(persistence.NewGormOutboxRepository(gormDB))
	awards := command.NewAwardCoinsHandler(wallets, tx, outbox)
	shop := service.NewShop(streaks, persistence.NewShopRepository(gormDB),
		command.NewSpendCoinsHandler(wallets, tx, outbox), awards, tx)
	source := &daySource{active: make(map[string][]service.PendingActivity)}
	days := service.NewStreakDays(streaks, tx, outbox, shop, source, persistence.NewStreakResolutions(gormDB))
	record := command.NewRecordStreakActivityHandler(streaks, tx, outbox).WithDayCloser(days)
	xp := persistence.NewGormUserXpRepository(gormDB)
	ingest := service.NewActivityIngestionCoordinator(
		command.NewProcessWorkoutXpHandler(xp, tx, outbox), record, nil, tx, outbox,
	).WithBadgeHandler(nil).
		WithNutritionAndPRHandlers(command.NewProcessNutritionXpHandler(xp, tx, outbox), nil).
		WithWalletRewarder(awards)
	return &shopFixture{
		db: db, streaks: streaks, inbox: persistence.NewActivityInbox(gormDB),
		shop: shop, days: days, ingest: ingest, source: source,
	}
}

func isolatedShopDatabase(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	config, err := pgx.ParseConfig(dsn)
	mustShop(t, err)
	admin := stdlib.OpenDB(*config)
	t.Cleanup(func() { _ = admin.Close() })
	name := "fitai_shop_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	identifier := pgx.Identifier{name}.Sanitize()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	_, err = admin.ExecContext(ctx, "CREATE DATABASE "+identifier)
	mustShop(t, err)
	isolated := config.Copy()
	isolated.Database = name
	db := stdlib.OpenDB(*isolated)
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := admin.ExecContext(ctx, "DROP DATABASE "+identifier); err != nil {
			t.Errorf("drop test database %s: %v", name, err)
		}
	})
	return db
}

func (f *shopFixture) seed(t *testing.T, days int32, date string, balance int) string {
	t.Helper()
	id := uuid.NewString()
	ctx := t.Context()
	mustShop(t, f.streaks.Save(ctx, aggregate.ReconstituteUserStreak(id, days, days, date, time.Now())))
	_, err := f.db.ExecContext(ctx, "INSERT INTO gamification.user_wallet(user_id,balance) VALUES ($1,$2)", id, balance)
	mustShop(t, err)
	return id
}

func TestPostgresShopRedeemsAtomicallyAndSharesAppearance(t *testing.T) {
	f := newShopFixture(t)
	ctx := t.Context()
	user := f.seed(t, 0, "", 100)
	other := f.seed(t, 0, "", 0)
	if _, err := f.shop.SetFrame(ctx, other, "relay"); !errors.Is(err, service.ErrFrameNotOwned) {
		t.Fatalf("SetFrame without ownership got %v, want ErrFrameNotOwned", err)
	}
	key := uuid.NewString()
	var wg sync.WaitGroup
	receipts := make([]string, 2)
	errs := make([]error, 2)
	for i := range receipts {
		wg.Go(func() {
			receipts[i], errs[i] = f.shop.Redeem(ctx, user, "avatar-frame-relay", key, 50)
		})
	}
	wg.Wait()
	for _, err := range errs {
		mustShop(t, err)
	}
	if receipts[0] == "" || receipts[0] != receipts[1] {
		t.Fatalf("concurrent receipts got %v, want the same receipt", receipts)
	}
	if _, err := f.shop.Redeem(ctx, user, "streak-freeze", key, 30); !errors.Is(err, service.ErrShopReplay) {
		t.Fatalf("changed replay got %v, want ErrShopReplay", err)
	}
	items, _, balance, err := f.shop.Get(ctx, user)
	mustShop(t, err)
	if balance != 50 || !items[1].Owned {
		t.Fatalf("shop got balance %d and items %+v, want balance 50 and owned frame", balance, items)
	}
	equipped, err := f.shop.SetFrame(ctx, user, "relay")
	mustShop(t, err)
	appearances, err := f.shop.Appearances(ctx, []string{other, user})
	mustShop(t, err)
	if appearances[0].ActiveFrame != "" || appearances[1].ActiveFrame != "relay" ||
		appearances[1].Revision != equipped.Revision {
		t.Fatalf("public appearances got %+v, want only the owner's equipped frame", appearances)
	}
	removed, err := f.shop.SetFrame(ctx, user, "")
	mustShop(t, err)
	if removed.ActiveFrame != "" || removed.Revision <= equipped.Revision {
		t.Fatalf("remove got %+v, want empty frame and a newer version", removed)
	}
}

type rejectShopOrder struct{ service.ShopRepository }

func (r rejectShopOrder) SaveOrder(context.Context, service.ShopOrder) error {
	return errors.New("receipt write failed")
}

func TestPostgresShopRollsBackChargeAndGrantWhenReceiptFails(t *testing.T) {
	f := newShopFixture(t)
	ctx := t.Context()
	user := f.seed(t, 0, "", 100)
	gormDB, err := database.OpenGorm(f.db, nil)
	mustShop(t, err)
	tx := persistence.NewSQLTransactionManager(gormDB)
	wallet := persistence.NewGormUserWalletRepository(gormDB)
	spend := command.NewSpendCoinsHandler(wallet, tx,
		eventstore.NewOutboxWriter(persistence.NewGormOutboxRepository(gormDB)))
	shop := service.NewShop(f.streaks, rejectShopOrder{persistence.NewShopRepository(gormDB)}, spend, nil, tx)
	if _, err := shop.Redeem(ctx, user, "streak-freeze", uuid.NewString(), 30); err == nil {
		t.Fatal("redeeming with a broken receipt store succeeded")
	}
	_, account, balance, err := shop.Get(ctx, user)
	mustShop(t, err)
	if balance != 100 || account.FreezeAcquiredAt != nil {
		t.Fatalf("after rollback got balance %d and freeze %v, want 100 with no freeze", balance,
			account.FreezeAcquiredAt != nil)
	}
}

func TestPostgresStreakDayClosesOnceAndUsesOnlyEligibleFreeze(t *testing.T) {
	f := newShopFixture(t)
	ctx := t.Context()
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	lastDay := today.AddDate(0, 0, -2).Format(time.DateOnly)
	for _, tt := range []struct {
		name       string
		acquired   *time.Time
		wantStreak int32
		wantFreeze bool
	}{
		{name: "without shield"},
		{name: "purchased after cutoff", acquired: &today, wantFreeze: true},
		{name: "purchased before cutoff", acquired: timePointer(today.Add(-time.Second)), wantStreak: 5},
	} {
		t.Run(tt.name, func(t *testing.T) {
			user := f.seed(t, 5, lastDay, 100)
			if tt.acquired != nil {
				_, err := f.db.ExecContext(ctx, "INSERT INTO gamification.user_shop(user_id,freeze_acquired_at) VALUES ($1,$2)", user, *tt.acquired)
				mustShop(t, err)
			}
			workerClock := today.Add(10 * time.Minute)
			for range 2 {
				mustShop(t, f.days.Close(ctx, user, workerClock))
			}
			streak, err := f.streaks.FindByID(ctx, user)
			mustShop(t, err)
			_, shop, _, err := f.shop.Get(ctx, user)
			mustShop(t, err)
			if streak.CurrentStreak() != tt.wantStreak || (shop.FreezeAcquiredAt != nil) != tt.wantFreeze {
				t.Fatalf("got streak %d with freeze %v, want %d with freeze %v",
					streak.CurrentStreak(), shop.FreezeAcquiredAt != nil, tt.wantStreak, tt.wantFreeze)
			}
			if tt.wantStreak > 0 {
				history, _, err := f.streaks.GetHistory(ctx, user, 10, 0)
				mustShop(t, err)
				if len(history) != 1 || history[0].ActivityType != "FREEZE" {
					t.Fatalf("history got %+v, want one protected day", history)
				}
				mustShop(t, f.days.Close(ctx, user, workerClock.AddDate(0, 0, 1)))
				streak, err := f.streaks.FindByID(ctx, user)
				mustShop(t, err)
				if streak.CurrentStreak() != 0 {
					t.Fatalf("second missed day got %d, want 0", streak.CurrentStreak())
				}
			}
		})
	}
}

func TestPostgresInboxWaitsForOlderActivityAndAppliesReplayOnce(t *testing.T) {
	f := newShopFixture(t)
	ctx := t.Context()
	base := time.Now().UTC().AddDate(0, 0, -4).Truncate(24 * time.Hour)
	first := base.AddDate(0, 0, 1)
	second := base.AddDate(0, 0, 2)
	user := f.seed(t, 5, base.Format(time.DateOnly), 0)
	queuedMeal := service.PendingActivity{
		ID: "nutrition:" + uuid.NewString(),
		Nutrition: &command.ProcessNutritionActivityCommand{
			UserID: user, ActivityDate: first.Format(time.DateOnly), RecordedAt: first.Add(23 * time.Hour),
		},
	}
	queuedWorkout := service.PendingActivity{
		ID: "workout:" + uuid.NewString(),
		Workout: &command.ProcessWorkoutXpCommand{
			UserID: user, SessionID: uuid.NewString(), ActivityDate: second.Format(time.DateOnly),
			CompletedAt: second.Add(time.Minute), TotalSets: 3,
		},
	}
	f.source.active[user+"/"+first.Format(time.DateOnly)] = []service.PendingActivity{queuedMeal}
	mustShop(t, f.inbox.Put(ctx, queuedWorkout))
	if err := f.ingest.IngestPending(ctx, f.inbox, queuedWorkout); !errors.Is(err, service.ErrStreakDayPending) {
		t.Fatalf("later event got %v, want pending while previous day's event is missing", err)
	} else {
		mustShop(t, service.RecoverStreakActivities(ctx, f.inbox, err))
	}
	pending, err := f.inbox.Pending(ctx, time.Now().UTC(), 100)
	mustShop(t, err)
	got := 0
	for _, job := range pending {
		if job.ID == queuedMeal.ID || job.ID == queuedWorkout.ID {
			got++
			mustShop(t, f.ingest.IngestPending(ctx, f.inbox, job))
		}
	}
	mustShop(t, f.inbox.Put(ctx, queuedMeal))
	mustShop(t, f.ingest.IngestPending(ctx, f.inbox, queuedMeal))
	mustShop(t, f.ingest.IngestPending(ctx, f.inbox, queuedWorkout))
	streak, err := f.streaks.FindByID(ctx, user)
	mustShop(t, err)
	if got != 2 || streak.CurrentStreak() != 7 || streak.LastActivityDate() != second.Format(time.DateOnly) {
		t.Fatalf("got %d events and %d streak on %s, want two events and streak 7", got,
			streak.CurrentStreak(), streak.LastActivityDate())
	}
	var paid int
	mustShop(t, f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM gamification.coin_ledger
		WHERE user_id = $1 AND reason IN ('EARN_WORKOUT','EARN_NUTRITION')`, user).Scan(&paid))
	if paid != 2 {
		t.Fatalf("got %d activity rewards, want one per source after replay", paid)
	}
}

func TestPostgresStreakWorkerCatchesUpWithoutAnOpenApp(t *testing.T) {
	f := newShopFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	lastDay := time.Now().UTC().AddDate(0, 0, -3).Truncate(24 * time.Hour)
	user := f.seed(t, 5, lastDay.Format(time.DateOnly), 0)
	_, err := f.db.ExecContext(ctx, "INSERT INTO gamification.user_shop(user_id,freeze_acquired_at) VALUES ($1,$2)",
		user, lastDay)
	mustShop(t, err)
	daily := worker.NewStreakWorker(f.inbox, f.ingest, f.streaks, f.days)
	var running sync.WaitGroup
	running.Go(func() { daily.Start(ctx) })
	defer func() {
		cancel()
		running.Wait()
	}()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		streak, err := f.streaks.FindByID(ctx, user)
		mustShop(t, err)
		if streak.CurrentStreak() == 0 {
			history, _, err := f.streaks.GetHistory(ctx, user, 10, 0)
			mustShop(t, err)
			if len(history) != 1 || history[0].ActivityType != "FREEZE" ||
				history[0].ActivityDate != lastDay.AddDate(0, 0, 1).Format(time.DateOnly) {
				t.Fatalf("got %v, want exactly the first missed day protected", history)
			}
			return
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal("worker did not close the two missed days")
		}
	}
}

func TestPostgresLateMealReconcilesStreakAndReturnsFreeze(t *testing.T) {
	f := newShopFixture(t)
	first := time.Now().UTC().AddDate(0, 0, -5).Truncate(24 * time.Hour)
	lateDay := first.AddDate(0, 0, 1)
	for _, tt := range []struct {
		name        string
		replacement bool
		secondMiss  bool
		owned       bool
		refunds     int
	}{
		{name: "restores original freeze", owned: true},
		{name: "refunds when replacement already exists", replacement: true, owned: true, refunds: 1},
		{name: "moves freeze to following missed day", secondMiss: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			user := f.seed(t, 5, first.Format(time.DateOnly), 100)
			_, err := f.db.ExecContext(ctx,
				"INSERT INTO gamification.user_shop(user_id,freeze_acquired_at) VALUES ($1,$2)", user, first)
			mustShop(t, err)
			closing := lateDay.AddDate(0, 0, 1).Add(3 * time.Minute)
			mustShop(t, f.days.Close(ctx, user, closing))
			if tt.secondMiss {
				mustShop(t, f.days.Close(ctx, user, closing.AddDate(0, 0, 1)))
			}
			if tt.replacement {
				_, err := f.shop.Redeem(ctx, user, "streak-freeze", uuid.NewString(), 30)
				mustShop(t, err)
			}
			event := service.PendingNutrition(uuid.NewString(), &command.ProcessNutritionActivityCommand{
				UserID: user, ActivityDate: lateDay.Format(time.DateOnly), RecordedAt: lateDay.Add(23 * time.Hour),
			})
			for range 2 {
				mustShop(t, f.inbox.Put(ctx, event))
				mustShop(t, f.ingest.IngestPending(ctx, f.inbox, event))
			}
			streak, err := f.streaks.FindByID(ctx, user)
			mustShop(t, err)
			if streak.CurrentStreak() != 6 || streak.LastActivityDate() != lateDay.Format(time.DateOnly) {
				t.Fatalf("corrected streak got %d on %s, want 6 on %s",
					streak.CurrentStreak(), streak.LastActivityDate(), lateDay.Format(time.DateOnly))
			}
			items, account, balance, err := f.shop.Get(ctx, user)
			mustShop(t, err)
			if items[0].Owned != tt.owned || balance != 103 {
				t.Fatalf("after correction got freeze owned %v and balance %d, want %v and 103",
					items[0].Owned, balance, tt.owned)
			}
			if tt.owned && !tt.replacement && !account.FreezeAcquiredAt.Equal(first) {
				t.Fatalf("restored freeze got acquisition %v, want %v", account.FreezeAcquiredAt, first)
			}
			var refunds int
			mustShop(t, f.db.QueryRowContext(ctx, `SELECT count(*) FROM gamification.coin_ledger
				WHERE user_id = $1 AND reason = 'REFUND_STREAK_FREEZE'`, user).Scan(&refunds))
			if refunds != tt.refunds {
				t.Fatalf("ledger got %d refunds, want %d", refunds, tt.refunds)
			}
			history, _, err := f.streaks.GetHistory(ctx, user, 10, 0)
			mustShop(t, err)
			if tt.secondMiss {
				if len(history) != 2 || history[0].ActivityType != aggregate.ProtectedStreakDay ||
					history[1].ActivityType != "NUTRITION" {
					t.Fatalf("history got %+v, want a freeze followed by the corrected meal", history)
				}
			} else if len(history) != 1 || history[0].ActivityType != "NUTRITION" {
				t.Fatalf("history got %+v, want the meal in place of the freeze", history)
			}
		})
	}
}

func TestPostgresLateMealAwardsOnlyNewMilestones(t *testing.T) {
	f := newShopFixture(t)
	first := time.Now().UTC().AddDate(0, 0, -5).Truncate(24 * time.Hour)
	lateDay := first.AddDate(0, 0, 1)
	nextDay := lateDay.AddDate(0, 0, 1)
	for _, scenario := range []struct {
		name     string
		previous int32
	}{
		{name: "later activity reaches milestone only after repair", previous: 5},
		{name: "original streak already awarded the same milestone", previous: 6},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			ctx := t.Context()
			user := f.seed(t, scenario.previous, first.Format(time.DateOnly), 100)
			_, err := f.db.ExecContext(ctx,
				"INSERT INTO gamification.user_shop(user_id,freeze_acquired_at) VALUES ($1,$2)", user, first)
			mustShop(t, err)
			mustShop(t, f.days.Close(ctx, user, nextDay.Add(3*time.Minute)))
			workout := service.PendingWorkout(&command.ProcessWorkoutXpCommand{
				UserID: user, SessionID: uuid.NewString(), ActivityDate: nextDay.Format(time.DateOnly),
				CompletedAt: nextDay.Add(time.Hour), TotalSets: 3,
			})
			meal := service.PendingNutrition(uuid.NewString(), &command.ProcessNutritionActivityCommand{
				UserID: user, ActivityDate: lateDay.Format(time.DateOnly), RecordedAt: lateDay.Add(23 * time.Hour),
			})
			for _, activity := range []service.PendingActivity{workout, meal, meal} {
				mustShop(t, f.inbox.Put(ctx, activity))
				mustShop(t, f.ingest.IngestPending(ctx, f.inbox, activity))
			}
			streak, err := f.streaks.FindByID(ctx, user)
			mustShop(t, err)
			if want := scenario.previous + 2; streak.CurrentStreak() != want {
				t.Fatalf("got corrected streak %d, want %d", streak.CurrentStreak(), want)
			}
			var milestones int
			mustShop(t, f.db.QueryRowContext(ctx, `SELECT count(*) FROM gamification.coin_ledger
				WHERE user_id = $1 AND reason = 'EARN_STREAK_MILESTONE'`, user).Scan(&milestones))
			if milestones != 1 {
				t.Fatalf("got %d payments for milestone 7, want one", milestones)
			}
		})
	}
}

func TestPostgresClosingRecoversMissingMealWithoutAnotherActivity(t *testing.T) {
	f := newShopFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	first := time.Now().UTC().AddDate(0, 0, -4).Truncate(24 * time.Hour)
	mealDay := first.AddDate(0, 0, 1)
	user := f.seed(t, 3, first.Format(time.DateOnly), 100)
	meal := service.PendingNutrition(uuid.NewString(), &command.ProcessNutritionActivityCommand{
		UserID: user, ActivityDate: mealDay.Format(time.DateOnly), RecordedAt: mealDay.Add(23 * time.Hour),
	})
	f.source.active[user+"/"+mealDay.Format(time.DateOnly)] = []service.PendingActivity{meal}
	daily := worker.NewStreakWorker(f.inbox, f.ingest, f.streaks, f.days)
	var running sync.WaitGroup
	running.Go(func() { daily.Start(ctx) })
	defer func() {
		cancel()
		running.Wait()
	}()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		var matches int
		mustShop(t, f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM gamification.coin_ledger
			WHERE user_id = $1 AND reason = 'EARN_NUTRITION'`, user).Scan(&matches))
		if matches == 1 {
			break
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal("worker did not restore the missing meal reward from the source")
		}
	}
}

func TestPostgresLateMealDoesNotBreakTodaysNutritionDailyCap(t *testing.T) {
	f := newShopFixture(t)
	ctx := t.Context()
	first := time.Now().UTC().AddDate(0, 0, -5).Truncate(24 * time.Hour)
	lateDay := first.AddDate(0, 0, 1)
	nextDay := lateDay.AddDate(0, 0, 1)
	user := f.seed(t, 2, first.Format(time.DateOnly), 100)
	_, err := f.db.ExecContext(ctx,
		"INSERT INTO gamification.user_shop(user_id,freeze_acquired_at) VALUES ($1,$2)", user, first)
	mustShop(t, err)
	mustShop(t, f.days.Close(ctx, user, nextDay.Add(3*time.Minute)))

	mealToday1 := service.PendingNutrition(uuid.NewString(), &command.ProcessNutritionActivityCommand{
		UserID: user, ActivityDate: nextDay.Format(time.DateOnly), RecordedAt: nextDay.Add(8 * time.Hour),
	})
	mealYesterday := service.PendingNutrition(uuid.NewString(), &command.ProcessNutritionActivityCommand{
		UserID: user, ActivityDate: lateDay.Format(time.DateOnly), RecordedAt: lateDay.Add(23 * time.Hour),
	})
	mealToday2 := service.PendingNutrition(uuid.NewString(), &command.ProcessNutritionActivityCommand{
		UserID: user, ActivityDate: nextDay.Format(time.DateOnly), RecordedAt: nextDay.Add(13 * time.Hour),
	})
	for _, ev := range []service.PendingActivity{mealToday1, mealYesterday, mealToday2} {
		mustShop(t, f.inbox.Put(ctx, ev))
		mustShop(t, f.ingest.IngestPending(ctx, f.inbox, ev))
	}
	_, _, balance, err := f.shop.Get(ctx, user)
	mustShop(t, err)
	if balance != 106 {
		t.Fatalf("balance got %d, want 106 (100 + 3 today + 3 late yesterday, no duplicate today)", balance)
	}
	var nutritionRewards int
	mustShop(t, f.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM gamification.coin_ledger WHERE user_id = $1 AND reason = 'EARN_NUTRITION'`,
		user).Scan(&nutritionRewards))
	if nutritionRewards != 2 {
		t.Fatalf("got %d nutrition rewards, want 2", nutritionRewards)
	}
}

func TestPostgresMidnightWorkoutCrossesCutoffWithGraceAndFreeze(t *testing.T) {
	f := newShopFixture(t)
	ctx := t.Context()
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	dayBefore := today.AddDate(0, 0, -2)
	yesterday := today.AddDate(0, 0, -1)
	user := f.seed(t, 5, dayBefore.Format(time.DateOnly), 100)
	_, err := f.db.ExecContext(ctx,
		"INSERT INTO gamification.user_shop(user_id,freeze_acquired_at) VALUES ($1,$2)",
		user, yesterday.Add(23*time.Hour+55*time.Minute))
	mustShop(t, err)

	// Inside the 2-minute midnight grace window (00:01 UTC): day close must wait.
	if err := f.days.Close(ctx, user, today.Add(time.Minute)); !errors.Is(err, service.ErrStreakDayPending) {
		t.Fatalf("close at 00:01 got %v, want ErrStreakDayPending", err)
	}
	// After 00:02 UTC grace passes: yesterday closes using the freeze, then the 00:01 workout advances today.
	mustShop(t, f.days.Close(ctx, user, today.Add(3*time.Minute)))
	workout := service.PendingWorkout(&command.ProcessWorkoutXpCommand{
		UserID: user, SessionID: uuid.NewString(), ActivityDate: today.Format(time.DateOnly),
		CompletedAt: today.Add(time.Minute), TotalSets: 3,
	})
	mustShop(t, f.inbox.Put(ctx, workout))
	mustShop(t, f.ingest.IngestPending(ctx, f.inbox, workout))

	streak, err := f.streaks.FindByID(ctx, user)
	mustShop(t, err)
	if streak.CurrentStreak() != 6 || streak.LastActivityDate() != today.Format(time.DateOnly) {
		t.Fatalf("after midnight crossing got streak %d on %s, want 6 on %s",
			streak.CurrentStreak(), streak.LastActivityDate(), today.Format(time.DateOnly))
	}
}

func TestPostgresInboxPoisonRowDoesNotBlockHealthyActivities(t *testing.T) {
	f := newShopFixture(t)
	ctx := t.Context()
	now := time.Now().UTC()
	user := f.seed(t, 1, now.AddDate(0, 0, -1).Format(time.DateOnly), 0)
	_, err := f.db.ExecContext(ctx, `
		INSERT INTO gamification.streak_activity_inbox(event_id, source, occurred_at, payload, retry_at)
		VALUES ('poison-1', 'UNKNOWN_SOURCE', $1, '{}', $2)`,
		now.Add(-2*time.Hour), now.Add(-time.Minute))
	mustShop(t, err)

	healthy := service.PendingWorkout(&command.ProcessWorkoutXpCommand{
		UserID: user, SessionID: uuid.NewString(), ActivityDate: now.Format(time.DateOnly),
		CompletedAt: now, TotalSets: 3,
	})
	mustShop(t, f.inbox.Put(ctx, healthy))

	jobs, err := f.inbox.Pending(ctx, time.Now().UTC(), 100)
	mustShop(t, err)
	if len(jobs) != 1 || jobs[0].ID != healthy.ID {
		t.Fatalf("pending got %+v, want only healthy workout %s", jobs, healthy.ID)
	}
	var attempts int
	mustShop(t, f.db.QueryRowContext(ctx,
		`SELECT attempts FROM gamification.streak_activity_inbox WHERE event_id = 'poison-1'`).Scan(&attempts))
	if attempts < 10 {
		t.Fatalf("poison row attempts got %d, want quarantined (>= 10)", attempts)
	}
	mustShop(t, f.ingest.IngestPending(ctx, f.inbox, healthy))
	_, err = f.db.ExecContext(ctx,
		`UPDATE gamification.streak_activity_inbox SET processed_at = $1 WHERE event_id = $2`,
		now.Add(-20*24*time.Hour), healthy.ID)
	mustShop(t, err)
	mustShop(t, f.inbox.PruneProcessed(ctx, now.Add(-14*24*time.Hour)))
	var remaining int
	mustShop(t, f.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM gamification.streak_activity_inbox WHERE event_id = $1`, healthy.ID).Scan(&remaining))
	if remaining != 0 {
		t.Fatalf("pruned row count got %d, want 0", remaining)
	}
}

func timePointer(value time.Time) *time.Time { return &value }

func mustShop(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
