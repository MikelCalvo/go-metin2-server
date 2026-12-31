package staticstore

import (
	"errors"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/MikelCalvo/go-metin2-server/internal/interactionstore"
	"github.com/MikelCalvo/go-metin2-server/internal/queststate"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

var (
	ErrStorePathRequired = errors.New("static actor store path is required")
	ErrSnapshotNotFound  = errors.New("static actor snapshot not found")
	ErrInvalidSnapshot   = errors.New("invalid static actor snapshot")
)

type StaticActor struct {
	EntityID              uint64                         `json:"entity_id"`
	Name                  string                         `json:"name"`
	MapIndex              uint32                         `json:"map_index"`
	X                     int32                          `json:"x"`
	Y                     int32                          `json:"y"`
	RaceNum               uint32                         `json:"race_num"`
	SpawnHome             *worldruntime.PositionSnapshot `json:"spawn_home,omitempty"`
	CombatProfile         string                         `json:"combat_profile,omitempty"`
	InteractionKind       string                         `json:"interaction_kind,omitempty"`
	InteractionRef        string                         `json:"interaction_ref,omitempty"`
	SpawnGroupRef         string                         `json:"spawn_group_ref,omitempty"`
	CombatCurrentHP       *uint8                         `json:"combat_current_hp,omitempty"`
	RespawnReadyAt        *time.Time                     `json:"respawn_ready_at,omitempty"`
	ProximitySuppressVIDs []uint32                       `json:"proximity_suppress_vids,omitempty"`
	RewardExperience      uint64                         `json:"reward_experience,omitempty"`
	RewardGold            uint64                         `json:"reward_gold,omitempty"`
	RewardDropVnums       []uint32                       `json:"reward_drop_vnums,omitempty"`
	RewardQuestRef        string                         `json:"reward_quest_ref,omitempty"`
	RewardQuestFlag       string                         `json:"reward_quest_flag,omitempty"`
	RewardQuestFrom       uint32                         `json:"reward_quest_from,omitempty"`
	RewardQuestTo         uint32                         `json:"reward_quest_to,omitempty"`
	RewardQuestText       string                         `json:"reward_quest_text,omitempty"`
	RequireQuestRef       string                         `json:"require_quest_ref,omitempty"`
	RequireQuestFlag      string                         `json:"require_quest_flag,omitempty"`
	RequireQuestFrom      uint32                         `json:"require_quest_from,omitempty"`
}

type Snapshot struct {
	StaticActors   []StaticActor                                   `json:"static_actors"`
	CombatProfiles []worldruntime.StaticActorCombatProfileSnapshot `json:"combat_profiles,omitempty"`
}

type SnapshotSummary struct {
	ActorCount             int      `json:"actor_count"`
	InteractableActorCount int      `json:"interactable_actor_count,omitempty"`
	SpawnGroupCount        int      `json:"spawn_group_count,omitempty"`
	ActorIDs               []uint64 `json:"actor_ids"`
	ActorNames             []string `json:"actor_names"`
	CrashTempCount         int      `json:"crash_temp_count,omitempty"`
	CrashTempFiles         []string `json:"crash_temp_files,omitempty"`
}

type Store interface {
	Load() (Snapshot, error)
	Save(Snapshot) error
}

func normalizeSnapshot(snapshot Snapshot) Snapshot {
	normalized := Snapshot{StaticActors: cloneStaticActors(snapshot.StaticActors), CombatProfiles: normalizeCombatProfiles(snapshot.CombatProfiles)}
	if normalized.StaticActors == nil {
		normalized.StaticActors = []StaticActor{}
	}
	for i := range normalized.StaticActors {
		normalized.StaticActors[i] = normalizeStaticActor(normalized.StaticActors[i])
	}
	sort.Slice(normalized.StaticActors, func(i int, j int) bool {
		if normalized.StaticActors[i].Name == normalized.StaticActors[j].Name {
			return normalized.StaticActors[i].EntityID < normalized.StaticActors[j].EntityID
		}
		return normalized.StaticActors[i].Name < normalized.StaticActors[j].Name
	})
	return normalized
}

func validateSnapshot(snapshot Snapshot) error {
	seen := make(map[uint64]struct{}, len(snapshot.StaticActors))
	spawnGroupRefs := make(map[string]struct{}, len(snapshot.StaticActors))
	profileSnapshots, err := validateCombatProfiles(snapshot.CombatProfiles, snapshot.StaticActors)
	if err != nil {
		return err
	}
	for _, actor := range snapshot.StaticActors {
		if !validBootstrapEntityID(actor.EntityID) || !validStaticActorName(actor.Name) || actor.MapIndex == 0 || !validBootstrapRaceNum(actor.RaceNum) {
			return ErrInvalidSnapshot
		}
		if !validInteractionMetadata(actor.InteractionKind, actor.InteractionRef) {
			return ErrInvalidSnapshot
		}
		if !validSnapshotCombatProfile(actor.CombatProfile, profileSnapshots) || !worldruntime.ValidStaticActorSpawnGroupRef(actor.SpawnGroupRef) {
			return ErrInvalidSnapshot
		}
		if actor.SpawnGroupRef == "" {
			if actor.SpawnHome != nil {
				return ErrInvalidSnapshot
			}
			if hasRewardDescriptor(actor) {
				return ErrInvalidSnapshot
			}
		} else {
			if actor.CombatProfile == "" || actor.InteractionKind != "" || actor.InteractionRef != "" {
				return ErrInvalidSnapshot
			}
			if !validRewardDescriptor(actor) || !validKillQuestCredit(actor) {
				return ErrInvalidSnapshot
			}
			if actor.SpawnHome != nil && actor.SpawnHome.MapIndex == 0 {
				return ErrInvalidSnapshot
			}
			if !validSpawnGroupCombatPersistenceState(actor, profileSnapshots) {
				return ErrInvalidSnapshot
			}
			if !validProximitySuppressVIDs(actor.ProximitySuppressVIDs) {
				return ErrInvalidSnapshot
			}
			if _, ok := spawnGroupRefs[actor.SpawnGroupRef]; ok {
				return ErrInvalidSnapshot
			}
			spawnGroupRefs[actor.SpawnGroupRef] = struct{}{}
		}
		if actor.SpawnGroupRef == "" && (!stillDeadCombatStateEmpty(actor) || len(actor.ProximitySuppressVIDs) > 0) {
			return ErrInvalidSnapshot
		}
		if _, ok := seen[actor.EntityID]; ok {
			return ErrInvalidSnapshot
		}
		seen[actor.EntityID] = struct{}{}
	}
	return nil
}

func validateCombatProfiles(profiles []worldruntime.StaticActorCombatProfileSnapshot, actors []StaticActor) (map[string]worldruntime.StaticActorCombatProfileSnapshot, error) {
	profileSnapshots := make(map[string]worldruntime.StaticActorCombatProfileSnapshot, len(profiles))
	referencedProfiles := referencedCombatProfileNames(actors)
	for _, profile := range profiles {
		if !validCombatProfileSnapshot(profile) {
			return nil, ErrInvalidSnapshot
		}
		name := strings.TrimSpace(profile.Profile)
		if _, referenced := referencedProfiles[name]; !referenced {
			return nil, ErrInvalidSnapshot
		}
		if existing, ok := worldruntime.BootstrapStaticActorCombatProfileDefaults(name); ok && !combatProfileSnapshotMatchesDefaults(profile, existing) {
			return nil, ErrInvalidSnapshot
		}
		if _, ok := profileSnapshots[name]; ok {
			return nil, ErrInvalidSnapshot
		}
		profileSnapshots[name] = profile
	}
	return profileSnapshots, nil
}

func combatProfileSnapshotIdentitiesAreCanonical(profiles []worldruntime.StaticActorCombatProfileSnapshot) bool {
	for _, profile := range profiles {
		if !worldruntime.ValidStaticActorCombatProfileName(profile.Profile) {
			return false
		}
	}
	return true
}

func referencedCombatProfileNames(actors []StaticActor) map[string]struct{} {
	referenced := make(map[string]struct{}, len(actors))
	for _, actor := range actors {
		profile := strings.TrimSpace(actor.CombatProfile)
		if profile != "" {
			referenced[profile] = struct{}{}
		}
	}
	return referenced
}

func validSnapshotCombatProfile(profile string, profileSnapshots map[string]worldruntime.StaticActorCombatProfileSnapshot) bool {
	profile = strings.TrimSpace(profile)
	if profile == "" || worldruntime.ValidStaticActorCombatProfile(profile) {
		return true
	}
	_, ok := profileSnapshots[profile]
	return ok
}

func validCombatProfileSnapshot(profile worldruntime.StaticActorCombatProfileSnapshot) bool {
	name := strings.TrimSpace(profile.Profile)
	if !worldruntime.ValidStaticActorCombatProfileName(name) || name == worldruntime.StaticActorCombatProfilePracticeMob || name == worldruntime.StaticActorCombatProfileTrainingDummy {
		return false
	}
	if profile.RetaliationPointDelta > 0 {
		return false
	}
	if !worldruntime.ValidStaticActorCombatProfileAggroRadius(profile.AggroRadius, profile.LeashRadius) {
		return false
	}
	if !worldruntime.ValidStaticActorCombatProfileLeashRadius(profile.LeashRadius, profile.AggroRadius) {
		return false
	}
	if _, ok := worldruntime.StaticActorCombatProfileChaseDelay(profile.ChaseDelayMs); !ok {
		return false
	}
	if _, ok := worldruntime.StaticActorCombatProfileReturnDelay(profile.ReturnDelayMs); !ok {
		return false
	}
	if _, ok := worldruntime.StaticActorCombatProfileHomewardDelay(profile.HomewardDelayMs); !ok {
		return false
	}
	if _, ok := worldruntime.StaticActorCombatProfileRoamDelay(profile.RoamDelayMs); !ok {
		return false
	}
	if !worldruntime.ValidStaticActorCombatProfileMaxStep(profile.MaxStep) {
		return false
	}
	if _, ok := worldruntime.StaticActorCombatProfileReactionDelay(profile.ReactionDelayMs); !ok {
		return false
	}
	hasLegacyDamage := profile.DamagePerNormalAttack != 0
	hasExplicitFormula := profile.AttackValue != 0
	if profile.MaxHP == 0 || (!hasLegacyDamage && !hasExplicitFormula) || !worldruntime.ValidStaticActorCombatProfileRespawnDelayMs(profile.RespawnDelayMs) {
		return false
	}
	if hasLegacyDamage && !hasExplicitFormula && uint32(profile.DamagePerNormalAttack)+uint32(profile.DefenseValue) > uint32(^uint16(0)) {
		return false
	}
	canonical := normalizeCombatProfileSnapshot(profile)
	if canonical.AttackValue == 0 {
		return false
	}
	if canonical.AttackValue > canonical.DefenseValue && canonical.AttackValue-canonical.DefenseValue > uint16(canonical.MaxHP) {
		return false
	}
	if hasLegacyDamage {
		expectedDamage := combatProfileSnapshotFormulaDamage(canonical)
		if canonical.DamagePerNormalAttack != expectedDamage || canonical.DamagePerNormalAttack > canonical.MaxHP {
			return false
		}
	} else if canonical.DamagePerNormalAttack == 0 || canonical.DamagePerNormalAttack > canonical.MaxHP {
		return false
	}
	return worldruntime.ValidStaticActorDeathReward(profile.DeathReward)
}

func combatProfileSnapshotMatchesDefaults(snapshot worldruntime.StaticActorCombatProfileSnapshot, defaults worldruntime.StaticActorCombatProfileDefaults) bool {
	candidateDefaults, ok := combatProfileSnapshotDefaults(snapshot)
	return ok &&
		candidateDefaults.MaxHP == defaults.MaxHP &&
		candidateDefaults.DamagePerNormalAttack == defaults.DamagePerNormalAttack &&
		candidateDefaults.AttackValue == defaults.AttackValue &&
		candidateDefaults.DefenseValue == defaults.DefenseValue &&
		candidateDefaults.Level == defaults.Level &&
		candidateDefaults.Rank == defaults.Rank &&
		candidateDefaults.RespawnDelay == defaults.RespawnDelay &&
		candidateDefaults.AggroRadius == defaults.AggroRadius &&
		candidateDefaults.LeashRadius == defaults.LeashRadius &&
		candidateDefaults.ChaseDelay == defaults.ChaseDelay &&
		candidateDefaults.ReturnDelay == defaults.ReturnDelay &&
		candidateDefaults.HomewardDelay == defaults.HomewardDelay &&
		candidateDefaults.RoamDelay == defaults.RoamDelay &&
		candidateDefaults.MaxStep == defaults.MaxStep &&
		candidateDefaults.ReactionDelay == defaults.ReactionDelay &&
		candidateDefaults.RetaliationPointDelta == defaults.RetaliationPointDelta &&
		candidateDefaults.DeathReward.Experience == defaults.DeathReward.Experience &&
		candidateDefaults.DeathReward.Gold == defaults.DeathReward.Gold &&
		uint32SlicesEqual(candidateDefaults.DeathReward.Clone().DropVnums, defaults.DeathReward.Clone().DropVnums)
}

func combatProfileSnapshotDefaults(snapshot worldruntime.StaticActorCombatProfileSnapshot) (worldruntime.StaticActorCombatProfileDefaults, bool) {
	respawnDelay, ok := worldruntime.StaticActorCombatProfileRespawnDelay(snapshot.RespawnDelayMs)
	hasLegacyDamage := snapshot.DamagePerNormalAttack != 0
	hasExplicitFormula := snapshot.AttackValue != 0
	if strings.TrimSpace(snapshot.Profile) == "" || snapshot.MaxHP == 0 || (!hasLegacyDamage && !hasExplicitFormula) || !ok {
		return worldruntime.StaticActorCombatProfileDefaults{}, false
	}
	chaseDelay, ok := worldruntime.StaticActorCombatProfileChaseDelay(snapshot.ChaseDelayMs)
	if !ok {
		return worldruntime.StaticActorCombatProfileDefaults{}, false
	}
	returnDelay, ok := worldruntime.StaticActorCombatProfileReturnDelay(snapshot.ReturnDelayMs)
	if !ok {
		return worldruntime.StaticActorCombatProfileDefaults{}, false
	}
	homewardDelay, ok := worldruntime.StaticActorCombatProfileHomewardDelay(snapshot.HomewardDelayMs)
	if !ok {
		return worldruntime.StaticActorCombatProfileDefaults{}, false
	}
	roamDelay, ok := worldruntime.StaticActorCombatProfileRoamDelay(snapshot.RoamDelayMs)
	if !ok {
		return worldruntime.StaticActorCombatProfileDefaults{}, false
	}
	if !worldruntime.ValidStaticActorCombatProfileMaxStep(snapshot.MaxStep) {
		return worldruntime.StaticActorCombatProfileDefaults{}, false
	}
	reactionDelay, ok := worldruntime.StaticActorCombatProfileReactionDelay(snapshot.ReactionDelayMs)
	if !ok {
		return worldruntime.StaticActorCombatProfileDefaults{}, false
	}
	if hasLegacyDamage && !hasExplicitFormula && uint32(snapshot.DamagePerNormalAttack)+uint32(snapshot.DefenseValue) > uint32(^uint16(0)) {
		return worldruntime.StaticActorCombatProfileDefaults{}, false
	}
	if !worldruntime.ValidStaticActorCombatProfileAggroRadius(snapshot.AggroRadius, snapshot.LeashRadius) {
		return worldruntime.StaticActorCombatProfileDefaults{}, false
	}
	if !worldruntime.ValidStaticActorCombatProfileLeashRadius(snapshot.LeashRadius, snapshot.AggroRadius) {
		return worldruntime.StaticActorCombatProfileDefaults{}, false
	}
	defaults := worldruntime.StaticActorCombatProfileDefaults{
		MaxHP:                 snapshot.MaxHP,
		DamagePerNormalAttack: snapshot.DamagePerNormalAttack,
		AttackValue:           snapshot.AttackValue,
		DefenseValue:          snapshot.DefenseValue,
		Level:                 snapshot.Level,
		Rank:                  snapshot.Rank,
		RespawnDelay:          respawnDelay,
		AggroRadius:           snapshot.AggroRadius,
		LeashRadius:           snapshot.LeashRadius,
		ChaseDelay:            chaseDelay,
		ReturnDelay:           returnDelay,
		HomewardDelay:         homewardDelay,
		RoamDelay:             roamDelay,
		MaxStep:               snapshot.MaxStep,
		ReactionDelay:         reactionDelay,
		RetaliationPointDelta: snapshot.RetaliationPointDelta,
		DeathReward:           cloneDeathRewardPreservingDropMultiplicity(snapshot.DeathReward),
	}
	if defaults.AttackValue == 0 && defaults.DamagePerNormalAttack != 0 {
		defaults.AttackValue = uint16(defaults.DamagePerNormalAttack) + defaults.DefenseValue
	}
	if defaults.DamagePerNormalAttack == 0 {
		defaults.DamagePerNormalAttack = combatProfileSnapshotFormulaDamage(worldruntime.StaticActorCombatProfileSnapshot{
			MaxHP:        defaults.MaxHP,
			AttackValue:  defaults.AttackValue,
			DefenseValue: defaults.DefenseValue,
		})
	}
	if defaults.AttackValue == 0 {
		return worldruntime.StaticActorCombatProfileDefaults{}, false
	}
	if defaults.Level == 0 {
		defaults.Level = worldruntime.TrainingDummyBootstrapLevel
	}
	if defaults.RetaliationPointDelta == 0 {
		defaults.RetaliationPointDelta = worldruntime.PracticeMobBootstrapRetaliationPointDelta
	}
	return defaults, true
}

func combatProfileSnapshotFormulaDamage(profile worldruntime.StaticActorCombatProfileSnapshot) uint8 {
	if profile.AttackValue <= profile.DefenseValue {
		return 1
	}
	damage := profile.AttackValue - profile.DefenseValue
	if damage == 0 {
		return 1
	}
	if damage > uint16(profile.MaxHP) {
		return profile.MaxHP
	}
	return uint8(damage)
}

func validInteractionMetadata(kind string, ref string) bool {
	if kind == "" && ref == "" {
		return true
	}
	return kind != "" && ref != "" && interactionstore.ValidKind(kind) && interactionstore.ValidRef(ref)
}

func validStaticActorName(name string) bool {
	return worldruntime.ValidStaticActorName(name)
}

func validBootstrapEntityID(entityID uint64) bool {
	return worldruntime.ValidStaticActorVisibilityEntityID(entityID)
}

func validBootstrapRaceNum(raceNum uint32) bool {
	return worldruntime.ValidStaticActorVisibilityRaceNum(raceNum)
}

func hasRewardDescriptor(actor StaticActor) bool {
	return actor.RewardExperience != 0 || actor.RewardGold != 0 || len(actor.RewardDropVnums) != 0 || hasKillQuestCredit(actor)
}

func stillDeadCombatStateEmpty(actor StaticActor) bool {
	return actor.CombatCurrentHP == nil && (actor.RespawnReadyAt == nil || actor.RespawnReadyAt.IsZero())
}

func validProximitySuppressVIDs(vids []uint32) bool {
	if len(vids) == 0 {
		return true
	}
	seen := make(map[uint32]struct{}, len(vids))
	prev := uint32(0)
	for i, vid := range vids {
		if vid == 0 {
			return false
		}
		if _, ok := seen[vid]; ok {
			return false
		}
		if i > 0 && vid < prev {
			return false
		}
		seen[vid] = struct{}{}
		prev = vid
	}
	return true
}

func normalizeProximitySuppressVIDs(vids []uint32) []uint32 {
	if len(vids) == 0 {
		return nil
	}
	seen := make(map[uint32]struct{}, len(vids))
	normalized := make([]uint32, 0, len(vids))
	for _, vid := range vids {
		if _, ok := seen[vid]; ok {
			continue
		}
		seen[vid] = struct{}{}
		normalized = append(normalized, vid)
	}
	sort.Slice(normalized, func(i int, j int) bool {
		return normalized[i] < normalized[j]
	})
	return normalized
}

func validSpawnGroupCombatPersistenceState(actor StaticActor, profileSnapshots map[string]worldruntime.StaticActorCombatProfileSnapshot) bool {
	if stillDeadCombatStateEmpty(actor) {
		return true
	}
	if actor.SpawnGroupRef == "" || actor.CombatCurrentHP == nil {
		return false
	}
	readyAtEmpty := actor.RespawnReadyAt == nil || actor.RespawnReadyAt.IsZero()
	currentHP := *actor.CombatCurrentHP
	if currentHP == 0 {
		return !readyAtEmpty
	}
	if !readyAtEmpty {
		return false
	}
	maxHP, ok := spawnGroupCombatPersistenceMaxHP(actor.CombatProfile, profileSnapshots)
	if !ok || currentHP >= maxHP {
		return false
	}
	return true
}

func spawnGroupCombatPersistenceMaxHP(combatProfile string, profileSnapshots map[string]worldruntime.StaticActorCombatProfileSnapshot) (uint8, bool) {
	combatProfile = strings.TrimSpace(combatProfile)
	if defaults, ok := worldruntime.BootstrapStaticActorCombatProfileDefaults(combatProfile); ok {
		return defaults.MaxHP, defaults.MaxHP > 0
	}
	if snapshot, ok := profileSnapshots[combatProfile]; ok && snapshot.MaxHP > 0 {
		return snapshot.MaxHP, true
	}
	return 0, false
}

func validRewardDescriptor(actor StaticActor) bool {
	return worldruntime.ValidStaticActorDeathReward(worldruntime.StaticActorDeathReward{Experience: actor.RewardExperience, Gold: actor.RewardGold, DropVnums: actor.RewardDropVnums})
}

func hasKillQuestCredit(actor StaticActor) bool {
	return strings.TrimSpace(actor.RewardQuestRef) != "" ||
		strings.TrimSpace(actor.RewardQuestFlag) != "" ||
		actor.RewardQuestFrom != 0 ||
		actor.RewardQuestTo != 0 ||
		strings.TrimSpace(actor.RewardQuestText) != "" ||
		strings.TrimSpace(actor.RequireQuestRef) != "" ||
		strings.TrimSpace(actor.RequireQuestFlag) != "" ||
		actor.RequireQuestFrom != 0
}

func validKillQuestRequireGate(actor StaticActor) bool {
	ref := strings.TrimSpace(actor.RequireQuestRef)
	flag := strings.TrimSpace(actor.RequireQuestFlag)
	hasRef := ref != ""
	hasFlag := flag != ""
	if !hasRef && !hasFlag {
		return actor.RequireQuestFrom == 0
	}
	if !hasRef || !hasFlag {
		return false
	}
	return queststate.ValidQuestRef(ref) && queststate.ValidFlagName(flag)
}

func validKillQuestCredit(actor StaticActor) bool {
	ref := strings.TrimSpace(actor.RewardQuestRef)
	flag := strings.TrimSpace(actor.RewardQuestFlag)
	text := strings.TrimSpace(actor.RewardQuestText)
	hasAny := ref != "" || flag != "" || actor.RewardQuestFrom != 0 || actor.RewardQuestTo != 0 || text != "" ||
		strings.TrimSpace(actor.RequireQuestRef) != "" || strings.TrimSpace(actor.RequireQuestFlag) != "" || actor.RequireQuestFrom != 0
	if !hasAny {
		return true
	}
	return queststate.ValidQuestRef(ref) &&
		queststate.ValidFlagName(flag) &&
		actor.RewardQuestFrom != actor.RewardQuestTo &&
		text != "" &&
		utf8.ValidString(text) &&
		!strings.ContainsRune(text, '\x00') &&
		validKillQuestRequireGate(actor)
}

func normalizeStaticActor(actor StaticActor) StaticActor {
	actor.Name = strings.TrimSpace(actor.Name)
	actor.CombatProfile = strings.TrimSpace(actor.CombatProfile)
	actor.InteractionKind = strings.TrimSpace(actor.InteractionKind)
	actor.InteractionRef = strings.TrimSpace(actor.InteractionRef)
	actor.SpawnGroupRef = strings.TrimSpace(actor.SpawnGroupRef)
	actor.RewardQuestRef = strings.TrimSpace(actor.RewardQuestRef)
	actor.RewardQuestFlag = strings.TrimSpace(actor.RewardQuestFlag)
	actor.RewardQuestText = strings.TrimSpace(actor.RewardQuestText)
	actor.RequireQuestRef = strings.TrimSpace(actor.RequireQuestRef)
	actor.RequireQuestFlag = strings.TrimSpace(actor.RequireQuestFlag)
	if actor.CombatCurrentHP != nil {
		currentHP := *actor.CombatCurrentHP
		actor.CombatCurrentHP = &currentHP
	}
	if actor.RespawnReadyAt != nil {
		readyAt := actor.RespawnReadyAt.UTC()
		if readyAt.IsZero() {
			actor.RespawnReadyAt = nil
		} else {
			actor.RespawnReadyAt = &readyAt
		}
	}
	if stillDeadCombatStateEmpty(actor) {
		actor.CombatCurrentHP = nil
		actor.RespawnReadyAt = nil
	}
	actor.ProximitySuppressVIDs = normalizeProximitySuppressVIDs(actor.ProximitySuppressVIDs)
	return actor
}

func normalizeCombatProfiles(profiles []worldruntime.StaticActorCombatProfileSnapshot) []worldruntime.StaticActorCombatProfileSnapshot {
	if len(profiles) == 0 {
		return nil
	}
	normalized := cloneCombatProfileSnapshotsPreservingRewardDropMultiplicity(profiles)
	for i := range normalized {
		normalized[i] = normalizeCombatProfileSnapshot(normalized[i])
		if defaults, ok := combatProfileSnapshotDefaults(normalized[i]); ok {
			if defaults.RetaliationPointDelta == worldruntime.PracticeMobBootstrapRetaliationPointDelta {
				normalized[i].RetaliationPointDelta = 0
			}
		}
	}
	sort.Slice(normalized, func(i int, j int) bool {
		return normalized[i].Profile < normalized[j].Profile
	})
	return normalized
}

func normalizeCombatProfileSnapshot(profile worldruntime.StaticActorCombatProfileSnapshot) worldruntime.StaticActorCombatProfileSnapshot {
	if defaults, ok := combatProfileSnapshotDefaults(profile); ok {
		profile.DamagePerNormalAttack = defaults.DamagePerNormalAttack
		profile.AttackValue = defaults.AttackValue
		profile.DefenseValue = defaults.DefenseValue
		profile.Level = defaults.Level
	}
	return profile
}

func cloneCombatProfileSnapshotsPreservingRewardDropMultiplicity(profiles []worldruntime.StaticActorCombatProfileSnapshot) []worldruntime.StaticActorCombatProfileSnapshot {
	if len(profiles) == 0 {
		return nil
	}
	cloned := make([]worldruntime.StaticActorCombatProfileSnapshot, len(profiles))
	copy(cloned, profiles)
	for i := range cloned {
		cloned[i].Profile = strings.TrimSpace(cloned[i].Profile)
		cloned[i].DeathReward = cloneDeathRewardPreservingDropMultiplicity(cloned[i].DeathReward)
	}
	return cloned
}

func cloneDeathRewardPreservingDropMultiplicity(reward worldruntime.StaticActorDeathReward) worldruntime.StaticActorDeathReward {
	cloned := worldruntime.StaticActorDeathReward{Experience: reward.Experience, Gold: reward.Gold}
	if len(reward.DropVnums) > 0 {
		cloned.DropVnums = append([]uint32(nil), reward.DropVnums...)
		sort.Slice(cloned.DropVnums, func(i int, j int) bool {
			return cloned.DropVnums[i] < cloned.DropVnums[j]
		})
	}
	return cloned
}

func uint32SlicesEqual(left []uint32, right []uint32) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func cloneStaticActors(actors []StaticActor) []StaticActor {
	if len(actors) == 0 {
		return nil
	}
	cloned := make([]StaticActor, len(actors))
	for i, actor := range actors {
		if len(actor.RewardDropVnums) > 0 {
			actor.RewardDropVnums = append([]uint32(nil), actor.RewardDropVnums...)
			sort.Slice(actor.RewardDropVnums, func(i int, j int) bool {
				return actor.RewardDropVnums[i] < actor.RewardDropVnums[j]
			})
		}
		if actor.SpawnHome != nil {
			spawnHome := *actor.SpawnHome
			actor.SpawnHome = &spawnHome
		}
		if actor.CombatCurrentHP != nil {
			currentHP := *actor.CombatCurrentHP
			actor.CombatCurrentHP = &currentHP
		}
		if actor.RespawnReadyAt != nil {
			readyAt := *actor.RespawnReadyAt
			actor.RespawnReadyAt = &readyAt
		}
		if len(actor.ProximitySuppressVIDs) > 0 {
			actor.ProximitySuppressVIDs = append([]uint32(nil), actor.ProximitySuppressVIDs...)
		}
		cloned[i] = actor
	}
	return cloned
}
