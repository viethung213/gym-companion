package persistence

import (
	"strings"
	"testing"
	"time"
)

func TestGormAdminBrandStatsRepository_RunningConditionPostgresBranch(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 30, 0, 0, time.UTC)
	repo := NewGormAdminBrandStatsRepository(nil)

	expr, arg := repo.runningCondition(now)
	if !strings.Contains(expr, "f.data->>'endsAt'") || !strings.Contains(expr, "::timestamptz > ?") {
		t.Errorf("got postgres running expr %q, want jsonb ->> and ::timestamptz predicate", expr)
	}
	gotTime, ok := arg.(time.Time)
	if !ok || !gotTime.Equal(now) {
		t.Errorf("got postgres running arg %#v, want %v", arg, now)
	}
}
