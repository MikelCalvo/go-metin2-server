package ops

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/observability"
)

func TestGamedOpsMuxMountsLocalTrace(t *testing.T) {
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
	if strings.Contains(nested, "span_count") {
		t.Fatal("nested miss served the trace document")
	}

	status, _ = getLocal(handler, "/healthz")
	if status != http.StatusOK {
		t.Fatalf("healthz status = %d, want 200", status)
	}
	status, _ = getLocal(handler, "/debug/pprof/")
	if status == http.StatusNotFound {
		t.Fatal("pprof index was not registered")
	}

	status, secret := getLocalRaw(handler, "/local/trace?token=secret", "secret-body")
	if status != http.StatusOK {
		t.Fatalf("trace status = %d, want 200", status)
	}
	if strings.Contains(secret, "secret") {
		t.Fatalf("trace document echoed the request: %s", secret)
	}
	var snap observability.OpsTraceSnapshot
	if err := json.Unmarshal([]byte(secret), &snap); err != nil {
		t.Fatalf("decode trace: %v", err)
	}
	if snap.Service != "gamed" || snap.Exporter != "fail-closed" || snap.SpanCount != 2 || len(snap.Spans) != 2 {
		t.Fatalf("snapshot = %+v, want gamed fail-closed span_count 2", snap)
	}
	if snap.Spans[0].Attributes["http.target"] != "/local/build-info" || snap.Spans[0].StatusCode != 1 {
		t.Fatalf("first span = %+v", snap.Spans[0])
	}
	last := snap.Spans[1]
	if last.Attributes["http.target"] != "/local/late-probe" || last.StatusCode != 2 || last.Name != "ops.local.request" {
		t.Fatalf("error span = %+v", last)
	}
	for _, span := range snap.Spans {
		if span.Attributes["http.target"] == "/local/trace" || span.Attributes["http.target"] == "/healthz" || strings.Contains(span.Attributes["http.target"], "persistence") {
			t.Fatalf("unexpected span target %+v", span)
		}
	}

	status, prom := getLocal(handler, "/local/metrics/prometheus")
	if status != http.StatusNotFound || prom != "" {
		t.Fatalf("unset exporter prometheus = %d %q, want 404 empty", status, prom)
	}

	status, forbidden := getLocalRaw(handler, "/local/trace", "")
	req := httptest.NewRequest(http.MethodGet, "/local/trace", nil)
	req.RemoteAddr = "10.1.2.3:9"
	forbiddenRec := httptest.NewRecorder()
	handler.ServeHTTP(forbiddenRec, req)
	if forbiddenRec.Code != http.StatusForbidden || forbiddenRec.Body.Len() != 0 {
		t.Fatalf("non-loopback trace = %d %q", forbiddenRec.Code, forbiddenRec.Body.String())
	}
	if status != http.StatusOK || strings.Contains(forbidden, "10.1.2.3") {
		t.Fatal("loopback trace read changed")
	}

	trace := observability.MountedOpsTrace(mux)
	if trace == nil {
		t.Fatal("gamed mux lost the trace document")
	}
	if _, ok := trace.Export(); ok {
		t.Fatal("mounted trace exported without an exporter")
	}
	trace.SetExporter(&observability.LoopbackTraceExporter{Endpoint: "http://10.1.2.3:4318/v1/traces"})
	if _, ok := trace.Export(); ok {
		t.Fatal("mounted trace accepted a remote exporter")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()
	gotPost := make(chan struct{}, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, 64)
		_, _ = conn.Read(buf)
		gotPost <- struct{}{}
	}()
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	trace.SetExporter(&observability.LoopbackTraceExporter{Endpoint: "http://127.0.0.1:" + port + "/v1/traces"})
	status, after := getLocal(handler, "/local/build-info")
	if status != http.StatusOK {
		t.Fatalf("build-info after exporter = %d", status)
	}
	select {
	case <-gotPost:
		t.Fatalf("recording a span dialed the collector: %s", after)
	case <-time.After(50 * time.Millisecond):
	}
	spans, ok := trace.Export()
	if !ok || len(spans) == 0 {
		t.Fatalf("opt-in export ok=%v spans=%d", ok, len(spans))
	}
	select {
	case <-gotPost:
	case <-time.After(2 * time.Second):
		t.Fatal("opt-in loopback export did not POST")
	}
	if observability.MountedOpsTrace(NewPprofMux("gamed")).Snapshot().Exporter != "fail-closed" {
		t.Fatal("a fresh gamed mount inherited the exporter")
	}
}

func TestAuthdTraceRejectsRemoteOriginRegardlessOfHeaders(t *testing.T) {
	authMux, gameMux := NewPprofMux("authd"), NewPprofMux("gamed")
	auth, game := observability.WrapOpsAccessLog(nil, authMux), observability.WrapOpsAccessLog(nil, gameMux)
	authTrace, gameTrace := observability.MountedOpsTrace(authMux), observability.MountedOpsTrace(gameMux)
	for _, remote := range []string{"198.51.100.17:1234", "[2001:db8::1]:1234", "", "not-an-ip:1234"} {
		req := httptest.NewRequest(http.MethodGet, "/local/build-info?secret=query", nil)
		req.RemoteAddr = remote
		req.Header.Set("X-Forwarded-For", "127.0.0.1")
		req.Header.Set("Forwarded", "for=127.0.0.1")
		rec := httptest.NewRecorder()
		auth.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden || authTrace.Snapshot().SpanCount != 0 {
			t.Fatalf("remote %q: status=%d snapshot=%+v", remote, rec.Code, authTrace.Snapshot())
		}
	}
	for _, remote := range []string{"127.0.0.1:1234", "[::1]:1234"} {
		req := httptest.NewRequest(http.MethodGet, "/local/build-info", nil)
		req.RemoteAddr = remote
		req.Header.Set("X-Forwarded-For", "198.51.100.17")
		rec := httptest.NewRecorder()
		auth.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("local %q: status=%d", remote, rec.Code)
		}
	}
	if got := authTrace.Snapshot(); got.SpanCount != 2 {
		t.Fatalf("auth snapshot=%+v", got)
	}
	if got := gameTrace.Snapshot(); got.SpanCount != 0 {
		t.Fatalf("gamed ring changed: %+v", got)
	}
	req := httptest.NewRequest(http.MethodGet, "/local/build-info", nil)
	req.RemoteAddr = "198.51.100.17:1234"
	game.ServeHTTP(httptest.NewRecorder(), req)
	if got := gameTrace.Snapshot(); got.SpanCount != 1 {
		t.Fatalf("gamed remote behavior changed: %+v", got)
	}
	if got := authTrace.Snapshot(); got.SpanCount != 2 {
		t.Fatalf("auth ring changed: %+v", got)
	}
}

func TestAuthdOpsMuxMountsIndependentLocalTrace(t *testing.T) {
	mux := NewPprofMux("authd")
	handler := observability.WrapOpsAccessLog(nil, mux)
	gameMux := NewPprofMux("gamed")
	gameHandler := observability.WrapOpsAccessLog(nil, gameMux)
	authTrace := observability.MountedOpsTrace(mux)
	gameTrace := observability.MountedOpsTrace(gameMux)
	if authTrace == nil || gameTrace == nil || authTrace == gameTrace {
		t.Fatal("authd and gamed must have separate mounted traces")
	}
	if _, ok := authTrace.Export(); ok {
		t.Fatal("authd exported without an exporter")
	}

	req := httptest.NewRequest(http.MethodGet, "/local/build-info?token=secret-query", strings.NewReader("secret-body"))
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set("Authorization", "secret-header")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("authd build-info status = %d, want 200", rec.Code)
	}
	var status int
	if status, _ = getLocal(gameHandler, "/local/build-info"); status != http.StatusOK {
		t.Fatalf("gamed build-info status = %d", status)
	}
	mux.HandleFunc("/local/late-probe", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	if status, _ = getLocal(handler, "/local/late-probe"); status != http.StatusServiceUnavailable {
		t.Fatalf("authd late probe status = %d", status)
	}
	if status, _ = getLocal(handler, "/healthz"); status != http.StatusOK {
		t.Fatalf("authd healthz status = %d, want 200", status)
	}
	if status, _ = getLocal(handler, "/debug/pprof/"); status == http.StatusNotFound {
		t.Fatal("authd pprof index was not registered")
	}
	if status, _ = getLocal(handler, "/local/nested/status"); status != http.StatusNotFound {
		t.Fatalf("nested status = %d", status)
	}

	req = httptest.NewRequest(http.MethodGet, "/local/trace?token=secret-query", strings.NewReader("secret-body"))
	req.Header.Set("Authorization", "secret-header")
	req.RemoteAddr = "198.51.100.17:1234"
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || rec.Body.Len() != 0 {
		t.Fatalf("non-loopback trace = %d %q", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodPost, "/local/trace", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed || rec.Body.Len() != 0 {
		t.Fatalf("non-GET trace = %d %q", rec.Code, rec.Body.String())
	}

	status, body := getLocalRaw(handler, "/local/trace?token=secret-query", "secret-body")
	if status != http.StatusOK || strings.Contains(body, "secret") || strings.Contains(body, "198.51.100.17") {
		t.Fatalf("authd trace status = %d body = %q", status, body)
	}
	var snap observability.OpsTraceSnapshot
	if err := json.Unmarshal([]byte(body), &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Service != "authd" || snap.Exporter != "fail-closed" || snap.SpanCount != 2 || len(snap.Spans) != 2 {
		t.Fatalf("authd snapshot = %+v", snap)
	}
	for i, want := range []struct {
		path   string
		status int
	}{{"/local/build-info", 1}, {"/local/late-probe", 2}} {
		span := snap.Spans[i]
		attrs := map[string]string{"service.name": "authd", "http.method": "GET", "http.target": want.path}
		if span.Name != "ops.local.request" || span.StatusCode != want.status || !reflect.DeepEqual(span.Attributes, attrs) {
			t.Fatalf("authd span = %+v, want attributes %+v status %d", span, attrs, want.status)
		}
	}
	_, _ = getLocal(handler, "/local/trace")
	if got := authTrace.Snapshot(); got.SpanCount != 2 {
		t.Fatalf("trace reads or quiet endpoints recorded spans: %+v", got)
	}
	game := gameTrace.Snapshot()
	if game.Service != "gamed" || game.Exporter != "fail-closed" || game.SpanCount != 1 || game.Spans[0].Attributes["service.name"] != "gamed" {
		t.Fatalf("gamed snapshot not independent: %+v", game)
	}
	if other := observability.MountedOpsTrace(NewPprofMux("other")); other != nil {
		t.Fatal("unrelated service unexpectedly mounted trace")
	}
}
