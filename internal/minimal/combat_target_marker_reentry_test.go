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

func TestTargetMarkerPipelinedSocketReentryOrdering(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("PipeOwner", 0x01030901, 0x02040901, 1100, 2100, 0, 101, 201)
	issuePeerTicket(t, store, "pipe-owner", 0xC9010101, owner)
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	actor, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, "Dummy", bootstrapMapIndex, 1200, 2200, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
	if !ok {
		t.Fatal("register dummy")
	}
	vid := uint32(actor.EntityID)
	flow, first := enterGameWithLoginTicket(t, runtime.SessionFactory(), "pipe-owner", 0xC9010101)
	flushServerFrames(t, flow)
	conn, cancel, errCh := serveStartedFlowOverPlainTCP(t, flow)
	defer stopPlainTCPServer(t, conn, cancel, errCh)
	client := newPlainTCPTestClient(conn)
	payload := combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: vid})
	payload = append(payload, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/phase_select"})...)
	payload = append(payload, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 0})...)
	payload = append(payload, worldproto.EncodeEnterGame()...)
	client.writeFrame(t, payload)
	ack := client.readFrame(t)
	if p, err := combatproto.DecodeServerTarget(ack); err != nil || p.TargetVID != vid {
		t.Fatalf("target ack: %+v %v", p, err)
	}
	// The existing phase response precedes pending marker frames; both marker
	// frames must be written before the subsequent character-select response.
	client.readFrame(t)
	create := client.readFrame(t)
	if p, err := combatproto.DecodeServerTargetCreateNew(create); err != nil || p.VID != vid {
		t.Fatalf("pending create before reentry: %+v %v", p, err)
	}
	deleted := client.readFrame(t)
	if p, err := combatproto.DecodeServerTargetDelete(deleted); err != nil || p.ID != int32(vid) {
		t.Fatalf("delete before reentry: %+v %v", p, err)
	}
	for i := 0; i < 3; i++ {
		client.readFrame(t)
	}
	for i, raw := range first {
		got := client.readFrame(t)
		want := decodeSingleFrame(t, raw)
		if got.Header != want.Header || got.Length != want.Length {
			t.Fatalf("burst frame %d: got %#x/%d, want %#x/%d", i, got.Header, got.Length, want.Header, want.Length)
		}
		if _, err := combatproto.DecodeServerTargetDelete(got); err == nil {
			t.Fatalf("extra marker delete in burst at %d", i)
		}
	}
	client.expectNoFrame(t, "pipelined reentry")
}

func TestTargetMarkerNewSocketDoesNotDelete(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("ReconnectOwner", 0x01030911, 0x02040911, 1100, 2100, 0, 101, 201)
	issuePeerTicket(t, store, "reconnect-marker", 0xC9010101, owner)
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	actor, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, "Dummy", bootstrapMapIndex, 1200, 2200, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
	if !ok {
		t.Fatal("register dummy")
	}
	flow, first := enterGameWithLoginTicket(t, runtime.SessionFactory(), "reconnect-marker", 0xC9010101)
	flushServerFrames(t, flow)
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: uint32(actor.EntityID)}))); err != nil {
		t.Fatal(err)
	}
	created := flushServerFrames(t, flow)
	if len(created) != 1 {
		t.Fatalf("create count: %d", len(created))
	}
	if _, err := combatproto.DecodeServerTargetCreateNew(decodeSingleFrame(t, created[0])); err != nil {
		t.Fatal(err)
	}
	closeSessionFlow(t, flow)
	issuePeerTicket(t, store, "reconnect-marker", 0xC9010102, owner)
	fresh, burst := enterGameWithLoginTicket(t, runtime.SessionFactory(), "reconnect-marker", 0xC9010102)
	defer closeSessionFlow(t, fresh)
	if len(burst) != len(first) {
		t.Fatalf("new-socket burst: %d != %d", len(burst), len(first))
	}
	for _, raw := range append(burst, flushServerFrames(t, fresh)...) {
		if _, err := combatproto.DecodeServerTargetDelete(decodeSingleFrame(t, raw)); err == nil {
			t.Fatal("new socket received old marker delete")
		}
	}
	out, err := fresh.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/phase_select"})))
	if err != nil || len(out) != 1 {
		t.Fatalf("new-socket reset: %d %v", len(out), err)
	}
	if got := flushServerFrames(t, fresh); len(got) != 0 {
		t.Fatalf("new socket reset queued %d frames", len(got))
	}
}

func TestTargetMarkerSameSocketReentry(t *testing.T) {
	for _, tc := range []struct {
		name, actorName               string
		pending, stale, differentSink bool
	}{
		{name: "marked", actorName: "Dummy"},
		{name: "pending-create", actorName: "Dummy", pending: true},
		{name: "failed-create", actorName: "ActorNameExactlyThirtyThreeBytes!"},
		{name: "stale-owner", actorName: "Dummy", stale: true},
		{name: "different-sink", actorName: "Dummy", differentSink: true},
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
			if tc.differentSink {
				runtime.sharedWorld.mu.Lock()
				entity, ok := runtime.sharedWorld.entities.PlayerByVID(owner.VID)
				if !ok {
					runtime.sharedWorld.mu.Unlock()
					t.Fatal("missing owner")
				}
				entry, ok := runtime.sharedWorld.sessionDirectory.Lookup(entity.Entity.ID)
				if !ok {
					runtime.sharedWorld.mu.Unlock()
					t.Fatal("missing session")
				}
				entry.FrameSink = newPendingServerFrames()
				ok = runtime.sharedWorld.sessionDirectory.Replace(entity.Entity.ID, entry)
				runtime.sharedWorld.mu.Unlock()
				if !ok {
					t.Fatal("replace session sink")
				}
			}
			out, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/phase_select"})))
			if err != nil || len(out) != 1 {
				t.Fatalf("phase_select: %d %v", len(out), err)
			}
			frames := flushServerFrames(t, flow)
			want := 0
			if tc.actorName == "Dummy" && !tc.stale && !tc.differentSink {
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
