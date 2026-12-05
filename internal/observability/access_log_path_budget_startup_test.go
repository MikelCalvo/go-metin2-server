package observability

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestStartupPathBudgetsSelectionAndEmission(t *testing.T) {
	t.Setenv("METIN2_ACCESS_LOG_PATH_BUDGETS", "/local/a=1s,/local/b=2s")
	t.Setenv("METIN2_AUTHD_ACCESS_LOG_PATH_BUDGETS", "/local/a=3s,/local/b=4s")
	t.Setenv("METIN2_GAMED_ACCESS_LOG_PATH_BUDGETS", "")
	SetAccessLogSampler(nil)
	t.Cleanup(func() { SetAccessLogSampler(nil); SetAccessLogPathBudgets(nil) })
	start := time.Unix(100, 0)
	for _, tc := range []struct {
		service string
		gap     time.Duration
	}{{"authd", 3 * time.Second}, {"gamed", 0}} {
		if err := ConfigureStartupAccessLogPathBudgets(tc.service); err != nil {
			t.Fatal(err)
		}
		if ok, _ := accessLogPathDecision("/local/a", start); !ok {
			t.Fatal("first denied")
		}
		if ok, _ := accessLogPathDecision("/local/a", start.Add(time.Second)); ok != (tc.gap == 0) {
			t.Fatalf("%s wrong override", tc.service)
		}
	}
	// Gamed's own nonblank override wins as well, at the exact boundary.
	t.Setenv("METIN2_GAMED_ACCESS_LOG_PATH_BUDGETS", "/local/a=5s,/local/b=6s")
	if err := ConfigureStartupAccessLogPathBudgets("gamed"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := accessLogPathDecision("/local/a", start); !ok {
		t.Fatal("first gamed emission denied")
	}
	if ok, _ := accessLogPathDecision("/local/a", start.Add(5*time.Second-time.Nanosecond)); ok {
		t.Fatal("gamed override emitted early")
	}
	if ok, _ := accessLogPathDecision("/local/a", start.Add(5*time.Second)); !ok {
		t.Fatal("gamed override boundary denied")
	}
	if err := os.Unsetenv("METIN2_GAMED_ACCESS_LOG_PATH_BUDGETS"); err != nil {
		t.Fatal(err)
	}
	if err := ConfigureStartupAccessLogPathBudgets("gamed"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path string
		gap  time.Duration
	}{{"/local/a", time.Second}, {"/local/b", 2 * time.Second}} {
		if ok, _ := accessLogPathDecision(tc.path, start); !ok {
			t.Fatal("first denied")
		}
		if ok, _ := accessLogPathDecision(tc.path, start.Add(tc.gap-time.Nanosecond)); ok {
			t.Fatal("early emission")
		}
		if ok, _ := accessLogPathDecision(tc.path, start.Add(tc.gap)); !ok {
			t.Fatal("boundary denied")
		}
	}
	// Global and path gates both apply and a rejection consumes neither other gate.
	SetAccessLogSampler(&AccessLogSampler{Every: time.Second})
	if err := ConfigureStartupAccessLogPathBudgets("gamed"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := accessLogPathDecision("/local/b", start); !ok {
		t.Fatal("first denied")
	}
	if ok, _ := accessLogPathDecision("/local/a", start.Add(time.Millisecond)); ok {
		t.Fatal("global bypassed")
	}
	if ok, _ := accessLogPathDecision("/local/b", start.Add(time.Second)); ok {
		t.Fatal("path bypassed")
	}
	if ok, _ := accessLogPathDecision("/local/a", start.Add(time.Second)); !ok {
		t.Fatal("rejection consumed another budget")
	}
}

func TestStartupPathBudgetsDefaultAndHTTP(t *testing.T) {
	t.Setenv("METIN2_ACCESS_LOG_PATH_BUDGETS", "")
	t.Setenv("METIN2_AUTHD_ACCESS_LOG_PATH_BUDGETS", "")
	SetAccessLogSampler(nil)
	t.Cleanup(func() { SetAccessLogSampler(nil); SetAccessLogPathBudgets(nil) })
	SetAccessLogPathBudgets(map[string]time.Duration{"/local/a": time.Hour})
	if err := ConfigureStartupAccessLogPathBudgets("authd"); err != nil {
		t.Fatal(err)
	}
	start := time.Unix(100, 0)
	for range 2 {
		if ok, _ := accessLogPathDecision("/local/a", start); !ok {
			t.Fatal("blank did not clear")
		}
	}
	if err := os.Unsetenv("METIN2_ACCESS_LOG_PATH_BUDGETS"); err != nil {
		t.Fatal(err)
	}
	if err := os.Unsetenv("METIN2_AUTHD_ACCESS_LOG_PATH_BUDGETS"); err != nil {
		t.Fatal(err)
	}
	if err := ConfigureStartupAccessLogPathBudgets("authd"); err != nil {
		t.Fatal(err)
	}
	if len(accessLogPathBudgets) != 0 {
		t.Fatal("unset enabled budgets")
	}
	t.Setenv("METIN2_AUTHD_ACCESS_LOG_PATH_BUDGETS", "/local/a=1h,/local/b=1h")
	if err := ConfigureStartupAccessLogPathBudgets("authd"); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	calls := 0
	handler := WrapOpsAccessLog(NewServiceLogger("authd", &out), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(http.StatusNoContent) }))
	for _, path := range []string{"/local/a", "/local/a", "/local/b", "/local/b", "/local/c"} {
		req := httptest.NewRequest("POST", path+"?token=hidden", strings.NewReader("hidden-body"))
		handler.ServeHTTP(httptest.NewRecorder(), req)
	}
	if calls != 5 || len(accessLogLines(t, out.Bytes())) != 3 || strings.Contains(out.String(), "hidden") || strings.Contains(out.String(), "token=") {
		t.Fatalf("unexpected calls or access lines: %d %s", calls, out.String())
	}
}

func TestStartupPathBudgetsRejectsAtomically(t *testing.T) {
	t.Setenv("METIN2_AUTHD_ACCESS_LOG_PATH_BUDGETS", "")
	t.Cleanup(func() { SetAccessLogPathBudgets(nil); SetAccessLogSampler(nil) })
	tooMany := make([]string, 33)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("/local/p%d=1s", i)
	}
	for _, raw := range []string{"/local/a=0", "/local/a=-1s", "/local/a=1", "/local/a=999999999999999999h", "/local/a=1s,", ",/local/a=1s", "/local/a=1s,/local/a=2s", "/local/a=1s,/local/b=secret", "/local/a?token=secret=1s", "/local/a#secret=1s", "/local/a/../b=1s", "/local/a/b=1s", "/local/a%2fb=1s", "/healthz=1s", "/local/a=1s=secret", strings.Join(tooMany, ","), strings.Repeat("x", 4097)} {
		SetAccessLogPathBudgets(map[string]time.Duration{"/local/previous": time.Hour})
		t.Setenv("METIN2_AUTHD_ACCESS_LOG_PATH_BUDGETS", raw)
		err := ConfigureStartupAccessLogPathBudgets("authd")
		if err == nil || err.Error() != "access log path budgets refused" || strings.Contains(err.Error(), "secret") {
			t.Fatalf("unsafe refusal: %v", err)
		}
		if len(accessLogPathBudgets) != 1 || accessLogPathBudgets["/local/previous"].every != time.Hour {
			t.Fatal("invalid config mutated budgets")
		}
	}
}
