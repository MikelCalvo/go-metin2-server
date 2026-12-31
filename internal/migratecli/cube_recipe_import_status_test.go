package migratecli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCubeStatusRecovery(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "result")
	valid := `{"migration_version":31,"migration_name":"cube_recipe_state","npc_count":1,"recipe_count":1,"material_count":1,"material_option_count":2,"npc_vnums":[20022]}`
	run := func(kind, name string) (int, string, string) {
		t.Helper()
		var out, stderr bytes.Buffer
		code := Run([]string{"import-export-status", "--kind", kind, "--import-result", name}, nil, &out, &stderr)
		return code, out.String(), stderr.String()
	}
	if code, out, _ := run("cube-recipe-state", path); code != 0 || !strings.Contains(out, `"present": false`) {
		t.Errorf("missing: %d %q", code, out)
	}
	if err := os.WriteFile(path, []byte(valid), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, errout := run("cube-recipe-state", path)
	var status importExportStatus
	if code != 0 || json.Unmarshal([]byte(out), &status) != nil || !status.Present || status.ImportResultSHA256 != sha256Hex([]byte(valid)) {
		t.Errorf("valid: %d %q %q", code, out, errout)
	}
	cases := map[string]string{
		"identity":            strings.Replace(valid, "cube_recipe_state", "secret-payload", 1),
		"negative":            strings.Replace(valid, `"recipe_count":1`, `"recipe_count":-1`, 1),
		"npc mismatch":        strings.Replace(valid, `"npc_count":1`, `"npc_count":2`, 1),
		"zero npc":            strings.Replace(valid, "20022", "0", 1),
		"duplicate npc":       strings.Replace(valid, "[20022]", "[20022,20022]", 1),
		"unsorted npc":        strings.Replace(valid, "[20022]", "[20023,20022]", 1),
		"orphan recipe":       strings.Replace(valid, `"npc_count":1`, `"npc_count":0`, 1),
		"orphan materials":    strings.Replace(valid, `"recipe_count":1`, `"recipe_count":0`, 1),
		"option missing base": strings.Replace(valid, `"material_count":1`, `"material_count":0`, 1),
		"single option":       strings.Replace(valid, `"material_option_count":2`, `"material_option_count":1`, 1),
		"no extra option":     strings.Replace(valid, `"material_count":1`, `"material_count":2`, 1),
		"missing count":       strings.Replace(valid, `"material_count":1,`, "", 1),
		"null count":          strings.Replace(valid, `"material_count":1`, `"material_count":null`, 1),
		"duplicate field":     strings.Replace(valid, "}", `,"recipe_count":1}`, 1),
		"replace":             strings.Replace(valid, "}", `,"replaced":true}`, 1),
		"unknown":             strings.Replace(valid, "}", `,"secret-payload":123}`, 1),
		"trailing":            valid + "{}", "invalid UTF8": valid + string([]byte{0xff}), "oversize": strings.Repeat(" ", maxImportExportResultBytes+1),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			code, out, errout := run("cube-recipe-state", path)
			if code != exitError || out != "" || strings.Contains(errout, "secret-payload") {
				t.Errorf("invalid: %d %q %q", code, out, errout)
			}
		})
	}
	scope := `{"migration_version":31,"migration_name":"cube_recipe_state","npc_count":0,"recipe_count":0,"material_count":0,"material_option_count":0,"npc_vnums":[20022]}`
	if err := os.WriteFile(path, []byte(scope), 0600); err != nil {
		t.Fatal(err)
	}
	if code, out, stderr := run("cube-recipe-state", path); code != 0 || !strings.Contains(out, `"present": true`) {
		t.Errorf("scope only: %d %q %q", code, out, stderr)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{link, dir} {
		if code, out, _ := run("cube-recipe-state", name); code != exitError || out != "" {
			t.Errorf("unsafe file accepted %d %q", code, out)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := run("cube-recipe-state", link); code != exitError || out != "" {
		t.Errorf("dangling link accepted %d %q", code, out)
	}
	secret := "secret-dsn-password"
	sensitive := filepath.Join(dir, secret)
	if err := os.Mkdir(sensitive, 0700); err != nil {
		t.Fatal(err)
	}
	if code, out, stderr := run("account-character-roster", sensitive); code != exitError || out != "" || strings.Contains(stderr, secret) {
		t.Errorf("unsafe diagnostic %d %q %q", code, out, stderr)
	}
	realDir := filepath.Join(dir, "real")
	if err := os.Mkdir(realDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realDir, "result"), []byte(scope), 0600); err != nil {
		t.Fatal(err)
	}
	parentLink := filepath.Join(dir, "parent-link")
	if err := os.Symlink(realDir, parentLink); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"result", "missing"} {
		if code, out, stderr := run("cube-recipe-state", filepath.Join(parentLink, suffix)); code != exitError || out != "" {
			t.Errorf("intermediate symlink %s: %d %q %q", suffix, code, out, stderr)
		}
	}
}
