package grpc_test

import (
	"testing"

	"github.com/viethung213/gym-companion/internal/solo_match/application/dto"
	soloGrpc "github.com/viethung213/gym-companion/internal/solo_match/transport/grpc"
)

func TestToSoloMatchView_SourceAndCheckIn(t *testing.T) {
	view := soloGrpc.ToSoloMatchView(&dto.SoloMatchDTO{MatchID: "m", Source: "INVITE", CheckInSeconds: 180})
	if view.GetSource() != "INVITE" || view.GetCheckInSeconds() != 180 {
		t.Fatalf("source=%q checkIn=%d", view.GetSource(), view.GetCheckInSeconds())
	}
}
