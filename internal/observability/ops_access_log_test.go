package observability

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWrapOpsAccessLogEmitsLocalRequestMetadata(t *testing.T) {
	var buf bytes.Buffer
	logger := NewServiceLogger("gamed", &buf)

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"ok":true}`)
	})

	handler := WrapOpsAccessLog(logger, next)
	req := httptest.NewRequest(http.MethodGet, "/local/build-info?token=should-not-log", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusCreated)
	}
	if body := rec.Body.String(); body != `{"ok":true}` {
		t.Fatalf("unexpected response body %q", body)
	}

	record := decodeLastJSONLog(t, buf.Bytes())
	if got := record["msg"]; got != "ops local request" {
		t.Fatalf("msg = %v, want ops local request", got)
	}
	if got := record["method"]; got != http.MethodGet {
		t.Fatalf("method = %v, want %s", got, http.MethodGet)
	}
	if got := record["path"]; got != "/local/build-info" {
		t.Fatalf("path = %v, want /local/build-info", got)
	}
	if got := record["remote_addr"]; got != "127.0.0.1:54321" {
		t.Fatalf("remote_addr = %v, want 127.0.0.1:54321", got)
	}
	if got := record["status"]; got != float64(http.StatusCreated) {
		t.Fatalf("status = %v, want %d", got, http.StatusCreated)
	}
	duration, ok := record["duration_ms"].(float64)
	if !ok || duration < 0 {
		t.Fatalf("duration_ms = %v, want non-negative number", record["duration_ms"])
	}
	if strings.Contains(buf.String(), "token=") || strings.Contains(buf.String(), "should-not-log") {
		t.Fatalf("access log leaked query string: %s", buf.String())
	}
	if strings.Contains(buf.String(), `{"ok":true}`) {
		t.Fatalf("access log leaked response body: %s", buf.String())
	}
	if got := record["service"]; got != "gamed" {
		t.Fatalf("service = %v, want gamed", got)
	}
}

func TestWrapOpsAccessLogDefaultsStatusWhenHandlerOmitsWriteHeader(t *testing.T) {
	var buf bytes.Buffer
	logger := NewServiceLogger("authd", &buf)
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok\n")
	})

	req := httptest.NewRequest(http.MethodGet, "/local/runtime-config", nil)
	req.RemoteAddr = "127.0.0.1:9"
	rec := httptest.NewRecorder()
	WrapOpsAccessLog(logger, next).ServeHTTP(rec, req)

	record := decodeLastJSONLog(t, buf.Bytes())
	if got := record["status"]; got != float64(http.StatusOK) {
		t.Fatalf("status = %v, want %d", got, http.StatusOK)
	}
	if got := record["path"]; got != "/local/runtime-config" {
		t.Fatalf("path = %v, want /local/runtime-config", got)
	}
}

func TestWrapOpsAccessLogSkipsNonLocalPaths(t *testing.T) {
	var buf bytes.Buffer
	logger := NewServiceLogger("gamed", &buf)
	called := false
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})
	handler := WrapOpsAccessLog(logger, next)

	for _, path := range []string{"/healthz", "/debug/pprof/", "/debug/pprof/heap", "/"} {
		buf.Reset()
		called = false
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.RemoteAddr = "127.0.0.1:1"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if !called {
			t.Fatalf("expected next to run for %s", path)
		}
		if strings.TrimSpace(buf.String()) != "" {
			t.Fatalf("expected no access log for %s, got %s", path, buf.String())
		}
	}
}

func TestWrapOpsAccessLogNilLoggerOrHandlerIsPassthrough(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	if WrapOpsAccessLog(nil, next) == nil {
		t.Fatal("expected non-nil handler when logger is nil")
	}
	req := httptest.NewRequest(http.MethodGet, "/local/build-info", nil)
	rec := httptest.NewRecorder()
	WrapOpsAccessLog(nil, next).ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("nil logger passthrough status = %d", rec.Code)
	}
	if WrapOpsAccessLog(NewServiceLogger("gamed", io.Discard), nil) != nil {
		t.Fatal("expected nil handler when next is nil")
	}
}

func TestWrapOpsAccessLogRecordsDurationAfterSlowHandler(t *testing.T) {
	var buf bytes.Buffer
	logger := NewServiceLogger("gamed", &buf)
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(5 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	})
	req := httptest.NewRequest(http.MethodPost, "/local/notice", nil)
	req.RemoteAddr = "127.0.0.1:2"
	rec := httptest.NewRecorder()
	WrapOpsAccessLog(logger, next).ServeHTTP(rec, req)

	record := decodeLastJSONLog(t, buf.Bytes())
	duration, ok := record["duration_ms"].(float64)
	if !ok || duration < 1 {
		t.Fatalf("duration_ms = %v, want >= 1 after sleep", record["duration_ms"])
	}
	if got := record["method"]; got != http.MethodPost {
		t.Fatalf("method = %v, want POST", got)
	}
}

func TestMountLocalMetricsNilIsNil(t *testing.T) {
	if MountLocalMetrics(nil) != nil {
		t.Fatal("nil metrics mounted a handler")
	}
	if MountLocalTrace(nil) != nil {
		t.Fatal("nil trace mounted a handler")
	}
	if MountLocalPrometheus(nil) != nil {
		t.Fatal("nil prometheus mounted a handler")
	}
}

func TestWrapOpsAccessLogRecordsMountedLocalMetrics(t *testing.T) {
	metrics := NewOpsMetrics()
	metrics.SetService("gamed")
	mux := http.NewServeMux()
	mux.HandleFunc("/local/build-info", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.Handle(LocalMetricsPath, MountLocalMetrics(metrics))
	handler := WrapOpsAccessLog(nil, mux)

	for _, path := range []string{"/local/build-info", "/healthz", "/debug/pprof/", "/local/persistence/status", LocalMetricsPath} {
		req := httptest.NewRequest(http.MethodGet, path, strings.NewReader("secret-body"))
		req.RemoteAddr = "127.0.0.1:9"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
	}

	snap := metrics.Snapshot()
	if snap.LocalRequestsTotal != 1 || snap.LocalRequestsByPath["/local/build-info"] != 1 {
		t.Fatalf("snapshot = %+v", snap)
	}
	if snap.LocalErrorsTotal != 0 {
		t.Fatalf("errors = %d, want 0", snap.LocalErrorsTotal)
	}
}

func TestAccessLogSamplerMissingConfigKeepsEveryRequestLine(t *testing.T) {
	SetAccessLogSampler(nil)
	t.Cleanup(func() { SetAccessLogSampler(nil) })
	if AccessLogSamplerConfigured() {
		t.Fatal("missing sampler config was treated as enabled")
	}
	if (AccessLogSampler{}).Configured() || (AccessLogSampler{Every: 0}).Configured() || (AccessLogSampler{Every: -time.Second}).Configured() {
		t.Fatal("non-positive interval was treated as configured")
	}

	var buf bytes.Buffer
	logger := NewServiceLogger("gamed", &buf)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := WrapOpsAccessLog(logger, next)
	for i := 0; i < 3; i++ {
		req := httptest.NewRequest(http.MethodGet, "/local/build-info?token=should-not-log", strings.NewReader("secret-body"))
		req.RemoteAddr = "127.0.0.1:9"
		handler.ServeHTTP(httptest.NewRecorder(), req)
	}
	lines := accessLogLines(t, buf.Bytes())
	if len(lines) != 3 {
		t.Fatalf("lines = %d, want 3 with sampler unset", len(lines))
	}
	if strings.Contains(buf.String(), "token=") || strings.Contains(buf.String(), "secret-body") || strings.Contains(buf.String(), "should-not-log") {
		t.Fatalf("access log leaked request detail: %s", buf.String())
	}

	SetAccessLogSampler(&AccessLogSampler{Every: 0})
	if AccessLogSamplerConfigured() {
		t.Fatal("zero interval enabled the sampler")
	}
}

func TestAccessLogSamplerIntervalFieldOnlyOnEmittedPositiveSampledLines(t *testing.T) {
	SetAccessLogSampler(nil)
	t.Cleanup(func() { SetAccessLogSampler(nil) })
	var buf bytes.Buffer
	logger := NewServiceLogger("gamed", &buf)
	calls := 0
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"secret":"response-body"}`)
	})
	handler := WrapOpsAccessLog(logger, next)
	hit := func() {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/local/build-info?token=should-not-log", strings.NewReader("request-body"))
		req.RemoteAddr = "127.0.0.1:9"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated || rec.Body.String() != `{"secret":"response-body"}` {
			t.Fatalf("handler changed: code=%d body=%q", rec.Code, rec.Body.String())
		}
	}

	// Neither unset nor invalid intervals add a key or suppress an access line.
	for _, sampler := range []*AccessLogSampler{nil, {Every: 0}, {Every: -time.Second}} {
		SetAccessLogSampler(sampler)
		hit()
	}
	lines := accessLogLines(t, buf.Bytes())
	if len(lines) != 3 {
		t.Fatalf("disabled sampler: %d lines, want 3", len(lines))
	}
	for _, line := range lines {
		if _, ok := line["sampler_interval"]; ok {
			t.Fatalf("disabled sampler added interval: %v", line)
		}
	}
	baseline := lines[0]
	for _, interval := range []time.Duration{250 * time.Millisecond, 3 * time.Second} {
		before := len(lines)
		SetAccessLogSampler(&AccessLogSampler{Every: interval})
		hit()
		hit() // sampled out
		lines = accessLogLines(t, buf.Bytes())
		if len(lines) != before+1 {
			t.Fatalf("interval %s: %d lines, want %d", interval, len(lines), before+1)
		}
		line := lines[len(lines)-1]
		if got := line["sampler_interval"]; got != interval.String() {
			t.Fatalf("interval field = %v, want %q", got, interval.String())
		}
		if len(line) != len(baseline)+1 {
			t.Fatalf("interval changed access line shape beyond additive field: %v vs %v", line, baseline)
		}
		for key := range baseline {
			if _, ok := line[key]; !ok {
				t.Fatalf("sampled line lost %q: %v", key, line)
			}
		}
	}
	if calls != 7 {
		t.Fatalf("handler calls = %d, want 7", calls)
	}
	if strings.Contains(buf.String(), "should-not-log") || strings.Contains(buf.String(), "request-body") || strings.Contains(buf.String(), "response-body") {
		t.Fatalf("access line leaked request/response data: %s", buf.String())
	}
	SetAccessLogSampler(nil)
	hit()
	lines = accessLogLines(t, buf.Bytes())
	if len(lines) != 6 {
		t.Fatalf("disabling sampler: %d lines, want 6", len(lines))
	}
	if _, ok := lines[len(lines)-1]["sampler_interval"]; ok {
		t.Fatalf("disabling sampler retained interval: %v", lines[len(lines)-1])
	}
}

func TestAccessLogSamplerDropsLinesInsideInterval(t *testing.T) {
	SetAccessLogSampler(&AccessLogSampler{Every: time.Hour})
	t.Cleanup(func() { SetAccessLogSampler(nil) })
	if !AccessLogSamplerConfigured() {
		t.Fatal("positive interval did not enable the sampler")
	}

	var buf bytes.Buffer
	logger := NewServiceLogger("gamed", &buf)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	handler := WrapOpsAccessLog(logger, next)
	for i := 0; i < 4; i++ {
		req := httptest.NewRequest(http.MethodPost, "/local/notice?token=should-not-log", strings.NewReader("secret-body"))
		req.RemoteAddr = "127.0.0.1:9"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated || rec.Body.String() != `{"ok":true}` {
			t.Fatalf("handler changed under sampler: status=%d body=%q", rec.Code, rec.Body.String())
		}
	}
	lines := accessLogLines(t, buf.Bytes())
	if len(lines) != 1 {
		t.Fatalf("lines = %d, want 1 inside the interval", len(lines))
	}
	if got := lines[0]["path"]; got != "/local/notice" {
		t.Fatalf("path = %v, want /local/notice", got)
	}
	if got := lines[0]["sampler_interval"]; got != "1h0m0s" {
		t.Fatalf("sampler_interval = %v, want 1h0m0s", got)
	}
	if strings.Contains(buf.String(), "token=") || strings.Contains(buf.String(), "secret-body") || strings.Contains(buf.String(), "Every") {
		t.Fatalf("sampled line leaked request or config: %s", buf.String())
	}

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.RemoteAddr = "127.0.0.1:1"
	handler.ServeHTTP(httptest.NewRecorder(), req)
	req = httptest.NewRequest(http.MethodGet, "/debug/pprof/heap", nil)
	req.RemoteAddr = "127.0.0.1:1"
	handler.ServeHTTP(httptest.NewRecorder(), req)
	if got := len(accessLogLines(t, buf.Bytes())); got != 1 {
		t.Fatalf("quiet paths emitted a line: %d", got)
	}
}

func TestAccessLogSamplerAllowsALineAfterTheInterval(t *testing.T) {
	SetAccessLogSampler(&AccessLogSampler{Every: 20 * time.Millisecond})
	t.Cleanup(func() { SetAccessLogSampler(nil) })

	var buf bytes.Buffer
	logger := NewServiceLogger("gamed", &buf)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := WrapOpsAccessLog(logger, next)
	hit := func() {
		req := httptest.NewRequest(http.MethodGet, "/local/build-info", nil)
		req.RemoteAddr = "127.0.0.1:9"
		handler.ServeHTTP(httptest.NewRecorder(), req)
	}
	hit()
	hit()
	if got := len(accessLogLines(t, buf.Bytes())); got != 1 {
		t.Fatalf("lines before wait = %d, want 1", got)
	}
	time.Sleep(30 * time.Millisecond)
	hit()
	if got := len(accessLogLines(t, buf.Bytes())); got != 2 {
		t.Fatalf("lines after interval = %d, want 2", got)
	}
}

func TestAccessLogSamplerKeepsMetricsAndTraceOnDroppedLines(t *testing.T) {
	SetAccessLogSampler(&AccessLogSampler{Every: time.Hour})
	t.Cleanup(func() { SetAccessLogSampler(nil) })

	metrics := NewOpsMetrics()
	metrics.SetService("gamed")
	trace := NewOpsTrace()
	trace.SetService("gamed")
	mux := http.NewServeMux()
	mux.HandleFunc("/local/build-info", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.Handle(LocalMetricsPath, MountLocalMetrics(metrics))
	mux.Handle(LocalTracePath, MountLocalTrace(trace))

	var buf bytes.Buffer
	handler := WrapOpsAccessLog(NewServiceLogger("gamed", &buf), mux)
	for i := 0; i < 3; i++ {
		req := httptest.NewRequest(http.MethodGet, "/local/build-info?token=should-not-log", strings.NewReader("secret-body"))
		req.RemoteAddr = "127.0.0.1:9"
		handler.ServeHTTP(httptest.NewRecorder(), req)
	}
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.RemoteAddr = "127.0.0.1:9"
	handler.ServeHTTP(httptest.NewRecorder(), req)

	if got := len(accessLogLines(t, buf.Bytes())); got != 1 {
		t.Fatalf("lines = %d, want 1", got)
	}
	if got := accessLogLines(t, buf.Bytes())[0]["sampler_interval"]; got != "1h0m0s" {
		t.Fatalf("sampler_interval = %v, want 1h0m0s", got)
	}
	snap := metrics.Snapshot()
	if snap.LocalRequestsTotal != 3 || snap.LocalRequestsByPath["/local/build-info"] != 3 {
		t.Fatalf("metrics snapshot = %+v, want 3 build-info counts", snap)
	}
	doc := trace.Snapshot()
	if doc.SpanCount != 3 {
		t.Fatalf("span_count = %d, want 3", doc.SpanCount)
	}
	if strings.Contains(buf.String(), "token=") || strings.Contains(buf.String(), "secret-body") {
		t.Fatalf("sampled line leaked request detail: %s", buf.String())
	}
}

func accessLogLines(t *testing.T, raw []byte) []map[string]any {
	t.Helper()
	var lines []map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var record map[string]any
		if err := json.Unmarshal(line, &record); err != nil {
			t.Fatalf("decode access line: %v\n%s", err, line)
		}
		if record["msg"] == "ops local request" {
			lines = append(lines, record)
		}
	}
	return lines
}

func TestPathBudgetDecision(t *testing.T) {
	SetAccessLogSampler(nil)
	SetAccessLogPathBudgets(map[string]time.Duration{"/local/a": time.Second, "/local/b": 2 * time.Second, "/local/a/../secret": time.Hour, "/outside": time.Hour, "/local/zero": 0})
	t.Cleanup(func() { SetAccessLogPathBudgets(nil); SetAccessLogSampler(nil) })
	now := time.Unix(100, 0)
	for _, tc := range []struct {
		path string
		at   time.Time
		want bool
	}{
		{"/local/a", now, true}, {"/local/a", now, false}, {"/local/b", now, true},
		{"/local/unknown", now, true}, {"/local/a/../secret", now, true}, {"/outside", now, true},
		{"/local/a", now.Add(time.Second), true},
	} {
		if got, _ := accessLogPathDecision(tc.path, tc.at); got != tc.want {
			t.Fatalf("%s: got %v want %v", tc.path, got, tc.want)
		}
	}
	if len(accessLogPathBudgets) != 2 {
		t.Fatalf("budget entries = %d", len(accessLogPathBudgets))
	}
	SetAccessLogSampler(&AccessLogSampler{Every: time.Hour})
	SetAccessLogPathBudgets(map[string]time.Duration{"/local/a": time.Second, "/local/b": time.Second})
	if ok, _ := accessLogPathDecision("/local/a", now); !ok {
		t.Fatal("first global sample denied")
	}
	if ok, _ := accessLogPathDecision("/local/b", now); ok {
		t.Fatal("global sampler bypassed")
	}
	SetAccessLogSampler(nil)
	if ok, _ := accessLogPathDecision("/local/b", now); !ok {
		t.Fatal("global denial consumed path budget")
	}
}

func TestPathBudgetRejectionDoesNotConsumeGlobalWindow(t *testing.T) {
	SetAccessLogSampler(&AccessLogSampler{Every: time.Second})
	SetAccessLogPathBudgets(map[string]time.Duration{"/local/a": time.Hour, "/local/b": time.Hour})
	t.Cleanup(func() { SetAccessLogPathBudgets(nil); SetAccessLogSampler(nil) })

	now := time.Unix(100, 0)
	if ok, interval := accessLogPathDecision("/local/a", now); !ok || interval != time.Second {
		t.Fatalf("initial a: allowed=%v interval=%s", ok, interval)
	}
	// The global window has expired, but a's longer path window has not.
	next := now.Add(time.Second)
	if ok, _ := accessLogPathDecision("/local/a", next); ok {
		t.Fatal("a unexpectedly passed its path budget")
	}
	if ok, interval := accessLogPathDecision("/local/b", next); !ok || interval != time.Second {
		t.Fatalf("a's path rejection consumed global window: b allowed=%v interval=%s", ok, interval)
	}
	if ok, _ := accessLogPathDecision("/local/c", next); ok {
		t.Fatal("b's emission did not consume global window")
	}
}

func TestPathBudgetKeepsMetricsAndTraceOnDroppedLines(t *testing.T) {
	SetAccessLogSampler(nil)
	SetAccessLogPathBudgets(map[string]time.Duration{"/local/build-info": time.Hour})
	t.Cleanup(func() { SetAccessLogPathBudgets(nil); SetAccessLogSampler(nil) })

	metrics := NewOpsMetrics()
	metrics.SetService("gamed")
	trace := NewOpsTrace()
	trace.SetService("gamed")
	mux := http.NewServeMux()
	mux.HandleFunc("/local/build-info", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.Handle(LocalMetricsPath, MountLocalMetrics(metrics))
	mux.Handle(LocalTracePath, MountLocalTrace(trace))

	var buf bytes.Buffer
	handler := WrapOpsAccessLog(NewServiceLogger("gamed", &buf), mux)
	for i := 0; i < 3; i++ {
		req := httptest.NewRequest(http.MethodGet, "/local/build-info?token=should-not-log", strings.NewReader("secret-body"))
		req.RemoteAddr = "127.0.0.1:9"
		handler.ServeHTTP(httptest.NewRecorder(), req)
	}
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.RemoteAddr = "127.0.0.1:9"
	handler.ServeHTTP(httptest.NewRecorder(), req)

	if got := len(accessLogLines(t, buf.Bytes())); got != 1 {
		t.Fatalf("lines = %d, want 1", got)
	}

	snap := metrics.Snapshot()
	if snap.LocalRequestsTotal != 3 || snap.LocalRequestsByPath["/local/build-info"] != 3 {
		t.Fatalf("metrics snapshot = %+v, want 3 build-info counts", snap)
	}
	doc := trace.Snapshot()
	if doc.SpanCount != 3 {
		t.Fatalf("span_count = %d, want 3", doc.SpanCount)
	}
	if strings.Contains(buf.String(), "token=") || strings.Contains(buf.String(), "secret-body") {
		t.Fatalf("sampled line leaked request detail: %s", buf.String())
	}
}

func TestPathBudgetCopiesAndResetsConfiguration(t *testing.T) {
	SetAccessLogSampler(nil)
	budgets := map[string]time.Duration{"/local/a": time.Hour, "/local/a?token=secret": time.Hour}
	SetAccessLogPathBudgets(budgets)
	t.Cleanup(func() { SetAccessLogPathBudgets(nil) })
	delete(budgets, "/local/a")
	now := time.Unix(100, 0)
	if ok, _ := accessLogPathDecision("/local/a", now); !ok {
		t.Fatal("first denied")
	}
	if ok, _ := accessLogPathDecision("/local/a", now); ok {
		t.Fatal("caller map was not copied")
	}
	if len(accessLogPathBudgets) != 1 {
		t.Fatal("unsafe path retained")
	}
	SetAccessLogPathBudgets(map[string]time.Duration{"/local/a": time.Hour})
	if ok, _ := accessLogPathDecision("/local/a", now); !ok {
		t.Fatal("reconfiguration did not reset")
	}
	SetAccessLogPathBudgets(nil)
	if ok, _ := accessLogPathDecision("/local/a", now); !ok {
		t.Fatal("disabled path budget denied")
	}
}

func TestAuthdMetricsMarkerIsolationAndExporterPreservation(t *testing.T) {
	if MountAuthdLocalMetrics(nil) != nil {
		t.Fatal("nil authd mount")
	}
	for _, service := range []string{"authd", "gamed"} {
		t.Run(service, func(t *testing.T) {
			metrics := NewOpsMetrics()
			metrics.SetService(service)
			metrics.SetPrometheusExporter(&LoopbackPrometheusExporter{Endpoint: "http://127.0.0.1:9091/metrics"})
			mux := http.NewServeMux()
			var mount http.Handler
			if service == "authd" {
				mount = MountAuthdLocalMetrics(metrics)
			} else {
				mount = MountLocalMetrics(metrics)
			}
			mux.Handle(LocalMetricsPath, mount)
			got := MountedOpsMetrics(mux)
			if service == "authd" && got != nil || service == "gamed" && got != metrics {
				t.Fatalf("public lookup = %p", got)
			}
			if mountedOpsMetrics(mux) != metrics {
				t.Fatal("private lookup did not find marker")
			}
			for _, config := range []string{"", "http://127.0.0.1:9090/metrics", "http://10.1.2.3:9090/metrics"} {
				t.Setenv("METIN2_GAMED_PROMETHEUS_ENDPOINT", config)
				if service == "authd" {
					_ = ConfigureStartupPrometheusExporter("gamed", got)
					if !metrics.PrometheusConfigured() || metrics.prometheus.Endpoint != "http://127.0.0.1:9091/metrics" {
						t.Fatal("authd exporter mutated")
					}
				}
			}
			handler := WrapOpsAccessLog(nil, mux)
			req := httptest.NewRequest(http.MethodGet, "/local/missing", nil)
			req.RemoteAddr = "127.0.0.1:1"
			handler.ServeHTTP(httptest.NewRecorder(), req)
			if metrics.Snapshot().LocalRequestsTotal != 1 {
				t.Fatalf("snapshot: %+v", metrics.Snapshot())
			}
		})
	}
	for _, pattern := range []string{"/", "/local/metrics/"} {
		mux := http.NewServeMux()
		mux.Handle(pattern, MountAuthdLocalMetrics(NewOpsMetrics()))
		if mountedOpsMetrics(mux) != nil || MountedOpsMetrics(mux) != nil {
			t.Fatalf("accepted pattern %q", pattern)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc(LocalMetricsPath, func(http.ResponseWriter, *http.Request) {})
	if mountedOpsMetrics(mux) != nil || MountedOpsMetrics(mux) != nil {
		t.Fatal("accepted unmarked handler")
	}
}
