package ops

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/observability"
)

func TestGamedOpsMuxMountsLocalPrometheusFailClosed(t *testing.T) {
	mux := NewPprofMux("gamed")
	handler := observability.WrapOpsAccessLog(nil, mux)

	status, body := getLocal(handler, "/local/build-info")
	if status != http.StatusOK || !strings.Contains(body, "{") {
		t.Fatalf("build-info = %d %q", status, body)
	}
	mux.HandleFunc("/local/late-probe", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	status, _ = getLocal(handler, "/local/late-probe")
	if status != http.StatusServiceUnavailable {
		t.Fatalf("late probe status = %d, want 503", status)
	}

	status, _ = getLocal(handler, "/healthz")
	if status != http.StatusOK {
		t.Fatalf("healthz status = %d, want 200", status)
	}
	status, _ = getLocal(handler, "/debug/pprof/")
	if status == http.StatusNotFound {
		t.Fatal("pprof index was not registered")
	}

	status, secret := getLocalRaw(handler, "/local/metrics/prometheus?token=secret", "secret-body")
	if status != http.StatusNotFound || secret != "" {
		t.Fatalf("unset exporter = %d %q, want 404 empty", status, secret)
	}

	status, jsonBody := getLocalRaw(handler, "/local/metrics?token=secret", "secret-body")
	if status != http.StatusOK {
		t.Fatalf("json metrics status = %d, want 200", status)
	}
	if strings.Contains(jsonBody, "secret") || strings.Contains(jsonBody, "metin2_ops_") {
		t.Fatalf("json document changed: %s", jsonBody)
	}
	var snap observability.OpsMetricsSnapshot
	if err := json.Unmarshal([]byte(jsonBody), &snap); err != nil {
		t.Fatalf("decode metrics: %v", err)
	}
	if snap.Service != "gamed" || snap.LocalRequestsTotal != 2 || snap.LocalErrorsTotal != 1 {
		t.Fatalf("snapshot = %+v, want gamed total 2 errors 1", snap)
	}
	if snap.LocalRequestsByPath["/local/build-info"] != 1 || snap.LocalRequestsByPath["/local/late-probe"] != 1 {
		t.Fatalf("paths = %+v", snap.LocalRequestsByPath)
	}
	for _, path := range []string{"/local/metrics", "/local/metrics/prometheus", "/healthz", "/debug/pprof/"} {
		if _, ok := snap.LocalRequestsByPath[path]; ok {
			t.Fatalf("counted quiet path %s: %+v", path, snap.LocalRequestsByPath)
		}
	}

	metrics := observability.MountedOpsMetrics(mux)
	if metrics == nil {
		t.Fatal("gamed mux lost the metrics document")
	}
	metrics.SetPrometheusExporter(&observability.LoopbackPrometheusExporter{Endpoint: "http://10.1.2.3:9090/metrics"})
	status, remote := getLocalRaw(handler, "/local/metrics/prometheus", "secret-body")
	if status != http.StatusNotFound || remote != "" {
		t.Fatalf("non-loopback exporter = %d %q, want 404 empty", status, remote)
	}
	if snap = readMetrics(t, handler); snap.LocalRequestsTotal != 2 {
		t.Fatalf("refused exporter changed json counters: %+v", snap)
	}

	metrics.SetPrometheusExporter(&observability.LoopbackPrometheusExporter{Endpoint: "http://127.0.0.1:9090/metrics"})
	status, text := getLocalRaw(handler, "/local/metrics/prometheus?token=secret", "secret-body")
	if status != http.StatusOK {
		t.Fatalf("loopback exporter status = %d body %q", status, text)
	}
	for _, want := range []string{
		`metin2_ops_local_requests_total{service="gamed"} 2`,
		`metin2_ops_local_errors_total{service="gamed"} 1`,
		`metin2_ops_local_requests_by_path{service="gamed",path="/local/build-info"} 1`,
		`metin2_ops_local_requests_by_path{service="gamed",path="/local/late-probe"} 1`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("exposition missing %q:\n%s", want, text)
		}
	}
	for _, forbidden := range []string{"secret", "token", "9090", "/healthz", "pprof", "postgres"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("exposition leaked %q:\n%s", forbidden, text)
		}
	}
	if snap = readMetrics(t, handler); snap.LocalRequestsTotal != 2 || snap.LocalRequestsByPath["/local/metrics/prometheus"] != 0 {
		t.Fatalf("prometheus read changed json counters: %+v", snap)
	}

	req := httptest.NewRequest(http.MethodGet, "/local/metrics/prometheus", nil)
	req.RemoteAddr = "10.1.2.3:9"
	forbiddenRec := httptest.NewRecorder()
	handler.ServeHTTP(forbiddenRec, req)
	if forbiddenRec.Code != http.StatusForbidden || forbiddenRec.Body.Len() != 0 {
		t.Fatalf("non-loopback caller = %d %q", forbiddenRec.Code, forbiddenRec.Body.String())
	}
	post := httptest.NewRequest(http.MethodPost, "/local/metrics/prometheus", strings.NewReader(`{"dsn":"postgres://secret"}`))
	post.RemoteAddr = "127.0.0.1:9"
	postRec := httptest.NewRecorder()
	handler.ServeHTTP(postRec, post)
	if postRec.Code != http.StatusMethodNotAllowed || strings.Contains(postRec.Body.String(), "secret") {
		t.Fatalf("POST = %d %q", postRec.Code, postRec.Body.String())
	}
}

func TestAuthdOpsMuxMountsLocalPrometheusFailClosed(t *testing.T) {
	mux := NewPprofMux("authd")
	handler := observability.WrapOpsAccessLog(nil, mux)
	gameMux := NewPprofMux("gamed")
	game := observability.WrapOpsAccessLog(nil, gameMux)
	metrics := observability.MountedAuthdOpsMetrics(mux)
	if metrics == nil || observability.MountedOpsMetrics(mux) != nil || observability.MountedAuthdOpsMetrics(gameMux) != nil {
		t.Fatal("metrics documents are not isolated by service")
	}
	status, body := getLocalRaw(handler, "/local/metrics/prometheus?token=secret", "secret-body")
	if status != http.StatusNotFound || body != "" {
		t.Fatalf("unset exporter = %d %q, want 404 empty", status, body)
	}
	for _, path := range []string{"/local/build-info?token=secret", "/local/missing?token=secret", "/local/nested/missing", "/healthz", "/debug/pprof/"} {
		getLocalRaw(handler, path, "secret-body")
	}
	metrics.SetPrometheusExporter(&observability.LoopbackPrometheusExporter{Endpoint: "http://10.1.2.3:9090/metrics"})
	status, body = getLocalRaw(handler, "/local/metrics/prometheus?token=secret", "secret-body")
	if status != http.StatusNotFound || body != "" {
		t.Fatalf("remote exporter = %d %q", status, body)
	}
	metrics.SetPrometheusExporter(&observability.LoopbackPrometheusExporter{Endpoint: "http://127.0.0.1:9090/metrics"})
	status, body = getLocalRaw(handler, "/local/metrics/prometheus?token=secret", "secret-body")
	if status != http.StatusOK {
		t.Fatalf("loopback exporter = %d %q", status, body)
	}
	for _, want := range []string{
		`metin2_ops_local_requests_total{service="authd"} 2`,
		`metin2_ops_local_errors_total{service="authd"} 1`,
		`metin2_ops_local_requests_by_path{service="authd",path="/local/build-info"} 1`,
		`metin2_ops_local_requests_by_path{service="authd",path="/local/missing"} 1`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q in %q", want, body)
		}
	}
	for _, forbidden := range []string{"secret", "token", "9090", "/healthz", "pprof", "/local/nested", "gamed"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("text leaked %q: %q", forbidden, body)
		}
	}
	snap := readMetrics(t, handler)
	if snap.Service != "authd" || snap.LocalRequestsTotal != 2 || snap.LocalErrorsTotal != 1 || len(snap.LocalRequestsByPath) != 2 || snap.LocalRequestsByPath["/local/build-info"] != 1 || snap.LocalRequestsByPath["/local/missing"] != 1 {
		t.Fatalf("json counters differ from text: %+v", snap)
	}
	for _, tc := range []struct {
		method, addr string
		status       int
	}{
		{http.MethodGet, "10.1.2.3:9", http.StatusForbidden},
		{http.MethodPost, "127.0.0.1:9", http.StatusMethodNotAllowed},
		{http.MethodHead, "127.0.0.1:9", http.StatusMethodNotAllowed},
	} {
		req := httptest.NewRequest(tc.method, "/local/metrics/prometheus?token=secret", strings.NewReader("secret-body"))
		req.RemoteAddr = tc.addr
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.status || rec.Body.Len() != 0 {
			t.Fatalf("%s %s = %d %q", tc.method, tc.addr, rec.Code, rec.Body.String())
		}
	}
	gameSnap := readMetrics(t, game)
	if gameSnap.Service != "gamed" || gameSnap.LocalRequestsTotal != 0 {
		t.Fatalf("gamed counters changed: %+v", gameSnap)
	}
	status, body = getLocal(game, "/local/metrics/prometheus")
	if status != http.StatusNotFound || body != "" {
		t.Fatalf("authd config unlocked gamed: %d %q", status, body)
	}
}

func readMetrics(t *testing.T, handler http.Handler) observability.OpsMetricsSnapshot {
	t.Helper()
	status, body := getLocal(handler, "/local/metrics")
	if status != http.StatusOK {
		t.Fatalf("metrics status = %d", status)
	}
	var snap observability.OpsMetricsSnapshot
	if err := json.Unmarshal([]byte(body), &snap); err != nil {
		t.Fatalf("decode metrics: %v", err)
	}
	return snap
}

func TestGamedOpsMuxStartupPrometheusExporterMissingConfigStaysClosed(t *testing.T) {
	t.Setenv("METIN2_PROMETHEUS_ENDPOINT", "")
	t.Setenv("METIN2_GAMED_PROMETHEUS_ENDPOINT", "")
	mux := NewPprofMux("gamed")
	handler := observability.WrapOpsAccessLog(nil, mux)

	if err := observability.ConfigureStartupPrometheusExporter("gamed", observability.MountedOpsMetrics(mux)); err != nil {
		t.Fatalf("missing config: %v", err)
	}
	status, body := getLocalRaw(handler, "/local/metrics/prometheus?token=secret", "secret-body")
	if status != http.StatusNotFound || body != "" {
		t.Fatalf("missing startup config = %d %q, want 404 empty", status, body)
	}
}

func TestGamedOpsMuxStartupPrometheusExporterUnlocksSameCounters(t *testing.T) {
	t.Setenv("METIN2_PROMETHEUS_ENDPOINT", "")
	t.Setenv("METIN2_GAMED_PROMETHEUS_ENDPOINT", "http://[::1]:9090/metrics")
	mux := NewPprofMux("gamed")
	handler := observability.WrapOpsAccessLog(nil, mux)

	if err := observability.ConfigureStartupPrometheusExporter("gamed", observability.MountedOpsMetrics(mux)); err != nil {
		t.Fatalf("valid config: %v", err)
	}
	if status, _ := getLocal(handler, "/local/build-info"); status != http.StatusOK {
		t.Fatalf("build-info status = %d, want 200", status)
	}
	status, text := getLocalRaw(handler, "/local/metrics/prometheus?token=secret", "secret-body")
	if status != http.StatusOK {
		t.Fatalf("startup exporter status = %d body %q", status, text)
	}
	for _, want := range []string{
		`metin2_ops_local_requests_total{service="gamed"} 1`,
		`metin2_ops_local_requests_by_path{service="gamed",path="/local/build-info"} 1`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("exposition missing %q:\n%s", want, text)
		}
	}
	for _, forbidden := range []string{"secret", "9090", "::1", "/healthz", "pprof"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("exposition leaked %q:\n%s", forbidden, text)
		}
	}
	snap := readMetrics(t, handler)
	if snap.LocalRequestsTotal != 1 || snap.LocalRequestsByPath["/local/build-info"] != 1 {
		t.Fatalf("json counters differ from the text: %+v", snap)
	}
	if status, _ = getLocal(handler, "/healthz"); status != http.StatusOK {
		t.Fatalf("healthz status = %d, want 200", status)
	}
	if status, _ = getLocal(handler, "/debug/pprof/"); status == http.StatusNotFound {
		t.Fatal("pprof index was not registered")
	}
}

func TestAuthdOpsMuxStartupPrometheusExporterStaysClosed(t *testing.T) {
	t.Setenv("METIN2_PROMETHEUS_ENDPOINT", "http://127.0.0.1:9090/metrics")
	t.Setenv("METIN2_AUTHD_PROMETHEUS_ENDPOINT", "http://127.0.0.1:9090/metrics")
	mux := NewPprofMux("authd")
	handler := observability.WrapOpsAccessLog(nil, mux)

	if err := observability.ConfigureStartupPrometheusExporter("authd", observability.MountedOpsMetrics(mux)); err != nil {
		t.Fatalf("authd startup: %v", err)
	}
	status, body := getLocal(handler, "/local/metrics/prometheus")
	if status != http.StatusNotFound || body != "" {
		t.Fatalf("authd prometheus = %d %q, want 404 empty", status, body)
	}
}
