package minimal

import (
	"reflect"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	shopproto "github.com/MikelCalvo/go-metin2-server/internal/proto/shop"
)

func TestMerchantGrantIDOverflowRollback(t *testing.T) {
	for _, noSpace := range []bool{false, true} {
		t.Run(map[bool]string{false: "save_failure", true: "no_space"}[noSpace], func(t *testing.T) {
			items := []inventory.ItemInstance{{ID: ^uint64(0), Vnum: 27001, Count: 199, Slot: 5}}
			if noSpace {
				items = merchantBuyerFullInventory()
				items[5] = inventory.ItemInstance{ID: ^uint64(0), Vnum: 27001, Count: 199, Slot: 5}
			}
			buyer := merchantBuyerCharacter("OverflowRollback", 0x01030972, 0x02040972, 500, items)
			accounts := &selectiveFailingAccountStore{}
			runtime, _, flow, actorID, login := setupMerchantBuySessionWithStoresAndCatalogDefinition(t, "overflow-rollback", 0x70707172, buyer, loginticket.NewFileStore(t.TempDir()), accounts, defaultMerchantCatalogDefinition())
			defer closeSessionFlow(t, flow)
			interactWithMerchantForBuy(t, flow, actorID)
			if !noSpace {
				accounts.failSaveLogin = login
			}
			out, err := flow.HandleClientFrame(decodeSingleFrame(t, shopproto.EncodeClientBuy(shopproto.ClientBuyPacket{RawLeadingByte: 1, CatalogSlot: 2})))
			if err != nil {
				t.Fatalf("buy: %v", err)
			}
			if !noSpace && len(out) != 0 {
				t.Fatalf("save failure emitted %d frames", len(out))
			}
			accounts.failSaveLogin = ""
			assertMerchantStateUnchanged(t, runtime, accounts, login, buyer, "overflow rollback")
			if !noSpace {
				out, err = flow.HandleClientFrame(decodeSingleFrame(t, shopproto.EncodeClientBuy(shopproto.ClientBuyPacket{RawLeadingByte: 1, CatalogSlot: 2})))
				if err != nil || len(out) == 0 {
					t.Fatalf("retry after save failure: frames=%d err=%v", len(out), err)
				}
				saved, err := accounts.Load(login)
				if err != nil {
					t.Fatal(err)
				}
				c := findPersistedCharacter(t, saved, buyer.Name)
				if c.Gold != 400 || len(c.Inventory) != 2 || c.Inventory[0].ID != 1 || c.Inventory[0].Count != 1 || c.Inventory[1].ID != ^uint64(0) || c.Inventory[1].Count != 200 {
					t.Fatalf("retry persisted unexpected state: %+v", c)
				}
			}
		})
	}
}

func TestMerchantGrantIDOverflow(t *testing.T) {
	max := ^uint64(0)
	sockets := inventory.SocketValues{}
	attrs := inventory.AttributeValues{}
	old := []inventory.ItemInstance{{ID: max, Vnum: 1120, Count: 1, Slot: 5, Sockets: &sockets, Attributes: &attrs}, {ID: 1, Vnum: 1120, Count: 1, Slot: 6}}
	buyer := merchantBuyerCharacter("OverflowBuyer", 0x01030971, 0x02040971, 500, old)
	runtime, accounts, flow, actorID, login := setupMerchantBuySession(t, "overflow-buyer", 0x70707171, buyer)
	defer closeSessionFlow(t, flow)
	interactWithMerchantForBuy(t, flow, actorID)
	out, err := flow.HandleClientFrame(decodeSingleFrame(t, shopproto.EncodeClientBuy(shopproto.ClientBuyPacket{RawLeadingByte: 1, CatalogSlot: 0})))
	if err != nil {
		t.Fatalf("buy: %v", err)
	}
	found := false
	for _, raw := range out {
		set, err := itemproto.DecodeSet(decodeSingleFrame(t, raw))
		if err == nil && set.Position == itemproto.InventoryPosition(0) && set.Vnum == 27001 && set.Count == 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing ITEM_SET after purchase; frames=%d", len(out))
	}
	account, err := accounts.Load(login)
	if err != nil {
		t.Fatal(err)
	}
	saved := findPersistedCharacter(t, account, buyer.Name)
	want := append([]inventory.ItemInstance{{ID: 2, Vnum: 27001, Count: 1, Slot: 0}}, old...)
	if saved.Gold != 450 || !reflect.DeepEqual(saved.Inventory, want) {
		t.Fatalf("saved gold/inventory: %d %#v want 450 %#v", saved.Gold, saved.Inventory, want)
	}
	live, ok := runtime.InventorySnapshot(buyer.Name)
	if !ok || len(live.Inventory) != 3 || live.Inventory[0].ID != 2 {
		t.Fatalf("live inventory: %+v", live)
	}
}
