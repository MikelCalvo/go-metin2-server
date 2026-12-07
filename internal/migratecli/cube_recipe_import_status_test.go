package migratecli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/cubestore"
)

const cubeStatusValid = `{"migration_version":31,"migration_name":"cube_recipe_state","npc_count":1,"recipe_count":2,"material_count":3,"material_option_count":4,"npc_vnums":[100,200]}`

func TestCubeImportStatusValidAndMissing(t *testing.T) {
	_ = registerMigrateCLITestSQLDriver(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "result.json")
	run := func(path string) (int, string, string) {
		var out, err bytes.Buffer
		code := Run([]string{"import-export-status", "--kind", "cube-recipe-state", "--import-result", path}, nil, &out, &err)
		return code, out.String(), err.String()
	}
	code, out, errText := run(path)
	var missing importExportStatus
	if code != exitOK || errText != "" || json.Unmarshal([]byte(out), &missing) != nil || missing.Present || missing.Kind != "" || missing.Result != nil || missing.ImportResultSHA256 != "" {
		t.Fatalf("missing: %d %q %q", code, out, errText)
	}
	raw := []byte(cubeStatusValid + "\n")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	code, out, errText = run(path)
	var status struct {
		Format  string                                `json:"format"`
		Present bool                                  `json:"present"`
		Kind    string                                `json:"kind"`
		SHA     string                                `json:"import_result_sha256"`
		Result  cubestore.CubeRecipeStateImportResult `json:"result"`
	}
	sum := sha256.Sum256(raw)
	if code != exitOK || errText != "" || json.Unmarshal([]byte(out), &status) != nil || !status.Present || status.Format != importExportStatusFormat || status.Kind != "cube-recipe-state" || status.SHA != hex.EncodeToString(sum[:]) || status.Result.NPCCount != 1 || status.Result.RecipeCount != 2 || len(status.Result.NPCVnums) != 2 {
		t.Fatalf("valid: %d %q %q", code, out, errText)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(raw, after) {
		t.Fatalf("file modified: %v", err)
	}
	if events := currentMigrateCLITestDriver(t).eventsSnapshot(); len(events) != 0 {
		t.Fatalf("database accessed: %v", events)
	}
}

func TestCubeImportStatusRejectsInvalid(t *testing.T) {
	_ = registerMigrateCLITestSQLDriver(t)
	cases := map[string]string{
		"empty": "", "null": "null", "truncated": "{", "utf8": string([]byte{0xff}), "trailing": cubeStatusValid + ` {}`,
		"oversize":             strings.Repeat("x", maxImportExportResultBytes+1),
		"unknown secret":       strings.Replace(cubeStatusValid, `"npc_count":1`, `"secret-payload-DSN":1,"npc_count":1`, 1),
		"identity secret":      strings.Replace(cubeStatusValid, `cube_recipe_state`, `secret-payload-DSN`, 1),
		"version":              strings.Replace(cubeStatusValid, `"migration_version":31`, `"migration_version":30`, 1),
		"missing count":        strings.Replace(cubeStatusValid, `"recipe_count":2,`, ``, 1),
		"null count":           strings.Replace(cubeStatusValid, `"recipe_count":2`, `"recipe_count":null`, 1),
		"duplicate key":        strings.Replace(cubeStatusValid, `"npc_count":1`, `"npc_count":2,"npc_count":1`, 1),
		"negative npc":         strings.Replace(cubeStatusValid, `"npc_count":1`, `"npc_count":-1`, 1),
		"negative recipe":      strings.Replace(cubeStatusValid, `"recipe_count":2`, `"recipe_count":-1`, 1),
		"negative material":    strings.Replace(cubeStatusValid, `"material_count":3`, `"material_count":-1`, 1),
		"negative option":      strings.Replace(cubeStatusValid, `"material_option_count":4`, `"material_option_count":-1`, 1),
		"npc mismatch":         strings.Replace(cubeStatusValid, `"npc_count":1`, `"npc_count":3`, 1),
		"zero npc":             strings.Replace(cubeStatusValid, `[100,200]`, `[0,200]`, 1),
		"null npc entry":       strings.Replace(cubeStatusValid, `[100,200]`, `[null,200]`, 1),
		"overflow npc":         strings.Replace(cubeStatusValid, `[100,200]`, `[4294967296]`, 1),
		"bad type secret":      strings.Replace(cubeStatusValid, `"recipe_count":2`, `"recipe_count":"secret-payload-DSN"`, 1),
		"unknown case alias":   strings.Replace(cubeStatusValid, `"npc_count":1`, `"NPC_COUNT":1,"npc_count":1`, 1),
		"duplicate npc":        strings.Replace(cubeStatusValid, `[100,200]`, `[100,100]`, 1),
		"null npc":             strings.Replace(cubeStatusValid, `[100,200]`, `null`, 1),
		"recipe no npc":        strings.Replace(cubeStatusValid, `"npc_count":1`, `"npc_count":0`, 1),
		"materials no recipes": strings.Replace(cubeStatusValid, `"recipe_count":2`, `"recipe_count":0`, 1),
		"replaced":             strings.Replace(cubeStatusValid, `"npc_count":1`, `"replaced":true,"npc_count":1`, 1),
	}
	dir := t.TempDir()
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, name)
			if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			var out, stderr bytes.Buffer
			code := Run([]string{"import-export-status", "--kind", "cube-recipe-state", "--import-result", path}, nil, &out, &stderr)
			if code != exitError || out.Len() != 0 || strings.Contains(stderr.String(), "secret-payload-DSN") {
				t.Fatalf("code=%d out=%q stderr=%q", code, out.String(), stderr.String())
			}
		})
	}
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte(cubeStatusValid), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{link, dir} {
		var out, stderr bytes.Buffer
		code := Run([]string{"import-export-status", "--kind", "cube-recipe-state", "--import-result", path}, nil, &out, &stderr)
		if code != exitError || out.Len() != 0 {
			t.Fatalf("unsafe file %s: %d %q %q", path, code, out.String(), stderr.String())
		}
	}
	if events := currentMigrateCLITestDriver(t).eventsSnapshot(); len(events) != 0 {
		t.Fatalf("database accessed: %v", events)
	}
}
