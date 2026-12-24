package minimal

import (
	"reflect"
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	itemcatalog "github.com/MikelCalvo/go-metin2-server/internal/itemstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
)

// Characterizes public pickup with no empty carried slots, on both sides of
// the whole-stack capacity boundary. This exercises in-process frames and stores.
func TestItemPickupPublicCompatibleCapacityAtomicity(t *testing.T) {
	for _, tc := range []struct {
		name   string
		second uint16
		fits   bool
	}{
		{"insufficient", 199, false},
		{"exact fit", 197, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tickets := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("AtomicOwner", 0x01030ac1, 0x02040ac1, 1400, 2400, 0, 101, 201)
			owner.Inventory = []inventory.ItemInstance{{ID: 7001, Vnum: 27010, Count: 5, Slot: 6}}
			collector := peerVisibilityCharacter("AtomicCollector", 0x01030ac2, 0x02040ac2, 1450, 2450, 0, 101, 201)
			collector.Inventory = fullBootstrapInventoryExcept(27011, 1, 9000)
			collector.Inventory[0].Vnum, collector.Inventory[0].Count = 27010, 198
			collector.Inventory[1].Vnum, collector.Inventory[1].Count = 27010, tc.second
			issuePeerTicket(t, tickets, "atomic-owner", 0xc1c1c1c1, owner)
			issuePeerTicket(t, tickets, "atomic-collector", 0xc2c2c2c2, collector)
			for _, a := range []accountstore.Account{
				{Login: "atomic-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})},
				{Login: "atomic-collector", Empire: collector.Empire, Characters: cloneCharacters([]loginticket.Character{collector})},
			} {
				if err := accounts.Save(a); err != nil {
					t.Fatalf("seed %s: %v", a.Login, err)
				}
			}
			templates := newItemTemplateStore(t, []itemcatalog.Template{
				{Vnum: 27010, Name: "Atomic stack", Stackable: true, MaxCount: 200},
				{Vnum: 27011, Name: "Filler", Stackable: true, MaxCount: 200},
			})
			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, tickets, accounts, nil, nil, templates, nil)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Unix(1700002550, 0)
			runtime.now = func() time.Time { return now }
			runtime.sharedWorld.now = func() time.Time { return now }
			ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "atomic-owner", 0xc1c1c1c1)
			defer closeSessionFlow(t, ownerFlow)
			collectorFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "atomic-collector", 0xc2c2c2c2)
			defer closeSessionFlow(t, collectorFlow)
			flushServerFrames(t, ownerFlow)
			ground := dropAndDecodeGroundAdd(t, ownerFlow, itemproto.InventoryPosition(6))
			flushServerFrames(t, collectorFlow)
			now = now.Add(bootstrapGroundItemOwnershipDuration)
			flushServerFrames(t, collectorFlow)
			flushServerFrames(t, ownerFlow)
			entity, ok := runtime.sharedWorld.playerEntityByName(owner.Name)
			if !ok {
				t.Fatal("owner entity missing")
			}
			pending, ok := runtime.sharedWorld.GroundItemPickupFor(entity.Entity.ID, owner, ground.VID)
			if !ok || pending.Item.ID != 7001 || pending.Item.Count != 5 || pending.Item.Vnum != 27010 {
				t.Fatalf("unexpected pending item: %+v, ok=%v", pending, ok)
			}
			before, ok := runtime.InventorySnapshot(collector.Name)
			if !ok || len(before.Inventory) != int(inventory.CarriedInventorySlotCount) {
				t.Fatalf("collector must have no empty slots: %+v, ok=%v", before, ok)
			}
			out := pickupGroundItem(t, collectorFlow, ground.VID)
			loadInventory := func(login string) []inventory.ItemInstance {
				t.Helper()
				a, err := accounts.Load(login)
				if err != nil {
					t.Fatal(err)
				}
				return a.Characters[0].Inventory
			}
			if !tc.fits {
				if len(out) != 1 {
					t.Fatalf("want one inventory-full chat, got %d frames", len(out))
				}
				chat, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
				if err != nil || chat.Type != chatproto.ChatTypeInfo || chat.VID != 0 || chat.Message != itemPickupInventoryFullInfoMessage {
					t.Fatalf("inventory-full chat: %+v, %v", chat, err)
				}
				after, ok := runtime.InventorySnapshot(collector.Name)
				if !ok || !reflect.DeepEqual(before.Inventory, after.Inventory) {
					t.Fatalf("partial live mutation: before=%+v after=%+v", before, after)
				}
				if got := loadInventory("atomic-collector"); !reflect.DeepEqual(got, collector.Inventory) {
					t.Fatalf("partial persisted mutation: %#v", got)
				}
				afterGround, ok := runtime.sharedWorld.GroundItemPickupFor(entity.Entity.ID, owner, ground.VID)
				if !ok || !reflect.DeepEqual(pending, afterGround) {
					t.Fatalf("pending item changed: before=%+v after=%+v ok=%v", pending, afterGround, ok)
				}
				if got := loadInventory("atomic-owner"); len(got) != 0 {
					t.Fatalf("owner inventory changed after drop: %#v", got)
				}
				out = pickupGroundItem(t, ownerFlow, ground.VID)
				if len(out) != 3 {
					t.Fatalf("owner pickup expected 3 frames, got %d", len(out))
				}
				got := loadInventory("atomic-owner")
				if len(got) != 1 || got[0].ID != 7001 || got[0].Vnum != 27010 || got[0].Count != 5 || got[0].Slot != 6 {
					t.Fatalf("owner pickup persisted: %#v", got)
				}
				live, ok := runtime.InventorySnapshot(owner.Name)
				if !ok || len(live.Inventory) != 1 || live.Inventory[0].ID != 7001 || live.Inventory[0].Count != 5 {
					t.Fatalf("owner live pickup: %+v", live)
				}
				if replay := pickupGroundItem(t, ownerFlow, ground.VID); len(replay) != 0 {
					t.Fatalf("owner replay emitted %d frames", len(replay))
				}
				if got := loadInventory("atomic-owner"); len(got) != 1 || got[0].Count != 5 || got[0].ID != 7001 {
					t.Fatalf("owner replay changed inventory: %#v", got)
				}
			} else {
				if len(out) != 4 {
					t.Fatalf("expected ground deletion, two updates and get, got %d frames", len(out))
				}
				del, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, out[0]))
				if err != nil || del.VID != ground.VID {
					t.Fatalf("ground deletion: %+v, %v", del, err)
				}
				for i := 0; i < 2; i++ {
					update, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[i+1]))
					if err != nil || update.Position != itemproto.InventoryPosition(uint16(i)) || update.Count != 200 {
						t.Fatalf("update %d: %+v, %v", i, update, err)
					}
				}
				get, err := itemproto.DecodeGet(decodeSingleFrame(t, out[3]))
				if err != nil || get.Vnum != 27010 || get.Count != 5 {
					t.Fatalf("get: %+v, %v", get, err)
				}
				want := append([]inventory.ItemInstance(nil), collector.Inventory...)
				want[0].Count, want[1].Count = 200, 200
				if got := loadInventory("atomic-collector"); !reflect.DeepEqual(got, want) {
					t.Fatalf("persisted merge: %#v", got)
				}
				live, ok := runtime.InventorySnapshot(collector.Name)
				if !ok || len(live.Inventory) != len(want) || live.Inventory[0].Count != 200 || live.Inventory[1].Count != 200 {
					t.Fatalf("live merge: %+v", live)
				}
				if replay := pickupGroundItem(t, collectorFlow, ground.VID); len(replay) != 0 {
					t.Fatalf("collector replay emitted %d frames", len(replay))
				}
				if got := loadInventory("atomic-collector"); !reflect.DeepEqual(got, want) {
					t.Fatalf("replay changed inventory: %#v", got)
				}
			}
			if runtime.sharedWorld.GroundItemExists(ground.VID) {
				t.Fatal("successful pickup left ground handle")
			}
		})
	}
}
