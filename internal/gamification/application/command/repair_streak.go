package command

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/gamification/application/port"
	"github.com/viethung213/gym-companion/internal/gamification/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/gamification/domain/entity"
	"github.com/viethung213/gym-companion/internal/gamification/domain/repository"
	"github.com/viethung213/gym-companion/internal/gamification/domain/vo"
)

const streakRepairActivityType = "REPAIR"

// RepairStreakCommand carries parameters for spending FitCoins to bridge missed streak days.
type RepairStreakCommand struct {
	UserID           string
	CurrentLocalDate string // YYYY-MM-DD
	IdempotencyKey   string
	RepairedAt       time.Time
}

// RepairStreakResult contains the updated streak status and wallet transaction details.
type RepairStreakResult struct {
	CurrentStreak    int32
	LongestStreak    int32
	LastActivityDate string
	IsActiveToday    bool
	UpdatedAt        time.Time
	CanRepair        bool
	MissedDays       int32
	RepairableStreak int32
	RepairCost       int64
	BalanceAfter     int64
	TransactionID    string
}

// RepairStreakHandler coordinates streak repair and FitCoins deduction inside a single ACID transaction.
type RepairStreakHandler struct {
	userStreakRepo    repository.UserStreakRepository
	userWalletRepo    repository.UserWalletRepository
	spendCoinsHandler *SpendCoinsHandler
	txManager         port.TransactionManager
}

// NewRepairStreakHandler constructs a new RepairStreakHandler.
func NewRepairStreakHandler(
	userStreakRepo repository.UserStreakRepository,
	userWalletRepo repository.UserWalletRepository,
	spendCoinsHandler *SpendCoinsHandler,
	txManager port.TransactionManager,
) *RepairStreakHandler {
	return &RepairStreakHandler{
		userStreakRepo:    userStreakRepo,
		userWalletRepo:    userWalletRepo,
		spendCoinsHandler: spendCoinsHandler,
		txManager:         txManager,
	}
}

// Handle repairs 1..MaxRepairableMissedDays missed streak days atomically by deducting FitCoins.
func (h *RepairStreakHandler) Handle(
	ctx context.Context,
	cmd RepairStreakCommand,
) (*RepairStreakResult, error) {
	if cmd.UserID == "" {
		return nil, aggregate.ErrEmptyUserID
	}
	idempotencyKey := strings.TrimSpace(cmd.IdempotencyKey)
	if idempotencyKey == "" || len(idempotencyKey) > aggregate.MaxIdempotencyKeyLength {
		return nil, aggregate.ErrEmptyIdempotencyKey
	}
	if _, err := time.Parse("2006-01-02", cmd.CurrentLocalDate); err != nil {
		return nil, fmt.Errorf("%w: %w", aggregate.ErrInvalidDateFormat, err)
	}

	repairedAt := cmd.RepairedAt
	if repairedAt.IsZero() {
		repairedAt = time.Now().UTC()
	}

	var result RepairStreakResult

	err := h.txManager.WithTransaction(ctx, func(txCtx context.Context) error {
		// Lock user_streak before user_wallet to match ActivityIngestionCoordinator's lock order.
		streak, err := h.userStreakRepo.FindByIDForUpdate(txCtx, cmd.UserID)
		if err != nil {
			return fmt.Errorf("find user_streak for update: %w", err)
		}

		// Check idempotency replay before evaluating eligibility so retries of an already
		// committed repair return success instead of failing with ErrStreakNotRepairable.
		existing, err := h.userWalletRepo.FindLedgerEntryByIdempotencyKey(
			txCtx,
			cmd.UserID,
			idempotencyKey,
		)
		if err != nil {
			return fmt.Errorf("check repair idempotency key: %w", err)
		}
		if existing != nil {
			if existing.Reason != vo.ReasonSpendStreakRepair {
				return aggregate.ErrInvalidTransactionReason
			}
			result = buildRepairResult(streak, cmd.CurrentLocalDate, existing.BalanceAfter, existing.ID)
			return nil
		}

		if streak == nil {
			return aggregate.ErrStreakNotRepairable
		}

		eligibility, err := streak.RepairMissedDays(cmd.CurrentLocalDate, repairedAt)
		if err != nil {
			return err
		}

		refID := eligibility.MissedDates[len(eligibility.MissedDates)-1]
		note := fmt.Sprintf(
			"Repaired %d missed streak day(s): %s",
			eligibility.MissedDays,
			strings.Join(eligibility.MissedDates, ", "),
		)

		spendRes, err := h.spendCoinsHandler.Handle(txCtx, SpendCoinsCommand{
			UserID:         cmd.UserID,
			Amount:         eligibility.RepairCost,
			Reason:         vo.ReasonSpendStreakRepair,
			ReferenceID:    &refID,
			IdempotencyKey: idempotencyKey,
			Note:           &note,
			SpentAt:        repairedAt,
		})
		if err != nil {
			return err
		}

		if err := h.userStreakRepo.Save(txCtx, streak); err != nil {
			return fmt.Errorf("save repaired user_streak: %w", err)
		}

		for _, missedDate := range eligibility.MissedDates {
			entry := entity.NewStreakHistoryEntry(
				uuid.NewString(),
				cmd.UserID,
				missedDate,
				streakRepairActivityType,
				repairedAt,
			)
			if err := h.userStreakRepo.SaveHistory(txCtx, entry); err != nil {
				return fmt.Errorf("save repair streak_history for %s: %w", missedDate, err)
			}
		}

		result = buildRepairResult(streak, cmd.CurrentLocalDate, spendRes.BalanceAfter, spendRes.TransactionID)
		return nil
	})
	if err != nil {
		return nil, err
	}

	return &result, nil
}

func buildRepairResult(
	streak *aggregate.UserStreak,
	currentLocalDate string,
	balanceAfter int64,
	transactionID string,
) RepairStreakResult {
	if streak == nil {
		return RepairStreakResult{
			UpdatedAt:     time.Now().UTC(),
			BalanceAfter:  balanceAfter,
			TransactionID: transactionID,
		}
	}

	currentStreak := streak.CurrentStreak()
	isActiveToday := false
	if currentLocalDate != "" && streak.LastActivityDate() != "" {
		lastDate, errLast := time.Parse("2006-01-02", streak.LastActivityDate())
		currDate, errCurr := time.Parse("2006-01-02", currentLocalDate)
		if errLast == nil && errCurr == nil {
			daysDiff := int(currDate.Sub(lastDate).Hours() / 24)
			if daysDiff <= 0 {
				isActiveToday = true
			} else if daysDiff >= 2 {
				currentStreak = 0
			}
		}
	}

	eligibility := streak.RepairEligibility(currentLocalDate)

	return RepairStreakResult{
		CurrentStreak:    currentStreak,
		LongestStreak:    streak.LongestStreak(),
		LastActivityDate: streak.LastActivityDate(),
		IsActiveToday:    isActiveToday,
		UpdatedAt:        streak.UpdatedAt(),
		CanRepair:        eligibility.CanRepair,
		MissedDays:       eligibility.MissedDays,
		RepairableStreak: eligibility.RepairableStreak,
		RepairCost:       eligibility.RepairCost,
		BalanceAfter:     balanceAfter,
		TransactionID:    transactionID,
	}
}
