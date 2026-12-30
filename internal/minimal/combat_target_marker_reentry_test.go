package minimal

import (
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	combatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/combat"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

func TestTargetMarkerSameSocketReentry(t *testing.T) {
	for _, tc := range []struct {
		name, actorName string
		pending, stale  bool
	}{
		{name: "marked", actorName: "Dummy"},
		{name: "pending-create", actorName: "Dummy", pending: true},
		{name: "failed-create", actorName: "ActorNameExactlyThirtyThreeBytes!"},
		{name: "stale-owner", actorName: "Dummy", stale: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := loginticket.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("ReentryOwner", 0x01030901, 0x02040901, 1100, 2100, 0, 101, 201)
			peer := peerVisibilityCharacter("ReentryPeer", 0x01030902, 0x02040902, 1120, 2100, 0, 102, 202)
			issuePeerTicket(t, store, "reentry-owner", 0xC9010101, owner)
			issuePeerTicket(t, store, "reentry-peer", 0xC9020202, peer)
			runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
			if err != nil {
				t.Fatal(err)
			}
			actor, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, tc.actorName, bootstrapMapIndex, 1200, 2200, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
			if !ok {
				t.Fatal("register dummy")
			}
			vid := uint32(actor.EntityID)
			flow, firstEnter := enterGameWithLoginTicket(t, runtime.SessionFactory(), "reentry-owner", 0xC9010101)
			defer closeSessionFlow(t, flow)
			peerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "reentry-peer", 0xC9020202)
			defer closeSessionFlow(t, peerFlow)
			flushServerFrames(t, flow)
			flushServerFrames(t, peerFlow)
			ack, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: vid})))
			if err != nil || len(ack) != 1 {
				t.Fatalf("select: %d %v", len(ack), err)
			}
			if !tc.pending {
				flushServerFrames(t, flow)
			}
			// Non-talking command is rejected and must not consume the marker.
			rejected, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeShout, Message: "/phase_select"})))
			if err != nil || len(rejected) != 0 {
				t.Fatalf("rejected command: %d %v", len(rejected), err)
			}
			if tc.stale {
				runtime.sharedWorld.mu.Lock()
				entry, ok := runtime.sharedWorld.entities.PlayerByVID(owner.VID)
				if !ok {
					runtime.sharedWorld.mu.Unlock()
					t.Fatal("missing owner")
				}
				_, ok = runtime.sharedWorld.sessionDirectory.Remove(entry.Entity.ID)
				runtime.sharedWorld.mu.Unlock()
				if !ok {
					t.Fatal("remove session hook")
				}
			}
			out, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/phase_select"})))
			if err != nil || len(out) != 1 {
				t.Fatalf("phase_select: %d %v", len(out), err)
			}
			frames := flushServerFrames(t, flow)
			want := 0
			if tc.actorName == "Dummy" && !tc.stale {
				want = 1
				if tc.pending {
					want++
				}
			}
			if len(frames) != want {
				t.Fatalf("pending frames after reset: got %d want %d", len(frames), want)
			}
			if tc.pending {
				create, err := combatproto.DecodeServerTargetCreateNew(decodeSingleFrame(t, frames[0]))
				if err != nil || create.VID != vid {
					t.Fatalf("pending create: %+v %v", create, err)
				}
				frames = frames[1:]
			}
			if want > 0 {
				assertSelfOnlyTargetDelete(t, frames, int32(vid))
			}
			for _, raw := range flushServerFrames(t, peerFlow) {
				if _, err := combatproto.DecodeServerTargetDelete(decodeSingleFrame(t, raw)); err == nil {
					t.Fatal("peer received marker delete")
				}
			}
			// A failed character selection cannot enqueue another delete or prevent retry.
			if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 255}))); err == nil {
				t.Fatal("invalid character selection accepted")
			}
			if got := flushServerFrames(t, flow); len(got) != 0 {
				t.Fatalf("rejected reentry queued %d frames", len(got))
			}
			if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 0}))); err != nil {
				t.Fatal(err)
			}
			reenter, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame()))
			if err != nil {
				t.Fatal(err)
			}
			if len(reenter) < len(firstEnter) {
				t.Fatalf("fresh burst shrank: %d < %d", len(reenter), len(firstEnter))
			}
			if got := flushServerFrames(t, flow); len(got) != 0 {
				t.Fatalf("unexpected frames after reentry: %d", len(got))
			}
			attack, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientAttack(combatproto.ClientAttackPacket{AttackType: combatproto.ClientAttackTypeNormal, TargetVID: vid})))
			if err != nil || len(attack) != 0 {
				t.Fatalf("stale attack: %d %v", len(attack), err)
			}
			_, err = flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/phase_select"})))
			if err != nil {
				t.Fatal(err)
			}
			if got := flushServerFrames(t, flow); len(got) != 0 {
				t.Fatalf("repeated reset queued %d", len(got))
			}
		})
	}
}
