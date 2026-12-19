package minimal

import (
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	combatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/combat"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

func TestCombatMarkerFreshReentryRejectedAndReconnect(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("ReentryRetry", 0x01030101, 0x02040101, 1100, 2100, 0, 101, 201)
	issuePeerTicket(t, store, "reentry-retry", 0x11111111, owner)
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	actor, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, "RetryDummy", bootstrapMapIndex, 1200, 2200, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
	if !ok {
		t.Fatal("register actor")
	}
	vid := uint32(actor.EntityID)
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "reentry-retry", 0x11111111)
	selectTarget := func() {
		t.Helper()
		out, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: vid})))
		if err != nil || len(out) != 1 {
			t.Fatalf("select target: %d %v", len(out), err)
		}
		flushSelfOnlyTargetCreateNew(t, flow, "RetryDummy", vid)
	}
	selectTarget()
	phaseSelectForMarkerTest(t, flow)
	blocker, _ := runtime.sharedWorld.Join(owner, newPendingServerFrames(), nil)
	if blocker == 0 {
		t.Fatal("join blocker")
	}
	selectForMarkerTest(t, flow)
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err == nil {
		t.Fatal("expected rejected entry")
	}
	if got := flushServerFrames(t, flow); len(got) != 0 {
		t.Fatalf("rejected entry queued %d", len(got))
	}
	runtime.sharedWorld.Leave(blocker)
	entryForMarkerTest(t, flow)
	assertSelfOnlyTargetDelete(t, flushServerFrames(t, flow), int32(vid))
	selectTarget()
	closeSessionFlow(t, flow)
	fresh, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "reentry-retry", 0x11111111)
	defer closeSessionFlow(t, fresh)
	if got := flushServerFrames(t, fresh); len(got) != 0 {
		t.Fatalf("new socket inherited %d frames", len(got))
	}
	phaseSelectForMarkerTest(t, fresh)
	selectForMarkerTest(t, fresh)
	entryForMarkerTest(t, fresh)
	if got := flushServerFrames(t, fresh); len(got) != 0 {
		t.Fatalf("new socket invented %d frames", len(got))
	}
}
