package worldruntime

import (
	"reflect"
	"sort"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
)

// Reverse membership is needed so repairing each entity does not scan every sector.
func TestSectorReverseMembershipRepair(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	if !reflect.ValueOf(index).Elem().FieldByName("sectorByEntityID").IsValid() {
		t.Fatal("missing per-entity reverse sector membership")
	}
	player := newPlayerEntity(1, entityRegistryCharacter("Alpha", 0x02040101, 1, -1, -201))
	if !index.Register(player) {
		t.Fatal("register player")
	}
	old := SectorKeyForPosition(player.Position(), sectorOccupancySize)
	stale := NewPosition(42, 900, 100)
	staleKey := SectorKeyForPosition(stale, sectorOccupancySize)
	// Model duplicate indexed entries and a coincident static membership.
	index.addSectorPresenceLocked(player.Entity.ID, stale, sectorPlayer)
	index.addSectorPresenceLocked(player.Entity.ID, stale, sectorStatic)
	delete(index.byMapIndex, uint32(1))
	index.PlayerCharacters(1)
	if got := index.SectorEntityIDs(old); !reflect.DeepEqual(got, []uint64{1}) {
		t.Fatalf("repair did not restore canonical sector: %v", got)
	}
	if flags := index.sectorByKey[staleKey][1]; flags != sectorStatic {
		t.Fatalf("repair must prune only player ghost, got flags %d", flags)
	}
	if _, ok := index.Remove(1); !ok {
		t.Fatal("remove player")
	}
	if len(index.SectorEntityIDs(old)) != 0 || index.sectorByKey[staleKey][1] != sectorStatic {
		t.Fatal("removal left a player ghost or erased static membership")
	}
	index.removeSectorPresenceLocked(1, sectorStatic)
	if len(index.sectorByKey) != 0 || len(index.sectorByEntityID) != 0 {
		t.Fatalf("sector membership not pruned: forward=%v reverse=%v", index.sectorByKey, index.sectorByEntityID)
	}
}

func TestSectorStaticRepairAndMissingBucket(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	actor := StaticEntity{Entity: Entity{ID: 2, Kind: EntityKindStaticActor, Name: "Guard"}, Position: NewPosition(1, -1, -201), RaceNum: 20300}
	if !index.RegisterStatic(actor) {
		t.Fatal("register actor")
	}
	original := SectorKeyForPosition(actor.Position, sectorOccupancySize)
	duplicate := NewPosition(42, 900, 100)
	index.addSectorPresenceLocked(2, duplicate, sectorStatic)
	delete(index.staticByMapIndex, uint32(1))
	index.StaticActors(1)
	if got := index.SectorEntityIDs(original); !reflect.DeepEqual(got, []uint64{2}) {
		t.Fatalf("static repair lost canonical sector: %v", got)
	}
	if got := index.SectorEntityIDs(SectorKeyForPosition(duplicate, sectorOccupancySize)); len(got) != 0 {
		t.Fatalf("static repair left duplicate: %v", got)
	}
	// The reverse entry is still cleared even when its forward bucket vanished.
	delete(index.sectorByKey, original)
	if _, ok := index.RemoveStatic(2); !ok {
		t.Fatal("remove actor")
	}
	if len(index.sectorByEntityID) != 0 || len(index.sectorByKey) != 0 {
		t.Fatalf("stale membership after removal: %v %v", index.sectorByEntityID, index.sectorByKey)
	}
}

func TestSectorOccupancyLifecycle(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	player := newPlayerEntity(1, entityRegistryCharacter("Alpha", 0x02040101, 0, -1, -201))
	actor := StaticEntity{Entity: Entity{ID: 2, Kind: EntityKindStaticActor, Name: "Guard"}, Position: NewPosition(1, -1, -201), RaceNum: 20300}
	check := func(want map[SectorKey][]uint64) {
		t.Helper()
		field := reflect.ValueOf(index).Elem().FieldByName("sectorByKey")
		if !field.IsValid() {
			t.Fatal("missing maintained sector occupancy index")
		}
		got := make(map[SectorKey][]uint64)
		for _, key := range field.MapKeys() {
			k := SectorKey{MapIndex: uint32(key.FieldByName("MapIndex").Uint()), SX: int32(key.FieldByName("SX").Int()), SY: int32(key.FieldByName("SY").Int())}
			bucket := field.MapIndex(key)
			for _, id := range bucket.MapKeys() {
				got[k] = append(got[k], id.Uint())
			}
			sort.Slice(got[k], func(i, j int) bool { return got[k][i] < got[k][j] })
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("sector occupancy got %v want %v", got, want)
		}
		for key, ids := range want {
			copyIDs := index.SectorEntityIDs(key)
			if !reflect.DeepEqual(copyIDs, ids) {
				t.Fatalf("sector lookup %v got %v want %v", key, copyIDs, ids)
			}
			copyIDs[0] = 999
			if !reflect.DeepEqual(index.SectorEntityIDs(key), ids) {
				t.Fatal("lookup leaked internal state")
			}
		}
	}
	if !index.Register(player) || !index.RegisterStatic(actor) {
		t.Fatal("registration failed")
	}
	check(map[SectorKey][]uint64{{MapIndex: 1, SX: -1, SY: -2}: {1, 2}})
	player.Character.X = 0
	if !index.Update(player) || !index.Update(player) {
		t.Fatal("player edge update failed")
	}
	check(map[SectorKey][]uint64{{MapIndex: 1, SX: 0, SY: -2}: {1}, {MapIndex: 1, SX: -1, SY: -2}: {2}})
	player.Character.MapIndex = 42
	actor.Position = NewPosition(42, 0, -201)
	if !index.Update(player) || !index.UpdateStatic(actor) {
		t.Fatal("transfer failed")
	}
	check(map[SectorKey][]uint64{{MapIndex: 42, SX: 0, SY: -2}: {1, 2}})
	if len(index.Snapshot()) != 1 {
		t.Fatal("map occupancy changed")
	}
	if _, ok := index.Remove(1); !ok {
		t.Fatal("player removal failed")
	}
	check(map[SectorKey][]uint64{{MapIndex: 42, SX: 0, SY: -2}: {2}})
	if _, ok := index.RemoveStatic(2); !ok {
		t.Fatal("actor removal failed")
	}
	check(map[SectorKey][]uint64{})
}

func TestMapIndexRegistersPlayersIntoEffectiveMapBuckets(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	alpha := newPlayerEntity(1, entityRegistryCharacter("Alpha", 0x02040101, 0, 1100, 2100))
	bravo := newPlayerEntity(2, entityRegistryCharacter("Bravo", 0x02040102, 42, 1300, 2300))

	if !index.Register(alpha) || !index.Register(bravo) {
		t.Fatal("expected map-index registration to succeed")
	}

	bootstrapCharacters := index.PlayerCharacters(0)
	if len(bootstrapCharacters) != 1 || bootstrapCharacters[0].Name != "Alpha" || bootstrapCharacters[0].MapIndex != 0 {
		t.Fatalf("expected Alpha in the effective bootstrap bucket, got %+v", bootstrapCharacters)
	}
	map42Characters := index.PlayerCharacters(42)
	if len(map42Characters) != 1 || map42Characters[0].Name != "Bravo" {
		t.Fatalf("expected Bravo in map 42 bucket, got %+v", map42Characters)
	}
}

func TestMapIndexUpdateMovesPlayersBetweenMapBuckets(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	alpha := newPlayerEntity(1, entityRegistryCharacter("Alpha", 0x02040101, 1, 1100, 2100))
	if !index.Register(alpha) {
		t.Fatal("expected map-index registration to succeed")
	}

	moved := alpha
	moved.Character.MapIndex = 42
	moved.Character.X = 1700
	moved.Character.Y = 2800
	if !index.Update(moved) {
		t.Fatal("expected map-index update to succeed")
	}

	if bootstrapCharacters := index.PlayerCharacters(1); len(bootstrapCharacters) != 0 {
		t.Fatalf("expected bootstrap bucket to be empty after move, got %+v", bootstrapCharacters)
	}
	map42Characters := index.PlayerCharacters(42)
	if len(map42Characters) != 1 || map42Characters[0].Name != "Alpha" || map42Characters[0].X != 1700 || map42Characters[0].Y != 2800 {
		t.Fatalf("expected moved Alpha in map 42 bucket, got %+v", map42Characters)
	}
}

func TestMapIndexUpdateRepairsEntityIndexWhenMapBucketSurvives(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	alpha := newPlayerEntity(7, entityRegistryCharacter("Alpha", 0x02040101, 42, 1100, 2100))
	if !index.Register(alpha) {
		t.Fatal("expected map-index registration to succeed")
	}
	delete(index.byEntityID, alpha.Entity.ID)

	updated := alpha
	updated.Character.MapIndex = 99
	updated.Character.X = 1700
	updated.Character.Y = 2800
	if !index.Update(updated) {
		t.Fatal("expected player update to repair surviving map-bucket ownership")
	}

	if characters := index.PlayerCharacters(42); len(characters) != 0 {
		t.Fatalf("expected old map player bucket to be empty after repaired update, got %+v", characters)
	}
	characters := index.PlayerCharacters(99)
	if len(characters) != 1 || characters[0].Name != "Alpha" || characters[0].X != 1700 || characters[0].Y != 2800 {
		t.Fatalf("expected updated Alpha in new map bucket after repair, got %+v", characters)
	}
	stored, ok := index.byEntityID[alpha.Entity.ID]
	if !ok || stored.Character.MapIndex != 99 || stored.Character.X != 1700 || stored.Character.Y != 2800 {
		t.Fatalf("expected repaired entity index to point at updated player, got entity=%+v ok=%v", stored, ok)
	}
}

func TestMapIndexUpdatePrunesDuplicatePlayerMapBuckets(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	alpha := newPlayerEntity(7, entityRegistryCharacter("Alpha", 0x02040101, 42, 1100, 2100))
	if !index.Register(alpha) {
		t.Fatal("expected map-index registration to succeed")
	}
	stale := alpha
	stale.Character.MapIndex = 77
	stale.Character.X = 9999
	stale.Character.Y = 8888
	index.byMapIndex[77] = map[uint64]PlayerEntity{alpha.Entity.ID: stale}

	updated := alpha
	updated.Character.MapIndex = 99
	updated.Character.X = 1700
	updated.Character.Y = 2800
	if !index.Update(updated) {
		t.Fatal("expected player update to prune duplicate map-bucket ownership")
	}

	if characters := index.PlayerCharacters(42); len(characters) != 0 {
		t.Fatalf("expected old map player bucket to be empty after update, got %+v", characters)
	}
	if characters := index.PlayerCharacters(77); len(characters) != 0 {
		t.Fatalf("expected duplicate stale player bucket to be pruned after update, got %+v", characters)
	}
	characters := index.PlayerCharacters(99)
	if len(characters) != 1 || characters[0].Name != "Alpha" || characters[0].X != 1700 || characters[0].Y != 2800 {
		t.Fatalf("expected updated Alpha only in map 99 bucket, got %+v", characters)
	}
}

func TestMapIndexUpdateRejectsStaticBucketCollisionWhenStaticEntityIndexMissing(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	alpha := newPlayerEntity(15, entityRegistryCharacter("Alpha", 0x02040101, 42, 1100, 2100))
	if !index.Register(alpha) {
		t.Fatal("expected player registration to succeed")
	}
	actor := StaticEntity{Entity: Entity{ID: alpha.Entity.ID, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(77, 1700, 2800), RaceNum: 20300}
	index.staticByMapIndex[77] = map[uint64]StaticEntity{actor.Entity.ID: actor}

	updated := alpha
	updated.Character.MapIndex = 99
	updated.Character.X = 1900
	updated.Character.Y = 3000
	if index.Update(updated) {
		t.Fatal("expected player update to reject surviving static actor map-bucket ownership")
	}

	characters := index.PlayerCharacters(42)
	if len(characters) != 1 || characters[0].Name != "Alpha" || characters[0].MapIndex != 42 {
		t.Fatalf("expected original player map bucket to remain after rejected update, got %+v", characters)
	}
	actors := index.StaticActors(77)
	if len(actors) != 1 || actors[0].Entity.ID != actor.Entity.ID || actors[0].Entity.Name != "VillageGuard" {
		t.Fatalf("expected surviving static actor map bucket to remain after rejected player update, got %+v", actors)
	}
	if characters := index.PlayerCharacters(99); len(characters) != 0 {
		t.Fatalf("expected rejected player update not to insert destination bucket, got %+v", characters)
	}
}

func TestMapIndexUpdateRejectsStaticEntityIndexCollisionWhenStaticMapBucketMissing(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	alpha := newPlayerEntity(16, entityRegistryCharacter("Alpha", 0x02040101, 42, 1100, 2100))
	if !index.Register(alpha) {
		t.Fatal("expected player registration to succeed")
	}
	actor := StaticEntity{Entity: Entity{ID: alpha.Entity.ID, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(77, 1700, 2800), RaceNum: 20300}
	index.staticByEntityID[actor.Entity.ID] = actor

	updated := alpha
	updated.Character.MapIndex = 99
	updated.Character.X = 1900
	updated.Character.Y = 3000
	if index.Update(updated) {
		t.Fatal("expected player update to reject surviving static actor entity-index ownership")
	}

	characters := index.PlayerCharacters(42)
	if len(characters) != 1 || characters[0].Name != "Alpha" || characters[0].MapIndex != 42 {
		t.Fatalf("expected original player map bucket to remain after rejected entity-index update, got %+v", characters)
	}
	if stored, ok := index.StaticActor(actor.Entity.ID); !ok || stored.Entity.Name != "VillageGuard" {
		t.Fatalf("expected static actor entity index to remain after rejected player update, got actor=%+v ok=%v", stored, ok)
	}
	if characters := index.PlayerCharacters(99); len(characters) != 0 {
		t.Fatalf("expected rejected player update not to insert destination bucket, got %+v", characters)
	}
}

func TestMapIndexRemoveClearsOccupancy(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	alpha := newPlayerEntity(1, entityRegistryCharacter("Alpha", 0x02040101, 1, 1100, 2100))
	if !index.Register(alpha) {
		t.Fatal("expected map-index registration to succeed")
	}

	removed, ok := index.Remove(alpha.Entity.ID)
	if !ok || removed.Entity.ID != alpha.Entity.ID {
		t.Fatalf("expected remove to return Alpha, got entity=%+v ok=%v", removed, ok)
	}
	if bootstrapCharacters := index.PlayerCharacters(1); len(bootstrapCharacters) != 0 {
		t.Fatalf("expected bootstrap bucket to be empty after removal, got %+v", bootstrapCharacters)
	}
	if snapshots := index.Snapshot(); len(snapshots) != 0 {
		t.Fatalf("expected no map snapshots after removal, got %+v", snapshots)
	}
}

func TestMapIndexRemoveClearsMapBucketWhenEntityIndexAlreadyMissing(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	alpha := newPlayerEntity(7, entityRegistryCharacter("Alpha", 0x02040101, 42, 1100, 2100))
	if !index.Register(alpha) {
		t.Fatal("expected map-index registration to succeed")
	}
	delete(index.byEntityID, alpha.Entity.ID)

	removed, ok := index.Remove(alpha.Entity.ID)
	if !ok || removed.Entity.ID != alpha.Entity.ID {
		t.Fatalf("expected tolerant removal after entity-index loss, got entity=%+v ok=%v", removed, ok)
	}
	if characters := index.PlayerCharacters(42); len(characters) != 0 {
		t.Fatalf("expected player map bucket to be cleared after tolerant removal, got %+v", characters)
	}
	if _, ok := index.effectiveMapByEntityID[alpha.Entity.ID]; ok {
		t.Fatal("expected effective map index entry to be cleared after tolerant removal")
	}
	if snapshots := index.Snapshot(); len(snapshots) != 0 {
		t.Fatalf("expected no map snapshots after tolerant player removal, got %+v", snapshots)
	}
}

func TestMapIndexRemoveUsesEffectiveMapAndClearsDuplicateMapOnlyPlayerBuckets(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	stale := newPlayerEntity(27, entityRegistryCharacter("StaleAlpha", 0x02040101, 42, 1100, 2100))
	current := stale
	current.Character = entityRegistryCharacter("Alpha", 0x02040111, 77, 1700, 2800)
	current.Entity.Name = current.Character.Name
	current.Entity.VID = current.Character.VID
	index.effectiveMapByEntityID[stale.Entity.ID] = 77
	index.byMapIndex[42] = map[uint64]PlayerEntity{stale.Entity.ID: stale}
	index.byMapIndex[77] = map[uint64]PlayerEntity{stale.Entity.ID: current}

	removed, ok := index.Remove(stale.Entity.ID)
	if !ok || removed.Entity.ID != stale.Entity.ID || removed.Entity.Name != "Alpha" || removed.Character.MapIndex != 77 || removed.Character.X != 1700 || removed.Character.Y != 2800 {
		t.Fatalf("expected removal to return remembered effective-map player, got entity=%+v ok=%v", removed, ok)
	}
	if characters := index.PlayerCharacters(42); len(characters) != 0 {
		t.Fatalf("expected stale source player bucket to be cleared after duplicate map-only removal, got %+v", characters)
	}
	if characters := index.PlayerCharacters(77); len(characters) != 0 {
		t.Fatalf("expected effective player bucket to be cleared after duplicate map-only removal, got %+v", characters)
	}
	if _, ok := index.effectiveMapByEntityID[stale.Entity.ID]; ok {
		t.Fatal("expected effective map memory to be cleared after duplicate map-only removal")
	}
	if snapshots := index.Snapshot(); len(snapshots) != 0 {
		t.Fatalf("expected no map snapshots after duplicate map-only player removal, got %+v", snapshots)
	}
}

func TestMapIndexRemoveClearsEntityIndexWhenMapBucketAlreadyMissing(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	alpha := newPlayerEntity(8, entityRegistryCharacter("Alpha", 0x02040101, 42, 1100, 2100))
	if !index.Register(alpha) {
		t.Fatal("expected map-index registration to succeed")
	}
	delete(index.byMapIndex, uint32(42))

	removed, ok := index.Remove(alpha.Entity.ID)
	if !ok || removed.Entity.ID != alpha.Entity.ID {
		t.Fatalf("expected tolerant removal after map-bucket loss, got entity=%+v ok=%v", removed, ok)
	}
	if _, ok := index.byEntityID[alpha.Entity.ID]; ok {
		t.Fatal("expected entity index entry to be cleared after tolerant removal")
	}
	if _, ok := index.effectiveMapByEntityID[alpha.Entity.ID]; ok {
		t.Fatal("expected effective map index entry to be cleared after tolerant removal")
	}
	if snapshots := index.Snapshot(); len(snapshots) != 0 {
		t.Fatalf("expected no map snapshots after tolerant player removal, got %+v", snapshots)
	}
}

func TestMapIndexRegisterClearsStaleMapBucketsForSameEntityID(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	stale := newPlayerEntity(13, entityRegistryCharacter("StaleAlpha", 0x02040101, 42, 1100, 2100))
	index.byMapIndex[42] = map[uint64]PlayerEntity{stale.Entity.ID: stale}

	registered := newPlayerEntity(stale.Entity.ID, entityRegistryCharacter("Alpha", 0x02040101, 77, 1700, 2800))
	if !index.Register(registered) {
		t.Fatal("expected player registration to clear stale map-bucket ownership")
	}

	if characters := index.PlayerCharacters(42); len(characters) != 0 {
		t.Fatalf("expected stale player map bucket to be cleared after registration, got %+v", characters)
	}
	characters := index.PlayerCharacters(77)
	if len(characters) != 1 || characters[0].Name != "Alpha" || characters[0].MapIndex != 77 {
		t.Fatalf("expected registered player only in map 77 bucket, got %+v", characters)
	}
}

func TestMapIndexPlayerLookupPrunesDuplicateStaleMapBuckets(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	stale := newPlayerEntity(14, entityRegistryCharacter("StaleAlpha", 0x02040101, 42, 1100, 2100))
	current := stale
	current.Character = entityRegistryCharacter("Alpha", 0x02040101, 77, 1700, 2800)
	current.Entity.Name = current.Character.Name
	index.byEntityID[stale.Entity.ID] = current
	index.effectiveMapByEntityID[stale.Entity.ID] = 77
	index.byMapIndex[42] = map[uint64]PlayerEntity{stale.Entity.ID: stale}
	index.byMapIndex[77] = map[uint64]PlayerEntity{stale.Entity.ID: current}

	lookup, ok := index.Player(stale.Entity.ID)
	if !ok || lookup.Entity.Name != "Alpha" || lookup.Character.MapIndex != 77 {
		t.Fatalf("expected current player lookup, got player=%+v ok=%v", lookup, ok)
	}
	if characters := index.PlayerCharacters(42); len(characters) != 0 {
		t.Fatalf("expected stale player map bucket to be pruned after lookup, got %+v", characters)
	}
	characters := index.PlayerCharacters(77)
	if len(characters) != 1 || characters[0].Name != "Alpha" || characters[0].MapIndex != 77 {
		t.Fatalf("expected current map bucket to remain after lookup prune, got %+v", characters)
	}
}

func TestMapIndexPlayerByVIDPrunesStaleAliasForSurvivingPlayer(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	stale := newPlayerEntity(16, entityRegistryCharacter("StaleAlpha", 0x02040101, 42, 1100, 2100))
	current := stale
	current.Character = entityRegistryCharacter("Alpha", 0x02040111, 77, 1700, 2800)
	current.Entity.VID = current.Character.VID
	current.Entity.Name = current.Character.Name
	index.byEntityID[stale.Entity.ID] = current
	index.effectiveMapByEntityID[stale.Entity.ID] = 77
	index.byMapIndex[42] = map[uint64]PlayerEntity{stale.Entity.ID: stale}
	index.byMapIndex[77] = map[uint64]PlayerEntity{stale.Entity.ID: current}

	if lookup, ok := index.PlayerByVID(stale.Entity.VID); ok {
		t.Fatalf("expected stale player VID alias to fail closed, got player=%+v", lookup)
	}
	if characters := index.PlayerCharacters(42); len(characters) != 0 {
		t.Fatalf("expected stale player map bucket to be pruned after old VID lookup, got %+v", characters)
	}
	lookup, ok := index.PlayerByVID(current.Entity.VID)
	if !ok || lookup.Entity.Name != "Alpha" || lookup.Character.MapIndex != 77 {
		t.Fatalf("expected current player VID lookup to remain intact, got player=%+v ok=%v", lookup, ok)
	}
	characters := index.PlayerCharacters(77)
	if len(characters) != 1 || characters[0].Name != "Alpha" || characters[0].VID != current.Entity.VID {
		t.Fatalf("expected current player map bucket to remain after old VID prune, got %+v", characters)
	}
}

func TestMapIndexPlayerByNamePrunesStaleAliasForSurvivingPlayer(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	stale := newPlayerEntity(17, entityRegistryCharacter("StaleAlpha", 0x02040101, 42, 1100, 2100))
	current := stale
	current.Character = entityRegistryCharacter("Alpha", 0x02040101, 77, 1700, 2800)
	current.Entity.Name = current.Character.Name
	index.byEntityID[stale.Entity.ID] = current
	index.effectiveMapByEntityID[stale.Entity.ID] = 77
	index.byMapIndex[42] = map[uint64]PlayerEntity{stale.Entity.ID: stale}
	index.byMapIndex[77] = map[uint64]PlayerEntity{stale.Entity.ID: current}

	if lookup, ok := index.PlayerByName(stale.Entity.Name); ok {
		t.Fatalf("expected stale player name alias to fail closed, got player=%+v", lookup)
	}
	if characters := index.PlayerCharacters(42); len(characters) != 0 {
		t.Fatalf("expected stale player map bucket to be pruned after old name lookup, got %+v", characters)
	}
	lookup, ok := index.PlayerByName(current.Entity.Name)
	if !ok || lookup.Entity.Name != "Alpha" || lookup.Character.MapIndex != 77 {
		t.Fatalf("expected current player name lookup to remain intact, got player=%+v ok=%v", lookup, ok)
	}
	characters := index.PlayerCharacters(77)
	if len(characters) != 1 || characters[0].Name != "Alpha" || characters[0].VID != current.Entity.VID {
		t.Fatalf("expected current player map bucket to remain after old name prune, got %+v", characters)
	}
}

func TestMapIndexPlayerLookupUsesSurvivingEffectiveMapForDuplicateMapOnlyBuckets(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	stale := newPlayerEntity(23, entityRegistryCharacter("Alpha", 0x02040101, 42, 1100, 2100))
	stale.Character.MapIndex = 77
	current := stale
	current.Character = entityRegistryCharacter("Alpha", 0x02040101, 77, 1700, 2800)
	current.Entity.Name = current.Character.Name
	current.Entity.VID = current.Character.VID
	index.effectiveMapByEntityID[stale.Entity.ID] = 77
	index.byMapIndex[42] = map[uint64]PlayerEntity{stale.Entity.ID: stale}
	index.byMapIndex[77] = map[uint64]PlayerEntity{stale.Entity.ID: current}

	lookup, ok := index.Player(stale.Entity.ID)
	if !ok || lookup.Entity.ID != stale.Entity.ID || lookup.Character.MapIndex != 77 || lookup.Character.X != 1700 || lookup.Character.Y != 2800 {
		t.Fatalf("expected entity lookup to use surviving effective-map bucket, got player=%+v ok=%v", lookup, ok)
	}
	if characters := index.PlayerCharacters(42); len(characters) != 0 {
		t.Fatalf("expected stale map-only player bucket to be pruned after entity lookup, got %+v", characters)
	}
	characters := index.PlayerCharacters(77)
	if len(characters) != 1 || characters[0].Name != "Alpha" || characters[0].MapIndex != 77 || characters[0].X != 1700 || characters[0].Y != 2800 {
		t.Fatalf("expected current map-only player bucket to remain after entity lookup, got %+v", characters)
	}
}

func TestMapIndexPlayerByVIDPrunesDuplicateMapOnlyBuckets(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	stale := newPlayerEntity(24, entityRegistryCharacter("StaleAlpha", 0x02040101, 42, 1100, 2100))
	stale.Character.MapIndex = 77
	current := stale
	current.Character = entityRegistryCharacter("Alpha", 0x02040111, 77, 1700, 2800)
	current.Entity.Name = current.Character.Name
	current.Entity.VID = current.Character.VID
	index.byMapIndex[42] = map[uint64]PlayerEntity{stale.Entity.ID: stale}
	index.byMapIndex[77] = map[uint64]PlayerEntity{stale.Entity.ID: current}

	lookup, ok := index.PlayerByVID(current.Entity.VID)
	if !ok || lookup.Entity.ID != current.Entity.ID || lookup.Entity.Name != "Alpha" || lookup.Character.MapIndex != 77 {
		t.Fatalf("expected current map-only player VID lookup, got player=%+v ok=%v", lookup, ok)
	}
	if characters := index.PlayerCharacters(42); len(characters) != 0 {
		t.Fatalf("expected stale map-only player bucket to be pruned after VID lookup, got %+v", characters)
	}
	characters := index.PlayerCharacters(77)
	if len(characters) != 1 || characters[0].Name != "Alpha" || characters[0].VID != current.Entity.VID {
		t.Fatalf("expected current map-only player bucket to remain after VID lookup, got %+v", characters)
	}
}

func TestMapIndexPlayerByNamePrunesDuplicateMapOnlyBuckets(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	stale := newPlayerEntity(25, entityRegistryCharacter("StaleAlpha", 0x02040101, 42, 1100, 2100))
	stale.Character.MapIndex = 77
	current := stale
	current.Character = entityRegistryCharacter("Alpha", 0x02040111, 77, 1700, 2800)
	current.Entity.Name = current.Character.Name
	current.Entity.VID = current.Character.VID
	index.byMapIndex[42] = map[uint64]PlayerEntity{stale.Entity.ID: stale}
	index.byMapIndex[77] = map[uint64]PlayerEntity{stale.Entity.ID: current}

	lookup, ok := index.PlayerByName(current.Entity.Name)
	if !ok || lookup.Entity.ID != current.Entity.ID || lookup.Entity.VID != current.Entity.VID || lookup.Character.MapIndex != 77 {
		t.Fatalf("expected current map-only player name lookup, got player=%+v ok=%v", lookup, ok)
	}
	if characters := index.PlayerCharacters(42); len(characters) != 0 {
		t.Fatalf("expected stale map-only player bucket to be pruned after exact-name lookup, got %+v", characters)
	}
	characters := index.PlayerCharacters(77)
	if len(characters) != 1 || characters[0].Name != "Alpha" || characters[0].VID != current.Entity.VID {
		t.Fatalf("expected current map-only player bucket to remain after exact-name lookup, got %+v", characters)
	}
}

func TestMapIndexPlayerCharactersPrunesDuplicateCanonicalMapBucketsUsingEffectiveIndex(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	stale := newPlayerEntity(26, entityRegistryCharacter("StaleAlpha", 0x02040101, 42, 1100, 2100))
	current := stale
	current.Character = entityRegistryCharacter("Alpha", 0x02040111, 77, 1700, 2800)
	current.Entity.Name = current.Character.Name
	current.Entity.VID = current.Character.VID
	index.effectiveMapByEntityID[stale.Entity.ID] = 77
	index.byMapIndex[42] = map[uint64]PlayerEntity{stale.Entity.ID: stale}
	index.byMapIndex[77] = map[uint64]PlayerEntity{stale.Entity.ID: current}

	if characters := index.PlayerCharacters(42); len(characters) != 0 {
		t.Fatalf("expected stale canonical player bucket to be pruned from map 42, got %+v", characters)
	}
	characters := index.PlayerCharacters(77)
	if len(characters) != 1 || characters[0].Name != "Alpha" || characters[0].VID != current.Entity.VID || characters[0].MapIndex != 77 {
		t.Fatalf("expected effective-index player bucket to remain on map 77, got %+v", characters)
	}
}

func TestMapIndexPlayerCharactersPrunesDuplicateStaleMapBuckets(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	stale := newPlayerEntity(18, entityRegistryCharacter("StaleAlpha", 0x02040101, 42, 1100, 2100))
	current := stale
	current.Character = entityRegistryCharacter("Alpha", 0x02040101, 77, 1700, 2800)
	current.Entity.Name = current.Character.Name
	index.byEntityID[stale.Entity.ID] = current
	index.effectiveMapByEntityID[stale.Entity.ID] = 77
	index.byMapIndex[42] = map[uint64]PlayerEntity{stale.Entity.ID: stale}
	index.byMapIndex[77] = map[uint64]PlayerEntity{stale.Entity.ID: current}

	if characters := index.PlayerCharacters(42); len(characters) != 0 {
		t.Fatalf("expected direct player map reader to prune stale bucket, got %+v", characters)
	}
	characters := index.PlayerCharacters(77)
	if len(characters) != 1 || characters[0].Name != "Alpha" || characters[0].MapIndex != 77 {
		t.Fatalf("expected direct player map reader to keep current bucket, got %+v", characters)
	}
}

func TestMapIndexPlayerCharactersRepairsMisplacedMapBucketPresence(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	alpha := newPlayerEntity(19, entityRegistryCharacter("Alpha", 0x02040101, 77, 1700, 2800))
	index.effectiveMapByEntityID[alpha.Entity.ID] = 42
	index.byMapIndex[42] = map[uint64]PlayerEntity{alpha.Entity.ID: alpha}

	if characters := index.PlayerCharacters(42); len(characters) != 0 {
		t.Fatalf("expected misplaced player bucket on map 42 to be pruned, got %+v", characters)
	}
	characters := index.PlayerCharacters(77)
	if len(characters) != 1 || characters[0].Name != "Alpha" || characters[0].MapIndex != 77 || characters[0].X != 1700 || characters[0].Y != 2800 {
		t.Fatalf("expected misplaced player bucket to be repaired into map 77, got %+v", characters)
	}
	if effective := index.effectiveMapByEntityID[alpha.Entity.ID]; effective != 77 {
		t.Fatalf("expected effective map index to be repaired to 77, got %d", effective)
	}
}

func TestMapIndexPlayerLookupRepairsMisplacedMapBucketPresence(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	alpha := newPlayerEntity(21, entityRegistryCharacter("Alpha", 0x02040101, 77, 1700, 2800))
	index.byMapIndex[42] = map[uint64]PlayerEntity{alpha.Entity.ID: alpha}

	lookup, ok := index.PlayerByVID(alpha.Entity.VID)
	if !ok || lookup.Entity.ID != alpha.Entity.ID || lookup.Character.MapIndex != 77 {
		t.Fatalf("expected player VID lookup through misplaced bucket to succeed, got player=%+v ok=%v", lookup, ok)
	}
	if characters := index.PlayerCharacters(42); len(characters) != 0 {
		t.Fatalf("expected player VID lookup to prune stale source bucket, got %+v", characters)
	}
	characters := index.PlayerCharacters(77)
	if len(characters) != 1 || characters[0].Name != "Alpha" {
		t.Fatalf("expected player VID lookup to repair destination bucket, got %+v", characters)
	}
}

func TestMapIndexAllPlayersIncludesMapOnlyPresence(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	alpha := newPlayerEntity(22, entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	if !index.Register(alpha) {
		t.Fatal("expected player registration to succeed")
	}
	delete(index.byEntityID, alpha.Entity.ID)
	delete(index.effectiveMapByEntityID, alpha.Entity.ID)

	players := index.AllPlayers()
	if len(players) != 1 || players[0].Entity.ID != alpha.Entity.ID || players[0].Entity.Name != "Alpha" || players[0].Character.MapIndex != 42 {
		t.Fatalf("expected all-player snapshot to include surviving map-only player, got %+v", players)
	}
	players[0].Character.Name = "Mutated"
	lookup, ok := index.Player(alpha.Entity.ID)
	if !ok || lookup.Entity.Name != "Alpha" || lookup.Character.Name != "Alpha" {
		t.Fatalf("expected all-player snapshot to be cloned from map-index state, got player=%+v ok=%v", lookup, ok)
	}
}

func TestMapIndexRegisterRejectsStaticBucketCollisionWhenStaticEntityIndexMissing(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	actor := StaticEntity{Entity: Entity{ID: 14, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	index.staticByMapIndex[42] = map[uint64]StaticEntity{actor.Entity.ID: actor}

	player := newPlayerEntity(actor.Entity.ID, entityRegistryCharacter("Alpha", 0x02040101, 77, 900, 1200))
	if index.Register(player) {
		t.Fatal("expected player registration to reject surviving static actor map-bucket ownership")
	}

	actors := index.StaticActors(42)
	if len(actors) != 1 || actors[0].Entity.ID != actor.Entity.ID || actors[0].Entity.Name != "VillageGuard" {
		t.Fatalf("expected original static actor map bucket to remain after rejected player registration, got %+v", actors)
	}
	if characters := index.PlayerCharacters(77); len(characters) != 0 {
		t.Fatalf("expected no player to be inserted after rejected collision, got %+v", characters)
	}
}

func TestMapIndexRegisterRejectsMismatchedEntityAndCharacterVID(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	player := newPlayerEntity(17, entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	player.Entity.VID = 0x02040999

	if index.Register(player) {
		t.Fatal("expected map index to reject mismatched entity and character VIDs")
	}
	if characters := index.PlayerCharacters(42); len(characters) != 0 {
		t.Fatalf("expected mismatched player not to enter map occupancy, got %+v", characters)
	}
	if lookup, ok := index.PlayerByVID(player.Entity.VID); ok {
		t.Fatalf("expected mismatched player entity VID not to be indexed, got %+v", lookup)
	}
}

func TestMapIndexUpdateRejectsMismatchedEntityAndCharacterVID(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	player := newPlayerEntity(18, entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	if !index.Register(player) {
		t.Fatal("expected initial player registration to succeed")
	}

	updated := player
	updated.Entity.VID = 0x02040999
	updated.Character.X = 1900
	if index.Update(updated) {
		t.Fatal("expected map index update to reject mismatched entity and character VIDs")
	}
	characters := index.PlayerCharacters(42)
	if len(characters) != 1 || characters[0].VID != player.Character.VID || characters[0].X != 1700 {
		t.Fatalf("expected original map occupancy to remain after rejected VID mismatch, got %+v", characters)
	}
	if lookup, ok := index.PlayerByVID(updated.Entity.VID); ok {
		t.Fatalf("expected rejected mismatched VID not to be indexed, got %+v", lookup)
	}
}

func TestMapIndexRegisterRejectsStaticEntityIndexCollisionWhenStaticMapBucketMissing(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	actor := StaticEntity{Entity: Entity{ID: 15, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	index.staticByEntityID[actor.Entity.ID] = actor

	player := newPlayerEntity(actor.Entity.ID, entityRegistryCharacter("Alpha", 0x02040101, 77, 900, 1200))
	if index.Register(player) {
		t.Fatal("expected player registration to reject surviving static actor entity-index ownership")
	}

	if stored, ok := index.StaticActor(actor.Entity.ID); !ok || stored.Entity.Name != "VillageGuard" {
		t.Fatalf("expected original static actor entity index to remain after rejected player registration, got actor=%+v ok=%v", stored, ok)
	}
	if characters := index.PlayerCharacters(77); len(characters) != 0 {
		t.Fatalf("expected no player to be inserted after rejected entity-index collision, got %+v", characters)
	}
}

func TestMapIndexRegisterRejectsPlayerVisibilityVIDCollisionWithStaticActor(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	actor := StaticEntity{Entity: Entity{ID: 7, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	if !index.RegisterStatic(actor) {
		t.Fatal("expected static actor registration to succeed")
	}

	player := newPlayerEntity(99, entityRegistryCharacter("Alpha", uint32(actor.Entity.ID), 77, 900, 1200))
	if index.Register(player) {
		t.Fatal("expected player registration to reject a static actor visibility-VID collision")
	}
	if actors := index.StaticActors(42); len(actors) != 1 || actors[0].Entity.ID != actor.Entity.ID || actors[0].Entity.Name != "VillageGuard" {
		t.Fatalf("expected original static actor to remain after rejected player visibility collision, got %+v", actors)
	}
	if characters := index.PlayerCharacters(77); len(characters) != 0 {
		t.Fatalf("expected rejected player not to enter destination map, got %+v", characters)
	}
}

func TestMapIndexRegisterStaticRejectsPlayerVisibilityVIDCollision(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	player := newPlayerEntity(99, entityRegistryCharacter("Alpha", 7, 42, 1100, 2100))
	if !index.Register(player) {
		t.Fatal("expected player registration to succeed")
	}

	actor := StaticEntity{Entity: Entity{ID: uint64(player.Entity.VID), Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(77, 900, 1200), RaceNum: 20300}
	if index.RegisterStatic(actor) {
		t.Fatal("expected static actor registration to reject a player visibility-VID collision")
	}
	if characters := index.PlayerCharacters(42); len(characters) != 1 || characters[0].Name != "Alpha" {
		t.Fatalf("expected original player to remain after rejected static visibility collision, got %+v", characters)
	}
	if actors := index.StaticActors(77); len(actors) != 0 {
		t.Fatalf("expected rejected static actor not to enter destination map, got %+v", actors)
	}
}

func TestMapIndexRegisterStaticRejectsInvalidStaticActorName(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	actor := StaticEntity{Entity: Entity{ID: 7, Kind: EntityKindStaticActor, Name: string([]byte{'B', 'a', 'd', 0xff})}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}

	if index.RegisterStatic(actor) {
		t.Fatal("expected static actor with invalid UTF-8 name to fail closed")
	}
	if actors := index.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected rejected static actor name not to enter map presence, got %+v", actors)
	}
}

func TestMapIndexUpdateStaticRejectsInvalidStaticActorName(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	actor := StaticEntity{Entity: Entity{ID: 8, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	if !index.RegisterStatic(actor) {
		t.Fatal("expected static actor registration to succeed")
	}

	updated := actor
	updated.Entity.Name = string([]byte{'B', 'a', 'd', 0xff})
	updated.Position = NewPosition(99, 900, 1200)
	if index.UpdateStatic(updated) {
		t.Fatal("expected invalid UTF-8 static actor name update to fail closed")
	}
	actors := index.StaticActors(42)
	if len(actors) != 1 || actors[0].Entity.Name != "VillageGuard" || actors[0].Position != actor.Position {
		t.Fatalf("expected rejected name update to preserve original map presence, got %+v", actors)
	}
	if actors := index.StaticActors(99); len(actors) != 0 {
		t.Fatalf("expected rejected name update not to insert destination map presence, got %+v", actors)
	}
}

func TestMapIndexUpdateStaticRejectsExplicitEntityVID(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	actor := StaticEntity{Entity: Entity{ID: 8, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	if !index.RegisterStatic(actor) {
		t.Fatal("expected static actor registration to succeed")
	}

	updated := actor
	updated.Entity.VID = 0x02040108
	updated.Entity.Name = "VillageGuardMoved"
	updated.Position = NewPosition(99, 900, 1200)
	if index.UpdateStatic(updated) {
		t.Fatal("expected static actor update with explicit entity VID to fail closed")
	}
	actors := index.StaticActors(42)
	if len(actors) != 1 || actors[0].Entity.Name != "VillageGuard" || actors[0].Entity.VID != 0 || actors[0].Position != actor.Position {
		t.Fatalf("expected original map presence to remain after rejected explicit VID update, got %+v", actors)
	}
	if actors := index.StaticActors(99); len(actors) != 0 {
		t.Fatalf("expected rejected explicit VID update not to insert destination map presence, got %+v", actors)
	}
}

func TestMapIndexUpdateRejectsPlayerVisibilityVIDCollisionWithStaticActor(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	player := newPlayerEntity(99, entityRegistryCharacter("Alpha", 0x02040177, 42, 1100, 2100))
	if !index.Register(player) {
		t.Fatal("expected player registration to succeed")
	}
	actor := StaticEntity{Entity: Entity{ID: 0x02040188, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(77, 1700, 2800), RaceNum: 20300}
	if !index.RegisterStatic(actor) {
		t.Fatal("expected static actor registration to succeed")
	}

	updated := player
	updated.Entity.VID = uint32(actor.Entity.ID)
	updated.Character = entityRegistryCharacter("Alpha", uint32(actor.Entity.ID), 42, 1200, 2200)
	if index.Update(updated) {
		t.Fatal("expected player update to reject a static actor visibility-VID collision")
	}
	characters := index.PlayerCharacters(42)
	if len(characters) != 1 || characters[0].VID != player.Entity.VID || characters[0].X != 1100 || characters[0].Y != 2100 {
		t.Fatalf("expected original player map presence to remain after rejected visible-ID update, got %+v", characters)
	}
	if actors := index.StaticActors(77); len(actors) != 1 || actors[0].Entity.ID != actor.Entity.ID {
		t.Fatalf("expected static actor to remain after rejected player visible-ID update, got %+v", actors)
	}
}

func TestMapIndexUpdateStaticRejectsPlayerVisibilityVIDCollision(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	actor := StaticEntity{Entity: Entity{ID: 0x02040101, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	if !index.RegisterStatic(actor) {
		t.Fatal("expected static actor registration to succeed")
	}
	player := newPlayerEntity(99, entityRegistryCharacter("MapOnlyAlpha", uint32(actor.Entity.ID), 77, 1100, 2100))
	index.byMapIndex[77] = map[uint64]PlayerEntity{player.Entity.ID: player}

	updated := actor
	updated.Entity.Name = "MovedGuard"
	updated.Position = NewPosition(99, 900, 1200)
	if index.UpdateStatic(updated) {
		t.Fatal("expected static actor update to reject a player visibility-VID collision")
	}
	if actorLookup, ok := index.StaticActor(actor.Entity.ID); !ok || actorLookup.Entity.Name != "VillageGuard" || actorLookup.Position.MapIndex != 42 {
		t.Fatalf("expected original static actor entity lookup to remain after rejected visible-ID update, got actor=%+v ok=%v", actorLookup, ok)
	}
	if actors := index.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected direct static actor reader to suppress map presence while player visible-ID collision survives, got %+v", actors)
	}
	characters := index.PlayerCharacters(77)
	if len(characters) != 1 || characters[0].Name != "MapOnlyAlpha" {
		t.Fatalf("expected player map presence to remain after rejected static visible-ID update, got %+v", characters)
	}
	if actors := index.StaticActors(99); len(actors) != 0 {
		t.Fatalf("expected rejected static update not to insert destination map presence, got %+v", actors)
	}
}

func TestMapIndexPlayerByVIDRejectsStaticActorVisibilityVIDCollision(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	player := newPlayerEntity(16, entityRegistryCharacter("Alpha", 0x02040101, 42, 1100, 2100))
	actor := StaticEntity{Entity: Entity{ID: uint64(player.Entity.VID), Kind: EntityKindStaticActor, Name: "MapOnlyGuard"}, Position: NewPosition(77, 1700, 2800), RaceNum: 20300}
	index.byEntityID[player.Entity.ID] = player
	index.staticByMapIndex[77] = map[uint64]StaticEntity{actor.Entity.ID: actor}

	if lookup, ok := index.PlayerByVID(player.Entity.VID); ok {
		t.Fatalf("expected player visible-ID lookup to fail closed over static actor visibility collision, got %+v", lookup)
	}
	if lookup, ok := index.Player(player.Entity.ID); !ok || lookup.Entity.Name != "Alpha" {
		t.Fatalf("expected primary player lookup to remain available, got player=%+v ok=%v", lookup, ok)
	}
}

func TestMapIndexStaticActorByVIDRejectsPlayerVisibilityVIDCollision(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	actor := StaticEntity{Entity: Entity{ID: 0x02040101, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	player := newPlayerEntity(17, entityRegistryCharacter("MapOnlyAlpha", uint32(actor.Entity.ID), 77, 1100, 2100))
	index.staticByEntityID[actor.Entity.ID] = actor
	index.byMapIndex[77] = map[uint64]PlayerEntity{player.Entity.ID: player}

	if lookup, ok := index.StaticActorByVID(uint32(actor.Entity.ID)); ok {
		t.Fatalf("expected static actor visible-ID lookup to fail closed over player visibility collision, got %+v", lookup)
	}
	if lookup, ok := index.StaticActor(actor.Entity.ID); !ok || lookup.Entity.Name != "VillageGuard" {
		t.Fatalf("expected primary static actor lookup to remain available, got actor=%+v ok=%v", lookup, ok)
	}
}

func TestMapIndexSnapshotDoesNotRepairPlayerPrimaryOverStaticVisibilityVIDCollision(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	player := newPlayerEntity(16, entityRegistryCharacter("Alpha", 0x02040101, 42, 1100, 2100))
	actor := StaticEntity{Entity: Entity{ID: uint64(player.Entity.VID), Kind: EntityKindStaticActor, Name: "MapOnlyGuard"}, Position: NewPosition(77, 1700, 2800), RaceNum: 20300}
	index.byEntityID[player.Entity.ID] = player
	index.staticByMapIndex[77] = map[uint64]StaticEntity{actor.Entity.ID: actor}

	if characters := index.PlayerCharacters(42); len(characters) != 0 {
		t.Fatalf("expected direct player reader not to rebuild over static actor visibility-VID collision, got %+v", characters)
	}
	actors := index.StaticActors(77)
	if len(actors) != 1 || actors[0].Entity.Name != "MapOnlyGuard" {
		t.Fatalf("expected direct static reader to preserve static map presence, got %+v", actors)
	}
	snapshots := index.Snapshot()
	if len(snapshots) != 1 || snapshots[0].MapIndex != 77 || len(snapshots[0].Characters) != 0 || len(snapshots[0].StaticActors) != 1 || snapshots[0].StaticActors[0].Entity.Name != "MapOnlyGuard" {
		t.Fatalf("expected visible-ID collision snapshot to preserve only static map presence, got %+v", snapshots)
	}
	if playerLookup, ok := index.Player(player.Entity.ID); !ok || playerLookup.Entity.Name != "Alpha" {
		t.Fatalf("expected player entity lookup to remain available without rebuilding map presence, got player=%+v ok=%v", playerLookup, ok)
	}
}

func TestMapIndexSnapshotSuppressesExistingPlayerBucketOverStaticVisibilityVIDCollision(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	player := newPlayerEntity(16, entityRegistryCharacter("Alpha", 0x02040101, 42, 1100, 2100))
	if !index.Register(player) {
		t.Fatal("expected player registration to succeed")
	}
	actor := StaticEntity{Entity: Entity{ID: uint64(player.Entity.VID), Kind: EntityKindStaticActor, Name: "MapOnlyGuard"}, Position: NewPosition(77, 1700, 2800), RaceNum: 20300}
	index.staticByMapIndex[77] = map[uint64]StaticEntity{actor.Entity.ID: actor}

	if characters := index.PlayerCharacters(42); len(characters) != 0 {
		t.Fatalf("expected direct player reader to suppress existing player bucket over static actor visibility-VID collision, got %+v", characters)
	}
	actors := index.StaticActors(77)
	if len(actors) != 1 || actors[0].Entity.Name != "MapOnlyGuard" {
		t.Fatalf("expected direct static reader to preserve static map presence, got %+v", actors)
	}
	snapshots := index.Snapshot()
	if len(snapshots) != 1 || snapshots[0].MapIndex != 77 || len(snapshots[0].Characters) != 0 || len(snapshots[0].StaticActors) != 1 || snapshots[0].StaticActors[0].Entity.Name != "MapOnlyGuard" {
		t.Fatalf("expected snapshot to suppress existing player bucket and preserve only static map presence, got %+v", snapshots)
	}
	if playerLookup, ok := index.Player(player.Entity.ID); !ok || playerLookup.Entity.Name != "Alpha" {
		t.Fatalf("expected player entity lookup to remain available, got player=%+v ok=%v", playerLookup, ok)
	}
}

func TestMapIndexSnapshotSuppressesMapOnlyVisibilityVIDCollision(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	player := newPlayerEntity(99, entityRegistryCharacter("MapOnlyAlpha", 0x02040101, 42, 1100, 2100))
	actor := StaticEntity{Entity: Entity{ID: uint64(player.Entity.VID), Kind: EntityKindStaticActor, Name: "MapOnlyGuard"}, Position: NewPosition(77, 1700, 2800), RaceNum: 20300}
	index.byMapIndex[42] = map[uint64]PlayerEntity{player.Entity.ID: player}
	index.staticByMapIndex[77] = map[uint64]StaticEntity{actor.Entity.ID: actor}

	if characters := index.PlayerCharacters(42); len(characters) != 0 {
		t.Fatalf("expected direct player reader to suppress map-only player over static actor visibility-VID collision, got %+v", characters)
	}
	if actors := index.StaticActors(77); len(actors) != 0 {
		t.Fatalf("expected direct static reader to suppress map-only actor over player visibility-VID collision, got %+v", actors)
	}
	if players := index.AllPlayers(); len(players) != 0 {
		t.Fatalf("expected all-player reader to suppress map-only visible-ID collision, got %+v", players)
	}
	if actors := index.AllStaticActors(); len(actors) != 0 {
		t.Fatalf("expected all-static reader to suppress map-only visible-ID collision, got %+v", actors)
	}
	if snapshots := index.Snapshot(); len(snapshots) != 0 {
		t.Fatalf("expected map snapshot to suppress ambiguous map-only visible-ID collision, got %+v", snapshots)
	}
}

func TestMapIndexSnapshotSuppressesMapOnlyEntityIDCollision(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	player := newPlayerEntity(32, entityRegistryCharacter("MapOnlyAlpha", 0x02040101, 42, 1100, 2100))
	actor := StaticEntity{Entity: Entity{ID: player.Entity.ID, Kind: EntityKindStaticActor, Name: "MapOnlyGuard"}, Position: NewPosition(77, 1700, 2800), RaceNum: 20300}
	index.byMapIndex[42] = map[uint64]PlayerEntity{player.Entity.ID: player}
	index.staticByMapIndex[77] = map[uint64]StaticEntity{actor.Entity.ID: actor}

	if characters := index.PlayerCharacters(42); len(characters) != 0 {
		t.Fatalf("expected direct player reader to suppress map-only player over static actor entity-ID collision, got %+v", characters)
	}
	if actors := index.StaticActors(77); len(actors) != 0 {
		t.Fatalf("expected direct static reader to suppress map-only actor over player entity-ID collision, got %+v", actors)
	}
	if players := index.AllPlayers(); len(players) != 0 {
		t.Fatalf("expected all-player reader to suppress map-only entity-ID collision, got %+v", players)
	}
	if actors := index.AllStaticActors(); len(actors) != 0 {
		t.Fatalf("expected all-static reader to suppress map-only entity-ID collision, got %+v", actors)
	}
	if snapshots := index.Snapshot(); len(snapshots) != 0 {
		t.Fatalf("expected map snapshot to suppress ambiguous map-only entity-ID collision, got %+v", snapshots)
	}
}

func TestMapIndexSnapshotDoesNotRepairStaticPrimaryOverPlayerVisibilityVIDCollision(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	actor := StaticEntity{Entity: Entity{ID: 0x02040101, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	player := newPlayerEntity(17, entityRegistryCharacter("MapOnlyAlpha", uint32(actor.Entity.ID), 77, 1100, 2100))
	index.staticByEntityID[actor.Entity.ID] = actor
	index.byMapIndex[77] = map[uint64]PlayerEntity{player.Entity.ID: player}

	if actors := index.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected direct static reader not to rebuild over player visibility-VID collision, got %+v", actors)
	}
	characters := index.PlayerCharacters(77)
	if len(characters) != 1 || characters[0].Name != "MapOnlyAlpha" {
		t.Fatalf("expected direct player reader to preserve player map presence, got %+v", characters)
	}
	snapshots := index.Snapshot()
	if len(snapshots) != 1 || snapshots[0].MapIndex != 77 || len(snapshots[0].Characters) != 1 || snapshots[0].Characters[0].Name != "MapOnlyAlpha" || len(snapshots[0].StaticActors) != 0 {
		t.Fatalf("expected visible-ID collision snapshot to preserve only player map presence, got %+v", snapshots)
	}
	if actorLookup, ok := index.StaticActor(actor.Entity.ID); !ok || actorLookup.Entity.Name != "VillageGuard" {
		t.Fatalf("expected static entity lookup to remain available without rebuilding map presence, got actor=%+v ok=%v", actorLookup, ok)
	}
}

func TestMapIndexSnapshotDoesNotRepairPlayerPrimaryOverStaticMapPresenceCollision(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	player := newPlayerEntity(16, entityRegistryCharacter("Alpha", 0x02040101, 42, 1100, 2100))
	actor := StaticEntity{Entity: Entity{ID: player.Entity.ID, Kind: EntityKindStaticActor, Name: "MapOnlyGuard"}, Position: NewPosition(77, 1700, 2800), RaceNum: 20300}
	index.byEntityID[player.Entity.ID] = player
	index.staticByMapIndex[77] = map[uint64]StaticEntity{actor.Entity.ID: actor}

	if characters := index.PlayerCharacters(42); len(characters) != 0 {
		t.Fatalf("expected direct player reader not to rebuild over static map presence collision, got %+v", characters)
	}
	actors := index.StaticActors(77)
	if len(actors) != 1 || actors[0].Entity.Name != "MapOnlyGuard" {
		t.Fatalf("expected direct static reader to preserve static map presence, got %+v", actors)
	}
	snapshots := index.Snapshot()
	if len(snapshots) != 1 || snapshots[0].MapIndex != 77 || len(snapshots[0].Characters) != 0 || len(snapshots[0].StaticActors) != 1 || snapshots[0].StaticActors[0].Entity.Name != "MapOnlyGuard" {
		t.Fatalf("expected cross-kind collision snapshot to preserve only static map presence, got %+v", snapshots)
	}
	playerLookup, ok := index.Player(player.Entity.ID)
	if !ok || playerLookup.Entity.Name != "Alpha" {
		t.Fatalf("expected player entity lookup to remain available without rebuilding map presence, got player=%+v ok=%v", playerLookup, ok)
	}
	actors = index.StaticActors(77)
	if len(actors) != 1 || actors[0].Entity.Name != "MapOnlyGuard" {
		t.Fatalf("expected static map presence to remain after rejected player repair, got %+v", actors)
	}
}

func TestMapIndexSnapshotDoesNotRepairStaticPrimaryOverPlayerMapPresenceCollision(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	actor := StaticEntity{Entity: Entity{ID: 17, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	player := newPlayerEntity(actor.Entity.ID, entityRegistryCharacter("MapOnlyAlpha", 0x02040101, 77, 1100, 2100))
	index.staticByEntityID[actor.Entity.ID] = actor
	index.byMapIndex[77] = map[uint64]PlayerEntity{player.Entity.ID: player}

	if actors := index.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected direct static reader not to rebuild over player map presence collision, got %+v", actors)
	}
	characters := index.PlayerCharacters(77)
	if len(characters) != 1 || characters[0].Name != "MapOnlyAlpha" {
		t.Fatalf("expected direct player reader to preserve player map presence, got %+v", characters)
	}
	snapshots := index.Snapshot()
	if len(snapshots) != 1 || snapshots[0].MapIndex != 77 || len(snapshots[0].Characters) != 1 || snapshots[0].Characters[0].Name != "MapOnlyAlpha" || len(snapshots[0].StaticActors) != 0 {
		t.Fatalf("expected cross-kind collision snapshot to preserve only player map presence, got %+v", snapshots)
	}
	actorLookup, ok := index.StaticActor(actor.Entity.ID)
	if !ok || actorLookup.Entity.Name != "VillageGuard" {
		t.Fatalf("expected static entity lookup to remain available without rebuilding map presence, got actor=%+v ok=%v", actorLookup, ok)
	}
	characters = index.PlayerCharacters(77)
	if len(characters) != 1 || characters[0].Name != "MapOnlyAlpha" {
		t.Fatalf("expected player map presence to remain after rejected static repair, got %+v", characters)
	}
}

func TestMapIndexSnapshotPrunesDuplicatePlayerMapBuckets(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	stale := newPlayerEntity(14, entityRegistryCharacter("StaleAlpha", 0x02040101, 42, 1100, 2100))
	current := stale
	current.Character = entityRegistryCharacter("Alpha", 0x02040101, 77, 1700, 2800)
	current.Entity.Name = current.Character.Name
	index.byEntityID[stale.Entity.ID] = current
	index.effectiveMapByEntityID[stale.Entity.ID] = 77
	index.byMapIndex[42] = map[uint64]PlayerEntity{stale.Entity.ID: stale}
	index.byMapIndex[77] = map[uint64]PlayerEntity{stale.Entity.ID: current}

	snapshots := index.Snapshot()
	if len(snapshots) != 1 || snapshots[0].MapIndex != 77 || len(snapshots[0].Characters) != 1 || snapshots[0].Characters[0].Name != "Alpha" {
		t.Fatalf("expected map snapshot to prune stale player bucket and keep only current map 77, got %+v", snapshots)
	}
	if characters := index.PlayerCharacters(42); len(characters) != 0 {
		t.Fatalf("expected snapshot to prune stale player bucket from map 42, got %+v", characters)
	}
	characters := index.PlayerCharacters(77)
	if len(characters) != 1 || characters[0].Name != "Alpha" || characters[0].MapIndex != 77 {
		t.Fatalf("expected current player bucket to remain after snapshot repair, got %+v", characters)
	}
}

func TestMapIndexSnapshotPrunesDuplicateStaticActorMapBuckets(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	stale := StaticEntity{Entity: Entity{ID: 14, Kind: EntityKindStaticActor, Name: "StaleGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	current := stale
	current.Entity.Name = "VillageGuard"
	current.Position = NewPosition(77, 900, 1200)
	index.staticByEntityID[stale.Entity.ID] = current
	index.staticByMapIndex[42] = map[uint64]StaticEntity{stale.Entity.ID: stale}
	index.staticByMapIndex[77] = map[uint64]StaticEntity{stale.Entity.ID: current}

	snapshots := index.Snapshot()
	if len(snapshots) != 1 || snapshots[0].MapIndex != 77 || len(snapshots[0].StaticActors) != 1 || snapshots[0].StaticActors[0].Entity.Name != "VillageGuard" {
		t.Fatalf("expected map snapshot to prune stale static actor bucket and keep only current map 77, got %+v", snapshots)
	}
	if actors := index.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected snapshot to prune stale static actor bucket from map 42, got %+v", actors)
	}
	actors := index.StaticActors(77)
	if len(actors) != 1 || actors[0].Entity.Name != "VillageGuard" || actors[0].Position.MapIndex != 77 {
		t.Fatalf("expected current static actor bucket to remain after snapshot repair, got %+v", actors)
	}
}

func TestMapIndexSnapshotUsesEffectiveMapForDuplicateMapOnlyStaticBuckets(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	stale := StaticEntity{Entity: Entity{ID: 26, Kind: EntityKindStaticActor, Name: "StaleGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	current := stale
	current.Entity.Name = "VillageGuard"
	current.Position = NewPosition(77, 900, 1200)
	current.RaceNum = 20301
	index.effectiveStaticMapByEntityID[stale.Entity.ID] = 77
	index.staticByMapIndex[42] = map[uint64]StaticEntity{stale.Entity.ID: stale}
	index.staticByMapIndex[77] = map[uint64]StaticEntity{stale.Entity.ID: current}

	snapshots := index.Snapshot()
	if len(snapshots) != 1 || snapshots[0].MapIndex != 77 || len(snapshots[0].StaticActors) != 1 {
		t.Fatalf("expected map snapshot to keep only the remembered effective-map static bucket, got %+v", snapshots)
	}
	actor := snapshots[0].StaticActors[0]
	if actor.Entity.ID != stale.Entity.ID || actor.Entity.Name != "VillageGuard" || actor.Position.MapIndex != 77 || actor.RaceNum != 20301 {
		t.Fatalf("expected remembered effective-map static actor in snapshot, got %+v", actor)
	}
	if actors := index.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected stale source static bucket to be pruned after snapshot repair, got %+v", actors)
	}
	actors := index.StaticActors(77)
	if len(actors) != 1 || actors[0].Entity.Name != "VillageGuard" || actors[0].RaceNum != 20301 {
		t.Fatalf("expected effective-map static bucket to remain after snapshot repair, got %+v", actors)
	}
}

func TestMapIndexSnapshotUsesEffectiveMapForDuplicateMapOnlyPlayerBuckets(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	stale := newPlayerEntity(28, entityRegistryCharacter("StaleAlpha", 0x02040101, 42, 1100, 2100))
	current := stale
	current.Character = entityRegistryCharacter("Alpha", 0x02040111, 77, 1700, 2800)
	current.Entity.Name = current.Character.Name
	current.Entity.VID = current.Character.VID
	index.effectiveMapByEntityID[stale.Entity.ID] = 77
	index.byMapIndex[42] = map[uint64]PlayerEntity{stale.Entity.ID: stale}
	index.byMapIndex[77] = map[uint64]PlayerEntity{stale.Entity.ID: current}

	snapshots := index.Snapshot()
	if len(snapshots) != 1 || snapshots[0].MapIndex != 77 || len(snapshots[0].Characters) != 1 {
		t.Fatalf("expected map snapshot to keep only the remembered effective-map player bucket, got %+v", snapshots)
	}
	character := snapshots[0].Characters[0]
	if character.Name != "Alpha" || character.VID != current.Entity.VID || character.MapIndex != 77 || character.X != 1700 || character.Y != 2800 {
		t.Fatalf("expected remembered effective-map player in snapshot, got %+v", character)
	}
	if characters := index.PlayerCharacters(42); len(characters) != 0 {
		t.Fatalf("expected stale source player bucket to be pruned after snapshot repair, got %+v", characters)
	}
	characters := index.PlayerCharacters(77)
	if len(characters) != 1 || characters[0].Name != "Alpha" || characters[0].VID != current.Entity.VID {
		t.Fatalf("expected effective-map player bucket to remain after snapshot repair, got %+v", characters)
	}
}

func TestMapIndexSnapshotRepairsMisplacedMapBucketPresence(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	alpha := newPlayerEntity(20, entityRegistryCharacter("Alpha", 0x02040101, 77, 1700, 2800))
	guard := StaticEntity{Entity: Entity{ID: 21, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(99, 900, 1200), RaceNum: 20300}
	index.byMapIndex[42] = map[uint64]PlayerEntity{alpha.Entity.ID: alpha}
	index.staticByMapIndex[43] = map[uint64]StaticEntity{guard.Entity.ID: guard}

	snapshots := index.Snapshot()
	if len(snapshots) != 2 {
		t.Fatalf("expected repaired player and static-actor occupancy snapshots, got %+v", snapshots)
	}
	if snapshots[0].MapIndex != 77 || len(snapshots[0].Characters) != 1 || snapshots[0].Characters[0].Name != "Alpha" || len(snapshots[0].StaticActors) != 0 {
		t.Fatalf("expected player occupancy to move from stale map 42 to map 77, got %+v", snapshots[0])
	}
	if snapshots[1].MapIndex != 99 || len(snapshots[1].Characters) != 0 || len(snapshots[1].StaticActors) != 1 || snapshots[1].StaticActors[0].Entity.Name != "VillageGuard" {
		t.Fatalf("expected static actor occupancy to move from stale map 43 to map 99, got %+v", snapshots[1])
	}
	if characters := index.PlayerCharacters(42); len(characters) != 0 {
		t.Fatalf("expected stale player bucket to be pruned after snapshot repair, got %+v", characters)
	}
	if actors := index.StaticActors(43); len(actors) != 0 {
		t.Fatalf("expected stale static actor bucket to be pruned after snapshot repair, got %+v", actors)
	}
}

func TestMapIndexSnapshotReturnsStableSortedCharactersPerMap(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	if !index.Register(newPlayerEntity(3, entityRegistryCharacter("Zulu", 0x02040103, 42, 1900, 3000))) {
		t.Fatal("expected Zulu registration to succeed")
	}
	if !index.Register(newPlayerEntity(1, entityRegistryCharacter("Alpha", 0x02040101, 1, 1100, 2100))) {
		t.Fatal("expected Alpha registration to succeed")
	}
	if !index.Register(newPlayerEntity(2, entityRegistryCharacter("Bravo", 0x02040102, 1, 1300, 2300))) {
		t.Fatal("expected Bravo registration to succeed")
	}

	snapshots := index.Snapshot()
	if len(snapshots) != 2 {
		t.Fatalf("expected 2 map snapshots, got %d", len(snapshots))
	}
	if snapshots[0].MapIndex != 1 || snapshots[1].MapIndex != 42 {
		t.Fatalf("expected snapshot map order [1 42], got %+v", snapshots)
	}
	if len(snapshots[0].Characters) != 2 || snapshots[0].Characters[0].Name != "Alpha" || snapshots[0].Characters[1].Name != "Bravo" {
		t.Fatalf("expected sorted characters in bootstrap snapshot, got %+v", snapshots[0].Characters)
	}
	if len(snapshots[1].Characters) != 1 || snapshots[1].Characters[0].Name != "Zulu" {
		t.Fatalf("expected Zulu-only snapshot for map 42, got %+v", snapshots[1].Characters)
	}
}

func TestMapIndexSnapshotClonesPlayerItemState(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	alpha := entityRegistryCharacter("Alpha", 0x02040101, 1, 1100, 2100)
	alpha.Inventory = append(alpha.Inventory, inventory.ItemInstance{ID: 101, Vnum: 27001, Count: 1})
	alpha.Equipment = append(alpha.Equipment, inventory.ItemInstance{ID: 201, Vnum: 11299, Count: 1})
	alpha.Quickslots = append(alpha.Quickslots, loginticket.Quickslot{Type: 1, Position: 2})
	if !index.Register(newPlayerEntity(1, alpha)) {
		t.Fatal("expected Alpha registration to succeed")
	}

	characters := index.PlayerCharacters(1)
	characters[0].Inventory[0].Vnum = 11111
	characters[0].Equipment[0].Vnum = 22222
	characters[0].Quickslots[0].Position = 9

	snapshots := index.Snapshot()
	if len(snapshots) != 1 || len(snapshots[0].Characters) != 1 {
		t.Fatalf("expected one player occupancy snapshot, got %+v", snapshots)
	}
	snapshots[0].Characters[0].Inventory[0].Count = 7
	snapshots[0].Characters[0].Equipment[0].Count = 8
	snapshots[0].Characters[0].Quickslots[0].Slot = 3

	stored := index.PlayerCharacters(1)
	if len(stored) != 1 {
		t.Fatalf("expected stored Alpha to remain present, got %+v", stored)
	}
	if stored[0].Inventory[0].Vnum != 27001 || stored[0].Inventory[0].Count != 1 {
		t.Fatalf("expected stored inventory to stay cloned, got %+v", stored[0].Inventory)
	}
	if stored[0].Equipment[0].Vnum != 11299 || stored[0].Equipment[0].Count != 1 {
		t.Fatalf("expected stored equipment to stay cloned, got %+v", stored[0].Equipment)
	}
	if stored[0].Quickslots[0].Position != 2 || stored[0].Quickslots[0].Slot != 0 {
		t.Fatalf("expected stored quickslots to stay cloned, got %+v", stored[0].Quickslots)
	}
}

func TestMapIndexTracksStaticActorsByEffectiveMap(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	guard := StaticEntity{Entity: Entity{ID: 1, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	blacksmith := StaticEntity{Entity: Entity{ID: 2, Kind: EntityKindStaticActor, Name: "Blacksmith"}, Position: NewPosition(42, 1900, 3000), RaceNum: 20301}

	if !index.RegisterStatic(guard) || !index.RegisterStatic(blacksmith) {
		t.Fatal("expected static actor map-index registration to succeed")
	}
	actors := index.StaticActors(42)
	if len(actors) != 2 || actors[0].Entity.Name != "Blacksmith" || actors[1].Entity.Name != "VillageGuard" {
		t.Fatalf("expected stable sorted static actors in map bucket, got %+v", actors)
	}
	removed, ok := index.RemoveStatic(guard.Entity.ID)
	if !ok || removed.Entity.ID != guard.Entity.ID {
		t.Fatalf("expected static actor removal to return VillageGuard, got actor=%+v ok=%v", removed, ok)
	}
	actors = index.StaticActors(42)
	if len(actors) != 1 || actors[0].Entity.Name != "Blacksmith" {
		t.Fatalf("expected only Blacksmith after guard removal, got %+v", actors)
	}
}

func TestMapIndexRejectsStaticActorsWithUnencodableVisibilityID(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	overflowID := uint64(^uint32(0)) + 1
	actor := StaticEntity{Entity: Entity{ID: overflowID, Kind: EntityKindStaticActor, Name: "OverflowGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}

	if index.RegisterStatic(actor) {
		t.Fatal("expected static actor map registration with unencodable visibility ID to fail closed")
	}
	if actors := index.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected rejected static actor not to enter map bucket, got %+v", actors)
	}
	if snapshots := index.Snapshot(); len(snapshots) != 0 {
		t.Fatalf("expected rejected static actor not to enter map occupancy, got %+v", snapshots)
	}
}

func TestMapIndexRegisterStaticRejectsExplicitEntityVID(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	actor := StaticEntity{Entity: Entity{ID: 7, Kind: EntityKindStaticActor, VID: 0x02040107, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}

	if index.RegisterStatic(actor) {
		t.Fatal("expected static actor map registration with explicit entity VID to fail closed")
	}
	if actors := index.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected rejected static actor not to enter map bucket, got %+v", actors)
	}
	if lookup, ok := index.StaticActorByVID(uint32(actor.Entity.ID)); ok {
		t.Fatalf("expected rejected static actor not to claim canonical visibility VID, got %+v", lookup)
	}
}

func TestMapIndexRemoveStaticClearsMapBucketWhenEntityIndexAlreadyMissing(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	guard := StaticEntity{Entity: Entity{ID: 7, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	if !index.RegisterStatic(guard) {
		t.Fatal("expected static actor map-index registration to succeed")
	}
	delete(index.staticByEntityID, guard.Entity.ID)

	removed, ok := index.RemoveStatic(guard.Entity.ID)
	if !ok || removed.Entity.ID != guard.Entity.ID {
		t.Fatalf("expected tolerant static actor removal after entity-index loss, got actor=%+v ok=%v", removed, ok)
	}
	if actors := index.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected map static actor bucket to be cleared after tolerant removal, got %+v", actors)
	}
	if snapshots := index.Snapshot(); len(snapshots) != 0 {
		t.Fatalf("expected no map snapshots after tolerant static actor removal, got %+v", snapshots)
	}
}

func TestMapIndexRemoveStaticClearsEntityIndexWhenMapBucketAlreadyMissing(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	guard := StaticEntity{Entity: Entity{ID: 8, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	if !index.RegisterStatic(guard) {
		t.Fatal("expected static actor map-index registration to succeed")
	}
	delete(index.staticByMapIndex, uint32(42))

	removed, ok := index.RemoveStatic(guard.Entity.ID)
	if !ok || removed.Entity.ID != guard.Entity.ID {
		t.Fatalf("expected tolerant static actor removal after map-bucket loss, got actor=%+v ok=%v", removed, ok)
	}
	if _, ok := index.staticByEntityID[guard.Entity.ID]; ok {
		t.Fatal("expected static actor entity index to be cleared after tolerant removal")
	}
	if actors := index.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected map static actor bucket to stay empty after tolerant removal, got %+v", actors)
	}
	if snapshots := index.Snapshot(); len(snapshots) != 0 {
		t.Fatalf("expected no map snapshots after tolerant static actor removal, got %+v", snapshots)
	}
}

func TestMapIndexRemoveStaticUsesEffectiveMapAndClearsDuplicateMapOnlyBuckets(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	stale := StaticEntity{Entity: Entity{ID: 25, Kind: EntityKindStaticActor, Name: "StaleGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	current := stale
	current.Entity.Name = "VillageGuard"
	current.Position = NewPosition(77, 900, 1200)
	current.RaceNum = 20301
	index.effectiveStaticMapByEntityID[stale.Entity.ID] = 77
	index.staticByMapIndex[42] = map[uint64]StaticEntity{stale.Entity.ID: stale}
	index.staticByMapIndex[77] = map[uint64]StaticEntity{stale.Entity.ID: current}

	removed, ok := index.RemoveStatic(stale.Entity.ID)
	if !ok || removed.Entity.ID != stale.Entity.ID || removed.Entity.Name != "VillageGuard" || removed.Position.MapIndex != 77 || removed.RaceNum != 20301 {
		t.Fatalf("expected removal to return remembered effective-map static actor, got actor=%+v ok=%v", removed, ok)
	}
	if actors := index.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected stale source static bucket to be cleared after duplicate map-only removal, got %+v", actors)
	}
	if actors := index.StaticActors(77); len(actors) != 0 {
		t.Fatalf("expected effective static bucket to be cleared after duplicate map-only removal, got %+v", actors)
	}
	if _, ok := index.effectiveStaticMapByEntityID[stale.Entity.ID]; ok {
		t.Fatal("expected effective static map memory to be cleared after duplicate map-only removal")
	}
	if snapshots := index.Snapshot(); len(snapshots) != 0 {
		t.Fatalf("expected no map snapshots after duplicate map-only static removal, got %+v", snapshots)
	}
}

func TestMapIndexSnapshotIncludesStaticActorsAndStaticOnlyMaps(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	if !index.Register(newPlayerEntity(1, entityRegistryCharacter("Alpha", 0x02040101, 1, 1100, 2100))) {
		t.Fatal("expected Alpha registration to succeed")
	}
	guard := StaticEntity{Entity: Entity{ID: 7, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	if !index.RegisterStatic(guard) {
		t.Fatal("expected static actor registration to succeed")
	}

	snapshots := index.Snapshot()
	if len(snapshots) != 2 {
		t.Fatalf("expected 2 map snapshots including static-only map, got %d", len(snapshots))
	}
	if snapshots[0].MapIndex != 1 || len(snapshots[0].Characters) != 1 || snapshots[0].Characters[0].Name != "Alpha" {
		t.Fatalf("unexpected player map snapshot: %+v", snapshots[0])
	}
	if len(snapshots[0].StaticActors) != 0 {
		t.Fatalf("expected no static actors on player map snapshot, got %+v", snapshots[0].StaticActors)
	}
	if snapshots[1].MapIndex != 42 || len(snapshots[1].Characters) != 0 {
		t.Fatalf("expected static-only map snapshot on 42, got %+v", snapshots[1])
	}
	if len(snapshots[1].StaticActors) != 1 || snapshots[1].StaticActors[0].Entity.ID != guard.Entity.ID || snapshots[1].StaticActors[0].Entity.Name != "VillageGuard" {
		t.Fatalf("expected static actor in map 42 snapshot, got %+v", snapshots[1].StaticActors)
	}
}

func TestMapIndexUpdateStaticMovesActorsBetweenMapBuckets(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	guard := StaticEntity{Entity: Entity{ID: 7, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	if !index.RegisterStatic(guard) {
		t.Fatal("expected static actor registration to succeed")
	}

	updated := guard
	updated.Entity.Name = "Blacksmith"
	updated.Position = NewPosition(99, 900, 1200)
	updated.RaceNum = 20016
	if !index.UpdateStatic(updated) {
		t.Fatal("expected static actor update to succeed")
	}

	if actors := index.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected old map static bucket to be empty after update, got %+v", actors)
	}
	actors := index.StaticActors(99)
	if len(actors) != 1 || actors[0].Entity.ID != guard.Entity.ID || actors[0].Entity.Name != "Blacksmith" || actors[0].Position != NewPosition(99, 900, 1200) || actors[0].RaceNum != 20016 {
		t.Fatalf("expected updated actor in new map bucket, got %+v", actors)
	}
}

func TestMapIndexUpdateStaticRepairsEntityIndexWhenMapBucketSurvives(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	guard := StaticEntity{Entity: Entity{ID: 7, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	if !index.RegisterStatic(guard) {
		t.Fatal("expected static actor registration to succeed")
	}
	delete(index.staticByEntityID, guard.Entity.ID)

	updated := guard
	updated.Entity.Name = "Blacksmith"
	updated.Position = NewPosition(99, 900, 1200)
	updated.RaceNum = 20016
	if !index.UpdateStatic(updated) {
		t.Fatal("expected static actor update to repair surviving map-bucket ownership")
	}

	if actors := index.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected old map static bucket to be empty after repaired update, got %+v", actors)
	}
	actors := index.StaticActors(99)
	if len(actors) != 1 || actors[0].Entity.ID != guard.Entity.ID || actors[0].Entity.Name != "Blacksmith" || actors[0].Position != NewPosition(99, 900, 1200) || actors[0].RaceNum != 20016 {
		t.Fatalf("expected updated actor in new map bucket after repair, got %+v", actors)
	}
	stored, ok := index.StaticActor(guard.Entity.ID)
	if !ok || stored.Entity.Name != "Blacksmith" || stored.Position != NewPosition(99, 900, 1200) {
		t.Fatalf("expected repaired entity index to point at updated actor, got actor=%+v ok=%v", stored, ok)
	}
}

func TestMapIndexUpdateStaticRejectsPlayerBucketCollisionWhenEntityIndexMissing(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	player := newPlayerEntity(7, entityRegistryCharacter("Alpha", 0x02040101, 42, 1100, 2100))
	if !index.Register(player) {
		t.Fatal("expected player registration to succeed")
	}
	delete(index.byEntityID, player.Entity.ID)

	actor := StaticEntity{Entity: Entity{ID: player.Entity.ID, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(99, 900, 1200), RaceNum: 20300}
	if index.UpdateStatic(actor) {
		t.Fatal("expected static actor update to reject a surviving player map-bucket collision")
	}

	characters := index.PlayerCharacters(42)
	if len(characters) != 1 || characters[0].Name != "Alpha" {
		t.Fatalf("expected original player map bucket to remain after rejected static update, got %+v", characters)
	}
	if actors := index.StaticActors(99); len(actors) != 0 {
		t.Fatalf("expected no static actor to be inserted after rejected collision, got %+v", actors)
	}
}

func TestMapIndexUpdateStaticRejectsPlayerEntityIndexCollisionWhenPlayerMapBucketMissing(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	player := newPlayerEntity(8, entityRegistryCharacter("Alpha", 0x02040101, 42, 1100, 2100))
	index.byEntityID[player.Entity.ID] = player
	staleActor := StaticEntity{Entity: Entity{ID: player.Entity.ID, Kind: EntityKindStaticActor, Name: "StaleGuard"}, Position: NewPosition(77, 1500, 2500), RaceNum: 20301}
	index.staticByMapIndex[77] = map[uint64]StaticEntity{staleActor.Entity.ID: staleActor}

	actor := StaticEntity{Entity: Entity{ID: player.Entity.ID, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(99, 900, 1200), RaceNum: 20300}
	if index.UpdateStatic(actor) {
		t.Fatal("expected static actor update to reject a surviving player entity-index collision")
	}

	stored, ok := index.Player(player.Entity.ID)
	if !ok || stored.Entity.Name != "Alpha" {
		t.Fatalf("expected original player entity index to remain after rejected static update, got player=%+v ok=%v", stored, ok)
	}
	actors := index.StaticActors(77)
	if len(actors) != 1 || actors[0].Entity.Name != "StaleGuard" {
		t.Fatalf("expected original static actor map bucket to remain after rejected update, got %+v", actors)
	}
	if actors := index.StaticActors(99); len(actors) != 0 {
		t.Fatalf("expected no static actor to be inserted after rejected entity-index collision, got %+v", actors)
	}
}

func TestMapIndexUpdateStaticClearsStaleMapBucketsForSameEntityID(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	guard := StaticEntity{Entity: Entity{ID: 11, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	if !index.RegisterStatic(guard) {
		t.Fatal("expected static actor registration to succeed")
	}
	index.staticByMapIndex[99] = map[uint64]StaticEntity{guard.Entity.ID: guard}

	updated := guard
	updated.Position = NewPosition(77, 900, 1200)
	if !index.UpdateStatic(updated) {
		t.Fatal("expected static actor update to clear stale map-bucket ownership")
	}

	if actors := index.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected old map static bucket to be empty after update, got %+v", actors)
	}
	if actors := index.StaticActors(99); len(actors) != 0 {
		t.Fatalf("expected stale map static bucket to be cleared after update, got %+v", actors)
	}
	actors := index.StaticActors(77)
	if len(actors) != 1 || actors[0].Entity.ID != guard.Entity.ID || actors[0].Position.MapIndex != 77 {
		t.Fatalf("expected updated actor only in map 77 bucket, got %+v", actors)
	}
}

func TestMapIndexRemoveStaticClearsStaleMapBucketsForSameEntityID(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	guard := StaticEntity{Entity: Entity{ID: 12, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	if !index.RegisterStatic(guard) {
		t.Fatal("expected static actor registration to succeed")
	}
	index.staticByMapIndex[99] = map[uint64]StaticEntity{guard.Entity.ID: guard}

	removed, ok := index.RemoveStatic(guard.Entity.ID)
	if !ok || removed.Entity.ID != guard.Entity.ID {
		t.Fatalf("expected tolerant static actor removal to return guard, got actor=%+v ok=%v", removed, ok)
	}
	if actors := index.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected original map static bucket to be cleared after remove, got %+v", actors)
	}
	if actors := index.StaticActors(99); len(actors) != 0 {
		t.Fatalf("expected stale map static bucket to be cleared after remove, got %+v", actors)
	}
	if snapshots := index.Snapshot(); len(snapshots) != 0 {
		t.Fatalf("expected no map snapshots after stale-bucket removal, got %+v", snapshots)
	}
}

func TestMapIndexRegisterStaticClearsStaleMapBucketsForSameEntityID(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	stale := StaticEntity{Entity: Entity{ID: 13, Kind: EntityKindStaticActor, Name: "StaleGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	index.staticByMapIndex[42] = map[uint64]StaticEntity{stale.Entity.ID: stale}

	registered := stale
	registered.Entity.Name = "VillageGuard"
	registered.Position = NewPosition(77, 900, 1200)
	if !index.RegisterStatic(registered) {
		t.Fatal("expected static actor registration to clear stale map-bucket ownership")
	}

	if actors := index.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected stale map static bucket to be cleared after registration, got %+v", actors)
	}
	actors := index.StaticActors(77)
	if len(actors) != 1 || actors[0].Entity.ID != stale.Entity.ID || actors[0].Entity.Name != "VillageGuard" || actors[0].Position.MapIndex != 77 {
		t.Fatalf("expected registered actor only in map 77 bucket, got %+v", actors)
	}
}

func TestMapIndexRegisterStaticRejectsPlayerBucketCollisionWhenPlayerEntityIndexMissing(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	player := newPlayerEntity(14, entityRegistryCharacter("Alpha", 0x02040101, 42, 1100, 2100))
	index.byMapIndex[42] = map[uint64]PlayerEntity{player.Entity.ID: player}

	actor := StaticEntity{Entity: Entity{ID: player.Entity.ID, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(77, 900, 1200), RaceNum: 20300}
	if index.RegisterStatic(actor) {
		t.Fatal("expected static actor registration to reject surviving player map-bucket ownership")
	}

	characters := index.PlayerCharacters(42)
	if len(characters) != 1 || characters[0].Name != "Alpha" {
		t.Fatalf("expected original player map bucket to remain after rejected static registration, got %+v", characters)
	}
	if actors := index.StaticActors(77); len(actors) != 0 {
		t.Fatalf("expected no static actor to be inserted after rejected collision, got %+v", actors)
	}
}

func TestMapIndexRegisterStaticRejectsPlayerEntityIndexCollisionWhenPlayerMapBucketMissing(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	player := newPlayerEntity(15, entityRegistryCharacter("Alpha", 0x02040101, 42, 1100, 2100))
	index.byEntityID[player.Entity.ID] = player

	actor := StaticEntity{Entity: Entity{ID: player.Entity.ID, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(77, 900, 1200), RaceNum: 20300}
	if index.RegisterStatic(actor) {
		t.Fatal("expected static actor registration to reject surviving player entity-index ownership")
	}

	stored, ok := index.Player(player.Entity.ID)
	if !ok || stored.Entity.Name != "Alpha" {
		t.Fatalf("expected original player entity index to remain after rejected static registration, got player=%+v ok=%v", stored, ok)
	}
	if actors := index.StaticActors(77); len(actors) != 0 {
		t.Fatalf("expected no static actor to be inserted after rejected entity-index collision, got %+v", actors)
	}
}

func TestMapIndexStaticActorLookupPrunesDuplicateStaleMapBuckets(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	stale := StaticEntity{Entity: Entity{ID: 14, Kind: EntityKindStaticActor, Name: "StaleGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	current := stale
	current.Entity.Name = "VillageGuard"
	current.Position = NewPosition(77, 900, 1200)
	index.staticByEntityID[stale.Entity.ID] = current
	index.staticByMapIndex[42] = map[uint64]StaticEntity{stale.Entity.ID: stale}
	index.staticByMapIndex[77] = map[uint64]StaticEntity{stale.Entity.ID: current}

	lookup, ok := index.StaticActor(stale.Entity.ID)
	if !ok || lookup.Entity.Name != "VillageGuard" || lookup.Position.MapIndex != 77 {
		t.Fatalf("expected current static actor lookup, got actor=%+v ok=%v", lookup, ok)
	}
	if actors := index.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected stale map static bucket to be pruned after lookup, got %+v", actors)
	}
	actors := index.StaticActors(77)
	if len(actors) != 1 || actors[0].Entity.ID != stale.Entity.ID || actors[0].Entity.Name != "VillageGuard" {
		t.Fatalf("expected current map bucket to remain after lookup prune, got %+v", actors)
	}
}

func TestMapIndexStaticActorLookupUsesSurvivingEffectiveMapForDuplicateMapOnlyBuckets(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	stale := StaticEntity{Entity: Entity{ID: 22, Kind: EntityKindStaticActor, Name: "StaleGuard"}, Position: NewPosition(77, 1700, 2800), RaceNum: 20300}
	current := stale
	current.Entity.Name = "VillageGuard"
	current.Position = NewPosition(77, 900, 1200)
	current.RaceNum = 20301
	index.staticByMapIndex[42] = map[uint64]StaticEntity{stale.Entity.ID: stale}
	index.staticByMapIndex[77] = map[uint64]StaticEntity{stale.Entity.ID: current}

	lookup, ok := index.StaticActor(stale.Entity.ID)
	if !ok || lookup.Entity.ID != stale.Entity.ID || lookup.Entity.Name != "VillageGuard" || lookup.Position.MapIndex != 77 || lookup.RaceNum != 20301 {
		t.Fatalf("expected static actor lookup to use surviving effective-map bucket, got actor=%+v ok=%v", lookup, ok)
	}
	if actors := index.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected stale map-only static actor bucket to be pruned after entity lookup, got %+v", actors)
	}
	actors := index.StaticActors(77)
	if len(actors) != 1 || actors[0].Entity.Name != "VillageGuard" || actors[0].RaceNum != 20301 {
		t.Fatalf("expected current map-only static actor bucket to remain after entity lookup, got %+v", actors)
	}
}

func TestMapIndexStaticActorByVIDPrunesDuplicateMapOnlyBuckets(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	stale := StaticEntity{Entity: Entity{ID: 23, Kind: EntityKindStaticActor, Name: "StaleGuard"}, Position: NewPosition(77, 1700, 2800), RaceNum: 20300}
	current := stale
	current.Entity.Name = "VillageGuard"
	current.Position = NewPosition(77, 900, 1200)
	current.RaceNum = 20301
	index.staticByMapIndex[42] = map[uint64]StaticEntity{stale.Entity.ID: stale}
	index.staticByMapIndex[77] = map[uint64]StaticEntity{stale.Entity.ID: current}

	lookup, ok := index.StaticActorByVID(uint32(current.Entity.ID))
	if !ok || lookup.Entity.ID != current.Entity.ID || lookup.Entity.Name != "VillageGuard" || lookup.Position.MapIndex != 77 || lookup.RaceNum != 20301 {
		t.Fatalf("expected current map-only static actor VID lookup, got actor=%+v ok=%v", lookup, ok)
	}
	if actors := index.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected stale map-only static actor bucket to be pruned after VID lookup, got %+v", actors)
	}
	actors := index.StaticActors(77)
	if len(actors) != 1 || actors[0].Entity.Name != "VillageGuard" || actors[0].RaceNum != 20301 {
		t.Fatalf("expected current map-only static actor bucket to remain after VID lookup, got %+v", actors)
	}
}

func TestMapIndexStaticActorsPrunesDuplicateCanonicalMapBucketsUsingEffectiveIndex(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	stale := StaticEntity{Entity: Entity{ID: 24, Kind: EntityKindStaticActor, Name: "StaleGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	current := stale
	current.Entity.Name = "VillageGuard"
	current.Position = NewPosition(77, 900, 1200)
	current.RaceNum = 20301
	index.effectiveStaticMapByEntityID[stale.Entity.ID] = 77
	index.staticByMapIndex[42] = map[uint64]StaticEntity{stale.Entity.ID: stale}
	index.staticByMapIndex[77] = map[uint64]StaticEntity{stale.Entity.ID: current}

	if actors := index.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected stale canonical static actor bucket to be pruned from map 42, got %+v", actors)
	}
	actors := index.StaticActors(77)
	if len(actors) != 1 || actors[0].Entity.Name != "VillageGuard" || actors[0].RaceNum != 20301 || actors[0].Position.MapIndex != 77 {
		t.Fatalf("expected effective-index static actor bucket to remain on map 77, got %+v", actors)
	}
}

func TestMapIndexStaticActorsPrunesDuplicateStaleMapBuckets(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	stale := StaticEntity{Entity: Entity{ID: 18, Kind: EntityKindStaticActor, Name: "StaleGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	current := stale
	current.Entity.Name = "VillageGuard"
	current.Position = NewPosition(77, 900, 1200)
	index.staticByEntityID[stale.Entity.ID] = current
	index.staticByMapIndex[42] = map[uint64]StaticEntity{stale.Entity.ID: stale}
	index.staticByMapIndex[77] = map[uint64]StaticEntity{stale.Entity.ID: current}

	if actors := index.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected direct static map reader to prune stale bucket, got %+v", actors)
	}
	actors := index.StaticActors(77)
	if len(actors) != 1 || actors[0].Entity.ID != stale.Entity.ID || actors[0].Entity.Name != "VillageGuard" || actors[0].Position.MapIndex != 77 {
		t.Fatalf("expected direct static map reader to keep current bucket, got %+v", actors)
	}
}

func TestMapIndexStaticActorsRepairsMisplacedMapBucketPresence(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	guard := StaticEntity{Entity: Entity{ID: 19, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(77, 900, 1200), RaceNum: 20300}
	index.staticByMapIndex[42] = map[uint64]StaticEntity{guard.Entity.ID: guard}

	if actors := index.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected misplaced static actor bucket on map 42 to be pruned, got %+v", actors)
	}
	actors := index.StaticActors(77)
	if len(actors) != 1 || actors[0].Entity.ID != guard.Entity.ID || actors[0].Entity.Name != "VillageGuard" || actors[0].Position != NewPosition(77, 900, 1200) {
		t.Fatalf("expected misplaced static actor bucket to be repaired into map 77, got %+v", actors)
	}
}

func TestMapIndexStaticActorLookupRepairsMisplacedMapBucketPresence(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	guard := StaticEntity{Entity: Entity{ID: 20, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(77, 900, 1200), RaceNum: 20300}
	index.staticByMapIndex[42] = map[uint64]StaticEntity{guard.Entity.ID: guard}

	lookup, ok := index.StaticActorByVID(uint32(guard.Entity.ID))
	if !ok || lookup.Entity.ID != guard.Entity.ID || lookup.Position.MapIndex != 77 {
		t.Fatalf("expected static actor VID lookup through misplaced bucket to succeed, got actor=%+v ok=%v", lookup, ok)
	}
	if actors := index.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected static actor VID lookup to prune stale source bucket, got %+v", actors)
	}
	actors := index.StaticActors(77)
	if len(actors) != 1 || actors[0].Entity.Name != "VillageGuard" {
		t.Fatalf("expected static actor VID lookup to repair destination bucket, got %+v", actors)
	}
}

func TestMapIndexStaticActorByVIDFindsMapOnlyPresence(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	guard := StaticEntity{Entity: Entity{ID: 15, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	if !index.RegisterStatic(guard) {
		t.Fatal("expected static actor registration to succeed")
	}
	delete(index.staticByEntityID, guard.Entity.ID)

	lookup, ok := index.StaticActorByVID(uint32(guard.Entity.ID))
	if !ok || lookup.Entity.ID != guard.Entity.ID || lookup.Entity.Name != "VillageGuard" {
		t.Fatalf("expected visibility VID lookup through surviving map bucket, got actor=%+v ok=%v", lookup, ok)
	}
	lookup.RaceNum = 99999
	second, ok := index.StaticActorByVID(uint32(guard.Entity.ID))
	if !ok || second.RaceNum != 20300 {
		t.Fatalf("expected map-only visibility lookup to clone actor snapshots, got actor=%+v ok=%v", second, ok)
	}
}

func TestMapIndexAllStaticActorsIncludesMapOnlyPresence(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	guard := StaticEntity{Entity: Entity{ID: 16, Kind: EntityKindStaticActor, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	if !index.RegisterStatic(guard) {
		t.Fatal("expected static actor registration to succeed")
	}
	delete(index.staticByEntityID, guard.Entity.ID)

	actors := index.AllStaticActors()
	if len(actors) != 1 || actors[0].Entity.ID != guard.Entity.ID || actors[0].Entity.Name != "VillageGuard" {
		t.Fatalf("expected all-static snapshot to include surviving map-only actor, got %+v", actors)
	}
	actors[0].RaceNum = 99999
	lookup, ok := index.StaticActor(guard.Entity.ID)
	if !ok || lookup.RaceNum != 20300 {
		t.Fatalf("expected all-static snapshot to be cloned from map-index state, got actor=%+v ok=%v", lookup, ok)
	}
}

func TestMapIndexRegisterStaticClonesDeathRewardDropVnums(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	guard := StaticEntity{
		Entity:        Entity{ID: 9, Kind: EntityKindStaticActor, Name: "PracticeMob"},
		Position:      NewPosition(42, 1700, 2800),
		RaceNum:       20300,
		CombatProfile: StaticActorCombatProfilePracticeMob,
		SpawnGroupRef: "practice.mob_alpha",
		DeathReward:   StaticActorDeathReward{Experience: 75, Gold: 60, DropVnums: []uint32{27001, 27002}},
	}
	if !index.RegisterStatic(guard) {
		t.Fatal("expected static actor registration to succeed")
	}
	guard.DeathReward.DropVnums[0] = 99999

	actors := index.StaticActors(42)
	if len(actors) != 1 {
		t.Fatalf("expected one static actor in map bucket, got %+v", actors)
	}
	if len(actors[0].DeathReward.DropVnums) != 2 || actors[0].DeathReward.DropVnums[0] != 27001 || actors[0].DeathReward.DropVnums[1] != 27002 {
		t.Fatalf("expected registered reward drops to be cloned, got %+v", actors[0].DeathReward.DropVnums)
	}
}

func TestMapIndexUpdateStaticClonesDeathRewardDropVnums(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	guard := StaticEntity{Entity: Entity{ID: 10, Kind: EntityKindStaticActor, Name: "PracticeMob"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300, CombatProfile: StaticActorCombatProfilePracticeMob, SpawnGroupRef: "practice.mob_beta"}
	if !index.RegisterStatic(guard) {
		t.Fatal("expected static actor registration to succeed")
	}

	updated := guard
	updated.DeathReward = StaticActorDeathReward{Experience: 80, Gold: 65, DropVnums: []uint32{27003, 27004}}
	if !index.UpdateStatic(updated) {
		t.Fatal("expected static actor update to succeed")
	}
	updated.DeathReward.DropVnums[0] = 99999

	actors := index.StaticActors(42)
	if len(actors) != 1 {
		t.Fatalf("expected one static actor in map bucket, got %+v", actors)
	}
	if len(actors[0].DeathReward.DropVnums) != 2 || actors[0].DeathReward.DropVnums[0] != 27003 || actors[0].DeathReward.DropVnums[1] != 27004 {
		t.Fatalf("expected updated reward drops to be cloned, got %+v", actors[0].DeathReward.DropVnums)
	}
}

func TestMapIndexStaticActorSnapshotsCloneDeathRewardDropVnums(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	guard := StaticEntity{
		Entity:        Entity{ID: 11, Kind: EntityKindStaticActor, Name: "PracticeMob"},
		Position:      NewPosition(42, 1700, 2800),
		RaceNum:       20300,
		CombatProfile: StaticActorCombatProfilePracticeMob,
		SpawnGroupRef: "practice.mob_gamma",
		DeathReward:   StaticActorDeathReward{Experience: 75, Gold: 60, DropVnums: []uint32{27001, 27002}},
	}
	if !index.RegisterStatic(guard) {
		t.Fatal("expected static actor registration to succeed")
	}

	actors := index.StaticActors(42)
	actors[0].DeathReward.DropVnums[0] = 99999
	snapshots := index.Snapshot()
	if len(snapshots) != 1 || len(snapshots[0].StaticActors) != 1 {
		t.Fatalf("expected one static actor snapshot, got %+v", snapshots)
	}
	snapshots[0].StaticActors[0].DeathReward.DropVnums[1] = 88888

	actors = index.StaticActors(42)
	if len(actors[0].DeathReward.DropVnums) != 2 || actors[0].DeathReward.DropVnums[0] != 27001 || actors[0].DeathReward.DropVnums[1] != 27002 {
		t.Fatalf("expected static actor reward snapshots to be isolated from callers, got %+v", actors[0].DeathReward.DropVnums)
	}
}

func TestMapIndexStaticActorLookupClonesDeathRewardDropVnumsWhenEntityIndexIsMissing(t *testing.T) {
	index := NewMapIndex(NewBootstrapTopology(0))
	guard := StaticEntity{
		Entity:        Entity{ID: 12, Kind: EntityKindStaticActor, Name: "PracticeMob"},
		Position:      NewPosition(42, 1700, 2800),
		RaceNum:       20300,
		CombatProfile: StaticActorCombatProfilePracticeMob,
		SpawnGroupRef: "practice.mob_delta",
		DeathReward:   StaticActorDeathReward{Experience: 75, Gold: 60, DropVnums: []uint32{27001, 27002}},
	}
	if !index.RegisterStatic(guard) {
		t.Fatal("expected static actor registration to succeed")
	}
	delete(index.staticByEntityID, guard.Entity.ID)

	lookup, ok := index.StaticActor(guard.Entity.ID)
	if !ok {
		t.Fatal("expected static actor lookup through surviving map bucket to succeed")
	}
	lookup.DeathReward.DropVnums[0] = 99999

	lookup, ok = index.StaticActor(guard.Entity.ID)
	if !ok {
		t.Fatal("expected second static actor lookup through surviving map bucket to succeed")
	}
	if len(lookup.DeathReward.DropVnums) != 2 || lookup.DeathReward.DropVnums[0] != 27001 || lookup.DeathReward.DropVnums[1] != 27002 {
		t.Fatalf("expected static actor lookup to clone reward drops from surviving map bucket, got %+v", lookup.DeathReward.DropVnums)
	}
}
