package minimal

import (
	"fmt"
	"sync"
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

func TestTransferMarkerDelete(t *testing.T) {
	for _, tc := range []struct {
		name, mode                string
		pending, markerless, fail bool
	}{
		{name: "move", mode: "move"},
		{name: "sync-pending-create", mode: "sync", pending: true},
		{name: "markerless", mode: "move", markerless: true},
		{name: "failed-save", mode: "move", fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := loginticket.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("TransferMarkerOwner", 0x010303A1, 0x020403A1, 1100, 2100, 0, 101, 201)
			peer := peerVisibilityCharacter("TransferMarkerPeer", 0x010303A2, 0x020403A2, 1120, 2100, 0, 102, 202)
			issuePeerTicket(t, store, "transfer-marker-owner", 0xA3A3A3A1, owner)
			issuePeerTicket(t, store, "transfer-marker-peer", 0xA3A3A3A2, peer)
			var accounts accountstore.Store
			if tc.fail {
				accounts = newPreloadedFailingAccountStore(accountstore.Account{Login: "transfer-marker-owner", Empire: owner.Empire, Characters: []loginticket.Character{owner}}, accountstore.Account{Login: "transfer-marker-peer", Empire: peer.Empire, Characters: []loginticket.Character{peer}})
			}
			runtime, err := newGameRuntimeWithAccountStoreAndTransferTriggers(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts, []bootstrapTransferTrigger{{SourceMapIndex: bootstrapMapIndex, SourceX: 1500, SourceY: 2600, TargetMapIndex: 42, TargetX: 1700, TargetY: 2800}})
			if err != nil {
				t.Fatal(err)
			}
			name := "TransferMarkerDummy"
			if tc.markerless {
				name = "ActorNameExactlyThirtyThreeBytes!"
			}
			actor, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, name, bootstrapMapIndex, 1200, 2200, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
			if !ok {
				t.Fatal("register actor")
			}
			vid := uint32(actor.EntityID)
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "transfer-marker-owner", 0xA3A3A3A1)
			defer closeSessionFlow(t, flow)
			peerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "transfer-marker-peer", 0xA3A3A3A2)
			defer closeSessionFlow(t, peerFlow)
			flushServerFrames(t, flow)
			flushServerFrames(t, peerFlow)
			out, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: vid})))
			if err != nil || len(out) != 1 {
				t.Fatalf("select: %d %v", len(out), err)
			}
			if !tc.pending {
				frames := flushServerFrames(t, flow)
				if tc.markerless {
					if len(frames) != 0 {
						t.Fatalf("markerless create: %d", len(frames))
					}
				} else {
					if len(frames) != 1 {
						t.Fatalf("create count: %d", len(frames))
					}
					p, err := combatproto.DecodeServerTargetCreateNew(decodeSingleFrame(t, frames[0]))
					if err != nil || p.ID != int32(vid) {
						t.Fatalf("create: %+v %v", p, err)
					}
				}
			}
			var raw []byte
			if tc.mode == "sync" {
				raw = movep.EncodeSyncPosition(movep.SyncPositionPacket{Elements: []movep.SyncPositionElement{{VID: owner.VID, X: 1500, Y: 2600}}})
			} else {
				raw = movep.EncodeMove(movep.MovePacket{Func: 1, X: 1500, Y: 2600})
			}
			out, err = flow.HandleClientFrame(decodeSingleFrame(t, raw))
			if err != nil {
				t.Fatal(err)
			}
			if tc.fail {
				if len(out) != 0 {
					t.Fatalf("failed transfer replied: %d", len(out))
				}
			} else {
				assertSelfWarpClosesTransfer(t, out, 1700, 2800)
				clearCount := 0
				for _, frame := range out {
					p, e := combatproto.DecodeServerTarget(decodeSingleFrame(t, frame))
					if e == nil {
						if p.TargetVID != 0 || p.HPPercent != 0 {
							t.Fatalf("bad origin clear: %+v", p)
						}
						clearCount++
					}
					if _, e := combatproto.DecodeServerTargetDelete(decodeSingleFrame(t, frame)); e == nil {
						t.Fatal("delete in transfer reply, not pending path")
					}
				}
				if clearCount != 1 {
					t.Fatalf("origin clear count: %d", clearCount)
				}
			}
			queued := flushServerFrames(t, flow)
			if tc.pending {
				if len(queued) == 0 {
					t.Fatal("missing pending create")
				}
				p, e := combatproto.DecodeServerTargetCreateNew(decodeSingleFrame(t, queued[0]))
				if e != nil || p.ID != int32(vid) {
					t.Fatalf("pending create: %+v %v", p, e)
				}
				queued = queued[1:]
			}
			if tc.fail || tc.markerless {
				if len(queued) != 0 {
					t.Fatalf("unexpected delete: %d frames", len(queued))
				}
			} else {
				assertSelfOnlyTargetDelete(t, queued, int32(vid))
			}
			for _, frame := range flushServerFrames(t, peerFlow) {
				if p, e := combatproto.DecodeServerTargetDelete(decodeSingleFrame(t, frame)); e == nil {
					t.Fatalf("peer delete: %+v", p)
				}
			}
			if !tc.fail {
				out, err = flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{})))
				if err != nil || len(out) != 0 || len(flushServerFrames(t, flow)) != 0 {
					t.Fatalf("repeat clear: %d %v", len(out), err)
				}
			}
		})
	}
}

func TestReturnHomeMarkerDeletePendingMarkerlessAndRepeated(t *testing.T) {
	for _, tc := range []struct {
		name      string
		actorName string
		marker    bool
	}{
		{"pending", "ReturnMarkerMob", true},
		{"markerless", "ActorNameExactlyThirtyThreeBytes!", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := loginticket.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("ReturnMarkerOwner", 0x01030201, 0x02040201, 1700, 2800, 0, 101, 201)
			peer := peerVisibilityCharacter("ReturnMarkerPeer", 0x01030202, 0x02040202, 1720, 2800, 0, 102, 202)
			owner.MapIndex, peer.MapIndex = 42, 42
			issuePeerTicket(t, store, "return-marker-owner", 0xA1010101, owner)
			issuePeerTicket(t, store, "return-marker-peer", 0xA2020202, peer)
			runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil, staticstore.NewFileStore(t.TempDir()+"/actors.json"), interactionstore.NewFileStore(t.TempDir()+"/interactions.json"))
			if err != nil {
				t.Fatal(err)
			}
			_, err = runtime.ImportContentBundle(contentbundle.Bundle{SpawnGroups: []contentbundle.SpawnGroup{{Ref: "practice.return_marker", Name: tc.actorName, MapIndex: 42, X: 1700, Y: 2800, RaceNum: 20350, CombatProfile: string(worldruntime.StaticActorCombatProfilePracticeMob)}}})
			if err != nil {
				t.Fatal(err)
			}
			group, ok := runtime.SpawnGroupByRef("practice.return_marker")
			if !ok {
				t.Fatal("missing actor")
			}
			ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "return-marker-owner", 0xA1010101)
			defer closeSessionFlow(t, ownerFlow)
			peerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "return-marker-peer", 0xA2020202)
			defer closeSessionFlow(t, peerFlow)
			flushServerFrames(t, ownerFlow)
			flushServerFrames(t, peerFlow)
			vid := uint32(group.EntityID)
			selected, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: vid})))
			if err != nil || len(selected) != 1 {
				t.Fatalf("selection: %d %v", len(selected), err)
			}
			if _, ok := runtime.ReturnSpawnGroupHome(group.EntityID); !ok {
				t.Fatal("return failed")
			}
			frames := flushServerFrames(t, ownerFlow)
			index := 0
			if tc.marker {
				if len(frames) != 3 {
					t.Fatalf("expected pending create, clear, delete: %d", len(frames))
				}
				created, err := combatproto.DecodeServerTargetCreateNew(decodeSingleFrame(t, frames[0]))
				if err != nil || created.ID != int32(vid) {
					t.Fatalf("create: %+v %v", created, err)
				}
				index++
			} else if len(frames) != 1 {
				t.Fatalf("markerless clear: %d", len(frames))
			}
			clear, err := combatproto.DecodeServerTarget(decodeSingleFrame(t, frames[index]))
			if err != nil || clear.TargetVID != 0 || clear.HPPercent != 0 {
				t.Fatalf("clear: %+v %v", clear, err)
			}
			if tc.marker {
				assertSelfOnlyTargetDelete(t, frames[index+1:], int32(vid))
			}
			if frames := flushServerFrames(t, peerFlow); len(frames) != 0 {
				t.Fatalf("nonselector got %d frames", len(frames))
			}
			if _, ok := runtime.ReturnSpawnGroupHome(group.EntityID); !ok {
				t.Fatal("repeat return failed")
			}
			if frames := flushServerFrames(t, ownerFlow); len(frames) != 0 {
				t.Fatalf("repeat return got %d frames", len(frames))
			}
			if _, ok := runtime.ReturnSpawnGroupHome(0); ok {
				t.Fatal("invalid return succeeded")
			}
			if frames := flushServerFrames(t, ownerFlow); len(frames) != 0 {
				t.Fatalf("failed return got %d frames", len(frames))
			}
		})
	}
}

func TestGameSessionFlowAcceptedNonZeroTargetQueuesSelfOnlyTargetCreateNew(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("MarkerOwner", 0x010301A1, 0x020401A1, 1100, 2100, 0, 101, 201)
	peer := peerVisibilityCharacter("MarkerPeer", 0x010301A2, 0x020401A2, 1120, 2100, 0, 102, 202)
	issuePeerTicket(t, store, "marker-owner", 0xA1A1A1A1, owner)
	issuePeerTicket(t, store, "marker-peer", 0xA2A2A2A2, peer)

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
	if err != nil {
		t.Fatalf("unexpected target-marker runtime error: %v", err)
	}
	const dummyName = "MarkerPresentationDummy"
	actor, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, dummyName, bootstrapMapIndex, 1200, 2200, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
	if !ok {
		t.Fatal("expected target-marker presentation dummy registration to succeed")
	}
	targetVID := uint32(actor.EntityID)

	ownerFlow, ownerEnter := enterGameWithLoginTicket(t, runtime.SessionFactory(), "marker-owner", 0xA1A1A1A1)
	defer closeSessionFlow(t, ownerFlow)
	if len(ownerEnter) != 8 {
		t.Fatalf("expected owner bootstrap frames with visible training dummy, got %d", len(ownerEnter))
	}
	peerFlow, peerEnter := enterGameWithLoginTicket(t, runtime.SessionFactory(), "marker-peer", 0xA2A2A2A2)
	defer closeSessionFlow(t, peerFlow)
	if len(peerEnter) != 11 {
		t.Fatalf("expected peer bootstrap frames with owner and visible training dummy, got %d", len(peerEnter))
	}
	flushServerFrames(t, ownerFlow)
	flushServerFrames(t, peerFlow)

	rejected, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: targetVID + 1})))
	if err != nil {
		t.Fatalf("unexpected rejected target-selection error before marker presentation: %v", err)
	}
	if len(rejected) != 0 {
		t.Fatalf("expected rejected TARGET to keep no HP-ack frames, got %d", len(rejected))
	}
	drainAcceptedTargetCreateNewIfQueued(t, ownerFlow)
	if queued := flushServerFrames(t, ownerFlow); len(queued) != 0 {
		t.Fatalf("expected rejected TARGET to queue no TARGET_CREATE_NEW, got %d", len(queued))
	}

	clearOut, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: 0})))
	if err != nil {
		t.Fatalf("unexpected client clear-target before marker presentation: %v", err)
	}
	if len(clearOut) != 0 {
		t.Fatalf("expected silent TARGET(0) to keep no echo frames, got %d", len(clearOut))
	}
	drainAcceptedTargetCreateNewIfQueued(t, ownerFlow)
	if queued := flushServerFrames(t, ownerFlow); len(queued) != 0 {
		t.Fatalf("expected silent TARGET(0) to queue no TARGET_CREATE_NEW, got %d", len(queued))
	}

	selectOut, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: targetVID})))
	if err != nil {
		t.Fatalf("unexpected target selection error before marker presentation: %v", err)
	}
	if len(selectOut) != 1 {
		t.Fatalf("expected 1 TARGET HP-ack frame on accepted selection, got %d", len(selectOut))
	}
	ack, err := combatproto.DecodeServerTarget(decodeSingleFrame(t, selectOut[0]))
	if err != nil {
		t.Fatalf("decode TARGET HP ack before marker presentation: %v", err)
	}
	if ack.TargetVID != targetVID || ack.HPPercent != 100 {
		t.Fatalf("expected TARGET HP ack to keep current dummy HP, got %+v", ack)
	}
	flushSelfOnlyTargetCreateNew(t, ownerFlow, dummyName, targetVID)
	if queued := flushServerFrames(t, peerFlow); len(queued) != 0 {
		t.Fatalf("expected visible peer to receive no TARGET_CREATE_NEW, got %d", len(queued))
	}

	repeatSelect, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: targetVID})))
	if err != nil {
		t.Fatalf("unexpected repeat target selection error: %v", err)
	}
	if len(repeatSelect) != 1 {
		t.Fatalf("expected repeat accepted TARGET to keep one HP-ack frame, got %d", len(repeatSelect))
	}
	flushSelfOnlyTargetCreateNew(t, ownerFlow, dummyName, targetVID)

	attackOut, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientAttack(combatproto.ClientAttackPacket{AttackType: combatproto.ClientAttackTypeNormal, TargetVID: targetVID})))
	if err != nil {
		t.Fatalf("unexpected attack error after marker presentation: %v", err)
	}
	if len(attackOut) != 2 {
		t.Fatalf("expected first normal attack after marker presentation to return target refresh plus damage-info, got %d", len(attackOut))
	}
	refresh, err := combatproto.DecodeServerTarget(decodeSingleFrame(t, attackOut[0]))
	if err != nil {
		t.Fatalf("decode target refresh after marker presentation: %v", err)
	}
	if refresh.TargetVID != targetVID || refresh.HPPercent != 90 {
		t.Fatalf("expected marker presentation not to mutate combat HP before first normal hit, got %+v", refresh)
	}
	assertDamageInfoFrame(t, attackOut[1], targetVID, int32(worldruntime.TrainingDummyBootstrapDamagePerNormalAttack), "attack after marker presentation")
	if queued := flushServerFrames(t, ownerFlow); len(queued) != 0 {
		t.Fatalf("expected ordinary standing dummy hit after marker presentation to queue no TARGET_CREATE_NEW, got %d", len(queued))
	}
	peerHitQueued := flushServerFrames(t, peerFlow)
	if len(peerHitQueued) != 1 {
		t.Fatalf("expected visible peer to receive only DAMAGE_INFO after dummy hit, got %d", len(peerHitQueued))
	}
	assertDamageInfoFrame(t, peerHitQueued[0], targetVID, int32(worldruntime.TrainingDummyBootstrapDamagePerNormalAttack), "peer hit after marker presentation")
}

func TestEngagementInvalidationTwoSelectorsSelfOnly(t *testing.T) {
	registry := newSharedWorldRegistryWithTopology(worldruntime.NewBootstrapTopology(1).WithRadiusVisibilityPolicy(400, 200))
	type participant struct {
		id      uint64
		pending *pendingServerFrames
	}
	var players []participant
	for i, name := range []string{"Attacker", "SelectorA", "SelectorB", "Unaffected"} {
		ch := peerVisibilityCharacter(name, uint32(0x01030101+i), uint32(0x02040101+i), 1100, 2100, 0, uint16(101+i), uint16(201+i))
		pending := newPendingServerFrames()
		id, _ := registry.Join(ch, pending, nil)
		players = append(players, participant{id, pending})
	}
	actor, ok := registry.registerStaticActor(0, "EngagementMob", bootstrapMapIndex, 1200, 2200, 20350, "", "", worldruntime.StaticActorCombatKindTrainingDummy, "practice.engagement_multi", worldruntime.StaticActorDeathReward{})
	if !ok {
		t.Fatal("register actor")
	}
	other, ok := registry.registerStaticActor(0, "OtherMob", bootstrapMapIndex, 1210, 2200, 20350, "", "", worldruntime.StaticActorCombatKindTrainingDummy, "practice.engagement_other", worldruntime.StaticActorDeathReward{})
	if !ok {
		t.Fatal("register other actor")
	}
	vid := uint32(actor.EntityID)
	for _, p := range players {
		p.pending.flush()
	}
	var snapshot uint64
	for i, p := range players {
		target := vid
		if i == 3 {
			target = uint32(other.EntityID)
		}
		selected, created := registry.selectCombatTarget(p.id, target, p.pending)
		if !selected.Accepted || !created {
			t.Fatalf("selection %d: %+v created=%v", i, selected, created)
		}
		if i == 0 {
			snapshot = selected.SnapshotVersion
		}
		if i != 1 {
			frames := p.pending.flush()
			if len(frames) != 1 {
				t.Fatalf("selection %d create count=%d", i, len(frames))
			}
			create, err := combatproto.DecodeServerTargetCreateNew(decodeSingleFrame(t, frames[0]))
			if err != nil || create.ID != int32(target) {
				t.Fatalf("selection %d create=%+v err=%v", i, create, err)
			}
		}
	}
	hit := registry.AttemptSelectedStaticActorAttack(players[0].id, vid, snapshot, vid)
	if !hit.Accepted || hit.Died || hit.HPPercent != 90 || hit.Damage != worldruntime.TrainingDummyBootstrapDamagePerNormalAttack {
		t.Fatalf("first hit: %+v", hit)
	}
	for i, p := range players {
		frames := p.pending.flush()
		if i == 0 || i == 3 {
			if len(frames) != 0 {
				t.Fatalf("participant %d unexpected frames=%d", i, len(frames))
			}
			continue
		}
		offset := 0
		if i == 1 {
			if len(frames) != 3 {
				t.Fatalf("pending selector expected create, clear, delete; got %d frames", len(frames))
			}
			create, err := combatproto.DecodeServerTargetCreateNew(decodeSingleFrame(t, frames[0]))
			if err != nil || create.ID != int32(vid) {
				t.Fatalf("pending create=%+v err=%v", create, err)
			}
			offset = 1
		} else if len(frames) != 2 {
			t.Fatalf("selector expected clear, delete; got %d frames", len(frames))
		}
		clear, err := combatproto.DecodeServerTarget(decodeSingleFrame(t, frames[offset]))
		if err != nil || clear.TargetVID != 0 || clear.HPPercent != 0 {
			t.Fatalf("selector %d clear=%+v err=%v", i, clear, err)
		}
		assertSelfOnlyTargetDelete(t, frames[offset+1:], int32(vid))
	}
	second := registry.AttemptSelectedStaticActorAttack(players[0].id, vid, snapshot, vid)
	if !second.Accepted {
		t.Fatalf("second hit: %+v", second)
	}
	for i, p := range players {
		if frames := p.pending.flush(); len(frames) != 0 {
			t.Fatalf("participant %d repeated invalidation frames=%d", i, len(frames))
		}
	}
}

func TestEngagementInvalidationDeletesCreatedMarker(t *testing.T) {
	for _, tc := range []struct {
		name, actorName, state string
		pending                bool
	}{
		{"created", "EngagementMob", "live", false},
		{"pending-create", "EngagementMob", "live", true},
		{"failed-encoding", "123456789012345678901234567890123", "live", false},
		{"dead", "EngagementMob", "dead", false},
		{"disconnected", "EngagementMob", "disconnected", false},
		{"unaffected", "EngagementMob", "unaffected", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			registry := newSharedWorldRegistryWithTopology(worldruntime.NewBootstrapTopology(1).WithRadiusVisibilityPolicy(400, 200))
			owner := peerVisibilityCharacter("Owner", 0x01030101, 0x02040101, 1100, 2100, 0, 101, 201)
			peer := peerVisibilityCharacter("Peer", 0x01030102, 0x02040102, 1300, 2300, 0, 102, 202)
			ownerPending, peerPending := newPendingServerFrames(), newPendingServerFrames()
			ownerID, _ := registry.Join(owner, ownerPending, nil)
			peerID, _ := registry.Join(peer, peerPending, nil)
			actor, ok := registry.registerStaticActor(0, tc.actorName, bootstrapMapIndex, 1200, 2200, 20350, "", "", worldruntime.StaticActorCombatKindTrainingDummy, "practice.engagement_marker", worldruntime.StaticActorDeathReward{})
			if !ok {
				t.Fatal("register actor")
			}
			vid := uint32(actor.EntityID)
			peerVID := vid
			if tc.state == "unaffected" {
				other, ok := registry.registerStaticActor(0, "Other", bootstrapMapIndex, 1210, 2200, 20350, "", "", worldruntime.StaticActorCombatKindTrainingDummy, "practice.other_marker", worldruntime.StaticActorDeathReward{})
				if !ok {
					t.Fatal("register other actor")
				}
				peerVID = uint32(other.EntityID)
			}
			ownerPending.flush()
			peerPending.flush()
			ownerTarget, ownerCreated := registry.selectCombatTarget(ownerID, vid, ownerPending)
			peerTarget, peerCreated := registry.selectCombatTarget(peerID, peerVID, peerPending)
			if !ownerTarget.Accepted || !peerTarget.Accepted {
				t.Fatalf("selection failed: %+v %+v", ownerTarget, peerTarget)
			}
			wantCreated := len(tc.actorName) <= 32
			if ownerCreated != wantCreated || peerCreated != (wantCreated || tc.state == "unaffected") {
				t.Fatalf("create results: owner=%v peer=%v", ownerCreated, peerCreated)
			}
			ownerPending.flush()
			if !tc.pending {
				peerPending.flush()
			}
			switch tc.state {
			case "dead":
				peer.Points[bootstrapPlayerPointValueIndex] = 0
				registry.UpdateCharacter(peerID, peer)
			case "disconnected":
				registry.Leave(peerID)
				ownerPending.flush()
				peerPending.flush()
			}
			hit := registry.AttemptSelectedStaticActorAttack(ownerID, vid, ownerTarget.SnapshotVersion, vid)
			if !hit.Accepted || hit.Died || hit.HPPercent != 90 || hit.Damage != worldruntime.TrainingDummyBootstrapDamagePerNormalAttack {
				t.Fatalf("unexpected first hit: %+v", hit)
			}
			if got := ownerPending.flush(); len(got) != 0 {
				t.Fatalf("marker leaked to attacker: %d", len(got))
			}
			got := peerPending.flush()
			if tc.state == "disconnected" || tc.state == "unaffected" {
				if len(got) != 0 {
					t.Fatalf("unaffected peer frames: %d", len(got))
				}
			} else {
				idx := 0
				if tc.pending {
					if len(got) == 0 {
						t.Fatal("missing pending create")
					}
					created, err := combatproto.DecodeServerTargetCreateNew(decodeSingleFrame(t, got[0]))
					if err != nil || created.ID != int32(vid) {
						t.Fatalf("pending create: %+v %v", created, err)
					}
					idx++
				}
				want := idx + 1
				if peerCreated && tc.state == "live" {
					want++
				}
				if len(got) != want {
					t.Fatalf("expected %d ordered frames, got %d", want, len(got))
				}
				clear, err := combatproto.DecodeServerTarget(decodeSingleFrame(t, got[idx]))
				if err != nil || clear.TargetVID != 0 || clear.HPPercent != 0 {
					t.Fatalf("clear: %+v %v", clear, err)
				}
				if want > idx+1 {
					assertSelfOnlyTargetDelete(t, got[idx+1:], int32(vid))
				}
			}
			second := registry.AttemptSelectedStaticActorAttack(ownerID, vid, ownerTarget.SnapshotVersion, vid)
			if !second.Accepted {
				t.Fatalf("second hit: %+v", second)
			}
			if got := peerPending.flush(); len(got) != 0 {
				t.Fatalf("repeated invalidation queued frames: %d", len(got))
			}
		})
	}
}

func TestOperatorInvalidationDeletesOnlyCreatedSelectedMarker(t *testing.T) {
	for _, tc := range []struct {
		name, operation           string
		selected, marker, pending bool
	}{
		{"remove-pending", "remove", true, true, true},
		{"remove-markerless", "remove", true, false, false},
		{"remove-unselected", "remove", false, true, false},
		{"update", "update", true, true, false},
		{"update-markerless", "update", true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := loginticket.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("InvalidOwner", 0x01030901, 0x02040901, 1100, 2100, 0, 101, 201)
			peer := peerVisibilityCharacter("InvalidPeer", 0x01030902, 0x02040902, 1120, 2100, 0, 102, 202)
			issuePeerTicket(t, store, "invalid-owner", 0x09090901, owner)
			issuePeerTicket(t, store, "invalid-peer", 0x09090902, peer)
			runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
			if err != nil {
				t.Fatal(err)
			}
			name := "InvalidDummy"
			if !tc.marker {
				name = "ActorNameExactlyThirtyThreeBytes!"
			}
			actor, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, name, bootstrapMapIndex, 1200, 2200, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
			if !ok {
				t.Fatal("register dummy")
			}
			vid := uint32(actor.EntityID)
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "invalid-owner", 0x09090901)
			defer closeSessionFlow(t, flow)
			peerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "invalid-peer", 0x09090902)
			defer closeSessionFlow(t, peerFlow)
			flushServerFrames(t, flow)
			flushServerFrames(t, peerFlow)
			if tc.selected {
				out, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: vid})))
				if err != nil || len(out) != 1 {
					t.Fatalf("select: frames=%d err=%v", len(out), err)
				}
				if !tc.pending {
					queued := flushServerFrames(t, flow)
					if tc.marker {
						if len(queued) != 1 {
							t.Fatalf("missing marker create: %d", len(queued))
						}
					} else if len(queued) != 0 {
						t.Fatalf("markerless create: %d", len(queued))
					}
				}
			}
			if tc.operation == "remove" {
				if _, ok := runtime.RemoveStaticActor(actor.EntityID); !ok {
					t.Fatal("remove")
				}
			} else {
				if _, ok := runtime.sharedWorld.UpdateStaticActorWithCombatKind(actor.EntityID, name, bootstrapMapIndex, 1210, 2210, 20350, worldruntime.StaticActorCombatKindTrainingDummy); !ok {
					t.Fatal("update")
				}
			}
			queued := flushServerFrames(t, flow)
			peerQueued := flushServerFrames(t, peerFlow)
			for _, frame := range peerQueued {
				if _, err := combatproto.DecodeServerTargetDelete(decodeSingleFrame(t, frame)); err == nil {
					t.Fatal("marker delete leaked to peer")
				}
			}
			start := 0
			if tc.pending {
				if len(queued) == 0 {
					t.Fatal("missing pending create")
				}
				created, err := combatproto.DecodeServerTargetCreateNew(decodeSingleFrame(t, queued[0]))
				if err != nil || created.ID != int32(vid) {
					t.Fatalf("create must precede invalidation: %+v %v", created, err)
				}
				start++
			}
			if len(queued)-start < len(peerQueued) {
				t.Fatal("missing actor teardown/refresh")
			}
			for i, frame := range peerQueued {
				if string(frame) != string(queued[start+i]) {
					t.Fatal("owner actor teardown/refresh order differs from peer")
				}
			}
			start += len(peerQueued)
			if tc.selected {
				if len(queued) <= start {
					t.Fatal("missing target clear")
				}
				clear, err := combatproto.DecodeServerTarget(decodeSingleFrame(t, queued[start]))
				if err != nil || clear.TargetVID != 0 || clear.HPPercent != 0 {
					t.Fatalf("clear: %+v %v", clear, err)
				}
				start++
			}
			if tc.selected && tc.marker {
				assertSelfOnlyTargetDelete(t, queued[start:], int32(vid))
			} else if len(queued) != start {
				t.Fatalf("unexpected marker delete or other frames: %d", len(queued)-start)
			}
			out, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{})))
			if err != nil || len(out) != 0 {
				t.Fatalf("explicit clear: %d %v", len(out), err)
			}
			if queued := flushServerFrames(t, flow); len(queued) != 0 {
				t.Fatalf("explicit clear duplicated delete: %d", len(queued))
			}
		})
	}
}

func TestOtherPlayerDeathThenExplicitClearConsumesMarkerOnce(t *testing.T) {
	for _, removeAfterDeath := range []bool{false, true} {
		t.Run(fmt.Sprintf("remove-after-death-%t", removeAfterDeath), func(t *testing.T) {
			store := loginticket.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("DeathOwner", 0x01030931, 0x02040931, 1100, 2100, 0, 101, 201)
			killer := peerVisibilityCharacter("DeathKiller", 0x01030932, 0x02040932, 1120, 2100, 0, 102, 202)
			issuePeerTicket(t, store, "death-owner", 0x09090931, owner)
			issuePeerTicket(t, store, "death-killer", 0x09090932, killer)
			runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
			if err != nil {
				t.Fatal(err)
			}
			actor, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, "DeathDummy", bootstrapMapIndex, 1200, 2200, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
			if !ok {
				t.Fatal("register dummy")
			}
			vid := uint32(actor.EntityID)
			ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "death-owner", 0x09090931)
			defer closeSessionFlow(t, ownerFlow)
			killerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "death-killer", 0x09090932)
			defer closeSessionFlow(t, killerFlow)
			flushServerFrames(t, ownerFlow)
			flushServerFrames(t, killerFlow)
			out, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: vid})))
			if err != nil || len(out) != 1 {
				t.Fatalf("owner select: %d %v", len(out), err)
			}
			if queued := flushServerFrames(t, ownerFlow); len(queued) != 1 {
				t.Fatalf("owner create: %d", len(queued))
			}
			out, err = killerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: vid})))
			if err != nil || len(out) != 1 {
				t.Fatalf("killer select: %d %v", len(out), err)
			}
			flushServerFrames(t, killerFlow)
			runtime.sharedWorld.mu.Lock()
			runtime.sharedWorld.staticActorCombatHP[actor.EntityID] = uint8(worldruntime.TrainingDummyBootstrapDamagePerNormalAttack)
			runtime.sharedWorld.mu.Unlock()
			out, err = killerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientAttack(combatproto.ClientAttackPacket{AttackType: combatproto.ClientAttackTypeNormal, TargetVID: vid})))
			if err != nil || len(out) == 0 {
				t.Fatalf("lethal attack: %d %v", len(out), err)
			}
			queued := flushServerFrames(t, ownerFlow)
			for _, raw := range queued {
				if _, e := combatproto.DecodeServerTargetDelete(decodeSingleFrame(t, raw)); e == nil {
					t.Fatal("implicit death unexpectedly deleted marker")
				}
			}
			if removeAfterDeath {
				if _, ok := runtime.RemoveStaticActor(actor.EntityID); !ok {
					t.Fatal("remove dead dummy")
				}
				for _, raw := range flushServerFrames(t, ownerFlow) {
					if _, e := combatproto.DecodeServerTargetDelete(decodeSingleFrame(t, raw)); e == nil {
						t.Fatal("unselected removal deleted marker")
					}
				}
			}
			out, err = ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{})))
			if err != nil || len(out) != 0 {
				t.Fatalf("explicit clear: %d %v", len(out), err)
			}
			assertSelfOnlyTargetDelete(t, flushServerFrames(t, ownerFlow), int32(vid))
			out, err = ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{})))
			if err != nil || len(out) != 0 || len(flushServerFrames(t, ownerFlow)) != 0 {
				t.Fatal("duplicate clear")
			}
		})
	}
}

func TestOperatorInvalidationSerializesMarkerOwnership(t *testing.T) {
	for _, mode := range []string{"select", "clear", "movement", "death"} {
		t.Run(mode, func(t *testing.T) {
			store := loginticket.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("RaceOwner", 0x01030911, 0x02040911, 1100, 2100, 0, 101, 201)
			issuePeerTicket(t, store, "race-owner", 0x09090911, owner)
			runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
			if err != nil {
				t.Fatal(err)
			}
			actor, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, "RaceDummy", bootstrapMapIndex, 1200, 2200, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
			if !ok {
				t.Fatal("register dummy")
			}
			vid := uint32(actor.EntityID)
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "race-owner", 0x09090911)
			defer closeSessionFlow(t, flow)
			flushServerFrames(t, flow)
			if mode != "select" {
				out, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: vid})))
				if err != nil || len(out) != 1 {
					t.Fatalf("select: %d %v", len(out), err)
				}
				flushServerFrames(t, flow)
			}
			var action []byte
			switch mode {
			case "select":
				action = combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: vid})
			case "clear":
				action = combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{})
			case "movement":
				action = movep.EncodeMove(movep.MovePacket{Func: 1, X: 1700, Y: 2800})
			case "death":
				// Make the next accepted normal hit lethal without bypassing the hit resolver.
				runtime.sharedWorld.mu.Lock()
				runtime.sharedWorld.staticActorCombatHP[actor.EntityID] = uint8(worldruntime.TrainingDummyBootstrapDamagePerNormalAttack)
				runtime.sharedWorld.mu.Unlock()
				action = combatproto.EncodeClientAttack(combatproto.ClientAttackPacket{AttackType: combatproto.ClientAttackTypeNormal, TargetVID: vid})
			}
			frame := decodeSingleFrame(t, action)
			start := make(chan struct{})
			var wg sync.WaitGroup
			wg.Add(2)
			var actionErr error
			var actionOut [][]byte
			go func() { defer wg.Done(); <-start; actionOut, actionErr = flow.HandleClientFrame(frame) }()
			go func() { defer wg.Done(); <-start; runtime.RemoveStaticActor(actor.EntityID) }()
			close(start)
			wg.Wait()
			if actionErr != nil {
				t.Fatalf("action: %v", actionErr)
			}
			queued := flushServerFrames(t, flow)
			creates, deletes := 0, 0
			for _, raw := range queued {
				decoded := decodeSingleFrame(t, raw)
				if p, err := combatproto.DecodeServerTargetCreateNew(decoded); err == nil && p.ID == int32(vid) {
					creates++
				}
				if p, err := combatproto.DecodeServerTargetDelete(decoded); err == nil && p.ID == int32(vid) {
					deletes++
				}
			}
			if deletes > 1 {
				t.Fatalf("duplicate marker deletion: %d", deletes)
			}
			if mode == "select" && creates != deletes {
				t.Fatalf("orphan marker: creates=%d deletes=%d", creates, deletes)
			}
			if mode == "death" {
				if len(actionOut) == 0 && deletes != 1 {
					t.Fatalf("remove won without deleting marker: %d", deletes)
				}
				if len(actionOut) > 0 && deletes != 0 {
					t.Fatalf("death won but remove deleted marker: %d", deletes)
				}
			}
			if mode != "select" && mode != "death" && deletes != 1 {
				t.Fatalf("missing marker deletion: %d", deletes)
			}
		})
	}
}

func TestGameSessionFlowExplicitTargetClearDeletesOnlyOwnersSelectedMarker(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("DeleteOwner", 0x010301C1, 0x020401C1, 1100, 2100, 0, 101, 201)
	peer := peerVisibilityCharacter("DeletePeer", 0x010301C2, 0x020401C2, 1120, 2100, 0, 102, 202)
	issuePeerTicket(t, store, "delete-owner", 0xC1C1C1C1, owner)
	issuePeerTicket(t, store, "delete-peer", 0xC2C2C2C2, peer)
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
	if err != nil {
		t.Fatalf("new marker-delete runtime: %v", err)
	}
	actor, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, "DeleteDummy", bootstrapMapIndex, 1200, 2200, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
	if !ok {
		t.Fatal("register marker-delete target")
	}
	targetVID := uint32(actor.EntityID)
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "delete-owner", 0xC1C1C1C1)
	defer closeSessionFlow(t, ownerFlow)
	peerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "delete-peer", 0xC2C2C2C2)
	defer closeSessionFlow(t, peerFlow)
	flushServerFrames(t, ownerFlow)
	flushServerFrames(t, peerFlow)

	selectTarget := func() {
		t.Helper()
		frames, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: targetVID})))
		if err != nil || len(frames) != 1 {
			t.Fatalf("accepted selection must return one HP ack: frames=%d err=%v", len(frames), err)
		}
		ack, err := combatproto.DecodeServerTarget(decodeSingleFrame(t, frames[0]))
		if err != nil || ack.TargetVID != targetVID || ack.HPPercent != 100 {
			t.Fatalf("selected target HP carrier changed: ack=%+v err=%v", ack, err)
		}
	}
	clearTarget := func() {
		t.Helper()
		frames, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{})))
		if err != nil || len(frames) != 0 {
			t.Fatalf("explicit clear must not replace HP carrier or echo: frames=%d err=%v", len(frames), err)
		}
	}

	clearTarget()
	if queued := flushServerFrames(t, ownerFlow); len(queued) != 0 {
		t.Fatalf("unselected clear invented marker frames: %d", len(queued))
	}
	selectTarget()
	flushSelfOnlyTargetCreateNew(t, ownerFlow, "DeleteDummy", targetVID)
	clearTarget()
	assertSelfOnlyTargetDelete(t, flushServerFrames(t, ownerFlow), int32(targetVID))
	if snapshot, ok := runtime.CombatTargetSnapshot("DeleteOwner"); ok && snapshot.TargetVID != 0 {
		t.Fatalf("explicit clear must clear combat selection: %+v", snapshot)
	}
	if queued := flushServerFrames(t, peerFlow); len(queued) != 0 {
		t.Fatalf("marker delete leaked to peer: %d", len(queued))
	}
	clearTarget()
	if queued := flushServerFrames(t, ownerFlow); len(queued) != 0 {
		t.Fatalf("repeat clear invented a second delete: %d", len(queued))
	}

	selectTarget()
	clearTarget()
	queued := flushServerFrames(t, ownerFlow)
	if len(queued) != 2 {
		t.Fatalf("expected pending create then delete, got %d", len(queued))
	}
	marker, err := combatproto.DecodeServerTargetCreateNew(decodeSingleFrame(t, queued[0]))
	if err != nil || marker.ID != int32(targetVID) {
		t.Fatalf("expected pending create first: marker=%+v err=%v", marker, err)
	}
	assertSelfOnlyTargetDelete(t, queued[1:], int32(targetVID))
	if queued := flushServerFrames(t, peerFlow); len(queued) != 0 {
		t.Fatalf("create/delete leaked to peer: %d", len(queued))
	}
}

func assertSelfOnlyTargetDelete(t *testing.T, queued [][]byte, id int32) {
	t.Helper()
	if len(queued) != 1 {
		t.Fatalf("expected exactly one self-only TARGET_DELETE, got %d", len(queued))
	}
	deleted, err := combatproto.DecodeServerTargetDelete(decodeSingleFrame(t, queued[0]))
	if err != nil || deleted.ID != id {
		t.Fatalf("expected TARGET_DELETE id=%d: packet=%+v err=%v", id, deleted, err)
	}
}

func TestGameSessionFlowTargetClearSkipsMarkerWhenAcceptedNameCannotBeEncoded(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("LongNameOwner", 0x010301C4, 0x020401C4, 1100, 2100, 0, 101, 201)
	issuePeerTicket(t, store, "long-name-owner", 0xC4C4C4C4, owner)
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
	if err != nil {
		t.Fatalf("new marker-delete runtime: %v", err)
	}
	// The actor name is valid for the world, but the fixed target_name[33]
	// marker field cannot encode 33 bytes plus a terminating NUL.
	const longName = "ActorNameExactlyThirtyThreeBytes!"
	if len(longName) != 33 {
		t.Fatalf("test name must be 33 bytes, got %d", len(longName))
	}
	longActor, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, longName, bootstrapMapIndex, 1200, 2200, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
	if !ok {
		t.Fatal("register long-name target")
	}
	shortActor, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, "ShortDummy", bootstrapMapIndex, 1210, 2200, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
	if !ok {
		t.Fatal("register short-name target")
	}
	longVID, shortVID := uint32(longActor.EntityID), uint32(shortActor.EntityID)
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "long-name-owner", 0xC4C4C4C4)
	defer closeSessionFlow(t, flow)
	flushServerFrames(t, flow)

	selectTarget := func(vid uint32) {
		t.Helper()
		frames, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: vid})))
		if err != nil || len(frames) != 1 {
			t.Fatalf("accepted selection must retain HP ack: frames=%d err=%v", len(frames), err)
		}
		ack, err := combatproto.DecodeServerTarget(decodeSingleFrame(t, frames[0]))
		if err != nil || ack.TargetVID != vid || ack.HPPercent != 100 {
			t.Fatalf("selected target HP ack changed: ack=%+v err=%v", ack, err)
		}
	}
	clearTarget := func() {
		t.Helper()
		frames, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{})))
		if err != nil || len(frames) != 0 {
			t.Fatalf("accepted clear should remain silent: frames=%d err=%v", len(frames), err)
		}
	}

	selectTarget(longVID)
	selectTarget(longVID)
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("unencodable target invented marker create: %d", len(queued))
	}
	clearTarget()
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("unencodable target invented marker delete: %d", len(queued))
	}

	selectTarget(shortVID)
	flushSelfOnlyTargetCreateNew(t, flow, "ShortDummy", shortVID)
	selectTarget(longVID) // supersedes the old marker without creating a new one
	assertSelfOnlyTargetDelete(t, flushServerFrames(t, flow), int32(shortVID))
	clearTarget()
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("clear of unencodable replacement deleted another marker: %d", len(queued))
	}

	selectTarget(shortVID)
	flushSelfOnlyTargetCreateNew(t, flow, "ShortDummy", shortVID)
	clearTarget()
	assertSelfOnlyTargetDelete(t, flushServerFrames(t, flow), int32(shortVID))
}

func TestGameSessionFlowHPFloorRejectsTargetClearWithoutMarkerDelete(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("FloorDeleteOwner", 0x010301C3, 0x020401C3, 1100, 2100, 0, 101, 201)
	owner.Points[bootstrapPlayerPointValueIndex] = 0
	issuePeerTicket(t, store, "floor-delete-owner", 0xC3C3C3C3, owner)
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
	if err != nil {
		t.Fatalf("new floor marker-delete runtime: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "floor-delete-owner", 0xC3C3C3C3)
	defer closeSessionFlow(t, flow)
	flushServerFrames(t, flow)
	frames, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{})))
	if err != nil || len(frames) != 0 {
		t.Fatalf("HP-floor clear must fail closed: frames=%d err=%v", len(frames), err)
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("rejected HP-floor clear invented marker delete: %d frames", len(queued))
	}
}

func TestGameSessionFlowMovementRangeLossDeletesOnlyValidCreatedMarker(t *testing.T) {
	for _, tc := range []struct {
		name, mode                           string
		visibility, longName, stale, pending bool
	}{
		{name: "move-range", mode: "move"},
		{name: "sync-range-pending-create", mode: "sync", pending: true},
		{name: "move-visibility", mode: "move", visibility: true},
		{name: "sync-visibility", mode: "sync", visibility: true},
		{name: "move-unencodable", mode: "move", longName: true},
		{name: "sync-unencodable", mode: "sync", longName: true},
		{name: "move-stale", mode: "move", stale: true},
		{name: "sync-stale", mode: "sync", stale: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := loginticket.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("RangeOwner", 0x010303A1, 0x020403A1, 1100, 2100, 0, 101, 201)
			peer := peerVisibilityCharacter("RangePeer", 0x010303A2, 0x020403A2, 1120, 2100, 0, 102, 202)
			issuePeerTicket(t, store, "range-owner", 0xA3A3A3A1, owner)
			issuePeerTicket(t, store, "range-peer", 0xA3A3A3A2, peer)
			cfg := config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}
			if tc.visibility {
				cfg.VisibilityMode, cfg.VisibilityRadius, cfg.VisibilitySectorSize = "radius", 400, 200
			}
			runtime, err := newGameRuntimeWithAccountStore(cfg, store, nil)
			if err != nil {
				t.Fatal(err)
			}
			name := "RangeDummy"
			if tc.longName {
				name = "ActorNameExactlyThirtyThreeBytes!"
			}
			actor, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, name, bootstrapMapIndex, 1200, 2200, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
			if !ok {
				t.Fatal("register target")
			}
			vid := uint32(actor.EntityID)
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "range-owner", 0xA3A3A3A1)
			defer closeSessionFlow(t, flow)
			peerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "range-peer", 0xA3A3A3A2)
			defer closeSessionFlow(t, peerFlow)
			flushServerFrames(t, flow)
			flushServerFrames(t, peerFlow)
			out, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: vid})))
			if err != nil || len(out) != 1 {
				t.Fatalf("select: %d %v", len(out), err)
			}
			if !tc.pending {
				queued := flushServerFrames(t, flow)
				if tc.longName && len(queued) != 0 {
					t.Fatalf("unexpected marker create: %d", len(queued))
				}
				if !tc.longName {
					if len(queued) != 1 {
						t.Fatalf("expected marker create: %d", len(queued))
					}
					created, err := combatproto.DecodeServerTargetCreateNew(decodeSingleFrame(t, queued[0]))
					if err != nil || created.ID != int32(vid) {
						t.Fatalf("marker create: %+v %v", created, err)
					}
				}
			}
			if tc.stale {
				snapshot, ok := runtime.CombatTargetSnapshot("RangeOwner")
				if !ok {
					t.Fatal("missing selected target")
				}
				runtime.sharedWorld.ClearSessionCombatTarget(snapshot.SubjectEntityID)
			}
			var raw []byte
			if tc.mode == "move" {
				raw = movep.EncodeMove(movep.MovePacket{Func: 1, X: 1700, Y: 2800})
			} else {
				raw = movep.EncodeSyncPosition(movep.SyncPositionPacket{Elements: []movep.SyncPositionElement{{VID: owner.VID, X: 1700, Y: 2800}}})
			}
			out, err = flow.HandleClientFrame(decodeSingleFrame(t, raw))
			if err != nil || len(out) == 0 {
				t.Fatalf("movement: %d %v", len(out), err)
			}
			queued := flushServerFrames(t, flow)
			index := 0
			if tc.pending {
				if len(queued) == 0 {
					t.Fatal("missing pending create")
				}
				created, err := combatproto.DecodeServerTargetCreateNew(decodeSingleFrame(t, queued[index]))
				if err != nil || created.ID != int32(vid) {
					t.Fatalf("pending create: %+v %v", created, err)
				}
				index++
			}
			if tc.visibility {
				// The owner may lose both the peer and the actor before the clear.
				for index < len(queued) {
					if _, err := combatproto.DecodeServerTarget(decodeSingleFrame(t, queued[index])); err == nil {
						break
					}
					if _, err := combatproto.DecodeServerTargetDelete(decodeSingleFrame(t, queued[index])); err == nil {
						t.Fatal("marker delete preceded HP clear")
					}
					index++
				}
			}
			if index >= len(queued) {
				t.Fatalf("missing TARGET clear: %d", len(queued))
			}
			clear, err := combatproto.DecodeServerTarget(decodeSingleFrame(t, queued[index]))
			if err != nil || clear.TargetVID != 0 || clear.HPPercent != 0 {
				t.Fatalf("clear: %+v %v", clear, err)
			}
			index++
			if tc.longName || tc.stale {
				if len(queued) != index {
					t.Fatalf("stale/uncreated marker delete: %d extra", len(queued)-index)
				}
			} else {
				assertSelfOnlyTargetDelete(t, queued[index:], int32(vid))
			}
			for _, frame := range flushServerFrames(t, peerFlow) {
				if deleted, err := combatproto.DecodeServerTargetDelete(decodeSingleFrame(t, frame)); err == nil {
					t.Fatalf("peer received marker delete: %+v", deleted)
				}
			}
			out, err = flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{})))
			if err != nil || len(out) != 0 {
				t.Fatalf("repeat clear: %d %v", len(out), err)
			}
			if queued := flushServerFrames(t, flow); len(queued) != 0 {
				t.Fatalf("duplicate delete: %d", len(queued))
			}
		})
	}
}

func TestGameSessionFlowSelectedChaseStepQueuesSelfOnlyTargetUpdate(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("MarkerChaseOwner", 0x010301B1, 0x020401B1, 1900, 2800, 0, 101, 201)
	owner.MapIndex = 42
	owner.Points[bootstrapPlayerPointValueIndex] = 50
	peer := peerVisibilityCharacter("MarkerChasePeer", 0x010301B2, 0x020401B2, 1880, 2800, 0, 102, 202)
	peer.MapIndex = 42
	peer.Points[bootstrapPlayerPointValueIndex] = 50
	issuePeerTicket(t, store, "marker-chase-owner", 0xB1B1B1B1, owner)
	issuePeerTicket(t, store, "marker-chase-peer", 0xB2B2B2B2, peer)
	staticActorStore := staticstore.NewMemoryStore()
	currentTime := time.Unix(1700005200, 0)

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
		t.Fatalf("new game runtime for selected chase target update: %v", err)
	}
	runtime.now = func() time.Time { return currentTime }
	_, err = runtime.ImportContentBundle(contentbundle.Bundle{SpawnGroups: []contentbundle.SpawnGroup{{
		Ref:           "practice.marker_chase_update",
		Name:          "MarkerChaseMob",
		MapIndex:      42,
		X:             1700,
		Y:             2800,
		RaceNum:       20350,
		CombatProfile: string(worldruntime.StaticActorCombatProfilePracticeMob),
	}}})
	if err != nil {
		t.Fatalf("import selected chase target-update spawn-group bundle: %v", err)
	}
	group, ok := runtime.SpawnGroupByRef("practice.marker_chase_update")
	if !ok {
		t.Fatal("expected selected chase target-update spawn group to resolve by ref")
	}
	targetVID := uint32(group.EntityID)

	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "marker-chase-owner", 0xB1B1B1B1)
	defer closeSessionFlow(t, ownerFlow)
	peerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "marker-chase-peer", 0xB2B2B2B2)
	defer closeSessionFlow(t, peerFlow)
	flushServerFrames(t, ownerFlow)
	flushServerFrames(t, peerFlow)

	if _, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: targetVID}))); err != nil {
		t.Fatalf("unexpected owner target error before selected chase target update: %v", err)
	}
	flushSelfOnlyTargetCreateNew(t, ownerFlow, "MarkerChaseMob", targetVID)
	if queued := flushServerFrames(t, peerFlow); len(queued) != 0 {
		t.Fatalf("expected visible peer to receive no TARGET_CREATE_NEW before chase, got %d", len(queued))
	}
	if _, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientAttack(combatproto.ClientAttackPacket{
		AttackType: combatproto.ClientAttackTypeNormal,
		TargetVID:  targetVID,
	}))); err != nil {
		t.Fatalf("unexpected accepted hit before selected chase target update: %v", err)
	}
	if queued := flushServerFrames(t, ownerFlow); containsTargetUpdate(t, queued, int32(targetVID)) {
		t.Fatalf("expected the arming hit to omit TARGET_UPDATE before the chase step")
	}

	currentTime = currentTime.Add(bootstrapPracticeMobServerOriginRetaliationDelay)
	if queued := flushServerFrames(t, ownerFlow); containsTargetUpdate(t, queued, int32(targetVID)) {
		t.Fatalf("expected delayed retaliation to omit TARGET_UPDATE")
	}

	currentTime = currentTime.Add(bootstrapSpawnGroupChaseStepDelay - bootstrapPracticeMobServerOriginRetaliationDelay)
	queued := flushServerFrames(t, ownerFlow)
	moveAck, err := movep.DecodeMoveAck(decodeSingleFrame(t, queued[0]))
	if err != nil {
		t.Fatalf("expected retained chase-step viewer to receive MOVE first, decode err=%v", err)
	}
	if moveAck.VID != targetVID || moveAck.X != 1800 || moveAck.Y != 2800 {
		t.Fatalf("expected chase-step MOVE at planned +100 toward owner, got %+v", moveAck)
	}
	assertSelfOnlyTargetUpdate(t, queued, int32(targetVID), 1800, 2800)
	if refresh, err := combatproto.DecodeServerTarget(decodeSingleFrame(t, queued[0])); err == nil && refresh.TargetVID == targetVID {
		t.Fatalf("expected chase TARGET_UPDATE not to replace the TARGET HP carrier, got %+v", refresh)
	}

	peerQueued := flushServerFrames(t, peerFlow)
	if containsTargetUpdate(t, peerQueued, int32(targetVID)) {
		t.Fatalf("expected visible unselected peer to receive no TARGET_UPDATE")
	}
	if snapshot, ok := runtime.CombatTargetSnapshot("MarkerChaseOwner"); !ok || snapshot.TargetVID != targetVID {
		t.Fatalf("expected chase TARGET_UPDATE to preserve selected combat target, ok=%v snapshot=%+v", ok, snapshot)
	}
}

func containsTargetUpdate(t *testing.T, frames [][]byte, markerID int32) bool {
	t.Helper()
	for _, raw := range frames {
		update, err := combatproto.DecodeServerTargetUpdate(decodeSingleFrame(t, raw))
		if err == nil && update.ID == markerID {
			return true
		}
	}
	return false
}

func assertSelfOnlyTargetUpdate(t *testing.T, frames [][]byte, markerID int32, x int32, y int32) {
	t.Helper()
	found := 0
	for _, raw := range frames {
		update, err := combatproto.DecodeServerTargetUpdate(decodeSingleFrame(t, raw))
		if err != nil {
			continue
		}
		if update.ID != markerID || update.X != x || update.Y != y {
			t.Fatalf("unexpected TARGET_UPDATE: %+v want id=%d x=%d y=%d", update, markerID, x, y)
		}
		found++
	}
	if found != 1 {
		t.Fatalf("expected exactly one self-only TARGET_UPDATE, got %d among %d frames", found, len(frames))
	}
}

func flushSelfOnlyTargetCreateNew(t *testing.T, flow service.SessionFlow, wantName string, targetVID uint32) {
	t.Helper()
	queued := drainPendingTargetCreateNew(flow)
	if len(queued) != 1 {
		t.Fatalf("expected one self-only TARGET_CREATE_NEW after accepted non-zero TARGET, got %d", len(queued))
	}
	marker, err := combatproto.DecodeServerTargetCreateNew(decodeSingleFrame(t, queued[0]))
	if err != nil {
		t.Fatalf("decode self TARGET_CREATE_NEW after accepted TARGET: %v", err)
	}
	if marker.ID != int32(targetVID) || marker.TargetName != wantName || marker.VID != targetVID || marker.Type != combatproto.ServerTargetMarkerTypeCharacter {
		t.Fatalf("unexpected self TARGET_CREATE_NEW after accepted TARGET: %+v", marker)
	}
}

func drainAcceptedTargetCreateNewIfQueued(t *testing.T, flow service.SessionFlow) {
	t.Helper()
	queued := drainPendingTargetCreateNew(flow)
	if len(queued) == 0 {
		return
	}
	if len(queued) != 1 {
		t.Fatalf("expected at most one pending TARGET_CREATE_NEW after TARGET, got %d", len(queued))
	}
	if _, err := combatproto.DecodeServerTargetCreateNew(decodeSingleFrame(t, queued[0])); err != nil {
		t.Fatalf("decode pending TARGET_CREATE_NEW after TARGET: %v", err)
	}
}
