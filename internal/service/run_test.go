package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/proto/frame"
	"github.com/MikelCalvo/go-metin2-server/internal/session"
)

const (
	testHeaderStart uint16 = 0x9001
	testHeaderPing  uint16 = 0x9002
	testHeaderPong  uint16 = 0x9003
	testHeaderAsync uint16 = 0x9004
)

func TestServeLegacyLogsPhaseAwareSessionLifecycle(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp: %v", err)
	}
	defer listener.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuffer, nil))

	errCh := make(chan error, 1)
	go func() {
		errCh <- ServeLegacy(ctx, listener, logger, func() SessionFlow { return newPhaseAwareTestSessionFlow() })
	}()

	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatalf("dial tcp: %v", err)
	}
	defer conn.Close()

	start := readFrame(t, conn)
	if start.Header != testHeaderStart || string(start.Payload) != "hello" {
		t.Fatalf("unexpected start frame: header=0x%04x payload=%q", start.Header, string(start.Payload))
	}

	writeFrame(t, conn, frame.Encode(testHeaderPing, []byte("ping")))
	pong := readFrame(t, conn)
	if pong.Header != testHeaderPong || string(pong.Payload) != "pong" {
		t.Fatalf("unexpected pong frame: header=0x%04x payload=%q", pong.Header, string(pong.Payload))
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		logs := logBuffer.String()
		if strings.Contains(logs, `"msg":"legacy session started"`) &&
			strings.Contains(logs, `"phase":"HANDSHAKE"`) &&
			strings.Contains(logs, `"msg":"legacy session phase changed"`) &&
			strings.Contains(logs, `"from_phase":"HANDSHAKE"`) &&
			strings.Contains(logs, `"to_phase":"LOGIN"`) {
			cancel()
			select {
			case err := <-errCh:
				if err != nil {
					t.Fatalf("serve legacy returned error: %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("timeout waiting for ServeLegacy to stop")
			}
			return
		}
		time.Sleep(25 * time.Millisecond)
	}

	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("serve legacy returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for ServeLegacy to stop")
	}

	t.Fatalf("expected lifecycle logs, got %s", logBuffer.String())
}

func TestServeLegacyServesSessionFlowOverTCP(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp: %v", err)
	}
	defer listener.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- ServeLegacy(ctx, listener, testLogger(), newTestSessionFlow)
	}()

	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatalf("dial tcp: %v", err)
	}
	defer conn.Close()

	start := readFrame(t, conn)
	if start.Header != testHeaderStart || string(start.Payload) != "hello" {
		t.Fatalf("unexpected start frame: header=0x%04x payload=%q", start.Header, string(start.Payload))
	}

	writeFrame(t, conn, frame.Encode(testHeaderPing, []byte("ping")))

	pong := readFrame(t, conn)
	if pong.Header != testHeaderPong || string(pong.Payload) != "pong" {
		t.Fatalf("unexpected pong frame: header=0x%04x payload=%q", pong.Header, string(pong.Payload))
	}

	cancel()

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("serve legacy returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for ServeLegacy to stop")
	}
}

func TestServeLegacyClosesActiveConnectionsBeforeReturning(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp: %v", err)
	}
	defer listener.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- ServeLegacy(ctx, listener, testLogger(), newTestSessionFlow)
	}()

	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatalf("dial tcp: %v", err)
	}
	defer conn.Close()

	_ = readFrame(t, conn)

	cancel()

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("serve legacy returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for ServeLegacy to stop")
	}

	expectConnectionClose(t, conn)
}

// Shutdown contract: every Accept-loop exit closes all active sockets and waits
// for each flow's Close, exactly once. ErrClosed and cancellation return nil;
// other Accept errors remain wrapped. Closing the listener needs no cancellation.
func TestServeLegacyAcceptExitCleansSessions(t *testing.T) {
	acceptErr := errors.New("injected accept error")
	for _, tc := range []struct {
		name        string
		connections int
		trigger     string
	}{
		{"external listener close", 1, "close"},
		{"accept error", 1, "error"},
		{"cancel multiple", 2, "cancel"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var serving net.Listener = listener
			var failing *failAfterAcceptListener
			if tc.trigger == "error" {
				failing = &failAfterAcceptListener{Listener: listener, fail: make(chan struct{}), err: acceptErr}
				serving = failing
			}
			flows := make(chan *countingCloseFlow, tc.connections)
			errCh := make(chan error, 1)
			go func() {
				errCh <- ServeLegacy(ctx, serving, nil, func() SessionFlow {
					f := &countingCloseFlow{closing: make(chan struct{}), release: make(chan struct{})}
					flows <- f
					return f
				})
			}()
			var conns []net.Conn
			var active []*countingCloseFlow
			defer func() {
				for _, f := range active {
					f.unblock()
				}
				for _, conn := range conns {
					_ = conn.Close()
				}
			}()
			for i := 0; i < tc.connections; i++ {
				conn, err := net.Dial("tcp", listener.Addr().String())
				if err != nil {
					t.Fatal(err)
				}
				conns = append(conns, conn)
				start := readFrame(t, conn)
				if start.Header != testHeaderStart {
					t.Fatalf("unexpected start: %v", start)
				}
				active = append(active, <-flows)
			}
			switch tc.trigger {
			case "close":
				if err := listener.Close(); err != nil {
					t.Fatal(err)
				}
			case "error":
				close(failing.fail)
			case "cancel":
				cancel()
			}
			for _, f := range active {
				select {
				case <-f.closing:
				case <-time.After(2 * time.Second):
					t.Fatal("flow Close not called after Accept exit")
				}
			}
			select {
			case err := <-errCh:
				t.Fatalf("returned before flow Close completed: %v", err)
			default:
			}
			for _, f := range active {
				f.unblock()
			}
			select {
			case err := <-errCh:
				if tc.trigger == "error" {
					if !errors.Is(err, acceptErr) || !strings.Contains(err.Error(), "accept legacy tcp") {
						t.Fatalf("unexpected error: %v", err)
					}
				} else if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("ServeLegacy did not return")
			}
			for i, conn := range conns {
				expectConnectionClose(t, conn)
				if n := active[i].calls.Load(); n != 1 {
					t.Fatalf("flow Close called %d times", n)
				}
			}
		})
	}
}

type failAfterAcceptListener struct {
	net.Listener
	fail     chan struct{}
	err      error
	accepted bool
}

func (l *failAfterAcceptListener) Accept() (net.Conn, error) {
	if !l.accepted {
		l.accepted = true
		return l.Listener.Accept()
	}
	<-l.fail
	return nil, l.err
}

type countingCloseFlow struct {
	testSessionFlow
	calls   atomic.Int32
	closing chan struct{}
	release chan struct{}
	once    sync.Once
}

func (f *countingCloseFlow) Close() error {
	if f.calls.Add(1) == 1 {
		close(f.closing)
	}
	<-f.release
	return nil
}
func (f *countingCloseFlow) unblock() { f.once.Do(func() { close(f.release) }) }

func TestRunStartsOpsAndLegacyServers(t *testing.T) {
	pprofAddr := reserveLocalAddr(t)
	legacyAddr := reserveLocalAddr(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- Run(ctx, config.Service{
			Name:       "authd",
			PprofAddr:  pprofAddr,
			LegacyAddr: legacyAddr,
			PublicAddr: "127.0.0.1",
		}, testLogger(), newTestSessionFlow)
	}()

	waitForHealthz(t, pprofAddr, "authd ok\n")

	conn, err := net.Dial("tcp", legacyAddr)
	if err != nil {
		t.Fatalf("dial legacy tcp: %v", err)
	}

	start := readFrame(t, conn)
	if start.Header != testHeaderStart || string(start.Payload) != "hello" {
		_ = conn.Close()
		t.Fatalf("unexpected start frame: header=0x%04x payload=%q", start.Header, string(start.Payload))
	}

	writeFrame(t, conn, frame.Encode(testHeaderPing, []byte("ping")))
	pong := readFrame(t, conn)
	if pong.Header != testHeaderPong || string(pong.Payload) != "pong" {
		_ = conn.Close()
		t.Fatalf("unexpected pong frame: header=0x%04x payload=%q", pong.Header, string(pong.Payload))
	}
	_ = conn.Close()

	cancel()

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("run returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for Run to stop")
	}
}

func TestRunRejectsWildcardOpsBindBeforeStartingLegacyServer(t *testing.T) {
	legacyAddr := reserveLocalAddr(t)

	err := Run(context.Background(), config.Service{
		Name:       "gamed",
		PprofAddr:  ":6060",
		LegacyAddr: legacyAddr,
		PublicAddr: "127.0.0.1",
	}, testLogger(), newTestSessionFlow)
	if !errors.Is(err, config.ErrOpsAddrNotLoopback) {
		t.Fatalf("expected ErrOpsAddrNotLoopback, got %v", err)
	}

	listener, listenErr := net.Listen("tcp", legacyAddr)
	if listenErr != nil {
		t.Fatalf("expected legacy listener %s not to start after rejected ops config: %v", legacyAddr, listenErr)
	}
	_ = listener.Close()
}

func TestRunRejectsPartialDatabaseConfigBeforeStartingLegacyServer(t *testing.T) {
	legacyAddr := reserveLocalAddr(t)

	err := Run(context.Background(), config.Service{
		Name:           "gamed",
		PprofAddr:      reserveLocalAddr(t),
		LegacyAddr:     legacyAddr,
		PublicAddr:     "127.0.0.1",
		DatabaseDriver: "sqlite3",
	}, testLogger(), newTestSessionFlow)
	if !errors.Is(err, config.ErrDatabaseConfigIncomplete) {
		t.Fatalf("expected ErrDatabaseConfigIncomplete, got %v", err)
	}

	listener, listenErr := net.Listen("tcp", legacyAddr)
	if listenErr != nil {
		t.Fatalf("expected legacy listener %s not to start after rejected database config: %v", legacyAddr, listenErr)
	}
	_ = listener.Close()
}

func TestRunRejectsUnavailableDatabaseDriverBeforeStartingLegacyServer(t *testing.T) {
	legacyAddr := reserveLocalAddr(t)

	err := Run(context.Background(), config.Service{
		Name:           "gamed",
		PprofAddr:      reserveLocalAddr(t),
		LegacyAddr:     legacyAddr,
		PublicAddr:     "127.0.0.1",
		DatabaseDriver: "go_metin2_missing_driver",
		DatabaseDSN:    "file:metin2.db",
	}, testLogger(), newTestSessionFlow)
	if !errors.Is(err, config.ErrDatabaseDriverUnavailable) {
		t.Fatalf("expected ErrDatabaseDriverUnavailable, got %v", err)
	}

	listener, listenErr := net.Listen("tcp", legacyAddr)
	if listenErr != nil {
		t.Fatalf("expected legacy listener %s not to start after rejected database driver: %v", legacyAddr, listenErr)
	}
	_ = listener.Close()
}

func TestRunWithOpsHandlerServesCustomOpsEndpoint(t *testing.T) {
	pprofAddr := reserveLocalAddr(t)
	legacyAddr := reserveLocalAddr(t)

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "custom ok\n")
	})
	mux.HandleFunc("/local/notice", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "queued 1\n")
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- RunWithOpsHandler(ctx, config.Service{
			Name:       "gamed",
			PprofAddr:  pprofAddr,
			LegacyAddr: legacyAddr,
			PublicAddr: "127.0.0.1",
		}, testLogger(), newTestSessionFlow, mux)
	}()

	waitForHealthz(t, pprofAddr, "custom ok\n")

	resp, err := http.Post("http://"+pprofAddr+"/local/notice", "text/plain", strings.NewReader("maintenance"))
	if err != nil {
		t.Fatalf("post local notice: %v", err)
	}
	body, readErr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if readErr != nil {
		t.Fatalf("read local notice body: %v", readErr)
	}
	if resp.StatusCode != http.StatusOK || string(body) != "queued 1\n" {
		t.Fatalf("unexpected local notice response: status=%d body=%q", resp.StatusCode, string(body))
	}

	cancel()

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("run with custom ops handler returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for RunWithOpsHandler to stop")
	}
}

func TestRunWithOpsHandlerLogsLocalAccessAndSkipsHealthz(t *testing.T) {
	pprofAddr := reserveLocalAddr(t)

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("/local/build-info", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{"version":"dev"}`)
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuffer, nil))

	errCh := make(chan error, 1)
	go func() {
		errCh <- RunWithOpsHandler(ctx, config.Service{
			Name:       "gamed",
			PprofAddr:  pprofAddr,
			PublicAddr: "127.0.0.1",
		}, logger, nil, mux)
	}()

	waitForHealthz(t, pprofAddr, "ok\n")

	beforeLocal := logBuffer.String()
	resp, err := http.Get("http://" + pprofAddr + "/local/build-info?token=should-not-log")
	if err != nil {
		t.Fatalf("get local build-info: %v", err)
	}
	body, readErr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if readErr != nil {
		t.Fatalf("read local build-info body: %v", readErr)
	}
	if resp.StatusCode != http.StatusOK || string(body) != `{"version":"dev"}` {
		t.Fatalf("unexpected local build-info response: status=%d body=%q", resp.StatusCode, string(body))
	}

	deadline := time.Now().Add(2 * time.Second)
	var logs string
	for {
		logs = logBuffer.String()
		if strings.Contains(logs, `"msg":"ops local request"`) && strings.Contains(logs, `"path":"/local/build-info"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected ops local access log, got:\n%s", logs)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if strings.Contains(logs, "token=") || strings.Contains(logs, "should-not-log") {
		t.Fatalf("access log leaked query string: %s", logs)
	}
	if strings.Count(logs, `"msg":"ops local request"`)-strings.Count(beforeLocal, `"msg":"ops local request"`) != 1 {
		t.Fatalf("expected exactly one new ops local access log line, got:\n%s", logs)
	}
	if strings.Contains(logs, `"path":"/healthz"`) {
		t.Fatalf("healthz must not emit ops local access logs: %s", logs)
	}

	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("run with ops access logging returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for RunWithOpsHandler to stop")
	}
}

func TestServeLegacyFlushesServerInitiatedFramesWithoutIncomingTraffic(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp: %v", err)
	}
	defer listener.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- ServeLegacy(ctx, listener, testLogger(), newAsyncTestSessionFlow)
	}()

	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatalf("dial tcp: %v", err)
	}
	defer conn.Close()

	frames := readFrames(t, conn, 2)
	start := frames[0]
	if start.Header != testHeaderStart || string(start.Payload) != "hello" {
		t.Fatalf("unexpected start frame: header=0x%04x payload=%q", start.Header, string(start.Payload))
	}

	async := frames[1]
	if async.Header != testHeaderAsync || string(async.Payload) != "async" {
		t.Fatalf("unexpected async frame: header=0x%04x payload=%q", async.Header, string(async.Payload))
	}

	cancel()

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("serve legacy returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for ServeLegacy to stop")
	}
}

func TestServeLegacyCallsFlowCloserWhenConnectionEnds(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp: %v", err)
	}
	defer listener.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	flow := newClosableTestSessionFlow()
	errCh := make(chan error, 1)
	go func() {
		errCh <- ServeLegacy(ctx, listener, testLogger(), func() SessionFlow { return flow })
	}()

	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatalf("dial tcp: %v", err)
	}

	_ = readFrame(t, conn)
	_ = conn.Close()

	select {
	case <-flow.closed:
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for flow close hook")
	}

	cancel()

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("serve legacy returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for ServeLegacy to stop")
	}
}

type testSessionFlow struct{}

type asyncTestSessionFlow struct {
	pending [][]byte
}

type closableTestSessionFlow struct {
	closed chan struct{}
	once   sync.Once
}

type phaseAwareTestSessionFlow struct {
	current session.Phase
}

func newTestSessionFlow() SessionFlow {
	return &testSessionFlow{}
}

func newAsyncTestSessionFlow() SessionFlow {
	return &asyncTestSessionFlow{pending: [][]byte{frame.Encode(testHeaderAsync, []byte("async"))}}
}

func newClosableTestSessionFlow() *closableTestSessionFlow {
	return &closableTestSessionFlow{closed: make(chan struct{})}
}

func newPhaseAwareTestSessionFlow() SessionFlow {
	return &phaseAwareTestSessionFlow{current: session.PhaseHandshake}
}

func (f *testSessionFlow) Start() ([][]byte, error) {
	return [][]byte{frame.Encode(testHeaderStart, []byte("hello"))}, nil
}

func (f *testSessionFlow) HandleClientFrame(in frame.Frame) ([][]byte, error) {
	if in.Header != testHeaderPing {
		return nil, fmt.Errorf("unexpected header: 0x%04x", in.Header)
	}
	if string(in.Payload) != "ping" {
		return nil, fmt.Errorf("unexpected payload: %q", string(in.Payload))
	}
	return [][]byte{frame.Encode(testHeaderPong, []byte("pong"))}, nil
}

func (f *asyncTestSessionFlow) Start() ([][]byte, error) {
	return [][]byte{frame.Encode(testHeaderStart, []byte("hello"))}, nil
}

func (f *asyncTestSessionFlow) HandleClientFrame(in frame.Frame) ([][]byte, error) {
	return nil, fmt.Errorf("unexpected header: 0x%04x", in.Header)
}

func (f *asyncTestSessionFlow) FlushServerFrames() ([][]byte, error) {
	out := f.pending
	f.pending = nil
	return out, nil
}

func (f *closableTestSessionFlow) Start() ([][]byte, error) {
	return [][]byte{frame.Encode(testHeaderStart, []byte("hello"))}, nil
}

func (f *closableTestSessionFlow) HandleClientFrame(in frame.Frame) ([][]byte, error) {
	return nil, fmt.Errorf("unexpected header: 0x%04x", in.Header)
}

func (f *closableTestSessionFlow) Close() error {
	f.once.Do(func() { close(f.closed) })
	return nil
}

func (f *phaseAwareTestSessionFlow) Start() ([][]byte, error) {
	return [][]byte{frame.Encode(testHeaderStart, []byte("hello"))}, nil
}

func (f *phaseAwareTestSessionFlow) HandleClientFrame(in frame.Frame) ([][]byte, error) {
	if in.Header != testHeaderPing {
		return nil, fmt.Errorf("unexpected header: 0x%04x", in.Header)
	}
	if string(in.Payload) != "ping" {
		return nil, fmt.Errorf("unexpected payload: %q", string(in.Payload))
	}
	f.current = session.PhaseLogin
	return [][]byte{frame.Encode(testHeaderPong, []byte("pong"))}, nil
}

func (f *phaseAwareTestSessionFlow) CurrentPhase() session.Phase {
	return f.current
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func reserveLocalAddr(t *testing.T) string {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve local addr: %v", err)
	}
	defer listener.Close()

	return listener.Addr().String()
}

func waitForHealthz(t *testing.T, addr string, want string) {
	t.Helper()

	client := &http.Client{Timeout: 250 * time.Millisecond}
	url := "http://" + addr + "/healthz"
	deadline := time.Now().Add(3 * time.Second)

	for time.Now().Before(deadline) {
		resp, err := client.Get(url)
		if err != nil {
			time.Sleep(25 * time.Millisecond)
			continue
		}

		body, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr == nil && resp.StatusCode == http.StatusOK && string(body) == want {
			return
		}

		time.Sleep(25 * time.Millisecond)
	}

	t.Fatalf("healthz %s did not become ready", url)
}

func readFrame(t *testing.T, conn net.Conn) frame.Frame {
	t.Helper()
	return readFrames(t, conn, 1)[0]
}

func readFrames(t *testing.T, conn net.Conn, count int) []frame.Frame {
	t.Helper()

	decoder := frame.NewDecoder(1024)
	buffer := make([]byte, 1024)
	frames := make([]frame.Frame, 0, count)

	for len(frames) < count {
		if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
			t.Fatalf("set read deadline: %v", err)
		}

		n, err := conn.Read(buffer)
		if err != nil {
			t.Fatalf("read frame: %v", err)
		}

		decoded, err := decoder.Feed(buffer[:n])
		if err != nil {
			t.Fatalf("decode frame: %v", err)
		}

		frames = append(frames, decoded...)
	}

	return frames[:count]
}

func writeFrame(t *testing.T, conn net.Conn, raw []byte) {
	t.Helper()

	if err := conn.SetWriteDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatalf("set write deadline: %v", err)
	}

	for len(raw) > 0 {
		n, err := conn.Write(raw)
		if err != nil {
			t.Fatalf("write frame: %v", err)
		}
		raw = raw[n:]
	}
}

func expectConnectionClose(t *testing.T, conn net.Conn) {
	t.Helper()

	buffer := make([]byte, 1)
	if err := conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}

	_, err := conn.Read(buffer)
	if err == nil {
		t.Fatal("expected connection close, but read succeeded")
	}

	if isTimeout(err) {
		t.Fatalf("expected connection close, got timeout instead: %v", err)
	}
}

func isTimeout(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}
