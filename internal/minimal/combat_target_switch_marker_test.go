package minimal

import (
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	combatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/combat"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

func TestTargetSwitchMarkerDelete(t *testing.T) {
	for _, tc := range []struct {
		name, oldName, newName  string
		pending, same, rejected bool
		want                    []string
	}{
		{name: "marked", oldName: "OldDummy", newName: "NewDummy", want: []string{"delete-old", "create-new"}},
		{name: "unencodable-new", oldName: "OldDummy", newName: "ActorNameExactlyThirtyThreeBytes!", want: []string{"delete-old"}},
		{name: "markerless-old", oldName: "ActorNameExactlyThirtyThreeBytes!", newName: "NewDummy", want: []string{"create-new"}},
		{name: "same", oldName: "OldDummy", newName: "NewDummy", same: true, want: []string{"create-old"}},
		{name: "rejected", oldName: "OldDummy", newName: "NewDummy", rejected: true},
		{name: "pending", oldName: "OldDummy", newName: "NewDummy", pending: true, want: []string{"create-old", "delete-old", "create-new"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := loginticket.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("SwitchOwner", 0x01030901, 0x02040901, 1100, 2100, 0, 101, 201)
			peer := peerVisibilityCharacter("SwitchPeer", 0x01030902, 0x02040902, 1120, 2100, 0, 102, 202)
			issuePeerTicket(t, store, "switch-owner", 0xC9010101, owner)
			issuePeerTicket(t, store, "switch-peer", 0xC9020202, peer)
			runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
			if err != nil {
				t.Fatal(err)
			}
			oldActor, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, tc.oldName, bootstrapMapIndex, 1200, 2200, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
			if !ok {
				t.Fatal("register old")
			}
			newActor, ok := runtime.sharedWorld.RegisterStaticActorWithCombatKind(0, tc.newName, bootstrapMapIndex, 1210, 2200, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
			if !ok {
				t.Fatal("register new")
			}
			oldVID, newVID := uint32(oldActor.EntityID), uint32(newActor.EntityID)
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "switch-owner", 0xC9010101)
			defer closeSessionFlow(t, flow)
			peerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "switch-peer", 0xC9020202)
			defer closeSessionFlow(t, peerFlow)
			flushServerFrames(t, flow)
			flushServerFrames(t, peerFlow)
			selectVID := func(vid uint32, accepted bool) {
				t.Helper()
				frames, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: vid})))
				if err != nil {
					t.Fatal(err)
				}
				if !accepted {
					if len(frames) != 0 {
						t.Fatalf("rejected selection returned %d frames", len(frames))
					}
					return
				}
				if len(frames) != 1 {
					t.Fatalf("ack frames: %d", len(frames))
				}
				ack, err := combatproto.DecodeServerTarget(decodeSingleFrame(t, frames[0]))
				if err != nil || ack.TargetVID != vid || ack.HPPercent != 100 {
					t.Fatalf("ack: %+v %v", ack, err)
				}
			}
			selectVID(oldVID, true)
			if !tc.pending {
				flushServerFrames(t, flow)
			}
			target := newVID
			if tc.same {
				target = oldVID
			}
			if tc.rejected {
				target = 0xffffffff
			}
			selectVID(target, !tc.rejected)
			frames := flushServerFrames(t, flow)
			if len(frames) != len(tc.want) {
				t.Fatalf("pending frames: got %d want %v", len(frames), tc.want)
			}
			for i, want := range tc.want {
				switch want {
				case "delete-old":
					p, err := combatproto.DecodeServerTargetDelete(decodeSingleFrame(t, frames[i]))
					if err != nil || p.ID != int32(oldVID) {
						t.Fatalf("frame %d delete: %+v %v", i, p, err)
					}
				case "create-old", "create-new":
					vid := newVID
					if want == "create-old" {
						vid = oldVID
					}
					p, err := combatproto.DecodeServerTargetCreateNew(decodeSingleFrame(t, frames[i]))
					if err != nil || p.ID != int32(vid) || p.VID != vid {
						t.Fatalf("frame %d create: %+v %v", i, p, err)
					}
				}
			}
			if peerFrames := flushServerFrames(t, peerFlow); len(peerFrames) != 0 {
				t.Fatalf("peer received %d frames", len(peerFrames))
			}
			// A rejected switch or same-target reselection must leave the old marker owned.
			if tc.rejected || tc.same {
				frames, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{})))
				if err != nil || len(frames) != 0 {
					t.Fatalf("clear: %d %v", len(frames), err)
				}
				assertSelfOnlyTargetDelete(t, flushServerFrames(t, flow), int32(oldVID))
			}
		})
	}
}
