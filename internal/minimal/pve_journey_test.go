package minimal

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	authproto "github.com/MikelCalvo/go-metin2-server/internal/proto/auth"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	combatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/combat"
	"github.com/MikelCalvo/go-metin2-server/internal/proto/frame"
	interactproto "github.com/MikelCalvo/go-metin2-server/internal/proto/interact"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	loginproto "github.com/MikelCalvo/go-metin2-server/internal/proto/login"
	shopproto "github.com/MikelCalvo/go-metin2-server/internal/proto/shop"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/queststate"
	"github.com/MikelCalvo/go-metin2-server/internal/service"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

// TestPVEJourneyRespawnRewards characterizes two lives without changing quest rules.
func TestPVEJourneyRespawnRewards(t *testing.T) {
	const initialGold, initialEXP, killGold, killEXP = 40, 40, 60, 75
	const potion = 27001
	root := t.TempDir()
	path := func(store string) string { return filepath.Join(root, store, "snapshot.json") }
	cfg := config.Service{
		PprofAddr: "127.0.0.1:6060", LegacyAddr: "127.0.0.1:13000", PublicAddr: "127.0.0.1",
		LoginTicketStoreDir: filepath.Join(root, "tickets"), AccountStoreDir: filepath.Join(root, "accounts"),
		StaticActorStorePath: path("actors"), InteractionStorePath: path("interactions"),
		ItemTemplateStorePath: path("templates"), QuestStateStorePath: path("quests"),
		GroundItemStorePath: path("ground"), SafeboxStorePath: path("safebox"), CubeRecipeStorePath: path("cube"),
	}
	accounts := accountstore.NewFileStore(cfg.AccountStoreDir)
	ground := worldruntime.NewGroundItemFileStore(cfg.GroundItemStorePath)
	hero := peerVisibilityCharacter("PVEJourney", 0x01030160, 0x02040160, 469500, 964200, 0, 101, 201)
	hero.Gold = initialGold
	hero.Points[bootstrapExperiencePointType] = initialEXP
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: hero.Empire, Characters: []loginticket.Character{hero}}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	newRuntime := func() *gameRuntime {
		t.Helper()
		r, err := NewGameRuntime(cfg)
		if err != nil {
			t.Fatal(err)
		}
		r.now = func() time.Time { return now }
		r.sharedWorld.now = r.now
		return r
	}
	runtime := newRuntime()
	const profile = "qa_pve_vertical_practice_mob"
	wasRegistered := worldruntime.ValidStaticActorCombatProfile(profile)
	if !wasRegistered {
		t.Cleanup(func() { worldruntime.UnregisterStaticActorCombatProfileForTest(profile) })
	}
	if _, err := runtime.ImportContentBundle(loadBootstrapPveVerticalAuthoringBundle(t)); err != nil {
		t.Fatal(err)
	}
	mob := pveJourneyActor(t, runtime, "QAPveVerticalMob")
	auth, err := NewAuthSessionFactoryWithValidatedConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	key := pveJourneyAuth(t, auth)
	flow, _, closeFlow := pveJourneyEnter(t, runtime, key, hero, initialEXP, "initial")
	attack := combatproto.EncodeClientAttack(combatproto.ClientAttackPacket{AttackType: combatproto.ClientAttackTypeNormal, TargetVID: mob})
	var ids []uint64
	assertState := func(stage string, world *gameRuntime, lives int) {
		t.Helper()
		gold, exp := uint64(initialGold+lives*killGold), int32(initialEXP+lives*killEXP)
		pveJourneyBalance(t, world, hero, gold, exp, stage)
		pveJourneyNoGround(t, world, ground, stage)
		inv, ok := world.InventorySnapshot(hero.Name)
		if !ok || len(inv.Inventory) != len(ids) {
			t.Fatalf("%s: inventory=%+v", stage, inv)
		}
		stored, err := accounts.Load(StubLogin)
		if err != nil || len(stored.Characters) != 1 {
			t.Fatalf("%s: account load: %+v %v", stage, stored, err)
		}
		ch := stored.Characters[0]
		if ch.Gold != gold || ch.Points[bootstrapExperiencePointType] != exp || len(ch.Inventory) != len(ids) {
			t.Fatalf("%s: account=%+v", stage, ch)
		}
		for i, id := range ids {
			if inv.Inventory[i].ID != id || inv.Inventory[i].Vnum != potion || inv.Inventory[i].Count != uint16(lives) || ch.Inventory[i].ID != id || ch.Inventory[i].Vnum != potion || ch.Inventory[i].Count != uint16(lives) {
				t.Fatalf("%s: item %d live=%+v file=%+v", stage, i, inv.Inventory, ch.Inventory)
			}
		}
	}
	pveJourneyBalance(t, runtime, hero, initialGold, initialEXP, "initial")
	for life := 1; life <= 2; life++ {
		stage := fmt.Sprintf("life %d", life)
		target := pveJourneyOne(t, stage+" select", pveJourneySend(t, flow, stage+" select", combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: mob})), combatproto.DecodeServerTarget)
		if target.TargetVID != mob || target.HPPercent != 100 {
			t.Fatalf("%s target: %+v", stage, target)
		}
		drainAcceptedTargetCreateNewIfQueued(t, flow)
		for _, hp := range []uint8{75, 50, 25} {
			out := pveJourneySend(t, flow, stage+" hit", attack)
			refresh := pveJourneyOne(t, stage+" hit", out, combatproto.DecodeServerTarget)
			if refresh.TargetVID != mob || refresh.HPPercent != hp {
				t.Fatalf("%s hit: %+v", stage, refresh)
			}
			now = now.Add(bootstrapNormalAttackCadenceWindow)
		}
		reward := stripKillingHitDeathPrefix(t, pveJourneySend(t, flow, stage+" kill", attack), mob, 5, stage)
		pveJourneyPoint(t, stage+" EXP", reward, hero.VID, bootstrapExperiencePointType, killEXP, int32(initialEXP+life*killEXP))
		pveJourneyPoint(t, stage+" gold", reward, hero.VID, bootstrapGoldPointType, killGold, int32(initialGold+life*killGold))
		drop := pveJourneyOne(t, stage+" drop", reward, itemproto.DecodeGroundAdd)
		owner := pveJourneyOne(t, stage+" ownership", reward, itemproto.DecodeOwnership)
		if drop.VID == 0 || drop.Vnum != potion || owner.VID != drop.VID || owner.OwnerName != hero.Name {
			t.Fatalf("%s: drop=%+v owner=%+v", stage, drop, owner)
		}
		now = now.Add(bootstrapNormalAttackCadenceWindow)
		if out := pveJourneySend(t, flow, stage+" dead attack", attack); len(out) != 0 {
			t.Fatalf("%s: dead attack frames=%d", stage, len(out))
		}
		pveJourneyBalance(t, runtime, hero, uint64(initialGold+life*killGold), int32(initialEXP+life*killEXP), stage+" retry")
		pending, err := ground.Load()
		if err != nil || len(pending.GroundItems) != 1 {
			t.Fatalf("%s: ground=%+v err=%v", stage, pending, err)
		}
		row := pending.GroundItems[0]
		if row.VID != drop.VID || row.Vnum != potion || row.ItemID == 0 || row.ItemCount == nil || *row.ItemCount != 1 || row.OwnerLogin != StubLogin || row.OwnerCharacterID != hero.ID {
			t.Fatalf("%s: row=%+v", stage, row)
		}
		pickup := pickupGroundItem(t, flow, drop.VID)
		if len(pickup) != 3 {
			t.Fatalf("%s: pickup frames=%d", stage, len(pickup))
		}
		del, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, pickup[0]))
		if err != nil || del.VID != drop.VID {
			t.Fatalf("%s: pickup del=%+v err=%v", stage, del, err)
		}
		if life == 1 {
			pveJourneyItem(t, stage+" pickup", pickup, itemproto.InventoryPosition(0), potion)
		} else {
			update := pveJourneyOne(t, stage+" stack", pickup, itemproto.DecodeUpdate)
			if update.Position != itemproto.InventoryPosition(0) || update.Count != 2 {
				t.Fatalf("%s: stack update=%+v", stage, update)
			}
		}
		got := pveJourneyOne(t, stage+" item get", pickup, itemproto.DecodeGet)
		if got.Vnum != potion || got.Count != 1 {
			t.Fatalf("%s: get=%+v", stage, got)
		}
		carried, ok := runtime.InventorySnapshot(hero.Name)
		if !ok || len(carried.Inventory) != 1 || carried.Inventory[0].ID == 0 {
			t.Fatalf("%s: pickup inventory=%+v", stage, carried)
		}
		carriedID := carried.Inventory[0].ID
		if life == 1 {
			if carriedID != row.ItemID {
				t.Fatalf("%s: identity ground=%d carried=%d", stage, row.ItemID, carriedID)
			}
			ids = append(ids, carriedID)
		} else if carriedID != ids[0] {
			t.Fatalf("%s: stack identity changed: %d != %d", stage, carriedID, ids[0])
		}
		assertState(stage+" picked up", runtime, life)
		if life == 1 {
			now = now.Add(2 * time.Second)
			rebuild := flushServerFrames(t, flow)
			if len(rebuild) != 4 {
				t.Fatalf("respawn: wanted 4 rebuild frames, got %d", len(rebuild))
			}
			add := pveJourneyOne(t, "respawn add", rebuild, worldproto.DecodeCharacterAdd)
			if add.VID != mob || add.RaceNum != 20350 {
				t.Fatalf("respawn rebuilt wrong mob: %+v", add)
			}
			if len(pveJourneyDecode(t, rebuild, worldproto.DecodePlayerPointChange)) != 0 || len(pveJourneyDecode(t, rebuild, itemproto.DecodeGroundAdd)) != 0 {
				t.Fatal("respawn granted reward or drop")
			}
			assertState("respawn", runtime, 1)
			if out := pveJourneySend(t, flow, "stale attack after respawn", attack); len(out) != 0 {
				t.Fatalf("stale attack after respawn emitted %d frames", len(out))
			}
			assertState("respawn stale attack", runtime, 1)
		}
	}
	closeFlow()
	if !wasRegistered {
		worldruntime.UnregisterStaticActorCombatProfileForTest(profile)
	}
	reopened := newRuntime()
	reentry, _, closeReentry := pveJourneyEnter(t, reopened, key, hero, initialEXP+2*killEXP, "reconstruction")
	defer closeReentry()
	_ = reentry
	assertState("reconstructed", reopened, 2)
}

// TestPVEJourney follows the same character from auth through authored content,
// then checks a fresh session and a new runtime against the resulting files.
func TestPVEJourney(t *testing.T) {
	const (
		initialGold = 40
		initialEXP  = 40
		killGold    = 60
		killEXP     = 75
		turnInGold  = 100 - 25
		turnInEXP   = 50 - 10
		buyPrice    = 50
		sellCredit  = 2
		finalGold   = initialGold + killGold + turnInGold - buyPrice + sellCredit
		finalEXP    = initialEXP + killEXP + turnInEXP
		potionVnum  = 27001
		swordVnum   = 11200
	)
	root := t.TempDir()
	path := func(store string) string { return filepath.Join(root, store, "snapshot.json") }
	cfg := config.Service{
		PprofAddr:             "127.0.0.1:6060",
		LegacyAddr:            "127.0.0.1:13000",
		PublicAddr:            "127.0.0.1",
		LoginTicketStoreDir:   filepath.Join(root, "tickets"),
		AccountStoreDir:       filepath.Join(root, "accounts"),
		StaticActorStorePath:  path("actors"),
		InteractionStorePath:  path("interactions"),
		ItemTemplateStorePath: path("templates"),
		QuestStateStorePath:   path("quests"),
		GroundItemStorePath:   path("ground"),
		SafeboxStorePath:      path("safebox"),
		CubeRecipeStorePath:   path("cube"),
	}
	accounts := accountstore.NewFileStore(cfg.AccountStoreDir)
	ground := worldruntime.NewGroundItemFileStore(cfg.GroundItemStorePath)
	hero := peerVisibilityCharacter("PVEJourney", 0x01030160, 0x02040160, 469500, 964200, 0, 101, 201)
	hero.Gold = initialGold
	hero.Points[bootstrapExperiencePointType] = initialEXP
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: hero.Empire, Characters: []loginticket.Character{hero}}); err != nil {
		t.Fatalf("seed character: %v", err)
	}

	now := time.Now().UTC()
	newRuntime := func(stage string) *gameRuntime {
		t.Helper()
		runtime, err := NewGameRuntime(cfg)
		if err != nil {
			t.Fatalf("%s: construct runtime from fixture stores: %v", stage, err)
		}
		runtime.now = func() time.Time { return now }
		runtime.sharedWorld.now = runtime.now
		return runtime
	}
	runtime := newRuntime("initial")
	bundle := loadBootstrapPveVerticalAuthoringBundle(t)
	const profile = "qa_pve_vertical_practice_mob"
	profileWasRegistered := worldruntime.ValidStaticActorCombatProfile(profile)
	if !profileWasRegistered {
		t.Cleanup(func() { worldruntime.UnregisterStaticActorCombatProfileForTest(profile) })
	}
	if _, err := runtime.ImportContentBundle(bundle); err != nil {
		t.Fatalf("import authored PvE bundle: %v", err)
	}
	guideVID := pveJourneyActor(t, runtime, "QuestGuide")
	mobVID := pveJourneyActor(t, runtime, "QAPveVerticalMob")
	hunterVID := pveJourneyActor(t, runtime, "QuestHunter")
	merchantVID := pveJourneyActor(t, runtime, "Merchant")
	authFactory, err := NewAuthSessionFactoryWithValidatedConfig(cfg)
	if err != nil {
		t.Fatalf("construct auth factory: %v", err)
	}
	key := pveJourneyAuth(t, authFactory)
	flow, entry, closeFlow := pveJourneyEnter(t, runtime, key, hero, initialEXP, "first login")
	visible := false
	for _, add := range pveJourneyDecode(t, entry, worldproto.DecodeCharacterAdd) {
		if add.VID == mobVID && add.RaceNum == 20350 {
			visible = true
		}
	}
	if !visible {
		t.Fatalf("expected authored practice mob %d (race 20350) in entry frames", mobVID)
	}
	pveJourneyBalance(t, runtime, hero, initialGold, initialEXP, "initial entry")
	interact := func(vid uint32) []byte {
		return interactproto.EncodeRequest(interactproto.RequestPacket{TargetVID: vid})
	}
	pveJourneyChat(t, "guide unlock", pveJourneySend(t, flow, "guide unlock", interact(guideVID)), "Quest updated: first_steps.met_guide = 1.")

	target := pveJourneyOne(t, "select practice mob", pveJourneySend(t, flow, "target mob", combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: mobVID})), combatproto.DecodeServerTarget)
	if target.TargetVID != mobVID || target.HPPercent != 100 {
		t.Fatalf("expected to target full-health mob %d, got %+v", mobVID, target)
	}
	drainAcceptedTargetCreateNewIfQueued(t, flow)
	attack := combatproto.EncodeClientAttack(combatproto.ClientAttackPacket{AttackType: combatproto.ClientAttackTypeNormal, TargetVID: mobVID})
	for hit, hp := range []uint8{75, 50, 25} {
		stage := fmt.Sprintf("nonlethal hit %d", hit+1)
		out := pveJourneySend(t, flow, stage, attack)
		refresh := pveJourneyOne(t, stage, out, combatproto.DecodeServerTarget)
		if refresh.TargetVID != mobVID || refresh.HPPercent != hp {
			t.Fatalf("%s: expected mob %d at %d%% HP, got %+v", stage, mobVID, hp, refresh)
		}
		pveJourneyBalance(t, runtime, hero, initialGold, initialEXP, stage)
		now = now.Add(bootstrapNormalAttackCadenceWindow)
	}
	kill := pveJourneySend(t, flow, "killing hit", attack)
	rewards := stripKillingHitDeathPrefix(t, kill, mobVID, 5, "journey killing hit")
	pveJourneyPoint(t, "kill EXP", rewards, hero.VID, bootstrapExperiencePointType, killEXP, initialEXP+killEXP)
	pveJourneyPoint(t, "kill gold", rewards, hero.VID, bootstrapGoldPointType, killGold, initialGold+killGold)
	pveJourneyChat(t, "kill credit", rewards, "Quest updated: first_steps.killed_qa_mob = 1.")
	drop := pveJourneyOne(t, "kill ground drop", rewards, itemproto.DecodeGroundAdd)
	owner := pveJourneyOne(t, "kill drop ownership", rewards, itemproto.DecodeOwnership)
	if drop.VID == 0 || drop.Vnum != potionVnum || drop.X != hero.X || drop.Y != hero.Y || owner.VID != drop.VID || owner.OwnerName != hero.Name {
		t.Fatalf("expected one owned potion drop at character position, got drop=%+v owner=%+v", drop, owner)
	}
	now = now.Add(bootstrapNormalAttackCadenceWindow)
	if out := pveJourneySend(t, flow, "retry attack before respawn", attack); len(out) != 0 {
		t.Fatalf("attack on the dead mob emitted %d frames", len(out))
	}
	pveJourneyBalance(t, runtime, hero, initialGold+killGold, initialEXP+killEXP, "killed mob and repeated attack")
	pending, err := ground.Load()
	if err != nil || len(pending.GroundItems) != 1 {
		t.Fatalf("expected exactly one persisted drop after retry, got %d err=%v", len(pending.GroundItems), err)
	}
	row := pending.GroundItems[0]
	if row.VID != drop.VID || row.Vnum != potionVnum || row.ItemID == 0 || row.ItemCount == nil || *row.ItemCount != 1 || row.OwnerLogin != StubLogin || row.OwnerCharacterID != hero.ID {
		t.Fatalf("unexpected persisted kill drop: %+v", row)
	}
	pickupPveVerticalAuthoredDrop(t, flow, drop.VID, "journey")
	pveJourneyNoGround(t, runtime, ground, "pickup")
	carried, ok := runtime.InventorySnapshot(hero.Name)
	if !ok || len(carried.Inventory) != 1 || carried.Inventory[0].ID != row.ItemID || carried.Inventory[0].Vnum != potionVnum || carried.Inventory[0].Count != 1 {
		t.Fatalf("expected to carry exactly the picked-up potion, got %+v", carried)
	}

	turnIn := pveJourneySend(t, flow, "turn in loot", interact(hunterVID))
	pveJourneyChat(t, "turn in loot", turnIn, "Quest updated: first_steps.killed_qa_mob = 0.")
	pveJourneyItem(t, "turn-in sword", turnIn, itemproto.InventoryPosition(0), swordVnum)
	pveJourneyBalance(t, runtime, hero, initialGold+killGold+turnInGold, finalEXP, "quest turn-in")
	carried, ok = runtime.InventorySnapshot(hero.Name)
	if !ok || len(carried.Inventory) != 1 || carried.Inventory[0].ID == 0 || carried.Inventory[0].ID == row.ItemID || carried.Inventory[0].Vnum != swordVnum || carried.Inventory[0].Count != 1 {
		t.Fatalf("expected the potion to be replaced by one quest sword, got %+v", carried)
	}
	swordID := carried.Inventory[0].ID
	weapon := mustEquipmentPosition(t, 4)
	equip := pveJourneySend(t, flow, "equip quest sword", itemproto.EncodeClientMove(itemproto.ClientMovePacket{Source: itemproto.InventoryPosition(0), Destination: weapon}))
	pveJourneyItem(t, "equipped quest sword", equip, weapon, swordVnum)
	appearance := pveJourneyOne(t, "equipped sword appearance", equip, worldproto.DecodeCharacterUpdate)
	if appearance.VID != hero.VID || appearance.Parts[1] != 11201 {
		t.Fatalf("expected weapon appearance 11201 on character %d, got %+v", hero.VID, appearance)
	}

	shop := pveJourneyOne(t, "open merchant", pveJourneySend(t, flow, "open merchant", interact(merchantVID)), shopproto.DecodeServerStart)
	if shop.OwnerVID != merchantVID || shop.Items[0].Vnum != potionVnum || shop.Items[0].Price != buyPrice || shop.Items[0].Count != 1 {
		t.Fatalf("unexpected merchant potion offer: owner=%d slot 0=%+v", shop.OwnerVID, shop.Items[0])
	}
	buy := pveJourneySend(t, flow, "buy potion", shopproto.EncodeClientBuy(shopproto.ClientBuyPacket{CatalogSlot: 0}))
	pveJourneyItem(t, "bought potion", buy, itemproto.InventoryPosition(0), potionVnum)
	pveJourneyBalance(t, runtime, hero, finalGold-sellCredit, finalEXP, "merchant purchase")
	sell := pveJourneySend(t, flow, "sell potion", shopproto.EncodeClientSell(shopproto.ClientSellPacket{Slot: 0}))
	deleteItem := pveJourneyOne(t, "sold potion delete", sell, itemproto.DecodeDel)
	if deleteItem.Position != itemproto.InventoryPosition(0) {
		t.Fatalf("unexpected sold slot: %+v", deleteItem)
	}
	pveJourneyPoint(t, "sale credit", sell, hero.VID, bootstrapGoldPointType, sellCredit, finalGold)
	pveJourneyOne(t, "close merchant", pveJourneySend(t, flow, "close merchant", shopproto.EncodeClientEnd()), func(in frame.Frame) (struct{}, error) {
		return struct{}{}, shopproto.DecodeServerEnd(in)
	})

	assertProgress := func(stage string, world *gameRuntime) {
		t.Helper()
		pveJourneyBalance(t, world, hero, finalGold, finalEXP, stage)
		pveJourneyNoGround(t, world, ground, stage)
		inv, invOK := world.InventorySnapshot(hero.Name)
		equip, equipOK := world.EquipmentSnapshot(hero.Name)
		if !invOK || !equipOK || len(inv.Inventory) != 0 || len(equip.Equipment) != 1 || equip.Equipment[0].ID != swordID || equip.Equipment[0].Vnum != swordVnum || equip.Equipment[0].Count != 1 || equip.Equipment[0].EquipSlot != inventory.EquipmentSlotWeapon.String() {
			t.Fatalf("%s: expected no carried items and the same equipped sword %d, got inventory=%+v equipment=%+v", stage, swordID, inv, equip)
		}
		guide, present, err := world.QuestStateFlag(hero.Name, "quest:first_steps", "met_guide")
		if err != nil || !present || guide.Value != 1 {
			t.Fatalf("%s: expected guide unlock to persist, got %+v present=%v err=%v", stage, guide, present, err)
		}
		credit, present, err := world.QuestStateFlag(hero.Name, "quest:first_steps", "killed_qa_mob")
		if err != nil || present {
			t.Fatalf("%s: expected turn-in to consume kill credit, got %+v present=%v err=%v", stage, credit, present, err)
		}
		stored, err := accountstore.NewFileStore(cfg.AccountStoreDir).Load(StubLogin)
		if err != nil || len(stored.Characters) != 1 {
			t.Fatalf("%s: reread character from account file: count=%d err=%v", stage, len(stored.Characters), err)
		}
		got := stored.Characters[0]
		if got.ID != hero.ID || got.VID != hero.VID || got.Name != hero.Name || got.Gold != finalGold || got.Points[bootstrapExperiencePointType] != finalEXP || len(got.Inventory) != 0 || len(got.Equipment) != 1 || got.Equipment[0].ID != swordID || got.Equipment[0].Vnum != swordVnum || got.Equipment[0].Count != 1 || got.Equipment[0].EquipSlot != inventory.EquipmentSlotWeapon {
			t.Fatalf("%s: unexpected account file: id=%d vid=%d name=%q gold=%d EXP=%d inventory=%+v equipment=%+v", stage, got.ID, got.VID, got.Name, got.Gold, got.Points[bootstrapExperiencePointType], got.Inventory, got.Equipment)
		}
	}
	assertProgress("completed journey", runtime)
	closeFlow()

	assertReentry := func(stage string, world *gameRuntime) {
		t.Helper()
		session, boot, closeSession := pveJourneyEnter(t, world, key, hero, finalEXP, stage)
		defer closeSession()
		pveJourneyItem(t, stage+" equipped bootstrap sword", boot, weapon, swordVnum)
		hasAppearance := false
		for _, info := range pveJourneyDecode(t, boot, worldproto.DecodeCharacterAdditionalInfo) {
			if info.VID == hero.VID && info.Name == hero.Name && info.Parts[1] == 11201 {
				hasAppearance = true
				break
			}
		}
		if !hasAppearance {
			t.Fatalf("%s: missing character bootstrap appearance for the equipped sword", stage)
		}
		if adds := pveJourneyDecode(t, boot, itemproto.DecodeGroundAdd); len(adds) != 0 {
			t.Fatalf("%s: picked-up loot returned in entry frames: %+v", stage, adds)
		}
		assertProgress(stage, world)
		if out := pickupGroundItem(t, session, drop.VID); len(out) != 0 {
			t.Fatalf("%s: retry of the original pickup emitted %d frames", stage, len(out))
		}
		retry := pveJourneySend(t, session, stage+" repeat turn-in", interact(pveJourneyActor(t, world, "QuestHunter")))
		pveJourneyChat(t, stage+" repeat turn-in", retry, questFlagInsufficientMaterialsInfoMessage)
		if len(retry) != 1 {
			t.Fatalf("%s: repeat turn-in emitted %d frames, wanted only refusal chat", stage, len(retry))
		}
		assertProgress(stage+" after retries", world)
	}
	assertReentry("reconnect", runtime)
	// Forget any combat-profile registration owned by this test before reading
	// the static-actor file again. Do not reimport content or seed state.
	if !profileWasRegistered {
		worldruntime.UnregisterStaticActorCombatProfileForTest(profile)
	}
	reopened := newRuntime("reconstruction")
	pveJourneyActor(t, reopened, "QAPveVerticalMob")
	// The reused ticket's roster predates the kill, so the new runtime must
	// read the updated account file for the progress to appear.
	assertReentry("reconstructed runtime", reopened)
}

func TestPVEJourneyLootUseTurnIn(t *testing.T) {
	const (
		initialGold = 40
		initialEXP  = 40
		killGold    = 60
		killEXP     = 75
		turnInGold  = 100 - 25
		turnInEXP   = 50 - 10
		buyPrice    = 50
		finalEXP    = initialEXP + killEXP + turnInEXP
		potionVnum  = 27001
		swordVnum   = 11200
	)
	root := t.TempDir()
	path := func(store string) string { return filepath.Join(root, store, "snapshot.json") }
	cfg := config.Service{
		PprofAddr:             "127.0.0.1:6060",
		LegacyAddr:            "127.0.0.1:13000",
		PublicAddr:            "127.0.0.1",
		LoginTicketStoreDir:   filepath.Join(root, "tickets"),
		AccountStoreDir:       filepath.Join(root, "accounts"),
		StaticActorStorePath:  path("actors"),
		InteractionStorePath:  path("interactions"),
		ItemTemplateStorePath: path("templates"),
		QuestStateStorePath:   path("quests"),
		GroundItemStorePath:   path("ground"),
		SafeboxStorePath:      path("safebox"),
		CubeRecipeStorePath:   path("cube"),
	}
	accounts := accountstore.NewFileStore(cfg.AccountStoreDir)
	ground := worldruntime.NewGroundItemFileStore(cfg.GroundItemStorePath)
	hero := peerVisibilityCharacter("PVEJourney", 0x01030160, 0x02040160, 469500, 964200, 0, 101, 201)
	hero.Gold = initialGold
	hero.Points[bootstrapExperiencePointType] = initialEXP
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: hero.Empire, Characters: []loginticket.Character{hero}}); err != nil {
		t.Fatalf("seed character: %v", err)
	}

	now := time.Now().UTC()
	newRuntime := func(stage string) *gameRuntime {
		t.Helper()
		runtime, err := NewGameRuntime(cfg)
		if err != nil {
			t.Fatalf("%s: construct runtime from fixture stores: %v", stage, err)
		}
		runtime.now = func() time.Time { return now }
		runtime.sharedWorld.now = runtime.now
		return runtime
	}
	runtime := newRuntime("initial")
	bundle := loadBootstrapPveVerticalAuthoringBundle(t)
	const profile = "qa_pve_vertical_practice_mob"
	profileWasRegistered := worldruntime.ValidStaticActorCombatProfile(profile)
	if !profileWasRegistered {
		t.Cleanup(func() { worldruntime.UnregisterStaticActorCombatProfileForTest(profile) })
	}
	if _, err := runtime.ImportContentBundle(bundle); err != nil {
		t.Fatalf("import authored PvE bundle: %v", err)
	}
	guideVID := pveJourneyActor(t, runtime, "QuestGuide")
	mobVID := pveJourneyActor(t, runtime, "QAPveVerticalMob")
	hunterVID := pveJourneyActor(t, runtime, "QuestHunter")
	merchantVID := pveJourneyActor(t, runtime, "Merchant")
	authFactory, err := NewAuthSessionFactoryWithValidatedConfig(cfg)
	if err != nil {
		t.Fatalf("construct auth factory: %v", err)
	}
	key := pveJourneyAuth(t, authFactory)
	flow, entry, closeFlow := pveJourneyEnter(t, runtime, key, hero, initialEXP, "first login")
	visible := false
	for _, add := range pveJourneyDecode(t, entry, worldproto.DecodeCharacterAdd) {
		if add.VID == mobVID && add.RaceNum == 20350 {
			visible = true
		}
	}
	if !visible {
		t.Fatalf("expected authored practice mob %d (race 20350) in entry frames", mobVID)
	}
	pveJourneyBalance(t, runtime, hero, initialGold, initialEXP, "initial entry")
	interact := func(vid uint32) []byte {
		return interactproto.EncodeRequest(interactproto.RequestPacket{TargetVID: vid})
	}
	pveJourneyChat(t, "guide unlock", pveJourneySend(t, flow, "guide unlock", interact(guideVID)), "Quest updated: first_steps.met_guide = 1.")

	target := pveJourneyOne(t, "select practice mob", pveJourneySend(t, flow, "target mob", combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: mobVID})), combatproto.DecodeServerTarget)
	if target.TargetVID != mobVID || target.HPPercent != 100 {
		t.Fatalf("expected to target full-health mob %d, got %+v", mobVID, target)
	}
	drainAcceptedTargetCreateNewIfQueued(t, flow)
	attack := combatproto.EncodeClientAttack(combatproto.ClientAttackPacket{AttackType: combatproto.ClientAttackTypeNormal, TargetVID: mobVID})
	for hit, hp := range []uint8{75, 50, 25} {
		stage := fmt.Sprintf("nonlethal hit %d", hit+1)
		out := pveJourneySend(t, flow, stage, attack)
		refresh := pveJourneyOne(t, stage, out, combatproto.DecodeServerTarget)
		if refresh.TargetVID != mobVID || refresh.HPPercent != hp {
			t.Fatalf("%s: expected mob %d at %d%% HP, got %+v", stage, mobVID, hp, refresh)
		}
		pveJourneyBalance(t, runtime, hero, initialGold, initialEXP, stage)
		now = now.Add(bootstrapNormalAttackCadenceWindow)
	}
	kill := pveJourneySend(t, flow, "killing hit", attack)
	rewards := stripKillingHitDeathPrefix(t, kill, mobVID, 5, "journey killing hit")
	pveJourneyPoint(t, "kill EXP", rewards, hero.VID, bootstrapExperiencePointType, killEXP, initialEXP+killEXP)
	pveJourneyPoint(t, "kill gold", rewards, hero.VID, bootstrapGoldPointType, killGold, initialGold+killGold)
	pveJourneyChat(t, "kill credit", rewards, "Quest updated: first_steps.killed_qa_mob = 1.")
	drop := pveJourneyOne(t, "kill ground drop", rewards, itemproto.DecodeGroundAdd)
	owner := pveJourneyOne(t, "kill drop ownership", rewards, itemproto.DecodeOwnership)
	if drop.VID == 0 || drop.Vnum != potionVnum || drop.X != hero.X || drop.Y != hero.Y || owner.VID != drop.VID || owner.OwnerName != hero.Name {
		t.Fatalf("expected one owned potion drop at character position, got drop=%+v owner=%+v", drop, owner)
	}
	now = now.Add(bootstrapNormalAttackCadenceWindow)
	if out := pveJourneySend(t, flow, "retry attack before respawn", attack); len(out) != 0 {
		t.Fatalf("attack on the dead mob emitted %d frames", len(out))
	}
	pveJourneyBalance(t, runtime, hero, initialGold+killGold, initialEXP+killEXP, "killed mob and repeated attack")
	pending, err := ground.Load()
	if err != nil || len(pending.GroundItems) != 1 {
		t.Fatalf("expected exactly one persisted drop after retry, got %d err=%v", len(pending.GroundItems), err)
	}
	row := pending.GroundItems[0]
	if row.VID != drop.VID || row.Vnum != potionVnum || row.ItemID == 0 || row.ItemCount == nil || *row.ItemCount != 1 || row.OwnerLogin != StubLogin || row.OwnerCharacterID != hero.ID {
		t.Fatalf("unexpected persisted kill drop: %+v", row)
	}
	pickupPveVerticalAuthoredDrop(t, flow, drop.VID, "journey")
	pveJourneyNoGround(t, runtime, ground, "pickup")
	carried, ok := runtime.InventorySnapshot(hero.Name)
	if !ok || len(carried.Inventory) != 1 || carried.Inventory[0].ID != row.ItemID || carried.Inventory[0].Vnum != potionVnum || carried.Inventory[0].Count != 1 {
		t.Fatalf("expected to carry exactly the picked-up potion, got %+v", carried)
	}

	// Three authored retaliations each subtract two from the seeded 750 points.
	beforeUse, ok := runtime.PointsSnapshot(hero.Name)
	if !ok || beforeUse.Points[bootstrapPlayerPointValueIndex] != 744 {
		t.Fatalf("before potion: expected 744 points, got %+v present=%v", beforeUse, ok)
	}
	use := pveJourneySend(t, flow, "use looted potion", itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(0)}))
	pveJourneyPoint(t, "potion point", use, hero.VID, bootstrapPlayerPointType, 50, 794)
	deleted := pveJourneyOne(t, "used potion delete", use, itemproto.DecodeDel)
	if deleted.Position != itemproto.InventoryPosition(0) {
		t.Fatalf("unexpected used potion position: %+v", deleted)
	}

	assertState := func(stage string, world *gameRuntime, gold uint64, exp int32, credit bool, swordID uint64) {
		t.Helper()
		pveJourneyBalance(t, world, hero, gold, exp, stage)
		pveJourneyNoGround(t, world, ground, stage)
		points, ok := world.PointsSnapshot(hero.Name)
		if !ok || points.Points[bootstrapPlayerPointValueIndex] != 794 {
			t.Fatalf("%s: expected live potion point 794: %+v present=%v", stage, points, ok)
		}
		inv, ok := world.InventorySnapshot(hero.Name)
		if !ok || (swordID == 0 && len(inv.Inventory) != 0) || (swordID != 0 && (len(inv.Inventory) != 1 || inv.Inventory[0].ID != swordID || inv.Inventory[0].Vnum != swordVnum || inv.Inventory[0].Count != 1)) {
			t.Fatalf("%s: unexpected live inventory: %+v present=%v", stage, inv, ok)
		}
		flag, present, err := world.QuestStateFlag(hero.Name, "quest:first_steps", "killed_qa_mob")
		if err != nil || present != credit || (credit && flag.Value != 1) {
			t.Fatalf("%s: kill credit=%+v present=%v err=%v", stage, flag, present, err)
		}
		guide, present, err := world.QuestStateFlag(hero.Name, "quest:first_steps", "met_guide")
		if err != nil || !present || guide.Value != 1 {
			t.Fatalf("%s: guide=%+v present=%v err=%v", stage, guide, present, err)
		}
		stored, err := accountstore.NewFileStore(cfg.AccountStoreDir).Load(StubLogin)
		if err != nil || len(stored.Characters) != 1 {
			t.Fatalf("%s: account load: %+v err=%v", stage, stored, err)
		}
		ch := stored.Characters[0]
		if ch.Gold != gold || ch.Points[bootstrapExperiencePointType] != exp || ch.Points[bootstrapPlayerPointValueIndex] != 794 || (swordID == 0 && len(ch.Inventory) != 0) || (swordID != 0 && (len(ch.Inventory) != 1 || ch.Inventory[0].ID != swordID || ch.Inventory[0].Vnum != swordVnum || ch.Inventory[0].Count != 1)) || len(ch.Equipment) != 0 {
			t.Fatalf("%s: unexpected file-backed character: %+v", stage, ch)
		}
		flags, err := queststate.NewFileStore(cfg.QuestStateStorePath).Load()
		if err != nil {
			t.Fatalf("%s: quest file: %v", stage, err)
		}
		var haveGuide, haveCredit bool
		for _, f := range flags.Flags {
			if f.Character == hero.Name && f.QuestRef == "quest:first_steps" {
				if f.Name == "met_guide" && f.Value == 1 {
					haveGuide = true
				}
				if f.Name == "killed_qa_mob" {
					if f.Value != 1 {
						t.Fatalf("%s: unexpected file credit %+v", stage, f)
					}
					haveCredit = true
				}
			}
		}
		if !haveGuide || haveCredit != credit {
			t.Fatalf("%s: quest file flags %+v", stage, flags)
		}
	}
	assertState("potion used", runtime, initialGold+killGold, initialEXP+killEXP, true, 0)
	refusal := pveJourneySend(t, flow, "hunter without potion", interact(hunterVID))
	pveJourneyChat(t, "hunter without potion", refusal, questFlagInsufficientMaterialsInfoMessage)
	if len(refusal) != 1 {
		t.Fatalf("missing potion refusal emitted %d frames", len(refusal))
	}
	assertState("refusal", runtime, initialGold+killGold, initialEXP+killEXP, true, 0)

	shop := pveJourneyOne(t, "merchant", pveJourneySend(t, flow, "merchant", interact(merchantVID)), shopproto.DecodeServerStart)
	if shop.OwnerVID != merchantVID || shop.Items[0].Vnum != potionVnum || shop.Items[0].Price != buyPrice || shop.Items[0].Count != 1 {
		t.Fatalf("unexpected shop: %+v", shop)
	}
	buy := pveJourneySend(t, flow, "buy replacement", shopproto.EncodeClientBuy(shopproto.ClientBuyPacket{CatalogSlot: 0}))
	pveJourneyItem(t, "buy replacement", buy, itemproto.InventoryPosition(0), potionVnum)
	carried, ok = runtime.InventorySnapshot(hero.Name)
	if !ok || len(carried.Inventory) != 1 || carried.Inventory[0].ID == row.ItemID || carried.Inventory[0].Vnum != potionVnum || carried.Inventory[0].Count != 1 {
		t.Fatalf("replacement: %+v", carried)
	}
	pveJourneyOne(t, "close merchant", pveJourneySend(t, flow, "close merchant", shopproto.EncodeClientEnd()), func(in frame.Frame) (struct{}, error) { return struct{}{}, shopproto.DecodeServerEnd(in) })
	now = now.Add(staticActorInteractionCooldown)
	turnIn := pveJourneySend(t, flow, "turn in replacement", interact(hunterVID))
	pveJourneyChat(t, "turn in replacement", turnIn, "Quest updated: first_steps.killed_qa_mob = 0.")
	pveJourneyItem(t, "turn in sword", turnIn, itemproto.InventoryPosition(0), swordVnum)
	carried, ok = runtime.InventorySnapshot(hero.Name)
	if !ok || len(carried.Inventory) != 1 || carried.Inventory[0].ID == 0 || carried.Inventory[0].Vnum != swordVnum || carried.Inventory[0].Count != 1 {
		t.Fatalf("turn-in inventory: %+v", carried)
	}
	swordID := carried.Inventory[0].ID
	gold := uint64(initialGold + killGold - buyPrice + turnInGold)
	assertState("completed", runtime, gold, finalEXP, false, swordID)
	closeFlow()
	assertReentry := func(stage string, world *gameRuntime) {
		t.Helper()
		session, boot, closeSession := pveJourneyEnter(t, world, key, hero, finalEXP, stage)
		defer closeSession()
		pveJourneyItem(t, stage+" sword", boot, itemproto.InventoryPosition(0), swordVnum)
		assertState(stage, world, gold, finalEXP, false, swordID)
		retry := pveJourneySend(t, session, stage+" retry", interact(pveJourneyActor(t, world, "QuestHunter")))
		pveJourneyChat(t, stage+" retry", retry, questFlagInsufficientMaterialsInfoMessage)
		if len(retry) != 1 {
			t.Fatalf("%s: retry emitted %d frames", stage, len(retry))
		}
		assertState(stage+" after retry", world, gold, finalEXP, false, swordID)
	}
	assertReentry("reconnect", runtime)
	if !profileWasRegistered {
		worldruntime.UnregisterStaticActorCombatProfileForTest(profile)
	}
	reopened := newRuntime("reconstruction")
	assertReentry("reconstructed runtime", reopened)
}

func pveJourneyAuth(t *testing.T, factory service.SessionFactory) uint32 {
	t.Helper()
	flow := factory()
	mustCompleteSecureHandshake(t, flow)
	login, err := authproto.EncodeLogin3(authproto.Login3Packet{Login: StubLogin, Password: StubPassword})
	if err != nil {
		t.Fatalf("encode auth login: %v", err)
	}
	auth := pveJourneyOne(t, "auth ticket", pveJourneySend(t, flow, "auth login", login), authproto.DecodeAuthSuccess)
	if auth.Result != 1 || auth.LoginKey == 0 {
		t.Fatalf("auth did not issue a successful nonzero ticket: %+v", auth)
	}
	return auth.LoginKey
}

func pveJourneyEnter(t *testing.T, runtime *gameRuntime, key uint32, hero loginticket.Character, exp int32, stage string) (service.SessionFlow, [][]byte, func()) {
	t.Helper()
	flow := runtime.SessionFactory()()
	closed := false
	closeFlow := func() {
		t.Helper()
		if !closed {
			closed = true
			closeSessionFlow(t, flow)
			if _, ok := runtime.ConnectedCharacterSnapshot(hero.Name); ok {
				t.Fatalf("%s: character is still connected after session close", stage)
			}
		}
	}
	t.Cleanup(closeFlow)
	mustCompleteSecureHandshake(t, flow)
	login, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: key})
	if err != nil {
		t.Fatalf("%s: encode game login: %v", stage, err)
	}
	roster := pveJourneyOne(t, stage+" roster", pveJourneySend(t, flow, stage+" game login", login), loginproto.DecodeLoginSuccess4)
	if player := roster.Players[0]; player.ID != hero.ID || player.Name != hero.Name {
		t.Fatalf("%s: slot 0 is not %s (%d): %+v", stage, hero.Name, hero.ID, player)
	}
	selected := pveJourneySend(t, flow, stage+" select", worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 0}))
	main := pveJourneyOne(t, stage+" main character", selected, worldproto.DecodeMainCharacter)
	if main.VID != hero.VID || main.Name != hero.Name || main.X != hero.X || main.Y != hero.Y {
		t.Fatalf("%s: unexpected selected character: %+v", stage, main)
	}
	points := pveJourneyOne(t, stage+" character points", selected, worldproto.DecodePlayerPoints)
	if got := points.Points[bootstrapExperiencePointType]; got != exp {
		t.Fatalf("%s: selection packet EXP = %d, want %d", stage, got, exp)
	}
	entry := pveJourneySend(t, flow, stage+" enter", worldproto.EncodeEnterGame())
	connected, ok := runtime.ConnectedCharacterSnapshot(hero.Name)
	if !ok || connected.VID != hero.VID || connected.MapIndex != hero.MapIndex || connected.X != hero.X || connected.Y != hero.Y || connected.Dead {
		t.Fatalf("%s: unexpected entered character: %+v", stage, connected)
	}
	return flow, entry, closeFlow
}

func pveJourneyActor(t *testing.T, runtime *gameRuntime, name string) uint32 {
	t.Helper()
	for _, actor := range runtime.StaticActors() {
		if actor.Name == name && actor.EntityID != 0 {
			return uint32(actor.EntityID)
		}
	}
	t.Fatalf("missing authored actor %s", name)
	return 0
}

func pveJourneySend(t *testing.T, flow service.SessionFlow, stage string, raw []byte) [][]byte {
	t.Helper()
	out, err := flow.HandleClientFrame(decodeSingleFrame(t, raw))
	if err != nil {
		t.Fatalf("%s: handle frame: %v", stage, err)
	}
	return out
}

func pveJourneyDecode[T any](t *testing.T, out [][]byte, decode func(frame.Frame) (T, error)) []T {
	t.Helper()
	var matching []T
	for _, raw := range out {
		if packet, err := decode(decodeSingleFrame(t, raw)); err == nil {
			matching = append(matching, packet)
		}
	}
	return matching
}

func pveJourneyOne[T any](t *testing.T, stage string, out [][]byte, decode func(frame.Frame) (T, error)) T {
	t.Helper()
	matching := pveJourneyDecode(t, out, decode)
	if len(matching) != 1 {
		t.Fatalf("%s: wanted exactly one matching packet, got %d from %d frames", stage, len(matching), len(out))
	}
	return matching[0]
}

func pveJourneyChat(t *testing.T, stage string, out [][]byte, want string) {
	t.Helper()
	got := pveJourneyOne(t, stage, out, chatproto.DecodeChatDelivery)
	if got.Type != chatproto.ChatTypeInfo || got.Message != want {
		t.Fatalf("%s: expected info chat %q, got %+v", stage, want, got)
	}
}

func pveJourneyPoint(t *testing.T, stage string, out [][]byte, vid uint32, pointType uint8, amount, value int32) {
	t.Helper()
	var matching []worldproto.PlayerPointChangePacket
	for _, change := range pveJourneyDecode(t, out, worldproto.DecodePlayerPointChange) {
		if change.Type == pointType {
			matching = append(matching, change)
		}
	}
	want := worldproto.PlayerPointChangePacket{VID: vid, Type: pointType, Amount: amount, Value: value}
	if len(matching) != 1 || matching[0] != want {
		t.Fatalf("%s: expected one point change %+v, got %+v", stage, want, matching)
	}
}

func pveJourneyItem(t *testing.T, stage string, out [][]byte, pos itemproto.Position, vnum uint32) {
	t.Helper()
	set := pveJourneyOne(t, stage, out, itemproto.DecodeSet)
	if set.Position != pos || set.Vnum != vnum || set.Count != 1 {
		t.Fatalf("%s: expected one item %d at %+v, got %+v", stage, vnum, pos, set)
	}
}

func pveJourneyBalance(t *testing.T, runtime *gameRuntime, hero loginticket.Character, gold uint64, exp int32, stage string) {
	t.Helper()
	currency, currencyOK := runtime.CurrencySnapshot(hero.Name)
	points, pointsOK := runtime.PointsSnapshot(hero.Name)
	if !currencyOK || !pointsOK || currency.Gold != gold || points.Points[bootstrapExperiencePointType] != exp {
		t.Fatalf("%s: live gold/EXP = %d/%d (present=%v/%v), want %d/%d", stage, currency.Gold, points.Points[bootstrapExperiencePointType], currencyOK, pointsOK, gold, exp)
	}
}

func pveJourneyNoGround(t *testing.T, runtime *gameRuntime, store worldruntime.GroundItemStore, stage string) {
	t.Helper()
	stored, err := store.Load()
	live := runtime.sharedWorld.DurableGroundItemSnapshot()
	if err != nil || len(stored.GroundItems) != 0 || len(live.GroundItems) != 0 {
		t.Fatalf("%s: expected empty ground in memory and on disk, got live=%d file=%d err=%v", stage, len(live.GroundItems), len(stored.GroundItems), err)
	}
}
