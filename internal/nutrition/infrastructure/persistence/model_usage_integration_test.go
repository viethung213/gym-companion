//go:build integration

package persistence_test

import (
	"slices"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/shared/aiusage"
	usagepostgres "github.com/viethung213/gym-companion/internal/shared/aiusage/postgres"
	"github.com/viethung213/gym-companion/internal/shared/database"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestNutritionModelUsageCountsVietnamDaysAndUnknownUsage(t *testing.T) {
	conn, err := database.GetRegistry().GetPool("nutrition")
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	t.Cleanup(func() {
		if err := tx.Rollback().Error; err != nil {
			t.Error(err)
		}
	})
	repo := usagepostgres.NewRepository(tx, "nutrition")
	midnight := time.Date(2002, 1, 7, 17, 0, 0, 0, time.UTC)
	for _, call := range []aiusage.Call{
		{StartedAt: midnight.Add(-time.Microsecond), Model: "gemini", Feature: "DAILY_4_MEALS",
			Tokens: &aiusage.Tokens{Input: 10, Output: 4}},
		{StartedAt: midnight, Model: "gemini", Feature: "DAILY_4_MEALS"},
		{StartedAt: midnight, Model: "gemini", Feature: "DAILY_4_MEALS",
			Tokens: &aiusage.Tokens{}},
		{StartedAt: midnight.AddDate(0, 0, -7), Model: "gemini", Feature: "PANTRY_RECIPE",
			Tokens: &aiusage.Tokens{Input: 100, Output: 20}},
	} {
		if err := repo.RecordModelUsage(t.Context(), call); err != nil {
			t.Fatal(err)
		}
	}
	got, err := repo.ListModelUsage(t.Context(), midnight.Add(time.Hour), 7)
	if err != nil {
		t.Fatal(err)
	}
	want := []aiusage.Row{
		{Day: "2002-01-08", Model: "gemini", Feature: "DAILY_4_MEALS", Calls: 2, CallsWithUsage: 1},
		{Day: "2002-01-07", Model: "gemini", Feature: "DAILY_4_MEALS",
			Calls: 1, CallsWithUsage: 1, InputTokens: 10, OutputTokens: 4},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
