package migratecli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCubeImportStatusOffline(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "result.json")
	valid := `{"migration_version":31,"migration_name":"cube_recipe_state","npc_count":1,"recipe_count":1,"material_count":1,"material_option_count":2,"npc_vnums":[20022]}`
	run := func(path string) (int, string, string) {
		t.Helper()
		var out, err bytes.Buffer
		code := Run([]string{"import-export-status", "--kind", "cube-recipe-state", "--import-result", path}, nil, &out, &err)
		return code, out.String(), err.String()
	}
	code, out, errout := run(path)
	if code != 0 || !strings.Contains(out, `"present": false`) {
		t.Fatalf("missing: code=%d out=%q err=%q", code, out, errout)
	}
	if err := os.WriteFile(path, []byte(valid), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, errout = run(path)
	var status importExportStatus
	if code != 0 || json.Unmarshal([]byte(out), &status) != nil || !status.Present || status.Kind != "cube-recipe-state" || status.ImportResultSHA256 != sha256Hex([]byte(valid)) {
		t.Fatalf("valid: code=%d out=%q err=%q", code, out, errout)
	}
	scopeOnly := `{"migration_version":31,"migration_name":"cube_recipe_state","npc_count":0,"recipe_count":0,"material_count":0,"material_option_count":0,"npc_vnums":[20022]}`
	if err := os.WriteFile(path, []byte(scopeOnly), 0600); err != nil {
		t.Fatal(err)
	}
	if code, out, errout := run(path); code != 0 || !strings.Contains(out, `"present": true`) {
		t.Fatalf("declared scope: code=%d out=%q err=%q", code, out, errout)
	}
	cases := map[string]string{
		"identity":             strings.Replace(valid, `"cube_recipe_state"`, `"secret-payload"`, 1),
		"negative":             strings.Replace(valid, `"recipe_count":1`, `"recipe_count":-1`, 1),
		"npc mismatch":         strings.Replace(valid, `"npc_count":1`, `"npc_count":2`, 1),
		"zero npc":             strings.Replace(valid, `20022`, `0`, 1),
		"duplicate npc":        strings.Replace(valid, `[20022]`, `[20022,20022]`, 1),
		"unsorted npc":         strings.Replace(valid, `[20022]`, `[20023,20022]`, 1),
		"missing parent":       strings.Replace(valid, `"npc_count":1`, `"npc_count":0`, 1),
		"orphan materials":     strings.Replace(valid, `"recipe_count":1`, `"recipe_count":0`, 1),
		"option missing base":  strings.Replace(valid, `"material_count":1`, `"material_count":0`, 1),
		"single option":        strings.Replace(valid, `"material_option_count":2`, `"material_option_count":1`, 1),
		"no extra alternative": strings.Replace(valid, `"material_count":1`, `"material_count":2`, 1),
		"missing count":        strings.Replace(valid, `"material_count":1,`, ``, 1),
		"null count":           strings.Replace(valid, `"material_count":1`, `"material_count":null`, 1),
		"duplicate field":      strings.Replace(valid, `}`, `,"recipe_count":1}`, 1),
		"replace":              strings.Replace(valid, `}`, `,"replaced":true}`, 1),
		"unknown":              strings.Replace(valid, `}`, `,"secret-payload":123}`, 1),
		"malformed":            valid + `{}`,
		"utf8":                 valid + string([]byte{0xff}),
		"oversize":             strings.Repeat(" ", maxImportExportResultBytes+1),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			code, out, errout := run(path)
			if code != exitError || out != "" || strings.Contains(errout, "secret-payload") {
				t.Fatalf("code=%d out=%q err=%q", code, out, errout)
			}
		})
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	code, out, errout = run(link)
	if code != exitError || out != "" {
		t.Fatalf("symlink: code=%d out=%q err=%q", code, out, errout)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	code, out, errout = run(link)
	if code != exitError || out != "" {
		t.Fatalf("dangling symlink: code=%d out=%q err=%q", code, out, errout)
	}
	code, out, errout = run(dir)
	if code != exitError || out != "" {
		t.Fatalf("directory: code=%d out=%q err=%q", code, out, errout)
	}
}
