package ops

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	stdpprof "net/http/pprof"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	dbmigrations "github.com/MikelCalvo/go-metin2-server/db/migrations"
	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/buildinfo"
	contentbundle "github.com/MikelCalvo/go-metin2-server/internal/contentbundle"
	"github.com/MikelCalvo/go-metin2-server/internal/interactionstore"
	"github.com/MikelCalvo/go-metin2-server/internal/itemstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	"github.com/MikelCalvo/go-metin2-server/internal/observability"
	"github.com/MikelCalvo/go-metin2-server/internal/queststate"
	"github.com/MikelCalvo/go-metin2-server/internal/safeboxstore"
	"github.com/MikelCalvo/go-metin2-server/internal/staticstore"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

type localRelocationRequest struct {
	Name     string `json:"name"`
	MapIndex uint32 `json:"map_index"`
	X        int32  `json:"x"`
	Y        int32  `json:"y"`
}

type localAccountStoreBackupRequest struct {
	DstDir string `json:"dst_dir"`
}

type localAccountStoreRestoreRequest struct {
	SrcDir string `json:"src_dir"`
}

type localLoginTicketStoreIssuedBeforeCleanupRequest struct {
	IssuedBefore time.Time `json:"issued_before"`
}

type localStaticActorRequest struct {
	Name            string `json:"name"`
	MapIndex        uint32 `json:"map_index"`
	X               int32  `json:"x"`
	Y               int32  `json:"y"`
	RaceNum         uint32 `json:"race_num"`
	InteractionKind string `json:"interaction_kind"`
	InteractionRef  string `json:"interaction_ref"`
	CombatProfile   string `json:"combat_profile"`
}

type localStaticActorCombatProfileRequest struct {
	Profile               string                      `json:"profile"`
	MaxHP                 uint8                       `json:"max_hp"`
	DamagePerNormalAttack uint8                       `json:"damage_per_normal_attack"`
	AttackValue           uint16                      `json:"attack_value"`
	DefenseValue          uint16                      `json:"defense_value"`
	Level                 uint16                      `json:"level"`
	Rank                  uint8                       `json:"rank"`
	RespawnDelayMs        int64                       `json:"respawn_delay_ms"`
	AggroRadius           int32                       `json:"aggro_radius"`
	LeashRadius           int32                       `json:"leash_radius"`
	RetaliationPointDelta int32                       `json:"retaliation_point_delta"`
	DeathReward           localStaticActorDeathReward `json:"death_reward"`
}

type localStaticActorDeathReward struct {
	Experience uint64   `json:"experience"`
	Gold       uint64   `json:"gold"`
	DropVnums  []uint32 `json:"drop_vnums"`
}

type localStaticActorCombatProfileResponse struct {
	Profile               string                              `json:"profile"`
	MaxHP                 uint8                               `json:"max_hp"`
	DamagePerNormalAttack uint8                               `json:"damage_per_normal_attack"`
	AttackValue           uint16                              `json:"attack_value"`
	DefenseValue          uint16                              `json:"defense_value"`
	Level                 uint16                              `json:"level"`
	Rank                  uint8                               `json:"rank"`
	RespawnDelayMs        int64                               `json:"respawn_delay_ms"`
	AggroRadius           int32                               `json:"aggro_radius,omitempty"`
	LeashRadius           int32                               `json:"leash_radius,omitempty"`
	RetaliationPointDelta int32                               `json:"retaliation_point_delta"`
	DeathReward           worldruntime.StaticActorDeathReward `json:"death_reward"`
}

type localStaticActorCombatProfileListResponse struct {
	Profiles []worldruntime.StaticActorCombatProfileSnapshot `json:"profiles"`
}

type localInteractionDefinitionRequest struct {
	Kind              string                                  `json:"kind"`
	Ref               string                                  `json:"ref"`
	Text              string                                  `json:"text"`
	Title             string                                  `json:"title"`
	Catalog           []interactionstore.MerchantCatalogEntry `json:"catalog"`
	MapIndex          uint32                                  `json:"map_index"`
	X                 int32                                   `json:"x"`
	Y                 int32                                   `json:"y"`
	Size              uint8                                   `json:"size"`
	QuestRef          string                                  `json:"quest_ref"`
	QuestFlag         string                                  `json:"quest_flag"`
	QuestFrom         uint32                                  `json:"quest_from"`
	QuestTo           uint32                                  `json:"quest_to"`
	RewardExperience  uint64                                  `json:"reward_experience"`
	RewardGold        uint64                                  `json:"reward_gold"`
	RewardItemVnum    uint32                                  `json:"reward_item_vnum"`
	RewardItemCount   uint16                                  `json:"reward_item_count"`
	RewardItems       []interactionstore.RewardItemEntry      `json:"reward_items"`
	ConsumeItems      []interactionstore.RewardItemEntry      `json:"consume_items"`
	ConsumeGold       uint64                                  `json:"consume_gold"`
	ConsumeExperience uint64                                  `json:"consume_experience"`
}

type localContentBundleRequest struct {
	StaticActors           json.RawMessage `json:"static_actors"`
	SpawnGroups            json.RawMessage `json:"spawn_groups"`
	RegenSpawns            json.RawMessage `json:"regen_spawns"`
	DropTables             json.RawMessage `json:"drop_tables"`
	CombatProfiles         json.RawMessage `json:"combat_profiles"`
	ItemTemplates          json.RawMessage `json:"item_templates"`
	CubeRecipes            json.RawMessage `json:"cube_recipes"`
	QuestState             json.RawMessage `json:"quest_state"`
	InteractionDefinitions json.RawMessage `json:"interaction_definitions"`
}

type localContentBundleInteractionDefinitionSummary struct {
	Kind       string `json:"kind"`
	Ref        string `json:"ref"`
	Preview    string `json:"preview"`
	Referenced bool   `json:"referenced"`
}

type localQuestStateTransitionRequest struct {
	Character string `json:"character"`
	QuestRef  string `json:"quest_ref"`
	Flag      string `json:"flag"`
	From      uint32 `json:"from"`
	To        uint32 `json:"to"`
}

func (request localContentBundleRequest) bundle() (contentbundle.Bundle, bool) {
	var bundle contentbundle.Bundle
	if !decodeLocalContentBundleCollection(request.StaticActors, &bundle.StaticActors) {
		return contentbundle.Bundle{}, false
	}
	if !decodeLocalContentBundleCollection(request.SpawnGroups, &bundle.SpawnGroups) {
		return contentbundle.Bundle{}, false
	}
	if !decodeLocalContentBundleCollection(request.RegenSpawns, &bundle.RegenSpawns) {
		return contentbundle.Bundle{}, false
	}
	if !decodeLocalContentBundleCollection(request.DropTables, &bundle.DropTables) {
		return contentbundle.Bundle{}, false
	}
	if !decodeLocalContentBundleCollection(request.CombatProfiles, &bundle.CombatProfiles) {
		return contentbundle.Bundle{}, false
	}
	if !decodeLocalContentBundleCollection(request.ItemTemplates, &bundle.ItemTemplates) {
		return contentbundle.Bundle{}, false
	}
	if !decodeLocalContentBundleCollection(request.CubeRecipes, &bundle.CubeRecipes) {
		return contentbundle.Bundle{}, false
	}
	if !decodeLocalContentBundleCollection(request.QuestState, &bundle.QuestState) {
		return contentbundle.Bundle{}, false
	}
	if !decodeLocalContentBundleCollection(request.InteractionDefinitions, &bundle.InteractionDefinitions) {
		return contentbundle.Bundle{}, false
	}
	return bundle, true
}

const (
	maxLocalNoticeBodyBytes                              = 4096
	maxLocalAccountStoreMutationBodyBytes                = 4096
	maxLocalInteractionDefinitionBodyBytes               = 4096
	maxLocalStaticActorCombatProfileBodyBytes            = 4096
	maxLocalMigrationLedgerSnapshotBodyBytes             = 64 * 1024
	maxLocalCharacterItemStateQuarantineBodyBytes        = 1 << 20
	maxLocalCharacterPointStateQuarantineBodyBytes       = 1 << 20
	maxLocalCharacterMyShopUnitPricesQuarantineBodyBytes = 1 << 20
	maxLocalCharacterQuestStateQuarantineBodyBytes       = 1 << 20
	maxLocalAccountCharacterRosterQuarantineBodyBytes    = 1 << 20
	maxLocalAuthLoginTicketHandoffQuarantineBodyBytes    = 1 << 20
	maxLocalStaticActorContentStateQuarantineBodyBytes   = 1 << 20
	maxLocalItemTemplateStateQuarantineBodyBytes         = 1 << 20
	maxLocalBootstrapGroundItemStateQuarantineBodyBytes  = 1 << 20
	maxLocalCharacterSafeboxStateQuarantineBodyBytes     = 1 << 20
)

// LocalDBMigrations*Path freeze the loopback migration ops surface.
// Apply/rollback stay CLI-only: these mutating paths are named so tests can
// prove they remain unregistered, not so daemons can grow a remote apply.
const (
	LocalDBMigrationsCatalogPath                = "/local/db/migrations/catalog"
	LocalDBMigrationsStatusPath                 = "/local/db/migrations/status"
	LocalDBMigrationsPlanPath                   = "/local/db/migrations/plan"
	LocalDBMigrationsLedgerSnapshotPath         = "/local/db/migrations/ledger-snapshot"
	LocalDBMigrationsPlanFromLedgerSnapshotPath = "/local/db/migrations/plan-from-ledger-snapshot"
	LocalDBMigrationsApplyPath                  = "/local/db/migrations/apply"
	LocalDBMigrationsRollbackPath               = "/local/db/migrations/rollback"
)

func NewPprofMux(serviceName string) *http.ServeMux {
	return NewPprofMuxWithLocalRuntimeIntrospection(serviceName, nil, nil, nil, nil, nil, nil, nil)
}

func NewPprofMuxWithLocalNotice(serviceName string, broadcastNotice func(string) int) *http.ServeMux {
	return NewPprofMuxWithLocalRuntimeIntrospection(serviceName, broadcastNotice, nil, nil, nil, nil, nil, nil)
}

func NewPprofMuxWithLocalRelocation(serviceName string, broadcastNotice func(string) int, relocateCharacter func(string, uint32, int32, int32) bool) *http.ServeMux {
	return NewPprofMuxWithLocalRuntimeIntrospection(serviceName, broadcastNotice, relocateCharacter, nil, nil, nil, nil, nil)
}

func NewPprofMuxWithLocalRuntimeSnapshot(serviceName string, broadcastNotice func(string) int, relocateCharacter func(string, uint32, int32, int32) bool, connectedCharacters func() any) *http.ServeMux {
	return NewPprofMuxWithLocalRuntimeIntrospection(serviceName, broadcastNotice, relocateCharacter, nil, nil, connectedCharacters, nil, nil)
}

func RegisterLocalAccountStoreValidateEndpoint(mux *http.ServeMux, validate func() (any, error)) *http.ServeMux {
	if mux == nil || validate == nil {
		return mux
	}

	mux.HandleFunc("/local/account-store/validate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		status, ok := requireEmptyLocalAccountStoreMutationBody(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := validate()
		if err != nil {
			slog.Warn("local account store validation failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalAccountStoreCrashTempCleanupEndpoint(mux *http.ServeMux, cleanup func() (any, error)) *http.ServeMux {
	if mux == nil || cleanup == nil {
		return mux
	}

	mux.HandleFunc("/local/account-store/crash-temps/cleanup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		status, ok := requireEmptyLocalAccountStoreMutationBody(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := cleanup()
		if err != nil {
			slog.Warn("local account store crash temp cleanup failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalLoginTicketStoreValidateEndpoint(mux *http.ServeMux, validate func() (any, error)) *http.ServeMux {
	if mux == nil || validate == nil {
		return mux
	}

	mux.HandleFunc("/local/login-tickets/validate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		status, ok := requireEmptyLocalAccountStoreMutationBody(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := validate()
		if err != nil {
			slog.Warn("local login ticket store validation failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalLoginTicketStoreCrashTempCleanupEndpoint(mux *http.ServeMux, cleanup func() (any, error)) *http.ServeMux {
	if mux == nil || cleanup == nil {
		return mux
	}

	mux.HandleFunc("/local/login-tickets/crash-temps/cleanup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		status, ok := requireEmptyLocalAccountStoreMutationBody(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := cleanup()
		if err != nil {
			slog.Warn("local login ticket store crash temp cleanup failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalLoginTicketStoreIssuedBeforePreviewEndpoint(mux *http.ServeMux, preview func(time.Time) (any, error)) *http.ServeMux {
	if mux == nil || preview == nil {
		return mux
	}

	mux.HandleFunc("/local/login-tickets/issued-before/preview", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		issuedBefore, status, ok := decodeLocalLoginTicketStoreIssuedBeforeCleanupRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := preview(issuedBefore)
		if err != nil {
			slog.Warn("local login ticket store issued-before preview failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalLoginTicketStoreIssuedBeforeCleanupEndpoint(mux *http.ServeMux, cleanup func(time.Time) (any, error)) *http.ServeMux {
	if mux == nil || cleanup == nil {
		return mux
	}

	mux.HandleFunc("/local/login-tickets/issued-before/cleanup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		issuedBefore, status, ok := decodeLocalLoginTicketStoreIssuedBeforeCleanupRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := cleanup(issuedBefore)
		if err != nil {
			slog.Warn("local login ticket store issued-before cleanup failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalItemTemplateStoreValidateEndpoint(mux *http.ServeMux, validate func() (any, error)) *http.ServeMux {
	if mux == nil || validate == nil {
		return mux
	}

	mux.HandleFunc("/local/item-templates/validate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		status, ok := requireEmptyLocalAccountStoreMutationBody(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := validate()
		if err != nil {
			slog.Warn("local item template store validation failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalStaticActorStoreValidateEndpoint(mux *http.ServeMux, validate func() (any, error)) *http.ServeMux {
	if mux == nil || validate == nil {
		return mux
	}

	mux.HandleFunc("/local/static-actor-store/validate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		status, ok := requireEmptyLocalAccountStoreMutationBody(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := validate()
		if err != nil {
			slog.Warn("local static actor store validation failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalInteractionStoreValidateEndpoint(mux *http.ServeMux, validate func() (any, error)) *http.ServeMux {
	if mux == nil || validate == nil {
		return mux
	}

	mux.HandleFunc("/local/interaction-store/validate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		status, ok := requireEmptyLocalAccountStoreMutationBody(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := validate()
		if err != nil {
			slog.Warn("local interaction store validation failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalQuestStateStoreValidateEndpoint(mux *http.ServeMux, validate func() (any, error)) *http.ServeMux {
	if mux == nil || validate == nil {
		return mux
	}

	mux.HandleFunc("/local/quest-state/validate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		status, ok := requireEmptyLocalAccountStoreMutationBody(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := validate()
		if err != nil {
			slog.Warn("local quest state store validation failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalItemTemplateStoreCrashTempCleanupEndpoint(mux *http.ServeMux, cleanup func() (any, error)) *http.ServeMux {
	if mux == nil || cleanup == nil {
		return mux
	}

	mux.HandleFunc("/local/item-templates/crash-temps/cleanup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		status, ok := requireEmptyLocalAccountStoreMutationBody(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := cleanup()
		if err != nil {
			slog.Warn("local item template store crash temp cleanup failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalStaticActorStoreCrashTempCleanupEndpoint(mux *http.ServeMux, cleanup func() (any, error)) *http.ServeMux {
	if mux == nil || cleanup == nil {
		return mux
	}

	mux.HandleFunc("/local/static-actor-store/crash-temps/cleanup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		status, ok := requireEmptyLocalAccountStoreMutationBody(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := cleanup()
		if err != nil {
			slog.Warn("local static actor store crash temp cleanup failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalStaticActorStoreBackupEndpoint(mux *http.ServeMux, backup func(string) (any, error)) *http.ServeMux {
	if mux == nil || backup == nil {
		return mux
	}

	mux.HandleFunc("/local/static-actors/backup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreBackupRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := backup(request.DstDir)
		if err != nil {
			slog.Warn("local static actor store backup failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalStaticActorStoreBackupValidateEndpoint(mux *http.ServeMux, validate func(string) (any, error)) *http.ServeMux {
	if mux == nil || validate == nil {
		return mux
	}

	mux.HandleFunc("/local/static-actors/backup/validate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreRestoreRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := validate(request.SrcDir)
		if err != nil {
			slog.Warn("local static actor store backup validation failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalStaticActorStoreRestoreEndpoint(mux *http.ServeMux, restore func(string) (any, error)) *http.ServeMux {
	if mux == nil || restore == nil {
		return mux
	}

	mux.HandleFunc("/local/static-actors/restore", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreRestoreRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := restore(request.SrcDir)
		if err != nil {
			slog.Warn("local static actor store restore failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalInteractionStoreCrashTempCleanupEndpoint(mux *http.ServeMux, cleanup func() (any, error)) *http.ServeMux {
	if mux == nil || cleanup == nil {
		return mux
	}

	mux.HandleFunc("/local/interaction-store/crash-temps/cleanup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		status, ok := requireEmptyLocalAccountStoreMutationBody(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := cleanup()
		if err != nil {
			slog.Warn("local interaction store crash temp cleanup failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalInteractionStoreBackupEndpoint(mux *http.ServeMux, backup func(string) (any, error)) *http.ServeMux {
	if mux == nil || backup == nil {
		return mux
	}

	mux.HandleFunc("/local/interaction-store/backup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreBackupRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := backup(request.DstDir)
		if err != nil {
			slog.Warn("local interaction store backup failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalInteractionStoreBackupValidateEndpoint(mux *http.ServeMux, validate func(string) (any, error)) *http.ServeMux {
	if mux == nil || validate == nil {
		return mux
	}

	mux.HandleFunc("/local/interaction-store/backup/validate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreRestoreRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := validate(request.SrcDir)
		if err != nil {
			slog.Warn("local interaction store backup validation failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalInteractionStoreRestoreEndpoint(mux *http.ServeMux, restore func(string) (any, error)) *http.ServeMux {
	if mux == nil || restore == nil {
		return mux
	}

	mux.HandleFunc("/local/interaction-store/restore", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreRestoreRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := restore(request.SrcDir)
		if err != nil {
			slog.Warn("local interaction store restore failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalQuestStateStoreCrashTempCleanupEndpoint(mux *http.ServeMux, cleanup func() (any, error)) *http.ServeMux {
	if mux == nil || cleanup == nil {
		return mux
	}

	mux.HandleFunc("/local/quest-state/crash-temps/cleanup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		status, ok := requireEmptyLocalAccountStoreMutationBody(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := cleanup()
		if err != nil {
			slog.Warn("local quest state store crash temp cleanup failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalQuestStateTransitionEndpoint(mux *http.ServeMux, apply func(queststate.Transition) (any, error)) *http.ServeMux {
	if mux == nil || apply == nil {
		return mux
	}

	mux.HandleFunc("/local/quest-state/transition", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		transition, status, ok := decodeLocalQuestStateTransitionRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		result, err := apply(transition)
		if err != nil {
			slog.Warn("local quest state transition failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, result, http.StatusOK)
	})
	return mux
}

func RegisterLocalQuestStateTransitionPreviewEndpoint(mux *http.ServeMux, preview func(queststate.Transition) (any, error)) *http.ServeMux {
	if mux == nil || preview == nil {
		return mux
	}

	mux.HandleFunc("/local/quest-state/transition-preview", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		transition, status, ok := decodeLocalQuestStateTransitionRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		result, err := preview(transition)
		if err != nil {
			slog.Warn("local quest state transition preview failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, result, http.StatusOK)
	})
	return mux
}

func RegisterLocalQuestStateOverviewEndpoint(mux *http.ServeMux, overview func() (any, error)) *http.ServeMux {
	if mux == nil || overview == nil {
		return mux
	}
	mux.HandleFunc("/local/quest-state", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		value, err := overview()
		if err != nil {
			slog.Warn("local quest state overview failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalQuestStateCharacterEndpoint(mux *http.ServeMux, questState func(string) (any, bool, error)) *http.ServeMux {
	if mux == nil || questState == nil {
		return mux
	}
	mux.HandleFunc("GET /local/quest-state/characters/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		name, ok := decodeLocalCharacterName(r, "/local/quest-state/characters/")
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, ok, err := questState(name)
		if err != nil {
			slog.Warn("local quest state character lookup failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalQuestStateQuestEndpoint(mux *http.ServeMux, questState func(string) (any, bool, error)) *http.ServeMux {
	if mux == nil || questState == nil {
		return mux
	}
	mux.HandleFunc("GET /local/quest-state/quests/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		questRef, ok := decodeLocalQuestStateQuestRef(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, ok, err := questState(questRef)
		if err != nil {
			slog.Warn("local quest state quest lookup failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalQuestStateFlagEndpoint(mux *http.ServeMux, questState func(string, string, string) (any, bool, error)) *http.ServeMux {
	if mux == nil || questState == nil {
		return mux
	}
	mux.HandleFunc("GET /local/quest-state/flags/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		character, questRef, flagName, ok := decodeLocalQuestStateFlagIdentity(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, ok, err := questState(character, questRef, flagName)
		if err != nil {
			slog.Warn("local quest state flag lookup failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalQuestStateStoreBackupEndpoint(mux *http.ServeMux, backup func(string) (any, error)) *http.ServeMux {
	if mux == nil || backup == nil {
		return mux
	}

	mux.HandleFunc("/local/quest-state/backup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreBackupRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := backup(request.DstDir)
		if err != nil {
			slog.Warn("local quest state store backup failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalQuestStateStoreBackupValidateEndpoint(mux *http.ServeMux, validate func(string) (any, error)) *http.ServeMux {
	if mux == nil || validate == nil {
		return mux
	}

	mux.HandleFunc("/local/quest-state/backup/validate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreRestoreRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := validate(request.SrcDir)
		if err != nil {
			slog.Warn("local quest state store backup validation failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalQuestStateStoreRestoreEndpoint(mux *http.ServeMux, restore func(string) (any, error)) *http.ServeMux {
	if mux == nil || restore == nil {
		return mux
	}

	mux.HandleFunc("/local/quest-state/restore", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreRestoreRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := restore(request.SrcDir)
		if err != nil {
			slog.Warn("local quest state store restore failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalGroundItemStoreValidateEndpoint(mux *http.ServeMux, validate func() (any, error)) *http.ServeMux {
	if mux == nil || validate == nil {
		return mux
	}

	mux.HandleFunc("/local/ground-item-store/validate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		status, ok := requireEmptyLocalAccountStoreMutationBody(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := validate()
		if err != nil {
			slog.Warn("local ground item store validation failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalGroundItemStoreCrashTempCleanupEndpoint(mux *http.ServeMux, cleanup func() (any, error)) *http.ServeMux {
	if mux == nil || cleanup == nil {
		return mux
	}

	mux.HandleFunc("/local/ground-item-store/crash-temps/cleanup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		status, ok := requireEmptyLocalAccountStoreMutationBody(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := cleanup()
		if err != nil {
			slog.Warn("local ground item store crash temp cleanup failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalGroundItemStoreBackupEndpoint(mux *http.ServeMux, backup func(string) (any, error)) *http.ServeMux {
	if mux == nil || backup == nil {
		return mux
	}

	mux.HandleFunc("/local/ground-item-store/backup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreBackupRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := backup(request.DstDir)
		if err != nil {
			slog.Warn("local ground item store backup failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalGroundItemStoreBackupValidateEndpoint(mux *http.ServeMux, validate func(string) (any, error)) *http.ServeMux {
	if mux == nil || validate == nil {
		return mux
	}

	mux.HandleFunc("/local/ground-item-store/backup/validate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreRestoreRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := validate(request.SrcDir)
		if err != nil {
			slog.Warn("local ground item store backup validation failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalGroundItemStoreRestoreEndpoint(mux *http.ServeMux, restore func(string) (any, error)) *http.ServeMux {
	if mux == nil || restore == nil {
		return mux
	}

	mux.HandleFunc("/local/ground-item-store/restore", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreRestoreRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := restore(request.SrcDir)
		if err != nil {
			slog.Warn("local ground item store restore failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalSafeboxStoreValidateEndpoint(mux *http.ServeMux, validate func() (any, error)) *http.ServeMux {
	if mux == nil || validate == nil {
		return mux
	}

	mux.HandleFunc("/local/safebox-store/validate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		status, ok := requireEmptyLocalAccountStoreMutationBody(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := validate()
		if err != nil {
			slog.Warn("local safebox store validation failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalSafeboxStoreCrashTempCleanupEndpoint(mux *http.ServeMux, cleanup func() (any, error)) *http.ServeMux {
	if mux == nil || cleanup == nil {
		return mux
	}

	mux.HandleFunc("/local/safebox-store/crash-temps/cleanup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		status, ok := requireEmptyLocalAccountStoreMutationBody(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := cleanup()
		if err != nil {
			slog.Warn("local safebox store crash temp cleanup failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalSafeboxStoreBackupEndpoint(mux *http.ServeMux, backup func(string) (any, error)) *http.ServeMux {
	if mux == nil || backup == nil {
		return mux
	}

	mux.HandleFunc("/local/safebox-store/backup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreBackupRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := backup(request.DstDir)
		if err != nil {
			slog.Warn("local safebox store backup failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalSafeboxStoreBackupValidateEndpoint(mux *http.ServeMux, validate func(string) (any, error)) *http.ServeMux {
	if mux == nil || validate == nil {
		return mux
	}

	mux.HandleFunc("/local/safebox-store/backup/validate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreRestoreRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := validate(request.SrcDir)
		if err != nil {
			slog.Warn("local safebox store backup validation failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalSafeboxStoreRestoreEndpoint(mux *http.ServeMux, restore func(string) (any, error)) *http.ServeMux {
	if mux == nil || restore == nil {
		return mux
	}

	mux.HandleFunc("/local/safebox-store/restore", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreRestoreRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := restore(request.SrcDir)
		if err != nil {
			slog.Warn("local safebox store restore failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalItemTemplateStoreBackupEndpoint(mux *http.ServeMux, backup func(string) (any, error)) *http.ServeMux {
	if mux == nil || backup == nil {
		return mux
	}

	mux.HandleFunc("/local/item-templates/backup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreBackupRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := backup(request.DstDir)
		if err != nil {
			slog.Warn("local item template store backup failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalItemTemplateStoreBackupValidateEndpoint(mux *http.ServeMux, validate func(string) (any, error)) *http.ServeMux {
	if mux == nil || validate == nil {
		return mux
	}

	mux.HandleFunc("/local/item-templates/backup/validate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreRestoreRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := validate(request.SrcDir)
		if err != nil {
			slog.Warn("local item template store backup validation failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalItemTemplateStoreRestoreEndpoint(mux *http.ServeMux, restore func(string) (any, error)) *http.ServeMux {
	if mux == nil || restore == nil {
		return mux
	}

	mux.HandleFunc("/local/item-templates/restore", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreRestoreRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := restore(request.SrcDir)
		if err != nil {
			slog.Warn("local item template store restore failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalCubeRecipeStoreValidateEndpoint(mux *http.ServeMux, validate func() (any, error)) *http.ServeMux {
	if mux == nil || validate == nil {
		return mux
	}

	mux.HandleFunc("/local/cube-recipe-store/validate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		status, ok := requireEmptyLocalAccountStoreMutationBody(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := validate()
		if err != nil {
			slog.Warn("local cube recipe store validation failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalCubeRecipeStoreCrashTempCleanupEndpoint(mux *http.ServeMux, cleanup func() (any, error)) *http.ServeMux {
	if mux == nil || cleanup == nil {
		return mux
	}

	mux.HandleFunc("/local/cube-recipe-store/crash-temps/cleanup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		status, ok := requireEmptyLocalAccountStoreMutationBody(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := cleanup()
		if err != nil {
			slog.Warn("local cube recipe store crash temp cleanup failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalCubeRecipeStoreBackupEndpoint(mux *http.ServeMux, backup func(string) (any, error)) *http.ServeMux {
	if mux == nil || backup == nil {
		return mux
	}

	mux.HandleFunc("/local/cube-recipe-store/backup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreBackupRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := backup(request.DstDir)
		if err != nil {
			slog.Warn("local cube recipe store backup failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalCubeRecipeStoreBackupValidateEndpoint(mux *http.ServeMux, validate func(string) (any, error)) *http.ServeMux {
	if mux == nil || validate == nil {
		return mux
	}

	mux.HandleFunc("/local/cube-recipe-store/backup/validate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreRestoreRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := validate(request.SrcDir)
		if err != nil {
			slog.Warn("local cube recipe store backup validation failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalCubeRecipeStoreRestoreEndpoint(mux *http.ServeMux, restore func(string) (any, error)) *http.ServeMux {
	if mux == nil || restore == nil {
		return mux
	}

	mux.HandleFunc("/local/cube-recipe-store/restore", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreRestoreRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := restore(request.SrcDir)
		if err != nil {
			slog.Warn("local cube recipe store restore failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalAccountStoreBackupEndpoint(mux *http.ServeMux, backup func(string) (any, error)) *http.ServeMux {
	if mux == nil || backup == nil {
		return mux
	}

	mux.HandleFunc("/local/account-store/backup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreBackupRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := backup(request.DstDir)
		if err != nil {
			slog.Warn("local account store backup failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalAccountStoreBackupValidateEndpoint(mux *http.ServeMux, validate func(string) (any, error)) *http.ServeMux {
	if mux == nil || validate == nil {
		return mux
	}

	mux.HandleFunc("/local/account-store/backup/validate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreRestoreRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := validate(request.SrcDir)
		if err != nil {
			slog.Warn("local account store backup validation failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalAccountStoreRestoreEndpoint(mux *http.ServeMux, restore func(string) (any, error)) *http.ServeMux {
	if mux == nil || restore == nil {
		return mux
	}

	mux.HandleFunc("/local/account-store/restore", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreRestoreRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := restore(request.SrcDir)
		if err != nil {
			slog.Warn("local account store restore failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalLoginTicketStoreBackupEndpoint(mux *http.ServeMux, backup func(string) (any, error)) *http.ServeMux {
	if mux == nil || backup == nil {
		return mux
	}

	mux.HandleFunc("/local/login-tickets/backup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreBackupRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := backup(request.DstDir)
		if err != nil {
			slog.Warn("local login ticket store backup failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalLoginTicketStoreBackupValidateEndpoint(mux *http.ServeMux, validate func(string) (any, error)) *http.ServeMux {
	if mux == nil || validate == nil {
		return mux
	}

	mux.HandleFunc("/local/login-tickets/backup/validate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreRestoreRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := validate(request.SrcDir)
		if err != nil {
			slog.Warn("local login ticket store backup validation failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalLoginTicketStoreRestoreEndpoint(mux *http.ServeMux, restore func(string) (any, error)) *http.ServeMux {
	if mux == nil || restore == nil {
		return mux
	}

	mux.HandleFunc("/local/login-tickets/restore", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		request, status, ok := decodeLocalAccountStoreRestoreRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		summary, err := restore(request.SrcDir)
		if err != nil {
			slog.Warn("local login ticket store restore failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, summary, http.StatusOK)
	})
	return mux
}

func RegisterLocalRuntimeConfigEndpoint(mux *http.ServeMux, runtimeConfig func() any) *http.ServeMux {
	if mux == nil || runtimeConfig == nil {
		return mux
	}

	mux.HandleFunc("/local/shard-discovery", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		// Extract only the local identity from the same snapshot used by
		// runtime-config; never expose its persistence or database details.
		var snapshot struct {
			LocalChannelID uint8 `json:"local_channel_id"`
		}
		raw, err := json.Marshal(runtimeConfig())
		if err != nil || json.Unmarshal(raw, &snapshot) != nil || snapshot.LocalChannelID == 0 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(snapshot)
	})

	mux.HandleFunc("/local/runtime-config", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if err := json.NewEncoder(w).Encode(runtimeConfig()); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
		}
	})
	return mux
}

// RegisterLocalBuildInfoEndpoint exposes the process release identity on the
// shared ops mux. It is intentionally loopback-only and metadata-only.
func RegisterLocalBuildInfoEndpoint(mux *http.ServeMux, buildInfo func() buildinfo.Snapshot) *http.ServeMux {
	if mux == nil || buildInfo == nil {
		return mux
	}

	mux.HandleFunc("/local/build-info", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if err := json.NewEncoder(w).Encode(buildInfo()); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
		}
	})
	return mux
}

func RegisterLocalPersistenceStatusEndpoint(mux *http.ServeMux, persistenceStatus func() any) *http.ServeMux {
	if mux == nil || persistenceStatus == nil {
		return mux
	}

	mux.HandleFunc("/local/persistence/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if err := json.NewEncoder(w).Encode(persistenceStatus()); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
		}
	})
	return mux
}

type localSQLDriversResponse struct {
	Format  string   `json:"format"`
	Drivers []string `json:"drivers"`
}

// RegisterLocalSQLDriversEndpoint exposes metadata-only database/sql driver
// discovery to loopback callers. The callback must not open a database target.
// Stock gamed release binaries keep this list empty; sqlite remains opt-in
// sqlite_harness. The endpoint never registers a production driver and never
// silently cuts live FileStores over to SQL.
func RegisterLocalSQLDriversEndpoint(mux *http.ServeMux, drivers func() []string) *http.ServeMux {
	if mux == nil || drivers == nil {
		return mux
	}

	mux.HandleFunc("/local/db/drivers", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		linked := append([]string{}, drivers()...)
		sort.Strings(linked)
		writeLocalJSONMutationResponse(w, localSQLDriversResponse{
			Format:  "go-metin2-sql-drivers-v1",
			Drivers: linked,
		}, http.StatusOK)
	})
	return mux
}

// LocalDBMigrationReadOnlyPaths is the closed loopback migration ops set.
// Catalog, status, target-plan, ledger-snapshot, and offline snapshot planning
// stay metadata-only. Mutating apply/rollback are not on this list.
func LocalDBMigrationReadOnlyPaths() []string {
	return []string{
		LocalDBMigrationsCatalogPath,
		LocalDBMigrationsStatusPath,
		LocalDBMigrationsPlanPath,
		LocalDBMigrationsLedgerSnapshotPath,
		LocalDBMigrationsPlanFromLedgerSnapshotPath,
	}
}

// LocalDBMigrationMutatingPaths names the apply/rollback routes that shipped
// daemons deliberately do not register. Schema mutation stays on
// `metin2-migrate apply` (with `--allow-rollback` for down plans).
func LocalDBMigrationMutatingPaths() []string {
	return []string{
		LocalDBMigrationsApplyPath,
		LocalDBMigrationsRollbackPath,
	}
}

func RegisterLocalMigrationCatalogEndpoint(mux *http.ServeMux, migrationCatalog func() (dbmigrations.CatalogSummaryPayload, error)) *http.ServeMux {
	if mux == nil || migrationCatalog == nil {
		return mux
	}

	mux.HandleFunc(LocalDBMigrationsCatalogPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		catalog, err := migrationCatalog()
		if err != nil {
			slog.Warn("local migration catalog summary failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, catalog, http.StatusOK)
	})
	return mux
}

func RegisterLocalMigrationStatusEndpoint(mux *http.ServeMux, planMigrationStatus func() (dbmigrations.Plan, error)) *http.ServeMux {
	if mux == nil || planMigrationStatus == nil {
		return mux
	}

	mux.HandleFunc(LocalDBMigrationsStatusPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		plan, err := planMigrationStatus()
		if err != nil {
			slog.Warn("local migration status preflight failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, plan, http.StatusOK)
	})
	return mux
}

func RegisterLocalMigrationPlanEndpoint(mux *http.ServeMux, planMigrationTarget func(int) (dbmigrations.Plan, error)) *http.ServeMux {
	if mux == nil || planMigrationTarget == nil {
		return mux
	}

	mux.HandleFunc(LocalDBMigrationsPlanPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		target, ok := decodeLocalMigrationPlanTarget(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		plan, err := planMigrationTarget(target)
		if err != nil {
			slog.Warn("local migration target preflight failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, plan, http.StatusOK)
	})
	return mux
}

func RegisterLocalMigrationLedgerSnapshotEndpoint(mux *http.ServeMux, snapshotMigrationLedger func() (dbmigrations.LedgerSnapshot, error)) *http.ServeMux {
	if mux == nil || snapshotMigrationLedger == nil {
		return mux
	}

	mux.HandleFunc(LocalDBMigrationsLedgerSnapshotPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		snapshot, err := snapshotMigrationLedger()
		if err != nil {
			slog.Warn("local migration ledger snapshot failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, snapshot, http.StatusOK)
	})
	return mux
}

func RegisterLocalMigrationLedgerSnapshotPlanEndpoint(mux *http.ServeMux, planMigrationSnapshot func(dbmigrations.LedgerSnapshot, int) (dbmigrations.Plan, error)) *http.ServeMux {
	if mux == nil || planMigrationSnapshot == nil {
		return mux
	}

	mux.HandleFunc(LocalDBMigrationsPlanFromLedgerSnapshotPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		target, ok := decodeLocalMigrationPlanTarget(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, maxLocalMigrationLedgerSnapshotBodyBytes+1))
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if len(raw) > maxLocalMigrationLedgerSnapshotBodyBytes {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		entries, err := dbmigrations.ReadJSONLedgerSnapshot(bytes.NewReader(raw))
		if err != nil {
			slog.Warn("local migration ledger snapshot decode failed", "err", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		plan, err := planMigrationSnapshot(dbmigrations.LedgerSnapshot{Format: dbmigrations.LedgerSnapshotFormat, Entries: entries}, target)
		if err != nil {
			slog.Warn("local migration snapshot target preflight failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, plan, http.StatusOK)
	})
	return mux
}

func RegisterLocalAccountCharacterRosterExportEndpoint(mux *http.ServeMux, exportRoster func() (accountstore.AccountCharacterRosterExport, error)) *http.ServeMux {
	if mux == nil || exportRoster == nil {
		return mux
	}

	mux.HandleFunc("/local/account-store/exports/account-character-roster", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		export, err := exportRoster()
		if err != nil {
			slog.Warn("local account/character roster export failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, export, http.StatusOK)
	})
	return mux
}

func RegisterLocalCharacterItemStateExportEndpoint(mux *http.ServeMux, exportItemState func() (accountstore.CharacterItemStateExport, error)) *http.ServeMux {
	if mux == nil || exportItemState == nil {
		return mux
	}

	mux.HandleFunc("/local/account-store/exports/character-item-state", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		export, err := exportItemState()
		if err != nil {
			slog.Warn("local character item-state export failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, export, http.StatusOK)
	})
	return mux
}

func RegisterLocalCharacterPointStateExportEndpoint(mux *http.ServeMux, exportPointState func() (accountstore.CharacterPointStateExport, error)) *http.ServeMux {
	if mux == nil || exportPointState == nil {
		return mux
	}

	mux.HandleFunc("/local/account-store/exports/character-point-state", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		export, err := exportPointState()
		if err != nil {
			slog.Warn("local character point-state export failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, export, http.StatusOK)
	})
	return mux
}

// RegisterLocalCharacterItemStateQuarantineEndpoint exposes a loopback-only
// POST quarantine/preflight for retained 0003 character item-state exports.
// It validates and canonicalizes the payload without opening a database or
// mutating account snapshots.
func RegisterLocalCharacterItemStateQuarantineEndpoint(mux *http.ServeMux) *http.ServeMux {
	if mux == nil {
		return mux
	}

	mux.HandleFunc("/local/account-store/exports/character-item-state/quarantine", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		export, status, ok := decodeLocalCharacterItemStateExportRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		quarantined, summary, err := accountstore.QuarantineCharacterItemStateExport(export)
		if err != nil {
			slog.Warn("local character item-state quarantine failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, accountstore.CharacterItemStateQuarantineResult{
			Summary: summary,
			Export:  quarantined,
		}, http.StatusOK)
	})
	return mux
}

// RegisterLocalCharacterPointStateQuarantineEndpoint exposes a loopback-only
// POST quarantine/preflight for retained 0011 character point-state exports.
// It validates and canonicalizes the payload without opening a database or
// mutating account snapshots.
func RegisterLocalCharacterPointStateQuarantineEndpoint(mux *http.ServeMux) *http.ServeMux {
	if mux == nil {
		return mux
	}

	mux.HandleFunc("/local/account-store/exports/character-point-state/quarantine", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		export, status, ok := decodeLocalCharacterPointStateExportRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		quarantined, summary, err := accountstore.QuarantineCharacterPointStateExport(export)
		if err != nil {
			slog.Warn("local character point-state quarantine failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, accountstore.CharacterPointStateQuarantineResult{
			Summary: summary,
			Export:  quarantined,
		}, http.StatusOK)
	})
	return mux
}

func RegisterLocalCharacterMyShopUnitPricesExportEndpoint(mux *http.ServeMux, exportMyShopUnitPrices func() (accountstore.CharacterMyShopUnitPricesExport, error)) *http.ServeMux {
	if mux == nil || exportMyShopUnitPrices == nil {
		return mux
	}

	mux.HandleFunc("/local/account-store/exports/character-myshop-unit-prices", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		export, err := exportMyShopUnitPrices()
		if err != nil {
			slog.Warn("local character myshop unit-prices export failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, export, http.StatusOK)
	})
	return mux
}

// RegisterLocalCharacterMyShopUnitPricesQuarantineEndpoint exposes a loopback-only
// POST quarantine/preflight for retained 0023 character myshop unit-prices exports.
// It validates and canonicalizes the payload without opening a database or
// mutating account snapshots.
func RegisterLocalCharacterMyShopUnitPricesQuarantineEndpoint(mux *http.ServeMux) *http.ServeMux {
	if mux == nil {
		return mux
	}

	mux.HandleFunc("/local/account-store/exports/character-myshop-unit-prices/quarantine", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		export, status, ok := decodeLocalCharacterMyShopUnitPricesExportRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		quarantined, summary, err := accountstore.QuarantineCharacterMyShopUnitPricesExport(export)
		if err != nil {
			slog.Warn("local character myshop unit-prices quarantine failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, accountstore.CharacterMyShopUnitPricesQuarantineResult{
			Summary: summary,
			Export:  quarantined,
		}, http.StatusOK)
	})
	return mux
}

// RegisterLocalAccountCharacterRosterQuarantineEndpoint exposes a loopback-only
// POST quarantine/preflight for retained 0002 account/character roster exports.
// It validates and canonicalizes the payload without opening a database or
// mutating account snapshots.
func RegisterLocalAccountCharacterRosterQuarantineEndpoint(mux *http.ServeMux) *http.ServeMux {
	if mux == nil {
		return mux
	}

	mux.HandleFunc("/local/account-store/exports/account-character-roster/quarantine", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		export, status, ok := decodeLocalAccountCharacterRosterExportRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		quarantined, summary, err := accountstore.QuarantineAccountCharacterRosterExport(export)
		if err != nil {
			slog.Warn("local account character roster quarantine failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, accountstore.AccountCharacterRosterQuarantineResult{
			Summary: summary,
			Export:  quarantined,
		}, http.StatusOK)
	})
	return mux
}

func RegisterLocalAuthLoginTicketHandoffExportEndpoint(mux *http.ServeMux, exportTickets func() (loginticket.AuthLoginTicketHandoffExport, error)) *http.ServeMux {
	if mux == nil || exportTickets == nil {
		return mux
	}

	mux.HandleFunc("/local/login-tickets/exports/auth-login-ticket-handoff", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		export, err := exportTickets()
		if err != nil {
			slog.Warn("local auth login-ticket handoff export failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, export, http.StatusOK)
	})
	return mux
}

// RegisterLocalAuthLoginTicketHandoffQuarantineEndpoint exposes a loopback-only
// POST quarantine/preflight for retained 0007 auth login-ticket handoff exports.
// It validates and canonicalizes the payload without opening a database,
// writing login-ticket snapshots, or consuming tickets.
func RegisterLocalAuthLoginTicketHandoffQuarantineEndpoint(mux *http.ServeMux) *http.ServeMux {
	if mux == nil {
		return mux
	}

	mux.HandleFunc("/local/login-tickets/exports/auth-login-ticket-handoff/quarantine", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		export, status, ok := decodeLocalAuthLoginTicketHandoffExportRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		quarantined, summary, err := loginticket.QuarantineAuthLoginTicketHandoffExport(export)
		if err != nil {
			slog.Warn("local auth login-ticket handoff quarantine failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, loginticket.AuthLoginTicketHandoffQuarantineResult{
			Summary: summary,
			Export:  quarantined,
		}, http.StatusOK)
	})
	return mux
}

// RegisterLocalCharacterQuestStateQuarantineEndpoint exposes a loopback-only
// POST quarantine/preflight for retained 0004 character quest-state exports.
// It validates and canonicalizes the payload without opening a database or
// mutating quest-state snapshots.
func RegisterLocalCharacterQuestStateQuarantineEndpoint(mux *http.ServeMux) *http.ServeMux {
	if mux == nil {
		return mux
	}

	mux.HandleFunc("/local/quest-state/exports/character-quest-state/quarantine", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		export, status, ok := decodeLocalCharacterQuestStateExportRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		quarantined, summary, err := queststate.QuarantineCharacterQuestStateExport(export)
		if err != nil {
			slog.Warn("local character quest-state quarantine failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, queststate.CharacterQuestStateQuarantineResult{
			Summary: summary,
			Export:  quarantined,
		}, http.StatusOK)
	})
	return mux
}

func RegisterLocalCharacterQuestStateExportEndpoint(mux *http.ServeMux, exportQuestState func() (queststate.CharacterQuestStateExport, error)) *http.ServeMux {
	if mux == nil || exportQuestState == nil {
		return mux
	}

	mux.HandleFunc("/local/quest-state/exports/character-quest-state", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		export, err := exportQuestState()
		if err != nil {
			slog.Warn("local character quest-state export failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, export, http.StatusOK)
	})
	return mux
}

// RegisterLocalCharacterSafeboxStateQuarantineEndpoint exposes a loopback-only
// POST quarantine/preflight for retained 0015 character safebox-money exports.
// It validates and canonicalizes the payload without opening a database or
// mutating safebox snapshots.
func RegisterLocalCharacterSafeboxStateQuarantineEndpoint(mux *http.ServeMux) *http.ServeMux {
	if mux == nil {
		return mux
	}

	mux.HandleFunc("/local/safebox-store/exports/character-safebox-state/quarantine", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		export, status, ok := decodeLocalCharacterSafeboxStateExportRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		quarantined, summary, err := safeboxstore.QuarantineCharacterSafeboxStateExport(export)
		if err != nil {
			slog.Warn("local character safebox-state quarantine failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, safeboxstore.CharacterSafeboxStateQuarantineResult{
			Summary: summary,
			Export:  quarantined,
		}, http.StatusOK)
	})
	return mux
}

func RegisterLocalCharacterSafeboxStateExportEndpoint(mux *http.ServeMux, exportSafeboxState func() (safeboxstore.CharacterSafeboxStateExport, error)) *http.ServeMux {
	if mux == nil || exportSafeboxState == nil {
		return mux
	}

	mux.HandleFunc("/local/safebox-store/exports/character-safebox-state", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		export, err := exportSafeboxState()
		if err != nil {
			slog.Warn("local character safebox-state export failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, export, http.StatusOK)
	})
	return mux
}

func RegisterLocalItemTemplateStateExportEndpoint(mux *http.ServeMux, exportItemTemplates func() (itemstore.ItemTemplateStateExport, error)) *http.ServeMux {
	if mux == nil || exportItemTemplates == nil {
		return mux
	}

	mux.HandleFunc("/local/item-templates/exports/item-template-state", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		export, err := exportItemTemplates()
		if err != nil {
			slog.Warn("local item-template-state export failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, export, http.StatusOK)
	})
	return mux
}

// RegisterLocalItemTemplateStateQuarantineEndpoint exposes a loopback-only
// POST quarantine/preflight for retained 0009 item-template-state exports.
// It validates and canonicalizes the payload without opening a database or
// mutating item-template snapshots.
func RegisterLocalItemTemplateStateQuarantineEndpoint(mux *http.ServeMux) *http.ServeMux {
	if mux == nil {
		return mux
	}

	mux.HandleFunc("/local/item-templates/exports/item-template-state/quarantine", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		export, status, ok := decodeLocalItemTemplateStateExportRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		quarantined, summary, err := itemstore.QuarantineItemTemplateStateExport(export)
		if err != nil {
			slog.Warn("local item-template-state quarantine failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, itemstore.ItemTemplateStateQuarantineResult{
			Summary: summary,
			Export:  quarantined,
		}, http.StatusOK)
	})
	return mux
}

func RegisterLocalStaticActorContentStateExportEndpoint(mux *http.ServeMux, exportContentState func() (staticstore.StaticActorContentStateExport, error)) *http.ServeMux {
	if mux == nil || exportContentState == nil {
		return mux
	}

	mux.HandleFunc("GET /local/static-actors/exports/static-actor-content-state", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		export, err := exportContentState()
		if err != nil {
			slog.Warn("local static actor content-state export failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, export, http.StatusOK)
	})
	return mux
}

// RegisterLocalStaticActorContentStateQuarantineEndpoint exposes loopback-only
// POST /local/static-actors/exports/static-actor-content-state/quarantine for
// validating retained 0008 migration-shaped static-actor content-state exports
// without opening a database or mutating authored JSON stores.
func RegisterLocalStaticActorContentStateQuarantineEndpoint(mux *http.ServeMux) *http.ServeMux {
	if mux == nil {
		return mux
	}

	mux.HandleFunc("/local/static-actors/exports/static-actor-content-state/quarantine", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		export, status, ok := decodeLocalStaticActorContentStateExportRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		quarantined, summary, err := staticstore.QuarantineStaticActorContentStateExport(export)
		if err != nil {
			slog.Warn("local static actor content-state quarantine failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, staticstore.StaticActorContentStateQuarantineResult{
			Summary: summary,
			Export:  quarantined,
		}, http.StatusOK)
	})
	return mux
}

func RegisterLocalBootstrapGroundItemStateExportEndpoint(mux *http.ServeMux, exportGroundItems func() (worldruntime.BootstrapGroundItemStateExport, error)) *http.ServeMux {
	if mux == nil || exportGroundItems == nil {
		return mux
	}

	mux.HandleFunc("GET /local/ground-items/exports/bootstrap-ground-item-state", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		export, err := exportGroundItems()
		if err != nil {
			slog.Warn("local bootstrap ground-item-state export failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, export, http.StatusOK)
	})
	return mux
}

// RegisterLocalBootstrapGroundItemStateQuarantineEndpoint exposes loopback-only
// POST /local/ground-items/exports/bootstrap-ground-item-state/quarantine for
// validating retained 0010 migration-shaped bootstrap ground-item-state exports
// without opening a database or mutating live ground handles.
func RegisterLocalBootstrapGroundItemStateQuarantineEndpoint(mux *http.ServeMux) *http.ServeMux {
	if mux == nil {
		return mux
	}

	mux.HandleFunc("/local/ground-items/exports/bootstrap-ground-item-state/quarantine", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		export, status, ok := decodeLocalBootstrapGroundItemStateExportRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		quarantined, summary, err := worldruntime.QuarantineBootstrapGroundItemStateExport(export)
		if err != nil {
			slog.Warn("local bootstrap ground-item-state quarantine failed", "err", err)
			w.WriteHeader(http.StatusConflict)
			return
		}
		writeLocalJSONMutationResponse(w, worldruntime.BootstrapGroundItemStateQuarantineResult{
			Summary: summary,
			Export:  quarantined,
		}, http.StatusOK)
	})
	return mux
}

func decodeLocalMigrationPlanTarget(r *http.Request) (int, bool) {
	rawTargets := r.URL.Query()["target_version"]
	if len(rawTargets) != 1 {
		return 0, false
	}
	target, err := strconv.Atoi(strings.TrimSpace(rawTargets[0]))
	if err != nil {
		return 0, false
	}
	return target, true
}

func RegisterLocalStaticActorRespawnsEndpoint(mux *http.ServeMux, staticActorRespawns func() any) *http.ServeMux {
	if mux == nil || staticActorRespawns == nil {
		return mux
	}

	mux.HandleFunc("/local/static-actor-respawns", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if err := json.NewEncoder(w).Encode(staticActorRespawns()); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
		}
	})
	return mux
}

func RegisterLocalStaticActorRespawnEndpoint(mux *http.ServeMux, staticActorRespawn func(uint64) (any, bool)) *http.ServeMux {
	if mux == nil || staticActorRespawn == nil {
		return mux
	}

	mux.HandleFunc("GET /local/static-actor-respawns/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		entityID, ok := decodeLocalStaticActorRespawnEntityID(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		respawn, ok := staticActorRespawn(entityID)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, respawn, http.StatusOK)
	})
	return mux
}

func RegisterLocalSpawnGroupReturnStepsEndpoint(mux *http.ServeMux, spawnGroupReturnSteps func() any) *http.ServeMux {
	if mux == nil || spawnGroupReturnSteps == nil {
		return mux
	}

	mux.HandleFunc("/local/spawn-group-return-steps", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if err := json.NewEncoder(w).Encode(spawnGroupReturnSteps()); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
		}
	})
	return mux
}

func RegisterLocalSpawnGroupReturnStepSnapshotEndpoint(mux *http.ServeMux, spawnGroupReturnStep func(uint64) (any, bool)) *http.ServeMux {
	if mux == nil || spawnGroupReturnStep == nil {
		return mux
	}

	mux.HandleFunc("GET /local/spawn-group-return-steps/{entity_id}", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		entityID, ok := decodeLocalSpawnGroupReturnStepSnapshotEntityID(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, ok := spawnGroupReturnStep(entityID)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalSpawnGroupChaseStepsEndpoint(mux *http.ServeMux, spawnGroupChaseSteps func() any) *http.ServeMux {
	if mux == nil || spawnGroupChaseSteps == nil {
		return mux
	}

	mux.HandleFunc("/local/spawn-group-chase-steps", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if err := json.NewEncoder(w).Encode(spawnGroupChaseSteps()); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
		}
	})
	return mux
}

func RegisterLocalSpawnGroupChaseStepSnapshotEndpoint(mux *http.ServeMux, spawnGroupChaseStep func(uint64) (any, bool)) *http.ServeMux {
	if mux == nil || spawnGroupChaseStep == nil {
		return mux
	}

	mux.HandleFunc("GET /local/spawn-group-chase-steps/{entity_id}", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		entityID, ok := decodeLocalSpawnGroupChaseStepSnapshotEntityID(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, ok := spawnGroupChaseStep(entityID)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalSpawnGroupHomewardStepsEndpoint(mux *http.ServeMux, spawnGroupHomewardSteps func() any) *http.ServeMux {
	if mux == nil || spawnGroupHomewardSteps == nil {
		return mux
	}

	mux.HandleFunc("/local/spawn-group-homeward-steps", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if err := json.NewEncoder(w).Encode(spawnGroupHomewardSteps()); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
		}
	})
	return mux
}

func RegisterLocalSpawnGroupHomewardStepSnapshotEndpoint(mux *http.ServeMux, spawnGroupHomewardStep func(uint64) (any, bool)) *http.ServeMux {
	if mux == nil || spawnGroupHomewardStep == nil {
		return mux
	}

	mux.HandleFunc("GET /local/spawn-group-homeward-steps/{entity_id}", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		entityID, ok := decodeLocalSpawnGroupHomewardStepSnapshotEntityID(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, ok := spawnGroupHomewardStep(entityID)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalSpawnGroupsEndpoint(mux *http.ServeMux, spawnGroups func() any) *http.ServeMux {
	if mux == nil || spawnGroups == nil {
		return mux
	}

	mux.HandleFunc("/local/spawn-groups", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if err := json.NewEncoder(w).Encode(spawnGroups()); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
		}
	})
	return mux
}

// RegisterLocalSpawnGroupLookupEndpoints mounts the three lookup shapes under a
// single GET subtree. Separate ServeMux registrations for by-ref/ and
// {entity_id}/leash overlap at by-ref/leash and panic at gamed startup.
func RegisterLocalSpawnGroupLookupEndpoints(mux *http.ServeMux, spawnGroup func(uint64) (any, bool), spawnGroupByRef func(string) (any, bool), spawnGroupLeash func(uint64, int32) (any, bool)) *http.ServeMux {
	if mux == nil || spawnGroup == nil || spawnGroupByRef == nil || spawnGroupLeash == nil {
		return mux
	}
	mux.HandleFunc("GET /local/spawn-groups/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		// Decode segments independently, so %2F never becomes a separator,
		// while ordinary escaped characters retain ServeMux's segment behavior.
		escaped := strings.TrimPrefix(r.URL.EscapedPath(), "/local/spawn-groups/")
		parts := strings.Split(escaped, "/")
		for i, part := range parts {
			decoded, err := url.PathUnescape(part)
			if err != nil || strings.Contains(decoded, "/") {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			parts[i] = decoded
		}
		path := strings.Join(parts, "/")
		var value any
		var found bool
		switch {
		case strings.HasPrefix(path, "by-ref/"):
			ref, ok := decodeLocalSpawnGroupRef(r)
			if !ok {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			value, found = spawnGroupByRef(ref)
		case strings.HasSuffix(path, "/leash"):
			parts := strings.Split(path, "/")
			if len(parts) != 2 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			entityID, ok := decodeLocalPositiveUint64PathComponent(parts[0])
			if !ok {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			radius, ok := decodeLocalSpawnGroupLeashRadius(r)
			if !ok {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			value, found = spawnGroupLeash(entityID, radius)
		default:
			entityID, ok := decodeLocalSpawnGroupEntityID(r)
			if !ok {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			value, found = spawnGroup(entityID)
		}
		if !found {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalSpawnGroupEndpoint(mux *http.ServeMux, spawnGroup func(uint64) (any, bool)) *http.ServeMux {
	if mux == nil || spawnGroup == nil {
		return mux
	}
	mux.HandleFunc("GET /local/spawn-groups/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		entityID, ok := decodeLocalSpawnGroupEntityID(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, ok := spawnGroup(entityID)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalSpawnGroupByRefEndpoint(mux *http.ServeMux, spawnGroupByRef func(string) (any, bool)) *http.ServeMux {
	if mux == nil || spawnGroupByRef == nil {
		return mux
	}
	mux.HandleFunc("GET /local/spawn-groups/by-ref/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		ref, ok := decodeLocalSpawnGroupRef(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, ok := spawnGroupByRef(ref)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalSpawnGroupLeashEndpoint(mux *http.ServeMux, spawnGroupLeash func(uint64, int32) (any, bool)) *http.ServeMux {
	if mux == nil || spawnGroupLeash == nil {
		return mux
	}
	mux.HandleFunc("GET /local/spawn-groups/{entity_id}/leash", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		entityID, radius, ok := decodeLocalSpawnGroupLeashRequest(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, ok := spawnGroupLeash(entityID, radius)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalSpawnGroupReturnHomeEndpoint(mux *http.ServeMux, returnSpawnGroupHome func(uint64) (any, bool)) *http.ServeMux {
	if mux == nil || returnSpawnGroupHome == nil {
		return mux
	}
	mux.HandleFunc("POST /local/spawn-groups/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		entityID, ok := decodeLocalSpawnGroupReturnHomeEntityID(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, ok := returnSpawnGroupHome(entityID)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalSpawnGroupReturnStepEndpoint(mux *http.ServeMux, stepSpawnGroupReturnHome func(uint64, int32) (any, bool)) *http.ServeMux {
	if mux == nil || stepSpawnGroupReturnHome == nil {
		return mux
	}
	mux.HandleFunc("POST /local/spawn-groups/{entity_id}/return-step", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		entityID, maxStep, ok := decodeLocalSpawnGroupReturnStepRequest(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, ok := stepSpawnGroupReturnHome(entityID, maxStep)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalSpawnGroupHomewardStepEndpoint(mux *http.ServeMux, stepSpawnGroupHomeward func(uint64, int32) (any, bool)) *http.ServeMux {
	if mux == nil || stepSpawnGroupHomeward == nil {
		return mux
	}
	mux.HandleFunc("POST /local/spawn-groups/{entity_id}/homeward-step", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		entityID, maxStep, ok := decodeLocalSpawnGroupHomewardStepRequest(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, ok := stepSpawnGroupHomeward(entityID, maxStep)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalGroundItemsEndpoint(mux *http.ServeMux, groundItems func() any) *http.ServeMux {
	if mux == nil || groundItems == nil {
		return mux
	}

	mux.HandleFunc("/local/ground-items", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if err := json.NewEncoder(w).Encode(groundItems()); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
		}
	})
	return mux
}

func RegisterLocalGroundItemEndpoint(mux *http.ServeMux, groundItem func(uint32) (any, bool)) *http.ServeMux {
	if mux == nil || groundItem == nil {
		return mux
	}
	// Match one VID only: a GET subtree conflicts with the method-agnostic
	// quarantine export route beneath /local/ground-items/ at startup.
	mux.HandleFunc("GET /local/ground-items/{vid}", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		vid, ok := decodeLocalGroundItemVID(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, ok := groundItem(vid)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalMapOccupancyEndpoint(mux *http.ServeMux, mapOccupancy func(uint32) (any, bool)) *http.ServeMux {
	if mux == nil || mapOccupancy == nil {
		return mux
	}
	handler := func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mapIndex, ok := decodeLocalMapIndex(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, ok := mapOccupancy(mapIndex)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	}
	mux.HandleFunc("GET /local/maps/{map_index}", handler)
	mux.HandleFunc("GET /local/maps/", handler)
	return mux
}

func RegisterLocalMapStaticActorsEndpoint(mux *http.ServeMux, staticActorsForMap func(uint32) (any, bool)) *http.ServeMux {
	if mux == nil || staticActorsForMap == nil {
		return mux
	}
	mux.HandleFunc("GET /local/maps/{map_index}/static-actors", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mapIndex, ok := decodeLocalMapScopedListIndex(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, ok := staticActorsForMap(mapIndex)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalMapSpawnGroupsEndpoint(mux *http.ServeMux, spawnGroupsForMap func(uint32) (any, bool)) *http.ServeMux {
	if mux == nil || spawnGroupsForMap == nil {
		return mux
	}
	mux.HandleFunc("GET /local/maps/{map_index}/spawn-groups", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mapIndex, ok := decodeLocalMapScopedListIndex(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, ok := spawnGroupsForMap(mapIndex)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalMapSpawnGroupLeashesEndpoint(mux *http.ServeMux, spawnGroupLeashesForMap func(uint32, int32) (any, bool)) *http.ServeMux {
	if mux == nil || spawnGroupLeashesForMap == nil {
		return mux
	}
	mux.HandleFunc("GET /local/maps/{map_index}/spawn-group-leashes", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mapIndex, radius, ok := decodeLocalMapSpawnGroupLeashesRequest(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, ok := spawnGroupLeashesForMap(mapIndex, radius)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalMapStaticActorRespawnsEndpoint(mux *http.ServeMux, staticActorRespawnsForMap func(uint32) (any, bool)) *http.ServeMux {
	if mux == nil || staticActorRespawnsForMap == nil {
		return mux
	}
	mux.HandleFunc("GET /local/maps/{map_index}/static-actor-respawns", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mapIndex, ok := decodeLocalMapScopedListIndex(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, ok := staticActorRespawnsForMap(mapIndex)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalMapSpawnGroupReturnStepsEndpoint(mux *http.ServeMux, spawnGroupReturnStepsForMap func(uint32) (any, bool)) *http.ServeMux {
	if mux == nil || spawnGroupReturnStepsForMap == nil {
		return mux
	}
	mux.HandleFunc("GET /local/maps/{map_index}/spawn-group-return-steps", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mapIndex, ok := decodeLocalMapScopedListIndex(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, ok := spawnGroupReturnStepsForMap(mapIndex)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalMapSpawnGroupChaseStepsEndpoint(mux *http.ServeMux, spawnGroupChaseStepsForMap func(uint32) (any, bool)) *http.ServeMux {
	if mux == nil || spawnGroupChaseStepsForMap == nil {
		return mux
	}
	mux.HandleFunc("GET /local/maps/{map_index}/spawn-group-chase-steps", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mapIndex, ok := decodeLocalMapScopedListIndex(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, ok := spawnGroupChaseStepsForMap(mapIndex)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalMapSpawnGroupHomewardStepsEndpoint(mux *http.ServeMux, spawnGroupHomewardStepsForMap func(uint32) (any, bool)) *http.ServeMux {
	if mux == nil || spawnGroupHomewardStepsForMap == nil {
		return mux
	}
	mux.HandleFunc("GET /local/maps/{map_index}/spawn-group-homeward-steps", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mapIndex, ok := decodeLocalMapScopedListIndex(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, ok := spawnGroupHomewardStepsForMap(mapIndex)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalMapGroundItemsEndpoint(mux *http.ServeMux, groundItemsForMap func(uint32) (any, bool)) *http.ServeMux {
	if mux == nil || groundItemsForMap == nil {
		return mux
	}
	mux.HandleFunc("GET /local/maps/{map_index}/ground-items", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mapIndex, ok := decodeLocalMapScopedListIndex(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, ok := groundItemsForMap(mapIndex)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalMapCombatTargetsEndpoint(mux *http.ServeMux, combatTargetsForMap func(uint32) (any, bool)) *http.ServeMux {
	if mux == nil || combatTargetsForMap == nil {
		return mux
	}
	mux.HandleFunc("GET /local/maps/{map_index}/combat-targets", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mapIndex, ok := decodeLocalMapScopedListIndex(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, ok := combatTargetsForMap(mapIndex)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalInventoryEndpoint(mux *http.ServeMux, inventorySnapshot func(string) (any, bool)) *http.ServeMux {
	return registerLocalNamedSnapshotEndpoint(mux, "GET /local/inventory/", "/local/inventory/", inventorySnapshot)
}

func RegisterLocalEquipmentEndpoint(mux *http.ServeMux, equipmentSnapshot func(string) (any, bool)) *http.ServeMux {
	return registerLocalNamedSnapshotEndpoint(mux, "GET /local/equipment/", "/local/equipment/", equipmentSnapshot)
}

func RegisterLocalCurrencyEndpoint(mux *http.ServeMux, currencySnapshot func(string) (any, bool)) *http.ServeMux {
	return registerLocalNamedSnapshotEndpoint(mux, "GET /local/currency/", "/local/currency/", currencySnapshot)
}

func RegisterLocalQuickslotsEndpoint(mux *http.ServeMux, quickslotsSnapshot func(string) (any, bool)) *http.ServeMux {
	return registerLocalNamedSnapshotEndpoint(mux, "GET /local/quickslots/", "/local/quickslots/", quickslotsSnapshot)
}

func RegisterLocalConnectedCharacterEndpoint(mux *http.ServeMux, connectedCharacterSnapshot func(string) (any, bool)) *http.ServeMux {
	return registerLocalNamedSnapshotEndpoint(mux, "GET /local/players/", "/local/players/", connectedCharacterSnapshot)
}

func RegisterLocalCombatTargetEndpoint(mux *http.ServeMux, combatTargetSnapshot func(string) (any, bool)) *http.ServeMux {
	return registerLocalNamedSnapshotEndpoint(mux, "GET /local/combat-target/", "/local/combat-target/", combatTargetSnapshot)
}

func RegisterLocalCharacterVisibilityEndpoint(mux *http.ServeMux, characterVisibilitySnapshot func(string) (any, bool)) *http.ServeMux {
	return registerLocalNamedSnapshotEndpoint(mux, "GET /local/visibility/", "/local/visibility/", characterVisibilitySnapshot)
}

func RegisterLocalCharacterInteractionVisibilityEndpoint(mux *http.ServeMux, characterInteractionVisibilitySnapshot func(string) (any, bool)) *http.ServeMux {
	return registerLocalNamedSnapshotEndpoint(mux, "GET /local/interaction-visibility/", "/local/interaction-visibility/", characterInteractionVisibilitySnapshot)
}

func RegisterLocalCombatTargetsEndpoint(mux *http.ServeMux, combatTargetSnapshots func() any) *http.ServeMux {
	if mux == nil || combatTargetSnapshots == nil {
		return mux
	}
	mux.HandleFunc("/local/combat-targets", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if err := json.NewEncoder(w).Encode(combatTargetSnapshots()); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
		}
	})
	return mux
}

func registerLocalNamedSnapshotEndpoint(mux *http.ServeMux, pattern string, prefix string, snapshot func(string) (any, bool)) *http.ServeMux {
	if mux == nil || snapshot == nil {
		return mux
	}
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		name, ok := decodeLocalCharacterName(r, prefix)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		value, ok := snapshot(name)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, value, http.StatusOK)
	})
	return mux
}

func RegisterLocalStaticActorEndpoints(mux *http.ServeMux, staticActors func() any, registerStaticActor func(string, uint32, int32, int32, uint32, string, string, string) (any, bool)) *http.ServeMux {
	if mux == nil || (staticActors == nil && registerStaticActor == nil) {
		return mux
	}

	mux.HandleFunc("/local/static-actors", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			if staticActors == nil {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			if !isLoopbackRemoteAddr(r.RemoteAddr) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			if err := json.NewEncoder(w).Encode(staticActors()); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
			}
		case http.MethodPost:
			if registerStaticActor == nil {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			if !isLoopbackRemoteAddr(r.RemoteAddr) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			request, ok := decodeLocalStaticActorRequest(r)
			if !ok {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			actor, ok := registerStaticActor(request.Name, request.MapIndex, request.X, request.Y, request.RaceNum, request.InteractionKind, request.InteractionRef, request.CombatProfile)
			if !ok {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			if err := json.NewEncoder(w).Encode(actor); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
			}
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	return mux
}

// RegisterLocalStaticActorLookupAndMutationEndpoints uses a single subtree
// because Go ServeMux rejects method-specific subtrees overlapping the
// method-agnostic static-actor backup and restore routes.
func RegisterLocalStaticActorLookupAndMutationEndpoints(mux *http.ServeMux, staticActor func(uint64) (any, bool), removeStaticActor func(uint64) (any, bool), updateStaticActor func(uint64, string, uint32, int32, int32, uint32, string, string, string) (any, bool)) *http.ServeMux {
	if mux == nil || staticActor == nil || removeStaticActor == nil || updateStaticActor == nil {
		return mux
	}
	mux.HandleFunc("/local/static-actors/", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodDelete, http.MethodPatch, http.MethodPut:
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		entityID, ok := decodeLocalStaticActorEntityID(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			value, found := staticActor(entityID)
			if !found {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			writeLocalJSONMutationResponse(w, value, http.StatusOK)
		case http.MethodDelete:
			value, found := removeStaticActor(entityID)
			if !found {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			if err := json.NewEncoder(w).Encode(value); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
			}
		case http.MethodPatch, http.MethodPut:
			request, ok := decodeLocalStaticActorRequest(r)
			if !ok {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			value, found := updateStaticActor(entityID, request.Name, request.MapIndex, request.X, request.Y, request.RaceNum, request.InteractionKind, request.InteractionRef, request.CombatProfile)
			if !found {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			if err := json.NewEncoder(w).Encode(value); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
			}
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	return mux
}

func RegisterLocalStaticActorEndpoint(mux *http.ServeMux, staticActor func(uint64) (any, bool)) *http.ServeMux {
	if mux == nil || staticActor == nil {
		return mux
	}

	mux.HandleFunc("GET /local/static-actors/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		entityID, ok := decodeLocalStaticActorEntityID(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		actor, ok := staticActor(entityID)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, actor, http.StatusOK)
	})
	return mux
}

func RegisterLocalStaticActorDeleteEndpoint(mux *http.ServeMux, removeStaticActor func(uint64) (any, bool)) *http.ServeMux {
	if mux == nil || removeStaticActor == nil {
		return mux
	}

	mux.HandleFunc("DELETE /local/static-actors/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		entityID, ok := decodeLocalStaticActorEntityID(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		actor, ok := removeStaticActor(entityID)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if err := json.NewEncoder(w).Encode(actor); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
		}
	})
	return mux
}

func RegisterLocalStaticActorUpdateEndpoint(mux *http.ServeMux, updateStaticActor func(uint64, string, uint32, int32, int32, uint32, string, string, string) (any, bool)) *http.ServeMux {
	if mux == nil || updateStaticActor == nil {
		return mux
	}

	handler := func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		entityID, ok := decodeLocalStaticActorEntityID(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		request, ok := decodeLocalStaticActorRequest(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		actor, ok := updateStaticActor(entityID, request.Name, request.MapIndex, request.X, request.Y, request.RaceNum, request.InteractionKind, request.InteractionRef, request.CombatProfile)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if err := json.NewEncoder(w).Encode(actor); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
		}
	}
	mux.HandleFunc("PATCH /local/static-actors/", handler)
	mux.HandleFunc("PUT /local/static-actors/", handler)
	return mux
}

func RegisterLocalStaticActorCombatProfileEndpoint(mux *http.ServeMux) *http.ServeMux {
	if mux == nil {
		return mux
	}
	mux.HandleFunc("/local/static-actor-combat-profiles", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.Method {
		case http.MethodGet:
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			if err := json.NewEncoder(w).Encode(localStaticActorCombatProfileListResponse{Profiles: worldruntime.StaticActorCombatProfileSnapshots()}); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
			}
		case http.MethodPost:
			profile, defaults, decodeStatus, ok := decodeLocalStaticActorCombatProfileRequest(r)
			if !ok {
				w.WriteHeader(decodeStatus)
				return
			}
			if !worldruntime.RegisterStaticActorCombatProfile(profile, defaults) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			registered, ok := worldruntime.BootstrapStaticActorCombatProfileDefaults(profile)
			if !ok {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			writeLocalJSONMutationResponse(w, localStaticActorCombatProfileResponse{
				Profile:               profile,
				MaxHP:                 registered.MaxHP,
				DamagePerNormalAttack: registered.DamagePerNormalAttack,
				AttackValue:           registered.AttackValue,
				DefenseValue:          registered.DefenseValue,
				Level:                 registered.Level,
				Rank:                  registered.Rank,
				RespawnDelayMs:        registered.RespawnDelay.Milliseconds(),
				AggroRadius:           registered.AggroRadius,
				LeashRadius:           registered.LeashRadius,
				RetaliationPointDelta: registered.RetaliationPointDelta,
				DeathReward:           registered.DeathReward,
			}, http.StatusOK)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	return mux
}

func RegisterLocalInteractionDefinitionEndpoints(mux *http.ServeMux, interactionDefinitions func() any, createInteractionDefinition func(interactionstore.Definition) (any, int)) *http.ServeMux {
	if mux == nil || (interactionDefinitions == nil && createInteractionDefinition == nil) {
		return mux
	}

	mux.HandleFunc("/local/interactions", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			if interactionDefinitions == nil {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			if !isLoopbackRemoteAddr(r.RemoteAddr) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			if err := json.NewEncoder(w).Encode(interactionDefinitions()); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
			}
		case http.MethodPost:
			if createInteractionDefinition == nil {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			if !isLoopbackRemoteAddr(r.RemoteAddr) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			request, decodeStatus, ok := decodeLocalInteractionDefinitionRequest(r)
			if !ok {
				w.WriteHeader(decodeStatus)
				return
			}
			definition, status := createInteractionDefinition(request)
			writeLocalJSONMutationResponse(w, definition, status)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	return mux
}

func RegisterLocalInteractionDefinitionLookupEndpoint(mux *http.ServeMux, interactionDefinition func(string, string) (any, int)) *http.ServeMux {
	if mux == nil || interactionDefinition == nil {
		return mux
	}

	mux.HandleFunc("GET /local/interactions/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		kind, ref, ok := decodeLocalInteractionDefinitionIdentity(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		definition, status := interactionDefinition(kind, ref)
		writeLocalJSONMutationResponse(w, definition, status)
	})
	return mux
}

func RegisterLocalInteractionDefinitionUpdateEndpoint(mux *http.ServeMux, upsertInteractionDefinition func(interactionstore.Definition) (any, int)) *http.ServeMux {
	if mux == nil || upsertInteractionDefinition == nil {
		return mux
	}

	handler := func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		kind, ref, ok := decodeLocalInteractionDefinitionIdentity(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		request, decodeStatus, ok := decodeLocalInteractionDefinitionRequest(r)
		if !ok || request.Kind != kind || request.Ref != ref {
			if ok {
				decodeStatus = http.StatusBadRequest
			}
			w.WriteHeader(decodeStatus)
			return
		}
		definition, status := upsertInteractionDefinition(request)
		writeLocalJSONMutationResponse(w, definition, status)
	}
	mux.HandleFunc("PATCH /local/interactions/", handler)
	mux.HandleFunc("PUT /local/interactions/", handler)
	return mux
}

func RegisterLocalInteractionDefinitionDeleteEndpoint(mux *http.ServeMux, removeInteractionDefinition func(string, string) (any, int)) *http.ServeMux {
	if mux == nil || removeInteractionDefinition == nil {
		return mux
	}

	mux.HandleFunc("DELETE /local/interactions/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		kind, ref, ok := decodeLocalInteractionDefinitionIdentity(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		definition, status := removeInteractionDefinition(kind, ref)
		writeLocalJSONMutationResponse(w, definition, status)
	})
	return mux
}

func RegisterLocalInteractionVisibilityEndpoint(mux *http.ServeMux, interactionVisibility func() any) *http.ServeMux {
	if mux == nil || interactionVisibility == nil {
		return mux
	}

	mux.HandleFunc("/local/interaction-visibility", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if err := json.NewEncoder(w).Encode(interactionVisibility()); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
		}
	})
	return mux
}

func RegisterLocalContentBundleEndpoint(mux *http.ServeMux, exportContentBundle func() (any, int), importContentBundle func(contentbundle.Bundle) (any, int)) *http.ServeMux {
	if mux == nil || (exportContentBundle == nil && importContentBundle == nil) {
		return mux
	}

	mux.HandleFunc("/local/content-bundle", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			if exportContentBundle == nil {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			if !isLoopbackRemoteAddr(r.RemoteAddr) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			result, status := exportContentBundle()
			if status >= 200 && status < 300 {
				bundle, ok := result.(contentbundle.Bundle)
				if !ok {
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				writeLocalContentBundleCanonicalResponse(w, bundle, status)
				return
			}
			writeLocalJSONMutationResponse(w, result, status)
		case http.MethodPost:
			if importContentBundle == nil {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			if !isLoopbackRemoteAddr(r.RemoteAddr) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			bundle, status, ok := decodeLocalContentBundleRequest(r)
			if !ok {
				w.WriteHeader(status)
				return
			}
			normalized, err := contentbundle.Canonicalize(bundle)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			result, status := importContentBundle(normalized)
			if status >= 200 && status < 300 {
				bundle, ok := result.(contentbundle.Bundle)
				if !ok {
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				writeLocalContentBundleCanonicalResponse(w, bundle, status)
				return
			}
			writeLocalJSONMutationResponse(w, result, status)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	return mux
}

func RegisterLocalContentBundleSummaryEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}

	mux.HandleFunc("/local/content-bundle/summary", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			if !isLoopbackRemoteAddr(r.RemoteAddr) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			summary, status := exportContentBundleSummary()
			writeLocalJSONMutationResponse(w, summary, status)
		case http.MethodPost:
			if !isLoopbackRemoteAddr(r.RemoteAddr) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			bundle, status, ok := decodeLocalContentBundleRequest(r)
			if !ok {
				w.WriteHeader(status)
				return
			}
			summary, err := contentbundle.Summarize(bundle)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			writeLocalJSONMutationResponse(w, summary, http.StatusOK)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	return mux
}

func RegisterLocalContentBundleMapSummaryEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	mux.HandleFunc("GET /local/content-bundle/maps/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mapIndex, ok := decodeLocalContentBundleMapIndex(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		for _, mapSummary := range summary.Maps {
			if mapSummary.MapIndex == mapIndex {
				writeLocalJSONMutationResponse(w, mapSummary, http.StatusOK)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	})
	return mux
}

func RegisterLocalContentBundleMapStaticActorsEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	handler := func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mapIndex, ok := decodeLocalContentBundleMapServiceRouteIndex(r, "static-actors")
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if !contentBundleSummaryHasMap(summary, mapIndex) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		matches := make([]contentbundle.StaticActor, 0)
		for _, actor := range summary.StaticActors {
			if actor.MapIndex == mapIndex {
				matches = append(matches, actor)
			}
		}
		writeLocalJSONMutationResponse(w, matches, http.StatusOK)
	}
	mux.HandleFunc("GET /local/content-bundle/maps/{map_index}/static-actors", handler)
	mux.HandleFunc("GET /local/content-bundle/maps/{map_index}/static-actors/", handler)
	return mux
}

func RegisterLocalContentBundleMapInteractableStaticActorsEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	handler := func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mapIndex, ok := decodeLocalContentBundleMapServiceRouteIndex(r, "interactable-static-actors")
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if !contentBundleSummaryHasMap(summary, mapIndex) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		matches := make([]contentbundle.InteractableStaticActorSummary, 0)
		for _, actor := range summary.InteractableStaticActors {
			if actor.MapIndex == mapIndex {
				matches = append(matches, actor)
			}
		}
		writeLocalJSONMutationResponse(w, matches, http.StatusOK)
	}
	mux.HandleFunc("GET /local/content-bundle/maps/{map_index}/interactable-static-actors", handler)
	mux.HandleFunc("GET /local/content-bundle/maps/{map_index}/interactable-static-actors/", handler)
	return mux
}

func RegisterLocalContentBundleMapQuestFlagRoutesEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	handler := func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mapIndex, ok := decodeLocalContentBundleMapServiceRouteIndex(r, "quest-flag-routes")
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if !contentBundleSummaryHasMap(summary, mapIndex) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		matches := make([]contentbundle.QuestFlagRouteSummary, 0)
		for _, route := range summary.QuestFlagRoutes {
			if route.SourceMapIndex == mapIndex {
				matches = append(matches, route)
			}
		}
		writeLocalJSONMutationResponse(w, matches, http.StatusOK)
	}
	mux.HandleFunc("GET /local/content-bundle/maps/{map_index}/quest-flag-routes", handler)
	mux.HandleFunc("GET /local/content-bundle/maps/{map_index}/quest-flag-routes/", handler)
	return mux
}

func RegisterLocalContentBundleMapShopRoutesEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	handler := func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mapIndex, ok := decodeLocalContentBundleMapServiceRouteIndex(r, "shop-routes")
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if !contentBundleSummaryHasMap(summary, mapIndex) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		matches := make([]contentbundle.ShopRouteSummary, 0)
		for _, route := range summary.ShopRoutes {
			if route.SourceMapIndex == mapIndex {
				matches = append(matches, route)
			}
		}
		writeLocalJSONMutationResponse(w, matches, http.StatusOK)
	}
	mux.HandleFunc("GET /local/content-bundle/maps/{map_index}/shop-routes", handler)
	mux.HandleFunc("GET /local/content-bundle/maps/{map_index}/shop-routes/", handler)
	return mux
}

func RegisterLocalContentBundleMapWarpRoutesEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	handler := func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mapIndex, ok := decodeLocalContentBundleMapServiceRouteIndex(r, "warp-routes")
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if !contentBundleSummaryHasMap(summary, mapIndex) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		matches := make([]contentbundle.WarpRouteSummary, 0)
		for _, route := range summary.WarpRoutes {
			if route.SourceMapIndex == mapIndex {
				matches = append(matches, route)
			}
		}
		writeLocalJSONMutationResponse(w, matches, http.StatusOK)
	}
	mux.HandleFunc("GET /local/content-bundle/maps/{map_index}/warp-routes", handler)
	mux.HandleFunc("GET /local/content-bundle/maps/{map_index}/warp-routes/", handler)
	return mux
}

func RegisterLocalContentBundleMapOpenSafeboxRoutesEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	handler := func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mapIndex, ok := decodeLocalContentBundleMapServiceRouteIndex(r, "open-safebox-routes")
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if !contentBundleSummaryHasMap(summary, mapIndex) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		matches := make([]contentbundle.OpenSafeboxRouteSummary, 0)
		for _, route := range summary.OpenSafeboxRoutes {
			if route.SourceMapIndex == mapIndex {
				matches = append(matches, route)
			}
		}
		writeLocalJSONMutationResponse(w, matches, http.StatusOK)
	}
	mux.HandleFunc("GET /local/content-bundle/maps/{map_index}/open-safebox-routes", handler)
	mux.HandleFunc("GET /local/content-bundle/maps/{map_index}/open-safebox-routes/", handler)
	return mux
}

func RegisterLocalContentBundleMapOpenCubeRoutesEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	handler := func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mapIndex, ok := decodeLocalContentBundleMapServiceRouteIndex(r, "open-cube-routes")
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if !contentBundleSummaryHasMap(summary, mapIndex) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		matches := make([]contentbundle.OpenCubeRouteSummary, 0)
		for _, route := range summary.OpenCubeRoutes {
			if route.SourceMapIndex == mapIndex {
				matches = append(matches, route)
			}
		}
		writeLocalJSONMutationResponse(w, matches, http.StatusOK)
	}
	mux.HandleFunc("GET /local/content-bundle/maps/{map_index}/open-cube-routes", handler)
	mux.HandleFunc("GET /local/content-bundle/maps/{map_index}/open-cube-routes/", handler)
	return mux
}

func RegisterLocalContentBundleMapSpawnGroupsEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	handler := func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mapIndex, ok := decodeLocalContentBundleMapServiceRouteIndex(r, "spawn-groups")
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if !contentBundleSummaryHasMap(summary, mapIndex) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		matches := make([]contentbundle.SpawnGroupReferenceSummary, 0)
		for _, spawnGroup := range summary.SpawnGroups {
			if spawnGroup.MapIndex == mapIndex {
				matches = append(matches, spawnGroup)
			}
		}
		writeLocalJSONMutationResponse(w, matches, http.StatusOK)
	}
	mux.HandleFunc("GET /local/content-bundle/maps/{map_index}/spawn-groups", handler)
	mux.HandleFunc("GET /local/content-bundle/maps/{map_index}/spawn-groups/", handler)
	return mux
}

func RegisterLocalContentBundleMapRewardDropsEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	handler := func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mapIndex, ok := decodeLocalContentBundleMapServiceRouteIndex(r, "reward-drops")
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if !contentBundleSummaryHasMap(summary, mapIndex) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		matches := contentbundle.RewardDropAggregatesForMap(summary, mapIndex)
		if matches == nil {
			matches = []contentbundle.RewardDropAggregateSummary{}
		}
		writeLocalJSONMutationResponse(w, matches, http.StatusOK)
	}
	mux.HandleFunc("GET /local/content-bundle/maps/{map_index}/reward-drops", handler)
	mux.HandleFunc("GET /local/content-bundle/maps/{map_index}/reward-drops/", handler)
	return mux
}

func contentBundleSummaryHasMap(summary contentbundle.Summary, mapIndex uint32) bool {
	for _, mapSummary := range summary.Maps {
		if mapSummary.MapIndex == mapIndex {
			return true
		}
	}
	return false
}

func RegisterLocalContentBundleStaticActorEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	mux.HandleFunc("GET /local/content-bundle/static-actors/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		name, ok := decodeLocalContentBundleStaticActorName(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		matches := make([]contentbundle.StaticActor, 0)
		for _, actor := range summary.StaticActors {
			if actor.Name == name {
				matches = append(matches, actor)
			}
		}
		if len(matches) == 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, matches, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleSpawnGroupEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	mux.HandleFunc("GET /local/content-bundle/spawn-groups/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		ref, ok := decodeLocalContentBundleSpawnGroupRef(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		for _, spawnGroup := range summary.SpawnGroups {
			if spawnGroup.Ref == ref {
				writeLocalJSONMutationResponse(w, spawnGroup, http.StatusOK)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	})
	return mux
}

func RegisterLocalContentBundleCombatProfileEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	mux.HandleFunc("GET /local/content-bundle/combat-profiles/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		profile, ok := decodeLocalContentBundleCombatProfileName(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		for _, snapshot := range summary.CombatProfiles {
			if snapshot.Profile == profile {
				writeLocalJSONMutationResponse(w, snapshot, http.StatusOK)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	})
	return mux
}

func RegisterLocalContentBundleInteractableStaticActorEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	mux.HandleFunc("GET /local/content-bundle/interactable-static-actors/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		name, ok := decodeLocalContentBundleInteractableStaticActorName(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		matches := make([]contentbundle.InteractableStaticActorSummary, 0)
		for _, actor := range summary.InteractableStaticActors {
			if actor.Name == name {
				matches = append(matches, actor)
			}
		}
		if len(matches) == 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, matches, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleInteractionKindEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	mux.HandleFunc("GET /local/content-bundle/interaction-kinds/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		kind, ok := decodeLocalContentBundleInteractionKind(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		for _, interactionKind := range summary.InteractionKinds {
			if interactionKind.Kind == kind {
				writeLocalJSONMutationResponse(w, interactionKind, http.StatusOK)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	})
	return mux
}

func RegisterLocalContentBundleInteractionDefinitionEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	mux.HandleFunc("GET /local/content-bundle/interaction-definitions/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		kind, ref, ok := decodeLocalContentBundleInteractionDefinitionIdentity(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		for _, preview := range summary.InteractionDefinitionPreviews {
			if preview.Kind != kind || preview.Ref != ref {
				continue
			}
			writeLocalJSONMutationResponse(w, localContentBundleInteractionDefinitionSummary{
				Kind:       preview.Kind,
				Ref:        preview.Ref,
				Preview:    preview.Preview,
				Referenced: interactionDefinitionReferenceListContains(summary.ReferencedInteractionDefinitions, kind, ref),
			}, http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})
	return mux
}

func RegisterLocalContentBundleItemTemplateEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	mux.HandleFunc("GET /local/content-bundle/item-templates/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		vnum, ok := decodeLocalContentBundleItemTemplateVnum(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		for _, template := range summary.ItemTemplates {
			if template.Vnum == vnum {
				writeLocalJSONMutationResponse(w, template, http.StatusOK)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	})
	return mux
}

func RegisterLocalContentBundleRewardDropEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	mux.HandleFunc("GET /local/content-bundle/reward-drops/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		vnum, ok := decodeLocalContentBundleRewardDropVnum(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		for _, rewardDrop := range summary.RewardDrops {
			if rewardDrop.ItemVnum == vnum {
				writeLocalJSONMutationResponse(w, rewardDrop, http.StatusOK)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	})
	return mux
}

func RegisterLocalContentBundleQuestStateEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	mux.HandleFunc("/local/content-bundle/quest-state", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		writeLocalJSONMutationResponse(w, contentbundle.QuestStateOverviewFromSummary(summary), http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleQuestStateCharacterEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	mux.HandleFunc("GET /local/content-bundle/quest-state/characters/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		character, ok := decodeLocalContentBundleQuestStateCharacterName(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		for _, questState := range summary.QuestStateCharacters {
			if questState.Character == character {
				writeLocalJSONMutationResponse(w, questState, http.StatusOK)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	})
	return mux
}

func RegisterLocalContentBundleQuestStateQuestEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	mux.HandleFunc("GET /local/content-bundle/quest-state/quests/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		questRef, ok := decodeLocalContentBundleQuestStateQuestRef(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		for _, questState := range summary.QuestStateQuests {
			if questState.QuestRef == questRef {
				writeLocalJSONMutationResponse(w, questState, http.StatusOK)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	})
	return mux
}

func RegisterLocalContentBundleQuestStateFlagEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	mux.HandleFunc("GET /local/content-bundle/quest-state/flags/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		character, questRef, flagName, ok := decodeLocalContentBundleQuestStateFlagIdentity(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		for _, questState := range summary.QuestStateCharacters {
			if questState.Character != character {
				continue
			}
			for _, flag := range questState.Flags {
				if flag.QuestRef != questRef || flag.Name != flagName {
					continue
				}
				writeLocalJSONMutationResponse(w, queststate.Flag{
					Character: character,
					QuestRef:  flag.QuestRef,
					Name:      flag.Name,
					Value:     flag.Value,
				}, http.StatusOK)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	})
	return mux
}

func RegisterLocalContentBundleQuestFlagTriggerEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	mux.HandleFunc("GET /local/content-bundle/quest-flag-triggers/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		kind, ref, ok := decodeLocalContentBundleQuestFlagTriggerIdentity(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		trigger, ok := contentbundle.QuestFlagTriggerByIdentity(summary.QuestFlagTriggers, kind, ref)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, trigger, http.StatusOK)
	})
	return mux
}

func interactionDefinitionReferenceListContains(references []contentbundle.InteractionDefinitionReferenceSummary, kind string, ref string) bool {
	for _, reference := range references {
		if reference.Kind == kind && reference.Ref == ref {
			return true
		}
	}
	return false
}

func RegisterLocalContentBundleShopCatalogEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	mux.HandleFunc("GET /local/content-bundle/shop-catalogs/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		kind, ref, ok := decodeLocalContentBundleShopCatalogIdentity(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		for _, catalog := range summary.ShopCatalogs {
			if catalog.Kind == kind && catalog.Ref == ref {
				writeLocalJSONMutationResponse(w, catalog, http.StatusOK)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	})
	return mux
}

func RegisterLocalContentBundleShopRouteEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	mux.HandleFunc("GET /local/content-bundle/shop-routes/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		name, ok := decodeLocalContentBundleShopRouteActorName(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		matches := make([]contentbundle.ShopRouteSummary, 0)
		for _, route := range summary.ShopRoutes {
			if route.ActorName == name {
				matches = append(matches, route)
			}
		}
		if len(matches) == 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, matches, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleQuestFlagRouteEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	mux.HandleFunc("GET /local/content-bundle/quest-flag-routes/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		name, ok := decodeLocalContentBundleQuestFlagRouteActorName(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		matches := make([]contentbundle.QuestFlagRouteSummary, 0)
		for _, route := range summary.QuestFlagRoutes {
			if route.ActorName == name {
				matches = append(matches, route)
			}
		}
		if len(matches) == 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, matches, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleWarpDestinationEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	mux.HandleFunc("GET /local/content-bundle/warp-destinations/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		kind, ref, ok := decodeLocalContentBundleWarpDestinationIdentity(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		for _, destination := range summary.WarpDestinations {
			if destination.Kind == kind && destination.Ref == ref {
				writeLocalJSONMutationResponse(w, destination, http.StatusOK)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	})
	return mux
}

func RegisterLocalContentBundleWarpRouteEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	mux.HandleFunc("GET /local/content-bundle/warp-routes/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		name, ok := decodeLocalContentBundleWarpRouteActorName(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		matches := make([]contentbundle.WarpRouteSummary, 0)
		for _, route := range summary.WarpRoutes {
			if route.ActorName == name {
				matches = append(matches, route)
			}
		}
		if len(matches) == 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, matches, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleOpenSafeboxRouteEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	mux.HandleFunc("GET /local/content-bundle/open-safebox-routes/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		name, ok := decodeLocalContentBundleOpenSafeboxRouteActorName(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		matches := make([]contentbundle.OpenSafeboxRouteSummary, 0)
		for _, route := range summary.OpenSafeboxRoutes {
			if route.ActorName == name {
				matches = append(matches, route)
			}
		}
		if len(matches) == 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, matches, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleOpenCubeRouteEndpoint(mux *http.ServeMux, exportContentBundleSummary func() (any, int)) *http.ServeMux {
	if mux == nil || exportContentBundleSummary == nil {
		return mux
	}
	mux.HandleFunc("GET /local/content-bundle/open-cube-routes/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		name, ok := decodeLocalContentBundleOpenCubeRouteActorName(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result, status := exportContentBundleSummary()
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, result, status)
			return
		}
		summary, ok := result.(contentbundle.Summary)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		matches := make([]contentbundle.OpenCubeRouteSummary, 0)
		for _, route := range summary.OpenCubeRoutes {
			if route.ActorName == name {
				matches = append(matches, route)
			}
		}
		if len(matches) == 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, matches, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleImportPreviewEndpoint(mux *http.ServeMux, previewContentBundleImport func(contentbundle.Bundle) (any, int)) *http.ServeMux {
	if mux == nil || previewContentBundleImport == nil {
		return mux
	}

	mux.HandleFunc("/local/content-bundle/import-preview", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		bundle, status, ok := decodeLocalContentBundleRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		normalized, err := contentbundle.Canonicalize(bundle)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		preview, status := previewContentBundleImport(normalized)
		writeLocalJSONMutationResponse(w, preview, status)
	})
	return mux
}

func RegisterLocalContentBundleInteractionKindImportPreviewEndpoint(mux *http.ServeMux, previewContentBundleImport func(contentbundle.Bundle) (any, int)) *http.ServeMux {
	if mux == nil || previewContentBundleImport == nil {
		return mux
	}
	mux.HandleFunc("POST /local/content-bundle/import-preview/interaction-kinds/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		kind, ok := decodeLocalContentBundleInteractionKindImportPreviewKind(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		bundle, status, ok := decodeLocalContentBundleRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		normalized, err := contentbundle.Canonicalize(bundle)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		preview, status := previewContentBundleImport(normalized)
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, preview, status)
			return
		}
		importPreview, ok := preview.(contentbundle.ImportPreview)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		delta, ok := contentbundle.InteractionKindDeltaByKind(importPreview.Deltas.InteractionKinds, kind)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, delta, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleInteractionDefinitionImportPreviewEndpoint(mux *http.ServeMux, previewContentBundleImport func(contentbundle.Bundle) (any, int)) *http.ServeMux {
	if mux == nil || previewContentBundleImport == nil {
		return mux
	}
	mux.HandleFunc("POST /local/content-bundle/import-preview/interaction-definitions/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		kind, ref, ok := decodeLocalContentBundleInteractionDefinitionImportPreviewIdentity(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		bundle, status, ok := decodeLocalContentBundleRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		normalized, err := contentbundle.Canonicalize(bundle)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		preview, status := previewContentBundleImport(normalized)
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, preview, status)
			return
		}
		importPreview, ok := preview.(contentbundle.ImportPreview)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		delta, ok := contentbundle.InteractionDefinitionDeltaByIdentity(importPreview.Deltas.InteractionDefinitions, kind, ref)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, delta, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleStaticActorImportPreviewEndpoint(mux *http.ServeMux, previewContentBundleImport func(contentbundle.Bundle) (any, int)) *http.ServeMux {
	if mux == nil || previewContentBundleImport == nil {
		return mux
	}
	mux.HandleFunc("POST /local/content-bundle/import-preview/static-actors/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		name, ok := decodeLocalContentBundleStaticActorImportPreviewName(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		bundle, status, ok := decodeLocalContentBundleRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		normalized, err := contentbundle.Canonicalize(bundle)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		preview, status := previewContentBundleImport(normalized)
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, preview, status)
			return
		}
		importPreview, ok := preview.(contentbundle.ImportPreview)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		deltas := contentbundle.StaticActorDeltasByName(importPreview.Deltas.StaticActors, name)
		if len(deltas) == 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, deltas, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleInteractableStaticActorImportPreviewEndpoint(mux *http.ServeMux, previewContentBundleImport func(contentbundle.Bundle) (any, int)) *http.ServeMux {
	if mux == nil || previewContentBundleImport == nil {
		return mux
	}
	mux.HandleFunc("POST /local/content-bundle/import-preview/interactable-static-actors/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		name, ok := decodeLocalContentBundleInteractableStaticActorImportPreviewName(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		bundle, status, ok := decodeLocalContentBundleRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		normalized, err := contentbundle.Canonicalize(bundle)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		preview, status := previewContentBundleImport(normalized)
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, preview, status)
			return
		}
		importPreview, ok := preview.(contentbundle.ImportPreview)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		deltas := contentbundle.InteractableStaticActorDeltasByName(importPreview.Deltas.InteractableStaticActors, name)
		if len(deltas) == 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, deltas, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleShopCatalogImportPreviewEndpoint(mux *http.ServeMux, previewContentBundleImport func(contentbundle.Bundle) (any, int)) *http.ServeMux {
	if mux == nil || previewContentBundleImport == nil {
		return mux
	}
	mux.HandleFunc("POST /local/content-bundle/import-preview/shop-catalogs/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		kind, ref, ok := decodeLocalContentBundleShopCatalogImportPreviewIdentity(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		bundle, status, ok := decodeLocalContentBundleRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		normalized, err := contentbundle.Canonicalize(bundle)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		preview, status := previewContentBundleImport(normalized)
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, preview, status)
			return
		}
		importPreview, ok := preview.(contentbundle.ImportPreview)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		delta, ok := contentbundle.ShopCatalogDeltaByIdentity(importPreview.Deltas.ShopCatalogs, kind, ref)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, delta, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleWarpDestinationImportPreviewEndpoint(mux *http.ServeMux, previewContentBundleImport func(contentbundle.Bundle) (any, int)) *http.ServeMux {
	if mux == nil || previewContentBundleImport == nil {
		return mux
	}
	mux.HandleFunc("POST /local/content-bundle/import-preview/warp-destinations/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		kind, ref, ok := decodeLocalContentBundleWarpDestinationImportPreviewIdentity(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		bundle, status, ok := decodeLocalContentBundleRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		normalized, err := contentbundle.Canonicalize(bundle)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		preview, status := previewContentBundleImport(normalized)
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, preview, status)
			return
		}
		importPreview, ok := preview.(contentbundle.ImportPreview)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		delta, ok := contentbundle.WarpDestinationDeltaByIdentity(importPreview.Deltas.WarpDestinations, kind, ref)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, delta, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleShopRouteImportPreviewEndpoint(mux *http.ServeMux, previewContentBundleImport func(contentbundle.Bundle) (any, int)) *http.ServeMux {
	if mux == nil || previewContentBundleImport == nil {
		return mux
	}
	mux.HandleFunc("POST /local/content-bundle/import-preview/shop-routes/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		actorName, ok := decodeLocalContentBundleShopRouteImportPreviewActorName(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		bundle, status, ok := decodeLocalContentBundleRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		normalized, err := contentbundle.Canonicalize(bundle)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		preview, status := previewContentBundleImport(normalized)
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, preview, status)
			return
		}
		importPreview, ok := preview.(contentbundle.ImportPreview)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		deltas := contentbundle.ShopRouteDeltasByActorName(importPreview.Deltas.ShopRoutes, actorName)
		if len(deltas) == 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, deltas, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleQuestFlagRouteImportPreviewEndpoint(mux *http.ServeMux, previewContentBundleImport func(contentbundle.Bundle) (any, int)) *http.ServeMux {
	if mux == nil || previewContentBundleImport == nil {
		return mux
	}
	mux.HandleFunc("POST /local/content-bundle/import-preview/quest-flag-routes/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		actorName, ok := decodeLocalContentBundleQuestFlagRouteImportPreviewActorName(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		bundle, status, ok := decodeLocalContentBundleRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		normalized, err := contentbundle.Canonicalize(bundle)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		preview, status := previewContentBundleImport(normalized)
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, preview, status)
			return
		}
		importPreview, ok := preview.(contentbundle.ImportPreview)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		deltas := contentbundle.QuestFlagRouteDeltasByActorName(importPreview.Deltas.QuestFlagRoutes, actorName)
		if len(deltas) == 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, deltas, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleQuestFlagTriggerImportPreviewEndpoint(mux *http.ServeMux, previewContentBundleImport func(contentbundle.Bundle) (any, int)) *http.ServeMux {
	if mux == nil || previewContentBundleImport == nil {
		return mux
	}
	mux.HandleFunc("POST /local/content-bundle/import-preview/quest-flag-triggers/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		kind, ref, ok := decodeLocalContentBundleQuestFlagTriggerImportPreviewIdentity(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		bundle, status, ok := decodeLocalContentBundleRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		normalized, err := contentbundle.Canonicalize(bundle)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		preview, status := previewContentBundleImport(normalized)
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, preview, status)
			return
		}
		importPreview, ok := preview.(contentbundle.ImportPreview)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		delta, ok := contentbundle.QuestFlagTriggerDeltaByIdentity(importPreview.Deltas.QuestFlagTriggers, kind, ref)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, delta, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleWarpRouteImportPreviewEndpoint(mux *http.ServeMux, previewContentBundleImport func(contentbundle.Bundle) (any, int)) *http.ServeMux {
	if mux == nil || previewContentBundleImport == nil {
		return mux
	}
	mux.HandleFunc("POST /local/content-bundle/import-preview/warp-routes/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		actorName, ok := decodeLocalContentBundleWarpRouteImportPreviewActorName(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		bundle, status, ok := decodeLocalContentBundleRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		normalized, err := contentbundle.Canonicalize(bundle)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		preview, status := previewContentBundleImport(normalized)
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, preview, status)
			return
		}
		importPreview, ok := preview.(contentbundle.ImportPreview)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		deltas := contentbundle.WarpRouteDeltasByActorName(importPreview.Deltas.WarpRoutes, actorName)
		if len(deltas) == 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, deltas, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleOpenSafeboxRouteImportPreviewEndpoint(mux *http.ServeMux, previewContentBundleImport func(contentbundle.Bundle) (any, int)) *http.ServeMux {
	if mux == nil || previewContentBundleImport == nil {
		return mux
	}
	mux.HandleFunc("POST /local/content-bundle/import-preview/open-safebox-routes/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		actorName, ok := decodeLocalContentBundleOpenSafeboxRouteImportPreviewActorName(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		bundle, status, ok := decodeLocalContentBundleRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		normalized, err := contentbundle.Canonicalize(bundle)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		preview, status := previewContentBundleImport(normalized)
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, preview, status)
			return
		}
		importPreview, ok := preview.(contentbundle.ImportPreview)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		deltas := contentbundle.OpenSafeboxRouteDeltasByActorName(importPreview.Deltas.OpenSafeboxRoutes, actorName)
		if len(deltas) == 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, deltas, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleOpenCubeRouteImportPreviewEndpoint(mux *http.ServeMux, previewContentBundleImport func(contentbundle.Bundle) (any, int)) *http.ServeMux {
	if mux == nil || previewContentBundleImport == nil {
		return mux
	}
	mux.HandleFunc("POST /local/content-bundle/import-preview/open-cube-routes/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		actorName, ok := decodeLocalContentBundleOpenCubeRouteImportPreviewActorName(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		bundle, status, ok := decodeLocalContentBundleRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		normalized, err := contentbundle.Canonicalize(bundle)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		preview, status := previewContentBundleImport(normalized)
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, preview, status)
			return
		}
		importPreview, ok := preview.(contentbundle.ImportPreview)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		deltas := contentbundle.OpenCubeRouteDeltasByActorName(importPreview.Deltas.OpenCubeRoutes, actorName)
		if len(deltas) == 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, deltas, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleMapImportPreviewEndpoint(mux *http.ServeMux, previewContentBundleImport func(contentbundle.Bundle) (any, int)) *http.ServeMux {
	if mux == nil || previewContentBundleImport == nil {
		return mux
	}
	mux.HandleFunc("POST /local/content-bundle/import-preview/maps/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mapIndex, ok := decodeLocalContentBundleMapImportPreviewIndex(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		bundle, status, ok := decodeLocalContentBundleRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		normalized, err := contentbundle.Canonicalize(bundle)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		preview, status := previewContentBundleImport(normalized)
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, preview, status)
			return
		}
		importPreview, ok := preview.(contentbundle.ImportPreview)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		delta, ok := contentbundle.MapContentDeltaByIndex(importPreview.Deltas.Maps, mapIndex)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, delta, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleItemTemplateImportPreviewEndpoint(mux *http.ServeMux, previewContentBundleImport func(contentbundle.Bundle) (any, int)) *http.ServeMux {
	if mux == nil || previewContentBundleImport == nil {
		return mux
	}
	mux.HandleFunc("POST /local/content-bundle/import-preview/item-templates/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		vnum, ok := decodeLocalContentBundleItemTemplateImportPreviewVnum(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		bundle, status, ok := decodeLocalContentBundleRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		normalized, err := contentbundle.Canonicalize(bundle)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		preview, status := previewContentBundleImport(normalized)
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, preview, status)
			return
		}
		importPreview, ok := preview.(contentbundle.ImportPreview)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		delta, ok := contentbundle.ItemTemplateDeltaByVnum(importPreview.Deltas.ItemTemplates, vnum)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, delta, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleRewardDropImportPreviewEndpoint(mux *http.ServeMux, previewContentBundleImport func(contentbundle.Bundle) (any, int)) *http.ServeMux {
	if mux == nil || previewContentBundleImport == nil {
		return mux
	}
	mux.HandleFunc("POST /local/content-bundle/import-preview/reward-drops/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		itemVnum, ok := decodeLocalContentBundleRewardDropImportPreviewVnum(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		bundle, status, ok := decodeLocalContentBundleRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		normalized, err := contentbundle.Canonicalize(bundle)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		preview, status := previewContentBundleImport(normalized)
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, preview, status)
			return
		}
		importPreview, ok := preview.(contentbundle.ImportPreview)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		delta, ok := contentbundle.RewardDropDeltaByVnum(importPreview.Deltas.RewardDrops, itemVnum)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, delta, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleSpawnGroupImportPreviewEndpoint(mux *http.ServeMux, previewContentBundleImport func(contentbundle.Bundle) (any, int)) *http.ServeMux {
	if mux == nil || previewContentBundleImport == nil {
		return mux
	}
	mux.HandleFunc("POST /local/content-bundle/import-preview/spawn-groups/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		ref, ok := decodeLocalContentBundleSpawnGroupImportPreviewRef(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		bundle, status, ok := decodeLocalContentBundleRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		normalized, err := contentbundle.Canonicalize(bundle)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		preview, status := previewContentBundleImport(normalized)
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, preview, status)
			return
		}
		importPreview, ok := preview.(contentbundle.ImportPreview)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		delta, ok := contentbundle.SpawnGroupDeltaByRef(importPreview.Deltas.SpawnGroups, ref)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, delta, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleCombatProfileImportPreviewEndpoint(mux *http.ServeMux, previewContentBundleImport func(contentbundle.Bundle) (any, int)) *http.ServeMux {
	if mux == nil || previewContentBundleImport == nil {
		return mux
	}
	mux.HandleFunc("POST /local/content-bundle/import-preview/combat-profiles/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		profile, ok := decodeLocalContentBundleCombatProfileImportPreviewName(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		bundle, status, ok := decodeLocalContentBundleRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		normalized, err := contentbundle.Canonicalize(bundle)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		preview, status := previewContentBundleImport(normalized)
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, preview, status)
			return
		}
		importPreview, ok := preview.(contentbundle.ImportPreview)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		delta, ok := contentbundle.CombatProfileDeltaByProfile(importPreview.Deltas.CombatProfiles, profile)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, delta, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleQuestStateImportPreviewEndpoint(mux *http.ServeMux, previewContentBundleImport func(contentbundle.Bundle) (any, int)) *http.ServeMux {
	if mux == nil || previewContentBundleImport == nil {
		return mux
	}
	mux.HandleFunc("/local/content-bundle/import-preview/quest-state", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		bundle, status, ok := decodeLocalContentBundleRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		normalized, err := contentbundle.Canonicalize(bundle)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		preview, status := previewContentBundleImport(normalized)
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, preview, status)
			return
		}
		importPreview, ok := preview.(contentbundle.ImportPreview)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		questStatePreview := contentbundle.QuestStateImportPreviewFromImportPreview(importPreview)
		if len(questStatePreview.Deltas.Flags) == 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, questStatePreview, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleQuestStateFlagImportPreviewEndpoint(mux *http.ServeMux, previewContentBundleImport func(contentbundle.Bundle) (any, int)) *http.ServeMux {
	if mux == nil || previewContentBundleImport == nil {
		return mux
	}
	mux.HandleFunc("POST /local/content-bundle/import-preview/quest-state/flags/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		identity, ok := decodeLocalContentBundleQuestStateFlagImportPreviewIdentity(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		bundle, status, ok := decodeLocalContentBundleRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		normalized, err := contentbundle.Canonicalize(bundle)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		preview, status := previewContentBundleImport(normalized)
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, preview, status)
			return
		}
		importPreview, ok := preview.(contentbundle.ImportPreview)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		delta, ok := contentbundle.QuestStateFlagDeltaByIdentity(importPreview.Deltas.QuestStateFlags, identity)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, delta, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleQuestStateCharacterImportPreviewEndpoint(mux *http.ServeMux, previewContentBundleImport func(contentbundle.Bundle) (any, int)) *http.ServeMux {
	if mux == nil || previewContentBundleImport == nil {
		return mux
	}
	mux.HandleFunc("POST /local/content-bundle/import-preview/quest-state/characters/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		character, ok := decodeLocalContentBundleQuestStateCharacterImportPreviewIdentity(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		bundle, status, ok := decodeLocalContentBundleRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		normalized, err := contentbundle.Canonicalize(bundle)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		preview, status := previewContentBundleImport(normalized)
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, preview, status)
			return
		}
		importPreview, ok := preview.(contentbundle.ImportPreview)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		deltas := contentbundle.QuestStateFlagDeltasByCharacter(importPreview.Deltas.QuestStateFlags, character)
		if len(deltas) == 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, deltas, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleQuestStateQuestImportPreviewEndpoint(mux *http.ServeMux, previewContentBundleImport func(contentbundle.Bundle) (any, int)) *http.ServeMux {
	if mux == nil || previewContentBundleImport == nil {
		return mux
	}
	mux.HandleFunc("POST /local/content-bundle/import-preview/quest-state/quests/", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		questRef, ok := decodeLocalContentBundleQuestStateQuestImportPreviewIdentity(r)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		bundle, status, ok := decodeLocalContentBundleRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		normalized, err := contentbundle.Canonicalize(bundle)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		preview, status := previewContentBundleImport(normalized)
		if status < 200 || status >= 300 {
			writeLocalJSONMutationResponse(w, preview, status)
			return
		}
		importPreview, ok := preview.(contentbundle.ImportPreview)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		deltas := contentbundle.QuestStateFlagDeltasByQuestRef(importPreview.Deltas.QuestStateFlags, questRef)
		if len(deltas) == 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalJSONMutationResponse(w, deltas, http.StatusOK)
	})
	return mux
}

func RegisterLocalContentBundleValidateEndpoint(mux *http.ServeMux) *http.ServeMux {
	if mux == nil {
		return mux
	}

	mux.HandleFunc("/local/content-bundle/validate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !isLoopbackRemoteAddr(r.RemoteAddr) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		bundle, status, ok := decodeLocalContentBundleRequest(r)
		if !ok {
			w.WriteHeader(status)
			return
		}
		normalized, err := contentbundle.Canonicalize(bundle)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		writeLocalContentBundleCanonicalResponse(w, normalized, http.StatusOK)
	})
	return mux
}

func NewPprofMuxWithLocalRuntimeIntrospection(serviceName string, broadcastNotice func(string) int, relocateCharacter func(string, uint32, int32, int32) bool, previewRelocation func(string, uint32, int32, int32) (any, bool), transferCharacter func(string, uint32, int32, int32) (any, bool), connectedCharacters func() any, characterVisibility func() any, mapOccupancy func() any) *http.ServeMux {
	return NewPprofMuxWithLocalRuntimeIntrospectionAndMapNotice(serviceName, broadcastNotice, relocateCharacter, previewRelocation, transferCharacter, connectedCharacters, characterVisibility, mapOccupancy, nil)
}

// NewPprofMuxWithLocalRuntimeIntrospectionAndMapNotice keeps unscoped notices
// global and mounts map delivery only when explicitly supplied by gamed.
func NewPprofMuxWithLocalRuntimeIntrospectionAndMapNotice(serviceName string, broadcastNotice func(string) int, relocateCharacter func(string, uint32, int32, int32) bool, previewRelocation func(string, uint32, int32, int32) (any, bool), transferCharacter func(string, uint32, int32, int32) (any, bool), connectedCharacters func() any, characterVisibility func() any, mapOccupancy func() any, broadcastMapNotice func(uint32, string) int) *http.ServeMux {
	return NewPprofMuxWithLocalRuntimeIntrospectionAndScopedNotice(serviceName, broadcastNotice, relocateCharacter, previewRelocation, transferCharacter, connectedCharacters, characterVisibility, mapOccupancy, broadcastMapNotice, nil)
}

// Scoped notice callbacks are optional; unsupported scopes fail closed.
func NewPprofMuxWithLocalRuntimeIntrospectionAndScopedNotice(serviceName string, broadcastNotice func(string) int, relocateCharacter func(string, uint32, int32, int32) bool, previewRelocation func(string, uint32, int32, int32) (any, bool), transferCharacter func(string, uint32, int32, int32) (any, bool), connectedCharacters func() any, characterVisibility func() any, mapOccupancy func() any, broadcastMapNotice func(uint32, string) int, broadcastChannelNotice func(uint8, string) (int, bool)) *http.ServeMux {
	mux := http.NewServeMux()

	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = fmt.Fprintf(w, "%s ok\n", serviceName)
	})

	RegisterLocalBuildInfoEndpoint(mux, buildinfo.Current)

	mux.HandleFunc("/debug/pprof/", stdpprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", stdpprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", stdpprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", stdpprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", stdpprof.Trace)
	mux.Handle("/debug/pprof/allocs", stdpprof.Handler("allocs"))
	mux.Handle("/debug/pprof/block", stdpprof.Handler("block"))
	mux.Handle("/debug/pprof/goroutine", stdpprof.Handler("goroutine"))
	mux.Handle("/debug/pprof/heap", stdpprof.Handler("heap"))
	mux.Handle("/debug/pprof/mutex", stdpprof.Handler("mutex"))
	mux.Handle("/debug/pprof/threadcreate", stdpprof.Handler("threadcreate"))

	if broadcastNotice != nil {
		mux.HandleFunc("/local/notice", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			if !isLoopbackRemoteAddr(r.RemoteAddr) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			body, err := io.ReadAll(io.LimitReader(r.Body, maxLocalNoticeBodyBytes+1))
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if len(body) > maxLocalNoticeBodyBytes {
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				return
			}
			if !utf8.Valid(body) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			message := strings.TrimSpace(string(body))
			if message == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			// Only a single explicit scope selects local fanout. Reject
			// unknown/duplicate parameters instead of accidentally broadcasting
			// a malformed scoped request to every connected player.
			var delivered int
			if r.URL.RawQuery == "" && !r.URL.ForceQuery {
				delivered = broadcastNotice(message)
			} else {
				query, err := url.ParseQuery(r.URL.RawQuery)
				if err != nil || len(query) != 1 || strings.HasPrefix(r.URL.RawQuery, "&") || strings.HasSuffix(r.URL.RawQuery, "&") || strings.Contains(r.URL.RawQuery, "&&") {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if values, ok := query["map_index"]; ok && len(values) == 1 && broadcastMapNotice != nil {
					mapIndex, err := strconv.ParseUint(values[0], 10, 32)
					if err != nil || mapIndex == 0 {
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					delivered = broadcastMapNotice(uint32(mapIndex), message)
				} else if values, ok := query["channel_id"]; ok && len(values) == 1 && broadcastChannelNotice != nil {
					channelID, err := strconv.ParseUint(values[0], 10, 8)
					if err != nil || channelID == 0 {
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					var supported bool
					delivered, supported = broadcastChannelNotice(uint8(channelID), message)
					if !supported {
						w.WriteHeader(http.StatusBadRequest)
						return
					}
				} else {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = fmt.Fprintf(w, "queued %d\n", delivered)
		})
	}

	if relocateCharacter != nil {
		mux.HandleFunc("/local/relocate", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			if !isLoopbackRemoteAddr(r.RemoteAddr) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			request, ok := decodeLocalRelocationRequest(r)
			if !ok {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if !relocateCharacter(request.Name, request.MapIndex, request.X, request.Y) {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = io.WriteString(w, "relocated 1\n")
		})
	}

	if previewRelocation != nil {
		mux.HandleFunc("/local/relocate-preview", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			if !isLoopbackRemoteAddr(r.RemoteAddr) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			request, ok := decodeLocalRelocationRequest(r)
			if !ok {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			preview, ok := previewRelocation(request.Name, request.MapIndex, request.X, request.Y)
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			if err := json.NewEncoder(w).Encode(preview); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
			}
		})
	}

	if transferCharacter != nil {
		mux.HandleFunc("/local/transfer", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			if !isLoopbackRemoteAddr(r.RemoteAddr) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			request, ok := decodeLocalRelocationRequest(r)
			if !ok {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			result, ok := transferCharacter(request.Name, request.MapIndex, request.X, request.Y)
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			if err := json.NewEncoder(w).Encode(result); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
			}
		})
	}

	if connectedCharacters != nil {
		mux.HandleFunc("/local/players", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			if !isLoopbackRemoteAddr(r.RemoteAddr) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			if err := json.NewEncoder(w).Encode(connectedCharacters()); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
			}
		})
	}

	if characterVisibility != nil {
		mux.HandleFunc("/local/visibility", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			if !isLoopbackRemoteAddr(r.RemoteAddr) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			if err := json.NewEncoder(w).Encode(characterVisibility()); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
			}
		})
	}

	if mapOccupancy != nil {
		mux.HandleFunc("/local/maps", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			if !isLoopbackRemoteAddr(r.RemoteAddr) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			if err := json.NewEncoder(w).Encode(mapOccupancy()); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
			}
		})
	}

	return mountGamedLocalPrometheus(mountLocalTrace(mountLocalMetrics(mux, serviceName), serviceName), serviceName)
}

// mountLocalMetrics attaches independent metadata-only JSON counters to each
// authd or gamed mux. Other services do not register this document.
func mountLocalMetrics(mux *http.ServeMux, serviceName string) *http.ServeMux {
	if mux == nil || (serviceName != "gamed" && serviceName != "authd") {
		return mux
	}
	metrics := observability.NewOpsMetrics()
	metrics.SetService(serviceName)
	if serviceName == "authd" {
		mux.Handle(observability.LocalMetricsPath, observability.MountAuthdLocalMetrics(metrics))
		mux.Handle(observability.LocalPrometheusPath, observability.MountLocalPrometheus(metrics))
	} else {
		mux.Handle(observability.LocalMetricsPath, observability.MountLocalMetrics(metrics))
	}
	return mux
}

// mountLocalTrace registers the already-owned loopback JSON /local/trace
// companion on each authd or gamed ops mux with a separate span ring.
//
// Every other service name stays unregistered. The document is
// observability.OpsTrace: in-memory spans only. Missing exporter config
// stays fail-closed and this mount does not call SetExporter, so it never
// dials. An accepted loopback exporter can POST from Export; this mount
// does not set one. Remote span export and remote admin stay off. /healthz
// and /debug/pprof/* are not traced. Request bodies are never read. The
// returned mux is the same pointer, so later RegisterLocal* calls keep
// working.
func mountLocalTrace(mux *http.ServeMux, serviceName string) *http.ServeMux {
	if mux == nil || (serviceName != "gamed" && serviceName != "authd") {
		return mux
	}
	trace := observability.NewOpsTrace()
	trace.SetService(serviceName)
	if serviceName == "authd" {
		mux.Handle(observability.LocalTracePath, observability.MountAuthdLocalTrace(trace))
	} else {
		mux.Handle(observability.LocalTracePath, observability.MountLocalTrace(trace))
	}
	return mux
}

// mountGamedLocalPrometheus registers the already-owned loopback Prometheus
// text handler at /local/metrics/prometheus on the same gamed ops mux.
//
// The handler is the one already owned by OpsMetrics.PrometheusHandler. This
// mount does not call SetPrometheusExporter, so missing config stays
// fail-closed (404, empty body). It does not replace JSON /local/metrics.
// Authd mounts its own text handler alongside its JSON document; other service
// names stay unregistered. The gamed mount never
// dials, never reads a body, and never echoes a query string. OpenTelemetry
// export, remote log shipping, and remote admin stay off. /healthz and
// /debug/pprof/* stay quiet. The returned mux is the same pointer.
func mountGamedLocalPrometheus(mux *http.ServeMux, serviceName string) *http.ServeMux {
	if mux == nil || serviceName != "gamed" {
		return mux
	}
	metrics := observability.MountedOpsMetrics(mux)
	if metrics == nil {
		return mux
	}
	mux.Handle(observability.LocalPrometheusPath, observability.MountLocalPrometheus(metrics))
	return mux
}

func decodeLocalRelocationRequest(r *http.Request) (localRelocationRequest, bool) {
	var request localRelocationRequest
	decoder := json.NewDecoder(io.LimitReader(r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return localRelocationRequest{}, false
	}
	var trailing struct{}
	if err := decoder.Decode(&trailing); err != io.EOF {
		return localRelocationRequest{}, false
	}
	request.Name = strings.TrimSpace(request.Name)
	if request.Name == "" || request.MapIndex == 0 {
		return localRelocationRequest{}, false
	}
	return request, true
}

func decodeLocalStaticActorRequest(r *http.Request) (localStaticActorRequest, bool) {
	const maxStaticActorBodyBytes = 4096
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxStaticActorBodyBytes+1))
	if err != nil || len(raw) > maxStaticActorBodyBytes || !utf8.Valid(raw) {
		return localStaticActorRequest{}, false
	}

	var request localStaticActorRequest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return localStaticActorRequest{}, false
	}
	var trailing struct{}
	if err := decoder.Decode(&trailing); err != io.EOF {
		return localStaticActorRequest{}, false
	}
	request.Name = strings.TrimSpace(request.Name)
	request.InteractionKind = strings.TrimSpace(request.InteractionKind)
	request.InteractionRef = strings.TrimSpace(request.InteractionRef)
	if !validLocalStaticActorName(request.Name) || request.MapIndex == 0 || request.RaceNum == 0 {
		return localStaticActorRequest{}, false
	}
	if (request.InteractionKind == "") != (request.InteractionRef == "") {
		return localStaticActorRequest{}, false
	}
	if !worldruntime.ValidStaticActorInteractionMetadata(request.InteractionKind, request.InteractionRef) {
		return localStaticActorRequest{}, false
	}
	return request, true
}

func validLocalStaticActorName(name string) bool {
	name = strings.TrimSpace(name)
	return name != "" && utf8.ValidString(name) && !strings.ContainsRune(name, '\x00')
}

func decodeLocalStaticActorCombatProfileRequest(r *http.Request) (string, worldruntime.StaticActorCombatProfileDefaults, int, bool) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxLocalStaticActorCombatProfileBodyBytes+1))
	if err != nil {
		return "", worldruntime.StaticActorCombatProfileDefaults{}, http.StatusBadRequest, false
	}
	if len(raw) > maxLocalStaticActorCombatProfileBodyBytes {
		return "", worldruntime.StaticActorCombatProfileDefaults{}, http.StatusRequestEntityTooLarge, false
	}
	if len(bytes.TrimSpace(raw)) == 0 || !utf8.Valid(raw) {
		return "", worldruntime.StaticActorCombatProfileDefaults{}, http.StatusBadRequest, false
	}
	var request localStaticActorCombatProfileRequest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return "", worldruntime.StaticActorCombatProfileDefaults{}, http.StatusBadRequest, false
	}
	var trailing struct{}
	if err := decoder.Decode(&trailing); err != io.EOF {
		return "", worldruntime.StaticActorCombatProfileDefaults{}, http.StatusBadRequest, false
	}
	profile := request.Profile
	if strings.TrimSpace(profile) == "" || request.RespawnDelayMs <= 0 {
		return "", worldruntime.StaticActorCombatProfileDefaults{}, http.StatusBadRequest, false
	}
	defaults := worldruntime.StaticActorCombatProfileDefaults{
		MaxHP:                 request.MaxHP,
		DamagePerNormalAttack: request.DamagePerNormalAttack,
		AttackValue:           request.AttackValue,
		DefenseValue:          request.DefenseValue,
		Level:                 request.Level,
		Rank:                  request.Rank,
		RespawnDelay:          time.Duration(request.RespawnDelayMs) * time.Millisecond,
		AggroRadius:           request.AggroRadius,
		LeashRadius:           request.LeashRadius,
		RetaliationPointDelta: request.RetaliationPointDelta,
		DeathReward: worldruntime.StaticActorDeathReward{
			Experience: request.DeathReward.Experience,
			Gold:       request.DeathReward.Gold,
			DropVnums:  request.DeathReward.DropVnums,
		},
	}
	return profile, defaults, http.StatusOK, true
}

func decodeLocalAccountStoreBackupRequest(r *http.Request) (localAccountStoreBackupRequest, int, bool) {
	raw, status, ok := readNonEmptyLocalAccountStoreMutationBody(r)
	if !ok {
		return localAccountStoreBackupRequest{}, status, false
	}
	var request localAccountStoreBackupRequest
	if !decodeStrictLocalAccountStoreMutationRequest(raw, &request) {
		return localAccountStoreBackupRequest{}, http.StatusBadRequest, false
	}
	request.DstDir = strings.TrimSpace(request.DstDir)
	if request.DstDir == "" {
		return localAccountStoreBackupRequest{}, http.StatusBadRequest, false
	}
	return request, http.StatusOK, true
}

func decodeLocalAccountStoreRestoreRequest(r *http.Request) (localAccountStoreRestoreRequest, int, bool) {
	raw, status, ok := readNonEmptyLocalAccountStoreMutationBody(r)
	if !ok {
		return localAccountStoreRestoreRequest{}, status, false
	}
	var request localAccountStoreRestoreRequest
	if !decodeStrictLocalAccountStoreMutationRequest(raw, &request) {
		return localAccountStoreRestoreRequest{}, http.StatusBadRequest, false
	}
	request.SrcDir = strings.TrimSpace(request.SrcDir)
	if request.SrcDir == "" {
		return localAccountStoreRestoreRequest{}, http.StatusBadRequest, false
	}
	return request, http.StatusOK, true
}

func decodeLocalLoginTicketStoreIssuedBeforeCleanupRequest(r *http.Request) (time.Time, int, bool) {
	raw, status, ok := readNonEmptyLocalAccountStoreMutationBody(r)
	if !ok {
		return time.Time{}, status, false
	}
	var request localLoginTicketStoreIssuedBeforeCleanupRequest
	if !decodeStrictLocalAccountStoreMutationRequest(raw, &request) {
		return time.Time{}, http.StatusBadRequest, false
	}
	if request.IssuedBefore.IsZero() {
		return time.Time{}, http.StatusBadRequest, false
	}
	return request.IssuedBefore, http.StatusOK, true
}

func readNonEmptyLocalAccountStoreMutationBody(r *http.Request) ([]byte, int, bool) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxLocalAccountStoreMutationBodyBytes+1))
	if err != nil {
		return nil, http.StatusBadRequest, false
	}
	if len(raw) > maxLocalAccountStoreMutationBodyBytes {
		return nil, http.StatusRequestEntityTooLarge, false
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, http.StatusBadRequest, false
	}
	return raw, http.StatusOK, true
}

func requireEmptyLocalAccountStoreMutationBody(r *http.Request) (int, bool) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxLocalAccountStoreMutationBodyBytes+1))
	if err != nil {
		return http.StatusBadRequest, false
	}
	if len(raw) > maxLocalAccountStoreMutationBodyBytes {
		return http.StatusRequestEntityTooLarge, false
	}
	if len(bytes.TrimSpace(raw)) != 0 {
		return http.StatusBadRequest, false
	}
	return http.StatusOK, true
}

func decodeStrictLocalAccountStoreMutationRequest(raw []byte, request any) bool {
	if !utf8.Valid(raw) {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(request); err != nil {
		return false
	}
	var trailing struct{}
	return decoder.Decode(&trailing) == io.EOF
}

func decodeLocalInteractionDefinitionRequest(r *http.Request) (interactionstore.Definition, int, bool) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxLocalInteractionDefinitionBodyBytes+1))
	if err != nil {
		return interactionstore.Definition{}, http.StatusBadRequest, false
	}
	if len(raw) > maxLocalInteractionDefinitionBodyBytes {
		return interactionstore.Definition{}, http.StatusRequestEntityTooLarge, false
	}
	if !utf8.Valid(raw) {
		return interactionstore.Definition{}, http.StatusBadRequest, false
	}
	var request localInteractionDefinitionRequest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return interactionstore.Definition{}, http.StatusBadRequest, false
	}
	var trailing struct{}
	if err := decoder.Decode(&trailing); err != io.EOF {
		return interactionstore.Definition{}, http.StatusBadRequest, false
	}
	definition := interactionstore.NormalizeDefinition(interactionstore.Definition{
		Kind:              strings.TrimSpace(request.Kind),
		Ref:               strings.TrimSpace(request.Ref),
		Text:              request.Text,
		Title:             request.Title,
		Catalog:           request.Catalog,
		MapIndex:          request.MapIndex,
		X:                 request.X,
		Y:                 request.Y,
		Size:              request.Size,
		QuestRef:          request.QuestRef,
		QuestFlag:         request.QuestFlag,
		QuestFrom:         request.QuestFrom,
		QuestTo:           request.QuestTo,
		RewardExperience:  request.RewardExperience,
		RewardGold:        request.RewardGold,
		RewardItemVnum:    request.RewardItemVnum,
		RewardItemCount:   request.RewardItemCount,
		RewardItems:       request.RewardItems,
		ConsumeItems:      request.ConsumeItems,
		ConsumeGold:       request.ConsumeGold,
		ConsumeExperience: request.ConsumeExperience,
	})
	if !interactionstore.ValidDefinition(definition) {
		return interactionstore.Definition{}, http.StatusBadRequest, false
	}
	return definition, http.StatusOK, true
}

func decodeLocalInteractionDefinitionIdentity(r *http.Request) (string, string, bool) {
	raw := strings.TrimPrefix(r.URL.Path, "/local/interactions/")
	raw = strings.TrimSpace(raw)
	parts := strings.Split(raw, "/")
	if len(parts) != 2 {
		return "", "", false
	}
	kind, err := url.PathUnescape(parts[0])
	if err != nil {
		return "", "", false
	}
	ref, err := url.PathUnescape(parts[1])
	if err != nil {
		return "", "", false
	}
	kind = strings.TrimSpace(kind)
	ref = strings.TrimSpace(ref)
	if kind == "" || ref == "" || strings.Contains(kind, "/") || strings.Contains(ref, "/") {
		return "", "", false
	}
	return kind, ref, true
}

func decodeLocalContentBundleRequest(r *http.Request) (contentbundle.Bundle, int, bool) {
	const maxContentBundleBodyBytes = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxContentBundleBodyBytes+1))
	if err != nil {
		return contentbundle.Bundle{}, http.StatusBadRequest, false
	}
	if len(raw) > maxContentBundleBodyBytes {
		return contentbundle.Bundle{}, http.StatusRequestEntityTooLarge, false
	}
	if !utf8.Valid(raw) {
		return contentbundle.Bundle{}, http.StatusBadRequest, false
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return contentbundle.Bundle{}, http.StatusBadRequest, false
	}
	var rawBundle localContentBundleRequest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&rawBundle); err != nil {
		return contentbundle.Bundle{}, http.StatusBadRequest, false
	}
	var trailing struct{}
	if err := decoder.Decode(&trailing); err != io.EOF {
		return contentbundle.Bundle{}, http.StatusBadRequest, false
	}
	bundle, ok := rawBundle.bundle()
	if !ok {
		return contentbundle.Bundle{}, http.StatusBadRequest, false
	}
	return bundle, http.StatusOK, true
}

func decodeLocalCharacterItemStateExportRequest(r *http.Request) (accountstore.CharacterItemStateExport, int, bool) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxLocalCharacterItemStateQuarantineBodyBytes+1))
	if err != nil {
		return accountstore.CharacterItemStateExport{}, http.StatusBadRequest, false
	}
	if len(raw) > maxLocalCharacterItemStateQuarantineBodyBytes {
		return accountstore.CharacterItemStateExport{}, http.StatusRequestEntityTooLarge, false
	}
	if !utf8.Valid(raw) || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return accountstore.CharacterItemStateExport{}, http.StatusBadRequest, false
	}
	var export accountstore.CharacterItemStateExport
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&export); err != nil {
		return accountstore.CharacterItemStateExport{}, http.StatusBadRequest, false
	}
	var trailing struct{}
	if err := decoder.Decode(&trailing); err != io.EOF {
		return accountstore.CharacterItemStateExport{}, http.StatusBadRequest, false
	}
	return export, http.StatusOK, true
}

func decodeLocalCharacterPointStateExportRequest(r *http.Request) (accountstore.CharacterPointStateExport, int, bool) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxLocalCharacterPointStateQuarantineBodyBytes+1))
	if err != nil {
		return accountstore.CharacterPointStateExport{}, http.StatusBadRequest, false
	}
	if len(raw) > maxLocalCharacterPointStateQuarantineBodyBytes {
		return accountstore.CharacterPointStateExport{}, http.StatusRequestEntityTooLarge, false
	}
	if !utf8.Valid(raw) || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return accountstore.CharacterPointStateExport{}, http.StatusBadRequest, false
	}
	var export accountstore.CharacterPointStateExport
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&export); err != nil {
		return accountstore.CharacterPointStateExport{}, http.StatusBadRequest, false
	}
	var trailing struct{}
	if err := decoder.Decode(&trailing); err != io.EOF {
		return accountstore.CharacterPointStateExport{}, http.StatusBadRequest, false
	}
	return export, http.StatusOK, true
}

func decodeLocalCharacterMyShopUnitPricesExportRequest(r *http.Request) (accountstore.CharacterMyShopUnitPricesExport, int, bool) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxLocalCharacterMyShopUnitPricesQuarantineBodyBytes+1))
	if err != nil {
		return accountstore.CharacterMyShopUnitPricesExport{}, http.StatusBadRequest, false
	}
	if len(raw) > maxLocalCharacterMyShopUnitPricesQuarantineBodyBytes {
		return accountstore.CharacterMyShopUnitPricesExport{}, http.StatusRequestEntityTooLarge, false
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return accountstore.CharacterMyShopUnitPricesExport{}, http.StatusBadRequest, false
	}
	var export accountstore.CharacterMyShopUnitPricesExport
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&export); err != nil {
		return accountstore.CharacterMyShopUnitPricesExport{}, http.StatusBadRequest, false
	}
	if dec.More() {
		return accountstore.CharacterMyShopUnitPricesExport{}, http.StatusBadRequest, false
	}
	return export, 0, true
}

func decodeLocalCharacterQuestStateExportRequest(r *http.Request) (queststate.CharacterQuestStateExport, int, bool) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxLocalCharacterQuestStateQuarantineBodyBytes+1))
	if err != nil {
		return queststate.CharacterQuestStateExport{}, http.StatusBadRequest, false
	}
	if len(raw) > maxLocalCharacterQuestStateQuarantineBodyBytes {
		return queststate.CharacterQuestStateExport{}, http.StatusRequestEntityTooLarge, false
	}
	if !utf8.Valid(raw) || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return queststate.CharacterQuestStateExport{}, http.StatusBadRequest, false
	}
	var export queststate.CharacterQuestStateExport
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&export); err != nil {
		return queststate.CharacterQuestStateExport{}, http.StatusBadRequest, false
	}
	var trailing struct{}
	if err := decoder.Decode(&trailing); err != io.EOF {
		return queststate.CharacterQuestStateExport{}, http.StatusBadRequest, false
	}
	return export, http.StatusOK, true
}

func decodeLocalCharacterSafeboxStateExportRequest(r *http.Request) (safeboxstore.CharacterSafeboxStateExport, int, bool) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxLocalCharacterSafeboxStateQuarantineBodyBytes+1))
	if err != nil {
		return safeboxstore.CharacterSafeboxStateExport{}, http.StatusBadRequest, false
	}
	if len(raw) > maxLocalCharacterSafeboxStateQuarantineBodyBytes {
		return safeboxstore.CharacterSafeboxStateExport{}, http.StatusRequestEntityTooLarge, false
	}
	if !utf8.Valid(raw) || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return safeboxstore.CharacterSafeboxStateExport{}, http.StatusBadRequest, false
	}
	var export safeboxstore.CharacterSafeboxStateExport
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&export); err != nil {
		return safeboxstore.CharacterSafeboxStateExport{}, http.StatusBadRequest, false
	}
	var trailing struct{}
	if err := decoder.Decode(&trailing); err != io.EOF {
		return safeboxstore.CharacterSafeboxStateExport{}, http.StatusBadRequest, false
	}
	return export, http.StatusOK, true
}

func decodeLocalStaticActorContentStateExportRequest(r *http.Request) (staticstore.StaticActorContentStateExport, int, bool) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxLocalStaticActorContentStateQuarantineBodyBytes+1))
	if err != nil {
		return staticstore.StaticActorContentStateExport{}, http.StatusBadRequest, false
	}
	if len(raw) > maxLocalStaticActorContentStateQuarantineBodyBytes {
		return staticstore.StaticActorContentStateExport{}, http.StatusRequestEntityTooLarge, false
	}
	if !utf8.Valid(raw) || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return staticstore.StaticActorContentStateExport{}, http.StatusBadRequest, false
	}
	var export staticstore.StaticActorContentStateExport
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&export); err != nil {
		return staticstore.StaticActorContentStateExport{}, http.StatusBadRequest, false
	}
	var trailing struct{}
	if err := decoder.Decode(&trailing); err != io.EOF {
		return staticstore.StaticActorContentStateExport{}, http.StatusBadRequest, false
	}
	return export, http.StatusOK, true
}

func decodeLocalAuthLoginTicketHandoffExportRequest(r *http.Request) (loginticket.AuthLoginTicketHandoffExport, int, bool) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxLocalAuthLoginTicketHandoffQuarantineBodyBytes+1))
	if err != nil {
		return loginticket.AuthLoginTicketHandoffExport{}, http.StatusBadRequest, false
	}
	if len(raw) > maxLocalAuthLoginTicketHandoffQuarantineBodyBytes {
		return loginticket.AuthLoginTicketHandoffExport{}, http.StatusRequestEntityTooLarge, false
	}
	if !utf8.Valid(raw) || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return loginticket.AuthLoginTicketHandoffExport{}, http.StatusBadRequest, false
	}
	var export loginticket.AuthLoginTicketHandoffExport
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&export); err != nil {
		return loginticket.AuthLoginTicketHandoffExport{}, http.StatusBadRequest, false
	}
	var trailing struct{}
	if err := decoder.Decode(&trailing); err != io.EOF {
		return loginticket.AuthLoginTicketHandoffExport{}, http.StatusBadRequest, false
	}
	return export, http.StatusOK, true
}

func decodeLocalItemTemplateStateExportRequest(r *http.Request) (itemstore.ItemTemplateStateExport, int, bool) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxLocalItemTemplateStateQuarantineBodyBytes+1))
	if err != nil {
		return itemstore.ItemTemplateStateExport{}, http.StatusBadRequest, false
	}
	if len(raw) > maxLocalItemTemplateStateQuarantineBodyBytes {
		return itemstore.ItemTemplateStateExport{}, http.StatusRequestEntityTooLarge, false
	}
	if !utf8.Valid(raw) || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return itemstore.ItemTemplateStateExport{}, http.StatusBadRequest, false
	}
	var export itemstore.ItemTemplateStateExport
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&export); err != nil {
		return itemstore.ItemTemplateStateExport{}, http.StatusBadRequest, false
	}
	var trailing struct{}
	if err := decoder.Decode(&trailing); err != io.EOF {
		return itemstore.ItemTemplateStateExport{}, http.StatusBadRequest, false
	}
	return export, http.StatusOK, true
}

func decodeLocalBootstrapGroundItemStateExportRequest(r *http.Request) (worldruntime.BootstrapGroundItemStateExport, int, bool) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxLocalBootstrapGroundItemStateQuarantineBodyBytes+1))
	if err != nil {
		return worldruntime.BootstrapGroundItemStateExport{}, http.StatusBadRequest, false
	}
	if len(raw) > maxLocalBootstrapGroundItemStateQuarantineBodyBytes {
		return worldruntime.BootstrapGroundItemStateExport{}, http.StatusRequestEntityTooLarge, false
	}
	if !utf8.Valid(raw) || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return worldruntime.BootstrapGroundItemStateExport{}, http.StatusBadRequest, false
	}
	var export worldruntime.BootstrapGroundItemStateExport
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&export); err != nil {
		return worldruntime.BootstrapGroundItemStateExport{}, http.StatusBadRequest, false
	}
	var trailing struct{}
	if err := decoder.Decode(&trailing); err != io.EOF {
		return worldruntime.BootstrapGroundItemStateExport{}, http.StatusBadRequest, false
	}
	return export, http.StatusOK, true
}

func decodeLocalAccountCharacterRosterExportRequest(r *http.Request) (accountstore.AccountCharacterRosterExport, int, bool) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxLocalAccountCharacterRosterQuarantineBodyBytes+1))
	if err != nil {
		return accountstore.AccountCharacterRosterExport{}, http.StatusBadRequest, false
	}
	if len(raw) > maxLocalAccountCharacterRosterQuarantineBodyBytes {
		return accountstore.AccountCharacterRosterExport{}, http.StatusRequestEntityTooLarge, false
	}
	if !utf8.Valid(raw) || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return accountstore.AccountCharacterRosterExport{}, http.StatusBadRequest, false
	}
	var export accountstore.AccountCharacterRosterExport
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&export); err != nil {
		return accountstore.AccountCharacterRosterExport{}, http.StatusBadRequest, false
	}
	var trailing struct{}
	if err := decoder.Decode(&trailing); err != io.EOF {
		return accountstore.AccountCharacterRosterExport{}, http.StatusBadRequest, false
	}
	return export, http.StatusOK, true
}

func decodeLocalQuestStateTransitionRequest(r *http.Request) (queststate.Transition, int, bool) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxLocalAccountStoreMutationBodyBytes+1))
	if err != nil {
		return queststate.Transition{}, http.StatusBadRequest, false
	}
	if len(raw) > maxLocalAccountStoreMutationBodyBytes {
		return queststate.Transition{}, http.StatusRequestEntityTooLarge, false
	}
	if !utf8.Valid(raw) || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return queststate.Transition{}, http.StatusBadRequest, false
	}
	var request localQuestStateTransitionRequest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return queststate.Transition{}, http.StatusBadRequest, false
	}
	var trailing struct{}
	if err := decoder.Decode(&trailing); err != io.EOF {
		return queststate.Transition{}, http.StatusBadRequest, false
	}
	transition := queststate.Transition{
		Character: strings.TrimSpace(request.Character),
		QuestRef:  strings.TrimSpace(request.QuestRef),
		Flag:      strings.TrimSpace(request.Flag),
		From:      request.From,
		To:        request.To,
	}
	return transition, http.StatusOK, true
}

func decodeLocalContentBundleCollection[T any](raw json.RawMessage, dst *[]T) bool {
	if raw == nil {
		return true
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return false
	}
	var trailing struct{}
	return decoder.Decode(&trailing) == io.EOF
}

func decodeLocalStaticActorEntityID(r *http.Request) (uint64, bool) {
	entityIDRaw := strings.TrimPrefix(r.URL.Path, "/local/static-actors/")
	entityIDRaw = strings.TrimSpace(entityIDRaw)
	if entityIDRaw == "" || strings.Contains(entityIDRaw, "/") {
		return 0, false
	}
	entityID, err := strconv.ParseUint(entityIDRaw, 10, 64)
	if err != nil || entityID == 0 {
		return 0, false
	}
	return entityID, true
}

func decodeLocalStaticActorRespawnEntityID(r *http.Request) (uint64, bool) {
	entityIDRaw := strings.TrimPrefix(r.URL.Path, "/local/static-actor-respawns/")
	entityIDRaw = strings.TrimSpace(entityIDRaw)
	if entityIDRaw == "" || strings.Contains(entityIDRaw, "/") {
		return 0, false
	}
	entityID, err := strconv.ParseUint(entityIDRaw, 10, 64)
	if err != nil || entityID == 0 {
		return 0, false
	}
	return entityID, true
}

func decodeLocalSpawnGroupEntityID(r *http.Request) (uint64, bool) {
	entityIDRaw := strings.TrimPrefix(r.URL.Path, "/local/spawn-groups/")
	entityIDRaw = strings.TrimSpace(entityIDRaw)
	if entityIDRaw == "" || strings.Contains(entityIDRaw, "/") {
		return 0, false
	}
	entityID, err := strconv.ParseUint(entityIDRaw, 10, 64)
	if err != nil || entityID == 0 {
		return 0, false
	}
	return entityID, true
}

func decodeLocalSpawnGroupLeashRequest(r *http.Request) (uint64, int32, bool) {
	entityID, ok := decodeLocalSpawnGroupEntityIDPathValue(r)
	if !ok {
		return 0, 0, false
	}
	radius, ok := decodeLocalSpawnGroupLeashRadius(r)
	return entityID, radius, ok
}

func decodeLocalSpawnGroupLeashRadius(r *http.Request) (int32, bool) {
	radiusValues := r.URL.Query()["radius"]
	if len(radiusValues) == 0 {
		return 0, true
	}
	if len(radiusValues) != 1 {
		return 0, false
	}
	radiusRaw := strings.TrimSpace(radiusValues[0])
	if radiusRaw == "" || strings.Contains(radiusRaw, "/") {
		return 0, false
	}
	radius, err := strconv.ParseInt(radiusRaw, 10, 32)
	if err != nil || radius <= 0 {
		return 0, false
	}
	return int32(radius), true
}

func decodeLocalSpawnGroupEntityIDPathValue(r *http.Request) (uint64, bool) {
	entityIDRaw := strings.TrimSpace(r.PathValue("entity_id"))
	if entityIDRaw == "" || strings.Contains(entityIDRaw, "/") {
		return 0, false
	}
	entityID, err := strconv.ParseUint(entityIDRaw, 10, 64)
	if err != nil || entityID == 0 {
		return 0, false
	}
	return entityID, true
}

func decodeLocalSpawnGroupReturnHomeEntityID(r *http.Request) (uint64, bool) {
	entityIDRaw := strings.TrimPrefix(r.URL.Path, "/local/spawn-groups/")
	if entityIDRaw == r.URL.Path {
		return 0, false
	}
	entityIDRaw = strings.TrimSpace(entityIDRaw)
	if !strings.HasSuffix(entityIDRaw, "/return-home") {
		return 0, false
	}
	entityIDRaw = strings.TrimSuffix(entityIDRaw, "/return-home")
	entityIDRaw = strings.TrimSpace(entityIDRaw)
	return decodeLocalPositiveUint64PathComponent(entityIDRaw)
}

func decodeLocalSpawnGroupReturnStepRequest(r *http.Request) (uint64, int32, bool) {
	return decodeLocalSpawnGroupCappedStepRequest(r)
}

func decodeLocalSpawnGroupHomewardStepRequest(r *http.Request) (uint64, int32, bool) {
	return decodeLocalSpawnGroupCappedStepRequest(r)
}

func decodeLocalSpawnGroupCappedStepRequest(r *http.Request) (uint64, int32, bool) {
	entityID, ok := decodeLocalSpawnGroupEntityIDPathValue(r)
	if !ok {
		return 0, 0, false
	}
	maxStepValues := r.URL.Query()["max_step"]
	if len(maxStepValues) == 0 {
		// Omitted query uses the actor's effective profile step at the executor.
		return entityID, 0, true
	}
	if len(maxStepValues) != 1 {
		return 0, 0, false
	}
	maxStepRaw := strings.TrimSpace(maxStepValues[0])
	if maxStepRaw == "" || strings.Contains(maxStepRaw, "/") {
		return 0, 0, false
	}
	maxStep, err := strconv.ParseInt(maxStepRaw, 10, 32)
	if err != nil || maxStep <= 0 {
		return 0, 0, false
	}
	return entityID, int32(maxStep), true
}

func decodeLocalSpawnGroupReturnStepSnapshotEntityID(r *http.Request) (uint64, bool) {
	return decodeLocalPositiveUint64PathComponent(strings.TrimSpace(r.PathValue("entity_id")))
}

func decodeLocalSpawnGroupChaseStepSnapshotEntityID(r *http.Request) (uint64, bool) {
	return decodeLocalPositiveUint64PathComponent(strings.TrimSpace(r.PathValue("entity_id")))
}

func decodeLocalSpawnGroupHomewardStepSnapshotEntityID(r *http.Request) (uint64, bool) {
	return decodeLocalSpawnGroupChaseStepSnapshotEntityID(r)
}

func decodeLocalPositiveUint64PathComponent(raw string) (uint64, bool) {
	if raw == "" || strings.Contains(raw, "/") {
		return 0, false
	}
	value, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || value == 0 {
		return 0, false
	}
	return value, true
}

func decodeLocalSpawnGroupRef(r *http.Request) (string, bool) {
	ref, err := url.PathUnescape(strings.TrimPrefix(r.URL.Path, "/local/spawn-groups/by-ref/"))
	if err != nil {
		return "", false
	}
	if ref == "" || strings.Contains(ref, "/") || !worldruntime.ValidStaticActorSpawnGroupRef(ref) {
		return "", false
	}
	return ref, true
}

func decodeLocalGroundItemVID(r *http.Request) (uint32, bool) {
	vidRaw := r.PathValue("vid")
	if vidRaw == "" {
		vidRaw = strings.TrimPrefix(r.URL.Path, "/local/ground-items/")
	}
	vidRaw = strings.TrimSpace(vidRaw)
	if vidRaw == "" || strings.Contains(vidRaw, "/") {
		return 0, false
	}
	vid, err := strconv.ParseUint(vidRaw, 0, 32)
	if err != nil || vid == 0 {
		return 0, false
	}
	return uint32(vid), true
}

func decodeLocalMapIndex(r *http.Request) (uint32, bool) {
	mapIndexRaw := r.PathValue("map_index")
	if mapIndexRaw != "" {
		return decodeLocalMapIndexRaw(mapIndexRaw)
	}
	return decodeLocalMapIndexWithPrefix(r, "/local/maps/")
}

func decodeLocalMapScopedListIndex(r *http.Request) (uint32, bool) {
	return decodeLocalMapIndexRaw(r.PathValue("map_index"))
}

func decodeLocalMapSpawnGroupLeashesRequest(r *http.Request) (uint32, int32, bool) {
	mapIndex, ok := decodeLocalMapScopedListIndex(r)
	if !ok {
		return 0, 0, false
	}
	radiusValues := r.URL.Query()["radius"]
	if len(radiusValues) == 0 {
		return mapIndex, 0, true
	}
	if len(radiusValues) != 1 {
		return 0, 0, false
	}
	radiusRaw := strings.TrimSpace(radiusValues[0])
	if radiusRaw == "" || strings.Contains(radiusRaw, "/") {
		return 0, 0, false
	}
	radius, err := strconv.ParseInt(radiusRaw, 10, 32)
	if err != nil || radius <= 0 {
		return 0, 0, false
	}
	return mapIndex, int32(radius), true
}

func decodeLocalMapIndexRaw(raw string) (uint32, bool) {
	mapIndexRaw := strings.TrimSpace(raw)
	if mapIndexRaw == "" || strings.Contains(mapIndexRaw, "/") {
		return 0, false
	}
	mapIndex, err := strconv.ParseUint(mapIndexRaw, 0, 32)
	if err != nil || mapIndex == 0 {
		return 0, false
	}
	return uint32(mapIndex), true
}

func decodeLocalContentBundleMapIndex(r *http.Request) (uint32, bool) {
	return decodeLocalMapIndexWithPrefix(r, "/local/content-bundle/maps/")
}

func decodeLocalContentBundleMapServiceRouteIndex(r *http.Request, route string) (uint32, bool) {
	raw := strings.TrimPrefix(r.URL.Path, "/local/content-bundle/maps/")
	raw = strings.TrimSpace(raw)
	parts := strings.Split(raw, "/")
	if len(parts) != 2 || parts[1] != route {
		return 0, false
	}
	return decodeLocalMapIndexRaw(parts[0])
}

func decodeLocalContentBundleStaticActorName(r *http.Request) (string, bool) {
	return decodeLocalCharacterName(r, "/local/content-bundle/static-actors/")
}

func decodeLocalContentBundleSpawnGroupRef(r *http.Request) (string, bool) {
	ref, err := url.PathUnescape(strings.TrimPrefix(r.URL.Path, "/local/content-bundle/spawn-groups/"))
	if err != nil {
		return "", false
	}
	if ref == "" || strings.Contains(ref, "/") || !worldruntime.ValidStaticActorSpawnGroupRef(ref) {
		return "", false
	}
	return ref, true
}

func decodeLocalContentBundleCombatProfileName(r *http.Request) (string, bool) {
	profile, err := url.PathUnescape(strings.TrimPrefix(r.URL.Path, "/local/content-bundle/combat-profiles/"))
	if err != nil {
		return "", false
	}
	if profile == "" || strings.Contains(profile, "/") || !worldruntime.ValidStaticActorCombatProfileName(profile) {
		return "", false
	}
	return profile, true
}

func decodeLocalContentBundleInteractableStaticActorName(r *http.Request) (string, bool) {
	return decodeLocalCharacterName(r, "/local/content-bundle/interactable-static-actors/")
}

func decodeLocalContentBundleInteractionKind(r *http.Request) (string, bool) {
	return decodeLocalInteractionKindWithPrefix(r, "/local/content-bundle/interaction-kinds/")
}

func decodeLocalInteractionKindWithPrefix(r *http.Request, prefix string) (string, bool) {
	raw := strings.TrimPrefix(r.URL.Path, prefix)
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.Contains(raw, "/") {
		return "", false
	}
	kind, err := url.PathUnescape(raw)
	if err != nil {
		return "", false
	}
	kind = strings.TrimSpace(kind)
	if kind == "" || strings.Contains(kind, "/") || !interactionstore.ValidKind(kind) {
		return "", false
	}
	return kind, true
}

func decodeLocalContentBundleInteractionDefinitionIdentity(r *http.Request) (string, string, bool) {
	return decodeLocalKindRefIdentityWithPrefix(r, "/local/content-bundle/interaction-definitions/")
}

func decodeLocalContentBundleQuestFlagTriggerIdentity(r *http.Request) (string, string, bool) {
	kind, ref, ok := decodeLocalKindRefIdentityWithPrefix(r, "/local/content-bundle/quest-flag-triggers/")
	if !ok || kind != interactionstore.KindQuestFlag {
		return "", "", false
	}
	return kind, ref, true
}

func decodeLocalContentBundleItemTemplateVnum(r *http.Request) (uint32, bool) {
	return decodeLocalContentBundleVnumWithPrefix(r, "/local/content-bundle/item-templates/")
}

func decodeLocalContentBundleRewardDropVnum(r *http.Request) (uint32, bool) {
	return decodeLocalContentBundleVnumWithPrefix(r, "/local/content-bundle/reward-drops/")
}

func decodeLocalContentBundleQuestStateCharacterName(r *http.Request) (string, bool) {
	return decodeLocalCharacterName(r, "/local/content-bundle/quest-state/characters/")
}

func decodeLocalQuestStateQuestRef(r *http.Request) (string, bool) {
	return decodeQuestRefWithPrefix(r, "/local/quest-state/quests/")
}

func decodeLocalContentBundleQuestStateQuestRef(r *http.Request) (string, bool) {
	return decodeQuestRefWithPrefix(r, "/local/content-bundle/quest-state/quests/")
}

func decodeQuestRefWithPrefix(r *http.Request, prefix string) (string, bool) {
	ref, err := url.PathUnescape(strings.TrimPrefix(r.URL.Path, prefix))
	if err != nil {
		return "", false
	}
	ref = strings.TrimSpace(ref)
	if ref == "" || strings.Contains(ref, "/") || !queststate.ValidQuestRef(ref) {
		return "", false
	}
	return ref, true
}

func decodeLocalQuestStateFlagIdentity(r *http.Request) (string, string, string, bool) {
	return decodeQuestStateFlagIdentityWithPrefix(r, "/local/quest-state/flags/")
}

func decodeLocalContentBundleQuestStateFlagIdentity(r *http.Request) (string, string, string, bool) {
	return decodeQuestStateFlagIdentityWithPrefix(r, "/local/content-bundle/quest-state/flags/")
}

func decodeLocalContentBundleInteractionDefinitionImportPreviewIdentity(r *http.Request) (string, string, bool) {
	return decodeLocalKindRefIdentityWithPrefix(r, "/local/content-bundle/import-preview/interaction-definitions/")
}

func decodeLocalContentBundleQuestFlagTriggerImportPreviewIdentity(r *http.Request) (string, string, bool) {
	kind, ref, ok := decodeLocalKindRefIdentityWithPrefix(r, "/local/content-bundle/import-preview/quest-flag-triggers/")
	if !ok || kind != interactionstore.KindQuestFlag {
		return "", "", false
	}
	return kind, ref, true
}

func decodeLocalContentBundleInteractionKindImportPreviewKind(r *http.Request) (string, bool) {
	return decodeLocalInteractionKindWithPrefix(r, "/local/content-bundle/import-preview/interaction-kinds/")
}

func decodeLocalContentBundleStaticActorImportPreviewName(r *http.Request) (string, bool) {
	return decodeLocalCharacterName(r, "/local/content-bundle/import-preview/static-actors/")
}

func decodeLocalContentBundleInteractableStaticActorImportPreviewName(r *http.Request) (string, bool) {
	return decodeLocalCharacterName(r, "/local/content-bundle/import-preview/interactable-static-actors/")
}

func decodeLocalContentBundleItemTemplateImportPreviewVnum(r *http.Request) (uint32, bool) {
	return decodeLocalContentBundleVnumWithPrefix(r, "/local/content-bundle/import-preview/item-templates/")
}

func decodeLocalContentBundleRewardDropImportPreviewVnum(r *http.Request) (uint32, bool) {
	return decodeLocalContentBundleVnumWithPrefix(r, "/local/content-bundle/import-preview/reward-drops/")
}

func decodeLocalContentBundleMapImportPreviewIndex(r *http.Request) (uint32, bool) {
	return decodeLocalMapIndexWithPrefix(r, "/local/content-bundle/import-preview/maps/")
}

func decodeLocalContentBundleQuestStateCharacterImportPreviewIdentity(r *http.Request) (string, bool) {
	character, ok := decodeLocalCharacterName(r, "/local/content-bundle/import-preview/quest-state/characters/")
	if !ok || !queststate.ValidCharacterName(character) {
		return "", false
	}
	return character, true
}

func decodeLocalContentBundleQuestStateQuestImportPreviewIdentity(r *http.Request) (string, bool) {
	return decodeQuestRefWithPrefix(r, "/local/content-bundle/import-preview/quest-state/quests/")
}

func decodeLocalContentBundleQuestStateFlagImportPreviewIdentity(r *http.Request) (contentbundle.QuestStateFlagIdentity, bool) {
	character, questRef, flagName, ok := decodeQuestStateFlagIdentityWithPrefix(r, "/local/content-bundle/import-preview/quest-state/flags/")
	if !ok {
		return contentbundle.QuestStateFlagIdentity{}, false
	}
	return contentbundle.QuestStateFlagIdentity{Character: character, QuestRef: questRef, Name: flagName}, true
}

func decodeLocalContentBundleSpawnGroupImportPreviewRef(r *http.Request) (string, bool) {
	ref, err := url.PathUnescape(strings.TrimPrefix(r.URL.Path, "/local/content-bundle/import-preview/spawn-groups/"))
	if err != nil {
		return "", false
	}
	ref = strings.TrimSpace(ref)
	if ref == "" || strings.Contains(ref, "/") || !worldruntime.ValidStaticActorSpawnGroupRef(ref) {
		return "", false
	}
	return ref, true
}

func decodeLocalContentBundleCombatProfileImportPreviewName(r *http.Request) (string, bool) {
	profile, err := url.PathUnescape(strings.TrimPrefix(r.URL.Path, "/local/content-bundle/import-preview/combat-profiles/"))
	if err != nil {
		return "", false
	}
	profile = strings.TrimSpace(profile)
	if profile == "" || strings.Contains(profile, "/") || !worldruntime.ValidStaticActorCombatProfileName(profile) {
		return "", false
	}
	return profile, true
}

func decodeQuestStateFlagIdentityWithPrefix(r *http.Request, prefix string) (string, string, string, bool) {
	raw := strings.TrimPrefix(r.URL.Path, prefix)
	raw = strings.TrimSpace(raw)
	parts := strings.Split(raw, "/")
	if len(parts) != 3 {
		return "", "", "", false
	}
	character, err := url.PathUnescape(parts[0])
	if err != nil {
		return "", "", "", false
	}
	questRef, err := url.PathUnescape(parts[1])
	if err != nil {
		return "", "", "", false
	}
	flagName, err := url.PathUnescape(parts[2])
	if err != nil {
		return "", "", "", false
	}
	character = strings.TrimSpace(character)
	questRef = strings.TrimSpace(questRef)
	flagName = strings.TrimSpace(flagName)
	if character == "" || questRef == "" || flagName == "" || strings.Contains(character, "/") || strings.Contains(questRef, "/") || strings.Contains(flagName, "/") {
		return "", "", "", false
	}
	if !queststate.ValidCharacterName(character) || !queststate.ValidQuestRef(questRef) || !queststate.ValidFlagName(flagName) {
		return "", "", "", false
	}
	return character, questRef, flagName, true
}

func decodeLocalContentBundleVnumWithPrefix(r *http.Request, prefix string) (uint32, bool) {
	vnumRaw := strings.TrimPrefix(r.URL.Path, prefix)
	vnumRaw = strings.TrimSpace(vnumRaw)
	if vnumRaw == "" || strings.Contains(vnumRaw, "/") {
		return 0, false
	}
	vnum, err := strconv.ParseUint(vnumRaw, 0, 32)
	if err != nil || vnum == 0 {
		return 0, false
	}
	return uint32(vnum), true
}

func decodeLocalContentBundleShopCatalogIdentity(r *http.Request) (string, string, bool) {
	kind, ref, ok := decodeLocalKindRefIdentityWithPrefix(r, "/local/content-bundle/shop-catalogs/")
	if !ok || kind != interactionstore.KindShopPreview {
		return "", "", false
	}
	return kind, ref, true
}

func decodeLocalContentBundleShopCatalogImportPreviewIdentity(r *http.Request) (string, string, bool) {
	kind, ref, ok := decodeLocalKindRefIdentityWithPrefix(r, "/local/content-bundle/import-preview/shop-catalogs/")
	if !ok || kind != interactionstore.KindShopPreview {
		return "", "", false
	}
	return kind, ref, true
}

func decodeLocalContentBundleWarpDestinationIdentity(r *http.Request) (string, string, bool) {
	kind, ref, ok := decodeLocalKindRefIdentityWithPrefix(r, "/local/content-bundle/warp-destinations/")
	if !ok || kind != interactionstore.KindWarp {
		return "", "", false
	}
	return kind, ref, true
}

func decodeLocalContentBundleWarpDestinationImportPreviewIdentity(r *http.Request) (string, string, bool) {
	kind, ref, ok := decodeLocalKindRefIdentityWithPrefix(r, "/local/content-bundle/import-preview/warp-destinations/")
	if !ok || kind != interactionstore.KindWarp {
		return "", "", false
	}
	return kind, ref, true
}

func decodeLocalContentBundleShopRouteActorName(r *http.Request) (string, bool) {
	return decodeLocalCharacterName(r, "/local/content-bundle/shop-routes/")
}

func decodeLocalContentBundleQuestFlagRouteActorName(r *http.Request) (string, bool) {
	return decodeLocalCharacterName(r, "/local/content-bundle/quest-flag-routes/")
}

func decodeLocalContentBundleShopRouteImportPreviewActorName(r *http.Request) (string, bool) {
	return decodeLocalCharacterName(r, "/local/content-bundle/import-preview/shop-routes/")
}

func decodeLocalContentBundleQuestFlagRouteImportPreviewActorName(r *http.Request) (string, bool) {
	return decodeLocalCharacterName(r, "/local/content-bundle/import-preview/quest-flag-routes/")
}

func decodeLocalContentBundleWarpRouteActorName(r *http.Request) (string, bool) {
	return decodeLocalCharacterName(r, "/local/content-bundle/warp-routes/")
}

func decodeLocalContentBundleWarpRouteImportPreviewActorName(r *http.Request) (string, bool) {
	return decodeLocalCharacterName(r, "/local/content-bundle/import-preview/warp-routes/")
}

func decodeLocalContentBundleOpenSafeboxRouteActorName(r *http.Request) (string, bool) {
	return decodeLocalCharacterName(r, "/local/content-bundle/open-safebox-routes/")
}

func decodeLocalContentBundleOpenSafeboxRouteImportPreviewActorName(r *http.Request) (string, bool) {
	return decodeLocalCharacterName(r, "/local/content-bundle/import-preview/open-safebox-routes/")
}

func decodeLocalContentBundleOpenCubeRouteActorName(r *http.Request) (string, bool) {
	return decodeLocalCharacterName(r, "/local/content-bundle/open-cube-routes/")
}

func decodeLocalContentBundleOpenCubeRouteImportPreviewActorName(r *http.Request) (string, bool) {
	return decodeLocalCharacterName(r, "/local/content-bundle/import-preview/open-cube-routes/")
}

func decodeLocalKindRefIdentityWithPrefix(r *http.Request, prefix string) (string, string, bool) {
	raw := strings.TrimPrefix(r.URL.Path, prefix)
	raw = strings.TrimSpace(raw)
	parts := strings.Split(raw, "/")
	if len(parts) != 2 {
		return "", "", false
	}
	kind, err := url.PathUnescape(parts[0])
	if err != nil {
		return "", "", false
	}
	ref, err := url.PathUnescape(parts[1])
	if err != nil {
		return "", "", false
	}
	kind = strings.TrimSpace(kind)
	ref = strings.TrimSpace(ref)
	if kind == "" || ref == "" || strings.Contains(kind, "/") || strings.Contains(ref, "/") || !interactionstore.ValidKind(kind) || !interactionstore.ValidRef(ref) {
		return "", "", false
	}
	return kind, ref, true
}

func decodeLocalMapIndexWithPrefix(r *http.Request, prefix string) (uint32, bool) {
	mapIndexRaw := strings.TrimPrefix(r.URL.Path, prefix)
	mapIndexRaw = strings.TrimSpace(mapIndexRaw)
	if mapIndexRaw == "" || strings.Contains(mapIndexRaw, "/") {
		return 0, false
	}
	mapIndex, err := strconv.ParseUint(mapIndexRaw, 0, 32)
	if err != nil || mapIndex == 0 {
		return 0, false
	}
	return uint32(mapIndex), true
}

func decodeLocalCharacterName(r *http.Request, prefix string) (string, bool) {
	raw := strings.TrimPrefix(r.URL.Path, prefix)
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.Contains(raw, "/") {
		return "", false
	}
	name, err := url.PathUnescape(raw)
	if err != nil {
		return "", false
	}
	name = strings.TrimSpace(name)
	if name == "" || strings.Contains(name, "/") {
		return "", false
	}
	return name, true
}

func writeLocalJSONMutationResponse(w http.ResponseWriter, value any, status int) {
	if status == 0 {
		status = http.StatusOK
	}
	if status < 200 || status >= 300 {
		w.WriteHeader(status)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
	}
}

func writeLocalContentBundleCanonicalResponse(w http.ResponseWriter, bundle contentbundle.Bundle, status int) {
	if status == 0 {
		status = http.StatusOK
	}
	if status < 200 || status >= 300 {
		w.WriteHeader(status)
		return
	}
	encoded, err := contentbundle.CanonicalJSON(bundle)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(encoded)
}

func isLoopbackRemoteAddr(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
