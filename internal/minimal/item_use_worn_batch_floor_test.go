package minimal

import (
	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	itemcatalog "github.com/MikelCalvo/go-metin2-server/internal/itemstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	"reflect"
	"testing"
)

func TestWornBatchFloorAndLocked(t *testing.T) {
	for _, tc := range []struct {
		name string
		cell uint16
		slot inventory.EquipmentSlot
	}{
		{"shield", 100, inventory.EquipmentSlotShield}, {"body", 90, inventory.EquipmentSlotBody}, {"head", 91, inventory.EquipmentSlotHead}, {"shoes", 92, inventory.EquipmentSlotShoes}, {"wrist", 93, inventory.EquipmentSlotWrist}, {"neck", 95, inventory.EquipmentSlotNeck}, {"ear", 96, inventory.EquipmentSlotEar}, {"arrow", 99, inventory.EquipmentSlotArrow}, {"hair", 110, inventory.EquipmentSlotHair},
	} {
		for _, floor := range []bool{false, true} {
			name := "locked"
			if floor {
				name = "floor"
			}
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				tickets := loginticket.NewFileStore(t.TempDir())
				accounts := accountstore.NewFileStore(t.TempDir())
				owner := peerVisibilityCharacter("GuardBatch", 0x110901, 0x220901, 1100, 2100, 0, 101, 201)
				owner.Points[bootstrapPlayerPointValueIndex] = 25
				if floor {
					owner.Points[bootstrapPlayerPointValueIndex] = 0
				}
				owner.Equipment = []inventory.ItemInstance{{ID: 901, Vnum: 27010, Count: 2, Equipped: true, EquipSlot: tc.slot, Locked: !floor}}
				saved := accountstore.Account{Login: "batch", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}
				if err := accounts.Save(saved); err != nil {
					t.Fatal(err)
				}
				issuePeerTicket(t, tickets, "batch", 0x50501901, owner)
				templates := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 27010, Name: "Elixir", Stackable: true, MaxCount: 200, UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 25, Message: "use"}}})
				runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, tickets, accounts, nil, nil, templates, nil)
				if err != nil {
					t.Fatal(err)
				}
				flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "batch", 0x50501901)
				defer closeSessionFlow(t, flow)
				before, err := accounts.Load("batch")
				if err != nil {
					t.Fatal(err)
				}
				out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(tc.cell)})))
				if err != nil || len(out) != 0 {
					t.Fatalf("guard: frames %d error %v", len(out), err)
				}
				current, err := accounts.Load("batch")
				if err != nil || !reflect.DeepEqual(current, before) {
					t.Fatalf("guard changed state: %v", err)
				}
			})
		}
	}
}
