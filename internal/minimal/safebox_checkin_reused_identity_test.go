package minimal

import (
	"errors"
	"reflect"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	"github.com/MikelCalvo/go-metin2-server/internal/player"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	"github.com/MikelCalvo/go-metin2-server/internal/safeboxstore"
)

func checkinReusedIdentity(t *testing.T, run *reusedIdentityRun, cell uint8, slot uint16) [][]byte {
	t.Helper()
	out, err := run.flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientSafeboxCheckin(itemproto.ClientSafeboxCheckinPacket{SafeSlot: cell, Position: itemproto.InventoryPosition(slot)})))
	if err != nil {
		t.Fatalf("check-in: %v", err)
	}
	return out
}

func assertCheckinReusedIdentityFrames(t *testing.T, out [][]byte, cell uint8, slot uint16, vnum uint32, count uint8) {
	t.Helper()
	if len(out) != 2 {
		t.Fatalf("check-in frames=%d, want ITEM_DEL and SAFEBOX_SET", len(out))
	}
	del, err := itemproto.DecodeDel(decodeSingleFrame(t, out[0]))
	if err != nil || del.Position != itemproto.InventoryPosition(slot) {
		t.Fatalf("ITEM_DEL=%+v err=%v", del, err)
	}
	set, err := itemproto.DecodeSafeboxSet(decodeSingleFrame(t, out[1]))
	if err != nil || set.Position != (itemproto.Position{WindowType: itemproto.WindowSafebox, Cell: uint16(cell)}) || set.Vnum != vnum || set.Count != count {
		t.Fatalf("SAFEBOX_SET=%+v err=%v", set, err)
	}
}

func TestGameRuntimeSafeboxCheckinReusedIdentityVariants(t *testing.T) {
	sockets := inventory.SocketValues{0, 7, -9}
	attributes := inventory.AttributeValues{{Type: 8, Value: 12}}
	storedSockets := inventory.SocketValues{3, 0, 0}
	storedAttributes := inventory.AttributeValues{{Type: 2, Value: -5}}
	incoming := inventory.ItemInstance{ID: 1, Vnum: 27001, Count: 3, Slot: 5, Sockets: &sockets, Attributes: &attributes}
	for _, tc := range []struct {
		name   string
		cells  map[uint8]inventory.ItemInstance
		wantID uint64
	}{
		{"collision", map[uint8]inventory.ItemInstance{0: {ID: 1, Vnum: 27002, Count: 2, Slot: 0, Sockets: &storedSockets, Attributes: &storedAttributes}, 2: {ID: 40, Vnum: 27002, Count: 1, Slot: 2}}, 41},
		{"no collision", map[uint8]inventory.ItemInstance{0: {ID: 2, Vnum: 27002, Count: 2, Slot: 0}}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			carried := []inventory.ItemInstance{incoming, {ID: 30, Vnum: 27002, Count: 1, Slot: 6}}
			worn := []inventory.ItemInstance{{ID: 35, Vnum: 11581, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotBody}}
			run := newReusedIdentityRun(t, reusedIdentityStorageSafebox, uint32(200+tc.wantID), carried, worn, tc.cells)
			run.open()
			before := run.cells()
			out := checkinReusedIdentity(t, run, 1, 5)
			assertCheckinReusedIdentityFrames(t, out, 1, 5, incoming.Vnum, uint8(incoming.Count))
			want := incoming
			want.ID, want.Slot = tc.wantID, 1
			cells := run.cells()
			if len(cells) != len(before)+1 || !reflect.DeepEqual(cells[1], want) {
				t.Fatalf("stored cells=%+v want new=%+v", cells, want)
			}
			for cell, item := range before {
				if !reflect.DeepEqual(cells[cell], item) {
					t.Fatalf("old cell %d changed: %+v", cell, cells[cell])
				}
			}
			persisted := run.character()
			if !sameExchangeInventory(persisted.Inventory, carried[1:]) || !sameExchangeInventory(persisted.Equipment, worn) {
				t.Fatalf("account after check-in inventory=%+v equipment=%+v", persisted.Inventory, persisted.Equipment)
			}
			reopen := run.open()
			sets := make(map[uint16]itemproto.SetPacket)
			for _, raw := range reopen {
				f := decodeSingleFrame(t, raw)
				if f.Header == itemproto.HeaderSafeboxSet {
					set, err := itemproto.DecodeSafeboxSet(f)
					if err != nil {
						t.Fatal(err)
					}
					sets[set.Position.Cell] = set
				}
			}
			if len(sets) != len(cells) || sets[1].Sockets != [3]int32(sockets) || sets[1].Attributes[0].Type != 8 || sets[1].Attributes[0].Value != 12 {
				t.Fatalf("reopened frames: %+v", sets)
			}
		})
	}
}

func TestGameRuntimeSafeboxCheckinReusedIdentityRestoresOnSaveFailure(t *testing.T) {
	for i, failure := range []string{"storage write", "account write"} {
		t.Run(failure, func(t *testing.T) {
			sockets := inventory.SocketValues{1, 0, -4}
			attributes := inventory.AttributeValues{{Type: 3, Value: 6}}
			carried := []inventory.ItemInstance{{ID: 1, Vnum: 27001, Count: 3, Slot: 5, Sockets: &sockets, Attributes: &attributes}}
			cells := map[uint8]inventory.ItemInstance{0: {ID: 1, Vnum: 27002, Count: 2, Slot: 0}}
			run := newReusedIdentityRun(t, reusedIdentityStorageSafebox, uint32(250+i), carried, nil, cells)
			run.open()
			beforeAccount := run.character()
			beforeLive := run.live()
			beforeCells := run.cells()
			run.failWrites(failure)
			out := checkinReusedIdentity(t, run, 1, 5)
			run.restoreWrites()
			if len(out) != 0 {
				t.Fatalf("failed check-in emitted %d frames", len(out))
			}
			if !reflect.DeepEqual(run.character(), beforeAccount) || !sameExchangeInventory(run.live(), beforeLive) || !sameReusedIdentityCells(run.cells(), beforeCells) {
				t.Fatalf("failed check-in changed state: account=%+v live=%+v cells=%+v", run.character(), run.live(), run.cells())
			}
			// Retry against the same open presentation, without rehydrating it.
			assertCheckinReusedIdentityFrames(t, checkinReusedIdentity(t, run, 1, 5), 1, 5, 27001, 3)
			want := carried[0]
			want.ID, want.Slot = 2, 1
			after := run.cells()
			if len(after) != 2 || !reflect.DeepEqual(after[0], beforeCells[0]) || !reflect.DeepEqual(after[1], want) || len(run.character().Inventory) != 0 {
				t.Fatalf("retry state: cells=%+v account=%+v", after, run.character())
			}
		})
	}
}

func TestSafeboxCheckinIdentityAllocator(t *testing.T) {
	character := peerVisibilityCharacter("CheckinAllocator", 0x01030ef1, 0x02040ef1, 1100, 2100, 0, 101, 201)
	character.Inventory = []inventory.ItemInstance{{ID: 1, Vnum: 27002, Count: 1, Slot: 0}, {ID: ^uint64(0), Vnum: 27002, Count: 1, Slot: 1}}
	character.Equipment = []inventory.ItemInstance{{ID: 2, Vnum: 11581, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotBody}}
	runtime := player.NewRuntime(character, player.SessionLink{})
	item := inventory.ItemInstance{ID: 3, Vnum: 27001, Count: 1, Slot: 5}
	cells := map[uint8]inventory.ItemInstance{0: {ID: 3, Vnum: 27002, Count: 1, Slot: 0}, 1: {ID: 5, Vnum: 27002, Count: 1, Slot: 1}}
	before := runtime.LiveCharacter()
	got, ok := safeboxCheckinItemForStorage(runtime, item, cells)
	if !ok || got.ID != 4 {
		t.Fatalf("lowest free identity got=%+v ok=%v, want 4", got, ok)
	}
	if !reflect.DeepEqual(runtime.LiveCharacter(), before) || cells[0].ID != 3 {
		t.Fatal("allocator mutated inputs")
	}
	if got := lowestFreeSafeboxCheckinID(map[uint64]bool{1: true, 2: true, 3: true}, 3); got != 0 {
		t.Fatalf("exhaustion returned %d", got)
	}
	if got := lowestFreeSafeboxCheckinID(map[uint64]bool{1: true, 3: true}, 3); got != 2 {
		t.Fatalf("gap returned %d", got)
	}
}

func TestSafeboxStoresStillRejectRepeatedIdentityWithinCharacter(t *testing.T) {
	cells := map[uint8]inventory.ItemInstance{0: {ID: 1, Vnum: 27001, Count: 1, Slot: 0}, 1: {ID: 1, Vnum: 27002, Count: 1, Slot: 1}}
	if _, err := safeboxstore.ReplaceCharacterCells(safeboxstore.Snapshot{}, "owner", 1, cells); !errors.Is(err, safeboxstore.ErrInvalidSnapshot) {
		t.Fatalf("safebox duplicate error=%v", err)
	}
	if _, err := safeboxstore.ReplaceMallCharacterCells(safeboxstore.MallSnapshot{}, "owner", 1, cells); !errors.Is(err, safeboxstore.ErrInvalidSnapshot) {
		t.Fatalf("mall duplicate error=%v", err)
	}
}

func TestGameRuntimeSafeboxCheckinAfterCheckinAndMailGrantReusesIdentity(t *testing.T) {
	sockets := inventory.SocketValues{11, 0, -3}
	attributes := inventory.AttributeValues{{Type: 4, Value: 55}}
	initial := inventory.ItemInstance{ID: 1, Vnum: 27001, Count: 2, Slot: 5, Sockets: &sockets, Attributes: &attributes}
	run := newReusedIdentityRun(t, reusedIdentityStorageSafebox, 190, []inventory.ItemInstance{initial}, nil, nil)
	run.open()
	assertCheckinReusedIdentityFrames(t, checkinReusedIdentity(t, run, 0, 5), 0, 5, 27001, 2)
	if grant := run.chat("/mail_grant 27001"); len(grant) == 0 {
		t.Fatal("mail grant emitted no frames")
	}
	granted := run.character()
	if len(granted.Inventory) != 1 || granted.Inventory[0].ID != 1 || granted.Inventory[0].Vnum != 27001 || granted.Inventory[0].Count != 1 {
		t.Fatalf("scenario requires reused identity 1: %+v", granted.Inventory)
	}
	before := run.cells()
	if len(before) != 1 || before[0].ID != 1 || before[0].Count != 2 {
		t.Fatalf("initial stored cell: %+v", before)
	}
	slot := uint16(granted.Inventory[0].Slot)
	assertCheckinReusedIdentityFrames(t, checkinReusedIdentity(t, run, 1, slot), 1, slot, 27001, 1)
	if len(run.live()) != 0 || len(run.character().Inventory) != 0 {
		t.Fatalf("second stack still in inventory: live=%+v persisted=%+v", run.live(), run.character().Inventory)
	}
	file, ok := run.safebox.(*safeboxstore.FileStore)
	if !ok {
		t.Fatalf("expected file store, got %T", run.safebox)
	}
	snapshot, err := safeboxstore.NewFileStore(file.Path()).Load()
	if err != nil {
		t.Fatalf("reload safebox: %v", err)
	}
	cells := safeboxstore.CharacterCells(snapshot, run.login, run.owner.ID)
	wantSecond := granted.Inventory[0]
	wantSecond.ID = 2
	wantSecond.Slot = 1
	if len(cells) != 2 || !reflect.DeepEqual(cells[0], before[0]) || !reflect.DeepEqual(cells[1], wantSecond) {
		t.Fatalf("reloaded cells=%+v, want first=%+v second=%+v", cells, before[0], wantSecond)
	}
	reopen := run.open()
	if len(reopen) != 4 {
		t.Fatalf("reopen frames=%d, want size, money and two cells", len(reopen))
	}
	seen := map[uint16]itemproto.SetPacket{}
	for _, raw := range reopen {
		frame := decodeSingleFrame(t, raw)
		if frame.Header == itemproto.HeaderSafeboxSet {
			set, err := itemproto.DecodeSafeboxSet(frame)
			if err != nil {
				t.Fatalf("reopen set: %v", err)
			}
			seen[set.Position.Cell] = set
		}
	}
	if len(seen) != 2 || seen[0].Vnum != 27001 || seen[0].Count != 2 || seen[0].Sockets != [3]int32(sockets) || seen[0].Attributes[0].Type != 4 || seen[0].Attributes[0].Value != 55 || seen[1].Vnum != 27001 || seen[1].Count != 1 {
		t.Fatalf("reopened cells: %+v", seen)
	}
}
