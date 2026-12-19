package minimal

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/contentbundle"
	"github.com/MikelCalvo/go-metin2-server/internal/interactionstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	combatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/combat"
	movep "github.com/MikelCalvo/go-metin2-server/internal/proto/move"
	"github.com/MikelCalvo/go-metin2-server/internal/service"
	"github.com/MikelCalvo/go-metin2-server/internal/staticstore"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

const ownerMoveUpdateLogin = "owner-move-update"

type ownerMoveMarkerFixture struct {
	runtime  *gameRuntime
	accounts *selectiveFailingAccountStore
	flow     service.SessionFlow
	peerFlow service.SessionFlow
	ownerVID uint32
	actorID  uint64
	vid      uint32
}

func newOwnerMoveMarkerFixture(t *testing.T, actorName string, radius bool) *ownerMoveMarkerFixture {
	t.Helper()
	tickets := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("MoveUpdateOwner", 0x010304A1, 0x020404A1, 1100, 2100, 0, 101, 201)
	peer := peerVisibilityCharacter("MoveUpdatePeer", 0x010304A2, 0x020404A2, 1120, 2100, 0, 102, 202)
	issuePeerTicket(t, tickets, ownerMoveUpdateLogin, 0xA4A4A4A1, owner)
	issuePeerTicket(t, tickets, "owner-move-update-peer", 0xA4A4A4A2, peer)
	accounts := &selectiveFailingAccountStore{accounts: map[string]accountstore.Account{
		ownerMoveUpdateLogin:     {Login: ownerMoveUpdateLogin, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})},
		"owner-move-update-peer": {Login: "owner-move-update-peer", Empire: peer.Empire, Characters: cloneCharacters([]loginticket.Character{peer})},
	}}
	cfg := config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}
	if radius {
		cfg.VisibilityMode, cfg.VisibilityRadius, cfg.VisibilitySectorSize = "radius", 400, 200
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(cfg, tickets, accounts, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("new owner-move marker runtime: %v", err)
	}
	actor, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, actorName, bootstrapMapIndex, 1200, 2200, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
	if !ok {
		t.Fatal("register owner-move marker target")
	}
	fixture := &ownerMoveMarkerFixture{runtime: runtime, accounts: accounts, ownerVID: owner.VID, actorID: actor.EntityID, vid: uint32(actor.EntityID)}
	fixture.flow, _ = enterGameWithLoginTicket(t, runtime.SessionFactory(), ownerMoveUpdateLogin, 0xA4A4A4A1)
	t.Cleanup(func() { closeSessionFlow(t, fixture.flow) })
	fixture.peerFlow, _ = enterGameWithLoginTicket(t, runtime.SessionFactory(), "owner-move-update-peer", 0xA4A4A4A2)
	t.Cleanup(func() { closeSessionFlow(t, fixture.peerFlow) })
	flushServerFrames(t, fixture.flow)
	flushServerFrames(t, fixture.peerFlow)
	return fixture
}

func (f *ownerMoveMarkerFixture) selectTarget(t *testing.T) {
	t.Helper()
	out, err := f.flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: f.vid})))
	if err != nil || len(out) != 1 {
		t.Fatalf("select target: frames=%d err=%v", len(out), err)
	}
}

func (f *ownerMoveMarkerFixture) clearTarget(t *testing.T) {
	t.Helper()
	if _, err := f.flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{}))); err != nil {
		t.Fatalf("clear target: %v", err)
	}
}

func (f *ownerMoveMarkerFixture) move(t *testing.T, x, y int32) [][]byte {
	t.Helper()
	out, err := f.flow.HandleClientFrame(decodeSingleFrame(t, movep.EncodeMove(movep.MovePacket{Func: 1, X: x, Y: y})))
	if err != nil {
		t.Fatalf("owner MOVE: %v", err)
	}
	return out
}

func (f *ownerMoveMarkerFixture) sync(t *testing.T, x, y int32) [][]byte {
	t.Helper()
	raw := movep.EncodeSyncPosition(movep.SyncPositionPacket{Elements: []movep.SyncPositionElement{{VID: f.ownerVID, X: x, Y: y}}})
	out, err := f.flow.HandleClientFrame(decodeSingleFrame(t, raw))
	if err != nil {
		t.Fatalf("owner SYNC_POSITION: %v", err)
	}
	return out
}

func (f *ownerMoveMarkerFixture) moveActor(t *testing.T, x, y int32) {
	t.Helper()
	f.runtime.sharedWorld.mu.Lock()
	defer f.runtime.sharedWorld.mu.Unlock()
	actor, ok := f.runtime.sharedWorld.entities.StaticActor(f.actorID)
	if !ok {
		t.Fatal("resolve owner-move marker actor")
	}
	actor.Position = worldruntime.NewPosition(actor.Position.MapIndex, x, y)
	if _, ok := f.runtime.sharedWorld.entities.UpdateStaticActor(actor); !ok {
		t.Fatal("move owner-move marker actor")
	}
}

func (f *ownerMoveMarkerFixture) assertStillSelected(t *testing.T) {
	t.Helper()
	if snapshot, ok := f.runtime.CombatTargetSnapshot("MoveUpdateOwner"); !ok || snapshot.TargetVID != f.vid {
		t.Fatalf("expected selection to be retained: ok=%v snapshot=%+v", ok, snapshot)
	}
}

// ownerMoveMarkerTags names the target-marker family frames in queue order and
// reports the tag of the last frame, which is "other" for any non-marker frame.
func ownerMoveMarkerTags(t *testing.T, frames [][]byte) (tags []string, last string) {
	t.Helper()
	for _, raw := range frames {
		decoded := decodeSingleFrame(t, raw)
		tag := "other"
		switch decoded.Header {
		case combatproto.HeaderServerTargetCreateNew:
			tag = "create"
		case combatproto.HeaderServerTargetDelete:
			tag = "delete"
		case combatproto.HeaderServerTargetUpdate:
			update, err := combatproto.DecodeServerTargetUpdate(decoded)
			if err != nil {
				t.Fatalf("decode TARGET_UPDATE: %v", err)
			}
			tag = fmt.Sprintf("update:%d@%d,%d", update.ID, update.X, update.Y)
		case combatproto.HeaderServerTarget:
			target, err := combatproto.DecodeServerTarget(decoded)
			if err != nil {
				t.Fatalf("decode TARGET: %v", err)
			}
			tag = fmt.Sprintf("target:%d/%d", target.TargetVID, target.HPPercent)
		}
		last = tag
		if tag != "other" {
			tags = append(tags, tag)
		}
	}
	return tags, last
}

func assertOwnerMoveMarkerTags(t *testing.T, context string, frames [][]byte, want []string, wantLast string) {
	t.Helper()
	got, last := ownerMoveMarkerTags(t, frames)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s: marker frames=%v want %v", context, got, want)
	}
	if wantLast != "" && last != wantLast {
		t.Fatalf("%s: last queued frame=%q want %q", context, last, wantLast)
	}
}

// requireOnlyOwnerMoveTargetUpdate asserts the queued frames are exactly one
// self-only TARGET_UPDATE for the selected actor at the given coordinates, as
// queued by an accepted owner MOVE that retained its selection.
func requireOnlyOwnerMoveTargetUpdate(t *testing.T, frames [][]byte, targetVID uint32, x, y int32) {
	t.Helper()
	if len(frames) != 1 {
		t.Fatalf("expected exactly one queued TARGET_UPDATE after retained-selection MOVE, got %d frames", len(frames))
	}
	update, err := combatproto.DecodeServerTargetUpdate(decodeSingleFrame(t, frames[0]))
	if err != nil {
		t.Fatalf("expected queued frame to be TARGET_UPDATE: %v", err)
	}
	if update.ID != int32(targetVID) || update.X != x || update.Y != y {
		t.Fatalf("expected TARGET_UPDATE id=%d at (%d,%d), got %+v", targetVID, x, y, update)
	}
}

func TestOwnerMoveRetainedSelectionQueuesSelfOnlyTargetUpdate(t *testing.T) {
	for _, tc := range []struct {
		name       string
		drain      bool
		unselected bool
		run        func(t *testing.T, f *ownerMoveMarkerFixture)
	}{
		{name: "drained-create-actor-unchanged", drain: true, run: func(t *testing.T, f *ownerMoveMarkerFixture) {
			direct := f.move(t, 1150, 2150)
			assertOwnerMoveMarkerTags(t, "direct MOVE reply", direct, nil, "")
			if len(direct) != 2 {
				t.Fatalf("MOVE reply must keep MOVE ack and CHANGE_SPEED only, got %d frames", len(direct))
			}
			queued := flushServerFrames(t, f.flow)
			assertOwnerMoveMarkerTags(t, "queued after MOVE", queued, []string{fmt.Sprintf("update:%d@1200,2200", f.vid)}, fmt.Sprintf("update:%d@1200,2200", f.vid))
			f.assertStillSelected(t)
			assertOwnerMoveMarkerTags(t, "peer", flushServerFrames(t, f.peerFlow), nil, "")
		}},
		{name: "pending-create-precedes-update", run: func(t *testing.T, f *ownerMoveMarkerFixture) {
			f.move(t, 1150, 2150)
			queued := flushServerFrames(t, f.flow)
			assertOwnerMoveMarkerTags(t, "queued after MOVE", queued, []string{"create", fmt.Sprintf("update:%d@1200,2200", f.vid)}, fmt.Sprintf("update:%d@1200,2200", f.vid))
		}},
		{name: "update-carries-current-actor-coordinates", drain: true, run: func(t *testing.T, f *ownerMoveMarkerFixture) {
			f.moveActor(t, 1210, 2190)
			f.move(t, 1150, 2150)
			assertOwnerMoveMarkerTags(t, "queued after MOVE", flushServerFrames(t, f.flow), []string{fmt.Sprintf("update:%d@1210,2190", f.vid)}, "")
		}},
		{name: "repeated-movement-repeats-update", drain: true, run: func(t *testing.T, f *ownerMoveMarkerFixture) {
			want := []string{fmt.Sprintf("update:%d@1200,2200", f.vid)}
			for _, to := range [][2]int32{{1150, 2150}, {1160, 2160}, {1170, 2170}} {
				f.move(t, to[0], to[1])
				assertOwnerMoveMarkerTags(t, fmt.Sprintf("MOVE to %v", to), flushServerFrames(t, f.flow), want, "")
			}
		}},
		{name: "sync-position-reply-stays-update-free", drain: true, run: func(t *testing.T, f *ownerMoveMarkerFixture) {
			// SYNC_POSITION now has its own retained-selection update; its direct
			// reply must still never carry it (see combat_owner_sync_target_update_test.go).
			direct := f.sync(t, 1150, 2150)
			if len(direct) == 0 {
				t.Fatal("SYNC_POSITION must still be accepted")
			}
			assertOwnerMoveMarkerTags(t, "direct SYNC_POSITION reply", direct, nil, "")
			f.assertStillSelected(t)
		}},
		{name: "stale-selection-omits-update", drain: true, run: func(t *testing.T, f *ownerMoveMarkerFixture) {
			snapshot, ok := f.runtime.CombatTargetSnapshot("MoveUpdateOwner")
			if !ok {
				t.Fatal("missing selected target")
			}
			f.runtime.sharedWorld.ClearSessionCombatTarget(snapshot.SubjectEntityID)
			f.move(t, 1150, 2150)
			assertOwnerMoveMarkerTags(t, "queued after MOVE", flushServerFrames(t, f.flow), nil, "")
		}},
		{name: "rejected-movement-omits-update-then-recovers", drain: true, run: func(t *testing.T, f *ownerMoveMarkerFixture) {
			f.accounts.failSaveLogin = ownerMoveUpdateLogin
			if out := f.move(t, 1150, 2150); len(out) != 0 {
				t.Fatalf("failed position persistence must reject MOVE, got %d frames", len(out))
			}
			assertOwnerMoveMarkerTags(t, "queued after rejected MOVE", flushServerFrames(t, f.flow), nil, "")
			f.accounts.failSaveLogin = ""
			f.move(t, 1150, 2150)
			assertOwnerMoveMarkerTags(t, "queued after accepted MOVE", flushServerFrames(t, f.flow), []string{fmt.Sprintf("update:%d@1200,2200", f.vid)}, "")
		}},
		{name: "unselected-owner-omits-update", unselected: true, run: func(t *testing.T, f *ownerMoveMarkerFixture) {
			f.move(t, 1150, 2150)
			assertOwnerMoveMarkerTags(t, "queued after MOVE", flushServerFrames(t, f.flow), nil, "")
		}},
		{name: "explicit-clear-omits-update", drain: true, run: func(t *testing.T, f *ownerMoveMarkerFixture) {
			f.clearTarget(t)
			assertOwnerMoveMarkerTags(t, "queued after clear", flushServerFrames(t, f.flow), []string{"delete"}, "")
			f.move(t, 1150, 2150)
			assertOwnerMoveMarkerTags(t, "queued after MOVE", flushServerFrames(t, f.flow), nil, "")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newOwnerMoveMarkerFixture(t, "MoveUpdateDummy", false)
			if !tc.unselected {
				f.selectTarget(t)
				if tc.drain {
					assertOwnerMoveMarkerTags(t, "queued after select", flushServerFrames(t, f.flow), []string{"create"}, "")
				}
			}
			tc.run(t, f)
		})
	}
}

func TestOwnerMoveMarkerlessSelectionOmitsTargetUpdate(t *testing.T) {
	f := newOwnerMoveMarkerFixture(t, "ActorNameExactlyThirtyThreeBytes!", false)
	f.selectTarget(t)
	assertOwnerMoveMarkerTags(t, "queued after unencodable select", flushServerFrames(t, f.flow), nil, "")
	f.move(t, 1150, 2150)
	assertOwnerMoveMarkerTags(t, "queued after MOVE", flushServerFrames(t, f.flow), nil, "")
	f.assertStillSelected(t)
}

func TestOwnerMoveLossKeepsClearDeleteWithoutUpdate(t *testing.T) {
	for _, tc := range []struct {
		name   string
		radius bool
	}{
		{name: "combat-range-loss"},
		{name: "visibility-loss", radius: true},
		{name: "pending-create-then-loss"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newOwnerMoveMarkerFixture(t, "MoveUpdateDummy", tc.radius)
			f.selectTarget(t)
			want := []string{"target:0/0", "delete"}
			if tc.name == "pending-create-then-loss" {
				want = []string{"create", "target:0/0", "delete"}
			} else {
				assertOwnerMoveMarkerTags(t, "queued after select", flushServerFrames(t, f.flow), []string{"create"}, "")
			}
			f.move(t, 1700, 2800)
			assertOwnerMoveMarkerTags(t, "queued after losing MOVE", flushServerFrames(t, f.flow), want, "delete")
			f.move(t, 1150, 2150)
			assertOwnerMoveMarkerTags(t, "queued after later MOVE", flushServerFrames(t, f.flow), nil, "")
			assertOwnerMoveMarkerTags(t, "peer", flushServerFrames(t, f.peerFlow), nil, "")
		})
	}
}

func TestOwnerMoveAtHPFloorIsRejectedWithoutTargetUpdate(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("MoveUpdateFloor", 0x010304B1, 0x020404B1, 1100, 2100, 0, 101, 201)
	owner.Points[bootstrapPlayerPointValueIndex] = 1
	issuePeerTicket(t, store, "owner-move-floor", 0xA4A4A4B1, owner)
	if err := accounts.Save(accountstore.Account{Login: "owner-move-floor", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed floor account: %v", err)
	}
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts,
		staticstore.NewFileStore(t.TempDir()+"/static-actors.json"), interactionstore.NewFileStore(t.TempDir()+"/interaction-definitions.json"))
	if err != nil {
		t.Fatalf("new floor runtime: %v", err)
	}
	currentTime := time.Unix(1700000700, 0)
	runtime.now = func() time.Time { return currentTime }
	if _, err := runtime.ImportContentBundle(contentbundle.Bundle{SpawnGroups: []contentbundle.SpawnGroup{{
		Ref:           "practice.owner_move_floor",
		Name:          "OwnerMoveFloorMob",
		MapIndex:      bootstrapMapIndex,
		X:             1200,
		Y:             2200,
		RaceNum:       101,
		CombatProfile: string(worldruntime.StaticActorCombatProfileTrainingDummy),
	}}}); err != nil {
		t.Fatalf("import floor bundle: %v", err)
	}
	actors := runtime.StaticActors()
	if len(actors) != 1 {
		t.Fatalf("expected one floor actor, got %d", len(actors))
	}
	targetVID := uint32(actors[0].EntityID)
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "owner-move-floor", 0xA4A4A4B1)
	defer closeSessionFlow(t, flow)
	flushServerFrames(t, flow)
	if out, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: targetVID}))); err != nil || len(out) != 1 {
		t.Fatalf("select before floor death: frames=%d err=%v", len(out), err)
	}
	assertOwnerMoveMarkerTags(t, "queued after select", flushServerFrames(t, flow), []string{"create"}, "")
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientAttack(combatproto.ClientAttackPacket{AttackType: combatproto.ClientAttackTypeNormal, TargetVID: targetVID}))); err != nil {
		t.Fatalf("attack into floor death: %v", err)
	}
	flushServerFrames(t, flow)
	runtime.sharedWorld.mu.Lock()
	dead, ok := runtime.sharedWorld.playerCharacterByName("MoveUpdateFloor")
	runtime.sharedWorld.mu.Unlock()
	if !ok || !characterAtBootstrapHPFloor(dead) {
		t.Fatalf("expected owner at the HP floor: ok=%v points=%v", ok, dead.Points)
	}
	out, err := flow.HandleClientFrame(decodeSingleFrame(t, movep.EncodeMove(movep.MovePacket{Func: 1, X: 1150, Y: 2150})))
	if err != nil || len(out) != 0 {
		t.Fatalf("zero-HP owner MOVE must stay rejected: frames=%d err=%v", len(out), err)
	}
	assertOwnerMoveMarkerTags(t, "queued after zero-HP MOVE", flushServerFrames(t, flow), nil, "")
}
