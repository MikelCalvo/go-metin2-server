package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/config"
	contentbundle "github.com/MikelCalvo/go-metin2-server/internal/contentbundle"
	"github.com/MikelCalvo/go-metin2-server/internal/interactionstore"
	"github.com/MikelCalvo/go-metin2-server/internal/minimal"
	"github.com/MikelCalvo/go-metin2-server/internal/observability"
	"github.com/MikelCalvo/go-metin2-server/internal/ops"
	"github.com/MikelCalvo/go-metin2-server/internal/queststate"
	"github.com/MikelCalvo/go-metin2-server/internal/service"
)

func main() {
	logger, err := observability.NewStartupServiceLogger("gamed", os.Stdout)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := observability.ConfigureStartupAccessLogSampler("gamed"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := observability.ConfigureStartupAccessLogPathBudgets("gamed"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	interval, err := gamedTraceExportInterval()
	if err != nil {
		logger.Error("invalid periodic trace configuration", "err", err)
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg := config.LoadService("gamed", "127.0.0.1:6060", ":13000", "127.0.0.1")
	gameRuntime, err := minimal.NewGameRuntime(cfg)
	if err != nil {
		logger.Error("invalid game runtime configuration", "err", err)
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	opsHandler := ops.NewPprofMuxWithLocalRuntimeIntrospectionAndScopedNotice(
		"gamed",
		gameRuntime.BroadcastNotice,
		gameRuntime.RelocateCharacter,
		func(name string, mapIndex uint32, x int32, y int32) (any, bool) {
			preview, ok := gameRuntime.PreviewRelocation(name, mapIndex, x, y)
			if !ok {
				return nil, false
			}
			return preview, true
		},
		func(name string, mapIndex uint32, x int32, y int32) (any, bool) {
			result, ok := gameRuntime.TransferCharacter(name, mapIndex, x, y)
			if !ok {
				return nil, false
			}
			return result, true
		},
		func() any { return gameRuntime.ConnectedCharacters() },
		func() any { return gameRuntime.CharacterVisibility() },
		func() any { return gameRuntime.MapOccupancy() },
		gameRuntime.BroadcastNoticeForMap,
		gameRuntime.BroadcastNoticeForChannel,
	)
	opsHandler = minimal.RegisterGamedFileStorePersistenceOps(opsHandler, gameRuntime)
	opsHandler = ops.RegisterLocalLoginTicketStoreIssuedBeforePreviewEndpoint(
		opsHandler,
		func(issuedBefore time.Time) (any, error) {
			return gameRuntime.PreviewLoginTicketStoreIssuedBefore(issuedBefore)
		},
	)
	opsHandler = ops.RegisterLocalLoginTicketStoreIssuedBeforeCleanupEndpoint(
		opsHandler,
		func(issuedBefore time.Time) (any, error) {
			return gameRuntime.CleanupLoginTicketStoreIssuedBefore(issuedBefore)
		},
	)
	opsHandler = ops.RegisterLocalQuestStateTransitionEndpoint(
		opsHandler,
		func(transition queststate.Transition) (any, error) {
			return gameRuntime.ApplyQuestStateTransition(transition)
		},
	)
	opsHandler = ops.RegisterLocalQuestStateTransitionPreviewEndpoint(
		opsHandler,
		func(transition queststate.Transition) (any, error) {
			return gameRuntime.PreviewQuestStateTransition(transition)
		},
	)
	opsHandler = ops.RegisterLocalQuestStateOverviewEndpoint(
		opsHandler,
		func() (any, error) {
			return gameRuntime.QuestStateOverview()
		},
	)
	opsHandler = ops.RegisterLocalQuestStateCharacterEndpoint(
		opsHandler,
		func(character string) (any, bool, error) {
			snapshot, ok, err := gameRuntime.QuestState(character)
			if err != nil || !ok {
				return nil, ok, err
			}
			return snapshot, true, nil
		},
	)
	opsHandler = ops.RegisterLocalQuestStateQuestEndpoint(
		opsHandler,
		func(questRef string) (any, bool, error) {
			snapshot, ok, err := gameRuntime.QuestStateByQuest(questRef)
			if err != nil || !ok {
				return nil, ok, err
			}
			return snapshot, true, nil
		},
	)
	opsHandler = ops.RegisterLocalQuestStateFlagEndpoint(
		opsHandler,
		func(character string, questRef string, flagName string) (any, bool, error) {
			flag, ok, err := gameRuntime.QuestStateFlag(character, questRef, flagName)
			if err != nil || !ok {
				return nil, ok, err
			}
			return flag, true, nil
		},
	)
	opsHandler = minimal.RegisterGamedMigrationQuarantineExportOps(opsHandler, gameRuntime)
	opsHandler = ops.RegisterLocalStaticActorRespawnsEndpoint(
		opsHandler,
		func() any { return gameRuntime.StaticActorRespawns() },
	)
	opsHandler = ops.RegisterLocalStaticActorRespawnEndpoint(
		opsHandler,
		func(entityID uint64) (any, bool) {
			respawn, ok := gameRuntime.StaticActorRespawn(entityID)
			if !ok {
				return nil, false
			}
			return respawn, true
		},
	)
	opsHandler = ops.RegisterLocalSpawnGroupsEndpoint(
		opsHandler,
		func() any { return gameRuntime.SpawnGroups() },
	)
	opsHandler = ops.RegisterLocalSpawnGroupLookupEndpoints(
		opsHandler,
		func(entityID uint64) (any, bool) {
			return gameRuntime.SpawnGroup(entityID)
		},
		func(ref string) (any, bool) {
			return gameRuntime.SpawnGroupByRef(ref)
		},
		func(entityID uint64, radius int32) (any, bool) {
			return gameRuntime.SpawnGroupLeash(entityID, radius)
		},
	)
	opsHandler = ops.RegisterLocalSpawnGroupReturnHomeEndpoint(
		opsHandler,
		func(entityID uint64) (any, bool) {
			snapshot, ok := gameRuntime.ReturnSpawnGroupHome(entityID)
			if !ok {
				return nil, false
			}
			return snapshot, true
		},
	)
	opsHandler = ops.RegisterLocalSpawnGroupReturnStepEndpoint(
		opsHandler,
		func(entityID uint64, maxStep int32) (any, bool) {
			snapshot, ok := gameRuntime.StepSpawnGroupReturnHome(entityID, maxStep)
			if !ok {
				return nil, false
			}
			return snapshot, true
		},
	)
	opsHandler = ops.RegisterLocalSpawnGroupHomewardStepEndpoint(
		opsHandler,
		func(entityID uint64, maxStep int32) (any, bool) {
			snapshot, ok := gameRuntime.StepSpawnGroupHomeward(entityID, maxStep)
			if !ok {
				return nil, false
			}
			return snapshot, true
		},
	)
	opsHandler = ops.RegisterLocalSpawnGroupReturnStepsEndpoint(
		opsHandler,
		func() any { return gameRuntime.SpawnGroupReturnSteps() },
	)
	opsHandler = ops.RegisterLocalSpawnGroupReturnStepSnapshotEndpoint(
		opsHandler,
		func(entityID uint64) (any, bool) {
			snapshot, ok := gameRuntime.SpawnGroupReturnStep(entityID)
			if !ok {
				return nil, false
			}
			return snapshot, true
		},
	)
	opsHandler = ops.RegisterLocalSpawnGroupChaseStepsEndpoint(
		opsHandler,
		func() any { return gameRuntime.SpawnGroupChaseSteps() },
	)
	opsHandler = ops.RegisterLocalSpawnGroupChaseStepSnapshotEndpoint(
		opsHandler,
		func(entityID uint64) (any, bool) {
			snapshot, ok := gameRuntime.SpawnGroupChaseStep(entityID)
			if !ok {
				return nil, false
			}
			return snapshot, true
		},
	)
	opsHandler = ops.RegisterLocalSpawnGroupHomewardStepsEndpoint(
		opsHandler,
		func() any { return gameRuntime.SpawnGroupHomewardSteps() },
	)
	opsHandler = ops.RegisterLocalSpawnGroupHomewardStepSnapshotEndpoint(
		opsHandler,
		func(entityID uint64) (any, bool) {
			snapshot, ok := gameRuntime.SpawnGroupHomewardStep(entityID)
			if !ok {
				return nil, false
			}
			return snapshot, true
		},
	)
	opsHandler = ops.RegisterLocalGroundItemsEndpoint(
		opsHandler,
		func() any { return gameRuntime.GroundItems() },
	)
	opsHandler = ops.RegisterLocalGroundItemEndpoint(
		opsHandler,
		func(vid uint32) (any, bool) {
			snapshot, ok := gameRuntime.GroundItem(vid)
			if !ok {
				return nil, false
			}
			return snapshot, true
		},
	)
	opsHandler = ops.RegisterLocalMapOccupancyEndpoint(
		opsHandler,
		func(mapIndex uint32) (any, bool) {
			snapshot, ok := gameRuntime.MapOccupancySnapshot(mapIndex)
			if !ok {
				return nil, false
			}
			return snapshot, true
		},
	)
	opsHandler = ops.RegisterLocalMapStaticActorsEndpoint(
		opsHandler,
		func(mapIndex uint32) (any, bool) {
			actors, ok := gameRuntime.StaticActorsForMap(mapIndex)
			if !ok {
				return nil, false
			}
			return actors, true
		},
	)
	opsHandler = ops.RegisterLocalMapSpawnGroupsEndpoint(
		opsHandler,
		func(mapIndex uint32) (any, bool) {
			groups, ok := gameRuntime.SpawnGroupsForMap(mapIndex)
			if !ok {
				return nil, false
			}
			return groups, true
		},
	)
	opsHandler = ops.RegisterLocalMapSpawnGroupLeashesEndpoint(
		opsHandler,
		func(mapIndex uint32, radius int32) (any, bool) {
			leashes, ok := gameRuntime.SpawnGroupLeashesForMap(mapIndex, radius)
			if !ok {
				return nil, false
			}
			return leashes, true
		},
	)
	opsHandler = ops.RegisterLocalMapStaticActorRespawnsEndpoint(
		opsHandler,
		func(mapIndex uint32) (any, bool) {
			respawns, ok := gameRuntime.StaticActorRespawnsForMap(mapIndex)
			if !ok {
				return nil, false
			}
			return respawns, true
		},
	)
	opsHandler = ops.RegisterLocalMapSpawnGroupReturnStepsEndpoint(
		opsHandler,
		func(mapIndex uint32) (any, bool) {
			returnSteps, ok := gameRuntime.SpawnGroupReturnStepsForMap(mapIndex)
			if !ok {
				return nil, false
			}
			return returnSteps, true
		},
	)
	opsHandler = ops.RegisterLocalMapSpawnGroupChaseStepsEndpoint(
		opsHandler,
		func(mapIndex uint32) (any, bool) {
			chaseSteps, ok := gameRuntime.SpawnGroupChaseStepsForMap(mapIndex)
			if !ok {
				return nil, false
			}
			return chaseSteps, true
		},
	)
	opsHandler = ops.RegisterLocalMapSpawnGroupHomewardStepsEndpoint(
		opsHandler,
		func(mapIndex uint32) (any, bool) {
			homewardSteps, ok := gameRuntime.SpawnGroupHomewardStepsForMap(mapIndex)
			if !ok {
				return nil, false
			}
			return homewardSteps, true
		},
	)
	opsHandler = ops.RegisterLocalMapGroundItemsEndpoint(
		opsHandler,
		func(mapIndex uint32) (any, bool) {
			groundItems, ok := gameRuntime.GroundItemsForMap(mapIndex)
			if !ok {
				return nil, false
			}
			return groundItems, true
		},
	)
	opsHandler = ops.RegisterLocalMapCombatTargetsEndpoint(
		opsHandler,
		func(mapIndex uint32) (any, bool) {
			targets, ok := gameRuntime.CombatTargetSnapshotsForMap(mapIndex)
			if !ok {
				return nil, false
			}
			return targets, true
		},
	)
	opsHandler = ops.RegisterLocalConnectedCharacterEndpoint(
		opsHandler,
		func(name string) (any, bool) {
			snapshot, ok := gameRuntime.ConnectedCharacterSnapshot(name)
			if !ok {
				return nil, false
			}
			return snapshot, true
		},
	)
	opsHandler = ops.RegisterLocalInventoryEndpoint(
		opsHandler,
		func(name string) (any, bool) {
			snapshot, ok := gameRuntime.InventorySnapshot(name)
			if !ok {
				return nil, false
			}
			return snapshot, true
		},
	)
	opsHandler = ops.RegisterLocalEquipmentEndpoint(
		opsHandler,
		func(name string) (any, bool) {
			snapshot, ok := gameRuntime.EquipmentSnapshot(name)
			if !ok {
				return nil, false
			}
			return snapshot, true
		},
	)
	opsHandler = ops.RegisterLocalQuickslotsEndpoint(
		opsHandler,
		func(name string) (any, bool) {
			snapshot, ok := gameRuntime.QuickslotsSnapshot(name)
			if !ok {
				return nil, false
			}
			return snapshot, true
		},
	)
	opsHandler = ops.RegisterLocalCurrencyEndpoint(
		opsHandler,
		func(name string) (any, bool) {
			snapshot, ok := gameRuntime.CurrencySnapshot(name)
			if !ok {
				return nil, false
			}
			return snapshot, true
		},
	)
	opsHandler = ops.RegisterLocalCombatTargetEndpoint(
		opsHandler,
		func(name string) (any, bool) {
			snapshot, ok := gameRuntime.CombatTargetSnapshot(name)
			if !ok {
				return nil, false
			}
			return snapshot, true
		},
	)
	opsHandler = ops.RegisterLocalCharacterVisibilityEndpoint(
		opsHandler,
		func(name string) (any, bool) {
			snapshot, ok := gameRuntime.CharacterVisibilitySnapshot(name)
			if !ok {
				return nil, false
			}
			return snapshot, true
		},
	)
	opsHandler = ops.RegisterLocalCombatTargetsEndpoint(
		opsHandler,
		func() any { return gameRuntime.CombatTargetSnapshots() },
	)
	opsHandler = ops.RegisterLocalInteractionVisibilityEndpoint(
		opsHandler,
		func() any { return gameRuntime.InteractionVisibility() },
	)
	opsHandler = ops.RegisterLocalCharacterInteractionVisibilityEndpoint(
		opsHandler,
		func(name string) (any, bool) {
			snapshot, ok := gameRuntime.InteractionVisibilitySnapshot(name)
			if !ok {
				return nil, false
			}
			return snapshot, true
		},
	)
	opsHandler = ops.RegisterLocalStaticActorEndpoints(
		opsHandler,
		func() any { return gameRuntime.StaticActors() },
		func(name string, mapIndex uint32, x int32, y int32, raceNum uint32, interactionKind string, interactionRef string, combatProfile string) (any, bool) {
			actor, ok := gameRuntime.RegisterStaticActorWithInteractionAndCombatProfile(name, mapIndex, x, y, raceNum, interactionKind, interactionRef, combatProfile)
			if !ok {
				return nil, false
			}
			return actor, true
		},
	)
	opsHandler = ops.RegisterLocalStaticActorLookupAndMutationEndpoints(
		opsHandler,
		func(entityID uint64) (any, bool) {
			return gameRuntime.StaticActor(entityID)
		},
		func(entityID uint64) (any, bool) {
			return gameRuntime.RemoveStaticActor(entityID)
		},
		func(entityID uint64, name string, mapIndex uint32, x int32, y int32, raceNum uint32, interactionKind string, interactionRef string, combatProfile string) (any, bool) {
			return gameRuntime.UpdateStaticActorWithInteractionAndCombatProfile(entityID, name, mapIndex, x, y, raceNum, interactionKind, interactionRef, combatProfile)
		},
	)
	opsHandler = ops.RegisterLocalStaticActorCombatProfileEndpoint(opsHandler)
	opsHandler = ops.RegisterLocalInteractionDefinitionEndpoints(
		opsHandler,
		func() any { return gameRuntime.InteractionDefinitions() },
		func(definition interactionstore.Definition) (any, int) {
			definition, err := gameRuntime.CreateInteractionDefinition(definition)
			if err == nil {
				return definition, http.StatusOK
			}
			switch {
			case errors.Is(err, minimal.ErrInteractionDefinitionExists):
				return nil, http.StatusConflict
			case errors.Is(err, interactionstore.ErrInvalidSnapshot):
				return nil, http.StatusBadRequest
			default:
				return nil, http.StatusInternalServerError
			}
		},
	)
	opsHandler = ops.RegisterLocalInteractionDefinitionLookupEndpoint(
		opsHandler,
		func(kind string, ref string) (any, int) {
			definition, ok := gameRuntime.InteractionDefinition(kind, ref)
			if !ok {
				return nil, http.StatusNotFound
			}
			return definition, http.StatusOK
		},
	)
	opsHandler = ops.RegisterLocalInteractionDefinitionUpdateEndpoint(
		opsHandler,
		func(definition interactionstore.Definition) (any, int) {
			definition, err := gameRuntime.UpsertInteractionDefinition(definition)
			if err == nil {
				return definition, http.StatusOK
			}
			switch {
			case errors.Is(err, interactionstore.ErrInvalidSnapshot):
				return nil, http.StatusBadRequest
			default:
				return nil, http.StatusInternalServerError
			}
		},
	)
	opsHandler = ops.RegisterLocalInteractionDefinitionDeleteEndpoint(
		opsHandler,
		func(kind string, ref string) (any, int) {
			definition, err := gameRuntime.RemoveInteractionDefinition(kind, ref)
			if err == nil {
				return definition, http.StatusOK
			}
			switch {
			case errors.Is(err, minimal.ErrInteractionDefinitionNotFound):
				return nil, http.StatusNotFound
			case errors.Is(err, minimal.ErrInteractionDefinitionReferenced):
				return nil, http.StatusConflict
			case errors.Is(err, interactionstore.ErrInvalidSnapshot):
				return nil, http.StatusBadRequest
			default:
				return nil, http.StatusInternalServerError
			}
		},
	)
	opsHandler = ops.RegisterLocalContentBundleEndpoint(
		opsHandler,
		func() (any, int) {
			bundle, err := gameRuntime.ExportContentBundle()
			if err != nil {
				return nil, http.StatusInternalServerError
			}
			return bundle, http.StatusOK
		},
		func(bundle contentbundle.Bundle) (any, int) {
			imported, err := gameRuntime.ImportContentBundle(bundle)
			if err == nil {
				return imported, http.StatusOK
			}
			switch {
			case errors.Is(err, contentbundle.ErrInvalidBundle):
				return nil, http.StatusBadRequest
			default:
				return nil, http.StatusInternalServerError
			}
		},
	)
	exportContentBundleSummary := func() (any, int) {
		summary, err := gameRuntime.ExportContentBundleSummary()
		if err != nil {
			return nil, http.StatusInternalServerError
		}
		return summary, http.StatusOK
	}
	opsHandler = ops.RegisterLocalContentBundleSummaryEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleMapSummaryEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleMapStaticActorsEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleMapInteractableStaticActorsEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleMapQuestFlagRoutesEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleMapShopRoutesEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleMapWarpRoutesEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleMapOpenSafeboxRoutesEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleMapOpenCubeRoutesEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleMapSpawnGroupsEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleMapRewardDropsEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleStaticActorEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleSpawnGroupEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleCombatProfileEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleInteractableStaticActorEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleInteractionKindEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleInteractionDefinitionEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleItemTemplateEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleRewardDropEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleQuestStateEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleQuestStateCharacterEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleQuestStateQuestEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleQuestStateFlagEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleQuestFlagTriggerEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleShopCatalogEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleShopRouteEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleQuestFlagRouteEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleWarpDestinationEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleWarpRouteEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleOpenSafeboxRouteEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	opsHandler = ops.RegisterLocalContentBundleOpenCubeRouteEndpoint(
		opsHandler,
		exportContentBundleSummary,
	)
	previewContentBundleImport := func(bundle contentbundle.Bundle) (any, int) {
		preview, err := gameRuntime.PreviewContentBundleImport(bundle)
		if err != nil {
			return nil, http.StatusInternalServerError
		}
		return preview, http.StatusOK
	}
	opsHandler = ops.RegisterLocalContentBundleImportPreviewEndpoint(
		opsHandler,
		previewContentBundleImport,
	)
	opsHandler = ops.RegisterLocalContentBundleInteractionKindImportPreviewEndpoint(
		opsHandler,
		previewContentBundleImport,
	)
	opsHandler = ops.RegisterLocalContentBundleInteractionDefinitionImportPreviewEndpoint(
		opsHandler,
		previewContentBundleImport,
	)
	opsHandler = ops.RegisterLocalContentBundleStaticActorImportPreviewEndpoint(
		opsHandler,
		previewContentBundleImport,
	)
	opsHandler = ops.RegisterLocalContentBundleInteractableStaticActorImportPreviewEndpoint(
		opsHandler,
		previewContentBundleImport,
	)
	opsHandler = ops.RegisterLocalContentBundleMapImportPreviewEndpoint(
		opsHandler,
		previewContentBundleImport,
	)
	opsHandler = ops.RegisterLocalContentBundleItemTemplateImportPreviewEndpoint(
		opsHandler,
		previewContentBundleImport,
	)
	opsHandler = ops.RegisterLocalContentBundleShopCatalogImportPreviewEndpoint(
		opsHandler,
		previewContentBundleImport,
	)
	opsHandler = ops.RegisterLocalContentBundleWarpDestinationImportPreviewEndpoint(
		opsHandler,
		previewContentBundleImport,
	)
	opsHandler = ops.RegisterLocalContentBundleShopRouteImportPreviewEndpoint(
		opsHandler,
		previewContentBundleImport,
	)
	opsHandler = ops.RegisterLocalContentBundleQuestFlagRouteImportPreviewEndpoint(
		opsHandler,
		previewContentBundleImport,
	)
	opsHandler = ops.RegisterLocalContentBundleQuestFlagTriggerImportPreviewEndpoint(
		opsHandler,
		previewContentBundleImport,
	)
	opsHandler = ops.RegisterLocalContentBundleWarpRouteImportPreviewEndpoint(
		opsHandler,
		previewContentBundleImport,
	)
	opsHandler = ops.RegisterLocalContentBundleOpenSafeboxRouteImportPreviewEndpoint(
		opsHandler,
		previewContentBundleImport,
	)
	opsHandler = ops.RegisterLocalContentBundleOpenCubeRouteImportPreviewEndpoint(
		opsHandler,
		previewContentBundleImport,
	)
	opsHandler = ops.RegisterLocalContentBundleRewardDropImportPreviewEndpoint(
		opsHandler,
		previewContentBundleImport,
	)
	opsHandler = ops.RegisterLocalContentBundleSpawnGroupImportPreviewEndpoint(
		opsHandler,
		previewContentBundleImport,
	)
	opsHandler = ops.RegisterLocalContentBundleCombatProfileImportPreviewEndpoint(
		opsHandler,
		previewContentBundleImport,
	)
	opsHandler = ops.RegisterLocalContentBundleQuestStateImportPreviewEndpoint(
		opsHandler,
		previewContentBundleImport,
	)
	opsHandler = ops.RegisterLocalContentBundleQuestStateFlagImportPreviewEndpoint(
		opsHandler,
		previewContentBundleImport,
	)
	opsHandler = ops.RegisterLocalContentBundleQuestStateCharacterImportPreviewEndpoint(
		opsHandler,
		previewContentBundleImport,
	)
	opsHandler = ops.RegisterLocalContentBundleQuestStateQuestImportPreviewEndpoint(
		opsHandler,
		previewContentBundleImport,
	)
	opsHandler = ops.RegisterLocalContentBundleValidateEndpoint(opsHandler)
	if err := applyStartupTraceExporter(opsHandler); err != nil {
		logger.Error("invalid trace exporter configuration", "err", err)
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := applyStartupPrometheusExporter(opsHandler); err != nil {
		logger.Error("invalid prometheus exporter configuration", "err", err)
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	stopTrace := startGamedPeriodicTrace(ctx, observability.MountedOpsTrace(opsHandler), interval)
	err = service.RunWithOpsHandler(ctx, cfg, logger, gameRuntime.SessionFactory(), opsHandler)
	stopTrace()
	if err != nil {
		logger.Error("service stopped with error", "err", err)
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// gamedTraceExportInterval enables periodic export only when explicitly set.
// A one-second minimum bounds failure traffic; the upper bound catches mistakes.
func gamedTraceExportInterval() (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv("METIN2_GAMED_TRACE_EXPORT_INTERVAL"))
	if raw == "" {
		return 0, nil
	}
	interval, err := time.ParseDuration(raw)
	if err != nil || interval < time.Second || interval > 24*time.Hour {
		return 0, errors.New("periodic trace interval refused")
	}
	return interval, nil
}

// startGamedPeriodicTrace owns one serial worker. Waiting a full interval after
// every attempt prevents catch-up bursts after a slow or failing collector.
// Export has a 250ms request timeout; stop waits for any in-flight call.
func startGamedPeriodicTrace(ctx context.Context, trace *observability.OpsTrace, interval time.Duration) func() {
	if interval <= 0 || trace == nil || trace.Snapshot().Service != "gamed" || trace.Snapshot().Exporter != "loopback" {
		return func() {}
	}
	workerCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		timer := time.NewTimer(interval)
		defer timer.Stop()
		for {
			select {
			case <-workerCtx.Done():
				return
			case <-timer.C:
				if workerCtx.Err() != nil {
					return
				}
				trace.Export()
				timer.Reset(interval)
			}
		}
	}()
	return func() { cancel(); <-done }
}

// applyStartupTraceExporter configures only the trace already mounted by gamed.
// It never exports and never includes the configured value in an error.
func applyStartupTraceExporter(mux *http.ServeMux) error {
	raw := strings.TrimSpace(os.Getenv("METIN2_GAMED_TRACE_EXPORT_ENDPOINT"))
	if raw == "" {
		return nil
	}
	refused := errors.New("trace exporter configuration refused")
	trace := observability.MountedOpsTrace(mux)
	if trace == nil || trace.Snapshot().Service != "gamed" {
		return refused
	}
	exporter := observability.LoopbackTraceExporter{Endpoint: raw}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" || u.Opaque != "" || (u.Path != "" && u.Path != "/" && u.Path != "/v1/traces") || u.RawPath != "" || !exporter.Configured() {
		return refused
	}
	if strings.HasSuffix(u.Host, ":") {
		return refused
	}
	if port := u.Port(); port != "" {
		for _, c := range port {
			if c < '0' || c > '9' {
				return refused
			}
		}
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return refused
		}
	}
	trace.SetExporter(&exporter)
	return nil
}

// applyStartupPrometheusExporter chooses the loopback Prometheus exporter once,
// before the ops mux is served, on the same OpsMetrics document that the mux
// mounts at /local/metrics. Missing or blank config leaves
// /local/metrics/prometheus at 404 with an empty body. An invalid value, or a
// mux without the gamed metrics document, refuses startup with a constant
// error that does not echo the value.
func applyStartupPrometheusExporter(mux *http.ServeMux) error {
	return observability.ConfigureStartupPrometheusExporter("gamed", observability.MountedOpsMetrics(mux))
}
