package minimal

import (
	"math"
	"reflect"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/interactionstore"
	itemcatalog "github.com/MikelCalvo/go-metin2-server/internal/itemstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	interactproto "github.com/MikelCalvo/go-metin2-server/internal/proto/interact"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/queststate"
	"github.com/MikelCalvo/go-metin2-server/internal/staticstore"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

// Full-map visibility alone must not permit extreme-distance interactions or combat.
func TestStaticActorRangeOverflowRegistry(t *testing.T) {
	registry := newSharedWorldRegistryWithTopology(worldruntime.NewBootstrapTopology(1))
	subject := peerVisibilityCharacter("Subject", 0x01030101, 0x02040101, math.MaxInt32, 0, 0, 101, 201)
	subjectID, _ := registry.Join(subject, newPendingServerFrames(), nil)
	if subjectID == 0 {
		t.Fatal("subject join failed")
	}
	far, ok := registry.RegisterStaticActorWithInteraction(0, "Far", bootstrapMapIndex, math.MinInt32, 0, 20300, "talk", "npc:far")
	if !ok {
		t.Fatal("far actor registration failed")
	}
	near, ok := registry.RegisterStaticActorWithInteraction(0, "Near", bootstrapMapIndex, math.MaxInt32-10, 0, 20301, "talk", "npc:near")
	if !ok {
		t.Fatal("near actor registration failed")
	}
	attempt := registry.AttemptStaticActorInteraction(subjectID, uint32(far.EntityID))
	if attempt.Accepted || attempt.Failure != StaticActorInteractionFailureTargetOutOfRange || attempt.Actor.EntityID != far.EntityID {
		t.Errorf("far interaction: %+v", attempt)
	}
	attempt = registry.AttemptStaticActorInteraction(subjectID, uint32(near.EntityID))
	if !attempt.Accepted {
		t.Errorf("near interaction: %+v", attempt)
	}

	mob, ok := registry.RegisterStaticActorWithCombatKind(0, "FarMob", bootstrapMapIndex, math.MinInt32, 0, 20350, worldruntime.StaticActorCombatKindTrainingDummy)
	if !ok {
		t.Fatal("far mob registration failed")
	}
	closeMob, ok := registry.RegisterStaticActorWithCombatKind(0, "NearMob", bootstrapMapIndex, math.MaxInt32-10, 0, 20351, worldruntime.StaticActorCombatKindTrainingDummy)
	if !ok {
		t.Fatal("near mob registration failed")
	}
	target, _ := registry.selectCombatTarget(subjectID, uint32(mob.EntityID), nil)
	if target.Accepted || target.Failure != StaticActorCombatTargetFailureTargetOutOfRange {
		t.Errorf("far target: %+v", target)
	}
	// Simulate an existing selection to exercise the separate attack revalidation.
	if !registry.SetSessionCombatTarget(subjectID, uint32(mob.EntityID)) {
		t.Fatal("could not seed selection")
	}
	attack := registry.AttemptSelectedStaticActorAttack(subjectID, uint32(mob.EntityID), 1, uint32(mob.EntityID))
	if attack.Accepted || attack.Failure != StaticActorCombatAttackFailureTargetOutOfRange || attack.Damage != 0 {
		t.Errorf("far attack: %+v", attack)
	}
	occupancy, ok := registry.MapOccupancySnapshot(bootstrapMapIndex)
	if !ok {
		t.Fatal("missing map snapshot")
	}
	foundFar := false
	for _, actor := range occupancy.StaticActors {
		if actor.EntityID == mob.EntityID {
			foundFar = true
			if actor.CombatHPPercent != 100 || actor.Dead {
				t.Errorf("far mob damaged: %+v", actor)
			}
		}
	}
	if !foundFar {
		t.Error("far mob missing from snapshot")
	}
	registry.SetSessionCombatTarget(subjectID, 0)
	target, _ = registry.selectCombatTarget(subjectID, uint32(closeMob.EntityID), nil)
	if !target.Accepted {
		t.Fatalf("near target: %+v", target)
	}
	attack = registry.AttemptSelectedStaticActorAttack(subjectID, target.TargetVID, target.SnapshotVersion, target.TargetVID)
	if !attack.Accepted || attack.Damage == 0 {
		t.Errorf("near attack: %+v", attack)
	}
}

// INTERACT must not grant a remote quest transition or reward, but the same
// definition remains usable through a nearby visible NPC and its usual frames.
func TestStaticActorRangeOverflowQuestInteract(t *testing.T) {
	tickets := loginticket.NewFileStore(t.TempDir())
	peer := peerVisibilityCharacter("QuestHero", 0x0103011c, 0x0204011c, math.MaxInt32, 0, 0, 101, 201)
	peer.Gold = 40
	issuePeerTicket(t, tickets, "range-quest", 0x20202020, peer)
	accounts := accountstore.NewFileStore(t.TempDir())
	if err := accounts.Save(accountstore.Account{Login: "range-quest", Empire: peer.Empire, Characters: []loginticket.Character{peer}}); err != nil {
		t.Fatal(err)
	}
	interactions := interactionstore.NewMemoryStore()
	if err := interactions.Save(interactionstore.Snapshot{Definitions: []interactionstore.Definition{{Kind: interactionstore.KindQuestFlag, Ref: "quest:turnin", Text: "Quest complete.", QuestRef: "quest:first_steps", QuestFlag: "killed_qa_mob", QuestFrom: 1, QuestTo: 0, RewardGold: 100}}}); err != nil {
		t.Fatal(err)
	}
	quests := queststate.NewMemoryStore()
	before := queststate.Snapshot{Flags: []queststate.Flag{{Character: peer.Name, QuestRef: "quest:first_steps", Name: "killed_qa_mob", Value: 1}}}
	if err := quests.Save(before); err != nil {
		t.Fatal(err)
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemAndQuestStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, tickets, accounts, staticstore.NewMemoryStore(), interactions, itemcatalog.NewMemoryStore(), quests, nil)
	if err != nil {
		t.Fatal(err)
	}
	far, ok := runtime.RegisterStaticActorWithInteraction("FarQuest", bootstrapMapIndex, math.MinInt32, 0, 20300, interactionstore.KindQuestFlag, "quest:turnin")
	if !ok {
		t.Fatal("far quest NPC registration failed")
	}
	near, ok := runtime.RegisterStaticActorWithInteraction("NearQuest", bootstrapMapIndex, math.MaxInt32-10, 0, 20301, interactionstore.KindQuestFlag, "quest:turnin")
	if !ok {
		t.Fatal("near quest NPC registration failed")
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "range-quest", 0x20202020)
	defer closeSessionFlow(t, flow)
	out, err := flow.HandleClientFrame(decodeSingleFrame(t, interactproto.EncodeRequest(interactproto.RequestPacket{TargetVID: uint32(far.EntityID)})))
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 {
		t.Errorf("remote interaction emitted %d frames, want one rejection", len(out))
	} else if rejection, decodeErr := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0])); decodeErr != nil || rejection.Message != "You are too far away to interact with that target." {
		t.Errorf("remote rejection: %+v err=%v", rejection, decodeErr)
	}
	state, err := quests.Load()
	if err != nil || !reflect.DeepEqual(state, before) {
		t.Errorf("remote quest changed: %+v err=%v", state, err)
	}
	currency, ok := runtime.CurrencySnapshot(peer.Name)
	if !ok || currency.Gold != 40 {
		t.Errorf("remote reward: %+v ok=%v", currency, ok)
	}
	if t.Failed() {
		return
	}
	out, err = flow.HandleClientFrame(decodeSingleFrame(t, interactproto.EncodeRequest(interactproto.RequestPacket{TargetVID: uint32(near.EntityID)})))
	if err != nil || len(out) != 2 {
		t.Fatalf("near interaction frames=%d err=%v", len(out), err)
	}
	chat, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
	if err != nil || chat.Message != "Quest complete." {
		t.Errorf("near chat: %+v err=%v", chat, err)
	}
	reward, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[1]))
	if err != nil || reward.Amount != 100 || reward.Value != 140 {
		t.Errorf("near reward: %+v err=%v", reward, err)
	}
	state, err = quests.Load()
	if err != nil || len(state.Flags) != 0 {
		t.Errorf("near quest: %+v err=%v", state, err)
	}
}
