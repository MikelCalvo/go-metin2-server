package worldruntime

import (
	"reflect"
	"testing"
)

func TestGroundSectorKindsAndRelocation(t *testing.T) {
	r := NewEntityRegistry()
	p := r.RegisterPlayer(entityRegistryCharacter("GroundCollision", 0x02040101, 1, -1, 0))
	vid := uint32(p.Entity.ID)
	old := SectorKey{MapIndex: 1, SX: -1}
	next := SectorKey{MapIndex: 42, SX: -1}
	r.SetGroundSector(vid, NewPosition(0, -1, 0))
	r.SetGroundSector(vid, NewPosition(0, -1, 0))
	if got := r.SectorGroundVIDs(old); !reflect.DeepEqual(got, []uint32{vid}) {
		t.Fatalf("ground: %v", got)
	}
	ids := r.maps.SectorEntityIDs(old)
	if !reflect.DeepEqual(ids, []uint64{p.Entity.ID}) {
		t.Fatalf("entity collision: %v", ids)
	}
	r.SetGroundSector(vid, NewPosition(42, -1, 0))
	if len(r.SectorGroundVIDs(old)) != 0 || !reflect.DeepEqual(r.SectorGroundVIDs(next), []uint32{vid}) {
		t.Fatal("ground transfer produced ghost")
	}
	if _, ok := r.Remove(p.Entity.ID); !ok {
		t.Fatal("remove player")
	}
	if !reflect.DeepEqual(r.SectorGroundVIDs(next), []uint32{vid}) {
		t.Fatal("player removal removed ground")
	}
	r.RemoveGroundSector(vid)
	if len(r.SectorGroundVIDs(next)) != 0 || len(r.maps.sectorByKey) != 0 || len(r.maps.sectorByEntityID) != 0 {
		t.Fatal("ground removal left bucket")
	}
}
