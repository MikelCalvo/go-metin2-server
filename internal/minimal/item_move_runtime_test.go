package minimal

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/contentbundle"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	itemcatalog "github.com/MikelCalvo/go-metin2-server/internal/itemstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	combatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/combat"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	quickslotproto "github.com/MikelCalvo/go-metin2-server/internal/proto/quickslot"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/safeboxstore"
	"github.com/MikelCalvo/go-metin2-server/internal/staticstore"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

type splitFailSafebox struct{ safeboxstore.Store }

func (s splitFailSafebox) Load() (safeboxstore.Snapshot, error) {
	return safeboxstore.Snapshot{}, errors.New("test safebox read failure")
}

type splitFailMall struct{ safeboxstore.MallStore }

func (s splitFailMall) Load() (safeboxstore.MallSnapshot, error) {
	return safeboxstore.MallSnapshot{}, errors.New("test mall read failure")
}

func TestInventoryMoveStoreReadFailureOnlyBlocksSplit(t *testing.T) {
	for _, store := range []string{"safebox", "mall"} {
		for _, tc := range []struct {
			name     string
			to       uint16
			count    uint8
			accepted bool
		}{{"whole", 6, 5, true}, {"swap", 7, 5, true}, {"whole-merge", 8, 5, true}, {"partial-merge", 8, 2, true}, {"split", 6, 2, false}} {
			t.Run(store+"/"+tc.name, func(t *testing.T) {
				tickets := loginticket.NewFileStore(t.TempDir())
				accounts := accountstore.NewFileStore(t.TempDir())
				owner := peerVisibilityCharacter("ReadFailure", 0x01030bee, 0x02040bee, 1100, 2100, 0, 101, 201)
				owner.Inventory = []inventory.ItemInstance{{ID: 4000, Vnum: 27001, Count: 5, Slot: 5}, {ID: 4001, Vnum: 27002, Count: 1, Slot: 7}, {ID: 4002, Vnum: 27001, Count: 3, Slot: 8}}
				const login = "read-failure"
				issuePeerTicket(t, tickets, login, 0x70707bee, owner)
				if err := accounts.Save(accountstore.Account{Login: login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
					t.Fatal(err)
				}
				items := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 27001, Name: "Potion", Stackable: true, MaxCount: 200}, {Vnum: 27002, Name: "Other", Stackable: true, MaxCount: 200}})
				runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, tickets, accounts, nil, nil, items, nil)
				if err != nil {
					t.Fatal(err)
				}
				flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x70707bee)
				defer closeSessionFlow(t, flow)
				if store == "safebox" {
					runtime.safeboxStore = splitFailSafebox{runtime.safeboxStore}
				} else {
					runtime.mallStore = splitFailMall{runtime.mallStore}
				}
				out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{Source: itemproto.InventoryPosition(5), Destination: itemproto.InventoryPosition(tc.to), Count: tc.count})))
				if err != nil {
					t.Fatal(err)
				}
				if (len(out) > 0) != tc.accepted {
					t.Fatalf("accepted=%v, got %d frames", tc.accepted, len(out))
				}
				if !tc.accepted {
					assertExchangeAccountUnchanged(t, accounts, login, owner, "failed split")
					assertExchangeLiveStateUnchanged(t, runtime, owner, "failed split")
				}
			})
		}
	}
}

func TestGameRuntimeItemMoveRetargetsSourceItemQuickslotAndDeletesStaleDestinationBinding(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("MoveQuickslotRetarget", 0x0103065f, 0x0204065f, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 6001, Vnum: 27001, Count: 3, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 4, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	issuePeerTicket(t, ticketStore, "move-quickslot-retarget", 0x6060605f, owner)
	if err := accounts.Save(accountstore.Account{Login: "move-quickslot-retarget", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed quickslot-retarget item-move account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 27001, Name: "Retarget Stack Potion", Stackable: true, MaxCount: 200, AntiFemale: true, AntiAssassin: true}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected quickslot-retarget item-move runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "move-quickslot-retarget", 0x6060605f)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: itemproto.InventoryPosition(6),
		Count:       0,
	})))
	if err != nil {
		t.Fatalf("unexpected quickslot-retarget item-move packet error: %v", err)
	}
	if len(out) != 4 {
		t.Fatalf("expected item move to emit item delete, item set, quickslot delete, quickslot add; got %d frames", len(out))
	}
	itemDel, err := itemproto.DecodeDel(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode item delete frame: %v", err)
	}
	if itemDel.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("unexpected item delete position: %+v", itemDel.Position)
	}
	itemSet, err := itemproto.DecodeSet(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode item set frame: %v", err)
	}
	if itemSet.Position != itemproto.InventoryPosition(6) || itemSet.Vnum != 27001 || itemSet.Count != 3 {
		t.Fatalf("unexpected item set frame: %+v", itemSet)
	}
	wantMoveAntiFlags := itemproto.AntiFlagFemale | itemproto.AntiFlagAssassin
	if itemSet.AntiFlags != wantMoveAntiFlags {
		t.Fatalf("expected moved item set anti flags %#x, got %#x", wantMoveAntiFlags, itemSet.AntiFlags)
	}
	quickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode quickslot delete frame: %v", err)
	}
	if quickslotDel.Position != 3 {
		t.Fatalf("expected stale destination quickslot position 3 to be deleted, got %d", quickslotDel.Position)
	}
	quickslotAdd, err := quickslotproto.DecodeAdd(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode quickslot add frame: %v", err)
	}
	if quickslotAdd.Position != 2 || quickslotAdd.Slot.Type != quickslotproto.TypeItem || quickslotAdd.Slot.Position != 6 {
		t.Fatalf("expected source item quickslot position 2 to retarget to item cell 6, got %+v", quickslotAdd)
	}

	persisted, err := accounts.Load("move-quickslot-retarget")
	if err != nil {
		t.Fatalf("load quickslot-retarget item-move account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, []inventory.ItemInstance{{ID: 6001, Vnum: 27001, Count: 3, Slot: 6}}) {
		t.Fatalf("unexpected persisted inventory after quickslot-retarget item move: %+v", persisted.Characters[0].Inventory)
	}
	wantQuickslots := []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 4, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, wantQuickslots) {
		t.Fatalf("unexpected persisted quickslots after quickslot-retarget item move: got %+v want %+v", persisted.Characters[0].Quickslots, wantQuickslots)
	}
}

func TestGameRuntimeSlashInventoryMoveRetargetsSourceItemQuickslotAndDeletesStaleDestinationBinding(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("SlashMoveQuickslot", 0x0103065e, 0x0204065e, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 6005, Vnum: 27001, Count: 3, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 4, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	issuePeerTicket(t, ticketStore, "slash-move-quickslot", 0x6060605e, owner)
	if err := accounts.Save(accountstore.Account{Login: "slash-move-quickslot", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed slash quickslot-retarget item-move account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 27001, Name: "Slash Retarget Potion", Stackable: true, MaxCount: 200, AntiFemale: true}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected slash quickslot-retarget item-move runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "slash-move-quickslot", 0x6060605e)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/inventory_move 5 6"})))
	if err != nil {
		t.Fatalf("unexpected slash quickslot-retarget inventory move error: %v", err)
	}
	if len(out) != 4 {
		t.Fatalf("expected slash inventory move to emit item delete, item set, quickslot delete, quickslot add; got %d frames", len(out))
	}
	itemDel, err := itemproto.DecodeDel(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode slash item delete frame: %v", err)
	}
	if itemDel.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("unexpected slash item delete position: %+v", itemDel.Position)
	}
	itemSet, err := itemproto.DecodeSet(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode slash item set frame: %v", err)
	}
	if itemSet.Position != itemproto.InventoryPosition(6) || itemSet.Vnum != 27001 || itemSet.Count != 3 {
		t.Fatalf("unexpected slash item set frame: %+v", itemSet)
	}
	if itemSet.AntiFlags != itemproto.AntiFlagFemale {
		t.Fatalf("expected slash moved item set anti flags %#x, got %#x", itemproto.AntiFlagFemale, itemSet.AntiFlags)
	}
	quickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode slash quickslot delete frame: %v", err)
	}
	if quickslotDel.Position != 3 {
		t.Fatalf("expected stale destination quickslot position 3 to be deleted, got %d", quickslotDel.Position)
	}
	quickslotAdd, err := quickslotproto.DecodeAdd(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode slash quickslot add frame: %v", err)
	}
	if quickslotAdd.Position != 2 || quickslotAdd.Slot.Type != quickslotproto.TypeItem || quickslotAdd.Slot.Position != 6 {
		t.Fatalf("expected source item quickslot position 2 to retarget to item cell 6, got %+v", quickslotAdd)
	}

	persisted, err := accounts.Load("slash-move-quickslot")
	if err != nil {
		t.Fatalf("load slash quickslot-retarget account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, []inventory.ItemInstance{{ID: 6005, Vnum: 27001, Count: 3, Slot: 6}}) {
		t.Fatalf("unexpected persisted inventory after slash quickslot-retarget move: %+v", persisted.Characters[0].Inventory)
	}
	wantQuickslots := []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 4, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, wantQuickslots) {
		t.Fatalf("unexpected persisted quickslots after slash quickslot-retarget move: got %+v want %+v", persisted.Characters[0].Quickslots, wantQuickslots)
	}
}

func TestGameRuntimeItemBootstrapFramesCarryTemplateDisplaySocketsAndAttributes(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("DisplayAttrsBootstrap", 0x0103069b, 0x0204069b, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 6603, Vnum: 71084, Count: 1, Slot: 5}}
	issuePeerTicket(t, ticketStore, "display-attrs-bootstrap", 0x6060609b, owner)
	if err := accounts.Save(accountstore.Account{Login: "display-attrs-bootstrap", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed display-attrs bootstrap account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      71084,
		Name:      "Socketed Practice Charm",
		Stackable: false,
		MaxCount:  1,
		Sockets:   itemcatalog.SocketValues{11, -2, 33},
		Attributes: itemcatalog.AttributeValues{
			{Type: 1, Value: 25},
			{Type: 7, Value: -3},
		},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected display-attrs bootstrap runtime error: %v", err)
	}

	_, frames := enterGameWithLoginTicket(t, runtime.SessionFactory(), "display-attrs-bootstrap", 0x6060609b)
	var itemSet itemproto.SetPacket
	for _, raw := range frames {
		frame := decodeSingleFrame(t, raw)
		if frame.Header != itemproto.HeaderSet {
			continue
		}
		packet, err := itemproto.DecodeSet(frame)
		if err != nil {
			t.Fatalf("decode bootstrap item set: %v", err)
		}
		if packet.Vnum == 71084 {
			itemSet = packet
			break
		}
	}
	if itemSet.Vnum != 71084 {
		t.Fatalf("expected socketed practice charm ITEM_SET in bootstrap frames")
	}
	wantSockets := [itemproto.ItemSocketCount]int32{11, -2, 33}
	if itemSet.Sockets != wantSockets {
		t.Fatalf("expected template-authored sockets %+v, got %+v", wantSockets, itemSet.Sockets)
	}
	wantAttributes := [itemproto.ItemAttributeCount]itemproto.Attribute{{Type: 1, Value: 25}, {Type: 7, Value: -3}}
	if itemSet.Attributes != wantAttributes {
		t.Fatalf("expected template-authored attributes %+v, got %+v", wantAttributes, itemSet.Attributes)
	}
}

func TestGameRuntimeItemBootstrapFramesCarryTemplateAntiFlags(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("AntiFlagBootstrap", 0x0103069a, 0x0204069a, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 6601, Vnum: 27091, Count: 3, Slot: 5}}
	owner.Equipment = []inventory.ItemInstance{{ID: 6602, Vnum: 11200, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotWeapon}}
	issuePeerTicket(t, ticketStore, "antiflag-bootstrap", 0x6060609a, owner)
	if err := accounts.Save(accountstore.Account{Login: "antiflag-bootstrap", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed anti-flag bootstrap account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{
		{Vnum: 27091, Name: "Bound Practice Potion", Stackable: true, MaxCount: 200, Refineable: true, Save: true, SellCountPerGold: true, SlowQuery: true, Rare: true, Unique: true, MakeCount: true, Irremovable: true, ConfirmWhenUse: true, Log: true, AntiDrop: true, AntiGive: true, AntiSell: true, AntiStack: true, AntiGet: true, AntiSave: true, AntiPKDrop: true, AntiMyShop: true, AntiSafebox: true},
		{Vnum: 11200, Name: "Warrior-Locked Sword", Stackable: false, MaxCount: 1, EquipSlot: inventory.EquipmentSlotWeapon.String(), AntiWarrior: true, AntiMale: true, AntiEmpireC: true},
	})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected anti-flag bootstrap runtime error: %v", err)
	}

	_, frames := enterGameWithLoginTicket(t, runtime.SessionFactory(), "antiflag-bootstrap", 0x6060609a)
	var itemSets []itemproto.SetPacket
	for _, raw := range frames {
		frame := decodeSingleFrame(t, raw)
		if frame.Header != itemproto.HeaderSet {
			continue
		}
		packet, err := itemproto.DecodeSet(frame)
		if err != nil {
			t.Fatalf("decode bootstrap item set: %v", err)
		}
		itemSets = append(itemSets, packet)
	}
	if len(itemSets) != 2 {
		t.Fatalf("expected inventory and equipment item bootstrap sets, got %d", len(itemSets))
	}
	if itemSets[0].Position != itemproto.InventoryPosition(5) || itemSets[0].Vnum != 27091 {
		t.Fatalf("unexpected carried bootstrap item set: %+v", itemSets[0])
	}
	wantCarriedAntiFlags := itemproto.AntiFlagDrop | itemproto.AntiFlagGive | itemproto.AntiFlagSell | itemproto.AntiFlagStack | itemproto.AntiFlagGet | itemproto.AntiFlagSave | itemproto.AntiFlagPKDrop | itemproto.AntiFlagMyShop | itemproto.AntiFlagSafebox
	if itemSets[0].AntiFlags != wantCarriedAntiFlags {
		t.Fatalf("expected carried item anti flags %#x, got %#x", wantCarriedAntiFlags, itemSets[0].AntiFlags)
	}
	wantCarriedFlags := itemproto.ItemFlagRefineable | itemproto.ItemFlagSave | itemproto.ItemFlagStackable | itemproto.ItemFlagCountPerGold | itemproto.ItemFlagSlowQuery | itemproto.ItemFlagRare | itemproto.ItemFlagUnique | itemproto.ItemFlagMakeCount | itemproto.ItemFlagIrremovable | itemproto.ItemFlagConfirmWhenUse | itemproto.ItemFlagLog
	if itemSets[0].Flags != wantCarriedFlags {
		t.Fatalf("expected carried item flags %#x, got %#x", wantCarriedFlags, itemSets[0].Flags)
	}
	weaponPosition, err := itemproto.EquipmentPosition(4)
	if err != nil {
		t.Fatalf("build weapon position: %v", err)
	}
	if itemSets[1].Position != weaponPosition || itemSets[1].Vnum != 11200 {
		t.Fatalf("unexpected equipment bootstrap item set: %+v", itemSets[1])
	}
	wantEquipmentAntiFlags := itemproto.AntiFlagWarrior | itemproto.AntiFlagMale | itemproto.AntiFlagEmpireC
	if itemSets[1].AntiFlags != wantEquipmentAntiFlags {
		t.Fatalf("expected equipment item anti flags %#x, got %#x", wantEquipmentAntiFlags, itemSets[1].AntiFlags)
	}
}

func TestGameRuntimeItemMoveRejectsDuplicateSourceOrTargetOccupancyWithoutMutation(t *testing.T) {
	cases := []struct {
		name      string
		inventory []inventory.ItemInstance
	}{
		{
			name: "duplicate source occupancy",
			inventory: []inventory.ItemInstance{
				{ID: 6001, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 6002, Vnum: 27001, Count: 1, Slot: 5},
				{ID: 6003, Vnum: 27001, Count: 3, Slot: 6},
			},
		},
		{
			name: "duplicate target occupancy",
			inventory: []inventory.ItemInstance{
				{ID: 6001, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 6002, Vnum: 27001, Count: 1, Slot: 6},
				{ID: 6003, Vnum: 27001, Count: 3, Slot: 6},
			},
		},
	}
	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("MoveDuplicateStack", 0x01030660+uint32(index), 0x02040660+uint32(index), 1300, 2300, 0, 101, 201)
			owner.Inventory = append([]inventory.ItemInstance(nil), tc.inventory...)
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
			login := "move-duplicate-stack-" + string(rune('a'+index))
			issuePeerTicketForRuntimeRecovery(t, ticketStore, login, 0x60606060+uint32(index), owner)
			savePeerAccountForRuntimeRecovery(t, accounts, accountstore.Account{Login: login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})})
			itemStore := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 27001, Name: "Duplicate Stack Potion", Stackable: true, MaxCount: 200}})
			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected duplicate-occupancy item-move runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x60606060+uint32(index))
			defer closeSessionFlow(t, flow)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
				Source:      itemproto.InventoryPosition(5),
				Destination: itemproto.InventoryPosition(6),
				Count:       0,
			})))
			if err != nil {
				t.Fatalf("unexpected duplicate-occupancy item-move packet error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected %s item-move stack merge to emit no frames, got %d", tc.name, len(out))
			}
			persisted, err := accounts.Load(login)
			if err != nil {
				t.Fatalf("load duplicate-occupancy item-move account: %v", err)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("%s item-move stack merge mutated inventory: got %+v want %+v", tc.name, persisted.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("%s item-move stack merge mutated quickslots: got %+v want %+v", tc.name, persisted.Characters[0].Quickslots, owner.Quickslots)
			}
		})
	}
}

func TestGameRuntimeItemMoveRejectsMissingAuthoredTemplateForIncompatibleSwapWithoutMutation(t *testing.T) {
	cases := []struct {
		name      string
		login     string
		templates []itemcatalog.Template
	}{
		{
			name:  "missing source template",
			login: "swap-miss-src",
			templates: []itemcatalog.Template{
				{Vnum: 11200, Name: "Authored Sword", Stackable: false, MaxCount: 1},
			},
		},
		{
			name:  "missing target template",
			login: "swap-miss-dst",
			templates: []itemcatalog.Template{
				{Vnum: 27001, Name: "Authored Potion", Stackable: true, MaxCount: 200},
			},
		},
	}
	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("MoveSwapMissingTemplate", 0x0103066a+uint32(index), 0x0204066a+uint32(index), 1300, 2300, 0, 101, 201)
			owner.Inventory = []inventory.ItemInstance{
				{ID: 6351, Vnum: 27001, Count: 3, Slot: 5},
				{ID: 6352, Vnum: 11200, Count: 1, Slot: 6},
			}
			owner.Quickslots = []loginticket.Quickslot{
				{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
				{Position: 3, Type: quickslotproto.TypeItem, Slot: 6},
			}
			issuePeerTicket(t, ticketStore, tc.login, 0x6060606a+uint32(index), owner)
			if err := accounts.Save(accountstore.Account{Login: tc.login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed missing-template incompatible item-move swap account: %v", err)
			}
			itemStore := newItemTemplateStore(t, tc.templates)
			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected missing-template incompatible item-move swap runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), tc.login, 0x6060606a+uint32(index))
			defer closeSessionFlow(t, flow)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
				Source:      itemproto.InventoryPosition(5),
				Destination: itemproto.InventoryPosition(6),
				Count:       0,
			})))
			if err != nil {
				t.Fatalf("unexpected missing-template incompatible item-move swap packet error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected %s incompatible item-move swap to emit no frames, got %d", tc.name, len(out))
			}
			if queued := flushServerFrames(t, flow); len(queued) != 0 {
				t.Fatalf("expected no queued frames after %s incompatible item-move swap rejection, got %d", tc.name, len(queued))
			}
			persisted, err := accounts.Load(tc.login)
			if err != nil {
				t.Fatalf("load missing-template incompatible item-move swap account: %v", err)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("%s incompatible item-move swap mutated inventory: got %+v want %+v", tc.name, persisted.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("%s incompatible item-move swap mutated quickslots: got %+v want %+v", tc.name, persisted.Characters[0].Quickslots, owner.Quickslots)
			}
		})
	}
}

func TestGameRuntimeSlashInventoryMoveRejectsAuthoredIncompatibleSwapTemplateGuardsWithoutMutation(t *testing.T) {
	cases := []struct {
		name      string
		login     string
		key       uint32
		inventory []inventory.ItemInstance
		templates []itemcatalog.Template
	}{
		{
			name:  "missing source template",
			login: "slash-swap-miss-src",
			key:   0x6060616a,
			inventory: []inventory.ItemInstance{
				{ID: 6451, Vnum: 27001, Count: 3, Slot: 5},
				{ID: 6452, Vnum: 11200, Count: 1, Slot: 6},
			},
			templates: []itemcatalog.Template{{Vnum: 11200, Name: "Slash Authored Sword", Stackable: false, MaxCount: 1, EquipSlot: inventory.EquipmentSlotWeapon.String()}},
		},
		{
			name:  "missing target template",
			login: "slash-swap-miss-dst",
			key:   0x6060616b,
			inventory: []inventory.ItemInstance{
				{ID: 6453, Vnum: 27001, Count: 3, Slot: 5},
				{ID: 6454, Vnum: 11200, Count: 1, Slot: 6},
			},
			templates: []itemcatalog.Template{{Vnum: 27001, Name: "Slash Authored Potion", Stackable: true, MaxCount: 200}},
		},
		{
			name:  "source stack above template max",
			login: "slash-swap-overmax-source",
			key:   0x6060616c,
			inventory: []inventory.ItemInstance{
				{ID: 6455, Vnum: 27001, Count: 201, Slot: 5},
				{ID: 6456, Vnum: 11200, Count: 1, Slot: 6},
			},
			templates: []itemcatalog.Template{
				{Vnum: 27001, Name: "Slash Bounded Potion", Stackable: true, MaxCount: 200},
				{Vnum: 11200, Name: "Slash Bounded Sword", Stackable: false, MaxCount: 1, EquipSlot: inventory.EquipmentSlotWeapon.String()},
			},
		},
		{
			name:  "target stack above template max",
			login: "slash-swap-overmax-target",
			key:   0x6060616d,
			inventory: []inventory.ItemInstance{
				{ID: 6457, Vnum: 27001, Count: 3, Slot: 5},
				{ID: 6458, Vnum: 11200, Count: 2, Slot: 6},
			},
			templates: []itemcatalog.Template{
				{Vnum: 27001, Name: "Slash Bounded Potion", Stackable: true, MaxCount: 200},
				{Vnum: 11200, Name: "Slash Bounded Sword", Stackable: false, MaxCount: 1, EquipSlot: inventory.EquipmentSlotWeapon.String()},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("SlashMoveSwapGuard", 0x0103067a, 0x0204067a, 1300, 2300, 0, 101, 201)
			owner.Inventory = append([]inventory.ItemInstance(nil), tc.inventory...)
			owner.Quickslots = []loginticket.Quickslot{
				{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
				{Position: 3, Type: quickslotproto.TypeItem, Slot: 6},
			}
			issuePeerTicket(t, ticketStore, tc.login, tc.key, owner)
			if err := accounts.Save(accountstore.Account{Login: tc.login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed slash authored-template guarded swap account: %v", err)
			}
			itemStore := newItemTemplateStore(t, tc.templates)
			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected slash authored-template guarded swap runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), tc.login, tc.key)
			defer closeSessionFlow(t, flow)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/inventory_move 5 6"})))
			if err != nil {
				t.Fatalf("unexpected slash authored-template guarded swap error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected %s slash inventory swap to emit no frames, got %d", tc.name, len(out))
			}
			if queued := flushServerFrames(t, flow); len(queued) != 0 {
				t.Fatalf("expected no queued frames after %s slash inventory swap rejection, got %d", tc.name, len(queued))
			}
			persisted, err := accounts.Load(tc.login)
			if err != nil {
				t.Fatalf("load slash authored-template guarded swap account: %v", err)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("%s slash inventory swap mutated inventory: got %+v want %+v", tc.name, persisted.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("%s slash inventory swap mutated quickslots: got %+v want %+v", tc.name, persisted.Characters[0].Quickslots, owner.Quickslots)
			}
		})
	}
}

func TestGameRuntimeItemMoveRejectsOverTemplateMaxIncompatibleSwapWithoutMutation(t *testing.T) {
	cases := []struct {
		name      string
		login     string
		key       uint32
		inventory []inventory.ItemInstance
		count     uint8
	}{
		{
			name:  "source stack above template max",
			login: "swap-overmax-source",
			key:   0x6060606d,
			inventory: []inventory.ItemInstance{
				{ID: 6371, Vnum: 27001, Count: 201, Slot: 5},
				{ID: 6372, Vnum: 11200, Count: 1, Slot: 6},
			},
		},
		{
			name:  "target stack above template max",
			login: "swap-overmax-target",
			key:   0x6060606e,
			inventory: []inventory.ItemInstance{
				{ID: 6373, Vnum: 27001, Count: 3, Slot: 5},
				{ID: 6374, Vnum: 11200, Count: 2, Slot: 6},
			},
		},
		{
			name:  "counted full-stack target above template max",
			login: "swap-overmax-target-counted",
			key:   0x60606071,
			inventory: []inventory.ItemInstance{
				{ID: 6375, Vnum: 27001, Count: 3, Slot: 5},
				{ID: 6376, Vnum: 11200, Count: 2, Slot: 6},
			},
			count: 3,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("MoveSwapOverMax", 0x0103066d, 0x0204066d, 1300, 2300, 0, 101, 201)
			owner.Inventory = append([]inventory.ItemInstance(nil), tc.inventory...)
			owner.Quickslots = []loginticket.Quickslot{
				{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
				{Position: 3, Type: quickslotproto.TypeItem, Slot: 6},
			}
			issuePeerTicket(t, ticketStore, tc.login, tc.key, owner)
			if err := accounts.Save(accountstore.Account{Login: tc.login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed over-template-max incompatible item-move swap account: %v", err)
			}
			itemStore := newItemTemplateStore(t, []itemcatalog.Template{
				{Vnum: 27001, Name: "Counted Potion", Stackable: true, MaxCount: 200},
				{Vnum: 11200, Name: "Single Sword", Stackable: false, MaxCount: 1, EquipSlot: inventory.EquipmentSlotWeapon.String()},
			})
			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected over-template-max incompatible item-move swap runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), tc.login, tc.key)
			defer closeSessionFlow(t, flow)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
				Source:      itemproto.InventoryPosition(5),
				Destination: itemproto.InventoryPosition(6),
				Count:       tc.count,
			})))
			if err != nil {
				t.Fatalf("unexpected over-template-max incompatible item-move swap packet error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected %s incompatible item-move swap to emit no frames, got %d", tc.name, len(out))
			}
			if queued := flushServerFrames(t, flow); len(queued) != 0 {
				t.Fatalf("expected no queued frames after %s incompatible item-move swap rejection, got %d", tc.name, len(queued))
			}
			persisted, err := accounts.Load(tc.login)
			if err != nil {
				t.Fatalf("load over-template-max incompatible item-move swap account: %v", err)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("%s incompatible item-move swap mutated inventory: got %+v want %+v", tc.name, persisted.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("%s incompatible item-move swap mutated quickslots: got %+v want %+v", tc.name, persisted.Characters[0].Quickslots, owner.Quickslots)
			}
		})
	}
}

func TestGameRuntimeItemMoveIncompatibleSwapCarriesBothTemplateMetadata(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("MoveSwapTemplateMetadata", 0x0103066c, 0x0204066c, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 6361, Vnum: 27001, Count: 3, Slot: 5},
		{ID: 6362, Vnum: 11200, Count: 1, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeItem, Slot: 6},
	}
	issuePeerTicket(t, ticketStore, "swap-metadata", 0x6060606c, owner)
	if err := accounts.Save(accountstore.Account{Login: "swap-metadata", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed incompatible item-move swap metadata account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{
		{Vnum: 27001, Name: "Metadata Potion", Stackable: true, MaxCount: 200, Rare: true, Sockets: itemcatalog.SocketValues{11, 22, 33}, Attributes: itemcatalog.AttributeValues{{Type: 1, Value: 25}}},
		{Vnum: 11200, Name: "Metadata Sword", Stackable: false, MaxCount: 1, Save: true, EquipSlot: inventory.EquipmentSlotWeapon.String(), Sockets: itemcatalog.SocketValues{-1, -2, -3}, Attributes: itemcatalog.AttributeValues{{Type: 7, Value: -9}}},
	})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected incompatible item-move swap metadata runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "swap-metadata", 0x6060606c)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: itemproto.InventoryPosition(6),
		Count:       0,
	})))
	if err != nil {
		t.Fatalf("unexpected incompatible item-move swap metadata packet error: %v", err)
	}
	if len(out) != 4 {
		t.Fatalf("expected incompatible swap to emit two item sets, quickslot delete, and quickslot add; got %d frames", len(out))
	}
	sourceSet, err := itemproto.DecodeSet(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode incompatible-swap source item set: %v", err)
	}
	if sourceSet.Position != itemproto.InventoryPosition(5) || sourceSet.Vnum != 11200 || sourceSet.Count != 1 {
		t.Fatalf("unexpected incompatible-swap source item set: %+v", sourceSet)
	}
	if sourceSet.Flags&itemproto.ItemFlagSave == 0 || sourceSet.Sockets != [itemproto.ItemSocketCount]int32{-1, -2, -3} || sourceSet.Attributes[0] != (itemproto.Attribute{Type: 7, Value: -9}) {
		t.Fatalf("expected target item's authored metadata on source refresh, got %+v", sourceSet)
	}
	destinationSet, err := itemproto.DecodeSet(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode incompatible-swap destination item set: %v", err)
	}
	if destinationSet.Position != itemproto.InventoryPosition(6) || destinationSet.Vnum != 27001 || destinationSet.Count != 3 {
		t.Fatalf("unexpected incompatible-swap destination item set: %+v", destinationSet)
	}
	if destinationSet.Flags&itemproto.ItemFlagRare == 0 || destinationSet.Sockets != [itemproto.ItemSocketCount]int32{11, 22, 33} || destinationSet.Attributes[0] != (itemproto.Attribute{Type: 1, Value: 25}) {
		t.Fatalf("expected source item's authored metadata on destination refresh, got %+v", destinationSet)
	}
	quickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode incompatible-swap stale quickslot delete: %v", err)
	}
	if quickslotDel.Position != 3 {
		t.Fatalf("expected stale destination item quickslot position 3 to be deleted, got %+v", quickslotDel)
	}
	quickslotAdd, err := quickslotproto.DecodeAdd(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode incompatible-swap source quickslot retarget: %v", err)
	}
	if quickslotAdd.Position != 2 || quickslotAdd.Slot.Type != quickslotproto.TypeItem || quickslotAdd.Slot.Position != 6 {
		t.Fatalf("expected source item quickslot position 2 to retarget to carried slot 6, got %+v", quickslotAdd)
	}

	persisted, err := accounts.Load("swap-metadata")
	if err != nil {
		t.Fatalf("load incompatible item-move swap metadata account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{
		{ID: 6362, Vnum: 11200, Count: 1, Slot: 5},
		{ID: 6361, Vnum: 27001, Count: 3, Slot: 6},
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, wantInventory) {
		t.Fatalf("unexpected persisted inventory after incompatible item-move swap: got %+v want %+v", persisted.Characters[0].Inventory, wantInventory)
	}
	wantQuickslots := []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 6}}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, wantQuickslots) {
		t.Fatalf("unexpected persisted quickslots after incompatible item-move swap: got %+v want %+v", persisted.Characters[0].Quickslots, wantQuickslots)
	}
}

func TestGameRuntimeItemMoveNonStackableSameVnumFullStackSwapsWithoutMerging(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("MoveNonStackSwap", 0x0103066f, 0x0204066f, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 6401, Vnum: 50001, Count: 1, Slot: 5},
		{ID: 6402, Vnum: 50001, Count: 1, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 4, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	issuePeerTicket(t, ticketStore, "move-non-stack-swap", 0x6060606f, owner)
	if err := accounts.Save(accountstore.Account{Login: "move-non-stack-swap", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed non-stackable same-vnum item-move account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 50001, Name: "Non-Stackable Badge", Stackable: false, MaxCount: 1}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected non-stackable same-vnum item-move runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "move-non-stack-swap", 0x6060606f)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: itemproto.InventoryPosition(6),
		Count:       0,
	})))
	if err != nil {
		t.Fatalf("unexpected non-stackable same-vnum item-move packet error: %v", err)
	}
	if len(out) != 4 {
		t.Fatalf("expected non-stackable same-vnum full-stack move to emit source set, destination set, stale quickslot delete, and retarget quickslot add; got %d frames", len(out))
	}
	sourceSet, err := itemproto.DecodeSet(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode non-stackable same-vnum source set: %v", err)
	}
	if sourceSet.Position != itemproto.InventoryPosition(5) || sourceSet.Vnum != 50001 || sourceSet.Count != 1 {
		t.Fatalf("unexpected non-stackable same-vnum source set: %+v", sourceSet)
	}
	destinationSet, err := itemproto.DecodeSet(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode non-stackable same-vnum destination set: %v", err)
	}
	if destinationSet.Position != itemproto.InventoryPosition(6) || destinationSet.Vnum != 50001 || destinationSet.Count != 1 {
		t.Fatalf("unexpected non-stackable same-vnum destination set: %+v", destinationSet)
	}
	quickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode non-stackable same-vnum stale quickslot delete: %v", err)
	}
	if quickslotDel.Position != 3 {
		t.Fatalf("expected stale destination item quickslot position 3 to be deleted, got %+v", quickslotDel)
	}
	quickslotAdd, err := quickslotproto.DecodeAdd(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode non-stackable same-vnum quickslot retarget: %v", err)
	}
	if quickslotAdd.Position != 2 || quickslotAdd.Slot.Type != quickslotproto.TypeItem || quickslotAdd.Slot.Position != 6 {
		t.Fatalf("expected source item quickslot position 2 to retarget to carried slot 6, got %+v", quickslotAdd)
	}

	persisted, err := accounts.Load("move-non-stack-swap")
	if err != nil {
		t.Fatalf("load non-stackable same-vnum item-move account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{
		{ID: 6402, Vnum: 50001, Count: 1, Slot: 5},
		{ID: 6401, Vnum: 50001, Count: 1, Slot: 6},
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, wantInventory) {
		t.Fatalf("unexpected persisted inventory after non-stackable same-vnum swap: got %+v want %+v", persisted.Characters[0].Inventory, wantInventory)
	}
	wantQuickslots := []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 4, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, wantQuickslots) {
		t.Fatalf("unexpected persisted quickslots after non-stackable same-vnum swap: got %+v want %+v", persisted.Characters[0].Quickslots, wantQuickslots)
	}
}

func TestGameRuntimeItemMoveRejectsOverTemplateMaxSameVnumForcedSwapWithoutMutation(t *testing.T) {
	cases := []struct {
		name      string
		login     string
		key       uint32
		inventory []inventory.ItemInstance
	}{
		{
			name:  "source stack above template max",
			login: "same-vnum-swap-overmax-source",
			key:   0x60606072,
			inventory: []inventory.ItemInstance{
				{ID: 6411, Vnum: 50001, Count: 2, Slot: 5},
				{ID: 6412, Vnum: 50001, Count: 1, Slot: 6},
			},
		},
		{
			name:  "target stack above template max",
			login: "same-vnum-swap-overmax-target",
			key:   0x60606073,
			inventory: []inventory.ItemInstance{
				{ID: 6413, Vnum: 50001, Count: 1, Slot: 5},
				{ID: 6414, Vnum: 50001, Count: 2, Slot: 6},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("MoveSameVnumOverMax", 0x01030672, 0x02040672, 1300, 2300, 0, 101, 201)
			owner.Inventory = append([]inventory.ItemInstance(nil), tc.inventory...)
			owner.Quickslots = []loginticket.Quickslot{
				{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
				{Position: 3, Type: quickslotproto.TypeItem, Slot: 6},
			}
			issuePeerTicket(t, ticketStore, tc.login, tc.key, owner)
			if err := accounts.Save(accountstore.Account{Login: tc.login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed over-template-max same-vnum item-move swap account: %v", err)
			}
			itemStore := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 50001, Name: "Non-Stackable Badge", Stackable: false, MaxCount: 1}})
			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected over-template-max same-vnum item-move swap runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), tc.login, tc.key)
			defer closeSessionFlow(t, flow)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
				Source:      itemproto.InventoryPosition(5),
				Destination: itemproto.InventoryPosition(6),
				Count:       0,
			})))
			if err != nil {
				t.Fatalf("unexpected over-template-max same-vnum item-move swap packet error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected %s same-vnum item-move swap to emit no frames, got %d", tc.name, len(out))
			}
			if queued := flushServerFrames(t, flow); len(queued) != 0 {
				t.Fatalf("expected no queued frames after %s same-vnum item-move swap rejection, got %d", tc.name, len(queued))
			}
			persisted, err := accounts.Load(tc.login)
			if err != nil {
				t.Fatalf("load over-template-max same-vnum item-move swap account: %v", err)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("%s same-vnum item-move swap mutated inventory: got %+v want %+v", tc.name, persisted.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("%s same-vnum item-move swap mutated quickslots: got %+v want %+v", tc.name, persisted.Characters[0].Quickslots, owner.Quickslots)
			}
		})
	}
}

func TestGameRuntimeItemMoveRejectsTransferGuardedStackTemplatesWithoutMutation(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*itemcatalog.Template)
	}{
		{name: "anti get", mutate: func(template *itemcatalog.Template) { template.AntiGet = true }},
		{name: "anti drop", mutate: func(template *itemcatalog.Template) { template.AntiDrop = true }},
		{name: "anti give", mutate: func(template *itemcatalog.Template) { template.AntiGive = true }},
		{name: "anti sell", mutate: func(template *itemcatalog.Template) { template.AntiSell = true }},
	}
	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("MoveGuardedStack", 0x01030670+uint32(index), 0x02040670+uint32(index), 1300, 2300, 0, 101, 201)
			owner.Inventory = []inventory.ItemInstance{
				{ID: 6101, Vnum: 27001, Count: 3, Slot: 5},
				{ID: 6102, Vnum: 27001, Count: 4, Slot: 6},
			}
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
			login := "move-guarded-stack-" + string(rune('a'+index))
			issuePeerTicket(t, ticketStore, login, 0x60606070+uint32(index), owner)
			if err := accounts.Save(accountstore.Account{Login: login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed transfer-guarded item-move account: %v", err)
			}
			template := itemcatalog.Template{Vnum: 27001, Name: "Guarded Stack Potion", Stackable: true, MaxCount: 200}
			tc.mutate(&template)
			itemStore := newItemTemplateStore(t, []itemcatalog.Template{template})
			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected transfer-guarded item-move runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x60606070+uint32(index))
			defer closeSessionFlow(t, flow)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
				Source:      itemproto.InventoryPosition(5),
				Destination: itemproto.InventoryPosition(6),
				Count:       0,
			})))
			if err != nil {
				t.Fatalf("unexpected transfer-guarded item-move packet error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected %s item-move stack merge to emit no frames, got %d", tc.name, len(out))
			}
			persisted, err := accounts.Load(login)
			if err != nil {
				t.Fatalf("load transfer-guarded item-move account: %v", err)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("%s item-move stack merge mutated inventory: got %+v want %+v", tc.name, persisted.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("%s item-move stack merge mutated quickslots: got %+v want %+v", tc.name, persisted.Characters[0].Quickslots, owner.Quickslots)
			}
		})
	}
}

func TestGameRuntimeItemMoveRejectsMissingAuthoredStackTemplateWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("MoveMissingTemplate", 0x0103067f, 0x0204067f, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 6121, Vnum: 27001, Count: 3, Slot: 5},
		{ID: 6122, Vnum: 27001, Count: 4, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "move-missing-stack-template", 0x6060607f, owner)
	if err := accounts.Save(accountstore.Account{Login: "move-missing-stack-template", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed missing-template item-move account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 27002, Name: "Other Authored Stack", Stackable: true, MaxCount: 200}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected missing-template item-move runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "move-missing-stack-template", 0x6060607f)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: itemproto.InventoryPosition(6),
		Count:       0,
	})))
	if err != nil {
		t.Fatalf("unexpected missing-template item-move packet error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected missing-template item-move stack merge to emit no frames, got %d", len(out))
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no queued frames after missing-template item-move rejection, got %d", len(queued))
	}
	persisted, err := accounts.Load("move-missing-stack-template")
	if err != nil {
		t.Fatalf("load missing-template item-move account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("missing-template item-move stack merge mutated inventory: got %+v want %+v", persisted.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("missing-template item-move stack merge mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
}

func TestGameRuntimeItemMoveRejectsOverUint8TemplateMaxWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("MoveWideMaxStack", 0x0103068f, 0x0204068f, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 6151, Vnum: 27001, Count: 3, Slot: 5},
		{ID: 6152, Vnum: 27001, Count: 4, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "move-wide-max-stack", 0x6060608f, owner)
	if err := accounts.Save(accountstore.Account{Login: "move-wide-max-stack", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed over-uint8 item-move account: %v", err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("unexpected over-uint8 item-move runtime error: %v", err)
	}
	runtime.itemTemplates[27001] = itemcatalog.Template{Vnum: 27001, Name: "Runtime Wide Max Stack Potion", Stackable: true, MaxCount: 256}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "move-wide-max-stack", 0x6060608f)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: itemproto.InventoryPosition(6),
		Count:       0,
	})))
	if err != nil {
		t.Fatalf("unexpected over-uint8 item-move packet error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected over-uint8 item-move stack merge to emit no frames, got %d", len(out))
	}
	persisted, err := accounts.Load("move-wide-max-stack")
	if err != nil {
		t.Fatalf("load over-uint8 item-move account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("over-uint8 item-move stack merge mutated inventory: got %+v want %+v", persisted.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("over-uint8 item-move stack merge mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
}

func TestGameRuntimeItemMoveRejectsSelectedCharacterRestrictedStackTemplatesWithoutMutation(t *testing.T) {
	cases := []struct {
		name     string
		template itemcatalog.Template
		job      uint8
		raceNum  uint16
		level    uint8
	}{
		{
			name:     "anti warrior",
			template: itemcatalog.Template{Vnum: 27001, Name: "Warrior Restricted Stack Potion", Stackable: true, MaxCount: 200, AntiWarrior: true},
			job:      0, raceNum: 0, level: 1,
		},
		{
			name:     "anti male",
			template: itemcatalog.Template{Vnum: 27001, Name: "Male Restricted Stack Potion", Stackable: true, MaxCount: 200, AntiMale: true},
			job:      0, raceNum: 0, level: 1,
		},
		{
			name:     "min level",
			template: itemcatalog.Template{Vnum: 27001, Name: "Veteran Stack Potion", Stackable: true, MaxCount: 200, MinLevel: 10},
			job:      0, raceNum: 0, level: 5,
		},
	}
	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("MoveRestrictedStack", 0x01030690+uint32(index), 0x02040690+uint32(index), 1300, 2300, tc.raceNum, 101, 201)
			owner.Job = tc.job
			owner.RaceNum = tc.raceNum
			owner.Level = tc.level
			owner.Inventory = []inventory.ItemInstance{
				{ID: 6201, Vnum: 27001, Count: 3, Slot: 5},
				{ID: 6202, Vnum: 27001, Count: 4, Slot: 6},
			}
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
			login := "move-restricted-stack-" + string(rune('a'+index))
			issuePeerTicket(t, ticketStore, login, 0x60606090+uint32(index), owner)
			if err := accounts.Save(accountstore.Account{Login: login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed selected-character-restricted item-move account: %v", err)
			}
			itemStore := newItemTemplateStore(t, []itemcatalog.Template{tc.template})
			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected selected-character-restricted item-move runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x60606090+uint32(index))
			defer closeSessionFlow(t, flow)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
				Source:      itemproto.InventoryPosition(5),
				Destination: itemproto.InventoryPosition(6),
				Count:       0,
			})))
			if err != nil {
				t.Fatalf("unexpected selected-character-restricted item-move packet error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected %s item-move stack merge to emit no frames, got %d", tc.name, len(out))
			}
			persisted, err := accounts.Load(login)
			if err != nil {
				t.Fatalf("load selected-character-restricted item-move account: %v", err)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("%s item-move stack merge mutated inventory: got %+v want %+v", tc.name, persisted.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("%s item-move stack merge mutated quickslots: got %+v want %+v", tc.name, persisted.Characters[0].Quickslots, owner.Quickslots)
			}
		})
	}
}

func TestGameRuntimeItemMovePartialMergePreservesAllTargetItemQuickslots(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("MovePartialMultiQS", 0x0103069f, 0x0204069f, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 6251, Vnum: 27001, Count: 7, Slot: 5},
		{ID: 6252, Vnum: 27001, Count: 8, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 4, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 6, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 7, Type: quickslotproto.TypeSkill, Slot: 6},
	}
	issuePeerTicket(t, ticketStore, "move-partial-multi-qs", 0x6060609f, owner)
	if err := accounts.Save(accountstore.Account{Login: "move-partial-multi-qs", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed partial multi-quickslot item-move account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 27001, Name: "Partial Quickslot Stack Potion", Stackable: true, MaxCount: 10}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected partial multi-quickslot item-move runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "move-partial-multi-qs", 0x6060609f)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: itemproto.InventoryPosition(6),
		Count:       0,
	})))
	if err != nil {
		t.Fatalf("unexpected partial multi-quickslot item-move packet error: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected partial item move to emit only source and target updates, got %d", len(out))
	}
	sourceUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode partial item-move source update: %v", err)
	}
	if sourceUpdate.Position != itemproto.InventoryPosition(5) || sourceUpdate.Count != 5 {
		t.Fatalf("unexpected partial item-move source update: %+v", sourceUpdate)
	}
	targetUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode partial item-move target update: %v", err)
	}
	if targetUpdate.Position != itemproto.InventoryPosition(6) || targetUpdate.Count != 10 {
		t.Fatalf("unexpected partial item-move target update: %+v", targetUpdate)
	}
	persisted, err := accounts.Load("move-partial-multi-qs")
	if err != nil {
		t.Fatalf("load partial multi-quickslot item-move account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{
		{ID: 6251, Vnum: 27001, Count: 5, Slot: 5},
		{ID: 6252, Vnum: 27001, Count: 10, Slot: 6},
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, wantInventory) {
		t.Fatalf("unexpected persisted partial item-move inventory: got %+v want %+v", persisted.Characters[0].Inventory, wantInventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("unexpected persisted partial item-move quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
}

func TestGameRuntimeItemMoveCountOnlyRefreshesCarryTemplateDisplayMetadata(t *testing.T) {
	testCases := []struct {
		name        string
		login       string
		key         uint32
		owner       loginticket.Character
		request     itemproto.ClientMovePacket
		wantUpdates []itemproto.UpdatePacket
		wantSet     *itemproto.SetPacket
	}{
		{
			name:  "zero-count partial merge",
			login: "move-display-attrs-partial",
			key:   0x606060AE,
			owner: func() loginticket.Character {
				owner := peerVisibilityCharacter("MoveAttrsPartial", 0x010306AE, 0x020406AE, 1300, 2300, 0, 101, 201)
				owner.Inventory = []inventory.ItemInstance{
					{ID: 6261, Vnum: 27005, Count: 7, Slot: 5},
					{ID: 6262, Vnum: 27005, Count: 8, Slot: 6},
				}
				return owner
			}(),
			request: itemproto.ClientMovePacket{Source: itemproto.InventoryPosition(5), Destination: itemproto.InventoryPosition(6), Count: 0},
			wantUpdates: []itemproto.UpdatePacket{
				{Position: itemproto.InventoryPosition(5), Count: 5},
				{Position: itemproto.InventoryPosition(6), Count: 10},
			},
		},
		{
			name:  "zero-count full merge",
			login: "move-display-attrs-full",
			key:   0x606060AF,
			owner: func() loginticket.Character {
				owner := peerVisibilityCharacter("MoveAttrsFull", 0x010306AF, 0x020406AF, 1300, 2300, 0, 101, 201)
				owner.Inventory = []inventory.ItemInstance{
					{ID: 6263, Vnum: 27005, Count: 2, Slot: 5},
					{ID: 6264, Vnum: 27005, Count: 8, Slot: 6},
				}
				return owner
			}(),
			request: itemproto.ClientMovePacket{Source: itemproto.InventoryPosition(5), Destination: itemproto.InventoryPosition(6), Count: 0},
			wantUpdates: []itemproto.UpdatePacket{
				{Position: itemproto.InventoryPosition(6), Count: 10},
			},
		},
		{
			name:  "counted partial merge",
			login: "move-attrs-counted",
			key:   0x606060B1,
			owner: func() loginticket.Character {
				owner := peerVisibilityCharacter("MoveAttrsCounted", 0x010306B1, 0x020406B1, 1300, 2300, 0, 101, 201)
				owner.Inventory = []inventory.ItemInstance{
					{ID: 6266, Vnum: 27005, Count: 7, Slot: 5},
					{ID: 6267, Vnum: 27005, Count: 8, Slot: 6},
				}
				return owner
			}(),
			request: itemproto.ClientMovePacket{Source: itemproto.InventoryPosition(5), Destination: itemproto.InventoryPosition(6), Count: 2},
			wantUpdates: []itemproto.UpdatePacket{
				{Position: itemproto.InventoryPosition(5), Count: 5},
				{Position: itemproto.InventoryPosition(6), Count: 10},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			issuePeerTicket(t, ticketStore, tc.login, tc.key, tc.owner)
			if err := accounts.Save(accountstore.Account{Login: tc.login, Empire: tc.owner.Empire, Characters: cloneCharacters([]loginticket.Character{tc.owner})}); err != nil {
				t.Fatalf("seed display-metadata item-move account: %v", err)
			}
			itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
				Vnum:      27005,
				Name:      "Socketed Move Potion",
				Stackable: true,
				MaxCount:  10,
				Sockets:   itemcatalog.SocketValues{11, -22, 33},
				Attributes: itemcatalog.AttributeValues{
					{Type: 4, Value: 55},
					{Type: 9, Value: -7},
				},
			}})
			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected display-metadata item-move runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), tc.login, tc.key)
			defer closeSessionFlow(t, flow)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(tc.request)))
			if err != nil {
				t.Fatalf("unexpected display-metadata item-move packet error: %v", err)
			}
			wantFrames := len(tc.wantUpdates)
			if tc.wantSet != nil {
				wantFrames++
			}
			if tc.name == "zero-count full merge" {
				wantFrames++
			}
			if len(out) != wantFrames {
				t.Fatalf("expected display-metadata item move to emit %d frames, got %d", wantFrames, len(out))
			}

			frameIndex := 0
			if tc.name == "zero-count full merge" {
				del, err := itemproto.DecodeDel(decodeSingleFrame(t, out[frameIndex]))
				if err != nil {
					t.Fatalf("decode display-metadata item-move source delete: %v", err)
				}
				if del.Position != itemproto.InventoryPosition(5) {
					t.Fatalf("unexpected display-metadata item-move source delete: %+v", del)
				}
				frameIndex++
			}

			wantSockets := [itemproto.ItemSocketCount]int32{11, -22, 33}
			wantAttributes := [itemproto.ItemAttributeCount]itemproto.Attribute{{Type: 4, Value: 55}, {Type: 9, Value: -7}}
			for _, wantUpdate := range tc.wantUpdates {
				update, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[frameIndex]))
				if err != nil {
					t.Fatalf("decode display-metadata item-move update: %v", err)
				}
				if update.Position != wantUpdate.Position || update.Count != wantUpdate.Count {
					t.Fatalf("unexpected display-metadata item-move update identity/count: got %+v want %+v", update, wantUpdate)
				}
				if update.Sockets != wantSockets {
					t.Fatalf("expected template-authored item-move update sockets %+v, got %+v", wantSockets, update.Sockets)
				}
				if update.Attributes != wantAttributes {
					t.Fatalf("expected template-authored item-move update attributes %+v, got %+v", wantAttributes, update.Attributes)
				}
				frameIndex++
			}
			if tc.wantSet != nil {
				set, err := itemproto.DecodeSet(decodeSingleFrame(t, out[frameIndex]))
				if err != nil {
					t.Fatalf("decode display-metadata item-move destination set: %v", err)
				}
				if set.Position != tc.wantSet.Position || set.Vnum != tc.wantSet.Vnum || set.Count != tc.wantSet.Count {
					t.Fatalf("unexpected display-metadata item-move set identity/count: got %+v want %+v", set, *tc.wantSet)
				}
				if set.Sockets != wantSockets {
					t.Fatalf("expected template-authored item-move set sockets %+v, got %+v", wantSockets, set.Sockets)
				}
				if set.Attributes != wantAttributes {
					t.Fatalf("expected template-authored item-move set attributes %+v, got %+v", wantAttributes, set.Attributes)
				}
			}
		})
	}
}

func TestGameRuntimeItemMoveFullStackMergeDeletesAllSourceItemQuickslots(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("MoveQuickslotOwner", 0x010306A0, 0x020406A0, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 6301, Vnum: 27001, Count: 3, Slot: 5},
		{ID: 6302, Vnum: 27001, Count: 4, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 1, Type: quickslotproto.TypeCommand, Slot: 5},
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 4, Type: quickslotproto.TypeSkill, Slot: 5},
		{Position: 5, Type: quickslotproto.TypeItem, Slot: 5},
	}
	issuePeerTicket(t, ticketStore, "move-quickslot-owner", 0x606060A0, owner)
	if err := accounts.Save(accountstore.Account{Login: "move-quickslot-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed item-move quickslot owner account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 27001, Name: "Quickslot Stack Potion", Stackable: true, MaxCount: 200}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected item-move quickslot runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "move-quickslot-owner", 0x606060A0)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: itemproto.InventoryPosition(6),
		Count:       0,
	})))
	if err != nil {
		t.Fatalf("unexpected item-move quickslot packet error: %v", err)
	}
	if len(out) != 4 {
		t.Fatalf("expected item-move full merge to emit target update plus all source quickslot deletes, got %d frames", len(out))
	}
	del, err := itemproto.DecodeDel(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode item-move source delete: %v", err)
	}
	if del.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("unexpected item-move source delete: %+v", del)
	}
	update, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode item-move target update: %v", err)
	}
	if update.Position != itemproto.InventoryPosition(6) || update.Count != 7 {
		t.Fatalf("unexpected item-move target update: %+v", update)
	}
	firstQuickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode first item-move source quickslot delete: %v", err)
	}
	if firstQuickslotDel.Position != 2 {
		t.Fatalf("expected first source item quickslot position 2 to be deleted, got %+v", firstQuickslotDel)
	}
	secondQuickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode second item-move source quickslot delete: %v", err)
	}
	if secondQuickslotDel.Position != 5 {
		t.Fatalf("expected second source item quickslot position 5 to be deleted, got %+v", secondQuickslotDel)
	}
	persisted, err := accounts.Load("move-quickslot-owner")
	if err != nil {
		t.Fatalf("load item-move quickslot account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{{ID: 6302, Vnum: 27001, Count: 7, Slot: 6}}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, wantInventory) {
		t.Fatalf("unexpected persisted inventory after item-move full merge: got %+v want %+v", persisted.Characters[0].Inventory, wantInventory)
	}
	wantQuickslots := []loginticket.Quickslot{
		{Position: 1, Type: quickslotproto.TypeCommand, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 4, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, wantQuickslots) {
		t.Fatalf("unexpected persisted quickslots after item-move full merge: got %+v want %+v", persisted.Characters[0].Quickslots, wantQuickslots)
	}
}

func TestGameRuntimeItemMoveEquipRejectsTemplateAntiFlagsWithoutMutation(t *testing.T) {
	cases := []struct {
		name     string
		template itemcatalog.Template
	}{
		{
			name: "anti warrior",
			template: itemcatalog.Template{
				Vnum:        11500,
				Name:        "Warrior-Restricted Test Armor",
				Stackable:   false,
				MaxCount:    1,
				AntiWarrior: true,
				EquipSlot:   inventory.EquipmentSlotBody.String(),
				EquipEffect: &itemcatalog.PointEffect{PointType: 1, PointIndex: 1, PointDelta: 50},
			},
		},
		{
			name: "anti male",
			template: itemcatalog.Template{
				Vnum:        11500,
				Name:        "Male-Restricted Test Armor",
				Stackable:   false,
				MaxCount:    1,
				AntiMale:    true,
				EquipSlot:   inventory.EquipmentSlotBody.String(),
				EquipEffect: &itemcatalog.PointEffect{PointType: 1, PointIndex: 1, PointDelta: 50},
			},
		},
		{
			name: "anti stack",
			template: itemcatalog.Template{
				Vnum:        11500,
				Name:        "Anti-Stack Test Armor",
				Stackable:   false,
				MaxCount:    1,
				AntiStack:   true,
				EquipSlot:   inventory.EquipmentSlotBody.String(),
				EquipEffect: &itemcatalog.PointEffect{PointType: 1, PointIndex: 1, PointDelta: 50},
			},
		},
		{
			name: "anti drop",
			template: itemcatalog.Template{
				Vnum:        11500,
				Name:        "Anti-Drop Test Armor",
				Stackable:   false,
				MaxCount:    1,
				AntiDrop:    true,
				EquipSlot:   inventory.EquipmentSlotBody.String(),
				EquipEffect: &itemcatalog.PointEffect{PointType: 1, PointIndex: 1, PointDelta: 50},
			},
		},
		{
			name: "anti give",
			template: itemcatalog.Template{
				Vnum:        11500,
				Name:        "Anti-Give Test Armor",
				Stackable:   false,
				MaxCount:    1,
				AntiGive:    true,
				EquipSlot:   inventory.EquipmentSlotBody.String(),
				EquipEffect: &itemcatalog.PointEffect{PointType: 1, PointIndex: 1, PointDelta: 50},
			},
		},
		{
			name: "anti sell",
			template: itemcatalog.Template{
				Vnum:        11500,
				Name:        "Anti-Sell Test Armor",
				Stackable:   false,
				MaxCount:    1,
				AntiSell:    true,
				EquipSlot:   inventory.EquipmentSlotBody.String(),
				EquipEffect: &itemcatalog.PointEffect{PointType: 1, PointIndex: 1, PointDelta: 50},
			},
		},
		{
			name: "anti empire b",
			template: itemcatalog.Template{
				Vnum:        11500,
				Name:        "Empire-B Restricted Test Armor",
				Stackable:   false,
				MaxCount:    1,
				AntiEmpireB: true,
				EquipSlot:   inventory.EquipmentSlotBody.String(),
				EquipEffect: &itemcatalog.PointEffect{PointType: 1, PointIndex: 1, PointDelta: 50},
			},
		},
		{
			name: "min level",
			template: itemcatalog.Template{
				Vnum:        11500,
				Name:        "Veteran Test Armor",
				Stackable:   false,
				MaxCount:    1,
				MinLevel:    30,
				EquipSlot:   inventory.EquipmentSlotBody.String(),
				EquipEffect: &itemcatalog.PointEffect{PointType: 1, PointIndex: 1, PointDelta: 50},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
			if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{tc.template}}); err != nil {
				t.Fatalf("seed anti-flag equip template: %v", err)
			}
			owner := peerVisibilityCharacter("AntiEquipOwner", 0x01030251, 0x02040251, 1300, 2300, 0, 101, 201)
			owner.Inventory = []inventory.ItemInstance{{ID: 5101, Vnum: tc.template.Vnum, Count: 1, Slot: 5}}
			owner.Equipment = nil
			owner.Points[1] = 750
			issuePeerTicket(t, ticketStore, "anti-equip-owner", 0x51515151, owner)
			if err := accounts.Save(accountstore.Account{Login: "anti-equip-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed anti-flag equip owner account: %v", err)
			}

			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected anti-flag equip runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "anti-equip-owner", 0x51515151)
			defer closeSessionFlow(t, flow)
			bodyPosition, err := itemproto.EquipmentPosition(0)
			if err != nil {
				t.Fatalf("build body equipment position: %v", err)
			}

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
				Source:      itemproto.InventoryPosition(5),
				Destination: bodyPosition,
			})))
			if err != nil {
				t.Fatalf("unexpected anti-flag equip error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected anti-flag equip to emit no frames, got %d", len(out))
			}
			account, err := accounts.Load("anti-equip-owner")
			if err != nil {
				t.Fatalf("load anti-flag equip owner account: %v", err)
			}
			if len(account.Characters) != 1 {
				t.Fatalf("expected one persisted anti-flag equip owner, got %+v", account)
			}
			if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("anti-flag equip mutated persisted inventory: got %#v want %#v", account.Characters[0].Inventory, owner.Inventory)
			}
			if len(account.Characters[0].Equipment) != 0 {
				t.Fatalf("anti-flag equip mutated persisted equipment: got %#v", account.Characters[0].Equipment)
			}
			if account.Characters[0].Points[1] != owner.Points[1] {
				t.Fatalf("anti-flag equip mutated persisted point: got %d want %d", account.Characters[0].Points[1], owner.Points[1])
			}
		})
	}
}

func TestGameRuntimeItemMoveEquipRejectsAntiFlagWithTemplateText(t *testing.T) {
	cases := []struct {
		name     string
		login    string
		loginKey uint32
		ownerID  uint32
		ownerVID uint32
		itemID   uint64
		template itemcatalog.Template
	}{
		{
			name:     "anti warrior",
			login:    "text-reject-equip",
			loginKey: 0x57575757,
			ownerID:  0x01030257,
			ownerVID: 0x02040257,
			itemID:   5701,
			template: itemcatalog.Template{
				Vnum:            11500,
				Name:            "Class-Locked Test Armor",
				Stackable:       false,
				MaxCount:        1,
				AntiWarrior:     true,
				EquipSlot:       inventory.EquipmentSlotBody.String(),
				EquipRejectText: "Only another class can equip this armor.",
				EquipEffect:     &itemcatalog.PointEffect{PointType: 1, PointIndex: 1, PointDelta: 50},
			},
		},
		{
			name:     "anti empire b",
			login:    "text-reject-empire-equip",
			loginKey: 0x5757575b,
			ownerID:  0x0103025b,
			ownerVID: 0x0204025b,
			itemID:   5703,
			template: itemcatalog.Template{
				Vnum:            11510,
				Name:            "Empire-B Locked Test Armor",
				Stackable:       false,
				MaxCount:        1,
				AntiEmpireB:     true,
				EquipSlot:       inventory.EquipmentSlotBody.String(),
				EquipRejectText: "Your empire cannot equip this armor.",
				EquipEffect:     &itemcatalog.PointEffect{PointType: 1, PointIndex: 1, PointDelta: 50},
			},
		},
		{
			name:     "min level",
			login:    "text-reject-level-equip",
			loginKey: 0x5757575c,
			ownerID:  0x0103025c,
			ownerVID: 0x0204025c,
			itemID:   5704,
			template: itemcatalog.Template{
				Vnum:            11511,
				Name:            "Veteran Locked Test Armor",
				Stackable:       false,
				MaxCount:        1,
				MinLevel:        30,
				EquipSlot:       inventory.EquipmentSlotBody.String(),
				EquipRejectText: "You are not experienced enough to equip this armor.",
				EquipEffect:     &itemcatalog.PointEffect{PointType: 1, PointIndex: 1, PointDelta: 50},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
			if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{tc.template}}); err != nil {
				t.Fatalf("seed template-authored equip rejection text: %v", err)
			}
			owner := peerVisibilityCharacter("TextRejectEquip", tc.ownerID, tc.ownerVID, 1300, 2300, 0, 101, 201)
			owner.Inventory = []inventory.ItemInstance{{ID: tc.itemID, Vnum: tc.template.Vnum, Count: 1, Slot: 5}}
			owner.Equipment = nil
			owner.Points[1] = 750
			issuePeerTicket(t, ticketStore, tc.login, tc.loginKey, owner)
			if err := accounts.Save(accountstore.Account{Login: tc.login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed text-reject equip account: %v", err)
			}

			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected text-reject equip runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), tc.login, tc.loginKey)
			defer closeSessionFlow(t, flow)
			bodyPosition, err := itemproto.EquipmentPosition(0)
			if err != nil {
				t.Fatalf("build body equipment position: %v", err)
			}

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
				Source:      itemproto.InventoryPosition(5),
				Destination: bodyPosition,
			})))
			if err != nil {
				t.Fatalf("unexpected text-reject equip error: %v", err)
			}
			if len(out) != 1 {
				t.Fatalf("expected template-authored equip rejection to emit one info-chat frame, got %d", len(out))
			}
			delivery, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
			if err != nil {
				t.Fatalf("decode template-authored equip rejection info chat: %v", err)
			}
			if delivery.Type != chatproto.ChatTypeInfo || delivery.VID != 0 || delivery.Message != tc.template.EquipRejectText {
				t.Fatalf("unexpected template-authored equip rejection chat: %+v", delivery)
			}
			if queued := flushServerFrames(t, flow); len(queued) != 0 {
				t.Fatalf("expected no queued frames after equip rejection, got %d", len(queued))
			}
			account, err := accounts.Load(tc.login)
			if err != nil {
				t.Fatalf("load text-reject equip account: %v", err)
			}
			if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("text-reject equip mutated persisted inventory: got %#v want %#v", account.Characters[0].Inventory, owner.Inventory)
			}
			if len(account.Characters[0].Equipment) != 0 {
				t.Fatalf("text-reject equip mutated persisted equipment: got %#v", account.Characters[0].Equipment)
			}
			if account.Characters[0].Points[1] != owner.Points[1] {
				t.Fatalf("text-reject equip mutated persisted point: got %d want %d", account.Characters[0].Points[1], owner.Points[1])
			}
		})
	}
}

func TestGameRuntimeItemMoveEquipRejectTextClosesActiveExchangeShellWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	template := itemcatalog.Template{
		Vnum:            11503,
		Name:            "Exchange Class-Locked Test Armor",
		Stackable:       false,
		MaxCount:        1,
		AntiWarrior:     true,
		EquipSlot:       inventory.EquipmentSlotBody.String(),
		EquipRejectText: "Close trade before rejecting this armor.",
	}
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{template}}); err != nil {
		t.Fatalf("seed exchange template-authored equip rejection text: %v", err)
	}
	owner := peerVisibilityCharacter("ExchangeTextRejectEquip", 0x01030259, 0x02040259, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 5703, Vnum: template.Vnum, Count: 1, Slot: 5}}
	owner.Equipment = nil
	peer := peerVisibilityCharacter("ExchangeTextRejectPeer", 0x0103025a, 0x0204025a, 1320, 2320, 0, 101, 201)
	peer.Inventory = []inventory.ItemInstance{{ID: 5704, Vnum: 27001, Count: 2, Slot: 6}}
	issuePeerTicket(t, ticketStore, "exchange-text-reject-equip", 0x59595959, owner)
	issuePeerTicket(t, ticketStore, "exchange-text-reject-peer", 0x5a5a5a5a, peer)
	if err := accounts.Save(accountstore.Account{Login: "exchange-text-reject-equip", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed exchange text-reject equip account: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: "exchange-text-reject-peer", Empire: peer.Empire, Characters: cloneCharacters([]loginticket.Character{peer})}); err != nil {
		t.Fatalf("seed exchange text-reject peer account: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected exchange text-reject equip runtime error: %v", err)
	}
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "exchange-text-reject-equip", 0x59595959)
	defer closeSessionFlow(t, ownerFlow)
	peerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "exchange-text-reject-peer", 0x5a5a5a5a)
	defer closeSessionFlow(t, peerFlow)
	_ = flushServerFrames(t, ownerFlow)
	_ = flushServerFrames(t, peerFlow)

	startOut, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientExchange(itemproto.ClientExchangePacket{Subheader: itemproto.ExchangeSubheaderStart, Arg1: peer.VID})))
	if err != nil {
		t.Fatalf("unexpected equip rejection exchange start error: %v", err)
	}
	if len(startOut) != 1 {
		t.Fatalf("expected equip rejection exchange start to emit one owner frame, got %d", len(startOut))
	}
	assertExchangeStartFrame(t, startOut[0], peer.VID, "equip rejection exchange owner start")
	queuedStart := flushServerFrames(t, peerFlow)
	if len(queuedStart) != 1 {
		t.Fatalf("expected equip rejection peer start frame, got %d", len(queuedStart))
	}
	assertExchangeStartFrame(t, queuedStart[0], owner.VID, "equip rejection exchange peer start")
	bodyPosition, err := itemproto.EquipmentPosition(0)
	if err != nil {
		t.Fatalf("build body equipment position: %v", err)
	}

	out, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{Source: itemproto.InventoryPosition(5), Destination: bodyPosition})))
	if err != nil {
		t.Fatalf("unexpected exchange text-reject equip error: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected exchange equip rejection to emit END plus info-chat frame, got %d", len(out))
	}
	assertExchangeEndFrame(t, out[0], "equip rejection exchange owner close")
	delivery, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode exchange template-authored equip rejection info chat: %v", err)
	}
	if delivery.Type != chatproto.ChatTypeInfo || delivery.VID != 0 || delivery.Message != template.EquipRejectText {
		t.Fatalf("unexpected exchange template-authored equip rejection chat: %+v", delivery)
	}
	queuedClose := flushServerFrames(t, peerFlow)
	if len(queuedClose) != 1 {
		t.Fatalf("expected equip rejection peer to receive one queued END, got %d", len(queuedClose))
	}
	assertExchangeEndFrame(t, queuedClose[0], "equip rejection exchange peer close")

	cancelOut, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientExchange(itemproto.ClientExchangePacket{Subheader: itemproto.ExchangeSubheaderCancel})))
	if err != nil {
		t.Fatalf("unexpected post-equip-rejection exchange cancel error: %v", err)
	}
	if len(cancelOut) != 0 {
		t.Fatalf("expected post-equip-rejection exchange cancel to emit no frames after shell close, got %d", len(cancelOut))
	}
	assertExchangeAccountUnchanged(t, accounts, "exchange-text-reject-equip", owner, "owner exchange equip rejection")
	assertExchangeAccountUnchanged(t, accounts, "exchange-text-reject-peer", peer, "peer exchange equip rejection")
}

func TestGameRuntimeItemMoveEquipReplacesOccupiedWearSlotWithEffectTransition(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	worn := itemcatalog.Template{Vnum: 11520, Name: "Worn Test Armor", Stackable: false, MaxCount: 1, EquipSlot: inventory.EquipmentSlotBody.String(), EquipEffect: &itemcatalog.PointEffect{PointType: 1, PointIndex: 1, PointDelta: 20}}
	carried := itemcatalog.Template{Vnum: 11521, Name: "Carried Test Armor", Stackable: false, MaxCount: 1, EquipSlot: inventory.EquipmentSlotBody.String(), EquipEffect: &itemcatalog.PointEffect{PointType: 1, PointIndex: 1, PointDelta: 50}}
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{worn, carried}}); err != nil {
		t.Fatalf("seed occupied wear equip templates: %v", err)
	}
	owner := peerVisibilityCharacter("OccupiedWearEquip", 0x01030260, 0x02040260, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 5801, Vnum: carried.Vnum, Count: 1, Slot: 5}}
	owner.Equipment = []inventory.ItemInstance{{ID: 5800, Vnum: worn.Vnum, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotBody}}
	owner.Points[1] = 750
	issuePeerTicket(t, ticketStore, "occupied-wear-equip", 0x60606060, owner)
	if err := accounts.Save(accountstore.Account{Login: "occupied-wear-equip", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed occupied wear equip account: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected occupied wear equip runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "occupied-wear-equip", 0x60606060)
	defer closeSessionFlow(t, flow)
	bodyPosition, err := itemproto.EquipmentPosition(0)
	if err != nil {
		t.Fatalf("build body equipment position: %v", err)
	}

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: bodyPosition,
	})))
	if err != nil {
		t.Fatalf("unexpected occupied wear equip error: %v", err)
	}
	if len(out) < 5 {
		t.Fatalf("expected occupied wear swap refresh frames, got %d", len(out))
	}
	sourceSet, err := itemproto.DecodeSet(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode occupied wear swap source set: %v", err)
	}
	if sourceSet.Vnum != worn.Vnum || sourceSet.Count != 1 || sourceSet.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("unexpected occupied wear swap source set: %+v", sourceSet)
	}
	equipSet, err := itemproto.DecodeSet(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode occupied wear swap equipment set: %v", err)
	}
	if equipSet.Vnum != carried.Vnum || equipSet.Count != 1 || equipSet.Position != bodyPosition {
		t.Fatalf("unexpected occupied wear swap equipment set: %+v", equipSet)
	}
	removedPoint, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode occupied wear swap removed point change: %v", err)
	}
	if removedPoint.Type != 1 || removedPoint.Amount != -20 || removedPoint.Value != 730 {
		t.Fatalf("unexpected occupied wear swap removed point change: %+v", removedPoint)
	}
	appliedPoint, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode occupied wear swap applied point change: %v", err)
	}
	if appliedPoint.Type != 1 || appliedPoint.Amount != 50 || appliedPoint.Value != 780 {
		t.Fatalf("unexpected occupied wear swap applied point change: %+v", appliedPoint)
	}
	if _, err := worldproto.DecodeCharacterUpdate(decodeSingleFrame(t, out[4])); err != nil {
		t.Fatalf("decode occupied wear swap character update: %v", err)
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no queued frames after occupied wear swap, got %d", len(queued))
	}
	account, err := accounts.Load("occupied-wear-equip")
	if err != nil {
		t.Fatalf("load occupied wear equip account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{{ID: 5800, Vnum: worn.Vnum, Count: 1, Slot: 5}}
	wantEquipment := []inventory.ItemInstance{{ID: 5801, Vnum: carried.Vnum, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotBody}}
	if !reflect.DeepEqual(account.Characters[0].Inventory, wantInventory) {
		t.Fatalf("occupied wear swap persisted unexpected inventory: got %#v want %#v", account.Characters[0].Inventory, wantInventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Equipment, wantEquipment) {
		t.Fatalf("occupied wear swap persisted unexpected equipment: got %#v want %#v", account.Characters[0].Equipment, wantEquipment)
	}
	if account.Characters[0].Points[1] != 780 {
		t.Fatalf("occupied wear swap persisted unexpected points: got %d want 780", account.Characters[0].Points[1])
	}
}

func TestGameRuntimeSlashEquipReplacesOccupiedWearSlot(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	worn := itemcatalog.Template{Vnum: 11522, Name: "Slash Worn Test Armor", Stackable: false, MaxCount: 1, EquipSlot: inventory.EquipmentSlotBody.String()}
	carried := itemcatalog.Template{Vnum: 11523, Name: "Slash Carried Test Armor", Stackable: false, MaxCount: 1, EquipSlot: inventory.EquipmentSlotBody.String()}
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{worn, carried}}); err != nil {
		t.Fatalf("seed slash occupied wear equip templates: %v", err)
	}
	owner := peerVisibilityCharacter("SlashOccupiedWearEquip", 0x01030261, 0x02040261, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 5803, Vnum: carried.Vnum, Count: 1, Slot: 5}}
	owner.Equipment = []inventory.ItemInstance{{ID: 5802, Vnum: worn.Vnum, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotBody}}
	issuePeerTicket(t, ticketStore, "slash-occupied-wear-equip", 0x61616161, owner)
	if err := accounts.Save(accountstore.Account{Login: "slash-occupied-wear-equip", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed slash occupied wear equip account: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected slash occupied wear equip runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "slash-occupied-wear-equip", 0x61616161)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/equip_item 5 body"})))
	if err != nil {
		t.Fatalf("unexpected slash occupied wear equip error: %v", err)
	}
	if len(out) < 3 {
		t.Fatalf("expected slash occupied wear swap refresh frames, got %d", len(out))
	}
	sourceSet, err := itemproto.DecodeSet(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode slash occupied wear swap source set: %v", err)
	}
	if sourceSet.Vnum != worn.Vnum || sourceSet.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("unexpected slash occupied wear swap source set: %+v", sourceSet)
	}
	equipSet, err := itemproto.DecodeSet(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode slash occupied wear swap equipment set: %v", err)
	}
	bodyPosition, err := itemproto.EquipmentPosition(0)
	if err != nil {
		t.Fatalf("build body equipment position: %v", err)
	}
	if equipSet.Vnum != carried.Vnum || equipSet.Position != bodyPosition {
		t.Fatalf("unexpected slash occupied wear swap equipment set: %+v", equipSet)
	}
	account, err := accounts.Load("slash-occupied-wear-equip")
	if err != nil {
		t.Fatalf("load slash occupied wear equip account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{{ID: 5802, Vnum: worn.Vnum, Count: 1, Slot: 5}}
	wantEquipment := []inventory.ItemInstance{{ID: 5803, Vnum: carried.Vnum, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotBody}}
	if !reflect.DeepEqual(account.Characters[0].Inventory, wantInventory) || !reflect.DeepEqual(account.Characters[0].Equipment, wantEquipment) {
		t.Fatalf("slash occupied wear swap persisted unexpected state: inventory %#v equipment %#v", account.Characters[0].Inventory, account.Characters[0].Equipment)
	}
}

func TestGameRuntimeItemMoveEquipOccupiedReplaceClosesActiveExchangeShell(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	worn := itemcatalog.Template{Vnum: 11524, Name: "Exchange Worn Test Armor", Stackable: false, MaxCount: 1, EquipSlot: inventory.EquipmentSlotBody.String()}
	carried := itemcatalog.Template{Vnum: 11525, Name: "Exchange Carried Test Armor", Stackable: false, MaxCount: 1, EquipSlot: inventory.EquipmentSlotBody.String()}
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{worn, carried}}); err != nil {
		t.Fatalf("seed exchange occupied wear equip templates: %v", err)
	}
	owner := peerVisibilityCharacter("ExchangeOccupiedWearEquip", 0x01030262, 0x02040262, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 5805, Vnum: carried.Vnum, Count: 1, Slot: 5}}
	owner.Equipment = []inventory.ItemInstance{{ID: 5804, Vnum: worn.Vnum, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotBody}}
	peer := peerVisibilityCharacter("ExchangeOccupiedWearPeer", 0x01030263, 0x02040263, 1320, 2320, 0, 101, 201)
	peer.Inventory = []inventory.ItemInstance{{ID: 5806, Vnum: 27001, Count: 2, Slot: 6}}
	issuePeerTicket(t, ticketStore, "ex-occupied-wear-equip", 0x62626262, owner)
	issuePeerTicket(t, ticketStore, "ex-occupied-wear-peer", 0x63636363, peer)
	if err := accounts.Save(accountstore.Account{Login: "ex-occupied-wear-equip", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed exchange occupied wear equip account: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: "ex-occupied-wear-peer", Empire: peer.Empire, Characters: cloneCharacters([]loginticket.Character{peer})}); err != nil {
		t.Fatalf("seed exchange occupied wear peer account: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected exchange occupied wear equip runtime error: %v", err)
	}
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "ex-occupied-wear-equip", 0x62626262)
	defer closeSessionFlow(t, ownerFlow)
	peerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "ex-occupied-wear-peer", 0x63636363)
	defer closeSessionFlow(t, peerFlow)
	_ = flushServerFrames(t, ownerFlow)
	_ = flushServerFrames(t, peerFlow)

	startOut, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientExchange(itemproto.ClientExchangePacket{Subheader: itemproto.ExchangeSubheaderStart, Arg1: peer.VID})))
	if err != nil {
		t.Fatalf("unexpected occupied wear exchange start error: %v", err)
	}
	if len(startOut) != 1 {
		t.Fatalf("expected occupied wear exchange start to emit one owner frame, got %d", len(startOut))
	}
	assertExchangeStartFrame(t, startOut[0], peer.VID, "occupied wear exchange owner start")
	queuedStart := flushServerFrames(t, peerFlow)
	if len(queuedStart) != 1 {
		t.Fatalf("expected occupied wear peer start frame, got %d", len(queuedStart))
	}
	assertExchangeStartFrame(t, queuedStart[0], owner.VID, "occupied wear exchange peer start")
	bodyPosition, err := itemproto.EquipmentPosition(0)
	if err != nil {
		t.Fatalf("build body equipment position: %v", err)
	}

	out, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{Source: itemproto.InventoryPosition(5), Destination: bodyPosition})))
	if err != nil {
		t.Fatalf("unexpected exchange occupied wear equip error: %v", err)
	}
	if len(out) < 4 {
		t.Fatalf("expected exchange occupied wear swap to emit END plus refresh frames, got %d", len(out))
	}
	assertExchangeEndFrame(t, out[0], "occupied wear exchange owner close")
	sourceSet, err := itemproto.DecodeSet(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode exchange occupied wear swap source set: %v", err)
	}
	if sourceSet.Vnum != worn.Vnum || sourceSet.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("unexpected exchange occupied wear swap source set: %+v", sourceSet)
	}
	queuedClose := flushServerFrames(t, peerFlow)
	if len(queuedClose) != 2 {
		t.Fatalf("expected occupied wear peer to receive END plus appearance update, got %d", len(queuedClose))
	}
	assertExchangeEndFrame(t, queuedClose[0], "occupied wear exchange peer close")
	peerUpdate, err := worldproto.DecodeCharacterUpdate(decodeSingleFrame(t, queuedClose[1]))
	if err != nil {
		t.Fatalf("decode occupied wear exchange peer appearance update: %v", err)
	}
	if peerUpdate.VID != owner.VID {
		t.Fatalf("unexpected occupied wear exchange peer appearance update: %+v", peerUpdate)
	}
	account, err := accounts.Load("ex-occupied-wear-equip")
	if err != nil {
		t.Fatalf("load exchange occupied wear equip account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{{ID: 5804, Vnum: worn.Vnum, Count: 1, Slot: 5}}
	wantEquipment := []inventory.ItemInstance{{ID: 5805, Vnum: carried.Vnum, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotBody}}
	if !reflect.DeepEqual(account.Characters[0].Inventory, wantInventory) || !reflect.DeepEqual(account.Characters[0].Equipment, wantEquipment) {
		t.Fatalf("exchange occupied wear swap persisted unexpected owner state: inventory %#v equipment %#v", account.Characters[0].Inventory, account.Characters[0].Equipment)
	}
	assertExchangeAccountUnchanged(t, accounts, "ex-occupied-wear-peer", peer, "peer exchange occupied wear equip")
}

func TestGameRuntimeItemMoveEquipRejectsLockedOccupiedWearSourceWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	worn := itemcatalog.Template{Vnum: 11526, Name: "Locked Worn Test Armor", Stackable: false, MaxCount: 1, EquipSlot: inventory.EquipmentSlotBody.String()}
	carried := itemcatalog.Template{Vnum: 11527, Name: "Locked Carried Test Armor", Stackable: false, MaxCount: 1, EquipSlot: inventory.EquipmentSlotBody.String()}
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{worn, carried}}); err != nil {
		t.Fatalf("seed locked occupied wear equip templates: %v", err)
	}
	owner := peerVisibilityCharacter("LockedOccupiedWearEquip", 0x01030264, 0x02040264, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 5807, Vnum: carried.Vnum, Count: 1, Slot: 5, Locked: true}}
	owner.Equipment = []inventory.ItemInstance{{ID: 5808, Vnum: worn.Vnum, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotBody}}
	issuePeerTicket(t, ticketStore, "locked-occupied-wear-equip", 0x64646464, owner)
	if err := accounts.Save(accountstore.Account{Login: "locked-occupied-wear-equip", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed locked occupied wear equip account: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected locked occupied wear equip runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "locked-occupied-wear-equip", 0x64646464)
	defer closeSessionFlow(t, flow)
	bodyPosition, err := itemproto.EquipmentPosition(0)
	if err != nil {
		t.Fatalf("build body equipment position: %v", err)
	}

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: bodyPosition,
	})))
	if err != nil {
		t.Fatalf("unexpected locked occupied wear equip error: %v", err)
	}
	if len(out) != 1 {
		t.Fatalf("expected locked occupied wear equip to emit one info-chat frame, got %d", len(out))
	}
	delivery, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode locked occupied wear equip info chat: %v", err)
	}
	if delivery.Type != chatproto.ChatTypeInfo || delivery.VID != 0 || delivery.Message != itemEquipOccupiedWearSlotInfoMessage {
		t.Fatalf("unexpected locked occupied wear equip chat: %+v", delivery)
	}
	account, err := accounts.Load("locked-occupied-wear-equip")
	if err != nil {
		t.Fatalf("load locked occupied wear equip account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) || !reflect.DeepEqual(account.Characters[0].Equipment, owner.Equipment) {
		t.Fatalf("locked occupied wear equip mutated persisted state: inventory %#v equipment %#v", account.Characters[0].Inventory, account.Characters[0].Equipment)
	}
}

func TestGameRuntimeItemMoveUnequipRejectTextClosesActiveExchangeShellWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	template := itemcatalog.Template{
		Vnum:              11504,
		Name:              "Exchange Sealed Test Armor",
		Stackable:         false,
		MaxCount:          1,
		EquipSlot:         inventory.EquipmentSlotBody.String(),
		Irremovable:       true,
		UnequipRejectText: "Close trade before rejecting this unequip.",
	}
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{template}}); err != nil {
		t.Fatalf("seed exchange template-authored unequip rejection text: %v", err)
	}
	owner := peerVisibilityCharacter("ExchangeTextRejectUnequip", 0x0103025b, 0x0204025b, 1300, 2300, 0, 101, 201)
	owner.Inventory = nil
	owner.Equipment = []inventory.ItemInstance{{ID: 5705, Vnum: template.Vnum, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotBody}}
	peer := peerVisibilityCharacter("ExchangeTextRejectUnequipPeer", 0x0103025c, 0x0204025c, 1320, 2320, 0, 101, 201)
	peer.Inventory = []inventory.ItemInstance{{ID: 5706, Vnum: 27001, Count: 2, Slot: 6}}
	ownerLogin := "ex-reject-unequip"
	peerLogin := "ex-reject-un-peer"
	issuePeerTicket(t, ticketStore, ownerLogin, 0x5b5b5b5b, owner)
	issuePeerTicket(t, ticketStore, peerLogin, 0x5c5c5c5c, peer)
	if err := accounts.Save(accountstore.Account{Login: ownerLogin, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed exchange text-reject unequip account: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: peerLogin, Empire: peer.Empire, Characters: cloneCharacters([]loginticket.Character{peer})}); err != nil {
		t.Fatalf("seed exchange text-reject unequip peer account: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected exchange text-reject unequip runtime error: %v", err)
	}
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), ownerLogin, 0x5b5b5b5b)
	defer closeSessionFlow(t, ownerFlow)
	peerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), peerLogin, 0x5c5c5c5c)
	defer closeSessionFlow(t, peerFlow)
	_ = flushServerFrames(t, ownerFlow)
	_ = flushServerFrames(t, peerFlow)

	startOut, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientExchange(itemproto.ClientExchangePacket{Subheader: itemproto.ExchangeSubheaderStart, Arg1: peer.VID})))
	if err != nil {
		t.Fatalf("unexpected unequip rejection exchange start error: %v", err)
	}
	if len(startOut) != 1 {
		t.Fatalf("expected unequip rejection exchange start to emit one owner frame, got %d", len(startOut))
	}
	assertExchangeStartFrame(t, startOut[0], peer.VID, "unequip rejection exchange owner start")
	queuedStart := flushServerFrames(t, peerFlow)
	if len(queuedStart) != 1 {
		t.Fatalf("expected unequip rejection peer start frame, got %d", len(queuedStart))
	}
	assertExchangeStartFrame(t, queuedStart[0], owner.VID, "unequip rejection exchange peer start")
	bodyPosition, err := itemproto.EquipmentPosition(0)
	if err != nil {
		t.Fatalf("build body equipment position: %v", err)
	}

	out, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{Source: bodyPosition, Destination: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected exchange text-reject unequip error: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected exchange unequip rejection to emit END plus info-chat frame, got %d", len(out))
	}
	assertExchangeEndFrame(t, out[0], "unequip rejection exchange owner close")
	delivery, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode exchange template-authored unequip rejection info chat: %v", err)
	}
	if delivery.Type != chatproto.ChatTypeInfo || delivery.VID != 0 || delivery.Message != template.UnequipRejectText {
		t.Fatalf("unexpected exchange template-authored unequip rejection chat: %+v", delivery)
	}
	queuedClose := flushServerFrames(t, peerFlow)
	if len(queuedClose) != 1 {
		t.Fatalf("expected unequip rejection peer to receive one queued END, got %d", len(queuedClose))
	}
	assertExchangeEndFrame(t, queuedClose[0], "unequip rejection exchange peer close")

	cancelOut, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientExchange(itemproto.ClientExchangePacket{Subheader: itemproto.ExchangeSubheaderCancel})))
	if err != nil {
		t.Fatalf("unexpected post-unequip-rejection exchange cancel error: %v", err)
	}
	if len(cancelOut) != 0 {
		t.Fatalf("expected post-unequip-rejection exchange cancel to emit no frames after shell close, got %d", len(cancelOut))
	}
	assertExchangeAccountUnchanged(t, accounts, ownerLogin, owner, "owner exchange unequip rejection")
	assertExchangeAccountUnchanged(t, accounts, peerLogin, peer, "peer exchange unequip rejection")
}

func TestGameRuntimeSlashEquipRejectsAntiFlagWithTemplateText(t *testing.T) {
	cases := []struct {
		name     string
		login    string
		loginKey uint32
		ownerID  uint32
		ownerVID uint32
		itemID   uint64
		template itemcatalog.Template
	}{
		{
			name:     "anti warrior",
			login:    "slash-text-reject-equip",
			loginKey: 0x58585858,
			ownerID:  0x01030258,
			ownerVID: 0x02040258,
			itemID:   5702,
			template: itemcatalog.Template{
				Vnum:            11502,
				Name:            "Slash Class-Locked Test Armor",
				Stackable:       false,
				MaxCount:        1,
				AntiWarrior:     true,
				EquipSlot:       inventory.EquipmentSlotBody.String(),
				EquipRejectText: "Slash equip rejection text.",
			},
		},
		{
			name:     "anti empire b",
			login:    "slash-text-reject-empire-equip",
			loginKey: 0x5858585b,
			ownerID:  0x0103025d,
			ownerVID: 0x0204025d,
			itemID:   5705,
			template: itemcatalog.Template{
				Vnum:            11512,
				Name:            "Slash Empire-B Locked Test Armor",
				Stackable:       false,
				MaxCount:        1,
				AntiEmpireB:     true,
				EquipSlot:       inventory.EquipmentSlotBody.String(),
				EquipRejectText: "Slash empire equip rejection text.",
			},
		},
		{
			name:     "min level",
			login:    "slash-text-reject-level-equip",
			loginKey: 0x5858585c,
			ownerID:  0x0103025e,
			ownerVID: 0x0204025e,
			itemID:   5706,
			template: itemcatalog.Template{
				Vnum:            11513,
				Name:            "Slash Veteran Locked Test Armor",
				Stackable:       false,
				MaxCount:        1,
				MinLevel:        30,
				EquipSlot:       inventory.EquipmentSlotBody.String(),
				EquipRejectText: "Slash min-level equip rejection text.",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
			if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{tc.template}}); err != nil {
				t.Fatalf("seed slash template-authored equip rejection text: %v", err)
			}
			owner := peerVisibilityCharacter("SlashTextRejectEquip", tc.ownerID, tc.ownerVID, 1300, 2300, 0, 101, 201)
			owner.Inventory = []inventory.ItemInstance{{ID: tc.itemID, Vnum: tc.template.Vnum, Count: 1, Slot: 5}}
			owner.Equipment = nil
			issuePeerTicket(t, ticketStore, tc.login, tc.loginKey, owner)
			if err := accounts.Save(accountstore.Account{Login: tc.login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed slash text-reject equip account: %v", err)
			}

			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected slash text-reject equip runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), tc.login, tc.loginKey)
			defer closeSessionFlow(t, flow)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/equip_item 5 body"})))
			if err != nil {
				t.Fatalf("unexpected slash text-reject equip error: %v", err)
			}
			if len(out) != 1 {
				t.Fatalf("expected slash template-authored equip rejection to emit one info-chat frame, got %d", len(out))
			}
			delivery, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
			if err != nil {
				t.Fatalf("decode slash template-authored equip rejection info chat: %v", err)
			}
			if delivery.Type != chatproto.ChatTypeInfo || delivery.VID != 0 || delivery.Message != tc.template.EquipRejectText {
				t.Fatalf("unexpected slash template-authored equip rejection chat: %+v", delivery)
			}
			account, err := accounts.Load(tc.login)
			if err != nil {
				t.Fatalf("load slash text-reject equip account: %v", err)
			}
			if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("slash text-reject equip mutated persisted inventory: got %#v want %#v", account.Characters[0].Inventory, owner.Inventory)
			}
			if len(account.Characters[0].Equipment) != 0 {
				t.Fatalf("slash text-reject equip mutated persisted equipment: got %#v", account.Characters[0].Equipment)
			}
		})
	}
}

func TestGameRuntimeItemMoveEquipRejectsPointOverflowWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	template := itemcatalog.Template{
		Vnum:        11500,
		Name:        "Overflowing Test Armor",
		Stackable:   false,
		MaxCount:    1,
		EquipSlot:   inventory.EquipmentSlotBody.String(),
		EquipEffect: &itemcatalog.PointEffect{PointType: 1, PointIndex: 1, PointDelta: 50},
	}
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{template}}); err != nil {
		t.Fatalf("seed overflowing equip template: %v", err)
	}
	owner := peerVisibilityCharacter("OverflowEquipOwner", 0x01030254, 0x02040254, 1300, 2300, 2, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 5401, Vnum: template.Vnum, Count: 1, Slot: 5}}
	owner.Equipment = nil
	owner.Points[1] = 1<<31 - 5
	issuePeerTicket(t, ticketStore, "overflow-equip-owner", 0x54545454, owner)
	if err := accounts.Save(accountstore.Account{Login: "overflow-equip-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed overflowing equip owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected overflowing equip runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "overflow-equip-owner", 0x54545454)
	defer closeSessionFlow(t, flow)
	bodyPosition, err := itemproto.EquipmentPosition(0)
	if err != nil {
		t.Fatalf("build body equipment position: %v", err)
	}

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: bodyPosition,
	})))
	if err != nil {
		t.Fatalf("unexpected overflowing equip error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected overflowing equip to emit no frames, got %d", len(out))
	}
	account, err := accounts.Load("overflow-equip-owner")
	if err != nil {
		t.Fatalf("load overflowing equip owner account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("overflowing equip mutated persisted inventory: got %#v want %#v", account.Characters[0].Inventory, owner.Inventory)
	}
	if len(account.Characters[0].Equipment) != 0 {
		t.Fatalf("overflowing equip mutated persisted equipment: got %#v", account.Characters[0].Equipment)
	}
	if account.Characters[0].Points[1] != owner.Points[1] {
		t.Fatalf("overflowing equip mutated persisted point: got %d want %d", account.Characters[0].Points[1], owner.Points[1])
	}
}

func TestGameRuntimeItemMoveEquipRejectsOverTemplateMaxSourceWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	template := itemcatalog.Template{
		Vnum:        11500,
		Name:        "Count-Bounded Test Armor",
		Stackable:   false,
		MaxCount:    1,
		EquipSlot:   inventory.EquipmentSlotBody.String(),
		EquipEffect: &itemcatalog.PointEffect{PointType: 1, PointIndex: 1, PointDelta: 50},
	}
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{template}}); err != nil {
		t.Fatalf("seed count-bounded equip template: %v", err)
	}
	owner := peerVisibilityCharacter("OverMaxEquipOwner", 0x01030255, 0x02040255, 1300, 2300, 2, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 5501, Vnum: template.Vnum, Count: 2, Slot: 5}}
	owner.Equipment = nil
	owner.Points[1] = 750
	issuePeerTicket(t, ticketStore, "over-max-equip-owner", 0x55555555, owner)
	if err := accounts.Save(accountstore.Account{Login: "over-max-equip-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed over-max equip owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected over-max equip runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "over-max-equip-owner", 0x55555555)
	defer closeSessionFlow(t, flow)
	bodyPosition, err := itemproto.EquipmentPosition(0)
	if err != nil {
		t.Fatalf("build body equipment position: %v", err)
	}

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: bodyPosition,
	})))
	if err != nil {
		t.Fatalf("unexpected over-max equip error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected over-max equip to emit no frames, got %d", len(out))
	}
	account, err := accounts.Load("over-max-equip-owner")
	if err != nil {
		t.Fatalf("load over-max equip owner account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("over-max equip mutated persisted inventory: got %#v want %#v", account.Characters[0].Inventory, owner.Inventory)
	}
	if len(account.Characters[0].Equipment) != 0 {
		t.Fatalf("over-max equip mutated persisted equipment: got %#v", account.Characters[0].Equipment)
	}
	if account.Characters[0].Points[1] != owner.Points[1] {
		t.Fatalf("over-max equip mutated persisted point: got %d want %d", account.Characters[0].Points[1], owner.Points[1])
	}
}

func TestGameRuntimeItemMoveUnequipRejectsOverTemplateMaxSourceWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	template := itemcatalog.Template{
		Vnum:        11500,
		Name:        "Count-Bounded Test Armor",
		Stackable:   false,
		MaxCount:    1,
		EquipSlot:   inventory.EquipmentSlotBody.String(),
		EquipEffect: &itemcatalog.PointEffect{PointType: 1, PointIndex: 1, PointDelta: 50},
	}
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{template}}); err != nil {
		t.Fatalf("seed count-bounded unequip template: %v", err)
	}
	owner := peerVisibilityCharacter("OverMaxUnequipOwner", 0x01030256, 0x02040256, 1300, 2300, 2, 101, 201)
	owner.Inventory = nil
	owner.Equipment = []inventory.ItemInstance{{ID: 5601, Vnum: template.Vnum, Count: 2, Equipped: true, EquipSlot: inventory.EquipmentSlotBody}}
	owner.Points[1] = 750
	issuePeerTicket(t, ticketStore, "over-max-unequip-owner", 0x56565656, owner)
	if err := accounts.Save(accountstore.Account{Login: "over-max-unequip-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed over-max unequip owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected over-max unequip runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "over-max-unequip-owner", 0x56565656)
	defer closeSessionFlow(t, flow)
	bodyPosition, err := itemproto.EquipmentPosition(0)
	if err != nil {
		t.Fatalf("build body equipment position: %v", err)
	}

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      bodyPosition,
		Destination: itemproto.InventoryPosition(5),
	})))
	if err != nil {
		t.Fatalf("unexpected over-max unequip error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected over-max unequip to emit no frames, got %d", len(out))
	}
	account, err := accounts.Load("over-max-unequip-owner")
	if err != nil {
		t.Fatalf("load over-max unequip owner account: %v", err)
	}
	if len(account.Characters[0].Inventory) != 0 {
		t.Fatalf("over-max unequip mutated persisted inventory: got %#v", account.Characters[0].Inventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Equipment, owner.Equipment) {
		t.Fatalf("over-max unequip mutated persisted equipment: got %#v want %#v", account.Characters[0].Equipment, owner.Equipment)
	}
	if account.Characters[0].Points[1] != owner.Points[1] {
		t.Fatalf("over-max unequip mutated persisted point: got %d want %d", account.Characters[0].Points[1], owner.Points[1])
	}
}

func TestGameRuntimeItemMoveEquipRejectsMissingTemplateWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{{
		Vnum:      11501,
		Name:      "Unrelated Test Armor",
		Stackable: false,
		MaxCount:  1,
		EquipSlot: inventory.EquipmentSlotBody.String(),
	}}}); err != nil {
		t.Fatalf("seed unrelated equip template: %v", err)
	}
	owner := peerVisibilityCharacter("MissingEquipOwner", 0x01030253, 0x02040253, 1300, 2300, 2, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 5301, Vnum: 11500, Count: 1, Slot: 5}}
	owner.Equipment = nil
	owner.Points[1] = 750
	issuePeerTicket(t, ticketStore, "missing-equip-owner", 0x53535353, owner)
	if err := accounts.Save(accountstore.Account{Login: "missing-equip-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed missing-template equip owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected missing-template equip runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "missing-equip-owner", 0x53535353)
	defer closeSessionFlow(t, flow)
	bodyPosition, err := itemproto.EquipmentPosition(0)
	if err != nil {
		t.Fatalf("build body equipment position: %v", err)
	}

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: bodyPosition,
	})))
	if err != nil {
		t.Fatalf("unexpected missing-template equip error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected missing-template equip to emit no frames, got %d", len(out))
	}
	account, err := accounts.Load("missing-equip-owner")
	if err != nil {
		t.Fatalf("load missing-template equip owner account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("missing-template equip mutated persisted inventory: got %#v want %#v", account.Characters[0].Inventory, owner.Inventory)
	}
	if len(account.Characters[0].Equipment) != 0 {
		t.Fatalf("missing-template equip mutated persisted equipment: got %#v", account.Characters[0].Equipment)
	}
	if account.Characters[0].Points[1] != owner.Points[1] {
		t.Fatalf("missing-template equip mutated persisted point: got %d want %d", account.Characters[0].Points[1], owner.Points[1])
	}
}

func TestGameRuntimeItemMoveEquipRejectsMismatchedTemplateVnumWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{{
		Vnum:      11501,
		Name:      "Mismatched Test Armor",
		Stackable: false,
		MaxCount:  1,
		EquipSlot: inventory.EquipmentSlotBody.String(),
	}}}); err != nil {
		t.Fatalf("seed mismatched equip template: %v", err)
	}
	owner := peerVisibilityCharacter("MismatchedEquipOwner", 0x01030254, 0x02040254, 1300, 2300, 2, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 5401, Vnum: 11500, Count: 1, Slot: 5}}
	owner.Equipment = nil
	owner.Points[1] = 750
	issuePeerTicket(t, ticketStore, "mismatched-equip-owner", 0x54535353, owner)
	if err := accounts.Save(accountstore.Account{Login: "mismatched-equip-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed mismatched-template equip owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected mismatched-template equip runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "mismatched-equip-owner", 0x54535353)
	defer closeSessionFlow(t, flow)
	bodyPosition, err := itemproto.EquipmentPosition(0)
	if err != nil {
		t.Fatalf("build body equipment position: %v", err)
	}

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: bodyPosition,
	})))
	if err != nil {
		t.Fatalf("unexpected mismatched-template equip error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected mismatched-template equip to emit no frames, got %d", len(out))
	}
	account, err := accounts.Load("mismatched-equip-owner")
	if err != nil {
		t.Fatalf("load mismatched-template equip owner account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("mismatched-template equip mutated persisted inventory: got %#v want %#v", account.Characters[0].Inventory, owner.Inventory)
	}
	if len(account.Characters[0].Equipment) != 0 {
		t.Fatalf("mismatched-template equip mutated persisted equipment: got %#v", account.Characters[0].Equipment)
	}
	if account.Characters[0].Points[1] != owner.Points[1] {
		t.Fatalf("mismatched-template equip mutated persisted point: got %d want %d", account.Characters[0].Points[1], owner.Points[1])
	}
}

func TestGameRuntimeItemMoveEquipAppliesTemplateEffectWhenAllowed(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	template := itemcatalog.Template{
		Vnum:        11500,
		Name:        "Allowed Test Armor",
		Stackable:   false,
		MaxCount:    1,
		EquipSlot:   inventory.EquipmentSlotBody.String(),
		EquipEffect: &itemcatalog.PointEffect{PointType: 1, PointIndex: 1, PointDelta: 50},
	}
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{template}}); err != nil {
		t.Fatalf("seed allowed equip template: %v", err)
	}
	owner := peerVisibilityCharacter("AllowedEquipOwner", 0x01030252, 0x02040252, 1300, 2300, 2, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 5201, Vnum: template.Vnum, Count: 1, Slot: 5}}
	owner.Equipment = nil
	owner.Points[1] = 750
	issuePeerTicket(t, ticketStore, "allowed-equip-owner", 0x52525252, owner)
	if err := accounts.Save(accountstore.Account{Login: "allowed-equip-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed allowed equip owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected allowed equip runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "allowed-equip-owner", 0x52525252)
	defer closeSessionFlow(t, flow)
	bodyPosition, err := itemproto.EquipmentPosition(0)
	if err != nil {
		t.Fatalf("build body equipment position: %v", err)
	}

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: bodyPosition,
	})))
	if err != nil {
		t.Fatalf("unexpected allowed equip error: %v", err)
	}
	if len(out) < 4 {
		t.Fatalf("expected allowed equip refresh frames, got %d", len(out))
	}
	pointChange, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode allowed equip point change: %v", err)
	}
	if pointChange.Type != 1 || pointChange.Amount != 50 || pointChange.Value != 800 {
		t.Fatalf("unexpected allowed equip point change: %+v", pointChange)
	}
	account, err := accounts.Load("allowed-equip-owner")
	if err != nil {
		t.Fatalf("load allowed equip owner account: %v", err)
	}
	if len(account.Characters) != 1 {
		t.Fatalf("expected one persisted allowed equip owner, got %+v", account)
	}
	if len(account.Characters[0].Inventory) != 0 {
		t.Fatalf("expected allowed equip to remove carried item, got %#v", account.Characters[0].Inventory)
	}
	if len(account.Characters[0].Equipment) != 1 || account.Characters[0].Equipment[0].Vnum != template.Vnum || account.Characters[0].Equipment[0].EquipSlot != inventory.EquipmentSlotBody {
		t.Fatalf("expected allowed equip to persist worn item, got %#v", account.Characters[0].Equipment)
	}
	if account.Characters[0].Points[1] != 800 {
		t.Fatalf("expected allowed equip to persist point effect, got %d", account.Characters[0].Points[1])
	}
}

func TestGameRuntimeItemUseToItemRejectsLockedStacksWithoutMutation(t *testing.T) {
	cases := []struct {
		name      string
		inventory []inventory.ItemInstance
	}{
		{
			name: "locked source",
			inventory: []inventory.ItemInstance{
				{ID: 1201, Vnum: 27001, Count: 2, Slot: 5, Locked: true},
				{ID: 1202, Vnum: 27001, Count: 3, Slot: 6},
			},
		},
		{
			name: "locked target",
			inventory: []inventory.ItemInstance{
				{ID: 1201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 1202, Vnum: 27001, Count: 3, Slot: 6, Locked: true},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
			if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{{
				Vnum:      27001,
				Name:      "Small Red Potion",
				Stackable: true,
				MaxCount:  200,
			}}}); err != nil {
				t.Fatalf("seed item template: %v", err)
			}
			owner := peerVisibilityCharacter("UseToItemLocked", 0x01030211, 0x02040211, 1300, 2300, 0, 101, 201)
			owner.Inventory = tc.inventory
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: 1, Slot: 5}}
			issuePeerTicket(t, ticketStore, "use-to-item-locked", 0x61616161, owner)
			if err := accounts.Save(accountstore.Account{Login: "use-to-item-locked", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed locked use-to-item owner account: %v", err)
			}

			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected locked use-to-item runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "use-to-item-locked", 0x61616161)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{
				Source: itemproto.InventoryPosition(5),
				Target: itemproto.InventoryPosition(6),
			})))
			if err != nil {
				t.Fatalf("unexpected locked use-to-item error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected locked use-to-item to emit no frames, got %d", len(out))
			}
			account, err := accounts.Load("use-to-item-locked")
			if err != nil {
				t.Fatalf("load locked use-to-item owner account: %v", err)
			}
			if len(account.Characters) != 1 {
				t.Fatalf("expected one persisted locked use-to-item owner, got %+v", account)
			}
			if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("locked use-to-item mutated persisted inventory: got %#v want %#v", account.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("locked use-to-item mutated persisted quickslots: got %#v want %#v", account.Characters[0].Quickslots, owner.Quickslots)
			}
		})
	}
}

func TestGameRuntimeItemUseToItemRejectsTemplateGuardEdgesWithoutMutation(t *testing.T) {
	cases := []struct {
		name      string
		template  itemcatalog.Template
		inventory []inventory.ItemInstance
	}{
		{
			name:     "non-stackable template",
			template: itemcatalog.Template{Vnum: 27001, Name: "Practice Relic", Stackable: false, MaxCount: 1},
			inventory: []inventory.ItemInstance{
				{ID: 1301, Vnum: 27001, Count: 1, Slot: 5},
				{ID: 1302, Vnum: 27001, Count: 1, Slot: 6},
			},
		},
		{
			name:     "anti-stack template",
			template: itemcatalog.Template{Vnum: 27001, Name: "Bound Practice Potion", Stackable: true, MaxCount: 200, AntiStack: true},
			inventory: []inventory.ItemInstance{
				{ID: 1301, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 1302, Vnum: 27001, Count: 3, Slot: 6},
			},
		},
		{
			name:     "anti-drop template",
			template: itemcatalog.Template{Vnum: 27001, Name: "Undroppable Practice Potion", Stackable: true, MaxCount: 200, AntiDrop: true},
			inventory: []inventory.ItemInstance{
				{ID: 1301, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 1302, Vnum: 27001, Count: 3, Slot: 6},
			},
		},
		{
			name:     "anti-give template",
			template: itemcatalog.Template{Vnum: 27001, Name: "Soulbound Practice Potion", Stackable: true, MaxCount: 200, AntiGive: true},
			inventory: []inventory.ItemInstance{
				{ID: 1301, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 1302, Vnum: 27001, Count: 3, Slot: 6},
			},
		},
		{
			name:     "anti-sell template",
			template: itemcatalog.Template{Vnum: 27001, Name: "Unsellable Practice Potion", Stackable: true, MaxCount: 200, AntiSell: true},
			inventory: []inventory.ItemInstance{
				{ID: 1301, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 1302, Vnum: 27001, Count: 3, Slot: 6},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
			if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{tc.template}}); err != nil {
				t.Fatalf("seed guarded item template: %v", err)
			}
			owner := peerVisibilityCharacter("UseToItemGuard", 0x01030212, 0x02040212, 1300, 2300, 0, 101, 201)
			owner.Inventory = tc.inventory
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: 1, Slot: 5}}
			issuePeerTicket(t, ticketStore, "use-to-item-guard", 0x62626262, owner)
			if err := accounts.Save(accountstore.Account{Login: "use-to-item-guard", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed guarded use-to-item owner account: %v", err)
			}

			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected guarded use-to-item runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "use-to-item-guard", 0x62626262)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{
				Source: itemproto.InventoryPosition(5),
				Target: itemproto.InventoryPosition(6),
			})))
			if err != nil {
				t.Fatalf("unexpected guarded use-to-item error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected guarded use-to-item to emit no frames, got %d", len(out))
			}
			account, err := accounts.Load("use-to-item-guard")
			if err != nil {
				t.Fatalf("load guarded use-to-item owner account: %v", err)
			}
			if len(account.Characters) != 1 {
				t.Fatalf("expected one persisted guarded use-to-item owner, got %+v", account)
			}
			if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("guarded use-to-item mutated persisted inventory: got %#v want %#v", account.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("guarded use-to-item mutated persisted quickslots: got %#v want %#v", account.Characters[0].Quickslots, owner.Quickslots)
			}
		})
	}
}

func TestGameRuntimeItemUseToItemPartialMergePreservesSourceQuickslot(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Small Red Potion",
		Stackable: true,
		MaxCount:  10,
	}}}); err != nil {
		t.Fatalf("seed partial use-to-item template: %v", err)
	}
	owner := peerVisibilityCharacter("UseToItemPartial", 0x01030213, 0x02040213, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 1401, Vnum: 27001, Count: 7, Slot: 5},
		{ID: 1402, Vnum: 27001, Count: 8, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
		{Position: 4, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 6, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 7, Type: quickslotproto.TypeCommand, Slot: 6},
	}
	issuePeerTicket(t, ticketStore, "use-to-item-partial", 0x63636363, owner)
	if err := accounts.Save(accountstore.Account{Login: "use-to-item-partial", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed partial use-to-item owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected partial use-to-item runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "use-to-item-partial", 0x63636363)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{
		Source: itemproto.InventoryPosition(5),
		Target: itemproto.InventoryPosition(6),
	})))
	if err != nil {
		t.Fatalf("unexpected partial use-to-item error: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected partial use-to-item to emit source and target item updates only, got %d", len(out))
	}
	sourceUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode partial use-to-item source update: %v", err)
	}
	if sourceUpdate.Position != itemproto.InventoryPosition(5) || sourceUpdate.Count != 5 {
		t.Fatalf("unexpected partial use-to-item source update: %+v", sourceUpdate)
	}
	targetUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode partial use-to-item target update: %v", err)
	}
	if targetUpdate.Position != itemproto.InventoryPosition(6) || targetUpdate.Count != 10 {
		t.Fatalf("unexpected partial use-to-item target update: %+v", targetUpdate)
	}
	account, err := accounts.Load("use-to-item-partial")
	if err != nil {
		t.Fatalf("load persisted partial use-to-item owner account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{{ID: 1401, Vnum: 27001, Count: 5, Slot: 5}, {ID: 1402, Vnum: 27001, Count: 10, Slot: 6}}
	if !reflect.DeepEqual(account.Characters[0].Inventory, wantInventory) {
		t.Fatalf("partial use-to-item persisted inventory mismatch: got %#v want %#v", account.Characters[0].Inventory, wantInventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("partial use-to-item should preserve source item quickslots, got %#v want %#v", account.Characters[0].Quickslots, owner.Quickslots)
	}
}

func TestGameRuntimeItemUseToItemPartialMergeRefreshCarriesTemplateDisplayMetadata(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{{
		Vnum:      27005,
		Name:      "Socketed Drag Potion",
		Stackable: true,
		MaxCount:  10,
		Sockets:   itemcatalog.SocketValues{11, -22, 33},
		Attributes: itemcatalog.AttributeValues{
			{Type: 4, Value: 55},
			{Type: 9, Value: -7},
		},
	}}}); err != nil {
		t.Fatalf("seed display-metadata use-to-item template: %v", err)
	}
	owner := peerVisibilityCharacter("UseToItemAttrs", 0x01030214, 0x02040214, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 1411, Vnum: 27005, Count: 7, Slot: 5},
		{ID: 1412, Vnum: 27005, Count: 8, Slot: 6},
	}
	issuePeerTicket(t, ticketStore, "use-to-item-attrs", 0x63636364, owner)
	if err := accounts.Save(accountstore.Account{Login: "use-to-item-attrs", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed display-metadata use-to-item owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected display-metadata use-to-item runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "use-to-item-attrs", 0x63636364)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{
		Source: itemproto.InventoryPosition(5),
		Target: itemproto.InventoryPosition(6),
	})))
	if err != nil {
		t.Fatalf("unexpected display-metadata use-to-item error: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected display-metadata use-to-item to emit source and target item updates only, got %d", len(out))
	}
	sourceUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode display-metadata use-to-item source update: %v", err)
	}
	if sourceUpdate.Position != itemproto.InventoryPosition(5) || sourceUpdate.Count != 5 {
		t.Fatalf("unexpected display-metadata use-to-item source update: %+v", sourceUpdate)
	}
	targetUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode display-metadata use-to-item target update: %v", err)
	}
	if targetUpdate.Position != itemproto.InventoryPosition(6) || targetUpdate.Count != 10 {
		t.Fatalf("unexpected display-metadata use-to-item target update: %+v", targetUpdate)
	}
	wantSockets := [itemproto.ItemSocketCount]int32{11, -22, 33}
	if sourceUpdate.Sockets != wantSockets || targetUpdate.Sockets != wantSockets {
		t.Fatalf("expected template-authored use-to-item update sockets %+v, got source %+v target %+v", wantSockets, sourceUpdate.Sockets, targetUpdate.Sockets)
	}
	wantAttributes := [itemproto.ItemAttributeCount]itemproto.Attribute{{Type: 4, Value: 55}, {Type: 9, Value: -7}}
	if sourceUpdate.Attributes != wantAttributes || targetUpdate.Attributes != wantAttributes {
		t.Fatalf("expected template-authored use-to-item update attributes %+v, got source %+v target %+v", wantAttributes, sourceUpdate.Attributes, targetUpdate.Attributes)
	}
}

func TestGameRuntimeItemMoveCompatibleMergeRejectsMissingAuthoredTemplateWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{{
		Vnum:      27002,
		Name:      "Unrelated Small Blue Potion",
		Stackable: true,
		MaxCount:  200,
	}}}); err != nil {
		t.Fatalf("seed unrelated item-move template: %v", err)
	}
	owner := peerVisibilityCharacter("ItemMoveMissingTemplate", 0x0103021a, 0x0204021a, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 1801, Vnum: 27001, Count: 3, Slot: 5},
		{ID: 1802, Vnum: 27001, Count: 2, Slot: 8},
	}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "item-move-missing-template", 0x68686868, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-move-missing-template", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed missing-template item-move owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected missing-template item-move runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-move-missing-template", 0x68686868)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: itemproto.InventoryPosition(8),
	})))
	if err != nil {
		t.Fatalf("unexpected missing-template item-move error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected missing-template compatible item move to emit no frames, got %d", len(out))
	}
	account, err := accounts.Load("item-move-missing-template")
	if err != nil {
		t.Fatalf("load missing-template item-move account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("missing-template item-move mutated inventory: got %#v want %#v", account.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("missing-template item-move mutated quickslots: got %#v want %#v", account.Characters[0].Quickslots, owner.Quickslots)
	}
}

func TestGameRuntimeItemMoveCountedPartialSplitPreservesSourceItemQuickslot(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Small Red Potion",
		Stackable: true,
		MaxCount:  200,
	}}}); err != nil {
		t.Fatalf("seed counted split item-move template: %v", err)
	}
	owner := peerVisibilityCharacter("ItemMoveSplitQS", 0x01030229, 0x02040229, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1901, Vnum: 27001, Count: 5, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	issuePeerTicket(t, ticketStore, "item-move-split-qs", 0x69696969, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-move-split-qs", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed counted split item-move owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected counted split item-move runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-move-split-qs", 0x69696969)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: itemproto.InventoryPosition(8),
		Count:       2,
	})))
	if err != nil {
		t.Fatalf("unexpected counted split item-move error: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected counted split item move to emit only source and destination item refreshes, got %d", len(out))
	}
	sourceSet, err := itemproto.DecodeSet(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode counted split source set: %v", err)
	}
	if sourceSet.Position != itemproto.InventoryPosition(5) || sourceSet.Count != 3 {
		t.Fatalf("unexpected counted split source refresh: %+v", sourceSet)
	}
	destinationSet, err := itemproto.DecodeSet(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode counted split destination set: %v", err)
	}
	if destinationSet.Position != itemproto.InventoryPosition(8) || destinationSet.Count != 2 {
		t.Fatalf("unexpected counted split destination refresh: %+v", destinationSet)
	}

	account, err := accounts.Load("item-move-split-qs")
	if err != nil {
		t.Fatalf("load counted split item-move account: %v", err)
	}
	if len(account.Characters[0].Inventory) != 2 {
		t.Fatalf("expected split item-move to persist two carried stacks, got %#v", account.Characters[0].Inventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("counted split item-move should preserve source quickslots: got %#v want %#v", account.Characters[0].Quickslots, owner.Quickslots)
	}
}

func TestGameRuntimeItemMoveCountedPartialMergePreservesSourceAndTargetItemQuickslots(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Small Red Potion",
		Stackable: true,
		MaxCount:  10,
	}}}); err != nil {
		t.Fatalf("seed counted partial merge item-move template: %v", err)
	}
	owner := peerVisibilityCharacter("ItemMoveMergeQS", 0x01030239, 0x02040239, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 1951, Vnum: 27001, Count: 5, Slot: 5},
		{ID: 1952, Vnum: 27001, Count: 7, Slot: 8},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeItem, Slot: 8},
		{Position: 4, Type: quickslotproto.TypeSkill, Slot: 8},
	}
	issuePeerTicket(t, ticketStore, "item-move-partial-merge-qs", 0x69696979, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-move-partial-merge-qs", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed counted partial merge item-move owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected counted partial merge item-move runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-move-partial-merge-qs", 0x69696979)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: itemproto.InventoryPosition(8),
		Count:       2,
	})))
	if err != nil {
		t.Fatalf("unexpected counted partial merge item-move error: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected counted partial merge item move to emit only source and destination item refreshes, got %d", len(out))
	}
	sourceUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode counted partial merge source update: %v", err)
	}
	if sourceUpdate.Position != itemproto.InventoryPosition(5) || sourceUpdate.Count != 3 {
		t.Fatalf("unexpected counted partial merge source refresh: %+v", sourceUpdate)
	}
	destinationUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode counted partial merge destination update: %v", err)
	}
	if destinationUpdate.Position != itemproto.InventoryPosition(8) || destinationUpdate.Count != 9 {
		t.Fatalf("unexpected counted partial merge destination refresh: %+v", destinationUpdate)
	}

	account, err := accounts.Load("item-move-partial-merge-qs")
	if err != nil {
		t.Fatalf("load counted partial merge item-move account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{
		{ID: 1951, Vnum: 27001, Count: 3, Slot: 5},
		{ID: 1952, Vnum: 27001, Count: 9, Slot: 8},
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, wantInventory) {
		t.Fatalf("counted partial merge persisted inventory mismatch: got %#v want %#v", account.Characters[0].Inventory, wantInventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("counted partial merge item-move should preserve source and target quickslots: got %#v want %#v", account.Characters[0].Quickslots, owner.Quickslots)
	}
}

func TestGameRuntimeItemMoveCountedFullStackMergeDeletesSourceItemQuickslot(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Small Red Potion",
		Stackable: true,
		MaxCount:  200,
	}}}); err != nil {
		t.Fatalf("seed counted item-move template: %v", err)
	}
	owner := peerVisibilityCharacter("ItemMoveCountQS", 0x01030219, 0x02040219, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 1701, Vnum: 27001, Count: 3, Slot: 5},
		{ID: 1702, Vnum: 27001, Count: 2, Slot: 8},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeItem, Slot: 8},
		{Position: 4, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	issuePeerTicket(t, ticketStore, "item-move-count-qs", 0x67676767, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-move-count-qs", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed counted item-move owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected counted item-move runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-move-count-qs", 0x67676767)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: itemproto.InventoryPosition(8),
		Count:       3,
	})))
	if err != nil {
		t.Fatalf("unexpected counted item-move error: %v", err)
	}
	if len(out) != 3 {
		t.Fatalf("expected counted full-stack item move to emit item del/update and source quickslot delete, got %d", len(out))
	}
	itemDel, err := itemproto.DecodeDel(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode counted item-move source delete: %v", err)
	}
	if itemDel.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("unexpected counted item-move source delete: %+v", itemDel)
	}
	targetUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode counted item-move target update: %v", err)
	}
	if targetUpdate.Position != itemproto.InventoryPosition(8) || targetUpdate.Count != 5 {
		t.Fatalf("unexpected counted item-move target update: %+v", targetUpdate)
	}
	quickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode counted item-move source quickslot delete: %v", err)
	}
	if quickslotDel.Position != 2 {
		t.Fatalf("expected source item quickslot position 2 to be deleted, got %+v", quickslotDel)
	}

	account, err := accounts.Load("item-move-count-qs")
	if err != nil {
		t.Fatalf("load counted item-move account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{{ID: 1702, Vnum: 27001, Count: 5, Slot: 8}}
	if !reflect.DeepEqual(account.Characters[0].Inventory, wantInventory) {
		t.Fatalf("counted item-move persisted inventory mismatch: got %#v want %#v", account.Characters[0].Inventory, wantInventory)
	}
	wantQuickslots := []loginticket.Quickslot{
		{Position: 3, Type: quickslotproto.TypeItem, Slot: 8},
		{Position: 4, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, wantQuickslots) {
		t.Fatalf("counted item-move persisted quickslots mismatch: got %#v want %#v", account.Characters[0].Quickslots, wantQuickslots)
	}
}

func TestGameRuntimeItemUseToItemRejectsSelectedCharacterAntiFlagsWithoutMutation(t *testing.T) {
	cases := []struct {
		name     string
		race     uint16
		template itemcatalog.Template
	}{
		{
			name:     "anti warrior",
			race:     0,
			template: itemcatalog.Template{Vnum: 27001, Name: "Warrior Restricted Practice Potion", Stackable: true, MaxCount: 200, AntiWarrior: true},
		},
		{
			name:     "anti male",
			race:     0,
			template: itemcatalog.Template{Vnum: 27001, Name: "Male Restricted Practice Potion", Stackable: true, MaxCount: 200, AntiMale: true},
		},
		{
			name:     "anti assassin",
			race:     1,
			template: itemcatalog.Template{Vnum: 27001, Name: "Assassin Restricted Practice Potion", Stackable: true, MaxCount: 200, AntiAssassin: true},
		},
		{
			name:     "anti female",
			race:     1,
			template: itemcatalog.Template{Vnum: 27001, Name: "Female Restricted Practice Potion", Stackable: true, MaxCount: 200, AntiFemale: true},
		},
		{
			name:     "anti sura",
			race:     2,
			template: itemcatalog.Template{Vnum: 27001, Name: "Sura Restricted Practice Potion", Stackable: true, MaxCount: 200, AntiSura: true},
		},
		{
			name:     "anti shaman",
			race:     3,
			template: itemcatalog.Template{Vnum: 27001, Name: "Shaman Restricted Practice Potion", Stackable: true, MaxCount: 200, AntiShaman: true},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
			if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{tc.template}}); err != nil {
				t.Fatalf("seed selected-character anti-flag template: %v", err)
			}
			owner := peerVisibilityCharacter("UseToItemAntiFlag", 0x01030216, 0x02040216, 1300, 2300, tc.race, 101, 201)
			owner.Inventory = []inventory.ItemInstance{
				{ID: 1601, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 1602, Vnum: 27001, Count: 3, Slot: 6},
			}
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
			issuePeerTicket(t, ticketStore, "use-to-item-selected-anti-flag", 0x66666666, owner)
			if err := accounts.Save(accountstore.Account{Login: "use-to-item-selected-anti-flag", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed selected-character anti-flag owner account: %v", err)
			}

			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected selected-character anti-flag runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "use-to-item-selected-anti-flag", 0x66666666)
			defer closeSessionFlow(t, flow)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{
				Source: itemproto.InventoryPosition(5),
				Target: itemproto.InventoryPosition(6),
			})))
			if err != nil {
				t.Fatalf("unexpected selected-character anti-flag use-to-item error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected %s use-to-item to emit no frames, got %d", tc.name, len(out))
			}
			account, err := accounts.Load("use-to-item-selected-anti-flag")
			if err != nil {
				t.Fatalf("load selected-character anti-flag owner account: %v", err)
			}
			if len(account.Characters) != 1 {
				t.Fatalf("expected one persisted selected-character anti-flag owner, got %+v", account)
			}
			if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("%s use-to-item mutated persisted inventory: got %#v want %#v", tc.name, account.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("%s use-to-item mutated persisted quickslots: got %#v want %#v", tc.name, account.Characters[0].Quickslots, owner.Quickslots)
			}
		})
	}
}

func TestGameRuntimeItemUseToItemRejectsMinLevelTemplateWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	template := itemcatalog.Template{
		Vnum:      27001,
		Name:      "Level Restricted Practice Potion",
		Stackable: true,
		MaxCount:  200,
		MinLevel:  2,
	}
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{template}}); err != nil {
		t.Fatalf("seed min-level use-to-item template: %v", err)
	}
	owner := peerVisibilityCharacter("UseToItemMinLevel", 0x01030218, 0x02040218, 1300, 2300, 0, 101, 201)
	owner.Level = 1
	owner.Inventory = []inventory.ItemInstance{
		{ID: 1801, Vnum: 27001, Count: 2, Slot: 5},
		{ID: 1802, Vnum: 27001, Count: 3, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "use-to-item-min-level", 0x68686868, owner)
	if err := accounts.Save(accountstore.Account{Login: "use-to-item-min-level", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed min-level use-to-item owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected min-level use-to-item runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "use-to-item-min-level", 0x68686868)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{
		Source: itemproto.InventoryPosition(5),
		Target: itemproto.InventoryPosition(6),
	})))
	if err != nil {
		t.Fatalf("unexpected min-level use-to-item error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected min-level use-to-item to emit no frames, got %d", len(out))
	}
	account, err := accounts.Load("use-to-item-min-level")
	if err != nil {
		t.Fatalf("load min-level use-to-item owner account: %v", err)
	}
	if len(account.Characters) != 1 {
		t.Fatalf("expected one persisted min-level use-to-item owner, got %+v", account)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("min-level use-to-item mutated persisted inventory: got %#v want %#v", account.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("min-level use-to-item mutated persisted quickslots: got %#v want %#v", account.Characters[0].Quickslots, owner.Quickslots)
	}
}

func TestGameRuntimeItemUseToItemRejectsTargetGuardEdgesWithoutMutation(t *testing.T) {
	cases := []struct {
		name      string
		template  itemcatalog.Template
		inventory []inventory.ItemInstance
	}{
		{
			name:     "already full target",
			template: itemcatalog.Template{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200},
			inventory: []inventory.ItemInstance{
				{ID: 1501, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 1502, Vnum: 27001, Count: 200, Slot: 6},
			},
		},
		{
			name:     "over-template-max target",
			template: itemcatalog.Template{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200},
			inventory: []inventory.ItemInstance{
				{ID: 1501, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 1502, Vnum: 27001, Count: 201, Slot: 6},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
			if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{tc.template}}); err != nil {
				t.Fatalf("seed target guard item template: %v", err)
			}
			owner := peerVisibilityCharacter("UseToItemTargetGuard", 0x01030215, 0x02040215, 1300, 2300, 0, 101, 201)
			owner.Inventory = tc.inventory
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}, {Position: 3, Type: quickslotproto.TypeItem, Slot: 6}}
			issuePeerTicket(t, ticketStore, "use-to-item-target-guard", 0x65656565, owner)
			if err := accounts.Save(accountstore.Account{Login: "use-to-item-target-guard", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed target guard use-to-item owner account: %v", err)
			}

			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected target guard use-to-item runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "use-to-item-target-guard", 0x65656565)
			defer closeSessionFlow(t, flow)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{
				Source: itemproto.InventoryPosition(5),
				Target: itemproto.InventoryPosition(6),
			})))
			if err != nil {
				t.Fatalf("unexpected target guard use-to-item error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected %s use-to-item to emit no frames, got %d", tc.name, len(out))
			}
			account, err := accounts.Load("use-to-item-target-guard")
			if err != nil {
				t.Fatalf("load target guard use-to-item owner account: %v", err)
			}
			if len(account.Characters) != 1 {
				t.Fatalf("expected one persisted target guard use-to-item owner, got %+v", account)
			}
			if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("%s use-to-item mutated persisted inventory: got %#v want %#v", tc.name, account.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("%s use-to-item mutated persisted quickslots: got %#v want %#v", tc.name, account.Characters[0].Quickslots, owner.Quickslots)
			}
		})
	}
}

func TestGameRuntimeItemUseToItemRejectsSourceGuardEdgesWithoutMutation(t *testing.T) {
	cases := []struct {
		name      string
		template  itemcatalog.Template
		inventory []inventory.ItemInstance
	}{
		{
			name:     "over-template-max source",
			template: itemcatalog.Template{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200},
			inventory: []inventory.ItemInstance{
				{ID: 1701, Vnum: 27001, Count: 201, Slot: 5},
				{ID: 1702, Vnum: 27001, Count: 3, Slot: 6},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
			if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{tc.template}}); err != nil {
				t.Fatalf("seed source guard item template: %v", err)
			}
			owner := peerVisibilityCharacter("UseToItemSourceGuard", 0x01030217, 0x02040217, 1300, 2300, 0, 101, 201)
			owner.Inventory = tc.inventory
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}, {Position: 3, Type: quickslotproto.TypeItem, Slot: 6}}
			issuePeerTicket(t, ticketStore, "use-to-item-source-guard", 0x67676767, owner)
			if err := accounts.Save(accountstore.Account{Login: "use-to-item-source-guard", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed source guard use-to-item owner account: %v", err)
			}

			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected source guard use-to-item runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "use-to-item-source-guard", 0x67676767)
			defer closeSessionFlow(t, flow)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{
				Source: itemproto.InventoryPosition(5),
				Target: itemproto.InventoryPosition(6),
			})))
			if err != nil {
				t.Fatalf("unexpected source guard use-to-item error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected %s use-to-item to emit no frames, got %d", tc.name, len(out))
			}
			account, err := accounts.Load("use-to-item-source-guard")
			if err != nil {
				t.Fatalf("load source guard use-to-item owner account: %v", err)
			}
			if len(account.Characters) != 1 {
				t.Fatalf("expected one persisted source guard use-to-item owner, got %+v", account)
			}
			if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("%s use-to-item mutated persisted inventory: got %#v want %#v", tc.name, account.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("%s use-to-item mutated persisted quickslots: got %#v want %#v", tc.name, account.Characters[0].Quickslots, owner.Quickslots)
			}
		})
	}
}

func TestGameRuntimeItemUseToItemFullMergeDeletesOnlySourceItemQuickslot(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Small Red Potion",
		Stackable: true,
		MaxCount:  10,
	}}}); err != nil {
		t.Fatalf("seed full use-to-item template: %v", err)
	}
	owner := peerVisibilityCharacter("UseToItemFull", 0x01030214, 0x02040214, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 1501, Vnum: 27001, Count: 2, Slot: 5},
		{ID: 1502, Vnum: 27001, Count: 7, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
		{Position: 4, Type: quickslotproto.TypeItem, Slot: 6},
	}
	issuePeerTicket(t, ticketStore, "use-to-item-full", 0x64646464, owner)
	if err := accounts.Save(accountstore.Account{Login: "use-to-item-full", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed full use-to-item owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected full use-to-item runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "use-to-item-full", 0x64646464)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{
		Source: itemproto.InventoryPosition(5),
		Target: itemproto.InventoryPosition(6),
	})))
	if err != nil {
		t.Fatalf("unexpected full use-to-item error: %v", err)
	}
	if len(out) != 3 {
		t.Fatalf("expected full use-to-item to emit source delete, target update, and source quickslot delete, got %d", len(out))
	}
	sourceDel, err := itemproto.DecodeDel(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode full use-to-item source delete: %v", err)
	}
	if sourceDel.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("unexpected full use-to-item source delete: %+v", sourceDel)
	}
	targetUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode full use-to-item target update: %v", err)
	}
	if targetUpdate.Position != itemproto.InventoryPosition(6) || targetUpdate.Count != 9 {
		t.Fatalf("unexpected full use-to-item target update: %+v", targetUpdate)
	}
	quickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode full use-to-item quickslot delete: %v", err)
	}
	if quickslotDel.Position != 2 {
		t.Fatalf("expected full use-to-item to delete only source item quickslot position 2, got %+v", quickslotDel)
	}
	account, err := accounts.Load("use-to-item-full")
	if err != nil {
		t.Fatalf("load persisted full use-to-item owner account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{{ID: 1502, Vnum: 27001, Count: 9, Slot: 6}}
	if !reflect.DeepEqual(account.Characters[0].Inventory, wantInventory) {
		t.Fatalf("full use-to-item persisted inventory mismatch: got %#v want %#v", account.Characters[0].Inventory, wantInventory)
	}
	wantQuickslots := []loginticket.Quickslot{{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5}, {Position: 4, Type: quickslotproto.TypeItem, Slot: 6}}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, wantQuickslots) {
		t.Fatalf("full use-to-item persisted quickslots mismatch: got %#v want %#v", account.Characters[0].Quickslots, wantQuickslots)
	}
}

func TestGameRuntimeItemMoveAntiStackTemplateSwapsSameVnumStacksAndRetargetsQuickslots(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Bound Practice Potion",
		Stackable: true,
		MaxCount:  200,
		AntiStack: true,
	}}}); err != nil {
		t.Fatalf("seed anti-stack item template: %v", err)
	}
	owner := peerVisibilityCharacter("MoveAntiStack", 0x01030201, 0x02040201, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 1101, Vnum: 27001, Count: 3, Slot: 5},
		{ID: 1102, Vnum: 27001, Count: 4, Slot: 6},
	}
	issuePeerTicket(t, ticketStore, "move-antistack-owner", 0x51515151, owner)
	if err := accounts.Save(accountstore.Account{Login: "move-antistack-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed anti-stack move owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected anti-stack item-move runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "move-antistack-owner", 0x51515151)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: itemproto.InventoryPosition(6),
		Count:       0,
	})))
	if err != nil {
		t.Fatalf("unexpected anti-stack item move error: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected anti-stack same-vnum move to swap with two item set frames, got %d", len(out))
	}
	sourceSet, err := itemproto.DecodeSet(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode anti-stack source set frame: %v", err)
	}
	if sourceSet.Position != itemproto.InventoryPosition(5) || sourceSet.Vnum != 27001 || sourceSet.Count != 4 {
		t.Fatalf("unexpected anti-stack source set frame: %+v", sourceSet)
	}
	targetSet, err := itemproto.DecodeSet(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode anti-stack target set frame: %v", err)
	}
	if targetSet.Position != itemproto.InventoryPosition(6) || targetSet.Vnum != 27001 || targetSet.Count != 3 {
		t.Fatalf("unexpected anti-stack target set frame: %+v", targetSet)
	}
	account, err := accounts.Load("move-antistack-owner")
	if err != nil {
		t.Fatalf("load anti-stack move owner account: %v", err)
	}
	if len(account.Characters) != 1 {
		t.Fatalf("expected one persisted anti-stack move owner, got %+v", account)
	}
	wantInventory := map[uint64]inventory.ItemInstance{
		1101: {ID: 1101, Vnum: 27001, Count: 3, Slot: 6},
		1102: {ID: 1102, Vnum: 27001, Count: 4, Slot: 5},
	}
	gotInventory := make(map[uint64]inventory.ItemInstance, len(account.Characters[0].Inventory))
	for _, item := range account.Characters[0].Inventory {
		gotInventory[item.ID] = item
	}
	if !reflect.DeepEqual(gotInventory, wantInventory) {
		t.Fatalf("anti-stack same-vnum move did not persist swap: got %#v want %#v", gotInventory, wantInventory)
	}
}

func TestGameSessionFlowPracticeMobItemMoveFailsClosedAfterImmediateRetaliationReachesOwnerHPFloor(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("ItemMoveDeadOwner", 0x01030211, 0x02040211, 1100, 2100, 0, 101, 201)
	owner.Points[bootstrapPlayerPointValueIndex] = 1
	owner.Inventory = []inventory.ItemInstance{{ID: 1101, Vnum: 27001, Count: 3, Slot: 5}}
	issuePeerTicket(t, store, "item-move-dead-owner", 0x52525252, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-move-dead-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed immediate zero-HP item-move owner account: %v", err)
	}

	staticActorStore := staticstore.NewFileStore(t.TempDir() + "/static-actors.json")
	interactionStore := newInteractionDefinitionStore(t, nil)
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts, staticActorStore, interactionStore)
	if err != nil {
		t.Fatalf("unexpected item-move/practice-mob runtime error: %v", err)
	}
	currentTime := time.Unix(1700000820, 0)
	runtime.now = func() time.Time { return currentTime }
	bundle := contentbundle.Bundle{SpawnGroups: []contentbundle.SpawnGroup{{
		Ref:           "practice.mob_alpha",
		Name:          "PracticeMobAlpha",
		MapIndex:      bootstrapMapIndex,
		X:             1200,
		Y:             2200,
		RaceNum:       101,
		CombatProfile: string(worldruntime.StaticActorCombatProfileTrainingDummy),
	}}}
	if _, err := runtime.ImportContentBundle(bundle); err != nil {
		t.Fatalf("import content practice-mob bundle for immediate zero-HP item-move denial: %v", err)
	}
	actors := runtime.StaticActors()
	if len(actors) != 1 {
		t.Fatalf("expected one content-loaded practice mob before immediate zero-HP item-move denial, got %#v", actors)
	}
	targetVID := uint32(actors[0].EntityID)

	flow, enterOut := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-move-dead-owner", 0x52525252)
	defer closeSessionFlow(t, flow)
	if len(enterOut) < 8 {
		t.Fatalf("expected item-move/practice-mob owner bootstrap to emit at least 8 frames, got %d", len(enterOut))
	}
	selectOut, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: targetVID})))
	if err != nil {
		t.Fatalf("unexpected target selection error before immediate zero-HP item-move denial: %v", err)
	}
	if len(selectOut) != 1 {
		t.Fatalf("expected target selection to emit 1 frame before immediate zero-HP item-move denial, got %d", len(selectOut))
	}
	drainAcceptedTargetCreateNewIfQueued(t, flow)
	attackOut, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientAttack(combatproto.ClientAttackPacket{
		AttackType: combatproto.ClientAttackTypeNormal,
		TargetVID:  targetVID,
	})))
	if err != nil {
		t.Fatalf("unexpected attack error before immediate zero-HP item-move denial: %v", err)
	}
	if len(attackOut) != 6 {
		t.Fatalf("expected immediate retaliation floor attack to emit 6 frames before immediate zero-HP item-move denial, got %d", len(attackOut))
	}
	currentTime = currentTime.Add(time.Second)
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no delayed retaliation frames after immediate zero-HP item-move denial setup, got %d", len(queued))
	}

	moveOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: itemproto.InventoryPosition(6),
		Count:       0,
	})))
	if err != nil {
		t.Fatalf("unexpected item move error after immediate retaliation reached owner HP floor: %v", err)
	}
	if len(moveOut) != 0 {
		t.Fatalf("expected item move to fail closed once immediate retaliation reached owner HP floor, got %d frames", len(moveOut))
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected immediate zero-HP item-move denial not to queue frames, got %d", len(queued))
	}
	persisted, err := accounts.Load("item-move-dead-owner")
	if err != nil {
		t.Fatalf("load persisted immediate zero-HP item-move owner account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("expected immediate zero-HP item-move denial to keep persisted inventory unchanged, got %#v want %#v", persisted.Characters[0].Inventory, owner.Inventory)
	}
}

func TestGameRuntimeItemMoveEquipSaveFailureRollsBackLiveMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	itemStore := itemcatalog.NewFileStore(filepath.Join(t.TempDir(), "item-templates.json"))
	template := itemcatalog.Template{
		Vnum:        11500,
		Name:        "Save Fail Armor",
		Stackable:   false,
		MaxCount:    1,
		EquipSlot:   inventory.EquipmentSlotBody.String(),
		EquipEffect: &itemcatalog.PointEffect{PointType: 1, PointIndex: 1, PointDelta: 50},
	}
	if err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{template}}); err != nil {
		t.Fatalf("seed save-fail equip template: %v", err)
	}
	owner := peerVisibilityCharacter("EquipSaveFailOwner", 0x010302f2, 0x020402f2, 1300, 2300, 2, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 5202, Vnum: template.Vnum, Count: 1, Slot: 5}}
	owner.Equipment = nil
	owner.Points[1] = 750
	login := "equip-save-fail-owner"
	issuePeerTicket(t, ticketStore, login, 0x525252f2, owner)
	accounts := newDeferredFailingAccountStore(0, accountstore.Account{
		Login:      login,
		Empire:     owner.Empire,
		Characters: cloneCharacters([]loginticket.Character{owner}),
	})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected save-fail equip runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x525252f2)
	defer closeSessionFlow(t, flow)
	bodyPosition, err := itemproto.EquipmentPosition(0)
	if err != nil {
		t.Fatalf("build body equipment position: %v", err)
	}

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.InventoryPosition(5),
		Destination: bodyPosition,
	})))
	if err != nil {
		t.Fatalf("unexpected save-fail equip error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected save-failed equip to emit no frames, got %d", len(out))
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected save-failed equip to queue no frames, got %d", len(queued))
	}

	inventorySnapshot, ok := runtime.InventorySnapshot(owner.Name)
	if !ok {
		t.Fatal("expected inventory snapshot after save-failed equip")
	}
	if len(inventorySnapshot.Inventory) != 1 || inventorySnapshot.Inventory[0] != (InventoryItemSnapshot{ID: 5202, Vnum: template.Vnum, Count: 1, Slot: 5}) {
		t.Fatalf("expected save-failed equip to roll live inventory back, got %#v", inventorySnapshot.Inventory)
	}
	equipmentSnapshot, ok := runtime.EquipmentSnapshot(owner.Name)
	if !ok {
		t.Fatal("expected equipment snapshot after save-failed equip")
	}
	if len(equipmentSnapshot.Equipment) != 0 {
		t.Fatalf("expected save-failed equip to keep live equipment empty, got %#v", equipmentSnapshot.Equipment)
	}
	pointsSnapshot, ok := runtime.PointsSnapshot(owner.Name)
	if !ok {
		t.Fatal("expected points snapshot after save-failed equip")
	}
	if pointsSnapshot.Points[1] != 750 {
		t.Fatalf("expected save-failed equip to roll live points back to 750, got %d", pointsSnapshot.Points[1])
	}

	persisted, err := accounts.Load(login)
	if err != nil {
		t.Fatalf("load account after save-failed equip: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("expected save-failed equip to leave persisted inventory unchanged, got %#v", persisted.Characters[0].Inventory)
	}
	if len(persisted.Characters[0].Equipment) != 0 {
		t.Fatalf("expected save-failed equip to leave persisted equipment empty, got %#v", persisted.Characters[0].Equipment)
	}
	if persisted.Characters[0].Points[1] != 750 {
		t.Fatalf("expected save-failed equip to leave persisted points unchanged, got %d", persisted.Characters[0].Points[1])
	}
}

func TestGameRuntimeBeltItemMovePartialSplit(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("BeltSplit", 0x01030be4, 0x02040be4, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 4000, Vnum: 27001, Count: 2, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}, {Position: 3, Type: quickslotproto.TypeSkill, Slot: 3}}
	login := "belt-split"
	issuePeerTicket(t, ticketStore, login, 0x70707be4, owner)
	if err := accounts.Save(accountstore.Account{Login: login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatal(err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 27001, Name: "Potion", Stackable: true, MaxCount: 200}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatal(err)
	}
	sockets := inventory.SocketValues{7, 0, 9}
	attributes := inventory.AttributeValues{{Type: 1, Value: 25}}
	runtime.SeedBeltCellsForTest(login, owner.ID, map[uint8]inventory.ItemInstance{0: {ID: 2907, Vnum: 27001, Count: 5, Slot: 0, Sockets: &sockets, Attributes: &attributes}, 1: {ID: 3500, Vnum: 27001, Count: 1, Slot: 1}})
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x70707be4)
	defer closeSessionFlow(t, flow)
	move := func(to uint16, count uint8) [][]byte {
		out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{Source: itemproto.BeltPosition(0), Destination: itemproto.BeltPosition(to), Count: count})))
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if out := move(3, 2); len(out) != 0 {
		t.Fatalf("closed belt: %d frames", len(out))
	}
	_, err = flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/open_belt"})))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		to    uint16
		count uint8
	}{{1, 2}, {3, 6}} {
		if out := move(tc.to, tc.count); len(out) != 0 {
			t.Fatalf("invalid move %+v: %d frames", tc, len(out))
		}
	}
	template := runtime.itemTemplates[27001]
	template.AntiStack = true
	runtime.itemTemplates[27001] = template
	if out := move(3, 2); len(out) != 0 {
		t.Fatalf("anti-stack split: %d frames", len(out))
	}
	template.AntiStack = false
	runtime.itemTemplates[27001] = template
	out := move(3, 2)
	if len(out) != 2 {
		t.Fatalf("split: got %d frames", len(out))
	}
	for i, want := range []struct {
		slot  uint16
		count uint8
	}{{0, 3}, {3, 2}} {
		got, err := itemproto.DecodeSet(decodeSingleFrame(t, out[i]))
		if err != nil || got.Position != itemproto.BeltPosition(want.slot) || got.Count != want.count || got.Vnum != 27001 {
			t.Fatalf("frame %d: %+v, %v", i, got, err)
		}
	}
	cells := runtime.beltCellsForCharacter(login, owner.ID)
	if len(cells) != 3 || cells[0].ID != 2907 || cells[0].Count != 3 || cells[3].ID != 4001 || cells[3].Count != 2 || cells[3].Slot != 3 {
		t.Fatalf("split identities: %+v", cells)
	}
	if cells[0].Sockets == nil || cells[3].Sockets == nil || *cells[0].Sockets != sockets || *cells[3].Sockets != sockets || cells[0].Attributes == nil || cells[3].Attributes == nil || *cells[0].Attributes != attributes || *cells[3].Attributes != attributes {
		t.Fatalf("split presence: %+v", cells)
	}
	*cells[3].Sockets = inventory.SocketValues{}
	*cells[3].Attributes = inventory.AttributeValues{}
	if *cells[0].Sockets != sockets || *cells[0].Attributes != attributes || *runtime.beltCellsForCharacter(login, owner.ID)[3].Sockets != sockets {
		t.Fatal("split presence aliases another cell or stored snapshot")
	}
	assertExchangeAccountUnchanged(t, accounts, login, owner, "belt split")
	assertExchangeLiveStateUnchanged(t, runtime, owner, "belt split")
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("queued frames: %d", len(queued))
	}
	reopen, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/open_belt"})))
	if err != nil || len(reopen) != 3 {
		t.Fatalf("reopen: %d frames, %v", len(reopen), err)
	}
	for i, want := range []struct {
		slot  uint16
		count uint8
	}{{0, 3}, {1, 1}, {3, 2}} {
		got, err := itemproto.DecodeSet(decodeSingleFrame(t, reopen[i]))
		if err != nil || got.Position != itemproto.BeltPosition(want.slot) || got.Count != want.count {
			t.Fatalf("reopen %d: %+v, %v", i, got, err)
		}
	}
	_, err = flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/close_belt"})))
	if err != nil {
		t.Fatal(err)
	}
	out, err = flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{Source: itemproto.InventoryPosition(5), Destination: itemproto.InventoryPosition(6), Count: 1})))
	if err != nil || len(out) != 2 {
		t.Fatalf("inventory split: %d frames, %v", len(out), err)
	}
	snapshot, ok := runtime.InventorySnapshot(owner.Name)
	if !ok || len(snapshot.Inventory) != 2 {
		t.Fatalf("inventory split snapshot: %+v", snapshot)
	}
	beltID := runtime.beltCellsForCharacter(login, owner.ID)[3].ID
	for _, item := range snapshot.Inventory {
		if item.ID == beltID {
			t.Fatalf("duplicate ID across inventory and belt: %d", beltID)
		}
	}
	_, err = flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/open_belt"})))
	if err != nil {
		t.Fatal(err)
	}
	out = move(4, 1)
	if len(out) != 2 {
		t.Fatalf("second belt split: %d frames", len(out))
	}
	newBeltID := runtime.beltCellsForCharacter(login, owner.ID)[4].ID
	for _, item := range snapshot.Inventory {
		if item.ID == newBeltID {
			t.Fatalf("duplicate ID after inventory then belt split: %d", newBeltID)
		}
	}
}

func TestGameRuntimeBeltSplitSafeboxSequentialIdentity(t *testing.T) {
	tickets := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("BeltSafeIdentity", 0x01030be5, 0x02040be5, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 4000, Vnum: 27001, Count: 5, Slot: 5}}
	const login = "belt-safe-identity"
	issuePeerTicket(t, tickets, login, 0x70707be5, owner)
	if err := accounts.Save(accountstore.Account{Login: login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatal(err)
	}
	items := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 27001, Name: "Potion", Stackable: true, MaxCount: 200}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, tickets, accounts, nil, nil, items, nil)
	if err != nil {
		t.Fatal(err)
	}
	runtime.SeedBeltCellsForTest(login, owner.ID, map[uint8]inventory.ItemInstance{0: {ID: 3999, Vnum: 27001, Count: 5, Slot: 0}})
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x70707be5)
	defer closeSessionFlow(t, flow)
	command := func(s string) {
		t.Helper()
		if _, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: s}))); err != nil {
			t.Fatal(err)
		}
	}
	send := func(raw []byte, n int) {
		t.Helper()
		out, err := flow.HandleClientFrame(decodeSingleFrame(t, raw))
		if err != nil || len(out) != n {
			t.Fatalf("frames %d want %d err %v", len(out), n, err)
		}
	}
	command("/open_safebox")
	send(itemproto.EncodeClientSafeboxCheckin(itemproto.ClientSafeboxCheckinPacket{SafeSlot: 0, Position: itemproto.InventoryPosition(5)}), 2)
	command("/close_safebox")
	command("/open_belt")
	send(itemproto.EncodeClientMove(itemproto.ClientMovePacket{Source: itemproto.BeltPosition(0), Destination: itemproto.BeltPosition(1), Count: 2}), 2)
	beltID := runtime.beltCellsForCharacter(login, owner.ID)[1].ID
	if beltID == 4000 {
		t.Fatalf("belt split collided with closed safebox source: %d", beltID)
	}
	command("/close_belt")
	command("/open_safebox")
	send(itemproto.EncodeClientSafeboxItemMove(itemproto.ClientSafeboxItemMovePacket{Source: itemproto.Position{WindowType: itemproto.WindowSafebox, Cell: 0}, Destination: itemproto.Position{WindowType: itemproto.WindowSafebox, Cell: 1}, Count: 2}), 2)
	snapshot, err := safeboxstore.LoadOrEmpty(runtime.safeboxStore)
	if err != nil {
		t.Fatal(err)
	}
	cells := safeboxstore.CharacterCells(snapshot, login, owner.ID)
	if cells[1].ID == beltID {
		t.Fatalf("sequential safebox/belt duplicate ID %d", beltID)
	}
	command("/close_safebox")
	command("/open_belt")
	send(itemproto.EncodeClientMove(itemproto.ClientMovePacket{Source: itemproto.BeltPosition(0), Destination: itemproto.BeltPosition(2), Count: 1}), 2)
	beltID = runtime.beltCellsForCharacter(login, owner.ID)[2].ID
	for _, item := range cells {
		if item.ID == beltID {
			t.Fatalf("safebox then belt duplicate ID %d", beltID)
		}
	}
}

func TestGameRuntimeBeltSplitClosedMallIdentity(t *testing.T) {
	tickets := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("BeltMallIdentity", 0x01030be6, 0x02040be6, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 4000, Vnum: 27001, Count: 3, Slot: 5}}
	const login = "belt-mall-identity"
	issuePeerTicket(t, tickets, login, 0x70707be6, owner)
	if err := accounts.Save(accountstore.Account{Login: login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatal(err)
	}
	items := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 27001, Name: "Potion", Stackable: true, MaxCount: 200}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, tickets, accounts, nil, nil, items, nil)
	if err != nil {
		t.Fatal(err)
	}
	runtime.SeedMallCellsForTest(login, owner.ID, map[uint8]inventory.ItemInstance{0: {ID: 5000, Vnum: 27001, Count: 1, Slot: 0}})
	runtime.SeedBeltCellsForTest(login, owner.ID, map[uint8]inventory.ItemInstance{0: {ID: 3999, Vnum: 27001, Count: 3, Slot: 0}})
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x70707be6)
	defer closeSessionFlow(t, flow)
	_, err = flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/open_belt"})))
	if err != nil {
		t.Fatal(err)
	}
	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{Source: itemproto.BeltPosition(0), Destination: itemproto.BeltPosition(1), Count: 1})))
	if err != nil || len(out) != 2 {
		t.Fatalf("belt split: %d %v", len(out), err)
	}
	if id := runtime.beltCellsForCharacter(login, owner.ID)[1].ID; id <= 5000 {
		t.Fatalf("belt allocated reserved mall ID or below: %d", id)
	}
	_, err = flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/close_belt"})))
	if err != nil {
		t.Fatal(err)
	}
	out, err = flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{Source: itemproto.InventoryPosition(5), Destination: itemproto.InventoryPosition(6), Count: 1})))
	if err != nil || len(out) != 2 {
		t.Fatalf("inventory split: %d %v", len(out), err)
	}
	snapshot, ok := runtime.InventorySnapshot(owner.Name)
	if !ok || len(snapshot.Inventory) != 2 {
		t.Fatalf("inventory snapshot: %+v", snapshot)
	}
	for _, item := range snapshot.Inventory {
		if item.Slot == 6 && item.ID <= 5001 {
			t.Fatalf("inventory ID not reserved: %d", item.ID)
		}
	}
}

func TestGameRuntimeBeltItemMoveWhileOpenRelocatesWholeStack(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("OpenBeltMove", 0x01030be1, 0x02040be1, 1100, 2100, 0, 101, 201)
	owner.Gold = 4242
	owner.Inventory = []inventory.ItemInstance{{ID: 2808, Vnum: 27001, Count: 2, Slot: 5}}
	login := "open-belt-move"
	issuePeerTicket(t, ticketStore, login, 0x70707be1, owner)
	if err := accounts.Save(accountstore.Account{Login: login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed open-belt item-move owner account: %v", err)
	}
	template := itemcatalog.Template{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{template})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected open-belt item-move runtime error: %v", err)
	}
	runtime.SeedBeltCellsForTest(login, owner.ID, map[uint8]inventory.ItemInstance{
		0: {ID: 2907, Vnum: 27001, Count: 2, Slot: 0},
	})
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x70707be1)
	defer closeSessionFlow(t, flow)

	openOut, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{
		Type:    chatproto.ChatTypeTalking,
		Message: "/open_belt",
	})))
	if err != nil {
		t.Fatalf("unexpected /open_belt before belt item-move: %v", err)
	}
	if len(openOut) != 1 {
		t.Fatalf("expected /open_belt before belt item-move to emit one ITEM_SET, got %d", len(openOut))
	}

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.BeltPosition(0),
		Destination: itemproto.BeltPosition(3),
		Count:       0,
	})))
	if err != nil {
		t.Fatalf("unexpected accepted belt item-move error: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected accepted belt item-move to emit ITEM_DEL and ITEM_SET, got %d", len(out))
	}
	del, err := itemproto.DecodeDel(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode belt item-move ITEM_DEL: %v", err)
	}
	if del.Position != itemproto.BeltPosition(0) {
		t.Fatalf("unexpected belt item-move ITEM_DEL: %+v", del.Position)
	}
	set, err := itemproto.DecodeSet(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode belt item-move ITEM_SET: %v", err)
	}
	if set.Position != itemproto.BeltPosition(3) || set.Vnum != 27001 || set.Count != 2 {
		t.Fatalf("unexpected belt item-move ITEM_SET: %+v", set)
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected accepted belt item-move to queue no peer frames, got %d", len(queued))
	}
	assertExchangeAccountUnchanged(t, accounts, login, owner, "accepted belt item-move owner")
	assertExchangeLiveStateUnchanged(t, runtime, owner, "accepted belt item-move live owner")
	cells := runtime.beltCellsForCharacter(login, owner.ID)
	if item, ok := cells[3]; !ok || item.ID != 2907 || item.Count != 2 || item.Slot != 3 {
		t.Fatalf("expected accepted belt item-move to occupy destination cell 3, got %+v", cells)
	}
	if _, occupied := cells[0]; occupied {
		t.Fatalf("expected accepted belt item-move to clear source cell 0, got %+v", cells)
	}

	reopenOut, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{
		Type:    chatproto.ChatTypeTalking,
		Message: "/open_belt",
	})))
	if err != nil {
		t.Fatalf("unexpected /open_belt reopen after belt item-move error: %v", err)
	}
	if len(reopenOut) != 1 {
		t.Fatalf("expected /open_belt reopen after belt item-move to emit remembered ITEM_SET, got %d", len(reopenOut))
	}
	reopenSet, err := itemproto.DecodeSet(decodeSingleFrame(t, reopenOut[0]))
	if err != nil {
		t.Fatalf("decode reopen ITEM_SET after belt item-move: %v", err)
	}
	if reopenSet != set {
		t.Fatalf("unexpected reopen ITEM_SET after belt item-move: %+v want %+v", reopenSet, set)
	}
}

func TestGameRuntimeBeltItemMoveWithoutOpenOrBadCellsFailsClosedWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("ClosedBeltMove", 0x01030be2, 0x02040be2, 1100, 2100, 0, 101, 201)
	owner.Gold = 4343
	owner.Inventory = []inventory.ItemInstance{{ID: 2809, Vnum: 27001, Count: 2, Slot: 5}}
	login := "closed-belt-move"
	issuePeerTicket(t, ticketStore, login, 0x70707be2, owner)
	if err := accounts.Save(accountstore.Account{Login: login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed closed belt item-move owner account: %v", err)
	}
	templates := []itemcatalog.Template{
		{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200},
		{Vnum: 27002, Name: "Small Blue Potion", Stackable: true, MaxCount: 200},
	}
	itemStore := newItemTemplateStore(t, templates)
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected closed belt item-move runtime error: %v", err)
	}
	runtime.SeedBeltCellsForTest(login, owner.ID, map[uint8]inventory.ItemInstance{
		0: {ID: 2908, Vnum: 27001, Count: 2, Slot: 0},
		1: {ID: 2909, Vnum: 27002, Count: 1, Slot: 1},
	})
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x70707be2)
	defer closeSessionFlow(t, flow)

	closedOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.BeltPosition(0),
		Destination: itemproto.BeltPosition(3),
		Count:       0,
	})))
	if err != nil {
		t.Fatalf("unexpected closed belt item-move error: %v", err)
	}
	if len(closedOut) != 0 {
		t.Fatalf("expected closed belt item-move to emit no frames, got %d", len(closedOut))
	}
	assertExchangeAccountUnchanged(t, accounts, login, owner, "closed belt item-move")

	openOut, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{
		Type:    chatproto.ChatTypeTalking,
		Message: "/open_belt",
	})))
	if err != nil {
		t.Fatalf("unexpected /open_belt before bad belt item-move error: %v", err)
	}
	if len(openOut) != 2 {
		t.Fatalf("expected /open_belt before bad belt item-move to emit two ITEM_SET rows, got %d", len(openOut))
	}

	cases := []struct {
		name   string
		packet itemproto.ClientMovePacket
	}{
		{
			name: "inventory windows",
			packet: itemproto.ClientMovePacket{
				Source:      itemproto.InventoryPosition(5),
				Destination: itemproto.BeltPosition(3),
				Count:       0,
			},
		},
		{
			name: "mixed belt and inventory windows",
			packet: itemproto.ClientMovePacket{
				Source:      itemproto.BeltPosition(0),
				Destination: itemproto.InventoryPosition(9),
				Count:       0,
			},
		},
		{
			name: "same cell",
			packet: itemproto.ClientMovePacket{
				Source:      itemproto.BeltPosition(0),
				Destination: itemproto.BeltPosition(0),
				Count:       0,
			},
		},
		{
			name: "out of range",
			packet: itemproto.ClientMovePacket{
				Source:      itemproto.BeltPosition(0),
				Destination: itemproto.BeltPosition(itemproto.BeltInventoryMaxCell),
				Count:       0,
			},
		},
		{
			name: "oversize count",
			packet: itemproto.ClientMovePacket{
				Source:      itemproto.BeltPosition(0),
				Destination: itemproto.BeltPosition(3),
				Count:       3,
			},
		},
		{
			name: "occupied destination",
			packet: itemproto.ClientMovePacket{
				Source:      itemproto.BeltPosition(0),
				Destination: itemproto.BeltPosition(1),
				Count:       0,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(tc.packet)))
			if err != nil {
				t.Fatalf("unexpected %s belt item-move error: %v", tc.name, err)
			}
			if len(out) != 0 {
				t.Fatalf("expected %s belt item-move to emit no frames, got %d", tc.name, len(out))
			}
			assertExchangeAccountUnchanged(t, accounts, login, owner, tc.name+" belt item-move")
		})
	}

	reopenOut, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{
		Type:    chatproto.ChatTypeTalking,
		Message: "/open_belt",
	})))
	if err != nil {
		t.Fatalf("unexpected /open_belt reopen after bad belt item-move error: %v", err)
	}
	if len(reopenOut) != 2 {
		t.Fatalf("expected /open_belt reopen after bad belt item-move to emit two ITEM_SET rows, got %d", len(reopenOut))
	}
	cells := runtime.beltCellsForCharacter(login, owner.ID)
	if item, ok := cells[0]; !ok || item.ID != 2908 || item.Count != 2 {
		t.Fatalf("expected failed belt item-move to leave seeded cell 0 unchanged, got %+v", cells)
	}
	if item, ok := cells[1]; !ok || item.ID != 2909 || item.Count != 1 {
		t.Fatalf("expected failed belt item-move to leave seeded cell 1 unchanged, got %+v", cells)
	}
	if _, occupied := cells[3]; occupied {
		t.Fatalf("expected failed belt item-move not to occupy destination cell 3, got %+v", cells)
	}
}

func TestGameRuntimeBeltItemMoveFailsClosedAtDeathFloorWithoutMutation(t *testing.T) {
	login := "post-floor-belt-move"
	loginKey := uint32(0x19191be3)
	owner := peerVisibilityCharacter("DeadBeltMoveOwner", 0x01030be3, 0x02040be3, 1100, 2100, 0, 101, 201)
	owner.Points[bootstrapPlayerPointValueIndex] = 1
	owner.Gold = 5151
	owner.Inventory = []inventory.ItemInstance{{ID: 2810, Vnum: 27001, Count: 2, Slot: 5}}
	templates := []itemcatalog.Template{{Vnum: 27001, Name: "Post Floor Belt Potion", Stackable: true, MaxCount: 200}}
	runtime, accounts, targetVID := newPostFloorItemGuardRuntime(t, login, loginKey, owner, templates)
	runtime.SeedBeltCellsForTest(login, owner.ID, map[uint8]inventory.ItemInstance{
		0: {ID: 2910, Vnum: 27001, Count: 2, Slot: 0},
	})
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, loginKey)
	defer closeSessionFlow(t, flow)

	openOut, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{
		Type:    chatproto.ChatTypeTalking,
		Message: "/open_belt",
	})))
	if err != nil {
		t.Fatalf("unexpected /open_belt before post-floor belt item-move: %v", err)
	}
	if len(openOut) != 1 {
		t.Fatalf("expected /open_belt before post-floor belt item-move to emit one ITEM_SET, got %d", len(openOut))
	}

	drivePracticeMobOwnerToBootstrapHPFloor(t, flow, owner, targetVID)

	partialOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source: itemproto.BeltPosition(0), Destination: itemproto.BeltPosition(3), Count: 1,
	})))
	if err != nil || len(partialOut) != 0 {
		t.Fatalf("post-floor partial belt split: %d frames, %v", len(partialOut), err)
	}

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientMove(itemproto.ClientMovePacket{
		Source:      itemproto.BeltPosition(0),
		Destination: itemproto.BeltPosition(3),
		Count:       0,
	})))
	if err != nil {
		t.Fatalf("unexpected post-floor belt ITEM_MOVE dispatch error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected post-floor belt ITEM_MOVE to fail closed with no frames, got %d", len(out))
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected post-floor belt ITEM_MOVE to queue no frames, got %d", len(queued))
	}
	assertPostFloorItemGuardAccountUnchanged(t, accounts, login, owner, "post-floor belt ITEM_MOVE")
	cells := runtime.beltCellsForCharacter(login, owner.ID)
	if item, ok := cells[0]; !ok || item.ID != 2910 || item.Count != 2 {
		t.Fatalf("expected post-floor belt ITEM_MOVE to leave seeded cell 0 unchanged, got %+v", cells)
	}
	if _, occupied := cells[3]; occupied {
		t.Fatalf("expected post-floor belt ITEM_MOVE not to occupy destination cell 3, got %+v", cells)
	}
}

func TestGameRuntimeBeltItemUseWhileOpenFailsClosedWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("OpenBeltUse", 0x01030be4, 0x02040be4, 1100, 2100, 0, 101, 201)
	owner.Gold = 4444
	owner.Inventory = []inventory.ItemInstance{{ID: 2811, Vnum: 27001, Count: 2, Slot: 5}}
	login := "open-belt-use"
	issuePeerTicket(t, ticketStore, login, 0x70707be4, owner)
	if err := accounts.Save(accountstore.Account{Login: login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed open-belt item-use owner account: %v", err)
	}
	template := itemcatalog.Template{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{template})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected open-belt item-use runtime error: %v", err)
	}
	runtime.SeedBeltCellsForTest(login, owner.ID, map[uint8]inventory.ItemInstance{
		0: {ID: 2911, Vnum: 27001, Count: 2, Slot: 0},
	})
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x70707be4)
	defer closeSessionFlow(t, flow)

	openOut, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{
		Type:    chatproto.ChatTypeTalking,
		Message: "/open_belt",
	})))
	if err != nil {
		t.Fatalf("unexpected /open_belt before belt item-use: %v", err)
	}
	if len(openOut) != 1 {
		t.Fatalf("expected /open_belt before belt item-use to emit one ITEM_SET, got %d", len(openOut))
	}

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{
		Position: itemproto.BeltPosition(0),
	})))
	if err != nil {
		t.Fatalf("unexpected belt ITEM_USE dispatch error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected belt ITEM_USE to fail closed with no frames, got %d", len(out))
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected belt ITEM_USE to queue no peer frames, got %d", len(queued))
	}
	assertExchangeAccountUnchanged(t, accounts, login, owner, "belt ITEM_USE owner")
	assertExchangeLiveStateUnchanged(t, runtime, owner, "belt ITEM_USE live owner")
	cells := runtime.beltCellsForCharacter(login, owner.ID)
	if item, ok := cells[0]; !ok || item.ID != 2911 || item.Count != 2 {
		t.Fatalf("expected belt ITEM_USE to leave seeded cell 0 unchanged, got %+v", cells)
	}

	reopenOut, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{
		Type:    chatproto.ChatTypeTalking,
		Message: "/open_belt",
	})))
	if err != nil {
		t.Fatalf("unexpected /open_belt reopen after belt item-use error: %v", err)
	}
	if len(reopenOut) != 1 {
		t.Fatalf("expected /open_belt reopen after belt item-use to emit remembered ITEM_SET, got %d", len(reopenOut))
	}
	reopenSet, err := itemproto.DecodeSet(decodeSingleFrame(t, reopenOut[0]))
	if err != nil {
		t.Fatalf("decode reopen ITEM_SET after belt item-use: %v", err)
	}
	if reopenSet.Position != itemproto.BeltPosition(0) || reopenSet.Vnum != 27001 || reopenSet.Count != 2 {
		t.Fatalf("unexpected reopen ITEM_SET after belt item-use: %+v", reopenSet)
	}
}
