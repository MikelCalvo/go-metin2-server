package minimal

import (
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/contentbundle"
	"github.com/MikelCalvo/go-metin2-server/internal/interactionstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	combatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/combat"
	movep "github.com/MikelCalvo/go-metin2-server/internal/proto/move"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/staticstore"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

func TestReturnStepMarkerDeleteCases(t *testing.T) {
	for _, tc := range []struct {
		name, actorName, state string
		pending                bool
	}{
		{"pending", "ReturnMarkerMob", "live", true},
		{"drained", "ReturnMarkerMob", "live", false},
		{"unmarked", "ActorNameExactlyThirtyThreeBytes!", "live", false},
		{"dead-owner", "ReturnMarkerMob", "dead", false},
		{"disconnected", "ReturnMarkerMob", "disconnected", false},
		{"detached-session", "ReturnMarkerMob", "detached", false},
		{"failed-save", "ReturnMarkerMob", "failed", false},
		{"noop", "ReturnMarkerMob", "noop", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := loginticket.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("StepMarkerOwner", 0x01030201, 0x02040201, 1700, 2800, 0, 101, 201)
			peer := peerVisibilityCharacter("StepMarkerPeer", 0x01030202, 0x02040202, 1720, 2800, 0, 102, 202)
			bystander := peerVisibilityCharacter("StepMarkerBystander", 0x01030203, 0x02040203, 1740, 2800, 0, 103, 203)
			owner.MapIndex, peer.MapIndex, bystander.MapIndex = 42, 42, 42
			issuePeerTicket(t, store, "step-marker-owner", 0xA1010101, owner)
			issuePeerTicket(t, store, "step-marker-peer", 0xA2020202, peer)
			issuePeerTicket(t, store, "step-marker-bystander", 0xA3030303, bystander)
			runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil, staticstore.NewMemoryStore(), interactionstore.NewMemoryStore())
			if err != nil {
				t.Fatal(err)
			}
			_, err = runtime.ImportContentBundle(contentbundle.Bundle{SpawnGroups: []contentbundle.SpawnGroup{{Ref: "practice.step_marker", Name: tc.actorName, MapIndex: 42, X: 1700, Y: 2800, RaceNum: 20350, CombatProfile: string(worldruntime.StaticActorCombatProfilePracticeMob)}}})
			if err != nil {
				t.Fatal(err)
			}
			group, ok := runtime.SpawnGroupByRef("practice.step_marker")
			if !ok {
				t.Fatal("missing actor")
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "step-marker-owner", 0xA1010101)
			defer closeSessionFlow(t, flow)
			peerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "step-marker-peer", 0xA2020202)
			defer closeSessionFlow(t, peerFlow)
			bystanderFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "step-marker-bystander", 0xA3030303)
			defer closeSessionFlow(t, bystanderFlow)
			flushServerFrames(t, flow)
			flushServerFrames(t, peerFlow)
			flushServerFrames(t, bystanderFlow)
			vid := uint32(group.EntityID)
			selected, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: vid})))
			if err != nil || len(selected) != 1 {
				t.Fatalf("select: %d %v", len(selected), err)
			}
			peerSelected := tc.state == "live" && len(tc.actorName) <= 32
			if peerSelected {
				// Model engagement release while preserving the first accepted selection;
				// proximity aggro otherwise rejects a second selector in this fixture.
				runtime.sharedWorld.mu.Lock()
				delete(runtime.sharedWorld.staticActorCombatEngagedBy, group.EntityID)
				delete(runtime.sharedWorld.proximityEngagedBy, group.EntityID)
				runtime.sharedWorld.mu.Unlock()
				selected, err = peerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: vid})))
				if err != nil || len(selected) != 1 {
					t.Fatalf("peer select: %d %v", len(selected), err)
				}
			}
			if !tc.pending {
				flushServerFrames(t, flow)
				flushServerFrames(t, peerFlow)
			}
			if tc.state == "dead" {
				entity, ok := runtime.sharedWorld.playerEntityByName("StepMarkerOwner")
				if !ok {
					t.Fatal("owner missing")
				}
				owner.Points[bootstrapPlayerPointValueIndex] = 0
				runtime.sharedWorld.UpdateCharacter(entity.Entity.ID, owner)
			}
			if tc.state == "disconnected" {
				entity, ok := runtime.sharedWorld.playerEntityByName("StepMarkerOwner")
				if !ok {
					t.Fatal("owner missing")
				}
				runtime.sharedWorld.Leave(entity.Entity.ID)
				runtime.sharedWorld.mu.Lock()
				_, selected := runtime.sharedWorld.sessionCombatTargets[entity.Entity.ID]
				_, marked := runtime.sharedWorld.sessionCombatMarkers[entity.Entity.ID]
				_, connected := runtime.sharedWorld.sessionEntryLocked(entity.Entity.ID)
				runtime.sharedWorld.mu.Unlock()
				if selected || marked || connected {
					t.Fatalf("Leave retained selection=%v marker=%v session=%v", selected, marked, connected)
				}
				flushServerFrames(t, flow)
				flushServerFrames(t, peerFlow)
				flushServerFrames(t, bystanderFlow)
			}
			if tc.state == "detached" {
				// Simulated stale selector; normal Leave removes selection and marker atomically.
				entity, ok := runtime.sharedWorld.playerEntityByName("StepMarkerOwner")
				if !ok {
					t.Fatal("owner missing")
				}
				runtime.sharedWorld.mu.Lock()
				_, removed := runtime.sharedWorld.sessionDirectory.Remove(entity.Entity.ID)
				runtime.sharedWorld.mu.Unlock()
				if !removed {
					t.Fatal("session not removed")
				}
			}
			if tc.state != "noop" {
				runtime.sharedWorld.mu.Lock()
				actor, ok := runtime.sharedWorld.entities.StaticActor(group.EntityID)
				if !ok {
					runtime.sharedWorld.mu.Unlock()
					t.Fatal("missing actor")
				}
				actor.Position = worldruntime.NewPosition(42, 2302, 2800)
				_, ok = runtime.sharedWorld.entities.UpdateStaticActor(actor)
				runtime.sharedWorld.mu.Unlock()
				if !ok {
					t.Fatal("drift")
				}
			}
			if tc.state == "failed" {
				runtime.staticStore = &failingStaticActorStore{}
			}
			_, ok = runtime.StepSpawnGroupReturnHome(group.EntityID, 100)
			if ok == (tc.state == "failed") {
				t.Fatalf("step success=%v", ok)
			}
			frames := flushServerFrames(t, flow)
			if tc.state == "failed" || tc.state == "noop" || tc.state == "disconnected" || tc.state == "detached" {
				if len(frames) != 0 {
					t.Fatalf("unexpected frames: %d", len(frames))
				}
				if tc.state == "failed" || tc.state == "noop" {
					entity, found := runtime.sharedWorld.playerEntityByName("StepMarkerOwner")
					if !found {
						t.Fatal("owner missing after unsuccessful step")
					}
					runtime.sharedWorld.mu.Lock()
					selected := runtime.sharedWorld.sessionCombatTargets[entity.Entity.ID]
					marker := runtime.sharedWorld.sessionCombatMarkers[entity.Entity.ID]
					runtime.sharedWorld.mu.Unlock()
					if selected != vid || marker != vid {
						t.Fatalf("unsuccessful step changed selection=%d marker=%d, want %d", selected, marker, vid)
					}
					if n := len(flushServerFrames(t, peerFlow)); n != 0 {
						t.Fatalf("peer frames: %d", n)
					}
					if n := len(flushServerFrames(t, bystanderFlow)); n != 0 {
						t.Fatalf("bystander frames: %d", n)
					}
				}
				if tc.state == "detached" {
					entity, _ := runtime.sharedWorld.playerEntityByName("StepMarkerOwner")
					runtime.sharedWorld.mu.Lock()
					_, selected := runtime.sharedWorld.sessionCombatTargets[entity.Entity.ID]
					_, marked := runtime.sharedWorld.sessionCombatMarkers[entity.Entity.ID]
					runtime.sharedWorld.mu.Unlock()
					if selected || marked {
						t.Fatalf("detached owner retained selection=%v marker=%v", selected, marked)
					}
				}
				return
			}
			i := 0
			if tc.pending {
				if len(frames) == 0 {
					t.Fatal("missing pending create")
				}
				p, err := combatproto.DecodeServerTargetCreateNew(decodeSingleFrame(t, frames[0]))
				if err != nil || p.ID != int32(vid) {
					t.Fatalf("create=%+v %v", p, err)
				}
				i++
			}
			if tc.state != "dead" {
				if len(frames) < i+2 {
					t.Fatalf("missing movement: %d", len(frames))
				}
				if _, err := movep.DecodeMoveAck(decodeSingleFrame(t, frames[i])); err != nil {
					t.Fatal(err)
				}
				i++
				if _, err := worldproto.DecodeChangeSpeed(decodeSingleFrame(t, frames[i])); err != nil {
					t.Fatal(err)
				}
				i++
			}
			if len(frames) <= i {
				t.Fatalf("missing clear: %d", len(frames))
			}
			clear, err := combatproto.DecodeServerTarget(decodeSingleFrame(t, frames[i]))
			if err != nil || clear.TargetVID != 0 || clear.HPPercent != 0 {
				t.Fatalf("clear=%+v %v", clear, err)
			}
			i++
			if tc.state == "live" && len(tc.actorName) <= 32 {
				assertSelfOnlyTargetDelete(t, frames[i:], int32(vid))
			} else if len(frames) != i {
				t.Fatalf("unexpected marker: %d", len(frames)-i)
			}
			assertMoveSpeed := func(label string, frames [][]byte) {
				t.Helper()
				if len(frames) != 2 {
					t.Fatalf("%s: expected only move and speed, got %d", label, len(frames))
				}
				if _, err := movep.DecodeMoveAck(decodeSingleFrame(t, frames[0])); err != nil {
					t.Fatal(err)
				}
				if _, err := worldproto.DecodeChangeSpeed(decodeSingleFrame(t, frames[1])); err != nil {
					t.Fatal(err)
				}
			}
			peerFrames := flushServerFrames(t, peerFlow)
			if peerSelected {
				j := 0
				if tc.pending {
					if len(peerFrames) == 0 {
						t.Fatal("peer missing create")
					}
					p, err := combatproto.DecodeServerTargetCreateNew(decodeSingleFrame(t, peerFrames[0]))
					if err != nil || p.ID != int32(vid) {
						t.Fatalf("peer create=%+v %v", p, err)
					}
					j++
				}
				if len(peerFrames) != j+4 {
					t.Fatalf("peer frames=%d", len(peerFrames))
				}
				assertMoveSpeed("peer", peerFrames[j:j+2])
				clear, err := combatproto.DecodeServerTarget(decodeSingleFrame(t, peerFrames[j+2]))
				if err != nil || clear.TargetVID != 0 || clear.HPPercent != 0 {
					t.Fatalf("peer clear=%+v %v", clear, err)
				}
				assertSelfOnlyTargetDelete(t, peerFrames[j+3:], int32(vid))
			} else {
				assertMoveSpeed("peer", peerFrames)
			}
			assertMoveSpeed("bystander", flushServerFrames(t, bystanderFlow))
			if _, ok := runtime.StepSpawnGroupReturnHome(group.EntityID, 100); !ok {
				t.Fatal("repeat step")
			}
			if tc.state == "dead" {
				if n := len(flushServerFrames(t, flow)); n != 0 {
					t.Fatalf("dead owner repeat frames: %d", n)
				}
			} else {
				assertMoveSpeed("owner repeat", flushServerFrames(t, flow))
			}
			assertMoveSpeed("peer repeat", flushServerFrames(t, peerFlow))
			assertMoveSpeed("bystander repeat", flushServerFrames(t, bystanderFlow))
		})
	}
}

// One successful same-map return-step MOVE must also queue one retained-viewer
// CHANGE_SPEED for the actor VID using the already-owned CHARACTER_ADD /
// CHARACTER_UPDATE default moving_speed. This does not invent a sit/walk
// table, buff, authored chase-speed formula, homeward CHANGE_SPEED,
// operator-position CHANGE_SPEED, or cross-map MOVE/WARP. Zero-HP viewers
// stay skipped.
func TestGameRuntimeFlushServerFramesEmitsChangeSpeedOnDueSpawnGroupReturnStep(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	viewer := peerVisibilityCharacter("ReturnSpeedViewer", 0x01030701, 0x02040701, 2301, 2800, 0, 101, 201)
	viewer.MapIndex = 42
	viewer.Points[bootstrapPlayerPointValueIndex] = 50
	deadViewer := peerVisibilityCharacter("ReturnSpeedDead", 0x01030702, 0x02040702, 2250, 2800, 0, 102, 202)
	deadViewer.MapIndex = 42
	deadViewer.Points[bootstrapPlayerPointValueIndex] = 0
	issuePeerTicket(t, store, "return-speed-viewer", 0xe3e3e3e1, viewer)
	issuePeerTicket(t, store, "return-speed-dead", 0xe3e3e3e2, deadViewer)
	staticActorStore := staticstore.NewMemoryStore()
	currentTime := time.Unix(1700005300, 0)

	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(
		config.Service{
			LegacyAddr:           ":13000",
			PublicAddr:           "127.0.0.1",
			VisibilityMode:       "radius",
			VisibilityRadius:     400,
			VisibilitySectorSize: 200,
		},
		store,
		nil,
		staticActorStore,
		interactionstore.NewMemoryStore(),
	)
	if err != nil {
		t.Fatalf("new game runtime for return-step CHANGE_SPEED: %v", err)
	}
	runtime.now = func() time.Time { return currentTime }
	_, err = runtime.ImportContentBundle(contentbundle.Bundle{SpawnGroups: []contentbundle.SpawnGroup{{
		Ref:           "practice.return_change_speed",
		Name:          "ReturnSpeedMob",
		MapIndex:      42,
		X:             1700,
		Y:             2800,
		RaceNum:       20350,
		CombatProfile: string(worldruntime.StaticActorCombatProfilePracticeMob),
	}}})
	if err != nil {
		t.Fatalf("import return-step CHANGE_SPEED spawn-group bundle: %v", err)
	}
	group, ok := runtime.SpawnGroupByRef("practice.return_change_speed")
	if !ok {
		t.Fatal("expected return-step CHANGE_SPEED spawn group to resolve by ref")
	}
	targetVID := uint32(group.EntityID)

	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "return-speed-viewer", 0xe3e3e3e1)
	defer closeSessionFlow(t, flow)
	deadFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "return-speed-dead", 0xe3e3e3e2)
	defer closeSessionFlow(t, deadFlow)
	flushServerFrames(t, flow)
	flushServerFrames(t, deadFlow)

	if _, ok := runtime.UpdateStaticActor(group.EntityID, "ReturnSpeedMob", 42, 2301, 2800, 20350); !ok {
		t.Fatal("expected same-map return_required displace to succeed")
	}
	_ = flushServerFrames(t, flow)
	_ = flushServerFrames(t, deadFlow)
	if pending, ok := runtime.SpawnGroupReturnStep(group.EntityID); !ok || pending.EntityID != group.EntityID {
		t.Fatalf("expected return_required displace to arm return-step before CHANGE_SPEED, ok=%v snapshot=%+v", ok, pending)
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no return-step CHANGE_SPEED before the 1s deadline, got %d frames", len(queued))
	}

	currentTime = currentTime.Add(bootstrapSpawnGroupReturnStepDelay)
	queued := flushServerFrames(t, flow)
	if len(queued) < 2 {
		t.Fatalf("expected due return-step to queue retained viewer MOVE plus CHANGE_SPEED, got %d frames", len(queued))
	}
	moveAck, err := movep.DecodeMoveAck(decodeSingleFrame(t, queued[0]))
	if err != nil {
		t.Fatalf("expected retained return-step viewer to receive MOVE first, decode err=%v", err)
	}
	if moveAck.VID != targetVID || moveAck.X != 2201 || moveAck.Y != 2800 || moveAck.Duration == 0 {
		t.Fatalf("expected return-step MOVE replication at planned -100 toward home, got %+v", moveAck)
	}
	speed, err := worldproto.DecodeChangeSpeed(decodeSingleFrame(t, queued[1]))
	if err != nil {
		t.Fatalf("expected return-step CHANGE_SPEED companion immediately after MOVE, decode err=%v", err)
	}
	if speed.VID != targetVID || speed.MovingSpeed != worldproto.BootstrapCharacterMovingSpeed {
		t.Fatalf("unexpected return-step CHANGE_SPEED: %+v want vid=%d moving_speed=%d", speed, targetVID, worldproto.BootstrapCharacterMovingSpeed)
	}
	for _, raw := range queued[2:] {
		if extraSpeed, err := worldproto.DecodeChangeSpeed(decodeSingleFrame(t, raw)); err == nil && extraSpeed.VID == targetVID {
			t.Fatalf("expected exactly one return-step CHANGE_SPEED companion, got extra %+v among %d frames", extraSpeed, len(queued))
		}
		if deleted, err := worldproto.DecodeCharacterDeleteNotice(decodeSingleFrame(t, raw)); err == nil && deleted.VID == targetVID {
			t.Fatalf("expected return-step CHANGE_SPEED fanout not to emit retained-viewer CHARACTER_DEL, got %+v", deleted)
		}
		if add, err := worldproto.DecodeCharacterAdd(decodeSingleFrame(t, raw)); err == nil && add.VID == targetVID {
			t.Fatalf("expected return-step CHANGE_SPEED fanout not to emit retained-viewer CHARACTER_ADD, got %+v", add)
		}
		if target, err := combatproto.DecodeServerTarget(decodeSingleFrame(t, raw)); err == nil && target.TargetVID == targetVID {
			t.Fatalf("expected return-step CHANGE_SPEED not to invent selected combat target, got %+v", target)
		}
	}

	deadQueued := flushServerFrames(t, deadFlow)
	for _, raw := range deadQueued {
		if speed, err := worldproto.DecodeChangeSpeed(decodeSingleFrame(t, raw)); err == nil && speed.VID == targetVID {
			t.Fatalf("expected zero-HP viewer to stay skipped for return-step CHANGE_SPEED, got %+v", speed)
		}
		if move, err := movep.DecodeMoveAck(decodeSingleFrame(t, raw)); err == nil && move.VID == targetVID {
			t.Fatalf("expected zero-HP viewer to stay skipped for return-step MOVE, got %+v", move)
		}
	}

	stepped, ok := runtime.SpawnGroup(group.EntityID)
	if !ok || stepped.X != 2201 || stepped.Y != 2800 || stepped.Dead || stepped.SpawnLeash == nil || stepped.SpawnLeash.Status != worldruntime.SpawnLeashStatusReturnRequired {
		t.Fatalf("expected return-step CHANGE_SPEED to leave the actor one step closer and still return_required, ok=%v snapshot=%+v", ok, stepped)
	}
	viewerEntity, ok := runtime.sharedWorld.playerEntityByName("ReturnSpeedViewer")
	if !ok {
		t.Fatal("expected return-step CHANGE_SPEED viewer entity to remain registered")
	}
	if runtime.sharedWorld.StaticActorCombatEngagedBySubject(group.EntityID, viewerEntity.Entity.ID) {
		t.Fatalf("expected return-step CHANGE_SPEED to keep entity %d unengaged", group.EntityID)
	}
}
