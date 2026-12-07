package migratecli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	dbmigrations "github.com/MikelCalvo/go-metin2-server/db/migrations"
	"github.com/MikelCalvo/go-metin2-server/internal/cubestore"
)

func cubeImportArgs(driver, dsn string) []string {
	return []string{"import-export", "--kind", "cube-recipe-state", "--export", "-", "--driver", driver, "--dsn", dsn, "--i-confirm-sql-import"}
}

func TestCubeImportRejectsInvalidBeforeDatabase(t *testing.T) {
	driver := registerMigrateCLITestSQLDriver(t)
	fixture := cubeQuarantineFixture()
	raw, _ := json.Marshal(fixture)
	sparse := fixture
	sparse.Recipes = append([]cubestore.CubeRecipeRow(nil), fixture.Recipes...)
	sparse.Recipes[0].Position = 3
	sparse.Materials = append([]cubestore.CubeRecipeMaterialRow(nil), fixture.Materials...)
	sparse.Materials[0].RecipePosition = 3
	sparse.MaterialOptions = append([]cubestore.CubeRecipeMaterialOptionRow(nil), fixture.MaterialOptions...)
	for i := range sparse.MaterialOptions {
		sparse.MaterialOptions[i].RecipePosition = 3
	}
	sparseRaw, _ := json.Marshal(sparse)
	cases := map[string]string{
		"malformed": `{`, "empty": `null`, "invalid-utf8": string([]byte{0xff}),
		"oversize": strings.Repeat("x", maxExportQuarantineBytes+1),
		"sparse":   string(sparseRaw), "missing collections": `{"migration_version":31,"migration_name":"cube_recipe_state"}`,
		"unknown-secret": strings.Replace(string(raw), `"migration_version":31`, `"secret-do-not-log":1,"migration_version":31`, 1),
		"trailing":       string(raw) + ` {}`,
	}
	for name, payload := range cases {
		t.Run(name, func(t *testing.T) {
			var out, stderr bytes.Buffer
			code := Run(cubeImportArgs(driver, "secret-dsn"), strings.NewReader(payload), &out, &stderr)
			if code != exitError || out.Len() != 0 || strings.Contains(stderr.String(), "secret-do-not-log") || strings.Contains(stderr.String(), "secret-dsn") {
				t.Fatalf("code=%d out=%q stderr=%q", code, out.String(), stderr.String())
			}
		})
	}
	if events := currentMigrateCLITestDriver(t).eventsSnapshot(); len(events) != 0 {
		t.Fatalf("database accessed: %v", events)
	}
}

func TestCubeImportPreflightAndInputSafety(t *testing.T) {
	raw, _ := json.Marshal(cubeQuarantineFixture())
	driver := registerMigrateCLITestSQLDriver(t)
	for _, tc := range []struct {
		name string
		args []string
		want string
		code int
	}{
		{"driver", cubeImportArgs("not_linked_cube_test", "secret-dsn"), "database driver is unavailable", exitError},
		{"replace", append(cubeImportArgs(driver, "secret-dsn"), "--i-confirm-scoped-replace"), "--i-confirm-scoped-replace", exitUsage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, stderr bytes.Buffer
			code := Run(tc.args, bytes.NewReader(raw), &out, &stderr)
			if code != tc.code || out.Len() != 0 || !strings.Contains(stderr.String(), tc.want) || strings.Contains(stderr.String(), "secret-dsn") {
				t.Fatalf("code=%d out=%q stderr=%q", code, out.String(), stderr.String())
			}
		})
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "export.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	args := cubeImportArgs(driver, "secret-dsn")
	args[4] = link
	var out, stderr bytes.Buffer
	if code := Run(args, nil, &out, &stderr); code != exitError || out.Len() != 0 || !strings.Contains(stderr.String(), "symlink") {
		t.Fatalf("code=%d out=%q stderr=%q", code, out.String(), stderr.String())
	}
	if events := currentMigrateCLITestDriver(t).eventsSnapshot(); len(events) != 0 {
		t.Fatalf("database accessed: %v", events)
	}
}

func TestCubeImportEmptyMetadata(t *testing.T) {
	driverName := registerMigrateCLITestSQLDriver(t)
	catalog, err := dbmigrations.Catalog()
	if err != nil {
		t.Fatal(err)
	}
	driver := currentMigrateCLITestDriver(t)
	for _, m := range catalog {
		if m.Version == 31 {
			driver.setLedger([]dbmigrations.LedgerEntry{{Version: m.Version, Name: m.Name, UpSHA256: m.UpSHA256}})
		}
	}
	raw := `{"migration_version":31,"migration_name":"cube_recipe_state","npcs":[],"recipes":[],"materials":[],"material_options":[]}`
	var out, stderr bytes.Buffer
	if code := Run(cubeImportArgs(driverName, "secret-dsn"), strings.NewReader(raw), &out, &stderr); code != exitOK || stderr.Len() != 0 {
		t.Fatalf("code=%d out=%q stderr=%q", code, out.String(), stderr.String())
	}
	var result cubestore.CubeRecipeStateImportResult
	if err := json.Unmarshal(out.Bytes(), &result); err != nil || result.MigrationVersion != 31 || result.NPCCount != 0 || result.Replaced {
		t.Fatalf("bad result %s err=%v", out.String(), err)
	}
	// Inspect exactly the retained CLI output, not a hand-crafted result.
	path := filepath.Join(t.TempDir(), "import-result.json")
	if err := os.WriteFile(path, out.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	var statusOut, statusErr bytes.Buffer
	if code := Run([]string{"import-export-status", "--kind", "cube-recipe-state", "--import-result", path}, nil, &statusOut, &statusErr); code != exitOK || statusErr.Len() != 0 {
		t.Fatalf("status code=%d out=%q stderr=%q", code, statusOut.String(), statusErr.String())
	}
	var status importExportStatus
	if err := json.Unmarshal(statusOut.Bytes(), &status); err != nil || !status.Present || status.ImportResultSHA256 != sha256Hex(out.Bytes()) {
		t.Fatalf("invalid retained status: %s err=%v", statusOut.String(), err)
	}
	for _, forbidden := range []string{"secret-dsn", "recipes", "materials", "INSERT", "replaced"} {
		if strings.Contains(out.String(), forbidden) {
			t.Fatalf("output includes %q: %s", forbidden, out.String())
		}
	}
}
