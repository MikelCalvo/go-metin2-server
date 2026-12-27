package minimal

import (
	"reflect"
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/interactionstore"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	itemcatalog "github.com/MikelCalvo/go-metin2-server/internal/itemstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	"github.com/MikelCalvo/go-metin2-server/internal/player"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	interactproto "github.com/MikelCalvo/go-metin2-server/internal/proto/interact"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	shopproto "github.com/MikelCalvo/go-metin2-server/internal/proto/shop"
)

func TestDroppedItemPickupVariants(t *testing.T) {
	for _, tc := range []struct {
		name         string
		carried      []inventory.ItemInstance
		worn         []inventory.ItemInstance
		merged, full bool
	}{
		{name: "compatible merge", carried: []inventory.ItemInstance{{ID: 1, Vnum: 27001, Count: 4, Slot: 3}}, merged: true},
		{name: "no collision", carried: []inventory.ItemInstance{{ID: 2, Vnum: 27002, Count: 1, Slot: 3}}},
		{name: "worn collision", worn: []inventory.ItemInstance{{ID: 1, Vnum: 11581, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotBody}}},
		{name: "full", carried: fullBootstrapInventoryExcept(27002, 1, 1), full: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tickets := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("VariantOwner", 0x01030ac1, 0x02040ac1, 1100, 2100, 0, 101, 201)
			owner.Inventory = []inventory.ItemInstance{{ID: 1, Vnum: 27001, Count: 1, Slot: 6}}
			collector := peerVisibilityCharacter("VariantCollector", 0x01030ac2, 0x02040ac2, 1120, 2120, 0, 101, 201)
			collector.Inventory = tc.carried
			if tc.full {
				collector.Inventory[0].ID = 1
			}
			collector.Equipment = tc.worn
			issuePeerTicket(t, tickets, "variant-owner", 0xc1c1c1c1, owner)
			issuePeerTicket(t, tickets, "variant-collector", 0xc2c2c2c2, collector)
			for _, a := range []accountstore.Account{{Login: "variant-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}, {Login: "variant-collector", Empire: collector.Empire, Characters: cloneCharacters([]loginticket.Character{collector})}} {
				if err := accounts.Save(a); err != nil {
					t.Fatal(err)
				}
			}
			templates := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 27001, Name: "Red", Stackable: true, MaxCount: 200}, {Vnum: 27002, Name: "Blue", Stackable: true, MaxCount: 200}, {Vnum: 11581, Name: "Armor", MaxCount: 1, EquipSlot: inventory.EquipmentSlotBody.String()}})
			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, tickets, accounts, nil, nil, templates, nil)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Unix(1700002550, 0)
			runtime.now = func() time.Time { return now }
			runtime.sharedWorld.now = func() time.Time { return now }
			of, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "variant-owner", 0xc1c1c1c1)
			defer closeSessionFlow(t, of)
			cf, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "variant-collector", 0xc2c2c2c2)
			defer closeSessionFlow(t, cf)
			flushServerFrames(t, of)
			ground := dropAndDecodeGroundAdd(t, of, itemproto.InventoryPosition(6))
			flushServerFrames(t, cf)
			now = now.Add(bootstrapGroundItemOwnershipDuration)
			flushServerFrames(t, cf)
			flushServerFrames(t, of)
			pending := runtime.sharedWorld.groundItemsByVID[ground.VID]
			before := loadRewardIdentityCharacter(t, accounts, "variant-collector")
			beforeLive, liveOK := runtime.InventorySnapshot(collector.Name)
			if !liveOK {
				t.Fatal("collector live inventory missing")
			}
			out := pickupGroundItem(t, cf, ground.VID)
			after := loadRewardIdentityCharacter(t, accounts, "variant-collector")
			if tc.full {
				if len(out) != 1 {
					t.Fatalf("full pickup frames=%d", len(out))
				}
				notice, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
				if err != nil || notice.Message != itemPickupInventoryFullInfoMessage {
					t.Fatalf("notice=%+v err=%v", notice, err)
				}
				if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(pending, runtime.sharedWorld.groundItemsByVID[ground.VID]) {
					t.Fatal("full pickup mutated account or ground")
				}
				live, ok := runtime.InventorySnapshot(collector.Name)
				if !ok || !reflect.DeepEqual(live, beforeLive) {
					t.Fatalf("full live mutation: %+v", live)
				}
				return
			}
			assertRewardIdentityPickupFrames(t, out, ground.VID, 27001, tc.merged)
			if runtime.sharedWorld.GroundItemExists(ground.VID) {
				t.Fatal("handle remains")
			}
			assertRewardIdentityUniqueItemIDs(t, after)
			if !reflect.DeepEqual(after.Equipment, before.Equipment) {
				t.Fatal("worn item changed")
			}
			var found bool
			for _, item := range after.Inventory {
				if item.Vnum == 27001 {
					found = true
					if tc.merged && (item.ID != 1 || item.Count != 5) {
						t.Fatalf("merge: %+v", item)
					}
					if tc.name == "no collision" && item.ID != 1 {
						t.Fatalf("identity not preserved: %+v", item)
					}
					if tc.name == "worn collision" && (item.ID == 0 || item.ID == 1) {
						t.Fatalf("worn collision: %+v", item)
					}
				}
			}
			if !found {
				t.Fatal("picked item absent")
			}
			if replay := pickupGroundItem(t, cf, ground.VID); len(replay) != 0 {
				t.Fatalf("replay frames=%d", len(replay))
			}
		})
	}
}

func TestDroppedItemPickupIdentityAllocatorAtMaximum(t *testing.T) {
	c := peerVisibilityCharacter("Maximum", 0x01030ab4, 0x02040ab4, 1100, 2100, 0, 101, 201)
	c.Inventory = []inventory.ItemInstance{{ID: ^uint64(0), Vnum: 27002, Count: 1, Slot: 0}, {ID: 1, Vnum: 27002, Count: 1, Slot: 1}}
	r := player.NewRuntime(c, player.SessionLink{})
	item := inventory.ItemInstance{ID: ^uint64(0), Vnum: 27001, Count: 1, Slot: 6}
	got := pickupItemForReceiver(r, 123, item)
	if got.ID != 2 {
		t.Fatalf("expected free identity 2, got %d", got.ID)
	}
	if _, ok := r.PickupGroundItem(got, 6, 200); !ok {
		t.Fatal("free identity rejected")
	}
}

func TestDroppedItemPickupPrimitiveStillRejectsDuplicate(t *testing.T) {
	c := peerVisibilityCharacter("Primitive", 0x01030ab3, 0x02040ab3, 1100, 2100, 0, 101, 201)
	c.Inventory = []inventory.ItemInstance{{ID: 1, Vnum: 27002, Count: 1, Slot: 0}}
	r := player.NewRuntime(c, player.SessionLink{})
	before := r.LiveCharacter()
	if _, ok := r.PickupGroundItem(inventory.ItemInstance{ID: 1, Vnum: 27001, Count: 1, Slot: 6}, 6, 200); ok {
		t.Fatal("duplicate accepted")
	}
	if !reflect.DeepEqual(before, r.LiveCharacter()) {
		t.Fatal("duplicate mutated character")
	}
}

func TestDroppedItemPickupAfterMerchantReusesIdentity(t *testing.T) {
	tickets := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("DroppedIdentity", 0x01030ab1, 0x02040ab1, 1100, 2100, 0, 101, 201)
	owner.Gold = 125
	owner.Inventory = []inventory.ItemInstance{{ID: 1, Vnum: 27001, Count: 1, Slot: 0}}
	issuePeerTicket(t, tickets, "dropped-identity", 0x707070b1, owner)
	if err := accounts.Save(accountstore.Account{Login: "dropped-identity", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatal(err)
	}
	templates := newItemTemplateStore(t, []itemcatalog.Template{
		{Vnum: 27001, Name: "Red potion", Stackable: true, MaxCount: 200, ShopBuyPrice: 5},
		{Vnum: 27002, Name: "Blue potion", Stackable: true, MaxCount: 200, ShopBuyPrice: 5},
	})
	definition := interactionstore.Definition{Kind: interactionstore.KindShopPreview, Ref: "npc:identity_merchant", Title: "Identity Merchant", Catalog: []interactionstore.MerchantCatalogEntry{{Slot: 0, ItemVnum: 27002, Price: 50, Count: 1}}}
	interactions := newInteractionDefinitionStore(t, []interactionstore.Definition{definition})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, tickets, accounts, nil, interactions, templates, nil)
	if err != nil {
		t.Fatal(err)
	}
	merchant, ok := runtime.RegisterStaticActorWithInteraction("IdentityMerchant", bootstrapMapIndex, 1200, 2200, 20300, interactionstore.KindShopPreview, definition.Ref)
	if !ok {
		t.Fatal("register merchant")
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "dropped-identity", 0x707070b1)
	defer closeSessionFlow(t, flow)
	ground := dropAndDecodeGroundAdd(t, flow, itemproto.InventoryPosition(0))
	pending, ok := runtime.sharedWorld.groundItemsByVID[ground.VID]
	if !ok || pending.Item.ID != 1 {
		t.Fatalf("pending: %+v ok=%v", pending, ok)
	}
	out, err := flow.HandleClientFrame(decodeSingleFrame(t, interactproto.EncodeRequest(interactproto.RequestPacket{TargetVID: uint32(merchant.EntityID)})))
	if err != nil || len(out) != 1 {
		t.Fatalf("merchant open frames=%d err=%v", len(out), err)
	}
	out, err = flow.HandleClientFrame(decodeSingleFrame(t, shopproto.EncodeClientBuy(shopproto.ClientBuyPacket{CatalogSlot: 0})))
	if err != nil || len(out) != 1 {
		t.Fatalf("buy frames=%d err=%v", len(out), err)
	}
	if set, err := itemproto.DecodeSet(decodeSingleFrame(t, out[0])); err != nil || set.Vnum != 27002 {
		t.Fatalf("buy set=%+v err=%v", set, err)
	}
	bought := loadRewardIdentityCharacter(t, accounts, "dropped-identity")
	if len(bought.Inventory) != 1 || bought.Inventory[0].ID != 1 || bought.Inventory[0].Vnum != 27002 || bought.Gold != 75 {
		t.Fatalf("purchase did not reuse ID 1: %+v", bought)
	}
	out = pickupGroundItem(t, flow, ground.VID)
	assertRewardIdentityPickupFrames(t, out, ground.VID, 27001, false)
	if runtime.sharedWorld.GroundItemExists(ground.VID) {
		t.Fatal("ground handle remains")
	}
	after := loadRewardIdentityCharacter(t, accounts, "dropped-identity")
	if len(after.Inventory) != 2 || after.Gold != 75 {
		t.Fatalf("reloaded: %+v", after)
	}
	assertRewardIdentityUniqueItemIDs(t, after)
	for _, item := range after.Inventory {
		switch item.Vnum {
		case 27001:
			if item.ID == 0 || item.ID == 1 || item.Count != 1 {
				t.Fatalf("dropped item: %+v", item)
			}
		case 27002:
			if item != bought.Inventory[0] {
				t.Fatalf("purchased item changed: %+v", item)
			}
		default:
			t.Fatalf("unexpected item: %+v", item)
		}
	}
	if replay := pickupGroundItem(t, flow, ground.VID); len(replay) != 0 {
		t.Fatalf("replay emitted %d frames", len(replay))
	}
}
