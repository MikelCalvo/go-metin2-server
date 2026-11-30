package buildinfo

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultBuildInfoIsSet(t *testing.T) {
	if Version == "" {
		t.Fatal("Version should not be empty")
	}

	if Commit == "" {
		t.Fatal("Commit should not be empty")
	}

	if BuildDate == "" {
		t.Fatal("BuildDate should not be empty")
	}
}

func TestWorkflowRunAttemptCurrentExactJSON(t *testing.T) {
	if WorkflowRunAttempt != "" {
		t.Fatalf("unstamped WorkflowRunAttempt = %q, want empty", WorkflowRunAttempt)
	}
	t.Setenv("GITHUB_RUN_ATTEMPT", "runtime-must-not-be-used")
	originalVersion, originalCommit, originalDate := Version, Commit, BuildDate
	originalID, originalAttempt := WorkflowRunID, WorkflowRunAttempt
	t.Cleanup(func() {
		Version, Commit, BuildDate = originalVersion, originalCommit, originalDate
		WorkflowRunID, WorkflowRunAttempt = originalID, originalAttempt
	})
	Version, Commit, BuildDate, WorkflowRunID = "v0.1.0-test", "abc1234", "2026-08-19T12:00:00Z", "9876543210"
	for _, attempt := range []string{"", "2"} {
		WorkflowRunAttempt = attempt
		raw, err := json.Marshal(Current())
		if err != nil {
			t.Fatal(err)
		}
		want := `{"version":"v0.1.0-test","commit":"abc1234","build_date":"2026-08-19T12:00:00Z","workflow_run_id":"9876543210","workflow_run_attempt":"` + attempt + `"}`
		if string(raw) != want {
			t.Fatalf("JSON = %s, want %s", raw, want)
		}
	}
}

func TestCurrentReturnsPackageIdentity(t *testing.T) {
	originalVersion := Version
	originalCommit := Commit
	originalBuildDate := BuildDate
	originalWorkflowRunID := WorkflowRunID
	t.Cleanup(func() {
		Version = originalVersion
		Commit = originalCommit
		BuildDate = originalBuildDate
		WorkflowRunID = originalWorkflowRunID
	})

	Version = "v0.1.0-test"
	Commit = "abc1234"
	BuildDate = "2026-08-19T12:00:00Z"
	WorkflowRunID = "9876543210"

	got := Current()
	if got.Version != Version || got.Commit != Commit || got.BuildDate != BuildDate || got.WorkflowRunID != WorkflowRunID {
		t.Fatalf("unexpected snapshot %#v", got)
	}
}

func TestMakeWorkflowRunStampReachesCLIAndLoopbackBuildInfo(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	tmp, err := os.MkdirTemp(root, ".run-stamp-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	helper := filepath.Join(tmp, "main.go")
	const source = `package main
import ("fmt"; "net/http/httptest"; "github.com/MikelCalvo/go-metin2-server/internal/ops")
func main() { r := httptest.NewRequest("GET", "/local/build-info", nil); r.RemoteAddr = "127.0.0.1:1234"; w := httptest.NewRecorder(); ops.NewPprofMux("gamed").ServeHTTP(w, r); fmt.Print(w.Body.String()) }
`
	if err := os.WriteFile(helper, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, id, attempt string }{
		{"stamped", "9876543210", "02-explicit"},
		{"missing", "", ""},
		{"id-without-attempt", "9876543210", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := make([]string, 0, len(os.Environ()))
			for _, entry := range os.Environ() {
				if !strings.HasPrefix(entry, "GITHUB_RUN_ID=") && !strings.HasPrefix(entry, "GITHUB_RUN_ATTEMPT=") {
					env = append(env, entry)
				}
			}
			if tc.id != "" {
				env = append(env, "GITHUB_RUN_ID="+tc.id)
			}
			if tc.attempt != "" {
				env = append(env, "GITHUB_RUN_ATTEMPT="+tc.attempt)
			}
			makeCmd := exec.Command("make", "-n", "build-metin2-migrate", "VERSION=v-test", "COMMIT=abc123", "BUILD_DATE=2026-01-01T00:00:00Z")
			makeCmd.Dir, makeCmd.Env = root, env
			out, err := makeCmd.CombinedOutput()
			if err != nil {
				t.Fatalf("make: %v: %s", err, out)
			}
			var build string
			for _, line := range strings.Split(string(out), "\n") {
				if strings.Contains(line, "go build ") {
					build = line
				}
			}
			if !strings.Contains(build, "-o bin/metin2-migrate") {
				t.Fatalf("unexpected make output: %s", out)
			}
			bin := filepath.Join(tmp, "migrate")
			build = strings.Replace(build, "-o bin/metin2-migrate", "-o "+bin, 1)
			cmd := exec.Command("/bin/sh", "-c", build)
			cmd.Dir, cmd.Env = root, env
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("build: %v: %s", err, out)
			}
			runtimeEnv := append(append([]string{}, env...), "GITHUB_RUN_ID=runtime-must-not-be-used", "GITHUB_RUN_ATTEMPT=runtime-must-not-be-used")
			check := func(cmd *exec.Cmd) {
				t.Helper()
				cmd.Dir, cmd.Env = root, runtimeEnv
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%v: %v: %s", cmd.Args, err, out)
				}
				var result map[string]any
				if err := json.Unmarshal(out, &result); err != nil {
					t.Fatalf("JSON %q: %v", out, err)
				}
				for key, want := range map[string]string{"version": "v-test", "commit": "abc123", "build_date": "2026-01-01T00:00:00Z", "workflow_run_id": tc.id, "workflow_run_attempt": tc.attempt} {
					if result[key] != want {
						t.Fatalf("%s = %#v, want %q", key, result[key], want)
					}
				}
			}
			check(exec.Command(bin, "version"))
			check(exec.Command(bin, "--version"))
			parts := strings.SplitN(build, "\"", 3)
			if len(parts) != 3 {
				t.Fatalf("cannot extract ldflags: %s", build)
			}
			check(exec.Command("go", "run", "-ldflags", parts[1], helper))
		})
	}
}

func TestSnapshotJSONCarriesWorkflowRunIDAndKeepsMissingValueEmpty(t *testing.T) {
	for _, tc := range []struct {
		name          string
		workflowRunID string
	}{
		{name: "stamped", workflowRunID: "9876543210"},
		{name: "missing", workflowRunID: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(Snapshot{
				Version:       "v0.1.0-test",
				Commit:        "abc1234",
				BuildDate:     "2026-08-19T12:00:00Z",
				WorkflowRunID: tc.workflowRunID,
			})
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}

			var decoded map[string]any
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Fatalf("Unmarshal: %v", err)
			}
			got, ok := decoded["workflow_run_id"]
			if !ok {
				t.Fatalf("workflow_run_id missing from %s", raw)
			}
			if got != tc.workflowRunID {
				t.Fatalf("workflow_run_id = %#v, want %q", got, tc.workflowRunID)
			}
		})
	}
}
