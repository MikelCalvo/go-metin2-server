package minimal

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	loginproto "github.com/MikelCalvo/go-metin2-server/internal/proto/login"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/queststate"
	"github.com/MikelCalvo/go-metin2-server/internal/safeboxstore"
	"github.com/MikelCalvo/go-metin2-server/internal/service"
)

const (
	deleteDurableLoginKey   uint32 = 0x0d1e7e01
	deleteDurableOtherLogin        = "other-account"
	deleteDurableSlot       uint8  = 2
	deleteDurableCode              = "1234567"
	deleteDurableCreatedID  uint32 = 3
)

// deleteDurableSeed describes the durable state written for one character.
// name is the quest-flag owner; an empty name seeds no quest flags.
type deleteDurableSeed struct {
	login         string
	id            uint32
	name          string
	safeboxItemID uint64
	mallItemID    uint64
	money         int64
	password      string
}

var deleteDurableSeeds = []deleteDurableSeed{
	{login: StubLogin, id: 1, name: "MkmkWar", safeboxItemID: 9101, mallItemID: 9201, money: 1111, password: "war111"},
	{login: StubLogin, id: 2, name: "MkmkSura", safeboxItemID: 9102, mallItemID: 9202, money: 2222, password: "sur222"},
	{login: StubLogin, id: deleteDurableCreatedID, name: "FreshSura", safeboxItemID: 9103, mallItemID: 9203, money: 3333, password: "new333"},
	{login: deleteDurableOtherLogin, id: deleteDurableCreatedID, safeboxItemID: 9104, mallItemID: 9204, money: 4444, password: "oth444"},
}

// deleteDurableCapture is everything the three durable stores hold for one
// character, read back from the files.
type deleteDurableCapture struct {
	hasSafebox bool
	safebox    safeboxstore.CharacterRow
	mallCells  map[uint8]inventory.ItemInstance
	hasQuest   bool
	quest      queststate.CharacterSnapshot
}

func (c deleteDurableCapture) empty() bool {
	return !c.hasSafebox && len(c.mallCells) == 0 && !c.hasQuest
}

type deleteDurableFixture struct {
	t           *testing.T
	tickets     *loginticket.FileStore
	accounts    accountstore.Store
	cfg         config.Service
	safeboxPath string
	mallPath    string
	questPath   string
	runtime     *gameRuntime
}

// newDeleteDurableFixture builds a runtime over file stores in a temp dir.
// wrapAccounts, when set, decorates the account store (fault injection).
func newDeleteDurableFixture(t *testing.T, wrapAccounts func(accountstore.Store) accountstore.Store) *deleteDurableFixture {
	t.Helper()
	root := t.TempDir()
	var accounts accountstore.Store = accountstore.NewFileStore(filepath.Join(root, "accounts"))
	if wrapAccounts != nil {
		accounts = wrapAccounts(accounts)
	}
	tickets := loginticket.NewFileStore(filepath.Join(root, "tickets"))
	if err := tickets.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: deleteDurableLoginKey, Empire: 2, Characters: stubCharacters()}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	safeboxPath := filepath.Join(root, "state", "safebox.json")
	f := &deleteDurableFixture{
		t:           t,
		tickets:     tickets,
		accounts:    accounts,
		safeboxPath: safeboxPath,
		mallPath:    safeboxstore.MallStorePathBesideSafebox(safeboxPath),
		// The runtime rejects file stores that share a parent directory.
		questPath: filepath.Join(root, "quest", "quest-state.json"),
	}
	f.cfg = config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", SafeboxStorePath: safeboxPath, QuestStateStorePath: f.questPath}
	f.runtime = f.newRuntime()
	return f
}

// newRuntime constructs a runtime that reloads every store from its file.
func (f *deleteDurableFixture) newRuntime() *gameRuntime {
	f.t.Helper()
	runtime, err := newGameRuntimeWithAccountStore(f.cfg, f.tickets, f.accounts)
	if err != nil {
		f.t.Fatalf("build runtime over file stores: %v", err)
	}
	return runtime
}

func (f *deleteDurableFixture) login(runtime *gameRuntime) service.SessionFlow {
	f.t.Helper()
	flow := runtime.SessionFactory()()
	_ = mustCompleteSecureHandshake(f.t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: deleteDurableLoginKey})
	if err != nil {
		f.t.Fatalf("encode login2: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(f.t, login2Raw)); err != nil {
		f.t.Fatalf("login: %v", err)
	}
	return flow
}

// seed writes warehouse, mall and quest state for every deleteDurableSeeds
// entry plus a same-prefix quest owner that must never match by prefix.
func (f *deleteDurableFixture) seed() {
	f.t.Helper()
	snapshot := safeboxstore.Snapshot{}
	var err error
	for _, seed := range deleteDurableSeeds {
		cells := map[uint8]inventory.ItemInstance{1: {ID: seed.safeboxItemID, Vnum: 27001, Count: 2, Slot: 1}}
		if snapshot, err = safeboxstore.ReplaceCharacterCells(snapshot, seed.login, seed.id, cells); err != nil {
			f.t.Fatalf("seed warehouse cells for %s/%d: %v", seed.login, seed.id, err)
		}
		if snapshot, err = safeboxstore.ReplaceCharacterMoney(snapshot, seed.login, seed.id, seed.money); err != nil {
			f.t.Fatalf("seed warehouse gold for %s/%d: %v", seed.login, seed.id, err)
		}
		if snapshot, err = safeboxstore.ReplaceCharacterPassword(snapshot, seed.login, seed.id, seed.password); err != nil {
			f.t.Fatalf("seed warehouse password for %s/%d: %v", seed.login, seed.id, err)
		}
	}
	if err := safeboxstore.NewFileStore(f.safeboxPath).Save(snapshot); err != nil {
		f.t.Fatalf("save seeded warehouse: %v", err)
	}
	flags := make([]queststate.Flag, 0)
	for _, owner := range []string{"MkmkWar", "MkmkSura", "FreshSura", "FreshSuraTwin"} {
		flags = append(flags,
			queststate.Flag{Character: owner, QuestRef: "quest:first_steps", Name: "step", Value: 2},
			queststate.Flag{Character: owner, QuestRef: "quest:first_steps", Name: "met_guard", Value: 1},
		)
	}
	if err := queststate.NewFileStore(f.questPath).Save(queststate.Snapshot{Flags: flags}); err != nil {
		f.t.Fatalf("save seeded quest flags: %v", err)
	}
	for _, seed := range deleteDurableSeeds {
		f.runtime.SeedMallCellsForTest(seed.login, seed.id, map[uint8]inventory.ItemInstance{0: {ID: seed.mallItemID, Vnum: 27001, Count: 2}})
	}
}

func (f *deleteDurableFixture) loadQuestSnapshot() queststate.Snapshot {
	f.t.Helper()
	snapshot, err := queststate.NewFileStore(f.questPath).Load()
	if err != nil {
		if errors.Is(err, queststate.ErrSnapshotNotFound) {
			return queststate.Snapshot{Flags: []queststate.Flag{}}
		}
		f.t.Fatalf("load quest flags from file: %v", err)
	}
	return snapshot
}

// capture reads the durable state of one character from the files.
func (f *deleteDurableFixture) capture(login string, id uint32, name string) deleteDurableCapture {
	f.t.Helper()
	var captured deleteDurableCapture
	safebox, err := safeboxstore.LoadOrEmpty(safeboxstore.NewFileStore(f.safeboxPath))
	if err != nil {
		f.t.Fatalf("load warehouse from file: %v", err)
	}
	for _, row := range safebox.Characters {
		if row.Login == login && row.CharacterID == id {
			captured.hasSafebox = true
			captured.safebox = row
		}
	}
	mall, err := safeboxstore.LoadMallOrEmpty(safeboxstore.NewMallFileStore(f.mallPath))
	if err != nil {
		f.t.Fatalf("load mall from file: %v", err)
	}
	captured.mallCells = safeboxstore.MallCharacterCells(mall, login, id)
	if name != "" {
		quest, found, err := queststate.CharacterSnapshotFor(f.loadQuestSnapshot(), name)
		if err != nil {
			f.t.Fatalf("read quest flags of %s: %v", name, err)
		}
		captured.hasQuest = found
		captured.quest = quest
	}
	return captured
}

// stateBytes returns the raw committed bytes of the three durable files;
// a missing file is nil.
func (f *deleteDurableFixture) stateBytes() [3][]byte {
	f.t.Helper()
	var out [3][]byte
	for i, path := range []string{f.safeboxPath, f.mallPath, f.questPath} {
		raw, err := os.ReadFile(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			f.t.Fatalf("read %s: %v", path, err)
		}
		out[i] = raw
	}
	return out
}

func assertDeleteDurableBytesEqual(t *testing.T, want [3][]byte, got [3][]byte, label string) {
	t.Helper()
	for i, name := range []string{"safebox.json", "mall.json", "quest-state.json"} {
		if !bytes.Equal(want[i], got[i]) {
			t.Errorf("%s: %s changed\nbefore: %q\n after: %q", label, name, want[i], got[i])
		}
	}
}

func createDeleteDurableCharacter(t *testing.T, flow service.SessionFlow, index uint8, name string) uint32 {
	t.Helper()
	raw, err := worldproto.EncodeCharacterCreate(worldproto.CharacterCreatePacket{Index: index, Name: name, RaceNum: 2, Shape: 1})
	if err != nil {
		t.Fatalf("encode character create: %v", err)
	}
	out, err := flow.HandleClientFrame(decodeSingleFrame(t, raw))
	if err != nil {
		t.Fatalf("character create %q in slot %d: %v", name, index, err)
	}
	if len(out) != 1 {
		t.Fatalf("expected 1 create frame, got %d", len(out))
	}
	created, err := worldproto.DecodePlayerCreateSuccess(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode create success for %q in slot %d: %v", name, index, err)
	}
	if created.Index != index || created.Player.Name != name {
		t.Fatalf("unexpected created character: %+v", created)
	}
	return created.Player.ID
}

// deleteDurableCharacter sends CHARACTER_DELETE and reports the accepted slot.
func deleteDurableCharacter(t *testing.T, flow service.SessionFlow, index uint8, code string) (uint8, bool) {
	t.Helper()
	raw, err := worldproto.EncodeCharacterDelete(worldproto.CharacterDeletePacket{Index: index, PrivateCode: code})
	if err != nil {
		t.Fatalf("encode character delete: %v", err)
	}
	out, err := flow.HandleClientFrame(decodeSingleFrame(t, raw))
	if err != nil {
		t.Fatalf("character delete slot %d: %v", index, err)
	}
	if len(out) != 1 {
		t.Fatalf("expected 1 delete reply frame, got %d", len(out))
	}
	reply := decodeSingleFrame(t, out[0])
	if reply.Header == worldproto.HeaderPlayerDeleteFailure {
		if err := worldproto.DecodePlayerDeleteFailure(reply); err != nil {
			t.Fatalf("decode player delete failure: %v", err)
		}
		return 0, false
	}
	success, err := worldproto.DecodePlayerDeleteSuccess(reply)
	if err != nil {
		t.Fatalf("decode player delete success: %v", err)
	}
	return success.Index, true
}

func selectAndEnterDeleteDurableSlot(t *testing.T, flow service.SessionFlow, index uint8) {
	t.Helper()
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: index}))); err != nil {
		t.Fatalf("select slot %d: %v", index, err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("enter game from slot %d: %v", index, err)
	}
}

func talkDeleteDurableCommand(t *testing.T, flow service.SessionFlow, message string) [][]byte {
	t.Helper()
	out, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: message})))
	if err != nil {
		t.Fatalf("%s: %v", message, err)
	}
	return out
}

// assertSlotSeesEmptyDurableState enters the game from the slot and checks what
// the player would notice: no warehouse gold or cells, no mall cells, no quest
// flags.
func assertSlotSeesEmptyDurableState(t *testing.T, runtime *gameRuntime, flow service.SessionFlow, name string, label string) {
	t.Helper()
	selectAndEnterDeleteDurableSlot(t, flow, deleteDurableSlot)

	safeboxOut := talkDeleteDurableCommand(t, flow, "/open_safebox")
	if len(safeboxOut) < 2 {
		t.Fatalf("%s: /open_safebox emitted %d frames, want at least SAFEBOX_SIZE + SAFEBOX_MONEY_CHANGE", label, len(safeboxOut))
	}
	money, err := itemproto.DecodeSafeboxMoneyChange(decodeSingleFrame(t, safeboxOut[len(safeboxOut)-1]))
	if err != nil {
		t.Fatalf("%s: decode SAFEBOX_MONEY_CHANGE: %v", label, err)
	}
	if money.Money != 0 {
		t.Errorf("%s: character %q sees inherited warehouse gold %d, want 0", label, name, money.Money)
	}
	if len(safeboxOut) != 2 {
		t.Errorf("%s: character %q sees %d warehouse frames, want only SAFEBOX_SIZE + SAFEBOX_MONEY_CHANGE", label, name, len(safeboxOut))
	}

	mallOut := talkDeleteDurableCommand(t, flow, "/open_mall")
	if len(mallOut) != 1 {
		t.Errorf("%s: character %q sees %d mall frames, want only MALL_OPEN", label, name, len(mallOut))
	}

	if quest, found, err := runtime.QuestState(name); err != nil {
		t.Errorf("%s: read quest state of %q: %v", label, name, err)
	} else if found {
		t.Errorf("%s: character %q inherited quest flags %+v, want none", label, name, quest)
	}
}

// assertCreatedSlotDurableStateGone checks the files after the delete: the
// deleted id (and its quest name) is gone while every other row survives.
func (f *deleteDurableFixture) assertCreatedSlotDurableStateGone(label string) {
	f.t.Helper()
	if captured := f.capture(StubLogin, deleteDurableCreatedID, "FreshSura"); !captured.empty() {
		f.t.Errorf("%s: durable state of the deleted character survived: warehouse=%v %+v mall=%v quest=%v %+v",
			label, captured.hasSafebox, captured.safebox, captured.mallCells, captured.hasQuest, captured.quest)
	}
	if cells := f.runtime.mallCellsForCharacter(StubLogin, deleteDurableCreatedID); len(cells) != 0 {
		f.t.Errorf("%s: runtime still serves mall cells %v for the deleted character", label, cells)
	}
}

func TestCharacterDeleteRemovesDurableStateAndFreedSlotStartsEmpty(t *testing.T) {
	for _, tc := range []struct {
		name         string
		recreateName string
	}{
		{name: "another_name", recreateName: "ReplacementSura"},
		{name: "same_name", recreateName: "FreshSura"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDeleteDurableFixture(t, nil)
			flow := f.login(f.runtime)
			defer closeSessionFlow(t, flow)

			if id := createDeleteDurableCharacter(t, flow, deleteDurableSlot, "FreshSura"); id != deleteDurableCreatedID {
				t.Fatalf("scenario precondition: created character id = %d, want %d", id, deleteDurableCreatedID)
			}
			f.seed()
			if captured := f.capture(StubLogin, deleteDurableCreatedID, "FreshSura"); !captured.hasSafebox || len(captured.mallCells) == 0 || !captured.hasQuest {
				t.Fatalf("scenario precondition: seeded state missing: %+v", captured)
			}
			otherAccountBefore := f.capture(deleteDurableOtherLogin, deleteDurableCreatedID, "")
			twinBefore := f.capture("", 0, "FreshSuraTwin")

			if index, ok := deleteDurableCharacter(t, flow, deleteDurableSlot, deleteDurableCode); !ok || index != deleteDurableSlot {
				t.Fatalf("delete slot %d: accepted=%v index=%d", deleteDurableSlot, ok, index)
			}
			f.assertCreatedSlotDurableStateGone("after delete")
			if got := f.capture(deleteDurableOtherLogin, deleteDurableCreatedID, ""); !reflect.DeepEqual(got, otherAccountBefore) {
				t.Errorf("another account with the same character id lost durable state:\nbefore: %+v\n after: %+v", otherAccountBefore, got)
			}
			if got := f.capture("", 0, "FreshSuraTwin"); !reflect.DeepEqual(got, twinBefore) {
				t.Errorf("quest flags of a similarly named character changed:\nbefore: %+v\n after: %+v", twinBefore, got)
			}

			if id := createDeleteDurableCharacter(t, flow, deleteDurableSlot, tc.recreateName); id != deleteDurableCreatedID {
				t.Fatalf("scenario precondition: recreated character id = %d, want the freed id %d", id, deleteDurableCreatedID)
			}
			assertSlotSeesEmptyDurableState(t, f.runtime, flow, tc.recreateName, "same runtime")

			reloaded := f.newRuntime()
			reloadedFlow := f.login(reloaded)
			defer closeSessionFlow(t, reloadedFlow)
			assertSlotSeesEmptyDurableState(t, reloaded, reloadedFlow, tc.recreateName, "reloaded stores")
			f.assertCreatedSlotDurableStateGone("after reload")
		})
	}
}

func TestCharacterDeleteKeepsOtherCharactersDurableState(t *testing.T) {
	f := newDeleteDurableFixture(t, nil)
	flow := f.login(f.runtime)
	defer closeSessionFlow(t, flow)

	createDeleteDurableCharacter(t, flow, deleteDurableSlot, "FreshSura")
	f.seed()
	war := f.capture(StubLogin, 1, "MkmkWar")
	sura := f.capture(StubLogin, 2, "MkmkSura")
	if !war.hasSafebox || len(war.mallCells) == 0 || !war.hasQuest || !sura.hasSafebox || len(sura.mallCells) == 0 || !sura.hasQuest {
		t.Fatalf("scenario precondition: seeded state of the other slots is incomplete: war=%+v sura=%+v", war, sura)
	}
	if war.safebox.Money != 1111 || sura.safebox.Money != 2222 {
		t.Fatalf("scenario precondition: unexpected seeded warehouse gold: war=%d sura=%d", war.safebox.Money, sura.safebox.Money)
	}

	if _, ok := deleteDurableCharacter(t, flow, deleteDurableSlot, deleteDurableCode); !ok {
		t.Fatalf("delete slot %d was rejected", deleteDurableSlot)
	}

	if got := f.capture(StubLogin, 1, "MkmkWar"); !reflect.DeepEqual(got, war) {
		t.Errorf("MkmkWar (id 1) durable state changed:\nbefore: %+v\n after: %+v", war, got)
	}
	if got := f.capture(StubLogin, 2, "MkmkSura"); !reflect.DeepEqual(got, sura) {
		t.Errorf("MkmkSura (id 2) durable state changed:\nbefore: %+v\n after: %+v", sura, got)
	}
}

func TestCharacterDeleteRejectedKeepsDurableState(t *testing.T) {
	for _, tc := range []struct {
		name  string
		index uint8
		code  string
		// deleteFirst empties the slot with an accepted delete and reseeds the
		// stores, so the rejected request targets a slot that is already empty.
		deleteFirst bool
	}{
		{name: "empty_private_code", index: deleteDurableSlot, code: ""},
		{name: "slot_beyond_roster", index: 3, code: deleteDurableCode},
		{name: "slot_out_of_range", index: 9, code: deleteDurableCode},
		{name: "empty_slot", index: deleteDurableSlot, code: deleteDurableCode, deleteFirst: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDeleteDurableFixture(t, nil)
			flow := f.login(f.runtime)
			defer closeSessionFlow(t, flow)

			createDeleteDurableCharacter(t, flow, deleteDurableSlot, "FreshSura")
			f.seed()
			if tc.deleteFirst {
				if _, ok := deleteDurableCharacter(t, flow, deleteDurableSlot, deleteDurableCode); !ok {
					t.Fatalf("setup delete of slot %d was rejected", deleteDurableSlot)
				}
				f.seed()
			}
			before := f.stateBytes()

			if index, ok := deleteDurableCharacter(t, flow, tc.index, tc.code); ok {
				t.Fatalf("delete slot %d code %q: accepted (index %d), want PLAYER_DELETE_FAILURE", tc.index, tc.code, index)
			}

			assertDeleteDurableBytesEqual(t, before, f.stateBytes(), "rejected delete")
			for _, seed := range deleteDurableSeeds {
				if captured := f.capture(seed.login, seed.id, seed.name); !captured.hasSafebox || len(captured.mallCells) == 0 {
					t.Errorf("rejected delete left %s/%d without durable state: %+v", seed.login, seed.id, captured)
				}
			}
		})
	}
}

// deleteDurableFailingAccounts fails Save on demand; Load always works.
type deleteDurableFailingAccounts struct {
	accountstore.Store
	failSave bool
}

func (s *deleteDurableFailingAccounts) Save(account accountstore.Account) error {
	if s.failSave {
		return errors.New("injected account save failure")
	}
	return s.Store.Save(account)
}

type deleteDurableFailingMall struct {
	safeboxstore.MallStore
	failSave bool
}

func (s *deleteDurableFailingMall) Save(snapshot safeboxstore.MallSnapshot) error {
	if s.failSave {
		return errors.New("injected mall save failure")
	}
	return s.MallStore.Save(snapshot)
}

type deleteDurableFailingQuest struct {
	queststate.Store
	failSave bool
}

func (s *deleteDurableFailingQuest) Save(snapshot queststate.Snapshot) error {
	if s.failSave {
		return errors.New("injected quest save failure")
	}
	return s.Store.Save(snapshot)
}

func TestCharacterDeleteFailureRestoresDurableState(t *testing.T) {
	for _, tc := range []struct {
		name   string
		inject func(f *deleteDurableFixture, accounts *deleteDurableFailingAccounts) (enable func(), disable func())
	}{
		{
			name: "account_save_fails",
			inject: func(_ *deleteDurableFixture, accounts *deleteDurableFailingAccounts) (func(), func()) {
				return func() { accounts.failSave = true }, func() { accounts.failSave = false }
			},
		},
		{
			name: "mall_save_fails",
			inject: func(f *deleteDurableFixture, _ *deleteDurableFailingAccounts) (func(), func()) {
				mall := &deleteDurableFailingMall{MallStore: f.runtime.mallStore}
				f.runtime.mallStore = mall
				return func() { mall.failSave = true }, func() { mall.failSave = false }
			},
		},
		{
			name: "quest_save_fails",
			inject: func(f *deleteDurableFixture, _ *deleteDurableFailingAccounts) (func(), func()) {
				quest := &deleteDurableFailingQuest{Store: f.runtime.questStateStore}
				f.runtime.questStateStore = quest
				return func() { quest.failSave = true }, func() { quest.failSave = false }
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			accounts := &deleteDurableFailingAccounts{}
			f := newDeleteDurableFixture(t, func(inner accountstore.Store) accountstore.Store {
				accounts.Store = inner
				return accounts
			})
			flow := f.login(f.runtime)
			defer closeSessionFlow(t, flow)

			createDeleteDurableCharacter(t, flow, deleteDurableSlot, "FreshSura")
			f.seed()
			before := f.stateBytes()
			enable, disable := tc.inject(f, accounts)

			enable()
			if index, ok := deleteDurableCharacter(t, flow, deleteDurableSlot, deleteDurableCode); ok {
				t.Fatalf("delete accepted (index %d) although a store write failed, want PLAYER_DELETE_FAILURE", index)
			}
			assertDeleteDurableBytesEqual(t, before, f.stateBytes(), "failed delete")
			account, err := f.accounts.Load(StubLogin)
			if err != nil {
				t.Fatalf("load account: %v", err)
			}
			if got := account.Characters[deleteDurableSlot]; got.ID != deleteDurableCreatedID || got.Name != "FreshSura" {
				t.Errorf("failed delete cleared the slot: %+v", got)
			}

			disable()
			if _, ok := deleteDurableCharacter(t, flow, deleteDurableSlot, deleteDurableCode); !ok {
				t.Fatalf("retry after the injected failure was rejected")
			}
			f.assertCreatedSlotDurableStateGone("retry after failure")
		})
	}
}
