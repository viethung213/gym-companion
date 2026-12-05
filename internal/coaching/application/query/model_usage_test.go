package query

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/shared/aiusage"
)

type modelUsageClock time.Time

func (c modelUsageClock) Now() time.Time { return time.Time(c) }

type modelUsageReaderFunc func(context.Context, time.Time, int) ([]port.ModelUsageRow, error)

func (f modelUsageReaderFunc) ListModelUsage(
	ctx context.Context, now time.Time, days int,
) ([]port.ModelUsageRow, error) {
	return f(ctx, now, days)
}

func TestModelUsageHandlerValidatesRangeAndPreservesStoreErrors(t *testing.T) {
	now := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	dbErr := errors.New("database unavailable")
	calls := 0
	reader := modelUsageReaderFunc(func(_ context.Context, instant time.Time, days int) ([]port.ModelUsageRow, error) {
		calls++
		if !instant.Equal(now) || days != 30 {
			t.Errorf("query got %v/%d, want %v/30", instant, days, now)
		}
		return nil, dbErr
	})
	handler := NewModelUsageHandler(reader, modelUsageClock(now))
	if _, err := handler.Handle(t.Context(), 14); !errors.Is(err, aiusage.ErrRange) {
		t.Errorf("invalid range error = %v, want %v", err, aiusage.ErrRange)
	}
	if calls != 0 {
		t.Errorf("invalid request used store %d times, want 0", calls)
	}
	if _, err := handler.Handle(t.Context(), 30); !errors.Is(err, dbErr) {
		t.Errorf("store error = %v, want %v", err, dbErr)
	}
}
