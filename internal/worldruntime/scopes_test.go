package worldruntime

import (
	"reflect"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
)

func TestScopesVisibleTargetsFollowConfiguredVisibilityPolicy(t *testing.T) {
	topology := NewBootstrapTopology(1).WithRadiusVisibilityPolicy(400, 200)
	registry := NewEntityRegistryWithTopology(topology)

	subjectCharacter := entityRegistryCharacter("Subject", 0x02040101, 42, 1700, 2800)
	subjectCharacter.Empire = 2
	subject := registry.RegisterPlayer(subjectCharacter)
	nearPeerCharacter := entityRegistryCharacter("NearPeer", 0x02040102, 42, 1900, 2900)
	nearPeerCharacter.Empire = 2
	nearPeer := registry.RegisterPlayer(nearPeerCharacter)
	farPeerCharacter := entityRegistryCharacter("FarPeer", 0x02040103, 42, 2600, 3800)
	farPeerCharacter.Empire = 2
	registry.RegisterPlayer(farPeerCharacter)

	scopes := NewScopes(topology, registry)
	targets := scopes.VisibleTargets(subject.Entity.ID, subject.Character)
	if len(targets) != 1 || targets[0].Entity.ID != nearPeer.Entity.ID {
		t.Fatalf("expected only near peer in visible targets, got %+v", targets)
	}
}

func TestScopesVisibleTargetsRepairMapOnlyPlayerPresence(t *testing.T) {
	topology := NewBootstrapTopology(1).WithRadiusVisibilityPolicy(400, 200)
	registry := NewEntityRegistryWithTopology(topology)

	subject := registry.RegisterPlayer(entityRegistryCharacter("Subject", 0x02040101, 42, 1700, 2800))
	peer := registry.RegisterPlayer(entityRegistryCharacter("Peer", 0x02040102, 42, 1900, 2900))
	if _, ok := registry.players.Remove(peer.Entity.ID); !ok {
		t.Fatal("expected direct player-directory removal to simulate partial teardown")
	}

	targets := NewScopes(topology, registry).VisibleTargets(subject.Entity.ID, subject.Character)
	if len(targets) != 1 || targets[0].Entity.ID != peer.Entity.ID || targets[0].Entity.Name != "Peer" {
		t.Fatalf("expected visible targets to repair and include map-only peer, got %+v", targets)
	}
	if _, ok := registry.PlayerByVID(peer.Entity.VID); !ok {
		t.Fatal("expected visible-target scope repair to restore peer VID lookup")
	}
}

func TestScopesLocalTalkTargetsRequireSameEmpireAndConfiguredVisibleWorld(t *testing.T) {
	topology := NewBootstrapTopology(1).WithRadiusVisibilityPolicy(400, 200)
	registry := NewEntityRegistryWithTopology(topology)

	subjectCharacter := entityRegistryCharacter("Subject", 0x02040101, 42, 1700, 2800)
	subjectCharacter.Empire = 2
	subject := registry.RegisterPlayer(subjectCharacter)
	nearSameEmpire := entityRegistryCharacter("NearSameEmpire", 0x02040102, 42, 1900, 2900)
	nearSameEmpire.Empire = 2
	near := registry.RegisterPlayer(nearSameEmpire)
	nearOtherEmpire := entityRegistryCharacter("NearOtherEmpire", 0x02040103, 42, 1800, 2850)
	nearOtherEmpire.Empire = 3
	registry.RegisterPlayer(nearOtherEmpire)
	farSameEmpire := entityRegistryCharacter("FarSameEmpire", 0x02040104, 42, 2500, 3600)
	farSameEmpire.Empire = 2
	registry.RegisterPlayer(farSameEmpire)

	targets := NewScopes(topology, registry).LocalTalkTargets(subject.Entity.ID, subject.Character)
	if len(targets) != 1 || targets[0].Entity.ID != near.Entity.ID {
		t.Fatalf("expected only same-empire visible peer for local talk, got %+v", targets)
	}
}

func TestScopesShoutTargetsRequireSameEmpireAndMap(t *testing.T) {
	topology := NewBootstrapTopology(1)
	registry := NewEntityRegistryWithTopology(topology)

	subjectCharacter := entityRegistryCharacter("Subject", 0x02040101, 1, 1700, 2800)
	subjectCharacter.Empire = 2
	subject := registry.RegisterPlayer(subjectCharacter)
	sameEmpireOtherMap := entityRegistryCharacter("SameEmpireOtherMap", 0x02040102, 42, 1900, 2900)
	sameEmpireOtherMap.Empire = 2
	registry.RegisterPlayer(sameEmpireOtherMap)
	sameEmpireSameMap := entityRegistryCharacter("SameEmpireSameMap", 0x02040104, 1, 1900, 2900)
	sameEmpireSameMap.Empire = 2
	target := registry.RegisterPlayer(sameEmpireSameMap)
	otherEmpire := entityRegistryCharacter("OtherEmpire", 0x02040103, 1, 1800, 2850)
	otherEmpire.Empire = 3
	registry.RegisterPlayer(otherEmpire)

	targets := NewScopes(topology, registry).ShoutTargets(subject.Entity.ID, subject.Character)
	if len(targets) != 1 || targets[0].Entity.ID != target.Entity.ID {
		t.Fatalf("expected only same-map same-empire shout target, got %+v", targets)
	}
}

func TestScopesPartyTargetsReturnAllOtherConnectedLivePlayers(t *testing.T) {
	topology := NewBootstrapTopology(1)
	registry := NewEntityRegistryWithTopology(topology)

	subject := registry.RegisterPlayer(entityRegistryCharacter("Subject", 0x02040101, 1, 1700, 2800))
	nearPeer := registry.RegisterPlayer(entityRegistryCharacter("NearPeer", 0x02040102, 1, 1900, 2900))
	farPeer := registry.RegisterPlayer(entityRegistryCharacter("FarPeer", 0x02040103, 42, 2800, 3900))
	removedPeer := registry.RegisterPlayer(entityRegistryCharacter("RemovedPeer", 0x02040104, 99, 3100, 4100))
	if _, ok := registry.Remove(removedPeer.Entity.ID); !ok {
		t.Fatalf("expected RemovedPeer to be removable before party target lookup")
	}

	targets := NewScopes(topology, registry).PartyTargets(subject.Entity.ID)
	if len(targets) != 2 {
		t.Fatalf("expected 2 party targets for connected peers, got %+v", targets)
	}
	if targets[0].Entity.ID != farPeer.Entity.ID || targets[1].Entity.ID != nearPeer.Entity.ID {
		t.Fatalf("expected deterministic party targets [FarPeer NearPeer], got %+v", targets)
	}
}

func TestScopesGuildTargetsRequireSharedNonZeroGuildID(t *testing.T) {
	topology := NewBootstrapTopology(1)
	registry := NewEntityRegistryWithTopology(topology)

	subjectCharacter := entityRegistryCharacter("Subject", 0x02040101, 1, 1700, 2800)
	subjectCharacter.GuildID = 10
	subject := registry.RegisterPlayer(subjectCharacter)
	sameGuild := entityRegistryCharacter("SameGuild", 0x02040102, 42, 1900, 2900)
	sameGuild.GuildID = 10
	target := registry.RegisterPlayer(sameGuild)
	otherGuild := entityRegistryCharacter("OtherGuild", 0x02040103, 42, 1800, 2850)
	otherGuild.GuildID = 11
	registry.RegisterPlayer(otherGuild)
	zeroGuild := entityRegistryCharacter("ZeroGuild", 0x02040104, 42, 1800, 2850)
	registry.RegisterPlayer(zeroGuild)

	targets := NewScopes(topology, registry).GuildTargets(subject.Entity.ID, subject.Character)
	if len(targets) != 1 || targets[0].Entity.ID != target.Entity.ID {
		t.Fatalf("expected only same-guild target, got %+v", targets)
	}
}

func TestScopesPlayerByExactNameUsesEntityRegistry(t *testing.T) {
	topology := NewBootstrapTopology(1)
	registry := NewEntityRegistryWithTopology(topology)
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 1, 1100, 2100))
	registry.RegisterPlayer(entityRegistryCharacter("Bravo", 0x02040102, 1, 1300, 2300))

	lookup, ok := NewScopes(topology, registry).PlayerByExactName("Alpha")
	if !ok || lookup.Entity.ID != alpha.Entity.ID {
		t.Fatalf("expected exact-name scope lookup to return Alpha, got entity=%+v ok=%v", lookup, ok)
	}
	if _, ok := NewScopes(topology, registry).PlayerByExactName("Missing"); ok {
		t.Fatal("expected missing exact-name scope lookup to fail")
	}
}

func TestConnectedCharacterSnapshotTreatsNegativeBootstrapHPAsDead(t *testing.T) {
	character := entityRegistryCharacter("BelowFloor", 0x02040111, 42, 1700, 2800)
	character.Points[bootstrapPlayerPointValueIndex] = -3

	snapshot := ConnectedCharacterSnapshotFor(NewBootstrapTopology(1), character)
	if !snapshot.Dead {
		t.Fatalf("expected negative bootstrap HP point to be treated as dead in connected-character snapshot, got %+v", snapshot)
	}
}

func TestScopesConnectedTargetsReturnAllPlayersInDeterministicOrder(t *testing.T) {
	topology := NewBootstrapTopology(1)
	registry := NewEntityRegistryWithTopology(topology)
	registry.RegisterPlayer(entityRegistryCharacter("Zulu", 0x02040101, 42, 1700, 2800))
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040102, 1, 1100, 2100))
	bravo := registry.RegisterPlayer(entityRegistryCharacter("Bravo", 0x02040103, 1, 1300, 2300))

	targets := NewScopes(topology, registry).ConnectedTargets()
	if len(targets) != 3 {
		t.Fatalf("expected 3 connected targets, got %+v", targets)
	}
	if targets[0].Entity.ID != alpha.Entity.ID || targets[1].Entity.ID != bravo.Entity.ID {
		t.Fatalf("expected deterministic connected targets starting with Alpha, Bravo, got %+v", targets)
	}
	if targets[2].Entity.Name != "Zulu" {
		t.Fatalf("expected Zulu as final connected target, got %+v", targets[2])
	}
}

func TestScopesConnectedCharacterSnapshotByExactNameUsesPlayerDirectory(t *testing.T) {
	topology := NewBootstrapTopology(1)
	registry := NewEntityRegistryWithTopology(topology)
	alphaCharacter := entityRegistryCharacter("Alpha", 0x02040101, 0, 1100, 2100)
	alphaCharacter.Empire = 2
	alphaCharacter.GuildID = 17
	alpha := registry.RegisterPlayer(alphaCharacter)
	registry.RegisterPlayer(entityRegistryCharacter("Bravo", 0x02040102, 42, 1300, 2300))

	snapshot, ok := NewScopes(topology, registry).ConnectedCharacterSnapshotByExactName("Alpha")
	if !ok {
		t.Fatal("expected Alpha exact connected-character snapshot to resolve")
	}
	if snapshot.Name != "Alpha" || snapshot.VID != alpha.Entity.VID || snapshot.MapIndex != 1 || snapshot.X != 1100 || snapshot.Y != 2100 || snapshot.Empire != 2 || snapshot.GuildID != 17 {
		t.Fatalf("unexpected exact connected-character snapshot: %+v", snapshot)
	}
	if _, ok := NewScopes(topology, registry).ConnectedCharacterSnapshotByExactName("Missing"); ok {
		t.Fatal("expected missing connected-character snapshot to fail closed")
	}
}

func TestScopesVisibilitySnapshotsFollowConfiguredPolicyAndOrder(t *testing.T) {
	topology := NewBootstrapTopology(1).WithRadiusVisibilityPolicy(400, 200)
	registry := NewEntityRegistryWithTopology(topology)
	zulu := entityRegistryCharacter("Zulu", 0x02040101, 42, 1700, 2800)
	zulu.Empire = 2
	registry.RegisterPlayer(zulu)
	alpha := entityRegistryCharacter("Alpha", 0x02040102, 42, 1900, 2900)
	alpha.Empire = 2
	alphaEntity := registry.RegisterPlayer(alpha)
	bravo := entityRegistryCharacter("Bravo", 0x02040103, 42, 1750, 2820)
	bravo.Empire = 2
	bravoEntity := registry.RegisterPlayer(bravo)

	snapshots := NewScopes(topology, registry).VisibilitySnapshots()
	if len(snapshots) != 3 {
		t.Fatalf("expected 3 visibility snapshots, got %+v", snapshots)
	}
	if snapshots[0].Subject.Entity.ID != alphaEntity.Entity.ID || snapshots[1].Subject.Entity.ID != bravoEntity.Entity.ID || snapshots[2].Subject.Entity.Name != "Zulu" {
		t.Fatalf("expected deterministic subject ordering Alpha, Bravo, Zulu, got %+v", snapshots)
	}
	if len(snapshots[0].VisiblePeers) != 2 || snapshots[0].VisiblePeers[0].Entity.Name != "Bravo" || snapshots[0].VisiblePeers[1].Entity.Name != "Zulu" {
		t.Fatalf("expected Alpha to see Bravo and Zulu, got %+v", snapshots[0].VisiblePeers)
	}
	if len(snapshots[2].VisiblePeers) != 2 || snapshots[2].VisiblePeers[0].Entity.Name != "Alpha" || snapshots[2].VisiblePeers[1].Entity.Name != "Bravo" {
		t.Fatalf("expected Zulu to see Alpha and Bravo, got %+v", snapshots[2].VisiblePeers)
	}
}

func TestScopesVisibleStaticActorsFollowConfiguredVisibilityPolicyAndOrder(t *testing.T) {
	topology := NewBootstrapTopology(1).WithRadiusVisibilityPolicy(400, 200)
	registry := NewEntityRegistryWithTopology(topology)
	subjectCharacter := entityRegistryCharacter("Subject", 0x02040101, 42, 1700, 2800)
	subject := registry.RegisterPlayer(subjectCharacter)
	blacksmith, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "Blacksmith"}, Position: NewPosition(42, 1750, 2850), RaceNum: 20300})
	if !ok {
		t.Fatal("expected Blacksmith registration to succeed")
	}
	merchant, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "Merchant"}, Position: NewPosition(42, 1900, 2900), RaceNum: 20301})
	if !ok {
		t.Fatal("expected Merchant registration to succeed")
	}
	if _, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 2600, 3800), RaceNum: 20302}); !ok {
		t.Fatal("expected far static actor registration to succeed")
	}

	actors := NewScopes(topology, registry).VisibleStaticActors(subject.Character)
	if len(actors) != 2 {
		t.Fatalf("expected 2 visible static actors, got %+v", actors)
	}
	if actors[0].Entity.ID != blacksmith.Entity.ID || actors[1].Entity.ID != merchant.Entity.ID {
		t.Fatalf("expected deterministic visible static actor ordering [Blacksmith Merchant], got %+v", actors)
	}
	if actors[0].Position.MapIndex != 42 || actors[1].Position.MapIndex != 42 {
		t.Fatalf("expected visible static actors to preserve effective map presence, got %+v", actors)
	}
	if subject.Entity.ID == 0 {
		t.Fatal("expected subject entity to have a stable runtime identity")
	}
}

func TestStaticActorSnapshotOmitsRuntimeCombatHPPercentWithoutRuntimeState(t *testing.T) {
	topology := NewBootstrapTopology(1)
	actor := StaticEntity{Entity: Entity{ID: 7, Name: "PracticeMob"}, Position: NewPosition(42, 1200, 2200), RaceNum: 20350, CombatProfile: StaticActorCombatProfilePracticeMob, CombatKind: StaticActorCombatProfilePracticeMob, SpawnGroupRef: "practice.no_runtime_hp"}

	snapshot := staticActorSnapshot(topology, actor)
	if snapshot.CombatHPPercent != 0 || snapshot.Dead {
		t.Fatalf("expected worldruntime-only static-actor snapshots to omit runtime combat HP/dead state, got %+v", snapshot)
	}
	if snapshot.CombatMaxHP != PracticeMobBootstrapMaxHP || snapshot.CombatNormalDamage != PracticeMobBootstrapDamagePerNormalAttack || snapshot.CombatAttackValue != PracticeMobBootstrapAttackValue || snapshot.CombatDefenseValue != PracticeMobBootstrapDefenseValue {
		t.Fatalf("expected worldruntime-only static-actor snapshots to expose resolved combat profile formula metadata, got %+v", snapshot)
	}
}

func TestScopesSpawnGroupSnapshotsReturnOnlySpawnBackedActorsInDeterministicOrder(t *testing.T) {
	topology := NewBootstrapTopology(1)
	registry := NewEntityRegistryWithTopology(topology)
	if _, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuide"}, Position: NewPosition(42, 1100, 2100), RaceNum: 20300}); !ok {
		t.Fatal("expected plain static actor registration to succeed")
	}
	zulu, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "ZuluMob"}, Position: NewPosition(42, 1500, 2500), RaceNum: 20350, CombatProfile: StaticActorCombatProfileTrainingDummy, SpawnGroupRef: "practice.zulu"})
	if !ok {
		t.Fatal("expected zulu spawn actor registration to succeed")
	}
	alpha, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "AlphaMob"}, Position: NewPosition(1, 1200, 2200), RaceNum: 20351, CombatProfile: StaticActorCombatProfilePracticeMob, SpawnGroupRef: "practice.alpha", DeathReward: StaticActorDeathReward{Experience: 7, Gold: 11, DropVnums: []uint32{27002, 27001}}})
	if !ok {
		t.Fatal("expected alpha spawn actor registration to succeed")
	}

	snapshots := NewScopes(topology, registry).SpawnGroupSnapshots()
	if len(snapshots) != 2 {
		t.Fatalf("expected only two spawn-backed actor snapshots, got %+v", snapshots)
	}
	if snapshots[0].EntityID != alpha.Entity.ID || snapshots[1].EntityID != zulu.Entity.ID {
		t.Fatalf("expected deterministic spawn-group snapshot ordering [AlphaMob ZuluMob], got %+v", snapshots)
	}
	if snapshots[0].MapIndex != 1 || snapshots[0].SpawnGroupRef != "practice.alpha" || snapshots[0].CombatProfile != StaticActorCombatProfilePracticeMob || snapshots[0].RewardExperience != 7 || snapshots[0].RewardGold != 11 || !reflect.DeepEqual(snapshots[0].RewardDropVnums, []uint32{27001, 27002}) {
		t.Fatalf("unexpected alpha spawn-group snapshot: %+v", snapshots[0])
	}
}

func TestScopesSpawnGroupSnapshotsForMapReturnsOnlySpawnBackedActorsOnEffectiveMap(t *testing.T) {
	topology := NewBootstrapTopology(1)
	registry := NewEntityRegistryWithTopology(topology)
	if _, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuide"}, Position: NewPosition(42, 1100, 2100), RaceNum: 20300}); !ok {
		t.Fatal("expected plain static actor registration to succeed")
	}
	alpha, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "AlphaMob"}, Position: NewPosition(42, 1200, 2200), RaceNum: 20351, CombatProfile: StaticActorCombatProfilePracticeMob, SpawnGroupRef: "practice.alpha", DeathReward: StaticActorDeathReward{Experience: 7, Gold: 11, DropVnums: []uint32{27002, 27001}}})
	if !ok {
		t.Fatal("expected alpha spawn actor registration to succeed")
	}
	zulu, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "ZuluMob"}, Position: NewPosition(1, 1500, 2500), RaceNum: 20350, CombatProfile: StaticActorCombatProfileTrainingDummy, SpawnGroupRef: "practice.zulu"})
	if !ok {
		t.Fatal("expected zulu spawn actor registration to succeed")
	}

	snapshots := NewScopes(topology, registry).SpawnGroupSnapshotsForMap(42)
	if len(snapshots) != 1 {
		t.Fatalf("expected one spawn-backed actor on map 42, got %+v", snapshots)
	}
	if snapshots[0].EntityID != alpha.Entity.ID || snapshots[0].MapIndex != 42 || snapshots[0].SpawnGroupRef != "practice.alpha" || snapshots[0].CombatProfile != StaticActorCombatProfilePracticeMob || !reflect.DeepEqual(snapshots[0].RewardDropVnums, []uint32{27001, 27002}) {
		t.Fatalf("unexpected map-filtered spawn-group snapshot: %+v", snapshots[0])
	}
	if snapshots := NewScopes(topology, registry).SpawnGroupSnapshotsForMap(0); len(snapshots) != 1 || snapshots[0].EntityID != zulu.Entity.ID || snapshots[0].MapIndex != 1 {
		t.Fatalf("expected map 0 to use bootstrap effective map 1 and return zulu spawn actor, got %+v", snapshots)
	}
}

func TestScopesMapScopedStaticActorAndSpawnGroupLookupsUseMapOccupancyRows(t *testing.T) {
	topology := NewBootstrapTopology(1)
	registry := NewEntityRegistryWithTopology(topology)
	mapOnlyPlayer := registry.RegisterPlayer(entityRegistryCharacter("MapOnlyPlayer", 0x02040101, 99, 1100, 2100))
	if mapOnlyPlayer.Entity.ID == 0 {
		t.Fatal("expected player registration to create a map-only occupancy row")
	}
	plain, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuide"}, Position: NewPosition(42, 1100, 2100), RaceNum: 20300})
	if !ok {
		t.Fatal("expected plain static actor registration to succeed")
	}
	spawn, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "AlphaMob"}, Position: NewPosition(42, 1200, 2200), RaceNum: 20351, CombatProfile: StaticActorCombatProfilePracticeMob, SpawnGroupRef: "practice.alpha"})
	if !ok {
		t.Fatal("expected spawn actor registration to succeed")
	}
	bootstrapSpawn, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "BootstrapMob"}, Position: NewPosition(1, 1300, 2300), RaceNum: 20352, CombatProfile: StaticActorCombatProfileTrainingDummy, SpawnGroupRef: "practice.bootstrap"})
	if !ok {
		t.Fatal("expected bootstrap-map spawn actor registration to succeed")
	}

	scopes := NewScopes(topology, registry)
	actors, ok := scopes.StaticActorsForMap(42)
	if !ok {
		t.Fatal("expected map 42 static-actor lookup to resolve")
	}
	if len(actors) != 2 || actors[0].EntityID != spawn.Entity.ID || actors[1].EntityID != plain.Entity.ID {
		t.Fatalf("expected deterministic map 42 static actors [AlphaMob VillageGuide], got %+v", actors)
	}
	spawnGroups, ok := scopes.SpawnGroupsForMap(42)
	if !ok {
		t.Fatal("expected map 42 spawn-group lookup to resolve")
	}
	if len(spawnGroups) != 1 || spawnGroups[0].EntityID != spawn.Entity.ID || spawnGroups[0].SpawnGroupRef != "practice.alpha" {
		t.Fatalf("expected only AlphaMob spawn group on map 42, got %+v", spawnGroups)
	}
	bootstrapActors, ok := scopes.StaticActorsForMap(1)
	if !ok {
		t.Fatal("expected effective bootstrap-map static-actor lookup to resolve")
	}
	if len(bootstrapActors) != 1 || bootstrapActors[0].EntityID != bootstrapSpawn.Entity.ID || bootstrapActors[0].MapIndex != 1 {
		t.Fatalf("expected BootstrapMob on effective bootstrap map, got %+v", bootstrapActors)
	}
	emptyStaticActors, ok := scopes.StaticActorsForMap(99)
	if !ok || len(emptyStaticActors) != 0 {
		t.Fatalf("expected player-only occupied map 99 to resolve with empty static actor slice, got ok=%v actors=%+v", ok, emptyStaticActors)
	}
	emptySpawnGroups, ok := scopes.SpawnGroupsForMap(99)
	if !ok || len(emptySpawnGroups) != 0 {
		t.Fatalf("expected player-only occupied map 99 to resolve with empty spawn group slice, got ok=%v groups=%+v", ok, emptySpawnGroups)
	}
	if actors, ok := scopes.StaticActorsForMap(0); ok || len(actors) != 0 {
		t.Fatalf("expected map 0 scoped static-actor lookup to fail closed, got ok=%v actors=%+v", ok, actors)
	}
	if groups, ok := scopes.SpawnGroupsForMap(0); ok || len(groups) != 0 {
		t.Fatalf("expected map 0 scoped spawn-group lookup to fail closed, got ok=%v groups=%+v", ok, groups)
	}
}

func TestScopesSpawnGroupSnapshotByRefReturnsExactAuthoredSpawnGroup(t *testing.T) {
	topology := NewBootstrapTopology(1)
	registry := NewEntityRegistryWithTopology(topology)
	if _, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuide"}, Position: NewPosition(42, 1100, 2100), RaceNum: 20300}); !ok {
		t.Fatal("expected plain static actor registration to succeed")
	}
	alpha, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "AlphaMob"}, Position: NewPosition(1, 1200, 2200), RaceNum: 20351, CombatProfile: StaticActorCombatProfilePracticeMob, SpawnGroupRef: "practice.alpha", DeathReward: StaticActorDeathReward{Experience: 7, Gold: 11, DropVnums: []uint32{27002, 27001}}})
	if !ok {
		t.Fatal("expected alpha spawn actor registration to succeed")
	}
	if _, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "ZuluMob"}, Position: NewPosition(42, 1500, 2500), RaceNum: 20350, CombatProfile: StaticActorCombatProfileTrainingDummy, SpawnGroupRef: "practice.zulu"}); !ok {
		t.Fatal("expected zulu spawn actor registration to succeed")
	}

	snapshot, ok := NewScopes(topology, registry).SpawnGroupSnapshotByRef("practice.alpha")
	if !ok {
		t.Fatal("expected exact spawn-group ref lookup to resolve")
	}
	if snapshot.EntityID != alpha.Entity.ID || snapshot.Name != "AlphaMob" || snapshot.MapIndex != 1 || snapshot.SpawnGroupRef != "practice.alpha" || snapshot.CombatProfile != StaticActorCombatProfilePracticeMob || !reflect.DeepEqual(snapshot.RewardDropVnums, []uint32{27001, 27002}) {
		t.Fatalf("unexpected exact spawn-group snapshot: %+v", snapshot)
	}
	if _, ok := NewScopes(topology, registry).SpawnGroupSnapshotByRef("practice.missing"); ok {
		t.Fatal("expected missing spawn-group ref lookup to fail closed")
	}
	if _, ok := NewScopes(topology, registry).SpawnGroupSnapshotByRef("bad ref"); ok {
		t.Fatal("expected malformed spawn-group ref lookup to fail closed")
	}
}

func TestScopesSpawnGroupSnapshotByRefRejectsDuplicateAuthoredRefs(t *testing.T) {
	topology := NewBootstrapTopology(1)
	registry := NewEntityRegistryWithTopology(topology)
	if _, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "AlphaMob"}, Position: NewPosition(1, 1200, 2200), RaceNum: 20351, CombatProfile: StaticActorCombatProfilePracticeMob, SpawnGroupRef: "practice.duplicate"}); !ok {
		t.Fatal("expected alpha spawn actor registration to succeed")
	}
	if _, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "BravoMob"}, Position: NewPosition(1, 1300, 2300), RaceNum: 20352, CombatProfile: StaticActorCombatProfilePracticeMob, SpawnGroupRef: "practice.duplicate"}); !ok {
		t.Fatal("expected bravo spawn actor registration to succeed")
	}

	if snapshot, ok := NewScopes(topology, registry).SpawnGroupSnapshotByRef("practice.duplicate"); ok {
		t.Fatalf("expected duplicate spawn-group ref lookup to fail closed, got %+v", snapshot)
	}
}

func TestScopesVisibleStaticActorsRepairFromMapIndexPresence(t *testing.T) {
	topology := NewBootstrapTopology(1).WithRadiusVisibilityPolicy(400, 200)
	registry := NewEntityRegistryWithTopology(topology)
	subject := registry.RegisterPlayer(entityRegistryCharacter("Subject", 0x02040101, 42, 1700, 2800))
	guard, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1750, 2850), RaceNum: 20300})
	if !ok {
		t.Fatal("expected guard registration to succeed")
	}
	if _, ok := registry.staticActors.Remove(guard.Entity.ID); !ok {
		t.Fatal("expected direct non-player-directory removal to simulate partial teardown")
	}

	actors := NewScopes(topology, registry).VisibleStaticActors(subject.Character)
	if len(actors) != 1 || actors[0].Entity.ID != guard.Entity.ID || actors[0].Entity.Name != guard.Entity.Name {
		t.Fatalf("expected visible static actors to repair from surviving map-index presence, got %+v", actors)
	}
	if _, ok := registry.StaticActorByVID(uint32(guard.Entity.ID)); !ok {
		t.Fatal("expected scope visibility repair to restore static actor visibility-VID lookup")
	}
}

func TestScopesVisibleStaticActorsSkipDirectoryActorWithMapOnlyPlayerVisibleIDCollision(t *testing.T) {
	topology := NewBootstrapTopology(1).WithRadiusVisibilityPolicy(400, 200)
	registry := NewEntityRegistryWithTopology(topology)
	subject := registry.RegisterPlayer(entityRegistryCharacter("Subject", 0x02040101, 42, 1700, 2800))
	actor := StaticEntity{Entity: Entity{ID: 0x02040122, Kind: EntityKindStaticActor, Name: "DirectoryOnlyGuard"}, Position: NewPosition(42, 1750, 2850), RaceNum: 20300}
	if !registry.staticActors.Register(actor) {
		t.Fatal("expected direct static actor directory registration to simulate partial map-index loss")
	}
	collidingPlayer := newPlayerEntity(17, entityRegistryCharacter("MapOnlyAlpha", uint32(actor.Entity.ID), 77, 1100, 2100))
	if !registry.maps.Register(collidingPlayer) {
		t.Fatal("expected direct player map-index registration to simulate missing player directory")
	}

	actors := NewScopes(topology, registry).VisibleStaticActors(subject.Character)
	if len(actors) != 0 {
		t.Fatalf("expected visible static actor scope to skip actor over map-only player visible-ID collision, got %+v", actors)
	}
}

func TestScopesVisibleStaticActorByVIDSkipsDirectoryActorWithMapOnlyPlayerVisibleIDCollision(t *testing.T) {
	topology := NewBootstrapTopology(1).WithRadiusVisibilityPolicy(400, 200)
	registry := NewEntityRegistryWithTopology(topology)
	subject := registry.RegisterPlayer(entityRegistryCharacter("Subject", 0x02040101, 42, 1700, 2800))
	actor := StaticEntity{Entity: Entity{ID: 0x02040122, Kind: EntityKindStaticActor, Name: "DirectoryOnlyGuard"}, Position: NewPosition(42, 1750, 2850), RaceNum: 20300}
	if !registry.staticActors.Register(actor) {
		t.Fatal("expected direct static actor directory registration to simulate partial map-index loss")
	}
	collidingPlayer := newPlayerEntity(17, entityRegistryCharacter("MapOnlyAlpha", uint32(actor.Entity.ID), 77, 1100, 2100))
	if !registry.maps.Register(collidingPlayer) {
		t.Fatal("expected direct player map-index registration to simulate missing player directory")
	}

	if lookup, ok := NewScopes(topology, registry).VisibleStaticActorByVID(subject.Character, uint32(actor.Entity.ID)); ok {
		t.Fatalf("expected visible static actor VID target lookup to fail closed over map-only player visible-ID collision, got %+v", lookup)
	}
}

func TestVisibleGroundItemsFollowConfiguredVisibilityPolicyAndRejectZeroVID(t *testing.T) {
	topology := NewBootstrapTopology(1).WithRadiusVisibilityPolicy(400, 200)
	subject := entityRegistryCharacter("Subject", 0x02040101, 0, 1700, 2800)
	groundItems := []GroundItemOccupancy{
		{VID: 0x05030002, Vnum: 27002, Count: 1, OwnerName: "Bravo", MapIndex: 1, X: 1900, Y: 2900},
		{VID: 0, Vnum: 27003, Count: 1, OwnerName: "Malformed", MapIndex: 1, X: 1750, Y: 2850},
		{VID: 0x05030001, Vnum: 27001, Count: 2, OwnerName: "Alpha", MapIndex: 0, X: 1720, Y: 2820},
		{VID: 0x05030003, Vnum: 27004, Count: 1, OwnerName: "Far", MapIndex: 1, X: 2600, Y: 3800},
	}

	visible := VisibleGroundItems(topology, subject, groundItems)
	if len(visible) != 2 {
		t.Fatalf("expected 2 visible non-zero ground items, got %+v", visible)
	}
	if visible[0].VID != 0x05030001 || visible[0].MapIndex != 1 || visible[1].VID != 0x05030002 || visible[1].MapIndex != 1 {
		t.Fatalf("expected deterministic visible ground items with effective map indexes, got %+v", visible)
	}
}

func TestAppendGroundItemsToMapOccupancySnapshotsRejectsZeroVIDAndKeepsStaticOnlyMaps(t *testing.T) {
	topology := NewBootstrapTopology(1)
	base := []MapOccupancySnapshot{{
		MapIndex:         42,
		StaticActorCount: 1,
		StaticActors:     []StaticActorSnapshot{{EntityID: 7, Name: "Guard", MapIndex: 42, X: 1700, Y: 2800, RaceNum: 20300}},
	}}
	groundItems := []GroundItemOccupancy{
		{VID: 0, Vnum: 27003, Count: 1, OwnerName: "Malformed", MapIndex: 42, X: 1750, Y: 2850},
		{VID: 0x05030002, Vnum: 27002, Count: 1, OwnerName: "Bravo", MapIndex: 42, X: 1900, Y: 2900},
		{VID: 0x05030001, Vnum: 27001, Count: 2, OwnerName: "Alpha", MapIndex: 99, X: 1720, Y: 2820},
	}

	snapshots := AppendGroundItemsToMapOccupancySnapshots(topology, base, groundItems)
	if len(snapshots) != 2 {
		t.Fatalf("expected static map plus ground-only map, got %+v", snapshots)
	}
	if snapshots[0].MapIndex != 42 || snapshots[0].StaticActorCount != 1 || snapshots[0].GroundItemCount != 1 || snapshots[0].GroundItems[0].VID != 0x05030002 {
		t.Fatalf("expected map 42 to keep static actor and one valid ground item, got %+v", snapshots[0])
	}
	if snapshots[1].MapIndex != 99 || snapshots[1].GroundItemCount != 1 || snapshots[1].GroundItems[0].VID != 0x05030001 {
		t.Fatalf("expected map 99 ground-only occupancy, got %+v", snapshots[1])
	}
}

func TestRelocateGroundItemVisibilityDiffRejectsZeroVIDAndUsesConfiguredPolicy(t *testing.T) {
	topology := NewBootstrapTopology(1).WithRadiusVisibilityPolicy(400, 200)
	current := entityRegistryCharacter("Subject", 0x02040101, 42, 1700, 2800)
	target := current
	target.X = 2600
	target.Y = 3800
	groundItems := []GroundItemOccupancy{
		{VID: 0, Vnum: 27003, Count: 1, OwnerName: "Malformed", MapIndex: 42, X: 1750, Y: 2850},
		{VID: 0x05030001, Vnum: 27001, Count: 2, OwnerName: "NearBefore", MapIndex: 42, X: 1720, Y: 2820},
		{VID: 0x05030002, Vnum: 27002, Count: 1, OwnerName: "NearAfter", MapIndex: 42, X: 2620, Y: 3820},
	}

	diff := RelocateGroundItemVisibilityDiff(topology, current, target, groundItems)
	if len(diff.CurrentVisibleItems) != 1 || diff.CurrentVisibleItems[0].VID != 0x05030001 {
		t.Fatalf("expected only pre-move valid ground item visible before relocate, got %+v", diff.CurrentVisibleItems)
	}
	if len(diff.TargetVisibleItems) != 1 || diff.TargetVisibleItems[0].VID != 0x05030002 {
		t.Fatalf("expected only post-move valid ground item visible after relocate, got %+v", diff.TargetVisibleItems)
	}
	if len(diff.RemovedVisibleItems) != 1 || diff.RemovedVisibleItems[0].VID != 0x05030001 || len(diff.AddedVisibleItems) != 1 || diff.AddedVisibleItems[0].VID != 0x05030002 {
		t.Fatalf("expected one removed and one added ground item, got removed=%+v added=%+v", diff.RemovedVisibleItems, diff.AddedVisibleItems)
	}
}

func TestBuildStaticActorTargetDiffDeepClonesPlayerInventories(t *testing.T) {
	current := []PlayerEntity{{
		Entity:    Entity{ID: 10, Kind: EntityKindPlayer, Name: "CurrentPeer", VID: 0x02040110},
		Character: entityRegistryCharacter("CurrentPeer", 0x02040110, 1, 1000, 2000),
	}}
	current[0].Character.Inventory = append(current[0].Character.Inventory, inventory.ItemInstance{ID: 101, Vnum: 27001, Count: 1})
	target := []PlayerEntity{{
		Entity:    Entity{ID: 11, Kind: EntityKindPlayer, Name: "TargetPeer", VID: 0x02040111},
		Character: entityRegistryCharacter("TargetPeer", 0x02040111, 1, 1200, 2200),
	}}
	target[0].Character.Inventory = append(target[0].Character.Inventory, inventory.ItemInstance{ID: 102, Vnum: 27002, Count: 1})

	diff := buildStaticActorTargetDiff(current, target)
	diff.CurrentVisibleTargets[0].Character.Inventory[0].Vnum = 11111
	diff.RemovedVisibleTargets[0].Character.Inventory[0].Vnum = 22222
	diff.TargetVisibleTargets[0].Character.Inventory[0].Vnum = 33333
	diff.AddedVisibleTargets[0].Character.Inventory[0].Vnum = 44444

	if current[0].Character.Inventory[0].Vnum != 27001 {
		t.Fatalf("expected current target inventory to stay cloned, got %+v", current[0].Character.Inventory)
	}
	if target[0].Character.Inventory[0].Vnum != 27002 {
		t.Fatalf("expected target inventory to stay cloned, got %+v", target[0].Character.Inventory)
	}
}

func TestBuildStaticActorVisibilityDiffDeepClonesRewardDropVnums(t *testing.T) {
	current := []StaticEntity{{
		Entity:      Entity{ID: 10, Kind: EntityKindStaticActor, Name: "RewardMob"},
		Position:    NewPosition(1, 1000, 2000),
		RaceNum:     20300,
		DeathReward: StaticActorDeathReward{DropVnums: []uint32{27001, 27002}},
	}}
	target := []StaticEntity{{
		Entity:      Entity{ID: 11, Kind: EntityKindStaticActor, Name: "TargetRewardMob"},
		Position:    NewPosition(1, 1200, 2200),
		RaceNum:     20301,
		DeathReward: StaticActorDeathReward{DropVnums: []uint32{27003, 27004}},
	}}

	diff := buildStaticActorVisibilityDiff(current, target)
	diff.CurrentVisibleActors[0].DeathReward.DropVnums[0] = 11111
	diff.RemovedVisibleActors[0].DeathReward.DropVnums[1] = 22222
	diff.TargetVisibleActors[0].DeathReward.DropVnums[0] = 33333
	diff.AddedVisibleActors[0].DeathReward.DropVnums[1] = 44444

	if current[0].DeathReward.DropVnums[0] != 27001 || current[0].DeathReward.DropVnums[1] != 27002 {
		t.Fatalf("expected current static actor reward drops to stay cloned, got %+v", current[0].DeathReward.DropVnums)
	}
	if target[0].DeathReward.DropVnums[0] != 27003 || target[0].DeathReward.DropVnums[1] != 27004 {
		t.Fatalf("expected target static actor reward drops to stay cloned, got %+v", target[0].DeathReward.DropVnums)
	}
}

func TestScopesVisibleStaticActorByVIDRequiresCurrentVisibility(t *testing.T) {
	topology := NewBootstrapTopology(1).WithRadiusVisibilityPolicy(400, 200)
	registry := NewEntityRegistryWithTopology(topology)
	subject := entityRegistryCharacter("Subject", 0x02040101, 42, 1700, 2800)
	registry.RegisterPlayer(subject)
	nearActor, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "Blacksmith"}, Position: NewPosition(42, 1750, 2850), RaceNum: 20300})
	if !ok {
		t.Fatal("expected near static actor registration to succeed")
	}
	farActor, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 2600, 3800), RaceNum: 20301})
	if !ok {
		t.Fatal("expected far static actor registration to succeed")
	}

	scopes := NewScopes(topology, registry)
	lookup, ok := scopes.VisibleStaticActorByVID(subject, uint32(nearActor.Entity.ID))
	if !ok || lookup.Entity.ID != nearActor.Entity.ID || lookup.Entity.Name != nearActor.Entity.Name {
		t.Fatalf("expected visible static actor VID lookup to return Blacksmith, got actor=%+v ok=%v", lookup, ok)
	}
	if _, ok := scopes.VisibleStaticActorByVID(subject, uint32(farActor.Entity.ID)); ok {
		t.Fatal("expected invisible static actor VID lookup to fail")
	}
	if _, ok := scopes.VisibleStaticActorByVID(subject, 0); ok {
		t.Fatal("expected zero static actor VID lookup to fail")
	}
}

func TestScopesVisibleStaticActorByVIDWithinInteractionRangeRequiresCurrentRange(t *testing.T) {
	topology := NewBootstrapTopology(1)
	registry := NewEntityRegistryWithTopology(topology)
	subject := entityRegistryCharacter("Subject", 0x02040101, 42, 1700, 2800)
	registry.RegisterPlayer(subject)
	nearActor, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "Blacksmith"}, Position: NewPosition(42, 1850, 2900), RaceNum: 20300})
	if !ok {
		t.Fatal("expected near static actor registration to succeed")
	}
	farActor, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 3200, 4300), RaceNum: 20301})
	if !ok {
		t.Fatal("expected far static actor registration to succeed")
	}

	scopes := NewScopes(topology, registry)
	lookup, ok := scopes.VisibleStaticActorByVIDWithinInteractionRange(subject, uint32(nearActor.Entity.ID), 300)
	if !ok || lookup.Entity.ID != nearActor.Entity.ID {
		t.Fatalf("expected near static actor to stay interactable within range, got actor=%+v ok=%v", lookup, ok)
	}
	if _, ok := scopes.VisibleStaticActorByVIDWithinInteractionRange(subject, uint32(farActor.Entity.ID), 300); ok {
		t.Fatal("expected visible but far static actor to be rejected by interaction range gate")
	}
	if _, ok := scopes.VisibleStaticActorByVIDWithinInteractionRange(subject, 0, 300); ok {
		t.Fatal("expected zero static actor VID range lookup to fail")
	}
}

func TestStaticActorWithinInteractionRangeRequiresSameEffectiveMap(t *testing.T) {
	subject := entityRegistryCharacter("Subject", 0x02040101, 42, 1700, 2800)
	actor := StaticEntity{Entity: Entity{ID: 10, Name: "NearbyOtherMap"}, Position: NewPosition(43, 1701, 2801), RaceNum: 20300}

	if StaticActorWithinInteractionRange(subject, actor, 300) {
		t.Fatal("expected nearby static actor on another map to stay outside interaction range")
	}
}

// The radius is inclusive and must not overflow for any int32 coordinates.
func TestStaticActorWithinInteractionRangeOverflowBoundaries(t *testing.T) {
	const hi int32 = 1<<31 - 1
	const lo int32 = -1 << 31
	cases := []struct {
		name                   string
		sx, sy, ax, ay, radius int32
		smap, amap             uint32
		want                   bool
	}{
		{"extreme x forward", hi, 0, lo, 0, hi, 1, 1, false},
		{"extreme x reverse", lo, 0, hi, 0, hi, 1, 1, false},
		{"extreme y forward", 0, hi, 0, lo, hi, 1, 1, false},
		{"extreme y reverse", 0, lo, 0, hi, hi, 1, 1, false},
		{"extreme both axes", hi, hi, lo, lo, hi, 1, 1, false},
		{"largest radius exact", 0, 0, hi, 0, hi, 1, 1, true},
		{"largest radius two axes", 0, 0, hi, hi, hi, 1, 1, false},
		{"largest radius outside", 0, 0, lo, 0, hi, 1, 1, false},
		{"diagonal exact", 0, 0, 3, 4, 5, 1, 1, true},
		{"diagonal outside", 0, 0, 3, 5, 5, 1, 1, false},
		{"x exact positive", 0, 0, 5, 0, 5, 1, 1, true},
		{"x exact negative", 0, 0, -5, 0, 5, 1, 1, true},
		{"x outside positive", 0, 0, 6, 0, 5, 1, 1, false},
		{"x outside negative", 0, 0, -6, 0, 5, 1, 1, false},
		{"y exact positive", 0, 0, 0, 5, 5, 1, 1, true},
		{"y exact negative", 0, 0, 0, -5, 5, 1, 1, true},
		{"y outside positive", 0, 0, 0, 6, 5, 1, 1, false},
		{"y outside negative", 0, 0, 0, -6, 5, 1, 1, false},
		{"zero radius", 0, 0, 0, 0, 0, 1, 1, false},
		{"negative radius", 0, 0, 0, 0, -1, 1, 1, false},
		{"zero subject map", 0, 0, 0, 0, 1, 0, bootstrapMapIndex, true},
		{"zero actor map", 0, 0, 0, 0, 1, bootstrapMapIndex, 0, true},
		{"different map", 0, 0, 0, 0, 1, 1, 2, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			subject := entityRegistryCharacter("Subject", 1, tc.smap, tc.sx, tc.sy)
			actor := StaticEntity{Position: NewPosition(tc.amap, tc.ax, tc.ay)}
			if got := StaticActorWithinInteractionRange(subject, actor, tc.radius); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestScopesCharacterVisibilitySnapshotsIncludeVisibleStaticActors(t *testing.T) {
	topology := NewBootstrapTopology(1).WithRadiusVisibilityPolicy(400, 200)
	registry := NewEntityRegistryWithTopology(topology)
	subject := registry.RegisterPlayer(entityRegistryCharacter("Subject", 0x02040101, 42, 1700, 2800))
	alchemist, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "Alchemist"}, Position: NewPosition(42, 1720, 2810), RaceNum: 20302})
	if !ok {
		t.Fatal("expected Alchemist registration to succeed")
	}
	merchant, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "Merchant"}, Position: NewPosition(42, 1900, 2900), RaceNum: 20301})
	if !ok {
		t.Fatal("expected Merchant registration to succeed")
	}
	if _, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 2600, 3800), RaceNum: 20300}); !ok {
		t.Fatal("expected far static actor registration to succeed")
	}
	spawn, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "PracticeMob"}, Position: NewPosition(42, 1740, 2820), RaceNum: 20350, CombatProfile: StaticActorCombatProfilePracticeMob, SpawnGroupRef: "practice.mob"})
	if !ok {
		t.Fatal("expected visible spawn-group actor registration to succeed")
	}
	if _, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "FarPracticeMob"}, Position: NewPosition(42, 2700, 3900), RaceNum: 20350, CombatProfile: StaticActorCombatProfilePracticeMob, SpawnGroupRef: "practice.far_mob"}); !ok {
		t.Fatal("expected far spawn-group actor registration to succeed")
	}

	snapshots := NewScopes(topology, registry).CharacterVisibilitySnapshots()
	if len(snapshots) != 1 {
		t.Fatalf("expected 1 character visibility snapshot, got %+v", snapshots)
	}
	if snapshots[0].VID != subject.Character.VID {
		t.Fatalf("expected subject snapshot for VID %#08x, got %+v", subject.Character.VID, snapshots[0])
	}
	if len(snapshots[0].VisibleStaticActors) != 3 {
		t.Fatalf("expected 3 visible static actors in character visibility snapshot, got %+v", snapshots[0].VisibleStaticActors)
	}
	if snapshots[0].VisibleStaticActors[0].EntityID != alchemist.Entity.ID || snapshots[0].VisibleStaticActors[1].EntityID != merchant.Entity.ID || snapshots[0].VisibleStaticActors[2].EntityID != spawn.Entity.ID {
		t.Fatalf("expected deterministic visible static actor snapshots [Alchemist Merchant PracticeMob], got %+v", snapshots[0].VisibleStaticActors)
	}
	if len(snapshots[0].VisibleSpawnGroups) != 1 || snapshots[0].VisibleSpawnGroups[0].EntityID != spawn.Entity.ID || snapshots[0].VisibleSpawnGroups[0].SpawnGroupRef != "practice.mob" {
		t.Fatalf("expected visible spawn-group subset [PracticeMob], got %+v", snapshots[0].VisibleSpawnGroups)
	}
}

func TestScopesCharacterInteractionVisibilitySnapshotsIncludeOnlyVisibleInteractableStaticActors(t *testing.T) {
	topology := NewBootstrapTopology(1).WithRadiusVisibilityPolicy(400, 200)
	registry := NewEntityRegistryWithTopology(topology)
	subject := registry.RegisterPlayer(entityRegistryCharacter("Subject", 0x02040101, 42, 1700, 2800))
	alchemist, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "Alchemist"}, Position: NewPosition(42, 1720, 2810), RaceNum: 20302, InteractionKind: "info", InteractionRef: "lore:alchemist"})
	if !ok {
		t.Fatal("expected Alchemist registration to succeed")
	}
	merchant, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "Merchant"}, Position: NewPosition(42, 1900, 2900), RaceNum: 20301, InteractionKind: "talk", InteractionRef: "npc:merchant"})
	if !ok {
		t.Fatal("expected Merchant registration to succeed")
	}
	if _, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "Blacksmith"}, Position: NewPosition(42, 1750, 2850), RaceNum: 20300}); !ok {
		t.Fatal("expected non-interactable Blacksmith registration to succeed")
	}
	if _, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 2600, 3800), RaceNum: 20303, InteractionKind: "talk", InteractionRef: "npc:village_guard"}); !ok {
		t.Fatal("expected far interactable static actor registration to succeed")
	}

	snapshots := NewScopes(topology, registry).CharacterInteractionVisibilitySnapshots()
	if len(snapshots) != 1 {
		t.Fatalf("expected 1 interaction visibility snapshot, got %+v", snapshots)
	}
	if snapshots[0].VID != subject.Character.VID {
		t.Fatalf("expected subject interaction snapshot for VID %#08x, got %+v", subject.Character.VID, snapshots[0])
	}
	if len(snapshots[0].VisibleInteractableStaticActors) != 2 {
		t.Fatalf("expected 2 visible interactable static actors, got %+v", snapshots[0].VisibleInteractableStaticActors)
	}
	if snapshots[0].VisibleInteractableStaticActors[0].EntityID != alchemist.Entity.ID || snapshots[0].VisibleInteractableStaticActors[1].EntityID != merchant.Entity.ID {
		t.Fatalf("expected deterministic visible interactable static actor snapshots [Alchemist Merchant], got %+v", snapshots[0].VisibleInteractableStaticActors)
	}
}

func TestScopesRelocateStaticActorVisibilityDiffUsesConfiguredPolicyAndOrder(t *testing.T) {
	topology := NewBootstrapTopology(1).WithRadiusVisibilityPolicy(400, 200)
	registry := NewEntityRegistryWithTopology(topology)
	current := entityRegistryCharacter("Subject", 0x02040101, 42, 1700, 2800)
	registry.RegisterPlayer(current)
	originActor, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "Blacksmith"}, Position: NewPosition(42, 1750, 2850), RaceNum: 20300})
	if !ok {
		t.Fatal("expected origin static actor registration to succeed")
	}
	if _, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 2600, 3800), RaceNum: 20301}); !ok {
		t.Fatal("expected far static actor registration to succeed")
	}
	targetActorA, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "Alchemist"}, Position: NewPosition(42, 5000, 5000), RaceNum: 20302})
	if !ok {
		t.Fatal("expected first destination static actor registration to succeed")
	}
	targetActorB, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "Merchant"}, Position: NewPosition(42, 5200, 5100), RaceNum: 20303})
	if !ok {
		t.Fatal("expected second destination static actor registration to succeed")
	}

	target := current
	target.X = 5000
	target.Y = 5000

	diff := NewScopes(topology, registry).RelocateStaticActorVisibilityDiff(current, target)
	if len(diff.CurrentVisibleActors) != 1 || diff.CurrentVisibleActors[0].Entity.ID != originActor.Entity.ID {
		t.Fatalf("expected current visible static actors [Blacksmith], got %+v", diff.CurrentVisibleActors)
	}
	if len(diff.TargetVisibleActors) != 2 || diff.TargetVisibleActors[0].Entity.ID != targetActorA.Entity.ID || diff.TargetVisibleActors[1].Entity.ID != targetActorB.Entity.ID {
		t.Fatalf("expected deterministic target visible static actors [Alchemist Merchant], got %+v", diff.TargetVisibleActors)
	}
	if len(diff.RemovedVisibleActors) != 1 || diff.RemovedVisibleActors[0].Entity.ID != originActor.Entity.ID {
		t.Fatalf("expected removed visible static actors [Blacksmith], got %+v", diff.RemovedVisibleActors)
	}
	if len(diff.AddedVisibleActors) != 2 || diff.AddedVisibleActors[0].Entity.ID != targetActorA.Entity.ID || diff.AddedVisibleActors[1].Entity.ID != targetActorB.Entity.ID {
		t.Fatalf("expected added visible static actors [Alchemist Merchant], got %+v", diff.AddedVisibleActors)
	}
}

func TestScopesRelocateStaticActorTargetDiffUsesConfiguredPolicyAndOrder(t *testing.T) {
	topology := NewBootstrapTopology(1).WithRadiusVisibilityPolicy(400, 200)
	registry := NewEntityRegistryWithTopology(topology)
	originNear := registry.RegisterPlayer(entityRegistryCharacter("OriginNear", 0x02040101, 42, 1700, 2800))
	registry.RegisterPlayer(entityRegistryCharacter("FarPeer", 0x02040102, 42, 2600, 3800))
	alphaTarget := registry.RegisterPlayer(entityRegistryCharacter("AlphaTarget", 0x02040103, 42, 5000, 5000))
	bravoTarget := registry.RegisterPlayer(entityRegistryCharacter("BravoTarget", 0x02040104, 42, 5200, 5100))

	current := StaticEntity{Entity: Entity{ID: 1, Name: "Blacksmith"}, Position: NewPosition(42, 1750, 2850), RaceNum: 20300}
	target := StaticEntity{Entity: Entity{ID: 1, Name: "Merchant"}, Position: NewPosition(42, 5000, 5000), RaceNum: 20301}

	diff := NewScopes(topology, registry).RelocateStaticActorTargetDiff(current, target)
	if len(diff.CurrentVisibleTargets) != 1 || diff.CurrentVisibleTargets[0].Entity.ID != originNear.Entity.ID {
		t.Fatalf("expected current visible targets [OriginNear], got %+v", diff.CurrentVisibleTargets)
	}
	if len(diff.TargetVisibleTargets) != 2 || diff.TargetVisibleTargets[0].Entity.ID != alphaTarget.Entity.ID || diff.TargetVisibleTargets[1].Entity.ID != bravoTarget.Entity.ID {
		t.Fatalf("expected target visible targets [AlphaTarget BravoTarget], got %+v", diff.TargetVisibleTargets)
	}
	if len(diff.RetainedVisibleTargets) != 0 {
		t.Fatalf("expected no retained visible targets, got %+v", diff.RetainedVisibleTargets)
	}
	if len(diff.RemovedVisibleTargets) != 1 || diff.RemovedVisibleTargets[0].Entity.ID != originNear.Entity.ID {
		t.Fatalf("expected removed visible targets [OriginNear], got %+v", diff.RemovedVisibleTargets)
	}
	if len(diff.AddedVisibleTargets) != 2 || diff.AddedVisibleTargets[0].Entity.ID != alphaTarget.Entity.ID || diff.AddedVisibleTargets[1].Entity.ID != bravoTarget.Entity.ID {
		t.Fatalf("expected added visible targets [AlphaTarget BravoTarget], got %+v", diff.AddedVisibleTargets)
	}
}

func TestScopesEnterVisibilityDiffUsesConfiguredPolicyAndRegistrySnapshot(t *testing.T) {
	topology := NewBootstrapTopology(1).WithRadiusVisibilityPolicy(400, 200)
	registry := NewEntityRegistryWithTopology(topology)
	nearPeer := entityRegistryCharacter("NearPeer", 0x02040101, 42, 1900, 2900)
	registry.RegisterPlayer(nearPeer)
	registry.RegisterPlayer(entityRegistryCharacter("FarPeer", 0x02040102, 42, 2600, 3800))

	subject := entityRegistryCharacter("Subject", 0x02040103, 42, 1700, 2800)
	diff := NewScopes(topology, registry).EnterVisibilityDiff(subject)
	if len(diff.CurrentVisiblePeers) != 0 {
		t.Fatalf("expected no current visible peers before enter, got %+v", diff.CurrentVisiblePeers)
	}
	if len(diff.TargetVisiblePeers) != 1 || diff.TargetVisiblePeers[0].Name != "NearPeer" {
		t.Fatalf("expected target visible peers [NearPeer], got %+v", diff.TargetVisiblePeers)
	}
	if len(diff.AddedVisiblePeers) != 1 || diff.AddedVisiblePeers[0].Name != "NearPeer" {
		t.Fatalf("expected added visible peers [NearPeer], got %+v", diff.AddedVisiblePeers)
	}
	if len(diff.RemovedVisiblePeers) != 0 {
		t.Fatalf("expected no removed visible peers on enter, got %+v", diff.RemovedVisiblePeers)
	}
}

func TestScopesLeaveVisibilityDiffUsesConfiguredPolicyAndRegistrySnapshot(t *testing.T) {
	topology := NewBootstrapTopology(1).WithRadiusVisibilityPolicy(400, 200)
	registry := NewEntityRegistryWithTopology(topology)
	subjectCharacter := entityRegistryCharacter("Subject", 0x02040101, 42, 1700, 2800)
	subject := registry.RegisterPlayer(subjectCharacter)
	nearPeer := entityRegistryCharacter("NearPeer", 0x02040102, 42, 1900, 2900)
	registry.RegisterPlayer(nearPeer)
	registry.RegisterPlayer(entityRegistryCharacter("FarPeer", 0x02040103, 42, 2600, 3800))

	diff := NewScopes(topology, registry).LeaveVisibilityDiff(subject.Character)
	if len(diff.CurrentVisiblePeers) != 1 || diff.CurrentVisiblePeers[0].Name != "NearPeer" {
		t.Fatalf("expected current visible peers [NearPeer], got %+v", diff.CurrentVisiblePeers)
	}
	if len(diff.TargetVisiblePeers) != 0 {
		t.Fatalf("expected no target visible peers after leave, got %+v", diff.TargetVisiblePeers)
	}
	if len(diff.RemovedVisiblePeers) != 1 || diff.RemovedVisiblePeers[0].Name != "NearPeer" {
		t.Fatalf("expected removed visible peers [NearPeer], got %+v", diff.RemovedVisiblePeers)
	}
	if len(diff.AddedVisiblePeers) != 0 {
		t.Fatalf("expected no added visible peers on leave, got %+v", diff.AddedVisiblePeers)
	}
}

func TestScopesRelocateVisibilityDiffUsesConfiguredPolicyAndRegistrySnapshot(t *testing.T) {
	topology := NewBootstrapTopology(1).WithRadiusVisibilityPolicy(400, 200)
	registry := NewEntityRegistryWithTopology(topology)
	subjectCharacter := entityRegistryCharacter("Subject", 0x02040101, 42, 1700, 2800)
	registry.RegisterPlayer(subjectCharacter)
	registry.RegisterPlayer(entityRegistryCharacter("OriginPeer", 0x02040102, 42, 1900, 2900))
	registry.RegisterPlayer(entityRegistryCharacter("FarPeer", 0x02040103, 42, 2600, 3800))
	registry.RegisterPlayer(entityRegistryCharacter("DestinationPeer", 0x02040104, 42, 5200, 5100))

	target := subjectCharacter
	target.X = 5000
	target.Y = 5000

	diff := NewScopes(topology, registry).RelocateVisibilityDiff(subjectCharacter, target)
	if len(diff.CurrentVisiblePeers) != 1 || diff.CurrentVisiblePeers[0].Name != "OriginPeer" {
		t.Fatalf("expected current visible peers [OriginPeer], got %+v", diff.CurrentVisiblePeers)
	}
	if len(diff.TargetVisiblePeers) != 1 || diff.TargetVisiblePeers[0].Name != "DestinationPeer" {
		t.Fatalf("expected target visible peers [DestinationPeer], got %+v", diff.TargetVisiblePeers)
	}
	if len(diff.RemovedVisiblePeers) != 1 || diff.RemovedVisiblePeers[0].Name != "OriginPeer" {
		t.Fatalf("expected removed visible peers [OriginPeer], got %+v", diff.RemovedVisiblePeers)
	}
	if len(diff.AddedVisiblePeers) != 1 || diff.AddedVisiblePeers[0].Name != "DestinationPeer" {
		t.Fatalf("expected added visible peers [DestinationPeer], got %+v", diff.AddedVisiblePeers)
	}
}

func TestScopesMapOccupancySnapshotsIncludeStaticOnlyMapsAndDeterministicOrder(t *testing.T) {
	topology := NewBootstrapTopology(1)
	registry := NewEntityRegistryWithTopology(topology)
	registry.RegisterPlayer(entityRegistryCharacter("Zulu", 0x02040101, 42, 1700, 2800))
	alpha := entityRegistryCharacter("Alpha", 0x02040102, 1, 1100, 2100)
	alpha.Empire = 2
	registry.RegisterPlayer(alpha)
	bravo := entityRegistryCharacter("Bravo", 0x02040103, 1, 1300, 2300)
	bravo.Empire = 3
	registry.RegisterPlayer(bravo)
	if _, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1800, 2900), RaceNum: 20300}); !ok {
		t.Fatal("expected destination static actor registration to succeed")
	}
	merchant, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "Merchant"}, Position: NewPosition(99, 900, 1200), RaceNum: 9001})
	if !ok {
		t.Fatal("expected static-only map actor registration to succeed")
	}
	blacksmith, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "Blacksmith"}, Position: NewPosition(1, 1500, 2500), RaceNum: 20016})
	if !ok {
		t.Fatal("expected bootstrap static actor registration to succeed")
	}

	snapshots := NewScopes(topology, registry).MapOccupancySnapshots()
	if len(snapshots) != 3 {
		t.Fatalf("expected 3 map occupancy snapshots, got %+v", snapshots)
	}
	if snapshots[0].MapIndex != 1 || snapshots[1].MapIndex != 42 || snapshots[2].MapIndex != 99 {
		t.Fatalf("expected deterministic map ordering [1 42 99], got %+v", snapshots)
	}
	if snapshots[0].CharacterCount != 2 || len(snapshots[0].Characters) != 2 || snapshots[0].Characters[0].Name != "Alpha" || snapshots[0].Characters[1].Name != "Bravo" {
		t.Fatalf("expected bootstrap map player snapshots [Alpha Bravo], got %+v", snapshots[0])
	}
	if snapshots[0].StaticActorCount != 1 || len(snapshots[0].StaticActors) != 1 || snapshots[0].StaticActors[0].EntityID != blacksmith.Entity.ID || snapshots[0].StaticActors[0].Name != "Blacksmith" {
		t.Fatalf("expected bootstrap map static actor Blacksmith, got %+v", snapshots[0])
	}
	if snapshots[1].CharacterCount != 1 || len(snapshots[1].Characters) != 1 || snapshots[1].Characters[0].Name != "Zulu" {
		t.Fatalf("expected destination map player snapshot Zulu, got %+v", snapshots[1])
	}
	if snapshots[2].CharacterCount != 0 || len(snapshots[2].Characters) != 0 || snapshots[2].StaticActorCount != 1 || len(snapshots[2].StaticActors) != 1 || snapshots[2].StaticActors[0].EntityID != merchant.Entity.ID || snapshots[2].StaticActors[0].Name != "Merchant" {
		t.Fatalf("expected static-only map snapshot for Merchant, got %+v", snapshots[2])
	}
}

func TestScopesMapOccupancySnapshotsExposeSpawnGroupSubsets(t *testing.T) {
	topology := NewBootstrapTopology(1)
	registry := NewEntityRegistryWithTopology(topology)
	plain, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "Blacksmith"}, Position: NewPosition(1, 1500, 2500), RaceNum: 20016})
	if !ok {
		t.Fatal("expected plain static actor registration to succeed")
	}
	spawn, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "PracticeMobAlpha"}, Position: NewPosition(1, 1600, 2600), RaceNum: 20350, CombatProfile: StaticActorCombatProfilePracticeMob, SpawnGroupRef: "practice.mob_alpha", DeathReward: StaticActorDeathReward{Experience: 7, Gold: 11, DropVnums: []uint32{27002, 27001}}})
	if !ok {
		t.Fatal("expected spawn-group static actor registration to succeed")
	}

	snapshots := NewScopes(topology, registry).MapOccupancySnapshots()
	if len(snapshots) != 1 {
		t.Fatalf("expected one occupied map, got %+v", snapshots)
	}
	if snapshots[0].StaticActorCount != 2 || len(snapshots[0].StaticActors) != 2 || snapshots[0].StaticActors[0].EntityID != plain.Entity.ID || snapshots[0].StaticActors[1].EntityID != spawn.Entity.ID {
		t.Fatalf("expected all static actors to stay in the full map occupancy actor list, got %+v", snapshots[0])
	}
	if snapshots[0].SpawnGroupCount != 1 || len(snapshots[0].SpawnGroups) != 1 {
		t.Fatalf("expected one spawn-group subset row, got %+v", snapshots[0])
	}
	group := snapshots[0].SpawnGroups[0]
	if group.EntityID != spawn.Entity.ID || group.SpawnGroupRef != "practice.mob_alpha" || group.CombatProfile != StaticActorCombatProfilePracticeMob || group.RewardExperience != 7 || group.RewardGold != 11 || !reflect.DeepEqual(group.RewardDropVnums, []uint32{27001, 27002}) {
		t.Fatalf("unexpected map occupancy spawn-group subset snapshot: %+v", group)
	}
}

func TestScopesStaticActorSnapshotsReturnDeterministicOrder(t *testing.T) {
	topology := NewBootstrapTopology(1)
	registry := NewEntityRegistryWithTopology(topology)
	zulu, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "ZuluStatue"}, Position: NewPosition(42, 1700, 2800), RaceNum: 20300})
	if !ok {
		t.Fatal("expected ZuluStatue registration to succeed")
	}
	alpha, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "AlphaForge"}, Position: NewPosition(1, 1100, 2100), RaceNum: 20016})
	if !ok {
		t.Fatal("expected AlphaForge registration to succeed")
	}
	alphaTwin, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "AlphaForge"}, Position: NewPosition(99, 900, 1200), RaceNum: 20017})
	if !ok {
		t.Fatal("expected second AlphaForge registration to succeed")
	}

	snapshots := NewScopes(topology, registry).StaticActorSnapshots()
	if len(snapshots) != 3 {
		t.Fatalf("expected 3 static actor snapshots, got %+v", snapshots)
	}
	if snapshots[0].EntityID != alpha.Entity.ID || snapshots[1].EntityID != alphaTwin.Entity.ID || snapshots[2].EntityID != zulu.Entity.ID {
		t.Fatalf("expected deterministic static actor ordering [AlphaForge AlphaForge ZuluStatue], got %+v", snapshots)
	}
	if snapshots[0].MapIndex != 1 || snapshots[1].MapIndex != 99 || snapshots[2].MapIndex != 42 {
		t.Fatalf("expected static actor snapshots to preserve effective map indices, got %+v", snapshots)
	}
}

func TestScopesStaticActorSnapshotsExposeCombatProfilePresentationMetadata(t *testing.T) {
	profile := "rank_probe"
	UnregisterStaticActorCombatProfileForTest(profile)
	defer UnregisterStaticActorCombatProfileForTest(profile)
	if ok := RegisterStaticActorCombatProfile(profile, StaticActorCombatProfileDefaults{
		MaxHP:                 12,
		AttackValue:           5,
		DefenseValue:          1,
		Level:                 7,
		Rank:                  3,
		RespawnDelay:          TrainingDummyBootstrapRespawnDelay,
		RetaliationPointDelta: -2,
	}); !ok {
		t.Fatal("expected registered rank probe profile")
	}

	topology := NewBootstrapTopology(1)
	registry := NewEntityRegistryWithTopology(topology)
	actor, ok := registry.RegisterStaticActor(StaticEntity{
		Entity:        Entity{Name: "Rank Probe"},
		Position:      NewPosition(42, 1700, 2800),
		RaceNum:       20300,
		CombatProfile: profile,
		SpawnGroupRef: "practice.rank_probe",
	})
	if !ok {
		t.Fatal("expected rank probe registration to succeed")
	}

	snapshots := NewScopes(topology, registry).StaticActorSnapshots()
	if len(snapshots) != 1 {
		t.Fatalf("expected one static actor snapshot, got %+v", snapshots)
	}
	if snapshots[0].EntityID != actor.Entity.ID || snapshots[0].CombatProfile != profile {
		t.Fatalf("unexpected static actor snapshot identity: %+v", snapshots[0])
	}
	if snapshots[0].CombatLevel != 7 || snapshots[0].CombatRank != 3 {
		t.Fatalf("expected combat presentation metadata level=7 rank=3, got level=%d rank=%d in %+v", snapshots[0].CombatLevel, snapshots[0].CombatRank, snapshots[0])
	}
	if snapshots[0].RetaliationPointDelta != -2 {
		t.Fatalf("expected combat retaliation point delta -2 in static actor snapshot, got %+v", snapshots[0])
	}
}

func TestAppendGroundItemsToMapOccupancySnapshotsPreservesGroundOnlyMapsAndOrder(t *testing.T) {
	topology := NewBootstrapTopology(1)
	snapshots := []MapOccupancySnapshot{
		{MapIndex: 42, CharacterCount: 1, Characters: []ConnectedCharacterSnapshot{{Name: "Peer", VID: 0x02040101}}},
	}
	ground := []GroundItemOccupancy{
		{VID: 30, Vnum: 27002, Count: 1, OwnerName: "Owner", MapIndex: 99, X: 900, Y: 1200, Z: 0},
		{VID: 10, Vnum: 27001, Count: 2, OwnerName: "Owner", MapIndex: 42, X: 1700, Y: 2800, Z: 0},
		{VID: 20, Vnum: 1, GoldAmount: 1200, OwnerName: "Owner", MapIndex: 0, X: 1100, Y: 2100, Z: 0},
	}

	snapshots = AppendGroundItemsToMapOccupancySnapshots(topology, snapshots, ground)
	if len(snapshots) != 3 {
		t.Fatalf("expected existing, bootstrap-only, and ground-only map snapshots, got %+v", snapshots)
	}
	if snapshots[0].MapIndex != 1 || snapshots[1].MapIndex != 42 || snapshots[2].MapIndex != 99 {
		t.Fatalf("expected deterministic map ordering [1 42 99], got %+v", snapshots)
	}
	if snapshots[0].GroundItemCount != 1 || len(snapshots[0].GroundItems) != 1 || snapshots[0].GroundItems[0].VID != 20 || snapshots[0].GroundItems[0].GoldAmount != 1200 {
		t.Fatalf("expected bootstrap effective-map gold ground snapshot, got %+v", snapshots[0])
	}
	if snapshots[1].CharacterCount != 1 || snapshots[1].GroundItemCount != 1 || snapshots[1].GroundItems[0].VID != 10 || snapshots[1].GroundItems[0].Count != 2 {
		t.Fatalf("expected existing map occupancy to retain character and append item ground snapshot, got %+v", snapshots[1])
	}
	if snapshots[2].CharacterCount != 0 || snapshots[2].GroundItemCount != 1 || snapshots[2].GroundItems[0].VID != 30 {
		t.Fatalf("expected ground-only map snapshot, got %+v", snapshots[2])
	}
}

func TestAppendGroundItemsToMapOccupancySnapshotsDoesNotMutateInputSnapshots(t *testing.T) {
	topology := NewBootstrapTopology(1)
	original := []MapOccupancySnapshot{
		{
			MapIndex:        42,
			CharacterCount:  1,
			Characters:      []ConnectedCharacterSnapshot{{Name: "Peer", VID: 0x02040101}},
			GroundItems:     []GroundItemSnapshot{{VID: 10, Vnum: 27001, Count: 1, MapIndex: 42}},
			GroundItemCount: 1,
		},
	}

	updated := AppendGroundItemsToMapOccupancySnapshots(topology, original, []GroundItemOccupancy{
		{VID: 20, Vnum: 27002, Count: 3, OwnerName: "Owner", MapIndex: 42, X: 1700, Y: 2800, Z: 0},
	})
	if len(updated) != 1 || updated[0].GroundItemCount != 2 {
		t.Fatalf("expected returned occupancy to include appended ground item, got %+v", updated)
	}
	updated[0].Characters[0].Name = "Mutated"
	updated[0].GroundItems[0].Count = 99
	if original[0].CharacterCount != 1 || len(original[0].Characters) != 1 || original[0].Characters[0].Name != "Peer" {
		t.Fatalf("expected input character snapshot to remain unchanged, got %+v", original[0])
	}
	if original[0].GroundItemCount != 1 || len(original[0].GroundItems) != 1 || original[0].GroundItems[0].VID != 10 || original[0].GroundItems[0].Count != 1 {
		t.Fatalf("expected input ground snapshot to remain unchanged, got %+v", original[0])
	}
}

func TestAppendGroundItemsToMapOccupancySnapshotsDoesNotAliasInputWhenNoGroundItems(t *testing.T) {
	topology := NewBootstrapTopology(1)
	original := []MapOccupancySnapshot{
		{
			MapIndex:       42,
			CharacterCount: 1,
			Characters:     []ConnectedCharacterSnapshot{{Name: "Peer", VID: 0x02040101}},
		},
	}

	updated := AppendGroundItemsToMapOccupancySnapshots(topology, original, nil)
	updated[0].Characters[0].Name = "Mutated"
	if original[0].Characters[0].Name != "Peer" {
		t.Fatalf("expected cloned no-ground occupancy snapshots, got original %+v", original[0])
	}
}

func TestAppendGroundItemsToMapOccupancySnapshotsDeepClonesStaticActorRewardDrops(t *testing.T) {
	topology := NewBootstrapTopology(1)
	original := []MapOccupancySnapshot{
		{
			MapIndex:         42,
			StaticActorCount: 1,
			StaticActors: []StaticActorSnapshot{{
				EntityID:         10,
				Name:             "RewardMob",
				MapIndex:         42,
				RaceNum:          20300,
				RewardDropVnums:  []uint32{27001, 27002},
				RewardExperience: 100,
			}},
		},
	}

	updated := AppendGroundItemsToMapOccupancySnapshots(topology, original, nil)
	updated[0].StaticActors[0].RewardDropVnums[0] = 11111
	if original[0].StaticActors[0].RewardDropVnums[0] != 27001 || original[0].StaticActors[0].RewardDropVnums[1] != 27002 {
		t.Fatalf("expected input static actor reward drops to remain cloned, got %+v", original[0].StaticActors[0].RewardDropVnums)
	}
}

func TestAppendGroundItemsToMapOccupancySnapshotsDeepClonesSpawnGroupRewardDrops(t *testing.T) {
	topology := NewBootstrapTopology(1)
	original := []MapOccupancySnapshot{
		{
			MapIndex:        42,
			SpawnGroupCount: 1,
			SpawnGroups: []StaticActorSnapshot{{
				EntityID:        7,
				Name:            "RewardMob",
				MapIndex:        42,
				RaceNum:         20350,
				SpawnGroupRef:   "practice.reward_mob",
				RewardDropVnums: []uint32{27001, 27002},
			}},
		},
	}

	updated := AppendGroundItemsToMapOccupancySnapshots(topology, original, nil)
	updated[0].SpawnGroups[0].RewardDropVnums[0] = 11111
	if original[0].SpawnGroups[0].RewardDropVnums[0] != 27001 || original[0].SpawnGroups[0].RewardDropVnums[1] != 27002 {
		t.Fatalf("expected original spawn-group reward drops to stay cloned, got %+v", original[0].SpawnGroups[0].RewardDropVnums)
	}
}

func TestVisibleGroundItemsUsesConfiguredVisibilityPolicyAndOrder(t *testing.T) {
	topology := NewBootstrapTopology(1).WithRadiusVisibilityPolicy(300, 100)
	subject := entityRegistryCharacter("Subject", 0x02040101, 42, 1000, 1000)
	ground := []GroundItemOccupancy{
		{VID: 30, Vnum: 27003, Count: 1, OwnerName: "Owner", MapIndex: 42, X: 5000, Y: 5000, Z: 0},
		{VID: 20, Vnum: 27002, Count: 1, OwnerName: "Owner", MapIndex: 99, X: 1000, Y: 1000, Z: 0},
		{VID: 10, Vnum: 27001, Count: 2, OwnerName: "Owner", MapIndex: 42, X: 1200, Y: 1100, Z: 0},
		{VID: 5, Vnum: 1, GoldAmount: 250, OwnerName: "Owner", MapIndex: 42, X: 900, Y: 950, Z: 0},
	}

	visible := VisibleGroundItems(topology, subject, ground)
	if len(visible) != 2 {
		t.Fatalf("expected 2 visible ground entries, got %+v", visible)
	}
	if visible[0].VID != 5 || visible[1].VID != 10 {
		t.Fatalf("expected deterministic visible ground ordering by VID [5 10], got %+v", visible)
	}
	if visible[0].GoldAmount != 250 || visible[1].Count != 2 {
		t.Fatalf("expected visible ground snapshots to preserve payload fields, got %+v", visible)
	}
}

func TestGroundItemVisibilityDiffUsesConfiguredVisibilityPolicyAndOrder(t *testing.T) {
	topology := NewBootstrapTopology(1).WithRadiusVisibilityPolicy(300, 100)
	current := entityRegistryCharacter("Subject", 0x02040101, 42, 1000, 1000)
	target := entityRegistryCharacter("Subject", 0x02040101, 42, 5000, 5000)
	ground := []GroundItemOccupancy{
		{VID: 30, Vnum: 27003, Count: 1, OwnerName: "Owner", MapIndex: 42, X: 5300, Y: 5000, Z: 0},
		{VID: 10, Vnum: 27001, Count: 2, OwnerName: "Owner", MapIndex: 42, X: 900, Y: 950, Z: 0},
		{VID: 20, Vnum: 1, GoldAmount: 250, OwnerName: "Owner", MapIndex: 42, X: 1200, Y: 1100, Z: 0},
		{VID: 40, Vnum: 27004, Count: 1, OwnerName: "Owner", MapIndex: 99, X: 5000, Y: 5000, Z: 0},
	}

	diff := RelocateGroundItemVisibilityDiff(topology, current, target, ground)
	if len(diff.CurrentVisibleItems) != 2 || diff.CurrentVisibleItems[0].VID != 10 || diff.CurrentVisibleItems[1].VID != 20 {
		t.Fatalf("expected current visible ground [10 20], got %+v", diff.CurrentVisibleItems)
	}
	if len(diff.TargetVisibleItems) != 1 || diff.TargetVisibleItems[0].VID != 30 {
		t.Fatalf("expected target visible ground [30], got %+v", diff.TargetVisibleItems)
	}
	if len(diff.RemovedVisibleItems) != 2 || diff.RemovedVisibleItems[0].VID != 10 || diff.RemovedVisibleItems[1].VID != 20 {
		t.Fatalf("expected removed visible ground [10 20], got %+v", diff.RemovedVisibleItems)
	}
	if len(diff.AddedVisibleItems) != 1 || diff.AddedVisibleItems[0].VID != 30 {
		t.Fatalf("expected added visible ground [30], got %+v", diff.AddedVisibleItems)
	}
}

func TestGroundItemVisibilityDiffClonesInputSlices(t *testing.T) {
	current := []GroundItemSnapshot{{VID: 20, Vnum: 27002, Count: 2}, {VID: 10, Vnum: 27001, Count: 1}}
	target := []GroundItemSnapshot{{VID: 30, Vnum: 27003, Count: 3}}
	originalCurrent := append([]GroundItemSnapshot(nil), current...)
	originalTarget := append([]GroundItemSnapshot(nil), target...)

	diff := BuildGroundItemVisibilityDiff(current, target)
	diff.CurrentVisibleItems[0].Count = 99
	diff.TargetVisibleItems[0].Count = 88
	diff.RemovedVisibleItems[0].Count = 77
	diff.AddedVisibleItems[0].Count = 66

	if !reflect.DeepEqual(current, originalCurrent) {
		t.Fatalf("ground visibility diff mutated current input: got %+v want %+v", current, originalCurrent)
	}
	if !reflect.DeepEqual(target, originalTarget) {
		t.Fatalf("ground visibility diff mutated target input: got %+v want %+v", target, originalTarget)
	}
}

func TestGroundItemVisibilityDiffPreservesUpdatedPayloadForSameVID(t *testing.T) {
	current := []GroundItemSnapshot{
		{VID: 10, Vnum: 27001, Count: 1, OwnerName: "Owner", MapIndex: 42, X: 1000, Y: 1000},
	}
	target := []GroundItemSnapshot{
		{VID: 10, Vnum: 27001, Count: 3, OwnerName: "Owner", MapIndex: 42, X: 1100, Y: 1200},
	}

	diff := BuildGroundItemVisibilityDiff(current, target)
	if len(diff.CurrentVisibleItems) != 1 || len(diff.TargetVisibleItems) != 1 {
		t.Fatalf("expected same ground VID to stay visible in current and target sets, got %+v", diff)
	}
	if len(diff.RemovedVisibleItems) != 0 || len(diff.AddedVisibleItems) != 0 {
		t.Fatalf("expected same visible ground VID not to be treated as removed/added, got %+v", diff)
	}
	if diff.TargetVisibleItems[0].Count != 3 || diff.TargetVisibleItems[0].X != 1100 || diff.TargetVisibleItems[0].Y != 1200 {
		t.Fatalf("expected target-visible ground payload to preserve updated snapshot, got %+v", diff.TargetVisibleItems[0])
	}
}

func TestScopesBuildRelocationPreviewPreservesStaticOnlyMapsAndCharacterCountDeltas(t *testing.T) {
	topology := NewBootstrapTopology(1)
	registry := NewEntityRegistryWithTopology(topology)
	peerOne := entityRegistryCharacter("PeerOne", 0x02040101, 1, 1100, 2100)
	peerOne.Empire = 2
	registry.RegisterPlayer(peerOne)
	current := entityRegistryCharacter("PeerTwo", 0x02040102, 1, 1300, 2300)
	current.Empire = 2
	registry.RegisterPlayer(current)
	peerThree := entityRegistryCharacter("PeerThree", 0x02040103, 42, 1700, 2800)
	peerThree.Empire = 2
	registry.RegisterPlayer(peerThree)
	blacksmith, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "Blacksmith"}, Position: NewPosition(1, 1500, 2500), RaceNum: 20016})
	if !ok {
		t.Fatal("expected bootstrap static actor registration to succeed")
	}
	guard, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "VillageGuard"}, Position: NewPosition(42, 1800, 2900), RaceNum: 20300})
	if !ok {
		t.Fatal("expected destination static actor registration to succeed")
	}
	merchant, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "Merchant"}, Position: NewPosition(99, 900, 1200), RaceNum: 9001})
	if !ok {
		t.Fatal("expected static-only actor registration to succeed")
	}

	target := current
	target.MapIndex = 42
	target.X = 1750
	target.Y = 2850

	preview := NewScopes(topology, registry).BuildRelocationPreview(current, target, false)
	if preview.Applied {
		t.Fatal("expected relocate preview helper to preserve applied=false")
	}
	if len(preview.CurrentVisibleStaticActors) != 1 || preview.CurrentVisibleStaticActors[0].EntityID != blacksmith.Entity.ID || preview.CurrentVisibleStaticActors[0].Name != "Blacksmith" {
		t.Fatalf("unexpected current visible static actors: %+v", preview.CurrentVisibleStaticActors)
	}
	if len(preview.TargetVisibleStaticActors) != 1 || preview.TargetVisibleStaticActors[0].EntityID != guard.Entity.ID || preview.TargetVisibleStaticActors[0].Name != "VillageGuard" {
		t.Fatalf("unexpected target visible static actors: %+v", preview.TargetVisibleStaticActors)
	}
	if len(preview.RemovedVisibleStaticActors) != 1 || preview.RemovedVisibleStaticActors[0].EntityID != blacksmith.Entity.ID || preview.RemovedVisibleStaticActors[0].Name != "Blacksmith" {
		t.Fatalf("unexpected removed visible static actors: %+v", preview.RemovedVisibleStaticActors)
	}
	if len(preview.AddedVisibleStaticActors) != 1 || preview.AddedVisibleStaticActors[0].EntityID != guard.Entity.ID || preview.AddedVisibleStaticActors[0].Name != "VillageGuard" {
		t.Fatalf("unexpected added visible static actors: %+v", preview.AddedVisibleStaticActors)
	}
	if len(preview.MapOccupancyChanges) != 2 {
		t.Fatalf("expected 2 occupancy deltas, got %+v", preview.MapOccupancyChanges)
	}
	if preview.MapOccupancyChanges[0] != (MapOccupancyChange{MapIndex: 1, BeforeCount: 2, AfterCount: 1}) {
		t.Fatalf("unexpected source occupancy delta: %+v", preview.MapOccupancyChanges[0])
	}
	if preview.MapOccupancyChanges[1] != (MapOccupancyChange{MapIndex: 42, BeforeCount: 1, AfterCount: 2}) {
		t.Fatalf("unexpected destination occupancy delta: %+v", preview.MapOccupancyChanges[1])
	}
	if len(preview.BeforeMapOccupancy) != 3 || len(preview.AfterMapOccupancy) != 3 {
		t.Fatalf("expected static-only maps to be preserved in before/after occupancy, before=%+v after=%+v", preview.BeforeMapOccupancy, preview.AfterMapOccupancy)
	}
	if preview.BeforeMapOccupancy[0].MapIndex != 1 || preview.BeforeMapOccupancy[0].StaticActorCount != 1 || preview.BeforeMapOccupancy[0].StaticActors[0].EntityID != blacksmith.Entity.ID {
		t.Fatalf("unexpected bootstrap before occupancy snapshot: %+v", preview.BeforeMapOccupancy[0])
	}
	if preview.BeforeMapOccupancy[1].MapIndex != 42 || preview.BeforeMapOccupancy[1].StaticActorCount != 1 || preview.BeforeMapOccupancy[1].StaticActors[0].EntityID != guard.Entity.ID {
		t.Fatalf("unexpected destination before occupancy snapshot: %+v", preview.BeforeMapOccupancy[1])
	}
	if preview.BeforeMapOccupancy[2].MapIndex != 99 || preview.BeforeMapOccupancy[2].CharacterCount != 0 || preview.BeforeMapOccupancy[2].StaticActorCount != 1 || preview.BeforeMapOccupancy[2].StaticActors[0].EntityID != merchant.Entity.ID {
		t.Fatalf("unexpected static-only before occupancy snapshot: %+v", preview.BeforeMapOccupancy[2])
	}
	if preview.AfterMapOccupancy[0].MapIndex != 1 || preview.AfterMapOccupancy[0].CharacterCount != 1 || len(preview.AfterMapOccupancy[0].Characters) != 1 || preview.AfterMapOccupancy[0].Characters[0].Name != "PeerOne" {
		t.Fatalf("unexpected bootstrap after occupancy snapshot: %+v", preview.AfterMapOccupancy[0])
	}
	if preview.AfterMapOccupancy[1].MapIndex != 42 || preview.AfterMapOccupancy[1].CharacterCount != 2 || len(preview.AfterMapOccupancy[1].Characters) != 2 || preview.AfterMapOccupancy[1].Characters[0].Name != "PeerThree" || preview.AfterMapOccupancy[1].Characters[1].Name != "PeerTwo" {
		t.Fatalf("unexpected destination after occupancy snapshot: %+v", preview.AfterMapOccupancy[1])
	}
	if preview.AfterMapOccupancy[2].MapIndex != 99 || preview.AfterMapOccupancy[2].CharacterCount != 0 || preview.AfterMapOccupancy[2].StaticActorCount != 1 || preview.AfterMapOccupancy[2].StaticActors[0].EntityID != merchant.Entity.ID {
		t.Fatalf("unexpected static-only after occupancy snapshot: %+v", preview.AfterMapOccupancy[2])
	}
}

func TestScopesBuildRelocationPreviewExposesSpawnGroupVisibilityDeltas(t *testing.T) {
	topology := NewBootstrapTopology(1)
	registry := NewEntityRegistryWithTopology(topology)
	current := entityRegistryCharacter("PeerTwo", 0x02040102, 1, 1300, 2300)
	registry.RegisterPlayer(current)

	if _, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "SourceBlacksmith"}, Position: NewPosition(1, 1350, 2350), RaceNum: 20301}); !ok {
		t.Fatal("expected source plain static actor registration to succeed")
	}
	sourceSpawn, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "SourcePracticeMob"}, Position: NewPosition(1, 1400, 2400), RaceNum: 20350, CombatProfile: StaticActorCombatProfilePracticeMob, SpawnGroupRef: "practice.source_mob"})
	if !ok {
		t.Fatal("expected source spawn-group actor registration to succeed")
	}
	if _, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "DestinationGuard"}, Position: NewPosition(42, 1750, 2850), RaceNum: 20300}); !ok {
		t.Fatal("expected destination plain static actor registration to succeed")
	}
	destinationSpawn, ok := registry.RegisterStaticActor(StaticEntity{Entity: Entity{Name: "DestinationPracticeMob"}, Position: NewPosition(42, 1800, 2900), RaceNum: 20351, CombatProfile: StaticActorCombatProfilePracticeMob, SpawnGroupRef: "practice.destination_mob"})
	if !ok {
		t.Fatal("expected destination spawn-group actor registration to succeed")
	}

	target := current
	target.MapIndex = 42
	target.X = 1750
	target.Y = 2850

	preview := NewScopes(topology, registry).BuildRelocationPreview(current, target, false)
	if len(preview.CurrentVisibleStaticActors) != 2 || len(preview.TargetVisibleStaticActors) != 2 {
		t.Fatalf("expected full static actor visibility sets to keep plain and spawn actors, got current=%+v target=%+v", preview.CurrentVisibleStaticActors, preview.TargetVisibleStaticActors)
	}
	if len(preview.CurrentVisibleSpawnGroups) != 1 || preview.CurrentVisibleSpawnGroups[0].EntityID != sourceSpawn.Entity.ID || preview.CurrentVisibleSpawnGroups[0].SpawnGroupRef != "practice.source_mob" {
		t.Fatalf("unexpected current visible spawn groups: %+v", preview.CurrentVisibleSpawnGroups)
	}
	if len(preview.TargetVisibleSpawnGroups) != 1 || preview.TargetVisibleSpawnGroups[0].EntityID != destinationSpawn.Entity.ID || preview.TargetVisibleSpawnGroups[0].SpawnGroupRef != "practice.destination_mob" {
		t.Fatalf("unexpected target visible spawn groups: %+v", preview.TargetVisibleSpawnGroups)
	}
	if len(preview.RemovedVisibleSpawnGroups) != 1 || preview.RemovedVisibleSpawnGroups[0].EntityID != sourceSpawn.Entity.ID || preview.RemovedVisibleSpawnGroups[0].SpawnGroupRef != "practice.source_mob" {
		t.Fatalf("unexpected removed visible spawn groups: %+v", preview.RemovedVisibleSpawnGroups)
	}
	if len(preview.AddedVisibleSpawnGroups) != 1 || preview.AddedVisibleSpawnGroups[0].EntityID != destinationSpawn.Entity.ID || preview.AddedVisibleSpawnGroups[0].SpawnGroupRef != "practice.destination_mob" {
		t.Fatalf("unexpected added visible spawn groups: %+v", preview.AddedVisibleSpawnGroups)
	}
}

func TestScopesBuildRelocationPreviewUsesAppliedFlag(t *testing.T) {
	topology := NewBootstrapTopology(1)
	registry := NewEntityRegistryWithTopology(topology)
	current := entityRegistryCharacter("PeerTwo", 0x02040102, 1, 1300, 2300)
	registry.RegisterPlayer(current)
	target := current
	target.MapIndex = 42
	target.X = 1750
	target.Y = 2850

	preview := NewScopes(topology, registry).BuildRelocationPreview(current, target, true)
	if !preview.Applied {
		t.Fatal("expected relocate preview helper to preserve applied=true")
	}
}

func TestScopesBuildRelocationPreviewWithGroundItemsIncludesVisibleGroundDeltasAndOccupancy(t *testing.T) {
	topology := NewBootstrapTopology(1).WithRadiusVisibilityPolicy(300, 100)
	registry := NewEntityRegistryWithTopology(topology)
	current := entityRegistryCharacter("PeerTwo", 0x02040102, 42, 1000, 1000)
	registry.RegisterPlayer(current)
	target := current
	target.X = 5000
	target.Y = 5000
	groundItems := []GroundItemOccupancy{
		{VID: 30, Vnum: 27003, Count: 1, OwnerName: "Owner", MapIndex: 42, X: 5300, Y: 5000, Z: 0},
		{VID: 10, Vnum: 27001, Count: 2, OwnerName: "Owner", MapIndex: 42, X: 900, Y: 950, Z: 0},
		{VID: 20, Vnum: 1, GoldAmount: 250, OwnerName: "Owner", MapIndex: 42, X: 1200, Y: 1100, Z: 0},
	}

	preview := NewScopes(topology, registry).BuildRelocationPreviewWithGroundItems(current, target, false, groundItems)
	if len(preview.CurrentVisibleGroundItems) != 2 || preview.CurrentVisibleGroundItems[0].VID != 10 || preview.CurrentVisibleGroundItems[1].VID != 20 {
		t.Fatalf("expected current visible ground [10 20], got %+v", preview.CurrentVisibleGroundItems)
	}
	if len(preview.TargetVisibleGroundItems) != 1 || preview.TargetVisibleGroundItems[0].VID != 30 {
		t.Fatalf("expected target visible ground [30], got %+v", preview.TargetVisibleGroundItems)
	}
	if len(preview.RemovedVisibleGroundItems) != 2 || preview.RemovedVisibleGroundItems[0].VID != 10 || preview.RemovedVisibleGroundItems[1].VID != 20 {
		t.Fatalf("expected removed visible ground [10 20], got %+v", preview.RemovedVisibleGroundItems)
	}
	if len(preview.AddedVisibleGroundItems) != 1 || preview.AddedVisibleGroundItems[0].VID != 30 {
		t.Fatalf("expected added visible ground [30], got %+v", preview.AddedVisibleGroundItems)
	}
	if len(preview.BeforeMapOccupancy) != 1 || preview.BeforeMapOccupancy[0].GroundItemCount != 3 {
		t.Fatalf("expected before occupancy to include all ground items, got %+v", preview.BeforeMapOccupancy)
	}
	if len(preview.AfterMapOccupancy) != 1 || preview.AfterMapOccupancy[0].GroundItemCount != 3 {
		t.Fatalf("expected after occupancy to preserve all ground items, got %+v", preview.AfterMapOccupancy)
	}
}
