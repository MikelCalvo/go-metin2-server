package minimal

import (
	"reflect"
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

func TestGroundSectorLifecycle(t *testing.T) {
	r := newSharedWorldRegistry()
	owner := peerVisibilityCharacter("SectorOwner", 0x01030185, 0x02040185, -1, -201, 0, 101, 201)
	ownerID, _ := r.Join(owner, newPendingServerFrames(), nil)
	const vid uint32 = 0x07000093
	item := inventory.ItemInstance{ID: 0x30010093, Vnum: 27001, Count: 1}
	key := worldruntime.SectorKey{MapIndex: 1, SX: -1, SY: -2}
	check := func(want []uint32) {
		t.Helper()
		if got := r.entities.SectorGroundVIDs(key); !reflect.DeepEqual(got, want) {
			t.Fatalf("sector got %v want %v", got, want)
		}
	}
	if !r.RegisterGroundItem(ownerID, "sector-owner", owner, vid, item) {
		t.Fatal("register")
	}
	check([]uint32{vid})
	if r.RegisterGroundItem(ownerID, "sector-owner", owner, vid, item) {
		t.Fatal("duplicate accepted")
	}
	check([]uint32{vid})
	if got := r.entities.SectorGroundVIDs(worldruntime.SectorKey{MapIndex: 42, SX: -1, SY: -2}); len(got) != 0 {
		t.Fatalf("other map: %v", got)
	}
	snapshot := r.DurableGroundItemSnapshot()
	if !r.RemoveGroundItem(ownerID, owner, vid) {
		t.Fatal("pickup removal")
	}
	check(nil)
	if err := r.RestorePersistedGroundItems(snapshot.GroundItems); err != nil {
		t.Fatal(err)
	}
	check([]uint32{vid})
	if err := r.RestorePersistedGroundItems(snapshot.GroundItems); err == nil {
		t.Fatal("duplicate restore accepted")
	}
	check([]uint32{vid})
	r.ClearPersistedGroundItems()
	check(nil)
	if err := r.RestorePersistedGroundItems(snapshot.GroundItems); err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	r.now = func() time.Time { return time.Now().Add(24 * time.Hour) }
	r.flushDueGroundItemDespawnsLocked()
	r.mu.Unlock()
	check(nil)
}
