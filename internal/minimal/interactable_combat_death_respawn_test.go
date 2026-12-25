package minimal

import (
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/interactionstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	combatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/combat"
	interactproto "github.com/MikelCalvo/go-metin2-server/internal/proto/interact"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

// Characterizes handler delivery across a combat actor's death and respawn;
// it does not grant corpse interaction or change production behavior.
func TestInteractableCombatDeathRespawn(t *testing.T) {
	const profile = "qa_interactable_death_respawn"
	if !worldruntime.RegisterStaticActorCombatProfile(profile, worldruntime.StaticActorCombatProfileDefaults{
		MaxHP: 1, DamagePerNormalAttack: 1, AttackValue: 1, DefenseValue: 0,
		Level: worldruntime.TrainingDummyBootstrapLevel, Rank: worldruntime.TrainingDummyBootstrapRank,
		RespawnDelay: worldruntime.PracticeMobBootstrapRespawnDelay,
	}) {
		t.Fatal("register one-hit combat profile")
	}
	t.Cleanup(func() { worldruntime.UnregisterStaticActorCombatProfileForTest(profile) })

	store := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("TalkFighter", 0x01030b01, 0x02040b01, 1100, 2100, 0, 101, 201)
	watcher := peerVisibilityCharacter("TalkWatcher", 0x01030b02, 0x02040b02, 1300, 2300, 0, 102, 202)
	issuePeerTicket(t, store, "talk-fighter", 0xb1b1b1b1, owner)
	issuePeerTicket(t, store, "talk-watcher", 0xb2b2b2b2, watcher)
	interactions := newMemoryInteractionDefinitionStore(t, []interactionstore.Definition{{Kind: interactionstore.KindTalk, Ref: "npc:combat_talk", Text: "Stay vigilant."}})
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil, interactions)
	if err != nil {
		t.Fatalf("new runtime: %v", err)
	}
	now := time.Unix(1700005700, 0)
	runtime.now = func() time.Time { return now }
	actor, ok := runtime.RegisterStaticActorWithInteractionAndCombatProfile("TalkGuard", bootstrapMapIndex, 1200, 2200, 20350, interactionstore.KindTalk, "npc:combat_talk", profile)
	if !ok {
		t.Fatal("register combat-capable talk actor")
	}
	vid := uint32(actor.EntityID)
	ownerFlow, ownerEnter := enterGameWithLoginTicket(t, runtime.SessionFactory(), "talk-fighter", 0xb1b1b1b1)
	defer closeSessionFlow(t, ownerFlow)
	watcherFlow, watcherEnter := enterGameWithLoginTicket(t, runtime.SessionFactory(), "talk-watcher", 0xb2b2b2b2)
	defer closeSessionFlow(t, watcherFlow)
	for name, frames := range map[string][][]byte{"owner": ownerEnter, "watcher": watcherEnter} {
		visible := false
		for _, raw := range frames {
			if add, err := worldproto.DecodeCharacterAdd(decodeSingleFrame(t, raw)); err == nil && add.VID == vid {
				visible = true
			}
		}
		if !visible {
			t.Fatalf("actor missing from %s bootstrap", name)
		}
	}
	_ = flushServerFrames(t, ownerFlow)
	_ = flushServerFrames(t, watcherFlow)
	request := decodeSingleFrame(t, interactproto.EncodeRequest(interactproto.RequestPacket{TargetVID: vid}))
	interact := func(want string) {
		t.Helper()
		out, err := ownerFlow.HandleClientFrame(request)
		if err != nil || len(out) != 1 {
			t.Fatalf("interaction: frames=%d err=%v", len(out), err)
		}
		delivery, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
		if err != nil || delivery.Type != chatproto.ChatTypeInfo || delivery.VID != 0 || delivery.Empire != 0 || delivery.Message != want {
			t.Fatalf("interaction delivery=%+v err=%v, want %q", delivery, err, want)
		}
		if queued := flushServerFrames(t, ownerFlow); len(queued) != 0 {
			t.Fatalf("interaction queued %d owner frames", len(queued))
		}
		if queued := flushServerFrames(t, watcherFlow); len(queued) != 0 {
			t.Fatalf("interaction queued %d watcher frames", len(queued))
		}
	}
	interact("TalkGuard:\nStay vigilant.")
	// Let the live interaction cooldown expire before attacking, so a dead-target
	// rejection exercises the handler rather than the session cooldown guard.
	now = now.Add(staticActorInteractionCooldown)

	selected, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: vid})))
	if err != nil || len(selected) != 1 {
		t.Fatalf("select: frames=%d err=%v", len(selected), err)
	}
	drainAcceptedTargetCreateNewIfQueued(t, ownerFlow)
	attack, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientAttack(combatproto.ClientAttackPacket{AttackType: combatproto.ClientAttackTypeNormal, TargetVID: vid})))
	if err != nil {
		t.Fatalf("attack: %v", err)
	}
	deadFrame := false
	for _, raw := range attack {
		if dead, err := worldproto.DecodeDead(decodeSingleFrame(t, raw)); err == nil && dead.VID == vid {
			deadFrame = true
		}
	}
	if !deadFrame {
		t.Fatalf("attack did not emit target DEAD among %d frames", len(attack))
	}
	_ = flushServerFrames(t, ownerFlow)
	_ = flushServerFrames(t, watcherFlow)
	deadActor, ok := runtime.StaticActor(actor.EntityID)
	if !ok || !deadActor.Dead {
		t.Fatalf("expected dead actor: %+v ok=%v", deadActor, ok)
	}
	respawn, ok := runtime.StaticActorRespawn(actor.EntityID)
	if !ok || !respawn.ReadyAt.After(now) {
		t.Fatalf("expected future respawn: %+v ok=%v", respawn, ok)
	}
	interact("That target is unavailable right now.")
	now = respawn.ReadyAt.Add(-time.Millisecond)
	_ = flushServerFrames(t, ownerFlow)
	_ = flushServerFrames(t, watcherFlow)
	deadActor, ok = runtime.StaticActor(actor.EntityID)
	if !ok || !deadActor.Dead {
		t.Fatalf("expected still dead before deadline: %+v ok=%v", deadActor, ok)
	}
	now = respawn.ReadyAt
	ownerRebuild := flushServerFrames(t, ownerFlow)
	watcherRebuild := flushServerFrames(t, watcherFlow)
	if len(ownerRebuild) != 4 || len(watcherRebuild) != 4 {
		t.Fatalf("respawn rebuild: owner=%d watcher=%d", len(ownerRebuild), len(watcherRebuild))
	}
	live, ok := runtime.StaticActor(actor.EntityID)
	if !ok || live.Dead || live.CombatHPPercent != 100 {
		t.Fatalf("expected restored actor: %+v ok=%v", live, ok)
	}
	interact("TalkGuard:\nStay vigilant.")
}
