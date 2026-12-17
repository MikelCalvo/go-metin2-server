package minimal

import (
	"reflect"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	itemcatalog "github.com/MikelCalvo/go-metin2-server/internal/itemstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	quickslotproto "github.com/MikelCalvo/go-metin2-server/internal/proto/quickslot"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

func TestWeaponItemUseAppearanceStaleOrigin(t *testing.T) {
	r := newSharedWorldRegistry()
	owner := peerVisibilityCharacter("StaleWeaponOwner", 0x121901, 0x221901, 1100, 2100, 0, 101, 201)
	peer := peerVisibilityCharacter("StaleWeaponPeer", 0x121902, 0x221902, 1150, 2150, 0, 102, 202)
	ownerID, _ := r.Join(owner, newPendingServerFrames(), nil)
	pending := newPendingServerFrames()
	peerID, _ := r.Join(peer, pending, nil)
	if ownerID == 0 || peerID == 0 {
		t.Fatal("join sessions")
	}
	_ = pending.flush()
	frames := projectedAppearanceStablePeerFrames(owner, inventory.EquipmentSlotWeapon, nil)
	r.Leave(ownerID)
	if replacement, _ := r.Join(owner, newPendingServerFrames(), nil); replacement == 0 || replacement == ownerID {
		t.Fatal("replace origin")
	}
	_ = pending.flush()
	r.UpdateCharacterWithVisibilityTransition(ownerID, owner, owner, frames)
	if q := pending.flush(); len(q) != 0 {
		t.Fatalf("stale origin queued %d frames", len(q))
	}
}

func TestWeaponItemUsePeerAppearance(t *testing.T) {
	tickets := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("WeaponUseOwner", 0x101901, 0x201901, 1100, 2100, 0, 101, 201)
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	owner.Equipment = []inventory.ItemInstance{{ID: 901, Vnum: 27010, Count: 2, Equipped: true, EquipSlot: inventory.EquipmentSlotWeapon}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	account := accountstore.Account{Login: "weapon-use", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}
	accounts := &selectiveFailingAccountStore{accounts: map[string]accountstore.Account{"weapon-use": account}}
	issuePeerTicket(t, tickets, "weapon-use", 0x50501901, owner)
	templates := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 27010, Name: "Weapon Elixir", Stackable: true, MaxCount: 200, UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 25, Message: "use"}}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, tickets, accounts, nil, nil, templates, nil)
	if err != nil {
		t.Fatal(err)
	}
	runtime.sharedWorld.topology = worldruntime.NewBootstrapTopology(1).WithRadiusVisibilityPolicy(400, 200)
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "weapon-use", 0x50501901)
	makePeer := func(name string, id uint32, mapIndex uint32) (uint64, *pendingServerFrames, loginticket.Character) {
		c := peerVisibilityCharacter(name, id, id+0x10000, 1150, 2150, 0, 102, 202)
		c.MapIndex = mapIndex
		p := newPendingServerFrames()
		session, _ := runtime.sharedWorld.Join(c, p, nil)
		if session == 0 {
			t.Fatalf("join %s", name)
		}
		return session, p, c
	}
	_, live, _ := makePeer("LivePeer", 0x101902, owner.MapIndex)
	_, away, _ := makePeer("AwayPeer", 0x101903, owner.MapIndex+1)
	farID, far, farC := makePeer("FarPeer", 0x101906, owner.MapIndex)
	farC.X = 5000
	runtime.sharedWorld.UpdateCharacter(farID, farC)
	deadID, dead, deadC := makePeer("DeadPeer", 0x101904, owner.MapIndex)
	deadC.Points[bootstrapPlayerPointValueIndex] = 0
	runtime.sharedWorld.UpdateCharacter(deadID, deadC)
	for _, p := range []*pendingServerFrames{live, away, far, dead} {
		_ = p.flush()
	}
	use := func(cell uint16) [][]byte {
		out, e := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(cell)})))
		if e != nil {
			t.Fatal(e)
		}
		return out
	}
	if out := use(99); len(out) != 0 {
		t.Fatalf("rejected use: %d frames", len(out))
	}
	if out := use(94); len(out) != 4 {
		t.Fatalf("partial self burst: %d", len(out))
	}
	if q := live.flush(); len(q) != 0 {
		t.Fatalf("partial use queued %d", len(q))
	}
	accounts.failSaveLogin = "weapon-use"
	if out := use(94); len(out) != 0 {
		t.Fatalf("failed save returned %d", len(out))
	}
	if q := live.flush(); len(q) != 0 {
		t.Fatalf("failed save queued %d", len(q))
	}
	saved, _ := accounts.Load("weapon-use")
	if len(saved.Characters[0].Equipment) != 1 || saved.Characters[0].Equipment[0].Count != 1 || !reflect.DeepEqual(saved.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatal("failed save changed persisted equipment or quickslots")
	}
	accounts.failSaveLogin = ""
	var interleaved *pendingServerFrames
	var entryVisible []loginticket.Character
	var ownerUpdates [][]byte
	runtime.testAfterItemUseCommit = func() {
		var id uint64
		interleaved = newPendingServerFrames()
		watcher := peerVisibilityCharacter("InterleavedWatcher", 0x101911, 0x201911, 1150, 2150, 0, 102, 202)
		id, entryVisible = runtime.sharedWorld.Join(watcher, interleaved, nil)
		if id == 0 {
			t.Fatal("interleaved join failed")
		}
		q := live.flush()
		updates := 0
		for _, raw := range q {
			if u, err := worldproto.DecodeCharacterUpdate(decodeSingleFrame(t, raw)); err == nil && u.VID == owner.VID {
				updates++
				ownerUpdates = append(ownerUpdates, raw)
			}
		}
		if updates != 1 {
			t.Fatalf("existing peer got %d owner updates before interleaved entry", updates)
		}
	}
	if out := use(94); len(out) != 4 {
		t.Fatalf("last stack self burst: %d", len(out))
	}
	runtime.testAfterItemUseCommit = nil
	foundOwner := false
	for _, c := range entryVisible {
		if c.VID == owner.VID {
			foundOwner = true
			if len(c.Equipment) != 0 {
				t.Fatal("interleaved bootstrap has old equipment")
			}
		}
	}
	if !foundOwner {
		t.Fatal("interleaved entry cannot see owner")
	}
	if q := interleaved.flush(); len(q) != 0 {
		t.Fatalf("interleaved entry got %d redundant updates after bootstrap", len(q))
	}
	q := append(ownerUpdates, live.flush()...)
	if len(q) != 1 {
		t.Fatalf("expected one appearance update, got %d", len(q))
	}
	update, err := worldproto.DecodeCharacterUpdate(decodeSingleFrame(t, q[0]))
	if err != nil || update.VID != owner.VID || update.Parts[1] != 0 {
		t.Fatalf("appearance %+v: %v", update, err)
	}
	for name, p := range map[string]*pendingServerFrames{"away": away, "far": far, "dead": dead} {
		if q := p.flush(); len(q) != 0 {
			t.Fatalf("%s received %d", name, len(q))
		}
	}
	saved, _ = accounts.Load("weapon-use")
	if len(saved.Characters[0].Equipment) != 0 || !reflect.DeepEqual(saved.Characters[0].Quickslots, owner.Quickslots) || saved.Characters[0].Points[bootstrapPlayerPointValueIndex] != 75 {
		t.Fatal("unexpected persisted result")
	}
	late := peerVisibilityCharacter("LateWatcher", 0x101910, 0x201910, 1150, 2150, 0, 102, 202)
	issuePeerTicket(t, tickets, "late-watcher", 0x50501910, late)
	accounts.accounts["late-watcher"] = accountstore.Account{Login: "late-watcher", Empire: late.Empire, Characters: cloneCharacters([]loginticket.Character{late})}
	lateFlow, entered := enterGameWithLoginTicket(t, runtime.SessionFactory(), "late-watcher", 0x50501910)
	defer closeSessionFlow(t, lateFlow)
	found := false
	for _, frame := range entered {
		u, e := worldproto.DecodeCharacterUpdate(decodeSingleFrame(t, frame))
		if e == nil && u.VID == owner.VID {
			found = true
			if u.Parts[1] != 0 {
				t.Fatalf("late entry weapon: %+v", u)
			}
		}
	}
	if !found {
		t.Fatal("late entry did not receive owner appearance")
	}
	_ = flushServerFrames(t, lateFlow)
	closeSessionFlow(t, flow)
	_ = flushServerFrames(t, lateFlow)
	key, ok := issueLoginTicket(tickets, saved.Login, saved.Empire, saved.Characters, func() (uint32, error) { return 0x50501911, nil })
	if !ok {
		t.Fatal("issue reconnect ticket")
	}
	reconnected, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "weapon-use", key)
	defer closeSessionFlow(t, reconnected)
	found = false
	for _, frame := range flushServerFrames(t, lateFlow) {
		u, e := worldproto.DecodeCharacterUpdate(decodeSingleFrame(t, frame))
		if e == nil && u.VID == owner.VID {
			found = true
			if u.Parts[1] != 0 {
				t.Fatalf("reconnect weapon: %+v", u)
			}
		}
	}
	if !found {
		t.Fatal("reconnect did not broadcast owner appearance")
	}
}
