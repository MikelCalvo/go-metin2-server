//go:build sqlite_harness

package migratecli

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	dbmigrations "github.com/MikelCalvo/go-metin2-server/db/migrations"
	"github.com/MikelCalvo/go-metin2-server/internal/cubestore"
	_ "modernc.org/sqlite"
)

func TestCubeScopedReplaceSQLite(t *testing.T) {
	ctx := context.Background()
	dsn := "file:" + filepath.ToSlash(filepath.Join(t.TempDir(), "scope.sqlite")) + "?_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	raw, err := json.Marshal(cubeQuarantineFixture())
	if err != nil {
		t.Fatal(err)
	}
	other := []byte(strings.ReplaceAll(string(raw), "20022", "20084"))
	run := func(data []byte, replace bool, want int) string {
		t.Helper()
		args := cubeImportArgs("sqlite", dsn)
		if replace {
			args = append(args, "--i-confirm-scoped-replace")
		}
		var out, stderr bytes.Buffer
		code := Run(args, bytes.NewReader(data), &out, &stderr)
		if code != want || (want != exitOK && out.Len() != 0) || (want == exitOK && stderr.Len() != 0) {
			t.Fatalf("code=%d out=%q stderr=%q", code, out.String(), stderr.String())
		}
		for _, secret := range []string{dsn, "INSERT", "DELETE", "27001", "27002", "item_vnum", "reward_vnum", "sensitive"} {
			if strings.Contains(out.String(), secret) || strings.Contains(stderr.String(), secret) {
				t.Fatalf("leaked %q: out=%q stderr=%q", secret, out.String(), stderr.String())
			}
		}
		return out.String()
	}
	run(raw, true, exitError) // ledger is required even in replace mode
	if _, err := dbmigrations.ApplyToVersion(ctx, db, nil, 31); err != nil {
		t.Fatal(err)
	}
	run(raw, false, exitOK)
	run(other, false, exitOK)
	// Capture every child value, not just counts, so rollback and preservation are observable.
	snapshot := func(npc int) []string {
		t.Helper()
		var result []string
		for _, table := range []string{"cube_recipe_npcs", "cube_recipes", "cube_recipe_materials", "cube_recipe_material_options"} {
			rows, err := db.QueryContext(ctx, "SELECT * FROM "+table+" WHERE npc_vnum = ?", npc)
			if err != nil {
				t.Fatal(err)
			}
			cols, err := rows.Columns()
			if err != nil {
				t.Fatal(err)
			}
			for rows.Next() {
				vals := make([]any, len(cols))
				ptrs := make([]any, len(cols))
				for i := range vals {
					ptrs[i] = &vals[i]
				}
				if err := rows.Scan(ptrs...); err != nil {
					t.Fatal(err)
				}
				result = append(result, fmt.Sprint(table, vals))
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			rows.Close()
		}
		sort.Strings(result)
		return result
	}
	before := snapshot(20022)
	untouched := snapshot(20084)
	replacement := []byte(strings.ReplaceAll(string(raw), "27001", "27002"))
	run(replacement, false, exitError) // duplicate insert cannot merge
	if !reflect.DeepEqual(before, snapshot(20022)) {
		t.Fatal("duplicate altered existing rows")
	}
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER reject_replace BEFORE INSERT ON cube_recipe_materials BEGIN SELECT RAISE(ABORT, 'sensitive'); END`); err != nil {
		t.Fatal(err)
	}
	run(replacement, true, exitError)
	if !reflect.DeepEqual(before, snapshot(20022)) || !reflect.DeepEqual(untouched, snapshot(20084)) {
		t.Fatal("failed replacement did not roll back")
	}
	if _, err := db.ExecContext(ctx, `DROP TRIGGER reject_replace`); err != nil {
		t.Fatal(err)
	}
	var result cubestore.CubeRecipeStateImportResult
	output := run(replacement, true, exitOK)
	if err := json.Unmarshal([]byte(output), &result); err != nil || !result.Replaced || result.NPCCount != 1 || result.RecipeCount != 1 || result.MaterialCount != 1 || result.MaterialOptionCount != 2 || !reflect.DeepEqual(result.NPCVnums, []uint32{20022}) {
		t.Fatalf("result=%s err=%v", output, err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(output), &fields); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"migration_version", "migration_name", "npc_count", "recipe_count", "material_count", "material_option_count", "npc_vnums", "replaced"} {
		delete(fields, key)
	}
	if len(fields) != 0 {
		t.Fatalf("unexpected result fields: %v", fields)
	}
	var reward, options int
	if err := db.QueryRowContext(ctx, `SELECT reward_vnum FROM cube_recipes WHERE npc_vnum=20022`).Scan(&reward); err != nil || reward != 27002 {
		t.Fatalf("reward=%d err=%v", reward, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM cube_recipe_material_options WHERE npc_vnum=20022`).Scan(&options); err != nil || options != 2 {
		t.Fatalf("options=%d err=%v", options, err)
	}
	if !reflect.DeepEqual(untouched, snapshot(20084)) {
		t.Fatal("unlisted NPC changed")
	}
	wipe := cubestore.CubeRecipeStateExport{MigrationVersion: 31, MigrationName: "cube_recipe_state", NPCVnums: []uint32{20022}, NPCs: []cubestore.CubeRecipeNPCRow{}, Recipes: []cubestore.CubeRecipeRow{}, Materials: []cubestore.CubeRecipeMaterialRow{}, MaterialOptions: []cubestore.CubeRecipeMaterialOptionRow{}}
	wipeRaw, err := json.Marshal(wipe)
	if err != nil {
		t.Fatal(err)
	}
	run(wipeRaw, true, exitOK)
	if len(snapshot(20022)) != 0 || !reflect.DeepEqual(untouched, snapshot(20084)) {
		t.Fatal("scoped wipe affected wrong rows")
	}
	rows, err := db.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Fatal("foreign key violation")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}
