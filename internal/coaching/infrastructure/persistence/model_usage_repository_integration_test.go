//go:build integration

package persistence_test

import (
	"slices"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/infrastructure/persistence"
)

func TestModelUsageRepositoryGroupsVietnamDaysAndPreservesUnknownUsage(t *testing.T) {
	db := getCoachingTestDB(t)
	repo := persistence.NewModelUsageRepository(db)
	t.Cleanup(func() {
		if err := db.Exec("DELETE FROM coaching.model_usage WHERE model LIKE 'test-usage-%'").Error; err != nil {
			t.Error(err)
		}
	})

	// Jan 8 00:00 in Vietnam, so the 7-day period starts at Jan 1 17:00 UTC.
	today := time.Date(2002, 1, 7, 17, 0, 0, 0, time.UTC)
	start := today.AddDate(0, 0, -6)
	now := today.Add(2 * time.Hour)
	tokens := &port.ModelTokens{Input: 10, Output: 4}
	for _, record := range []port.ModelUsage{
		{StartedAt: start.Add(-time.Second), Model: "test-usage-a", Feature: "roadmap", Tokens: tokens},
		{StartedAt: start, Model: "test-usage-a", Feature: "roadmap", Tokens: tokens},
		{StartedAt: today, Model: "test-usage-a", Feature: "roadmap", Tokens: tokens},
		{StartedAt: today, Model: "test-usage-a", Feature: "roadmap"},
		{StartedAt: today, Model: "test-usage-a", Feature: "review", Tokens: &port.ModelTokens{}},
		{StartedAt: today, Model: "test-usage-b", Feature: "roadmap"},
		{StartedAt: today.AddDate(0, 0, 1), Model: "test-usage-a", Feature: "roadmap", Tokens: tokens},
	} {
		if err := repo.RecordModelUsage(t.Context(), record); err != nil {
			t.Fatal(err)
		}
	}
	got, err := repo.ListModelUsage(t.Context(), now, 7)
	if err != nil {
		t.Fatal(err)
	}
	want := []port.ModelUsageRow{
		{Day: "2002-01-08", Model: "test-usage-a", Feature: "review", Calls: 1, CallsWithUsage: 1},
		{Day: "2002-01-08", Model: "test-usage-a", Feature: "roadmap", Calls: 2, CallsWithUsage: 1, InputTokens: 10, OutputTokens: 4},
		{Day: "2002-01-08", Model: "test-usage-b", Feature: "roadmap", Calls: 1},
		{Day: "2002-01-02", Model: "test-usage-a", Feature: "roadmap", Calls: 1, CallsWithUsage: 1, InputTokens: 10, OutputTokens: 4},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("usage rows = %+v, want %+v", got, want)
	}
}
