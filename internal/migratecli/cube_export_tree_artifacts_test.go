package migratecli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCubeExportTreeArtifacts(t *testing.T) {
	registerMigrateCLITestSQLDriver(t)
	driver := currentMigrateCLITestDriver(t)
	tree := t.TempDir()
	mustMaterializeEmptyExportTreeStatusFixtures(t, tree)
	dir := filepath.Join(tree, "cube-recipe-state")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(name string, raw []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	quarantine, err := json.Marshal(cubeQuarantineFixture())
	if err != nil {
		t.Fatal(err)
	}
	result := []byte(`{"migration_version":31,"migration_name":"cube_recipe_state","npc_count":1,"recipe_count":1,"material_count":1,"material_option_count":2,"npc_vnums":[20022]}`)
	status := []byte(`{"format":"go-metin2-import-export-status-v1","present":true,"kind":"cube-recipe-state","import_result_sha256":"` + sha256Hex(result) + `"}`)
	write("quarantine.json", quarantine)
	write("import-result.json", result)
	write("import-result-status.json", status)
	run := func(flags ...string) (int, string, string) {
		t.Helper()
		var out, stderr bytes.Buffer
		code := Run(append([]string{"export-tree-status", "--export-tree", tree}, flags...), nil, &out, &stderr)
		return code, out.String(), stderr.String()
	}
	code, out, stderr := run("--require-quarantine-complete", "--require-cube-quarantine-complete", "--require-cube-import-result-artifacts-complete")
	if code != 0 {
		t.Fatalf("valid: %d %s", code, stderr)
	}
	var got exportTreeStatus
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if !got.QuarantineComplete || got.KindCount != 10 || got.CubeRecipeState == nil || !got.CubeRecipeState.Quarantine.Present || !got.CubeRecipeState.ImportResult.Present || !got.CubeRecipeState.ImportResultStatus.Present || got.CubeRecipeState.ImportResultOutcome == nil || got.CubeRecipeState.ImportResultOutcome.RowCount != 1 {
		t.Fatalf("bad status: %s", out)
	}
	if strings.Contains(out, "27001") || strings.Contains(out, "material_options") {
		t.Fatalf("recipe payload leaked: %s", out)
	}
	snapshot := filepath.Join(tree, "snapshot.json")
	if err := os.WriteFile(snapshot, []byte(out), 0600); err != nil {
		t.Fatal(err)
	}
	var snapOut, snapErr bytes.Buffer
	if c := Run([]string{"export-tree-status-status", "--export-tree-status", snapshot, "--require-cube-import-result-artifacts-complete"}, nil, &snapOut, &snapErr); c != 0 {
		t.Fatalf("snapshot: %d %s", c, snapErr.String())
	}
	legacy := got
	legacy.CubeRecipeState = nil
	if err := validateRetainedExportTreeStatus(legacy); err != nil {
		t.Fatalf("legacy snapshot: %v", err)
	}
	if err := enforceExportTreeStatusRequireGates(legacy, exportTreeStatusRequireGates{CubeQuarantine: true}); err == nil {
		t.Fatal("legacy snapshot passed cube gate")
	}
	bad := *got.CubeRecipeState
	bad.Quarantine.SHA256 = "bad"
	got.CubeRecipeState = &bad
	if err := validateRetainedExportTreeStatus(got); err == nil {
		t.Fatal("invalid retained cube metadata accepted")
	}
	cases := []struct {
		name, file string
		raw        []byte
	}{
		{"malformed quarantine", "quarantine.json", []byte("{")},
		{"identity quarantine", "quarantine.json", []byte(strings.Replace(string(quarantine), "cube_recipe_state", "bad", 1))},
		{"malformed result", "import-result.json", []byte("{")},
		{"identity result", "import-result.json", []byte(strings.Replace(string(result), "cube_recipe_state", "bad", 1))},
		{"identity status", "import-result-status.json", []byte(strings.Replace(string(status), "cube-recipe-state", "bad", 1))},
		{"checksum status", "import-result-status.json", []byte(strings.Replace(string(status), sha256Hex(result), strings.Repeat("0", 64), 1))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			write(tc.file, tc.raw)
			code, out, _ := run()
			if code != exitError || out != "" {
				t.Fatalf("accepted invalid %d %s", code, out)
			}
			switch tc.file {
			case "quarantine.json":
				write(tc.file, quarantine)
			case "import-result.json":
				write(tc.file, result)
			default:
				write(tc.file, status)
			}
		})
	}
	for _, name := range []string{"quarantine.json", "import-result.json", "import-result-status.json"} {
		t.Run("symlink "+name, func(t *testing.T) {
			if err := os.Remove(filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(tree, "missing"), filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
			if code, out, _ := run(); code != exitError || out != "" {
				t.Fatalf("accepted symlink: %d %s", code, out)
			}
			if err := os.Remove(filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
			switch name {
			case "quarantine.json":
				write(name, quarantine)
			case "import-result.json":
				write(name, result)
			default:
				write(name, status)
			}
		})
	}
	if err := os.Rename(dir, dir+"-real"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir+"-real", dir); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := run(); code != exitError || out != "" {
		t.Fatalf("accepted symlink child: %d %s", code, out)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := run("--require-quarantine-complete"); code != 0 {
		t.Fatal("legacy gate changed when cube absent")
	}
	if code, _, _ := run("--require-cube-quarantine-complete"); code != exitError {
		t.Fatal("missing cube passed gate")
	}
	if events := driver.eventsSnapshot(); len(events) != 0 {
		t.Fatalf("opened database: %v", events)
	}
}
