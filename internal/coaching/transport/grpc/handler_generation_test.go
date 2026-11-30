package grpc

import (
	"fmt"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/coaching/domain/generation"
	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
	pbmsg "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/coaching/v1/message"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestMapDomainErr_Generations(t *testing.T) {
	for err, want := range map[error]codes.Code{
		fmt.Errorf("%w: missing weight", generation.ErrProfileIncomplete): codes.FailedPrecondition,
		roadmap.ErrActiveRoadmapExists:                                    codes.AlreadyExists,
		generation.ErrNotFound:                                            codes.NotFound,
	} {
		if got := status.Code(mapDomainErr(err)); got != want {
			t.Errorf("mapDomainErr(%v) = %v, want %v", err, got, want)
		}
	}
}

func TestGenerationToPB(t *testing.T) {
	created := time.Date(2026, 11, 29, 8, 0, 0, 0, time.UTC)
	started := created.Add(time.Minute)
	pb := generationToPB(&generation.Generation{
		ID: "gen-1", Status: generation.StatusRunning, Trigger: generation.TriggerUser,
		CreatedAt: created, StartedAt: &started, PendingProfileChange: true,
	})
	if pb.GetGenerationId() != "gen-1" || pb.GetStatus() != pbmsg.RoadmapGenerationStatus_ROADMAP_GENERATION_STATUS_RUNNING {
		t.Fatalf("got %v", pb)
	}
	if pb.GetCreatedAt() != "2026-11-29T08:00:00Z" || pb.GetStartedAt() != "2026-11-29T08:01:00Z" || pb.GetFinishedAt() != "" {
		t.Fatalf("timestamps = %q %q %q", pb.GetCreatedAt(), pb.GetStartedAt(), pb.GetFinishedAt())
	}
	if !pb.GetPendingProfileChange() || pb.GetTrigger() != "USER" {
		t.Fatalf("got %v", pb)
	}
	if generationToPB(nil) != nil {
		t.Fatal("no generation maps to nil")
	}
}
