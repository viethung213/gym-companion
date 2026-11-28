package adapters_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/infrastructure/adapters"
	profilemsg "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/profile/v1/message"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/profile/v1/service/profilev1serviceconnect"
)

type slotWriterHandler struct {
	profilev1serviceconnect.UnimplementedProfileServiceHandler
	replaceFn func(ctx context.Context, req *profilemsg.ReplaceWorkoutSlotRequest) (*profilemsg.ReplaceWorkoutSlotResponse, error)
}

func (h *slotWriterHandler) ReplaceWorkoutSlot(
	ctx context.Context, req *profilemsg.ReplaceWorkoutSlotRequest,
) (*profilemsg.ReplaceWorkoutSlotResponse, error) {
	return h.replaceFn(ctx, req)
}

func newSlotWriter(t *testing.T, h *slotWriterHandler) *adapters.ConnectWorkoutSlotWriter {
	t.Helper()
	mux := http.NewServeMux()
	connServer := connect.NewServer()
	profilev1serviceconnect.RegisterProfileServiceHandler(connServer, h)
	connecthttp.Mount(mux, connServer)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return adapters.NewConnectWorkoutSlotWriter(server.URL, "test-secret", server.Client())
}

func TestConnectWorkoutSlotWriter_SendsSlotsWithInternalToken(t *testing.T) {
	var got *profilemsg.ReplaceWorkoutSlotRequest
	w := newSlotWriter(t, &slotWriterHandler{replaceFn: func(ctx context.Context, req *profilemsg.ReplaceWorkoutSlotRequest) (*profilemsg.ReplaceWorkoutSlotResponse, error) {
		got = req
		info, ok := connect.CallInfoForServerContext(ctx)
		require.True(t, ok)
		assert.NotEmpty(t, info.RequestHeader().Get("X-Internal-Token"))
		return &profilemsg.ReplaceWorkoutSlotResponse{}, nil
	}})

	require.NoError(t, w.ReplaceSlot(context.Background(), "user-1", "wed:17:30-19:00", "thu:17:30-19:00"))
	require.NotNil(t, got)
	assert.Equal(t, "user-1", got.GetUserId())
	assert.Equal(t, "wed:17:30-19:00", got.GetFromSlot())
	assert.Equal(t, "thu:17:30-19:00", got.GetToSlot())
}

func TestConnectWorkoutSlotWriter_MapsFailedPrecondition(t *testing.T) {
	w := newSlotWriter(t, &slotWriterHandler{replaceFn: func(context.Context, *profilemsg.ReplaceWorkoutSlotRequest) (*profilemsg.ReplaceWorkoutSlotResponse, error) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "workout slot not found")
	}})

	err := w.ReplaceSlot(context.Background(), "user-1", "wed:17:30-19:00", "")
	assert.ErrorIs(t, err, port.ErrSlotNotReplaceable)
}

func TestConnectWorkoutSlotWriter_OtherErrorsPassThrough(t *testing.T) {
	w := newSlotWriter(t, &slotWriterHandler{replaceFn: func(context.Context, *profilemsg.ReplaceWorkoutSlotRequest) (*profilemsg.ReplaceWorkoutSlotResponse, error) {
		return nil, connect.NewError(connect.CodeUnavailable, "down")
	}})

	err := w.ReplaceSlot(context.Background(), "user-1", "wed:17:30-19:00", "")
	require.Error(t, err)
	assert.NotErrorIs(t, err, port.ErrSlotNotReplaceable)
}
