package minimal

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	dbmigrations "github.com/MikelCalvo/go-metin2-server/db/migrations"
	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/interactionstore"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	itemcatalog "github.com/MikelCalvo/go-metin2-server/internal/itemstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	"github.com/MikelCalvo/go-metin2-server/internal/player"
	authproto "github.com/MikelCalvo/go-metin2-server/internal/proto/auth"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	"github.com/MikelCalvo/go-metin2-server/internal/proto/control"
	"github.com/MikelCalvo/go-metin2-server/internal/proto/frame"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	loginproto "github.com/MikelCalvo/go-metin2-server/internal/proto/login"
	movep "github.com/MikelCalvo/go-metin2-server/internal/proto/move"
	quickslotproto "github.com/MikelCalvo/go-metin2-server/internal/proto/quickslot"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/queststate"
	"github.com/MikelCalvo/go-metin2-server/internal/safeboxstore"
	"github.com/MikelCalvo/go-metin2-server/internal/service"
	"github.com/MikelCalvo/go-metin2-server/internal/session"
	"github.com/MikelCalvo/go-metin2-server/internal/staticstore"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

type staticItemTemplateStore struct {
	snapshot itemcatalog.Snapshot
}

func TestGameRuntimeRestoreAccountStoreRestoresValidatedBackup(t *testing.T) {
	source := accountstore.NewFileStore(t.TempDir())
	if err := source.Save(accountstore.Account{Login: "mkmk", Empire: 2, Characters: []loginticket.Character{{ID: 1, Name: "MkmkWar"}}}); err != nil {
		t.Fatalf("save source account: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "backup")
	if err := source.BackupTo(backupDir); err != nil {
		t.Fatalf("create validated backup: %v", err)
	}
	active := accountstore.NewFileStore(filepath.Join(t.TempDir(), "active"))
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, nil, active)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.RestoreAccountStore(backupDir)
	if err != nil {
		t.Fatalf("restore account store: %v", err)
	}
	want := accountstore.SnapshotSummary{AccountCount: 1, CharacterCount: 1, Logins: []string{"mkmk"}}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected restore summary: got %#v want %#v", summary, want)
	}
	got, err := active.Load("mkmk")
	if err != nil {
		t.Fatalf("load restored account: %v", err)
	}
	if got.Login != "mkmk" || len(got.Characters) != 1 || got.Characters[0].Name != "MkmkWar" {
		t.Fatalf("unexpected restored account: %#v", got)
	}
}

func TestGameRuntimeRestoreAccountStoreRejectsLiveSessionsWithoutMutation(t *testing.T) {
	source := accountstore.NewFileStore(t.TempDir())
	if err := source.Save(accountstore.Account{Login: "restored", Empire: 2, Characters: []loginticket.Character{{ID: 1, Name: "RestoredWar"}}}); err != nil {
		t.Fatalf("save source account: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "backup")
	if err := source.BackupTo(backupDir); err != nil {
		t.Fatalf("create validated backup: %v", err)
	}

	ticketStore := loginticket.NewFileStore(t.TempDir())
	active := accountstore.NewFileStore(filepath.Join(t.TempDir(), "active"))
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, active)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}
	owner := peerVisibilityCharacter("LiveAccountGuard", 0x01030703, 0x02040703, 1100, 2100, 0, 101, 201)
	issuePeerTicket(t, ticketStore, "account-live-restore", 0x70707003, owner)
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "account-live-restore", 0x70707003)
	defer closeSessionFlow(t, flow)

	_, err = runtime.RestoreAccountStore(backupDir)
	if !errors.Is(err, ErrAccountStoreRestoreLiveSessions) {
		t.Fatalf("expected live-session account restore guard, got %v", err)
	}
	summary, err := active.Validate()
	if err != nil {
		t.Fatalf("validate active account store after rejected live restore: %v", err)
	}
	want := accountstore.SnapshotSummary{AccountCount: 1, CharacterCount: 2, Logins: []string{"account-live-restore"}}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("expected live-session restore guard to leave active account store unchanged, got %#v want %#v", summary, want)
	}
	if _, err := active.Load("restored"); !errors.Is(err, accountstore.ErrAccountNotFound) {
		t.Fatalf("expected backup account not to be restored over active live state, got %v", err)
	}
}

func TestGameRuntimeBackupLoginTicketStoreCopiesValidatedTickets(t *testing.T) {
	tickets := loginticket.NewFileStore(t.TempDir())
	issuedAt := time.Date(2026, 8, 18, 10, 0, 0, 0, time.UTC)
	if err := tickets.Issue(loginticket.Ticket{Login: "zeta", LoginKey: 0x02000000, Empire: 3, IssuedAt: issuedAt.Add(time.Hour), Characters: []loginticket.Character{{ID: 3, Name: "ZetaWar"}}}); err != nil {
		t.Fatalf("issue zeta ticket: %v", err)
	}
	if err := tickets.Issue(loginticket.Ticket{Login: "alpha", LoginKey: 0x01000000, Empire: 1, IssuedAt: issuedAt, Characters: []loginticket.Character{{ID: 1, Name: "AlphaWar"}, {ID: 2, Name: "AlphaNinja"}}}); err != nil {
		t.Fatalf("issue alpha ticket: %v", err)
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, tickets, accountstore.NewFileStore(t.TempDir()))
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	backupDir := filepath.Join(t.TempDir(), "login-ticket-backup")
	summary, err := runtime.BackupLoginTicketStore(backupDir)
	if err != nil {
		t.Fatalf("backup login ticket store: %v", err)
	}
	want := loginticket.SnapshotSummary{
		TicketCount:    2,
		CharacterCount: 3,
		Logins:         []string{"alpha", "zeta"},
		LoginKeys:      []uint32{0x01000000, 0x02000000},
		OldestIssuedAt: minimalTimePtr(issuedAt),
		NewestIssuedAt: minimalTimePtr(issuedAt.Add(time.Hour)),
	}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected backup summary: got %#v want %#v", summary, want)
	}
}

func TestGameRuntimeValidateLoginTicketStoreBackupDryRunsRestoreSource(t *testing.T) {
	source := loginticket.NewFileStore(t.TempDir())
	issuedAt := time.Date(2026, 8, 18, 10, 0, 0, 0, time.UTC)
	if err := source.Issue(loginticket.Ticket{Login: "mkmk", LoginKey: 0x01020304, Empire: 2, IssuedAt: issuedAt, Characters: []loginticket.Character{{ID: 1, Name: "MkmkWar"}}}); err != nil {
		t.Fatalf("issue source ticket: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "login-ticket-backup")
	if err := source.BackupTo(backupDir); err != nil {
		t.Fatalf("create validated backup: %v", err)
	}
	active := loginticket.NewFileStore(filepath.Join(t.TempDir(), "active"))
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, active, accountstore.NewFileStore(t.TempDir()))
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.ValidateLoginTicketStoreBackup(backupDir)
	if err != nil {
		t.Fatalf("validate login ticket backup: %v", err)
	}
	want := loginticket.SnapshotSummary{
		TicketCount:    1,
		CharacterCount: 1,
		Logins:         []string{"mkmk"},
		LoginKeys:      []uint32{0x01020304},
		OldestIssuedAt: minimalTimePtr(issuedAt),
		NewestIssuedAt: minimalTimePtr(issuedAt),
	}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected validate backup summary: got %#v want %#v", summary, want)
	}
	if got, err := active.List(); err != nil || len(got) != 0 {
		t.Fatalf("expected dry-run validate not to mutate active ticket store, got %#v err=%v", got, err)
	}
}

func TestGameRuntimeRestoreLoginTicketStoreRestoresValidatedBackup(t *testing.T) {
	source := loginticket.NewFileStore(t.TempDir())
	issuedAt := time.Date(2026, 8, 18, 10, 0, 0, 0, time.UTC)
	ticket := loginticket.Ticket{Login: "mkmk", LoginKey: 0x01020304, Empire: 2, IssuedAt: issuedAt, Characters: []loginticket.Character{{ID: 1, Name: "MkmkWar"}}}
	if err := source.Issue(ticket); err != nil {
		t.Fatalf("issue source ticket: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "login-ticket-backup")
	if err := source.BackupTo(backupDir); err != nil {
		t.Fatalf("create validated backup: %v", err)
	}
	active := loginticket.NewFileStore(filepath.Join(t.TempDir(), "active"))
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, active, accountstore.NewFileStore(t.TempDir()))
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.RestoreLoginTicketStore(backupDir)
	if err != nil {
		t.Fatalf("restore login ticket store: %v", err)
	}
	want := loginticket.SnapshotSummary{
		TicketCount:    1,
		CharacterCount: 1,
		Logins:         []string{"mkmk"},
		LoginKeys:      []uint32{0x01020304},
		OldestIssuedAt: minimalTimePtr(issuedAt),
		NewestIssuedAt: minimalTimePtr(issuedAt),
	}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected restore summary: got %#v want %#v", summary, want)
	}
	got, err := active.Load("mkmk", 0x01020304)
	if err != nil {
		t.Fatalf("load restored ticket: %v", err)
	}
	ticket.Characters[0].NormalizeItemState()
	if !reflect.DeepEqual(got, ticket) {
		t.Fatalf("unexpected restored ticket:\n got: %#v\nwant: %#v", got, ticket)
	}
}

func TestGameRuntimeRestoreLoginTicketStoreRejectsLiveSessionsWithoutMutation(t *testing.T) {
	source := loginticket.NewFileStore(t.TempDir())
	if err := source.Issue(loginticket.Ticket{Login: "restored", LoginKey: 0x0abcdef0, Empire: 2, IssuedAt: time.Now().UTC(), Characters: []loginticket.Character{{ID: 1, Name: "RestoredWar"}}}); err != nil {
		t.Fatalf("issue source ticket: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "login-ticket-backup")
	if err := source.BackupTo(backupDir); err != nil {
		t.Fatalf("create validated backup: %v", err)
	}

	ticketStore := loginticket.NewFileStore(t.TempDir())
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accountstore.NewFileStore(t.TempDir()))
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}
	owner := peerVisibilityCharacter("LiveTicketGuard", 0x01030704, 0x02040704, 1100, 2100, 0, 101, 201)
	issuePeerTicket(t, ticketStore, "ticket-live-restore", 0x70707004, owner)
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "ticket-live-restore", 0x70707004)
	defer closeSessionFlow(t, flow)

	before, err := ticketStore.Validate()
	if err != nil {
		t.Fatalf("validate active ticket store before rejected live restore: %v", err)
	}

	_, err = runtime.RestoreLoginTicketStore(backupDir)
	if !errors.Is(err, ErrLoginTicketStoreRestoreLiveSessions) {
		t.Fatalf("expected live-session login ticket restore guard, got %v", err)
	}
	summary, err := ticketStore.Validate()
	if err != nil {
		t.Fatalf("validate active ticket store after rejected live restore: %v", err)
	}
	if !reflect.DeepEqual(summary, before) {
		t.Fatalf("expected live-session restore guard to leave active ticket store unchanged, got %#v want %#v", summary, before)
	}
	if _, err := ticketStore.Load("restored", 0x0abcdef0); !errors.Is(err, loginticket.ErrTicketNotFound) {
		t.Fatalf("expected backup ticket not to be restored over live state, got %v", err)
	}
}

func TestGameRuntimeAccountCharacterRosterExportProjectsCommittedSnapshots(t *testing.T) {
	accountStore := accountstore.NewFileStore(t.TempDir())
	if err := accountStore.Save(accountstore.Account{Login: "Alpha", Empire: 1, Characters: []loginticket.Character{{ID: 7, Name: "AlphaWar", Level: 1, MapIndex: 1}}}); err != nil {
		t.Fatalf("save account snapshot: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(t.TempDir()),
		accountStore,
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	export, err := runtime.ExportAccountCharacterRoster()
	if err != nil {
		t.Fatalf("runtime account/character roster export: %v", err)
	}
	if export.MigrationVersion != accountstore.AccountCharacterRosterMigrationVersion || export.MigrationName != accountstore.AccountCharacterRosterMigrationName {
		t.Fatalf("unexpected migration boundary: %#v", export)
	}
	if len(export.Accounts) != 1 || export.Accounts[0].Login != "Alpha" || export.Accounts[0].LoginNormalized != "alpha" {
		t.Fatalf("unexpected account export rows: %#v", export.Accounts)
	}
	if len(export.Characters) != 1 || export.Characters[0].Name != "AlphaWar" || export.Characters[0].AccountID != export.Accounts[0].ID || export.Characters[0].Slot != 0 {
		t.Fatalf("unexpected character export rows: %#v", export.Characters)
	}
}

func TestGameRuntimeExportsAccountCharacterStateThroughMemoryStoreSeam(t *testing.T) {
	accountStore := accountstore.NewMemoryStore()
	character := loginticket.Character{
		ID:       7,
		Name:     "AlphaWar",
		Level:    1,
		MapIndex: 1,
		Inventory: []inventory.ItemInstance{
			{ID: 1001, Vnum: 27001, Count: 2, Slot: 8},
		},
		Equipment: []inventory.ItemInstance{
			{ID: 2001, Vnum: 19, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotWeapon},
		},
		Quickslots: []loginticket.Quickslot{
			{Position: 2, Type: quickslotproto.TypeItem, Slot: 8},
		},
	}
	character.Points[0] = 12
	character.Points[254] = 99
	if err := accountStore.Save(accountstore.Account{Login: "Alpha", Empire: 1, Characters: []loginticket.Character{character}}); err != nil {
		t.Fatalf("save memory account snapshot: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(t.TempDir()),
		accountStore,
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	roster, err := runtime.ExportAccountCharacterRoster()
	if err != nil {
		t.Fatalf("runtime memory roster export: %v", err)
	}
	if len(roster.Accounts) != 1 || roster.Accounts[0].Login != "Alpha" || len(roster.Characters) != 1 || roster.Characters[0].Name != "AlphaWar" {
		t.Fatalf("unexpected memory roster export: %#v", roster)
	}

	items, err := runtime.ExportCharacterItemState()
	if err != nil {
		t.Fatalf("runtime memory item-state export: %v", err)
	}
	if len(items.InventoryItems) != 1 || items.InventoryItems[0].ID != 1001 || len(items.EquipmentItems) != 1 || len(items.Quickslots) != 1 {
		t.Fatalf("unexpected memory item-state export: %#v", items)
	}

	points, err := runtime.ExportCharacterPointState()
	if err != nil {
		t.Fatalf("runtime memory point-state export: %v", err)
	}
	if len(points.Points) != 255 || points.Points[0].Value != 12 || points.Points[254].Value != 99 {
		t.Fatalf("unexpected memory point-state export: %#v", points)
	}
}

func TestGameRuntimeExportsCharacterQuestStateThroughMemoryStoreSeam(t *testing.T) {
	accountStore := accountstore.NewMemoryStore()
	if err := accountStore.Save(accountstore.Account{
		Login:  "Alpha",
		Empire: 1,
		Characters: []loginticket.Character{{
			ID:       7,
			Name:     "QuestHero",
			Level:    1,
			MapIndex: 1,
		}},
	}); err != nil {
		t.Fatalf("save memory account snapshot: %v", err)
	}

	questStore := queststate.NewMemoryStore()
	if err := questStore.Save(queststate.Snapshot{Flags: []queststate.Flag{{
		Character: "QuestHero",
		QuestRef:  "quest:first_steps",
		Name:      "step",
		Value:     2,
	}}}); err != nil {
		t.Fatalf("save memory quest-state snapshot: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemAndQuestStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(t.TempDir()),
		accountStore,
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		questStore,
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	export, err := runtime.ExportCharacterQuestState()
	if err != nil {
		t.Fatalf("runtime memory quest-state export: %v", err)
	}
	if export.MigrationVersion != queststate.CharacterQuestStateMigrationVersion || export.MigrationName != queststate.CharacterQuestStateMigrationName {
		t.Fatalf("unexpected migration boundary: %#v", export)
	}
	if len(export.Flags) != 1 || export.Flags[0].CharacterID != 7 || export.Flags[0].Character != "QuestHero" || export.Flags[0].QuestRef != "quest:first_steps" || export.Flags[0].Flag != "step" || export.Flags[0].Value != 2 {
		t.Fatalf("unexpected memory quest-state export rows: %#v", export.Flags)
	}
	if _, err := queststate.ValidateCharacterQuestStateExport(export); err != nil {
		t.Fatalf("quarantine memory quest-state export: %v", err)
	}
}

func TestGameRuntimeExportsCharacterSafeboxStateThroughMemoryStoreSeam(t *testing.T) {
	runtime, err := newGameRuntimeWithAccountStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewMemoryStore(),
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	safeboxStore := safeboxstore.NewMemoryStore()
	if err := safeboxStore.Save(safeboxstore.Snapshot{Characters: []safeboxstore.CharacterRow{{
		Login:       "Alpha",
		CharacterID: 7,
		Password:    "secret",
		Cells:       []safeboxstore.Cell{{Cell: 0, ID: 1001, Vnum: 27001, Count: 2}},
	}}}); err != nil {
		t.Fatalf("save memory safebox snapshot: %v", err)
	}
	runtime.safeboxStore = safeboxStore

	export, err := runtime.ExportCharacterSafeboxState()
	if err != nil {
		t.Fatalf("runtime memory safebox-state export: %v", err)
	}
	if export.MigrationVersion != safeboxstore.CharacterSafeboxStateMigrationVersion || export.MigrationName != safeboxstore.CharacterSafeboxStateMigrationName {
		t.Fatalf("unexpected migration boundary: %#v", export)
	}
	if len(export.Passwords) != 1 || export.Passwords[0].CharacterID != 7 || export.Passwords[0].Login != "Alpha" || export.Passwords[0].Password != "secret" {
		t.Fatalf("unexpected memory safebox password rows: %#v", export.Passwords)
	}
	if len(export.Items) != 1 || export.Items[0].ID != 1001 || export.Items[0].Vnum != 27001 || export.Items[0].Count != 2 {
		t.Fatalf("unexpected memory safebox item rows: %#v", export.Items)
	}
	if _, err := safeboxstore.ValidateCharacterSafeboxStateExport(export); err != nil {
		t.Fatalf("quarantine memory safebox-state export: %v", err)
	}
}

func TestGameRuntimeCharacterItemStateExportProjectsCommittedSnapshots(t *testing.T) {
	accountStore := accountstore.NewFileStore(t.TempDir())
	character := loginticket.Character{
		ID:       7,
		Name:     "AlphaWar",
		Level:    1,
		MapIndex: 1,
		Inventory: []inventory.ItemInstance{
			{ID: 1001, Vnum: 27001, Count: 2, Slot: 8},
		},
		Equipment: []inventory.ItemInstance{
			{ID: 2001, Vnum: 19, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotWeapon},
		},
		Quickslots: []loginticket.Quickslot{
			{Position: 2, Type: quickslotproto.TypeItem, Slot: 8},
		},
	}
	if err := accountStore.Save(accountstore.Account{Login: "Alpha", Empire: 1, Characters: []loginticket.Character{character}}); err != nil {
		t.Fatalf("save account snapshot: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(t.TempDir()),
		accountStore,
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	export, err := runtime.ExportCharacterItemState()
	if err != nil {
		t.Fatalf("runtime character item-state export: %v", err)
	}
	if export.MigrationVersion != accountstore.CharacterItemStateMigrationVersion || export.MigrationName != accountstore.CharacterItemStateMigrationName {
		t.Fatalf("unexpected migration boundary: %#v", export)
	}
	if len(export.InventoryItems) != 1 || export.InventoryItems[0].ID != 1001 || export.InventoryItems[0].CharacterID != 7 {
		t.Fatalf("unexpected inventory export rows: %#v", export.InventoryItems)
	}
	if len(export.EquipmentItems) != 1 || export.EquipmentItems[0].EquipSlot != "weapon" || export.EquipmentItems[0].CharacterID != 7 {
		t.Fatalf("unexpected equipment export rows: %#v", export.EquipmentItems)
	}
	if len(export.Quickslots) != 1 || export.Quickslots[0].Position != 2 || export.Quickslots[0].CharacterID != 7 {
		t.Fatalf("unexpected quickslot export rows: %#v", export.Quickslots)
	}
}

func TestGameRuntimeCharacterPointStateExportProjectsCommittedSnapshots(t *testing.T) {
	accountStore := accountstore.NewFileStore(t.TempDir())
	character := loginticket.Character{
		ID:       7,
		Name:     "AlphaWar",
		Level:    1,
		MapIndex: 1,
	}
	character.Points[0] = 12
	character.Points[1] = -3
	character.Points[254] = 99
	if err := accountStore.Save(accountstore.Account{Login: "Alpha", Empire: 1, Characters: []loginticket.Character{character}}); err != nil {
		t.Fatalf("save account snapshot: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(t.TempDir()),
		accountStore,
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	export, err := runtime.ExportCharacterPointState()
	if err != nil {
		t.Fatalf("runtime character point-state export: %v", err)
	}
	if export.MigrationVersion != accountstore.CharacterPointStateMigrationVersion || export.MigrationName != accountstore.CharacterPointStateMigrationName {
		t.Fatalf("unexpected migration boundary: %#v", export)
	}
	if len(export.Points) != 255 {
		t.Fatalf("expected one fixed-width point vector, got %d rows", len(export.Points))
	}
	if export.Points[0].CharacterID != 7 || export.Points[0].PointIndex != 0 || export.Points[0].Value != 12 {
		t.Fatalf("unexpected first point row: %#v", export.Points[0])
	}
	if export.Points[1].CharacterID != 7 || export.Points[1].PointIndex != 1 || export.Points[1].Value != -3 {
		t.Fatalf("unexpected negative point row: %#v", export.Points[1])
	}
	if export.Points[254].CharacterID != 7 || export.Points[254].PointIndex != 254 || export.Points[254].Value != 99 {
		t.Fatalf("unexpected final point row: %#v", export.Points[254])
	}
}

func TestGameRuntimeAuthLoginTicketHandoffExportProjectsCommittedTickets(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	issuedAt := time.Date(2026, 8, 12, 9, 30, 0, 0, time.UTC)
	if err := ticketStore.Issue(loginticket.Ticket{Login: "Alpha", LoginKey: 0x01020304, Empire: 1, IssuedAt: issuedAt, Characters: []loginticket.Character{{ID: 7, Name: "AlphaWar", Level: 1, MapIndex: 1}}}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		ticketStore,
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	export, err := runtime.ExportAuthLoginTicketHandoff()
	if err != nil {
		t.Fatalf("runtime auth login-ticket handoff export: %v", err)
	}
	if export.MigrationVersion != loginticket.AuthLoginTicketHandoffMigrationVersion || export.MigrationName != loginticket.AuthLoginTicketHandoffMigrationName {
		t.Fatalf("unexpected migration boundary: %#v", export)
	}
	if len(export.Tickets) != 1 || export.Tickets[0].Login != "Alpha" || export.Tickets[0].LoginKey != 0x01020304 || export.Tickets[0].LoginNormalized != "alpha" || !export.Tickets[0].IssuedAt.Equal(issuedAt) {
		t.Fatalf("unexpected ticket export rows: %#v", export.Tickets)
	}
	if !strings.Contains(export.Tickets[0].CharactersSnapshotJSON, `"name":"AlphaWar"`) {
		t.Fatalf("expected characters snapshot JSON to preserve selected character payload, got %s", export.Tickets[0].CharactersSnapshotJSON)
	}
}

func TestGameRuntimeExportsAuthLoginTicketHandoffThroughMemoryStoreSeam(t *testing.T) {
	ticketStore := loginticket.NewMemoryStore()
	issuedAt := time.Date(2026, 8, 20, 9, 30, 0, 0, time.UTC)
	if err := ticketStore.Issue(loginticket.Ticket{Login: "Alpha", LoginKey: 0x01020304, Empire: 1, IssuedAt: issuedAt, Characters: []loginticket.Character{{ID: 7, Name: "AlphaWar", Level: 1, MapIndex: 1}}}); err != nil {
		t.Fatalf("issue memory login ticket: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		ticketStore,
		accountstore.NewMemoryStore(),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	export, err := runtime.ExportAuthLoginTicketHandoff()
	if err != nil {
		t.Fatalf("runtime memory auth login-ticket handoff export: %v", err)
	}
	if export.MigrationVersion != loginticket.AuthLoginTicketHandoffMigrationVersion || export.MigrationName != loginticket.AuthLoginTicketHandoffMigrationName {
		t.Fatalf("unexpected migration boundary: %#v", export)
	}
	if len(export.Tickets) != 1 || export.Tickets[0].Login != "Alpha" || export.Tickets[0].LoginKey != 0x01020304 || export.Tickets[0].LoginNormalized != "alpha" || !export.Tickets[0].IssuedAt.Equal(issuedAt) {
		t.Fatalf("unexpected memory ticket export rows: %#v", export.Tickets)
	}
	if !strings.Contains(export.Tickets[0].CharactersSnapshotJSON, `"name":"AlphaWar"`) {
		t.Fatalf("expected characters snapshot JSON to preserve selected character payload, got %s", export.Tickets[0].CharactersSnapshotJSON)
	}
	if _, err := loginticket.ValidateAuthLoginTicketHandoffExport(export); err != nil {
		t.Fatalf("quarantine memory auth login-ticket handoff export: %v", err)
	}
}

func TestGameRuntimeCharacterQuestStateExportProjectsCommittedSnapshots(t *testing.T) {
	accountStore := accountstore.NewFileStore(t.TempDir())
	if err := accountStore.Save(accountstore.Account{Login: "Alpha", Empire: 1, Characters: []loginticket.Character{{ID: 7, Name: "QuestHero", Level: 1, MapIndex: 1}}}); err != nil {
		t.Fatalf("save account snapshot: %v", err)
	}
	questStatePath := filepath.Join(t.TempDir(), "state", "quest-state.json")
	if err := queststate.NewFileStore(questStatePath).Save(queststate.Snapshot{Flags: []queststate.Flag{{Character: "QuestHero", QuestRef: "quest:first_steps", Name: "step", Value: 2}}}); err != nil {
		t.Fatalf("save quest state snapshot: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", QuestStateStorePath: questStatePath},
		loginticket.NewFileStore(t.TempDir()),
		accountStore,
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	export, err := runtime.ExportCharacterQuestState()
	if err != nil {
		t.Fatalf("runtime character quest-state export: %v", err)
	}
	if export.MigrationVersion != queststate.CharacterQuestStateMigrationVersion || export.MigrationName != queststate.CharacterQuestStateMigrationName {
		t.Fatalf("unexpected migration boundary: %#v", export)
	}
	if len(export.Flags) != 1 || export.Flags[0].CharacterID != 7 || export.Flags[0].Character != "QuestHero" || export.Flags[0].QuestRef != "quest:first_steps" || export.Flags[0].Flag != "step" || export.Flags[0].Value != 2 {
		t.Fatalf("unexpected quest-state export rows: %#v", export.Flags)
	}
}

func TestGameRuntimeCharacterQuestStateExportRejectsUnknownCharacter(t *testing.T) {
	accountStore := accountstore.NewFileStore(t.TempDir())
	if err := accountStore.Save(accountstore.Account{Login: "Alpha", Empire: 1, Characters: []loginticket.Character{{ID: 7, Name: "KnownHero", Level: 1, MapIndex: 1}}}); err != nil {
		t.Fatalf("save account snapshot: %v", err)
	}
	questStatePath := filepath.Join(t.TempDir(), "state", "quest-state.json")
	if err := queststate.NewFileStore(questStatePath).Save(queststate.Snapshot{Flags: []queststate.Flag{{Character: "MissingHero", QuestRef: "quest:first_steps", Name: "step", Value: 1}}}); err != nil {
		t.Fatalf("save quest state snapshot: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", QuestStateStorePath: questStatePath},
		loginticket.NewFileStore(t.TempDir()),
		accountStore,
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	_, err = runtime.ExportCharacterQuestState()
	if !errors.Is(err, queststate.ErrInvalidSnapshot) {
		t.Fatalf("expected unknown quest-state character to fail closed, got %v", err)
	}
}

func TestGameRuntimeItemTemplateStateExportProjectsCommittedSnapshot(t *testing.T) {
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "state", "item-templates.json"))
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{
		{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200, ShopBuyPrice: 50},
		{Vnum: 11200, Name: "Wooden Sword", Stackable: false, MaxCount: 1, EquipSlot: "weapon"},
	}}); err != nil {
		t.Fatalf("save item-template snapshot: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemStore,
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	export, err := runtime.ExportItemTemplateState()
	if err != nil {
		t.Fatalf("runtime item-template-state export: %v", err)
	}
	if export.MigrationVersion != itemcatalog.ItemTemplateStateMigrationVersion || export.MigrationName != itemcatalog.ItemTemplateStateMigrationName {
		t.Fatalf("unexpected migration boundary: %#v", export)
	}
	if len(export.Templates) != 2 || export.Templates[0].Vnum != 11200 || export.Templates[1].Vnum != 27001 {
		t.Fatalf("unexpected runtime item-template export rows: %#v", export.Templates)
	}
}

func TestGameRuntimeExportsItemTemplateStateThroughMemoryStoreSeam(t *testing.T) {
	itemStore := itemcatalog.NewMemoryStore()
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{
		{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200, ShopBuyPrice: 50},
		{
			Vnum:       11200,
			Name:       "Wooden Sword",
			Stackable:  false,
			MaxCount:   1,
			EquipSlot:  "weapon",
			Refineable: true,
			RefineInfo: &itemcatalog.RefineInfo{ResultVnum: 11201, Cost: 2500, Probability: 75, Materials: []itemcatalog.RefineMaterial{{Vnum: 27001, Count: 2}}},
		},
	}}); err != nil {
		t.Fatalf("save memory item-template snapshot: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewMemoryStore(),
		nil,
		nil,
		itemStore,
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	export, err := runtime.ExportItemTemplateState()
	if err != nil {
		t.Fatalf("runtime memory item-template-state export: %v", err)
	}
	if export.MigrationVersion != itemcatalog.ItemTemplateStateMigrationVersion || export.MigrationName != itemcatalog.ItemTemplateStateMigrationName {
		t.Fatalf("unexpected migration boundary: %#v", export)
	}
	if len(export.Templates) != 2 || export.Templates[0].Vnum != 11200 || export.Templates[1].Vnum != 27001 {
		t.Fatalf("unexpected memory item-template export rows: %#v", export.Templates)
	}
	if len(export.RefineInfos) != 1 || export.RefineInfos[0].Vnum != 11200 || export.RefineInfos[0].ResultVnum != 11201 {
		t.Fatalf("unexpected memory refine-info export rows: %#v", export.RefineInfos)
	}
	if len(export.RefineMaterials) != 1 || export.RefineMaterials[0].ItemVnum != 27001 || export.RefineMaterials[0].Count != 2 {
		t.Fatalf("unexpected memory refine-material export rows: %#v", export.RefineMaterials)
	}
	if _, err := itemcatalog.ValidateItemTemplateStateExport(export); err != nil {
		t.Fatalf("quarantine memory item-template-state export: %v", err)
	}
}

func TestGameRuntimeBootstrapGroundItemStateExportProjectsPendingGroundHandles(t *testing.T) {
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), accountstore.NewFileStore(t.TempDir()))
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}
	owner := peerVisibilityCharacter("GroundExportOwner", 0x010301ad, 0x020401ad, 1200, 2200, 0, 101, 201)
	ownerID, _ := runtime.sharedWorld.Join(owner, newPendingServerFrames(), nil)
	if ownerID == 0 {
		t.Fatal("expected ground export owner join to allocate a shared-world entity id")
	}
	if !runtime.sharedWorld.RegisterGroundItemWithPickupRange(ownerID, "ground-export-owner", owner, 0x0700003c, inventory.ItemInstance{ID: 0x3001003c, Vnum: 3001, Count: 2}, 450) {
		t.Fatal("expected ground-item registration to succeed")
	}
	if !runtime.sharedWorld.RegisterGroundGoldWithPickupRange(ownerID, "ground-export-owner", owner, 0x0700003d, 250, 750) {
		t.Fatal("expected ground-gold registration to succeed")
	}

	export, err := runtime.ExportBootstrapGroundItemState()
	if err != nil {
		t.Fatalf("runtime bootstrap ground-item-state export: %v", err)
	}
	if export.MigrationVersion != worldruntime.BootstrapGroundItemStateMigrationVersion || export.MigrationName != worldruntime.BootstrapGroundItemStateMigrationName {
		t.Fatalf("unexpected migration boundary: %#v", export)
	}
	if len(export.GroundItems) != 2 {
		t.Fatalf("expected two ground rows, got %#v", export.GroundItems)
	}
	itemRow := export.GroundItems[0]
	if itemRow.VID != 0x0700003c || itemRow.Vnum != 3001 || itemRow.ItemCount == nil || *itemRow.ItemCount != 2 || itemRow.GoldAmount != nil || itemRow.OwnerLogin != "ground-export-owner" || itemRow.OwnerName != owner.Name || itemRow.PickupRange != 450 {
		t.Fatalf("unexpected item-shaped ground export row: %#v", itemRow)
	}
	goldRow := export.GroundItems[1]
	if goldRow.VID != 0x0700003d || goldRow.Vnum != 1 || goldRow.GoldAmount == nil || *goldRow.GoldAmount != 250 || goldRow.ItemCount != nil || goldRow.OwnerLogin != "ground-export-owner" || goldRow.OwnerName != owner.Name || goldRow.PickupRange != 750 {
		t.Fatalf("unexpected gold-shaped ground export row: %#v", goldRow)
	}
}

func TestGameRuntimeExportsBootstrapGroundItemStateThroughMemoryStoreSeam(t *testing.T) {
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), accountstore.NewMemoryStore())
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	count := uint16(2)
	gold := uint32(250)
	groundStore := worldruntime.NewMemoryGroundItemStore()
	groundStore.Replace([]worldruntime.GroundItemSnapshot{
		{VID: 0x0700003d, Vnum: 1, GoldAmount: gold, OwnerName: "MemoryGoldOwner", OwnerLogin: "memory-gold-owner", OwnerCharacterID: 0x010301ae, OwnerVID: 0x020401ae, PickupRange: 750, MapIndex: 42, X: 1300, Y: 2300, Z: 4},
		{VID: 0x0700003c, Vnum: 3001, Count: count, OwnerName: "MemoryItemOwner", OwnerLogin: "memory-item-owner", OwnerCharacterID: 0x010301ad, OwnerVID: 0x020401ad, PickupRange: 450, MapIndex: 1, X: 1200, Y: 2200, Z: 3},
	})
	runtime.groundItemExporter = groundStore

	export, err := runtime.ExportBootstrapGroundItemState()
	if err != nil {
		t.Fatalf("runtime memory bootstrap ground-item-state export: %v", err)
	}
	if export.MigrationVersion != worldruntime.BootstrapGroundItemStateMigrationVersion || export.MigrationName != worldruntime.BootstrapGroundItemStateMigrationName {
		t.Fatalf("unexpected migration boundary: %#v", export)
	}
	if len(export.GroundItems) != 2 {
		t.Fatalf("expected two memory ground rows, got %#v", export.GroundItems)
	}
	itemRow := export.GroundItems[0]
	if itemRow.VID != 0x0700003c || itemRow.Vnum != 3001 || itemRow.ItemCount == nil || *itemRow.ItemCount != 2 || itemRow.GoldAmount != nil || itemRow.OwnerLogin != "memory-item-owner" || itemRow.OwnerName != "MemoryItemOwner" || itemRow.PickupRange != 450 {
		t.Fatalf("unexpected memory item-shaped ground export row: %#v", itemRow)
	}
	goldRow := export.GroundItems[1]
	if goldRow.VID != 0x0700003d || goldRow.Vnum != 1 || goldRow.GoldAmount == nil || *goldRow.GoldAmount != 250 || goldRow.ItemCount != nil || goldRow.OwnerLogin != "memory-gold-owner" || goldRow.OwnerName != "MemoryGoldOwner" || goldRow.PickupRange != 750 {
		t.Fatalf("unexpected memory gold-shaped ground export row: %#v", goldRow)
	}
	if _, err := worldruntime.ValidateBootstrapGroundItemStateExport(export); err != nil {
		t.Fatalf("quarantine memory bootstrap ground-item-state export: %v", err)
	}
	if live := runtime.GroundItems(); len(live) != 0 {
		t.Fatalf("memory seam must not register live shared-world ground handles, got %#v", live)
	}
}

func TestGameRuntimeStaticActorContentStateExportProjectsCommittedSnapshots(t *testing.T) {
	staticActors := staticstore.NewFileStore(filepath.Join(t.TempDir(), "state", "static-actors.json"))
	interactions := interactionstore.NewFileStore(filepath.Join(t.TempDir(), "state", "interaction-definitions.json"))
	if err := interactions.Save(interactionstore.Snapshot{Definitions: []interactionstore.Definition{{Kind: interactionstore.KindTalk, Ref: "npc:village_guard", Text: "VillageGuard : Keep your blade sharp."}}}); err != nil {
		t.Fatalf("save interaction definitions: %v", err)
	}
	if err := staticActors.Save(staticstore.Snapshot{StaticActors: []staticstore.StaticActor{{EntityID: 9, Name: "VillageGuard", MapIndex: 1, X: 469300, Y: 964200, RaceNum: 20355, InteractionKind: interactionstore.KindTalk, InteractionRef: "npc:village_guard"}}}); err != nil {
		t.Fatalf("save static actor snapshot: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		staticActors,
		interactions,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	export, err := runtime.ExportStaticActorContentState()
	if err != nil {
		t.Fatalf("runtime static actor content-state export: %v", err)
	}
	if export.MigrationVersion != staticstore.StaticActorContentStateMigrationVersion || export.MigrationName != staticstore.StaticActorContentStateMigrationName {
		t.Fatalf("unexpected migration boundary: %#v", export)
	}
	if len(export.InteractionDefinitions) != 1 || export.InteractionDefinitions[0].Ref != "npc:village_guard" {
		t.Fatalf("unexpected runtime interaction definition export rows: %#v", export.InteractionDefinitions)
	}
	if len(export.StaticActors) != 1 || export.StaticActors[0].EntityID != 9 || export.StaticActors[0].InteractionRef != "npc:village_guard" {
		t.Fatalf("unexpected runtime static actor export rows: %#v", export.StaticActors)
	}
}

func TestGameRuntimeExportsStaticActorContentStateThroughMemoryStoreSeam(t *testing.T) {
	staticActors := staticstore.NewMemoryStore()
	interactions := interactionstore.NewMemoryStore()
	if err := interactions.Save(interactionstore.Snapshot{Definitions: []interactionstore.Definition{
		{Kind: interactionstore.KindTalk, Ref: "npc:village_guard", Text: "VillageGuard : Keep your blade sharp."},
		{Kind: interactionstore.KindShopPreview, Ref: "npc:merchant", Title: "Village Merchant", Catalog: []interactionstore.MerchantCatalogEntry{
			{Slot: 0, ItemVnum: 27001, Price: 50, Count: 2},
			{Slot: 1, ItemVnum: 11200, Price: 500, Count: 1},
		}},
	}}); err != nil {
		t.Fatalf("save memory interaction definitions: %v", err)
	}
	if err := staticActors.Save(staticstore.Snapshot{StaticActors: []staticstore.StaticActor{
		{EntityID: 9, Name: "VillageGuard", MapIndex: 1, X: 469300, Y: 964200, RaceNum: 20355, InteractionKind: interactionstore.KindTalk, InteractionRef: "npc:village_guard"},
		{EntityID: 7, Name: "PracticeMob", MapIndex: 42, X: 1800, Y: 2900, RaceNum: 101, CombatProfile: worldruntime.StaticActorCombatProfilePracticeMob, SpawnGroupRef: "practice.reward_mob", SpawnHome: &worldruntime.PositionSnapshot{MapIndex: 42, X: 1700, Y: 2800}, RewardExperience: 25, RewardGold: 12, RewardDropVnums: []uint32{27002, 27001}},
		{EntityID: 2, Name: "VillageMerchant", MapIndex: 1, X: 469500, Y: 964300, RaceNum: 20001, InteractionKind: interactionstore.KindShopPreview, InteractionRef: "npc:merchant"},
	}}); err != nil {
		t.Fatalf("save memory static actors: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewMemoryStore(),
		staticActors,
		interactions,
		itemcatalog.NewMemoryStore(),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	export, err := runtime.ExportStaticActorContentState()
	if err != nil {
		t.Fatalf("runtime memory static-actor content-state export: %v", err)
	}
	if export.MigrationVersion != staticstore.StaticActorContentStateMigrationVersion || export.MigrationName != staticstore.StaticActorContentStateMigrationName {
		t.Fatalf("unexpected migration boundary: %#v", export)
	}
	if len(export.InteractionDefinitions) != 2 || export.InteractionDefinitions[0].Ref != "npc:merchant" || export.InteractionDefinitions[1].Ref != "npc:village_guard" {
		t.Fatalf("unexpected memory interaction definition export rows: %#v", export.InteractionDefinitions)
	}
	if len(export.MerchantCatalogEntries) != 2 || export.MerchantCatalogEntries[0].ItemVnum != 27001 || export.MerchantCatalogEntries[1].ItemVnum != 11200 {
		t.Fatalf("unexpected memory merchant catalog export rows: %#v", export.MerchantCatalogEntries)
	}
	if len(export.StaticActors) != 3 || export.StaticActors[0].EntityID != 7 || export.StaticActors[1].EntityID != 9 || export.StaticActors[2].EntityID != 2 {
		t.Fatalf("unexpected memory static actor export rows: %#v", export.StaticActors)
	}
	if len(export.RewardDrops) != 2 || export.RewardDrops[0].ItemVnum != 27001 || export.RewardDrops[1].ItemVnum != 27002 {
		t.Fatalf("unexpected memory reward drop export rows: %#v", export.RewardDrops)
	}
	if _, err := staticstore.ValidateStaticActorContentStateExport(export); err != nil {
		t.Fatalf("quarantine memory static-actor content-state export: %v", err)
	}
}

func TestGameRuntimeMigrationStatusPlansBuiltInCatalogWithoutExecutingSQL(t *testing.T) {
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	plan, err := runtime.MigrationStatus()
	if err != nil {
		t.Fatalf("migration status: %v", err)
	}
	if plan.CurrentVersion != 0 || plan.LatestVersion < 1 || plan.UpToDate {
		t.Fatalf("unexpected migration plan versions: %#v", plan)
	}
	if len(plan.Pending) < 14 {
		t.Fatalf("expected schema, account/character, item-state, quest-state, item-template-state, safebox-reject, auth login-ticket handoff, static actor content-state, item-template refine-info, bootstrap ground-item state, character point-state, static-actor PvE interaction-state, static-actor combat-profile-state, and character safebox-state migrations for empty ledger: %#v", plan)
	}
	first := plan.Pending[0]
	if first.Version != 1 || first.Name != "bootstrap_schema_migrations" || first.Direction != dbmigrations.DirectionUp || first.Path != "0001_bootstrap_schema_migrations.up.sql" {
		t.Fatalf("unexpected first pending migration step: %#v", first)
	}
	second := plan.Pending[1]
	if second.Version != 2 || second.Name != "account_character_roster" || second.Direction != dbmigrations.DirectionUp || second.Path != "0002_account_character_roster.up.sql" {
		t.Fatalf("unexpected second pending migration step: %#v", second)
	}
	third := plan.Pending[2]
	if third.Version != 3 || third.Name != "character_item_state" || third.Direction != dbmigrations.DirectionUp || third.Path != "0003_character_item_state.up.sql" {
		t.Fatalf("unexpected third pending migration step: %#v", third)
	}
	fourth := plan.Pending[3]
	if fourth.Version != 4 || fourth.Name != "character_quest_state" || fourth.Direction != dbmigrations.DirectionUp || fourth.Path != "0004_character_quest_state.up.sql" {
		t.Fatalf("unexpected fourth pending migration step: %#v", fourth)
	}
	fifth := plan.Pending[4]
	if fifth.Version != 5 || fifth.Name != "item_template_state" || fifth.Direction != dbmigrations.DirectionUp || fifth.Path != "0005_item_template_state.up.sql" {
		t.Fatalf("unexpected fifth pending migration step: %#v", fifth)
	}
	sixth := plan.Pending[5]
	if sixth.Version != 6 || sixth.Name != "item_template_safebox_reject_message" || sixth.Direction != dbmigrations.DirectionUp || sixth.Path != "0006_item_template_safebox_reject_message.up.sql" {
		t.Fatalf("unexpected sixth pending migration step: %#v", sixth)
	}
	seventh := plan.Pending[6]
	if seventh.Version != 7 || seventh.Name != "auth_login_ticket_handoff" || seventh.Direction != dbmigrations.DirectionUp || seventh.Path != "0007_auth_login_ticket_handoff.up.sql" {
		t.Fatalf("unexpected seventh pending migration step: %#v", seventh)
	}
	eighth := plan.Pending[7]
	if eighth.Version != 8 || eighth.Name != "static_actor_content_state" || eighth.Direction != dbmigrations.DirectionUp || eighth.Path != "0008_static_actor_content_state.up.sql" {
		t.Fatalf("unexpected eighth pending migration step: %#v", eighth)
	}
	ninth := plan.Pending[8]
	if ninth.Version != 9 || ninth.Name != "item_template_refine_info" || ninth.Direction != dbmigrations.DirectionUp || ninth.Path != "0009_item_template_refine_info.up.sql" {
		t.Fatalf("unexpected ninth pending migration step: %#v", ninth)
	}
	tenth := plan.Pending[9]
	if tenth.Version != 10 || tenth.Name != "bootstrap_ground_item_state" || tenth.Direction != dbmigrations.DirectionUp || tenth.Path != "0010_bootstrap_ground_item_state.up.sql" {
		t.Fatalf("unexpected tenth pending migration step: %#v", tenth)
	}
	eleventh := plan.Pending[10]
	if eleventh.Version != 11 || eleventh.Name != "character_point_state" || eleventh.Direction != dbmigrations.DirectionUp || eleventh.Path != "0011_character_point_state.up.sql" {
		t.Fatalf("unexpected eleventh pending migration step: %#v", eleventh)
	}
	twelfth := plan.Pending[11]
	if twelfth.Version != 12 || twelfth.Name != "static_actor_pve_interaction_state" || twelfth.Direction != dbmigrations.DirectionUp || twelfth.Path != "0012_static_actor_pve_interaction_state.up.sql" {
		t.Fatalf("unexpected twelfth pending migration step: %#v", twelfth)
	}
	thirteenth := plan.Pending[12]
	if thirteenth.Version != 13 || thirteenth.Name != "static_actor_combat_profile_state" || thirteenth.Direction != dbmigrations.DirectionUp || thirteenth.Path != "0013_static_actor_combat_profile_state.up.sql" {
		t.Fatalf("unexpected thirteenth pending migration step: %#v", thirteenth)
	}
	fourteenth := plan.Pending[13]
	if fourteenth.Version != 14 || fourteenth.Name != "character_safebox_state" || fourteenth.Direction != dbmigrations.DirectionUp || fourteenth.Path != "0014_character_safebox_state.up.sql" {
		t.Fatalf("unexpected fourteenth pending migration step: %#v", fourteenth)
	}
	fifteenth := plan.Pending[14]
	if fifteenth.Version != 15 || fifteenth.Name != "character_safebox_money" || fifteenth.Direction != dbmigrations.DirectionUp || fifteenth.Path != "0015_character_safebox_money.up.sql" {
		t.Fatalf("unexpected fifteenth pending migration step: %#v", fifteenth)
	}
	sixteenth := plan.Pending[15]
	if sixteenth.Version != 16 || sixteenth.Name != "static_actor_combat_profile_chase_delay" || sixteenth.Direction != dbmigrations.DirectionUp || sixteenth.Path != "0016_static_actor_combat_profile_chase_delay.up.sql" {
		t.Fatalf("unexpected sixteenth pending migration step: %#v", sixteenth)
	}
	seventeenth := plan.Pending[16]
	if seventeenth.Version != 17 || seventeenth.Name != "static_actor_combat_profile_return_delay" || seventeenth.Direction != dbmigrations.DirectionUp || seventeenth.Path != "0017_static_actor_combat_profile_return_delay.up.sql" {
		t.Fatalf("unexpected seventeenth pending migration step: %#v", seventeenth)
	}
	eighteenth := plan.Pending[17]
	if eighteenth.Version != 18 || eighteenth.Name != "static_actor_combat_profile_homeward_delay" || eighteenth.Direction != dbmigrations.DirectionUp || eighteenth.Path != "0018_static_actor_combat_profile_homeward_delay.up.sql" {
		t.Fatalf("unexpected eighteenth pending migration step: %#v", eighteenth)
	}
	nineteenth := plan.Pending[18]
	if nineteenth.Version != 19 || nineteenth.Name != "static_actor_combat_profile_max_step" || nineteenth.Direction != dbmigrations.DirectionUp || nineteenth.Path != "0019_static_actor_combat_profile_max_step.up.sql" {
		t.Fatalf("unexpected nineteenth pending migration step: %#v", nineteenth)
	}
	twentieth := plan.Pending[19]
	if twentieth.Version != 20 || twentieth.Name != "static_actor_combat_profile_reaction_delay" || twentieth.Direction != dbmigrations.DirectionUp || twentieth.Path != "0020_static_actor_combat_profile_reaction_delay.up.sql" {
		t.Fatalf("unexpected twentieth pending migration step: %#v", twentieth)
	}
	twentyFirst := plan.Pending[20]
	if twentyFirst.Version != 21 || twentyFirst.Name != "item_template_refine_keep_on_fail" || twentyFirst.Direction != dbmigrations.DirectionUp || twentyFirst.Path != "0021_item_template_refine_keep_on_fail.up.sql" {
		t.Fatalf("unexpected twenty-first pending migration step: %#v", twentyFirst)
	}
	twentySecond := plan.Pending[21]
	if twentySecond.Version != 22 || twentySecond.Name != "item_template_refine_fail_result_vnum" || twentySecond.Direction != dbmigrations.DirectionUp || twentySecond.Path != "0022_item_template_refine_fail_result_vnum.up.sql" {
		t.Fatalf("unexpected twenty-second pending migration step: %#v", twentySecond)
	}
	if len(plan.Pending) < 24 {
		t.Fatalf("expected character item instance-sockets pending step, got %#v", plan.Pending)
	}
	twentyThird := plan.Pending[22]
	if twentyThird.Version != 23 || twentyThird.Name != "character_myshop_unit_prices" || twentyThird.Direction != dbmigrations.DirectionUp || twentyThird.Path != "0023_character_myshop_unit_prices.up.sql" {
		t.Fatalf("unexpected twenty-third pending step: %#v", twentyThird)
	}
	twentyFourth := plan.Pending[23]
	if twentyFourth.Version != 24 || twentyFourth.Name != "character_item_instance_sockets" || twentyFourth.Direction != dbmigrations.DirectionUp || twentyFourth.Path != "0024_character_item_instance_sockets.up.sql" {
		t.Fatalf("unexpected twenty-fourth pending step: %#v", twentyFourth)
	}
	if len(plan.Pending) < 25 {
		t.Fatalf("expected character safebox item instance-sockets pending step, got %#v", plan.Pending)
	}
	twentyFifth := plan.Pending[24]
	if twentyFifth.Version != 25 || twentyFifth.Name != "character_safebox_item_instance_sockets" || twentyFifth.Direction != dbmigrations.DirectionUp || twentyFifth.Path != "0025_character_safebox_item_instance_sockets.up.sql" {
		t.Fatalf("unexpected twenty-fifth pending step: %#v", twentyFifth)
	}
	if len(plan.Pending) < 26 {
		t.Fatalf("expected bootstrap ground item instance-sockets pending step, got %#v", plan.Pending)
	}
	twentySixth := plan.Pending[25]
	if twentySixth.Version != 26 || twentySixth.Name != "bootstrap_ground_item_instance_sockets" || twentySixth.Direction != dbmigrations.DirectionUp || twentySixth.Path != "0026_bootstrap_ground_item_instance_sockets.up.sql" {
		t.Fatalf("unexpected twenty-sixth pending step: %#v", twentySixth)
	}
	if len(plan.Pending) < 27 {
		t.Fatalf("expected character item instance-attributes pending step, got %#v", plan.Pending)
	}
	twentySeventh := plan.Pending[26]
	if twentySeventh.Version != 27 || twentySeventh.Name != "character_item_instance_attributes" || twentySeventh.Direction != dbmigrations.DirectionUp || twentySeventh.Path != "0027_character_item_instance_attributes.up.sql" {
		t.Fatalf("unexpected twenty-seventh pending step: %#v", twentySeventh)
	}
	if len(plan.Pending) < 28 {
		t.Fatalf("expected character safebox item instance-attributes pending step, got %#v", plan.Pending)
	}
	twentyEighth := plan.Pending[27]
	if twentyEighth.Version != 28 || twentyEighth.Name != "character_safebox_item_instance_attributes" || twentyEighth.Direction != dbmigrations.DirectionUp || twentyEighth.Path != "0028_character_safebox_item_instance_attributes.up.sql" {
		t.Fatalf("unexpected twenty-eighth pending step: %#v", twentyEighth)
	}
	if len(plan.Pending) < 29 {
		t.Fatalf("expected bootstrap ground item instance-attributes pending step, got %#v", plan.Pending)
	}
	twentyNinth := plan.Pending[28]
	if twentyNinth.Version != 29 || twentyNinth.Name != "bootstrap_ground_item_instance_attributes" || twentyNinth.Direction != dbmigrations.DirectionUp || twentyNinth.Path != "0029_bootstrap_ground_item_instance_attributes.up.sql" {
		t.Fatalf("unexpected twenty-ninth pending step: %#v", twentyNinth)
	}
	if len(plan.Pending) < 30 {
		t.Fatalf("expected bootstrap ground item ownership-timer pending step, got %#v", plan.Pending)
	}
	thirtieth := plan.Pending[29]
	if thirtieth.Version != 30 || thirtieth.Name != "bootstrap_ground_item_ownership_timer" || thirtieth.Direction != dbmigrations.DirectionUp || thirtieth.Path != "0030_bootstrap_ground_item_ownership_timer.up.sql" {
		t.Fatalf("unexpected thirtieth pending step: %#v", thirtieth)
	}
	if len(plan.Pending) < 31 {
		t.Fatalf("expected cube-recipe-state pending step, got %#v", plan.Pending)
	}
	thirtyFirst := plan.Pending[30]
	if thirtyFirst.Version != 31 || thirtyFirst.Name != "cube_recipe_state" || thirtyFirst.Direction != dbmigrations.DirectionUp || thirtyFirst.Path != "0031_cube_recipe_state.up.sql" {
		t.Fatalf("unexpected thirty-first pending step: %#v", thirtyFirst)
	}
	for _, step := range []dbmigrations.PlanStep{first, second, third, fourth, fifth, sixth, seventh, eighth, ninth, tenth, eleventh, twelfth, thirteenth, fourteenth, fifteenth, sixteenth, seventeenth, eighteenth, nineteenth, twentieth, twentyFirst, twentySecond, twentyThird, twentyFourth, twentyFifth, twentySixth, twentySeventh, twentyEighth, twentyNinth, thirtieth, thirtyFirst} {
		if step.SHA256 == "" || strings.Contains(step.Path, "CREATE TABLE") {
			t.Fatalf("expected metadata-only pending steps with checksums, got %#v", plan.Pending)
		}
	}
}

func TestGameRuntimeMigrationCatalogSummaryReturnsMetadataOnlyCatalog(t *testing.T) {
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.MigrationCatalogSummary()
	if err != nil {
		t.Fatalf("migration catalog summary: %v", err)
	}
	if summary.Format != dbmigrations.CatalogSummaryFormat || summary.LatestVersion != 32 {
		t.Fatalf("unexpected migration catalog summary: %#v", summary)
	}
	if len(summary.Migrations) != summary.LatestVersion {
		t.Fatalf("expected one summary row per migration, got latest=%d rows=%d", summary.LatestVersion, len(summary.Migrations))
	}
	first := summary.Migrations[0]
	if first.Version != 1 || first.Name != "bootstrap_schema_migrations" || first.UpPath != "0001_bootstrap_schema_migrations.up.sql" || first.UpSHA256 == "" {
		t.Fatalf("unexpected first catalog summary row: %#v", first)
	}
	latest := summary.Migrations[len(summary.Migrations)-1]
	if latest.Version != summary.LatestVersion || latest.Name != "static_actor_combat_profile_roam_delay" || latest.UpPath != "0032_static_actor_combat_profile_roam_delay.up.sql" || latest.DownSHA256 == "" {
		t.Fatalf("unexpected latest catalog summary row: %#v", latest)
	}
	raw, err := json.Marshal(summary)
	if err != nil {
		t.Fatalf("marshal catalog summary: %v", err)
	}
	body := string(raw)
	for _, forbidden := range []string{"CREATE TABLE", "DROP TABLE", "UpSQL", "DownSQL"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("migration catalog summary must not expose executable SQL marker %q, got %s", forbidden, body)
		}
	}
}

func TestGameRuntimeMigrationPlanToVersionReturnsRollbackPreviewWithoutExecutingSQL(t *testing.T) {
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	plan, err := runtime.MigrationPlanToVersion(0)
	if err != nil {
		t.Fatalf("migration rollback plan: %v", err)
	}
	if plan.CurrentVersion != 0 || plan.LatestVersion < 1 || !plan.UpToDate {
		t.Fatalf("unexpected rollback plan from empty ledger: %#v", plan)
	}
	if len(plan.Pending) != 0 {
		t.Fatalf("expected no down steps when empty ledger is already at target zero, got %#v", plan.Pending)
	}
}

func TestGameRuntimeMigrationPlanToVersionRejectsTargetOutsideCatalog(t *testing.T) {
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	_, err = runtime.MigrationPlanToVersion(9999)
	if !errors.Is(err, dbmigrations.ErrInvalidMigrationTarget) {
		t.Fatalf("expected ErrInvalidMigrationTarget, got %v", err)
	}
}

func TestGameRuntimeMigrationPlanFromLedgerSnapshotReturnsOfflineTargetPlan(t *testing.T) {
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}
	catalog, err := dbmigrations.Catalog()
	if err != nil {
		t.Fatalf("load migration catalog: %v", err)
	}
	snapshot := dbmigrations.LedgerSnapshot{
		Format: dbmigrations.LedgerSnapshotFormat,
		Entries: []dbmigrations.LedgerEntry{
			{Version: catalog[0].Version, Name: catalog[0].Name, UpSHA256: catalog[0].UpSHA256},
		},
	}

	plan, err := runtime.MigrationPlanFromLedgerSnapshot(snapshot, 0)
	if err != nil {
		t.Fatalf("migration plan from ledger snapshot: %v", err)
	}
	if plan.CurrentVersion != 1 || plan.LatestVersion != len(catalog) || plan.UpToDate {
		t.Fatalf("unexpected offline rollback plan: %#v", plan)
	}
	if len(plan.Pending) != 1 || plan.Pending[0].Version != 1 || plan.Pending[0].Direction != dbmigrations.DirectionDown || plan.Pending[0].SHA256 != catalog[0].DownSHA256 {
		t.Fatalf("unexpected offline rollback step: %#v", plan.Pending)
	}
}

func TestGameRuntimeMigrationPlanFromLedgerSnapshotRejectsDrift(t *testing.T) {
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}
	snapshot := dbmigrations.LedgerSnapshot{
		Format: dbmigrations.LedgerSnapshotFormat,
		Entries: []dbmigrations.LedgerEntry{
			{Version: 1, Name: "renamed", UpSHA256: strings.Repeat("a", 64)},
		},
	}

	_, err = runtime.MigrationPlanFromLedgerSnapshot(snapshot, 0)
	if !errors.Is(err, dbmigrations.ErrInvalidLedger) {
		t.Fatalf("expected ErrInvalidLedger, got %v", err)
	}
}

func TestGameRuntimeMigrationLedgerSnapshotReturnsEmptyOfflineSnapshotWhenDatabaseDisabled(t *testing.T) {
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	snapshot, err := runtime.MigrationLedgerSnapshot()
	if err != nil {
		t.Fatalf("migration ledger snapshot: %v", err)
	}
	if snapshot.Format != dbmigrations.LedgerSnapshotFormat {
		t.Fatalf("unexpected ledger snapshot format: %#v", snapshot)
	}
	if snapshot.Entries == nil || len(snapshot.Entries) != 0 {
		t.Fatalf("expected explicit empty ledger entries when DB preflight is disabled, got %#v", snapshot.Entries)
	}
}

func TestGameRuntimeMigrationLedgerSnapshotRejectsConfiguredDatabaseWithoutRegisteredDriver(t *testing.T) {
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", DatabaseDriver: "sqlite3", DatabaseDSN: "file:missing-driver.db"},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	_, err = runtime.MigrationLedgerSnapshot()
	if !errors.Is(err, config.ErrDatabaseDriverUnavailable) {
		t.Fatalf("expected ErrDatabaseDriverUnavailable, got %v", err)
	}
}

func TestGameRuntimeMigrationStatusRejectsConfiguredDatabaseWithoutRegisteredDriver(t *testing.T) {
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", DatabaseDriver: "sqlite3", DatabaseDSN: "file:missing-driver.db"},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	_, err = runtime.MigrationStatus()
	if !errors.Is(err, config.ErrDatabaseDriverUnavailable) {
		t.Fatalf("expected ErrDatabaseDriverUnavailable, got %v", err)
	}
}

func TestGameRuntimeConfigSnapshotReportsDatabaseStatusWithoutDSN(t *testing.T) {
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", DatabaseDriver: "sqlite3", DatabaseDSN: "file:metin2.db"},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	snapshot := runtime.RuntimeConfigSnapshot()
	if !snapshot.Database.Configured {
		t.Fatalf("expected database config to report configured: %+v", snapshot.Database)
	}
	if snapshot.Database.Driver != "sqlite3" {
		t.Fatalf("expected database driver sqlite3, got %q", snapshot.Database.Driver)
	}
	if snapshot.Database.DSNConfigured != true {
		t.Fatalf("expected database DSN to be reported as configured: %+v", snapshot.Database)
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatalf("marshal runtime config snapshot: %v", err)
	}
	if strings.Contains(string(raw), "file:metin2.db") || strings.Contains(string(raw), "database_dsn") {
		t.Fatalf("runtime config snapshot must not expose database DSN, got %s", string(raw))
	}
}

func TestGameRuntimePersistenceStatusReportsNoRestoreBlockWithoutLiveSessions(t *testing.T) {
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	status := runtime.PersistenceStatus()
	if status.LiveSelectedCharacterCount != 0 {
		t.Fatalf("expected no live selected characters, got %d", status.LiveSelectedCharacterCount)
	}
	if status.AccountStore.RestoreBlockedByLiveSessions {
		t.Fatal("expected account restore not to be marked live-session-blocked")
	}
	if status.ItemTemplateStore.RestoreBlockedByLiveSessions {
		t.Fatal("expected item-template restore not to be marked live-session-blocked")
	}
}

func TestGameRuntimePersistenceStatusReportsQuestStateStore(t *testing.T) {
	questStatePath := filepath.Join(t.TempDir(), "quest-state.json")
	questStore := queststate.NewFileStore(questStatePath)
	if err := questStore.Save(queststate.Snapshot{Flags: []queststate.Flag{{Character: "QuestHero", QuestRef: "quest:first_steps", Name: "step", Value: 2}}}); err != nil {
		t.Fatalf("save quest state snapshot: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", QuestStateStorePath: questStatePath},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	status := runtime.PersistenceStatus()
	if !status.QuestStateStore.Valid {
		t.Fatalf("expected quest state store status to be valid: %+v", status.QuestStateStore)
	}
	if status.QuestStateStore.Path != questStatePath {
		t.Fatalf("expected quest state store path %q, got %q", questStatePath, status.QuestStateStore.Path)
	}
	wantSummary := queststate.SnapshotSummary{FlagCount: 1, Characters: []string{"QuestHero"}, QuestRefs: []string{"quest:first_steps"}, FlagKeys: []string{"QuestHero:quest:first_steps:step"}}
	if !reflect.DeepEqual(status.QuestStateStore.Summary, wantSummary) {
		t.Fatalf("unexpected quest state store status summary:\n got: %#v\nwant: %#v", status.QuestStateStore.Summary, wantSummary)
	}
}

func TestGameRuntimeCleanupQuestStateStoreCrashTemps(t *testing.T) {
	questStatePath := filepath.Join(t.TempDir(), "quest-state.json")
	questStore := queststate.NewFileStore(questStatePath)
	if err := questStore.Save(queststate.Snapshot{Flags: []queststate.Flag{{Character: "QuestHero", QuestRef: "quest:first_steps", Name: "step", Value: 1}}}); err != nil {
		t.Fatalf("save quest state snapshot: %v", err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(questStatePath), ".quest-state-leftover.json"), []byte(`{"flags":[]}`), 0o644); err != nil {
		t.Fatalf("write quest state crash temp: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", QuestStateStorePath: questStatePath},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.CleanupQuestStateStoreCrashTempFiles()
	if err != nil {
		t.Fatalf("cleanup quest state crash temps: %v", err)
	}
	if summary.CrashTempCount != 0 || len(summary.CrashTempFiles) != 0 {
		t.Fatalf("expected quest state crash temps to be removed, got %+v", summary)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(questStatePath), ".quest-state-leftover.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected quest state crash temp to be removed, stat err=%v", err)
	}
}

func TestGameRuntimeBackupQuestStateStoreWritesManifestedBackup(t *testing.T) {
	questStatePath := filepath.Join(t.TempDir(), "state", "quest-state.json")
	if err := queststate.NewFileStore(questStatePath).Save(queststate.Snapshot{Flags: []queststate.Flag{
		{Character: "QuestHero", QuestRef: "quest:first_steps", Name: "step", Value: 2},
		{Character: "OtherHero", QuestRef: "quest:side_quest", Name: "done", Value: 1},
	}}); err != nil {
		t.Fatalf("save quest state snapshot: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", QuestStateStorePath: questStatePath},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "quest-state-backup")

	summary, err := runtime.BackupQuestStateStore(backupDir)
	if err != nil {
		t.Fatalf("backup quest state store: %v", err)
	}
	want := queststate.SnapshotSummary{
		FlagCount:  2,
		Characters: []string{"OtherHero", "QuestHero"},
		QuestRefs:  []string{"quest:first_steps", "quest:side_quest"},
		FlagKeys:   []string{"OtherHero:quest:side_quest:done", "QuestHero:quest:first_steps:step"},
	}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected quest state backup summary: got %#v want %#v", summary, want)
	}
	if _, err := os.Stat(filepath.Join(backupDir, queststate.BackupManifestFilename)); err != nil {
		t.Fatalf("expected quest state backup manifest: %v", err)
	}
}

func TestGameRuntimeValidateQuestStateStoreBackupDryRunsManifestedBackup(t *testing.T) {
	sourcePath := filepath.Join(t.TempDir(), "source", "quest-state.json")
	source := queststate.NewFileStore(sourcePath)
	if err := source.Save(queststate.Snapshot{Flags: []queststate.Flag{{Character: "QuestHero", QuestRef: "quest:first_steps", Name: "step", Value: 2}}}); err != nil {
		t.Fatalf("save source quest state snapshot: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "quest-state-backup")
	if err := source.BackupTo(backupDir); err != nil {
		t.Fatalf("create validated quest state backup: %v", err)
	}
	activePath := filepath.Join(t.TempDir(), "active", "quest-state.json")
	active := queststate.NewFileStore(activePath)
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", QuestStateStorePath: activePath},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.ValidateQuestStateStoreBackup(backupDir)
	if err != nil {
		t.Fatalf("validate quest state store backup: %v", err)
	}
	want := queststate.SnapshotSummary{
		FlagCount:  1,
		Characters: []string{"QuestHero"},
		QuestRefs:  []string{"quest:first_steps"},
		FlagKeys:   []string{"QuestHero:quest:first_steps:step"},
	}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected quest state backup validation summary: got %#v want %#v", summary, want)
	}
	if _, err := active.Load(); !errors.Is(err, queststate.ErrSnapshotNotFound) {
		t.Fatalf("expected dry-run validate not to mutate active quest state store, got %v", err)
	}
}

func TestGameRuntimeRestoreQuestStateStoreRestoresManifestedBackup(t *testing.T) {
	sourcePath := filepath.Join(t.TempDir(), "source", "quest-state.json")
	source := queststate.NewFileStore(sourcePath)
	backupSnapshot := queststate.Snapshot{Flags: []queststate.Flag{
		{Character: "QuestHero", QuestRef: "quest:first_steps", Name: "step", Value: 2},
		{Character: "OtherHero", QuestRef: "quest:side_quest", Name: "done", Value: 1},
	}}
	if err := source.Save(backupSnapshot); err != nil {
		t.Fatalf("save source quest state snapshot: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "quest-state-backup")
	if err := source.BackupTo(backupDir); err != nil {
		t.Fatalf("create validated quest state backup: %v", err)
	}
	targetPath := filepath.Join(t.TempDir(), "restore-target", "quest-state.json")
	target := queststate.NewFileStore(targetPath)
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", QuestStateStorePath: targetPath},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.RestoreQuestStateStore(backupDir)
	if err != nil {
		t.Fatalf("restore quest state store: %v", err)
	}
	wantSummary := queststate.SnapshotSummary{
		FlagCount:  2,
		Characters: []string{"OtherHero", "QuestHero"},
		QuestRefs:  []string{"quest:first_steps", "quest:side_quest"},
		FlagKeys:   []string{"OtherHero:quest:side_quest:done", "QuestHero:quest:first_steps:step"},
	}
	if !reflect.DeepEqual(summary, wantSummary) {
		t.Fatalf("unexpected quest state restore summary: got %#v want %#v", summary, wantSummary)
	}
	restored, err := target.Load()
	if err != nil {
		t.Fatalf("load restored quest state: %v", err)
	}
	wantSnapshot := queststate.NormalizeSnapshot(backupSnapshot)
	if !reflect.DeepEqual(restored, wantSnapshot) {
		t.Fatalf("unexpected restored quest state:\n got: %#v\nwant: %#v", restored, wantSnapshot)
	}
}

func TestGameRuntimeRestoreQuestStateStoreRejectsLiveSessionsWithoutMutation(t *testing.T) {
	sourcePath := filepath.Join(t.TempDir(), "source", "quest-state.json")
	source := queststate.NewFileStore(sourcePath)
	if err := source.Save(queststate.Snapshot{Flags: []queststate.Flag{{Character: "RestoredHero", QuestRef: "quest:restored", Name: "step", Value: 9}}}); err != nil {
		t.Fatalf("save source quest state snapshot: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "quest-state-backup")
	if err := source.BackupTo(backupDir); err != nil {
		t.Fatalf("create validated quest state backup: %v", err)
	}

	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	targetPath := filepath.Join(t.TempDir(), "restore-target", "quest-state.json")
	target := queststate.NewFileStore(targetPath)
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", QuestStateStorePath: targetPath},
		ticketStore,
		accounts,
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}
	owner := peerVisibilityCharacter("LiveQuestGuard", 0x01030705, 0x02040705, 1100, 2100, 0, 101, 201)
	issuePeerTicket(t, ticketStore, "quest-state-live-restore", 0x70707005, owner)
	if err := accounts.Save(accountstore.Account{Login: "quest-state-live-restore", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed live-restore account: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "quest-state-live-restore", 0x70707005)
	defer closeSessionFlow(t, flow)

	_, err = runtime.RestoreQuestStateStore(backupDir)
	if !errors.Is(err, ErrQuestStateStoreRestoreLiveSessions) {
		t.Fatalf("expected live-session quest state restore guard, got %v", err)
	}
	if _, err := target.Load(); !errors.Is(err, queststate.ErrSnapshotNotFound) {
		t.Fatalf("expected live-session restore guard to leave target store untouched, got %v", err)
	}
}

func TestGameRuntimeBackupStaticActorStoreWritesManifestedBackup(t *testing.T) {
	staticPath := filepath.Join(t.TempDir(), "state", "static-actors.json")
	if err := staticstore.NewFileStore(staticPath).Save(staticstore.Snapshot{StaticActors: []staticstore.StaticActor{
		{EntityID: 2, Name: "Alchemist", MapIndex: 21, X: 52070, Y: 166600, RaceNum: 20001, InteractionKind: "info", InteractionRef: "lore:alchemist"},
		{EntityID: 7, Name: "TrainingDummy", MapIndex: 42, X: 1800, Y: 2900, RaceNum: 20350, CombatProfile: worldruntime.StaticActorCombatProfileTrainingDummy},
	}}); err != nil {
		t.Fatalf("save static actor snapshot: %v", err)
	}
	interactionPath := filepath.Join(t.TempDir(), "interaction-definitions.json")
	if err := interactionstore.NewFileStore(interactionPath).Save(interactionstore.Snapshot{Definitions: []interactionstore.Definition{
		{Kind: interactionstore.KindInfo, Ref: "lore:alchemist", Text: "Alchemist lore."},
	}}); err != nil {
		t.Fatalf("save interaction definitions: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", StaticActorStorePath: staticPath, InteractionStorePath: interactionPath},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		staticstore.NewFileStore(staticPath),
		interactionstore.NewFileStore(interactionPath),
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "static-actor-backup")

	summary, err := runtime.BackupStaticActorStore(backupDir)
	if err != nil {
		t.Fatalf("backup static actor store: %v", err)
	}
	want := staticstore.SnapshotSummary{
		ActorCount:             2,
		InteractableActorCount: 1,
		ActorIDs:               []uint64{2, 7},
		ActorNames:             []string{"Alchemist", "TrainingDummy"},
	}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected static actor backup summary: got %#v want %#v", summary, want)
	}
	if _, err := os.Stat(filepath.Join(backupDir, staticstore.BackupManifestFilename)); err != nil {
		t.Fatalf("expected static actor backup manifest: %v", err)
	}
}

func TestGameRuntimeValidateStaticActorStoreBackupDryRunsManifestedBackup(t *testing.T) {
	sourcePath := filepath.Join(t.TempDir(), "source", "static-actors.json")
	source := staticstore.NewFileStore(sourcePath)
	if err := source.Save(staticstore.Snapshot{StaticActors: []staticstore.StaticActor{{EntityID: 7, Name: "TrainingDummy", MapIndex: 42, X: 1800, Y: 2900, RaceNum: 20350, CombatProfile: worldruntime.StaticActorCombatProfileTrainingDummy}}}); err != nil {
		t.Fatalf("save source static actor snapshot: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "static-actor-backup")
	if err := source.BackupTo(backupDir); err != nil {
		t.Fatalf("create validated static actor backup: %v", err)
	}
	activePath := filepath.Join(t.TempDir(), "active", "static-actors.json")
	active := staticstore.NewFileStore(activePath)
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", StaticActorStorePath: activePath},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		active,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.ValidateStaticActorStoreBackup(backupDir)
	if err != nil {
		t.Fatalf("validate static actor store backup: %v", err)
	}
	want := staticstore.SnapshotSummary{ActorCount: 1, ActorIDs: []uint64{7}, ActorNames: []string{"TrainingDummy"}}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected static actor backup validation summary: got %#v want %#v", summary, want)
	}
	if _, err := active.Load(); !errors.Is(err, staticstore.ErrSnapshotNotFound) {
		t.Fatalf("expected dry-run validate not to mutate active static actor store, got %v", err)
	}
}

func TestGameRuntimeRestoreStaticActorStoreRestoresManifestedBackup(t *testing.T) {
	sourcePath := filepath.Join(t.TempDir(), "source", "static-actors.json")
	source := staticstore.NewFileStore(sourcePath)
	backupSnapshot := staticstore.Snapshot{StaticActors: []staticstore.StaticActor{
		{EntityID: 2, Name: "Alchemist", MapIndex: 21, X: 52070, Y: 166600, RaceNum: 20001, InteractionKind: "info", InteractionRef: "lore:alchemist"},
		{EntityID: 7, Name: "TrainingDummy", MapIndex: 42, X: 1800, Y: 2900, RaceNum: 20350, CombatProfile: worldruntime.StaticActorCombatProfileTrainingDummy},
	}}
	if err := source.Save(backupSnapshot); err != nil {
		t.Fatalf("save source static actor snapshot: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "static-actor-backup")
	if err := source.BackupTo(backupDir); err != nil {
		t.Fatalf("create validated static actor backup: %v", err)
	}
	interactionPath := filepath.Join(t.TempDir(), "interaction-definitions.json")
	if err := interactionstore.NewFileStore(interactionPath).Save(interactionstore.Snapshot{Definitions: []interactionstore.Definition{
		{Kind: interactionstore.KindInfo, Ref: "lore:alchemist", Text: "Alchemist lore."},
	}}); err != nil {
		t.Fatalf("save interaction definitions: %v", err)
	}
	targetPath := filepath.Join(t.TempDir(), "restore-target", "static-actors.json")
	target := staticstore.NewFileStore(targetPath)
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", StaticActorStorePath: targetPath, InteractionStorePath: interactionPath},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		target,
		interactionstore.NewFileStore(interactionPath),
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.RestoreStaticActorStore(backupDir)
	if err != nil {
		t.Fatalf("restore static actor store: %v", err)
	}
	wantSummary := staticstore.SnapshotSummary{
		ActorCount:             2,
		InteractableActorCount: 1,
		ActorIDs:               []uint64{2, 7},
		ActorNames:             []string{"Alchemist", "TrainingDummy"},
	}
	if !reflect.DeepEqual(summary, wantSummary) {
		t.Fatalf("unexpected static actor restore summary: got %#v want %#v", summary, wantSummary)
	}
	restored, err := target.Load()
	if err != nil {
		t.Fatalf("load restored static actors: %v", err)
	}
	wantBackup := staticstore.NewFileStore(filepath.Join(backupDir, "static-actors.json"))
	wantSnapshot, err := wantBackup.Load()
	if err != nil {
		t.Fatalf("load expected backup snapshot: %v", err)
	}
	if !reflect.DeepEqual(restored, wantSnapshot) {
		t.Fatalf("unexpected restored static actors:\n got: %#v\nwant: %#v", restored, wantSnapshot)
	}
	actors := runtime.StaticActors()
	if len(actors) != 2 {
		t.Fatalf("expected restored live static actors, got %#v", actors)
	}
}

func TestGameRuntimeBackupInteractionStoreWritesManifestedBackup(t *testing.T) {
	interactionPath := filepath.Join(t.TempDir(), "state", "interaction-definitions.json")
	if err := interactionstore.NewFileStore(interactionPath).Save(interactionstore.Snapshot{Definitions: []interactionstore.Definition{
		{Kind: interactionstore.KindTalk, Ref: "npc:village_guard", Text: "Welcome to the village."},
		{Kind: interactionstore.KindInfo, Ref: "lore:alchemist", Text: "The alchemist studies forgotten herbs."},
	}}); err != nil {
		t.Fatalf("save interaction snapshot: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", InteractionStorePath: interactionPath},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		interactionstore.NewFileStore(interactionPath),
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "interaction-backup")

	summary, err := runtime.BackupInteractionStore(backupDir)
	if err != nil {
		t.Fatalf("backup interaction store: %v", err)
	}
	want := interactionstore.SnapshotSummary{
		DefinitionCount: 2,
		DefinitionKeys:  []string{"info:lore:alchemist", "talk:npc:village_guard"},
	}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected interaction backup summary: got %#v want %#v", summary, want)
	}
	if _, err := os.Stat(filepath.Join(backupDir, interactionstore.BackupManifestFilename)); err != nil {
		t.Fatalf("expected interaction backup manifest: %v", err)
	}
}

func TestGameRuntimeValidateInteractionStoreBackupDryRunsManifestedBackup(t *testing.T) {
	sourcePath := filepath.Join(t.TempDir(), "source", "interaction-definitions.json")
	source := interactionstore.NewFileStore(sourcePath)
	if err := source.Save(interactionstore.Snapshot{Definitions: []interactionstore.Definition{
		{Kind: interactionstore.KindInfo, Ref: "lore:alchemist", Text: "The alchemist studies forgotten herbs."},
	}}); err != nil {
		t.Fatalf("save source interaction snapshot: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "interaction-backup")
	if err := source.BackupTo(backupDir); err != nil {
		t.Fatalf("create validated interaction backup: %v", err)
	}
	activePath := filepath.Join(t.TempDir(), "active", "interaction-definitions.json")
	active := interactionstore.NewFileStore(activePath)
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", InteractionStorePath: activePath},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		active,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.ValidateInteractionStoreBackup(backupDir)
	if err != nil {
		t.Fatalf("validate interaction store backup: %v", err)
	}
	want := interactionstore.SnapshotSummary{
		DefinitionCount: 1,
		DefinitionKeys:  []string{"info:lore:alchemist"},
	}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected interaction backup validation summary: got %#v want %#v", summary, want)
	}
	if _, err := active.Load(); !errors.Is(err, interactionstore.ErrSnapshotNotFound) {
		t.Fatalf("expected dry-run validate not to mutate active interaction store, got %v", err)
	}
}

func TestGameRuntimeRestoreInteractionStoreRejectsLiveSessionsWithoutMutation(t *testing.T) {
	sourcePath := filepath.Join(t.TempDir(), "source", "interaction-definitions.json")
	source := interactionstore.NewFileStore(sourcePath)
	if err := source.Save(interactionstore.Snapshot{Definitions: []interactionstore.Definition{
		{Kind: interactionstore.KindInfo, Ref: "lore:restored", Text: "Restored interaction text."},
	}}); err != nil {
		t.Fatalf("save source interaction snapshot: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "interaction-backup")
	if err := source.BackupTo(backupDir); err != nil {
		t.Fatalf("create validated interaction backup: %v", err)
	}

	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	targetPath := filepath.Join(t.TempDir(), "restore-target", "interaction-definitions.json")
	target := interactionstore.NewFileStore(targetPath)
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", InteractionStorePath: targetPath},
		ticketStore,
		accounts,
		nil,
		target,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}
	owner := peerVisibilityCharacter("LiveInteractionGuard", 0x01030715, 0x02040715, 1100, 2100, 0, 101, 201)
	issuePeerTicket(t, ticketStore, "interaction-live-restore", 0x70707015, owner)
	if err := accounts.Save(accountstore.Account{Login: "interaction-live-restore", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed live-restore account: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "interaction-live-restore", 0x70707015)
	defer closeSessionFlow(t, flow)

	_, err = runtime.RestoreInteractionStore(backupDir)
	if !errors.Is(err, ErrInteractionStoreRestoreLiveSessions) {
		t.Fatalf("expected live-session interaction restore guard, got %v", err)
	}
	if _, err := target.Load(); !errors.Is(err, interactionstore.ErrSnapshotNotFound) {
		t.Fatalf("expected live-session restore guard to leave target store untouched, got %v", err)
	}
}

func TestGameRuntimeRestoreInteractionStoreRestoresManifestedBackup(t *testing.T) {
	sourcePath := filepath.Join(t.TempDir(), "source", "interaction-definitions.json")
	source := interactionstore.NewFileStore(sourcePath)
	backupSnapshot := interactionstore.Snapshot{Definitions: []interactionstore.Definition{
		{Kind: interactionstore.KindTalk, Ref: "npc:village_guard", Text: "Welcome to the village."},
		{Kind: interactionstore.KindInfo, Ref: "lore:alchemist", Text: "The alchemist studies forgotten herbs."},
	}}
	if err := source.Save(backupSnapshot); err != nil {
		t.Fatalf("save source interaction snapshot: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "interaction-backup")
	if err := source.BackupTo(backupDir); err != nil {
		t.Fatalf("create validated interaction backup: %v", err)
	}
	targetPath := filepath.Join(t.TempDir(), "restore-target", "interaction-definitions.json")
	target := interactionstore.NewFileStore(targetPath)
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", InteractionStorePath: targetPath},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		target,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.RestoreInteractionStore(backupDir)
	if err != nil {
		t.Fatalf("restore interaction store: %v", err)
	}
	wantSummary := interactionstore.SnapshotSummary{
		DefinitionCount: 2,
		DefinitionKeys:  []string{"info:lore:alchemist", "talk:npc:village_guard"},
	}
	if !reflect.DeepEqual(summary, wantSummary) {
		t.Fatalf("unexpected interaction restore summary: got %#v want %#v", summary, wantSummary)
	}
	restored, err := target.Load()
	if err != nil {
		t.Fatalf("load restored interaction snapshot: %v", err)
	}
	wantSnapshot := interactionstore.Snapshot{Definitions: []interactionstore.Definition{
		{Kind: interactionstore.KindInfo, Ref: "lore:alchemist", Text: "The alchemist studies forgotten herbs."},
		{Kind: interactionstore.KindTalk, Ref: "npc:village_guard", Text: "Welcome to the village."},
	}}
	if !reflect.DeepEqual(restored, wantSnapshot) {
		t.Fatalf("unexpected restored interaction snapshot:\n got: %#v\nwant: %#v", restored, wantSnapshot)
	}
	definition, ok := runtime.InteractionDefinition(interactionstore.KindInfo, "lore:alchemist")
	if !ok || definition.Text != "The alchemist studies forgotten herbs." {
		t.Fatalf("expected restored interaction definition to be loaded into runtime, got ok=%v definition=%#v", ok, definition)
	}
}

func TestGameRuntimeRestoreStaticActorStoreRejectsLiveSessionsWithoutMutation(t *testing.T) {
	sourcePath := filepath.Join(t.TempDir(), "source", "static-actors.json")
	source := staticstore.NewFileStore(sourcePath)
	if err := source.Save(staticstore.Snapshot{StaticActors: []staticstore.StaticActor{{EntityID: 7, Name: "TrainingDummy", MapIndex: 42, X: 1800, Y: 2900, RaceNum: 20350, CombatProfile: worldruntime.StaticActorCombatProfileTrainingDummy}}}); err != nil {
		t.Fatalf("save source static actor snapshot: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "static-actor-backup")
	if err := source.BackupTo(backupDir); err != nil {
		t.Fatalf("create validated static actor backup: %v", err)
	}

	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	targetPath := filepath.Join(t.TempDir(), "restore-target", "static-actors.json")
	target := staticstore.NewFileStore(targetPath)
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", StaticActorStorePath: targetPath},
		ticketStore,
		accounts,
		target,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}
	owner := peerVisibilityCharacter("LiveStaticGuard", 0x01030706, 0x02040706, 1100, 2100, 0, 101, 201)
	issuePeerTicket(t, ticketStore, "static-actor-live-restore", 0x70707006, owner)
	if err := accounts.Save(accountstore.Account{Login: "static-actor-live-restore", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed live-restore account: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "static-actor-live-restore", 0x70707006)
	defer closeSessionFlow(t, flow)

	_, err = runtime.RestoreStaticActorStore(backupDir)
	if !errors.Is(err, ErrStaticActorStoreRestoreLiveSessions) {
		t.Fatalf("expected live-session static actor restore guard, got %v", err)
	}
	if _, err := target.Load(); !errors.Is(err, staticstore.ErrSnapshotNotFound) {
		t.Fatalf("expected live-session restore guard to leave target store untouched, got %v", err)
	}
}

func TestGameRuntimeApplyQuestStateTransitionPersistsSnapshot(t *testing.T) {
	questStatePath := filepath.Join(t.TempDir(), "state", "quest-state.json")
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", QuestStateStorePath: questStatePath},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	result, err := runtime.ApplyQuestStateTransition(queststate.Transition{
		Character: "QuestHero",
		QuestRef:  "quest:first_steps",
		Flag:      "step",
		From:      0,
		To:        1,
	})
	if err != nil {
		t.Fatalf("apply quest state transition: %v", err)
	}
	if !result.Result.Applied || result.Result.Reason != "" || result.Result.CurrentValue != 0 {
		t.Fatalf("unexpected runtime quest transition result: %+v", result.Result)
	}
	wantSummary := queststate.SnapshotSummary{FlagCount: 1, Characters: []string{"QuestHero"}, QuestRefs: []string{"quest:first_steps"}, FlagKeys: []string{"QuestHero:quest:first_steps:step"}}
	if !reflect.DeepEqual(result.Summary, wantSummary) {
		t.Fatalf("unexpected runtime quest transition summary:\n got: %#v\nwant: %#v", result.Summary, wantSummary)
	}
	loaded, err := queststate.NewFileStore(questStatePath).Load()
	if err != nil {
		t.Fatalf("load quest state after runtime transition: %v", err)
	}
	wantSnapshot := queststate.Snapshot{Flags: []queststate.Flag{{Character: "QuestHero", QuestRef: "quest:first_steps", Name: "step", Value: 1}}}
	if !reflect.DeepEqual(loaded, wantSnapshot) {
		t.Fatalf("unexpected persisted quest state after runtime transition:\n got: %#v\nwant: %#v", loaded, wantSnapshot)
	}
}

func TestGameRuntimePreviewQuestStateTransitionDoesNotMutateStore(t *testing.T) {
	questStatePath := filepath.Join(t.TempDir(), "state", "quest-state.json")
	if err := queststate.NewFileStore(questStatePath).Save(queststate.Snapshot{Flags: []queststate.Flag{{Character: "QuestHero", QuestRef: "quest:first_steps", Name: "step", Value: 1}}}); err != nil {
		t.Fatalf("save initial quest state snapshot: %v", err)
	}
	rawBefore, err := os.ReadFile(questStatePath)
	if err != nil {
		t.Fatalf("read initial quest state snapshot: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", QuestStateStorePath: questStatePath},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	result, err := runtime.PreviewQuestStateTransition(queststate.Transition{
		Character: "AnotherHero",
		QuestRef:  "quest:first_steps",
		Flag:      "met_guard",
		From:      0,
		To:        1,
	})
	if err != nil {
		t.Fatalf("preview quest state transition: %v", err)
	}
	if !result.Result.Applied || result.Result.Reason != "" || result.Result.CurrentValue != 0 {
		t.Fatalf("unexpected runtime preview result: %+v", result.Result)
	}
	wantSummary := queststate.SnapshotSummary{FlagCount: 2, Characters: []string{"AnotherHero", "QuestHero"}, QuestRefs: []string{"quest:first_steps"}, FlagKeys: []string{"AnotherHero:quest:first_steps:met_guard", "QuestHero:quest:first_steps:step"}}
	if !reflect.DeepEqual(result.Summary, wantSummary) {
		t.Fatalf("unexpected runtime preview summary:\n got: %#v\nwant: %#v", result.Summary, wantSummary)
	}
	rawAfter, err := os.ReadFile(questStatePath)
	if err != nil {
		t.Fatalf("read post-preview quest state snapshot: %v", err)
	}
	if string(rawAfter) != string(rawBefore) {
		t.Fatalf("expected runtime preview not to rewrite snapshot:\n before: %s\n after: %s", string(rawBefore), string(rawAfter))
	}
}

func TestGameRuntimeQuestStateOverviewReturnsGroupedSnapshot(t *testing.T) {
	questStatePath := filepath.Join(t.TempDir(), "state", "quest-state.json")
	if err := queststate.NewFileStore(questStatePath).Save(queststate.Snapshot{Flags: []queststate.Flag{
		{Character: "QuestHero", QuestRef: "quest:first_steps", Name: "step", Value: 2},
		{Character: "AnotherHero", QuestRef: "quest:first_steps", Name: "met_guard", Value: 1},
	}}); err != nil {
		t.Fatalf("save quest state snapshot: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", QuestStateStorePath: questStatePath},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	overview, err := runtime.QuestStateOverview()
	if err != nil {
		t.Fatalf("read quest-state overview: %v", err)
	}
	want := queststate.Overview{
		FlagCount:      2,
		CharacterCount: 2,
		QuestCount:     1,
		QuestRefs:      []string{"quest:first_steps"},
		Characters: []queststate.CharacterSnapshot{
			{Character: "AnotherHero", Flags: []queststate.FlagSnapshot{{QuestRef: "quest:first_steps", Name: "met_guard", Value: 1}}},
			{Character: "QuestHero", Flags: []queststate.FlagSnapshot{{QuestRef: "quest:first_steps", Name: "step", Value: 2}}},
		},
		Quests: []queststate.QuestSnapshot{
			{QuestRef: "quest:first_steps", FlagCount: 2, Characters: []queststate.CharacterSnapshot{{Character: "AnotherHero", Flags: []queststate.FlagSnapshot{{QuestRef: "quest:first_steps", Name: "met_guard", Value: 1}}}, {Character: "QuestHero", Flags: []queststate.FlagSnapshot{{QuestRef: "quest:first_steps", Name: "step", Value: 2}}}}},
		},
	}
	if !reflect.DeepEqual(overview, want) {
		t.Fatalf("unexpected runtime quest-state overview:\n got: %#v\nwant: %#v", overview, want)
	}
}

func TestGameRuntimeQuestStateReturnsSortedCharacterSnapshot(t *testing.T) {
	questStatePath := filepath.Join(t.TempDir(), "state", "quest-state.json")
	if err := queststate.NewFileStore(questStatePath).Save(queststate.Snapshot{Flags: []queststate.Flag{
		{Character: "QuestHero", QuestRef: "quest:first_steps", Name: "step", Value: 2},
		{Character: "QuestHero", QuestRef: "quest:daily_check", Name: "talked_to_guide", Value: 1},
		{Character: "QuestHero", QuestRef: "quest:first_steps", Name: "met_guard", Value: 1},
		{Character: "AnotherHero", QuestRef: "quest:first_steps", Name: "step", Value: 1},
	}}); err != nil {
		t.Fatalf("save quest state snapshot: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", QuestStateStorePath: questStatePath},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	snapshot, ok, err := runtime.QuestState("QuestHero")
	if err != nil {
		t.Fatalf("read QuestHero quest state: %v", err)
	}
	if !ok {
		t.Fatal("expected QuestHero quest state snapshot")
	}
	want := CharacterQuestStateSnapshot{
		Character: "QuestHero",
		Flags: []QuestFlagSnapshot{
			{QuestRef: "quest:daily_check", Name: "talked_to_guide", Value: 1},
			{QuestRef: "quest:first_steps", Name: "met_guard", Value: 1},
			{QuestRef: "quest:first_steps", Name: "step", Value: 2},
		},
	}
	if !reflect.DeepEqual(snapshot, want) {
		t.Fatalf("unexpected QuestHero quest state snapshot:\n got: %#v\nwant: %#v", snapshot, want)
	}
	if _, ok, err := runtime.QuestState("MissingHero"); err != nil || ok {
		if err != nil {
			t.Fatalf("unexpected error for missing character quest state lookup: %v", err)
		}
		t.Fatal("expected missing character quest state lookup to fail closed")
	}
}

func TestGameRuntimeQuestStateByQuestReturnsGroupedSnapshot(t *testing.T) {
	questStatePath := filepath.Join(t.TempDir(), "state", "quest-state.json")
	if err := queststate.NewFileStore(questStatePath).Save(queststate.Snapshot{Flags: []queststate.Flag{
		{Character: "QuestHero", QuestRef: "quest:first_steps", Name: "step", Value: 2},
		{Character: "AnotherHero", QuestRef: "quest:first_steps", Name: "met_guard", Value: 1},
		{Character: "QuestHero", QuestRef: "quest:daily_check", Name: "talked_to_guide", Value: 1},
	}}); err != nil {
		t.Fatalf("save initial quest state snapshot: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", QuestStateStorePath: questStatePath},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	snapshot, ok, err := runtime.QuestStateByQuest(" quest:first_steps ")
	if err != nil {
		t.Fatalf("read quest:first_steps quest state: %v", err)
	}
	if !ok {
		t.Fatal("expected quest:first_steps quest state to exist")
	}
	want := queststate.QuestSnapshot{
		QuestRef:  "quest:first_steps",
		FlagCount: 2,
		Characters: []queststate.CharacterSnapshot{
			{Character: "AnotherHero", Flags: []queststate.FlagSnapshot{{QuestRef: "quest:first_steps", Name: "met_guard", Value: 1}}},
			{Character: "QuestHero", Flags: []queststate.FlagSnapshot{{QuestRef: "quest:first_steps", Name: "step", Value: 2}}},
		},
	}
	if !reflect.DeepEqual(snapshot, want) {
		t.Fatalf("unexpected quest:first_steps quest state snapshot:\n got: %#v\nwant: %#v", snapshot, want)
	}
	if _, ok, err := runtime.QuestStateByQuest("quest:missing_steps"); err != nil || ok {
		if err != nil {
			t.Fatalf("unexpected error for missing quest-state quest lookup: %v", err)
		}
		t.Fatal("expected missing quest-state quest lookup to return ok=false")
	}
}

func TestGameRuntimeQuestStateFlagReturnsExactFlag(t *testing.T) {
	questStatePath := filepath.Join(t.TempDir(), "state", "quest-state.json")
	if err := queststate.NewFileStore(questStatePath).Save(queststate.Snapshot{Flags: []queststate.Flag{
		{Character: "QuestHero", QuestRef: "quest:first_steps", Name: "step", Value: 2},
		{Character: "QuestHero", QuestRef: "quest:first_steps", Name: "met_guard", Value: 1},
	}}); err != nil {
		t.Fatalf("save initial quest state snapshot: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", QuestStateStorePath: questStatePath},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	flag, ok, err := runtime.QuestStateFlag(" QuestHero ", " quest:first_steps ", " step ")
	if err != nil {
		t.Fatalf("read QuestHero quest flag: %v", err)
	}
	if !ok {
		t.Fatal("expected QuestHero step flag to exist")
	}
	want := queststate.Flag{Character: "QuestHero", QuestRef: "quest:first_steps", Name: "step", Value: 2}
	if flag != want {
		t.Fatalf("unexpected QuestHero step flag:\n got: %#v\nwant: %#v", flag, want)
	}
	if _, ok, err := runtime.QuestStateFlag("QuestHero", "quest:first_steps", "missing_flag"); err != nil || ok {
		if err != nil {
			t.Fatalf("unexpected error for missing quest-state flag lookup: %v", err)
		}
		t.Fatal("expected missing quest-state flag lookup to return ok=false")
	}
}

func TestGameRuntimeQuestStateTreatsMissingStoreAsEmptySnapshot(t *testing.T) {
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", QuestStateStorePath: filepath.Join(t.TempDir(), "missing", "quest-state.json")},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	if _, ok, err := runtime.QuestState("QuestHero"); err != nil || ok {
		if err != nil {
			t.Fatalf("unexpected error for missing quest-state store: %v", err)
		}
		t.Fatal("expected missing quest-state store to report no character snapshot")
	}
}

func TestGameRuntimeQuestStateReturnsErrorForInvalidCommittedSnapshot(t *testing.T) {
	questStatePath := filepath.Join(t.TempDir(), "state", "quest-state.json")
	if err := os.MkdirAll(filepath.Dir(questStatePath), 0o755); err != nil {
		t.Fatalf("mkdir quest state dir: %v", err)
	}
	if err := os.WriteFile(questStatePath, []byte(`{"flags":[{"character":"QuestHero","quest_ref":"quest:first_steps","name":"step","value":0}]}`), 0o644); err != nil {
		t.Fatalf("write invalid quest state snapshot: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", QuestStateStorePath: questStatePath},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	if _, ok, err := runtime.QuestState("QuestHero"); err == nil || ok {
		t.Fatalf("expected invalid committed quest-state snapshot to fail closed, ok=%v err=%v", ok, err)
	}
}

func TestGameRuntimePersistenceStatusReportsRestoreBlockedWhileLiveCharacterSelected(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		ticketStore,
		accounts,
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}
	owner := peerVisibilityCharacter("StatusRestoreGuard", 0x01030704, 0x02040704, 1100, 2100, 0, 101, 201)
	issuePeerTicket(t, ticketStore, "status-restore-guard", 0x70707004, owner)
	if err := accounts.Save(accountstore.Account{Login: "status-restore-guard", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed status restore guard account: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "status-restore-guard", 0x70707004)

	status := runtime.PersistenceStatus()
	if status.LiveSelectedCharacterCount != 1 {
		t.Fatalf("expected one live selected character, got %d", status.LiveSelectedCharacterCount)
	}
	if !status.AccountStore.RestoreBlockedByLiveSessions {
		t.Fatal("expected account restore to report live-session block")
	}
	if !status.ItemTemplateStore.RestoreBlockedByLiveSessions {
		t.Fatal("expected item-template restore to report live-session block")
	}

	closeSessionFlow(t, flow)
	status = runtime.PersistenceStatus()
	if status.LiveSelectedCharacterCount != 0 {
		t.Fatalf("expected live selected character count to drop after close, got %d", status.LiveSelectedCharacterCount)
	}
	if status.AccountStore.RestoreBlockedByLiveSessions {
		t.Fatal("expected account restore block to clear after close")
	}
	if status.ItemTemplateStore.RestoreBlockedByLiveSessions {
		t.Fatal("expected item-template restore block to clear after close")
	}
}

func TestGameRuntimeRestoreAccountStoreFailsClosedForInvalidBackup(t *testing.T) {
	backupDir := t.TempDir()
	path := filepath.Join(backupDir, "6d6b6d6b.json")
	if err := os.WriteFile(path, []byte(`{"login":"mkmk","empire":2,"characters":[`), 0o644); err != nil {
		t.Fatalf("write corrupt backup: %v", err)
	}
	active := accountstore.NewFileStore(filepath.Join(t.TempDir(), "active"))
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, nil, active)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	_, err = runtime.RestoreAccountStore(backupDir)
	if !errors.Is(err, accountstore.ErrInvalidAccount) {
		t.Fatalf("expected ErrInvalidAccount, got %v", err)
	}
	if summary, err := active.Validate(); err != nil || summary.AccountCount != 0 {
		t.Fatalf("expected active store to remain empty, summary=%#v err=%v", summary, err)
	}
}

func TestGameRuntimeValidateAccountStoreBackupDryRunsRestoreSource(t *testing.T) {
	source := accountstore.NewFileStore(t.TempDir())
	if err := source.Save(accountstore.Account{Login: "mkmk", Empire: 2, Characters: []loginticket.Character{{ID: 1, Name: "MkmkWar"}}}); err != nil {
		t.Fatalf("save source account: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "backup")
	if err := source.BackupTo(backupDir); err != nil {
		t.Fatalf("create validated backup: %v", err)
	}
	active := accountstore.NewFileStore(filepath.Join(t.TempDir(), "active"))
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, nil, active)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.ValidateAccountStoreBackup(backupDir)
	if err != nil {
		t.Fatalf("validate account store backup: %v", err)
	}
	want := accountstore.SnapshotSummary{AccountCount: 1, CharacterCount: 1, Logins: []string{"mkmk"}}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected backup validation summary: got %#v want %#v", summary, want)
	}
	if activeSummary, err := active.Validate(); err != nil || activeSummary.AccountCount != 0 {
		t.Fatalf("expected dry-run validation not to mutate active store, summary=%#v err=%v", activeSummary, err)
	}
}

func TestGameRuntimeValidateAccountStoreBackupReportsCrashTemps(t *testing.T) {
	source := accountstore.NewFileStore(t.TempDir())
	if err := source.Save(accountstore.Account{Login: "mkmk", Empire: 2, Characters: []loginticket.Character{{ID: 1, Name: "MkmkWar"}}}); err != nil {
		t.Fatalf("save source account: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "backup")
	if err := source.BackupTo(backupDir); err != nil {
		t.Fatalf("create validated backup: %v", err)
	}
	if err := os.WriteFile(filepath.Join(backupDir, ".account-crashed.json"), []byte(`{"not":"committed"}`), 0o644); err != nil {
		t.Fatalf("write backup crash temp: %v", err)
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, nil, accountstore.NewFileStore(filepath.Join(t.TempDir(), "active")))
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.ValidateAccountStoreBackup(backupDir)
	if err != nil {
		t.Fatalf("validate account store backup: %v", err)
	}
	want := accountstore.SnapshotSummary{AccountCount: 1, CharacterCount: 1, Logins: []string{"mkmk"}, CrashTempCount: 1, CrashTempFiles: []string{".account-crashed.json"}}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected backup crash-temp summary: got %#v want %#v", summary, want)
	}
}

func TestGameRuntimeValidateAccountStoreBackupFailsClosedForInvalidManifest(t *testing.T) {
	backupDir := t.TempDir()
	backup := accountstore.NewFileStore(backupDir)
	if err := backup.Save(accountstore.Account{Login: "mkmk", Empire: 2}); err != nil {
		t.Fatalf("save backup account: %v", err)
	}
	if err := os.WriteFile(filepath.Join(backupDir, accountstore.BackupManifestFilename), []byte(`{"format":"manual"}`), 0o644); err != nil {
		t.Fatalf("write invalid backup manifest: %v", err)
	}
	active := accountstore.NewFileStore(filepath.Join(t.TempDir(), "active"))
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, nil, active)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	_, err = runtime.ValidateAccountStoreBackup(backupDir)
	if !errors.Is(err, accountstore.ErrInvalidBackupManifest) {
		t.Fatalf("expected ErrInvalidBackupManifest, got %v", err)
	}
}

func TestGameRuntimeValidateAccountStoreReportsCrashTempFiles(t *testing.T) {
	accountDir := t.TempDir()
	accounts := accountstore.NewFileStore(accountDir)
	if err := accounts.Save(accountstore.Account{Login: "mkmk", Empire: 2}); err != nil {
		t.Fatalf("save account: %v", err)
	}
	if err := os.WriteFile(filepath.Join(accountDir, ".account-crashed.json"), []byte(`{"not":"committed"}`), 0o644); err != nil {
		t.Fatalf("write account temp file: %v", err)
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, nil, accounts)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.ValidateAccountStore()
	if err != nil {
		t.Fatalf("validate account store: %v", err)
	}
	if summary.CrashTempCount != 1 || !reflect.DeepEqual(summary.CrashTempFiles, []string{".account-crashed.json"}) {
		t.Fatalf("unexpected crash temp summary: %#v", summary)
	}
}

func TestGameRuntimeCleanupAccountStoreCrashTempFilesRemovesResidue(t *testing.T) {
	accountDir := t.TempDir()
	accounts := accountstore.NewFileStore(accountDir)
	if err := accounts.Save(accountstore.Account{Login: "mkmk", Empire: 2}); err != nil {
		t.Fatalf("save account: %v", err)
	}
	if err := os.WriteFile(filepath.Join(accountDir, ".account-crashed.json"), []byte(`{"not":"committed"}`), 0o644); err != nil {
		t.Fatalf("write account temp file: %v", err)
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, nil, accounts)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.CleanupAccountStoreCrashTempFiles()
	if err != nil {
		t.Fatalf("cleanup account crash temp files: %v", err)
	}
	want := accountstore.SnapshotSummary{AccountCount: 1, Logins: []string{"mkmk"}}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected cleanup summary: got %#v want %#v", summary, want)
	}
	if _, err := os.Stat(filepath.Join(accountDir, ".account-crashed.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected account crash temp to be removed, stat err=%v", err)
	}
}

func TestGameRuntimeValidateLoginTicketStoreDryRunsTicketHandoffState(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	issuedAt := time.Date(2026, 4, 17, 10, 21, 0, 0, time.UTC)
	if err := store.Issue(loginticket.Ticket{Login: "zeta", LoginKey: 0x02000000, IssuedAt: issuedAt}); err != nil {
		t.Fatalf("issue zeta ticket: %v", err)
	}
	if err := store.Issue(loginticket.Ticket{Login: "alpha", LoginKey: 0x01000000, IssuedAt: issuedAt}); err != nil {
		t.Fatalf("issue alpha ticket: %v", err)
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.ValidateLoginTicketStore()
	if err != nil {
		t.Fatalf("validate login ticket store: %v", err)
	}
	want := loginticket.SnapshotSummary{TicketCount: 2, Logins: []string{"alpha", "zeta"}, LoginKeys: []uint32{0x01000000, 0x02000000}, OldestIssuedAt: minimalTimePtr(issuedAt), NewestIssuedAt: minimalTimePtr(issuedAt)}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected login ticket validation summary: got %#v want %#v", summary, want)
	}
	if _, err := store.Load("alpha", 0x01000000); err != nil {
		t.Fatalf("expected dry-run validation not to consume alpha ticket: %v", err)
	}
}

func TestGameRuntimeValidateLoginTicketStoreReportsCrashTempFiles(t *testing.T) {
	ticketDir := t.TempDir()
	store := loginticket.NewFileStore(ticketDir)
	issuedAt := time.Date(2026, 4, 17, 10, 21, 0, 0, time.UTC)
	if err := store.Issue(loginticket.Ticket{Login: "mkmk", LoginKey: 0x01020304, IssuedAt: issuedAt}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ticketDir, ".ticket-crashed.json"), []byte(`{"not":"committed"}`), 0o644); err != nil {
		t.Fatalf("write ticket temp file: %v", err)
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.ValidateLoginTicketStore()
	if err != nil {
		t.Fatalf("validate login ticket store: %v", err)
	}
	if summary.CrashTempCount != 1 || !reflect.DeepEqual(summary.CrashTempFiles, []string{".ticket-crashed.json"}) {
		t.Fatalf("unexpected crash temp summary: %#v", summary)
	}
}

func TestGameRuntimeCleanupLoginTicketStoreCrashTempFilesRemovesResidue(t *testing.T) {
	ticketDir := t.TempDir()
	store := loginticket.NewFileStore(ticketDir)
	issuedAt := time.Date(2026, 4, 17, 10, 21, 0, 0, time.UTC)
	if err := store.Issue(loginticket.Ticket{Login: "mkmk", LoginKey: 0x01020304, IssuedAt: issuedAt}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ticketDir, ".ticket-crashed.json"), []byte(`{"not":"committed"}`), 0o644); err != nil {
		t.Fatalf("write ticket temp file: %v", err)
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.CleanupLoginTicketStoreCrashTempFiles()
	if err != nil {
		t.Fatalf("cleanup login ticket crash temp files: %v", err)
	}
	want := loginticket.SnapshotSummary{TicketCount: 1, Logins: []string{"mkmk"}, LoginKeys: []uint32{0x01020304}, OldestIssuedAt: minimalTimePtr(issuedAt), NewestIssuedAt: minimalTimePtr(issuedAt)}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected cleanup summary: got %#v want %#v", summary, want)
	}
	if _, err := os.Stat(filepath.Join(ticketDir, ".ticket-crashed.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected login ticket crash temp to be removed, stat err=%v", err)
	}
	if _, err := store.Load("mkmk", 0x01020304); err != nil {
		t.Fatalf("expected cleanup not to consume committed ticket: %v", err)
	}
}

func TestGameRuntimeCleanupLoginTicketStoreCrashTempFilesFailsClosedForCorruptTicket(t *testing.T) {
	ticketDir := t.TempDir()
	store := loginticket.NewFileStore(ticketDir)
	if err := os.WriteFile(filepath.Join(ticketDir, "01020304.json"), []byte(`{"login":"mkmk","login_key":16909060,"issued_at":"2026-04-17T10:21:00Z","characters":[`), 0o644); err != nil {
		t.Fatalf("write corrupt login ticket: %v", err)
	}
	crashTemp := filepath.Join(ticketDir, ".ticket-crashed.json")
	if err := os.WriteFile(crashTemp, []byte(`{"not":"committed"}`), 0o644); err != nil {
		t.Fatalf("write ticket temp file: %v", err)
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	_, err = runtime.CleanupLoginTicketStoreCrashTempFiles()
	if !errors.Is(err, loginticket.ErrInvalidTicket) {
		t.Fatalf("expected ErrInvalidTicket, got %v", err)
	}
	if _, err := os.Stat(crashTemp); err != nil {
		t.Fatalf("expected crash temp file to remain after failed cleanup: %v", err)
	}
}

func TestGameRuntimePreviewLoginTicketStoreIssuedBeforeReportsStaleTicketsWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	oldIssuedAt := time.Date(2026, 4, 17, 10, 0, 0, 0, time.UTC)
	cutoff := time.Date(2026, 4, 17, 11, 0, 0, 0, time.UTC)
	newIssuedAt := time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC)
	for _, ticket := range []loginticket.Ticket{
		{Login: "old", LoginKey: 0x01000000, IssuedAt: oldIssuedAt},
		{Login: "new", LoginKey: 0x02000000, IssuedAt: newIssuedAt},
	} {
		if err := ticketStore.Issue(ticket); err != nil {
			t.Fatalf("issue ticket %s: %v", ticket.Login, err)
		}
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.PreviewLoginTicketStoreIssuedBefore(cutoff)
	if err != nil {
		t.Fatalf("preview stale login tickets: %v", err)
	}
	want := loginticket.IssuedBeforePreviewSummary{
		IssuedBefore:   cutoff,
		StaleCount:     1,
		StaleLogins:    []string{"old"},
		StaleLoginKeys: []uint32{0x01000000},
		Current: loginticket.SnapshotSummary{
			TicketCount:    2,
			Logins:         []string{"new", "old"},
			LoginKeys:      []uint32{0x02000000, 0x01000000},
			OldestIssuedAt: minimalTimePtr(oldIssuedAt),
			NewestIssuedAt: minimalTimePtr(newIssuedAt),
		},
	}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected stale preview summary: got %#v want %#v", summary, want)
	}
	if _, err := ticketStore.Load("old", 0x01000000); err != nil {
		t.Fatalf("expected old ticket to remain after preview: %v", err)
	}
	if _, err := ticketStore.Load("new", 0x02000000); err != nil {
		t.Fatalf("expected new ticket to remain after preview: %v", err)
	}
}

func TestGameRuntimeCleanupLoginTicketStoreIssuedBeforeRemovesOnlyStaleTickets(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	oldIssuedAt := time.Date(2026, 4, 17, 10, 0, 0, 0, time.UTC)
	cutoff := time.Date(2026, 4, 17, 11, 0, 0, 0, time.UTC)
	newIssuedAt := time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC)
	for _, ticket := range []loginticket.Ticket{
		{Login: "old", LoginKey: 0x01000000, IssuedAt: oldIssuedAt},
		{Login: "new", LoginKey: 0x02000000, IssuedAt: newIssuedAt},
	} {
		if err := ticketStore.Issue(ticket); err != nil {
			t.Fatalf("issue ticket %s: %v", ticket.Login, err)
		}
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.CleanupLoginTicketStoreIssuedBefore(cutoff)
	if err != nil {
		t.Fatalf("cleanup stale login tickets: %v", err)
	}
	want := loginticket.IssuedBeforeCleanupSummary{
		IssuedBefore:     cutoff,
		RemovedCount:     1,
		RemovedLogins:    []string{"old"},
		RemovedLoginKeys: []uint32{0x01000000},
		Remaining: loginticket.SnapshotSummary{
			TicketCount:    1,
			Logins:         []string{"new"},
			LoginKeys:      []uint32{0x02000000},
			OldestIssuedAt: minimalTimePtr(newIssuedAt),
			NewestIssuedAt: minimalTimePtr(newIssuedAt),
		},
	}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected stale cleanup summary: got %#v want %#v", summary, want)
	}
	if _, err := ticketStore.Load("old", 0x01000000); !errors.Is(err, loginticket.ErrTicketNotFound) {
		t.Fatalf("expected old ticket to be removed, got %v", err)
	}
	if _, err := ticketStore.Load("new", 0x02000000); err != nil {
		t.Fatalf("expected new ticket to remain: %v", err)
	}
}

func TestGameRuntimeValidateLoginTicketStoreFailsClosedForCorruptTicket(t *testing.T) {
	dir := t.TempDir()
	store := loginticket.NewFileStore(dir)
	if err := os.WriteFile(filepath.Join(dir, "01020304.json"), []byte(`{"login":"mkmk","login_key":16909060,"issued_at":"2026-04-17T10:21:00Z","characters":[`), 0o644); err != nil {
		t.Fatalf("write corrupt login ticket: %v", err)
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	_, err = runtime.ValidateLoginTicketStore()
	if !errors.Is(err, loginticket.ErrInvalidTicket) {
		t.Fatalf("expected ErrInvalidTicket, got %v", err)
	}
}

func TestGameRuntimeValidateItemTemplateStoreDryRunsAuthoredTemplateState(t *testing.T) {
	itemDir := t.TempDir()
	itemPath := filepath.Join(itemDir, "item-templates.json")
	items := itemcatalog.NewFileStore(itemPath)
	if err := items.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{
		{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200},
		{Vnum: 11200, Name: "Wooden Sword", Stackable: false, MaxCount: 1, EquipSlot: "weapon"},
	}}); err != nil {
		t.Fatalf("save item templates: %v", err)
	}
	if err := os.WriteFile(filepath.Join(itemDir, ".item-templates-crashed.json"), []byte(`{"not":"committed"}`), 0o644); err != nil {
		t.Fatalf("write item template temp file: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, nil, nil, items, nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.ValidateItemTemplateStore()
	if err != nil {
		t.Fatalf("validate item template store: %v", err)
	}
	want := itemcatalog.SnapshotSummary{TemplateCount: 2, Vnums: []uint32{11200, 27001}, CrashTempCount: 1, CrashTempFiles: []string{".item-templates-crashed.json"}}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected item template validation summary: got %#v want %#v", summary, want)
	}
}

func TestGameRuntimeRejectsStackableEquipmentItemTemplateSnapshot(t *testing.T) {
	itemDir := t.TempDir()
	itemPath := filepath.Join(itemDir, "item-templates.json")
	if err := os.WriteFile(itemPath, []byte(`{
  "templates": [
    {
      "vnum": 11201,
      "name": "Stackable Weapon Token",
      "stackable": true,
      "max_count": 200,
      "equip_slot": "weapon"
    }
  ]
}
`), 0o644); err != nil {
		t.Fatalf("write stackable equipment item-template snapshot: %v", err)
	}
	items := itemcatalog.NewFileStore(itemPath)

	_, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, nil, nil, items, nil)
	if !errors.Is(err, itemcatalog.ErrInvalidSnapshot) {
		t.Fatalf("expected ErrInvalidSnapshot for stackable equipment item-template runtime boot, got %v", err)
	}
}

func TestGameRuntimeCleanupItemTemplateStoreCrashTempFilesRemovesResidueAfterValidation(t *testing.T) {
	itemDir := t.TempDir()
	itemPath := filepath.Join(itemDir, "item-templates.json")
	items := itemcatalog.NewFileStore(itemPath)
	if err := items.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200}}}); err != nil {
		t.Fatalf("save item templates: %v", err)
	}
	if err := os.WriteFile(filepath.Join(itemDir, ".item-templates-crashed.json"), []byte(`{"not":"committed"}`), 0o644); err != nil {
		t.Fatalf("write item template temp file: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, nil, nil, items, nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.CleanupItemTemplateStoreCrashTempFiles()
	if err != nil {
		t.Fatalf("cleanup item template store crash temp files: %v", err)
	}
	want := itemcatalog.SnapshotSummary{TemplateCount: 1, Vnums: []uint32{27001}}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected item template post-cleanup summary: got %#v want %#v", summary, want)
	}
	if _, err := os.Stat(filepath.Join(itemDir, ".item-templates-crashed.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected item template crash temp to be removed, stat err=%v", err)
	}
}

func TestGameRuntimeBackupItemTemplateStoreWritesManifestedBackup(t *testing.T) {
	itemDir := t.TempDir()
	itemPath := filepath.Join(itemDir, "item-templates.json")
	items := itemcatalog.NewFileStore(itemPath)
	if err := items.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{
		{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200},
		{Vnum: 11200, Name: "Wooden Sword", Stackable: false, MaxCount: 1, EquipSlot: "weapon"},
	}}); err != nil {
		t.Fatalf("save item templates: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, nil, nil, items, nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "item-template-backup")

	summary, err := runtime.BackupItemTemplateStore(backupDir)
	if err != nil {
		t.Fatalf("backup item template store: %v", err)
	}
	want := itemcatalog.SnapshotSummary{TemplateCount: 2, Vnums: []uint32{11200, 27001}}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected item template backup summary: got %#v want %#v", summary, want)
	}
	if _, err := os.Stat(filepath.Join(backupDir, itemcatalog.BackupManifestFilename)); err != nil {
		t.Fatalf("expected item template backup manifest: %v", err)
	}
}

func TestGameRuntimeRejectsEmbeddedNULItemTemplateNameAtBoot(t *testing.T) {
	itemDir := t.TempDir()
	itemPath := filepath.Join(itemDir, "item-templates.json")
	if err := os.WriteFile(itemPath, []byte(`{"templates":[{"vnum":27001,"name":"Small\u0000Red Potion","stackable":true,"max_count":200}]}`), 0o644); err != nil {
		t.Fatalf("write embedded-NUL item template snapshot: %v", err)
	}
	items := itemcatalog.NewFileStore(itemPath)

	_, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, nil, nil, items, nil)
	if !errors.Is(err, itemcatalog.ErrInvalidSnapshot) {
		t.Fatalf("expected embedded-NUL item template name to reject runtime boot with ErrInvalidSnapshot, got %v", err)
	}
}

func TestGameRuntimeValidateItemTemplateStoreBackupDryRunsManifestedBackup(t *testing.T) {
	itemDir := t.TempDir()
	itemPath := filepath.Join(itemDir, "item-templates.json")
	items := itemcatalog.NewFileStore(itemPath)
	if err := items.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200}}}); err != nil {
		t.Fatalf("save item templates: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "item-template-backup")
	if err := items.BackupTo(backupDir); err != nil {
		t.Fatalf("backup item templates: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, nil, nil, items, nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.ValidateItemTemplateStoreBackup(backupDir)
	if err != nil {
		t.Fatalf("validate item template store backup: %v", err)
	}
	want := itemcatalog.SnapshotSummary{TemplateCount: 1, Vnums: []uint32{27001}}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected item template backup validation summary: got %#v want %#v", summary, want)
	}
}

func TestGameRuntimeValidateItemTemplateStoreBackupReportsCrashTemps(t *testing.T) {
	itemDir := t.TempDir()
	itemPath := filepath.Join(itemDir, "item-templates.json")
	items := itemcatalog.NewFileStore(itemPath)
	if err := items.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200}}}); err != nil {
		t.Fatalf("save item templates: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "item-template-backup")
	if err := items.BackupTo(backupDir); err != nil {
		t.Fatalf("backup item templates: %v", err)
	}
	if err := os.WriteFile(filepath.Join(backupDir, ".item-templates-crashed.json"), []byte(`{"not":"committed"}`), 0o644); err != nil {
		t.Fatalf("write backup crash temp: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, nil, nil, items, nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.ValidateItemTemplateStoreBackup(backupDir)
	if err != nil {
		t.Fatalf("validate item template store backup: %v", err)
	}
	want := itemcatalog.SnapshotSummary{TemplateCount: 1, Vnums: []uint32{27001}, CrashTempCount: 1, CrashTempFiles: []string{".item-templates-crashed.json"}}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected item-template backup crash-temp summary: got %#v want %#v", summary, want)
	}
}

func TestGameRuntimePersistenceStatusReportsAllStoreSummaries(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	oldIssuedAt := time.Date(2026, 4, 17, 9, 30, 0, 0, time.UTC)
	issuedAt := time.Date(2026, 4, 17, 10, 21, 0, 0, time.UTC)
	if err := ticketStore.Issue(loginticket.Ticket{Login: "old", LoginKey: 0x01020303, IssuedAt: oldIssuedAt}); err != nil {
		t.Fatalf("issue old login ticket: %v", err)
	}
	if err := ticketStore.Issue(loginticket.Ticket{Login: "mkmk", LoginKey: 0x01020304, IssuedAt: issuedAt}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	accountStore := accountstore.NewFileStore(t.TempDir())
	if err := accountStore.Save(accountstore.Account{Login: "mkmk", Empire: 2, Characters: []loginticket.Character{{ID: 1, Name: "MkmkWar"}}}); err != nil {
		t.Fatalf("save account snapshot: %v", err)
	}
	itemPath := filepath.Join(t.TempDir(), "item-templates.json")
	itemStore := itemcatalog.NewFileStore(itemPath)
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200}}}); err != nil {
		t.Fatalf("save item template snapshot: %v", err)
	}
	staticPath := filepath.Join(t.TempDir(), "static-actors.json")
	staticStore := staticstore.NewFileStore(staticPath)
	if err := staticStore.Save(staticstore.Snapshot{StaticActors: []staticstore.StaticActor{{EntityID: 7, Name: "TrainingDummy", MapIndex: 42, X: 1800, Y: 2900, RaceNum: 20350, CombatProfile: worldruntime.StaticActorCombatProfileTrainingDummy}}}); err != nil {
		t.Fatalf("save static actor snapshot: %v", err)
	}
	interactionPath := filepath.Join(t.TempDir(), "interaction-definitions.json")
	interactionStore := interactionstore.NewFileStore(interactionPath)
	if err := interactionStore.Save(interactionstore.Snapshot{Definitions: []interactionstore.Definition{{Kind: interactionstore.KindInfo, Ref: "lore:alchemist", Text: "The alchemist studies forgotten herbs."}}}); err != nil {
		t.Fatalf("save interaction snapshot: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accountStore, staticStore, interactionStore, itemStore, nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	status := runtime.PersistenceStatus()
	if !status.OK {
		t.Fatalf("expected aggregate persistence status to be ok: %#v", status)
	}
	if !status.AccountStore.Valid || status.AccountStore.Path != accountStore.Dir() {
		t.Fatalf("unexpected account store status: %#v", status.AccountStore)
	}
	wantAccount := accountstore.SnapshotSummary{AccountCount: 1, CharacterCount: 1, Logins: []string{"mkmk"}}
	if !reflect.DeepEqual(status.AccountStore.Summary, wantAccount) {
		t.Fatalf("unexpected account store summary: got %#v want %#v", status.AccountStore.Summary, wantAccount)
	}
	if !status.LoginTicketStore.Valid || status.LoginTicketStore.Path != ticketStore.Dir() {
		t.Fatalf("unexpected login ticket store status: %#v", status.LoginTicketStore)
	}
	wantTickets := loginticket.SnapshotSummary{
		TicketCount:    2,
		Logins:         []string{"mkmk", "old"},
		LoginKeys:      []uint32{0x01020304, 0x01020303},
		OldestIssuedAt: minimalTimePtr(oldIssuedAt),
		NewestIssuedAt: minimalTimePtr(issuedAt),
	}
	if !reflect.DeepEqual(status.LoginTicketStore.Summary, wantTickets) {
		t.Fatalf("unexpected login ticket store summary: got %#v want %#v", status.LoginTicketStore.Summary, wantTickets)
	}
	if !status.ItemTemplateStore.Valid || status.ItemTemplateStore.Path != itemStore.Path() {
		t.Fatalf("unexpected item template store status: %#v", status.ItemTemplateStore)
	}
	wantItems := itemcatalog.SnapshotSummary{TemplateCount: 1, Vnums: []uint32{27001}}
	if !reflect.DeepEqual(status.ItemTemplateStore.Summary, wantItems) {
		t.Fatalf("unexpected item template store summary: got %#v want %#v", status.ItemTemplateStore.Summary, wantItems)
	}
	if !status.StaticActorStore.Valid || status.StaticActorStore.Path != staticStore.Path() {
		t.Fatalf("unexpected static actor store status: %#v", status.StaticActorStore)
	}
	wantStaticActors := staticstore.SnapshotSummary{ActorCount: 1, ActorIDs: []uint64{7}, ActorNames: []string{"TrainingDummy"}}
	if !reflect.DeepEqual(status.StaticActorStore.Summary, wantStaticActors) {
		t.Fatalf("unexpected static actor store summary: got %#v want %#v", status.StaticActorStore.Summary, wantStaticActors)
	}
	if !status.InteractionStore.Valid || status.InteractionStore.Path != interactionStore.Path() {
		t.Fatalf("unexpected interaction store status: %#v", status.InteractionStore)
	}
	wantInteractions := interactionstore.SnapshotSummary{DefinitionCount: 1, DefinitionKeys: []string{"info:lore:alchemist"}}
	if !reflect.DeepEqual(status.InteractionStore.Summary, wantInteractions) {
		t.Fatalf("unexpected interaction store summary: got %#v want %#v", status.InteractionStore.Summary, wantInteractions)
	}
}

func TestGameRuntimePersistenceStatusReportsAccountEmptyCharacterSlots(t *testing.T) {
	accountStore := accountstore.NewFileStore(t.TempDir())
	if err := accountStore.Save(accountstore.Account{Login: "mkmk", Empire: 2, Characters: []loginticket.Character{{ID: 1, Name: "MkmkWar"}, {}, {ID: 2, Name: "MkmkSura"}}}); err != nil {
		t.Fatalf("save account snapshot with empty slot: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), accountStore, nil, nil, itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")), nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	status := runtime.PersistenceStatus()
	if !status.OK || !status.AccountStore.Valid {
		t.Fatalf("expected aggregate persistence status to be ok: %#v", status)
	}
	want := accountstore.SnapshotSummary{AccountCount: 1, CharacterCount: 3, EmptyCharacterSlotCount: 1, Logins: []string{"mkmk"}}
	if !reflect.DeepEqual(status.AccountStore.Summary, want) {
		t.Fatalf("unexpected empty-slot account summary: got %#v want %#v", status.AccountStore.Summary, want)
	}
}

func TestGameRuntimePersistenceStatusReportsLoginTicketEmptyCharacterSlots(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	issuedAt := time.Date(2026, 4, 17, 10, 21, 0, 0, time.UTC)
	if err := ticketStore.Issue(loginticket.Ticket{Login: "mkmk", LoginKey: 0x01020304, IssuedAt: issuedAt, Characters: []loginticket.Character{{ID: 1, Name: "MkmkWar"}, {}, {ID: 2, Name: "MkmkSura"}, {}}}); err != nil {
		t.Fatalf("issue login ticket with empty character slots: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accountstore.NewFileStore(t.TempDir()), nil, nil, itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")), nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	status := runtime.PersistenceStatus()
	if !status.OK || !status.LoginTicketStore.Valid {
		t.Fatalf("expected aggregate persistence status to be ok: %#v", status)
	}
	want := loginticket.SnapshotSummary{
		TicketCount:             1,
		CharacterCount:          4,
		EmptyCharacterSlotCount: 2,
		Logins:                  []string{"mkmk"},
		LoginKeys:               []uint32{0x01020304},
		OldestIssuedAt:          minimalTimePtr(issuedAt),
		NewestIssuedAt:          minimalTimePtr(issuedAt),
	}
	if !reflect.DeepEqual(status.LoginTicketStore.Summary, want) {
		t.Fatalf("unexpected empty-slot login-ticket summary: got %#v want %#v", status.LoginTicketStore.Summary, want)
	}
}

func TestGameRuntimePersistenceStatusReportsContentStoreFailureWithoutMaskingOtherStores(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	if err := ticketStore.Issue(loginticket.Ticket{Login: "mkmk", LoginKey: 0x01020304}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	accountStore := accountstore.NewFileStore(t.TempDir())
	if err := accountStore.Save(accountstore.Account{Login: "mkmk", Empire: 2}); err != nil {
		t.Fatalf("save account snapshot: %v", err)
	}
	staticPath := filepath.Join(t.TempDir(), "static-actors.json")
	staticStore := staticstore.NewFileStore(staticPath)
	if err := staticStore.Save(staticstore.Snapshot{StaticActors: []staticstore.StaticActor{{EntityID: 7, Name: "TrainingDummy", MapIndex: 42, X: 1800, Y: 2900, RaceNum: 20350, CombatProfile: worldruntime.StaticActorCombatProfileTrainingDummy}}}); err != nil {
		t.Fatalf("save static actor snapshot: %v", err)
	}
	interactionPath := filepath.Join(t.TempDir(), "interaction-definitions.json")
	interactionStore := interactionstore.NewFileStore(interactionPath)
	if err := interactionStore.Save(interactionstore.Snapshot{Definitions: []interactionstore.Definition{{Kind: interactionstore.KindInfo, Ref: "lore:alchemist", Text: "The alchemist studies forgotten herbs."}}}); err != nil {
		t.Fatalf("save interaction snapshot: %v", err)
	}
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accountStore, staticStore, interactionStore, itemStore, nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}
	if err := os.WriteFile(staticPath, []byte(`{"static_actors":[`), 0o644); err != nil {
		t.Fatalf("corrupt static actor store after boot: %v", err)
	}

	status := runtime.PersistenceStatus()
	if status.OK {
		t.Fatalf("expected aggregate persistence status to report static actor failure: %#v", status)
	}
	if status.StaticActorStore.Valid || status.StaticActorStore.Error == "" {
		t.Fatalf("expected static actor store status to carry validation error: %#v", status.StaticActorStore)
	}
	if !status.AccountStore.Valid || !status.LoginTicketStore.Valid || !status.ItemTemplateStore.Valid || !status.InteractionStore.Valid {
		t.Fatalf("expected other persistence stores to remain valid after static actor failure: %#v", status)
	}
}

func TestGameRuntimePersistenceStatusRejectsSymlinkedContentSnapshots(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	if err := ticketStore.Issue(loginticket.Ticket{Login: "mkmk", LoginKey: 0x01020304}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	accountStore := accountstore.NewFileStore(t.TempDir())
	if err := accountStore.Save(accountstore.Account{Login: "mkmk", Empire: 2}); err != nil {
		t.Fatalf("save account snapshot: %v", err)
	}
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	staticPath := filepath.Join(t.TempDir(), "static-actors.json")
	staticStore := staticstore.NewFileStore(staticPath)
	if err := staticStore.Save(staticstore.Snapshot{StaticActors: []staticstore.StaticActor{{EntityID: 7, Name: "TrainingDummy", MapIndex: 42, X: 1800, Y: 2900, RaceNum: 20350, CombatProfile: worldruntime.StaticActorCombatProfileTrainingDummy}}}); err != nil {
		t.Fatalf("save static actor snapshot: %v", err)
	}
	interactionPath := filepath.Join(t.TempDir(), "interaction-definitions.json")
	interactionStore := interactionstore.NewFileStore(interactionPath)
	if err := interactionStore.Save(interactionstore.Snapshot{Definitions: []interactionstore.Definition{{Kind: interactionstore.KindInfo, Ref: "lore:alchemist", Text: "The alchemist studies forgotten herbs."}}}); err != nil {
		t.Fatalf("save interaction snapshot: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accountStore, staticStore, interactionStore, itemStore, nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}
	staticTarget := filepath.Join(t.TempDir(), "outside-static-actors.json")
	if err := os.WriteFile(staticTarget, []byte(`{"static_actors":[{"entity_id":7,"name":"TrainingDummy","map_index":42,"x":1800,"y":2900,"race_num":20350,"combat_profile":"training_dummy"}]}`), 0o644); err != nil {
		t.Fatalf("write outside static actor snapshot: %v", err)
	}
	if err := os.Remove(staticPath); err != nil {
		t.Fatalf("remove committed static actor snapshot before symlink replacement: %v", err)
	}
	if err := os.Symlink(staticTarget, staticPath); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	interactionTarget := filepath.Join(t.TempDir(), "outside-interaction-definitions.json")
	if err := os.WriteFile(interactionTarget, []byte(`{"definitions":[{"kind":"info","ref":"lore:alchemist","text":"The alchemist studies forgotten herbs."}]}`), 0o644); err != nil {
		t.Fatalf("write outside interaction snapshot: %v", err)
	}
	if err := os.Remove(interactionPath); err != nil {
		t.Fatalf("remove committed interaction snapshot before symlink replacement: %v", err)
	}
	if err := os.Symlink(interactionTarget, interactionPath); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}

	status := runtime.PersistenceStatus()
	if status.OK {
		t.Fatalf("expected aggregate persistence status to reject symlinked content snapshots: %#v", status)
	}
	if status.StaticActorStore.Valid || !strings.Contains(status.StaticActorStore.Error, staticstore.ErrInvalidSnapshot.Error()) {
		t.Fatalf("expected static actor store status to reject symlinked snapshot, got %#v", status.StaticActorStore)
	}
	if status.InteractionStore.Valid || !strings.Contains(status.InteractionStore.Error, interactionstore.ErrInvalidSnapshot.Error()) {
		t.Fatalf("expected interaction store status to reject symlinked snapshot, got %#v", status.InteractionStore)
	}
	if !status.AccountStore.Valid || !status.LoginTicketStore.Valid || !status.ItemTemplateStore.Valid {
		t.Fatalf("expected symlinked content snapshots not to mask account/ticket/template checks: %#v", status)
	}
}

func TestGameRuntimePersistenceStatusKeepsCheckingAfterStoreFailure(t *testing.T) {
	accountDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(accountDir, "6d6b6d6b.json"), []byte(`{"login":"mkmk","empire":2,"characters":[`), 0o644); err != nil {
		t.Fatalf("write corrupt account snapshot: %v", err)
	}
	accountStore := accountstore.NewFileStore(accountDir)
	ticketStore := loginticket.NewFileStore(t.TempDir())
	if err := ticketStore.Issue(loginticket.Ticket{Login: "mkmk", LoginKey: 0x01020304}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accountStore, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	status := runtime.PersistenceStatus()
	if status.OK {
		t.Fatalf("expected aggregate persistence status to report failure: %#v", status)
	}
	if status.AccountStore.Valid || status.AccountStore.Error == "" {
		t.Fatalf("expected account store status to carry validation error: %#v", status.AccountStore)
	}
	if !status.LoginTicketStore.Valid || status.LoginTicketStore.Error != "" {
		t.Fatalf("expected login ticket store status to remain valid: %#v", status.LoginTicketStore)
	}
	if !status.ItemTemplateStore.Valid || status.ItemTemplateStore.Error != "" {
		t.Fatalf("expected missing item-template snapshot to remain valid empty state: %#v", status.ItemTemplateStore)
	}
}

func TestGameRuntimePersistenceStatusRejectsZeroIssuedAtLoginTicket(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	raw, err := json.Marshal(loginticket.Ticket{Login: "mkmk", LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("marshal zero-issued-at login ticket: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ticketStore.Dir(), "01020304.json"), raw, 0o644); err != nil {
		t.Fatalf("write zero-issued-at login ticket: %v", err)
	}
	accountStore := accountstore.NewFileStore(t.TempDir())
	if err := accountStore.Save(accountstore.Account{Login: "mkmk", Empire: 2}); err != nil {
		t.Fatalf("save account snapshot: %v", err)
	}
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accountStore, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	status := runtime.PersistenceStatus()
	if status.OK {
		t.Fatalf("expected aggregate persistence status to report login-ticket failure: %#v", status)
	}
	if status.LoginTicketStore.Valid || !strings.Contains(status.LoginTicketStore.Error, loginticket.ErrInvalidTicket.Error()) {
		t.Fatalf("expected login-ticket status to reject zero issued_at, got %#v", status.LoginTicketStore)
	}
	if !status.AccountStore.Valid || !status.ItemTemplateStore.Valid || !status.StaticActorStore.Valid || !status.InteractionStore.Valid {
		t.Fatalf("expected zero issued_at to affect only login-ticket status, got %#v", status)
	}
}

func TestGameRuntimePersistenceStatusRejectsStaleAccountBackupManifest(t *testing.T) {
	source := accountstore.NewFileStore(t.TempDir())
	if err := source.Save(accountstore.Account{Login: "mkmk", Empire: 2, Characters: []loginticket.Character{{ID: 1, Name: "MkmkWar"}}}); err != nil {
		t.Fatalf("save source account: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "account-backup")
	if err := source.BackupTo(backupDir); err != nil {
		t.Fatalf("backup account store: %v", err)
	}
	active := accountstore.NewFileStore(filepath.Join(t.TempDir(), "active"))
	if err := active.RestoreFrom(backupDir); err != nil {
		t.Fatalf("restore account store: %v", err)
	}
	if err := os.WriteFile(filepath.Join(active.Dir(), "6d6b6d6b.json"), []byte(`{"login":"mkmk","empire":2,"characters":[{"id":1,"name":"TamperedWar"}]}`), 0o644); err != nil {
		t.Fatalf("tamper restored active account snapshot: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), active, nil, nil, itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json")), nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	status := runtime.PersistenceStatus()
	if status.OK || status.AccountStore.Valid || !strings.Contains(status.AccountStore.Error, accountstore.ErrInvalidBackupManifest.Error()) {
		t.Fatalf("expected stale active account manifest to fail persistence status, got %#v", status.AccountStore)
	}
	if !status.LoginTicketStore.Valid || !status.ItemTemplateStore.Valid {
		t.Fatalf("expected stale account manifest not to mask other store checks: %#v", status)
	}
}

func TestGameRuntimePersistenceStatusRejectsStaleItemTemplateBackupManifest(t *testing.T) {
	source := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "source", "item-templates.json"))
	if err := source.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200}}}); err != nil {
		t.Fatalf("save source item templates: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "item-template-backup")
	if err := source.BackupTo(backupDir); err != nil {
		t.Fatalf("backup item template store: %v", err)
	}
	active := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "active", "item-templates.json"))
	if err := active.RestoreFrom(backupDir); err != nil {
		t.Fatalf("restore item templates: %v", err)
	}
	if err := os.WriteFile(active.Path(), []byte(`{"templates":[{"vnum":27001,"name":"Tampered Potion","stackable":true,"max_count":200}]}`), 0o644); err != nil {
		t.Fatalf("tamper restored active item templates: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, nil, nil, active, nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	status := runtime.PersistenceStatus()
	if status.OK || status.ItemTemplateStore.Valid || !strings.Contains(status.ItemTemplateStore.Error, itemcatalog.ErrInvalidBackupManifest.Error()) {
		t.Fatalf("expected stale active item-template manifest to fail persistence status, got %#v", status.ItemTemplateStore)
	}
	if !status.AccountStore.Valid || !status.LoginTicketStore.Valid {
		t.Fatalf("expected stale item-template manifest not to mask other store checks: %#v", status)
	}
}

func TestGameRuntimeBackupItemTemplateStoreRejectsStaleActiveManifestBeforeCreatingDestination(t *testing.T) {
	source := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "source", "item-templates.json"))
	if err := source.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200}}}); err != nil {
		t.Fatalf("save source item templates: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "item-template-backup")
	if err := source.BackupTo(backupDir); err != nil {
		t.Fatalf("backup source item template store: %v", err)
	}
	active := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "active", "item-templates.json"))
	if err := active.RestoreFrom(backupDir); err != nil {
		t.Fatalf("restore item templates into active store: %v", err)
	}
	if err := os.WriteFile(active.Path(), []byte(`{"templates":[{"vnum":27001,"name":"Tampered Potion","stackable":true,"max_count":200}]}`), 0o644); err != nil {
		t.Fatalf("tamper restored active item templates: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, nil, nil, active, nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}
	rejectedBackupDir := filepath.Join(t.TempDir(), "rejected-item-template-backup")

	_, err = runtime.BackupItemTemplateStore(rejectedBackupDir)
	if !errors.Is(err, itemcatalog.ErrInvalidBackupManifest) {
		t.Fatalf("expected ErrInvalidBackupManifest before item-template backup, got %v", err)
	}
	if _, statErr := os.Stat(rejectedBackupDir); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected rejected runtime backup not to create destination, stat err=%v", statErr)
	}
}

func TestGameRuntimeCleanupStaticActorStoreCrashTempFiles(t *testing.T) {
	staticPath := filepath.Join(t.TempDir(), "static", "static-actors.json")
	staticStore := staticstore.NewFileStore(staticPath)
	if err := staticStore.Save(staticstore.Snapshot{StaticActors: []staticstore.StaticActor{{EntityID: 7, Name: "TrainingDummy", MapIndex: 42, X: 1800, Y: 2900, RaceNum: 20350, CombatProfile: worldruntime.StaticActorCombatProfileTrainingDummy}}}); err != nil {
		t.Fatalf("save static actor snapshot: %v", err)
	}
	crashTemp := filepath.Join(filepath.Dir(staticPath), ".static-actors-crashed.json")
	if err := os.WriteFile(crashTemp, []byte(`{"not":"committed"}`), 0o644); err != nil {
		t.Fatalf("write static actor crash temp: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticStore, nil, nil, nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.CleanupStaticActorStoreCrashTempFiles()
	if err != nil {
		t.Fatalf("cleanup static actor store crash temp files: %v", err)
	}
	want := staticstore.SnapshotSummary{ActorCount: 1, ActorIDs: []uint64{7}, ActorNames: []string{"TrainingDummy"}}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected static actor cleanup summary: got %#v want %#v", summary, want)
	}
	if _, err := os.Stat(crashTemp); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected static actor crash temp to be removed, stat err=%v", err)
	}
}

func TestGameRuntimeCleanupInteractionStoreCrashTempFiles(t *testing.T) {
	interactionPath := filepath.Join(t.TempDir(), "interaction", "interaction-definitions.json")
	interactionStore := interactionstore.NewFileStore(interactionPath)
	if err := interactionStore.Save(interactionstore.Snapshot{Definitions: []interactionstore.Definition{{Kind: interactionstore.KindInfo, Ref: "lore:alchemist", Text: "The alchemist studies forgotten herbs."}}}); err != nil {
		t.Fatalf("save interaction snapshot: %v", err)
	}
	crashTemp := filepath.Join(filepath.Dir(interactionPath), ".interaction-definitions-crashed.json")
	if err := os.WriteFile(crashTemp, []byte(`{"not":"committed"}`), 0o644); err != nil {
		t.Fatalf("write interaction crash temp: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, nil, interactionStore, nil, nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.CleanupInteractionStoreCrashTempFiles()
	if err != nil {
		t.Fatalf("cleanup interaction store crash temp files: %v", err)
	}
	want := interactionstore.SnapshotSummary{DefinitionCount: 1, DefinitionKeys: []string{"info:lore:alchemist"}}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected interaction cleanup summary: got %#v want %#v", summary, want)
	}
	if _, err := os.Stat(crashTemp); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected interaction crash temp to be removed, stat err=%v", err)
	}
}

func TestGameRuntimeRestoreItemTemplateStoreRestoresManifestedBackup(t *testing.T) {
	source := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "state", "item-templates.json"))
	backupSnapshot := itemcatalog.Snapshot{Templates: []itemcatalog.Template{
		{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200},
		{Vnum: 11200, Name: "Wooden Sword", Stackable: false, MaxCount: 1, EquipSlot: "weapon"},
	}}
	if err := source.Save(backupSnapshot); err != nil {
		t.Fatalf("save source item templates: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "item-template-backup")
	if err := source.BackupTo(backupDir); err != nil {
		t.Fatalf("backup item templates: %v", err)
	}
	targetPath := filepath.Join(t.TempDir(), "restore-target", "item-templates.json")
	target := itemcatalog.NewFileStore(targetPath)
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, nil, nil, target, nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}

	summary, err := runtime.RestoreItemTemplateStore(backupDir)
	if err != nil {
		t.Fatalf("restore item template store: %v", err)
	}
	wantSummary := itemcatalog.SnapshotSummary{TemplateCount: 2, Vnums: []uint32{11200, 27001}}
	if !reflect.DeepEqual(summary, wantSummary) {
		t.Fatalf("unexpected item template restore summary: got %#v want %#v", summary, wantSummary)
	}
	restored, err := target.Load()
	if err != nil {
		t.Fatalf("load restored item templates: %v", err)
	}
	wantSnapshot := itemcatalog.NormalizeSnapshot(backupSnapshot)
	if !reflect.DeepEqual(restored, wantSnapshot) {
		t.Fatalf("unexpected restored item templates:\n got: %#v\nwant: %#v", restored, wantSnapshot)
	}
}

func TestGameRuntimeRestoreItemTemplateStoreReloadsTemplatesForFutureSessions(t *testing.T) {
	source := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "state", "item-templates.json"))
	backupSnapshot := itemcatalog.Snapshot{Templates: []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Restored Red Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 7, Message: "restored consume"},
	}}}
	if err := source.Save(backupSnapshot); err != nil {
		t.Fatalf("save source item templates: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "item-template-backup")
	if err := source.BackupTo(backupDir); err != nil {
		t.Fatalf("backup item templates: %v", err)
	}

	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	target := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "restore-target", "item-templates.json"))
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, target, nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}
	if _, err := runtime.RestoreItemTemplateStore(backupDir); err != nil {
		t.Fatalf("restore item template store: %v", err)
	}

	owner := peerVisibilityCharacter("UseRestoredTemplate", 0x01030701, 0x02040701, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 7001, Vnum: 27001, Count: 2, Slot: 5}}
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	issuePeerTicket(t, ticketStore, "item-template-restore-use", 0x70707001, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-template-restore-use", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed restored-template account: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-template-restore-use", 0x70707001)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected restored-template item-use packet error: %v", err)
	}
	if len(out) != 4 {
		t.Fatalf("expected restored-template item use to emit use echo, point change, item update, and info chat, got %d", len(out))
	}
	pointChange, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode restored-template point change: %v", err)
	}
	if pointChange.VID != owner.VID || pointChange.Type != bootstrapPlayerPointType || pointChange.Amount != 7 || pointChange.Value != 32 {
		t.Fatalf("expected restored template point delta to drive item use, got %+v", pointChange)
	}
	infoChat, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode restored-template info chat: %v", err)
	}
	if infoChat.Type != chatproto.ChatTypeInfo || infoChat.VID != 0 || infoChat.Message != "restored consume" {
		t.Fatalf("expected restored template message to drive item use, got %+v", infoChat)
	}
}

func TestGameRuntimeRestoreItemTemplateStoreRejectsLiveSessionsWithoutMutation(t *testing.T) {
	source := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "state", "item-templates.json"))
	backupSnapshot := itemcatalog.Snapshot{Templates: []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Live Restore Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 7, Message: "must not live restore"},
	}}}
	if err := source.Save(backupSnapshot); err != nil {
		t.Fatalf("save source item templates: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "item-template-backup")
	if err := source.BackupTo(backupDir); err != nil {
		t.Fatalf("backup item templates: %v", err)
	}

	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	target := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "restore-target", "item-templates.json"))
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, target, nil)
	if err != nil {
		t.Fatalf("new game runtime: %v", err)
	}
	owner := peerVisibilityCharacter("LiveRestoreGuard", 0x01030702, 0x02040702, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 7002, Vnum: 27001, Count: 2, Slot: 5}}
	issuePeerTicket(t, ticketStore, "item-template-live-restore", 0x70707002, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-template-live-restore", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed live-restore account: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-template-live-restore", 0x70707002)
	defer closeSessionFlow(t, flow)

	_, err = runtime.RestoreItemTemplateStore(backupDir)
	if !errors.Is(err, ErrItemTemplateStoreRestoreLiveSessions) {
		t.Fatalf("expected live-session restore guard, got %v", err)
	}
	if _, err := target.Load(); !errors.Is(err, itemcatalog.ErrSnapshotNotFound) {
		t.Fatalf("expected live-session restore guard to leave target store untouched, got %v", err)
	}
}

func TestGameRuntimeQuickslotsSnapshotReportsLiveSelectedQuickslots(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	selected := peerVisibilityCharacter("QuickslotProbe", 0x01030173, 0x02040173, 1100, 2100, 0, 101, 201)
	selected.Inventory = []inventory.ItemInstance{{ID: 1001, Vnum: 27001, Count: 2, Slot: 5}}
	selected.Quickslots = []loginticket.Quickslot{
		{Position: 4, Type: quickslotproto.TypeSkill, Slot: 9},
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeCommand, Slot: 1},
	}
	issuePeerTicket(t, store, "quickslot-probe", 0x73737373, selected)
	if err := accounts.Save(accountstore.Account{Login: "quickslot-probe", Empire: selected.Empire, Characters: cloneCharacters([]loginticket.Character{selected})}); err != nil {
		t.Fatalf("seed quickslot probe account: %v", err)
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected quickslot snapshot runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "quickslot-probe", 0x73737373)
	defer closeSessionFlow(t, flow)

	snapshot, ok := runtime.QuickslotsSnapshot("QuickslotProbe")
	if !ok {
		t.Fatal("expected quickslot snapshot for connected character")
	}
	want := CharacterQuickslotsSnapshot{
		Name: "QuickslotProbe",
		Quickslots: []QuickslotSnapshot{
			{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
			{Position: 3, Type: quickslotproto.TypeCommand, Slot: 1},
			{Position: 4, Type: quickslotproto.TypeSkill, Slot: 9},
		},
	}
	if !reflect.DeepEqual(snapshot, want) {
		t.Fatalf("unexpected quickslot snapshot: got %#v want %#v", snapshot, want)
	}

	snapshot.Quickslots[0].Slot = 99
	refreshed, ok := runtime.QuickslotsSnapshot("QuickslotProbe")
	if !ok {
		t.Fatal("expected refreshed quickslot snapshot for connected character")
	}
	if !reflect.DeepEqual(refreshed, want) {
		t.Fatalf("expected returned quickslot snapshot to be cloned, got %#v want %#v", refreshed, want)
	}
	if _, ok := runtime.QuickslotsSnapshot("MissingQuickslotProbe"); ok {
		t.Fatal("expected unknown character quickslot snapshot lookup to fail")
	}
}

func TestGameRuntimeInventoryAndEquipmentSnapshotsReportLockedItems(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	selected := peerVisibilityCharacter("LockProbe", 0x01030174, 0x02040174, 1100, 2100, 0, 101, 201)
	selected.Inventory = []inventory.ItemInstance{
		{ID: 1001, Vnum: 27001, Count: 2, Slot: 5, Locked: true},
		{ID: 1002, Vnum: 27001, Count: 1, Slot: 6},
	}
	selected.Equipment = []inventory.ItemInstance{
		{ID: 2001, Vnum: 11200, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotWeapon, Locked: true},
	}
	issuePeerTicket(t, store, "lock-probe", 0x74747474, selected)
	if err := accounts.Save(accountstore.Account{Login: "lock-probe", Empire: selected.Empire, Characters: cloneCharacters([]loginticket.Character{selected})}); err != nil {
		t.Fatalf("seed lock probe account: %v", err)
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected locked snapshot runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "lock-probe", 0x74747474)
	defer closeSessionFlow(t, flow)

	inventorySnapshot, ok := runtime.InventorySnapshot("LockProbe")
	if !ok {
		t.Fatal("expected inventory snapshot for connected character")
	}
	wantInventory := CharacterInventorySnapshot{
		Name: "LockProbe",
		Inventory: []InventoryItemSnapshot{
			{ID: 1001, Vnum: 27001, Count: 2, Slot: 5, Locked: true},
			{ID: 1002, Vnum: 27001, Count: 1, Slot: 6},
		},
	}
	if !reflect.DeepEqual(inventorySnapshot, wantInventory) {
		t.Fatalf("unexpected locked inventory snapshot: got %#v want %#v", inventorySnapshot, wantInventory)
	}
	inventorySnapshot.Inventory[0].Locked = false
	refreshedInventory, ok := runtime.InventorySnapshot("LockProbe")
	if !ok {
		t.Fatal("expected refreshed inventory snapshot for connected character")
	}
	if !reflect.DeepEqual(refreshedInventory, wantInventory) {
		t.Fatalf("expected returned inventory snapshot to be cloned, got %#v want %#v", refreshedInventory, wantInventory)
	}

	equipmentSnapshot, ok := runtime.EquipmentSnapshot("LockProbe")
	if !ok {
		t.Fatal("expected equipment snapshot for connected character")
	}
	wantEquipment := CharacterEquipmentSnapshot{
		Name:      "LockProbe",
		Equipment: []EquipmentItemSnapshot{{ID: 2001, Vnum: 11200, Count: 1, EquipSlot: "weapon", Locked: true}},
	}
	if !reflect.DeepEqual(equipmentSnapshot, wantEquipment) {
		t.Fatalf("unexpected locked equipment snapshot: got %#v want %#v", equipmentSnapshot, wantEquipment)
	}
	equipmentSnapshot.Equipment[0].Locked = false
	refreshedEquipment, ok := runtime.EquipmentSnapshot("LockProbe")
	if !ok {
		t.Fatal("expected refreshed equipment snapshot for connected character")
	}
	if !reflect.DeepEqual(refreshedEquipment, wantEquipment) {
		t.Fatalf("expected returned equipment snapshot to be cloned, got %#v want %#v", refreshedEquipment, wantEquipment)
	}
}

func TestGameRuntimeFailsClosedForCorruptItemTemplateStoreAtStartup(t *testing.T) {
	itemPath := filepath.Join(t.TempDir(), "item-templates.json")
	if err := os.WriteFile(itemPath, []byte(`{"templates":[`), 0o644); err != nil {
		t.Fatalf("write corrupt item template snapshot: %v", err)
	}

	_, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, nil, nil, itemcatalog.NewFileStore(itemPath), nil)
	if !errors.Is(err, itemcatalog.ErrInvalidSnapshot) {
		t.Fatalf("expected ErrInvalidSnapshot for corrupt item template store, got %v", err)
	}
}

func TestGameRuntimeFailsClosedForNULUseEffectItemTemplateTextAtStartup(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{
			name: "message",
			raw:  `{"templates":[{"vnum":27002,"name":"Practice Elixir","stackable":true,"max_count":200,"use_effect":{"point_type":7,"point_index":1,"point_delta":25,"message":"consume\u0000hidden"}}]}`,
		},
		{
			name: "info_message",
			raw:  `{"templates":[{"vnum":27002,"name":"Practice Elixir","stackable":true,"max_count":200,"use_effect":{"point_type":7,"point_index":1,"point_delta":25,"message":"consume:27002:+25","info_message":"visible\u0000hidden"}}]}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			itemPath := filepath.Join(t.TempDir(), "item-templates.json")
			if err := os.WriteFile(itemPath, []byte(tc.raw), 0o644); err != nil {
				t.Fatalf("write NUL use-effect item template snapshot: %v", err)
			}

			_, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, nil, nil, itemcatalog.NewFileStore(itemPath), nil)
			if !errors.Is(err, itemcatalog.ErrInvalidSnapshot) {
				t.Fatalf("expected ErrInvalidSnapshot for NUL use-effect %s at runtime boot, got %v", tc.name, err)
			}
		})
	}
}

func TestGameRuntimeFailsClosedForNULInteractionDefinitionTextAtStartup(t *testing.T) {
	interactionPath := filepath.Join(t.TempDir(), "interaction-definitions.json")
	if err := os.WriteFile(interactionPath, []byte(`{"definitions":[{"kind":"info","ref":"lore:alchemist","text":"visible\u0000hidden"}]}`), 0o644); err != nil {
		t.Fatalf("write NUL interaction definition snapshot: %v", err)
	}

	_, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, nil, interactionstore.NewFileStore(interactionPath), nil, nil)
	if !errors.Is(err, interactionstore.ErrInvalidSnapshot) {
		t.Fatalf("expected ErrInvalidSnapshot for NUL interaction definition text at runtime boot, got %v", err)
	}
}

func (s staticItemTemplateStore) Load() (itemcatalog.Snapshot, error) {
	return s.snapshot, nil
}

func (s staticItemTemplateStore) Save(itemcatalog.Snapshot) error {
	return nil
}

func newStartedGameFlowWithItemStore(t *testing.T, store loginticket.Store, accounts accountstore.Store, itemTemplates itemcatalog.Store) service.SessionFlow {
	t.Helper()
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts, nil, itemTemplates)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	flow := runtime.SessionFactory()()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}
	return flow
}

func TestBootstrapTopologyFromConfigDefaultsToWholeMapVisibility(t *testing.T) {
	topology, err := bootstrapTopologyFromConfig(config.Service{})
	if err != nil {
		t.Fatalf("unexpected topology error: %v", err)
	}
	if _, ok := topology.VisibilityPolicy().(worldruntime.WholeMapVisibilityPolicy); !ok {
		t.Fatalf("expected whole-map visibility policy by default, got %T", topology.VisibilityPolicy())
	}
}

func TestBootstrapTopologyFromConfigNormalizesRadiusModeAndRejectsInvalidValues(t *testing.T) {
	topology, err := bootstrapTopologyFromConfig(config.Service{VisibilityMode: " Radius ", VisibilityRadius: 400, VisibilitySectorSize: 200})
	if err != nil {
		t.Fatalf("unexpected topology error: %v", err)
	}
	policy, ok := topology.VisibilityPolicy().(worldruntime.RadiusVisibilityPolicy)
	if !ok {
		t.Fatalf("expected radius visibility policy, got %T", topology.VisibilityPolicy())
	}
	if policy.Radius != 400 || policy.SectorSize != 200 {
		t.Fatalf("unexpected radius policy: %+v", policy)
	}

	if _, err := bootstrapTopologyFromConfig(config.Service{VisibilityMode: "radius", VisibilityRadius: 0, VisibilitySectorSize: 200}); !errors.Is(err, ErrInvalidVisibilityRadius) {
		t.Fatalf("expected ErrInvalidVisibilityRadius, got %v", err)
	}
	if _, err := bootstrapTopologyFromConfig(config.Service{VisibilityMode: "radius", VisibilityRadius: 400, VisibilitySectorSize: 0}); !errors.Is(err, ErrInvalidVisibilitySectorSize) {
		t.Fatalf("expected ErrInvalidVisibilitySectorSize, got %v", err)
	}
	if _, err := bootstrapTopologyFromConfig(config.Service{VisibilityMode: "sector"}); !errors.Is(err, ErrInvalidVisibilityMode) {
		t.Fatalf("expected ErrInvalidVisibilityMode, got %v", err)
	}
}

func TestGameRuntimeConfigSnapshotReportsRadiusPolicy(t *testing.T) {
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", VisibilityMode: "radius", VisibilityRadius: 400, VisibilitySectorSize: 200},
		loginticket.NewFileStore(t.TempDir()),
		nil,
		nil,
		nil,
		staticItemTemplateStore{},
		nil,
	)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	snapshot := runtime.RuntimeConfigSnapshot()
	if snapshot.LocalChannelID != 1 || snapshot.VisibilityMode != "radius" || snapshot.VisibilityRadius != 400 || snapshot.VisibilitySectorSize != 200 {
		t.Fatalf("unexpected runtime config snapshot: %+v", snapshot)
	}
}

func TestGameRuntimeConfigSnapshotReportsPersistenceStoreLocations(t *testing.T) {
	root := t.TempDir()
	cfg := config.Service{
		PprofAddr:             "127.0.0.1:6060",
		LegacyAddr:            ":13000",
		PublicAddr:            "127.0.0.1",
		LoginTicketStoreDir:   filepath.Join(root, "tickets"),
		AccountStoreDir:       filepath.Join(root, "accounts"),
		StaticActorStorePath:  filepath.Join(root, "static-actors", "static-actors.json"),
		InteractionStorePath:  filepath.Join(root, "interactions", "interactions.json"),
		ItemTemplateStorePath: filepath.Join(root, "item-templates", "item-templates.json"),
		QuestStateStorePath:   filepath.Join(root, "quest-state", "quest-state.json"),
		GroundItemStorePath:   filepath.Join(root, "ground-items", "ground-items.json"),
		SafeboxStorePath:      filepath.Join(root, "safebox", "safebox.json"),
		CubeRecipeStorePath:   filepath.Join(root, "cube-recipes", "cube-recipes.json"),
	}

	runtime, err := NewGameRuntime(cfg)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	snapshot := runtime.RuntimeConfigSnapshot()
	if snapshot.Persistence.LoginTicketStoreDir != cfg.LoginTicketStoreDir {
		t.Fatalf("expected login ticket store dir %q, got %q", cfg.LoginTicketStoreDir, snapshot.Persistence.LoginTicketStoreDir)
	}
	if snapshot.Persistence.AccountStoreDir != cfg.AccountStoreDir {
		t.Fatalf("expected account store dir %q, got %q", cfg.AccountStoreDir, snapshot.Persistence.AccountStoreDir)
	}
	if snapshot.Persistence.StaticActorStorePath != cfg.StaticActorStorePath {
		t.Fatalf("expected static actor store path %q, got %q", cfg.StaticActorStorePath, snapshot.Persistence.StaticActorStorePath)
	}
	if snapshot.Persistence.InteractionStorePath != cfg.InteractionStorePath {
		t.Fatalf("expected interaction store path %q, got %q", cfg.InteractionStorePath, snapshot.Persistence.InteractionStorePath)
	}
	if snapshot.Persistence.ItemTemplateStorePath != cfg.ItemTemplateStorePath {
		t.Fatalf("expected item template store path %q, got %q", cfg.ItemTemplateStorePath, snapshot.Persistence.ItemTemplateStorePath)
	}
	if snapshot.Persistence.QuestStateStorePath != cfg.QuestStateStorePath {
		t.Fatalf("expected quest state store path %q, got %q", cfg.QuestStateStorePath, snapshot.Persistence.QuestStateStorePath)
	}
	if snapshot.Persistence.GroundItemStorePath != cfg.GroundItemStorePath {
		t.Fatalf("expected ground item store path %q, got %q", cfg.GroundItemStorePath, snapshot.Persistence.GroundItemStorePath)
	}
	if snapshot.Persistence.SafeboxStorePath != cfg.SafeboxStorePath {
		t.Fatalf("expected safebox store path %q, got %q", cfg.SafeboxStorePath, snapshot.Persistence.SafeboxStorePath)
	}
	if snapshot.Persistence.CubeRecipeStorePath != cfg.CubeRecipeStorePath {
		t.Fatalf("expected cube recipe store path %q, got %q", cfg.CubeRecipeStorePath, snapshot.Persistence.CubeRecipeStorePath)
	}
}

func TestGameRuntimePersistenceStatusDoesNotFollowSymlinkedAccountBackupManifest(t *testing.T) {
	root := t.TempDir()
	activeAccounts := accountstore.NewFileStore(filepath.Join(root, "active-accounts"))
	if err := activeAccounts.Save(accountstore.Account{Login: "mkmk", Empire: 2, Characters: []loginticket.Character{{ID: 1, Name: "MkmkWar"}}}); err != nil {
		t.Fatalf("save active account store: %v", err)
	}
	externalManifest := filepath.Join(root, "external-account-backup-manifest.json")
	if err := os.WriteFile(externalManifest, []byte(`{"format":"external-leak","summary":{"account_count":0,"character_count":0,"logins":[]},"files":[]}`), 0o644); err != nil {
		t.Fatalf("write external account backup manifest target: %v", err)
	}
	manifestPath := filepath.Join(activeAccounts.Dir(), accountstore.BackupManifestFilename)
	if err := os.Symlink(externalManifest, manifestPath); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(filepath.Join(root, "tickets")),
		activeAccounts,
		nil,
		nil,
		itemcatalog.NewFileStore(filepath.Join(root, "item-templates.json")),
		nil,
	)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	status := runtime.PersistenceStatus()
	if status.OK || status.AccountStore.Valid || !strings.Contains(status.AccountStore.Error, accountstore.ErrInvalidBackupManifest.Error()) {
		t.Fatalf("expected symlinked account manifest to fail persistence status, got %+v", status.AccountStore)
	}
	if !status.AccountStore.BackupManifest.Present || status.AccountStore.BackupManifest.Path != manifestPath {
		t.Fatalf("expected symlinked account manifest presence/path without following target, got %+v", status.AccountStore.BackupManifest)
	}
	if status.AccountStore.BackupManifest.Format != "" || status.AccountStore.BackupManifest.FileCount != 0 || status.AccountStore.BackupManifest.SnapshotSizeBytes != 0 || status.AccountStore.BackupManifest.ManifestSizeBytes != 0 || status.AccountStore.BackupManifest.ManifestSHA256 != "" {
		t.Fatalf("expected symlinked account manifest status not to expose target metadata, got %+v", status.AccountStore.BackupManifest)
	}
}

func TestGameRuntimePersistenceStatusDoesNotFollowSymlinkedItemTemplateBackupManifest(t *testing.T) {
	root := t.TempDir()
	activeItems := itemcatalog.NewFileStore(filepath.Join(root, "active-items", "item-templates.json"))
	if err := activeItems.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200}}}); err != nil {
		t.Fatalf("save active item-template store: %v", err)
	}
	externalManifest := filepath.Join(root, "external-item-template-backup-manifest.json")
	if err := os.WriteFile(externalManifest, []byte(`{"format":"external-leak","summary":{"vnums":[]},"files":[]}`), 0o644); err != nil {
		t.Fatalf("write external item-template backup manifest target: %v", err)
	}
	manifestPath := filepath.Join(filepath.Dir(activeItems.Path()), itemcatalog.BackupManifestFilename)
	if err := os.Symlink(externalManifest, manifestPath); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(filepath.Join(root, "tickets")),
		accountstore.NewFileStore(filepath.Join(root, "accounts")),
		nil,
		nil,
		activeItems,
		nil,
	)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	status := runtime.PersistenceStatus()
	if status.OK || status.ItemTemplateStore.Valid || !strings.Contains(status.ItemTemplateStore.Error, itemcatalog.ErrInvalidBackupManifest.Error()) {
		t.Fatalf("expected symlinked item-template manifest to fail persistence status, got %+v", status.ItemTemplateStore)
	}
	if !status.ItemTemplateStore.BackupManifest.Present || status.ItemTemplateStore.BackupManifest.Path != manifestPath {
		t.Fatalf("expected symlinked item-template manifest presence/path without following target, got %+v", status.ItemTemplateStore.BackupManifest)
	}
	if status.ItemTemplateStore.BackupManifest.Format != "" || status.ItemTemplateStore.BackupManifest.FileCount != 0 || status.ItemTemplateStore.BackupManifest.SnapshotSizeBytes != 0 || status.ItemTemplateStore.BackupManifest.ManifestSizeBytes != 0 || status.ItemTemplateStore.BackupManifest.ManifestSHA256 != "" {
		t.Fatalf("expected symlinked item-template manifest status not to expose target metadata, got %+v", status.ItemTemplateStore.BackupManifest)
	}
}

func TestGameRuntimePersistenceStatusReportsActiveBackupManifestPresence(t *testing.T) {
	root := t.TempDir()
	sourceAccounts := accountstore.NewFileStore(filepath.Join(root, "source-accounts"))
	if err := sourceAccounts.Save(accountstore.Account{Login: "mkmk", Empire: 2, Characters: []loginticket.Character{{ID: 1, Name: "MkmkWar"}}}); err != nil {
		t.Fatalf("save source account: %v", err)
	}
	accountBackupDir := filepath.Join(root, "account-backup")
	if err := sourceAccounts.BackupTo(accountBackupDir); err != nil {
		t.Fatalf("backup source account store: %v", err)
	}
	activeAccounts := accountstore.NewFileStore(filepath.Join(root, "active-accounts"))
	if err := activeAccounts.RestoreFrom(accountBackupDir); err != nil {
		t.Fatalf("restore active account store: %v", err)
	}

	sourceItems := itemcatalog.NewFileStore(filepath.Join(root, "source-items", "item-templates.json"))
	if err := sourceItems.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200}}}); err != nil {
		t.Fatalf("save source item templates: %v", err)
	}
	itemBackupDir := filepath.Join(root, "item-template-backup")
	if err := sourceItems.BackupTo(itemBackupDir); err != nil {
		t.Fatalf("backup source item templates: %v", err)
	}
	activeItems := itemcatalog.NewFileStore(filepath.Join(root, "active-items", "item-templates.json"))
	if err := activeItems.RestoreFrom(itemBackupDir); err != nil {
		t.Fatalf("restore active item templates: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(filepath.Join(root, "tickets")),
		activeAccounts,
		nil,
		nil,
		activeItems,
		nil,
	)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	status := runtime.PersistenceStatus()
	if !status.OK {
		t.Fatalf("expected restored stores to validate in persistence status: %+v", status)
	}
	wantAccountManifestPath := filepath.Join(activeAccounts.Dir(), accountstore.BackupManifestFilename)
	accountManifestRaw, err := os.ReadFile(wantAccountManifestPath)
	if err != nil {
		t.Fatalf("read active account backup manifest: %v", err)
	}
	accountManifestChecksum := sha256.Sum256(accountManifestRaw)
	if !status.AccountStore.BackupManifest.Present || status.AccountStore.BackupManifest.Path != wantAccountManifestPath {
		t.Fatalf("unexpected account backup manifest status: got %+v want present path %q", status.AccountStore.BackupManifest, wantAccountManifestPath)
	}
	if status.AccountStore.BackupManifest.Format != accountstore.BackupManifestFormat || status.AccountStore.BackupManifest.FileCount != 1 || status.AccountStore.BackupManifest.SnapshotSizeBytes <= 0 || status.AccountStore.BackupManifest.ManifestSizeBytes != int64(len(accountManifestRaw)) || status.AccountStore.BackupManifest.ManifestSHA256 != hex.EncodeToString(accountManifestChecksum[:]) {
		t.Fatalf("unexpected account backup manifest metadata: %+v", status.AccountStore.BackupManifest)
	}
	wantItemManifestPath := filepath.Join(filepath.Dir(activeItems.Path()), itemcatalog.BackupManifestFilename)
	itemManifestRaw, err := os.ReadFile(wantItemManifestPath)
	if err != nil {
		t.Fatalf("read active item-template backup manifest: %v", err)
	}
	itemManifestChecksum := sha256.Sum256(itemManifestRaw)
	if !status.ItemTemplateStore.BackupManifest.Present || status.ItemTemplateStore.BackupManifest.Path != wantItemManifestPath {
		t.Fatalf("unexpected item-template backup manifest status: got %+v want present path %q", status.ItemTemplateStore.BackupManifest, wantItemManifestPath)
	}
	if status.ItemTemplateStore.BackupManifest.Format != itemcatalog.BackupManifestFormat || status.ItemTemplateStore.BackupManifest.FileCount != 1 || status.ItemTemplateStore.BackupManifest.SnapshotSizeBytes <= 0 || status.ItemTemplateStore.BackupManifest.ManifestSizeBytes != int64(len(itemManifestRaw)) || status.ItemTemplateStore.BackupManifest.ManifestSHA256 != hex.EncodeToString(itemManifestChecksum[:]) {
		t.Fatalf("unexpected item-template backup manifest metadata: %+v", status.ItemTemplateStore.BackupManifest)
	}
}

func TestNewGameRuntimeRejectsWildcardOpsBind(t *testing.T) {
	root := t.TempDir()
	cfg := config.Service{
		PprofAddr:             ":6060",
		LegacyAddr:            ":13000",
		PublicAddr:            "127.0.0.1",
		LoginTicketStoreDir:   filepath.Join(root, "tickets"),
		AccountStoreDir:       filepath.Join(root, "accounts"),
		StaticActorStorePath:  filepath.Join(root, "static-actors", "static-actors.json"),
		InteractionStorePath:  filepath.Join(root, "interactions", "interactions.json"),
		ItemTemplateStorePath: filepath.Join(root, "item-templates", "item-templates.json"),
	}

	_, err := NewGameRuntime(cfg)
	if !errors.Is(err, config.ErrOpsAddrNotLoopback) {
		t.Fatalf("expected ErrOpsAddrNotLoopback, got %v", err)
	}
}

func TestNewGameRuntimeRejectsPartialDatabaseConfig(t *testing.T) {
	root := t.TempDir()
	cfg := config.Service{
		PprofAddr:             "127.0.0.1:6060",
		LegacyAddr:            ":13000",
		PublicAddr:            "127.0.0.1",
		LoginTicketStoreDir:   filepath.Join(root, "tickets"),
		AccountStoreDir:       filepath.Join(root, "accounts"),
		StaticActorStorePath:  filepath.Join(root, "static-actors", "static-actors.json"),
		InteractionStorePath:  filepath.Join(root, "interactions", "interactions.json"),
		ItemTemplateStorePath: filepath.Join(root, "item-templates", "item-templates.json"),
		DatabaseDriver:        "sqlite3",
	}

	_, err := NewGameRuntime(cfg)
	if !errors.Is(err, config.ErrDatabaseConfigIncomplete) {
		t.Fatalf("expected ErrDatabaseConfigIncomplete, got %v", err)
	}
}

func TestNewGameRuntimeRejectsUnavailableDatabaseDriver(t *testing.T) {
	root := t.TempDir()
	cfg := config.Service{
		PprofAddr:             "127.0.0.1:6060",
		LegacyAddr:            ":13000",
		PublicAddr:            "127.0.0.1",
		LoginTicketStoreDir:   filepath.Join(root, "tickets"),
		AccountStoreDir:       filepath.Join(root, "accounts"),
		StaticActorStorePath:  filepath.Join(root, "static-actors", "static-actors.json"),
		InteractionStorePath:  filepath.Join(root, "interactions", "interactions.json"),
		ItemTemplateStorePath: filepath.Join(root, "item-templates", "item-templates.json"),
		DatabaseDriver:        "go_metin2_missing_driver",
		DatabaseDSN:           "file:metin2.db",
	}

	_, err := NewGameRuntime(cfg)
	if !errors.Is(err, config.ErrDatabaseDriverUnavailable) {
		t.Fatalf("expected ErrDatabaseDriverUnavailable, got %v", err)
	}
}

func TestNewGameRuntimeRejectsOverlappingPersistencePaths(t *testing.T) {
	root := t.TempDir()
	cfg := config.Service{
		PprofAddr:             "127.0.0.1:6060",
		LegacyAddr:            ":13000",
		PublicAddr:            "127.0.0.1",
		LoginTicketStoreDir:   filepath.Join(root, "tickets"),
		AccountStoreDir:       filepath.Join(root, "accounts"),
		StaticActorStorePath:  filepath.Join(root, "accounts", "static-actors.json"),
		InteractionStorePath:  filepath.Join(root, "interactions", "interactions.json"),
		ItemTemplateStorePath: filepath.Join(root, "item-templates", "item-templates.json"),
		QuestStateStorePath:   filepath.Join(root, "quest-state", "quest-state.json"),
		GroundItemStorePath:   filepath.Join(root, "ground-items", "ground-items.json"),
		SafeboxStorePath:      filepath.Join(root, "safebox", "safebox.json"),
	}

	_, err := NewGameRuntime(cfg)
	if !errors.Is(err, config.ErrPersistencePathOverlap) {
		t.Fatalf("expected ErrPersistencePathOverlap, got %v", err)
	}
}

func TestNewGameRuntimeRejectsSharedFileStoreParentDirectory(t *testing.T) {
	root := t.TempDir()
	cfg := config.Service{
		PprofAddr:             "127.0.0.1:6060",
		LegacyAddr:            ":13000",
		PublicAddr:            "127.0.0.1",
		LoginTicketStoreDir:   filepath.Join(root, "tickets"),
		AccountStoreDir:       filepath.Join(root, "accounts"),
		StaticActorStorePath:  filepath.Join(root, "content", "static-actors.json"),
		InteractionStorePath:  filepath.Join(root, "content", "interactions.json"),
		ItemTemplateStorePath: filepath.Join(root, "item-templates", "item-templates.json"),
		QuestStateStorePath:   filepath.Join(root, "quest-state", "quest-state.json"),
		GroundItemStorePath:   filepath.Join(root, "ground-items", "ground-items.json"),
		SafeboxStorePath:      filepath.Join(root, "safebox", "safebox.json"),
	}

	_, err := NewGameRuntime(cfg)
	if !errors.Is(err, config.ErrPersistencePathSharedParent) {
		t.Fatalf("expected ErrPersistencePathSharedParent, got %v", err)
	}
}

func TestNewGameRuntimeRejectsSymlinkedDirectoryPersistenceRoot(t *testing.T) {
	root := t.TempDir()
	realTickets := filepath.Join(root, "real-tickets")
	if err := os.MkdirAll(realTickets, 0o755); err != nil {
		t.Fatalf("create real ticket store dir: %v", err)
	}
	linkedTickets := filepath.Join(root, "tickets-link")
	if err := os.Symlink(realTickets, linkedTickets); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	cfg := config.Service{
		PprofAddr:             "127.0.0.1:6060",
		LegacyAddr:            ":13000",
		PublicAddr:            "127.0.0.1",
		LoginTicketStoreDir:   linkedTickets,
		AccountStoreDir:       filepath.Join(root, "accounts"),
		StaticActorStorePath:  filepath.Join(root, "static-actors", "static-actors.json"),
		InteractionStorePath:  filepath.Join(root, "interactions", "interactions.json"),
		ItemTemplateStorePath: filepath.Join(root, "item-templates", "item-templates.json"),
	}

	_, err := NewGameRuntime(cfg)
	if !errors.Is(err, config.ErrPersistencePathSymlink) {
		t.Fatalf("expected ErrPersistencePathSymlink, got %v", err)
	}
}

func TestNewAuthSessionFactoryWithValidatedConfigRejectsWildcardOpsBind(t *testing.T) {
	root := t.TempDir()
	cfg := config.Service{
		PprofAddr:           ":6061",
		LoginTicketStoreDir: filepath.Join(root, "tickets"),
		AccountStoreDir:     filepath.Join(root, "accounts"),
	}

	_, err := NewAuthSessionFactoryWithValidatedConfig(cfg)
	if !errors.Is(err, config.ErrOpsAddrNotLoopback) {
		t.Fatalf("expected ErrOpsAddrNotLoopback, got %v", err)
	}
}

func TestNewAuthSessionFactoryWithValidatedConfigRejectsOverlappingPersistencePaths(t *testing.T) {
	root := t.TempDir()
	cfg := config.Service{
		PprofAddr:             "127.0.0.1:6061",
		LoginTicketStoreDir:   filepath.Join(root, "state"),
		AccountStoreDir:       filepath.Join(root, "state"),
		StaticActorStorePath:  filepath.Join(root, "static-actors", "static-actors.json"),
		InteractionStorePath:  filepath.Join(root, "interactions", "interactions.json"),
		ItemTemplateStorePath: filepath.Join(root, "item-templates", "item-templates.json"),
	}

	_, err := NewAuthSessionFactoryWithValidatedConfig(cfg)
	if !errors.Is(err, config.ErrPersistencePathOverlap) {
		t.Fatalf("expected ErrPersistencePathOverlap, got %v", err)
	}
}

func TestNewAuthSessionFactoryWithValidatedConfigRejectsSymlinkedDirectoryPersistenceRoot(t *testing.T) {
	root := t.TempDir()
	realAccounts := filepath.Join(root, "real-accounts")
	if err := os.MkdirAll(realAccounts, 0o755); err != nil {
		t.Fatalf("create real account store dir: %v", err)
	}
	linkedAccounts := filepath.Join(root, "accounts-link")
	if err := os.Symlink(realAccounts, linkedAccounts); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	cfg := config.Service{
		PprofAddr:           "127.0.0.1:6061",
		LoginTicketStoreDir: filepath.Join(root, "tickets"),
		AccountStoreDir:     linkedAccounts,
	}

	_, err := NewAuthSessionFactoryWithValidatedConfig(cfg)
	if !errors.Is(err, config.ErrPersistencePathSymlink) {
		t.Fatalf("expected ErrPersistencePathSymlink, got %v", err)
	}
}

func TestGameRuntimeBackupAccountStoreCopiesValidatedSnapshots(t *testing.T) {
	accounts := accountstore.NewFileStore(t.TempDir())
	if err := accounts.Save(accountstore.Account{Login: "zeta", Empire: 3, Characters: []loginticket.Character{{ID: 3, Name: "ZetaWar"}}}); err != nil {
		t.Fatalf("save zeta account: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: "alpha", Empire: 1, Characters: []loginticket.Character{{ID: 1, Name: "AlphaWar"}, {ID: 2, Name: "AlphaNinja"}}}); err != nil {
		t.Fatalf("save alpha account: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(t.TempDir()),
		accounts,
		nil,
		nil,
		staticItemTemplateStore{},
		nil,
	)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	backupDir := filepath.Join(t.TempDir(), "account-backup")
	summary, err := runtime.BackupAccountStore(backupDir)
	if err != nil {
		t.Fatalf("backup account store: %v", err)
	}
	want := accountstore.SnapshotSummary{AccountCount: 2, CharacterCount: 3, Logins: []string{"alpha", "zeta"}}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected backup summary: got %#v want %#v", summary, want)
	}
	backup := accountstore.NewFileStore(backupDir)
	backupSummary, err := backup.Validate()
	if err != nil {
		t.Fatalf("validate backup: %v", err)
	}
	if !reflect.DeepEqual(backupSummary, want) {
		t.Fatalf("unexpected persisted backup summary: got %#v want %#v", backupSummary, want)
	}
}

func TestGameRuntimeBackupAccountStoreRejectsNonEmptyDestination(t *testing.T) {
	accounts := accountstore.NewFileStore(t.TempDir())
	if err := accounts.Save(accountstore.Account{Login: "mkmk", Empire: 2}); err != nil {
		t.Fatalf("save account: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(t.TempDir()),
		accounts,
		nil,
		nil,
		staticItemTemplateStore{},
		nil,
	)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	backupDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(backupDir, "operator-note.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatalf("seed non-empty destination: %v", err)
	}

	_, err = runtime.BackupAccountStore(backupDir)
	if !errors.Is(err, accountstore.ErrBackupDirNotEmpty) {
		t.Fatalf("expected ErrBackupDirNotEmpty, got %v", err)
	}
}

func TestSlashGameCommandRejectsArgumentsForOwnedRestartAndLeaveCommands(t *testing.T) {
	for _, message := range []string{
		"/quit now",
		"/logout later",
		"/phase_select 1",
		"/restart_here please",
		"/restart_town 2",
	} {
		t.Run(message, func(t *testing.T) {
			if command, ok := slashGameCommand(message); ok {
				t.Fatalf("expected %q with arguments to stay outside owned slash-command ingress, got command %q", message, command)
			}
		})
	}
}

func TestSlashGameCommandRejectsWhitespacePaddedOwnedRestartAndLeaveCommands(t *testing.T) {
	tests := []struct {
		name    string
		message string
	}{
		{name: "space after slash", message: "/ restart_here"},
		{name: "tab after slash", message: "/	restart_town"},
		{name: "trailing space", message: "/restart_here "},
		{name: "trailing tab", message: "/restart_town	"},
		{name: "trailing newline", message: "/phase_select\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if command, ok := slashGameCommand(tt.message); ok {
				t.Fatalf("expected whitespace-padded slash command %q to stay outside owned ingress, got command %q", tt.message, command)
			}
		})
	}
}

func TestSlashGameCommandAcceptsExactOwnedRestartAndLeaveCommands(t *testing.T) {
	for _, message := range []string{
		"/quit",
		"/logout",
		"/phase_select",
		"/restart_here",
		"/restart_town",
	} {
		t.Run(message, func(t *testing.T) {
			command, ok := slashGameCommand(message)
			if !ok || command != strings.TrimPrefix(message, "/") {
				t.Fatalf("expected exact command %q to parse, got command=%q ok=%v", message, command, ok)
			}
		})
	}
}

func TestNewAuthSessionFactoryAcceptsStubCredentials(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	flow := newAuthSessionFactory(store, func() (uint32, error) { return 0x01020304, nil })()

	startOut, err := flow.Start()
	if err != nil {
		t.Fatalf("unexpected start error: %v", err)
	}
	if len(startOut) != 1 {
		t.Fatalf("expected 1 start frame, got %d", len(startOut))
	}
	challenge := decodeSingleFrame(t, startOut[0])
	if challenge.Header != control.HeaderKeyChallenge {
		t.Fatalf("expected key challenge header 0x%04x, got 0x%04x", control.HeaderKeyChallenge, challenge.Header)
	}

	handshakeOut, err := flow.HandleClientFrame(decodeSingleFrame(t, secureHandshakeResponseFromStartFrames(t, startOut)))
	if err != nil {
		t.Fatalf("unexpected handshake error: %v", err)
	}
	if len(handshakeOut) != 2 {
		t.Fatalf("expected 2 handshake frames, got %d", len(handshakeOut))
	}

	phaseAuth := decodeSingleFrame(t, handshakeOut[1])
	wantPhaseAuth, err := control.EncodePhase(session.PhaseAuth)
	if err != nil {
		t.Fatalf("unexpected phase encode error: %v", err)
	}
	if !bytes.Equal(handshakeOut[1], wantPhaseAuth) || phaseAuth.Header != control.HeaderPhase {
		t.Fatalf("unexpected phase(auth) frame: got %x want %x", handshakeOut[1], wantPhaseAuth)
	}

	login3Raw, err := authproto.EncodeLogin3(authproto.Login3Packet{Login: StubLogin, Password: StubPassword})
	if err != nil {
		t.Fatalf("unexpected login3 encode error: %v", err)
	}
	authOut, err := flow.HandleClientFrame(decodeSingleFrame(t, login3Raw))
	if err != nil {
		t.Fatalf("unexpected auth error: %v", err)
	}
	if len(authOut) != 1 {
		t.Fatalf("expected 1 auth frame, got %d", len(authOut))
	}

	success, err := authproto.DecodeAuthSuccess(decodeSingleFrame(t, authOut[0]))
	if err != nil {
		t.Fatalf("unexpected auth success decode error: %v", err)
	}
	if success.LoginKey != 0x01020304 || success.Result != 1 {
		t.Fatalf("unexpected auth success packet: %+v", success)
	}

	issued, err := store.Consume(StubLogin, success.LoginKey)
	if err != nil {
		t.Fatalf("expected issued login ticket, got error: %v", err)
	}
	if len(issued.Characters) != 2 {
		t.Fatalf("expected 2 stub characters in issued ticket, got %d", len(issued.Characters))
	}
}

func TestLoadOrCreateAccountSeedsMkmkWarInShinsooYongan(t *testing.T) {
	accounts := accountstore.NewFileStore(t.TempDir())
	account, ok := loadOrCreateAccount(accounts, StubLogin)
	if !ok {
		t.Fatal("expected bootstrap account load/create to succeed")
	}
	if len(account.Characters) == 0 {
		t.Fatal("expected seeded bootstrap characters")
	}
	mkmkWar := account.Characters[0]
	if mkmkWar.Name != "MkmkWar" {
		t.Fatalf("expected first bootstrap character MkmkWar, got %+v", mkmkWar)
	}
	if mkmkWar.MapIndex != bootstrapMapIndex || mkmkWar.X != 469300 || mkmkWar.Y != 964200 {
		t.Fatalf("expected MkmkWar to seed at Shinsoo Yongan start map=%d x=%d y=%d, got map=%d x=%d y=%d", bootstrapMapIndex, 469300, 964200, mkmkWar.MapIndex, mkmkWar.X, mkmkWar.Y)
	}
	persisted, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted bootstrap account: %v", err)
	}
	if persisted.Characters[0].MapIndex != bootstrapMapIndex || persisted.Characters[0].X != 469300 || persisted.Characters[0].Y != 964200 {
		t.Fatalf("expected persisted MkmkWar to seed at Shinsoo Yongan start map=%d x=%d y=%d, got map=%d x=%d y=%d", bootstrapMapIndex, 469300, 964200, persisted.Characters[0].MapIndex, persisted.Characters[0].X, persisted.Characters[0].Y)
	}
}

func TestLoadOrCreateAccountMigratesLegacyFakeMkmkWarPositionToShinsooYongan(t *testing.T) {
	accounts := accountstore.NewFileStore(t.TempDir())
	legacy := accountstore.Account{Login: StubLogin, Empire: 2, Characters: legacyFakeStubCharacters()}
	if err := accounts.Save(legacy); err != nil {
		t.Fatalf("save legacy bootstrap account: %v", err)
	}
	account, ok := loadOrCreateAccount(accounts, StubLogin)
	if !ok {
		t.Fatal("expected legacy bootstrap account load to succeed")
	}
	mkmkWar := account.Characters[0]
	if mkmkWar.MapIndex != bootstrapMapIndex || mkmkWar.X != 469300 || mkmkWar.Y != 964200 {
		t.Fatalf("expected migrated MkmkWar at Shinsoo Yongan start map=%d x=%d y=%d, got map=%d x=%d y=%d", bootstrapMapIndex, 469300, 964200, mkmkWar.MapIndex, mkmkWar.X, mkmkWar.Y)
	}
	persisted, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load migrated bootstrap account: %v", err)
	}
	if persisted.Characters[0].MapIndex != bootstrapMapIndex || persisted.Characters[0].X != 469300 || persisted.Characters[0].Y != 964200 {
		t.Fatalf("expected persisted migrated MkmkWar at Shinsoo Yongan start map=%d x=%d y=%d, got map=%d x=%d y=%d", bootstrapMapIndex, 469300, 964200, persisted.Characters[0].MapIndex, persisted.Characters[0].X, persisted.Characters[0].Y)
	}
}

func TestNewGameSessionFactoryExposesSecureLegacyTransportHooks(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Characters: stubCharacters()}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}

	factory, err := newGameSessionFactory(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}

	flow := factory()
	hooks, ok := flow.(interface {
		EncryptLegacyOutgoing([]byte) ([]byte, error)
		DecryptLegacyIncoming([]byte) ([]byte, error)
	})
	if !ok {
		t.Fatal("expected game session flow to expose secure legacy transport hooks")
	}
	if _, err := hooks.EncryptLegacyOutgoing([]byte{0x01, 0x02, 0x03}); err != nil {
		t.Fatalf("unexpected encrypt hook error: %v", err)
	}
	if _, err := hooks.DecryptLegacyIncoming([]byte{0x01, 0x02, 0x03}); err != nil {
		t.Fatalf("unexpected decrypt hook error: %v", err)
	}
}

func TestNewGameSessionFactoryAdvertisesConfiguredPublicAddrAndPort(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Characters: stubCharacters()}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}

	factory, err := newGameSessionFactory(config.Service{LegacyAddr: ":13000", PublicAddr: "192.168.1.101"}, store)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}

	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)

	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	loginOut, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw))
	if err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if len(loginOut) != 3 {
		t.Fatalf("expected 3 login frames, got %d", len(loginOut))
	}

	success, err := loginproto.DecodeLoginSuccess4(decodeSingleFrame(t, loginOut[0]))
	if err != nil {
		t.Fatalf("unexpected login success decode error: %v", err)
	}

	ip := net.ParseIP("192.168.1.101").To4()
	if ip == nil {
		t.Fatal("failed to parse test IP")
	}
	wantAddr := uint32(ip[0]) | uint32(ip[1])<<8 | uint32(ip[2])<<16 | uint32(ip[3])<<24
	if success.Players[0].Addr != wantAddr {
		t.Fatalf("expected advertised addr 0x%08x, got 0x%08x", wantAddr, success.Players[0].Addr)
	}
	if success.Players[0].Port != 13000 {
		t.Fatalf("expected advertised port 13000, got %d", success.Players[0].Port)
	}
	if success.Players[0].Name != "MkmkWar" {
		t.Fatalf("expected first advertised character MkmkWar, got %q", success.Players[0].Name)
	}
	if success.Players[1].Name != "MkmkSura" {
		t.Fatalf("expected second advertised character MkmkSura, got %q", success.Players[1].Name)
	}
}

func TestNewGameSessionFactoryReachesGamePhase(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: stubCharacters()}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}

	factory, err := newGameSessionFactory(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}

	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)

	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	_, err = flow.HandleClientFrame(decodeSingleFrame(t, login2Raw))
	if err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}

	selectOut, err := flow.HandleClientFrame(decodeSingleFrame(t, frame.Encode(worldproto.HeaderCharacterSelect, []byte{1})))
	if err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if len(selectOut) != 3 {
		t.Fatalf("expected 3 select frames, got %d", len(selectOut))
	}
	wantPhaseLoading, err := control.EncodePhase(session.PhaseLoading)
	if err != nil {
		t.Fatalf("unexpected loading phase encode error: %v", err)
	}
	if !bytes.Equal(selectOut[0], wantPhaseLoading) {
		t.Fatalf("unexpected loading phase frame: got %x want %x", selectOut[0], wantPhaseLoading)
	}
	mainCharacter, err := worldproto.DecodeMainCharacter(decodeSingleFrame(t, selectOut[1]))
	if err != nil {
		t.Fatalf("decode main character: %v", err)
	}
	if mainCharacter.Name != "MkmkSura" {
		t.Fatalf("expected selected character MkmkSura, got %q", mainCharacter.Name)
	}

	enterGameOut, err := flow.HandleClientFrame(decodeSingleFrame(t, frame.Encode(worldproto.HeaderEnterGame, nil)))
	if err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}
	if len(enterGameOut) != 5 {
		t.Fatalf("expected 5 game bootstrap frames, got %d", len(enterGameOut))
	}
	wantPhaseGame, err := control.EncodePhase(session.PhaseGame)
	if err != nil {
		t.Fatalf("unexpected game phase encode error: %v", err)
	}
	if !bytes.Equal(enterGameOut[0], wantPhaseGame) {
		t.Fatalf("unexpected game phase frame: got %x want %x", enterGameOut[0], wantPhaseGame)
	}
	added, err := worldproto.DecodeCharacterAdd(decodeSingleFrame(t, enterGameOut[1]))
	if err != nil {
		t.Fatalf("decode character add: %v", err)
	}
	if added.VID != 0x01020305 || added.RaceNum != 3 || added.Type != 6 || added.X != 1200 || added.Y != 2100 {
		t.Fatalf("unexpected character add packet: %+v", added)
	}
	info, err := worldproto.DecodeCharacterAdditionalInfo(decodeSingleFrame(t, enterGameOut[2]))
	if err != nil {
		t.Fatalf("decode character additional info: %v", err)
	}
	if info.VID != 0x01020305 || info.Name != "MkmkSura" || info.Empire != 2 || info.Parts[0] != 102 || info.Parts[3] != 202 || info.Level != 12 {
		t.Fatalf("unexpected character additional info packet: %+v", info)
	}
	update, err := worldproto.DecodeCharacterUpdate(decodeSingleFrame(t, enterGameOut[3]))
	if err != nil {
		t.Fatalf("decode character update: %v", err)
	}
	if update.VID != 0x01020305 || update.Parts[0] != 102 || update.Parts[3] != 202 || update.MovingSpeed != 150 || update.AttackSpeed != 100 || update.GuildID != 0 {
		t.Fatalf("unexpected character update packet: %+v", update)
	}
	pointChange, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, enterGameOut[4]))
	if err != nil {
		t.Fatalf("decode player point change: %v", err)
	}
	if pointChange.VID != 0x01020305 || pointChange.Type != 1 || pointChange.Amount != 900 || pointChange.Value != 900 {
		t.Fatalf("unexpected player point change packet: %+v", pointChange)
	}
}

func TestNewGameSessionFactoryProjectsEquippedAppearanceIntoBootstrapFrames(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Equipment = []inventory.ItemInstance{
		{ID: 71, Vnum: 11500, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotBody},
		{ID: 72, Vnum: 11200, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotWeapon},
		{ID: 73, Vnum: 50053, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotHead},
	}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}

	factory, err := newGameSessionFactory(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}

	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)

	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err = flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err = flow.HandleClientFrame(decodeSingleFrame(t, frame.Encode(worldproto.HeaderCharacterSelect, []byte{1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}

	enterGameOut, err := flow.HandleClientFrame(decodeSingleFrame(t, frame.Encode(worldproto.HeaderEnterGame, nil)))
	if err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}
	if len(enterGameOut) != 8 {
		t.Fatalf("expected 8 bootstrap frames with equipped items, got %d", len(enterGameOut))
	}

	info, err := worldproto.DecodeCharacterAdditionalInfo(decodeSingleFrame(t, enterGameOut[2]))
	if err != nil {
		t.Fatalf("decode character additional info: %v", err)
	}
	if info.Parts != [worldproto.CharacterEquipmentPartCount]uint16{11500, 11200, 50053, 202} {
		t.Fatalf("unexpected projected additional-info parts: %+v", info.Parts)
	}

	update, err := worldproto.DecodeCharacterUpdate(decodeSingleFrame(t, enterGameOut[3]))
	if err != nil {
		t.Fatalf("decode character update: %v", err)
	}
	if update.Parts != [worldproto.CharacterEquipmentPartCount]uint16{11500, 11200, 50053, 202} {
		t.Fatalf("unexpected projected update parts: %+v", update.Parts)
	}
}

func TestNewGameSessionFactoryRespondsToStateCheckerDuringHandshake(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	factory, err := newGameSessionFactory(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}

	flow := factory()
	startOut, err := flow.Start()
	if err != nil {
		t.Fatalf("unexpected start error: %v", err)
	}
	if len(startOut) != 2 {
		t.Fatalf("expected 2 handshake start frames, got %d", len(startOut))
	}

	phaseHandshake, err := control.EncodePhase(session.PhaseHandshake)
	if err != nil {
		t.Fatalf("unexpected handshake phase encode error: %v", err)
	}
	if got := decodeSingleFrame(t, startOut[0]); got.Header != control.HeaderPhase || !bytes.Equal(startOut[0], phaseHandshake) {
		t.Fatalf("unexpected handshake phase frame: got %x want %x", startOut[0], phaseHandshake)
	}
	if got := decodeSingleFrame(t, startOut[1]); got.Header != control.HeaderKeyChallenge {
		t.Fatalf("expected key challenge header 0x%04x, got 0x%04x", control.HeaderKeyChallenge, got.Header)
	}

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, control.EncodeStateChecker()))
	if err != nil {
		t.Fatalf("unexpected state checker handling error: %v", err)
	}
	if len(out) != 1 {
		t.Fatalf("expected 1 state checker frame, got %d", len(out))
	}

	packet, err := control.DecodeRespondChannelStatus(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode respond channel status: %v", err)
	}
	if len(packet.Channels) != 1 {
		t.Fatalf("expected 1 channel status entry, got %d", len(packet.Channels))
	}
	if packet.Channels[0].Port != 13000 {
		t.Fatalf("expected channel port 13000, got %d", packet.Channels[0].Port)
	}
	if packet.Channels[0].Status != control.ChannelStatusNormal {
		t.Fatalf("expected channel status %d, got %d", control.ChannelStatusNormal, packet.Channels[0].Status)
	}

	phaseAware, ok := flow.(interface{ CurrentPhase() session.Phase })
	if !ok {
		t.Fatal("expected game session flow to expose CurrentPhase")
	}
	if got := phaseAware.CurrentPhase(); got != session.PhaseHandshake {
		t.Fatalf("expected phase %q, got %q", session.PhaseHandshake, got)
	}
}

func TestCreateCharacterInTicketUsesLegacyEmpireCreatePosition(t *testing.T) {
	tests := []struct {
		name     string
		empire   uint8
		packet   worldproto.CharacterCreatePacket
		mapIndex uint32
		x        int32
		y        int32
	}{
		{name: "shinsoo", empire: 1, packet: worldproto.CharacterCreatePacket{Index: 0, Name: "FreshShinsoo", RaceNum: 0, Shape: 1}, mapIndex: 1, x: 459800, y: 953900},
		{name: "chunjo", empire: 2, packet: worldproto.CharacterCreatePacket{Index: 0, Name: "FreshChunjo", RaceNum: 0, Shape: 1}, mapIndex: 21, x: 52070, y: 166600},
		{name: "jinno", empire: 3, packet: worldproto.CharacterCreatePacket{Index: 0, Name: "FreshJinno", RaceNum: 0, Shape: 1}, mapIndex: 41, x: 957300, y: 255200},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ticket := &loginticket.Ticket{Empire: tt.empire}
			created, failureType, ok := createCharacterInTicket(ticket, tt.packet, tt.empire)
			if !ok || failureType != 0 {
				t.Fatalf("expected createCharacterInTicket to succeed, ok=%v failureType=%d", ok, failureType)
			}
			if created.MapIndex != tt.mapIndex || created.X != tt.x || created.Y != tt.y {
				t.Fatalf("expected legacy create position map=%d x=%d y=%d, got map=%d x=%d y=%d", tt.mapIndex, tt.x, tt.y, created.MapIndex, created.X, created.Y)
			}
		})
	}
}

func TestNewGameSessionFactoryCreatesACharacterInAnEmptySlot(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: stubCharacters()}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}

	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}

	createRaw, err := worldproto.EncodeCharacterCreate(worldproto.CharacterCreatePacket{Index: 2, Name: "FreshSura", RaceNum: 2, Shape: 1})
	if err != nil {
		t.Fatalf("encode character create: %v", err)
	}
	createOut, err := flow.HandleClientFrame(decodeSingleFrame(t, createRaw))
	if err != nil {
		t.Fatalf("unexpected character create error: %v", err)
	}
	if len(createOut) != 1 {
		t.Fatalf("expected 1 create frame, got %d", len(createOut))
	}
	created, err := worldproto.DecodePlayerCreateSuccess(decodeSingleFrame(t, createOut[0]))
	if err != nil {
		t.Fatalf("decode player create success: %v", err)
	}
	if created.Index != 2 || created.Player.Name != "FreshSura" || created.Player.Job != 2 || created.Player.Level != 1 {
		t.Fatalf("unexpected created player packet: %+v", created)
	}
	if created.Player.X != 52070 || created.Player.Y != 166600 {
		t.Fatalf("expected created player legacy Chunjo create position x=52070 y=166600, got x=%d y=%d", created.Player.X, created.Player.Y)
	}

	selectOut, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 2})))
	if err != nil {
		t.Fatalf("unexpected select after create error: %v", err)
	}
	mainCharacter, err := worldproto.DecodeMainCharacter(decodeSingleFrame(t, selectOut[1]))
	if err != nil {
		t.Fatalf("decode main character: %v", err)
	}
	if mainCharacter.Name != "FreshSura" || mainCharacter.RaceNum != 2 {
		t.Fatalf("unexpected created main character: %+v", mainCharacter)
	}
	if mainCharacter.X != 52070 || mainCharacter.Y != 166600 {
		t.Fatalf("expected selected created character legacy Chunjo create position x=52070 y=166600, got x=%d y=%d", mainCharacter.X, mainCharacter.Y)
	}

	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account after create: %v", err)
	}
	if account.Characters[2].Name != "FreshSura" {
		t.Fatalf("expected created character in persisted slot 2, got %+v", account.Characters[2])
	}
	if account.Characters[2].MapIndex != 21 || account.Characters[2].X != 52070 || account.Characters[2].Y != 166600 {
		t.Fatalf("expected created character legacy Chunjo position map=21 x=52070 y=166600, got map=%d x=%d y=%d", account.Characters[2].MapIndex, account.Characters[2].X, account.Characters[2].Y)
	}
}

func TestNewGameSessionFactoryDeletesCharacterAndPersistsTheEmptySlot(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: stubCharacters()}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}

	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}

	deleteRaw, err := worldproto.EncodeCharacterDelete(worldproto.CharacterDeletePacket{Index: 1, PrivateCode: "1234567"})
	if err != nil {
		t.Fatalf("encode character delete: %v", err)
	}
	deleteOut, err := flow.HandleClientFrame(decodeSingleFrame(t, deleteRaw))
	if err != nil {
		t.Fatalf("unexpected character delete error: %v", err)
	}
	if len(deleteOut) != 1 {
		t.Fatalf("expected 1 delete frame, got %d", len(deleteOut))
	}
	deleted, err := worldproto.DecodePlayerDeleteSuccess(decodeSingleFrame(t, deleteOut[0]))
	if err != nil {
		t.Fatalf("decode player delete success: %v", err)
	}
	if deleted.Index != 1 {
		t.Fatalf("unexpected delete success index: got %d want %d", deleted.Index, 1)
	}

	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if account.Characters[1].ID != 0 || account.Characters[1].VID != 0 || account.Characters[1].Name != "" {
		t.Fatalf("expected deleted slot identity fields to be empty, got %+v", account.Characters[1])
	}
	if len(account.Characters[1].Inventory) != 0 || len(account.Characters[1].Equipment) != 0 {
		t.Fatalf("expected deleted slot item state to normalize to empty slices, got %+v", account.Characters[1])
	}
	if account.Characters[0].Name != "MkmkWar" {
		t.Fatalf("expected other slot to stay intact, got %+v", account.Characters[0])
	}
}

func TestNewGameSessionFactoryReturnsVisibleWorldBootstrapForCreatedCharacter(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: stubCharacters()}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}

	factory, err := newGameSessionFactory(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}

	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	createRaw, err := worldproto.EncodeCharacterCreate(worldproto.CharacterCreatePacket{Index: 2, Name: "FreshSura", RaceNum: 2, Shape: 1})
	if err != nil {
		t.Fatalf("encode character create: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, createRaw)); err != nil {
		t.Fatalf("unexpected character create error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 2}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}

	enterGameOut, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame()))
	if err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}
	if len(enterGameOut) != 5 {
		t.Fatalf("expected 5 game bootstrap frames, got %d", len(enterGameOut))
	}
	added, err := worldproto.DecodeCharacterAdd(decodeSingleFrame(t, enterGameOut[1]))
	if err != nil {
		t.Fatalf("decode character add: %v", err)
	}
	if added.VID != 0x01020306 || added.RaceNum != 2 || added.Type != 6 || added.X != 52070 || added.Y != 166600 {
		t.Fatalf("unexpected created character add packet: %+v", added)
	}
	info, err := worldproto.DecodeCharacterAdditionalInfo(decodeSingleFrame(t, enterGameOut[2]))
	if err != nil {
		t.Fatalf("decode character additional info: %v", err)
	}
	if info.VID != 0x01020306 || info.Name != "FreshSura" || info.Empire != 2 || info.Parts[0] != 1 || info.Parts[3] != 0 || info.Level != 1 {
		t.Fatalf("unexpected created character additional info packet: %+v", info)
	}
	update, err := worldproto.DecodeCharacterUpdate(decodeSingleFrame(t, enterGameOut[3]))
	if err != nil {
		t.Fatalf("decode character update: %v", err)
	}
	if update.VID != 0x01020306 || update.Parts[0] != 1 || update.Parts[3] != 0 || update.MovingSpeed != 150 || update.AttackSpeed != 100 || update.GuildID != 0 {
		t.Fatalf("unexpected created character update packet: %+v", update)
	}
	pointChange, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, enterGameOut[4]))
	if err != nil {
		t.Fatalf("decode player point change: %v", err)
	}
	if pointChange.VID != 0x01020306 || pointChange.Type != 1 || pointChange.Amount != 650 || pointChange.Value != 650 {
		t.Fatalf("unexpected created player point change packet: %+v", pointChange)
	}
}

func TestNewGameSessionFactoryReturnsItemBootstrapForSelectedCharacter(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{{ID: 1001, Vnum: 0x11223344, Count: 3, Slot: 7}}
	characters[1].Equipment = []inventory.ItemInstance{{ID: 2002, Vnum: 0x55667788, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotShield}}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}

	factory, err := newGameSessionFactory(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}

	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}

	enterGameOut, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame()))
	if err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}
	if len(enterGameOut) != 7 {
		t.Fatalf("expected 7 game bootstrap frames, got %d", len(enterGameOut))
	}
	pointChange, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, enterGameOut[4]))
	if err != nil {
		t.Fatalf("decode player point change: %v", err)
	}
	if pointChange.VID != 0x01020305 || pointChange.Type != 1 || pointChange.Amount != 900 || pointChange.Value != 900 {
		t.Fatalf("unexpected selected player point change packet: %+v", pointChange)
	}
	inventorySet, err := itemproto.DecodeSet(decodeSingleFrame(t, enterGameOut[5]))
	if err != nil {
		t.Fatalf("decode inventory item bootstrap: %v", err)
	}
	if inventorySet.Position.WindowType != itemproto.WindowInventory || inventorySet.Position.Cell != 7 || inventorySet.Vnum != 0x11223344 || inventorySet.Count != 3 {
		t.Fatalf("unexpected inventory item bootstrap packet: %+v", inventorySet)
	}
	equipmentSet, err := itemproto.DecodeSet(decodeSingleFrame(t, enterGameOut[6]))
	if err != nil {
		t.Fatalf("decode equipment item bootstrap: %v", err)
	}
	if equipmentSet.Position.WindowType != itemproto.WindowInventory || equipmentSet.Position.Cell != itemproto.InventoryMaxCell+10 || equipmentSet.Vnum != 0x55667788 || equipmentSet.Count != 1 {
		t.Fatalf("unexpected equipment item bootstrap packet: %+v", equipmentSet)
	}
}

func TestNewGameSessionFactoryReturnsQuickslotBootstrapForSelectedCharacter(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Quickslots = []loginticket.Quickslot{
		{Position: 5, Type: quickslotproto.TypeItem, Slot: 7},
		{Position: 2, Type: quickslotproto.TypeSkill, Slot: 1},
	}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}

	factory, err := newGameSessionFactory(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}

	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}

	enterGameOut, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame()))
	if err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}
	if len(enterGameOut) != 7 {
		t.Fatalf("expected 7 game bootstrap frames with two quickslots, got %d", len(enterGameOut))
	}
	first, err := quickslotproto.DecodeAdd(decodeSingleFrame(t, enterGameOut[5]))
	if err != nil {
		t.Fatalf("decode first quickslot bootstrap: %v", err)
	}
	if first.Position != 2 || first.Slot.Type != quickslotproto.TypeSkill || first.Slot.Position != 1 {
		t.Fatalf("unexpected first quickslot bootstrap: %+v", first)
	}
	second, err := quickslotproto.DecodeAdd(decodeSingleFrame(t, enterGameOut[6]))
	if err != nil {
		t.Fatalf("decode second quickslot bootstrap: %v", err)
	}
	if second.Position != 5 || second.Slot.Type != quickslotproto.TypeItem || second.Slot.Position != 7 {
		t.Fatalf("unexpected second quickslot bootstrap: %+v", second)
	}
}

func TestNewGameSessionFactoryQuickslotAddPersistsAndEmitsAdd(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Inventory = append(characters[1].Inventory, inventory.ItemInstance{ID: 1001, Vnum: 0x11223344, Count: 1, Slot: 7})
	characters[1].Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeSkill, Slot: 1}}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	flow := newStartedGameFlow(t, store, accounts)
	out, err := flow.HandleClientFrame(decodeSingleFrame(t, quickslotproto.EncodeClientAdd(quickslotproto.ClientAddPacket{Position: 5, Slot: quickslotproto.Slot{Type: quickslotproto.TypeItem, Position: 7}})))
	if err != nil {
		t.Fatalf("unexpected quickslot add error: %v", err)
	}
	if len(out) != 1 {
		t.Fatalf("expected one quickslot add frame, got %d", len(out))
	}
	add, err := quickslotproto.DecodeAdd(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode quickslot add response: %v", err)
	}
	if add.Position != 5 || add.Slot.Type != quickslotproto.TypeItem || add.Slot.Position != 7 {
		t.Fatalf("unexpected quickslot add response: %+v", add)
	}

	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load account after quickslot add: %v", err)
	}
	if got := account.Characters[1].Quickslots; !reflect.DeepEqual(got, []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeSkill, Slot: 1},
		{Position: 5, Type: quickslotproto.TypeItem, Slot: 7},
	}) {
		t.Fatalf("unexpected persisted quickslots after add: %#v", got)
	}
}

func TestNewGameSessionFactoryQuickslotAddRejectsItemSlotWithoutInventoryItem(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{{ID: 1001, Vnum: 0x11223344, Count: 3, Slot: 5}}
	characters[1].Equipment = nil
	characters[1].Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeSkill, Slot: 1}}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	flow := newStartedGameFlow(t, store, accounts)
	out, err := flow.HandleClientFrame(decodeSingleFrame(t, quickslotproto.EncodeClientAdd(quickslotproto.ClientAddPacket{Position: 5, Slot: quickslotproto.Slot{Type: quickslotproto.TypeItem, Position: 7}})))
	if err != nil {
		t.Fatalf("unexpected rejected quickslot add error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected missing-item quickslot add to emit no frames, got %d", len(out))
	}

	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load account after rejected missing-item quickslot add: %v", err)
	}
	if got := account.Characters[1].Quickslots; !reflect.DeepEqual(got, characters[1].Quickslots) {
		t.Fatalf("expected missing-item quickslot add to preserve snapshot, got %#v", got)
	}
}

func TestNewGameSessionFactoryQuickslotDelAndSwapPersistAndEmitFrames(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeSkill, Slot: 1},
		{Position: 5, Type: quickslotproto.TypeItem, Slot: 7},
	}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	flow := newStartedGameFlow(t, store, accounts)
	deleteOut, err := flow.HandleClientFrame(decodeSingleFrame(t, quickslotproto.EncodeClientDel(quickslotproto.ClientDelPacket{Position: 2})))
	if err != nil {
		t.Fatalf("unexpected quickslot del error: %v", err)
	}
	if len(deleteOut) != 1 {
		t.Fatalf("expected one quickslot del frame, got %d", len(deleteOut))
	}
	deleted, err := quickslotproto.DecodeDel(decodeSingleFrame(t, deleteOut[0]))
	if err != nil {
		t.Fatalf("decode quickslot del response: %v", err)
	}
	if deleted.Position != 2 {
		t.Fatalf("unexpected quickslot del response: %+v", deleted)
	}

	swapOut, err := flow.HandleClientFrame(decodeSingleFrame(t, quickslotproto.EncodeClientSwap(quickslotproto.ClientSwapPacket{Position: 5, TargetPosition: 7})))
	if err != nil {
		t.Fatalf("unexpected quickslot swap error: %v", err)
	}
	if len(swapOut) != 1 {
		t.Fatalf("expected one quickslot swap frame, got %d", len(swapOut))
	}
	swapped, err := quickslotproto.DecodeSwap(decodeSingleFrame(t, swapOut[0]))
	if err != nil {
		t.Fatalf("decode quickslot swap response: %v", err)
	}
	if swapped.Position != 5 || swapped.TargetPosition != 7 {
		t.Fatalf("unexpected quickslot swap response: %+v", swapped)
	}

	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load account after quickslot mutations: %v", err)
	}
	if got := account.Characters[1].Quickslots; !reflect.DeepEqual(got, []loginticket.Quickslot{{Position: 7, Type: quickslotproto.TypeItem, Slot: 7}}) {
		t.Fatalf("unexpected persisted quickslots after del+swap: %#v", got)
	}
}

func TestNewGameSessionFactoryQuickslotAddRejectsInvalidInputWithoutPersisting(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeSkill, Slot: 1}}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	flow := newStartedGameFlow(t, store, accounts)
	out, err := flow.HandleClientFrame(decodeSingleFrame(t, quickslotproto.EncodeClientAdd(quickslotproto.ClientAddPacket{Position: 36, Slot: quickslotproto.Slot{Type: quickslotproto.TypeItem, Position: 7}})))
	if err != nil {
		t.Fatalf("unexpected rejected quickslot add error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected invalid quickslot add to emit no frames, got %d", len(out))
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load account after rejected quickslot add: %v", err)
	}
	if got := account.Characters[1].Quickslots; !reflect.DeepEqual(got, characters[1].Quickslots) {
		t.Fatalf("expected rejected quickslot add to preserve snapshot, got %#v", got)
	}
}

func TestNewGameSessionFactoryQuickslotAddSaveFailureRollsBackLiveMutation(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Inventory = append(characters[1].Inventory, inventory.ItemInstance{ID: 1001, Vnum: 0x11223344, Count: 1, Slot: 7})
	characters[1].Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeSkill, Slot: 1}}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	accounts := newDeferredFailingAccountStore(0, accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)})

	flow := newStartedGameFlow(t, store, accounts)
	out, err := flow.HandleClientFrame(decodeSingleFrame(t, quickslotproto.EncodeClientAdd(quickslotproto.ClientAddPacket{Position: 5, Slot: quickslotproto.Slot{Type: quickslotproto.TypeItem, Position: 7}})))
	if err != nil {
		t.Fatalf("unexpected quickslot add save-fail error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected save-failed quickslot add to emit no frames, got %d", len(out))
	}

	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load account after save-failed quickslot add: %v", err)
	}
	if got := account.Characters[1].Quickslots; !reflect.DeepEqual(got, characters[1].Quickslots) {
		t.Fatalf("expected save-failed quickslot add to leave persisted quickslots unchanged, got %#v", got)
	}
}

func TestNewGameSessionFactoryItemMoveSyncsMatchingItemQuickslot(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{{ID: 1001, Vnum: 0x11223344, Count: 3, Slot: 5}}
	characters[1].Equipment = []inventory.ItemInstance{}
	characters[1].Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	flow := newStartedGameFlow(t, store, accounts)
	moveOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{Source: itemproto.InventoryPosition(5), Destination: itemproto.InventoryPosition(6), Count: 0})))
	if err != nil {
		t.Fatalf("unexpected item move error: %v", err)
	}
	if len(moveOut) != 3 {
		t.Fatalf("expected delete+set+quickslot add frames for item move, got %d", len(moveOut))
	}
	quickslotRefresh, err := quickslotproto.DecodeAdd(decodeSingleFrame(t, moveOut[2]))
	if err != nil {
		t.Fatalf("decode quickslot refresh after item move: %v", err)
	}
	if quickslotRefresh.Position != 2 || quickslotRefresh.Slot.Type != quickslotproto.TypeItem || quickslotRefresh.Slot.Position != 6 {
		t.Fatalf("unexpected quickslot refresh after item move: %+v", quickslotRefresh)
	}

	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load account after item move quickslot sync: %v", err)
	}
	if got := account.Characters[1].Quickslots; !reflect.DeepEqual(got, []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
	}) {
		t.Fatalf("unexpected persisted quickslots after item move sync: %#v", got)
	}
}

func newStartedGameFlow(t *testing.T, store loginticket.Store, accounts accountstore.Store) service.SessionFlow {
	t.Helper()
	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}
	return flow
}

func TestNewGameSessionFactoryInventoryMovePersistsAndEmitsDeleteThenSet(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{{ID: 1001, Vnum: 0x11223344, Count: 3, Slot: 5}}
	characters[1].Equipment = []inventory.ItemInstance{}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	moveOut, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/inventory_move 5 6"})))
	if err != nil {
		t.Fatalf("unexpected inventory move error: %v", err)
	}
	if len(moveOut) != 2 {
		t.Fatalf("expected delete+set frames for inventory move, got %d", len(moveOut))
	}
	delPacket, err := itemproto.DecodeDel(decodeSingleFrame(t, moveOut[0]))
	if err != nil {
		t.Fatalf("decode inventory move delete: %v", err)
	}
	if delPacket.Position.WindowType != itemproto.WindowInventory || delPacket.Position.Cell != 5 {
		t.Fatalf("unexpected inventory move delete packet: %+v", delPacket)
	}
	setPacket, err := itemproto.DecodeSet(decodeSingleFrame(t, moveOut[1]))
	if err != nil {
		t.Fatalf("decode inventory move set: %v", err)
	}
	if setPacket.Position.WindowType != itemproto.WindowInventory || setPacket.Position.Cell != 6 || setPacket.Vnum != 0x11223344 || setPacket.Count != 3 {
		t.Fatalf("unexpected inventory move set packet: %+v", setPacket)
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[1].Inventory, []inventory.ItemInstance{{ID: 1001, Vnum: 0x11223344, Count: 3, Slot: 6}}) {
		t.Fatalf("unexpected persisted inventory after move: %#v", account.Characters[1].Inventory)
	}
}

func TestNewGameSessionFactoryItemMovePacketSwapsIncompatibleOccupiedDestinationWithoutCount(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{
		{ID: 1001, Vnum: 0x11223344, Count: 3, Slot: 5},
		{ID: 2002, Vnum: 0x55667788, Count: 1, Slot: 8},
	}
	characters[1].Equipment = []inventory.ItemInstance{}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	moveOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: itemproto.InventoryPosition(8),
		Count:       0,
	})))
	if err != nil {
		t.Fatalf("unexpected occupied-destination item move packet error: %v", err)
	}
	if len(moveOut) != 2 {
		t.Fatalf("expected two item-set frames for incompatible occupied-destination item move swap without count, got %d", len(moveOut))
	}
	fromPacket, err := itemproto.DecodeSet(decodeSingleFrame(t, moveOut[0]))
	if err != nil {
		t.Fatalf("decode item-move swap source refresh: %v", err)
	}
	if fromPacket.Position != itemproto.InventoryPosition(5) || fromPacket.Vnum != 0x55667788 || fromPacket.Count != 1 {
		t.Fatalf("unexpected item-move swap source refresh: %+v", fromPacket)
	}
	toPacket, err := itemproto.DecodeSet(decodeSingleFrame(t, moveOut[1]))
	if err != nil {
		t.Fatalf("decode item-move swap destination refresh: %v", err)
	}
	if toPacket.Position != itemproto.InventoryPosition(8) || toPacket.Vnum != 0x11223344 || toPacket.Count != 3 {
		t.Fatalf("unexpected item-move swap destination refresh: %+v", toPacket)
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[1].Inventory, []inventory.ItemInstance{
		{ID: 2002, Vnum: 0x55667788, Count: 1, Slot: 5},
		{ID: 1001, Vnum: 0x11223344, Count: 3, Slot: 8},
	}) {
		t.Fatalf("unexpected persisted inventory after item-move swap: %#v", account.Characters[1].Inventory)
	}
}

func TestNewGameSessionFactoryItemMovePacketZeroCountMergesCompatibleOccupiedDestination(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{
		{ID: 1001, Vnum: 27001, Count: 3, Slot: 5},
		{ID: 2002, Vnum: 27001, Count: 198, Slot: 8},
	}
	characters[1].Equipment = []inventory.ItemInstance{}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	moveOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: itemproto.InventoryPosition(8),
		Count:       0,
	})))
	if err != nil {
		t.Fatalf("unexpected compatible occupied-destination item move packet error: %v", err)
	}
	if len(moveOut) != 2 {
		t.Fatalf("expected two update frames for zero-count compatible occupied-destination merge, got %d", len(moveOut))
	}
	fromPacket, err := itemproto.DecodeUpdate(decodeSingleFrame(t, moveOut[0]))
	if err != nil {
		t.Fatalf("decode zero-count merge source refresh: %v", err)
	}
	if fromPacket.Position != itemproto.InventoryPosition(5) || fromPacket.Count != 1 {
		t.Fatalf("unexpected zero-count merge source refresh: %+v", fromPacket)
	}
	toPacket, err := itemproto.DecodeUpdate(decodeSingleFrame(t, moveOut[1]))
	if err != nil {
		t.Fatalf("decode zero-count merge destination refresh: %v", err)
	}
	if toPacket.Position != itemproto.InventoryPosition(8) || toPacket.Count != 200 {
		t.Fatalf("unexpected zero-count merge destination refresh: %+v", toPacket)
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[1].Inventory, []inventory.ItemInstance{
		{ID: 1001, Vnum: 27001, Count: 1, Slot: 5},
		{ID: 2002, Vnum: 27001, Count: 200, Slot: 8},
	}) {
		t.Fatalf("unexpected persisted inventory after zero-count compatible merge: %#v", account.Characters[1].Inventory)
	}
}

func TestNewGameSessionFactoryItemMovePacketSplitsPartialStackPersistsAndEmitsTwoSetFrames(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{{ID: 1001, Vnum: 27001, Count: 3, Slot: 5}}
	characters[1].Equipment = []inventory.ItemInstance{}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	moveOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: itemproto.InventoryPosition(6),
		Count:       2,
	})))
	if err != nil {
		t.Fatalf("unexpected item move packet error: %v", err)
	}
	if len(moveOut) != 2 {
		t.Fatalf("expected two set frames for partial stack split item move, got %d", len(moveOut))
	}
	fromPacket, err := itemproto.DecodeSet(decodeSingleFrame(t, moveOut[0]))
	if err != nil {
		t.Fatalf("decode partial item move source refresh: %v", err)
	}
	if fromPacket.Position.WindowType != itemproto.WindowInventory || fromPacket.Position.Cell != 5 || fromPacket.Vnum != 27001 || fromPacket.Count != 1 {
		t.Fatalf("unexpected partial item move source refresh: %+v", fromPacket)
	}
	toPacket, err := itemproto.DecodeSet(decodeSingleFrame(t, moveOut[1]))
	if err != nil {
		t.Fatalf("decode partial item move destination refresh: %v", err)
	}
	if toPacket.Position.WindowType != itemproto.WindowInventory || toPacket.Position.Cell != 6 || toPacket.Vnum != 27001 || toPacket.Count != 2 {
		t.Fatalf("unexpected partial item move destination refresh: %+v", toPacket)
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if len(account.Characters[1].Inventory) != 2 {
		t.Fatalf("expected two persisted inventory stacks after partial item move, got %#v", account.Characters[1].Inventory)
	}
	if account.Characters[1].Inventory[0] != (inventory.ItemInstance{ID: 1001, Vnum: 27001, Count: 1, Slot: 5}) {
		t.Fatalf("unexpected persisted source stack after partial item move: %#v", account.Characters[1].Inventory)
	}
	if account.Characters[1].Inventory[1].ID == 0 || account.Characters[1].Inventory[1].ID == 1001 || account.Characters[1].Inventory[1].Vnum != 27001 || account.Characters[1].Inventory[1].Count != 2 || account.Characters[1].Inventory[1].Slot != 6 {
		t.Fatalf("unexpected persisted destination split stack after partial item move: %#v", account.Characters[1].Inventory)
	}
}

func TestNewGameSessionFactoryItemMovePacketMergesPartialStackPersistsAndEmitsTwoUpdateFrames(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{
		{ID: 1001, Vnum: 27001, Count: 3, Slot: 5},
		{ID: 2002, Vnum: 27001, Count: 7, Slot: 8},
	}
	characters[1].Equipment = []inventory.ItemInstance{}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	moveOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: itemproto.InventoryPosition(8),
		Count:       2,
	})))
	if err != nil {
		t.Fatalf("unexpected item move packet error: %v", err)
	}
	if len(moveOut) != 2 {
		t.Fatalf("expected two update frames for partial stack merge item move, got %d", len(moveOut))
	}
	fromPacket, err := itemproto.DecodeUpdate(decodeSingleFrame(t, moveOut[0]))
	if err != nil {
		t.Fatalf("decode partial item merge source refresh: %v", err)
	}
	if fromPacket.Position.WindowType != itemproto.WindowInventory || fromPacket.Position.Cell != 5 || fromPacket.Count != 1 {
		t.Fatalf("unexpected partial item merge source refresh: %+v", fromPacket)
	}
	toPacket, err := itemproto.DecodeUpdate(decodeSingleFrame(t, moveOut[1]))
	if err != nil {
		t.Fatalf("decode partial item merge destination refresh: %v", err)
	}
	if toPacket.Position.WindowType != itemproto.WindowInventory || toPacket.Position.Cell != 8 || toPacket.Count != 9 {
		t.Fatalf("unexpected partial item merge destination refresh: %+v", toPacket)
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[1].Inventory, []inventory.ItemInstance{
		{ID: 1001, Vnum: 27001, Count: 1, Slot: 5},
		{ID: 2002, Vnum: 27001, Count: 9, Slot: 8},
	}) {
		t.Fatalf("unexpected persisted inventory after partial item merge: %#v", account.Characters[1].Inventory)
	}
}

func TestNewGameSessionFactoryItemMovePacketRejectsLockedDestinationWithoutMutation(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{
		{ID: 1001, Vnum: 27001, Count: 3, Slot: 5},
		{ID: 2002, Vnum: 1120, Count: 1, Slot: 8, Locked: true},
	}
	characters[1].Equipment = []inventory.ItemInstance{}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	moveOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: itemproto.InventoryPosition(8),
		Count:       0,
	})))
	if err != nil {
		t.Fatalf("unexpected locked-destination item move packet error: %v", err)
	}
	if len(moveOut) != 0 {
		t.Fatalf("expected locked-destination item move to fail closed with no frames, got %d", len(moveOut))
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[1].Inventory, characters[1].Inventory) {
		t.Fatalf("expected locked-destination item move to leave persisted inventory unchanged, got %#v want %#v", account.Characters[1].Inventory, characters[1].Inventory)
	}
}

func TestNewGameSessionFactoryItemMovePacketRejectsIncompatiblePartialStackDestinationWithoutMutation(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{
		{ID: 1001, Vnum: 27001, Count: 3, Slot: 5},
		{ID: 2002, Vnum: 1120, Count: 1, Slot: 8},
	}
	characters[1].Equipment = []inventory.ItemInstance{}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	moveOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: itemproto.InventoryPosition(8),
		Count:       2,
	})))
	if err != nil {
		t.Fatalf("unexpected incompatible item move packet error: %v", err)
	}
	if len(moveOut) != 0 {
		t.Fatalf("expected incompatible partial-stack item move to fail closed with no frames, got %d", len(moveOut))
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[1].Inventory, characters[1].Inventory) {
		t.Fatalf("expected incompatible partial-stack item move to leave persisted inventory unchanged, got %#v want %#v", account.Characters[1].Inventory, characters[1].Inventory)
	}
}

func TestNewGameSessionFactoryItemMovePacketRejectsTemplateMismatchedEquipSlotWithoutMutation(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemTemplates := staticItemTemplateStore{snapshot: itemcatalog.Snapshot{Templates: []itemcatalog.Template{{
		Vnum:      0x11223344,
		Name:      "Practice Sword",
		Stackable: false,
		MaxCount:  1,
		EquipSlot: inventory.EquipmentSlotWeapon.String(),
	}}}}
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{{ID: 1001, Vnum: 0x11223344, Count: 1, Slot: 8}}
	characters[1].Equipment = []inventory.ItemInstance{}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	flow := newStartedGameFlowWithItemStore(t, store, accounts, itemTemplates)

	equipOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{Source: itemproto.InventoryPosition(8), Destination: mustEquipmentPosition(t, 0)})))
	if err != nil {
		t.Fatalf("unexpected mismatched equip-slot item-move error: %v", err)
	}
	if len(equipOut) != 0 {
		t.Fatalf("expected mismatched equip-slot item move to fail closed with no frames, got %d", len(equipOut))
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if !sameItemInstances(account.Characters[1].Inventory, characters[1].Inventory) {
		t.Fatalf("expected mismatched equip-slot item move to leave inventory unchanged, got %#v want %#v", account.Characters[1].Inventory, characters[1].Inventory)
	}
	if len(account.Characters[1].Equipment) != 0 {
		t.Fatalf("expected mismatched equip-slot item move to leave equipment empty, got %#v", account.Characters[1].Equipment)
	}
}

func TestNewGameSessionFactoryItemMovePacketRejectsTemplateAntiFlagWithoutMutation(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemTemplates := staticItemTemplateStore{snapshot: itemcatalog.Snapshot{Templates: []itemcatalog.Template{{
		Vnum:        0x11223344,
		Name:        "Restricted Practice Armor",
		Stackable:   false,
		MaxCount:    1,
		EquipSlot:   inventory.EquipmentSlotBody.String(),
		AntiWarrior: true,
	}}}}
	characters := stubCharacters()
	characters[1].Job = 0
	characters[1].Inventory = []inventory.ItemInstance{{ID: 1001, Vnum: 0x11223344, Count: 1, Slot: 8}}
	characters[1].Equipment = []inventory.ItemInstance{}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	flow := newStartedGameFlowWithItemStore(t, store, accounts, itemTemplates)

	equipOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{Source: itemproto.InventoryPosition(8), Destination: mustEquipmentPosition(t, 0)})))
	if err != nil {
		t.Fatalf("unexpected anti-flagged item-move error: %v", err)
	}
	if len(equipOut) != 0 {
		t.Fatalf("expected anti-flagged item move to fail closed with no frames, got %d", len(equipOut))
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if !sameItemInstances(account.Characters[1].Inventory, characters[1].Inventory) {
		t.Fatalf("expected anti-flagged item move to leave inventory unchanged, got %#v want %#v", account.Characters[1].Inventory, characters[1].Inventory)
	}
	if len(account.Characters[1].Equipment) != 0 {
		t.Fatalf("expected anti-flagged item move to leave equipment empty, got %#v", account.Characters[1].Equipment)
	}
}

func TestNewGameSessionFactoryItemMovePacketEquipsInventoryItem(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{{ID: 1001, Vnum: 0x11223344, Count: 1, Slot: 8}}
	characters[1].Equipment = []inventory.ItemInstance{}
	characters[1].Quickslots = []loginticket.Quickslot{{Position: 4, Type: quickslotproto.TypeItem, Slot: 8}}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}
	bodyPosition, err := itemproto.EquipmentPosition(0)
	if err != nil {
		t.Fatalf("resolve body equipment position: %v", err)
	}

	equipOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{Source: itemproto.InventoryPosition(8), Destination: bodyPosition})))
	if err != nil {
		t.Fatalf("unexpected item-move equip error: %v", err)
	}
	if len(equipOut) != 4 {
		t.Fatalf("expected delete+set+update+quickslot-del frames for packet equip, got %d", len(equipOut))
	}
	delPacket, err := itemproto.DecodeDel(decodeSingleFrame(t, equipOut[0]))
	if err != nil {
		t.Fatalf("decode packet equip inventory delete: %v", err)
	}
	if delPacket.Position.WindowType != itemproto.WindowInventory || delPacket.Position.Cell != 8 {
		t.Fatalf("unexpected packet equip inventory delete packet: %+v", delPacket)
	}
	setPacket, err := itemproto.DecodeSet(decodeSingleFrame(t, equipOut[1]))
	if err != nil {
		t.Fatalf("decode packet equip equipment set: %v", err)
	}
	if setPacket.Position != bodyPosition || setPacket.Vnum != 0x11223344 || setPacket.Count != 1 {
		t.Fatalf("unexpected packet equip equipment set packet: %+v", setPacket)
	}
	if _, err := worldproto.DecodeCharacterUpdate(decodeSingleFrame(t, equipOut[2])); err != nil {
		t.Fatalf("decode packet equip character update: %v", err)
	}
	quickslotDelPacket, err := quickslotproto.DecodeDel(decodeSingleFrame(t, equipOut[3]))
	if err != nil {
		t.Fatalf("decode packet equip quickslot delete: %v", err)
	}
	if quickslotDelPacket.Position != 4 {
		t.Fatalf("unexpected packet equip quickslot delete packet: %+v", quickslotDelPacket)
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if len(account.Characters[1].Inventory) != 0 {
		t.Fatalf("expected persisted inventory to be empty after packet equip, got %#v", account.Characters[1].Inventory)
	}
	if !reflect.DeepEqual(account.Characters[1].Equipment, []inventory.ItemInstance{{ID: 1001, Vnum: 0x11223344, Count: 1, Slot: 0, Equipped: true, EquipSlot: inventory.EquipmentSlotBody}}) {
		t.Fatalf("unexpected persisted equipment after packet equip: %#v", account.Characters[1].Equipment)
	}
	if len(account.Characters[1].Quickslots) != 0 {
		t.Fatalf("expected persisted quickslots to delete equipped item reference, got %#v", account.Characters[1].Quickslots)
	}
}

func TestNewGameSessionFactoryItemMovePacketRejectsIrremovableTemplateUnequipWithoutMutation(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemTemplates := staticItemTemplateStore{snapshot: itemcatalog.Snapshot{Templates: []itemcatalog.Template{{
		Vnum:              0x11223344,
		Name:              "Fixed Armor",
		Stackable:         false,
		MaxCount:          1,
		EquipSlot:         inventory.EquipmentSlotBody.String(),
		Irremovable:       true,
		UnequipRejectText: "The seal prevents removing this item.",
	}}}}
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{}
	characters[1].Equipment = []inventory.ItemInstance{{ID: 1001, Vnum: 0x11223344, Count: 1, Slot: 0, Equipped: true, EquipSlot: inventory.EquipmentSlotBody}}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	flow := newStartedGameFlowWithItemStore(t, store, accounts, itemTemplates)
	bodyPosition := mustEquipmentPosition(t, 0)
	unequipOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{Source: bodyPosition, Destination: itemproto.InventoryPosition(8)})))
	if err != nil {
		t.Fatalf("unexpected irremovable unequip packet error: %v", err)
	}
	if len(unequipOut) != 1 {
		t.Fatalf("expected irremovable unequip to emit one info rejection frame, got %d", len(unequipOut))
	}
	reject, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, unequipOut[0]))
	if err != nil {
		t.Fatalf("decode irremovable unequip rejection chat: %v", err)
	}
	if reject.Type != chatproto.ChatTypeInfo || reject.VID != 0 || reject.Message != "The seal prevents removing this item." {
		t.Fatalf("unexpected irremovable unequip rejection chat: %+v", reject)
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if !sameItemInstances(account.Characters[1].Equipment, characters[1].Equipment) {
		t.Fatalf("expected irremovable unequip to leave equipment unchanged, got %#v want %#v", account.Characters[1].Equipment, characters[1].Equipment)
	}
	if len(account.Characters[1].Inventory) != 0 {
		t.Fatalf("expected irremovable unequip to leave inventory empty, got %#v", account.Characters[1].Inventory)
	}
}

func TestNewGameSessionFactorySlashUnequipRejectsIrremovableTemplateWithAuthoredText(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemTemplates := staticItemTemplateStore{snapshot: itemcatalog.Snapshot{Templates: []itemcatalog.Template{{
		Vnum:              0x11223345,
		Name:              "Fixed Slash Armor",
		Stackable:         false,
		MaxCount:          1,
		EquipSlot:         inventory.EquipmentSlotBody.String(),
		Irremovable:       true,
		UnequipRejectText: "The slash seal prevents removing this item.",
	}}}}
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{}
	characters[1].Equipment = []inventory.ItemInstance{{ID: 1002, Vnum: 0x11223345, Count: 1, Slot: 0, Equipped: true, EquipSlot: inventory.EquipmentSlotBody}}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	flow := newStartedGameFlowWithItemStore(t, store, accounts, itemTemplates)
	unequipOut, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/unequip_item body 8"})))
	if err != nil {
		t.Fatalf("unexpected slash irremovable unequip error: %v", err)
	}
	if len(unequipOut) != 1 {
		t.Fatalf("expected slash irremovable unequip to emit one info rejection frame, got %d", len(unequipOut))
	}
	reject, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, unequipOut[0]))
	if err != nil {
		t.Fatalf("decode slash irremovable unequip rejection chat: %v", err)
	}
	if reject.Type != chatproto.ChatTypeInfo || reject.VID != 0 || reject.Message != "The slash seal prevents removing this item." {
		t.Fatalf("unexpected slash irremovable unequip rejection chat: %+v", reject)
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if !sameItemInstances(account.Characters[1].Equipment, characters[1].Equipment) {
		t.Fatalf("expected slash irremovable unequip to leave equipment unchanged, got %#v want %#v", account.Characters[1].Equipment, characters[1].Equipment)
	}
	if len(account.Characters[1].Inventory) != 0 {
		t.Fatalf("expected slash irremovable unequip to leave inventory empty, got %#v", account.Characters[1].Inventory)
	}
}

func TestItemUnequipRejectTextUsesTemplateMetadataWithFallback(t *testing.T) {
	if got := itemUnequipRejectText(itemcatalog.Template{Vnum: 11200, Name: "Fixed Armor", Stackable: false, MaxCount: 1, EquipSlot: inventory.EquipmentSlotBody.String(), Irremovable: true}); got != itemUnequipRejectedInfoMessage {
		t.Fatalf("expected default unequip rejection message, got %q", got)
	}
	template := itemcatalog.Template{Vnum: 11200, Name: "Sealed Armor", Stackable: false, MaxCount: 1, EquipSlot: inventory.EquipmentSlotBody.String(), Irremovable: true, UnequipRejectText: "The seal prevents removing this item."}
	if got := itemUnequipRejectText(template); got != template.UnequipRejectText {
		t.Fatalf("expected template-authored unequip rejection message %q, got %q", template.UnequipRejectText, got)
	}
}

func TestNewGameSessionFactoryItemMovePacketUnequipsEquipmentItem(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{}
	characters[1].Equipment = []inventory.ItemInstance{{ID: 1001, Vnum: 0x11223344, Count: 1, Slot: 0, Equipped: true, EquipSlot: inventory.EquipmentSlotBody}}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}
	bodyPosition, err := itemproto.EquipmentPosition(0)
	if err != nil {
		t.Fatalf("resolve body equipment position: %v", err)
	}

	unequipOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{Source: bodyPosition, Destination: itemproto.InventoryPosition(8)})))
	if err != nil {
		t.Fatalf("unexpected item-move unequip error: %v", err)
	}
	if len(unequipOut) != 3 {
		t.Fatalf("expected delete+set+update frames for packet unequip, got %d", len(unequipOut))
	}
	delPacket, err := itemproto.DecodeDel(decodeSingleFrame(t, unequipOut[0]))
	if err != nil {
		t.Fatalf("decode packet unequip equipment delete: %v", err)
	}
	if delPacket.Position != bodyPosition {
		t.Fatalf("unexpected packet unequip equipment delete packet: %+v", delPacket)
	}
	setPacket, err := itemproto.DecodeSet(decodeSingleFrame(t, unequipOut[1]))
	if err != nil {
		t.Fatalf("decode packet unequip inventory set: %v", err)
	}
	if setPacket.Position != itemproto.InventoryPosition(8) || setPacket.Vnum != 0x11223344 || setPacket.Count != 1 {
		t.Fatalf("unexpected packet unequip inventory set packet: %+v", setPacket)
	}
	if _, err := worldproto.DecodeCharacterUpdate(decodeSingleFrame(t, unequipOut[2])); err != nil {
		t.Fatalf("decode packet unequip character update: %v", err)
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if len(account.Characters[1].Equipment) != 0 {
		t.Fatalf("expected persisted equipment to be empty after packet unequip, got %#v", account.Characters[1].Equipment)
	}
	if !reflect.DeepEqual(account.Characters[1].Inventory, []inventory.ItemInstance{{ID: 1001, Vnum: 0x11223344, Count: 1, Slot: 8}}) {
		t.Fatalf("unexpected persisted inventory after packet unequip: %#v", account.Characters[1].Inventory)
	}
}

func TestNewGameSessionFactoryItemMovePacketRejectsCountedEquipOrUnequipWithoutMutation(t *testing.T) {
	cases := []struct {
		name      string
		inventory []inventory.ItemInstance
		equipment []inventory.ItemInstance
		packet    itemproto.ClientMovePacket
	}{
		{
			name:      "counted equip",
			inventory: []inventory.ItemInstance{{ID: 1001, Vnum: 0x11223344, Count: 1, Slot: 8}},
			packet: itemproto.ClientMovePacket{
				Source:      itemproto.InventoryPosition(8),
				Destination: mustEquipmentPosition(t, 0),
				Count:       1,
			},
		},
		{
			name:      "counted unequip",
			equipment: []inventory.ItemInstance{{ID: 1002, Vnum: 0x55667788, Count: 1, Slot: 0, Equipped: true, EquipSlot: inventory.EquipmentSlotBody}},
			packet: itemproto.ClientMovePacket{
				Source:      mustEquipmentPosition(t, 0),
				Destination: itemproto.InventoryPosition(8),
				Count:       1,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			characters := stubCharacters()
			characters[1].Inventory = append([]inventory.ItemInstance(nil), tc.inventory...)
			characters[1].Equipment = append([]inventory.ItemInstance(nil), tc.equipment...)
			if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
				t.Fatalf("issue login ticket: %v", err)
			}
			if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
				t.Fatalf("seed account store: %v", err)
			}

			flow := newStartedGameFlow(t, store, accounts)
			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(tc.packet)))
			if err != nil {
				t.Fatalf("unexpected counted equipment item move error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected %s to fail closed with no frames, got %d", tc.name, len(out))
			}
			account, err := accounts.Load(StubLogin)
			if err != nil {
				t.Fatalf("load account after counted equipment item move: %v", err)
			}
			if !sameItemInstances(account.Characters[1].Inventory, tc.inventory) {
				t.Fatalf("expected %s to leave inventory unchanged, got %#v want %#v", tc.name, account.Characters[1].Inventory, tc.inventory)
			}
			if !sameItemInstances(account.Characters[1].Equipment, tc.equipment) {
				t.Fatalf("expected %s to leave equipment unchanged, got %#v want %#v", tc.name, account.Characters[1].Equipment, tc.equipment)
			}
		})
	}
}

func mustEquipmentPosition(t *testing.T, wearCell uint16) itemproto.Position {
	t.Helper()
	position, err := itemproto.EquipmentPosition(wearCell)
	if err != nil {
		t.Fatalf("resolve equipment position: %v", err)
	}
	return position
}

func sameItemInstances(a, b []inventory.ItemInstance) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestNewGameSessionFactoryEquipPersistsAndEmitsInventoryDeleteThenEquipmentSet(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{{ID: 1001, Vnum: 0x11223344, Count: 1, Slot: 8}}
	characters[1].Equipment = []inventory.ItemInstance{}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	equipOut, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/equip_item 8 body"})))
	if err != nil {
		t.Fatalf("unexpected equip error: %v", err)
	}
	if len(equipOut) != 3 {
		t.Fatalf("expected delete+set+update frames for equip, got %d", len(equipOut))
	}
	delPacket, err := itemproto.DecodeDel(decodeSingleFrame(t, equipOut[0]))
	if err != nil {
		t.Fatalf("decode equip inventory delete: %v", err)
	}
	if delPacket.Position.WindowType != itemproto.WindowInventory || delPacket.Position.Cell != 8 {
		t.Fatalf("unexpected equip inventory delete packet: %+v", delPacket)
	}
	setPacket, err := itemproto.DecodeSet(decodeSingleFrame(t, equipOut[1]))
	if err != nil {
		t.Fatalf("decode equip equipment set: %v", err)
	}
	wantBodyPosition, err := itemproto.EquipmentPosition(0)
	if err != nil {
		t.Fatalf("resolve body equipment position: %v", err)
	}
	if setPacket.Position != wantBodyPosition || setPacket.Vnum != 0x11223344 || setPacket.Count != 1 {
		t.Fatalf("unexpected equip equipment set packet: %+v", setPacket)
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if len(account.Characters[1].Inventory) != 0 {
		t.Fatalf("expected persisted inventory to be empty after equip, got %#v", account.Characters[1].Inventory)
	}
	if !reflect.DeepEqual(account.Characters[1].Equipment, []inventory.ItemInstance{{ID: 1001, Vnum: 0x11223344, Count: 1, Slot: 0, Equipped: true, EquipSlot: inventory.EquipmentSlotBody}}) {
		t.Fatalf("unexpected persisted equipment after equip: %#v", account.Characters[1].Equipment)
	}
}

func TestNewGameSessionFactoryEquipDeletesOnlySourceItemQuickslot(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{{ID: 1001, Vnum: 0x11223344, Count: 1, Slot: 8}}
	characters[1].Equipment = []inventory.ItemInstance{}
	characters[1].Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 8},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 8},
	}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	equipOut, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/equip_item 8 body"})))
	if err != nil {
		t.Fatalf("unexpected equip quickslot sync error: %v", err)
	}
	if len(equipOut) != 4 {
		t.Fatalf("expected delete+set+update+quickslot delete frames for equip, got %d", len(equipOut))
	}
	quickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, equipOut[3]))
	if err != nil {
		t.Fatalf("decode equip quickslot delete: %v", err)
	}
	if quickslotDel.Position != 2 {
		t.Fatalf("expected equip to delete only item quickslot position 2, got %+v", quickslotDel)
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if got := account.Characters[1].Quickslots; !reflect.DeepEqual(got, []loginticket.Quickslot{{Position: 3, Type: quickslotproto.TypeSkill, Slot: 8}}) {
		t.Fatalf("expected equip to preserve only non-item source quickslot, got %#v", got)
	}
}

func TestNewGameSessionFactoryUnequipPersistsAndEmitsEquipmentDeleteThenInventorySet(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{}
	characters[1].Equipment = []inventory.ItemInstance{{ID: 2002, Vnum: 0x55667788, Count: 1, Slot: 0, Equipped: true, EquipSlot: inventory.EquipmentSlotWeapon}}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	unequipOut, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/unequip_item weapon 4"})))
	if err != nil {
		t.Fatalf("unexpected unequip error: %v", err)
	}
	if len(unequipOut) != 3 {
		t.Fatalf("expected delete+set+update frames for unequip, got %d", len(unequipOut))
	}
	delPacket, err := itemproto.DecodeDel(decodeSingleFrame(t, unequipOut[0]))
	if err != nil {
		t.Fatalf("decode unequip equipment delete: %v", err)
	}
	wantWeaponPosition, err := itemproto.EquipmentPosition(4)
	if err != nil {
		t.Fatalf("resolve weapon equipment position: %v", err)
	}
	if delPacket.Position != wantWeaponPosition {
		t.Fatalf("unexpected unequip equipment delete packet: %+v", delPacket)
	}
	setPacket, err := itemproto.DecodeSet(decodeSingleFrame(t, unequipOut[1]))
	if err != nil {
		t.Fatalf("decode unequip inventory set: %v", err)
	}
	if setPacket.Position.WindowType != itemproto.WindowInventory || setPacket.Position.Cell != 4 || setPacket.Vnum != 0x55667788 || setPacket.Count != 1 {
		t.Fatalf("unexpected unequip inventory set packet: %+v", setPacket)
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[1].Inventory, []inventory.ItemInstance{{ID: 2002, Vnum: 0x55667788, Count: 1, Slot: 4}}) {
		t.Fatalf("unexpected persisted inventory after unequip: %#v", account.Characters[1].Inventory)
	}
	if len(account.Characters[1].Equipment) != 0 {
		t.Fatalf("expected persisted equipment to be empty after unequip, got %#v", account.Characters[1].Equipment)
	}
}

func TestNewGameSessionFactoryEquipAppendsCharacterUpdateWithProjectedAppearance(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{{ID: 1001, Vnum: 11500, Count: 1, Slot: 8}}
	characters[1].Equipment = []inventory.ItemInstance{}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	equipOut, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/equip_item 8 body"})))
	if err != nil {
		t.Fatalf("unexpected equip error: %v", err)
	}
	if len(equipOut) != 3 {
		t.Fatalf("expected delete+set+update frames for equip, got %d", len(equipOut))
	}
	update, err := worldproto.DecodeCharacterUpdate(decodeSingleFrame(t, equipOut[2]))
	if err != nil {
		t.Fatalf("decode equip character update: %v", err)
	}
	if update.VID != characters[1].VID || update.Parts != [worldproto.CharacterEquipmentPartCount]uint16{11500, 0, 0, 202} {
		t.Fatalf("unexpected equip appearance update packet: %+v", update)
	}
}

func TestNewGameSessionFactoryUnequipAppendsCharacterUpdateClearingProjectedAppearance(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{}
	characters[1].Equipment = []inventory.ItemInstance{{ID: 2002, Vnum: 11200, Count: 1, Slot: 0, Equipped: true, EquipSlot: inventory.EquipmentSlotWeapon}}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	unequipOut, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/unequip_item weapon 4"})))
	if err != nil {
		t.Fatalf("unexpected unequip error: %v", err)
	}
	if len(unequipOut) != 3 {
		t.Fatalf("expected delete+set+update frames for unequip, got %d", len(unequipOut))
	}
	update, err := worldproto.DecodeCharacterUpdate(decodeSingleFrame(t, unequipOut[2]))
	if err != nil {
		t.Fatalf("decode unequip character update: %v", err)
	}
	if update.VID != characters[1].VID || update.Parts != [worldproto.CharacterEquipmentPartCount]uint16{102, 0, 0, 202} {
		t.Fatalf("unexpected unequip appearance update packet: %+v", update)
	}
}

func TestNewGameSessionFactorySlashEquipRejectsTemplateAntiGetWithoutMutation(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Points[bootstrapPlayerPointValueIndex] = 700
	characters[1].Inventory = []inventory.ItemInstance{{ID: 1001, Vnum: 12200, Count: 1, Slot: 8}}
	characters[1].Equipment = []inventory.ItemInstance{}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	gameRuntime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	flow := gameRuntime.SessionFactory()()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}
	// Simulate a template reload/content correction after bootstrap: slash equip
	// must still respect AntiGet rather than bypassing the template-backed guard.
	template := gameRuntime.itemTemplates[12200]
	template.AntiGet = true
	gameRuntime.itemTemplates[12200] = template

	equipOut, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/equip_item 8 weapon"})))
	if err != nil {
		t.Fatalf("unexpected anti-get slash equip error: %v", err)
	}
	if len(equipOut) != 0 {
		t.Fatalf("expected anti-get slash equip to fail closed with no frames, got %d", len(equipOut))
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if got := account.Characters[1].Points[bootstrapPlayerPointValueIndex]; got != 700 {
		t.Fatalf("expected anti-get slash equip to leave points at 700, got %d", got)
	}
	if !sameItemInstances(account.Characters[1].Inventory, characters[1].Inventory) {
		t.Fatalf("expected anti-get slash equip to leave inventory unchanged, got %#v want %#v", account.Characters[1].Inventory, characters[1].Inventory)
	}
	if len(account.Characters[1].Equipment) != 0 {
		t.Fatalf("expected anti-get slash equip to leave equipment empty, got %#v", account.Characters[1].Equipment)
	}
}

func TestNewGameSessionFactoryEquipAppendsPlayerPointChangeForTemplateBackedEffect(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Points[bootstrapPlayerPointValueIndex] = 700
	characters[1].Inventory = []inventory.ItemInstance{{ID: 1001, Vnum: 12200, Count: 1, Slot: 8}}
	characters[1].Equipment = []inventory.ItemInstance{}
	wantVID := characters[1].VID
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	equipOut, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/equip_item 8 weapon"})))
	if err != nil {
		t.Fatalf("unexpected equip error: %v", err)
	}
	if len(equipOut) != 4 {
		t.Fatalf("expected delete+set+point-change+update frames for equip, got %d", len(equipOut))
	}
	pointPacket, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, equipOut[2]))
	if err != nil {
		t.Fatalf("decode equip point-change frame: %v", err)
	}
	if pointPacket.VID != wantVID || pointPacket.Type != bootstrapPlayerPointType || pointPacket.Amount != 10 || pointPacket.Value != 710 {
		t.Fatalf("unexpected equip point-change packet: %+v", pointPacket)
	}
	update, err := worldproto.DecodeCharacterUpdate(decodeSingleFrame(t, equipOut[3]))
	if err != nil {
		t.Fatalf("decode equip character update: %v", err)
	}
	if update.VID != wantVID || update.Parts != [worldproto.CharacterEquipmentPartCount]uint16{102, 12200, 0, 202} {
		t.Fatalf("unexpected equip appearance update packet: %+v", update)
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if got := account.Characters[1].Points[bootstrapPlayerPointValueIndex]; got != 710 {
		t.Fatalf("expected persisted points[1] to be 710 after equip, got %d", got)
	}
}

func TestNewGameSessionFactoryEquipAppliesNegativeTemplateBackedPointEffect(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Points[bootstrapPlayerPointValueIndex] = 700
	characters[1].Inventory = []inventory.ItemInstance{{ID: 1001, Vnum: 12201, Count: 1, Slot: 8}}
	characters[1].Equipment = []inventory.ItemInstance{}
	wantVID := characters[1].VID
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	equipOut, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/equip_item 8 weapon"})))
	if err != nil {
		t.Fatalf("unexpected negative-effect equip error: %v", err)
	}
	if len(equipOut) != 4 {
		t.Fatalf("expected delete+set+negative-point-change+update frames for equip, got %d", len(equipOut))
	}
	pointPacket, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, equipOut[2]))
	if err != nil {
		t.Fatalf("decode negative-effect equip point-change frame: %v", err)
	}
	if pointPacket.VID != wantVID || pointPacket.Type != bootstrapPlayerPointType || pointPacket.Amount != -10 || pointPacket.Value != 690 {
		t.Fatalf("unexpected negative-effect equip point-change packet: %+v", pointPacket)
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if got := account.Characters[1].Points[bootstrapPlayerPointValueIndex]; got != 690 {
		t.Fatalf("expected persisted points[1] to be 690 after negative-effect equip, got %d", got)
	}
}

func TestNewGameSessionFactoryItemMovePacketRejectsTemplateMismatchedEffectSlotWithoutMutation(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Points[bootstrapPlayerPointValueIndex] = 700
	characters[1].Inventory = []inventory.ItemInstance{{ID: 1001, Vnum: 12200, Count: 1, Slot: 8}}
	characters[1].Equipment = []inventory.ItemInstance{}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	equipOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{Source: itemproto.InventoryPosition(8), Destination: mustEquipmentPosition(t, 0)})))
	if err != nil {
		t.Fatalf("unexpected mismatched-slot packet equip error: %v", err)
	}
	if len(equipOut) != 0 {
		t.Fatalf("expected mismatched-slot packet equip to fail closed with no frames, got %d", len(equipOut))
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if got := account.Characters[1].Points[bootstrapPlayerPointValueIndex]; got != 700 {
		t.Fatalf("expected persisted points[1] to stay 700 after mismatched-slot packet equip, got %d", got)
	}
	if !sameItemInstances(account.Characters[1].Inventory, characters[1].Inventory) {
		t.Fatalf("expected mismatched-slot packet equip to leave inventory unchanged, got %#v want %#v", account.Characters[1].Inventory, characters[1].Inventory)
	}
	if len(account.Characters[1].Equipment) != 0 {
		t.Fatalf("expected mismatched-slot packet equip to leave equipment empty, got %#v", account.Characters[1].Equipment)
	}
}

func TestNewGameSessionFactoryUnequipAppendsPlayerPointChangeForTemplateBackedEffect(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Points[bootstrapPlayerPointValueIndex] = 710
	characters[1].Inventory = []inventory.ItemInstance{}
	characters[1].Equipment = []inventory.ItemInstance{{ID: 2002, Vnum: 12200, Count: 1, Slot: 0, Equipped: true, EquipSlot: inventory.EquipmentSlotWeapon}}
	wantVID := characters[1].VID
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	unequipOut, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/unequip_item weapon 4"})))
	if err != nil {
		t.Fatalf("unexpected unequip error: %v", err)
	}
	if len(unequipOut) != 4 {
		t.Fatalf("expected delete+set+point-change+update frames for unequip, got %d", len(unequipOut))
	}
	pointPacket, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, unequipOut[2]))
	if err != nil {
		t.Fatalf("decode unequip point-change frame: %v", err)
	}
	if pointPacket.VID != wantVID || pointPacket.Type != bootstrapPlayerPointType || pointPacket.Amount != -10 || pointPacket.Value != 700 {
		t.Fatalf("unexpected unequip point-change packet: %+v", pointPacket)
	}
	update, err := worldproto.DecodeCharacterUpdate(decodeSingleFrame(t, unequipOut[3]))
	if err != nil {
		t.Fatalf("decode unequip character update: %v", err)
	}
	if update.VID != wantVID || update.Parts != [worldproto.CharacterEquipmentPartCount]uint16{102, 0, 0, 202} {
		t.Fatalf("unexpected unequip appearance update packet: %+v", update)
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if got := account.Characters[1].Points[bootstrapPlayerPointValueIndex]; got != 700 {
		t.Fatalf("expected persisted points[1] to be 700 after unequip, got %d", got)
	}
}

func TestNewGameSessionFactoryUnequipReversesNegativeTemplateBackedPointEffect(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Points[bootstrapPlayerPointValueIndex] = 690
	characters[1].Inventory = []inventory.ItemInstance{}
	characters[1].Equipment = []inventory.ItemInstance{{ID: 2002, Vnum: 12201, Count: 1, Slot: 0, Equipped: true, EquipSlot: inventory.EquipmentSlotWeapon}}
	wantVID := characters[1].VID
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	unequipOut, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/unequip_item weapon 4"})))
	if err != nil {
		t.Fatalf("unexpected negative-effect unequip error: %v", err)
	}
	if len(unequipOut) != 4 {
		t.Fatalf("expected delete+set+positive-point-change+update frames for unequip, got %d", len(unequipOut))
	}
	pointPacket, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, unequipOut[2]))
	if err != nil {
		t.Fatalf("decode negative-effect unequip point-change frame: %v", err)
	}
	if pointPacket.VID != wantVID || pointPacket.Type != bootstrapPlayerPointType || pointPacket.Amount != 10 || pointPacket.Value != 700 {
		t.Fatalf("unexpected negative-effect unequip point-change packet: %+v", pointPacket)
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if got := account.Characters[1].Points[bootstrapPlayerPointValueIndex]; got != 700 {
		t.Fatalf("expected persisted points[1] to be 700 after negative-effect unequip, got %d", got)
	}
}

func TestNewGameSessionFactoryItemUsePersistsPointChangeAndDecrementsTheConsumableStack(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Points[bootstrapPlayerPointValueIndex] = 700
	characters[1].Inventory = []inventory.ItemInstance{{ID: 1001, Vnum: 27001, Count: 3, Slot: 5}}
	characters[1].Equipment = []inventory.ItemInstance{}
	wantVID := characters[1].VID
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	useOut, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/use_item 5"})))
	if err != nil {
		t.Fatalf("unexpected item use error: %v", err)
	}
	if len(useOut) != 3 {
		t.Fatalf("expected point-change + item-update + info frames for item use, got %d", len(useOut))
	}
	pointPacket, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, useOut[0]))
	if err != nil {
		t.Fatalf("decode point-change frame: %v", err)
	}
	if pointPacket.VID != wantVID || pointPacket.Type != bootstrapPlayerPointType || pointPacket.Amount != 50 || pointPacket.Value != 750 {
		t.Fatalf("unexpected point-change packet: %+v", pointPacket)
	}
	setPacket, err := itemproto.DecodeUpdate(decodeSingleFrame(t, useOut[1]))
	if err != nil {
		t.Fatalf("decode item-use update frame: %v", err)
	}
	if setPacket.Position.WindowType != itemproto.WindowInventory || setPacket.Position.Cell != 5 || setPacket.Count != 2 {
		t.Fatalf("unexpected item-use update packet: %+v", setPacket)
	}
	infoPacket, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, useOut[2]))
	if err != nil {
		t.Fatalf("decode item-use info frame: %v", err)
	}
	if infoPacket.Type != chatproto.ChatTypeInfo || infoPacket.VID != 0 || infoPacket.Message != "consume:27001:+50" {
		t.Fatalf("unexpected item-use info packet: %+v", infoPacket)
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if got := account.Characters[1].Points[bootstrapPlayerPointValueIndex]; got != 750 {
		t.Fatalf("expected persisted points[1] to be 750 after item use, got %d", got)
	}
	if !reflect.DeepEqual(account.Characters[1].Inventory, []inventory.ItemInstance{{ID: 1001, Vnum: 27001, Count: 2, Slot: 5}}) {
		t.Fatalf("unexpected persisted inventory after item use: %#v", account.Characters[1].Inventory)
	}
}

func TestNewGameSessionFactoryItemUsePacketPersistsPointChangeAndDecrementsTheConsumableStack(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Points[bootstrapPlayerPointValueIndex] = 700
	characters[1].Inventory = []inventory.ItemInstance{{ID: 1001, Vnum: 27001, Count: 3, Slot: 5}}
	characters[1].Equipment = []inventory.ItemInstance{}
	wantVID := characters[1].VID
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	useOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.Position{WindowType: itemproto.WindowInventory, Cell: 5}})))
	if err != nil {
		t.Fatalf("unexpected packet item-use error: %v", err)
	}
	if len(useOut) != 4 {
		t.Fatalf("expected use echo + point-change + item-update + info frames for packet item use, got %d", len(useOut))
	}
	usePacket, err := itemproto.DecodeUse(decodeSingleFrame(t, useOut[0]))
	if err != nil {
		t.Fatalf("decode packet item-use echo frame: %v", err)
	}
	if usePacket.Position != itemproto.InventoryPosition(5) || usePacket.CharacterVID != wantVID || usePacket.VictimVID != wantVID || usePacket.Vnum != 27001 {
		t.Fatalf("unexpected packet item-use echo packet: %+v", usePacket)
	}
	pointPacket, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, useOut[1]))
	if err != nil {
		t.Fatalf("decode point-change frame: %v", err)
	}
	if pointPacket.VID != wantVID || pointPacket.Type != bootstrapPlayerPointType || pointPacket.Amount != 50 || pointPacket.Value != 750 {
		t.Fatalf("unexpected point-change packet: %+v", pointPacket)
	}
	setPacket, err := itemproto.DecodeUpdate(decodeSingleFrame(t, useOut[2]))
	if err != nil {
		t.Fatalf("decode packet item-use update frame: %v", err)
	}
	if setPacket.Position.WindowType != itemproto.WindowInventory || setPacket.Position.Cell != 5 || setPacket.Count != 2 {
		t.Fatalf("unexpected packet item-use update packet: %+v", setPacket)
	}
	infoPacket, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, useOut[3]))
	if err != nil {
		t.Fatalf("decode packet item-use info frame: %v", err)
	}
	if infoPacket.Type != chatproto.ChatTypeInfo || infoPacket.VID != 0 || infoPacket.Message != "consume:27001:+50" {
		t.Fatalf("unexpected packet item-use info packet: %+v", infoPacket)
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if got := account.Characters[1].Points[bootstrapPlayerPointValueIndex]; got != 750 {
		t.Fatalf("expected persisted points[1] to be 750 after packet item use, got %d", got)
	}
	if !reflect.DeepEqual(account.Characters[1].Inventory, []inventory.ItemInstance{{ID: 1001, Vnum: 27001, Count: 2, Slot: 5}}) {
		t.Fatalf("unexpected persisted inventory after packet item use: %#v", account.Characters[1].Inventory)
	}
}

func TestNewGameSessionFactoryItemUsePacketRejectsAuthoredJobAntiFlagWithoutMutation(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Points[bootstrapPlayerPointValueIndex] = 700
	characters[1].Inventory = []inventory.ItemInstance{{ID: 1001, Vnum: 27001, Count: 3, Slot: 5}}
	characters[1].Equipment = []inventory.ItemInstance{}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}
	itemTemplates := staticItemTemplateStore{snapshot: itemcatalog.Snapshot{Templates: []itemcatalog.Template{{
		Vnum:       27001,
		Name:       "Shaman-Restricted Potion",
		Stackable:  true,
		MaxCount:   200,
		AntiShaman: true,
		UseEffect: &itemcatalog.UseEffect{
			PointType:  bootstrapPlayerPointType,
			PointIndex: bootstrapPlayerPointValueIndex,
			PointDelta: 50,
			Message:    "consume:27001:+50",
		},
	}}}}
	flow := newStartedGameFlowWithItemStore(t, store, accounts, itemTemplates)

	useOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.Position{WindowType: itemproto.WindowInventory, Cell: 5}})))
	if err != nil {
		t.Fatalf("unexpected packet item-use error: %v", err)
	}
	if len(useOut) != 0 {
		t.Fatalf("expected authored anti-shaman item-use to fail closed with no frames, got %d", len(useOut))
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if got := account.Characters[1].Points[bootstrapPlayerPointValueIndex]; got != 700 {
		t.Fatalf("expected persisted points[1] to stay unchanged after anti-flag item-use attempt, got %d", got)
	}
	if !reflect.DeepEqual(account.Characters[1].Inventory, []inventory.ItemInstance{{ID: 1001, Vnum: 27001, Count: 3, Slot: 5}}) {
		t.Fatalf("unexpected persisted inventory after anti-flag item-use attempt: %#v", account.Characters[1].Inventory)
	}
}

func TestNewGameSessionFactoryItemUsePacketRejectsEquipmentPosition(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Points[bootstrapPlayerPointValueIndex] = 700
	characters[1].Inventory = []inventory.ItemInstance{{ID: 1001, Vnum: 27001, Count: 3, Slot: 5}}
	characters[1].Equipment = []inventory.ItemInstance{}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}
	position, err := itemproto.EquipmentPosition(4)
	if err != nil {
		t.Fatalf("unexpected equipment position error: %v", err)
	}

	useOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: position})))
	if err != nil {
		t.Fatalf("unexpected packet item-use error for equipment position: %v", err)
	}
	if len(useOut) != 0 {
		t.Fatalf("expected packet item-use to fail closed for equipment position, got %d frames", len(useOut))
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if got := account.Characters[1].Points[bootstrapPlayerPointValueIndex]; got != 700 {
		t.Fatalf("expected persisted points[1] to stay unchanged after equipment-position item-use attempt, got %d", got)
	}
	if !reflect.DeepEqual(account.Characters[1].Inventory, []inventory.ItemInstance{{ID: 1001, Vnum: 27001, Count: 3, Slot: 5}}) {
		t.Fatalf("unexpected persisted inventory after equipment-position item-use attempt: %#v", account.Characters[1].Inventory)
	}
}

func TestNewGameSessionFactoryItemUseConsumesTheLastStackAndEmitsDelete(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Points[bootstrapPlayerPointValueIndex] = 700
	characters[1].Inventory = []inventory.ItemInstance{{ID: 1001, Vnum: 27001, Count: 1, Slot: 5}}
	characters[1].Equipment = []inventory.ItemInstance{}
	characters[1].Quickslots = []loginticket.Quickslot{{Position: 4, Type: quickslotproto.TypeItem, Slot: 5}}
	wantVID := characters[1].VID
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	useOut, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/use_item 5"})))
	if err != nil {
		t.Fatalf("unexpected item use error: %v", err)
	}
	if len(useOut) != 4 {
		t.Fatalf("expected point-change + item-del + quickslot-del + info frames for last-stack item use, got %d", len(useOut))
	}
	pointPacket, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, useOut[0]))
	if err != nil {
		t.Fatalf("decode point-change frame: %v", err)
	}
	if pointPacket.VID != wantVID || pointPacket.Type != bootstrapPlayerPointType || pointPacket.Amount != 50 || pointPacket.Value != 750 {
		t.Fatalf("unexpected point-change packet: %+v", pointPacket)
	}
	delPacket, err := itemproto.DecodeDel(decodeSingleFrame(t, useOut[1]))
	if err != nil {
		t.Fatalf("decode item-use del frame: %v", err)
	}
	if delPacket.Position.WindowType != itemproto.WindowInventory || delPacket.Position.Cell != 5 {
		t.Fatalf("unexpected item-use del packet: %+v", delPacket)
	}
	quickslotDelPacket, err := quickslotproto.DecodeDel(decodeSingleFrame(t, useOut[2]))
	if err != nil {
		t.Fatalf("decode item-use quickslot delete frame: %v", err)
	}
	if quickslotDelPacket.Position != 4 {
		t.Fatalf("unexpected item-use quickslot delete packet: %+v", quickslotDelPacket)
	}
	infoPacket, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, useOut[3]))
	if err != nil {
		t.Fatalf("decode item-use info frame: %v", err)
	}
	if infoPacket.Type != chatproto.ChatTypeInfo || infoPacket.VID != 0 || infoPacket.Message != "consume:27001:+50" {
		t.Fatalf("unexpected item-use info packet: %+v", infoPacket)
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if got := account.Characters[1].Points[bootstrapPlayerPointValueIndex]; got != 750 {
		t.Fatalf("expected persisted points[1] to be 750 after item use, got %d", got)
	}
	if len(account.Characters[1].Inventory) != 0 {
		t.Fatalf("expected persisted inventory to be empty after consuming the last stack, got %#v", account.Characters[1].Inventory)
	}
	if len(account.Characters[1].Quickslots) != 0 {
		t.Fatalf("expected persisted quickslots to delete removed item reference, got %#v", account.Characters[1].Quickslots)
	}
}

func TestNewGameSessionFactoryItemUsePacketConsumesLastStackAndDeletesOnlyItemQuickslots(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Points[bootstrapPlayerPointValueIndex] = 700
	characters[1].Inventory = []inventory.ItemInstance{{ID: 1001, Vnum: 27001, Count: 1, Slot: 5}}
	characters[1].Equipment = []inventory.ItemInstance{}
	characters[1].Quickslots = []loginticket.Quickslot{
		{Position: 1, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}
	flow := newStartedGameFlowWithItemStore(t, store, accounts, staticItemTemplateStore{snapshot: itemcatalog.Snapshot{Templates: []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Template Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{
			PointType:  bootstrapPlayerPointType,
			PointIndex: bootstrapPlayerPointValueIndex,
			PointDelta: 50,
			Message:    "consume:27001:+50",
		},
	}}}})

	useOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected packet item-use last-stack error: %v", err)
	}
	if len(useOut) != 6 {
		t.Fatalf("expected use echo, point-change, item-del, two quickslot-del frames, and info for packet last-stack item use, got %d", len(useOut))
	}
	if useEcho, err := itemproto.DecodeUse(decodeSingleFrame(t, useOut[0])); err != nil || useEcho.Position != itemproto.InventoryPosition(5) || useEcho.Vnum != 27001 {
		t.Fatalf("unexpected packet last-stack use echo: %+v err=%v", useEcho, err)
	}
	if _, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, useOut[1])); err != nil {
		t.Fatalf("decode packet last-stack point-change: %v", err)
	}
	del, err := itemproto.DecodeDel(decodeSingleFrame(t, useOut[2]))
	if err != nil {
		t.Fatalf("decode packet last-stack item del: %v", err)
	}
	if del.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("unexpected packet last-stack item del: %+v", del)
	}
	firstQuickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, useOut[3]))
	if err != nil {
		t.Fatalf("decode first packet last-stack quickslot del: %v", err)
	}
	secondQuickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, useOut[4]))
	if err != nil {
		t.Fatalf("decode second packet last-stack quickslot del: %v", err)
	}
	if firstQuickslotDel.Position != 1 || secondQuickslotDel.Position != 2 {
		t.Fatalf("unexpected packet last-stack quickslot deletes: %+v %+v", firstQuickslotDel, secondQuickslotDel)
	}
	info, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, useOut[5]))
	if err != nil {
		t.Fatalf("decode packet last-stack info: %v", err)
	}
	if info.Type != chatproto.ChatTypeInfo || info.VID != 0 || info.Message != "consume:27001:+50" {
		t.Fatalf("unexpected packet last-stack info: %+v", info)
	}

	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load account after packet last-stack item use: %v", err)
	}
	if got := account.Characters[1].Points[bootstrapPlayerPointValueIndex]; got != 750 {
		t.Fatalf("expected persisted points[1] to be 750 after packet last-stack item use, got %d", got)
	}
	if len(account.Characters[1].Inventory) != 0 {
		t.Fatalf("expected packet last-stack item use to clear inventory, got %#v", account.Characters[1].Inventory)
	}
	wantQuickslots := []loginticket.Quickslot{{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5}}
	if !reflect.DeepEqual(account.Characters[1].Quickslots, wantQuickslots) {
		t.Fatalf("unexpected persisted quickslots after packet last-stack item use: got %#v want %#v", account.Characters[1].Quickslots, wantQuickslots)
	}
}

func TestNewGameSessionFactoryItemUseOnlyExecutesThroughTalkingChat(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Points[bootstrapPlayerPointValueIndex] = 700
	characters[1].Inventory = []inventory.ItemInstance{{ID: 1001, Vnum: 27001, Count: 3, Slot: 5}}
	characters[1].Equipment = []inventory.ItemInstance{}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("seed account store: %v", err)
	}

	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	partyOut, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeParty, Message: "/use_item 5"})))
	if err != nil {
		t.Fatalf("unexpected party chat error: %v", err)
	}
	if len(partyOut) != 1 {
		t.Fatalf("expected /use_item over party chat to stay a normal party delivery, got %d frames", len(partyOut))
	}
	delivery, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, partyOut[0]))
	if err != nil {
		t.Fatalf("decode party chat delivery: %v", err)
	}
	if delivery.Type != chatproto.ChatTypeParty || !strings.HasSuffix(delivery.Message, "/use_item 5") {
		t.Fatalf("unexpected party chat delivery: %+v", delivery)
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if got := account.Characters[1].Points[bootstrapPlayerPointValueIndex]; got != 700 {
		t.Fatalf("expected persisted points[1] to stay unchanged after non-talking item-use attempt, got %d", got)
	}
	if !reflect.DeepEqual(account.Characters[1].Inventory, []inventory.ItemInstance{{ID: 1001, Vnum: 27001, Count: 3, Slot: 5}}) {
		t.Fatalf("unexpected persisted inventory after non-talking item-use attempt: %#v", account.Characters[1].Inventory)
	}
}

func TestNewGameSessionFactoryMovesTheSelectedCharacterInGame(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Characters: stubCharacters()}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}

	factory, err := newGameSessionFactory(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}

	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	moveOut, err := flow.HandleClientFrame(decodeSingleFrame(t, movep.EncodeMove(sampleMovePacket())))
	if err != nil {
		t.Fatalf("unexpected move error: %v", err)
	}
	if !ownerMoveAckWithSpeed(t, moveOut) {
		t.Fatalf("expected 1 move frame, got %d", len(moveOut))
	}
	ack, err := movep.DecodeMoveAck(decodeSingleFrame(t, moveOut[0]))
	if err != nil {
		t.Fatalf("decode move ack: %v", err)
	}
	if ack.VID != 0x01020305 || ack.Func != 1 || ack.Rot != 12 || ack.X != 12345 || ack.Y != 23456 || ack.Time != 0x01020304 || ack.Duration != 250 {
		t.Fatalf("unexpected move ack: %+v", ack)
	}
}

func TestNewGameSessionFactorySynchronizesTheSelectedCharacterInGame(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Characters: stubCharacters()}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}

	factory, err := newGameSessionFactory(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}

	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	syncOut, err := flow.HandleClientFrame(decodeSingleFrame(t, movep.EncodeSyncPosition(sampleSelectedSyncPositionPacket())))
	if err != nil {
		t.Fatalf("unexpected sync position error: %v", err)
	}
	assertOwnerSyncAckWithSpeed(t, syncOut)
	ack, err := movep.DecodeSyncPositionAck(decodeSingleFrame(t, syncOut[0]))
	if err != nil {
		t.Fatalf("decode sync position ack: %v", err)
	}
	if len(ack.Elements) != 1 {
		t.Fatalf("expected 1 sync ack element, got %d", len(ack.Elements))
	}
	if ack.Elements[0].VID != 0x01020305 || ack.Elements[0].X != 1400 || ack.Elements[0].Y != 2500 {
		t.Fatalf("unexpected sync position ack: %+v", ack.Elements[0])
	}
}

func TestNewGameSessionFactoryMovesTheCreatedCharacterInGame(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Characters: stubCharacters()}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}

	factory, err := newGameSessionFactory(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store)
	if err != nil {
		t.Fatalf("unexpected game session factory error: %v", err)
	}

	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	createRaw, err := worldproto.EncodeCharacterCreate(worldproto.CharacterCreatePacket{Index: 2, Name: "FreshSura", RaceNum: 2, Shape: 1})
	if err != nil {
		t.Fatalf("encode character create: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, createRaw)); err != nil {
		t.Fatalf("unexpected character create error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 2}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	moveOut, err := flow.HandleClientFrame(decodeSingleFrame(t, movep.EncodeMove(sampleMovePacket())))
	if err != nil {
		t.Fatalf("unexpected move error: %v", err)
	}
	if !ownerMoveAckWithSpeed(t, moveOut) {
		t.Fatalf("expected 1 move frame, got %d", len(moveOut))
	}
	ack, err := movep.DecodeMoveAck(decodeSingleFrame(t, moveOut[0]))
	if err != nil {
		t.Fatalf("decode move ack: %v", err)
	}
	if ack.VID != 0x01020306 || ack.Func != 1 || ack.Rot != 12 || ack.X != 12345 || ack.Y != 23456 || ack.Time != 0x01020304 || ack.Duration != 250 {
		t.Fatalf("unexpected move ack: %+v", ack)
	}
}

func TestUpdateSelectedCharacterPositionDoesNotMutateOnSaveFailure(t *testing.T) {
	characters := stubCharacters()
	original := characters[1]
	updated, selected, ok := updateSelectedCharacterPosition(&failingAccountStore{}, StubLogin, 2, characters, 1, 1400, 2500)
	if ok {
		t.Fatal("expected position update to fail when account store save fails")
	}
	if updated != nil {
		t.Fatalf("expected no updated character slice on failure, got %+v", updated)
	}
	if !reflect.DeepEqual(selected, loginticket.Character{}) {
		t.Fatalf("expected zero selected character on failure, got %+v", selected)
	}
	if characters[1].X != original.X || characters[1].Y != original.Y {
		t.Fatalf("expected original character position to stay (%d,%d), got (%d,%d)", original.X, original.Y, characters[1].X, characters[1].Y)
	}
}

func TestUpdateSelectedCharacterPositionReturnsPersistedCloneOnSuccess(t *testing.T) {
	store := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	updated, selected, ok := updateSelectedCharacterPosition(store, StubLogin, 2, characters, 1, 1400, 2500)
	if !ok {
		t.Fatal("expected position update to succeed")
	}
	if selected.VID != 0x01020305 || selected.X != 1400 || selected.Y != 2500 {
		t.Fatalf("unexpected updated selected character: %+v", selected)
	}
	if updated[1].X != 1400 || updated[1].Y != 2500 {
		t.Fatalf("expected updated clone position (1400,2500), got (%d,%d)", updated[1].X, updated[1].Y)
	}
	if characters[1].X != 1200 || characters[1].Y != 2100 {
		t.Fatalf("expected original slice to remain unchanged, got (%d,%d)", characters[1].X, characters[1].Y)
	}
	account, err := store.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if account.Characters[1].X != 1400 || account.Characters[1].Y != 2500 {
		t.Fatalf("expected persisted position (1400,2500), got (%d,%d)", account.Characters[1].X, account.Characters[1].Y)
	}
}

func TestUpdateSelectedCharacterLocationDoesNotMutateOnSaveFailure(t *testing.T) {
	characters := stubCharacters()
	original := characters[1]
	updated, selected, ok := updateSelectedCharacterLocation(&failingAccountStore{}, StubLogin, 2, characters, 1, 42, 1700, 2800)
	if ok {
		t.Fatal("expected location update to fail when account store save fails")
	}
	if updated != nil {
		t.Fatalf("expected no updated character slice on failure, got %+v", updated)
	}
	if !reflect.DeepEqual(selected, loginticket.Character{}) {
		t.Fatalf("expected zero selected character on failure, got %+v", selected)
	}
	if characters[1].MapIndex != original.MapIndex || characters[1].X != original.X || characters[1].Y != original.Y {
		t.Fatalf("expected original character location to stay map=%d x=%d y=%d, got map=%d x=%d y=%d", original.MapIndex, original.X, original.Y, characters[1].MapIndex, characters[1].X, characters[1].Y)
	}
}

func TestUpdateSelectedCharacterLocationReturnsPersistedCloneOnSuccess(t *testing.T) {
	store := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	updated, selected, ok := updateSelectedCharacterLocation(store, StubLogin, 2, characters, 1, 42, 1700, 2800)
	if !ok {
		t.Fatal("expected location update to succeed")
	}
	if selected.VID != 0x01020305 || selected.MapIndex != 42 || selected.X != 1700 || selected.Y != 2800 {
		t.Fatalf("unexpected updated selected character: %+v", selected)
	}
	if updated[1].MapIndex != 42 || updated[1].X != 1700 || updated[1].Y != 2800 {
		t.Fatalf("expected updated clone location map=42 x=1700 y=2800, got map=%d x=%d y=%d", updated[1].MapIndex, updated[1].X, updated[1].Y)
	}
	if characters[1].MapIndex != bootstrapMapIndex || characters[1].X != 1200 || characters[1].Y != 2100 {
		t.Fatalf("expected original slice to remain unchanged, got map=%d x=%d y=%d", characters[1].MapIndex, characters[1].X, characters[1].Y)
	}
	account, err := store.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if account.Characters[1].MapIndex != 42 || account.Characters[1].X != 1700 || account.Characters[1].Y != 2800 {
		t.Fatalf("expected persisted location map=42 x=1700 y=2800, got map=%d x=%d y=%d", account.Characters[1].MapIndex, account.Characters[1].X, account.Characters[1].Y)
	}
}

func TestNewGameSessionFactoryRejectsInvalidPublicAddr(t *testing.T) {
	_, err := NewGameSessionFactory(config.Service{LegacyAddr: ":13000", PublicAddr: "not-an-ip"})
	if !errors.Is(err, ErrInvalidPublicAddr) {
		t.Fatalf("expected ErrInvalidPublicAddr, got %v", err)
	}
}

func TestNewGameRuntimeUsesConfiguredRadiusVisibilityPolicy(t *testing.T) {
	runtime, err := newGameRuntimeWithAccountStore(config.Service{
		LegacyAddr:           ":13000",
		PublicAddr:           "127.0.0.1",
		VisibilityMode:       "radius",
		VisibilityRadius:     450,
		VisibilitySectorSize: 225,
	}, loginticket.NewFileStore(t.TempDir()), nil)
	if err != nil {
		t.Fatalf("expected configured runtime creation to succeed, got %v", err)
	}
	policy, ok := runtime.sharedWorld.topology.VisibilityPolicy().(worldruntime.RadiusVisibilityPolicy)
	if !ok {
		t.Fatalf("expected radius visibility policy, got %T", runtime.sharedWorld.topology.VisibilityPolicy())
	}
	if policy.Radius != 450 || policy.SectorSize != 225 {
		t.Fatalf("unexpected radius visibility policy config: %+v", policy)
	}
	if snapshot := runtime.RuntimeConfigSnapshot(); snapshot.VisibilityMode != "radius" || snapshot.VisibilityRadius != 450 || snapshot.VisibilitySectorSize != 225 || snapshot.LocalChannelID != 1 {
		t.Fatalf("unexpected runtime config snapshot: %+v", snapshot)
	}
}

func TestNewGameRuntimeUpdateStaticActorRejectsInvalidSeed(t *testing.T) {
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	guard, ok := runtime.RegisterStaticActor("VillageGuard", 42, 1700, 2800, 20300)
	if !ok {
		t.Fatal("expected guard registration to succeed")
	}
	if _, ok := runtime.UpdateStaticActor(guard.EntityID, "", 42, 1700, 2800, 20300); ok {
		t.Fatal("expected blank-name static actor update to fail")
	}
	if _, ok := runtime.UpdateStaticActor(guard.EntityID, "VillageGuard", 0, 1700, 2800, 20300); ok {
		t.Fatal("expected zero-map static actor update to fail")
	}
	if _, ok := runtime.UpdateStaticActor(guard.EntityID, "VillageGuard", 42, 1700, 2800, 0); ok {
		t.Fatal("expected zero-race static actor update to fail")
	}
}

func TestNewGameRuntimeExportsSpawnGroupsInContentBundle(t *testing.T) {
	staticActorStore := staticstore.NewFileStore(t.TempDir() + "/static-actors.json")
	interactionStore := interactionstore.NewFileStore(t.TempDir() + "/interaction-definitions.json")
	runtime, err := newGameRuntimeWithStoresAndTransferTriggers(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(t.TempDir()),
		nil,
		staticActorStore,
		interactionStore,
		nil,
	)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	if _, ok := runtime.registerStaticActorWithInteractionCombatProfileAndSpawnGroupRef("Practice Wolf", 3, 1200, 2200, 101, "", "", worldruntime.StaticActorCombatProfilePracticeMob, "spawn.wolf_1"); !ok {
		t.Fatal("expected spawn-backed static actor registration to succeed")
	}

	bundle, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("unexpected content bundle export error: %v", err)
	}
	if len(bundle.StaticActors) != 0 {
		t.Fatalf("expected spawn-backed actors to be exported as spawn groups, got static actors %+v", bundle.StaticActors)
	}
	if len(bundle.SpawnGroups) != 1 {
		t.Fatalf("expected one exported spawn group, got %+v", bundle.SpawnGroups)
	}
	spawnGroup := bundle.SpawnGroups[0]
	if spawnGroup.Ref != "spawn.wolf_1" || spawnGroup.Name != "Practice Wolf" || spawnGroup.MapIndex != 3 || spawnGroup.X != 1200 || spawnGroup.Y != 2200 || spawnGroup.RaceNum != 101 || spawnGroup.CombatProfile != worldruntime.StaticActorCombatProfilePracticeMob {
		t.Fatalf("unexpected exported spawn group: %+v", spawnGroup)
	}
}

func TestNewGameSessionFactoryRejectsUnknownVisibilityMode(t *testing.T) {
	_, err := NewGameSessionFactory(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", VisibilityMode: "cones"})
	if !errors.Is(err, ErrInvalidVisibilityMode) {
		t.Fatalf("expected ErrInvalidVisibilityMode, got %v", err)
	}
}

func TestNewGameSessionFactoryRejectsInvalidRadiusVisibilityConfig(t *testing.T) {
	_, err := NewGameSessionFactory(config.Service{
		LegacyAddr:           ":13000",
		PublicAddr:           "127.0.0.1",
		VisibilityMode:       "radius",
		VisibilityRadius:     0,
		VisibilitySectorSize: 225,
	})
	if !errors.Is(err, ErrInvalidVisibilityRadius) {
		t.Fatalf("expected ErrInvalidVisibilityRadius, got %v", err)
	}

	_, err = NewGameSessionFactory(config.Service{
		LegacyAddr:           ":13000",
		PublicAddr:           "127.0.0.1",
		VisibilityMode:       "radius",
		VisibilityRadius:     450,
		VisibilitySectorSize: 0,
	})
	if !errors.Is(err, ErrInvalidVisibilitySectorSize) {
		t.Fatalf("expected ErrInvalidVisibilitySectorSize, got %v", err)
	}
}

func TestSelectedCharacterSnapshotUpdateCarriesLiveRuntimeItemStateIntoPersistedSlice(t *testing.T) {
	characters := stubCharacters()
	characters[1].Gold = 125000
	characters[1].Inventory = []inventory.ItemInstance{
		{ID: 11, Vnum: 27001, Count: 3, Slot: 5},
		{ID: 12, Vnum: 1120, Count: 1, Slot: 8},
	}
	characters[1].Equipment = []inventory.ItemInstance{
		{ID: 21, Vnum: 19, Count: 1, Slot: 0, Equipped: true, EquipSlot: inventory.EquipmentSlotWeapon},
	}
	original := characters[1]
	runtime := player.NewRuntime(characters[1], player.SessionLink{Login: StubLogin, CharacterIndex: 1})
	if _, ok := runtime.MoveInventoryItem(5, 6); !ok {
		t.Fatal("expected inventory move to succeed")
	}
	if _, ok := runtime.EquipItem(8, inventory.EquipmentSlotBody); !ok {
		t.Fatal("expected equip to succeed")
	}
	runtime.SetLiveGold(88000)
	live := runtime.LiveCharacter()
	live.MapIndex = 42
	live.X = 1700
	live.Y = 2800

	updated, ok := selectedCharacterSnapshotUpdate(characters, 1, live)
	if !ok {
		t.Fatal("expected selected snapshot update to succeed")
	}
	if !reflect.DeepEqual(updated[1], live) {
		t.Fatalf("expected full live runtime snapshot to be persisted, got %#v want %#v", updated[1], live)
	}
	if !reflect.DeepEqual(characters[1], original) {
		t.Fatalf("expected original character slice to stay unchanged, got %#v want %#v", characters[1], original)
	}
}

func TestSelectedCharacterSnapshotUpdateRejectsInvalidSelection(t *testing.T) {
	characters := stubCharacters()
	updated, ok := selectedCharacterSnapshotUpdate(characters, 9, loginticket.Character{ID: 99})
	if ok {
		t.Fatal("expected invalid selected index to fail")
	}
	if updated != nil {
		t.Fatalf("expected no updated slice on failure, got %#v", updated)
	}
}

func TestSelectedCharacterSnapshotUpdateRejectsIdentityMismatch(t *testing.T) {
	characters := stubCharacters()
	updatedCharacter := characters[1]
	updatedCharacter.ID = 99

	updated, ok := selectedCharacterSnapshotUpdate(characters, 1, updatedCharacter)
	if ok {
		t.Fatal("expected selected snapshot update to reject mismatched identity")
	}
	if updated != nil {
		t.Fatalf("expected no updated slice on mismatch, got %#v", updated)
	}
}

func TestSelectedCharacterSnapshotUpdateClonesUpdatedItemState(t *testing.T) {
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{{ID: 11, Vnum: 27001, Count: 3, Slot: 5}}
	characters[1].Equipment = []inventory.ItemInstance{{ID: 21, Vnum: 19, Count: 1, Slot: 0, Equipped: true, EquipSlot: inventory.EquipmentSlotWeapon}}
	updatedCharacter := characters[1]
	updatedCharacter.X = 1700
	updatedCharacter.Y = 2800

	updated, ok := selectedCharacterSnapshotUpdate(characters, 1, updatedCharacter)
	if !ok {
		t.Fatal("expected selected snapshot update to succeed")
	}
	updatedCharacter.Inventory[0].Count = 99
	updatedCharacter.Equipment[0].Vnum = 9999

	if got := updated[1].Inventory[0].Count; got != 3 {
		t.Fatalf("expected persisted inventory clone to stay unchanged, got %d", got)
	}
	if got := updated[1].Equipment[0].Vnum; got != 19 {
		t.Fatalf("expected persisted equipment clone to stay unchanged, got %d", got)
	}
}

func TestSelectedCharacterSnapshotUpdateCarriesMerchantPurchaseStateIntoPersistedSlice(t *testing.T) {
	characters := stubCharacters()
	characters[1].Gold = 125
	characters[1].Inventory = []inventory.ItemInstance{}
	characters[1].Equipment = []inventory.ItemInstance{}
	updatedCharacter := characters[1]
	updatedCharacter.Gold = 75
	updatedCharacter.Inventory = []inventory.ItemInstance{{ID: 41, Vnum: 27001, Count: 1, Slot: 0}}

	updated, ok := selectedCharacterSnapshotUpdate(characters, 1, updatedCharacter)
	if !ok {
		t.Fatal("expected selected snapshot update to carry merchant purchase state")
	}
	if got := updated[1].Gold; got != 75 {
		t.Fatalf("expected persisted gold 75 after merchant purchase state update, got %d", got)
	}
	if !reflect.DeepEqual(updated[1].Inventory, []inventory.ItemInstance{{ID: 41, Vnum: 27001, Count: 1, Slot: 0}}) {
		t.Fatalf("unexpected persisted inventory after merchant purchase state update: %#v", updated[1].Inventory)
	}
	if got := characters[1].Gold; got != 125 {
		t.Fatalf("expected original character gold to stay unchanged, got %d", got)
	}
	if len(characters[1].Inventory) != 0 {
		t.Fatalf("expected original character inventory to stay empty, got %#v", characters[1].Inventory)
	}
}

func TestNewGameRuntimeExposesSelectedCharacterItemStateSnapshotsAfterSelect(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Gold = 88000
	characters[1].Inventory = []inventory.ItemInstance{
		{ID: 11, Vnum: 27001, Count: 3, Slot: 5},
		{ID: 12, Vnum: 1120, Count: 1, Slot: 8},
	}
	characters[1].Equipment = []inventory.ItemInstance{
		{ID: 21, Vnum: 19, Count: 1, Slot: 0, Equipped: true, EquipSlot: inventory.EquipmentSlotWeapon},
	}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	flow := runtime.SessionFactory()()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}

	inventorySnapshot, ok := runtime.InventorySnapshot("MkmkSura")
	if !ok {
		t.Fatal("expected inventory snapshot to be available after select")
	}
	if inventorySnapshot.Name != "MkmkSura" || len(inventorySnapshot.Inventory) != 2 {
		t.Fatalf("unexpected inventory snapshot: %+v", inventorySnapshot)
	}
	if inventorySnapshot.Inventory[0].ID != 11 || inventorySnapshot.Inventory[0].Slot != 5 || inventorySnapshot.Inventory[1].Slot != 8 {
		t.Fatalf("unexpected inventory items: %+v", inventorySnapshot.Inventory)
	}

	equipmentSnapshot, ok := runtime.EquipmentSnapshot("MkmkSura")
	if !ok {
		t.Fatal("expected equipment snapshot to be available after select")
	}
	if equipmentSnapshot.Name != "MkmkSura" || len(equipmentSnapshot.Equipment) != 1 {
		t.Fatalf("unexpected equipment snapshot: %+v", equipmentSnapshot)
	}
	if equipmentSnapshot.Equipment[0].ID != 21 || equipmentSnapshot.Equipment[0].EquipSlot != inventory.EquipmentSlotWeapon.String() {
		t.Fatalf("unexpected equipment items: %+v", equipmentSnapshot.Equipment)
	}

	currencySnapshot, ok := runtime.CurrencySnapshot("MkmkSura")
	if !ok {
		t.Fatal("expected currency snapshot to be available after select")
	}
	if currencySnapshot.Name != "MkmkSura" || currencySnapshot.Gold != 88000 {
		t.Fatalf("unexpected currency snapshot: %+v", currencySnapshot)
	}
	if _, ok := runtime.InventorySnapshot("Unknown"); ok {
		t.Fatal("expected unknown character inventory snapshot lookup to fail")
	}
}

func TestNewGameSessionFactoryItemMovePartialMergeKeepsSourceQuickslotStable(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{
		{ID: 11, Vnum: 27001, Count: 5, Slot: 5},
		{ID: 12, Vnum: 27001, Count: 198, Slot: 8},
	}
	characters[1].Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("save account: %v", err)
	}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}

	flow := newStartedGameFlow(t, store, accounts)
	moveOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: itemproto.InventoryPosition(8),
		Count:       2,
	})))
	if err != nil {
		t.Fatalf("unexpected item move error: %v", err)
	}
	if len(moveOut) != 2 {
		t.Fatalf("expected source and destination ITEM_UPDATE frames without quickslot mutation, got %d frames", len(moveOut))
	}
	sourceUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, moveOut[0]))
	if err != nil {
		t.Fatalf("decode source update: %v", err)
	}
	if sourceUpdate.Position != itemproto.InventoryPosition(5) || sourceUpdate.Count != 3 {
		t.Fatalf("expected source slot 5 count 3 update, got %+v", sourceUpdate)
	}
	destinationUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, moveOut[1]))
	if err != nil {
		t.Fatalf("decode destination update: %v", err)
	}
	if destinationUpdate.Position != itemproto.InventoryPosition(8) || destinationUpdate.Count != 200 {
		t.Fatalf("expected destination slot 8 count 200 update, got %+v", destinationUpdate)
	}

	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if got := account.Characters[1].Quickslots; !reflect.DeepEqual(got, characters[1].Quickslots) {
		t.Fatalf("partial merge should keep source quickslot stable, got %#v", got)
	}
	if !reflect.DeepEqual(account.Characters[1].Inventory, []inventory.ItemInstance{
		{ID: 11, Vnum: 27001, Count: 3, Slot: 5},
		{ID: 12, Vnum: 27001, Count: 200, Slot: 8},
	}) {
		t.Fatalf("unexpected persisted inventory after partial counted merge: %#v", account.Characters[1].Inventory)
	}
}

func TestNewGameSessionFactoryItemUseToItemRejectsLockedSourceOrTargetWithoutMutation(t *testing.T) {
	cases := []struct {
		name      string
		inventory []inventory.ItemInstance
	}{
		{
			name: "locked source",
			inventory: []inventory.ItemInstance{
				{ID: 11, Vnum: 27001, Count: 3, Slot: 5, Locked: true},
				{ID: 12, Vnum: 27001, Count: 2, Slot: 8},
			},
		},
		{
			name: "locked target",
			inventory: []inventory.ItemInstance{
				{ID: 11, Vnum: 27001, Count: 3, Slot: 5},
				{ID: 12, Vnum: 27001, Count: 2, Slot: 8, Locked: true},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			characters := stubCharacters()
			characters[1].Inventory = append([]inventory.ItemInstance(nil), tc.inventory...)
			characters[1].Quickslots = []loginticket.Quickslot{
				{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
				{Position: 3, Type: quickslotproto.TypeItem, Slot: 8},
			}
			if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
				t.Fatalf("save account: %v", err)
			}
			if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
				t.Fatalf("issue login ticket: %v", err)
			}
			flow := newStartedGameFlow(t, store, accounts)

			mergeOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{
				Source: itemproto.InventoryPosition(5),
				Target: itemproto.InventoryPosition(8),
			})))
			if err != nil {
				t.Fatalf("unexpected locked %s use-to-item error: %v", tc.name, err)
			}
			if len(mergeOut) != 0 {
				t.Fatalf("expected locked %s use-to-item to fail closed with no frames, got %d", tc.name, len(mergeOut))
			}
			account, err := accounts.Load(StubLogin)
			if err != nil {
				t.Fatalf("load persisted account: %v", err)
			}
			if !reflect.DeepEqual(account.Characters[1].Inventory, characters[1].Inventory) {
				t.Fatalf("unexpected persisted inventory after locked %s use-to-item attempt: %#v", tc.name, account.Characters[1].Inventory)
			}
			if !reflect.DeepEqual(account.Characters[1].Quickslots, characters[1].Quickslots) {
				t.Fatalf("unexpected persisted quickslots after locked %s use-to-item attempt: %#v", tc.name, account.Characters[1].Quickslots)
			}
		})
	}
}

func TestNewGameSessionFactoryItemUseToItemRejectsNonStackableTemplateWithoutMutation(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{
		{ID: 11, Vnum: 27001, Count: 1, Slot: 5},
		{ID: 12, Vnum: 27001, Count: 1, Slot: 8},
	}
	characters[1].Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeItem, Slot: 8},
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("save account: %v", err)
	}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	itemTemplates := staticItemTemplateStore{snapshot: itemcatalog.Snapshot{Templates: []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Non-Stackable Potion-Like Item",
		Stackable: false,
		MaxCount:  1,
	}}}}
	flow := newStartedGameFlowWithItemStore(t, store, accounts, itemTemplates)

	mergeOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{
		Source: itemproto.InventoryPosition(5),
		Target: itemproto.InventoryPosition(8),
	})))
	if err != nil {
		t.Fatalf("unexpected non-stackable use-to-item error: %v", err)
	}
	if len(mergeOut) != 0 {
		t.Fatalf("expected non-stackable use-to-item to fail closed with no frames, got %d", len(mergeOut))
	}
	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[1].Inventory, characters[1].Inventory) {
		t.Fatalf("unexpected persisted inventory after non-stackable use-to-item attempt: %#v", account.Characters[1].Inventory)
	}
	if !reflect.DeepEqual(account.Characters[1].Quickslots, characters[1].Quickslots) {
		t.Fatalf("unexpected persisted quickslots after non-stackable use-to-item attempt: %#v", account.Characters[1].Quickslots)
	}
}

func TestNewGameSessionFactoryItemUseToItemRejectsSelectedCharacterRestrictionsWithoutMutation(t *testing.T) {
	cases := []struct {
		name     string
		mutate   func(*loginticket.Character)
		template itemcatalog.Template
	}{
		{
			name: "authored sex anti-flag",
			template: itemcatalog.Template{
				Vnum:       27001,
				Name:       "Female-Restricted Potion Stack",
				Stackable:  true,
				MaxCount:   200,
				AntiFemale: true,
			},
		},
		{
			name: "authored min level",
			template: itemcatalog.Template{
				Vnum:      27001,
				Name:      "Veteran Potion Stack",
				Stackable: true,
				MaxCount:  200,
				MinLevel:  30,
			},
		},
		{
			name: "bootstrap hp floor",
			mutate: func(character *loginticket.Character) {
				character.Points[1] = 0
			},
			template: itemcatalog.Template{
				Vnum:      27001,
				Name:      "Living-Only Potion Stack",
				Stackable: true,
				MaxCount:  200,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			characters := stubCharacters()
			characters[1].Inventory = []inventory.ItemInstance{
				{ID: 11, Vnum: 27001, Count: 3, Slot: 5},
				{ID: 12, Vnum: 27001, Count: 2, Slot: 8},
			}
			characters[1].Quickslots = []loginticket.Quickslot{
				{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
				{Position: 3, Type: quickslotproto.TypeItem, Slot: 8},
			}
			if tc.mutate != nil {
				tc.mutate(&characters[1])
			}
			if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
				t.Fatalf("save account: %v", err)
			}
			if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
				t.Fatalf("issue login ticket: %v", err)
			}
			itemTemplates := staticItemTemplateStore{snapshot: itemcatalog.Snapshot{Templates: []itemcatalog.Template{tc.template}}}
			flow := newStartedGameFlowWithItemStore(t, store, accounts, itemTemplates)

			mergeOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{
				Source: itemproto.InventoryPosition(5),
				Target: itemproto.InventoryPosition(8),
			})))
			if err != nil {
				t.Fatalf("unexpected %s item use-to-item error: %v", tc.name, err)
			}
			if len(mergeOut) != 0 {
				t.Fatalf("expected %s use-to-item to fail closed with no frames, got %d", tc.name, len(mergeOut))
			}
			account, err := accounts.Load(StubLogin)
			if err != nil {
				t.Fatalf("load persisted account: %v", err)
			}
			if !reflect.DeepEqual(account.Characters[1].Inventory, characters[1].Inventory) {
				t.Fatalf("unexpected persisted inventory after %s use-to-item attempt: %#v", tc.name, account.Characters[1].Inventory)
			}
			if !reflect.DeepEqual(account.Characters[1].Quickslots, characters[1].Quickslots) {
				t.Fatalf("unexpected persisted quickslots after %s use-to-item attempt: %#v", tc.name, account.Characters[1].Quickslots)
			}
		})
	}
}

func TestNewGameSessionFactoryItemUseToItemFullMergeDeletesSourceQuickslotAndPersists(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{
		{ID: 11, Vnum: 27001, Count: 3, Slot: 5},
		{ID: 12, Vnum: 27001, Count: 2, Slot: 8},
	}
	characters[1].Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeItem, Slot: 8},
		{Position: 4, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: cloneCharacters(characters)}); err != nil {
		t.Fatalf("save account: %v", err)
	}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}

	flow := newStartedGameFlow(t, store, accounts)
	mergeOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{
		Source: itemproto.InventoryPosition(5),
		Target: itemproto.InventoryPosition(8),
	})))
	if err != nil {
		t.Fatalf("unexpected item use-to-item error: %v", err)
	}
	if len(mergeOut) != 3 {
		t.Fatalf("expected source delete, target update, and source quickslot delete, got %d frames", len(mergeOut))
	}
	sourceDel, err := itemproto.DecodeDel(decodeSingleFrame(t, mergeOut[0]))
	if err != nil {
		t.Fatalf("decode source delete: %v", err)
	}
	if sourceDel.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("expected source slot 5 delete, got %+v", sourceDel.Position)
	}
	targetUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, mergeOut[1]))
	if err != nil {
		t.Fatalf("decode target update: %v", err)
	}
	if targetUpdate.Position != itemproto.InventoryPosition(8) || targetUpdate.Count != 5 {
		t.Fatalf("expected target slot 8 count 5 update, got %+v", targetUpdate)
	}
	quickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, mergeOut[2]))
	if err != nil {
		t.Fatalf("decode source quickslot delete: %v", err)
	}
	if quickslotDel.Position != 2 {
		t.Fatalf("expected source item quickslot position 2 delete, got %+v", quickslotDel)
	}

	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[1].Inventory, []inventory.ItemInstance{{ID: 12, Vnum: 27001, Count: 5, Slot: 8}}) {
		t.Fatalf("unexpected persisted inventory after use-to-item full merge: %#v", account.Characters[1].Inventory)
	}
	if !reflect.DeepEqual(account.Characters[1].Quickslots, []loginticket.Quickslot{
		{Position: 3, Type: quickslotproto.TypeItem, Slot: 8},
		{Position: 4, Type: quickslotproto.TypeSkill, Slot: 5},
	}) {
		t.Fatalf("unexpected persisted quickslots after use-to-item full merge: %#v", account.Characters[1].Quickslots)
	}
}

func TestNewGameSessionFactoryItemMoveExactCountMergesFullStackIntoCompatibleDestination(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accountDir := t.TempDir()
	accounts := accountstore.NewFileStore(accountDir)
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{
		{ID: 11, Vnum: 27001, Count: 3, Slot: 5},
		{ID: 12, Vnum: 27001, Count: 2, Slot: 8},
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("save account: %v", err)
	}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	flow := runtime.SessionFactory()()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, frame.Encode(worldproto.HeaderEnterGame, nil))); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	moveRaw := itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: itemproto.InventoryPosition(8),
		Count:       3,
	})
	moveOut, err := flow.HandleClientFrame(decodeSingleFrame(t, moveRaw))
	if err != nil {
		t.Fatalf("unexpected item move error: %v", err)
	}
	if len(moveOut) != 2 {
		t.Fatalf("expected source delete plus destination update, got %d frames", len(moveOut))
	}
	del, err := itemproto.DecodeDel(decodeSingleFrame(t, moveOut[0]))
	if err != nil {
		t.Fatalf("decode source delete: %v", err)
	}
	if del.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("expected source slot 5 delete, got %+v", del.Position)
	}
	update, err := itemproto.DecodeUpdate(decodeSingleFrame(t, moveOut[1]))
	if err != nil {
		t.Fatalf("decode destination update: %v", err)
	}
	if update.Position != itemproto.InventoryPosition(8) || update.Count != 5 {
		t.Fatalf("expected destination slot 8 count 5 update, got %+v", update)
	}

	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[1].Inventory, []inventory.ItemInstance{{ID: 12, Vnum: 27001, Count: 5, Slot: 8}}) {
		t.Fatalf("unexpected persisted inventory after exact counted merge: %#v", account.Characters[1].Inventory)
	}
}

func TestNewGameSessionFactoryItemMoveExactCountSwapsIncompatibleFullStackDestination(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accountDir := t.TempDir()
	accounts := accountstore.NewFileStore(accountDir)
	characters := stubCharacters()
	characters[1].Inventory = []inventory.ItemInstance{
		{ID: 11, Vnum: 27001, Count: 3, Slot: 5},
		{ID: 12, Vnum: 1120, Count: 1, Slot: 8},
	}
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("save account: %v", err)
	}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	flow := runtime.SessionFactory()()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, frame.Encode(worldproto.HeaderEnterGame, nil))); err != nil {
		t.Fatalf("unexpected entergame error: %v", err)
	}

	moveRaw := itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: itemproto.InventoryPosition(8),
		Count:       3,
	})
	moveOut, err := flow.HandleClientFrame(decodeSingleFrame(t, moveRaw))
	if err != nil {
		t.Fatalf("unexpected item move error: %v", err)
	}
	if len(moveOut) != 2 {
		t.Fatalf("expected source and destination item set frames for incompatible full-stack swap, got %d frames", len(moveOut))
	}
	sourceSet, err := itemproto.DecodeSet(decodeSingleFrame(t, moveOut[0]))
	if err != nil {
		t.Fatalf("decode source set: %v", err)
	}
	if sourceSet.Position != itemproto.InventoryPosition(5) || sourceSet.Vnum != 1120 || sourceSet.Count != 1 {
		t.Fatalf("expected destination item to move into source slot, got %+v", sourceSet)
	}
	destinationSet, err := itemproto.DecodeSet(decodeSingleFrame(t, moveOut[1]))
	if err != nil {
		t.Fatalf("decode destination set: %v", err)
	}
	if destinationSet.Position != itemproto.InventoryPosition(8) || destinationSet.Vnum != 27001 || destinationSet.Count != 3 {
		t.Fatalf("expected source stack to move into destination slot, got %+v", destinationSet)
	}

	account, err := accounts.Load(StubLogin)
	if err != nil {
		t.Fatalf("load persisted account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[1].Inventory, []inventory.ItemInstance{
		{ID: 12, Vnum: 1120, Count: 1, Slot: 5},
		{ID: 11, Vnum: 27001, Count: 3, Slot: 8},
	}) {
		t.Fatalf("unexpected persisted inventory after exact counted incompatible full-stack swap: %#v", account.Characters[1].Inventory)
	}
}

func TestNewGameRuntimeClearsSelectedCharacterItemStateSnapshotsOnClose(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	characters := stubCharacters()
	characters[1].Gold = 88000
	characters[1].Inventory = []inventory.ItemInstance{{ID: 11, Vnum: 27001, Count: 3, Slot: 5}}
	characters[1].Equipment = []inventory.ItemInstance{{ID: 21, Vnum: 19, Count: 1, Slot: 0, Equipped: true, EquipSlot: inventory.EquipmentSlotWeapon}}
	if err := store.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: 0x01020304, Empire: 2, Characters: characters}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	flow := runtime.SessionFactory()()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: 0x01020304})
	if err != nil {
		t.Fatalf("unexpected login2 encode error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 1}))); err != nil {
		t.Fatalf("unexpected character select error: %v", err)
	}
	if _, ok := runtime.InventorySnapshot("MkmkSura"); !ok {
		t.Fatal("expected inventory snapshot to exist before close")
	}
	closer, ok := flow.(interface{ Close() error })
	if !ok {
		t.Fatal("expected session flow to expose Close")
	}
	if err := closer.Close(); err != nil {
		t.Fatalf("close session flow: %v", err)
	}
	if _, ok := runtime.InventorySnapshot("MkmkSura"); ok {
		t.Fatal("expected inventory snapshot to be removed after close")
	}
	if _, ok := runtime.EquipmentSnapshot("MkmkSura"); ok {
		t.Fatal("expected equipment snapshot to be removed after close")
	}
	if _, ok := runtime.CurrencySnapshot("MkmkSura"); ok {
		t.Fatal("expected currency snapshot to be removed after close")
	}
}

type failingAccountStore struct{}

func (f *failingAccountStore) Load(string) (accountstore.Account, error) {
	return accountstore.Account{}, accountstore.ErrAccountNotFound
}

func (f *failingAccountStore) Save(accountstore.Account) error {
	return errors.New("save failed")
}

type preloadedFailingAccountStore struct {
	accounts map[string]accountstore.Account
}

func newPreloadedFailingAccountStore(accounts ...accountstore.Account) *preloadedFailingAccountStore {
	cloned := make(map[string]accountstore.Account, len(accounts))
	for _, account := range accounts {
		copyAccount := account
		copyAccount.Characters = cloneCharacters(account.Characters)
		cloned[account.Login] = copyAccount
	}
	return &preloadedFailingAccountStore{accounts: cloned}
}

func (f *preloadedFailingAccountStore) Load(login string) (accountstore.Account, error) {
	account, ok := f.accounts[login]
	if !ok {
		return accountstore.Account{}, accountstore.ErrAccountNotFound
	}
	account.Characters = cloneCharacters(account.Characters)
	return account, nil
}

func (f *preloadedFailingAccountStore) Save(accountstore.Account) error {
	return errors.New("save failed")
}

// deferredFailingAccountStore allows the first failAfterSuccessfulSaves writes to
// succeed (so enterGame / prior mutations can complete), then fails closed.
type deferredFailingAccountStore struct {
	accounts                 map[string]accountstore.Account
	failAfterSuccessfulSaves int
	successfulSaves          int
}

func newDeferredFailingAccountStore(failAfterSuccessfulSaves int, accounts ...accountstore.Account) *deferredFailingAccountStore {
	cloned := make(map[string]accountstore.Account, len(accounts))
	for _, account := range accounts {
		copyAccount := account
		copyAccount.Characters = cloneCharacters(account.Characters)
		cloned[account.Login] = copyAccount
	}
	return &deferredFailingAccountStore{
		accounts:                 cloned,
		failAfterSuccessfulSaves: failAfterSuccessfulSaves,
	}
}

func (s *deferredFailingAccountStore) Load(login string) (accountstore.Account, error) {
	account, ok := s.accounts[login]
	if !ok {
		return accountstore.Account{}, accountstore.ErrAccountNotFound
	}
	account.Characters = cloneCharacters(account.Characters)
	return account, nil
}

func (s *deferredFailingAccountStore) Save(account accountstore.Account) error {
	if s.successfulSaves >= s.failAfterSuccessfulSaves {
		return errors.New("account save failed")
	}
	s.successfulSaves++
	s.accounts[account.Login] = accountstore.Account{
		Login:      account.Login,
		Empire:     account.Empire,
		Characters: cloneCharacters(account.Characters),
	}
	return nil
}

func sampleMovePacket() movep.MovePacket {
	return movep.MovePacket{Func: 1, Arg: 0, Rot: 12, X: 12345, Y: 23456, Time: 0x01020304}
}

func sampleSelectedSyncPositionPacket() movep.SyncPositionPacket {
	return movep.SyncPositionPacket{Elements: []movep.SyncPositionElement{{VID: 0x01020305, X: 1400, Y: 2500}}}
}

func legacyFakeStubCharacters() []loginticket.Character {
	characters := stubCharacters()
	if len(characters) > 0 {
		characters[0].X = 1000
		characters[0].Y = 2000
	}
	return characters
}

func TestItemUseToItemQuickslotSyncDeletesConsumedSourceSlot(t *testing.T) {
	persisted := loginticket.Character{
		ID:        0x01030102,
		VID:       0x02040102,
		Name:      "PeerTwo",
		Inventory: []inventory.ItemInstance{{ID: 11, Vnum: 27001, Count: 3, Slot: 5}, {ID: 12, Vnum: 27001, Count: 7, Slot: 6}},
		Quickslots: []loginticket.Quickslot{
			{Position: 3, Type: quickslotproto.TypeItem, Slot: 5},
			{Position: 4, Type: quickslotproto.TypeItem, Slot: 6},
			{Position: 5, Type: quickslotproto.TypeSkill, Slot: 5},
		},
	}
	selectedPlayer := player.NewRuntime(persisted, player.SessionLink{Login: "peer-two", CharacterIndex: 1})
	mergeResult := inventory.MoveResult{
		Changed:    true,
		From:       5,
		To:         6,
		ToOccupied: true,
		ToItem:     inventory.ItemInstance{ID: 12, Vnum: 27001, Count: 10, Slot: 6},
	}

	frames, ok := itemUseToItemQuickslotSyncFrames(selectedPlayer, mergeResult)
	if !ok {
		t.Fatal("expected use-to-item quickslot sync to succeed")
	}
	if len(frames) != 1 {
		t.Fatalf("expected one quickslot delete for consumed source stack, got %d", len(frames))
	}
	deleted, err := quickslotproto.DecodeDel(decodeSingleFrame(t, frames[0]))
	if err != nil {
		t.Fatalf("decode quickslot delete: %v", err)
	}
	if deleted.Position != 3 {
		t.Fatalf("expected source item quickslot position 3 to be deleted, got %d", deleted.Position)
	}
	if got := selectedPlayer.LiveQuickslots(); !reflect.DeepEqual(got, []loginticket.Quickslot{
		{Position: 4, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 5, Type: quickslotproto.TypeSkill, Slot: 5},
	}) {
		t.Fatalf("unexpected live quickslots after use-to-item full merge: %#v", got)
	}
}

func TestItemUseToItemQuickslotSyncPreservesChangedTargetSlotOnPartialMerge(t *testing.T) {
	persisted := loginticket.Character{
		ID:        0x01030103,
		VID:       0x02040103,
		Name:      "PeerThree",
		Inventory: []inventory.ItemInstance{{ID: 21, Vnum: 27001, Count: 7, Slot: 5}, {ID: 22, Vnum: 27001, Count: 8, Slot: 6}},
		Quickslots: []loginticket.Quickslot{
			{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
			{Position: 7, Type: quickslotproto.TypeItem, Slot: 6},
			{Position: 8, Type: quickslotproto.TypeItem, Slot: 6},
			{Position: 9, Type: quickslotproto.TypeSkill, Slot: 6},
		},
	}
	selectedPlayer := player.NewRuntime(persisted, player.SessionLink{Login: "peer-three", CharacterIndex: 1})
	mergeResult := inventory.MoveResult{
		Changed:      true,
		From:         5,
		To:           6,
		FromOccupied: true,
		FromItem:     inventory.ItemInstance{ID: 21, Vnum: 27001, Count: 5, Slot: 5},
		ToOccupied:   true,
		ToItem:       inventory.ItemInstance{ID: 22, Vnum: 27001, Count: 10, Slot: 6},
		CountOnly:    true,
	}

	frames, ok := itemUseToItemQuickslotSyncFrames(selectedPlayer, mergeResult)
	if !ok {
		t.Fatal("expected partial use-to-item quickslot sync to succeed")
	}
	if len(frames) != 0 {
		t.Fatalf("expected no quickslot deletes for changed target count-only stack, got %d", len(frames))
	}
	wantLiveQuickslots := []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 7, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 8, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 9, Type: quickslotproto.TypeSkill, Slot: 6},
	}
	if got := selectedPlayer.LiveQuickslots(); !reflect.DeepEqual(got, wantLiveQuickslots) {
		t.Fatalf("unexpected live quickslots after partial use-to-item merge: got %#v want %#v", got, wantLiveQuickslots)
	}
}

func decodeSingleFrame(t *testing.T, raw []byte) frame.Frame {
	t.Helper()

	decoder := frame.NewDecoder(4096)
	frames, err := decoder.Feed(raw)
	if err != nil {
		t.Fatalf("unexpected frame decode error: %v", err)
	}
	if len(frames) != 1 {
		t.Fatalf("expected 1 frame, got %d", len(frames))
	}
	return frames[0]
}

func minimalTimePtr(value time.Time) *time.Time {
	value = value.UTC()
	return &value
}
