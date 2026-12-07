package webtransport

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/quic-go/quic-go/http3"
	wt "github.com/quic-go/webtransport-go"
	msg "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/workout_execution/v1/message"
	"github.com/viethung213/gym-companion/internal/shared/internaltoken"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/command"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/port"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/service"
	"github.com/viethung213/gym-companion/internal/workout_execution/infrastructure/rule"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type mockLiveSync struct{}

func (m *mockLiveSync) RegisterParticipant(ctx context.Context, matchID, userID, exerciseID string) error {
	return nil
}
func (m *mockLiveSync) UnregisterParticipant(ctx context.Context, matchID, userID string) error {
	return nil
}
func (m *mockLiveSync) MarkMatchClosed(context.Context, string) error { return nil }

func (m *mockLiveSync) IsMatchClosed(context.Context, string) (bool, error) { return false, nil }

func (m *mockLiveSync) IsMatchReady(ctx context.Context, matchID string) (bool, error) {
	return true, nil
}
func (m *mockLiveSync) ClaimRoomReadyEmit(_ context.Context, _ string) (bool, error) {
	return true, nil
}
func (m *mockLiveSync) ReleaseRoomReadyEmit(_ context.Context, _ string) error {
	return nil
}
func (m *mockLiveSync) ParticipantCount(ctx context.Context, matchID string) (int, error) {
	return 2, nil
}
func (m *mockLiveSync) PublishMyProgress(ctx context.Context, matchID string, prog port.ParticipantProgress) error {
	return nil
}
func (m *mockLiveSync) GetMyProgress(ctx context.Context, matchID, userID string) (*port.ParticipantProgress, error) {
	return nil, nil
}
func (m *mockLiveSync) GetOpponentProgress(ctx context.Context, matchID, userID string) (*port.ParticipantProgress, error) {
	return &port.ParticipantProgress{UserID: "opp-1", Status: "COMPLETED", Value: 3, FormScore: 90}, nil
}
func (m *mockLiveSync) SubscribeMatchUpdates(ctx context.Context, matchID, userID string) (<-chan port.ParticipantProgress, func(), error) {
	ch := make(chan port.ParticipantProgress)
	return ch, func() { close(ch) }, nil
}
func (m *mockLiveSync) DelRoom(ctx context.Context, matchID string) error {
	return nil
}
func (m *mockLiveSync) SetActiveUserMatch(ctx context.Context, userID string, cfg port.ActiveMatchConfig) error {
	return nil
}
func (m *mockLiveSync) GetActiveUserMatch(ctx context.Context, userID string) (*port.ActiveMatchConfig, error) {
	return nil, nil
}
func (m *mockLiveSync) ClearActiveUserMatch(ctx context.Context, userID string) error {
	return nil
}

const goodToken = "good-token"

func newTestServer(t *testing.T) *Server {
	t.Helper()
	ruleProv := rule.NewCachedRuleProvider(nil, nil)
	squatRule, err := rule.ParseMotionRuleBytes("squat", "Squat", "SIDE", []byte(`{
		"schema_version": "2.0",
		"exercise": "squat",
		"rep_type": "counted",
		"phase_detection": {
			"metric": "knee_angle",
			"compute": {
				"joints": [11, 13, 15],
				"mirror_joints": [12, 14, 16],
				"side_mode": "best_conf",
				"formula": "rad2deg(acos(clamp(dot(P[11]-P[13], P[15]-P[13]) / (norm(P[11]-P[13]) * norm(P[15]-P[13]) + 1e-6), -1, 1)))"
			},
			"thresholds": {
				"rest": { "gt": 160 },
				"transition": { "gt": 100, "lte": 160 },
				"active": { "lte": 100 }
			}
		},
		"prerequisites": [
			{
				"error_code": "ERR_PREREQ_STANDING_UPRIGHT",
				"compute": {
					"joints": [15, 5],
					"mirror_joints": [16, 6],
					"side_mode": "midpoint",
					"formula": "rad2deg(asin(clamp(abs(P[5].y - P[15].y) / (norm(P[5] - P[15]) + 1e-6), 0, 1)))"
				},
				"compare": { "gte": 45.0 }
			}
		],
		"rules": []
	}`))
	if err != nil {
		t.Fatalf("ParseMotionRuleBytes: %v", err)
	}
	ruleProv.SetRule("squat", squatRule)
	evaluator := service.NewDefaultRuleEvaluator()
	soloSvc := command.NewSoloTrackingService(ruleProv, evaluator, &mockLiveSync{}, nil, nil, nil)
	s, err := New(Config{
		Addr:    "127.0.0.1:0",
		Service: soloSvc,
		Validator: func(_ context.Context, token string) (string, string, error) {
			if token == goodToken {
				return "user-wt-1", "User", nil
			}
			return "", "", errors.New("bad token")
		},
		IdleTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := s.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// squatFrame builds a COCO-17 side-view skeleton whose knee angle (P11-P13-P15) equals kneeDeg,
// with upright standing posture and torso aligned with the shin (clean squat with no form errors).
func squatFrame(kneeDeg float64, at time.Time) *msg.StreamSoloMatchTrackingRequest {
	const ax, ay, kx, ky = 0.50, 0.90, 0.54, 0.70
	vx, vy := ax-kx, ay-ky
	baseAng := math.Atan2(vy, vx)
	hipAng := baseAng - kneeDeg*(math.Pi/180.0)
	hx, hy := kx+0.22*math.Cos(hipAng), ky+0.22*math.Sin(hipAng)
	shinAng := math.Atan2(ky-ay, kx-ax)
	sx, sy := hx+0.28*math.Cos(shinAng), hy+0.28*math.Sin(shinAng)

	pt := func(i int, x, y float64) *msg.SkeletonLandmark {
		return &msg.SkeletonLandmark{LandmarkIndex: int32(i), X: float32(x), Y: float32(y), Visibility: 0.95, Presence: 0.95}
	}
	var lms []*msg.SkeletonLandmark
	for i := 0; i < 17; i++ {
		lms = append(lms, pt(i, 0.5, 0.5))
	}
	lms[0] = pt(0, sx+0.02, sy-0.08)
	for _, i := range []int{5, 6} {
		lms[i] = pt(i, sx, sy)
	}
	for _, i := range []int{11, 12} {
		lms[i] = pt(i, hx, hy)
	}
	for _, i := range []int{13, 14} {
		lms[i] = pt(i, kx, ky)
	}
	for _, i := range []int{15, 16} {
		lms[i] = pt(i, ax, ay)
	}
	return &msg.StreamSoloMatchTrackingRequest{Payload: &msg.StreamSoloMatchTrackingRequest_Frame{
		Frame: &msg.SoloTrackingFrame{Timestamp: timestamppb.New(at), Landmarks: lms, CameraAngle: "side"},
	}}
}

func configReq(matchID string) *msg.StreamSoloMatchTrackingRequest {
	return &msg.StreamSoloMatchTrackingRequest{Payload: &msg.StreamSoloMatchTrackingRequest_Config{
		Config: &msg.SoloTrackingConfig{
			MatchId: matchID, PlanId: "plan-1", ExerciseId: "squat",
			ChallengeType: msg.SoloChallengeType_SOLO_CHALLENGE_TYPE_REPS, CameraAngle: "side",
		},
	}}
}

// repAngles is one full squat rep sampled at 20 Hz: 170° -> 85° -> 170°.
func repAngles() []float64 {
	var a []float64
	for i := 0; i <= 12; i++ {
		a = append(a, 170-float64(i)/12*85)
	}
	for i := 0; i < 5; i++ {
		a = append(a, 85)
	}
	for i := 11; i >= 0; i-- {
		a = append(a, 170-float64(i)/12*85)
	}
	return a
}

// exchange abstracts one client transport so the same scenario runs over WebTransport and WebSocket.
type exchange struct {
	send func(*msg.StreamSoloMatchTrackingRequest) error
	recv func() (*msg.StreamSoloMatchTrackingResponse, error)
}

// runBicepScenario streams 3 reps and returns every response received, then submits and returns the final one.
func runBicepScenario(t *testing.T, ex exchange, matchID string) (frames []*msg.StreamSoloMatchTrackingResponse, final *msg.StreamSoloMatchTrackingResponse) {
	t.Helper()
	if err := ex.send(configReq(matchID)); err != nil {
		t.Fatalf("send config: %v", err)
	}
	if _, err := ex.recv(); err != nil {
		t.Fatalf("recv config ack: %v", err)
	}

	ts := time.Now()
	for rep := 0; rep < 3; rep++ {
		for _, ang := range repAngles() {
			ts = ts.Add(50 * time.Millisecond)
			if err := ex.send(squatFrame(ang, ts)); err != nil {
				t.Fatalf("send frame: %v", err)
			}
			resp, err := ex.recv()
			if err != nil {
				t.Fatalf("recv frame response: %v", err)
			}
			frames = append(frames, resp)
		}
	}

	if err := ex.send(&msg.StreamSoloMatchTrackingRequest{Payload: &msg.StreamSoloMatchTrackingRequest_Submit{Submit: &msg.SoloTrackingSubmit{}}}); err != nil {
		t.Fatalf("send submit: %v", err)
	}
	final, err := ex.recv()
	if err != nil {
		t.Fatalf("recv submit response: %v", err)
	}
	return frames, final
}

func assertBicepOutcome(t *testing.T, frames []*msg.StreamSoloMatchTrackingResponse, final *msg.StreamSoloMatchTrackingResponse) {
	t.Helper()
	last := frames[len(frames)-1]
	if last.MyConfirmedValue != 3 {
		t.Errorf("confirmed reps after 3 real curls = %d, want 3", last.MyConfirmedValue)
	}
	if !last.PersonDetected {
		t.Error("person_detected must be true while a skeleton is streamed")
	}
	var sawActive, sawRest bool
	var minAngle, maxAngle float32 = 999, 0
	for _, f := range frames {
		switch f.RepPhase {
		case "ACTIVE":
			sawActive = true
		case "REST":
			sawRest = true
		}
		if f.CurrentAngle > 0 {
			minAngle = min(minAngle, f.CurrentAngle)
			maxAngle = max(maxAngle, f.CurrentAngle)
		}
		if len(f.DetectedErrors) != 0 {
			t.Fatalf("clean-form curls must emit no confirmed errors, got %v", f.DetectedErrors)
		}
	}
	if !sawActive || !sawRest {
		t.Errorf("server must report rep_phase transitions: sawActive=%v sawRest=%v", sawActive, sawRest)
	}
	// The server computes the angle, not the client: it must track the 60°..170° sweep we streamed.
	if minAngle > 90 || maxAngle < 165 {
		t.Errorf("server-measured angle range [%.1f, %.1f], want ≈[85, 170]", minAngle, maxAngle)
	}
	if !final.MatchEnded || !final.IsCompleted || final.MyConfirmedValue != 3 {
		t.Errorf("submit on single-player set must end the stream with 3 reps, got ended=%v completed=%v reps=%d",
			final.MatchEnded, final.IsCompleted, final.MyConfirmedValue)
	}
}

// pinnedTLS mimics the browser's serverCertificateHashes behaviour: no CA chain, only the SHA-256 pin.
func pinnedTLS(hashB64 string) *tls.Config {
	want, _ := base64.StdEncoding.DecodeString(hashB64)
	return &tls.Config{
		InsecureSkipVerify: true, // chain is replaced by the pin check below
		NextProtos:         []string{http3.NextProtoH3},
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) == 0 {
				return errors.New("no peer certificate")
			}
			got := sha256.Sum256(raw[0])
			if string(got[:]) != string(want) {
				return errors.New("certificate pin mismatch")
			}
			return nil
		},
	}
}

func dialSoloWT(t *testing.T, s *Server, token string, hashB64 string) (*wt.Session, *http.Response, error) {
	t.Helper()
	addr, ok := s.Addr().(interface{ String() string })
	if !ok {
		t.Fatal("s.Addr() does not implement String()")
	}
	port := addr.String()
	u := fmt.Sprintf("https://%s%s?token=%s", port, SoloWebTransportPath, url.QueryEscape(token))
	tr := &wt.Transport{TLSClientConfig: pinnedTLS(hashB64)}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp, sess, err := tr.Dial(ctx, u, nil)
	return sess, resp, err
}

func TestWebTransport_RealQUICSession_ServerIsAuthoritativeReferee(t *testing.T) {
	s := newTestServer(t)
	sess, _, err := dialSoloWT(t, s, goodToken, s.CertHashBase64())
	if err != nil {
		t.Fatalf("WebTransport dial over real QUIC failed: %v", err)
	}
	defer func() { _ = sess.CloseWithError(0, "") }()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	stream, err := sess.OpenStreamSync(ctx)
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	r := bufio.NewReader(stream)
	ex := exchange{
		send: func(req *msg.StreamSoloMatchTrackingRequest) error {
			b, _ := proto.Marshal(req)
			return writeMessage(stream, b)
		},
		recv: func() (*msg.StreamSoloMatchTrackingResponse, error) {
			_ = stream.SetReadDeadline(time.Now().Add(5 * time.Second))
			raw, err := readMessage(r)
			if err != nil {
				return nil, err
			}
			out := &msg.StreamSoloMatchTrackingResponse{}
			return out, proto.Unmarshal(raw, out)
		},
	}
	frames, final := runBicepScenario(t, ex, "live-wt-test-1")
	assertBicepOutcome(t, frames, final)
}

func TestWebTransport_RejectsBadTokenAndWrongPin(t *testing.T) {
	s := newTestServer(t)

	if _, resp, err := dialSoloWT(t, s, "wrong-token", s.CertHashBase64()); err == nil {
		t.Fatal("dial with invalid JWT must fail")
	} else if resp != nil && resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid JWT status = %d, want 401", resp.StatusCode)
	}

	wrongPin := base64.StdEncoding.EncodeToString(make([]byte, 32))
	if _, _, err := dialSoloWT(t, s, goodToken, wrongPin); err == nil {
		t.Fatal("dial with a mismatching certificate pin must fail (MITM protection)")
	}
}

func TestConfigHandler_ReturnsPinMatchingServedCertificate(t *testing.T) {
	s := newTestServer(t)
	ts := httptest.NewServer(s.ConfigHandler())
	defer ts.Close()

	// No token -> 401
	resp, err := http.Get(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("config without token = %d, want 401", resp.StatusCode)
	}

	resp, err = http.Get(ts.URL + "?token=" + goodToken)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var cfg ConfigResponse
	if err := json.NewDecoder(resp.Body).Decode(&cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.CertHashB64 != s.CertHashBase64() {
		t.Errorf("config pin %q != server pin %q", cfg.CertHashB64, s.CertHashBase64())
	}
	if !strings.HasPrefix(cfg.SoloURL, "https://127.0.0.1:") || !strings.HasSuffix(cfg.SoloURL, SoloWebTransportPath) {
		t.Errorf("unexpected WebTransport SoloURL %q", cfg.SoloURL)
	}
	exp, err := time.Parse(time.RFC3339, cfg.CertExpiresAt)
	if err != nil || time.Until(exp) > 14*24*time.Hour {
		t.Errorf("cert must expire within 14 days (browser limit for serverCertificateHashes), got %v err=%v", cfg.CertExpiresAt, err)
	}

	// The advertised pin must be usable end-to-end with the URL the config returned.
	u := cfg.SoloURL + "?token=" + goodToken
	tr := &wt.Transport{TLSClientConfig: pinnedTLS(cfg.CertHashB64)}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, sess, err := tr.Dial(ctx, u, nil)
	if err != nil {
		t.Fatalf("dial using URL+pin from config endpoint: %v", err)
	}
	_ = sess.CloseWithError(0, "")
}

func TestConfigHandler_AcceptsInternalHeaderWithoutExposingToken(t *testing.T) {
	ruleProv := rule.NewCachedRuleProvider(nil, nil)
	evaluator := service.NewDefaultRuleEvaluator()
	soloSvc := command.NewSoloTrackingService(ruleProv, evaluator, &mockLiveSync{}, nil, nil, nil)
	const secret = "test-internal-secret-for-stream-token"

	s, err := New(Config{
		Addr:    "127.0.0.1:0",
		Service: soloSvc,
		Validator: func(_ context.Context, token string) (string, string, error) {
			if claims, valErr := internaltoken.Validate(token, secret); valErr == nil {
				return claims.UserID, claims.Role, nil
			}
			if token == goodToken {
				return "user-wt-1", "User", nil
			}
			return "", "", errors.New("bad token")
		},
		IdleTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := s.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = s.Close() }()

	ts := httptest.NewServer(s.ConfigHandler())
	defer ts.Close()

	// Call config with X-Internal-Token header (simulating API Gateway forward)
	inTok, err := internaltoken.Generate("gateway-user-1", "Member", "test-req", 5*time.Minute, secret)
	if err != nil {
		t.Fatalf("generate internal token: %v", err)
	}
	req, _ := http.NewRequest(http.MethodGet, ts.URL, nil)
	req.Header.Set(middleware.HeaderInternalToken, inTok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("config with X-Internal-Token status = %d, want 200", resp.StatusCode)
	}
	var raw map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	if _, hasToken := raw["token"]; hasToken {
		t.Fatalf("ConfigResponse must not expose internal token, got %v", raw["token"])
	}
	if raw["soloFallbackPath"] != SoloWebSocketPath {
		t.Errorf("soloFallbackPath = %v, want %q", raw["soloFallbackPath"], SoloWebSocketPath)
	}
}

func TestSoloWebSocketFallback_SameProtocolSameReferee(t *testing.T) {
	s := newTestServer(t)
	ts := httptest.NewServer(s.SoloWebSocketHandler())
	defer ts.Close()

	if _, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(ts.URL, "http")+"?token=nope", nil); err == nil {
		t.Fatal("websocket with invalid JWT must be rejected")
	} else if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid JWT websocket status = %v, want 401", resp)
	}

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "?token=" + goodToken

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial solo websocket: %v", err)
	}
	defer conn.Close()
	ex := exchange{
		send: func(req *msg.StreamSoloMatchTrackingRequest) error {
			b, _ := proto.Marshal(req)
			return conn.WriteMessage(websocket.BinaryMessage, b)
		},
		recv: func() (*msg.StreamSoloMatchTrackingResponse, error) {
			_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			_, raw, err := conn.ReadMessage()
			if err != nil {
				return nil, err
			}
			out := &msg.StreamSoloMatchTrackingResponse{}
			return out, proto.Unmarshal(raw, out)
		},
	}
	frames, final := runBicepScenario(t, ex, "live-solo-ws-test-1")
	assertBicepOutcome(t, frames, final)
}

func TestFraming_RejectsOversizedAndTruncatedMessages(t *testing.T) {
	var sb strings.Builder
	// uvarint(1<<20) = 0x80 0x80 0x40 -> declared length far above maxMessageBytes
	sb.Write([]byte{0x80, 0x80, 0x40})
	if _, err := readMessage(bufio.NewReader(strings.NewReader(sb.String()))); !errors.Is(err, errMessageTooLarge) {
		t.Errorf("oversized declared length must be rejected, got %v", err)
	}
	if _, err := readMessage(bufio.NewReader(strings.NewReader("\x05ab"))); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("truncated body must be ErrUnexpectedEOF, got %v", err)
	}
}
