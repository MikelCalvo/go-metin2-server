package observability

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestPrometheusExporterFromEndpointMissingOrBlankIsNoExporter(t *testing.T) {
	for _, raw := range []string{"", " ", "\t", " \n "} {
		exporter, err := PrometheusExporterFromEndpoint(raw)
		if err != nil || exporter != nil {
			t.Fatalf("blank %q: exporter=%v err=%v, want nil nil", raw, exporter, err)
		}
	}
}

func TestPrometheusExporterFromEndpointAcceptsExplicitLoopbackHTTP(t *testing.T) {
	for _, raw := range []string{
		"http://127.0.0.1:9090/metrics",
		"http://127.0.0.1/metrics",
		"http://localhost/metrics",
		"http://127.1.2.3:9100/metrics",
		"http://[::1]:9090/metrics",
		"http://localhost:9090/metrics",
		"http://LOCALHOST:9090/metrics",
		"HTTP://127.0.0.1:65535/metrics",
		"  http://127.0.0.1:1/metrics  ",
	} {
		exporter, err := PrometheusExporterFromEndpoint(raw)
		if err != nil || exporter == nil {
			t.Fatalf("accept %q: exporter=%v err=%v", raw, exporter, err)
		}
		if !exporter.Configured() {
			t.Fatalf("accept %q: exporter is not Configured", raw)
		}
	}
}

func TestPrometheusExporterFromEndpointRejectsWithoutLeakingValue(t *testing.T) {
	const secret = "s3cr3t-token"
	cases := map[string]string{
		"no scheme":            "127.0.0.1:9090/metrics",
		"bare host port":       "127.0.0.1:9090",
		"https":                "https://127.0.0.1:9090/metrics",
		"https upper":          "HTTPS://localhost:9090/metrics",
		"ftp":                  "ftp://127.0.0.1:9090/metrics",
		"remote ipv4":          "http://10.1.2.3:9090/metrics",
		"remote name":          "http://example.com:9090/metrics",
		"localhost lookalike":  "http://localhost.example.com:9090/metrics",
		"wildcard v4":          "http://0.0.0.0:9090/metrics",
		"wildcard v6":          "http://[::]:9090/metrics",
		"wildcard empty host":  "http://:9090/metrics",
		"empty host":           "http:///metrics",
		"scheme only":          "http://",
		"query":                "http://127.0.0.1:9090/metrics?token=" + secret,
		"bare query":           "http://127.0.0.1:9090?token=" + secret,
		"fragment":             "http://127.0.0.1:9090/metrics#" + secret,
		"userinfo":             "http://" + secret + "@127.0.0.1:9090/metrics",
		"userinfo remote":      "http://127.0.0.1:9090@10.1.2.3:9090/metrics",
		"other path":           "http://127.0.0.1:9090/" + secret,
		"deep path":            "http://127.0.0.1:9090/metrics/" + secret,
		"inner space":          "http://127.0.0.1:9090/met rics " + secret,
		"control char":         "http://127.0.0.1:9090/metrics\x00" + secret,
		"newline inside":       "http://127.0.0.1:9090\n/metrics" + secret,
		"missing path":         "http://127.0.0.1:9090",
		"root path":            "http://127.0.0.1:9090/",
		"missing path v6":      "http://[::1]:9090",
		"missing port v6":      "http://[::1]/metrics",
		"bare v6 no port":      "http://::1/metrics",
		"empty port":           "http://127.0.0.1:/metrics",
		"non numeric port":     "http://127.0.0.1:" + secret + "/metrics",
		"service name port":    "http://127.0.0.1:http/metrics",
		"zero port":            "http://127.0.0.1:0/metrics",
		"port too large":       "http://127.0.0.1:65536/metrics",
		"negative port":        "http://127.0.0.1:-1/metrics",
		"signed port":          "http://127.0.0.1:+9090/metrics",
		"remote then loopback": "http://10.1.2.3:9090@127.0.0.1:9090/metrics",
	}
	for name, raw := range cases {
		exporter, err := PrometheusExporterFromEndpoint(raw)
		if err == nil || exporter != nil {
			t.Fatalf("%s: %q accepted: exporter=%v err=%v", name, raw, exporter, err)
		}
		if err.Error() != "prometheus exporter endpoint refused" {
			t.Fatalf("%s: error = %q, want the constant refusal", name, err.Error())
		}
		if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "127.0.0.1") || strings.Contains(err.Error(), "10.1.2.3") {
			t.Fatalf("%s: error echoed the value: %q", name, err.Error())
		}
	}
}

func TestPrometheusExporterFromEndpointNeverAcceptsWhatTheExporterRefuses(t *testing.T) {
	for _, raw := range []string{
		"http://10.1.2.3:9090/metrics",
		"https://127.0.0.1:9090/metrics",
		"http://0.0.0.0:9090/metrics",
		"http://127.0.0.1:9090/metrics?x=1",
		"http://127.0.0.1:9090/other",
		"http://127.0.0.1:9090/metrics#f",
		"http://",
		"",
	} {
		if (LoopbackPrometheusExporter{Endpoint: raw}).Configured() {
			t.Fatalf("precondition: exporter accepts %q", raw)
		}
		if exporter, err := PrometheusExporterFromEndpoint(raw); exporter != nil && err == nil {
			t.Fatalf("startup accepted %q that SetPrometheusExporter refuses", raw)
		}
	}
}

// clearPrometheusStartupEnv leaves every startup variable truly unset. t.Setenv
// registers the restore of the original value; Unsetenv then removes it so a
// present-but-blank override is never implied.
func clearPrometheusStartupEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"METIN2_PROMETHEUS_ENDPOINT",
		"METIN2_GAMED_PROMETHEUS_ENDPOINT",
		"METIN2_AUTHD_PROMETHEUS_ENDPOINT",
	} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatalf("unset %s: %v", key, err)
		}
	}
}

func prometheusStatus(m *OpsMetrics) (int, string) {
	req := httptest.NewRequest(http.MethodGet, "/local/metrics/prometheus", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	rec := httptest.NewRecorder()
	m.PrometheusHandler().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestConfigureStartupPrometheusExporterMissingOrBlankStaysFailClosed(t *testing.T) {
	clearPrometheusStartupEnv(t)
	metrics := NewOpsMetrics()
	metrics.SetService("gamed")
	check := func(label string) {
		t.Helper()
		if err := ConfigureStartupPrometheusExporter("gamed", metrics); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		if metrics.PrometheusConfigured() {
			t.Fatalf("%s configured an exporter", label)
		}
		if status, body := prometheusStatus(metrics); status != http.StatusNotFound || body != "" {
			t.Fatalf("%s = %d %q, want 404 empty", label, status, body)
		}
	}
	check("unset env")
	t.Setenv("METIN2_PROMETHEUS_ENDPOINT", "  ")
	check("blank shared env")
	t.Setenv("METIN2_GAMED_PROMETHEUS_ENDPOINT", "\t")
	check("blank service env")

	// Missing config needs no mounted document at all.
	if err := ConfigureStartupPrometheusExporter("gamed", nil); err != nil {
		t.Fatalf("nil metrics with blank env: %v", err)
	}
}

func TestConfigureStartupPrometheusExporterValidValueUnlocksText(t *testing.T) {
	clearPrometheusStartupEnv(t)
	t.Setenv("METIN2_GAMED_PROMETHEUS_ENDPOINT", "http://127.0.0.1:9090/metrics")
	metrics := NewOpsMetrics()
	metrics.SetService("gamed")
	if err := ConfigureStartupPrometheusExporter("gamed", metrics); err != nil {
		t.Fatalf("valid env: %v", err)
	}
	if !metrics.PrometheusConfigured() {
		t.Fatal("valid env did not configure the exporter")
	}
	status, body := prometheusStatus(metrics)
	if status != http.StatusOK || !strings.Contains(body, `metin2_ops_local_requests_total{service="gamed"} 0`) {
		t.Fatalf("valid env = %d %q", status, body)
	}
	if strings.Contains(body, "9090") || strings.Contains(body, "127.0.0.1") {
		t.Fatalf("exposition echoed the endpoint: %q", body)
	}
}

func TestConfigureStartupPrometheusExporterPrecedenceAndBlankOverride(t *testing.T) {
	clearPrometheusStartupEnv(t)
	t.Setenv("METIN2_PROMETHEUS_ENDPOINT", "http://127.0.0.1:9091/metrics")
	metrics := NewOpsMetrics()
	if err := ConfigureStartupPrometheusExporter("gamed", metrics); err != nil || !metrics.PrometheusConfigured() {
		t.Fatalf("shared value: configured=%t err=%v", metrics.PrometheusConfigured(), err)
	}

	// A present but blank service override disables the shared value.
	t.Setenv("METIN2_GAMED_PROMETHEUS_ENDPOINT", "")
	if err := ConfigureStartupPrometheusExporter("gamed", metrics); err != nil || metrics.PrometheusConfigured() {
		t.Fatalf("blank override: configured=%t err=%v", metrics.PrometheusConfigured(), err)
	}

	// A service value wins over a bad shared value.
	t.Setenv("METIN2_PROMETHEUS_ENDPOINT", "http://10.1.2.3:9090/metrics")
	t.Setenv("METIN2_GAMED_PROMETHEUS_ENDPOINT", "http://localhost:9092/metrics")
	if err := ConfigureStartupPrometheusExporter("gamed", metrics); err != nil || !metrics.PrometheusConfigured() {
		t.Fatalf("service value: configured=%t err=%v", metrics.PrometheusConfigured(), err)
	}

	// A bad service value wins over a good shared value and refuses.
	t.Setenv("METIN2_PROMETHEUS_ENDPOINT", "http://127.0.0.1:9091/metrics")
	t.Setenv("METIN2_GAMED_PROMETHEUS_ENDPOINT", "http://10.1.2.3:9090/metrics")
	if err := ConfigureStartupPrometheusExporter("gamed", metrics); err == nil {
		t.Fatal("bad service value did not refuse startup")
	}
}

func TestConfigureStartupPrometheusExporterRefusalClearsAndDoesNotEcho(t *testing.T) {
	clearPrometheusStartupEnv(t)
	metrics := NewOpsMetrics()
	metrics.SetPrometheusExporter(&LoopbackPrometheusExporter{Endpoint: "http://127.0.0.1:9090/metrics"})
	for _, raw := range []string{
		"http://10.1.2.3:9090/metrics?token=s3cr3t",
		"https://127.0.0.1:9090/metrics",
		"http://0.0.0.0:9090/metrics",
		"http://[::]:9090/metrics",
		"not a url s3cr3t",
		"http://127.0.0.1:9090",
		"http://127.0.0.1:9090/",
	} {
		t.Setenv("METIN2_GAMED_PROMETHEUS_ENDPOINT", raw)
		err := ConfigureStartupPrometheusExporter("gamed", metrics)
		if err == nil || err.Error() != "prometheus exporter endpoint refused" {
			t.Fatalf("%q: err = %v, want constant refusal", raw, err)
		}
		if strings.Contains(err.Error(), "s3cr3t") || strings.Contains(err.Error(), "10.1.2.3") {
			t.Fatalf("%q: error echoed the value: %q", raw, err.Error())
		}
		if metrics.PrometheusConfigured() {
			t.Fatalf("%q: refusal left an exporter configured", raw)
		}
		if status, body := prometheusStatus(metrics); status != http.StatusNotFound || body != "" {
			t.Fatalf("%q: refused startup served %d %q", raw, status, body)
		}
	}
}

func TestConfigureStartupPrometheusExporterIsGamedOnly(t *testing.T) {
	clearPrometheusStartupEnv(t)
	t.Setenv("METIN2_PROMETHEUS_ENDPOINT", "http://127.0.0.1:9090/metrics")
	t.Setenv("METIN2_AUTHD_PROMETHEUS_ENDPOINT", "http://127.0.0.1:9090/metrics")
	for _, service := range []string{"authd", "", "other"} {
		metrics := NewOpsMetrics()
		if err := ConfigureStartupPrometheusExporter(service, metrics); err != nil {
			t.Fatalf("service %q: %v", service, err)
		}
		if metrics.PrometheusConfigured() {
			t.Fatalf("service %q configured an exporter; only gamed may", service)
		}
	}
	if err := ConfigureStartupPrometheusExporter("authd", nil); err != nil {
		t.Fatalf("authd without a document: %v", err)
	}
}

func TestConfigureStartupPrometheusExporterValidValueWithoutMountFailsClosed(t *testing.T) {
	clearPrometheusStartupEnv(t)
	t.Setenv("METIN2_GAMED_PROMETHEUS_ENDPOINT", "http://127.0.0.1:9090/metrics")
	err := ConfigureStartupPrometheusExporter("gamed", nil)
	if err == nil || err.Error() != "prometheus exporter mount unavailable" {
		t.Fatalf("err = %v, want mount unavailable", err)
	}
	if strings.Contains(err.Error(), "9090") {
		t.Fatalf("error echoed the value: %q", err.Error())
	}
}
