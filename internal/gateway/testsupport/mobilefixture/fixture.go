package mobilefixture

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/viethung213/gym-companion/internal/gateway/proxy"
	workoutmessage "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/workout_execution/v1/message"
	workoutservice "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/workout_execution/v1/service"
	authmessage "github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/auth/v1/message"
	authservice "github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/auth/v1/service"
	notificationservice "github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/notification/v1/service"
	exercisemessage "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/exercise/v1/message"
	exerciseservice "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/exercise/v1/service"
	gamificationservice "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/gamification/v1/service"
	profileservice "github.com/viethung213/gym-companion/internal/gen/go/contracts/supporting/profile/v1/service"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const (
	Identifier   = "mobile-fixture@example.invalid"
	Password     = "native-grpc-fixture"
	userID       = "native-fixture-user"
	refreshToken = "native-fixture-refresh"
)

// Server exercises native TLS, the production HTTP/2 proxy and generated RPCs.
// Its synthetic auth/data are transport fixtures, not production behavior tests.
type Server struct {
	URL      string
	CAFile   string
	upstream *grpc.Server
	edge     *httptest.Server
	workers  sync.WaitGroup
	serveErr chan error
	closed   sync.Once
}

type handler struct {
	authservice.UnimplementedAuthServiceServer
	workoutservice.UnimplementedWorkoutExecutionServiceServer
	exerciseservice.UnimplementedExerciseServiceServer
	profileservice.UnimplementedProfileServiceServer
	notificationservice.UnimplementedNotificationServiceServer
	gamificationservice.UnimplementedGamificationServiceServer

	profile  profileFixture
	activity activityFixture
	secret   []byte
}

var (
	_ authservice.AuthServiceServer                 = (*handler)(nil)
	_ workoutservice.WorkoutExecutionServiceServer  = (*handler)(nil)
	_ exerciseservice.ExerciseServiceServer         = (*handler)(nil)
	_ profileservice.ProfileServiceServer           = (*handler)(nil)
	_ notificationservice.NotificationServiceServer = (*handler)(nil)
	_ gamificationservice.GamificationServiceServer = (*handler)(nil)
)

func Start(parent, address string) (*Server, error) {
	if address != "" {
		host, _, err := net.SplitHostPort(address)
		if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
			return nil, errors.New("fixture listener must use a loopback IP address")
		}
	}
	certificate, authority, err := certificates()
	if err != nil {
		return nil, err
	}
	directory, err := os.MkdirTemp(parent, "fitai-native-")
	if err != nil {
		return nil, fmt.Errorf("create fixture directory: %w", err)
	}
	caFile := filepath.Join(directory, "ca.pem")
	if err = os.WriteFile(caFile, authority, 0o600); err != nil {
		return nil, fmt.Errorf("write fixture CA: %w", err)
	}
	upstreamListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen for fixture upstream: %w", err)
	}
	secret := make([]byte, 32)
	if _, err = rand.Read(secret); err != nil {
		return nil, errors.Join(err, upstreamListener.Close())
	}
	rpc := grpc.NewServer()
	implementation := &handler{secret: secret}
	authservice.RegisterAuthServiceServer(rpc, implementation)
	workoutservice.RegisterWorkoutExecutionServiceServer(rpc, implementation)
	exerciseservice.RegisterExerciseServiceServer(rpc, implementation)
	profileservice.RegisterProfileServiceServer(rpc, implementation)
	notificationservice.RegisterNotificationServiceServer(rpc, implementation)
	gamificationservice.RegisterGamificationServiceServer(rpc, implementation)
	target := &url.URL{Scheme: "http", Host: upstreamListener.Addr().String()}
	edge := httptest.NewUnstartedServer(proxy.NewEngine().CreateProxy(target))
	if address != "" {
		if err = edge.Listener.Close(); err != nil {
			return nil, errors.Join(err, upstreamListener.Close())
		}
		edge.Listener, err = net.Listen("tcp", address)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("listen for fixture TLS: %w", err), upstreamListener.Close())
		}
	}
	edge.EnableHTTP2 = true
	edge.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{certificate}}
	server := &Server{CAFile: caFile, upstream: rpc, edge: edge, serveErr: make(chan error, 1)}
	server.workers.Go(func() { server.serveErr <- rpc.Serve(upstreamListener) })
	edge.StartTLS()
	server.URL = edge.URL
	return server, nil
}

func (s *Server) Close() error {
	s.closed.Do(func() {
		s.edge.CloseClientConnections()
		s.edge.Close()
		s.upstream.Stop()
		s.workers.Wait()
	})
	select {
	case err := <-s.serveErr:
		if err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			return err
		}
	default:
	}
	return nil
}

func (h *handler) tokens() (*authmessage.LoginResponse, error) {
	encoded, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Subject: userID, Issuer: "fitai-native-fixture",
		IssuedAt: jwt.NewNumericDate(time.Now()), ExpiresAt: jwt.NewNumericDate(time.Now().Add(10 * time.Minute)),
	}).SignedString(h.secret)
	if err != nil {
		return nil, status.Error(codes.Internal, "fixture token signing failed")
	}
	return &authmessage.LoginResponse{AccessToken: encoded, RefreshToken: refreshToken, UserId: userID}, nil
}

func (h *handler) authorized(ctx context.Context) error {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return status.Error(codes.Unauthenticated, "fixture requires bearer metadata")
	}
	values := md.Get("authorization")
	if len(values) != 1 || !strings.HasPrefix(values[0], "Bearer ") {
		return status.Error(codes.Unauthenticated, "fixture requires bearer metadata")
	}
	_, err := jwt.Parse(strings.TrimPrefix(values[0], "Bearer "), func(*jwt.Token) (any, error) { return h.secret, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer("fitai-native-fixture"), jwt.WithSubject(userID))
	if err != nil {
		return status.Error(codes.Unauthenticated, "fixture bearer invalid")
	}
	return nil
}

func (h *handler) Login(_ context.Context, request *authmessage.LoginRequest) (*authmessage.LoginResponse, error) {
	if request.GetIdentifier() != Identifier || request.GetPassword() != Password {
		return nil, status.Error(codes.Unauthenticated, "fixture credentials invalid")
	}
	return h.tokens()
}

func (h *handler) RefreshToken(_ context.Context, request *authmessage.RefreshTokenRequest) (*authmessage.RefreshTokenResponse, error) {
	if request.GetRefreshToken() != refreshToken {
		return nil, status.Error(codes.Unauthenticated, "fixture refresh invalid")
	}
	tokens, err := h.tokens()
	if err != nil {
		return nil, err
	}
	return &authmessage.RefreshTokenResponse{AccessToken: tokens.AccessToken, RefreshToken: tokens.RefreshToken}, nil
}

func (h *handler) Logout(ctx context.Context, request *authmessage.LogoutRequest) (*authmessage.LogoutResponse, error) {
	if err := h.authorized(ctx); err != nil {
		return nil, err
	}
	if request.GetRefreshToken() != refreshToken {
		return nil, status.Error(codes.Unauthenticated, "fixture refresh invalid")
	}
	return &authmessage.LogoutResponse{Success: true}, nil
}

func (h *handler) GetActiveWorkoutSession(
	ctx context.Context, _ *workoutmessage.GetActiveWorkoutSessionRequest,
) (*workoutmessage.GetActiveWorkoutSessionResponse, error) {
	if err := h.authorized(ctx); err != nil {
		return nil, err
	}
	return &workoutmessage.GetActiveWorkoutSessionResponse{}, nil
}

func (h *handler) SearchExercises(ctx context.Context, _ *exercisemessage.SearchExercisesRequest) (*exercisemessage.SearchExercisesResponse, error) {
	if err := h.authorized(ctx); err != nil {
		return nil, err
	}
	return &exercisemessage.SearchExercisesResponse{Exercises: []*exercisemessage.ExerciseInfo{{
		Id: "fixture-squat", Name: "Squat · tập chậm", Instructions: []string{"Dữ liệu kiểm tra transport."},
	}}}, nil
}

func (h *handler) StreamSoloMatchTracking(stream workoutservice.WorkoutExecutionService_StreamSoloMatchTrackingServer) error {
	if err := h.authorized(stream.Context()); err != nil {
		return err
	}
	for {
		request, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		value := request.GetAbort().GetReason()
		if value == "invalid" {
			return status.Error(codes.FailedPrecondition, "form không hợp lệ")
		}
		if err := stream.Send(&workoutmessage.StreamSoloMatchTrackingResponse{RepPhase: value}); err != nil {
			return err
		}
	}
}

func certificates() (tls.Certificate, []byte, error) {
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	root := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "FITAI local native test CA"},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	rootDER, err := x509.CreateCertificate(rand.Reader, root, root, &caKey.PublicKey, caKey)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "localhost"},
		NotBefore: root.NotBefore, NotAfter: root.NotAfter,
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("10.0.2.2")}, DNSNames: []string{"localhost"},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, root, &key.PublicKey, caKey)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	return tls.Certificate{Certificate: [][]byte{leafDER, rootDER}, PrivateKey: key}, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: rootDER}), nil
}
