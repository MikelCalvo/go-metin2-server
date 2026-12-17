package worldruntime

import (
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
)

func TestRegistrySectorOccupancyLifecycle(t *testing.T) {
	r := NewEntityRegistry()
	p := r.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 1, -1, 0))
	a, ok := r.RegisterStaticActor(StaticEntity{Entity: Entity{Kind: EntityKindStaticActor, Name: "Guard"}, Position: NewPosition(1, -1, 0), RaceNum: 20300})
	if p.Entity.ID == 0 || !ok {
		t.Fatal("registration failed")
	}
	if ids := r.maps.SectorEntityIDs(SectorKey{MapIndex: 1, SX: -1}); len(ids) != 2 {
		t.Fatalf("register: %v", ids)
	}
	c := p.Character
	c.MapIndex = 42
	c.X = 200
	if !r.UpdatePlayer(p.Entity.ID, c) {
		t.Fatal("player transfer failed")
	}
	a.Position = NewPosition(42, 200, 0)
	if _, ok := r.UpdateStaticActor(a); !ok {
		t.Fatal("actor relocation failed")
	}
	if ids := r.maps.SectorEntityIDs(SectorKey{MapIndex: 1, SX: -1}); len(ids) != 0 {
		t.Fatalf("ghosts: %v", ids)
	}
	if ids := r.maps.SectorEntityIDs(SectorKey{MapIndex: 42, SX: 1}); len(ids) != 2 {
		t.Fatalf("transfer: %v", ids)
	}
	if _, ok := r.Remove(p.Entity.ID); !ok {
		t.Fatal("player removal failed")
	}
	if _, ok := r.RemoveStaticActor(a.Entity.ID); !ok {
		t.Fatal("actor removal failed")
	}
	if ids := r.maps.SectorEntityIDs(SectorKey{MapIndex: 42, SX: 1}); len(ids) != 0 {
		t.Fatalf("ghosts after removal: %v", ids)
	}
}

func TestRegisteredStaticActorCombatProfileAllowsExplicitFormulaWithoutLegacyDamage(t *testing.T) {
	const profile = "formula_only_profile"
	UnregisterStaticActorCombatProfileForTest(profile)
	t.Cleanup(func() { UnregisterStaticActorCombatProfileForTest(profile) })

	if !RegisterStaticActorCombatProfile(profile, StaticActorCombatProfileDefaults{
		MaxHP:        10,
		AttackValue:  7,
		DefenseValue: 4,
		RespawnDelay: time.Second,
	}) {
		t.Fatal("expected explicit attack/defense profile to register without legacy damage_per_normal_attack")
	}

	defaults, ok := BootstrapStaticActorCombatProfileDefaults(profile)
	if !ok {
		t.Fatal("expected registered combat profile defaults")
	}
	if defaults.DamagePerNormalAttack != 3 {
		t.Fatalf("expected legacy damage fallback to be canonicalized from formula, got %d", defaults.DamagePerNormalAttack)
	}
	if nextHP, hpPercent, ok := ApplyBootstrapStaticActorNormalAttack(profile, 10); !ok || nextHP != 7 || hpPercent != 70 {
		t.Fatalf("expected formula-only profile to apply 3 damage, got nextHP=%d hpPercent=%d ok=%v", nextHP, hpPercent, ok)
	}
}

func TestEntityRegistryRegistersLooksUpUpdatesAndRemovesPlayerEntities(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 1, 1100, 2100))
	if alpha.Entity.Kind != EntityKindPlayer || alpha.Entity.ID == 0 || alpha.Entity.VID != 0x02040101 || alpha.Entity.Name != "Alpha" {
		t.Fatalf("unexpected registered player entity: %+v", alpha)
	}

	lookup, ok := registry.Player(alpha.Entity.ID)
	if !ok || lookup.Entity.Name != "Alpha" || lookup.Character.X != 1100 || lookup.Character.Y != 2100 {
		t.Fatalf("expected lookup to return registered player entity, got entity=%+v ok=%v", lookup, ok)
	}

	updated := lookup.Character
	updated.MapIndex = 42
	updated.X = 1700
	updated.Y = 2800
	if !registry.UpdatePlayer(alpha.Entity.ID, updated) {
		t.Fatal("expected player update to succeed")
	}
	lookup, ok = registry.Player(alpha.Entity.ID)
	if !ok || lookup.Character.MapIndex != 42 || lookup.Character.X != 1700 || lookup.Character.Y != 2800 {
		t.Fatalf("expected updated player entity snapshot, got entity=%+v ok=%v", lookup, ok)
	}

	removed, ok := registry.Remove(alpha.Entity.ID)
	if !ok || removed.Entity.ID != alpha.Entity.ID {
		t.Fatalf("expected remove to return registered entity, got entity=%+v ok=%v", removed, ok)
	}
	if _, ok := registry.Player(alpha.Entity.ID); ok {
		t.Fatal("expected removed player entity to disappear from lookup")
	}
}

func TestEntityRegistryLooksUpPlayersByVIDAndExactName(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 1, 1100, 2100))
	bravo := registry.RegisterPlayer(entityRegistryCharacter("Bravo", 0x02040102, 42, 1300, 2300))

	byVID, ok := registry.PlayerByVID(bravo.Entity.VID)
	if !ok || byVID.Entity.ID != bravo.Entity.ID || byVID.Entity.Name != "Bravo" {
		t.Fatalf("expected VID lookup to return Bravo, got entity=%+v ok=%v", byVID, ok)
	}
	byName, ok := registry.PlayerByName(alpha.Entity.Name)
	if !ok || byName.Entity.ID != alpha.Entity.ID || byName.Entity.VID != alpha.Entity.VID {
		t.Fatalf("expected exact-name lookup to return Alpha, got entity=%+v ok=%v", byName, ok)
	}
}

func TestEntityRegistryRejectsMalformedPlayerNames(t *testing.T) {
	registry := NewEntityRegistry()
	cases := []struct {
		name       string
		playerName string
	}{
		{name: "whitespace only", playerName: "   "},
		{name: "leading and trailing whitespace", playerName: " Alpha "},
		{name: "embedded NUL", playerName: "Alpha\x00Shadow"},
		{name: "invalid utf8", playerName: string([]byte{'B', 'a', 'd', 0xff})},
	}

	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			player := registry.RegisterPlayer(entityRegistryCharacter(tc.playerName, uint32(0x02040101+index), 1, 1100, 2100))
			if player.Entity.ID != 0 {
				t.Fatalf("expected malformed player name %q to fail closed, got %+v", tc.playerName, player)
			}
			if next := registry.NextEntityID(); next != 1 {
				t.Fatalf("expected rejected malformed player name not to consume entity ID, got next=%d", next)
			}
			if characters := registry.PlayerCharacters(); len(characters) != 0 {
				t.Fatalf("expected rejected malformed player name not to enter player snapshots, got %+v", characters)
			}
			if occupancy := registry.MapOccupancy(); len(occupancy) != 0 {
				t.Fatalf("expected rejected malformed player name not to enter map occupancy, got %+v", occupancy)
			}
		})
	}
}

func TestEntityRegistryRejectsMalformedPlayerNameUpdates(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	if alpha.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed before malformed update")
	}

	updated := alpha.Character
	updated.Name = "Alpha\x00Shadow"
	updated.X = 1900
	updated.Y = 3000
	if registry.UpdatePlayer(alpha.Entity.ID, updated) {
		t.Fatal("expected malformed player name update to fail closed")
	}
	lookup, ok := registry.Player(alpha.Entity.ID)
	if !ok || lookup.Entity.Name != "Alpha" || lookup.Character.Name != "Alpha" || lookup.Character.X != 1700 || lookup.Character.Y != 2800 {
		t.Fatalf("expected rejected malformed name update to preserve original player, got player=%+v ok=%v", lookup, ok)
	}
	if byName, ok := registry.PlayerByName("Alpha"); !ok || byName.Entity.ID != alpha.Entity.ID {
		t.Fatalf("expected original exact-name lookup to remain after rejected malformed update, got player=%+v ok=%v", byName, ok)
	}
	if byName, ok := registry.PlayerByName(updated.Name); ok {
		t.Fatalf("expected malformed updated name lookup to stay absent, got %+v", byName)
	}
}

func TestEntityRegistryRejectedPlayerRegistrationDoesNotConsumeEntityID(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 1, 1100, 2100))
	if alpha.Entity.ID != 1 {
		t.Fatalf("expected first player entity ID 1, got %+v", alpha)
	}

	duplicateName := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040102, 1, 1200, 2200))
	if duplicateName.Entity.ID != 0 {
		t.Fatalf("expected duplicate-name registration to fail closed, got %+v", duplicateName)
	}

	bravo := registry.RegisterPlayer(entityRegistryCharacter("Bravo", 0x02040102, 1, 1300, 2300))
	if bravo.Entity.ID != 2 {
		t.Fatalf("expected failed registration not to consume entity ID; got Bravo entity %+v", bravo)
	}
	if next := registry.NextEntityID(); next != 3 {
		t.Fatalf("expected next entity ID 3 after two successful players, got %d", next)
	}
}

func TestEntityRegistryRejectedStaticActorRegistrationDoesNotConsumeEntityID(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 1, 1100, 2100))
	if alpha.Entity.ID != 1 {
		t.Fatalf("expected first player entity ID 1, got %+v", alpha)
	}

	collidingActor, ok := registry.RegisterStaticActorWithID(StaticEntity{Entity: Entity{ID: uint64(alpha.Entity.VID), Name: "CollidingGuard"}, Position: NewPosition(1, 1200, 2200), RaceNum: 20300})
	if ok {
		t.Fatalf("expected static actor registration with player visible VID collision to fail closed, got %+v", collidingActor)
	}

	bravo := registry.RegisterPlayer(entityRegistryCharacter("Bravo", 0x02040102, 1, 1300, 2300))
	if bravo.Entity.ID != 2 {
		t.Fatalf("expected failed static actor registration not to consume entity ID; got Bravo entity %+v", bravo)
	}
	if next := registry.NextEntityID(); next != 3 {
		t.Fatalf("expected next entity ID 3 after one rejected static actor registration, got %d", next)
	}
}

func TestEntityRegistryRejectsStaticActorIDCollisionWithRegisteredPlayer(t *testing.T) {
	registry := NewEntityRegistry()
	player := registry.RegisterPlayer(entityRegistryCharacter("CollisionOwner", 0x02040177, 1, 1100, 2100))
	if player.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed before collision attempt")
	}

	actor, ok := registry.RegisterStaticActorWithID(StaticEntity{
		Entity:        Entity{ID: player.Entity.ID, Name: "CollisionMob"},
		Position:      NewPosition(1, 1200, 2200),
		RaceNum:       20300,
		CombatProfile: StaticActorCombatProfilePracticeMob,
		SpawnGroupRef: "practice.collision_mob",
	})
	if ok {
		t.Fatalf("expected static actor registration with player entity ID to fail closed, got %+v", actor)
	}
	if _, ok := registry.StaticActor(player.Entity.ID); ok {
		t.Fatalf("expected no static actor to be registered with player entity ID %d", player.Entity.ID)
	}
	lookup, ok := registry.Player(player.Entity.ID)
	if !ok || lookup.Entity.Name != player.Entity.Name || lookup.Character.VID != player.Character.VID {
		t.Fatalf("expected player entity to remain intact after rejected collision, got entity=%+v ok=%v", lookup, ok)
	}
	characters := registry.MapCharacters(player.Character.MapIndex)
	if len(characters) != 1 || characters[0].Name != player.Character.Name {
		t.Fatalf("expected player map occupancy to remain intact after rejected collision, got %+v", characters)
	}
}

func TestEntityRegistryRejectsPlayerRegistrationWithDirectoryOnlyStaticActorEntityIDCollision(t *testing.T) {
	registry := NewEntityRegistry()
	actor := StaticEntity{Entity: Entity{ID: 1, Kind: EntityKindStaticActor, Name: "DirectoryOnlyGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	if !registry.staticActors.Register(actor) {
		t.Fatal("expected direct static actor directory registration to simulate partial map-index loss")
	}

	player := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1800, 2900))
	if player.Entity.ID != 0 {
		t.Fatalf("expected player registration with directory-only static entity ID collision to fail closed, got %+v", player)
	}
	lookup, ok := registry.StaticActor(actor.Entity.ID)
	if !ok || lookup.Entity.Name != "DirectoryOnlyGuard" {
		t.Fatalf("expected directory-only static actor to remain authoritative, got actor=%+v ok=%v", lookup, ok)
	}
	if players := registry.PlayerCharacters(); len(players) != 0 {
		t.Fatalf("expected rejected player to stay out of player snapshots, got %+v", players)
	}
	if next := registry.NextEntityID(); next != 1 {
		t.Fatalf("expected rejected collision not to consume entity ID, got next=%d", next)
	}
}

func TestEntityRegistryRejectsPlayerUpdateWithDirectoryOnlyStaticActorEntityIDCollision(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	if alpha.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed")
	}
	actor := StaticEntity{Entity: Entity{ID: alpha.Entity.ID, Kind: EntityKindStaticActor, Name: "DirectoryOnlyGuard"}, Position: NewPosition(99, 900, 1200), RaceNum: 20300}
	registry.staticActors.byEntityID[actor.Entity.ID] = actor
	registry.staticActors.entityIDByVID[uint32(actor.Entity.ID)] = actor.Entity.ID

	updated := alpha.Character
	updated.MapIndex = 77
	updated.X = 1900
	updated.Y = 3000
	if registry.UpdatePlayer(alpha.Entity.ID, updated) {
		t.Fatal("expected player update with directory-only static entity ID collision to fail closed")
	}
	lookup, ok := registry.Player(alpha.Entity.ID)
	if !ok || lookup.Character.MapIndex != alpha.Character.MapIndex || lookup.Character.X != alpha.Character.X || lookup.Character.Y != alpha.Character.Y {
		t.Fatalf("expected player to remain unchanged after rejected entity-ID collision, got player=%+v ok=%v", lookup, ok)
	}
	actorLookup, ok := registry.staticActors.ByEntityID(actor.Entity.ID)
	if !ok || actorLookup.Entity.Name != actor.Entity.Name {
		t.Fatalf("expected directory-only static actor to remain intact, got actor=%+v ok=%v", actorLookup, ok)
	}
}

func TestEntityRegistryRejectsStaticActorRegistrationWithDirectoryOnlyPlayerEntityIDCollision(t *testing.T) {
	registry := NewEntityRegistry()
	player := newPlayerEntity(1, entityRegistryCharacter("DirectoryOnlyAlpha", 0x02040101, 99, 900, 1200))
	if !registry.players.Register(player) {
		t.Fatal("expected direct player directory registration to simulate partial map-index loss")
	}

	actor, ok := registry.RegisterStaticActorWithID(StaticEntity{Entity: Entity{ID: player.Entity.ID, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if ok {
		t.Fatalf("expected static actor registration with directory-only player entity ID collision to fail closed, got %+v", actor)
	}
	playerLookup, ok := registry.players.ByEntityID(player.Entity.ID)
	if !ok || playerLookup.Entity.Name != player.Entity.Name {
		t.Fatalf("expected directory-only player to remain intact, got player=%+v ok=%v", playerLookup, ok)
	}
	if actors := registry.AllStaticActors(); len(actors) != 0 {
		t.Fatalf("expected rejected static actor to stay out of static actor snapshots, got %+v", actors)
	}
}

func TestEntityRegistryRejectsStaticActorUpdateWithDirectoryOnlyPlayerEntityIDCollision(t *testing.T) {
	registry := NewEntityRegistry()
	actor, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if !ok {
		t.Fatal("expected static actor registration to succeed")
	}
	player := newPlayerEntity(actor.Entity.ID, entityRegistryCharacter("DirectoryOnlyAlpha", 0x02040101, 99, 900, 1200))
	if !registry.players.Register(player) {
		t.Fatal("expected direct player directory registration to simulate partial map-index loss")
	}

	updated := actor
	updated.Entity.Name = "VillageGuardMoved"
	updated.Position = NewPosition(77, 1900, 3000)
	if result, ok := registry.UpdateStaticActor(updated); ok {
		t.Fatalf("expected static actor update with directory-only player entity ID collision to fail closed, got %+v", result)
	}
	lookup, ok := registry.StaticActor(actor.Entity.ID)
	if !ok || lookup.Entity.ID != actor.Entity.ID || lookup.Entity.Name != "VillageGuard" {
		t.Fatalf("expected static actor to remain unchanged after rejected collision, got actor=%+v ok=%v", lookup, ok)
	}
	playerLookup, ok := registry.players.ByEntityID(player.Entity.ID)
	if !ok || playerLookup.Entity.Name != player.Entity.Name {
		t.Fatalf("expected directory-only player to remain intact, got player=%+v ok=%v", playerLookup, ok)
	}
}

func TestEntityRegistryRejectsPlayerLookupRepairWithDirectoryOnlyStaticActorEntityIDCollision(t *testing.T) {
	registry := NewEntityRegistry()
	actor := StaticEntity{Entity: Entity{ID: 7, Kind: EntityKindStaticActor, Name: "DirectoryOnlyGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	if !registry.staticActors.Register(actor) {
		t.Fatal("expected direct static actor directory registration to simulate partial map-index loss")
	}
	player := newPlayerEntity(actor.Entity.ID, entityRegistryCharacter("MapOnlyAlpha", 0x02040101, 42, 1800, 2900))
	if !registry.maps.Register(player) {
		t.Fatal("expected direct player map-index registration to simulate missing player directory")
	}

	if lookup, ok := registry.Player(player.Entity.ID); ok {
		t.Fatalf("expected player lookup repair with directory-only static entity collision to fail closed, got %+v", lookup)
	}
	if _, ok := registry.players.ByEntityID(player.Entity.ID); ok {
		t.Fatal("expected rejected player lookup repair not to populate player directory")
	}
	actorLookup, ok := registry.staticActors.ByEntityID(actor.Entity.ID)
	if !ok || actorLookup.Entity.Name != actor.Entity.Name {
		t.Fatalf("expected directory-only static actor to remain authoritative, got actor=%+v ok=%v", actorLookup, ok)
	}
}

func TestEntityRegistryRejectsPlayerLookupRepairWithDirectoryOnlyStaticActorVisibilityVIDCollision(t *testing.T) {
	registry := NewEntityRegistry()
	player := newPlayerEntity(7, entityRegistryCharacter("MapOnlyAlpha", 0x02040101, 42, 1800, 2900))
	actor := StaticEntity{Entity: Entity{ID: uint64(player.Entity.VID), Kind: EntityKindStaticActor, Name: "DirectoryOnlyGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	if !registry.staticActors.Register(actor) {
		t.Fatal("expected direct static actor directory registration to simulate partial map-index loss")
	}
	if !registry.maps.Register(player) {
		t.Fatal("expected direct player map-index registration to simulate missing player directory")
	}

	if lookup, ok := registry.PlayerByVID(player.Entity.VID); ok {
		t.Fatalf("expected player VID lookup repair with directory-only static visible VID collision to fail closed, got %+v", lookup)
	}
	if lookup, ok := registry.PlayerByName(player.Entity.Name); ok {
		t.Fatalf("expected player exact-name lookup repair with directory-only static visible VID collision to fail closed, got %+v", lookup)
	}
	if lookup, ok := registry.Player(player.Entity.ID); ok {
		t.Fatalf("expected player entity lookup repair with directory-only static visible VID collision to fail closed, got %+v", lookup)
	}
	if _, ok := registry.players.ByEntityID(player.Entity.ID); ok {
		t.Fatal("expected rejected player lookup repair not to populate player directory")
	}
	actorLookup, ok := registry.staticActors.ByEntityID(actor.Entity.ID)
	if !ok || actorLookup.Entity.Name != actor.Entity.Name {
		t.Fatalf("expected directory-only static actor to remain authoritative, got actor=%+v ok=%v", actorLookup, ok)
	}
}

func TestEntityRegistryRejectsStaticActorLookupRepairWithDirectoryOnlyPlayerEntityIDCollision(t *testing.T) {
	registry := NewEntityRegistry()
	player := newPlayerEntity(7, entityRegistryCharacter("DirectoryOnlyAlpha", 0x02040101, 42, 1700, 2800))
	if !registry.players.Register(player) {
		t.Fatal("expected direct player directory registration to simulate partial map-index loss")
	}
	actor := StaticEntity{Entity: Entity{ID: player.Entity.ID, Kind: EntityKindStaticActor, Name: "MapOnlyGuard"}, Position: NewPosition(42, 1800, 2900), RaceNum: 20300}
	if !registry.maps.RegisterStatic(actor) {
		t.Fatal("expected direct static actor map-index registration to simulate missing non-player directory")
	}

	if lookup, ok := registry.StaticActor(actor.Entity.ID); ok {
		t.Fatalf("expected static actor lookup repair with directory-only player entity collision to fail closed, got %+v", lookup)
	}
	if _, ok := registry.staticActors.ByEntityID(actor.Entity.ID); ok {
		t.Fatal("expected rejected static actor lookup repair not to populate non-player directory")
	}
	playerLookup, ok := registry.players.ByEntityID(player.Entity.ID)
	if !ok || playerLookup.Entity.Name != player.Entity.Name {
		t.Fatalf("expected directory-only player to remain authoritative, got player=%+v ok=%v", playerLookup, ok)
	}
}

func TestEntityRegistryRejectsStaticActorLookupRepairWithDirectoryOnlyPlayerVisibilityVIDCollision(t *testing.T) {
	registry := NewEntityRegistry()
	player := newPlayerEntity(7, entityRegistryCharacter("DirectoryOnlyAlpha", 13, 42, 1700, 2800))
	if !registry.players.Register(player) {
		t.Fatal("expected direct player directory registration to simulate partial map-index loss")
	}
	actor := StaticEntity{Entity: Entity{ID: uint64(player.Entity.VID), Kind: EntityKindStaticActor, Name: "MapOnlyGuard"}, Position: NewPosition(42, 1800, 2900), RaceNum: 20300}
	if !registry.maps.RegisterStatic(actor) {
		t.Fatal("expected direct static actor map-index registration to simulate missing non-player directory")
	}

	if lookup, ok := registry.StaticActorByVID(uint32(actor.Entity.ID)); ok {
		t.Fatalf("expected static actor VID lookup repair with directory-only player visible VID collision to fail closed, got %+v", lookup)
	}
	if lookup, ok := registry.StaticActor(actor.Entity.ID); ok {
		t.Fatalf("expected static actor entity lookup repair with directory-only player visible VID collision to fail closed, got %+v", lookup)
	}
	if actors := registry.AllStaticActors(); len(actors) != 0 {
		t.Fatalf("expected all-static repair with directory-only player visible VID collision to fail closed, got %+v", actors)
	}
	if _, ok := registry.staticActors.ByEntityID(actor.Entity.ID); ok {
		t.Fatal("expected rejected static actor lookup repair not to populate non-player directory")
	}
	playerLookup, ok := registry.players.ByEntityID(player.Entity.ID)
	if !ok || playerLookup.Entity.VID != player.Entity.VID {
		t.Fatalf("expected directory-only player to remain authoritative, got player=%+v ok=%v", playerLookup, ok)
	}
}

func TestEntityRegistryConnectedPlayerSnapshotsSuppressStaticActorDirectoryCollision(t *testing.T) {
	registry := NewEntityRegistry()
	player := newPlayerEntity(7, entityRegistryCharacter("DirectoryOnlyAlpha", 0x02040101, 42, 1700, 2800))
	if !registry.players.Register(player) {
		t.Fatal("expected direct player-directory registration to simulate player map-index loss")
	}
	actor := StaticEntity{Entity: Entity{ID: player.Entity.ID, Kind: EntityKindStaticActor, Name: "DirectoryOnlyGuard"}, Position: NewPosition(42, 1800, 2900), RaceNum: 20300}
	if !registry.staticActors.Register(actor) {
		t.Fatal("expected direct static-actor directory registration to simulate static map-index loss")
	}

	if characters := registry.PlayerCharacters(); len(characters) != 0 {
		t.Fatalf("expected connected-player snapshots to suppress ambiguous directory collision, got %+v", characters)
	}
	if lookup, ok := registry.PlayerByVID(player.Entity.VID); ok {
		t.Fatalf("expected player VID lookup to fail closed over static actor directory collision, got %+v", lookup)
	}
	if lookup, ok := registry.PlayerByName(player.Entity.Name); ok {
		t.Fatalf("expected player exact-name lookup to fail closed over static actor directory collision, got %+v", lookup)
	}
	if playerLookup, ok := registry.Player(player.Entity.ID); !ok || playerLookup.Entity.Name != player.Entity.Name {
		t.Fatalf("expected explicit player entity lookup to remain available for cleanup, got player=%+v ok=%v", playerLookup, ok)
	}
	if actorLookup, ok := registry.StaticActor(actor.Entity.ID); !ok || actorLookup.Entity.Name != actor.Entity.Name {
		t.Fatalf("expected explicit static-actor entity lookup to remain available for cleanup, got actor=%+v ok=%v", actorLookup, ok)
	}
}

func TestEntityRegistryConnectedPlayerSnapshotsSuppressStaticActorDirectoryVisibleIDCollision(t *testing.T) {
	registry := NewEntityRegistry()
	player := newPlayerEntity(7, entityRegistryCharacter("DirectoryOnlyAlpha", 0x02040101, 42, 1700, 2800))
	if !registry.players.Register(player) {
		t.Fatal("expected direct player-directory registration to simulate player map-index loss")
	}
	actor := StaticEntity{Entity: Entity{ID: uint64(player.Entity.VID), Kind: EntityKindStaticActor, Name: "DirectoryOnlyGuard"}, Position: NewPosition(42, 1800, 2900), RaceNum: 20300}
	if !registry.staticActors.Register(actor) {
		t.Fatal("expected direct static-actor directory registration to simulate static map-index loss")
	}

	if characters := registry.PlayerCharacters(); len(characters) != 0 {
		t.Fatalf("expected connected-player snapshots to suppress ambiguous directory visible-ID collision, got %+v", characters)
	}
	if playerLookup, ok := registry.Player(player.Entity.ID); !ok || playerLookup.Entity.Name != player.Entity.Name {
		t.Fatalf("expected explicit player entity lookup to remain available for cleanup, got player=%+v ok=%v", playerLookup, ok)
	}
	if actorLookup, ok := registry.staticActors.ByEntityID(actor.Entity.ID); !ok || actorLookup.Entity.Name != actor.Entity.Name {
		t.Fatalf("expected static-actor directory entry to remain for explicit cleanup, got actor=%+v ok=%v", actorLookup, ok)
	}
}

func TestEntityRegistryAllStaticActorsSuppressPlayerDirectoryCollision(t *testing.T) {
	registry := NewEntityRegistry()
	actor := StaticEntity{Entity: Entity{ID: 7, Kind: EntityKindStaticActor, Name: "DirectoryOnlyGuard"}, Position: NewPosition(42, 1800, 2900), RaceNum: 20300}
	if !registry.staticActors.Register(actor) {
		t.Fatal("expected direct static-actor directory registration to simulate static map-index loss")
	}
	player := newPlayerEntity(actor.Entity.ID, entityRegistryCharacter("DirectoryOnlyAlpha", 0x02040101, 42, 1700, 2800))
	if !registry.players.Register(player) {
		t.Fatal("expected direct player-directory registration to simulate player map-index loss")
	}

	if actors := registry.AllStaticActors(); len(actors) != 0 {
		t.Fatalf("expected all-static snapshot to suppress ambiguous directory collision, got %+v", actors)
	}
	if actorLookup, ok := registry.StaticActor(actor.Entity.ID); !ok || actorLookup.Entity.Name != actor.Entity.Name {
		t.Fatalf("expected explicit static-actor entity lookup to remain available for cleanup, got actor=%+v ok=%v", actorLookup, ok)
	}
	if playerLookup, ok := registry.Player(player.Entity.ID); !ok || playerLookup.Entity.Name != player.Entity.Name {
		t.Fatalf("expected explicit player entity lookup to remain available for cleanup, got player=%+v ok=%v", playerLookup, ok)
	}
}

func TestEntityRegistryAllStaticActorsSuppressPlayerDirectoryVisibleIDCollision(t *testing.T) {
	registry := NewEntityRegistry()
	actor := StaticEntity{Entity: Entity{ID: 0x02040101, Kind: EntityKindStaticActor, Name: "DirectoryOnlyGuard"}, Position: NewPosition(42, 1800, 2900), RaceNum: 20300}
	if !registry.staticActors.Register(actor) {
		t.Fatal("expected direct static-actor directory registration to simulate static map-index loss")
	}
	player := newPlayerEntity(7, entityRegistryCharacter("DirectoryOnlyAlpha", uint32(actor.Entity.ID), 42, 1700, 2800))
	if !registry.players.Register(player) {
		t.Fatal("expected direct player-directory registration to simulate player map-index loss")
	}

	if actors := registry.AllStaticActors(); len(actors) != 0 {
		t.Fatalf("expected all-static snapshot to suppress ambiguous directory visible-ID collision, got %+v", actors)
	}
	if actorLookup, ok := registry.StaticActor(actor.Entity.ID); ok {
		t.Fatalf("expected static-actor lookup to fail closed over player visible-ID collision, got actor=%+v", actorLookup)
	}
	if playerLookup, ok := registry.Player(player.Entity.ID); !ok || playerLookup.Entity.Name != player.Entity.Name {
		t.Fatalf("expected explicit player entity lookup to remain available for cleanup, got player=%+v ok=%v", playerLookup, ok)
	}
}

func TestEntityRegistryReturnsDeterministicSortedPlayerCharacters(t *testing.T) {
	registry := NewEntityRegistry()
	registry.RegisterPlayer(entityRegistryCharacter("Zulu", 0x02040103, 42, 1900, 3000))
	registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 1, 1100, 2100))
	registry.RegisterPlayer(entityRegistryCharacter("Bravo", 0x02040102, 1, 1300, 2300))

	characters := registry.PlayerCharacters()
	if len(characters) != 3 {
		t.Fatalf("expected 3 player characters, got %d", len(characters))
	}
	if characters[0].Name != "Alpha" || characters[1].Name != "Bravo" || characters[2].Name != "Zulu" {
		t.Fatalf("expected deterministic player character order, got %+v", characters)
	}
}

func TestEntityRegistryTracksPlayersByEffectiveMapIndex(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 0, 1100, 2100))
	bravo := registry.RegisterPlayer(entityRegistryCharacter("Bravo", 0x02040102, 42, 1300, 2300))

	bootstrapCharacters := registry.MapCharacters(0)
	if len(bootstrapCharacters) != 1 || bootstrapCharacters[0].Name != "Alpha" {
		t.Fatalf("expected Alpha in effective bootstrap map bucket, got %+v", bootstrapCharacters)
	}
	map42Characters := registry.MapCharacters(42)
	if len(map42Characters) != 1 || map42Characters[0].Name != "Bravo" {
		t.Fatalf("expected Bravo in map 42 bucket, got %+v", map42Characters)
	}

	moved := alpha.Character
	moved.MapIndex = 42
	moved.X = 1700
	moved.Y = 2800
	if !registry.UpdatePlayer(alpha.Entity.ID, moved) {
		t.Fatal("expected Alpha move to update the map index")
	}
	map42Characters = registry.MapCharacters(42)
	if len(map42Characters) != 2 || map42Characters[0].Name != "Alpha" || map42Characters[1].Name != "Bravo" {
		t.Fatalf("expected Alpha and Bravo in sorted map 42 bucket after relocation, got %+v", map42Characters)
	}

	removed, ok := registry.Remove(bravo.Entity.ID)
	if !ok || removed.Entity.ID != bravo.Entity.ID {
		t.Fatalf("expected remove to return Bravo, got entity=%+v ok=%v", removed, ok)
	}
	map42Characters = registry.MapCharacters(42)
	if len(map42Characters) != 1 || map42Characters[0].Name != "Alpha" {
		t.Fatalf("expected only Alpha in map 42 bucket after removal, got %+v", map42Characters)
	}

	occupancy := registry.MapOccupancy()
	if len(occupancy) != 1 || occupancy[0].MapIndex != 42 || len(occupancy[0].Characters) != 1 || occupancy[0].Characters[0].Name != "Alpha" {
		t.Fatalf("expected deterministic map-occupancy snapshot after removal, got %+v", occupancy)
	}
}

func TestEntityRegistryMapReadersRepairMapIndexWhenPlayerDirectoryEntrySurvives(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	if alpha.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed")
	}
	if _, ok := registry.maps.Remove(alpha.Entity.ID); !ok {
		t.Fatal("expected direct map-index removal to simulate player directory-only survival")
	}
	registry.players.mu.Lock()
	registry.players.removeSecondaryIndexesForEntityIDLocked(alpha.Entity.ID)
	registry.players.mu.Unlock()

	characters := registry.MapCharacters(42)
	if len(characters) != 1 || characters[0].Name != "Alpha" || characters[0].VID != alpha.Entity.VID || characters[0].MapIndex != 42 {
		t.Fatalf("expected direct map character reader to repair player map presence from directory, got %+v", characters)
	}
	occupancy := registry.MapOccupancy()
	if len(occupancy) != 1 || occupancy[0].MapIndex != 42 || len(occupancy[0].Characters) != 1 || occupancy[0].Characters[0].Name != "Alpha" {
		t.Fatalf("expected map occupancy to include repaired player directory survivor, got %+v", occupancy)
	}
}

func TestEntityRegistryMapReadersRepairMapIndexWhenStaticActorDirectoryEntrySurvives(t *testing.T) {
	registry := NewEntityRegistry()
	guard, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if !ok {
		t.Fatal("expected static actor registration to succeed")
	}
	if _, ok := registry.maps.RemoveStatic(guard.Entity.ID); !ok {
		t.Fatal("expected direct map-index removal to simulate static actor directory-only survival")
	}
	registry.staticActors.removeVisibilityVIDsForEntityID(guard.Entity.ID)

	actors := registry.StaticActors(42)
	if len(actors) != 1 || actors[0].Entity.ID != guard.Entity.ID || actors[0].Entity.Name != "VillageGuard" || actors[0].Position.MapIndex != 42 {
		t.Fatalf("expected direct static actor map reader to repair static actor map presence from directory, got %+v", actors)
	}
	occupancy := registry.MapOccupancy()
	if len(occupancy) != 1 || occupancy[0].MapIndex != 42 || len(occupancy[0].StaticActors) != 1 || occupancy[0].StaticActors[0].Entity.Name != "VillageGuard" {
		t.Fatalf("expected map occupancy to include repaired static actor directory survivor, got %+v", occupancy)
	}
}

func TestEntityRegistryMapReaderRepairDoesNotShadowMapOnlyOppositeKindEntity(t *testing.T) {
	registry := NewEntityRegistry()
	player := newPlayerEntity(7, entityRegistryCharacter("DirectoryOnlyAlpha", 0x02040101, 42, 1700, 2800))
	if !registry.players.Register(player) {
		t.Fatal("expected direct player-directory registration to simulate player map-index loss")
	}
	registry.players.mu.Lock()
	registry.players.removeSecondaryIndexesForEntityIDLocked(player.Entity.ID)
	registry.players.mu.Unlock()
	actor := StaticEntity{Entity: Entity{ID: player.Entity.ID, Kind: EntityKindStaticActor, Name: "MapOnlyGuard"}, Position: NewPosition(42, 1800, 2900), RaceNum: 20300}
	if !registry.maps.RegisterStatic(actor) {
		t.Fatal("expected direct static actor map-index registration to simulate opposite-kind remnant")
	}
	registry.staticActors.entityIDByVID[uint32(actor.Entity.ID)] = actor.Entity.ID

	occupancy := registry.MapOccupancy()
	if len(occupancy) != 1 || occupancy[0].MapIndex != 42 || len(occupancy[0].Characters) != 0 || len(occupancy[0].StaticActors) != 1 || occupancy[0].StaticActors[0].Entity.Name != "MapOnlyGuard" {
		t.Fatalf("expected map reader repair not to shadow map-only opposite-kind entity, got %+v", occupancy)
	}
	if lookup, ok := registry.maps.StaticActor(actor.Entity.ID); !ok || lookup.Entity.Name != "MapOnlyGuard" {
		t.Fatalf("expected opposite-kind map remnant to remain intact, got actor=%+v ok=%v", lookup, ok)
	}
}

func TestEntityRegistryMapReaderRepairDoesNotShadowMapOnlyPlayerWithStaticDirectoryEntry(t *testing.T) {
	registry := NewEntityRegistry()
	actor := StaticEntity{Entity: Entity{ID: 7, Kind: EntityKindStaticActor, Name: "DirectoryOnlyGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	if !registry.staticActors.Register(actor) {
		t.Fatal("expected direct static-actor directory registration to simulate static map-index loss")
	}
	registry.staticActors.removeVisibilityVIDsForEntityID(actor.Entity.ID)
	player := newPlayerEntity(actor.Entity.ID, entityRegistryCharacter("MapOnlyAlpha", 0x02040101, 42, 1800, 2900))
	if !registry.maps.Register(player) {
		t.Fatal("expected direct player map-index registration to simulate opposite-kind remnant")
	}

	occupancy := registry.MapOccupancy()
	if len(occupancy) != 1 || occupancy[0].MapIndex != 42 || len(occupancy[0].Characters) != 1 || occupancy[0].Characters[0].Name != "MapOnlyAlpha" || len(occupancy[0].StaticActors) != 0 {
		t.Fatalf("expected map reader repair not to shadow map-only player, got %+v", occupancy)
	}
	if lookup, ok := registry.maps.Player(player.Entity.ID); !ok || lookup.Entity.Name != "MapOnlyAlpha" {
		t.Fatalf("expected opposite-kind player map remnant to remain intact, got player=%+v ok=%v", lookup, ok)
	}
}

func TestEntityRegistryMapReaderRepairDoesNotShadowMapOnlyOppositeKindVisibilityVID(t *testing.T) {
	t.Run("player directory survivor", func(t *testing.T) {
		registry := NewEntityRegistry()
		actor := StaticEntity{Entity: Entity{ID: 7, Kind: EntityKindStaticActor, Name: "MapOnlyGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
		if !registry.maps.RegisterStatic(actor) {
			t.Fatal("expected direct static actor map-index registration to simulate opposite-kind visible VID remnant")
		}
		player := newPlayerEntity(99, entityRegistryCharacter("DirectoryOnlyAlpha", uint32(actor.Entity.ID), 42, 1800, 2900))
		if !registry.players.Register(player) {
			t.Fatal("expected direct player-directory registration to simulate player map-index loss")
		}

		occupancy := registry.MapOccupancy()
		if len(occupancy) != 1 || occupancy[0].MapIndex != 42 || len(occupancy[0].Characters) != 0 || len(occupancy[0].StaticActors) != 1 || occupancy[0].StaticActors[0].Entity.Name != "MapOnlyGuard" {
			t.Fatalf("expected player map repair not to shadow map-only static actor visible VID, got %+v", occupancy)
		}
	})

	t.Run("static actor directory survivor", func(t *testing.T) {
		registry := NewEntityRegistry()
		actor := StaticEntity{Entity: Entity{ID: 0x02040101, Kind: EntityKindStaticActor, Name: "DirectoryOnlyGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
		if !registry.staticActors.Register(actor) {
			t.Fatal("expected direct static-actor directory registration to simulate static map-index loss")
		}
		player := newPlayerEntity(7, entityRegistryCharacter("MapOnlyAlpha", uint32(actor.Entity.ID), 42, 1800, 2900))
		if !registry.maps.Register(player) {
			t.Fatal("expected direct player map-index registration to simulate opposite-kind visible VID remnant")
		}

		occupancy := registry.MapOccupancy()
		if len(occupancy) != 1 || occupancy[0].MapIndex != 42 || len(occupancy[0].Characters) != 1 || occupancy[0].Characters[0].Name != "MapOnlyAlpha" || len(occupancy[0].StaticActors) != 0 {
			t.Fatalf("expected static actor map repair not to shadow map-only player visible VID, got %+v", occupancy)
		}
	})
}

func TestEntityRegistryUpdateRepairsPlayerDirectoryWhenPlayerDirectoryEntryAlreadyMissing(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	if alpha.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed")
	}
	if _, ok := registry.players.Remove(alpha.Entity.ID); !ok {
		t.Fatal("expected direct player-directory removal to simulate partial teardown")
	}

	moved := alpha.Character
	moved.MapIndex = 99
	moved.X = 1900
	moved.Y = 2900
	if !registry.UpdatePlayer(alpha.Entity.ID, moved) {
		t.Fatal("expected player update to repair the missing player-directory entry from surviving map presence")
	}

	lookup, ok := registry.Player(alpha.Entity.ID)
	if !ok || lookup.Character.MapIndex != 99 || lookup.Character.X != 1900 || lookup.Character.Y != 2900 {
		t.Fatalf("expected repaired player lookup with updated position, got entity=%+v ok=%v", lookup, ok)
	}
	byVID, ok := registry.PlayerByVID(alpha.Entity.VID)
	if !ok || byVID.Entity.ID != alpha.Entity.ID {
		t.Fatalf("expected repaired VID lookup to return Alpha, got entity=%+v ok=%v", byVID, ok)
	}
	byName, ok := registry.PlayerByName(alpha.Entity.Name)
	if !ok || byName.Entity.ID != alpha.Entity.ID {
		t.Fatalf("expected repaired exact-name lookup to return Alpha, got entity=%+v ok=%v", byName, ok)
	}
	if oldMapCharacters := registry.MapCharacters(42); len(oldMapCharacters) != 0 {
		t.Fatalf("expected old map bucket to be cleared after repair update, got %+v", oldMapCharacters)
	}
	newMapCharacters := registry.MapCharacters(99)
	if len(newMapCharacters) != 1 || newMapCharacters[0].Name != "Alpha" || newMapCharacters[0].X != 1900 || newMapCharacters[0].Y != 2900 {
		t.Fatalf("expected repaired map occupancy on destination map, got %+v", newMapCharacters)
	}
}

func TestEntityRegistryRemoveClearsMapOccupancyWhenPlayerDirectoryEntryAlreadyMissing(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	if alpha.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed")
	}
	if _, ok := registry.players.Remove(alpha.Entity.ID); !ok {
		t.Fatal("expected direct player-directory removal to simulate partial teardown")
	}

	removed, ok := registry.Remove(alpha.Entity.ID)
	if !ok || removed.Entity.ID != alpha.Entity.ID {
		t.Fatalf("expected entity removal to still succeed after player-directory loss, got entity=%+v ok=%v", removed, ok)
	}
	if mapCharacters := registry.MapCharacters(42); len(mapCharacters) != 0 {
		t.Fatalf("expected map occupancy to be cleared after tolerant remove, got %+v", mapCharacters)
	}
	if occupancy := registry.MapOccupancy(); len(occupancy) != 0 {
		t.Fatalf("expected no map-occupancy snapshots after tolerant remove, got %+v", occupancy)
	}
}

func TestEntityRegistryRemoveUsesEffectiveMapWhenPlayerDirectoryMissingAndDuplicateMapBucketsSurvive(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	if alpha.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed")
	}
	if _, ok := registry.players.Remove(alpha.Entity.ID); !ok {
		t.Fatal("expected direct player-directory removal to simulate partial teardown")
	}
	stale := newPlayerEntity(alpha.Entity.ID, entityRegistryCharacter("StaleAlpha", alpha.Entity.VID, 42, 1100, 2100))
	current := newPlayerEntity(alpha.Entity.ID, entityRegistryCharacter("AlphaMoved", 0x02040111, 77, 1900, 3000))
	registry.maps.mu.Lock()
	delete(registry.maps.byEntityID, alpha.Entity.ID)
	registry.maps.effectiveMapByEntityID[alpha.Entity.ID] = 77
	registry.maps.byMapIndex[42] = map[uint64]PlayerEntity{alpha.Entity.ID: stale}
	registry.maps.byMapIndex[77] = map[uint64]PlayerEntity{alpha.Entity.ID: current}
	registry.maps.mu.Unlock()

	removed, ok := registry.Remove(alpha.Entity.ID)
	if !ok || removed.Entity.ID != alpha.Entity.ID || removed.Entity.Name != "AlphaMoved" || removed.Character.MapIndex != 77 || removed.Character.X != 1900 || removed.Character.Y != 3000 {
		t.Fatalf("expected entity removal to return effective-map player, got entity=%+v ok=%v", removed, ok)
	}
	if occupancy := registry.MapOccupancy(); len(occupancy) != 0 {
		t.Fatalf("expected duplicate map-only player buckets to be cleared after removal, got %+v", occupancy)
	}
}

func TestEntityRegistryRemoveClearsPlayerLookupWhenMapIndexEntryAlreadyMissing(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	if alpha.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed")
	}
	if _, ok := registry.maps.Remove(alpha.Entity.ID); !ok {
		t.Fatal("expected direct map-index removal to simulate partial teardown")
	}

	removed, ok := registry.Remove(alpha.Entity.ID)
	if !ok || removed.Entity.ID != alpha.Entity.ID {
		t.Fatalf("expected entity removal to still succeed after map-index loss, got entity=%+v ok=%v", removed, ok)
	}
	if _, ok := registry.Player(alpha.Entity.ID); ok {
		t.Fatal("expected player lookup to be cleared after tolerant remove")
	}
	if _, ok := registry.PlayerByVID(alpha.Entity.VID); ok {
		t.Fatal("expected player VID lookup to be cleared after tolerant remove")
	}
	if occupancy := registry.MapOccupancy(); len(occupancy) != 0 {
		t.Fatalf("expected no map-occupancy snapshots after tolerant remove, got %+v", occupancy)
	}
}

func TestEntityRegistryPlayerLookupRepairsPlayerDirectoryWhenMapIndexEntrySurvives(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	if alpha.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed")
	}
	if _, ok := registry.players.Remove(alpha.Entity.ID); !ok {
		t.Fatal("expected direct player-directory removal to simulate partial teardown")
	}

	lookup, ok := registry.Player(alpha.Entity.ID)
	if !ok || lookup.Entity.ID != alpha.Entity.ID || lookup.Character.MapIndex != 42 {
		t.Fatalf("expected player lookup to repair from map-index presence, got entity=%+v ok=%v", lookup, ok)
	}
	byVID, ok := registry.PlayerByVID(alpha.Entity.VID)
	if !ok || byVID.Entity.ID != alpha.Entity.ID {
		t.Fatalf("expected repaired VID lookup to return Alpha, got entity=%+v ok=%v", byVID, ok)
	}
	byName, ok := registry.PlayerByName(alpha.Entity.Name)
	if !ok || byName.Entity.ID != alpha.Entity.ID {
		t.Fatalf("expected repaired exact-name lookup to return Alpha, got entity=%+v ok=%v", byName, ok)
	}
}

func TestEntityRegistryPlayerByVIDRepairsPlayerDirectoryWhenMapIndexEntrySurvives(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	if alpha.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed")
	}
	if _, ok := registry.players.Remove(alpha.Entity.ID); !ok {
		t.Fatal("expected direct player-directory removal to simulate partial teardown")
	}

	lookup, ok := registry.PlayerByVID(alpha.Entity.VID)
	if !ok || lookup.Entity.ID != alpha.Entity.ID || lookup.Character.MapIndex != 42 {
		t.Fatalf("expected VID lookup to repair from map-index presence, got entity=%+v ok=%v", lookup, ok)
	}
	byName, ok := registry.PlayerByName(alpha.Entity.Name)
	if !ok || byName.Entity.ID != alpha.Entity.ID {
		t.Fatalf("expected repaired exact-name lookup to return Alpha, got entity=%+v ok=%v", byName, ok)
	}
}

func TestEntityRegistryPlayerByNameRepairsPlayerDirectoryWhenMapIndexEntrySurvives(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	if alpha.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed")
	}
	if _, ok := registry.players.Remove(alpha.Entity.ID); !ok {
		t.Fatal("expected direct player-directory removal to simulate partial teardown")
	}

	lookup, ok := registry.PlayerByName(alpha.Entity.Name)
	if !ok || lookup.Entity.ID != alpha.Entity.ID || lookup.Character.MapIndex != 42 {
		t.Fatalf("expected exact-name lookup to repair from map-index presence, got entity=%+v ok=%v", lookup, ok)
	}
	byVID, ok := registry.PlayerByVID(alpha.Entity.VID)
	if !ok || byVID.Entity.ID != alpha.Entity.ID {
		t.Fatalf("expected repaired VID lookup to return Alpha, got entity=%+v ok=%v", byVID, ok)
	}
}

func TestEntityRegistryPlayerCharactersRepairsPlayerDirectoryWhenMapIndexEntrySurvives(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	if alpha.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed")
	}
	if _, ok := registry.players.Remove(alpha.Entity.ID); !ok {
		t.Fatal("expected direct player-directory removal to simulate partial teardown")
	}

	characters := registry.PlayerCharacters()
	if len(characters) != 1 || characters[0].Name != "Alpha" || characters[0].VID != alpha.Entity.VID || characters[0].MapIndex != 42 {
		t.Fatalf("expected player snapshot reader to repair from map-index presence, got %+v", characters)
	}
	byVID, ok := registry.PlayerByVID(alpha.Entity.VID)
	if !ok || byVID.Entity.ID != alpha.Entity.ID || byVID.Entity.Name != "Alpha" {
		t.Fatalf("expected repaired player directory to restore VID lookup, got entity=%+v ok=%v", byVID, ok)
	}
	byName, ok := registry.PlayerByName(alpha.Entity.Name)
	if !ok || byName.Entity.ID != alpha.Entity.ID {
		t.Fatalf("expected repaired player directory to restore exact-name lookup, got entity=%+v ok=%v", byName, ok)
	}
}

func TestEntityRegistryRejectsPlayerRegistrationWithMapOnlyPlayerVIDCollision(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	if alpha.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed")
	}
	if _, ok := registry.players.Remove(alpha.Entity.ID); !ok {
		t.Fatal("expected direct player-directory removal to simulate partial teardown")
	}

	candidate := registry.RegisterPlayer(entityRegistryCharacter("Bravo", alpha.Entity.VID, 99, 1900, 3000))
	if candidate.Entity.ID != 0 {
		t.Fatalf("expected player registration with map-only VID collision to fail closed, got %+v", candidate)
	}
	lookup, ok := registry.maps.PlayerByVID(alpha.Entity.VID)
	if !ok || lookup.Entity.ID != alpha.Entity.ID || lookup.Entity.Name != alpha.Entity.Name {
		t.Fatalf("expected original map-only player presence to remain authoritative, got player=%+v ok=%v", lookup, ok)
	}
	if characters := registry.MapCharacters(99); len(characters) != 0 {
		t.Fatalf("expected rejected player not to enter destination map, got %+v", characters)
	}
	if next := registry.NextEntityID(); next != 2 {
		t.Fatalf("expected rejected map-only VID collision not to consume an entity ID, got next=%d", next)
	}
}

func TestEntityRegistryRejectsPlayerRegistrationWithMapOnlyPlayerNameCollision(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	if alpha.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed")
	}
	if _, ok := registry.players.Remove(alpha.Entity.ID); !ok {
		t.Fatal("expected direct player-directory removal to simulate partial teardown")
	}

	candidate := registry.RegisterPlayer(entityRegistryCharacter(alpha.Entity.Name, 0x02040102, 99, 1900, 3000))
	if candidate.Entity.ID != 0 {
		t.Fatalf("expected player registration with map-only exact-name collision to fail closed, got %+v", candidate)
	}
	lookup, ok := registry.maps.PlayerByName(alpha.Entity.Name)
	if !ok || lookup.Entity.ID != alpha.Entity.ID || lookup.Entity.VID != alpha.Entity.VID {
		t.Fatalf("expected original map-only player name to remain authoritative, got player=%+v ok=%v", lookup, ok)
	}
	if characters := registry.MapCharacters(99); len(characters) != 0 {
		t.Fatalf("expected rejected player not to enter destination map, got %+v", characters)
	}
	if next := registry.NextEntityID(); next != 2 {
		t.Fatalf("expected rejected map-only exact-name collision not to consume an entity ID, got next=%d", next)
	}
}

func TestEntityRegistryRejectsPlayerUpdateWithMapOnlyPlayerVIDCollision(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	if alpha.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed")
	}
	bravo := registry.RegisterPlayer(entityRegistryCharacter("Bravo", 0x02040102, 99, 1900, 3000))
	if bravo.Entity.ID == 0 {
		t.Fatal("expected second player registration to succeed")
	}
	if _, ok := registry.players.Remove(alpha.Entity.ID); !ok {
		t.Fatal("expected direct player-directory removal to simulate partial teardown")
	}

	updated := bravo.Character
	updated.VID = alpha.Entity.VID
	updated.ID = alpha.Entity.VID
	updated.X = 2100
	updated.Y = 3200
	if registry.UpdatePlayer(bravo.Entity.ID, updated) {
		t.Fatal("expected player update with map-only VID collision to fail closed")
	}
	bravoLookup, ok := registry.Player(bravo.Entity.ID)
	if !ok || bravoLookup.Entity.VID != bravo.Entity.VID || bravoLookup.Character.VID != bravo.Character.VID || bravoLookup.Character.X != bravo.Character.X {
		t.Fatalf("expected updated player to remain unchanged after rejected VID collision, got player=%+v ok=%v", bravoLookup, ok)
	}
	alphaLookup, ok := registry.maps.PlayerByVID(alpha.Entity.VID)
	if !ok || alphaLookup.Entity.ID != alpha.Entity.ID || alphaLookup.Entity.Name != alpha.Entity.Name {
		t.Fatalf("expected map-only player VID owner to remain intact, got player=%+v ok=%v", alphaLookup, ok)
	}
}

func TestEntityRegistryRejectsPlayerUpdateWithMapOnlyPlayerNameCollision(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	if alpha.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed")
	}
	bravo := registry.RegisterPlayer(entityRegistryCharacter("Bravo", 0x02040102, 99, 1900, 3000))
	if bravo.Entity.ID == 0 {
		t.Fatal("expected second player registration to succeed")
	}
	if _, ok := registry.players.Remove(alpha.Entity.ID); !ok {
		t.Fatal("expected direct player-directory removal to simulate partial teardown")
	}

	updated := bravo.Character
	updated.Name = alpha.Entity.Name
	updated.X = 2100
	updated.Y = 3200
	if registry.UpdatePlayer(bravo.Entity.ID, updated) {
		t.Fatal("expected player update with map-only exact-name collision to fail closed")
	}
	bravoLookup, ok := registry.Player(bravo.Entity.ID)
	if !ok || bravoLookup.Entity.Name != bravo.Entity.Name || bravoLookup.Character.Name != bravo.Character.Name || bravoLookup.Character.X != bravo.Character.X {
		t.Fatalf("expected updated player to remain unchanged after rejected name collision, got player=%+v ok=%v", bravoLookup, ok)
	}
	alphaLookup, ok := registry.maps.PlayerByName(alpha.Entity.Name)
	if !ok || alphaLookup.Entity.ID != alpha.Entity.ID || alphaLookup.Entity.VID != alpha.Entity.VID {
		t.Fatalf("expected map-only player name owner to remain intact, got player=%+v ok=%v", alphaLookup, ok)
	}
}

func TestEntityRegistryPlayerRegistrationReclaimsNonCanonicalPlayerDirectoryAliases(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("AlphaPrime", 0x02040111, 42, 1700, 2800))
	if alpha.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed")
	}
	registry.players.entityIDByVID[0x02040101] = alpha.Entity.ID
	registry.players.entityIDByName["Alpha"] = alpha.Entity.ID

	bravo := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 99, 1900, 3000))
	if bravo.Entity.ID == 0 {
		t.Fatal("expected player registration to reclaim stale non-canonical directory aliases")
	}
	byOldVID, ok := registry.PlayerByVID(0x02040101)
	if !ok || byOldVID.Entity.ID != bravo.Entity.ID || byOldVID.Entity.Name != "Alpha" {
		t.Fatalf("expected old VID to resolve to new Alpha player, got player=%+v ok=%v", byOldVID, ok)
	}
	byOldName, ok := registry.PlayerByName("Alpha")
	if !ok || byOldName.Entity.ID != bravo.Entity.ID || byOldName.Entity.VID != 0x02040101 {
		t.Fatalf("expected old exact name to resolve to new Alpha player, got player=%+v ok=%v", byOldName, ok)
	}
	alphaLookup, ok := registry.Player(alpha.Entity.ID)
	if !ok || alphaLookup.Entity.Name != "AlphaPrime" || alphaLookup.Entity.VID != 0x02040111 {
		t.Fatalf("expected AlphaPrime canonical identity to stay intact, got player=%+v ok=%v", alphaLookup, ok)
	}
	if next := registry.NextEntityID(); next != 3 {
		t.Fatalf("expected reclaimed registration to consume only one new entity ID, got next=%d", next)
	}
}

func TestEntityRegistryPlayerUpdateReclaimsNonCanonicalPlayerDirectoryAliases(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("AlphaPrime", 0x02040111, 42, 1700, 2800))
	if alpha.Entity.ID == 0 {
		t.Fatal("expected first player registration to succeed")
	}
	bravo := registry.RegisterPlayer(entityRegistryCharacter("Bravo", 0x02040102, 99, 1900, 3000))
	if bravo.Entity.ID == 0 {
		t.Fatal("expected second player registration to succeed")
	}
	registry.players.entityIDByVID[0x02040101] = alpha.Entity.ID
	registry.players.entityIDByName["Alpha"] = alpha.Entity.ID

	updated := bravo.Character
	updated.VID = 0x02040101
	updated.ID = 0x02040101
	updated.Name = "Alpha"
	updated.X = 2100
	updated.Y = 3200
	if !registry.UpdatePlayer(bravo.Entity.ID, updated) {
		t.Fatal("expected player update to reclaim stale non-canonical directory aliases")
	}
	byOldVID, ok := registry.PlayerByVID(0x02040101)
	if !ok || byOldVID.Entity.ID != bravo.Entity.ID || byOldVID.Entity.Name != "Alpha" || byOldVID.Character.X != 2100 {
		t.Fatalf("expected old VID to resolve to updated Alpha player, got player=%+v ok=%v", byOldVID, ok)
	}
	byOldName, ok := registry.PlayerByName("Alpha")
	if !ok || byOldName.Entity.ID != bravo.Entity.ID || byOldName.Entity.VID != 0x02040101 {
		t.Fatalf("expected old exact name to resolve to updated Alpha player, got player=%+v ok=%v", byOldName, ok)
	}
	alphaLookup, ok := registry.Player(alpha.Entity.ID)
	if !ok || alphaLookup.Entity.Name != "AlphaPrime" || alphaLookup.Entity.VID != 0x02040111 {
		t.Fatalf("expected AlphaPrime canonical identity to stay intact, got player=%+v ok=%v", alphaLookup, ok)
	}
}

func TestStaticActorVisibilityVIDRejectsUnencodableRaceNum(t *testing.T) {
	if vid, ok := StaticActorVisibilityVID(StaticEntity{Entity: Entity{ID: 99}, RaceNum: 0}); ok {
		t.Fatalf("expected zero race_num to be rejected for static actor visibility VID, got vid=%d", vid)
	}
	if vid, ok := StaticActorVisibilityVID(StaticEntity{Entity: Entity{ID: 99}, RaceNum: uint32(^uint16(0)) + 1}); ok {
		t.Fatalf("expected overflowing race_num to be rejected for static actor visibility VID, got vid=%d", vid)
	}
	if vid, ok := StaticActorVisibilityVID(StaticEntity{Entity: Entity{ID: uint64(^uint32(0)) + 1}, RaceNum: 20300}); ok {
		t.Fatalf("expected overflowing entity ID to be rejected for static actor visibility VID, got vid=%d", vid)
	}
	if vid, ok := StaticActorVisibilityVID(StaticEntity{Entity: Entity{ID: 99, VID: 0x02040199}, RaceNum: 20300}); ok {
		t.Fatalf("expected explicit static actor entity VID to be rejected for derived visibility VID, got vid=%d", vid)
	}
}

func TestEntityRegistryRejectsStaticActorEntityIDAboveVisibilityVIDRange(t *testing.T) {
	registry := NewEntityRegistry()
	overflowID := uint64(^uint32(0)) + 1

	actor, ok := registry.RegisterStaticActorWithID(StaticEntity{Entity: Entity{ID: overflowID, Name: "OverflowGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if ok {
		t.Fatalf("expected static actor with unencodable visibility VID to fail closed, got %+v", actor)
	}
	if next := registry.NextEntityID(); next != 1 {
		t.Fatalf("expected rejected static actor not to consume entity ID, got next=%d", next)
	}
	if actors := registry.AllStaticActors(); len(actors) != 0 {
		t.Fatalf("expected rejected static actor not to enter runtime snapshots, got %+v", actors)
	}
	if actors := registry.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected rejected static actor not to enter map presence, got %+v", actors)
	}
}

func TestEntityRegistryRejectsExplicitStaticActorEntityVID(t *testing.T) {
	registry := NewEntityRegistry()
	actor, ok := registry.RegisterStaticActorWithID(StaticEntity{Entity: Entity{ID: 7, VID: 0x02040107, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if ok {
		t.Fatalf("expected static actor with explicit entity VID to fail closed, got %+v", actor)
	}
	if _, ok := registry.StaticActor(7); ok {
		t.Fatal("expected rejected static actor not to be registered")
	}
	if _, ok := registry.StaticActorByVID(7); ok {
		t.Fatal("expected rejected static actor not to claim canonical visibility VID")
	}
	if next := registry.NextEntityID(); next != 1 {
		t.Fatalf("expected rejected static actor not to consume entity ID, got next=%d", next)
	}
}

func TestEntityRegistryRejectsInvalidStaticActorNames(t *testing.T) {
	registry := NewEntityRegistry()
	actor, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: string([]byte{'B', 'a', 'd', 0xff})}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if ok {
		t.Fatalf("expected invalid UTF-8 static actor name to fail closed, got %+v", actor)
	}
	if next := registry.NextEntityID(); next != 1 {
		t.Fatalf("expected rejected static actor not to consume entity ID, got next=%d", next)
	}
	if actors := registry.AllStaticActors(); len(actors) != 0 {
		t.Fatalf("expected rejected static actor not to enter runtime snapshots, got %+v", actors)
	}
	if actors := registry.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected rejected static actor not to enter map presence, got %+v", actors)
	}
}

func TestEntityRegistryRejectsInvalidStaticActorNameUpdates(t *testing.T) {
	registry := NewEntityRegistry()
	actor, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if !ok {
		t.Fatal("expected static actor registration to succeed")
	}

	updated := actor
	updated.Entity.Name = string([]byte{'B', 'a', 'd', 0xff})
	updated.Position = NewPosition(99, 900, 1200)
	if result, ok := registry.UpdateStaticActor(updated); ok {
		t.Fatalf("expected invalid UTF-8 static actor name update to fail closed, got %+v", result)
	}
	lookup, ok := registry.StaticActor(actor.Entity.ID)
	if !ok || lookup.Entity.Name != "VillageGuard" || lookup.Position != actor.Position {
		t.Fatalf("expected rejected name update to preserve original actor, got actor=%+v ok=%v", lookup, ok)
	}
	actors := registry.StaticActors(42)
	if len(actors) != 1 || actors[0].Entity.ID != actor.Entity.ID || actors[0].Entity.Name != "VillageGuard" {
		t.Fatalf("expected rejected name update to preserve original map presence, got %+v", actors)
	}
	if actors := registry.StaticActors(99); len(actors) != 0 {
		t.Fatalf("expected rejected name update not to insert destination map presence, got %+v", actors)
	}
}

func TestEntityRegistryRegistersAndLooksUpStaticActors(t *testing.T) {
	registry := NewEntityRegistry()
	registered, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if !ok {
		t.Fatal("expected static actor registration to succeed")
	}
	if registered.Entity.ID == 0 || registered.Entity.Kind != EntityKindStaticActor || registered.Entity.Name != "VillageGuard" {
		t.Fatalf("unexpected registered static actor: %+v", registered)
	}
	lookup, ok := registry.StaticActor(registered.Entity.ID)
	if !ok || lookup.Entity.ID != registered.Entity.ID || lookup.Position != registered.Position || lookup.RaceNum != 20300 {
		t.Fatalf("expected static actor lookup to round-trip, got actor=%+v ok=%v", lookup, ok)
	}
	actors := registry.StaticActors(42)
	if len(actors) != 1 || actors[0].Entity.ID != registered.Entity.ID {
		t.Fatalf("expected static actor map snapshot for map 42, got %+v", actors)
	}
}

func TestEntityRegistryRejectsUnencodableStaticActorRaceNum(t *testing.T) {
	registry := NewEntityRegistry()
	actor, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "InvisibleOverflow"}, Position: NewPosition(42, 1700, 2800), RaceNum: uint32(^uint16(0)) + 1})
	if ok {
		t.Fatalf("expected unencodable static actor race_num to fail closed, got %+v", actor)
	}
	if actor, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "ZeroRace"}, Position: NewPosition(42, 1800, 2900), RaceNum: 0}); ok {
		t.Fatalf("expected zero static actor race_num to fail closed, got %+v", actor)
	}
	if next := registry.NextEntityID(); next != 1 {
		t.Fatalf("expected rejected static actor registration not to consume an entity ID, got next=%d", next)
	}
	if actors := registry.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected rejected static actors not to enter map occupancy, got %+v", actors)
	}
}

func TestEntityRegistryRejectsStaticActorUpdateToUnencodableRaceNum(t *testing.T) {
	registry := NewEntityRegistry()
	guard, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if !ok {
		t.Fatal("expected static actor registration to succeed")
	}

	updated := guard
	updated.RaceNum = uint32(^uint16(0)) + 1
	if actor, ok := registry.UpdateStaticActor(updated); ok {
		t.Fatalf("expected unencodable static actor race_num update to fail closed, got %+v", actor)
	}
	lookup, ok := registry.StaticActor(guard.Entity.ID)
	if !ok || lookup.RaceNum != 20300 || lookup.Entity.Name != "VillageGuard" {
		t.Fatalf("expected failed race_num update to preserve original actor, got actor=%+v ok=%v", lookup, ok)
	}
	if actors := registry.StaticActors(42); len(actors) != 1 || actors[0].RaceNum != 20300 {
		t.Fatalf("expected failed race_num update to preserve map occupancy, got %+v", actors)
	}
}

func TestEntityRegistryRejectsStaticActorUpdateWithExplicitEntityVID(t *testing.T) {
	registry := NewEntityRegistry()
	actor, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if !ok {
		t.Fatal("expected static actor registration to succeed")
	}
	updated := actor
	updated.Entity.VID = 0x02040107
	updated.Entity.Name = "VillageGuardMoved"
	updated.Position = NewPosition(99, 900, 1200)
	if result, ok := registry.UpdateStaticActor(updated); ok {
		t.Fatalf("expected static actor update with explicit entity VID to fail closed, got %+v", result)
	}
	lookup, ok := registry.StaticActor(actor.Entity.ID)
	if !ok || lookup.Entity.Name != "VillageGuard" || lookup.Entity.VID != 0 || lookup.Position != actor.Position {
		t.Fatalf("expected original static actor to remain after rejected explicit VID update, got actor=%+v ok=%v", lookup, ok)
	}
}

func TestEntityRegistryRejectsExplicitStaticActorIDAlreadyOwnedByPlayer(t *testing.T) {
	registry := NewEntityRegistry()
	player := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	if player.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed")
	}

	if actor, ok := registry.RegisterStaticActorWithID(StaticEntity{Entity: Entity{ID: player.Entity.ID, Name: "CollidingGuard"}, Position: NewPosition(42, 1800, 2900), RaceNum: 20300}); ok {
		t.Fatalf("expected explicit static actor ID colliding with player to fail closed, got %+v", actor)
	}
	if lookup, ok := registry.Player(player.Entity.ID); !ok || lookup.Entity.Name != "Alpha" {
		t.Fatalf("expected original player entity to remain registered after rejected static actor, got entity=%+v ok=%v", lookup, ok)
	}
	if actor, ok := registry.StaticActor(uint64(player.Entity.ID)); ok {
		t.Fatalf("expected colliding static actor to stay absent, got %+v", actor)
	}
}

func TestEntityRegistryRejectsExplicitStaticActorIDAlreadyOwnedByMapOnlyPlayer(t *testing.T) {
	registry := NewEntityRegistry()
	player := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	if player.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed")
	}
	if _, ok := registry.players.Remove(player.Entity.ID); !ok {
		t.Fatal("expected direct player-directory removal to simulate partial index loss")
	}

	if actor, ok := registry.RegisterStaticActorWithID(StaticEntity{Entity: Entity{ID: player.Entity.ID, Name: "CollidingGuard"}, Position: NewPosition(42, 1800, 2900), RaceNum: 20300}); ok {
		t.Fatalf("expected explicit static actor ID colliding with map-only player to fail closed, got %+v", actor)
	}
	lookup, ok := registry.maps.Remove(player.Entity.ID)
	if !ok || lookup.Entity.Name != "Alpha" {
		t.Fatalf("expected map-only player presence to remain after rejected static actor, got entity=%+v ok=%v", lookup, ok)
	}
	if actor, ok := registry.StaticActor(player.Entity.ID); ok {
		t.Fatalf("expected colliding static actor to stay absent, got %+v", actor)
	}
}

func TestEntityRegistryStaticActorsPreserveInteractionMetadata(t *testing.T) {
	registry := NewEntityRegistry()
	registered, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300, InteractionKind: "talk", InteractionRef: "npc:village_guard"})
	if !ok {
		t.Fatal("expected static actor registration with interaction metadata to succeed")
	}
	lookup, ok := registry.StaticActor(registered.Entity.ID)
	if !ok {
		t.Fatal("expected static actor lookup to succeed")
	}
	if lookup.InteractionKind != "talk" || lookup.InteractionRef != "npc:village_guard" {
		t.Fatalf("expected interaction metadata to round-trip through registry lookup, got %+v", lookup)
	}

	updated := lookup
	updated.InteractionKind = "info"
	updated.InteractionRef = "lore:village_guard"
	result, ok := registry.UpdateStaticActor(updated)
	if !ok {
		t.Fatal("expected static actor update with interaction metadata to succeed")
	}
	if result.InteractionKind != "info" || result.InteractionRef != "lore:village_guard" {
		t.Fatalf("expected updated interaction metadata in result, got %+v", result)
	}
	actors := registry.AllStaticActors()
	if len(actors) != 1 || actors[0].InteractionKind != "info" || actors[0].InteractionRef != "lore:village_guard" {
		t.Fatalf("expected interaction metadata in static actor snapshot, got %+v", actors)
	}
}

func TestEntityRegistryRejectsPathAmbiguousStaticActorInteractionRef(t *testing.T) {
	registry := NewEntityRegistry()
	if actor, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300, InteractionKind: "talk", InteractionRef: "npc/village_guard"}); ok {
		t.Fatalf("expected path-ambiguous static actor interaction ref to fail closed, got %+v", actor)
	}
	if actors := registry.AllStaticActors(); len(actors) != 0 {
		t.Fatalf("expected rejected static actor not to be retained, got %+v", actors)
	}
}

func TestEntityRegistryRejectsUnsupportedStaticActorInteractionKind(t *testing.T) {
	registry := NewEntityRegistry()
	if actor, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "QuestMarker"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300, InteractionKind: "quest", InteractionRef: "quest:first_steps"}); ok {
		t.Fatalf("expected unsupported interaction kind registration to fail closed, got %+v", actor)
	}
	if actors := registry.AllStaticActors(); len(actors) != 0 {
		t.Fatalf("expected rejected static actor not to be retained, got %+v", actors)
	}

	registered, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300, InteractionKind: "talk", InteractionRef: "npc:village_guard"})
	if !ok {
		t.Fatal("expected supported interaction kind registration to succeed")
	}
	updated := registered
	updated.InteractionKind = "quest"
	updated.InteractionRef = "quest:first_steps"
	if actor, ok := registry.UpdateStaticActor(updated); ok {
		t.Fatalf("expected unsupported interaction kind update to fail closed, got %+v", actor)
	}
	lookup, ok := registry.StaticActor(registered.Entity.ID)
	if !ok || lookup.InteractionKind != "talk" || lookup.InteractionRef != "npc:village_guard" {
		t.Fatalf("expected original interaction metadata to survive rejected update, got actor=%+v ok=%v", lookup, ok)
	}
}

func TestEntityRegistryLooksUpStaticActorsByVisibilityVID(t *testing.T) {
	registry := NewEntityRegistry()
	registered, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if !ok {
		t.Fatal("expected static actor registration to succeed")
	}

	lookup, ok := registry.StaticActorByVID(uint32(registered.Entity.ID))
	if !ok || lookup.Entity.ID != registered.Entity.ID || lookup.Entity.Name != registered.Entity.Name {
		t.Fatalf("expected static actor VID lookup to return VillageGuard, got actor=%+v ok=%v", lookup, ok)
	}
	if _, ok := registry.StaticActorByVID(999); ok {
		t.Fatal("expected missing static actor VID lookup to fail")
	}
}

func TestEntityRegistryStaticActorLookupRepairsNonPlayerDirectoryWhenMapIndexEntrySurvives(t *testing.T) {
	registry := NewEntityRegistry()
	guard, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if !ok {
		t.Fatal("expected guard registration to succeed")
	}
	if _, ok := registry.staticActors.Remove(guard.Entity.ID); !ok {
		t.Fatal("expected direct non-player-directory removal to simulate partial teardown")
	}

	lookup, ok := registry.StaticActor(guard.Entity.ID)
	if !ok || lookup.Entity.ID != guard.Entity.ID || lookup.Entity.Name != guard.Entity.Name {
		t.Fatalf("expected static actor lookup to repair from map-index presence, got actor=%+v ok=%v", lookup, ok)
	}
	byVID, ok := registry.StaticActorByVID(uint32(guard.Entity.ID))
	if !ok || byVID.Entity.ID != guard.Entity.ID || byVID.Entity.Name != guard.Entity.Name {
		t.Fatalf("expected repaired visibility-VID lookup to return guard, got actor=%+v ok=%v", byVID, ok)
	}
	actors := registry.AllStaticActors()
	if len(actors) != 1 || actors[0].Entity.ID != guard.Entity.ID || actors[0].Entity.Name != guard.Entity.Name {
		t.Fatalf("expected repaired static actor directory snapshot, got %+v", actors)
	}
}

func TestEntityRegistryStaticActorByVIDRepairsNonPlayerDirectoryWhenMapIndexEntrySurvives(t *testing.T) {
	registry := NewEntityRegistry()
	guard, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if !ok {
		t.Fatal("expected guard registration to succeed")
	}
	if _, ok := registry.staticActors.Remove(guard.Entity.ID); !ok {
		t.Fatal("expected direct non-player-directory removal to simulate partial teardown")
	}

	lookup, ok := registry.StaticActorByVID(uint32(guard.Entity.ID))
	if !ok || lookup.Entity.ID != guard.Entity.ID || lookup.Entity.Name != guard.Entity.Name {
		t.Fatalf("expected static actor visibility-VID lookup to repair from map-index presence, got actor=%+v ok=%v", lookup, ok)
	}
	byID, ok := registry.StaticActor(guard.Entity.ID)
	if !ok || byID.Entity.ID != guard.Entity.ID || byID.Entity.Name != guard.Entity.Name {
		t.Fatalf("expected repaired entity lookup to return guard, got actor=%+v ok=%v", byID, ok)
	}
}

func TestEntityRegistryAllStaticActorsRepairsNonPlayerDirectoryFromMapIndexPresence(t *testing.T) {
	registry := NewEntityRegistry()
	guard, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if !ok {
		t.Fatal("expected guard registration to succeed")
	}
	if _, ok := registry.staticActors.Remove(guard.Entity.ID); !ok {
		t.Fatal("expected direct non-player-directory removal to simulate partial teardown")
	}

	actors := registry.AllStaticActors()
	if len(actors) != 1 || actors[0].Entity.ID != guard.Entity.ID || actors[0].Entity.Name != guard.Entity.Name {
		t.Fatalf("expected all-static snapshot to repair from surviving map-index presence, got %+v", actors)
	}
	if _, ok := registry.StaticActorByVID(uint32(guard.Entity.ID)); !ok {
		t.Fatal("expected all-static repair to restore visibility-VID lookup")
	}
}

func TestEntityRegistryAllStaticActorsSkipsDirectoryStaticActorWithMapOnlyPlayerVisibleIDCollision(t *testing.T) {
	registry := NewEntityRegistry()
	actor := StaticEntity{Entity: Entity{ID: 0x02040101, Kind: EntityKindStaticActor, Name: "DirectoryOnlyGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	if !registry.staticActors.Register(actor) {
		t.Fatal("expected direct static actor directory registration to simulate partial map-index loss")
	}
	player := newPlayerEntity(17, entityRegistryCharacter("MapOnlyAlpha", uint32(actor.Entity.ID), 77, 1100, 2100))
	if !registry.maps.Register(player) {
		t.Fatal("expected direct player map-index registration to simulate missing player directory")
	}

	if actors := registry.AllStaticActors(); len(actors) != 0 {
		t.Fatalf("expected all-static snapshots to skip directory static actor over map-only player visible-ID collision, got %+v", actors)
	}
	if _, ok := registry.staticActors.ByEntityID(actor.Entity.ID); !ok {
		t.Fatal("expected directory static actor to remain for explicit cleanup after skipped snapshot")
	}
}

func TestEntityRegistryStaticActorLookupSkipsDirectoryStaticActorWithMapOnlyPlayerVisibleIDCollision(t *testing.T) {
	registry := NewEntityRegistry()
	actor := StaticEntity{Entity: Entity{ID: 0x02040101, Kind: EntityKindStaticActor, Name: "DirectoryOnlyGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	if !registry.staticActors.Register(actor) {
		t.Fatal("expected direct static actor directory registration to simulate partial map-index loss")
	}
	player := newPlayerEntity(17, entityRegistryCharacter("MapOnlyAlpha", uint32(actor.Entity.ID), 77, 1100, 2100))
	if !registry.maps.Register(player) {
		t.Fatal("expected direct player map-index registration to simulate missing player directory")
	}

	if lookup, ok := registry.StaticActor(actor.Entity.ID); ok {
		t.Fatalf("expected direct static actor lookup to fail closed over map-only player visible-ID collision, got %+v", lookup)
	}
	if lookup, ok := registry.StaticActorByVID(uint32(actor.Entity.ID)); ok {
		t.Fatalf("expected static actor VID lookup to fail closed over map-only player visible-ID collision, got %+v", lookup)
	}
	if _, ok := registry.staticActors.ByEntityID(actor.Entity.ID); !ok {
		t.Fatal("expected directory static actor to remain for explicit cleanup after rejected lookup")
	}
	if lookup, ok := registry.maps.PlayerByVID(player.Entity.VID); !ok || lookup.Entity.ID != player.Entity.ID {
		t.Fatalf("expected map-only player visible-ID owner to remain intact, got player=%+v ok=%v", lookup, ok)
	}
}

func TestEntityRegistryReturnsDeterministicSortedStaticActors(t *testing.T) {
	registry := NewEntityRegistry()
	guard, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if !ok {
		t.Fatal("expected guard registration to succeed")
	}
	blacksmith, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "Blacksmith"}, Position: NewPosition(42, 1900, 3000), RaceNum: 20301})
	if !ok {
		t.Fatal("expected blacksmith registration to succeed")
	}

	actors := registry.AllStaticActors()
	if len(actors) != 2 {
		t.Fatalf("expected 2 static actors in registry snapshot, got %d", len(actors))
	}
	if actors[0].Entity.ID != blacksmith.Entity.ID || actors[0].Entity.Name != "Blacksmith" {
		t.Fatalf("expected Blacksmith first in sorted static actor snapshot, got %+v", actors[0])
	}
	if actors[1].Entity.ID != guard.Entity.ID || actors[1].Entity.Name != "VillageGuard" {
		t.Fatalf("expected VillageGuard second in sorted static actor snapshot, got %+v", actors[1])
	}
}

func TestEntityRegistryRemoveStaticActorClearsLookupAndMapPresence(t *testing.T) {
	registry := NewEntityRegistry()
	guard, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if !ok {
		t.Fatal("expected guard registration to succeed")
	}
	removed, ok := registry.RemoveStaticActor(guard.Entity.ID)
	if !ok || removed.Entity.ID != guard.Entity.ID {
		t.Fatalf("expected static actor removal to return guard, got actor=%+v ok=%v", removed, ok)
	}
	if _, ok := registry.StaticActor(guard.Entity.ID); ok {
		t.Fatal("expected static actor lookup to be cleared after removal")
	}
	if actors := registry.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected map static actor snapshot to be empty after removal, got %+v", actors)
	}
	if actors := registry.AllStaticActors(); len(actors) != 0 {
		t.Fatalf("expected global static actor snapshot to be empty after removal, got %+v", actors)
	}
}

func TestEntityRegistryRemoveStaticActorClearsMapPresenceWhenDirectoryEntryAlreadyMissing(t *testing.T) {
	registry := NewEntityRegistry()
	guard, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if !ok {
		t.Fatal("expected guard registration to succeed")
	}
	if _, ok := registry.staticActors.Remove(guard.Entity.ID); !ok {
		t.Fatal("expected direct non-player-directory removal to simulate partial teardown")
	}

	removed, ok := registry.RemoveStaticActor(guard.Entity.ID)
	if !ok || removed.Entity.ID != guard.Entity.ID {
		t.Fatalf("expected tolerant static actor removal after directory loss, got actor=%+v ok=%v", removed, ok)
	}
	if actors := registry.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected map static actor snapshot to be cleared after tolerant removal, got %+v", actors)
	}
	if occupancy := registry.MapOccupancy(); len(occupancy) != 0 {
		t.Fatalf("expected no map occupancy after tolerant static actor removal, got %+v", occupancy)
	}
}

func TestEntityRegistryRemoveStaticActorUsesEffectiveMapWhenDirectoryMissingAndDuplicateMapBucketsSurvive(t *testing.T) {
	registry := NewEntityRegistry()
	guard, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if !ok {
		t.Fatal("expected guard registration to succeed")
	}
	if _, ok := registry.staticActors.Remove(guard.Entity.ID); !ok {
		t.Fatal("expected direct non-player-directory removal to simulate partial teardown")
	}
	stale := StaticEntity{Entity: Entity{ID: guard.Entity.ID, Kind: EntityKindStaticActor, Name: "StaleGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300}
	current := StaticEntity{Entity: Entity{ID: guard.Entity.ID, Kind: EntityKindStaticActor, Name: "VillageGuardMoved"}, Position: NewPosition(77, 1900, 3000), RaceNum: 20301}
	registry.maps.mu.Lock()
	delete(registry.maps.staticByEntityID, guard.Entity.ID)
	registry.maps.effectiveStaticMapByEntityID[guard.Entity.ID] = 77
	registry.maps.staticByMapIndex[42] = map[uint64]StaticEntity{guard.Entity.ID: stale}
	registry.maps.staticByMapIndex[77] = map[uint64]StaticEntity{guard.Entity.ID: current}
	registry.maps.mu.Unlock()

	removed, ok := registry.RemoveStaticActor(guard.Entity.ID)
	if !ok || removed.Entity.ID != guard.Entity.ID || removed.Entity.Name != "VillageGuardMoved" || removed.Position.MapIndex != 77 || removed.RaceNum != 20301 {
		t.Fatalf("expected static actor removal to return effective-map actor, got actor=%+v ok=%v", removed, ok)
	}
	if occupancy := registry.MapOccupancy(); len(occupancy) != 0 {
		t.Fatalf("expected duplicate map-only static buckets to be cleared after removal, got %+v", occupancy)
	}
	if actor, ok := registry.StaticActorByVID(uint32(guard.Entity.ID)); ok {
		t.Fatalf("expected static actor VID lookup to be absent after effective-map removal, got %+v", actor)
	}
}

func TestEntityRegistryRemoveStaticActorClearsStaleVisibilityVIDWhenDirectoryEntryAlreadyMissing(t *testing.T) {
	registry := NewEntityRegistry()
	guard, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if !ok {
		t.Fatal("expected guard registration to succeed")
	}
	delete(registry.staticActors.byEntityID, guard.Entity.ID)

	removed, ok := registry.RemoveStaticActor(guard.Entity.ID)
	if !ok || removed.Entity.ID != guard.Entity.ID {
		t.Fatalf("expected tolerant static actor removal after directory loss, got actor=%+v ok=%v", removed, ok)
	}
	if _, exists := registry.staticActors.entityIDByVID[uint32(guard.Entity.ID)]; exists {
		t.Fatal("expected stale visibility VID alias to be pruned during tolerant removal")
	}
	if actor, ok := registry.StaticActorByVID(uint32(guard.Entity.ID)); ok {
		t.Fatalf("expected static actor VID lookup to stay absent after tolerant removal, got %+v", actor)
	}
}

func TestEntityRegistryRemoveStaticActorClearsDirectoryWhenMapIndexEntryAlreadyMissing(t *testing.T) {
	registry := NewEntityRegistry()
	guard, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if !ok {
		t.Fatal("expected guard registration to succeed")
	}
	if _, ok := registry.maps.RemoveStatic(guard.Entity.ID); !ok {
		t.Fatal("expected direct map-index removal to simulate partial teardown")
	}

	removed, ok := registry.RemoveStaticActor(guard.Entity.ID)
	if !ok || removed.Entity.ID != guard.Entity.ID {
		t.Fatalf("expected tolerant static actor removal after map-index loss, got actor=%+v ok=%v", removed, ok)
	}
	if _, ok := registry.StaticActor(guard.Entity.ID); ok {
		t.Fatal("expected static actor directory lookup to be cleared after tolerant removal")
	}
	if _, ok := registry.StaticActorByVID(uint32(guard.Entity.ID)); ok {
		t.Fatal("expected static actor VID lookup to be cleared after tolerant removal")
	}
	if actors := registry.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected map static actor snapshot to stay empty after tolerant removal, got %+v", actors)
	}
	if occupancy := registry.MapOccupancy(); len(occupancy) != 0 {
		t.Fatalf("expected no map occupancy after tolerant static actor removal, got %+v", occupancy)
	}
}

func TestEntityRegistryUpdateStaticActorUpdatesLookupAndMapPresence(t *testing.T) {
	registry := NewEntityRegistry()
	guard, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if !ok {
		t.Fatal("expected guard registration to succeed")
	}

	updated := guard
	updated.Entity.Name = "Blacksmith"
	updated.Position = NewPosition(99, 900, 1200)
	updated.RaceNum = 20016
	result, ok := registry.UpdateStaticActor(updated)
	if !ok {
		t.Fatal("expected static actor update to succeed")
	}
	if result.Entity.ID != guard.Entity.ID || result.Entity.Name != "Blacksmith" || result.Position != NewPosition(99, 900, 1200) || result.RaceNum != 20016 {
		t.Fatalf("unexpected updated static actor result: %+v", result)
	}
	lookup, ok := registry.StaticActor(guard.Entity.ID)
	if !ok || lookup.Entity.Name != "Blacksmith" || lookup.Position != NewPosition(99, 900, 1200) || lookup.RaceNum != 20016 {
		t.Fatalf("expected static actor lookup to reflect update, got actor=%+v ok=%v", lookup, ok)
	}
	if actors := registry.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected old map static actor snapshot to be empty after update, got %+v", actors)
	}
	actors := registry.StaticActors(99)
	if len(actors) != 1 || actors[0].Entity.ID != guard.Entity.ID || actors[0].Entity.Name != "Blacksmith" {
		t.Fatalf("expected updated static actor in map 99 snapshot, got %+v", actors)
	}
}

func TestEntityRegistryUpdateStaticActorPreservesDeathReward(t *testing.T) {
	registry := NewEntityRegistry()
	guard, ok := registry.RegisterStaticActor(StaticEntity{
		Entity:        Entity{Name: "RewardGuard"},
		Position:      NewPosition(42, 1700, 2800),
		RaceNum:       20300,
		CombatProfile: StaticActorCombatProfilePracticeMob,
		SpawnGroupRef: "practice.reward_guard",
		DeathReward:   StaticActorDeathReward{Experience: 75, Gold: 60, DropVnums: []uint32{27001, 27002}},
	})
	if !ok {
		t.Fatal("expected guard registration to succeed")
	}

	updated := guard
	updated.Entity.Name = "RewardGuardMoved"
	updated.Position = NewPosition(99, 900, 1200)
	updated.RaceNum = 20016
	result, ok := registry.UpdateStaticActor(updated)
	if !ok {
		t.Fatal("expected static actor update to succeed")
	}
	if result.DeathReward.Experience != 75 || result.DeathReward.Gold != 60 || len(result.DeathReward.DropVnums) != 2 || result.DeathReward.DropVnums[0] != 27001 || result.DeathReward.DropVnums[1] != 27002 {
		t.Fatalf("expected death reward to survive static actor update, got %+v", result.DeathReward)
	}

	updated.DeathReward.DropVnums[0] = 99999
	lookup, ok := registry.StaticActor(guard.Entity.ID)
	if !ok {
		t.Fatal("expected updated static actor lookup to succeed")
	}
	if len(lookup.DeathReward.DropVnums) != 2 || lookup.DeathReward.DropVnums[0] != 27001 || lookup.DeathReward.DropVnums[1] != 27002 {
		t.Fatalf("expected stored death reward drops to be cloned on update, got %+v", lookup.DeathReward.DropVnums)
	}
}

func TestEntityRegistryRegisterStaticActorSortsDeathRewardDrops(t *testing.T) {
	registry := NewEntityRegistry()
	actor, ok := registry.RegisterStaticActor(StaticEntity{
		Entity:        Entity{Name: "SortedRewardGuard"},
		Position:      NewPosition(42, 1700, 2800),
		RaceNum:       20300,
		CombatProfile: StaticActorCombatProfilePracticeMob,
		SpawnGroupRef: "practice.sorted_reward_guard",
		DeathReward:   StaticActorDeathReward{DropVnums: []uint32{27003, 27001, 27002}},
	})
	if !ok {
		t.Fatal("expected actor registration with unordered reward drops to succeed")
	}

	lookup, ok := registry.StaticActor(actor.Entity.ID)
	if !ok {
		t.Fatal("expected static actor lookup to succeed")
	}
	if len(lookup.DeathReward.DropVnums) != 3 || lookup.DeathReward.DropVnums[0] != 27001 || lookup.DeathReward.DropVnums[1] != 27002 || lookup.DeathReward.DropVnums[2] != 27003 {
		t.Fatalf("expected registered death reward drops to be sorted, got %+v", lookup.DeathReward.DropVnums)
	}
}

func TestEntityRegistryUpdateStaticActorSortsDeathRewardDrops(t *testing.T) {
	registry := NewEntityRegistry()
	actor, ok := registry.RegisterStaticActor(StaticEntity{
		Entity:        Entity{Name: "UpdatedRewardGuard"},
		Position:      NewPosition(42, 1700, 2800),
		RaceNum:       20300,
		CombatProfile: StaticActorCombatProfilePracticeMob,
		SpawnGroupRef: "practice.updated_reward_guard",
		DeathReward:   StaticActorDeathReward{DropVnums: []uint32{27001}},
	})
	if !ok {
		t.Fatal("expected actor registration to succeed")
	}

	updated := actor
	updated.DeathReward = StaticActorDeathReward{DropVnums: []uint32{27003, 27001, 27002}}
	result, ok := registry.UpdateStaticActor(updated)
	if !ok {
		t.Fatal("expected actor update with unordered reward drops to succeed")
	}
	if len(result.DeathReward.DropVnums) != 3 || result.DeathReward.DropVnums[0] != 27001 || result.DeathReward.DropVnums[1] != 27002 || result.DeathReward.DropVnums[2] != 27003 {
		t.Fatalf("expected updated death reward drops to be sorted, got %+v", result.DeathReward.DropVnums)
	}
}

func TestEntityRegistryUpdatePlayerRebuildsMissingMapPresence(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("MaplessAlpha", 0x02040101, 42, 1700, 2800))
	if alpha.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed")
	}

	registry.maps.mu.Lock()
	delete(registry.maps.byEntityID, alpha.Entity.ID)
	delete(registry.maps.effectiveMapByEntityID, alpha.Entity.ID)
	for mapIndex, bucket := range registry.maps.byMapIndex {
		delete(bucket, alpha.Entity.ID)
		if len(bucket) == 0 {
			delete(registry.maps.byMapIndex, mapIndex)
		}
	}
	registry.maps.mu.Unlock()

	updated := alpha.Character
	updated.Name = "MaplessAlphaMoved"
	updated.MapIndex = 99
	updated.X = 900
	updated.Y = 1200
	if !registry.UpdatePlayer(alpha.Entity.ID, updated) {
		t.Fatal("expected player update to rebuild missing map presence")
	}
	lookup, ok := registry.Player(alpha.Entity.ID)
	if !ok || lookup.Entity.Name != "MaplessAlphaMoved" || lookup.Character.MapIndex != 99 || lookup.Character.X != 900 || lookup.Character.Y != 1200 {
		t.Fatalf("expected player lookup to reflect rebuilt update, got player=%+v ok=%v", lookup, ok)
	}
	characters := registry.MapCharacters(99)
	if len(characters) != 1 || characters[0].Name != "MaplessAlphaMoved" || characters[0].MapIndex != 99 {
		t.Fatalf("expected rebuilt player in map 99 snapshot, got %+v", characters)
	}
	if occupancy := registry.MapOccupancy(); len(occupancy) != 1 || occupancy[0].MapIndex != 99 || len(occupancy[0].Characters) != 1 || occupancy[0].Characters[0].Name != "MaplessAlphaMoved" {
		t.Fatalf("expected rebuilt player map occupancy, got %+v", occupancy)
	}
}

func TestEntityRegistryUpdateStaticActorRebuildsMissingMapPresence(t *testing.T) {
	registry := NewEntityRegistry()
	guard, ok := registry.RegisterStaticActor(StaticEntity{
		Entity:        Entity{Name: "MaplessRewardGuard"},
		Position:      NewPosition(42, 1700, 2800),
		RaceNum:       20300,
		CombatProfile: StaticActorCombatProfilePracticeMob,
		SpawnGroupRef: "practice.mapless_reward_guard",
		DeathReward:   StaticActorDeathReward{Experience: 75, Gold: 60, DropVnums: []uint32{27001, 27002}},
	})
	if !ok {
		t.Fatal("expected guard registration to succeed")
	}

	registry.maps.mu.Lock()
	delete(registry.maps.staticByEntityID, guard.Entity.ID)
	for mapIndex, bucket := range registry.maps.staticByMapIndex {
		delete(bucket, guard.Entity.ID)
		if len(bucket) == 0 {
			delete(registry.maps.staticByMapIndex, mapIndex)
		}
	}
	registry.maps.mu.Unlock()

	updated := guard
	updated.Entity.Name = "MaplessRewardGuardMoved"
	updated.Position = NewPosition(99, 900, 1200)
	updated.RaceNum = 20016
	result, ok := registry.UpdateStaticActor(updated)
	if !ok {
		t.Fatal("expected static actor update to rebuild missing map presence")
	}
	if result.Entity.ID != guard.Entity.ID || result.Entity.Name != "MaplessRewardGuardMoved" || result.Position != NewPosition(99, 900, 1200) || result.RaceNum != 20016 {
		t.Fatalf("unexpected rebuilt static actor update result: %+v", result)
	}
	if result.DeathReward.Experience != 75 || result.DeathReward.Gold != 60 || len(result.DeathReward.DropVnums) != 2 || result.DeathReward.DropVnums[0] != 27001 || result.DeathReward.DropVnums[1] != 27002 {
		t.Fatalf("expected rebuilt map presence update to preserve death reward, got %+v", result.DeathReward)
	}
	actors := registry.StaticActors(99)
	if len(actors) != 1 || actors[0].Entity.ID != guard.Entity.ID || actors[0].Entity.Name != "MaplessRewardGuardMoved" {
		t.Fatalf("expected rebuilt static actor in map 99 snapshot, got %+v", actors)
	}
}

func TestEntityRegistryUpdateStaticActorRebuildsMissingDirectoryEntry(t *testing.T) {
	registry := NewEntityRegistry()
	guard, ok := registry.RegisterStaticActor(StaticEntity{
		Entity:        Entity{Name: "DirectorylessRewardGuard"},
		Position:      NewPosition(42, 1700, 2800),
		RaceNum:       20300,
		CombatProfile: StaticActorCombatProfilePracticeMob,
		SpawnGroupRef: "practice.directoryless_reward_guard",
		DeathReward:   StaticActorDeathReward{Experience: 75, Gold: 60, DropVnums: []uint32{27001, 27002}},
	})
	if !ok {
		t.Fatal("expected guard registration to succeed")
	}
	if _, ok := registry.staticActors.Remove(guard.Entity.ID); !ok {
		t.Fatal("expected test setup to remove static actor directory entry")
	}

	updated := guard
	updated.Entity.Name = "DirectorylessRewardGuardMoved"
	updated.Position = NewPosition(99, 900, 1200)
	updated.RaceNum = 20016
	result, ok := registry.UpdateStaticActor(updated)
	if !ok {
		t.Fatal("expected static actor update to rebuild missing directory entry")
	}
	if result.Entity.ID != guard.Entity.ID || result.Entity.Name != "DirectorylessRewardGuardMoved" || result.Position != NewPosition(99, 900, 1200) || result.RaceNum != 20016 {
		t.Fatalf("unexpected rebuilt static actor update result: %+v", result)
	}
	if result.DeathReward.Experience != 75 || result.DeathReward.Gold != 60 || len(result.DeathReward.DropVnums) != 2 || result.DeathReward.DropVnums[0] != 27001 || result.DeathReward.DropVnums[1] != 27002 {
		t.Fatalf("expected rebuilt directory update to preserve death reward, got %+v", result.DeathReward)
	}
	lookup, ok := registry.StaticActor(guard.Entity.ID)
	if !ok || lookup.Entity.Name != "DirectorylessRewardGuardMoved" || lookup.Position != NewPosition(99, 900, 1200) || lookup.RaceNum != 20016 {
		t.Fatalf("expected rebuilt static actor directory lookup to reflect update, got actor=%+v ok=%v", lookup, ok)
	}
	if actors := registry.StaticActors(42); len(actors) != 0 {
		t.Fatalf("expected old map static actor snapshot to be empty after rebuilt directory update, got %+v", actors)
	}
	actors := registry.StaticActors(99)
	if len(actors) != 1 || actors[0].Entity.ID != guard.Entity.ID || actors[0].Entity.Name != "DirectorylessRewardGuardMoved" {
		t.Fatalf("expected updated static actor in map 99 snapshot, got %+v", actors)
	}
}

func TestEntityRegistryPrunesNonCanonicalStaticActorVisibilityVIDAliasDuringPlayerRegistration(t *testing.T) {
	registry := NewEntityRegistry()
	guard, ok := registry.RegisterStaticActorWithID(StaticEntity{Entity: Entity{ID: 13, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if !ok {
		t.Fatal("expected guard registration to succeed")
	}
	registry.staticActors.entityIDByVID[0x02040101] = guard.Entity.ID

	player := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1800, 2900))
	if player.Entity.ID == 0 || player.Entity.VID != 0x02040101 || player.Entity.Name != "Alpha" {
		t.Fatalf("expected player registration to reclaim stale static actor VID alias, got %+v", player)
	}
	if _, exists := registry.staticActors.entityIDByVID[0x02040101]; exists {
		t.Fatal("expected stale static actor VID alias to be pruned during player registration")
	}
	lookup, ok := registry.StaticActorByVID(uint32(guard.Entity.ID))
	if !ok || lookup.Entity.ID != guard.Entity.ID || lookup.Entity.Name != guard.Entity.Name {
		t.Fatalf("expected guard canonical static actor VID lookup to remain intact, got actor=%+v ok=%v", lookup, ok)
	}
}

func TestEntityRegistryRejectsPlayerVIDAlreadyOwnedByStaticActorVisibilityVID(t *testing.T) {
	registry := NewEntityRegistry()
	actor, ok := registry.RegisterStaticActorWithID(StaticEntity{Entity: Entity{ID: 0x02040101, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if !ok {
		t.Fatal("expected static actor registration with explicit visibility VID to succeed")
	}

	player := registry.RegisterPlayer(entityRegistryCharacter("Alpha", uint32(actor.Entity.ID), 42, 1800, 2900))
	if player.Entity.ID != 0 {
		t.Fatalf("expected player registration with colliding visible VID to fail closed, got %+v", player)
	}
	lookup, ok := registry.StaticActor(actor.Entity.ID)
	if !ok || lookup.Entity.Name != "VillageGuard" {
		t.Fatalf("expected original static actor to remain registered after rejected player, got actor=%+v ok=%v", lookup, ok)
	}
	if players := registry.PlayerCharacters(); len(players) != 0 {
		t.Fatalf("expected rejected player to stay out of player snapshots, got %+v", players)
	}
}

func TestEntityRegistryRejectsPlayerVIDAlreadyOwnedByMapOnlyStaticActorVisibilityVID(t *testing.T) {
	registry := NewEntityRegistry()
	actor, ok := registry.RegisterStaticActorWithID(StaticEntity{Entity: Entity{ID: 0x02040101, Name: "MapOnlyGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if !ok {
		t.Fatal("expected static actor registration with explicit visibility VID to succeed")
	}
	if _, ok := registry.staticActors.Remove(actor.Entity.ID); !ok {
		t.Fatal("expected direct static-actor directory removal to simulate partial index loss")
	}

	player := registry.RegisterPlayer(entityRegistryCharacter("Alpha", uint32(actor.Entity.ID), 42, 1800, 2900))
	if player.Entity.ID != 0 {
		t.Fatalf("expected player registration with map-only static actor visible VID collision to fail closed, got %+v", player)
	}
	lookup, ok := registry.maps.StaticActor(actor.Entity.ID)
	if !ok || lookup.Entity.Name != "MapOnlyGuard" {
		t.Fatalf("expected map-only static actor map presence to remain after rejected player, got actor=%+v ok=%v", lookup, ok)
	}
	if players := registry.PlayerCharacters(); len(players) != 0 {
		t.Fatalf("expected rejected player to stay out of player snapshots, got %+v", players)
	}
}

func TestEntityRegistryRejectsStaticActorVisibilityVIDAlreadyOwnedByPlayer(t *testing.T) {
	registry := NewEntityRegistry()
	player := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	if player.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed")
	}

	actor, ok := registry.RegisterStaticActorWithID(StaticEntity{Entity: Entity{ID: uint64(player.Entity.VID), Name: "VillageGuard"}, Position: NewPosition(42, 1800, 2900), RaceNum: 20300})
	if ok {
		t.Fatalf("expected static actor registration with colliding visible VID to fail closed, got %+v", actor)
	}
	lookup, ok := registry.Player(player.Entity.ID)
	if !ok || lookup.Entity.Name != "Alpha" {
		t.Fatalf("expected original player to remain registered after rejected static actor, got player=%+v ok=%v", lookup, ok)
	}
	if actors := registry.AllStaticActors(); len(actors) != 0 {
		t.Fatalf("expected rejected static actor to stay out of static actor snapshots, got %+v", actors)
	}
}

func TestEntityRegistryRejectsStaticActorVisibilityVIDAlreadyOwnedByMapOnlyPlayer(t *testing.T) {
	registry := NewEntityRegistry()
	player := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	if player.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed")
	}
	if _, ok := registry.players.Remove(player.Entity.ID); !ok {
		t.Fatal("expected direct player-directory removal to simulate partial index loss")
	}

	actor, ok := registry.RegisterStaticActorWithID(StaticEntity{Entity: Entity{ID: uint64(player.Entity.VID), Name: "VillageGuard"}, Position: NewPosition(42, 1800, 2900), RaceNum: 20300})
	if ok {
		t.Fatalf("expected static actor registration with map-only player visible VID collision to fail closed, got %+v", actor)
	}
	lookup, ok := registry.maps.Remove(player.Entity.ID)
	if !ok || lookup.Entity.Name != "Alpha" || lookup.Entity.VID != player.Entity.VID {
		t.Fatalf("expected map-only player presence to remain after rejected static actor, got player=%+v ok=%v", lookup, ok)
	}
	if actors := registry.AllStaticActors(); len(actors) != 0 {
		t.Fatalf("expected rejected static actor to stay out of static actor snapshots, got %+v", actors)
	}
}

func TestEntityRegistryPrunesStalePlayerMapVIDAliasDuringStaticActorRegistration(t *testing.T) {
	registry := NewEntityRegistry()
	player := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	if player.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed")
	}
	updated := player
	updated.Entity.VID = 0x02040111
	updated.Character.VID = updated.Entity.VID
	updated.Character.ID = updated.Entity.VID
	updated.Character.MapIndex = 77
	updated.Character.X = 1900
	updated.Character.Y = 3000
	registry.maps.mu.Lock()
	registry.maps.byEntityID[player.Entity.ID] = updated
	registry.maps.effectiveMapByEntityID[player.Entity.ID] = 77
	registry.maps.byMapIndex[42] = map[uint64]PlayerEntity{player.Entity.ID: player}
	registry.maps.byMapIndex[77] = map[uint64]PlayerEntity{player.Entity.ID: updated}
	registry.maps.mu.Unlock()
	if !registry.players.Update(updated) {
		t.Fatal("expected player directory update to move canonical player VID")
	}

	actor, ok := registry.RegisterStaticActorWithID(StaticEntity{Entity: Entity{ID: uint64(player.Entity.VID), Name: "VillageGuard"}, Position: NewPosition(42, 1800, 2900), RaceNum: 20300})
	if !ok {
		t.Fatal("expected static actor registration to prune stale old player VID map alias")
	}
	if actor.Entity.ID != uint64(player.Entity.VID) {
		t.Fatalf("expected static actor to claim freed old visibility VID, got %+v", actor)
	}
	if characters := registry.MapCharacters(42); len(characters) != 0 {
		t.Fatalf("expected stale old-map player bucket to be pruned during registration, got %+v", characters)
	}
	playerLookup, ok := registry.PlayerByVID(updated.Entity.VID)
	if !ok || playerLookup.Entity.ID != player.Entity.ID || playerLookup.Character.MapIndex != 77 {
		t.Fatalf("expected current player VID lookup to stay intact, got player=%+v ok=%v", playerLookup, ok)
	}
}

func TestEntityRegistryRejectsStaticActorUpdateThatWouldCollideWithPlayerVID(t *testing.T) {
	registry := NewEntityRegistry()
	player := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	if player.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed")
	}
	actor, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1800, 2900), RaceNum: 20300})
	if !ok {
		t.Fatal("expected static actor registration to succeed before colliding update")
	}

	updated := actor
	updated.Entity.ID = uint64(player.Entity.VID)
	if result, ok := registry.UpdateStaticActor(updated); ok {
		t.Fatalf("expected update to static actor with player VID collision to fail closed, got %+v", result)
	}
	lookup, ok := registry.StaticActor(actor.Entity.ID)
	if !ok || lookup.Entity.ID != actor.Entity.ID || lookup.Entity.Name != "VillageGuard" {
		t.Fatalf("expected original static actor to remain unchanged, got actor=%+v ok=%v", lookup, ok)
	}
	playerLookup, ok := registry.Player(player.Entity.ID)
	if !ok || playerLookup.Entity.VID != player.Entity.VID || playerLookup.Entity.Name != "Alpha" {
		t.Fatalf("expected player entity to remain unchanged, got player=%+v ok=%v", playerLookup, ok)
	}
}

func TestEntityRegistryRejectsStaticActorUpdateThatWouldCollideWithMapOnlyPlayerVID(t *testing.T) {
	registry := NewEntityRegistry()
	player := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1700, 2800))
	if player.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed")
	}
	if _, ok := registry.players.Remove(player.Entity.ID); !ok {
		t.Fatal("expected direct player-directory removal to simulate partial index loss")
	}
	actor, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1800, 2900), RaceNum: 20300})
	if !ok {
		t.Fatal("expected static actor registration to succeed before colliding update")
	}

	updated := actor
	updated.Entity.ID = uint64(player.Entity.VID)
	if result, ok := registry.UpdateStaticActor(updated); ok {
		t.Fatalf("expected update to static actor with map-only player VID collision to fail closed, got %+v", result)
	}
	lookup, ok := registry.StaticActor(actor.Entity.ID)
	if !ok || lookup.Entity.ID != actor.Entity.ID || lookup.Entity.Name != "VillageGuard" {
		t.Fatalf("expected original static actor to remain unchanged, got actor=%+v ok=%v", lookup, ok)
	}
	playerLookup, ok := registry.maps.Remove(player.Entity.ID)
	if !ok || playerLookup.Entity.VID != player.Entity.VID || playerLookup.Entity.Name != "Alpha" {
		t.Fatalf("expected map-only player presence to remain after rejected static actor update, got player=%+v ok=%v", playerLookup, ok)
	}
}

func TestEntityRegistryRejectsPlayerUpdateThatWouldCollideWithStaticActorVisibilityVID(t *testing.T) {
	registry := NewEntityRegistry()
	actor, ok := registry.RegisterStaticActorWithID(StaticEntity{Entity: Entity{ID: 0x02040177, Name: "VillageGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if !ok {
		t.Fatal("expected static actor registration with explicit visibility VID to succeed")
	}
	player := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1800, 2900))
	if player.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed before colliding update")
	}

	updated := player.Character
	updated.VID = uint32(actor.Entity.ID)
	updated.ID = uint32(actor.Entity.ID)
	if registry.UpdatePlayer(player.Entity.ID, updated) {
		t.Fatal("expected player update with static actor visible VID collision to fail closed")
	}
	lookup, ok := registry.Player(player.Entity.ID)
	if !ok || lookup.Entity.VID != player.Entity.VID || lookup.Character.VID != player.Character.VID || lookup.Entity.Name != "Alpha" {
		t.Fatalf("expected original player to remain unchanged after rejected update, got player=%+v ok=%v", lookup, ok)
	}
	actorLookup, ok := registry.StaticActor(actor.Entity.ID)
	if !ok || actorLookup.Entity.Name != "VillageGuard" {
		t.Fatalf("expected original static actor to remain registered after rejected player update, got actor=%+v ok=%v", actorLookup, ok)
	}
}

func TestEntityRegistryRejectsPlayerUpdateThatWouldCollideWithMapOnlyStaticActorVisibilityVID(t *testing.T) {
	registry := NewEntityRegistry()
	actor, ok := registry.RegisterStaticActorWithID(StaticEntity{Entity: Entity{ID: 0x02040177, Name: "MapOnlyGuard"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if !ok {
		t.Fatal("expected static actor registration with explicit visibility VID to succeed")
	}
	if _, ok := registry.staticActors.Remove(actor.Entity.ID); !ok {
		t.Fatal("expected direct static-actor directory removal to simulate partial index loss")
	}
	player := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 42, 1800, 2900))
	if player.Entity.ID == 0 {
		t.Fatal("expected player registration to succeed before colliding update")
	}

	updated := player.Character
	updated.VID = uint32(actor.Entity.ID)
	updated.ID = uint32(actor.Entity.ID)
	if registry.UpdatePlayer(player.Entity.ID, updated) {
		t.Fatal("expected player update with map-only static actor visible VID collision to fail closed")
	}
	lookup, ok := registry.Player(player.Entity.ID)
	if !ok || lookup.Entity.VID != player.Entity.VID || lookup.Character.VID != player.Character.VID || lookup.Entity.Name != "Alpha" {
		t.Fatalf("expected original player to remain unchanged after rejected update, got player=%+v ok=%v", lookup, ok)
	}
	actorLookup, ok := registry.maps.StaticActor(actor.Entity.ID)
	if !ok || actorLookup.Entity.Name != "MapOnlyGuard" {
		t.Fatalf("expected map-only static actor presence to remain after rejected player update, got actor=%+v ok=%v", actorLookup, ok)
	}
}

func entityRegistryCharacter(name string, vid uint32, mapIndex uint32, x int32, y int32) loginticket.Character {
	return loginticket.Character{
		ID:       vid,
		VID:      vid,
		Name:     name,
		MapIndex: mapIndex,
		X:        x,
		Y:        y,
	}
}
