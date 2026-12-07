//go:build sqlite_harness

package migratecli

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	dbmigrations "github.com/MikelCalvo/go-metin2-server/db/migrations"
	"github.com/MikelCalvo/go-metin2-server/internal/cubestore"
	_ "modernc.org/sqlite"
)

func TestCubeImportSQLiteHarness(t *testing.T) {
	ctx := context.Background()
	dsn := "file:" + filepath.ToSlash(filepath.Join(t.TempDir(), "cube.sqlite")) + "?_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	export := cubeQuarantineFixture()
	raw, err := json.Marshal(export)
	if err != nil {
		t.Fatal(err)
	}
	args := cubeImportArgs("sqlite", dsn)
	run := func(raw []byte, want int) string {
		t.Helper()
		var out, stderr bytes.Buffer
		code := Run(args, bytes.NewReader(raw), &out, &stderr)
		if code != want || (want != exitOK && out.Len() != 0) {
			t.Fatalf("code=%d out=%q stderr=%q", code, out.String(), stderr.String())
		}
		for _, secret := range []string{dsn, "INSERT", "27001", "100", "101"} {
			if strings.Contains(out.String(), secret) || strings.Contains(stderr.String(), secret) {
				t.Fatalf("leaked %q, out=%q stderr=%q", secret, out.String(), stderr.String())
			}
		}
		return out.String()
	}
	run(raw, exitError) // missing 0031 ledger
	if _, err := dbmigrations.ApplyToVersion(ctx, db, nil, 31); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER reject_cube_material BEFORE INSERT ON cube_recipe_materials BEGIN SELECT RAISE(ABORT, 'sensitive SQL 27001'); END`); err != nil {
		t.Fatal(err)
	}
	run(raw, exitError)
	for _, table := range []string{"cube_recipe_npcs", "cube_recipes", "cube_recipe_materials", "cube_recipe_material_options"} {
		var count int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("rollback %s count=%d err=%v", table, count, err)
		}
	}
	if _, err := db.ExecContext(ctx, `DROP TRIGGER reject_cube_material`); err != nil {
		t.Fatal(err)
	}
	canonical, summary, err := cubestore.QuarantineCubeRecipeStateExport(export)
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := json.Marshal(cubestore.CubeRecipeStateQuarantineResult{Summary: summary, Export: canonical})
	if err != nil {
		t.Fatal(err)
	}
	output := run(wrapped, exitOK)
	var result cubestore.CubeRecipeStateImportResult
	if err := json.Unmarshal([]byte(output), &result); err != nil || result.NPCCount != 1 || result.RecipeCount != 1 || result.MaterialCount != 1 || result.MaterialOptionCount != 2 || result.Replaced {
		t.Fatalf("result=%s err=%v", output, err)
	}
	var reward, material int
	if err := db.QueryRowContext(ctx, `SELECT reward_vnum FROM cube_recipes WHERE npc_vnum=20022 AND position=0`).Scan(&reward); err != nil || reward != 27001 {
		t.Fatalf("reward=%d err=%v", reward, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT item_vnum FROM cube_recipe_material_options WHERE option_index=1`).Scan(&material); err != nil || material != 101 {
		t.Fatalf("material=%d err=%v", material, err)
	}
	run(raw, exitError) // no implicit replacement
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM cube_recipe_material_options`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("count=%d err=%v", count, err)
	}
}
