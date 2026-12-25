package minimal

import (
	"reflect"
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	combatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/combat"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	"github.com/MikelCalvo/go-metin2-server/internal/service"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

// Characterizes the live single-reward owner through public release and replay,
// using in-process frames and file-backed account persistence, not a real client.
func TestKillRewardLiveOwnerPublicRelease(t *testing.T) {
	const vnum uint32 = 27001
	const target uint32 = 0x01050270
	tickets := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	killer := peerVisibilityCharacter("ZuluPartyKiller", 0x01030170, 0x02040170, 1100, 2100, 0, 101, 201)
	mate := peerVisibilityCharacter("AlphaPartyMate", 0x01030171, 0x02040171, 1120, 2120, 1, 102, 202)
	characters := []loginticket.Character{killer, mate}
	logins := []string{"release-killer", "release-mate"}
	keys := []uint32{0x70707070, 0x71717171}
	for i, character := range characters {
		issuePeerTicket(t, tickets, logins[i], keys[i], character)
		if err := accounts.Save(accountstore.Account{Login: logins[i], Empire: character.Empire, Characters: cloneCharacters([]loginticket.Character{character})}); err != nil {
			t.Fatal(err)
		}
	}
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, tickets, accounts)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_770, 0)
	runtime.now = func() time.Time { return now }
	runtime.sharedWorld.now = func() time.Time { return now }
	if _, ok := runtime.sharedWorld.registerStaticActor(uint64(target), "ReleaseRewardMob", bootstrapMapIndex, 1200, 2200, 20350, "", "", worldruntime.StaticActorCombatKindTrainingDummy, "practice.release_reward", worldruntime.StaticActorDeathReward{}); !ok {
		t.Fatal("register mob")
	}
	if !runtime.sharedWorld.overrideStaticActorDeathReward(uint64(target), worldruntime.StaticActorDeathReward{DropVnums: []uint32{vnum}}) {
		t.Fatal("set reward")
	}
	first, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), logins[0], keys[0])
	defer closeSessionFlow(t, first)
	second, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), logins[1], keys[1])
	defer closeSessionFlow(t, second)
	flows := []service.SessionFlow{first, second}
	for _, flow := range flows {
		flushServerFrames(t, flow)
	}
	if out, err := first.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: target}))); err != nil || len(out) != 1 {
		t.Fatalf("target: %d frames, %v", len(out), err)
	}
	var killOut [][]byte
	for hit := 1; hit <= int(worldruntime.TrainingDummyBootstrapMaxHP); hit++ {
		if hit > 1 {
			now = now.Add(bootstrapNormalAttackCadenceWindow)
		}
		killOut, err = first.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientAttack(combatproto.ClientAttackPacket{AttackType: combatproto.ClientAttackTypeNormal, TargetVID: target})))
		if err != nil {
			t.Fatalf("attack %d: %v", hit, err)
		}
	}
	if len(killOut) != 5 {
		t.Fatalf("kill: expected 5 frames, got %d", len(killOut))
	}
	stripTrainingDummyKillingHitDeathPrefix(t, killOut, target, "public release")
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, killOut[3]))
	if err != nil || ground.Vnum != vnum {
		t.Fatalf("ground: %+v, %v", ground, err)
	}
	ownership, err := itemproto.DecodeOwnership(decodeSingleFrame(t, killOut[4]))
	if err != nil || ownership.VID != ground.VID {
		t.Fatalf("ownership: %+v, %v", ownership, err)
	}
	owner := -1
	for i, character := range characters {
		if character.Name == ownership.OwnerName {
			owner = i
		}
	}
	if owner < 0 {
		t.Fatalf("unknown owner: %+v", ownership)
	}
	collector := 1 - owner
	registered, ok := runtime.GroundItem(ground.VID)
	if !ok || registered.OwnerName != ownership.OwnerName || registered.OwnerLogin != logins[owner] || registered.Vnum != vnum || registered.Count != 1 {
		t.Fatalf("ground owner: %+v, ok=%v", registered, ok)
	}
	if len(runtime.GroundItems()) != 1 {
		t.Fatalf("expected exactly one reward: %+v", runtime.GroundItems())
	}
	for _, flow := range flows {
		flushServerFrames(t, flow)
	}
	loadInventory := func(i int) []inventory.ItemInstance {
		t.Helper()
		account, err := accounts.Load(logins[i])
		if err != nil || len(account.Characters) != 1 {
			t.Fatalf("load %s: %+v, %v", logins[i], account, err)
		}
		return account.Characters[0].Inventory
	}
	before := make([][]inventory.ItemInstance, 2)
	for i := range characters {
		before[i] = loadInventory(i)
		live, ok := runtime.InventorySnapshot(characters[i].Name)
		if !ok || len(before[i]) != 0 || len(live.Inventory) != 0 {
			t.Fatalf("initial inventory %d: live=%+v persisted=%+v", i, live, before[i])
		}
	}
	if out := pickupGroundItem(t, flows[collector], ground.VID); len(out) != 0 {
		t.Fatalf("exclusive pickup emitted %d frames", len(out))
	}
	for i := range characters {
		live, ok := runtime.InventorySnapshot(characters[i].Name)
		if !ok || !reflect.DeepEqual(before[i], loadInventory(i)) || len(live.Inventory) != 0 {
			t.Fatalf("exclusive pickup changed inventory %d: %+v", i, live)
		}
	}
	after, ok := runtime.GroundItem(ground.VID)
	if !ok || !reflect.DeepEqual(registered, after) {
		t.Fatalf("exclusive pickup changed ground: before=%+v after=%+v ok=%v", registered, after, ok)
	}
	for _, flow := range flows {
		if out := flushServerFrames(t, flow); len(out) != 0 {
			t.Fatalf("exclusive pickup queued %d frames", len(out))
		}
	}
	now = now.Add(bootstrapGroundItemOwnershipDuration)
	for i, flow := range flows {
		frames := flushServerFrames(t, flow)
		// Flushing also advances unrelated world timers (including mob respawn).
		// Check the release packet without assuming it is the only timer output.
		found := 0
		for _, frame := range frames {
			release, err := itemproto.DecodeOwnership(decodeSingleFrame(t, frame))
			if err == nil && release.VID == ground.VID {
				if release.OwnerName != "" {
					t.Fatalf("release to %d: %+v", i, release)
				}
				found++
			}
		}
		if found != 1 {
			t.Fatalf("release to %d: got %d matching packets among %d frames", i, found, len(frames))
		}
	}
	out := pickupGroundItem(t, flows[collector], ground.VID)
	if len(out) != 3 {
		t.Fatalf("public pickup: %d frames", len(out))
	}
	del, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, out[0]))
	if err != nil || del.VID != ground.VID {
		t.Fatalf("ground del: %+v, %v", del, err)
	}
	set, err := itemproto.DecodeSet(decodeSingleFrame(t, out[1]))
	if err != nil || set.Vnum != vnum || set.Count != 1 {
		t.Fatalf("item set: %+v, %v", set, err)
	}
	get, err := itemproto.DecodeGet(decodeSingleFrame(t, out[2]))
	if err != nil || get != (itemproto.GetPacket{Vnum: vnum, Count: 1}) {
		t.Fatalf("item get: %+v, %v", get, err)
	}
	peer := flushServerFrames(t, flows[owner])
	if len(peer) != 1 {
		t.Fatalf("owner ground delete: %d frames", len(peer))
	}
	peerDel, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, peer[0]))
	if err != nil || peerDel.VID != ground.VID {
		t.Fatalf("peer ground del: %+v, %v", peerDel, err)
	}
	if runtime.sharedWorld.GroundItemExists(ground.VID) || len(runtime.GroundItems()) != 0 {
		t.Fatal("ground reward remains")
	}
	got := loadInventory(collector)
	if len(got) != 1 || got[0].Vnum != vnum || got[0].Count != 1 || set.Position != itemproto.InventoryPosition(uint16(got[0].Slot)) {
		t.Fatalf("persisted collector: %+v, set=%+v", got, set)
	}
	if !reflect.DeepEqual(before[owner], loadInventory(owner)) {
		t.Fatal("owner inventory changed")
	}
	live, ok := runtime.InventorySnapshot(characters[collector].Name)
	if !ok || len(live.Inventory) != 1 || live.Inventory[0].ID != got[0].ID || live.Inventory[0].Vnum != got[0].Vnum || live.Inventory[0].Count != got[0].Count || live.Inventory[0].Slot != uint16(got[0].Slot) {
		t.Fatalf("live collector: %+v persisted=%+v", live, got)
	}
	if replay := pickupGroundItem(t, flows[collector], ground.VID); len(replay) != 0 {
		t.Fatalf("replay emitted %d frames", len(replay))
	}
	if !reflect.DeepEqual(got, loadInventory(collector)) || !reflect.DeepEqual(before[owner], loadInventory(owner)) || runtime.sharedWorld.GroundItemExists(ground.VID) {
		t.Fatal("replay changed inventories or ground")
	}
}
