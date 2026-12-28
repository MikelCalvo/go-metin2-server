package minimal

import (
	"math"
	"path/filepath"
	"reflect"
	"strings"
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

func TestQuestFlagMaterialOverflowPrecedence(t *testing.T) {
	for _, point := range []string{"gold", "experience"} {
		for _, scenario := range []string{"missing-overflow", "sufficient-overflow", "sufficient-maximum"} {
			t.Run(point+"/"+scenario, func(t *testing.T) {
				peer := peerVisibilityCharacter("QuestHero", 0x01030130, 0x02040130, 1100, 2100, 0, 101, 201)
				peer.Gold = 40
				peer.Points[bootstrapExperiencePointType] = 40
				start := int32(math.MaxInt32 - 1)
				if scenario != "sufficient-maximum" {
					start++
				}
				if point == "gold" {
					peer.Gold = uint64(start)
				} else {
					peer.Points[bootstrapExperiencePointType] = start
				}
				if scenario != "missing-overflow" {
					peer.Inventory = []inventory.ItemInstance{{ID: 83, Vnum: 27001, Count: 1, Slot: 0}}
				}
				const login = "qf-precedence"
				tickets := loginticket.NewFileStore(t.TempDir())
				issuePeerTicket(t, tickets, login, 0x2c2c2c2c, peer)
				accounts := accountstore.NewFileStore(t.TempDir())
				if err := accounts.Save(accountstore.Account{Login: login, Empire: peer.Empire, Characters: []loginticket.Character{peer}}); err != nil {
					t.Fatal(err)
				}
				quests := queststate.NewFileStore(filepath.Join(t.TempDir(), "quest.json"))
				initialQuest := queststate.Snapshot{Flags: []queststate.Flag{{Character: peer.Name, QuestRef: "quest:first_steps", Name: "killed_qa_mob", Value: 1}}}
				if err := quests.Save(initialQuest); err != nil {
					t.Fatal(err)
				}
				def := interactionstore.Definition{Kind: interactionstore.KindQuestFlag, Ref: "quest:first_steps_kill_turnin", Text: "Quest updated.", QuestRef: "quest:first_steps", QuestFlag: "killed_qa_mob", QuestFrom: 1, QuestTo: 0, ConsumeItems: []interactionstore.RewardItemEntry{{ItemVnum: 27001, Count: 1}}}
				if point == "gold" {
					def.RewardGold = 1
				} else {
					def.RewardExperience = 1
				}
				interactions := interactionstore.NewMemoryStore()
				if err := interactions.Save(interactionstore.Snapshot{Definitions: []interactionstore.Definition{def}}); err != nil {
					t.Fatal(err)
				}
				items := itemcatalog.NewMemoryStore()
				if err := items.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200, ShopBuyPrice: 5}}}); err != nil {
					t.Fatal(err)
				}
				runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemAndQuestStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, tickets, accounts, staticstore.NewMemoryStore(), interactions, items, quests, nil)
				if err != nil {
					t.Fatal(err)
				}
				actor, ok := runtime.RegisterStaticActorWithInteraction("QuestHunter", bootstrapMapIndex, 1200, 2200, 20300, interactionstore.KindQuestFlag, def.Ref)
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
					t.Fatal("inventory")
				}
				beforeGold, ok := runtime.CurrencySnapshot(peer.Name)
				if !ok {
					t.Fatal("currency")
				}
				beforePoints, ok := runtime.PointsSnapshot(peer.Name)
				if !ok {
					t.Fatal("points")
				}
				beforeQuest, beforeQuestOK, err := runtime.QuestState(peer.Name)
				if err != nil || !beforeQuestOK {
					t.Fatalf("quest %v", err)
				}
				unchanged := func(stage string) {
					t.Helper()
					account, err := accounts.Load(login)
					if err != nil {
						t.Fatal(err)
					}
					inv, ok := runtime.InventorySnapshot(peer.Name)
					if !ok {
						t.Fatal("inventory")
					}
					gold, ok := runtime.CurrencySnapshot(peer.Name)
					if !ok {
						t.Fatal("currency")
					}
					points, ok := runtime.PointsSnapshot(peer.Name)
					if !ok {
						t.Fatal("points")
					}
					q, qok, err := runtime.QuestState(peer.Name)
					if err != nil {
						t.Fatal(err)
					}
					stored, err := quests.Load()
					if err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(account, beforeAccount) || !reflect.DeepEqual(inv, beforeInventory) || !reflect.DeepEqual(gold, beforeGold) || !reflect.DeepEqual(points, beforePoints) || qok != beforeQuestOK || !reflect.DeepEqual(q, beforeQuest) || !reflect.DeepEqual(stored, initialQuest) {
						t.Fatalf("%s mutated state: account=%+v inventory=%+v gold=%+v points=%+v quest=%+v stored=%+v", stage, account, inv, gold, points, q, stored)
					}
				}
				want := "Quest updated."
				if scenario == "missing-overflow" {
					want = "You do not have the required items."
				} else if scenario == "sufficient-overflow" {
					if point == "gold" {
						want = "You cannot carry any more gold."
					} else {
						want = "You cannot gain any more experience."
					}
				}
				previews := runtime.InteractionVisibility()
				if len(previews) != 1 || len(previews[0].VisibleInteractableStaticActors) != 1 {
					t.Fatalf("preview: %+v", previews)
				}
				entry := previews[0].VisibleInteractableStaticActors[0]
				if entry.ResolutionFailure != "" || (scenario == "sufficient-maximum" && !strings.HasPrefix(entry.Preview, want)) || (scenario != "sufficient-maximum" && entry.Preview != want) {
					t.Errorf("preview = %+v want %q", entry, want)
				}
				unchanged("preview")
				out, err := flow.HandleClientFrame(decodeSingleFrame(t, interactproto.EncodeRequest(interactproto.RequestPacket{TargetVID: uint32(actor.EntityID)})))
				if err != nil {
					t.Fatal(err)
				}
				wantFrames := 1
				if scenario == "sufficient-maximum" {
					wantFrames = 3
				}
				if len(out) != wantFrames {
					t.Fatalf("frames=%d want=%d", len(out), wantFrames)
				}
				chat, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
				if err != nil || chat.Type != chatproto.ChatTypeInfo || chat.VID != 0 || chat.Empire != 0 || chat.Message != want {
					t.Errorf("chat=%+v err=%v want=%q", chat, err, want)
				}
				if scenario != "sufficient-maximum" {
					unchanged("interact")
					return
				}
				typ := bootstrapGoldPointType
				if point == "experience" {
					typ = bootstrapExperiencePointType
				}
				change, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[1]))
				if err != nil || change.VID != peer.VID || change.Type != typ || change.Amount != 1 || change.Value != math.MaxInt32 {
					t.Fatalf("point=%+v err=%v", change, err)
				}
				del, err := itemproto.DecodeDel(decodeSingleFrame(t, out[2]))
				if err != nil || del.Position != itemproto.InventoryPosition(0) {
					t.Fatalf("del=%+v err=%v", del, err)
				}
				gold, _ := runtime.CurrencySnapshot(peer.Name)
				points, _ := runtime.PointsSnapshot(peer.Name)
				inv, _ := runtime.InventorySnapshot(peer.Name)
				account, err := accounts.Load(login)
				if err != nil {
					t.Fatal(err)
				}
				stored, err := quests.Load()
				if err != nil {
					t.Fatal(err)
				}
				_, exists, err := runtime.QuestStateFlag(peer.Name, "quest:first_steps", "killed_qa_mob")
				if err != nil || exists || len(stored.Flags) != 0 || len(inv.Inventory) != 0 || len(account.Characters[0].Inventory) != 0 || gold.Gold != account.Characters[0].Gold || points.Points[bootstrapExperiencePointType] != account.Characters[0].Points[bootstrapExperiencePointType] || (point == "gold" && gold.Gold != math.MaxInt32) || (point == "experience" && points.Points[bootstrapExperiencePointType] != math.MaxInt32) {
					t.Fatalf("success state: gold=%+v points=%+v inv=%+v account=%+v quest=%+v exists=%v err=%v", gold, points, inv, account, stored, exists, err)
				}
			})
		}
	}
}
