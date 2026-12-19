package minimal

import (
	"fmt"
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/contentbundle"
	"github.com/MikelCalvo/go-metin2-server/internal/interactionstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	combatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/combat"
	movep "github.com/MikelCalvo/go-metin2-server/internal/proto/move"
	"github.com/MikelCalvo/go-metin2-server/internal/staticstore"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

// syncFor encodes an owner SYNC_POSITION that carries the given vid.
func (f *ownerMoveMarkerFixture) syncFor(t *testing.T, vid uint32, x, y int32) [][]byte {
	t.Helper()
	raw := movep.EncodeSyncPosition(movep.SyncPositionPacket{Elements: []movep.SyncPositionElement{{VID: vid, X: x, Y: y}}})
	out, err := f.flow.HandleClientFrame(decodeSingleFrame(t, raw))
	if err != nil {
		t.Fatalf("SYNC_POSITION: %v", err)
	}
	return out
}

func TestOwnerSyncRetainedSelectionQueuesSelfOnlyTargetUpdate(t *testing.T) {
	for _, tc := range []struct {
		name       string
		drain      bool
		unselected bool
		run        func(t *testing.T, f *ownerMoveMarkerFixture)
	}{
		{name: "drained-create-actor-unchanged", drain: true, run: func(t *testing.T, f *ownerMoveMarkerFixture) {
			direct := f.sync(t, 1150, 2150)
			if len(direct) == 0 {
				t.Fatal("SYNC_POSITION must still be accepted with its ack reply")
			}
			assertOwnerMoveMarkerTags(t, "direct SYNC_POSITION reply", direct, nil, "")
			queued := flushServerFrames(t, f.flow)
			assertOwnerMoveMarkerTags(t, "queued after SYNC_POSITION", queued, []string{fmt.Sprintf("update:%d@1200,2200", f.vid)}, fmt.Sprintf("update:%d@1200,2200", f.vid))
			f.assertStillSelected(t)
			assertOwnerMoveMarkerTags(t, "peer", flushServerFrames(t, f.peerFlow), nil, "")
		}},
		{name: "queued-frames-are-update-only", drain: true, run: func(t *testing.T, f *ownerMoveMarkerFixture) {
			f.sync(t, 1150, 2150)
			requireOnlyOwnerMoveTargetUpdate(t, flushServerFrames(t, f.flow), f.vid, 1200, 2200)
		}},
		{name: "pending-create-precedes-update", run: func(t *testing.T, f *ownerMoveMarkerFixture) {
			f.sync(t, 1150, 2150)
			queued := flushServerFrames(t, f.flow)
			assertOwnerMoveMarkerTags(t, "queued after SYNC_POSITION", queued, []string{"create", fmt.Sprintf("update:%d@1200,2200", f.vid)}, fmt.Sprintf("update:%d@1200,2200", f.vid))
		}},
		{name: "update-carries-current-actor-coordinates", drain: true, run: func(t *testing.T, f *ownerMoveMarkerFixture) {
			f.moveActor(t, 1210, 2190)
			f.sync(t, 1150, 2150)
			assertOwnerMoveMarkerTags(t, "queued after SYNC_POSITION", flushServerFrames(t, f.flow), []string{fmt.Sprintf("update:%d@1210,2190", f.vid)}, "")
		}},
		{name: "repeated-sync-repeats-update", drain: true, run: func(t *testing.T, f *ownerMoveMarkerFixture) {
			want := []string{fmt.Sprintf("update:%d@1200,2200", f.vid)}
			for _, to := range [][2]int32{{1150, 2150}, {1160, 2160}, {1170, 2170}} {
				f.sync(t, to[0], to[1])
				assertOwnerMoveMarkerTags(t, fmt.Sprintf("SYNC_POSITION to %v", to), flushServerFrames(t, f.flow), want, "")
			}
		}},
		{name: "unflushed-repeated-sync-keeps-one-update-per-sync", drain: true, run: func(t *testing.T, f *ownerMoveMarkerFixture) {
			f.sync(t, 1150, 2150)
			f.sync(t, 1160, 2160)
			u := fmt.Sprintf("update:%d@1200,2200", f.vid)
			assertOwnerMoveMarkerTags(t, "queued after two syncs", flushServerFrames(t, f.flow), []string{u, u}, "")
		}},
		{name: "move-still-updates-once", drain: true, run: func(t *testing.T, f *ownerMoveMarkerFixture) {
			f.move(t, 1150, 2150)
			assertOwnerMoveMarkerTags(t, "queued after MOVE", flushServerFrames(t, f.flow), []string{fmt.Sprintf("update:%d@1200,2200", f.vid)}, "")
		}},
		{name: "stale-selection-omits-update", drain: true, run: func(t *testing.T, f *ownerMoveMarkerFixture) {
			snapshot, ok := f.runtime.CombatTargetSnapshot("MoveUpdateOwner")
			if !ok {
				t.Fatal("missing selected target")
			}
			f.runtime.sharedWorld.ClearSessionCombatTarget(snapshot.SubjectEntityID)
			if out := f.sync(t, 1150, 2150); len(out) == 0 {
				t.Fatal("SYNC_POSITION must still be accepted")
			}
			assertOwnerMoveMarkerTags(t, "queued after SYNC_POSITION", flushServerFrames(t, f.flow), nil, "")
		}},
		{name: "rejected-persistence-omits-update-then-recovers", drain: true, run: func(t *testing.T, f *ownerMoveMarkerFixture) {
			f.accounts.failSaveLogin = ownerMoveUpdateLogin
			if out := f.sync(t, 1150, 2150); len(out) != 0 {
				t.Fatalf("failed position persistence must reject SYNC_POSITION, got %d frames", len(out))
			}
			assertOwnerMoveMarkerTags(t, "queued after rejected SYNC_POSITION", flushServerFrames(t, f.flow), nil, "")
			f.accounts.failSaveLogin = ""
			f.sync(t, 1150, 2150)
			assertOwnerMoveMarkerTags(t, "queued after accepted SYNC_POSITION", flushServerFrames(t, f.flow), []string{fmt.Sprintf("update:%d@1200,2200", f.vid)}, "")
		}},
		{name: "foreign-vid-element-is-rejected-without-update", drain: true, run: func(t *testing.T, f *ownerMoveMarkerFixture) {
			if out := f.syncFor(t, f.ownerVID+999, 1150, 2150); len(out) != 0 {
				t.Fatalf("SYNC_POSITION without an owner element must be rejected, got %d frames", len(out))
			}
			assertOwnerMoveMarkerTags(t, "queued after rejected SYNC_POSITION", flushServerFrames(t, f.flow), nil, "")
		}},
		{name: "unselected-owner-omits-update", unselected: true, run: func(t *testing.T, f *ownerMoveMarkerFixture) {
			f.sync(t, 1150, 2150)
			assertOwnerMoveMarkerTags(t, "queued after SYNC_POSITION", flushServerFrames(t, f.flow), nil, "")
		}},
		{name: "explicit-clear-omits-update", drain: true, run: func(t *testing.T, f *ownerMoveMarkerFixture) {
			f.clearTarget(t)
			assertOwnerMoveMarkerTags(t, "queued after clear", flushServerFrames(t, f.flow), []string{"delete"}, "")
			f.sync(t, 1150, 2150)
			assertOwnerMoveMarkerTags(t, "queued after SYNC_POSITION", flushServerFrames(t, f.flow), nil, "")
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

func TestOwnerSyncMarkerlessSelectionOmitsTargetUpdate(t *testing.T) {
	f := newOwnerMoveMarkerFixture(t, "ActorNameExactlyThirtyThreeBytes!", false)
	f.selectTarget(t)
	assertOwnerMoveMarkerTags(t, "queued after unencodable select", flushServerFrames(t, f.flow), nil, "")
	f.sync(t, 1150, 2150)
	assertOwnerMoveMarkerTags(t, "queued after SYNC_POSITION", flushServerFrames(t, f.flow), nil, "")
	f.assertStillSelected(t)
}

func TestOwnerSyncLossKeepsClearDeleteWithoutUpdate(t *testing.T) {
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
			f.sync(t, 1700, 2800)
			assertOwnerMoveMarkerTags(t, "queued after losing SYNC_POSITION", flushServerFrames(t, f.flow), want, "delete")
			f.sync(t, 1150, 2150)
			assertOwnerMoveMarkerTags(t, "queued after later SYNC_POSITION", flushServerFrames(t, f.flow), nil, "")
			assertOwnerMoveMarkerTags(t, "peer", flushServerFrames(t, f.peerFlow), nil, "")
		})
	}
}

func TestOwnerSyncAtHPFloorIsRejectedWithoutTargetUpdate(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("SyncUpdateFloor", 0x010304C1, 0x020404C1, 1100, 2100, 0, 101, 201)
	owner.Points[bootstrapPlayerPointValueIndex] = 1
	issuePeerTicket(t, store, "owner-sync-floor", 0xA4A4A4C1, owner)
	if err := accounts.Save(accountstore.Account{Login: "owner-sync-floor", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed floor account: %v", err)
	}
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts,
		staticstore.NewFileStore(t.TempDir()+"/static-actors.json"), interactionstore.NewFileStore(t.TempDir()+"/interaction-definitions.json"))
	if err != nil {
		t.Fatalf("new floor runtime: %v", err)
	}
	currentTime := time.Unix(1700000800, 0)
	runtime.now = func() time.Time { return currentTime }
	if _, err := runtime.ImportContentBundle(contentbundle.Bundle{SpawnGroups: []contentbundle.SpawnGroup{{
		Ref:           "practice.owner_sync_floor",
		Name:          "OwnerSyncFloorMob",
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
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "owner-sync-floor", 0xA4A4A4C1)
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
	dead, ok := runtime.sharedWorld.playerCharacterByName("SyncUpdateFloor")
	runtime.sharedWorld.mu.Unlock()
	if !ok || !characterAtBootstrapHPFloor(dead) {
		t.Fatalf("expected owner at the HP floor: ok=%v points=%v", ok, dead.Points)
	}
	raw := movep.EncodeSyncPosition(movep.SyncPositionPacket{Elements: []movep.SyncPositionElement{{VID: owner.VID, X: 1150, Y: 2150}}})
	out, err := flow.HandleClientFrame(decodeSingleFrame(t, raw))
	if err != nil || len(out) != 0 {
		t.Fatalf("zero-HP owner SYNC_POSITION must stay rejected: frames=%d err=%v", len(out), err)
	}
	assertOwnerMoveMarkerTags(t, "queued after zero-HP SYNC_POSITION", flushServerFrames(t, flow), nil, "")
}
