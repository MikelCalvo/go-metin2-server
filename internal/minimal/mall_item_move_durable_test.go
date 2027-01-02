package minimal

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	itemcatalog "github.com/MikelCalvo/go-metin2-server/internal/itemstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	"github.com/MikelCalvo/go-metin2-server/internal/safeboxstore"
	"github.com/MikelCalvo/go-metin2-server/internal/service"
)

const (
	mallMoveDurableSourceCell uint16 = 0
	mallMoveDurableTargetCell uint16 = 3
)

// mallMoveDurableFailingStore keeps Load working but rejects every Save so the
// mall move exercises its persist-failure rollback rather than a guard reject.
type mallMoveDurableFailingStore struct {
	safeboxstore.MallStore
	saves int
}

func (s *mallMoveDurableFailingStore) Save(safeboxstore.MallSnapshot) error {
	s.saves++
	return errors.New("injected mall save failure")
}

// mallMoveDurableFixture owns one account/character whose mall lives in a real
// MallFileStore beside a temporary safebox path.
type mallMoveDurableFixture struct {
	t          *testing.T
	cfg        config.Service
	ticketDir  string
	accountDir string
	mallPath   string
	login      string
	owner      loginticket.Character
	templates  []itemcatalog.Template
	runtime    *gameRuntime
	accounts   accountstore.Store
	flow       service.SessionFlow
}

// mallMoveDurableItem is the seeded mall stack for a given cell. Explicit-zero
// sockets make the presence-aware identity part of what must survive the move.
func mallMoveDurableItem(slot inventory.SlotIndex) inventory.ItemInstance {
	zeroSockets := inventory.SocketValues{}
	return inventory.ItemInstance{ID: 2012, Vnum: 27001, Count: 2, Slot: slot, Sockets: &zeroSockets}
}

func newMallMoveDurableFixture(t *testing.T, login string, name string, characterID uint32) *mallMoveDurableFixture {
	t.Helper()
	root := t.TempDir()
	safeboxPath := filepath.Join(root, "safebox", "safebox.json")
	owner := peerVisibilityCharacter(name, characterID, characterID+0x01010000, 1100, 2100, 0, 101, 201)
	owner.Gold = 7373
	owner.Inventory = []inventory.ItemInstance{{ID: 2010, Vnum: 27001, Count: 3, Slot: 5}}
	owner.Equipment = []inventory.ItemInstance{{ID: 2011, Vnum: 11200, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotWeapon}}
	return &mallMoveDurableFixture{
		t:          t,
		cfg:        config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", SafeboxStorePath: safeboxPath},
		ticketDir:  filepath.Join(root, "tickets"),
		accountDir: filepath.Join(root, "accounts"),
		mallPath:   safeboxstore.MallStorePathBesideSafebox(safeboxPath),
		login:      login,
		owner:      owner,
		templates: []itemcatalog.Template{
			{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200},
			{Vnum: 11200, Name: "Wooden Sword", Stackable: false, MaxCount: 1},
		},
	}
}

// boot builds a runtime over the fixture directories and enters the world with a
// fresh ticket. firstBoot also persists the account and seeds the mall cell 0;
// a restart reuses whatever is already on disk.
func (f *mallMoveDurableFixture) boot(loginKey uint32, firstBoot bool) {
	f.t.Helper()
	ticketStore := loginticket.NewFileStore(f.ticketDir)
	accounts := accountstore.NewFileStore(f.accountDir)
	issuePeerTicket(f.t, ticketStore, f.login, loginKey, f.owner)
	if firstBoot {
		if err := accounts.Save(accountstore.Account{Login: f.login, Empire: f.owner.Empire, Characters: cloneCharacters([]loginticket.Character{f.owner})}); err != nil {
			f.t.Fatalf("seed mall move durable account: %v", err)
		}
	}
	itemStore := newItemTemplateStore(f.t, f.templates)
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(f.cfg, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		f.t.Fatalf("build mall move durable runtime: %v", err)
	}
	if firstBoot {
		runtime.SeedMallCellsForTest(f.login, f.owner.ID, map[uint8]inventory.ItemInstance{
			uint8(mallMoveDurableSourceCell): mallMoveDurableItem(inventory.SlotIndex(mallMoveDurableSourceCell)),
		})
	}
	flow, _ := enterGameWithLoginTicket(f.t, runtime.SessionFactory(), f.login, loginKey)
	_ = flushServerFrames(f.t, flow)
	f.runtime = runtime
	f.accounts = accounts
	f.flow = flow
}

func (f *mallMoveDurableFixture) openMall() [][]byte {
	f.t.Helper()
	out, err := f.flow.HandleClientFrame(decodeSingleFrame(f.t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{
		Type:    chatproto.ChatTypeTalking,
		Message: "/open_mall",
	})))
	if err != nil {
		f.t.Fatalf("unexpected /open_mall error: %v", err)
	}
	return out
}

func (f *mallMoveDurableFixture) moveMall(source uint16, destination uint16) [][]byte {
	f.t.Helper()
	out, err := f.flow.HandleClientFrame(decodeSingleFrame(f.t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.MallPosition(source),
		Destination: itemproto.MallPosition(destination),
		Count:       0,
	})))
	if err != nil {
		f.t.Fatalf("unexpected mall item-move %d->%d error: %v", source, destination, err)
	}
	return out
}

// assertOpenShowsCell checks /open_mall emitted exactly MALL_OPEN plus one
// MALL_SET at cell and returns that MALL_SET.
func (f *mallMoveDurableFixture) assertOpenShowsCell(out [][]byte, cell uint16, context string) itemproto.SetPacket {
	f.t.Helper()
	if len(out) != 2 {
		f.t.Fatalf("%s: expected MALL_OPEN plus one MALL_SET, got %d frames", context, len(out))
	}
	open, err := itemproto.DecodeMallOpen(decodeSingleFrame(f.t, out[0]))
	if err != nil {
		f.t.Fatalf("%s: decode MALL_OPEN: %v", context, err)
	}
	if open != (itemproto.MallOpenPacket{Size: 1}) {
		f.t.Fatalf("%s: unexpected MALL_OPEN %+v", context, open)
	}
	set, err := itemproto.DecodeMallSet(decodeSingleFrame(f.t, out[1]))
	if err != nil {
		f.t.Fatalf("%s: decode MALL_SET: %v", context, err)
	}
	want := mallMoveDurableItem(0)
	if set.Position != itemproto.MallPosition(cell) || set.Vnum != want.Vnum || set.Count != uint8(want.Count) {
		f.t.Fatalf("%s: unexpected MALL_SET %+v, want cell %d vnum %d count %d", context, set, cell, want.Vnum, want.Count)
	}
	return set
}

// assertAcceptedMove checks MALL_DEL(source) then MALL_SET(destination) and
// returns the MALL_SET.
func (f *mallMoveDurableFixture) assertAcceptedMove(out [][]byte, source uint16, destination uint16, context string) itemproto.SetPacket {
	f.t.Helper()
	if len(out) != 2 {
		f.t.Fatalf("%s: expected MALL_DEL and MALL_SET, got %d frames", context, len(out))
	}
	del, err := itemproto.DecodeMallDel(decodeSingleFrame(f.t, out[0]))
	if err != nil {
		f.t.Fatalf("%s: decode MALL_DEL: %v", context, err)
	}
	if del.Position != itemproto.MallPosition(source) {
		f.t.Fatalf("%s: unexpected MALL_DEL %+v, want cell %d", context, del.Position, source)
	}
	set, err := itemproto.DecodeMallSet(decodeSingleFrame(f.t, out[1]))
	if err != nil {
		f.t.Fatalf("%s: decode MALL_SET: %v", context, err)
	}
	want := mallMoveDurableItem(0)
	if set.Position != itemproto.MallPosition(destination) || set.Vnum != want.Vnum || set.Count != uint8(want.Count) {
		f.t.Fatalf("%s: unexpected MALL_SET %+v, want cell %d vnum %d count %d", context, set, destination, want.Vnum, want.Count)
	}
	return set
}

// assertDiskCells reads the committed mall file through a fresh MallFileStore
// and requires exactly the wanted cells for this login + character.
func (f *mallMoveDurableFixture) assertDiskCells(want map[uint8]inventory.ItemInstance, context string) {
	f.t.Helper()
	snapshot, err := safeboxstore.NewMallFileStore(f.mallPath).Load()
	if err != nil {
		f.t.Fatalf("%s: load mall file: %v", context, err)
	}
	got := safeboxstore.MallCharacterCells(snapshot, f.login, f.owner.ID)
	if !reflect.DeepEqual(got, want) {
		f.t.Fatalf("%s: mall file cells got %#v want %#v", context, got, want)
	}
}

func (f *mallMoveDurableFixture) assertAccountUnchanged(context string) {
	f.t.Helper()
	assertExchangeAccountUnchanged(f.t, f.accounts, f.login, f.owner, context)
}

func (f *mallMoveDurableFixture) assertNoQueuedFrames(context string) {
	f.t.Helper()
	if queued := flushServerFrames(f.t, f.flow); len(queued) != 0 {
		f.t.Fatalf("%s: expected no queued frames, got %d", context, len(queued))
	}
}

func TestGameRuntimeMallItemMoveDurable(t *testing.T) {
	defer safeboxstore.DisableDurableSyncForTest()()

	t.Run("survives restart", func(t *testing.T) {
		f := newMallMoveDurableFixture(t, "mall-move-durable-restart", "MallMoveDurableRestart", 0x01030d41)
		f.boot(0x80808d41, true)

		f.assertDiskCells(map[uint8]inventory.ItemInstance{
			uint8(mallMoveDurableSourceCell): mallMoveDurableItem(inventory.SlotIndex(mallMoveDurableSourceCell)),
		}, "seeded mall before move")
		f.assertOpenShowsCell(f.openMall(), mallMoveDurableSourceCell, "open before move")

		set := f.assertAcceptedMove(f.moveMall(mallMoveDurableSourceCell, mallMoveDurableTargetCell), mallMoveDurableSourceCell, mallMoveDurableTargetCell, "accepted move")
		f.assertNoQueuedFrames("accepted move")
		f.assertDiskCells(map[uint8]inventory.ItemInstance{
			uint8(mallMoveDurableTargetCell): mallMoveDurableItem(inventory.SlotIndex(mallMoveDurableTargetCell)),
		}, "mall file after move")
		f.assertAccountUnchanged("account after move")
		closeSessionFlow(t, f.flow)

		f.boot(0x80808d51, false)
		defer closeSessionFlow(t, f.flow)
		reopenSet := f.assertOpenShowsCell(f.openMall(), mallMoveDurableTargetCell, "open after restart")
		if reopenSet != set {
			t.Fatalf("open after restart: MALL_SET %+v differs from the move MALL_SET %+v", reopenSet, set)
		}
		f.assertDiskCells(map[uint8]inventory.ItemInstance{
			uint8(mallMoveDurableTargetCell): mallMoveDurableItem(inventory.SlotIndex(mallMoveDurableTargetCell)),
		}, "mall file after restart")
		f.assertAccountUnchanged("account after restart")
	})

	t.Run("save failure rolls back and retry is accepted once", func(t *testing.T) {
		f := newMallMoveDurableFixture(t, "mall-move-durable-failure", "MallMoveDurableFailure", 0x01030d42)
		f.boot(0x80808d42, true)
		defer closeSessionFlow(t, f.flow)

		sourceOnly := map[uint8]inventory.ItemInstance{
			uint8(mallMoveDurableSourceCell): mallMoveDurableItem(inventory.SlotIndex(mallMoveDurableSourceCell)),
		}
		targetOnly := map[uint8]inventory.ItemInstance{
			uint8(mallMoveDurableTargetCell): mallMoveDurableItem(inventory.SlotIndex(mallMoveDurableTargetCell)),
		}
		f.assertDiskCells(sourceOnly, "seeded mall before failed move")
		openBefore := f.assertOpenShowsCell(f.openMall(), mallMoveDurableSourceCell, "open before failed move")

		original := f.runtime.mallStore
		failing := &mallMoveDurableFailingStore{MallStore: original}
		f.runtime.mallStore = failing
		if out := f.moveMall(mallMoveDurableSourceCell, mallMoveDurableTargetCell); len(out) != 0 {
			t.Fatalf("failed move: expected no frames, got %d", len(out))
		}
		if failing.saves == 0 {
			t.Fatal("failed move: the mall store Save was never attempted, so the persist-failure path was not exercised")
		}
		f.assertNoQueuedFrames("failed move")
		f.assertDiskCells(sourceOnly, "mall file after failed move")
		openAfter := f.assertOpenShowsCell(f.openMall(), mallMoveDurableSourceCell, "open after failed move")
		if openAfter != openBefore {
			t.Fatalf("open after failed move: MALL_SET %+v differs from before %+v", openAfter, openBefore)
		}
		f.assertAccountUnchanged("account after failed move")

		f.runtime.mallStore = original
		retry := f.assertAcceptedMove(f.moveMall(mallMoveDurableSourceCell, mallMoveDurableTargetCell), mallMoveDurableSourceCell, mallMoveDurableTargetCell, "retry after restore")
		f.assertNoQueuedFrames("retry after restore")
		f.assertDiskCells(targetOnly, "mall file after retry")

		if out := f.moveMall(mallMoveDurableSourceCell, mallMoveDurableTargetCell); len(out) != 0 {
			t.Fatalf("repeated retry: expected no frames because cell %d is empty, got %d", mallMoveDurableSourceCell, len(out))
		}
		f.assertDiskCells(targetOnly, "mall file after repeated retry")
		reopenSet := f.assertOpenShowsCell(f.openMall(), mallMoveDurableTargetCell, "open after retry")
		if reopenSet != retry {
			t.Fatalf("open after retry: MALL_SET %+v differs from the retry MALL_SET %+v", reopenSet, retry)
		}
		f.assertAccountUnchanged("account after retry")
	})
}
