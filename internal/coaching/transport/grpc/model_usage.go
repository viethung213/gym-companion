package grpc

import (
	"context"

	"github.com/viethung213/gym-companion/internal/coaching/application/query"
	pbmsg "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/coaching/v1/message"
	usageRPC "github.com/viethung213/gym-companion/internal/shared/aiusage/rpc"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
)

func (s *Server) WithModelUsage(handler *query.ModelUsageHandler) *Server {
	s.modelUsage = handler
	return s
}

func (s *Server) AdminGetCoachingModelUsage(
	ctx context.Context, req *pbmsg.AdminGetCoachingModelUsageRequest,
) (*pbmsg.AdminGetCoachingModelUsageResponse, error) {
	rows, err := usageRPC.ReadReport(ctx, s.modelUsage, int(req.GetRangeDays()))
	if err != nil {
		return nil, err
	}
	result := &pbmsg.AdminGetCoachingModelUsageResponse{
		Rows: make([]*pbmsg.CoachingModelUsageRow, 0, len(rows)),
	}
	for _, row := range rows {
		result.Rows = append(result.Rows, &pbmsg.CoachingModelUsageRow{
			Day: row.Day, Model: row.Model, Feature: row.Feature, Calls: row.Calls,
			CallsWithUsage: row.CallsWithUsage, InputTokens: row.InputTokens, OutputTokens: row.OutputTokens,
		})
	}
	return result, nil
}

func (c *ConnectCoachingHandler) AdminGetCoachingModelUsage(
	ctx context.Context, req *pbmsg.AdminGetCoachingModelUsageRequest,
) (*pbmsg.AdminGetCoachingModelUsageResponse, error) {
	result, err := c.server.AdminGetCoachingModelUsage(ctx, req)
	return result, middleware.ToConnectError(err)
}
