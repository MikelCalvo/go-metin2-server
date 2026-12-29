package minimal

import (
	"errors"
	"os"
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
	"github.com/MikelCalvo/go-metin2-server/internal/player"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	combatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/combat"
	"github.com/MikelCalvo/go-metin2-server/internal/proto/frame"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	movep "github.com/MikelCalvo/go-metin2-server/internal/proto/move"
	quickslotproto "github.com/MikelCalvo/go-metin2-server/internal/proto/quickslot"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/service"
	"github.com/MikelCalvo/go-metin2-server/internal/staticstore"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

func TestGameRuntimeItemDropRemovesWholeStackAndEmitsGroundAdd(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("DropOwner", 0x01030171, 0x02040171, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1001, Vnum: 27001, Count: 3, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "drop-owner", 0x17171717, owner)
	if err := accounts.Save(accountstore.Account{Login: "drop-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed drop owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected item-drop runtime error: %v", err)
	}
	flow, enterOut := enterGameWithLoginTicket(t, runtime.SessionFactory(), "drop-owner", 0x17171717)
	if len(enterOut) < 5 {
		t.Fatalf("expected drop owner bootstrap frames, got %d", len(enterOut))
	}

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected item drop error: %v", err)
	}
	if len(out) != 4 {
		t.Fatalf("expected item drop to emit ITEM_DEL, QUICKSLOT_DEL, GROUND_ADD, and OWNERSHIP, got %d frames", len(out))
	}
	del, err := itemproto.DecodeDel(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode item drop del: %v", err)
	}
	if del.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("unexpected item drop del packet: %+v", del)
	}
	quickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode item drop quickslot del: %v", err)
	}
	if quickslotDel.Position != 2 {
		t.Fatalf("unexpected item drop quickslot del: %+v", quickslotDel)
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode item drop ground add: %v", err)
	}
	if ground.VID == 0 || ground.Vnum != 27001 || ground.X != owner.X || ground.Y != owner.Y || ground.Z != owner.Z {
		t.Fatalf("unexpected item drop ground add: %+v", ground)
	}
	ownership, err := itemproto.DecodeOwnership(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode item drop ownership: %v", err)
	}
	if ownership != (itemproto.OwnershipPacket{VID: ground.VID, OwnerName: owner.Name}) {
		t.Fatalf("unexpected item drop ownership: got %+v want vid %d owner %q", ownership, ground.VID, owner.Name)
	}

	account, err := accounts.Load("drop-owner")
	if err != nil {
		t.Fatalf("load drop owner account: %v", err)
	}
	if len(account.Characters) != 1 {
		t.Fatalf("expected one persisted drop owner, got %+v", account)
	}
	if len(account.Characters[0].Inventory) != 0 {
		t.Fatalf("expected whole-stack drop to clear persisted inventory, got %#v", account.Characters[0].Inventory)
	}
	if len(account.Characters[0].Quickslots) != 0 {
		t.Fatalf("expected whole-stack drop to clear persisted item quickslot, got %#v", account.Characters[0].Quickslots)
	}
}

func TestGameRuntimeItemDropStaleAfterReclaimSuppressesGroundFrames(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("DropStale", 0x01030172, 0x02040172, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1002, Vnum: 27001, Count: 3, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	issuePeerTicket(t, ticketStore, "drop-stale", 0x17171718, owner)
	if err := accounts.Save(accountstore.Account{Login: "drop-stale", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed stale drop owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected stale item-drop runtime error: %v", err)
	}
	staleFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "drop-stale", 0x17171718)
	closeSessionFlow(t, staleFlow)

	issuePeerTicket(t, ticketStore, "drop-stale", 0x17171719, owner)
	replacementFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "drop-stale", 0x17171719)
	defer closeSessionFlow(t, replacementFlow)

	staleOut, err := staleFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected stale item-drop packet error: %v", err)
	}
	if len(staleOut) != 2 {
		t.Fatalf("expected stale item drop to emit only self-local item and quickslot deletion frames, got %d", len(staleOut))
	}
	staleItemDel, err := itemproto.DecodeDel(decodeSingleFrame(t, staleOut[0]))
	if err != nil {
		t.Fatalf("decode stale item-drop item delete: %v", err)
	}
	if staleItemDel.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("unexpected stale item-drop item delete: %+v", staleItemDel)
	}
	staleQuickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, staleOut[1]))
	if err != nil {
		t.Fatalf("decode stale item-drop quickslot delete: %v", err)
	}
	if staleQuickslotDel.Position != 2 {
		t.Fatalf("unexpected stale item-drop quickslot delete: %+v", staleQuickslotDel)
	}
	if queued := flushServerFrames(t, replacementFlow); len(queued) != 0 {
		t.Fatalf("expected stale item drop to register no visible ground frames for replacement session, got %d", len(queued))
	}
	account, err := accounts.Load("drop-stale")
	if err != nil {
		t.Fatalf("load stale drop account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("expected stale item drop to leave authoritative inventory unchanged, got %#v", account.Characters[0].Inventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("expected stale item drop to leave authoritative quickslots unchanged, got %#v", account.Characters[0].Quickslots)
	}

	replacementOut, err := replacementFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected replacement item-drop packet error: %v", err)
	}
	if len(replacementOut) != 4 {
		t.Fatalf("expected replacement item drop to emit authoritative item, quickslot, ground add, and ownership frames, got %d", len(replacementOut))
	}
	replacementGround, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, replacementOut[2]))
	if err != nil {
		t.Fatalf("decode replacement item-drop ground add: %v", err)
	}
	if replacementGround.VID == 0 || replacementGround.Vnum != 27001 {
		t.Fatalf("unexpected replacement item-drop ground add: %+v", replacementGround)
	}
}

func TestGameRuntimeItemDropGroundVIDCollisionFailsClosedWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	first := peerVisibilityCharacter("DropGroundCollisionOne", 0x010301aa, 0x020401aa, 1100, 2100, 0, 101, 201)
	first.Inventory = []inventory.ItemInstance{{ID: 2001, Vnum: 27001, Count: 1, Slot: 5}}
	second := peerVisibilityCharacter("DropGroundCollisionTwo", 0x010301ab, first.VID^uint32(6)^uint32(8), 1100, 2100, 0, 101, 201)
	second.Inventory = []inventory.ItemInstance{{ID: 2002, Vnum: 27001, Count: 1, Slot: 7}}
	issuePeerTicket(t, ticketStore, "drop-ground-collision-one", 0xaaaa0001, first)
	issuePeerTicket(t, ticketStore, "drop-ground-collision-two", 0xaaaa0002, second)
	if err := accounts.Save(accountstore.Account{Login: "drop-ground-collision-one", Empire: first.Empire, Characters: cloneCharacters([]loginticket.Character{first})}); err != nil {
		t.Fatalf("seed first ground-collision account: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: "drop-ground-collision-two", Empire: second.Empire, Characters: cloneCharacters([]loginticket.Character{second})}); err != nil {
		t.Fatalf("seed second ground-collision account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected ground-collision runtime error: %v", err)
	}
	flowFirst, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "drop-ground-collision-one", 0xaaaa0001)
	defer closeSessionFlow(t, flowFirst)
	flowSecond, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "drop-ground-collision-two", 0xaaaa0002)
	defer closeSessionFlow(t, flowSecond)
	if queued := flushServerFrames(t, flowFirst); len(queued) != 3 {
		t.Fatalf("expected first collision session to receive second peer entry frames before drop attempts, got %d", len(queued))
	}
	if queued := flushServerFrames(t, flowSecond); len(queued) != 0 {
		t.Fatalf("expected second collision session to start with no queued frames, got %d", len(queued))
	}

	firstOut, err := flowFirst.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected first ground-collision drop error: %v", err)
	}
	if len(firstOut) != 3 {
		t.Fatalf("expected first drop to emit ITEM_DEL, GROUND_ADD, and OWNERSHIP, got %d", len(firstOut))
	}
	firstGround, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, firstOut[1]))
	if err != nil {
		t.Fatalf("decode first ground-collision ground add: %v", err)
	}
	if firstGround.VID != bootstrapGroundItemVID(first, 5) || firstGround.VID != bootstrapGroundItemVID(second, 7) {
		t.Fatalf("test setup did not create a deterministic ground vid collision: first=%d second=%d ground=%d", bootstrapGroundItemVID(first, 5), bootstrapGroundItemVID(second, 7), firstGround.VID)
	}
	if queued := flushServerFrames(t, flowSecond); len(queued) != 2 {
		t.Fatalf("expected second collision session to receive first ground visibility before collision attempt, got %d", len(queued))
	}

	secondOut, err := flowSecond.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(7)})))
	if err != nil {
		t.Fatalf("unexpected colliding ground drop error: %v", err)
	}
	if len(secondOut) != 0 {
		t.Fatalf("expected colliding ground drop to fail closed with no frames, got %d", len(secondOut))
	}
	if queued := flushServerFrames(t, flowFirst); len(queued) != 0 {
		t.Fatalf("expected no queued peer frames after colliding ground drop rejection, got %d", len(queued))
	}

	account, err := accounts.Load("drop-ground-collision-two")
	if err != nil {
		t.Fatalf("load second ground-collision account: %v", err)
	}
	if len(account.Characters) != 1 {
		t.Fatalf("expected one second ground-collision character, got %+v", account)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, second.Inventory) {
		t.Fatalf("colliding ground drop mutated persisted inventory: got %#v want %#v", account.Characters[0].Inventory, second.Inventory)
	}
	inventorySnapshot, ok := runtime.InventorySnapshot(second.Name)
	if !ok {
		t.Fatal("expected second ground-collision live inventory snapshot")
	}
	wantLiveInventory := []InventoryItemSnapshot{{ID: 2002, Vnum: 27001, Count: 1, Slot: 7}}
	if !reflect.DeepEqual(inventorySnapshot.Inventory, wantLiveInventory) {
		t.Fatalf("colliding ground drop mutated live inventory: got %#v want %#v", inventorySnapshot.Inventory, wantLiveInventory)
	}
}

func TestGameRuntimeGroundPickupDistanceOverflow(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("OverflowPickup", 0x01030174, 0x02040174, -1<<31, 0, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1004, Vnum: 27001, Count: 3, Slot: 5}}
	issuePeerTicket(t, ticketStore, "overflow-pickup", 0x74747474, owner)
	if err := accounts.Save(accountstore.Account{Login: "overflow-pickup", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatal(err)
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatal(err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "overflow-pickup", 0x74747474)
	defer closeSessionFlow(t, flow)
	drop, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil || len(drop) != 3 {
		t.Fatalf("drop: %v, frames %d", err, len(drop))
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, drop[1]))
	if err != nil {
		t.Fatal(err)
	}
	move := func(x int32) {
		t.Helper()
		out, err := flow.HandleClientFrame(decodeSingleFrame(t, movep.EncodeMove(movep.MovePacket{X: x, Y: 0, Time: 0x40414243})))
		if err != nil || !ownerMoveAckWithSpeed(t, out) {
			t.Fatalf("move to %d: %v, frames %d", x, err, len(out))
		}
	}
	move(1<<31 - 1)
	pick := func() [][]byte {
		t.Helper()
		out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientPickup(itemproto.ClientPickupPacket{VID: ground.VID})))
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if out := pick(); len(out) != 0 {
		t.Errorf("far pickup emitted %d frames", len(out))
	}
	if !runtime.sharedWorld.GroundItemExists(ground.VID) {
		t.Error("far pickup removed ground item")
	}
	account, err := accounts.Load("overflow-pickup")
	if err != nil {
		t.Fatal(err)
	}
	if len(account.Characters[0].Inventory) != 0 {
		t.Errorf("far pickup mutated inventory: %+v", account.Characters[0].Inventory)
	}
	if t.Failed() {
		return
	}
	move(-1<<31 + 300)
	out := pick()
	if len(out) != 3 {
		t.Fatalf("near pickup frames: %d", len(out))
	}
	del, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, out[0]))
	if err != nil || del.VID != ground.VID {
		t.Fatalf("ground del: %+v %v", del, err)
	}
	set, err := itemproto.DecodeSet(decodeSingleFrame(t, out[1]))
	if err != nil || set.Vnum != 27001 || set.Count != 3 {
		t.Fatalf("item set: %+v %v", set, err)
	}
	get, err := itemproto.DecodeGet(decodeSingleFrame(t, out[2]))
	if err != nil || get.Vnum != 27001 || get.Count != 3 {
		t.Fatalf("item get: %+v %v", get, err)
	}
	if runtime.sharedWorld.GroundItemExists(ground.VID) {
		t.Fatal("near pickup did not remove reward")
	}
	account, err = accounts.Load("overflow-pickup")
	if err != nil || len(account.Characters[0].Inventory) != 1 || account.Characters[0].Inventory[0].Vnum != 27001 || account.Characters[0].Inventory[0].Count != 3 {
		t.Fatalf("persisted pickup: %+v %v", account, err)
	}
}

func TestGameRuntimeItemPickupDoesNotQueueDuplicateCollectorGroundDel(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PickupNoDup", 0x01030174, 0x02040174, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1004, Vnum: 27001, Count: 3, Slot: 5}}
	issuePeerTicket(t, ticketStore, "pickup-no-dup", 0x74747474, owner)
	if err := accounts.Save(accountstore.Account{Login: "pickup-no-dup", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed pickup no-duplicate account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected pickup no-duplicate runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "pickup-no-dup", 0x74747474)
	defer closeSessionFlow(t, flow)

	dropOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected item drop before pickup: %v", err)
	}
	if len(dropOut) != 3 {
		t.Fatalf("expected drop without quickslot to emit ITEM_DEL, GROUND_ADD, and OWNERSHIP, got %d frames", len(dropOut))
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, dropOut[1]))
	if err != nil {
		t.Fatalf("decode dropped ground item: %v", err)
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no queued frames after self drop registration, got %d", len(queued))
	}

	pickupOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientPickup(itemproto.ClientPickupPacket{VID: ground.VID})))
	if err != nil {
		t.Fatalf("unexpected item pickup error: %v", err)
	}
	if len(pickupOut) != 3 {
		t.Fatalf("expected pickup to emit GROUND_DEL, ITEM_SET, and ITEM_GET directly, got %d frames", len(pickupOut))
	}
	groundDel, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, pickupOut[0]))
	if err != nil {
		t.Fatalf("decode pickup ground del: %v", err)
	}
	if groundDel.VID != ground.VID {
		t.Fatalf("unexpected pickup ground del: got %+v want vid %d", groundDel, ground.VID)
	}
	set, err := itemproto.DecodeSet(decodeSingleFrame(t, pickupOut[1]))
	if err != nil {
		t.Fatalf("decode pickup item set: %v", err)
	}
	if set.Position != itemproto.InventoryPosition(5) || set.Vnum != 27001 || set.Count != 3 {
		t.Fatalf("unexpected pickup item set: %+v", set)
	}
	get, err := itemproto.DecodeGet(decodeSingleFrame(t, pickupOut[2]))
	if err != nil {
		t.Fatalf("decode pickup item get: %v", err)
	}
	if get.Vnum != 27001 || get.Count != 3 {
		t.Fatalf("unexpected pickup item get: %+v", get)
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no duplicate queued collector ground-del after direct pickup response, got %d frames", len(queued))
	}
}

func TestGameRuntimeItemPickupMergedStackRefreshCarriesTemplateDisplayMetadata(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PickupDisplayAttrs", 0x0103018e, 0x0204018e, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 1005, Vnum: 27006, Count: 198, Slot: 2},
		{ID: 1006, Vnum: 27006, Count: 2, Slot: 5},
	}
	issuePeerTicket(t, ticketStore, "pickup-display-attrs", 0x8e8e8e8e, owner)
	if err := accounts.Save(accountstore.Account{Login: "pickup-display-attrs", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed pickup display-metadata account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27006,
		Name:      "Socketed Pickup Potion",
		Stackable: true,
		MaxCount:  200,
		Sockets:   itemcatalog.SocketValues{101, -202, 303},
		Attributes: itemcatalog.AttributeValues{
			{Type: 5, Value: 66},
			{Type: 10, Value: -8},
		},
	}})

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected pickup display-metadata runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "pickup-display-attrs", 0x8e8e8e8e)
	defer closeSessionFlow(t, flow)

	dropOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected display-metadata item drop before pickup: %v", err)
	}
	if len(dropOut) != 3 {
		t.Fatalf("expected display-metadata drop to emit ITEM_DEL, GROUND_ADD, and OWNERSHIP, got %d frames", len(dropOut))
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, dropOut[1]))
	if err != nil {
		t.Fatalf("decode display-metadata dropped ground item: %v", err)
	}

	pickupOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientPickup(itemproto.ClientPickupPacket{VID: ground.VID})))
	if err != nil {
		t.Fatalf("unexpected display-metadata item pickup error: %v", err)
	}
	if len(pickupOut) != 3 {
		t.Fatalf("expected display-metadata pickup to emit GROUND_DEL, ITEM_UPDATE, and ITEM_GET, got %d frames", len(pickupOut))
	}
	update, err := itemproto.DecodeUpdate(decodeSingleFrame(t, pickupOut[1]))
	if err != nil {
		t.Fatalf("decode pickup merged-stack update: %v", err)
	}
	if update.Position != itemproto.InventoryPosition(2) || update.Count != 200 {
		t.Fatalf("unexpected pickup merged-stack update identity/count: %+v", update)
	}
	wantSockets := [itemproto.ItemSocketCount]int32{101, -202, 303}
	if update.Sockets != wantSockets {
		t.Fatalf("expected template-authored pickup update sockets %+v, got %+v", wantSockets, update.Sockets)
	}
	wantAttributes := [itemproto.ItemAttributeCount]itemproto.Attribute{{Type: 5, Value: 66}, {Type: 10, Value: -8}}
	if update.Attributes != wantAttributes {
		t.Fatalf("expected template-authored pickup update attributes %+v, got %+v", wantAttributes, update.Attributes)
	}
	account, err := accounts.Load("pickup-display-attrs")
	if err != nil {
		t.Fatalf("load pickup display-metadata account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{{ID: 1005, Vnum: 27006, Count: 200, Slot: 2}}
	if !reflect.DeepEqual(account.Characters[0].Inventory, wantInventory) {
		t.Fatalf("expected pickup merge to persist filled target stack, got %#v", account.Characters[0].Inventory)
	}
}

func TestGameRuntimeItemPickupUsesTemplateAuthoredPickupRange(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PickupLongRange", 0x010301af, 0x020401af, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1040, Vnum: 27021, Count: 1, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 9, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "pickup-long-range", 0xafafafaf, owner)
	if err := accounts.Save(accountstore.Account{Login: "pickup-long-range", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed long-range pickup account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:        27021,
		Name:        "Long Range Pickup Potion",
		Stackable:   true,
		MaxCount:    200,
		PickupRange: 500,
	}})

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected long-range pickup runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "pickup-long-range", 0xafafafaf)
	defer closeSessionFlow(t, flow)

	dropOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected item drop before long-range pickup: %v", err)
	}
	if len(dropOut) != 4 {
		t.Fatalf("expected long-range drop to emit ITEM_DEL, QUICKSLOT_DEL, GROUND_ADD, and OWNERSHIP, got %d frames", len(dropOut))
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, dropOut[2]))
	if err != nil {
		t.Fatalf("decode long-range dropped ground item: %v", err)
	}
	moveOut, err := flow.HandleClientFrame(decodeSingleFrame(t, movep.EncodeMove(movep.MovePacket{X: owner.X + 400, Y: owner.Y, Time: 0x40414243})))
	if err != nil {
		t.Fatalf("unexpected long-range pickup move error: %v", err)
	}
	if !ownerMoveAckWithSpeed(t, moveOut) {
		t.Fatalf("expected long-range pickup move ack, got %d frames", len(moveOut))
	}
	pickupOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientPickup(itemproto.ClientPickupPacket{VID: ground.VID})))
	if err != nil {
		t.Fatalf("unexpected long-range item pickup error: %v", err)
	}
	if len(pickupOut) != 3 {
		t.Fatalf("expected template-authored long-range pickup to emit GROUND_DEL, ITEM_SET, and ITEM_GET, got %d frames", len(pickupOut))
	}
	groundDel, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, pickupOut[0]))
	if err != nil {
		t.Fatalf("decode long-range pickup ground del: %v", err)
	}
	if groundDel.VID != ground.VID {
		t.Fatalf("unexpected long-range pickup ground del: %+v", groundDel)
	}
	set, err := itemproto.DecodeSet(decodeSingleFrame(t, pickupOut[1]))
	if err != nil {
		t.Fatalf("decode long-range pickup item set: %v", err)
	}
	if set.Position != itemproto.InventoryPosition(5) || set.Vnum != 27021 || set.Count != 1 {
		t.Fatalf("unexpected long-range pickup item set: %+v", set)
	}
	get, err := itemproto.DecodeGet(decodeSingleFrame(t, pickupOut[2]))
	if err != nil {
		t.Fatalf("decode long-range pickup item get: %v", err)
	}
	if get.Vnum != 27021 || get.Count != 1 {
		t.Fatalf("unexpected long-range pickup item get: %+v", get)
	}
	if runtime.sharedWorld.GroundItemExists(ground.VID) {
		t.Fatalf("expected long-range pickup to remove ground item %d", ground.VID)
	}
}

func TestGameRuntimeItemPickupTemplateAuthoredShortRangeFailsClosed(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PickupShortRange", 0x010301b2, 0x020401b2, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1041, Vnum: 27022, Count: 1, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 9, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "pickup-short-range", 0xb2b2b2b2, owner)
	if err := accounts.Save(accountstore.Account{Login: "pickup-short-range", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed short-range pickup account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:        27022,
		Name:        "Short Range Pickup Potion",
		Stackable:   true,
		MaxCount:    200,
		PickupRange: 100,
	}})

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected short-range pickup runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "pickup-short-range", 0xb2b2b2b2)
	defer closeSessionFlow(t, flow)

	dropOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected item drop before short-range pickup: %v", err)
	}
	if len(dropOut) != 4 {
		t.Fatalf("expected short-range drop to emit ITEM_DEL, QUICKSLOT_DEL, GROUND_ADD, and OWNERSHIP, got %d frames", len(dropOut))
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, dropOut[2]))
	if err != nil {
		t.Fatalf("decode short-range dropped ground item: %v", err)
	}
	moveOut, err := flow.HandleClientFrame(decodeSingleFrame(t, movep.EncodeMove(movep.MovePacket{X: owner.X + 200, Y: owner.Y, Time: 0x50515253})))
	if err != nil {
		t.Fatalf("unexpected short-range pickup move error: %v", err)
	}
	if !ownerMoveAckWithSpeed(t, moveOut) {
		t.Fatalf("expected short-range pickup move ack, got %d frames", len(moveOut))
	}

	pickupOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientPickup(itemproto.ClientPickupPacket{VID: ground.VID})))
	if err != nil {
		t.Fatalf("unexpected short-range item pickup error: %v", err)
	}
	if len(pickupOut) != 0 {
		t.Fatalf("expected template-authored short-range pickup to fail closed with no frames, got %d", len(pickupOut))
	}
	if !runtime.sharedWorld.GroundItemExists(ground.VID) {
		t.Fatalf("expected short-range rejected pickup to leave ground item %d pending", ground.VID)
	}
	account, err := accounts.Load("pickup-short-range")
	if err != nil {
		t.Fatalf("load short-range pickup account: %v", err)
	}
	if len(account.Characters[0].Inventory) != 0 {
		t.Fatalf("expected rejected short-range pickup to leave inventory empty after drop, got %#v", account.Characters[0].Inventory)
	}
}

func TestGameRuntimeItemDropDeletesAllSourceItemQuickslots(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("DropMultiQuickslot", 0x0103017e, 0x0204017e, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1008, Vnum: 27001, Count: 3, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 4, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 6, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	issuePeerTicket(t, ticketStore, "drop-multi-quickslot", 0x7e7e7e7e, owner)
	if err := accounts.Save(accountstore.Account{Login: "drop-multi-quickslot", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed multi-quickslot drop owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected multi-quickslot item-drop runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "drop-multi-quickslot", 0x7e7e7e7e)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected multi-quickslot item drop error: %v", err)
	}
	if len(out) != 5 {
		t.Fatalf("expected item drop to emit ITEM_DEL, two QUICKSLOT_DEL frames, GROUND_ADD, and OWNERSHIP, got %d frames", len(out))
	}
	if _, err := itemproto.DecodeDel(decodeSingleFrame(t, out[0])); err != nil {
		t.Fatalf("decode multi-quickslot item drop del: %v", err)
	}
	firstQuickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode first multi-quickslot item drop quickslot del: %v", err)
	}
	secondQuickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode second multi-quickslot item drop quickslot del: %v", err)
	}
	if firstQuickslotDel.Position != 2 || secondQuickslotDel.Position != 4 {
		t.Fatalf("expected deterministic source item quickslot deletes at positions 2 and 4, got %+v and %+v", firstQuickslotDel, secondQuickslotDel)
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode multi-quickslot item drop ground add: %v", err)
	}
	ownership, err := itemproto.DecodeOwnership(decodeSingleFrame(t, out[4]))
	if err != nil {
		t.Fatalf("decode multi-quickslot item drop ownership: %v", err)
	}
	if ownership != (itemproto.OwnershipPacket{VID: ground.VID, OwnerName: owner.Name}) {
		t.Fatalf("unexpected multi-quickslot item drop ownership: got %+v want vid %d owner %q", ownership, ground.VID, owner.Name)
	}

	account, err := accounts.Load("drop-multi-quickslot")
	if err != nil {
		t.Fatalf("load multi-quickslot drop owner account: %v", err)
	}
	if len(account.Characters[0].Inventory) != 0 {
		t.Fatalf("expected multi-quickslot whole-stack drop to clear persisted inventory, got %#v", account.Characters[0].Inventory)
	}
	wantQuickslots := []loginticket.Quickslot{{Position: 6, Type: quickslotproto.TypeSkill, Slot: 5}}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, wantQuickslots) {
		t.Fatalf("expected multi-quickslot whole-stack drop to clear only source item quickslots, got %#v", account.Characters[0].Quickslots)
	}
}

func TestGameRuntimeItemDrop2PartialStackKeepsSourceItemQuickslots(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("DropPartialQuickslot", 0x0103019f, 0x0204019f, 1250, 2250, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1031, Vnum: 27001, Count: 5, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	issuePeerTicket(t, ticketStore, "drop-partial-quickslot", 0x9f9f9f9f, owner)
	if err := accounts.Save(accountstore.Account{Login: "drop-partial-quickslot", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed partial-count drop owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected partial-count item-drop2 runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "drop-partial-quickslot", 0x9f9f9f9f)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop2(itemproto.ClientDrop2Packet{Position: itemproto.InventoryPosition(5), Count: 2})))
	if err != nil {
		t.Fatalf("unexpected partial-count item drop2 error: %v", err)
	}
	if len(out) != 3 {
		t.Fatalf("expected partial-count drop to emit ITEM_UPDATE, GROUND_ADD, and OWNERSHIP without quickslot deletes, got %d frames", len(out))
	}
	update, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode partial-count item drop2 update: %v", err)
	}
	if update.Position != itemproto.InventoryPosition(5) || update.Count != 3 {
		t.Fatalf("unexpected partial-count item drop2 update: %+v", update)
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode partial-count item drop2 ground add: %v", err)
	}
	if ground.VID == 0 || ground.Vnum != 27001 || ground.X != owner.X || ground.Y != owner.Y || ground.Z != owner.Z {
		t.Fatalf("unexpected partial-count item drop2 ground add: %+v", ground)
	}
	ownership, err := itemproto.DecodeOwnership(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode partial-count item drop2 ownership: %v", err)
	}
	if ownership != (itemproto.OwnershipPacket{VID: ground.VID, OwnerName: owner.Name}) {
		t.Fatalf("unexpected partial-count item drop2 ownership: got %+v want vid %d owner %q", ownership, ground.VID, owner.Name)
	}

	account, err := accounts.Load("drop-partial-quickslot")
	if err != nil {
		t.Fatalf("load partial-count drop owner account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{{ID: 1031, Vnum: 27001, Count: 3, Slot: 5}}
	if !reflect.DeepEqual(account.Characters[0].Inventory, wantInventory) {
		t.Fatalf("expected partial-count drop to persist reduced source stack, got %#v", account.Characters[0].Inventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("expected partial-count drop to preserve quickslots while source remains occupied, got %#v", account.Characters[0].Quickslots)
	}
}

func TestGameRuntimeItemDrop2PartialStackRefreshCarriesTemplateDisplayMetadata(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("DropDisplayAttrs", 0x0103019e, 0x0204019e, 1250, 2250, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1030, Vnum: 27005, Count: 5, Slot: 5}}
	issuePeerTicket(t, ticketStore, "drop-display-attrs", 0x9e9e9e9e, owner)
	if err := accounts.Save(accountstore.Account{Login: "drop-display-attrs", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed display-metadata partial drop owner account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27005,
		Name:      "Socketed Drop Potion",
		Stackable: true,
		MaxCount:  200,
		Sockets:   itemcatalog.SocketValues{11, -22, 33},
		Attributes: itemcatalog.AttributeValues{
			{Type: 4, Value: 55},
			{Type: 9, Value: -7},
		},
	}})

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected display-metadata item-drop2 runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "drop-display-attrs", 0x9e9e9e9e)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop2(itemproto.ClientDrop2Packet{Position: itemproto.InventoryPosition(5), Count: 2})))
	if err != nil {
		t.Fatalf("unexpected display-metadata item-drop2 error: %v", err)
	}
	if len(out) != 3 {
		t.Fatalf("expected display-metadata partial drop to emit ITEM_UPDATE, GROUND_ADD, and OWNERSHIP, got %d frames", len(out))
	}
	update, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode display-metadata partial drop update: %v", err)
	}
	if update.Position != itemproto.InventoryPosition(5) || update.Count != 3 {
		t.Fatalf("unexpected display-metadata partial drop update identity/count: %+v", update)
	}
	wantSockets := [itemproto.ItemSocketCount]int32{11, -22, 33}
	if update.Sockets != wantSockets {
		t.Fatalf("expected template-authored drop update sockets %+v, got %+v", wantSockets, update.Sockets)
	}
	wantAttributes := [itemproto.ItemAttributeCount]itemproto.Attribute{{Type: 4, Value: 55}, {Type: 9, Value: -7}}
	if update.Attributes != wantAttributes {
		t.Fatalf("expected template-authored drop update attributes %+v, got %+v", wantAttributes, update.Attributes)
	}
}

func TestGameRuntimeItemDropRejectsAtBootstrapHPFloorWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("DropDeadOwner", 0x0103017d, 0x0204017d, 1100, 2100, 0, 101, 201)
	owner.Points[bootstrapPlayerPointValueIndex] = 0
	owner.Inventory = []inventory.ItemInstance{{ID: 1007, Vnum: 27001, Count: 3, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "drop-dead-owner", 0x7d7d7d7d, owner)
	if err := accounts.Save(accountstore.Account{Login: "drop-dead-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed hp-floor drop owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected hp-floor item-drop runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "drop-dead-owner", 0x7d7d7d7d)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected hp-floor item drop error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected hp-floor item drop to emit no frames, got %d", len(out))
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no queued frames after hp-floor item drop rejection, got %d", len(queued))
	}

	account, err := accounts.Load("drop-dead-owner")
	if err != nil {
		t.Fatalf("load hp-floor drop owner account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("hp-floor item drop mutated inventory: got %+v want %+v", account.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("hp-floor item drop mutated quickslots: got %+v want %+v", account.Characters[0].Quickslots, owner.Quickslots)
	}
}

func TestGameRuntimeItemDrop2NormalizesZeroCountToWholeStackAndClearsItemQuickslot(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("DropZeroOwner", 0x01030193, 0x02040193, 1250, 2250, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1021, Vnum: 27001, Count: 5, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	issuePeerTicket(t, ticketStore, "drop-zero-owner", 0x39393939, owner)
	if err := accounts.Save(accountstore.Account{Login: "drop-zero-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed zero-count drop owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected zero-count item-drop2 runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "drop-zero-owner", 0x39393939)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop2(itemproto.ClientDrop2Packet{Position: itemproto.InventoryPosition(5), Count: 0})))
	if err != nil {
		t.Fatalf("unexpected zero-count item drop2 error: %v", err)
	}
	if len(out) != 4 {
		t.Fatalf("expected zero-count drop to emit ITEM_DEL, QUICKSLOT_DEL, GROUND_ADD, and OWNERSHIP, got %d frames", len(out))
	}
	del, err := itemproto.DecodeDel(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode zero-count item drop2 del: %v", err)
	}
	if del.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("unexpected zero-count item drop2 del: %+v", del)
	}
	quickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode zero-count item drop2 quickslot del: %v", err)
	}
	if quickslotDel.Position != 2 {
		t.Fatalf("unexpected zero-count item drop2 quickslot del: %+v", quickslotDel)
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode zero-count item drop2 ground add: %v", err)
	}
	if ground.VID == 0 || ground.Vnum != 27001 || ground.X != owner.X || ground.Y != owner.Y || ground.Z != owner.Z {
		t.Fatalf("unexpected zero-count item drop2 ground add: %+v", ground)
	}
	ownership, err := itemproto.DecodeOwnership(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode zero-count item drop2 ownership: %v", err)
	}
	if ownership != (itemproto.OwnershipPacket{VID: ground.VID, OwnerName: owner.Name}) {
		t.Fatalf("unexpected zero-count item drop2 ownership: got %+v want vid %d owner %q", ownership, ground.VID, owner.Name)
	}

	account, err := accounts.Load("drop-zero-owner")
	if err != nil {
		t.Fatalf("load zero-count drop owner account: %v", err)
	}
	if len(account.Characters[0].Inventory) != 0 {
		t.Fatalf("expected zero-count drop to remove the whole stack, got %#v", account.Characters[0].Inventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, []loginticket.Quickslot{{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5}}) {
		t.Fatalf("expected zero-count drop to clear only the item quickslot, got %#v", account.Characters[0].Quickslots)
	}
}

func TestGameRuntimeItemDrop2PartialCountPreservesItemQuickslot(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("DropPartialOwner", 0x01030195, 0x02040195, 1250, 2250, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1023, Vnum: 27001, Count: 5, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	issuePeerTicket(t, ticketStore, "drop-partial-owner", 0x59595959, owner)
	if err := accounts.Save(accountstore.Account{Login: "drop-partial-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed partial-count drop owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected partial-count item-drop2 runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "drop-partial-owner", 0x59595959)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop2(itemproto.ClientDrop2Packet{Position: itemproto.InventoryPosition(5), Count: 2})))
	if err != nil {
		t.Fatalf("unexpected partial-count item drop2 error: %v", err)
	}
	if len(out) != 3 {
		t.Fatalf("expected partial-count drop to emit ITEM_UPDATE, GROUND_ADD, and OWNERSHIP, got %d frames", len(out))
	}
	update, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode partial-count item drop2 update: %v", err)
	}
	if update.Position != itemproto.InventoryPosition(5) || update.Count != 3 {
		t.Fatalf("unexpected partial-count item drop2 update: %+v", update)
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode partial-count item drop2 ground add: %v", err)
	}
	if ground.VID == 0 || ground.Vnum != 27001 || ground.X != owner.X || ground.Y != owner.Y || ground.Z != owner.Z {
		t.Fatalf("unexpected partial-count item drop2 ground add: %+v", ground)
	}
	ownership, err := itemproto.DecodeOwnership(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode partial-count item drop2 ownership: %v", err)
	}
	if ownership != (itemproto.OwnershipPacket{VID: ground.VID, OwnerName: owner.Name}) {
		t.Fatalf("unexpected partial-count item drop2 ownership: got %+v want vid %d owner %q", ownership, ground.VID, owner.Name)
	}

	account, err := accounts.Load("drop-partial-owner")
	if err != nil {
		t.Fatalf("load partial-count drop owner account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, []inventory.ItemInstance{{ID: 1023, Vnum: 27001, Count: 3, Slot: 5}}) {
		t.Fatalf("expected partial-count drop to persist decremented stack, got %#v", account.Characters[0].Inventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("expected partial-count drop to preserve quickslots, got %#v", account.Characters[0].Quickslots)
	}
}

func TestGameRuntimeItemDrop2NormalizesOversizedCountToWholeStackAndClearsItemQuickslot(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("DropOversizedOwner", 0x01030192, 0x02040192, 1250, 2250, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1020, Vnum: 27001, Count: 5, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	issuePeerTicket(t, ticketStore, "drop-oversized-owner", 0x29292929, owner)
	if err := accounts.Save(accountstore.Account{Login: "drop-oversized-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed oversized drop owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected oversized item-drop2 runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "drop-oversized-owner", 0x29292929)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop2(itemproto.ClientDrop2Packet{Position: itemproto.InventoryPosition(5), Count: 9})))
	if err != nil {
		t.Fatalf("unexpected oversized item drop2 error: %v", err)
	}
	if len(out) != 4 {
		t.Fatalf("expected oversized counted drop to emit ITEM_DEL, QUICKSLOT_DEL, GROUND_ADD, and OWNERSHIP, got %d frames", len(out))
	}
	del, err := itemproto.DecodeDel(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode oversized item drop2 del: %v", err)
	}
	if del.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("unexpected oversized item drop2 del: %+v", del)
	}
	quickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode oversized item drop2 quickslot del: %v", err)
	}
	if quickslotDel.Position != 2 {
		t.Fatalf("unexpected oversized item drop2 quickslot del: %+v", quickslotDel)
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode oversized item drop2 ground add: %v", err)
	}
	if ground.VID == 0 || ground.Vnum != 27001 || ground.X != owner.X || ground.Y != owner.Y || ground.Z != owner.Z {
		t.Fatalf("unexpected oversized item drop2 ground add: %+v", ground)
	}
	ownership, err := itemproto.DecodeOwnership(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode oversized item drop2 ownership: %v", err)
	}
	if ownership != (itemproto.OwnershipPacket{VID: ground.VID, OwnerName: owner.Name}) {
		t.Fatalf("unexpected oversized item drop2 ownership: got %+v want vid %d owner %q", ownership, ground.VID, owner.Name)
	}

	account, err := accounts.Load("drop-oversized-owner")
	if err != nil {
		t.Fatalf("load oversized drop owner account: %v", err)
	}
	if len(account.Characters[0].Inventory) != 0 {
		t.Fatalf("expected oversized drop to remove the whole stack, got %#v", account.Characters[0].Inventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, []loginticket.Quickslot{{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5}}) {
		t.Fatalf("expected oversized drop to clear only the item quickslot, got %#v", account.Characters[0].Quickslots)
	}
}

func TestGameRuntimeItemDropRejectsTransferGuardTemplatesWithoutMutation(t *testing.T) {
	cases := []struct {
		name        string
		login       string
		template    itemcatalog.Template
		wantMessage string
	}{
		{
			name:        "anti-drop",
			login:       "drop-anti-drop",
			template:    itemcatalog.Template{Vnum: 27003, Name: "Bound Drop Potion", Stackable: true, MaxCount: 200, AntiDrop: true},
			wantMessage: itemDropRejectedInfoMessage,
		},
		{
			name:        "anti-drop authored message",
			login:       "drop-anti-drop-message",
			template:    itemcatalog.Template{Vnum: 27003, Name: "Sealed Drop Potion", Stackable: true, MaxCount: 200, AntiDrop: true, DropRejectText: "The seal prevents dropping this item."},
			wantMessage: "The seal prevents dropping this item.",
		},
		{
			name:        "anti-give",
			login:       "drop-anti-give",
			template:    itemcatalog.Template{Vnum: 27003, Name: "Bound Give Potion", Stackable: true, MaxCount: 200, AntiGive: true},
			wantMessage: itemDropRejectedInfoMessage,
		},
		{
			name:        "anti-sell",
			login:       "drop-anti-sell",
			template:    itemcatalog.Template{Vnum: 27003, Name: "Bound Sell Potion", Stackable: true, MaxCount: 200, AntiSell: true},
			wantMessage: itemDropRejectedInfoMessage,
		},
	}

	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("DropTransferGuard", 0x01030194+uint32(index), 0x02040194+uint32(index), 1250, 2250, 0, 101, 201)
			owner.Inventory = []inventory.ItemInstance{{ID: uint64(1022 + index), Vnum: 27003, Count: 4, Slot: 5}}
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
			issuePeerTicket(t, ticketStore, tc.login, 0x49494949+uint32(index), owner)
			if err := accounts.Save(accountstore.Account{Login: tc.login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed %s drop owner account: %v", tc.name, err)
			}

			runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(
				config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
				ticketStore,
				accounts,
				nil,
				newItemTemplateStore(t, []itemcatalog.Template{tc.template}),
			)
			if err != nil {
				t.Fatalf("unexpected %s item-drop runtime error: %v", tc.name, err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), tc.login, 0x49494949+uint32(index))

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop2(itemproto.ClientDrop2Packet{Position: itemproto.InventoryPosition(5), Count: 1})))
			if err != nil {
				t.Fatalf("unexpected %s item drop2 error: %v", tc.name, err)
			}
			if len(out) != 1 {
				t.Fatalf("expected %s item drop to emit one rejection info frame, got %d", tc.name, len(out))
			}
			info, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
			if err != nil {
				t.Fatalf("decode %s drop info chat: %v", tc.name, err)
			}
			if info.Type != chatproto.ChatTypeInfo || info.VID != 0 || info.Message != tc.wantMessage {
				t.Fatalf("unexpected %s drop rejection chat: %+v", tc.name, info)
			}
			if queued := flushServerFrames(t, flow); len(queued) != 0 {
				t.Fatalf("expected no queued frames after %s drop rejection, got %d", tc.name, len(queued))
			}
			account, err := accounts.Load(tc.login)
			if err != nil {
				t.Fatalf("load %s drop account: %v", tc.name, err)
			}
			if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("%s drop mutated inventory: got %#v want %#v", tc.name, account.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("%s drop mutated quickslots: got %#v want %#v", tc.name, account.Characters[0].Quickslots, owner.Quickslots)
			}
		})
	}
}

func TestRuntimeTemplateDropRejectTextUsesTemplateMetadataWithFallback(t *testing.T) {
	selectedPlayer := player.NewRuntime(loginticket.Character{ID: 0x01030102, VID: 0x02040102, Name: "PeerTwo", Level: 5}, player.SessionLink{Login: "peer-two", CharacterIndex: 1})
	if got, ok := runtimeTemplateDropRejectText(itemcatalog.Template{Vnum: 27003, Name: "Bound Drop Potion", Stackable: true, MaxCount: 200, AntiDrop: true}, selectedPlayer); !ok || got != itemDropRejectedInfoMessage {
		t.Fatalf("expected default drop rejection message, got %q ok=%v", got, ok)
	}
	template := itemcatalog.Template{Vnum: 27003, Name: "Sealed Drop Potion", Stackable: true, MaxCount: 200, AntiDrop: true, DropRejectText: "The seal prevents dropping this item."}
	if got, ok := runtimeTemplateDropRejectText(template, selectedPlayer); !ok || got != template.DropRejectText {
		t.Fatalf("expected template-authored drop rejection message %q, got %q ok=%v", template.DropRejectText, got, ok)
	}
	levelTemplate := itemcatalog.Template{Vnum: 27004, Name: "Veteran Drop Potion", Stackable: true, MaxCount: 200, MinLevel: 10, DropRejectText: "You are not experienced enough to drop this item."}
	if got, ok := runtimeTemplateDropRejectText(levelTemplate, selectedPlayer); !ok || got != levelTemplate.DropRejectText {
		t.Fatalf("expected selected-character drop rejection message %q, got %q ok=%v", levelTemplate.DropRejectText, got, ok)
	}
	if got, ok := runtimeTemplateDropRejectText(itemcatalog.Template{Vnum: 27005, Name: "Silent Veteran Drop Potion", Stackable: true, MaxCount: 200, MinLevel: 10}, selectedPlayer); ok || got != "" {
		t.Fatalf("expected selected-character drop rejection without template text to stay silent, got %q ok=%v", got, ok)
	}
}

func TestGameRuntimeItemDropRejectsSelectedCharacterRestrictionsWithoutMutation(t *testing.T) {
	cases := []struct {
		name     string
		login    string
		job      uint8
		raceNum  uint16
		level    uint8
		template itemcatalog.Template
	}{
		{
			name:     "anti-warrior",
			login:    "drop-anti-warrior",
			job:      0,
			raceNum:  0,
			level:    1,
			template: itemcatalog.Template{Vnum: 27003, Name: "Warrior Restricted Drop Potion", Stackable: true, MaxCount: 200, AntiWarrior: true},
		},
		{
			name:     "anti-female",
			login:    "drop-anti-female",
			job:      1,
			raceNum:  1,
			level:    1,
			template: itemcatalog.Template{Vnum: 27003, Name: "Female Restricted Drop Potion", Stackable: true, MaxCount: 200, AntiFemale: true},
		},
		{
			name:     "min-level",
			login:    "drop-min-level",
			job:      0,
			raceNum:  0,
			level:    5,
			template: itemcatalog.Template{Vnum: 27003, Name: "Veteran Drop Potion", Stackable: true, MaxCount: 200, MinLevel: 10},
		},
	}

	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("DropRestricted", 0x0103019a+uint32(index), 0x0204019a+uint32(index), 1250, 2250, tc.raceNum, 101, 201)
			owner.Job = tc.job
			owner.RaceNum = tc.raceNum
			owner.Level = tc.level
			owner.Inventory = []inventory.ItemInstance{{ID: uint64(1032 + index), Vnum: 27003, Count: 4, Slot: 5}}
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
			issuePeerTicket(t, ticketStore, tc.login, 0x4a4a4a4a+uint32(index), owner)
			if err := accounts.Save(accountstore.Account{Login: tc.login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed %s drop owner account: %v", tc.name, err)
			}

			runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(
				config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
				ticketStore,
				accounts,
				nil,
				newItemTemplateStore(t, []itemcatalog.Template{tc.template}),
			)
			if err != nil {
				t.Fatalf("unexpected %s item-drop runtime error: %v", tc.name, err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), tc.login, 0x4a4a4a4a+uint32(index))
			defer closeSessionFlow(t, flow)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop2(itemproto.ClientDrop2Packet{Position: itemproto.InventoryPosition(5), Count: 1})))
			if err != nil {
				t.Fatalf("unexpected %s item drop2 error: %v", tc.name, err)
			}
			if len(out) != 0 {
				t.Fatalf("expected %s restricted item drop to emit no frames, got %d", tc.name, len(out))
			}
			if queued := flushServerFrames(t, flow); len(queued) != 0 {
				t.Fatalf("expected no queued frames after %s restricted drop, got %d", tc.name, len(queued))
			}
			account, err := accounts.Load(tc.login)
			if err != nil {
				t.Fatalf("load %s drop account: %v", tc.name, err)
			}
			if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("%s restricted drop mutated inventory: got %#v want %#v", tc.name, account.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("%s restricted drop mutated quickslots: got %#v want %#v", tc.name, account.Characters[0].Quickslots, owner.Quickslots)
			}
		})
	}
}

func TestGameRuntimeItemDropSelectedCharacterRestrictionUsesTemplateRejectText(t *testing.T) {
	for index, tc := range []struct {
		name   string
		packet []byte
	}{
		{name: "drop", packet: itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5)})},
		{name: "drop2", packet: itemproto.EncodeClientDrop2(itemproto.ClientDrop2Packet{Position: itemproto.InventoryPosition(5), Count: 1})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("DropRestrictText", 0x010301aa+uint32(index), 0x020401aa+uint32(index), 1250, 2250, 0, 101, 201)
			owner.Level = 5
			owner.Inventory = []inventory.ItemInstance{{ID: uint64(1042 + index), Vnum: 27033, Count: 4, Slot: 5}}
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
			login := "drop-restrict-text-" + tc.name
			issuePeerTicket(t, ticketStore, login, 0x4b4b4b4b+uint32(index), owner)
			if err := accounts.Save(accountstore.Account{Login: login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed %s drop reject-text account: %v", tc.name, err)
			}
			template := itemcatalog.Template{
				Vnum:           27033,
				Name:           "Veteran Drop Text Potion",
				Stackable:      true,
				MaxCount:       200,
				MinLevel:       10,
				DropRejectText: "You are not experienced enough to drop this item.",
			}
			runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(
				config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
				ticketStore,
				accounts,
				nil,
				newItemTemplateStore(t, []itemcatalog.Template{template}),
			)
			if err != nil {
				t.Fatalf("unexpected %s item-drop reject-text runtime error: %v", tc.name, err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x4b4b4b4b+uint32(index))
			defer closeSessionFlow(t, flow)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, tc.packet))
			if err != nil {
				t.Fatalf("unexpected %s item-drop reject-text error: %v", tc.name, err)
			}
			if len(out) != 1 {
				t.Fatalf("expected %s selected-character drop rejection to emit one info frame, got %d", tc.name, len(out))
			}
			info, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
			if err != nil {
				t.Fatalf("decode %s selected-character drop rejection info chat: %v", tc.name, err)
			}
			if info.Type != chatproto.ChatTypeInfo || info.VID != 0 || info.Message != template.DropRejectText {
				t.Fatalf("unexpected %s selected-character drop rejection chat: %+v", tc.name, info)
			}
			if queued := flushServerFrames(t, flow); len(queued) != 0 {
				t.Fatalf("expected no queued frames after %s selected-character drop rejection, got %d", tc.name, len(queued))
			}
			account, err := accounts.Load(login)
			if err != nil {
				t.Fatalf("load %s drop reject-text account: %v", tc.name, err)
			}
			if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("%s selected-character drop rejection mutated inventory: got %#v want %#v", tc.name, account.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("%s selected-character drop rejection mutated quickslots: got %#v want %#v", tc.name, account.Characters[0].Quickslots, owner.Quickslots)
			}
		})
	}
}

func TestGameRuntimeItemDropRejectsLockedCarriedItemWithoutMutation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		packet []byte
	}{
		{name: "drop", packet: itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5)})},
		{name: "drop2", packet: itemproto.EncodeClientDrop2(itemproto.ClientDrop2Packet{Position: itemproto.InventoryPosition(5), Count: 1})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("DropLocked", 0x0103019b, 0x0204019b, 1250, 2250, 0, 101, 201)
			owner.Inventory = []inventory.ItemInstance{{ID: 1032, Vnum: 27001, Count: 5, Slot: 5, Locked: true}}
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
			login := "drop-locked-" + tc.name
			issuePeerTicket(t, ticketStore, login, 0x6b6b6b6b, owner)
			if err := accounts.Save(accountstore.Account{Login: login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed locked drop account: %v", err)
			}

			runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
			if err != nil {
				t.Fatalf("unexpected locked item-drop runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x6b6b6b6b)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, tc.packet))
			if err != nil {
				t.Fatalf("unexpected locked item drop error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected locked item drop to emit no frames, got %d", len(out))
			}
			if queued := flushServerFrames(t, flow); len(queued) != 0 {
				t.Fatalf("expected no queued frames after locked drop rejection, got %d", len(queued))
			}
			account, err := accounts.Load(login)
			if err != nil {
				t.Fatalf("load locked drop account: %v", err)
			}
			if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("locked drop mutated inventory: got %#v want %#v", account.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("locked drop mutated quickslots: got %#v want %#v", account.Characters[0].Quickslots, owner.Quickslots)
			}
		})
	}
}

func TestGameRuntimeItemDropRejectsDuplicateSlotOccupancyWithoutMutation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		packet []byte
	}{
		{name: "drop", packet: itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5)})},
		{name: "drop2", packet: itemproto.EncodeClientDrop2(itemproto.ClientDrop2Packet{Position: itemproto.InventoryPosition(5), Count: 1})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("DropDuplicateSlot", 0x0103019a, 0x0204019a, 1250, 2250, 0, 101, 201)
			owner.Inventory = []inventory.ItemInstance{
				{ID: 1030, Vnum: 27001, Count: 5, Slot: 5},
				{ID: 1031, Vnum: 27002, Count: 1, Slot: 5},
			}
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
			login := "drop-duplicate-slot-" + tc.name
			issuePeerTicketForRuntimeRecovery(t, ticketStore, login, 0x6a6a6a6a, owner)
			savePeerAccountForRuntimeRecovery(t, accounts, accountstore.Account{Login: login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})})

			runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
			if err != nil {
				t.Fatalf("unexpected duplicate-slot item-drop runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x6a6a6a6a)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, tc.packet))
			if err != nil {
				t.Fatalf("unexpected duplicate-slot item drop error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected duplicate-slot item drop to emit no frames, got %d", len(out))
			}
			if queued := flushServerFrames(t, flow); len(queued) != 0 {
				t.Fatalf("expected no queued frames after duplicate-slot drop rejection, got %d", len(queued))
			}
			account, err := accounts.Load(login)
			if err != nil {
				t.Fatalf("load duplicate-slot drop account: %v", err)
			}
			if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("duplicate-slot drop mutated inventory: got %#v want %#v", account.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("duplicate-slot drop mutated quickslots: got %#v want %#v", account.Characters[0].Quickslots, owner.Quickslots)
			}
		})
	}
}

func TestGameRuntimeItemDropRejectsMissingTemplateWhenCatalogAuthoredWithoutMutation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		packet []byte
	}{
		{name: "drop", packet: itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5)})},
		{name: "drop2", packet: itemproto.EncodeClientDrop2(itemproto.ClientDrop2Packet{Position: itemproto.InventoryPosition(5), Count: 1})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("DropMissingTemplate", 0x01030195, 0x02040195, 1250, 2250, 0, 101, 201)
			owner.Inventory = []inventory.ItemInstance{{ID: 1023, Vnum: 27001, Count: 5, Slot: 5}}
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
			login := "drop-missing-template-" + tc.name
			issuePeerTicket(t, ticketStore, login, 0x59595959, owner)
			if err := accounts.Save(accountstore.Account{Login: login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed missing-template drop account: %v", err)
			}
			itemStore := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 27002, Name: "Unrelated Template", Stackable: true, MaxCount: 200}})

			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected missing-template item-drop runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x59595959)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, tc.packet))
			if err != nil {
				t.Fatalf("unexpected missing-template item drop error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected missing-template item drop to emit no frames, got %d", len(out))
			}
			account, err := accounts.Load(login)
			if err != nil {
				t.Fatalf("load missing-template drop account: %v", err)
			}
			if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("missing-template drop mutated inventory: got %#v want %#v", account.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("missing-template drop mutated quickslots: got %#v want %#v", account.Characters[0].Quickslots, owner.Quickslots)
			}
		})
	}
}

func TestGameRuntimeItemDropRejectsOverTemplateMaxCarriedStackWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("DropOverMax", 0x01030194, 0x02040194, 1250, 2250, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1022, Vnum: 27001, Count: 201, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "drop-over-max", 0x49494949, owner)
	if err := accounts.Save(accountstore.Account{Login: "drop-over-max", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed over-template-max drop account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200}})

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected over-template-max item-drop runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "drop-over-max", 0x49494949)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected over-template-max item drop error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected over-template-max item drop to emit no frames, got %d", len(out))
	}
	account, err := accounts.Load("drop-over-max")
	if err != nil {
		t.Fatalf("load over-template-max drop account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("over-template-max drop mutated inventory: got %#v want %#v", account.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("over-template-max drop mutated quickslots: got %#v want %#v", account.Characters[0].Quickslots, owner.Quickslots)
	}
}

func TestGameRuntimeItemDrop2DecrementsStackAndPreservesItemQuickslot(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("DropCountOwner", 0x01030172, 0x02040172, 1200, 2200, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1002, Vnum: 27001, Count: 5, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	issuePeerTicket(t, ticketStore, "drop-count-owner", 0x27272727, owner)
	if err := accounts.Save(accountstore.Account{Login: "drop-count-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed counted drop owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected item-drop2 runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "drop-count-owner", 0x27272727)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop2(itemproto.ClientDrop2Packet{Position: itemproto.InventoryPosition(5), Count: 2})))
	if err != nil {
		t.Fatalf("unexpected item drop2 error: %v", err)
	}
	if len(out) != 3 {
		t.Fatalf("expected counted item drop to emit ITEM_UPDATE, GROUND_ADD, and OWNERSHIP, got %d frames", len(out))
	}
	update, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode item drop2 update: %v", err)
	}
	if update.Position != itemproto.InventoryPosition(5) || update.Count != 3 {
		t.Fatalf("unexpected item drop2 update: %+v", update)
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode item drop2 ground add: %v", err)
	}
	if ground.VID == 0 || ground.Vnum != 27001 || ground.X != owner.X || ground.Y != owner.Y || ground.Z != owner.Z {
		t.Fatalf("unexpected item drop2 ground add: %+v", ground)
	}
	ownership, err := itemproto.DecodeOwnership(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode item drop2 ownership: %v", err)
	}
	if ownership != (itemproto.OwnershipPacket{VID: ground.VID, OwnerName: owner.Name}) {
		t.Fatalf("unexpected item drop2 ownership: got %+v want vid %d owner %q", ownership, ground.VID, owner.Name)
	}

	account, err := accounts.Load("drop-count-owner")
	if err != nil {
		t.Fatalf("load counted drop owner account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{{ID: 1002, Vnum: 27001, Count: 3, Slot: 5}}
	if !reflect.DeepEqual(account.Characters[0].Inventory, wantInventory) {
		t.Fatalf("unexpected persisted inventory after counted drop: got %#v want %#v", account.Characters[0].Inventory, wantInventory)
	}
	wantQuickslots := []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, wantQuickslots) {
		t.Fatalf("unexpected persisted quickslots after counted drop: got %#v want %#v", account.Characters[0].Quickslots, wantQuickslots)
	}
}

func TestGameRuntimeItemUseToItemMergesStacksAndPersistsQuickslotCleanup(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemOwner", 0x01030601, 0x02040601, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 1601, Vnum: 27001, Count: 2, Slot: 5},
		{ID: 1602, Vnum: 27001, Count: 3, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 1, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 4, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	issuePeerTicket(t, ticketStore, "use-to-item-owner", 0x61616161, owner)
	if err := accounts.Save(accountstore.Account{Login: "use-to-item-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed use-to-item owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected use-to-item runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "use-to-item-owner", 0x61616161)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{
		Source: itemproto.InventoryPosition(5),
		Target: itemproto.InventoryPosition(6),
	})))
	if err != nil {
		t.Fatalf("unexpected use-to-item error: %v", err)
	}
	if len(out) != 4 {
		t.Fatalf("expected use-to-item to emit ITEM_DEL, ITEM_UPDATE, and two QUICKSLOT_DEL frames, got %d frames", len(out))
	}
	del, err := itemproto.DecodeDel(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode use-to-item source del: %v", err)
	}
	if del.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("unexpected use-to-item source del: %+v", del)
	}
	update, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode use-to-item target update: %v", err)
	}
	if update.Position != itemproto.InventoryPosition(6) || update.Count != 5 {
		t.Fatalf("unexpected use-to-item target update: %+v", update)
	}
	firstQuickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode use-to-item first quickslot del: %v", err)
	}
	if firstQuickslotDel.Position != 1 {
		t.Fatalf("unexpected use-to-item first quickslot del: %+v", firstQuickslotDel)
	}
	secondQuickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode use-to-item second quickslot del: %v", err)
	}
	if secondQuickslotDel.Position != 2 {
		t.Fatalf("unexpected use-to-item second quickslot del: %+v", secondQuickslotDel)
	}

	account, err := accounts.Load("use-to-item-owner")
	if err != nil {
		t.Fatalf("load use-to-item owner account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{{ID: 1602, Vnum: 27001, Count: 5, Slot: 6}}
	if !reflect.DeepEqual(account.Characters[0].Inventory, wantInventory) {
		t.Fatalf("unexpected persisted inventory after use-to-item: got %#v want %#v", account.Characters[0].Inventory, wantInventory)
	}
	wantQuickslots := []loginticket.Quickslot{{Position: 3, Type: quickslotproto.TypeItem, Slot: 6}, {Position: 4, Type: quickslotproto.TypeSkill, Slot: 5}}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, wantQuickslots) {
		t.Fatalf("unexpected persisted quickslots after use-to-item: got %#v want %#v", account.Characters[0].Quickslots, wantQuickslots)
	}
}

func TestGameRuntimeItemUseToItemPartialMergePreservesTargetQuickslot(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemTargetSlot", 0x01030612, 0x02040612, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 1613, Vnum: 27001, Count: 5, Slot: 5},
		{ID: 1614, Vnum: 27001, Count: 198, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 1, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 6},
	}
	issuePeerTicket(t, ticketStore, "use-to-item-target-quickslot", 0x62626272, owner)
	if err := accounts.Save(accountstore.Account{Login: "use-to-item-target-quickslot", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed target-quickslot use-to-item owner account: %v", err)
	}

	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Small Red Potion",
		Stackable: true,
		MaxCount:  200,
	}})
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
	if err != nil {
		t.Fatalf("unexpected target-quickslot use-to-item runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "use-to-item-target-quickslot", 0x62626272)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{
		Source: itemproto.InventoryPosition(5),
		Target: itemproto.InventoryPosition(6),
	})))
	if err != nil {
		t.Fatalf("unexpected target-quickslot partial use-to-item error: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected partial use-to-item to emit source and target updates only, got %d frames", len(out))
	}
	sourceUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode target-quickslot partial source update: %v", err)
	}
	if sourceUpdate.Position != itemproto.InventoryPosition(5) || sourceUpdate.Count != 3 {
		t.Fatalf("unexpected target-quickslot partial source update: %+v", sourceUpdate)
	}
	targetUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode target-quickslot partial target update: %v", err)
	}
	if targetUpdate.Position != itemproto.InventoryPosition(6) || targetUpdate.Count != 200 {
		t.Fatalf("unexpected target-quickslot partial target update: %+v", targetUpdate)
	}
	account, err := accounts.Load("use-to-item-target-quickslot")
	if err != nil {
		t.Fatalf("load target-quickslot partial use-to-item owner account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{
		{ID: 1613, Vnum: 27001, Count: 3, Slot: 5},
		{ID: 1614, Vnum: 27001, Count: 200, Slot: 6},
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, wantInventory) {
		t.Fatalf("unexpected persisted inventory after target-quickslot partial use-to-item: got %#v want %#v", account.Characters[0].Inventory, wantInventory)
	}
	wantQuickslots := []loginticket.Quickslot{
		{Position: 1, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 6},
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, wantQuickslots) {
		t.Fatalf("expected partial merge to preserve target quickslots, got %#v want %#v", account.Characters[0].Quickslots, wantQuickslots)
	}
}

func TestGameRuntimeItemUseToItemPartiallyMergesAndPreservesSourceQuickslot(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemPartial", 0x01030602, 0x02040602, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 1611, Vnum: 27001, Count: 5, Slot: 5},
		{ID: 1612, Vnum: 27001, Count: 198, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 1, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 2, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	issuePeerTicket(t, ticketStore, "use-to-item-partial", 0x62626262, owner)
	if err := accounts.Save(accountstore.Account{Login: "use-to-item-partial", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed partial use-to-item owner account: %v", err)
	}

	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Small Red Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "consume:27001:+50"},
	}})
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
	if err != nil {
		t.Fatalf("unexpected partial use-to-item runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "use-to-item-partial", 0x62626262)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{
		Source: itemproto.InventoryPosition(5),
		Target: itemproto.InventoryPosition(6),
	})))
	if err != nil {
		t.Fatalf("unexpected partial use-to-item error: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected partial use-to-item to emit source and target ITEM_UPDATE frames only, got %d frames", len(out))
	}
	sourceUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode partial use-to-item source update: %v", err)
	}
	if sourceUpdate.Position != itemproto.InventoryPosition(5) || sourceUpdate.Count != 3 {
		t.Fatalf("unexpected partial use-to-item source update: %+v", sourceUpdate)
	}
	targetUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode partial use-to-item target update: %v", err)
	}
	if targetUpdate.Position != itemproto.InventoryPosition(6) || targetUpdate.Count != 200 {
		t.Fatalf("unexpected partial use-to-item target update: %+v", targetUpdate)
	}

	account, err := accounts.Load("use-to-item-partial")
	if err != nil {
		t.Fatalf("load partial use-to-item owner account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{
		{ID: 1611, Vnum: 27001, Count: 3, Slot: 5},
		{ID: 1612, Vnum: 27001, Count: 200, Slot: 6},
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, wantInventory) {
		t.Fatalf("unexpected persisted inventory after partial use-to-item: got %#v want %#v", account.Characters[0].Inventory, wantInventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("expected partial merge to preserve source item quickslot, got %#v want %#v", account.Characters[0].Quickslots, owner.Quickslots)
	}
}

func TestGameRuntimeItemUseToItemRejectsMissingSourceTemplateThroughSessionPath(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemMissingTemplate", 0x01030604, 0x02040604, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 1641, Vnum: 27009, Count: 2, Slot: 5},
		{ID: 1642, Vnum: 27009, Count: 3, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 1, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 6},
	}
	issuePeerTicket(t, ticketStore, "use-to-item-missing-template", 0x64646464, owner)
	if err := accounts.Save(accountstore.Account{Login: "use-to-item-missing-template", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed missing-template use-to-item owner account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Small Red Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "consume:27001:+50"},
	}})
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
	if err != nil {
		t.Fatalf("unexpected missing-template use-to-item runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "use-to-item-missing-template", 0x64646464)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{
		Source: itemproto.InventoryPosition(5),
		Target: itemproto.InventoryPosition(6),
	})))
	if err != nil {
		t.Fatalf("unexpected missing-template use-to-item error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected missing-template use-to-item to fail closed with no frames, got %d", len(out))
	}

	account, err := accounts.Load("use-to-item-missing-template")
	if err != nil {
		t.Fatalf("load missing-template use-to-item owner account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("expected missing-template use-to-item inventory to stay unchanged, got %#v want %#v", account.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("expected missing-template use-to-item quickslots to stay unchanged, got %#v want %#v", account.Characters[0].Quickslots, owner.Quickslots)
	}
}

func TestGameRuntimeRelocationPreviewIncludesPendingGroundItemsInBeforeAndAfterOccupancy(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PreviewGroundOwner", 0x01030501, 0x02040501, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1501, Vnum: 27001, Count: 3, Slot: 5}}
	mover := peerVisibilityCharacter("PreviewGroundMover", 0x01030502, 0x02040502, 5000, 6000, 0, 102, 202)
	mover.MapIndex = 42
	issuePeerTicket(t, ticketStore, "preview-ground-owner", 0x51515151, owner)
	issuePeerTicket(t, ticketStore, "preview-ground-mover", 0x52525252, mover)
	if err := accounts.Save(accountstore.Account{Login: "preview-ground-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed preview ground owner account: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: "preview-ground-mover", Empire: mover.Empire, Characters: cloneCharacters([]loginticket.Character{mover})}); err != nil {
		t.Fatalf("seed preview ground mover account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected ground preview runtime error: %v", err)
	}
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "preview-ground-owner", 0x51515151)
	if _, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop2(itemproto.ClientDrop2Packet{Position: itemproto.InventoryPosition(5), Count: 2}))); err != nil {
		t.Fatalf("unexpected preview ground drop error: %v", err)
	}
	enterGameWithLoginTicket(t, runtime.SessionFactory(), "preview-ground-mover", 0x52525252)

	preview, ok := runtime.PreviewRelocation("PreviewGroundMover", 1, 1200, 2200)
	if !ok {
		t.Fatal("expected relocation preview to resolve mover")
	}
	if preview.Applied {
		t.Fatalf("expected dry-run relocation preview, got applied result: %+v", preview)
	}
	beforeSource, ok := findMapOccupancySnapshot(preview.BeforeMapOccupancy, 1)
	if !ok || beforeSource.GroundItemCount != 1 || len(beforeSource.GroundItems) != 1 || beforeSource.GroundItems[0].Vnum != 27001 || beforeSource.GroundItems[0].Count != 2 || beforeSource.GroundItems[0].OwnerName != owner.Name {
		t.Fatalf("expected source map before occupancy to include one pending ground item, got %+v", beforeSource)
	}
	afterSource, ok := findMapOccupancySnapshot(preview.AfterMapOccupancy, 1)
	if !ok || afterSource.GroundItemCount != 1 || len(afterSource.GroundItems) != 1 || afterSource.GroundItems[0].Vnum != 27001 || afterSource.GroundItems[0].Count != 2 || afterSource.GroundItems[0].OwnerName != owner.Name || afterSource.CharacterCount != 2 {
		t.Fatalf("expected source map after occupancy to preserve pending ground item and include moved player, got %+v", afterSource)
	}
	beforeDestination, ok := findMapOccupancySnapshot(preview.BeforeMapOccupancy, 42)
	if !ok || beforeDestination.GroundItemCount != 0 || beforeDestination.CharacterCount != 1 {
		t.Fatalf("expected destination map before occupancy to contain mover only, got %+v", beforeDestination)
	}
}

func findMapOccupancySnapshot(snapshots []MapOccupancySnapshot, mapIndex uint32) (MapOccupancySnapshot, bool) {
	for _, snapshot := range snapshots {
		if snapshot.MapIndex == mapIndex {
			return snapshot, true
		}
	}
	return MapOccupancySnapshot{}, false
}

func TestGameRuntimeItemUseToItemMergesCompatibleInventoryStacks(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemOwner", 0x01030192, 0x02040192, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1011, Vnum: 27001, Count: 3, Slot: 5}, {ID: 1012, Vnum: 27001, Count: 4, Slot: 6}}
	issuePeerTicket(t, ticketStore, "use-to-item-owner", 0x92929292, owner)
	if err := accounts.Save(accountstore.Account{Login: "use-to-item-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed use-to-item owner account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Small Red Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "consume:27001:+50"},
	}})

	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
	if err != nil {
		t.Fatalf("unexpected use-to-item runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "use-to-item-owner", 0x92929292)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected use-to-item error: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected use-to-item stack merge to emit ITEM_DEL and ITEM_UPDATE, got %d frames", len(out))
	}
	del, err := itemproto.DecodeDel(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode use-to-item source del: %v", err)
	}
	if del.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("unexpected use-to-item source del: %+v", del)
	}
	update, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode use-to-item target update: %v", err)
	}
	if update.Position != itemproto.InventoryPosition(6) || update.Count != 7 {
		t.Fatalf("unexpected use-to-item target update: %+v", update)
	}

	account, err := accounts.Load("use-to-item-owner")
	if err != nil {
		t.Fatalf("load use-to-item owner account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, []inventory.ItemInstance{{ID: 1012, Vnum: 27001, Count: 7, Slot: 6}}) {
		t.Fatalf("unexpected persisted inventory after use-to-item merge: %#v", account.Characters[0].Inventory)
	}
	if account.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("expected use-to-item merge to avoid normal use point effect, got %d", account.Characters[0].Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameRuntimeItemUseToItemDeletesSourceItemQuickslotOnFullMerge(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemQuick", 0x01030197, 0x02040197, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1051, Vnum: 27001, Count: 3, Slot: 5}, {ID: 1052, Vnum: 27001, Count: 4, Slot: 6}}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
		{Position: 4, Type: quickslotproto.TypeItem, Slot: 6},
	}
	issuePeerTicket(t, ticketStore, "use-to-item-quick", 0x97979797, owner)
	if err := accounts.Save(accountstore.Account{Login: "use-to-item-quick", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed use-to-item quickslot owner account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Small Red Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "consume:27001:+50"},
	}})

	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
	if err != nil {
		t.Fatalf("unexpected use-to-item quickslot runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "use-to-item-quick", 0x97979797)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected use-to-item quickslot error: %v", err)
	}
	if len(out) != 3 {
		t.Fatalf("expected full use-to-item merge to emit ITEM_DEL, ITEM_UPDATE, and QUICKSLOT_DEL, got %d frames", len(out))
	}
	del, err := itemproto.DecodeDel(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode use-to-item quickslot source del: %v", err)
	}
	if del.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("unexpected use-to-item quickslot source del: %+v", del)
	}
	update, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode use-to-item quickslot target update: %v", err)
	}
	if update.Position != itemproto.InventoryPosition(6) || update.Count != 7 {
		t.Fatalf("unexpected use-to-item quickslot target update: %+v", update)
	}
	quickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode use-to-item source quickslot del: %v", err)
	}
	if quickslotDel.Position != 2 {
		t.Fatalf("expected only source item quickslot position 2 to be deleted, got %+v", quickslotDel)
	}

	account, err := accounts.Load("use-to-item-quick")
	if err != nil {
		t.Fatalf("load use-to-item quickslot owner account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, []inventory.ItemInstance{{ID: 1052, Vnum: 27001, Count: 7, Slot: 6}}) {
		t.Fatalf("unexpected persisted inventory after use-to-item quickslot merge: %#v", account.Characters[0].Inventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, []loginticket.Quickslot{
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
		{Position: 4, Type: quickslotproto.TypeItem, Slot: 6},
	}) {
		t.Fatalf("unexpected persisted quickslots after use-to-item quickslot merge: %#v", account.Characters[0].Quickslots)
	}
}

func TestGameRuntimeItemUseToItemMergesPartialStackWithUpdateFrames(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemPartial", 0x01030194, 0x02040194, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1031, Vnum: 27001, Count: 7, Slot: 5}, {ID: 1032, Vnum: 27001, Count: 8, Slot: 6}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "use-to-item-partial", 0x94949494, owner)
	if err := accounts.Save(accountstore.Account{Login: "use-to-item-partial", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed partial use-to-item owner account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Small Red Potion",
		Stackable: true,
		MaxCount:  10,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "consume:27001:+50"},
	}})

	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
	if err != nil {
		t.Fatalf("unexpected partial use-to-item runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "use-to-item-partial", 0x94949494)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected partial use-to-item error: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected partial use-to-item merge to emit two ITEM_UPDATE frames, got %d", len(out))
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
		t.Fatalf("load partial use-to-item owner account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{{ID: 1031, Vnum: 27001, Count: 5, Slot: 5}, {ID: 1032, Vnum: 27001, Count: 10, Slot: 6}}
	if !reflect.DeepEqual(account.Characters[0].Inventory, wantInventory) {
		t.Fatalf("unexpected persisted inventory after partial use-to-item merge: got %#v want %#v", account.Characters[0].Inventory, wantInventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("expected partial use-to-item to keep source quickslot, got %#v", account.Characters[0].Quickslots)
	}
	if account.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("expected partial use-to-item merge to avoid normal use point effect, got %d", account.Characters[0].Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameRuntimeItemUseToItemRejectsEmptyOrSameSlotWithoutMutation(t *testing.T) {
	cases := []struct {
		name      string
		login     string
		loginKey  uint32
		source    itemproto.Position
		target    itemproto.Position
		inventory []inventory.ItemInstance
	}{
		{
			name:      "empty source",
			login:     "use-to-item-empty-source",
			loginKey:  0x95959591,
			source:    itemproto.InventoryPosition(5),
			target:    itemproto.InventoryPosition(6),
			inventory: []inventory.ItemInstance{{ID: 1033, Vnum: 27001, Count: 4, Slot: 6}},
		},
		{
			name:      "empty target",
			login:     "use-to-item-empty-target",
			loginKey:  0x95959592,
			source:    itemproto.InventoryPosition(5),
			target:    itemproto.InventoryPosition(6),
			inventory: []inventory.ItemInstance{{ID: 1034, Vnum: 27001, Count: 3, Slot: 5}},
		},
		{
			name:      "same source and target",
			login:     "use-to-item-same-slot",
			loginKey:  0x95959593,
			source:    itemproto.InventoryPosition(5),
			target:    itemproto.InventoryPosition(5),
			inventory: []inventory.ItemInstance{{ID: 1035, Vnum: 27001, Count: 3, Slot: 5}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("UseToItemEmpty", 0x01030195, 0x02040195, 1300, 2300, 0, 101, 201)
			owner.Inventory = append([]inventory.ItemInstance(nil), tc.inventory...)
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}, {Position: 3, Type: quickslotproto.TypeItem, Slot: 6}}
			issuePeerTicket(t, ticketStore, tc.login, tc.loginKey, owner)
			if err := accounts.Save(accountstore.Account{Login: tc.login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed empty use-to-item owner account: %v", err)
			}
			itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
				Vnum:      27001,
				Name:      "Small Red Potion",
				Stackable: true,
				MaxCount:  200,
				UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "consume:27001:+50"},
			}})

			runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
			if err != nil {
				t.Fatalf("unexpected empty use-to-item runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), tc.login, tc.loginKey)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: tc.source, Target: tc.target})))
			if err != nil {
				t.Fatalf("unexpected empty use-to-item error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected %s use-to-item to emit no frames, got %d", tc.name, len(out))
			}
			account, err := accounts.Load(tc.login)
			if err != nil {
				t.Fatalf("load empty use-to-item owner account: %v", err)
			}
			if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("expected %s use-to-item inventory to stay unchanged, got %#v", tc.name, account.Characters[0].Inventory)
			}
			if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("expected %s use-to-item quickslots to stay unchanged, got %#v", tc.name, account.Characters[0].Quickslots)
			}
			if account.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
				t.Fatalf("expected %s use-to-item to avoid normal use point effect, got %d", tc.name, account.Characters[0].Points[bootstrapPlayerPointValueIndex])
			}
		})
	}
}

func TestGameRuntimeItemUseToItemRejectsIncompatibleTargetWithoutNormalUseFallback(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemReject", 0x01030193, 0x02040193, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1021, Vnum: 27001, Count: 3, Slot: 5}, {ID: 1022, Vnum: 27002, Count: 4, Slot: 6}}
	issuePeerTicket(t, ticketStore, "use-to-item-reject", 0x93939393, owner)
	if err := accounts.Save(accountstore.Account{Login: "use-to-item-reject", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed rejected use-to-item owner account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Small Red Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "consume:27001:+50"},
	}, {
		Vnum:      27002,
		Name:      "Practice Potion",
		Stackable: true,
		MaxCount:  200,
	}})

	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
	if err != nil {
		t.Fatalf("unexpected rejected use-to-item runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "use-to-item-reject", 0x93939393)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected rejected use-to-item error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected incompatible use-to-item to emit no frames, got %d", len(out))
	}
	account, err := accounts.Load("use-to-item-reject")
	if err != nil {
		t.Fatalf("load rejected use-to-item owner account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("expected rejected use-to-item inventory to stay unchanged, got %#v", account.Characters[0].Inventory)
	}
	if account.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("expected rejected use-to-item to avoid normal use point effect, got %d", account.Characters[0].Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameRuntimeItemUseToItemRejectsOverMaxSourceStackWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemOverMax", 0x01030198, 0x02040198, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1061, Vnum: 27001, Count: 201, Slot: 5}, {ID: 1062, Vnum: 27001, Count: 4, Slot: 6}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "use-to-item-over-max", 0x98989898, owner)
	if err := accounts.Save(accountstore.Account{Login: "use-to-item-over-max", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed over-max use-to-item owner account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Small Red Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "consume:27001:+50"},
	}})

	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
	if err != nil {
		t.Fatalf("unexpected over-max use-to-item runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "use-to-item-over-max", 0x98989898)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected over-max use-to-item error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected over-max use-to-item to emit no frames, got %d", len(out))
	}
	account, err := accounts.Load("use-to-item-over-max")
	if err != nil {
		t.Fatalf("load over-max use-to-item owner account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("expected over-max use-to-item inventory to stay unchanged, got %#v", account.Characters[0].Inventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("expected over-max use-to-item quickslots to stay unchanged, got %#v", account.Characters[0].Quickslots)
	}
	if account.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("expected over-max use-to-item to avoid normal use point effect, got %d", account.Characters[0].Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameRuntimeItemUseToItemRejectsSameCellWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemSameCell", 0x0103019e, 0x0204019e, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1121, Vnum: 27001, Count: 2, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "use-to-item-same-cell", 0x9e9e9e9e, owner)
	if err := accounts.Save(accountstore.Account{Login: "use-to-item-same-cell", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed same-cell use-to-item owner account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Small Red Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "consume:27001:+50"},
	}})

	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
	if err != nil {
		t.Fatalf("unexpected same-cell use-to-item runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "use-to-item-same-cell", 0x9e9e9e9e)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected same-cell use-to-item error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected same-cell use-to-item to emit no frames, got %d", len(out))
	}
	account, err := accounts.Load("use-to-item-same-cell")
	if err != nil {
		t.Fatalf("load same-cell use-to-item owner account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("expected same-cell use-to-item inventory to stay unchanged, got %#v", account.Characters[0].Inventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("expected same-cell use-to-item quickslots to stay unchanged, got %#v", account.Characters[0].Quickslots)
	}
	if account.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("expected same-cell use-to-item to avoid normal use point effect, got %d", account.Characters[0].Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameRuntimeItemUseToItemRejectsNonStackableSourceTemplateWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemNonStack", 0x0103019d, 0x0204019d, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1151, Vnum: 27001, Count: 1, Slot: 5}, {ID: 1152, Vnum: 27001, Count: 1, Slot: 6}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}, {Position: 3, Type: quickslotproto.TypeItem, Slot: 6}}
	issuePeerTicket(t, ticketStore, "use-to-item-non-stack", 0x9d9d9d9d, owner)
	if err := accounts.Save(accountstore.Account{Login: "use-to-item-non-stack", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed non-stackable use-to-item owner account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Non-Stackable Practice Item",
		Stackable: false,
		MaxCount:  1,
	}})

	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
	if err != nil {
		t.Fatalf("unexpected non-stackable use-to-item runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "use-to-item-non-stack", 0x9d9d9d9d)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected non-stackable use-to-item error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected non-stackable use-to-item to emit no frames, got %d", len(out))
	}
	account, err := accounts.Load("use-to-item-non-stack")
	if err != nil {
		t.Fatalf("load non-stackable use-to-item owner account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("expected non-stackable use-to-item inventory to stay unchanged, got %#v", account.Characters[0].Inventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("expected non-stackable use-to-item quickslots to stay unchanged, got %#v", account.Characters[0].Quickslots)
	}
	if account.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("expected non-stackable use-to-item to avoid normal use point effect, got %d", account.Characters[0].Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameRuntimeItemUseToItemRejectsFullTargetStackWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemFullTarget", 0x0103019f, 0x0204019f, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1131, Vnum: 27001, Count: 2, Slot: 5}, {ID: 1132, Vnum: 27001, Count: 200, Slot: 6}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}, {Position: 3, Type: quickslotproto.TypeItem, Slot: 6}}
	issuePeerTicket(t, ticketStore, "use-to-item-full-target", 0x9f9f9f9f, owner)
	if err := accounts.Save(accountstore.Account{Login: "use-to-item-full-target", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed full target use-to-item owner account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Small Red Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "consume:27001:+50"},
	}})

	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
	if err != nil {
		t.Fatalf("unexpected full target use-to-item runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "use-to-item-full-target", 0x9f9f9f9f)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected full target use-to-item error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected full target use-to-item to emit no frames, got %d", len(out))
	}
	account, err := accounts.Load("use-to-item-full-target")
	if err != nil {
		t.Fatalf("load full target use-to-item owner account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("expected full target use-to-item inventory to stay unchanged, got %#v", account.Characters[0].Inventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("expected full target use-to-item quickslots to stay unchanged, got %#v", account.Characters[0].Quickslots)
	}
	if account.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("expected full target use-to-item to avoid normal use point effect, got %d", account.Characters[0].Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameRuntimeItemUseToItemRejectsOverUint8TemplateMaxAtStoreBoundary(t *testing.T) {
	itemStore := itemcatalog.NewFileStore(t.TempDir() + "/item-templates.json")
	err := itemStore.Save(itemcatalog.Snapshot{Templates: []itemcatalog.Template{{
		Vnum:      27043,
		Name:      "Wide Stack Potion",
		Stackable: true,
		MaxCount:  300,
	}}})
	if !errors.Is(err, itemcatalog.ErrInvalidSnapshot) {
		t.Fatalf("expected oversized max_count use-to-item template to fail closed at store boundary, got %v", err)
	}
}

func TestGameRuntimeItemUseToItemRejectsOverMaxTargetStackWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemOverMaxTarget", 0x01030199, 0x02040199, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1071, Vnum: 27001, Count: 2, Slot: 5}, {ID: 1072, Vnum: 27001, Count: 201, Slot: 6}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}, {Position: 3, Type: quickslotproto.TypeItem, Slot: 6}}
	issuePeerTicket(t, ticketStore, "use-to-item-over-max-target", 0x99999999, owner)
	if err := accounts.Save(accountstore.Account{Login: "use-to-item-over-max-target", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed over-max target use-to-item owner account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Small Red Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "consume:27001:+50"},
	}})

	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
	if err != nil {
		t.Fatalf("unexpected over-max target use-to-item runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "use-to-item-over-max-target", 0x99999999)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected over-max target use-to-item error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected over-max target use-to-item to emit no frames, got %d", len(out))
	}
	account, err := accounts.Load("use-to-item-over-max-target")
	if err != nil {
		t.Fatalf("load over-max target use-to-item owner account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("expected over-max target use-to-item inventory to stay unchanged, got %#v", account.Characters[0].Inventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("expected over-max target use-to-item quickslots to stay unchanged, got %#v", account.Characters[0].Quickslots)
	}
	if account.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("expected over-max target use-to-item to avoid normal use point effect, got %d", account.Characters[0].Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameRuntimeItemUseToItemRejectsLockedSourceOrTargetWithoutMutation(t *testing.T) {
	cases := []struct {
		name       string
		login      string
		loginKey   uint32
		inventory  []inventory.ItemInstance
		quickslots []loginticket.Quickslot
	}{
		{
			name:     "locked source",
			login:    "use-to-item-locked-source",
			loginKey: 0x9b9b9b9b,
			inventory: []inventory.ItemInstance{
				{ID: 1081, Vnum: 27001, Count: 2, Slot: 5, Locked: true},
				{ID: 1082, Vnum: 27001, Count: 3, Slot: 6},
			},
			quickslots: []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}},
		},
		{
			name:     "locked target",
			login:    "use-to-item-locked-target",
			loginKey: 0x9c9c9c9c,
			inventory: []inventory.ItemInstance{
				{ID: 1091, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 1092, Vnum: 27001, Count: 3, Slot: 6, Locked: true},
			},
			quickslots: []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}, {Position: 3, Type: quickslotproto.TypeItem, Slot: 6}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("UseToItemLocked", 0x0103019b, 0x0204019b, 1300, 2300, 0, 101, 201)
			owner.Inventory = append([]inventory.ItemInstance(nil), tc.inventory...)
			owner.Quickslots = append([]loginticket.Quickslot(nil), tc.quickslots...)
			issuePeerTicket(t, ticketStore, tc.login, tc.loginKey, owner)
			if err := accounts.Save(accountstore.Account{Login: tc.login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed locked use-to-item owner account: %v", err)
			}
			itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
				Vnum:      27001,
				Name:      "Small Red Potion",
				Stackable: true,
				MaxCount:  200,
				UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "consume:27001:+50"},
			}})

			runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
			if err != nil {
				t.Fatalf("unexpected locked use-to-item runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), tc.login, tc.loginKey)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
			if err != nil {
				t.Fatalf("unexpected locked use-to-item error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected locked use-to-item to emit no frames, got %d", len(out))
			}
			account, err := accounts.Load(tc.login)
			if err != nil {
				t.Fatalf("load locked use-to-item owner account: %v", err)
			}
			if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("expected locked use-to-item inventory to stay unchanged, got %#v", account.Characters[0].Inventory)
			}
			if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("expected locked use-to-item quickslots to stay unchanged, got %#v", account.Characters[0].Quickslots)
			}
			if account.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
				t.Fatalf("expected locked use-to-item to avoid normal use point effect, got %d", account.Characters[0].Points[bootstrapPlayerPointValueIndex])
			}
		})
	}
}

func TestGameRuntimeItemUseToItemRejectsAntiTransferTemplatesWithoutMutation(t *testing.T) {
	cases := []struct {
		name      string
		login     string
		loginKey  uint32
		configure func(*itemcatalog.Template)
	}{
		{
			name:     "anti-stack template",
			login:    "use-to-item-anti-stack",
			loginKey: 0xa9a9a9a9,
			configure: func(template *itemcatalog.Template) {
				template.AntiStack = true
			},
		},
		{
			name:     "anti-drop template",
			login:    "use-to-item-anti-drop",
			loginKey: 0xaaaaaaaa,
			configure: func(template *itemcatalog.Template) {
				template.AntiDrop = true
			},
		},
		{
			name:     "anti-give template",
			login:    "use-to-item-anti-give",
			loginKey: 0xabababab,
			configure: func(template *itemcatalog.Template) {
				template.AntiGive = true
			},
		},
		{
			name:     "anti-sell template",
			login:    "use-to-item-anti-sell",
			loginKey: 0xacacacac,
			configure: func(template *itemcatalog.Template) {
				template.AntiSell = true
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("UseToItemAnti", 0x010301aa, 0x020401aa, 1300, 2300, 0, 101, 201)
			owner.Inventory = []inventory.ItemInstance{{ID: 1101, Vnum: 27001, Count: 2, Slot: 5}, {ID: 1102, Vnum: 27001, Count: 3, Slot: 6}}
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}, {Position: 3, Type: quickslotproto.TypeItem, Slot: 6}}
			issuePeerTicket(t, ticketStore, tc.login, tc.loginKey, owner)
			if err := accounts.Save(accountstore.Account{Login: tc.login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed anti-template use-to-item owner account: %v", err)
			}
			template := itemcatalog.Template{
				Vnum:      27001,
				Name:      "Small Red Potion",
				Stackable: true,
				MaxCount:  200,
				UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "consume:27001:+50"},
			}
			tc.configure(&template)
			itemStore := newItemTemplateStore(t, []itemcatalog.Template{template})

			runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
			if err != nil {
				t.Fatalf("unexpected anti-template use-to-item runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), tc.login, tc.loginKey)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
			if err != nil {
				t.Fatalf("unexpected anti-template use-to-item error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected %s use-to-item to emit no frames, got %d", tc.name, len(out))
			}
			account, err := accounts.Load(tc.login)
			if err != nil {
				t.Fatalf("load anti-template use-to-item owner account: %v", err)
			}
			if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("expected %s use-to-item inventory to stay unchanged, got %#v", tc.name, account.Characters[0].Inventory)
			}
			if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("expected %s use-to-item quickslots to stay unchanged, got %#v", tc.name, account.Characters[0].Quickslots)
			}
			if account.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
				t.Fatalf("expected %s use-to-item to avoid normal use point effect, got %d", tc.name, account.Characters[0].Points[bootstrapPlayerPointValueIndex])
			}
		})
	}
}

func TestGameRuntimeItemUseToItemRejectsMissingOrInvalidTemplateWithoutMutation(t *testing.T) {
	cases := []struct {
		name     string
		login    string
		loginKey uint32
		template itemcatalog.Template
		install  bool
	}{
		{
			name:     "missing source template",
			login:    "use-to-item-missing-template",
			loginKey: 0xa1a1a1a1,
		},
		{
			name:     "invalid source template",
			login:    "use-to-item-invalid-template",
			loginKey: 0xa2a2a2a2,
			install:  true,
			template: itemcatalog.Template{
				Vnum:      27044,
				Name:      "",
				Stackable: true,
				MaxCount:  200,
				UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "consume:27044:+50"},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("UseToItemTemplateGuard", 0x010301a1, 0x020401a1, 1300, 2300, 0, 101, 201)
			owner.Inventory = []inventory.ItemInstance{{ID: 1141, Vnum: 27044, Count: 3, Slot: 5}, {ID: 1142, Vnum: 27044, Count: 4, Slot: 6}}
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}, {Position: 3, Type: quickslotproto.TypeItem, Slot: 6}}
			issuePeerTicket(t, ticketStore, tc.login, tc.loginKey, owner)
			if err := accounts.Save(accountstore.Account{Login: tc.login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed template-guard use-to-item owner account: %v", err)
			}

			runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, newItemTemplateStore(t, nil))
			if err != nil {
				t.Fatalf("unexpected template-guard use-to-item runtime error: %v", err)
			}
			if tc.install {
				if runtime.itemTemplates == nil {
					runtime.itemTemplates = make(map[uint32]itemcatalog.Template)
				}
				runtime.itemTemplates[tc.template.Vnum] = tc.template
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), tc.login, tc.loginKey)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
			if err != nil {
				t.Fatalf("unexpected template-guard use-to-item error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected %s use-to-item to fail closed with no frames, got %d", tc.name, len(out))
			}
			account, err := accounts.Load(tc.login)
			if err != nil {
				t.Fatalf("load template-guard use-to-item owner account: %v", err)
			}
			if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("expected %s use-to-item inventory to stay unchanged, got %#v", tc.name, account.Characters[0].Inventory)
			}
			if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("expected %s use-to-item quickslots to stay unchanged, got %#v", tc.name, account.Characters[0].Quickslots)
			}
			if account.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
				t.Fatalf("expected %s use-to-item to avoid normal use point effect, got %d", tc.name, account.Characters[0].Points[bootstrapPlayerPointValueIndex])
			}
		})
	}
}

func TestGameRuntimeItemUseToItemRejectsNonInventoryWindowsBeforeTemplateLookup(t *testing.T) {
	cases := []struct {
		name     string
		login    string
		loginKey uint32
		source   itemproto.Position
		target   itemproto.Position
	}{
		{
			name:     "equipment source",
			login:    "use-to-item-equipment-source",
			loginKey: 0xa5a5a5a5,
			source:   itemproto.Position{WindowType: itemproto.WindowEquipment, Cell: 5},
			target:   itemproto.InventoryPosition(6),
		},
		{
			name:     "equipment target",
			login:    "use-to-item-equipment-target",
			loginKey: 0xa6a6a6a6,
			source:   itemproto.InventoryPosition(5),
			target:   itemproto.Position{WindowType: itemproto.WindowEquipment, Cell: 6},
		},
		{
			name:     "safebox source",
			login:    "use-to-item-safebox-source",
			loginKey: 0xa7a7a7a7,
			source:   itemproto.Position{WindowType: itemproto.WindowSafebox, Cell: 5},
			target:   itemproto.InventoryPosition(6),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("UseToItemWindowGuard", 0x010301a5, 0x020401a5, 1300, 2300, 0, 101, 201)
			owner.Inventory = []inventory.ItemInstance{{ID: 1171, Vnum: 27047, Count: 2, Slot: 5}, {ID: 1172, Vnum: 27047, Count: 3, Slot: 6}}
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}, {Position: 3, Type: quickslotproto.TypeItem, Slot: 6}}
			issuePeerTicket(t, ticketStore, tc.login, tc.loginKey, owner)
			if err := accounts.Save(accountstore.Account{Login: tc.login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed window-guard use-to-item owner account: %v", err)
			}
			runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, newItemTemplateStore(t, []itemcatalog.Template{{
				Vnum:      27047,
				Name:      "Window Guard Potion",
				Stackable: true,
				MaxCount:  200,
			}}))
			if err != nil {
				t.Fatalf("unexpected window-guard use-to-item runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), tc.login, tc.loginKey)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: tc.source, Target: tc.target})))
			if err != nil {
				t.Fatalf("unexpected window-guard use-to-item error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected %s use-to-item to fail closed with no frames, got %d", tc.name, len(out))
			}
			account, err := accounts.Load(tc.login)
			if err != nil {
				t.Fatalf("load window-guard use-to-item owner account: %v", err)
			}
			if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("expected %s use-to-item inventory to stay unchanged, got %#v", tc.name, account.Characters[0].Inventory)
			}
			if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("expected %s use-to-item quickslots to stay unchanged, got %#v", tc.name, account.Characters[0].Quickslots)
			}
		})
	}
}

func TestGameRuntimeItemUseToItemRejectsNonStackableOrAntiTransferTemplatesWithoutMutation(t *testing.T) {
	cases := []struct {
		name      string
		login     string
		loginKey  uint32
		template  itemcatalog.Template
		inventory []inventory.ItemInstance
	}{
		{
			name:     "non-stackable template",
			login:    "use-to-item-non-stackable",
			loginKey: 0x9d9d9d9d,
			template: itemcatalog.Template{
				Vnum:      11200,
				Name:      "Wooden Sword",
				Stackable: false,
				MaxCount:  1,
				EquipSlot: inventory.EquipmentSlotWeapon.String(),
			},
			inventory: []inventory.ItemInstance{{ID: 1111, Vnum: 11200, Count: 1, Slot: 5}, {ID: 1112, Vnum: 11200, Count: 1, Slot: 6}},
		},
		{
			name:     "equippable non-stack template",
			login:    "use-to-item-equippable-stack",
			loginKey: 0xa8a8a8a8,
			template: itemcatalog.Template{
				Vnum:      11201,
				Name:      "Weapon Token",
				Stackable: false,
				MaxCount:  1,
				EquipSlot: inventory.EquipmentSlotWeapon.String(),
			},
			inventory: []inventory.ItemInstance{{ID: 1181, Vnum: 11201, Count: 1, Slot: 5}, {ID: 1182, Vnum: 11201, Count: 1, Slot: 6}},
		},
		{
			name:     "anti-stack template",
			login:    "use-to-item-anti-stack",
			loginKey: 0x9e9e9e9e,
			template: itemcatalog.Template{
				Vnum:      27003,
				Name:      "Anti-stack Potion",
				Stackable: true,
				MaxCount:  200,
				AntiStack: true,
				UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "consume:27003:+50"},
			},
			inventory: []inventory.ItemInstance{{ID: 1121, Vnum: 27003, Count: 2, Slot: 5}, {ID: 1122, Vnum: 27003, Count: 3, Slot: 6}},
		},
		{
			name:     "anti-drop template",
			login:    "use-to-item-anti-drop",
			loginKey: 0xa3a3a3a3,
			template: itemcatalog.Template{
				Vnum:      27045,
				Name:      "Anti-drop Potion",
				Stackable: true,
				MaxCount:  200,
				AntiDrop:  true,
			},
			inventory: []inventory.ItemInstance{{ID: 1151, Vnum: 27045, Count: 2, Slot: 5}, {ID: 1152, Vnum: 27045, Count: 3, Slot: 6}},
		},
		{
			name:     "anti-give template",
			login:    "use-to-item-anti-give",
			loginKey: 0xa4a4a4a4,
			template: itemcatalog.Template{
				Vnum:      27046,
				Name:      "Anti-give Potion",
				Stackable: true,
				MaxCount:  200,
				AntiGive:  true,
			},
			inventory: []inventory.ItemInstance{{ID: 1161, Vnum: 27046, Count: 2, Slot: 5}, {ID: 1162, Vnum: 27046, Count: 3, Slot: 6}},
		},
		{
			name:     "anti-sell template",
			login:    "use-to-item-anti-sell",
			loginKey: 0xa5a5a5a5,
			template: itemcatalog.Template{
				Vnum:      27047,
				Name:      "Anti-sell Potion",
				Stackable: true,
				MaxCount:  200,
				AntiSell:  true,
			},
			inventory: []inventory.ItemInstance{{ID: 1171, Vnum: 27047, Count: 2, Slot: 5}, {ID: 1172, Vnum: 27047, Count: 3, Slot: 6}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("UseToItemGuard", 0x0103019d, 0x0204019d, 1300, 2300, 0, 101, 201)
			owner.Inventory = append([]inventory.ItemInstance(nil), tc.inventory...)
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}, {Position: 3, Type: quickslotproto.TypeItem, Slot: 6}}
			issuePeerTicket(t, ticketStore, tc.login, tc.loginKey, owner)
			if err := accounts.Save(accountstore.Account{Login: tc.login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed guarded use-to-item owner account: %v", err)
			}
			itemStore := newItemTemplateStore(t, []itemcatalog.Template{tc.template})

			runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
			if err != nil {
				t.Fatalf("unexpected guarded use-to-item runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), tc.login, tc.loginKey)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
			if err != nil {
				t.Fatalf("unexpected guarded use-to-item error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected %s use-to-item to fail closed with no frames, got %d", tc.name, len(out))
			}
			account, err := accounts.Load(tc.login)
			if err != nil {
				t.Fatalf("load guarded use-to-item owner account: %v", err)
			}
			if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("expected %s use-to-item inventory to stay unchanged, got %#v", tc.name, account.Characters[0].Inventory)
			}
			if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("expected %s use-to-item quickslots to stay unchanged, got %#v", tc.name, account.Characters[0].Quickslots)
			}
			if account.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
				t.Fatalf("expected %s use-to-item to avoid normal use point effect, got %d", tc.name, account.Characters[0].Points[bootstrapPlayerPointValueIndex])
			}
		})
	}
}

func TestGameRuntimeItemUseToItemRejectsSelectedCharacterAntiFlagTemplatesWithoutMutation(t *testing.T) {
	cases := []struct {
		name      string
		login     string
		loginKey  uint32
		character func(loginticket.Character) loginticket.Character
		template  itemcatalog.Template
	}{
		{
			name:     "anti warrior job",
			login:    "use-to-item-anti-warrior",
			loginKey: 0xb2b2b2b2,
			character: func(owner loginticket.Character) loginticket.Character {
				owner.Job = 0
				return owner
			},
			template: itemcatalog.Template{Vnum: 27048, Name: "Warrior Restricted Potion", Stackable: true, MaxCount: 200, AntiWarrior: true},
		},
		{
			name:     "anti female race",
			login:    "use-to-item-anti-female",
			loginKey: 0xb3b3b3b3,
			character: func(owner loginticket.Character) loginticket.Character {
				owner.RaceNum = 1
				return owner
			},
			template: itemcatalog.Template{Vnum: 27049, Name: "Female Restricted Potion", Stackable: true, MaxCount: 200, AntiFemale: true},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("UseToItemAntiFlag", 0x010301b2, 0x020401b2, 1300, 2300, 0, 101, 201)
			owner = tc.character(owner)
			owner.Inventory = []inventory.ItemInstance{{ID: 1191, Vnum: tc.template.Vnum, Count: 2, Slot: 5}, {ID: 1192, Vnum: tc.template.Vnum, Count: 3, Slot: 6}}
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}, {Position: 3, Type: quickslotproto.TypeItem, Slot: 6}}
			issuePeerTicket(t, ticketStore, tc.login, tc.loginKey, owner)
			if err := accounts.Save(accountstore.Account{Login: tc.login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed anti-flag use-to-item owner account: %v", err)
			}
			itemStore := newItemTemplateStore(t, []itemcatalog.Template{tc.template})

			runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
			if err != nil {
				t.Fatalf("unexpected anti-flag use-to-item runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), tc.login, tc.loginKey)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
			if err != nil {
				t.Fatalf("unexpected anti-flag use-to-item error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected %s use-to-item to fail closed with no frames, got %d", tc.name, len(out))
			}
			account, err := accounts.Load(tc.login)
			if err != nil {
				t.Fatalf("load anti-flag use-to-item owner account: %v", err)
			}
			if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("expected %s use-to-item inventory to stay unchanged, got %#v", tc.name, account.Characters[0].Inventory)
			}
			if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("expected %s use-to-item quickslots to stay unchanged, got %#v", tc.name, account.Characters[0].Quickslots)
			}
			if account.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
				t.Fatalf("expected %s use-to-item to avoid normal use point effect, got %d", tc.name, account.Characters[0].Points[bootstrapPlayerPointValueIndex])
			}
		})
	}
}

func TestGameRuntimeItemUseToItemStaleSessionEmitsLocalFramesButDoesNotPersist(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemStale", 0x010301b1, 0x020401b1, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1181, Vnum: 27001, Count: 3, Slot: 5}, {ID: 1182, Vnum: 27001, Count: 4, Slot: 6}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "use-to-item-stale", 0xb1b1b1b1, owner)
	if err := accounts.Save(accountstore.Account{Login: "use-to-item-stale", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed stale use-to-item owner account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Small Red Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "consume:27001:+50"},
	}})

	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
	if err != nil {
		t.Fatalf("unexpected stale use-to-item runtime error: %v", err)
	}
	staleFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "use-to-item-stale", 0xb1b1b1b1)
	closeSessionFlow(t, staleFlow)
	issuePeerTicket(t, ticketStore, "use-to-item-stale", 0xb1b1b1b2, owner)
	freshFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "use-to-item-stale", 0xb1b1b1b2)

	out, err := staleFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected stale use-to-item error: %v", err)
	}
	if len(out) != 3 {
		t.Fatalf("expected stale use-to-item to emit local ITEM_DEL, ITEM_UPDATE, and QUICKSLOT_DEL frames, got %d", len(out))
	}
	var sawSourceDel, sawTargetUpdate, sawQuickslotDel bool
	for _, raw := range out {
		fr := decodeSingleFrame(t, raw)
		if del, err := itemproto.DecodeDel(fr); err == nil && del.Position == itemproto.InventoryPosition(5) {
			sawSourceDel = true
			continue
		}
		if update, err := itemproto.DecodeUpdate(fr); err == nil && update.Position == itemproto.InventoryPosition(6) && update.Count == 7 {
			sawTargetUpdate = true
			continue
		}
		if del, err := quickslotproto.DecodeDel(fr); err == nil && del.Position == 2 {
			sawQuickslotDel = true
		}
	}
	if !sawSourceDel || !sawTargetUpdate || !sawQuickslotDel {
		t.Fatalf("expected stale use-to-item local frames to include source del, target update, and source quickslot del, got %d frames", len(out))
	}

	account, err := accounts.Load("use-to-item-stale")
	if err != nil {
		t.Fatalf("load stale use-to-item account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("stale use-to-item persisted inventory: got %#v want %#v", account.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("stale use-to-item persisted quickslots: got %#v want %#v", account.Characters[0].Quickslots, owner.Quickslots)
	}
	players := runtime.ConnectedCharacters()
	if len(players) != 1 || players[0].Name != owner.Name {
		t.Fatalf("expected one fresh live owner after stale use-to-item, got %#v", players)
	}
	live, ok := runtime.InventorySnapshot(owner.Name)
	if !ok {
		t.Fatalf("expected fresh live owner inventory snapshot")
	}
	if !reflect.DeepEqual(live.Inventory, []InventoryItemSnapshot{{ID: 1181, Vnum: 27001, Count: 3, Slot: 5}, {ID: 1182, Vnum: 27001, Count: 4, Slot: 6}}) {
		t.Fatalf("stale use-to-item replaced fresh live inventory: %#v", live.Inventory)
	}
	if queued := flushServerFrames(t, freshFlow); len(queued) != 0 {
		t.Fatalf("stale use-to-item should not queue peer frames, got %d", len(queued))
	}
}

func TestGameRuntimeItemDropRejectsAntiDropGiveSellGetTemplatesWithoutMutation(t *testing.T) {
	cases := []struct {
		name     string
		login    string
		vnum     uint32
		empire   uint8
		raceNum  uint16
		job      uint8
		level    uint8
		mutate   func(*itemcatalog.Template)
		wantInfo bool
	}{
		{name: "anti-drop", login: "bound-drop-owner", vnum: 27019, empire: 1, job: 0, raceNum: 0, level: 1, mutate: func(template *itemcatalog.Template) { template.AntiDrop = true }, wantInfo: true},
		{name: "anti-give", login: "bound-give-owner", vnum: 27020, empire: 1, job: 0, raceNum: 0, level: 1, mutate: func(template *itemcatalog.Template) { template.AntiGive = true }, wantInfo: true},
		{name: "anti-sell", login: "bound-sell-owner", vnum: 27021, empire: 1, job: 0, raceNum: 0, level: 1, mutate: func(template *itemcatalog.Template) { template.AntiSell = true }, wantInfo: true},
		{name: "anti-get", login: "bound-get-owner", vnum: 27022, empire: 1, job: 0, raceNum: 0, level: 1, mutate: func(template *itemcatalog.Template) { template.AntiGet = true }, wantInfo: true},
		{name: "anti-stack", login: "bound-stack-owner", vnum: 27027, empire: 1, job: 0, raceNum: 0, level: 1, mutate: func(template *itemcatalog.Template) { template.AntiStack = true }, wantInfo: true},
		{name: "anti-warrior", login: "class-drop-owner", vnum: 27023, empire: 1, job: 0, raceNum: 0, level: 1, mutate: func(template *itemcatalog.Template) { template.AntiWarrior = true }},
		{name: "anti-male", login: "sex-drop-owner", vnum: 27024, empire: 1, job: 0, raceNum: 0, level: 1, mutate: func(template *itemcatalog.Template) { template.AntiMale = true }},
		{name: "anti-empire", login: "empire-drop-owner", vnum: 27025, empire: 2, job: 0, raceNum: 0, level: 1, mutate: func(template *itemcatalog.Template) { template.AntiEmpireB = true }},
		{name: "min-level", login: "level-drop-owner", vnum: 27026, empire: 1, job: 0, raceNum: 0, level: 9, mutate: func(template *itemcatalog.Template) { template.MinLevel = 10 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("BoundDropOwner", 0x01030191, 0x02040191, 1300, 2300, tc.raceNum, 101, 201)
			owner.Empire = tc.empire
			owner.Job = tc.job
			owner.Level = tc.level
			owner.Inventory = []inventory.ItemInstance{{ID: 1019, Vnum: tc.vnum, Count: 3, Slot: 5}}
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
			issuePeerTicket(t, ticketStore, tc.login, 0x19191919, owner)
			if err := accounts.Save(accountstore.Account{Login: tc.login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed %s bound drop owner account: %v", tc.name, err)
			}
			template := itemcatalog.Template{Vnum: tc.vnum, Name: "Bound Practice Potion", Stackable: true, MaxCount: 200}
			tc.mutate(&template)
			itemStore := newItemTemplateStore(t, []itemcatalog.Template{template})

			runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
			if err != nil {
				t.Fatalf("unexpected %s item runtime error: %v", tc.name, err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), tc.login, 0x19191919)
			defer closeSessionFlow(t, flow)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5)})))
			if err != nil {
				t.Fatalf("unexpected %s item drop error: %v", tc.name, err)
			}
			if tc.wantInfo {
				if len(out) != 1 {
					t.Fatalf("expected %s item drop to emit one info chat frame, got %d", tc.name, len(out))
				}
				info, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
				if err != nil {
					t.Fatalf("decode %s info chat: %v", tc.name, err)
				}
				if info.Type != chatproto.ChatTypeInfo || info.VID != 0 || info.Message != itemDropRejectedInfoMessage {
					t.Fatalf("unexpected %s info chat: %+v", tc.name, info)
				}
			} else if len(out) != 0 {
				t.Fatalf("expected %s restricted item drop to fail closed without frames, got %d", tc.name, len(out))
			}
			account, err := accounts.Load(tc.login)
			if err != nil {
				t.Fatalf("load %s bound drop owner account: %v", tc.name, err)
			}
			if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("expected %s item inventory to stay unchanged, got %#v want %#v", tc.name, account.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("expected %s item quickslots to stay unchanged, got %#v want %#v", tc.name, account.Characters[0].Quickslots, owner.Quickslots)
			}
		})
	}
}

func TestGameRuntimeItemDropWithGoldDropsCurrencyInsteadOfInventoryItem(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("GoldDropOwner", 0x0103019a, 0x0204019a, 1300, 2300, 0, 101, 201)
	owner.Gold = 5000
	owner.Inventory = []inventory.ItemInstance{{ID: 1100, Vnum: 27030, Count: 2, Slot: 5}}
	issuePeerTicket(t, ticketStore, "gold-drop-owner", 0x9a9a9a9a, owner)
	if err := accounts.Save(accountstore.Account{Login: "gold-drop-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed gold drop owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected gold-drop runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "gold-drop-owner", 0x9a9a9a9a)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5), Elk: 1200})))
	if err != nil {
		t.Fatalf("unexpected gold drop error: %v", err)
	}
	if len(out) != 3 {
		t.Fatalf("expected gold drop to emit POINT_CHANGE, GROUND_ADD, and OWNERSHIP, got %d frames", len(out))
	}
	point, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode gold drop point change: %v", err)
	}
	if point != (worldproto.PlayerPointChangePacket{VID: owner.VID, Type: bootstrapGoldPointType, Amount: -1200, Value: 3800}) {
		t.Fatalf("unexpected gold drop point change: %+v", point)
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode gold drop ground add: %v", err)
	}
	if ground.VID == 0 || ground.Vnum != 1 || ground.X != owner.X || ground.Y != owner.Y || ground.Z != owner.Z {
		t.Fatalf("unexpected gold drop ground add: %+v", ground)
	}
	ownership, err := itemproto.DecodeOwnership(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode gold drop ownership: %v", err)
	}
	if ownership != (itemproto.OwnershipPacket{VID: ground.VID, OwnerName: owner.Name}) {
		t.Fatalf("unexpected gold drop ownership: %+v", ownership)
	}

	account, err := accounts.Load("gold-drop-owner")
	if err != nil {
		t.Fatalf("load gold drop owner account: %v", err)
	}
	if account.Characters[0].Gold != 3800 {
		t.Fatalf("expected persisted gold 3800 after drop, got %d", account.Characters[0].Gold)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("expected gold drop to leave inventory unchanged, got %#v want %#v", account.Characters[0].Inventory, owner.Inventory)
	}
	pickupOut := pickupGroundItem(t, flow, ground.VID)
	if len(pickupOut) != 3 {
		t.Fatalf("expected gold pickup to emit GROUND_DEL, POINT_CHANGE, and ITEM_GET, got %d frames", len(pickupOut))
	}
	groundDel, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, pickupOut[0]))
	if err != nil {
		t.Fatalf("decode gold pickup ground del: %v", err)
	}
	if groundDel.VID != ground.VID {
		t.Fatalf("unexpected gold pickup ground del: %+v", groundDel)
	}
	pickupPoint, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, pickupOut[1]))
	if err != nil {
		t.Fatalf("decode gold pickup point change: %v", err)
	}
	if pickupPoint != (worldproto.PlayerPointChangePacket{VID: owner.VID, Type: bootstrapGoldPointType, Amount: 1200, Value: 5000}) {
		t.Fatalf("unexpected gold pickup point change: %+v", pickupPoint)
	}
	pickupGet, err := itemproto.DecodeGet(decodeSingleFrame(t, pickupOut[2]))
	if err != nil {
		t.Fatalf("decode gold pickup item get: %v", err)
	}
	if pickupGet != (itemproto.GetPacket{Vnum: 1, Count: 1, Arg: itemproto.GetArgNormal}) {
		t.Fatalf("unexpected gold pickup item get: %+v", pickupGet)
	}
	account, err = accounts.Load("gold-drop-owner")
	if err != nil {
		t.Fatalf("reload gold drop owner account after pickup: %v", err)
	}
	if account.Characters[0].Gold != 5000 {
		t.Fatalf("expected persisted gold restored to 5000 after pickup, got %d", account.Characters[0].Gold)
	}
	if replay := pickupGroundItem(t, flow, ground.VID); len(replay) != 0 {
		t.Fatalf("expected replayed gold pickup to fail closed, got %d frames", len(replay))
	}
}

func TestGameRuntimeGoldPickupUsesTemplateAuthoredPickupRange(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("GoldLongRange", 0x010301be, 0x020401be, 1300, 2300, 0, 101, 201)
	owner.Gold = 5000
	issuePeerTicket(t, ticketStore, "gold-long-range", 0xbebe0001, owner)
	if err := accounts.Save(accountstore.Account{Login: "gold-long-range", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed long-range gold account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:        1,
		Name:        "Long Range Gold Marker",
		Stackable:   true,
		MaxCount:    1,
		PickupRange: 500,
	}})

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected long-range gold runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "gold-long-range", 0xbebe0001)
	defer closeSessionFlow(t, flow)

	dropOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Elk: 1200})))
	if err != nil {
		t.Fatalf("unexpected long-range gold drop error: %v", err)
	}
	if len(dropOut) != 3 {
		t.Fatalf("expected long-range gold drop to emit POINT_CHANGE, GROUND_ADD, and OWNERSHIP, got %d frames", len(dropOut))
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, dropOut[1]))
	if err != nil {
		t.Fatalf("decode long-range gold ground add: %v", err)
	}
	moveOut, err := flow.HandleClientFrame(decodeSingleFrame(t, movep.EncodeMove(movep.MovePacket{X: owner.X + 400, Y: owner.Y, Time: 0x60616263})))
	if err != nil {
		t.Fatalf("unexpected long-range gold move error: %v", err)
	}
	if !ownerMoveAckWithSpeed(t, moveOut) {
		t.Fatalf("expected long-range gold move ack, got %d frames", len(moveOut))
	}

	pickupOut := pickupGroundItem(t, flow, ground.VID)
	if len(pickupOut) != 3 {
		t.Fatalf("expected template-authored long-range gold pickup to emit GROUND_DEL, POINT_CHANGE, and ITEM_GET, got %d frames", len(pickupOut))
	}
	groundDel, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, pickupOut[0]))
	if err != nil {
		t.Fatalf("decode long-range gold pickup ground del: %v", err)
	}
	if groundDel.VID != ground.VID {
		t.Fatalf("unexpected long-range gold pickup ground del: %+v", groundDel)
	}
	point, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, pickupOut[1]))
	if err != nil {
		t.Fatalf("decode long-range gold pickup point change: %v", err)
	}
	if point != (worldproto.PlayerPointChangePacket{VID: owner.VID, Type: bootstrapGoldPointType, Amount: 1200, Value: 5000}) {
		t.Fatalf("unexpected long-range gold pickup point change: %+v", point)
	}
	get, err := itemproto.DecodeGet(decodeSingleFrame(t, pickupOut[2]))
	if err != nil {
		t.Fatalf("decode long-range gold pickup get: %v", err)
	}
	if get != (itemproto.GetPacket{Vnum: 1, Count: 1, Arg: itemproto.GetArgNormal}) {
		t.Fatalf("unexpected long-range gold pickup get: %+v", get)
	}
	if runtime.sharedWorld.GroundItemExists(ground.VID) {
		t.Fatalf("expected long-range gold pickup to remove ground marker %d", ground.VID)
	}
}

func TestGameRuntimeGoldPickupTemplateAuthoredShortRangeFailsClosed(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("GoldShortRange", 0x010301bf, 0x020401bf, 1300, 2300, 0, 101, 201)
	owner.Gold = 5000
	issuePeerTicket(t, ticketStore, "gold-short-range", 0xbebe0002, owner)
	if err := accounts.Save(accountstore.Account{Login: "gold-short-range", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed short-range gold account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:        1,
		Name:        "Short Range Gold Marker",
		Stackable:   true,
		MaxCount:    1,
		PickupRange: 100,
	}})

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected short-range gold runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "gold-short-range", 0xbebe0002)
	defer closeSessionFlow(t, flow)

	dropOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Elk: 1200})))
	if err != nil {
		t.Fatalf("unexpected short-range gold drop error: %v", err)
	}
	if len(dropOut) != 3 {
		t.Fatalf("expected short-range gold drop to emit POINT_CHANGE, GROUND_ADD, and OWNERSHIP, got %d frames", len(dropOut))
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, dropOut[1]))
	if err != nil {
		t.Fatalf("decode short-range gold ground add: %v", err)
	}
	moveOut, err := flow.HandleClientFrame(decodeSingleFrame(t, movep.EncodeMove(movep.MovePacket{X: owner.X + 200, Y: owner.Y, Time: 0x70717273})))
	if err != nil {
		t.Fatalf("unexpected short-range gold move error: %v", err)
	}
	if !ownerMoveAckWithSpeed(t, moveOut) {
		t.Fatalf("expected short-range gold move ack, got %d frames", len(moveOut))
	}

	pickupOut := pickupGroundItem(t, flow, ground.VID)
	if len(pickupOut) != 0 {
		t.Fatalf("expected template-authored short-range gold pickup to fail closed with no frames, got %d", len(pickupOut))
	}
	if !runtime.sharedWorld.GroundItemExists(ground.VID) {
		t.Fatalf("expected short-range rejected gold pickup to leave marker %d pending", ground.VID)
	}
	account, err := accounts.Load("gold-short-range")
	if err != nil {
		t.Fatalf("load short-range gold account: %v", err)
	}
	if account.Characters[0].Gold != 3800 {
		t.Fatalf("expected rejected short-range gold pickup to leave dropped gold total 3800, got %d", account.Characters[0].Gold)
	}
}

func TestGameRuntimeVisiblePeerGoldPickupHonorsAntiGiveCurrencyTemplate(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("AntiGiveGoldOwner", 0x010301a0, 0x020401a0, 1400, 2400, 0, 101, 201)
	owner.Gold = 5000
	collector := peerVisibilityCharacter("AntiGiveGoldCollector", 0x010301a1, 0x020401a1, 1450, 2450, 0, 101, 201)
	collector.Gold = 300
	ownerLogin := "anti-give-gold-owner"
	collectorLogin := "anti-give-gold-collector"
	issuePeerTicket(t, ticketStore, ownerLogin, 0xbcbc0001, owner)
	issuePeerTicket(t, ticketStore, collectorLogin, 0xbcbc0002, collector)
	for _, account := range []accountstore.Account{
		{Login: ownerLogin, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})},
		{Login: collectorLogin, Empire: collector.Empire, Characters: cloneCharacters([]loginticket.Character{collector})},
	} {
		if err := accounts.Save(account); err != nil {
			t.Fatalf("seed %s account: %v", account.Login, err)
		}
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:             1,
		Name:             "Bound Gold Marker",
		Stackable:        true,
		MaxCount:         1,
		AntiGive:         true,
		PickupRejectText: "This gold cannot be collected by party members.",
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected anti-give gold pickup runtime error: %v", err)
	}
	currentTime := time.Unix(1700002500, 0)
	runtime.now = func() time.Time { return currentTime }
	runtime.sharedWorld.now = func() time.Time { return currentTime }
	factory := runtime.SessionFactory()
	ownerFlow, _ := enterGameWithLoginTicket(t, factory, ownerLogin, 0xbcbc0001)
	collectorFlow, _ := enterGameWithLoginTicket(t, factory, collectorLogin, 0xbcbc0002)
	flushServerFrames(t, ownerFlow)
	flushServerFrames(t, collectorFlow)

	dropOut, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5), Elk: 1200})))
	if err != nil {
		t.Fatalf("unexpected anti-give gold drop error: %v", err)
	}
	if len(dropOut) != 3 {
		t.Fatalf("expected anti-give gold drop to emit POINT_CHANGE, GROUND_ADD, and OWNERSHIP, got %d frames", len(dropOut))
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, dropOut[1]))
	if err != nil {
		t.Fatalf("decode anti-give gold ground add: %v", err)
	}
	flushServerFrames(t, collectorFlow)

	if pickupOut := pickupGroundItem(t, collectorFlow, ground.VID); len(pickupOut) != 0 {
		t.Fatalf("expected exclusive ownership to reject non-owner gold pickup with no frames before release, got %d", len(pickupOut))
	}

	currentTime = currentTime.Add(bootstrapGroundItemOwnershipDuration)
	_ = flushServerFrames(t, collectorFlow)
	_ = flushServerFrames(t, ownerFlow)

	pickupOut := pickupGroundItem(t, collectorFlow, ground.VID)
	if len(pickupOut) != 1 {
		t.Fatalf("expected anti-give gold pickup after public release to emit one rejection info frame, got %d", len(pickupOut))
	}
	rejection, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, pickupOut[0]))
	if err != nil {
		t.Fatalf("decode anti-give gold pickup rejection: %v", err)
	}
	if rejection.Type != chatproto.ChatTypeInfo || rejection.VID != 0 || rejection.Message != "This gold cannot be collected by party members." {
		t.Fatalf("unexpected anti-give gold pickup rejection: %+v", rejection)
	}
	if queued := flushServerFrames(t, ownerFlow); len(queued) != 0 {
		t.Fatalf("expected rejected anti-give gold pickup to avoid owner frames, got %d", len(queued))
	}
	ownerAccount, err := accounts.Load(ownerLogin)
	if err != nil {
		t.Fatalf("load anti-give gold owner account: %v", err)
	}
	if ownerAccount.Characters[0].Gold != 3800 {
		t.Fatalf("expected rejected anti-give peer pickup to leave owner gold at dropped total 3800, got %d", ownerAccount.Characters[0].Gold)
	}
	collectorAccount, err := accounts.Load(collectorLogin)
	if err != nil {
		t.Fatalf("load anti-give gold collector account: %v", err)
	}
	if collectorAccount.Characters[0].Gold != collector.Gold {
		t.Fatalf("expected rejected anti-give gold pickup to leave collector gold unchanged, got %d want %d", collectorAccount.Characters[0].Gold, collector.Gold)
	}
	runtime.itemTemplates[1] = itemcatalog.Template{Vnum: 1, Name: "Gold Marker", Stackable: true, MaxCount: 1}
	ownerRetry := pickupGroundItem(t, ownerFlow, ground.VID)
	if len(ownerRetry) != 3 {
		t.Fatalf("expected owner retry after relaxing gold marker restriction to restore gold, got %d frames", len(ownerRetry))
	}
}

func TestGameRuntimeItemDrop2WithGoldDropsCurrencyInsteadOfCountedItem(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("GoldDrop2Owner", 0x0103019b, 0x0204019b, 1350, 2350, 0, 101, 201)
	owner.Gold = 9000
	owner.Inventory = []inventory.ItemInstance{{ID: 1101, Vnum: 27031, Count: 5, Slot: 6}}
	issuePeerTicket(t, ticketStore, "gold-drop2-owner", 0x9b9b9b9b, owner)
	if err := accounts.Save(accountstore.Account{Login: "gold-drop2-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed gold drop2 owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected gold-drop2 runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "gold-drop2-owner", 0x9b9b9b9b)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop2(itemproto.ClientDrop2Packet{Position: itemproto.InventoryPosition(6), Gold: 2500, Count: 4})))
	if err != nil {
		t.Fatalf("unexpected gold drop2 error: %v", err)
	}
	if len(out) != 3 {
		t.Fatalf("expected gold drop2 to emit POINT_CHANGE, GROUND_ADD, and OWNERSHIP, got %d frames", len(out))
	}
	point, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode gold drop2 point change: %v", err)
	}
	if point != (worldproto.PlayerPointChangePacket{VID: owner.VID, Type: bootstrapGoldPointType, Amount: -2500, Value: 6500}) {
		t.Fatalf("unexpected gold drop2 point change: %+v", point)
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode gold drop2 ground add: %v", err)
	}
	if ground.VID == 0 || ground.Vnum != 1 || ground.X != owner.X || ground.Y != owner.Y || ground.Z != owner.Z {
		t.Fatalf("unexpected gold drop2 ground add: %+v", ground)
	}

	account, err := accounts.Load("gold-drop2-owner")
	if err != nil {
		t.Fatalf("load gold drop2 owner account: %v", err)
	}
	if account.Characters[0].Gold != 6500 {
		t.Fatalf("expected persisted gold 6500 after drop2, got %d", account.Characters[0].Gold)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("expected gold drop2 to leave inventory unchanged, got %#v want %#v", account.Characters[0].Inventory, owner.Inventory)
	}
}

func TestGameRuntimeGoldDropIgnoresItemPositionWhenGoldIsNonZero(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("GoldPositionOwner", 0x0103019c, 0x0204019c, 1400, 2400, 0, 101, 201)
	owner.Gold = 7000
	owner.Inventory = []inventory.ItemInstance{{ID: 1102, Vnum: 27032, Count: 4, Slot: 5}}
	issuePeerTicket(t, ticketStore, "gold-position-owner", 0x9c9c9c9c, owner)
	if err := accounts.Save(accountstore.Account{Login: "gold-position-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed gold position owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected gold-position runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "gold-position-owner", 0x9c9c9c9c)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.Position{WindowType: itemproto.WindowEquipment, Cell: itemproto.InventoryMaxCell}, Elk: 1500})))
	if err != nil {
		t.Fatalf("unexpected gold-position drop error: %v", err)
	}
	if len(out) != 3 {
		t.Fatalf("expected gold-position drop to emit POINT_CHANGE, GROUND_ADD, and OWNERSHIP, got %d frames", len(out))
	}
	point, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode gold-position point change: %v", err)
	}
	if point != (worldproto.PlayerPointChangePacket{VID: owner.VID, Type: bootstrapGoldPointType, Amount: -1500, Value: 5500}) {
		t.Fatalf("unexpected gold-position point change: %+v", point)
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode gold-position ground add: %v", err)
	}
	if ground.VID == 0 || ground.Vnum != 1 || ground.X != owner.X || ground.Y != owner.Y || ground.Z != owner.Z {
		t.Fatalf("unexpected gold-position ground add: %+v", ground)
	}

	account, err := accounts.Load("gold-position-owner")
	if err != nil {
		t.Fatalf("load gold position owner account: %v", err)
	}
	if account.Characters[0].Gold != 5500 {
		t.Fatalf("expected persisted gold 5500 after position-independent drop, got %d", account.Characters[0].Gold)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("expected position-independent gold drop to leave inventory unchanged, got %#v want %#v", account.Characters[0].Inventory, owner.Inventory)
	}

	out, err = flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop2(itemproto.ClientDrop2Packet{Position: itemproto.Position{WindowType: itemproto.WindowEquipment, Cell: itemproto.InventoryMaxCell}, Gold: 500, Count: 7})))
	if err != nil {
		t.Fatalf("unexpected gold-position drop2 error: %v", err)
	}
	if len(out) != 3 {
		t.Fatalf("expected gold-position drop2 to emit POINT_CHANGE, GROUND_ADD, and OWNERSHIP, got %d frames", len(out))
	}
	point, err = worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode gold-position drop2 point change: %v", err)
	}
	if point != (worldproto.PlayerPointChangePacket{VID: owner.VID, Type: bootstrapGoldPointType, Amount: -500, Value: 5000}) {
		t.Fatalf("unexpected gold-position drop2 point change: %+v", point)
	}

	account, err = accounts.Load("gold-position-owner")
	if err != nil {
		t.Fatalf("reload gold position owner account: %v", err)
	}
	if account.Characters[0].Gold != 5000 {
		t.Fatalf("expected persisted gold 5000 after drop2, got %d", account.Characters[0].Gold)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("expected position-independent gold drop2 to leave inventory unchanged, got %#v want %#v", account.Characters[0].Inventory, owner.Inventory)
	}
}

func TestGameRuntimeItemPickupRejectsRestrictedSelfPickupWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("RestrictedPickupOwner", 0x0103019a, 0x0204019a, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1101, Vnum: 27001, Count: 2, Slot: 5}}
	owner.RaceNum = 0
	owner.Job = 0
	issuePeerTicket(t, ticketStore, "restricted-pickup-owner", 0x9a9a9a9a, owner)
	if err := accounts.Save(accountstore.Account{Login: "restricted-pickup-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed restricted pickup owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected restricted pickup runtime error: %v", err)
	}
	runtime.itemTemplates[27001] = itemcatalog.Template{Vnum: 27001, Name: "restricted potion", Stackable: true, MaxCount: 200}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "restricted-pickup-owner", 0x9a9a9a9a)
	ground := dropAndDecodeGroundAdd(t, flow, itemproto.InventoryPosition(5))
	runtime.itemTemplates[27001] = itemcatalog.Template{Vnum: 27001, Name: "restricted potion", Stackable: true, MaxCount: 200, AntiWarrior: true}

	pickupOut := pickupGroundItem(t, flow, ground.VID)
	if len(pickupOut) != 1 {
		t.Fatalf("expected restricted pickup to emit one info rejection, got %d frames", len(pickupOut))
	}
	rejection, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, pickupOut[0]))
	if err != nil {
		t.Fatalf("decode restricted pickup rejection: %v", err)
	}
	if rejection.Type != chatproto.ChatTypeInfo || rejection.VID != 0 || rejection.Message != itemPickupInventoryFullInfoMessage {
		t.Fatalf("unexpected restricted pickup rejection: %+v", rejection)
	}
	account, err := accounts.Load("restricted-pickup-owner")
	if err != nil {
		t.Fatalf("load restricted pickup owner account: %v", err)
	}
	if len(account.Characters[0].Inventory) != 0 {
		t.Fatalf("expected restricted item to remain out of owner inventory after drop, got %#v", account.Characters[0].Inventory)
	}
	runtime.itemTemplates[27001] = itemcatalog.Template{Vnum: 27001, Name: "restricted potion", Stackable: true, MaxCount: 200}
	ownerRetry := pickupGroundItem(t, flow, ground.VID)
	if len(ownerRetry) != 3 {
		t.Fatalf("expected unrestricted owner retry to pick pending ground item back up after template relax, got %d frames", len(ownerRetry))
	}
}

func TestGameRuntimeItemPickupRejectsRestrictedOwnerDeliveryWithoutCollectorMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("RestrictedOwnerDeliveryOwner", 0x0103019e, 0x0204019e, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1103, Vnum: 27001, Count: 199, Slot: 5}}
	owner.RaceNum = 0
	owner.Job = 0
	collector := peerVisibilityCharacter("RestrictedOwnerDeliveryCollector", 0x0103019f, 0x0204019f, 1320, 2320, 0, 101, 201)
	collector.Inventory = []inventory.ItemInstance{{ID: 2103, Vnum: 27001, Count: 1, Slot: 0}}
	ownerLogin := "rod-owner"
	collectorLogin := "rod-coll"
	issuePeerTicket(t, ticketStore, ownerLogin, 0x9e9e9e9e, owner)
	issuePeerTicket(t, ticketStore, collectorLogin, 0x9f9f9f9f, collector)
	for _, account := range []accountstore.Account{
		{Login: ownerLogin, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})},
		{Login: collectorLogin, Empire: collector.Empire, Characters: cloneCharacters([]loginticket.Character{collector})},
	} {
		if err := accounts.Save(account); err != nil {
			t.Fatalf("seed %s account: %v", account.Login, err)
		}
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected restricted owner-delivery pickup runtime error: %v", err)
	}
	currentTime := time.Unix(1700002510, 0)
	runtime.now = func() time.Time { return currentTime }
	runtime.sharedWorld.now = func() time.Time { return currentTime }
	runtime.itemTemplates[27001] = itemcatalog.Template{Vnum: 27001, Name: "owner restricted potion", Stackable: true, MaxCount: 200}
	factory := runtime.SessionFactory()
	ownerFlow, _ := enterGameWithLoginTicket(t, factory, ownerLogin, 0x9e9e9e9e)
	collectorFlow, _ := enterGameWithLoginTicket(t, factory, collectorLogin, 0x9f9f9f9f)
	flushServerFrames(t, ownerFlow)
	flushServerFrames(t, collectorFlow)

	ground := dropAndDecodeGroundAdd(t, ownerFlow, itemproto.InventoryPosition(5))
	runtime.itemTemplates[27001] = itemcatalog.Template{Vnum: 27001, Name: "owner restricted potion", Stackable: true, MaxCount: 200, AntiWarrior: true}
	flushServerFrames(t, collectorFlow)

	if pickupOut := pickupGroundItem(t, collectorFlow, ground.VID); len(pickupOut) != 0 {
		t.Fatalf("expected exclusive ownership to reject restricted non-owner pickup with no frames, got %d", len(pickupOut))
	}

	currentTime = currentTime.Add(bootstrapGroundItemOwnershipDuration)
	_ = flushServerFrames(t, collectorFlow)
	_ = flushServerFrames(t, ownerFlow)

	pickupOut := pickupGroundItem(t, collectorFlow, ground.VID)
	if len(pickupOut) != 1 {
		t.Fatalf("expected restricted public pickup to emit one info rejection, got %d frames", len(pickupOut))
	}
	rejection, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, pickupOut[0]))
	if err != nil {
		t.Fatalf("decode restricted public pickup rejection: %v", err)
	}
	if rejection.Type != chatproto.ChatTypeInfo || rejection.VID != 0 || rejection.Message != itemPickupInventoryFullInfoMessage {
		t.Fatalf("unexpected restricted public pickup rejection: %+v", rejection)
	}
	if queued := flushServerFrames(t, ownerFlow); len(queued) != 0 {
		t.Fatalf("expected rejected restricted public pickup to avoid owner frames, got %d", len(queued))
	}

	ownerAccount, err := accounts.Load(ownerLogin)
	if err != nil {
		t.Fatalf("load restricted owner-delivery owner account: %v", err)
	}
	if len(ownerAccount.Characters[0].Inventory) != 0 {
		t.Fatalf("expected restricted public pickup item to remain out of owner inventory, got %#v", ownerAccount.Characters[0].Inventory)
	}
	collectorAccount, err := accounts.Load(collectorLogin)
	if err != nil {
		t.Fatalf("load restricted owner-delivery collector account: %v", err)
	}
	if !reflect.DeepEqual(collectorAccount.Characters[0].Inventory, collector.Inventory) {
		t.Fatalf("expected rejected restricted public pickup to leave collector inventory unchanged, got %#v want %#v", collectorAccount.Characters[0].Inventory, collector.Inventory)
	}
	runtime.itemTemplates[27001] = itemcatalog.Template{Vnum: 27001, Name: "owner restricted potion", Stackable: true, MaxCount: 200}
	ownerRetry := pickupGroundItem(t, ownerFlow, ground.VID)
	if len(ownerRetry) != 3 {
		t.Fatalf("expected owner retry after relaxing restriction to pick pending ground item back up, got %d frames", len(ownerRetry))
	}
}

func TestGameRuntimeItemPickupRejectsTransferGuardSelfPickupWithoutMutation(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*itemcatalog.Template)
	}{
		{name: "anti-give", mutate: func(template *itemcatalog.Template) { template.AntiGive = true }},
		{name: "anti-drop", mutate: func(template *itemcatalog.Template) { template.AntiDrop = true }},
		{name: "anti-sell", mutate: func(template *itemcatalog.Template) { template.AntiSell = true }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("TransferGuardSelfPickup", 0x010301aa, 0x020401aa, 1300, 2300, 0, 101, 201)
			owner.Inventory = []inventory.ItemInstance{{ID: 1104, Vnum: 27001, Count: 2, Slot: 5}}
			login := "transfer-guard-self-pickup"
			issuePeerTicket(t, ticketStore, login, 0xaaaaaaaa, owner)
			if err := accounts.Save(accountstore.Account{Login: login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed %s self-pickup account: %v", tc.name, err)
			}

			runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
			if err != nil {
				t.Fatalf("unexpected %s self-pickup runtime error: %v", tc.name, err)
			}
			runtime.itemTemplates[27001] = itemcatalog.Template{Vnum: 27001, Name: "transfer-guard self potion", Stackable: true, MaxCount: 200}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0xaaaaaaaa)
			ground := dropAndDecodeGroundAdd(t, flow, itemproto.InventoryPosition(5))
			template := itemcatalog.Template{Vnum: 27001, Name: "transfer-guard self potion", Stackable: true, MaxCount: 200}
			tc.mutate(&template)
			runtime.itemTemplates[27001] = template

			pickupOut := pickupGroundItem(t, flow, ground.VID)
			if len(pickupOut) != 1 {
				t.Fatalf("expected %s self-pickup to emit one info rejection, got %d frames", tc.name, len(pickupOut))
			}
			rejection, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, pickupOut[0]))
			if err != nil {
				t.Fatalf("decode %s self-pickup rejection: %v", tc.name, err)
			}
			if rejection.Type != chatproto.ChatTypeInfo || rejection.VID != 0 || rejection.Message != itemPickupInventoryFullInfoMessage {
				t.Fatalf("unexpected %s self-pickup rejection: %+v", tc.name, rejection)
			}
			account, err := accounts.Load(login)
			if err != nil {
				t.Fatalf("load %s self-pickup account: %v", tc.name, err)
			}
			if len(account.Characters[0].Inventory) != 0 {
				t.Fatalf("expected %s item to remain out of owner inventory after drop, got %#v", tc.name, account.Characters[0].Inventory)
			}
			runtime.itemTemplates[27001] = itemcatalog.Template{Vnum: 27001, Name: "transfer-guard self potion", Stackable: true, MaxCount: 200}
			ownerRetry := pickupGroundItem(t, flow, ground.VID)
			if len(ownerRetry) != 3 {
				t.Fatalf("expected unrestricted self retry to pick pending ground item back up after %s relax, got %d frames", tc.name, len(ownerRetry))
			}
		})
	}
}

func TestGameRuntimeItemPickupTransferGuardUsesTemplateRejectText(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PickupRejectTextOwner", 0x010301ad, 0x020401ad, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1107, Vnum: 27007, Count: 2, Slot: 5}}
	login := "pickup-reject-text-owner"
	issuePeerTicket(t, ticketStore, login, 0xadadadad, owner)
	if err := accounts.Save(accountstore.Account{Login: login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed pickup reject-text owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected pickup reject-text runtime error: %v", err)
	}
	runtime.itemTemplates[27007] = itemcatalog.Template{Vnum: 27007, Name: "Pickup Text Potion", Stackable: true, MaxCount: 200}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0xadadadad)
	ground := dropAndDecodeGroundAdd(t, flow, itemproto.InventoryPosition(5))
	runtime.itemTemplates[27007] = itemcatalog.Template{
		Vnum:             27007,
		Name:             "Pickup Text Potion",
		Stackable:        true,
		MaxCount:         200,
		AntiGet:          true,
		PickupRejectText: "The seal prevents picking up this item.",
	}

	pickupOut := pickupGroundItem(t, flow, ground.VID)
	if len(pickupOut) != 1 {
		t.Fatalf("expected pickup reject-text guard to emit one info rejection, got %d frames", len(pickupOut))
	}
	rejection, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, pickupOut[0]))
	if err != nil {
		t.Fatalf("decode pickup reject-text rejection: %v", err)
	}
	if rejection.Type != chatproto.ChatTypeInfo || rejection.VID != 0 || rejection.Message != "The seal prevents picking up this item." {
		t.Fatalf("unexpected pickup reject-text rejection: %+v", rejection)
	}
	if !runtime.sharedWorld.GroundItemExists(ground.VID) {
		t.Fatalf("expected pickup reject-text rejection to leave ground handle %08x pending", ground.VID)
	}
	account, err := accounts.Load(login)
	if err != nil {
		t.Fatalf("load pickup reject-text owner account: %v", err)
	}
	if len(account.Characters[0].Inventory) != 0 {
		t.Fatalf("expected rejected pickup item to remain out of owner inventory, got %#v", account.Characters[0].Inventory)
	}
}

func TestGameRuntimeItemPickupOwnerDeliveryUsesTemplateRejectText(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PickTextPartyOwner", 0x010301ae, 0x020401ae, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1108, Vnum: 27008, Count: 199, Slot: 5}}
	collector := peerVisibilityCharacter("PickTextPartyColl", 0x010301af, 0x020401af, 1320, 2320, 0, 101, 201)
	collector.Inventory = []inventory.ItemInstance{{ID: 2108, Vnum: 27008, Count: 1, Slot: 0}}
	ownerLogin := "odr-owner"
	collectorLogin := "odr-coll"
	issuePeerTicket(t, ticketStore, ownerLogin, 0xaeaeaeae, owner)
	issuePeerTicket(t, ticketStore, collectorLogin, 0xafafafaf, collector)
	for _, account := range []accountstore.Account{
		{Login: ownerLogin, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})},
		{Login: collectorLogin, Empire: collector.Empire, Characters: cloneCharacters([]loginticket.Character{collector})},
	} {
		if err := accounts.Save(account); err != nil {
			t.Fatalf("seed %s account: %v", account.Login, err)
		}
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected owner-delivery reject-text runtime error: %v", err)
	}
	currentTime := time.Unix(1700002520, 0)
	runtime.now = func() time.Time { return currentTime }
	runtime.sharedWorld.now = func() time.Time { return currentTime }
	runtime.itemTemplates[27008] = itemcatalog.Template{Vnum: 27008, Name: "Owner Pickup Text Potion", Stackable: true, MaxCount: 200}
	factory := runtime.SessionFactory()
	ownerFlow, _ := enterGameWithLoginTicket(t, factory, ownerLogin, 0xaeaeaeae)
	collectorFlow, _ := enterGameWithLoginTicket(t, factory, collectorLogin, 0xafafafaf)
	flushServerFrames(t, ownerFlow)
	flushServerFrames(t, collectorFlow)

	ground := dropAndDecodeGroundAdd(t, ownerFlow, itemproto.InventoryPosition(5))
	runtime.itemTemplates[27008] = itemcatalog.Template{
		Vnum:             27008,
		Name:             "Owner Pickup Text Potion",
		Stackable:        true,
		MaxCount:         200,
		AntiGive:         true,
		PickupRejectText: "The owner seal rejects party pickup.",
	}
	flushServerFrames(t, collectorFlow)

	if pickupOut := pickupGroundItem(t, collectorFlow, ground.VID); len(pickupOut) != 0 {
		t.Fatalf("expected exclusive ownership to reject non-owner pickup before release, got %d", len(pickupOut))
	}
	currentTime = currentTime.Add(bootstrapGroundItemOwnershipDuration)
	_ = flushServerFrames(t, collectorFlow)
	_ = flushServerFrames(t, ownerFlow)

	pickupOut := pickupGroundItem(t, collectorFlow, ground.VID)
	if len(pickupOut) != 1 {
		t.Fatalf("expected public reject-text pickup to emit one info rejection, got %d frames", len(pickupOut))
	}
	rejection, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, pickupOut[0]))
	if err != nil {
		t.Fatalf("decode public reject-text pickup rejection: %v", err)
	}
	if rejection.Type != chatproto.ChatTypeInfo || rejection.VID != 0 || rejection.Message != "The owner seal rejects party pickup." {
		t.Fatalf("unexpected public reject-text pickup rejection: %+v", rejection)
	}
	if queued := flushServerFrames(t, ownerFlow); len(queued) != 0 {
		t.Fatalf("expected rejected public reject-text pickup to avoid owner frames, got %d", len(queued))
	}
	if !runtime.sharedWorld.GroundItemExists(ground.VID) {
		t.Fatalf("expected public reject-text pickup to leave ground handle %08x pending", ground.VID)
	}
	ownerAccount, err := accounts.Load(ownerLogin)
	if err != nil {
		t.Fatalf("load public reject-text owner account: %v", err)
	}
	if len(ownerAccount.Characters[0].Inventory) != 0 {
		t.Fatalf("expected rejected public pickup item to remain out of owner inventory, got %#v", ownerAccount.Characters[0].Inventory)
	}
	collectorAccount, err := accounts.Load(collectorLogin)
	if err != nil {
		t.Fatalf("load public reject-text collector account: %v", err)
	}
	if !reflect.DeepEqual(collectorAccount.Characters[0].Inventory, collector.Inventory) {
		t.Fatalf("expected rejected public pickup to leave collector inventory unchanged, got %#v want %#v", collectorAccount.Characters[0].Inventory, collector.Inventory)
	}
}

func TestItemPickupRejectTextUsesTemplateMetadataWithFallback(t *testing.T) {
	if got := itemPickupRejectText(itemcatalog.Template{Vnum: 27007, Name: "Bound Pickup Potion", Stackable: true, MaxCount: 200, AntiGet: true}); got != itemPickupInventoryFullInfoMessage {
		t.Fatalf("expected default pickup rejection message, got %q", got)
	}
	template := itemcatalog.Template{Vnum: 27007, Name: "Sealed Pickup Potion", Stackable: true, MaxCount: 200, AntiGet: true, PickupRejectText: "The seal prevents picking up this item."}
	if got := itemPickupRejectText(template); got != template.PickupRejectText {
		t.Fatalf("expected template-authored pickup rejection message %q, got %q", template.PickupRejectText, got)
	}
}

func TestGameRuntimeRejectsPickupRejectTextWithoutOwnedGuardAtBoot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "item-templates.json")
	if err := os.WriteFile(path, []byte(`{"templates":[{"vnum":27011,"name":"Unguarded Pickup Message Potion","stackable":true,"max_count":200,"pickup_reject_message":"This item has no owned pickup rejection guard."}]}`), 0o644); err != nil {
		t.Fatalf("write invalid pickup reject-text template snapshot: %v", err)
	}
	itemStore := itemcatalog.NewFileStore(path)

	_, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(
		config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"},
		loginticket.NewFileStore(t.TempDir()),
		accountstore.NewFileStore(t.TempDir()),
		nil,
		nil,
		itemStore,
		nil,
	)
	if !errors.Is(err, itemcatalog.ErrInvalidSnapshot) {
		t.Fatalf("expected runtime boot to reject unguarded pickup_reject_message snapshot, got %v", err)
	}
}

func TestGameRuntimeItemPickupRejectsAntiGiveOwnerDeliveryWithoutCollectorMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("AntiGivePickupOwner", 0x0103019c, 0x0204019c, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1102, Vnum: 27001, Count: 199, Slot: 5}}
	collector := peerVisibilityCharacter("AntiGivePickupCollector", 0x0103019d, 0x0204019d, 1320, 2320, 0, 101, 201)
	collector.Inventory = []inventory.ItemInstance{{ID: 2102, Vnum: 27001, Count: 1, Slot: 0}}
	issuePeerTicket(t, ticketStore, "agod-owner", 0x9c9c9c9c, owner)
	issuePeerTicket(t, ticketStore, "agod-coll", 0x9d9d9d9d, collector)
	for _, account := range []accountstore.Account{
		{Login: "agod-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})},
		{Login: "agod-coll", Empire: collector.Empire, Characters: cloneCharacters([]loginticket.Character{collector})},
	} {
		if err := accounts.Save(account); err != nil {
			t.Fatalf("seed %s account: %v", account.Login, err)
		}
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected anti-give pickup runtime error: %v", err)
	}
	currentTime := time.Unix(1700002530, 0)
	runtime.now = func() time.Time { return currentTime }
	runtime.sharedWorld.now = func() time.Time { return currentTime }
	runtime.itemTemplates[27001] = itemcatalog.Template{Vnum: 27001, Name: "anti-give potion", Stackable: true, MaxCount: 200}
	factory := runtime.SessionFactory()
	ownerFlow, _ := enterGameWithLoginTicket(t, factory, "agod-owner", 0x9c9c9c9c)
	collectorFlow, _ := enterGameWithLoginTicket(t, factory, "agod-coll", 0x9d9d9d9d)
	flushServerFrames(t, ownerFlow)
	flushServerFrames(t, collectorFlow)

	ground := dropAndDecodeGroundAdd(t, ownerFlow, itemproto.InventoryPosition(5))
	runtime.itemTemplates[27001] = itemcatalog.Template{Vnum: 27001, Name: "anti-give potion", Stackable: true, MaxCount: 200, AntiGive: true}
	flushServerFrames(t, collectorFlow)

	if pickupOut := pickupGroundItem(t, collectorFlow, ground.VID); len(pickupOut) != 0 {
		t.Fatalf("expected exclusive ownership to reject anti-give non-owner pickup before release, got %d", len(pickupOut))
	}
	currentTime = currentTime.Add(bootstrapGroundItemOwnershipDuration)
	_ = flushServerFrames(t, collectorFlow)
	_ = flushServerFrames(t, ownerFlow)

	pickupOut := pickupGroundItem(t, collectorFlow, ground.VID)
	if len(pickupOut) != 1 {
		t.Fatalf("expected anti-give public pickup to emit one info rejection, got %d frames", len(pickupOut))
	}
	rejection, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, pickupOut[0]))
	if err != nil {
		t.Fatalf("decode anti-give public pickup rejection: %v", err)
	}
	if rejection.Type != chatproto.ChatTypeInfo || rejection.VID != 0 || rejection.Message != itemPickupInventoryFullInfoMessage {
		t.Fatalf("unexpected anti-give public pickup rejection: %+v", rejection)
	}
	if queued := flushServerFrames(t, ownerFlow); len(queued) != 0 {
		t.Fatalf("expected rejected anti-give public pickup to avoid owner frames, got %d", len(queued))
	}

	ownerAccount, err := accounts.Load("agod-owner")
	if err != nil {
		t.Fatalf("load anti-give pickup owner account: %v", err)
	}
	if len(ownerAccount.Characters[0].Inventory) != 0 {
		t.Fatalf("expected dropped anti-give item to remain out of owner inventory, got %#v", ownerAccount.Characters[0].Inventory)
	}
	collectorAccount, err := accounts.Load("agod-coll")
	if err != nil {
		t.Fatalf("load anti-give pickup collector account: %v", err)
	}
	if !reflect.DeepEqual(collectorAccount.Characters[0].Inventory, collector.Inventory) {
		t.Fatalf("expected rejected anti-give public pickup to leave collector inventory unchanged, got %#v want %#v", collectorAccount.Characters[0].Inventory, collector.Inventory)
	}
	runtime.itemTemplates[27001] = itemcatalog.Template{Vnum: 27001, Name: "anti-give potion", Stackable: true, MaxCount: 200}
	ownerRetry := pickupGroundItem(t, ownerFlow, ground.VID)
	if len(ownerRetry) != 3 {
		t.Fatalf("expected owner retry after relaxing anti-give to pick pending ground item back up, got %d frames", len(ownerRetry))
	}
}

func TestGameRuntimeItemPickupRestoresSelfDroppedWholeStack(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PickupOwner", 0x01030173, 0x02040173, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1003, Vnum: 27002, Count: 4, Slot: 5}}
	issuePeerTicket(t, ticketStore, "pickup-owner", 0x37373737, owner)
	if err := accounts.Save(accountstore.Account{Login: "pickup-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed pickup owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected item-pickup runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "pickup-owner", 0x37373737)
	ground := dropAndDecodeGroundAdd(t, flow, itemproto.InventoryPosition(5))

	pickupOut := pickupGroundItem(t, flow, ground.VID)
	if len(pickupOut) != 3 {
		t.Fatalf("expected pickup to emit GROUND_DEL, ITEM_SET, and ITEM_GET, got %d frames", len(pickupOut))
	}
	groundDel, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, pickupOut[0]))
	if err != nil {
		t.Fatalf("decode pickup ground del: %v", err)
	}
	if groundDel.VID != ground.VID {
		t.Fatalf("unexpected pickup ground del vid: got %d want %d", groundDel.VID, ground.VID)
	}
	set, err := itemproto.DecodeSet(decodeSingleFrame(t, pickupOut[1]))
	if err != nil {
		t.Fatalf("decode pickup item set: %v", err)
	}
	if set.Position != itemproto.InventoryPosition(5) || set.Vnum != 27002 || set.Count != 4 {
		t.Fatalf("unexpected pickup item set: %+v", set)
	}
	get, err := itemproto.DecodeGet(decodeSingleFrame(t, pickupOut[2]))
	if err != nil {
		t.Fatalf("decode pickup item get: %v", err)
	}
	if get != (itemproto.GetPacket{Vnum: 27002, Count: 4, Arg: itemproto.GetArgNormal}) {
		t.Fatalf("unexpected pickup item get: %+v", get)
	}

	account, err := accounts.Load("pickup-owner")
	if err != nil {
		t.Fatalf("load pickup owner account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("unexpected persisted inventory after pickup: got %#v want %#v", account.Characters[0].Inventory, owner.Inventory)
	}

	replayOut := pickupGroundItem(t, flow, ground.VID)
	if len(replayOut) != 0 {
		t.Fatalf("expected replayed pickup to fail closed, got %d frames", len(replayOut))
	}
}

func TestGameRuntimeItemPickupRejectsDeadCollectorWithoutRemovingGroundHandle(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("DeadPickupOwner", 0x010301bc, 0x020401bc, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1076, Vnum: 27032, Count: 1, Slot: 5}}
	collector := peerVisibilityCharacter("DeadPickupCollector", 0x010301bd, 0x020401bd, owner.X, owner.Y, 1, 101, 201)
	collector.Points[bootstrapPlayerPointValueIndex] = 0
	issuePeerTicket(t, ticketStore, "dead-pickup-owner", 0xbcbcbcbc, owner)
	issuePeerTicket(t, ticketStore, "dead-pickup-collector", 0xbdbdbdbd, collector)
	if err := accounts.Save(accountstore.Account{Login: "dead-pickup-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed dead-pickup owner account: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: "dead-pickup-collector", Empire: collector.Empire, Characters: cloneCharacters([]loginticket.Character{collector})}); err != nil {
		t.Fatalf("seed dead-pickup collector account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected dead-pickup runtime error: %v", err)
	}
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "dead-pickup-owner", 0xbcbcbcbc)
	defer closeSessionFlow(t, ownerFlow)
	collectorFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "dead-pickup-collector", 0xbdbdbdbd)
	defer closeSessionFlow(t, collectorFlow)
	flushServerFrames(t, ownerFlow)
	flushServerFrames(t, collectorFlow)

	ground := dropAndDecodeGroundAdd(t, ownerFlow, itemproto.InventoryPosition(5))
	if queued := flushServerFrames(t, collectorFlow); len(queued) != 0 {
		t.Fatalf("expected dead collector not to receive queued ground visibility frames, got %d", len(queued))
	}
	if deadOut := pickupGroundItem(t, collectorFlow, ground.VID); len(deadOut) != 0 {
		t.Fatalf("expected dead collector pickup to fail closed, got %d frames", len(deadOut))
	}

	ownerPickup := pickupGroundItem(t, ownerFlow, ground.VID)
	if len(ownerPickup) != 3 {
		t.Fatalf("expected rejected dead pickup to leave ground item available for owner, got %d owner pickup frames", len(ownerPickup))
	}
	groundDel, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, ownerPickup[0]))
	if err != nil {
		t.Fatalf("decode owner pickup ground del after dead collector rejection: %v", err)
	}
	if groundDel.VID != ground.VID {
		t.Fatalf("unexpected owner pickup ground del after dead collector rejection: got %d want %d", groundDel.VID, ground.VID)
	}
}

func TestGameSessionFlowPracticeMobItemPickupFailsClosedAfterImmediateRetaliationReachesOwnerHPFloor(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PickupDeadOwner", 0x0103021c, 0x0204021c, 1100, 2100, 0, 101, 201)
	owner.Points[bootstrapPlayerPointValueIndex] = 1
	owner.Inventory = []inventory.ItemInstance{{ID: 1111, Vnum: 27001, Count: 1, Slot: 5}}
	issuePeerTicket(t, store, "pickup-dead-owner", 0x53535353, owner)
	if err := accounts.Save(accountstore.Account{Login: "pickup-dead-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed immediate zero-HP pickup owner account: %v", err)
	}

	staticActorStore := staticstore.NewFileStore(t.TempDir() + "/static-actors.json")
	interactionStore := newInteractionDefinitionStore(t, nil)
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts, staticActorStore, interactionStore)
	if err != nil {
		t.Fatalf("unexpected pickup/practice-mob runtime error: %v", err)
	}
	currentTime := time.Unix(1700000830, 0)
	runtime.now = func() time.Time { return currentTime }
	bundle := contentbundle.Bundle{SpawnGroups: []contentbundle.SpawnGroup{{
		Ref:           "practice.mob_pickup_floor",
		Name:          "PracticeMobPickupFloor",
		MapIndex:      bootstrapMapIndex,
		X:             1200,
		Y:             2200,
		RaceNum:       101,
		CombatProfile: string(worldruntime.StaticActorCombatProfileTrainingDummy),
	}}}
	if _, err := runtime.ImportContentBundle(bundle); err != nil {
		t.Fatalf("import content practice-mob bundle for immediate zero-HP pickup denial: %v", err)
	}
	actors := runtime.StaticActors()
	if len(actors) != 1 {
		t.Fatalf("expected one content-loaded practice mob before immediate zero-HP pickup denial, got %#v", actors)
	}
	targetVID := uint32(actors[0].EntityID)

	flow, enterOut := enterGameWithLoginTicket(t, runtime.SessionFactory(), "pickup-dead-owner", 0x53535353)
	defer closeSessionFlow(t, flow)
	if len(enterOut) < 8 {
		t.Fatalf("expected pickup/practice-mob owner bootstrap to emit at least 8 frames, got %d", len(enterOut))
	}
	ground := dropAndDecodeGroundAdd(t, flow, itemproto.InventoryPosition(5))
	if !runtime.sharedWorld.GroundItemExists(ground.VID) {
		t.Fatal("expected pre-death dropped ground item to stay registered before pickup denial")
	}
	selectOut, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: targetVID})))
	if err != nil {
		t.Fatalf("unexpected target selection error before immediate zero-HP pickup denial: %v", err)
	}
	if len(selectOut) != 1 {
		t.Fatalf("expected target selection to emit 1 frame before immediate zero-HP pickup denial, got %d", len(selectOut))
	}
	drainAcceptedTargetCreateNewIfQueued(t, flow)
	attackOut, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientAttack(combatproto.ClientAttackPacket{
		AttackType: combatproto.ClientAttackTypeNormal,
		TargetVID:  targetVID,
	})))
	if err != nil {
		t.Fatalf("unexpected attack error before immediate zero-HP pickup denial: %v", err)
	}
	if len(attackOut) != 6 {
		t.Fatalf("expected immediate retaliation floor attack to emit 6 frames before immediate zero-HP pickup denial, got %d", len(attackOut))
	}
	currentTime = currentTime.Add(time.Second)
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no delayed retaliation frames after immediate zero-HP pickup denial setup, got %d", len(queued))
	}

	pickupOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientPickup(itemproto.ClientPickupPacket{VID: ground.VID})))
	if err != nil {
		t.Fatalf("unexpected item pickup error after immediate retaliation reached owner HP floor: %v", err)
	}
	if len(pickupOut) != 0 {
		t.Fatalf("expected item pickup to fail closed once immediate retaliation reached owner HP floor, got %d frames", len(pickupOut))
	}
	if !runtime.sharedWorld.GroundItemExists(ground.VID) {
		t.Fatal("expected immediate zero-HP pickup denial to leave ground item registered")
	}
	persisted, err := accounts.Load("pickup-dead-owner")
	if err != nil {
		t.Fatalf("load persisted immediate zero-HP pickup owner account: %v", err)
	}
	if len(persisted.Characters[0].Inventory) != 0 {
		t.Fatalf("expected dropped item to remain out of persisted inventory after denied pickup, got %#v", persisted.Characters[0].Inventory)
	}
}

func TestGameRuntimeItemPickupRemovesHandleButSkipsDeadOwnerDeliveryFrames(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("DeadOwnerFallback", 0x010301be, 0x020401be, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1077, Vnum: 27033, Count: 1, Slot: 5}}
	collector := peerVisibilityCharacter("DeadOwnerCollector", 0x010301bf, 0x020401bf, owner.X, owner.Y, 1, 101, 201)
	issuePeerTicket(t, ticketStore, "dead-owner-fallback", 0xbebebebe, owner)
	issuePeerTicket(t, ticketStore, "dead-owner-collector", 0xbfbfbfbf, collector)
	if err := accounts.Save(accountstore.Account{Login: "dead-owner-fallback", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed dead-owner fallback account: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: "dead-owner-collector", Empire: collector.Empire, Characters: cloneCharacters([]loginticket.Character{collector})}); err != nil {
		t.Fatalf("seed dead-owner collector account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected dead-owner fallback runtime error: %v", err)
	}
	currentTime := time.Unix(1700002540, 0)
	runtime.now = func() time.Time { return currentTime }
	runtime.sharedWorld.now = func() time.Time { return currentTime }
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "dead-owner-fallback", 0xbebebebe)
	defer closeSessionFlow(t, ownerFlow)
	collectorFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "dead-owner-collector", 0xbfbfbfbf)
	defer closeSessionFlow(t, collectorFlow)
	flushServerFrames(t, ownerFlow)
	flushServerFrames(t, collectorFlow)

	ground := dropAndDecodeGroundAdd(t, ownerFlow, itemproto.InventoryPosition(5))
	if queued := flushServerFrames(t, collectorFlow); len(queued) != 2 {
		t.Fatalf("expected collector to see owner ground add and ownership before owner death, got %d queued frames", len(queued))
	}

	if pickupOut := pickupGroundItem(t, collectorFlow, ground.VID); len(pickupOut) != 0 {
		t.Fatalf("expected exclusive ownership to reject non-owner pickup before release, got %d", len(pickupOut))
	}

	deadOwner := owner
	deadOwner.Points[bootstrapPlayerPointValueIndex] = 0
	if !runtime.applyLiveCharacterPersistedSnapshot(owner.Name, deadOwner) {
		t.Fatal("expected owner live snapshot update to mark owner dead")
	}
	runtime.sharedWorld.UpdateCharacterWithVisibilityTransition(1, owner, deadOwner, nil)
	_ = flushServerFrames(t, ownerFlow)

	currentTime = currentTime.Add(bootstrapGroundItemOwnershipDuration)
	_ = flushServerFrames(t, collectorFlow)
	_ = flushServerFrames(t, ownerFlow)

	collectorOut := pickupGroundItem(t, collectorFlow, ground.VID)
	if len(collectorOut) != 3 {
		t.Fatalf("expected collector public pickup to emit GROUND_DEL, ITEM_SET, and ITEM_GET, got %d frames", len(collectorOut))
	}
	if _, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, collectorOut[0])); err != nil {
		t.Fatalf("decode collector public ground del: %v", err)
	}
	set, err := itemproto.DecodeSet(decodeSingleFrame(t, collectorOut[1]))
	if err != nil {
		t.Fatalf("decode collector public item set: %v", err)
	}
	if set.Position != itemproto.InventoryPosition(5) || set.Vnum != 27033 || set.Count != 1 {
		t.Fatalf("unexpected collector public item set: %+v", set)
	}
	get, err := itemproto.DecodeGet(decodeSingleFrame(t, collectorOut[2]))
	if err != nil {
		t.Fatalf("decode collector public item get: %v", err)
	}
	if get != (itemproto.GetPacket{Vnum: 27033, Count: 1, Arg: itemproto.GetArgNormal}) {
		t.Fatalf("expected normal collector pickup notice after public release, got %+v", get)
	}
	if ownerQueued := flushServerFrames(t, ownerFlow); len(ownerQueued) != 0 {
		t.Fatalf("expected dead owner not to receive owner-delivery frames after public collector pickup, got %d", len(ownerQueued))
	}
	ownerAccount, err := accounts.Load("dead-owner-fallback")
	if err != nil {
		t.Fatalf("load owner after dead-owner public pickup: %v", err)
	}
	if len(ownerAccount.Characters[0].Inventory) != 0 {
		t.Fatalf("expected dead owner inventory to remain dropped/empty, got %#v", ownerAccount.Characters[0].Inventory)
	}
	collectorAccount, err := accounts.Load("dead-owner-collector")
	if err != nil {
		t.Fatalf("load collector after dead-owner public pickup: %v", err)
	}
	if !reflect.DeepEqual(collectorAccount.Characters[0].Inventory, []inventory.ItemInstance{{ID: 1077, Vnum: 27033, Count: 1, Slot: 5}}) {
		t.Fatalf("unexpected collector inventory after dead-owner public pickup: %#v", collectorAccount.Characters[0].Inventory)
	}
}

func TestGameRuntimeMapOccupancyIncludesPendingGroundItems(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("GroundMapOwner", 0x010301b4, 0x020401b4, 1400, 2400, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1074, Vnum: 27031, Count: 1, Slot: 6}}
	issuePeerTicket(t, ticketStore, "ground-map-owner", 0xb4b4b4b4, owner)
	if err := accounts.Save(accountstore.Account{Login: "ground-map-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed ground map owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected ground map runtime error: %v", err)
	}
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "ground-map-owner", 0xb4b4b4b4)
	ground := dropAndDecodeGroundAdd(t, ownerFlow, itemproto.InventoryPosition(6))

	maps := runtime.MapOccupancy()
	if len(maps) != 1 {
		t.Fatalf("expected one occupied map after ground drop, got %+v", maps)
	}
	if maps[0].MapIndex != bootstrapMapIndex || maps[0].GroundItemCount != 1 || len(maps[0].GroundItems) != 1 {
		t.Fatalf("unexpected ground occupancy summary: %+v", maps[0])
	}
	got := maps[0].GroundItems[0]
	if got.VID != ground.VID || got.Vnum != ground.Vnum || got.Count != 1 || got.OwnerName != owner.Name || got.X != owner.X || got.Y != owner.Y || got.Z != owner.Z {
		t.Fatalf("unexpected ground occupancy item: got %+v want vid=%d vnum=%d count=1 owner=%q pos=(%d,%d,%d)", got, ground.VID, ground.Vnum, owner.Name, owner.X, owner.Y, owner.Z)
	}

	_ = pickupGroundItem(t, ownerFlow, ground.VID)
	maps = runtime.MapOccupancy()
	if len(maps) != 1 || maps[0].GroundItemCount != 0 || len(maps[0].GroundItems) != 0 {
		t.Fatalf("expected ground occupancy to clear after pickup while character remains connected, got %+v", maps)
	}
}

func TestGameRuntimeMapOccupancyIncludesPendingGroundGold(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("GroundGoldMapOwner", 0x010301ba, 0x020401ba, 1450, 2450, 0, 101, 201)
	owner.Gold = 5000
	owner.Inventory = []inventory.ItemInstance{{ID: 1075, Vnum: 27031, Count: 1, Slot: 6}}
	issuePeerTicket(t, ticketStore, "ground-gold-map-owner", 0xbabababa, owner)
	if err := accounts.Save(accountstore.Account{Login: "ground-gold-map-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed ground gold map owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected ground gold map runtime error: %v", err)
	}
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "ground-gold-map-owner", 0xbabababa)
	out, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(6), Elk: 1200})))
	if err != nil {
		t.Fatalf("unexpected gold drop error: %v", err)
	}
	if len(out) != 3 {
		t.Fatalf("expected gold drop to emit POINT_CHANGE, GROUND_ADD, and OWNERSHIP, got %d frames", len(out))
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode ground gold add: %v", err)
	}

	maps := runtime.MapOccupancy()
	if len(maps) != 1 {
		t.Fatalf("expected one occupied map after ground gold drop, got %+v", maps)
	}
	if maps[0].MapIndex != bootstrapMapIndex || maps[0].GroundItemCount != 1 || len(maps[0].GroundItems) != 1 {
		t.Fatalf("unexpected ground gold occupancy summary: %+v", maps[0])
	}
	got := maps[0].GroundItems[0]
	if got.VID != ground.VID || got.Vnum != 1 || got.Count != 0 || got.GoldAmount != 1200 || got.OwnerName != owner.Name || got.X != owner.X || got.Y != owner.Y || got.Z != owner.Z {
		t.Fatalf("unexpected ground gold occupancy item: got %+v want vid=%d vnum=1 gold=1200 owner=%q pos=(%d,%d,%d)", got, ground.VID, owner.Name, owner.X, owner.Y, owner.Z)
	}

	_ = pickupGroundItem(t, ownerFlow, ground.VID)
	maps = runtime.MapOccupancy()
	if len(maps) != 1 || maps[0].GroundItemCount != 0 || len(maps[0].GroundItems) != 0 {
		t.Fatalf("expected ground gold occupancy to clear after pickup while character remains connected, got %+v", maps)
	}
}

func TestGameRuntimeItemDropBootstrapsPendingGroundItemsForLateVisibleEntrant(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("GroundLateOwner", 0x01030194, 0x02040194, 1400, 2400, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1034, Vnum: 27031, Count: 1, Slot: 6}}
	watcher := peerVisibilityCharacter("GroundLateWatcher", 0x01030195, 0x02040195, 1450, 2450, 0, 101, 201)
	issuePeerTicket(t, ticketStore, "ground-late-owner", 0x94949494, owner)
	issuePeerTicket(t, ticketStore, "ground-late-watcher", 0x95959595, watcher)
	for _, account := range []accountstore.Account{
		{Login: "ground-late-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})},
		{Login: "ground-late-watcher", Empire: watcher.Empire, Characters: cloneCharacters([]loginticket.Character{watcher})},
	} {
		if err := accounts.Save(account); err != nil {
			t.Fatalf("seed %s account: %v", account.Login, err)
		}
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected late-ground runtime error: %v", err)
	}
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "ground-late-owner", 0x94949494)
	ground := dropAndDecodeGroundAdd(t, ownerFlow, itemproto.InventoryPosition(6))

	_, watcherEnter := enterGameWithLoginTicket(t, runtime.SessionFactory(), "ground-late-watcher", 0x95959595)
	if len(watcherEnter) != 10 {
		t.Fatalf("expected self bootstrap, owner peer burst, and pending ground add/ownership for late entrant, got %d frames", len(watcherEnter))
	}
	lateGround, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, watcherEnter[8]))
	if err != nil {
		t.Fatalf("decode late entrant ground add: %v", err)
	}
	if lateGround != ground {
		t.Fatalf("unexpected late entrant ground add: got %+v want %+v", lateGround, ground)
	}
	ownership, err := itemproto.DecodeOwnership(decodeSingleFrame(t, watcherEnter[9]))
	if err != nil {
		t.Fatalf("decode late entrant ground ownership: %v", err)
	}
	if ownership != (itemproto.OwnershipPacket{VID: ground.VID, OwnerName: owner.Name}) {
		t.Fatalf("unexpected late entrant ground ownership: got %+v want vid %d owner %q", ownership, ground.VID, owner.Name)
	}
}

func TestGameRuntimeRadiusAOIItemDropPickupRebuildsGroundVisibilityOnMove(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("DropAOIOwner", 0x01030176, 0x02040176, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1005, Vnum: 27004, Count: 2, Slot: 7}}
	watcher := peerVisibilityCharacter("DropAOIWatcher", 0x01030177, 0x02040177, 1900, 2900, 0, 101, 201)
	issuePeerTicket(t, ticketStore, "drop-aoi-owner", 0x67676767, owner)
	issuePeerTicket(t, ticketStore, "drop-aoi-watcher", 0x77777777, watcher)
	if err := accounts.Save(accountstore.Account{Login: "drop-aoi-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed drop aoi owner account: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: "drop-aoi-watcher", Empire: watcher.Empire, Characters: cloneCharacters([]loginticket.Character{watcher})}); err != nil {
		t.Fatalf("seed drop aoi watcher account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{
		LegacyAddr:           ":13000",
		PublicAddr:           "127.0.0.1",
		VisibilityMode:       "radius",
		VisibilityRadius:     400,
		VisibilitySectorSize: 200,
	}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected radius item-drop runtime error: %v", err)
	}
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "drop-aoi-owner", 0x67676767)
	watcherFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "drop-aoi-watcher", 0x77777777)
	flushServerFrames(t, ownerFlow)
	if queued := flushServerFrames(t, watcherFlow); len(queued) != 0 {
		t.Fatalf("expected initially out-of-range watcher to see no owner frames, got %d", len(queued))
	}

	ground := dropAndDecodeGroundAdd(t, ownerFlow, itemproto.InventoryPosition(7))
	if queued := flushServerFrames(t, watcherFlow); len(queued) != 0 {
		t.Fatalf("expected out-of-range watcher to miss ground add, got %d frames", len(queued))
	}

	moveIn, err := watcherFlow.HandleClientFrame(decodeSingleFrame(t, movep.EncodeMove(movep.MovePacket{Func: 1, Arg: 0, Rot: 12, X: 1200, Y: 2200, Time: 0x11121314})))
	if err != nil {
		t.Fatalf("unexpected watcher move-in error: %v", err)
	}
	if !ownerMoveAckWithSpeed(t, moveIn) {
		t.Fatalf("expected one self move ack for watcher move-in, got %d", len(moveIn))
	}
	queuedIn := flushServerFrames(t, watcherFlow)
	if len(queuedIn) != 5 {
		t.Fatalf("expected peer bootstrap plus ground add/ownership after moving into range, got %d frames", len(queuedIn))
	}
	peerGround, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, queuedIn[3]))
	if err != nil {
		t.Fatalf("decode moved-in watcher ground add: %v", err)
	}
	if peerGround != ground {
		t.Fatalf("unexpected moved-in watcher ground add: got %+v want %+v", peerGround, ground)
	}
	ownership, err := itemproto.DecodeOwnership(decodeSingleFrame(t, queuedIn[4]))
	if err != nil {
		t.Fatalf("decode moved-in watcher ground ownership: %v", err)
	}
	if ownership != (itemproto.OwnershipPacket{VID: ground.VID, OwnerName: owner.Name}) {
		t.Fatalf("unexpected moved-in watcher ground ownership: got %+v want vid %d owner %q", ownership, ground.VID, owner.Name)
	}

	moveOut, err := watcherFlow.HandleClientFrame(decodeSingleFrame(t, movep.EncodeMove(movep.MovePacket{Func: 1, Arg: 0, Rot: 8, X: 1900, Y: 2900, Time: 0x11121315})))
	if err != nil {
		t.Fatalf("unexpected watcher move-out error: %v", err)
	}
	if !ownerMoveAckWithSpeed(t, moveOut) {
		t.Fatalf("expected one self move ack for watcher move-out, got %d", len(moveOut))
	}
	queuedOut := flushServerFrames(t, watcherFlow)
	if len(queuedOut) != 2 {
		t.Fatalf("expected peer delete plus ground delete after moving out of range, got %d frames", len(queuedOut))
	}
	groundDel, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, queuedOut[1]))
	if err != nil {
		t.Fatalf("decode moved-out watcher ground delete: %v", err)
	}
	if groundDel.VID != ground.VID {
		t.Fatalf("unexpected moved-out watcher ground delete: got %+v want vid %d", groundDel, ground.VID)
	}
}

func TestGameRuntimeExactPositionTransferRebuildsGroundItemVisibility(t *testing.T) {
	assertExactPositionTransferRebuildsGroundItemVisibility(t, func(flow service.SessionFlow, mover loginticket.Character) ([][]byte, error) {
		return flow.HandleClientFrame(decodeSingleFrame(t, movep.EncodeMove(movep.MovePacket{Func: 1, Arg: 0, Rot: 12, X: 1500, Y: 2600, Time: 0x51525354})))
	})
}

func TestGameRuntimeExactPositionSyncTransferRebuildsGroundItemVisibility(t *testing.T) {
	assertExactPositionTransferRebuildsGroundItemVisibility(t, func(flow service.SessionFlow, mover loginticket.Character) ([][]byte, error) {
		return flow.HandleClientFrame(decodeSingleFrame(t, movep.EncodeSyncPosition(movep.SyncPositionPacket{Elements: []movep.SyncPositionElement{{VID: mover.VID, X: 1500, Y: 2600}}})))
	})
}

func assertExactPositionTransferRebuildsGroundItemVisibility(t *testing.T, trigger func(service.SessionFlow, loginticket.Character) ([][]byte, error)) {
	t.Helper()
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	sourceDropper := peerVisibilityCharacter("TransferGroundSource", 0x01030178, 0x02040178, 1100, 2100, 0, 101, 201)
	sourceDropper.Inventory = []inventory.ItemInstance{{ID: 1006, Vnum: 27005, Count: 1, Slot: 8}}
	mover := peerVisibilityCharacter("TransferGroundMover", 0x01030179, 0x02040179, 1300, 2300, 0, 101, 201)
	destDropper := peerVisibilityCharacter("TransferGroundDest", 0x0103017a, 0x0204017a, 1700, 2800, 0, 101, 201)
	destDropper.MapIndex = 42
	destDropper.Inventory = []inventory.ItemInstance{{ID: 1007, Vnum: 27006, Count: 1, Slot: 9}}
	issuePeerTicket(t, ticketStore, "transfer-ground-source", 0x78787878, sourceDropper)
	issuePeerTicket(t, ticketStore, "transfer-ground-mover", 0x79797979, mover)
	issuePeerTicket(t, ticketStore, "transfer-ground-dest", 0x7a7a7a7a, destDropper)
	for _, account := range []accountstore.Account{
		{Login: "transfer-ground-source", Empire: sourceDropper.Empire, Characters: cloneCharacters([]loginticket.Character{sourceDropper})},
		{Login: "transfer-ground-mover", Empire: mover.Empire, Characters: cloneCharacters([]loginticket.Character{mover})},
		{Login: "transfer-ground-dest", Empire: destDropper.Empire, Characters: cloneCharacters([]loginticket.Character{destDropper})},
	} {
		if err := accounts.Save(account); err != nil {
			t.Fatalf("seed %s account: %v", account.Login, err)
		}
	}

	runtime, err := newGameRuntimeWithAccountStoreAndTransferTriggers(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, []bootstrapTransferTrigger{{
		SourceMapIndex: bootstrapMapIndex,
		SourceX:        1500,
		SourceY:        2600,
		TargetMapIndex: 42,
		TargetX:        1700,
		TargetY:        2800,
	}})
	if err != nil {
		t.Fatalf("unexpected transfer ground runtime error: %v", err)
	}
	factory := runtime.SessionFactory()
	sourceFlow, _ := enterGameWithLoginTicket(t, factory, "transfer-ground-source", 0x78787878)
	moverFlow, _ := enterGameWithLoginTicket(t, factory, "transfer-ground-mover", 0x79797979)
	destFlow, _ := enterGameWithLoginTicket(t, factory, "transfer-ground-dest", 0x7a7a7a7a)
	flushServerFrames(t, sourceFlow)
	flushServerFrames(t, moverFlow)
	flushServerFrames(t, destFlow)

	sourceGround := dropAndDecodeGroundAdd(t, sourceFlow, itemproto.InventoryPosition(8))
	if queued := flushServerFrames(t, moverFlow); len(queued) != 2 {
		t.Fatalf("expected mover to see source-map ground add plus ownership before transfer, got %d frames", len(queued))
	}
	destGround := dropAndDecodeGroundAdd(t, destFlow, itemproto.InventoryPosition(9))
	if queued := flushServerFrames(t, moverFlow); len(queued) != 0 {
		t.Fatalf("expected mover to miss destination-map ground add before transfer, got %d frames", len(queued))
	}

	transferOut, err := trigger(moverFlow, mover)
	if err != nil {
		t.Fatalf("unexpected transfer trigger error: %v", err)
	}
	if len(transferOut) != 12 {
		t.Fatalf("expected self bootstrap, peer del/add, ground del/add/ownership, and self GC::WARP transfer frames, got %d", len(transferOut))
	}
	sourceDelete, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, transferOut[8]))
	if err != nil {
		t.Fatalf("decode transfer source ground delete: %v", err)
	}
	if sourceDelete.VID != sourceGround.VID {
		t.Fatalf("unexpected source ground delete after transfer: got %+v want vid %d", sourceDelete, sourceGround.VID)
	}
	destAdd, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, transferOut[9]))
	if err != nil {
		t.Fatalf("decode transfer destination ground add: %v", err)
	}
	if destAdd != destGround {
		t.Fatalf("unexpected destination ground add after transfer: got %+v want %+v", destAdd, destGround)
	}
	destOwnership, err := itemproto.DecodeOwnership(decodeSingleFrame(t, transferOut[10]))
	if err != nil {
		t.Fatalf("decode transfer destination ground ownership: %v", err)
	}
	if destOwnership != (itemproto.OwnershipPacket{VID: destGround.VID, OwnerName: destDropper.Name}) {
		t.Fatalf("unexpected destination ground ownership after transfer: got %+v want vid %d owner %q", destOwnership, destGround.VID, destDropper.Name)
	}
	assertSelfWarpClosesTransfer(t, transferOut, 1700, 2800)
	if queued := flushServerFrames(t, moverFlow); len(queued) != 0 {
		t.Fatalf("expected no queued mover frames after immediate transfer ground rebuild, got %d", len(queued))
	}
}

func TestGameRuntimeItemPickupRejectsVisibleButOutOfReachGroundItem(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PickupFarOwner", 0x01030198, 0x02040198, 1400, 2400, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1030, Vnum: 27001, Count: 2, Slot: 6}}
	collector := peerVisibilityCharacter("PickupFarCollector", 0x01030199, 0x02040199, 1900, 2400, 0, 101, 201)
	issuePeerTicket(t, ticketStore, "pickup-far-owner", 0x98989898, owner)
	issuePeerTicket(t, ticketStore, "pickup-far-collector", 0x99999999, collector)
	for _, account := range []accountstore.Account{
		{Login: "pickup-far-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})},
		{Login: "pickup-far-collector", Empire: collector.Empire, Characters: cloneCharacters([]loginticket.Character{collector})},
	} {
		if err := accounts.Save(account); err != nil {
			t.Fatalf("seed %s account: %v", account.Login, err)
		}
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{
		LegacyAddr:           ":13000",
		PublicAddr:           "127.0.0.1",
		VisibilityMode:       "radius",
		VisibilityRadius:     900,
		VisibilitySectorSize: 300,
	}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected out-of-reach pickup runtime error: %v", err)
	}
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "pickup-far-owner", 0x98989898)
	collectorFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "pickup-far-collector", 0x99999999)
	flushServerFrames(t, ownerFlow)
	flushServerFrames(t, collectorFlow)

	ground := dropAndDecodeGroundAdd(t, ownerFlow, itemproto.InventoryPosition(6))
	if queued := flushServerFrames(t, collectorFlow); len(queued) != 2 {
		t.Fatalf("expected collector to see visible-but-far ground item, got %d queued frames", len(queued))
	}
	out := pickupGroundItem(t, collectorFlow, ground.VID)
	if len(out) != 0 {
		t.Fatalf("expected visible-but-out-of-reach pickup to fail closed, got %d frames", len(out))
	}

	ownerAccount, err := accounts.Load("pickup-far-owner")
	if err != nil {
		t.Fatalf("load out-of-reach pickup owner account: %v", err)
	}
	if !reflect.DeepEqual(ownerAccount.Characters[0].Inventory, []inventory.ItemInstance{}) {
		t.Fatalf("expected owner inventory to remain dropped after rejected far pickup, got %#v", ownerAccount.Characters[0].Inventory)
	}
	collectorAccount, err := accounts.Load("pickup-far-collector")
	if err != nil {
		t.Fatalf("load out-of-reach pickup collector account: %v", err)
	}
	if len(collectorAccount.Characters[0].Inventory) != 0 {
		t.Fatalf("expected rejected far pickup to leave collector inventory unchanged, got %#v", collectorAccount.Characters[0].Inventory)
	}
	if retry := pickupGroundItem(t, ownerFlow, ground.VID); len(retry) != 3 {
		t.Fatalf("expected ground handle to remain pending for owner retry, got %d frames", len(retry))
	}
}

func TestGameRuntimeItemPickupMergesOwnedVisibleDropIntoCompatibleStack(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PickupMergeOwner", 0x01030182, 0x02040182, 1400, 2400, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 1011, Vnum: 27001, Count: 2, Slot: 6},
		{ID: 2011, Vnum: 27001, Count: 3, Slot: 0},
	}
	issuePeerTicket(t, ticketStore, "pickup-merge-owner", 0x82828282, owner)
	if err := accounts.Save(accountstore.Account{Login: "pickup-merge-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed pickup merge owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected item-pickup merge runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "pickup-merge-owner", 0x82828282)
	flushServerFrames(t, flow)
	ground := dropAndDecodeGroundAdd(t, flow, itemproto.InventoryPosition(6))

	pickupOut := pickupGroundItem(t, flow, ground.VID)
	if len(pickupOut) != 3 {
		t.Fatalf("expected merged pickup to emit GROUND_DEL, ITEM_UPDATE, and ITEM_GET, got %d frames", len(pickupOut))
	}
	groundDel, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, pickupOut[0]))
	if err != nil {
		t.Fatalf("decode merged pickup ground del: %v", err)
	}
	if groundDel.VID != ground.VID {
		t.Fatalf("unexpected merged pickup ground del: got %+v want vid %d", groundDel, ground.VID)
	}
	update, err := itemproto.DecodeUpdate(decodeSingleFrame(t, pickupOut[1]))
	if err != nil {
		t.Fatalf("decode merged pickup item update: %v", err)
	}
	if update.Position != itemproto.InventoryPosition(0) || update.Count != 5 {
		t.Fatalf("expected pickup to merge into lowest compatible slot 0 with count 5, got %+v", update)
	}
	get, err := itemproto.DecodeGet(decodeSingleFrame(t, pickupOut[2]))
	if err != nil {
		t.Fatalf("decode merged pickup item get: %v", err)
	}
	if get != (itemproto.GetPacket{Vnum: 27001, Count: 2, Arg: itemproto.GetArgNormal}) {
		t.Fatalf("unexpected merged pickup item get: %+v", get)
	}
	account, err := accounts.Load("pickup-merge-owner")
	if err != nil {
		t.Fatalf("load pickup merge owner account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{{ID: 2011, Vnum: 27001, Count: 5, Slot: 0}}
	if !reflect.DeepEqual(account.Characters[0].Inventory, wantInventory) {
		t.Fatalf("unexpected persisted inventory after merged pickup: got %#v want %#v", account.Characters[0].Inventory, wantInventory)
	}
	if replayOut := pickupGroundItem(t, flow, ground.VID); len(replayOut) != 0 {
		t.Fatalf("expected replay after merged pickup to fail closed, got %d frames", len(replayOut))
	}
}

func TestGameRuntimeItemPickupRejectsMissingTemplateWithoutRemovingGroundItem(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PickupTemplateMissingOwner", 0x010301a3, 0x020401a3, 1400, 2400, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1041, Vnum: 27006, Count: 2, Slot: 6}}
	issuePeerTicket(t, ticketStore, "pickup-template-missing-owner", 0xa3a3a3a3, owner)
	if err := accounts.Save(accountstore.Account{Login: "pickup-template-missing-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed pickup template-missing owner account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 27006, Name: "Ground Potion", Stackable: true, MaxCount: 200}})
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
	if err != nil {
		t.Fatalf("unexpected item-pickup template-missing runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "pickup-template-missing-owner", 0xa3a3a3a3)
	flushServerFrames(t, flow)
	ground := dropAndDecodeGroundAdd(t, flow, itemproto.InventoryPosition(6))
	delete(runtime.itemTemplates, 27006)

	pickupOut := pickupGroundItem(t, flow, ground.VID)
	if len(pickupOut) != 0 {
		t.Fatalf("expected missing pickup template to reject without frames, got %d", len(pickupOut))
	}
	account, err := accounts.Load("pickup-template-missing-owner")
	if err != nil {
		t.Fatalf("load pickup template-missing owner account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, []inventory.ItemInstance{}) {
		t.Fatalf("expected rejected missing-template pickup to leave owner inventory dropped, got %#v", account.Characters[0].Inventory)
	}

	runtime.itemTemplates[27006] = itemcatalog.Template{Vnum: 27006, Name: "Recovered Ground Potion", Stackable: true, MaxCount: 200}
	retryOut := pickupGroundItem(t, flow, ground.VID)
	if len(retryOut) != 3 {
		t.Fatalf("expected ground handle to remain pending after missing-template rejection, got %d frames", len(retryOut))
	}
}

func TestGameRuntimeItemPickupRejectsOverTemplateMaxGroundStackWithoutRemovingGroundItem(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PickupOverMaxOwner", 0x01030195, 0x02040195, 1400, 2400, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1023, Vnum: 27007, Count: 2, Slot: 6}}
	issuePeerTicket(t, ticketStore, "pickup-over-max-owner", 0x95959595, owner)
	if err := accounts.Save(accountstore.Account{Login: "pickup-over-max-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed pickup over-template-max owner account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27007,
		Name:      "Tiny Stack Potion",
		Stackable: true,
		MaxCount:  200,
	}})
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
	if err != nil {
		t.Fatalf("unexpected item-pickup over-template-max runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "pickup-over-max-owner", 0x95959595)
	flushServerFrames(t, flow)
	ground := dropAndDecodeGroundAdd(t, flow, itemproto.InventoryPosition(6))
	runtime.itemTemplates[27007] = itemcatalog.Template{Vnum: 27007, Name: "Tiny Stack Potion", Stackable: true, MaxCount: 1}

	pickupOut := pickupGroundItem(t, flow, ground.VID)
	if len(pickupOut) != 0 {
		t.Fatalf("expected over-template-max pickup to reject without frames, got %d", len(pickupOut))
	}
	account, err := accounts.Load("pickup-over-max-owner")
	if err != nil {
		t.Fatalf("load pickup over-template-max owner account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, []inventory.ItemInstance{}) {
		t.Fatalf("expected rejected pickup to leave owner inventory dropped, got %#v", account.Characters[0].Inventory)
	}

	runtime.itemTemplates[27007] = itemcatalog.Template{Vnum: 27007, Name: "Tiny Stack Potion", Stackable: true, MaxCount: 200}
	retryOut := pickupGroundItem(t, flow, ground.VID)
	if len(retryOut) != 3 {
		t.Fatalf("expected ground handle to remain pending after over-template-max rejection, got %d frames", len(retryOut))
	}
}

func TestGameRuntimeItemPickupAcceptsAuthoredEquipSlotTemplateAsCarriedItem(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PickupEquipTemplateOwner", 0x010301a4, 0x020401a4, 1400, 2400, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1042, Vnum: 27008, Count: 1, Slot: 6}}
	issuePeerTicket(t, ticketStore, "pickup-equip-template-owner", 0xa4a4a4a4, owner)
	if err := accounts.Save(accountstore.Account{Login: "pickup-equip-template-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed pickup equip-template owner account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 27008, Name: "Ground Test Item", Stackable: true, MaxCount: 200}})
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
	if err != nil {
		t.Fatalf("unexpected item-pickup equip-template runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "pickup-equip-template-owner", 0xa4a4a4a4)
	flushServerFrames(t, flow)
	ground := dropAndDecodeGroundAdd(t, flow, itemproto.InventoryPosition(6))
	runtime.itemTemplates[27008] = itemcatalog.Template{Vnum: 27008, Name: "Authored Ground Armor", Stackable: false, MaxCount: 1, EquipSlot: inventory.EquipmentSlotBody.String()}

	pickupOut := pickupGroundItem(t, flow, ground.VID)
	if len(pickupOut) != 3 {
		t.Fatalf("expected authored equip-slot pickup template to emit GROUND_DEL, ITEM_SET, ITEM_GET, got %d", len(pickupOut))
	}
	if groundDel, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, pickupOut[0])); err != nil || groundDel.VID != ground.VID {
		t.Fatalf("unexpected equip-template pickup ground delete: %+v err=%v", groundDel, err)
	}
	set, err := itemproto.DecodeSet(decodeSingleFrame(t, pickupOut[1]))
	if err != nil {
		t.Fatalf("decode equip-template pickup item set: %v", err)
	}
	if set.Position != itemproto.InventoryPosition(6) || set.Vnum != 27008 || set.Count != 1 || set.Flags&itemproto.ItemFlagStackable != 0 {
		t.Fatalf("unexpected equip-template pickup item set: %+v", set)
	}
	get, err := itemproto.DecodeGet(decodeSingleFrame(t, pickupOut[2]))
	if err != nil {
		t.Fatalf("decode equip-template pickup notice: %v", err)
	}
	if get != (itemproto.GetPacket{Vnum: 27008, Count: 1, Arg: itemproto.GetArgNormal}) {
		t.Fatalf("unexpected equip-template pickup notice: %+v", get)
	}
	account, err := accounts.Load("pickup-equip-template-owner")
	if err != nil {
		t.Fatalf("load pickup equip-template owner account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{{ID: 1042, Vnum: 27008, Count: 1, Slot: 6}}
	if !reflect.DeepEqual(account.Characters[0].Inventory, wantInventory) {
		t.Fatalf("expected accepted equip-template pickup to restore carried inventory, got %#v want %#v", account.Characters[0].Inventory, wantInventory)
	}
	if retryOut := pickupGroundItem(t, flow, ground.VID); len(retryOut) != 0 {
		t.Fatalf("expected accepted equip-template pickup to remove ground handle, got retry frames=%d", len(retryOut))
	}
}

func TestGameRuntimeItemPickupRejectsMismatchedLoadedTemplateWithoutRemovingGroundItem(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PickupTemplateMismatchOwner", 0x01030191, 0x02040191, 1400, 2400, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1021, Vnum: 27004, Count: 2, Slot: 6}}
	issuePeerTicket(t, ticketStore, "pickup-template-mismatch-owner", 0x91919191, owner)
	if err := accounts.Save(accountstore.Account{Login: "pickup-template-mismatch-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed pickup template-mismatch owner account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27004,
		Name:      "Wrong Ground Potion",
		Stackable: true,
		MaxCount:  200,
	}})
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
	if err != nil {
		t.Fatalf("unexpected item-pickup template-mismatch runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "pickup-template-mismatch-owner", 0x91919191)
	flushServerFrames(t, flow)
	ground := dropAndDecodeGroundAdd(t, flow, itemproto.InventoryPosition(6))
	// Mutate the loaded runtime template after drop so the ground item's vnum still
	// has an entry, but the authored template no longer matches that vnum at pickup.
	runtime.itemTemplates[27004] = itemcatalog.Template{Vnum: 27005, Name: "Mismatched Ground Potion", Stackable: true, MaxCount: 200}

	pickupOut := pickupGroundItem(t, flow, ground.VID)
	if len(pickupOut) != 0 {
		t.Fatalf("expected mismatched pickup template to reject without frames, got %d", len(pickupOut))
	}
	account, err := accounts.Load("pickup-template-mismatch-owner")
	if err != nil {
		t.Fatalf("load pickup template-mismatch owner account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, []inventory.ItemInstance{}) {
		t.Fatalf("expected rejected pickup to leave owner inventory dropped, got %#v", account.Characters[0].Inventory)
	}

	// Restore a valid matching template before retrying so the pending handle can
	// prove it was not removed by the failed metadata guard.
	runtime.itemTemplates[27004] = itemcatalog.Template{Vnum: 27004, Name: "Wrong Ground Potion", Stackable: true, MaxCount: 200}
	retryOut := pickupGroundItem(t, flow, ground.VID)
	if len(retryOut) != 3 {
		t.Fatalf("expected ground handle to remain pending after metadata rejection, got %d frames", len(retryOut))
	}
}

func TestGameRuntimeItemPickupAntiStackTemplateFailsClosedWithoutRemovingGround(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PickupAntiStackOwner", 0x0103018f, 0x0204018f, 1400, 2400, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 2019, Vnum: 27003, Count: 3, Slot: 0},
		{ID: 1019, Vnum: 27003, Count: 2, Slot: 6},
	}
	issuePeerTicket(t, ticketStore, "pickup-anti-stack-owner", 0x8f8f8f8f, owner)
	if err := accounts.Save(accountstore.Account{Login: "pickup-anti-stack-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed pickup anti-stack owner account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27003,
		Name:      "Anti-stack Potion",
		Stackable: true,
		MaxCount:  200,
		AntiStack: true,
	}})

	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
	if err != nil {
		t.Fatalf("unexpected item-pickup anti-stack runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "pickup-anti-stack-owner", 0x8f8f8f8f)
	flushServerFrames(t, flow)
	ownerEntity, ok := runtime.sharedWorld.entities.PlayerByName(owner.Name)
	if !ok {
		t.Fatal("expected anti-stack owner to be registered in shared world")
	}
	const groundVID uint32 = 0x07008f8f
	if !runtime.sharedWorld.RegisterGroundItem(ownerEntity.Entity.ID, "pickup-anti-stack-owner", owner, groundVID, inventory.ItemInstance{ID: 3019, Vnum: 27003, Count: 2, Slot: 6}) {
		t.Fatal("expected direct anti-stack ground registration to succeed")
	}
	accountBeforePickup, err := accounts.Load("pickup-anti-stack-owner")
	if err != nil {
		t.Fatalf("load pickup anti-stack owner account before pickup: %v", err)
	}

	pickupOut := pickupGroundItem(t, flow, groundVID)
	if len(pickupOut) != 1 {
		t.Fatalf("expected anti-stack pickup to emit one inventory-full info frame, got %d frames", len(pickupOut))
	}
	chat, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, pickupOut[0]))
	if err != nil {
		t.Fatalf("decode anti-stack pickup info chat: %v", err)
	}
	if chat.Type != chatproto.ChatTypeInfo || chat.VID != 0 || chat.Message != itemPickupInventoryFullInfoMessage {
		t.Fatalf("unexpected anti-stack pickup rejection chat: %+v", chat)
	}
	if !runtime.sharedWorld.GroundItemExists(groundVID) {
		t.Fatalf("expected anti-stack pickup rejection to leave ground handle %08x pending", groundVID)
	}
	account, err := accounts.Load("pickup-anti-stack-owner")
	if err != nil {
		t.Fatalf("load pickup anti-stack owner account: %v", err)
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, accountBeforePickup.Characters[0].Inventory) {
		t.Fatalf("expected anti-stack pickup rejection to preserve inventory, got %#v want %#v", account.Characters[0].Inventory, accountBeforePickup.Characters[0].Inventory)
	}
}

func TestGameRuntimeItemPickupMergePreservesTargetItemQuickslot(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PickupQuickslotOwner", 0x01030191, 0x02040191, 1400, 2400, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 2021, Vnum: 27003, Count: 3, Slot: 0},
		{ID: 1021, Vnum: 27003, Count: 2, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 0},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 0},
	}
	issuePeerTicket(t, ticketStore, "pickup-quickslot-owner", 0x91919191, owner)
	if err := accounts.Save(accountstore.Account{Login: "pickup-quickslot-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed pickup quickslot owner account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 27003, Name: "Quickslot Merge Potion", Stackable: true, MaxCount: 200}})

	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, itemStore)
	if err != nil {
		t.Fatalf("unexpected item-pickup quickslot runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "pickup-quickslot-owner", 0x91919191)
	flushServerFrames(t, flow)
	ground := dropAndDecodeGroundAdd(t, flow, itemproto.InventoryPosition(6))

	pickupOut := pickupGroundItem(t, flow, ground.VID)
	if len(pickupOut) != 3 {
		t.Fatalf("expected merge pickup to emit GROUND_DEL, ITEM_UPDATE, and ITEM_GET without quickslot frames, got %d frames", len(pickupOut))
	}
	update, err := itemproto.DecodeUpdate(decodeSingleFrame(t, pickupOut[1]))
	if err != nil {
		t.Fatalf("decode quickslot-preserving pickup update: %v", err)
	}
	if update.Position != itemproto.InventoryPosition(0) || update.Count != 5 {
		t.Fatalf("expected pickup to merge into quickslotted target slot 0, got %+v", update)
	}
	account, err := accounts.Load("pickup-quickslot-owner")
	if err != nil {
		t.Fatalf("load pickup quickslot owner account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{{ID: 2021, Vnum: 27003, Count: 5, Slot: 0}}
	if !reflect.DeepEqual(account.Characters[0].Inventory, wantInventory) {
		t.Fatalf("unexpected persisted pickup inventory: got %#v want %#v", account.Characters[0].Inventory, wantInventory)
	}
	if !reflect.DeepEqual(account.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("expected pickup merge to preserve target item and non-item quickslots, got %#v want %#v", account.Characters[0].Quickslots, owner.Quickslots)
	}
}

func TestGameRuntimeItemPickupSplitsStackableDropAcrossPartialStacksAndFreshSlot(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PickupSplitOwner", 0x01030184, 0x02040184, 1400, 2400, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 1013, Vnum: 27001, Count: 5, Slot: 6},
		{ID: 2013, Vnum: 27001, Count: 198, Slot: 0},
		{ID: 3013, Vnum: 27001, Count: 199, Slot: 2},
	}
	issuePeerTicket(t, ticketStore, "pickup-split-owner", 0x84848484, owner)
	if err := accounts.Save(accountstore.Account{Login: "pickup-split-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed pickup split owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected item-pickup split runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "pickup-split-owner", 0x84848484)
	flushServerFrames(t, flow)
	ground := dropAndDecodeGroundAdd(t, flow, itemproto.InventoryPosition(6))

	pickupOut := pickupGroundItem(t, flow, ground.VID)
	if len(pickupOut) != 5 {
		t.Fatalf("expected split pickup to emit GROUND_DEL, two ITEM_UPDATEs, ITEM_SET, and ITEM_GET, got %d frames", len(pickupOut))
	}
	firstUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, pickupOut[1]))
	if err != nil {
		t.Fatalf("decode split pickup first update: %v", err)
	}
	if firstUpdate.Position != itemproto.InventoryPosition(0) || firstUpdate.Count != 200 {
		t.Fatalf("unexpected first split pickup update: %+v", firstUpdate)
	}
	secondUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, pickupOut[2]))
	if err != nil {
		t.Fatalf("decode split pickup second update: %v", err)
	}
	if secondUpdate.Position != itemproto.InventoryPosition(2) || secondUpdate.Count != 200 {
		t.Fatalf("unexpected second split pickup update: %+v", secondUpdate)
	}
	set, err := itemproto.DecodeSet(decodeSingleFrame(t, pickupOut[3]))
	if err != nil {
		t.Fatalf("decode split pickup remainder set: %v", err)
	}
	if set.Position != itemproto.InventoryPosition(6) || set.Vnum != 27001 || set.Count != 2 {
		t.Fatalf("unexpected split pickup remainder set: %+v", set)
	}
	get, err := itemproto.DecodeGet(decodeSingleFrame(t, pickupOut[4]))
	if err != nil {
		t.Fatalf("decode split pickup item get: %v", err)
	}
	if get != (itemproto.GetPacket{Vnum: 27001, Count: 5, Arg: itemproto.GetArgNormal}) {
		t.Fatalf("unexpected split pickup get: %+v", get)
	}
	account, err := accounts.Load("pickup-split-owner")
	if err != nil {
		t.Fatalf("load pickup split owner account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{
		{ID: 2013, Vnum: 27001, Count: 200, Slot: 0},
		{ID: 3013, Vnum: 27001, Count: 200, Slot: 2},
		{ID: 1013, Vnum: 27001, Count: 2, Slot: 6},
	}
	if !reflect.DeepEqual(account.Characters[0].Inventory, wantInventory) {
		t.Fatalf("unexpected persisted inventory after split pickup: got %#v want %#v", account.Characters[0].Inventory, wantInventory)
	}
}

func TestGameRuntimeItemPickupRestoresOwnedVisibleDropToOriginalSlotWhenOriginalSlotIsFree(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PickupFirstEmptyOwner", 0x0103017b, 0x0204017b, 1400, 2400, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1008, Vnum: 27007, Count: 2, Slot: 6}}
	owner.Inventory = append(owner.Inventory, inventory.ItemInstance{ID: 2008, Vnum: 27008, Count: 1, Slot: 0})
	issuePeerTicket(t, ticketStore, "pickup-first-empty-owner", 0x7b7b7b7b, owner)
	if err := accounts.Save(accountstore.Account{Login: "pickup-first-empty-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed pickup first-empty owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected item-pickup runtime error: %v", err)
	}
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "pickup-first-empty-owner", 0x7b7b7b7b)
	collectorFlow := ownerFlow
	flushServerFrames(t, ownerFlow)
	ground := dropAndDecodeGroundAdd(t, ownerFlow, itemproto.InventoryPosition(6))

	pickupOut := pickupGroundItem(t, collectorFlow, ground.VID)
	if len(pickupOut) != 3 {
		t.Fatalf("expected occupied-original pickup to emit GROUND_DEL, ITEM_SET, and ITEM_GET, got %d frames", len(pickupOut))
	}
	set, err := itemproto.DecodeSet(decodeSingleFrame(t, pickupOut[1]))
	if err != nil {
		t.Fatalf("decode occupied-original pickup item set: %v", err)
	}
	if set.Position != itemproto.InventoryPosition(6) || set.Vnum != 27007 || set.Count != 2 {
		t.Fatalf("expected pickup to restore original slot 6, got %+v", set)
	}
	get, err := itemproto.DecodeGet(decodeSingleFrame(t, pickupOut[2]))
	if err != nil {
		t.Fatalf("decode occupied-original pickup item get: %v", err)
	}
	if get != (itemproto.GetPacket{Vnum: 27007, Count: 2, Arg: itemproto.GetArgNormal}) {
		t.Fatalf("unexpected occupied-original pickup item get: %+v", get)
	}
	ownerAccount, err := accounts.Load("pickup-first-empty-owner")
	if err != nil {
		t.Fatalf("load pickup first-empty owner account: %v", err)
	}
	wantOwnerInventory := []inventory.ItemInstance{
		{ID: 2008, Vnum: 27008, Count: 1, Slot: 0},
		{ID: 1008, Vnum: 27007, Count: 2, Slot: 6},
	}
	if !reflect.DeepEqual(ownerAccount.Characters[0].Inventory, wantOwnerInventory) {
		t.Fatalf("unexpected persisted owner inventory after occupied-original pickup: got %#v want %#v", ownerAccount.Characters[0].Inventory, wantOwnerInventory)
	}
	if replayOut := pickupGroundItem(t, ownerFlow, ground.VID); len(replayOut) != 0 {
		t.Fatalf("expected owner replay after occupied-original pickup to fail closed, got %d frames", len(replayOut))
	}
}

func TestGameRuntimeItemPickupIgnoresCollectorCapacityWhenDeliveringToOwner(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("CapacityOwner", 0x010301d0, 0x020401d0, 1400, 2400, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 3050, Vnum: 27010, Count: 2, Slot: 6}}
	collector := peerVisibilityCharacter("CapacityCollector", 0x010301d1, 0x020401d1, 1450, 2450, 0, 101, 201)
	collector.Inventory = fullBootstrapInventoryExcept(27011, 1, 9000)
	ownerLogin := "capacity-owner"
	collectorLogin := "capacity-collector"
	issuePeerTicket(t, ticketStore, ownerLogin, 0xd0d00001, owner)
	issuePeerTicket(t, ticketStore, collectorLogin, 0xd0d00002, collector)
	for _, account := range []accountstore.Account{
		{Login: ownerLogin, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})},
		{Login: collectorLogin, Empire: collector.Empire, Characters: cloneCharacters([]loginticket.Character{collector})},
	} {
		if err := accounts.Save(account); err != nil {
			t.Fatalf("seed %s account: %v", account.Login, err)
		}
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected capacity pickup runtime error: %v", err)
	}
	currentTime := time.Unix(1700002550, 0)
	runtime.now = func() time.Time { return currentTime }
	runtime.sharedWorld.now = func() time.Time { return currentTime }
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), ownerLogin, 0xd0d00001)
	collectorFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), collectorLogin, 0xd0d00002)
	flushServerFrames(t, ownerFlow)
	ground := dropAndDecodeGroundAdd(t, ownerFlow, itemproto.InventoryPosition(6))
	flushServerFrames(t, collectorFlow)

	if pickupOut := pickupGroundItem(t, collectorFlow, ground.VID); len(pickupOut) != 0 {
		t.Fatalf("expected exclusive ownership to reject full-inventory non-owner pickup before release, got %d", len(pickupOut))
	}
	currentTime = currentTime.Add(bootstrapGroundItemOwnershipDuration)
	_ = flushServerFrames(t, collectorFlow)
	_ = flushServerFrames(t, ownerFlow)

	collectorOut := pickupGroundItem(t, collectorFlow, ground.VID)
	if len(collectorOut) != 1 {
		t.Fatalf("expected full collector inventory public pickup to emit inventory-full info, got %d frames", len(collectorOut))
	}
	collectorAccount, err := accounts.Load(collectorLogin)
	if err != nil {
		t.Fatalf("load capacity collector account: %v", err)
	}
	if !reflect.DeepEqual(collectorAccount.Characters[0].Inventory, collector.Inventory) {
		t.Fatalf("expected full collector inventory to stay unchanged after rejected public pickup, got %#v want %#v", collectorAccount.Characters[0].Inventory, collector.Inventory)
	}
}

func TestGameRuntimeItemPickupOwnedByPartyMemberUsesOwnerCompatibleStackBeforeFreshSlot(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("StackOwner", 0x010301d2, 0x020401d2, 1400, 2400, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 3060, Vnum: 27010, Count: 3, Slot: 0},
		{ID: 3061, Vnum: 27010, Count: 4, Slot: 6},
	}
	collector := peerVisibilityCharacter("StackCollector", 0x010301d3, 0x020401d3, 1450, 2450, 0, 101, 201)
	ownerLogin := "stack-owner"
	collectorLogin := "stack-collector"
	issuePeerTicket(t, ticketStore, ownerLogin, 0xd2d20001, owner)
	issuePeerTicket(t, ticketStore, collectorLogin, 0xd2d20002, collector)
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 27010, Name: "Stack Potion", Stackable: true, MaxCount: 200}})
	for _, account := range []accountstore.Account{
		{Login: ownerLogin, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})},
		{Login: collectorLogin, Empire: collector.Empire, Characters: cloneCharacters([]loginticket.Character{collector})},
	} {
		if err := accounts.Save(account); err != nil {
			t.Fatalf("seed %s account: %v", account.Login, err)
		}
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected stack pickup runtime error: %v", err)
	}
	currentTime := time.Unix(1700002560, 0)
	runtime.now = func() time.Time { return currentTime }
	runtime.sharedWorld.now = func() time.Time { return currentTime }
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), ownerLogin, 0xd2d20001)
	collectorFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), collectorLogin, 0xd2d20002)
	flushServerFrames(t, ownerFlow)
	ground := dropAndDecodeGroundAdd(t, ownerFlow, itemproto.InventoryPosition(6))
	flushServerFrames(t, collectorFlow)

	if pickupOut := pickupGroundItem(t, collectorFlow, ground.VID); len(pickupOut) != 0 {
		t.Fatalf("expected exclusive ownership to reject non-owner stack pickup before release, got %d", len(pickupOut))
	}
	currentTime = currentTime.Add(bootstrapGroundItemOwnershipDuration)
	_ = flushServerFrames(t, collectorFlow)
	_ = flushServerFrames(t, ownerFlow)

	collectorOut := pickupGroundItem(t, collectorFlow, ground.VID)
	if len(collectorOut) != 3 {
		t.Fatalf("expected public collector pickup to emit GROUND_DEL, ITEM_SET/UPDATE, and ordinary ITEM_GET, got %d frames", len(collectorOut))
	}
	collectorAccount, err := accounts.Load(collectorLogin)
	if err != nil {
		t.Fatalf("load stack collector account: %v", err)
	}
	if len(collectorAccount.Characters[0].Inventory) != 1 || collectorAccount.Characters[0].Inventory[0].Count != 4 {
		t.Fatalf("expected public pickup to place dropped stack into collector inventory, got %#v", collectorAccount.Characters[0].Inventory)
	}
}

func TestGameRuntimePartyItemPickupFallsBackToCollectorWhenOwnerInventoryIsFull(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("FallbackOwner", 0x010301d4, 0x020401d4, 1400, 2400, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 3070, Vnum: 27010, Count: 1, Slot: 5}}
	collector := peerVisibilityCharacter("FallbackCollector", 0x010301d5, 0x020401d5, 1450, 2450, 0, 101, 201)
	ownerLogin := "fallback-owner"
	collectorLogin := "fallback-collector"
	issuePeerTicket(t, ticketStore, ownerLogin, 0xd4d40001, owner)
	issuePeerTicket(t, ticketStore, collectorLogin, 0xd4d40002, collector)
	for _, account := range []accountstore.Account{
		{Login: ownerLogin, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})},
		{Login: collectorLogin, Empire: collector.Empire, Characters: cloneCharacters([]loginticket.Character{collector})},
	} {
		if err := accounts.Save(account); err != nil {
			t.Fatalf("seed %s account: %v", account.Login, err)
		}
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected fallback pickup runtime error: %v", err)
	}
	currentTime := time.Unix(1700002570, 0)
	runtime.now = func() time.Time { return currentTime }
	runtime.sharedWorld.now = func() time.Time { return currentTime }
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), ownerLogin, 0xd4d40001)
	collectorFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), collectorLogin, 0xd4d40002)
	flushServerFrames(t, ownerFlow)
	ground := dropAndDecodeGroundAdd(t, ownerFlow, itemproto.InventoryPosition(5))
	flushServerFrames(t, collectorFlow)

	if pickupOut := pickupGroundItem(t, collectorFlow, ground.VID); len(pickupOut) != 0 {
		t.Fatalf("expected exclusive ownership to reject non-owner pickup before release, got %d", len(pickupOut))
	}
	currentTime = currentTime.Add(bootstrapGroundItemOwnershipDuration)
	_ = flushServerFrames(t, collectorFlow)
	_ = flushServerFrames(t, ownerFlow)

	collectorOut := pickupGroundItem(t, collectorFlow, ground.VID)
	if len(collectorOut) != 3 {
		t.Fatalf("expected public pickup to emit GROUND_DEL, ITEM_SET, and normal ITEM_GET, got %d", len(collectorOut))
	}
	collectorGet, err := itemproto.DecodeGet(decodeSingleFrame(t, collectorOut[2]))
	if err != nil {
		t.Fatalf("decode public fallback get: %v", err)
	}
	if collectorGet.Arg != 0 || collectorGet.FromName != "" {
		t.Fatalf("unexpected public fallback get: %+v", collectorGet)
	}
}

func TestGameRuntimePartyItemPickupNoFreeOwnerSlotEmitsInventoryFullInfoWithoutRemovingGroundHandle(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("FullOwner", 0x010301d6, 0x020401d6, 1400, 2400, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 3080, Vnum: 27010, Count: 1, Slot: 5}}
	collector := peerVisibilityCharacter("FullCollector", 0x010301d7, 0x020401d7, 1450, 2450, 0, 101, 201)
	collector.Inventory = fullBootstrapInventoryExcept(27011, 1, 8000)
	ownerLogin := "full-owner"
	collectorLogin := "full-collector"
	issuePeerTicket(t, ticketStore, ownerLogin, 0xd6d60001, owner)
	issuePeerTicket(t, ticketStore, collectorLogin, 0xd6d60002, collector)
	for _, account := range []accountstore.Account{
		{Login: ownerLogin, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})},
		{Login: collectorLogin, Empire: collector.Empire, Characters: cloneCharacters([]loginticket.Character{collector})},
	} {
		if err := accounts.Save(account); err != nil {
			t.Fatalf("seed %s account: %v", account.Login, err)
		}
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected full-inventory public pickup runtime error: %v", err)
	}
	currentTime := time.Unix(1700002580, 0)
	runtime.now = func() time.Time { return currentTime }
	runtime.sharedWorld.now = func() time.Time { return currentTime }
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), ownerLogin, 0xd6d60001)
	collectorFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), collectorLogin, 0xd6d60002)
	flushServerFrames(t, ownerFlow)
	ground := dropAndDecodeGroundAdd(t, ownerFlow, itemproto.InventoryPosition(5))
	flushServerFrames(t, collectorFlow)

	currentTime = currentTime.Add(bootstrapGroundItemOwnershipDuration)
	_ = flushServerFrames(t, collectorFlow)
	_ = flushServerFrames(t, ownerFlow)

	pickupOut := pickupGroundItem(t, collectorFlow, ground.VID)
	if len(pickupOut) != 1 {
		t.Fatalf("expected full-inventory public pickup to emit one info chat frame, got %d", len(pickupOut))
	}
	if !runtime.sharedWorld.GroundItemExists(ground.VID) {
		t.Fatalf("expected rejected full-inventory public pickup to leave ground handle pending")
	}
}

func TestGameRuntimeItemPickupNoFreeSlotEmitsInventoryFullInfoWithoutRemovingGroundHandle(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PickupFullOwner", 0x01030194, 0x02040194, 1500, 2500, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1021, Vnum: 27021, Count: 1, Slot: 6}}
	collector := peerVisibilityCharacter("PickupFullCollector", 0x01030195, 0x02040195, owner.X, owner.Y, 0, 101, 201)
	for slot := inventory.SlotIndex(0); slot < inventory.CarriedInventorySlotCount; slot++ {
		collector.Inventory = append(collector.Inventory, inventory.ItemInstance{ID: uint64(4096 + slot), Vnum: 28000 + uint32(slot), Count: 1, Slot: slot})
	}
	ownerLogin := "pickup-full-owner"
	collectorLogin := "pickup-full-collector"
	issuePeerTicket(t, ticketStore, ownerLogin, 0x94949494, owner)
	issuePeerTicket(t, ticketStore, collectorLogin, 0x95959595, collector)
	if err := accounts.Save(accountstore.Account{Login: ownerLogin, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed pickup-full owner account: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: collectorLogin, Empire: collector.Empire, Characters: cloneCharacters([]loginticket.Character{collector})}); err != nil {
		t.Fatalf("seed pickup-full collector account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected pickup-full item runtime error: %v", err)
	}
	currentTime := time.Unix(1700003400, 0)
	runtime.now = func() time.Time { return currentTime }
	runtime.sharedWorld.now = func() time.Time { return currentTime }
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), ownerLogin, 0x94949494)
	flushServerFrames(t, ownerFlow)
	ground := dropAndDecodeGroundAdd(t, ownerFlow, itemproto.InventoryPosition(6))
	collectorFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), collectorLogin, 0x95959595)
	flushServerFrames(t, collectorFlow)

	if out := pickupGroundItem(t, collectorFlow, ground.VID); len(out) != 0 {
		t.Fatalf("expected exclusive ownership to reject full-inventory non-owner pickup before release, got %d", len(out))
	}

	currentTime = currentTime.Add(bootstrapGroundItemOwnershipDuration)
	_ = flushServerFrames(t, collectorFlow)
	_ = flushServerFrames(t, ownerFlow)

	out := pickupGroundItem(t, collectorFlow, ground.VID)
	if len(out) != 1 {
		t.Fatalf("expected full-inventory public pickup to emit inventory-full info without committing inventory, got %d", len(out))
	}
	if !runtime.sharedWorld.GroundItemExists(ground.VID) {
		t.Fatal("expected full-inventory public pickup to leave ground handle pending")
	}

	collectorAccount, err := accounts.Load(collectorLogin)
	if err != nil {
		t.Fatalf("load pickup-full collector account: %v", err)
	}
	if !reflect.DeepEqual(collectorAccount.Characters[0].Inventory, collector.Inventory) {
		t.Fatalf("expected full-inventory collector inventory to stay unchanged, got %#v want %#v", collectorAccount.Characters[0].Inventory, collector.Inventory)
	}
}

func TestGameRuntimePartyItemPickupUpdatesLiveOwnerRuntimeForLaterItemActions(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("LiveOwner", 0x010301d8, 0x020401d8, 1400, 2400, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 3090, Vnum: 27010, Count: 1, Slot: 5}}
	collector := peerVisibilityCharacter("LiveCollector", 0x010301d9, 0x020401d9, 1450, 2450, 0, 101, 201)
	ownerLogin := "live-owner"
	collectorLogin := "live-collector"
	issuePeerTicket(t, ticketStore, ownerLogin, 0xd8d80001, owner)
	issuePeerTicket(t, ticketStore, collectorLogin, 0xd8d80002, collector)
	for _, account := range []accountstore.Account{
		{Login: ownerLogin, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})},
		{Login: collectorLogin, Empire: collector.Empire, Characters: cloneCharacters([]loginticket.Character{collector})},
	} {
		if err := accounts.Save(account); err != nil {
			t.Fatalf("seed %s account: %v", account.Login, err)
		}
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected live public pickup runtime error: %v", err)
	}
	currentTime := time.Unix(1700002590, 0)
	runtime.now = func() time.Time { return currentTime }
	runtime.sharedWorld.now = func() time.Time { return currentTime }
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), ownerLogin, 0xd8d80001)
	collectorFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), collectorLogin, 0xd8d80002)
	flushServerFrames(t, ownerFlow)
	ground := dropAndDecodeGroundAdd(t, ownerFlow, itemproto.InventoryPosition(5))
	flushServerFrames(t, collectorFlow)

	currentTime = currentTime.Add(bootstrapGroundItemOwnershipDuration)
	_ = flushServerFrames(t, collectorFlow)
	_ = flushServerFrames(t, ownerFlow)

	collectorOut := pickupGroundItem(t, collectorFlow, ground.VID)
	if len(collectorOut) != 3 {
		t.Fatalf("expected public collector pickup to emit GROUND_DEL, ITEM_SET, and ordinary ITEM_GET, got %d frames", len(collectorOut))
	}
	collectorAccount, err := accounts.Load(collectorLogin)
	if err != nil {
		t.Fatalf("load live collector account: %v", err)
	}
	if len(collectorAccount.Characters[0].Inventory) != 1 {
		t.Fatalf("expected public pickup to update collector inventory, got %#v", collectorAccount.Characters[0].Inventory)
	}
}

func TestGameRuntimeItemDropOwnerCloseRemovesPendingGroundHandleForVisiblePeers(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("GroundCloseOwner", 0x01030192, 0x02040192, 1400, 2400, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1020, Vnum: 27020, Count: 1, Slot: 6}}
	watcher := peerVisibilityCharacter("GroundCloseWatcher", 0x01030193, 0x02040193, 1450, 2450, 0, 101, 201)
	issuePeerTicket(t, ticketStore, "ground-close-owner", 0x92929292, owner)
	issuePeerTicket(t, ticketStore, "ground-close-watcher", 0x93939393, watcher)
	if err := accounts.Save(accountstore.Account{Login: "ground-close-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed ground-close owner account: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: "ground-close-watcher", Empire: watcher.Empire, Characters: cloneCharacters([]loginticket.Character{watcher})}); err != nil {
		t.Fatalf("seed ground-close watcher account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected ground-close item runtime error: %v", err)
	}
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "ground-close-owner", 0x92929292)
	watcherFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "ground-close-watcher", 0x93939393)
	flushServerFrames(t, ownerFlow)
	ground := dropAndDecodeGroundAdd(t, ownerFlow, itemproto.InventoryPosition(6))
	watcherQueued := flushServerFrames(t, watcherFlow)
	if len(watcherQueued) != 2 {
		t.Fatalf("expected watcher to receive dropped ground add and ownership before owner close, got %d frames", len(watcherQueued))
	}

	closeSessionFlow(t, ownerFlow)
	ownerCloseQueued := flushServerFrames(t, watcherFlow)
	if len(ownerCloseQueued) != 2 {
		t.Fatalf("expected owner close to queue owner character delete and ground item delete, got %d frames", len(ownerCloseQueued))
	}
	ownerDelete, err := worldproto.DecodeCharacterDeleteNotice(decodeSingleFrame(t, ownerCloseQueued[0]))
	if err != nil {
		t.Fatalf("decode owner character delete after ground owner close: %v", err)
	}
	if ownerDelete.VID != owner.VID {
		t.Fatalf("expected owner close character delete for vid %d, got %+v", owner.VID, ownerDelete)
	}
	groundDelete, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, ownerCloseQueued[1]))
	if err != nil {
		t.Fatalf("decode ground delete after owner close: %v", err)
	}
	if groundDelete.VID != ground.VID {
		t.Fatalf("expected owner close to remove pending ground vid %d, got %+v", ground.VID, groundDelete)
	}

	pickupOut := pickupGroundItem(t, watcherFlow, ground.VID)
	if len(pickupOut) != 0 {
		t.Fatalf("expected closed owner's temporary ground handle to reject pickup, got %d frames", len(pickupOut))
	}
	closeSessionFlow(t, watcherFlow)
}

func TestGameRuntimeGoldPickupRejectsOverflowBeforeRemovingGroundHandle(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("GoldOverflowOwner", 0x010301aa, 0x020401aa, 1400, 2400, 0, 101, 201)
	owner.Gold = uint64(1<<31 - 1)
	owner.Inventory = []inventory.ItemInstance{{ID: 1135, Vnum: 27032, Count: 1, Slot: 5}}
	issuePeerTicket(t, ticketStore, "gold-overflow-owner", 0xaaaaaaaa, owner)
	if err := accounts.Save(accountstore.Account{Login: "gold-overflow-owner", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed gold overflow owner account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected gold-overflow runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "gold-overflow-owner", 0xaaaaaaaa)

	dropOut, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5), Elk: 1})))
	if err != nil {
		t.Fatalf("drop overflow test gold: %v", err)
	}
	if len(dropOut) != 3 {
		t.Fatalf("expected gold drop to emit point/add/ownership frames, got %d", len(dropOut))
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, dropOut[1]))
	if err != nil {
		t.Fatalf("decode overflow gold ground add: %v", err)
	}

	reload, err := accounts.Load("gold-overflow-owner")
	if err != nil {
		t.Fatalf("load overflow account after drop: %v", err)
	}
	reload.Characters[0].Gold = uint64(1<<31 - 1)
	if err := accounts.Save(reload); err != nil {
		t.Fatalf("simulate external gold restoration before pickup: %v", err)
	}
	if !runtime.applyLiveCharacterPersistedSnapshot(owner.Name, reload.Characters[0]) {
		t.Fatal("expected live gold snapshot restoration before pickup")
	}

	pickupOut := pickupGroundItem(t, flow, ground.VID)
	if len(pickupOut) != 0 {
		t.Fatalf("expected overflowing gold pickup to fail closed without frames, got %d", len(pickupOut))
	}
	account, err := accounts.Load("gold-overflow-owner")
	if err != nil {
		t.Fatalf("reload overflow account after rejected pickup: %v", err)
	}
	if account.Characters[0].Gold != uint64(1<<31-1) {
		t.Fatalf("expected overflowing gold pickup to leave gold unchanged, got %d", account.Characters[0].Gold)
	}

	account.Characters[0].Gold = uint64(1<<31 - 2)
	if err := accounts.Save(account); err != nil {
		t.Fatalf("restore retryable account state: %v", err)
	}
	if !runtime.applyLiveCharacterPersistedSnapshot(owner.Name, account.Characters[0]) {
		t.Fatal("expected live gold snapshot restoration before retry")
	}
	retryOut := pickupGroundItem(t, flow, ground.VID)
	if len(retryOut) != 3 {
		t.Fatalf("expected overflow-rejected gold handle to remain retryable for self pickup, got %d frames", len(retryOut))
	}
	if _, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, retryOut[0])); err != nil {
		t.Fatalf("decode retry ground del: %v", err)
	}
	retryPoint, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, retryOut[1]))
	if err != nil {
		t.Fatalf("decode retry gold point change: %v", err)
	}
	if retryPoint != (worldproto.PlayerPointChangePacket{VID: owner.VID, Type: bootstrapGoldPointType, Amount: 1, Value: 1<<31 - 1}) {
		t.Fatalf("unexpected retry gold point change: %+v", retryPoint)
	}
	if _, err := itemproto.DecodeGet(decodeSingleFrame(t, retryOut[2])); err != nil {
		t.Fatalf("decode retry gold get: %v", err)
	}
}

func TestGameRuntimeGoldPickupOwnedByPartyMemberDeliversCurrencyToOwner(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PartyGoldOwner", 0x0103019c, 0x0204019c, 1400, 2400, 0, 101, 201)
	owner.Gold = 7000
	owner.Inventory = []inventory.ItemInstance{{ID: 1110, Vnum: 27032, Count: 1, Slot: 5}}
	collector := peerVisibilityCharacter("PartyGoldCollector", 0x0103019d, 0x0204019d, 1450, 2450, 0, 101, 201)
	collector.Gold = 300
	ownerLogin := "party-gold-owner-login"
	collectorLogin := "party-gold-collector-login"
	issuePeerTicket(t, ticketStore, ownerLogin, 0x9c9c9c9c, owner)
	issuePeerTicket(t, ticketStore, collectorLogin, 0x9d9d9d9d, collector)
	if err := accounts.Save(accountstore.Account{Login: ownerLogin, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed party gold owner account: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: collectorLogin, Empire: collector.Empire, Characters: cloneCharacters([]loginticket.Character{collector})}); err != nil {
		t.Fatalf("seed party gold collector account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected party gold-pickup runtime error: %v", err)
	}
	currentTime := time.Unix(1700002400, 0)
	runtime.now = func() time.Time { return currentTime }
	runtime.sharedWorld.now = func() time.Time { return currentTime }
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), ownerLogin, 0x9c9c9c9c)
	collectorFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), collectorLogin, 0x9d9d9d9d)
	flushServerFrames(t, ownerFlow)

	dropOut, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5), Elk: 1200})))
	if err != nil {
		t.Fatalf("drop party gold: %v", err)
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, dropOut[1]))
	if err != nil {
		t.Fatalf("decode party gold ground add: %v", err)
	}
	flushServerFrames(t, collectorFlow)

	if pickupOut := pickupGroundItem(t, collectorFlow, ground.VID); len(pickupOut) != 0 {
		t.Fatalf("expected exclusive ownership to reject non-owner gold pickup with no frames, got %d", len(pickupOut))
	}

	currentTime = currentTime.Add(bootstrapGroundItemOwnershipDuration)
	_ = flushServerFrames(t, collectorFlow)
	_ = flushServerFrames(t, ownerFlow)

	collectorOut := pickupGroundItem(t, collectorFlow, ground.VID)
	if len(collectorOut) != 3 {
		t.Fatalf("expected public gold collector pickup to emit GROUND_DEL, POINT_CHANGE, and ordinary ITEM_GET, got %d frames", len(collectorOut))
	}
	collectorGet, err := itemproto.DecodeGet(decodeSingleFrame(t, collectorOut[2]))
	if err != nil {
		t.Fatalf("decode public gold collector get notice: %v", err)
	}
	if collectorGet != (itemproto.GetPacket{Vnum: 1, Count: 1, Arg: 0, FromName: ""}) {
		t.Fatalf("unexpected public gold collector get notice: %+v", collectorGet)
	}
	collectorAccount, err := accounts.Load(collectorLogin)
	if err != nil {
		t.Fatalf("load party gold collector account: %v", err)
	}
	if collectorAccount.Characters[0].Gold != 1500 {
		t.Fatalf("expected public gold pickup to credit collector, got %d", collectorAccount.Characters[0].Gold)
	}
}

func TestGameRuntimeGoldPickupOwnedByPartyMemberFailsClosedWhenOwnerPersistenceFails(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PartyGoldFailOwner", 0x0103019e, 0x0204019e, 1400, 2400, 0, 101, 201)
	owner.Gold = 7000
	owner.Inventory = []inventory.ItemInstance{{ID: 1120, Vnum: 27032, Count: 1, Slot: 5}}
	collector := peerVisibilityCharacter("PartyGoldFailCollector", 0x0103019f, 0x0204019f, 1450, 2450, 0, 101, 201)
	collector.Gold = 300
	ownerLogin := "pgfail-owner"
	collectorLogin := "pgfail-coll"
	issuePeerTicket(t, ticketStore, ownerLogin, 0x9e9e9e9e, owner)
	issuePeerTicket(t, ticketStore, collectorLogin, 0x9f9f9f9f, collector)
	accounts := accountstore.NewFileStore(t.TempDir())
	for _, account := range []accountstore.Account{
		{Login: ownerLogin, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})},
		{Login: collectorLogin, Empire: collector.Empire, Characters: cloneCharacters([]loginticket.Character{collector})},
	} {
		if err := accounts.Save(account); err != nil {
			t.Fatalf("seed %s account: %v", account.Login, err)
		}
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected party gold-pickup runtime error: %v", err)
	}
	currentTime := time.Unix(1700002600, 0)
	runtime.now = func() time.Time { return currentTime }
	runtime.sharedWorld.now = func() time.Time { return currentTime }
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), ownerLogin, 0x9e9e9e9e)
	collectorFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), collectorLogin, 0x9f9f9f9f)
	flushServerFrames(t, ownerFlow)

	dropOut, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5), Elk: 1200})))
	if err != nil {
		t.Fatalf("drop party gold before exclusive reject: %v", err)
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, dropOut[1]))
	if err != nil {
		t.Fatalf("decode party gold ground add before exclusive reject: %v", err)
	}
	flushServerFrames(t, collectorFlow)

	if collectorOut := pickupGroundItem(t, collectorFlow, ground.VID); len(collectorOut) != 0 {
		t.Fatalf("expected exclusive ownership to reject non-owner gold pickup, got %d", len(collectorOut))
	}
	ownerOut := pickupGroundItem(t, ownerFlow, ground.VID)
	if len(ownerOut) != 3 {
		t.Fatalf("expected exclusive owner self pickup to remain available, got %d frames", len(ownerOut))
	}
}

func TestGameRuntimeItemPickupOwnedByPartyMemberFailsClosedWhenOwnerPersistenceFails(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PartyItemFailOwner", 0x010301a4, 0x020401a4, 1400, 2400, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1130, Vnum: 27032, Count: 1, Slot: 5}}
	collector := peerVisibilityCharacter("PartyItemFailCollector", 0x010301a5, 0x020401a5, 1450, 2450, 0, 101, 201)
	ownerLogin := "pifail-owner"
	collectorLogin := "pifail-coll"
	issuePeerTicket(t, ticketStore, ownerLogin, 0xa4a4a4a4, owner)
	issuePeerTicket(t, ticketStore, collectorLogin, 0xa5a5a5a5, collector)
	for _, account := range []accountstore.Account{
		{Login: ownerLogin, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})},
		{Login: collectorLogin, Empire: collector.Empire, Characters: cloneCharacters([]loginticket.Character{collector})},
	} {
		if err := accounts.Save(account); err != nil {
			t.Fatalf("seed %s account: %v", account.Login, err)
		}
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected party item-pickup runtime error: %v", err)
	}
	currentTime := time.Unix(1700002610, 0)
	runtime.now = func() time.Time { return currentTime }
	runtime.sharedWorld.now = func() time.Time { return currentTime }
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), ownerLogin, 0xa4a4a4a4)
	collectorFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), collectorLogin, 0xa5a5a5a5)
	flushServerFrames(t, ownerFlow)
	ground := dropAndDecodeGroundAdd(t, ownerFlow, itemproto.InventoryPosition(5))
	flushServerFrames(t, collectorFlow)

	if collectorOut := pickupGroundItem(t, collectorFlow, ground.VID); len(collectorOut) != 0 {
		t.Fatalf("expected exclusive ownership to reject non-owner item pickup, got %d", len(collectorOut))
	}
	ownerOut := pickupGroundItem(t, ownerFlow, ground.VID)
	if len(ownerOut) != 3 {
		t.Fatalf("expected exclusive owner self pickup to remain available, got %d frames", len(ownerOut))
	}
}

func TestGameRuntimeItemPickupOwnedByPartyMemberDeliversToOwner(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PartyPickupOwner", 0x01030180, 0x02040180, 1400, 2400, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1010, Vnum: 27010, Count: 2, Slot: 6}}
	collector := peerVisibilityCharacter("PartyPickupCollector", 0x01030181, 0x02040181, 1450, 2450, 0, 101, 201)
	collector.Inventory = []inventory.ItemInstance{{ID: 2010, Vnum: 27011, Count: 1, Slot: 6}}
	ownerLogin := "party-pickup-owner-login"
	issuePeerTicket(t, ticketStore, ownerLogin, 0x80808080, owner)
	issuePeerTicket(t, ticketStore, "party-pickup-collector", 0x81818181, collector)
	if err := accounts.Save(accountstore.Account{Login: ownerLogin, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed party pickup owner account: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: "party-pickup-collector", Empire: collector.Empire, Characters: cloneCharacters([]loginticket.Character{collector})}); err != nil {
		t.Fatalf("seed party pickup collector account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected party item-pickup runtime error: %v", err)
	}
	currentTime := time.Unix(1700002300, 0)
	runtime.now = func() time.Time { return currentTime }
	runtime.sharedWorld.now = func() time.Time { return currentTime }
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), ownerLogin, 0x80808080)
	collectorFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "party-pickup-collector", 0x81818181)
	flushServerFrames(t, ownerFlow)
	ground := dropAndDecodeGroundAdd(t, ownerFlow, itemproto.InventoryPosition(6))
	flushServerFrames(t, collectorFlow)

	if pickupOut := pickupGroundItem(t, collectorFlow, ground.VID); len(pickupOut) != 0 {
		t.Fatalf("expected exclusive ownership to reject non-owner party-approximation pickup with no frames, got %d", len(pickupOut))
	}

	currentTime = currentTime.Add(bootstrapGroundItemOwnershipDuration)
	_ = flushServerFrames(t, collectorFlow)
	_ = flushServerFrames(t, ownerFlow)

	collectorOut := pickupGroundItem(t, collectorFlow, ground.VID)
	if len(collectorOut) != 3 {
		t.Fatalf("expected public collector pickup to emit GROUND_DEL, ITEM_SET, and ordinary ITEM_GET, got %d frames", len(collectorOut))
	}
	collectorGet, err := itemproto.DecodeGet(decodeSingleFrame(t, collectorOut[2]))
	if err != nil {
		t.Fatalf("decode public collector get notice: %v", err)
	}
	if collectorGet != (itemproto.GetPacket{Vnum: 27010, Count: 2, Arg: 0, FromName: ""}) {
		t.Fatalf("unexpected public collector get notice: %+v", collectorGet)
	}
	collectorAccount, err := accounts.Load("party-pickup-collector")
	if err != nil {
		t.Fatalf("load party pickup collector account: %v", err)
	}
	if len(collectorAccount.Characters[0].Inventory) != 2 {
		t.Fatalf("expected public pickup to add item to collector inventory, got %#v", collectorAccount.Characters[0].Inventory)
	}
	ownerAccount, err := accounts.Load(ownerLogin)
	if err != nil {
		t.Fatalf("load party pickup owner account: %v", err)
	}
	if len(ownerAccount.Characters[0].Inventory) != 0 {
		t.Fatalf("expected public pickup to leave owner inventory empty after drop, got %#v", ownerAccount.Characters[0].Inventory)
	}
}

type failingSaveAccountStore struct {
	accounts       map[string]accountstore.Account
	failedGoldSave bool
	failedItemSave bool
}

func (s *failingSaveAccountStore) Load(login string) (accountstore.Account, error) {
	account, ok := s.accounts[login]
	if !ok {
		return accountstore.Account{}, accountstore.ErrAccountNotFound
	}
	return accountstore.Account{Login: account.Login, Empire: account.Empire, Characters: cloneCharacters(account.Characters)}, nil
}

func (s *failingSaveAccountStore) Save(account accountstore.Account) error {
	if account.Login == "pgfail-owner" && len(account.Characters) > 0 && account.Characters[0].Gold > 5800 && !s.failedGoldSave {
		s.failedGoldSave = true
		return errors.New("account save failed")
	}
	if account.Login == "pifail-owner" && len(account.Characters) > 0 && len(account.Characters[0].Inventory) > 0 && !s.failedItemSave {
		s.failedItemSave = true
		return errors.New("account save failed")
	}
	s.accounts[account.Login] = accountstore.Account{Login: account.Login, Empire: account.Empire, Characters: cloneCharacters(account.Characters)}
	return nil
}

func fullBootstrapInventoryExcept(vnum uint32, count uint16, startID uint64) []inventory.ItemInstance {
	items := make([]inventory.ItemInstance, 0, inventory.CarriedInventorySlotCount)
	for slot := inventory.SlotIndex(0); slot < inventory.CarriedInventorySlotCount; slot++ {
		items = append(items, inventory.ItemInstance{ID: startID + uint64(slot) + 1, Vnum: vnum, Count: count, Slot: slot})
	}
	return items
}

func TestGameRuntimeItemPickupRejectsNonOwnerDuringExclusiveOwnershipWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("ExclusiveOwner", 0x01030210, 0x02040210, 1400, 2400, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 4010, Vnum: 27010, Count: 2, Slot: 6}}
	collector := peerVisibilityCharacter("ExclusiveCollector", 0x01030211, 0x02040211, 1450, 2450, 0, 101, 201)
	ownerLogin := "exclusive-owner-login"
	collectorLogin := "exclusive-collector-login"
	issuePeerTicket(t, ticketStore, ownerLogin, 0xa0a0a010, owner)
	issuePeerTicket(t, ticketStore, collectorLogin, 0xa0a0a011, collector)
	if err := accounts.Save(accountstore.Account{Login: ownerLogin, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed exclusive owner account: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: collectorLogin, Empire: collector.Empire, Characters: cloneCharacters([]loginticket.Character{collector})}); err != nil {
		t.Fatalf("seed exclusive collector account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected exclusive ownership runtime error: %v", err)
	}
	currentTime := time.Unix(1700002000, 0)
	runtime.now = func() time.Time { return currentTime }
	runtime.sharedWorld.now = func() time.Time { return currentTime }
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), ownerLogin, 0xa0a0a010)
	collectorFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), collectorLogin, 0xa0a0a011)
	flushServerFrames(t, ownerFlow)
	ground := dropAndDecodeGroundAdd(t, ownerFlow, itemproto.InventoryPosition(6))
	flushServerFrames(t, collectorFlow)

	if pickupOut := pickupGroundItem(t, collectorFlow, ground.VID); len(pickupOut) != 0 {
		t.Fatalf("expected exclusive non-owner pickup to fail closed with no frames, got %d", len(pickupOut))
	}
	if queued := flushServerFrames(t, ownerFlow); len(queued) != 0 {
		t.Fatalf("expected exclusive non-owner pickup to avoid owner frames, got %d", len(queued))
	}
	ownerAccount, err := accounts.Load(ownerLogin)
	if err != nil {
		t.Fatalf("load exclusive owner account: %v", err)
	}
	if len(ownerAccount.Characters[0].Inventory) != 0 {
		t.Fatalf("expected exclusive non-owner pickup to leave owner inventory empty after drop, got %#v", ownerAccount.Characters[0].Inventory)
	}
	collectorAccount, err := accounts.Load(collectorLogin)
	if err != nil {
		t.Fatalf("load exclusive collector account: %v", err)
	}
	if len(collectorAccount.Characters[0].Inventory) != 0 {
		t.Fatalf("expected exclusive non-owner pickup to leave collector inventory empty, got %#v", collectorAccount.Characters[0].Inventory)
	}
	if !runtime.sharedWorld.GroundItemExists(ground.VID) {
		t.Fatalf("expected exclusive rejected pickup to leave ground handle %08x pending", ground.VID)
	}
}

func TestGameRuntimeItemPickupAllowsPublicCollectorAfterOwnershipRelease(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PublicReleaseOwner", 0x01030212, 0x02040212, 1400, 2400, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 4011, Vnum: 27010, Count: 2, Slot: 6}}
	collector := peerVisibilityCharacter("PublicReleaseCollector", 0x01030213, 0x02040213, 1450, 2450, 0, 101, 201)
	ownerLogin := "public-release-owner-login"
	collectorLogin := "public-release-collector-login"
	issuePeerTicket(t, ticketStore, ownerLogin, 0xa0a0a012, owner)
	issuePeerTicket(t, ticketStore, collectorLogin, 0xa0a0a013, collector)
	if err := accounts.Save(accountstore.Account{Login: ownerLogin, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed public-release owner account: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: collectorLogin, Empire: collector.Empire, Characters: cloneCharacters([]loginticket.Character{collector})}); err != nil {
		t.Fatalf("seed public-release collector account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected public-release runtime error: %v", err)
	}
	currentTime := time.Unix(1700002100, 0)
	runtime.now = func() time.Time { return currentTime }
	runtime.sharedWorld.now = func() time.Time { return currentTime }
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), ownerLogin, 0xa0a0a012)
	collectorFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), collectorLogin, 0xa0a0a013)
	flushServerFrames(t, ownerFlow)
	ground := dropAndDecodeGroundAdd(t, ownerFlow, itemproto.InventoryPosition(6))
	flushServerFrames(t, collectorFlow)

	currentTime = currentTime.Add(bootstrapGroundItemOwnershipDuration)
	releaseQueued := flushServerFrames(t, collectorFlow)
	if len(releaseQueued) != 1 {
		t.Fatalf("expected one blank ownership release frame for collector, got %d", len(releaseQueued))
	}
	releasedOwnership, err := itemproto.DecodeOwnership(decodeSingleFrame(t, releaseQueued[0]))
	if err != nil {
		t.Fatalf("decode public ownership release: %v", err)
	}
	if releasedOwnership != (itemproto.OwnershipPacket{VID: ground.VID, OwnerName: ""}) {
		t.Fatalf("unexpected public ownership release: %+v", releasedOwnership)
	}
	ownerReleaseQueued := flushServerFrames(t, ownerFlow)
	if len(ownerReleaseQueued) != 1 {
		t.Fatalf("expected one blank ownership release frame for owner, got %d", len(ownerReleaseQueued))
	}

	collectorOut := pickupGroundItem(t, collectorFlow, ground.VID)
	if len(collectorOut) != 3 {
		t.Fatalf("expected public collector pickup to emit GROUND_DEL, ITEM_SET, and ordinary ITEM_GET, got %d frames", len(collectorOut))
	}
	collectorDel, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, collectorOut[0]))
	if err != nil {
		t.Fatalf("decode public collector ground del: %v", err)
	}
	if collectorDel.VID != ground.VID {
		t.Fatalf("unexpected public collector ground del: got %+v want vid %d", collectorDel, ground.VID)
	}
	collectorSet, err := itemproto.DecodeSet(decodeSingleFrame(t, collectorOut[1]))
	if err != nil {
		t.Fatalf("decode public collector set: %v", err)
	}
	if collectorSet.Position != itemproto.InventoryPosition(6) || collectorSet.Vnum != 27010 || collectorSet.Count != 2 {
		t.Fatalf("unexpected public collector set: %+v", collectorSet)
	}
	collectorGet, err := itemproto.DecodeGet(decodeSingleFrame(t, collectorOut[2]))
	if err != nil {
		t.Fatalf("decode public collector get notice: %v", err)
	}
	if collectorGet != (itemproto.GetPacket{Vnum: 27010, Count: 2, Arg: 0, FromName: ""}) {
		t.Fatalf("unexpected public collector get notice: %+v", collectorGet)
	}
	ownerQueued := flushServerFrames(t, ownerFlow)
	if len(ownerQueued) != 1 {
		t.Fatalf("expected owner to receive only peer ground delete after public pickup, got %d frames", len(ownerQueued))
	}
	ownerDel, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, ownerQueued[0]))
	if err != nil {
		t.Fatalf("decode public owner peer ground del: %v", err)
	}
	if ownerDel.VID != ground.VID {
		t.Fatalf("unexpected public owner peer ground del: %+v", ownerDel)
	}
	collectorAccount, err := accounts.Load(collectorLogin)
	if err != nil {
		t.Fatalf("load public-release collector account: %v", err)
	}
	if len(collectorAccount.Characters[0].Inventory) != 1 || collectorAccount.Characters[0].Inventory[0].Vnum != 27010 || collectorAccount.Characters[0].Inventory[0].Count != 2 {
		t.Fatalf("expected public pickup to place item into collector inventory, got %#v", collectorAccount.Characters[0].Inventory)
	}
	ownerAccount, err := accounts.Load(ownerLogin)
	if err != nil {
		t.Fatalf("load public-release owner account: %v", err)
	}
	if len(ownerAccount.Characters[0].Inventory) != 0 {
		t.Fatalf("expected public pickup to leave owner inventory empty after drop, got %#v", ownerAccount.Characters[0].Inventory)
	}
}

func TestGameRuntimeGroundItemDespawnsAfterBootstrapDestroyDeadline(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("DespawnOwner", 0x01030220, 0x02040220, 1400, 2400, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 4020, Vnum: 27010, Count: 2, Slot: 6}}
	watcher := peerVisibilityCharacter("DespawnWatcher", 0x01030221, 0x02040221, 1450, 2450, 0, 101, 201)
	ownerLogin := "despawn-owner-login"
	watcherLogin := "despawn-watcher-login"
	issuePeerTicket(t, ticketStore, ownerLogin, 0xa0a0a020, owner)
	issuePeerTicket(t, ticketStore, watcherLogin, 0xa0a0a021, watcher)
	if err := accounts.Save(accountstore.Account{Login: ownerLogin, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed despawn owner account: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: watcherLogin, Empire: watcher.Empire, Characters: cloneCharacters([]loginticket.Character{watcher})}); err != nil {
		t.Fatalf("seed despawn watcher account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected despawn runtime error: %v", err)
	}
	currentTime := time.Unix(1700003000, 0)
	runtime.now = func() time.Time { return currentTime }
	runtime.sharedWorld.now = func() time.Time { return currentTime }
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), ownerLogin, 0xa0a0a020)
	watcherFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), watcherLogin, 0xa0a0a021)
	flushServerFrames(t, ownerFlow)
	ground := dropAndDecodeGroundAdd(t, ownerFlow, itemproto.InventoryPosition(6))
	flushServerFrames(t, watcherFlow)

	currentTime = currentTime.Add(bootstrapGroundItemOwnershipDuration)
	releaseQueued := flushServerFrames(t, watcherFlow)
	if len(releaseQueued) != 1 {
		t.Fatalf("expected one blank ownership release before despawn, got %d", len(releaseQueued))
	}
	ownerReleaseQueued := flushServerFrames(t, ownerFlow)
	if len(ownerReleaseQueued) != 1 {
		t.Fatalf("expected one blank ownership release for owner before despawn, got %d", len(ownerReleaseQueued))
	}
	if !runtime.sharedWorld.GroundItemExists(ground.VID) {
		t.Fatalf("expected ground handle %08x to remain pending after ownership release", ground.VID)
	}

	currentTime = currentTime.Add(bootstrapGroundItemDespawnDuration - bootstrapGroundItemOwnershipDuration)
	watcherDespawnQueued := flushServerFrames(t, watcherFlow)
	if len(watcherDespawnQueued) != 1 {
		t.Fatalf("expected one ground delete for watcher on despawn, got %d", len(watcherDespawnQueued))
	}
	watcherDel, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, watcherDespawnQueued[0]))
	if err != nil {
		t.Fatalf("decode watcher despawn ground del: %v", err)
	}
	if watcherDel.VID != ground.VID {
		t.Fatalf("unexpected watcher despawn ground del: %+v", watcherDel)
	}
	ownerDespawnQueued := flushServerFrames(t, ownerFlow)
	if len(ownerDespawnQueued) != 1 {
		t.Fatalf("expected one ground delete for owner on despawn, got %d", len(ownerDespawnQueued))
	}
	ownerDel, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, ownerDespawnQueued[0]))
	if err != nil {
		t.Fatalf("decode owner despawn ground del: %v", err)
	}
	if ownerDel.VID != ground.VID {
		t.Fatalf("unexpected owner despawn ground del: %+v", ownerDel)
	}
	if runtime.sharedWorld.GroundItemExists(ground.VID) {
		t.Fatalf("expected ground handle %08x to be removed after destroy deadline", ground.VID)
	}
	if pickupOut := pickupGroundItem(t, ownerFlow, ground.VID); len(pickupOut) != 0 {
		t.Fatalf("expected pickup after despawn to fail closed with no frames, got %d", len(pickupOut))
	}
	ownerAccount, err := accounts.Load(ownerLogin)
	if err != nil {
		t.Fatalf("load despawn owner account: %v", err)
	}
	if len(ownerAccount.Characters[0].Inventory) != 0 {
		t.Fatalf("expected despawn to leave owner inventory empty after drop, got %#v", ownerAccount.Characters[0].Inventory)
	}
	watcherAccount, err := accounts.Load(watcherLogin)
	if err != nil {
		t.Fatalf("load despawn watcher account: %v", err)
	}
	if len(watcherAccount.Characters[0].Inventory) != 0 {
		t.Fatalf("expected despawn to leave watcher inventory empty, got %#v", watcherAccount.Characters[0].Inventory)
	}
}

func TestGameRuntimeGoldPickupAllowsPublicCollectorAfterOwnershipRelease(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PublicGoldOwner", 0x01030214, 0x02040214, 1400, 2400, 0, 101, 201)
	owner.Gold = 7000
	owner.Inventory = []inventory.ItemInstance{{ID: 4012, Vnum: 27032, Count: 1, Slot: 5}}
	collector := peerVisibilityCharacter("PublicGoldCollector", 0x01030215, 0x02040215, 1450, 2450, 0, 101, 201)
	collector.Gold = 300
	ownerLogin := "public-gold-owner-login"
	collectorLogin := "public-gold-collector-login"
	issuePeerTicket(t, ticketStore, ownerLogin, 0xa0a0a014, owner)
	issuePeerTicket(t, ticketStore, collectorLogin, 0xa0a0a015, collector)
	if err := accounts.Save(accountstore.Account{Login: ownerLogin, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed public gold owner account: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: collectorLogin, Empire: collector.Empire, Characters: cloneCharacters([]loginticket.Character{collector})}); err != nil {
		t.Fatalf("seed public gold collector account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected public gold-release runtime error: %v", err)
	}
	currentTime := time.Unix(1700002200, 0)
	runtime.now = func() time.Time { return currentTime }
	runtime.sharedWorld.now = func() time.Time { return currentTime }
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), ownerLogin, 0xa0a0a014)
	collectorFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), collectorLogin, 0xa0a0a015)
	flushServerFrames(t, ownerFlow)

	dropOut, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5), Elk: 1200})))
	if err != nil {
		t.Fatalf("drop public gold: %v", err)
	}
	if len(dropOut) != 3 {
		t.Fatalf("expected public gold drop point/add/ownership frames, got %d", len(dropOut))
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, dropOut[1]))
	if err != nil {
		t.Fatalf("decode public gold ground add: %v", err)
	}
	flushServerFrames(t, collectorFlow)

	if pickupOut := pickupGroundItem(t, collectorFlow, ground.VID); len(pickupOut) != 0 {
		t.Fatalf("expected exclusive non-owner gold pickup to fail closed with no frames, got %d", len(pickupOut))
	}

	currentTime = currentTime.Add(bootstrapGroundItemOwnershipDuration)
	if releaseQueued := flushServerFrames(t, collectorFlow); len(releaseQueued) != 1 {
		t.Fatalf("expected blank gold ownership release for collector, got %d", len(releaseQueued))
	}
	_ = flushServerFrames(t, ownerFlow)

	collectorOut := pickupGroundItem(t, collectorFlow, ground.VID)
	if len(collectorOut) != 3 {
		t.Fatalf("expected public gold collector pickup to emit GROUND_DEL, POINT_CHANGE, and ordinary ITEM_GET, got %d frames", len(collectorOut))
	}
	collectorDel, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, collectorOut[0]))
	if err != nil {
		t.Fatalf("decode public gold collector ground del: %v", err)
	}
	if collectorDel.VID != ground.VID {
		t.Fatalf("unexpected public gold collector ground del: %+v", collectorDel)
	}
	point, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, collectorOut[1]))
	if err != nil {
		t.Fatalf("decode public gold collector point change: %v", err)
	}
	if point != (worldproto.PlayerPointChangePacket{VID: collector.VID, Type: bootstrapGoldPointType, Amount: 1200, Value: 1500}) {
		t.Fatalf("unexpected public gold collector point change: %+v", point)
	}
	collectorGet, err := itemproto.DecodeGet(decodeSingleFrame(t, collectorOut[2]))
	if err != nil {
		t.Fatalf("decode public gold collector get notice: %v", err)
	}
	if collectorGet != (itemproto.GetPacket{Vnum: 1, Count: 1, Arg: 0, FromName: ""}) {
		t.Fatalf("unexpected public gold collector get notice: %+v", collectorGet)
	}
	collectorAccount, err := accounts.Load(collectorLogin)
	if err != nil {
		t.Fatalf("load public gold collector account: %v", err)
	}
	if collectorAccount.Characters[0].Gold != 1500 {
		t.Fatalf("expected public gold pickup to credit collector, got %d", collectorAccount.Characters[0].Gold)
	}
	ownerAccount, err := accounts.Load(ownerLogin)
	if err != nil {
		t.Fatalf("load public gold owner account: %v", err)
	}
	if ownerAccount.Characters[0].Gold != 5800 {
		t.Fatalf("expected public gold pickup to leave owner at dropped total 5800, got %d", ownerAccount.Characters[0].Gold)
	}
}

func TestGameRuntimeGoldMarkerDespawnsAfterBootstrapDestroyDeadline(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("DespawnGoldOwner", 0x01030222, 0x02040222, 1400, 2400, 0, 101, 201)
	owner.Gold = 7000
	owner.Inventory = []inventory.ItemInstance{{ID: 4021, Vnum: 27032, Count: 1, Slot: 5}}
	watcher := peerVisibilityCharacter("DespawnGoldWatcher", 0x01030223, 0x02040223, 1450, 2450, 0, 101, 201)
	watcher.Gold = 300
	ownerLogin := "despawn-gold-owner-login"
	watcherLogin := "despawn-gold-watcher-login"
	issuePeerTicket(t, ticketStore, ownerLogin, 0xa0a0a022, owner)
	issuePeerTicket(t, ticketStore, watcherLogin, 0xa0a0a023, watcher)
	if err := accounts.Save(accountstore.Account{Login: ownerLogin, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed despawn gold owner account: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: watcherLogin, Empire: watcher.Empire, Characters: cloneCharacters([]loginticket.Character{watcher})}); err != nil {
		t.Fatalf("seed despawn gold watcher account: %v", err)
	}

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected gold despawn runtime error: %v", err)
	}
	currentTime := time.Unix(1700003100, 0)
	runtime.now = func() time.Time { return currentTime }
	runtime.sharedWorld.now = func() time.Time { return currentTime }
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), ownerLogin, 0xa0a0a022)
	watcherFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), watcherLogin, 0xa0a0a023)
	flushServerFrames(t, ownerFlow)

	dropOut, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5), Elk: 1200})))
	if err != nil {
		t.Fatalf("drop gold for despawn: %v", err)
	}
	if len(dropOut) != 3 {
		t.Fatalf("expected gold drop point/add/ownership frames, got %d", len(dropOut))
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, dropOut[1]))
	if err != nil {
		t.Fatalf("decode gold despawn ground add: %v", err)
	}
	flushServerFrames(t, watcherFlow)

	currentTime = currentTime.Add(bootstrapGroundItemOwnershipDuration)
	_ = flushServerFrames(t, watcherFlow)
	_ = flushServerFrames(t, ownerFlow)

	currentTime = currentTime.Add(bootstrapGroundItemDespawnDuration - bootstrapGroundItemOwnershipDuration)
	watcherDespawnQueued := flushServerFrames(t, watcherFlow)
	if len(watcherDespawnQueued) != 1 {
		t.Fatalf("expected one ground delete for gold watcher on despawn, got %d", len(watcherDespawnQueued))
	}
	watcherDel, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, watcherDespawnQueued[0]))
	if err != nil {
		t.Fatalf("decode gold watcher despawn ground del: %v", err)
	}
	if watcherDel.VID != ground.VID {
		t.Fatalf("unexpected gold watcher despawn ground del: %+v", watcherDel)
	}
	ownerDespawnQueued := flushServerFrames(t, ownerFlow)
	if len(ownerDespawnQueued) != 1 {
		t.Fatalf("expected one ground delete for gold owner on despawn, got %d", len(ownerDespawnQueued))
	}
	if runtime.sharedWorld.GroundItemExists(ground.VID) {
		t.Fatalf("expected gold ground handle %08x to be removed after destroy deadline", ground.VID)
	}
	if pickupOut := pickupGroundItem(t, watcherFlow, ground.VID); len(pickupOut) != 0 {
		t.Fatalf("expected gold pickup after despawn to fail closed with no frames, got %d", len(pickupOut))
	}
	ownerAccount, err := accounts.Load(ownerLogin)
	if err != nil {
		t.Fatalf("load gold despawn owner account: %v", err)
	}
	if ownerAccount.Characters[0].Gold != 5800 {
		t.Fatalf("expected gold despawn to leave owner at dropped total 5800, got %d", ownerAccount.Characters[0].Gold)
	}
	watcherAccount, err := accounts.Load(watcherLogin)
	if err != nil {
		t.Fatalf("load gold despawn watcher account: %v", err)
	}
	if watcherAccount.Characters[0].Gold != 300 {
		t.Fatalf("expected gold despawn to leave watcher gold unchanged, got %d", watcherAccount.Characters[0].Gold)
	}
}

func dropAndDecodeGroundAdd(t *testing.T, flow interface {
	HandleClientFrame(frame.Frame) ([][]byte, error)
}, position itemproto.Position) itemproto.GroundAddPacket {
	t.Helper()
	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: position})))
	if err != nil {
		t.Fatalf("unexpected item drop error: %v", err)
	}
	if len(out) != 3 {
		t.Fatalf("expected item drop to emit ITEM_DEL, GROUND_ADD, and OWNERSHIP, got %d frames", len(out))
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode item drop ground add: %v", err)
	}
	return ground
}

func TestGameRuntimeItemDropSaveFailureRollsBackLiveMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("DropSaveFailOwner", 0x010301f1, 0x020401f1, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1901, Vnum: 27001, Count: 3, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	login := "drop-save-fail-owner"
	issuePeerTicket(t, ticketStore, login, 0x171717f1, owner)
	accounts := newDeferredFailingAccountStore(0, accountstore.Account{
		Login:      login,
		Empire:     owner.Empire,
		Characters: cloneCharacters([]loginticket.Character{owner}),
	})
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected drop save-fail runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x171717f1)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientDrop(itemproto.ClientDropPacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected drop save-fail error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected save-failed item drop to emit no frames, got %d", len(out))
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected save-failed item drop to queue no frames, got %d", len(queued))
	}
	if grounds := runtime.GroundItems(); len(grounds) != 0 {
		t.Fatalf("expected save-failed item drop not to register a ground handle, got %#v", grounds)
	}
	key := worldruntime.SectorKeyForPosition(worldruntime.NewPosition(owner.MapIndex, owner.X, owner.Y), 200)
	if vids := runtime.sharedWorld.entities.SectorGroundVIDs(key); len(vids) != 0 {
		t.Fatalf("save-failed drop left indexed handles: %v", vids)
	}

	inventorySnapshot, ok := runtime.InventorySnapshot(owner.Name)
	if !ok {
		t.Fatal("expected inventory snapshot after save-failed drop")
	}
	if len(inventorySnapshot.Inventory) != 1 || inventorySnapshot.Inventory[0] != (InventoryItemSnapshot{ID: 1901, Vnum: 27001, Count: 3, Slot: 5}) {
		t.Fatalf("expected save-failed drop to roll live inventory back, got %#v", inventorySnapshot.Inventory)
	}
	quickslotsSnapshot, ok := runtime.QuickslotsSnapshot(owner.Name)
	if !ok {
		t.Fatal("expected quickslots snapshot after save-failed drop")
	}
	if len(quickslotsSnapshot.Quickslots) != 1 || quickslotsSnapshot.Quickslots[0] != (QuickslotSnapshot{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}) {
		t.Fatalf("expected save-failed drop to keep live quickslots unchanged, got %#v", quickslotsSnapshot.Quickslots)
	}

	persisted, err := accounts.Load(login)
	if err != nil {
		t.Fatalf("load account after save-failed drop: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("expected save-failed drop to leave persisted inventory unchanged, got %#v", persisted.Characters[0].Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("expected save-failed drop to leave persisted quickslots unchanged, got %#v", persisted.Characters[0].Quickslots)
	}
}

func TestGameRuntimeItemPickupSaveFailureRollsBackLiveMutationAndKeepsHandle(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PickupSaveFailOwner", 0x010301f3, 0x020401f3, 1300, 2300, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 1903, Vnum: 27002, Count: 4, Slot: 5}}
	login := "pickup-save-fail-owner"
	issuePeerTicket(t, ticketStore, login, 0x373737f3, owner)
	accounts := newDeferredFailingAccountStore(1, accountstore.Account{
		Login:      login,
		Empire:     owner.Empire,
		Characters: cloneCharacters([]loginticket.Character{owner}),
	})
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts)
	if err != nil {
		t.Fatalf("unexpected pickup save-fail runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x373737f3)
	defer closeSessionFlow(t, flow)
	ground := dropAndDecodeGroundAdd(t, flow, itemproto.InventoryPosition(5))

	pickupOut := pickupGroundItem(t, flow, ground.VID)
	if len(pickupOut) != 0 {
		t.Fatalf("expected save-failed pickup to emit no frames, got %d", len(pickupOut))
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected save-failed pickup to queue no frames, got %d", len(queued))
	}
	if _, ok := runtime.GroundItem(ground.VID); !ok {
		t.Fatal("expected save-failed pickup to leave the temporary ground handle pending")
	}
	key := worldruntime.SectorKeyForPosition(worldruntime.NewPosition(owner.MapIndex, owner.X, owner.Y), 200)
	if vids := runtime.sharedWorld.entities.SectorGroundVIDs(key); !reflect.DeepEqual(vids, []uint32{ground.VID}) {
		t.Fatalf("save-failed pickup lost or duplicated indexed handle: %v", vids)
	}

	inventorySnapshot, ok := runtime.InventorySnapshot(owner.Name)
	if !ok {
		t.Fatal("expected inventory snapshot after save-failed pickup")
	}
	if len(inventorySnapshot.Inventory) != 0 {
		t.Fatalf("expected save-failed pickup to keep live inventory empty after the prior drop, got %#v", inventorySnapshot.Inventory)
	}

	persisted, err := accounts.Load(login)
	if err != nil {
		t.Fatalf("load account after save-failed pickup: %v", err)
	}
	if len(persisted.Characters[0].Inventory) != 0 {
		t.Fatalf("expected save-failed pickup to leave persisted inventory empty after the prior drop, got %#v", persisted.Characters[0].Inventory)
	}
}

func pickupGroundItem(t *testing.T, flow interface {
	HandleClientFrame(frame.Frame) ([][]byte, error)
}, vid uint32) [][]byte {
	t.Helper()
	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientPickup(itemproto.ClientPickupPacket{VID: vid})))
	if err != nil {
		t.Fatalf("unexpected item pickup error: %v", err)
	}
	return out
}
