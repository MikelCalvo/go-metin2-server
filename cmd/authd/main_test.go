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
	"syscall"
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/observability"
	"github.com/MikelCalvo/go-metin2-server/internal/ops"
)

func TestAuthdTraceStartupBoundary(t *testing.T) {
	if os.Getenv("AUTHD_TRACE_CHILD") == "1" {
		main()
		return
	}
	for _, raw := range []string{
		"http://198.51.100.1:4318/v1/traces?token=secret", "http://0.0.0.0:4318", "http://[::]:4318",
		"https://127.0.0.1:4318/v1/traces", "http://localhost:0", "http://localhost:65536", "http://localhost:abc",
		"http://localhost:", "http://user:secret@localhost:4318", "http://localhost/other", "http://localhost/v1/traces#secret", "http://localhost/v1/traces/",
	} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestAuthdTraceStartupBoundary$")
		cmd.Env = append(os.Environ(), "AUTHD_TRACE_CHILD=1", "METIN2_AUTHD_TRACE_EXPORT_ENDPOINT="+raw)
		output, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(output), "trace exporter configuration refused") || strings.Contains(string(output), raw) || strings.Contains(string(output), "secret") {
			t.Fatalf("startup did not safely refuse invalid setting: err=%v output=%q", err, output)
		}
	}
}

func TestAuthdTraceRealStartup(t *testing.T) {
	if os.Getenv("AUTHD_TRACE_REAL_CHILD") == "1" {
		main()
		return
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	listener.Close()
	collector, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer collector.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestAuthdTraceRealStartup$")
	for _, env := range os.Environ() {
		if !strings.HasPrefix(env, "METIN2_") && !strings.HasPrefix(env, "AUTHD_TRACE_") {
			cmd.Env = append(cmd.Env, env)
		}
	}
	cmd.Env = append(cmd.Env, "AUTHD_TRACE_REAL_CHILD=1", "METIN2_AUTHD_PPROF_ADDR="+addr,
		"METIN2_AUTHD_LEGACY_ADDR=127.0.0.1:0", "METIN2_AUTHD_ACCOUNT_STORE_DIR="+t.TempDir(),
		"METIN2_AUTHD_LOGIN_TICKET_STORE_DIR="+t.TempDir(), "METIN2_AUTHD_TRACE_EXPORT_ENDPOINT=http://"+collector.Addr().String()+"/v1/traces")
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
	var response *http.Response
	for ctx.Err() == nil {
		response, err = client.Get("http://" + addr + "/local/build-info?token=hidden")
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("startup unavailable: %v", err)
	}
	io.Copy(io.Discard, response.Body)
	response.Body.Close()
	response, err = client.Get("http://" + addr + "/local/trace")
	if err != nil {
		t.Fatal(err)
	}
	var snap observability.OpsTraceSnapshot
	err = json.NewDecoder(response.Body).Decode(&snap)
	response.Body.Close()
	if err != nil || response.StatusCode != 200 || snap.Service != "authd" || snap.Exporter != "loopback" || snap.SpanCount != 1 || snap.Spans[0].Attributes["http.target"] != "/local/build-info" {
		t.Fatalf("live snapshot: %+v %v", snap, err)
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("shutdown: %v %s", err, output.String())
	}
	if err := collector.(*net.TCPListener).SetDeadline(time.Now().Add(150 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if conn, err := collector.Accept(); err == nil {
		conn.Close()
		t.Fatal("real startup or requests contacted collector")
	} else if ne, ok := err.(net.Error); !ok || !ne.Timeout() {
		t.Fatal(err)
	}
}

func TestAuthdTraceStartupMountedAndIsolated(t *testing.T) {
	collector, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer collector.Close()
	endpoint := "http://" + collector.Addr().String() + "/v1/traces"
	for _, tc := range []struct{ name, raw, exporter string }{
		{"blank", " \t ", "fail-closed"}, {"valid", "  " + endpoint + "  ", "loopback"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("METIN2_AUTHD_TRACE_EXPORT_ENDPOINT", tc.raw)
			t.Setenv("METIN2_GAMED_TRACE_EXPORT_ENDPOINT", "http://198.51.100.1/secret")
			mux, err := newStartupOpsHandler()
			if err != nil {
				t.Fatal(err)
			}
			game := ops.NewPprofMux("gamed")
			if observability.MountedOpsTrace(game).Snapshot().Exporter != "fail-closed" {
				t.Fatal("gamed exporter changed")
			}
			h := observability.WrapOpsAccessLog(nil, mux)
			req := httptest.NewRequest(http.MethodGet, "/local/build-info?token=secret", strings.NewReader("secret"))
			req.RemoteAddr = "127.0.0.1:1"
			h.ServeHTTP(httptest.NewRecorder(), req)
			req = httptest.NewRequest(http.MethodGet, "/local/trace?token=secret", nil)
			req.RemoteAddr = "127.0.0.1:1"
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			var snap observability.OpsTraceSnapshot
			if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &snap) != nil || snap.Service != "authd" || snap.Exporter != tc.exporter || snap.SpanCount != 1 || snap.Spans[0].Attributes["service.name"] != "authd" || snap.Spans[0].Attributes["http.target"] != "/local/build-info" || strings.Contains(rec.Body.String(), "secret") || strings.Contains(rec.Body.String(), endpoint) {
				t.Fatalf("unexpected snapshot %d %q", rec.Code, rec.Body.String())
			}
			if observability.MountedOpsTrace(game).Snapshot().SpanCount != 0 {
				t.Fatal("rings not isolated")
			}
			req.RemoteAddr = "198.51.100.1:1"
			req.Header.Set("X-Forwarded-For", "127.0.0.1")
			rec = httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != 403 || rec.Body.Len() != 0 {
				t.Fatalf("remote read %d %q", rec.Code, rec.Body.String())
			}
			req = httptest.NewRequest(http.MethodPost, "/local/trace", nil)
			req.RemoteAddr = "127.0.0.1:1"
			rec = httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != 405 || rec.Body.Len() != 0 {
				t.Fatalf("POST %d %q", rec.Code, rec.Body.String())
			}
		})
	}
	if err := collector.(*net.TCPListener).SetDeadline(time.Now().Add(150 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if conn, err := collector.Accept(); err == nil {
		conn.Close()
		t.Fatal("startup or requests contacted collector")
	} else if ne, ok := err.(net.Error); !ok || !ne.Timeout() {
		t.Fatal(err)
	}
}

func TestAuthdTraceStartupUnsetAndMountValidation(t *testing.T) {
	const key = "METIN2_AUTHD_TRACE_EXPORT_ENDPOINT"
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
	mux, err := newStartupOpsHandler()
	if err != nil || observability.MountedOpsTrace(mux).Snapshot().Exporter != "fail-closed" {
		t.Fatalf("unset: %v", err)
	}
	for _, raw := range []string{"http://localhost", "http://127.0.0.1/", "http://[::1]:4318/v1/traces", "http://127.0.0.1:65535"} {
		t.Setenv(key, raw)
		mux, err := newStartupOpsHandler()
		if err != nil || observability.MountedOpsTrace(mux).Snapshot().Exporter != "loopback" {
			t.Fatalf("valid config rejected: %v", err)
		}
	}
	if applyStartupTraceExporter(nil) == nil || applyStartupTraceExporter(ops.NewPprofMux("gamed")) == nil {
		t.Fatal("missing authd mount accepted")
	}
}

func TestAuthdTraceExplicitExport(t *testing.T) {
	posts := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		posts <- r.Method + " " + r.URL.Path
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	t.Setenv("METIN2_AUTHD_TRACE_EXPORT_ENDPOINT", server.URL+"/v1/traces")
	mux, err := newStartupOpsHandler()
	if err != nil {
		t.Fatal(err)
	}
	h := observability.WrapOpsAccessLog(nil, mux)
	req := httptest.NewRequest(http.MethodGet, "/local/build-info", nil)
	req.RemoteAddr = "127.0.0.1:1"
	h.ServeHTTP(httptest.NewRecorder(), req)
	select {
	case <-posts:
		t.Fatal("automatic export")
	default:
	}
	spans, ok := observability.MountedOpsTrace(mux).Export()
	if !ok || len(spans) != 1 {
		t.Fatalf("export: %v %d", ok, len(spans))
	}
	select {
	case got := <-posts:
		if got != "POST /v1/traces" {
			t.Fatal(got)
		}
	case <-time.After(time.Second):
		t.Fatal("explicit export not received")
	}
}
