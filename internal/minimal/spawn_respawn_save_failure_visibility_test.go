package minimal

// Contract (characterization, no production change): a real killing hit leaves a
// spawn-backed mob dead and scheduled. At its controlled deadline, a failed
// static snapshot save must leave the corpse and deadline intact and publish no
// observer visibility rebuild. Restoring persistence and retrying produces one
// delete/add/info/update rebuild at authored home, clears the deadline, and a
// later drain produces no duplicate frames. This exercises in-process sessions,
// not a real client or daemon restart.

import (
	"errors"
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/contentbundle"
	"github.com/MikelCalvo/go-metin2-server/internal/interactionstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/staticstore"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

type respawnVisibilityFailStore struct {
	staticstore.Store
	attempts int
}

func (s *respawnVisibilityFailStore) Save(_ staticstore.Snapshot) error {
	s.attempts++
	return errors.New("forced respawn snapshot save failure")
}

func TestSpawnRespawnSaveFailureDefersObserverVisibilityUntilRetry(t *testing.T) {
	tickets := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("RespawnSaveOwner", 0x01030b01, 0x02040b01, 1850, 2800, 0, 101, 201)
	watcher := peerVisibilityCharacter("RespawnSaveWatcher", 0x01030b02, 0x02040b02, 1450, 2800, 0, 102, 202)
	owner.MapIndex, watcher.MapIndex = 42, 42
	owner.Points[bootstrapPlayerPointValueIndex], watcher.Points[bootstrapPlayerPointValueIndex] = 50, 50
	issuePeerTicket(t, tickets, "respawn-save-owner", 0xa2a2a2a1, owner)
	issuePeerTicket(t, tickets, "respawn-save-watcher", 0xa2a2a2a2, watcher)

	store := staticstore.NewMemoryStore()
	now := time.Unix(1700005900, 0)
	runtime, err := newGameRuntimeWithAccountStoreAndContentStores(config.Service{
		LegacyAddr: ":13000", PublicAddr: "127.0.0.1", VisibilityMode: "radius", VisibilityRadius: 800, VisibilitySectorSize: 200,
	}, tickets, nil, store, interactionstore.NewMemoryStore())
	if err != nil {
		t.Fatalf("new runtime: %v", err)
	}
	runtime.now = func() time.Time { return now }
	const ref, profile = "practice.respawn_visibility_save_failure", "qa_respawn_visibility_save_failure"
	worldruntime.UnregisterStaticActorCombatProfileForTest(profile)
	t.Cleanup(func() { worldruntime.UnregisterStaticActorCombatProfileForTest(profile) })
	if _, err := runtime.ImportContentBundle(contentbundle.Bundle{
		SpawnGroups:    []contentbundle.SpawnGroup{{Ref: ref, Name: "RespawnSaveMob", MapIndex: 42, X: 1700, Y: 2800, RaceNum: 20350, CombatProfile: profile}},
		CombatProfiles: []worldruntime.StaticActorCombatProfileSnapshot{syncRespawnOneHitProfile(profile)},
	}); err != nil {
		t.Fatalf("import mob: %v", err)
	}
	actor, ok := runtime.SpawnGroupByRef(ref)
	if !ok || actor.Dead {
		t.Fatalf("expected live spawn: ok=%v actor=%+v", ok, actor)
	}
	if _, ok := runtime.UpdateStaticActor(actor.EntityID, "RespawnSaveMob", 42, 1800, 2800, 20350); !ok {
		t.Fatal("displace spawn within leash")
	}

	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "respawn-save-owner", 0xa2a2a2a1)
	defer closeSessionFlow(t, ownerFlow)
	watcherFlow, enter := enterGameWithLoginTicket(t, runtime.SessionFactory(), "respawn-save-watcher", 0xa2a2a2a2)
	defer closeSessionFlow(t, watcherFlow)
	vid := uint32(actor.EntityID)
	seen := false
	for _, frame := range enter {
		if add, err := worldproto.DecodeCharacterAdd(decodeSingleFrame(t, frame)); err == nil && add.VID == vid && add.X == 1800 && add.Y == 2800 {
			seen = true
		}
	}
	if !seen {
		t.Fatal("observer did not see live displaced mob")
	}
	_ = flushServerFrames(t, ownerFlow)
	_ = flushServerFrames(t, watcherFlow)
	killVisibleSpawnGroup(t, ownerFlow, actor)
	deathFrames := flushServerFrames(t, watcherFlow)
	seenDeath := false
	for _, frame := range deathFrames {
		if dead, err := worldproto.DecodeDead(decodeSingleFrame(t, frame)); err == nil && dead.VID == vid {
			seenDeath = true
		}
	}
	if !seenDeath {
		t.Fatal("observer did not receive the real killing hit's death frame")
	}
	_ = flushServerFrames(t, ownerFlow)
	corpse, ok := runtime.SpawnGroup(actor.EntityID)
	if !ok || !corpse.Dead || corpse.X != 1800 || corpse.Y != 2800 {
		t.Fatalf("expected displaced corpse: ok=%v actor=%+v", ok, corpse)
	}
	pending, ok := runtime.StaticActorRespawn(actor.EntityID)
	if !ok || pending.ReadyAt.IsZero() || !pending.ReadyAt.After(now) {
		t.Fatalf("expected future deadline: ok=%v pending=%+v", ok, pending)
	}

	failing := &respawnVisibilityFailStore{Store: store}
	runtime.staticStore = failing
	now = pending.ReadyAt
	// Keep failing across the observer's drain: a drain can itself retry due work.
	runtime.flushReadyStaticActorRespawns()
	if frames := flushServerFrames(t, watcherFlow); len(frames) != 0 {
		t.Fatalf("failed save published observer frames: %d", len(frames))
	}
	if failing.attempts == 0 {
		t.Fatal("expected an attempted static snapshot save")
	}
	corpse, ok = runtime.SpawnGroup(actor.EntityID)
	if !ok || !corpse.Dead || corpse.X != 1800 || corpse.Y != 2800 {
		t.Fatalf("failed save changed corpse: ok=%v actor=%+v", ok, corpse)
	}
	afterFailure, ok := runtime.StaticActorRespawn(actor.EntityID)
	if !ok || !afterFailure.ReadyAt.Equal(pending.ReadyAt) || afterFailure.RemainingMs != 0 {
		t.Fatalf("failed save lost due deadline: ok=%v pending=%+v", ok, afterFailure)
	}

	runtime.staticStore = store
	frames := flushServerFrames(t, watcherFlow)
	if len(frames) != 4 {
		t.Fatalf("expected exactly one delete/add/info/update rebuild, got %d frames", len(frames))
	}
	deleted, err := worldproto.DecodeCharacterDeleteNotice(decodeSingleFrame(t, frames[0]))
	if err != nil || deleted.VID != vid {
		t.Fatalf("invalid rebuild delete: packet=%+v err=%v", deleted, err)
	}
	added, err := worldproto.DecodeCharacterAdd(decodeSingleFrame(t, frames[1]))
	if err != nil || added.VID != vid || added.X != 1700 || added.Y != 2800 || added.RaceNum != 20350 {
		t.Fatalf("invalid rebuild add: packet=%+v err=%v", added, err)
	}
	info, err := worldproto.DecodeCharacterAdditionalInfo(decodeSingleFrame(t, frames[2]))
	if err != nil || info.VID != vid || info.Name != "RespawnSaveMob" {
		t.Fatalf("invalid rebuild info: packet=%+v err=%v", info, err)
	}
	update, err := worldproto.DecodeCharacterUpdate(decodeSingleFrame(t, frames[3]))
	if err != nil || update.VID != vid {
		t.Fatalf("invalid rebuild update: packet=%+v err=%v", update, err)
	}
	live, ok := runtime.SpawnGroup(actor.EntityID)
	if !ok || live.Dead || live.X != 1700 || live.Y != 2800 || live.CombatHPPercent != 100 {
		t.Fatalf("retry did not restore live actor at home: ok=%v actor=%+v", ok, live)
	}
	if pending, ok := runtime.StaticActorRespawn(actor.EntityID); ok {
		t.Fatalf("retry left pending deadline: %+v", pending)
	}
	if frames := flushServerFrames(t, watcherFlow); len(frames) != 0 {
		t.Fatalf("later drain duplicated observer frames: %d", len(frames))
	}
}
