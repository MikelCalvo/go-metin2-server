package observability

import (
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
)

// Prometheus exporter startup env names. The service-specific value wins over
// the shared name, matching the log sink and access-log sampler choices. A
// blank value is missing config and keeps the text path at 404. Only gamed
// mounts the text path, so there is no authd name.
const (
	prometheusEndpointEnvShared = "METIN2_PROMETHEUS_ENDPOINT"
	prometheusEndpointEnvGamed  = "METIN2_GAMED_PROMETHEUS_ENDPOINT"
)

var (
	errPrometheusEndpointRefused  = errors.New("prometheus exporter endpoint refused")
	errPrometheusMountUnavailable = errors.New("prometheus exporter mount unavailable")
)

// PrometheusExporterFromEndpoint turns one raw configured endpoint into the
// already-owned LoopbackPrometheusExporter, or refuses it.
//
// A blank value is missing config: it returns (nil, nil) and no exporter.
// Everything LoopbackPrometheusExporter.Configured refuses stays refused
// (malformed, non-loopback, wildcard, HTTPS, query- or fragment-bearing,
// other paths). Startup also requires exactly /metrics and validates any
// explicit port as numeric in 1-65535; an omitted port uses HTTP port 80.
// The refusal is a constant error that does not include the value.
func PrometheusExporterFromEndpoint(raw string) (*LoopbackPrometheusExporter, error) {
	endpoint := strings.TrimSpace(raw)
	if endpoint == "" {
		return nil, nil
	}
	exporter := LoopbackPrometheusExporter{Endpoint: endpoint}
	if !exporter.Configured() || !prometheusStartupEndpointValid(endpoint) {
		return nil, errPrometheusEndpointRefused
	}
	return &exporter, nil
}

func prometheusStartupEndpointValid(endpoint string) bool {
	const scheme = "http://"
	if len(endpoint) <= len(scheme) || !strings.EqualFold(endpoint[:len(scheme)], scheme) {
		return false
	}
	hostport, path, found := strings.Cut(endpoint[len(scheme):], "/")
	if !found || path != "metrics" {
		return false
	}
	if !strings.Contains(hostport, ":") {
		return hostport != ""
	}
	host, port, err := net.SplitHostPort(hostport)
	if err != nil || host == "" || port == "" {
		return false
	}
	for _, c := range port {
		if c < '0' || c > '9' {
			return false
		}
	}
	n, err := strconv.ParseUint(port, 10, 16)
	return err == nil && n >= 1
}

// ConfigureStartupPrometheusExporter selects the already-owned loopback
// Prometheus exporter once, before gamed serves the ops mux, on the OpsMetrics
// document that the mux mounts. Only gamed has the text path: every other
// service name is a no-op. Missing or blank config clears the exporter and
// leaves /local/metrics/prometheus at 404 with an empty body. An invalid value
// refuses startup with a constant error that does not echo it and leaves no
// exporter set. A valid value with no mounted document also refuses, because
// there would be nothing to unlock. Nothing is dialed.
func ConfigureStartupPrometheusExporter(serviceName string, metrics *OpsMetrics) error {
	if strings.ToLower(strings.TrimSpace(serviceName)) != "gamed" {
		return nil
	}
	exporter, err := PrometheusExporterFromEndpoint(startupPrometheusEndpoint())
	if err != nil {
		metrics.SetPrometheusExporter(nil)
		return err
	}
	if exporter == nil {
		metrics.SetPrometheusExporter(nil)
		return nil
	}
	if metrics == nil {
		return errPrometheusMountUnavailable
	}
	metrics.SetPrometheusExporter(exporter)
	if !metrics.PrometheusConfigured() {
		metrics.SetPrometheusExporter(nil)
		return errPrometheusEndpointRefused
	}
	return nil
}

func startupPrometheusEndpoint() string {
	if raw, ok := os.LookupEnv(prometheusEndpointEnvGamed); ok {
		return raw
	}
	return os.Getenv(prometheusEndpointEnvShared)
}
