package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/observability"
	"github.com/MikelCalvo/go-metin2-server/internal/ops"
)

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
