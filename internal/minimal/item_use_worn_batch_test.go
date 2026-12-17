package minimal

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	itemcatalog "github.com/MikelCalvo/go-metin2-server/internal/itemstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	quickslotproto "github.com/MikelCalvo/go-metin2-server/internal/proto/quickslot"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
)

func TestWornBatchSession(t *testing.T) {
	cases := []struct {
		name string
		cell uint16
		slot inventory.EquipmentSlot
	}{
		{"shield", 100, inventory.EquipmentSlotShield}, {"body", 90, inventory.EquipmentSlotBody}, {"head", 91, inventory.EquipmentSlotHead}, {"shoes", 92, inventory.EquipmentSlotShoes}, {"wrist", 93, inventory.EquipmentSlotWrist}, {"neck", 95, inventory.EquipmentSlotNeck}, {"ear", 96, inventory.EquipmentSlotEar}, {"arrow", 99, inventory.EquipmentSlotArrow}, {"hair", 110, inventory.EquipmentSlotHair},
	}
	for _, tc := range cases {
		for _, slash := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/slash=%v", tc.name, slash), func(t *testing.T) {
				tickets := loginticket.NewFileStore(t.TempDir())
				owner := peerVisibilityCharacter("BatchUser", 0x110901, 0x220901, 1100, 2100, 0, 101, 201)
				owner.Points[bootstrapPlayerPointValueIndex] = 25
				owner.Equipment = []inventory.ItemInstance{{ID: 901, Vnum: 27010, Count: 2, Equipped: true, EquipSlot: tc.slot}}
				owner.Inventory = []inventory.ItemInstance{{ID: 902, Vnum: 27010, Count: 2, Slot: 5}}
				owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
				saved := accountstore.Account{Login: "batch", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}
				accounts := &selectiveFailingAccountStore{accounts: map[string]accountstore.Account{"batch": saved}}
				issuePeerTicket(t, tickets, "batch", 0x50501901, owner)
				templates := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 27010, Name: "Elixir", Stackable: true, MaxCount: 200, UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 25, Message: "use"}}})
				runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, tickets, accounts, nil, nil, templates, nil)
				if err != nil {
					t.Fatal(err)
				}
				stale, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "batch", 0x50501901)
				closeSessionFlow(t, stale)
				issuePeerTicket(t, tickets, "batch", 0x50501902, owner)
				flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "batch", 0x50501902)
				peer := peerVisibilityCharacter("BatchPeer", 0x110902, 0x220902, 1150, 2150, 0, 102, 202)
				pending := newPendingServerFrames()
				runtime.sharedWorld.Join(peer, pending, nil)
				_ = pending.flush()
				request := itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(tc.cell)})
				if slash {
					request = chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: fmt.Sprintf("/use_item %d", tc.cell)})
				}
				use := func() [][]byte {
					out, e := flow.HandleClientFrame(decodeSingleFrame(t, request))
					if e != nil {
						t.Fatal(e)
					}
					return out
				}
				accounts.failSaveLogin = "batch"
				if out := use(); len(out) != 0 {
					t.Fatalf("failed save frames: %d", len(out))
				}
				current, _ := accounts.Load("batch")
				if !reflect.DeepEqual(current, saved) {
					t.Fatal("failed save changed persisted state")
				}
				accounts.failSaveLogin = ""
				check := func(out [][]byte, last bool) {
					n := 3
					if !slash {
						n++
					}
					if len(out) != n {
						t.Fatalf("frames got %d want %d", len(out), n)
					}
					i := 0
					if !slash {
						echo, e := itemproto.DecodeUse(decodeSingleFrame(t, out[i]))
						if e != nil || echo.Position != itemproto.InventoryPosition(tc.cell) || echo.Vnum != 27010 || echo.CharacterVID != owner.VID || echo.VictimVID != owner.VID {
							t.Fatalf("echo %+v %v", echo, e)
						}
						i++
					}
					p, e := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[i]))
					want := int32(50)
					if last {
						want = 75
					}
					if e != nil || p.Value != want || p.Amount != 25 {
						t.Fatalf("point %+v %v", p, e)
					}
					i++
					if last {
						d, e := itemproto.DecodeDel(decodeSingleFrame(t, out[i]))
						if e != nil || d.Position != itemproto.InventoryPosition(tc.cell) {
							t.Fatalf("del %+v %v", d, e)
						}
					} else {
						u, e := itemproto.DecodeUpdate(decodeSingleFrame(t, out[i]))
						if e != nil || u.Position != itemproto.InventoryPosition(tc.cell) || u.Count != 1 {
							t.Fatalf("update %+v %v", u, e)
						}
					}
					i++
					c, e := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[i]))
					if e != nil || c.Message != "use" {
						t.Fatalf("chat %+v %v", c, e)
					}
				}
				staleOut, err := stale.HandleClientFrame(decodeSingleFrame(t, request))
				if err != nil {
					t.Fatal(err)
				}
				check(staleOut, false)
				current, err = accounts.Load("batch")
				if err != nil || !reflect.DeepEqual(current, saved) {
					t.Fatalf("stale mutated persistence: %v", err)
				}
				if q := pending.flush(); len(q) != 0 {
					t.Fatalf("stale emitted %d peer frames", len(q))
				}
				check(use(), false)
				check(use(), true)
				if out := use(); len(out) != 0 {
					t.Fatalf("empty: %d frames", len(out))
				}
				if q := pending.flush(); len(q) != 0 {
					t.Fatalf("unexpected peer frames %d", len(q))
				}
				current, err = accounts.Load("batch")
				if err != nil {
					t.Fatal(err)
				}
				c := current.Characters[0]
				if len(c.Equipment) != 0 || c.Points[bootstrapPlayerPointValueIndex] != 75 || !reflect.DeepEqual(c.Quickslots, owner.Quickslots) || !reflect.DeepEqual(c.Inventory, owner.Inventory) {
					t.Fatalf("saved state %+v", c)
				}
				closeSessionFlow(t, flow)
				key, ok := issueLoginTicket(tickets, current.Login, current.Empire, current.Characters, func() (uint32, error) { return 0x50501911, nil })
				if !ok {
					t.Fatal("reconnect ticket")
				}
				reconnected, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "batch", key)
				defer closeSessionFlow(t, reconnected)
				snapshot, ok := runtime.EquipmentSnapshot(owner.Name)
				if !ok || len(snapshot.Equipment) != 0 {
					t.Fatalf("reconnect equipment %+v", snapshot)
				}
				points, ok := runtime.PointsSnapshot(owner.Name)
				if !ok || points.Points[bootstrapPlayerPointValueIndex] != 75 {
					t.Fatalf("reconnect points ok=%v: %+v", ok, points)
				}
				quickslots, ok := runtime.QuickslotsSnapshot(owner.Name)
				wantQuickslots := []QuickslotSnapshot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
				if !ok || !reflect.DeepEqual(quickslots.Quickslots, wantQuickslots) {
					t.Fatalf("reconnect quickslots ok=%v: %+v", ok, quickslots)
				}
			})
		}
	}
}
