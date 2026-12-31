package minimal

import (
	"errors"
	"reflect"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/interactionstore"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	interactproto "github.com/MikelCalvo/go-metin2-server/internal/proto/interact"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	shopproto "github.com/MikelCalvo/go-metin2-server/internal/proto/shop"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
)

func TestGameRuntimeInteractionDefinitionsReturnsSortedSnapshot(t *testing.T) {
	interactionStore := newMemoryInteractionDefinitionStore(t, []interactionstore.Definition{
		{Kind: interactionstore.KindTalk, Ref: "npc:village_guard", Text: "VillageGuard:\nKeep your blade sharp."},
		{Kind: interactionstore.KindInfo, Ref: "lore:alchemist", Text: "The alchemist studies forgotten herbs."},
	})
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	got := runtime.InteractionDefinitions()
	want := []InteractionDefinition{
		{Kind: interactionstore.KindInfo, Ref: "lore:alchemist", Text: "The alchemist studies forgotten herbs."},
		{Kind: interactionstore.KindTalk, Ref: "npc:village_guard", Text: "VillageGuard:\nKeep your blade sharp."},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected sorted interaction definitions:\n got: %#v\nwant: %#v", got, want)
	}
}

func TestGameRuntimeInteractionDefinitionReturnsExactDefinitionByIdentity(t *testing.T) {
	interactionStore := newMemoryInteractionDefinitionStore(t, []interactionstore.Definition{
		{Kind: interactionstore.KindTalk, Ref: "npc:village_guard", Text: "VillageGuard:\nKeep your blade sharp."},
		{Kind: interactionstore.KindInfo, Ref: "lore:alchemist", Text: "The alchemist studies forgotten herbs."},
	})
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	definition, ok := runtime.InteractionDefinition(interactionstore.KindTalk, "npc:village_guard")
	want := InteractionDefinition{Kind: interactionstore.KindTalk, Ref: "npc:village_guard", Text: "VillageGuard:\nKeep your blade sharp."}
	if !ok || !reflect.DeepEqual(definition, want) {
		t.Fatalf("unexpected exact interaction definition lookup: definition=%#v ok=%v want=%#v", definition, ok, want)
	}
	if _, ok := runtime.InteractionDefinition(interactionstore.KindInfo, "lore:missing"); ok {
		t.Fatal("expected missing exact interaction definition lookup to fail closed")
	}
}

func TestGameRuntimeCreateInteractionDefinitionPersistsSnapshotAndResolvesDefinition(t *testing.T) {
	interactionStore := newMemoryInteractionDefinitionStore(t, nil)
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	definition, err := runtime.CreateInteractionDefinition(interactionstore.Definition{Kind: interactionstore.KindInfo, Ref: "lore:alchemist", Text: "The alchemist studies forgotten herbs."})
	if err != nil {
		t.Fatalf("create interaction definition: %v", err)
	}
	if definition.Kind != interactionstore.KindInfo || definition.Ref != "lore:alchemist" || definition.Text != "The alchemist studies forgotten herbs." {
		t.Fatalf("unexpected created interaction definition: %+v", definition)
	}
	resolved, ok := runtime.ResolveInteractionDefinition(interactionstore.KindInfo, "lore:alchemist")
	if !ok || !reflect.DeepEqual(resolved, definition) {
		t.Fatalf("expected created interaction definition to resolve, got definition=%+v ok=%v", resolved, ok)
	}
	persisted, err := interactionStore.Load()
	if err != nil {
		t.Fatalf("load persisted interaction definitions: %v", err)
	}
	want := interactionstore.Snapshot{Definitions: []interactionstore.Definition{{Kind: interactionstore.KindInfo, Ref: "lore:alchemist", Text: "The alchemist studies forgotten herbs."}}}
	if !reflect.DeepEqual(persisted, want) {
		t.Fatalf("unexpected persisted interaction definitions:\n got: %#v\nwant: %#v", persisted, want)
	}
}

func TestGameRuntimeCreateWarpInteractionDefinitionPersistsSnapshotAndResolvesDefinition(t *testing.T) {
	interactionStore := newMemoryInteractionDefinitionStore(t, nil)
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	definition, err := runtime.CreateInteractionDefinition(interactionstore.Definition{Kind: interactionstore.KindWarp, Ref: "npc:teleporter", MapIndex: 42, X: 1700, Y: 2800, Text: "Step through the gate."})
	if err != nil {
		t.Fatalf("create warp interaction definition: %v", err)
	}
	if definition.Kind != interactionstore.KindWarp || definition.Ref != "npc:teleporter" || definition.MapIndex != 42 || definition.X != 1700 || definition.Y != 2800 || definition.Text != "Step through the gate." {
		t.Fatalf("unexpected created warp interaction definition: %+v", definition)
	}
	resolved, ok := runtime.ResolveInteractionDefinition(interactionstore.KindWarp, "npc:teleporter")
	if !ok || !reflect.DeepEqual(resolved, definition) {
		t.Fatalf("expected created warp interaction definition to resolve, got definition=%+v ok=%v", resolved, ok)
	}
	persisted, err := interactionStore.Load()
	if err != nil {
		t.Fatalf("load persisted interaction definitions: %v", err)
	}
	want := interactionstore.Snapshot{Definitions: []interactionstore.Definition{{Kind: interactionstore.KindWarp, Ref: "npc:teleporter", MapIndex: 42, X: 1700, Y: 2800, Text: "Step through the gate."}}}
	if !reflect.DeepEqual(persisted, want) {
		t.Fatalf("unexpected persisted warp interaction definitions:\n got: %#v\nwant: %#v", persisted, want)
	}
}

func TestGameRuntimeCreateShopPreviewInteractionDefinitionPersistsSnapshotAndResolvesDefinition(t *testing.T) {
	interactionStore := newMemoryInteractionDefinitionStore(t, nil)
	itemStore := newMemoryItemTemplateStore(t, defaultMerchantItemTemplates())
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, interactionStore, itemStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	definition, err := runtime.CreateInteractionDefinition(defaultMerchantCatalogDefinition())
	if err != nil {
		t.Fatalf("create shop preview interaction definition: %v", err)
	}
	if definition.Kind != interactionstore.KindShopPreview || definition.Ref != "npc:merchant" || definition.Title != "Village Merchant" || !reflect.DeepEqual(definition.Catalog, defaultMerchantCatalogDefinition().Catalog) {
		t.Fatalf("unexpected created shop preview interaction definition: %+v", definition)
	}
	resolved, ok := runtime.ResolveInteractionDefinition(interactionstore.KindShopPreview, "npc:merchant")
	if !ok || !reflect.DeepEqual(resolved, definition) {
		t.Fatalf("expected created shop preview interaction definition to resolve, got definition=%+v ok=%v", resolved, ok)
	}
	persisted, err := interactionStore.Load()
	if err != nil {
		t.Fatalf("load persisted interaction definitions: %v", err)
	}
	want := interactionstore.Snapshot{Definitions: []interactionstore.Definition{defaultMerchantCatalogDefinition()}}
	if !reflect.DeepEqual(persisted, want) {
		t.Fatalf("unexpected persisted shop preview interaction definitions:\n got: %#v\nwant: %#v", persisted, want)
	}
}

func TestGameRuntimeAuthoredMultiTabShopPreviewPersistsAndOpensStartEx(t *testing.T) {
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
	interactionStore := newMemoryInteractionDefinitionStore(t, nil)
	itemStore := newMemoryItemTemplateStore(t, defaultMerchantItemTemplates())
	store := loginticket.NewFileStore(t.TempDir())
	peer := peerVisibilityCharacter("TabbedBuyer", 0x01030901, 0x02040901, 1100, 2100, 0, 101, 201)
	issuePeerTicket(t, store, "tabbed-buyer", 0x19191919, peer)
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil, interactionStore, itemStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	created, err := runtime.CreateInteractionDefinition(definition)
	if err != nil {
		t.Fatalf("create multi-tab shop preview: %v", err)
	}
	if !reflect.DeepEqual(created, definition) {
		t.Fatalf("unexpected normalized multi-tab definition: got %#v want %#v", created, definition)
	}
	persisted, err := interactionStore.Load()
	if err != nil {
		t.Fatalf("load persisted multi-tab definition: %v", err)
	}
	if !reflect.DeepEqual(persisted, interactionstore.Snapshot{Definitions: []interactionstore.Definition{definition}}) {
		t.Fatalf("unexpected persisted multi-tab definition: %#v", persisted)
	}
	actor, ok := runtime.RegisterStaticActorWithInteraction("TabbedMerchant", bootstrapMapIndex, 1200, 2200, 20300, interactionstore.KindShopPreview, definition.Ref)
	if !ok {
		t.Fatal("expected multi-tab merchant registration to succeed")
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "tabbed-buyer", 0x19191919)
	defer closeSessionFlow(t, flow)
	out, err := flow.HandleClientFrame(decodeSingleFrame(t, interactproto.EncodeRequest(interactproto.RequestPacket{TargetVID: uint32(actor.EntityID)})))
	if err != nil || len(out) != 1 {
		t.Fatalf("unexpected multi-tab merchant open: out=%d err=%v", len(out), err)
	}
	start, err := shopproto.DecodeServerStartEx(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode multi-tab merchant START_EX: %v", err)
	}
	if start.OwnerVID != uint32(actor.EntityID) || len(start.Tabs) != 2 {
		t.Fatalf("unexpected multi-tab START_EX owner/tabs: %+v", start)
	}
	if start.Tabs[0].Name != "Potions" || start.Tabs[0].CoinType != interactionstore.ShopCoinTypeGold || start.Tabs[0].Items[0].Vnum != 27001 || start.Tabs[0].Items[0].Price != 50 {
		t.Fatalf("unexpected first START_EX tab: %+v", start.Tabs[0])
	}
	if start.Tabs[1].Name != "Weapons" || start.Tabs[1].CoinType != interactionstore.ShopCoinTypeGold || start.Tabs[1].Items[0].Vnum != 11200 || start.Tabs[1].Items[0].Price != 500 {
		t.Fatalf("unexpected second START_EX tab: %+v", start.Tabs[1])
	}
	buyOut, err := flow.HandleClientFrame(decodeSingleFrame(t, shopproto.EncodeClientBuy(shopproto.ClientBuyPacket{CatalogSlot: 0})))
	if err != nil || len(buyOut) != 0 {
		t.Fatalf("expected multi-tab BUY to stay fail-closed until tab addressing is frozen: out=%d err=%v", len(buyOut), err)
	}
}

func TestGoldTabMerchantSellByInventoryCell(t *testing.T) {
	cases := []struct {
		name          string
		raw           []byte
		locked, stale bool
		remaining     uint16
		gold          int32
		invalid       bool
	}{
		{name: "SELL whole", raw: shopproto.EncodeClientSell(shopproto.ClientSellPacket{Slot: 5}), gold: 128},
		{name: "SELL2 partial", raw: shopproto.EncodeClientSell2(shopproto.ClientSell2Packet{Slot: 5, Count: 2}), remaining: 1, gold: 127},
		{name: "locked", raw: shopproto.EncodeClientSell(shopproto.ClientSellPacket{Slot: 5}), locked: true, invalid: true},
		{name: "zero", raw: shopproto.EncodeClientSell2(shopproto.ClientSell2Packet{Slot: 5, Count: 0}), invalid: true},
		{name: "over count", raw: shopproto.EncodeClientSell2(shopproto.ClientSell2Packet{Slot: 5, Count: 4}), invalid: true},
		{name: "stale", raw: shopproto.EncodeClientSell2(shopproto.ClientSell2Packet{Slot: 5, Count: 2}), stale: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			definition := defaultMerchantCatalogDefinition()
			definition.Tabs = []interactionstore.MerchantCatalogTab{{Name: "First", CoinType: interactionstore.ShopCoinTypeGold}, {Name: "Second", CoinType: interactionstore.ShopCoinTypeGold}}
			definition.Catalog = []interactionstore.MerchantCatalogEntry{{Tab: 0, Slot: 0, ItemVnum: 27001, Price: 50, Count: 1}, {Tab: 1, Slot: 0, ItemVnum: 11200, Price: 500, Count: 1}}
			buyer := merchantBuyerCharacter("GoldTabSeller", 0x01040120, 0x02050120, 125, []inventory.ItemInstance{{ID: 77, Vnum: 27001, Count: 3, Slot: 5, Locked: tc.locked}})
			runtime, accounts, flow, actorID, login := setupMerchantBuySessionWithCatalogDefinition(t, "gold-tab-seller", 0x20202020, buyer, definition)
			defer closeSessionFlow(t, flow)
			out, err := flow.HandleClientFrame(decodeSingleFrame(t, interactproto.EncodeRequest(interactproto.RequestPacket{TargetVID: uint32(actorID)})))
			if err != nil || len(out) != 1 {
				t.Fatalf("open: frames=%d err=%v", len(out), err)
			}
			if _, err := shopproto.DecodeServerStartEx(decodeSingleFrame(t, out[0])); err != nil {
				t.Fatalf("START_EX: %v", err)
			}
			buy, err := flow.HandleClientFrame(decodeSingleFrame(t, shopproto.EncodeClientBuy(shopproto.ClientBuyPacket{CatalogSlot: 0})))
			if err != nil || len(buy) != 0 {
				t.Fatalf("tab BUY must remain closed: frames=%d err=%v", len(buy), err)
			}
			assertMerchantStateUnchanged(t, runtime, accounts, login, buyer, "tab buy")
			if tc.stale {
				definition.Catalog[0].Price++
				if _, err := runtime.UpsertInteractionDefinition(definition); err != nil {
					t.Fatal(err)
				}
			}
			out, err = flow.HandleClientFrame(decodeSingleFrame(t, tc.raw))
			if err != nil {
				t.Fatal(err)
			}
			if tc.stale {
				if len(out) != 1 {
					t.Fatalf("stale frames=%d", len(out))
				}
				if err := shopproto.DecodeServerEnd(decodeSingleFrame(t, out[0])); err != nil {
					t.Fatal(err)
				}
				assertMerchantStateUnchanged(t, runtime, accounts, login, buyer, tc.name)
				return
			}
			if tc.invalid {
				if len(out) != 1 {
					t.Fatalf("invalid frames=%d", len(out))
				}
				if err := shopproto.DecodeServerInvalidPos(decodeSingleFrame(t, out[0])); err != nil {
					t.Fatal(err)
				}
				assertMerchantStateUnchanged(t, runtime, accounts, login, buyer, tc.name)
				return
			}
			if len(out) != 2 {
				t.Fatalf("success frames=%d", len(out))
			}
			if tc.remaining == 0 {
				del, err := itemproto.DecodeDel(decodeSingleFrame(t, out[0]))
				if err != nil || del.Position != itemproto.InventoryPosition(5) {
					t.Fatalf("delete=%+v err=%v", del, err)
				}
			} else {
				update, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[0]))
				if err != nil || update.Position != itemproto.InventoryPosition(5) || update.Count != uint8(tc.remaining) {
					t.Fatalf("update=%+v err=%v", update, err)
				}
			}
			point, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[1]))
			if err != nil || point.VID != buyer.VID || point.Type != bootstrapGoldPointType || point.Amount != tc.gold-125 || point.Value != tc.gold {
				t.Fatalf("gold frame=%+v err=%v", point, err)
			}
			account, err := accounts.Load(login)
			if err != nil {
				t.Fatal(err)
			}
			want := []inventory.ItemInstance(nil)
			if tc.remaining != 0 {
				want = []inventory.ItemInstance{{ID: 77, Vnum: 27001, Count: tc.remaining, Slot: 5}}
			}
			got := account.Characters[0]
			if got.Gold != uint64(tc.gold) || len(got.Inventory) != len(want) || (len(want) != 0 && !reflect.DeepEqual(got.Inventory, want)) {
				t.Fatalf("reloaded gold/inventory=%d %+v want=%d %+v", got.Gold, got.Inventory, tc.gold, want)
			}
		})
	}
}

func TestMerchantFiniteStockPacketBuy(t *testing.T) {
	buyer := merchantBuyerCharacter("FiniteBuyer", 0x0104012e, 0x0205012e, 125, nil)
	definition := defaultMerchantCatalogDefinition()
	stock := uint32(1)
	definition.Catalog[0].Stock = &stock
	runtime, accounts, flow, actorID, login := setupMerchantBuySessionWithCatalogDefinition(t, "finite-buy", 0x2e2e2e2e, buyer, definition)
	defer closeSessionFlow(t, flow)
	resolved, ok := runtime.ResolveInteractionDefinition(definition.Kind, definition.Ref)
	if !ok || resolved.Catalog[0].Stock == nil {
		t.Fatal("finite stock definition not resolved")
	}
	*resolved.Catalog[0].Stock = 99
	resolved, ok = runtime.ResolveInteractionDefinition(definition.Kind, definition.Ref)
	if !ok || *resolved.Catalog[0].Stock != 1 {
		t.Fatal("resolved stock aliases runtime definition")
	}
	interactWithMerchantForBuy(t, flow, actorID)
	request := decodeSingleFrame(t, shopproto.EncodeClientBuy(shopproto.ClientBuyPacket{CatalogSlot: 0}))
	out, err := flow.HandleClientFrame(request)
	if err != nil || len(out) == 0 {
		t.Fatalf("first buy: frames=%d err=%v", len(out), err)
	}
	before, err := accounts.Load(login)
	if err != nil || before.Characters[0].Gold != 75 || len(before.Characters[0].Inventory) != 1 {
		t.Fatalf("first buy: account=%+v err=%v", before, err)
	}
	out, err = flow.HandleClientFrame(request)
	if err != nil || len(out) != 0 {
		t.Fatalf("sold out: frames=%d err=%v", len(out), err)
	}
	assertMerchantStateUnchanged(t, runtime, accounts, login, before.Characters[0], "sold out")
}

func TestMerchantFiniteStockPersistenceFailureThenRetry(t *testing.T) {
	buyer := merchantBuyerCharacter("FiniteRetry", 0x0104012e, 0x0205012e, 125, nil)
	definition := defaultMerchantCatalogDefinition()
	stock := uint32(1)
	definition.Catalog[0].Stock = &stock
	accounts := &selectiveFailingAccountStore{}
	runtime, _, flow, actorID, login := setupMerchantBuySessionWithStoresAndCatalogDefinition(t, "finite-retry", 0x2e2e2e2e, buyer, loginticket.NewFileStore(t.TempDir()), accounts, definition)
	defer closeSessionFlow(t, flow)
	interactWithMerchantForBuy(t, flow, actorID)
	request := decodeSingleFrame(t, shopproto.EncodeClientBuy(shopproto.ClientBuyPacket{CatalogSlot: 0}))
	accounts.failSaveLogin = login
	out, err := flow.HandleClientFrame(request)
	if err != nil || len(out) != 0 {
		t.Fatalf("failed save frames=%d err=%v", len(out), err)
	}
	assertMerchantStateUnchanged(t, runtime, accounts, login, buyer, "failed save")
	accounts.failSaveLogin = ""
	out, err = flow.HandleClientFrame(request)
	if err != nil || len(out) == 0 {
		t.Fatalf("retry frames=%d err=%v", len(out), err)
	}
	account, err := accounts.Load(login)
	if err != nil || account.Characters[0].Gold != 75 {
		t.Fatalf("retry account=%+v err=%v", account, err)
	}
	out, err = flow.HandleClientFrame(request)
	if err != nil || len(out) != 0 {
		t.Fatalf("exhaustion frames=%d err=%v", len(out), err)
	}
	assertMerchantStateUnchanged(t, runtime, accounts, login, account.Characters[0], "exhaustion")
}

func TestMerchantFiniteStockSharedBetweenViewers(t *testing.T) {
	first := merchantBuyerCharacter("FiniteFirst", 0x0104012e, 0x0205012e, 125, nil)
	second := merchantBuyerCharacter("FiniteSecond", 0x0104012f, 0x0205012f, 125, nil)
	definition := defaultMerchantCatalogDefinition()
	stock := uint32(1)
	definition.Catalog[0].Stock = &stock
	tickets := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	runtime, _, flow1, actor, _ := setupMerchantBuySessionWithStoresAndCatalogDefinition(t, "finite-first", 0x2e2e2e2e, first, tickets, accounts, definition)
	defer closeSessionFlow(t, flow1)
	issuePeerTicket(t, tickets, "finite-second", 0x2f2f2f2f, second)
	if err := accounts.Save(accountstore.Account{Login: "finite-second", Empire: second.Empire, Characters: []loginticket.Character{second}}); err != nil {
		t.Fatal(err)
	}
	flow2, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "finite-second", 0x2f2f2f2f)
	defer closeSessionFlow(t, flow2)
	interactWithMerchantForBuy(t, flow1, actor)
	interactWithMerchantForBuy(t, flow2, actor)
	request := decodeSingleFrame(t, shopproto.EncodeClientBuy(shopproto.ClientBuyPacket{CatalogSlot: 0}))
	type result struct {
		frames int
		err    error
	}
	results := make(chan result, 2)
	go func() { out, err := flow1.HandleClientFrame(request); results <- result{len(out), err} }()
	go func() { out, err := flow2.HandleClientFrame(request); results <- result{len(out), err} }()
	a, b := <-results, <-results
	if a.err != nil || b.err != nil || (a.frames == 0) == (b.frames == 0) {
		t.Fatalf("concurrent buyers: %+v %+v", a, b)
	}
	one, err := accounts.Load("finite-first")
	if err != nil {
		t.Fatal(err)
	}
	two, err := accounts.Load("finite-second")
	if err != nil {
		t.Fatal(err)
	}
	if one.Characters[0].Gold+two.Characters[0].Gold != 200 || len(one.Characters[0].Inventory)+len(two.Characters[0].Inventory) != 1 {
		t.Fatalf("accounts: %+v %+v", one.Characters[0], two.Characters[0])
	}
}

func TestGameRuntimeRejectsUnsupportedSecondaryCoinShopPreview(t *testing.T) {
	interactionStore := newMemoryInteractionDefinitionStore(t, nil)
	itemStore := newMemoryItemTemplateStore(t, defaultMerchantItemTemplates())
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, interactionStore, itemStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	_, err = runtime.CreateInteractionDefinition(interactionstore.Definition{
		Kind:  interactionstore.KindShopPreview,
		Ref:   "npc:secondary_coin_merchant",
		Title: "Unsupported Coins",
		Tabs: []interactionstore.MerchantCatalogTab{{
			Name:     "Tokens",
			CoinType: 1,
		}},
		Catalog: []interactionstore.MerchantCatalogEntry{{Tab: 0, Slot: 0, ItemVnum: 27001, Price: 1, Count: 1}},
	})
	if !errors.Is(err, interactionstore.ErrInvalidSnapshot) {
		t.Fatalf("expected unsupported secondary coin to fail closed, got %v", err)
	}
}

func TestGameRuntimeCreateOpenSafeboxInteractionDefinitionPersistsSnapshotAndResolvesDefinition(t *testing.T) {
	interactionStore := newMemoryInteractionDefinitionStore(t, nil)
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	wantDefinition := interactionstore.Definition{Kind: interactionstore.KindOpenSafebox, Ref: "npc:warehouse", Text: "Store your goods safely.", Size: 2}
	definition, err := runtime.CreateInteractionDefinition(wantDefinition)
	if err != nil {
		t.Fatalf("create open_safebox interaction definition: %v", err)
	}
	if !reflect.DeepEqual(definition, wantDefinition) {
		t.Fatalf("unexpected created open_safebox interaction definition: %+v", definition)
	}
	resolved, ok := runtime.ResolveInteractionDefinition(interactionstore.KindOpenSafebox, "npc:warehouse")
	if !ok || !reflect.DeepEqual(resolved, definition) {
		t.Fatalf("expected created open_safebox interaction definition to resolve, got definition=%+v ok=%v", resolved, ok)
	}
	persisted, err := interactionStore.Load()
	if err != nil {
		t.Fatalf("load persisted interaction definitions: %v", err)
	}
	want := interactionstore.Snapshot{Definitions: []interactionstore.Definition{wantDefinition}}
	if !reflect.DeepEqual(persisted, want) {
		t.Fatalf("unexpected persisted open_safebox interaction definitions:\n got: %#v\nwant: %#v", persisted, want)
	}
}

func TestGameRuntimeCreateOpenCubeInteractionDefinitionPersistsSnapshotAndResolvesDefinition(t *testing.T) {
	interactionStore := newMemoryInteractionDefinitionStore(t, nil)
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	wantDefinition := interactionstore.Definition{Kind: interactionstore.KindOpenCube, Ref: "npc:qa_cube", Text: "The craftsman lights the forge."}
	definition, err := runtime.CreateInteractionDefinition(wantDefinition)
	if err != nil {
		t.Fatalf("create open_cube interaction definition: %v", err)
	}
	if !reflect.DeepEqual(definition, wantDefinition) {
		t.Fatalf("unexpected created open_cube interaction definition: %+v", definition)
	}
	resolved, ok := runtime.ResolveInteractionDefinition(interactionstore.KindOpenCube, "npc:qa_cube")
	if !ok || !reflect.DeepEqual(resolved, definition) {
		t.Fatalf("expected created open_cube interaction definition to resolve, got definition=%+v ok=%v", resolved, ok)
	}
	persisted, err := interactionStore.Load()
	if err != nil {
		t.Fatalf("load persisted interaction definitions: %v", err)
	}
	want := interactionstore.Snapshot{Definitions: []interactionstore.Definition{wantDefinition}}
	if !reflect.DeepEqual(persisted, want) {
		t.Fatalf("unexpected persisted open_cube interaction definitions:\n got: %#v\nwant: %#v", persisted, want)
	}
}

func TestGameRuntimeCreateQuestFlagInteractionDefinitionPersistsSnapshotAndResolvesDefinition(t *testing.T) {
	interactionStore := newMemoryInteractionDefinitionStore(t, nil)
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	wantDefinition := interactionstore.Definition{Kind: interactionstore.KindQuestFlag, Ref: "quest:first_steps", Text: "Quest updated.", QuestRef: "quest:first_steps", QuestFlag: "met_guide", QuestFrom: 1, QuestTo: 2}

	definition, err := runtime.CreateInteractionDefinition(wantDefinition)
	if err != nil {
		t.Fatalf("create quest flag interaction definition: %v", err)
	}
	if !reflect.DeepEqual(definition, wantDefinition) {
		t.Fatalf("unexpected created quest flag interaction definition:\n got: %#v\nwant: %#v", definition, wantDefinition)
	}
	resolved, ok := runtime.ResolveInteractionDefinition(interactionstore.KindQuestFlag, "quest:first_steps")
	if !ok || !reflect.DeepEqual(resolved, definition) {
		t.Fatalf("expected created quest flag interaction definition to resolve, got definition=%+v ok=%v", resolved, ok)
	}
	persisted, err := interactionStore.Load()
	if err != nil {
		t.Fatalf("load persisted interaction definitions: %v", err)
	}
	wantSnapshot := interactionstore.Snapshot{Definitions: []interactionstore.Definition{wantDefinition}}
	if !reflect.DeepEqual(persisted, wantSnapshot) {
		t.Fatalf("unexpected persisted quest flag interaction definitions:\n got: %#v\nwant: %#v", persisted, wantSnapshot)
	}
}

func TestGameRuntimeCreateQuestFlagClearInteractionDefinitionPersistsSnapshotAndResolvesDefinition(t *testing.T) {
	interactionStore := newMemoryInteractionDefinitionStore(t, nil)
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	wantDefinition := interactionstore.Definition{Kind: interactionstore.KindQuestFlag, Ref: "quest:first_steps_reset", Text: "Quest cleared.", QuestRef: "quest:first_steps", QuestFlag: "met_guide", QuestFrom: 1, QuestTo: 0}

	definition, err := runtime.CreateInteractionDefinition(wantDefinition)
	if err != nil {
		t.Fatalf("create quest flag clear interaction definition: %v", err)
	}
	if !reflect.DeepEqual(definition, wantDefinition) {
		t.Fatalf("unexpected created quest flag clear interaction definition:\n got: %#v\nwant: %#v", definition, wantDefinition)
	}
	resolved, ok := runtime.ResolveInteractionDefinition(interactionstore.KindQuestFlag, "quest:first_steps_reset")
	if !ok || !reflect.DeepEqual(resolved, definition) {
		t.Fatalf("expected created quest flag clear interaction definition to resolve, got definition=%+v ok=%v", resolved, ok)
	}
	persisted, err := interactionStore.Load()
	if err != nil {
		t.Fatalf("load persisted interaction definitions: %v", err)
	}
	wantSnapshot := interactionstore.Snapshot{Definitions: []interactionstore.Definition{wantDefinition}}
	if !reflect.DeepEqual(persisted, wantSnapshot) {
		t.Fatalf("unexpected persisted quest flag clear interaction definitions:\n got: %#v\nwant: %#v", persisted, wantSnapshot)
	}
}

func TestGameRuntimeCreateQuestFlagTurnInInteractionDefinitionPersistsSnapshotAndResolvesDefinition(t *testing.T) {
	interactionStore := newMemoryInteractionDefinitionStore(t, nil)
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	wantDefinition := interactionstore.Definition{
		Kind:              interactionstore.KindQuestFlag,
		Ref:               "quest:first_steps_kill_turnin",
		Text:              "Quest updated: first_steps.killed_qa_mob = 0.",
		QuestRef:          "quest:first_steps",
		QuestFlag:         "killed_qa_mob",
		QuestFrom:         1,
		QuestTo:           0,
		RewardExperience:  50,
		RewardGold:        100,
		RewardItems:       []interactionstore.RewardItemEntry{{ItemVnum: 11200, Count: 1}},
		ConsumeItems:      []interactionstore.RewardItemEntry{{ItemVnum: 27001, Count: 1}},
		ConsumeGold:       25,
		ConsumeExperience: 10,
	}

	definition, err := runtime.CreateInteractionDefinition(wantDefinition)
	if err != nil {
		t.Fatalf("create quest flag turn-in interaction definition: %v", err)
	}
	if !reflect.DeepEqual(definition, wantDefinition) {
		t.Fatalf("unexpected created quest flag turn-in interaction definition:\n got: %#v\nwant: %#v", definition, wantDefinition)
	}
	resolved, ok := runtime.ResolveInteractionDefinition(interactionstore.KindQuestFlag, "quest:first_steps_kill_turnin")
	if !ok || !reflect.DeepEqual(resolved, definition) {
		t.Fatalf("expected created quest flag turn-in interaction definition to resolve, got definition=%+v ok=%v", resolved, ok)
	}
	persisted, err := interactionStore.Load()
	if err != nil {
		t.Fatalf("load persisted interaction definitions: %v", err)
	}
	wantSnapshot := interactionstore.Snapshot{Definitions: []interactionstore.Definition{wantDefinition}}
	if !reflect.DeepEqual(persisted, wantSnapshot) {
		t.Fatalf("unexpected persisted quest flag turn-in interaction definitions:\n got: %#v\nwant: %#v", persisted, wantSnapshot)
	}
}

func TestGameRuntimeUpsertQuestFlagTurnInInteractionDefinitionPersistsSnapshotAndResolvesDefinition(t *testing.T) {
	interactionStore := newMemoryInteractionDefinitionStore(t, []interactionstore.Definition{{
		Kind:      interactionstore.KindQuestFlag,
		Ref:       "quest:first_steps_kill_turnin",
		Text:      "Old turn-in text.",
		QuestRef:  "quest:first_steps",
		QuestFlag: "killed_qa_mob",
		QuestFrom: 1,
		QuestTo:   0,
	}})
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	wantDefinition := interactionstore.Definition{
		Kind:              interactionstore.KindQuestFlag,
		Ref:               "quest:first_steps_kill_turnin",
		Text:              "Quest updated: first_steps.killed_qa_mob = 0.",
		QuestRef:          "quest:first_steps",
		QuestFlag:         "killed_qa_mob",
		QuestFrom:         1,
		QuestTo:           0,
		RewardExperience:  50,
		RewardGold:        100,
		RewardItems:       []interactionstore.RewardItemEntry{{ItemVnum: 11200, Count: 1}},
		ConsumeItems:      []interactionstore.RewardItemEntry{{ItemVnum: 27001, Count: 1}},
		ConsumeGold:       25,
		ConsumeExperience: 10,
	}

	definition, err := runtime.UpsertInteractionDefinition(wantDefinition)
	if err != nil {
		t.Fatalf("upsert quest flag turn-in interaction definition: %v", err)
	}
	if !reflect.DeepEqual(definition, wantDefinition) {
		t.Fatalf("unexpected upserted quest flag turn-in interaction definition:\n got: %#v\nwant: %#v", definition, wantDefinition)
	}
	resolved, ok := runtime.ResolveInteractionDefinition(interactionstore.KindQuestFlag, "quest:first_steps_kill_turnin")
	if !ok || !reflect.DeepEqual(resolved, definition) {
		t.Fatalf("expected upserted quest flag turn-in interaction definition to resolve, got definition=%+v ok=%v", resolved, ok)
	}
	persisted, err := interactionStore.Load()
	if err != nil {
		t.Fatalf("load persisted interaction definitions: %v", err)
	}
	wantSnapshot := interactionstore.Snapshot{Definitions: []interactionstore.Definition{wantDefinition}}
	if !reflect.DeepEqual(persisted, wantSnapshot) {
		t.Fatalf("unexpected persisted quest flag turn-in interaction definitions after upsert:\n got: %#v\nwant: %#v", persisted, wantSnapshot)
	}
}

func TestGameRuntimeCreateInteractionDefinitionRejectsDuplicateDefinition(t *testing.T) {
	interactionStore := newMemoryInteractionDefinitionStore(t, []interactionstore.Definition{{Kind: interactionstore.KindInfo, Ref: "lore:alchemist", Text: "The alchemist studies forgotten herbs."}})
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	if _, err := runtime.CreateInteractionDefinition(interactionstore.Definition{Kind: interactionstore.KindInfo, Ref: "lore:alchemist", Text: "Duplicate"}); !errors.Is(err, ErrInteractionDefinitionExists) {
		t.Fatalf("expected ErrInteractionDefinitionExists, got %v", err)
	}
}

func TestGameRuntimeCreateInteractionDefinitionRejectsPathAmbiguousRef(t *testing.T) {
	interactionStore := newMemoryInteractionDefinitionStore(t, nil)
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	if _, err := runtime.CreateInteractionDefinition(interactionstore.Definition{Kind: interactionstore.KindInfo, Ref: "lore/alchemist", Text: "The alchemist studies forgotten herbs."}); !errors.Is(err, interactionstore.ErrInvalidSnapshot) {
		t.Fatalf("expected ErrInvalidSnapshot for path-ambiguous interaction ref, got %v", err)
	}
}

func TestGameRuntimeUpsertInteractionDefinitionPersistsDefinitionText(t *testing.T) {
	interactionStore := newMemoryInteractionDefinitionStore(t, []interactionstore.Definition{{Kind: interactionstore.KindTalk, Ref: "npc:village_guard", Text: "Old text."}})
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	definition, err := runtime.UpsertInteractionDefinition(interactionstore.Definition{Kind: interactionstore.KindTalk, Ref: "npc:village_guard", Text: "Keep your blade sharp."})
	if err != nil {
		t.Fatalf("upsert interaction definition: %v", err)
	}
	if definition.Kind != interactionstore.KindTalk || definition.Ref != "npc:village_guard" || definition.Text != "Keep your blade sharp." {
		t.Fatalf("unexpected upserted interaction definition: %+v", definition)
	}
	resolved, ok := runtime.ResolveInteractionDefinition(interactionstore.KindTalk, "npc:village_guard")
	if !ok || !reflect.DeepEqual(resolved, definition) {
		t.Fatalf("expected upserted interaction definition to resolve, got definition=%+v ok=%v", resolved, ok)
	}
	persisted, err := interactionStore.Load()
	if err != nil {
		t.Fatalf("load persisted interaction definitions: %v", err)
	}
	want := interactionstore.Snapshot{Definitions: []interactionstore.Definition{{Kind: interactionstore.KindTalk, Ref: "npc:village_guard", Text: "Keep your blade sharp."}}}
	if !reflect.DeepEqual(persisted, want) {
		t.Fatalf("unexpected persisted interaction definitions after upsert:\n got: %#v\nwant: %#v", persisted, want)
	}
}

func TestGameRuntimeUpsertWarpInteractionDefinitionPersistsPayload(t *testing.T) {
	interactionStore := newMemoryInteractionDefinitionStore(t, []interactionstore.Definition{{Kind: interactionstore.KindWarp, Ref: "npc:teleporter", MapIndex: 1, X: 100, Y: 200, Text: "Old gate."}})
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	definition, err := runtime.UpsertInteractionDefinition(interactionstore.Definition{Kind: interactionstore.KindWarp, Ref: "npc:teleporter", MapIndex: 42, X: 1700, Y: 2800, Text: "Step through the gate."})
	if err != nil {
		t.Fatalf("upsert warp interaction definition: %v", err)
	}
	if definition.Kind != interactionstore.KindWarp || definition.Ref != "npc:teleporter" || definition.MapIndex != 42 || definition.X != 1700 || definition.Y != 2800 || definition.Text != "Step through the gate." {
		t.Fatalf("unexpected upserted warp interaction definition: %+v", definition)
	}
	resolved, ok := runtime.ResolveInteractionDefinition(interactionstore.KindWarp, "npc:teleporter")
	if !ok || !reflect.DeepEqual(resolved, definition) {
		t.Fatalf("expected upserted warp interaction definition to resolve, got definition=%+v ok=%v", resolved, ok)
	}
	persisted, err := interactionStore.Load()
	if err != nil {
		t.Fatalf("load persisted interaction definitions: %v", err)
	}
	want := interactionstore.Snapshot{Definitions: []interactionstore.Definition{{Kind: interactionstore.KindWarp, Ref: "npc:teleporter", MapIndex: 42, X: 1700, Y: 2800, Text: "Step through the gate."}}}
	if !reflect.DeepEqual(persisted, want) {
		t.Fatalf("unexpected persisted warp interaction definitions after upsert:\n got: %#v\nwant: %#v", persisted, want)
	}
}

func TestGameRuntimeUpsertShopPreviewInteractionDefinitionPersistsStructuredCatalog(t *testing.T) {
	interactionStore := newMemoryInteractionDefinitionStore(t, []interactionstore.Definition{{
		Kind:  interactionstore.KindShopPreview,
		Ref:   "npc:merchant",
		Title: "Old Merchant",
		Catalog: []interactionstore.MerchantCatalogEntry{
			{Slot: 0, ItemVnum: 27001, Price: 25, Count: 1},
		},
	}})
	itemStore := newMemoryItemTemplateStore(t, defaultMerchantItemTemplates())
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, interactionStore, itemStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	definition, err := runtime.UpsertInteractionDefinition(defaultMerchantCatalogDefinition())
	if err != nil {
		t.Fatalf("upsert shop preview interaction definition: %v", err)
	}
	if definition.Kind != interactionstore.KindShopPreview || definition.Ref != "npc:merchant" || definition.Title != "Village Merchant" || !reflect.DeepEqual(definition.Catalog, defaultMerchantCatalogDefinition().Catalog) {
		t.Fatalf("unexpected upserted shop preview interaction definition: %+v", definition)
	}
	resolved, ok := runtime.ResolveInteractionDefinition(interactionstore.KindShopPreview, "npc:merchant")
	if !ok || !reflect.DeepEqual(resolved, definition) {
		t.Fatalf("expected upserted shop preview interaction definition to resolve, got definition=%+v ok=%v", resolved, ok)
	}
	persisted, err := interactionStore.Load()
	if err != nil {
		t.Fatalf("load persisted interaction definitions: %v", err)
	}
	want := interactionstore.Snapshot{Definitions: []interactionstore.Definition{defaultMerchantCatalogDefinition()}}
	if !reflect.DeepEqual(persisted, want) {
		t.Fatalf("unexpected persisted shop preview interaction definitions after upsert:\n got: %#v\nwant: %#v", persisted, want)
	}
}

func TestGameRuntimeRemoveInteractionDefinitionRejectsReferencedDefinition(t *testing.T) {
	interactionStore := newMemoryInteractionDefinitionStore(t, []interactionstore.Definition{{Kind: interactionstore.KindTalk, Ref: "npc:village_guard", Text: "Keep your blade sharp."}})
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}
	if _, ok := runtime.RegisterStaticActorWithInteraction("VillageGuard", bootstrapMapIndex, 1200, 2200, 20300, interactionstore.KindTalk, "npc:village_guard"); !ok {
		t.Fatal("expected static actor registration with interaction metadata to succeed")
	}

	if _, err := runtime.RemoveInteractionDefinition(interactionstore.KindTalk, "npc:village_guard"); !errors.Is(err, ErrInteractionDefinitionReferenced) {
		t.Fatalf("expected ErrInteractionDefinitionReferenced, got %v", err)
	}
	persisted, err := interactionStore.Load()
	if err != nil {
		t.Fatalf("load persisted interaction definitions: %v", err)
	}
	want := interactionstore.Snapshot{Definitions: []interactionstore.Definition{{Kind: interactionstore.KindTalk, Ref: "npc:village_guard", Text: "Keep your blade sharp."}}}
	if !reflect.DeepEqual(persisted, want) {
		t.Fatalf("expected referenced interaction definition snapshot to remain unchanged:\n got: %#v\nwant: %#v", persisted, want)
	}
}

func TestGameRuntimeRemoveInteractionDefinitionPersistsSnapshotOnSuccess(t *testing.T) {
	interactionStore := newMemoryInteractionDefinitionStore(t, []interactionstore.Definition{
		{Kind: interactionstore.KindInfo, Ref: "lore:alchemist", Text: "The alchemist studies forgotten herbs."},
		{Kind: interactionstore.KindTalk, Ref: "npc:village_guard", Text: "Keep your blade sharp."},
	})
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, loginticket.NewFileStore(t.TempDir()), nil, interactionStore)
	if err != nil {
		t.Fatalf("unexpected game runtime error: %v", err)
	}

	definition, err := runtime.RemoveInteractionDefinition(interactionstore.KindInfo, "lore:alchemist")
	if err != nil {
		t.Fatalf("remove interaction definition: %v", err)
	}
	if definition.Kind != interactionstore.KindInfo || definition.Ref != "lore:alchemist" {
		t.Fatalf("unexpected removed interaction definition: %+v", definition)
	}
	if _, ok := runtime.ResolveInteractionDefinition(interactionstore.KindInfo, "lore:alchemist"); ok {
		t.Fatal("expected removed interaction definition to stop resolving")
	}
	persisted, err := interactionStore.Load()
	if err != nil {
		t.Fatalf("load persisted interaction definitions: %v", err)
	}
	want := interactionstore.Snapshot{Definitions: []interactionstore.Definition{{Kind: interactionstore.KindTalk, Ref: "npc:village_guard", Text: "Keep your blade sharp."}}}
	if !reflect.DeepEqual(persisted, want) {
		t.Fatalf("unexpected persisted interaction definitions after remove:\n got: %#v\nwant: %#v", persisted, want)
	}
}
