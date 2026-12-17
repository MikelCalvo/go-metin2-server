package minimal

import (
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	combatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/combat"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

func TestGameSessionFlowAcceptedFlyTargetingEchoesToVisiblePeer(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("FlyOwner", 0x01030191, 0x02040191, 1100, 2100, 0, 101, 201)
	peer := peerVisibilityCharacter("FlyPeer", 0x01030192, 0x02040192, 1120, 2100, 0, 102, 202)
	issuePeerTicket(t, store, "fly-owner", 0x91919191, owner)
	issuePeerTicket(t, store, "fly-peer", 0x92929292, peer)

	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
	if err != nil {
		t.Fatalf("unexpected fly runtime error: %v", err)
	}
	actor, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, "FlyPresentationDummy", bootstrapMapIndex, 1200, 2200, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
	if !ok {
		t.Fatal("expected fly presentation dummy registration to succeed")
	}
	targetVID := uint32(actor.EntityID)

	ownerFlow, ownerEnter := enterGameWithLoginTicket(t, runtime.SessionFactory(), "fly-owner", 0x91919191)
	defer closeSessionFlow(t, ownerFlow)
	if len(ownerEnter) != 8 {
		t.Fatalf("expected owner bootstrap frames with visible training dummy, got %d", len(ownerEnter))
	}
	peerFlow, peerEnter := enterGameWithLoginTicket(t, runtime.SessionFactory(), "fly-peer", 0x92929292)
	defer closeSessionFlow(t, peerFlow)
	if len(peerEnter) != 11 {
		t.Fatalf("expected peer bootstrap frames with owner and visible training dummy, got %d", len(peerEnter))
	}
	flushServerFrames(t, ownerFlow)
	flushServerFrames(t, peerFlow)

	unselected, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientFlyTargeting(combatproto.ClientFlyTargetingPacket{TargetVID: targetVID, X: 123456, Y: -234567})))
	if err != nil {
		t.Fatalf("unexpected unselected fly-targeting error: %v", err)
	}
	if len(unselected) != 0 {
		t.Fatalf("expected unselected fly-targeting to stay fail-closed, got %d frames", len(unselected))
	}
	if queued := flushServerFrames(t, ownerFlow); len(queued) != 0 {
		t.Fatalf("expected unselected fly-targeting to queue no CREATE_FLY, got %d", len(queued))
	}

	selectOut, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: targetVID})))
	if err != nil {
		t.Fatalf("unexpected target selection error before fly presentation: %v", err)
	}
	if len(selectOut) != 1 {
		t.Fatalf("expected 1 target-selection frame before fly presentation, got %d", len(selectOut))
	}
	flushSelfOnlyTargetCreateNew(t, ownerFlow, "FlyPresentationDummy", targetVID)

	mismatch, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientFlyTargeting(combatproto.ClientFlyTargetingPacket{TargetVID: targetVID + 1, X: 123456, Y: -234567})))
	if err != nil {
		t.Fatalf("unexpected mismatched fly-targeting error: %v", err)
	}
	if len(mismatch) != 0 {
		t.Fatalf("expected mismatched fly-targeting to stay fail-closed, got %d frames", len(mismatch))
	}

	addFly, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientAddFlyTargeting(combatproto.ClientFlyTargetingPacket{TargetVID: targetVID + 1, X: 1700, Y: -2800})))
	if err != nil {
		t.Fatalf("unexpected add-fly-targeting guard error: %v", err)
	}
	if len(addFly) != 0 {
		t.Fatalf("expected mismatched add-fly-targeting to stay fail-closed, got %d frames", len(addFly))
	}

	shootOut, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientShoot(combatproto.ClientShootPacket{ShootType: 0x83})))
	if err != nil {
		t.Fatalf("unexpected shoot guard error before fly presentation: %v", err)
	}
	if len(shootOut) != 0 {
		t.Fatalf("expected selected shoot to stay fail-closed, got %d frames", len(shootOut))
	}

	unsupported, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientUseSkill(combatproto.ClientUseSkillPacket{SkillVnum: 0x23, TargetVID: targetVID})))
	if err != nil {
		t.Fatalf("unexpected unsupported use-skill error before fly presentation: %v", err)
	}
	if len(unsupported) != 0 {
		t.Fatalf("expected unsupported use-skill to stay fail-closed, got %d frames", len(unsupported))
	}
	if queued := flushServerFrames(t, ownerFlow); len(queued) != 0 {
		t.Fatalf("expected fail-closed projectile/skill guards to queue no CREATE_FLY, got %d", len(queued))
	}
	if queued := flushServerFrames(t, peerFlow); len(queued) != 0 {
		t.Fatalf("expected fail-closed projectile/skill guards to queue no peer frames, got %d", len(queued))
	}

	flyOut, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientFlyTargeting(combatproto.ClientFlyTargetingPacket{TargetVID: targetVID, X: 123456, Y: -234567})))
	if err != nil {
		t.Fatalf("unexpected accepted fly-targeting error: %v", err)
	}
	if len(flyOut) != 2 {
		t.Fatalf("expected self FLY_TARGETING echo plus CREATE_FLY after accepted fly-targeting, got %d", len(flyOut))
	}
	selfEcho, err := combatproto.DecodeServerFlyTargeting(decodeSingleFrame(t, flyOut[0]))
	if err != nil {
		t.Fatalf("decode self FLY_TARGETING echo after accepted fly-targeting: %v", err)
	}
	if selfEcho.ShooterVID != owner.VID || selfEcho.TargetVID != targetVID || selfEcho.X != 123456 || selfEcho.Y != -234567 {
		t.Fatalf("unexpected self FLY_TARGETING echo after accepted fly-targeting: %+v", selfEcho)
	}
	selfFly, err := combatproto.DecodeServerCreateFly(decodeSingleFrame(t, flyOut[1]))
	if err != nil {
		t.Fatalf("decode self CREATE_FLY after accepted fly-targeting: %v", err)
	}
	if selfFly.Type != bootstrapCreateFlyType || selfFly.StartVID != owner.VID || selfFly.EndVID != targetVID {
		t.Fatalf("unexpected self CREATE_FLY after accepted fly-targeting: %+v", selfFly)
	}
	if queued := flushServerFrames(t, ownerFlow); len(queued) != 0 {
		t.Fatalf("expected accepted fly-targeting not to queue extra owner frames, got %d", len(queued))
	}
	peerFlyQueued := flushServerFrames(t, peerFlow)
	if len(peerFlyQueued) != 2 || string(peerFlyQueued[0]) != string(flyOut[0]) {
		t.Fatalf("expected visible live peer to receive matching targeting echo then CREATE_FLY, got %d frames", len(peerFlyQueued))
	}
	peerFly, err := combatproto.DecodeServerCreateFly(decodeSingleFrame(t, peerFlyQueued[1]))
	if err != nil {
		t.Fatalf("decode peer CREATE_FLY after accepted fly-targeting: %v", err)
	}
	if peerFly != selfFly {
		t.Fatalf("expected peer CREATE_FLY to match self %+v, got %+v", selfFly, peerFly)
	}

	floorPeer := peerVisibilityCharacter("FlyFloorPeer", 0x01030193, 0x02040193, 1140, 2100, 0, 103, 203)
	floorPeer.Points[bootstrapPlayerPointValueIndex] = 0
	issuePeerTicket(t, store, "fly-floor-peer", 0x93939393, floorPeer)
	floorFlow, floorEnter := enterGameWithLoginTicket(t, runtime.SessionFactory(), "fly-floor-peer", 0x93939393)
	defer closeSessionFlow(t, floorFlow)
	if len(floorEnter) == 0 {
		t.Fatal("expected floor peer to enter")
	}
	flushServerFrames(t, ownerFlow)
	flushServerFrames(t, peerFlow)
	flushServerFrames(t, floorFlow)

	repeatFly, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientFlyTargeting(combatproto.ClientFlyTargetingPacket{TargetVID: targetVID, X: 0, Y: 0})))
	if err != nil {
		t.Fatalf("unexpected repeat fly-targeting error: %v", err)
	}
	if len(repeatFly) != 2 {
		t.Fatalf("expected repeat accepted fly-targeting to emit one FLY_TARGETING echo plus one CREATE_FLY, got %d", len(repeatFly))
	}
	repeatEcho, err := combatproto.DecodeServerFlyTargeting(decodeSingleFrame(t, repeatFly[0]))
	if err != nil {
		t.Fatalf("decode repeat FLY_TARGETING echo: %v", err)
	}
	if repeatEcho.ShooterVID != owner.VID || repeatEcho.TargetVID != targetVID || repeatEcho.X != 0 || repeatEcho.Y != 0 {
		t.Fatalf("unexpected repeat FLY_TARGETING echo: %+v", repeatEcho)
	}
	repeatDecoded, err := combatproto.DecodeServerCreateFly(decodeSingleFrame(t, repeatFly[1]))
	if err != nil {
		t.Fatalf("decode repeat CREATE_FLY: %v", err)
	}
	if repeatDecoded.Type != bootstrapCreateFlyType || repeatDecoded.StartVID != owner.VID || repeatDecoded.EndVID != targetVID {
		t.Fatalf("unexpected repeat CREATE_FLY: %+v", repeatDecoded)
	}
	livePeerRepeat := flushServerFrames(t, peerFlow)
	if len(livePeerRepeat) != 2 || string(livePeerRepeat[0]) != string(repeatFly[0]) {
		t.Fatalf("expected live peer to receive repeat echo and CREATE_FLY, got %d", len(livePeerRepeat))
	}
	if _, err := combatproto.DecodeServerCreateFly(decodeSingleFrame(t, livePeerRepeat[1])); err != nil {
		t.Fatalf("decode live peer repeat CREATE_FLY: %v", err)
	}
	if floorQueued := flushServerFrames(t, floorFlow); len(floorQueued) != 0 {
		t.Fatalf("expected zero-HP peer to receive no CREATE_FLY, got %d", len(floorQueued))
	}

	attackOut, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientAttack(combatproto.ClientAttackPacket{AttackType: combatproto.ClientAttackTypeNormal, TargetVID: targetVID})))
	if err != nil {
		t.Fatalf("unexpected attack error after fly presentation: %v", err)
	}
	if len(attackOut) != 2 {
		t.Fatalf("expected first normal attack after fly presentation to return target refresh plus damage-info, got %d", len(attackOut))
	}
	refresh, err := combatproto.DecodeServerTarget(decodeSingleFrame(t, attackOut[0]))
	if err != nil {
		t.Fatalf("decode target refresh after fly presentation: %v", err)
	}
	if refresh.TargetVID != targetVID || refresh.HPPercent != 90 {
		t.Fatalf("expected fly presentation not to mutate combat HP before first normal hit, got %+v", refresh)
	}
	assertDamageInfoFrame(t, attackOut[1], targetVID, int32(worldruntime.TrainingDummyBootstrapDamagePerNormalAttack), "attack after fly presentation")
	if queued := flushServerFrames(t, ownerFlow); len(queued) != 0 {
		t.Fatalf("expected ordinary standing dummy hit after fly presentation to queue no CREATE_FLY, got %d", len(queued))
	}
	peerHitQueued := flushServerFrames(t, peerFlow)
	if len(peerHitQueued) != 1 {
		t.Fatalf("expected visible peer to receive only DAMAGE_INFO after dummy hit, got %d", len(peerHitQueued))
	}
	assertDamageInfoFrame(t, peerHitQueued[0], targetVID, int32(worldruntime.TrainingDummyBootstrapDamagePerNormalAttack), "peer hit after fly presentation")
}

func TestGameSessionFlowFlyTargetingPeerVisibilityAndRange(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PrimaryOwner", 0x01030391, 0x02040391, 1100, 2100, 0, 101, 201)
	watcher := peerVisibilityCharacter("PrimaryWatcher", 0x01030392, 0x02040392, 1120, 2100, 0, 102, 202)
	targetOnly := peerVisibilityCharacter("PrimaryTargetOnly", 0x01030393, 0x02040393, 1520, 2200, 0, 103, 203)
	shooterOnly := peerVisibilityCharacter("PrimaryShooterOnly", 0x01030394, 0x02040394, 800, 2000, 0, 104, 204)
	far := peerVisibilityCharacter("PrimaryFar", 0x01030395, 0x02040395, 1100, 2100, 0, 105, 205)
	far.MapIndex = bootstrapMapIndex + 1
	floor := peerVisibilityCharacter("PrimaryFloor", 0x01030396, 0x02040396, 1120, 2100, 0, 106, 206)
	floor.Points[bootstrapPlayerPointValueIndex] = 0
	players := []struct {
		name      string
		key       uint32
		character loginticket.Character
	}{
		{"primary-owner", 0x92910001, owner}, {"primary-watcher", 0x92910002, watcher},
		{"primary-target", 0x92910003, targetOnly}, {"primary-shooter", 0x92910004, shooterOnly},
		{"primary-far", 0x92910005, far}, {"primary-floor", 0x92910006, floor},
	}
	for _, player := range players {
		issuePeerTicket(t, store, player.name, player.key, player.character)
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", VisibilityMode: "radius", VisibilityRadius: 400, VisibilitySectorSize: 200}, store, nil)
	if err != nil {
		t.Fatalf("new runtime: %v", err)
	}
	actor, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, "PrimaryDummy", bootstrapMapIndex, 1200, 2200, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
	if !ok {
		t.Fatal("register dummy")
	}
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), players[0].name, players[0].key)
	defer closeSessionFlow(t, ownerFlow)
	watcherFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), players[1].name, players[1].key)
	defer closeSessionFlow(t, watcherFlow)
	targetFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), players[2].name, players[2].key)
	defer closeSessionFlow(t, targetFlow)
	shooterFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), players[3].name, players[3].key)
	defer closeSessionFlow(t, shooterFlow)
	farFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), players[4].name, players[4].key)
	defer closeSessionFlow(t, farFlow)
	floorFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), players[5].name, players[5].key)
	defer closeSessionFlow(t, floorFlow)
	flush := func() {
		flushServerFrames(t, ownerFlow)
		flushServerFrames(t, watcherFlow)
		flushServerFrames(t, targetFlow)
		flushServerFrames(t, shooterFlow)
		flushServerFrames(t, farFlow)
		flushServerFrames(t, floorFlow)
	}
	flush()
	vid := uint32(actor.EntityID)
	send := func(target uint32) [][]byte {
		out, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientFlyTargeting(combatproto.ClientFlyTargetingPacket{TargetVID: target, X: -123456, Y: 234567})))
		if err != nil {
			t.Fatalf("primary targeting: %v", err)
		}
		return out
	}
	if out := send(vid); len(out) != 0 {
		t.Fatalf("unselected: %d frames", len(out))
	}
	if selected, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: vid}))); err != nil || len(selected) != 1 {
		t.Fatalf("select: %d frames, %v", len(selected), err)
	}
	flushSelfOnlyTargetCreateNew(t, ownerFlow, "PrimaryDummy", vid)
	for _, invalid := range []uint32{0, vid + 1} {
		if out := send(invalid); len(out) != 0 {
			t.Fatalf("invalid VID %d: %d frames", invalid, len(out))
		}
	}
	if extra := flushServerFrames(t, watcherFlow); len(extra) != 0 {
		t.Fatalf("rejected requests queued %d frames", len(extra))
	}
	out := send(vid)
	if len(out) != 2 {
		t.Fatalf("accepted owner frames: %d", len(out))
	}
	if frames := flushServerFrames(t, watcherFlow); len(frames) != 2 || string(frames[0]) != string(out[0]) || string(frames[1]) != string(out[1]) {
		t.Fatalf("watcher must get identical echo and fly in order: %d frames", len(frames))
	}
	if frames := flushServerFrames(t, targetFlow); len(frames) != 1 || string(frames[0]) != string(out[1]) {
		t.Fatalf("target-only peer retains fly only: %d frames", len(frames))
	}
	if frames := flushServerFrames(t, shooterFlow); len(frames) != 0 {
		t.Fatalf("shooter-only peer: %d frames", len(frames))
	}
	if frames := flushServerFrames(t, farFlow); len(frames) != 0 {
		t.Fatalf("other-map peer: %d frames", len(frames))
	}
	if frames := flushServerFrames(t, floorFlow); len(frames) != 0 {
		t.Fatalf("zero-HP peer: %d frames", len(frames))
	}
	if _, ok := runtime.UpdateStaticActor(actor.EntityID, "PrimaryDummy", bootstrapMapIndex, 1600, 2200, 20350); !ok {
		t.Fatal("move target out of range")
	}
	flush()
	if out := send(vid); len(out) != 0 {
		t.Fatalf("out-of-range target: %d frames", len(out))
	}
	if frames := flushServerFrames(t, watcherFlow); len(frames) != 0 {
		t.Fatalf("out-of-range request queued %d frames", len(frames))
	}
}

func TestGameSessionFlowAddFlyTargetingSelectedDummyEchoesToVisiblePeer(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("AddFlyOwner", 0x01030291, 0x02040291, 1100, 2100, 0, 101, 201)
	peer := peerVisibilityCharacter("AddFlyPeer", 0x01030292, 0x02040292, 1120, 2100, 0, 102, 202)
	issuePeerTicket(t, store, "add-fly-owner", 0x91919192, owner)
	issuePeerTicket(t, store, "add-fly-peer", 0x92929293, peer)
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", VisibilityMode: "radius", VisibilityRadius: 400, VisibilitySectorSize: 200}, store, nil)
	if err != nil {
		t.Fatalf("new add-fly runtime: %v", err)
	}
	actor, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, "AddFlyDummy", bootstrapMapIndex, 1200, 2200, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
	if !ok {
		t.Fatal("register add-fly dummy")
	}
	targetVID := uint32(actor.EntityID)
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "add-fly-owner", 0x91919192)
	defer closeSessionFlow(t, ownerFlow)
	peerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "add-fly-peer", 0x92929293)
	defer closeSessionFlow(t, peerFlow)
	floorPeer := peerVisibilityCharacter("AddFlyFloor", 0x01030293, 0x02040293, 1140, 2100, 0, 103, 203)
	floorPeer.Points[bootstrapPlayerPointValueIndex] = 0
	issuePeerTicket(t, store, "add-fly-floor", 0x93939394, floorPeer)
	floorFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "add-fly-floor", 0x93939394)
	defer closeSessionFlow(t, floorFlow)
	farPeer := peerVisibilityCharacter("AddFlyFar", 0x01030294, 0x02040294, 1120, 2100, 0, 104, 204)
	farPeer.MapIndex = bootstrapMapIndex + 1
	issuePeerTicket(t, store, "add-fly-far", 0x94949495, farPeer)
	farFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "add-fly-far", 0x94949495)
	defer closeSessionFlow(t, farFlow)
	targetOnly := peerVisibilityCharacter("AddFlyTargetOnly", 0x01030295, 0x02040295, 1520, 2200, 0, 105, 205)
	issuePeerTicket(t, store, "add-fly-target-only", 0x95959596, targetOnly)
	targetOnlyFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "add-fly-target-only", 0x95959596)
	defer closeSessionFlow(t, targetOnlyFlow)
	flushServerFrames(t, ownerFlow)
	flushServerFrames(t, peerFlow)
	flushServerFrames(t, floorFlow)
	flushServerFrames(t, farFlow)
	flushServerFrames(t, targetOnlyFlow)

	add := func(vid uint32, x, y int32) [][]byte {
		t.Helper()
		out, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientAddFlyTargeting(combatproto.ClientFlyTargetingPacket{TargetVID: vid, X: x, Y: y})))
		if err != nil {
			t.Fatalf("add-fly targeting: %v", err)
		}
		return out
	}
	if out := add(targetVID, 1700, -2800); len(out) != 0 {
		t.Fatalf("unselected add-fly should fail closed: %d frames", len(out))
	}
	if selected, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: targetVID}))); err != nil || len(selected) != 1 {
		t.Fatalf("select dummy: frames=%d err=%v", len(selected), err)
	}
	flushSelfOnlyTargetCreateNew(t, ownerFlow, "AddFlyDummy", targetVID)
	for _, vid := range []uint32{0, targetVID + 1} {
		if out := add(vid, 1700, -2800); len(out) != 0 {
			t.Fatalf("invalid add-fly VID %d should fail closed: %d frames", vid, len(out))
		}
	}
	if extra := flushServerFrames(t, peerFlow); len(extra) != 0 {
		t.Fatalf("rejected add-fly queued peer frames: %d", len(extra))
	}
	for _, coords := range [][2]int32{{1700, -2800}, {0, 0}} {
		out := add(targetVID, coords[0], coords[1])
		if len(out) != 2 {
			t.Fatalf("accepted add-fly should echo and create exactly one self projectile: %d frames", len(out))
		}
		echo, err := combatproto.DecodeServerAddFlyTargeting(decodeSingleFrame(t, out[0]))
		if err != nil || echo != (combatproto.ServerFlyTargetingPacket{ShooterVID: owner.VID, TargetVID: targetVID, X: coords[0], Y: coords[1]}) {
			t.Fatalf("self add-fly echo: %+v, %v", echo, err)
		}
		fly, err := combatproto.DecodeServerCreateFly(decodeSingleFrame(t, out[1]))
		if err != nil || fly != (combatproto.ServerCreateFlyPacket{Type: bootstrapCreateFlyType, StartVID: owner.VID, EndVID: targetVID}) {
			t.Fatalf("self add-fly projectile: %+v, %v", fly, err)
		}
		if extra := flushServerFrames(t, ownerFlow); len(extra) != 0 {
			t.Fatalf("accepted add-fly queued duplicate owner frames: %d", len(extra))
		}
		if extra := flushServerFrames(t, peerFlow); len(extra) != 2 || string(extra[0]) != string(out[0]) || string(extra[1]) != string(out[1]) {
			t.Fatalf("accepted add-fly must queue echo then CREATE_FLY to peer: %d frames", len(extra))
		}
		if extra := flushServerFrames(t, floorFlow); len(extra) != 0 {
			t.Fatalf("zero-HP peer received ADD_FLY: %d frames", len(extra))
		}
		if extra := flushServerFrames(t, farFlow); len(extra) != 0 {
			t.Fatalf("out-of-visibility peer received ADD_FLY: %d frames", len(extra))
		}
		if extra := flushServerFrames(t, targetOnlyFlow); len(extra) != 1 || string(extra[0]) != string(out[1]) {
			t.Fatalf("target-only peer must receive only CREATE_FLY: %d frames", len(extra))
		}
	}
	attack, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientAttack(combatproto.ClientAttackPacket{AttackType: combatproto.ClientAttackTypeNormal, TargetVID: targetVID})))
	if err != nil || len(attack) != 2 {
		t.Fatalf("ordinary first attack after add-fly: frames=%d err=%v", len(attack), err)
	}
	refresh, err := combatproto.DecodeServerTarget(decodeSingleFrame(t, attack[0]))
	if err != nil || refresh.TargetVID != targetVID || refresh.HPPercent != 90 {
		t.Fatalf("add-fly must not change target HP before first hit: %+v, %v", refresh, err)
	}
	assertDamageInfoFrame(t, attack[1], targetVID, int32(worldruntime.TrainingDummyBootstrapDamagePerNormalAttack), "hit after add-fly")
	if extra := flushServerFrames(t, peerFlow); len(extra) != 1 {
		t.Fatalf("ordinary hit should queue only peer damage-info: %d", len(extra))
	} else {
		assertDamageInfoFrame(t, extra[0], targetVID, int32(worldruntime.TrainingDummyBootstrapDamagePerNormalAttack), "peer hit after add-fly")
	}
	if _, ok := runtime.UpdateStaticActor(actor.EntityID, "AddFlyDummy", bootstrapMapIndex, 1600, 2200, 20350); !ok {
		t.Fatal("move add-fly dummy outside combat range")
	}
	flushServerFrames(t, ownerFlow)
	flushServerFrames(t, peerFlow)
	if out := add(targetVID, 1700, -2800); len(out) != 0 {
		t.Fatalf("out-of-range add-fly must fail closed: %d frames", len(out))
	}
	if _, ok := runtime.UpdateStaticActor(actor.EntityID, "AddFlyDummy", bootstrapMapIndex, 50000, 50000, 20350); !ok {
		t.Fatal("move add-fly dummy outside visibility and combat range")
	}
	flushServerFrames(t, ownerFlow)
	flushServerFrames(t, peerFlow)
	if out := add(targetVID, 1700, -2800); len(out) != 0 {
		t.Fatalf("no add-fly after selected target leaves visibility: %d frames", len(out))
	}
	if extra := flushServerFrames(t, peerFlow); len(extra) != 0 {
		t.Fatalf("invisible add-fly queued peer frames: %d", len(extra))
	}
}

// blockingFlySink holds the peer enqueue open while a visibility change competes
// for the registry lock. Each call records one indivisible pending-frame batch.
type blockingFlySink struct {
	delegate worldruntime.SessionFrameSink
	entered  chan [][]byte
	release  chan struct{}
}

func (s *blockingFlySink) Enqueue(frames [][]byte) {
	s.entered <- frames
	<-s.release
	s.delegate.Enqueue(frames)
}

func TestAddFlyPeerBatchIsAtomicAgainstVisibilityChange(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("AtomicFlyOwner", 0x01030281, 0x02040281, 1100, 2100, 0, 101, 201)
	peer := peerVisibilityCharacter("AtomicFlyPeer", 0x01030282, 0x02040282, 1120, 2100, 0, 102, 202)
	issuePeerTicket(t, store, "atomic-fly-owner", 0x91919081, owner)
	issuePeerTicket(t, store, "atomic-fly-peer", 0x92929082, peer)
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", VisibilityMode: "radius", VisibilityRadius: 400, VisibilitySectorSize: 200}, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	actor, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, "AtomicFlyDummy", bootstrapMapIndex, 1200, 2200, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
	if !ok {
		t.Fatal("register dummy")
	}
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "atomic-fly-owner", 0x91919081)
	defer closeSessionFlow(t, ownerFlow)
	peerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "atomic-fly-peer", 0x92929082)
	defer closeSessionFlow(t, peerFlow)
	flushServerFrames(t, ownerFlow)
	flushServerFrames(t, peerFlow)
	vid := uint32(actor.EntityID)
	if out, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: vid}))); err != nil || len(out) != 1 {
		t.Fatalf("select: %d %v", len(out), err)
	}
	flushSelfOnlyTargetCreateNew(t, ownerFlow, "AtomicFlyDummy", vid)
	peerEntity, ok := runtime.sharedWorld.entities.PlayerByVID(peer.VID)
	if !ok {
		t.Fatal("peer entity missing")
	}
	entry, ok := runtime.sharedWorld.sessionDirectory.Lookup(peerEntity.Entity.ID)
	if !ok || entry.FrameSink == nil {
		t.Fatal("peer sink missing")
	}
	sink := &blockingFlySink{delegate: entry.FrameSink, entered: make(chan [][]byte, 2), release: make(chan struct{})}
	entry.FrameSink = sink
	if !runtime.sharedWorld.sessionDirectory.Replace(peerEntity.Entity.ID, entry) {
		t.Fatal("replace peer sink")
	}
	released := false
	defer func() {
		if !released {
			close(sink.release)
		}
	}()
	frame := decodeSingleFrame(t, combatproto.EncodeClientAddFlyTargeting(combatproto.ClientFlyTargetingPacket{TargetVID: vid}))
	done := make(chan struct{})
	go func() { defer close(done); _, _ = ownerFlow.HandleClientFrame(frame) }()
	var batch [][]byte
	select {
	case batch = <-sink.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("peer enqueue not reached")
	}
	// Start a competing target visibility transition while the batch is held.
	moveStarted := make(chan struct{})
	moveDone := make(chan bool, 1)
	go func() {
		close(moveStarted)
		_, ok := runtime.UpdateStaticActor(actor.EntityID, "AtomicFlyDummy", bootstrapMapIndex, 50000, 50000, 20350)
		moveDone <- ok
	}()
	<-moveStarted
	if runtime.sharedWorld.mu.TryLock() {
		runtime.sharedWorld.mu.Unlock()
		t.Error("visibility changed outside registry lock")
	}
	if len(batch) != 2 {
		t.Errorf("peer enqueue must contain echo and fly in one batch, got %d", len(batch))
	}
	close(sink.release)
	released = true
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("add-fly did not finish")
	}
	select {
	case ok := <-moveDone:
		if !ok {
			t.Error("visibility transition failed")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("visibility transition did not finish")
	}
}

func TestGameSessionFlowAddFlyTargetingZeroHPOwnerFailsClosed(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("AddFlyFloor", 0x01030293, 0x02040293, 1100, 2100, 0, 101, 201)
	owner.Points[bootstrapPlayerPointValueIndex] = 0
	issuePeerTicket(t, store, "add-fly-floor", 0x93939394, owner)
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
	if err != nil {
		t.Fatalf("new floor runtime: %v", err)
	}
	actor, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, "FloorAddFlyDummy", bootstrapMapIndex, 1200, 2200, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
	if !ok {
		t.Fatal("register floor add-fly dummy")
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "add-fly-floor", 0x93939394)
	defer closeSessionFlow(t, flow)
	flushServerFrames(t, flow)
	vid := uint32(actor.EntityID)
	if selected, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: vid}))); err != nil || len(selected) != 0 {
		t.Fatalf("zero-HP selection must fail closed: frames=%d err=%v", len(selected), err)
	}
	if out, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientAddFlyTargeting(combatproto.ClientFlyTargetingPacket{TargetVID: vid, X: 1700, Y: -2800}))); err != nil || len(out) != 0 {
		t.Fatalf("zero-HP add-fly must fail closed: frames=%d err=%v", len(out), err)
	}
	if extra := flushServerFrames(t, flow); len(extra) != 0 {
		t.Fatalf("zero-HP add-fly queued frames: %d", len(extra))
	}
}

func TestGameSessionFlowSelectedKillingHitEmitsSelfOnlyCreateFlyBeforeReward(t *testing.T) {
	const profile = "fly_killing_hit_profile"
	if !worldruntime.RegisterStaticActorCombatProfile(profile, worldruntime.StaticActorCombatProfileDefaults{
		MaxHP: 2, DamagePerNormalAttack: 1,
		RespawnDelay: worldruntime.PracticeMobBootstrapRespawnDelay,
		DeathReward:  worldruntime.StaticActorDeathReward{Experience: 7},
	}) {
		t.Fatal("register killing-hit fly test profile")
	}
	t.Cleanup(func() { worldruntime.UnregisterStaticActorCombatProfileForTest(profile) })

	store := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("FlyKiller", 0x01030194, 0x02040194, 1100, 2100, 0, 101, 201)
	peer := peerVisibilityCharacter("FlyWitness", 0x01030195, 0x02040195, 1120, 2100, 0, 102, 202)
	floorPeer := peerVisibilityCharacter("FlyFloorWitness", 0x01030197, 0x02040197, 1140, 2100, 0, 103, 203)
	floorPeer.Points[bootstrapPlayerPointValueIndex] = 0
	distantPeer := peerVisibilityCharacter("FlyDistantWitness", 0x01030198, 0x02040198, 50000, 50000, 0, 104, 204)
	distantPeer.MapIndex = bootstrapMapIndex + 1
	issuePeerTicket(t, store, "fly-killer", 0x94949494, owner)
	issuePeerTicket(t, store, "fly-witness", 0x95959595, peer)
	issuePeerTicket(t, store, "fly-floor-witness", 0x97979797, floorPeer)
	issuePeerTicket(t, store, "fly-distant-witness", 0x98989898, distantPeer)
	accounts := accountstore.NewFileStore(t.TempDir())
	for _, entry := range []struct {
		login     string
		character loginticket.Character
	}{{"fly-killer", owner}, {"fly-witness", peer}, {"fly-floor-witness", floorPeer}, {"fly-distant-witness", distantPeer}} {
		if err := accounts.Save(accountstore.Account{Login: entry.login, Empire: entry.character.Empire, Characters: []loginticket.Character{entry.character}}); err != nil {
			t.Fatalf("seed fly account %s: %v", entry.login, err)
		}
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, accounts)
	if err != nil {
		t.Fatalf("new fly runtime: %v", err)
	}
	now := time.Unix(1_700_000_800, 0)
	runtime.now = func() time.Time { return now }
	actor, ok := runtime.sharedWorld.registerStaticActor(0, "FlyKillMob", bootstrapMapIndex, 1200, 2200, 20350, "", "", profile, "fly.kill.mob", worldruntime.StaticActorDeathReward{})
	if !ok {
		t.Fatal("register fly killing-hit actor")
	}
	targetVID := uint32(actor.EntityID)
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "fly-killer", 0x94949494)
	defer closeSessionFlow(t, ownerFlow)
	peerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "fly-witness", 0x95959595)
	defer closeSessionFlow(t, peerFlow)
	floorFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "fly-floor-witness", 0x97979797)
	defer closeSessionFlow(t, floorFlow)
	distantFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "fly-distant-witness", 0x98989898)
	defer closeSessionFlow(t, distantFlow)
	flushServerFrames(t, ownerFlow)
	flushServerFrames(t, peerFlow)
	flushServerFrames(t, floorFlow)
	flushServerFrames(t, distantFlow)

	attack := func(attackType uint8) [][]byte {
		t.Helper()
		out, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientAttack(combatproto.ClientAttackPacket{AttackType: attackType, TargetVID: targetVID})))
		if err != nil {
			t.Fatalf("attack fly mob: %v", err)
		}
		return out
	}
	if out := attack(combatproto.ClientAttackTypeNormal); len(out) != 0 {
		t.Fatalf("unselected attack must fail closed, got %d frames", len(out))
	}
	if selected, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: targetVID}))); err != nil || len(selected) != 1 {
		t.Fatalf("select fly mob: %d frames, %v", len(selected), err)
	}
	flushSelfOnlyTargetCreateNew(t, ownerFlow, "FlyKillMob", targetVID)
	if out := attack(99); len(out) != 0 {
		t.Fatalf("unsupported attack must fail closed, got %d frames", len(out))
	}
	for _, raw := range [][]byte{
		combatproto.EncodeClientFlyTargeting(combatproto.ClientFlyTargetingPacket{TargetVID: targetVID + 1}),
		combatproto.EncodeClientAddFlyTargeting(combatproto.ClientFlyTargetingPacket{TargetVID: targetVID + 1}),
	} {
		out, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, raw))
		if err != nil || len(out) != 0 {
			t.Fatalf("unsupported fly intent must fail closed: frames=%d err=%v", len(out), err)
		}
	}
	if extra := flushServerFrames(t, peerFlow); len(extra) != 0 {
		t.Fatalf("unsupported fly intents must not queue peer frames, got %d", len(extra))
	}
	if out, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientFlyTargeting(combatproto.ClientFlyTargetingPacket{TargetVID: targetVID, X: 1200, Y: 2200}))); err != nil || len(out) != 2 {
		t.Fatalf("arm selected-target fly intent: frames=%d err=%v", len(out), err)
	}
	flushServerFrames(t, peerFlow) // pre-hit FLY_TARGETING fanout is already owned
	first := attack(combatproto.ClientAttackTypeNormal)
	if len(first) < 1 {
		t.Fatal("non-lethal hit missing TARGET")
	}
	refresh, err := combatproto.DecodeServerTarget(decodeSingleFrame(t, first[0]))
	if err != nil || refresh.TargetVID != targetVID || refresh.HPPercent != 50 {
		t.Fatalf("non-lethal hit refresh: %+v, %v", refresh, err)
	}
	for _, raw := range first {
		if _, err := combatproto.DecodeServerCreateFly(decodeSingleFrame(t, raw)); err == nil {
			t.Fatal("non-lethal hit emitted CREATE_FLY")
		}
	}
	peerFirst := flushServerFrames(t, peerFlow)
	for _, raw := range peerFirst {
		if _, err := combatproto.DecodeServerCreateFly(decodeSingleFrame(t, raw)); err == nil {
			t.Fatal("nonlethal consumed intent queued peer CREATE_FLY")
		}
	}
	flushServerFrames(t, ownerFlow)
	if out := attack(combatproto.ClientAttackTypeNormal); len(out) != 0 {
		t.Fatalf("cadence-denied attack must fail closed, got %d frames", len(out))
	}
	if extra := flushServerFrames(t, peerFlow); len(extra) != 0 {
		t.Fatalf("cadence-denied hit must not queue peer fly, got %d", len(extra))
	}
	if out, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientFlyTargeting(combatproto.ClientFlyTargetingPacket{TargetVID: targetVID, X: 1200, Y: 2200}))); err != nil || len(out) != 2 {
		t.Fatalf("arm killing-hit selected-target fly: frames=%d err=%v", len(out), err)
	}
	flushServerFrames(t, peerFlow)
	if out := attack(99); len(out) != 0 {
		t.Fatalf("rejected attack after arming must fail closed, got %d", len(out))
	}
	if extra := flushServerFrames(t, peerFlow); len(extra) != 0 {
		t.Fatalf("rejected attack after arming queued peer frames: %d", len(extra))
	}
	now = now.Add(bootstrapNormalAttackCadenceWindow)
	kill := attack(combatproto.ClientAttackTypeNormal)
	if len(kill) != 5 {
		t.Fatalf("expected DEAD, TARGET clear, DAMAGE_INFO, CREATE_FLY, EXP reward; got %d", len(kill))
	}
	dead, err := worldproto.DecodeDead(decodeSingleFrame(t, kill[0]))
	if err != nil || dead.VID != targetVID {
		t.Fatalf("killing-hit DEAD: %+v, %v", dead, err)
	}
	clear, err := combatproto.DecodeServerTarget(decodeSingleFrame(t, kill[1]))
	if err != nil || clear.TargetVID != 0 || clear.HPPercent != 0 {
		t.Fatalf("killing-hit TARGET clear: %+v, %v", clear, err)
	}
	assertDamageInfoFrame(t, kill[2], targetVID, 1, "fly killing hit")
	fly, err := combatproto.DecodeServerCreateFly(decodeSingleFrame(t, kill[3]))
	if err != nil || fly.Type != 0 || fly.StartVID != owner.VID || fly.EndVID != targetVID {
		t.Fatalf("killing-hit fly: %+v, %v", fly, err)
	}
	reward, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, kill[4]))
	if err != nil || reward.VID != owner.VID || reward.Type != bootstrapExperiencePointType || reward.Amount != 7 {
		t.Fatalf("reward after fly: %+v, %v", reward, err)
	}
	peerKill := flushServerFrames(t, peerFlow)
	if len(peerKill) != 3 {
		t.Fatalf("peer kill must queue DEAD + DAMAGE_INFO + one fly, got %d frames", len(peerKill))
	}
	if peerDead, err := worldproto.DecodeDead(decodeSingleFrame(t, peerKill[0])); err != nil || peerDead.VID != targetVID {
		t.Fatalf("peer DEAD: %+v, %v", peerDead, err)
	}
	assertDamageInfoFrame(t, peerKill[1], targetVID, 1, "fly killing peer")
	peerFly, err := combatproto.DecodeServerCreateFly(decodeSingleFrame(t, peerKill[2]))
	if err != nil || peerFly != fly {
		t.Fatalf("peer killing-hit fly must match owner fly: peer=%+v owner=%+v err=%v", peerFly, fly, err)
	}
	if extra := flushServerFrames(t, floorFlow); len(extra) != 0 {
		t.Fatalf("zero-HP peer received killing-hit frames: %d", len(extra))
	}
	if extra := flushServerFrames(t, distantFlow); len(extra) != 0 {
		t.Fatalf("out-of-visibility peer received killing-hit frames: %d", len(extra))
	}
	if extra := flushServerFrames(t, ownerFlow); len(extra) != 0 {
		t.Fatalf("owner must have no queued duplicate fly, got %d", len(extra))
	}
	now = now.Add(bootstrapNormalAttackCadenceWindow)
	if out := attack(combatproto.ClientAttackTypeNormal); len(out) != 0 {
		t.Fatalf("dead target must fail closed, got %d frames", len(out))
	}
	if out, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientFlyTargeting(combatproto.ClientFlyTargetingPacket{TargetVID: targetVID}))); err != nil || len(out) != 0 {
		t.Fatalf("fly targeting after death must fail closed: frames=%d err=%v", len(out), err)
	}
	if extra := flushServerFrames(t, peerFlow); len(extra) != 0 {
		t.Fatalf("dead target must not emit peer frames, got %d", len(extra))
	}
	if out, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientAddFlyTargeting(combatproto.ClientFlyTargetingPacket{TargetVID: targetVID}))); err != nil || len(out) != 0 {
		t.Fatalf("add-fly targeting after death must fail closed: frames=%d err=%v", len(out), err)
	}
}

func TestGameSessionFlowKillingFlyIntentDiscardsOnExplicitTargetClear(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("FlyClearer", 0x01030196, 0x02040196, 1100, 2100, 0, 101, 201)
	peer := peerVisibilityCharacter("FlyClearWatcher", 0x0103019a, 0x0204019a, 1120, 2100, 0, 102, 202)
	issuePeerTicket(t, store, "fly-clearer", 0x96969696, owner)
	issuePeerTicket(t, store, "fly-clear-watcher", 0x9a9a9a9a, peer)
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
	if err != nil {
		t.Fatalf("new fly clear runtime: %v", err)
	}
	actor, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, "FlyClearDummy", bootstrapMapIndex, 1200, 2200, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
	if !ok {
		t.Fatal("register fly clear dummy")
	}
	targetVID := uint32(actor.EntityID)
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "fly-clearer", 0x96969696)
	defer closeSessionFlow(t, flow)
	peerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "fly-clear-watcher", 0x9a9a9a9a)
	defer closeSessionFlow(t, peerFlow)
	flushServerFrames(t, flow)
	flushServerFrames(t, peerFlow)
	selectTarget := func(vid uint32) {
		t.Helper()
		out, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: vid})))
		if err != nil || (vid != 0 && len(out) != 1) {
			t.Fatalf("select fly target %d: frames=%d err=%v", vid, len(out), err)
		}
		flushServerFrames(t, flow)
	}
	selectTarget(targetVID)
	if out, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientFlyTargeting(combatproto.ClientFlyTargetingPacket{TargetVID: targetVID}))); err != nil || len(out) != 2 {
		t.Fatalf("arm fly before clear: frames=%d err=%v", len(out), err)
	}
	selectTarget(0)
	selectTarget(targetVID)
	if out, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientAddFlyTargeting(combatproto.ClientFlyTargetingPacket{TargetVID: targetVID, X: 1700, Y: -2800}))); err != nil || len(out) != 2 {
		t.Fatalf("add-fly presentation after clear: frames=%d err=%v", len(out), err)
	} else {
		if _, err := combatproto.DecodeServerAddFlyTargeting(decodeSingleFrame(t, out[0])); err != nil {
			t.Fatalf("decode add-fly after clear: %v", err)
		}
		if _, err := combatproto.DecodeServerCreateFly(decodeSingleFrame(t, out[1])); err != nil {
			t.Fatalf("decode add-fly projectile after clear: %v", err)
		}
	}
	flushServerFrames(t, peerFlow) // discard the earlier primary targeting presentation
	now := time.Unix(1_700_000_900, 0)
	runtime.now = func() time.Time { return now }
	for hit := 1; hit <= int(worldruntime.TrainingDummyBootstrapMaxHP/worldruntime.TrainingDummyBootstrapDamagePerNormalAttack); hit++ {
		out, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientAttack(combatproto.ClientAttackPacket{AttackType: combatproto.ClientAttackTypeNormal, TargetVID: targetVID})))
		if err != nil {
			t.Fatalf("attack after clear hit %d: %v", hit, err)
		}
		if hit == int(worldruntime.TrainingDummyBootstrapMaxHP/worldruntime.TrainingDummyBootstrapDamagePerNormalAttack) {
			if len(out) != 3 {
				t.Fatalf("unarmed death after explicit clear and add-fly must keep three frames, got %d", len(out))
			}
			stripTrainingDummyKillingHitDeathPrefix(t, out, targetVID, "cleared fly intent")
			peerKill := flushServerFrames(t, peerFlow)
			if len(peerKill) != 2 {
				t.Fatalf("ADD_FLY-only kill must queue only DEAD and DAMAGE_INFO, got %d", len(peerKill))
			}
			if dead, err := worldproto.DecodeDead(decodeSingleFrame(t, peerKill[0])); err != nil || dead.VID != targetVID {
				t.Fatalf("ADD_FLY-only peer DEAD: %+v %v", dead, err)
			}
			assertDamageInfoFrame(t, peerKill[1], targetVID, int32(worldruntime.TrainingDummyBootstrapDamagePerNormalAttack), "ADD_FLY-only peer kill")
		} else {
			for _, raw := range flushServerFrames(t, peerFlow) {
				if _, err := combatproto.DecodeServerCreateFly(decodeSingleFrame(t, raw)); err == nil {
					t.Fatal("unarmed nonlethal hit queued peer fly")
				}
			}
		}
		now = now.Add(bootstrapNormalAttackCadenceWindow)
	}
}

func TestGameSessionFlowPlainKillingHitQueuesNoPeerFly(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PlainFlyOwner", 0x0103019b, 0x0204019b, 1100, 2100, 0, 101, 201)
	peer := peerVisibilityCharacter("PlainFlyPeer", 0x0103019c, 0x0204019c, 1120, 2100, 0, 102, 202)
	issuePeerTicket(t, store, "plain-fly-owner", 0x9b9b9b9b, owner)
	issuePeerTicket(t, store, "plain-fly-peer", 0x9c9c9c9c, peer)
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
	if err != nil {
		t.Fatalf("new plain kill runtime: %v", err)
	}
	actor, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, "PlainFlyDummy", bootstrapMapIndex, 1200, 2200, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
	if !ok {
		t.Fatal("register plain kill dummy")
	}
	vid := uint32(actor.EntityID)
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "plain-fly-owner", 0x9b9b9b9b)
	defer closeSessionFlow(t, ownerFlow)
	peerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "plain-fly-peer", 0x9c9c9c9c)
	defer closeSessionFlow(t, peerFlow)
	flushServerFrames(t, ownerFlow)
	flushServerFrames(t, peerFlow)
	if selected, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: vid}))); err != nil || len(selected) != 1 {
		t.Fatalf("select plain dummy: frames=%d err=%v", len(selected), err)
	}
	flushSelfOnlyTargetCreateNew(t, ownerFlow, "PlainFlyDummy", vid)
	now := time.Unix(1_700_000_950, 0)
	runtime.now = func() time.Time { return now }
	for hit := 1; hit <= int(worldruntime.TrainingDummyBootstrapMaxHP/worldruntime.TrainingDummyBootstrapDamagePerNormalAttack); hit++ {
		out, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientAttack(combatproto.ClientAttackPacket{AttackType: combatproto.ClientAttackTypeNormal, TargetVID: vid})))
		if err != nil {
			t.Fatalf("plain attack %d: %v", hit, err)
		}
		if hit == int(worldruntime.TrainingDummyBootstrapMaxHP/worldruntime.TrainingDummyBootstrapDamagePerNormalAttack) {
			if len(out) != 3 {
				t.Fatalf("plain owner kill expected unchanged three frames, got %d", len(out))
			}
			stripTrainingDummyKillingHitDeathPrefix(t, out, vid, "plain peer kill")
			peerKill := flushServerFrames(t, peerFlow)
			if len(peerKill) != 2 {
				t.Fatalf("plain peer kill expected DEAD + DAMAGE_INFO without fly, got %d", len(peerKill))
			}
			if dead, err := worldproto.DecodeDead(decodeSingleFrame(t, peerKill[0])); err != nil || dead.VID != vid {
				t.Fatalf("plain peer DEAD: %+v %v", dead, err)
			}
			assertDamageInfoFrame(t, peerKill[1], vid, int32(worldruntime.TrainingDummyBootstrapDamagePerNormalAttack), "plain peer kill")
		} else {
			flushServerFrames(t, peerFlow)
		}
		now = now.Add(bootstrapNormalAttackCadenceWindow)
	}
}
