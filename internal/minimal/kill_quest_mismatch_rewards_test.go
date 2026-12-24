package minimal

import (
	"reflect"
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/contentbundle"
	"github.com/MikelCalvo/go-metin2-server/internal/interactionstore"
	itemcatalog "github.com/MikelCalvo/go-metin2-server/internal/itemstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	combatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/combat"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/queststate"
	"github.com/MikelCalvo/go-metin2-server/internal/staticstore"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

// Characterizes in-process kill rewards when the same quest transition matches or
// mismatches. Account persistence and the registered ground drop are independent
// of whether the quest transition is applied.
func TestKillQuestMismatchCombinedRewards(t *testing.T) {
	for _, tc := range []struct {
		name           string
		initial, final uint32
		chat           bool
	}{{"mismatch", 3, 3, false}, {"matching_control", 1, 2, true}} {
		t.Run(tc.name, func(t *testing.T) {
			const login = "kill-quest-combined"
			const spawnRef = "practice.kill_quest_combined"
			const text = "Quest updated: first_steps.killed_qa_mob = 2."
			tickets := loginticket.NewFileStore(t.TempDir())
			killer := peerVisibilityCharacter("CombinedKiller", 0x0103014f, 0x0204014f, 1100, 2100, 0, 101, 201)
			killer.Points[bootstrapExperiencePointType] = 25
			killer.Gold = 40
			issuePeerTicket(t, tickets, login, 0x4f4f4f4f, killer)
			accounts := accountstore.NewFileStore(t.TempDir())
			if err := accounts.Save(accountstore.Account{Login: login, Empire: killer.Empire, Characters: []loginticket.Character{killer}}); err != nil {
				t.Fatal(err)
			}
			quests := &recordingKillQuestStore{MemoryStore: queststate.NewMemoryStore()}
			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemAndQuestStore(
				config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, tickets, accounts,
				staticstore.NewMemoryStore(), interactionstore.NewMemoryStore(), itemcatalog.NewMemoryStore(), quests, nil)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Unix(1_700_000_500, 0)
			runtime.now = func() time.Time { return now }
			_, err = runtime.ImportContentBundle(contentbundle.Bundle{
				ItemTemplates: rewardDropItemTemplates(27001),
				SpawnGroups: []contentbundle.SpawnGroup{{Ref: spawnRef, Name: "CombinedRewardMob", MapIndex: bootstrapMapIndex,
					X: 1200, Y: 2200, RaceNum: 20350, CombatProfile: worldruntime.StaticActorCombatProfileTrainingDummy,
					RewardExperience: 75, RewardGold: 60, RewardDropVnums: []uint32{27001},
					RewardQuestRef: "quest:first_steps", RewardQuestFlag: "killed_qa_mob", RewardQuestFrom: 1, RewardQuestTo: 2, RewardQuestText: text}},
				QuestState: []queststate.Flag{{Character: killer.Name, QuestRef: "quest:first_steps", Name: "killed_qa_mob", Value: tc.initial}},
			})
			if err != nil {
				t.Fatalf("import bundle: %v", err)
			}
			target := uint32(runtime.StaticActors()[0].EntityID)
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x4f4f4f4f)
			defer closeSessionFlow(t, flow)
			if out, err := flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: target}))); err != nil || len(out) != 1 {
				t.Fatalf("select target: frames=%d err=%v", len(out), err)
			}
			drainAcceptedTargetCreateNewIfQueued(t, flow)
			var out [][]byte
			for hit := 1; hit <= int(worldruntime.TrainingDummyBootstrapMaxHP); hit++ {
				if hit > 1 {
					now = now.Add(bootstrapNormalAttackCadenceWindow)
				}
				out, err = flow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientAttack(combatproto.ClientAttackPacket{AttackType: combatproto.ClientAttackTypeNormal, TargetVID: target})))
				if err != nil {
					t.Fatalf("attack %d: %v", hit, err)
				}
			}
			expectedFrames := 7
			if tc.chat {
				expectedFrames++
			}
			if len(out) != expectedFrames {
				t.Fatalf("killing hit: got %d frames, want %d", len(out), expectedFrames)
			}
			rewards := stripTrainingDummyKillingHitDeathPrefix(t, out, target, tc.name)
			spawned, ok := runtime.SpawnGroupByRef(spawnRef)
			if !ok || !spawned.Dead || spawned.CombatHPPercent != 0 {
				t.Fatalf("mob not dead: ok=%v snapshot=%+v", ok, spawned)
			}
			exp, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, rewards[0]))
			if err != nil || exp.VID != killer.VID || exp.Type != bootstrapExperiencePointType || exp.Amount != 75 || exp.Value != 100 {
				t.Fatalf("experience: %+v err=%v", exp, err)
			}
			gold, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, rewards[1]))
			if err != nil || gold.VID != killer.VID || gold.Type != bootstrapGoldPointType || gold.Amount != 60 || gold.Value != 100 {
				t.Fatalf("gold: %+v err=%v", gold, err)
			}
			ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, rewards[2]))
			if err != nil || ground.VID == 0 || ground.Vnum != 27001 || ground.X != killer.X || ground.Y != killer.Y || ground.Z != killer.Z {
				t.Fatalf("ground: %+v err=%v", ground, err)
			}
			owner, err := itemproto.DecodeOwnership(decodeSingleFrame(t, rewards[3]))
			if err != nil || owner.VID != ground.VID || owner.OwnerName != killer.Name {
				t.Fatalf("ownership: %+v err=%v", owner, err)
			}
			registered, ok := runtime.GroundItem(ground.VID)
			if !ok || registered.Vnum != 27001 || registered.Count != 1 || registered.OwnerName != killer.Name || registered.OwnerLogin != login {
				t.Fatalf("registered drop: %+v ok=%v", registered, ok)
			}
			chats := 0
			for _, raw := range out {
				if chat, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, raw)); err == nil {
					chats++
					if chat.Type != chatproto.ChatTypeInfo || chat.VID != 0 || chat.Empire != 0 || chat.Message != text {
						t.Fatalf("quest chat: %+v", chat)
					}
				}
			}
			wantChats := 0
			if tc.chat {
				wantChats = 1
			}
			if chats != wantChats {
				t.Fatalf("got %d chats, want %d", chats, wantChats)
			}
			account, err := accounts.Load(login)
			if err != nil || len(account.Characters) != 1 || account.Characters[0].Points[bootstrapExperiencePointType] != 100 || account.Characters[0].Gold != 100 {
				t.Fatalf("persisted account: %+v err=%v", account, err)
			}
			wantTransitions := []queststate.Transition{{Character: killer.Name, QuestRef: "quest:first_steps", Flag: "killed_qa_mob", From: 1, To: 2}}
			if !reflect.DeepEqual(quests.transitions, wantTransitions) {
				t.Fatalf("transition attempts: got %#v want %#v", quests.transitions, wantTransitions)
			}
			snapshot, err := quests.Load()
			want := queststate.Snapshot{Flags: []queststate.Flag{{Character: killer.Name, QuestRef: "quest:first_steps", Name: "killed_qa_mob", Value: tc.final}}}
			if err != nil || !reflect.DeepEqual(snapshot, want) {
				t.Fatalf("quest state: got %#v want %#v err=%v", snapshot, want, err)
			}
		})
	}
}
