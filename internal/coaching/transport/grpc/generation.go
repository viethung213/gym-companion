package grpc

import (
	"context"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/application/command"
	"github.com/viethung213/gym-companion/internal/coaching/application/query"
	"github.com/viethung213/gym-companion/internal/coaching/domain/generation"
	pbmsg "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/coaching/v1/message"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// WithGenerations attaches the background roadmap generation handlers.
func (s *Server) WithGenerations(
	start *command.StartRoadmapGenerationHandler,
	get *query.GetRoadmapGenerationHandler,
	cancel *command.CancelRoadmapGenerationHandler,
) *Server {
	s.startGeneration, s.getGeneration, s.cancelGeneration = start, get, cancel
	return s
}

// StartRoadmapGeneration queues a roadmap generation for the caller.
func (s *Server) StartRoadmapGeneration(
	ctx context.Context, _ *pbmsg.StartRoadmapGenerationRequest,
) (*pbmsg.StartRoadmapGenerationResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	if s.startGeneration == nil {
		return nil, status.Error(codes.Unimplemented, "roadmap generation not configured")
	}
	g, err := s.startGeneration.Handle(ctx, command.StartRoadmapGenerationCommand{
		UserID: actor.UserID, Trigger: generation.TriggerUser,
	})
	if err != nil {
		return nil, mapDomainErr(err)
	}
	return &pbmsg.StartRoadmapGenerationResponse{Generation: generationToPB(&g)}, nil
}

// GetRoadmapGeneration returns the caller's latest generation.
func (s *Server) GetRoadmapGeneration(
	ctx context.Context, _ *pbmsg.GetRoadmapGenerationRequest,
) (*pbmsg.GetRoadmapGenerationResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	if s.getGeneration == nil {
		return nil, status.Error(codes.Unimplemented, "roadmap generation not configured")
	}
	g, err := s.getGeneration.Handle(ctx, actor.UserID)
	if err != nil {
		return nil, mapDomainErr(err)
	}
	return &pbmsg.GetRoadmapGenerationResponse{Generation: generationToPB(g)}, nil
}

// CancelRoadmapGeneration cancels the caller's queued or running generation.
func (s *Server) CancelRoadmapGeneration(
	ctx context.Context, req *pbmsg.CancelRoadmapGenerationRequest,
) (*pbmsg.CancelRoadmapGenerationResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	if s.cancelGeneration == nil {
		return nil, status.Error(codes.Unimplemented, "roadmap generation not configured")
	}
	if req.GetGenerationId() == "" {
		return nil, status.Error(codes.InvalidArgument, "generation_id is required")
	}
	g, err := s.cancelGeneration.Handle(ctx, actor.UserID, req.GetGenerationId())
	if err != nil {
		return nil, mapDomainErr(err)
	}
	return &pbmsg.CancelRoadmapGenerationResponse{Generation: generationToPB(&g)}, nil
}

func generationToPB(g *generation.Generation) *pbmsg.RoadmapGeneration {
	if g == nil {
		return nil
	}
	return &pbmsg.RoadmapGeneration{
		GenerationId:         g.ID,
		Status:               generationStatusToPB(g.Status),
		Trigger:              string(g.Trigger),
		Error:                g.Error,
		CreatedAt:            g.CreatedAt.UTC().Format(time.RFC3339),
		StartedAt:            optionalRFC3339(g.StartedAt),
		FinishedAt:           optionalRFC3339(g.FinishedAt),
		RoadmapId:            g.RoadmapID,
		PendingProfileChange: g.PendingProfileChange,
	}
}

func optionalRFC3339(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func generationStatusToPB(s generation.Status) pbmsg.RoadmapGenerationStatus {
	switch s {
	case generation.StatusQueued:
		return pbmsg.RoadmapGenerationStatus_ROADMAP_GENERATION_STATUS_QUEUED
	case generation.StatusRunning:
		return pbmsg.RoadmapGenerationStatus_ROADMAP_GENERATION_STATUS_RUNNING
	case generation.StatusSucceeded:
		return pbmsg.RoadmapGenerationStatus_ROADMAP_GENERATION_STATUS_SUCCEEDED
	case generation.StatusFailed:
		return pbmsg.RoadmapGenerationStatus_ROADMAP_GENERATION_STATUS_FAILED
	case generation.StatusCancelled:
		return pbmsg.RoadmapGenerationStatus_ROADMAP_GENERATION_STATUS_CANCELLED
	default:
		return pbmsg.RoadmapGenerationStatus_ROADMAP_GENERATION_STATUS_UNSPECIFIED
	}
}
