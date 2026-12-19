package minimal

import (
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	combatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/combat"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/service"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

func TestCombatMarkerFreshReentry(t *testing.T) {
	for _, tc := range []struct {
		name, actor              string
		selected, pending, stale bool
	}{
		{"marked_pending", "ReentryDummy", true, true, false},
		{"marked_drained", "ReentryDummy", true, false, false},
		{"markerless", "ActorNameExactlyThirtyThreeBytes!", true, false, false},
		{"unselected", "ReentryDummy", false, false, false},
		{"stale_ownership", "ReentryDummy", true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := loginticket.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("ReentryOwner", 0x01030101, 0x02040101, 1100, 2100, 0, 101, 201)
			peer := peerVisibilityCharacter("ReentryPeer", 0x01030102, 0x02040102, 1120, 2100, 0, 102, 202)
			issuePeerTicket(t, store, "reentry-owner", 0x11111111, owner)
			issuePeerTicket(t, store, "reentry-peer", 0x22222222, peer)
			runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
			if err != nil {
				t.Fatal(err)
			}
			actor, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, tc.actor, bootstrapMapIndex, 1200, 2200, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
			if !ok {
				t.Fatal("register actor")
			}
			vid := uint32(actor.EntityID)
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "reentry-owner", 0x11111111)
			defer closeSessionFlow(t, flow)
			watcher, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "reentry-peer", 0x22222222)
			defer closeSessionFlow(t, watcher)
			flushServerFrames(t, flow)
			flushServerFrames(t, watcher)
			marked := tc.selected && tc.actor == "ReentryDummy"
			if tc.selected {
				out, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: vid})))
				if err != nil || len(out) != 1 {
					t.Fatalf("select: %d %v", len(out), err)
				}
				if !tc.pending {
					got := flushServerFrames(t, flow)
					if marked {
						if len(got) != 1 {
							t.Fatalf("create count: %d", len(got))
						}
						if _, err := combatproto.DecodeServerTargetCreateNew(decodeSingleFrame(t, got[0])); err != nil {
							t.Fatal(err)
						}
					} else if len(got) != 0 {
						t.Fatalf("markerless create: %d", len(got))
					}
				}
			}
			if tc.stale {
				entity, ok := runtime.sharedWorld.entities.PlayerByName(owner.Name)
				if !ok {
					t.Fatal("owner missing")
				}
				if _, ok := runtime.sharedWorld.sessionDirectory.Remove(entity.Entity.ID); !ok {
					t.Fatal("remove session")
				}
			}
			phaseSelectForMarkerTest(t, flow)
			// No delete is emitted at leave; an undrained create remains pending.
			if !tc.pending {
				if got := flushServerFrames(t, flow); len(got) != 0 {
					t.Fatalf("leave queued %d frames", len(got))
				}
			}
			selectForMarkerTest(t, flow)
			entryForMarkerTest(t, flow)
			got := flushServerFrames(t, flow)
			index := 0
			if tc.pending {
				if len(got) < 1 {
					t.Fatal("missing pending create")
				}
				if created, err := combatproto.DecodeServerTargetCreateNew(decodeSingleFrame(t, got[0])); err != nil || created.ID != int32(vid) {
					t.Fatalf("pending create: %+v %v", created, err)
				}
				index++
			}
			if marked && !tc.stale {
				assertSelfOnlyTargetDelete(t, got[index:], int32(vid))
			} else if len(got[index:]) != 0 {
				t.Fatalf("unexpected marker frames: %d", len(got[index:]))
			}
			for _, raw := range flushServerFrames(t, watcher) {
				if _, err := combatproto.DecodeServerTargetDelete(decodeSingleFrame(t, raw)); err == nil {
					t.Fatal("peer got delete")
				}
			}
			phaseSelectForMarkerTest(t, flow)
			selectForMarkerTest(t, flow)
			entryForMarkerTest(t, flow)
			if got := flushServerFrames(t, flow); len(got) != 0 {
				t.Fatalf("repeat reset: %d", len(got))
			}
		})
	}
}

func phaseSelectForMarkerTest(t *testing.T, flow service.SessionFlow) {
	t.Helper()
	out, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/phase_select"})))
	if err != nil || len(out) != 1 {
		t.Fatalf("phase select: %d %v", len(out), err)
	}
}
func selectForMarkerTest(t *testing.T, flow service.SessionFlow) {
	t.Helper()
	out, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 0})))
	if err != nil || len(out) != 3 {
		t.Fatalf("select character: %d %v", len(out), err)
	}
}
func entryForMarkerTest(t *testing.T, flow service.SessionFlow) {
	t.Helper()
	out, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame()))
	if err != nil || len(out) < 8 {
		t.Fatalf("fresh entry: %d %v", len(out), err)
	}
	for _, raw := range out {
		f := decodeSingleFrame(t, raw)
		if _, err := combatproto.DecodeServerTarget(f); err == nil {
			t.Fatal("fresh entry invented combat TARGET")
		}
		if _, err := combatproto.DecodeServerTargetDelete(f); err == nil {
			t.Fatal("marker delete must use pending queue")
		}
	}
}
