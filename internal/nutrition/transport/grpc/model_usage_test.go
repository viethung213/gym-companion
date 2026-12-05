//go:build unit

package grpc

import (
	"context"
	"errors"
	"testing"
	"time"

	pb "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/nutrition/v1/message"
	"github.com/viethung213/gym-companion/internal/shared/aiusage"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type nutritionUsageReader struct {
	ranges []int
	err    error
}

func (r *nutritionUsageReader) ListModelUsage(
	_ context.Context, _ time.Time, days int,
) ([]aiusage.Row, error) {
	r.ranges = append(r.ranges, days)
	return []aiusage.Row{{
		Day: "2026-12-05", Model: "gemini", Feature: "DAILY_4_MEALS",
		Calls: 3, CallsWithUsage: 2, InputTokens: 64, OutputTokens: 12,
	}}, r.err
}

func TestAdminNutritionUsageReadsOnlyForAdmins(t *testing.T) {
	t.Parallel()
	reader := &nutritionUsageReader{}
	handler := (&GRPCHandler{}).WithModelUsage(aiusage.NewReport(reader, time.Now))
	req := &pb.AdminGetNutritionModelUsageRequest{RangeDays: 30}

	anonymous := t.Context()
	user := middleware.WithActor(t.Context(), "member", "User")
	coach := middleware.WithActor(t.Context(), "coach", "Coach")
	admin := middleware.WithActor(t.Context(), "operator", "Admin")
	for _, test := range []struct {
		ctx  context.Context
		code codes.Code
	}{
		{anonymous, codes.Unauthenticated},
		{user, codes.PermissionDenied},
		{coach, codes.PermissionDenied},
	} {
		_, err := handler.AdminGetNutritionModelUsage(test.ctx, req)
		if status.Code(err) != test.code || len(reader.ranges) != 0 {
			t.Fatalf("status = %v, store reads = %v, want %v and no read", err, reader.ranges, test.code)
		}
	}

	_, err := handler.AdminGetNutritionModelUsage(admin, &pb.AdminGetNutritionModelUsageRequest{RangeDays: 8})
	if status.Code(err) != codes.InvalidArgument || len(reader.ranges) != 0 {
		t.Fatalf("invalid range: %v, store reads = %v", err, reader.ranges)
	}
	got, err := NewConnectNutritionHandler(handler).AdminGetNutritionModelUsage(admin, req)
	if err != nil {
		t.Fatal(err)
	}
	rows := got.GetRows()
	if len(rows) != 1 || rows[0].GetFeature() != "DAILY_4_MEALS" ||
		rows[0].GetCalls() != 3 || rows[0].GetCallsWithUsage() != 2 ||
		rows[0].GetInputTokens() != 64 || rows[0].GetOutputTokens() != 12 ||
		len(reader.ranges) != 1 || reader.ranges[0] != 30 {
		t.Fatalf("unexpected response = %v, ranges = %v", got, reader.ranges)
	}
	reader.err = errors.New("database offline")
	if _, err = handler.AdminGetNutritionModelUsage(admin, req); status.Code(err) != codes.Internal {
		t.Fatalf("database error = %v, want Internal", err)
	}
}
