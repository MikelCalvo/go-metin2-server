package minimal

import (
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	movep "github.com/MikelCalvo/go-metin2-server/internal/proto/move"
	"github.com/MikelCalvo/go-metin2-server/internal/staticstore"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

func TestRoamRetryAfterTransientSaveFailure(t *testing.T) {
	const profile = "practice_roam_retry"
	const delay = 2 * time.Second
	if !worldruntime.RegisterStaticActorCombatProfile(profile, worldruntime.StaticActorCombatProfileDefaults{MaxHP: 24, AttackValue: 8, DefenseValue: 2, RespawnDelay: time.Second, RoamDelay: delay, MaxStep: 50}) {
		t.Fatal("register profile")
	}
	t.Cleanup(func() { worldruntime.UnregisterStaticActorCombatProfileForTest(profile) })
	now := time.Unix(1700004800, 0)
	tickets := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("RetryWatcher", 0x01030363, 0x02040363, 2050, 2800, 0, 121, 221)
	owner.MapIndex = 42
	issuePeerTicket(t, tickets, "retry-watcher", 0xe5e5e5e5, owner)
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", VisibilityMode: "radius", VisibilityRadius: 400, VisibilitySectorSize: 200}, tickets, nil)
	if err != nil {
		t.Fatal(err)
	}
	runtime.now = func() time.Time { return now }
	home := &worldruntime.PositionSnapshot{MapIndex: 42, X: 1700, Y: 2800}
	actor, ok := runtime.registerStaticActorWithInteractionCombatProfileSpawnGroupRefHomeAndReward("Retry", 42, 1700, 2800, 20350, "", "", profile, "practice.retry", home, worldruntime.StaticActorDeathReward{})
	if !ok {
		t.Fatal("register actor")
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "retry-watcher", 0xe5e5e5e5)
	defer closeSessionFlow(t, flow)
	flushServerFrames(t, flow)
	backend := &failOnSaveStaticActorStore{delegate: staticstore.NewMemoryStore(), failOnSave: 1}
	runtime.staticStore = backend
	now = now.Add(delay)
	if frames := flushServerFrames(t, flow); len(frames) != 0 {
		t.Fatalf("failed save published %d frames", len(frames))
	}
	still, ok := runtime.SpawnGroup(actor.EntityID)
	if !ok || still.X != 1700 || still.SpawnLeash.Status != worldruntime.SpawnLeashStatusAtHome {
		t.Fatalf("failed save changed actor: %+v", still)
	}
	if backend.saveCalls != 1 {
		t.Fatalf("expected one failed save, got %d", backend.saveCalls)
	}
	if frames := flushServerFrames(t, flow); len(frames) != 0 || backend.saveCalls != 1 {
		t.Fatalf("immediate retry: frames=%d saves=%d", len(frames), backend.saveCalls)
	}
	now = now.Add(delay)
	frames := flushServerFrames(t, flow)
	moves := 0
	for _, raw := range frames {
		move, err := movep.DecodeMoveAck(decodeSingleFrame(t, raw))
		if err == nil && move.VID == uint32(actor.EntityID) && move.X == 1750 && move.Y == 2800 {
			moves++
		}
	}
	moved, ok := runtime.SpawnGroup(actor.EntityID)
	if !ok || moved.X != 1750 || moves != 1 || backend.saveCalls != 2 {
		t.Fatalf("retry lost: actor=%+v moves=%d saves=%d", moved, moves, backend.saveCalls)
	}
}

func TestIdleRoamOptInAndZeroDelay(t *testing.T) {
	const active = "practice_roam_new"
	const still = "practice_roam_zero"
	for _, tc := range []struct {
		name  string
		delay time.Duration
	}{{active, 2 * time.Second}, {still, 0}} {
		if !worldruntime.RegisterStaticActorCombatProfile(tc.name, worldruntime.StaticActorCombatProfileDefaults{MaxHP: 24, AttackValue: 8, DefenseValue: 2, RespawnDelay: time.Second, RoamDelay: tc.delay, MaxStep: 50}) {
			t.Fatalf("register %s", tc.name)
		}
		name := tc.name
		t.Cleanup(func() { worldruntime.UnregisterStaticActorCombatProfileForTest(name) })
	}
	now := time.Unix(1700004800, 0)
	store := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("RoamWatcher", 0x01030363, 0x02040363, 2050, 2800, 0, 121, 221)
	owner.MapIndex = 42
	issuePeerTicket(t, store, "roam-watcher", 0xe5e5e5e5, owner)
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", VisibilityMode: "radius", VisibilityRadius: 400, VisibilitySectorSize: 200}, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	runtime.now = func() time.Time { return now }
	home := &worldruntime.PositionSnapshot{MapIndex: 42, X: 1700, Y: 2800}
	actor, ok := runtime.registerStaticActorWithInteractionCombatProfileSpawnGroupRefHomeAndReward("Roamer", 42, 1700, 2800, 20350, "", "", active, "practice.roamer", home, worldruntime.StaticActorDeathReward{})
	if !ok {
		t.Fatal("register roaming actor")
	}
	otherHome := &worldruntime.PositionSnapshot{MapIndex: 42, X: 1900, Y: 2800}
	other, ok := runtime.registerStaticActorWithInteractionCombatProfileSpawnGroupRefHomeAndReward("Still", 42, 1900, 2800, 20350, "", "", still, "practice.still", otherHome, worldruntime.StaticActorDeathReward{})
	if !ok {
		t.Fatal("register stationary actor")
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "roam-watcher", 0xe5e5e5e5)
	defer closeSessionFlow(t, flow)
	flushServerFrames(t, flow)
	now = now.Add(2 * time.Second)
	frames := flushServerFrames(t, flow)
	moves := 0
	for _, raw := range frames {
		move, err := movep.DecodeMoveAck(decodeSingleFrame(t, raw))
		if err == nil && move.VID == uint32(actor.EntityID) {
			moves++
			if move.X != 1750 || move.Y != 2800 {
				t.Fatalf("move=%+v", move)
			}
		}
	}
	if moves != 1 {
		t.Fatalf("expected one retained MOVE, got %d", moves)
	}
	moved, ok := runtime.SpawnGroup(actor.EntityID)
	if !ok || moved.X != 1750 || moved.SpawnLeash.Status != worldruntime.SpawnLeashStatusWithinRadius {
		t.Fatalf("moved=%+v", moved)
	}
	stationary, ok := runtime.SpawnGroup(other.EntityID)
	if !ok || stationary.X != 1900 || stationary.SpawnLeash.Status != worldruntime.SpawnLeashStatusAtHome {
		t.Fatalf("stationary=%+v", stationary)
	}
}
