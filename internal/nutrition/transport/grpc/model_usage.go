package grpc

import (
	"context"

	pb "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/nutrition/v1/message"
	"github.com/viethung213/gym-companion/internal/shared/aiusage"
	usageRPC "github.com/viethung213/gym-companion/internal/shared/aiusage/rpc"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
)

func (h *GRPCHandler) WithModelUsage(report *aiusage.Report) *GRPCHandler {
	h.modelUsage = report
	return h
}

func (h *GRPCHandler) AdminGetNutritionModelUsage(
	ctx context.Context, req *pb.AdminGetNutritionModelUsageRequest,
) (*pb.AdminGetNutritionModelUsageResponse, error) {
	rows, err := usageRPC.ReadReport(ctx, h.modelUsage, int(req.GetRangeDays()))
	if err != nil {
		return nil, err
	}
	result := &pb.AdminGetNutritionModelUsageResponse{
		Rows: make([]*pb.NutritionModelUsageRow, 0, len(rows)),
	}
	for _, row := range rows {
		result.Rows = append(result.Rows, &pb.NutritionModelUsageRow{
			Day: row.Day, Model: row.Model, Feature: row.Feature, Calls: row.Calls,
			CallsWithUsage: row.CallsWithUsage, InputTokens: row.InputTokens, OutputTokens: row.OutputTokens,
		})
	}
	return result, nil
}

func (c *ConnectNutritionHandler) AdminGetNutritionModelUsage(
	ctx context.Context, req *pb.AdminGetNutritionModelUsageRequest,
) (*pb.AdminGetNutritionModelUsageResponse, error) {
	result, err := c.grpcHandler.AdminGetNutritionModelUsage(ctx, req)
	return result, middleware.ToConnectError(err)
}
