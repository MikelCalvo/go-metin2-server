package minimal

import (
	"math"
	"reflect"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/interactionstore"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	itemcatalog "github.com/MikelCalvo/go-metin2-server/internal/itemstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	interactproto "github.com/MikelCalvo/go-metin2-server/internal/proto/interact"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/queststate"
	"github.com/MikelCalvo/go-metin2-server/internal/staticstore"
)

// Characterization: a reward may reach the signed point-frame maximum, but a
// one-unit overflow rejects the complete turn-in, including other rewards.
func TestQuestFlagRewardCarrierBoundary(t *testing.T) {
	for _, point := range []string{"gold", "experience"} {
		for _, overflow := range []bool{false, true} {
			name := point + "/maximum"
			if overflow {
				name = point + "/overflow-by-one"
			}
			t.Run(name, func(t *testing.T) {
				peer := peerVisibilityCharacter("QuestHero", 0x01030130, 0x02040130, 1100, 2100, 0, 101, 201)
				peer.Gold = 40
				peer.Points[bootstrapExperiencePointType] = 40
				peer.Inventory = []inventory.ItemInstance{{ID: 83, Vnum: 27001, Count: 1, Slot: 0}}
				start := int32(math.MaxInt32 - 50)
				if overflow {
					start++
				}
				if point == "gold" {
					peer.Gold = uint64(start)
				} else {
					peer.Points[bootstrapExperiencePointType] = start
				}
				const login = "qf-carrier-boundary"
				tickets := loginticket.NewFileStore(t.TempDir())
				issuePeerTicket(t, tickets, login, 0x2c2c2c2c, peer)
				accounts := accountstore.NewFileStore(t.TempDir())
				if err := accounts.Save(accountstore.Account{Login: login, Empire: peer.Empire, Characters: []loginticket.Character{peer}}); err != nil {
					t.Fatal(err)
				}
				interactions := interactionstore.NewMemoryStore()
				if err := interactions.Save(interactionstore.Snapshot{Definitions: []interactionstore.Definition{{
					Kind: interactionstore.KindQuestFlag, Ref: "quest:first_steps_kill_turnin", Text: "Quest updated.",
					QuestRef: "quest:first_steps", QuestFlag: "killed_qa_mob", QuestFrom: 1, QuestTo: 0,
					RewardGold: 50, RewardExperience: 50,
					ConsumeItems: []interactionstore.RewardItemEntry{{ItemVnum: 27001, Count: 1}},
					RewardItems:  []interactionstore.RewardItemEntry{{ItemVnum: 11200, Count: 1}},
				}}}); err != nil {
					t.Fatal(err)
				}
				items := itemcatalog.NewMemoryStore()
				if err := items.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{
					{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200, ShopBuyPrice: 5},
					{Vnum: 11200, Name: "Wooden Sword", MaxCount: 1, ShopBuyPrice: 50},
				}}); err != nil {
					t.Fatal(err)
				}
				quests := queststate.NewMemoryStore()
				initialQuest := queststate.Snapshot{Flags: []queststate.Flag{{Character: peer.Name, QuestRef: "quest:first_steps", Name: "killed_qa_mob", Value: 1}}}
				if err := quests.Save(initialQuest); err != nil {
					t.Fatal(err)
				}
				runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemAndQuestStore(
					config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, tickets, accounts,
					staticstore.NewMemoryStore(), interactions, items, quests, nil)
				if err != nil {
					t.Fatal(err)
				}
				actor, ok := runtime.RegisterStaticActorWithInteraction("QuestHunter", bootstrapMapIndex, 1200, 2200, 20300, interactionstore.KindQuestFlag, "quest:first_steps_kill_turnin")
				if !ok {
					t.Fatal("register actor")
				}
				flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x2c2c2c2c)
				defer closeSessionFlow(t, flow)
				beforeAccount, err := accounts.Load(login)
				if err != nil {
					t.Fatal(err)
				}
				beforeInventory, ok := runtime.InventorySnapshot(peer.Name)
				if !ok {
					t.Fatal("missing live inventory")
				}

				out, err := flow.HandleClientFrame(decodeSingleFrame(t, interactproto.EncodeRequest(interactproto.RequestPacket{TargetVID: uint32(actor.EntityID)})))
				if err != nil {
					t.Fatal(err)
				}
				wantFrames := 5
				wantMessage := "Quest updated."
				if overflow {
					wantFrames = 1
					wantMessage = questFlagRewardGoldOverflowInfoMessage
					if point == "experience" {
						wantMessage = questFlagRewardExperienceOverflowInfoMessage
					}
				}
				if len(out) != wantFrames {
					t.Fatalf("got %d frames, want %d", len(out), wantFrames)
				}
				chat, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
				if err != nil || chat.Type != chatproto.ChatTypeInfo || chat.VID != 0 || chat.Empire != 0 || chat.Message != wantMessage {
					t.Fatalf("chat = %+v, err=%v, want %q", chat, err, wantMessage)
				}
				wantGold, wantExperience := peer.Gold, peer.Points[bootstrapExperiencePointType]
				if !overflow {
					wantGold += 50
					wantExperience += 50
					for i, want := range []worldproto.PlayerPointChangePacket{
						{VID: peer.VID, Type: bootstrapGoldPointType, Amount: 50, Value: int32(wantGold)},
						{VID: peer.VID, Type: bootstrapExperiencePointType, Amount: 50, Value: wantExperience},
					} {
						got, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[i+1]))
						if err != nil || got != want {
							t.Fatalf("point frame %d = %+v, err=%v, want %+v", i, got, err, want)
						}
					}
					del, err := itemproto.DecodeDel(decodeSingleFrame(t, out[3]))
					if err != nil || del.Position != itemproto.InventoryPosition(0) {
						t.Fatalf("consume frame=%+v err=%v", del, err)
					}
					set, err := itemproto.DecodeSet(decodeSingleFrame(t, out[4]))
					if err != nil || set.Position != itemproto.InventoryPosition(0) || set.Vnum != 11200 || set.Count != 1 {
						t.Fatalf("reward frame=%+v err=%v", set, err)
					}
				}
				currency, ok := runtime.CurrencySnapshot(peer.Name)
				if !ok || currency.Gold != wantGold {
					t.Fatalf("live currency=%+v ok=%v want=%d", currency, ok, wantGold)
				}
				points, ok := runtime.PointsSnapshot(peer.Name)
				if !ok || points.Points[bootstrapExperiencePointType] != wantExperience {
					t.Fatalf("live points=%+v ok=%v want=%d", points, ok, wantExperience)
				}
				liveInventory, ok := runtime.InventorySnapshot(peer.Name)
				if !ok {
					t.Fatal("missing live inventory")
				}
				account, err := accounts.Load(login)
				if err != nil {
					t.Fatal(err)
				}
				character := account.Characters[0]
				if character.Gold != wantGold || character.Points[bootstrapExperiencePointType] != wantExperience {
					t.Fatalf("persisted character points=%+v", character)
				}
				if overflow {
					if !reflect.DeepEqual(liveInventory, beforeInventory) || !reflect.DeepEqual(account, beforeAccount) {
						t.Fatalf("overflow mutated live inventory or account: inventory=%+v account=%+v", liveInventory, account)
					}
				} else if len(liveInventory.Inventory) != 1 || liveInventory.Inventory[0].Vnum != 11200 || liveInventory.Inventory[0].Count != 1 || len(character.Inventory) != 1 || character.Inventory[0].ID != liveInventory.Inventory[0].ID || character.Inventory[0].Vnum != 11200 || character.Inventory[0].Count != 1 || character.Inventory[0].Slot != inventory.SlotIndex(liveInventory.Inventory[0].Slot) {
					t.Fatalf("live/persisted reward inventory differ: live=%+v stored=%+v", liveInventory.Inventory, character.Inventory)
				}
				flag, exists, err := runtime.QuestStateFlag(peer.Name, "quest:first_steps", "killed_qa_mob")
				if err != nil || exists != overflow || (overflow && flag.Value != 1) {
					t.Fatalf("quest flag=%+v exists=%v err=%v", flag, exists, err)
				}
				storedQuest, err := quests.Load()
				wantQuest := queststate.Snapshot{Flags: []queststate.Flag{}}
				if overflow {
					wantQuest = initialQuest
				}
				if err != nil || !reflect.DeepEqual(storedQuest, wantQuest) {
					t.Fatalf("quest store=%+v err=%v want=%+v", storedQuest, err, wantQuest)
				}
				if queued := flushServerFrames(t, flow); len(queued) != 0 {
					t.Fatalf("unexpected queued frames: %d", len(queued))
				}
			})
		}
	}
}

func TestGameSessionFlowStaticActorQuestFlagRewardGoldRejectsOverflowWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	peer := peerVisibilityCharacter("QuestHero", 0x0103012e, 0x0204012e, 1100, 2100, 0, 101, 201)
	peer.Gold = uint64(math.MaxInt32)
	peer.Points[bootstrapExperiencePointType] = 40
	peer.Inventory = []inventory.ItemInstance{{ID: 81, Vnum: 27001, Count: 1, Slot: 0}}
	issuePeerTicket(t, ticketStore, "qf-reward-gold-overflow", 0x2a2a2a2a, peer)
	accounts := accountstore.NewFileStore(t.TempDir())
	if err := accounts.Save(accountstore.Account{Login: "qf-reward-gold-overflow", Empire: peer.Empire, Characters: []loginticket.Character{peer}}); err != nil {
		t.Fatalf("seed quest-flag reward-gold overflow account: %v", err)
	}
	interactionStore := interactionstore.NewMemoryStore()
	if err := interactionStore.Save(interactionstore.Snapshot{Definitions: []interactionstore.Definition{{
		Kind:              interactionstore.KindQuestFlag,
		Ref:               "quest:first_steps_kill_turnin",
		Text:              "Quest updated: first_steps.killed_qa_mob = 0.",
		QuestRef:          "quest:first_steps",
		QuestFlag:         "killed_qa_mob",
		QuestFrom:         1,
		QuestTo:           0,
		RewardGold:        1,
		RewardExperience:  50,
		RewardItems:       []interactionstore.RewardItemEntry{{ItemVnum: 11200, Count: 1}},
		ConsumeItems:      []interactionstore.RewardItemEntry{{ItemVnum: 27001, Count: 1}},
		ConsumeGold:       0,
		ConsumeExperience: 0,
	}}}); err != nil {
		t.Fatalf("seed quest-flag interaction definitions: %v", err)
	}
	itemStore := itemcatalog.NewMemoryStore()
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{
		{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200, ShopBuyPrice: 5},
		{Vnum: 11200, Name: "Wooden Sword", Stackable: false, MaxCount: 1, ShopBuyPrice: 50},
	}}); err != nil {
		t.Fatalf("seed quest-flag reward-gold overflow templates: %v", err)
	}
	questStore := queststate.NewMemoryStore()
	if err := questStore.Save(queststate.Snapshot{Flags: []queststate.Flag{{
		Character: "QuestHero",
		QuestRef:  "quest:first_steps",
		Name:      "killed_qa_mob",
		Value:     1,
	}}}); err != nil {
		t.Fatalf("seed quest-state for reward-gold overflow turn-in: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemAndQuestStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		ticketStore,
		accounts,
		staticstore.NewMemoryStore(),
		interactionStore,
		itemStore,
		questStore,
		nil,
	)
	if err != nil {
		t.Fatalf("unexpected quest-flag reward-gold overflow runtime error: %v", err)
	}
	actor, ok := runtime.RegisterStaticActorWithInteraction("QuestHunter", bootstrapMapIndex, 1200, 2200, 20300, interactionstore.KindQuestFlag, "quest:first_steps_kill_turnin")
	if !ok {
		t.Fatal("expected quest-flag reward-gold overflow static actor registration to succeed")
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "qf-reward-gold-overflow", 0x2a2a2a2a)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, interactproto.EncodeRequest(interactproto.RequestPacket{TargetVID: uint32(actor.EntityID)})))
	if err != nil {
		t.Fatalf("unexpected quest-flag reward-gold overflow interaction error: %v", err)
	}
	if len(out) != 1 {
		t.Fatalf("expected one self-only overflow frame for reward gold, got %d", len(out))
	}
	delivery, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
	if err != nil || delivery.Message != questFlagRewardGoldOverflowInfoMessage {
		t.Fatalf("unexpected quest-flag reward-gold overflow chat: %+v err=%v", delivery, err)
	}
	currencySnapshot, ok := runtime.CurrencySnapshot(peer.Name)
	if !ok || currencySnapshot.Gold != uint64(math.MaxInt32) {
		t.Fatalf("expected gold unchanged after reward-gold overflow, got ok=%v snapshot=%+v", ok, currencySnapshot)
	}
	pointsSnapshot, ok := runtime.PointsSnapshot(peer.Name)
	if !ok || pointsSnapshot.Points[bootstrapExperiencePointType] != 40 {
		t.Fatalf("expected experience unchanged after reward-gold overflow, got ok=%v snapshot=%+v", ok, pointsSnapshot)
	}
	inventorySnapshot, ok := runtime.InventorySnapshot(peer.Name)
	if !ok || len(inventorySnapshot.Inventory) != 1 || inventorySnapshot.Inventory[0].Vnum != 27001 {
		t.Fatalf("expected inventory unchanged after reward-gold overflow, got ok=%v snapshot=%+v", ok, inventorySnapshot)
	}
	loaded, err := questStore.Load()
	if err != nil {
		t.Fatalf("load quest-state after reward-gold overflow: %v", err)
	}
	wantFlags := queststate.Snapshot{Flags: []queststate.Flag{{
		Character: "QuestHero",
		QuestRef:  "quest:first_steps",
		Name:      "killed_qa_mob",
		Value:     1,
	}}}
	if !reflect.DeepEqual(loaded, wantFlags) {
		t.Fatalf("unexpected quest-state after reward-gold overflow:\n got: %#v\nwant: %#v", loaded, wantFlags)
	}
}

func TestGameSessionFlowStaticActorQuestFlagRewardExperienceRejectsOverflowWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	peer := peerVisibilityCharacter("QuestHero", 0x0103012f, 0x0204012f, 1100, 2100, 0, 101, 201)
	peer.Gold = 40
	peer.Points[bootstrapExperiencePointType] = math.MaxInt32
	peer.Inventory = []inventory.ItemInstance{{ID: 82, Vnum: 27001, Count: 1, Slot: 0}}
	issuePeerTicket(t, ticketStore, "qf-reward-exp-overflow", 0x2b2b2b2b, peer)
	accounts := accountstore.NewFileStore(t.TempDir())
	if err := accounts.Save(accountstore.Account{Login: "qf-reward-exp-overflow", Empire: peer.Empire, Characters: []loginticket.Character{peer}}); err != nil {
		t.Fatalf("seed quest-flag reward-experience overflow account: %v", err)
	}
	interactionStore := interactionstore.NewMemoryStore()
	if err := interactionStore.Save(interactionstore.Snapshot{Definitions: []interactionstore.Definition{{
		Kind:              interactionstore.KindQuestFlag,
		Ref:               "quest:first_steps_kill_turnin",
		Text:              "Quest updated: first_steps.killed_qa_mob = 0.",
		QuestRef:          "quest:first_steps",
		QuestFlag:         "killed_qa_mob",
		QuestFrom:         1,
		QuestTo:           0,
		RewardGold:        100,
		RewardExperience:  1,
		RewardItems:       []interactionstore.RewardItemEntry{{ItemVnum: 11200, Count: 1}},
		ConsumeItems:      []interactionstore.RewardItemEntry{{ItemVnum: 27001, Count: 1}},
		ConsumeGold:       0,
		ConsumeExperience: 0,
	}}}); err != nil {
		t.Fatalf("seed quest-flag interaction definitions: %v", err)
	}
	itemStore := itemcatalog.NewMemoryStore()
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{
		{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200, ShopBuyPrice: 5},
		{Vnum: 11200, Name: "Wooden Sword", Stackable: false, MaxCount: 1, ShopBuyPrice: 50},
	}}); err != nil {
		t.Fatalf("seed quest-flag reward-experience overflow templates: %v", err)
	}
	questStore := queststate.NewMemoryStore()
	if err := questStore.Save(queststate.Snapshot{Flags: []queststate.Flag{{
		Character: "QuestHero",
		QuestRef:  "quest:first_steps",
		Name:      "killed_qa_mob",
		Value:     1,
	}}}); err != nil {
		t.Fatalf("seed quest-state for reward-experience overflow turn-in: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemAndQuestStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		ticketStore,
		accounts,
		staticstore.NewMemoryStore(),
		interactionStore,
		itemStore,
		questStore,
		nil,
	)
	if err != nil {
		t.Fatalf("unexpected quest-flag reward-experience overflow runtime error: %v", err)
	}
	actor, ok := runtime.RegisterStaticActorWithInteraction("QuestHunter", bootstrapMapIndex, 1200, 2200, 20300, interactionstore.KindQuestFlag, "quest:first_steps_kill_turnin")
	if !ok {
		t.Fatal("expected quest-flag reward-experience overflow static actor registration to succeed")
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "qf-reward-exp-overflow", 0x2b2b2b2b)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, interactproto.EncodeRequest(interactproto.RequestPacket{TargetVID: uint32(actor.EntityID)})))
	if err != nil {
		t.Fatalf("unexpected quest-flag reward-experience overflow interaction error: %v", err)
	}
	if len(out) != 1 {
		t.Fatalf("expected one self-only overflow frame for reward experience, got %d", len(out))
	}
	delivery, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
	if err != nil || delivery.Message != questFlagRewardExperienceOverflowInfoMessage {
		t.Fatalf("unexpected quest-flag reward-experience overflow chat: %+v err=%v", delivery, err)
	}
	currencySnapshot, ok := runtime.CurrencySnapshot(peer.Name)
	if !ok || currencySnapshot.Gold != 40 {
		t.Fatalf("expected gold unchanged after reward-experience overflow, got ok=%v snapshot=%+v", ok, currencySnapshot)
	}
	pointsSnapshot, ok := runtime.PointsSnapshot(peer.Name)
	if !ok || pointsSnapshot.Points[bootstrapExperiencePointType] != math.MaxInt32 {
		t.Fatalf("expected experience unchanged after reward-experience overflow, got ok=%v snapshot=%+v", ok, pointsSnapshot)
	}
	inventorySnapshot, ok := runtime.InventorySnapshot(peer.Name)
	if !ok || len(inventorySnapshot.Inventory) != 1 || inventorySnapshot.Inventory[0].Vnum != 27001 {
		t.Fatalf("expected inventory unchanged after reward-experience overflow, got ok=%v snapshot=%+v", ok, inventorySnapshot)
	}
	loaded, err := questStore.Load()
	if err != nil {
		t.Fatalf("load quest-state after reward-experience overflow: %v", err)
	}
	wantFlags := queststate.Snapshot{Flags: []queststate.Flag{{
		Character: "QuestHero",
		QuestRef:  "quest:first_steps",
		Name:      "killed_qa_mob",
		Value:     1,
	}}}
	if !reflect.DeepEqual(loaded, wantFlags) {
		t.Fatalf("unexpected quest-state after reward-experience overflow:\n got: %#v\nwant: %#v", loaded, wantFlags)
	}
}
