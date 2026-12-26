package minimal

import (
	"errors"
	"fmt"
	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/interactionstore"
	itemcatalog "github.com/MikelCalvo/go-metin2-server/internal/itemstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	combatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/combat"
	interactproto "github.com/MikelCalvo/go-metin2-server/internal/proto/interact"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/queststate"
	"github.com/MikelCalvo/go-metin2-server/internal/staticstore"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

type pveTurnInFailOnceStore struct {
	accountstore.Store
	armed    bool
	failures int
}

func (s *pveTurnInFailOnceStore) Save(a accountstore.Account) error {
	if s.armed {
		s.armed = false
		s.failures++
		return errors.New("injected account save failure")
	}
	return s.Store.Save(a)
}

func TestPVEQuestTurnInSaveRetry(t *testing.T) {
	const (
		initialGold = 40
		initialEXP  = 40
		killGold    = 60
		killEXP     = 75
		potionVnum  = 27001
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
	failing := &pveTurnInFailOnceStore{Store: accounts}
	newRuntime := func(stage string) *gameRuntime {
		t.Helper()
		runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(cfg, loginticket.NewFileStore(cfg.LoginTicketStoreDir), failing, staticstore.NewFileStore(cfg.StaticActorStorePath), interactionstore.NewFileStore(cfg.InteractionStorePath), itemcatalog.NewFileStore(cfg.ItemTemplateStorePath), nil)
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
	authFactory, err := NewAuthSessionFactoryWithValidatedConfig(cfg)
	if err != nil {
		t.Fatalf("construct auth factory: %v", err)
	}
	key := pveJourneyAuth(t, authFactory)
	flow, entry, closeFlow := pveJourneyEnter(t, runtime, key, hero, initialEXP, "first login")
	defer closeFlow()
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

	// Snapshot all live and persisted state before the injected failure.
	beforeCurrency, ok := runtime.CurrencySnapshot(hero.Name)
	if !ok {
		t.Fatal("missing currency")
	}
	beforePoints, ok := runtime.PointsSnapshot(hero.Name)
	if !ok {
		t.Fatal("missing points")
	}
	beforeInv, ok := runtime.InventorySnapshot(hero.Name)
	if !ok {
		t.Fatal("missing inventory")
	}
	beforeAccount, err := accounts.Load(StubLogin)
	if err != nil || len(beforeAccount.Characters) != 1 {
		t.Fatalf("before turn-in account: %+v err=%v", beforeAccount, err)
	}
	storedHero := beforeAccount.Characters[0]
	if storedHero.Gold != initialGold+killGold || storedHero.Points[bootstrapExperiencePointType] != initialEXP+killEXP || len(storedHero.Inventory) != 1 || storedHero.Inventory[0].ID != row.ItemID || storedHero.Inventory[0].Vnum != potionVnum || storedHero.Inventory[0].Count != 1 {
		t.Fatalf("before turn-in stored character lacks expected balances or potion: %+v", storedHero)
	}
	questStore := queststate.NewFileStore(cfg.QuestStateStorePath)
	assertStoredCredit := func(stage string, snapshot queststate.Snapshot) {
		t.Helper()
		matches := 0
		for _, flag := range snapshot.Flags {
			if flag.Character == hero.Name && flag.QuestRef == "quest:first_steps" && flag.Name == "killed_qa_mob" {
				matches++
				if flag.Value != 1 {
					t.Fatalf("%s: stored credit value = %d, want 1", stage, flag.Value)
				}
			}
		}
		if matches != 1 {
			t.Fatalf("%s: found %d stored kill credits, want 1", stage, matches)
		}
	}
	beforeQuest, err := questStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	assertStoredCredit("before turn-in", beforeQuest)
	credit, present, err := runtime.QuestStateFlag(hero.Name, "quest:first_steps", "killed_qa_mob")
	if err != nil || !present || credit.Value != 1 {
		t.Fatalf("missing kill credit: %+v %v %v", credit, present, err)
	}
	if q := flushServerFrames(t, flow); len(q) != 0 {
		t.Fatalf("unexpected queued frames before turn-in: %d", len(q))
	}
	failing.armed = true
	now = now.Add(staticActorInteractionCooldown)
	out := pveJourneySend(t, flow, "failed turn-in", interact(hunterVID))
	if failing.failures != 1 {
		t.Fatalf("injected Save failures = %d, want 1", failing.failures)
	}
	if len(out) != 0 {
		t.Fatalf("failed turn-in emitted %d frames", len(out))
	}
	if q := flushServerFrames(t, flow); len(q) != 0 {
		t.Fatalf("failed turn-in queued %d frames", len(q))
	}
	currency, ok := runtime.CurrencySnapshot(hero.Name)
	if !ok || !reflect.DeepEqual(currency, beforeCurrency) {
		t.Fatalf("currency changed: %+v -> %+v", beforeCurrency, currency)
	}
	points, ok := runtime.PointsSnapshot(hero.Name)
	if !ok || !reflect.DeepEqual(points, beforePoints) {
		t.Fatalf("points changed: %+v -> %+v", beforePoints, points)
	}
	inv, ok := runtime.InventorySnapshot(hero.Name)
	if !ok || !reflect.DeepEqual(inv, beforeInv) {
		t.Fatalf("inventory changed: %+v -> %+v", beforeInv, inv)
	}
	account, err := accounts.Load(StubLogin)
	if err != nil || !reflect.DeepEqual(account, beforeAccount) {
		t.Fatalf("account changed: %+v -> %+v err=%v", beforeAccount, account, err)
	}
	quest, err := questStore.Load()
	if err != nil || !reflect.DeepEqual(quest, beforeQuest) {
		t.Fatalf("quest changed: %+v -> %+v err=%v", beforeQuest, quest, err)
	}
	assertStoredCredit("failed turn-in", quest)
	credit, present, err = runtime.QuestStateFlag(hero.Name, "quest:first_steps", "killed_qa_mob")
	if err != nil || !present || credit.Value != 1 {
		t.Fatalf("live credit changed: %+v %v %v", credit, present, err)
	}
	runtime.accountStore = failing.Store
	now = now.Add(staticActorInteractionCooldown)
	out = pveJourneySend(t, flow, "retry turn-in", interact(hunterVID))
	if len(out) != 7 {
		t.Fatalf("retry emitted %d frames, want 7", len(out))
	}
	chat, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
	if err != nil || chat.Message != "Quest updated: first_steps.killed_qa_mob = 0." {
		t.Fatalf("chat: %+v %v", chat, err)
	}
	for i, want := range []struct {
		typ           uint8
		amount, value int32
	}{{bootstrapGoldPointType, -25, 75}, {bootstrapExperiencePointType, -10, 105}, {bootstrapGoldPointType, 100, 175}, {bootstrapExperiencePointType, 50, 155}} {
		got, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[i+1]))
		if err != nil || got.VID != hero.VID || got.Type != want.typ || got.Amount != want.amount || got.Value != want.value {
			t.Fatalf("point frame %d: %+v err=%v want=%+v", i+1, got, err, want)
		}
	}
	del, err := itemproto.DecodeDel(decodeSingleFrame(t, out[5]))
	if err != nil || del.Position != itemproto.InventoryPosition(0) {
		t.Fatalf("delete: %+v %v", del, err)
	}
	set, err := itemproto.DecodeSet(decodeSingleFrame(t, out[6]))
	if err != nil || set.Position != itemproto.InventoryPosition(0) || set.Vnum != 11200 || set.Count != 1 {
		t.Fatalf("set: %+v %v", set, err)
	}
	assertCompleted := func(stage string) {
		t.Helper()
		pveJourneyBalance(t, runtime, hero, 175, 155, stage)
		live, ok := runtime.InventorySnapshot(hero.Name)
		if !ok || len(live.Inventory) != 1 || live.Inventory[0].ID == 0 || live.Inventory[0].ID == row.ItemID || live.Inventory[0].Vnum != 11200 || live.Inventory[0].Count != 1 || live.Inventory[0].Slot != 0 {
			t.Fatalf("%s live inventory: %+v", stage, live)
		}
		a, err := accounts.Load(StubLogin)
		if err != nil || len(a.Characters) != 1 {
			t.Fatalf("%s account: %+v %v", stage, a, err)
		}
		c := a.Characters[0]
		if c.Gold != 175 || c.Points[bootstrapExperiencePointType] != 155 || len(c.Inventory) != 1 || c.Inventory[0].ID != live.Inventory[0].ID || c.Inventory[0].Vnum != 11200 || c.Inventory[0].Count != 1 || c.Inventory[0].Slot != 0 {
			t.Fatalf("%s stored character: %+v", stage, c)
		}
		_, present, err := runtime.QuestStateFlag(hero.Name, "quest:first_steps", "killed_qa_mob")
		if err != nil || present {
			t.Fatalf("%s live credit: %v %v", stage, present, err)
		}
		q, err := questStore.Load()
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range q.Flags {
			if f.Character == hero.Name && f.QuestRef == "quest:first_steps" && f.Name == "killed_qa_mob" {
				t.Fatalf("%s stored credit: %+v", stage, f)
			}
		}
	}
	assertCompleted("retry")
	queued := flushServerFrames(t, flow)
	for _, raw := range queued {
		f := decodeSingleFrame(t, raw)
		if chat, err := chatproto.DecodeChatDelivery(f); err == nil {
			t.Fatalf("unexpected queued turn-in chat: %+v", chat)
		}
		if item, err := itemproto.DecodeSet(f); err == nil {
			t.Fatalf("unexpected queued item reward: %+v", item)
		}
		if item, err := itemproto.DecodeDel(f); err == nil {
			t.Fatalf("unexpected queued item consumption: %+v", item)
		}
		if point, err := worldproto.DecodePlayerPointChange(f); err == nil && (point.Type == bootstrapGoldPointType || point.Type == bootstrapExperiencePointType) {
			t.Fatalf("unexpected queued turn-in scalar: %+v", point)
		}
	}
	now = now.Add(staticActorInteractionCooldown)
	again := pveJourneySend(t, flow, "repeat turn-in", interact(hunterVID))
	if len(again) != 1 {
		t.Fatalf("repeat emitted %d frames", len(again))
	}
	pveJourneyChat(t, "repeat", again, questFlagInsufficientMaterialsInfoMessage)
	assertCompleted("repeat")
	if q := flushServerFrames(t, flow); len(q) != 0 {
		t.Fatalf("repeat queued %d frames", len(q))
	}
}
