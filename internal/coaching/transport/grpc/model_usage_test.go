package grpc

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/application/query"
	pbmsg "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/coaching/v1/message"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type usageRPCReader struct {
	calls int
	err   error
}

func (r *usageRPCReader) ListModelUsage(context.Context, time.Time, int) ([]port.ModelUsageRow, error) {
	r.calls++
	return []port.ModelUsageRow{{
		Day: "2026-12-05", Model: "gemini", Feature: "roadmap", Calls: 3, CallsWithUsage: 2,
		InputTokens: 308, OutputTokens: 18,
	}}, r.err
}

type usageRPCClock struct{}

func (usageRPCClock) Now() time.Time { return time.Now() }

func TestAdminGetCoachingModelUsage(t *testing.T) {
	reader := &usageRPCReader{}
	server := NewServer(nil, nil, nil, nil).WithModelUsage(query.NewModelUsageHandler(reader, usageRPCClock{}))
	req := &pbmsg.AdminGetCoachingModelUsageRequest{RangeDays: 7}
	for _, tt := range []struct {
		name string
		role string
		want codes.Code
	}{
		{name: "anonymous", want: codes.Unauthenticated},
		{name: "member", role: "User", want: codes.PermissionDenied},
		{name: "coach", role: "Coach", want: codes.PermissionDenied},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			if tt.role != "" {
				ctx = middleware.WithActor(ctx, "reader", tt.role)
			}
			_, err := server.AdminGetCoachingModelUsage(ctx, req)
			if status.Code(err) != tt.want || reader.calls != 0 {
				t.Errorf("error = %v, store calls = %d, want %v and 0", err, reader.calls, tt.want)
			}
		})
	}

	ctx := middleware.WithActor(t.Context(), "admin", "Admin")
	got, err := server.AdminGetCoachingModelUsage(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	rows := got.GetRows()
	if len(rows) != 1 || rows[0].GetCalls() != 3 || rows[0].GetCallsWithUsage() != 2 ||
		rows[0].GetInputTokens() != 308 || rows[0].GetOutputTokens() != 18 {
		t.Errorf("unexpected admin response: %+v", got)
	}
	if _, err := server.AdminGetCoachingModelUsage(ctx, &pbmsg.AdminGetCoachingModelUsageRequest{}); status.Code(err) != codes.InvalidArgument || reader.calls != 1 {
		t.Errorf("invalid range error = %v, store calls = %d", err, reader.calls)
	}
	reader.err = errors.New("database unavailable")
	if _, err := server.AdminGetCoachingModelUsage(ctx, req); status.Code(err) != codes.Internal {
		t.Errorf("store error = %v, want Internal", err)
	}
}
