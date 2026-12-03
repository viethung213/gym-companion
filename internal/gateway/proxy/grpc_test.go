package proxy

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	workoutmessage "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/workout_execution/v1/message"
	workoutconnect "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/workout_execution/v1/service/workoutexecutionv1serviceconnect"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"
)

type echoTrackingHandler struct {
	workoutconnect.UnimplementedWorkoutExecutionServiceHandler
}

func (echoTrackingHandler) StreamSoloMatchTracking(ctx context.Context, stream workoutconnect.WorkoutExecutionServiceStreamSoloMatchTrackingServerStream) error {
	info, ok := connect.CallInfoForServerContext(ctx)
	if !ok {
		return errors.New("missing call info")
	}
	info.ResponseHeader().Set("X-Upstream", "h2c")
	for {
		request, err := stream.Receive()
		if errors.Is(err, io.EOF) {
			info.ResponseTrailer().Set("X-End", "done")
			return nil
		}
		if err != nil {
			return err
		}
		value := request.GetAbort().GetReason()
		if value == "invalid" {
			return connect.NewError(connect.CodeFailedPrecondition, "form invalid")
		}
		if err := stream.Send(&workoutmessage.StreamSoloMatchTrackingResponse{RepPhase: value}); err != nil {
			return err
		}
	}
}

func TestNativeGRPCBidiThroughHTTP2Proxy(t *testing.T) {
	t.Parallel()
	testNativeGRPCBidi(t, true)
}

func TestNativeGRPCBidiDirect(t *testing.T) {
	t.Parallel()
	testNativeGRPCBidi(t, false)
}

func testNativeGRPCBidi(t *testing.T, throughProxy bool) {
	t.Helper()
	const method = workoutconnect.WorkoutExecutionServiceStreamSoloMatchTrackingProcedure
	server := connect.NewServer()
	workoutconnect.RegisterWorkoutExecutionServiceHandler(server, echoTrackingHandler{})
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	upstream := httptest.NewServer(h2c.NewHandler(mux, &http2.Server{}))
	defer upstream.Close()
	target, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	engine := NewEngine()
	defer engine.h2cTransport.CloseIdleConnections()
	var edgeHandler http.Handler = mux
	if throughProxy {
		edgeHandler = engine.CreateProxy(target)
	}
	edge := httptest.NewUnstartedServer(edgeHandler)
	edge.EnableHTTP2 = true
	edge.StartTLS()
	defer edge.Close()
	roots := x509.NewCertPool()
	roots.AddCert(edge.Certificate())
	conn, err := grpc.NewClient(strings.TrimPrefix(edge.URL, "https://"),
		grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
			RootCAs: roots, MinVersion: tls.VersionTLS12,
		})))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	descriptor := &grpc.StreamDesc{ClientStreams: true, ServerStreams: true}
	stream, err := conn.NewStream(ctx, descriptor, method)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"đầu tiên", "second"} {
		if err := stream.SendMsg(trackingRequest(value)); err != nil {
			t.Fatal(err)
		}
		var response workoutmessage.StreamSoloMatchTrackingResponse
		if err := stream.RecvMsg(&response); err != nil {
			t.Fatal(err)
		}
		if response.GetRepPhase() != value {
			t.Fatalf("got %q, want %q before closing the request stream", response.GetRepPhase(), value)
		}
	}
	if err := stream.CloseSend(); err != nil {
		t.Fatal(err)
	}
	if err := stream.RecvMsg(&workoutmessage.StreamSoloMatchTrackingResponse{}); !errors.Is(err, io.EOF) {
		t.Fatalf("got %v, want EOF", err)
	}
	if got := stream.Trailer().Get("x-end"); len(got) != 1 || got[0] != "done" {
		t.Fatalf("got trailer %v, want done", got)
	}
	stream, err = conn.NewStream(ctx, descriptor, method)
	if err != nil {
		t.Fatal(err)
	}
	if err := stream.SendMsg(trackingRequest("invalid")); err != nil {
		t.Fatal(err)
	}
	if err := stream.RecvMsg(&workoutmessage.StreamSoloMatchTrackingResponse{}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("got %v, want FAILED_PRECONDITION", err)
	}
}

func trackingRequest(value string) *workoutmessage.StreamSoloMatchTrackingRequest {
	return &workoutmessage.StreamSoloMatchTrackingRequest{
		Payload: &workoutmessage.StreamSoloMatchTrackingRequest_Abort{
			Abort: &workoutmessage.SoloTrackingAbort{Reason: value},
		},
	}
}
