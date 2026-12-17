package minimal

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	itemcatalog "github.com/MikelCalvo/go-metin2-server/internal/itemstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	effectproto "github.com/MikelCalvo/go-metin2-server/internal/proto/effect"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	quickslotproto "github.com/MikelCalvo/go-metin2-server/internal/proto/quickslot"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

// Force the rejected TOCTOU interleaving: the caller has checked ownership,
// then the session leaves before it can enqueue its already-prepared effect.
func TestItemUseEffectEnqueueAfterSessionReclaim(t *testing.T) {
	r := newSharedWorldRegistry()
	owner := peerVisibilityCharacter("RaceOwner", 0x121901, 0x221901, 1100, 2100, 0, 101, 201)
	peer := peerVisibilityCharacter("RacePeer", 0x121902, 0x221902, 1150, 2150, 0, 102, 202)
	ownerID, _ := r.Join(owner, newPendingServerFrames(), nil)
	pending := newPendingServerFrames()
	peerID, _ := r.Join(peer, pending, nil)
	if ownerID == 0 || peerID == 0 {
		t.Fatal("could not join sessions")
	}
	_ = pending.flush()
	checked := make(chan bool, 1)
	resume := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		live := r.HasLiveSession(ownerID)
		checked <- live
		if !live {
			return
		}
		<-resume
		r.EnqueueLiveOriginToVisibleSessions(ownerID, owner, [][]byte{{0xaa}})
	}()
	if !<-checked {
		t.Fatal("original session was not live at the first check")
	}
	r.Leave(ownerID)
	if replacementID, _ := r.Join(owner, newPendingServerFrames(), nil); replacementID == 0 || replacementID == ownerID {
		t.Fatal("could not replace the original session")
	}
	// Discard the normal visibility delete, not the effect under test.
	_ = pending.flush()
	close(resume)
	<-done
	if q := pending.flush(); len(q) != 0 {
		t.Fatalf("reclaimed origin queued %d peer frames", len(q))
	}
}

func TestItemUseSpecialEffectPeerDelivery(t *testing.T) {
	tickets := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PeerUseOwner", 0x101901, 0x201901, 1100, 2100, 0, 101, 201)
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	owner.Inventory = []inventory.ItemInstance{{ID: 901, Vnum: 27010, Count: 1, Slot: 5}, {ID: 902, Vnum: 27011, Count: 1, Slot: 6}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	account := accountstore.Account{Login: "peer-use", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}
	accounts := &selectiveFailingAccountStore{accounts: map[string]accountstore.Account{"peer-use": account}}
	issuePeerTicket(t, tickets, "peer-use", 0x50501901, owner)
	templates := newItemTemplateStore(t, []itemcatalog.Template{
		{Vnum: 27010, Name: "Visual Elixir", Stackable: true, MaxCount: 200, UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 25, Message: "visual", SpecialEffectType: effectproto.SpecialEffectHPUpRed}},
		{Vnum: 27011, Name: "Plain Elixir", Stackable: true, MaxCount: 200, UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 25, Message: "plain"}},
	})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, tickets, accounts, nil, nil, templates, nil)
	if err != nil {
		t.Fatal(err)
	}
	runtime.sharedWorld.topology = worldruntime.NewBootstrapTopology(1).WithRadiusVisibilityPolicy(400, 200)
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "peer-use", 0x50501901)
	defer closeSessionFlow(t, flow)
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
	farID, far, farCharacter := makePeer("FarPeer", 0x101906, owner.MapIndex)
	farCharacter.X = 5000
	runtime.sharedWorld.UpdateCharacter(farID, farCharacter)
	deadID, dead, deadCharacter := makePeer("DeadPeer", 0x101904, owner.MapIndex)
	disconnectedID, disconnected, _ := makePeer("GonePeer", 0x101905, owner.MapIndex)
	deadCharacter.Points[bootstrapPlayerPointValueIndex] = 0
	runtime.sharedWorld.UpdateCharacter(deadID, deadCharacter)
	runtime.sharedWorld.Leave(disconnectedID)
	for _, p := range []*pendingServerFrames{live, away, far, dead, disconnected} {
		_ = p.flush()
	}
	use := func(slot uint16) [][]byte {
		out, e := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(slot)})))
		if e != nil {
			t.Fatal(e)
		}
		return out
	}
	// Rejection and a failed durable write must never send a peer effect.
	_ = use(99)
	if q := live.flush(); len(q) != 0 {
		t.Fatalf("rejected use queued %d frames", len(q))
	}
	accounts.failSaveLogin = "peer-use"
	if out := use(5); len(out) != 0 {
		t.Fatalf("failed persistence returned %d frames", len(out))
	}
	if q := live.flush(); len(q) != 0 {
		t.Fatalf("failed persistence queued %d frames", len(q))
	}
	saved, _ := accounts.Load("peer-use")
	if !reflect.DeepEqual(saved.Characters[0].Inventory, owner.Inventory) || !reflect.DeepEqual(saved.Characters[0].Quickslots, owner.Quickslots) || saved.Characters[0].Points[bootstrapPlayerPointValueIndex] != 25 {
		t.Fatal("failed persistence mutated account")
	}
	accounts.failSaveLogin = ""
	out := use(5)
	if len(out) != 6 {
		t.Fatalf("self burst length %d", len(out))
	}
	special, err := effectproto.DecodeSpecial(decodeSingleFrame(t, out[4]))
	if err != nil || special.Type != effectproto.SpecialEffectHPUpRed || special.VID != owner.VID {
		t.Fatalf("self effect %+v: %v", special, err)
	}
	q := live.flush()
	if len(q) != 1 || !bytes.Equal(q[0], out[4]) {
		t.Fatalf("peer effect does not match self: %d frames", len(q))
	}
	for name, p := range map[string]*pendingServerFrames{"away": away, "far": far, "dead": dead, "disconnected": disconnected} {
		if q := p.flush(); len(q) != 0 {
			t.Fatalf("%s received %d frames", name, len(q))
		}
	}
	saved, _ = accounts.Load("peer-use")
	if len(saved.Characters[0].Inventory) != 1 || len(saved.Characters[0].Quickslots) != 0 || saved.Characters[0].Points[bootstrapPlayerPointValueIndex] != 50 {
		t.Fatalf("unexpected persisted state: %+v", saved.Characters[0])
	}
	if out := use(6); len(out) != 4 {
		t.Fatalf("plain self burst %d", len(out))
	}
	if q := live.flush(); len(q) != 0 {
		t.Fatalf("omitted effect queued %d frames", len(q))
	}
}
