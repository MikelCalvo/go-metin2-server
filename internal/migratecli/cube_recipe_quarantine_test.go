package migratecli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/cubestore"
)

func cubeQuarantineFixture() cubestore.CubeRecipeStateExport {
	return cubestore.CubeRecipeStateExport{
		MigrationVersion: 31, MigrationName: "cube_recipe_state",
		NPCs:      []cubestore.CubeRecipeNPCRow{{NPCVnum: 20022}},
		Recipes:   []cubestore.CubeRecipeRow{{NPCVnum: 20022, Position: 0, RewardVnum: 27001, RewardCount: 1, Percent: 80}},
		Materials: []cubestore.CubeRecipeMaterialRow{{NPCVnum: 20022, RecipePosition: 0, MaterialPosition: 0, ItemVnum: 100, Count: 2}},
		MaterialOptions: []cubestore.CubeRecipeMaterialOptionRow{
			{NPCVnum: 20022, RecipePosition: 0, OptionIndex: 1, MaterialPosition: 0, ItemVnum: 101, Count: 3},
			{NPCVnum: 20022, RecipePosition: 0, OptionIndex: 0, MaterialPosition: 0, ItemVnum: 100, Count: 2},
		},
	}
}

func TestCubeQuarantineValidFileAndStdin(t *testing.T) {
	registerMigrateCLITestSQLDriver(t)
	driver := currentMigrateCLITestDriver(t)
	for _, empty := range []bool{false, true} {
		export := cubeQuarantineFixture()
		if empty {
			export.NPCs = []cubestore.CubeRecipeNPCRow{}
			export.Recipes = []cubestore.CubeRecipeRow{}
			export.Materials = []cubestore.CubeRecipeMaterialRow{}
			export.MaterialOptions = []cubestore.CubeRecipeMaterialOptionRow{}
		}
		raw, err := json.Marshal(export)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "export.json")
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		for _, source := range []string{"-", path} {
			var out, stderr bytes.Buffer
			if code := Run([]string{"quarantine-export", "--kind", "cube-recipe-state", "--export", source}, bytes.NewReader(raw), &out, &stderr); code != 0 {
				t.Fatalf("code=%d stderr=%s", code, stderr.String())
			}
			var result cubestore.CubeRecipeStateQuarantineResult
			if err := json.Unmarshal(out.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			want, summary, err := cubestore.QuarantineCubeRecipeStateExport(export)
			if err != nil {
				t.Fatal(err)
			}
			expected, _ := json.Marshal(cubestore.CubeRecipeStateQuarantineResult{Summary: summary, Export: want})
			actual, _ := json.Marshal(result)
			if !bytes.Equal(expected, actual) {
				t.Fatalf("got %s want %s", actual, expected)
			}
			for _, forbidden := range []string{"password", "dsn", "CREATE TABLE", "INSERT INTO"} {
				if strings.Contains(out.String(), forbidden) || strings.Contains(stderr.String(), forbidden) {
					t.Fatalf("unexpected %q in output", forbidden)
				}
			}
		}
	}
	if events := driver.eventsSnapshot(); len(events) != 0 {
		t.Fatalf("quarantine must not open or execute SQL: %v", events)
	}
}

func TestCubeQuarantineRejectsInvalidInput(t *testing.T) {
	base := cubeQuarantineFixture()
	mutate := func(f func(*cubestore.CubeRecipeStateExport)) string {
		x := cubeQuarantineFixture()
		f(&x)
		raw, err := json.Marshal(x)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	raw, _ := json.Marshal(base)
	cases := map[string]string{
		"malformed": `{`, "null": `null`, "utf8": string([]byte{0xff}), "oversized": strings.Repeat("x", maxExportQuarantineBytes+1),
		"unknown":               strings.Replace(string(raw), `"migration_version":31`, `"secret":"do-not-log","migration_version":31`, 1),
		"trailing":              string(raw) + ` {}`,
		"missing options":       strings.Replace(string(raw), `"material_options":`, `"wrong_options":`, 1),
		"wrong version":         mutate(func(e *cubestore.CubeRecipeStateExport) { e.MigrationVersion = 30 }),
		"secret migration name": mutate(func(e *cubestore.CubeRecipeStateExport) { e.MigrationName = "do-not-log" }),
		"sparse recipe": mutate(func(e *cubestore.CubeRecipeStateExport) {
			e.Recipes[0].Position = 1
			e.Materials[0].RecipePosition = 1
			for i := range e.MaterialOptions {
				e.MaterialOptions[i].RecipePosition = 1
			}
		}),
		"sparse material": mutate(func(e *cubestore.CubeRecipeStateExport) {
			e.Materials[0].MaterialPosition = 1
			e.MaterialOptions[1].MaterialPosition = 1
		}),
		"sparse options":         mutate(func(e *cubestore.CubeRecipeStateExport) { e.MaterialOptions[0].OptionIndex = 2 }),
		"sparse option material": mutate(func(e *cubestore.CubeRecipeStateExport) { e.MaterialOptions[0].MaterialPosition = 1 }),
		"invalid option count":   mutate(func(e *cubestore.CubeRecipeStateExport) { e.MaterialOptions[0].Count = 0 }),
		"one option":             mutate(func(e *cubestore.CubeRecipeStateExport) { e.MaterialOptions = e.MaterialOptions[1:] }),
		"mismatch":               mutate(func(e *cubestore.CubeRecipeStateExport) { e.MaterialOptions[1].ItemVnum = 999 }),
	}
	for name, payload := range cases {
		t.Run(name, func(t *testing.T) {
			var out, stderr bytes.Buffer
			code := Run([]string{"quarantine-export", "--kind", "cube-recipe-state", "--export", "-"}, strings.NewReader(payload), &out, &stderr)
			if code != exitError || out.Len() != 0 {
				t.Fatalf("code=%d out=%q stderr=%q", code, out.String(), stderr.String())
			}
			if strings.Contains(stderr.String(), "do-not-log") {
				t.Fatal("secret leaked")
			}
		})
	}
}

func TestCubeQuarantineRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "export.json")
	if err := os.WriteFile(path, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	code := Run([]string{"quarantine-export", "--kind", "cube-recipe-state", "--export", link}, nil, &out, &stderr)
	if code != exitError || out.Len() != 0 || !strings.Contains(stderr.String(), "symlink") {
		t.Fatalf("code=%d out=%q stderr=%q", code, out.String(), stderr.String())
	}
}
