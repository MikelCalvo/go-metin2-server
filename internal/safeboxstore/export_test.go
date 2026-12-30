package safeboxstore

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
)

func TestExportCharacterSafeboxStateBuildsDeterministicRowsMatchingMigrationShape(t *testing.T) {
	activeAttrs := inventory.AttributeValues{{Type: 1, Value: 25}, {Type: 4, Value: -5}}
	zeroAttrs := inventory.AttributeValues{}
	snapshot := Snapshot{Characters: []CharacterRow{{
		Login:       "Alpha",
		CharacterID: 7,
		Password:    "secret",
		Money:       1500,
		Cells: []Cell{
			{Cell: 1, ID: 1002, Vnum: 27002, Count: 1, HasSockets: true, HasAttributes: true, Attributes: &zeroAttrs},
			{Cell: 0, ID: 1001, Vnum: 27001, Count: 2, Locked: true, HasSockets: true, Socket0: 1, Socket2: 7, HasAttributes: true, Attributes: &activeAttrs},
		},
	}, {
		Login:       "Beta",
		CharacterID: 9,
		Cells:       []Cell{},
	}}}

	export, err := ExportCharacterSafeboxState(snapshot)
	if err != nil {
		t.Fatalf("export character safebox state: %v", err)
	}
	if export.MigrationVersion != CharacterSafeboxStateMigrationVersion || export.MigrationName != CharacterSafeboxStateMigrationName {
		t.Fatalf("unexpected migration boundary: %#v", export)
	}
	if export.MigrationVersion != 28 || export.MigrationName != "character_safebox_item_instance_attributes" {
		t.Fatalf("expected 0028 attributes tip, got %#v", export)
	}
	if len(export.Passwords) != 2 {
		t.Fatalf("unexpected password rows: %#v", export.Passwords)
	}
	if export.Passwords[0].CharacterID != 7 || export.Passwords[0].Login != "Alpha" || export.Passwords[0].Password != "secret" || export.Passwords[0].Money != 1500 {
		t.Fatalf("unexpected first password row: %#v", export.Passwords[0])
	}
	if export.Passwords[1].CharacterID != 9 || export.Passwords[1].Login != "Beta" || export.Passwords[1].Password != "" || export.Passwords[1].Money != 0 {
		t.Fatalf("unexpected second password row: %#v", export.Passwords[1])
	}
	if len(export.Items) != 2 {
		t.Fatalf("unexpected item rows: %#v", export.Items)
	}
	if export.Items[0].Cell != 0 || export.Items[0].ID != 1001 || !export.Items[0].Locked || !export.Items[0].HasSockets || export.Items[0].Socket0 != 1 || export.Items[0].Socket1 != 0 || export.Items[0].Socket2 != 7 {
		t.Fatalf("expected cells sorted ascending with active sockets, got %#v", export.Items)
	}
	if !export.Items[0].HasAttributes || export.Items[0].Attr0Type != 1 || export.Items[0].Attr0Value != 25 || export.Items[0].Attr1Type != 4 || export.Items[0].Attr1Value != -5 {
		t.Fatalf("expected active attributes on first item, got %#v", export.Items[0])
	}
	if export.Items[1].Cell != 1 || export.Items[1].ID != 1002 || !export.Items[1].HasSockets || export.Items[1].Socket0 != 0 || export.Items[1].Socket1 != 0 || export.Items[1].Socket2 != 0 {
		t.Fatalf("unexpected second item row with explicit-zero sockets: %#v", export.Items[1])
	}
	if !export.Items[1].HasAttributes || export.Items[1].Attr0Type != 0 || export.Items[1].Attr0Value != 0 || export.Items[1].Attr1Type != 0 || export.Items[1].Attr1Value != 0 {
		t.Fatalf("expected explicit-zero attributes on second item, got %#v", export.Items[1])
	}

	again, err := ExportCharacterSafeboxState(snapshot)
	if err != nil {
		t.Fatalf("re-export character safebox state: %v", err)
	}
	if len(again.Items) != len(export.Items) || again.Items[0] != export.Items[0] || again.Items[1] != export.Items[1] {
		t.Fatalf("expected deterministic export, first=%#v again=%#v", export.Items, again.Items)
	}
	if again.Passwords[0].Money != 1500 || again.Passwords[1].Money != 0 {
		t.Fatalf("expected deterministic money projection, got %#v", again.Passwords)
	}
}

func TestExportCharacterSafeboxStateRejectsInvalidSnapshot(t *testing.T) {
	_, err := ExportCharacterSafeboxState(Snapshot{Characters: []CharacterRow{{
		Login:       "Alpha",
		CharacterID: 7,
		Cells:       []Cell{{Cell: 15, ID: 1, Vnum: 27001, Count: 1}},
	}}})
	if err == nil {
		t.Fatal("expected invalid cell to fail closed")
	}
}

func TestFileStoreAndMemoryStoreExportCharacterSafeboxState(t *testing.T) {
	snapshot := Snapshot{Characters: []CharacterRow{{
		Login:       "Alpha",
		CharacterID: 7,
		Password:    "pass01",
		Cells:       []Cell{{Cell: 0, ID: 42, Vnum: 27001, Count: 3}},
	}}}

	memory := NewMemoryStore()
	if err := memory.Save(snapshot); err != nil {
		t.Fatalf("save memory safebox snapshot: %v", err)
	}
	memoryExport, err := memory.ExportCharacterSafeboxState()
	if err != nil {
		t.Fatalf("memory export: %v", err)
	}
	if len(memoryExport.Passwords) != 1 || len(memoryExport.Items) != 1 || memoryExport.Items[0].ID != 42 {
		t.Fatalf("unexpected memory export: %#v", memoryExport)
	}

	emptyMemory := NewMemoryStore()
	emptyExport, err := emptyMemory.ExportCharacterSafeboxState()
	if err != nil {
		t.Fatalf("empty memory export: %v", err)
	}
	if emptyExport.MigrationVersion != CharacterSafeboxStateMigrationVersion || len(emptyExport.Passwords) != 0 || len(emptyExport.Items) != 0 {
		t.Fatalf("unexpected empty memory export: %#v", emptyExport)
	}

	path := filepath.Join(t.TempDir(), "safebox.json")
	store := NewFileStore(path)
	if err := store.Save(snapshot); err != nil {
		t.Fatalf("save file safebox snapshot: %v", err)
	}
	fileExport, err := store.ExportCharacterSafeboxState()
	if err != nil {
		t.Fatalf("file export: %v", err)
	}
	if fileExport.MigrationVersion != CharacterSafeboxStateMigrationVersion || len(fileExport.Items) != 1 || fileExport.Passwords[0].Password != "pass01" {
		t.Fatalf("unexpected file export: %#v", fileExport)
	}

	missing := NewFileStore(filepath.Join(t.TempDir(), "missing.json"))
	missingExport, err := missing.ExportCharacterSafeboxState()
	if err != nil {
		t.Fatalf("missing file export: %v", err)
	}
	if len(missingExport.Passwords) != 0 || len(missingExport.Items) != 0 {
		t.Fatalf("unexpected missing export: %#v", missingExport)
	}
}

func TestQuarantineCharacterSafeboxStateExportCanonicalizesAndRejectsDrift(t *testing.T) {
	export := CharacterSafeboxStateExport{
		MigrationVersion: CharacterSafeboxStateMigrationVersion,
		MigrationName:    CharacterSafeboxStateMigrationName,
		Passwords: []CharacterSafeboxPasswordRow{
			{CharacterID: 9, Login: "Beta", Password: "", Money: 0},
			{CharacterID: 7, Login: "Alpha", Password: "secret", Money: 2500},
		},
		Items: []CharacterSafeboxItemRow{
			{ID: 1002, CharacterID: 7, Login: "Alpha", Cell: 1, Vnum: 27002, Count: 1, HasSockets: true, HasAttributes: true},
			{ID: 1001, CharacterID: 7, Login: "Alpha", Cell: 0, Vnum: 27001, Count: 2, Locked: true, HasSockets: true, Socket0: 1, Socket2: 7, HasAttributes: true, Attr0Type: 1, Attr0Value: 25, Attr1Type: 4, Attr1Value: -5},
		},
	}

	quarantined, summary, err := QuarantineCharacterSafeboxStateExport(export)
	if err != nil {
		t.Fatalf("quarantine export: %v", err)
	}
	if summary.CharacterCount != 2 || summary.PasswordCount != 2 || summary.ItemCount != 2 {
		t.Fatalf("unexpected quarantine summary: %#v", summary)
	}
	if quarantined.Passwords[0].CharacterID != 7 || quarantined.Items[0].Cell != 0 {
		t.Fatalf("expected canonical ordering, got %#v", quarantined)
	}
	if quarantined.Passwords[0].Money != 2500 || quarantined.Passwords[1].Money != 0 {
		t.Fatalf("expected money to survive quarantine, got %#v", quarantined.Passwords)
	}
	if !quarantined.Items[0].HasSockets || quarantined.Items[0].Socket0 != 1 || quarantined.Items[0].Socket2 != 7 {
		t.Fatalf("expected active sockets to survive quarantine, got %#v", quarantined.Items[0])
	}
	if !quarantined.Items[0].HasAttributes || quarantined.Items[0].Attr0Type != 1 || quarantined.Items[0].Attr0Value != 25 || quarantined.Items[0].Attr1Type != 4 || quarantined.Items[0].Attr1Value != -5 {
		t.Fatalf("expected active attributes to survive quarantine, got %#v", quarantined.Items[0])
	}
	if !quarantined.Items[1].HasSockets || quarantined.Items[1].Socket0 != 0 || quarantined.Items[1].Socket1 != 0 || quarantined.Items[1].Socket2 != 0 {
		t.Fatalf("expected explicit-zero sockets to survive quarantine, got %#v", quarantined.Items[1])
	}
	if !quarantined.Items[1].HasAttributes || quarantined.Items[1].Attr0Type != 0 || quarantined.Items[1].Attr0Value != 0 {
		t.Fatalf("expected explicit-zero attributes to survive quarantine, got %#v", quarantined.Items[1])
	}
	if _, err := ValidateCharacterSafeboxStateExport(quarantined); err != nil {
		t.Fatalf("validate quarantined export: %v", err)
	}

	badVersion := export
	badVersion.MigrationVersion = 15
	if _, _, err := QuarantineCharacterSafeboxStateExport(badVersion); err == nil {
		t.Fatal("expected migration tip mismatch to fail closed")
	}

	badName := export
	badName.MigrationName = "character_safebox_money"
	if _, _, err := QuarantineCharacterSafeboxStateExport(badName); err == nil {
		t.Fatal("expected migration name tip mismatch to fail closed")
	}

	badMoney := export
	badMoney.Passwords = append([]CharacterSafeboxPasswordRow{}, export.Passwords...)
	badMoney.Passwords[1] = CharacterSafeboxPasswordRow{CharacterID: 7, Login: "Alpha", Password: "secret", Money: -1}
	if _, _, err := QuarantineCharacterSafeboxStateExport(badMoney); err == nil {
		t.Fatal("expected negative money to fail closed")
	}

	orphanItem := export
	orphanItem.Items = append(append([]CharacterSafeboxItemRow{}, export.Items...), CharacterSafeboxItemRow{
		ID: 2001, CharacterID: 99, Login: "Ghost", Cell: 0, Vnum: 27001, Count: 1,
	})
	if _, _, err := QuarantineCharacterSafeboxStateExport(orphanItem); err == nil {
		t.Fatal("expected orphan item character_id to fail closed")
	}

	badSockets := export
	badSockets.Items = append([]CharacterSafeboxItemRow{}, export.Items...)
	badSockets.Items[0] = CharacterSafeboxItemRow{
		ID: 1001, CharacterID: 7, Login: "Alpha", Cell: 0, Vnum: 27001, Count: 2, Locked: true, Socket0: 1,
	}
	if _, _, err := QuarantineCharacterSafeboxStateExport(badSockets); err == nil {
		t.Fatal("expected non-zero sockets without has_sockets to fail closed")
	}

	badAttributes := export
	badAttributes.Items = append([]CharacterSafeboxItemRow{}, export.Items...)
	badAttributes.Items[0] = CharacterSafeboxItemRow{
		ID: 1001, CharacterID: 7, Login: "Alpha", Cell: 0, Vnum: 27001, Count: 2, Locked: true, Attr0Type: 1, Attr0Value: 25,
	}
	if _, _, err := QuarantineCharacterSafeboxStateExport(badAttributes); err == nil {
		t.Fatal("expected non-zero attributes without has_attributes to fail closed")
	}
}

// sharedLoginSafeboxSnapshot is a valid snapshot of two characters of the same
// account (login) with their own passwords, money and distinct item identities.
func sharedLoginSafeboxSnapshot() Snapshot {
	activeAttrs := inventory.AttributeValues{{Type: 1, Value: 25}, {Type: 4, Value: -5}}
	zeroAttrs := inventory.AttributeValues{}
	return Snapshot{Characters: []CharacterRow{{
		Login:       "Alpha",
		CharacterID: 9,
		Password:    "pass02",
		Money:       40,
		Cells:       []Cell{{Cell: 3, ID: 2001, Vnum: 50011, Count: 4}},
	}, {
		Login:       "Alpha",
		CharacterID: 7,
		Password:    "secret",
		Money:       2500,
		Cells: []Cell{
			{Cell: 1, ID: 1002, Vnum: 27002, Count: 1, HasSockets: true, HasAttributes: true, Attributes: &zeroAttrs},
			{Cell: 0, ID: 1001, Vnum: 27001, Count: 2, Locked: true, HasSockets: true, Socket0: 1, Socket2: 7, HasAttributes: true, Attributes: &activeAttrs},
		},
	}}}
}

func cloneSafeboxStateExport(export CharacterSafeboxStateExport) CharacterSafeboxStateExport {
	export.CharacterIDs = append([]uint32(nil), export.CharacterIDs...)
	export.Passwords = append([]CharacterSafeboxPasswordRow{}, export.Passwords...)
	export.Items = append([]CharacterSafeboxItemRow{}, export.Items...)
	return export
}

func TestQuarantineCharacterSafeboxStateExportAcceptsCharactersSharingLogin(t *testing.T) {
	export, err := ExportCharacterSafeboxState(sharedLoginSafeboxSnapshot())
	if err != nil {
		t.Fatalf("export shared-login snapshot: %v", err)
	}
	if len(export.Passwords) != 2 || len(export.Items) != 3 {
		t.Fatalf("unexpected shared-login export rows: %#v", export)
	}
	if export.Passwords[0].CharacterID != 7 || export.Passwords[1].CharacterID != 9 {
		t.Fatalf("expected export passwords ordered by character_id within the login, got %#v", export.Passwords)
	}

	wantPasswords := []CharacterSafeboxPasswordRow{
		{CharacterID: 7, Login: "Alpha", Password: "secret", Money: 2500},
		{CharacterID: 9, Login: "Alpha", Password: "pass02", Money: 40},
	}

	reversed := cloneSafeboxStateExport(export)
	reversed.Passwords[0], reversed.Passwords[1] = reversed.Passwords[1], reversed.Passwords[0]
	reversed.Items[0], reversed.Items[2] = reversed.Items[2], reversed.Items[0]

	for _, candidate := range []struct {
		name   string
		export CharacterSafeboxStateExport
	}{
		{name: "exported order", export: export},
		{name: "reversed rows", export: reversed},
	} {
		t.Run(candidate.name, func(t *testing.T) {
			quarantined, summary, err := QuarantineCharacterSafeboxStateExport(candidate.export)
			if err != nil {
				t.Fatalf("quarantine shared-login export: %v", err)
			}
			if summary.CharacterCount != 2 || summary.PasswordCount != 2 || summary.ItemCount != 3 {
				t.Fatalf("unexpected shared-login summary: %#v", summary)
			}
			if !reflect.DeepEqual(summary.CharacterIDs, []uint32{7, 9}) || !reflect.DeepEqual(summary.Logins, []string{"Alpha"}) {
				t.Fatalf("expected both characters under one shared login, got %#v", summary)
			}
			if !reflect.DeepEqual(quarantined.CharacterIDs, []uint32{7, 9}) {
				t.Fatalf("expected both character ids in the replace scope, got %#v", quarantined.CharacterIDs)
			}
			if !reflect.DeepEqual(quarantined.Passwords, wantPasswords) {
				t.Fatalf("expected both password rows with their money, got %#v", quarantined.Passwords)
			}
			if !reflect.DeepEqual(quarantined.Items, export.Items) {
				t.Fatalf("expected canonical item rows for both characters, got %#v want %#v", quarantined.Items, export.Items)
			}
			if quarantined.Items[0].ID != 1001 || quarantined.Items[1].ID != 1002 || quarantined.Items[2].ID != 2001 || quarantined.Items[2].CharacterID != 9 {
				t.Fatalf("expected item identities to survive under their own character, got %#v", quarantined.Items)
			}
			revalidated, err := ValidateCharacterSafeboxStateExport(quarantined)
			if err != nil {
				t.Fatalf("validate quarantined shared-login export: %v", err)
			}
			if !reflect.DeepEqual(revalidated, summary) {
				t.Fatalf("expected stable summary after re-validation, got %#v want %#v", revalidated, summary)
			}
		})
	}
	if reversed.Passwords[0].CharacterID != 9 {
		t.Fatalf("expected quarantine not to mutate the supplied export, got %#v", reversed.Passwords)
	}
}

func TestQuarantineCharacterSafeboxStateExportKeepsRejectingIdentityDriftForSharedLogin(t *testing.T) {
	base, err := ExportCharacterSafeboxState(sharedLoginSafeboxSnapshot())
	if err != nil {
		t.Fatalf("export shared-login snapshot: %v", err)
	}
	if _, _, err := QuarantineCharacterSafeboxStateExport(base); err != nil {
		t.Errorf("unmodified shared-login export must be accepted, got %v", err)
	}

	cases := []struct {
		name    string
		mutate  func(export *CharacterSafeboxStateExport)
		wantErr string
	}{
		{
			name: "character id bound to two logins in password rows",
			mutate: func(export *CharacterSafeboxStateExport) {
				export.Passwords = append(export.Passwords, CharacterSafeboxPasswordRow{CharacterID: 9, Login: "Beta"})
			},
			wantErr: "character_id 9 maps to both",
		},
		{
			name: "item row login differs from its character password row",
			mutate: func(export *CharacterSafeboxStateExport) {
				export.Items[2].Login = "Beta"
			},
			wantErr: "character_id 9 maps to both",
		},
		{
			name: "same login spelled two ways across characters",
			mutate: func(export *CharacterSafeboxStateExport) {
				export.Passwords[1].Login = "alpha"
				export.Items[2].Login = "alpha"
			},
			wantErr: "differ only by letter case",
		},
		{
			name: "item row for a character without a password row",
			mutate: func(export *CharacterSafeboxStateExport) {
				export.Items = append(export.Items, CharacterSafeboxItemRow{ID: 3001, CharacterID: 11, Login: "Alpha", Cell: 0, Vnum: 27001, Count: 1})
			},
			wantErr: "item for unknown character_id=11",
		},
		{
			name: "repeated password row",
			mutate: func(export *CharacterSafeboxStateExport) {
				export.Passwords = append(export.Passwords, export.Passwords[1])
			},
			wantErr: "duplicate character_id=9 password row",
		},
		{
			name: "repeated cell within one character",
			mutate: func(export *CharacterSafeboxStateExport) {
				export.Items = append(export.Items, CharacterSafeboxItemRow{ID: 2002, CharacterID: 9, Login: "Alpha", Cell: 3, Vnum: 50011, Count: 1})
			},
			wantErr: "duplicate character_id=9 cell=3",
		},
		{
			name: "repeated item identity within one character",
			mutate: func(export *CharacterSafeboxStateExport) {
				export.Items = append(export.Items, CharacterSafeboxItemRow{ID: 2001, CharacterID: 9, Login: "Alpha", Cell: 4, Vnum: 50011, Count: 1})
			},
			wantErr: "duplicate item id=2001",
		},
		{
			name: "repeated item identity across characters while the SQL primary key is global",
			mutate: func(export *CharacterSafeboxStateExport) {
				export.Items = append(export.Items, CharacterSafeboxItemRow{ID: 1001, CharacterID: 9, Login: "Alpha", Cell: 4, Vnum: 50011, Count: 1})
			},
			wantErr: "duplicate item id=1001",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			candidate := cloneSafeboxStateExport(base)
			tc.mutate(&candidate)
			_, _, err := QuarantineCharacterSafeboxStateExport(candidate)
			if err == nil {
				t.Fatalf("expected %q to fail closed", tc.name)
			}
			if !errors.Is(err, ErrInvalidCharacterSafeboxStateExport) {
				t.Fatalf("expected ErrInvalidCharacterSafeboxStateExport, got %v", err)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected rejection for %q, got %v", tc.wantErr, err)
			}
		})
	}

	// The file stores accept the same item identity under two characters, but
	// the SQL export keeps rejecting it while character_safebox_items.id is the
	// table primary key.
	sharedIdentity := Snapshot{Characters: []CharacterRow{
		{Login: "Alpha", CharacterID: 7, Cells: []Cell{{Cell: 0, ID: 1, Vnum: 27001, Count: 1}}},
		{Login: "Alpha", CharacterID: 9, Cells: []Cell{{Cell: 0, ID: 1, Vnum: 27001, Count: 1}}},
	}}
	sharedExport, err := ExportCharacterSafeboxState(sharedIdentity)
	if err != nil {
		t.Fatalf("export snapshot with an identity shared across characters: %v", err)
	}
	if _, _, err := QuarantineCharacterSafeboxStateExport(sharedExport); err == nil || !strings.Contains(err.Error(), "duplicate item id=1") {
		t.Fatalf("expected the global item identity rejection to stay, got %v", err)
	}
}
