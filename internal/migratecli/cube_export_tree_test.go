package migratecli

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestCubeExportTreeInspection(t *testing.T) {
	tree := t.TempDir()
	run := func(flags ...string) (int, string, string) {
		t.Helper()
		var out, err bytes.Buffer
		args := append([]string{"export-tree-status", "--export-tree", tree}, flags...)
		code := Run(args, nil, &out, &err)
		return code, out.String(), err.String()
	}
	code, out, errout := run()
	if code != 0 {
		t.Fatalf("empty: %d %s", code, errout)
	}
	var snapshot map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &snapshot); err != nil {
		t.Fatal(err)
	}
	var child map[string]json.RawMessage
	if err := json.Unmarshal(snapshot["cube_recipe_state"], &child); err != nil {
		t.Fatalf("missing cube status: %s (%v)", out, err)
	}
	if code, _, _ := run("--require-cube-quarantine-complete"); code != exitError {
		t.Fatal("absent cube quarantine gate must fail")
	}
	if code, _, _ := run("--require-cube-import-result-artifacts-complete"); code != exitError {
		t.Fatal("absent cube import gate must fail")
	}
}
