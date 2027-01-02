package minimal

import (
	"reflect"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
)

// safeboxMoveWantFrame describes one expected storage frame of an accepted
// SAFEBOX_ITEM_MOVE: a cell removal (del) or a cell refresh (set).
type safeboxMoveWantFrame struct {
	del   bool
	cell  uint16
	count uint8
}

func safeboxItemMoveFromRun(r *reusedIdentityRun, source uint16, destination uint16, count uint8) [][]byte {
	r.t.Helper()
	raw := itemproto.EncodeClientSafeboxItemMove(itemproto.ClientSafeboxItemMovePacket{
		Source:      itemproto.InventoryPosition(source),
		Destination: itemproto.InventoryPosition(destination),
		Count:       count,
	})
	out, err := r.flow.HandleClientFrame(decodeSingleFrame(r.t, raw))
	if err != nil {
		r.t.Fatalf("safebox item move %d->%d count %d: %v", source, destination, count, err)
	}
	return out
}

func assertSafeboxMoveWriteFailureFrames(t *testing.T, out [][]byte, vnum uint32, want []safeboxMoveWantFrame) {
	t.Helper()
	if len(out) != len(want) {
		t.Fatalf("accepted move emitted %d frames, want %d", len(out), len(want))
	}
	for i, w := range want {
		position := itemproto.Position{WindowType: itemproto.WindowSafebox, Cell: w.cell}
		raw := decodeSingleFrame(t, out[i])
		if w.del {
			del, err := itemproto.DecodeSafeboxDel(raw)
			if err != nil || del.Position != position {
				t.Fatalf("frame %d: want SAFEBOX_DEL %+v, got %+v err=%v", i, position, del.Position, err)
			}
			continue
		}
		set, err := itemproto.DecodeSafeboxSet(raw)
		if err != nil || set.Position != position || set.Vnum != vnum || set.Count != w.count {
			t.Fatalf("frame %d: want SAFEBOX_SET %+v vnum %d count %d, got %+v err=%v", i, position, vnum, w.count, set, err)
		}
	}
}

func TestGameRuntimeSafeboxItemMoveRestoresOnStorageWriteFailure(t *testing.T) {
	const vnum = uint32(27001)
	scenarios := []struct {
		name        string
		cells       map[uint8]inventory.ItemInstance
		destination uint16
		count       uint8
		wantCells   map[uint8]inventory.ItemInstance
		wantFrames  []safeboxMoveWantFrame
		// repeatRejected is true when the source cell is emptied by the move,
		// so sending the same request again must be refused.
		repeatRejected bool
	}{
		{
			name:        "whole stack to empty cell",
			cells:       map[uint8]inventory.ItemInstance{0: {ID: 9, Vnum: vnum, Count: 3, Slot: 0}},
			destination: 1,
			count:       0,
			wantCells:   map[uint8]inventory.ItemInstance{1: {ID: 9, Vnum: vnum, Count: 3, Slot: 1}},
			wantFrames:  []safeboxMoveWantFrame{{del: true, cell: 0}, {cell: 1, count: 3}},

			repeatRejected: true,
		},
		{
			name: "whole stack merges into compatible cell",
			cells: map[uint8]inventory.ItemInstance{
				0: {ID: 9, Vnum: vnum, Count: 3, Slot: 0},
				1: {ID: 10, Vnum: vnum, Count: 4, Slot: 1},
			},
			destination: 1,
			count:       0,
			wantCells:   map[uint8]inventory.ItemInstance{1: {ID: 10, Vnum: vnum, Count: 7, Slot: 1}},
			wantFrames:  []safeboxMoveWantFrame{{del: true, cell: 0}, {cell: 1, count: 7}},

			repeatRejected: true,
		},
		{
			// Inventory holds identity 30, worn equipment 50 and another cell 70:
			// the split identity must be the highest of all three plus one.
			name: "partial split to empty cell uses highest identity plus one",
			cells: map[uint8]inventory.ItemInstance{
				0: {ID: 9, Vnum: vnum, Count: 5, Slot: 0},
				2: {ID: 70, Vnum: 27002, Count: 1, Slot: 2},
			},
			destination: 1,
			count:       2,
			wantCells: map[uint8]inventory.ItemInstance{
				0: {ID: 9, Vnum: vnum, Count: 3, Slot: 0},
				1: {ID: 71, Vnum: vnum, Count: 2, Slot: 1},
				2: {ID: 70, Vnum: 27002, Count: 1, Slot: 2},
			},
			wantFrames: []safeboxMoveWantFrame{{cell: 0, count: 3}, {cell: 1, count: 2}},
		},
		{
			name: "partial merge into compatible cell",
			cells: map[uint8]inventory.ItemInstance{
				0: {ID: 9, Vnum: vnum, Count: 5, Slot: 0},
				1: {ID: 10, Vnum: vnum, Count: 4, Slot: 1},
			},
			destination: 1,
			count:       2,
			wantCells: map[uint8]inventory.ItemInstance{
				0: {ID: 9, Vnum: vnum, Count: 3, Slot: 0},
				1: {ID: 10, Vnum: vnum, Count: 6, Slot: 1},
			},
			wantFrames: []safeboxMoveWantFrame{{cell: 0, count: 3}, {cell: 1, count: 6}},
		},
	}

	for i, scenario := range scenarios {
		tc, seed := scenario, uint32(300+i)
		t.Run(tc.name, func(t *testing.T) {
			carried := []inventory.ItemInstance{{ID: 30, Vnum: 27002, Count: 1, Slot: 0}}
			worn := []inventory.ItemInstance{{ID: 50, Vnum: 11581, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotBody}}
			run := newReusedIdentityRun(t, reusedIdentityStorageSafebox, seed, carried, worn, tc.cells)
			run.open()
			beforeLive := run.live()
			beforeCells := run.cells()
			beforeCharacter := run.character()
			if !sameReusedIdentityCells(beforeCells, tc.cells) {
				t.Fatalf("seeded cells %+v want %+v", beforeCells, tc.cells)
			}

			run.failWrites("storage write")
			failed := safeboxItemMoveFromRun(run, 0, tc.destination, tc.count)
			run.restoreWrites()
			if len(failed) != 0 {
				t.Fatalf("move with failing safebox save emitted %d frames, want 0", len(failed))
			}
			if queued := flushServerFrames(t, run.flow); len(queued) != 0 {
				t.Fatalf("move with failing safebox save queued %d frames", len(queued))
			}
			if got := run.cells(); !sameReusedIdentityCells(got, beforeCells) {
				t.Fatalf("failed save changed reloaded cells: got %+v want %+v", got, beforeCells)
			}
			if got := run.live(); !sameExchangeInventory(got, beforeLive) {
				t.Fatalf("failed save changed live inventory: got %+v want %+v", got, beforeLive)
			}
			if got := run.character(); !reflect.DeepEqual(got, beforeCharacter) {
				t.Fatalf("failed save changed persisted character: got %+v want %+v", got, beforeCharacter)
			}

			retry := safeboxItemMoveFromRun(run, 0, tc.destination, tc.count)
			assertSafeboxMoveWriteFailureFrames(t, retry, vnum, tc.wantFrames)
			if queued := flushServerFrames(t, run.flow); len(queued) != 0 {
				t.Fatalf("accepted retry queued %d extra frames", len(queued))
			}
			if got := run.cells(); !sameReusedIdentityCells(got, tc.wantCells) {
				t.Fatalf("reloaded cells after retry: got %+v want %+v", got, tc.wantCells)
			}
			if got := run.live(); !sameExchangeInventory(got, beforeLive) {
				t.Fatalf("retry changed live inventory: got %+v want %+v", got, beforeLive)
			}
			if got := run.character(); !reflect.DeepEqual(got, beforeCharacter) {
				t.Fatalf("retry changed persisted character: got %+v want %+v", got, beforeCharacter)
			}
			if tc.repeatRejected {
				if again := safeboxItemMoveFromRun(run, 0, tc.destination, tc.count); len(again) != 0 {
					t.Fatalf("repeated move after acceptance emitted %d frames, want 0", len(again))
				}
				if got := run.cells(); !sameReusedIdentityCells(got, tc.wantCells) {
					t.Fatalf("repeated move changed cells: got %+v want %+v", got, tc.wantCells)
				}
			}
		})
	}
}
