package minimal

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	dbmigrations "github.com/MikelCalvo/go-metin2-server/db/migrations"
	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	authflow "github.com/MikelCalvo/go-metin2-server/internal/auth"
	"github.com/MikelCalvo/go-metin2-server/internal/authboot"
	"github.com/MikelCalvo/go-metin2-server/internal/boot"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	contentbundle "github.com/MikelCalvo/go-metin2-server/internal/contentbundle"
	"github.com/MikelCalvo/go-metin2-server/internal/cubestore"
	"github.com/MikelCalvo/go-metin2-server/internal/equipment"
	gameflow "github.com/MikelCalvo/go-metin2-server/internal/game"
	"github.com/MikelCalvo/go-metin2-server/internal/handshake"
	"github.com/MikelCalvo/go-metin2-server/internal/interactionstore"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	itemcatalog "github.com/MikelCalvo/go-metin2-server/internal/itemstore"
	loginflow "github.com/MikelCalvo/go-metin2-server/internal/login"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	"github.com/MikelCalvo/go-metin2-server/internal/player"
	authproto "github.com/MikelCalvo/go-metin2-server/internal/proto/auth"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	combatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/combat"
	"github.com/MikelCalvo/go-metin2-server/internal/proto/control"
	effectproto "github.com/MikelCalvo/go-metin2-server/internal/proto/effect"
	interactproto "github.com/MikelCalvo/go-metin2-server/internal/proto/interact"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	loginproto "github.com/MikelCalvo/go-metin2-server/internal/proto/login"
	movep "github.com/MikelCalvo/go-metin2-server/internal/proto/move"
	quickslotproto "github.com/MikelCalvo/go-metin2-server/internal/proto/quickslot"
	shopproto "github.com/MikelCalvo/go-metin2-server/internal/proto/shop"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/queststate"
	"github.com/MikelCalvo/go-metin2-server/internal/safeboxstore"
	"github.com/MikelCalvo/go-metin2-server/internal/securecipher"
	"github.com/MikelCalvo/go-metin2-server/internal/service"
	"github.com/MikelCalvo/go-metin2-server/internal/session"
	"github.com/MikelCalvo/go-metin2-server/internal/staticstore"
	"github.com/MikelCalvo/go-metin2-server/internal/warp"
	worldentry "github.com/MikelCalvo/go-metin2-server/internal/worldentry"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

const (
	StubLogin    = "mkmk"
	StubPassword = "hunter2"
)

const bootstrapPlayerPointType uint8 = 1
const bootstrapPlayerPointValueIndex = 1
const bootstrapExperiencePointType = player.ExperiencePointIndex
const bootstrapGoldPointType uint8 = 11
const bootstrapPracticeMobRetaliationPointDelta int32 = -1
const bootstrapNormalAttackCadenceWindow = 250 * time.Millisecond
const bootstrapPracticeMobServerOriginRetaliationDelay = time.Second
const bootstrapSpawnGroupReturnStepDelay = time.Second
const bootstrapSpawnGroupReturnStepMaxStep int32 = 100
const bootstrapSpawnGroupChaseStepDelay = 5 * time.Second
const bootstrapSpawnGroupHomewardStepDelay = time.Second
const bootstrapSpawnGroupHomewardStepMaxStep int32 = 100
const bootstrapSpawnGroupChaseStepMaxStep int32 = 100

func (r *gameRuntime) effectiveSpawnGroupMaxStep(entityID uint64) int32 {
	if r == nil {
		return worldruntime.DefaultSpawnMaxStep
	}
	if actor, ok := r.SpawnGroup(entityID); ok {
		return worldruntime.EffectiveStaticActorSpawnMaxStep(actor.CombatProfile)
	}
	return worldruntime.DefaultSpawnMaxStep
}

const bootstrapCharacterPositionGeneral uint8 = 0
const bootstrapCharacterPositionSittingChair uint8 = 3
const bootstrapCharacterPositionSittingGround uint8 = 4
const bootstrapCreateFlyType uint8 = 0
const bootstrapUseSkillPresentationVnum uint32 = 1
const bootstrapShootPresentationType uint8 = 1

func encodeBootstrapCreateFly(startVID, endVID uint32) []byte {
	return combatproto.EncodeServerCreateFly(combatproto.ServerCreateFlyPacket{
		Type:     bootstrapCreateFlyType,
		StartVID: startVID,
		EndVID:   endVID,
	})
}

func encodeBootstrapFlyTargetingEcho(shooterVID, targetVID uint32, x, y int32) []byte {
	return combatproto.EncodeServerFlyTargeting(combatproto.ServerFlyTargetingPacket{
		ShooterVID: shooterVID,
		TargetVID:  targetVID,
		X:          x,
		Y:          y,
	})
}

func encodeBootstrapAddFlyTargetingEcho(shooterVID, targetVID uint32, x, y int32) []byte {
	return combatproto.EncodeServerAddFlyTargeting(combatproto.ServerFlyTargetingPacket{
		ShooterVID: shooterVID,
		TargetVID:  targetVID,
		X:          x,
		Y:          y,
	})
}

const bootstrapTargetMarkerType = combatproto.ServerTargetMarkerTypeCharacter
const itemDropRejectedInfoMessage = "You cannot drop this item."
const itemPickupInventoryFullInfoMessage = "You have too many items."
const itemBuyRejectedInfoMessage = "The merchant will not sell this item to you."
const itemSellRejectedInfoMessage = "The merchant refuses to buy this item."
const itemUnequipRejectedInfoMessage = "You cannot remove this item."
const itemEquipOccupiedWearSlotInfoMessage = "You are already wearing equipment."
const safeboxPasswordWrongInfoMessage = "You have entered the wrong password."
const safeboxPasswordChangedInfoMessage = "The warehouse password has been changed."
const safeboxAlreadyOpenInfoMessage = "The warehouse is already open."
const safeboxReopenCooldownInfoMessage = "You cannot open the warehouse again so soon after closing it."
const safeboxOpenTooFarInfoMessage = "You are too far from the warehouse to open it."
const safeboxShowPasswordCommandMessage = "ShowMeSafeboxPassword"
const bootstrapSafeboxReopenCooldown = 10 * time.Second
const bootstrapSafeboxOpenMaxDistance int32 = worldruntime.ExchangeMaxDistance
const questFlagRewardRestrictedInfoMessage = "You cannot receive this quest reward."
const questFlagInsufficientGoldInfoMessage = "You do not have enough gold."
const questFlagInsufficientExperienceInfoMessage = "You do not have enough experience."
const questFlagInsufficientMaterialsInfoMessage = "You do not have the required items."
const questFlagRewardGoldOverflowInfoMessage = "You cannot carry any more gold."
const questFlagRewardExperienceOverflowInfoMessage = "You cannot gain any more experience."
const exchangePartnerMerchantBusyInfoMessage = "That player cannot trade right now."
const exchangeRequesterMerchantBusyInfoMessage = "You cannot trade while another trade window is open."
const exchangeRequesterGoldCarrierCapInfoMessage = "You have more than 2 Billion Yang. You cannot trade."
const exchangePartnerGoldCarrierCapInfoMessage = "The player has more than 2 Billion Yang. You cannot trade with him."
const exchangeFinalizeCheckSelfInfoMessage = "Not enough Yang or the item is not in place."
const exchangeFinalizeCheckOtherInfoMessage = "The other player does not have enough Yang or their item is not in place."
const exchangeFinalizeSpaceSelfInfoMessage = "There isn't enough space in your inventory."
const exchangeFinalizeSpaceOtherInfoMessage = "The other person has no space left in their inventory."
const exchangeFinalizeGoldOverflowSelfInfoMessage = questFlagRewardGoldOverflowInfoMessage
const exchangeFinalizeGoldOverflowOtherInfoMessage = "The other person cannot carry any more gold."
const exchangeFinalizeOtherInfoMessage = "Unknown error"
const exchangeFinalizeSuccessInfoMessageFormat = "The trade with %s has been successful."
const myShopGuestBuyTooFarInfoMessage = "You are too far away from the shop to buy something."
const myShopOpenArmorRequiredInfoMessage = "You must unequip your armor to open a private shop."
const myShopOpenCashItemInfoMessage = "Cash items cannot be sold in a private shop."
const myShopOpenEquippedItemInfoMessage = "Equipped items cannot be sold in a private shop."
const myShopOpenLockedItemInfoMessage = "Items currently in use cannot be sold in a private shop."
const myShopOpenGoldOverflowInfoMessage = "You cannot open a private shop because it would exceed 2 Billion Yang."
const myShopOpenShopBagVnum uint32 = 50200
const myShopOpenSilkBagVnum uint32 = 71049
const myShopBagUseBusyInfoMessage = "You cannot use a shop bag or silk bag while another trade window is open."
const myShopOpenPrivateShopCommandMessage = "OpenPrivateShop"

// myShopOpenBanwordInfoMessage lives in myshop_banword.go beside the bootstrap list.
const cubeAlreadyOpenInfoMessage = "The Build window is already open."
const cubeBusyShellInfoMessage = "You cannot build something while another trade/storeroom window is open."
const cubeMakeInsufficientMaterialsInfoMessage = "You do not have enough materials."
const cubeMakeFailedInfoMessage = "You have failed to craft the item."
const bootstrapCubeOpenDefaultNPCVnum uint32 = cubestore.BootstrapDefaultNPCVnum
const bootstrapSafeboxOpenMinSize uint8 = 1
const bootstrapSafeboxOpenMaxSize uint8 = 3
const bootstrapSafeboxCellsPerPage uint8 = 5
const bootstrapMallOpenMinSize uint8 = 1
const bootstrapMallOpenMaxSize uint8 = 3
const bootstrapMallCellsPerPage uint8 = 5
const bootstrapMapIndex uint32 = 1
const bootstrapShinsooYonganStartX int32 = 469300
const bootstrapShinsooYonganStartY int32 = 964200
const legacyFakeStubMkmkWarX int32 = 1000
const legacyFakeStubMkmkWarY int32 = 2000

var (
	ErrInvalidLegacyAddr                    = errors.New("invalid legacy addr")
	ErrInvalidPublicAddr                    = errors.New("invalid public addr")
	ErrInvalidVisibilityMode                = errors.New("invalid visibility mode")
	ErrInvalidVisibilityRadius              = errors.New("invalid visibility radius")
	ErrInvalidVisibilitySectorSize          = errors.New("invalid visibility sector size")
	ErrInteractionDefinitionsUnavailable    = errors.New("interaction definitions unavailable")
	ErrInteractionDefinitionExists          = errors.New("interaction definition already exists")
	ErrInteractionDefinitionNotFound        = errors.New("interaction definition not found")
	ErrInteractionDefinitionReferenced      = errors.New("interaction definition referenced by static actor")
	ErrContentBundleUnavailable             = errors.New("content bundle unavailable")
	ErrItemTemplateStoreRestoreLiveSessions = errors.New("item template store restore requires no live sessions")
	ErrCubeRecipeStoreRestoreLiveSessions   = errors.New("cube recipe store restore requires no live sessions")
	ErrAccountStoreRestoreLiveSessions      = errors.New("account store restore requires no live sessions")
	ErrLoginTicketStoreRestoreLiveSessions  = errors.New("login ticket store restore requires no live sessions")
	ErrQuestStateStoreRestoreLiveSessions   = errors.New("quest state store restore requires no live sessions")
	ErrStaticActorStoreRestoreLiveSessions  = errors.New("static actor store restore requires no live sessions")
	ErrInteractionStoreRestoreLiveSessions  = errors.New("interaction store restore requires no live sessions")
	ErrGroundItemStoreRestoreLiveSessions   = errors.New("ground item store restore requires no live sessions")
	ErrSafeboxStoreRestoreLiveSessions      = errors.New("safebox store restore requires no live sessions")

	refineConfirmRollMu       sync.Mutex
	refineConfirmRollOverride []int
	cubeMakeRollMu            sync.Mutex
	cubeMakeRollOverride      []int
)

// QueueRefineConfirmRollForTest appends one injected refine confirm roll in
// 1..100 for the next probability 1..99 confirm. Tests should restore via the
// returned cleanup so leftover injections cannot leak across cases.
func QueueRefineConfirmRollForTest(roll int) func() {
	refineConfirmRollMu.Lock()
	defer refineConfirmRollMu.Unlock()
	previous := append([]int(nil), refineConfirmRollOverride...)
	refineConfirmRollOverride = append(refineConfirmRollOverride, roll)
	return func() {
		refineConfirmRollMu.Lock()
		defer refineConfirmRollMu.Unlock()
		refineConfirmRollOverride = previous
	}
}

func takeRefineConfirmRoll() (int, bool) {
	refineConfirmRollMu.Lock()
	if len(refineConfirmRollOverride) > 0 {
		roll := refineConfirmRollOverride[0]
		refineConfirmRollOverride = append([]int(nil), refineConfirmRollOverride[1:]...)
		refineConfirmRollMu.Unlock()
		return roll, true
	}
	refineConfirmRollMu.Unlock()

	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return 0, false
	}
	return int(binary.BigEndian.Uint64(buf[:])%100) + 1, true
}

// QueueCubeMakeRollForTest appends one injected cube make roll in 1..100 for
// the next percent 1..99 craft. Tests should restore via the returned cleanup
// so leftover injections cannot leak across cases.
func QueueCubeMakeRollForTest(roll int) func() {
	cubeMakeRollMu.Lock()
	defer cubeMakeRollMu.Unlock()
	previous := append([]int(nil), cubeMakeRollOverride...)
	cubeMakeRollOverride = append(cubeMakeRollOverride, roll)
	return func() {
		cubeMakeRollMu.Lock()
		defer cubeMakeRollMu.Unlock()
		cubeMakeRollOverride = previous
	}
}

func takeCubeMakeRoll() (int, bool) {
	cubeMakeRollMu.Lock()
	if len(cubeMakeRollOverride) > 0 {
		roll := cubeMakeRollOverride[0]
		cubeMakeRollOverride = append([]int(nil), cubeMakeRollOverride[1:]...)
		cubeMakeRollMu.Unlock()
		return roll, true
	}
	cubeMakeRollMu.Unlock()

	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return 0, false
	}
	return int(binary.BigEndian.Uint64(buf[:])%100) + 1, true
}

type loginKeyGenerator func() (uint32, error)

type sharedWorldSessionRelocator func(mapIndex uint32, x int32, y int32) (RelocationPreview, bool)

type bootstrapTransferTrigger struct {
	SourceMapIndex uint32
	SourceX        int32
	SourceY        int32
	TargetMapIndex uint32
	TargetX        int32
	TargetY        int32
}

type ConnectedCharacterSnapshot = worldruntime.ConnectedCharacterSnapshot

type CharacterVisibilitySnapshot = worldruntime.CharacterVisibilitySnapshot

type MapOccupancySnapshot = worldruntime.MapOccupancySnapshot

type GroundItemSnapshot = worldruntime.GroundItemSnapshot

type StaticActorSnapshot = worldruntime.StaticActorSnapshot

type PositionSnapshot = worldruntime.PositionSnapshot

type SpawnLeashSnapshot = worldruntime.SpawnLeashSnapshot

type SpawnGroupLeashSnapshot struct {
	Actor StaticActorSnapshot `json:"actor"`
	SpawnLeashSnapshot
}

type SpawnGroupReturnStepSnapshot struct {
	Actor StaticActorSnapshot          `json:"actor"`
	Step  SpawnLeashReturnStepSnapshot `json:"step"`
}

type SpawnGroupPendingReturnStepSnapshot struct {
	EntityID    uint64                       `json:"entity_id"`
	ReadyAt     time.Time                    `json:"ready_at"`
	RemainingMs int64                        `json:"remaining_ms"`
	Actor       StaticActorSnapshot          `json:"actor"`
	Step        SpawnLeashReturnStepSnapshot `json:"step"`
}

type SpawnGroupPendingChaseStepSnapshot struct {
	EntityID    uint64                       `json:"entity_id"`
	ReadyAt     time.Time                    `json:"ready_at"`
	RemainingMs int64                        `json:"remaining_ms"`
	Actor       StaticActorSnapshot          `json:"actor"`
	Step        SpawnLeashReturnStepSnapshot `json:"step"`
}

type SpawnGroupPendingHomewardStepSnapshot struct {
	EntityID    uint64                       `json:"entity_id"`
	ReadyAt     time.Time                    `json:"ready_at"`
	RemainingMs int64                        `json:"remaining_ms"`
	Actor       StaticActorSnapshot          `json:"actor"`
	Step        SpawnLeashReturnStepSnapshot `json:"step"`
}

type SpawnLeashReturnStepSnapshot struct {
	SpawnLeashSnapshot
	Next     worldruntime.PositionSnapshot `json:"next"`
	Complete bool                          `json:"complete"`
}

type InteractionDefinition = interactionstore.Definition

type QuestFlagSnapshot = queststate.FlagSnapshot

type CharacterQuestStateSnapshot = queststate.CharacterSnapshot

type InteractableStaticActorVisibilitySnapshot struct {
	StaticActorSnapshot
	Preview           string `json:"preview,omitempty"`
	ResolutionFailure string `json:"resolution_failure,omitempty"`
}

type CharacterInteractionVisibilitySnapshot struct {
	ConnectedCharacterSnapshot
	VisibleInteractableStaticActors []InteractableStaticActorVisibilitySnapshot `json:"visible_interactable_static_actors"`
}

type InventoryItemSnapshot struct {
	ID     uint64 `json:"id"`
	Vnum   uint32 `json:"vnum"`
	Count  uint16 `json:"count"`
	Slot   uint16 `json:"slot"`
	Locked bool   `json:"locked,omitempty"`
}

type EquipmentItemSnapshot struct {
	ID        uint64 `json:"id"`
	Vnum      uint32 `json:"vnum"`
	Count     uint16 `json:"count"`
	EquipSlot string `json:"equip_slot"`
	Locked    bool   `json:"locked,omitempty"`
}

type QuickslotSnapshot struct {
	Position uint8 `json:"position"`
	Type     uint8 `json:"type"`
	Slot     uint8 `json:"slot"`
}

type CharacterInventorySnapshot struct {
	Name      string                  `json:"name"`
	Inventory []InventoryItemSnapshot `json:"inventory"`
}

type CharacterEquipmentSnapshot struct {
	Name      string                  `json:"name"`
	Equipment []EquipmentItemSnapshot `json:"equipment"`
}

type CharacterQuickslotsSnapshot struct {
	Name       string              `json:"name"`
	Quickslots []QuickslotSnapshot `json:"quickslots"`
}

type CharacterCurrencySnapshot struct {
	Name string `json:"name"`
	Gold uint64 `json:"gold"`
}

type CharacterPointsSnapshot struct {
	Name   string     `json:"name"`
	Points [255]int32 `json:"points"`
}

type StaticActorRespawnSnapshot struct {
	EntityID    uint64              `json:"entity_id"`
	ReadyAt     time.Time           `json:"ready_at"`
	RemainingMs int64               `json:"remaining_ms"`
	Actor       StaticActorSnapshot `json:"actor"`
}

const (
	staticActorInteractionFailureDefinitionNotFound            = "interaction_definition_not_found"
	staticActorInteractionFailureUnsupportedKind               = "unsupported_interaction_kind"
	staticActorInteractionFailureWarpDestinationInvalid        = "warp_destination_invalid"
	staticActorInteractionFailureWarpNotApplied                = "warp_not_applied"
	staticActorInteractionFailureQuestCurrentValueMismatch     = "quest_current_value_mismatch"
	staticActorInteractionFailureQuestInsufficientGold         = "quest_insufficient_gold"
	staticActorInteractionFailureQuestInsufficientExperience   = "quest_insufficient_experience"
	staticActorInteractionFailureQuestInsufficientMaterials    = "quest_insufficient_materials"
	staticActorInteractionFailureQuestRewardInventoryFull      = "quest_reward_inventory_full"
	staticActorInteractionFailureQuestRewardRestricted         = "quest_reward_restricted"
	staticActorInteractionFailureQuestRewardGoldOverflow       = "quest_reward_gold_overflow"
	staticActorInteractionFailureQuestRewardExperienceOverflow = "quest_reward_experience_overflow"
	staticActorInteractionCooldown                             = time.Second
)

type staticActorInteractionResolution struct {
	Accepted   bool
	Failure    string
	TargetVID  uint32
	Actor      StaticActorSnapshot
	Definition InteractionDefinition
	Delivery   *chatproto.ChatDeliveryPacket
}

type staticActorCombatTargetResolution struct {
	Accepted        bool
	Failure         string
	TargetVID       uint32
	SnapshotVersion uint64
	Actor           StaticActorSnapshot
	Packet          *combatproto.ServerTargetPacket
}

type staticActorCombatAttackResolution struct {
	Accepted                    bool
	Failure                     string
	ActiveTargetVID             uint32
	ActiveTargetSnapshotVersion uint64
	RequestedTargetVID          uint32
	Actor                       StaticActorSnapshot
	DeathReward                 worldruntime.StaticActorDeathReward
	Damage                      uint8
	Packet                      *combatproto.ServerTargetPacket
	Frames                      [][]byte
	SelfPostMutationFrames      [][]byte
	PeerPostMutationFrames      [][]byte
	ClearActiveTarget           bool
}

type merchantBuyContext struct {
	TargetVID  uint32
	Definition InteractionDefinition
}

type refineDialogPresentation struct {
	Pos        uint8
	Type       uint8
	SourceID   uint64
	SourceVnum uint32
	Cell       inventory.SlotIndex
	RefineInfo itemcatalog.RefineInfo
}

type RuntimeConfigSnapshot struct {
	LocalChannelID       uint8                     `json:"local_channel_id"`
	VisibilityMode       string                    `json:"visibility_mode"`
	VisibilityRadius     int32                     `json:"visibility_radius"`
	VisibilitySectorSize int32                     `json:"visibility_sector_size"`
	Persistence          PersistenceConfigSnapshot `json:"persistence"`
	Database             DatabaseConfigSnapshot    `json:"database"`
}

type PersistenceConfigSnapshot struct {
	LoginTicketStoreDir   string `json:"login_ticket_store_dir"`
	AccountStoreDir       string `json:"account_store_dir"`
	StaticActorStorePath  string `json:"static_actor_store_path"`
	InteractionStorePath  string `json:"interaction_store_path"`
	ItemTemplateStorePath string `json:"item_template_store_path"`
	QuestStateStorePath   string `json:"quest_state_store_path"`
	GroundItemStorePath   string `json:"ground_item_store_path"`
	SafeboxStorePath      string `json:"safebox_store_path"`
	CubeRecipeStorePath   string `json:"cube_recipe_store_path"`
}

type DatabaseConfigSnapshot struct {
	Configured    bool   `json:"configured"`
	Driver        string `json:"driver,omitempty"`
	DSNConfigured bool   `json:"dsn_configured"`
}

type PersistenceStatusSnapshot struct {
	OK                         bool                    `json:"ok"`
	LiveSelectedCharacterCount int                     `json:"live_selected_character_count"`
	AccountStore               AccountStoreStatus      `json:"account_store"`
	LoginTicketStore           LoginTicketStoreStatus  `json:"login_ticket_store"`
	ItemTemplateStore          ItemTemplateStoreStatus `json:"item_template_store"`
	StaticActorStore           StaticActorStoreStatus  `json:"static_actor_store"`
	InteractionStore           InteractionStoreStatus  `json:"interaction_store"`
	QuestStateStore            QuestStateStoreStatus   `json:"quest_state_store"`
	GroundItemStore            GroundItemStoreStatus   `json:"ground_item_store"`
	SafeboxStore               SafeboxStoreStatus      `json:"safebox_store"`
}

type AccountStoreStatus struct {
	Path                         string                       `json:"path"`
	Valid                        bool                         `json:"valid"`
	Summary                      accountstore.SnapshotSummary `json:"summary"`
	BackupManifest               BackupManifestStatus         `json:"backup_manifest"`
	RestoreBlockedByLiveSessions bool                         `json:"restore_blocked_by_live_sessions"`
	Error                        string                       `json:"error,omitempty"`
}

type LoginTicketStoreStatus struct {
	Path                         string                      `json:"path"`
	Valid                        bool                        `json:"valid"`
	Summary                      loginticket.SnapshotSummary `json:"summary"`
	BackupManifest               BackupManifestStatus        `json:"backup_manifest"`
	RestoreBlockedByLiveSessions bool                        `json:"restore_blocked_by_live_sessions"`
	Error                        string                      `json:"error,omitempty"`
}

type ItemTemplateStoreStatus struct {
	Path                         string                      `json:"path"`
	Valid                        bool                        `json:"valid"`
	Summary                      itemcatalog.SnapshotSummary `json:"summary"`
	BackupManifest               BackupManifestStatus        `json:"backup_manifest"`
	RestoreBlockedByLiveSessions bool                        `json:"restore_blocked_by_live_sessions"`
	Error                        string                      `json:"error,omitempty"`
}

type BackupManifestStatus struct {
	Present           bool   `json:"present"`
	Path              string `json:"path,omitempty"`
	Format            string `json:"format,omitempty"`
	FileCount         int    `json:"file_count,omitempty"`
	SnapshotSizeBytes int64  `json:"snapshot_size_bytes,omitempty"`
	ManifestSizeBytes int64  `json:"manifest_size_bytes,omitempty"`
	ManifestSHA256    string `json:"manifest_sha256,omitempty"`
}

type StaticActorStoreStatus struct {
	Path                         string                      `json:"path"`
	Valid                        bool                        `json:"valid"`
	Summary                      staticstore.SnapshotSummary `json:"summary"`
	BackupManifest               BackupManifestStatus        `json:"backup_manifest"`
	RestoreBlockedByLiveSessions bool                        `json:"restore_blocked_by_live_sessions"`
	Error                        string                      `json:"error,omitempty"`
}

type InteractionStoreStatus struct {
	Path                         string                           `json:"path"`
	Valid                        bool                             `json:"valid"`
	Summary                      interactionstore.SnapshotSummary `json:"summary"`
	BackupManifest               BackupManifestStatus             `json:"backup_manifest"`
	RestoreBlockedByLiveSessions bool                             `json:"restore_blocked_by_live_sessions"`
	Error                        string                           `json:"error,omitempty"`
}

type QuestStateStoreStatus struct {
	Path                         string                     `json:"path"`
	Valid                        bool                       `json:"valid"`
	Summary                      queststate.SnapshotSummary `json:"summary"`
	BackupManifest               BackupManifestStatus       `json:"backup_manifest"`
	RestoreBlockedByLiveSessions bool                       `json:"restore_blocked_by_live_sessions"`
	Error                        string                     `json:"error,omitempty"`
}

type GroundItemStoreStatus struct {
	Path                         string                                        `json:"path"`
	Valid                        bool                                          `json:"valid"`
	Summary                      worldruntime.DurableGroundItemSnapshotSummary `json:"summary"`
	BackupManifest               BackupManifestStatus                          `json:"backup_manifest"`
	RestoreBlockedByLiveSessions bool                                          `json:"restore_blocked_by_live_sessions"`
	Error                        string                                        `json:"error,omitempty"`
}

type SafeboxStoreStatus struct {
	Path                         string                       `json:"path"`
	Valid                        bool                         `json:"valid"`
	Summary                      safeboxstore.SnapshotSummary `json:"summary"`
	BackupManifest               BackupManifestStatus         `json:"backup_manifest"`
	RestoreBlockedByLiveSessions bool                         `json:"restore_blocked_by_live_sessions"`
	Error                        string                       `json:"error,omitempty"`
}

type MapOccupancyChange = worldruntime.MapOccupancyChange

type RelocationPreview = worldruntime.RelocationPreview

type gameRuntime struct {
	sessionFactory service.SessionFactory
	// testAfterItemUseCommit permits deterministic visibility-transition tests.
	testAfterItemUseCommit  func()
	sharedWorld             *sharedWorldRegistry
	config                  config.Service
	staticStore             staticstore.Store
	loginTicketStore        loginticket.Store
	accountStore            accountstore.Store
	characterRosterMu       sync.Mutex
	itemStore               itemcatalog.Store
	interactionStore        interactionstore.Store
	questStateStore         queststate.Store
	groundItemStore         worldruntime.GroundItemStore
	groundItemExporter      worldruntime.BootstrapGroundItemStateExporter
	groundItemPersistMu     sync.Mutex
	safeboxStore            safeboxstore.Store
	safeboxPersistMu        sync.Mutex
	mallStore               safeboxstore.MallStore
	mallPersistMu           sync.Mutex
	mallSeedMu              sync.Mutex
	mallSeedCells           map[string]map[uint8]inventory.ItemInstance
	beltSeedMu              sync.Mutex
	beltSeedCells           map[string]map[uint8]inventory.ItemInstance
	cubeStore               cubestore.Store
	cubeRecipes             cubestore.Snapshot
	cubeRecipesAuthored     bool
	itemTemplates           map[uint32]itemcatalog.Template
	itemTemplatesAuthored   bool
	liveCharacterMu         sync.RWMutex
	liveCharacterNextID     uint64
	liveCharactersByName    map[string]liveCharacterRegistration
	interactionDefinitionMu sync.RWMutex
	interactionDefinitions  map[string]interactionstore.Definition
	merchantStockMu         sync.Mutex
	merchantStock           map[merchantStockKey]merchantStockState
	questFlagGraphs         []contentbundle.QuestFlagGraph
	weightedDropMu          sync.RWMutex
	weightedDropEntries     map[string][]contentbundle.DropTableEntry
	questStateMu            sync.Mutex
	staticActorMu           sync.Mutex
	spawnReturnMu           sync.Mutex
	spawnReturnStepDueAt    map[uint64]time.Time
	spawnChaseMu            sync.Mutex
	spawnChaseStepDueAt     map[uint64]time.Time
	spawnHomewardMu         sync.Mutex
	spawnHomewardStepDueAt  map[uint64]time.Time
	spawnRoamMu             sync.Mutex
	spawnRoamStepDueAt      map[uint64]time.Time
	chaseSpeedMu            sync.Mutex
	chaseSpeeds             []spawnGroupChaseChangeSpeedDelivery
	homewardSpeedMu         sync.Mutex
	homewardSpeeds          []spawnGroupChaseChangeSpeedDelivery
	chaseMarkerMu           sync.Mutex
	chaseMarkers            []spawnGroupChaseTargetMarkerDelivery
	now                     func() time.Time
}

type merchantStockKey struct {
	ref  string
	slot uint16
}

type merchantStockState struct {
	remaining uint32
	deadline  time.Time
}

type spawnGroupChaseChangeSpeedDelivery struct {
	entityID uint64
	frame    []byte
}

type spawnGroupChaseTargetMarkerDelivery struct {
	entityID  uint64
	targetVID uint32
	frame     []byte
}

type liveCharacterStateSnapshot struct {
	Name       string
	Level      uint8
	Job        uint8
	RaceNum    uint16
	Empire     uint8
	Gold       uint64
	Points     [255]int32
	Inventory  []InventoryItemSnapshot
	Equipment  []EquipmentItemSnapshot
	Quickslots []QuickslotSnapshot
}

type liveCharacterStateSnapshotter func() (liveCharacterStateSnapshot, bool)
type liveCharacterCloner func() (loginticket.Character, bool)
type liveCharacterPersistedSnapshotApplier func(loginticket.Character) bool

type liveCharacterRegistration struct {
	id                     uint64
	login                  string
	snapshotter            liveCharacterStateSnapshotter
	cloneLiveCharacter     liveCharacterCloner
	applyPersistedSnapshot liveCharacterPersistedSnapshotApplier
}

func NewGameRuntime(cfg config.Service) (*gameRuntime, error) {
	if err := config.ValidateOpsConfig(cfg); err != nil {
		return nil, err
	}
	if err := config.ValidateDatabaseDriverAvailability(cfg); err != nil {
		return nil, err
	}
	return newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		cfg,
		loginticket.NewFileStore(serviceLoginTicketStoreDir(cfg)),
		accountstore.NewFileStore(serviceAccountStoreDir(cfg)),
		staticstore.NewFileStore(serviceStaticActorStorePath(cfg)),
		interactionstore.NewFileStore(serviceInteractionStorePath(cfg)),
		itemcatalog.NewFileStore(serviceItemTemplateStorePath(cfg)),
		nil,
	)
}

func (r *gameRuntime) SessionFactory() service.SessionFactory {
	if r == nil {
		return nil
	}
	return r.sessionFactory
}

func mallCharacterKey(login string, characterID uint32) string {
	return fmt.Sprintf("%s:%d", strings.TrimSpace(login), characterID)
}

func cloneMallItem(item inventory.ItemInstance) inventory.ItemInstance {
	cloned := item
	cloned.Sockets = item.CloneSockets()
	cloned.Attributes = item.CloneAttributes()
	return cloned
}

func cloneMallCells(cells map[uint8]inventory.ItemInstance) map[uint8]inventory.ItemInstance {
	if len(cells) == 0 {
		return make(map[uint8]inventory.ItemInstance)
	}
	cloned := make(map[uint8]inventory.ItemInstance, len(cells))
	for slot, item := range cells {
		cloned[slot] = cloneMallItem(item)
	}
	return cloned
}

// SeedMallCellsForTest installs same-account mall cells for lab /open_mall
// rematerialize, accepted MALL_CHECKOUT, and same-window mall ITEM_MOVE.
// When a durable mall FileStore is present the seed is written there so a later
// process restart rematerializes the same login + character id; cash-shop
// purchase, mall money, NPC mall open, and mall password change stay deferred.
func (r *gameRuntime) SeedMallCellsForTest(login string, characterID uint32, cells map[uint8]inventory.ItemInstance) {
	if r == nil {
		return
	}
	cloned := cloneMallCells(cells)
	r.mallSeedMu.Lock()
	if r.mallSeedCells == nil {
		r.mallSeedCells = make(map[string]map[uint8]inventory.ItemInstance)
	}
	key := mallCharacterKey(login, characterID)
	if len(cloned) == 0 {
		delete(r.mallSeedCells, key)
	} else {
		r.mallSeedCells[key] = cloned
	}
	r.mallSeedMu.Unlock()
	if r.mallStore == nil {
		return
	}
	r.mallPersistMu.Lock()
	defer r.mallPersistMu.Unlock()
	snapshot, err := safeboxstore.LoadMallOrEmpty(r.mallStore)
	if err != nil {
		return
	}
	next, err := safeboxstore.ReplaceMallCharacterCells(snapshot, login, characterID, cloned)
	if err != nil {
		return
	}
	_ = r.mallStore.Save(next)
}

func (r *gameRuntime) mallCellsForCharacter(login string, characterID uint32) map[uint8]inventory.ItemInstance {
	if r == nil {
		return make(map[uint8]inventory.ItemInstance)
	}
	if r.mallStore != nil {
		r.mallPersistMu.Lock()
		snapshot, err := safeboxstore.LoadMallOrEmpty(r.mallStore)
		r.mallPersistMu.Unlock()
		if err == nil {
			return cloneMallCells(safeboxstore.MallCharacterCells(snapshot, login, characterID))
		}
	}
	r.mallSeedMu.Lock()
	defer r.mallSeedMu.Unlock()
	return cloneMallCells(r.mallSeedCells[mallCharacterKey(login, characterID)])
}

// SeedBeltCellsForTest installs same-account belt cells for lab /open_belt
// rematerialize and same-window belt ITEM_MOVE. Belt stays session-local seed
// storage: no dedicated belt header, no durable FileStore, and no dragon-soul
// or ground movement. Closed-belt and death-floor ITEM_MOVE stay fail-closed.
func (r *gameRuntime) SeedBeltCellsForTest(login string, characterID uint32, cells map[uint8]inventory.ItemInstance) {
	if r == nil {
		return
	}
	cloned := cloneMallCells(cells)
	r.beltSeedMu.Lock()
	defer r.beltSeedMu.Unlock()
	if r.beltSeedCells == nil {
		r.beltSeedCells = make(map[string]map[uint8]inventory.ItemInstance)
	}
	key := mallCharacterKey(login, characterID)
	if len(cloned) == 0 {
		delete(r.beltSeedCells, key)
		return
	}
	r.beltSeedCells[key] = cloned
}

func (r *gameRuntime) beltCellsForCharacter(login string, characterID uint32) map[uint8]inventory.ItemInstance {
	if r == nil {
		return make(map[uint8]inventory.ItemInstance)
	}
	r.beltSeedMu.Lock()
	defer r.beltSeedMu.Unlock()
	return cloneMallCells(r.beltSeedCells[mallCharacterKey(login, characterID)])
}

func (r *gameRuntime) BroadcastNotice(message string) int {
	if r == nil || r.sharedWorld == nil {
		return 0
	}
	return r.sharedWorld.EnqueueSystemNotice(message)
}

// BroadcastNoticeForMap targets the same effective local map as world visibility.
// The unscoped BroadcastNotice remains bootstrap-global.
func (r *gameRuntime) BroadcastNoticeForMap(mapIndex uint32, message string) int {
	if r == nil || r.sharedWorld == nil {
		return 0
	}
	return r.sharedWorld.EnqueueSystemNoticeForMap(mapIndex, message)
}

func (r *gameRuntime) BroadcastNoticeForChannel(channelID uint8, message string) (int, bool) {
	if r == nil || r.sharedWorld == nil {
		return 0, false
	}
	return r.sharedWorld.EnqueueSystemNoticeForChannel(channelID, message)
}

func (r *gameRuntime) MigrationStatus() (dbmigrations.Plan, error) {
	if r != nil && strings.TrimSpace(r.config.DatabaseDriver) != "" {
		db, err := sql.Open(strings.TrimSpace(r.config.DatabaseDriver), strings.TrimSpace(r.config.DatabaseDSN))
		if err != nil {
			return dbmigrations.Plan{}, fmt.Errorf("%w: %v", config.ErrDatabaseDriverUnavailable, err)
		}
		defer db.Close()
		return dbmigrations.PlanUpToLatestFromSQLLedger(context.Background(), db)
	}
	return dbmigrations.PlanUpToLatest(nil)
}

func (r *gameRuntime) MigrationCatalogSummary() (dbmigrations.CatalogSummaryPayload, error) {
	return dbmigrations.BuiltInCatalogSummary()
}

func (r *gameRuntime) MigrationPlanToVersion(targetVersion int) (dbmigrations.Plan, error) {
	if r != nil && strings.TrimSpace(r.config.DatabaseDriver) != "" {
		db, err := sql.Open(strings.TrimSpace(r.config.DatabaseDriver), strings.TrimSpace(r.config.DatabaseDSN))
		if err != nil {
			return dbmigrations.Plan{}, fmt.Errorf("%w: %v", config.ErrDatabaseDriverUnavailable, err)
		}
		defer db.Close()
		return dbmigrations.PlanToVersionFromSQLLedger(context.Background(), db, targetVersion)
	}
	return dbmigrations.PlanToVersion(nil, targetVersion)
}

func (r *gameRuntime) MigrationPlanFromLedgerSnapshot(snapshot dbmigrations.LedgerSnapshot, targetVersion int) (dbmigrations.Plan, error) {
	return dbmigrations.PlanToVersionFromLedgerSnapshot(snapshot, targetVersion)
}

func (r *gameRuntime) MigrationLedgerSnapshot() (dbmigrations.LedgerSnapshot, error) {
	if r != nil && strings.TrimSpace(r.config.DatabaseDriver) != "" {
		db, err := sql.Open(strings.TrimSpace(r.config.DatabaseDriver), strings.TrimSpace(r.config.DatabaseDSN))
		if err != nil {
			return dbmigrations.LedgerSnapshot{}, fmt.Errorf("%w: %v", config.ErrDatabaseDriverUnavailable, err)
		}
		defer db.Close()
		return dbmigrations.LedgerSnapshotFromSQLLedger(context.Background(), db)
	}
	return dbmigrations.LedgerSnapshot{
		Format:  dbmigrations.LedgerSnapshotFormat,
		Entries: []dbmigrations.LedgerEntry{},
	}, nil
}

func (r *gameRuntime) PersistenceStatus() PersistenceStatusSnapshot {
	if r == nil {
		return PersistenceStatusSnapshot{}
	}
	liveSelectedCharacterCount := r.liveSelectedCharacterCount()
	accountStatus := r.accountStoreStatus(liveSelectedCharacterCount)
	loginTicketStatus := r.loginTicketStoreStatus(liveSelectedCharacterCount)
	itemTemplateStatus := r.itemTemplateStoreStatus(liveSelectedCharacterCount)
	staticActorStatus := r.staticActorStoreStatus(liveSelectedCharacterCount)
	interactionStatus := r.interactionStoreStatus(liveSelectedCharacterCount)
	questStateStatus := r.questStateStoreStatus(liveSelectedCharacterCount)
	groundItemStatus := r.groundItemStoreStatus()
	safeboxStatus := r.safeboxStoreStatus()
	return PersistenceStatusSnapshot{
		OK:                         accountStatus.Valid && loginTicketStatus.Valid && itemTemplateStatus.Valid && staticActorStatus.Valid && interactionStatus.Valid && questStateStatus.Valid && groundItemStatus.Valid && safeboxStatus.Valid,
		LiveSelectedCharacterCount: liveSelectedCharacterCount,
		AccountStore:               accountStatus,
		LoginTicketStore:           loginTicketStatus,
		ItemTemplateStore:          itemTemplateStatus,
		StaticActorStore:           staticActorStatus,
		InteractionStore:           interactionStatus,
		QuestStateStore:            questStateStatus,
		GroundItemStore:            groundItemStatus,
		SafeboxStore:               safeboxStatus,
	}
}

func (r *gameRuntime) accountStoreStatus(liveSelectedCharacterCount int) AccountStoreStatus {
	status := AccountStoreStatus{Path: accountStoreDir(nil)}
	if r != nil {
		status.Path = accountStoreDir(r.accountStore)
	}
	status.BackupManifest = accountBackupManifestStatus(status.Path)
	status.RestoreBlockedByLiveSessions = liveSelectedCharacterCount != 0
	summary, err := r.ValidateAccountStore()
	if err != nil {
		status.Error = err.Error()
		return status
	}
	status.Valid = true
	status.Summary = summary
	return status
}

func (r *gameRuntime) loginTicketStoreStatus(liveSelectedCharacterCount int) LoginTicketStoreStatus {
	status := LoginTicketStoreStatus{Path: loginTicketStoreDir(nil)}
	if r != nil {
		status.Path = loginTicketStoreDir(r.loginTicketStore)
	}
	status.BackupManifest = loginTicketBackupManifestStatus(status.Path)
	status.RestoreBlockedByLiveSessions = liveSelectedCharacterCount != 0
	summary, err := r.ValidateLoginTicketStore()
	if err != nil {
		status.Error = err.Error()
		return status
	}
	status.Valid = true
	status.Summary = summary
	return status
}

func (r *gameRuntime) itemTemplateStoreStatus(liveSelectedCharacterCount int) ItemTemplateStoreStatus {
	status := ItemTemplateStoreStatus{Path: itemTemplateStorePath(nil)}
	if r != nil {
		status.Path = itemTemplateStorePath(r.itemStore)
	}
	status.BackupManifest = itemTemplateBackupManifestStatus(status.Path)
	status.RestoreBlockedByLiveSessions = liveSelectedCharacterCount != 0
	summary, err := r.ValidateItemTemplateStore()
	if err != nil {
		status.Error = err.Error()
		return status
	}
	status.Valid = true
	status.Summary = summary
	return status
}

func (r *gameRuntime) staticActorStoreStatus(liveSelectedCharacterCount int) StaticActorStoreStatus {
	status := StaticActorStoreStatus{Path: staticActorStorePath(nil)}
	if r != nil {
		status.Path = staticActorStorePath(r.staticStore)
	}
	status.BackupManifest = staticActorBackupManifestStatus(status.Path)
	status.RestoreBlockedByLiveSessions = liveSelectedCharacterCount != 0
	summary, err := r.ValidateStaticActorStore()
	if err != nil {
		status.Error = err.Error()
		return status
	}
	status.Valid = true
	status.Summary = summary
	return status
}

func (r *gameRuntime) interactionStoreStatus(liveSelectedCharacterCount int) InteractionStoreStatus {
	status := InteractionStoreStatus{Path: interactionStorePath(nil)}
	if r != nil {
		status.Path = interactionStorePath(r.interactionStore)
	}
	status.BackupManifest = interactionBackupManifestStatus(status.Path)
	status.RestoreBlockedByLiveSessions = liveSelectedCharacterCount != 0
	summary, err := r.ValidateInteractionStore()
	if err != nil {
		status.Error = err.Error()
		return status
	}
	status.Valid = true
	status.Summary = summary
	return status
}

func (r *gameRuntime) questStateStoreStatus(liveSelectedCharacterCount int) QuestStateStoreStatus {
	status := QuestStateStoreStatus{Path: questStateStorePath(nil)}
	if r != nil {
		status.Path = questStateStorePath(r.questStateStore)
	}
	status.BackupManifest = questStateBackupManifestStatus(status.Path)
	status.RestoreBlockedByLiveSessions = liveSelectedCharacterCount != 0
	summary, err := r.ValidateQuestStateStore()
	if err != nil {
		status.Error = err.Error()
		return status
	}
	status.Valid = true
	status.Summary = summary
	return status
}

func (r *gameRuntime) groundItemStoreStatus() GroundItemStoreStatus {
	liveSelectedCharacterCount := 0
	if r != nil {
		liveSelectedCharacterCount = r.liveSelectedCharacterCount()
	}
	status := GroundItemStoreStatus{Path: groundItemStorePath(nil), Summary: worldruntime.DurableGroundItemSnapshotSummary{VIDs: []uint32{}}}
	if r != nil {
		status.Path = groundItemStorePath(r.groundItemStore)
	}
	status.BackupManifest = groundItemBackupManifestStatus(status.Path)
	status.RestoreBlockedByLiveSessions = liveSelectedCharacterCount != 0
	summary, err := r.ValidateGroundItemStore()
	if err != nil {
		status.Error = err.Error()
		return status
	}
	status.Valid = true
	status.Summary = summary
	return status
}

func (r *gameRuntime) safeboxStoreStatus() SafeboxStoreStatus {
	liveSelectedCharacterCount := 0
	if r != nil {
		liveSelectedCharacterCount = r.liveSelectedCharacterCount()
	}
	status := SafeboxStoreStatus{Path: safeboxStorePath(nil), Summary: safeboxstore.SnapshotSummary{Logins: []string{}, CharacterKeys: []string{}}}
	if r != nil {
		status.Path = safeboxStorePath(r.safeboxStore)
	}
	status.BackupManifest = safeboxBackupManifestStatus(status.Path)
	status.RestoreBlockedByLiveSessions = liveSelectedCharacterCount != 0
	summary, err := r.ValidateSafeboxStore()
	if err != nil {
		status.Error = err.Error()
		return status
	}
	status.Valid = true
	status.Summary = summary
	return status
}

func (r *gameRuntime) ValidateGroundItemStore() (worldruntime.DurableGroundItemSnapshotSummary, error) {
	if r == nil || r.groundItemStore == nil {
		return worldruntime.DurableGroundItemSnapshotSummary{VIDs: []uint32{}}, nil
	}
	if validator, ok := r.groundItemStore.(interface {
		Validate() (worldruntime.DurableGroundItemSnapshotSummary, error)
	}); ok {
		return validator.Validate()
	}
	snapshot, err := r.groundItemStore.Load()
	if err != nil {
		if errors.Is(err, worldruntime.ErrGroundItemSnapshotNotFound) {
			return worldruntime.DurableGroundItemSnapshotSummary{VIDs: []uint32{}}, nil
		}
		return worldruntime.DurableGroundItemSnapshotSummary{}, err
	}
	return worldruntime.SummarizeDurableGroundItemSnapshot(snapshot), nil
}

func (r *gameRuntime) ValidateAccountStore() (accountstore.SnapshotSummary, error) {
	if r == nil || r.accountStore == nil {
		return accountstore.SnapshotSummary{Logins: []string{}}, nil
	}
	validator, ok := r.accountStore.(interface {
		Validate() (accountstore.SnapshotSummary, error)
	})
	if !ok {
		return accountstore.SnapshotSummary{}, fmt.Errorf("account store validation is not supported")
	}
	return validator.Validate()
}

func (r *gameRuntime) CleanupAccountStoreCrashTempFiles() (accountstore.SnapshotSummary, error) {
	if r == nil || r.accountStore == nil {
		return accountstore.SnapshotSummary{Logins: []string{}}, nil
	}
	cleaner, ok := r.accountStore.(interface {
		CleanupCrashTempFiles() (accountstore.SnapshotSummary, error)
	})
	if !ok {
		return accountstore.SnapshotSummary{}, fmt.Errorf("account store crash temp cleanup is not supported")
	}
	return cleaner.CleanupCrashTempFiles()
}

func (r *gameRuntime) ValidateLoginTicketStore() (loginticket.SnapshotSummary, error) {
	if r == nil || r.loginTicketStore == nil {
		return loginticket.SnapshotSummary{Logins: []string{}, LoginKeys: []uint32{}}, nil
	}
	validator, ok := r.loginTicketStore.(interface {
		Validate() (loginticket.SnapshotSummary, error)
	})
	if !ok {
		return loginticket.SnapshotSummary{}, fmt.Errorf("login ticket store validation is not supported")
	}
	return validator.Validate()
}

func (r *gameRuntime) CleanupLoginTicketStoreCrashTempFiles() (loginticket.SnapshotSummary, error) {
	if r == nil || r.loginTicketStore == nil {
		return loginticket.SnapshotSummary{Logins: []string{}, LoginKeys: []uint32{}}, nil
	}
	cleaner, ok := r.loginTicketStore.(interface {
		CleanupCrashTempFiles() (loginticket.SnapshotSummary, error)
	})
	if !ok {
		return loginticket.SnapshotSummary{}, fmt.Errorf("login ticket store crash temp cleanup is not supported")
	}
	return cleaner.CleanupCrashTempFiles()
}

func (r *gameRuntime) PreviewLoginTicketStoreIssuedBefore(issuedBefore time.Time) (loginticket.IssuedBeforePreviewSummary, error) {
	if r == nil || r.loginTicketStore == nil {
		return loginticket.IssuedBeforePreviewSummary{
			IssuedBefore:   issuedBefore,
			StaleLogins:    []string{},
			StaleLoginKeys: []uint32{},
			Current:        loginticket.SnapshotSummary{Logins: []string{}, LoginKeys: []uint32{}},
		}, nil
	}
	previewer, ok := r.loginTicketStore.(interface {
		PreviewIssuedBefore(time.Time) (loginticket.IssuedBeforePreviewSummary, error)
	})
	if !ok {
		return loginticket.IssuedBeforePreviewSummary{}, fmt.Errorf("login ticket issued-before preview is not supported")
	}
	return previewer.PreviewIssuedBefore(issuedBefore)
}

func (r *gameRuntime) CleanupLoginTicketStoreIssuedBefore(issuedBefore time.Time) (loginticket.IssuedBeforeCleanupSummary, error) {
	if r == nil || r.loginTicketStore == nil {
		return loginticket.IssuedBeforeCleanupSummary{
			IssuedBefore:     issuedBefore,
			RemovedLogins:    []string{},
			RemovedLoginKeys: []uint32{},
			Remaining:        loginticket.SnapshotSummary{Logins: []string{}, LoginKeys: []uint32{}},
		}, nil
	}
	cleaner, ok := r.loginTicketStore.(interface {
		CleanupIssuedBefore(time.Time) (loginticket.IssuedBeforeCleanupSummary, error)
	})
	if !ok {
		return loginticket.IssuedBeforeCleanupSummary{}, fmt.Errorf("login ticket issued-before cleanup is not supported")
	}
	return cleaner.CleanupIssuedBefore(issuedBefore)
}

func (r *gameRuntime) ValidateItemTemplateStore() (itemcatalog.SnapshotSummary, error) {
	if r == nil || r.itemStore == nil {
		return itemcatalog.SnapshotSummary{Vnums: []uint32{}}, nil
	}
	validator, ok := r.itemStore.(interface {
		Validate() (itemcatalog.SnapshotSummary, error)
	})
	if !ok {
		return itemcatalog.SnapshotSummary{}, fmt.Errorf("item template store validation is not supported")
	}
	return validator.Validate()
}

func (r *gameRuntime) CleanupItemTemplateStoreCrashTempFiles() (itemcatalog.SnapshotSummary, error) {
	if r == nil || r.itemStore == nil {
		return itemcatalog.SnapshotSummary{Vnums: []uint32{}}, nil
	}
	cleaner, ok := r.itemStore.(interface {
		CleanupCrashTempFiles() (itemcatalog.SnapshotSummary, error)
	})
	if !ok {
		return itemcatalog.SnapshotSummary{}, fmt.Errorf("item template store crash temp cleanup is not supported")
	}
	return cleaner.CleanupCrashTempFiles()
}

func (r *gameRuntime) CleanupStaticActorStoreCrashTempFiles() (staticstore.SnapshotSummary, error) {
	if r == nil || r.staticStore == nil {
		return staticstore.SnapshotSummary{ActorIDs: []uint64{}, ActorNames: []string{}}, nil
	}
	cleaner, ok := r.staticStore.(interface {
		CleanupCrashTempFiles() (staticstore.SnapshotSummary, error)
	})
	if !ok {
		return staticstore.SnapshotSummary{}, fmt.Errorf("static actor store crash temp cleanup is not supported")
	}
	r.staticActorMu.Lock()
	defer r.staticActorMu.Unlock()
	return cleaner.CleanupCrashTempFiles()
}

func (r *gameRuntime) CleanupInteractionStoreCrashTempFiles() (interactionstore.SnapshotSummary, error) {
	if r == nil || r.interactionStore == nil {
		return interactionstore.SnapshotSummary{DefinitionKeys: []string{}}, nil
	}
	cleaner, ok := r.interactionStore.(interface {
		CleanupCrashTempFiles() (interactionstore.SnapshotSummary, error)
	})
	if !ok {
		return interactionstore.SnapshotSummary{}, fmt.Errorf("interaction store crash temp cleanup is not supported")
	}
	r.interactionDefinitionMu.Lock()
	defer r.interactionDefinitionMu.Unlock()
	return cleaner.CleanupCrashTempFiles()
}

func (r *gameRuntime) CleanupQuestStateStoreCrashTempFiles() (queststate.SnapshotSummary, error) {
	if r == nil || r.questStateStore == nil {
		return queststate.SnapshotSummary{Characters: []string{}, QuestRefs: []string{}, FlagKeys: []string{}}, nil
	}
	cleaner, ok := r.questStateStore.(interface {
		CleanupCrashTempFiles() (queststate.SnapshotSummary, error)
	})
	if !ok {
		return queststate.SnapshotSummary{}, fmt.Errorf("quest state store crash temp cleanup is not supported")
	}
	r.questStateMu.Lock()
	defer r.questStateMu.Unlock()
	return cleaner.CleanupCrashTempFiles()
}

func (r *gameRuntime) ApplyQuestStateTransition(transition queststate.Transition) (queststate.TransitionApplyResult, error) {
	if r == nil || r.questStateStore == nil {
		return queststate.TransitionApplyResult{}, fmt.Errorf("quest state transition is not supported")
	}
	applier, ok := r.questStateStore.(interface {
		ApplyTransition(queststate.Transition) (queststate.TransitionApplyResult, error)
	})
	if !ok {
		return queststate.TransitionApplyResult{}, fmt.Errorf("quest state transition is not supported")
	}
	r.questStateMu.Lock()
	defer r.questStateMu.Unlock()
	return applier.ApplyTransition(transition)
}

func (r *gameRuntime) PreviewQuestStateTransition(transition queststate.Transition) (queststate.TransitionApplyResult, error) {
	if r == nil || r.questStateStore == nil {
		return queststate.TransitionApplyResult{}, fmt.Errorf("quest state transition preview is not supported")
	}
	previewer, ok := r.questStateStore.(interface {
		PreviewTransition(queststate.Transition) (queststate.TransitionApplyResult, error)
	})
	if !ok {
		return queststate.TransitionApplyResult{}, fmt.Errorf("quest state transition preview is not supported")
	}
	r.questStateMu.Lock()
	defer r.questStateMu.Unlock()
	return previewer.PreviewTransition(transition)
}

func (r *gameRuntime) QuestStateOverview() (queststate.Overview, error) {
	if r == nil || r.questStateStore == nil {
		return queststate.Overview{QuestRefs: []string{}}, nil
	}
	r.questStateMu.Lock()
	defer r.questStateMu.Unlock()
	snapshot, err := r.questStateStore.Load()
	if err != nil {
		if errors.Is(err, queststate.ErrSnapshotNotFound) {
			return queststate.OverviewSnapshot(queststate.Snapshot{Flags: []queststate.Flag{}})
		}
		return queststate.Overview{}, err
	}
	return queststate.OverviewSnapshot(snapshot)
}

func (r *gameRuntime) QuestState(character string) (CharacterQuestStateSnapshot, bool, error) {
	character = strings.TrimSpace(character)
	if r == nil || r.questStateStore == nil || character == "" {
		return CharacterQuestStateSnapshot{}, false, nil
	}
	r.questStateMu.Lock()
	defer r.questStateMu.Unlock()
	snapshot, err := r.questStateStore.Load()
	if err != nil {
		if errors.Is(err, queststate.ErrSnapshotNotFound) {
			return CharacterQuestStateSnapshot{}, false, nil
		}
		return CharacterQuestStateSnapshot{}, false, err
	}
	return queststate.CharacterSnapshotFor(snapshot, character)
}

func (r *gameRuntime) QuestStateByQuest(questRef string) (queststate.QuestSnapshot, bool, error) {
	questRef = strings.TrimSpace(questRef)
	if r == nil || r.questStateStore == nil || questRef == "" {
		return queststate.QuestSnapshot{}, false, nil
	}
	r.questStateMu.Lock()
	defer r.questStateMu.Unlock()
	snapshot, err := r.questStateStore.Load()
	if err != nil {
		if errors.Is(err, queststate.ErrSnapshotNotFound) {
			return queststate.QuestSnapshot{}, false, nil
		}
		return queststate.QuestSnapshot{}, false, err
	}
	return queststate.QuestSnapshotFor(snapshot, questRef)
}

func (r *gameRuntime) QuestStateFlag(character string, questRef string, flagName string) (queststate.Flag, bool, error) {
	character = strings.TrimSpace(character)
	questRef = strings.TrimSpace(questRef)
	flagName = strings.TrimSpace(flagName)
	if r == nil || r.questStateStore == nil || character == "" || questRef == "" || flagName == "" {
		return queststate.Flag{}, false, nil
	}
	r.questStateMu.Lock()
	defer r.questStateMu.Unlock()
	snapshot, err := r.questStateStore.Load()
	if err != nil {
		if errors.Is(err, queststate.ErrSnapshotNotFound) {
			return queststate.Flag{}, false, nil
		}
		return queststate.Flag{}, false, err
	}
	return queststate.ExactFlag(snapshot, character, questRef, flagName)
}

func (r *gameRuntime) ValidateStaticActorStore() (staticstore.SnapshotSummary, error) {
	if r == nil || r.staticStore == nil {
		return staticstore.SnapshotSummary{ActorIDs: []uint64{}, ActorNames: []string{}}, nil
	}
	validator, ok := r.staticStore.(interface {
		Validate() (staticstore.SnapshotSummary, error)
	})
	if !ok {
		return staticstore.SnapshotSummary{}, fmt.Errorf("static actor store validation is not supported")
	}
	return validator.Validate()
}

func (r *gameRuntime) BackupStaticActorStore(dstDir string) (staticstore.SnapshotSummary, error) {
	if r == nil || r.staticStore == nil {
		return staticstore.SnapshotSummary{ActorIDs: []uint64{}, ActorNames: []string{}}, nil
	}
	backer, ok := r.staticStore.(interface {
		BackupTo(string) error
		ValidateBackupFrom(string) (staticstore.SnapshotSummary, error)
	})
	if !ok {
		return staticstore.SnapshotSummary{}, fmt.Errorf("static actor store backup is not supported")
	}
	r.staticActorMu.Lock()
	defer r.staticActorMu.Unlock()
	if err := backer.BackupTo(dstDir); err != nil {
		return staticstore.SnapshotSummary{}, err
	}
	return backer.ValidateBackupFrom(dstDir)
}

func (r *gameRuntime) ValidateStaticActorStoreBackup(srcDir string) (staticstore.SnapshotSummary, error) {
	if r == nil || r.staticStore == nil {
		return staticstore.SnapshotSummary{ActorIDs: []uint64{}, ActorNames: []string{}}, nil
	}
	validator, ok := r.staticStore.(interface {
		ValidateBackupFrom(string) (staticstore.SnapshotSummary, error)
	})
	if !ok {
		return staticstore.SnapshotSummary{}, fmt.Errorf("static actor store backup validation is not supported")
	}
	r.staticActorMu.Lock()
	defer r.staticActorMu.Unlock()
	return validator.ValidateBackupFrom(srcDir)
}

func (r *gameRuntime) RestoreStaticActorStore(srcDir string) (staticstore.SnapshotSummary, error) {
	if r == nil || r.staticStore == nil {
		return staticstore.SnapshotSummary{ActorIDs: []uint64{}, ActorNames: []string{}}, nil
	}
	restorer, ok := r.staticStore.(interface {
		RestoreFrom(string) error
		Validate() (staticstore.SnapshotSummary, error)
		Load() (staticstore.Snapshot, error)
	})
	if !ok {
		return staticstore.SnapshotSummary{}, fmt.Errorf("static actor store restore is not supported")
	}
	r.liveCharacterMu.Lock()
	defer r.liveCharacterMu.Unlock()
	if len(r.liveCharactersByName) != 0 {
		return staticstore.SnapshotSummary{}, ErrStaticActorStoreRestoreLiveSessions
	}
	r.staticActorMu.Lock()
	defer r.staticActorMu.Unlock()
	if err := restorer.RestoreFrom(srcDir); err != nil {
		return staticstore.SnapshotSummary{}, err
	}
	if err := r.reloadPersistedStaticActorsLocked(); err != nil {
		return staticstore.SnapshotSummary{}, err
	}
	return restorer.Validate()
}

func (r *gameRuntime) reloadPersistedStaticActorsLocked() error {
	if r == nil || r.sharedWorld == nil {
		return nil
	}
	previousActors := r.StaticActors()
	for _, actor := range previousActors {
		if _, ok := r.sharedWorld.entities.RemoveStaticActor(actor.EntityID); !ok {
			return fmt.Errorf("%w: clear live static actors before restore", ErrContentBundleUnavailable)
		}
		r.sharedWorld.mu.Lock()
		r.sharedWorld.clearStaticActorCombatStateLocked(actor.EntityID)
		r.sharedWorld.mu.Unlock()
		r.clearSpawnGroupReturnStep(actor.EntityID)
		r.clearSpawnGroupChaseStep(actor.EntityID)
		r.clearSpawnGroupHomewardStep(actor.EntityID)
		r.clearSpawnGroupRoamStep(actor.EntityID)
	}
	if err := r.loadPersistedStaticActors(); err != nil {
		return err
	}
	r.pruneSpawnGroupReturnStepSchedules()
	r.pruneSpawnGroupChaseStepSchedules()
	r.pruneSpawnGroupHomewardStepSchedules()
	return nil
}

func (r *gameRuntime) BackupInteractionStore(dstDir string) (interactionstore.SnapshotSummary, error) {
	if r == nil || r.interactionStore == nil {
		return interactionstore.SnapshotSummary{DefinitionKeys: []string{}}, nil
	}
	backer, ok := r.interactionStore.(interface {
		BackupTo(string) error
		ValidateBackupFrom(string) (interactionstore.SnapshotSummary, error)
	})
	if !ok {
		return interactionstore.SnapshotSummary{}, fmt.Errorf("interaction store backup is not supported")
	}
	r.interactionDefinitionMu.Lock()
	defer r.interactionDefinitionMu.Unlock()
	if err := backer.BackupTo(dstDir); err != nil {
		return interactionstore.SnapshotSummary{}, err
	}
	return backer.ValidateBackupFrom(dstDir)
}

func (r *gameRuntime) ValidateInteractionStoreBackup(srcDir string) (interactionstore.SnapshotSummary, error) {
	if r == nil || r.interactionStore == nil {
		return interactionstore.SnapshotSummary{DefinitionKeys: []string{}}, nil
	}
	validator, ok := r.interactionStore.(interface {
		ValidateBackupFrom(string) (interactionstore.SnapshotSummary, error)
	})
	if !ok {
		return interactionstore.SnapshotSummary{}, fmt.Errorf("interaction store backup validation is not supported")
	}
	r.interactionDefinitionMu.Lock()
	defer r.interactionDefinitionMu.Unlock()
	return validator.ValidateBackupFrom(srcDir)
}

func (r *gameRuntime) RestoreInteractionStore(srcDir string) (interactionstore.SnapshotSummary, error) {
	if r == nil || r.interactionStore == nil {
		return interactionstore.SnapshotSummary{DefinitionKeys: []string{}}, nil
	}
	restorer, ok := r.interactionStore.(interface {
		RestoreFrom(string) error
		Validate() (interactionstore.SnapshotSummary, error)
	})
	if !ok {
		return interactionstore.SnapshotSummary{}, fmt.Errorf("interaction store restore is not supported")
	}
	r.liveCharacterMu.Lock()
	defer r.liveCharacterMu.Unlock()
	if len(r.liveCharactersByName) != 0 {
		return interactionstore.SnapshotSummary{}, ErrInteractionStoreRestoreLiveSessions
	}
	r.interactionDefinitionMu.Lock()
	defer r.interactionDefinitionMu.Unlock()
	if err := restorer.RestoreFrom(srcDir); err != nil {
		return interactionstore.SnapshotSummary{}, err
	}
	if err := r.reloadPersistedInteractionDefinitionsLocked(); err != nil {
		return interactionstore.SnapshotSummary{}, err
	}
	return restorer.Validate()
}

func (r *gameRuntime) reloadPersistedInteractionDefinitionsLocked() error {
	if r == nil || r.interactionStore == nil {
		return nil
	}
	snapshot, err := r.interactionStore.Load()
	if err != nil {
		if errors.Is(err, interactionstore.ErrSnapshotNotFound) {
			r.interactionDefinitions = nil
			return nil
		}
		return err
	}
	if err := r.validateInteractionDefinitions(snapshot); err != nil {
		return err
	}
	r.interactionDefinitions = buildInteractionDefinitionIndex(snapshot)
	return nil
}

func (r *gameRuntime) ValidateInteractionStore() (interactionstore.SnapshotSummary, error) {
	if r == nil || r.interactionStore == nil {
		return interactionstore.SnapshotSummary{DefinitionKeys: []string{}}, nil
	}
	validator, ok := r.interactionStore.(interface {
		Validate() (interactionstore.SnapshotSummary, error)
	})
	if !ok {
		return interactionstore.SnapshotSummary{}, fmt.Errorf("interaction store validation is not supported")
	}
	return validator.Validate()
}

func (r *gameRuntime) ValidateQuestStateStore() (queststate.SnapshotSummary, error) {
	if r == nil || r.questStateStore == nil {
		return queststate.SnapshotSummary{Characters: []string{}, QuestRefs: []string{}, FlagKeys: []string{}}, nil
	}
	validator, ok := r.questStateStore.(interface {
		Validate() (queststate.SnapshotSummary, error)
	})
	if !ok {
		return queststate.SnapshotSummary{}, fmt.Errorf("quest state store validation is not supported")
	}
	r.questStateMu.Lock()
	defer r.questStateMu.Unlock()
	return validator.Validate()
}

func (r *gameRuntime) BackupQuestStateStore(dstDir string) (queststate.SnapshotSummary, error) {
	if r == nil || r.questStateStore == nil {
		return queststate.SnapshotSummary{Characters: []string{}, QuestRefs: []string{}, FlagKeys: []string{}}, nil
	}
	backer, ok := r.questStateStore.(interface {
		BackupTo(string) error
		ValidateBackupFrom(string) (queststate.SnapshotSummary, error)
	})
	if !ok {
		return queststate.SnapshotSummary{}, fmt.Errorf("quest state store backup is not supported")
	}
	r.questStateMu.Lock()
	defer r.questStateMu.Unlock()
	if err := backer.BackupTo(dstDir); err != nil {
		return queststate.SnapshotSummary{}, err
	}
	return backer.ValidateBackupFrom(dstDir)
}

func (r *gameRuntime) ValidateQuestStateStoreBackup(srcDir string) (queststate.SnapshotSummary, error) {
	if r == nil || r.questStateStore == nil {
		return queststate.SnapshotSummary{Characters: []string{}, QuestRefs: []string{}, FlagKeys: []string{}}, nil
	}
	validator, ok := r.questStateStore.(interface {
		ValidateBackupFrom(string) (queststate.SnapshotSummary, error)
	})
	if !ok {
		return queststate.SnapshotSummary{}, fmt.Errorf("quest state store backup validation is not supported")
	}
	r.questStateMu.Lock()
	defer r.questStateMu.Unlock()
	return validator.ValidateBackupFrom(srcDir)
}

func (r *gameRuntime) RestoreQuestStateStore(srcDir string) (queststate.SnapshotSummary, error) {
	if r == nil || r.questStateStore == nil {
		return queststate.SnapshotSummary{Characters: []string{}, QuestRefs: []string{}, FlagKeys: []string{}}, nil
	}
	restorer, ok := r.questStateStore.(interface {
		RestoreFrom(string) error
		Validate() (queststate.SnapshotSummary, error)
	})
	if !ok {
		return queststate.SnapshotSummary{}, fmt.Errorf("quest state store restore is not supported")
	}
	r.liveCharacterMu.Lock()
	defer r.liveCharacterMu.Unlock()
	if len(r.liveCharactersByName) != 0 {
		return queststate.SnapshotSummary{}, ErrQuestStateStoreRestoreLiveSessions
	}
	r.questStateMu.Lock()
	defer r.questStateMu.Unlock()
	if err := restorer.RestoreFrom(srcDir); err != nil {
		return queststate.SnapshotSummary{}, err
	}
	return restorer.Validate()
}

func (r *gameRuntime) CleanupGroundItemStoreCrashTempFiles() (worldruntime.DurableGroundItemSnapshotSummary, error) {
	if r == nil || r.groundItemStore == nil {
		return worldruntime.DurableGroundItemSnapshotSummary{VIDs: []uint32{}}, nil
	}
	cleaner, ok := r.groundItemStore.(interface {
		CleanupCrashTempFiles() (worldruntime.DurableGroundItemSnapshotSummary, error)
	})
	if !ok {
		return worldruntime.DurableGroundItemSnapshotSummary{}, fmt.Errorf("ground item store crash temp cleanup is not supported")
	}
	r.groundItemPersistMu.Lock()
	defer r.groundItemPersistMu.Unlock()
	return cleaner.CleanupCrashTempFiles()
}

func (r *gameRuntime) BackupGroundItemStore(dstDir string) (worldruntime.DurableGroundItemSnapshotSummary, error) {
	if r == nil || r.groundItemStore == nil {
		return worldruntime.DurableGroundItemSnapshotSummary{VIDs: []uint32{}}, nil
	}
	backer, ok := r.groundItemStore.(interface {
		BackupTo(string) error
		ValidateBackupFrom(string) (worldruntime.DurableGroundItemSnapshotSummary, error)
	})
	if !ok {
		return worldruntime.DurableGroundItemSnapshotSummary{}, fmt.Errorf("ground item store backup is not supported")
	}
	r.groundItemPersistMu.Lock()
	defer r.groundItemPersistMu.Unlock()
	if err := backer.BackupTo(dstDir); err != nil {
		return worldruntime.DurableGroundItemSnapshotSummary{}, err
	}
	return backer.ValidateBackupFrom(dstDir)
}

func (r *gameRuntime) ValidateGroundItemStoreBackup(srcDir string) (worldruntime.DurableGroundItemSnapshotSummary, error) {
	if r == nil || r.groundItemStore == nil {
		return worldruntime.DurableGroundItemSnapshotSummary{VIDs: []uint32{}}, nil
	}
	validator, ok := r.groundItemStore.(interface {
		ValidateBackupFrom(string) (worldruntime.DurableGroundItemSnapshotSummary, error)
	})
	if !ok {
		return worldruntime.DurableGroundItemSnapshotSummary{}, fmt.Errorf("ground item store backup validation is not supported")
	}
	r.groundItemPersistMu.Lock()
	defer r.groundItemPersistMu.Unlock()
	return validator.ValidateBackupFrom(srcDir)
}

func (r *gameRuntime) RestoreGroundItemStore(srcDir string) (worldruntime.DurableGroundItemSnapshotSummary, error) {
	if r == nil || r.groundItemStore == nil {
		return worldruntime.DurableGroundItemSnapshotSummary{VIDs: []uint32{}}, nil
	}
	restorer, ok := r.groundItemStore.(interface {
		RestoreFrom(string) error
		Validate() (worldruntime.DurableGroundItemSnapshotSummary, error)
		Load() (worldruntime.DurableGroundItemSnapshot, error)
	})
	if !ok {
		return worldruntime.DurableGroundItemSnapshotSummary{}, fmt.Errorf("ground item store restore is not supported")
	}
	r.liveCharacterMu.Lock()
	defer r.liveCharacterMu.Unlock()
	if len(r.liveCharactersByName) != 0 {
		return worldruntime.DurableGroundItemSnapshotSummary{}, ErrGroundItemStoreRestoreLiveSessions
	}
	r.groundItemPersistMu.Lock()
	defer r.groundItemPersistMu.Unlock()
	if err := restorer.RestoreFrom(srcDir); err != nil {
		return worldruntime.DurableGroundItemSnapshotSummary{}, err
	}
	if err := r.rematerializeGroundItemsAfterRestoreLocked(restorer); err != nil {
		return worldruntime.DurableGroundItemSnapshotSummary{}, err
	}
	return restorer.Validate()
}

func (r *gameRuntime) ValidateSafeboxStore() (safeboxstore.SnapshotSummary, error) {
	if r == nil || r.safeboxStore == nil {
		return safeboxstore.SnapshotSummary{Logins: []string{}, CharacterKeys: []string{}}, nil
	}
	if validator, ok := r.safeboxStore.(interface {
		Validate() (safeboxstore.SnapshotSummary, error)
	}); ok {
		r.safeboxPersistMu.Lock()
		defer r.safeboxPersistMu.Unlock()
		return validator.Validate()
	}
	snapshot, err := r.safeboxStore.Load()
	if err != nil {
		if errors.Is(err, safeboxstore.ErrSnapshotNotFound) {
			return safeboxstore.SnapshotSummary{Logins: []string{}, CharacterKeys: []string{}}, nil
		}
		return safeboxstore.SnapshotSummary{}, err
	}
	return safeboxstore.SummarizeSnapshot(snapshot)
}

func (r *gameRuntime) CleanupSafeboxStoreCrashTempFiles() (safeboxstore.SnapshotSummary, error) {
	if r == nil || r.safeboxStore == nil {
		return safeboxstore.SnapshotSummary{Logins: []string{}, CharacterKeys: []string{}}, nil
	}
	cleaner, ok := r.safeboxStore.(interface {
		CleanupCrashTempFiles() (safeboxstore.SnapshotSummary, error)
	})
	if !ok {
		return safeboxstore.SnapshotSummary{}, fmt.Errorf("safebox store crash temp cleanup is not supported")
	}
	r.safeboxPersistMu.Lock()
	defer r.safeboxPersistMu.Unlock()
	return cleaner.CleanupCrashTempFiles()
}

func (r *gameRuntime) BackupSafeboxStore(dstDir string) (safeboxstore.SnapshotSummary, error) {
	if r == nil || r.safeboxStore == nil {
		return safeboxstore.SnapshotSummary{Logins: []string{}, CharacterKeys: []string{}}, nil
	}
	backer, ok := r.safeboxStore.(interface {
		BackupTo(string) error
		ValidateBackupFrom(string) (safeboxstore.SnapshotSummary, error)
	})
	if !ok {
		return safeboxstore.SnapshotSummary{}, fmt.Errorf("safebox store backup is not supported")
	}
	r.safeboxPersistMu.Lock()
	defer r.safeboxPersistMu.Unlock()
	if err := backer.BackupTo(dstDir); err != nil {
		return safeboxstore.SnapshotSummary{}, err
	}
	return backer.ValidateBackupFrom(dstDir)
}

func (r *gameRuntime) ValidateSafeboxStoreBackup(srcDir string) (safeboxstore.SnapshotSummary, error) {
	if r == nil || r.safeboxStore == nil {
		return safeboxstore.SnapshotSummary{Logins: []string{}, CharacterKeys: []string{}}, nil
	}
	validator, ok := r.safeboxStore.(interface {
		ValidateBackupFrom(string) (safeboxstore.SnapshotSummary, error)
	})
	if !ok {
		return safeboxstore.SnapshotSummary{}, fmt.Errorf("safebox store backup validation is not supported")
	}
	r.safeboxPersistMu.Lock()
	defer r.safeboxPersistMu.Unlock()
	return validator.ValidateBackupFrom(srcDir)
}

func (r *gameRuntime) RestoreSafeboxStore(srcDir string) (safeboxstore.SnapshotSummary, error) {
	if r == nil || r.safeboxStore == nil {
		return safeboxstore.SnapshotSummary{Logins: []string{}, CharacterKeys: []string{}}, nil
	}
	restorer, ok := r.safeboxStore.(interface {
		RestoreFrom(string) error
		Validate() (safeboxstore.SnapshotSummary, error)
	})
	if !ok {
		return safeboxstore.SnapshotSummary{}, fmt.Errorf("safebox store restore is not supported")
	}
	r.liveCharacterMu.Lock()
	defer r.liveCharacterMu.Unlock()
	if len(r.liveCharactersByName) != 0 {
		return safeboxstore.SnapshotSummary{}, ErrSafeboxStoreRestoreLiveSessions
	}
	r.safeboxPersistMu.Lock()
	defer r.safeboxPersistMu.Unlock()
	if err := restorer.RestoreFrom(srcDir); err != nil {
		return safeboxstore.SnapshotSummary{}, err
	}
	return restorer.Validate()
}

func (r *gameRuntime) rematerializeGroundItemsAfterRestoreLocked(loader interface {
	Load() (worldruntime.DurableGroundItemSnapshot, error)
}) error {
	if r == nil || r.sharedWorld == nil || loader == nil {
		return nil
	}
	r.sharedWorld.ClearPersistedGroundItems()
	snapshot, err := loader.Load()
	if err != nil {
		if errors.Is(err, worldruntime.ErrGroundItemSnapshotNotFound) {
			return nil
		}
		return err
	}
	now := time.Now()
	if r.now != nil {
		now = r.now()
	}
	filtered := worldruntime.FilterDurableGroundItemSnapshotForRestore(snapshot, now)
	if err := r.sharedWorld.RestorePersistedGroundItems(filtered.GroundItems); err != nil {
		return err
	}
	live := r.sharedWorld.DurableGroundItemSnapshot()
	if err := r.groundItemStore.Save(live); err != nil {
		return err
	}
	// Save clears a restored manifest; rewrite it against the filtered live set.
	if refresher, ok := r.groundItemStore.(interface {
		RefreshActiveBackupManifest() error
	}); ok {
		return refresher.RefreshActiveBackupManifest()
	}
	return nil
}

func (r *gameRuntime) BackupItemTemplateStore(dstDir string) (itemcatalog.SnapshotSummary, error) {
	if r == nil || r.itemStore == nil {
		return itemcatalog.SnapshotSummary{Vnums: []uint32{}}, nil
	}
	backer, ok := r.itemStore.(interface {
		BackupTo(string) error
		ValidateBackupFrom(string) (itemcatalog.SnapshotSummary, error)
	})
	if !ok {
		return itemcatalog.SnapshotSummary{}, fmt.Errorf("item template store backup is not supported")
	}
	if err := backer.BackupTo(dstDir); err != nil {
		return itemcatalog.SnapshotSummary{}, err
	}
	return backer.ValidateBackupFrom(dstDir)
}

func (r *gameRuntime) ValidateItemTemplateStoreBackup(srcDir string) (itemcatalog.SnapshotSummary, error) {
	if r == nil || r.itemStore == nil {
		return itemcatalog.SnapshotSummary{Vnums: []uint32{}}, nil
	}
	validator, ok := r.itemStore.(interface {
		ValidateBackupFrom(string) (itemcatalog.SnapshotSummary, error)
	})
	if !ok {
		return itemcatalog.SnapshotSummary{}, fmt.Errorf("item template store backup validation is not supported")
	}
	return validator.ValidateBackupFrom(srcDir)
}

func (r *gameRuntime) RestoreItemTemplateStore(srcDir string) (itemcatalog.SnapshotSummary, error) {
	if r == nil || r.itemStore == nil {
		return itemcatalog.SnapshotSummary{Vnums: []uint32{}}, nil
	}
	restorer, ok := r.itemStore.(interface {
		RestoreFrom(string) error
		Validate() (itemcatalog.SnapshotSummary, error)
	})
	if !ok {
		return itemcatalog.SnapshotSummary{}, fmt.Errorf("item template store restore is not supported")
	}
	r.liveCharacterMu.Lock()
	defer r.liveCharacterMu.Unlock()
	if len(r.liveCharactersByName) != 0 {
		return itemcatalog.SnapshotSummary{}, ErrItemTemplateStoreRestoreLiveSessions
	}
	if err := restorer.RestoreFrom(srcDir); err != nil {
		return itemcatalog.SnapshotSummary{}, err
	}
	if err := r.loadItemTemplates(); err != nil {
		return itemcatalog.SnapshotSummary{}, err
	}
	return restorer.Validate()
}

func (r *gameRuntime) ValidateCubeRecipeStore() (cubestore.SnapshotSummary, error) {
	if r == nil || r.cubeStore == nil {
		return cubestore.SnapshotSummary{NPCVnums: []uint32{}}, nil
	}
	validator, ok := r.cubeStore.(interface {
		Validate() (cubestore.SnapshotSummary, error)
	})
	if !ok {
		return cubestore.SnapshotSummary{}, fmt.Errorf("cube recipe store validation is not supported")
	}
	return validator.Validate()
}

func (r *gameRuntime) BackupCubeRecipeStore(dstDir string) (cubestore.SnapshotSummary, error) {
	if r == nil || r.cubeStore == nil {
		return cubestore.SnapshotSummary{NPCVnums: []uint32{}}, nil
	}
	backer, ok := r.cubeStore.(interface {
		BackupTo(string) error
		ValidateBackupFrom(string) (cubestore.SnapshotSummary, error)
	})
	if !ok {
		return cubestore.SnapshotSummary{}, fmt.Errorf("cube recipe store backup is not supported")
	}
	if err := backer.BackupTo(dstDir); err != nil {
		return cubestore.SnapshotSummary{}, err
	}
	return backer.ValidateBackupFrom(dstDir)
}

func (r *gameRuntime) ValidateCubeRecipeStoreBackup(srcDir string) (cubestore.SnapshotSummary, error) {
	if r == nil || r.cubeStore == nil {
		return cubestore.SnapshotSummary{NPCVnums: []uint32{}}, nil
	}
	validator, ok := r.cubeStore.(interface {
		ValidateBackupFrom(string) (cubestore.SnapshotSummary, error)
	})
	if !ok {
		return cubestore.SnapshotSummary{}, fmt.Errorf("cube recipe store backup validation is not supported")
	}
	return validator.ValidateBackupFrom(srcDir)
}

func (r *gameRuntime) RestoreCubeRecipeStore(srcDir string) (cubestore.SnapshotSummary, error) {
	if r == nil || r.cubeStore == nil {
		return cubestore.SnapshotSummary{NPCVnums: []uint32{}}, nil
	}
	restorer, ok := r.cubeStore.(interface {
		RestoreFrom(string) error
		Validate() (cubestore.SnapshotSummary, error)
	})
	if !ok {
		return cubestore.SnapshotSummary{}, fmt.Errorf("cube recipe store restore is not supported")
	}
	r.liveCharacterMu.Lock()
	defer r.liveCharacterMu.Unlock()
	if len(r.liveCharactersByName) != 0 {
		return cubestore.SnapshotSummary{}, ErrCubeRecipeStoreRestoreLiveSessions
	}
	if err := restorer.RestoreFrom(srcDir); err != nil {
		return cubestore.SnapshotSummary{}, err
	}
	if err := r.loadCubeRecipes(); err != nil {
		return cubestore.SnapshotSummary{}, err
	}
	return restorer.Validate()
}

func (r *gameRuntime) BackupAccountStore(dstDir string) (accountstore.SnapshotSummary, error) {
	if r == nil || r.accountStore == nil {
		return accountstore.SnapshotSummary{Logins: []string{}}, nil
	}
	backer, ok := r.accountStore.(interface {
		BackupTo(string) error
	})
	if !ok {
		return accountstore.SnapshotSummary{}, fmt.Errorf("account store backup is not supported")
	}
	if err := backer.BackupTo(dstDir); err != nil {
		return accountstore.SnapshotSummary{}, err
	}
	backup := accountstore.NewFileStore(dstDir)
	return backup.Validate()
}

func (r *gameRuntime) ValidateAccountStoreBackup(srcDir string) (accountstore.SnapshotSummary, error) {
	if r == nil || r.accountStore == nil {
		return accountstore.SnapshotSummary{Logins: []string{}}, nil
	}
	validator, ok := r.accountStore.(interface {
		ValidateBackupFrom(string) (accountstore.SnapshotSummary, error)
	})
	if !ok {
		return accountstore.SnapshotSummary{}, fmt.Errorf("account store backup validation is not supported")
	}
	return validator.ValidateBackupFrom(srcDir)
}

func (r *gameRuntime) RestoreAccountStore(srcDir string) (accountstore.SnapshotSummary, error) {
	if r == nil || r.accountStore == nil {
		return accountstore.SnapshotSummary{Logins: []string{}}, nil
	}
	restorer, ok := r.accountStore.(interface {
		RestoreFrom(string) error
	})
	if !ok {
		return accountstore.SnapshotSummary{}, fmt.Errorf("account store restore is not supported")
	}
	r.liveCharacterMu.Lock()
	defer r.liveCharacterMu.Unlock()
	if len(r.liveCharactersByName) != 0 {
		return accountstore.SnapshotSummary{}, ErrAccountStoreRestoreLiveSessions
	}
	if err := restorer.RestoreFrom(srcDir); err != nil {
		return accountstore.SnapshotSummary{}, err
	}
	return r.ValidateAccountStore()
}

func (r *gameRuntime) BackupLoginTicketStore(dstDir string) (loginticket.SnapshotSummary, error) {
	if r == nil || r.loginTicketStore == nil {
		return loginticket.SnapshotSummary{Logins: []string{}, LoginKeys: []uint32{}}, nil
	}
	backer, ok := r.loginTicketStore.(interface {
		BackupTo(string) error
	})
	if !ok {
		return loginticket.SnapshotSummary{}, fmt.Errorf("login ticket store backup is not supported")
	}
	if err := backer.BackupTo(dstDir); err != nil {
		return loginticket.SnapshotSummary{}, err
	}
	backup := loginticket.NewFileStore(dstDir)
	return backup.Validate()
}

func (r *gameRuntime) ValidateLoginTicketStoreBackup(srcDir string) (loginticket.SnapshotSummary, error) {
	if r == nil || r.loginTicketStore == nil {
		return loginticket.SnapshotSummary{Logins: []string{}, LoginKeys: []uint32{}}, nil
	}
	validator, ok := r.loginTicketStore.(interface {
		ValidateBackupFrom(string) (loginticket.SnapshotSummary, error)
	})
	if !ok {
		return loginticket.SnapshotSummary{}, fmt.Errorf("login ticket store backup validation is not supported")
	}
	return validator.ValidateBackupFrom(srcDir)
}

func (r *gameRuntime) RestoreLoginTicketStore(srcDir string) (loginticket.SnapshotSummary, error) {
	if r == nil || r.loginTicketStore == nil {
		return loginticket.SnapshotSummary{Logins: []string{}, LoginKeys: []uint32{}}, nil
	}
	restorer, ok := r.loginTicketStore.(interface {
		RestoreFrom(string) error
	})
	if !ok {
		return loginticket.SnapshotSummary{}, fmt.Errorf("login ticket store restore is not supported")
	}
	r.liveCharacterMu.Lock()
	defer r.liveCharacterMu.Unlock()
	if len(r.liveCharactersByName) != 0 {
		return loginticket.SnapshotSummary{}, ErrLoginTicketStoreRestoreLiveSessions
	}
	if err := restorer.RestoreFrom(srcDir); err != nil {
		return loginticket.SnapshotSummary{}, err
	}
	return r.ValidateLoginTicketStore()
}

func (r *gameRuntime) ExportAccountCharacterRoster() (accountstore.AccountCharacterRosterExport, error) {
	if r == nil || r.accountStore == nil {
		return accountstore.ExportAccountCharacterRoster(nil)
	}
	exporter, ok := r.accountStore.(accountstore.AccountCharacterStateExporter)
	if !ok {
		return accountstore.AccountCharacterRosterExport{}, fmt.Errorf("account/character roster export is not supported")
	}
	return exporter.ExportAccountCharacterRoster()
}

func (r *gameRuntime) ExportCharacterItemState() (accountstore.CharacterItemStateExport, error) {
	if r == nil || r.accountStore == nil {
		return accountstore.ExportCharacterItemState(nil)
	}
	exporter, ok := r.accountStore.(accountstore.AccountCharacterStateExporter)
	if !ok {
		return accountstore.CharacterItemStateExport{}, fmt.Errorf("character item-state export is not supported")
	}
	return exporter.ExportCharacterItemState()
}

func (r *gameRuntime) ExportCharacterPointState() (accountstore.CharacterPointStateExport, error) {
	if r == nil || r.accountStore == nil {
		return accountstore.ExportCharacterPointState(nil)
	}
	exporter, ok := r.accountStore.(accountstore.AccountCharacterStateExporter)
	if !ok {
		return accountstore.CharacterPointStateExport{}, fmt.Errorf("character point-state export is not supported")
	}
	return exporter.ExportCharacterPointState()
}

func (r *gameRuntime) ExportCharacterMyShopUnitPrices() (accountstore.CharacterMyShopUnitPricesExport, error) {
	if r == nil || r.accountStore == nil {
		return accountstore.ExportCharacterMyShopUnitPrices(nil)
	}
	exporter, ok := r.accountStore.(accountstore.AccountCharacterStateExporter)
	if !ok {
		return accountstore.CharacterMyShopUnitPricesExport{}, fmt.Errorf("character myshop unit-prices export is not supported")
	}
	return exporter.ExportCharacterMyShopUnitPrices()
}

func (r *gameRuntime) ExportAuthLoginTicketHandoff() (loginticket.AuthLoginTicketHandoffExport, error) {
	if r == nil || r.loginTicketStore == nil {
		return loginticket.ExportAuthLoginTicketHandoff(nil)
	}
	exporter, ok := r.loginTicketStore.(loginticket.AuthLoginTicketHandoffExporter)
	if !ok {
		return loginticket.AuthLoginTicketHandoffExport{}, fmt.Errorf("auth login-ticket handoff export is not supported")
	}
	return exporter.ExportAuthLoginTicketHandoff()
}

func (r *gameRuntime) ExportCharacterQuestState() (queststate.CharacterQuestStateExport, error) {
	if r == nil || r.questStateStore == nil {
		return queststate.ExportCharacterQuestState(queststate.Snapshot{}, nil)
	}

	roster, err := r.ExportAccountCharacterRoster()
	if err != nil {
		return queststate.CharacterQuestStateExport{}, err
	}
	characterIDsByName := make(map[string]uint32, len(roster.Characters)*2)
	for _, character := range roster.Characters {
		characterIDsByName[character.Name] = character.ID
		characterIDsByName[character.NameNormalized] = character.ID
	}

	exporter, ok := r.questStateStore.(queststate.CharacterQuestStateExporter)
	if !ok {
		return queststate.CharacterQuestStateExport{}, fmt.Errorf("character quest-state export is not supported")
	}
	r.questStateMu.Lock()
	defer r.questStateMu.Unlock()
	return exporter.ExportCharacterQuestState(characterIDsByName)
}

func (r *gameRuntime) ExportCharacterSafeboxState() (safeboxstore.CharacterSafeboxStateExport, error) {
	if r == nil || r.safeboxStore == nil {
		return safeboxstore.ExportCharacterSafeboxState(safeboxstore.Snapshot{})
	}
	exporter, ok := r.safeboxStore.(safeboxstore.CharacterSafeboxStateExporter)
	if !ok {
		return safeboxstore.CharacterSafeboxStateExport{}, fmt.Errorf("character safebox-state export is not supported")
	}
	return exporter.ExportCharacterSafeboxState()
}

func (r *gameRuntime) ExportItemTemplateState() (itemcatalog.ItemTemplateStateExport, error) {
	if r == nil || r.itemStore == nil {
		return itemcatalog.ExportItemTemplateState(itemcatalog.Snapshot{})
	}
	exporter, ok := r.itemStore.(itemcatalog.ItemTemplateStateExporter)
	if !ok {
		return itemcatalog.ItemTemplateStateExport{}, fmt.Errorf("item-template-state export is not supported")
	}
	return exporter.ExportItemTemplateState()
}

func (r *gameRuntime) ExportStaticActorContentState() (staticstore.StaticActorContentStateExport, error) {
	if r == nil || r.staticStore == nil {
		return staticstore.ExportStaticActorContentState(staticstore.Snapshot{}, interactionstore.Snapshot{})
	}
	exporter, ok := r.staticStore.(staticstore.StaticActorContentStateExporter)
	if !ok {
		return staticstore.StaticActorContentStateExport{}, fmt.Errorf("static-actor content-state export is not supported")
	}
	return exporter.ExportStaticActorContentState(r.interactionStore)
}

func (r *gameRuntime) ExportBootstrapGroundItemState() (worldruntime.BootstrapGroundItemStateExport, error) {
	if r == nil {
		return worldruntime.ExportBootstrapGroundItemState(nil)
	}
	if r.groundItemExporter != nil {
		return r.groundItemExporter.ExportBootstrapGroundItemState()
	}
	return worldruntime.ExportBootstrapGroundItemState(r.GroundItems())
}

func (r *gameRuntime) flushReadyStaticActorRespawns() {
	if r == nil || r.sharedWorld == nil {
		return
	}
	if r.staticStore == nil {
		now := r.spawnGroupReturnStepNow()
		for _, respawn := range r.sharedWorld.StaticActorRespawns() {
			if respawn.EntityID == 0 || respawn.ReadyAt.IsZero() || now.Before(respawn.ReadyAt) {
				continue
			}
			if r.sharedWorld.FlushReadyStaticActorRespawn(respawn.EntityID) {
				r.syncSpawnGroupReturnStepScheduleForEntity(respawn.EntityID)
				r.syncSpawnGroupRoamStepScheduleForEntity(respawn.EntityID)
			}
		}
		return
	}

	r.staticActorMu.Lock()
	defer r.staticActorMu.Unlock()

	now := r.spawnGroupReturnStepNow()
	for _, respawn := range r.sharedWorld.StaticActorRespawns() {
		if respawn.EntityID == 0 || respawn.ReadyAt.IsZero() || now.Before(respawn.ReadyAt) {
			continue
		}
		current := r.sharedWorld.StaticActors()
		idx := staticActorSnapshotIndex(current, respawn.EntityID)
		if idx == -1 {
			if r.sharedWorld.FlushReadyStaticActorRespawn(respawn.EntityID) {
				r.syncSpawnGroupReturnStepScheduleForEntity(respawn.EntityID)
				r.syncSpawnGroupRoamStepScheduleForEntity(respawn.EntityID)
			}
			continue
		}
		target := cloneStaticActorSnapshots(current)
		if target[idx].SpawnGroupRef != "" && target[idx].SpawnHome != nil {
			home := *target[idx].SpawnHome
			target[idx].MapIndex = home.MapIndex
			target[idx].X = home.X
			target[idx].Y = home.Y
		}
		if !r.persistStaticActorSnapshot(target) {
			continue
		}
		if !r.sharedWorld.FlushReadyStaticActorRespawn(respawn.EntityID) {
			_ = r.persistStaticActorSnapshot(current)
			continue
		}
		r.syncSpawnGroupReturnStepScheduleForEntity(respawn.EntityID)
		r.clearSpawnGroupChaseStep(respawn.EntityID)
		r.clearSpawnGroupHomewardStep(respawn.EntityID)
		r.clearSpawnGroupRoamStep(respawn.EntityID)
		r.syncSpawnGroupRoamStepScheduleForEntity(respawn.EntityID)
		// Persist again after the live rebuild so still-dead HP / absolute deadline
		// fields are cleared from the static-actor snapshot before the next restart.
		_ = r.persistStaticActorSnapshot(r.sharedWorld.StaticActors())
	}
}

func (r *gameRuntime) syncSpawnGroupReturnStepScheduleForEntity(entityID uint64) {
	if r == nil || entityID == 0 {
		return
	}
	actor, ok := r.SpawnGroup(entityID)
	if !ok {
		r.clearSpawnGroupReturnStep(entityID)
		return
	}
	r.syncSpawnGroupReturnStepSchedule(actor)
}

func (r *gameRuntime) scheduleSpawnGroupReturnStep(entityID uint64) {
	if r == nil || entityID == 0 {
		return
	}
	delay := bootstrapSpawnGroupReturnStepDelay
	if actor, ok := r.SpawnGroup(entityID); ok {
		delay = worldruntime.EffectiveStaticActorSpawnReturnDelay(actor.CombatProfile)
	}
	if delay <= 0 {
		return
	}
	now := time.Now()
	if r.now != nil {
		now = r.now()
	}
	r.spawnReturnMu.Lock()
	defer r.spawnReturnMu.Unlock()
	if r.spawnReturnStepDueAt == nil {
		r.spawnReturnStepDueAt = make(map[uint64]time.Time)
	}
	r.spawnReturnStepDueAt[entityID] = now.Add(delay)
}

func (r *gameRuntime) clearSpawnGroupReturnStep(entityID uint64) {
	if r == nil || entityID == 0 {
		return
	}
	r.spawnReturnMu.Lock()
	defer r.spawnReturnMu.Unlock()
	delete(r.spawnReturnStepDueAt, entityID)
}

func (r *gameRuntime) syncSpawnGroupReturnStepSchedule(actor StaticActorSnapshot) {
	if r == nil || actor.EntityID == 0 {
		return
	}
	if actor.SpawnGroupRef != "" && actor.SpawnLeash != nil && actor.SpawnLeash.ReturnRequired && !actor.Dead {
		r.scheduleSpawnGroupReturnStep(actor.EntityID)
		return
	}
	r.clearSpawnGroupReturnStep(actor.EntityID)
}

func (r *gameRuntime) dueSpawnGroupReturnStepIDs() []uint64 {
	if r == nil {
		return nil
	}
	now := time.Now()
	if r.now != nil {
		now = r.now()
	}
	r.spawnReturnMu.Lock()
	defer r.spawnReturnMu.Unlock()
	if len(r.spawnReturnStepDueAt) == 0 {
		return nil
	}
	dueIDs := make([]uint64, 0, len(r.spawnReturnStepDueAt))
	for entityID, dueAt := range r.spawnReturnStepDueAt {
		if dueAt.IsZero() || now.Before(dueAt) {
			continue
		}
		dueIDs = append(dueIDs, entityID)
	}
	sort.Slice(dueIDs, func(i, j int) bool { return dueIDs[i] < dueIDs[j] })
	return dueIDs
}

func (r *gameRuntime) SpawnGroupReturnSteps() []SpawnGroupPendingReturnStepSnapshot {
	if r == nil {
		return nil
	}
	dueAtByID := r.spawnGroupReturnStepDueAtSnapshot()
	if len(dueAtByID) == 0 {
		return nil
	}
	entityIDs := make([]uint64, 0, len(dueAtByID))
	for entityID := range dueAtByID {
		entityIDs = append(entityIDs, entityID)
	}
	sort.Slice(entityIDs, func(i, j int) bool { return entityIDs[i] < entityIDs[j] })

	now := r.spawnGroupReturnStepNow()
	snapshots := make([]SpawnGroupPendingReturnStepSnapshot, 0, len(entityIDs))
	for _, entityID := range entityIDs {
		snapshot, ok := r.spawnGroupReturnStepSnapshot(entityID, dueAtByID[entityID], now)
		if !ok {
			continue
		}
		snapshots = append(snapshots, snapshot)
	}
	return snapshots
}

func (r *gameRuntime) SpawnGroupReturnStep(entityID uint64) (SpawnGroupPendingReturnStepSnapshot, bool) {
	if r == nil || entityID == 0 {
		return SpawnGroupPendingReturnStepSnapshot{}, false
	}
	r.spawnReturnMu.Lock()
	dueAt, ok := r.spawnReturnStepDueAt[entityID]
	r.spawnReturnMu.Unlock()
	if !ok {
		return SpawnGroupPendingReturnStepSnapshot{}, false
	}
	return r.spawnGroupReturnStepSnapshot(entityID, dueAt, r.spawnGroupReturnStepNow())
}

func (r *gameRuntime) SpawnGroupReturnStepsForMap(mapIndex uint32) ([]SpawnGroupPendingReturnStepSnapshot, bool) {
	if r == nil || r.sharedWorld == nil || mapIndex == 0 {
		return nil, false
	}
	if _, ok := r.MapOccupancySnapshot(mapIndex); !ok {
		return nil, false
	}

	all := r.SpawnGroupReturnSteps()
	if len(all) == 0 {
		return []SpawnGroupPendingReturnStepSnapshot{}, true
	}
	filtered := make([]SpawnGroupPendingReturnStepSnapshot, 0, len(all))
	for _, snapshot := range all {
		if snapshot.Actor.MapIndex != mapIndex {
			continue
		}
		filtered = append(filtered, snapshot)
	}
	return filtered, true
}

func (r *gameRuntime) spawnGroupReturnStepDueAtSnapshot() map[uint64]time.Time {
	if r == nil {
		return nil
	}
	r.spawnReturnMu.Lock()
	defer r.spawnReturnMu.Unlock()
	if len(r.spawnReturnStepDueAt) == 0 {
		return nil
	}
	snapshot := make(map[uint64]time.Time, len(r.spawnReturnStepDueAt))
	for entityID, dueAt := range r.spawnReturnStepDueAt {
		snapshot[entityID] = dueAt
	}
	return snapshot
}

func (r *gameRuntime) restoreSpawnGroupReturnStepDueAtSnapshot(snapshot map[uint64]time.Time) {
	if r == nil {
		return
	}
	restored := make(map[uint64]time.Time, len(snapshot))
	for entityID, dueAt := range snapshot {
		if entityID == 0 || dueAt.IsZero() || !r.spawnGroupReturnStepStillRequired(entityID) {
			continue
		}
		restored[entityID] = dueAt
	}
	r.spawnReturnMu.Lock()
	defer r.spawnReturnMu.Unlock()
	if r.spawnReturnStepDueAt == nil {
		r.spawnReturnStepDueAt = make(map[uint64]time.Time, len(restored))
	}
	for entityID := range r.spawnReturnStepDueAt {
		delete(r.spawnReturnStepDueAt, entityID)
	}
	for entityID, dueAt := range restored {
		r.spawnReturnStepDueAt[entityID] = dueAt
	}
}

func (r *gameRuntime) pruneSpawnGroupReturnStepSchedules() {
	r.restoreSpawnGroupReturnStepDueAtSnapshot(r.spawnGroupReturnStepDueAtSnapshot())
}

func (r *gameRuntime) spawnGroupReturnStepNow() time.Time {
	now := time.Now()
	if r != nil && r.now != nil {
		now = r.now()
	}
	return now
}

func (r *gameRuntime) spawnGroupReturnStepSnapshot(entityID uint64, dueAt time.Time, now time.Time) (SpawnGroupPendingReturnStepSnapshot, bool) {
	if r == nil || r.sharedWorld == nil || entityID == 0 || dueAt.IsZero() {
		return SpawnGroupPendingReturnStepSnapshot{}, false
	}
	actor, ok := r.SpawnGroup(entityID)
	if !ok || actor.Dead || actor.SpawnLeash == nil || !actor.SpawnLeash.ReturnRequired {
		return SpawnGroupPendingReturnStepSnapshot{}, false
	}
	plan, ok := r.sharedWorld.PlanSpawnGroupReturnHomeStep(entityID, r.effectiveSpawnGroupMaxStep(entityID))
	if !ok || !plan.Evaluation.ReturnRequired {
		return SpawnGroupPendingReturnStepSnapshot{}, false
	}
	remaining := dueAt.Sub(now).Milliseconds()
	if remaining < 0 {
		remaining = 0
	}
	return SpawnGroupPendingReturnStepSnapshot{
		EntityID:    entityID,
		ReadyAt:     dueAt,
		RemainingMs: remaining,
		Actor:       actor,
		Step: SpawnLeashReturnStepSnapshot{
			SpawnLeashSnapshot: worldruntime.SpawnLeashSnapshotFromEvaluation(plan.Evaluation),
			Next:               worldruntime.PositionSnapshotFromPosition(plan.Next),
			Complete:           plan.Complete,
		},
	}, true
}

func (r *gameRuntime) flushDueSpawnGroupReturnSteps() {
	if r == nil {
		return
	}
	for _, entityID := range r.dueSpawnGroupReturnStepIDs() {
		step, ok := r.stepSpawnGroupReturnHome(entityID, r.effectiveSpawnGroupMaxStep(entityID), true)
		if !ok {
			if r.spawnGroupReturnStepStillRequired(entityID) {
				r.scheduleSpawnGroupReturnStep(entityID)
				continue
			}
			r.clearSpawnGroupReturnStep(entityID)
			continue
		}
		if step.Step.Complete {
			r.clearSpawnGroupReturnStep(entityID)
			continue
		}
	}
}

func (r *gameRuntime) spawnGroupReturnStepStillRequired(entityID uint64) bool {
	if r == nil || entityID == 0 {
		return false
	}
	snapshot, ok := r.SpawnGroup(entityID)
	return ok && !snapshot.Dead && snapshot.SpawnLeash != nil && snapshot.SpawnLeash.ReturnRequired
}

func (r *gameRuntime) scheduleSpawnGroupChaseStep(entityID uint64) {
	if r == nil || entityID == 0 {
		return
	}
	delay := bootstrapSpawnGroupChaseStepDelay
	if actor, ok := r.SpawnGroup(entityID); ok {
		delay = worldruntime.EffectiveStaticActorSpawnChaseDelay(actor.CombatProfile)
	}
	if delay <= 0 {
		return
	}
	now := time.Now()
	if r.now != nil {
		now = r.now()
	}
	r.spawnChaseMu.Lock()
	defer r.spawnChaseMu.Unlock()
	if r.spawnChaseStepDueAt == nil {
		r.spawnChaseStepDueAt = make(map[uint64]time.Time)
	}
	r.spawnChaseStepDueAt[entityID] = now.Add(delay)
}

func (r *gameRuntime) clearSpawnGroupChaseStep(entityID uint64) {
	if r == nil || entityID == 0 {
		return
	}
	r.spawnChaseMu.Lock()
	defer r.spawnChaseMu.Unlock()
	delete(r.spawnChaseStepDueAt, entityID)
}

func (r *gameRuntime) syncSpawnGroupChaseStepScheduleForEntity(entityID uint64) {
	if r == nil || entityID == 0 || r.sharedWorld == nil {
		return
	}
	actor, ok := r.SpawnGroup(entityID)
	if !ok || actor.Dead || actor.SpawnGroupRef == "" || actor.SpawnLeash == nil || actor.SpawnLeash.ReturnRequired {
		r.clearSpawnGroupChaseStep(entityID)
		r.clearSpawnGroupHomewardStep(entityID)
		return
	}
	r.sharedWorld.mu.Lock()
	engagedBy, engaged := r.sharedWorld.staticActorCombatEngagedBy[entityID]
	r.sharedWorld.mu.Unlock()
	if !engaged || engagedBy == 0 {
		r.clearSpawnGroupChaseStep(entityID)
		r.syncSpawnGroupHomewardStepScheduleForEntity(entityID)
		r.syncSpawnGroupRoamStepScheduleForEntity(entityID)
		return
	}
	owner, ok := r.sharedWorld.playerCharacter(engagedBy)
	if !ok || characterAtBootstrapHPFloor(owner) {
		r.clearSpawnGroupChaseStep(entityID)
		r.syncSpawnGroupHomewardStepScheduleForEntity(entityID)
		return
	}
	ownerPos := r.sharedWorld.spawnAggroCandidatePositionLocked(owner)
	if _, ok := r.sharedWorld.PlanSpawnGroupChaseStep(entityID, ownerPos, r.effectiveSpawnGroupMaxStep(entityID)); !ok {
		r.clearSpawnGroupChaseStep(entityID)
		r.syncSpawnGroupHomewardStepScheduleForEntity(entityID)
		return
	}
	r.clearSpawnGroupHomewardStep(entityID)
	r.clearSpawnGroupRoamStep(entityID)
	r.scheduleSpawnGroupChaseStep(entityID)
}

func (r *gameRuntime) dueSpawnGroupChaseStepIDs() []uint64 {
	if r == nil {
		return nil
	}
	now := time.Now()
	if r.now != nil {
		now = r.now()
	}
	r.spawnChaseMu.Lock()
	defer r.spawnChaseMu.Unlock()
	if len(r.spawnChaseStepDueAt) == 0 {
		return nil
	}
	dueIDs := make([]uint64, 0, len(r.spawnChaseStepDueAt))
	for entityID, dueAt := range r.spawnChaseStepDueAt {
		if dueAt.IsZero() || now.Before(dueAt) {
			continue
		}
		dueIDs = append(dueIDs, entityID)
	}
	sort.Slice(dueIDs, func(i, j int) bool { return dueIDs[i] < dueIDs[j] })
	return dueIDs
}

func (r *gameRuntime) spawnGroupChaseStepDueAtSnapshot() map[uint64]time.Time {
	if r == nil {
		return nil
	}
	r.spawnChaseMu.Lock()
	defer r.spawnChaseMu.Unlock()
	if len(r.spawnChaseStepDueAt) == 0 {
		return nil
	}
	snapshot := make(map[uint64]time.Time, len(r.spawnChaseStepDueAt))
	for entityID, dueAt := range r.spawnChaseStepDueAt {
		snapshot[entityID] = dueAt
	}
	return snapshot
}

func (r *gameRuntime) restoreSpawnGroupChaseStepDueAtSnapshot(snapshot map[uint64]time.Time) {
	if r == nil {
		return
	}
	restored := make(map[uint64]time.Time, len(snapshot))
	for entityID, dueAt := range snapshot {
		if entityID == 0 || dueAt.IsZero() || !r.spawnGroupChaseStepStillEligible(entityID) {
			continue
		}
		restored[entityID] = dueAt
	}
	r.spawnChaseMu.Lock()
	defer r.spawnChaseMu.Unlock()
	if r.spawnChaseStepDueAt == nil {
		r.spawnChaseStepDueAt = make(map[uint64]time.Time, len(restored))
	}
	for entityID := range r.spawnChaseStepDueAt {
		delete(r.spawnChaseStepDueAt, entityID)
	}
	for entityID, dueAt := range restored {
		r.spawnChaseStepDueAt[entityID] = dueAt
	}
}

func (r *gameRuntime) pruneSpawnGroupChaseStepSchedules() {
	r.restoreSpawnGroupChaseStepDueAtSnapshot(r.spawnGroupChaseStepDueAtSnapshot())
}

func (r *gameRuntime) spawnGroupChaseStepStillEligible(entityID uint64) bool {
	if r == nil || entityID == 0 || r.sharedWorld == nil {
		return false
	}
	snapshot, ok := r.SpawnGroup(entityID)
	if !ok || snapshot.Dead || snapshot.SpawnGroupRef == "" || snapshot.SpawnLeash == nil || snapshot.SpawnLeash.ReturnRequired {
		return false
	}
	r.sharedWorld.mu.Lock()
	engagedBy, engaged := r.sharedWorld.staticActorCombatEngagedBy[entityID]
	r.sharedWorld.mu.Unlock()
	if !engaged || engagedBy == 0 {
		return false
	}
	owner, ok := r.sharedWorld.playerCharacter(engagedBy)
	if !ok || characterAtBootstrapHPFloor(owner) {
		return false
	}
	ownerPos := r.sharedWorld.spawnAggroCandidatePositionLocked(owner)
	_, ok = r.sharedWorld.PlanSpawnGroupChaseStep(entityID, ownerPos, r.effectiveSpawnGroupMaxStep(entityID))
	return ok
}

func (r *gameRuntime) SpawnGroupChaseSteps() []SpawnGroupPendingChaseStepSnapshot {
	if r == nil {
		return nil
	}
	dueAtByID := r.spawnGroupChaseStepDueAtSnapshot()
	if len(dueAtByID) == 0 {
		return nil
	}
	entityIDs := make([]uint64, 0, len(dueAtByID))
	for entityID := range dueAtByID {
		entityIDs = append(entityIDs, entityID)
	}
	sort.Slice(entityIDs, func(i, j int) bool { return entityIDs[i] < entityIDs[j] })

	now := r.spawnGroupChaseStepNow()
	snapshots := make([]SpawnGroupPendingChaseStepSnapshot, 0, len(entityIDs))
	for _, entityID := range entityIDs {
		snapshot, ok := r.spawnGroupChaseStepSnapshot(entityID, dueAtByID[entityID], now)
		if !ok {
			continue
		}
		snapshots = append(snapshots, snapshot)
	}
	return snapshots
}

func (r *gameRuntime) SpawnGroupChaseStep(entityID uint64) (SpawnGroupPendingChaseStepSnapshot, bool) {
	if r == nil || entityID == 0 {
		return SpawnGroupPendingChaseStepSnapshot{}, false
	}
	r.spawnChaseMu.Lock()
	dueAt, ok := r.spawnChaseStepDueAt[entityID]
	r.spawnChaseMu.Unlock()
	if !ok {
		return SpawnGroupPendingChaseStepSnapshot{}, false
	}
	return r.spawnGroupChaseStepSnapshot(entityID, dueAt, r.spawnGroupChaseStepNow())
}

func (r *gameRuntime) SpawnGroupChaseStepsForMap(mapIndex uint32) ([]SpawnGroupPendingChaseStepSnapshot, bool) {
	if r == nil || r.sharedWorld == nil || mapIndex == 0 {
		return nil, false
	}
	if _, ok := r.MapOccupancySnapshot(mapIndex); !ok {
		return nil, false
	}

	all := r.SpawnGroupChaseSteps()
	if len(all) == 0 {
		return []SpawnGroupPendingChaseStepSnapshot{}, true
	}
	filtered := make([]SpawnGroupPendingChaseStepSnapshot, 0, len(all))
	for _, snapshot := range all {
		if snapshot.Actor.MapIndex != mapIndex {
			continue
		}
		filtered = append(filtered, snapshot)
	}
	return filtered, true
}

func (r *gameRuntime) spawnGroupChaseStepNow() time.Time {
	now := time.Now()
	if r != nil && r.now != nil {
		now = r.now()
	}
	return now
}

func (r *gameRuntime) spawnGroupChaseStepSnapshot(entityID uint64, dueAt time.Time, now time.Time) (SpawnGroupPendingChaseStepSnapshot, bool) {
	if r == nil || r.sharedWorld == nil || entityID == 0 || dueAt.IsZero() {
		return SpawnGroupPendingChaseStepSnapshot{}, false
	}
	actor, ok := r.SpawnGroup(entityID)
	if !ok || actor.Dead || actor.SpawnGroupRef == "" || actor.SpawnLeash == nil || actor.SpawnLeash.ReturnRequired {
		return SpawnGroupPendingChaseStepSnapshot{}, false
	}
	r.sharedWorld.mu.Lock()
	engagedBy, engaged := r.sharedWorld.staticActorCombatEngagedBy[entityID]
	r.sharedWorld.mu.Unlock()
	if !engaged || engagedBy == 0 {
		return SpawnGroupPendingChaseStepSnapshot{}, false
	}
	owner, ok := r.sharedWorld.playerCharacter(engagedBy)
	if !ok || characterAtBootstrapHPFloor(owner) {
		return SpawnGroupPendingChaseStepSnapshot{}, false
	}
	ownerPos := r.sharedWorld.spawnAggroCandidatePositionLocked(owner)
	maxStep := r.effectiveSpawnGroupMaxStep(entityID)
	plan, ok := r.sharedWorld.PlanSpawnGroupChaseStep(entityID, ownerPos, maxStep)
	if !ok {
		return SpawnGroupPendingChaseStepSnapshot{}, false
	}
	plan = applySpawnGroupChaseOccupancyDetour(entityID, r.sharedWorld.StaticActors(), r.sharedWorld.spawnChasePlayerOccupancy(engagedBy), plan, maxStep)
	remaining := dueAt.Sub(now).Milliseconds()
	if remaining < 0 {
		remaining = 0
	}
	return SpawnGroupPendingChaseStepSnapshot{
		EntityID:    entityID,
		ReadyAt:     dueAt,
		RemainingMs: remaining,
		Actor:       actor,
		Step: SpawnLeashReturnStepSnapshot{
			SpawnLeashSnapshot: worldruntime.SpawnLeashSnapshotFromEvaluation(plan.Evaluation),
			Next:               worldruntime.PositionSnapshotFromPosition(plan.Next),
			Complete:           plan.Complete,
		},
	}, true
}

func (r *gameRuntime) flushDueSpawnGroupChaseSteps() {
	if r == nil {
		return
	}
	for _, entityID := range r.dueSpawnGroupChaseStepIDs() {
		step, ok := r.stepSpawnGroupChase(entityID, r.effectiveSpawnGroupMaxStep(entityID), true)
		if !ok {
			r.clearSpawnGroupChaseStep(entityID)
			r.clearSpawnGroupHomewardStep(entityID)
			continue
		}
		if step.Step.Complete || !r.spawnGroupChaseStepStillEligible(entityID) {
			r.clearSpawnGroupChaseStep(entityID)
			r.clearSpawnGroupHomewardStep(entityID)
			continue
		}
	}
}

func (r *gameRuntime) scheduleSpawnGroupHomewardStep(entityID uint64) {
	if r == nil || entityID == 0 {
		return
	}
	delay := bootstrapSpawnGroupHomewardStepDelay
	if actor, ok := r.SpawnGroup(entityID); ok {
		delay = worldruntime.EffectiveStaticActorSpawnHomewardDelay(actor.CombatProfile)
	}
	if delay <= 0 {
		return
	}
	now := time.Now()
	if r.now != nil {
		now = r.now()
	}
	r.spawnHomewardMu.Lock()
	defer r.spawnHomewardMu.Unlock()
	if r.spawnHomewardStepDueAt == nil {
		r.spawnHomewardStepDueAt = make(map[uint64]time.Time)
	}
	r.spawnHomewardStepDueAt[entityID] = now.Add(delay)
}

func (r *gameRuntime) clearSpawnGroupHomewardStep(entityID uint64) {
	if r == nil || entityID == 0 {
		return
	}
	r.spawnHomewardMu.Lock()
	defer r.spawnHomewardMu.Unlock()
	delete(r.spawnHomewardStepDueAt, entityID)
}

func (r *gameRuntime) syncSpawnGroupHomewardStepScheduleForEntity(entityID uint64) {
	if r == nil || entityID == 0 || r.sharedWorld == nil {
		return
	}
	actor, ok := r.SpawnGroup(entityID)
	if !ok || actor.Dead || actor.SpawnGroupRef == "" || actor.SpawnLeash == nil {
		r.clearSpawnGroupHomewardStep(entityID)
		return
	}
	if actor.SpawnLeash.ReturnRequired || actor.SpawnLeash.Status != worldruntime.SpawnLeashStatusWithinRadius {
		r.clearSpawnGroupHomewardStep(entityID)
		return
	}
	r.sharedWorld.mu.Lock()
	engagedBy := r.sharedWorld.staticActorCombatEngagedBy[entityID]
	r.sharedWorld.mu.Unlock()
	if engagedBy != 0 {
		r.clearSpawnGroupHomewardStep(entityID)
		return
	}
	if _, ok := r.sharedWorld.PlanSpawnGroupHomewardStep(entityID, r.effectiveSpawnGroupMaxStep(entityID)); !ok {
		r.clearSpawnGroupHomewardStep(entityID)
		return
	}
	r.scheduleSpawnGroupHomewardStep(entityID)
}

func (r *gameRuntime) clearSpawnGroupRoamStep(entityID uint64) {
	r.spawnRoamMu.Lock()
	delete(r.spawnRoamStepDueAt, entityID)
	r.spawnRoamMu.Unlock()
}

func (r *gameRuntime) spawnGroupRoamStepSnapshot() map[uint64]time.Time {
	r.spawnRoamMu.Lock()
	defer r.spawnRoamMu.Unlock()
	result := make(map[uint64]time.Time, len(r.spawnRoamStepDueAt))
	for id, due := range r.spawnRoamStepDueAt {
		result[id] = due
	}
	return result
}

func (r *gameRuntime) restoreSpawnGroupRoamStepSnapshot(snapshot map[uint64]time.Time) {
	r.spawnRoamMu.Lock()
	r.spawnRoamStepDueAt = make(map[uint64]time.Time, len(snapshot))
	for id, due := range snapshot {
		r.spawnRoamStepDueAt[id] = due
	}
	r.spawnRoamMu.Unlock()
}

func (r *gameRuntime) syncSpawnGroupRoamStepScheduleForEntity(entityID uint64) {
	if r == nil || r.sharedWorld == nil || entityID == 0 {
		return
	}
	actor, ok := r.SpawnGroup(entityID)
	if !ok || actor.Dead || actor.SpawnGroupRef == "" || actor.SpawnLeash == nil || actor.SpawnLeash.Status != worldruntime.SpawnLeashStatusAtHome {
		r.clearSpawnGroupRoamStep(entityID)
		return
	}
	delay := worldruntime.EffectiveStaticActorSpawnRoamDelay(actor.CombatProfile)
	r.sharedWorld.mu.Lock()
	engaged := r.sharedWorld.staticActorCombatEngagedBy[entityID] != 0
	r.sharedWorld.mu.Unlock()
	if delay == 0 || engaged {
		r.clearSpawnGroupRoamStep(entityID)
		return
	}
	r.spawnRoamMu.Lock()
	if r.spawnRoamStepDueAt == nil {
		r.spawnRoamStepDueAt = make(map[uint64]time.Time)
	}
	if _, exists := r.spawnRoamStepDueAt[entityID]; !exists {
		now := time.Now()
		if r.now != nil {
			now = r.now()
		}
		r.spawnRoamStepDueAt[entityID] = now.Add(delay)
	}
	r.spawnRoamMu.Unlock()
}

func (r *gameRuntime) flushDueSpawnGroupRoamSteps() {
	if r == nil || r.sharedWorld == nil {
		return
	}
	now := time.Now()
	if r.now != nil {
		now = r.now()
	}
	r.spawnRoamMu.Lock()
	var ids []uint64
	for id, due := range r.spawnRoamStepDueAt {
		if !due.IsZero() && !now.Before(due) {
			ids = append(ids, id)
			// Consume the exact observed deadline before releasing the lock. A
			// concurrent resynchronization may then install a newer deadline,
			// which this flush must not erase.
			delete(r.spawnRoamStepDueAt, id)
		}
	}
	r.spawnRoamMu.Unlock()
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		if !r.stepSpawnGroupRoam(id) {
			// In particular, transient persistence failure must retry, but only
			// after a full roam delay and only while still eligible.
			r.syncSpawnGroupRoamStepScheduleForEntity(id)
		}
		r.syncSpawnGroupHomewardStepScheduleForEntity(id)
	}
}

func (r *gameRuntime) stepSpawnGroupRoam(entityID uint64) bool {
	r.staticActorMu.Lock()
	defer r.staticActorMu.Unlock()
	current := r.sharedWorld.StaticActors()
	idx := staticActorSnapshotIndex(current, entityID)
	if idx < 0 || current[idx].Dead || current[idx].SpawnGroupRef == "" || current[idx].SpawnLeash == nil || current[idx].SpawnLeash.Status != worldruntime.SpawnLeashStatusAtHome || worldruntime.EffectiveStaticActorSpawnRoamDelay(current[idx].CombatProfile) == 0 {
		return false
	}
	r.sharedWorld.mu.Lock()
	actor, ok := r.sharedWorld.entities.StaticActor(entityID)
	engaged := r.sharedWorld.staticActorCombatEngagedBy[entityID] != 0
	r.sharedWorld.mu.Unlock()
	if !ok || engaged {
		return false
	}
	r.spawnHomewardMu.Lock()
	_, homeward := r.spawnHomewardStepDueAt[entityID]
	r.spawnHomewardMu.Unlock()
	r.spawnReturnMu.Lock()
	_, returning := r.spawnReturnStepDueAt[entityID]
	r.spawnReturnMu.Unlock()
	r.spawnChaseMu.Lock()
	_, chasing := r.spawnChaseStepDueAt[entityID]
	r.spawnChaseMu.Unlock()
	if homeward || returning || chasing {
		return false
	}
	plan, ok := worldruntime.PlanStaticActorSpawnLeashRoamStep(actor, worldruntime.EffectiveStaticActorSpawnLeashRadiusForActor(actor), r.effectiveSpawnGroupMaxStep(entityID))
	if !ok {
		return false
	}
	target := cloneStaticActorSnapshots(current)
	target[idx].MapIndex = plan.Next.MapIndex
	target[idx].X = plan.Next.X
	target[idx].Y = plan.Next.Y
	if !r.persistStaticActorSnapshot(target) {
		return false
	}
	_, ok, _, markers := r.applySpawnGroupChaseStepPlanLocked(entityID, worldruntime.SpawnChaseStepPlan{Evaluation: plan.Evaluation, Next: plan.Next})
	if !ok {
		_ = r.persistStaticActorSnapshot(current)
		return false
	}
	r.queueSpawnGroupChaseTargetMarker(markers)
	return true
}

func (r *gameRuntime) dueSpawnGroupHomewardStepIDs() []uint64 {
	if r == nil {
		return nil
	}
	now := time.Now()
	if r.now != nil {
		now = r.now()
	}
	r.spawnHomewardMu.Lock()
	defer r.spawnHomewardMu.Unlock()
	if len(r.spawnHomewardStepDueAt) == 0 {
		return nil
	}
	dueIDs := make([]uint64, 0, len(r.spawnHomewardStepDueAt))
	for entityID, dueAt := range r.spawnHomewardStepDueAt {
		if dueAt.IsZero() || now.Before(dueAt) {
			continue
		}
		dueIDs = append(dueIDs, entityID)
	}
	sort.Slice(dueIDs, func(i, j int) bool { return dueIDs[i] < dueIDs[j] })
	return dueIDs
}

func (r *gameRuntime) spawnGroupHomewardStepStillEligible(entityID uint64) bool {
	if r == nil || entityID == 0 || r.sharedWorld == nil {
		return false
	}
	actor, ok := r.SpawnGroup(entityID)
	if !ok || actor.Dead || actor.SpawnGroupRef == "" || actor.SpawnLeash == nil {
		return false
	}
	if actor.SpawnLeash.ReturnRequired || actor.SpawnLeash.Status != worldruntime.SpawnLeashStatusWithinRadius {
		return false
	}
	r.sharedWorld.mu.Lock()
	engagedBy := r.sharedWorld.staticActorCombatEngagedBy[entityID]
	r.sharedWorld.mu.Unlock()
	if engagedBy != 0 {
		return false
	}
	_, ok = r.sharedWorld.PlanSpawnGroupHomewardStep(entityID, r.effectiveSpawnGroupMaxStep(entityID))
	return ok
}

func (r *gameRuntime) SpawnGroupHomewardSteps() []SpawnGroupPendingHomewardStepSnapshot {
	if r == nil {
		return nil
	}
	dueAtByID := r.spawnGroupHomewardStepDueAtSnapshot()
	if len(dueAtByID) == 0 {
		return nil
	}
	entityIDs := make([]uint64, 0, len(dueAtByID))
	for entityID := range dueAtByID {
		entityIDs = append(entityIDs, entityID)
	}
	sort.Slice(entityIDs, func(i, j int) bool { return entityIDs[i] < entityIDs[j] })

	now := r.spawnGroupHomewardStepNow()
	snapshots := make([]SpawnGroupPendingHomewardStepSnapshot, 0, len(entityIDs))
	for _, entityID := range entityIDs {
		snapshot, ok := r.spawnGroupHomewardStepSnapshot(entityID, dueAtByID[entityID], now)
		if !ok {
			continue
		}
		snapshots = append(snapshots, snapshot)
	}
	return snapshots
}

func (r *gameRuntime) SpawnGroupHomewardStep(entityID uint64) (SpawnGroupPendingHomewardStepSnapshot, bool) {
	if r == nil || entityID == 0 {
		return SpawnGroupPendingHomewardStepSnapshot{}, false
	}
	r.spawnHomewardMu.Lock()
	dueAt, ok := r.spawnHomewardStepDueAt[entityID]
	r.spawnHomewardMu.Unlock()
	if !ok {
		return SpawnGroupPendingHomewardStepSnapshot{}, false
	}
	return r.spawnGroupHomewardStepSnapshot(entityID, dueAt, r.spawnGroupHomewardStepNow())
}

func (r *gameRuntime) SpawnGroupHomewardStepsForMap(mapIndex uint32) ([]SpawnGroupPendingHomewardStepSnapshot, bool) {
	if r == nil || r.sharedWorld == nil || mapIndex == 0 {
		return nil, false
	}
	if _, ok := r.MapOccupancySnapshot(mapIndex); !ok {
		return nil, false
	}

	all := r.SpawnGroupHomewardSteps()
	if len(all) == 0 {
		return []SpawnGroupPendingHomewardStepSnapshot{}, true
	}
	filtered := make([]SpawnGroupPendingHomewardStepSnapshot, 0, len(all))
	for _, snapshot := range all {
		if snapshot.Actor.MapIndex != mapIndex {
			continue
		}
		filtered = append(filtered, snapshot)
	}
	return filtered, true
}

func (r *gameRuntime) spawnGroupHomewardStepDueAtSnapshot() map[uint64]time.Time {
	if r == nil {
		return nil
	}
	r.spawnHomewardMu.Lock()
	defer r.spawnHomewardMu.Unlock()
	if len(r.spawnHomewardStepDueAt) == 0 {
		return nil
	}
	snapshot := make(map[uint64]time.Time, len(r.spawnHomewardStepDueAt))
	for entityID, dueAt := range r.spawnHomewardStepDueAt {
		snapshot[entityID] = dueAt
	}
	return snapshot
}

func (r *gameRuntime) restoreSpawnGroupHomewardStepDueAtSnapshot(snapshot map[uint64]time.Time) {
	if r == nil {
		return
	}
	restored := make(map[uint64]time.Time, len(snapshot))
	for entityID, dueAt := range snapshot {
		if entityID == 0 || dueAt.IsZero() || !r.spawnGroupHomewardStepStillEligible(entityID) {
			continue
		}
		restored[entityID] = dueAt
	}
	r.spawnHomewardMu.Lock()
	defer r.spawnHomewardMu.Unlock()
	if r.spawnHomewardStepDueAt == nil {
		r.spawnHomewardStepDueAt = make(map[uint64]time.Time, len(restored))
	}
	for entityID := range r.spawnHomewardStepDueAt {
		delete(r.spawnHomewardStepDueAt, entityID)
	}
	for entityID, dueAt := range restored {
		r.spawnHomewardStepDueAt[entityID] = dueAt
	}
}

func (r *gameRuntime) spawnGroupHomewardStepNow() time.Time {
	now := time.Now()
	if r != nil && r.now != nil {
		now = r.now()
	}
	return now
}

func (r *gameRuntime) spawnGroupHomewardStepSnapshot(entityID uint64, dueAt time.Time, now time.Time) (SpawnGroupPendingHomewardStepSnapshot, bool) {
	if r == nil || r.sharedWorld == nil || entityID == 0 || dueAt.IsZero() {
		return SpawnGroupPendingHomewardStepSnapshot{}, false
	}
	if !r.spawnGroupHomewardStepStillEligible(entityID) {
		return SpawnGroupPendingHomewardStepSnapshot{}, false
	}
	actor, ok := r.SpawnGroup(entityID)
	if !ok {
		return SpawnGroupPendingHomewardStepSnapshot{}, false
	}
	plan, ok := r.sharedWorld.PlanSpawnGroupHomewardStep(entityID, r.effectiveSpawnGroupMaxStep(entityID))
	if !ok {
		return SpawnGroupPendingHomewardStepSnapshot{}, false
	}
	remaining := dueAt.Sub(now).Milliseconds()
	if remaining < 0 {
		remaining = 0
	}
	return SpawnGroupPendingHomewardStepSnapshot{
		EntityID:    entityID,
		ReadyAt:     dueAt,
		RemainingMs: remaining,
		Actor:       actor,
		Step: SpawnLeashReturnStepSnapshot{
			SpawnLeashSnapshot: worldruntime.SpawnLeashSnapshotFromEvaluation(plan.Evaluation),
			Next:               worldruntime.PositionSnapshotFromPosition(plan.Next),
			Complete:           plan.Complete,
		},
	}, true
}

func (r *gameRuntime) pruneSpawnGroupHomewardStepSchedules() {
	r.restoreSpawnGroupHomewardStepDueAtSnapshot(r.spawnGroupHomewardStepDueAtSnapshot())
}

func (r *gameRuntime) flushDueSpawnGroupHomewardSteps() {
	if r == nil {
		return
	}
	for _, entityID := range r.dueSpawnGroupHomewardStepIDs() {
		step, ok := r.stepSpawnGroupHomeward(entityID, r.effectiveSpawnGroupMaxStep(entityID), true, false)
		if !ok {
			if r.spawnGroupHomewardStepStillEligible(entityID) {
				r.scheduleSpawnGroupHomewardStep(entityID)
				continue
			}
			r.clearSpawnGroupHomewardStep(entityID)
			continue
		}
		if step.Step.Complete || !r.spawnGroupHomewardStepStillEligible(entityID) {
			r.clearSpawnGroupHomewardStep(entityID)
			r.syncSpawnGroupRoamStepScheduleForEntity(entityID)
			continue
		}
	}
}

// StepSpawnGroupHomeward is the loopback operator companion to
// StepSpawnGroupReturnHome. It applies one within-radius homeward step and
// refreshes the pending automatic homeward deadline from the manual step time
// when the actor is still eligible. Dead, return_required, and engaged actors
// stay fail-closed on the same path the pending-frame executor already uses.
func (r *gameRuntime) StepSpawnGroupHomeward(entityID uint64, maxStep int32) (SpawnGroupReturnStepSnapshot, bool) {
	if maxStep <= 0 {
		maxStep = r.effectiveSpawnGroupMaxStep(entityID)
	}
	return r.stepSpawnGroupHomeward(entityID, maxStep, true, true)
}

func (r *gameRuntime) stepSpawnGroupHomeward(entityID uint64, maxStep int32, reschedule, operator bool) (SpawnGroupReturnStepSnapshot, bool) {
	if r == nil || r.sharedWorld == nil || entityID == 0 || maxStep <= 0 {
		return SpawnGroupReturnStepSnapshot{}, false
	}

	r.staticActorMu.Lock()
	defer r.staticActorMu.Unlock()

	current := r.sharedWorld.StaticActors()
	idx := staticActorSnapshotIndex(current, entityID)
	if idx == -1 || current[idx].SpawnGroupRef == "" || current[idx].Dead {
		r.clearSpawnGroupHomewardStep(entityID)
		return SpawnGroupReturnStepSnapshot{}, false
	}
	if current[idx].SpawnLeash == nil || current[idx].SpawnLeash.ReturnRequired || current[idx].SpawnLeash.Status != worldruntime.SpawnLeashStatusWithinRadius {
		r.clearSpawnGroupHomewardStep(entityID)
		return SpawnGroupReturnStepSnapshot{}, false
	}

	r.sharedWorld.mu.Lock()
	engagedBy := r.sharedWorld.staticActorCombatEngagedBy[entityID]
	r.sharedWorld.mu.Unlock()
	if engagedBy != 0 {
		r.clearSpawnGroupHomewardStep(entityID)
		return SpawnGroupReturnStepSnapshot{}, false
	}

	plan, ok := r.sharedWorld.PlanSpawnGroupHomewardStep(entityID, maxStep)
	if !ok {
		r.clearSpawnGroupHomewardStep(entityID)
		return SpawnGroupReturnStepSnapshot{}, false
	}
	if plan.Complete && plan.Next.Equal(worldruntime.NewPosition(current[idx].MapIndex, current[idx].X, current[idx].Y)) {
		r.clearSpawnGroupHomewardStep(entityID)
		return SpawnGroupReturnStepSnapshot{
			Actor: current[idx],
			Step: SpawnLeashReturnStepSnapshot{
				SpawnLeashSnapshot: worldruntime.SpawnLeashSnapshotFromEvaluation(plan.Evaluation),
				Next:               worldruntime.PositionSnapshotFromPosition(plan.Next),
				Complete:           true,
			},
		}, true
	}

	target := cloneStaticActorSnapshots(current)
	target[idx].MapIndex = plan.Next.MapIndex
	target[idx].X = plan.Next.X
	target[idx].Y = plan.Next.Y
	if !r.persistStaticActorSnapshot(target) {
		return SpawnGroupReturnStepSnapshot{}, false
	}
	stepped, ok, speedDeliveries := r.sharedWorld.StepSpawnGroupHomeward(entityID, maxStep)
	if !ok {
		_ = r.persistStaticActorSnapshot(current)
		return SpawnGroupReturnStepSnapshot{}, false
	}
	if operator {
		r.enqueueDeferredSpawnGroupChangeSpeed(speedDeliveries)
	} else {
		r.queueSpawnGroupHomewardChangeSpeed(speedDeliveries)
	}
	if stepped.Step.Complete || stepped.Actor.SpawnLeash == nil || stepped.Actor.SpawnLeash.Status != worldruntime.SpawnLeashStatusWithinRadius || !r.spawnGroupHomewardStepStillEligible(entityID) {
		r.clearSpawnGroupHomewardStep(entityID)
	} else if reschedule {
		r.scheduleSpawnGroupHomewardStep(entityID)
	}
	return stepped, true
}

func (r *gameRuntime) flushProximitySpawnGroupAggroAcquisition() {
	if r == nil || r.sharedWorld == nil {
		return
	}
	acquired, suppressCleared := r.sharedWorld.AcquireProximitySpawnGroupAggro()
	for _, entityID := range acquired {
		r.syncSpawnGroupChaseStepScheduleForEntity(entityID)
		// Engagement acquisition clears any remaining suppress overlay for that actor.
		_ = r.persistSpawnGroupCombatState(entityID)
	}
	for _, entityID := range suppressCleared {
		_ = r.persistSpawnGroupCombatState(entityID)
	}
}

// spawnGroupPackMemberPrefix returns the authored pack prefix for a multi-count
// regen member ref `{prefix}.mNN` (NN in 01..08). One-count refs without that
// suffix stay independent and do not participate in pack assist.
func spawnGroupPackMemberPrefix(ref string) (string, bool) {
	if ref == "" || !worldruntime.ValidStaticActorSpawnGroupRef(ref) {
		return "", false
	}
	lastDot := strings.LastIndexByte(ref, '.')
	if lastDot <= 0 || lastDot+1 >= len(ref) {
		return "", false
	}
	member := ref[lastDot+1:]
	if len(member) != 3 || member[0] != 'm' || member[1] < '0' || member[1] > '9' || member[2] < '0' || member[2] > '9' {
		return "", false
	}
	index := int(member[1]-'0')*10 + int(member[2]-'0')
	if index < 1 || index > 8 {
		return "", false
	}
	prefix := ref[:lastDot]
	if prefix == "" || !worldruntime.ValidStaticActorSpawnGroupRef(prefix) {
		return "", false
	}
	return prefix, true
}

// applySpawnGroupPackAssistEngagement copies the hit member's owner lock onto
// other live same-prefix `{ref}.mNN` siblings. It does not invent a pack object,
// arm chase/MOVE, rewrite respawn due-at, steal a different live owner, or
// engage dead / return-required members.
func (r *gameRuntime) applySpawnGroupPackAssistEngagement(hitEntityID uint64, subjectID uint64) []uint64 {
	if r == nil || r.sharedWorld == nil || r.sharedWorld.entities == nil || hitEntityID == 0 || subjectID == 0 {
		return nil
	}
	hit, ok := r.SpawnGroup(hitEntityID)
	if !ok || hit.Dead || hit.SpawnGroupRef == "" {
		return nil
	}
	prefix, ok := spawnGroupPackMemberPrefix(hit.SpawnGroupRef)
	if !ok {
		return nil
	}
	if !r.sharedWorld.StaticActorCombatEngagedBySubject(hitEntityID, subjectID) {
		return nil
	}

	assisted := make([]uint64, 0)
	for _, sibling := range r.SpawnGroups() {
		if sibling.EntityID == 0 || sibling.EntityID == hitEntityID || sibling.Dead || sibling.MapIndex != hit.MapIndex {
			continue
		}
		siblingPrefix, ok := spawnGroupPackMemberPrefix(sibling.SpawnGroupRef)
		if !ok || siblingPrefix != prefix {
			continue
		}
		if sibling.SpawnLeash != nil && sibling.SpawnLeash.ReturnRequired {
			continue
		}
		if !staticActorSpawnGroupAggroLiteCombatKind(sibling.CombatProfile) {
			continue
		}

		r.sharedWorld.mu.Lock()
		actor, ok := r.sharedWorld.entities.StaticActor(sibling.EntityID)
		if !ok || actor.Entity.ID == 0 || actor.SpawnGroupRef != sibling.SpawnGroupRef {
			r.sharedWorld.mu.Unlock()
			continue
		}
		if currentHP, hpOK := r.sharedWorld.staticActorCombatHP[sibling.EntityID]; hpOK && currentHP == 0 {
			r.sharedWorld.mu.Unlock()
			continue
		}
		if _, waiting := r.sharedWorld.staticActorCombatRespawnAt[sibling.EntityID]; waiting {
			r.sharedWorld.mu.Unlock()
			continue
		}
		if existing := r.sharedWorld.staticActorCombatEngagedBy[sibling.EntityID]; existing != 0 {
			r.sharedWorld.mu.Unlock()
			continue
		}
		r.sharedWorld.setStaticActorCombatEngagementLocked(sibling.EntityID, subjectID)
		copied := r.sharedWorld.staticActorCombatEngagedBy[sibling.EntityID] == subjectID
		r.sharedWorld.mu.Unlock()
		if !copied {
			continue
		}
		assisted = append(assisted, sibling.EntityID)
		_ = r.persistSpawnGroupCombatState(sibling.EntityID)
	}
	sort.Slice(assisted, func(i int, j int) bool { return assisted[i] < assisted[j] })
	return assisted
}

func spawnGroupChaseSquaredDistance(left worldruntime.Position, right worldruntime.Position) int64 {
	dx := int64(left.X) - int64(right.X)
	dy := int64(left.Y) - int64(right.Y)
	return dx*dx + dy*dy
}

func spawnGroupChaseCellOccupied(entityID uint64, actors []StaticActorSnapshot, players []worldruntime.Position, cell worldruntime.Position) bool {
	if !cell.Valid() {
		return false
	}
	for _, actor := range actors {
		if actor.EntityID == 0 || actor.EntityID == entityID || actor.Dead {
			continue
		}
		if actor.MapIndex != cell.MapIndex || actor.X != cell.X || actor.Y != cell.Y {
			continue
		}
		return true
	}
	for _, player := range players {
		if player.Equal(cell) {
			return true
		}
	}
	return false
}

func spawnGroupChaseDetourReversesDominantAxis(current worldruntime.Position, preferred worldruntime.Position, candidate worldruntime.Position) bool {
	dx := preferred.X - current.X
	dy := preferred.Y - current.Y
	absDX := dx
	if absDX < 0 {
		absDX = -absDX
	}
	absDY := dy
	if absDY < 0 {
		absDY = -absDY
	}
	if absDX > absDY {
		return (dx > 0 && candidate.X < current.X) || (dx < 0 && candidate.X > current.X)
	}
	if absDY > absDX {
		return (dy > 0 && candidate.Y < current.Y) || (dy < 0 && candidate.Y > current.Y)
	}
	return (dx > 0 && candidate.X < current.X) || (dx < 0 && candidate.X > current.X) ||
		(dy > 0 && candidate.Y < current.Y) || (dy < 0 && candidate.Y > current.Y)
}

func applySpawnGroupChaseOccupancyDetour(entityID uint64, actors []StaticActorSnapshot, players []worldruntime.Position, plan worldruntime.SpawnChaseStepPlan, maxStep int32) worldruntime.SpawnChaseStepPlan {
	if maxStep <= 0 || !plan.Next.Valid() || !plan.Evaluation.Current.Valid() {
		return plan
	}
	current := plan.Evaluation.Current
	if plan.Complete && plan.Next.Equal(current) {
		return plan
	}
	if !plan.Next.SameMap(current) || !spawnGroupChaseCellOccupied(entityID, actors, players, plan.Next) {
		return plan
	}
	preferred := plan.Next
	home := plan.Evaluation.Home
	radius := plan.Evaluation.Radius
	best := worldruntime.Position{}
	bestDist := int64(-1)
	found := false
	for delta := int32(1); delta <= maxStep; delta++ {
		candidates := [4]worldruntime.Position{
			worldruntime.NewPosition(current.MapIndex, current.X+delta, current.Y),
			worldruntime.NewPosition(current.MapIndex, current.X-delta, current.Y),
			worldruntime.NewPosition(current.MapIndex, current.X, current.Y+delta),
			worldruntime.NewPosition(current.MapIndex, current.X, current.Y-delta),
		}
		for _, candidate := range candidates {
			if !candidate.Valid() || candidate.Equal(current) || candidate.Equal(preferred) {
				continue
			}
			if current.Y == preferred.Y && candidate.Y == current.Y {
				continue
			}
			if current.X == preferred.X && candidate.X == current.X {
				continue
			}
			if spawnGroupChaseDetourReversesDominantAxis(current, preferred, candidate) {
				continue
			}
			leash, ok := worldruntime.EvaluateSpawnLeash(home, candidate, radius)
			if !ok || leash.ReturnRequired {
				continue
			}
			if spawnGroupChaseCellOccupied(entityID, actors, players, candidate) {
				continue
			}
			dist := spawnGroupChaseSquaredDistance(candidate, preferred)
			if !found || dist < bestDist || (dist == bestDist && (candidate.Y > best.Y || (candidate.Y == best.Y && candidate.X > best.X))) {
				best = candidate
				bestDist = dist
				found = true
			}
		}
	}
	if !found {
		plan.Next = current
		plan.Complete = true
		return plan
	}
	plan.Next = best
	plan.Complete = false
	return plan
}

func (r *gameRuntime) applySpawnGroupChaseStepPlan(entityID uint64, plan worldruntime.SpawnChaseStepPlan) (SpawnGroupReturnStepSnapshot, bool) {
	snapshot, ok, speedDeliveries, markerDeliveries := r.applySpawnGroupChaseStepPlanLocked(entityID, plan)
	r.queueSpawnGroupChaseChangeSpeed(speedDeliveries)
	r.queueSpawnGroupChaseTargetMarker(markerDeliveries)
	return snapshot, ok
}

func (r *gameRuntime) applySpawnGroupChaseStepPlanLocked(entityID uint64, plan worldruntime.SpawnChaseStepPlan) (SpawnGroupReturnStepSnapshot, bool, []spawnGroupChaseChangeSpeedDelivery, []spawnGroupChaseTargetMarkerDelivery) {
	if r == nil || r.sharedWorld == nil || r.sharedWorld.entities == nil || entityID == 0 || !plan.Next.Valid() {
		return SpawnGroupReturnStepSnapshot{}, false, nil, nil
	}
	world := r.sharedWorld
	world.mu.Lock()
	defer world.mu.Unlock()
	actor, ok := world.entities.StaticActor(entityID)
	if !ok || actor.SpawnGroupRef == "" {
		return SpawnGroupReturnStepSnapshot{}, false, nil, nil
	}
	currentHP, ok := world.ensureStaticActorCombatCurrentHPLocked(actor)
	if !ok || currentHP == 0 {
		return SpawnGroupReturnStepSnapshot{}, false, nil, nil
	}
	snapshotFor := func(updated worldruntime.StaticEntity, complete bool) SpawnGroupReturnStepSnapshot {
		return SpawnGroupReturnStepSnapshot{
			Actor: world.markStaticActorSnapshotStateLocked(staticActorSnapshot(world.topology, updated)),
			Step: SpawnLeashReturnStepSnapshot{
				SpawnLeashSnapshot: worldruntime.SpawnLeashSnapshotFromEvaluation(plan.Evaluation),
				Next:               worldruntime.PositionSnapshotFromPosition(plan.Next),
				Complete:           complete,
			},
		}
	}
	if plan.Complete && plan.Next.Equal(actor.Position) {
		return snapshotFor(actor, true), true, nil, nil
	}
	if !plan.Next.SameMap(actor.Position) {
		return SpawnGroupReturnStepSnapshot{}, false, nil, nil
	}
	steppedActor := actor
	steppedActor.Position = plan.Next
	targetDiff := world.scopesLocked().RelocateStaticActorTargetDiff(actor, steppedActor)
	updated, ok := world.entities.UpdateStaticActor(steppedActor)
	if !ok {
		return SpawnGroupReturnStepSnapshot{}, false, nil, nil
	}
	var speedDeliveries []spawnGroupChaseChangeSpeedDelivery
	var markerDeliveries []spawnGroupChaseTargetMarkerDelivery
	if moveRaw, moveEncodable := encodeStaticActorChaseMoveFrame(updated); moveEncodable {
		for _, target := range targetDiff.RetainedVisibleTargets {
			if characterAtBootstrapHPFloor(target.Character) {
				continue
			}
			world.enqueueToEntityLocked(target.Entity.ID, [][]byte{moveRaw})
		}
		if speedRaw, speedEncodable := encodeStaticActorChangeSpeedFrame(updated); speedEncodable {
			for _, target := range targetDiff.RetainedVisibleTargets {
				if characterAtBootstrapHPFloor(target.Character) {
					continue
				}
				speedDeliveries = append(speedDeliveries, spawnGroupChaseChangeSpeedDelivery{
					entityID: target.Entity.ID,
					frame:    append([]byte(nil), speedRaw...),
				})
			}
		}
		if markerRaw, markerEncodable := encodeSelectedTargetMarkerUpdateFrame(updated); markerEncodable {
			for _, target := range targetDiff.RetainedVisibleTargets {
				if characterAtBootstrapHPFloor(target.Character) {
					continue
				}
				selectedVID, selected := world.sessionCombatTargetLocked(target.Entity.ID)
				if !selected || selectedVID != markerTargetVID(updated) {
					continue
				}
				markerDeliveries = append(markerDeliveries, spawnGroupChaseTargetMarkerDelivery{
					entityID:  target.Entity.ID,
					targetVID: selectedVID,
					frame:     append([]byte(nil), markerRaw...),
				})
			}
		}
	}
	if deleteRaw, deleteEncodable := encodeStaticActorDeleteFrame(actor); deleteEncodable {
		for _, target := range targetDiff.RemovedVisibleTargets {
			if characterAtBootstrapHPFloor(target.Character) {
				continue
			}
			world.enqueueToEntityLocked(target.Entity.ID, [][]byte{deleteRaw})
		}
	}
	if addFrames := world.encodeStaticActorVisibilityStateFramesLocked(updated); len(addFrames) > 0 {
		for _, target := range targetDiff.AddedVisibleTargets {
			if characterAtBootstrapHPFloor(target.Character) {
				continue
			}
			world.enqueueToEntityLocked(target.Entity.ID, addFrames)
		}
	}
	return snapshotFor(updated, plan.Complete), true, speedDeliveries, markerDeliveries
}

func encodeStaticActorChangeSpeedFrame(actor worldruntime.StaticEntity) ([]byte, bool) {
	vid, ok := staticActorVisibilityVID(actor)
	if !ok {
		return nil, false
	}
	return worldproto.EncodeChangeSpeed(worldproto.ChangeSpeedPacket{
		VID:         vid,
		MovingSpeed: worldproto.BootstrapCharacterMovingSpeed,
	}), true
}

func (r *gameRuntime) queueSpawnGroupChaseChangeSpeed(deliveries []spawnGroupChaseChangeSpeedDelivery) {
	if r == nil || len(deliveries) == 0 {
		return
	}
	r.chaseSpeedMu.Lock()
	defer r.chaseSpeedMu.Unlock()
	r.chaseSpeeds = append(r.chaseSpeeds, deliveries...)
}

func (r *gameRuntime) flushPendingSpawnGroupChaseChangeSpeed() {
	if r == nil || r.sharedWorld == nil {
		return
	}
	r.chaseSpeedMu.Lock()
	deliveries := r.chaseSpeeds
	r.chaseSpeeds = nil
	r.chaseSpeedMu.Unlock()
	r.enqueueDeferredSpawnGroupChangeSpeed(deliveries)
	r.flushPendingSpawnGroupChaseTargetMarker()
}

func (r *gameRuntime) queueSpawnGroupHomewardChangeSpeed(deliveries []spawnGroupChaseChangeSpeedDelivery) {
	if r == nil || len(deliveries) == 0 {
		return
	}
	r.homewardSpeedMu.Lock()
	defer r.homewardSpeedMu.Unlock()
	r.homewardSpeeds = append(r.homewardSpeeds, deliveries...)
}

func (r *gameRuntime) flushPendingSpawnGroupHomewardChangeSpeed() {
	if r == nil || r.sharedWorld == nil {
		return
	}
	r.homewardSpeedMu.Lock()
	deliveries := r.homewardSpeeds
	r.homewardSpeeds = nil
	r.homewardSpeedMu.Unlock()
	r.enqueueDeferredSpawnGroupChangeSpeed(deliveries)
}

func (r *gameRuntime) enqueueDeferredSpawnGroupChangeSpeed(deliveries []spawnGroupChaseChangeSpeedDelivery) {
	if r == nil || r.sharedWorld == nil {
		return
	}
	for _, delivery := range deliveries {
		if delivery.entityID == 0 || len(delivery.frame) == 0 {
			continue
		}
		owner, ok := r.sharedWorld.playerCharacter(delivery.entityID)
		if !ok || characterAtBootstrapHPFloor(owner) {
			continue
		}
		r.sharedWorld.EnqueueToEntity(delivery.entityID, [][]byte{delivery.frame})
	}
}

func markerTargetVID(actor worldruntime.StaticEntity) uint32 {
	vid, ok := staticActorVisibilityVID(actor)
	if !ok {
		return 0
	}
	return vid
}

func encodeSelectedTargetMarkerUpdateFrame(actor worldruntime.StaticEntity) ([]byte, bool) {
	vid, ok := staticActorVisibilityVID(actor)
	if !ok || vid == 0 {
		return nil, false
	}
	return combatproto.EncodeServerTargetUpdate(combatproto.ServerTargetUpdatePacket{
		ID: int32(vid),
		X:  actor.Position.X,
		Y:  actor.Position.Y,
	}), true
}

func (r *gameRuntime) queueSpawnGroupChaseTargetMarker(deliveries []spawnGroupChaseTargetMarkerDelivery) {
	if r == nil || len(deliveries) == 0 {
		return
	}
	r.chaseMarkerMu.Lock()
	defer r.chaseMarkerMu.Unlock()
	r.chaseMarkers = append(r.chaseMarkers, deliveries...)
}

func (r *gameRuntime) flushPendingSpawnGroupChaseTargetMarker() {
	if r == nil || r.sharedWorld == nil {
		return
	}
	r.chaseMarkerMu.Lock()
	deliveries := r.chaseMarkers
	r.chaseMarkers = nil
	r.chaseMarkerMu.Unlock()
	for _, delivery := range deliveries {
		if delivery.entityID == 0 || delivery.targetVID == 0 || len(delivery.frame) == 0 {
			continue
		}
		owner, ok := r.sharedWorld.playerCharacter(delivery.entityID)
		if !ok || characterAtBootstrapHPFloor(owner) {
			continue
		}
		r.sharedWorld.EnqueueToEntity(delivery.entityID, [][]byte{delivery.frame})
	}
}

func (r *gameRuntime) stepSpawnGroupChase(entityID uint64, maxStep int32, reschedule bool) (SpawnGroupReturnStepSnapshot, bool) {
	if r == nil || r.sharedWorld == nil || entityID == 0 || maxStep <= 0 {
		return SpawnGroupReturnStepSnapshot{}, false
	}

	r.staticActorMu.Lock()
	defer r.staticActorMu.Unlock()

	current := r.sharedWorld.StaticActors()
	idx := staticActorSnapshotIndex(current, entityID)
	if idx == -1 || current[idx].SpawnGroupRef == "" || current[idx].Dead {
		r.clearSpawnGroupChaseStep(entityID)
		r.clearSpawnGroupHomewardStep(entityID)
		return SpawnGroupReturnStepSnapshot{}, false
	}
	if current[idx].SpawnLeash != nil && current[idx].SpawnLeash.ReturnRequired {
		r.clearSpawnGroupChaseStep(entityID)
		r.clearSpawnGroupHomewardStep(entityID)
		return SpawnGroupReturnStepSnapshot{}, false
	}

	r.sharedWorld.mu.Lock()
	engagedBy, engaged := r.sharedWorld.staticActorCombatEngagedBy[entityID]
	r.sharedWorld.mu.Unlock()
	if !engaged || engagedBy == 0 {
		r.clearSpawnGroupChaseStep(entityID)
		r.clearSpawnGroupHomewardStep(entityID)
		return SpawnGroupReturnStepSnapshot{}, false
	}
	owner, ok := r.sharedWorld.playerCharacter(engagedBy)
	if !ok || characterAtBootstrapHPFloor(owner) {
		r.clearSpawnGroupChaseStep(entityID)
		r.clearSpawnGroupHomewardStep(entityID)
		return SpawnGroupReturnStepSnapshot{}, false
	}
	ownerPos := r.sharedWorld.spawnAggroCandidatePositionLocked(owner)
	plan, ok := r.sharedWorld.PlanSpawnGroupChaseStep(entityID, ownerPos, maxStep)
	if !ok {
		r.clearSpawnGroupChaseStep(entityID)
		r.clearSpawnGroupHomewardStep(entityID)
		return SpawnGroupReturnStepSnapshot{}, false
	}
	plan = applySpawnGroupChaseOccupancyDetour(entityID, current, r.sharedWorld.spawnChasePlayerOccupancy(engagedBy), plan, maxStep)
	if plan.Complete && plan.Next.Equal(worldruntime.NewPosition(current[idx].MapIndex, current[idx].X, current[idx].Y)) {
		r.clearSpawnGroupChaseStep(entityID)
		r.clearSpawnGroupHomewardStep(entityID)
		return SpawnGroupReturnStepSnapshot{
			Actor: current[idx],
			Step: SpawnLeashReturnStepSnapshot{
				SpawnLeashSnapshot: worldruntime.SpawnLeashSnapshotFromEvaluation(plan.Evaluation),
				Next:               worldruntime.PositionSnapshotFromPosition(plan.Next),
				Complete:           true,
			},
		}, true
	}

	target := cloneStaticActorSnapshots(current)
	target[idx].MapIndex = plan.Next.MapIndex
	target[idx].X = plan.Next.X
	target[idx].Y = plan.Next.Y
	if !r.persistStaticActorSnapshot(target) {
		return SpawnGroupReturnStepSnapshot{}, false
	}
	stepped, ok := r.applySpawnGroupChaseStepPlan(entityID, plan)
	if !ok {
		_ = r.persistStaticActorSnapshot(current)
		return SpawnGroupReturnStepSnapshot{}, false
	}
	if stepped.Step.Complete || stepped.Actor.SpawnLeash == nil || stepped.Actor.SpawnLeash.ReturnRequired || !r.spawnGroupChaseStepStillEligible(entityID) {
		r.clearSpawnGroupChaseStep(entityID)
		r.clearSpawnGroupHomewardStep(entityID)
	} else if reschedule {
		r.scheduleSpawnGroupChaseStep(entityID)
	}
	return stepped, true
}

func (r *gameRuntime) RelocateCharacter(name string, mapIndex uint32, x int32, y int32) bool {
	_, ok := r.TransferCharacter(name, mapIndex, x, y)
	return ok
}

func (r *gameRuntime) TransferCharacter(name string, mapIndex uint32, x int32, y int32) (RelocationPreview, bool) {
	if r == nil || r.sharedWorld == nil {
		return RelocationPreview{}, false
	}
	return r.sharedWorld.TransferCharacter(name, mapIndex, x, y)
}

func (r *gameRuntime) PreviewRelocation(name string, mapIndex uint32, x int32, y int32) (RelocationPreview, bool) {
	if r == nil || r.sharedWorld == nil {
		return RelocationPreview{}, false
	}
	return r.sharedWorld.PreviewRelocation(name, mapIndex, x, y)
}

func (r *gameRuntime) ConnectedCharacters() []ConnectedCharacterSnapshot {
	if r == nil || r.sharedWorld == nil {
		return nil
	}
	return r.sharedWorld.ConnectedCharacters()
}

func (r *gameRuntime) ConnectedCharacterSnapshot(name string) (ConnectedCharacterSnapshot, bool) {
	if r == nil || r.sharedWorld == nil {
		return ConnectedCharacterSnapshot{}, false
	}
	return r.sharedWorld.ConnectedCharacterSnapshot(name)
}

func (r *gameRuntime) CharacterVisibility() []CharacterVisibilitySnapshot {
	if r == nil || r.sharedWorld == nil {
		return nil
	}
	return r.sharedWorld.CharacterVisibility()
}

func (r *gameRuntime) CharacterVisibilitySnapshot(name string) (CharacterVisibilitySnapshot, bool) {
	if r == nil || r.sharedWorld == nil {
		return CharacterVisibilitySnapshot{}, false
	}
	return r.sharedWorld.CharacterVisibilitySnapshot(name)
}

func (r *gameRuntime) CombatTargetSnapshots() []CombatTargetSnapshot {
	if r == nil || r.sharedWorld == nil {
		return nil
	}
	return r.sharedWorld.CombatTargetSnapshots()
}

func (r *gameRuntime) CombatTargetSnapshotsForMap(mapIndex uint32) ([]CombatTargetSnapshot, bool) {
	if r == nil || r.sharedWorld == nil {
		return nil, false
	}
	return r.sharedWorld.CombatTargetSnapshotsForMap(mapIndex)
}

func (r *gameRuntime) StaticActorRespawns() []StaticActorRespawnSnapshot {
	if r == nil || r.sharedWorld == nil {
		return nil
	}
	return r.sharedWorld.StaticActorRespawns()
}

func (r *gameRuntime) StaticActorRespawn(entityID uint64) (StaticActorRespawnSnapshot, bool) {
	if r == nil || r.sharedWorld == nil {
		return StaticActorRespawnSnapshot{}, false
	}
	return r.sharedWorld.StaticActorRespawn(entityID)
}

func (r *gameRuntime) StaticActorRespawnsForMap(mapIndex uint32) ([]StaticActorRespawnSnapshot, bool) {
	if r == nil || r.sharedWorld == nil {
		return nil, false
	}
	return r.sharedWorld.StaticActorRespawnsForMap(mapIndex)
}

func (r *gameRuntime) InteractionVisibility() []CharacterInteractionVisibilitySnapshot {
	if r == nil || r.sharedWorld == nil {
		return nil
	}
	base := r.sharedWorld.InteractionVisibility()
	out := make([]CharacterInteractionVisibilitySnapshot, 0, len(base))
	for _, entry := range base {
		out = append(out, r.resolveInteractionVisibilitySnapshot(entry))
	}
	return out
}

func (r *gameRuntime) InteractionVisibilitySnapshot(name string) (CharacterInteractionVisibilitySnapshot, bool) {
	if r == nil || r.sharedWorld == nil {
		return CharacterInteractionVisibilitySnapshot{}, false
	}
	entry, ok := r.sharedWorld.InteractionVisibilitySnapshot(name)
	if !ok {
		return CharacterInteractionVisibilitySnapshot{}, false
	}
	return r.resolveInteractionVisibilitySnapshot(entry), true
}

func (r *gameRuntime) resolveInteractionVisibilitySnapshot(entry worldruntime.CharacterInteractionVisibilitySnapshot) CharacterInteractionVisibilitySnapshot {
	resolved := make([]InteractableStaticActorVisibilitySnapshot, 0, len(entry.VisibleInteractableStaticActors))
	for _, actor := range entry.VisibleInteractableStaticActors {
		resolvedActor := InteractableStaticActorVisibilitySnapshot{StaticActorSnapshot: actor}
		definition, ok := r.ResolveInteractionDefinition(actor.InteractionKind, actor.InteractionRef)
		if !ok {
			resolvedActor.ResolutionFailure = staticActorInteractionFailureDefinitionNotFound
			resolved = append(resolved, resolvedActor)
			continue
		}
		preview, ok := r.interactionDefinitionVisibilityPreview(entry.Name, actor.Name, definition)
		if !ok {
			resolvedActor.ResolutionFailure = staticActorInteractionFailureUnsupportedKind
			resolved = append(resolved, resolvedActor)
			continue
		}
		resolvedActor.Preview = compactInteractionPreview(preview)
		resolved = append(resolved, resolvedActor)
	}
	return CharacterInteractionVisibilitySnapshot{ConnectedCharacterSnapshot: entry.ConnectedCharacterSnapshot, VisibleInteractableStaticActors: resolved}
}

func (r *gameRuntime) MapOccupancy() []MapOccupancySnapshot {
	if r == nil || r.sharedWorld == nil {
		return nil
	}
	return r.sharedWorld.MapOccupancy()
}

func (r *gameRuntime) MapOccupancySnapshot(mapIndex uint32) (MapOccupancySnapshot, bool) {
	if r == nil || r.sharedWorld == nil {
		return MapOccupancySnapshot{}, false
	}
	return r.sharedWorld.MapOccupancySnapshot(mapIndex)
}

func (r *gameRuntime) GroundItems() []GroundItemSnapshot {
	if r == nil || r.sharedWorld == nil {
		return nil
	}
	return r.sharedWorld.GroundItems()
}

func (r *gameRuntime) GroundItem(vid uint32) (GroundItemSnapshot, bool) {
	if r == nil || r.sharedWorld == nil {
		return GroundItemSnapshot{}, false
	}
	return r.sharedWorld.GroundItem(vid)
}

func (r *gameRuntime) GroundItemsForMap(mapIndex uint32) ([]GroundItemSnapshot, bool) {
	if r == nil || r.sharedWorld == nil {
		return nil, false
	}
	return r.sharedWorld.GroundItemsForMap(mapIndex)
}

func (r *gameRuntime) RuntimeConfigSnapshot() RuntimeConfigSnapshot {
	if r == nil || r.sharedWorld == nil {
		return RuntimeConfigSnapshot{}
	}
	topology := r.sharedWorld.topology
	snapshot := RuntimeConfigSnapshot{
		LocalChannelID: topology.LocalChannelID(),
		VisibilityMode: "whole_map",
	}
	switch policy := topology.VisibilityPolicy().(type) {
	case worldruntime.RadiusVisibilityPolicy:
		snapshot.VisibilityMode = "radius"
		snapshot.VisibilityRadius = policy.Radius
		snapshot.VisibilitySectorSize = policy.SectorSize
	case worldruntime.SectorVisibilityPolicy:
		snapshot.VisibilityMode = "sector_bucket"
		snapshot.VisibilitySectorSize = policy.SectorSize
	case worldruntime.WholeMapVisibilityPolicy:
		// keep defaults
	default:
		snapshot.VisibilityMode = "custom"
	}
	snapshot.Persistence = runtimePersistenceConfigSnapshot(r)
	snapshot.Database = runtimeDatabaseConfigSnapshot(r)
	return snapshot
}

func runtimeDatabaseConfigSnapshot(r *gameRuntime) DatabaseConfigSnapshot {
	if r == nil {
		return DatabaseConfigSnapshot{}
	}
	driver := strings.TrimSpace(r.config.DatabaseDriver)
	dsn := strings.TrimSpace(r.config.DatabaseDSN)
	return DatabaseConfigSnapshot{
		Configured:    driver != "" && dsn != "",
		Driver:        driver,
		DSNConfigured: dsn != "",
	}
}

func runtimePersistenceConfigSnapshot(r *gameRuntime) PersistenceConfigSnapshot {
	if r == nil {
		return PersistenceConfigSnapshot{}
	}
	return PersistenceConfigSnapshot{
		LoginTicketStoreDir:   loginTicketStoreDir(r.loginTicketStore),
		AccountStoreDir:       accountStoreDir(r.accountStore),
		StaticActorStorePath:  staticActorStorePath(r.staticStore),
		InteractionStorePath:  interactionStorePath(r.interactionStore),
		ItemTemplateStorePath: itemTemplateStorePath(r.itemStore),
		QuestStateStorePath:   questStateStorePath(r.questStateStore),
		GroundItemStorePath:   groundItemStorePath(r.groundItemStore),
		SafeboxStorePath:      safeboxStorePath(r.safeboxStore),
		CubeRecipeStorePath:   cubeRecipeStorePath(r.cubeStore),
	}
}

func loginTicketStoreDir(store loginticket.Store) string {
	if store == nil {
		return ""
	}
	if locator, ok := store.(interface{ Dir() string }); ok {
		return locator.Dir()
	}
	return ""
}

func accountStoreDir(store accountstore.Store) string {
	if store == nil {
		return ""
	}
	if locator, ok := store.(interface{ Dir() string }); ok {
		return locator.Dir()
	}
	return ""
}

func staticActorStorePath(store staticstore.Store) string {
	if store == nil {
		return ""
	}
	if locator, ok := store.(interface{ Path() string }); ok {
		return locator.Path()
	}
	return ""
}

func interactionStorePath(store interactionstore.Store) string {
	if store == nil {
		return ""
	}
	if locator, ok := store.(interface{ Path() string }); ok {
		return locator.Path()
	}
	return ""
}

func itemTemplateStorePath(store itemcatalog.Store) string {
	if store == nil {
		return ""
	}
	if locator, ok := store.(interface{ Path() string }); ok {
		return locator.Path()
	}
	return ""
}

func questStateStorePath(store queststate.Store) string {
	if store == nil {
		return ""
	}
	if locator, ok := store.(interface{ Path() string }); ok {
		return locator.Path()
	}
	return ""
}

func groundItemStorePath(store worldruntime.GroundItemStore) string {
	if store == nil {
		return ""
	}
	if locator, ok := store.(interface{ Path() string }); ok {
		return locator.Path()
	}
	return ""
}

func safeboxStorePath(store safeboxstore.Store) string {
	if store == nil {
		return ""
	}
	if locator, ok := store.(interface{ Path() string }); ok {
		return locator.Path()
	}
	return ""
}

func cubeRecipeStorePath(store cubestore.Store) string {
	if store == nil {
		return ""
	}
	if locator, ok := store.(interface{ Path() string }); ok {
		return locator.Path()
	}
	return ""
}

func accountBackupManifestStatus(accountStoreDir string) BackupManifestStatus {
	if strings.TrimSpace(accountStoreDir) == "" {
		return BackupManifestStatus{}
	}
	path := filepath.Join(accountStoreDir, accountstore.BackupManifestFilename)
	raw, status, ok := readBackupManifestStatusRaw(path)
	if !ok {
		return status
	}
	var manifest accountstore.BackupManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return status
	}
	status.Format = manifest.Format
	status.FileCount = len(manifest.Files)
	for _, file := range manifest.Files {
		status.SnapshotSizeBytes += file.SizeBytes
	}
	return status
}

func loginTicketBackupManifestStatus(loginTicketStoreDir string) BackupManifestStatus {
	if strings.TrimSpace(loginTicketStoreDir) == "" {
		return BackupManifestStatus{}
	}
	path := filepath.Join(loginTicketStoreDir, loginticket.BackupManifestFilename)
	raw, status, ok := readBackupManifestStatusRaw(path)
	if !ok {
		return status
	}
	var manifest loginticket.BackupManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return status
	}
	status.Format = manifest.Format
	status.FileCount = len(manifest.Files)
	for _, file := range manifest.Files {
		status.SnapshotSizeBytes += file.SizeBytes
	}
	return status
}

func itemTemplateBackupManifestStatus(itemTemplatePath string) BackupManifestStatus {
	if strings.TrimSpace(itemTemplatePath) == "" {
		return BackupManifestStatus{}
	}
	path := filepath.Join(filepath.Dir(itemTemplatePath), itemcatalog.BackupManifestFilename)
	raw, status, ok := readBackupManifestStatusRaw(path)
	if !ok {
		return status
	}
	var manifest itemcatalog.BackupManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return status
	}
	status.Format = manifest.Format
	status.FileCount = len(manifest.Files)
	for _, file := range manifest.Files {
		status.SnapshotSizeBytes += file.SizeBytes
	}
	return status
}

func questStateBackupManifestStatus(questStatePath string) BackupManifestStatus {
	if strings.TrimSpace(questStatePath) == "" {
		return BackupManifestStatus{}
	}
	path := filepath.Join(filepath.Dir(questStatePath), queststate.BackupManifestFilename)
	raw, status, ok := readBackupManifestStatusRaw(path)
	if !ok {
		return status
	}
	var manifest queststate.BackupManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return status
	}
	status.Format = manifest.Format
	status.FileCount = len(manifest.Files)
	for _, file := range manifest.Files {
		status.SnapshotSizeBytes += file.SizeBytes
	}
	return status
}

func groundItemBackupManifestStatus(groundItemPath string) BackupManifestStatus {
	if strings.TrimSpace(groundItemPath) == "" {
		return BackupManifestStatus{}
	}
	path := filepath.Join(filepath.Dir(groundItemPath), worldruntime.BackupManifestFilename)
	raw, status, ok := readBackupManifestStatusRaw(path)
	if !ok {
		return status
	}
	var manifest worldruntime.BackupManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return status
	}
	status.Format = manifest.Format
	status.FileCount = len(manifest.Files)
	for _, file := range manifest.Files {
		status.SnapshotSizeBytes += file.SizeBytes
	}
	return status
}

func safeboxBackupManifestStatus(safeboxPath string) BackupManifestStatus {
	if strings.TrimSpace(safeboxPath) == "" {
		return BackupManifestStatus{}
	}
	path := filepath.Join(filepath.Dir(safeboxPath), safeboxstore.BackupManifestFilename)
	raw, status, ok := readBackupManifestStatusRaw(path)
	if !ok {
		return status
	}
	var manifest safeboxstore.BackupManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return status
	}
	status.Format = manifest.Format
	status.FileCount = len(manifest.Files)
	for _, file := range manifest.Files {
		status.SnapshotSizeBytes += file.SizeBytes
	}
	return status
}

func staticActorBackupManifestStatus(staticActorPath string) BackupManifestStatus {
	if strings.TrimSpace(staticActorPath) == "" {
		return BackupManifestStatus{}
	}
	path := filepath.Join(filepath.Dir(staticActorPath), staticstore.BackupManifestFilename)
	raw, status, ok := readBackupManifestStatusRaw(path)
	if !ok {
		return status
	}
	var manifest staticstore.BackupManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return status
	}
	status.Format = manifest.Format
	status.FileCount = len(manifest.Files)
	for _, file := range manifest.Files {
		status.SnapshotSizeBytes += file.SizeBytes
	}
	return status
}

func interactionBackupManifestStatus(interactionPath string) BackupManifestStatus {
	if strings.TrimSpace(interactionPath) == "" {
		return BackupManifestStatus{}
	}
	path := filepath.Join(filepath.Dir(interactionPath), interactionstore.BackupManifestFilename)
	raw, status, ok := readBackupManifestStatusRaw(path)
	if !ok {
		return status
	}
	var manifest interactionstore.BackupManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return status
	}
	status.Format = manifest.Format
	status.FileCount = len(manifest.Files)
	for _, file := range manifest.Files {
		status.SnapshotSizeBytes += file.SizeBytes
	}
	return status
}

func readBackupManifestStatusRaw(path string) ([]byte, BackupManifestStatus, bool) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, BackupManifestStatus{}, false
	}
	status := BackupManifestStatus{Present: true, Path: path}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, status, false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, status, false
	}
	return raw, backupManifestStatusFromRaw(path, raw), true
}

func backupManifestStatusFromRaw(path string, raw []byte) BackupManifestStatus {
	checksum := sha256.Sum256(raw)
	return BackupManifestStatus{
		Present:           true,
		Path:              path,
		ManifestSizeBytes: int64(len(raw)),
		ManifestSHA256:    hex.EncodeToString(checksum[:]),
	}
}

func (r *gameRuntime) CombatTargetSnapshot(name string) (CombatTargetSnapshot, bool) {
	if r == nil || r.sharedWorld == nil {
		return CombatTargetSnapshot{}, false
	}
	return r.sharedWorld.CombatTargetSnapshotByName(name)
}

func (r *gameRuntime) InventorySnapshot(name string) (CharacterInventorySnapshot, bool) {
	state, ok := r.liveCharacterState(name)
	if !ok {
		return CharacterInventorySnapshot{}, false
	}
	return CharacterInventorySnapshot{
		Name:      state.Name,
		Inventory: append([]InventoryItemSnapshot(nil), state.Inventory...),
	}, true
}

func (r *gameRuntime) EquipmentSnapshot(name string) (CharacterEquipmentSnapshot, bool) {
	state, ok := r.liveCharacterState(name)
	if !ok {
		return CharacterEquipmentSnapshot{}, false
	}
	return CharacterEquipmentSnapshot{
		Name:      state.Name,
		Equipment: append([]EquipmentItemSnapshot(nil), state.Equipment...),
	}, true
}

func (r *gameRuntime) QuickslotsSnapshot(name string) (CharacterQuickslotsSnapshot, bool) {
	state, ok := r.liveCharacterState(name)
	if !ok {
		return CharacterQuickslotsSnapshot{}, false
	}
	return CharacterQuickslotsSnapshot{
		Name:       state.Name,
		Quickslots: append([]QuickslotSnapshot(nil), state.Quickslots...),
	}, true
}

func (r *gameRuntime) CurrencySnapshot(name string) (CharacterCurrencySnapshot, bool) {
	state, ok := r.liveCharacterState(name)
	if !ok {
		return CharacterCurrencySnapshot{}, false
	}
	return CharacterCurrencySnapshot{Name: state.Name, Gold: state.Gold}, true
}

func (r *gameRuntime) PointsSnapshot(name string) (CharacterPointsSnapshot, bool) {
	state, ok := r.liveCharacterState(name)
	if !ok {
		return CharacterPointsSnapshot{}, false
	}
	return CharacterPointsSnapshot{Name: state.Name, Points: state.Points}, true
}

func (r *gameRuntime) registerLiveCharacterSnapshotter(name string, login string, snapshotter liveCharacterStateSnapshotter, cloneLiveCharacter liveCharacterCloner, applyPersistedSnapshot liveCharacterPersistedSnapshotApplier) uint64 {
	if r == nil || snapshotter == nil || cloneLiveCharacter == nil {
		return 0
	}
	name = normalizeLiveCharacterName(name)
	if name == "" {
		return 0
	}
	r.liveCharacterMu.Lock()
	defer r.liveCharacterMu.Unlock()
	if r.liveCharactersByName == nil {
		r.liveCharactersByName = make(map[string]liveCharacterRegistration)
	}
	r.liveCharacterNextID++
	registrationID := r.liveCharacterNextID
	r.liveCharactersByName[name] = liveCharacterRegistration{
		id:                     registrationID,
		login:                  strings.TrimSpace(login),
		snapshotter:            snapshotter,
		cloneLiveCharacter:     cloneLiveCharacter,
		applyPersistedSnapshot: applyPersistedSnapshot,
	}
	return registrationID
}

func (r *gameRuntime) unregisterLiveCharacterSnapshotter(name string, registrationID uint64) {
	if r == nil || registrationID == 0 {
		return
	}
	name = normalizeLiveCharacterName(name)
	if name == "" {
		return
	}
	r.liveCharacterMu.Lock()
	defer r.liveCharacterMu.Unlock()
	registration, ok := r.liveCharactersByName[name]
	if !ok || registration.id != registrationID {
		return
	}
	delete(r.liveCharactersByName, name)
	if len(r.liveCharactersByName) == 0 {
		r.liveCharactersByName = nil
	}
}

func (r *gameRuntime) liveSelectedCharacterCount() int {
	if r == nil {
		return 0
	}
	r.liveCharacterMu.RLock()
	defer r.liveCharacterMu.RUnlock()
	return len(r.liveCharactersByName)
}

func (r *gameRuntime) liveCharacterState(name string) (liveCharacterStateSnapshot, bool) {
	if r == nil {
		return liveCharacterStateSnapshot{}, false
	}
	name = normalizeLiveCharacterName(name)
	if name == "" {
		return liveCharacterStateSnapshot{}, false
	}
	r.liveCharacterMu.RLock()
	registration, ok := r.liveCharactersByName[name]
	r.liveCharacterMu.RUnlock()
	if !ok || registration.snapshotter == nil {
		return liveCharacterStateSnapshot{}, false
	}
	return registration.snapshotter()
}

func (r *gameRuntime) applyLiveCharacterPersistedSnapshot(name string, updated loginticket.Character) bool {
	if r == nil {
		return false
	}
	name = normalizeLiveCharacterName(name)
	if name == "" {
		return false
	}
	r.liveCharacterMu.RLock()
	registration, ok := r.liveCharactersByName[name]
	r.liveCharacterMu.RUnlock()
	if !ok || registration.applyPersistedSnapshot == nil {
		return false
	}
	return registration.applyPersistedSnapshot(updated)
}

func (r *gameRuntime) liveCharacterLogin(name string) (string, bool) {
	if r == nil {
		return "", false
	}
	name = normalizeLiveCharacterName(name)
	if name == "" {
		return "", false
	}
	r.liveCharacterMu.RLock()
	registration, ok := r.liveCharactersByName[name]
	r.liveCharacterMu.RUnlock()
	if !ok || strings.TrimSpace(registration.login) == "" {
		return "", false
	}
	return registration.login, true
}

func (r *gameRuntime) liveCharacterClone(name string) (loginticket.Character, bool) {
	if r == nil {
		return loginticket.Character{}, false
	}
	name = normalizeLiveCharacterName(name)
	if name == "" {
		return loginticket.Character{}, false
	}
	r.liveCharacterMu.RLock()
	registration, ok := r.liveCharactersByName[name]
	r.liveCharacterMu.RUnlock()
	if !ok || registration.cloneLiveCharacter == nil {
		return loginticket.Character{}, false
	}
	return registration.cloneLiveCharacter()
}

func normalizeLiveCharacterName(name string) string {
	return strings.TrimSpace(name)
}

func buildLiveCharacterStateSnapshot(character loginticket.Character) liveCharacterStateSnapshot {
	state := liveCharacterStateSnapshot{
		Name:       character.Name,
		Level:      character.Level,
		Job:        character.Job,
		RaceNum:    character.RaceNum,
		Empire:     character.Empire,
		Gold:       character.Gold,
		Points:     character.Points,
		Inventory:  make([]InventoryItemSnapshot, 0, len(character.Inventory)),
		Equipment:  make([]EquipmentItemSnapshot, 0, len(character.Equipment)),
		Quickslots: make([]QuickslotSnapshot, 0, len(character.Quickslots)),
	}
	for _, item := range character.Inventory {
		state.Inventory = append(state.Inventory, InventoryItemSnapshot{
			ID:     item.ID,
			Vnum:   item.Vnum,
			Count:  item.Count,
			Slot:   uint16(item.Slot),
			Locked: item.Locked,
		})
	}
	for _, item := range character.Equipment {
		state.Equipment = append(state.Equipment, EquipmentItemSnapshot{
			ID:        item.ID,
			Vnum:      item.Vnum,
			Count:     item.Count,
			EquipSlot: item.EquipSlot.String(),
			Locked:    item.Locked,
		})
	}
	for _, quickslot := range character.Quickslots {
		state.Quickslots = append(state.Quickslots, QuickslotSnapshot{
			Position: quickslot.Position,
			Type:     quickslot.Type,
			Slot:     quickslot.Slot,
		})
	}
	return state
}

func (r *gameRuntime) RegisterStaticActor(name string, mapIndex uint32, x int32, y int32, raceNum uint32) (StaticActorSnapshot, bool) {
	return r.RegisterStaticActorWithInteractionAndCombatProfile(name, mapIndex, x, y, raceNum, "", "", "")
}

func (r *gameRuntime) RegisterStaticActorWithInteraction(name string, mapIndex uint32, x int32, y int32, raceNum uint32, interactionKind string, interactionRef string) (StaticActorSnapshot, bool) {
	return r.RegisterStaticActorWithInteractionAndCombatProfile(name, mapIndex, x, y, raceNum, interactionKind, interactionRef, "")
}

func (r *gameRuntime) RegisterStaticActorWithInteractionAndCombatProfile(name string, mapIndex uint32, x int32, y int32, raceNum uint32, interactionKind string, interactionRef string, combatProfile string) (StaticActorSnapshot, bool) {
	return r.registerStaticActorWithInteractionCombatProfileAndSpawnGroupRef(name, mapIndex, x, y, raceNum, interactionKind, interactionRef, combatProfile, "")
}

func (r *gameRuntime) registerStaticActorWithInteractionCombatProfileAndSpawnGroupRef(name string, mapIndex uint32, x int32, y int32, raceNum uint32, interactionKind string, interactionRef string, combatProfile string, spawnGroupRef string) (StaticActorSnapshot, bool) {
	return r.registerStaticActorWithInteractionCombatProfileSpawnGroupRefAndReward(name, mapIndex, x, y, raceNum, interactionKind, interactionRef, combatProfile, spawnGroupRef, worldruntime.StaticActorDeathReward{})
}

func (r *gameRuntime) registerStaticActorWithInteractionCombatProfileSpawnGroupRefAndReward(name string, mapIndex uint32, x int32, y int32, raceNum uint32, interactionKind string, interactionRef string, combatProfile string, spawnGroupRef string, deathReward worldruntime.StaticActorDeathReward) (StaticActorSnapshot, bool) {
	return r.registerStaticActorWithInteractionCombatProfileSpawnGroupRefHomeAndReward(name, mapIndex, x, y, raceNum, interactionKind, interactionRef, combatProfile, spawnGroupRef, nil, deathReward)
}

func (r *gameRuntime) registerStaticActorWithInteractionCombatProfileSpawnGroupRefHomeAndReward(name string, mapIndex uint32, x int32, y int32, raceNum uint32, interactionKind string, interactionRef string, combatProfile string, spawnGroupRef string, spawnHome *worldruntime.PositionSnapshot, deathReward worldruntime.StaticActorDeathReward) (StaticActorSnapshot, bool) {
	return r.registerStaticActorWithInteractionCombatProfileSpawnGroupRefHomeRewardAndKillQuestCredit(name, mapIndex, x, y, raceNum, interactionKind, interactionRef, combatProfile, spawnGroupRef, spawnHome, deathReward, staticActorKillQuestCredit{})
}

func (r *gameRuntime) registerStaticActorWithInteractionCombatProfileSpawnGroupRefHomeRewardAndKillQuestCredit(name string, mapIndex uint32, x int32, y int32, raceNum uint32, interactionKind string, interactionRef string, combatProfile string, spawnGroupRef string, spawnHome *worldruntime.PositionSnapshot, deathReward worldruntime.StaticActorDeathReward, killQuestCredit staticActorKillQuestCredit) (StaticActorSnapshot, bool) {
	if r == nil || r.sharedWorld == nil {
		return StaticActorSnapshot{}, false
	}
	name = strings.TrimSpace(name)
	interactionKind = strings.TrimSpace(interactionKind)
	interactionRef = strings.TrimSpace(interactionRef)
	combatProfile = strings.TrimSpace(combatProfile)
	spawnGroupRef = strings.TrimSpace(spawnGroupRef)
	killQuestCredit = killQuestCredit.Clone()
	if !validStaticActorRuntimeName(name) || mapIndex == 0 || raceNum == 0 || !worldruntime.ValidStaticActorInteractionMetadata(interactionKind, interactionRef) || !r.interactionDefinitionExists(interactionKind, interactionRef) || !worldruntime.ValidStaticActorCombatProfile(combatProfile) || !worldruntime.ValidStaticActorSpawnGroupRef(spawnGroupRef) || !validStaticActorKillQuestCredit(killQuestCredit) {
		return StaticActorSnapshot{}, false
	}
	if spawnGroupRef != "" && (combatProfile == "" || interactionKind != "" || interactionRef != "") {
		return StaticActorSnapshot{}, false
	}
	if spawnGroupRef == "" && !killQuestCredit.Empty() {
		return StaticActorSnapshot{}, false
	}

	r.staticActorMu.Lock()
	defer r.staticActorMu.Unlock()

	current := r.sharedWorld.StaticActors()
	nextEntityID := r.sharedWorld.NextStaticActorEntityID()
	if nextEntityID == 0 {
		return StaticActorSnapshot{}, false
	}
	staticActorSnapshot := StaticActorSnapshot{EntityID: nextEntityID, Name: name, MapIndex: mapIndex, X: x, Y: y, RaceNum: raceNum, CombatProfile: combatProfile, InteractionKind: interactionKind, InteractionRef: interactionRef, SpawnGroupRef: spawnGroupRef, RewardExperience: deathReward.Experience, RewardGold: deathReward.Gold, RewardDropVnums: append([]uint32(nil), deathReward.DropVnums...), RewardQuestRef: killQuestCredit.QuestRef, RewardQuestFlag: killQuestCredit.QuestFlag, RewardQuestFrom: killQuestCredit.QuestFrom, RewardQuestTo: killQuestCredit.QuestTo, RewardQuestText: killQuestCredit.Text, RequireQuestRef: killQuestCredit.RequireQuestRef, RequireQuestFlag: killQuestCredit.RequireQuestFlag, RequireQuestFrom: killQuestCredit.RequireQuestFrom}
	if spawnHome != nil {
		clonedSpawnHome := *spawnHome
		staticActorSnapshot.SpawnHome = &clonedSpawnHome
	}
	target := appendStaticActorSnapshot(current, staticActorSnapshot)
	if !r.persistStaticActorSnapshot(target) {
		return StaticActorSnapshot{}, false
	}
	registered, ok := r.sharedWorld.registerStaticActorWithSpawnHomeAndKillQuestCredit(nextEntityID, name, mapIndex, x, y, raceNum, interactionKind, interactionRef, combatProfile, spawnGroupRef, spawnHome, deathReward, killQuestCredit)
	if !ok {
		_ = r.persistStaticActorSnapshot(current)
		return StaticActorSnapshot{}, false
	}
	r.syncSpawnGroupReturnStepSchedule(registered)
	r.syncSpawnGroupRoamStepScheduleForEntity(registered.EntityID)
	return registered, true
}

func (r *gameRuntime) UpdateStaticActor(entityID uint64, name string, mapIndex uint32, x int32, y int32, raceNum uint32) (StaticActorSnapshot, bool) {
	return r.UpdateStaticActorWithInteractionAndCombatProfile(entityID, name, mapIndex, x, y, raceNum, "", "", "")
}

func (r *gameRuntime) UpdateStaticActorWithInteraction(entityID uint64, name string, mapIndex uint32, x int32, y int32, raceNum uint32, interactionKind string, interactionRef string) (StaticActorSnapshot, bool) {
	return r.UpdateStaticActorWithInteractionAndCombatProfile(entityID, name, mapIndex, x, y, raceNum, interactionKind, interactionRef, "")
}

func (r *gameRuntime) UpdateStaticActorWithInteractionAndCombatProfile(entityID uint64, name string, mapIndex uint32, x int32, y int32, raceNum uint32, interactionKind string, interactionRef string, combatProfile string) (StaticActorSnapshot, bool) {
	return r.updateStaticActorWithInteractionCombatProfileAndSpawnGroupRef(entityID, name, mapIndex, x, y, raceNum, interactionKind, interactionRef, combatProfile, "")
}

func (r *gameRuntime) updateStaticActorWithInteractionCombatProfileAndSpawnGroupRef(entityID uint64, name string, mapIndex uint32, x int32, y int32, raceNum uint32, interactionKind string, interactionRef string, combatProfile string, spawnGroupRef string) (StaticActorSnapshot, bool) {
	if r == nil || r.sharedWorld == nil || entityID == 0 {
		return StaticActorSnapshot{}, false
	}
	name = strings.TrimSpace(name)
	interactionKind = strings.TrimSpace(interactionKind)
	interactionRef = strings.TrimSpace(interactionRef)
	combatProfile = strings.TrimSpace(combatProfile)
	spawnGroupRef = strings.TrimSpace(spawnGroupRef)
	if !validStaticActorRuntimeName(name) || mapIndex == 0 || raceNum == 0 || !worldruntime.ValidStaticActorInteractionMetadata(interactionKind, interactionRef) || !r.interactionDefinitionExists(interactionKind, interactionRef) || !worldruntime.ValidStaticActorCombatProfile(combatProfile) || !worldruntime.ValidStaticActorSpawnGroupRef(spawnGroupRef) {
		return StaticActorSnapshot{}, false
	}
	if spawnGroupRef != "" && (combatProfile == "" || interactionKind != "" || interactionRef != "") {
		return StaticActorSnapshot{}, false
	}

	r.staticActorMu.Lock()
	defer r.staticActorMu.Unlock()

	current := r.sharedWorld.StaticActors()
	idx := staticActorSnapshotIndex(current, entityID)
	if idx == -1 {
		return StaticActorSnapshot{}, false
	}
	target := cloneStaticActorSnapshots(current)
	deathReward := worldruntime.StaticActorDeathReward{Experience: current[idx].RewardExperience, Gold: current[idx].RewardGold, DropVnums: append([]uint32(nil), current[idx].RewardDropVnums...)}
	killQuestCredit := staticActorKillQuestCredit{QuestRef: current[idx].RewardQuestRef, QuestFlag: current[idx].RewardQuestFlag, QuestFrom: current[idx].RewardQuestFrom, QuestTo: current[idx].RewardQuestTo, Text: current[idx].RewardQuestText, RequireQuestRef: current[idx].RequireQuestRef, RequireQuestFlag: current[idx].RequireQuestFlag, RequireQuestFrom: current[idx].RequireQuestFrom}
	if combatProfile == "" && current[idx].SpawnGroupRef != "" {
		combatProfile = current[idx].CombatProfile
	}
	if spawnGroupRef == "" {
		spawnGroupRef = current[idx].SpawnGroupRef
	}
	target[idx] = StaticActorSnapshot{EntityID: entityID, Name: name, MapIndex: mapIndex, X: x, Y: y, RaceNum: raceNum, CombatProfile: combatProfile, InteractionKind: interactionKind, InteractionRef: interactionRef, SpawnGroupRef: spawnGroupRef, RewardExperience: deathReward.Experience, RewardGold: deathReward.Gold, RewardDropVnums: append([]uint32(nil), deathReward.DropVnums...), RewardQuestRef: killQuestCredit.QuestRef, RewardQuestFlag: killQuestCredit.QuestFlag, RewardQuestFrom: killQuestCredit.QuestFrom, RewardQuestTo: killQuestCredit.QuestTo, RewardQuestText: killQuestCredit.Text, RequireQuestRef: killQuestCredit.RequireQuestRef, RequireQuestFlag: killQuestCredit.RequireQuestFlag, RequireQuestFrom: killQuestCredit.RequireQuestFrom}
	if current[idx].SpawnHome != nil {
		spawnHome := *current[idx].SpawnHome
		target[idx].SpawnHome = &spawnHome
	}
	if !r.persistStaticActorSnapshot(target) {
		return StaticActorSnapshot{}, false
	}
	updated, ok := r.sharedWorld.updateStaticActor(entityID, name, mapIndex, x, y, raceNum, interactionKind, interactionRef, combatProfile, spawnGroupRef)
	if !ok {
		_ = r.persistStaticActorSnapshot(current)
		return StaticActorSnapshot{}, false
	}
	if !r.sharedWorld.setStaticActorKillQuestCredit(entityID, killQuestCredit) {
		_ = r.persistStaticActorSnapshot(current)
		return StaticActorSnapshot{}, false
	}
	r.syncSpawnGroupReturnStepSchedule(updated)
	// Operator/runtime update releases engagement / selected-target ownership in
	// shared-world; clear any pending chase deadline so a stale 5s chase MOVE
	// cannot fire after that owned reset boundary (matches return-home / remove).
	r.clearSpawnGroupChaseStep(entityID)
	// Mirror return_required return-step re-arm: a same-map displace that leaves
	// the actor live, unengaged, and within_radius must re-arm pending homeward
	// instead of only clearing the deadline. at_home / return_required / dead /
	// engaged / non-spawn outcomes still clear through the shared eligibility sync.
	r.syncSpawnGroupHomewardStepScheduleForEntity(entityID)
	r.clearSpawnGroupRoamStep(entityID)
	r.syncSpawnGroupRoamStepScheduleForEntity(entityID)
	if credit, ok := r.sharedWorld.StaticActorKillQuestCredit(entityID); ok {
		updated.RewardQuestRef = credit.QuestRef
		updated.RewardQuestFlag = credit.QuestFlag
		updated.RewardQuestFrom = credit.QuestFrom
		updated.RewardQuestTo = credit.QuestTo
		updated.RewardQuestText = credit.Text
		updated.RequireQuestRef = credit.RequireQuestRef
		updated.RequireQuestFlag = credit.RequireQuestFlag
		updated.RequireQuestFrom = credit.RequireQuestFrom
	} else {
		updated.RewardQuestRef = ""
		updated.RewardQuestFlag = ""
		updated.RewardQuestFrom = 0
		updated.RewardQuestTo = 0
		updated.RewardQuestText = ""
		updated.RequireQuestRef = ""
		updated.RequireQuestFlag = ""
		updated.RequireQuestFrom = 0
	}
	return updated, true
}

func (r *gameRuntime) StaticActors() []StaticActorSnapshot {
	if r == nil || r.sharedWorld == nil {
		return nil
	}
	return r.sharedWorld.StaticActors()
}

func (r *gameRuntime) SpawnGroups() []StaticActorSnapshot {
	if r == nil || r.sharedWorld == nil {
		return nil
	}
	return r.sharedWorld.SpawnGroups()
}

func (r *gameRuntime) SpawnGroupsForMap(mapIndex uint32) ([]StaticActorSnapshot, bool) {
	if r == nil || r.sharedWorld == nil {
		return nil, false
	}
	return r.sharedWorld.SpawnGroupsForMap(mapIndex)
}

func (r *gameRuntime) SpawnGroupLeashesForMap(mapIndex uint32, radius int32) ([]SpawnGroupLeashSnapshot, bool) {
	if r == nil || r.sharedWorld == nil {
		return nil, false
	}
	return r.sharedWorld.SpawnGroupLeashesForMap(mapIndex, radius)
}

func (r *gameRuntime) StaticActorsForMap(mapIndex uint32) ([]StaticActorSnapshot, bool) {
	if r == nil || r.sharedWorld == nil {
		return nil, false
	}
	return r.sharedWorld.StaticActorsForMap(mapIndex)
}

func (r *gameRuntime) SpawnGroup(entityID uint64) (StaticActorSnapshot, bool) {
	if r == nil || r.sharedWorld == nil {
		return StaticActorSnapshot{}, false
	}
	return r.sharedWorld.SpawnGroup(entityID)
}

func (r *gameRuntime) SpawnGroupByRef(ref string) (StaticActorSnapshot, bool) {
	if r == nil || r.sharedWorld == nil {
		return StaticActorSnapshot{}, false
	}
	return r.sharedWorld.SpawnGroupByRef(ref)
}

func (r *gameRuntime) SpawnGroupLeash(entityID uint64, radius int32) (SpawnGroupLeashSnapshot, bool) {
	if r == nil || r.sharedWorld == nil {
		return SpawnGroupLeashSnapshot{}, false
	}
	return r.sharedWorld.SpawnGroupLeash(entityID, radius)
}

func (r *gameRuntime) ReturnSpawnGroupHome(entityID uint64) (SpawnGroupLeashSnapshot, bool) {
	if r == nil || r.sharedWorld == nil || entityID == 0 {
		return SpawnGroupLeashSnapshot{}, false
	}

	r.staticActorMu.Lock()
	defer r.staticActorMu.Unlock()

	current := r.sharedWorld.StaticActors()
	idx := staticActorSnapshotIndex(current, entityID)
	if idx == -1 || current[idx].SpawnGroupRef == "" || current[idx].SpawnHome == nil {
		return SpawnGroupLeashSnapshot{}, false
	}
	target := cloneStaticActorSnapshots(current)
	home := *current[idx].SpawnHome
	target[idx].MapIndex = home.MapIndex
	target[idx].X = home.X
	target[idx].Y = home.Y
	positionUnchanged := target[idx].MapIndex == current[idx].MapIndex && target[idx].X == current[idx].X && target[idx].Y == current[idx].Y
	if !positionUnchanged {
		if !r.persistStaticActorSnapshot(target) {
			return SpawnGroupLeashSnapshot{}, false
		}
	}
	returned, ok := r.sharedWorld.ReturnSpawnGroupHome(entityID)
	if !ok {
		if !positionUnchanged {
			_ = r.persistStaticActorSnapshot(current)
		}
		return SpawnGroupLeashSnapshot{}, false
	}
	r.syncSpawnGroupReturnStepSchedule(returned.Actor)
	r.clearSpawnGroupChaseStep(entityID)
	r.clearSpawnGroupHomewardStep(entityID)
	r.clearSpawnGroupRoamStep(entityID)
	r.syncSpawnGroupRoamStepScheduleForEntity(entityID)
	return returned, true
}

func (r *gameRuntime) StepSpawnGroupReturnHome(entityID uint64, maxStep int32) (SpawnGroupReturnStepSnapshot, bool) {
	if maxStep <= 0 {
		maxStep = r.effectiveSpawnGroupMaxStep(entityID)
	}
	return r.stepSpawnGroupReturnHome(entityID, maxStep, true)
}

func (r *gameRuntime) stepSpawnGroupReturnHome(entityID uint64, maxStep int32, reschedule bool) (SpawnGroupReturnStepSnapshot, bool) {
	if r == nil || r.sharedWorld == nil || entityID == 0 || maxStep <= 0 {
		return SpawnGroupReturnStepSnapshot{}, false
	}

	r.staticActorMu.Lock()
	defer r.staticActorMu.Unlock()

	current := r.sharedWorld.StaticActors()
	idx := staticActorSnapshotIndex(current, entityID)
	if idx == -1 || current[idx].SpawnGroupRef == "" || current[idx].SpawnHome == nil {
		return SpawnGroupReturnStepSnapshot{}, false
	}
	plan, ok := r.sharedWorld.PlanSpawnGroupReturnHomeStep(entityID, maxStep)
	if !ok {
		r.clearSpawnGroupReturnStep(entityID)
		return SpawnGroupReturnStepSnapshot{}, false
	}
	if plan.Complete && !plan.Evaluation.ReturnRequired {
		r.clearSpawnGroupReturnStep(entityID)
		currentLeash := worldruntime.SpawnLeashSnapshotFromEvaluation(plan.Evaluation)
		return SpawnGroupReturnStepSnapshot{
			Actor: current[idx],
			Step: SpawnLeashReturnStepSnapshot{
				SpawnLeashSnapshot: currentLeash,
				Next:               worldruntime.PositionSnapshotFromPosition(plan.Next),
				Complete:           true,
			},
		}, true
	}

	target := cloneStaticActorSnapshots(current)
	target[idx].MapIndex = plan.Next.MapIndex
	target[idx].X = plan.Next.X
	target[idx].Y = plan.Next.Y
	if !r.persistStaticActorSnapshot(target) {
		return SpawnGroupReturnStepSnapshot{}, false
	}
	stepped, ok := r.sharedWorld.StepSpawnGroupReturnHome(entityID, maxStep)
	if !ok {
		_ = r.persistStaticActorSnapshot(current)
		return SpawnGroupReturnStepSnapshot{}, false
	}
	r.clearSpawnGroupChaseStep(entityID)
	r.clearSpawnGroupHomewardStep(entityID)
	if stepped.Step.Complete || stepped.Actor.SpawnLeash == nil || !stepped.Actor.SpawnLeash.ReturnRequired {
		r.clearSpawnGroupReturnStep(entityID)
		r.syncSpawnGroupRoamStepScheduleForEntity(entityID)
	} else if reschedule {
		r.scheduleSpawnGroupReturnStep(entityID)
	}
	return stepped, true
}

func (r *gameRuntime) StaticActor(entityID uint64) (StaticActorSnapshot, bool) {
	if r == nil || r.sharedWorld == nil {
		return StaticActorSnapshot{}, false
	}
	return r.sharedWorld.StaticActor(entityID)
}

func (r *gameRuntime) RemoveStaticActor(entityID uint64) (StaticActorSnapshot, bool) {
	if r == nil || r.sharedWorld == nil {
		return StaticActorSnapshot{}, false
	}

	r.staticActorMu.Lock()
	defer r.staticActorMu.Unlock()

	current := r.sharedWorld.StaticActors()
	idx := staticActorSnapshotIndex(current, entityID)
	if idx == -1 {
		return StaticActorSnapshot{}, false
	}
	target := append(cloneStaticActorSnapshots(current[:idx]), cloneStaticActorSnapshots(current[idx+1:])...)
	if !r.persistStaticActorSnapshot(target) {
		return StaticActorSnapshot{}, false
	}
	removed, ok := r.sharedWorld.RemoveStaticActor(entityID)
	if !ok {
		_ = r.persistStaticActorSnapshot(current)
		return StaticActorSnapshot{}, false
	}
	r.clearSpawnGroupReturnStep(entityID)
	r.clearSpawnGroupChaseStep(entityID)
	r.clearSpawnGroupHomewardStep(entityID)
	r.clearSpawnGroupRoamStep(entityID)
	return removed, true
}

func NewAuthSessionFactory() service.SessionFactory {
	cfg := config.LoadService("authd", "127.0.0.1:6061", ":11002", "127.0.0.1")
	return NewAuthSessionFactoryWithConfig(cfg)
}

func NewAuthSessionFactoryWithConfig(cfg config.Service) service.SessionFactory {
	return newAuthSessionFactoryWithAccountStore(
		loginticket.NewFileStore(serviceLoginTicketStoreDir(cfg)),
		accountstore.NewFileStore(serviceAccountStoreDir(cfg)),
		randomLoginKey,
	)
}

func NewAuthSessionFactoryWithValidatedConfig(cfg config.Service) (service.SessionFactory, error) {
	if err := config.ValidateOpsConfig(cfg); err != nil {
		return nil, err
	}
	cfg = servicePersistenceConfigWithDefaults(cfg)
	if err := config.ValidateHandoffPersistenceConfig(cfg); err != nil {
		return nil, err
	}
	return newAuthSessionFactoryWithAccountStore(
		loginticket.NewFileStore(cfg.LoginTicketStoreDir),
		accountstore.NewFileStore(cfg.AccountStoreDir),
		randomLoginKey,
	), nil
}

func newAuthSessionFactory(store loginticket.Store, generateLoginKey loginKeyGenerator) service.SessionFactory {
	return newAuthSessionFactoryWithAccountStore(store, nil, generateLoginKey)
}

func newAuthSessionFactoryWithAccountStore(store loginticket.Store, accounts accountstore.Store, generateLoginKey loginKeyGenerator) service.SessionFactory {
	if store == nil {
		store = loginticket.NewFileStore(defaultTicketStoreDir())
	}
	if generateLoginKey == nil {
		generateLoginKey = randomLoginKey
	}

	return func() service.SessionFlow {
		return authboot.NewFlow(authboot.Config{
			Handshake: handshake.Config{
				SecureSession: securecipher.NewServerSession(securecipher.ServerConfig{
					Random:     rand.Reader,
					ServerTime: currentServerTimeMillis,
				}),
			},
			Auth: authflow.Config{
				Authenticate: func(packet authproto.Login3Packet) authflow.Result {
					if packet.Login != StubLogin || packet.Password != StubPassword {
						return authflow.Result{Accepted: false, FailureStatus: "WRONGPWD"}
					}

					account, ok := loadOrCreateAccount(accounts, packet.Login)
					if !ok {
						return authflow.Result{Accepted: false, FailureStatus: "FAILED"}
					}
					loginKey, ok := issueLoginTicket(store, account.Login, account.Empire, account.Characters, generateLoginKey)
					if !ok {
						return authflow.Result{Accepted: false, FailureStatus: "FAILED"}
					}

					return authflow.Result{Accepted: true, LoginKey: loginKey}
				},
			},
		})
	}
}

func NewGameSessionFactory(cfg config.Service) (service.SessionFactory, error) {
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		cfg,
		loginticket.NewFileStore(serviceLoginTicketStoreDir(cfg)),
		accountstore.NewFileStore(serviceAccountStoreDir(cfg)),
		nil,
		nil,
		itemcatalog.NewFileStore(serviceItemTemplateStorePath(cfg)),
		nil,
	)
	if err != nil {
		return nil, err
	}
	return runtime.SessionFactory(), nil
}

func newGameSessionFactory(cfg config.Service, store loginticket.Store) (service.SessionFactory, error) {
	runtime, err := newGameRuntimeWithAccountStore(cfg, store, nil)
	if err != nil {
		return nil, err
	}
	return runtime.SessionFactory(), nil
}

func newGameSessionFactoryWithAccountStore(cfg config.Service, store loginticket.Store, accounts accountstore.Store) (service.SessionFactory, error) {
	runtime, err := newGameRuntimeWithAccountStore(cfg, store, accounts)
	if err != nil {
		return nil, err
	}
	return runtime.SessionFactory(), nil
}

func newGameRuntimeWithAccountStore(cfg config.Service, store loginticket.Store, accounts accountstore.Store) (*gameRuntime, error) {
	return newGameRuntimeWithStoresAndTransferTriggersAndItemStore(cfg, store, accounts, nil, nil, nil, nil)
}

func newGameRuntimeWithAccountStoreAndStaticStore(cfg config.Service, store loginticket.Store, accounts accountstore.Store, staticActors staticstore.Store) (*gameRuntime, error) {
	return newGameRuntimeWithStoresAndTransferTriggersAndItemStore(cfg, store, accounts, staticActors, nil, nil, nil)
}

func newGameRuntimeWithAccountStoreAndInteractionStore(cfg config.Service, store loginticket.Store, accounts accountstore.Store, interactions interactionstore.Store) (*gameRuntime, error) {
	return newGameRuntimeWithStoresAndTransferTriggersAndItemStore(cfg, store, accounts, nil, interactions, nil, nil)
}

func newGameRuntimeWithAccountStoreAndInteractionAndItemStore(cfg config.Service, store loginticket.Store, accounts accountstore.Store, interactions interactionstore.Store, items itemcatalog.Store) (*gameRuntime, error) {
	return newGameRuntimeWithStoresAndTransferTriggersAndItemStore(cfg, store, accounts, nil, interactions, items, nil)
}

func newGameRuntimeWithAccountStoreAndContentStores(cfg config.Service, store loginticket.Store, accounts accountstore.Store, staticActors staticstore.Store, interactions interactionstore.Store) (*gameRuntime, error) {
	return newGameRuntimeWithStoresAndTransferTriggersAndItemStore(cfg, store, accounts, staticActors, interactions, nil, nil)
}

func bootstrapTopologyFromConfig(cfg config.Service) (worldruntime.BootstrapTopology, error) {
	topology := worldruntime.NewBootstrapTopology(0)
	mode := strings.TrimSpace(strings.ToLower(cfg.VisibilityMode))
	mode = strings.ReplaceAll(mode, "-", "_")
	if mode == "" {
		mode = "whole_map"
	}

	switch mode {
	case "whole_map":
		return topology.WithWholeMapVisibilityPolicy(), nil
	case "radius":
		if cfg.VisibilityRadius <= 0 {
			return worldruntime.BootstrapTopology{}, ErrInvalidVisibilityRadius
		}
		if cfg.VisibilitySectorSize <= 0 {
			return worldruntime.BootstrapTopology{}, ErrInvalidVisibilitySectorSize
		}
		return topology.WithRadiusVisibilityPolicy(cfg.VisibilityRadius, cfg.VisibilitySectorSize), nil
	case "sector_bucket":
		if cfg.VisibilitySectorSize <= 0 {
			return worldruntime.BootstrapTopology{}, ErrInvalidVisibilitySectorSize
		}
		return topology.WithSectorVisibilityPolicy(cfg.VisibilitySectorSize), nil
	default:
		return worldruntime.BootstrapTopology{}, ErrInvalidVisibilityMode
	}
}

func newGameRuntimeWithAccountStoreAndTransferTriggers(cfg config.Service, store loginticket.Store, accounts accountstore.Store, transferTriggers []bootstrapTransferTrigger) (*gameRuntime, error) {
	return newGameRuntimeWithStoresAndTransferTriggers(cfg, store, accounts, nil, nil, transferTriggers)
}

func newGameRuntimeWithStoresAndTransferTriggers(cfg config.Service, store loginticket.Store, accounts accountstore.Store, staticActors staticstore.Store, interactions interactionstore.Store, transferTriggers []bootstrapTransferTrigger) (*gameRuntime, error) {
	return newGameRuntimeWithStoresAndTransferTriggersAndItemStore(cfg, store, accounts, staticActors, interactions, nil, transferTriggers)
}

func newGameRuntimeWithStoresAndTransferTriggersAndItemStore(cfg config.Service, store loginticket.Store, accounts accountstore.Store, staticActors staticstore.Store, interactions interactionstore.Store, items itemcatalog.Store, transferTriggers []bootstrapTransferTrigger) (*gameRuntime, error) {
	return newGameRuntimeWithStoresAndTransferTriggersAndItemAndQuestStore(cfg, store, accounts, staticActors, interactions, items, nil, transferTriggers)
}

// newGameRuntimeWithStoresAndTransferTriggersAndItemAndQuestStore is the deepest
// stock test/runtime constructor. A non-nil questState is used as-is so hermetic
// gameplay tests can inject queststate.MemoryStore without construct-and-discard
// of a path-isolated FileStore. Nil keeps the ordinary FileStore default.
// Safebox and pending ground rematerialize stay on FileStore. The SQL opt-ins
// are the sibling constructors below; stock NewGameRuntime does not call them.
func newGameRuntimeWithStoresAndTransferTriggersAndItemAndQuestStore(cfg config.Service, store loginticket.Store, accounts accountstore.Store, staticActors staticstore.Store, interactions interactionstore.Store, items itemcatalog.Store, questState queststate.Store, transferTriggers []bootstrapTransferTrigger) (*gameRuntime, error) {
	return newGameRuntimeWithOptionalSafeboxSQL(cfg, store, accounts, staticActors, interactions, items, questState, transferTriggers, nil)
}

// newGameRuntimeWithOptionalSafeboxSQL is the explicit opt-in warehouse
// constructor. safeboxSQL nil keeps FileStore, matching the stock constructor.
// A non-nil SQLStore rematerializes open/check-in/password/money through that
// already-owned store for this runtime only. Pending ground stays on FileStore.
// It does not select a driver, load a DSN, upsert, auto-run, or replace
// FileStore for any other runtime.
func newGameRuntimeWithOptionalSafeboxSQL(cfg config.Service, store loginticket.Store, accounts accountstore.Store, staticActors staticstore.Store, interactions interactionstore.Store, items itemcatalog.Store, questState queststate.Store, transferTriggers []bootstrapTransferTrigger, safeboxSQL *safeboxstore.SQLStore) (*gameRuntime, error) {
	return newGameRuntimeWithOptionalGroundSQL(cfg, store, accounts, staticActors, interactions, items, questState, transferTriggers, safeboxSQL, nil)
}

// newGameRuntimeWithOptionalGroundSQL is the explicit opt-in pending-ground
// constructor. groundSQL nil keeps the ground-item FileStore. A non-nil
// SQLGroundItemStore rematerializes pending ground handles through that
// already-owned store for this runtime only. It does not select a driver,
// load a DSN, upsert, auto-run, or replace FileStore for any other runtime.
func newGameRuntimeWithOptionalGroundSQL(cfg config.Service, store loginticket.Store, accounts accountstore.Store, staticActors staticstore.Store, interactions interactionstore.Store, items itemcatalog.Store, questState queststate.Store, transferTriggers []bootstrapTransferTrigger, safeboxSQL *safeboxstore.SQLStore, groundSQL *worldruntime.SQLGroundItemStore) (*gameRuntime, error) {
	shoutCooldown, err := config.ShoutCooldown(cfg)
	if err != nil {
		return nil, err
	}
	if err := validateRuntimePersistenceConfig(cfg); err != nil {
		return nil, err
	}
	if err := config.ValidateDatabaseConfig(cfg); err != nil {
		return nil, err
	}

	advertisedPort, err := parsePort(cfg.LegacyAddr)
	if err != nil {
		return nil, err
	}

	advertisedAddr, err := parseIPv4(cfg.PublicAddr)
	if err != nil {
		return nil, err
	}

	topology, err := bootstrapTopologyFromConfig(cfg)
	if err != nil {
		return nil, err
	}

	if store == nil {
		store = loginticket.NewFileStore(serviceLoginTicketStoreDir(cfg))
	}
	if items == nil {
		items = itemcatalog.NewFileStore(serviceItemTemplateStorePath(cfg))
	}
	if questState == nil {
		questState = queststate.NewFileStore(serviceQuestStateStorePath(cfg))
	}
	groundItemPath := serviceGroundItemStorePath(cfg)
	if strings.TrimSpace(cfg.GroundItemStorePath) == "" {
		// Hermetic constructors that omit an explicit path must not share the
		// process-wide default FileStore; otherwise one test's pending drops
		// rematerialize into the next runtime via /tmp pollution.
		groundItemPath = filepath.Join(os.TempDir(), fmt.Sprintf("go-metin2-ground-items-%d-%d", os.Getpid(), time.Now().UnixNano()), "ground-items.json")
	}
	groundItems := worldruntime.SelectRematerializeStore(worldruntime.NewGroundItemFileStore(groundItemPath), groundSQL)
	safeboxPath := serviceSafeboxStorePath(cfg)
	if strings.TrimSpace(cfg.SafeboxStorePath) == "" {
		// Hermetic constructors that omit an explicit path must not share the
		// process-wide default FileStore; otherwise one test's safebox cells
		// rematerialize into the next runtime via /tmp pollution.
		safeboxPath = filepath.Join(os.TempDir(), fmt.Sprintf("go-metin2-safebox-%d-%d", os.Getpid(), time.Now().UnixNano()), "safebox.json")
	}
	safeboxItems := safeboxstore.SelectRematerializeStore(safeboxstore.NewFileStore(safeboxPath), safeboxSQL)
	mallPath := safeboxstore.MallStorePathBesideSafebox(safeboxPath)
	mallItems := safeboxstore.NewMallFileStore(mallPath)
	cubeRecipePath := serviceCubeRecipeStorePath(cfg)
	if strings.TrimSpace(cfg.CubeRecipeStorePath) == "" {
		// Hermetic constructors that omit an explicit path must not share the
		// process-wide default FileStore; otherwise one test's authored cube
		// recipes rematerialize into the next runtime via /tmp pollution.
		cubeRecipePath = filepath.Join(os.TempDir(), fmt.Sprintf("go-metin2-cube-recipes-%d-%d", os.Getpid(), time.Now().UnixNano()), "cube-recipes.json")
	}
	cubeRecipes := cubestore.NewFileStore(cubeRecipePath)
	sharedWorld := newSharedWorldRegistryWithTopology(topology)
	runtime := &gameRuntime{
		sharedWorld:            sharedWorld,
		config:                 cfg,
		staticStore:            staticActors,
		loginTicketStore:       store,
		accountStore:           accounts,
		itemStore:              items,
		interactionStore:       interactions,
		questStateStore:        questState,
		groundItemStore:        groundItems,
		safeboxStore:           safeboxItems,
		mallStore:              mallItems,
		mallSeedCells:          make(map[string]map[uint8]inventory.ItemInstance),
		beltSeedCells:          make(map[string]map[uint8]inventory.ItemInstance),
		cubeStore:              cubeRecipes,
		liveCharactersByName:   make(map[string]liveCharacterRegistration),
		spawnReturnStepDueAt:   make(map[uint64]time.Time),
		spawnChaseStepDueAt:    make(map[uint64]time.Time),
		spawnHomewardStepDueAt: make(map[uint64]time.Time),
		now:                    time.Now,
	}
	sharedWorld.now = func() time.Time {
		if runtime != nil && runtime.now != nil {
			return runtime.now()
		}
		return time.Now()
	}
	sharedWorld.SetGroundItemsChangedHook(runtime.persistPendingGroundItems)
	if err := runtime.loadItemTemplates(); err != nil {
		return nil, err
	}
	sharedWorld.SetItemTemplates(runtime.itemTemplates)
	if err := runtime.loadCubeRecipes(); err != nil {
		return nil, err
	}
	if err := runtime.loadInteractionDefinitions(); err != nil {
		return nil, err
	}
	if err := runtime.loadPersistedStaticActors(); err != nil {
		return nil, err
	}
	if err := runtime.loadPersistedGroundItems(); err != nil {
		return nil, err
	}
	transferTriggers = cloneBootstrapTransferTriggers(transferTriggers)

	runtime.sessionFactory = func() service.SessionFlow {
		var sessionTicket loginticket.Ticket
		var hasTicket bool
		var selectedIndex uint8
		var hasSelected bool
		var selectedPlayer *player.Runtime
		var stateMu sync.Mutex
		var liveCharacterRegistrationName string
		var liveCharacterRegistrationID uint64
		pending := newPendingServerFrames()
		var sharedWorldID uint64
		var joinedSharedWorld bool
		var activeCombatTargetVID uint32
		var activeCombatTargetMarkerVID uint32
		var activeCombatTargetSnapshotVersion uint64
		var killingFlyTargetVID uint32
		var killingFlySnapshotVersion uint64
		var nextAllowedNormalAttackAt time.Time
		var nextAllowedShoutAt time.Time
		activeCharacterPosition := bootstrapCharacterPositionGeneral
		var pendingPracticeMobServerOriginRetaliation bool
		var pendingPracticeMobServerOriginRetaliationAt time.Time
		var pendingPracticeMobServerOriginRetaliationTargetVID uint32
		var pendingPracticeMobServerOriginRetaliationSnapshotVersion uint64
		var issuedPracticeMobServerOriginRetaliationSnapshotVersion uint64
		var activeMerchantBuy merchantBuyContext
		var hasActiveMerchantBuy bool
		var hasActiveSafeboxOpen bool
		var activeSafeboxSize uint8
		activeSafeboxItems := make(map[uint8]inventory.ItemInstance)
		var hasActiveMallOpen bool
		var activeMallSize uint8
		activeMallItems := make(map[uint8]inventory.ItemInstance)
		var hasActiveBeltOpen bool
		activeBeltItems := make(map[uint8]inventory.ItemInstance)
		var pendingSafeboxPasswordChallenge bool
		var pendingSafeboxPasswordSize uint8
		var hasSafeboxOpenAnchor bool
		var safeboxOpenAnchorX int32
		var safeboxOpenAnchorY int32
		var safeboxReopenBlockedUntil time.Time
		var activeRefineDialog refineDialogPresentation
		var hasActiveRefineDialog bool
		var hasActiveMyShopOpen bool
		var activeGuestMyShopHostVID uint32
		var myShopRememberedUnitPrices map[uint32]uint32
		var myShopPriceListRematerialized bool
		var hasActiveCubeOpen bool
		var activeCubeNPCVnum uint32
		activeCubeSlots := make([]uint16, cubestore.CubeMaxNum)
		for i := range activeCubeSlots {
			activeCubeSlots[i] = cubeSlotUnbound
		}
		bootstrapSafeboxCapacity := func(size uint8) uint8 {
			if size < bootstrapSafeboxOpenMinSize || size > bootstrapSafeboxOpenMaxSize {
				return 0
			}
			return size * bootstrapSafeboxCellsPerPage
		}
		bootstrapMallCapacity := func(size uint8) uint8 {
			if size < bootstrapMallOpenMinSize || size > bootstrapMallOpenMaxSize {
				return 0
			}
			return size * bootstrapMallCellsPerPage
		}
		rememberSafeboxOpenAnchor := func(selected *player.Runtime) {
			if selected == nil {
				hasSafeboxOpenAnchor = false
				safeboxOpenAnchorX = 0
				safeboxOpenAnchorY = 0
				return
			}
			live := selected.LiveCharacter()
			hasSafeboxOpenAnchor = true
			safeboxOpenAnchorX = live.X
			safeboxOpenAnchorY = live.Y
		}
		// TMP4 SendSafeBoxItemMovePacket packs both TItemPos fields with the
		// inventory window type and safebox-slot cell bytes. Explicit tooling
		// may also name WindowSafebox. Cells are always interpreted as same-
		// session safebox slot indices while the presentation is open.
		acceptedSafeboxItemMoveWindow := func(windowType uint8) bool {
			return windowType == itemproto.WindowInventory || windowType == itemproto.WindowSafebox
		}
		clearActiveSafeboxItems := func() {
			if len(activeSafeboxItems) == 0 {
				return
			}
			activeSafeboxItems = make(map[uint8]inventory.ItemInstance)
		}
		clearPendingSafeboxPasswordChallenge := func() {
			pendingSafeboxPasswordChallenge = false
			pendingSafeboxPasswordSize = 0
		}
		setPendingSafeboxPasswordChallenge := func(size uint8) {
			pendingSafeboxPasswordChallenge = true
			pendingSafeboxPasswordSize = size
		}
		durableSafeboxPassword := func(selected *player.Runtime) string {
			if runtime == nil || runtime.safeboxStore == nil || !hasTicket || selected == nil {
				return safeboxstore.DefaultPassword
			}
			snapshot, err := safeboxstore.LoadOrEmpty(runtime.safeboxStore)
			if err != nil {
				return safeboxstore.DefaultPassword
			}
			return safeboxstore.CharacterPassword(snapshot, sessionTicket.Login, selected.LiveCharacter().ID)
		}
		durableSafeboxMoney := func(selected *player.Runtime) int64 {
			if runtime == nil || runtime.safeboxStore == nil || !hasTicket || selected == nil {
				return 0
			}
			snapshot, err := safeboxstore.LoadOrEmpty(runtime.safeboxStore)
			if err != nil {
				return 0
			}
			return safeboxstore.CharacterMoney(snapshot, sessionTicket.Login, selected.LiveCharacter().ID)
		}
		cloneActiveSafeboxItems := func() map[uint8]inventory.ItemInstance {
			if len(activeSafeboxItems) == 0 {
				return make(map[uint8]inventory.ItemInstance)
			}
			cloned := make(map[uint8]inventory.ItemInstance, len(activeSafeboxItems))
			for slot, item := range activeSafeboxItems {
				cloned[slot] = item
			}
			return cloned
		}
		hydrateActiveSafeboxFromStore := func() {
			if runtime == nil || runtime.safeboxStore == nil || !hasTicket || selectedPlayer == nil {
				activeSafeboxItems = make(map[uint8]inventory.ItemInstance)
				return
			}
			snapshot, err := safeboxstore.LoadOrEmpty(runtime.safeboxStore)
			if err != nil {
				activeSafeboxItems = make(map[uint8]inventory.ItemInstance)
				return
			}
			activeSafeboxItems = safeboxstore.CharacterCells(snapshot, sessionTicket.Login, selectedPlayer.LiveCharacter().ID)
			if activeSafeboxItems == nil {
				activeSafeboxItems = make(map[uint8]inventory.ItemInstance)
			}
		}
		persistActiveSafeboxCells := func(selected *player.Runtime) error {
			if runtime == nil || runtime.safeboxStore == nil || selected == nil {
				return nil
			}
			if !hasTicket {
				return nil
			}
			runtime.safeboxPersistMu.Lock()
			defer runtime.safeboxPersistMu.Unlock()
			snapshot, err := safeboxstore.LoadOrEmpty(runtime.safeboxStore)
			if err != nil {
				return err
			}
			next, err := safeboxstore.ReplaceCharacterCells(snapshot, sessionTicket.Login, selected.LiveCharacter().ID, activeSafeboxItems)
			if err != nil {
				return err
			}
			return runtime.safeboxStore.Save(next)
		}
		persistDurableSafeboxPassword := func(selected *player.Runtime, password string) error {
			if runtime == nil || runtime.safeboxStore == nil || selected == nil || !hasTicket {
				return safeboxstore.ErrInvalidSnapshot
			}
			runtime.safeboxPersistMu.Lock()
			defer runtime.safeboxPersistMu.Unlock()
			snapshot, err := safeboxstore.LoadOrEmpty(runtime.safeboxStore)
			if err != nil {
				return err
			}
			next, err := safeboxstore.ReplaceCharacterPassword(snapshot, sessionTicket.Login, selected.LiveCharacter().ID, password)
			if err != nil {
				return err
			}
			return runtime.safeboxStore.Save(next)
		}
		persistDurableSafeboxMoney := func(selected *player.Runtime, money int64) error {
			if runtime == nil || runtime.safeboxStore == nil || selected == nil || !hasTicket {
				return safeboxstore.ErrInvalidSnapshot
			}
			runtime.safeboxPersistMu.Lock()
			defer runtime.safeboxPersistMu.Unlock()
			snapshot, err := safeboxstore.LoadOrEmpty(runtime.safeboxStore)
			if err != nil {
				return err
			}
			next, err := safeboxstore.ReplaceCharacterMoney(snapshot, sessionTicket.Login, selected.LiveCharacter().ID, money)
			if err != nil {
				return err
			}
			return runtime.safeboxStore.Save(next)
		}
		encodeActiveSafeboxSetFrames := func() [][]byte {
			if len(activeSafeboxItems) == 0 {
				return nil
			}
			capacity := bootstrapSafeboxCapacity(activeSafeboxSize)
			slots := make([]uint8, 0, len(activeSafeboxItems))
			for slot := range activeSafeboxItems {
				if capacity > 0 && slot >= capacity {
					continue
				}
				slots = append(slots, slot)
			}
			sort.Slice(slots, func(i, j int) bool { return slots[i] < slots[j] })
			frames := make([][]byte, 0, len(slots))
			for _, slot := range slots {
				item := activeSafeboxItems[slot]
				frame, err := encodeBootstrapSafeboxSetFrame(itemproto.Position{WindowType: itemproto.WindowSafebox, Cell: uint16(slot)}, item, runtime.itemTemplates)
				if err != nil {
					continue
				}
				frames = append(frames, frame)
			}
			return frames
		}
		interactionCooldowns := make(map[uint32]time.Time)
		sessionNow := func() time.Time {
			if runtime != nil && runtime.now != nil {
				return runtime.now()
			}
			return time.Now()
		}
		armSafeboxReopenCooldown := func() {
			safeboxReopenBlockedUntil = sessionNow().Add(bootstrapSafeboxReopenCooldown)
		}
		interactionNow := func() time.Time {
			return sessionNow()
		}
		interactionOnCooldown := func(targetVID uint32) bool {
			until, ok := interactionCooldowns[targetVID]
			return ok && interactionNow().Before(until)
		}
		markInteractionCooldown := func(targetVID uint32) {
			if targetVID == 0 {
				return
			}
			interactionCooldowns[targetVID] = interactionNow().Add(staticActorInteractionCooldown)
		}
		clearActiveMerchantBuy := func() {
			activeMerchantBuy = merchantBuyContext{}
			hasActiveMerchantBuy = false
			if joinedSharedWorld && sharedWorld != nil && sharedWorldID != 0 {
				sharedWorld.SetMerchantWindowOpen(sharedWorldID, false)
			}
		}
		setActiveSafeboxOpen := func(size uint8, open bool) {
			if !open {
				hasActiveSafeboxOpen = false
				activeSafeboxSize = 0
				if joinedSharedWorld && sharedWorld != nil && sharedWorldID != 0 {
					sharedWorld.SetSafeboxWindowOpen(sharedWorldID, false)
				}
				return
			}
			hasActiveSafeboxOpen = true
			activeSafeboxSize = size
			if joinedSharedWorld && sharedWorld != nil && sharedWorldID != 0 {
				sharedWorld.SetSafeboxWindowOpen(sharedWorldID, true)
			}
		}
		openSafeboxPresentation := func(size uint8) [][]byte {
			setActiveSafeboxOpen(size, true)
			hydrateActiveSafeboxFromStore()
			money := durableSafeboxMoney(selectedPlayer)
			frames := [][]byte{itemproto.EncodeSafeboxSize(itemproto.SafeboxSizePacket{Size: size})}
			frames = append(frames, encodeActiveSafeboxSetFrames()...)
			frames = append(frames, itemproto.EncodeSafeboxMoneyChange(itemproto.SafeboxMoneyChangePacket{Money: int32(money)}))
			return frames
		}
		hydrateActiveMallFromSeed := func() {
			if !hasTicket || selectedPlayer == nil {
				activeMallItems = make(map[uint8]inventory.ItemInstance)
				return
			}
			if runtime != nil && runtime.mallStore != nil {
				runtime.mallPersistMu.Lock()
				snapshot, err := safeboxstore.LoadMallOrEmpty(runtime.mallStore)
				runtime.mallPersistMu.Unlock()
				if err == nil {
					activeMallItems = safeboxstore.MallCharacterCells(snapshot, sessionTicket.Login, selectedPlayer.LiveCharacter().ID)
					if activeMallItems == nil {
						activeMallItems = make(map[uint8]inventory.ItemInstance)
					}
					return
				}
			}
			activeMallItems = runtime.mallCellsForCharacter(sessionTicket.Login, selectedPlayer.LiveCharacter().ID)
		}
		cloneActiveMallItems := func() map[uint8]inventory.ItemInstance {
			return cloneMallCells(activeMallItems)
		}
		persistActiveMallCells := func(selected *player.Runtime) error {
			if runtime == nil || !hasTicket || selected == nil {
				return nil
			}
			cloned := cloneMallCells(activeMallItems)
			runtime.mallSeedMu.Lock()
			if runtime.mallSeedCells == nil {
				runtime.mallSeedCells = make(map[string]map[uint8]inventory.ItemInstance)
			}
			key := mallCharacterKey(sessionTicket.Login, selected.LiveCharacter().ID)
			if len(cloned) == 0 {
				delete(runtime.mallSeedCells, key)
			} else {
				runtime.mallSeedCells[key] = cloned
			}
			runtime.mallSeedMu.Unlock()
			if runtime.mallStore == nil {
				return nil
			}
			runtime.mallPersistMu.Lock()
			defer runtime.mallPersistMu.Unlock()
			snapshot, err := safeboxstore.LoadMallOrEmpty(runtime.mallStore)
			if err != nil {
				return err
			}
			next, err := safeboxstore.ReplaceMallCharacterCells(snapshot, sessionTicket.Login, selected.LiveCharacter().ID, cloned)
			if err != nil {
				return err
			}
			return runtime.mallStore.Save(next)
		}
		executeOpenMallWindowItemMove := func(packet itemproto.ClientMovePacket, selectedPlayer *player.Runtime) gameflow.ItemMoveResult {
			if selectedPlayer == nil || !hasActiveMallOpen {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			if packet.Source.WindowType != itemproto.WindowMall || packet.Destination.WindowType != itemproto.WindowMall {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			if packet.Source.Cell > 0xff || packet.Destination.Cell > 0xff {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			sourceSlot := uint8(packet.Source.Cell)
			destinationSlot := uint8(packet.Destination.Cell)
			if sourceSlot == destinationSlot {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			capacity := bootstrapMallCapacity(activeMallSize)
			if capacity == 0 || sourceSlot >= capacity || destinationSlot >= capacity {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			sourceItem, occupied := activeMallItems[sourceSlot]
			if !occupied {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			template, ok := runtime.itemTemplates[sourceItem.Vnum]
			if !ok || !itemcatalog.ValidTemplate(template) || sourceItem.Vnum != template.Vnum || sourceItem.Count == 0 || sourceItem.Count > template.MaxCount {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			if sourceItem.Equipped || sourceItem.Locked {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			if err := sourceItem.Validate(); err != nil {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			if packet.Count != 0 && uint16(packet.Count) != sourceItem.Count {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			if _, destinationOccupied := activeMallItems[destinationSlot]; destinationOccupied {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			resultItem, ok := safeboxWholeStackRelocateItem(sourceItem, inventory.SlotIndex(destinationSlot))
			if !ok {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			setFrame, err := encodeBootstrapMallSetFrame(itemproto.MallPosition(uint16(destinationSlot)), resultItem, runtime.itemTemplates)
			if err != nil {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			frames := [][]byte{
				itemproto.EncodeMallDel(itemproto.DelPacket{Position: itemproto.MallPosition(uint16(sourceSlot))}),
				setFrame,
			}
			delete(activeMallItems, sourceSlot)
			activeMallItems[destinationSlot] = resultItem
			if err := persistActiveMallCells(selectedPlayer); err != nil {
				delete(activeMallItems, destinationSlot)
				activeMallItems[sourceSlot] = sourceItem
				_ = persistActiveMallCells(selectedPlayer)
				return gameflow.ItemMoveResult{Accepted: false}
			}
			return gameflow.ItemMoveResult{Accepted: true, Frames: frames}
		}
		hydrateActiveBeltFromSeed := func() {
			if !hasTicket || selectedPlayer == nil {
				activeBeltItems = make(map[uint8]inventory.ItemInstance)
				return
			}
			activeBeltItems = runtime.beltCellsForCharacter(sessionTicket.Login, selectedPlayer.LiveCharacter().ID)
		}
		persistActiveBeltCells := func(selected *player.Runtime) error {
			if runtime == nil || !hasTicket || selected == nil {
				return nil
			}
			cloned := cloneMallCells(activeBeltItems)
			runtime.beltSeedMu.Lock()
			defer runtime.beltSeedMu.Unlock()
			if runtime.beltSeedCells == nil {
				runtime.beltSeedCells = make(map[string]map[uint8]inventory.ItemInstance)
			}
			key := mallCharacterKey(sessionTicket.Login, selected.LiveCharacter().ID)
			if len(cloned) == 0 {
				delete(runtime.beltSeedCells, key)
				return nil
			}
			runtime.beltSeedCells[key] = cloned
			return nil
		}
		executeOpenBeltWindowItemMove := func(packet itemproto.ClientMovePacket, selectedPlayer *player.Runtime) gameflow.ItemMoveResult {
			if selectedPlayer == nil || !hasActiveBeltOpen {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			if packet.Source.WindowType != itemproto.WindowBeltInventory || packet.Destination.WindowType != itemproto.WindowBeltInventory {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			if packet.Source.Cell >= itemproto.BeltInventoryMaxCell || packet.Destination.Cell >= itemproto.BeltInventoryMaxCell {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			sourceSlot := uint8(packet.Source.Cell)
			destinationSlot := uint8(packet.Destination.Cell)
			if sourceSlot == destinationSlot {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			sourceItem, occupied := activeBeltItems[sourceSlot]
			if !occupied {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			template, ok := runtime.itemTemplates[sourceItem.Vnum]
			if !ok || !itemcatalog.ValidTemplate(template) || sourceItem.Vnum != template.Vnum || sourceItem.Count == 0 || sourceItem.Count > template.MaxCount {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			if sourceItem.Equipped || sourceItem.Locked {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			if err := sourceItem.Validate(); err != nil {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			if packet.Count != 0 && uint16(packet.Count) != sourceItem.Count {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			if _, destinationOccupied := activeBeltItems[destinationSlot]; destinationOccupied {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			resultItem, ok := safeboxWholeStackRelocateItem(sourceItem, inventory.SlotIndex(destinationSlot))
			if !ok {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			setFrame, err := encodeBootstrapItemFrameWithTemplates(itemproto.BeltPosition(uint16(destinationSlot)), resultItem, runtime.itemTemplates)
			if err != nil {
				return gameflow.ItemMoveResult{Accepted: false}
			}
			frames := [][]byte{
				itemproto.EncodeDel(itemproto.DelPacket{Position: itemproto.BeltPosition(uint16(sourceSlot))}),
				setFrame,
			}
			delete(activeBeltItems, sourceSlot)
			activeBeltItems[destinationSlot] = resultItem
			if err := persistActiveBeltCells(selectedPlayer); err != nil {
				delete(activeBeltItems, destinationSlot)
				activeBeltItems[sourceSlot] = sourceItem
				_ = persistActiveBeltCells(selectedPlayer)
				return gameflow.ItemMoveResult{Accepted: false}
			}
			return gameflow.ItemMoveResult{Accepted: true, Frames: frames}
		}
		encodeActiveBeltSetFrames := func() [][]byte {
			if len(activeBeltItems) == 0 {
				return nil
			}
			slots := make([]uint8, 0, len(activeBeltItems))
			for slot := range activeBeltItems {
				if uint16(slot) >= itemproto.BeltInventoryMaxCell {
					continue
				}
				slots = append(slots, slot)
			}
			sort.Slice(slots, func(i, j int) bool { return slots[i] < slots[j] })
			frames := make([][]byte, 0, len(slots))
			for _, slot := range slots {
				item := activeBeltItems[slot]
				frame, err := encodeBootstrapItemFrameWithTemplates(itemproto.BeltPosition(uint16(slot)), item, runtime.itemTemplates)
				if err != nil {
					continue
				}
				frames = append(frames, frame)
			}
			return frames
		}
		setActiveBeltOpen := func(open bool) {
			if !open {
				hasActiveBeltOpen = false
				return
			}
			hasActiveBeltOpen = true
		}
		openBeltPresentation := func() [][]byte {
			setActiveBeltOpen(true)
			hydrateActiveBeltFromSeed()
			return encodeActiveBeltSetFrames()
		}
		encodeActiveMallSetFrames := func() [][]byte {
			if len(activeMallItems) == 0 {
				return nil
			}
			capacity := bootstrapMallCapacity(activeMallSize)
			slots := make([]uint8, 0, len(activeMallItems))
			for slot := range activeMallItems {
				if capacity > 0 && slot >= capacity {
					continue
				}
				slots = append(slots, slot)
			}
			sort.Slice(slots, func(i, j int) bool { return slots[i] < slots[j] })
			frames := make([][]byte, 0, len(slots))
			for _, slot := range slots {
				item := activeMallItems[slot]
				frame, err := encodeBootstrapMallSetFrame(itemproto.Position{WindowType: itemproto.WindowMall, Cell: uint16(slot)}, item, runtime.itemTemplates)
				if err != nil {
					continue
				}
				frames = append(frames, frame)
			}
			return frames
		}
		setActiveMallOpen := func(size uint8, open bool) {
			if !open {
				hasActiveMallOpen = false
				activeMallSize = 0
				return
			}
			hasActiveMallOpen = true
			activeMallSize = size
		}
		openMallPresentation := func(size uint8) [][]byte {
			setActiveMallOpen(size, true)
			hydrateActiveMallFromSeed()
			frames := [][]byte{itemproto.EncodeMallOpen(itemproto.MallOpenPacket{Size: size})}
			frames = append(frames, encodeActiveMallSetFrames()...)
			return frames
		}
		setActiveRefineDialog := func(dialog refineDialogPresentation, open bool) {
			if !open {
				hasActiveRefineDialog = false
				activeRefineDialog = refineDialogPresentation{}
				if joinedSharedWorld && sharedWorld != nil && sharedWorldID != 0 {
					sharedWorld.SetRefineWindowOpen(sharedWorldID, false)
				}
				return
			}
			activeRefineDialog = dialog
			hasActiveRefineDialog = true
			if joinedSharedWorld && sharedWorld != nil && sharedWorldID != 0 {
				sharedWorld.SetRefineWindowOpen(sharedWorldID, true)
			}
		}
		clearActiveCubeSlots := func() {
			for i := range activeCubeSlots {
				activeCubeSlots[i] = cubeSlotUnbound
			}
		}
		setActiveCubeOpen := func(open bool, npcVnum uint32) {
			if !open {
				hasActiveCubeOpen = false
				activeCubeNPCVnum = 0
				clearActiveCubeSlots()
				if joinedSharedWorld && sharedWorld != nil && sharedWorldID != 0 {
					sharedWorld.SetCubeWindowOpen(sharedWorldID, false)
				}
				return
			}
			hasActiveCubeOpen = true
			activeCubeNPCVnum = npcVnum
			clearActiveCubeSlots()
			if joinedSharedWorld && sharedWorld != nil && sharedWorldID != 0 {
				sharedWorld.SetCubeWindowOpen(sharedWorldID, true)
			}
		}
		boundCubeMaterials := func(selected *player.Runtime) []cubestore.BoundMaterial {
			if selected == nil {
				return nil
			}
			liveBySlot := cubeSpendableInventory(selected)
			bound := make([]cubestore.BoundMaterial, 0, cubestore.CubeMaxNum)
			for _, invenIndex := range activeCubeSlots {
				if invenIndex == cubeSlotUnbound {
					continue
				}
				item, ok := liveBySlot[inventory.SlotIndex(invenIndex)]
				if !ok {
					continue
				}
				bound = append(bound, cubestore.BoundMaterial{Vnum: item.Vnum, Count: item.Count})
			}
			return bound
		}
		cubeInfoCommandFrames := func(selected *player.Runtime) [][]byte {
			recipes := cubestore.RecipesForNPC(runtime.cubeRecipes, activeCubeNPCVnum)
			gold := uint64(0)
			// MatchSimpleRecipeGold covers a simple AND-list or the first
			// covering authored OR-material group for this NPC.
			if matchedGold, ok := cubestore.MatchSimpleRecipeGold(recipes, boundCubeMaterials(selected)); ok {
				gold = matchedGold
			}
			return [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
				Type:    chatproto.ChatTypeCommand,
				Message: cubestore.FormatCubeInfoCommand(gold),
			})}
		}
		findLiveInventoryCell := func(selected *player.Runtime, cell uint16) (inventory.ItemInstance, bool) {
			if selected == nil || cell >= uint16(inventory.CarriedInventorySlotCount) {
				return inventory.ItemInstance{}, false
			}
			for _, item := range selected.LiveInventory() {
				if item.Equipped || item.Slot != inventory.SlotIndex(cell) || item.ID == 0 || item.Vnum == 0 || item.Count == 0 {
					continue
				}
				return item, true
			}
			return inventory.ItemInstance{}, false
		}
		closeActiveCubeOpenFrames := func() [][]byte {
			if !hasActiveCubeOpen {
				return nil
			}
			setActiveCubeOpen(false, 0)
			return [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
				Type:    chatproto.ChatTypeCommand,
				Message: "cube close",
			})}
		}
		openActiveCubeOpenFrames := func(npcVnum uint32) [][]byte {
			setActiveCubeOpen(true, npcVnum)
			return [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
				Type:    chatproto.ChatTypeCommand,
				Message: fmt.Sprintf("cube open %d", npcVnum),
			})}
		}
		clearActiveMyShopOpen := func() {
			hasActiveMyShopOpen = false
			if joinedSharedWorld && sharedWorld != nil && sharedWorldID != 0 {
				sharedWorld.SetMyShopWindowOpen(sharedWorldID, false, "", nil)
			}
		}
		setActiveMyShopOpen := func(sign string, stock []myShopStockRow) {
			hasActiveMyShopOpen = true
			if joinedSharedWorld && sharedWorld != nil && sharedWorldID != 0 {
				sharedWorld.SetMyShopWindowOpen(sharedWorldID, true, sign, stock)
			}
		}
		rememberMyShopUnitPricesFromStock := func(stock []myShopStockRow) {
			next := make(map[uint32]uint32, len(stock))
			for _, row := range stock {
				if row.Vnum == 0 || row.Count == 0 {
					continue
				}
				next[row.Vnum] = row.Price / uint32(row.Count)
			}
			myShopRememberedUnitPrices = next
			myShopPriceListRematerialized = false
		}
		hydrateMyShopUnitPricesFromCharacter := func(character loginticket.Character) {
			myShopRememberedUnitPrices = loginticket.MyShopUnitPriceMap(character.MyShopUnitPrices)
			myShopPriceListRematerialized = false
		}
		persistMyShopUnitPricesFromRemembered := func(previousSelected loginticket.Character) bool {
			if selectedPlayer == nil {
				return false
			}
			persistedSelected := selectedPlayer.PersistedSnapshot()
			persistedSelected.MyShopUnitPrices = loginticket.MyShopUnitPricesFromMap(myShopRememberedUnitPrices)
			updatedCharacters, ok := selectedCharacterSnapshotUpdate(sessionTicket.Characters, selectedPlayer.SessionLink().CharacterIndex, persistedSelected)
			if !ok || !saveAccountSnapshot(accounts, sessionTicket.Login, sessionTicket.Empire, updatedCharacters) {
				selectedPlayer.ApplyPersistedSnapshot(previousSelected)
				return false
			}
			sessionTicket.Characters = updatedCharacters
			selectedPlayer.SetPersistedSnapshot(persistedSelected)
			return true
		}
		refreshGuestMyShopBrowseFlag := func() {
			if activeGuestMyShopHostVID == 0 {
				return
			}
			if joinedSharedWorld && sharedWorld != nil && sharedWorldID != 0 && sharedWorld.HasMyShopGuestBrowse(sharedWorldID) {
				return
			}
			activeGuestMyShopHostVID = 0
		}
		clearActiveGuestMyShopBrowse := func() {
			activeGuestMyShopHostVID = 0
			if joinedSharedWorld && sharedWorld != nil && sharedWorldID != 0 {
				sharedWorld.ClearMyShopGuestBrowse(sharedWorldID)
			}
		}
		closeActiveGuestMyShopBrowseFrames := func() [][]byte {
			refreshGuestMyShopBrowseFlag()
			if activeGuestMyShopHostVID == 0 {
				return nil
			}
			clearActiveGuestMyShopBrowse()
			return [][]byte{shopproto.EncodeServerEnd()}
		}
		enqueueMyShopSignAroundBroadcast := func(frames [][]byte) {
			if len(frames) == 0 || selectedPlayer == nil || !joinedSharedWorld || sharedWorld == nil || sharedWorldID == 0 {
				return
			}
			if !sharedWorld.HasLiveSession(sharedWorldID) {
				return
			}
			sharedWorld.EnqueueToVisibleSessions(sharedWorldID, selectedPlayer.LiveCharacter(), frames)
		}
		closeActiveMyShopOpenFrames := func() [][]byte {
			if !hasActiveMyShopOpen {
				return nil
			}
			vid := uint32(0)
			if selectedPlayer != nil {
				vid = selectedPlayer.LiveCharacter().VID
			}
			clearActiveMyShopOpen()
			frames := [][]byte{shopproto.EncodeServerShopSign(shopproto.ServerShopSignPacket{
				VID:  vid,
				Sign: "",
			})}
			enqueueMyShopSignAroundBroadcast(frames)
			return frames
		}
		appendPostFloorMerchantCloseFrame := func(frames [][]byte, clearTarget bool) [][]byte {
			if !clearTarget || !hasActiveMerchantBuy || activeMerchantBuy.TargetVID == 0 {
				return frames
			}
			clearActiveMerchantBuy()
			return append(frames, shopproto.EncodeServerEnd())
		}
		appendPostFloorMyShopCloseFrame := func(frames [][]byte, clearTarget bool) [][]byte {
			if !clearTarget {
				return frames
			}
			guestCloseFrames := closeActiveGuestMyShopBrowseFrames()
			if len(guestCloseFrames) > 0 {
				frames = append(frames, guestCloseFrames...)
			}
			closeFrames := closeActiveMyShopOpenFrames()
			if len(closeFrames) == 0 {
				return frames
			}
			return append(frames, closeFrames...)
		}
		appendPostFloorSafeboxCloseFrame := func(frames [][]byte, clearTarget bool) [][]byte {
			if !clearTarget {
				return frames
			}
			clearPendingSafeboxPasswordChallenge()
			if !hasActiveSafeboxOpen {
				return frames
			}
			setActiveSafeboxOpen(0, false)
			armSafeboxReopenCooldown()
			return append(frames, chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
				Type:    chatproto.ChatTypeCommand,
				Message: "CloseSafebox",
			}))
		}
		appendPostFloorCubeCloseFrame := func(frames [][]byte, clearTarget bool) [][]byte {
			if !clearTarget {
				return frames
			}
			closeFrames := closeActiveCubeOpenFrames()
			if len(closeFrames) == 0 {
				return frames
			}
			return append(frames, closeFrames...)
		}
		appendPostFloorExchangeCloseFrame := func(frames [][]byte, clearTarget bool) [][]byte {
			if !clearTarget || sharedWorld == nil || !joinedSharedWorld || sharedWorldID == 0 || !sharedWorld.HasLiveSession(sharedWorldID) {
				return frames
			}
			closeFrames, ok := sharedWorld.CloseExchange(sharedWorldID)
			if !ok || len(closeFrames) == 0 {
				return frames
			}
			return append(frames, closeFrames...)
		}
		appendPostFloorContextCloseFrames := func(frames [][]byte, clearTarget bool) [][]byte {
			frames = appendPostFloorMerchantCloseFrame(frames, clearTarget)
			frames = appendPostFloorMyShopCloseFrame(frames, clearTarget)
			frames = appendPostFloorCubeCloseFrame(frames, clearTarget)
			frames = appendPostFloorSafeboxCloseFrame(frames, clearTarget)
			frames = appendPostFloorExchangeCloseFrame(frames, clearTarget)
			if clearTarget {
				setActiveRefineDialog(refineDialogPresentation{}, false)
			}
			return frames
		}
		prependMerchantCloseFrame := func(frames [][]byte) [][]byte {
			if !hasActiveMerchantBuy || activeMerchantBuy.TargetVID == 0 {
				return frames
			}
			clearActiveMerchantBuy()
			return append([][]byte{shopproto.EncodeServerEnd()}, frames...)
		}
		prependMyShopCloseFrame := func(frames [][]byte) [][]byte {
			closeFrames := closeActiveMyShopOpenFrames()
			if len(closeFrames) > 0 {
				frames = append(closeFrames, frames...)
			}
			guestCloseFrames := closeActiveGuestMyShopBrowseFrames()
			if len(guestCloseFrames) == 0 {
				return frames
			}
			return append(guestCloseFrames, frames...)
		}
		prependCubeCloseFrame := func(frames [][]byte) [][]byte {
			closeFrames := closeActiveCubeOpenFrames()
			if len(closeFrames) == 0 {
				return frames
			}
			return append(closeFrames, frames...)
		}
		prependSafeboxCloseFrame := func(frames [][]byte) [][]byte {
			clearPendingSafeboxPasswordChallenge()
			if !hasActiveSafeboxOpen {
				return frames
			}
			setActiveSafeboxOpen(0, false)
			armSafeboxReopenCooldown()
			return append([][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
				Type:    chatproto.ChatTypeCommand,
				Message: "CloseSafebox",
			})}, frames...)
		}
		prependExchangeCloseFrame := func(frames [][]byte) [][]byte {
			if sharedWorld == nil || !joinedSharedWorld || sharedWorldID == 0 || !sharedWorld.HasLiveSession(sharedWorldID) {
				return frames
			}
			closeFrames, ok := sharedWorld.CloseExchange(sharedWorldID)
			if !ok || len(closeFrames) == 0 {
				return frames
			}
			return append(closeFrames, frames...)
		}
		exchangeDisplaysCarriedSlot := func(slot inventory.SlotIndex) bool {
			if sharedWorld == nil || !joinedSharedWorld || sharedWorldID == 0 || !sharedWorld.HasLiveSession(sharedWorldID) {
				return false
			}
			return sharedWorld.HasExchangeDisplayedCarriedSlot(sharedWorldID, slot)
		}
		closeTransferExchangeShell := func() [][]byte {
			if sharedWorld == nil || !joinedSharedWorld || sharedWorldID == 0 || !sharedWorld.HasLiveSession(sharedWorldID) {
				return nil
			}
			closeFrames, ok := sharedWorld.CloseExchange(sharedWorldID)
			if !ok || len(closeFrames) == 0 {
				return nil
			}
			return closeFrames
		}
		prependTransferBusyCloseFrames := func(frames [][]byte, exchangeCloseFrames [][]byte, rebootstrap bool) [][]byte {
			if !rebootstrap {
				return frames
			}
			if len(exchangeCloseFrames) > 0 {
				frames = append(append([][]byte{}, exchangeCloseFrames...), frames...)
			}
			frames = prependSafeboxCloseFrame(frames)
			frames = prependCubeCloseFrame(frames)
			frames = prependMyShopCloseFrame(frames)
			return prependMerchantCloseFrame(frames)
		}
		clearActiveCombatTarget := func() {
			killingFlyTargetVID = 0
			killingFlySnapshotVersion = 0
			engagedEntityIDs := make([]uint64, 0)
			if sharedWorld != nil && sharedWorldID != 0 {
				sharedWorld.mu.Lock()
				for entityID, engagedBy := range sharedWorld.staticActorCombatEngagedBy {
					if engagedBy == sharedWorldID {
						engagedEntityIDs = append(engagedEntityIDs, entityID)
					}
				}
				sharedWorld.mu.Unlock()
				for _, entityID := range engagedEntityIDs {
					runtime.clearSpawnGroupChaseStep(entityID)
				}
			}
			activeCombatTargetVID = 0
			activeCombatTargetMarkerVID = 0
			activeCombatTargetSnapshotVersion = 0
			nextAllowedNormalAttackAt = time.Time{}
			pendingPracticeMobServerOriginRetaliation = false
			pendingPracticeMobServerOriginRetaliationAt = time.Time{}
			pendingPracticeMobServerOriginRetaliationTargetVID = 0
			pendingPracticeMobServerOriginRetaliationSnapshotVersion = 0
			issuedPracticeMobServerOriginRetaliationSnapshotVersion = 0
			if sharedWorld != nil && sharedWorldID != 0 {
				sharedWorld.ClearSessionCombatTarget(sharedWorldID)
				sharedWorld.ClearStaticActorCombatEngagementsBySubject(sharedWorldID)
			}
			// Transfer/relocate may already have released engagement ownership before
			// this helper runs; prune drops any chase deadlines that lost eligibility.
			runtime.pruneSpawnGroupChaseStepSchedules()
			for _, entityID := range engagedEntityIDs {
				runtime.syncSpawnGroupHomewardStepScheduleForEntity(entityID)
				_ = runtime.persistSpawnGroupCombatState(entityID)
			}
			runtime.pruneSpawnGroupHomewardStepSchedules()
		}
		clearPendingPracticeMobServerOriginRetaliation := func() {
			pendingPracticeMobServerOriginRetaliation = false
			pendingPracticeMobServerOriginRetaliationAt = time.Time{}
			pendingPracticeMobServerOriginRetaliationTargetVID = 0
			pendingPracticeMobServerOriginRetaliationSnapshotVersion = 0
			if sharedWorld != nil && sharedWorldID != 0 {
				sharedWorld.ClearSessionCombatRetaliation(sharedWorldID)
			}
		}
		resetPracticeMobServerOriginRetaliationState := func() {
			clearPendingPracticeMobServerOriginRetaliation()
			issuedPracticeMobServerOriginRetaliationSnapshotVersion = 0
		}
		scheduleFirstPracticeMobServerOriginRetaliation := func(targetVID uint32, snapshotVersion uint64) {
			if targetVID == 0 || snapshotVersion == 0 || issuedPracticeMobServerOriginRetaliationSnapshotVersion == snapshotVersion {
				return
			}
			if pendingPracticeMobServerOriginRetaliation && pendingPracticeMobServerOriginRetaliationTargetVID == targetVID && pendingPracticeMobServerOriginRetaliationSnapshotVersion == snapshotVersion {
				return
			}
			now := sessionNow()
			delay := bootstrapPracticeMobServerOriginRetaliationDelay
			if runtime != nil {
				if actor, ok := runtime.SpawnGroup(uint64(targetVID)); ok {
					delay = worldruntime.EffectiveStaticActorSpawnReactionDelay(actor.CombatProfile)
				}
			}
			readyAt := now.Add(delay)
			pendingPracticeMobServerOriginRetaliation = true
			pendingPracticeMobServerOriginRetaliationAt = readyAt
			pendingPracticeMobServerOriginRetaliationTargetVID = targetVID
			pendingPracticeMobServerOriginRetaliationSnapshotVersion = snapshotVersion
			issuedPracticeMobServerOriginRetaliationSnapshotVersion = snapshotVersion
			if sharedWorld != nil && sharedWorldID != 0 {
				sharedWorld.SetSessionCombatRetaliation(sharedWorldID, targetVID, snapshotVersion, readyAt)
			}
		}
		var armPracticeMobServerOriginRetaliationFromProximityEngagement func()
		var flushPendingPracticeMobServerOriginRetaliation func(pending *pendingServerFrames)
		validSelectedMarkerBeforeMovement := func() bool {
			if sharedWorld == nil || activeCombatTargetMarkerVID == 0 || activeCombatTargetMarkerVID != activeCombatTargetVID {
				return false
			}
			snapshot, ok := sharedWorld.CombatTargetSnapshot(sharedWorldID)
			return ok && snapshot.TargetVID == activeCombatTargetVID && snapshot.SnapshotVersion == activeCombatTargetSnapshotVersion
		}
		clearInvalidActiveCombatTargetAfterMovement := func(hadValidMarker bool) {
			if runtime == nil || !joinedSharedWorld || sharedWorldID == 0 || sharedWorld == nil || !sharedWorld.HasLiveSession(sharedWorldID) {
				return
			}
			if activeCombatTargetVID != 0 {
				resolution := runtime.resolveStaticActorCombatTarget(sharedWorldID, activeCombatTargetVID)
				if resolution.Accepted && resolution.Packet != nil && resolution.Packet.TargetVID == activeCombatTargetVID {
					return
				}
				deleteMarker := hadValidMarker && activeCombatTargetMarkerVID == activeCombatTargetVID &&
					(resolution.Failure == StaticActorCombatTargetFailureTargetNotVisible || resolution.Failure == StaticActorCombatTargetFailureTargetOutOfRange)
				sharedWorld.consumeCombatMarker(sharedWorldID, activeCombatTargetVID, activeCombatTargetSnapshotVersion, true, deleteMarker, pending)
				clearActiveCombatTarget()
				return
			}
			// Proximity-only engagement has no selected target. Leaving the
			// default aggro radius must still cancel delayed retaliation and
			// release engaged_by without inventing TARGET(0, 0).
			released := sharedWorld.ReleaseProximitySpawnGroupEngagementsOutsideAggroRadius(sharedWorldID)
			if len(released) == 0 {
				return
			}
			clearPendingPracticeMobServerOriginRetaliation()
			issuedPracticeMobServerOriginRetaliationSnapshotVersion = 0
			for _, entityID := range released {
				runtime.clearSpawnGroupChaseStep(entityID)
				runtime.syncSpawnGroupHomewardStepScheduleForEntity(entityID)
				_ = runtime.persistSpawnGroupCombatState(entityID)
			}
			runtime.pruneSpawnGroupChaseStepSchedules()
			runtime.pruneSpawnGroupHomewardStepSchedules()
		}
		clearInvalidActiveMerchantBuyAfterMovement := func() {
			if !hasActiveMerchantBuy || activeMerchantBuy.TargetVID == 0 || runtime == nil || !joinedSharedWorld || sharedWorldID == 0 || sharedWorld == nil || !sharedWorld.HasLiveSession(sharedWorldID) {
				return
			}
			resolution := runtime.resolveStaticActorInteraction(sharedWorldID, activeMerchantBuy.TargetVID)
			if resolution.Accepted && resolution.Definition.Kind == interactionstore.KindShopPreview && reflect.DeepEqual(activeMerchantBuy.Definition, resolution.Definition) {
				return
			}
			clearActiveMerchantBuy()
			pending.Enqueue([][]byte{shopproto.EncodeServerEnd()})
		}
		clearInvalidActiveSafeboxOpenAfterMovement := func(x int32, y int32) {
			if !hasActiveSafeboxOpen || !hasSafeboxOpenAnchor {
				return
			}
			if worldruntime.ApproxDistance(x-safeboxOpenAnchorX, y-safeboxOpenAnchorY) <= bootstrapSafeboxOpenMaxDistance {
				return
			}
			clearPendingSafeboxPasswordChallenge()
			setActiveSafeboxOpen(0, false)
			armSafeboxReopenCooldown()
			pending.Enqueue([][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
				Type:    chatproto.ChatTypeCommand,
				Message: "CloseSafebox",
			})})
		}
		clearLiveCharacterRegistration := func() {
			if liveCharacterRegistrationID == 0 {
				return
			}
			runtime.unregisterLiveCharacterSnapshotter(liveCharacterRegistrationName, liveCharacterRegistrationID)
			liveCharacterRegistrationName = ""
			liveCharacterRegistrationID = 0
		}
		refreshLiveCharacterRegistration := func() {
			clearLiveCharacterRegistration()
			if runtime == nil || !hasSelected || selectedPlayer == nil {
				return
			}
			selected := selectedPlayer.LiveCharacter()
			if selected.ID == 0 {
				return
			}
			name := normalizeLiveCharacterName(selected.Name)
			if name == "" {
				return
			}
			liveCharacterRegistrationName = name
			liveCharacterRegistrationID = runtime.registerLiveCharacterSnapshotter(name, sessionTicket.Login, func() (liveCharacterStateSnapshot, bool) {
				stateMu.Lock()
				defer stateMu.Unlock()
				if !hasSelected || selectedPlayer == nil {
					return liveCharacterStateSnapshot{}, false
				}
				current := selectedPlayer.LiveCharacter()
				if current.ID == 0 || normalizeLiveCharacterName(current.Name) != name {
					return liveCharacterStateSnapshot{}, false
				}
				return buildLiveCharacterStateSnapshot(current), true
			}, func() (loginticket.Character, bool) {
				stateMu.Lock()
				defer stateMu.Unlock()
				if !hasSelected || selectedPlayer == nil {
					return loginticket.Character{}, false
				}
				current := selectedPlayer.LiveCharacter()
				if current.ID == 0 || normalizeLiveCharacterName(current.Name) != name {
					return loginticket.Character{}, false
				}
				return current, true
			}, func(updated loginticket.Character) bool {
				stateMu.Lock()
				defer stateMu.Unlock()
				if !hasSelected || selectedPlayer == nil {
					return false
				}
				current := selectedPlayer.LiveCharacter()
				if current.ID == 0 || updated.ID == 0 || current.ID != updated.ID || normalizeLiveCharacterName(current.Name) != name {
					return false
				}
				link := selectedPlayer.SessionLink()
				updatedCharacters, ok := selectedCharacterSnapshotUpdate(sessionTicket.Characters, link.CharacterIndex, updated)
				if !ok {
					return false
				}
				sessionTicket.Characters = updatedCharacters
				selectedPlayer.ApplyPersistedSnapshot(updated)
				return true
			})
		}
		refreshSelectedPlayerFromAccountSnapshot := func() bool {
			if accounts == nil {
				return true
			}
			if !hasTicket || !hasSelected {
				return false
			}
			account, ok := loadOrCreateAccount(accounts, sessionTicket.Login)
			if !ok {
				selectedPlayer = nil
				clearLiveCharacterRegistration()
				return false
			}
			sessionTicket.Empire = account.Empire
			sessionTicket.Characters = cloneCharacters(account.Characters)
			if int(selectedIndex) >= len(sessionTicket.Characters) {
				selectedPlayer = nil
				clearLiveCharacterRegistration()
				return false
			}
			selected := sessionTicket.Characters[selectedIndex]
			if selected.ID == 0 {
				selectedPlayer = nil
				clearLiveCharacterRegistration()
				return false
			}
			if selectedPlayer == nil {
				selectedPlayer = player.NewRuntime(selected, player.SessionLink{Login: sessionTicket.Login, CharacterIndex: selectedIndex})
			} else {
				selectedPlayer.ApplyPersistedSnapshot(selected)
			}
			hydrateMyShopUnitPricesFromCharacter(selected)
			refreshLiveCharacterRegistration()
			return true
		}
		currentSelectedPlayer := func() (*player.Runtime, bool) {
			if !hasTicket || !hasSelected || int(selectedIndex) >= len(sessionTicket.Characters) {
				return nil, false
			}
			if !joinedSharedWorld && !refreshSelectedPlayerFromAccountSnapshot() {
				return nil, false
			}
			if selectedPlayer != nil {
				return selectedPlayer, true
			}
			selected := sessionTicket.Characters[selectedIndex]
			if selected.ID == 0 {
				return nil, false
			}
			selectedPlayer = player.NewRuntime(selected, player.SessionLink{Login: sessionTicket.Login, CharacterIndex: selectedIndex})
			refreshLiveCharacterRegistration()
			return selectedPlayer, true
		}
		selectedPlayerAtBootstrapHPFloor := func(selected *player.Runtime) bool {
			if selected == nil {
				return false
			}
			return selected.LiveCharacter().Points[bootstrapPlayerPointValueIndex] <= 0
		}
		ownsLiveSharedWorldSession := func() bool {
			return joinedSharedWorld && sharedWorldID != 0 && sharedWorld.HasLiveSession(sharedWorldID)
		}
		selectedTargetCreateFlyPresentation := func(targetVID uint32) (uint32, uint32, uint64, bool) {
			if !ownsLiveSharedWorldSession() {
				return 0, 0, 0, false
			}
			selectedPlayer, ok := currentSelectedPlayer()
			if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
				return 0, 0, 0, false
			}
			selected := selectedPlayer.LiveCharacter()
			if selected.ID == 0 || selected.VID == 0 {
				return 0, 0, 0, false
			}
			if targetVID == 0 || targetVID != activeCombatTargetVID {
				return 0, 0, 0, false
			}
			resolution := runtime.resolveStaticActorCombatTarget(sharedWorldID, targetVID)
			if !resolution.Accepted || resolution.Packet == nil || resolution.Packet.TargetVID != targetVID {
				return 0, 0, 0, false
			}
			if resolution.SnapshotVersion != activeCombatTargetSnapshotVersion {
				return 0, 0, 0, false
			}
			return selected.VID, targetVID, resolution.Actor.EntityID, true
		}
		myShopBagUseBusyOpen := func() bool {
			return hasActiveMerchantBuy || hasActiveSafeboxOpen || hasActiveRefineDialog || hasActiveMyShopOpen || hasActiveCubeOpen ||
				(ownsLiveSharedWorldSession() && sharedWorld != nil && sharedWorld.hasActiveExchange(sharedWorldID))
		}
		encodeMyShopBagUseCommandFrames := func(vnum uint32) [][]byte {
			frames := make([][]byte, 0, 2)
			if vnum == myShopOpenSilkBagVnum && !myShopPriceListRematerialized {
				if len(myShopRememberedUnitPrices) == 0 {
					frames = append(frames, chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
						Type:    chatproto.ChatTypeCommand,
						Message: fmt.Sprintf("MyShopPriceList %d %d", 1, 0),
					}))
				} else {
					vnums := make([]uint32, 0, len(myShopRememberedUnitPrices))
					for rememberedVnum := range myShopRememberedUnitPrices {
						vnums = append(vnums, rememberedVnum)
					}
					sort.Slice(vnums, func(i, j int) bool { return vnums[i] < vnums[j] })
					for _, rememberedVnum := range vnums {
						frames = append(frames, chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
							Type:    chatproto.ChatTypeCommand,
							Message: fmt.Sprintf("MyShopPriceList %d %d", rememberedVnum, myShopRememberedUnitPrices[rememberedVnum]),
						}))
					}
				}
				myShopPriceListRematerialized = true
			}
			frames = append(frames, chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
				Type:    chatproto.ChatTypeCommand,
				Message: myShopOpenPrivateShopCommandMessage,
			}))
			return frames
		}
		tryExecuteMyShopBagUse := func(slot inventory.SlotIndex) (gameflow.ItemUseResult, bool) {
			selectedPlayer, ok := currentSelectedPlayer()
			if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
				return gameflow.ItemUseResult{}, false
			}
			if exchangeDisplaysCarriedSlot(slot) {
				return gameflow.ItemUseResult{Accepted: false}, true
			}
			occupancy := 0
			var bag inventory.ItemInstance
			for _, item := range selectedPlayer.LiveInventory() {
				if item.Equipped || item.Slot != slot {
					continue
				}
				occupancy++
				bag = item
			}
			if occupancy != 1 || bag.Locked || (bag.Vnum != myShopOpenShopBagVnum && bag.Vnum != myShopOpenSilkBagVnum) || bag.Count == 0 {
				return gameflow.ItemUseResult{}, false
			}
			if err := bag.Validate(); err != nil {
				return gameflow.ItemUseResult{}, false
			}
			template, ok := runtime.itemTemplates[bag.Vnum]
			if !ok || !itemcatalog.ValidTemplate(template) || template.EquipSlot != "" {
				return gameflow.ItemUseResult{}, false
			}
			if myShopBagUseBusyOpen() {
				return gameflow.ItemUseResult{
					Accepted: true,
					Frames: [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
						Type:    chatproto.ChatTypeInfo,
						VID:     0,
						Empire:  0,
						Message: myShopBagUseBusyInfoMessage,
					})},
				}, true
			}
			if selectedPlayer.EquipmentSlotOccupied(inventory.EquipmentSlotBody) {
				return gameflow.ItemUseResult{
					Accepted: true,
					Frames: [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
						Type:    chatproto.ChatTypeInfo,
						VID:     0,
						Empire:  0,
						Message: myShopOpenArmorRequiredInfoMessage,
					})},
				}, true
			}
			return gameflow.ItemUseResult{
				Accepted: true,
				Frames:   encodeMyShopBagUseCommandFrames(bag.Vnum),
			}, true
		}
		armPracticeMobServerOriginRetaliationFromProximityEngagement = func() {
			if !ownsLiveSharedWorldSession() || sharedWorld == nil || sharedWorldID == 0 {
				return
			}
			if pendingPracticeMobServerOriginRetaliation {
				return
			}
			for _, target := range sharedWorld.EngagedSpawnGroupRetaliationArmTargets(sharedWorldID) {
				scheduleFirstPracticeMobServerOriginRetaliation(target.TargetVID, target.SnapshotVersion)
				if pendingPracticeMobServerOriginRetaliation {
					return
				}
			}
		}
		applySelectedCharacterTransfer := func(mapIndex uint32, x int32, y int32, rebootstrap bool) (RelocationPreview, [][]byte, bool) {
			selectedPlayer, ok := currentSelectedPlayer()
			if !ok || !joinedSharedWorld || sharedWorldID == 0 {
				return RelocationPreview{}, nil, false
			}
			selected := selectedPlayer.PersistedSnapshot()
			selectedLink := selectedPlayer.SessionLink()
			buildUpdatedSelection := func(updated loginticket.Character) ([]loginticket.Character, loginticket.Character, loginticket.Character, bool) {
				updatedPersisted := selectedPlayer.PersistedSnapshot()
				updatedLive := selectedPlayer.LiveCharacter()
				if updatedPersisted.ID == 0 || updatedLive.ID == 0 {
					return nil, loginticket.Character{}, loginticket.Character{}, false
				}
				updatedPersisted.MapIndex = updated.MapIndex
				updatedPersisted.X = updated.X
				updatedPersisted.Y = updated.Y
				updatedLive.MapIndex = updated.MapIndex
				updatedLive.X = updated.X
				updatedLive.Y = updated.Y
				updatedCharacters, ok := selectedCharacterSnapshotUpdate(sessionTicket.Characters, selectedLink.CharacterIndex, updatedPersisted)
				if !ok {
					return nil, loginticket.Character{}, loginticket.Character{}, false
				}
				return updatedCharacters, updatedPersisted, updatedLive, true
			}
			var transferResult RelocationPreview
			var transferFrames [][]byte
			var transferExchangeCloseFrames [][]byte
			transferFlow := warp.NewFlow(warp.Config{
				Endpoint: func() *worldproto.WarpPacket {
					if !rebootstrap {
						return nil
					}
					// Same-process self warp. Addr/port are this process's advertised
					// login endpoint, not a channel hop. Coordinates come from the
					// committed destination inside the warp flow.
					return &worldproto.WarpPacket{Addr: advertisedAddr, Port: advertisedPort}
				}(),
				Persist: func(updated loginticket.Character) bool {
					updatedCharacters, _, _, ok := buildUpdatedSelection(updated)
					if !ok {
						return false
					}
					return saveAccountSnapshot(accounts, sessionTicket.Login, sessionTicket.Empire, updatedCharacters)
				},
				Rollback: func(previous loginticket.Character) bool {
					return saveAccountSnapshot(accounts, sessionTicket.Login, sessionTicket.Empire, sessionTicket.Characters)
				},
				Commit: func(updated loginticket.Character) (warp.Result, bool) {
					updatedCharacters, updatedPersisted, updatedLive, ok := buildUpdatedSelection(updated)
					if !ok {
						return warp.Result{}, false
					}
					if rebootstrap {
						// Close the exchange shell before Transfer so out-of-range
						// teardown cannot enqueue a late END after the burst, and so
						// same-map in-range destinations still tear the shell down.
						transferExchangeCloseFrames = closeTransferExchangeShell()
						runtime.flushReadyStaticActorRespawns()
						runtime.flushDueSpawnGroupReturnSteps()
						runtime.flushDueSpawnGroupHomewardSteps()
						runtime.flushDueSpawnGroupRoamSteps()
						runtime.flushPendingSpawnGroupHomewardChangeSpeed()
						runtime.flushDueSpawnGroupChaseSteps()
						runtime.flushPendingSpawnGroupChaseChangeSpeed()
						runtime.flushProximitySpawnGroupAggroAcquisition()
						bootstrapFrames, err := worldentry.BuildBootstrapFramesWithTemplates(updatedLive, runtime.itemTemplates)
						if err != nil {
							return warp.Result{}, false
						}
						transferPreview, originFrames, ok := sharedWorld.TransferWithOriginFrames(sharedWorldID, updatedLive)
						if !ok {
							return warp.Result{}, false
						}
						transferResult = transferPreview
						transferFrames = append(append([][]byte(nil), bootstrapFrames...), originFrames...)
					} else {
						transferPreview, ok := sharedWorld.Transfer(sharedWorldID, updatedLive)
						if !ok {
							return warp.Result{}, false
						}
						transferResult = transferPreview
					}
					sessionTicket.Characters = updatedCharacters
					selectedPlayer.SetPersistedSnapshot(updatedPersisted)
					selectedPlayer.SetLivePosition(updatedLive.MapIndex, updatedLive.X, updatedLive.Y)
					return warp.Result{Applied: true, Updated: selectedPlayer.LiveCharacter()}, true
				},
			})
			// Snapshot engagements before Transfer: sharedWorld.transfer clears
			// engaged_by before clearActiveCombatTarget runs, so homeward sync
			// would otherwise miss within_radius actors released by relocate.
			engagedBeforeTransfer := make([]uint64, 0)
			if sharedWorld != nil && sharedWorldID != 0 {
				sharedWorld.mu.Lock()
				for entityID, engagedBy := range sharedWorld.staticActorCombatEngagedBy {
					if engagedBy == sharedWorldID {
						engagedBeforeTransfer = append(engagedBeforeTransfer, entityID)
					}
				}
				sharedWorld.mu.Unlock()
			}
			applied, ok := transferFlow.Apply(selected, warp.Target{MapIndex: mapIndex, X: x, Y: y})
			if !ok {
				return RelocationPreview{}, nil, false
			}
			if rebootstrap && len(applied.SelfFrames) > 0 {
				// GC::WARP closes the self transfer reply. The relocated character
				// burst and its visibility deltas keep the positions they already had;
				// this one self-only frame follows them. Busy-window closes still sit
				// in front of the whole reply.
				transferFrames = append(transferFrames, applied.SelfFrames...)
			}
			transferFrames = prependTransferBusyCloseFrames(transferFrames, transferExchangeCloseFrames, rebootstrap)
			clearActiveCombatTarget()
			for _, entityID := range engagedBeforeTransfer {
				runtime.clearSpawnGroupChaseStep(entityID)
				runtime.syncSpawnGroupHomewardStepScheduleForEntity(entityID)
				_ = runtime.persistSpawnGroupCombatState(entityID)
			}
			runtime.pruneSpawnGroupChaseStepSchedules()
			runtime.pruneSpawnGroupHomewardStepSchedules()
			return transferResult, transferFrames, true
		}
		applySelectedCharacterPosition := func(selectedPlayer *player.Runtime, x int32, y int32, persist bool) (loginticket.Character, bool) {
			if selectedPlayer == nil {
				return loginticket.Character{}, false
			}
			if !persist {
				selected := selectedPlayer.LiveCharacter()
				if selected.ID == 0 {
					return loginticket.Character{}, false
				}
				selectedPlayer.SetLivePosition(selected.MapIndex, x, y)
				return selectedPlayer.LiveCharacter(), true
			}
			updatedPersisted := selectedPlayer.PersistedSnapshot()
			updatedLive := selectedPlayer.LiveCharacter()
			if updatedPersisted.ID == 0 || updatedLive.ID == 0 {
				return loginticket.Character{}, false
			}
			updatedPersisted.X = x
			updatedPersisted.Y = y
			updatedLive.X = x
			updatedLive.Y = y
			updatedCharacters, ok := selectedCharacterSnapshotUpdate(sessionTicket.Characters, selectedPlayer.SessionLink().CharacterIndex, updatedPersisted)
			if !ok || !saveAccountSnapshot(accounts, sessionTicket.Login, sessionTicket.Empire, updatedCharacters) {
				return loginticket.Character{}, false
			}
			sessionTicket.Characters = updatedCharacters
			selectedPlayer.SetPersistedSnapshot(updatedPersisted)
			selectedPlayer.SetLivePosition(updatedLive.MapIndex, x, y)
			return selectedPlayer.LiveCharacter(), true
		}
		itemMutationPersisted := false
		commitSelectedNonPointItemMutationFrames := func(selectedPlayer *player.Runtime, previousSelected loginticket.Character, frames [][]byte, stablePeerFrames [][]byte) ([][]byte, bool) {
			itemMutationPersisted = false
			if selectedPlayer == nil {
				return nil, false
			}
			persistedSelected := selectedPlayer.PersistedSnapshot()
			updatedSelected := selectedPlayer.LiveCharacter()
			if persistedSelected.ID == 0 || updatedSelected.ID == 0 {
				selectedPlayer.ApplyPersistedSnapshot(previousSelected)
				refreshLiveCharacterRegistration()
				return nil, false
			}
			if !ownsLiveSharedWorldSession() {
				selectedPlayer.ApplyPersistedSnapshot(previousSelected)
				refreshLiveCharacterRegistration()
				return frames, true
			}
			persistedSelected.Gold = updatedSelected.Gold
			persistedSelected.Inventory = updatedSelected.Inventory
			persistedSelected.Equipment = updatedSelected.Equipment
			persistedSelected.Quickslots = updatedSelected.Quickslots
			updatedCharacters, ok := selectedCharacterSnapshotUpdate(sessionTicket.Characters, selectedPlayer.SessionLink().CharacterIndex, persistedSelected)
			if !ok {
				selectedPlayer.ApplyPersistedSnapshot(previousSelected)
				refreshLiveCharacterRegistration()
				return nil, false
			}
			if !saveAccountSnapshot(accounts, sessionTicket.Login, sessionTicket.Empire, updatedCharacters) {
				selectedPlayer.ApplyPersistedSnapshot(previousSelected)
				refreshLiveCharacterRegistration()
				return nil, false
			}
			sessionTicket.Characters = updatedCharacters
			selectedPlayer.SetPersistedSnapshot(persistedSelected)
			refreshLiveCharacterRegistration()
			if ownsLiveSharedWorldSession() {
				sharedWorld.UpdateCharacterWithVisibilityTransition(sharedWorldID, previousSelected, updatedSelected, stablePeerFrames)
			}
			itemMutationPersisted = true
			return frames, true
		}
		commitSelectedPointBearingItemMutationFrames := func(selectedPlayer *player.Runtime, previousSelected loginticket.Character, frames [][]byte, stablePeerFrames [][]byte) ([][]byte, bool) {
			if selectedPlayer == nil {
				return nil, false
			}
			persistedSelected := selectedPlayer.PersistedSnapshot()
			updatedSelected := selectedPlayer.LiveCharacter()
			if persistedSelected.ID == 0 || updatedSelected.ID == 0 || previousSelected.ID == 0 {
				selectedPlayer.ApplyPersistedSnapshot(previousSelected)
				refreshLiveCharacterRegistration()
				return nil, false
			}
			if !ownsLiveSharedWorldSession() {
				selectedPlayer.ApplyPersistedSnapshot(previousSelected)
				refreshLiveCharacterRegistration()
				return frames, true
			}
			persistedSelected.Gold = updatedSelected.Gold
			persistedSelected.Inventory = updatedSelected.Inventory
			persistedSelected.Equipment = updatedSelected.Equipment
			persistedSelected.Quickslots = updatedSelected.Quickslots
			for pointIndex := range persistedSelected.Points {
				pointDelta := int64(updatedSelected.Points[pointIndex]) - int64(previousSelected.Points[pointIndex])
				pointValue := int64(persistedSelected.Points[pointIndex]) + pointDelta
				if pointValue < math.MinInt32 || pointValue > math.MaxInt32 {
					selectedPlayer.ApplyPersistedSnapshot(previousSelected)
					refreshLiveCharacterRegistration()
					return nil, false
				}
				persistedSelected.Points[pointIndex] = int32(pointValue)
			}
			updatedCharacters, ok := selectedCharacterSnapshotUpdate(sessionTicket.Characters, selectedPlayer.SessionLink().CharacterIndex, persistedSelected)
			if !ok {
				selectedPlayer.ApplyPersistedSnapshot(previousSelected)
				refreshLiveCharacterRegistration()
				return nil, false
			}
			if !saveAccountSnapshot(accounts, sessionTicket.Login, sessionTicket.Empire, updatedCharacters) {
				selectedPlayer.ApplyPersistedSnapshot(previousSelected)
				refreshLiveCharacterRegistration()
				return nil, false
			}
			sessionTicket.Characters = updatedCharacters
			selectedPlayer.SetPersistedSnapshot(persistedSelected)
			refreshLiveCharacterRegistration()
			if ownsLiveSharedWorldSession() {
				sharedWorld.UpdateCharacterWithVisibilityTransition(sharedWorldID, previousSelected, updatedSelected, stablePeerFrames)
			}
			return frames, true
		}
		executeOccupiedEquipReplace := func(selectedPlayer *player.Runtime, previousSelected loginticket.Character, fromSlot inventory.SlotIndex, equipSlot inventory.EquipmentSlot, newTemplate itemcatalog.Template, requiresTemplate bool) ([][]byte, bool) {
			if selectedPlayer == nil {
				return nil, false
			}
			if !selectedPlayer.CanReplaceOccupiedEquipItem(fromSlot, equipSlot) {
				frames := [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: itemEquipOccupiedWearSlotInfoMessage})}
				return prependExchangeCloseFrame(frames), true
			}
			previousTemplate, hasPreviousTemplate, previousOK := runtime.resolveRuntimeUnequipTemplate(selectedPlayer, equipSlot)
			if !previousOK {
				return nil, false
			}
			if hasPreviousTemplate && previousTemplate.Irremovable {
				frames := [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: itemUnequipRejectText(previousTemplate)})}
				return prependExchangeCloseFrame(frames), true
			}
			var replaceResult player.EquipReplaceResult
			var ok bool
			if requiresTemplate {
				if !hasPreviousTemplate {
					return nil, false
				}
				replaceResult, ok = selectedPlayer.ReplaceOccupiedEquipItemWithTemplates(fromSlot, equipSlot, newTemplate, previousTemplate)
			} else if hasPreviousTemplate && (previousTemplate.EquipEffect != nil || previousTemplate.Irremovable) {
				return nil, false
			} else {
				replaceResult, ok = selectedPlayer.ReplaceOccupiedEquipItem(fromSlot, equipSlot)
			}
			if !ok {
				return nil, false
			}
			frames, err := equipReplaceResultFrames(selectedPlayer.LiveCharacter(), replaceResult, runtime.itemTemplates)
			if err != nil {
				selectedPlayer.ApplyPersistedSnapshot(previousSelected)
				refreshLiveCharacterRegistration()
				return nil, false
			}
			stablePeerFrames := projectedAppearanceStablePeerFrames(selectedPlayer.LiveCharacter(), equipSlot, runtime.itemTemplates)
			frames, ok = commitSelectedPointBearingItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
			if !ok {
				return nil, false
			}
			frames = prependExchangeCloseFrame(frames)
			if ownsLiveSharedWorldSession() {
				sharedWorld.EnqueueToVisibleSessions(sharedWorldID, selectedPlayer.LiveCharacter(), stablePeerFrames)
			}
			return frames, true
		}
		commitSelectedDeathFloorPersistenceFrames := func(selectedPlayer *player.Runtime, previousSelected loginticket.Character, frames [][]byte, stablePeerFrames [][]byte) ([][]byte, bool) {
			if selectedPlayer == nil {
				return nil, false
			}
			persistedSelected := selectedPlayer.PersistedSnapshot()
			updatedSelected := selectedPlayer.LiveCharacter()
			if persistedSelected.ID == 0 || updatedSelected.ID == 0 || previousSelected.ID == 0 {
				selectedPlayer.ApplyPersistedSnapshot(previousSelected)
				refreshLiveCharacterRegistration()
				return nil, false
			}
			if !ownsLiveSharedWorldSession() {
				if updatedSelected.Points[bootstrapPlayerPointValueIndex] > 0 {
					refreshLiveCharacterRegistration()
					return frames, true
				}
				selectedPlayer.ApplyPersistedSnapshot(previousSelected)
				refreshLiveCharacterRegistration()
				return frames, true
			}
			persistedSelected.Points[bootstrapPlayerPointValueIndex] = updatedSelected.Points[bootstrapPlayerPointValueIndex]
			updatedCharacters, ok := selectedCharacterSnapshotUpdate(sessionTicket.Characters, selectedPlayer.SessionLink().CharacterIndex, persistedSelected)
			if ok && saveAccountSnapshot(accounts, sessionTicket.Login, sessionTicket.Empire, updatedCharacters) {
				sessionTicket.Characters = updatedCharacters
				selectedPlayer.SetPersistedSnapshot(persistedSelected)
			}
			// Live retaliation/death frames already advanced; keep them even if account persistence fails.
			refreshLiveCharacterRegistration()
			sharedWorld.UpdateCharacterWithVisibilityTransition(sharedWorldID, previousSelected, updatedSelected, stablePeerFrames)
			return frames, true
		}
		commitSelectedNonPointItemMutation := func(selectedPlayer *player.Runtime, previousSelected loginticket.Character, frames [][]byte) gameflow.ChatResult {
			frames, ok := commitSelectedNonPointItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
			if !ok {
				return gameflow.ChatResult{Accepted: false}
			}
			return gameflow.ChatResult{Accepted: true, Frames: frames}
		}
		flushPendingPracticeMobServerOriginRetaliation = func(pending *pendingServerFrames) {
			if !pendingPracticeMobServerOriginRetaliation {
				return
			}
			now := sessionNow()
			if now.Before(pendingPracticeMobServerOriginRetaliationAt) {
				return
			}
			targetVID := pendingPracticeMobServerOriginRetaliationTargetVID
			snapshotVersion := pendingPracticeMobServerOriginRetaliationSnapshotVersion
			clearPendingPracticeMobServerOriginRetaliation()
			if !ownsLiveSharedWorldSession() {
				issuedPracticeMobServerOriginRetaliationSnapshotVersion = 0
				return
			}
			selectedPlayer, ok := currentSelectedPlayer()
			if !ok {
				issuedPracticeMobServerOriginRetaliationSnapshotVersion = 0
				return
			}
			previousSelected := selectedPlayer.LiveCharacter()
			if previousSelected.ID == 0 {
				issuedPracticeMobServerOriginRetaliationSnapshotVersion = 0
				return
			}
			resolution := runtime.resolveStaticActorCombatTarget(sharedWorldID, targetVID)
			if !resolution.Accepted || resolution.SnapshotVersion == 0 || resolution.SnapshotVersion != snapshotVersion {
				issuedPracticeMobServerOriginRetaliationSnapshotVersion = 0
				return
			}
			if !sharedWorld.StaticActorCombatEngagedBySubject(resolution.Actor.EntityID, sharedWorldID) {
				issuedPracticeMobServerOriginRetaliationSnapshotVersion = 0
				return
			}
			retaliation, ok, clearTarget := contentPracticeMobRetaliationPointChange(runtime, selectedPlayer, resolution.Actor, false)
			if !ok {
				issuedPracticeMobServerOriginRetaliationSnapshotVersion = 0
				return
			}
			frames := [][]byte{encodePlayerPointChangeFrame(previousSelected.VID, retaliation)}
			ownerRetaliationDamageInfo := encodePracticeMobOwnerRetaliationDamageInfoFrame(previousSelected.VID, retaliation)
			var stablePeerFrames [][]byte
			if clearTarget {
				clearActiveCombatTarget()
				sharedWorld.ClearStaticActorCombatEngagement(resolution.Actor.EntityID, sharedWorldID)
				runtime.clearSpawnGroupChaseStep(resolution.Actor.EntityID)
				deadRaw := worldproto.EncodeDead(worldproto.DeadPacket{VID: previousSelected.VID})
				frames = append(frames, deadRaw)
				frames = append(frames, combatproto.EncodeServerClearTarget())
				frames = append(frames, ownerRetaliationDamageInfo)
				stablePeerFrames = [][]byte{deadRaw, ownerRetaliationDamageInfo}
			} else {
				frames = append(frames, ownerRetaliationDamageInfo)
			}
			frames, ok = commitSelectedDeathFloorPersistenceFrames(selectedPlayer, previousSelected, frames, stablePeerFrames)
			if !ok {
				issuedPracticeMobServerOriginRetaliationSnapshotVersion = 0
				return
			}
			frames = appendPostFloorContextCloseFrames(frames, clearTarget)
			if pending == nil {
				issuedPracticeMobServerOriginRetaliationSnapshotVersion = 0
				return
			}
			pending.Enqueue(frames)
			if !clearTarget && len(ownerRetaliationDamageInfo) != 0 && ownsLiveSharedWorldSession() {
				sharedWorld.EnqueueToVisibleSessions(sharedWorldID, selectedPlayer.LiveCharacter(), [][]byte{ownerRetaliationDamageInfo})
			}
			issuedPracticeMobServerOriginRetaliationSnapshotVersion = 0
			if !clearTarget {
				scheduleFirstPracticeMobServerOriginRetaliation(targetVID, snapshotVersion)
			}
		}
		activeMerchantBuyContextStillValid := func(packetShopFrames bool) (bool, [][]byte) {
			if !ownsLiveSharedWorldSession() || runtime == nil {
				return true, nil
			}
			resolution := runtime.resolveStaticActorInteraction(sharedWorldID, activeMerchantBuy.TargetVID)
			if !resolution.Accepted || resolution.Definition.Kind != interactionstore.KindShopPreview || !reflect.DeepEqual(activeMerchantBuy.Definition, resolution.Definition) {
				clearActiveMerchantBuy()
				if packetShopFrames {
					return false, [][]byte{shopproto.EncodeServerEnd()}
				}
				return false, nil
			}
			return true, nil
		}
		activeMerchantTransactionsSupported := func() bool {
			return len(activeMerchantBuy.Definition.Tabs) == 0
		}
		executeActiveMerchantBuy := func(selectedPlayer *player.Runtime, catalogSlot uint16, packetShopFrames bool) ([][]byte, bool) {
			if selectedPlayer == nil || selectedPlayerAtBootstrapHPFloor(selectedPlayer) || !hasActiveMerchantBuy || activeMerchantBuy.Definition.Kind != interactionstore.KindShopPreview || activeMerchantBuy.TargetVID == 0 || !activeMerchantTransactionsSupported() {
				return nil, false
			}
			if ok, frames := activeMerchantBuyContextStillValid(packetShopFrames); !ok {
				if len(frames) != 0 {
					return frames, true
				}
				return nil, false
			}
			entry, ok := merchantCatalogEntryBySlot(activeMerchantBuy.Definition, catalogSlot)
			if !ok {
				frames, ok := merchantBuyFailureFrames(player.MerchantBuyFailureInvalid, packetShopFrames)
				if !ok {
					return nil, false
				}
				return frames, true
			}
			var stockKey merchantStockKey
			if entry.Stock != nil {
				if !ownsLiveSharedWorldSession() {
					return nil, false
				}
				runtime.merchantStockMu.Lock()
				defer runtime.merchantStockMu.Unlock()
				stockKey = merchantStockKey{ref: activeMerchantBuy.Definition.Ref, slot: catalogSlot}
				if runtime.merchantStock == nil {
					runtime.merchantStock = make(map[merchantStockKey]merchantStockState)
				}
				state, exists := runtime.merchantStock[stockKey]
				if !exists {
					state.remaining = *entry.Stock
				}
				if state.remaining == 0 && !state.deadline.IsZero() && !runtime.now().Before(state.deadline) {
					state.remaining = *entry.Stock
					state.deadline = time.Time{}
				}
				runtime.merchantStock[stockKey] = state
				if state.remaining == 0 {
					return nil, false
				}
			}
			template, ok := runtime.itemTemplates[entry.ItemVnum]
			if !ok {
				return nil, false
			}
			if failure := selectedPlayer.ValidateMerchantBuy(template, entry.Count, entry.Price); failure != "" {
				frames, ok := merchantBuyFailureFrames(failure, packetShopFrames)
				if !ok {
					return nil, false
				}
				if failure == player.MerchantBuyFailureInvalid {
					if message, ok := runtimeTemplateBuyRejectText(template, selectedPlayer); ok {
						frames = append(frames, chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: message}))
					}
				}
				return frames, true
			}
			previousSelected := selectedPlayer.LiveCharacter()
			buyResult, ok := selectedPlayer.BuyMerchantItem(template, entry.Count, entry.Price)
			if !ok {
				return nil, false
			}
			frames, err := merchantBuyResultFrames(buyResult, runtime.itemTemplates)
			if err != nil {
				selectedPlayer.ApplyPersistedSnapshot(previousSelected)
				refreshLiveCharacterRegistration()
				return nil, false
			}
			if !ownsLiveSharedWorldSession() {
				if entry.Stock != nil {
					selectedPlayer.ApplyPersistedSnapshot(previousSelected)
					return nil, false
				}
				return frames, true
			}
			frames, ok = commitSelectedNonPointItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
			if !ok {
				return nil, false
			}
			if entry.Stock != nil {
				if !itemMutationPersisted {
					return nil, false
				}
				state := runtime.merchantStock[stockKey]
				state.remaining--
				if state.remaining == 0 && entry.RestockDelaySeconds != nil {
					state.deadline = runtime.now().Add(time.Duration(*entry.RestockDelaySeconds) * time.Second)
				}
				runtime.merchantStock[stockKey] = state
			}
			frames = prependExchangeCloseFrame(frames)
			return frames, true
		}
		executeActiveMerchantSell := func(selectedPlayer *player.Runtime, slot inventory.SlotIndex, count uint16, explicitCount bool, packetShopFrames bool) ([][]byte, bool) {
			if selectedPlayer == nil || selectedPlayerAtBootstrapHPFloor(selectedPlayer) || !hasActiveMerchantBuy || activeMerchantBuy.Definition.Kind != interactionstore.KindShopPreview || activeMerchantBuy.TargetVID == 0 {
				return nil, false
			}
			if exchangeDisplaysCarriedSlot(slot) {
				return nil, false
			}
			if ok, frames := activeMerchantBuyContextStillValid(packetShopFrames); !ok {
				if len(frames) != 0 {
					return frames, true
				}
				return nil, false
			}
			if explicitCount && count == 0 {
				frames, ok := merchantBuyFailureFrames(player.MerchantBuyFailureInvalid, packetShopFrames)
				if !ok {
					return nil, false
				}
				return frames, true
			}
			soldCount, ok := selectedPlayer.MerchantSellCount(slot, count)
			if !ok {
				frames, ok := merchantBuyFailureFrames(player.MerchantBuyFailureInvalid, packetShopFrames)
				if !ok {
					return nil, false
				}
				return frames, true
			}
			template, ok := merchantSellTemplateForSlot(runtime.itemTemplates, selectedPlayer, slot)
			if !ok || template.AntiGet || template.AntiDrop || template.AntiGive || template.AntiStack {
				frames, ok := merchantBuyFailureFrames(player.MerchantBuyFailureInvalid, packetShopFrames)
				if !ok {
					return nil, false
				}
				if message, ok := runtimeTemplateSellRejectText(template, selectedPlayer); ok {
					frames = append(frames, chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: message}))
				}
				return frames, true
			}
			if !selectedPlayer.CanUseTemplate(template) || template.AntiSell {
				frames, ok := merchantBuyFailureFrames(player.MerchantBuyFailureInvalid, packetShopFrames)
				if !ok {
					return nil, false
				}
				if message, ok := runtimeTemplateSellRejectText(template, selectedPlayer); ok {
					frames = append(frames, chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: message}))
				}
				return frames, true
			}
			credit, ok := player.MerchantSellCredit(template, soldCount)
			if !ok {
				frames, ok := merchantBuyFailureFrames(player.MerchantBuyFailureInvalid, packetShopFrames)
				if !ok {
					return nil, false
				}
				return frames, true
			}
			previousSelected := selectedPlayer.LiveCharacter()
			sellResult, ok := selectedPlayer.SellMerchantItemForCredit(slot, count, credit)
			if !ok {
				frames, ok := merchantBuyFailureFrames(player.MerchantBuyFailureInvalid, packetShopFrames)
				if !ok {
					return nil, false
				}
				return frames, true
			}
			frames, err := merchantSellResultFrames(selectedPlayer.LiveCharacter(), sellResult, runtime.itemTemplates)
			if err != nil {
				selectedPlayer.ApplyPersistedSnapshot(previousSelected)
				refreshLiveCharacterRegistration()
				return nil, false
			}
			if sellResult.ItemRemoved {
				quickslotFrames, ok := itemRemovalQuickslotSyncFrames(selectedPlayer, sellResult.Slot)
				if !ok {
					selectedPlayer.ApplyPersistedSnapshot(previousSelected)
					refreshLiveCharacterRegistration()
					return nil, false
				}
				if len(quickslotFrames) > 0 {
					frames = append(frames[:1], append(quickslotFrames, frames[1:]...)...)
				}
			}
			if !ownsLiveSharedWorldSession() {
				return frames, true
			}
			frames, ok = commitSelectedNonPointItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
			if !ok {
				return nil, false
			}
			frames = prependExchangeCloseFrame(frames)
			return frames, true
		}
		executeActiveGuestMyShopBuy := func(selectedPlayer *player.Runtime, displayPos uint8) ([][]byte, bool) {
			if selectedPlayer == nil || selectedPlayerAtBootstrapHPFloor(selectedPlayer) || !ownsLiveSharedWorldSession() || sharedWorld == nil || sharedWorldID == 0 {
				return nil, false
			}
			refreshGuestMyShopBrowseFlag()
			if activeGuestMyShopHostVID == 0 || hasActiveMerchantBuy {
				return nil, false
			}
			plan, failure := sharedWorld.ResolveMyShopGuestBuy(sharedWorldID, activeGuestMyShopHostVID, displayPos)
			switch failure {
			case myShopGuestBuyFailureNone:
			case myShopGuestBuyFailureTooFar:
				return [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
					Type:    chatproto.ChatTypeInfo,
					VID:     0,
					Empire:  0,
					Message: myShopGuestBuyTooFarInfoMessage,
				})}, true
			case myShopGuestBuyFailureInvalidPos:
				return [][]byte{shopproto.EncodeServerInvalidPos()}, true
			case myShopGuestBuyFailureSoldOut:
				return [][]byte{shopproto.EncodeServerSoldOut()}, true
			case myShopGuestBuyFailureInsufficientGold:
				return [][]byte{shopproto.EncodeServerNotEnoughMoney()}, true
			case myShopGuestBuyFailureInventoryFull:
				return [][]byte{shopproto.EncodeServerInventoryFull()}, true
			default:
				return nil, false
			}
			frames, ok := applyMyShopGuestBuy(runtime, accounts, sharedWorld, selectedPlayer, &sessionTicket, sharedWorldID, plan)
			if !ok {
				return nil, false
			}
			return frames, true
		}
		executeSelectedItemUse := func(position itemproto.Position, emitUseEcho bool) gameflow.ItemUseResult {
			selectedPlayer, ok := currentSelectedPlayer()
			if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
				return gameflow.ItemUseResult{Accepted: false}
			}
			if position.WindowType != itemproto.WindowInventory {
				return gameflow.ItemUseResult{Accepted: false}
			}
			if position.Cell >= itemproto.InventoryMaxCell && !player.IsOwnedWornItemUseCell(inventory.SlotIndex(position.Cell)) {
				return gameflow.ItemUseResult{Accepted: false}
			}
			slot := inventory.SlotIndex(position.Cell)
			if !player.IsOwnedWornItemUseCell(slot) {
				if result, handled := tryExecuteMyShopBagUse(slot); handled {
					return result
				}
				if hasActiveMyShopOpen {
					return gameflow.ItemUseResult{Accepted: false}
				}
				if exchangeDisplaysCarriedSlot(slot) {
					return gameflow.ItemUseResult{Accepted: false}
				}
			} else if hasActiveMyShopOpen {
				return gameflow.ItemUseResult{Accepted: false}
			}
			previousSelected := selectedPlayer.LiveCharacter()
			template, ok := runtime.resolveRuntimeUseTemplate(selectedPlayer, slot)
			if !ok {
				return gameflow.ItemUseResult{Accepted: false}
			}
			useResult, ok := selectedPlayer.UseItem(slot, template)
			if !ok {
				if message, ok := selectedPlayer.UseItemRejectText(slot, template); ok {
					frames := [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: message})}
					frames = prependMerchantCloseFrame(prependExchangeCloseFrame(frames))
					return gameflow.ItemUseResult{Accepted: true, Frames: frames}
				}
				return gameflow.ItemUseResult{Accepted: false}
			}
			frames, err := itemUseResultFrames(selectedPlayer.LiveCharacter(), useResult, runtime.itemTemplates, emitUseEcho)
			if err != nil {
				selectedPlayer.ApplyPersistedSnapshot(previousSelected)
				refreshLiveCharacterRegistration()
				return gameflow.ItemUseResult{Accepted: false}
			}
			if useResult.ItemRemoved && !player.IsOwnedWornItemUseCell(useResult.Slot) {
				quickslotFrames, ok := itemRemovalQuickslotSyncFrames(selectedPlayer, useResult.Slot)
				if !ok {
					selectedPlayer.ApplyPersistedSnapshot(previousSelected)
					refreshLiveCharacterRegistration()
					return gameflow.ItemUseResult{Accepted: false}
				}
				if len(quickslotFrames) > 0 {
					insertAt := 2
					if emitUseEcho {
						insertAt = 3
					}
					frames = append(frames[:insertAt], append(quickslotFrames, frames[insertAt:]...)...)
				}
			}
			if !ownsLiveSharedWorldSession() {
				return gameflow.ItemUseResult{Accepted: true, Frames: frames}
			}
			// The effect is the penultimate self frame, after any quickslot sync.
			// Reuse those exact bytes only after the authoritative commit succeeds.
			var peerEffect []byte
			if emitUseEcho && !player.IsOwnedWornItemUseCell(slot) && useResult.SpecialEffectType != 0 {
				peerEffect = frames[len(frames)-2]
			}
			var peerAppearance [][]byte
			if emitUseEcho && slot == player.WeaponItemUseWireCell && useResult.ItemRemoved {
				peerAppearance = projectedAppearanceStablePeerFrames(selectedPlayer.LiveCharacter(), inventory.EquipmentSlotWeapon, runtime.itemTemplates)
			}
			frames, ok = commitSelectedPointBearingItemMutationFrames(selectedPlayer, previousSelected, frames, peerAppearance)
			if !ok {
				return gameflow.ItemUseResult{Accepted: false}
			}
			if len(peerAppearance) != 0 && runtime.testAfterItemUseCommit != nil {
				runtime.testAfterItemUseCommit()
			}
			if len(peerEffect) != 0 {
				sharedWorld.EnqueueLiveOriginToVisibleSessions(sharedWorldID, selectedPlayer.LiveCharacter(), [][]byte{peerEffect})
			}
			frames = prependExchangeCloseFrame(frames)
			return gameflow.ItemUseResult{Accepted: true, Frames: frames}
		}
		executeSelectedItemUseToItem := func(source itemproto.Position, target itemproto.Position) gameflow.ItemUseToItemResult {
			if source.WindowType != itemproto.WindowInventory || target.WindowType != itemproto.WindowInventory {
				return gameflow.ItemUseToItemResult{Accepted: false}
			}
			if inventory.SlotIndex(source.Cell) >= inventory.CarriedInventorySlotCount || inventory.SlotIndex(target.Cell) >= inventory.CarriedInventorySlotCount {
				return gameflow.ItemUseToItemResult{Accepted: false}
			}
			selectedPlayer, ok := currentSelectedPlayer()
			if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
				return gameflow.ItemUseToItemResult{Accepted: false}
			}
			if hasActiveMyShopOpen {
				return gameflow.ItemUseToItemResult{Accepted: false}
			}
			sourceSlot := inventory.SlotIndex(source.Cell)
			targetSlot := inventory.SlotIndex(target.Cell)
			if exchangeDisplaysCarriedSlot(sourceSlot) || exchangeDisplaysCarriedSlot(targetSlot) {
				return gameflow.ItemUseToItemResult{Accepted: false}
			}
			previousSelected := selectedPlayer.LiveCharacter()
			template, ok := runtime.resolveRuntimeItemTemplate(selectedPlayer, sourceSlot)
			if !ok || !template.Stackable || template.MaxCount == 0 {
				return gameflow.ItemUseToItemResult{Accepted: false}
			}
			moveResult, ok := selectedPlayer.UseItemOnItem(sourceSlot, targetSlot, template)
			if !ok {
				return gameflow.ItemUseToItemResult{Accepted: false}
			}
			if !moveResult.Changed {
				return gameflow.ItemUseToItemResult{Accepted: true}
			}
			frames, err := inventoryMoveResultFrames(moveResult, runtime.itemTemplates)
			if err != nil {
				selectedPlayer.ApplyPersistedSnapshot(previousSelected)
				refreshLiveCharacterRegistration()
				return gameflow.ItemUseToItemResult{Accepted: false}
			}
			if quickslotFrames, ok := itemUseToItemQuickslotSyncFrames(selectedPlayer, moveResult); !ok {
				selectedPlayer.ApplyPersistedSnapshot(previousSelected)
				refreshLiveCharacterRegistration()
				return gameflow.ItemUseToItemResult{Accepted: false}
			} else {
				frames = append(frames, quickslotFrames...)
			}
			frames, ok = commitSelectedNonPointItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
			if !ok {
				return gameflow.ItemUseToItemResult{Accepted: false}
			}
			frames = prependExchangeCloseFrame(frames)
			return gameflow.ItemUseToItemResult{Accepted: true, Frames: frames}
		}
		executeSelectedGoldDrop := func(amount uint32) ([][]byte, bool) {
			if amount == 0 {
				return nil, false
			}
			selectedPlayer, ok := currentSelectedPlayer()
			if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
				return nil, false
			}
			if hasActiveMyShopOpen {
				return nil, false
			}
			previousSelected := selectedPlayer.LiveCharacter()
			if previousSelected.ID == 0 || uint64(amount) > selectedPlayer.LiveGold() || selectedPlayer.LiveGold() > uint64(math.MaxInt32) {
				return nil, false
			}
			groundVID := bootstrapGroundItemVID(previousSelected, inventory.SlotIndex(amount%uint32(inventory.CarriedInventorySlotCount)))
			if groundVID == 0 {
				return nil, false
			}
			pickupRange := templatePickupRange(runtime, 1)
			if ownsLiveSharedWorldSession() && !sharedWorld.CanRegisterGroundGoldWithPickupRange(sharedWorldID, sessionTicket.Login, previousSelected, groundVID, amount, pickupRange) {
				return nil, false
			}
			selectedPlayer.SetLiveGold(selectedPlayer.LiveGold() - uint64(amount))
			updatedSelected := selectedPlayer.LiveCharacter()
			if updatedSelected.Gold > uint64(math.MaxInt32) {
				selectedPlayer.ApplyPersistedSnapshot(previousSelected)
				refreshLiveCharacterRegistration()
				return nil, false
			}
			frames := [][]byte{
				worldproto.EncodePlayerPointChange(worldproto.PlayerPointChangePacket{VID: previousSelected.VID, Type: bootstrapGoldPointType, Amount: -int32(amount), Value: int32(updatedSelected.Gold)}),
				itemproto.EncodeGroundAdd(itemproto.GroundAddPacket{VID: groundVID, Vnum: 1, Count: amount, X: previousSelected.X, Y: previousSelected.Y, Z: previousSelected.Z}),
				itemproto.EncodeOwnership(itemproto.OwnershipPacket{VID: groundVID, OwnerName: previousSelected.Name}),
			}
			frames, ok = commitSelectedNonPointItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
			if !ok {
				return nil, false
			}
			if ownsLiveSharedWorldSession() {
				sharedWorld.RegisterGroundGoldWithPickupRange(sharedWorldID, sessionTicket.Login, previousSelected, groundVID, amount, pickupRange)
			}
			return frames, true
		}
		executeSelectedItemDrop := func(cell uint16, count uint16) ([][]byte, bool) {
			slot := inventory.SlotIndex(cell)
			if slot >= inventory.CarriedInventorySlotCount {
				return nil, false
			}
			selectedPlayer, ok := currentSelectedPlayer()
			if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
				return nil, false
			}
			if hasActiveMyShopOpen {
				return nil, false
			}
			if exchangeDisplaysCarriedSlot(slot) {
				return nil, false
			}
			previousSelected := selectedPlayer.LiveCharacter()
			dropTemplate, hasDropTemplate := itemDropTemplateForSlot(runtime.itemTemplates, previousSelected, slot)
			if runtime.itemTemplatesAuthored && !hasDropTemplate {
				return nil, false
			}
			if hasDropTemplate {
				if message, ok := runtimeTemplateDropRejectText(dropTemplate, selectedPlayer); ok {
					frames := [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: message})}
					frames = prependExchangeCloseFrame(frames)
					return frames, true
				}
				if !selectedPlayer.CanUseTemplate(dropTemplate) {
					return nil, false
				}
			}
			for _, item := range selectedPlayer.LiveInventory() {
				if item.Slot == slot && !item.Equipped {
					if count == 0 || count > item.Count {
						count = item.Count
					}
					break
				}
			}
			var result inventory.MoveResult
			if hasDropTemplate {
				result, ok = selectedPlayer.DropInventoryItemWithTemplate(slot, count, dropTemplate)
			} else {
				result, ok = selectedPlayer.DropInventoryItem(slot, count)
			}
			if !ok || !result.Changed {
				return nil, false
			}
			liveSharedWorld := ownsLiveSharedWorldSession()
			var droppedItem inventory.ItemInstance
			var groundVID uint32
			if liveSharedWorld {
				sourceItem, sourceOK := carriedInventoryItemForSlot(previousSelected, result.From)
				if !sourceOK {
					selectedPlayer.ApplyPersistedSnapshot(previousSelected)
					refreshLiveCharacterRegistration()
					return nil, false
				}
				if count < sourceItem.Count {
					nextID := nextCarriedSplitItemID(selectedPlayer)
					droppedItem, ok = partialDroppedGroundItem(sourceItem, nextID, count)
				} else {
					droppedItem, ok = droppedInventoryItem(previousSelected, result.From, count)
				}
				if !ok {
					selectedPlayer.ApplyPersistedSnapshot(previousSelected)
					refreshLiveCharacterRegistration()
					return nil, false
				}
				groundVID = bootstrapGroundItemVID(previousSelected, result.From)
				if groundVID == 0 || !sharedWorld.CanRegisterGroundItem(sharedWorldID, sessionTicket.Login, previousSelected, groundVID, droppedItem) {
					selectedPlayer.ApplyPersistedSnapshot(previousSelected)
					refreshLiveCharacterRegistration()
					return nil, false
				}
			}
			frames, err := itemDropInventoryResultFramesWithTemplates(result, runtime.itemTemplates)
			if err == nil && liveSharedWorld {
				frames, err = itemDropResultFramesWithTemplates(previousSelected, result, droppedItem, runtime.itemTemplates)
			}
			if err != nil {
				selectedPlayer.ApplyPersistedSnapshot(previousSelected)
				refreshLiveCharacterRegistration()
				return nil, false
			}
			if !result.FromOccupied {
				quickslotFrames, ok := itemRemovalQuickslotSyncFrames(selectedPlayer, slot)
				if !ok {
					selectedPlayer.ApplyPersistedSnapshot(previousSelected)
					refreshLiveCharacterRegistration()
					return nil, false
				}
				if len(quickslotFrames) != 0 {
					frames = append(frames[:1], append(quickslotFrames, frames[1:]...)...)
				}
			}
			frames, ok = commitSelectedNonPointItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
			if !ok {
				return nil, false
			}
			frames = prependExchangeCloseFrame(frames)
			if ownsLiveSharedWorldSession() {
				sharedWorld.RegisterGroundItemWithPickupRange(sharedWorldID, sessionTicket.Login, previousSelected, groundVID, droppedItem, templatePickupRange(runtime, droppedItem.Vnum))
			}
			return frames, true
		}
		executeSelectedItemPickup := func(vid uint32) ([][]byte, bool) {
			if vid == 0 {
				return nil, false
			}
			selectedPlayer, ok := currentSelectedPlayer()
			if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
				return nil, false
			}
			if hasActiveMyShopOpen {
				return nil, false
			}
			previousSelected := selectedPlayer.LiveCharacter()
			pickup, ok := sharedWorld.GroundItemPickupFor(sharedWorldID, previousSelected, vid)
			if !ok {
				return nil, false
			}
			if pickup.GoldAmount != 0 {
				if pickup.OwnerID != 0 && pickup.OwnerID != sharedWorldID {
					if message, ok := runtimeTemplateGoldPeerPickupRejectText(runtime, pickup.Item); ok {
						frames := [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: message})}
						frames = prependExchangeCloseFrame(frames)
						return frames, true
					}
				}
				if pickup.OwnerID != 0 && pickup.OwnerID != sharedWorldID && pickup.Owner.ID != 0 {
					ownerSelected := pickup.Owner
					if ownerSelected.Gold > uint64(math.MaxInt32)-uint64(pickup.GoldAmount) {
						return nil, false
					}
					ownerRuntime := player.NewRuntime(ownerSelected, player.SessionLink{Login: pickup.OwnerLogin})
					ownerRuntime.SetLiveGold(ownerRuntime.LiveGold() + uint64(pickup.GoldAmount))
					updatedOwner := ownerRuntime.LiveCharacter()
					if accounts == nil || pickup.OwnerLogin == "" {
						return nil, false
					}
					ownerAccount, err := accounts.Load(pickup.OwnerLogin)
					if err != nil {
						return nil, false
					}
					updatedCharacters, ok := selectedCharacterSnapshotByIDUpdate(ownerAccount.Characters, ownerSelected.ID, updatedOwner)
					if !ok || !saveAccountSnapshot(accounts, ownerAccount.Login, ownerAccount.Empire, updatedCharacters) {
						return nil, false
					}
					if !runtime.applyLiveCharacterPersistedSnapshot(ownerSelected.Name, updatedOwner) {
						return nil, false
					}
					sharedWorld.UpdateCharacterWithVisibilityTransition(pickup.OwnerID, ownerSelected, updatedOwner, nil)
					collectorGetFrame, err := encodeBootstrapItemGetFrameWithPartyArg(pickup.Item, itemproto.GetArgDeliveredToPartyMember, pickup.OwnerName)
					if err != nil {
						return nil, false
					}
					ownerGetFrame, err := encodeBootstrapItemGetFrameWithPartyArg(pickup.Item, itemproto.GetArgFromPartyMember, previousSelected.Name)
					if err != nil {
						return nil, false
					}
					collectorFrames := prependExchangeCloseFrame([][]byte{itemproto.EncodeGroundDel(itemproto.GroundDelPacket{VID: vid}), collectorGetFrame})
					if !sharedWorld.RemoveGroundItem(sharedWorldID, previousSelected, vid) {
						return nil, false
					}
					ownerFrames := [][]byte{
						worldproto.EncodePlayerPointChange(worldproto.PlayerPointChangePacket{VID: ownerSelected.VID, Type: bootstrapGoldPointType, Amount: int32(pickup.GoldAmount), Value: int32(updatedOwner.Gold)}),
						ownerGetFrame,
					}
					sharedWorld.EnqueueToEntity(pickup.OwnerID, ownerFrames)
					return collectorFrames, true
				}
				updatedGold, ok := selectedPlayer.AddLiveGold(uint64(pickup.GoldAmount))
				if !ok {
					return nil, false
				}
				getFrame, err := encodeBootstrapItemGetFrame(pickup.Item)
				if err != nil {
					return nil, false
				}
				frames := [][]byte{
					itemproto.EncodeGroundDel(itemproto.GroundDelPacket{VID: vid}),
					worldproto.EncodePlayerPointChange(worldproto.PlayerPointChangePacket{VID: previousSelected.VID, Type: bootstrapGoldPointType, Amount: int32(pickup.GoldAmount), Value: int32(updatedGold)}),
					getFrame,
				}
				frames, ok = commitSelectedNonPointItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
				if !ok {
					return nil, false
				}
				frames = prependExchangeCloseFrame(frames)
				if ownsLiveSharedWorldSession() && !sharedWorld.RemoveGroundItem(sharedWorldID, previousSelected, vid) {
					return nil, false
				}
				return frames, true
			}
			if pickup.OwnerID != 0 && pickup.OwnerID != sharedWorldID && pickup.Owner.ID != 0 {
				ownerSelected := pickup.Owner
				ownerRuntime := player.NewRuntime(ownerSelected, player.SessionLink{Login: pickup.OwnerLogin})
				pickupMaxCount := uint16(0)
				if runtime != nil {
					if template, ok := runtime.itemTemplates[pickup.Item.Vnum]; ok {
						if !itemcatalog.ValidTemplate(template) || template.Vnum != pickup.Item.Vnum {
							return nil, false
						}
						if template.AntiGet || template.AntiDrop || template.AntiGive || template.AntiSell || template.AntiStack || !ownerRuntime.CanUseTemplate(template) {
							frames := [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: itemPickupRejectText(template)})}
							frames = prependExchangeCloseFrame(frames)
							return frames, true
						}
						if pickup.Item.Count > template.MaxCount {
							return nil, false
						}
						if template.Stackable {
							pickupMaxCount = template.MaxCount
						}
					} else if runtime.itemTemplatesAuthored {
						return nil, false
					}
				}
				pickupResult, ok := ownerRuntime.PickupGroundItem(pickupItemForReceiver(ownerRuntime, vid, pickup.Item), pickup.Item.Slot, pickupMaxCount)
				if !ok {
					collectorResult, collectorOK := selectedPlayer.PickupGroundItem(pickupItemForReceiver(selectedPlayer, vid, pickup.Item), pickup.Item.Slot, pickupMaxCount)
					if !collectorOK {
						frames := [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: itemPickupInventoryFullInfoMessage})}
						frames = prependExchangeCloseFrame(frames)
						return frames, true
					}
					collectorItemFrames, collectorOK := encodeBootstrapGroundPickupInventoryFrames(collectorResult, runtime.itemTemplates)
					if !collectorOK {
						selectedPlayer.ApplyPersistedSnapshot(previousSelected)
						refreshLiveCharacterRegistration()
						return nil, false
					}
					collectorGetFrame, err := encodeBootstrapItemGetFrame(collectorResult.Item)
					if err != nil {
						selectedPlayer.ApplyPersistedSnapshot(previousSelected)
						refreshLiveCharacterRegistration()
						return nil, false
					}
					collectorFrames := append([][]byte{itemproto.EncodeGroundDel(itemproto.GroundDelPacket{VID: vid})}, collectorItemFrames...)
					collectorFrames = append(collectorFrames, collectorGetFrame)
					collectorFrames, collectorOK = commitSelectedNonPointItemMutationFrames(selectedPlayer, previousSelected, collectorFrames, nil)
					if !collectorOK {
						return nil, false
					}
					collectorFrames = prependExchangeCloseFrame(collectorFrames)
					if !sharedWorld.RemoveGroundItem(sharedWorldID, previousSelected, vid) {
						return nil, false
					}
					return collectorFrames, true
				}
				itemFrames, ok := encodeBootstrapGroundPickupInventoryFrames(pickupResult, runtime.itemTemplates)
				if !ok {
					return nil, false
				}
				updatedOwner := ownerRuntime.LiveCharacter()
				if accounts == nil {
					return nil, false
				}
				ownerLogin := pickup.OwnerLogin
				if ownerLogin == "" {
					return nil, false
				}
				ownerAccount, err := accounts.Load(ownerLogin)
				if err != nil {
					return nil, false
				}
				updatedCharacters, ok := selectedCharacterSnapshotByIDUpdate(ownerAccount.Characters, ownerSelected.ID, updatedOwner)
				if !ok || !saveAccountSnapshot(accounts, ownerAccount.Login, ownerAccount.Empire, updatedCharacters) {
					return nil, false
				}
				if !runtime.applyLiveCharacterPersistedSnapshot(ownerSelected.Name, updatedOwner) {
					return nil, false
				}
				sharedWorld.UpdateCharacterWithVisibilityTransition(pickup.OwnerID, ownerSelected, updatedOwner, nil)
				collectorGetFrame, err := encodeBootstrapItemGetFrameWithPartyArg(pickup.Item, itemproto.GetArgDeliveredToPartyMember, pickup.OwnerName)
				if err != nil {
					return nil, false
				}
				ownerGetFrame, err := encodeBootstrapItemGetFrameWithPartyArg(pickup.Item, itemproto.GetArgFromPartyMember, previousSelected.Name)
				if err != nil {
					return nil, false
				}
				collectorFrames := prependExchangeCloseFrame([][]byte{itemproto.EncodeGroundDel(itemproto.GroundDelPacket{VID: vid}), collectorGetFrame})
				if !sharedWorld.RemoveGroundItem(sharedWorldID, previousSelected, vid) {
					return nil, false
				}
				ownerFrames := append([][]byte(nil), itemFrames...)
				ownerFrames = append(ownerFrames, ownerGetFrame)
				sharedWorld.EnqueueToEntity(pickup.OwnerID, ownerFrames)
				return collectorFrames, true
			}
			pickupMaxCount := uint16(0)
			if runtime != nil {
				if template, ok := runtime.itemTemplates[pickup.Item.Vnum]; ok {
					if !itemcatalog.ValidTemplate(template) || template.Vnum != pickup.Item.Vnum {
						return nil, false
					}
					if template.AntiGet || template.AntiDrop || template.AntiGive || template.AntiSell || template.AntiStack || !selectedPlayer.CanUseTemplate(template) {
						frames := [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: itemPickupRejectText(template)})}
						frames = prependExchangeCloseFrame(frames)
						return frames, true
					}
					if pickup.Item.Count > template.MaxCount {
						return nil, false
					}
					if template.Stackable {
						pickupMaxCount = template.MaxCount
					}
				} else if runtime.itemTemplatesAuthored {
					return nil, false
				}
			}
			pickupResult, ok := selectedPlayer.PickupGroundItem(pickupItemForReceiver(selectedPlayer, vid, pickup.Item), pickup.Item.Slot, pickupMaxCount)
			if !ok {
				frames := [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: itemPickupInventoryFullInfoMessage})}
				frames = prependExchangeCloseFrame(frames)
				return frames, true
			}
			itemFrames, ok := encodeBootstrapGroundPickupInventoryFrames(pickupResult, runtime.itemTemplates)
			if !ok {
				selectedPlayer.ApplyPersistedSnapshot(previousSelected)
				refreshLiveCharacterRegistration()
				return nil, false
			}
			getFrame, err := encodeBootstrapItemGetFrame(pickupResult.Item)
			if err != nil {
				selectedPlayer.ApplyPersistedSnapshot(previousSelected)
				refreshLiveCharacterRegistration()
				return nil, false
			}
			frames := append([][]byte{itemproto.EncodeGroundDel(itemproto.GroundDelPacket{VID: vid})}, itemFrames...)
			frames = append(frames, getFrame)
			frames, ok = commitSelectedNonPointItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
			if !ok {
				return nil, false
			}
			frames = prependExchangeCloseFrame(frames)
			if ownsLiveSharedWorldSession() && !sharedWorld.RemoveGroundItem(sharedWorldID, previousSelected, vid) {
				return nil, false
			}
			return frames, true
		}

		inner := boot.NewFlow(boot.Config{
			Handshake: handshake.Config{
				SecureSession: securecipher.NewServerSession(securecipher.ServerConfig{
					Random:     rand.Reader,
					ServerTime: currentServerTimeMillis,
				}),
			},
			Login: loginflow.Config{
				Authenticate: func(packet loginproto.Login2Packet) loginflow.Result {
					stateMu.Lock()
					defer stateMu.Unlock()

					ticket, err := store.Load(packet.Login, packet.LoginKey)
					if err != nil {
						return loginflow.Result{Accepted: false, FailureStatus: "NOID"}
					}
					if accounts != nil {
						account, ok := loadOrCreateAccount(accounts, packet.Login)
						if !ok {
							return loginflow.Result{Accepted: false, FailureStatus: "FAILED"}
						}
						ticket.Empire = account.Empire
						ticket.Characters = cloneCharacters(account.Characters)
					}

					sessionTicket = ticket
					hasTicket = true
					hasSelected = false
					activeCharacterPosition = bootstrapCharacterPositionGeneral
					clearActiveMerchantBuy()
					clearActiveCombatTarget()
					selectedPlayer = nil
					clearLiveCharacterRegistration()

					selectedIndex = 0
					return loginflow.Result{
						Accepted:      true,
						Empire:        ticketEmpire(ticket),
						LoginSuccess4: ticketLoginSuccessPacket(ticket, advertisedAddr, advertisedPort),
					}
				},
			},
			StateChecker: boot.StateCheckerConfig{
				Channels: []control.ChannelStatus{{Port: int16(advertisedPort), Status: control.ChannelStatusNormal}},
			},
			WorldEntry: worldentry.Config{
				SelectEmpire: func(empire uint8) worldentry.EmpireResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					if !hasTicket || !isValidEmpire(empire) || hasAnyCharacters(sessionTicket.Characters) {
						return worldentry.EmpireResult{Accepted: false}
					}
					sessionTicket.Empire = empire
					if !saveAccountSnapshot(accounts, sessionTicket.Login, sessionTicket.Empire, sessionTicket.Characters) {
						return worldentry.EmpireResult{Accepted: false}
					}
					return worldentry.EmpireResult{Accepted: true, Empire: empire}
				},
				CreateCharacter: func(packet worldproto.CharacterCreatePacket) worldentry.CreateResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					if !hasTicket {
						return worldentry.CreateResult{Accepted: false, FailureType: 0}
					}
					// Build the new roster on a copy: the session only adopts it
					// once the account save succeeded, so a failed save leaves
					// the slot empty and the session exactly as it was.
					//
					// Names, ids and vids are unique across accounts. The
					// listing, the name check, the id and vid assignment and
					// the save are one step for the whole runtime, so two
					// sessions can neither claim the same free name nor be
					// given the same id or vid.
					//
					// The roster the session loaded at login can be stale: a
					// second session of the same account may have created a
					// character since. The create therefore starts from the
					// account as it is stored now, under the same lock, and
					// the session adopts that roster only after the save.
					runtime.characterRosterMu.Lock()
					defer runtime.characterRosterMu.Unlock()
					candidate := sessionTicket
					candidate.Characters = cloneCharacters(sessionTicket.Characters)
					if accounts != nil {
						current, ok := loadCurrentAccountForCharacterCreate(accounts, sessionTicket.Login)
						if !ok {
							return worldentry.CreateResult{Accepted: false, FailureType: 0}
						}
						candidate.Characters = current.Characters
						if current.Empire != 0 {
							candidate.Empire = current.Empire
						}
					}
					otherAccounts, listable, listed := listAccountsForCharacterCreate(accounts)
					var floor characterIdentityFloor
					if listable && listed {
						floor = highestCharacterIdentity(otherAccounts)
					}
					created, failureType, ok := createCharacterInTicketAbove(&candidate, packet, ticketEmpire(candidate), floor)
					if !ok {
						return worldentry.CreateResult{Accepted: false, FailureType: failureType}
					}
					// An account list that cannot be read proves neither a free
					// name nor a free id: refuse before anything is written.
					if listable && !listed {
						return worldentry.CreateResult{Accepted: false, FailureType: 0}
					}
					if characterNameHeldInAccounts(otherAccounts, candidate.Login, packet.Name) {
						return worldentry.CreateResult{Accepted: false, FailureType: 1}
					}
					if !saveAccountSnapshot(accounts, candidate.Login, candidate.Empire, candidate.Characters) {
						return worldentry.CreateResult{Accepted: false, FailureType: 0}
					}
					sessionTicket.Characters = candidate.Characters
					sessionTicket.Empire = candidate.Empire
					return worldentry.CreateResult{
						Accepted: true,
						Player:   ticketPlayerCreateSuccessPacket(created, packet.Index, advertisedAddr, advertisedPort),
					}
				},
				DeleteCharacter: func(packet worldproto.CharacterDeletePacket) worldentry.DeleteResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					if !hasTicket {
						return worldentry.DeleteResult{Accepted: false}
					}
					runtime.characterRosterMu.Lock()
					defer runtime.characterRosterMu.Unlock()
					characters := sessionTicket.Characters
					empire := sessionTicket.Empire
					if accounts != nil {
						index := int(packet.Index)
						if index >= len(characters) || characters[index].ID == 0 {
							return worldentry.DeleteResult{Accepted: false}
						}
						current, ok := loadCurrentAccountForCharacterCreate(accounts, sessionTicket.Login)
						if !ok || index >= len(current.Characters) {
							return worldentry.DeleteResult{Accepted: false}
						}
						seen, now := characters[index], current.Characters[index]
						if now.ID == 0 || seen.ID != now.ID || seen.VID != now.VID || seen.Name != now.Name {
							return worldentry.DeleteResult{Accepted: false}
						}
						characters = current.Characters
						if current.Empire != 0 {
							empire = current.Empire
						}
					}
					updatedCharacters, deletedIndex, ok := deleteCharacterFromTicket(accounts, sessionTicket.Login, empire, characters, packet, func(deleted loginticket.Character) (func(), error) {
						return runtime.removeDeletedCharacterDurableState(sessionTicket.Login, deleted)
					})
					if !ok {
						return worldentry.DeleteResult{Accepted: false}
					}
					sessionTicket.Characters = updatedCharacters
					if hasSelected && selectedIndex == deletedIndex {
						hasSelected = false
						selectedPlayer = nil
						clearLiveCharacterRegistration()
					}
					return worldentry.DeleteResult{Accepted: true, Index: deletedIndex}
				},
				SelectCharacter: func(index uint8) worldentry.Result {
					stateMu.Lock()
					defer stateMu.Unlock()

					if !hasTicket || int(index) >= len(sessionTicket.Characters) {
						return worldentry.Result{Accepted: false}
					}

					selected := sessionTicket.Characters[index]
					if selected.ID == 0 {
						return worldentry.Result{Accepted: false}
					}
					selectedIndex = index
					hasSelected = true
					selectedPlayer = player.NewRuntime(selected, player.SessionLink{Login: sessionTicket.Login, CharacterIndex: index})
					hydrateMyShopUnitPricesFromCharacter(selected)
					activeCharacterPosition = bootstrapCharacterPositionGeneral
					clearActiveCombatTarget()
					refreshLiveCharacterRegistration()
					return worldentry.Result{
						Accepted:      true,
						Player:        selectedPlayer,
						MainCharacter: ticketMainCharacterPacket(selectedPlayer.LiveCharacter()),
						PlayerPoints:  ticketPlayerPointsPacket(selectedPlayer.PersistedSnapshot()),
					}
				},
				EnterGame: func(_ *player.Runtime) worldentry.EnterGameResult {
					runtime.flushReadyStaticActorRespawns()
					runtime.flushDueSpawnGroupReturnSteps()
					runtime.flushDueSpawnGroupHomewardSteps()
					runtime.flushDueSpawnGroupRoamSteps()
					runtime.flushPendingSpawnGroupHomewardChangeSpeed()
					runtime.flushDueSpawnGroupChaseSteps()
					runtime.flushPendingSpawnGroupChaseChangeSpeed()
					runtime.flushProximitySpawnGroupAggroAcquisition()

					stateMu.Lock()
					defer stateMu.Unlock()

					selectedPlayer, ok := currentSelectedPlayer()
					if !ok {
						return worldentry.EnterGameResult{Rejected: true}
					}
					selected := selectedPlayer.LiveCharacter()
					if selected.ID == 0 {
						return worldentry.EnterGameResult{Rejected: true}
					}
					bootstrapFrames, err := worldentry.BuildBootstrapFramesWithTemplates(selected, runtime.itemTemplates)
					if err != nil {
						return worldentry.EnterGameResult{Rejected: true}
					}
					itemBootstrapFrames, err := buildSelectedItemBootstrapFrames(selected, runtime.itemTemplates)
					if err != nil {
						return worldentry.EnterGameResult{Rejected: true}
					}
					bootstrapFrames = append(bootstrapFrames, itemBootstrapFrames...)
					if characterAtBootstrapHPFloor(selected) {
						bootstrapFrames = append(bootstrapFrames, worldproto.EncodeDead(worldproto.DeadPacket{VID: selected.VID}))
					}
					var trailingFrames [][]byte
					if !joinedSharedWorld {
						var existingPeers []loginticket.Character
						// Snapshot engagements owned by reclaimable stale subjects
						// before Join: removeStaleOwnership clears engaged_by without
						// running clearActiveCombatTarget, so within_radius homeward
						// would otherwise miss actors released by EnterGame reclaim.
						engagedBeforeJoin := make([]uint64, 0)
						if sharedWorld != nil {
							sharedWorld.mu.Lock()
							staleIDs, liveConflict := sharedWorld.reclaimableStaleDuplicateIDsLocked(selected)
							if !liveConflict && len(staleIDs) > 0 {
								staleSet := make(map[uint64]struct{}, len(staleIDs))
								for _, staleID := range staleIDs {
									staleSet[staleID] = struct{}{}
								}
								for entityID, engagedBy := range sharedWorld.staticActorCombatEngagedBy {
									if _, ok := staleSet[engagedBy]; ok {
										engagedBeforeJoin = append(engagedBeforeJoin, entityID)
									}
								}
							}
							sharedWorld.mu.Unlock()
						}
						sharedWorldID, existingPeers = sharedWorld.Join(selected, pending, func(mapIndex uint32, x int32, y int32) (RelocationPreview, bool) {
							stateMu.Lock()
							defer stateMu.Unlock()
							preview, _, ok := applySelectedCharacterTransfer(mapIndex, x, y, false)
							return preview, ok
						})
						joinedSharedWorld = sharedWorldID != 0
						if !joinedSharedWorld {
							return worldentry.EnterGameResult{Rejected: true}
						}
						sharedWorld.BindSessionLogin(sharedWorldID, sessionTicket.Login)
						// EnterGame reclaim / Join can drop stale practice-mob engagement
						// without running the live session leave helper, so re-sync chase
						// prune + within_radius homeward before encoding visibility.
						for _, entityID := range engagedBeforeJoin {
							runtime.clearSpawnGroupChaseStep(entityID)
							runtime.syncSpawnGroupHomewardStepScheduleForEntity(entityID)
							_ = runtime.persistSpawnGroupCombatState(entityID)
						}
						runtime.pruneSpawnGroupChaseStepSchedules()
						runtime.pruneSpawnGroupHomewardStepSchedules()
						for _, peer := range existingPeers {
							trailingFrames = append(trailingFrames, sharedWorld.PeerVisibilityBootstrapFramesWithMyShopSign(peer)...)
						}
					}
					trailingFrames = append(trailingFrames, sharedWorld.VisibleStaticActorFrames(selected)...)
					trailingFrames = append(trailingFrames, sharedWorld.VisibleGroundItemFrames(selected)...)
					return worldentry.EnterGameResult{BootstrapFrames: bootstrapFrames, TrailingFrames: trailingFrames}
				},
			},
			Game: gameflow.Config{
				HandleMove: func(packet movep.MovePacket) gameflow.Result {
					stateMu.Lock()
					defer stateMu.Unlock()

					selectedPlayer, ok := currentSelectedPlayer()
					if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
						return gameflow.Result{Accepted: false}
					}
					if hasActiveMyShopOpen {
						// Open private shop denies host MOVE silently; shop stays open.
						return gameflow.Result{Accepted: false}
					}
					selected := selectedPlayer.LiveCharacter()
					if selected.ID == 0 {
						return gameflow.Result{Accepted: false}
					}
					previous := selected
					liveSharedWorld := ownsLiveSharedWorldSession()
					if liveSharedWorld {
						if trigger, ok := findBootstrapTransferTrigger(transferTriggers, selected, packet.X, packet.Y); ok {
							if _, transferFrames, ok := applySelectedCharacterTransfer(trigger.TargetMapIndex, trigger.TargetX, trigger.TargetY, true); !ok {
								return gameflow.Result{Accepted: false}
							} else {
								return gameflow.Result{Accepted: true, Frames: transferFrames}
							}
						}
					}

					hadValidMarker := liveSharedWorld && validSelectedMarkerBeforeMovement()
					selected, ok = applySelectedCharacterPosition(selectedPlayer, packet.X, packet.Y, liveSharedWorld)
					if !ok {
						return gameflow.Result{Accepted: false}
					}
					ack := ticketMoveAckPacket(selected, packet)
					retainedMarkerVID, retainedMarkerSnapshot := uint32(0), uint64(0)
					if liveSharedWorld {
						sharedWorld.UpdateCharacterWithVisibilityTransition(sharedWorldID, previous, selected, [][]byte{
							movep.EncodeMoveAck(ack),
							worldproto.EncodeChangeSpeed(ticketChangeSpeedPacket(selected)),
						})
						clearInvalidActiveCombatTargetAfterMovement(hadValidMarker)
						if hadValidMarker && activeCombatTargetMarkerVID != 0 && activeCombatTargetMarkerVID == activeCombatTargetVID {
							retainedMarkerVID, retainedMarkerSnapshot = activeCombatTargetVID, activeCombatTargetSnapshotVersion
						}
						clearInvalidActiveMerchantBuyAfterMovement()
					}
					clearInvalidActiveSafeboxOpenAfterMovement(selected.X, selected.Y)
					if retainedMarkerVID != 0 {
						// Last, so it follows every frame this MOVE already queued.
						sharedWorld.queueOwnerMovementMarkerUpdate(sharedWorldID, retainedMarkerVID, retainedMarkerSnapshot, pending)
					}
					return gameflow.Result{Accepted: true, Frames: [][]byte{
						movep.EncodeMoveAck(ack),
						worldproto.EncodeChangeSpeed(ticketChangeSpeedPacket(selected)),
					}}
				},
				HandleSyncPosition: func(packet movep.SyncPositionPacket) gameflow.SyncPositionResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					selectedPlayer, ok := currentSelectedPlayer()
					if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
						return gameflow.SyncPositionResult{Accepted: false}
					}
					selected := selectedPlayer.LiveCharacter()
					if selected.ID == 0 {
						return gameflow.SyncPositionResult{Accepted: false}
					}
					if hasActiveMyShopOpen {
						// Open private shop denies self-targeted SyncPosition silently; shop stays open.
						return gameflow.SyncPositionResult{Accepted: false}
					}
					previous := selected
					liveSharedWorld := ownsLiveSharedWorldSession()
					for _, element := range packet.Elements {
						if element.VID != selected.VID {
							continue
						}
						if liveSharedWorld {
							if trigger, ok := findBootstrapTransferTrigger(transferTriggers, selected, element.X, element.Y); ok {
								if _, transferFrames, ok := applySelectedCharacterTransfer(trigger.TargetMapIndex, trigger.TargetX, trigger.TargetY, true); !ok {
									return gameflow.SyncPositionResult{Accepted: false}
								} else {
									return gameflow.SyncPositionResult{Accepted: true, Frames: transferFrames}
								}
							}
						}
						hadValidMarker := liveSharedWorld && validSelectedMarkerBeforeMovement()
						selected, ok = applySelectedCharacterPosition(selectedPlayer, element.X, element.Y, liveSharedWorld)
						if !ok {
							return gameflow.SyncPositionResult{Accepted: false}
						}
						ack := ticketSyncPositionAckPacket(selected)
						retainedMarkerVID, retainedMarkerSnapshot := uint32(0), uint64(0)
						if liveSharedWorld {
							sharedWorld.UpdateCharacterWithVisibilityTransition(sharedWorldID, previous, selected, [][]byte{movep.EncodeSyncPositionAck(ack)})
							clearInvalidActiveCombatTargetAfterMovement(hadValidMarker)
							if hadValidMarker && activeCombatTargetMarkerVID != 0 && activeCombatTargetMarkerVID == activeCombatTargetVID {
								retainedMarkerVID, retainedMarkerSnapshot = activeCombatTargetVID, activeCombatTargetSnapshotVersion
							}
							clearInvalidActiveMerchantBuyAfterMovement()
						}
						clearInvalidActiveSafeboxOpenAfterMovement(selected.X, selected.Y)
						if retainedMarkerVID != 0 {
							// Last, so it follows every frame this SYNC_POSITION already queued.
							sharedWorld.queueOwnerMovementMarkerUpdate(sharedWorldID, retainedMarkerVID, retainedMarkerSnapshot, pending)
						}
						if liveSharedWorld {
							return gameflow.SyncPositionResult{Accepted: true, Frames: [][]byte{
								movep.EncodeSyncPositionAck(ack),
								worldproto.EncodeChangeSpeed(ticketChangeSpeedPacket(selected)),
							}}
						}
						return gameflow.SyncPositionResult{Accepted: true, Synchronization: ack}
					}
					return gameflow.SyncPositionResult{Accepted: false}
				},
				HandleChat: func(packet chatproto.ClientChatPacket) gameflow.ChatResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					if fromSlot, toSlot, ok := slashInventoryMoveCommand(packet.Message); ok {
						selectedPlayer, ok := currentSelectedPlayer()
						if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
							return gameflow.ChatResult{Accepted: false}
						}
						if hasActiveMyShopOpen {
							return gameflow.ChatResult{Accepted: false}
						}
						if exchangeDisplaysCarriedSlot(fromSlot) || exchangeDisplaysCarriedSlot(toSlot) {
							return gameflow.ChatResult{Accepted: false}
						}
						previousSelected := selectedPlayer.LiveCharacter()
						liveInventory := selectedPlayer.LiveInventory()
						if !runtime.authoredInventoryMoveSlotCountsFitTemplates(liveInventory, fromSlot, toSlot) {
							return gameflow.ChatResult{Accepted: false}
						}
						if !runtime.authoredIncompatibleInventorySwapTemplatesResolve(liveInventory, fromSlot, toSlot) {
							return gameflow.ChatResult{Accepted: false}
						}
						moveResult, ok := selectedPlayer.MoveInventoryItem(fromSlot, toSlot)
						if !ok {
							return gameflow.ChatResult{Accepted: false}
						}
						if !moveResult.Changed {
							return gameflow.ChatResult{Accepted: true}
						}
						frames, err := inventoryMoveResultFrames(moveResult, runtime.itemTemplates)
						if err != nil {
							selectedPlayer.ApplyPersistedSnapshot(previousSelected)
							refreshLiveCharacterRegistration()
							return gameflow.ChatResult{Accepted: false}
						}
						if quickslotFrames, ok := itemMoveQuickslotSyncFrames(selectedPlayer, moveResult); !ok {
							selectedPlayer.ApplyPersistedSnapshot(previousSelected)
							refreshLiveCharacterRegistration()
							return gameflow.ChatResult{Accepted: false}
						} else {
							frames = append(frames, quickslotFrames...)
						}
						chatResult := commitSelectedNonPointItemMutation(selectedPlayer, previousSelected, frames)
						if !chatResult.Accepted {
							return chatResult
						}
						chatResult.Frames = prependExchangeCloseFrame(chatResult.Frames)
						return chatResult
					}

					if fromSlot, equipSlot, ok := slashEquipItemCommand(packet.Message); ok {
						selectedPlayer, ok := currentSelectedPlayer()
						if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
							return gameflow.ChatResult{Accepted: false}
						}
						if hasActiveMyShopOpen {
							return gameflow.ChatResult{Accepted: false}
						}
						if exchangeDisplaysCarriedSlot(fromSlot) {
							return gameflow.ChatResult{Accepted: false}
						}
						previousSelected := selectedPlayer.LiveCharacter()
						template, requiresTemplate, ok := runtime.resolveRuntimeEquipTemplate(selectedPlayer, fromSlot, equipSlot)
						if !ok {
							return gameflow.ChatResult{Accepted: false}
						}
						if requiresTemplate && !runtimeTemplateAllowsEquip(template, selectedPlayer, equipSlot) {
							if message, ok := runtimeTemplateEquipRejectText(template, selectedPlayer, equipSlot); ok {
								frames := [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: message})}
								frames = prependExchangeCloseFrame(frames)
								return gameflow.ChatResult{Accepted: true, Frames: frames}
							}
							return gameflow.ChatResult{Accepted: false}
						}
						if selectedPlayer.EquipmentSlotOccupied(equipSlot) {
							frames, accepted := executeOccupiedEquipReplace(selectedPlayer, previousSelected, fromSlot, equipSlot, template, requiresTemplate)
							if !accepted {
								return gameflow.ChatResult{Accepted: false}
							}
							return gameflow.ChatResult{Accepted: true, Frames: frames}
						}
						var equippedItem inventory.ItemInstance
						if requiresTemplate {
							equippedItem, ok = selectedPlayer.EquipItemWithTemplate(fromSlot, equipSlot, template)
						} else {
							equippedItem, ok = selectedPlayer.EquipItem(fromSlot, equipSlot)
						}
						if !ok {
							return gameflow.ChatResult{Accepted: false}
						}
						var pointChange *player.PointChangeResult
						if template.EquipEffect != nil {
							result, ok := selectedPlayer.ApplyEquipTemplateEffect(template, equipSlot)
							if !ok {
								selectedPlayer.ApplyPersistedSnapshot(previousSelected)
								refreshLiveCharacterRegistration()
								return gameflow.ChatResult{Accepted: false}
							}
							pointChange = &result
						}
						frames, err := equipResultFrames(selectedPlayer.LiveCharacter(), fromSlot, equippedItem, pointChange, runtime.itemTemplates)
						if err != nil {
							selectedPlayer.ApplyPersistedSnapshot(previousSelected)
							refreshLiveCharacterRegistration()
							return gameflow.ChatResult{Accepted: false}
						}
						if quickslotFrames, ok := itemRemovalQuickslotSyncFrames(selectedPlayer, fromSlot); !ok {
							selectedPlayer.ApplyPersistedSnapshot(previousSelected)
							refreshLiveCharacterRegistration()
							return gameflow.ChatResult{Accepted: false}
						} else {
							frames = append(frames, quickslotFrames...)
						}
						if !ownsLiveSharedWorldSession() {
							return gameflow.ChatResult{Accepted: true, Frames: frames}
						}
						stablePeerFrames := projectedAppearanceStablePeerFrames(selectedPlayer.LiveCharacter(), equippedItem.EquipSlot, runtime.itemTemplates)
						frames, ok = commitSelectedPointBearingItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
						if !ok {
							return gameflow.ChatResult{Accepted: false}
						}
						frames = prependExchangeCloseFrame(frames)
						if ownsLiveSharedWorldSession() {
							sharedWorld.EnqueueToVisibleSessions(sharedWorldID, selectedPlayer.LiveCharacter(), stablePeerFrames)
						}
						return gameflow.ChatResult{Accepted: true, Frames: frames}
					}

					if equipSlot, toSlot, ok := slashUnequipItemCommand(packet.Message); ok {
						selectedPlayer, ok := currentSelectedPlayer()
						if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
							return gameflow.ChatResult{Accepted: false}
						}
						if hasActiveMyShopOpen {
							return gameflow.ChatResult{Accepted: false}
						}
						if exchangeDisplaysCarriedSlot(toSlot) {
							return gameflow.ChatResult{Accepted: false}
						}
						previousSelected := selectedPlayer.LiveCharacter()
						template, hasUnequipTemplate, ok := runtime.resolveRuntimeUnequipTemplate(selectedPlayer, equipSlot)
						if !ok {
							return gameflow.ChatResult{Accepted: false}
						}
						var inventoryItem inventory.ItemInstance
						if hasUnequipTemplate && template.Irremovable {
							frames := [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: itemUnequipRejectText(template)})}
							frames = prependExchangeCloseFrame(frames)
							return gameflow.ChatResult{Accepted: true, Frames: frames}
						}
						if hasUnequipTemplate {
							inventoryItem, ok = selectedPlayer.UnequipItemWithTemplate(equipSlot, toSlot, template)
						} else {
							inventoryItem, ok = selectedPlayer.UnequipItem(equipSlot, toSlot)
						}
						if !ok {
							return gameflow.ChatResult{Accepted: false}
						}
						var pointChange *player.PointChangeResult
						if hasUnequipTemplate && template.EquipEffect != nil {
							result, ok := selectedPlayer.RemoveEquipTemplateEffectFromItem(template, equipSlot, inventoryItem)
							if !ok {
								selectedPlayer.ApplyPersistedSnapshot(previousSelected)
								refreshLiveCharacterRegistration()
								return gameflow.ChatResult{Accepted: false}
							}
							pointChange = &result
						}
						frames, err := unequipResultFrames(selectedPlayer.LiveCharacter(), equipSlot, inventoryItem, pointChange, runtime.itemTemplates)
						if err != nil {
							selectedPlayer.ApplyPersistedSnapshot(previousSelected)
							refreshLiveCharacterRegistration()
							return gameflow.ChatResult{Accepted: false}
						}
						if !ownsLiveSharedWorldSession() {
							return gameflow.ChatResult{Accepted: true, Frames: frames}
						}
						stablePeerFrames := projectedAppearanceStablePeerFrames(selectedPlayer.LiveCharacter(), equipSlot, runtime.itemTemplates)
						frames, ok = commitSelectedPointBearingItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
						if !ok {
							return gameflow.ChatResult{Accepted: false}
						}
						frames = prependExchangeCloseFrame(frames)
						if ownsLiveSharedWorldSession() {
							sharedWorld.EnqueueToVisibleSessions(sharedWorldID, selectedPlayer.LiveCharacter(), stablePeerFrames)
						}
						return gameflow.ChatResult{Accepted: true, Frames: frames}
					}

					if packet.Type == chatproto.ChatTypeTalking {
						if catalogSlot, ok := slashShopBuyCommand(packet.Message); ok {
							selectedPlayer, ok := currentSelectedPlayer()
							if !ok {
								return gameflow.ChatResult{Accepted: false}
							}
							frames, ok := executeActiveMerchantBuy(selectedPlayer, catalogSlot, false)
							if !ok {
								return gameflow.ChatResult{Accepted: false}
							}
							return gameflow.ChatResult{Accepted: true, Frames: frames}
						}
						if slot, ok := slashUseItemCommand(packet.Message); ok {
							result := executeSelectedItemUse(itemproto.Position{WindowType: itemproto.WindowInventory, Cell: uint16(slot)}, false)
							if !result.Accepted {
								return gameflow.ChatResult{Accepted: false}
							}
							return gameflow.ChatResult{Accepted: true, Frames: result.Frames}
						}
						if vnum, count, parsed, recognized := player.ParseMailGrantCommand(packet.Message); recognized {
							if !parsed {
								// Recognized /mail_grant or /letter_grant with missing or
								// invalid args must stay fail-closed: consume the slash so
								// it does not fall through as ordinary talking chat, emit
								// no mailbox UI, and leave inventory/gold unchanged.
								return gameflow.ChatResult{Accepted: true}
							}
							selectedPlayer, ok := currentSelectedPlayer()
							if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
								return gameflow.ChatResult{Accepted: false}
							}
							if hasActiveMyShopOpen {
								return gameflow.ChatResult{Accepted: false}
							}
							template, ok := runtime.itemTemplates[vnum]
							if !ok || !itemcatalog.ValidTemplate(template) {
								return gameflow.ChatResult{Accepted: true}
							}
							previousSelected := selectedPlayer.LiveCharacter()
							grant, ok := selectedPlayer.GrantCarriedMailItem(template, count)
							if !ok {
								return gameflow.ChatResult{Accepted: true}
							}
							frames, err := merchantBuyResultFrames(player.MerchantBuyResult{Items: grant.Items, ItemChanges: grant.ItemChanges}, runtime.itemTemplates)
							if err != nil {
								selectedPlayer.ApplyPersistedSnapshot(previousSelected)
								refreshLiveCharacterRegistration()
								return gameflow.ChatResult{Accepted: true}
							}
							chatResult := commitSelectedNonPointItemMutation(selectedPlayer, previousSelected, frames)
							if !chatResult.Accepted {
								return chatResult
							}
							chatResult.Frames = prependExchangeCloseFrame(chatResult.Frames)
							return chatResult
						}
						if size, sizeExplicit, ok := slashOpenSafeboxCommand(packet.Message); ok {
							selectedPlayer, selectedOK := currentSelectedPlayer()
							if !selectedOK || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
								return gameflow.ChatResult{Accepted: false}
							}
							if size < bootstrapSafeboxOpenMinSize || size > bootstrapSafeboxOpenMaxSize {
								// Recognized /open_safebox with an out-of-range or otherwise invalid
								// size must stay fail-closed: consume the slash so it does not fall
								// through as ordinary talking chat, emit no SAFEBOX_SIZE, and leave
								// the same-socket open/busy presentation flag untouched.
								return gameflow.ChatResult{Accepted: true}
							}
							if hasActiveCubeOpen {
								delivery := chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, Message: exchangeRequesterMerchantBusyInfoMessage}
								return gameflow.ChatResult{Accepted: true, Delivery: &delivery}
							}
							if hasActiveSafeboxOpen && !sizeExplicit {
								size = activeSafeboxSize
							}
							clearPendingSafeboxPasswordChallenge()
							frames := openSafeboxPresentation(size)
							return gameflow.ChatResult{
								Accepted: true,
								Frames:   frames,
							}
						}
						if size, sizeExplicit, ok := slashOpenMallCommand(packet.Message); ok {
							selectedPlayer, selectedOK := currentSelectedPlayer()
							if !selectedOK || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
								return gameflow.ChatResult{Accepted: false}
							}
							if size < bootstrapMallOpenMinSize || size > bootstrapMallOpenMaxSize {
								// Recognized /open_mall with an out-of-range or otherwise invalid
								// size must stay fail-closed: consume the slash so it does not fall
								// through as ordinary talking chat, emit no MALL_OPEN, and leave
								// the same-socket open presentation flag untouched.
								return gameflow.ChatResult{Accepted: true}
							}
							if hasActiveCubeOpen {
								delivery := chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, Message: exchangeRequesterMerchantBusyInfoMessage}
								return gameflow.ChatResult{Accepted: true, Delivery: &delivery}
							}
							if hasActiveMallOpen && !sizeExplicit {
								size = activeMallSize
							}
							frames := openMallPresentation(size)
							return gameflow.ChatResult{
								Accepted: true,
								Frames:   frames,
							}
						}
						if slashCloseMallCommand(packet.Message) {
							if !hasActiveMallOpen {
								return gameflow.ChatResult{Accepted: true}
							}
							setActiveMallOpen(0, false)
							return gameflow.ChatResult{Accepted: true}
						}
						if slashOpenBeltCommand(packet.Message) {
							selectedPlayer, selectedOK := currentSelectedPlayer()
							if !selectedOK || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
								return gameflow.ChatResult{Accepted: false}
							}
							return gameflow.ChatResult{
								Accepted: true,
								Frames:   openBeltPresentation(),
							}
						}
						if slashCloseBeltCommand(packet.Message) {
							if !hasActiveBeltOpen {
								return gameflow.ChatResult{Accepted: true}
							}
							setActiveBeltOpen(false)
							return gameflow.ChatResult{Accepted: true}
						}
						if password, ok := slashSafeboxPasswordCommand(packet.Message); ok {
							selectedPlayer, selectedOK := currentSelectedPlayer()
							if !selectedOK || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
								return gameflow.ChatResult{Accepted: false}
							}
							if hasActiveSafeboxOpen {
								clearPendingSafeboxPasswordChallenge()
								delivery := chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, Message: safeboxAlreadyOpenInfoMessage}
								return gameflow.ChatResult{Accepted: true, Delivery: &delivery}
							}
							if !pendingSafeboxPasswordChallenge {
								// No pending warehouse challenge: consume fail-closed so the
								// slash does not fall through as ordinary talking chat.
								return gameflow.ChatResult{Accepted: true}
							}
							if !safeboxReopenBlockedUntil.IsZero() && sessionNow().Before(safeboxReopenBlockedUntil) {
								delivery := chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, Message: safeboxReopenCooldownInfoMessage}
								return gameflow.ChatResult{Accepted: true, Delivery: &delivery}
							}
							if hasSafeboxOpenAnchor {
								live := selectedPlayer.LiveCharacter()
								if worldruntime.ApproxDistance(live.X-safeboxOpenAnchorX, live.Y-safeboxOpenAnchorY) > bootstrapSafeboxOpenMaxDistance {
									delivery := chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, Message: safeboxOpenTooFarInfoMessage}
									return gameflow.ChatResult{Accepted: true, Delivery: &delivery}
								}
							}
							if password == "" || len(password) > safeboxstore.MaxPasswordLen {
								clearPendingSafeboxPasswordChallenge()
								delivery := chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, Message: safeboxPasswordWrongInfoMessage}
								return gameflow.ChatResult{Accepted: true, Delivery: &delivery}
							}
							size := pendingSafeboxPasswordSize
							if size < bootstrapSafeboxOpenMinSize || size > bootstrapSafeboxOpenMaxSize {
								size = bootstrapSafeboxOpenMinSize
							}
							want := durableSafeboxPassword(selectedPlayer)
							if password != want {
								clearPendingSafeboxPasswordChallenge()
								return gameflow.ChatResult{Accepted: true, Frames: [][]byte{itemproto.EncodeSafeboxWrongPassword()}}
							}
							if hasActiveCubeOpen {
								// Keep the pending challenge so closing cube still allows a later
								// matching password retry; do not open presentation while cube is busy.
								delivery := chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, Message: exchangeRequesterMerchantBusyInfoMessage}
								return gameflow.ChatResult{Accepted: true, Delivery: &delivery}
							}
							clearPendingSafeboxPasswordChallenge()
							return gameflow.ChatResult{Accepted: true, Frames: openSafeboxPresentation(size)}
						}
						if oldPassword, newPassword, ok := slashSafeboxChangePasswordCommand(packet.Message); ok {
							selectedPlayer, selectedOK := currentSelectedPlayer()
							if !selectedOK || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
								return gameflow.ChatResult{Accepted: false}
							}
							rejectWrong := func() gameflow.ChatResult {
								delivery := chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, Message: safeboxPasswordWrongInfoMessage}
								return gameflow.ChatResult{Accepted: true, Delivery: &delivery}
							}
							// Change-password never opens/closes presentation and never clears a
							// pending ShowMeSafeboxPassword challenge; malformed / mismatch /
							// persist failure stay fail-closed with the same wrong-password chat.
							if oldPassword == "" || len(oldPassword) > safeboxstore.MaxPasswordLen ||
								newPassword == "" || len(newPassword) > safeboxstore.MaxPasswordLen {
								return rejectWrong()
							}
							if oldPassword != durableSafeboxPassword(selectedPlayer) {
								return rejectWrong()
							}
							if err := persistDurableSafeboxPassword(selectedPlayer, newPassword); err != nil {
								return rejectWrong()
							}
							delivery := chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, Message: safeboxPasswordChangedInfoMessage}
							return gameflow.ChatResult{Accepted: true, Delivery: &delivery}
						}
						if amount, ok := slashSafeboxMoneySaveCommand(packet.Message); ok {
							selectedPlayer, selectedOK := currentSelectedPlayer()
							if !selectedOK || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
								return gameflow.ChatResult{Accepted: false}
							}
							// Closed / pending-only / malformed / insufficient / overflow stay
							// fail-closed-consume: no ordinary talking-chat fallthrough and no frames.
							if !hasActiveSafeboxOpen || amount == 0 || amount > uint64(math.MaxInt32) {
								return gameflow.ChatResult{Accepted: true}
							}
							previousSelected := selectedPlayer.LiveCharacter()
							previousMoney := durableSafeboxMoney(selectedPlayer)
							if previousSelected.Gold < amount {
								return gameflow.ChatResult{Accepted: true}
							}
							nextMoney := previousMoney + int64(amount)
							if nextMoney < previousMoney || nextMoney > math.MaxInt32 {
								return gameflow.ChatResult{Accepted: true}
							}
							updatedGold, ok := selectedPlayer.DeductLiveGold(amount)
							if !ok {
								return gameflow.ChatResult{Accepted: true}
							}
							if err := persistDurableSafeboxMoney(selectedPlayer, nextMoney); err != nil {
								selectedPlayer.ApplyPersistedSnapshot(previousSelected)
								refreshLiveCharacterRegistration()
								return gameflow.ChatResult{Accepted: true}
							}
							frames := [][]byte{
								worldproto.EncodePlayerPointChange(worldproto.PlayerPointChangePacket{
									VID:    previousSelected.VID,
									Type:   bootstrapGoldPointType,
									Amount: -int32(amount),
									Value:  int32(updatedGold),
								}),
								itemproto.EncodeSafeboxMoneyChange(itemproto.SafeboxMoneyChangePacket{Money: int32(nextMoney)}),
							}
							frames, ok = commitSelectedNonPointItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
							if !ok {
								_ = persistDurableSafeboxMoney(selectedPlayer, previousMoney)
								return gameflow.ChatResult{Accepted: true}
							}
							frames = prependMerchantCloseFrame(prependExchangeCloseFrame(frames))
							return gameflow.ChatResult{Accepted: true, Frames: frames}
						}
						if amount, ok := slashSafeboxMoneyWithdrawCommand(packet.Message); ok {
							selectedPlayer, selectedOK := currentSelectedPlayer()
							if !selectedOK || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
								return gameflow.ChatResult{Accepted: false}
							}
							if !hasActiveSafeboxOpen || amount == 0 || amount > uint64(math.MaxInt32) {
								return gameflow.ChatResult{Accepted: true}
							}
							previousSelected := selectedPlayer.LiveCharacter()
							previousMoney := durableSafeboxMoney(selectedPlayer)
							if previousMoney < int64(amount) {
								return gameflow.ChatResult{Accepted: true}
							}
							updatedGold, ok := selectedPlayer.AddLiveGold(amount)
							if !ok {
								return gameflow.ChatResult{Accepted: true}
							}
							nextMoney := previousMoney - int64(amount)
							if err := persistDurableSafeboxMoney(selectedPlayer, nextMoney); err != nil {
								selectedPlayer.ApplyPersistedSnapshot(previousSelected)
								refreshLiveCharacterRegistration()
								return gameflow.ChatResult{Accepted: true}
							}
							frames := [][]byte{
								worldproto.EncodePlayerPointChange(worldproto.PlayerPointChangePacket{
									VID:    previousSelected.VID,
									Type:   bootstrapGoldPointType,
									Amount: int32(amount),
									Value:  int32(updatedGold),
								}),
								itemproto.EncodeSafeboxMoneyChange(itemproto.SafeboxMoneyChangePacket{Money: int32(nextMoney)}),
							}
							frames, ok = commitSelectedNonPointItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
							if !ok {
								_ = persistDurableSafeboxMoney(selectedPlayer, previousMoney)
								return gameflow.ChatResult{Accepted: true}
							}
							frames = prependMerchantCloseFrame(prependExchangeCloseFrame(frames))
							return gameflow.ChatResult{Accepted: true, Frames: frames}
						}
						if slashCloseSafeboxCommand(packet.Message) {
							if !hasActiveSafeboxOpen {
								// Already-closed close attempts stay fail-closed-consume: no
								// ordinary talking-chat fallthrough and no CloseSafebox echo.
								return gameflow.ChatResult{Accepted: true}
							}
							clearPendingSafeboxPasswordChallenge()
							setActiveSafeboxOpen(0, false)
							armSafeboxReopenCooldown()
							delivery := chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeCommand, Message: "CloseSafebox"}
							return gameflow.ChatResult{Accepted: true, Delivery: &delivery}
						}
						if npcVnum, ok := slashOpenCubeCommand(packet.Message); ok {
							selectedPlayer, selectedOK := currentSelectedPlayer()
							if !selectedOK || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
								return gameflow.ChatResult{Accepted: false}
							}
							if npcVnum == 0 {
								// Recognized /open_cube with invalid/zero vnum stays
								// fail-closed-consume: no cube open command and no busy bit.
								return gameflow.ChatResult{Accepted: true}
							}
							if hasActiveCubeOpen {
								delivery := chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, Message: cubeAlreadyOpenInfoMessage}
								return gameflow.ChatResult{Accepted: true, Delivery: &delivery}
							}
							if hasActiveMerchantBuy || hasActiveSafeboxOpen || hasActiveRefineDialog || hasActiveMyShopOpen || (ownsLiveSharedWorldSession() && sharedWorld != nil && sharedWorld.hasActiveExchange(sharedWorldID)) {
								delivery := chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, Message: cubeBusyShellInfoMessage}
								return gameflow.ChatResult{Accepted: true, Delivery: &delivery}
							}
							return gameflow.ChatResult{Accepted: true, Frames: openActiveCubeOpenFrames(npcVnum)}
						}
						if slashCloseCubeCommand(packet.Message) {
							closeFrames := closeActiveCubeOpenFrames()
							return gameflow.ChatResult{Accepted: true, Frames: closeFrames}
						}
						if slashCubeRInfoCommand(packet.Message) {
							selectedPlayer, selectedOK := currentSelectedPlayer()
							if !selectedOK || selectedPlayerAtBootstrapHPFloor(selectedPlayer) || !hasActiveCubeOpen || activeCubeNPCVnum == 0 {
								// Cube closed / floor / no remembered NPC: silent fail-closed consume.
								return gameflow.ChatResult{Accepted: true}
							}
							fields := strings.Fields(strings.TrimSpace(packet.Message[1:]))
							recipes := cubestore.RecipesForNPC(runtime.cubeRecipes, activeCubeNPCVnum)
							switch len(fields) {
							case 2:
								message, ok := cubestore.FormatResultListCommand(activeCubeNPCVnum, recipes)
								if !ok {
									// Missing/empty NPC recipes or oversize list: silent fail-closed.
									return gameflow.ChatResult{Accepted: true}
								}
								return gameflow.ChatResult{Accepted: true, Frames: [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
									Type:    chatproto.ChatTypeCommand,
									Message: message,
								})}}
							case 3, 4:
								startIndex, err := strconv.ParseUint(fields[2], 10, 32)
								if err != nil {
									// Non-digit index: silent fail-closed consume.
									return gameflow.ChatResult{Accepted: true}
								}
								requestCount := uint64(1)
								if len(fields) == 4 {
									parsedCount, err := strconv.ParseUint(fields[3], 10, 32)
									if err != nil {
										// Non-digit count: silent fail-closed consume.
										return gameflow.ChatResult{Accepted: true}
									}
									requestCount = parsedCount
								}
								message, ok := cubestore.FormatMaterialInfoCommand(int(startIndex), int(requestCount), recipes)
								if !ok {
									// Past-end / empty window / missing materials / oversize: silent fail-closed.
									return gameflow.ChatResult{Accepted: true}
								}
								return gameflow.ChatResult{Accepted: true, Frames: [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
									Type:    chatproto.ChatTypeCommand,
									Message: message,
								})}}
							default:
								// Unexpected arity stays silent fail-closed consume.
								return gameflow.ChatResult{Accepted: true}
							}
						}
						if cubeIndex, invenIndex, ok := slashCubeAddCommand(packet.Message); ok {
							selectedPlayer, selectedOK := currentSelectedPlayer()
							if !selectedOK || selectedPlayerAtBootstrapHPFloor(selectedPlayer) || !hasActiveCubeOpen || activeCubeNPCVnum == 0 {
								return gameflow.ChatResult{Accepted: true}
							}
							if cubeIndex >= cubestore.CubeMaxNum {
								return gameflow.ChatResult{Accepted: true}
							}
							if _, ok := findLiveInventoryCell(selectedPlayer, invenIndex); !ok {
								return gameflow.ChatResult{Accepted: true}
							}
							for i := range activeCubeSlots {
								if activeCubeSlots[i] == invenIndex {
									activeCubeSlots[i] = cubeSlotUnbound
								}
							}
							activeCubeSlots[cubeIndex] = invenIndex
							return gameflow.ChatResult{Accepted: true, Frames: cubeInfoCommandFrames(selectedPlayer)}
						}
						if cubeIndex, ok := slashCubeDelCommand(packet.Message); ok {
							selectedPlayer, selectedOK := currentSelectedPlayer()
							if !selectedOK || selectedPlayerAtBootstrapHPFloor(selectedPlayer) || !hasActiveCubeOpen || activeCubeNPCVnum == 0 {
								return gameflow.ChatResult{Accepted: true}
							}
							if cubeIndex >= cubestore.CubeMaxNum {
								return gameflow.ChatResult{Accepted: true}
							}
							if activeCubeSlots[cubeIndex] == cubeSlotUnbound {
								return gameflow.ChatResult{Accepted: true}
							}
							activeCubeSlots[cubeIndex] = cubeSlotUnbound
							return gameflow.ChatResult{Accepted: true, Frames: cubeInfoCommandFrames(selectedPlayer)}
						}
						if slashCubeListCommand(packet.Message) {
							selectedPlayer, selectedOK := currentSelectedPlayer()
							if !selectedOK || selectedPlayerAtBootstrapHPFloor(selectedPlayer) || !hasActiveCubeOpen || activeCubeNPCVnum == 0 {
								return gameflow.ChatResult{Accepted: true}
							}
							fields := strings.Fields(strings.TrimSpace(packet.Message[1:]))
							if len(fields) != 2 {
								// Extra /cube list args stay recognized fail-closed consume.
								return gameflow.ChatResult{Accepted: true}
							}
							frames := make([][]byte, 0, cubestore.CubeMaxNum)
							for cubeIndex, invenIndex := range activeCubeSlots {
								if invenIndex == cubeSlotUnbound {
									continue
								}
								item, ok := findLiveInventoryCell(selectedPlayer, invenIndex)
								if !ok {
									continue
								}
								itemName := ""
								if template, ok := runtime.itemTemplates[item.Vnum]; ok {
									itemName = strings.TrimSpace(template.Name)
								}
								frames = append(frames, chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
									Type:    chatproto.ChatTypeInfo,
									Message: cubestore.FormatCubeListInfoMessage(uint16(cubeIndex), invenIndex, itemName),
								}))
							}
							return gameflow.ChatResult{Accepted: true, Frames: frames}
						}
						if slashCubeCancelOrCloseCommand(packet.Message) {
							closeFrames := closeActiveCubeOpenFrames()
							return gameflow.ChatResult{Accepted: true, Frames: closeFrames}
						}
						if slashCubeMakeCommand(packet.Message) {
							selectedPlayer, selectedOK := currentSelectedPlayer()
							if !selectedOK || selectedPlayerAtBootstrapHPFloor(selectedPlayer) || !hasActiveCubeOpen || activeCubeNPCVnum == 0 {
								return gameflow.ChatResult{Accepted: true}
							}
							fields := strings.Fields(strings.TrimSpace(packet.Message[1:]))
							makeAll := len(fields) == 3 && fields[2] == "all"
							if len(fields) != 2 && !makeAll {
								// Extra /cube make args stay recognized fail-closed consume.
								return gameflow.ChatResult{Accepted: true}
							}
							attemptCubeMake := func() (frames [][]byte, continueLoop bool) {
								recipes := cubestore.RecipesForNPC(runtime.cubeRecipes, activeCubeNPCVnum)
								// MatchSimpleRecipe copies the covering simple AND-list or
								// first covering OR-material group into recipe.Materials so
								// consumeBoundCubeMaterials spends only that alternative.
								recipe, matched := cubestore.MatchSimpleRecipe(recipes, boundCubeMaterials(selectedPlayer))
								if !matched {
									return [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
										Type:    chatproto.ChatTypeInfo,
										Message: cubeMakeInsufficientMaterialsInfoMessage,
									})}, false
								}
								if recipe.Percent > 100 {
									return nil, false
								}
								if recipe.Gold > 0 && selectedPlayer.LiveGold() < recipe.Gold {
									return [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
										Type:    chatproto.ChatTypeInfo,
										Message: exchangeFinalizeCheckSelfInfoMessage,
									})}, false
								}
								rewardTemplate, rewardOK := runtime.itemTemplates[recipe.Reward.Vnum]
								if !rewardOK || !itemcatalog.ValidTemplate(rewardTemplate) {
									return nil, false
								}
								if failure := selectedPlayer.ValidateCarriedItemGrant(rewardTemplate, recipe.Reward.Count); failure != "" {
									if failure == player.CarriedItemGrantFailureNoValidPlacement {
										return [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
											Type:    chatproto.ChatTypeInfo,
											Message: itemPickupInventoryFullInfoMessage,
										})}, false
									}
									return nil, false
								}
								// percent=0 is store-accepted always-fail: consume without drawing a roll.
								craftSucceeded := false
								switch {
								case recipe.Percent == 100:
									craftSucceeded = true
								case recipe.Percent > 0:
									roll, rollOK := takeCubeMakeRoll()
									if !rollOK || roll < 1 || roll > 100 {
										return nil, false
									}
									craftSucceeded = roll <= int(recipe.Percent)
								}
								previousSelected := selectedPlayer.LiveCharacter()
								previousCubeSlots := append([]uint16(nil), activeCubeSlots...)
								rollbackCubeMake := func() {
									selectedPlayer.ApplyPersistedSnapshot(previousSelected)
									refreshLiveCharacterRegistration()
									copy(activeCubeSlots, previousCubeSlots)
								}
								consumeResult, emptiedSlots, consumeOK := consumeBoundCubeMaterials(selectedPlayer, activeCubeSlots, recipe.Materials)
								if !consumeOK {
									rollbackCubeMake()
									return nil, false
								}
								for _, emptiedSlot := range emptiedSlots {
									for i := range activeCubeSlots {
										if activeCubeSlots[i] == uint16(emptiedSlot) {
											activeCubeSlots[i] = cubeSlotUnbound
										}
									}
								}
								var goldAfter uint64
								if recipe.Gold > 0 {
									updatedGold, ok := selectedPlayer.DeductLiveGold(recipe.Gold)
									if !ok {
										rollbackCubeMake()
										return nil, false
									}
									goldAfter = updatedGold
								} else {
									goldAfter = selectedPlayer.LiveGold()
								}
								materialFrames, err := carriedItemConsumeResultFrames(consumeResult, runtime.itemTemplates)
								if err != nil {
									rollbackCubeMake()
									return nil, false
								}
								frames = append([][]byte{}, materialFrames...)
								for _, change := range consumeResult.Changes {
									if !change.ItemRemoved {
										continue
									}
									quickslotFrames, ok := itemRemovalQuickslotSyncFrames(selectedPlayer, change.Slot)
									if !ok {
										rollbackCubeMake()
										return nil, false
									}
									frames = append(frames, quickslotFrames...)
								}
								if craftSucceeded {
									grant, grantOK := selectedPlayer.GrantCarriedItem(rewardTemplate, recipe.Reward.Count)
									if !grantOK {
										rollbackCubeMake()
										return nil, false
									}
									rewardFrames, err := merchantBuyResultFrames(player.MerchantBuyResult{Items: grant.Items, ItemChanges: grant.ItemChanges}, runtime.itemTemplates)
									if err != nil {
										rollbackCubeMake()
										return nil, false
									}
									frames = append(frames, rewardFrames...)
								}
								if recipe.Gold > 0 {
									if previousSelected.Gold < recipe.Gold || previousSelected.Gold-recipe.Gold != goldAfter || goldAfter > uint64(math.MaxInt32) || recipe.Gold > uint64(math.MaxInt32) {
										rollbackCubeMake()
										return nil, false
									}
									frames = append(frames, worldproto.EncodePlayerPointChange(worldproto.PlayerPointChangePacket{
										VID:    previousSelected.VID,
										Type:   bootstrapGoldPointType,
										Amount: -int32(recipe.Gold),
										Value:  int32(goldAfter),
									}))
								}
								if craftSucceeded {
									frames = append(frames, chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
										Type:    chatproto.ChatTypeCommand,
										Message: cubestore.FormatCubeSuccessCommand(recipe.Reward.Vnum, recipe.Reward.Count),
									}))
								} else {
									frames = append(frames, chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
										Type:    chatproto.ChatTypeInfo,
										Message: cubeMakeFailedInfoMessage,
									}))
									frames = append(frames, chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
										Type:    chatproto.ChatTypeCommand,
										Message: cubestore.FormatCubeFailCommand(),
									}))
								}
								frames = append(frames, cubeInfoCommandFrames(selectedPlayer)...)
								frames = prependMerchantCloseFrame(prependExchangeCloseFrame(frames))
								committed, ok := commitSelectedNonPointItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
								if !ok {
									copy(activeCubeSlots, previousCubeSlots)
									return nil, false
								}
								return committed, craftSucceeded
							}
							if !makeAll {
								frames, _ := attemptCubeMake()
								return gameflow.ChatResult{Accepted: true, Frames: frames}
							}
							var allFrames [][]byte
							for attempt := 0; attempt < int(inventory.CarriedInventorySlotCount); attempt++ {
								frames, continueLoop := attemptCubeMake()
								allFrames = append(allFrames, frames...)
								if !continueLoop {
									break
								}
							}
							return gameflow.ChatResult{Accepted: true, Frames: allFrames}
						}
						if slashCloseMyShopCommand(packet.Message) {
							closeFrames := closeActiveMyShopOpenFrames()
							return gameflow.ChatResult{Accepted: true, Frames: closeFrames}
						}
					}

					if targetVID, accepted, matched := slashPVPPresentationCommand(packet.Message); matched {
						if packet.Type != chatproto.ChatTypeTalking || !accepted {
							return gameflow.ChatResult{Accepted: false}
						}
						selectedPlayer, ok := currentSelectedPlayer()
						if !ok || !ownsLiveSharedWorldSession() || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
							return gameflow.ChatResult{Accepted: false}
						}
						selected := selectedPlayer.LiveCharacter()
						if selected.VID == 0 || selected.VID == targetVID {
							return gameflow.ChatResult{Accepted: false}
						}
						sharedWorld.mu.Lock()
						target, visible := visibleLivePlayerByVIDLocked(sharedWorld, sharedWorldID, targetVID)
						if !visible {
							sharedWorld.mu.Unlock()
							return gameflow.ChatResult{Accepted: false}
						}
						frame := combatproto.EncodeServerPVP(combatproto.ServerPVPPacket{
							SourceVID:      selected.VID,
							DestinationVID: target.Character.VID,
							Mode:           combatproto.ServerPVPModeRevenge,
						})
						if !sharedWorld.enqueueToEntityLocked(target.Entity.ID, [][]byte{frame}) {
							sharedWorld.mu.Unlock()
							return gameflow.ChatResult{Accepted: false}
						}
						for _, viewer := range sharedWorld.scopesLocked().VisibleTargets(sharedWorldID, selected) {
							if viewer.Entity.ID == target.Entity.ID || characterAtBootstrapHPFloor(viewer.Character) {
								continue
							}
							sharedWorld.enqueueToEntityLocked(viewer.Entity.ID, [][]byte{frame})
						}
						sharedWorld.mu.Unlock()
						return gameflow.ChatResult{Accepted: true, Frames: [][]byte{frame}}
					}
					if command, ok := slashGameCommand(packet.Message); ok {
						if packet.Type != chatproto.ChatTypeTalking {
							return gameflow.ChatResult{Accepted: false}
						}
						leaveSharedWorld := func() {
							if joinedSharedWorld && sharedWorldID != 0 {
								sharedWorld.Leave(sharedWorldID)
								joinedSharedWorld = false
								sharedWorldID = 0
							}
							clearPendingSafeboxPasswordChallenge()
							if hasActiveSafeboxOpen {
								setActiveSafeboxOpen(0, false)
								armSafeboxReopenCooldown()
							} else {
								setActiveSafeboxOpen(0, false)
							}
							clearActiveSafeboxItems()
							setActiveMallOpen(0, false)
							setActiveBeltOpen(false)
							setActiveRefineDialog(refineDialogPresentation{}, false)
							setActiveCubeOpen(false, 0)
						}
						switch command {
						case "quit":
							quitFrames := prependMerchantCloseFrame(prependMyShopCloseFrame(prependCubeCloseFrame(prependSafeboxCloseFrame(prependExchangeCloseFrame(nil)))))
							// Clear combat ownership before Leave so chase prune + within_radius
							// homeward re-arm still see the engagements this subject owned.
							// Abrupt close already uses clear-then-Leave; slash leave must match.
							clearActiveCombatTarget()
							leaveSharedWorld()
							hasSelected = false
							selectedPlayer = nil
							activeCharacterPosition = bootstrapCharacterPositionGeneral
							clearLiveCharacterRegistration()
							delivery := chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeCommand, Message: "quit"}
							return gameflow.ChatResult{Accepted: true, Frames: quitFrames, Delivery: &delivery}
						case "logout":
							logoutFrames := prependMerchantCloseFrame(prependMyShopCloseFrame(prependCubeCloseFrame(prependSafeboxCloseFrame(prependExchangeCloseFrame(nil)))))
							clearActiveCombatTarget()
							leaveSharedWorld()
							hasSelected = false
							selectedPlayer = nil
							activeCharacterPosition = bootstrapCharacterPositionGeneral
							clearLiveCharacterRegistration()
							return gameflow.ChatResult{Accepted: true, Frames: logoutFrames, NextPhase: session.PhaseClose}
						case "phase_select":
							phaseSelectFrames := prependMerchantCloseFrame(prependMyShopCloseFrame(prependCubeCloseFrame(prependSafeboxCloseFrame(prependExchangeCloseFrame(nil)))))
							if joinedSharedWorld && sharedWorld != nil {
								sharedWorld.resetReentryCombatMarker(sharedWorldID, activeCombatTargetVID, activeCombatTargetMarkerVID, pending)
							}
							clearActiveCombatTarget()
							leaveSharedWorld()
							hasSelected = false
							selectedPlayer = nil
							activeCharacterPosition = bootstrapCharacterPositionGeneral
							clearLiveCharacterRegistration()
							return gameflow.ChatResult{Accepted: true, Frames: phaseSelectFrames, NextPhase: session.PhaseSelect}
						case "restart_here":
							selectedPlayer, ok := currentSelectedPlayer()
							if !ok || !ownsLiveSharedWorldSession() || !selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
								return gameflow.ChatResult{Accepted: false}
							}
							previousSelected := selectedPlayer.LiveCharacter()
							if previousSelected.ID == 0 {
								return gameflow.ChatResult{Accepted: false}
							}
							restartedSelected := selectedPlayer.PersistedSnapshot()
							if restartedSelected.ID == 0 {
								return gameflow.ChatResult{Accepted: false}
							}
							recoveredHP := initialStatsForRace(restartedSelected.RaceNum).MaxHP
							if recoveredHP <= 0 {
								return gameflow.ChatResult{Accepted: false}
							}
							restartedSelected.Points[bootstrapPlayerPointValueIndex] = recoveredHP
							restartedSelected.MapIndex = previousSelected.MapIndex
							restartedSelected.X = previousSelected.X
							restartedSelected.Y = previousSelected.Y
							restartedSelected.Z = previousSelected.Z
							updatedCharacters, ok := selectedCharacterSnapshotUpdate(sessionTicket.Characters, selectedPlayer.SessionLink().CharacterIndex, restartedSelected)
							if !ok || !saveAccountSnapshot(accounts, sessionTicket.Login, sessionTicket.Empire, updatedCharacters) {
								return gameflow.ChatResult{Accepted: false}
							}
							rollbackPersistedRestartHere := func() {
								_ = saveAccountSnapshot(accounts, sessionTicket.Login, sessionTicket.Empire, sessionTicket.Characters)
							}
							runtime.flushReadyStaticActorRespawns()
							runtime.flushDueSpawnGroupReturnSteps()
							runtime.flushDueSpawnGroupHomewardSteps()
							runtime.flushDueSpawnGroupRoamSteps()
							runtime.flushPendingSpawnGroupHomewardChangeSpeed()
							runtime.flushDueSpawnGroupChaseSteps()
							runtime.flushPendingSpawnGroupChaseChangeSpeed()
							runtime.flushProximitySpawnGroupAggroAcquisition()
							bootstrapFrames, err := worldentry.BuildBootstrapFramesWithTemplates(restartedSelected, runtime.itemTemplates)
							if err != nil {
								rollbackPersistedRestartHere()
								return gameflow.ChatResult{Accepted: false}
							}
							peerRefreshFrames := encodePeerVisibilityFramesWithTemplates(restartedSelected, runtime.itemTemplates)
							if len(peerRefreshFrames) == 0 {
								rollbackPersistedRestartHere()
								return gameflow.ChatResult{Accepted: false}
							}
							sessionTicket.Characters = updatedCharacters
							selectedPlayer.ApplyPersistedSnapshot(restartedSelected)
							refreshLiveCharacterRegistration()
							restartedLive := selectedPlayer.LiveCharacter()
							sharedWorld.UpdateCharacter(sharedWorldID, restartedLive)
							sharedWorld.EnqueueToVisibleSessions(sharedWorldID, restartedLive, [][]byte{encodeCharacterDeleteFrame(previousSelected)})
							sharedWorld.EnqueueToVisibleSessions(sharedWorldID, restartedLive, peerRefreshFrames)
							activeCharacterPosition = bootstrapCharacterPositionGeneral
							clearActiveCombatTarget()
							clearPendingSafeboxPasswordChallenge()
							setActiveSafeboxOpen(0, false)
							setActiveRefineDialog(refineDialogPresentation{}, false)
							setActiveCubeOpen(false, 0)
							clearActiveMyShopOpen()
							clearActiveGuestMyShopBrowse()
							staticRefreshFrames := sharedWorld.VisibleStaticActorRefreshFrames(restartedLive)
							groundRefreshFrames := sharedWorld.VisibleGroundItemFrames(restartedLive)
							frames := append(append([][]byte(nil), bootstrapFrames...), staticRefreshFrames...)
							frames = append(frames, groundRefreshFrames...)
							return gameflow.ChatResult{Accepted: true, Frames: frames}
						case "restart_town":
							selectedPlayer, ok := currentSelectedPlayer()
							if !ok || !ownsLiveSharedWorldSession() || !selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
								return gameflow.ChatResult{Accepted: false}
							}
							restartedSelected := selectedPlayer.PersistedSnapshot()
							if restartedSelected.ID == 0 {
								return gameflow.ChatResult{Accepted: false}
							}
							recoveredHP := initialStatsForRace(restartedSelected.RaceNum).MaxHP
							if recoveredHP <= 0 {
								return gameflow.ChatResult{Accepted: false}
							}
							restartedSelected.Points[bootstrapPlayerPointValueIndex] = recoveredHP
							restartEmpire := restartedSelected.Empire
							if restartEmpire == 0 {
								restartEmpire = ticketEmpire(sessionTicket)
							}
							restartedSelected.MapIndex, restartedSelected.X, restartedSelected.Y = legacyCreatePositionForEmpire(restartEmpire)
							restartedSelected.Z = 0
							updatedCharacters, ok := selectedCharacterSnapshotUpdate(sessionTicket.Characters, selectedPlayer.SessionLink().CharacterIndex, restartedSelected)
							if !ok || !saveAccountSnapshot(accounts, sessionTicket.Login, sessionTicket.Empire, updatedCharacters) {
								return gameflow.ChatResult{Accepted: false}
							}
							rollbackPersistedTownRestart := func() {
								_ = saveAccountSnapshot(accounts, sessionTicket.Login, sessionTicket.Empire, sessionTicket.Characters)
							}
							runtime.flushReadyStaticActorRespawns()
							runtime.flushDueSpawnGroupReturnSteps()
							runtime.flushDueSpawnGroupHomewardSteps()
							runtime.flushDueSpawnGroupRoamSteps()
							runtime.flushPendingSpawnGroupHomewardChangeSpeed()
							runtime.flushDueSpawnGroupChaseSteps()
							runtime.flushPendingSpawnGroupChaseChangeSpeed()
							runtime.flushProximitySpawnGroupAggroAcquisition()
							bootstrapFrames, err := worldentry.BuildBootstrapFramesWithTemplates(restartedSelected, runtime.itemTemplates)
							if err != nil {
								rollbackPersistedTownRestart()
								return gameflow.ChatResult{Accepted: false}
							}
							_, transferFrames, ok := sharedWorld.TransferWithOriginFrames(sharedWorldID, restartedSelected)
							if !ok {
								rollbackPersistedTownRestart()
								return gameflow.ChatResult{Accepted: false}
							}
							sessionTicket.Characters = updatedCharacters
							selectedPlayer.ApplyPersistedSnapshot(restartedSelected)
							refreshLiveCharacterRegistration()
							activeCharacterPosition = bootstrapCharacterPositionGeneral
							clearActiveCombatTarget()
							clearPendingSafeboxPasswordChallenge()
							setActiveSafeboxOpen(0, false)
							setActiveRefineDialog(refineDialogPresentation{}, false)
							setActiveCubeOpen(false, 0)
							clearActiveMyShopOpen()
							clearActiveGuestMyShopBrowse()
							frames := append(append([][]byte(nil), bootstrapFrames...), transferFrames...)
							return gameflow.ChatResult{Accepted: true, Frames: frames}
						}
					}

					selectedPlayer, ok := currentSelectedPlayer()
					if !ok {
						return gameflow.ChatResult{Accepted: false}
					}
					selected := selectedPlayer.LiveCharacter()
					if selected.ID == 0 || packet.Message == "" {
						return gameflow.ChatResult{Accepted: false}
					}
					if selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
						switch packet.Type {
						case chatproto.ChatTypeTalking, chatproto.ChatTypeParty, chatproto.ChatTypeGuild, chatproto.ChatTypeShout, chatproto.ChatTypeInfo:
							return gameflow.ChatResult{Accepted: false}
						}
					}
					liveSharedWorld := ownsLiveSharedWorldSession()
					switch packet.Type {
					case chatproto.ChatTypeTalking:
						chatDelivery := ticketActorChatDeliveryPacket(selected, packet)
						if liveSharedWorld {
							sharedWorld.EnqueueToOtherSessionsInEmpireOnMap(sharedWorldID, selected, [][]byte{chatproto.EncodeChatDelivery(chatDelivery)})
						}
						return gameflow.ChatResult{Accepted: true, Delivery: &chatDelivery}
					case chatproto.ChatTypeParty:
						chatDelivery := ticketActorChatDeliveryPacket(selected, packet)
						if liveSharedWorld {
							sharedWorld.EnqueueToOtherSessions(sharedWorldID, [][]byte{chatproto.EncodeChatDelivery(chatDelivery)})
						}
						return gameflow.ChatResult{Accepted: true, Delivery: &chatDelivery}
					case chatproto.ChatTypeGuild:
						if selected.GuildID == 0 {
							return gameflow.ChatResult{Accepted: false}
						}
						chatDelivery := ticketActorChatDeliveryPacket(selected, packet)
						if liveSharedWorld {
							sharedWorld.EnqueueToOtherSessionsInGuild(sharedWorldID, selected, [][]byte{chatproto.EncodeChatDelivery(chatDelivery)})
						}
						return gameflow.ChatResult{Accepted: true, Delivery: &chatDelivery}
					case chatproto.ChatTypeShout:
						if shoutCooldown > 0 {
							now := sessionNow()
							if !nextAllowedShoutAt.IsZero() && now.Before(nextAllowedShoutAt) {
								return gameflow.ChatResult{Accepted: false}
							}
							nextAllowedShoutAt = now.Add(shoutCooldown)
						}
						chatDelivery := ticketActorChatDeliveryPacket(selected, packet)
						if liveSharedWorld {
							sharedWorld.EnqueueToOtherSessionsInEmpire(sharedWorldID, selected, [][]byte{chatproto.EncodeChatDelivery(chatDelivery)})
						}
						return gameflow.ChatResult{Accepted: true, Delivery: &chatDelivery}
					case chatproto.ChatTypeInfo:
						delivery := ticketSystemChatDeliveryPacket(packet)
						return gameflow.ChatResult{Accepted: true, Delivery: &delivery}
					default:
						return gameflow.ChatResult{Accepted: false}
					}
				},
				HandleItemUse: func(packet itemproto.ClientUsePacket) gameflow.ItemUseResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					return executeSelectedItemUse(packet.Position, true)
				},
				HandleItemUseToItem: func(packet itemproto.ClientUseToItemPacket) gameflow.ItemUseToItemResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					return executeSelectedItemUseToItem(packet.Source, packet.Target)
				},
				HandleItemRefine: func(packet itemproto.ClientRefinePacket) gameflow.ItemRefineResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					selectedPlayer, ok := currentSelectedPlayer()
					if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) || packet.Position >= uint8(inventory.CarriedInventorySlotCount) {
						return gameflow.ItemRefineResult{Accepted: false}
					}
					if packet.Type != itemproto.RefineTypeCancel && hasActiveMyShopOpen {
						return gameflow.ItemRefineResult{Accepted: false}
					}
					if packet.Type == itemproto.RefineTypeCancel {
						if !hasActiveRefineDialog {
							return gameflow.ItemRefineResult{Accepted: false}
						}
						setActiveRefineDialog(refineDialogPresentation{}, false)
						return gameflow.ItemRefineResult{Accepted: true}
					}
					if hasActiveRefineDialog && packet.Position == activeRefineDialog.Pos && packet.Type == activeRefineDialog.Type {
						busy := hasActiveMerchantBuy || hasActiveSafeboxOpen || hasActiveMyShopOpen || hasActiveCubeOpen || (ownsLiveSharedWorldSession() && sharedWorld != nil && sharedWorld.hasActiveExchange(sharedWorldID))
						if busy {
							return gameflow.ItemRefineResult{Accepted: false}
						}
						sourceTemplate, ok := runtime.resolveRuntimeItemTemplate(selectedPlayer, inventory.SlotIndex(packet.Position))
						if !ok {
							return gameflow.ItemRefineResult{Accepted: false}
						}
						resultTemplate, ok := runtime.itemTemplates[activeRefineDialog.RefineInfo.ResultVnum]
						if !ok || !itemcatalog.ValidTemplate(resultTemplate) {
							return gameflow.ItemRefineResult{Accepted: false}
						}
						failResultTemplate := itemcatalog.Template{}
						if activeRefineDialog.RefineInfo.FailResultVnum != 0 {
							failResultTemplate, ok = runtime.itemTemplates[activeRefineDialog.RefineInfo.FailResultVnum]
							if !ok || !itemcatalog.ValidTemplate(failResultTemplate) {
								return gameflow.ItemRefineResult{Accepted: false}
							}
						}
						if packet.Type == itemproto.RefineTypeScroll {
							catalystTemplate, ok := runtime.itemTemplates[itemproto.RefineScrollCatalystVnum]
							if !ok || !itemcatalog.ValidTemplate(catalystTemplate) {
								return gameflow.ItemRefineResult{Accepted: false}
							}
							sourceExclude := map[inventory.SlotIndex]struct{}{inventory.SlotIndex(packet.Position): {}}
							if !selectedPlayer.HasCarriedItemExcludingSlots(itemproto.RefineScrollCatalystVnum, sourceExclude) {
								return gameflow.ItemRefineResult{Accepted: false}
							}
						}
						previousSelected := selectedPlayer.LiveCharacter()
						switch activeRefineDialog.RefineInfo.Probability {
						case 100:
							result, ok := selectedPlayer.ApplyRefineSuccess(inventory.SlotIndex(packet.Position), packet.Type, activeRefineDialog.SourceID, activeRefineDialog.RefineInfo, sourceTemplate, resultTemplate)
							if !ok {
								return gameflow.ItemRefineResult{Accepted: false}
							}
							frames, err := refineSuccessResultFrames(previousSelected, result, runtime.itemTemplates, packet.Type)
							if err != nil {
								selectedPlayer.ApplyPersistedSnapshot(previousSelected)
								return gameflow.ItemRefineResult{Accepted: false}
							}
							var materialQuickslotFrames [][]byte
							for _, change := range result.MaterialChanges {
								if !change.ItemRemoved {
									continue
								}
								quickslotFrames, ok := itemRemovalQuickslotSyncFrames(selectedPlayer, change.Slot)
								if !ok {
									selectedPlayer.ApplyPersistedSnapshot(previousSelected)
									return gameflow.ItemRefineResult{Accepted: false}
								}
								materialQuickslotFrames = append(materialQuickslotFrames, quickslotFrames...)
							}
							if len(materialQuickslotFrames) > 0 {
								insertAt := len(result.MaterialChanges)
								frames = append(frames[:insertAt], append(materialQuickslotFrames, frames[insertAt:]...)...)
							}
							catalystFrames, ok := consumeRefineConfirmCatalyst(selectedPlayer, previousSelected, packet.Type, inventory.SlotIndex(packet.Position), runtime.itemTemplates)
							if !ok {
								return gameflow.ItemRefineResult{Accepted: false}
							}
							if len(catalystFrames) > 0 {
								insertAt := len(result.MaterialChanges) + len(materialQuickslotFrames)
								frames = append(frames[:insertAt], append(catalystFrames, frames[insertAt:]...)...)
							}
							committed, ok := commitSelectedNonPointItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
							if !ok {
								return gameflow.ItemRefineResult{Accepted: false}
							}
							setActiveRefineDialog(refineDialogPresentation{}, false)
							return gameflow.ItemRefineResult{Accepted: true, Frames: committed}
						case 0:
							result, ok := selectedPlayer.ApplyRefineDestroyFailure(inventory.SlotIndex(packet.Position), packet.Type, activeRefineDialog.SourceID, activeRefineDialog.RefineInfo, sourceTemplate, resultTemplate)
							if !ok {
								return gameflow.ItemRefineResult{Accepted: false}
							}
							frames, err := refineDestroyFailureResultFrames(previousSelected, result, runtime.itemTemplates, packet.Type)
							if err != nil {
								selectedPlayer.ApplyPersistedSnapshot(previousSelected)
								return gameflow.ItemRefineResult{Accepted: false}
							}
							var materialQuickslotFrames [][]byte
							for _, change := range result.MaterialChanges {
								if !change.ItemRemoved {
									continue
								}
								quickslotFrames, ok := itemRemovalQuickslotSyncFrames(selectedPlayer, change.Slot)
								if !ok {
									selectedPlayer.ApplyPersistedSnapshot(previousSelected)
									return gameflow.ItemRefineResult{Accepted: false}
								}
								materialQuickslotFrames = append(materialQuickslotFrames, quickslotFrames...)
							}
							if len(materialQuickslotFrames) > 0 {
								insertAt := len(result.MaterialChanges)
								frames = append(frames[:insertAt], append(materialQuickslotFrames, frames[insertAt:]...)...)
							}
							catalystFrames, ok := consumeRefineConfirmCatalyst(selectedPlayer, previousSelected, packet.Type, inventory.SlotIndex(packet.Position), runtime.itemTemplates)
							if !ok {
								return gameflow.ItemRefineResult{Accepted: false}
							}
							if len(catalystFrames) > 0 {
								insertAt := len(result.MaterialChanges) + len(materialQuickslotFrames)
								frames = append(frames[:insertAt], append(catalystFrames, frames[insertAt:]...)...)
							}
							sourceQuickslotFrames, ok := itemRemovalQuickslotSyncFrames(selectedPlayer, result.SourceSlot)
							if !ok {
								selectedPlayer.ApplyPersistedSnapshot(previousSelected)
								return gameflow.ItemRefineResult{Accepted: false}
							}
							if len(sourceQuickslotFrames) > 0 {
								insertAt := len(result.MaterialChanges) + len(materialQuickslotFrames) + len(catalystFrames) + 1
								frames = append(frames[:insertAt], append(sourceQuickslotFrames, frames[insertAt:]...)...)
							}
							committed, ok := commitSelectedNonPointItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
							if !ok {
								return gameflow.ItemRefineResult{Accepted: false}
							}
							setActiveRefineDialog(refineDialogPresentation{}, false)
							return gameflow.ItemRefineResult{Accepted: true, Frames: committed}
						default:
							if activeRefineDialog.RefineInfo.Probability < 1 || activeRefineDialog.RefineInfo.Probability > 99 {
								return gameflow.ItemRefineResult{Accepted: false}
							}
							roll, ok := takeRefineConfirmRoll()
							if !ok {
								return gameflow.ItemRefineResult{Accepted: false}
							}
							outcome, ok := selectedPlayer.ApplyRefineWithRoll(inventory.SlotIndex(packet.Position), packet.Type, activeRefineDialog.SourceID, activeRefineDialog.RefineInfo, sourceTemplate, resultTemplate, failResultTemplate, roll)
							if !ok {
								return gameflow.ItemRefineResult{Accepted: false}
							}
							if outcome.Succeeded {
								result := outcome.Success
								frames, err := refineSuccessResultFrames(previousSelected, result, runtime.itemTemplates, packet.Type)
								if err != nil {
									selectedPlayer.ApplyPersistedSnapshot(previousSelected)
									return gameflow.ItemRefineResult{Accepted: false}
								}
								var materialQuickslotFrames [][]byte
								for _, change := range result.MaterialChanges {
									if !change.ItemRemoved {
										continue
									}
									quickslotFrames, ok := itemRemovalQuickslotSyncFrames(selectedPlayer, change.Slot)
									if !ok {
										selectedPlayer.ApplyPersistedSnapshot(previousSelected)
										return gameflow.ItemRefineResult{Accepted: false}
									}
									materialQuickslotFrames = append(materialQuickslotFrames, quickslotFrames...)
								}
								if len(materialQuickslotFrames) > 0 {
									insertAt := len(result.MaterialChanges)
									frames = append(frames[:insertAt], append(materialQuickslotFrames, frames[insertAt:]...)...)
								}
								catalystFrames, ok := consumeRefineConfirmCatalyst(selectedPlayer, previousSelected, packet.Type, inventory.SlotIndex(packet.Position), runtime.itemTemplates)
								if !ok {
									return gameflow.ItemRefineResult{Accepted: false}
								}
								if len(catalystFrames) > 0 {
									insertAt := len(result.MaterialChanges) + len(materialQuickslotFrames)
									frames = append(frames[:insertAt], append(catalystFrames, frames[insertAt:]...)...)
								}
								committed, ok := commitSelectedNonPointItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
								if !ok {
									return gameflow.ItemRefineResult{Accepted: false}
								}
								setActiveRefineDialog(refineDialogPresentation{}, false)
								return gameflow.ItemRefineResult{Accepted: true, Frames: committed}
							}
							if outcome.Kept {
								result := outcome.Keep
								frames, err := refineKeepFailureResultFrames(previousSelected, result, runtime.itemTemplates, packet.Type)
								if err != nil {
									selectedPlayer.ApplyPersistedSnapshot(previousSelected)
									return gameflow.ItemRefineResult{Accepted: false}
								}
								var materialQuickslotFrames [][]byte
								for _, change := range result.MaterialChanges {
									if !change.ItemRemoved {
										continue
									}
									quickslotFrames, ok := itemRemovalQuickslotSyncFrames(selectedPlayer, change.Slot)
									if !ok {
										selectedPlayer.ApplyPersistedSnapshot(previousSelected)
										return gameflow.ItemRefineResult{Accepted: false}
									}
									materialQuickslotFrames = append(materialQuickslotFrames, quickslotFrames...)
								}
								if len(materialQuickslotFrames) > 0 {
									insertAt := len(result.MaterialChanges)
									frames = append(frames[:insertAt], append(materialQuickslotFrames, frames[insertAt:]...)...)
								}
								catalystFrames, ok := consumeRefineConfirmCatalyst(selectedPlayer, previousSelected, packet.Type, inventory.SlotIndex(packet.Position), runtime.itemTemplates)
								if !ok {
									return gameflow.ItemRefineResult{Accepted: false}
								}
								if len(catalystFrames) > 0 {
									insertAt := len(result.MaterialChanges) + len(materialQuickslotFrames)
									frames = append(frames[:insertAt], append(catalystFrames, frames[insertAt:]...)...)
								}
								committed, ok := commitSelectedNonPointItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
								if !ok {
									return gameflow.ItemRefineResult{Accepted: false}
								}
								setActiveRefineDialog(refineDialogPresentation{}, false)
								return gameflow.ItemRefineResult{Accepted: true, Frames: committed}
							}
							if outcome.Downgraded {
								result := outcome.Downgrade
								frames, err := refineDowngradeFailureResultFrames(previousSelected, result, runtime.itemTemplates, packet.Type)
								if err != nil {
									selectedPlayer.ApplyPersistedSnapshot(previousSelected)
									return gameflow.ItemRefineResult{Accepted: false}
								}
								var materialQuickslotFrames [][]byte
								for _, change := range result.MaterialChanges {
									if !change.ItemRemoved {
										continue
									}
									quickslotFrames, ok := itemRemovalQuickslotSyncFrames(selectedPlayer, change.Slot)
									if !ok {
										selectedPlayer.ApplyPersistedSnapshot(previousSelected)
										return gameflow.ItemRefineResult{Accepted: false}
									}
									materialQuickslotFrames = append(materialQuickslotFrames, quickslotFrames...)
								}
								if len(materialQuickslotFrames) > 0 {
									insertAt := len(result.MaterialChanges)
									frames = append(frames[:insertAt], append(materialQuickslotFrames, frames[insertAt:]...)...)
								}
								catalystFrames, ok := consumeRefineConfirmCatalyst(selectedPlayer, previousSelected, packet.Type, inventory.SlotIndex(packet.Position), runtime.itemTemplates)
								if !ok {
									return gameflow.ItemRefineResult{Accepted: false}
								}
								if len(catalystFrames) > 0 {
									insertAt := len(result.MaterialChanges) + len(materialQuickslotFrames)
									frames = append(frames[:insertAt], append(catalystFrames, frames[insertAt:]...)...)
								}
								committed, ok := commitSelectedNonPointItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
								if !ok {
									return gameflow.ItemRefineResult{Accepted: false}
								}
								setActiveRefineDialog(refineDialogPresentation{}, false)
								return gameflow.ItemRefineResult{Accepted: true, Frames: committed}
							}
							if !outcome.Destroyed {
								selectedPlayer.ApplyPersistedSnapshot(previousSelected)
								return gameflow.ItemRefineResult{Accepted: false}
							}
							result := outcome.Destroy
							frames, err := refineDestroyFailureResultFrames(previousSelected, result, runtime.itemTemplates, packet.Type)
							if err != nil {
								selectedPlayer.ApplyPersistedSnapshot(previousSelected)
								return gameflow.ItemRefineResult{Accepted: false}
							}
							var materialQuickslotFrames [][]byte
							for _, change := range result.MaterialChanges {
								if !change.ItemRemoved {
									continue
								}
								quickslotFrames, ok := itemRemovalQuickslotSyncFrames(selectedPlayer, change.Slot)
								if !ok {
									selectedPlayer.ApplyPersistedSnapshot(previousSelected)
									return gameflow.ItemRefineResult{Accepted: false}
								}
								materialQuickslotFrames = append(materialQuickslotFrames, quickslotFrames...)
							}
							if len(materialQuickslotFrames) > 0 {
								insertAt := len(result.MaterialChanges)
								frames = append(frames[:insertAt], append(materialQuickslotFrames, frames[insertAt:]...)...)
							}
							catalystFrames, ok := consumeRefineConfirmCatalyst(selectedPlayer, previousSelected, packet.Type, inventory.SlotIndex(packet.Position), runtime.itemTemplates)
							if !ok {
								return gameflow.ItemRefineResult{Accepted: false}
							}
							if len(catalystFrames) > 0 {
								insertAt := len(result.MaterialChanges) + len(materialQuickslotFrames)
								frames = append(frames[:insertAt], append(catalystFrames, frames[insertAt:]...)...)
							}
							sourceQuickslotFrames, ok := itemRemovalQuickslotSyncFrames(selectedPlayer, result.SourceSlot)
							if !ok {
								selectedPlayer.ApplyPersistedSnapshot(previousSelected)
								return gameflow.ItemRefineResult{Accepted: false}
							}
							if len(sourceQuickslotFrames) > 0 {
								insertAt := len(result.MaterialChanges) + len(materialQuickslotFrames) + len(catalystFrames) + 1
								frames = append(frames[:insertAt], append(sourceQuickslotFrames, frames[insertAt:]...)...)
							}
							committed, ok := commitSelectedNonPointItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
							if !ok {
								return gameflow.ItemRefineResult{Accepted: false}
							}
							setActiveRefineDialog(refineDialogPresentation{}, false)
							return gameflow.ItemRefineResult{Accepted: true, Frames: committed}
						}
					}
					template, ok := runtime.resolveRuntimeItemTemplate(selectedPlayer, inventory.SlotIndex(packet.Position))
					if !ok {
						return gameflow.ItemRefineResult{Accepted: false}
					}
					if message, ok := selectedPlayer.RefineRejectText(inventory.SlotIndex(packet.Position), template); ok {
						frames := [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: message})}
						frames = prependMerchantCloseFrame(prependExchangeCloseFrame(frames))
						return gameflow.ItemRefineResult{Accepted: true, Frames: frames}
					}
					if info, ok := selectedPlayer.RefineInformation(inventory.SlotIndex(packet.Position), packet.Type, template); ok {
						frame, err := refineInformationFrame(info)
						if err != nil {
							return gameflow.ItemRefineResult{Accepted: false}
						}
						sourceItem, ok := refineDialogSourceItem(selectedPlayer, inventory.SlotIndex(packet.Position), info.SourceVnum)
						if !ok {
							return gameflow.ItemRefineResult{Accepted: false}
						}
						activeRefineDialogPresentation := refineDialogPresentation{
							Pos:        packet.Position,
							Type:       packet.Type,
							SourceID:   sourceItem.ID,
							SourceVnum: sourceItem.Vnum,
							Cell:       inventory.SlotIndex(packet.Position),
							RefineInfo: itemcatalog.RefineInfo{
								ResultVnum:  info.ResultVnum,
								Cost:        info.Cost,
								Probability: info.Probability,
								KeepOnFail:  template.RefineInfo != nil && template.RefineInfo.KeepOnFail,
								FailResultVnum: func() uint32 {
									if template.RefineInfo == nil {
										return 0
									}
									return template.RefineInfo.FailResultVnum
								}(),
								Materials: append([]itemcatalog.RefineMaterial(nil), info.Materials...),
							},
						}
						setActiveRefineDialog(activeRefineDialogPresentation, true)
						frames := prependMerchantCloseFrame(prependExchangeCloseFrame([][]byte{frame}))
						return gameflow.ItemRefineResult{Accepted: true, Frames: frames}
					}
					return gameflow.ItemRefineResult{Accepted: false}
				},
				HandleSafeboxCheckin: func(packet itemproto.ClientSafeboxCheckinPacket) gameflow.SafeboxCheckinResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					selectedPlayer, ok := currentSelectedPlayer()
					if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) || packet.Position.WindowType != itemproto.WindowInventory || packet.Position.Cell >= itemproto.InventoryMaxCell {
						return gameflow.SafeboxCheckinResult{Accepted: false}
					}
					if hasActiveMyShopOpen {
						return gameflow.SafeboxCheckinResult{Accepted: false}
					}
					template, ok := runtime.resolveRuntimeItemTemplate(selectedPlayer, inventory.SlotIndex(packet.Position.Cell))
					if !ok {
						return gameflow.SafeboxCheckinResult{Accepted: false}
					}
					if message, ok := selectedPlayer.SafeboxCheckinRejectText(inventory.SlotIndex(packet.Position.Cell), template); ok {
						frames := [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: message})}
						frames = prependMerchantCloseFrame(prependExchangeCloseFrame(frames))
						return gameflow.SafeboxCheckinResult{Accepted: true, Frames: frames}
					}
					if template.AntiSave {
						return gameflow.SafeboxCheckinResult{Accepted: false}
					}
					if !hasActiveSafeboxOpen {
						return gameflow.SafeboxCheckinResult{Accepted: false}
					}
					capacity := bootstrapSafeboxCapacity(activeSafeboxSize)
					if capacity == 0 || packet.SafeSlot >= capacity {
						return gameflow.SafeboxCheckinResult{Accepted: false}
					}
					if _, occupied := activeSafeboxItems[packet.SafeSlot]; occupied {
						return gameflow.SafeboxCheckinResult{Accepted: false}
					}
					slot := inventory.SlotIndex(packet.Position.Cell)
					if exchangeDisplaysCarriedSlot(slot) {
						return gameflow.SafeboxCheckinResult{Accepted: false}
					}
					previousSelected := selectedPlayer.LiveCharacter()
					checkin, ok := selectedPlayer.SafeboxCheckinItem(slot, template)
					if !ok {
						return gameflow.SafeboxCheckinResult{Accepted: false}
					}
					checkin.Item, ok = safeboxCheckinItemForStorage(selectedPlayer, checkin.Item, activeSafeboxItems)
					if !ok {
						selectedPlayer.ApplyPersistedSnapshot(previousSelected)
						refreshLiveCharacterRegistration()
						return gameflow.SafeboxCheckinResult{Accepted: false}
					}
					safeboxFrame, err := encodeBootstrapSafeboxSetFrame(itemproto.Position{WindowType: itemproto.WindowSafebox, Cell: uint16(packet.SafeSlot)}, checkin.Item, runtime.itemTemplates)
					if err != nil {
						selectedPlayer.ApplyPersistedSnapshot(previousSelected)
						refreshLiveCharacterRegistration()
						return gameflow.SafeboxCheckinResult{Accepted: false}
					}
					frames := [][]byte{itemproto.EncodeDel(itemproto.DelPacket{Position: itemproto.InventoryPosition(uint16(slot))})}
					quickslotFrames, ok := itemRemovalQuickslotSyncFrames(selectedPlayer, slot)
					if !ok {
						selectedPlayer.ApplyPersistedSnapshot(previousSelected)
						refreshLiveCharacterRegistration()
						return gameflow.SafeboxCheckinResult{Accepted: false}
					}
					frames = append(frames, quickslotFrames...)
					frames = append(frames, safeboxFrame)
					previousSafeboxItems := cloneActiveSafeboxItems()
					activeSafeboxItems[packet.SafeSlot] = checkin.Item
					if err := persistActiveSafeboxCells(selectedPlayer); err != nil {
						selectedPlayer.ApplyPersistedSnapshot(previousSelected)
						refreshLiveCharacterRegistration()
						activeSafeboxItems = previousSafeboxItems
						_ = persistActiveSafeboxCells(selectedPlayer)
						return gameflow.SafeboxCheckinResult{Accepted: false}
					}
					frames, ok = commitSelectedNonPointItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
					if !ok {
						activeSafeboxItems = previousSafeboxItems
						_ = persistActiveSafeboxCells(selectedPlayer)
						return gameflow.SafeboxCheckinResult{Accepted: false}
					}
					frames = prependMerchantCloseFrame(prependExchangeCloseFrame(frames))
					return gameflow.SafeboxCheckinResult{Accepted: true, Frames: frames}
				},
				HandleSafeboxCheckout: func(packet itemproto.ClientSafeboxCheckoutPacket) gameflow.SafeboxCheckoutResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					selectedPlayer, ok := currentSelectedPlayer()
					if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) || !hasActiveSafeboxOpen || packet.Position.WindowType != itemproto.WindowInventory || packet.Position.Cell >= itemproto.InventoryMaxCell {
						return gameflow.SafeboxCheckoutResult{Accepted: false}
					}
					if hasActiveMyShopOpen {
						return gameflow.SafeboxCheckoutResult{Accepted: false}
					}
					capacity := bootstrapSafeboxCapacity(activeSafeboxSize)
					if capacity == 0 || packet.SafeSlot >= capacity {
						return gameflow.SafeboxCheckoutResult{Accepted: false}
					}
					safeboxItem, occupied := activeSafeboxItems[packet.SafeSlot]
					if !occupied {
						return gameflow.SafeboxCheckoutResult{Accepted: false}
					}
					template, ok := runtime.itemTemplates[safeboxItem.Vnum]
					if !ok || !itemcatalog.ValidTemplate(template) || safeboxItem.Vnum != template.Vnum || safeboxItem.Count == 0 || safeboxItem.Count > template.MaxCount {
						return gameflow.SafeboxCheckoutResult{Accepted: false}
					}
					destination := inventory.SlotIndex(packet.Position.Cell)
					if exchangeDisplaysCarriedSlot(destination) {
						return gameflow.SafeboxCheckoutResult{Accepted: false}
					}
					previousSelected := selectedPlayer.LiveCharacter()
					checkout, ok := selectedPlayer.SafeboxCheckoutItem(destination, storageCheckoutItemForReceiver(selectedPlayer, destination, safeboxItem, activeSafeboxItems), template)
					if !ok {
						return gameflow.SafeboxCheckoutResult{Accepted: false}
					}
					frames := [][]byte{itemproto.EncodeSafeboxDel(itemproto.DelPacket{Position: itemproto.Position{WindowType: itemproto.WindowSafebox, Cell: uint16(packet.SafeSlot)}})}
					if checkout.Merged {
						updateFrame, err := encodeInventoryItemUpdateFrameWithTemplates(checkout.Item, runtime.itemTemplates)
						if err != nil {
							selectedPlayer.ApplyPersistedSnapshot(previousSelected)
							refreshLiveCharacterRegistration()
							return gameflow.SafeboxCheckoutResult{Accepted: false}
						}
						frames = append(frames, updateFrame)
					} else {
						setFrame, err := encodeBootstrapItemFrameWithTemplates(itemproto.InventoryPosition(uint16(checkout.Item.Slot)), checkout.Item, runtime.itemTemplates)
						if err != nil {
							selectedPlayer.ApplyPersistedSnapshot(previousSelected)
							refreshLiveCharacterRegistration()
							return gameflow.SafeboxCheckoutResult{Accepted: false}
						}
						frames = append(frames, setFrame)
					}
					previousSafeboxItems := cloneActiveSafeboxItems()
					delete(activeSafeboxItems, packet.SafeSlot)
					if err := persistActiveSafeboxCells(selectedPlayer); err != nil {
						selectedPlayer.ApplyPersistedSnapshot(previousSelected)
						refreshLiveCharacterRegistration()
						activeSafeboxItems = previousSafeboxItems
						_ = persistActiveSafeboxCells(selectedPlayer)
						return gameflow.SafeboxCheckoutResult{Accepted: false}
					}
					frames, ok = commitSelectedNonPointItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
					if !ok {
						activeSafeboxItems = previousSafeboxItems
						_ = persistActiveSafeboxCells(selectedPlayer)
						return gameflow.SafeboxCheckoutResult{Accepted: false}
					}
					frames = prependMerchantCloseFrame(prependExchangeCloseFrame(frames))
					return gameflow.SafeboxCheckoutResult{Accepted: true, Frames: frames}
				},
				HandleSafeboxItemMove: func(packet itemproto.ClientSafeboxItemMovePacket) gameflow.SafeboxItemMoveResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					selectedPlayer, ok := currentSelectedPlayer()
					if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) || !hasActiveSafeboxOpen {
						return gameflow.SafeboxItemMoveResult{Accepted: false}
					}
					if hasActiveMyShopOpen {
						return gameflow.SafeboxItemMoveResult{Accepted: false}
					}
					if !acceptedSafeboxItemMoveWindow(packet.Source.WindowType) || !acceptedSafeboxItemMoveWindow(packet.Destination.WindowType) {
						return gameflow.SafeboxItemMoveResult{Accepted: false}
					}
					if packet.Source.Cell > 0xff || packet.Destination.Cell > 0xff {
						return gameflow.SafeboxItemMoveResult{Accepted: false}
					}
					sourceSlot := uint8(packet.Source.Cell)
					destinationSlot := uint8(packet.Destination.Cell)
					if sourceSlot == destinationSlot {
						return gameflow.SafeboxItemMoveResult{Accepted: false}
					}
					capacity := bootstrapSafeboxCapacity(activeSafeboxSize)
					if capacity == 0 || sourceSlot >= capacity || destinationSlot >= capacity {
						return gameflow.SafeboxItemMoveResult{Accepted: false}
					}
					sourceItem, occupied := activeSafeboxItems[sourceSlot]
					if !occupied {
						return gameflow.SafeboxItemMoveResult{Accepted: false}
					}
					template, ok := runtime.itemTemplates[sourceItem.Vnum]
					if !ok || !itemcatalog.ValidTemplate(template) || sourceItem.Vnum != template.Vnum || sourceItem.Count == 0 || sourceItem.Count > template.MaxCount {
						return gameflow.SafeboxItemMoveResult{Accepted: false}
					}
					if sourceItem.Equipped || sourceItem.Locked {
						return gameflow.SafeboxItemMoveResult{Accepted: false}
					}
					if err := sourceItem.Validate(); err != nil {
						return gameflow.SafeboxItemMoveResult{Accepted: false}
					}
					moveCount := sourceItem.Count
					if packet.Count != 0 {
						moveCount = uint16(packet.Count)
					}
					if moveCount == 0 || moveCount > sourceItem.Count {
						return gameflow.SafeboxItemMoveResult{Accepted: false}
					}
					wholeStack := moveCount == sourceItem.Count

					destinationItem, destinationOccupied := activeSafeboxItems[destinationSlot]
					if wholeStack {
						var resultItem inventory.ItemInstance
						if !destinationOccupied {
							var ok bool
							resultItem, ok = safeboxWholeStackRelocateItem(sourceItem, inventory.SlotIndex(destinationSlot))
							if !ok {
								return gameflow.SafeboxItemMoveResult{Accepted: false}
							}
						} else {
							if destinationItem.Equipped || destinationItem.Locked || destinationItem.Vnum != sourceItem.Vnum || destinationItem.Count == 0 || destinationItem.Count > template.MaxCount {
								return gameflow.SafeboxItemMoveResult{Accepted: false}
							}
							if err := destinationItem.Validate(); err != nil {
								return gameflow.SafeboxItemMoveResult{Accepted: false}
							}
							if uint32(destinationItem.Count)+uint32(sourceItem.Count) > uint32(template.MaxCount) {
								return gameflow.SafeboxItemMoveResult{Accepted: false}
							}
							resultItem = destinationItem
							resultItem.Count += sourceItem.Count
							if err := resultItem.Validate(); err != nil {
								return gameflow.SafeboxItemMoveResult{Accepted: false}
							}
						}

						setFrame, err := encodeBootstrapSafeboxSetFrame(itemproto.Position{WindowType: itemproto.WindowSafebox, Cell: uint16(destinationSlot)}, resultItem, runtime.itemTemplates)
						if err != nil {
							return gameflow.SafeboxItemMoveResult{Accepted: false}
						}
						frames := [][]byte{
							itemproto.EncodeSafeboxDel(itemproto.DelPacket{Position: itemproto.Position{WindowType: itemproto.WindowSafebox, Cell: uint16(sourceSlot)}}),
							setFrame,
						}
						previousSafeboxItems := cloneActiveSafeboxItems()
						delete(activeSafeboxItems, sourceSlot)
						activeSafeboxItems[destinationSlot] = resultItem
						if err := persistActiveSafeboxCells(selectedPlayer); err != nil {
							activeSafeboxItems = previousSafeboxItems
							return gameflow.SafeboxItemMoveResult{Accepted: false}
						}
						frames = prependMerchantCloseFrame(prependExchangeCloseFrame(frames))
						return gameflow.SafeboxItemMoveResult{Accepted: true, Frames: frames}
					}

					var sourceRemainder inventory.ItemInstance
					var resultItem inventory.ItemInstance
					if !destinationOccupied {
						var ok bool
						sourceRemainder, ok = safeboxPartialSplitRemainderItem(sourceItem, moveCount)
						if !ok {
							return gameflow.SafeboxItemMoveResult{Accepted: false}
						}
						nextID := nextSafeboxSplitItemID(selectedPlayer, activeSafeboxItems)
						if nextID == 0 {
							return gameflow.SafeboxItemMoveResult{Accepted: false}
						}
						resultItem, ok = safeboxPartialSplitDestinationItem(sourceItem, nextID, moveCount, inventory.SlotIndex(destinationSlot))
						if !ok {
							return gameflow.SafeboxItemMoveResult{Accepted: false}
						}
					} else {
						var ok bool
						sourceRemainder, ok = safeboxPartialMergeRemainderItem(sourceItem, moveCount)
						if !ok {
							return gameflow.SafeboxItemMoveResult{Accepted: false}
						}
						if destinationItem.Equipped || destinationItem.Locked || destinationItem.Vnum != sourceItem.Vnum || destinationItem.Count == 0 || destinationItem.Count > template.MaxCount {
							return gameflow.SafeboxItemMoveResult{Accepted: false}
						}
						if err := destinationItem.Validate(); err != nil {
							return gameflow.SafeboxItemMoveResult{Accepted: false}
						}
						if uint32(destinationItem.Count)+uint32(moveCount) > uint32(template.MaxCount) {
							return gameflow.SafeboxItemMoveResult{Accepted: false}
						}
						resultItem = destinationItem
						resultItem.Count += moveCount
						if err := resultItem.Validate(); err != nil {
							return gameflow.SafeboxItemMoveResult{Accepted: false}
						}
					}

					sourceFrame, err := encodeBootstrapSafeboxSetFrame(itemproto.Position{WindowType: itemproto.WindowSafebox, Cell: uint16(sourceSlot)}, sourceRemainder, runtime.itemTemplates)
					if err != nil {
						return gameflow.SafeboxItemMoveResult{Accepted: false}
					}
					destinationFrame, err := encodeBootstrapSafeboxSetFrame(itemproto.Position{WindowType: itemproto.WindowSafebox, Cell: uint16(destinationSlot)}, resultItem, runtime.itemTemplates)
					if err != nil {
						return gameflow.SafeboxItemMoveResult{Accepted: false}
					}
					frames := [][]byte{sourceFrame, destinationFrame}
					previousSafeboxItems := cloneActiveSafeboxItems()
					activeSafeboxItems[sourceSlot] = sourceRemainder
					activeSafeboxItems[destinationSlot] = resultItem
					if err := persistActiveSafeboxCells(selectedPlayer); err != nil {
						activeSafeboxItems = previousSafeboxItems
						return gameflow.SafeboxItemMoveResult{Accepted: false}
					}
					frames = prependMerchantCloseFrame(prependExchangeCloseFrame(frames))
					return gameflow.SafeboxItemMoveResult{Accepted: true, Frames: frames}
				},
				HandleMallCheckout: func(packet itemproto.ClientMallCheckoutPacket) gameflow.MallCheckoutResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					selectedPlayer, ok := currentSelectedPlayer()
					if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) || !hasActiveMallOpen || packet.Position.WindowType != itemproto.WindowInventory || packet.Position.Cell >= itemproto.InventoryMaxCell {
						return gameflow.MallCheckoutResult{Accepted: false}
					}
					if hasActiveMyShopOpen {
						return gameflow.MallCheckoutResult{Accepted: false}
					}
					capacity := bootstrapMallCapacity(activeMallSize)
					if capacity == 0 || packet.MallSlot >= capacity {
						return gameflow.MallCheckoutResult{Accepted: false}
					}
					mallItem, occupied := activeMallItems[packet.MallSlot]
					if !occupied {
						return gameflow.MallCheckoutResult{Accepted: false}
					}
					template, ok := runtime.itemTemplates[mallItem.Vnum]
					if !ok || !itemcatalog.ValidTemplate(template) || mallItem.Vnum != template.Vnum || mallItem.Count == 0 || mallItem.Count > template.MaxCount {
						return gameflow.MallCheckoutResult{Accepted: false}
					}
					destination := inventory.SlotIndex(packet.Position.Cell)
					if exchangeDisplaysCarriedSlot(destination) {
						return gameflow.MallCheckoutResult{Accepted: false}
					}
					previousSelected := selectedPlayer.LiveCharacter()
					checkout, ok := selectedPlayer.SafeboxCheckoutItem(destination, storageCheckoutItemForReceiver(selectedPlayer, destination, mallItem, activeMallItems), template)
					if !ok {
						return gameflow.MallCheckoutResult{Accepted: false}
					}
					frames := [][]byte{itemproto.EncodeMallDel(itemproto.DelPacket{Position: itemproto.Position{WindowType: itemproto.WindowMall, Cell: uint16(packet.MallSlot)}})}
					if checkout.Merged {
						updateFrame, err := encodeInventoryItemUpdateFrameWithTemplates(checkout.Item, runtime.itemTemplates)
						if err != nil {
							selectedPlayer.ApplyPersistedSnapshot(previousSelected)
							refreshLiveCharacterRegistration()
							return gameflow.MallCheckoutResult{Accepted: false}
						}
						frames = append(frames, updateFrame)
					} else {
						setFrame, err := encodeBootstrapItemFrameWithTemplates(itemproto.InventoryPosition(uint16(checkout.Item.Slot)), checkout.Item, runtime.itemTemplates)
						if err != nil {
							selectedPlayer.ApplyPersistedSnapshot(previousSelected)
							refreshLiveCharacterRegistration()
							return gameflow.MallCheckoutResult{Accepted: false}
						}
						frames = append(frames, setFrame)
					}
					previousMallItems := cloneActiveMallItems()
					delete(activeMallItems, packet.MallSlot)
					if err := persistActiveMallCells(selectedPlayer); err != nil {
						selectedPlayer.ApplyPersistedSnapshot(previousSelected)
						refreshLiveCharacterRegistration()
						activeMallItems = previousMallItems
						_ = persistActiveMallCells(selectedPlayer)
						return gameflow.MallCheckoutResult{Accepted: false}
					}
					frames, ok = commitSelectedNonPointItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
					if !ok {
						activeMallItems = previousMallItems
						_ = persistActiveMallCells(selectedPlayer)
						return gameflow.MallCheckoutResult{Accepted: false}
					}
					return gameflow.MallCheckoutResult{Accepted: true, Frames: frames}
				},
				HandleItemDrop: func(packet itemproto.ClientDropPacket) gameflow.ItemDropResult {
					stateMu.Lock()
					defer stateMu.Unlock()
					if packet.Elk != 0 {
						frames, accepted := executeSelectedGoldDrop(packet.Elk)
						return gameflow.ItemDropResult{Accepted: accepted, Frames: frames}
					}
					if packet.Position.WindowType != itemproto.WindowInventory {
						return gameflow.ItemDropResult{Accepted: false}
					}
					frames, accepted := executeSelectedItemDrop(packet.Position.Cell, 0)
					return gameflow.ItemDropResult{Accepted: accepted, Frames: frames}
				},
				HandleItemDrop2: func(packet itemproto.ClientDrop2Packet) gameflow.ItemDrop2Result {
					stateMu.Lock()
					defer stateMu.Unlock()
					if packet.Gold != 0 {
						frames, accepted := executeSelectedGoldDrop(packet.Gold)
						return gameflow.ItemDrop2Result{Accepted: accepted, Frames: frames}
					}
					if packet.Position.WindowType != itemproto.WindowInventory {
						return gameflow.ItemDrop2Result{Accepted: false}
					}
					frames, accepted := executeSelectedItemDrop(packet.Position.Cell, uint16(packet.Count))
					return gameflow.ItemDrop2Result{Accepted: accepted, Frames: frames}
				},
				HandleItemMove: func(packet itemproto.ClientMovePacket) gameflow.ItemMoveResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					if hasActiveMyShopOpen {
						return gameflow.ItemMoveResult{Accepted: false}
					}
					selectedPlayer, ok := currentSelectedPlayer()
					if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
						return gameflow.ItemMoveResult{Accepted: false}
					}
					if packet.Source.WindowType == itemproto.WindowMall || packet.Destination.WindowType == itemproto.WindowMall {
						return executeOpenMallWindowItemMove(packet, selectedPlayer)
					}
					if packet.Source.WindowType == itemproto.WindowBeltInventory || packet.Destination.WindowType == itemproto.WindowBeltInventory {
						return executeOpenBeltWindowItemMove(packet, selectedPlayer)
					}
					if packet.Source.WindowType != itemproto.WindowInventory {
						return gameflow.ItemMoveResult{Accepted: false}
					}
					previousSelected := selectedPlayer.LiveCharacter()
					if packet.Count != 0 && (packet.Source.Cell >= itemproto.InventoryMaxCell || packet.Destination.Cell >= itemproto.InventoryMaxCell) {
						return gameflow.ItemMoveResult{Accepted: false}
					}
					if packet.Source.Cell >= itemproto.InventoryMaxCell && packet.Destination.WindowType == itemproto.WindowInventory && inventory.SlotIndex(packet.Destination.Cell) < inventory.CarriedInventorySlotCount {
						equipWearCell := packet.Source.Cell - itemproto.InventoryMaxCell
						equipSlot, ok := equipmentBootstrapSlot(equipWearCell)
						if !ok {
							return gameflow.ItemMoveResult{Accepted: false}
						}
						if exchangeDisplaysCarriedSlot(inventory.SlotIndex(packet.Destination.Cell)) {
							return gameflow.ItemMoveResult{Accepted: false}
						}
						template, hasUnequipTemplate, ok := runtime.resolveRuntimeUnequipTemplate(selectedPlayer, equipSlot)
						if !ok {
							return gameflow.ItemMoveResult{Accepted: false}
						}
						var inventoryItem inventory.ItemInstance
						if hasUnequipTemplate && template.Irremovable {
							frames := [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: itemUnequipRejectText(template)})}
							frames = prependExchangeCloseFrame(frames)
							return gameflow.ItemMoveResult{Accepted: true, Frames: frames}
						}
						if hasUnequipTemplate {
							inventoryItem, ok = selectedPlayer.UnequipItemWithTemplate(equipSlot, inventory.SlotIndex(packet.Destination.Cell), template)
						} else {
							inventoryItem, ok = selectedPlayer.UnequipItem(equipSlot, inventory.SlotIndex(packet.Destination.Cell))
						}
						if !ok {
							return gameflow.ItemMoveResult{Accepted: false}
						}
						var pointChange *player.PointChangeResult
						if hasUnequipTemplate && template.EquipEffect != nil {
							result, ok := selectedPlayer.RemoveEquipTemplateEffectFromItem(template, equipSlot, inventoryItem)
							if !ok {
								selectedPlayer.ApplyPersistedSnapshot(previousSelected)
								refreshLiveCharacterRegistration()
								return gameflow.ItemMoveResult{Accepted: false}
							}
							pointChange = &result
						}
						frames, err := unequipResultFrames(selectedPlayer.LiveCharacter(), equipSlot, inventoryItem, pointChange, runtime.itemTemplates)
						if err != nil {
							selectedPlayer.ApplyPersistedSnapshot(previousSelected)
							refreshLiveCharacterRegistration()
							return gameflow.ItemMoveResult{Accepted: false}
						}
						stablePeerFrames := projectedAppearanceStablePeerFrames(selectedPlayer.LiveCharacter(), equipSlot, runtime.itemTemplates)
						frames, ok = commitSelectedPointBearingItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
						if !ok {
							return gameflow.ItemMoveResult{Accepted: false}
						}
						frames = prependExchangeCloseFrame(frames)
						if ownsLiveSharedWorldSession() {
							sharedWorld.EnqueueToVisibleSessions(sharedWorldID, selectedPlayer.LiveCharacter(), stablePeerFrames)
						}
						return gameflow.ItemMoveResult{Accepted: true, Frames: frames}
					}
					if inventory.SlotIndex(packet.Source.Cell) >= inventory.CarriedInventorySlotCount {
						return gameflow.ItemMoveResult{Accepted: false}
					}
					if exchangeDisplaysCarriedSlot(inventory.SlotIndex(packet.Source.Cell)) {
						return gameflow.ItemMoveResult{Accepted: false}
					}
					if packet.Destination.WindowType == itemproto.WindowInventory && packet.Destination.Cell >= itemproto.InventoryMaxCell {
						equipWearCell := packet.Destination.Cell - itemproto.InventoryMaxCell
						equipSlot, ok := equipmentBootstrapSlot(equipWearCell)
						if !ok {
							return gameflow.ItemMoveResult{Accepted: false}
						}
						template, requiresTemplate, ok := runtime.resolveRuntimeEquipTemplate(selectedPlayer, inventory.SlotIndex(packet.Source.Cell), equipSlot)
						if !ok {
							return gameflow.ItemMoveResult{Accepted: false}
						}
						if requiresTemplate && !runtimeTemplateAllowsEquip(template, selectedPlayer, equipSlot) {
							if message, ok := runtimeTemplateEquipRejectText(template, selectedPlayer, equipSlot); ok {
								frames := [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: message})}
								frames = prependExchangeCloseFrame(frames)
								return gameflow.ItemMoveResult{Accepted: true, Frames: frames}
							}
							return gameflow.ItemMoveResult{Accepted: false}
						}
						if selectedPlayer.EquipmentSlotOccupied(equipSlot) {
							fromSlot := inventory.SlotIndex(packet.Source.Cell)
							frames, accepted := executeOccupiedEquipReplace(selectedPlayer, previousSelected, fromSlot, equipSlot, template, requiresTemplate)
							if !accepted {
								return gameflow.ItemMoveResult{Accepted: false}
							}
							return gameflow.ItemMoveResult{Accepted: true, Frames: frames}
						}
						fromSlot := inventory.SlotIndex(packet.Source.Cell)
						var equippedItem inventory.ItemInstance
						if requiresTemplate {
							equippedItem, ok = selectedPlayer.EquipItemWithTemplate(fromSlot, equipSlot, template)
						} else {
							equippedItem, ok = selectedPlayer.EquipItem(fromSlot, equipSlot)
						}
						if !ok {
							return gameflow.ItemMoveResult{Accepted: false}
						}
						var pointChange *player.PointChangeResult
						if requiresTemplate && template.EquipEffect != nil {
							result, ok := selectedPlayer.ApplyEquipTemplateEffect(template, equipSlot)
							if !ok {
								selectedPlayer.ApplyPersistedSnapshot(previousSelected)
								refreshLiveCharacterRegistration()
								return gameflow.ItemMoveResult{Accepted: false}
							}
							pointChange = &result
						}
						frames, err := equipResultFrames(selectedPlayer.LiveCharacter(), fromSlot, equippedItem, pointChange, runtime.itemTemplates)
						if err != nil {
							selectedPlayer.ApplyPersistedSnapshot(previousSelected)
							refreshLiveCharacterRegistration()
							return gameflow.ItemMoveResult{Accepted: false}
						}
						if quickslotFrames, ok := itemRemovalQuickslotSyncFrames(selectedPlayer, fromSlot); !ok {
							selectedPlayer.ApplyPersistedSnapshot(previousSelected)
							refreshLiveCharacterRegistration()
							return gameflow.ItemMoveResult{Accepted: false}
						} else {
							frames = append(frames, quickslotFrames...)
						}
						stablePeerFrames := projectedAppearanceStablePeerFrames(selectedPlayer.LiveCharacter(), equippedItem.EquipSlot, runtime.itemTemplates)
						frames, ok = commitSelectedPointBearingItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
						if !ok {
							return gameflow.ItemMoveResult{Accepted: false}
						}
						frames = prependExchangeCloseFrame(frames)
						if ownsLiveSharedWorldSession() {
							sharedWorld.EnqueueToVisibleSessions(sharedWorldID, selectedPlayer.LiveCharacter(), stablePeerFrames)
						}
						return gameflow.ItemMoveResult{Accepted: true, Frames: frames}
					}
					if packet.Destination.WindowType != itemproto.WindowInventory || inventory.SlotIndex(packet.Destination.Cell) >= inventory.CarriedInventorySlotCount {
						return gameflow.ItemMoveResult{Accepted: false}
					}
					fromSlot := inventory.SlotIndex(packet.Source.Cell)
					toSlot := inventory.SlotIndex(packet.Destination.Cell)
					if exchangeDisplaysCarriedSlot(toSlot) {
						return gameflow.ItemMoveResult{Accepted: false}
					}
					var moveResult inventory.MoveResult
					maxCount := ^uint16(0)
					forceSameVnumSwap := false
					liveInventory := selectedPlayer.LiveInventory()
					if !runtime.authoredInventoryMoveSlotCountsFitTemplates(liveInventory, fromSlot, toSlot) {
						return gameflow.ItemMoveResult{Accepted: false}
					}
					if !runtime.authoredIncompatibleInventorySwapTemplatesResolve(liveInventory, fromSlot, toSlot) {
						return gameflow.ItemMoveResult{Accepted: false}
					}
					for _, sourceItem := range liveInventory {
						if sourceItem.Slot != fromSlot {
							continue
						}
						if template, ok := runtime.itemTemplates[sourceItem.Vnum]; ok {
							if !itemcatalog.ValidTemplate(template) {
								for _, targetItem := range liveInventory {
									if targetItem.Slot == toSlot && targetItem.Vnum == sourceItem.Vnum {
										maxCount = 0
										break
									}
								}
							} else if template.AntiStack {
								maxCount = 0
								forceSameVnumSwap = true
							} else if !template.Stackable {
								maxCount = 0
								forceSameVnumSwap = true
							} else if template.AntiGet || template.AntiDrop || template.AntiGive || template.AntiSell || template.EquipSlot != "" || !selectedPlayer.CanUseTemplate(template) {
								maxCount = 0
							} else if template.MaxCount > 0 {
								maxCount = template.MaxCount
							}
						} else if runtime.itemTemplatesAuthored {
							for _, targetItem := range liveInventory {
								if targetItem.Slot == toSlot && targetItem.Vnum == sourceItem.Vnum {
									maxCount = 0
									break
								}
							}
						}
						break
					}
					if maxCount == 0 && !forceSameVnumSwap {
						return gameflow.ItemMoveResult{Accepted: false}
					}
					if packet.Count == 0 {
						moveResult, ok = selectedPlayer.MoveInventoryItemBounded(fromSlot, toSlot, maxCount)
					} else {
						moveCount := uint16(packet.Count)
						moveResult, ok = selectedPlayer.MoveInventoryItemCountBounded(fromSlot, toSlot, moveCount, maxCount)
					}
					if !ok {
						return gameflow.ItemMoveResult{Accepted: false}
					}
					if !moveResult.Changed {
						return gameflow.ItemMoveResult{Accepted: true}
					}
					frames, err := inventoryMoveResultFrames(moveResult, runtime.itemTemplates)
					if err != nil {
						selectedPlayer.ApplyPersistedSnapshot(previousSelected)
						refreshLiveCharacterRegistration()
						return gameflow.ItemMoveResult{Accepted: false}
					}
					if quickslotFrames, ok := itemMoveQuickslotSyncFrames(selectedPlayer, moveResult); !ok {
						selectedPlayer.ApplyPersistedSnapshot(previousSelected)
						refreshLiveCharacterRegistration()
						return gameflow.ItemMoveResult{Accepted: false}
					} else {
						frames = append(frames, quickslotFrames...)
					}
					chatResult := commitSelectedNonPointItemMutation(selectedPlayer, previousSelected, frames)
					if !chatResult.Accepted {
						return gameflow.ItemMoveResult{Accepted: false, Frames: chatResult.Frames}
					}
					chatResult.Frames = prependExchangeCloseFrame(chatResult.Frames)
					return gameflow.ItemMoveResult{Accepted: true, Frames: chatResult.Frames}
				},
				HandleItemPickup: func(packet itemproto.ClientPickupPacket) gameflow.ItemPickupResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					frames, accepted := executeSelectedItemPickup(packet.VID)
					return gameflow.ItemPickupResult{Accepted: accepted, Frames: frames}
				},
				HandleItemGive: func(packet itemproto.ClientGivePacket) gameflow.ItemGiveResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					selectedPlayer, ok := currentSelectedPlayer()
					if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) || packet.Position.WindowType != itemproto.WindowInventory || packet.Position.Cell >= itemproto.InventoryMaxCell {
						return gameflow.ItemGiveResult{Accepted: false}
					}
					if hasActiveMyShopOpen {
						return gameflow.ItemGiveResult{Accepted: false}
					}
					if !ownsLiveSharedWorldSession() || !sharedWorld.HasVisiblePlayerTarget(sharedWorldID, packet.TargetVID) {
						return gameflow.ItemGiveResult{Accepted: false}
					}
					template, ok := runtime.resolveRuntimeItemTemplate(selectedPlayer, inventory.SlotIndex(packet.Position.Cell))
					if !ok {
						return gameflow.ItemGiveResult{Accepted: false}
					}
					if message, ok := selectedPlayer.GiveRejectText(inventory.SlotIndex(packet.Position.Cell), uint16(packet.Count), template); ok {
						frames := [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: message})}
						frames = prependMerchantCloseFrame(prependExchangeCloseFrame(frames))
						return gameflow.ItemGiveResult{Accepted: true, Frames: frames}
					}
					if ownsLiveSharedWorldSession() && sharedWorld != nil && sharedWorld.hasActiveExchange(sharedWorldID) {
						slot := inventory.SlotIndex(packet.Position.Cell)
						count := uint16(packet.Count)
						source, ok := carriedInventoryItemForSlot(selectedPlayer.LiveCharacter(), slot)
						if ok && count != 0 && count <= source.Count && source.Count <= template.MaxCount &&
							!(count < source.Count && !template.Stackable) &&
							!template.AntiGet && !template.AntiDrop && !template.AntiGive && !template.AntiSell && !template.AntiStack &&
							template.EquipSlot == "" && selectedPlayer.CanUseTemplate(template) {
							return gameflow.ItemGiveResult{
								Accepted: true,
								Frames: [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
									Type:    chatproto.ChatTypeInfo,
									VID:     0,
									Empire:  0,
									Message: exchangeRequesterMerchantBusyInfoMessage,
								})},
							}
						}
						return gameflow.ItemGiveResult{Accepted: false}
					}
					frames, ok := applyVisiblePlayerItemGive(runtime, accounts, sharedWorld, selectedPlayer, &sessionTicket, sharedWorldID, packet, template)
					if !ok {
						return gameflow.ItemGiveResult{Accepted: false}
					}
					refreshLiveCharacterRegistration()
					frames = prependExchangeCloseFrame(frames)
					return gameflow.ItemGiveResult{Accepted: true, Frames: frames}
				},
				HandleItemExchange: func(packet itemproto.ClientExchangePacket) gameflow.ItemExchangeResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					switch packet.Subheader {
					case itemproto.ExchangeSubheaderStart:
						if !ownsLiveSharedWorldSession() {
							return gameflow.ItemExchangeResult{Accepted: false}
						}
						// Requester-local merchant/safebox/refine/MYSHOP busy
						// windows reuse the same self-only START info-chat. Partner
						// open MYSHOP is observed by StartExchange via the
						// peer-visible busy bit with the partner string already
						// owned by merchant/safebox/refine
						// (spec/protocol/npc-shop-transaction-bootstrap.md).
						// Partner-side open cube START/ACCEPT busy-window text is
						// already owned beside that same gate.
						if hasActiveMerchantBuy || hasActiveSafeboxOpen || hasActiveRefineDialog || hasActiveMyShopOpen || hasActiveCubeOpen {
							return gameflow.ItemExchangeResult{
								Accepted: true,
								Frames: [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
									Type:    chatproto.ChatTypeInfo,
									VID:     0,
									Empire:  0,
									Message: exchangeRequesterMerchantBusyInfoMessage,
								})},
							}
						}
						frames, ok := sharedWorld.StartExchange(sharedWorldID, packet.Arg1)
						if !ok {
							return gameflow.ItemExchangeResult{Accepted: false}
						}
						return gameflow.ItemExchangeResult{Accepted: true, Frames: frames}
					case itemproto.ExchangeSubheaderCancel:
						if !ownsLiveSharedWorldSession() {
							return gameflow.ItemExchangeResult{Accepted: false}
						}
						frames, ok := sharedWorld.CancelExchange(sharedWorldID)
						if !ok {
							return gameflow.ItemExchangeResult{Accepted: false}
						}
						return gameflow.ItemExchangeResult{Accepted: true, Frames: frames}
					case itemproto.ExchangeSubheaderItemDel:
						if !ownsLiveSharedWorldSession() || packet.Arg1 >= uint32(itemproto.ExchangeItemMaxNum) {
							return gameflow.ItemExchangeResult{Accepted: false}
						}
						frames, ok := sharedWorld.RemoveExchangeItem(sharedWorldID, uint8(packet.Arg1))
						if !ok {
							return gameflow.ItemExchangeResult{Accepted: false}
						}
						return gameflow.ItemExchangeResult{Accepted: true, Frames: frames}
					case itemproto.ExchangeSubheaderGoldAdd:
						selectedPlayer, ok := currentSelectedPlayer()
						if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) || !ownsLiveSharedWorldSession() {
							return gameflow.ItemExchangeResult{Accepted: false}
						}
						frames, ok := sharedWorld.AddExchangeGold(sharedWorldID, packet.Arg1, selectedPlayer.LiveGold())
						if !ok {
							return gameflow.ItemExchangeResult{Accepted: false}
						}
						return gameflow.ItemExchangeResult{Accepted: true, Frames: frames}
					case itemproto.ExchangeSubheaderAccept:
						selectedPlayer, ok := currentSelectedPlayer()
						if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) || !ownsLiveSharedWorldSession() {
							return gameflow.ItemExchangeResult{Accepted: false}
						}
						// Same-socket busy presentations are already published into the
						// shared-world busy bits, including partner open MYSHOP.
						// AcceptExchange owns requester/partner busy + gold-carrier
						// reject chat and Cancel-on-failure END teardown
						// (docs/plans/2026-08-28-exchange-busy-gold-carrier-reject-auto-cancel.md).
						// Partner-side open cube START/ACCEPT busy-window text is
						// already owned beside that same gate.
						frames, finalizePlan, ok := sharedWorld.AcceptExchange(sharedWorldID, selectedPlayer.LiveGold(), selectedPlayer.LiveCharacter())
						if !ok {
							return gameflow.ItemExchangeResult{Accepted: false}
						}
						if finalizePlan == nil {
							return gameflow.ItemExchangeResult{Accepted: true, Frames: frames}
						}
						selfFrames, applied := applyExchangeFinalize(runtime, accounts, sharedWorld, selectedPlayer, &sessionTicket, finalizePlan)
						if !applied {
							// Busy / gold-carrier / Check/Space/gold-overflow/Other /
							// persist-fail / accept-time LESS_GOLD reject paths already
							// auto-cancelled with trailing END frames when apply/commit
							// or AcceptExchange returned selfFrames. Over-budget
							// ELK_ADD LESS_GOLD still leaves the shell cancellable.
							if len(selfFrames) > 0 {
								return gameflow.ItemExchangeResult{Accepted: true, Frames: selfFrames}
							}
							return gameflow.ItemExchangeResult{Accepted: false}
						}
						refreshLiveCharacterRegistration()
						return gameflow.ItemExchangeResult{Accepted: true, Frames: selfFrames}
					}

					if packet.Subheader != itemproto.ExchangeSubheaderItemAdd || packet.Arg2 >= itemproto.ExchangeItemMaxNum || packet.Position.WindowType != itemproto.WindowInventory || packet.Position.Cell >= itemproto.InventoryMaxCell {
						return gameflow.ItemExchangeResult{Accepted: false}
					}
					selectedPlayer, ok := currentSelectedPlayer()
					if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) || !ownsLiveSharedWorldSession() || !sharedWorld.hasActiveExchange(sharedWorldID) {
						return gameflow.ItemExchangeResult{Accepted: false}
					}
					template, ok := runtime.resolveRuntimeItemTemplate(selectedPlayer, inventory.SlotIndex(packet.Position.Cell))
					if !ok {
						return gameflow.ItemExchangeResult{Accepted: false}
					}
					if message, ok := selectedPlayer.ExchangeItemAddRejectText(inventory.SlotIndex(packet.Position.Cell), template); ok {
						return gameflow.ItemExchangeResult{Accepted: true, Frames: [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: message})}}
					}
					display, ok := selectedPlayer.ExchangeItemAddDisplay(inventory.SlotIndex(packet.Position.Cell), template)
					if !ok {
						return gameflow.ItemExchangeResult{Accepted: false}
					}
					frames, ok := sharedWorld.AddExchangeItem(sharedWorldID, packet.Arg2, display)
					if !ok {
						return gameflow.ItemExchangeResult{Accepted: false}
					}
					return gameflow.ItemExchangeResult{Accepted: true, Frames: frames}
				},
				HandleQuickslotAdd: func(packet quickslotproto.ClientAddPacket) gameflow.QuickslotResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					selectedPlayer, ok := currentSelectedPlayer()
					if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
						return gameflow.QuickslotResult{Accepted: false}
					}
					previousSelected := selectedPlayer.LiveCharacter()
					previousQuickslots := selectedPlayer.LiveQuickslots()
					quickslot := loginticket.Quickslot{Type: packet.Slot.Type, Slot: packet.Slot.Position}
					var result loginticket.Quickslot
					if packet.Slot.Type == quickslotproto.TypeItem {
						if packet.Slot.Position >= uint8(inventory.CarriedInventorySlotCount) {
							return gameflow.QuickslotResult{Accepted: false}
						}
						template, resolved := runtime.resolveRuntimeItemTemplate(selectedPlayer, inventory.SlotIndex(packet.Slot.Position))
						if resolved {
							result, ok = selectedPlayer.SetQuickslotWithTemplate(packet.Position, quickslot, template)
						} else if runtime.itemTemplatesAuthored {
							return gameflow.QuickslotResult{Accepted: false}
						} else {
							result, ok = selectedPlayer.SetQuickslot(packet.Position, quickslot)
						}
					} else {
						result, ok = selectedPlayer.SetQuickslot(packet.Position, quickslot)
					}
					if !ok {
						return gameflow.QuickslotResult{Accepted: false}
					}
					frames := make([][]byte, 0, len(previousQuickslots)+1)
					if packet.Slot.Type == quickslotproto.TypeNone {
						frames = append(frames, quickslotproto.EncodeDel(quickslotproto.DelPacket{Position: result.Position}))
					} else {
						for _, quickslot := range previousQuickslots {
							if quickslot.Type == packet.Slot.Type && quickslot.Slot == packet.Slot.Position && quickslot.Position != packet.Position {
								frames = append(frames, quickslotproto.EncodeDel(quickslotproto.DelPacket{Position: quickslot.Position}))
							}
						}
						frames = append(frames, quickslotproto.EncodeAdd(quickslotproto.AddPacket{Position: result.Position, Slot: quickslotproto.Slot{Type: result.Type, Position: result.Slot}}))
					}
					frames, ok = commitSelectedNonPointItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
					if !ok {
						return gameflow.QuickslotResult{Accepted: false}
					}
					frames = prependExchangeCloseFrame(frames)
					return gameflow.QuickslotResult{Accepted: true, Frames: frames}
				},
				HandleQuickslotDel: func(packet quickslotproto.ClientDelPacket) gameflow.QuickslotResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					selectedPlayer, ok := currentSelectedPlayer()
					if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
						return gameflow.QuickslotResult{Accepted: false}
					}
					previousSelected := selectedPlayer.LiveCharacter()
					result, ok := selectedPlayer.DeleteQuickslot(packet.Position)
					if !ok {
						return gameflow.QuickslotResult{Accepted: false}
					}
					frames := [][]byte{quickslotproto.EncodeDel(quickslotproto.DelPacket{Position: result.Position})}
					frames, ok = commitSelectedNonPointItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
					if !ok {
						return gameflow.QuickslotResult{Accepted: false}
					}
					frames = prependExchangeCloseFrame(frames)
					return gameflow.QuickslotResult{Accepted: true, Frames: frames}
				},
				HandleQuickslotSwap: func(packet quickslotproto.ClientSwapPacket) gameflow.QuickslotResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					selectedPlayer, ok := currentSelectedPlayer()
					if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
						return gameflow.QuickslotResult{Accepted: false}
					}
					previousSelected := selectedPlayer.LiveCharacter()
					result, ok := selectedPlayer.SwapQuickslots(packet.Position, packet.TargetPosition)
					if !ok {
						return gameflow.QuickslotResult{Accepted: false}
					}
					frames := [][]byte{quickslotproto.EncodeSwap(quickslotproto.SwapPacket{Position: result.Position, TargetPosition: result.TargetPosition})}
					frames, ok = commitSelectedNonPointItemMutationFrames(selectedPlayer, previousSelected, frames, nil)
					if !ok {
						return gameflow.QuickslotResult{Accepted: false}
					}
					frames = prependExchangeCloseFrame(frames)
					return gameflow.QuickslotResult{Accepted: true, Frames: frames}
				},
				HandleWhisper: func(packet chatproto.ClientWhisperPacket) gameflow.WhisperResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					selectedPlayer, ok := currentSelectedPlayer()
					if !ok {
						return gameflow.WhisperResult{Accepted: false}
					}
					selected := selectedPlayer.LiveCharacter()
					if selected.ID == 0 || packet.Target == "" || packet.Message == "" {
						return gameflow.WhisperResult{Accepted: false}
					}
					if selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
						return gameflow.WhisperResult{Accepted: false}
					}
					if packet.Target == selected.Name {
						return gameflow.WhisperResult{Accepted: true}
					}
					if !ownsLiveSharedWorldSession() {
						return gameflow.WhisperResult{Accepted: true}
					}
					delivery := ticketWhisperDeliveryPacket(selected, packet)
					delivered, missing := sharedWorld.EnqueueToCharacterName(packet.Target, [][]byte{chatproto.EncodeServerWhisper(delivery)})
					if delivered {
						return gameflow.WhisperResult{Accepted: true}
					}
					if !missing {
						return gameflow.WhisperResult{Accepted: false}
					}
					notFound := ticketWhisperNotExistPacket(packet.Target)
					return gameflow.WhisperResult{Accepted: true, Delivery: &notFound}
				},
				HandleCharacterPosition: func(packet combatproto.ClientCharacterPositionPacket) gameflow.CharacterPositionResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					if packet.Position != bootstrapCharacterPositionGeneral && packet.Position != bootstrapCharacterPositionSittingGround {
						switch packet.Position {
						case bootstrapCharacterPositionSittingChair:
							packet.Position = bootstrapCharacterPositionSittingGround
						default:
							return gameflow.CharacterPositionResult{Accepted: false}
						}
					}
					if !ownsLiveSharedWorldSession() {
						return gameflow.CharacterPositionResult{Accepted: false}
					}
					selectedPlayer, ok := currentSelectedPlayer()
					if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
						return gameflow.CharacterPositionResult{Accepted: false}
					}
					selected := selectedPlayer.LiveCharacter()
					if selected.ID == 0 || selected.VID == 0 {
						return gameflow.CharacterPositionResult{Accepted: false}
					}
					if activeCharacterPosition == packet.Position {
						return gameflow.CharacterPositionResult{Accepted: true}
					}
					activeCharacterPosition = packet.Position

					frame := worldproto.EncodeCharacterPosition(worldproto.CharacterPositionPacket{VID: selected.VID, Position: packet.Position})
					speedFrame := worldproto.EncodeChangeSpeed(ticketChangeSpeedPacket(selected))
					if ownsLiveSharedWorldSession() {
						sharedWorld.EnqueueToVisibleSessions(sharedWorldID, selected, [][]byte{frame, speedFrame})
					}
					pending.Enqueue([][]byte{speedFrame})
					return gameflow.CharacterPositionResult{Accepted: true, Frames: [][]byte{frame}}
				},
				HandleInteraction: func(packet interactproto.RequestPacket) gameflow.InteractionResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					if !ownsLiveSharedWorldSession() {
						return gameflow.InteractionResult{Accepted: false}
					}
					selectedPlayer, ok := currentSelectedPlayer()
					if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
						return gameflow.InteractionResult{Accepted: false}
					}
					if interactionOnCooldown(packet.TargetVID) {
						return gameflow.InteractionResult{Accepted: true}
					}
					resolution := runtime.resolveStaticActorInteraction(sharedWorldID, packet.TargetVID)
					if !resolution.Accepted {
						if resolution.Delivery == nil {
							clearActiveMerchantBuy()
							return gameflow.InteractionResult{Accepted: false}
						}
						markInteractionCooldown(packet.TargetVID)
						frames := prependMerchantCloseFrame([][]byte{chatproto.EncodeChatDelivery(*resolution.Delivery)})
						return gameflow.InteractionResult{Accepted: true, Frames: frames}
					}
					if resolution.Definition.Kind == interactionstore.KindWarp {
						_, transferFrames, ok := applySelectedCharacterTransfer(resolution.Definition.MapIndex, resolution.Definition.X, resolution.Definition.Y, true)
						if !ok {
							failureDelivery := staticActorInteractionFailureDelivery(staticActorInteractionFailureWarpNotApplied)
							if failureDelivery == nil {
								return gameflow.InteractionResult{Accepted: false}
							}
							markInteractionCooldown(packet.TargetVID)
							return gameflow.InteractionResult{Accepted: true, Frames: [][]byte{chatproto.EncodeChatDelivery(*failureDelivery)}}
						}
						frames := make([][]byte, 0, len(transferFrames)+1)
						if resolution.Delivery != nil {
							frames = append(frames, chatproto.EncodeChatDelivery(*resolution.Delivery))
						}
						frames = append(frames, transferFrames...)
						markInteractionCooldown(packet.TargetVID)
						return gameflow.InteractionResult{Accepted: true, Frames: frames}
					}
					if resolution.Definition.Kind == interactionstore.KindQuestFlag {
						if resolution.Delivery == nil {
							return gameflow.InteractionResult{Accepted: false}
						}
						selected := selectedPlayer.LiveCharacter()
						if selected.ID == 0 {
							return gameflow.InteractionResult{Accepted: false}
						}
						rewardGold := resolution.Definition.RewardGold
						if rewardGold > interactionstore.QuestFlagRewardGoldMax {
							return gameflow.InteractionResult{Accepted: false}
						}
						rewardExperience := resolution.Definition.RewardExperience
						if rewardExperience > interactionstore.QuestFlagRewardExperienceMax {
							return gameflow.InteractionResult{Accepted: false}
						}
						consumeGold := resolution.Definition.ConsumeGold
						if consumeGold > interactionstore.QuestFlagConsumeGoldMax {
							return gameflow.InteractionResult{Accepted: false}
						}
						consumeExperience := resolution.Definition.ConsumeExperience
						if consumeExperience > interactionstore.QuestFlagConsumeExperienceMax {
							return gameflow.InteractionResult{Accepted: false}
						}
						rewardItems := interactionstore.EffectiveRewardItems(resolution.Definition)
						rewardItemTemplates := make([]itemcatalog.Template, 0, len(rewardItems))
						for _, entry := range rewardItems {
							template, ok := runtime.itemTemplates[entry.ItemVnum]
							if !ok {
								return gameflow.InteractionResult{Accepted: false}
							}
							rewardItemTemplates = append(rewardItemTemplates, template)
						}
						consumeRequirements := questFlagConsumeRequirements(resolution.Definition)
						for _, requirement := range consumeRequirements {
							if _, ok := runtime.itemTemplates[requirement.ItemVnum]; !ok {
								return gameflow.InteractionResult{Accepted: false}
							}
						}
						previousSelected := selected
						if consumeGold != 0 {
							if previousSelected.Gold > uint64(math.MaxInt32) || previousSelected.Gold < consumeGold {
								failureDelivery := staticActorInteractionFailureDelivery(staticActorInteractionFailureQuestInsufficientGold)
								if failureDelivery == nil {
									return gameflow.InteractionResult{Accepted: false}
								}
								markInteractionCooldown(packet.TargetVID)
								frames := prependMerchantCloseFrame([][]byte{chatproto.EncodeChatDelivery(*failureDelivery)})
								return gameflow.InteractionResult{Accepted: true, Frames: frames}
							}
						}
						experienceBefore := previousSelected.Points[bootstrapExperiencePointType]
						if consumeExperience != 0 {
							if experienceBefore < 0 || uint64(experienceBefore) < consumeExperience {
								failureDelivery := staticActorInteractionFailureDelivery(staticActorInteractionFailureQuestInsufficientExperience)
								if failureDelivery == nil {
									return gameflow.InteractionResult{Accepted: false}
								}
								markInteractionCooldown(packet.TargetVID)
								frames := prependMerchantCloseFrame([][]byte{chatproto.EncodeChatDelivery(*failureDelivery)})
								return gameflow.InteractionResult{Accepted: true, Frames: frames}
							}
						}
						if len(consumeRequirements) > 0 {
							if failure := selectedPlayer.ValidateCarriedItemConsume(consumeRequirements); failure != "" {
								if failure != player.CarriedItemConsumeFailureInsufficientMaterials {
									return gameflow.InteractionResult{Accepted: false}
								}
								failureDelivery := staticActorInteractionFailureDelivery(staticActorInteractionFailureQuestInsufficientMaterials)
								if failureDelivery == nil {
									return gameflow.InteractionResult{Accepted: false}
								}
								markInteractionCooldown(packet.TargetVID)
								frames := prependMerchantCloseFrame([][]byte{chatproto.EncodeChatDelivery(*failureDelivery)})
								return gameflow.InteractionResult{Accepted: true, Frames: frames}
							}
						}
						if rewardGold != 0 {
							goldAfterConsume := previousSelected.Gold - consumeGold
							if goldAfterConsume > uint64(math.MaxInt32) || goldAfterConsume > uint64(math.MaxInt32)-rewardGold {
								failureDelivery := staticActorInteractionFailureDelivery(staticActorInteractionFailureQuestRewardGoldOverflow)
								if failureDelivery == nil {
									return gameflow.InteractionResult{Accepted: false}
								}
								markInteractionCooldown(packet.TargetVID)
								frames := prependMerchantCloseFrame([][]byte{chatproto.EncodeChatDelivery(*failureDelivery)})
								return gameflow.InteractionResult{Accepted: true, Frames: frames}
							}
						}
						if rewardExperience != 0 {
							if rewardExperience > uint64(math.MaxInt32) {
								return gameflow.InteractionResult{Accepted: false}
							}
							experienceAfterConsume := int64(experienceBefore) - int64(consumeExperience)
							nextExperience := experienceAfterConsume + int64(rewardExperience)
							if nextExperience > math.MaxInt32 {
								failureDelivery := staticActorInteractionFailureDelivery(staticActorInteractionFailureQuestRewardExperienceOverflow)
								if failureDelivery == nil {
									return gameflow.InteractionResult{Accepted: false}
								}
								markInteractionCooldown(packet.TargetVID)
								frames := prependMerchantCloseFrame([][]byte{chatproto.EncodeChatDelivery(*failureDelivery)})
								return gameflow.InteractionResult{Accepted: true, Frames: frames}
							}
						}
						if len(rewardItems) > 0 || len(consumeRequirements) > 0 {
							scratch := player.NewRuntime(previousSelected, selectedPlayer.SessionLink())
							if len(consumeRequirements) > 0 {
								if _, ok := scratch.ConsumeCarriedItems(consumeRequirements); !ok {
									return gameflow.InteractionResult{Accepted: false}
								}
							}
							for i, entry := range rewardItems {
								failure := scratch.ValidateCarriedItemGrant(rewardItemTemplates[i], entry.Count)
								if failure != "" {
									var failureDelivery *chatproto.ChatDeliveryPacket
									switch failure {
									case player.CarriedItemGrantFailureNoValidPlacement:
										failureDelivery = staticActorInteractionFailureDelivery(staticActorInteractionFailureQuestRewardInventoryFull)
									case player.CarriedItemGrantFailureInvalid:
										failureDelivery = questFlagRewardRestrictedDelivery(rewardItemTemplates[i])
									default:
										return gameflow.InteractionResult{Accepted: false}
									}
									if failureDelivery == nil {
										return gameflow.InteractionResult{Accepted: false}
									}
									markInteractionCooldown(packet.TargetVID)
									frames := prependMerchantCloseFrame([][]byte{chatproto.EncodeChatDelivery(*failureDelivery)})
									return gameflow.InteractionResult{Accepted: true, Frames: frames}
								}
								if _, ok := scratch.GrantCarriedItem(rewardItemTemplates[i], entry.Count); !ok {
									return gameflow.InteractionResult{Accepted: false}
								}
							}
						}
						transitionResult, err := runtime.ApplyQuestStateTransition(queststate.Transition{Character: selected.Name, QuestRef: resolution.Definition.QuestRef, Flag: resolution.Definition.QuestFlag, From: resolution.Definition.QuestFrom, To: resolution.Definition.QuestTo})
						if err != nil {
							return gameflow.InteractionResult{Accepted: false}
						}
						if !transitionResult.Result.Applied {
							if transitionResult.Result.Reason != queststate.TransitionReasonCurrentValueMismatch {
								return gameflow.InteractionResult{Accepted: false}
							}
							failureDelivery := staticActorInteractionFailureDelivery(staticActorInteractionFailureQuestCurrentValueMismatch)
							if failureDelivery == nil {
								return gameflow.InteractionResult{Accepted: false}
							}
							markInteractionCooldown(packet.TargetVID)
							frames := prependMerchantCloseFrame([][]byte{chatproto.EncodeChatDelivery(*failureDelivery)})
							return gameflow.InteractionResult{Accepted: true, Frames: frames}
						}
						frames := prependMerchantCloseFrame([][]byte{chatproto.EncodeChatDelivery(*resolution.Delivery)})
						rollbackQuestFlagRewards := func() {
							selectedPlayer.ApplyPersistedSnapshot(previousSelected)
							refreshLiveCharacterRegistration()
							_, _ = runtime.ApplyQuestStateTransition(queststate.Transition{Character: previousSelected.Name, QuestRef: resolution.Definition.QuestRef, Flag: resolution.Definition.QuestFlag, From: resolution.Definition.QuestTo, To: resolution.Definition.QuestFrom})
						}
						var consumeGoldAfter uint64
						if consumeGold != 0 {
							updatedGold, ok := selectedPlayer.DeductLiveGold(consumeGold)
							if !ok {
								rollbackQuestFlagRewards()
								return gameflow.InteractionResult{Accepted: false}
							}
							consumeGoldAfter = updatedGold
						}
						var consumeExperienceAfter int32
						if consumeExperience != 0 {
							updatedExperience, ok := selectedPlayer.DeductLiveExperience(consumeExperience)
							if !ok {
								rollbackQuestFlagRewards()
								return gameflow.InteractionResult{Accepted: false}
							}
							consumeExperienceAfter = updatedExperience
						}
						var scalarReward player.DeathRewardResult
						if rewardGold != 0 || rewardExperience != 0 {
							reward, rewardOK := selectedPlayer.ApplyStaticActorDeathReward(worldruntime.StaticActorDeathReward{Experience: rewardExperience, Gold: rewardGold})
							if !rewardOK || reward.GoldAfter > uint64(math.MaxInt32) || reward.GoldAfter < reward.GoldBefore || reward.Gold != rewardGold || reward.Experience != rewardExperience || reward.ExperienceAfter < reward.ExperienceBefore {
								rollbackQuestFlagRewards()
								return gameflow.InteractionResult{Accepted: false}
							}
							scalarReward = reward
						}
						var consumeFrames [][]byte
						if len(consumeRequirements) > 0 {
							consumeResult, ok := selectedPlayer.ConsumeCarriedItems(consumeRequirements)
							if !ok {
								rollbackQuestFlagRewards()
								return gameflow.InteractionResult{Accepted: false}
							}
							encodedConsumeFrames, err := carriedItemConsumeResultFrames(consumeResult, runtime.itemTemplates)
							if err != nil {
								rollbackQuestFlagRewards()
								return gameflow.InteractionResult{Accepted: false}
							}
							consumeFrames = append(consumeFrames, encodedConsumeFrames...)
							for _, change := range consumeResult.Changes {
								if !change.ItemRemoved {
									continue
								}
								quickslotFrames, ok := itemRemovalQuickslotSyncFrames(selectedPlayer, change.Slot)
								if !ok {
									rollbackQuestFlagRewards()
									return gameflow.InteractionResult{Accepted: false}
								}
								consumeFrames = append(consumeFrames, quickslotFrames...)
							}
						}
						var itemFrames [][]byte
						for i, entry := range rewardItems {
							grant, ok := selectedPlayer.GrantCarriedItem(rewardItemTemplates[i], entry.Count)
							if !ok {
								rollbackQuestFlagRewards()
								return gameflow.InteractionResult{Accepted: false}
							}
							encodedItemFrames, err := merchantBuyResultFrames(player.MerchantBuyResult{Items: grant.Items, ItemChanges: grant.ItemChanges}, runtime.itemTemplates)
							if err != nil {
								rollbackQuestFlagRewards()
								return gameflow.InteractionResult{Accepted: false}
							}
							itemFrames = append(itemFrames, encodedItemFrames...)
						}
						if rewardGold != 0 || rewardExperience != 0 || consumeGold != 0 || consumeExperience != 0 || len(rewardItems) > 0 || len(consumeRequirements) > 0 {
							updatedSelected := selectedPlayer.LiveCharacter()
							persistedSelected := selectedPlayer.PersistedSnapshot()
							persistedSelected.Gold = updatedSelected.Gold
							persistedSelected.Inventory = updatedSelected.Inventory
							persistedSelected.Quickslots = updatedSelected.Quickslots
							persistedSelected.Points[bootstrapExperiencePointType] = updatedSelected.Points[bootstrapExperiencePointType]
							updatedCharacters, ok := selectedCharacterSnapshotUpdate(sessionTicket.Characters, selectedPlayer.SessionLink().CharacterIndex, persistedSelected)
							if !ok || !saveAccountSnapshot(accounts, sessionTicket.Login, sessionTicket.Empire, updatedCharacters) {
								rollbackQuestFlagRewards()
								return gameflow.InteractionResult{Accepted: false}
							}
							sessionTicket.Characters = updatedCharacters
							selectedPlayer.SetPersistedSnapshot(persistedSelected)
							refreshLiveCharacterRegistration()
							if ownsLiveSharedWorldSession() {
								sharedWorld.UpdateCharacter(sharedWorldID, updatedSelected)
							}
							if consumeGold != 0 {
								frames = append(frames, worldproto.EncodePlayerPointChange(worldproto.PlayerPointChangePacket{
									VID:    previousSelected.VID,
									Type:   bootstrapGoldPointType,
									Amount: -int32(consumeGold),
									Value:  int32(consumeGoldAfter),
								}))
							}
							if consumeExperience != 0 {
								frames = append(frames, worldproto.EncodePlayerPointChange(worldproto.PlayerPointChangePacket{
									VID:    previousSelected.VID,
									Type:   bootstrapExperiencePointType,
									Amount: -int32(consumeExperience),
									Value:  consumeExperienceAfter,
								}))
							}
							if rewardGold != 0 {
								frames = append(frames, worldproto.EncodePlayerPointChange(worldproto.PlayerPointChangePacket{
									VID:    previousSelected.VID,
									Type:   bootstrapGoldPointType,
									Amount: int32(scalarReward.Gold),
									Value:  int32(scalarReward.GoldAfter),
								}))
							}
							if rewardExperience != 0 {
								frames = append(frames, worldproto.EncodePlayerPointChange(worldproto.PlayerPointChangePacket{
									VID:    previousSelected.VID,
									Type:   bootstrapExperiencePointType,
									Amount: int32(scalarReward.Experience),
									Value:  scalarReward.ExperienceAfter,
								}))
							}
							frames = append(frames, consumeFrames...)
							frames = append(frames, itemFrames...)
						}
						markInteractionCooldown(packet.TargetVID)
						return gameflow.InteractionResult{Accepted: true, Frames: frames}
					}
					if resolution.Definition.Kind == interactionstore.KindOpenSafebox {
						size := interactionstore.EffectiveOpenSafeboxSize(resolution.Definition)
						selectedPlayer, selectedOK := currentSelectedPlayer()
						if selectedOK {
							rememberSafeboxOpenAnchor(selectedPlayer)
						}
						setPendingSafeboxPasswordChallenge(size)
						frames := make([][]byte, 0, 3)
						if resolution.Delivery != nil {
							frames = append(frames, chatproto.EncodeChatDelivery(*resolution.Delivery))
						}
						frames = append(frames, chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
							Type:    chatproto.ChatTypeCommand,
							Message: safeboxShowPasswordCommandMessage,
						}))
						frames = prependMerchantCloseFrame(frames)
						markInteractionCooldown(packet.TargetVID)
						return gameflow.InteractionResult{Accepted: true, Frames: frames}
					}
					if resolution.Definition.Kind == interactionstore.KindOpenMall {
						if hasActiveMerchantBuy || hasActiveSafeboxOpen || hasActiveRefineDialog || hasActiveCubeOpen || hasActiveMyShopOpen || activeGuestMyShopHostVID != 0 || (ownsLiveSharedWorldSession() && sharedWorld != nil && sharedWorld.hasActiveExchange(sharedWorldID)) {
							markInteractionCooldown(packet.TargetVID)
							return gameflow.InteractionResult{Accepted: true, Frames: [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, Message: exchangeRequesterMerchantBusyInfoMessage})}}
						}
						frames := make([][]byte, 0, 2)
						if resolution.Delivery != nil {
							frames = append(frames, chatproto.EncodeChatDelivery(*resolution.Delivery))
						}
						frames = append(frames, openMallPresentation(interactionstore.EffectiveOpenSafeboxSize(resolution.Definition))...)
						markInteractionCooldown(packet.TargetVID)
						return gameflow.InteractionResult{Accepted: true, Frames: frames}
					}
					if resolution.Definition.Kind == interactionstore.KindOpenCube {
						npcVnum := resolution.Actor.RaceNum
						if npcVnum == 0 {
							return gameflow.InteractionResult{Accepted: false}
						}
						if hasActiveCubeOpen {
							frames := [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
								Type:    chatproto.ChatTypeInfo,
								Message: cubeAlreadyOpenInfoMessage,
							})}
							markInteractionCooldown(packet.TargetVID)
							return gameflow.InteractionResult{Accepted: true, Frames: frames}
						}
						if hasActiveMerchantBuy || hasActiveSafeboxOpen || hasActiveRefineDialog || hasActiveMyShopOpen || (ownsLiveSharedWorldSession() && sharedWorld != nil && sharedWorld.hasActiveExchange(sharedWorldID)) {
							frames := [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
								Type:    chatproto.ChatTypeInfo,
								Message: cubeBusyShellInfoMessage,
							})}
							markInteractionCooldown(packet.TargetVID)
							return gameflow.InteractionResult{Accepted: true, Frames: frames}
						}
						frames := make([][]byte, 0, 2)
						if resolution.Delivery != nil {
							frames = append(frames, chatproto.EncodeChatDelivery(*resolution.Delivery))
						}
						frames = append(frames, openActiveCubeOpenFrames(npcVnum)...)
						markInteractionCooldown(packet.TargetVID)
						return gameflow.InteractionResult{Accepted: true, Frames: frames}
					}
					if resolution.Delivery == nil {
						return gameflow.InteractionResult{Accepted: false}
					}
					if resolution.Definition.Kind == interactionstore.KindShopPreview {
						start, ok := merchantShopStartFrame(uint32(resolution.Actor.EntityID), resolution.Definition, runtime.itemTemplates)
						if !ok {
							clearActiveMerchantBuy()
							return gameflow.InteractionResult{Accepted: false}
						}
						activeMerchantBuy = merchantBuyContext{TargetVID: packet.TargetVID, Definition: resolution.Definition}
						hasActiveMerchantBuy = true
						if joinedSharedWorld && sharedWorld != nil && sharedWorldID != 0 {
							sharedWorld.SetMerchantWindowOpen(sharedWorldID, true)
						}
						markInteractionCooldown(packet.TargetVID)
						return gameflow.InteractionResult{Accepted: true, Frames: [][]byte{start}}
					}
					markInteractionCooldown(packet.TargetVID)
					frames := prependMerchantCloseFrame([][]byte{chatproto.EncodeChatDelivery(*resolution.Delivery)})
					return gameflow.InteractionResult{Accepted: true, Frames: frames}
				},
				HandleOnClick: func(packet combatproto.ClientOnClickPacket) gameflow.OnClickResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					selectedPlayer, ok := currentSelectedPlayer()
					if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) || !ownsLiveSharedWorldSession() {
						return gameflow.OnClickResult{Accepted: false}
					}
					refreshGuestMyShopBrowseFlag()
					if hasActiveMyShopOpen || activeGuestMyShopHostVID != 0 {
						return gameflow.OnClickResult{Accepted: false}
					}
					if hasActiveMerchantBuy || hasActiveSafeboxOpen || hasActiveRefineDialog || hasActiveCubeOpen || sharedWorld.hasActiveExchange(sharedWorldID) {
						return gameflow.OnClickResult{
							Accepted: true,
							Frames: [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
								Type:    chatproto.ChatTypeInfo,
								VID:     0,
								Empire:  0,
								Message: exchangeRequesterMerchantBusyInfoMessage,
							})},
						}
					}
					frames, started := sharedWorld.OpenMyShopGuestBrowse(sharedWorldID, packet.VID)
					if len(frames) == 0 {
						return gameflow.OnClickResult{Accepted: false}
					}
					if started {
						activeGuestMyShopHostVID = packet.VID
					}
					return gameflow.OnClickResult{Accepted: true, Frames: frames}
				},
				HandleFlyTargeting: func(packet combatproto.ClientFlyTargetingPacket) gameflow.FlyTargetingResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					startVID, endVID, actorEntityID, ok := selectedTargetCreateFlyPresentation(packet.TargetVID)
					if !ok {
						return gameflow.FlyTargetingResult{Accepted: false}
					}
					echo := encodeBootstrapFlyTargetingEcho(startVID, endVID, packet.X, packet.Y)
					flyFrame := encodeBootstrapCreateFly(startVID, endVID)
					// Keep one selected-target fly intent for the next accepted hit.
					killingFlyTargetVID = endVID
					killingFlySnapshotVersion = activeCombatTargetSnapshotVersion
					if sharedWorld != nil && actorEntityID != 0 {
						sharedWorld.enqueueStaticActorFrames(actorEntityID, sharedWorldID, [][]byte{echo}, true)
						sharedWorld.EnqueueStaticActorFramesToVisiblePeers(actorEntityID, sharedWorldID, [][]byte{flyFrame})
					}
					return gameflow.FlyTargetingResult{
						Accepted: true,
						Frames: [][]byte{
							echo,
							flyFrame,
						},
					}
				},
				HandleAddFlyTargeting: func(packet combatproto.ClientFlyTargetingPacket) gameflow.FlyTargetingResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					startVID, endVID, actorEntityID, ok := selectedTargetCreateFlyPresentation(packet.TargetVID)
					if !ok {
						return gameflow.FlyTargetingResult{Accepted: false}
					}
					echo := encodeBootstrapAddFlyTargetingEcho(startVID, endVID, packet.X, packet.Y)
					flyFrame := encodeBootstrapCreateFly(startVID, endVID)
					if sharedWorld != nil && actorEntityID != 0 {
						sharedWorld.enqueueStaticActorFlyCompanions(actorEntityID, sharedWorldID, echo, flyFrame)
					}
					return gameflow.FlyTargetingResult{
						Accepted: true,
						Frames: [][]byte{
							echo,
							flyFrame,
						},
					}
				},
				HandleUseSkill: func(packet combatproto.ClientUseSkillPacket) gameflow.UseSkillResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					if packet.SkillVnum != bootstrapUseSkillPresentationVnum {
						return gameflow.UseSkillResult{Accepted: false}
					}
					startVID, endVID, actorEntityID, ok := selectedTargetCreateFlyPresentation(packet.TargetVID)
					if !ok {
						return gameflow.UseSkillResult{Accepted: false}
					}
					flyFrame := encodeBootstrapCreateFly(startVID, endVID)
					if sharedWorld != nil && actorEntityID != 0 {
						sharedWorld.EnqueueStaticActorFramesToVisiblePeers(actorEntityID, sharedWorldID, [][]byte{flyFrame})
					}
					return gameflow.UseSkillResult{
						Accepted: true,
						Frames:   [][]byte{flyFrame},
					}
				},
				HandleShoot: func(packet combatproto.ClientShootPacket) gameflow.ShootResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					if packet.ShootType != bootstrapShootPresentationType {
						return gameflow.ShootResult{Accepted: false}
					}
					startVID, endVID, actorEntityID, ok := selectedTargetCreateFlyPresentation(activeCombatTargetVID)
					if !ok {
						return gameflow.ShootResult{Accepted: false}
					}
					flyFrame := encodeBootstrapCreateFly(startVID, endVID)
					if sharedWorld != nil && actorEntityID != 0 {
						sharedWorld.EnqueueStaticActorFramesToVisiblePeers(actorEntityID, sharedWorldID, [][]byte{flyFrame})
					}
					return gameflow.ShootResult{
						Accepted: true,
						Frames:   [][]byte{flyFrame},
					}
				},
				HandleTarget: func(packet combatproto.ClientTargetPacket) gameflow.TargetResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					if !ownsLiveSharedWorldSession() {
						return gameflow.TargetResult{Accepted: false}
					}
					selectedPlayer, ok := currentSelectedPlayer()
					if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
						return gameflow.TargetResult{Accepted: false}
					}
					if packet.TargetVID == 0 {
						sharedWorld.consumeCombatMarker(sharedWorldID, 0, 0, false, false, pending)
						clearActiveCombatTarget()
						return gameflow.TargetResult{Accepted: true}
					}
					attempt, markerCreated := sharedWorld.selectCombatTarget(sharedWorldID, packet.TargetVID, pending)
					if !attempt.Accepted {
						return gameflow.TargetResult{Accepted: false}
					}
					resolution := staticActorCombatTargetResolution{Accepted: true, Actor: attempt.Actor, SnapshotVersion: attempt.SnapshotVersion, Packet: &combatproto.ServerTargetPacket{TargetVID: attempt.TargetVID, HPPercent: attempt.HPPercent}}
					if activeCombatTargetVID != resolution.Packet.TargetVID || activeCombatTargetSnapshotVersion != resolution.SnapshotVersion {
						killingFlyTargetVID = 0
						killingFlySnapshotVersion = 0
						preservingProximityArmedRetaliation := activeCombatTargetVID == 0 &&
							pendingPracticeMobServerOriginRetaliation &&
							pendingPracticeMobServerOriginRetaliationTargetVID == resolution.Packet.TargetVID &&
							pendingPracticeMobServerOriginRetaliationSnapshotVersion == resolution.SnapshotVersion
						if !preservingProximityArmedRetaliation {
							resetPracticeMobServerOriginRetaliationState()
						}
					}
					activeCombatTargetVID = resolution.Packet.TargetVID
					activeCombatTargetSnapshotVersion = resolution.SnapshotVersion
					if sharedWorld != nil && sharedWorldID != 0 {
						if pendingPracticeMobServerOriginRetaliation &&
							pendingPracticeMobServerOriginRetaliationTargetVID == resolution.Packet.TargetVID &&
							pendingPracticeMobServerOriginRetaliationSnapshotVersion == resolution.SnapshotVersion &&
							!pendingPracticeMobServerOriginRetaliationAt.IsZero() {
							sharedWorld.SetSessionCombatRetaliation(sharedWorldID, resolution.Packet.TargetVID, resolution.SnapshotVersion, pendingPracticeMobServerOriginRetaliationAt)
						}
					}
					activeCombatTargetMarkerVID = 0
					if markerCreated {
						activeCombatTargetMarkerVID = resolution.Packet.TargetVID
					}
					return gameflow.TargetResult{Accepted: true, Frames: [][]byte{combatproto.EncodeServerTarget(*resolution.Packet)}}
				},
				HandleAttack: func(packet combatproto.ClientAttackPacket) gameflow.AttackResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					if !ownsLiveSharedWorldSession() {
						return gameflow.AttackResult{Accepted: false}
					}
					if packet.AttackType != combatproto.ClientAttackTypeNormal {
						return gameflow.AttackResult{Accepted: false}
					}
					selectedPlayer, ok := currentSelectedPlayer()
					if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) {
						return gameflow.AttackResult{Accepted: false}
					}
					if !nextAllowedNormalAttackAt.IsZero() && sessionNow().Before(nextAllowedNormalAttackAt) {
						return gameflow.AttackResult{Accepted: false}
					}
					// Check the selected visible target before the hit mutates HP and
					// clears the selection. The attack resolver remains authoritative.
					flyStartVID, flyEndVID, _, flySelected := selectedTargetCreateFlyPresentation(packet.TargetVID)
					previousSelected := selectedPlayer.LiveCharacter()
					resolution := runtime.resolveSelectedStaticActorNormalAttack(sharedWorldID, activeCombatTargetVID, activeCombatTargetSnapshotVersion, packet.TargetVID)
					if !resolution.Accepted {
						return gameflow.AttackResult{Accepted: false}
					}
					flySelected = flySelected && killingFlyTargetVID == packet.TargetVID && killingFlySnapshotVersion == activeCombatTargetSnapshotVersion
					killingFlyTargetVID = 0
					killingFlySnapshotVersion = 0
					if resolution.ClearActiveTarget {
						clearActiveCombatTarget()
					} else {
						nextAllowedNormalAttackAt = sessionNow().Add(bootstrapNormalAttackCadenceWindow)
					}
					frames := append([][]byte(nil), resolution.Frames...)
					if len(frames) == 0 {
						if resolution.Packet == nil {
							return gameflow.AttackResult{Accepted: false}
						}
						frames = append(frames, combatproto.EncodeServerTarget(*resolution.Packet))
					}
					if resolution.ClearActiveTarget && flySelected && resolution.Actor.EntityID != 0 && uint32(resolution.Actor.EntityID) == flyEndVID {
						// A killing hit already starts with DEAD, TARGET(0, 0), and
						// (for owned combat profiles) DAMAGE_INFO. Keep that prefix
						// intact and place the presentation before any reward.
						flyFrame := encodeBootstrapCreateFly(flyStartVID, flyEndVID)
						frames = append(frames, flyFrame)
						// Death/damage fanout was queued by the hit resolver. Queue the
						// same presentation after that prefix only for visible live peers.
						sharedWorld.EnqueueStaticActorFramesToVisiblePeers(resolution.Actor.EntityID, sharedWorldID, [][]byte{flyFrame})
					}
					// An armed non-lethal hit consumed the intent above. Its one
					// type-0 companion follows the hit's target result frames; the
					// killing branch above already owns its own companion.
					var nonLethalFlyFrame []byte
					if !resolution.ClearActiveTarget && flySelected && resolution.Actor.EntityID != 0 && uint32(resolution.Actor.EntityID) == flyEndVID {
						nonLethalFlyFrame = encodeBootstrapCreateFly(flyStartVID, flyEndVID)
					}
					deathRewardScalarAccountSaveFailed := false
					if !resolution.DeathReward.Empty() {
						attackFrames := append([][]byte(nil), frames...)
						type rewardDrop struct {
							vid  uint32
							item inventory.ItemInstance
						}
						rewardDrops := make([]rewardDrop, 0, len(resolution.DeathReward.DropVnums))
						dropOwnerMetadataValid := validRewardOwnerMetadata(sessionTicket.Login) && validRewardDropOwnerNameMetadata(previousSelected.Name)
						if len(resolution.DeathReward.DropVnums) != 0 && dropOwnerMetadataValid {
							seenVIDs := make(map[uint32]struct{}, len(resolution.DeathReward.DropVnums))
							for index, vnum := range resolution.DeathReward.DropVnums {
								if vnum == 0 {
									return gameflow.AttackResult{Accepted: true, Frames: attackFrames}
								}
								groundVID := bootstrapRewardGroundItemVID(previousSelected, vnum, index)
								if groundVID == 0 {
									return gameflow.AttackResult{Accepted: true, Frames: attackFrames}
								}
								if _, exists := seenVIDs[groundVID]; exists {
									return gameflow.AttackResult{Accepted: true, Frames: attackFrames}
								}
								seenVIDs[groundVID] = struct{}{}
								if !runtime.rewardDropTemplateAllowed(selectedPlayer, vnum) {
									continue
								}
								item := inventory.ItemInstance{ID: uint64(groundVID), Vnum: vnum, Count: 1}
								if sharedWorld != nil && sharedWorld.GroundItemExists(groundVID) {
									continue
								}
								rewardDrops = append(rewardDrops, rewardDrop{vid: groundVID, item: item})
							}
						}
						if resolution.DeathReward.Experience != 0 || resolution.DeathReward.Gold != 0 {
							reward, rewardOK := selectedPlayer.ApplyStaticActorDeathReward(worldruntime.StaticActorDeathReward{Experience: resolution.DeathReward.Experience, Gold: resolution.DeathReward.Gold})
							if !rewardOK || reward.GoldAfter > uint64(math.MaxInt32) || reward.GoldAfter < reward.GoldBefore || reward.Gold > uint64(math.MaxInt32) || reward.Experience > uint64(math.MaxInt32) {
								selectedPlayer.SetLiveGold(previousSelected.Gold)
								selectedPlayer.SetLivePoint(bootstrapExperiencePointType, previousSelected.Points[bootstrapExperiencePointType])
								refreshLiveCharacterRegistration()
							} else {
								updatedSelected := selectedPlayer.LiveCharacter()
								persistedSelected := selectedPlayer.PersistedSnapshot()
								persistedSelected.Gold = updatedSelected.Gold
								persistedSelected.Points[bootstrapExperiencePointType] = updatedSelected.Points[bootstrapExperiencePointType]
								updatedCharacters, ok := selectedCharacterSnapshotUpdate(sessionTicket.Characters, selectedPlayer.SessionLink().CharacterIndex, persistedSelected)
								if !ok || !saveAccountSnapshot(accounts, sessionTicket.Login, sessionTicket.Empire, updatedCharacters) {
									deathRewardScalarAccountSaveFailed = true
									selectedPlayer.SetLiveGold(previousSelected.Gold)
									selectedPlayer.SetLivePoint(bootstrapExperiencePointType, previousSelected.Points[bootstrapExperiencePointType])
									refreshLiveCharacterRegistration()
								} else {
									sessionTicket.Characters = updatedCharacters
									selectedPlayer.SetPersistedSnapshot(persistedSelected)
									refreshLiveCharacterRegistration()
									if ownsLiveSharedWorldSession() {
										sharedWorld.UpdateCharacter(sharedWorldID, updatedSelected)
									}
									if reward.Experience != 0 {
										frames = append(frames, worldproto.EncodePlayerPointChange(worldproto.PlayerPointChangePacket{
											VID:    previousSelected.VID,
											Type:   bootstrapExperiencePointType,
											Amount: int32(reward.Experience),
											Value:  reward.ExperienceAfter,
										}))
									}
									if reward.Gold != 0 {
										frames = append(frames, worldproto.EncodePlayerPointChange(worldproto.PlayerPointChangePacket{
											VID:    previousSelected.VID,
											Type:   bootstrapGoldPointType,
											Amount: int32(reward.Gold),
											Value:  int32(reward.GoldAfter),
										}))
									}
								}
							}
						}
						if len(rewardDrops) != 0 {
							partyRoll := len(rewardDrops) == 1
							for _, drop := range rewardDrops {
								ownerID := sharedWorldID
								ownerLogin := sessionTicket.Login
								owner := previousSelected
								if partyRoll && ownsLiveSharedWorldSession() {
									if picked, ok := sharedWorld.PickKillRewardPartyOwner(drop.item.Vnum, 0, sharedWorldID, sessionTicket.Login, previousSelected); ok {
										ownerID = picked.EntityID
										ownerLogin = picked.Login
										owner = picked.Character
									}
								}
								frames = append(frames,
									itemproto.EncodeGroundAdd(itemproto.GroundAddPacket{VID: drop.vid, Vnum: drop.item.Vnum, X: previousSelected.X, Y: previousSelected.Y, Z: previousSelected.Z}),
									itemproto.EncodeOwnership(itemproto.OwnershipPacket{VID: drop.vid, OwnerName: owner.Name}),
								)
								if ownsLiveSharedWorldSession() {
									sharedWorld.RegisterGroundItemWithPickupRangeAt(ownerID, ownerLogin, owner, previousSelected, drop.vid, drop.item, templatePickupRange(runtime, drop.item.Vnum))
								}
							}
						}
					}
					if resolution.ClearActiveTarget && !deathRewardScalarAccountSaveFailed {
						if credit, ok := runtime.sharedWorld.StaticActorKillQuestCredit(resolution.Actor.EntityID); ok {
							if ok, err := runtime.killQuestRequireGateSatisfied(previousSelected.Name, credit); err == nil && ok {
								transitionResult, err := runtime.ApplyQuestStateTransition(queststate.Transition{
									Character: previousSelected.Name,
									QuestRef:  credit.QuestRef,
									Flag:      credit.QuestFlag,
									From:      credit.QuestFrom,
									To:        credit.QuestTo,
								})
								if err == nil && transitionResult.Result.Applied {
									frames = append(frames, chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
										Type:    chatproto.ChatTypeInfo,
										VID:     0,
										Empire:  0,
										Message: credit.Text,
									}))
								}
							}
						}
					}
					attackFrames := append([][]byte(nil), frames...)
					if resolution.ClearActiveTarget {
						if resolution.Actor.EntityID != 0 {
							runtime.clearSpawnGroupChaseStep(resolution.Actor.EntityID)
							runtime.clearSpawnGroupHomewardStep(resolution.Actor.EntityID)
						}
					} else if resolution.Actor.EntityID != 0 {
						runtime.syncSpawnGroupChaseStepScheduleForEntity(resolution.Actor.EntityID)
						runtime.applySpawnGroupPackAssistEngagement(resolution.Actor.EntityID, sharedWorldID)
					}
					retaliation, ok, clearTarget := contentPracticeMobRetaliationPointChange(runtime, selectedPlayer, resolution.Actor, resolution.ClearActiveTarget)
					if !ok {
						if len(nonLethalFlyFrame) != 0 {
							// Standalone and retaliation-less hits end here: the
							// companion follows their TARGET/DAMAGE_INFO frames and
							// precedes any sitting STUN presentation.
							frames = append(frames, nonLethalFlyFrame)
							sharedWorld.EnqueueStaticActorFramesToVisiblePeers(resolution.Actor.EntityID, sharedWorldID, [][]byte{nonLethalFlyFrame})
						}
						maybeEnqueueSittingStandaloneDummyStun(runtime, sharedWorldID, pending, activeCharacterPosition, resolution)
						return gameflow.AttackResult{Accepted: true, Frames: frames}
					}
					frames = append(frames, encodePlayerPointChangeFrame(previousSelected.VID, retaliation))
					ownerRetaliationDamageInfo := encodePracticeMobOwnerRetaliationDamageInfoFrame(previousSelected.VID, retaliation)
					var stablePeerFrames [][]byte
					if clearTarget {
						clearActiveCombatTarget()
						sharedWorld.ClearStaticActorCombatEngagement(resolution.Actor.EntityID, sharedWorldID)
						runtime.clearSpawnGroupChaseStep(resolution.Actor.EntityID)
						deadRaw := worldproto.EncodeDead(worldproto.DeadPacket{VID: previousSelected.VID})
						frames = append(frames, deadRaw)
						frames = append(frames, combatproto.EncodeServerClearTarget())
						if len(resolution.SelfPostMutationFrames) != 0 {
							frames = append(frames, resolution.SelfPostMutationFrames...)
						}
						if len(nonLethalFlyFrame) != 0 {
							frames = append(frames, nonLethalFlyFrame)
						}
						frames = append(frames, ownerRetaliationDamageInfo)
						stablePeerFrames = [][]byte{deadRaw}
						if len(resolution.PeerPostMutationFrames) != 0 {
							stablePeerFrames = append(stablePeerFrames, resolution.PeerPostMutationFrames...)
						}
						stablePeerFrames = append(stablePeerFrames, ownerRetaliationDamageInfo)
					}
					persistedFrames, ok := commitSelectedDeathFloorPersistenceFrames(selectedPlayer, previousSelected, frames, stablePeerFrames)
					if !ok {
						return gameflow.AttackResult{Accepted: true, Frames: attackFrames}
					}
					if !clearTarget && len(resolution.SelfPostMutationFrames) != 0 {
						persistedFrames = append(persistedFrames, resolution.SelfPostMutationFrames...)
						if ownsLiveSharedWorldSession() && len(resolution.PeerPostMutationFrames) != 0 {
							sharedWorld.EnqueueStaticActorFramesToVisiblePeers(resolution.Actor.EntityID, sharedWorldID, resolution.PeerPostMutationFrames)
						}
					}
					if len(nonLethalFlyFrame) != 0 {
						// Owner: directly after the target DAMAGE_INFO and before the
						// owner retaliation echo (the floor stream already holds it in
						// that slot). Peers: after their existing fanout for this hit.
						if !clearTarget {
							persistedFrames = append(persistedFrames, nonLethalFlyFrame)
						}
						sharedWorld.EnqueueStaticActorFramesToVisiblePeers(resolution.Actor.EntityID, sharedWorldID, [][]byte{nonLethalFlyFrame})
					}
					if !clearTarget {
						persistedFrames = append(persistedFrames, ownerRetaliationDamageInfo)
						if ownsLiveSharedWorldSession() {
							sharedWorld.EnqueueToVisibleSessions(sharedWorldID, selectedPlayer.LiveCharacter(), [][]byte{ownerRetaliationDamageInfo})
						}
					}
					persistedFrames = appendPostFloorContextCloseFrames(persistedFrames, clearTarget)
					if !resolution.ClearActiveTarget && !clearTarget {
						scheduleFirstPracticeMobServerOriginRetaliation(resolution.ActiveTargetVID, resolution.ActiveTargetSnapshotVersion)
					}
					return gameflow.AttackResult{Accepted: true, Frames: persistedFrames}
				},
				HandleShopBuy: func(packet shopproto.ClientBuyPacket) gameflow.ShopResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					selectedPlayer, ok := currentSelectedPlayer()
					if !ok {
						return gameflow.ShopResult{Accepted: false}
					}
					if hasActiveMerchantBuy {
						frames, ok := executeActiveMerchantBuy(selectedPlayer, uint16(packet.CatalogSlot), true)
						if !ok {
							return gameflow.ShopResult{Accepted: false}
						}
						return gameflow.ShopResult{Accepted: true, Frames: frames}
					}
					refreshGuestMyShopBrowseFlag()
					if activeGuestMyShopHostVID != 0 {
						frames, ok := executeActiveGuestMyShopBuy(selectedPlayer, packet.CatalogSlot)
						if !ok {
							return gameflow.ShopResult{Accepted: false}
						}
						return gameflow.ShopResult{Accepted: true, Frames: frames}
					}
					return gameflow.ShopResult{Accepted: false}
				},
				HandleShopSell: func(packet shopproto.ClientSellPacket) gameflow.ShopResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					selectedPlayer, ok := currentSelectedPlayer()
					if !ok {
						return gameflow.ShopResult{Accepted: false}
					}
					frames, ok := executeActiveMerchantSell(selectedPlayer, inventory.SlotIndex(packet.Slot), 0, false, true)
					if !ok {
						return gameflow.ShopResult{Accepted: false}
					}
					return gameflow.ShopResult{Accepted: true, Frames: frames}
				},
				HandleShopSell2: func(packet shopproto.ClientSell2Packet) gameflow.ShopResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					selectedPlayer, ok := currentSelectedPlayer()
					if !ok {
						return gameflow.ShopResult{Accepted: false}
					}
					frames, ok := executeActiveMerchantSell(selectedPlayer, inventory.SlotIndex(packet.Slot), uint16(packet.Count), true, true)
					if !ok {
						return gameflow.ShopResult{Accepted: false}
					}
					return gameflow.ShopResult{Accepted: true, Frames: frames}
				},
				HandleShopClose: func() gameflow.ShopResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					if hasActiveMerchantBuy && activeMerchantBuy.TargetVID != 0 {
						clearActiveMerchantBuy()
						return gameflow.ShopResult{Accepted: true, Frames: [][]byte{shopproto.EncodeServerEnd()}}
					}
					refreshGuestMyShopBrowseFlag()
					if activeGuestMyShopHostVID == 0 {
						return gameflow.ShopResult{Accepted: false}
					}
					clearActiveGuestMyShopBrowse()
					return gameflow.ShopResult{Accepted: true, Frames: [][]byte{shopproto.EncodeServerEnd()}}
				},
				HandleMyShop: func(packet shopproto.ClientMyShopPacket) gameflow.ShopResult {
					stateMu.Lock()
					defer stateMu.Unlock()

					selectedPlayer, ok := currentSelectedPlayer()
					if !ok || selectedPlayerAtBootstrapHPFloor(selectedPlayer) || !ownsLiveSharedWorldSession() {
						return gameflow.ShopResult{Accepted: false}
					}
					sign := strings.TrimRight(packet.Sign, "\x00")
					if strings.TrimSpace(sign) == "" || len(packet.Items) == 0 {
						return gameflow.ShopResult{Accepted: false}
					}
					if hasActiveMerchantBuy || hasActiveSafeboxOpen || hasActiveRefineDialog || hasActiveCubeOpen {
						return gameflow.ShopResult{
							Accepted: true,
							Frames: [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
								Type:    chatproto.ChatTypeInfo,
								VID:     0,
								Empire:  0,
								Message: exchangeRequesterMerchantBusyInfoMessage,
							})},
						}
					}
					if selectedPlayer.EquipmentSlotOccupied(inventory.EquipmentSlotBody) {
						return gameflow.ShopResult{
							Accepted: true,
							Frames: [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
								Type:    chatproto.ChatTypeInfo,
								VID:     0,
								Empire:  0,
								Message: myShopOpenArmorRequiredInfoMessage,
							})},
						}
					}
					if hasActiveMyShopOpen {
						return gameflow.ShopResult{
							Accepted: true,
							Frames:   closeActiveMyShopOpenFrames(),
						}
					}
					var listedPriceSum uint64
					for _, stockItem := range packet.Items {
						listedPriceSum += uint64(stockItem.Price)
					}
					if selectedPlayer.LiveGold()+listedPriceSum > uint64(math.MaxInt32) {
						return gameflow.ShopResult{
							Accepted: true,
							Frames: [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
								Type:    chatproto.ChatTypeInfo,
								VID:     0,
								Empire:  0,
								Message: myShopOpenGoldOverflowInfoMessage,
							})},
						}
					}
					if myShopOpenSignContainsBanword(sign) {
						return gameflow.ShopResult{
							Accepted: true,
							Frames: [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
								Type:    chatproto.ChatTypeInfo,
								VID:     0,
								Empire:  0,
								Message: myShopOpenBanwordInfoMessage,
							})},
						}
					}
					seenCells := make(map[uint16]struct{}, len(packet.Items))
					seenDisplay := make(map[uint8]struct{}, len(packet.Items))
					stock := make([]myShopStockRow, 0, len(packet.Items))
					for _, stockItem := range packet.Items {
						if stockItem.Price == 0 {
							return gameflow.ShopResult{Accepted: false}
						}
						liveItem, stockCell, equippedStock, ok := resolveMyShopOpenStockItem(selectedPlayer, stockItem.Position)
						if !ok {
							return gameflow.ShopResult{Accepted: false}
						}
						if int(stockItem.DisplayPos) >= shopproto.ShopHostItemMax {
							return gameflow.ShopResult{Accepted: false}
						}
						if _, exists := seenCells[stockCell]; exists {
							return gameflow.ShopResult{Accepted: false}
						}
						if _, exists := seenDisplay[stockItem.DisplayPos]; exists {
							return gameflow.ShopResult{Accepted: false}
						}
						seenCells[stockCell] = struct{}{}
						seenDisplay[stockItem.DisplayPos] = struct{}{}
						template, ok := runtime.itemTemplates[liveItem.Vnum]
						if !ok || !itemcatalog.ValidTemplate(template) {
							return gameflow.ShopResult{Accepted: false}
						}
						if liveItem.Count == 0 || liveItem.Vnum != stockItem.Vnum || liveItem.Count != uint16(stockItem.Count) || liveItem.Count > template.MaxCount {
							return gameflow.ShopResult{Accepted: false}
						}
						if template.AntiGive || template.AntiMyShop {
							message := myShopOpenCashItemInfoMessage
							if authored := strings.TrimSpace(template.MyShopRejectText); authored != "" {
								message = authored
							}
							return gameflow.ShopResult{
								Accepted: true,
								Frames: [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
									Type:    chatproto.ChatTypeInfo,
									VID:     0,
									Empire:  0,
									Message: message,
								})},
							}
						}
						if equippedStock || liveItem.Equipped {
							return gameflow.ShopResult{
								Accepted: true,
								Frames: [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
									Type:    chatproto.ChatTypeInfo,
									VID:     0,
									Empire:  0,
									Message: myShopOpenEquippedItemInfoMessage,
								})},
							}
						}
						if liveItem.Locked {
							return gameflow.ShopResult{
								Accepted: true,
								Frames: [][]byte{chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
									Type:    chatproto.ChatTypeInfo,
									VID:     0,
									Empire:  0,
									Message: myShopOpenLockedItemInfoMessage,
								})},
							}
						}
						stock = append(stock, myShopStockRow{
							DisplayPos: stockItem.DisplayPos,
							Vnum:       stockItem.Vnum,
							Count:      stockItem.Count,
							Price:      stockItem.Price,
							Cell:       stockCell,
						})
					}
					listedCells := make(map[inventory.SlotIndex]struct{}, len(stock))
					for _, row := range stock {
						listedCells[inventory.SlotIndex(row.Cell)] = struct{}{}
					}
					if selectedPlayer.HasCarriedItemExcludingSlots(myShopOpenSilkBagVnum, listedCells) {
						previousSelected := selectedPlayer.LiveCharacter()
						deactivated, ok := deactivateMyShopOpenAutoPotionSockets(selectedPlayer, stock, runtime.itemTemplates)
						if !ok {
							selectedPlayer.ApplyPersistedSnapshot(previousSelected)
							return gameflow.ShopResult{Accepted: false}
						}
						deactivateFrames := make([][]byte, 0, len(deactivated))
						for _, item := range deactivated {
							frame, err := encodeInventoryItemUpdateFrameWithTemplates(item, runtime.itemTemplates)
							if err != nil {
								selectedPlayer.ApplyPersistedSnapshot(previousSelected)
								return gameflow.ShopResult{Accepted: false}
							}
							deactivateFrames = append(deactivateFrames, frame)
						}
						if len(deactivated) > 0 {
							updatedSelected := selectedPlayer.LiveCharacter()
							persistedSelected := selectedPlayer.PersistedSnapshot()
							persistedSelected.Inventory = updatedSelected.Inventory
							updatedCharacters, ok := selectedCharacterSnapshotUpdate(sessionTicket.Characters, selectedPlayer.SessionLink().CharacterIndex, persistedSelected)
							if !ok || !saveAccountSnapshot(accounts, sessionTicket.Login, sessionTicket.Empire, updatedCharacters) {
								selectedPlayer.ApplyPersistedSnapshot(previousSelected)
								return gameflow.ShopResult{Accepted: false}
							}
							sessionTicket.Characters = updatedCharacters
							selectedPlayer.SetPersistedSnapshot(persistedSelected)
							refreshLiveCharacterRegistration()
							if ownsLiveSharedWorldSession() {
								sharedWorld.UpdateCharacter(sharedWorldID, updatedSelected)
							}
						}
						live := selectedPlayer.LiveCharacter()
						rememberMyShopUnitPricesFromStock(stock)
						if !persistMyShopUnitPricesFromRemembered(previousSelected) {
							selectedPlayer.ApplyPersistedSnapshot(previousSelected)
							return gameflow.ShopResult{Accepted: false}
						}
						setActiveMyShopOpen(sign, stock)
						signFrame := shopproto.EncodeServerShopSign(shopproto.ServerShopSignPacket{
							VID:  live.VID,
							Sign: sign,
						})
						frames := append(append([][]byte{}, deactivateFrames...), prependExchangeCloseFrame([][]byte{signFrame})...)
						enqueueMyShopSignAroundBroadcast([][]byte{signFrame})
						return gameflow.ShopResult{
							Accepted: true,
							Frames:   frames,
						}
					}
					previousSelected := selectedPlayer.LiveCharacter()
					bagConsume, ok := selectedPlayer.ConsumeCarriedItemsExcludingSlots(
						[]player.CarriedItemConsumeRequirement{{ItemVnum: myShopOpenShopBagVnum, Count: 1}},
						listedCells,
					)
					if !ok {
						return gameflow.ShopResult{Accepted: false}
					}
					bagFrames, err := carriedItemConsumeResultFrames(bagConsume, runtime.itemTemplates)
					if err != nil {
						selectedPlayer.ApplyPersistedSnapshot(previousSelected)
						return gameflow.ShopResult{Accepted: false}
					}
					for _, change := range bagConsume.Changes {
						if !change.ItemRemoved {
							continue
						}
						quickslotFrames, ok := itemRemovalQuickslotSyncFrames(selectedPlayer, change.Slot)
						if !ok {
							selectedPlayer.ApplyPersistedSnapshot(previousSelected)
							return gameflow.ShopResult{Accepted: false}
						}
						bagFrames = append(bagFrames, quickslotFrames...)
					}
					deactivated, ok := deactivateMyShopOpenAutoPotionSockets(selectedPlayer, stock, runtime.itemTemplates)
					if !ok {
						selectedPlayer.ApplyPersistedSnapshot(previousSelected)
						return gameflow.ShopResult{Accepted: false}
					}
					for _, item := range deactivated {
						frame, err := encodeInventoryItemUpdateFrameWithTemplates(item, runtime.itemTemplates)
						if err != nil {
							selectedPlayer.ApplyPersistedSnapshot(previousSelected)
							return gameflow.ShopResult{Accepted: false}
						}
						bagFrames = append(bagFrames, frame)
					}
					updatedSelected := selectedPlayer.LiveCharacter()
					persistedSelected := selectedPlayer.PersistedSnapshot()
					persistedSelected.Inventory = updatedSelected.Inventory
					persistedSelected.Quickslots = updatedSelected.Quickslots
					updatedCharacters, ok := selectedCharacterSnapshotUpdate(sessionTicket.Characters, selectedPlayer.SessionLink().CharacterIndex, persistedSelected)
					if !ok || !saveAccountSnapshot(accounts, sessionTicket.Login, sessionTicket.Empire, updatedCharacters) {
						selectedPlayer.ApplyPersistedSnapshot(previousSelected)
						return gameflow.ShopResult{Accepted: false}
					}
					sessionTicket.Characters = updatedCharacters
					selectedPlayer.SetPersistedSnapshot(persistedSelected)
					refreshLiveCharacterRegistration()
					if ownsLiveSharedWorldSession() {
						sharedWorld.UpdateCharacter(sharedWorldID, updatedSelected)
					}
					live := selectedPlayer.LiveCharacter()
					setActiveMyShopOpen(sign, stock)
					signFrame := shopproto.EncodeServerShopSign(shopproto.ServerShopSignPacket{
						VID:  live.VID,
						Sign: sign,
					})
					frames := append(append([][]byte{}, bagFrames...), prependExchangeCloseFrame([][]byte{signFrame})...)
					enqueueMyShopSignAroundBroadcast([][]byte{signFrame})
					return gameflow.ShopResult{
						Accepted: true,
						Frames:   frames,
					}
				},
			},
		})
		return newQueuedSessionFlow(inner, pending, func() {
			runtime.flushReadyStaticActorRespawns()
			runtime.flushDueSpawnGroupReturnSteps()
			runtime.flushDueSpawnGroupHomewardSteps()
			runtime.flushDueSpawnGroupRoamSteps()
			runtime.flushPendingSpawnGroupHomewardChangeSpeed()
			runtime.flushDueSpawnGroupChaseSteps()
			runtime.flushProximitySpawnGroupAggroAcquisition()
			if runtime.sharedWorld != nil {
				runtime.sharedWorld.FlushDueGroundItemOwnershipReleases()
			}
			stateMu.Lock()
			defer stateMu.Unlock()
			armPracticeMobServerOriginRetaliationFromProximityEngagement()
			flushPendingPracticeMobServerOriginRetaliation(pending)
			runtime.flushPendingSpawnGroupChaseChangeSpeed()
		}, func() {
			stateMu.Lock()
			leaveID := sharedWorldID
			shouldLeave := joinedSharedWorld
			joinedSharedWorld = false
			clearActiveMerchantBuy()
			clearPendingSafeboxPasswordChallenge()
			if hasActiveSafeboxOpen {
				setActiveSafeboxOpen(0, false)
				armSafeboxReopenCooldown()
			} else {
				setActiveSafeboxOpen(0, false)
			}
			clearActiveSafeboxItems()
			setActiveMallOpen(0, false)
			setActiveBeltOpen(false)
			setActiveRefineDialog(refineDialogPresentation{}, false)
			setActiveCubeOpen(false, 0)
			clearActiveMyShopOpen()
			clearActiveGuestMyShopBrowse()
			clearActiveCombatTarget()
			clearLiveCharacterRegistration()
			stateMu.Unlock()
			if shouldLeave {
				sharedWorld.Leave(leaveID)
			}
		})
	}
	return runtime, nil
}

func parsePort(addr string) (uint16, error) {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 0, ErrInvalidLegacyAddr
	}

	parsed, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return 0, ErrInvalidLegacyAddr
	}

	return uint16(parsed), nil
}

func parseIPv4(addr string) (uint32, error) {
	ip := net.ParseIP(addr).To4()
	if ip == nil {
		return 0, ErrInvalidPublicAddr
	}

	return binary.LittleEndian.Uint32(ip), nil
}

func defaultKeyChallenge() control.KeyChallengePacket {
	return control.KeyChallengePacket{
		ServerPublicKey: sequentialBytes32(0x00),
		Challenge:       sequentialBytes32(0x20),
		ServerTime:      0x01020304,
	}
}

func defaultKeyComplete() control.KeyCompletePacket {
	return control.KeyCompletePacket{
		EncryptedToken: sequentialBytes48(0x80),
		Nonce:          sequentialBytes24(0xb0),
	}
}

func issueLoginTicket(store loginticket.Store, login string, empire uint8, characters []loginticket.Character, generateLoginKey loginKeyGenerator) (uint32, bool) {
	for range 8 {
		loginKey, err := generateLoginKey()
		if err != nil || loginKey == 0 {
			continue
		}

		err = store.Issue(loginticket.Ticket{
			Login:      login,
			LoginKey:   loginKey,
			Empire:     empire,
			Characters: cloneCharacters(characters),
		})
		if err == nil {
			return loginKey, true
		}
		if errors.Is(err, loginticket.ErrTicketExists) {
			continue
		}
		return 0, false
	}

	return 0, false
}

func loadOrCreateAccount(store accountstore.Store, login string) (accountstore.Account, bool) {
	if store == nil {
		characters := cloneCharacters(stubCharacters())
		return accountstore.Account{Login: login, Empire: ticketEmpire(loginticket.Ticket{Characters: characters}), Characters: characters}, true
	}
	account, err := store.Load(login)
	if err == nil {
		// This process owns only its local channel. A persisted assignment on
		// another channel cannot be satisfied by a local login or routed away.
		if !account.MatchesLocalChannel(accountstore.DefaultLocalChannelID) {
			return accountstore.Account{}, false
		}
		if normalized, changed := normalizeBootstrapStubAccount(account); changed {
			if err := store.Save(normalized); err != nil {
				return accountstore.Account{}, false
			}
			account = normalized
		}
		account.Characters = cloneCharacters(account.Characters)
		return account, true
	}
	if !errors.Is(err, accountstore.ErrAccountNotFound) {
		return accountstore.Account{}, false
	}
	characters := cloneCharacters(stubCharacters())
	account = accountstore.Account{Login: login, Empire: ticketEmpire(loginticket.Ticket{Characters: characters}), Characters: characters}
	if err := store.Save(account); err != nil {
		return accountstore.Account{}, false
	}
	account.Characters = cloneCharacters(account.Characters)
	return account, true
}

func normalizeBootstrapStubAccount(account accountstore.Account) (accountstore.Account, bool) {
	if !strings.EqualFold(account.Login, StubLogin) {
		return account, false
	}
	characters := cloneCharacters(account.Characters)
	changed := false
	for i, character := range characters {
		if character.ID == 0 || character.Name != "MkmkWar" {
			continue
		}
		if character.MapIndex != bootstrapMapIndex || character.X != legacyFakeStubMkmkWarX || character.Y != legacyFakeStubMkmkWarY {
			continue
		}
		character.X = bootstrapShinsooYonganStartX
		character.Y = bootstrapShinsooYonganStartY
		characters[i] = character
		changed = true
	}
	if !changed {
		return account, false
	}
	account.Characters = characters
	return account, true
}

func saveAccountSnapshot(store accountstore.Store, login string, empire uint8, characters []loginticket.Character) bool {
	if store == nil {
		return true
	}
	return store.Save(accountstore.Account{Login: login, Empire: empire, Characters: cloneCharacters(characters)}) == nil
}

// purgeDeletedCharacterState removes the durable per-character state of a
// character that is being deleted and returns a restore func that puts back
// what was removed. The restore func is nil only when the error is non-nil,
// in which case everything already removed has been restored.
type purgeDeletedCharacterState func(deleted loginticket.Character) (restore func(), err error)

// removeDeletedCharacterDurableState drops the warehouse row, the mall cells
// (store and in-memory seed) and the quest flags that belong to a character
// being deleted, so a character created later in the freed slot never inherits
// them: character ids are allocated per account slot and can repeat, and quest
// flags are keyed by name. A store that holds nothing for the character is not
// written. Steps run one after another and each holds only its own store lock;
// when a step fails the earlier ones are undone on a best-effort basis.
func (r *gameRuntime) removeDeletedCharacterDurableState(login string, deleted loginticket.Character) (func(), error) {
	if r == nil || deleted.ID == 0 {
		return func() {}, nil
	}
	login = strings.TrimSpace(login)
	var undo []func() error
	restore := func() {
		for i := len(undo) - 1; i >= 0; i-- {
			_ = undo[i]()
		}
	}
	steps := []func() (func() error, error){
		func() (func() error, error) { return r.removeDeletedCharacterWarehouse(login, deleted.ID) },
		func() (func() error, error) { return r.removeDeletedCharacterMall(login, deleted.ID) },
		func() (func() error, error) { return r.removeDeletedCharacterQuestFlags(deleted.Name) },
	}
	for _, step := range steps {
		undoStep, err := step()
		if err != nil {
			restore()
			return nil, err
		}
		if undoStep != nil {
			undo = append(undo, undoStep)
		}
	}
	return restore, nil
}

func (r *gameRuntime) removeDeletedCharacterWarehouse(login string, characterID uint32) (func() error, error) {
	if r.safeboxStore == nil {
		return nil, nil
	}
	r.safeboxPersistMu.Lock()
	defer r.safeboxPersistMu.Unlock()
	snapshot, err := safeboxstore.LoadOrEmpty(r.safeboxStore)
	if err != nil {
		return nil, err
	}
	next, row, removed, err := safeboxstore.RemoveCharacter(snapshot, login, characterID)
	if err != nil {
		return nil, err
	}
	if !removed {
		return nil, nil
	}
	if err := r.safeboxStore.Save(next); err != nil {
		return nil, err
	}
	return func() error {
		r.safeboxPersistMu.Lock()
		defer r.safeboxPersistMu.Unlock()
		current, err := safeboxstore.LoadOrEmpty(r.safeboxStore)
		if err != nil {
			return err
		}
		restored, err := safeboxstore.PutCharacter(current, row)
		if err != nil {
			return err
		}
		return r.safeboxStore.Save(restored)
	}, nil
}

func (r *gameRuntime) removeDeletedCharacterMall(login string, characterID uint32) (func() error, error) {
	var undoStore func() error
	if r.mallStore != nil {
		undo, err := r.removeDeletedCharacterMallStoreRow(login, characterID)
		if err != nil {
			return nil, err
		}
		undoStore = undo
	}
	key := mallCharacterKey(login, characterID)
	r.mallSeedMu.Lock()
	seed, hadSeed := r.mallSeedCells[key]
	delete(r.mallSeedCells, key)
	r.mallSeedMu.Unlock()
	if undoStore == nil && !hadSeed {
		return nil, nil
	}
	return func() error {
		if hadSeed {
			r.mallSeedMu.Lock()
			if r.mallSeedCells == nil {
				r.mallSeedCells = make(map[string]map[uint8]inventory.ItemInstance)
			}
			r.mallSeedCells[key] = seed
			r.mallSeedMu.Unlock()
		}
		if undoStore != nil {
			return undoStore()
		}
		return nil
	}, nil
}

func (r *gameRuntime) removeDeletedCharacterMallStoreRow(login string, characterID uint32) (func() error, error) {
	r.mallPersistMu.Lock()
	defer r.mallPersistMu.Unlock()
	snapshot, err := safeboxstore.LoadMallOrEmpty(r.mallStore)
	if err != nil {
		return nil, err
	}
	hasRow := false
	for _, row := range snapshot.Characters {
		if strings.TrimSpace(row.Login) == login && row.CharacterID == characterID {
			hasRow = true
			break
		}
	}
	if !hasRow {
		return nil, nil
	}
	cells := safeboxstore.MallCharacterCells(snapshot, login, characterID)
	next, err := safeboxstore.ReplaceMallCharacterCells(snapshot, login, characterID, nil)
	if err != nil {
		return nil, err
	}
	if err := r.mallStore.Save(next); err != nil {
		return nil, err
	}
	return func() error {
		r.mallPersistMu.Lock()
		defer r.mallPersistMu.Unlock()
		current, err := safeboxstore.LoadMallOrEmpty(r.mallStore)
		if err != nil {
			return err
		}
		restored, err := safeboxstore.ReplaceMallCharacterCells(current, login, characterID, cells)
		if err != nil {
			return err
		}
		return r.mallStore.Save(restored)
	}, nil
}

func (r *gameRuntime) removeDeletedCharacterQuestFlags(name string) (func() error, error) {
	name = strings.TrimSpace(name)
	if r.questStateStore == nil || name == "" {
		return nil, nil
	}
	r.questStateMu.Lock()
	defer r.questStateMu.Unlock()
	snapshot, err := r.questStateStore.Load()
	if err != nil {
		if errors.Is(err, queststate.ErrSnapshotNotFound) {
			return nil, nil
		}
		return nil, err
	}
	next, removed, err := queststate.RemoveCharacterFlags(snapshot, name)
	if err != nil {
		return nil, err
	}
	if len(removed) == 0 {
		return nil, nil
	}
	if err := r.questStateStore.Save(next); err != nil {
		return nil, err
	}
	return func() error {
		r.questStateMu.Lock()
		defer r.questStateMu.Unlock()
		current, err := r.questStateStore.Load()
		if err != nil {
			if !errors.Is(err, queststate.ErrSnapshotNotFound) {
				return err
			}
			current = queststate.Snapshot{}
		}
		restored, err := queststate.PutFlags(current, removed)
		if err != nil {
			return err
		}
		return r.questStateStore.Save(restored)
	}, nil
}

func deleteCharacterFromTicket(store accountstore.Store, login string, empire uint8, characters []loginticket.Character, packet worldproto.CharacterDeletePacket, purge purgeDeletedCharacterState) ([]loginticket.Character, uint8, bool) {
	index := int(packet.Index)
	if index < 0 || index >= len(characters) {
		return nil, 0, false
	}
	if strings.TrimSpace(packet.PrivateCode) == "" {
		return nil, 0, false
	}
	if characters[index].ID == 0 {
		return nil, 0, false
	}
	var restore func()
	if purge != nil {
		var err error
		restore, err = purge(characters[index])
		if err != nil {
			return nil, 0, false
		}
	}
	updatedCharacters := cloneCharacters(characters)
	updatedCharacters[index] = loginticket.Character{}
	if !saveAccountSnapshot(store, login, empire, updatedCharacters) {
		if restore != nil {
			restore()
		}
		return nil, 0, false
	}
	return updatedCharacters, packet.Index, true
}

func cloneBootstrapTransferTriggers(triggers []bootstrapTransferTrigger) []bootstrapTransferTrigger {
	if len(triggers) == 0 {
		return nil
	}
	cloned := make([]bootstrapTransferTrigger, len(triggers))
	copy(cloned, triggers)
	return cloned
}

func findBootstrapTransferTrigger(triggers []bootstrapTransferTrigger, selected loginticket.Character, x int32, y int32) (bootstrapTransferTrigger, bool) {
	for _, trigger := range triggers {
		if trigger.SourceMapIndex != selected.MapIndex || trigger.SourceMapIndex == 0 {
			continue
		}
		if trigger.SourceX != x || trigger.SourceY != y || trigger.TargetMapIndex == 0 {
			continue
		}
		return trigger, true
	}
	return bootstrapTransferTrigger{}, false
}

func updateSelectedCharacterPosition(store accountstore.Store, login string, empire uint8, characters []loginticket.Character, selectedIndex uint8, x int32, y int32) ([]loginticket.Character, loginticket.Character, bool) {
	index := int(selectedIndex)
	if index < 0 || index >= len(characters) {
		return nil, loginticket.Character{}, false
	}
	selected := characters[index]
	if selected.ID == 0 {
		return nil, loginticket.Character{}, false
	}
	selected.X = x
	selected.Y = y
	updatedCharacters, ok := selectedCharacterSnapshotUpdate(characters, selectedIndex, selected)
	if !ok {
		return nil, loginticket.Character{}, false
	}
	if !saveAccountSnapshot(store, login, empire, updatedCharacters) {
		return nil, loginticket.Character{}, false
	}
	return updatedCharacters, selected, true
}

func updateSelectedCharacterLocation(store accountstore.Store, login string, empire uint8, characters []loginticket.Character, selectedIndex uint8, mapIndex uint32, x int32, y int32) ([]loginticket.Character, loginticket.Character, bool) {
	updatedCharacters, selected, ok := selectedCharacterLocationUpdate(characters, selectedIndex, mapIndex, x, y)
	if !ok {
		return nil, loginticket.Character{}, false
	}
	if !saveAccountSnapshot(store, login, empire, updatedCharacters) {
		return nil, loginticket.Character{}, false
	}
	return updatedCharacters, selected, true
}

func selectedCharacterLocationUpdate(characters []loginticket.Character, selectedIndex uint8, mapIndex uint32, x int32, y int32) ([]loginticket.Character, loginticket.Character, bool) {
	index := int(selectedIndex)
	if index < 0 || index >= len(characters) || mapIndex == 0 {
		return nil, loginticket.Character{}, false
	}
	selected := characters[index]
	if selected.ID == 0 {
		return nil, loginticket.Character{}, false
	}
	selected.MapIndex = mapIndex
	selected.X = x
	selected.Y = y
	updatedCharacters, ok := selectedCharacterSnapshotUpdate(characters, selectedIndex, selected)
	if !ok {
		return nil, loginticket.Character{}, false
	}
	return updatedCharacters, selected, true
}

func selectedCharacterSnapshotUpdate(characters []loginticket.Character, selectedIndex uint8, updated loginticket.Character) ([]loginticket.Character, bool) {
	index := int(selectedIndex)
	if index < 0 || index >= len(characters) || updated.ID == 0 || characters[index].ID == 0 || updated.ID != characters[index].ID {
		return nil, false
	}
	clonedUpdated := loginticket.CloneCharacters([]loginticket.Character{updated})
	if len(clonedUpdated) != 1 {
		return nil, false
	}
	clonedUpdated[0].NormalizeItemState()
	updatedCharacters := cloneCharacters(characters)
	updatedCharacters[index] = clonedUpdated[0]
	return updatedCharacters, true
}

func selectedCharacterSnapshotByIDUpdate(characters []loginticket.Character, characterID uint32, updated loginticket.Character) ([]loginticket.Character, bool) {
	if characterID == 0 || updated.ID == 0 || updated.ID != characterID {
		return nil, false
	}
	clonedUpdated := loginticket.CloneCharacters([]loginticket.Character{updated})
	if len(clonedUpdated) != 1 {
		return nil, false
	}
	clonedUpdated[0].NormalizeItemState()
	updatedCharacters := cloneCharacters(characters)
	for i := range updatedCharacters {
		if updatedCharacters[i].ID == characterID {
			updatedCharacters[i] = clonedUpdated[0]
			return updatedCharacters, true
		}
	}
	return nil, false
}

func cloneCharacters(characters []loginticket.Character) []loginticket.Character {
	return loginticket.CloneCharacters(characters)
}

func sharedWorldPlayerByVID(sharedWorld *sharedWorldRegistry, vid uint32) (worldruntime.PlayerEntity, bool) {
	if sharedWorld == nil || sharedWorld.entities == nil || vid == 0 {
		return worldruntime.PlayerEntity{}, false
	}
	return sharedWorld.entities.PlayerByVID(vid)
}

func applyVisiblePlayerItemGive(
	runtime *gameRuntime,
	accounts accountstore.Store,
	sharedWorld *sharedWorldRegistry,
	selectedPlayer *player.Runtime,
	sessionTicket *loginticket.Ticket,
	originID uint64,
	packet itemproto.ClientGivePacket,
	template itemcatalog.Template,
) ([][]byte, bool) {
	if runtime == nil || accounts == nil || sharedWorld == nil || sharedWorld.entities == nil || selectedPlayer == nil || sessionTicket == nil || originID == 0 {
		return nil, false
	}
	if packet.TargetVID == 0 || packet.Count == 0 || packet.Position.WindowType != itemproto.WindowInventory || packet.Position.Cell >= itemproto.InventoryMaxCell {
		return nil, false
	}
	if !itemcatalog.ValidTemplate(template) || template.Vnum == 0 {
		return nil, false
	}
	if template.AntiGet || template.AntiDrop || template.AntiGive || template.AntiSell || template.AntiStack || template.EquipSlot != "" {
		return nil, false
	}
	slot := inventory.SlotIndex(packet.Position.Cell)
	count := uint16(packet.Count)
	previousGiver := selectedPlayer.LiveCharacter()
	if previousGiver.ID == 0 || characterAtBootstrapHPFloor(previousGiver) || previousGiver.VID == packet.TargetVID {
		return nil, false
	}
	source, ok := carriedInventoryItemForSlot(previousGiver, slot)
	if !ok || source.ID == 0 || source.Vnum != template.Vnum || count == 0 || count > source.Count || source.Count == 0 || source.Count > template.MaxCount {
		return nil, false
	}
	partial := count < source.Count
	if partial && !template.Stackable {
		return nil, false
	}
	if !selectedPlayer.CanUseTemplate(template) {
		return nil, false
	}
	if !sharedWorld.HasVisiblePlayerTarget(originID, packet.TargetVID) {
		return nil, false
	}
	if sharedWorld.hasActiveExchange(originID) {
		return nil, false
	}
	target, ok := sharedWorldPlayerByVID(sharedWorld, packet.TargetVID)
	if !ok || target.Entity.ID == 0 || target.Entity.ID == originID || target.Character.ID == 0 || characterAtBootstrapHPFloor(target.Character) {
		return nil, false
	}
	if !sharedWorld.HasLiveSession(target.Entity.ID) {
		return nil, false
	}
	peerLogin, ok := runtime.liveCharacterLogin(target.Character.Name)
	if !ok {
		return nil, false
	}
	peerCharacter, ok := runtime.liveCharacterClone(target.Character.Name)
	if !ok || peerCharacter.ID == 0 || peerCharacter.ID != target.Character.ID || characterAtBootstrapHPFloor(peerCharacter) {
		return nil, false
	}
	if normalizeLiveCharacterName(peerCharacter.Name) != normalizeLiveCharacterName(target.Character.Name) {
		return nil, false
	}
	var transferred inventory.ItemInstance
	if partial {
		nextID := nextGiveSplitItemID(selectedPlayer, peerCharacter)
		transferred, ok = partialDroppedGroundItem(source, nextID, count)
	} else {
		transferred, ok = droppedInventoryItem(previousGiver, slot, count)
		if ok {
			transferred = giveWholeStackItemForReceiver(selectedPlayer, peerCharacter, transferred)
		}
	}
	if !ok {
		return nil, false
	}
	dropResult, ok := selectedPlayer.DropInventoryItemWithTemplate(slot, count, template)
	if !ok || !dropResult.Changed || dropResult.FromOccupied != partial {
		selectedPlayer.ApplyPersistedSnapshot(previousGiver)
		return nil, false
	}
	pickupMaxCount := uint16(0)
	if template.Stackable {
		pickupMaxCount = template.MaxCount
	}
	peerRuntime := player.NewRuntime(peerCharacter, player.SessionLink{Login: peerLogin})
	if !peerRuntime.CanUseTemplate(template) {
		selectedPlayer.ApplyPersistedSnapshot(previousGiver)
		return nil, false
	}
	pickupResult, ok := peerRuntime.PickupGroundItem(transferred, transferred.Slot, pickupMaxCount)
	if !ok {
		selectedPlayer.ApplyPersistedSnapshot(previousGiver)
		return nil, false
	}
	giverFrames, err := itemDropInventoryResultFramesWithTemplates(dropResult, runtime.itemTemplates)
	if err != nil || len(giverFrames) == 0 {
		selectedPlayer.ApplyPersistedSnapshot(previousGiver)
		return nil, false
	}
	if !dropResult.FromOccupied {
		quickslotFrames, ok := itemRemovalQuickslotSyncFrames(selectedPlayer, slot)
		if !ok {
			selectedPlayer.ApplyPersistedSnapshot(previousGiver)
			return nil, false
		}
		if len(quickslotFrames) != 0 {
			giverFrames = append(giverFrames, quickslotFrames...)
		}
	}
	peerItemFrames, ok := encodeBootstrapGroundPickupInventoryFrames(pickupResult, runtime.itemTemplates)
	if !ok {
		selectedPlayer.ApplyPersistedSnapshot(previousGiver)
		return nil, false
	}
	getFrame, err := encodeBootstrapItemGetFrame(pickupResult.Item)
	if err != nil {
		selectedPlayer.ApplyPersistedSnapshot(previousGiver)
		return nil, false
	}
	peerFrames := append(append([][]byte(nil), peerItemFrames...), getFrame)
	updatedGiver := selectedPlayer.LiveCharacter()
	updatedPeer := peerRuntime.LiveCharacter()
	if updatedGiver.ID == 0 || updatedPeer.ID == 0 || updatedPeer.ID != target.Character.ID {
		selectedPlayer.ApplyPersistedSnapshot(previousGiver)
		return nil, false
	}
	persistedGiver := selectedPlayer.PersistedSnapshot()
	if persistedGiver.ID == 0 || persistedGiver.ID != updatedGiver.ID {
		selectedPlayer.ApplyPersistedSnapshot(previousGiver)
		return nil, false
	}
	persistedGiver.Gold = updatedGiver.Gold
	persistedGiver.Inventory = updatedGiver.Inventory
	persistedGiver.Equipment = updatedGiver.Equipment
	persistedGiver.Quickslots = updatedGiver.Quickslots
	giverAccount, err := accounts.Load(sessionTicket.Login)
	if err != nil {
		selectedPlayer.ApplyPersistedSnapshot(previousGiver)
		return nil, false
	}
	peerAccount, err := accounts.Load(peerLogin)
	if err != nil {
		selectedPlayer.ApplyPersistedSnapshot(previousGiver)
		return nil, false
	}
	updatedGiverCharacters, ok := selectedCharacterSnapshotUpdate(sessionTicket.Characters, selectedPlayer.SessionLink().CharacterIndex, persistedGiver)
	if !ok {
		selectedPlayer.ApplyPersistedSnapshot(previousGiver)
		return nil, false
	}
	updatedPeerCharacters, ok := selectedCharacterSnapshotByIDUpdate(peerAccount.Characters, target.Character.ID, updatedPeer)
	if !ok {
		selectedPlayer.ApplyPersistedSnapshot(previousGiver)
		return nil, false
	}
	if !saveAccountSnapshot(accounts, giverAccount.Login, giverAccount.Empire, updatedGiverCharacters) {
		selectedPlayer.ApplyPersistedSnapshot(previousGiver)
		return nil, false
	}
	if !saveAccountSnapshot(accounts, peerAccount.Login, peerAccount.Empire, updatedPeerCharacters) {
		_ = saveAccountSnapshot(accounts, giverAccount.Login, giverAccount.Empire, giverAccount.Characters)
		selectedPlayer.ApplyPersistedSnapshot(previousGiver)
		return nil, false
	}
	if !runtime.applyLiveCharacterPersistedSnapshot(target.Character.Name, updatedPeer) {
		_ = saveAccountSnapshot(accounts, giverAccount.Login, giverAccount.Empire, giverAccount.Characters)
		_ = saveAccountSnapshot(accounts, peerAccount.Login, peerAccount.Empire, peerAccount.Characters)
		selectedPlayer.ApplyPersistedSnapshot(previousGiver)
		return nil, false
	}
	sharedWorld.UpdateCharacterWithVisibilityTransition(target.Entity.ID, target.Character, updatedPeer, nil)
	_ = sharedWorld.EnqueueToEntity(target.Entity.ID, peerFrames)
	sessionTicket.Characters = updatedGiverCharacters
	selectedPlayer.SetPersistedSnapshot(persistedGiver)
	sharedWorld.UpdateCharacterWithVisibilityTransition(originID, previousGiver, updatedGiver, nil)
	return giverFrames, true
}

func applyMyShopGuestBuy(
	runtime *gameRuntime,
	accounts accountstore.Store,
	sharedWorld *sharedWorldRegistry,
	selectedPlayer *player.Runtime,
	sessionTicket *loginticket.Ticket,
	guestEntityID uint64,
	plan myShopGuestBuyPlan,
) ([][]byte, bool) {
	if runtime == nil || accounts == nil || sharedWorld == nil || selectedPlayer == nil || sessionTicket == nil || guestEntityID == 0 || plan.GuestID == 0 || plan.HostID == 0 {
		return nil, false
	}
	selected := selectedPlayer.LiveCharacter()
	if selected.ID == 0 || selected.ID != plan.Guest.ID {
		return nil, false
	}
	hostLogin, ok := runtime.liveCharacterLogin(plan.Host.Name)
	if !ok {
		return nil, false
	}
	guestLogin, ok := runtime.liveCharacterLogin(plan.Guest.Name)
	if !ok {
		return nil, false
	}
	templates := runtime.itemTemplates
	template, ok := templates[plan.Item.Vnum]
	if !ok || !itemcatalog.ValidTemplate(template) || template.Vnum != plan.Item.Vnum {
		return nil, false
	}

	updatedHost := cloneExchangeCharacter(plan.Host)
	hostInventory := append([]inventory.ItemInstance(nil), updatedHost.Inventory...)
	hostIdx := -1
	for i, item := range hostInventory {
		if item.ID == plan.Item.ID && item.Slot == plan.Item.Slot && item.Vnum == plan.Item.Vnum && item.Count == plan.Item.Count && !item.Equipped && !item.Locked {
			hostIdx = i
			break
		}
	}
	if hostIdx < 0 {
		return nil, false
	}
	removedHostItem := hostInventory[hostIdx]
	hostAfterRemoval := append([]inventory.ItemInstance(nil), hostInventory[:hostIdx]...)
	hostAfterRemoval = append(hostAfterRemoval, hostInventory[hostIdx+1:]...)
	updatedHost.Inventory = hostAfterRemoval
	price := uint64(plan.Row.Price)
	if price == 0 || updatedHost.Gold > exchangeGoldPointChangeCarrierMax || price > exchangeGoldPointChangeCarrierMax || updatedHost.Gold > exchangeGoldPointChangeCarrierMax-price {
		return nil, false
	}
	updatedHost.Gold += price
	updatedHost.NormalizeItemState()
	hostRuntimeSide := player.NewRuntime(updatedHost, player.SessionLink{})
	hostQuickslotFrames, ok := itemRemovalQuickslotSyncFrames(hostRuntimeSide, removedHostItem.Slot)
	if !ok {
		return nil, false
	}
	updatedHost = hostRuntimeSide.LiveCharacter()
	hostItemFrames, ok := exchangeFinalizeInventoryFrames(plan.Host.Inventory, hostAfterRemoval, updatedHost.Inventory, templates)
	if !ok {
		return nil, false
	}
	hostFrames := make([][]byte, 0, len(hostItemFrames)+len(hostQuickslotFrames)+1)
	hostFrames = append(hostFrames, hostItemFrames...)
	hostFrames = append(hostFrames, hostQuickslotFrames...)
	hostFrames = append(hostFrames, worldproto.EncodePlayerPointChange(worldproto.PlayerPointChangePacket{
		VID:    updatedHost.VID,
		Type:   bootstrapGoldPointType,
		Amount: int32(price),
		Value:  int32(updatedHost.Gold),
	}))

	updatedGuest := cloneExchangeCharacter(plan.Guest)
	guestInventory := append([]inventory.ItemInstance(nil), updatedGuest.Inventory...)
	guestBeforePlace := append([]inventory.ItemInstance(nil), guestInventory...)
	display := exchangeDisplayedItem{
		ItemID: plan.Item.ID,
		Vnum:   plan.Item.Vnum,
		Count:  plan.Item.Count,
		Slot:   plan.Item.Slot,
	}
	// Whole-stack free-cell guest placement preserves presence-aware sockets/attributes
	// from the live host source already captured on plan.Item (including explicit zero).
	// Compatible-stack merges inside the helper stay count-only.
	if !exchangePlaceIncomingDisplayedItemPreferringSlots(&guestInventory, display, template, nil, plan.Item) {
		return nil, false
	}
	if updatedGuest.Gold < price {
		return nil, false
	}
	updatedGuest.Gold -= price
	updatedGuest.Inventory = guestInventory
	updatedGuest.NormalizeItemState()
	guestItemFrames, ok := exchangeFinalizeInventoryFrames(plan.Guest.Inventory, guestBeforePlace, updatedGuest.Inventory, templates)
	if !ok {
		return nil, false
	}
	guestFrames := make([][]byte, 0, len(guestItemFrames)+2)
	guestFrames = append(guestFrames, guestItemFrames...)
	guestFrames = append(guestFrames, worldproto.EncodePlayerPointChange(worldproto.PlayerPointChangePacket{
		VID:    updatedGuest.VID,
		Type:   bootstrapGoldPointType,
		Amount: -int32(price),
		Value:  int32(updatedGuest.Gold),
	}))
	guestFrames = append(guestFrames, shopproto.EncodeServerUpdateItem(shopproto.ServerUpdateItemPacket{
		Position: plan.DisplayPos,
		Item:     shopproto.ItemEntry{DisplayPos: plan.DisplayPos},
	}))

	guestAccount, err := accounts.Load(guestLogin)
	if err != nil {
		return nil, false
	}
	hostAccount, err := accounts.Load(hostLogin)
	if err != nil {
		return nil, false
	}
	updatedGuestCharacters, ok := selectedCharacterSnapshotByIDUpdate(guestAccount.Characters, plan.Guest.ID, updatedGuest)
	if !ok {
		return nil, false
	}
	updatedHostCharacters, ok := selectedCharacterSnapshotByIDUpdate(hostAccount.Characters, plan.Host.ID, updatedHost)
	if !ok {
		return nil, false
	}
	if !saveAccountSnapshot(accounts, guestAccount.Login, guestAccount.Empire, updatedGuestCharacters) {
		return nil, false
	}
	if !saveAccountSnapshot(accounts, hostAccount.Login, hostAccount.Empire, updatedHostCharacters) {
		_ = saveAccountSnapshot(accounts, guestAccount.Login, guestAccount.Empire, guestAccount.Characters)
		return nil, false
	}
	rollbackAccounts := func() {
		_ = saveAccountSnapshot(accounts, guestAccount.Login, guestAccount.Empire, guestAccount.Characters)
		_ = saveAccountSnapshot(accounts, hostAccount.Login, hostAccount.Empire, hostAccount.Characters)
	}

	updatedTicketCharacters, ok := selectedCharacterSnapshotUpdate(sessionTicket.Characters, selectedPlayer.SessionLink().CharacterIndex, updatedGuest)
	if !ok {
		rollbackAccounts()
		return nil, false
	}
	sessionTicket.Characters = updatedTicketCharacters
	selectedPlayer.ApplyPersistedSnapshot(updatedGuest)
	if !runtime.applyLiveCharacterPersistedSnapshot(plan.Host.Name, updatedHost) {
		rollbackAccounts()
		if restored, ok := selectedCharacterSnapshotUpdate(sessionTicket.Characters, selectedPlayer.SessionLink().CharacterIndex, plan.Guest); ok {
			sessionTicket.Characters = restored
		}
		selectedPlayer.ApplyPersistedSnapshot(plan.Guest)
		return nil, false
	}
	if !sharedWorld.CommitMyShopGuestBuyStockClear(plan.HostID, plan.DisplayPos, guestEntityID, updatedHost) {
		rollbackAccounts()
		if restored, ok := selectedCharacterSnapshotUpdate(sessionTicket.Characters, selectedPlayer.SessionLink().CharacterIndex, plan.Guest); ok {
			sessionTicket.Characters = restored
		}
		selectedPlayer.ApplyPersistedSnapshot(plan.Guest)
		_ = runtime.applyLiveCharacterPersistedSnapshot(plan.Host.Name, plan.Host)
		return nil, false
	}
	sharedWorld.UpdateCharacterWithVisibilityTransition(plan.GuestID, plan.Guest, updatedGuest, nil)
	sharedWorld.EnqueueToEntity(plan.HostID, hostFrames)
	return guestFrames, true
}

func applyExchangeFinalize(runtime *gameRuntime, accounts accountstore.Store, sharedWorld *sharedWorldRegistry, selectedPlayer *player.Runtime, sessionTicket *loginticket.Ticket, plan *exchangeFinalizePlan) ([][]byte, bool) {
	if runtime == nil || accounts == nil || sharedWorld == nil || selectedPlayer == nil || sessionTicket == nil || plan == nil {
		return nil, false
	}
	selected := selectedPlayer.LiveCharacter()
	if selected.ID == 0 {
		return nil, false
	}
	originLogin, ok := runtime.liveCharacterLogin(plan.Origin.Name)
	if !ok {
		return nil, false
	}
	partnerLogin, ok := runtime.liveCharacterLogin(plan.Partner.Name)
	if !ok {
		return nil, false
	}
	templates := runtime.itemTemplates
	updatedOrigin, originFrames, ok := buildExchangeFinalizeSide(plan.Origin, plan.OriginItems, plan.PartnerItems, plan.Partner.Inventory, plan.OriginGold, plan.PartnerGold, templates)
	if !ok {
		return nil, false
	}
	updatedPartner, partnerFrames, ok := buildExchangeFinalizeSide(plan.Partner, plan.PartnerItems, plan.OriginItems, plan.Origin.Inventory, plan.PartnerGold, plan.OriginGold, templates)
	if !ok {
		return nil, false
	}

	originAccount, err := accounts.Load(originLogin)
	if err != nil {
		return nil, false
	}
	partnerAccount, err := accounts.Load(partnerLogin)
	if err != nil {
		return nil, false
	}
	updatedOriginCharacters, ok := selectedCharacterSnapshotByIDUpdate(originAccount.Characters, plan.Origin.ID, updatedOrigin)
	if !ok {
		return nil, false
	}
	updatedPartnerCharacters, ok := selectedCharacterSnapshotByIDUpdate(partnerAccount.Characters, plan.Partner.ID, updatedPartner)
	if !ok {
		return nil, false
	}
	if !saveAccountSnapshot(accounts, originAccount.Login, originAccount.Empire, updatedOriginCharacters) {
		// Oracle DB-dead Cancel-on-failure: dual Unknown error then self/peer END
		// (docs/plans/2026-08-28-exchange-persist-fail-reject-auto-cancel.md).
		if frames, ok := sharedWorld.EmitExchangePersistFailReject(plan.OriginID, plan.PartnerID); ok {
			return frames, false
		}
		return nil, false
	}
	if !saveAccountSnapshot(accounts, partnerAccount.Login, partnerAccount.Empire, updatedPartnerCharacters) {
		_ = saveAccountSnapshot(accounts, originAccount.Login, originAccount.Empire, originAccount.Characters)
		if frames, ok := sharedWorld.EmitExchangePersistFailReject(plan.OriginID, plan.PartnerID); ok {
			return frames, false
		}
		return nil, false
	}

	applyLocalSnapshot := func(updated loginticket.Character) bool {
		current := selectedPlayer.LiveCharacter()
		if current.ID == 0 || updated.ID == 0 || current.ID != updated.ID {
			return false
		}
		updatedCharacters, ok := selectedCharacterSnapshotUpdate(sessionTicket.Characters, selectedPlayer.SessionLink().CharacterIndex, updated)
		if !ok {
			return false
		}
		sessionTicket.Characters = updatedCharacters
		selectedPlayer.ApplyPersistedSnapshot(updated)
		return true
	}
	rollbackAccounts := func() {
		_ = saveAccountSnapshot(accounts, originAccount.Login, originAccount.Empire, originAccount.Characters)
		_ = saveAccountSnapshot(accounts, partnerAccount.Login, partnerAccount.Empire, partnerAccount.Characters)
	}

	var selfFrames [][]byte
	var peerFrames [][]byte
	switch selected.ID {
	case plan.Origin.ID:
		if !applyLocalSnapshot(updatedOrigin) {
			rollbackAccounts()
			return nil, false
		}
		if !runtime.applyLiveCharacterPersistedSnapshot(plan.Partner.Name, updatedPartner) {
			rollbackAccounts()
			_ = applyLocalSnapshot(plan.Origin)
			return nil, false
		}
		selfFrames = make([][]byte, 0, 3+len(originFrames))
		selfFrames = append(selfFrames, encodeExchangeAcceptFrame(1))
		selfFrames = append(selfFrames, originFrames...)
		selfFrames = append(selfFrames, encodeExchangeFinalizeSuccessInfoFrame(plan.Partner.Name))
		selfFrames = append(selfFrames, encodeExchangeEndFrame())
		peerFrames = make([][]byte, 0, 3+len(partnerFrames))
		peerFrames = append(peerFrames, encodeExchangeAcceptFrame(0))
		peerFrames = append(peerFrames, partnerFrames...)
		peerFrames = append(peerFrames, encodeExchangeFinalizeSuccessInfoFrame(plan.Origin.Name))
		peerFrames = append(peerFrames, encodeExchangeEndFrame())
	case plan.Partner.ID:
		if !applyLocalSnapshot(updatedPartner) {
			rollbackAccounts()
			return nil, false
		}
		if !runtime.applyLiveCharacterPersistedSnapshot(plan.Origin.Name, updatedOrigin) {
			rollbackAccounts()
			_ = applyLocalSnapshot(plan.Partner)
			return nil, false
		}
		selfFrames = make([][]byte, 0, 3+len(partnerFrames))
		selfFrames = append(selfFrames, encodeExchangeAcceptFrame(1))
		selfFrames = append(selfFrames, partnerFrames...)
		selfFrames = append(selfFrames, encodeExchangeFinalizeSuccessInfoFrame(plan.Origin.Name))
		selfFrames = append(selfFrames, encodeExchangeEndFrame())
		peerFrames = make([][]byte, 0, 3+len(originFrames))
		peerFrames = append(peerFrames, encodeExchangeAcceptFrame(0))
		peerFrames = append(peerFrames, originFrames...)
		peerFrames = append(peerFrames, encodeExchangeFinalizeSuccessInfoFrame(plan.Partner.Name))
		peerFrames = append(peerFrames, encodeExchangeEndFrame())
	default:
		rollbackAccounts()
		return nil, false
	}

	busyFrames, committed := sharedWorld.CommitExchangeFinalize(plan, updatedOrigin, updatedPartner, peerFrames)
	if !committed {
		rollbackAccounts()
		switch selected.ID {
		case plan.Origin.ID:
			_ = applyLocalSnapshot(plan.Origin)
			_ = runtime.applyLiveCharacterPersistedSnapshot(plan.Partner.Name, plan.Partner)
		case plan.Partner.ID:
			_ = applyLocalSnapshot(plan.Partner)
			_ = runtime.applyLiveCharacterPersistedSnapshot(plan.Origin.Name, plan.Origin)
		}
		if len(busyFrames) > 0 {
			return busyFrames, false
		}
		return nil, false
	}
	return selfFrames, true
}

func buildExchangeFinalizeSide(
	self loginticket.Character,
	outgoing map[uint8]exchangeDisplayedItem,
	incoming map[uint8]exchangeDisplayedItem,
	giverInventory []inventory.ItemInstance,
	outgoingGold uint32,
	incomingGold uint32,
	templates map[uint32]itemcatalog.Template,
) (loginticket.Character, [][]byte, bool) {
	updated := cloneExchangeCharacter(self)
	workingInventory := append([]inventory.ItemInstance(nil), updated.Inventory...)
	removedSlots := make([]inventory.SlotIndex, 0, len(outgoing))

	for _, displaySlot := range sortedExchangeDisplaySlots(outgoing) {
		display := outgoing[displaySlot]
		idx, ok := exchangeInventoryIndexForDisplayedItem(workingInventory, display)
		if !ok {
			return loginticket.Character{}, nil, false
		}
		removedSlots = append(removedSlots, workingInventory[idx].Slot)
		workingInventory = append(workingInventory[:idx], workingInventory[idx+1:]...)
	}

	beforePlace := append([]inventory.ItemInstance(nil), workingInventory...)
	for _, displaySlot := range sortedExchangeDisplaySlots(incoming) {
		display := incoming[displaySlot]
		template, ok := templates[display.Vnum]
		if !ok || !itemcatalog.ValidTemplate(template) || template.Vnum != display.Vnum {
			return loginticket.Character{}, nil, false
		}
		sourceIdx, ok := exchangeInventoryIndexForDisplayedItem(giverInventory, display)
		if !ok {
			return loginticket.Character{}, nil, false
		}
		if !exchangePlaceIncomingDisplayedItemPreferringSlots(&workingInventory, display, template, removedSlots, giverInventory[sourceIdx]) {
			return loginticket.Character{}, nil, false
		}
	}

	netGoldDelta := int64(incomingGold) - int64(outgoingGold)
	if netGoldDelta < 0 {
		debit := uint64(-netGoldDelta)
		if updated.Gold < debit {
			return loginticket.Character{}, nil, false
		}
		updated.Gold -= debit
	} else if netGoldDelta > 0 {
		credit := uint64(netGoldDelta)
		if credit > exchangeGoldPointChangeCarrierMax || updated.Gold > exchangeGoldPointChangeCarrierMax || updated.Gold > exchangeGoldPointChangeCarrierMax-credit {
			return loginticket.Character{}, nil, false
		}
		updated.Gold += credit
	}

	updated.Inventory = workingInventory
	updated.NormalizeItemState()

	runtimeSide := player.NewRuntime(updated, player.SessionLink{})
	quickslotFrames := make([][]byte, 0)
	seenRemovedSlots := make(map[inventory.SlotIndex]struct{}, len(removedSlots))
	for _, slot := range removedSlots {
		if _, seen := seenRemovedSlots[slot]; seen {
			continue
		}
		seenRemovedSlots[slot] = struct{}{}
		frames, ok := itemRemovalQuickslotSyncFrames(runtimeSide, slot)
		if !ok {
			return loginticket.Character{}, nil, false
		}
		quickslotFrames = append(quickslotFrames, frames...)
	}
	updated = runtimeSide.LiveCharacter()

	itemFrames, ok := exchangeFinalizeInventoryFrames(self.Inventory, beforePlace, updated.Inventory, templates)
	if !ok {
		return loginticket.Character{}, nil, false
	}

	frames := make([][]byte, 0, len(itemFrames)+len(quickslotFrames)+1)
	frames = append(frames, itemFrames...)
	frames = append(frames, quickslotFrames...)
	if netGoldDelta != 0 {
		frames = append(frames, worldproto.EncodePlayerPointChange(worldproto.PlayerPointChangePacket{
			VID:    updated.VID,
			Type:   bootstrapGoldPointType,
			Amount: int32(netGoldDelta),
			Value:  int32(updated.Gold),
		}))
	}
	return updated, frames, true
}

func exchangeInventoryIndexForDisplayedItem(items []inventory.ItemInstance, display exchangeDisplayedItem) (int, bool) {
	matches := -1
	for idx, item := range items {
		if item.Equipped || item.Locked || item.ID != display.ItemID || item.Vnum != display.Vnum || item.Count != display.Count || item.Slot != display.Slot {
			continue
		}
		if matches != -1 {
			return -1, false
		}
		matches = idx
	}
	if matches < 0 {
		return -1, false
	}
	return matches, true
}

func exchangePlaceIncomingDisplayedItemPreferringSlots(items *[]inventory.ItemInstance, display exchangeDisplayedItem, template itemcatalog.Template, preferredSlots []inventory.SlotIndex, source inventory.ItemInstance) bool {
	if items == nil || display.Count == 0 || display.Count > template.MaxCount {
		return false
	}
	// Finalization stages placement on an isolated inventory. A rejected
	// multi-cell compatible merge must not leave partial counts behind.
	working := append([]inventory.ItemInstance(nil), (*items)...)
	remaining := display.Count
	if template.Stackable {
		for idx := range working {
			item := working[idx]
			if item.Vnum == display.Vnum && item.Count > template.MaxCount {
				return false
			}
			if item.Equipped || item.Locked || item.Vnum != display.Vnum || item.Count >= template.MaxCount {
				continue
			}
			room := template.MaxCount - item.Count
			if room > remaining {
				room = remaining
			}
			item.Count += room
			if err := item.Validate(); err != nil {
				return false
			}
			working[idx] = item
			remaining -= room
			if remaining == 0 {
				*items = working
				return true
			}
		}
	}
	if remaining == 0 {
		return true
	}
	if !template.Stackable && remaining != 1 {
		return false
	}
	slot, ok := exchangePreferredOrNextFreeInventorySlot(working, preferredSlots)
	if !ok {
		return false
	}
	// Whole-stack free-cell placement preserves presence-aware sockets/attributes
	// from the giver live source (including explicit zero). Stack-merge above stays
	// count-only. Zero/omitted source keeps template-fallback encode later.
	seed := inventory.ItemInstance{ID: display.ItemID, Vnum: display.Vnum, Count: remaining}
	seed.Sockets = source.CloneSockets()
	seed.Attributes = source.CloneAttributes()
	placed, err := seed.WithInventorySlot(slot)
	if err != nil {
		return false
	}
	working = append(working, placed)
	sort.Slice(working, func(i int, j int) bool {
		if working[i].Slot != working[j].Slot {
			return working[i].Slot < working[j].Slot
		}
		return working[i].ID < working[j].ID
	})
	*items = working
	return true
}

func exchangePreferredOrNextFreeInventorySlot(items []inventory.ItemInstance, preferredSlots []inventory.SlotIndex) (inventory.SlotIndex, bool) {
	occupied := make(map[inventory.SlotIndex]struct{}, len(items))
	for _, item := range items {
		if item.Equipped || item.Slot >= inventory.CarriedInventorySlotCount {
			return 0, false
		}
		occupied[item.Slot] = struct{}{}
	}
	for _, slot := range preferredSlots {
		if slot >= inventory.CarriedInventorySlotCount {
			continue
		}
		if _, exists := occupied[slot]; !exists {
			return slot, true
		}
	}
	for slot := inventory.SlotIndex(0); slot < inventory.CarriedInventorySlotCount; slot++ {
		if _, exists := occupied[slot]; !exists {
			return slot, true
		}
	}
	return 0, false
}

func exchangeFinalizeInventoryFrames(
	previous []inventory.ItemInstance,
	afterRemoval []inventory.ItemInstance,
	final []inventory.ItemInstance,
	templates map[uint32]itemcatalog.Template,
) ([][]byte, bool) {
	frames := make([][]byte, 0)
	previousByID := make(map[uint64]inventory.ItemInstance, len(previous))
	for _, item := range previous {
		previousByID[item.ID] = item
	}
	afterRemovalByID := make(map[uint64]inventory.ItemInstance, len(afterRemoval))
	for _, item := range afterRemoval {
		afterRemovalByID[item.ID] = item
	}

	removedIDs := make([]uint64, 0)
	for id := range previousByID {
		if _, stillPresent := afterRemovalByID[id]; !stillPresent {
			removedIDs = append(removedIDs, id)
		}
	}
	sort.Slice(removedIDs, func(i, j int) bool { return removedIDs[i] < removedIDs[j] })
	for _, id := range removedIDs {
		item := previousByID[id]
		frames = append(frames, itemproto.EncodeDel(itemproto.DelPacket{Position: itemproto.InventoryPosition(uint16(item.Slot))}))
	}

	type placedChange struct {
		before inventory.ItemInstance
		after  inventory.ItemInstance
		merged bool
	}
	changes := make([]placedChange, 0)
	seen := make(map[uint64]struct{})
	for _, item := range final {
		if _, ok := seen[item.ID]; ok {
			continue
		}
		seen[item.ID] = struct{}{}
		before, existedBefore := afterRemovalByID[item.ID]
		if !existedBefore {
			changes = append(changes, placedChange{after: item, merged: false})
			continue
		}
		if before.Count != item.Count || before.Slot != item.Slot || before.Vnum != item.Vnum {
			changes = append(changes, placedChange{before: before, after: item, merged: true})
		}
	}
	sort.Slice(changes, func(i, j int) bool {
		if changes[i].after.Slot != changes[j].after.Slot {
			return changes[i].after.Slot < changes[j].after.Slot
		}
		return changes[i].after.ID < changes[j].after.ID
	})
	for _, change := range changes {
		if change.merged {
			frame, err := encodeInventoryItemUpdateFrameWithTemplates(change.after, templates)
			if err != nil {
				return nil, false
			}
			frames = append(frames, frame)
			continue
		}
		frame, err := encodeBootstrapInventoryItemFrameWithTemplates(change.after, templates)
		if err != nil {
			return nil, false
		}
		frames = append(frames, frame)
	}
	return frames, true
}

func randomLoginKey() (uint32, error) {
	var raw [4]byte
	for range 8 {
		if _, err := rand.Read(raw[:]); err != nil {
			return 0, err
		}
		loginKey := binary.LittleEndian.Uint32(raw[:])
		if loginKey != 0 {
			return loginKey, nil
		}
	}

	return 0, errors.New("failed to generate non-zero login key")
}

func ticketEmpire(ticket loginticket.Ticket) uint8 {
	if ticket.Empire != 0 {
		return ticket.Empire
	}
	for _, character := range ticket.Characters {
		if character.ID != 0 && character.Empire != 0 {
			return character.Empire
		}
	}
	return 0
}

func slashPVPPresentationCommand(message string) (uint32, bool, bool) {
	if !strings.HasPrefix(message, "/") {
		return 0, false, false
	}
	fields := strings.Fields(message[1:])
	if len(fields) == 0 || fields[0] != "pvp" {
		return 0, false, false
	}
	if len(fields) != 2 {
		return 0, false, true
	}
	vid, err := strconv.ParseUint(fields[1], 10, 32)
	if err != nil || vid == 0 {
		return 0, false, true
	}
	return uint32(vid), true, true
}

// visibleLivePlayerByVIDLocked resolves one currently visible live player by
// the same visibility gate as HasVisiblePlayerTarget. Callers must hold r.mu.
func visibleLivePlayerByVIDLocked(r *sharedWorldRegistry, originID uint64, targetVID uint32) (worldruntime.PlayerEntity, bool) {
	if r == nil || originID == 0 || targetVID == 0 {
		return worldruntime.PlayerEntity{}, false
	}
	if _, ok := r.sessionEntryLocked(originID); !ok {
		return worldruntime.PlayerEntity{}, false
	}
	origin, ok := r.playerCharacter(originID)
	if !ok || characterAtBootstrapHPFloor(origin) {
		return worldruntime.PlayerEntity{}, false
	}
	for _, candidate := range r.scopesLocked().VisibleTargets(originID, origin) {
		if candidate.Character.VID != targetVID || characterAtBootstrapHPFloor(candidate.Character) {
			continue
		}
		if _, ok := r.sessionEntryLocked(candidate.Entity.ID); !ok {
			return worldruntime.PlayerEntity{}, false
		}
		return candidate, true
	}
	return worldruntime.PlayerEntity{}, false
}

func slashGameCommand(message string) (string, bool) {
	if !strings.HasPrefix(message, "/") || message != strings.TrimSpace(message) {
		return "", false
	}
	command := message[1:]
	if command == "" || strings.ContainsAny(command, " 	\n\r\v\f") {
		return "", false
	}
	switch command {
	case "quit", "logout", "phase_select", "restart_here", "restart_town":
		return command, true
	default:
		return "", false
	}
}

func slashInventoryMoveCommand(message string) (inventory.SlotIndex, inventory.SlotIndex, bool) {
	if !strings.HasPrefix(message, "/") {
		return 0, 0, false
	}
	fields := strings.Fields(strings.TrimSpace(message[1:]))
	if len(fields) != 3 || fields[0] != "inventory_move" {
		return 0, 0, false
	}
	from, err := strconv.ParseUint(fields[1], 10, 16)
	if err != nil {
		return 0, 0, false
	}
	to, err := strconv.ParseUint(fields[2], 10, 16)
	if err != nil {
		return 0, 0, false
	}
	return inventory.SlotIndex(from), inventory.SlotIndex(to), true
}

func slashEquipItemCommand(message string) (inventory.SlotIndex, inventory.EquipmentSlot, bool) {
	if !strings.HasPrefix(message, "/") {
		return 0, inventory.EquipmentSlotNone, false
	}
	fields := strings.Fields(strings.TrimSpace(message[1:]))
	if len(fields) != 3 || fields[0] != "equip_item" {
		return 0, inventory.EquipmentSlotNone, false
	}
	from, err := strconv.ParseUint(fields[1], 10, 16)
	if err != nil {
		return 0, inventory.EquipmentSlotNone, false
	}
	equipSlot, ok := inventory.ParseEquipmentSlot(fields[2])
	if !ok || !equipSlot.Valid() {
		return 0, inventory.EquipmentSlotNone, false
	}
	return inventory.SlotIndex(from), equipSlot, true
}

func slashUnequipItemCommand(message string) (inventory.EquipmentSlot, inventory.SlotIndex, bool) {
	if !strings.HasPrefix(message, "/") {
		return inventory.EquipmentSlotNone, 0, false
	}
	fields := strings.Fields(strings.TrimSpace(message[1:]))
	if len(fields) != 3 || fields[0] != "unequip_item" {
		return inventory.EquipmentSlotNone, 0, false
	}
	equipSlot, ok := inventory.ParseEquipmentSlot(fields[1])
	if !ok || !equipSlot.Valid() {
		return inventory.EquipmentSlotNone, 0, false
	}
	to, err := strconv.ParseUint(fields[2], 10, 16)
	if err != nil {
		return inventory.EquipmentSlotNone, 0, false
	}
	return equipSlot, inventory.SlotIndex(to), true
}

func slashUseItemCommand(message string) (inventory.SlotIndex, bool) {
	if !strings.HasPrefix(message, "/") {
		return 0, false
	}
	fields := strings.Fields(strings.TrimSpace(message[1:]))
	if len(fields) != 2 || fields[0] != "use_item" {
		return 0, false
	}
	slot, err := strconv.ParseUint(fields[1], 10, 16)
	if err != nil {
		return 0, false
	}
	return inventory.SlotIndex(slot), true
}

func slashShopBuyCommand(message string) (uint16, bool) {
	if !strings.HasPrefix(message, "/") {
		return 0, false
	}
	fields := strings.Fields(strings.TrimSpace(message[1:]))
	if len(fields) != 2 || fields[0] != "shop_buy" {
		return 0, false
	}
	slot, err := strconv.ParseUint(fields[1], 10, 16)
	if err != nil {
		return 0, false
	}
	return uint16(slot), true
}

func slashOpenSafeboxCommand(message string) (uint8, bool, bool) {
	if !strings.HasPrefix(message, "/") {
		return 0, false, false
	}
	fields := strings.Fields(strings.TrimSpace(message[1:]))
	if len(fields) == 0 || fields[0] != "open_safebox" {
		return 0, false, false
	}
	switch len(fields) {
	case 1:
		return bootstrapSafeboxOpenMinSize, false, true
	case 2:
		parsed, err := strconv.ParseUint(fields[1], 10, 8)
		if err != nil {
			// Recognized command with a non-uint8 size token: keep ok=true so the
			// chat handler can fail closed instead of broadcasting ordinary talk.
			return 0, true, true
		}
		return uint8(parsed), true, true
	default:
		// Extra args are still a recognized /open_safebox attempt; fail closed in
		// the handler rather than falling through as ordinary talking chat.
		return 0, false, true
	}
}

func slashOpenMallCommand(message string) (uint8, bool, bool) {
	if !strings.HasPrefix(message, "/") {
		return 0, false, false
	}
	fields := strings.Fields(strings.TrimSpace(message[1:]))
	if len(fields) == 0 || fields[0] != "open_mall" {
		return 0, false, false
	}
	switch len(fields) {
	case 1:
		return bootstrapMallOpenMinSize, false, true
	case 2:
		parsed, err := strconv.ParseUint(fields[1], 10, 8)
		if err != nil {
			// Recognized command with a non-uint8 size token: keep ok=true so the
			// chat handler can fail closed instead of broadcasting ordinary talk.
			return 0, true, true
		}
		return uint8(parsed), true, true
	default:
		// Extra args are still a recognized /open_mall attempt; fail closed in
		// the handler rather than falling through as ordinary talking chat.
		return 0, false, true
	}
}

func slashCloseMallCommand(message string) bool {
	if !strings.HasPrefix(message, "/") {
		return false
	}
	fields := strings.Fields(strings.TrimSpace(message[1:]))
	if len(fields) != 1 {
		return false
	}
	switch fields[0] {
	case "close_mall", "mall_close":
		return true
	default:
		return false
	}
}

func slashOpenBeltCommand(message string) bool {
	if !strings.HasPrefix(message, "/") {
		return false
	}
	fields := strings.Fields(strings.TrimSpace(message[1:]))
	return len(fields) == 1 && fields[0] == "open_belt"
}

func slashCloseBeltCommand(message string) bool {
	if !strings.HasPrefix(message, "/") {
		return false
	}
	fields := strings.Fields(strings.TrimSpace(message[1:]))
	if len(fields) != 1 {
		return false
	}
	switch fields[0] {
	case "close_belt", "belt_close":
		return true
	default:
		return false
	}
}

func slashCloseSafeboxCommand(message string) bool {
	if !strings.HasPrefix(message, "/") {
		return false
	}
	fields := strings.Fields(strings.TrimSpace(message[1:]))
	if len(fields) != 1 {
		return false
	}
	switch fields[0] {
	case "close_safebox", "safebox_close":
		return true
	default:
		return false
	}
}

func slashCloseMyShopCommand(message string) bool {
	if !strings.HasPrefix(message, "/") {
		return false
	}
	fields := strings.Fields(strings.TrimSpace(message[1:]))
	if len(fields) != 1 {
		return false
	}
	return fields[0] == "close_myshop"
}

func slashOpenCubeCommand(message string) (uint32, bool) {
	if !strings.HasPrefix(message, "/") {
		return 0, false
	}
	fields := strings.Fields(strings.TrimSpace(message[1:]))
	if len(fields) == 0 || fields[0] != "open_cube" {
		return 0, false
	}
	switch len(fields) {
	case 1:
		return bootstrapCubeOpenDefaultNPCVnum, true
	case 2:
		value, err := strconv.ParseUint(fields[1], 10, 32)
		if err != nil || value == 0 {
			// Recognized /open_cube with invalid/zero vnum: consume fail-closed
			// in the handler rather than falling through as ordinary talking chat.
			return 0, true
		}
		return uint32(value), true
	default:
		// Extra args stay recognized so the handler can fail closed instead of
		// falling through as ordinary talking chat.
		return 0, true
	}
}

func slashCloseCubeCommand(message string) bool {
	if !strings.HasPrefix(message, "/") {
		return false
	}
	fields := strings.Fields(strings.TrimSpace(message[1:]))
	if len(fields) != 1 {
		return false
	}
	return fields[0] == "close_cube"
}

const cubeSlotUnbound uint16 = 0xffff

// slashCubeRInfoCommand recognizes talking-chat /cube r_info and the material-info
// forms `/cube r_info <index>` / `/cube r_info <index> <count>`. Extra/non-digit
// args stay recognized so the handler can fail closed instead of talking-chat fallthrough.
func slashCubeRInfoCommand(message string) bool {
	if !strings.HasPrefix(message, "/") {
		return false
	}
	fields := strings.Fields(strings.TrimSpace(message[1:]))
	if len(fields) < 2 || fields[0] != "cube" || fields[1] != "r_info" {
		return false
	}
	return true
}

// slashCubeAddCommand recognizes talking-chat `/cube add <cubeIndex> <invenIndex>`.
// Wrong-arity / non-digit args stay recognized with unbound sentinels so the
// handler can fail closed without binding inventory cell 0 by accident.
func slashCubeAddCommand(message string) (cubeIndex uint16, invenIndex uint16, ok bool) {
	if !strings.HasPrefix(message, "/") {
		return 0, 0, false
	}
	fields := strings.Fields(strings.TrimSpace(message[1:]))
	if len(fields) == 0 || fields[0] != "cube" || len(fields) < 2 || fields[1] != "add" {
		return 0, 0, false
	}
	if len(fields) != 4 {
		return cubeSlotUnbound, cubeSlotUnbound, true
	}
	parsedCube, err := strconv.ParseUint(fields[2], 10, 16)
	if err != nil {
		return cubeSlotUnbound, cubeSlotUnbound, true
	}
	parsedInven, err := strconv.ParseUint(fields[3], 10, 16)
	if err != nil {
		return cubeSlotUnbound, cubeSlotUnbound, true
	}
	return uint16(parsedCube), uint16(parsedInven), true
}

// slashCubeDelCommand recognizes talking-chat `/cube del <cubeIndex>` and
// `/cube delete <cubeIndex>` (oracle first-letter dispatch). Wrong-arity /
// non-digit args stay recognized with an unbound sentinel so the handler can
// fail closed without clearing cube slot 0 by accident.
func slashCubeDelCommand(message string) (cubeIndex uint16, ok bool) {
	if !strings.HasPrefix(message, "/") {
		return 0, false
	}
	fields := strings.Fields(strings.TrimSpace(message[1:]))
	if len(fields) == 0 || fields[0] != "cube" || len(fields) < 2 {
		return 0, false
	}
	switch fields[1] {
	case "del", "delete":
	default:
		return 0, false
	}
	if len(fields) != 3 {
		return cubeSlotUnbound, true
	}
	parsedCube, err := strconv.ParseUint(fields[2], 10, 16)
	if err != nil {
		return cubeSlotUnbound, true
	}
	return uint16(parsedCube), true
}

// slashCubeListCommand recognizes talking-chat `/cube list` (extra args stay
// recognized so the handler can fail closed without talking-chat fallthrough).
func slashCubeListCommand(message string) bool {
	if !strings.HasPrefix(message, "/") {
		return false
	}
	fields := strings.Fields(strings.TrimSpace(message[1:]))
	if len(fields) < 2 || fields[0] != "cube" || fields[1] != "list" {
		return false
	}
	return true
}

// slashCubeCancelOrCloseCommand recognizes talking-chat `/cube cancel` and
// `/cube close` as aliases of the owned `/close_cube` presentation close path.
// Extra args stay unrecognized so ordinary talking-chat fallthrough remains.
func slashCubeCancelOrCloseCommand(message string) bool {
	if !strings.HasPrefix(message, "/") {
		return false
	}
	fields := strings.Fields(strings.TrimSpace(message[1:]))
	if len(fields) != 2 || fields[0] != "cube" {
		return false
	}
	switch fields[1] {
	case "cancel", "close":
		return true
	default:
		return false
	}
}

// slashCubeMakeCommand recognizes talking-chat `/cube make` and `/cube make all`
// (other extra args stay recognized so the handler can fail closed without talking-chat
// fallthrough). Exact one-attempt make is `fields == [cube make]`; make-all is
// `fields == [cube make all]`.
func slashCubeMakeCommand(message string) bool {
	if !strings.HasPrefix(message, "/") {
		return false
	}
	fields := strings.Fields(strings.TrimSpace(message[1:]))
	if len(fields) < 2 || fields[0] != "cube" || fields[1] != "make" {
		return false
	}
	return true
}

// cubeSpendableInventory probes the actual debit guard on an isolated snapshot,
// keeping price matching and consumption planning aligned with DropInventoryItem.
func cubeSpendableInventory(selected *player.Runtime) map[inventory.SlotIndex]inventory.ItemInstance {
	liveBySlot := make(map[inventory.SlotIndex]inventory.ItemInstance)
	if selected == nil {
		return liveBySlot
	}
	for _, item := range selected.LiveInventory() {
		if item.Equipped || item.ID == 0 || item.Vnum == 0 || item.Count == 0 {
			continue
		}
		probe := *selected
		if result, ok := probe.DropInventoryItem(item.Slot, item.Count); ok && result.Changed {
			liveBySlot[item.Slot] = item
		}
	}
	return liveBySlot
}

// consumeBoundCubeMaterials subtracts recipe material counts from currently bound
// craft-slot inventory cells in cube-slot order. Emptied cells are removed from
// live inventory and reported so the caller can clear those bindings.
func consumeBoundCubeMaterials(selected *player.Runtime, cubeSlots []uint16, materials []cubestore.Material) (player.CarriedItemConsumeResult, []inventory.SlotIndex, bool) {
	if selected == nil || len(materials) == 0 {
		return player.CarriedItemConsumeResult{}, nil, false
	}
	needCounts := make(map[uint32]uint32, len(materials))
	for _, material := range materials {
		if material.Vnum == 0 || material.Count == 0 {
			return player.CarriedItemConsumeResult{}, nil, false
		}
		needCounts[material.Vnum] += uint32(material.Count)
	}
	if len(needCounts) == 0 {
		return player.CarriedItemConsumeResult{}, nil, false
	}
	liveBySlot := cubeSpendableInventory(selected)
	type debit struct {
		slot    inventory.SlotIndex
		vnum    uint32
		consume uint16
	}
	debits := make([]debit, 0, len(cubeSlots))
	for _, invenIndex := range cubeSlots {
		if invenIndex == cubeSlotUnbound {
			continue
		}
		item, ok := liveBySlot[inventory.SlotIndex(invenIndex)]
		if !ok {
			continue
		}
		need := needCounts[item.Vnum]
		if need == 0 {
			continue
		}
		take := uint32(item.Count)
		if take > need {
			take = need
		}
		if take == 0 {
			continue
		}
		debits = append(debits, debit{slot: item.Slot, vnum: item.Vnum, consume: uint16(take)})
		needCounts[item.Vnum] = need - take
		if needCounts[item.Vnum] == 0 {
			delete(needCounts, item.Vnum)
		}
	}
	if len(needCounts) != 0 {
		return player.CarriedItemConsumeResult{}, nil, false
	}
	changes := make([]player.CarriedItemConsumeChange, 0, len(debits))
	emptied := make([]inventory.SlotIndex, 0, len(debits))
	for _, planned := range debits {
		result, ok := selected.DropInventoryItem(planned.slot, planned.consume)
		if !ok || !result.Changed {
			return player.CarriedItemConsumeResult{}, nil, false
		}
		change := player.CarriedItemConsumeChange{Slot: planned.slot}
		if result.FromOccupied {
			change.Item = result.FromItem
		} else {
			change.ItemRemoved = true
			emptied = append(emptied, planned.slot)
		}
		changes = append(changes, change)
	}
	return player.CarriedItemConsumeResult{Changes: changes}, emptied, true
}

func slashSafeboxPasswordCommand(message string) (string, bool) {
	if !strings.HasPrefix(message, "/") {
		return "", false
	}
	fields := strings.Fields(strings.TrimSpace(message[1:]))
	if len(fields) == 0 || fields[0] != "safebox_password" {
		return "", false
	}
	switch len(fields) {
	case 1:
		// Recognized command with missing password: consume and reject in handler.
		return "", true
	case 2:
		return fields[1], true
	default:
		// Extra args stay recognized so the handler can fail closed instead of
		// falling through as ordinary talking chat.
		return "", true
	}
}

func slashSafeboxChangePasswordCommand(message string) (string, string, bool) {
	if !strings.HasPrefix(message, "/") {
		return "", "", false
	}
	fields := strings.Fields(strings.TrimSpace(message[1:]))
	if len(fields) == 0 || fields[0] != "safebox_change_password" {
		return "", "", false
	}
	switch len(fields) {
	case 1:
		// Recognized command with missing passwords: consume and reject in handler.
		return "", "", true
	case 2:
		return fields[1], "", true
	case 3:
		return fields[1], fields[2], true
	default:
		// Extra args stay recognized so the handler can fail closed instead of
		// falling through as ordinary talking chat.
		return "", "", true
	}
}

func slashSafeboxMoneySaveCommand(message string) (uint64, bool) {
	return slashSafeboxMoneyAmountCommand(message, "safebox_money_save")
}

func slashSafeboxMoneyWithdrawCommand(message string) (uint64, bool) {
	return slashSafeboxMoneyAmountCommand(message, "safebox_money_withdraw")
}

func slashSafeboxMoneyAmountCommand(message string, command string) (uint64, bool) {
	if !strings.HasPrefix(message, "/") {
		return 0, false
	}
	fields := strings.Fields(strings.TrimSpace(message[1:]))
	if len(fields) == 0 || fields[0] != command {
		return 0, false
	}
	switch len(fields) {
	case 1:
		// Recognized command with missing amount: consume and reject in handler.
		return 0, true
	case 2:
		parsed, err := strconv.ParseUint(fields[1], 10, 32)
		if err != nil {
			return 0, true
		}
		return parsed, true
	default:
		// Extra args stay recognized so the handler can fail closed instead of
		// falling through as ordinary talking chat.
		return 0, true
	}
}

func ticketLoginSuccessPacket(ticket loginticket.Ticket, addr uint32, port uint16) loginproto.LoginSuccess4Packet {
	packet := loginproto.LoginSuccess4Packet{
		Handle:    0x11223344,
		RandomKey: 0x55667788,
	}

	for i, character := range ticket.Characters {
		if i >= loginproto.PlayerCount {
			break
		}

		packet.Players[i] = loginproto.SimplePlayer{
			ID:          character.ID,
			Name:        character.Name,
			Job:         character.Job,
			Level:       character.Level,
			PlayMinutes: character.PlayMinutes,
			ST:          character.ST,
			HT:          character.HT,
			DX:          character.DX,
			IQ:          character.IQ,
			MainPart:    character.MainPart,
			ChangeName:  character.ChangeName,
			HairPart:    character.HairPart,
			Dummy:       character.Dummy,
			X:           character.X,
			Y:           character.Y,
			Addr:        addr,
			Port:        port,
			SkillGroup:  character.SkillGroup,
		}
		packet.GuildIDs[i] = character.GuildID
		packet.GuildNames[i] = character.GuildName
	}

	return packet
}

func ticketMainCharacterPacket(character loginticket.Character) worldproto.MainCharacterPacket {
	return worldproto.MainCharacterPacket{
		VID:        character.VID,
		RaceNum:    character.RaceNum,
		Name:       character.Name,
		BGMName:    "",
		BGMVolume:  math.Float32frombits(0),
		X:          character.X,
		Y:          character.Y,
		Z:          character.Z,
		Empire:     character.Empire,
		SkillGroup: character.SkillGroup,
	}
}

func ticketPlayerPointsPacket(character loginticket.Character) worldproto.PlayerPointsPacket {
	return worldproto.PlayerPointsPacket{Points: character.Points}
}

func ticketChangeSpeedPacket(character loginticket.Character) worldproto.ChangeSpeedPacket {
	return worldproto.ChangeSpeedPacket{
		VID:         character.VID,
		MovingSpeed: worldproto.BootstrapCharacterMovingSpeed,
	}
}

func ticketCharacterAddPacket(character loginticket.Character) worldproto.CharacterAddPacket {
	return ticketCharacterAddPacketWithTemplates(character, nil)
}

func ticketCharacterAddPacketWithTemplates(character loginticket.Character, templates map[uint32]itemcatalog.Template) worldproto.CharacterAddPacket {
	return worldproto.CharacterAddPacket{
		VID:         character.VID,
		Angle:       90.5,
		X:           character.X,
		Y:           character.Y,
		Z:           character.Z,
		Type:        worldproto.CharacterTypePC,
		RaceNum:     character.RaceNum,
		MovingSpeed: uint8(worldproto.BootstrapCharacterMovingSpeed),
		AttackSpeed: 100,
		StateFlag:   2,
		AffectFlags: [worldproto.AffectFlagCount]uint32{0x11111111, 0x22222222},
		Parts:       ticketCharacterAppearanceParts(character, templates),
	}
}

func ticketCharacterAdditionalInfoPacket(character loginticket.Character) worldproto.CharacterAdditionalInfoPacket {
	return ticketCharacterAdditionalInfoPacketWithTemplates(character, nil)
}

func ticketCharacterAdditionalInfoPacketWithTemplates(character loginticket.Character, templates map[uint32]itemcatalog.Template) worldproto.CharacterAdditionalInfoPacket {
	return worldproto.CharacterAdditionalInfoPacket{
		VID:       character.VID,
		Name:      character.Name,
		Parts:     ticketCharacterAppearanceParts(character, templates),
		Empire:    character.Empire,
		GuildID:   character.GuildID,
		Level:     uint32(character.Level),
		Alignment: 0,
		PKMode:    0,
		MountVnum: 0,
	}
}

func ticketCharacterUpdatePacket(character loginticket.Character) worldproto.CharacterUpdatePacket {
	return ticketCharacterUpdatePacketWithTemplates(character, nil)
}

func ticketCharacterUpdatePacketWithTemplates(character loginticket.Character, templates map[uint32]itemcatalog.Template) worldproto.CharacterUpdatePacket {
	return worldproto.CharacterUpdatePacket{
		VID:         character.VID,
		Parts:       ticketCharacterAppearanceParts(character, templates),
		MovingSpeed: uint8(worldproto.BootstrapCharacterMovingSpeed),
		AttackSpeed: 100,
		StateFlag:   2,
		AffectFlags: [worldproto.AffectFlagCount]uint32{0x11111111, 0x22222222},
		GuildID:     character.GuildID,
		Alignment:   0,
		PKMode:      0,
		MountVnum:   0,
	}
}

func ticketCharacterAppearanceParts(character loginticket.Character, templates map[uint32]itemcatalog.Template) [worldproto.CharacterEquipmentPartCount]uint16 {
	parts := [worldproto.CharacterEquipmentPartCount]uint16{character.MainPart, 0, 0, character.HairPart}
	for _, instance := range character.Equipment {
		if !instance.Equipped {
			continue
		}
		switch instance.EquipSlot {
		case inventory.EquipmentSlotBody:
			parts[0] = ticketEquipmentAppearanceVnum(instance, templates)
		case inventory.EquipmentSlotWeapon:
			parts[1] = ticketEquipmentAppearanceVnum(instance, templates)
		case inventory.EquipmentSlotHead:
			parts[2] = ticketEquipmentAppearanceVnum(instance, templates)
		case inventory.EquipmentSlotHair:
			parts[3] = ticketEquipmentAppearanceVnum(instance, templates)
		}
	}
	return parts
}

func ticketEquipmentAppearanceVnum(instance inventory.ItemInstance, templates map[uint32]itemcatalog.Template) uint16 {
	template, ok := templates[instance.Vnum]
	if !ok || template.AppearanceVnum == 0 || !itemcatalog.ValidTemplate(template) {
		return uint16(instance.Vnum)
	}
	slot, ok := inventory.ParseEquipmentSlot(template.EquipSlot)
	if !ok || slot != instance.EquipSlot {
		return uint16(instance.Vnum)
	}
	return uint16(template.AppearanceVnum)
}

func projectedAppearanceStablePeerFrames(character loginticket.Character, slot inventory.EquipmentSlot, templates map[uint32]itemcatalog.Template) [][]byte {
	if !projectedAppearanceEquipmentSlot(slot) {
		return nil
	}
	return [][]byte{worldproto.EncodeCharacterUpdate(ticketCharacterUpdatePacketWithTemplates(character, templates))}
}

func projectedAppearanceEquipmentSlot(slot inventory.EquipmentSlot) bool {
	switch slot {
	case inventory.EquipmentSlotBody, inventory.EquipmentSlotWeapon, inventory.EquipmentSlotHead, inventory.EquipmentSlotHair:
		return true
	default:
		return false
	}
}

func ticketPlayerPointChangePacket(character loginticket.Character) worldproto.PlayerPointChangePacket {
	return worldproto.PlayerPointChangePacket{
		VID:    character.VID,
		Type:   bootstrapPlayerPointType,
		Amount: character.Points[bootstrapPlayerPointValueIndex],
		Value:  character.Points[bootstrapPlayerPointValueIndex],
	}
}

func buildSelectedItemBootstrapFrames(character loginticket.Character, templates map[uint32]itemcatalog.Template) ([][]byte, error) {
	if len(character.Inventory) == 0 && len(character.Equipment) == 0 {
		return nil, nil
	}

	frames := make([][]byte, 0, len(character.Inventory)+len(character.Equipment))
	carried := append([]inventory.ItemInstance(nil), character.Inventory...)
	sort.Slice(carried, func(i int, j int) bool {
		return carried[i].Slot < carried[j].Slot
	})
	for _, instance := range carried {
		raw, err := encodeBootstrapInventoryItemFrameWithTemplates(instance, templates)
		if err != nil {
			return nil, err
		}
		frames = append(frames, raw)
	}
	equipped := append([]inventory.ItemInstance(nil), character.Equipment...)
	sort.Slice(equipped, func(i int, j int) bool {
		leftPosition, leftOK := equipmentBootstrapPosition(equipped[i].EquipSlot)
		rightPosition, rightOK := equipmentBootstrapPosition(equipped[j].EquipSlot)
		if !leftOK || !rightOK {
			return equipped[i].EquipSlot < equipped[j].EquipSlot
		}
		return leftPosition.Cell < rightPosition.Cell
	})
	for _, instance := range equipped {
		raw, err := encodeBootstrapEquipmentItemFrameWithTemplates(instance, templates)
		if err != nil {
			return nil, err
		}
		frames = append(frames, raw)
	}
	return frames, nil
}

func itemMoveQuickslotSyncFrames(selectedPlayer *player.Runtime, result inventory.MoveResult) ([][]byte, bool) {
	if selectedPlayer == nil || !result.Changed || result.From == result.To {
		return nil, true
	}
	if result.CountOnly {
		if result.FromOccupied {
			return nil, true
		}
		return itemRemovalQuickslotSyncFrames(selectedPlayer, result.From)
	}
	if result.FromOccupied && result.ToOccupied && result.FromItem.Vnum == result.ToItem.Vnum && !result.CompatibleSwap {
		return nil, true
	}
	return inventoryMoveQuickslotSyncFrames(selectedPlayer, result.From, result.To)
}

func itemUseToItemQuickslotSyncFrames(selectedPlayer *player.Runtime, result inventory.MoveResult) ([][]byte, bool) {
	if selectedPlayer == nil || !result.Changed || result.From == result.To {
		return nil, true
	}
	if !result.FromOccupied {
		return itemRemovalQuickslotSyncFrames(selectedPlayer, result.From)
	}
	if result.CountOnly {
		return nil, true
	}
	return inventoryMoveQuickslotSyncFrames(selectedPlayer, result.From, result.To)
}

func inventoryMoveQuickslotSyncFrames(selectedPlayer *player.Runtime, from inventory.SlotIndex, to inventory.SlotIndex) ([][]byte, bool) {
	changed, deleted, ok := selectedPlayer.SyncItemQuickslotsForInventoryMove(from, to)
	if !ok || len(changed)+len(deleted) == 0 {
		return nil, ok
	}
	frames := make([][]byte, 0, len(deleted)+len(changed))
	for _, slot := range deleted {
		frames = append(frames, quickslotproto.EncodeDel(quickslotproto.DelPacket{Position: slot.Position}))
	}
	for _, slot := range changed {
		frames = append(frames, quickslotproto.EncodeAdd(quickslotproto.AddPacket{Position: slot.Position, Slot: quickslotproto.Slot{Type: slot.Type, Position: slot.Slot}}))
	}
	return frames, true
}

func itemRemovalQuickslotSyncFrames(selectedPlayer *player.Runtime, slot inventory.SlotIndex) ([][]byte, bool) {
	if selectedPlayer == nil {
		return nil, true
	}
	deleted, ok := selectedPlayer.SyncItemQuickslotsForItemRemoval(slot)
	if !ok || len(deleted) == 0 {
		return nil, ok
	}
	frames := make([][]byte, 0, len(deleted))
	for _, quickslot := range deleted {
		frames = append(frames, quickslotproto.EncodeDel(quickslotproto.DelPacket{Position: quickslot.Position}))
	}
	return frames, true
}

func inventoryMoveResultFrames(result inventory.MoveResult, templates map[uint32]itemcatalog.Template) ([][]byte, error) {
	if !result.Changed {
		return nil, nil
	}
	frames := make([][]byte, 0, 2)
	if result.CountOnly {
		if result.FromOccupied {
			frame, err := encodeInventoryItemUpdateFrameWithTemplates(result.FromItem, templates)
			if err != nil {
				return nil, err
			}
			frames = append(frames, frame)
		} else {
			frames = append(frames, itemproto.EncodeDel(itemproto.DelPacket{Position: itemproto.InventoryPosition(uint16(result.From))}))
		}
		if result.ToOccupied {
			frame, err := encodeInventoryItemUpdateFrameWithTemplates(result.ToItem, templates)
			if err != nil {
				return nil, err
			}
			frames = append(frames, frame)
		}
		return frames, nil
	}
	if result.FromOccupied {
		frame, err := encodeBootstrapInventoryItemFrameWithTemplates(result.FromItem, templates)
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	} else {
		frames = append(frames, itemproto.EncodeDel(itemproto.DelPacket{Position: itemproto.InventoryPosition(uint16(result.From))}))
	}
	if result.ToOccupied {
		frame, err := encodeBootstrapInventoryItemFrameWithTemplates(result.ToItem, templates)
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

func encodeInventoryItemUpdateFrameWithTemplates(item inventory.ItemInstance, templates map[uint32]itemcatalog.Template) ([]byte, error) {
	position, err := itemproto.CarriedInventoryPosition(uint16(item.Slot))
	if err != nil {
		return nil, err
	}
	template := templates[item.Vnum]
	return itemproto.EncodeUpdate(itemproto.UpdatePacket{
		Position:   position,
		Count:      uint8(item.Count),
		Sockets:    resolveItemSockets(item, template),
		Attributes: resolveItemAttributes(item, template),
	}), nil
}

func refineInformationFrame(info player.RefineInformation) ([]byte, error) {
	if len(info.Materials) > itemproto.RefineMaterialMaxNum {
		return nil, fmt.Errorf("bootstrap refine material count exceeds fixed table: %d", len(info.Materials))
	}
	packet := itemproto.RefineInformationPacket{
		Type:     info.Type,
		Position: uint8(info.Position),
		Table: itemproto.RefineTable{
			SourceVnum:    info.SourceVnum,
			ResultVnum:    info.ResultVnum,
			MaterialCount: uint8(len(info.Materials)),
			Cost:          info.Cost,
			Probability:   info.Probability,
		},
	}
	for i, material := range info.Materials {
		packet.Table.Materials[i] = itemproto.RefineMaterial{Vnum: material.Vnum, Count: material.Count}
	}
	return itemproto.EncodeRefineInformationNew(packet)
}

func equipResultFrames(character loginticket.Character, from inventory.SlotIndex, equippedItem inventory.ItemInstance, pointChange *player.PointChangeResult, templates map[uint32]itemcatalog.Template) ([][]byte, error) {
	setFrame, err := encodeBootstrapEquipmentItemFrameWithTemplates(equippedItem, templates)
	if err != nil {
		return nil, err
	}
	frames := make([][]byte, 0, 4)
	frames = append(frames,
		itemproto.EncodeDel(itemproto.DelPacket{Position: itemproto.InventoryPosition(uint16(from))}),
		setFrame,
	)
	if pointChange != nil {
		frames = append(frames, encodePlayerPointChangeFrame(character.VID, *pointChange))
	}
	frames = append(frames, worldproto.EncodeCharacterUpdate(ticketCharacterUpdatePacketWithTemplates(character, templates)))
	return frames, nil
}

func equipReplaceResultFrames(character loginticket.Character, result player.EquipReplaceResult, templates map[uint32]itemcatalog.Template) ([][]byte, error) {
	unequipSetFrame, err := encodeBootstrapInventoryItemFrameWithTemplates(result.UnequippedItem, templates)
	if err != nil {
		return nil, err
	}
	equipSetFrame, err := encodeBootstrapEquipmentItemFrameWithTemplates(result.EquippedItem, templates)
	if err != nil {
		return nil, err
	}
	frames := make([][]byte, 0, 5)
	frames = append(frames, unequipSetFrame, equipSetFrame)
	if result.RemovedEffect != nil {
		frames = append(frames, encodePlayerPointChangeFrame(character.VID, *result.RemovedEffect))
	}
	if result.AppliedEffect != nil {
		frames = append(frames, encodePlayerPointChangeFrame(character.VID, *result.AppliedEffect))
	}
	frames = append(frames, worldproto.EncodeCharacterUpdate(ticketCharacterUpdatePacketWithTemplates(character, templates)))
	return frames, nil
}

func unequipResultFrames(character loginticket.Character, from inventory.EquipmentSlot, inventoryItem inventory.ItemInstance, pointChange *player.PointChangeResult, templates map[uint32]itemcatalog.Template) ([][]byte, error) {
	position, ok := equipmentBootstrapPosition(from)
	if !ok {
		return nil, fmt.Errorf("bootstrap equipment slot unsupported: %s", from.String())
	}
	setFrame, err := encodeBootstrapInventoryItemFrameWithTemplates(inventoryItem, templates)
	if err != nil {
		return nil, err
	}
	frames := make([][]byte, 0, 4)
	frames = append(frames,
		itemproto.EncodeDel(itemproto.DelPacket{Position: position}),
		setFrame,
	)
	if pointChange != nil {
		frames = append(frames, encodePlayerPointChangeFrame(character.VID, *pointChange))
	}
	frames = append(frames, worldproto.EncodeCharacterUpdate(ticketCharacterUpdatePacketWithTemplates(character, templates)))
	return frames, nil
}

func itemUseResultFrames(character loginticket.Character, result player.ItemUseResult, templates map[uint32]itemcatalog.Template, emitUseEcho bool) ([][]byte, error) {
	position, err := itemUseResultPosition(result.Slot)
	if err != nil {
		return nil, err
	}
	frames := make([][]byte, 0, 4)
	if emitUseEcho {
		frames = append(frames, itemproto.EncodeUse(itemproto.UsePacket{Position: position, CharacterVID: character.VID, VictimVID: character.VID, Vnum: result.Vnum}))
	}
	frames = append(frames, encodePlayerPointChangeFrame(character.VID, player.PointChangeResult{
		PointType:   result.PointType,
		PointAmount: result.PointAmount,
		PointValue:  result.PointValue,
	}))
	if result.ItemRemoved {
		frames = append(frames, itemproto.EncodeDel(itemproto.DelPacket{Position: position}))
	} else if player.IsOwnedWornItemUseCell(result.Slot) {
		updateFrame, err := encodeBootstrapItemUpdateFrameWithTemplates(position, result.Item, templates)
		if err != nil {
			return nil, err
		}
		frames = append(frames, updateFrame)
	} else {
		updateFrame, err := encodeInventoryItemUpdateFrameWithTemplates(result.Item, templates)
		if err != nil {
			return nil, err
		}
		frames = append(frames, updateFrame)
	}
	if result.SpecialEffectType != 0 {
		frames = append(frames, effectproto.EncodeSpecial(effectproto.SpecialPacket{Type: result.SpecialEffectType, VID: character.VID}))
	}
	frames = append(frames, chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, Message: result.EffectMessage}))
	return frames, nil
}

func itemUseResultPosition(slot inventory.SlotIndex) (itemproto.Position, error) {
	if wearIndex, ok := player.OwnedWornItemUseWearIndex(slot); ok {
		return itemproto.EquipmentPosition(wearIndex)
	}
	return itemproto.CarriedInventoryPosition(uint16(slot))
}

func contentPracticeMobRetaliationProfile(profile string) bool {
	_, ok := worldruntime.BootstrapStaticActorCombatProfileDefaults(profile)
	return ok
}

func contentPracticeMobRetaliationPointChange(runtime *gameRuntime, selectedPlayer *player.Runtime, actor StaticActorSnapshot, targetDied bool) (player.PointChangeResult, bool, bool) {
	if selectedPlayer == nil {
		return player.PointChangeResult{}, false, false
	}
	if actor.SpawnGroupRef == "" && runtime != nil {
		currentActors := runtime.StaticActors()
		if idx := staticActorSnapshotIndex(currentActors, actor.EntityID); idx >= 0 {
			actor = currentActors[idx]
		}
	}
	if actor.SpawnGroupRef == "" || !contentPracticeMobRetaliationProfile(actor.CombatProfile) {
		return player.PointChangeResult{}, false, false
	}
	currentPointValue := selectedPlayer.LiveCharacter().Points[bootstrapPlayerPointValueIndex]
	if currentPointValue <= 0 {
		return player.PointChangeResult{}, false, false
	}
	pointDelta, ok := worldruntime.BootstrapStaticActorRetaliationPointDelta(actor.CombatProfile)
	if !ok {
		return player.PointChangeResult{}, false, false
	}
	if pointDelta < 0 {
		minimumDelta := -currentPointValue
		if pointDelta < minimumDelta {
			pointDelta = minimumDelta
		}
	}
	if pointDelta == 0 {
		return player.PointChangeResult{}, false, false
	}
	if targetDied && currentPointValue+pointDelta > 0 {
		return player.PointChangeResult{}, false, false
	}
	pointChange, ok := selectedPlayer.ApplyPointDelta(bootstrapPlayerPointType, bootstrapPlayerPointValueIndex, pointDelta)
	return pointChange, ok, ok && pointChange.PointValue == 0
}

func encodePlayerPointChangeFrame(vid uint32, result player.PointChangeResult) []byte {
	return worldproto.EncodePlayerPointChange(worldproto.PlayerPointChangePacket{
		VID:    vid,
		Type:   result.PointType,
		Amount: result.PointAmount,
		Value:  result.PointValue,
	})
}

func encodePracticeMobOwnerRetaliationDamageInfoFrame(ownerVID uint32, result player.PointChangeResult) []byte {
	damage := result.PointAmount
	if damage < 0 {
		damage = -damage
	}
	return combatproto.EncodeServerDamageInfo(combatproto.ServerDamageInfoPacket{
		VID:    ownerVID,
		Flag:   combatproto.ServerDamageInfoFlagNone,
		Damage: damage,
	})
}

func merchantBuyResultFrames(result player.MerchantBuyResult, templates map[uint32]itemcatalog.Template) ([][]byte, error) {
	changes := result.ItemChanges
	if len(changes) == 0 && len(result.Items) != 0 {
		changes = make([]player.MerchantBuyItemChange, 0, len(result.Items))
		for _, item := range result.Items {
			changes = append(changes, player.MerchantBuyItemChange{Item: item, Created: true})
		}
	}
	frames := make([][]byte, 0, len(changes)+1)
	for _, change := range changes {
		if change.Created {
			setFrame, err := encodeBootstrapInventoryItemFrameWithTemplates(change.Item, templates)
			if err != nil {
				return nil, err
			}
			frames = append(frames, setFrame)
			continue
		}
		position, err := itemproto.CarriedInventoryPosition(uint16(change.Item.Slot))
		if err != nil {
			return nil, err
		}
		updateFrame, err := encodeBootstrapItemUpdateFrameWithTemplates(position, change.Item, templates)
		if err != nil {
			return nil, err
		}
		frames = append(frames, updateFrame)
	}
	return frames, nil
}

func itemDropRejectText(template itemcatalog.Template) string {
	if template.DropRejectText != "" {
		return template.DropRejectText
	}
	return itemDropRejectedInfoMessage
}

func runtimeTemplateDropRejectText(template itemcatalog.Template, selectedPlayer *player.Runtime) (string, bool) {
	if selectedPlayer == nil {
		return "", false
	}
	if template.AntiGet || template.AntiDrop || template.AntiGive || template.AntiSell || template.AntiStack {
		return itemDropRejectText(template), true
	}
	if template.DropRejectText == "" || selectedPlayer.CanUseTemplate(template) {
		return "", false
	}
	return itemDropRejectText(template), true
}

func itemPickupRejectText(template itemcatalog.Template) string {
	if template.PickupRejectText != "" {
		return template.PickupRejectText
	}
	return itemPickupInventoryFullInfoMessage
}

func templatePickupRange(runtime *gameRuntime, vnum uint32) int64 {
	if runtime == nil || vnum == 0 {
		return bootstrapGroundItemPickupRange
	}
	template, ok := runtime.itemTemplates[vnum]
	if !ok || template.PickupRange == 0 {
		return bootstrapGroundItemPickupRange
	}
	return int64(template.PickupRange)
}

func runtimeTemplateGoldPeerPickupRejectText(runtime *gameRuntime, item inventory.ItemInstance) (string, bool) {
	if runtime == nil || item.Vnum == 0 {
		return "", false
	}
	template, ok := runtime.itemTemplates[item.Vnum]
	if !ok {
		return "", false
	}
	if !itemcatalog.ValidTemplate(template) || template.Vnum != item.Vnum || item.Count == 0 || item.Count > template.MaxCount {
		return itemPickupInventoryFullInfoMessage, true
	}
	if template.AntiGive {
		return itemPickupRejectText(template), true
	}
	return "", false
}

func itemBuyRejectText(template itemcatalog.Template) string {
	if template.BuyRejectText != "" {
		return template.BuyRejectText
	}
	return itemBuyRejectedInfoMessage
}

func runtimeTemplateBuyRejectText(template itemcatalog.Template, selectedPlayer *player.Runtime) (string, bool) {
	if selectedPlayer == nil {
		return "", false
	}
	if template.AntiGet {
		return itemBuyRejectText(template), true
	}
	if template.BuyRejectText == "" || selectedPlayer.CanUseTemplate(template) {
		return "", false
	}
	return itemBuyRejectText(template), true
}

func itemSellRejectText(template itemcatalog.Template) string {
	if template.SellRejectText != "" {
		return template.SellRejectText
	}
	return itemSellRejectedInfoMessage
}

func runtimeTemplateSellRejectText(template itemcatalog.Template, selectedPlayer *player.Runtime) (string, bool) {
	if selectedPlayer == nil {
		return "", false
	}
	if template.AntiSell {
		return itemSellRejectText(template), true
	}
	if template.SellRejectText == "" {
		return "", false
	}
	if template.AntiGet || template.AntiDrop || template.AntiGive || template.AntiStack || !selectedPlayer.CanUseTemplate(template) {
		return itemSellRejectText(template), true
	}
	return "", false
}

func runtimeTemplateEquipRejectText(template itemcatalog.Template, selectedPlayer *player.Runtime, equipSlot inventory.EquipmentSlot) (string, bool) {
	if template.EquipRejectText == "" || selectedPlayer == nil || !templateAuthoredForRuntimeEquipSlot(template, equipSlot) {
		return "", false
	}
	if selectedPlayer.CanUseTemplate(template) && !template.AntiStack && !template.AntiGet && !template.AntiDrop && !template.AntiGive && !template.AntiSell {
		return "", false
	}
	return template.EquipRejectText, true
}

func itemUnequipRejectText(template itemcatalog.Template) string {
	if template.UnequipRejectText != "" {
		return template.UnequipRejectText
	}
	return itemUnequipRejectedInfoMessage
}

func merchantSellTemplateForSlot(templates map[uint32]itemcatalog.Template, selectedPlayer *player.Runtime, slot inventory.SlotIndex) (itemcatalog.Template, bool) {
	if selectedPlayer == nil {
		return itemcatalog.Template{}, false
	}
	for _, item := range selectedPlayer.LiveInventory() {
		if item.Equipped || item.Slot != slot {
			continue
		}
		template, ok := templates[item.Vnum]
		if !ok || item.Count > template.MaxCount {
			return itemcatalog.Template{}, false
		}
		return template, true
	}
	return itemcatalog.Template{}, false
}

func merchantSellResultFrames(character loginticket.Character, result player.MerchantSellResult, templates map[uint32]itemcatalog.Template) ([][]byte, error) {
	position, err := itemproto.CarriedInventoryPosition(uint16(result.Slot))
	if err != nil {
		return nil, err
	}
	frames := make([][]byte, 0, 3)
	if result.ItemRemoved {
		frames = append(frames, itemproto.EncodeDel(itemproto.DelPacket{Position: position}))
	} else {
		updateFrame, err := encodeBootstrapItemUpdateFrameWithTemplates(position, result.Item, templates)
		if err != nil {
			return nil, err
		}
		frames = append(frames, updateFrame)
	}
	if result.Gold < result.GoldBefore || result.Gold > uint64(math.MaxInt32) || result.Gold-result.GoldBefore > uint64(math.MaxInt32) {
		return nil, fmt.Errorf("merchant sell gold point-change out of range")
	}
	frames = append(frames, worldproto.EncodePlayerPointChange(worldproto.PlayerPointChangePacket{
		VID:    character.VID,
		Type:   bootstrapGoldPointType,
		Amount: int32(result.Gold - result.GoldBefore),
		Value:  int32(result.Gold),
	}))
	return frames, nil
}

func refineDialogSourceItem(selectedPlayer *player.Runtime, slot inventory.SlotIndex, sourceVnum uint32) (inventory.ItemInstance, bool) {
	if selectedPlayer == nil {
		return inventory.ItemInstance{}, false
	}
	for _, item := range selectedPlayer.LiveInventory() {
		if item.Equipped || item.Slot != slot || item.Vnum != sourceVnum || item.ID == 0 || item.Count != 1 || item.Locked {
			continue
		}
		if err := item.Validate(); err != nil {
			return inventory.ItemInstance{}, false
		}
		return item, true
	}
	return inventory.ItemInstance{}, false
}

func carriedItemConsumeResultFrames(result player.CarriedItemConsumeResult, templates map[uint32]itemcatalog.Template) ([][]byte, error) {
	frames := make([][]byte, 0, len(result.Changes))
	for _, change := range result.Changes {
		position, err := itemproto.CarriedInventoryPosition(uint16(change.Slot))
		if err != nil {
			return nil, err
		}
		if change.ItemRemoved {
			frames = append(frames, itemproto.EncodeDel(itemproto.DelPacket{Position: position}))
			continue
		}
		updateFrame, err := encodeBootstrapItemUpdateFrameWithTemplates(position, change.Item, templates)
		if err != nil {
			return nil, err
		}
		frames = append(frames, updateFrame)
	}
	return frames, nil
}

func consumeRefineConfirmCatalyst(selectedPlayer *player.Runtime, previousSelected loginticket.Character, refineType uint8, sourceSlot inventory.SlotIndex, templates map[uint32]itemcatalog.Template) ([][]byte, bool) {
	if selectedPlayer == nil {
		return nil, false
	}
	if refineType != itemproto.RefineTypeScroll {
		return nil, true
	}
	catalystTemplate, ok := templates[itemproto.RefineScrollCatalystVnum]
	if !ok || catalystTemplate.Vnum != itemproto.RefineScrollCatalystVnum || !itemcatalog.ValidTemplate(catalystTemplate) {
		selectedPlayer.ApplyPersistedSnapshot(previousSelected)
		return nil, false
	}
	consumeResult, ok := selectedPlayer.ConsumeCarriedItemsExcludingSlots(
		[]player.CarriedItemConsumeRequirement{{ItemVnum: itemproto.RefineScrollCatalystVnum, Count: 1}},
		map[inventory.SlotIndex]struct{}{sourceSlot: {}},
	)
	if !ok {
		selectedPlayer.ApplyPersistedSnapshot(previousSelected)
		return nil, false
	}
	frames, err := carriedItemConsumeResultFrames(consumeResult, templates)
	if err != nil {
		selectedPlayer.ApplyPersistedSnapshot(previousSelected)
		return nil, false
	}
	for _, change := range consumeResult.Changes {
		if !change.ItemRemoved {
			continue
		}
		quickslotFrames, ok := itemRemovalQuickslotSyncFrames(selectedPlayer, change.Slot)
		if !ok {
			selectedPlayer.ApplyPersistedSnapshot(previousSelected)
			return nil, false
		}
		frames = append(frames, quickslotFrames...)
	}
	return frames, true
}

func refineSuccessResultFrames(character loginticket.Character, result player.RefineSuccessResult, templates map[uint32]itemcatalog.Template, refineType uint8) ([][]byte, error) {
	frames := make([][]byte, 0, len(result.MaterialChanges)+3)
	for _, change := range result.MaterialChanges {
		position, err := itemproto.CarriedInventoryPosition(uint16(change.Slot))
		if err != nil {
			return nil, err
		}
		if change.ItemRemoved {
			frames = append(frames, itemproto.EncodeDel(itemproto.DelPacket{Position: position}))
			continue
		}
		updateFrame, err := encodeBootstrapItemUpdateFrameWithTemplates(position, change.Item, templates)
		if err != nil {
			return nil, err
		}
		frames = append(frames, updateFrame)
	}
	resultFrame, err := encodeBootstrapInventoryItemFrameWithTemplates(result.ResultItem, templates)
	if err != nil {
		return nil, err
	}
	frames = append(frames, resultFrame)
	if result.GoldBefore < result.Gold || result.GoldBefore-result.Gold != uint64(result.Cost) || result.Gold > uint64(math.MaxInt32) || result.Cost < 0 {
		return nil, fmt.Errorf("refine success gold point-change out of range")
	}
	frames = append(frames, worldproto.EncodePlayerPointChange(worldproto.PlayerPointChangePacket{
		VID:    character.VID,
		Type:   bootstrapGoldPointType,
		Amount: -result.Cost,
		Value:  int32(result.Gold),
	}))
	// Legacy TMP4 clients listen for CHAT_TYPE_COMMAND "RefineSuceeded <type>"
	// (intentional historical spelling) to play the success popup/sound.
	frames = append(frames, chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
		Type:    chatproto.ChatTypeCommand,
		VID:     0,
		Empire:  0,
		Message: fmt.Sprintf("RefineSuceeded %d", refineType),
	}))
	return frames, nil
}

func refineDestroyFailureResultFrames(character loginticket.Character, result player.RefineDestroyFailureResult, templates map[uint32]itemcatalog.Template, refineType uint8) ([][]byte, error) {
	frames := make([][]byte, 0, len(result.MaterialChanges)+3)
	for _, change := range result.MaterialChanges {
		position, err := itemproto.CarriedInventoryPosition(uint16(change.Slot))
		if err != nil {
			return nil, err
		}
		if change.ItemRemoved {
			frames = append(frames, itemproto.EncodeDel(itemproto.DelPacket{Position: position}))
			continue
		}
		updateFrame, err := encodeBootstrapItemUpdateFrameWithTemplates(position, change.Item, templates)
		if err != nil {
			return nil, err
		}
		frames = append(frames, updateFrame)
	}
	sourcePosition, err := itemproto.CarriedInventoryPosition(uint16(result.SourceSlot))
	if err != nil {
		return nil, err
	}
	frames = append(frames, itemproto.EncodeDel(itemproto.DelPacket{Position: sourcePosition}))
	if result.GoldBefore < result.Gold || result.GoldBefore-result.Gold != uint64(result.Cost) || result.Gold > uint64(math.MaxInt32) || result.Cost < 0 {
		return nil, fmt.Errorf("refine destroy gold point-change out of range")
	}
	frames = append(frames, worldproto.EncodePlayerPointChange(worldproto.PlayerPointChangePacket{
		VID:    character.VID,
		Type:   bootstrapGoldPointType,
		Amount: -result.Cost,
		Value:  int32(result.Gold),
	}))
	// Legacy TMP4 clients listen for CHAT_TYPE_COMMAND "RefineFailed <type>"
	// to play the failure popup/sound.
	frames = append(frames, chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
		Type:    chatproto.ChatTypeCommand,
		VID:     0,
		Empire:  0,
		Message: fmt.Sprintf("RefineFailed %d", refineType),
	}))
	return frames, nil
}

func refineKeepFailureResultFrames(character loginticket.Character, result player.RefineKeepFailureResult, templates map[uint32]itemcatalog.Template, refineType uint8) ([][]byte, error) {
	frames := make([][]byte, 0, len(result.MaterialChanges)+2)
	for _, change := range result.MaterialChanges {
		position, err := itemproto.CarriedInventoryPosition(uint16(change.Slot))
		if err != nil {
			return nil, err
		}
		if change.ItemRemoved {
			frames = append(frames, itemproto.EncodeDel(itemproto.DelPacket{Position: position}))
			continue
		}
		updateFrame, err := encodeBootstrapItemUpdateFrameWithTemplates(position, change.Item, templates)
		if err != nil {
			return nil, err
		}
		frames = append(frames, updateFrame)
	}
	if result.GoldBefore < result.Gold || result.GoldBefore-result.Gold != uint64(result.Cost) || result.Gold > uint64(math.MaxInt32) || result.Cost < 0 {
		return nil, fmt.Errorf("refine keep-failure gold point-change out of range")
	}
	frames = append(frames, worldproto.EncodePlayerPointChange(worldproto.PlayerPointChangePacket{
		VID:    character.VID,
		Type:   bootstrapGoldPointType,
		Amount: -result.Cost,
		Value:  int32(result.Gold),
	}))
	// Legacy TMP4 clients listen for CHAT_TYPE_COMMAND "RefineFailed <type>"
	// to play the failure popup/sound; keep-on-fail reuses that companion
	// without deleting the source item.
	frames = append(frames, chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
		Type:    chatproto.ChatTypeCommand,
		VID:     0,
		Empire:  0,
		Message: fmt.Sprintf("RefineFailed %d", refineType),
	}))
	return frames, nil
}

func refineDowngradeFailureResultFrames(character loginticket.Character, result player.RefineDowngradeFailureResult, templates map[uint32]itemcatalog.Template, refineType uint8) ([][]byte, error) {
	frames := make([][]byte, 0, len(result.MaterialChanges)+3)
	for _, change := range result.MaterialChanges {
		position, err := itemproto.CarriedInventoryPosition(uint16(change.Slot))
		if err != nil {
			return nil, err
		}
		if change.ItemRemoved {
			frames = append(frames, itemproto.EncodeDel(itemproto.DelPacket{Position: position}))
			continue
		}
		updateFrame, err := encodeBootstrapItemUpdateFrameWithTemplates(position, change.Item, templates)
		if err != nil {
			return nil, err
		}
		frames = append(frames, updateFrame)
	}
	resultFrame, err := encodeBootstrapInventoryItemFrameWithTemplates(result.ResultItem, templates)
	if err != nil {
		return nil, err
	}
	frames = append(frames, resultFrame)
	if result.GoldBefore < result.Gold || result.GoldBefore-result.Gold != uint64(result.Cost) || result.Gold > uint64(math.MaxInt32) || result.Cost < 0 {
		return nil, fmt.Errorf("refine downgrade-failure gold point-change out of range")
	}
	frames = append(frames, worldproto.EncodePlayerPointChange(worldproto.PlayerPointChangePacket{
		VID:    character.VID,
		Type:   bootstrapGoldPointType,
		Amount: -result.Cost,
		Value:  int32(result.Gold),
	}))
	// Legacy TMP4 clients listen for CHAT_TYPE_COMMAND "RefineFailed <type>"
	// to play the failure popup/sound; fail_result_vnum reuses that companion
	// while replacing the source cell with the authored fail result.
	frames = append(frames, chatproto.EncodeChatDelivery(chatproto.ChatDeliveryPacket{
		Type:    chatproto.ChatTypeCommand,
		VID:     0,
		Empire:  0,
		Message: fmt.Sprintf("RefineFailed %d", refineType),
	}))
	return frames, nil
}

func itemDropTemplateForSlot(templates map[uint32]itemcatalog.Template, character loginticket.Character, slot inventory.SlotIndex) (itemcatalog.Template, bool) {
	for _, item := range character.Inventory {
		if item.Slot != slot || item.Equipped || item.Vnum == 0 {
			continue
		}
		template, ok := templates[item.Vnum]
		if !ok || !itemcatalog.ValidTemplate(template) {
			return itemcatalog.Template{}, false
		}
		return template, true
	}
	return itemcatalog.Template{}, false
}

func itemDropResultFrames(character loginticket.Character, result inventory.MoveResult, droppedItem inventory.ItemInstance) ([][]byte, error) {
	return itemDropResultFramesWithTemplates(character, result, droppedItem, nil)
}

func itemDropInventoryResultFramesWithTemplates(result inventory.MoveResult, templates map[uint32]itemcatalog.Template) ([][]byte, error) {
	if !result.Changed {
		return nil, nil
	}
	position, err := itemproto.CarriedInventoryPosition(uint16(result.From))
	if err != nil {
		return nil, err
	}
	if result.FromOccupied {
		updateFrame, err := encodeBootstrapItemUpdateFrameWithTemplates(position, result.FromItem, templates)
		if err != nil {
			return nil, err
		}
		return [][]byte{updateFrame}, nil
	}
	return [][]byte{itemproto.EncodeDel(itemproto.DelPacket{Position: position})}, nil
}

func itemDropResultFramesWithTemplates(character loginticket.Character, result inventory.MoveResult, droppedItem inventory.ItemInstance, templates map[uint32]itemcatalog.Template) ([][]byte, error) {
	frames, err := itemDropInventoryResultFramesWithTemplates(result, templates)
	if err != nil {
		return nil, err
	}
	if len(frames) == 0 {
		return nil, nil
	}
	if droppedItem.Vnum == 0 {
		return nil, fmt.Errorf("item drop source item not found for slot %d", result.From)
	}
	ground := sharedGroundItem{
		VID:                bootstrapGroundItemVID(character, result.From),
		OwnerName:          character.Name,
		Item:               droppedItem,
		X:                  character.X,
		Y:                  character.Y,
		Z:                  character.Z,
		OwnershipExclusive: true,
	}
	frames = append(frames, encodeGroundItemVisibleFrames(ground)...)
	return frames, nil
}

func droppedInventoryItem(character loginticket.Character, slot inventory.SlotIndex, count uint16) (inventory.ItemInstance, bool) {
	item, ok := carriedInventoryItemForSlot(character, slot)
	if !ok {
		return inventory.ItemInstance{}, false
	}
	if count == 0 || count > item.Count {
		return inventory.ItemInstance{}, false
	}
	// Whole-stack / normalized-whole-stack drops keep the source identity and
	// count while cloning presence-aware sockets/attributes so the pending
	// ground handle cannot alias the pre-drop carried snapshot pointers.
	dropped := item
	dropped.Count = count
	dropped.Sockets = item.CloneSockets()
	dropped.Attributes = item.CloneAttributes()
	if err := dropped.Validate(); err != nil {
		return inventory.ItemInstance{}, false
	}
	return dropped, true
}

func carriedInventoryItemForSlot(character loginticket.Character, slot inventory.SlotIndex) (inventory.ItemInstance, bool) {
	for _, item := range character.Inventory {
		if item.Slot != slot || item.Equipped || item.Locked {
			continue
		}
		return item, true
	}
	return inventory.ItemInstance{}, false
}

// pickupItemForReceiver assigns a receiver-local identity on collision for any
// ground item. The ground VID and stored handle are unchanged, and the player
// primitive continues to reject duplicate identities for its other callers.
func pickupItemForReceiver(receiver *player.Runtime, groundVID uint32, item inventory.ItemInstance) inventory.ItemInstance {
	if receiver == nil || groundVID == 0 || item.ID == 0 {
		return item
	}
	collides := false
	for _, carried := range receiver.LiveInventory() {
		if carried.ID == item.ID {
			collides = true
			break
		}
	}
	if !collides {
		for _, worn := range receiver.LiveEquipment() {
			if worn.ID == item.ID {
				collides = true
				break
			}
		}
	}
	if !collides {
		return item
	}
	nextID := nextCarriedSplitItemID(receiver)
	if nextID == 0 {
		// The maximum identity may be occupied even though lower identities are free.
		used := make(map[uint64]bool)
		for _, carried := range receiver.LiveInventory() {
			used[carried.ID] = true
		}
		for _, worn := range receiver.LiveEquipment() {
			used[worn.ID] = true
		}
		for nextID = 1; used[nextID]; nextID++ {
			if nextID == ^uint64(0) {
				return item
			}
		}
	}
	item.ID = nextID
	return item
}

// safeboxCheckinItemForStorage avoids repeated identities within the opened
// character's safebox. The player has already removed the whole carried stack;
// other carried items, equipment and all opened cells reserve their identities.
// A collision alone causes reassignment, preserving all other instance data.
func safeboxCheckinItemForStorage(receiver *player.Runtime, item inventory.ItemInstance, openCells map[uint8]inventory.ItemInstance) (inventory.ItemInstance, bool) {
	if receiver == nil || item.ID == 0 {
		return item, false
	}
	collides := false
	for _, existing := range openCells {
		if existing.ID == item.ID {
			collides = true
			break
		}
	}
	if !collides {
		return item, true
	}
	nextID := nextSafeboxSplitItemID(receiver, openCells)
	if nextID == 0 {
		used := make(map[uint64]bool)
		for _, existing := range receiver.LiveInventory() {
			used[existing.ID] = true
		}
		for _, existing := range receiver.LiveEquipment() {
			used[existing.ID] = true
		}
		for _, existing := range openCells {
			used[existing.ID] = true
		}
		nextID = lowestFreeSafeboxCheckinID(used, ^uint64(0))
		if nextID == 0 {
			return item, false
		}
	}
	item.ID = nextID
	return item, true
}

// A limit makes the exhaustion case testable without constructing all uint64 IDs.
func lowestFreeSafeboxCheckinID(used map[uint64]bool, limit uint64) uint64 {
	for id := uint64(1); id <= limit && id != 0; id++ {
		if !used[id] {
			return id
		}
	}
	return 0
}

// storageCheckoutItemForReceiver gives a safebox or mall cell a fresh instance
// identity when it is checked out into an empty carried cell while the receiver
// already carries or wears an item with the stored identity (for example after
// an emptied inventory reassigned it). The fresh identity is the highest one
// across the carried inventory, equipment and the opened cells plus one, as for
// the partial safebox split; when that maximum is unavailable the lowest
// identity free in all three is used. A compatible merge, an occupied
// destination, or a stored identity without collision keep the item untouched,
// and player.SafeboxCheckoutItem keeps rejecting a duplicate identity for any
// other caller. When no free identity exists the item is returned unchanged so
// the primitive rejects it without mutation.
func storageCheckoutItemForReceiver(receiver *player.Runtime, destination inventory.SlotIndex, item inventory.ItemInstance, openCells map[uint8]inventory.ItemInstance) inventory.ItemInstance {
	if receiver == nil || item.ID == 0 {
		return item
	}
	carried := receiver.LiveInventory()
	worn := receiver.LiveEquipment()
	for _, existing := range carried {
		if !existing.Equipped && existing.Slot == destination {
			return item
		}
	}
	collides := false
	for _, existing := range carried {
		if existing.ID == item.ID {
			collides = true
		}
	}
	for _, existing := range worn {
		if existing.ID == item.ID {
			collides = true
		}
	}
	if !collides {
		return item
	}
	nextID := nextSafeboxSplitItemID(receiver, openCells)
	if nextID == 0 {
		used := make(map[uint64]bool)
		for _, existing := range carried {
			used[existing.ID] = true
		}
		for _, existing := range worn {
			used[existing.ID] = true
		}
		for _, existing := range openCells {
			used[existing.ID] = true
		}
		for nextID = 1; used[nextID]; nextID++ {
			if nextID == ^uint64(0) {
				return item
			}
		}
	}
	item.ID = nextID
	return item
}

// nextGiveSplitItemID allocates a fresh identity for a partial ITEM_GIVE
// clone. It sits above both the giver live bag/equipment and the recipient
// live bag/equipment so PickupGroundItem cannot collide with either side.
func nextGiveSplitItemID(selectedPlayer *player.Runtime, peer loginticket.Character) uint64 {
	nextID := nextCarriedSplitItemID(selectedPlayer)
	if nextID == 0 {
		return 0
	}
	raise := func(id uint64) {
		if id == 0 || nextID == 0 {
			return
		}
		if id >= nextID {
			if id == ^uint64(0) {
				nextID = 0
				return
			}
			nextID = id + 1
		}
	}
	for _, item := range peer.Inventory {
		raise(item.ID)
	}
	for _, item := range peer.Equipment {
		raise(item.ID)
	}
	return nextID
}

// giveWholeStackItemForReceiver gives a whole-stack ITEM_GIVE a fresh instance
// identity when the recipient already carries or wears an item with the same
// identity. Identities are only unique per character, so two characters can
// each hold their first item under the same identity. Without a collision the
// item keeps its identity. The fresh identity sits above the giver and the
// recipient live bag and equipment (as for the partial split); when that
// maximum is unavailable the lowest identity free in all four lists is used.
// When no free identity exists the item is returned unchanged, so the
// player.PickupGroundItem primitive, which keeps rejecting a duplicate
// identity for every other caller, rejects the give without mutation.
func giveWholeStackItemForReceiver(selectedPlayer *player.Runtime, peer loginticket.Character, item inventory.ItemInstance) inventory.ItemInstance {
	return giveWholeStackItemWithIdentityLimit(selectedPlayer, peer, item, ^uint64(0))
}

// giveWholeStackItemWithIdentityLimit is giveWholeStackItemForReceiver with an
// explicit largest usable identity so the exhausted case can be exercised
// without filling the 64-bit identity space.
func giveWholeStackItemWithIdentityLimit(selectedPlayer *player.Runtime, peer loginticket.Character, item inventory.ItemInstance, limit uint64) inventory.ItemInstance {
	if selectedPlayer == nil || item.ID == 0 {
		return item
	}
	collides := false
	for _, existing := range peer.Inventory {
		if existing.ID == item.ID {
			collides = true
		}
	}
	for _, existing := range peer.Equipment {
		if existing.ID == item.ID {
			collides = true
		}
	}
	if !collides {
		return item
	}
	used := make(map[uint64]bool)
	var maxID uint64
	for _, list := range [][]inventory.ItemInstance{selectedPlayer.LiveInventory(), selectedPlayer.LiveEquipment(), peer.Inventory, peer.Equipment} {
		for _, existing := range list {
			used[existing.ID] = true
			if existing.ID > maxID {
				maxID = existing.ID
			}
		}
	}
	if maxID < limit {
		item.ID = maxID + 1
		return item
	}
	// The scan stops at the first free identity, so it visits at most one more
	// identity than the lists hold.
	for id := uint64(1); id <= limit; id++ {
		if !used[id] {
			item.ID = id
			return item
		}
		if id == limit {
			break
		}
	}
	return item
}

// nextCarriedSplitItemID allocates the next item identity from the selected
// character's live inventory/equipment max+1, matching inventory move splits.
func nextCarriedSplitItemID(selectedPlayer *player.Runtime) uint64 {
	if selectedPlayer == nil {
		return 0
	}
	var maxID uint64
	for _, item := range selectedPlayer.LiveInventory() {
		if item.ID > maxID {
			maxID = item.ID
		}
	}
	for _, item := range selectedPlayer.LiveEquipment() {
		if item.ID > maxID {
			maxID = item.ID
		}
	}
	if maxID == ^uint64(0) {
		return 0
	}
	return maxID + 1
}

// partialDroppedGroundItem builds the fresh-identity ground instance for a
// counted ITEM_DROP2 that leaves a carried remainder. Presence-aware
// sockets/attributes are cloned so the ground handle cannot alias the remainder.
func partialDroppedGroundItem(source inventory.ItemInstance, nextID uint64, count uint16) (inventory.ItemInstance, bool) {
	if nextID == 0 || count == 0 || count >= source.Count {
		return inventory.ItemInstance{}, false
	}
	dropped := source
	dropped.ID = nextID
	dropped.Count = count
	dropped.Equipped = false
	dropped.EquipSlot = inventory.EquipmentSlotNone
	dropped.Sockets = source.CloneSockets()
	dropped.Attributes = source.CloneAttributes()
	if err := dropped.Validate(); err != nil {
		return inventory.ItemInstance{}, false
	}
	return dropped, true
}

func cloneInventoryItems(items []inventory.ItemInstance) []inventory.ItemInstance {
	if len(items) == 0 {
		return nil
	}
	cloned := make([]inventory.ItemInstance, len(items))
	copy(cloned, items)
	return cloned
}

func sortInventoryItemsBySlot(items []inventory.ItemInstance) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].Slot == items[j].Slot {
			return items[i].ID < items[j].ID
		}
		return items[i].Slot < items[j].Slot
	})
}

func characterInventorySlotOccupied(items []inventory.ItemInstance, slot inventory.SlotIndex) bool {
	for _, item := range items {
		if item.Slot == slot && !item.Equipped {
			return true
		}
	}
	return false
}

func firstAvailableCarriedInventorySlot(items []inventory.ItemInstance, preferred inventory.SlotIndex) (inventory.SlotIndex, bool) {
	if preferred < inventory.CarriedInventorySlotCount && !characterInventorySlotOccupied(items, preferred) {
		return preferred, true
	}
	for slot := inventory.SlotIndex(0); slot < inventory.CarriedInventorySlotCount; slot++ {
		if !characterInventorySlotOccupied(items, slot) {
			return slot, true
		}
	}
	return 0, false
}

func bootstrapGroundItemVID(character loginticket.Character, slot inventory.SlotIndex) uint32 {
	vid := character.VID ^ 0x80000000 ^ uint32(slot+1)
	if vid == 0 {
		return uint32(slot) + 1
	}
	return vid
}

func bootstrapRewardGroundItemVID(character loginticket.Character, vnum uint32, index int) uint32 {
	vid := character.VID ^ 0x81000000 ^ (vnum << 8) ^ uint32(index+1)
	if vid == 0 {
		return uint32(index) + 1
	}
	return vid
}

func (r *gameRuntime) rewardDropTemplateAllowed(selectedPlayer *player.Runtime, vnum uint32) bool {
	if r == nil || selectedPlayer == nil || vnum == 0 {
		return false
	}
	template, ok := r.itemTemplates[vnum]
	if !ok {
		return !r.itemTemplatesAuthored
	}
	if !itemcatalog.ValidTemplate(template) || template.Vnum != vnum || template.EquipSlot != "" || template.AntiGet || template.AntiDrop || template.AntiGive || template.AntiSell || template.AntiStack {
		return false
	}
	return selectedPlayer.CanUseTemplate(template)
}

func merchantBuyFailureFrames(failure player.MerchantBuyFailure, packetFailureFrames bool) ([][]byte, bool) {
	switch failure {
	case player.MerchantBuyFailureInsufficientGold:
		return [][]byte{shopproto.EncodeServerNotEnoughMoney()}, true
	case player.MerchantBuyFailureNoValidPlacement:
		return [][]byte{shopproto.EncodeServerInventoryFull()}, true
	case player.MerchantBuyFailureInvalid:
		return [][]byte{shopproto.EncodeServerInvalidPos()}, true
	}
	return nil, false
}

func merchantShopStartPacket(ownerVID uint32, definition InteractionDefinition, templates map[uint32]itemcatalog.Template) (shopproto.ServerStartPacket, bool) {
	if !interactionstore.ValidDefinition(definition) || definition.Kind != interactionstore.KindShopPreview || len(definition.Catalog) == 0 || len(definition.Tabs) != 0 {
		return shopproto.ServerStartPacket{}, false
	}
	packet := shopproto.ServerStartPacket{OwnerVID: ownerVID}
	if !populateMerchantShopItems(&packet.Items, definition.Catalog, templates) {
		return shopproto.ServerStartPacket{}, false
	}
	return packet, true
}

func merchantShopStartFrame(ownerVID uint32, definition InteractionDefinition, templates map[uint32]itemcatalog.Template) ([]byte, bool) {
	if !interactionstore.ValidDefinition(definition) || definition.Kind != interactionstore.KindShopPreview {
		return nil, false
	}
	if len(definition.Tabs) == 0 {
		packet, ok := merchantShopStartPacket(ownerVID, definition, templates)
		if !ok {
			return nil, false
		}
		return shopproto.EncodeServerStart(packet), true
	}
	packet := shopproto.ServerStartExPacket{OwnerVID: ownerVID, Tabs: make([]shopproto.ShopTab, len(definition.Tabs))}
	for index, authored := range definition.Tabs {
		packet.Tabs[index].Name = authored.Name
		packet.Tabs[index].CoinType = authored.CoinType
		if !populateMerchantShopItems(&packet.Tabs[index].Items, merchantCatalogForTab(definition.Catalog, uint8(index)), templates) {
			return nil, false
		}
	}
	return shopproto.EncodeServerStartEx(packet), true
}

func merchantCatalogForTab(catalog []interactionstore.MerchantCatalogEntry, tab uint8) []interactionstore.MerchantCatalogEntry {
	entries := make([]interactionstore.MerchantCatalogEntry, 0, len(catalog))
	for _, entry := range catalog {
		if entry.Tab == tab {
			entries = append(entries, entry)
		}
	}
	return entries
}

func populateMerchantShopItems(items *[shopproto.ShopHostItemMax]shopproto.ItemEntry, catalog []interactionstore.MerchantCatalogEntry, templates map[uint32]itemcatalog.Template) bool {
	if items == nil {
		return false
	}
	for _, entry := range catalog {
		if entry.Slot >= shopproto.ShopHostItemMax {
			return false
		}
		if entry.Price > interactionstore.MerchantCatalogMaxEntryPrice || entry.Count > interactionstore.MerchantCatalogMaxEntryCount {
			return false
		}
		template, ok := templates[entry.ItemVnum]
		if !ok || !itemcatalog.ValidTemplate(template) {
			return false
		}
		items[entry.Slot] = shopproto.ItemEntry{
			Vnum:       entry.ItemVnum,
			Price:      uint32(entry.Price),
			Count:      uint8(entry.Count),
			DisplayPos: uint8(entry.Slot),
			Sockets:    bootstrapItemSockets(template),
			Attributes: bootstrapItemAttributes(template),
		}
	}
	return true
}

func encodeBootstrapInventoryItemFrame(instance inventory.ItemInstance) ([]byte, error) {
	return encodeBootstrapInventoryItemFrameWithTemplates(instance, nil)
}

func encodeBootstrapInventoryItemFrameWithTemplates(instance inventory.ItemInstance, templates map[uint32]itemcatalog.Template) ([]byte, error) {
	if err := instance.Validate(); err != nil {
		return nil, err
	}
	if instance.Equipped {
		return nil, fmt.Errorf("bootstrap inventory item must be unequipped: %d", instance.ID)
	}
	position, err := itemproto.CarriedInventoryPosition(uint16(instance.Slot))
	if err != nil {
		return nil, fmt.Errorf("bootstrap inventory slot out of range: %d", instance.Slot)
	}
	return encodeBootstrapItemFrameWithTemplates(position, instance, templates)
}

func encodeBootstrapEquipmentItemFrame(instance inventory.ItemInstance) ([]byte, error) {
	return encodeBootstrapEquipmentItemFrameWithTemplates(instance, nil)
}

func encodeBootstrapEquipmentItemFrameWithTemplates(instance inventory.ItemInstance, templates map[uint32]itemcatalog.Template) ([]byte, error) {
	if err := instance.Validate(); err != nil {
		return nil, err
	}
	if !instance.Equipped {
		return nil, fmt.Errorf("bootstrap equipment item must be equipped: %d", instance.ID)
	}
	position, ok := equipmentBootstrapPosition(instance.EquipSlot)
	if !ok {
		return nil, fmt.Errorf("bootstrap equipment slot unsupported: %s", instance.EquipSlot.String())
	}
	return encodeBootstrapItemFrameWithTemplates(position, instance, templates)
}

func encodeBootstrapGroundPickupInventoryFrames(result player.GroundItemPickupResult, templates map[uint32]itemcatalog.Template) ([][]byte, bool) {
	frames := make([][]byte, 0, len(result.UpdatedItems)+1)
	if result.Merged {
		frame, ok := encodeBootstrapGroundPickupUpdateFrame(result.Updated, templates)
		if !ok {
			return nil, false
		}
		frames = append(frames, frame)
	} else if result.Split {
		for _, updated := range result.UpdatedItems {
			frame, ok := encodeBootstrapGroundPickupUpdateFrame(updated, templates)
			if !ok {
				return nil, false
			}
			frames = append(frames, frame)
		}
	}
	if result.Placed.ID != 0 {
		frame, ok := encodeBootstrapGroundPickupSetFrame(result.Placed, templates)
		if !ok {
			return nil, false
		}
		frames = append(frames, frame)
	}
	return frames, len(frames) > 0
}

func encodeBootstrapGroundPickupSetFrame(instance inventory.ItemInstance, templates map[uint32]itemcatalog.Template) ([]byte, bool) {
	position, err := itemproto.CarriedInventoryPosition(uint16(instance.Slot))
	if err != nil {
		return nil, false
	}
	frame, err := encodeBootstrapItemFrameWithTemplates(position, instance, templates)
	if err != nil {
		return nil, false
	}
	return frame, true
}

func encodeBootstrapGroundPickupUpdateFrame(instance inventory.ItemInstance, templates map[uint32]itemcatalog.Template) ([]byte, bool) {
	position, err := itemproto.CarriedInventoryPosition(uint16(instance.Slot))
	if err != nil {
		return nil, false
	}
	frame, err := encodeBootstrapItemUpdateFrameWithTemplates(position, instance, templates)
	if err != nil {
		return nil, false
	}
	return frame, true
}

func encodeBootstrapItemFrame(position itemproto.Position, instance inventory.ItemInstance) ([]byte, error) {
	return encodeBootstrapItemFrameWithTemplates(position, instance, nil)
}

func encodeBootstrapItemFrameWithTemplates(position itemproto.Position, instance inventory.ItemInstance, templates map[uint32]itemcatalog.Template) ([]byte, error) {
	packet, err := bootstrapItemSetPacket(position, instance, templates)
	if err != nil {
		return nil, err
	}
	return itemproto.EncodeSet(packet), nil
}

func nextSafeboxSplitItemID(selectedPlayer *player.Runtime, safeboxItems map[uint8]inventory.ItemInstance) uint64 {
	var maxID uint64
	if selectedPlayer != nil {
		for _, item := range selectedPlayer.LiveInventory() {
			if item.ID > maxID {
				maxID = item.ID
			}
		}
		for _, item := range selectedPlayer.LiveEquipment() {
			if item.ID > maxID {
				maxID = item.ID
			}
		}
	}
	for _, item := range safeboxItems {
		if item.ID > maxID {
			maxID = item.ID
		}
	}
	if maxID == ^uint64(0) {
		return 0
	}
	return maxID + 1
}

// safeboxWholeStackRelocateItem builds the identity-preserving destination cell for a
// whole-stack empty-destination SAFEBOX_ITEM_MOVE. Presence-aware sockets/attributes
// are cloned so the relocated cell cannot alias the pre-move source snapshot pointers.
func safeboxWholeStackRelocateItem(source inventory.ItemInstance, slot inventory.SlotIndex) (inventory.ItemInstance, bool) {
	if source.Count == 0 {
		return inventory.ItemInstance{}, false
	}
	destination := source
	destination.Slot = slot
	destination.Equipped = false
	destination.EquipSlot = inventory.EquipmentSlotNone
	destination.Sockets = source.CloneSockets()
	destination.Attributes = source.CloneAttributes()
	if err := destination.Validate(); err != nil {
		return inventory.ItemInstance{}, false
	}
	return destination, true
}

// safeboxPartialSplitDestinationItem builds the new-identity destination cell for a
// partial empty-destination SAFEBOX_ITEM_MOVE. Presence-aware sockets/attributes are
// cloned so the split cell cannot alias the source remainder's pointers.
func safeboxPartialSplitDestinationItem(source inventory.ItemInstance, nextID uint64, count uint16, slot inventory.SlotIndex) (inventory.ItemInstance, bool) {
	if nextID == 0 || count == 0 || count >= source.Count {
		return inventory.ItemInstance{}, false
	}
	destination := source
	destination.ID = nextID
	destination.Count = count
	destination.Slot = slot
	destination.Equipped = false
	destination.EquipSlot = inventory.EquipmentSlotNone
	destination.Sockets = source.CloneSockets()
	destination.Attributes = source.CloneAttributes()
	if err := destination.Validate(); err != nil {
		return inventory.ItemInstance{}, false
	}
	return destination, true
}

// safeboxPartialSplitRemainderItem builds the still-occupied source cell after a
// counted empty-destination SAFEBOX_ITEM_MOVE split. Count is decremented in
// place, and presence-aware sockets/attributes are cloned so later writes cannot
// alias the pre-split open-presentation pointers.
func safeboxPartialSplitRemainderItem(source inventory.ItemInstance, moveCount uint16) (inventory.ItemInstance, bool) {
	if moveCount == 0 || moveCount >= source.Count {
		return inventory.ItemInstance{}, false
	}
	remainder := source
	remainder.Count -= moveCount
	remainder.Sockets = source.CloneSockets()
	remainder.Attributes = source.CloneAttributes()
	if err := remainder.Validate(); err != nil {
		return inventory.ItemInstance{}, false
	}
	return remainder, true
}

// safeboxPartialMergeRemainderItem builds the still-occupied source cell after a
// compatible partial SAFEBOX_ITEM_MOVE merge. Count is decremented in place, and
// presence-aware sockets/attributes are cloned so later writes cannot alias the
// pre-merge open-presentation pointers.
func safeboxPartialMergeRemainderItem(source inventory.ItemInstance, moveCount uint16) (inventory.ItemInstance, bool) {
	if moveCount == 0 || moveCount >= source.Count {
		return inventory.ItemInstance{}, false
	}
	remainder := source
	remainder.Count -= moveCount
	remainder.Sockets = source.CloneSockets()
	remainder.Attributes = source.CloneAttributes()
	if err := remainder.Validate(); err != nil {
		return inventory.ItemInstance{}, false
	}
	return remainder, true
}

func encodeBootstrapSafeboxSetFrame(position itemproto.Position, instance inventory.ItemInstance, templates map[uint32]itemcatalog.Template) ([]byte, error) {
	packet, err := bootstrapItemSetPacket(position, instance, templates)
	if err != nil {
		return nil, err
	}
	return itemproto.EncodeSafeboxSet(packet), nil
}

func encodeBootstrapMallSetFrame(position itemproto.Position, instance inventory.ItemInstance, templates map[uint32]itemcatalog.Template) ([]byte, error) {
	packet, err := bootstrapItemSetPacket(position, instance, templates)
	if err != nil {
		return nil, err
	}
	return itemproto.EncodeMallSet(packet), nil
}

func bootstrapItemSetPacket(position itemproto.Position, instance inventory.ItemInstance, templates map[uint32]itemcatalog.Template) (itemproto.SetPacket, error) {
	if instance.Count > 255 {
		return itemproto.SetPacket{}, fmt.Errorf("bootstrap item count exceeds legacy uint8: %d", instance.Count)
	}
	template := templates[instance.Vnum]
	return itemproto.SetPacket{
		Position:   position,
		Vnum:       instance.Vnum,
		Count:      uint8(instance.Count),
		Flags:      bootstrapItemFlags(template),
		AntiFlags:  bootstrapItemAntiFlags(template),
		Highlight:  bootstrapItemHighlight(template),
		Sockets:    resolveItemSockets(instance, template),
		Attributes: resolveItemAttributes(instance, template),
	}, nil
}

func bootstrapItemFlags(template itemcatalog.Template) uint32 {
	var flags uint32
	if template.Refineable {
		flags |= itemproto.ItemFlagRefineable
	}
	if template.Save {
		flags |= itemproto.ItemFlagSave
	}
	if template.Stackable {
		flags |= itemproto.ItemFlagStackable
	}
	if template.SellCountPerGold {
		flags |= itemproto.ItemFlagCountPerGold
	}
	if template.SlowQuery {
		flags |= itemproto.ItemFlagSlowQuery
	}
	if template.Rare {
		flags |= itemproto.ItemFlagRare
	}
	if template.Unique {
		flags |= itemproto.ItemFlagUnique
	}
	if template.MakeCount {
		flags |= itemproto.ItemFlagMakeCount
	}
	if template.Irremovable {
		flags |= itemproto.ItemFlagIrremovable
	}
	if template.ConfirmWhenUse {
		flags |= itemproto.ItemFlagConfirmWhenUse
	}
	if template.QuestUse {
		flags |= itemproto.ItemFlagQuestUse
	}
	if template.QuestUseMultiple {
		flags |= itemproto.ItemFlagQuestUseMultiple
	}
	if template.Log {
		flags |= itemproto.ItemFlagLog
	}
	if template.Applicable {
		flags |= itemproto.ItemFlagApplicable
	}
	return flags
}

func bootstrapItemHighlight(template itemcatalog.Template) uint8 {
	if template.Highlight {
		return 1
	}
	return 0
}

func bootstrapItemSockets(template itemcatalog.Template) [itemproto.ItemSocketCount]int32 {
	return [itemproto.ItemSocketCount]int32(template.Sockets)
}

func resolveItemSockets(instance inventory.ItemInstance, template itemcatalog.Template) [itemproto.ItemSocketCount]int32 {
	fallback := inventory.SocketValues(template.Sockets)
	return [itemproto.ItemSocketCount]int32(instance.EffectiveSockets(fallback))
}

func isMyShopAutoPotionVnum(vnum uint32) bool {
	return vnum >= 72723 && vnum <= 72730
}

// deactivateMyShopOpenAutoPotionSockets clears socket0 on listed auto-potion
// cells whose effective socket0 is 1. Returns the updated instances in stock
// order for ITEM_UPDATE emission. ok is false only on unexpected live-state
// failure; callers should roll back the open mutation.
func deactivateMyShopOpenAutoPotionSockets(
	selectedPlayer *player.Runtime,
	stock []myShopStockRow,
	templates map[uint32]itemcatalog.Template,
) (updated []inventory.ItemInstance, ok bool) {
	if selectedPlayer == nil {
		return nil, false
	}
	updated = make([]inventory.ItemInstance, 0)
	for _, row := range stock {
		if !isMyShopAutoPotionVnum(row.Vnum) {
			continue
		}
		template, found := templates[row.Vnum]
		if !found || !itemcatalog.ValidTemplate(template) {
			continue
		}
		liveItem, _, equippedStock, found := resolveMyShopOpenStockItem(selectedPlayer, itemproto.InventoryPosition(row.Cell))
		if !found || equippedStock || liveItem.Vnum != row.Vnum || liveItem.Count != uint16(row.Count) {
			continue
		}
		effective := resolveItemSockets(liveItem, template)
		if effective[0] != 1 {
			continue
		}
		sockets := inventory.SocketValues(effective)
		sockets[0] = 0
		changed, applied := selectedPlayer.SetCarriedItemSockets(inventory.SlotIndex(row.Cell), sockets)
		if !applied {
			return nil, false
		}
		updated = append(updated, changed)
	}
	return updated, true
}

func bootstrapItemAttributes(template itemcatalog.Template) [itemproto.ItemAttributeCount]itemproto.Attribute {
	var attributes [itemproto.ItemAttributeCount]itemproto.Attribute
	for i, attribute := range template.Attributes {
		attributes[i] = itemproto.Attribute{Type: attribute.Type, Value: attribute.Value}
	}
	return attributes
}

func resolveItemAttributes(instance inventory.ItemInstance, template itemcatalog.Template) [itemproto.ItemAttributeCount]itemproto.Attribute {
	fallback := inventory.AttributeValues{}
	for i, attribute := range template.Attributes {
		fallback[i] = inventory.Attribute{Type: attribute.Type, Value: attribute.Value}
	}
	effective := instance.EffectiveAttributes(fallback)
	var attributes [itemproto.ItemAttributeCount]itemproto.Attribute
	for i, attribute := range effective {
		attributes[i] = itemproto.Attribute{Type: attribute.Type, Value: attribute.Value}
	}
	return attributes
}

func bootstrapItemAntiFlags(template itemcatalog.Template) uint32 {
	var flags uint32
	if template.AntiFemale {
		flags |= itemproto.AntiFlagFemale
	}
	if template.AntiMale {
		flags |= itemproto.AntiFlagMale
	}
	if template.AntiWarrior {
		flags |= itemproto.AntiFlagWarrior
	}
	if template.AntiAssassin {
		flags |= itemproto.AntiFlagAssassin
	}
	if template.AntiSura {
		flags |= itemproto.AntiFlagSura
	}
	if template.AntiShaman {
		flags |= itemproto.AntiFlagShaman
	}
	if template.AntiEmpireA {
		flags |= itemproto.AntiFlagEmpireA
	}
	if template.AntiEmpireB {
		flags |= itemproto.AntiFlagEmpireB
	}
	if template.AntiEmpireC {
		flags |= itemproto.AntiFlagEmpireC
	}
	if template.AntiDrop {
		flags |= itemproto.AntiFlagDrop
	}
	if template.AntiSell {
		flags |= itemproto.AntiFlagSell
	}
	if template.AntiGive {
		flags |= itemproto.AntiFlagGive
	}
	if template.AntiStack {
		flags |= itemproto.AntiFlagStack
	}
	if template.AntiGet {
		flags |= itemproto.AntiFlagGet
	}
	if template.AntiSave {
		flags |= itemproto.AntiFlagSave
	}
	if template.AntiPKDrop {
		flags |= itemproto.AntiFlagPKDrop
	}
	if template.AntiMyShop {
		flags |= itemproto.AntiFlagMyShop
	}
	if template.AntiSafebox {
		flags |= itemproto.AntiFlagSafebox
	}
	return flags
}

func encodeBootstrapItemUpdateFrame(position itemproto.Position, instance inventory.ItemInstance) ([]byte, error) {
	return encodeBootstrapItemUpdateFrameWithTemplates(position, instance, nil)
}

func encodeBootstrapItemUpdateFrameWithTemplates(position itemproto.Position, instance inventory.ItemInstance, templates map[uint32]itemcatalog.Template) ([]byte, error) {
	if instance.Count > 255 {
		return nil, fmt.Errorf("bootstrap item count exceeds legacy uint8: %d", instance.Count)
	}
	template := templates[instance.Vnum]
	return itemproto.EncodeUpdate(itemproto.UpdatePacket{
		Position:   position,
		Count:      uint8(instance.Count),
		Sockets:    resolveItemSockets(instance, template),
		Attributes: resolveItemAttributes(instance, template),
	}), nil
}

func encodeBootstrapItemGetFrame(instance inventory.ItemInstance) ([]byte, error) {
	return encodeBootstrapItemGetFrameWithPartyArg(instance, itemproto.GetArgNormal, "")
}

func encodeBootstrapItemGetFrameWithPartyArg(instance inventory.ItemInstance, arg uint8, fromName string) ([]byte, error) {
	if instance.Count > 255 {
		return nil, fmt.Errorf("bootstrap item count exceeds legacy uint8: %d", instance.Count)
	}
	return itemproto.EncodeGet(itemproto.GetPacket{
		Vnum:     instance.Vnum,
		Count:    uint8(instance.Count),
		Arg:      arg,
		FromName: fromName,
	}), nil
}

func equipmentBootstrapPosition(slot inventory.EquipmentSlot) (itemproto.Position, bool) {
	wearIndex, ok := equipmentBootstrapWearIndex(slot)
	if !ok {
		return itemproto.Position{}, false
	}
	position, err := itemproto.EquipmentPosition(wearIndex)
	if err != nil {
		return itemproto.Position{}, false
	}
	return position, true
}

func equipmentBootstrapWearIndex(slot inventory.EquipmentSlot) (uint16, bool) {
	const costumeHairWearIndex uint16 = 20
	var wearIndex uint16
	switch slot {
	case inventory.EquipmentSlotBody:
		wearIndex = 0
	case inventory.EquipmentSlotHead:
		wearIndex = 1
	case inventory.EquipmentSlotShoes:
		wearIndex = 2
	case inventory.EquipmentSlotWrist:
		wearIndex = 3
	case inventory.EquipmentSlotWeapon:
		wearIndex = 4
	case inventory.EquipmentSlotNeck:
		wearIndex = 5
	case inventory.EquipmentSlotEar:
		wearIndex = 6
	case inventory.EquipmentSlotUnique1:
		wearIndex = 7
	case inventory.EquipmentSlotUnique2:
		wearIndex = 8
	case inventory.EquipmentSlotArrow:
		wearIndex = 9
	case inventory.EquipmentSlotShield:
		wearIndex = 10
	case inventory.EquipmentSlotHair:
		wearIndex = costumeHairWearIndex
	default:
		return 0, false
	}
	return wearIndex, true
}

func equipmentBootstrapSlot(wearIndex uint16) (inventory.EquipmentSlot, bool) {
	const costumeHairWearIndex uint16 = 20
	switch wearIndex {
	case 0:
		return inventory.EquipmentSlotBody, true
	case 1:
		return inventory.EquipmentSlotHead, true
	case 2:
		return inventory.EquipmentSlotShoes, true
	case 3:
		return inventory.EquipmentSlotWrist, true
	case 4:
		return inventory.EquipmentSlotWeapon, true
	case 5:
		return inventory.EquipmentSlotNeck, true
	case 6:
		return inventory.EquipmentSlotEar, true
	case 7:
		return inventory.EquipmentSlotUnique1, true
	case 8:
		return inventory.EquipmentSlotUnique2, true
	case 9:
		return inventory.EquipmentSlotArrow, true
	case 10:
		return inventory.EquipmentSlotShield, true
	case costumeHairWearIndex:
		return inventory.EquipmentSlotHair, true
	default:
		return inventory.EquipmentSlotNone, false
	}
}

func ticketMoveAckPacket(character loginticket.Character, packet movep.MovePacket) movep.MoveAckPacket {
	return movep.MoveAckPacket{
		Func:     packet.Func,
		Arg:      packet.Arg,
		Rot:      packet.Rot,
		VID:      character.VID,
		X:        packet.X,
		Y:        packet.Y,
		Time:     packet.Time,
		Duration: 250,
	}
}

func ticketSyncPositionAckPacket(character loginticket.Character) movep.SyncPositionAckPacket {
	return movep.SyncPositionAckPacket{Elements: []movep.SyncPositionElement{{VID: character.VID, X: character.X, Y: character.Y}}}
}

func ticketActorChatDeliveryPacket(character loginticket.Character, packet chatproto.ClientChatPacket) chatproto.ChatDeliveryPacket {
	return chatproto.ChatDeliveryPacket{
		Type:    packet.Type,
		VID:     character.VID,
		Empire:  0,
		Message: fmt.Sprintf("%s : %s", character.Name, packet.Message),
	}
}

func ticketSystemChatDeliveryPacket(packet chatproto.ClientChatPacket) chatproto.ChatDeliveryPacket {
	return chatproto.ChatDeliveryPacket{
		Type:    packet.Type,
		VID:     0,
		Empire:  0,
		Message: packet.Message,
	}
}

func ticketWhisperDeliveryPacket(character loginticket.Character, packet chatproto.ClientWhisperPacket) chatproto.ServerWhisperPacket {
	return chatproto.ServerWhisperPacket{
		Type:     chatproto.WhisperTypeChat,
		FromName: character.Name,
		Message:  packet.Message,
	}
}

func ticketWhisperNotExistPacket(target string) chatproto.ServerWhisperPacket {
	return chatproto.ServerWhisperPacket{
		Type:     chatproto.WhisperTypeNotExist,
		FromName: target,
	}
}

func ticketPlayerCreateSuccessPacket(character loginticket.Character, index uint8, addr uint32, port uint16) worldproto.PlayerCreateSuccessPacket {
	return worldproto.PlayerCreateSuccessPacket{
		Index: index,
		Player: loginproto.SimplePlayer{
			ID:          character.ID,
			Name:        character.Name,
			Job:         character.Job,
			Level:       character.Level,
			PlayMinutes: character.PlayMinutes,
			ST:          character.ST,
			HT:          character.HT,
			DX:          character.DX,
			IQ:          character.IQ,
			MainPart:    character.MainPart,
			ChangeName:  character.ChangeName,
			HairPart:    character.HairPart,
			Dummy:       character.Dummy,
			X:           character.X,
			Y:           character.Y,
			Addr:        addr,
			Port:        port,
			SkillGroup:  character.SkillGroup,
		},
	}
}

func createCharacterInTicket(ticket *loginticket.Ticket, packet worldproto.CharacterCreatePacket, empire uint8) (loginticket.Character, uint8, bool) {
	return createCharacterInTicketAbove(ticket, packet, empire, characterIdentityFloor{})
}

// characterIdentityFloor is the highest character id and vid held by any
// existing character of any account. A new character is assigned an id and a
// vid above both this floor and the ticket's own roster. The zero value means
// "no other account is known": the allocation then follows the roster alone.
type characterIdentityFloor struct {
	id  uint32
	vid uint32
}

func createCharacterInTicketAbove(ticket *loginticket.Ticket, packet worldproto.CharacterCreatePacket, empire uint8, floor characterIdentityFloor) (loginticket.Character, uint8, bool) {
	if ticket == nil || packet.Index >= loginproto.PlayerCount {
		return loginticket.Character{}, 0, false
	}
	if !isValidEmpire(empire) {
		return loginticket.Character{}, 0, false
	}
	if !isValidCharacterName(packet.Name) || !isValidCreateRace(packet.RaceNum) || packet.Shape > 1 {
		return loginticket.Character{}, 0, false
	}
	if hasDuplicateCharacterName(ticket.Characters, packet.Name) {
		return loginticket.Character{}, 1, false
	}

	index := int(packet.Index)
	if index < len(ticket.Characters) && ticket.Characters[index].ID != 0 {
		return loginticket.Character{}, 0, false
	}
	id := nextCharacterID(ticket.Characters, floor.id)
	vid := nextCharacterVID(ticket.Characters, floor.vid)
	// Zero denotes exhaustion, not a valid new identity. Check both before
	// changing the ticket or persisting an account.
	if id == 0 || vid == 0 {
		return loginticket.Character{}, 0, false
	}
	if len(ticket.Characters) <= index {
		extended := make([]loginticket.Character, index+1)
		copy(extended, ticket.Characters)
		ticket.Characters = extended
	}

	character := buildCreatedCharacter(id, vid, packet, empire)
	ticket.Characters[index] = character
	return character, 0, true
}

type initialCharacterStats struct {
	ST    uint8
	HT    uint8
	DX    uint8
	IQ    uint8
	MaxHP int32
	MaxSP int32
}

func buildCreatedCharacter(id uint32, vid uint32, packet worldproto.CharacterCreatePacket, empire uint8) loginticket.Character {
	stats := initialStatsForRace(packet.RaceNum)
	mapIndex, x, y := legacyCreatePositionForEmpire(empire)
	points := initialPointsForRace(packet.RaceNum)
	return loginticket.Character{
		ID:          id,
		VID:         vid,
		Name:        packet.Name,
		Job:         uint8(packet.RaceNum),
		RaceNum:     packet.RaceNum,
		Level:       1,
		PlayMinutes: 0,
		ST:          stats.ST,
		HT:          stats.HT,
		DX:          stats.DX,
		IQ:          stats.IQ,
		MainPart:    uint16(packet.Shape),
		ChangeName:  0,
		HairPart:    0,
		Dummy:       [4]byte{},
		X:           x,
		Y:           y,
		Z:           0,
		MapIndex:    mapIndex,
		Empire:      empire,
		SkillGroup:  0,
		Points:      points,
	}
}

func legacyCreatePositionForEmpire(empire uint8) (uint32, int32, int32) {
	switch empire {
	case 1:
		return bootstrapMapIndex, 459800, 953900
	case 2:
		return 21, 52070, 166600
	case 3:
		return 41, 957300, 255200
	default:
		return bootstrapMapIndex, 459800, 953900
	}
}

func initialStatsForRace(race uint16) initialCharacterStats {
	switch race {
	case 0, 4:
		return initialCharacterStats{ST: 6, HT: 4, DX: 3, IQ: 3, MaxHP: 600, MaxSP: 200}
	case 1, 5:
		return initialCharacterStats{ST: 4, HT: 3, DX: 6, IQ: 3, MaxHP: 650, MaxSP: 200}
	case 2, 6:
		return initialCharacterStats{ST: 5, HT: 3, DX: 3, IQ: 5, MaxHP: 650, MaxSP: 200}
	case 3, 7:
		return initialCharacterStats{ST: 3, HT: 4, DX: 3, IQ: 6, MaxHP: 700, MaxSP: 200}
	default:
		return initialCharacterStats{}
	}
}

func initialPointsForRace(race uint16) [worldproto.PointCount]int32 {
	stats := initialStatsForRace(race)
	var points [worldproto.PointCount]int32
	points[0] = 1
	points[1] = stats.MaxHP
	points[2] = stats.MaxSP
	return points
}

// nextCharacterID returns the id after the highest one in the roster and in
// floorID, which is the highest id of every account.
func nextCharacterID(characters []loginticket.Character, floorID uint32) uint32 {
	maxID := floorID
	for _, character := range characters {
		if character.ID > maxID {
			maxID = character.ID
		}
	}
	if maxID == 0 {
		return 1
	}
	if maxID == ^uint32(0) {
		return 0
	}
	return maxID + 1
}

// nextCharacterVID returns the vid after the highest one in the roster and in
// floorVID, which is the highest vid of every account.
func nextCharacterVID(characters []loginticket.Character, floorVID uint32) uint32 {
	maxVID := floorVID
	for _, character := range characters {
		if character.VID > maxVID {
			maxVID = character.VID
		}
	}
	if maxVID == 0 {
		return 0x01020304
	}
	if maxVID == ^uint32(0) {
		return 0
	}
	return maxVID + 1
}

func isValidEmpire(empire uint8) bool {
	switch empire {
	case 1, 2, 3:
		return true
	default:
		return false
	}
}

func hasAnyCharacters(characters []loginticket.Character) bool {
	for _, character := range characters {
		if character.ID != 0 {
			return true
		}
	}
	return false
}

func isValidCreateRace(race uint16) bool {
	switch race {
	case 0, 1, 2, 3, 4, 5, 6, 7:
		return true
	default:
		return false
	}
}

func isValidCharacterName(name string) bool {
	if name == "" || len(name) >= worldproto.CharacterNameFieldSize {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == '_':
		default:
			return false
		}
	}
	return true
}

func hasDuplicateCharacterName(characters []loginticket.Character, name string) bool {
	for _, character := range characters {
		if character.ID != 0 && strings.EqualFold(character.Name, name) {
			return true
		}
	}
	return false
}

// listAccountsForCharacterCreate lists every account of the store for a
// CHARACTER_CREATE. listable is false when the store cannot list accounts: it
// then has no other account to compare against and the allocation stays per
// account. listed is false when the store can list accounts but listing failed:
// nothing about the other accounts is proven and the caller must refuse the
// create.
func listAccountsForCharacterCreate(store accountstore.Store) (accounts []accountstore.Account, listable bool, listed bool) {
	lister, ok := store.(interface {
		List() ([]accountstore.Account, error)
	})
	if !ok {
		return nil, false, false
	}
	accounts, err := lister.List()
	if err != nil {
		return nil, true, false
	}
	return accounts, true, true
}

// loadCurrentAccountForCharacterCreate reads the account of login as it is
// stored now, without writing anything. A CHARACTER_CREATE starts from this
// roster, not from the one a session loaded at login, because another session
// of the same account may have changed it since. An account that cannot be
// loaded, or that is assigned to another channel, proves nothing about its free
// slots and names: the caller must refuse the create.
func loadCurrentAccountForCharacterCreate(store accountstore.Store, login string) (accountstore.Account, bool) {
	account, err := store.Load(login)
	if err != nil {
		return accountstore.Account{}, false
	}
	if !account.MatchesLocalChannel(accountstore.DefaultLocalChannelID) {
		return accountstore.Account{}, false
	}
	account.Characters = cloneCharacters(account.Characters)
	return account, true
}

// highestCharacterIdentity returns the highest character id and vid held by any
// character of any listed account.
func highestCharacterIdentity(accounts []accountstore.Account) characterIdentityFloor {
	var floor characterIdentityFloor
	for _, account := range accounts {
		for _, character := range account.Characters {
			if character.ID > floor.id {
				floor.id = character.ID
			}
			if character.VID > floor.vid {
				floor.vid = character.VID
			}
		}
	}
	return floor
}

// characterNameHeldInAccounts reports whether a character of an account other
// than login already holds name, ignoring case.
func characterNameHeldInAccounts(accounts []accountstore.Account, login string, name string) bool {
	for _, account := range accounts {
		if strings.EqualFold(account.Login, login) {
			continue
		}
		if hasDuplicateCharacterName(account.Characters, name) {
			return true
		}
	}
	return false
}

func stubCharacters() []loginticket.Character {
	first := loginticket.Character{
		ID:          1,
		VID:         0x01020304,
		Name:        "MkmkWar",
		Job:         0,
		RaceNum:     0,
		Level:       15,
		PlayMinutes: 4321,
		ST:          6,
		HT:          5,
		DX:          4,
		IQ:          3,
		MainPart:    101,
		ChangeName:  0,
		HairPart:    201,
		Dummy:       [4]byte{1, 2, 3, 4},
		X:           bootstrapShinsooYonganStartX,
		Y:           bootstrapShinsooYonganStartY,
		Z:           0,
		MapIndex:    bootstrapMapIndex,
		Empire:      2,
		SkillGroup:  1,
		GuildID:     10,
		GuildName:   "Alpha",
	}
	first.Points[0] = 15
	first.Points[1] = 1234
	first.Points[2] = 5678
	first.Points[3] = 900
	first.Points[4] = 1000
	first.Points[5] = 200
	first.Points[6] = 300
	first.Points[7] = 999999
	first.Points[8] = 50

	second := loginticket.Character{
		ID:          2,
		VID:         0x01020305,
		Name:        "MkmkSura",
		Job:         3,
		RaceNum:     3,
		Level:       12,
		PlayMinutes: 2100,
		ST:          4,
		HT:          5,
		DX:          3,
		IQ:          8,
		MainPart:    102,
		ChangeName:  0,
		HairPart:    202,
		Dummy:       [4]byte{5, 6, 7, 8},
		X:           1200,
		Y:           2100,
		Z:           0,
		MapIndex:    bootstrapMapIndex,
		Empire:      2,
		SkillGroup:  2,
	}
	second.Points[0] = 12
	second.Points[1] = 900
	second.Points[2] = 1800
	second.Points[3] = 700
	second.Points[4] = 800
	second.Points[5] = 150
	second.Points[6] = 120
	second.Points[7] = 500000
	second.Points[8] = 20

	return []loginticket.Character{first, second}
}

func (r *gameRuntime) loadInteractionDefinitions() error {
	if r == nil || r.interactionStore == nil {
		return nil
	}
	snapshot, err := r.interactionStore.Load()
	if err != nil {
		if errors.Is(err, interactionstore.ErrSnapshotNotFound) {
			r.interactionDefinitionMu.Lock()
			r.interactionDefinitions = nil
			r.interactionDefinitionMu.Unlock()
			return nil
		}
		return err
	}
	if err := r.validateInteractionDefinitions(snapshot); err != nil {
		return err
	}
	definitions := buildInteractionDefinitionIndex(snapshot)
	r.interactionDefinitionMu.Lock()
	r.interactionDefinitions = definitions
	r.interactionDefinitionMu.Unlock()
	return nil
}

func (r *gameRuntime) loadItemTemplates() error {
	if r == nil || r.itemStore == nil {
		return nil
	}
	snapshot, err := r.itemStore.Load()
	if err != nil {
		if errors.Is(err, itemcatalog.ErrSnapshotNotFound) {
			r.itemTemplates = buildItemTemplateIndex(defaultBootstrapItemTemplateSnapshot())
			r.itemTemplatesAuthored = false
			r.sharedWorld.SetItemTemplates(r.itemTemplates)
			return nil
		}
		return err
	}
	if len(snapshot.Templates) == 0 {
		r.itemTemplates = buildItemTemplateIndex(defaultBootstrapItemTemplateSnapshot())
		r.itemTemplatesAuthored = false
		r.sharedWorld.SetItemTemplates(r.itemTemplates)
		return nil
	}
	r.itemTemplates = buildItemTemplateIndex(snapshot)
	r.itemTemplatesAuthored = true
	r.sharedWorld.SetItemTemplates(r.itemTemplates)
	return nil
}

func (r *gameRuntime) loadCubeRecipes() error {
	if r == nil {
		return nil
	}
	if r.cubeStore == nil {
		r.cubeRecipes = cubestore.BootstrapSnapshot()
		r.cubeRecipesAuthored = false
		return nil
	}
	snapshot, err := r.cubeStore.Load()
	if err != nil {
		if errors.Is(err, cubestore.ErrSnapshotNotFound) {
			r.cubeRecipes = cubestore.BootstrapSnapshot()
			r.cubeRecipesAuthored = false
			return nil
		}
		return err
	}
	if len(snapshot.NPCs) == 0 {
		r.cubeRecipes = cubestore.BootstrapSnapshot()
		r.cubeRecipesAuthored = false
		return nil
	}
	r.cubeRecipes = snapshot
	r.cubeRecipesAuthored = true
	return nil
}

func (r *gameRuntime) buildItemTemplateSnapshot() itemcatalog.Snapshot {
	if r == nil || !r.itemTemplatesAuthored || len(r.itemTemplates) == 0 {
		return itemcatalog.Snapshot{}
	}
	templates := make([]itemcatalog.Template, 0, len(r.itemTemplates))
	for _, template := range r.itemTemplates {
		templates = append(templates, template)
	}
	return itemcatalog.NormalizeSnapshot(itemcatalog.Snapshot{Templates: templates})
}

func (r *gameRuntime) buildCubeRecipeSnapshot() cubestore.Snapshot {
	if r == nil || !r.cubeRecipesAuthored {
		return cubestore.Snapshot{}
	}
	return cubestore.NormalizeSnapshot(r.cubeRecipes)
}

func (r *gameRuntime) replaceCubeRecipes(snapshot cubestore.Snapshot) error {
	if r == nil {
		return ErrContentBundleUnavailable
	}
	normalized := cubestore.NormalizeSnapshot(snapshot)
	if len(normalized.NPCs) == 0 {
		r.cubeRecipes = cubestore.BootstrapSnapshot()
		r.cubeRecipesAuthored = false
		if r.cubeStore != nil {
			if err := r.cubeStore.Save(normalized); err != nil {
				return err
			}
		}
		return nil
	}
	if !cubestore.ValidSnapshot(normalized) {
		return cubestore.ErrInvalidSnapshot
	}
	if r.cubeStore != nil {
		if err := r.cubeStore.Save(normalized); err != nil {
			return err
		}
	}
	r.cubeRecipes = normalized
	r.cubeRecipesAuthored = true
	return nil
}

func (r *gameRuntime) replaceItemTemplates(snapshot itemcatalog.Snapshot) error {
	if r == nil || r.itemStore == nil {
		return ErrContentBundleUnavailable
	}
	normalized := itemcatalog.NormalizeSnapshot(snapshot)
	if err := r.itemStore.Save(normalized); err != nil {
		return err
	}
	r.itemTemplates = buildItemTemplateIndex(normalized)
	r.itemTemplatesAuthored = len(normalized.Templates) > 0
	if !r.itemTemplatesAuthored {
		r.itemTemplates = buildItemTemplateIndex(defaultBootstrapItemTemplateSnapshot())
	}
	r.sharedWorld.SetItemTemplates(r.itemTemplates)
	return nil
}

func (r *gameRuntime) loadPersistedStaticActors() error {
	if r == nil || r.staticStore == nil || r.sharedWorld == nil {
		return nil
	}
	snapshot, err := r.staticStore.Load()
	if err != nil {
		if errors.Is(err, staticstore.ErrSnapshotNotFound) {
			return nil
		}
		return err
	}
	rollbackProfiles, err := registerStaticStoreCombatProfiles(snapshot.CombatProfiles, snapshot.StaticActors)
	if err != nil {
		return err
	}
	loaded := false
	defer func() {
		if !loaded {
			rollbackProfiles()
		}
	}()
	for _, actor := range snapshot.StaticActors {
		if !r.interactionDefinitionExists(actor.InteractionKind, actor.InteractionRef) {
			return fmt.Errorf("%w: validate static actor interaction refs", staticstore.ErrInvalidSnapshot)
		}
		deathReward := worldruntime.StaticActorDeathReward{Experience: actor.RewardExperience, Gold: actor.RewardGold, DropVnums: append([]uint32(nil), actor.RewardDropVnums...)}
		killQuestCredit := staticActorKillQuestCredit{QuestRef: actor.RewardQuestRef, QuestFlag: actor.RewardQuestFlag, QuestFrom: actor.RewardQuestFrom, QuestTo: actor.RewardQuestTo, Text: actor.RewardQuestText, RequireQuestRef: actor.RequireQuestRef, RequireQuestFlag: actor.RequireQuestFlag, RequireQuestFrom: actor.RequireQuestFrom}
		registered, ok := r.sharedWorld.registerStaticActorWithSpawnHomeAndKillQuestCredit(actor.EntityID, actor.Name, actor.MapIndex, actor.X, actor.Y, actor.RaceNum, actor.InteractionKind, actor.InteractionRef, actor.CombatProfile, actor.SpawnGroupRef, actor.SpawnHome, deathReward, killQuestCredit)
		if !ok {
			return fmt.Errorf("%w: apply static actor snapshot", staticstore.ErrInvalidSnapshot)
		}
		if actor.SpawnGroupRef != "" && actor.CombatCurrentHP != nil && actor.RespawnReadyAt != nil && *actor.CombatCurrentHP == 0 && !actor.RespawnReadyAt.IsZero() {
			if !r.sharedWorld.restoreStillDeadSpawnGroupCombatState(registered.EntityID, actor.RespawnReadyAt.UTC()) {
				return fmt.Errorf("%w: restore still-dead spawn-group combat state", staticstore.ErrInvalidSnapshot)
			}
		} else if actor.SpawnGroupRef != "" && actor.CombatCurrentHP != nil && *actor.CombatCurrentHP > 0 && (actor.RespawnReadyAt == nil || actor.RespawnReadyAt.IsZero()) {
			if !r.sharedWorld.restoreDamagedSpawnGroupCombatState(registered.EntityID, *actor.CombatCurrentHP) {
				return fmt.Errorf("%w: restore damaged spawn-group combat state", staticstore.ErrInvalidSnapshot)
			}
		}
		if actor.SpawnGroupRef != "" && len(actor.ProximitySuppressVIDs) > 0 {
			vids := r.filterKnownCharacterProximitySuppressVIDs(actor.ProximitySuppressVIDs)
			if len(vids) > 0 && !r.sharedWorld.restorePendingProximityAggroSuppressByVID(registered.EntityID, vids) {
				return fmt.Errorf("%w: restore proximity-suppress spawn-group state", staticstore.ErrInvalidSnapshot)
			}
		}
		// Re-read after still-dead overlay restore. The register snapshot is still
		// live, so syncing it would arm return-step for a rematerialized
		// return_required corpse. Homeward already re-reads by entity.
		r.syncSpawnGroupReturnStepScheduleForEntity(registered.EntityID)
		r.syncSpawnGroupHomewardStepScheduleForEntity(registered.EntityID)
		r.syncSpawnGroupRoamStepScheduleForEntity(registered.EntityID)
	}
	loaded = true
	return nil
}

func buildInteractionDefinitionIndex(snapshot interactionstore.Snapshot) map[string]interactionstore.Definition {
	if len(snapshot.Definitions) == 0 {
		return nil
	}
	definitions := make(map[string]interactionstore.Definition, len(snapshot.Definitions))
	for _, definition := range snapshot.Definitions {
		definition = interactionstore.NormalizeDefinition(definition)
		definitions[interactionDefinitionKey(definition.Kind, definition.Ref)] = definition
	}
	return definitions
}

func buildItemTemplateIndex(snapshot itemcatalog.Snapshot) map[uint32]itemcatalog.Template {
	if len(snapshot.Templates) == 0 {
		return nil
	}
	templates := make(map[uint32]itemcatalog.Template, len(snapshot.Templates))
	for _, template := range snapshot.Templates {
		templates[template.Vnum] = template
	}
	return templates
}

func defaultBootstrapItemTemplateSnapshot() itemcatalog.Snapshot {
	return itemcatalog.Snapshot{Templates: []itemcatalog.Template{
		{Vnum: 11200, Name: "Wooden Sword", Stackable: false, MaxCount: 1, EquipSlot: inventory.EquipmentSlotWeapon.String()},
		{
			Vnum:      12200,
			Name:      "Practice Blade",
			Stackable: false,
			MaxCount:  1,
			EquipSlot: inventory.EquipmentSlotWeapon.String(),
			EquipEffect: &itemcatalog.PointEffect{
				PointType:  bootstrapPlayerPointType,
				PointIndex: bootstrapPlayerPointValueIndex,
				PointDelta: 10,
			},
		},
		{
			Vnum:      12201,
			Name:      "Cursed Practice Blade",
			Stackable: false,
			MaxCount:  1,
			EquipSlot: inventory.EquipmentSlotWeapon.String(),
			EquipEffect: &itemcatalog.PointEffect{
				PointType:  bootstrapPlayerPointType,
				PointIndex: bootstrapPlayerPointValueIndex,
				PointDelta: -10,
			},
		},
		{
			Vnum:         27001,
			Name:         "Small Red Potion",
			Stackable:    true,
			MaxCount:     200,
			ShopBuyPrice: 5,
			UseEffect:    &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "consume:27001:+50"},
		},
	}}
}

func (r *gameRuntime) resolveRuntimeUseTemplate(selectedPlayer *player.Runtime, slot inventory.SlotIndex) (itemcatalog.Template, bool) {
	if player.IsOwnedWornItemUseCell(slot) {
		return r.resolveRuntimeWornCellUseTemplate(selectedPlayer, slot)
	}
	template, ok := r.resolveRuntimeItemTemplate(selectedPlayer, slot)
	if !ok || template.UseEffect == nil {
		return itemcatalog.Template{}, false
	}
	return template, true
}

func (r *gameRuntime) resolveRuntimeWornCellUseTemplate(selectedPlayer *player.Runtime, slot inventory.SlotIndex) (itemcatalog.Template, bool) {
	if r == nil || selectedPlayer == nil {
		return itemcatalog.Template{}, false
	}
	equipSlot, ok := player.OwnedWornItemUseEquipSlot(slot)
	if !ok {
		return itemcatalog.Template{}, false
	}
	for _, item := range selectedPlayer.LiveEquipment() {
		if !item.Equipped || item.EquipSlot != equipSlot {
			continue
		}
		template, ok := r.itemTemplates[item.Vnum]
		if !ok || !itemcatalog.ValidTemplate(template) || template.UseEffect == nil || template.EquipSlot != "" {
			return itemcatalog.Template{}, false
		}
		return template, true
	}
	return itemcatalog.Template{}, false
}

func resolveMyShopOpenStockItem(selectedPlayer *player.Runtime, position itemproto.Position) (inventory.ItemInstance, uint16, bool, bool) {
	if selectedPlayer == nil {
		return inventory.ItemInstance{}, 0, false, false
	}
	switch position.WindowType {
	case itemproto.WindowInventory:
		if position.Cell >= itemproto.InventoryMaxCell {
			// Legacy combined inventory namespace: wear cells are InventoryMaxCell+wearIndex.
			wearIndex := position.Cell - itemproto.InventoryMaxCell
			equipSlot, ok := equipmentBootstrapSlot(wearIndex)
			if !ok {
				return inventory.ItemInstance{}, 0, false, false
			}
			for _, item := range selectedPlayer.LiveEquipment() {
				if !item.Equipped || item.EquipSlot != equipSlot {
					continue
				}
				return item, position.Cell, true, true
			}
			return inventory.ItemInstance{}, 0, false, false
		}
		slot := inventory.SlotIndex(position.Cell)
		for _, item := range selectedPlayer.LiveInventory() {
			if item.Equipped || item.Slot != slot {
				continue
			}
			return item, position.Cell, false, true
		}
		for _, item := range selectedPlayer.LiveInventory() {
			if !item.Equipped || item.Slot != slot {
				continue
			}
			return item, position.Cell, true, true
		}
		return inventory.ItemInstance{}, 0, false, false
	case itemproto.WindowEquipment:
		equipSlot, ok := equipmentBootstrapSlot(position.Cell)
		if !ok {
			return inventory.ItemInstance{}, 0, false, false
		}
		for _, item := range selectedPlayer.LiveEquipment() {
			if !item.Equipped || item.EquipSlot != equipSlot {
				continue
			}
			stockCell := itemproto.InventoryMaxCell + position.Cell
			return item, stockCell, true, true
		}
		return inventory.ItemInstance{}, 0, false, false
	default:
		return inventory.ItemInstance{}, 0, false, false
	}
}

func (r *gameRuntime) resolveRuntimeItemTemplate(selectedPlayer *player.Runtime, slot inventory.SlotIndex) (itemcatalog.Template, bool) {
	if r == nil || selectedPlayer == nil {
		return itemcatalog.Template{}, false
	}
	for _, item := range selectedPlayer.LiveInventory() {
		if item.Equipped || item.Slot != slot {
			continue
		}
		template, ok := r.itemTemplates[item.Vnum]
		if !ok || !itemcatalog.ValidTemplate(template) {
			return itemcatalog.Template{}, false
		}
		return template, true
	}
	return itemcatalog.Template{}, false
}

func (r *gameRuntime) authoredInventoryMoveSlotCountsFitTemplates(items []inventory.ItemInstance, from inventory.SlotIndex, to inventory.SlotIndex) bool {
	if r == nil || !r.itemTemplatesAuthored || from == to || from >= inventory.CarriedInventorySlotCount || to >= inventory.CarriedInventorySlotCount {
		return true
	}
	sourceFound := false
	targetFound := false
	for _, item := range items {
		if item.Equipped {
			continue
		}
		switch item.Slot {
		case from:
			sourceFound = true
		case to:
			targetFound = true
		}
	}
	if !sourceFound || !targetFound {
		return true
	}
	for _, item := range items {
		if item.Equipped || (item.Slot != from && item.Slot != to) {
			continue
		}
		template, ok := r.itemTemplates[item.Vnum]
		if !ok || !itemcatalog.ValidTemplate(template) || template.Vnum != item.Vnum || item.Count > template.MaxCount {
			return false
		}
	}
	return true
}

func (r *gameRuntime) authoredIncompatibleInventorySwapTemplatesResolve(items []inventory.ItemInstance, from inventory.SlotIndex, to inventory.SlotIndex) bool {
	if r == nil || !r.itemTemplatesAuthored || from == to || from >= inventory.CarriedInventorySlotCount || to >= inventory.CarriedInventorySlotCount {
		return true
	}
	var sourceItem inventory.ItemInstance
	sourceFound := false
	var targetItem inventory.ItemInstance
	targetFound := false
	for _, item := range items {
		if item.Equipped {
			continue
		}
		switch item.Slot {
		case from:
			if sourceFound {
				return true
			}
			sourceItem = item
			sourceFound = true
		case to:
			if targetFound {
				return true
			}
			targetItem = item
			targetFound = true
		}
	}
	if !sourceFound || !targetFound || sourceItem.Vnum == targetItem.Vnum {
		return true
	}
	sourceTemplate, sourceOK := r.itemTemplates[sourceItem.Vnum]
	if !sourceOK || !itemcatalog.ValidTemplate(sourceTemplate) || sourceTemplate.Vnum != sourceItem.Vnum {
		return false
	}
	targetTemplate, targetOK := r.itemTemplates[targetItem.Vnum]
	if !targetOK || !itemcatalog.ValidTemplate(targetTemplate) || targetTemplate.Vnum != targetItem.Vnum {
		return false
	}
	return true
}

func (r *gameRuntime) resolveRuntimeEquipTemplate(selectedPlayer *player.Runtime, slot inventory.SlotIndex, equipSlot inventory.EquipmentSlot) (itemcatalog.Template, bool, bool) {
	if r == nil || selectedPlayer == nil || !equipSlot.Valid() {
		return itemcatalog.Template{}, false, false
	}
	for _, item := range selectedPlayer.LiveInventory() {
		if item.Equipped || item.Slot != slot {
			continue
		}
		template, ok := r.itemTemplates[item.Vnum]
		if !ok || !itemcatalog.ValidTemplate(template) || template.EquipSlot == "" {
			return itemcatalog.Template{}, false, !r.itemTemplatesAuthored
		}
		return template, true, true
	}
	return itemcatalog.Template{}, false, false
}

func (r *gameRuntime) resolveRuntimeUnequipTemplate(selectedPlayer *player.Runtime, equipSlot inventory.EquipmentSlot) (itemcatalog.Template, bool, bool) {
	if r == nil || selectedPlayer == nil || !equipSlot.Valid() {
		return itemcatalog.Template{}, false, false
	}
	for _, item := range selectedPlayer.LiveEquipment() {
		if !item.Equipped || item.EquipSlot != equipSlot {
			continue
		}
		template, ok := r.itemTemplates[item.Vnum]
		if !ok || !itemcatalog.ValidTemplate(template) {
			return itemcatalog.Template{}, false, !r.itemTemplatesAuthored
		}
		if template.EquipSlot == "" {
			return itemcatalog.Template{}, false, !r.itemTemplatesAuthored
		}
		if template.EquipEffect == nil && !template.Irremovable && !r.itemTemplatesAuthored {
			return itemcatalog.Template{}, false, true
		}
		return template, true, true
	}
	return itemcatalog.Template{}, false, false
}

func (r *gameRuntime) resolveRuntimeTemplateBackedEquipEffect(vnum uint32, equipSlot inventory.EquipmentSlot) (itemcatalog.Template, bool) {
	if r == nil || !equipSlot.Valid() {
		return itemcatalog.Template{}, false
	}
	template, ok := r.itemTemplates[vnum]
	if !ok || !itemcatalog.ValidTemplate(template) || template.EquipEffect == nil {
		return itemcatalog.Template{}, false
	}
	if !templateAuthoredForRuntimeEquipSlot(template, equipSlot) {
		return itemcatalog.Template{}, false
	}
	return template, true
}

func runtimeTemplateAllowsEquip(template itemcatalog.Template, selectedPlayer *player.Runtime, equipSlot inventory.EquipmentSlot) bool {
	if selectedPlayer == nil {
		return false
	}
	return equipment.CanEquip(template, selectedPlayer.EquipmentEligibilitySubject(), equipSlot)
}

func templateAuthoredForRuntimeEquipSlot(template itemcatalog.Template, equipSlot inventory.EquipmentSlot) bool {
	if !equipSlot.Valid() || !itemcatalog.ValidTemplate(template) || template.EquipSlot == "" {
		return false
	}
	templateSlot, ok := inventory.ParseEquipmentSlot(template.EquipSlot)
	return ok && templateSlot == equipSlot
}

func (r *gameRuntime) validateInteractionDefinitions(snapshot interactionstore.Snapshot) error {
	for _, definition := range snapshot.Definitions {
		if err := r.validateInteractionDefinition(interactionstore.NormalizeDefinition(definition)); err != nil {
			return err
		}
	}
	return nil
}

func (r *gameRuntime) validateInteractionDefinition(definition interactionstore.Definition) error {
	if !interactionstore.ValidDefinition(definition) {
		return interactionstore.ErrInvalidSnapshot
	}
	if definition.Kind != interactionstore.KindShopPreview {
		return nil
	}
	for _, catalog := range merchantCatalogs(definition) {
		for _, entry := range catalog {
			template, ok := r.itemTemplates[entry.ItemVnum]
			if !ok {
				return interactionstore.ErrInvalidSnapshot
			}
			if template.Stackable {
				if entry.Count > template.MaxCount {
					return interactionstore.ErrInvalidSnapshot
				}
				continue
			}
			if entry.Count != 1 {
				return interactionstore.ErrInvalidSnapshot
			}
		}
	}
	return nil
}

func merchantCatalogs(definition interactionstore.Definition) [][]interactionstore.MerchantCatalogEntry {
	if len(definition.Tabs) == 0 {
		return [][]interactionstore.MerchantCatalogEntry{definition.Catalog}
	}
	catalogs := make([][]interactionstore.MerchantCatalogEntry, len(definition.Tabs))
	for index := range definition.Tabs {
		catalogs[index] = merchantCatalogForTab(definition.Catalog, uint8(index))
	}
	return catalogs
}

func interactionDefinitionKey(kind string, ref string) string {
	return strings.TrimSpace(kind) + "\x00" + strings.TrimSpace(ref)
}

func (r *gameRuntime) ResolveInteractionDefinition(kind string, ref string) (InteractionDefinition, bool) {
	if r == nil || r.interactionStore == nil {
		return InteractionDefinition{}, false
	}
	r.interactionDefinitionMu.RLock()
	defer r.interactionDefinitionMu.RUnlock()
	definition, ok := r.interactionDefinitions[interactionDefinitionKey(kind, ref)]
	if !ok {
		return InteractionDefinition{}, false
	}
	return interactionstore.NormalizeDefinition(definition), true
}

func (r *gameRuntime) InteractionDefinitions() []InteractionDefinition {
	if r == nil || r.interactionStore == nil {
		return nil
	}
	r.interactionDefinitionMu.RLock()
	defer r.interactionDefinitionMu.RUnlock()
	return sortedInteractionDefinitions(r.interactionDefinitions)
}

func (r *gameRuntime) InteractionDefinition(kind string, ref string) (InteractionDefinition, bool) {
	return r.ResolveInteractionDefinition(kind, ref)
}

func (r *gameRuntime) ExportContentBundle() (contentbundle.Bundle, error) {
	if r == nil || r.staticStore == nil || r.interactionStore == nil {
		return contentbundle.Bundle{}, ErrContentBundleUnavailable
	}
	bundle, err := contentbundle.FromSnapshotsWithItemsAndCubeRecipes(buildStaticActorStoreSnapshot(r.StaticActors()), buildInteractionDefinitionSnapshot(r.interactionDefinitions), r.buildItemTemplateSnapshot(), r.buildCubeRecipeSnapshot())
	if err != nil {
		return contentbundle.Bundle{}, err
	}
	if r.sharedWorld != nil {
		refs := r.sharedWorld.targetSwitchRefsSnapshot()
		for i := range bundle.SpawnGroups {
			_, bundle.SpawnGroups[i].TargetSwitch = refs[bundle.SpawnGroups[i].Ref]
		}
	}
	questState, err := r.loadQuestStateForContentBundle()
	if err != nil {
		return contentbundle.Bundle{}, err
	}
	bundle.QuestState = questState.Flags
	bundle.QuestFlagGraphs = r.questFlagGraphsSnapshot()
	return contentbundle.Canonicalize(bundle)
}

func (r *gameRuntime) loadQuestStateForContentBundle() (queststate.Snapshot, error) {
	if r == nil || r.questStateStore == nil {
		return queststate.Snapshot{Flags: []queststate.Flag{}}, nil
	}
	r.questStateMu.Lock()
	defer r.questStateMu.Unlock()
	snapshot, err := r.questStateStore.Load()
	if err != nil {
		if errors.Is(err, queststate.ErrSnapshotNotFound) {
			return queststate.Snapshot{Flags: []queststate.Flag{}}, nil
		}
		return queststate.Snapshot{}, err
	}
	return snapshot, nil
}

func (r *gameRuntime) replaceQuestStateFromBundle(snapshot queststate.Snapshot) error {
	if r == nil || r.questStateStore == nil {
		return nil
	}
	r.questStateMu.Lock()
	defer r.questStateMu.Unlock()
	return r.questStateStore.Save(snapshot)
}

func (r *gameRuntime) ExportContentBundleSummary() (contentbundle.Summary, error) {
	bundle, err := r.ExportContentBundle()
	if err != nil {
		return contentbundle.Summary{}, err
	}
	return contentbundle.Summarize(bundle)
}

func (r *gameRuntime) PreviewContentBundleImport(candidate contentbundle.Bundle) (contentbundle.ImportPreview, error) {
	current, err := r.ExportContentBundle()
	if err != nil {
		return contentbundle.ImportPreview{}, err
	}
	return contentbundle.BuildImportPreview(current, candidate)
}

func (r *gameRuntime) ImportContentBundle(bundle contentbundle.Bundle) (contentbundle.Bundle, error) {
	if r == nil || r.staticStore == nil || r.interactionStore == nil {
		return contentbundle.Bundle{}, ErrContentBundleUnavailable
	}
	referencedProfiles := contentBundleReferencedCombatProfiles(bundle)
	rollbackProfiles, err := registerContentBundleCombatProfiles(bundle.CombatProfiles, referencedProfiles)
	if err != nil {
		return contentbundle.Bundle{}, err
	}
	normalized, err := contentbundle.Canonicalize(bundle)
	if err != nil {
		rollbackProfiles()
		return contentbundle.Bundle{}, err
	}
	previousBundle, err := r.ExportContentBundle()
	if err != nil {
		rollbackProfiles()
		return contentbundle.Bundle{}, err
	}
	if reflect.DeepEqual(previousBundle, normalized) {
		r.sharedWorld.replaceTargetSwitchRefs(contentbundle.TargetSwitchSpawnRefs(bundle))
		r.replaceWeightedDropEntries(contentbundle.WeightedDropEntriesBySpawnGroupRef(bundle))
		r.replaceSyncRespawnPrefixes(contentbundle.SyncRespawnPackPrefixes(bundle))
		r.replaceSharedHPPrefixes(contentbundle.SharedHPPackPrefixes(bundle))
		r.replaceRegenRespawnDelayMs(contentbundle.RegenRespawnDelayMsBySpawnGroupRef(bundle))
		r.replaceRegenFacingAngle(contentbundle.RegenFacingAngleBySpawnGroupRef(bundle))
		r.pruneSpawnGroupReturnStepSchedules()
		r.pruneSpawnGroupChaseStepSchedules()
		r.pruneSpawnGroupHomewardStepSchedules()
		return normalized, nil
	}
	previousActors := r.StaticActors()
	previousWeightedDropEntries := r.weightedDropEntriesSnapshot()
	previousTargetSwitchRefs := r.sharedWorld.targetSwitchRefsSnapshot()
	previousSyncRespawnPrefixes := r.syncRespawnPrefixesSnapshot()
	previousSharedHPPrefixes := r.sharedHPPrefixesSnapshot()
	previousRegenRespawnDelayMs := r.regenRespawnDelayMsSnapshot()
	previousRegenFacingAngle := r.regenFacingAngleSnapshot()
	previousSpawnReturnStepDueAt := r.spawnGroupReturnStepDueAtSnapshot()
	previousSpawnChaseStepDueAt := r.spawnGroupChaseStepDueAtSnapshot()
	previousSpawnHomewardStepDueAt := r.spawnGroupHomewardStepDueAtSnapshot()
	previousSpawnRoamStepDueAt := r.spawnGroupRoamStepSnapshot()
	var previousCombatState staticActorCombatStateSnapshot
	if r.sharedWorld != nil {
		r.sharedWorld.mu.Lock()
		previousCombatState = r.sharedWorld.captureStaticActorCombatStateLocked()
		r.sharedWorld.mu.Unlock()
	}
	if err := r.replaceItemTemplates(itemcatalog.Snapshot{Templates: normalized.ItemTemplates}); err != nil {
		rollbackProfiles()
		return contentbundle.Bundle{}, err
	}
	if err := r.replaceCubeRecipes(cubestore.Snapshot{NPCs: normalized.CubeRecipes}); err != nil {
		_ = r.replaceItemTemplates(itemcatalog.Snapshot{Templates: previousBundle.ItemTemplates})
		rollbackProfiles()
		return contentbundle.Bundle{}, err
	}
	if err := r.replaceInteractionDefinitions(interactionstore.Snapshot{Definitions: normalized.InteractionDefinitions}); err != nil {
		_ = r.replaceItemTemplates(itemcatalog.Snapshot{Templates: previousBundle.ItemTemplates})
		_ = r.replaceCubeRecipes(cubestore.Snapshot{NPCs: previousBundle.CubeRecipes})
		rollbackProfiles()
		return contentbundle.Bundle{}, err
	}
	r.replaceQuestFlagGraphs(normalized.QuestFlagGraphs)
	if r.sharedWorld != nil {
		r.sharedWorld.suppressStaticActorFanout = true
	}
	replaceErr := r.replaceStaticActorsFromBundle(normalized)
	if r.sharedWorld != nil {
		r.sharedWorld.suppressStaticActorFanout = false
	}
	if replaceErr == nil && r.sharedWorld != nil {
		r.sharedWorld.remapSpawnGroupCombatState(previousActors, previousCombatState)
		replaceErr = r.rematerializeLiveSpawnPositions(previousActors)
	}
	if replaceErr == nil {
		replaceErr = r.replaceQuestStateFromBundle(queststate.Snapshot{Flags: normalized.QuestState})
	}
	if replaceErr != nil {
		if r.sharedWorld != nil {
			r.sharedWorld.suppressStaticActorFanout = true
			r.sharedWorld.clearStaticActorsForContentImportRollback()
		}
		rollbackErr := r.replaceItemTemplates(itemcatalog.Snapshot{Templates: previousBundle.ItemTemplates})
		rollbackErr = errors.Join(rollbackErr, r.replaceCubeRecipes(cubestore.Snapshot{NPCs: previousBundle.CubeRecipes}))
		rollbackErr = errors.Join(rollbackErr, r.replaceInteractionDefinitions(interactionstore.Snapshot{Definitions: previousBundle.InteractionDefinitions}))
		r.replaceQuestFlagGraphs(previousBundle.QuestFlagGraphs)
		r.replaceWeightedDropEntries(previousWeightedDropEntries)
		r.sharedWorld.replaceTargetSwitchRefs(previousTargetSwitchRefs)
		r.replaceSyncRespawnPrefixes(previousSyncRespawnPrefixes)
		r.replaceSharedHPPrefixes(previousSharedHPPrefixes)
		r.replaceRegenRespawnDelayMs(previousRegenRespawnDelayMs)
		r.replaceRegenFacingAngle(previousRegenFacingAngle)
		rollbackErr = errors.Join(rollbackErr, r.replaceQuestStateFromBundle(queststate.Snapshot{Flags: previousBundle.QuestState}))
		if r.sharedWorld != nil {
			for _, actor := range previousActors {
				_, ok := r.sharedWorld.registerStaticActorWithSpawnHomeAndKillQuestCredit(actor.EntityID, actor.Name, actor.MapIndex, actor.X, actor.Y, actor.RaceNum, actor.InteractionKind, actor.InteractionRef, actor.CombatProfile, actor.SpawnGroupRef, actor.SpawnHome, worldruntime.StaticActorDeathReward{Experience: actor.RewardExperience, Gold: actor.RewardGold, DropVnums: append([]uint32(nil), actor.RewardDropVnums...)}, staticActorKillQuestCredit{QuestRef: actor.RewardQuestRef, QuestFlag: actor.RewardQuestFlag, QuestFrom: actor.RewardQuestFrom, QuestTo: actor.RewardQuestTo, Text: actor.RewardQuestText, RequireQuestRef: actor.RequireQuestRef, RequireQuestFlag: actor.RequireQuestFlag, RequireQuestFrom: actor.RequireQuestFrom})
				if !ok {
					rollbackErr = errors.Join(rollbackErr, ErrContentBundleUnavailable)
				}
			}
			r.sharedWorld.mu.Lock()
			r.sharedWorld.restoreStaticActorCombatStateLocked(previousCombatState)
			r.sharedWorld.mu.Unlock()
			r.sharedWorld.suppressStaticActorFanout = false
		}
		if !r.persistStaticActorSnapshot(previousActors) {
			rollbackErr = errors.Join(rollbackErr, ErrContentBundleUnavailable)
		}
		r.restoreSpawnGroupReturnStepDueAtSnapshot(previousSpawnReturnStepDueAt)
		r.restoreSpawnGroupChaseStepDueAtSnapshot(previousSpawnChaseStepDueAt)
		r.restoreSpawnGroupHomewardStepDueAtSnapshot(previousSpawnHomewardStepDueAt)
		r.restoreSpawnGroupRoamStepSnapshot(previousSpawnRoamStepDueAt)
		if r.sharedWorld != nil {
			r.sharedWorld.discardStaticActorImportFanout()
		}
		rollbackProfiles()
		if rollbackErr != nil {
			return contentbundle.Bundle{}, errors.Join(replaceErr, rollbackErr)
		}
		return contentbundle.Bundle{}, replaceErr
	}
	r.pruneSpawnGroupReturnStepSchedules()
	r.pruneSpawnGroupChaseStepSchedules()
	r.pruneSpawnGroupHomewardStepSchedules()
	for _, actor := range previousActors {
		r.clearSpawnGroupRoamStep(actor.EntityID)
	}
	for _, actor := range r.StaticActors() {
		r.clearSpawnGroupRoamStep(actor.EntityID)
		r.syncSpawnGroupRoamStepScheduleForEntity(actor.EntityID)
	}
	r.replaceWeightedDropEntries(contentbundle.WeightedDropEntriesBySpawnGroupRef(bundle))
	r.sharedWorld.replaceTargetSwitchRefs(contentbundle.TargetSwitchSpawnRefs(bundle))
	r.replaceSyncRespawnPrefixes(contentbundle.SyncRespawnPackPrefixes(bundle))
	r.replaceSharedHPPrefixes(contentbundle.SharedHPPackPrefixes(bundle))
	r.replaceRegenRespawnDelayMs(contentbundle.RegenRespawnDelayMsBySpawnGroupRef(bundle))
	r.replaceRegenFacingAngle(contentbundle.RegenFacingAngleBySpawnGroupRef(bundle))
	if r.sharedWorld != nil {
		r.sharedWorld.flushStaticActorImportFanout()
	}
	if !r.persistStaticActorSnapshot(r.StaticActors()) {
		return contentbundle.Bundle{}, ErrContentBundleUnavailable
	}
	return normalized, nil
}

func contentBundleCombatProfileSnapshotMatchesDefaults(snapshot worldruntime.StaticActorCombatProfileSnapshot, defaults worldruntime.StaticActorCombatProfileDefaults) bool {
	normalized, ok := contentBundleCombatProfileSnapshotDefaults(snapshot)
	return ok &&
		normalized.MaxHP == defaults.MaxHP &&
		normalized.DamagePerNormalAttack == defaults.DamagePerNormalAttack &&
		normalized.AttackValue == defaults.AttackValue &&
		normalized.DefenseValue == defaults.DefenseValue &&
		normalized.Level == defaults.Level &&
		normalized.Rank == defaults.Rank &&
		normalized.RespawnDelay == defaults.RespawnDelay &&
		normalized.AggroRadius == defaults.AggroRadius &&
		normalized.LeashRadius == defaults.LeashRadius &&
		normalized.ChaseDelay == defaults.ChaseDelay &&
		normalized.ReturnDelay == defaults.ReturnDelay &&
		normalized.HomewardDelay == defaults.HomewardDelay &&
		normalized.RoamDelay == defaults.RoamDelay &&
		normalized.MaxStep == defaults.MaxStep &&
		normalized.ReactionDelay == defaults.ReactionDelay &&
		normalized.RetaliationPointDelta == defaults.RetaliationPointDelta &&
		reflect.DeepEqual(normalized.DeathReward.Clone(), defaults.DeathReward.Clone())
}

func contentBundleCombatProfileSnapshotDefaults(snapshot worldruntime.StaticActorCombatProfileSnapshot) (worldruntime.StaticActorCombatProfileDefaults, bool) {
	respawnDelay, ok := worldruntime.StaticActorCombatProfileRespawnDelay(snapshot.RespawnDelayMs)
	if strings.TrimSpace(snapshot.Profile) == "" || snapshot.MaxHP == 0 || snapshot.AttackValue == 0 || !ok {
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
		DeathReward:           snapshot.DeathReward.Clone(),
	}
	if defaults.DamagePerNormalAttack == 0 {
		defaults.DamagePerNormalAttack = contentBundleCombatProfileSnapshotFormulaDamage(snapshot)
	}
	if defaults.Level == 0 {
		defaults.Level = worldruntime.TrainingDummyBootstrapLevel
	}
	if defaults.RetaliationPointDelta == 0 {
		defaults.RetaliationPointDelta = worldruntime.PracticeMobBootstrapRetaliationPointDelta
	}
	return defaults, true
}

func contentBundleCombatProfileSnapshotFormulaDamage(snapshot worldruntime.StaticActorCombatProfileSnapshot) uint8 {
	if snapshot.AttackValue <= snapshot.DefenseValue {
		return 1
	}
	damage := snapshot.AttackValue - snapshot.DefenseValue
	if damage == 0 {
		return 1
	}
	if damage > uint16(snapshot.MaxHP) {
		return snapshot.MaxHP
	}
	return uint8(damage)
}

func contentBundleReferencedCombatProfiles(bundle contentbundle.Bundle) map[string]struct{} {
	referenced := make(map[string]struct{}, len(bundle.StaticActors)+len(bundle.SpawnGroups)+len(bundle.RegenSpawns))
	for _, actor := range bundle.StaticActors {
		profile := strings.TrimSpace(actor.CombatProfile)
		if profile != "" {
			referenced[profile] = struct{}{}
		}
	}
	for _, spawnGroup := range bundle.SpawnGroups {
		profile := strings.TrimSpace(spawnGroup.CombatProfile)
		if profile != "" {
			referenced[profile] = struct{}{}
		}
	}
	for _, regenSpawn := range bundle.RegenSpawns {
		profile := strings.TrimSpace(regenSpawn.CombatProfile)
		if profile != "" {
			referenced[profile] = struct{}{}
		}
	}
	return referenced
}

func registerContentBundleCombatProfiles(profiles []worldruntime.StaticActorCombatProfileSnapshot, referencedProfiles map[string]struct{}) (func(), error) {
	registered := make([]string, 0, len(profiles))
	seen := make(map[string]struct{}, len(profiles))
	rollback := func() {
		for i := len(registered) - 1; i >= 0; i-- {
			worldruntime.UnregisterStaticActorCombatProfile(registered[i])
		}
	}
	for _, snapshot := range profiles {
		profile := snapshot.Profile
		if !worldruntime.ValidStaticActorCombatProfileName(profile) || profile == worldruntime.StaticActorCombatProfilePracticeMob || profile == worldruntime.StaticActorCombatProfileTrainingDummy {
			rollback()
			return nil, contentbundle.ErrInvalidBundle
		}
		if _, referenced := referencedProfiles[profile]; !referenced {
			rollback()
			return nil, contentbundle.ErrInvalidBundle
		}
		if _, exists := seen[profile]; exists {
			rollback()
			return nil, contentbundle.ErrInvalidBundle
		}
		seen[profile] = struct{}{}
		if worldruntime.ValidStaticActorCombatProfile(profile) {
			existing, ok := worldruntime.BootstrapStaticActorCombatProfileDefaults(profile)
			if !ok || !contentBundleCombatProfileSnapshotMatchesDefaults(snapshot, existing) {
				rollback()
				return nil, contentbundle.ErrInvalidBundle
			}
			continue
		}
		respawnDelay, ok := worldruntime.StaticActorCombatProfileRespawnDelay(snapshot.RespawnDelayMs)
		if snapshot.MaxHP == 0 || snapshot.AttackValue == 0 || !ok {
			rollback()
			return nil, contentbundle.ErrInvalidBundle
		}
		if snapshot.RetaliationPointDelta > 0 {
			rollback()
			return nil, contentbundle.ErrInvalidBundle
		}
		if !worldruntime.ValidStaticActorCombatProfileAggroRadius(snapshot.AggroRadius, snapshot.LeashRadius) {
			rollback()
			return nil, contentbundle.ErrInvalidBundle
		}
		if !worldruntime.ValidStaticActorCombatProfileLeashRadius(snapshot.LeashRadius, snapshot.AggroRadius) {
			rollback()
			return nil, contentbundle.ErrInvalidBundle
		}
		chaseDelay, ok := worldruntime.StaticActorCombatProfileChaseDelay(snapshot.ChaseDelayMs)
		if !ok {
			rollback()
			return nil, contentbundle.ErrInvalidBundle
		}
		returnDelay, ok := worldruntime.StaticActorCombatProfileReturnDelay(snapshot.ReturnDelayMs)
		if !ok {
			rollback()
			return nil, contentbundle.ErrInvalidBundle
		}
		homewardDelay, ok := worldruntime.StaticActorCombatProfileHomewardDelay(snapshot.HomewardDelayMs)
		if !ok {
			rollback()
			return nil, contentbundle.ErrInvalidBundle
		}
		roamDelay, ok := worldruntime.StaticActorCombatProfileRoamDelay(snapshot.RoamDelayMs)
		if !ok {
			rollback()
			return nil, contentbundle.ErrInvalidBundle
		}
		if !worldruntime.ValidStaticActorCombatProfileMaxStep(snapshot.MaxStep) {
			rollback()
			return nil, contentbundle.ErrInvalidBundle
		}
		reactionDelay, ok := worldruntime.StaticActorCombatProfileReactionDelay(snapshot.ReactionDelayMs)
		if !ok {
			rollback()
			return nil, contentbundle.ErrInvalidBundle
		}
		defaults := worldruntime.StaticActorCombatProfileDefaultsFromSnapshot(snapshot)
		defaults.RespawnDelay = respawnDelay
		defaults.ChaseDelay = chaseDelay
		defaults.ReturnDelay = returnDelay
		defaults.HomewardDelay = homewardDelay
		defaults.RoamDelay = roamDelay
		defaults.ReactionDelay = reactionDelay
		if !worldruntime.RegisterStaticActorCombatProfile(profile, defaults) {
			rollback()
			return nil, contentbundle.ErrInvalidBundle
		}
		registered = append(registered, profile)
	}
	return rollback, nil
}

func registerStaticStoreCombatProfiles(profiles []worldruntime.StaticActorCombatProfileSnapshot, actors []staticstore.StaticActor) (func(), error) {
	referencedProfiles := make(map[string]struct{}, len(actors))
	for _, actor := range actors {
		profile := strings.TrimSpace(actor.CombatProfile)
		if profile != "" {
			referencedProfiles[profile] = struct{}{}
		}
	}
	return registerContentBundleCombatProfiles(profiles, referencedProfiles)
}

func (r *gameRuntime) CreateInteractionDefinition(definition InteractionDefinition) (InteractionDefinition, error) {
	if r == nil || r.interactionStore == nil {
		return InteractionDefinition{}, ErrInteractionDefinitionsUnavailable
	}
	definition = interactionstore.NormalizeDefinition(definition)
	if err := r.validateInteractionDefinition(definition); err != nil {
		return InteractionDefinition{}, err
	}
	key := interactionDefinitionKey(definition.Kind, definition.Ref)

	r.interactionDefinitionMu.Lock()
	defer r.interactionDefinitionMu.Unlock()
	if _, ok := r.interactionDefinitions[key]; ok {
		return InteractionDefinition{}, ErrInteractionDefinitionExists
	}
	snapshot := buildInteractionDefinitionSnapshot(r.interactionDefinitions)
	snapshot.Definitions = append(snapshot.Definitions, definition)
	if err := r.interactionStore.Save(snapshot); err != nil {
		return InteractionDefinition{}, err
	}
	if r.interactionDefinitions == nil {
		r.interactionDefinitions = make(map[string]interactionstore.Definition)
	}
	r.interactionDefinitions[key] = definition
	return interactionstore.NormalizeDefinition(definition), nil
}

func (r *gameRuntime) UpsertInteractionDefinition(definition InteractionDefinition) (InteractionDefinition, error) {
	if r == nil || r.interactionStore == nil {
		return InteractionDefinition{}, ErrInteractionDefinitionsUnavailable
	}
	definition = interactionstore.NormalizeDefinition(definition)
	if err := r.validateInteractionDefinition(definition); err != nil {
		return InteractionDefinition{}, err
	}
	key := interactionDefinitionKey(definition.Kind, definition.Ref)

	r.interactionDefinitionMu.Lock()
	defer r.interactionDefinitionMu.Unlock()
	next := make(map[string]interactionstore.Definition, len(r.interactionDefinitions)+1)
	for existingKey, existingDefinition := range r.interactionDefinitions {
		next[existingKey] = existingDefinition
	}
	next[key] = definition
	if err := r.interactionStore.Save(buildInteractionDefinitionSnapshot(next)); err != nil {
		return InteractionDefinition{}, err
	}
	r.interactionDefinitions = next
	return interactionstore.NormalizeDefinition(definition), nil
}

func (r *gameRuntime) RemoveInteractionDefinition(kind string, ref string) (InteractionDefinition, error) {
	if r == nil || r.interactionStore == nil {
		return InteractionDefinition{}, ErrInteractionDefinitionsUnavailable
	}
	kind = strings.TrimSpace(kind)
	ref = strings.TrimSpace(ref)
	if kind == "" || ref == "" {
		return InteractionDefinition{}, interactionstore.ErrInvalidSnapshot
	}

	r.staticActorMu.Lock()
	defer r.staticActorMu.Unlock()
	r.interactionDefinitionMu.Lock()
	defer r.interactionDefinitionMu.Unlock()

	key := interactionDefinitionKey(kind, ref)
	definition, ok := r.interactionDefinitions[key]
	if !ok {
		return InteractionDefinition{}, ErrInteractionDefinitionNotFound
	}
	if interactionDefinitionReferencedByStaticActor(r.sharedWorld.StaticActors(), kind, ref) {
		return InteractionDefinition{}, ErrInteractionDefinitionReferenced
	}
	next := make(map[string]interactionstore.Definition, len(r.interactionDefinitions)-1)
	for existingKey, existingDefinition := range r.interactionDefinitions {
		if existingKey == key {
			continue
		}
		next[existingKey] = existingDefinition
	}
	if err := r.interactionStore.Save(buildInteractionDefinitionSnapshot(next)); err != nil {
		return InteractionDefinition{}, err
	}
	if len(next) == 0 {
		r.interactionDefinitions = nil
	} else {
		r.interactionDefinitions = next
	}
	return definition, nil
}

func buildInteractionDefinitionSnapshot(definitions map[string]interactionstore.Definition) interactionstore.Snapshot {
	return interactionstore.Snapshot{Definitions: sortedInteractionDefinitions(definitions)}
}

func (r *gameRuntime) replaceInteractionDefinitions(snapshot interactionstore.Snapshot) error {
	if r == nil || r.interactionStore == nil {
		return ErrInteractionDefinitionsUnavailable
	}
	if err := r.validateInteractionDefinitions(snapshot); err != nil {
		return err
	}
	if err := r.interactionStore.Save(snapshot); err != nil {
		return err
	}
	definitions := buildInteractionDefinitionIndex(snapshot)
	r.interactionDefinitionMu.Lock()
	r.interactionDefinitions = definitions
	r.interactionDefinitionMu.Unlock()
	return nil
}

func (r *gameRuntime) replaceStaticActorsFromBundle(bundle contentbundle.Bundle) error {
	if r == nil {
		return ErrContentBundleUnavailable
	}
	for _, actor := range r.StaticActors() {
		if _, ok := r.RemoveStaticActor(actor.EntityID); !ok {
			return ErrContentBundleUnavailable
		}
	}
	for _, actor := range bundle.StaticActors {
		if _, ok := r.RegisterStaticActorWithInteractionAndCombatProfile(actor.Name, actor.MapIndex, actor.X, actor.Y, actor.RaceNum, actor.InteractionKind, actor.InteractionRef, actor.CombatProfile); !ok {
			return ErrContentBundleUnavailable
		}
	}
	for _, spawnGroup := range bundle.SpawnGroups {
		deathReward := worldruntime.StaticActorDeathReward{Experience: spawnGroup.RewardExperience, Gold: spawnGroup.RewardGold, DropVnums: append([]uint32(nil), spawnGroup.RewardDropVnums...)}
		killQuestCredit := staticActorKillQuestCredit{QuestRef: spawnGroup.RewardQuestRef, QuestFlag: spawnGroup.RewardQuestFlag, QuestFrom: spawnGroup.RewardQuestFrom, QuestTo: spawnGroup.RewardQuestTo, Text: spawnGroup.RewardQuestText, RequireQuestRef: spawnGroup.RequireQuestRef, RequireQuestFlag: spawnGroup.RequireQuestFlag, RequireQuestFrom: spawnGroup.RequireQuestFrom}
		spawnHome := worldruntime.PositionSnapshot{MapIndex: spawnGroup.MapIndex, X: spawnGroup.X, Y: spawnGroup.Y}
		if _, ok := r.registerStaticActorWithInteractionCombatProfileSpawnGroupRefHomeRewardAndKillQuestCredit(spawnGroup.Name, spawnGroup.MapIndex, spawnGroup.X, spawnGroup.Y, spawnGroup.RaceNum, "", "", spawnGroup.CombatProfile, spawnGroup.Ref, &spawnHome, deathReward, killQuestCredit); !ok {
			return ErrContentBundleUnavailable
		}
	}
	return nil
}

func (r *gameRuntime) rematerializeLiveSpawnPositions(previousActors []StaticActorSnapshot) error {
	if r == nil || len(previousActors) == 0 {
		return nil
	}
	for _, previous := range previousActors {
		ref := strings.TrimSpace(previous.SpawnGroupRef)
		if ref == "" || previous.MapIndex == 0 {
			continue
		}
		if previous.SpawnHome != nil && previous.SpawnHome.MapIndex == previous.MapIndex && previous.SpawnHome.X == previous.X && previous.SpawnHome.Y == previous.Y {
			continue
		}
		registered, ok := r.SpawnGroupByRef(ref)
		if !ok {
			continue
		}
		if registered.MapIndex == previous.MapIndex && registered.X == previous.X && registered.Y == previous.Y {
			continue
		}
		if _, ok := r.UpdateStaticActor(registered.EntityID, registered.Name, previous.MapIndex, previous.X, previous.Y, registered.RaceNum); !ok {
			return ErrContentBundleUnavailable
		}
	}
	return nil
}

func sortedInteractionDefinitions(definitions map[string]interactionstore.Definition) []InteractionDefinition {
	if len(definitions) == 0 {
		return nil
	}
	ordered := make([]InteractionDefinition, 0, len(definitions))
	for _, definition := range definitions {
		ordered = append(ordered, interactionstore.NormalizeDefinition(definition))
	}
	sort.Slice(ordered, func(i int, j int) bool {
		if ordered[i].Kind == ordered[j].Kind {
			return ordered[i].Ref < ordered[j].Ref
		}
		return ordered[i].Kind < ordered[j].Kind
	})
	return ordered
}

func interactionDefinitionReferencedByStaticActor(actors []StaticActorSnapshot, kind string, ref string) bool {
	for _, actor := range actors {
		if actor.InteractionKind == kind && actor.InteractionRef == ref {
			return true
		}
	}
	return false
}

func (r *gameRuntime) resolveStaticActorInteraction(subjectID uint64, targetVID uint32) staticActorInteractionResolution {
	resolution := staticActorInteractionResolution{TargetVID: targetVID}
	if r == nil || r.sharedWorld == nil {
		resolution.Failure = StaticActorInteractionFailureSubjectNotFound
		resolution.Delivery = staticActorInteractionFailureDelivery(resolution.Failure)
		return resolution
	}
	attempt := r.sharedWorld.AttemptStaticActorInteraction(subjectID, targetVID)
	resolution.Actor = attempt.Actor
	if !attempt.Accepted {
		resolution.Failure = attempt.Failure
		resolution.Delivery = staticActorInteractionFailureDelivery(resolution.Failure)
		return resolution
	}
	definition, ok := r.ResolveInteractionDefinition(attempt.Actor.InteractionKind, attempt.Actor.InteractionRef)
	if !ok {
		resolution.Failure = staticActorInteractionFailureDefinitionNotFound
		resolution.Delivery = staticActorInteractionFailureDelivery(resolution.Failure)
		return resolution
	}
	resolution.Definition = definition
	characterName := ""
	if subject, ok := r.sharedWorld.playerCharacter(subjectID); ok {
		characterName = subject.Name
	}
	if definition.Kind == interactionstore.KindWarp {
		if !interactionstore.ValidDefinition(definition) {
			resolution.Failure = staticActorInteractionFailureWarpDestinationInvalid
			resolution.Delivery = staticActorInteractionFailureDelivery(resolution.Failure)
			return resolution
		}
		if ok, err := r.serviceQuestGateSatisfied(characterName, definition); err != nil {
			resolution.Failure = staticActorInteractionFailureUnsupportedKind
			resolution.Delivery = staticActorInteractionFailureDelivery(resolution.Failure)
			return resolution
		} else if !ok {
			resolution.Failure = staticActorInteractionFailureQuestCurrentValueMismatch
			resolution.Delivery = staticActorInteractionFailureDelivery(resolution.Failure)
			return resolution
		}
		resolution.Accepted = true
		message := strings.TrimSpace(definition.Text)
		if message != "" {
			delivery := chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: message}
			resolution.Delivery = &delivery
		}
		return resolution
	}
	if definition.Kind == interactionstore.KindQuestFlag {
		if !interactionstore.ValidDefinition(definition) {
			resolution.Failure = staticActorInteractionFailureUnsupportedKind
			resolution.Delivery = staticActorInteractionFailureDelivery(resolution.Failure)
			return resolution
		}
		if ok, err := r.questFlagGraphRequireGateSatisfied(characterName, definition); err != nil {
			resolution.Failure = staticActorInteractionFailureUnsupportedKind
			resolution.Delivery = staticActorInteractionFailureDelivery(resolution.Failure)
			return resolution
		} else if !ok {
			resolution.Failure = staticActorInteractionFailureQuestCurrentValueMismatch
			resolution.Delivery = staticActorInteractionFailureDelivery(resolution.Failure)
			return resolution
		}
		resolution.Accepted = true
		delivery := chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: definition.Text}
		resolution.Delivery = &delivery
		return resolution
	}
	if definition.Kind == interactionstore.KindShopPreview {
		if !interactionstore.ValidDefinition(definition) {
			resolution.Failure = staticActorInteractionFailureUnsupportedKind
			resolution.Delivery = staticActorInteractionFailureDelivery(resolution.Failure)
			return resolution
		}
		if ok, err := r.serviceQuestGateSatisfied(characterName, definition); err != nil {
			resolution.Failure = staticActorInteractionFailureUnsupportedKind
			resolution.Delivery = staticActorInteractionFailureDelivery(resolution.Failure)
			return resolution
		} else if !ok {
			resolution.Failure = staticActorInteractionFailureQuestCurrentValueMismatch
			resolution.Delivery = staticActorInteractionFailureDelivery(resolution.Failure)
			return resolution
		}
	}
	if definition.Kind == interactionstore.KindOpenSafebox || definition.Kind == interactionstore.KindOpenMall {
		if !interactionstore.ValidDefinition(definition) {
			resolution.Failure = staticActorInteractionFailureUnsupportedKind
			resolution.Delivery = staticActorInteractionFailureDelivery(resolution.Failure)
			return resolution
		}
		if ok, err := r.serviceQuestGateSatisfied(characterName, definition); err != nil {
			resolution.Failure = staticActorInteractionFailureUnsupportedKind
			resolution.Delivery = staticActorInteractionFailureDelivery(resolution.Failure)
			return resolution
		} else if !ok {
			resolution.Failure = staticActorInteractionFailureQuestCurrentValueMismatch
			resolution.Delivery = staticActorInteractionFailureDelivery(resolution.Failure)
			return resolution
		}
		resolution.Accepted = true
		message := strings.TrimSpace(definition.Text)
		if message != "" {
			delivery := chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: message}
			resolution.Delivery = &delivery
		}
		return resolution
	}
	if definition.Kind == interactionstore.KindOpenCube {
		if !interactionstore.ValidDefinition(definition) {
			resolution.Failure = staticActorInteractionFailureUnsupportedKind
			resolution.Delivery = staticActorInteractionFailureDelivery(resolution.Failure)
			return resolution
		}
		if ok, err := r.serviceQuestGateSatisfied(characterName, definition); err != nil {
			resolution.Failure = staticActorInteractionFailureUnsupportedKind
			resolution.Delivery = staticActorInteractionFailureDelivery(resolution.Failure)
			return resolution
		} else if !ok {
			resolution.Failure = staticActorInteractionFailureQuestCurrentValueMismatch
			resolution.Delivery = staticActorInteractionFailureDelivery(resolution.Failure)
			return resolution
		}
		resolution.Accepted = true
		message := strings.TrimSpace(definition.Text)
		if message != "" {
			delivery := chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: message}
			resolution.Delivery = &delivery
		}
		return resolution
	}
	if definition.Kind == interactionstore.KindInfo || definition.Kind == interactionstore.KindTalk {
		if !interactionstore.ValidDefinition(definition) {
			resolution.Failure = staticActorInteractionFailureUnsupportedKind
			resolution.Delivery = staticActorInteractionFailureDelivery(resolution.Failure)
			return resolution
		}
		if ok, err := r.serviceQuestGateSatisfied(characterName, definition); err != nil {
			resolution.Failure = staticActorInteractionFailureUnsupportedKind
			resolution.Delivery = staticActorInteractionFailureDelivery(resolution.Failure)
			return resolution
		} else if !ok {
			resolution.Failure = staticActorInteractionFailureQuestCurrentValueMismatch
			resolution.Delivery = staticActorInteractionFailureDelivery(resolution.Failure)
			return resolution
		}
	}
	preview, ok := r.interactionDefinitionPreview(attempt.Actor.Name, definition)
	if !ok {
		resolution.Failure = staticActorInteractionFailureUnsupportedKind
		resolution.Delivery = staticActorInteractionFailureDelivery(resolution.Failure)
		return resolution
	}
	delivery := chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: preview}
	resolution.Accepted = true
	resolution.Delivery = &delivery
	return resolution
}

func (r *gameRuntime) serviceQuestGateSatisfied(characterName string, definition InteractionDefinition) (bool, error) {
	if !interactionstore.HasServiceQuestGate(definition) {
		return true, nil
	}
	characterName = strings.TrimSpace(characterName)
	if characterName == "" {
		return false, fmt.Errorf("service quest gate requires a selected character")
	}
	flag, ok, err := r.QuestStateFlag(characterName, definition.QuestRef, definition.QuestFlag)
	if err != nil {
		return false, err
	}
	current := uint32(0)
	if ok {
		current = flag.Value
	}
	return current == definition.QuestFrom, nil
}

func (r *gameRuntime) questFlagGraphRequireGateSatisfied(characterName string, definition InteractionDefinition) (bool, error) {
	questRef, questFlag, questFrom, gated := r.questFlagGraphRequireGate(definition.Kind, definition.Ref)
	if !gated {
		return true, nil
	}
	characterName = strings.TrimSpace(characterName)
	if characterName == "" || questRef == "" || questFlag == "" {
		return false, nil
	}
	flag, ok, err := r.QuestStateFlag(characterName, questRef, questFlag)
	if err != nil {
		return false, err
	}
	current := uint32(0)
	if ok {
		current = flag.Value
	}
	return current == questFrom, nil
}

func (r *gameRuntime) questFlagGraphRequireGate(kind string, ref string) (string, string, uint32, bool) {
	if r == nil {
		return "", "", 0, false
	}
	r.interactionDefinitionMu.RLock()
	defer r.interactionDefinitionMu.RUnlock()
	return contentbundle.QuestFlagGraphRequireGate(r.questFlagGraphs, sortedInteractionDefinitions(r.interactionDefinitions), kind, ref)
}

func (r *gameRuntime) questFlagGraphsSnapshot() []contentbundle.QuestFlagGraph {
	if r == nil {
		return nil
	}
	r.interactionDefinitionMu.RLock()
	defer r.interactionDefinitionMu.RUnlock()
	if len(r.questFlagGraphs) == 0 {
		return nil
	}
	cloned := make([]contentbundle.QuestFlagGraph, len(r.questFlagGraphs))
	copy(cloned, r.questFlagGraphs)
	for i := range cloned {
		cloned[i].Steps = append([]contentbundle.QuestFlagGraphStep(nil), r.questFlagGraphs[i].Steps...)
	}
	return cloned
}

func (r *gameRuntime) replaceQuestFlagGraphs(graphs []contentbundle.QuestFlagGraph) {
	if r == nil {
		return
	}
	cloned := make([]contentbundle.QuestFlagGraph, len(graphs))
	copy(cloned, graphs)
	for i := range cloned {
		cloned[i].Steps = append([]contentbundle.QuestFlagGraphStep(nil), graphs[i].Steps...)
	}
	r.interactionDefinitionMu.Lock()
	if len(cloned) == 0 {
		r.questFlagGraphs = nil
	} else {
		r.questFlagGraphs = cloned
	}
	r.interactionDefinitionMu.Unlock()
}

func (r *gameRuntime) weightedDropEntriesSnapshot() map[string][]contentbundle.DropTableEntry {
	if r == nil {
		return nil
	}
	r.weightedDropMu.RLock()
	defer r.weightedDropMu.RUnlock()
	return cloneWeightedDropEntries(r.weightedDropEntries)
}

func (r *gameRuntime) replaceWeightedDropEntries(entries map[string][]contentbundle.DropTableEntry) {
	if r == nil {
		return
	}
	r.weightedDropMu.Lock()
	r.weightedDropEntries = cloneWeightedDropEntries(entries)
	r.weightedDropMu.Unlock()
}

func (r *gameRuntime) replaceSyncRespawnPrefixes(prefixes map[string]struct{}) {
	if r == nil || r.sharedWorld == nil {
		return
	}
	r.sharedWorld.replaceSyncRespawnPrefixes(prefixes)
}

func (r *gameRuntime) syncRespawnPrefixesSnapshot() map[string]struct{} {
	if r == nil || r.sharedWorld == nil {
		return nil
	}
	return r.sharedWorld.syncRespawnPrefixesSnapshot()
}

func (r *gameRuntime) replaceSharedHPPrefixes(prefixes map[string]struct{}) {
	if r == nil || r.sharedWorld == nil {
		return
	}
	r.sharedWorld.replaceSharedHPPrefixes(prefixes)
}

func (r *gameRuntime) sharedHPPrefixesSnapshot() map[string]struct{} {
	if r == nil || r.sharedWorld == nil {
		return nil
	}
	return r.sharedWorld.sharedHPPrefixesSnapshot()
}

func (r *gameRuntime) replaceRegenRespawnDelayMs(delays map[string]int64) {
	if r == nil || r.sharedWorld == nil {
		return
	}
	r.sharedWorld.replaceRegenRespawnDelayMs(delays)
}

func (r *gameRuntime) regenRespawnDelayMsSnapshot() map[string]int64 {
	if r == nil || r.sharedWorld == nil {
		return nil
	}
	return r.sharedWorld.regenRespawnDelayMsSnapshot()
}

func (r *gameRuntime) replaceRegenFacingAngle(angles map[string]float32) {
	if r == nil || r.sharedWorld == nil {
		return
	}
	r.sharedWorld.replaceRegenFacingAngle(angles)
}

func (r *gameRuntime) regenFacingAngleSnapshot() map[string]float32 {
	if r == nil || r.sharedWorld == nil {
		return nil
	}
	return r.sharedWorld.regenFacingAngleSnapshot()
}

func cloneWeightedDropEntries(entries map[string][]contentbundle.DropTableEntry) map[string][]contentbundle.DropTableEntry {
	if len(entries) == 0 {
		return nil
	}
	cloned := make(map[string][]contentbundle.DropTableEntry, len(entries))
	for ref, tableEntries := range entries {
		cloned[ref] = append([]contentbundle.DropTableEntry(nil), tableEntries...)
	}
	return cloned
}

func (r *gameRuntime) applyWeightedKillDrop(actor StaticActorSnapshot, reward worldruntime.StaticActorDeathReward) worldruntime.StaticActorDeathReward {
	if r == nil || actor.SpawnGroupRef == "" {
		return reward
	}
	r.weightedDropMu.RLock()
	entries, ok := r.weightedDropEntries[actor.SpawnGroupRef]
	cloned := append([]contentbundle.DropTableEntry(nil), entries...)
	r.weightedDropMu.RUnlock()
	if !ok || len(cloned) == 0 {
		return reward
	}
	picked, ok := contentbundle.PickWeightedDropVnum(cloned, weightedKillDropSeed(actor))
	if !ok {
		return reward
	}
	reward.DropVnums = []uint32{picked}
	return reward
}

func weightedKillDropSeed(actor StaticActorSnapshot) string {
	return fmt.Sprintf("%s:%d:%d:%d:%d", actor.SpawnGroupRef, actor.MapIndex, actor.X, actor.Y, actor.EntityID)
}

func (r *gameRuntime) killQuestRequireGateSatisfied(characterName string, credit staticActorKillQuestCredit) (bool, error) {
	if !credit.HasRequireGate() {
		return true, nil
	}
	characterName = strings.TrimSpace(characterName)
	if characterName == "" {
		return false, fmt.Errorf("kill quest require gate requires a selected character")
	}
	flag, ok, err := r.QuestStateFlag(characterName, credit.RequireQuestRef, credit.RequireQuestFlag)
	if err != nil {
		return false, err
	}
	current := uint32(0)
	if ok {
		current = flag.Value
	}
	return current == credit.RequireQuestFrom, nil
}

func (r *gameRuntime) resolveStaticActorCombatTarget(subjectID uint64, targetVID uint32) staticActorCombatTargetResolution {
	resolution := staticActorCombatTargetResolution{TargetVID: targetVID}
	if r == nil || r.sharedWorld == nil {
		resolution.Failure = StaticActorCombatTargetFailureSubjectNotFound
		return resolution
	}
	attempt := r.sharedWorld.AttemptStaticActorCombatTarget(subjectID, targetVID)
	resolution.Actor = attempt.Actor
	resolution.SnapshotVersion = attempt.SnapshotVersion
	if !attempt.Accepted {
		resolution.Failure = attempt.Failure
		return resolution
	}
	packet := combatproto.ServerTargetPacket{TargetVID: attempt.TargetVID, HPPercent: attempt.HPPercent}
	resolution.Accepted = true
	resolution.Packet = &packet
	return resolution
}

func (r *gameRuntime) resolveSelectedStaticActorNormalAttack(subjectID uint64, activeTargetVID uint32, activeTargetSnapshotVersion uint64, requestedTargetVID uint32) staticActorCombatAttackResolution {
	resolution := staticActorCombatAttackResolution{ActiveTargetVID: activeTargetVID, ActiveTargetSnapshotVersion: activeTargetSnapshotVersion, RequestedTargetVID: requestedTargetVID}
	if r == nil || r.sharedWorld == nil {
		resolution.Failure = StaticActorCombatAttackFailureSubjectNotFound
		return resolution
	}
	attempt := r.sharedWorld.AttemptSelectedStaticActorAttack(subjectID, activeTargetVID, activeTargetSnapshotVersion, requestedTargetVID)
	resolution.Actor = attempt.Actor
	if !attempt.Accepted {
		resolution.Failure = attempt.Failure
		return resolution
	}
	resolution.Accepted = true
	resolution.Damage = attempt.Damage
	if attempt.Died {
		resolution.ClearActiveTarget = true
		resolution.DeathReward = r.applyWeightedKillDrop(attempt.Actor, attempt.DeathReward)
		resolution.Frames = [][]byte{
			worldproto.EncodeDead(worldproto.DeadPacket{VID: activeTargetVID}),
			combatproto.EncodeServerClearTarget(),
		}
		if staticActorKillingHitDamageInfoRuntimeEmissionOwned(attempt.Actor) {
			resolution.Frames = append(resolution.Frames, combatproto.EncodeServerDamageInfo(combatproto.ServerDamageInfoPacket{
				VID:    activeTargetVID,
				Flag:   combatproto.ServerDamageInfoFlagNone,
				Damage: int32(attempt.Damage),
			}))
		}
		if attempt.Actor.SpawnGroupRef != "" {
			_ = r.persistSpawnGroupCombatState(attempt.Actor.EntityID)
		}
		return resolution
	}
	if attempt.Actor.SpawnGroupRef != "" {
		_ = r.persistSpawnGroupCombatState(attempt.Actor.EntityID)
	}
	packet := combatproto.ServerTargetPacket{TargetVID: activeTargetVID, HPPercent: attempt.HPPercent}
	resolution.Packet = &packet
	damageInfoFrame := combatproto.EncodeServerDamageInfo(combatproto.ServerDamageInfoPacket{
		VID:    activeTargetVID,
		Flag:   staticActorNonLethalDamageInfoFlag(attempt.Actor),
		Damage: int32(attempt.Damage),
	})
	if staticActorSpawnBackedSelfDamageInfoRuntimeEmissionOwned(attempt.Actor) {
		resolution.Frames = [][]byte{
			combatproto.EncodeServerTarget(packet),
		}
		resolution.SelfPostMutationFrames = [][]byte{damageInfoFrame}
		resolution.PeerPostMutationFrames = [][]byte{damageInfoFrame}
		return resolution
	}
	if staticActorDamageInfoRuntimeEmissionOwned(attempt.Actor) {
		resolution.Frames = [][]byte{
			combatproto.EncodeServerTarget(packet),
			damageInfoFrame,
		}
		r.sharedWorld.EnqueueStaticActorFramesToVisiblePeers(attempt.Actor.EntityID, subjectID, [][]byte{damageInfoFrame})
	}
	return resolution
}

func staticActorSpawnBackedSelfDamageInfoRuntimeEmissionOwned(actor StaticActorSnapshot) bool {
	if actor.SpawnGroupRef == "" {
		return false
	}
	_, ok := worldruntime.BootstrapStaticActorCombatProfileDefaults(actor.CombatProfile)
	return ok
}

func staticActorDamageInfoRuntimeEmissionOwned(actor StaticActorSnapshot) bool {
	if actor.SpawnGroupRef != "" {
		return false
	}
	_, ok := worldruntime.BootstrapStaticActorCombatProfileDefaults(actor.CombatProfile)
	return ok
}

func staticActorNonLethalDamageInfoFlag(actor StaticActorSnapshot) uint8 {
	if actor.SpawnGroupRef == "" && actor.CombatProfile == worldruntime.StaticActorCombatProfilePracticeMob {
		return combatproto.ServerDamageInfoFlagCritical | combatproto.ServerDamageInfoFlagNormal
	}
	return combatproto.ServerDamageInfoFlagNone
}

func staticActorKillingHitDamageInfoRuntimeEmissionOwned(actor StaticActorSnapshot) bool {
	return staticActorSpawnBackedSelfDamageInfoRuntimeEmissionOwned(actor) || staticActorDamageInfoRuntimeEmissionOwned(actor)
}

func maybeEnqueueAcceptedTargetCreateNew(pending *pendingServerFrames, resolution staticActorCombatTargetResolution) bool {
	if pending == nil || !resolution.Accepted || resolution.Packet == nil || resolution.Packet.TargetVID == 0 {
		return false
	}
	raw, err := combatproto.EncodeServerTargetCreateNew(combatproto.ServerTargetCreateNewPacket{
		ID:         int32(resolution.Packet.TargetVID),
		TargetName: resolution.Actor.Name,
		VID:        resolution.Packet.TargetVID,
		Type:       bootstrapTargetMarkerType,
	})
	if err != nil {
		return false
	}
	pending.Enqueue([][]byte{raw})
	return true
}

func isServerTargetCreateNewFrame(raw []byte) bool {
	if len(raw) < 4 {
		return false
	}
	return binary.LittleEndian.Uint16(raw[0:2]) == combatproto.HeaderServerTargetCreateNew
}

func (q *pendingServerFrames) takeMatching(match func([]byte) bool) [][]byte {
	if q == nil || match == nil {
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	taken := make([][]byte, 0)
	rest := make([][]byte, 0, len(q.frames))
	barrier := q.reentryBarrier
	for i, raw := range q.frames {
		if match(raw) {
			taken = append(taken, raw)
			if i < barrier {
				q.reentryBarrier--
			}
			continue
		}
		rest = append(rest, raw)
	}
	q.frames = rest
	return taken
}

func (f *queuedSessionFlow) drainPendingTargetCreateNew() [][]byte {
	if f == nil || f.pending == nil {
		return nil
	}
	return f.pending.takeMatching(isServerTargetCreateNewFrame)
}

func drainPendingTargetCreateNew(flow service.SessionFlow) [][]byte {
	switch typed := flow.(type) {
	case *queuedSessionFlow:
		return typed.drainPendingTargetCreateNew()
	default:
		type sessionFlowUnwrapper interface {
			unwrapSessionFlow() service.SessionFlow
		}
		if unwrapper, ok := flow.(sessionFlowUnwrapper); ok {
			return drainPendingTargetCreateNew(unwrapper.unwrapSessionFlow())
		}
		return nil
	}
}

func maybeEnqueueSittingStandaloneDummyStun(runtime *gameRuntime, subjectID uint64, pending *pendingServerFrames, activeCharacterPosition uint8, resolution staticActorCombatAttackResolution) {
	if pending == nil || resolution.ClearActiveTarget || resolution.ActiveTargetVID == 0 {
		return
	}
	if activeCharacterPosition != bootstrapCharacterPositionSittingGround {
		return
	}
	if !staticActorDamageInfoRuntimeEmissionOwned(resolution.Actor) {
		return
	}
	stunFrame := worldproto.EncodeStun(worldproto.StunPacket{VID: resolution.ActiveTargetVID})
	pending.Enqueue([][]byte{stunFrame})
	if runtime != nil && runtime.sharedWorld != nil && subjectID != 0 && resolution.Actor.EntityID != 0 {
		runtime.sharedWorld.EnqueueStaticActorFramesToVisiblePeers(resolution.Actor.EntityID, subjectID, [][]byte{stunFrame})
	}
}

func staticActorInteractionFailureDelivery(failure string) *chatproto.ChatDeliveryPacket {
	message, ok := staticActorInteractionFailureMessage(failure)
	if !ok {
		return nil
	}
	delivery := chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: message}
	return &delivery
}

func questFlagRewardRestrictedDelivery(template itemcatalog.Template) *chatproto.ChatDeliveryPacket {
	message := questFlagRewardRestrictedInfoMessage
	if text := strings.TrimSpace(template.BuyRejectText); text != "" {
		message = text
	}
	delivery := chatproto.ChatDeliveryPacket{Type: chatproto.ChatTypeInfo, VID: 0, Empire: 0, Message: message}
	return &delivery
}

func staticActorInteractionFailureMessage(failure string) (string, bool) {
	switch failure {
	case StaticActorInteractionFailureSubjectNotFound, StaticActorInteractionFailureSubjectDead:
		return "Interaction unavailable right now.", true
	case StaticActorInteractionFailureTargetNotVisible:
		return "You cannot interact with that target right now.", true
	case StaticActorInteractionFailureTargetOutOfRange:
		return "You are too far away to interact with that target.", true
	case StaticActorInteractionFailureTargetDead:
		return "That target is unavailable right now.", true
	case StaticActorInteractionFailureTargetHasNoInteraction:
		return "Nothing happens.", true
	case staticActorInteractionFailureDefinitionNotFound:
		return "Interaction content is missing.", true
	case staticActorInteractionFailureUnsupportedKind:
		return "Interaction not supported yet.", true
	case staticActorInteractionFailureWarpDestinationInvalid:
		return "Warp destination is invalid.", true
	case staticActorInteractionFailureWarpNotApplied:
		return "Warp unavailable right now.", true
	case staticActorInteractionFailureQuestCurrentValueMismatch:
		return "Quest requirements are not met.", true
	case staticActorInteractionFailureQuestInsufficientGold:
		return questFlagInsufficientGoldInfoMessage, true
	case staticActorInteractionFailureQuestInsufficientExperience:
		return questFlagInsufficientExperienceInfoMessage, true
	case staticActorInteractionFailureQuestInsufficientMaterials:
		return questFlagInsufficientMaterialsInfoMessage, true
	case staticActorInteractionFailureQuestRewardInventoryFull:
		return itemPickupInventoryFullInfoMessage, true
	case staticActorInteractionFailureQuestRewardRestricted:
		return questFlagRewardRestrictedInfoMessage, true
	case staticActorInteractionFailureQuestRewardGoldOverflow:
		return questFlagRewardGoldOverflowInfoMessage, true
	case staticActorInteractionFailureQuestRewardExperienceOverflow:
		return questFlagRewardExperienceOverflowInfoMessage, true
	default:
		return "", false
	}
}

func (r *gameRuntime) interactionDefinitionPreview(actorName string, definition InteractionDefinition) (string, bool) {
	return r.interactionDefinitionVisibilityPreview("", actorName, definition)
}

func (r *gameRuntime) interactionDefinitionVisibilityPreview(characterName string, actorName string, definition InteractionDefinition) (string, bool) {
	switch definition.Kind {
	case interactionstore.KindInfo:
		if characterName != "" && interactionstore.HasServiceQuestGate(definition) {
			ok, err := r.serviceQuestGateSatisfied(characterName, definition)
			if err != nil {
				return "", false
			}
			if !ok {
				message, ok := staticActorInteractionFailureMessage(staticActorInteractionFailureQuestCurrentValueMismatch)
				if !ok {
					return "", false
				}
				return message, true
			}
		}
		return definition.Text, true
	case interactionstore.KindTalk:
		if characterName != "" && interactionstore.HasServiceQuestGate(definition) {
			ok, err := r.serviceQuestGateSatisfied(characterName, definition)
			if err != nil {
				return "", false
			}
			if !ok {
				message, ok := staticActorInteractionFailureMessage(staticActorInteractionFailureQuestCurrentValueMismatch)
				if !ok {
					return "", false
				}
				return message, true
			}
		}
		return fmt.Sprintf("%s:\n%s", actorName, definition.Text), true
	case interactionstore.KindShopPreview:
		if characterName != "" && interactionstore.HasServiceQuestGate(definition) {
			ok, err := r.serviceQuestGateSatisfied(characterName, definition)
			if err != nil {
				return "", false
			}
			if !ok {
				message, ok := staticActorInteractionFailureMessage(staticActorInteractionFailureQuestCurrentValueMismatch)
				if !ok {
					return "", false
				}
				return message, true
			}
		}
		return r.shopPreviewInteractionPreview(definition)
	case interactionstore.KindWarp:
		if characterName != "" && interactionstore.HasServiceQuestGate(definition) {
			ok, err := r.serviceQuestGateSatisfied(characterName, definition)
			if err != nil {
				return "", false
			}
			if !ok {
				message, ok := staticActorInteractionFailureMessage(staticActorInteractionFailureQuestCurrentValueMismatch)
				if !ok {
					return "", false
				}
				return message, true
			}
		}
		summary := fmt.Sprintf("warp -> map %d @ %d,%d", definition.MapIndex, definition.X, definition.Y)
		message := strings.TrimSpace(definition.Text)
		if message == "" {
			return summary, true
		}
		return fmt.Sprintf("%s [%s]", message, summary), true
	case interactionstore.KindOpenSafebox:
		if characterName != "" && interactionstore.HasServiceQuestGate(definition) {
			ok, err := r.serviceQuestGateSatisfied(characterName, definition)
			if err != nil {
				return "", false
			}
			if !ok {
				message, ok := staticActorInteractionFailureMessage(staticActorInteractionFailureQuestCurrentValueMismatch)
				if !ok {
					return "", false
				}
				return message, true
			}
		}
		summary := fmt.Sprintf("open_safebox size %d", interactionstore.EffectiveOpenSafeboxSize(definition))
		message := strings.TrimSpace(definition.Text)
		if message == "" {
			return summary, true
		}
		return fmt.Sprintf("%s [%s]", message, summary), true
	case interactionstore.KindOpenCube:
		if characterName != "" && interactionstore.HasServiceQuestGate(definition) {
			ok, err := r.serviceQuestGateSatisfied(characterName, definition)
			if err != nil {
				return "", false
			}
			if !ok {
				message, ok := staticActorInteractionFailureMessage(staticActorInteractionFailureQuestCurrentValueMismatch)
				if !ok {
					return "", false
				}
				return message, true
			}
		}
		summary := "open_cube"
		message := strings.TrimSpace(definition.Text)
		if message == "" {
			return summary, true
		}
		return fmt.Sprintf("%s [%s]", message, summary), true
	case interactionstore.KindOpenMall:
		if characterName != "" && interactionstore.HasServiceQuestGate(definition) {
			ok, err := r.serviceQuestGateSatisfied(characterName, definition)
			if err != nil {
				return "", false
			}
			if !ok {
				message, ok := staticActorInteractionFailureMessage(staticActorInteractionFailureQuestCurrentValueMismatch)
				return message, ok
			}
		}
		summary := fmt.Sprintf("open_mall size %d", interactionstore.EffectiveOpenSafeboxSize(definition))
		if message := strings.TrimSpace(definition.Text); message != "" {
			return fmt.Sprintf("%s [%s]", message, summary), true
		}
		return summary, true
	case interactionstore.KindQuestFlag:
		if characterName == "" {
			return questFlagRewardPreview(definition.Text, definition, r.itemTemplates), true
		}
		preview, err := r.previewQuestFlagInteraction(characterName, definition)
		if err != nil {
			return "", false
		}
		return preview, true
	default:
		return "", false
	}
}

func (r *gameRuntime) previewQuestFlagInteraction(characterName string, definition InteractionDefinition) (string, error) {
	if !interactionstore.ValidDefinition(definition) {
		return "", fmt.Errorf("invalid quest flag interaction definition")
	}
	if ok, err := r.questFlagGraphRequireGateSatisfied(characterName, definition); err != nil {
		return "", err
	} else if !ok {
		message, ok := staticActorInteractionFailureMessage(staticActorInteractionFailureQuestCurrentValueMismatch)
		if !ok {
			return "", fmt.Errorf("quest flag mismatch preview is unsupported")
		}
		return message, nil
	}
	result, err := r.PreviewQuestStateTransition(queststate.Transition{Character: characterName, QuestRef: definition.QuestRef, Flag: definition.QuestFlag, From: definition.QuestFrom, To: definition.QuestTo})
	if err != nil {
		return "", err
	}
	if result.Result.Applied {
		if definition.ConsumeGold != 0 {
			state, ok := r.liveCharacterState(characterName)
			if !ok || state.Gold > uint64(math.MaxInt32) || state.Gold < definition.ConsumeGold {
				message, ok := staticActorInteractionFailureMessage(staticActorInteractionFailureQuestInsufficientGold)
				if !ok {
					return "", fmt.Errorf("quest flag insufficient-gold preview is unsupported")
				}
				return message, nil
			}
		}
		if definition.ConsumeExperience != 0 {
			state, ok := r.liveCharacterState(characterName)
			if !ok || state.Points[bootstrapExperiencePointType] < 0 || uint64(state.Points[bootstrapExperiencePointType]) < definition.ConsumeExperience {
				message, ok := staticActorInteractionFailureMessage(staticActorInteractionFailureQuestInsufficientExperience)
				if !ok {
					return "", fmt.Errorf("quest flag insufficient-experience preview is unsupported")
				}
				return message, nil
			}
		}
		if consumeRequirements := questFlagConsumeRequirements(definition); len(consumeRequirements) > 0 {
			if !r.characterCanSupplyQuestFlagConsumeItems(characterName, consumeRequirements) {
				message, ok := staticActorInteractionFailureMessage(staticActorInteractionFailureQuestInsufficientMaterials)
				if !ok {
					return "", fmt.Errorf("quest flag insufficient-materials preview is unsupported")
				}
				return message, nil
			}
		}
		if message, ok := r.questFlagRewardScalarOverflowPreviewFailure(characterName, definition); ok {
			return message, nil
		}
		if message, ok := r.questFlagRewardGrantPreviewFailure(characterName, definition); ok {
			return message, nil
		}
		return questFlagRewardPreview(definition.Text, definition, r.itemTemplates), nil
	}
	if result.Result.Reason == queststate.TransitionReasonCurrentValueMismatch {
		message, ok := staticActorInteractionFailureMessage(staticActorInteractionFailureQuestCurrentValueMismatch)
		if !ok {
			return "", fmt.Errorf("quest flag mismatch preview is unsupported")
		}
		return message, nil
	}
	return "", fmt.Errorf("quest flag transition preview failed: %s", result.Result.Reason)
}

func (r *gameRuntime) questFlagRewardScalarOverflowPreviewFailure(characterName string, definition InteractionDefinition) (string, bool) {
	state, ok := r.liveCharacterState(characterName)
	if !ok {
		return "", false
	}
	if definition.RewardGold != 0 {
		goldAfterConsume := state.Gold
		if definition.ConsumeGold != 0 {
			if state.Gold > uint64(math.MaxInt32) || state.Gold < definition.ConsumeGold {
				return "", false
			}
			goldAfterConsume = state.Gold - definition.ConsumeGold
		}
		if goldAfterConsume > uint64(math.MaxInt32) || goldAfterConsume > uint64(math.MaxInt32)-definition.RewardGold {
			message, ok := staticActorInteractionFailureMessage(staticActorInteractionFailureQuestRewardGoldOverflow)
			return message, ok
		}
	}
	if definition.RewardExperience != 0 {
		if definition.RewardExperience > uint64(math.MaxInt32) {
			return "", false
		}
		experienceBefore := state.Points[bootstrapExperiencePointType]
		if definition.ConsumeExperience != 0 {
			if experienceBefore < 0 || uint64(experienceBefore) < definition.ConsumeExperience {
				return "", false
			}
		}
		experienceAfterConsume := int64(experienceBefore) - int64(definition.ConsumeExperience)
		nextExperience := experienceAfterConsume + int64(definition.RewardExperience)
		if nextExperience > math.MaxInt32 {
			message, ok := staticActorInteractionFailureMessage(staticActorInteractionFailureQuestRewardExperienceOverflow)
			return message, ok
		}
	}
	return "", false
}

func (r *gameRuntime) questFlagRewardGrantPreviewFailure(characterName string, definition InteractionDefinition) (string, bool) {
	rewardItems := interactionstore.EffectiveRewardItems(definition)
	if len(rewardItems) == 0 {
		return "", false
	}
	state, ok := r.liveCharacterState(characterName)
	if !ok {
		return "", false
	}
	items := make([]inventory.ItemInstance, 0, len(state.Inventory))
	for _, item := range state.Inventory {
		items = append(items, inventory.ItemInstance{ID: item.ID, Vnum: item.Vnum, Count: item.Count, Slot: inventory.SlotIndex(item.Slot), Locked: item.Locked})
	}
	scratch := player.NewRuntime(loginticket.Character{
		Name:      characterName,
		Level:     state.Level,
		Job:       state.Job,
		RaceNum:   state.RaceNum,
		Empire:    state.Empire,
		Inventory: items,
	}, player.SessionLink{})
	if consumeRequirements := questFlagConsumeRequirements(definition); len(consumeRequirements) > 0 {
		if _, ok := scratch.ConsumeCarriedItems(consumeRequirements); !ok {
			return "", false
		}
	}
	for _, entry := range rewardItems {
		template, ok := r.itemTemplates[entry.ItemVnum]
		if !ok {
			return "", false
		}
		failure := scratch.ValidateCarriedItemGrant(template, entry.Count)
		if failure == "" {
			if _, ok := scratch.GrantCarriedItem(template, entry.Count); !ok {
				return "", false
			}
			continue
		}
		switch failure {
		case player.CarriedItemGrantFailureNoValidPlacement:
			message, ok := staticActorInteractionFailureMessage(staticActorInteractionFailureQuestRewardInventoryFull)
			return message, ok
		case player.CarriedItemGrantFailureInvalid:
			delivery := questFlagRewardRestrictedDelivery(template)
			if delivery == nil {
				return "", false
			}
			return delivery.Message, true
		default:
			return "", false
		}
	}
	return "", false
}

func questFlagConsumeRequirements(definition InteractionDefinition) []player.CarriedItemConsumeRequirement {
	entries := interactionstore.EffectiveConsumeItems(definition)
	if len(entries) == 0 {
		return nil
	}
	requirements := make([]player.CarriedItemConsumeRequirement, 0, len(entries))
	for _, entry := range entries {
		requirements = append(requirements, player.CarriedItemConsumeRequirement{ItemVnum: entry.ItemVnum, Count: entry.Count})
	}
	return requirements
}

func (r *gameRuntime) characterCanSupplyQuestFlagConsumeItems(characterName string, requirements []player.CarriedItemConsumeRequirement) bool {
	if r == nil || characterName == "" {
		return false
	}
	state, ok := r.liveCharacterState(characterName)
	if !ok {
		return false
	}
	items := make([]inventory.ItemInstance, 0, len(state.Inventory))
	for _, item := range state.Inventory {
		items = append(items, inventory.ItemInstance{ID: item.ID, Vnum: item.Vnum, Count: item.Count, Slot: inventory.SlotIndex(item.Slot), Locked: item.Locked})
	}
	scratch := player.NewRuntime(loginticket.Character{Name: characterName, Inventory: items}, player.SessionLink{})
	return scratch.ValidateCarriedItemConsume(requirements) == ""
}

func questFlagRewardPreview(text string, definition InteractionDefinition, itemTemplates map[uint32]itemcatalog.Template) string {
	preview := text
	if definition.RewardGold != 0 {
		preview = fmt.Sprintf("%s [reward_gold %d]", preview, definition.RewardGold)
	}
	if definition.RewardExperience != 0 {
		preview = fmt.Sprintf("%s [reward_experience %d]", preview, definition.RewardExperience)
	}
	for _, entry := range interactionstore.EffectiveRewardItems(definition) {
		itemLabel := fmt.Sprintf("vnum %d", entry.ItemVnum)
		if template, ok := itemTemplates[entry.ItemVnum]; ok {
			name := strings.TrimSpace(template.Name)
			if name != "" {
				itemLabel = name
			}
		}
		count := entry.Count
		if count == 0 {
			count = 1
		}
		preview = fmt.Sprintf("%s [reward_item %s x%d]", preview, itemLabel, count)
	}
	if definition.ConsumeGold != 0 {
		preview = fmt.Sprintf("%s [consume_gold %d]", preview, definition.ConsumeGold)
	}
	if definition.ConsumeExperience != 0 {
		preview = fmt.Sprintf("%s [consume_experience %d]", preview, definition.ConsumeExperience)
	}
	for _, entry := range interactionstore.EffectiveConsumeItems(definition) {
		itemLabel := fmt.Sprintf("vnum %d", entry.ItemVnum)
		if template, ok := itemTemplates[entry.ItemVnum]; ok {
			name := strings.TrimSpace(template.Name)
			if name != "" {
				itemLabel = name
			}
		}
		count := entry.Count
		if count == 0 {
			count = 1
		}
		preview = fmt.Sprintf("%s [consume_item %s x%d]", preview, itemLabel, count)
	}
	return preview
}

func (r *gameRuntime) shopPreviewInteractionPreview(definition InteractionDefinition) (string, bool) {
	if !interactionstore.ValidDefinition(definition) || definition.Kind != interactionstore.KindShopPreview {
		return "", false
	}
	entryCount := len(definition.Catalog)
	entries := make([]string, 0, entryCount)
	for tabIndex, catalog := range merchantCatalogs(definition) {
		prefix := ""
		if len(definition.Tabs) != 0 {
			prefix = definition.Tabs[tabIndex].Name + " "
		}
		for _, entry := range catalog {
			template, ok := r.itemTemplates[entry.ItemVnum]
			if !ok {
				return "", false
			}
			entries = append(entries, fmt.Sprintf("%s[%d] %s x%d @ %dg", prefix, entry.Slot, template.Name, entry.Count, entry.Price))
		}
	}
	if len(entries) == 0 {
		return "", false
	}
	return fmt.Sprintf("%s: %s", definition.Title, strings.Join(entries, "; ")), true
}

func merchantCatalogEntryBySlot(definition InteractionDefinition, slot uint16) (interactionstore.MerchantCatalogEntry, bool) {
	if !interactionstore.ValidDefinition(definition) || definition.Kind != interactionstore.KindShopPreview || len(definition.Tabs) != 0 {
		return interactionstore.MerchantCatalogEntry{}, false
	}
	for _, entry := range definition.Catalog {
		if entry.Slot == slot {
			return entry, true
		}
	}
	return interactionstore.MerchantCatalogEntry{}, false
}

func compactInteractionPreview(preview string) string {
	preview = strings.TrimSpace(preview)
	const maxPreviewLength = 160
	previewRunes := []rune(preview)
	if len(previewRunes) <= maxPreviewLength {
		return preview
	}
	return string(previewRunes[:maxPreviewLength-3]) + "..."
}

func (r *gameRuntime) interactionDefinitionExists(kind string, ref string) bool {
	if kind == "" && ref == "" {
		return true
	}
	if !worldruntime.ValidStaticActorInteractionMetadata(kind, ref) {
		return false
	}
	if r == nil || r.interactionStore == nil {
		return true
	}
	_, ok := r.ResolveInteractionDefinition(kind, ref)
	return ok
}

func validStaticActorRuntimeName(name string) bool {
	return worldruntime.ValidStaticActorName(name)
}

func (r *gameRuntime) persistStaticActorSnapshot(snapshot []StaticActorSnapshot) bool {
	if r == nil || r.staticStore == nil {
		return true
	}
	var combatState map[uint64]spawnGroupCombatPersistenceState
	if r.sharedWorld != nil {
		combatState = r.sharedWorld.spawnGroupCombatPersistenceState()
	}
	return r.staticStore.Save(buildStaticActorStoreSnapshotWithSpawnGroupCombatState(snapshot, combatState)) == nil
}

func (r *gameRuntime) persistSpawnGroupCombatState(entityID uint64) bool {
	if r == nil || r.sharedWorld == nil || entityID == 0 || r.staticStore == nil {
		return true
	}
	r.staticActorMu.Lock()
	defer r.staticActorMu.Unlock()
	return r.persistStaticActorSnapshot(r.sharedWorld.StaticActors())
}

func (r *gameRuntime) filterKnownCharacterProximitySuppressVIDs(vids []uint32) []uint32 {
	if len(vids) == 0 {
		return nil
	}
	known, ok := r.knownCharacterVIDs()
	filtered := make([]uint32, 0, len(vids))
	seen := make(map[uint32]struct{}, len(vids))
	for _, vid := range vids {
		if vid == 0 {
			continue
		}
		if _, exists := seen[vid]; exists {
			continue
		}
		if ok {
			if _, exists := known[vid]; !exists {
				continue
			}
		}
		seen[vid] = struct{}{}
		filtered = append(filtered, vid)
	}
	if len(filtered) == 0 {
		return nil
	}
	sort.Slice(filtered, func(i int, j int) bool {
		return filtered[i] < filtered[j]
	})
	return filtered
}

func (r *gameRuntime) knownCharacterVIDs() (map[uint32]struct{}, bool) {
	if r == nil || r.accountStore == nil {
		return nil, false
	}
	lister, ok := r.accountStore.(accountstore.AccountLister)
	if !ok {
		return nil, false
	}
	accounts, err := lister.List()
	if err != nil {
		return nil, false
	}
	known := make(map[uint32]struct{})
	for _, account := range accounts {
		for _, character := range account.Characters {
			if character.VID == 0 {
				continue
			}
			known[character.VID] = struct{}{}
		}
	}
	return known, true
}

func buildStaticActorStoreSnapshot(snapshot []StaticActorSnapshot) staticstore.Snapshot {
	return buildStaticActorStoreSnapshotWithSpawnGroupCombatState(snapshot, nil)
}

func buildStaticActorStoreSnapshotWithSpawnGroupCombatState(snapshot []StaticActorSnapshot, combatState map[uint64]spawnGroupCombatPersistenceState) staticstore.Snapshot {
	actors := make([]staticstore.StaticActor, 0, len(snapshot))
	for _, actor := range snapshot {
		actors = append(actors, staticstore.StaticActor{
			EntityID:         actor.EntityID,
			Name:             actor.Name,
			MapIndex:         actor.MapIndex,
			X:                actor.X,
			Y:                actor.Y,
			RaceNum:          actor.RaceNum,
			CombatProfile:    actor.CombatProfile,
			InteractionKind:  actor.InteractionKind,
			InteractionRef:   actor.InteractionRef,
			SpawnGroupRef:    actor.SpawnGroupRef,
			RewardExperience: actor.RewardExperience,
			RewardGold:       actor.RewardGold,
			RewardDropVnums:  append([]uint32(nil), actor.RewardDropVnums...),
			RewardQuestRef:   actor.RewardQuestRef,
			RewardQuestFlag:  actor.RewardQuestFlag,
			RewardQuestFrom:  actor.RewardQuestFrom,
			RewardQuestTo:    actor.RewardQuestTo,
			RewardQuestText:  actor.RewardQuestText,
			RequireQuestRef:  actor.RequireQuestRef,
			RequireQuestFlag: actor.RequireQuestFlag,
			RequireQuestFrom: actor.RequireQuestFrom,
		})
		if actor.SpawnHome != nil && actor.SpawnGroupRef != "" {
			spawnHome := *actor.SpawnHome
			actors[len(actors)-1].SpawnHome = &spawnHome
		}
		if state, ok := combatState[actor.EntityID]; ok && actor.SpawnGroupRef != "" {
			if state.HP == 0 && !state.RespawnAt.IsZero() {
				currentHP := uint8(0)
				readyAt := state.RespawnAt.UTC()
				actors[len(actors)-1].CombatCurrentHP = &currentHP
				actors[len(actors)-1].RespawnReadyAt = &readyAt
			} else if state.HP > 0 && state.RespawnAt.IsZero() {
				currentHP := state.HP
				actors[len(actors)-1].CombatCurrentHP = &currentHP
			}
			if len(state.ProximitySuppressVIDs) > 0 {
				actors[len(actors)-1].ProximitySuppressVIDs = append([]uint32(nil), state.ProximitySuppressVIDs...)
			}
		}
	}
	return staticstore.Snapshot{StaticActors: actors, CombatProfiles: staticActorStoreCombatProfiles(snapshot)}
}

func staticActorStoreCombatProfiles(snapshot []StaticActorSnapshot) []worldruntime.StaticActorCombatProfileSnapshot {
	if len(snapshot) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(snapshot))
	profiles := make([]worldruntime.StaticActorCombatProfileSnapshot, 0)
	for _, actor := range snapshot {
		profile := strings.TrimSpace(actor.CombatProfile)
		if profile == "" || profile == worldruntime.StaticActorCombatProfilePracticeMob || profile == worldruntime.StaticActorCombatProfileTrainingDummy {
			continue
		}
		if _, ok := seen[profile]; ok {
			continue
		}
		for _, snapshot := range worldruntime.StaticActorCombatProfileSnapshots() {
			if snapshot.Profile != profile {
				continue
			}
			profiles = append(profiles, snapshot)
			seen[profile] = struct{}{}
			break
		}
	}
	if len(profiles) == 0 {
		return nil
	}
	sort.Slice(profiles, func(i int, j int) bool {
		return profiles[i].Profile < profiles[j].Profile
	})
	return profiles
}

func cloneStaticActorSnapshots(snapshot []StaticActorSnapshot) []StaticActorSnapshot {
	if len(snapshot) == 0 {
		return nil
	}
	cloned := make([]StaticActorSnapshot, len(snapshot))
	copy(cloned, snapshot)
	for i := range cloned {
		if len(cloned[i].RewardDropVnums) > 0 {
			cloned[i].RewardDropVnums = append([]uint32(nil), cloned[i].RewardDropVnums...)
		}
		if cloned[i].SpawnHome != nil {
			spawnHome := *cloned[i].SpawnHome
			cloned[i].SpawnHome = &spawnHome
		}
		if cloned[i].SpawnLeash != nil {
			spawnLeash := *cloned[i].SpawnLeash
			if spawnLeash.ReturnTarget != nil {
				returnTarget := *spawnLeash.ReturnTarget
				spawnLeash.ReturnTarget = &returnTarget
			}
			cloned[i].SpawnLeash = &spawnLeash
		}
	}
	return cloned
}

func appendStaticActorSnapshot(snapshot []StaticActorSnapshot, actor StaticActorSnapshot) []StaticActorSnapshot {
	cloned := cloneStaticActorSnapshots(snapshot)
	return append(cloned, actor)
}

func staticActorSnapshotIndex(snapshot []StaticActorSnapshot, entityID uint64) int {
	for i, actor := range snapshot {
		if actor.EntityID == entityID {
			return i
		}
	}
	return -1
}

func currentServerTimeMillis() uint32 {
	return uint32(time.Now().UnixMilli())
}

func defaultTicketStoreDir() string {
	return config.DefaultLoginTicketStoreDir()
}

func serviceLoginTicketStoreDir(cfg config.Service) string {
	if dir := strings.TrimSpace(cfg.LoginTicketStoreDir); dir != "" {
		return dir
	}
	return defaultTicketStoreDir()
}

func servicePersistenceConfigWithDefaults(cfg config.Service) config.Service {
	cfg.LoginTicketStoreDir = serviceLoginTicketStoreDir(cfg)
	cfg.AccountStoreDir = serviceAccountStoreDir(cfg)
	cfg.StaticActorStorePath = serviceStaticActorStorePath(cfg)
	cfg.InteractionStorePath = serviceInteractionStorePath(cfg)
	cfg.ItemTemplateStorePath = serviceItemTemplateStorePath(cfg)
	cfg.QuestStateStorePath = serviceQuestStateStorePath(cfg)
	cfg.GroundItemStorePath = serviceGroundItemStorePath(cfg)
	cfg.SafeboxStorePath = serviceSafeboxStorePath(cfg)
	cfg.CubeRecipeStorePath = serviceCubeRecipeStorePath(cfg)
	return cfg
}

func validateRuntimePersistenceConfig(cfg config.Service) error {
	return config.ValidatePersistenceConfig(servicePersistenceConfigWithDefaults(cfg))
}

func defaultAccountStoreDir() string {
	return config.DefaultAccountStoreDir()
}

func serviceAccountStoreDir(cfg config.Service) string {
	if dir := strings.TrimSpace(cfg.AccountStoreDir); dir != "" {
		return dir
	}
	return defaultAccountStoreDir()
}

func defaultStaticActorStorePath() string {
	return config.DefaultStaticActorStorePath()
}

func serviceStaticActorStorePath(cfg config.Service) string {
	if path := strings.TrimSpace(cfg.StaticActorStorePath); path != "" {
		return path
	}
	return defaultStaticActorStorePath()
}

func defaultInteractionStorePath() string {
	return config.DefaultInteractionStorePath()
}

func serviceInteractionStorePath(cfg config.Service) string {
	if path := strings.TrimSpace(cfg.InteractionStorePath); path != "" {
		return path
	}
	return defaultInteractionStorePath()
}

func defaultItemTemplateStorePath() string {
	return config.DefaultItemTemplateStorePath()
}

func serviceItemTemplateStorePath(cfg config.Service) string {
	if path := strings.TrimSpace(cfg.ItemTemplateStorePath); path != "" {
		return path
	}
	return defaultItemTemplateStorePath()
}

func defaultQuestStateStorePath() string {
	return config.DefaultQuestStateStorePath()
}

func serviceQuestStateStorePath(cfg config.Service) string {
	if path := strings.TrimSpace(cfg.QuestStateStorePath); path != "" {
		return path
	}
	return defaultQuestStateStorePath()
}

func defaultGroundItemStorePath() string {
	return config.DefaultGroundItemStorePath()
}

func serviceGroundItemStorePath(cfg config.Service) string {
	if path := strings.TrimSpace(cfg.GroundItemStorePath); path != "" {
		return path
	}
	return defaultGroundItemStorePath()
}

func defaultSafeboxStorePath() string {
	return config.DefaultSafeboxStorePath()
}

func serviceSafeboxStorePath(cfg config.Service) string {
	if path := strings.TrimSpace(cfg.SafeboxStorePath); path != "" {
		return path
	}
	return defaultSafeboxStorePath()
}

func defaultCubeRecipeStorePath() string {
	return config.DefaultCubeRecipeStorePath()
}

func serviceCubeRecipeStorePath(cfg config.Service) string {
	if path := strings.TrimSpace(cfg.CubeRecipeStorePath); path != "" {
		return path
	}
	return defaultCubeRecipeStorePath()
}

func (r *gameRuntime) loadPersistedGroundItems() error {
	if r == nil || r.groundItemStore == nil || r.sharedWorld == nil {
		return nil
	}
	snapshot, err := r.groundItemStore.Load()
	if err != nil {
		if errors.Is(err, worldruntime.ErrGroundItemSnapshotNotFound) {
			return nil
		}
		return err
	}
	now := time.Now()
	if r.now != nil {
		now = r.now()
	}
	filtered := worldruntime.FilterDurableGroundItemSnapshotForRestore(snapshot, now)
	if err := r.sharedWorld.RestorePersistedGroundItems(filtered.GroundItems); err != nil {
		return err
	}
	// Rewrite filtered/publicized pending set so crash restart does not revive expired ownership.
	return r.persistPendingGroundItemsLocked()
}

func (r *gameRuntime) persistPendingGroundItems() {
	if r == nil {
		return
	}
	_ = r.persistPendingGroundItemsLocked()
}

func (r *gameRuntime) persistPendingGroundItemsLocked() error {
	if r == nil || r.groundItemStore == nil || r.sharedWorld == nil {
		return nil
	}
	r.groundItemPersistMu.Lock()
	defer r.groundItemPersistMu.Unlock()
	return r.groundItemStore.Save(r.sharedWorld.DurableGroundItemSnapshot())
}

func sequentialBytes32(start byte) [32]byte {
	var out [32]byte
	for i := range out {
		out[i] = start + byte(i)
	}
	return out
}

func sequentialBytes48(start byte) [48]byte {
	var out [48]byte
	for i := range out {
		out[i] = start + byte(i)
	}
	return out
}

func sequentialBytes24(start byte) [24]byte {
	var out [24]byte
	for i := range out {
		out[i] = start + byte(i)
	}
	return out
}
