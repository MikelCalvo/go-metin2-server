//go:build sqlite_harness

package safeboxstore

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	dbmigrations "github.com/MikelCalvo/go-metin2-server/db/migrations"
	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
)

func TestSQLiteHarnessSafeboxStateImportInsertsPasswordsAndItems(t *testing.T) {
	db := openSQLiteSafeboxStateImportDB(t)
	defer db.Close()

	ctx := context.Background()
	if _, err := dbmigrations.ApplyToVersion(ctx, db, nil, CharacterSafeboxItemInstanceAttributesMigrationVersion); err != nil {
		t.Fatalf("ApplyToVersion(%d): %v", CharacterSafeboxItemInstanceAttributesMigrationVersion, err)
	}

	accounts := []accountstore.Account{
		{
			Login:  "Alpha",
			Empire: 1,
			Characters: []loginticket.Character{
				safeboxStateImportCharacter(7, "AlphaWar"),
			},
		},
		{
			Login:  "Beta",
			Empire: 2,
			Characters: []loginticket.Character{
				{},
				safeboxStateImportCharacter(9, "BetaNinja"),
			},
		},
	}

	rosterExport, err := accountstore.ExportAccountCharacterRoster(accounts)
	if err != nil {
		t.Fatalf("ExportAccountCharacterRoster: %v", err)
	}
	if _, err := accountstore.ImportAccountCharacterRoster(ctx, db, rosterExport); err != nil {
		t.Fatalf("ImportAccountCharacterRoster: %v", err)
	}

	snapshot := Snapshot{Characters: []CharacterRow{{
		Login:       "Alpha",
		CharacterID: 7,
		Password:    "secret",
		Money:       1500,
		Cells: []Cell{
			{Cell: 1, ID: 1002, Vnum: 27002, Count: 1, HasSockets: true, HasAttributes: true},
			{Cell: 0, ID: 1001, Vnum: 27001, Count: 2, Locked: true, HasSockets: true, Socket0: 1, Socket2: 7, HasAttributes: true, Attributes: &inventory.AttributeValues{{Type: 1, Value: 25}, {Type: 4, Value: -5}}},
		},
	}, {
		Login:       "Beta",
		CharacterID: 9,
		Password:    "",
		Money:       0,
		Cells:       []Cell{},
	}}}

	safeboxExport, err := ExportCharacterSafeboxState(snapshot)
	if err != nil {
		t.Fatalf("ExportCharacterSafeboxState: %v", err)
	}

	result, err := ImportCharacterSafeboxState(ctx, db, safeboxExport)
	if err != nil {
		t.Fatalf("ImportCharacterSafeboxState: %v", err)
	}
	if result.MigrationVersion != CharacterSafeboxStateMigrationVersion || result.MigrationName != CharacterSafeboxStateMigrationName {
		t.Fatalf("unexpected migration boundary in result: %+v", result)
	}
	if result.CharacterCount != 2 || result.PasswordCount != 2 || result.ItemCount != 2 {
		t.Fatalf("unexpected import counts: %+v", result)
	}
	if len(result.CharacterIDs) != 2 || result.CharacterIDs[0] != 7 || result.CharacterIDs[1] != 9 {
		t.Fatalf("unexpected character ids: %+v", result.CharacterIDs)
	}

	var passwordRows, itemRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM character_safebox_passwords`).Scan(&passwordRows); err != nil {
		t.Fatalf("count safebox passwords: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM character_safebox_items`).Scan(&itemRows); err != nil {
		t.Fatalf("count safebox items: %v", err)
	}
	if passwordRows != 2 || itemRows != 2 {
		t.Fatalf("row counts passwords=%d items=%d, want 2/2", passwordRows, itemRows)
	}

	assertSafeboxPasswordRow(t, db, 7, "Alpha", "secret", 1500)
	assertSafeboxPasswordRow(t, db, 9, "Beta", "", 0)
	assertSafeboxItemRow(t, db, 1001, 7, "Alpha", 0, 27001, 2, true, true, 1, 0, 7, true, 1, 25, 4, -5)
	assertSafeboxItemRow(t, db, 1002, 7, "Alpha", 1, 27002, 1, false, true, 0, 0, 0, true, 0, 0, 0, 0)
}

func TestSQLiteHarnessSafeboxStateImportRejectsDuplicatePrimaryKey(t *testing.T) {
	db := openSQLiteSafeboxStateImportDB(t)
	defer db.Close()

	ctx := context.Background()
	if _, err := dbmigrations.ApplyToVersion(ctx, db, nil, CharacterSafeboxItemInstanceAttributesMigrationVersion); err != nil {
		t.Fatalf("ApplyToVersion(%d): %v", CharacterSafeboxItemInstanceAttributesMigrationVersion, err)
	}

	accounts := []accountstore.Account{{
		Login:  "Alpha",
		Empire: 1,
		Characters: []loginticket.Character{
			safeboxStateImportCharacter(7, "AlphaWar"),
		},
	}}
	rosterExport, err := accountstore.ExportAccountCharacterRoster(accounts)
	if err != nil {
		t.Fatalf("ExportAccountCharacterRoster: %v", err)
	}
	if _, err := accountstore.ImportAccountCharacterRoster(ctx, db, rosterExport); err != nil {
		t.Fatalf("ImportAccountCharacterRoster: %v", err)
	}

	safeboxExport, err := ExportCharacterSafeboxState(Snapshot{Characters: []CharacterRow{{
		Login:       "Alpha",
		CharacterID: 7,
		Password:    "pass01",
		Money:       42,
		Cells:       []Cell{{Cell: 0, ID: 1001, Vnum: 27001, Count: 1}},
	}}})
	if err != nil {
		t.Fatalf("ExportCharacterSafeboxState: %v", err)
	}
	if _, err := ImportCharacterSafeboxState(ctx, db, safeboxExport); err != nil {
		t.Fatalf("first ImportCharacterSafeboxState: %v", err)
	}

	_, err = ImportCharacterSafeboxState(ctx, db, safeboxExport)
	if err == nil {
		t.Fatal("second ImportCharacterSafeboxState succeeded, want unique conflict")
	}

	var passwordRows, itemRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM character_safebox_passwords`).Scan(&passwordRows); err != nil {
		t.Fatalf("count passwords after failed reimport: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM character_safebox_items`).Scan(&itemRows); err != nil {
		t.Fatalf("count items after failed reimport: %v", err)
	}
	if passwordRows != 1 || itemRows != 1 {
		t.Fatalf("rows after failed reimport passwords=%d items=%d, want 1/1 (no partial second import)", passwordRows, itemRows)
	}
}

func TestSQLiteHarnessSafeboxStateImportRejectsMissingSchema(t *testing.T) {
	db := openSQLiteSafeboxStateImportDB(t)
	defer db.Close()

	ctx := context.Background()
	export := CharacterSafeboxStateExport{
		MigrationVersion: CharacterSafeboxStateMigrationVersion,
		MigrationName:    CharacterSafeboxStateMigrationName,
		Passwords:        []CharacterSafeboxPasswordRow{},
		Items:            []CharacterSafeboxItemRow{},
	}

	_, err := ImportCharacterSafeboxState(ctx, db, export)
	if !errors.Is(err, ErrCharacterSafeboxStateImportSchemaRequired) {
		t.Fatalf("ImportCharacterSafeboxState on empty DB error = %v, want %v", err, ErrCharacterSafeboxStateImportSchemaRequired)
	}
}

func TestSQLiteHarnessSafeboxStateImportRejectsMissingParentCharacter(t *testing.T) {
	db := openSQLiteSafeboxStateImportDB(t)
	defer db.Close()

	ctx := context.Background()
	if _, err := dbmigrations.ApplyToVersion(ctx, db, nil, CharacterSafeboxItemInstanceAttributesMigrationVersion); err != nil {
		t.Fatalf("ApplyToVersion(%d): %v", CharacterSafeboxItemInstanceAttributesMigrationVersion, err)
	}

	export := CharacterSafeboxStateExport{
		MigrationVersion: CharacterSafeboxStateMigrationVersion,
		MigrationName:    CharacterSafeboxStateMigrationName,
		Passwords: []CharacterSafeboxPasswordRow{
			{CharacterID: 7, Login: "Alpha", Password: "secret", Money: 10},
		},
		Items: []CharacterSafeboxItemRow{},
	}

	_, err := ImportCharacterSafeboxState(ctx, db, export)
	if err == nil {
		t.Fatal("ImportCharacterSafeboxState without parent character succeeded, want FK failure")
	}

	var passwordRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM character_safebox_passwords`).Scan(&passwordRows); err != nil {
		t.Fatalf("count passwords after FK failure: %v", err)
	}
	if passwordRows != 0 {
		t.Fatalf("password rows after FK failure = %d, want 0", passwordRows)
	}
}

func TestSQLiteHarnessSafeboxStateImportAcceptsEmptyExport(t *testing.T) {
	db := openSQLiteSafeboxStateImportDB(t)
	defer db.Close()

	ctx := context.Background()
	if _, err := dbmigrations.ApplyToVersion(ctx, db, nil, CharacterSafeboxItemInstanceAttributesMigrationVersion); err != nil {
		t.Fatalf("ApplyToVersion(%d): %v", CharacterSafeboxItemInstanceAttributesMigrationVersion, err)
	}

	export := CharacterSafeboxStateExport{
		MigrationVersion: CharacterSafeboxStateMigrationVersion,
		MigrationName:    CharacterSafeboxStateMigrationName,
		Passwords:        []CharacterSafeboxPasswordRow{},
		Items:            []CharacterSafeboxItemRow{},
	}
	result, err := ImportCharacterSafeboxState(ctx, db, export)
	if err != nil {
		t.Fatalf("ImportCharacterSafeboxState(empty): %v", err)
	}
	if result.CharacterCount != 0 || result.PasswordCount != 0 || result.ItemCount != 0 {
		t.Fatalf("empty import result = %+v, want zero counts", result)
	}
	if len(result.CharacterIDs) != 0 {
		t.Fatalf("empty import character ids = %+v, want empty", result.CharacterIDs)
	}
}

func TestSQLiteHarnessSafeboxStateImportRejectsTipFifteenOnlyLedger(t *testing.T) {
	db := openSQLiteSafeboxStateImportDB(t)
	defer db.Close()

	ctx := context.Background()
	if _, err := dbmigrations.ApplyToVersion(ctx, db, nil, CharacterSafeboxMoneyMigrationVersion); err != nil {
		t.Fatalf("ApplyToVersion(%d): %v", CharacterSafeboxMoneyMigrationVersion, err)
	}

	export := CharacterSafeboxStateExport{
		MigrationVersion: CharacterSafeboxStateMigrationVersion,
		MigrationName:    CharacterSafeboxStateMigrationName,
		Passwords:        []CharacterSafeboxPasswordRow{},
		Items:            []CharacterSafeboxItemRow{},
	}
	_, err := ImportCharacterSafeboxState(ctx, db, export)
	if !errors.Is(err, ErrCharacterSafeboxStateImportSchemaRequired) {
		t.Fatalf("ImportCharacterSafeboxState tip-15-only error = %v, want %v", err, ErrCharacterSafeboxStateImportSchemaRequired)
	}
	if err == nil || !strings.Contains(err.Error(), "25") || !strings.Contains(err.Error(), CharacterSafeboxItemInstanceSocketsMigrationName) {
		t.Fatalf("expected tip-15-only error to name additive 25, got %v", err)
	}
}

func TestSQLiteHarnessSafeboxStateImportRejectsTipTwentyFiveOnlyLedger(t *testing.T) {
	db := openSQLiteSafeboxStateImportDB(t)
	defer db.Close()

	ctx := context.Background()
	if _, err := dbmigrations.ApplyToVersion(ctx, db, nil, CharacterSafeboxItemInstanceSocketsMigrationVersion); err != nil {
		t.Fatalf("ApplyToVersion(%d): %v", CharacterSafeboxItemInstanceSocketsMigrationVersion, err)
	}

	export := CharacterSafeboxStateExport{
		MigrationVersion: CharacterSafeboxStateMigrationVersion,
		MigrationName:    CharacterSafeboxStateMigrationName,
		Passwords:        []CharacterSafeboxPasswordRow{},
		Items:            []CharacterSafeboxItemRow{},
	}
	_, err := ImportCharacterSafeboxState(ctx, db, export)
	if !errors.Is(err, ErrCharacterSafeboxStateImportSchemaRequired) {
		t.Fatalf("ImportCharacterSafeboxState tip-25-only error = %v, want %v", err, ErrCharacterSafeboxStateImportSchemaRequired)
	}
	if err == nil || !strings.Contains(err.Error(), "28") || !strings.Contains(err.Error(), CharacterSafeboxItemInstanceAttributesMigrationName) {
		t.Fatalf("expected tip-25-only error to name additive 28, got %v", err)
	}
}

func TestSQLiteHarnessSafeboxStateImportReplaceSameExportSucceeds(t *testing.T) {
	db := openSQLiteSafeboxStateImportDB(t)
	defer db.Close()

	ctx := context.Background()
	if _, err := dbmigrations.ApplyToVersion(ctx, db, nil, CharacterSafeboxItemInstanceAttributesMigrationVersion); err != nil {
		t.Fatalf("ApplyToVersion(%d): %v", CharacterSafeboxItemInstanceAttributesMigrationVersion, err)
	}

	accounts := []accountstore.Account{{
		Login:  "Alpha",
		Empire: 1,
		Characters: []loginticket.Character{
			safeboxStateImportCharacter(7, "AlphaWar"),
		},
	}}
	rosterExport, err := accountstore.ExportAccountCharacterRoster(accounts)
	if err != nil {
		t.Fatalf("ExportAccountCharacterRoster: %v", err)
	}
	if _, err := accountstore.ImportAccountCharacterRoster(ctx, db, rosterExport); err != nil {
		t.Fatalf("ImportAccountCharacterRoster: %v", err)
	}

	snapshot := Snapshot{Characters: []CharacterRow{{
		Login:       "Alpha",
		CharacterID: 7,
		Password:    "secret",
		Money:       1500,
		Cells: []Cell{
			{Cell: 0, ID: 1001, Vnum: 27001, Count: 2, Locked: true, HasSockets: true, Socket0: 1, Socket2: 7, HasAttributes: true, Attributes: &inventory.AttributeValues{{Type: 1, Value: 25}, {Type: 4, Value: -5}}},
			{Cell: 1, ID: 1002, Vnum: 27002, Count: 1, HasSockets: true, HasAttributes: true},
		},
	}}}
	safeboxExport, err := ExportCharacterSafeboxState(snapshot)
	if err != nil {
		t.Fatalf("ExportCharacterSafeboxState: %v", err)
	}
	if _, err := ImportCharacterSafeboxState(ctx, db, safeboxExport); err != nil {
		t.Fatalf("first insert-only ImportCharacterSafeboxState: %v", err)
	}
	if _, err := ImportCharacterSafeboxState(ctx, db, safeboxExport); err == nil {
		t.Fatal("second insert-only ImportCharacterSafeboxState succeeded, want unique conflict")
	}

	result, err := ImportCharacterSafeboxState(ctx, db, safeboxExport, ImportCharacterSafeboxStateOptions{Replace: true})
	if err != nil {
		t.Fatalf("replace ImportCharacterSafeboxState: %v", err)
	}
	if !result.Replaced {
		t.Fatalf("replace result.Replaced = false, want true")
	}
	if result.CharacterCount != 1 || result.PasswordCount != 1 || result.ItemCount != 2 {
		t.Fatalf("unexpected replace counts: %+v", result)
	}

	var passwordRows, itemRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM character_safebox_passwords`).Scan(&passwordRows); err != nil {
		t.Fatalf("count passwords after replace: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM character_safebox_items`).Scan(&itemRows); err != nil {
		t.Fatalf("count items after replace: %v", err)
	}
	if passwordRows != 1 || itemRows != 2 {
		t.Fatalf("after replace counts passwords=%d items=%d, want 1/2", passwordRows, itemRows)
	}
	assertSafeboxPasswordRow(t, db, 7, "Alpha", "secret", 1500)
	assertSafeboxItemRow(t, db, 1001, 7, "Alpha", 0, 27001, 2, true, true, 1, 0, 7, true, 1, 25, 4, -5)
	assertSafeboxItemRow(t, db, 1002, 7, "Alpha", 1, 27002, 1, false, true, 0, 0, 0, true, 0, 0, 0, 0)
}

func TestSQLiteHarnessSafeboxStateImportReplaceLeavesUnlistedCharactersUntouched(t *testing.T) {
	db := openSQLiteSafeboxStateImportDB(t)
	defer db.Close()

	ctx := context.Background()
	if _, err := dbmigrations.ApplyToVersion(ctx, db, nil, CharacterSafeboxItemInstanceAttributesMigrationVersion); err != nil {
		t.Fatalf("ApplyToVersion(%d): %v", CharacterSafeboxItemInstanceAttributesMigrationVersion, err)
	}

	accounts := []accountstore.Account{
		{
			Login:  "Alpha",
			Empire: 1,
			Characters: []loginticket.Character{
				safeboxStateImportCharacter(7, "AlphaWar"),
			},
		},
		{
			Login:  "Beta",
			Empire: 2,
			Characters: []loginticket.Character{
				safeboxStateImportCharacter(9, "BetaNinja"),
			},
		},
	}
	rosterExport, err := accountstore.ExportAccountCharacterRoster(accounts)
	if err != nil {
		t.Fatalf("ExportAccountCharacterRoster: %v", err)
	}
	if _, err := accountstore.ImportAccountCharacterRoster(ctx, db, rosterExport); err != nil {
		t.Fatalf("ImportAccountCharacterRoster: %v", err)
	}

	fullExport, err := ExportCharacterSafeboxState(Snapshot{Characters: []CharacterRow{
		{
			Login:       "Alpha",
			CharacterID: 7,
			Password:    "oldaaa",
			Money:       100,
			Cells:       []Cell{{Cell: 0, ID: 1001, Vnum: 27001, Count: 1}},
		},
		{
			Login:       "Beta",
			CharacterID: 9,
			Password:    "keepbb",
			Money:       222,
			Cells:       []Cell{{Cell: 0, ID: 2001, Vnum: 50011, Count: 4}},
		},
	}})
	if err != nil {
		t.Fatalf("ExportCharacterSafeboxState: %v", err)
	}
	if _, err := ImportCharacterSafeboxState(ctx, db, fullExport); err != nil {
		t.Fatalf("seed ImportCharacterSafeboxState: %v", err)
	}

	alphaOnly := CharacterSafeboxStateExport{
		MigrationVersion: CharacterSafeboxStateMigrationVersion,
		MigrationName:    CharacterSafeboxStateMigrationName,
		CharacterIDs:     []uint32{7},
		Passwords: []CharacterSafeboxPasswordRow{
			{CharacterID: 7, Login: "Alpha", Password: "newaaa", Money: 777},
		},
		Items: []CharacterSafeboxItemRow{
			{ID: 1100, CharacterID: 7, Login: "Alpha", Cell: 1, Vnum: 27111, Count: 9, Locked: true, HasSockets: true, Socket0: 9, Socket1: 8, Socket2: 7, HasAttributes: true, Attr0Type: 2, Attr0Value: 11},
		},
	}
	result, err := ImportCharacterSafeboxState(ctx, db, alphaOnly, ImportCharacterSafeboxStateOptions{Replace: true})
	if err != nil {
		t.Fatalf("scoped replace ImportCharacterSafeboxState: %v", err)
	}
	if !result.Replaced || result.CharacterCount != 1 || result.PasswordCount != 1 || result.ItemCount != 1 {
		t.Fatalf("unexpected scoped replace result: %+v", result)
	}

	assertSafeboxPasswordRow(t, db, 7, "Alpha", "newaaa", 777)
	assertSafeboxPasswordRow(t, db, 9, "Beta", "keepbb", 222)
	assertSafeboxItemRow(t, db, 1100, 7, "Alpha", 1, 27111, 9, true, true, 9, 8, 7, true, 2, 11, 0, 0)
	assertSafeboxItemRow(t, db, 2001, 9, "Beta", 0, 50011, 4, false, false, 0, 0, 0, false, 0, 0, 0, 0)

	var alphaItems, betaItems int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM character_safebox_items WHERE character_id = 7`).Scan(&alphaItems); err != nil {
		t.Fatalf("count alpha items: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM character_safebox_items WHERE character_id = 9`).Scan(&betaItems); err != nil {
		t.Fatalf("count beta items: %v", err)
	}
	if alphaItems != 1 || betaItems != 1 {
		t.Fatalf("scoped replace left unexpected item counts alpha=%d beta=%d", alphaItems, betaItems)
	}
}

func TestSQLiteHarnessSafeboxStateImportReplaceWipesListedCharacterWithEmptyRows(t *testing.T) {
	db := openSQLiteSafeboxStateImportDB(t)
	defer db.Close()

	ctx := context.Background()
	if _, err := dbmigrations.ApplyToVersion(ctx, db, nil, CharacterSafeboxItemInstanceAttributesMigrationVersion); err != nil {
		t.Fatalf("ApplyToVersion(%d): %v", CharacterSafeboxItemInstanceAttributesMigrationVersion, err)
	}

	accounts := []accountstore.Account{{
		Login:  "Alpha",
		Empire: 1,
		Characters: []loginticket.Character{
			safeboxStateImportCharacter(7, "AlphaWar"),
		},
	}}
	rosterExport, err := accountstore.ExportAccountCharacterRoster(accounts)
	if err != nil {
		t.Fatalf("ExportAccountCharacterRoster: %v", err)
	}
	if _, err := accountstore.ImportAccountCharacterRoster(ctx, db, rosterExport); err != nil {
		t.Fatalf("ImportAccountCharacterRoster: %v", err)
	}

	seedExport, err := ExportCharacterSafeboxState(Snapshot{Characters: []CharacterRow{{
		Login:       "Alpha",
		CharacterID: 7,
		Password:    "wipeme",
		Money:       50,
		Cells:       []Cell{{Cell: 0, ID: 1001, Vnum: 27001, Count: 1}},
	}}})
	if err != nil {
		t.Fatalf("ExportCharacterSafeboxState: %v", err)
	}
	if _, err := ImportCharacterSafeboxState(ctx, db, seedExport); err != nil {
		t.Fatalf("seed ImportCharacterSafeboxState: %v", err)
	}

	emptyWipe := CharacterSafeboxStateExport{
		MigrationVersion: CharacterSafeboxStateMigrationVersion,
		MigrationName:    CharacterSafeboxStateMigrationName,
		CharacterIDs:     []uint32{7},
		Passwords:        []CharacterSafeboxPasswordRow{},
		Items:            []CharacterSafeboxItemRow{},
	}
	result, err := ImportCharacterSafeboxState(ctx, db, emptyWipe, ImportCharacterSafeboxStateOptions{Replace: true})
	if err != nil {
		t.Fatalf("empty wipe replace: %v", err)
	}
	if !result.Replaced || result.CharacterCount != 1 || result.PasswordCount != 0 || result.ItemCount != 0 {
		t.Fatalf("unexpected empty wipe result: %+v", result)
	}

	var passwordRows, itemRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM character_safebox_passwords`).Scan(&passwordRows); err != nil {
		t.Fatalf("count passwords after wipe: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM character_safebox_items`).Scan(&itemRows); err != nil {
		t.Fatalf("count items after wipe: %v", err)
	}
	if passwordRows != 0 || itemRows != 0 {
		t.Fatalf("after empty wipe counts passwords=%d items=%d, want 0/0", passwordRows, itemRows)
	}
}

func TestSQLiteHarnessSafeboxStateImportReplaceNoOpForEmptyCharacterIDs(t *testing.T) {
	db := openSQLiteSafeboxStateImportDB(t)
	defer db.Close()

	ctx := context.Background()
	if _, err := dbmigrations.ApplyToVersion(ctx, db, nil, CharacterSafeboxItemInstanceAttributesMigrationVersion); err != nil {
		t.Fatalf("ApplyToVersion(%d): %v", CharacterSafeboxItemInstanceAttributesMigrationVersion, err)
	}

	accounts := []accountstore.Account{{
		Login:  "Alpha",
		Empire: 1,
		Characters: []loginticket.Character{
			safeboxStateImportCharacter(7, "AlphaWar"),
		},
	}}
	rosterExport, err := accountstore.ExportAccountCharacterRoster(accounts)
	if err != nil {
		t.Fatalf("ExportAccountCharacterRoster: %v", err)
	}
	if _, err := accountstore.ImportAccountCharacterRoster(ctx, db, rosterExport); err != nil {
		t.Fatalf("ImportAccountCharacterRoster: %v", err)
	}

	seedExport, err := ExportCharacterSafeboxState(Snapshot{Characters: []CharacterRow{{
		Login:       "Alpha",
		CharacterID: 7,
		Password:    "keep",
		Money:       9,
		Cells:       []Cell{{Cell: 0, ID: 1001, Vnum: 27001, Count: 1}},
	}}})
	if err != nil {
		t.Fatalf("ExportCharacterSafeboxState: %v", err)
	}
	if _, err := ImportCharacterSafeboxState(ctx, db, seedExport); err != nil {
		t.Fatalf("seed ImportCharacterSafeboxState: %v", err)
	}

	emptyIDs := CharacterSafeboxStateExport{
		MigrationVersion: CharacterSafeboxStateMigrationVersion,
		MigrationName:    CharacterSafeboxStateMigrationName,
		CharacterIDs:     []uint32{},
		Passwords:        []CharacterSafeboxPasswordRow{},
		Items:            []CharacterSafeboxItemRow{},
	}
	result, err := ImportCharacterSafeboxState(ctx, db, emptyIDs, ImportCharacterSafeboxStateOptions{Replace: true})
	if err != nil {
		t.Fatalf("empty character_ids replace: %v", err)
	}
	if !result.Replaced || result.CharacterCount != 0 {
		t.Fatalf("unexpected empty character_ids result: %+v", result)
	}

	assertSafeboxPasswordRow(t, db, 7, "Alpha", "keep", 9)
	var itemRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM character_safebox_items`).Scan(&itemRows); err != nil {
		t.Fatalf("count items after no-op replace: %v", err)
	}
	if itemRows != 1 {
		t.Fatalf("item rows after no-op replace = %d, want 1", itemRows)
	}
}

func TestSQLiteHarnessSafeboxStateImportCharactersSharingLogin(t *testing.T) {
	db := openSQLiteSafeboxStateImportDB(t)
	defer db.Close()

	ctx := context.Background()
	if _, err := dbmigrations.ApplyToVersion(ctx, db, nil, CharacterSafeboxItemInstanceAttributesMigrationVersion); err != nil {
		t.Fatalf("ApplyToVersion(%d): %v", CharacterSafeboxItemInstanceAttributesMigrationVersion, err)
	}

	// One account with two characters: both parent character rows must exist
	// before their safebox rows are imported.
	rosterExport, err := accountstore.ExportAccountCharacterRoster([]accountstore.Account{{
		Login:  "Alpha",
		Empire: 1,
		Characters: []loginticket.Character{
			safeboxStateImportCharacter(7, "AlphaWar"),
			safeboxStateImportCharacter(9, "AlphaMage"),
		},
	}})
	if err != nil {
		t.Fatalf("ExportAccountCharacterRoster: %v", err)
	}
	if _, err := accountstore.ImportAccountCharacterRoster(ctx, db, rosterExport); err != nil {
		t.Fatalf("ImportAccountCharacterRoster: %v", err)
	}

	snapshot := sharedLoginSafeboxSnapshot()
	safeboxExport, err := ExportCharacterSafeboxState(snapshot)
	if err != nil {
		t.Fatalf("ExportCharacterSafeboxState: %v", err)
	}
	result, err := ImportCharacterSafeboxState(ctx, db, safeboxExport)
	if err != nil {
		t.Fatalf("ImportCharacterSafeboxState with two characters of one login: %v", err)
	}
	if result.CharacterCount != 2 || result.PasswordCount != 2 || result.ItemCount != 3 {
		t.Fatalf("unexpected shared-login import counts: %+v", result)
	}
	if !reflect.DeepEqual(result.CharacterIDs, []uint32{7, 9}) {
		t.Fatalf("unexpected shared-login character ids: %+v", result.CharacterIDs)
	}

	assertSafeboxPasswordRow(t, db, 7, "Alpha", "secret", 2500)
	assertSafeboxPasswordRow(t, db, 9, "Alpha", "pass02", 40)
	assertSafeboxItemRow(t, db, 1001, 7, "Alpha", 0, 27001, 2, true, true, 1, 0, 7, true, 1, 25, 4, -5)
	assertSafeboxItemRow(t, db, 1002, 7, "Alpha", 1, 27002, 1, false, true, 0, 0, 0, true, 0, 0, 0, 0)
	assertSafeboxItemRow(t, db, 2001, 9, "Alpha", 3, 50011, 4, false, false, 0, 0, 0, false, 0, 0, 0, 0)

	loaded, err := NewSQLStore(db).Load()
	if err != nil {
		t.Fatalf("SQLStore.Load after shared-login import: %v", err)
	}
	if want := normalizeSnapshot(snapshot); !reflect.DeepEqual(loaded, want) {
		t.Fatalf("unexpected shared-login SQLStore snapshot:\n got: %#v\nwant: %#v", loaded, want)
	}

	// A replace scoped to one character of the shared login keeps the other.
	nineOnly := CharacterSafeboxStateExport{
		MigrationVersion: CharacterSafeboxStateMigrationVersion,
		MigrationName:    CharacterSafeboxStateMigrationName,
		CharacterIDs:     []uint32{9},
		Passwords: []CharacterSafeboxPasswordRow{
			{CharacterID: 9, Login: "Alpha", Password: "newpw9", Money: 90},
		},
		Items: []CharacterSafeboxItemRow{
			{ID: 2100, CharacterID: 9, Login: "Alpha", Cell: 2, Vnum: 50012, Count: 6},
		},
	}
	replaced, err := ImportCharacterSafeboxState(ctx, db, nineOnly, ImportCharacterSafeboxStateOptions{Replace: true})
	if err != nil {
		t.Fatalf("scoped replace of one shared-login character: %v", err)
	}
	if !replaced.Replaced || replaced.CharacterCount != 1 || replaced.PasswordCount != 1 || replaced.ItemCount != 1 {
		t.Fatalf("unexpected scoped replace result: %+v", replaced)
	}
	assertSafeboxPasswordRow(t, db, 9, "Alpha", "newpw9", 90)
	assertSafeboxItemRow(t, db, 2100, 9, "Alpha", 2, 50012, 6, false, false, 0, 0, 0, false, 0, 0, 0, 0)
	assertSafeboxPasswordRow(t, db, 7, "Alpha", "secret", 2500)
	assertSafeboxItemRow(t, db, 1001, 7, "Alpha", 0, 27001, 2, true, true, 1, 0, 7, true, 1, 25, 4, -5)
	assertSafeboxItemRow(t, db, 1002, 7, "Alpha", 1, 27002, 1, false, true, 0, 0, 0, true, 0, 0, 0, 0)

	var sevenItems, nineItems, staleItems int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM character_safebox_items WHERE character_id = 7`).Scan(&sevenItems); err != nil {
		t.Fatalf("count items of character 7: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM character_safebox_items WHERE character_id = 9`).Scan(&nineItems); err != nil {
		t.Fatalf("count items of character 9: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM character_safebox_items WHERE id = 2001`).Scan(&staleItems); err != nil {
		t.Fatalf("count replaced item 2001: %v", err)
	}
	if sevenItems != 2 || nineItems != 1 || staleItems != 0 {
		t.Fatalf("scoped replace item counts character7=%d character9=%d replaced-id=%d, want 2/1/0", sevenItems, nineItems, staleItems)
	}
}

func assertSafeboxPasswordRow(t *testing.T, db *sql.DB, characterID uint32, login, password string, money int64) {
	t.Helper()

	var (
		gotCharacterID int64
		gotLogin       string
		gotPassword    string
		gotMoney       int64
	)
	if err := db.QueryRowContext(context.Background(), `
SELECT character_id, login, password, money
FROM character_safebox_passwords WHERE character_id = ?`,
		characterID).Scan(&gotCharacterID, &gotLogin, &gotPassword, &gotMoney); err != nil {
		t.Fatalf("select safebox password character %d: %v", characterID, err)
	}
	if gotCharacterID != int64(characterID) || gotLogin != login || gotPassword != password || gotMoney != money {
		t.Fatalf("password row mismatch for character %d: character=%d login=%q password=%q money=%d want login=%q password=%q money=%d",
			characterID, gotCharacterID, gotLogin, gotPassword, gotMoney, login, password, money)
	}
}

func assertSafeboxItemRow(t *testing.T, db *sql.DB, id uint64, characterID uint32, login string, cell uint8, vnum uint32, count uint16, locked bool, hasSockets bool, socket0, socket1, socket2 int32, hasAttributes bool, attr0Type uint8, attr0Value int16, attr1Type uint8, attr1Value int16) {
	t.Helper()

	var (
		gotID            int64
		gotCharacterID   int64
		gotLogin         string
		gotCell          int
		gotVnum          int64
		gotCount         int
		gotLocked        int
		gotHasSockets    int
		gotSocket0       int
		gotSocket1       int
		gotSocket2       int
		gotHasAttributes int
		gotAttr0Type     int
		gotAttr0Value    int
		gotAttr1Type     int
		gotAttr1Value    int
	)
	if err := db.QueryRowContext(context.Background(), `
SELECT id, character_id, login, cell, vnum, count, locked, has_sockets, socket0, socket1, socket2,
       has_attributes, attr0_type, attr0_value, attr1_type, attr1_value
FROM character_safebox_items WHERE id = ?`,
		id).Scan(&gotID, &gotCharacterID, &gotLogin, &gotCell, &gotVnum, &gotCount, &gotLocked, &gotHasSockets, &gotSocket0, &gotSocket1, &gotSocket2, &gotHasAttributes, &gotAttr0Type, &gotAttr0Value, &gotAttr1Type, &gotAttr1Value); err != nil {
		t.Fatalf("select safebox item id %d: %v", id, err)
	}
	wantLocked := 0
	if locked {
		wantLocked = 1
	}
	wantHasSockets := 0
	if hasSockets {
		wantHasSockets = 1
	}
	wantHasAttributes := 0
	if hasAttributes {
		wantHasAttributes = 1
	}
	if gotID != int64(id) || gotCharacterID != int64(characterID) || gotLogin != login || gotCell != int(cell) || gotVnum != int64(vnum) || gotCount != int(count) || gotLocked != wantLocked || gotHasSockets != wantHasSockets || gotSocket0 != int(socket0) || gotSocket1 != int(socket1) || gotSocket2 != int(socket2) || gotHasAttributes != wantHasAttributes || gotAttr0Type != int(attr0Type) || gotAttr0Value != int(attr0Value) || gotAttr1Type != int(attr1Type) || gotAttr1Value != int(attr1Value) {
		t.Fatalf("item row mismatch for id %d: got id=%d character=%d login=%q cell=%d vnum=%d count=%d locked=%d has_sockets=%d sockets=(%d,%d,%d) has_attributes=%d attrs=(%d/%d,%d/%d) want character=%d login=%q cell=%d vnum=%d count=%d locked=%d has_sockets=%d sockets=(%d,%d,%d) has_attributes=%d attrs=(%d/%d,%d/%d)",
			id, gotID, gotCharacterID, gotLogin, gotCell, gotVnum, gotCount, gotLocked, gotHasSockets, gotSocket0, gotSocket1, gotSocket2, gotHasAttributes, gotAttr0Type, gotAttr0Value, gotAttr1Type, gotAttr1Value, characterID, login, cell, vnum, count, wantLocked, wantHasSockets, socket0, socket1, socket2, wantHasAttributes, attr0Type, attr0Value, attr1Type, attr1Value)
	}
}

func safeboxStateImportCharacter(id uint32, name string) loginticket.Character {
	return loginticket.Character{
		ID:       id,
		Name:     name,
		Job:      0,
		RaceNum:  0,
		Level:    1,
		X:        100,
		Y:        200,
		MapIndex: 1,
		Empire:   1,
		Gold:     0,
	}
}

func openSQLiteSafeboxStateImportDB(t *testing.T) *sql.DB {
	t.Helper()

	path := filepath.Join(t.TempDir(), "safebox-state-import-harness.sqlite")
	dsn := "file:" + filepath.ToSlash(path) + "?_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("sql.Open(sqlite): %v", err)
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		t.Fatalf("Ping sqlite safebox-state import harness: %v", err)
	}
	if _, err := db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		db.Close()
		t.Fatalf("enable foreign_keys: %v", err)
	}
	return db
}
