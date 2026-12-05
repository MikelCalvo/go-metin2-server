package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/observability"
	"github.com/MikelCalvo/go-metin2-server/internal/ops"
)

func TestGamedPathBudgetStartupRefusal(t *testing.T) {
	if os.Getenv("GAMED_BUDGET_CHILD") == "1" {
		main()
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestGamedPathBudgetStartupRefusal$")
	for _, env := range os.Environ() {
		if !strings.HasPrefix(env, "METIN2_") && !strings.HasPrefix(env, "GAMED_BUDGET_CHILD=") {
			cmd.Env = append(cmd.Env, env)
		}
	}
	cmd.Env = append(cmd.Env, "GAMED_BUDGET_CHILD=1", "METIN2_GAMED_ACCESS_LOG_PATH_BUDGETS=/local/a=secret")
	output, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "access log path budgets refused") || strings.Contains(string(output), "secret") {
		t.Fatalf("unsafe startup refusal: err=%v output=%q", err, output)
	}
	// An invalid runtime setting stops execution after the valid budget guard.
	cmd = exec.Command(os.Args[0], "-test.run=^TestGamedPathBudgetStartupRefusal$")
	cmd.Env = append(cmd.Env, "GAMED_BUDGET_CHILD=1", "METIN2_ACCESS_LOG_PATH_BUDGETS=invalid", "METIN2_GAMED_ACCESS_LOG_PATH_BUDGETS=/local/a=1s,/local/b=2s", "METIN2_VISIBILITY_MODE=invalid")
	output, err = cmd.CombinedOutput()
	if err == nil || strings.Contains(string(output), "access log path budgets refused") || !strings.Contains(string(output), "invalid game runtime configuration") {
		t.Fatalf("valid budget did not pass startup guard: err=%v output=%q", err, output)
	}
}

func TestGamedPeriodicTraceRealStartup(t *testing.T) {
	if os.Getenv("GAMED_PERIODIC_CHILD") == "1" {
		main()
		return
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	listener.Close()
	posts := make(chan string, 8)
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		posts <- string(body)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer collector.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestGamedPeriodicTraceRealStartup$")
	for _, env := range os.Environ() {
		if !strings.HasPrefix(env, "METIN2_") && !strings.HasPrefix(env, "GAMED_PERIODIC_CHILD=") {
			cmd.Env = append(cmd.Env, env)
		}
	}
	cmd.Env = append(cmd.Env, "GAMED_PERIODIC_CHILD=1", "METIN2_GAMED_PPROF_ADDR="+addr,
		"METIN2_GAMED_LEGACY_ADDR=127.0.0.1:0", "METIN2_GAMED_TRACE_EXPORT_ENDPOINT="+collector.URL+"/v1/traces", "METIN2_GAMED_TRACE_EXPORT_INTERVAL=1s")
	var output strings.Builder
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	client := &http.Client{Timeout: 200 * time.Millisecond}
	for {
		resp, e := client.Get("http://" + addr + "/local/build-info?token=hidden")
		if e == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			break
		}
		if ctx.Err() != nil {
			t.Fatalf("startup: %v", e)
		}
		time.Sleep(20 * time.Millisecond)
	}
	select {
	case body := <-posts:
		if !strings.Contains(body, `"service.name":"gamed"`) || !strings.Contains(body, `"http.target":"/local/build-info"`) || strings.Contains(body, "hidden") {
			t.Fatalf("bad export: %s", body)
		}
	case <-ctx.Done():
		t.Fatal("no export from running gamed")
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("shutdown: %v %s", err, output.String())
	}
}

func TestGamedPeriodicTraceIgnoresAuthdAndEmptyRing(t *testing.T) {
	posts := make(chan struct{}, 10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		posts <- struct{}{}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	auth := observability.MountedOpsTrace(ops.NewPprofMux("authd"))
	auth.SetExporter(&observability.LoopbackTraceExporter{Endpoint: server.URL + "/v1/traces"})
	auth.FinishSpan(testGamedSpan(auth), http.StatusOK)
	stopAuth := startGamedPeriodicTrace(context.Background(), auth, 20*time.Millisecond)
	game := observability.MountedOpsTrace(ops.NewPprofMux("gamed"))
	game.SetExporter(&observability.LoopbackTraceExporter{Endpoint: server.URL + "/v1/traces"})
	stopGame := startGamedPeriodicTrace(context.Background(), game, 20*time.Millisecond)
	time.Sleep(100 * time.Millisecond)
	stopAuth()
	stopGame()
	select {
	case <-posts:
		t.Fatal("authd timer or empty ring dialed")
	default:
	}
}

func TestGamedPeriodicTraceStopsDuringSlowExport(t *testing.T) {
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		<-release
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	defer close(release)
	t.Setenv("METIN2_GAMED_TRACE_EXPORT_ENDPOINT", server.URL+"/v1/traces")
	mux := ops.NewPprofMux("gamed")
	if err := applyStartupTraceExporter(mux); err != nil {
		t.Fatal(err)
	}
	trace := observability.MountedOpsTrace(mux)
	trace.FinishSpan(testGamedSpan(trace), http.StatusOK)
	ctx, cancel := context.WithCancel(context.Background())
	stop := startGamedPeriodicTrace(ctx, trace, 20*time.Millisecond)
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("no export")
	}
	cancel()
	done := make(chan struct{})
	go func() {
		var wg sync.WaitGroup
		for i := 0; i < 10; i++ {
			wg.Add(1)
			go func() { defer wg.Done(); stop() }()
		}
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown stuck during export")
	}
}

func TestGamedPeriodicTraceRealStartupRefusesInterval(t *testing.T) {
	if os.Getenv("GAMED_PERIODIC_CHILD") == "1" {
		main()
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestGamedPeriodicTraceRealStartupRefusesInterval$")
	for _, env := range os.Environ() {
		if !strings.HasPrefix(env, "METIN2_") && !strings.HasPrefix(env, "GAMED_PERIODIC_CHILD=") {
			cmd.Env = append(cmd.Env, env)
		}
	}
	cmd.Env = append(cmd.Env, "GAMED_PERIODIC_CHILD=1", "METIN2_GAMED_TRACE_EXPORT_INTERVAL=secret-invalid")
	output, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "periodic trace interval refused") || strings.Contains(string(output), "secret-invalid") {
		t.Fatalf("unsafe startup refusal: %v %s", err, output)
	}
}

func TestGamedPeriodicTraceConfiguration(t *testing.T) {
	for _, raw := range []string{"bad-secret", "0", "-1s", "1ns", "999ms", "25h"} {
		t.Setenv("METIN2_GAMED_TRACE_EXPORT_INTERVAL", raw)
		_, err := gamedTraceExportInterval()
		if err == nil || strings.Contains(err.Error(), raw) {
			t.Fatalf("unsafe interval refusal for %q: %v", raw, err)
		}
	}
	for _, raw := range []string{"", "   ", "1s", "24h"} {
		t.Setenv("METIN2_GAMED_TRACE_EXPORT_INTERVAL", raw)
		if _, err := gamedTraceExportInterval(); err != nil {
			t.Fatalf("%q: %v", raw, err)
		}
	}
}

func TestGamedPeriodicTraceMountedRedactionAndDefaults(t *testing.T) {
	posts := make(chan string, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		posts <- r.Method + " " + r.URL.RequestURI() + " " + r.Header.Get("Authorization") + " " + string(body)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	mux := ops.NewPprofMux("gamed")
	trace := observability.MountedOpsTrace(mux)
	handler := observability.WrapOpsAccessLog(nil, mux)
	req := httptest.NewRequest("POST", "/local/build-info?token=query-secret", strings.NewReader("body-secret"))
	req.Header.Set("Authorization", "header-secret")
	req.RemoteAddr = "127.0.0.1:42"
	handler.ServeHTTP(httptest.NewRecorder(), req)

	// No interval, even with endpoint: no worker; no endpoint, even with interval: no dial.
	t.Setenv("METIN2_GAMED_TRACE_EXPORT_ENDPOINT", server.URL+"/v1/traces")
	if err := applyStartupTraceExporter(mux); err != nil {
		t.Fatal(err)
	}
	stop := startGamedPeriodicTrace(context.Background(), trace, 0)
	stop()
	select {
	case p := <-posts:
		t.Fatalf("default dial: %s", p)
	case <-time.After(100 * time.Millisecond):
	}
	missing := ops.NewPprofMux("gamed")
	missingTrace := observability.MountedOpsTrace(missing)
	stop = startGamedPeriodicTrace(context.Background(), missingTrace, 20*time.Millisecond)
	time.Sleep(80 * time.Millisecond)
	stop()
	select {
	case p := <-posts:
		t.Fatalf("missing endpoint dial: %s", p)
	default:
	}

	ctx, cancel := context.WithCancel(context.Background())
	stop = startGamedPeriodicTrace(ctx, trace, 20*time.Millisecond)
	select {
	case p := <-posts:
		if !strings.HasPrefix(p, "POST /v1/traces  [") || !strings.Contains(p, `"service.name":"gamed"`) || !strings.Contains(p, `"http.target":"/local/build-info"`) {
			t.Fatalf("bad export: %s", p)
		}
		for _, secret := range []string{"query-secret", "body-secret", "header-secret", "Authorization", "?"} {
			if strings.Contains(p, secret) {
				t.Fatalf("leak %q: %s", secret, p)
			}
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no periodic export")
	}
	cancel()
	stop()
}

func TestGamedPeriodicTraceFailureAndConcurrentShutdown(t *testing.T) {
	entered := make(chan struct{}, 10)
	release := make(chan struct{})
	var mu sync.Mutex
	active, maxActive, calls := 0, 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		active++
		calls++
		if active > maxActive {
			maxActive = active
		}
		mu.Unlock()
		entered <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
		}
		mu.Lock()
		active--
		mu.Unlock()
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	t.Setenv("METIN2_GAMED_TRACE_EXPORT_ENDPOINT", server.URL+"/v1/traces")
	mux := ops.NewPprofMux("gamed")
	if err := applyStartupTraceExporter(mux); err != nil {
		t.Fatal(err)
	}
	trace := observability.MountedOpsTrace(mux)
	trace.FinishSpan(testGamedSpan(trace), http.StatusOK)
	ctx, cancel := context.WithCancel(context.Background())
	stop := startGamedPeriodicTrace(ctx, trace, 30*time.Millisecond)
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("no first export")
	}
	time.Sleep(90 * time.Millisecond)
	mu.Lock()
	c := calls
	m := maxActive
	mu.Unlock()
	if c != 1 || m != 1 {
		t.Fatalf("overlap/retry storm: calls=%d active=%d", c, m)
	}
	close(release)
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("no periodic retry after failure")
	}
	cancel()
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); stop() }()
	}
	wg.Wait()
	mu.Lock()
	c = calls
	m = maxActive
	mu.Unlock()
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if calls != c || m != 1 || maxActive != 1 {
		t.Fatalf("shutdown/overlap: calls=%d->%d max=%d", c, calls, maxActive)
	}
}

func testGamedSpan(trace *observability.OpsTrace) context.Context {
	ctx, _ := trace.StartSpan(context.Background(), "ops.local.request", map[string]string{"http.method": "GET", "http.target": "/local/build-info"})
	return ctx
}

func TestGamedTraceStartupUnset(t *testing.T) {
	const key = "METIN2_GAMED_TRACE_EXPORT_ENDPOINT"
	old, present := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if present {
			_ = os.Setenv(key, old)
		} else {
			_ = os.Unsetenv(key)
		}
	})
	mux := ops.NewPprofMux("gamed")
	if err := applyStartupTraceExporter(mux); err != nil {
		t.Fatal(err)
	}
	if observability.MountedOpsTrace(mux).Snapshot().Exporter != "fail-closed" {
		t.Fatal("unset exporter enabled")
	}
}

func TestGamedTraceStartupWiring(t *testing.T) {
	collector, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer collector.Close()
	endpoint := "http://" + collector.Addr().String() + "/v1/traces"
	for _, tc := range []struct{ name, config, exporter string }{
		{"empty", "", "fail-closed"}, {"blank", " \t ", "fail-closed"},
		{"local", "  " + endpoint + "  ", "loopback"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("METIN2_GAMED_TRACE_EXPORT_ENDPOINT", tc.config)
			mux := ops.NewPprofMux("gamed")
			trace := observability.MountedOpsTrace(mux)
			if err := applyStartupTraceExporter(mux); err != nil {
				t.Fatal(err)
			}
			handler := observability.WrapOpsAccessLog(nil, mux)
			req := httptest.NewRequest("GET", "/local/build-info?token=hidden", strings.NewReader("hidden"))
			req.RemoteAddr = "127.0.0.1:1"
			handler.ServeHTTP(httptest.NewRecorder(), req)
			req = httptest.NewRequest("GET", "/local/trace?token=hidden", nil)
			req.RemoteAddr = "127.0.0.1:1"
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			var snap observability.OpsTraceSnapshot
			if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &snap) != nil {
				t.Fatalf("trace response: %d %q", rec.Code, rec.Body.String())
			}
			if snap.Service != "gamed" || snap.Exporter != tc.exporter || snap.SpanCount != 1 || snap.Spans[0].Attributes["http.target"] != "/local/build-info" || strings.Contains(rec.Body.String(), "hidden") || strings.Contains(rec.Body.String(), endpoint) {
				t.Fatalf("snapshot: %+v", snap)
			}
			if trace.Snapshot().Exporter != tc.exporter {
				t.Fatal("not the mounted trace")
			}
			req.RemoteAddr = "198.51.100.1:1"
			req.Header.Set("X-Forwarded-For", "127.0.0.1")
			rec = httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != 403 || rec.Body.Len() != 0 {
				t.Fatalf("remote read: %d %q", rec.Code, rec.Body.String())
			}
			req = httptest.NewRequest("POST", "/local/trace", nil)
			req.RemoteAddr = "127.0.0.1:1"
			rec = httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != 405 || rec.Body.Len() != 0 {
				t.Fatalf("POST: %d %q", rec.Code, rec.Body.String())
			}
		})
	}
	if err := collector.(*net.TCPListener).SetDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if conn, err := collector.Accept(); err == nil {
		conn.Close()
		t.Fatal("startup or requests contacted the collector")
	} else if ne, ok := err.(net.Error); !ok || !ne.Timeout() {
		t.Fatal(err)
	}
}

func TestGamedTraceStartupEnablesExplicitExport(t *testing.T) {
	posts := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		posts <- r.Method + " " + r.URL.Path
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	t.Setenv("METIN2_GAMED_TRACE_EXPORT_ENDPOINT", server.URL+"/v1/traces")
	mux := ops.NewPprofMux("gamed")
	if err := applyStartupTraceExporter(mux); err != nil {
		t.Fatal(err)
	}
	handler := observability.WrapOpsAccessLog(nil, mux)
	req := httptest.NewRequest(http.MethodGet, "/local/build-info", nil)
	req.RemoteAddr = "127.0.0.1:1"
	handler.ServeHTTP(httptest.NewRecorder(), req)
	select {
	case <-posts:
		t.Fatal("unexpected automatic export")
	default:
	}
	spans, ok := observability.MountedOpsTrace(mux).Export()
	if !ok || len(spans) != 1 {
		t.Fatalf("explicit export: ok=%v spans=%d", ok, len(spans))
	}
	select {
	case got := <-posts:
		if got != "POST /v1/traces" {
			t.Fatalf("export request %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("explicit export did not reach collector")
	}
}

func TestGamedTraceStartupAcceptsLoopbackForms(t *testing.T) {
	for _, endpoint := range []string{"http://localhost", "http://127.0.0.1/", "http://[::1]:4318/v1/traces", "http://127.0.0.1:65535"} {
		t.Setenv("METIN2_GAMED_TRACE_EXPORT_ENDPOINT", endpoint)
		mux := ops.NewPprofMux("gamed")
		if err := applyStartupTraceExporter(mux); err != nil || observability.MountedOpsTrace(mux).Snapshot().Exporter != "loopback" {
			t.Fatalf("valid config rejected: %v", err)
		}
	}
}

func TestGamedTraceStartupRefusesInvalidAndLeavesAuthdAlone(t *testing.T) {
	for _, raw := range []string{"http://198.51.100.1:4318/v1/traces?token=secret", "http://0.0.0.0:4318", "https://127.0.0.1:4318/v1/traces", "http://localhost:0", "http://localhost:65536", "http://localhost:abc", "http://localhost:", "http://user:secret@localhost:4318", "http://localhost/other", "http://localhost/v1/traces#secret", "http://localhost/v1/traces/"} {
		t.Setenv("METIN2_GAMED_TRACE_EXPORT_ENDPOINT", raw)
		mux := ops.NewPprofMux("gamed")
		err := applyStartupTraceExporter(mux)
		if err == nil || strings.Contains(err.Error(), raw) || strings.Contains(err.Error(), "secret") {
			t.Fatalf("invalid config was not safely rejected: %v", err)
		}
		if observability.MountedOpsTrace(mux).Snapshot().Exporter != "fail-closed" {
			t.Fatal("invalid config enabled exporter")
		}
	}
	t.Setenv("METIN2_GAMED_TRACE_EXPORT_ENDPOINT", "http://127.0.0.1:4318/v1/traces")
	auth := ops.NewPprofMux("authd")
	if applyStartupTraceExporter(auth) == nil || applyStartupTraceExporter(nil) == nil {
		t.Fatal("missing gamed mount accepted")
	}
	if observability.MountedOpsTrace(auth).Snapshot().Exporter != "fail-closed" {
		t.Fatal("authd exporter changed")
	}
}

func clearGamedPrometheusEnv(t *testing.T) {
	t.Helper()
	t.Setenv("METIN2_PROMETHEUS_ENDPOINT", "")
	t.Setenv("METIN2_GAMED_PROMETHEUS_ENDPOINT", "")
}

func getPrometheus(handler http.Handler) (int, string) {
	req := httptest.NewRequest(http.MethodGet, "/local/metrics/prometheus", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestApplyStartupPrometheusExporterMissingConfigLeavesTextClosed(t *testing.T) {
	clearGamedPrometheusEnv(t)
	mux := ops.NewPprofMux("gamed")
	if err := applyStartupPrometheusExporter(mux); err != nil {
		t.Fatalf("missing config: %v", err)
	}
	if status, body := getPrometheus(mux); status != http.StatusNotFound || body != "" {
		t.Fatalf("missing config = %d %q, want 404 empty", status, body)
	}
}

func TestApplyStartupPrometheusExporterValidConfigUnlocksSameCounters(t *testing.T) {
	clearGamedPrometheusEnv(t)
	t.Setenv("METIN2_GAMED_PROMETHEUS_ENDPOINT", "http://127.0.0.1:9090/metrics")
	mux := ops.NewPprofMux("gamed")
	if err := applyStartupPrometheusExporter(mux); err != nil {
		t.Fatalf("valid config: %v", err)
	}
	handler := observability.WrapOpsAccessLog(nil, mux)

	req := httptest.NewRequest(http.MethodGet, "/local/build-info", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	handler.ServeHTTP(httptest.NewRecorder(), req)

	status, text := getPrometheus(handler)
	if status != http.StatusOK {
		t.Fatalf("valid config status = %d body %q", status, text)
	}
	for _, want := range []string{
		`metin2_ops_local_requests_total{service="gamed"} 1`,
		`metin2_ops_local_requests_by_path{service="gamed",path="/local/build-info"} 1`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("exposition missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "9090") || strings.Contains(text, "127.0.0.1") {
		t.Fatalf("exposition echoed the endpoint:\n%s", text)
	}
}

func TestApplyStartupPrometheusExporterRefusesBadConfigWithoutEchoing(t *testing.T) {
	clearGamedPrometheusEnv(t)
	for _, raw := range []string{
		"http://10.1.2.3:9090/metrics?token=s3cr3t",
		"https://127.0.0.1:9090/metrics",
		"http://0.0.0.0:9090/metrics",
	} {
		t.Setenv("METIN2_GAMED_PROMETHEUS_ENDPOINT", raw)
		mux := ops.NewPprofMux("gamed")
		err := applyStartupPrometheusExporter(mux)
		if err == nil || strings.Contains(err.Error(), "s3cr3t") || strings.Contains(err.Error(), "10.1.2.3") {
			t.Fatalf("%q: err = %v", raw, err)
		}
		if status, body := getPrometheus(mux); status != http.StatusNotFound || body != "" {
			t.Fatalf("%q: refused config served %d %q", raw, status, body)
		}
	}
}

func TestApplyStartupPrometheusExporterWithoutGamedMountFailsClosed(t *testing.T) {
	clearGamedPrometheusEnv(t)
	t.Setenv("METIN2_GAMED_PROMETHEUS_ENDPOINT", "http://127.0.0.1:9090/metrics")
	if err := applyStartupPrometheusExporter(ops.NewPprofMux("authd")); err == nil {
		t.Fatal("a mux without the gamed metrics document accepted a startup exporter")
	}
	if err := applyStartupPrometheusExporter(nil); err == nil {
		t.Fatal("a nil mux accepted a startup exporter")
	}
}
