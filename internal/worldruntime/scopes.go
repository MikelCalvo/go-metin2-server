package worldruntime

import (
	"sort"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
)

const bootstrapPlayerPointValueIndex = 1

type VisibilitySnapshot struct {
	Subject      PlayerEntity
	VisiblePeers []PlayerEntity
}

type StaticActorVisibilityDiff struct {
	CurrentVisibleActors []StaticEntity
	TargetVisibleActors  []StaticEntity
	RemovedVisibleActors []StaticEntity
	AddedVisibleActors   []StaticEntity
}

type StaticActorTargetDiff struct {
	CurrentVisibleTargets  []PlayerEntity
	TargetVisibleTargets   []PlayerEntity
	RetainedVisibleTargets []PlayerEntity
	RemovedVisibleTargets  []PlayerEntity
	AddedVisibleTargets    []PlayerEntity
}

type GroundItemVisibilityDiff struct {
	CurrentVisibleItems []GroundItemSnapshot
	TargetVisibleItems  []GroundItemSnapshot
	RemovedVisibleItems []GroundItemSnapshot
	AddedVisibleItems   []GroundItemSnapshot
}

type ConnectedCharacterSnapshot struct {
	Name     string `json:"name"`
	VID      uint32 `json:"vid"`
	MapIndex uint32 `json:"map_index"`
	X        int32  `json:"x"`
	Y        int32  `json:"y"`
	Empire   uint8  `json:"empire"`
	GuildID  uint32 `json:"guild_id"`
	Dead     bool   `json:"dead,omitempty"`
}

type CharacterVisibilitySnapshot struct {
	ConnectedCharacterSnapshot
	VisiblePeers        []ConnectedCharacterSnapshot `json:"visible_peers"`
	VisibleStaticActors []StaticActorSnapshot        `json:"visible_static_actors"`
	VisibleSpawnGroups  []StaticActorSnapshot        `json:"visible_spawn_groups"`
	VisibleGroundItems  []GroundItemSnapshot         `json:"visible_ground_items,omitempty"`
}

type CharacterInteractionVisibilitySnapshot struct {
	ConnectedCharacterSnapshot
	VisibleInteractableStaticActors []StaticActorSnapshot `json:"visible_interactable_static_actors"`
}

type StaticActorSnapshot struct {
	EntityID              uint64              `json:"entity_id"`
	Name                  string              `json:"name"`
	MapIndex              uint32              `json:"map_index"`
	X                     int32               `json:"x"`
	Y                     int32               `json:"y"`
	RaceNum               uint32              `json:"race_num"`
	SpawnHome             *PositionSnapshot   `json:"spawn_home,omitempty"`
	SpawnLeash            *SpawnLeashSnapshot `json:"spawn_leash,omitempty"`
	Dead                  bool                `json:"dead,omitempty"`
	CombatProfile         string              `json:"combat_profile,omitempty"`
	CombatHPPercent       uint8               `json:"combat_hp_percent,omitempty"`
	CombatMaxHP           uint8               `json:"combat_max_hp,omitempty"`
	CombatNormalDamage    uint8               `json:"combat_normal_damage,omitempty"`
	CombatAttackValue     uint16              `json:"combat_attack_value,omitempty"`
	CombatDefenseValue    uint16              `json:"combat_defense_value"`
	CombatLevel           uint16              `json:"combat_level,omitempty"`
	CombatRank            uint8               `json:"combat_rank,omitempty"`
	RetaliationPointDelta int32               `json:"retaliation_point_delta,omitempty"`
	InteractionKind       string              `json:"interaction_kind,omitempty"`
	InteractionRef        string              `json:"interaction_ref,omitempty"`
	SpawnGroupRef         string              `json:"spawn_group_ref,omitempty"`
	RewardExperience      uint64              `json:"reward_experience,omitempty"`
	RewardGold            uint64              `json:"reward_gold,omitempty"`
	RewardDropVnums       []uint32            `json:"reward_drop_vnums,omitempty"`
	RewardQuestRef        string              `json:"reward_quest_ref,omitempty"`
	RewardQuestFlag       string              `json:"reward_quest_flag,omitempty"`
	RewardQuestFrom       uint32              `json:"reward_quest_from,omitempty"`
	RewardQuestTo         uint32              `json:"reward_quest_to,omitempty"`
	RewardQuestText       string              `json:"reward_quest_text,omitempty"`
	RequireQuestRef       string              `json:"require_quest_ref,omitempty"`
	RequireQuestFlag      string              `json:"require_quest_flag,omitempty"`
	RequireQuestFrom      uint32              `json:"require_quest_from,omitempty"`
}

type GroundItemSnapshot struct {
	VID                uint32     `json:"vid"`
	Vnum               uint32     `json:"vnum"`
	Count              uint16     `json:"count,omitempty"`
	OwnerName          string     `json:"owner_name,omitempty"`
	OwnerLogin         string     `json:"owner_login,omitempty"`
	OwnerCharacterID   uint32     `json:"owner_character_id,omitempty"`
	OwnerVID           uint32     `json:"owner_vid,omitempty"`
	GoldAmount         uint32     `json:"gold_amount,omitempty"`
	HasSockets         bool       `json:"has_sockets,omitempty"`
	Socket0            int32      `json:"socket0,omitempty"`
	Socket1            int32      `json:"socket1,omitempty"`
	Socket2            int32      `json:"socket2,omitempty"`
	HasAttributes      bool       `json:"has_attributes,omitempty"`
	Attr0Type          uint8      `json:"attr0_type,omitempty"`
	Attr0Value         int16      `json:"attr0_value,omitempty"`
	Attr1Type          uint8      `json:"attr1_type,omitempty"`
	Attr1Value         int16      `json:"attr1_value,omitempty"`
	Attr2Type          uint8      `json:"attr2_type,omitempty"`
	Attr2Value         int16      `json:"attr2_value,omitempty"`
	Attr3Type          uint8      `json:"attr3_type,omitempty"`
	Attr3Value         int16      `json:"attr3_value,omitempty"`
	Attr4Type          uint8      `json:"attr4_type,omitempty"`
	Attr4Value         int16      `json:"attr4_value,omitempty"`
	Attr5Type          uint8      `json:"attr5_type,omitempty"`
	Attr5Value         int16      `json:"attr5_value,omitempty"`
	Attr6Type          uint8      `json:"attr6_type,omitempty"`
	Attr6Value         int16      `json:"attr6_value,omitempty"`
	PickupRange        int64      `json:"pickup_range,omitempty"`
	OwnershipExclusive bool       `json:"ownership_exclusive,omitempty"`
	OwnershipExpiresAt *time.Time `json:"ownership_expires_at,omitempty"`
	DespawnAt          *time.Time `json:"despawn_at,omitempty"`
	MapIndex           uint32     `json:"map_index"`
	X                  int32      `json:"x"`
	Y                  int32      `json:"y"`
	Z                  int32      `json:"z"`
}

type GroundItemOccupancy = GroundItemSnapshot

type MapOccupancySnapshot struct {
	MapIndex         uint32                       `json:"map_index"`
	CharacterCount   int                          `json:"character_count"`
	Characters       []ConnectedCharacterSnapshot `json:"characters"`
	StaticActorCount int                          `json:"static_actor_count"`
	StaticActors     []StaticActorSnapshot        `json:"static_actors"`
	SpawnGroupCount  int                          `json:"spawn_group_count"`
	SpawnGroups      []StaticActorSnapshot        `json:"spawn_groups"`
	GroundItemCount  int                          `json:"ground_item_count"`
	GroundItems      []GroundItemSnapshot         `json:"ground_items"`
}

type MapOccupancyChange struct {
	MapIndex    uint32 `json:"map_index"`
	BeforeCount int    `json:"before_count"`
	AfterCount  int    `json:"after_count"`
}

type RelocationPreview struct {
	Applied                    bool                         `json:"applied"`
	Character                  ConnectedCharacterSnapshot   `json:"character"`
	Target                     ConnectedCharacterSnapshot   `json:"target"`
	CurrentVisiblePeers        []ConnectedCharacterSnapshot `json:"current_visible_peers"`
	TargetVisiblePeers         []ConnectedCharacterSnapshot `json:"target_visible_peers"`
	RemovedVisiblePeers        []ConnectedCharacterSnapshot `json:"removed_visible_peers"`
	AddedVisiblePeers          []ConnectedCharacterSnapshot `json:"added_visible_peers"`
	CurrentVisibleStaticActors []StaticActorSnapshot        `json:"current_visible_static_actors"`
	TargetVisibleStaticActors  []StaticActorSnapshot        `json:"target_visible_static_actors"`
	RemovedVisibleStaticActors []StaticActorSnapshot        `json:"removed_visible_static_actors"`
	AddedVisibleStaticActors   []StaticActorSnapshot        `json:"added_visible_static_actors"`
	CurrentVisibleSpawnGroups  []StaticActorSnapshot        `json:"current_visible_spawn_groups"`
	TargetVisibleSpawnGroups   []StaticActorSnapshot        `json:"target_visible_spawn_groups"`
	RemovedVisibleSpawnGroups  []StaticActorSnapshot        `json:"removed_visible_spawn_groups"`
	AddedVisibleSpawnGroups    []StaticActorSnapshot        `json:"added_visible_spawn_groups"`
	CurrentVisibleGroundItems  []GroundItemSnapshot         `json:"current_visible_ground_items,omitempty"`
	TargetVisibleGroundItems   []GroundItemSnapshot         `json:"target_visible_ground_items,omitempty"`
	RemovedVisibleGroundItems  []GroundItemSnapshot         `json:"removed_visible_ground_items,omitempty"`
	AddedVisibleGroundItems    []GroundItemSnapshot         `json:"added_visible_ground_items,omitempty"`
	MapOccupancyChanges        []MapOccupancyChange         `json:"map_occupancy_changes"`
	BeforeMapOccupancy         []MapOccupancySnapshot       `json:"before_map_occupancy"`
	AfterMapOccupancy          []MapOccupancySnapshot       `json:"after_map_occupancy"`
}

type Scopes struct {
	Topology BootstrapTopology
	Entities *EntityRegistry
}

func NewScopes(topology BootstrapTopology, entities *EntityRegistry) Scopes {
	return Scopes{Topology: topology, Entities: entities}
}

func (s Scopes) VisibleTargets(originID uint64, origin loginticket.Character) []PlayerEntity {
	return s.filterTargets(originID, origin, s.Topology.SharesVisibleWorld)
}

func (s Scopes) LocalTalkTargets(originID uint64, origin loginticket.Character) []PlayerEntity {
	return s.filterTargets(originID, origin, s.Topology.SharesTalkingChatScope)
}

func (s Scopes) ShoutTargets(originID uint64, origin loginticket.Character) []PlayerEntity {
	return s.filterTargets(originID, origin, s.Topology.SharesShoutScope)
}

func (s Scopes) PartyTargets(originID uint64) []PlayerEntity {
	return s.filterTargets(originID, loginticket.Character{}, func(loginticket.Character, loginticket.Character) bool {
		return true
	})
}

func (s Scopes) GuildTargets(originID uint64, origin loginticket.Character) []PlayerEntity {
	return s.filterTargets(originID, origin, s.Topology.SharesGuildChatScope)
}

func (s Scopes) PlayerByExactName(name string) (PlayerEntity, bool) {
	if s.Entities == nil || name == "" {
		return PlayerEntity{}, false
	}
	return s.Entities.PlayerByName(name)
}

func (s Scopes) ConnectedTargets() []PlayerEntity {
	return s.filterTargets(0, loginticket.Character{}, func(loginticket.Character, loginticket.Character) bool {
		return true
	})
}

func (s Scopes) EnterVisibilityDiff(subject loginticket.Character) VisibilityDiff {
	return BuildVisibilityDiff(nil, s.visiblePeers(subject))
}

func (s Scopes) LeaveVisibilityDiff(subject loginticket.Character) VisibilityDiff {
	return BuildVisibilityDiff(s.visiblePeers(subject), nil)
}

func (s Scopes) RelocateVisibilityDiff(current, target loginticket.Character) VisibilityDiff {
	currentCharacters, targetCharacters := s.relocatedCharacters(current, target)
	return BuildVisibilityDiff(
		VisiblePeers(s.Topology, current, currentCharacters, current.VID),
		VisiblePeers(s.Topology, target, targetCharacters, target.VID),
	)
}

func (s Scopes) ConnectedCharacterSnapshots() []ConnectedCharacterSnapshot {
	targets := s.ConnectedTargets()
	snapshots := make([]ConnectedCharacterSnapshot, 0, len(targets))
	for _, target := range targets {
		snapshots = append(snapshots, ConnectedCharacterSnapshotFor(s.Topology, target.Character))
	}
	sortConnectedCharacterSnapshots(snapshots)
	return snapshots
}

func (s Scopes) ConnectedCharacterSnapshotByExactName(name string) (ConnectedCharacterSnapshot, bool) {
	player, ok := s.PlayerByExactName(name)
	if !ok {
		return ConnectedCharacterSnapshot{}, false
	}
	return ConnectedCharacterSnapshotFor(s.Topology, player.Character), true
}

func (s Scopes) VisibilitySnapshots() []VisibilitySnapshot {
	if s.Entities == nil {
		return nil
	}
	targets := s.ConnectedTargets()
	snapshots := make([]VisibilitySnapshot, 0, len(targets))
	for _, subject := range targets {
		snapshots = append(snapshots, VisibilitySnapshot{
			Subject:      subject,
			VisiblePeers: s.VisibleTargets(subject.Entity.ID, subject.Character),
		})
	}
	sortVisibilitySnapshots(snapshots)
	return snapshots
}

func (s Scopes) CharacterVisibilitySnapshots() []CharacterVisibilitySnapshot {
	return s.CharacterVisibilitySnapshotsWithGroundItems(nil)
}

func (s Scopes) CharacterVisibilitySnapshotsWithGroundItems(groundItems []GroundItemOccupancy) []CharacterVisibilitySnapshot {
	visibility := s.VisibilitySnapshots()
	snapshots := make([]CharacterVisibilitySnapshot, 0, len(visibility))
	for _, entry := range visibility {
		snapshots = append(snapshots, CharacterVisibilitySnapshot{
			ConnectedCharacterSnapshot: ConnectedCharacterSnapshotFor(s.Topology, entry.Subject.Character),
			VisiblePeers:               connectedCharacterSnapshots(s.Topology, playerEntitiesToCharacters(entry.VisiblePeers)),
			VisibleStaticActors:        staticActorSnapshots(s.Topology, s.VisibleStaticActors(entry.Subject.Character)),
			VisibleSpawnGroups:         staticActorSnapshots(s.Topology, s.VisibleSpawnGroups(entry.Subject.Character)),
			VisibleGroundItems:         VisibleGroundItems(s.Topology, entry.Subject.Character, groundItems),
		})
	}
	sortCharacterVisibilitySnapshots(snapshots)
	return snapshots
}

func (s Scopes) CharacterInteractionVisibilitySnapshots() []CharacterInteractionVisibilitySnapshot {
	if s.Entities == nil {
		return nil
	}
	targets := s.ConnectedTargets()
	snapshots := make([]CharacterInteractionVisibilitySnapshot, 0, len(targets))
	for _, subject := range targets {
		snapshots = append(snapshots, CharacterInteractionVisibilitySnapshot{
			ConnectedCharacterSnapshot:      ConnectedCharacterSnapshotFor(s.Topology, subject.Character),
			VisibleInteractableStaticActors: staticActorSnapshots(s.Topology, s.VisibleInteractableStaticActors(subject.Character)),
		})
	}
	sortCharacterInteractionVisibilitySnapshots(snapshots)
	return snapshots
}

func (s Scopes) StaticActorSnapshots() []StaticActorSnapshot {
	if s.Entities == nil {
		return nil
	}
	return staticActorSnapshots(s.Topology, s.Entities.AllStaticActors())
}

func (s Scopes) SpawnGroupSnapshots() []StaticActorSnapshot {
	if s.Entities == nil {
		return nil
	}
	actors := s.Entities.AllStaticActors()
	spawnActors := make([]StaticEntity, 0, len(actors))
	for _, actor := range actors {
		if actor.SpawnGroupRef == "" {
			continue
		}
		spawnActors = append(spawnActors, actor)
	}
	return staticActorSnapshots(s.Topology, spawnActors)
}

func (s Scopes) SpawnGroupSnapshotsForMap(mapIndex uint32) []StaticActorSnapshot {
	if s.Entities == nil {
		return nil
	}
	return spawnGroupSnapshots(s.Topology, s.Entities.StaticActors(mapIndex))
}

func (s Scopes) SpawnGroupSnapshotByRef(ref string) (StaticActorSnapshot, bool) {
	if s.Entities == nil || !ValidStaticActorSpawnGroupRef(ref) || ref == "" {
		return StaticActorSnapshot{}, false
	}
	var matched StaticActorSnapshot
	found := false
	for _, actor := range s.Entities.AllStaticActors() {
		if actor.SpawnGroupRef != ref {
			continue
		}
		if found {
			return StaticActorSnapshot{}, false
		}
		matched = staticActorSnapshot(s.Topology, actor)
		found = true
	}
	return matched, found
}

func (s Scopes) VisibleStaticActors(subject loginticket.Character) []StaticEntity {
	if s.Entities == nil {
		return nil
	}
	actors := s.Entities.AllStaticActors()
	visible := make([]StaticEntity, 0, len(actors))
	for _, actor := range actors {
		if !s.Topology.SharesVisibleWorld(subject, staticActorVisibilityCharacter(actor)) {
			continue
		}
		visible = append(visible, actor)
	}
	sortStaticEntities(visible)
	return visible
}

func (s Scopes) VisibleSpawnGroups(subject loginticket.Character) []StaticEntity {
	visible := s.VisibleStaticActors(subject)
	spawnActors := make([]StaticEntity, 0, len(visible))
	for _, actor := range visible {
		if actor.SpawnGroupRef == "" {
			continue
		}
		spawnActors = append(spawnActors, actor)
	}
	sortStaticEntities(spawnActors)
	return spawnActors
}

func (s Scopes) StaticActorsForMap(mapIndex uint32) ([]StaticActorSnapshot, bool) {
	if s.Entities == nil || mapIndex == 0 {
		return nil, false
	}
	for _, snapshot := range s.MapOccupancySnapshots() {
		if snapshot.MapIndex == mapIndex {
			return snapshot.StaticActors, true
		}
	}
	return nil, false
}

func (s Scopes) SpawnGroupsForMap(mapIndex uint32) ([]StaticActorSnapshot, bool) {
	if s.Entities == nil || mapIndex == 0 {
		return nil, false
	}
	for _, snapshot := range s.MapOccupancySnapshots() {
		if snapshot.MapIndex == mapIndex {
			return snapshot.SpawnGroups, true
		}
	}
	return nil, false
}

func (s Scopes) VisibleInteractableStaticActors(subject loginticket.Character) []StaticEntity {
	visible := s.VisibleStaticActors(subject)
	interactable := make([]StaticEntity, 0, len(visible))
	for _, actor := range visible {
		if actor.InteractionKind == "" || actor.InteractionRef == "" {
			continue
		}
		interactable = append(interactable, actor)
	}
	sortStaticEntities(interactable)
	return interactable
}

func (s Scopes) VisibleStaticActorByVID(subject loginticket.Character, vid uint32) (StaticEntity, bool) {
	if s.Entities == nil || vid == 0 {
		return StaticEntity{}, false
	}
	actor, ok := s.Entities.StaticActorByVID(vid)
	if !ok || !s.Topology.SharesVisibleWorld(subject, staticActorVisibilityCharacter(actor)) {
		return StaticEntity{}, false
	}
	return actor, true
}

func (s Scopes) VisibleStaticActorByVIDWithinInteractionRange(subject loginticket.Character, vid uint32, maxDistance int32) (StaticEntity, bool) {
	actor, ok := s.VisibleStaticActorByVID(subject, vid)
	if !ok || !StaticActorWithinInteractionRange(subject, actor, maxDistance) {
		return StaticEntity{}, false
	}
	return actor, true
}

func StaticActorWithinInteractionRange(subject loginticket.Character, actor StaticEntity, maxDistance int32) bool {
	if maxDistance <= 0 || effectiveMapIndex(subject.MapIndex) != effectiveMapIndex(actor.Position.MapIndex) {
		return false
	}
	dx := int64(subject.X) - int64(actor.Position.X)
	dy := int64(subject.Y) - int64(actor.Position.Y)
	radius := int64(maxDistance)
	// Reject each axis first: differences can span the whole uint32 range.
	// Afterwards both squares and their sum fit in int64 for an int32 radius.
	if dx < -radius || dx > radius || dy < -radius || dy > radius {
		return false
	}
	return dx*dx+dy*dy <= radius*radius
}

func effectiveMapIndex(mapIndex uint32) uint32 {
	if mapIndex == 0 {
		return bootstrapMapIndex
	}
	return mapIndex
}

func (s Scopes) VisibleTargetsForStaticActor(actor StaticEntity) []PlayerEntity {
	return s.filterTargets(0, staticActorVisibilityCharacter(actor), s.Topology.SharesVisibleWorld)
}

func (s Scopes) RelocateStaticActorTargetDiff(current, target StaticEntity) StaticActorTargetDiff {
	return buildStaticActorTargetDiff(s.VisibleTargetsForStaticActor(current), s.VisibleTargetsForStaticActor(target))
}

func (s Scopes) RelocateStaticActorVisibilityDiff(current, target loginticket.Character) StaticActorVisibilityDiff {
	return buildStaticActorVisibilityDiff(s.VisibleStaticActors(current), s.VisibleStaticActors(target))
}

func (s Scopes) RelocateGroundItemVisibilityDiff(current, target loginticket.Character, groundItems []GroundItemOccupancy) GroundItemVisibilityDiff {
	return RelocateGroundItemVisibilityDiff(s.Topology, current, target, groundItems)
}

func (s Scopes) MapOccupancySnapshots() []MapOccupancySnapshot {
	if s.Entities == nil {
		return nil
	}
	return buildMapOccupancySnapshots(s.Topology, s.Entities.MapOccupancy())
}

func (s Scopes) BuildRelocationPreview(current, target loginticket.Character, applied bool) RelocationPreview {
	return s.BuildRelocationPreviewWithGroundItems(current, target, applied, nil)
}

func (s Scopes) BuildRelocationPreviewWithGroundItems(current, target loginticket.Character, applied bool, groundItems []GroundItemOccupancy) RelocationPreview {
	if s.Entities == nil {
		return RelocationPreview{Applied: applied, Character: ConnectedCharacterSnapshotFor(s.Topology, current), Target: ConnectedCharacterSnapshotFor(s.Topology, target)}
	}
	visibilityDiff := s.RelocateVisibilityDiff(current, target)
	staticActorVisibilityDiff := s.RelocateStaticActorVisibilityDiff(current, target)
	groundItemVisibilityDiff := s.RelocateGroundItemVisibilityDiff(current, target, groundItems)
	beforeOccupancy := s.MapOccupancySnapshots()
	beforeOccupancy = AppendGroundItemsToMapOccupancySnapshots(s.Topology, beforeOccupancy, groundItems)
	afterOccupancy := relocateMapOccupancySnapshots(beforeOccupancy, s.Topology, current, target)
	return RelocationPreview{
		Applied:                    applied,
		Character:                  ConnectedCharacterSnapshotFor(s.Topology, current),
		Target:                     ConnectedCharacterSnapshotFor(s.Topology, target),
		CurrentVisiblePeers:        connectedCharacterSnapshots(s.Topology, visibilityDiff.CurrentVisiblePeers),
		TargetVisiblePeers:         connectedCharacterSnapshots(s.Topology, visibilityDiff.TargetVisiblePeers),
		RemovedVisiblePeers:        connectedCharacterSnapshots(s.Topology, visibilityDiff.RemovedVisiblePeers),
		AddedVisiblePeers:          connectedCharacterSnapshots(s.Topology, visibilityDiff.AddedVisiblePeers),
		CurrentVisibleStaticActors: staticActorSnapshots(s.Topology, staticActorVisibilityDiff.CurrentVisibleActors),
		TargetVisibleStaticActors:  staticActorSnapshots(s.Topology, staticActorVisibilityDiff.TargetVisibleActors),
		RemovedVisibleStaticActors: staticActorSnapshots(s.Topology, staticActorVisibilityDiff.RemovedVisibleActors),
		AddedVisibleStaticActors:   staticActorSnapshots(s.Topology, staticActorVisibilityDiff.AddedVisibleActors),
		CurrentVisibleSpawnGroups:  spawnGroupSnapshots(s.Topology, staticActorVisibilityDiff.CurrentVisibleActors),
		TargetVisibleSpawnGroups:   spawnGroupSnapshots(s.Topology, staticActorVisibilityDiff.TargetVisibleActors),
		RemovedVisibleSpawnGroups:  spawnGroupSnapshots(s.Topology, staticActorVisibilityDiff.RemovedVisibleActors),
		AddedVisibleSpawnGroups:    spawnGroupSnapshots(s.Topology, staticActorVisibilityDiff.AddedVisibleActors),
		CurrentVisibleGroundItems:  groundItemVisibilityDiff.CurrentVisibleItems,
		TargetVisibleGroundItems:   groundItemVisibilityDiff.TargetVisibleItems,
		RemovedVisibleGroundItems:  groundItemVisibilityDiff.RemovedVisibleItems,
		AddedVisibleGroundItems:    groundItemVisibilityDiff.AddedVisibleItems,
		MapOccupancyChanges:        buildMapOccupancyChanges(beforeOccupancy, afterOccupancy),
		BeforeMapOccupancy:         beforeOccupancy,
		AfterMapOccupancy:          afterOccupancy,
	}
}

func (s Scopes) visiblePeers(subject loginticket.Character) []loginticket.Character {
	if s.Entities == nil {
		return nil
	}
	return VisiblePeers(s.Topology, subject, s.Entities.PlayerCharacters(), subject.VID)
}

func (s Scopes) relocatedCharacters(current, target loginticket.Character) ([]loginticket.Character, []loginticket.Character) {
	if s.Entities == nil {
		return nil, nil
	}
	currentCharacters := s.Entities.PlayerCharacters()
	targetCharacters := append([]loginticket.Character(nil), currentCharacters...)
	for i := range targetCharacters {
		if targetCharacters[i].VID != current.VID {
			continue
		}
		targetCharacters[i] = target
		break
	}
	return currentCharacters, targetCharacters
}

func (s Scopes) filterTargets(originID uint64, origin loginticket.Character, predicate func(loginticket.Character, loginticket.Character) bool) []PlayerEntity {
	if s.Entities == nil {
		return nil
	}
	characters := s.Entities.PlayerCharacters()
	targets := make([]PlayerEntity, 0, len(characters))
	for _, peerCharacter := range characters {
		peerEntity, ok := s.Entities.PlayerByVID(peerCharacter.VID)
		if !ok || (originID != 0 && peerEntity.Entity.ID == originID) || !predicate(origin, peerCharacter) {
			continue
		}
		targets = append(targets, peerEntity)
	}
	return targets
}

func ConnectedCharacterSnapshotFor(topology BootstrapTopology, character loginticket.Character) ConnectedCharacterSnapshot {
	return ConnectedCharacterSnapshot{
		Name:     character.Name,
		VID:      character.VID,
		MapIndex: topology.EffectiveMapIndex(character),
		X:        character.X,
		Y:        character.Y,
		Empire:   character.Empire,
		GuildID:  character.GuildID,
		Dead:     bootstrapPlayerSnapshotDead(character),
	}
}

func bootstrapPlayerSnapshotDead(character loginticket.Character) bool {
	return character.Points[bootstrapPlayerPointValueIndex] <= 0
}

func staticActorSnapshot(topology BootstrapTopology, actor StaticEntity) StaticActorSnapshot {
	combatProfile := staticActorCombatProfile(actor.CombatProfile, actor.CombatKind)
	var combatMaxHP uint8
	var combatNormalDamage uint8
	var combatAttackValue uint16
	var combatDefenseValue uint16
	var combatLevel uint16
	var combatRank uint8
	var retaliationPointDelta int32
	if defaults, ok := BootstrapStaticActorCombatProfileDefaults(combatProfile); ok {
		combatMaxHP = defaults.MaxHP
		combatNormalDamage = defaults.DamagePerNormalAttack
		combatAttackValue = defaults.AttackValue
		combatDefenseValue = defaults.DefenseValue
		combatLevel = defaults.Level
		combatRank = defaults.Rank
		if defaults.RetaliationPointDelta != PracticeMobBootstrapRetaliationPointDelta {
			retaliationPointDelta = defaults.RetaliationPointDelta
		}
	}
	snapshot := StaticActorSnapshot{
		EntityID:              actor.Entity.ID,
		Name:                  actor.Entity.Name,
		MapIndex:              topology.EffectiveMapIndex(loginticket.Character{MapIndex: actor.Position.MapIndex}),
		X:                     actor.Position.X,
		Y:                     actor.Position.Y,
		RaceNum:               actor.RaceNum,
		CombatProfile:         combatProfile,
		CombatMaxHP:           combatMaxHP,
		CombatNormalDamage:    combatNormalDamage,
		CombatAttackValue:     combatAttackValue,
		CombatDefenseValue:    combatDefenseValue,
		CombatLevel:           combatLevel,
		CombatRank:            combatRank,
		RetaliationPointDelta: retaliationPointDelta,
		InteractionKind:       actor.InteractionKind,
		InteractionRef:        actor.InteractionRef,
		SpawnGroupRef:         actor.SpawnGroupRef,
		RewardExperience:      actor.DeathReward.Experience,
		RewardGold:            actor.DeathReward.Gold,
		RewardDropVnums:       actor.DeathReward.Clone().DropVnums,
	}
	if leash, ok := EvaluateStaticActorCurrentSpawnLeash(actor, EffectiveStaticActorSpawnLeashRadiusForActor(actor)); ok {
		leashSnapshot := SpawnLeashSnapshotFromEvaluation(leash)
		spawnHome := leashSnapshot.Home
		snapshot.SpawnHome = &spawnHome
		snapshot.SpawnLeash = &leashSnapshot
	}
	return snapshot
}

func staticActorCombatRank(actor StaticEntity) uint8 {
	profile := staticActorCombatProfile(actor.CombatProfile, actor.CombatKind)
	if profile == "" {
		return 0
	}
	defaults, ok := BootstrapStaticActorCombatProfileDefaults(profile)
	if !ok {
		return 0
	}
	return defaults.Rank
}

func connectedCharacterSnapshots(topology BootstrapTopology, characters []loginticket.Character) []ConnectedCharacterSnapshot {
	snapshots := make([]ConnectedCharacterSnapshot, 0, len(characters))
	for _, character := range characters {
		snapshots = append(snapshots, ConnectedCharacterSnapshotFor(topology, character))
	}
	sortConnectedCharacterSnapshots(snapshots)
	return snapshots
}

func staticActorSnapshots(topology BootstrapTopology, actors []StaticEntity) []StaticActorSnapshot {
	snapshots := make([]StaticActorSnapshot, 0, len(actors))
	for _, actor := range actors {
		snapshots = append(snapshots, staticActorSnapshot(topology, actor))
	}
	sortStaticActorSnapshots(snapshots)
	return snapshots
}

func staticActorVisibilityCharacter(actor StaticEntity) loginticket.Character {
	return loginticket.Character{MapIndex: actor.Position.MapIndex, X: actor.Position.X, Y: actor.Position.Y}
}

func buildStaticActorVisibilityDiff(currentVisibleActors []StaticEntity, targetVisibleActors []StaticEntity) StaticActorVisibilityDiff {
	currentVisibleActors = cloneStaticActors(currentVisibleActors)
	targetVisibleActors = cloneStaticActors(targetVisibleActors)
	removedVisibleActors, addedVisibleActors := diffVisibleStaticActors(currentVisibleActors, targetVisibleActors)
	return StaticActorVisibilityDiff{
		CurrentVisibleActors: currentVisibleActors,
		TargetVisibleActors:  targetVisibleActors,
		RemovedVisibleActors: removedVisibleActors,
		AddedVisibleActors:   addedVisibleActors,
	}
}

func buildStaticActorTargetDiff(currentVisibleTargets []PlayerEntity, targetVisibleTargets []PlayerEntity) StaticActorTargetDiff {
	currentVisibleTargets = clonePlayerEntities(currentVisibleTargets)
	targetVisibleTargets = clonePlayerEntities(targetVisibleTargets)
	currentByID := make(map[uint64]PlayerEntity, len(currentVisibleTargets))
	for _, target := range currentVisibleTargets {
		currentByID[target.Entity.ID] = target
	}
	targetByID := make(map[uint64]PlayerEntity, len(targetVisibleTargets))
	for _, target := range targetVisibleTargets {
		targetByID[target.Entity.ID] = target
	}

	retainedVisibleTargets := make([]PlayerEntity, 0)
	removedVisibleTargets := make([]PlayerEntity, 0)
	for _, target := range currentVisibleTargets {
		if _, ok := targetByID[target.Entity.ID]; ok {
			retainedVisibleTargets = append(retainedVisibleTargets, target)
			continue
		}
		removedVisibleTargets = append(removedVisibleTargets, target)
	}
	addedVisibleTargets := make([]PlayerEntity, 0)
	for _, target := range targetVisibleTargets {
		if _, ok := currentByID[target.Entity.ID]; ok {
			continue
		}
		addedVisibleTargets = append(addedVisibleTargets, target)
	}
	sortPlayerEntities(retainedVisibleTargets)
	sortPlayerEntities(removedVisibleTargets)
	sortPlayerEntities(addedVisibleTargets)
	return StaticActorTargetDiff{
		CurrentVisibleTargets:  currentVisibleTargets,
		TargetVisibleTargets:   targetVisibleTargets,
		RetainedVisibleTargets: retainedVisibleTargets,
		RemovedVisibleTargets:  removedVisibleTargets,
		AddedVisibleTargets:    addedVisibleTargets,
	}
}

func diffVisibleStaticActors(current []StaticEntity, target []StaticEntity) ([]StaticEntity, []StaticEntity) {
	currentByID := make(map[uint64]StaticEntity, len(current))
	for _, actor := range current {
		currentByID[actor.Entity.ID] = actor
	}
	targetByID := make(map[uint64]StaticEntity, len(target))
	for _, actor := range target {
		targetByID[actor.Entity.ID] = actor
	}

	removed := make([]StaticEntity, 0)
	for entityID, actor := range currentByID {
		if _, ok := targetByID[entityID]; ok {
			continue
		}
		removed = append(removed, actor)
	}
	added := make([]StaticEntity, 0)
	for entityID, actor := range targetByID {
		if _, ok := currentByID[entityID]; ok {
			continue
		}
		added = append(added, actor)
	}
	sortStaticEntities(removed)
	sortStaticEntities(added)
	return removed, added
}

func cloneStaticActors(actors []StaticEntity) []StaticEntity {
	if len(actors) == 0 {
		return nil
	}
	cloned := make([]StaticEntity, 0, len(actors))
	for _, actor := range actors {
		actor.DeathReward = actor.DeathReward.Clone()
		cloned = append(cloned, actor)
	}
	sortStaticEntities(cloned)
	return cloned
}

func clonePlayerEntities(players []PlayerEntity) []PlayerEntity {
	if len(players) == 0 {
		return nil
	}
	cloned := make([]PlayerEntity, 0, len(players))
	for _, player := range players {
		player.Character = cloneCharacterSnapshot(player.Character)
		cloned = append(cloned, player)
	}
	sortPlayerEntities(cloned)
	return cloned
}

func cloneSnapshotItems(items []inventory.ItemInstance) []inventory.ItemInstance {
	cloned := append([]inventory.ItemInstance(nil), items...)
	for i := range cloned {
		cloned[i].Sockets = items[i].CloneSockets()
		cloned[i].Attributes = items[i].CloneAttributes()
	}
	return cloned
}

func cloneCharacterSnapshot(character loginticket.Character) loginticket.Character {
	if len(character.Inventory) > 0 {
		character.Inventory = cloneSnapshotItems(character.Inventory)
	}
	if len(character.Equipment) > 0 {
		character.Equipment = cloneSnapshotItems(character.Equipment)
	}
	if len(character.Quickslots) > 0 {
		character.Quickslots = append([]loginticket.Quickslot(nil), character.Quickslots...)
	}
	return character
}

func sortPlayerEntities(players []PlayerEntity) {
	sort.Slice(players, func(i int, j int) bool {
		if players[i].Entity.Name == players[j].Entity.Name {
			return players[i].Entity.ID < players[j].Entity.ID
		}
		return players[i].Entity.Name < players[j].Entity.Name
	})
}

func buildMapOccupancySnapshots(topology BootstrapTopology, occupancies []MapOccupancy) []MapOccupancySnapshot {
	snapshots := make([]MapOccupancySnapshot, 0, len(occupancies))
	for _, occupancy := range occupancies {
		staticActors := staticActorSnapshots(topology, occupancy.StaticActors)
		spawnGroups := spawnGroupSnapshots(topology, occupancy.StaticActors)
		snapshots = append(snapshots, MapOccupancySnapshot{
			MapIndex:         occupancy.MapIndex,
			CharacterCount:   len(occupancy.Characters),
			Characters:       connectedCharacterSnapshots(topology, occupancy.Characters),
			StaticActorCount: len(occupancy.StaticActors),
			StaticActors:     staticActors,
			SpawnGroupCount:  len(spawnGroups),
			SpawnGroups:      spawnGroups,
		})
	}
	sortMapOccupancySnapshots(snapshots)
	return snapshots
}

func spawnGroupSnapshots(topology BootstrapTopology, actors []StaticEntity) []StaticActorSnapshot {
	if len(actors) == 0 {
		return nil
	}
	spawnActors := make([]StaticEntity, 0, len(actors))
	for _, actor := range actors {
		if actor.SpawnGroupRef == "" {
			continue
		}
		spawnActors = append(spawnActors, actor)
	}
	return staticActorSnapshots(topology, spawnActors)
}

func AppendGroundItemsToMapOccupancySnapshots(topology BootstrapTopology, snapshots []MapOccupancySnapshot, groundItems []GroundItemOccupancy) []MapOccupancySnapshot {
	snapshots = cloneMapOccupancySnapshots(snapshots)
	if len(groundItems) == 0 {
		return snapshots
	}
	byMap := make(map[uint32]int, len(snapshots)+len(groundItems))
	for i := range snapshots {
		byMap[snapshots[i].MapIndex] = i
	}
	for _, ground := range groundItems {
		if ground.VID == 0 {
			continue
		}
		mapIndex := topology.EffectiveMapIndex(loginticket.Character{MapIndex: ground.MapIndex})
		idx, ok := byMap[mapIndex]
		if !ok {
			snapshots = append(snapshots, MapOccupancySnapshot{MapIndex: mapIndex})
			idx = len(snapshots) - 1
			byMap[mapIndex] = idx
		}
		snapshot := ground
		snapshot.MapIndex = mapIndex
		snapshots[idx].GroundItems = append(snapshots[idx].GroundItems, snapshot)
	}
	for i := range snapshots {
		sortGroundItemSnapshots(snapshots[i].GroundItems)
		snapshots[i].GroundItemCount = len(snapshots[i].GroundItems)
	}
	sortMapOccupancySnapshots(snapshots)
	return snapshots
}

func VisibleGroundItems(topology BootstrapTopology, subject loginticket.Character, groundItems []GroundItemOccupancy) []GroundItemSnapshot {
	if len(groundItems) == 0 {
		return nil
	}
	visible := make([]GroundItemSnapshot, 0, len(groundItems))
	for _, ground := range groundItems {
		if ground.VID == 0 {
			continue
		}
		groundCharacter := loginticket.Character{MapIndex: ground.MapIndex, X: ground.X, Y: ground.Y}
		if !topology.SharesVisibleWorld(subject, groundCharacter) {
			continue
		}
		snapshot := ground
		snapshot.MapIndex = topology.EffectiveMapIndex(groundCharacter)
		visible = append(visible, snapshot)
	}
	sortGroundItemSnapshots(visible)
	return visible
}

func BuildGroundItemVisibilityDiff(currentVisibleItems []GroundItemSnapshot, targetVisibleItems []GroundItemSnapshot) GroundItemVisibilityDiff {
	currentVisibleItems = cloneGroundItemSnapshots(currentVisibleItems)
	targetVisibleItems = cloneGroundItemSnapshots(targetVisibleItems)
	removedVisibleItems, addedVisibleItems := diffGroundItemSnapshots(currentVisibleItems, targetVisibleItems)
	return GroundItemVisibilityDiff{
		CurrentVisibleItems: currentVisibleItems,
		TargetVisibleItems:  targetVisibleItems,
		RemovedVisibleItems: removedVisibleItems,
		AddedVisibleItems:   addedVisibleItems,
	}
}

func RelocateGroundItemVisibilityDiff(topology BootstrapTopology, current loginticket.Character, target loginticket.Character, groundItems []GroundItemOccupancy) GroundItemVisibilityDiff {
	return BuildGroundItemVisibilityDiff(
		VisibleGroundItems(topology, current, groundItems),
		VisibleGroundItems(topology, target, groundItems),
	)
}

func relocateMapOccupancySnapshots(before []MapOccupancySnapshot, topology BootstrapTopology, current loginticket.Character, target loginticket.Character) []MapOccupancySnapshot {
	byMap := make(map[uint32]MapOccupancySnapshot, len(before)+1)
	for _, snapshot := range cloneMapOccupancySnapshots(before) {
		byMap[snapshot.MapIndex] = snapshot
	}

	currentSnapshot := ConnectedCharacterSnapshotFor(topology, current)
	targetSnapshot := ConnectedCharacterSnapshotFor(topology, target)

	if snapshot, ok := byMap[currentSnapshot.MapIndex]; ok {
		filtered := make([]ConnectedCharacterSnapshot, 0, len(snapshot.Characters))
		for _, character := range snapshot.Characters {
			if character.VID == currentSnapshot.VID {
				continue
			}
			filtered = append(filtered, character)
		}
		snapshot.Characters = filtered
		snapshot.CharacterCount = len(filtered)
		if snapshot.CharacterCount == 0 && snapshot.StaticActorCount == 0 && snapshot.GroundItemCount == 0 {
			delete(byMap, currentSnapshot.MapIndex)
		} else {
			byMap[currentSnapshot.MapIndex] = snapshot
		}
	}

	targetOccupancy := byMap[targetSnapshot.MapIndex]
	targetCharacters := append([]ConnectedCharacterSnapshot(nil), targetOccupancy.Characters...)
	replaced := false
	for i := range targetCharacters {
		if targetCharacters[i].VID != targetSnapshot.VID {
			continue
		}
		targetCharacters[i] = targetSnapshot
		replaced = true
		break
	}
	if !replaced {
		targetCharacters = append(targetCharacters, targetSnapshot)
	}
	sortConnectedCharacterSnapshots(targetCharacters)
	targetOccupancy.MapIndex = targetSnapshot.MapIndex
	targetOccupancy.Characters = targetCharacters
	targetOccupancy.CharacterCount = len(targetCharacters)
	byMap[targetSnapshot.MapIndex] = targetOccupancy

	snapshots := make([]MapOccupancySnapshot, 0, len(byMap))
	for mapIndex, snapshot := range byMap {
		sortConnectedCharacterSnapshots(snapshot.Characters)
		sortStaticActorSnapshots(snapshot.StaticActors)
		sortGroundItemSnapshots(snapshot.GroundItems)
		snapshot.MapIndex = mapIndex
		snapshot.CharacterCount = len(snapshot.Characters)
		snapshot.StaticActorCount = len(snapshot.StaticActors)
		snapshot.GroundItemCount = len(snapshot.GroundItems)
		snapshots = append(snapshots, snapshot)
	}
	sortMapOccupancySnapshots(snapshots)
	return snapshots
}

func buildMapOccupancyChanges(before []MapOccupancySnapshot, after []MapOccupancySnapshot) []MapOccupancyChange {
	beforeCounts := make(map[uint32]int, len(before))
	for _, snapshot := range before {
		beforeCounts[snapshot.MapIndex] = snapshot.CharacterCount
	}
	afterCounts := make(map[uint32]int, len(after))
	for _, snapshot := range after {
		afterCounts[snapshot.MapIndex] = snapshot.CharacterCount
	}

	indices := make(map[uint32]struct{}, len(beforeCounts)+len(afterCounts))
	for mapIndex := range beforeCounts {
		indices[mapIndex] = struct{}{}
	}
	for mapIndex := range afterCounts {
		indices[mapIndex] = struct{}{}
	}

	changes := make([]MapOccupancyChange, 0, len(indices))
	for mapIndex := range indices {
		beforeCount := beforeCounts[mapIndex]
		afterCount := afterCounts[mapIndex]
		if beforeCount == afterCount {
			continue
		}
		changes = append(changes, MapOccupancyChange{MapIndex: mapIndex, BeforeCount: beforeCount, AfterCount: afterCount})
	}
	sortMapOccupancyChanges(changes)
	return changes
}

func playerEntitiesToCharacters(players []PlayerEntity) []loginticket.Character {
	characters := make([]loginticket.Character, 0, len(players))
	for _, player := range players {
		characters = append(characters, player.Character)
	}
	return characters
}

func cloneMapOccupancySnapshots(snapshots []MapOccupancySnapshot) []MapOccupancySnapshot {
	if len(snapshots) == 0 {
		return nil
	}
	cloned := make([]MapOccupancySnapshot, len(snapshots))
	for i, snapshot := range snapshots {
		cloned[i] = MapOccupancySnapshot{
			MapIndex:         snapshot.MapIndex,
			CharacterCount:   snapshot.CharacterCount,
			Characters:       append([]ConnectedCharacterSnapshot(nil), snapshot.Characters...),
			StaticActorCount: snapshot.StaticActorCount,
			StaticActors:     cloneStaticActorSnapshots(snapshot.StaticActors),
			SpawnGroupCount:  snapshot.SpawnGroupCount,
			SpawnGroups:      cloneStaticActorSnapshots(snapshot.SpawnGroups),
			GroundItemCount:  snapshot.GroundItemCount,
			GroundItems:      append([]GroundItemSnapshot(nil), snapshot.GroundItems...),
		}
	}
	return cloned
}

func cloneStaticActorSnapshots(snapshots []StaticActorSnapshot) []StaticActorSnapshot {
	if len(snapshots) == 0 {
		return nil
	}
	cloned := make([]StaticActorSnapshot, len(snapshots))
	for i, snapshot := range snapshots {
		snapshot.RewardDropVnums = append([]uint32(nil), snapshot.RewardDropVnums...)
		if snapshot.SpawnHome != nil {
			spawnHome := *snapshot.SpawnHome
			snapshot.SpawnHome = &spawnHome
		}
		if snapshot.SpawnLeash != nil {
			spawnLeash := *snapshot.SpawnLeash
			if spawnLeash.ReturnTarget != nil {
				returnTarget := *spawnLeash.ReturnTarget
				spawnLeash.ReturnTarget = &returnTarget
			}
			snapshot.SpawnLeash = &spawnLeash
		}
		cloned[i] = snapshot
	}
	return cloned
}

func sortVisibilitySnapshots(snapshots []VisibilitySnapshot) {
	sort.Slice(snapshots, func(i int, j int) bool {
		if snapshots[i].Subject.Entity.Name == snapshots[j].Subject.Entity.Name {
			return snapshots[i].Subject.Entity.VID < snapshots[j].Subject.Entity.VID
		}
		return snapshots[i].Subject.Entity.Name < snapshots[j].Subject.Entity.Name
	})
}

func sortConnectedCharacterSnapshots(snapshots []ConnectedCharacterSnapshot) {
	sort.Slice(snapshots, func(i int, j int) bool {
		if snapshots[i].Name == snapshots[j].Name {
			return snapshots[i].VID < snapshots[j].VID
		}
		return snapshots[i].Name < snapshots[j].Name
	})
}

func sortCharacterVisibilitySnapshots(snapshots []CharacterVisibilitySnapshot) {
	sort.Slice(snapshots, func(i int, j int) bool {
		if snapshots[i].Name == snapshots[j].Name {
			return snapshots[i].VID < snapshots[j].VID
		}
		return snapshots[i].Name < snapshots[j].Name
	})
}

func sortCharacterInteractionVisibilitySnapshots(snapshots []CharacterInteractionVisibilitySnapshot) {
	sort.Slice(snapshots, func(i int, j int) bool {
		if snapshots[i].Name == snapshots[j].Name {
			return snapshots[i].VID < snapshots[j].VID
		}
		return snapshots[i].Name < snapshots[j].Name
	})
}

func sortStaticActorSnapshots(snapshots []StaticActorSnapshot) {
	sort.Slice(snapshots, func(i int, j int) bool {
		if snapshots[i].Name == snapshots[j].Name {
			return snapshots[i].EntityID < snapshots[j].EntityID
		}
		return snapshots[i].Name < snapshots[j].Name
	})
}

func cloneGroundItemSnapshots(snapshots []GroundItemSnapshot) []GroundItemSnapshot {
	if len(snapshots) == 0 {
		return nil
	}
	cloned := append([]GroundItemSnapshot(nil), snapshots...)
	sortGroundItemSnapshots(cloned)
	return cloned
}

func diffGroundItemSnapshots(current []GroundItemSnapshot, target []GroundItemSnapshot) ([]GroundItemSnapshot, []GroundItemSnapshot) {
	currentByVID := make(map[uint32]GroundItemSnapshot, len(current))
	for _, snapshot := range current {
		currentByVID[snapshot.VID] = snapshot
	}
	targetByVID := make(map[uint32]GroundItemSnapshot, len(target))
	for _, snapshot := range target {
		targetByVID[snapshot.VID] = snapshot
	}

	removed := make([]GroundItemSnapshot, 0)
	for vid, snapshot := range currentByVID {
		if _, ok := targetByVID[vid]; ok {
			continue
		}
		removed = append(removed, snapshot)
	}
	added := make([]GroundItemSnapshot, 0)
	for vid, snapshot := range targetByVID {
		if _, ok := currentByVID[vid]; ok {
			continue
		}
		added = append(added, snapshot)
	}
	sortGroundItemSnapshots(removed)
	sortGroundItemSnapshots(added)
	return removed, added
}

func sortGroundItemSnapshots(snapshots []GroundItemSnapshot) {
	sort.Slice(snapshots, func(i int, j int) bool {
		return snapshots[i].VID < snapshots[j].VID
	})
}

func sortMapOccupancySnapshots(snapshots []MapOccupancySnapshot) {
	sort.Slice(snapshots, func(i int, j int) bool {
		return snapshots[i].MapIndex < snapshots[j].MapIndex
	})
}

func sortMapOccupancyChanges(changes []MapOccupancyChange) {
	sort.Slice(changes, func(i int, j int) bool {
		return changes[i].MapIndex < changes[j].MapIndex
	})
}
