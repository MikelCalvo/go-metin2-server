package minimal

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/contentbundle"
	"github.com/MikelCalvo/go-metin2-server/internal/interactionstore"
	itemcatalog "github.com/MikelCalvo/go-metin2-server/internal/itemstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	combatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/combat"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/queststate"
	"github.com/MikelCalvo/go-metin2-server/internal/staticstore"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

func TestGameRuntimeExportContentBundleBuildsDeterministicPortableBundle(t *testing.T) {
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := newMemoryInteractionDefinitionStore(t, []interactionstore.Definition{
		{Kind: interactionstore.KindTalk, Ref: "npc:village_guard", Text: "Keep your blade sharp."},
		{Kind: interactionstore.KindInfo, Ref: "lore:alchemist", Text: "The alchemist studies forgotten herbs."},
		{Kind: interactionstore.KindWarp, Ref: "npc:teleporter", MapIndex: 42, X: 1700, Y: 2800, Text: "Step through the gate."},
	})
	questStore := queststate.NewMemoryStore()
	if err := questStore.Save(queststate.Snapshot{Flags: []queststate.Flag{{Character: "QuestHero", QuestRef: "quest:first_steps", Name: "step", Value: 2}}}); err != nil {
		t.Fatalf("seed quest state store: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemAndQuestStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore, nil, questStore, nil)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	if _, ok := runtime.RegisterStaticActorWithInteraction("VillageGuard", 42, 1700, 2800, 20300, interactionstore.KindTalk, "npc:village_guard"); !ok {
		t.Fatal("expected talk static actor registration to succeed")
	}
	if _, ok := runtime.RegisterStaticActor("Blacksmith", 42, 1750, 2850, 20301); !ok {
		t.Fatal("expected plain static actor registration to succeed")
	}

	bundle, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("export content bundle: %v", err)
	}
	want := contentbundle.Bundle{
		StaticActors: []contentbundle.StaticActor{
			{Name: "Blacksmith", MapIndex: 42, X: 1750, Y: 2850, RaceNum: 20301},
			{Name: "VillageGuard", MapIndex: 42, X: 1700, Y: 2800, RaceNum: 20300, InteractionKind: interactionstore.KindTalk, InteractionRef: "npc:village_guard"},
		},
		QuestState: []queststate.Flag{{Character: "QuestHero", QuestRef: "quest:first_steps", Name: "step", Value: 2}},
		InteractionDefinitions: []interactionstore.Definition{
			{Kind: interactionstore.KindInfo, Ref: "lore:alchemist", Text: "The alchemist studies forgotten herbs."},
			{Kind: interactionstore.KindTalk, Ref: "npc:village_guard", Text: "Keep your blade sharp."},
			{Kind: interactionstore.KindWarp, Ref: "npc:teleporter", MapIndex: 42, X: 1700, Y: 2800, Text: "Step through the gate."},
		},
	}
	if !reflect.DeepEqual(bundle, want) {
		t.Fatalf("unexpected exported content bundle:\n got: %#v\nwant: %#v", bundle, want)
	}
}

func TestGameRuntimeExportContentBundleSummaryReturnsDeterministicCounts(t *testing.T) {
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := newMemoryInteractionDefinitionStore(t, []interactionstore.Definition{
		{Kind: interactionstore.KindInfo, Ref: "lore:unused", Text: "Unused lore kept for later QA."},
		{Kind: interactionstore.KindTalk, Ref: "npc:village_guard", Text: "Keep your blade sharp."},
	})
	questStore := queststate.NewMemoryStore()
	if err := questStore.Save(queststate.Snapshot{Flags: []queststate.Flag{
		{Character: "QuestHero", QuestRef: "quest:first_steps", Name: "step", Value: 2},
		{Character: "AnotherHero", QuestRef: "quest:first_steps", Name: "met_guard", Value: 1},
	}}); err != nil {
		t.Fatalf("seed quest state store: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemAndQuestStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore, nil, questStore, nil)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	if _, ok := runtime.RegisterStaticActorWithInteraction("VillageGuard", 42, 1700, 2800, 20300, interactionstore.KindTalk, "npc:village_guard"); !ok {
		t.Fatal("expected talk static actor registration to succeed")
	}
	if _, ok := runtime.RegisterStaticActor("Blacksmith", 42, 1750, 2850, 20301); !ok {
		t.Fatal("expected plain static actor registration to succeed")
	}

	summary, err := runtime.ExportContentBundleSummary()
	if err != nil {
		t.Fatalf("export content bundle summary: %v", err)
	}
	want := contentbundle.Summary{
		StaticActorCount:             2,
		InteractableStaticActorCount: 1,
		QuestStateFlagCount:          2,
		QuestStateCharacterCount:     2,
		QuestStateQuestCount:         1,
		QuestStateQuestRefs:          []string{"quest:first_steps"},
		QuestStateCharacters: []contentbundle.QuestStateCharacterSummary{
			{Character: "AnotherHero", FlagCount: 1, Flags: []queststate.FlagSnapshot{{QuestRef: "quest:first_steps", Name: "met_guard", Value: 1}}},
			{Character: "QuestHero", FlagCount: 1, Flags: []queststate.FlagSnapshot{{QuestRef: "quest:first_steps", Name: "step", Value: 2}}},
		},
		QuestStateQuests: []contentbundle.QuestStateQuestSummary{
			{QuestRef: "quest:first_steps", FlagCount: 2, Characters: []contentbundle.QuestStateCharacterSummary{
				{Character: "AnotherHero", FlagCount: 1, Flags: []queststate.FlagSnapshot{{QuestRef: "quest:first_steps", Name: "met_guard", Value: 1}}},
				{Character: "QuestHero", FlagCount: 1, Flags: []queststate.FlagSnapshot{{QuestRef: "quest:first_steps", Name: "step", Value: 2}}},
			}},
		},
		InteractionDefinitionCount:             2,
		ReferencedInteractionDefinitionCount:   1,
		UnreferencedInteractionDefinitionCount: 1,
		StaticActors: []contentbundle.StaticActor{
			{Name: "Blacksmith", MapIndex: 42, X: 1750, Y: 2850, RaceNum: 20301},
			{Name: "VillageGuard", MapIndex: 42, X: 1700, Y: 2800, RaceNum: 20300, InteractionKind: interactionstore.KindTalk, InteractionRef: "npc:village_guard"},
		},
		InteractionKinds: []contentbundle.InteractionKindSummary{
			{Kind: interactionstore.KindInfo, Count: 1, ReferencedCount: 0, UnreferencedCount: 1},
			{Kind: interactionstore.KindTalk, Count: 1, ReferencedCount: 1, UnreferencedCount: 0},
		},
		InteractionDefinitionPreviews: []contentbundle.InteractionDefinitionPreviewSummary{
			{Kind: interactionstore.KindInfo, Ref: "lore:unused", Preview: "Unused lore kept for later QA."},
			{Kind: interactionstore.KindTalk, Ref: "npc:village_guard", Preview: "Keep your blade sharp."},
		},
		ReferencedInteractionDefinitions: []contentbundle.InteractionDefinitionReferenceSummary{
			{Kind: interactionstore.KindTalk, Ref: "npc:village_guard"},
		},
		UnreferencedInteractionDefinitions: []contentbundle.InteractionDefinitionReferenceSummary{
			{Kind: interactionstore.KindInfo, Ref: "lore:unused"},
		},
		InteractableStaticActors: []contentbundle.InteractableStaticActorSummary{
			{Name: "VillageGuard", MapIndex: 42, X: 1700, Y: 2800, RaceNum: 20300, InteractionKind: interactionstore.KindTalk, InteractionRef: "npc:village_guard", Preview: "VillageGuard:\nKeep your blade sharp."},
		},
		Maps: []contentbundle.MapContentSummary{{MapIndex: 42, StaticActorCount: 2, InteractableStaticActorCount: 1, TalkActorCount: 1}},
	}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("unexpected exported content bundle summary:\n got: %#v\nwant: %#v", summary, want)
	}
}

func TestGameRuntimePreviewContentBundleImportReturnsDeltasWithoutMutatingRuntime(t *testing.T) {
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := newMemoryInteractionDefinitionStore(t, []interactionstore.Definition{
		{Kind: interactionstore.KindInfo, Ref: "lore:notice", Text: "Old notice."},
		{Kind: interactionstore.KindTalk, Ref: "npc:guide", Text: "Welcome."},
	})
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	if _, ok := runtime.RegisterStaticActorWithInteraction("VillageGuide", 42, 1700, 2800, 20300, interactionstore.KindTalk, "npc:guide"); !ok {
		t.Fatal("expected current guide static actor registration to succeed")
	}
	before, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("export content bundle before preview: %v", err)
	}

	preview, err := runtime.PreviewContentBundleImport(contentbundle.Bundle{
		StaticActors:  []contentbundle.StaticActor{{Name: "Merchant", MapIndex: 42, X: 1800, Y: 2900, RaceNum: 20302, InteractionKind: interactionstore.KindShopPreview, InteractionRef: "npc:merchant"}},
		ItemTemplates: defaultMerchantItemTemplates(),
		InteractionDefinitions: []interactionstore.Definition{
			{Kind: interactionstore.KindInfo, Ref: "lore:notice", Text: "New notice."},
			defaultMerchantCatalogDefinition(),
		},
	})
	if err != nil {
		t.Fatalf("preview content bundle import: %v", err)
	}
	defaultUseEffect := &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "consume:27001:+50"}
	wantDeltas := contentbundle.SummaryDeltas{
		StaticActorCount:             contentbundle.SummaryCountDelta{Current: 1, Candidate: 1, Delta: 0},
		InteractableStaticActorCount: contentbundle.SummaryCountDelta{Current: 1, Candidate: 1, Delta: 0},
		SpawnGroupCount:              contentbundle.SummaryCountDelta{},
		CombatProfileCount:           contentbundle.SummaryCountDelta{},
		ItemTemplateCount:            contentbundle.SummaryCountDelta{Current: 0, Candidate: 2, Delta: 2},
		ShopCatalogEntryCount:        contentbundle.SummaryCountDelta{Current: 0, Candidate: 3, Delta: 3},
		ShopCatalogs: []contentbundle.ShopCatalogDelta{{
			Kind:   interactionstore.KindShopPreview,
			Ref:    "npc:merchant",
			Change: "added",
			Candidate: &contentbundle.ShopCatalogSummary{
				Kind:       interactionstore.KindShopPreview,
				Ref:        "npc:merchant",
				Title:      "Village Merchant",
				EntryCount: 3,
				Entries: []contentbundle.ShopCatalogEntrySummary{
					{Slot: 0, ItemVnum: 27001, ItemName: "Small Red Potion", Count: 1, Price: 50, Stackable: true, MaxCount: 200, ShopBuyPrice: 5, UseEffect: defaultUseEffect},
					{Slot: 1, ItemVnum: 11200, ItemName: "Wooden Sword", Count: 1, Price: 500, Stackable: false, MaxCount: 1},
					{Slot: 2, ItemVnum: 27001, ItemName: "Small Red Potion", Count: 2, Price: 100, Stackable: true, MaxCount: 200, ShopBuyPrice: 5, UseEffect: defaultUseEffect},
				},
			},
		}},
		ShopRouteCount:                         contentbundle.SummaryCountDelta{Current: 0, Candidate: 1, Delta: 1},
		WarpDestinationCount:                   contentbundle.SummaryCountDelta{},
		WarpRouteCount:                         contentbundle.SummaryCountDelta{},
		RewardExperienceTotal:                  contentbundle.SummaryAmountDelta{},
		RewardGoldTotal:                        contentbundle.SummaryAmountDelta{},
		RewardDropItemCount:                    contentbundle.SummaryCountDelta{},
		InteractionDefinitionCount:             contentbundle.SummaryCountDelta{Current: 2, Candidate: 2, Delta: 0},
		ReferencedInteractionDefinitionCount:   contentbundle.SummaryCountDelta{Current: 1, Candidate: 1, Delta: 0},
		UnreferencedInteractionDefinitionCount: contentbundle.SummaryCountDelta{Current: 1, Candidate: 1, Delta: 0},
		StaticActors: []contentbundle.StaticActorDelta{
			{Change: "added", Candidate: &contentbundle.StaticActor{Name: "Merchant", MapIndex: 42, X: 1800, Y: 2900, RaceNum: 20302, InteractionKind: interactionstore.KindShopPreview, InteractionRef: "npc:merchant"}},
			{Change: "removed", Current: &contentbundle.StaticActor{Name: "VillageGuide", MapIndex: 42, X: 1700, Y: 2800, RaceNum: 20300, InteractionKind: interactionstore.KindTalk, InteractionRef: "npc:guide"}},
		},
		InteractableStaticActors: []contentbundle.InteractableStaticActorDelta{
			{Change: "added", Candidate: &contentbundle.InteractableStaticActorSummary{Name: "Merchant", MapIndex: 42, X: 1800, Y: 2900, RaceNum: 20302, InteractionKind: interactionstore.KindShopPreview, InteractionRef: "npc:merchant", Preview: defaultMerchantPreview}},
			{Change: "removed", Current: &contentbundle.InteractableStaticActorSummary{Name: "VillageGuide", MapIndex: 42, X: 1700, Y: 2800, RaceNum: 20300, InteractionKind: interactionstore.KindTalk, InteractionRef: "npc:guide", Preview: "VillageGuide:\nWelcome."}},
		},
		InteractionKinds: []contentbundle.InteractionKindDelta{
			{Kind: interactionstore.KindShopPreview, Count: contentbundle.SummaryCountDelta{Current: 0, Candidate: 1, Delta: 1}, ReferencedCount: contentbundle.SummaryCountDelta{Current: 0, Candidate: 1, Delta: 1}, UnreferencedCount: contentbundle.SummaryCountDelta{}},
			{Kind: interactionstore.KindTalk, Count: contentbundle.SummaryCountDelta{Current: 1, Candidate: 0, Delta: -1}, ReferencedCount: contentbundle.SummaryCountDelta{Current: 1, Candidate: 0, Delta: -1}, UnreferencedCount: contentbundle.SummaryCountDelta{}},
		},
		InteractionDefinitions: []contentbundle.InteractionDefinitionDelta{
			{Kind: interactionstore.KindInfo, Ref: "lore:notice", Change: "changed", CurrentPreview: "Old notice.", CandidatePreview: "New notice."},
			{Kind: interactionstore.KindShopPreview, Ref: "npc:merchant", Change: "added", CandidatePreview: defaultMerchantPreview},
			{Kind: interactionstore.KindTalk, Ref: "npc:guide", Change: "removed", CurrentPreview: "Welcome."},
		},
		ItemTemplates: []contentbundle.ItemTemplateDelta{
			{Vnum: 11200, Change: "added", Candidate: &itemcatalog.Template{Vnum: 11200, Name: "Wooden Sword", Stackable: false, MaxCount: 1}},
			{Vnum: 27001, Change: "added", Candidate: &itemcatalog.Template{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200, ShopBuyPrice: 5, UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "consume:27001:+50"}}},
		},
		ShopRoutes: []contentbundle.ShopRouteDelta{
			{ActorName: "Merchant", SourceMapIndex: 42, SourceX: 1800, SourceY: 2900, Ref: "npc:merchant", Change: "added", Candidate: &contentbundle.ShopRouteSummary{ActorName: "Merchant", SourceMapIndex: 42, SourceX: 1800, SourceY: 2900, Ref: "npc:merchant", Title: "Village Merchant", EntryCount: 3}},
		},
		Maps: []contentbundle.MapContentDelta{{
			MapIndex:                     42,
			StaticActorCount:             contentbundle.SummaryCountDelta{Current: 1, Candidate: 1, Delta: 0},
			InteractableStaticActorCount: contentbundle.SummaryCountDelta{Current: 1, Candidate: 1, Delta: 0},
			TalkActorCount:               contentbundle.SummaryCountDelta{Current: 1, Candidate: 0, Delta: -1},
			ShopPreviewActorCount:        contentbundle.SummaryCountDelta{Current: 0, Candidate: 1, Delta: 1},
			ShopCatalogEntryCount:        contentbundle.SummaryCountDelta{Current: 0, Candidate: 3, Delta: 3},
			StaticActors: []contentbundle.StaticActorDelta{
				{Change: "added", Candidate: &contentbundle.StaticActor{Name: "Merchant", MapIndex: 42, X: 1800, Y: 2900, RaceNum: 20302, InteractionKind: interactionstore.KindShopPreview, InteractionRef: "npc:merchant"}},
				{Change: "removed", Current: &contentbundle.StaticActor{Name: "VillageGuide", MapIndex: 42, X: 1700, Y: 2800, RaceNum: 20300, InteractionKind: interactionstore.KindTalk, InteractionRef: "npc:guide"}},
			},
			ShopRoutes: []contentbundle.ShopRouteDelta{
				{ActorName: "Merchant", SourceMapIndex: 42, SourceX: 1800, SourceY: 2900, Ref: "npc:merchant", Change: "added", Candidate: &contentbundle.ShopRouteSummary{ActorName: "Merchant", SourceMapIndex: 42, SourceX: 1800, SourceY: 2900, Ref: "npc:merchant", Title: "Village Merchant", EntryCount: 3}},
			},
		}},
	}
	if !reflect.DeepEqual(preview.Deltas, wantDeltas) {
		t.Fatalf("unexpected runtime import preview deltas:\n got: %#v\nwant: %#v", preview.Deltas, wantDeltas)
	}
	after, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("export content bundle after preview: %v", err)
	}
	if !reflect.DeepEqual(after, before) {
		t.Fatalf("expected preview not to mutate authored content:\n got: %#v\nwant: %#v", after, before)
	}
}

func TestGameRuntimeImportContentBundleRejectsNonCanonicalCombatProfileSnapshotIdentity(t *testing.T) {
	const profile = "PracticeRuntimeWolf"
	t.Cleanup(func() { worldruntime.UnregisterStaticActorCombatProfileForTest(profile) })
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	_, err = runtime.ImportContentBundle(contentbundle.Bundle{
		SpawnGroups: []contentbundle.SpawnGroup{{
			Ref:           "practice.runtime_noncanonical_wolf",
			Name:          "Runtime Noncanonical Wolf",
			MapIndex:      42,
			X:             1800,
			Y:             2900,
			RaceNum:       101,
			CombatProfile: profile,
		}},
		CombatProfiles: []worldruntime.StaticActorCombatProfileSnapshot{{
			Profile:               profile,
			MaxHP:                 24,
			DamagePerNormalAttack: 6,
			AttackValue:           8,
			DefenseValue:          2,
			RespawnDelayMs:        1500,
		}},
	})
	if !errors.Is(err, contentbundle.ErrInvalidBundle) {
		t.Fatalf("expected ErrInvalidBundle for non-canonical combat profile snapshot identity, got %v", err)
	}
	if worldruntime.ValidStaticActorCombatProfile(profile) {
		t.Fatalf("expected rejected non-canonical combat profile snapshot %q not to stay registered", profile)
	}
	if spawnGroups := runtime.SpawnGroups(); len(spawnGroups) != 0 {
		t.Fatalf("expected rejected non-canonical combat profile import not to materialize spawn groups, got %+v", spawnGroups)
	}
}

func TestGameRuntimeImportContentBundleRejectsOverflowingCombatProfileRespawnDelay(t *testing.T) {
	const profile = "practice_runtime_overflow_respawn_wolf"
	t.Cleanup(func() { worldruntime.UnregisterStaticActorCombatProfileForTest(profile) })
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	_, err = runtime.ImportContentBundle(contentbundle.Bundle{
		SpawnGroups: []contentbundle.SpawnGroup{{
			Ref:           "practice.runtime_overflow_respawn_wolf",
			Name:          "Runtime Overflow Respawn Wolf",
			MapIndex:      42,
			X:             1800,
			Y:             2900,
			RaceNum:       101,
			CombatProfile: profile,
		}},
		CombatProfiles: []worldruntime.StaticActorCombatProfileSnapshot{{
			Profile:        profile,
			MaxHP:          24,
			AttackValue:    8,
			DefenseValue:   2,
			RespawnDelayMs: int64(1<<63-1)/int64(time.Millisecond) + 1,
		}},
	})
	if !errors.Is(err, contentbundle.ErrInvalidBundle) {
		t.Fatalf("expected ErrInvalidBundle for overflowing runtime combat-profile respawn delay, got %v", err)
	}
	if worldruntime.ValidStaticActorCombatProfile(profile) {
		t.Fatalf("expected rejected overflowing combat profile snapshot %q not to stay registered", profile)
	}
	if spawnGroups := runtime.SpawnGroups(); len(spawnGroups) != 0 {
		t.Fatalf("expected rejected overflowing combat profile import not to materialize spawn groups, got %+v", spawnGroups)
	}
}

func TestGameRuntimeExportContentBundleSummaryIncludesSpawnGroupDetails(t *testing.T) {
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	_, err = runtime.ImportContentBundle(contentbundle.Bundle{SpawnGroups: []contentbundle.SpawnGroup{{
		Ref:              "practice.summary_mob",
		Name:             "SummaryMob",
		MapIndex:         42,
		X:                1800,
		Y:                2900,
		RaceNum:          101,
		CombatProfile:    string(worldruntime.StaticActorCombatProfileTrainingDummy),
		RewardExperience: 75,
		RewardGold:       60,
		RewardDropVnums:  []uint32{27002, 27001},
	}}, ItemTemplates: []itemcatalog.Template{
		{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200, ShopBuyPrice: 5},
		{Vnum: 27002, Name: "Small Blue Potion", Stackable: true, MaxCount: 200, ShopBuyPrice: 7},
	}})
	if err != nil {
		t.Fatalf("import spawn-group content bundle: %v", err)
	}

	summary, err := runtime.ExportContentBundleSummary()
	if err != nil {
		t.Fatalf("export content bundle summary: %v", err)
	}
	want := []contentbundle.SpawnGroupReferenceSummary{
		{Ref: "practice.summary_mob", Name: "SummaryMob", MapIndex: 42, X: 1800, Y: 2900, RaceNum: 101, CombatProfile: string(worldruntime.StaticActorCombatProfileTrainingDummy), RewardExperience: 75, RewardGold: 60, RewardDropVnums: []uint32{27001, 27002}, RewardDropItems: []contentbundle.RewardDropItemSummary{
			{ItemVnum: 27001, ItemName: "Small Red Potion", Stackable: true, MaxCount: 200, ShopBuyPrice: 5},
			{ItemVnum: 27002, ItemName: "Small Blue Potion", Stackable: true, MaxCount: 200, ShopBuyPrice: 7},
		}},
	}
	if !reflect.DeepEqual(summary.SpawnGroups, want) {
		t.Fatalf("unexpected runtime summary spawn groups:\n got: %#v\nwant: %#v", summary.SpawnGroups, want)
	}
	if summary.RewardExperienceTotal != 75 {
		t.Fatalf("expected reward experience total 75, got %d", summary.RewardExperienceTotal)
	}
	if summary.RewardGoldTotal != 60 {
		t.Fatalf("expected reward gold total 60, got %d", summary.RewardGoldTotal)
	}
	if summary.RewardDropItemCount != 2 {
		t.Fatalf("expected reward drop item count 2, got %d", summary.RewardDropItemCount)
	}
	wantDrops := []contentbundle.RewardDropAggregateSummary{
		{ItemVnum: 27001, ItemName: "Small Red Potion", SourceCount: 1, Stackable: true, MaxCount: 200, ShopBuyPrice: 5},
		{ItemVnum: 27002, ItemName: "Small Blue Potion", SourceCount: 1, Stackable: true, MaxCount: 200, ShopBuyPrice: 7},
	}
	if !reflect.DeepEqual(summary.RewardDrops, wantDrops) {
		t.Fatalf("unexpected runtime summary reward drops:\n got: %#v\nwant: %#v", summary.RewardDrops, wantDrops)
	}
	wantMaps := []contentbundle.MapContentSummary{{MapIndex: 42, SpawnGroupCount: 1, RewardExperienceTotal: 75, RewardGoldTotal: 60, RewardDropItemCount: 2}}
	if !reflect.DeepEqual(summary.Maps, wantMaps) {
		t.Fatalf("unexpected runtime summary per-map reward audit:\n got: %#v\nwant: %#v", summary.Maps, wantMaps)
	}
}

func TestGameRuntimeExportContentBundleSummaryIncludesPortableCombatProfiles(t *testing.T) {
	const profile = "practice_summary_profile"
	worldruntime.UnregisterStaticActorCombatProfileForTest(profile)
	t.Cleanup(func() { worldruntime.UnregisterStaticActorCombatProfileForTest(profile) })

	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	_, err = runtime.ImportContentBundle(contentbundle.Bundle{
		SpawnGroups: []contentbundle.SpawnGroup{{
			Ref:           "practice.summary_profile_mob",
			Name:          "SummaryProfileMob",
			MapIndex:      42,
			X:             1800,
			Y:             2900,
			RaceNum:       101,
			CombatProfile: profile,
		}},
		CombatProfiles: []worldruntime.StaticActorCombatProfileSnapshot{{
			Profile:               profile,
			MaxHP:                 24,
			DamagePerNormalAttack: 3,
			AttackValue:           7,
			DefenseValue:          4,
			Level:                 4,
			Rank:                  1,
			RespawnDelayMs:        1500,
		}},
	})
	if err != nil {
		t.Fatalf("import spawn-group content bundle with combat profile: %v", err)
	}

	summary, err := runtime.ExportContentBundleSummary()
	if err != nil {
		t.Fatalf("export content bundle summary with combat profile: %v", err)
	}
	want := []worldruntime.StaticActorCombatProfileSnapshot{{
		Profile:               profile,
		MaxHP:                 24,
		DamagePerNormalAttack: 3,
		AttackValue:           7,
		DefenseValue:          4,
		Level:                 4,
		Rank:                  1,
		RespawnDelayMs:        1500,
	}}
	if !reflect.DeepEqual(summary.CombatProfiles, want) {
		t.Fatalf("unexpected runtime summary combat profiles:\n got: %#v\nwant: %#v", summary.CombatProfiles, want)
	}
}

func TestGameRuntimeImportOpenMallValidatesBeforeMutation(t *testing.T) {
	runtime, err := newGameRuntimeWithStoresAndTransferTriggers(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticstore.NewMemoryStore(), interactionstore.NewMemoryStore(), nil)
	if err != nil {
		t.Fatal(err)
	}
	bundle := contentbundle.Bundle{StaticActors: []contentbundle.StaticActor{{Name: "Mall", MapIndex: 1, X: 1100, Y: 2100, RaceNum: 20001, InteractionKind: interactionstore.KindOpenMall, InteractionRef: "npc:mall"}}, InteractionDefinitions: []interactionstore.Definition{{Kind: interactionstore.KindOpenMall, Ref: "npc:mall", Size: 2}}}
	if _, err := runtime.ImportContentBundle(bundle); err != nil {
		t.Fatalf("import: %v", err)
	}
	before, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []contentbundle.Bundle{
		{StaticActors: bundle.StaticActors},
		{StaticActors: bundle.StaticActors, InteractionDefinitions: []interactionstore.Definition{{Kind: interactionstore.KindOpenMall, Ref: "npc:mall", Size: 4}}},
	} {
		if _, err := runtime.ImportContentBundle(bad); !errors.Is(err, contentbundle.ErrInvalidBundle) {
			t.Fatalf("invalid import: %v", err)
		}
		after, err := runtime.ExportContentBundle()
		if err != nil || !reflect.DeepEqual(after, before) {
			t.Fatalf("mutated after invalid import: %#v %v", after, err)
		}
	}
}

func TestGameRuntimeImportContentBundleReplacesRuntimeStateAndPersistsStores(t *testing.T) {
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	questStateStore := queststate.NewMemoryStore()
	if err := interactionStore.Save(interactionstore.Snapshot{Definitions: []interactionstore.Definition{{Kind: interactionstore.KindInfo, Ref: "old:lore", Text: "Old lore."}}}); err != nil {
		t.Fatalf("save old interaction definitions: %v", err)
	}
	if err := questStateStore.Save(queststate.Snapshot{Flags: []queststate.Flag{{Character: "OldHero", QuestRef: "quest:first_steps", Name: "step", Value: 1}}}); err != nil {
		t.Fatalf("save old quest state: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemAndQuestStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore, nil, questStateStore, nil)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	if _, ok := runtime.RegisterStaticActorWithInteraction("OldGuard", 1, 1200, 2200, 20300, interactionstore.KindInfo, "old:lore"); !ok {
		t.Fatal("expected old static actor registration to succeed")
	}

	imported, err := runtime.ImportContentBundle(contentbundle.Bundle{
		StaticActors:           []contentbundle.StaticActor{{Name: "VillageGuard", MapIndex: 42, X: 1700, Y: 2800, RaceNum: 20300, InteractionKind: interactionstore.KindTalk, InteractionRef: "npc:village_guard"}},
		QuestState:             []queststate.Flag{{Character: "QuestHero", QuestRef: "quest:first_steps", Name: "step", Value: 2}},
		InteractionDefinitions: []interactionstore.Definition{{Kind: interactionstore.KindTalk, Ref: "npc:village_guard", Text: "Keep your blade sharp."}},
	})
	if err != nil {
		t.Fatalf("import content bundle: %v", err)
	}
	wantBundle := contentbundle.Bundle{
		StaticActors:           []contentbundle.StaticActor{{Name: "VillageGuard", MapIndex: 42, X: 1700, Y: 2800, RaceNum: 20300, InteractionKind: interactionstore.KindTalk, InteractionRef: "npc:village_guard"}},
		QuestState:             []queststate.Flag{{Character: "QuestHero", QuestRef: "quest:first_steps", Name: "step", Value: 2}},
		InteractionDefinitions: []interactionstore.Definition{{Kind: interactionstore.KindTalk, Ref: "npc:village_guard", Text: "Keep your blade sharp."}},
	}
	if !reflect.DeepEqual(imported, wantBundle) {
		t.Fatalf("unexpected imported bundle:\n got: %#v\nwant: %#v", imported, wantBundle)
	}
	if bundle, err := runtime.ExportContentBundle(); err != nil {
		t.Fatalf("re-export content bundle: %v", err)
	} else if !reflect.DeepEqual(bundle, wantBundle) {
		t.Fatalf("unexpected re-exported content bundle:\n got: %#v\nwant: %#v", bundle, wantBundle)
	}
	persistedDefs, err := interactionStore.Load()
	if err != nil {
		t.Fatalf("load persisted interaction definitions: %v", err)
	}
	if !reflect.DeepEqual(persistedDefs, interactionstore.Snapshot{Definitions: wantBundle.InteractionDefinitions}) {
		t.Fatalf("unexpected persisted interaction definitions after import:\n got: %#v\nwant: %#v", persistedDefs, interactionstore.Snapshot{Definitions: wantBundle.InteractionDefinitions})
	}
	persistedActors, err := staticActorStore.Load()
	if err != nil {
		t.Fatalf("load persisted static actors: %v", err)
	}
	if len(persistedActors.StaticActors) != 1 || persistedActors.StaticActors[0].Name != "VillageGuard" || persistedActors.StaticActors[0].EntityID == 0 || persistedActors.StaticActors[0].InteractionRef != "npc:village_guard" {
		t.Fatalf("unexpected persisted static actors after import: %#v", persistedActors)
	}
	persistedQuestState, err := questStateStore.Load()
	if err != nil {
		t.Fatalf("load persisted quest state: %v", err)
	}
	wantQuestState := queststate.Snapshot{Flags: []queststate.Flag{{Character: "QuestHero", QuestRef: "quest:first_steps", Name: "step", Value: 2}}}
	if !reflect.DeepEqual(persistedQuestState, wantQuestState) {
		t.Fatalf("unexpected persisted quest state after import:\n got: %#v\nwant: %#v", persistedQuestState, wantQuestState)
	}
}

func TestGameRuntimeImportContentBundlePersistsBundledItemTemplates(t *testing.T) {
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	itemStore := itemcatalog.NewMemoryStore()
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	imported, err := runtime.ImportContentBundle(contentbundle.Bundle{
		StaticActors:           []contentbundle.StaticActor{{Name: "Merchant", MapIndex: 42, X: 1700, Y: 2800, RaceNum: 20300, InteractionKind: interactionstore.KindShopPreview, InteractionRef: "npc:merchant"}},
		ItemTemplates:          defaultMerchantItemTemplates(),
		InteractionDefinitions: []interactionstore.Definition{defaultMerchantCatalogDefinition()},
	})
	if err != nil {
		t.Fatalf("import content bundle with item templates: %v", err)
	}
	wantBundle := contentbundle.Bundle{
		StaticActors:           []contentbundle.StaticActor{{Name: "Merchant", MapIndex: 42, X: 1700, Y: 2800, RaceNum: 20300, InteractionKind: interactionstore.KindShopPreview, InteractionRef: "npc:merchant"}},
		ItemTemplates:          defaultMerchantItemTemplates(),
		InteractionDefinitions: []interactionstore.Definition{defaultMerchantCatalogDefinition()},
	}
	if !reflect.DeepEqual(imported, wantBundle) {
		t.Fatalf("unexpected imported bundle with item templates:\n got: %#v\nwant: %#v", imported, wantBundle)
	}
	if exported, err := runtime.ExportContentBundle(); err != nil {
		t.Fatalf("export content bundle with item templates: %v", err)
	} else if !reflect.DeepEqual(exported, wantBundle) {
		t.Fatalf("unexpected exported bundle with item templates:\n got: %#v\nwant: %#v", exported, wantBundle)
	}
	persisted, err := itemStore.Load()
	if err != nil {
		t.Fatalf("load persisted item templates: %v", err)
	}
	if !reflect.DeepEqual(persisted, itemcatalog.Snapshot{Templates: defaultMerchantItemTemplates()}) {
		t.Fatalf("unexpected persisted item templates:\n got: %#v\nwant: %#v", persisted, itemcatalog.Snapshot{Templates: defaultMerchantItemTemplates()})
	}
}

func TestGameRuntimeImportContentBundleRejectsShopCatalogEntriesThatDoNotFitShopStartCarriersWithoutMutatingRuntime(t *testing.T) {
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	itemStore := itemcatalog.NewMemoryStore()
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	initial := contentbundle.Bundle{StaticActors: []contentbundle.StaticActor{{Name: "VillageGuide", MapIndex: 42, X: 1700, Y: 2800, RaceNum: 20300}}}
	if _, err := runtime.ImportContentBundle(initial); err != nil {
		t.Fatalf("import initial content bundle: %v", err)
	}
	previous, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("export previous content bundle: %v", err)
	}

	_, err = runtime.ImportContentBundle(contentbundle.Bundle{
		StaticActors: []contentbundle.StaticActor{{Name: "Merchant", MapIndex: 42, X: 1700, Y: 2800, RaceNum: 20300, InteractionKind: interactionstore.KindShopPreview, InteractionRef: "npc:merchant"}},
		ItemTemplates: []itemcatalog.Template{{
			Vnum:         27001,
			Name:         "Small Red Potion",
			Stackable:    true,
			MaxCount:     200,
			ShopBuyPrice: 5,
		}},
		InteractionDefinitions: []interactionstore.Definition{{
			Kind:  interactionstore.KindShopPreview,
			Ref:   "npc:merchant",
			Title: "Village Merchant",
			Catalog: []interactionstore.MerchantCatalogEntry{{
				Slot:     0,
				ItemVnum: 27001,
				Price:    interactionstore.MerchantCatalogMaxEntryPrice + 1,
				Count:    1,
			}},
		}},
	})
	if !errors.Is(err, contentbundle.ErrInvalidBundle) {
		t.Fatalf("expected ErrInvalidBundle for over-uint32 shop catalog price, got %v", err)
	}
	current, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("re-export content bundle after failed shop catalog carrier import: %v", err)
	}
	if !reflect.DeepEqual(current, previous) {
		t.Fatalf("expected runtime content bundle to remain unchanged after failed shop catalog carrier import:\n got: %#v\nwant: %#v", current, previous)
	}
}

func TestGameRuntimeImportContentBundleRoundTripsAuthoredMultiTabShopPreview(t *testing.T) {
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	itemStore := itemcatalog.NewMemoryStore()
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	definition := interactionstore.Definition{
		Kind:  interactionstore.KindShopPreview,
		Ref:   "npc:multi_tab_merchant",
		Title: "Village Supplies",
		Tabs: []interactionstore.MerchantCatalogTab{
			{Name: "Potions", CoinType: interactionstore.ShopCoinTypeGold},
			{Name: "Weapons", CoinType: interactionstore.ShopCoinTypeGold},
		},
		Catalog: []interactionstore.MerchantCatalogEntry{
			{Tab: 0, Slot: 0, ItemVnum: 27001, Price: 50, Count: 1},
			{Tab: 1, Slot: 0, ItemVnum: 11200, Price: 500, Count: 1},
		},
	}
	bundle := contentbundle.Bundle{
		StaticActors:           []contentbundle.StaticActor{{Name: "TabbedMerchant", MapIndex: 42, X: 1700, Y: 2800, RaceNum: 20300, InteractionKind: interactionstore.KindShopPreview, InteractionRef: definition.Ref}},
		ItemTemplates:          defaultMerchantItemTemplates(),
		InteractionDefinitions: []interactionstore.Definition{definition},
	}
	if _, err := runtime.ImportContentBundle(bundle); err != nil {
		t.Fatalf("import multi-tab merchant content bundle: %v", err)
	}
	exported, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("export multi-tab merchant content bundle: %v", err)
	}
	if !reflect.DeepEqual(exported, bundle) {
		t.Fatalf("unexpected multi-tab merchant bundle round trip:\n got: %#v\nwant: %#v", exported, bundle)
	}
}

func TestGameRuntimeExportContentBundleSummaryIncludesItemTemplateDetails(t *testing.T) {
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	itemStore := itemcatalog.NewMemoryStore()
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	_, err = runtime.ImportContentBundle(contentbundle.Bundle{
		StaticActors:           []contentbundle.StaticActor{{Name: "Merchant", MapIndex: 42, X: 1700, Y: 2800, RaceNum: 20300, InteractionKind: interactionstore.KindShopPreview, InteractionRef: "npc:merchant"}},
		ItemTemplates:          defaultMerchantItemTemplates(),
		InteractionDefinitions: []interactionstore.Definition{defaultMerchantCatalogDefinition()},
	})
	if err != nil {
		t.Fatalf("import merchant content bundle: %v", err)
	}

	summary, err := runtime.ExportContentBundleSummary()
	if err != nil {
		t.Fatalf("export content bundle summary with item templates: %v", err)
	}
	want := []contentbundle.ItemTemplateReferenceSummary{
		{Vnum: 11200, Name: "Wooden Sword", Stackable: false, MaxCount: 1},
		{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200, ShopBuyPrice: 5, UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "consume:27001:+50"}},
	}
	if !reflect.DeepEqual(summary.ItemTemplates, want) {
		t.Fatalf("unexpected runtime summary item templates:\n got: %#v\nwant: %#v", summary.ItemTemplates, want)
	}
}

func TestGameRuntimeExportContentBundleSummaryIncludesShopSellPriceMetadata(t *testing.T) {
	const shopSellPrice uint64 = 13
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	itemStore := itemcatalog.NewMemoryStore()
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	_, err = runtime.ImportContentBundle(contentbundle.Bundle{
		SpawnGroups: []contentbundle.SpawnGroup{{
			Ref:             "practice.sell_price_reward",
			Name:            "Sell Price Reward",
			MapIndex:        42,
			X:               1800,
			Y:               2900,
			RaceNum:         101,
			CombatProfile:   worldruntime.StaticActorCombatProfilePracticeMob,
			RewardDropVnums: []uint32{27001},
		}},
		ItemTemplates: []itemcatalog.Template{{
			Vnum:          27001,
			Name:          "Sell Price Potion",
			Stackable:     true,
			MaxCount:      200,
			ShopBuyPrice:  5,
			ShopSellPrice: shopSellPrice,
		}},
		InteractionDefinitions: []interactionstore.Definition{{
			Kind:  interactionstore.KindShopPreview,
			Ref:   "npc:sell_price_merchant",
			Title: "Sell Price Merchant",
			Catalog: []interactionstore.MerchantCatalogEntry{
				{Slot: 0, ItemVnum: 27001, Price: 50, Count: 2},
			},
		}},
	})
	if err != nil {
		t.Fatalf("import shop-sell-price content bundle: %v", err)
	}

	summary, err := runtime.ExportContentBundleSummary()
	if err != nil {
		t.Fatalf("export content bundle summary with shop sell price: %v", err)
	}
	wantTemplates := []contentbundle.ItemTemplateReferenceSummary{{Vnum: 27001, Name: "Sell Price Potion", Stackable: true, MaxCount: 200, ShopBuyPrice: 5, ShopSellPrice: shopSellPrice}}
	if !reflect.DeepEqual(summary.ItemTemplates, wantTemplates) {
		t.Fatalf("unexpected runtime summary item-template shop sell price:\n got: %#v\nwant: %#v", summary.ItemTemplates, wantTemplates)
	}
	wantCatalogs := []contentbundle.ShopCatalogSummary{{
		Kind:       interactionstore.KindShopPreview,
		Ref:        "npc:sell_price_merchant",
		Title:      "Sell Price Merchant",
		EntryCount: 1,
		Entries: []contentbundle.ShopCatalogEntrySummary{
			{Slot: 0, ItemVnum: 27001, ItemName: "Sell Price Potion", Count: 2, Price: 50, Stackable: true, MaxCount: 200, ShopBuyPrice: 5, ShopSellPrice: shopSellPrice},
		},
	}}
	if !reflect.DeepEqual(summary.ShopCatalogs, wantCatalogs) {
		t.Fatalf("unexpected runtime summary shop-catalog shop sell price:\n got: %#v\nwant: %#v", summary.ShopCatalogs, wantCatalogs)
	}
	wantSpawnGroups := []contentbundle.SpawnGroupReferenceSummary{{
		Ref:             "practice.sell_price_reward",
		Name:            "Sell Price Reward",
		MapIndex:        42,
		X:               1800,
		Y:               2900,
		RaceNum:         101,
		CombatProfile:   worldruntime.StaticActorCombatProfilePracticeMob,
		RewardDropVnums: []uint32{27001},
		RewardDropItems: []contentbundle.RewardDropItemSummary{{ItemVnum: 27001, ItemName: "Sell Price Potion", Stackable: true, MaxCount: 200, ShopBuyPrice: 5, ShopSellPrice: shopSellPrice}},
	}}
	if !reflect.DeepEqual(summary.SpawnGroups, wantSpawnGroups) {
		t.Fatalf("unexpected runtime summary spawn-group shop sell price:\n got: %#v\nwant: %#v", summary.SpawnGroups, wantSpawnGroups)
	}
	wantRewardDrops := []contentbundle.RewardDropAggregateSummary{{ItemVnum: 27001, ItemName: "Sell Price Potion", SourceCount: 1, Stackable: true, MaxCount: 200, ShopBuyPrice: 5, ShopSellPrice: shopSellPrice}}
	if !reflect.DeepEqual(summary.RewardDrops, wantRewardDrops) {
		t.Fatalf("unexpected runtime summary reward-drop shop sell price:\n got: %#v\nwant: %#v", summary.RewardDrops, wantRewardDrops)
	}
}

func TestGameRuntimeExportContentBundleSummaryIncludesMerchantAntiFlagMetadata(t *testing.T) {
	const buyRejectMessage = "The merchant will not sell this guarded potion to you."
	const sellRejectMessage = "The merchant refuses this guarded potion."
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	itemStore := itemcatalog.NewMemoryStore()
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	_, err = runtime.ImportContentBundle(contentbundle.Bundle{
		SpawnGroups: []contentbundle.SpawnGroup{{
			Ref:             "practice.guarded_reward",
			Name:            "Guarded Reward",
			MapIndex:        42,
			X:               1800,
			Y:               2900,
			RaceNum:         101,
			CombatProfile:   worldruntime.StaticActorCombatProfilePracticeMob,
			RewardDropVnums: []uint32{27001},
		}},
		ItemTemplates: []itemcatalog.Template{{
			Vnum:           27001,
			Name:           "Guarded Potion",
			Stackable:      true,
			MaxCount:       200,
			ShopBuyPrice:   5,
			ShopSellPrice:  2,
			AntiGet:        true,
			AntiSell:       true,
			BuyRejectText:  buyRejectMessage,
			SellRejectText: sellRejectMessage,
		}},
		InteractionDefinitions: []interactionstore.Definition{{
			Kind:  interactionstore.KindShopPreview,
			Ref:   "npc:guarded_merchant",
			Title: "Guarded Merchant",
			Catalog: []interactionstore.MerchantCatalogEntry{
				{Slot: 0, ItemVnum: 27001, Price: 50, Count: 2},
			},
		}},
	})
	if err != nil {
		t.Fatalf("import merchant anti-flag content bundle: %v", err)
	}

	summary, err := runtime.ExportContentBundleSummary()
	if err != nil {
		t.Fatalf("export content bundle summary with merchant anti flags: %v", err)
	}
	if !summary.ItemTemplates[0].AntiGet || !summary.ItemTemplates[0].AntiSell {
		t.Fatalf("expected runtime item-template anti_get/anti_sell flags, got %+v", summary.ItemTemplates)
	}
	if !summary.ShopCatalogs[0].Entries[0].AntiGet || !summary.ShopCatalogs[0].Entries[0].AntiSell {
		t.Fatalf("expected runtime shop-catalog anti_get/anti_sell flags, got %+v", summary.ShopCatalogs)
	}
	if !summary.SpawnGroups[0].RewardDropItems[0].AntiGet || !summary.SpawnGroups[0].RewardDropItems[0].AntiSell {
		t.Fatalf("expected runtime spawn reward-drop anti_get/anti_sell flags, got %+v", summary.SpawnGroups)
	}
	if !summary.RewardDrops[0].AntiGet || !summary.RewardDrops[0].AntiSell {
		t.Fatalf("expected runtime aggregate reward-drop anti_get/anti_sell flags, got %+v", summary.RewardDrops)
	}
}

func TestGameRuntimeExportContentBundleSummaryIncludesDirectUseGuardMetadata(t *testing.T) {
	const useRejectMessage = "This quest-sealed potion cannot be used yet."
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	itemStore := itemcatalog.NewMemoryStore()
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	_, err = runtime.ImportContentBundle(contentbundle.Bundle{
		SpawnGroups: []contentbundle.SpawnGroup{{
			Ref:             "practice.quest_sealed_reward",
			Name:            "Quest Sealed Reward",
			MapIndex:        42,
			X:               1800,
			Y:               2900,
			RaceNum:         101,
			CombatProfile:   worldruntime.StaticActorCombatProfilePracticeMob,
			RewardDropVnums: []uint32{27001},
		}},
		ItemTemplates: []itemcatalog.Template{{
			Vnum:             27001,
			Name:             "Quest-Sealed Potion",
			Stackable:        true,
			MaxCount:         200,
			ShopBuyPrice:     5,
			ConfirmWhenUse:   true,
			QuestUse:         true,
			QuestUseMultiple: true,
			Applicable:       true,
			UseEffect:        &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "quest-sealed-use"},
			UseRejectText:    useRejectMessage,
		}},
		InteractionDefinitions: []interactionstore.Definition{{
			Kind:  interactionstore.KindShopPreview,
			Ref:   "npc:quest_sealed_merchant",
			Title: "Quest Sealed Merchant",
			Catalog: []interactionstore.MerchantCatalogEntry{
				{Slot: 0, ItemVnum: 27001, Price: 50, Count: 2},
			},
		}},
	})
	if err != nil {
		t.Fatalf("import direct-use guard content bundle: %v", err)
	}

	summary, err := runtime.ExportContentBundleSummary()
	if err != nil {
		t.Fatalf("export content bundle summary with direct-use guards: %v", err)
	}
	if !summary.ItemTemplates[0].ConfirmWhenUse || !summary.ItemTemplates[0].QuestUse || !summary.ItemTemplates[0].QuestUseMultiple || !summary.ItemTemplates[0].Applicable || summary.ItemTemplates[0].UseRejectMessage != useRejectMessage {
		t.Fatalf("expected runtime item-template direct-use guard metadata, got %+v", summary.ItemTemplates)
	}
	if !summary.ShopCatalogs[0].Entries[0].ConfirmWhenUse || !summary.ShopCatalogs[0].Entries[0].QuestUse || !summary.ShopCatalogs[0].Entries[0].QuestUseMultiple || !summary.ShopCatalogs[0].Entries[0].Applicable || summary.ShopCatalogs[0].Entries[0].UseRejectMessage != useRejectMessage {
		t.Fatalf("expected runtime shop-catalog direct-use guard metadata, got %+v", summary.ShopCatalogs)
	}
	if !summary.SpawnGroups[0].RewardDropItems[0].ConfirmWhenUse || !summary.SpawnGroups[0].RewardDropItems[0].QuestUse || !summary.SpawnGroups[0].RewardDropItems[0].QuestUseMultiple || !summary.SpawnGroups[0].RewardDropItems[0].Applicable || summary.SpawnGroups[0].RewardDropItems[0].UseRejectMessage != useRejectMessage {
		t.Fatalf("expected runtime spawn reward-drop direct-use guard metadata, got %+v", summary.SpawnGroups)
	}
	if !summary.RewardDrops[0].ConfirmWhenUse || !summary.RewardDrops[0].QuestUse || !summary.RewardDrops[0].QuestUseMultiple || !summary.RewardDrops[0].Applicable || summary.RewardDrops[0].UseRejectMessage != useRejectMessage {
		t.Fatalf("expected runtime aggregate reward-drop direct-use guard metadata, got %+v", summary.RewardDrops)
	}
}

func TestGameRuntimeExportContentBundleSummaryIncludesWarpDestinationDetails(t *testing.T) {
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	_, err = runtime.ImportContentBundle(contentbundle.Bundle{
		StaticActors: []contentbundle.StaticActor{{Name: "Teleporter", MapIndex: 42, X: 1850, Y: 2950, RaceNum: 20303, InteractionKind: interactionstore.KindWarp, InteractionRef: "npc:teleporter"}},
		InteractionDefinitions: []interactionstore.Definition{
			{Kind: interactionstore.KindWarp, Ref: "npc:teleporter", Text: "Step through the gate.", MapIndex: 7, X: 1300, Y: 2300},
			{Kind: interactionstore.KindInfo, Ref: "lore:unused", Text: "Unused lore kept for later QA."},
		},
	})
	if err != nil {
		t.Fatalf("import warp content bundle: %v", err)
	}

	summary, err := runtime.ExportContentBundleSummary()
	if err != nil {
		t.Fatalf("export content bundle summary with warp destination: %v", err)
	}
	want := []contentbundle.WarpDestinationSummary{{Kind: interactionstore.KindWarp, Ref: "npc:teleporter", Text: "Step through the gate.", MapIndex: 7, X: 1300, Y: 2300}}
	if summary.WarpDestinationCount != len(want) {
		t.Fatalf("expected %d warp destinations, got %d", len(want), summary.WarpDestinationCount)
	}
	if !reflect.DeepEqual(summary.WarpDestinations, want) {
		t.Fatalf("unexpected runtime summary warp destinations:\n got: %#v\nwant: %#v", summary.WarpDestinations, want)
	}
	wantRoutes := []contentbundle.WarpRouteSummary{{ActorName: "Teleporter", SourceMapIndex: 42, SourceX: 1850, SourceY: 2950, Ref: "npc:teleporter", Text: "Step through the gate.", TargetMapIndex: 7, TargetX: 1300, TargetY: 2300}}
	if summary.WarpRouteCount != len(wantRoutes) {
		t.Fatalf("expected %d warp routes, got %d", len(wantRoutes), summary.WarpRouteCount)
	}
	if !reflect.DeepEqual(summary.WarpRoutes, wantRoutes) {
		t.Fatalf("unexpected runtime summary warp routes:\n got: %#v\nwant: %#v", summary.WarpRoutes, wantRoutes)
	}
}

func TestGameRuntimeImportContentBundleRejectsDanglingInteractionReference(t *testing.T) {
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	if _, err := runtime.ImportContentBundle(contentbundle.Bundle{StaticActors: []contentbundle.StaticActor{{Name: "VillageGuard", MapIndex: 42, X: 1700, Y: 2800, RaceNum: 20300, InteractionKind: interactionstore.KindTalk, InteractionRef: "npc:village_guard"}}}); !errors.Is(err, contentbundle.ErrInvalidBundle) {
		t.Fatalf("expected ErrInvalidBundle on dangling interaction ref, got %v", err)
	}
}

func TestGameRuntimeImportContentBundleRejectsInvalidWarpInteractionDefinition(t *testing.T) {
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	if _, ok := runtime.RegisterStaticActor("OldGuard", 1, 1200, 2200, 20300); !ok {
		t.Fatal("expected old static actor registration to succeed")
	}
	previous, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("export previous content bundle: %v", err)
	}

	if _, err := runtime.ImportContentBundle(contentbundle.Bundle{InteractionDefinitions: []interactionstore.Definition{{Kind: interactionstore.KindWarp, Ref: "npc:teleporter", X: 1700, Y: 2800}}}); !errors.Is(err, contentbundle.ErrInvalidBundle) {
		t.Fatalf("expected ErrInvalidBundle on invalid warp interaction definition, got %v", err)
	}
	current, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("re-export content bundle after failed import: %v", err)
	}
	if !reflect.DeepEqual(current, previous) {
		t.Fatalf("expected runtime content bundle to remain unchanged after failed warp import:\n got: %#v\nwant: %#v", current, previous)
	}
}

func TestGameRuntimeExportContentBundleIncludesStaticActorCombatProfile(t *testing.T) {
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := newMemoryInteractionDefinitionStore(t, nil)
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	if _, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, "TrainingDummy", 42, 1800, 2900, 20350, string(worldruntime.StaticActorCombatProfileTrainingDummy)); !ok {
		t.Fatal("expected training-dummy static actor registration to succeed")
	}

	bundle, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("export content bundle: %v", err)
	}
	want := contentbundle.Bundle{StaticActors: []contentbundle.StaticActor{{Name: "TrainingDummy", MapIndex: 42, X: 1800, Y: 2900, RaceNum: 20350, CombatProfile: string(worldruntime.StaticActorCombatProfileTrainingDummy)}}}
	if !reflect.DeepEqual(bundle, want) {
		t.Fatalf("unexpected exported combat-profile content bundle:\n got: %#v\nwant: %#v", bundle, want)
	}
}

func TestGameRuntimeRegisterStaticActorReturnsCombatProfileSnapshot(t *testing.T) {
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := newMemoryInteractionDefinitionStore(t, nil)
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	actor, ok := runtime.RegisterStaticActorWithInteractionAndCombatProfile("TrainingDummy", 42, 1800, 2900, 20350, "", "", string(worldruntime.StaticActorCombatProfileTrainingDummy))
	if !ok {
		t.Fatal("expected combat-profile static actor registration to succeed")
	}
	if actor.CombatProfile != string(worldruntime.StaticActorCombatProfileTrainingDummy) {
		t.Fatalf("expected registration snapshot to preserve combat profile, got %#v", actor)
	}
}

func TestGameRuntimeImportContentBundlePreservesCombatProfileActors(t *testing.T) {
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	wantBundle := contentbundle.Bundle{StaticActors: []contentbundle.StaticActor{{Name: "TrainingDummy", MapIndex: 42, X: 1800, Y: 2900, RaceNum: 20350, CombatProfile: string(worldruntime.StaticActorCombatProfileTrainingDummy)}}}
	imported, err := runtime.ImportContentBundle(wantBundle)
	if err != nil {
		t.Fatalf("import combat-profile content bundle: %v", err)
	}
	if !reflect.DeepEqual(imported, wantBundle) {
		t.Fatalf("unexpected imported combat-profile bundle:\n got: %#v\nwant: %#v", imported, wantBundle)
	}
	if bundle, err := runtime.ExportContentBundle(); err != nil {
		t.Fatalf("re-export combat-profile content bundle: %v", err)
	} else if !reflect.DeepEqual(bundle, wantBundle) {
		t.Fatalf("unexpected re-exported combat-profile bundle:\n got: %#v\nwant: %#v", bundle, wantBundle)
	}
	persistedActors, err := staticActorStore.Load()
	if err != nil {
		t.Fatalf("load persisted static actors: %v", err)
	}
	if len(persistedActors.StaticActors) != 1 || persistedActors.StaticActors[0].Name != "TrainingDummy" || persistedActors.StaticActors[0].EntityID == 0 || persistedActors.StaticActors[0].CombatProfile != string(worldruntime.StaticActorCombatProfileTrainingDummy) {
		t.Fatalf("unexpected persisted combat-profile static actors after import: %#v", persistedActors)
	}
}

func TestGameRuntimeLoadsPersistedCustomCombatProfileSpawnGroupAfterRestart(t *testing.T) {
	const profile = "practice_static_restart_formula_wolf"
	worldruntime.UnregisterStaticActorCombatProfileForTest(profile)
	t.Cleanup(func() { worldruntime.UnregisterStaticActorCombatProfileForTest(profile) })

	staticActorStore := staticstore.NewMemoryStore()
	persisted := staticstore.Snapshot{
		StaticActors: []staticstore.StaticActor{{
			EntityID:      23,
			Name:          "RestartFormulaWolf",
			MapIndex:      42,
			X:             1800,
			Y:             2900,
			RaceNum:       101,
			CombatProfile: profile,
			SpawnGroupRef: "practice.restart_formula",
			SpawnHome:     &worldruntime.PositionSnapshot{MapIndex: 42, X: 1800, Y: 2900},
		}},
		CombatProfiles: []worldruntime.StaticActorCombatProfileSnapshot{{
			Profile:        profile,
			MaxHP:          24,
			AttackValue:    9,
			DefenseValue:   4,
			RespawnDelayMs: 1500,
		}},
	}
	if err := staticActorStore.Save(persisted); err != nil {
		t.Fatalf("seed persisted static actors with custom combat profile: %v", err)
	}
	worldruntime.UnregisterStaticActorCombatProfileForTest(profile)

	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionstore.NewMemoryStore())
	if err != nil {
		t.Fatalf("restart runtime with persisted custom combat profile: %v", err)
	}
	actors := runtime.StaticActors()
	if len(actors) != 1 {
		t.Fatalf("expected one persisted custom-profile actor after restart, got %#v", actors)
	}
	actor := actors[0]
	if actor.SpawnGroupRef != "practice.restart_formula" || actor.CombatProfile != profile || actor.CombatMaxHP != 24 || actor.CombatNormalDamage != 5 || actor.CombatAttackValue != 9 || actor.CombatDefenseValue != 4 || actor.CombatLevel != worldruntime.TrainingDummyBootstrapLevel {
		t.Fatalf("expected persisted custom-profile actor to expose registered formula defaults after restart, got %+v", actor)
	}
	bundle, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("export restarted custom-profile content bundle: %v", err)
	}
	wantBundle := contentbundle.Bundle{
		SpawnGroups: []contentbundle.SpawnGroup{{
			Ref:           "practice.restart_formula",
			Name:          "RestartFormulaWolf",
			MapIndex:      42,
			X:             1800,
			Y:             2900,
			RaceNum:       101,
			CombatProfile: profile,
		}},
		CombatProfiles: []worldruntime.StaticActorCombatProfileSnapshot{{
			Profile:               profile,
			MaxHP:                 24,
			DamagePerNormalAttack: 5,
			AttackValue:           9,
			DefenseValue:          4,
			Level:                 worldruntime.TrainingDummyBootstrapLevel,
			RespawnDelayMs:        1500,
		}},
	}
	if !reflect.DeepEqual(bundle, wantBundle) {
		t.Fatalf("unexpected restarted custom-profile content bundle:\n got: %#v\nwant: %#v", bundle, wantBundle)
	}
}

func TestGameRuntimeImportContentBundleMaterializesSpawnGroupsAsAttackablePracticeMobs(t *testing.T) {
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	itemStore := itemcatalog.NewMemoryStore()
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	wantBundle := contentbundle.Bundle{
		SpawnGroups: []contentbundle.SpawnGroup{{
			Ref:              "practice.mob_alpha",
			Name:             "PracticeMobAlpha",
			MapIndex:         42,
			X:                1800,
			Y:                2900,
			RaceNum:          101,
			CombatProfile:    string(worldruntime.StaticActorCombatProfileTrainingDummy),
			RewardExperience: 75,
			RewardGold:       60,
			RewardDropVnums:  []uint32{27001},
		}},
		ItemTemplates: []itemcatalog.Template{{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200}},
	}
	imported, err := runtime.ImportContentBundle(wantBundle)
	if err != nil {
		t.Fatalf("import spawn-group content bundle: %v", err)
	}
	if !reflect.DeepEqual(imported, wantBundle) {
		t.Fatalf("unexpected imported spawn-group bundle:\n got: %#v\nwant: %#v", imported, wantBundle)
	}
	if bundle, err := runtime.ExportContentBundle(); err != nil {
		t.Fatalf("re-export spawn-group content bundle: %v", err)
	} else if !reflect.DeepEqual(bundle, wantBundle) {
		t.Fatalf("unexpected re-exported spawn-group bundle:\n got: %#v\nwant: %#v", bundle, wantBundle)
	}
	actors := runtime.StaticActors()
	if len(actors) != 1 || actors[0].Name != "PracticeMobAlpha" || actors[0].SpawnGroupRef != "practice.mob_alpha" || actors[0].CombatProfile != string(worldruntime.StaticActorCombatProfileTrainingDummy) || actors[0].RewardExperience != 75 || actors[0].RewardGold != 60 || !reflect.DeepEqual(actors[0].RewardDropVnums, []uint32{27001}) {
		t.Fatalf("unexpected runtime practice-mob actors after import: %#v", actors)
	}
	if actor, ok := runtime.sharedWorld.entities.StaticActor(actors[0].EntityID); !ok || actor.SpawnGroupRef != "practice.mob_alpha" || actor.CombatProfile != string(worldruntime.StaticActorCombatProfileTrainingDummy) || actor.DeathReward.Experience != 75 || actor.DeathReward.Gold != 60 || !reflect.DeepEqual(actor.DeathReward.DropVnums, []uint32{27001}) {
		t.Fatalf("expected runtime entity to preserve spawn-group combat/reward metadata, got actor=%+v ok=%v", actor, ok)
	}
	persistedActors, err := staticActorStore.Load()
	if err != nil {
		t.Fatalf("load persisted spawn-group actors: %v", err)
	}
	if len(persistedActors.StaticActors) != 1 || persistedActors.StaticActors[0].SpawnGroupRef != "practice.mob_alpha" || persistedActors.StaticActors[0].CombatProfile != string(worldruntime.StaticActorCombatProfileTrainingDummy) || persistedActors.StaticActors[0].RewardExperience != 75 || persistedActors.StaticActors[0].RewardGold != 60 || !reflect.DeepEqual(persistedActors.StaticActors[0].RewardDropVnums, []uint32{27001}) {
		t.Fatalf("unexpected persisted spawn-group actors after import: %#v", persistedActors)
	}
}

func TestGameRuntimeExportContentBundleIncludesTemplatesReferencedOnlyByCombatProfileRewardDefaults(t *testing.T) {
	const profile = "practice_runtime_reward_defaults"
	worldruntime.UnregisterStaticActorCombatProfileForTest(profile)
	if !worldruntime.RegisterStaticActorCombatProfile(profile, worldruntime.StaticActorCombatProfileDefaults{
		MaxHP:        24,
		AttackValue:  8,
		DefenseValue: 3,
		RespawnDelay: 1500 * time.Millisecond,
		DeathReward:  worldruntime.StaticActorDeathReward{Experience: 12, Gold: 7, DropVnums: []uint32{27001}},
	}) {
		t.Fatalf("expected custom reward-default profile %q to register", profile)
	}
	t.Cleanup(func() { worldruntime.UnregisterStaticActorCombatProfileForTest(profile) })
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	itemStore := itemcatalog.NewMemoryStore()
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200}}}); err != nil {
		t.Fatalf("save authored item templates: %v", err)
	}
	if err := runtime.loadItemTemplates(); err != nil {
		t.Fatalf("reload authored item templates: %v", err)
	}
	if _, ok := runtime.registerStaticActorWithInteractionCombatProfileSpawnGroupRefAndReward("RewardDefaultMob", 42, 1785, 2885, 101, "", "", profile, "practice.reward_default_mob", worldruntime.StaticActorDeathReward{}); !ok {
		t.Fatal("expected reward-default spawn actor registration to succeed")
	}

	bundle, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("export content bundle with reward-default profile: %v", err)
	}
	want := contentbundle.Bundle{
		SpawnGroups: []contentbundle.SpawnGroup{{
			Ref:              "practice.reward_default_mob",
			Name:             "RewardDefaultMob",
			MapIndex:         42,
			X:                1785,
			Y:                2885,
			RaceNum:          101,
			CombatProfile:    profile,
			RewardExperience: 12,
			RewardGold:       7,
			RewardDropVnums:  []uint32{27001},
		}},
		CombatProfiles: []worldruntime.StaticActorCombatProfileSnapshot{{
			Profile:               profile,
			MaxHP:                 24,
			DamagePerNormalAttack: 5,
			AttackValue:           8,
			DefenseValue:          3,
			Level:                 worldruntime.TrainingDummyBootstrapLevel,
			RespawnDelayMs:        1500,
			DeathReward:           worldruntime.StaticActorDeathReward{Experience: 12, Gold: 7, DropVnums: []uint32{27001}},
		}},
		ItemTemplates: []itemcatalog.Template{{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200}},
	}
	if !reflect.DeepEqual(bundle, want) {
		t.Fatalf("unexpected exported bundle with reward-default profile:\n got: %#v\nwant: %#v", bundle, want)
	}
}

func TestGameRuntimeImportContentBundleRejectsInvalidSpawnGroupWithoutMutatingRuntime(t *testing.T) {
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	initial := contentbundle.Bundle{SpawnGroups: []contentbundle.SpawnGroup{{
		Ref:           "practice.mob_alpha",
		Name:          "PracticeMobAlpha",
		MapIndex:      42,
		X:             1800,
		Y:             2900,
		RaceNum:       101,
		CombatProfile: string(worldruntime.StaticActorCombatProfileTrainingDummy),
	}}}
	if _, err := runtime.ImportContentBundle(initial); err != nil {
		t.Fatalf("import initial spawn-group content bundle: %v", err)
	}
	previous, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("export previous content bundle: %v", err)
	}

	_, err = runtime.ImportContentBundle(contentbundle.Bundle{SpawnGroups: []contentbundle.SpawnGroup{{
		Ref:             "practice.invalid_reward_mob",
		Name:            "InvalidRewardMob",
		MapIndex:        42,
		X:               1810,
		Y:               2910,
		RaceNum:         102,
		CombatProfile:   string(worldruntime.StaticActorCombatProfileTrainingDummy),
		RewardDropVnums: []uint32{0},
	}}})
	if !errors.Is(err, contentbundle.ErrInvalidBundle) {
		t.Fatalf("expected ErrInvalidBundle for invalid spawn-group reward descriptor, got %v", err)
	}
	current, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("re-export content bundle after failed invalid spawn-group import: %v", err)
	}
	if !reflect.DeepEqual(current, previous) {
		t.Fatalf("expected runtime content bundle to remain unchanged after invalid spawn-group import:\n got: %#v\nwant: %#v", current, previous)
	}
}

func TestGameRuntimeImportContentBundleRejectsRewardDropsWithoutBundledItemTemplates(t *testing.T) {
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	initial := contentbundle.Bundle{StaticActors: []contentbundle.StaticActor{{Name: "VillageGuide", MapIndex: 42, X: 1700, Y: 2800, RaceNum: 20300}}}
	if _, err := runtime.ImportContentBundle(initial); err != nil {
		t.Fatalf("import initial content bundle: %v", err)
	}
	previous, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("export previous content bundle: %v", err)
	}

	_, err = runtime.ImportContentBundle(contentbundle.Bundle{SpawnGroups: []contentbundle.SpawnGroup{{
		Ref:             "practice.reward_mob",
		Name:            "Reward Mob",
		MapIndex:        42,
		X:               1785,
		Y:               2885,
		RaceNum:         101,
		CombatProfile:   string(worldruntime.StaticActorCombatProfilePracticeMob),
		RewardDropVnums: []uint32{27001},
	}}})
	if !errors.Is(err, contentbundle.ErrInvalidBundle) {
		t.Fatalf("expected ErrInvalidBundle for reward-drop import without bundled item templates, got %v", err)
	}
	current, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("re-export content bundle after failed reward-drop import: %v", err)
	}
	if !reflect.DeepEqual(current, previous) {
		t.Fatalf("expected runtime content bundle to remain unchanged after reward-drop import without item templates:\n got: %#v\nwant: %#v", current, previous)
	}
}

func TestGameRuntimeImportContentBundleRejectsDuplicateSpawnGroupRefsWithoutMutatingRuntime(t *testing.T) {
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	if _, err := runtime.ImportContentBundle(contentbundle.Bundle{SpawnGroups: []contentbundle.SpawnGroup{{
		Ref:           "practice.mob_alpha",
		Name:          "PracticeMobAlpha",
		MapIndex:      42,
		X:             1800,
		Y:             2900,
		RaceNum:       101,
		CombatProfile: string(worldruntime.StaticActorCombatProfileTrainingDummy),
	}}}); err != nil {
		t.Fatalf("import initial spawn-group content bundle: %v", err)
	}
	previous, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("export previous content bundle: %v", err)
	}

	_, err = runtime.ImportContentBundle(contentbundle.Bundle{SpawnGroups: []contentbundle.SpawnGroup{
		{Ref: "practice.mob_alpha", Name: "PracticeMobAlpha", MapIndex: 42, X: 1800, Y: 2900, RaceNum: 101, CombatProfile: string(worldruntime.StaticActorCombatProfileTrainingDummy)},
		{Ref: "practice.mob_alpha", Name: "PracticeMobBeta", MapIndex: 42, X: 1810, Y: 2910, RaceNum: 102, CombatProfile: string(worldruntime.StaticActorCombatProfileTrainingDummy)},
	}})
	if !errors.Is(err, contentbundle.ErrInvalidBundle) {
		t.Fatalf("expected ErrInvalidBundle for duplicate spawn-group refs, got %v", err)
	}
	current, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("re-export content bundle after failed duplicate spawn-group import: %v", err)
	}
	if !reflect.DeepEqual(current, previous) {
		t.Fatalf("expected runtime content bundle to remain unchanged after duplicate spawn-group import:\n got: %#v\nwant: %#v", current, previous)
	}
}

func TestGameRuntimeImportContentBundleRejectsUnreferencedCombatProfileWithoutRegisteringIt(t *testing.T) {
	const profile = "practice_unreferenced_import_wolf"
	worldruntime.UnregisterStaticActorCombatProfileForTest(profile)
	t.Cleanup(func() { worldruntime.UnregisterStaticActorCombatProfileForTest(profile) })

	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	_, err = runtime.ImportContentBundle(contentbundle.Bundle{CombatProfiles: []worldruntime.StaticActorCombatProfileSnapshot{{
		Profile:               profile,
		MaxHP:                 24,
		DamagePerNormalAttack: 3,
		AttackValue:           7,
		DefenseValue:          4,
		RespawnDelayMs:        1500,
	}}})
	if !errors.Is(err, contentbundle.ErrInvalidBundle) {
		t.Fatalf("expected ErrInvalidBundle for unreferenced imported combat profile, got %v", err)
	}
	if worldruntime.ValidStaticActorCombatProfile(profile) {
		t.Fatalf("expected failed unreferenced combat-profile import not to register profile %q", profile)
	}
	if bundle, err := runtime.ExportContentBundle(); err != nil {
		t.Fatalf("export content bundle after rejected unreferenced profile: %v", err)
	} else if !reflect.DeepEqual(bundle, contentbundle.Bundle{}) {
		t.Fatalf("expected rejected unreferenced profile import not to mutate runtime, got %#v", bundle)
	}
}

func TestGameRuntimeImportContentBundleRollsBackImportedCombatProfileWhenPreviousExportFails(t *testing.T) {
	const profile = "practice_export_preflight_wolf"
	worldruntime.UnregisterStaticActorCombatProfileForTest(profile)
	t.Cleanup(func() { worldruntime.UnregisterStaticActorCombatProfileForTest(profile) })

	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	runtime.interactionDefinitionMu.Lock()
	if runtime.interactionDefinitions == nil {
		runtime.interactionDefinitions = make(map[string]interactionstore.Definition)
	}
	runtime.interactionDefinitions[interactionDefinitionKey(interactionstore.KindShopPreview, "npc:merchant")] = defaultMerchantCatalogDefinition()
	runtime.interactionDefinitionMu.Unlock()

	_, err = runtime.ImportContentBundle(contentbundle.Bundle{
		SpawnGroups: []contentbundle.SpawnGroup{{
			Ref:           "practice.export_preflight_wolf",
			Name:          "ExportPreflightWolf",
			MapIndex:      42,
			X:             1810,
			Y:             2910,
			RaceNum:       101,
			CombatProfile: profile,
		}},
		CombatProfiles: []worldruntime.StaticActorCombatProfileSnapshot{{
			Profile:        profile,
			MaxHP:          24,
			AttackValue:    7,
			DefenseValue:   4,
			RespawnDelayMs: 1500,
		}},
	})
	if err == nil {
		t.Fatal("expected content bundle import to fail while exporting the previous invalid runtime snapshot")
	}
	if worldruntime.ValidStaticActorCombatProfile(profile) {
		t.Fatalf("expected failed previous-export preflight not to leak registered combat profile %q", profile)
	}
	if actors := runtime.StaticActors(); len(actors) != 0 {
		t.Fatalf("expected failed previous-export preflight not to materialize imported actors, got %+v", actors)
	}
}

func TestGameRuntimeImportContentBundleRejectsDuplicateCombatProfilesWithoutMutatingRuntime(t *testing.T) {
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	initial := contentbundle.Bundle{SpawnGroups: []contentbundle.SpawnGroup{{
		Ref:           "practice.mob_alpha",
		Name:          "PracticeMobAlpha",
		MapIndex:      42,
		X:             1800,
		Y:             2900,
		RaceNum:       101,
		CombatProfile: string(worldruntime.StaticActorCombatProfileTrainingDummy),
	}}}
	if _, err := runtime.ImportContentBundle(initial); err != nil {
		t.Fatalf("import initial spawn-group content bundle: %v", err)
	}
	previous, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("export previous content bundle: %v", err)
	}

	_, err = runtime.ImportContentBundle(contentbundle.Bundle{
		SpawnGroups: []contentbundle.SpawnGroup{{
			Ref:           "practice.mob_beta",
			Name:          "PracticeMobBeta",
			MapIndex:      42,
			X:             1810,
			Y:             2910,
			RaceNum:       102,
			CombatProfile: "wolf_profile",
		}},
		CombatProfiles: []worldruntime.StaticActorCombatProfileSnapshot{
			{Profile: "wolf_profile", MaxHP: 5, DamagePerNormalAttack: 1, AttackValue: 2, DefenseValue: 1, Level: 2, RespawnDelayMs: 2000},
			{Profile: "wolf_profile", MaxHP: 5, DamagePerNormalAttack: 1, AttackValue: 2, DefenseValue: 1, Level: 2, RespawnDelayMs: 2000},
		},
	})
	if !errors.Is(err, contentbundle.ErrInvalidBundle) {
		t.Fatalf("expected ErrInvalidBundle for duplicate combat-profile snapshots, got %v", err)
	}
	if worldruntime.ValidStaticActorCombatProfile("wolf_profile") {
		worldruntime.UnregisterStaticActorCombatProfileForTest("wolf_profile")
		t.Fatal("expected failed duplicate combat-profile import not to register profile")
	}
	current, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("re-export content bundle after failed duplicate combat-profile import: %v", err)
	}
	if !reflect.DeepEqual(current, previous) {
		t.Fatalf("expected runtime content bundle to remain unchanged after duplicate combat-profile import:\n got: %#v\nwant: %#v", current, previous)
	}
}

type failOnSaveStaticActorStore struct {
	delegate   staticstore.Store
	failOnSave int
	saveCalls  int
	err        error
}

func (s *failOnSaveStaticActorStore) Load() (staticstore.Snapshot, error) {
	if s == nil || s.delegate == nil {
		return staticstore.Snapshot{}, staticstore.ErrSnapshotNotFound
	}
	return s.delegate.Load()
}

func (s *failOnSaveStaticActorStore) Save(snapshot staticstore.Snapshot) error {
	if s == nil || s.delegate == nil {
		return staticstore.ErrStorePathRequired
	}
	s.saveCalls++
	if s.failOnSave > 0 && s.saveCalls == s.failOnSave {
		if s.err != nil {
			return s.err
		}
		return errors.New("static actor save failed")
	}
	return s.delegate.Save(snapshot)
}

func TestGameRuntimeImportContentBundleRestoresPreviousContentWhenStaticActorPersistenceFails(t *testing.T) {
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	initial := contentbundle.Bundle{
		StaticActors:           []contentbundle.StaticActor{{Name: "VillageGuide", MapIndex: 42, X: 1700, Y: 2800, RaceNum: 20300, InteractionKind: interactionstore.KindTalk, InteractionRef: "npc:guide"}},
		InteractionDefinitions: []interactionstore.Definition{{Kind: interactionstore.KindTalk, Ref: "npc:guide", Text: "Welcome."}},
	}
	if _, err := runtime.ImportContentBundle(initial); err != nil {
		t.Fatalf("import initial content bundle: %v", err)
	}
	previous, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("export previous content bundle: %v", err)
	}

	runtime.staticStore = &failingStaticActorStore{}
	_, err = runtime.ImportContentBundle(contentbundle.Bundle{
		StaticActors:           []contentbundle.StaticActor{{Name: "Blacksmith", MapIndex: 42, X: 1750, Y: 2850, RaceNum: 20301}},
		InteractionDefinitions: []interactionstore.Definition{{Kind: interactionstore.KindInfo, Ref: "lore:forge", Text: "The forge is cold."}},
	})
	if err == nil {
		t.Fatal("expected content bundle import to fail when static actor persistence fails")
	}

	runtime.staticStore = staticActorStore
	current, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("re-export content bundle after failed persistence import: %v", err)
	}
	if !reflect.DeepEqual(current, previous) {
		t.Fatalf("expected runtime content bundle to restore previous content after static actor persistence failure:\n got: %#v\nwant: %#v", current, previous)
	}
	persisted, err := staticActorStore.Load()
	if err != nil {
		t.Fatalf("load restored static actor snapshot: %v", err)
	}
	if len(persisted.StaticActors) != 1 || persisted.StaticActors[0].Name != "VillageGuide" || persisted.StaticActors[0].InteractionRef != "npc:guide" {
		t.Fatalf("expected previous static actor snapshot to be restored after failed import, got %#v", persisted)
	}
}

func TestGameRuntimeImportContentBundleFlushesStaticActorReplacementFanoutAfterSuccess(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	player := peerVisibilityCharacter("BundleWatcher", 0x01036002, 0x02046002, 1800, 2900, 0, 101, 201)
	player.MapIndex = 42
	issuePeerTicket(t, store, "bundle-watcher", 0x60600202, player)

	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil, staticActorStore, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	initial := contentbundle.Bundle{StaticActors: []contentbundle.StaticActor{{Name: "OldGuide", MapIndex: 42, X: 1810, Y: 2910, RaceNum: 20300}}}
	if _, err := runtime.ImportContentBundle(initial); err != nil {
		t.Fatalf("import initial static-actor content bundle: %v", err)
	}
	oldActors := runtime.StaticActors()
	if len(oldActors) != 1 {
		t.Fatalf("expected one initial actor before replacement import, got %+v", oldActors)
	}

	flow, enterOut := enterGameWithLoginTicket(t, runtime.SessionFactory(), "bundle-watcher", 0x60600202)
	defer closeSessionFlow(t, flow)
	if len(enterOut) != 8 {
		t.Fatalf("expected self bootstrap plus initial static actor visibility, got %d frames", len(enterOut))
	}
	flushServerFrames(t, flow)

	_, err = runtime.ImportContentBundle(contentbundle.Bundle{StaticActors: []contentbundle.StaticActor{{Name: "NewGuide", MapIndex: 42, X: 1820, Y: 2920, RaceNum: 20301}}})
	if err != nil {
		t.Fatalf("replace static actor content bundle: %v", err)
	}
	queued := flushServerFrames(t, flow)
	if len(queued) != 4 {
		t.Fatalf("expected old actor delete plus new actor bootstrap after successful import, got %d frames", len(queued))
	}
	oldDelete, err := worldproto.DecodeCharacterDeleteNotice(decodeSingleFrame(t, queued[0]))
	if err != nil {
		t.Fatalf("decode old actor delete after successful replacement import: %v", err)
	}
	if oldDelete.VID != uint32(oldActors[0].EntityID) {
		t.Fatalf("unexpected old actor delete after successful replacement import: %+v", oldDelete)
	}
	newAdd, err := worldproto.DecodeCharacterAdd(decodeSingleFrame(t, queued[1]))
	if err != nil {
		t.Fatalf("decode new actor add after successful replacement import: %v", err)
	}
	if newAdd.Type != worldproto.CharacterTypeNPC || newAdd.X != 1820 || newAdd.Y != 2920 || newAdd.RaceNum != 20301 {
		t.Fatalf("unexpected new actor add after successful replacement import: %+v", newAdd)
	}
	newInfo, err := worldproto.DecodeCharacterAdditionalInfo(decodeSingleFrame(t, queued[2]))
	if err != nil {
		t.Fatalf("decode new actor info after successful replacement import: %v", err)
	}
	if newInfo.VID != newAdd.VID || newInfo.Name != "NewGuide" {
		t.Fatalf("unexpected new actor info after successful replacement import: %+v add=%+v", newInfo, newAdd)
	}
	newUpdate, err := worldproto.DecodeCharacterUpdate(decodeSingleFrame(t, queued[3]))
	if err != nil {
		t.Fatalf("decode new actor update after successful replacement import: %v", err)
	}
	if newUpdate.VID != newAdd.VID {
		t.Fatalf("unexpected new actor update after successful replacement import: %+v add=%+v", newUpdate, newAdd)
	}
}

func TestGameRuntimeImportIdenticalContentBundlePreservesLivePracticeMobCombatState(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	player := peerVisibilityCharacter("BundleCombat", 0x01036003, 0x02046003, 1100, 2100, 0, 101, 201)
	issuePeerTicket(t, store, "bundle-combat", 0x60600303, player)

	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil, staticActorStore, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	currentTime := time.Unix(1700000206, 0)
	runtime.now = func() time.Time { return currentTime }
	bundle := contentbundle.Bundle{SpawnGroups: []contentbundle.SpawnGroup{{
		Ref:           "practice.noop_reimport",
		Name:          "NoopReimportPracticeMob",
		MapIndex:      bootstrapMapIndex,
		X:             1200,
		Y:             2200,
		RaceNum:       101,
		CombatProfile: string(worldruntime.StaticActorCombatProfileTrainingDummy),
	}}}
	if _, err := runtime.ImportContentBundle(bundle); err != nil {
		t.Fatalf("import initial no-op reimport practice mob bundle: %v", err)
	}
	actors := runtime.StaticActors()
	if len(actors) != 1 {
		t.Fatalf("expected one imported practice mob before no-op reimport, got %+v", actors)
	}
	targetVID := uint32(actors[0].EntityID)

	flow, enterOut := enterGameWithLoginTicket(t, runtime.SessionFactory(), "bundle-combat", 0x60600303)
	defer closeSessionFlow(t, flow)
	if len(enterOut) != 8 {
		t.Fatalf("expected self bootstrap plus imported practice mob visibility before no-op reimport, got %d frames", len(enterOut))
	}
	targetOut, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: targetVID})))
	if err != nil {
		t.Fatalf("unexpected target-selection error before no-op reimport: %v", err)
	}
	if len(targetOut) != 1 {
		t.Fatalf("expected one target ack before no-op reimport, got %d frames", len(targetOut))
	}

	drainAcceptedTargetCreateNewIfQueued(t, flow)
	firstAttack, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientAttack(combatproto.ClientAttackPacket{AttackType: combatproto.ClientAttackTypeNormal, TargetVID: targetVID})))
	if err != nil {
		t.Fatalf("unexpected first attack error before no-op reimport: %v", err)
	}
	if len(firstAttack) != 4 {
		t.Fatalf("expected target refresh, retaliation point change, and damage-info before no-op reimport, got %d frames", len(firstAttack))
	}
	firstRefresh, err := combatproto.DecodeServerTarget(decodeSingleFrame(t, firstAttack[0]))
	if err != nil {
		t.Fatalf("decode first target refresh before no-op reimport: %v", err)
	}
	if firstRefresh.TargetVID != targetVID || firstRefresh.HPPercent != 90 {
		t.Fatalf("expected first attack to leave practice mob at 90%% HP before no-op reimport, got %+v", firstRefresh)
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no queued frames before no-op reimport, got %d", len(queued))
	}

	if _, err := runtime.ImportContentBundle(bundle); err != nil {
		t.Fatalf("reimport identical practice mob bundle: %v", err)
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected identical content-bundle reimport to queue no replacement frames, got %d", len(queued))
	}
	currentTime = currentTime.Add(bootstrapNormalAttackCadenceWindow)
	secondAttack, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientAttack(combatproto.ClientAttackPacket{AttackType: combatproto.ClientAttackTypeNormal, TargetVID: targetVID})))
	if err != nil {
		t.Fatalf("unexpected second attack error after no-op reimport: %v", err)
	}
	if len(secondAttack) != 4 {
		t.Fatalf("expected no-op reimport to preserve selected combat target for the next accepted hit, got %d frames", len(secondAttack))
	}
	secondRefresh, err := combatproto.DecodeServerTarget(decodeSingleFrame(t, secondAttack[0]))
	if err != nil {
		t.Fatalf("decode second target refresh after no-op reimport: %v", err)
	}
	if secondRefresh.TargetVID != targetVID || secondRefresh.HPPercent != 80 {
		t.Fatalf("expected no-op reimport to preserve damaged HP and continue to 80%%, got %+v", secondRefresh)
	}
}

func TestGameRuntimeImportContentBundleDoesNotLeakStaticActorFanoutWhenReplacementPersistenceFails(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	player := peerVisibilityCharacter("BundleWatcher", 0x01036001, 0x02046001, 1800, 2900, 0, 101, 201)
	player.MapIndex = 42
	issuePeerTicket(t, store, "bundle-watcher", 0x60600101, player)

	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil, staticActorStore, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	initial := contentbundle.Bundle{StaticActors: []contentbundle.StaticActor{{Name: "OldGuide", MapIndex: 42, X: 1810, Y: 2910, RaceNum: 20300}}}
	if _, err := runtime.ImportContentBundle(initial); err != nil {
		t.Fatalf("import initial static-actor content bundle: %v", err)
	}
	previous, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("export previous content bundle: %v", err)
	}

	flow, enterOut := enterGameWithLoginTicket(t, runtime.SessionFactory(), "bundle-watcher", 0x60600101)
	defer closeSessionFlow(t, flow)
	if len(enterOut) != 8 {
		t.Fatalf("expected self bootstrap plus initial static actor visibility, got %d frames", len(enterOut))
	}
	flushServerFrames(t, flow)

	runtime.staticStore = &failOnSaveStaticActorStore{delegate: staticActorStore, failOnSave: 3, err: errors.New("static actor rollback persistence failure")}
	_, err = runtime.ImportContentBundle(contentbundle.Bundle{StaticActors: []contentbundle.StaticActor{
		{Name: "ImportedGuide", MapIndex: 42, X: 1820, Y: 2920, RaceNum: 20301},
		{Name: "ImportedSmith", MapIndex: 42, X: 1830, Y: 2930, RaceNum: 20302},
	}})
	if err == nil {
		t.Fatal("expected content bundle import to fail during replacement persistence")
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected failed content-bundle import not to leak delete/add visibility frames, got %d", len(queued))
	}
	current, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("re-export content bundle after failed live import: %v", err)
	}
	if !reflect.DeepEqual(current, previous) {
		t.Fatalf("expected runtime content bundle to restore previous content after failed live import:\n got: %#v\nwant: %#v", current, previous)
	}
}

func TestGameRuntimeUpdateSpawnGroupStaticActorPreservesRewardDescriptor(t *testing.T) {
	staticActorStore := staticstore.NewMemoryStore()
	interactionStore := interactionstore.NewMemoryStore()
	itemStore := itemcatalog.NewMemoryStore()
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, staticActorStore, interactionStore, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	if _, err := runtime.ImportContentBundle(contentbundle.Bundle{
		SpawnGroups: []contentbundle.SpawnGroup{{
			Ref:              "practice.mob_alpha",
			Name:             "PracticeMobAlpha",
			MapIndex:         42,
			X:                1800,
			Y:                2900,
			RaceNum:          101,
			CombatProfile:    string(worldruntime.StaticActorCombatProfileTrainingDummy),
			RewardExperience: 75,
			RewardGold:       60,
			RewardDropVnums:  []uint32{27001},
		}},
		ItemTemplates: []itemcatalog.Template{{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200}},
	}); err != nil {
		t.Fatalf("import spawn-group content bundle: %v", err)
	}
	actors := runtime.StaticActors()
	if len(actors) != 1 {
		t.Fatalf("expected one imported spawn actor, got %+v", actors)
	}

	updated, ok := runtime.updateStaticActorWithInteractionCombatProfileAndSpawnGroupRef(actors[0].EntityID, "PracticeMobAlphaMoved", 42, 1810, 2910, 101, "", "", string(worldruntime.StaticActorCombatProfileTrainingDummy), "practice.mob_alpha")
	if !ok {
		t.Fatal("expected spawn-group static actor update to succeed")
	}
	if updated.RewardExperience != 75 || updated.RewardGold != 60 || !reflect.DeepEqual(updated.RewardDropVnums, []uint32{27001}) {
		t.Fatalf("expected update result to preserve reward descriptor, got %+v", updated)
	}
	persisted, err := staticActorStore.Load()
	if err != nil {
		t.Fatalf("load persisted static actor snapshot: %v", err)
	}
	if len(persisted.StaticActors) != 1 || persisted.StaticActors[0].RewardExperience != 75 || persisted.StaticActors[0].RewardGold != 60 || !reflect.DeepEqual(persisted.StaticActors[0].RewardDropVnums, []uint32{27001}) {
		t.Fatalf("expected persisted update to preserve reward descriptor, got %+v", persisted)
	}
	reexported, err := runtime.ExportContentBundle()
	if err != nil {
		t.Fatalf("re-export content bundle after spawn actor update: %v", err)
	}
	if len(reexported.SpawnGroups) != 1 || reexported.SpawnGroups[0].RewardExperience != 75 || reexported.SpawnGroups[0].RewardGold != 60 || !reflect.DeepEqual(reexported.SpawnGroups[0].RewardDropVnums, []uint32{27001}) {
		t.Fatalf("expected re-export to preserve reward descriptor, got %+v", reexported)
	}
}
