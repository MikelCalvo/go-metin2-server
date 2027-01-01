package minimal

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/contentbundle"
	"github.com/MikelCalvo/go-metin2-server/internal/interactionstore"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	interactproto "github.com/MikelCalvo/go-metin2-server/internal/proto/interact"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	"github.com/MikelCalvo/go-metin2-server/internal/queststate"
	"github.com/MikelCalvo/go-metin2-server/internal/staticstore"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

func TestPickupQuestWriterUnlocksAuthoredService(t *testing.T) {
	hero := peerVisibilityCharacter("PickupServiceHero", 0x01031b10, 0x02041b10, 1100, 2100, 0, 101, 201)
	run := startRewardIdentityKill(t, "pickup-service", 0x01051b10, rewardIdentityPotionVnum, 0, []loginticket.Character{hero})
	run.runtime.staticStore = staticstore.NewMemoryStore()
	run.runtime.interactionStore = interactionstore.NewMemoryStore()
	run.runtime.questStateStore = queststate.NewFileStore(filepath.Join(t.TempDir(), "quest.json"))
	var bundle contentbundle.Bundle
	raw := `{"static_actors":[{"name":"GatedGuide","map_index":1,"x":1200,"y":2200,"race_num":20302,"interaction_kind":"talk","interaction_ref":"npc:gated_guide"}],"item_templates":[{"vnum":27001,"name":"Small Red Potion","stackable":true,"max_count":200}],"interaction_definitions":[{"kind":"talk","ref":"npc:gated_guide","text":"Welcome.","quest_ref":"quest:first_steps","quest_flag":"collected","quest_from":1}],"pickup_quest_writers":[{"item_vnum":27001,"quest_ref":"quest:first_steps","quest_flag":"collected","quest_to":1}]}`
	if err := json.Unmarshal([]byte(raw), &bundle); err != nil {
		t.Fatal(err)
	}
	if _, err := run.runtime.ImportContentBundle(bundle); err != nil {
		t.Fatalf("import: %v", err)
	}
	exported, err := run.runtime.ExportContentBundle()
	if err != nil || len(exported.PickupQuestWriters) != 1 {
		t.Fatalf("export: %+v %v", exported, err)
	}
	var actor uint32
	for _, a := range run.runtime.StaticActors() {
		if a.Name == "GatedGuide" {
			actor = uint32(a.EntityID)
		}
	}
	if actor == 0 {
		t.Fatal("missing guide")
	}
	now := time.Unix(1_700_000_901, 0)
	run.runtime.now = func() time.Time { return now }
	run.runtime.sharedWorld.now = run.runtime.now
	talk := func(want string) {
		t.Helper()
		now = now.Add(time.Second * 2)
		out, err := run.flows[0].HandleClientFrame(decodeSingleFrame(t, interactproto.EncodeRequest(interactproto.RequestPacket{TargetVID: actor})))
		if err != nil || len(out) != 1 {
			t.Fatalf("talk frames=%d err=%v", len(out), err)
		}
		delivery, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
		if err != nil || delivery.Message != want {
			t.Fatalf("talk=%+v err=%v want=%q", delivery, err, want)
		}
	}
	talk("Quest requirements are not met.")
	assertRewardIdentityPickupFrames(t, pickupGroundItem(t, run.flows[0], run.ground.VID), run.ground.VID, rewardIdentityPotionVnum, false)
	talk("GatedGuide:\nWelcome.")
	closeSessionFlow(t, run.flows[0])
	flow, _ := enterGameWithLoginTicket(t, run.runtime.SessionFactory(), run.logins[0], 0x7a7a0001)
	run.flows[0] = flow
	defer closeSessionFlow(t, flow)
	talk("GatedGuide:\nWelcome.")
}

func TestPickupQuestWriterRejectsWrongItemAndFullInventory(t *testing.T) {
	for _, full := range []bool{false, true} {
		t.Run(map[bool]string{false: "wrong item", true: "full"}[full], func(t *testing.T) {
			hero := peerVisibilityCharacter("PickupNegativeHero", 0x01031c10, 0x02041c10, 1100, 2100, 0, 101, 201)
			vnum := rewardIdentityCharmVnum
			if full {
				for slot := inventory.SlotIndex(0); slot < inventory.CarriedInventorySlotCount; slot++ {
					hero.Inventory = append(hero.Inventory, inventory.ItemInstance{ID: 9000 + uint64(slot), Vnum: rewardIdentityTrinketVnum, Count: 1, Slot: slot})
				}
			}
			run := startRewardIdentityKill(t, "pickup-negative", 0x01051c10, vnum, 0, []loginticket.Character{hero})
			run.runtime.questStateStore = queststate.NewMemoryStore()
			writerVnum := rewardIdentityPotionVnum
			if full {
				writerVnum = vnum
			}
			run.runtime.replacePickupQuestWriters([]contentbundle.PickupQuestWriter{{ItemVnum: writerVnum, QuestRef: "quest:first_steps", QuestFlag: "collected", QuestTo: 1}})
			out := pickupGroundItem(t, run.flows[0], run.ground.VID)
			if full && len(out) != 1 {
				t.Fatalf("full inventory output %d", len(out))
			}
			if !full {
				assertRewardIdentityPickupFrames(t, out, run.ground.VID, vnum, false)
			}
			_, exists, err := run.runtime.QuestStateFlag(hero.Name, "quest:first_steps", "collected")
			if err != nil || exists {
				t.Fatalf("unexpected progress exists=%v err=%v", exists, err)
			}
		})
	}
}

type pickupTestGroundStore struct {
	fail      bool
	snapshots []worldruntime.DurableGroundItemSnapshot
}

func (s *pickupTestGroundStore) Load() (worldruntime.DurableGroundItemSnapshot, error) {
	return worldruntime.DurableGroundItemSnapshot{}, nil
}
func (s *pickupTestGroundStore) Save(v worldruntime.DurableGroundItemSnapshot) error {
	s.snapshots = append(s.snapshots, v)
	if s.fail {
		return errors.New("ground save failed")
	}
	return nil
}

func TestPickupQuestWriterPersistsAfterGroundRemoval(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "confirmed", true: "ground save failure"}[fail], func(t *testing.T) {
			hero := peerVisibilityCharacter("PickupWriterHero", 0x01031a10, 0x02041a10, 1100, 2100, 0, 101, 201)
			run := startRewardIdentityKill(t, "pickup-writer", 0x01051a10, rewardIdentityPotionVnum, 0, []loginticket.Character{hero})
			store := &pickupTestGroundStore{fail: fail}
			run.runtime.groundItemStore = store
			run.runtime.questStateStore = queststate.NewFileStore(filepath.Join(t.TempDir(), "quest.json"))
			run.runtime.replacePickupQuestWriters([]contentbundle.PickupQuestWriter{{ItemVnum: rewardIdentityPotionVnum, QuestRef: "quest:first_steps", QuestFlag: "collected", QuestTo: 1}})
			out := pickupGroundItem(t, run.flows[0], run.ground.VID)
			if fail && len(out) != 0 {
				t.Fatalf("failure returned frames %d", len(out))
			}
			if !fail {
				assertRewardIdentityPickupFrames(t, out, run.ground.VID, rewardIdentityPotionVnum, false)
			}
			if len(store.snapshots) != 1 || len(store.snapshots[0].GroundItems) != 0 {
				t.Fatalf("ground saves: %+v", store.snapshots)
			}
			if replay := pickupGroundItem(t, run.flows[0], run.ground.VID); len(replay) != 0 {
				t.Fatalf("replay frames %d", len(replay))
			}
			flag, exists, err := run.runtime.QuestStateFlag(hero.Name, "quest:first_steps", "collected")
			if err != nil {
				t.Fatal(err)
			}
			if exists == fail || (exists && flag.Value != 1) {
				t.Fatalf("flag=%+v exists=%v fail=%v", flag, exists, fail)
			}
			account := loadRewardIdentityCharacter(t, run.accounts, run.logins[0])
			if len(account.Inventory) != 1 {
				t.Fatalf("account save must precede ground save: %+v", account.Inventory)
			}
		})
	}
}

func TestPickupQuestWriterAccountSaveFailureStopsProgress(t *testing.T) {
	tickets := loginticket.NewFileStore(t.TempDir())
	hero := peerVisibilityCharacter("PickupAccountFailure", 0x01031e20, 0x02041e20, 1300, 2300, 0, 101, 201)
	hero.Inventory = []inventory.ItemInstance{{ID: 1903, Vnum: 27002, Count: 4, Slot: 5}}
	const login = "pickup-account-failure"
	issuePeerTicket(t, tickets, login, 0x373737f3, hero)
	accounts := newDeferredFailingAccountStore(1, accountstore.Account{Login: login, Empire: hero.Empire, Characters: cloneCharacters([]loginticket.Character{hero})})
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, tickets, accounts)
	if err != nil {
		t.Fatal(err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x373737f3)
	defer closeSessionFlow(t, flow)
	ground := dropAndDecodeGroundAdd(t, flow, itemproto.InventoryPosition(5))
	store := &pickupTestGroundStore{}
	runtime.groundItemStore = store
	runtime.questStateStore = queststate.NewMemoryStore()
	runtime.replacePickupQuestWriters([]contentbundle.PickupQuestWriter{{ItemVnum: 27002, QuestRef: "quest:first_steps", QuestFlag: "collected", QuestTo: 1}})
	if out := pickupGroundItem(t, flow, ground.VID); len(out) != 0 {
		t.Fatalf("failed account save returned %d frames", len(out))
	}
	if !runtime.sharedWorld.GroundItemExists(ground.VID) || len(store.snapshots) != 0 {
		t.Fatal("ground removal followed failed account save")
	}
	if _, exists, err := runtime.QuestStateFlag(hero.Name, "quest:first_steps", "collected"); err != nil || exists {
		t.Fatalf("unexpected progress exists=%v err=%v", exists, err)
	}
}

func TestPickupQuestWriterQuestSaveFailureIsPartial(t *testing.T) {
	hero := peerVisibilityCharacter("PickupQuestFailure", 0x01031e10, 0x02041e10, 1100, 2100, 0, 101, 201)
	run := startRewardIdentityKill(t, "pickup-quest-failure", 0x01051e10, rewardIdentityPotionVnum, 0, []loginticket.Character{hero})
	ground := &pickupTestGroundStore{}
	run.runtime.groundItemStore = ground
	run.runtime.questStateStore = &deleteDurableFailingQuest{Store: queststate.NewMemoryStore(), failSave: true}
	run.runtime.replacePickupQuestWriters([]contentbundle.PickupQuestWriter{{ItemVnum: rewardIdentityPotionVnum, QuestRef: "quest:first_steps", QuestFlag: "collected", QuestTo: 1}})
	if out := pickupGroundItem(t, run.flows[0], run.ground.VID); len(out) != 0 {
		t.Fatalf("failed quest save returned %d frames", len(out))
	}
	if len(loadRewardIdentityCharacter(t, run.accounts, run.logins[0]).Inventory) != 1 || len(ground.snapshots) != 1 || len(ground.snapshots[0].GroundItems) != 0 {
		t.Fatal("account and ground saves must precede the quest failure")
	}
	if _, exists, err := run.runtime.QuestStateFlag(hero.Name, "quest:first_steps", "collected"); err != nil || exists {
		t.Fatalf("unexpected quest flag exists=%v err=%v", exists, err)
	}
	if out := pickupGroundItem(t, run.flows[0], run.ground.VID); len(out) != 0 {
		t.Fatalf("replayed pickup returned %d frames", len(out))
	}
}

func TestPickupQuestWriterCreditsRecipientOnly(t *testing.T) {
	killer := peerVisibilityCharacter("ZuluPickupKiller", 0x01031f10, 0x02041f10, 1100, 2100, 0, 101, 201)
	mate := peerVisibilityCharacter("AlphaPickupMate", 0x01031f11, 0x02041f11, 1120, 2120, 1, 102, 202)
	run := startRewardIdentityKill(t, "pickup-recipient", 0x01051f10, rewardIdentityPotionVnum, 0, []loginticket.Character{killer, mate})
	run.runtime.questStateStore = queststate.NewMemoryStore()
	run.runtime.replacePickupQuestWriters([]contentbundle.PickupQuestWriter{{ItemVnum: rewardIdentityPotionVnum, QuestRef: "quest:first_steps", QuestFlag: "collected", QuestTo: 1}})
	if out := pickupGroundItem(t, run.flows[0], run.ground.VID); len(out) != 0 {
		t.Fatalf("unauthorized collector returned %d frames", len(out))
	}
	assertRewardIdentityPickupFrames(t, pickupGroundItem(t, run.flows[1], run.ground.VID), run.ground.VID, rewardIdentityPotionVnum, false)
	for _, tc := range []struct {
		name string
		want bool
	}{{killer.Name, false}, {mate.Name, true}} {
		_, exists, err := run.runtime.QuestStateFlag(tc.name, "quest:first_steps", "collected")
		if err != nil || exists != tc.want {
			t.Fatalf("%s exists=%v want=%v err=%v", tc.name, exists, tc.want, err)
		}
	}
}

type blockingPickupGroundStore struct {
	started chan struct{}
	release chan struct{}
}

func (s *blockingPickupGroundStore) Load() (worldruntime.DurableGroundItemSnapshot, error) {
	return worldruntime.DurableGroundItemSnapshot{}, nil
}
func (s *blockingPickupGroundStore) Save(worldruntime.DurableGroundItemSnapshot) error {
	close(s.started)
	<-s.release
	return nil
}

func TestPickupQuestWriterUsesOneSnapshotDuringImport(t *testing.T) {
	hero := peerVisibilityCharacter("PickupSnapshotHero", 0x01031d10, 0x02041d10, 1100, 2100, 0, 101, 201)
	run := startRewardIdentityKill(t, "pickup-snapshot", 0x01051d10, rewardIdentityPotionVnum, 0, []loginticket.Character{hero})
	store := &blockingPickupGroundStore{started: make(chan struct{}), release: make(chan struct{})}
	run.runtime.groundItemStore = store
	run.runtime.questStateStore = queststate.NewMemoryStore()
	run.runtime.replacePickupQuestWriters([]contentbundle.PickupQuestWriter{{ItemVnum: rewardIdentityPotionVnum, QuestRef: "quest:first_steps", QuestFlag: "original", QuestTo: 1}})
	done := make(chan struct{})
	go func() {
		defer close(done)
		pickupGroundItem(t, run.flows[0], run.ground.VID)
	}()
	<-store.started
	run.runtime.replacePickupQuestWriters([]contentbundle.PickupQuestWriter{{ItemVnum: rewardIdentityPotionVnum, QuestRef: "quest:first_steps", QuestFlag: "replacement", QuestTo: 1}})
	close(store.release)
	<-done
	_, original, err := run.runtime.QuestStateFlag(hero.Name, "quest:first_steps", "original")
	if err != nil || !original {
		t.Fatalf("original writer missing: exists=%v err=%v", original, err)
	}
	_, replacement, err := run.runtime.QuestStateFlag(hero.Name, "quest:first_steps", "replacement")
	if err != nil || replacement {
		t.Fatalf("replacement writer applied: exists=%v err=%v", replacement, err)
	}
}
