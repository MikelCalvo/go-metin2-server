package minimal

import (
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	itemcatalog "github.com/MikelCalvo/go-metin2-server/internal/itemstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	combatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/combat"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

// Characterizes first-drop template rejection against an otherwise identical
// permitted control through the in-process attack and file-account boundaries.
func TestKillRewardRestrictedFirstDropIsolation(t *testing.T) {
	for _, tc := range []struct {
		name       string
		restricted bool
	}{{"restricted_first", true}, {"both_allowed", false}} {
		t.Run(tc.name, func(t *testing.T) {
			const login = "restricted-drop-killer"
			const first uint32 = 27001
			const second uint32 = 27002
			tickets := loginticket.NewFileStore(t.TempDir())
			killer := peerVisibilityCharacter("DropKiller", 0x0103012c, 0x0204012c, 1100, 2100, 0, 101, 201)
			killer.Points[bootstrapExperiencePointType] = 25
			killer.Gold = 40
			issuePeerTicket(t, tickets, login, 0x2c2c2c2c, killer)
			accounts := accountstore.NewFileStore(t.TempDir())
			if err := accounts.Save(accountstore.Account{Login: login, Empire: killer.Empire, Characters: []loginticket.Character{killer}}); err != nil {
				t.Fatal(err)
			}
			templates := newItemTemplateStore(t, []itemcatalog.Template{
				{Vnum: first, Name: "First Reward", Stackable: true, MaxCount: 200, AntiGet: tc.restricted},
				{Vnum: second, Name: "Second Reward", Stackable: true, MaxCount: 200},
			})
			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, tickets, accounts, nil, nil, templates, nil)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Unix(1_700_000_423, 0)
			runtime.now = func() time.Time { return now }
			const spawnRef = "practice.restricted_first_reward"
			const target uint32 = 0x0105022c
			if _, ok := runtime.sharedWorld.registerStaticActor(uint64(target), "RewardMob", bootstrapMapIndex, 1150, 2150, 20350, "", "", worldruntime.StaticActorCombatKindTrainingDummy, spawnRef, worldruntime.StaticActorDeathReward{}); !ok {
				t.Fatal("register actor")
			}
			if !runtime.sharedWorld.overrideStaticActorDeathReward(uint64(target), worldruntime.StaticActorDeathReward{Experience: 75, Gold: 60, DropVnums: []uint32{first, second}}) {
				t.Fatal("override reward")
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x2c2c2c2c)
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
			wantDrops := []struct {
				vnum  uint32
				index int
			}{{first, 0}, {second, 1}}
			if tc.restricted {
				wantDrops = wantDrops[1:]
			}
			if len(out) != 5+2*len(wantDrops) {
				t.Fatalf("killing hit: got %d frames", len(out))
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
			account, err := accounts.Load(login)
			if err != nil || len(account.Characters) != 1 || account.Characters[0].Points[bootstrapExperiencePointType] != 100 || account.Characters[0].Gold != 100 {
				t.Fatalf("persisted account: %+v err=%v", account, err)
			}
			for i, want := range wantDrops {
				vid := bootstrapRewardGroundItemVID(killer, want.vnum, want.index)
				ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, rewards[2+2*i]))
				if err != nil || ground.VID != vid || ground.Vnum != want.vnum || ground.X != killer.X || ground.Y != killer.Y || ground.Z != killer.Z {
					t.Fatalf("ground %d: %+v err=%v", i, ground, err)
				}
				owner, err := itemproto.DecodeOwnership(decodeSingleFrame(t, rewards[3+2*i]))
				if err != nil || owner.VID != vid || owner.OwnerName != killer.Name {
					t.Fatalf("ownership %d: %+v err=%v", i, owner, err)
				}
				registered, ok := runtime.GroundItem(vid)
				if !ok || registered.Vnum != want.vnum || registered.Count != 1 || registered.OwnerName != killer.Name || registered.OwnerLogin != login {
					t.Fatalf("registered %d: %+v ok=%v", i, registered, ok)
				}
			}
			registered := runtime.GroundItems()
			if len(registered) != len(wantDrops) {
				t.Fatalf("ground registry: %+v", registered)
			}
			if tc.restricted {
				for _, item := range registered {
					if item.Vnum == first {
						t.Fatalf("restricted item registered: %+v", item)
					}
				}
				if runtime.sharedWorld.GroundItemExists(bootstrapRewardGroundItemVID(killer, first, 0)) {
					t.Fatal("restricted VID registered")
				}
			}
		})
	}
}
