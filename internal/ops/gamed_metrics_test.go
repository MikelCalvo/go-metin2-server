package ops

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/observability"
)

func TestGamedOpsMuxMountsLocalMetrics(t *testing.T) {
	mux := NewPprofMux("gamed")
	handler := observability.WrapOpsAccessLog(nil, mux)

	status, body := getLocal(handler, "/local/build-info")
	if status != http.StatusOK {
		t.Fatalf("build-info status = %d, want 200", status)
	}
	if !strings.Contains(body, "{") {
		t.Fatal("build-info response is not JSON")
	}

	mux.HandleFunc("/local/late-probe", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	status, _ = getLocal(handler, "/local/late-probe")
	if status != http.StatusServiceUnavailable {
		t.Fatalf("late probe status = %d, want 503", status)
	}

	status, nested := getLocal(handler, "/local/persistence/status")
	if status != http.StatusNotFound {
		t.Fatalf("nested status = %d, want 404", status)
	}
	if strings.Contains(nested, "local_requests_total") {
		t.Fatal("nested miss served the metrics document")
	}

	status, _ = getLocal(handler, "/healthz")
	if status != http.StatusOK {
		t.Fatalf("healthz status = %d, want 200", status)
	}
	status, _ = getLocal(handler, "/debug/pprof/")
	if status == http.StatusNotFound {
		t.Fatal("pprof index was not registered")
	}

	status, secret := getLocalRaw(handler, "/local/metrics?token=secret", "secret-body")
	if status != http.StatusOK {
		t.Fatalf("metrics status = %d, want 200", status)
	}
	if strings.Contains(secret, "secret") {
		t.Fatalf("metrics document echoed the request: %s", secret)
	}
	var snap observability.OpsMetricsSnapshot
	if err := json.Unmarshal([]byte(secret), &snap); err != nil {
		t.Fatalf("decode metrics: %v", err)
	}
	if snap.Service != "gamed" || snap.LocalRequestsTotal != 2 || snap.LocalErrorsTotal != 1 {
		t.Fatalf("snapshot = %+v, want gamed total 2 errors 1", snap)
	}
	if snap.LocalRequestsByPath["/local/build-info"] != 1 || snap.LocalRequestsByPath["/local/late-probe"] != 1 {
		t.Fatalf("paths = %+v", snap.LocalRequestsByPath)
	}
	if _, ok := snap.LocalRequestsByPath["/local/metrics"]; ok {
		t.Fatal("reading metrics counted itself")
	}
	if _, ok := snap.LocalRequestsByPath["/healthz"]; ok {
		t.Fatal("healthz was counted")
	}
	if _, ok := snap.LocalRequestsByPath["/local/persistence/status"]; ok {
		t.Fatal("nested path was counted")
	}

	status, forbidden := getLocalRaw(handler, "/local/metrics", "")
	req := httptest.NewRequest(http.MethodGet, "/local/metrics", nil)
	req.RemoteAddr = "10.1.2.3:9"
	forbiddenRec := httptest.NewRecorder()
	handler.ServeHTTP(forbiddenRec, req)
	if forbiddenRec.Code != http.StatusForbidden || forbiddenRec.Body.Len() != 0 {
		t.Fatalf("non-loopback metrics = %d %q", forbiddenRec.Code, forbiddenRec.Body.String())
	}
	if status != http.StatusOK || strings.Contains(forbidden, "10.1.2.3") {
		t.Fatal("loopback metrics read changed")
	}
}

func TestAuthdOpsMuxMountsIndependentLocalMetrics(t *testing.T) {
	auth := observability.WrapOpsAccessLog(nil, NewPprofMux("authd"))
	game := observability.WrapOpsAccessLog(nil, NewPprofMux("gamed"))
	for _, path := range []string{"/local/build-info?secret=query", "/local/missing?secret=query", "/local/nested/missing", "/healthz", "/debug/pprof/"} {
		getLocalRaw(auth, path, "secret-body")
	}
	status, body := getLocalRaw(auth, "/local/metrics?secret=query", "secret-body")
	if status != http.StatusOK || strings.Contains(body, "secret") {
		t.Fatalf("authd metrics = %d %q", status, body)
	}
	var snap observability.OpsMetricsSnapshot
	if err := json.Unmarshal([]byte(body), &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Service != "authd" || snap.LocalRequestsTotal != 2 || snap.LocalErrorsTotal != 1 || snap.LocalRequestsByPath["/local/build-info"] != 1 || snap.LocalRequestsByPath["/local/missing"] != 1 || len(snap.LocalRequestsByPath) != 2 {
		t.Fatalf("authd snapshot = %+v", snap)
	}
	for _, tc := range []struct {
		method, addr string
		want         int
	}{
		{http.MethodGet, "10.1.2.3:9", http.StatusForbidden},
		{http.MethodPost, "127.0.0.1:9", http.StatusMethodNotAllowed},
	} {
		req := httptest.NewRequest(tc.method, "/local/metrics", nil)
		req.RemoteAddr = tc.addr
		rec := httptest.NewRecorder()
		auth.ServeHTTP(rec, req)
		if rec.Code != tc.want || rec.Body.Len() != 0 {
			t.Fatalf("metrics %s %s = %d %q", tc.method, tc.addr, rec.Code, rec.Body.String())
		}
	}
	_, gameBody := getLocal(game, "/local/metrics")
	if err := json.Unmarshal([]byte(gameBody), &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Service != "gamed" || snap.LocalRequestsTotal != 0 || snap.LocalErrorsTotal != 0 {
		t.Fatalf("gamed snapshot = %+v", snap)
	}
	if status, _ := getLocal(auth, "/local/trace"); status != http.StatusOK {
		t.Fatalf("authd /local/trace = %d, want 200", status)
	}
	if status, _ := getLocal(auth, "/local/metrics/prometheus"); status != http.StatusNotFound {
		t.Fatalf("authd /local/metrics/prometheus = %d, want 404", status)
	}
}

func getLocal(handler http.Handler, path string) (int, string) {
	return getLocalRaw(handler, path, "")
}

func getLocalRaw(handler http.Handler, path, body string) (int, string) {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(http.MethodGet, path, reader)
	req.RemoteAddr = "127.0.0.1:1234"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}
