package minimal

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	itemcatalog "github.com/MikelCalvo/go-metin2-server/internal/itemstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	combatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/combat"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	"github.com/MikelCalvo/go-metin2-server/internal/service"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

const (
	rewardIdentityPotionVnum  uint32 = 27001
	rewardIdentityCharmVnum   uint32 = 27002
	rewardIdentityTrinketVnum uint32 = 28001
	rewardIdentityArmorVnum   uint32 = 11581
)

func rewardIdentityTemplates() []itemcatalog.Template {
	return []itemcatalog.Template{
		{Vnum: rewardIdentityPotionVnum, Name: "Identity Potion", Stackable: true, MaxCount: 200},
		{Vnum: rewardIdentityCharmVnum, Name: "Identity Charm", Stackable: false, MaxCount: 1},
		{Vnum: rewardIdentityTrinketVnum, Name: "Identity Trinket", Stackable: false, MaxCount: 1},
		{Vnum: rewardIdentityArmorVnum, Name: "Identity Armor", Stackable: false, MaxCount: 1, EquipSlot: inventory.EquipmentSlotBody.String()},
	}
}

type rewardIdentityRun struct {
	runtime  *gameRuntime
	accounts *accountstore.FileStore
	logins   []string
	flows    []service.SessionFlow
	ground   itemproto.GroundAddPacket
}

// startRewardIdentityKill seeds the given characters, kills a one-drop reward
// mob with characters[killerIndex] and returns the live runtime with the
// pending reward handle on the ground.
func startRewardIdentityKill(t *testing.T, name string, actorID uint32, dropVnum uint32, killerIndex int, characters []loginticket.Character) rewardIdentityRun {
	t.Helper()
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	logins := make([]string, len(characters))
	for i, character := range characters {
		logins[i] = fmt.Sprintf("%s-%d", name, i)
		issuePeerTicket(t, ticketStore, logins[i], 0x7a7a0001+uint32(i), character)
		if err := accounts.Save(accountstore.Account{Login: logins[i], Empire: character.Empire, Characters: cloneCharacters([]loginticket.Character{character})}); err != nil {
			t.Fatalf("seed %s account: %v", logins[i], err)
		}
	}
	itemStore := newItemTemplateStore(t, rewardIdentityTemplates())
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("new reward identity runtime: %v", err)
	}
	currentTime := time.Unix(1_700_000_900, 0)
	runtime.now = func() time.Time { return currentTime }
	runtime.sharedWorld.now = func() time.Time { return currentTime }
	actor := worldruntime.StaticEntity{
		Entity:        worldruntime.Entity{ID: uint64(actorID), Kind: worldruntime.EntityKindStaticActor, VID: actorID, Name: "RewardIdentityMob"},
		Position:      worldruntime.NewPosition(bootstrapMapIndex, 1200, 2200),
		RaceNum:       20350,
		CombatProfile: worldruntime.StaticActorCombatProfileTrainingDummy,
		CombatKind:    worldruntime.StaticActorCombatKindTrainingDummy,
		SpawnGroupRef: "practice." + strings.ReplaceAll(name, "-", "_"),
	}
	if _, ok := runtime.sharedWorld.registerStaticActor(actor.Entity.ID, actor.Entity.Name, actor.Position.MapIndex, actor.Position.X, actor.Position.Y, actor.RaceNum, "", "", actor.CombatKind, actor.SpawnGroupRef, worldruntime.StaticActorDeathReward{}); !ok {
		t.Fatal("expected reward identity mob registration to succeed")
	}
	if !runtime.sharedWorld.overrideStaticActorDeathReward(actor.Entity.ID, worldruntime.StaticActorDeathReward{DropVnums: []uint32{dropVnum}}) {
		t.Fatal("expected reward identity drop override to apply")
	}

	flows := make([]service.SessionFlow, len(characters))
	for i := range characters {
		flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), logins[i], 0x7a7a0001+uint32(i))
		flows[i] = flow
		t.Cleanup(func() { closeSessionFlow(t, flow) })
	}
	for _, flow := range flows {
		flushServerFrames(t, flow)
	}

	killerFlow := flows[killerIndex]
	targetVID := actorID
	if out, err := killerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: targetVID}))); err != nil || len(out) != 1 {
		t.Fatalf("expected target selection before reward identity kill to return 1 frame, got frames=%d err=%v", len(out), err)
	}
	var killOut [][]byte
	for hit := 1; hit <= int(worldruntime.TrainingDummyBootstrapMaxHP); hit++ {
		if hit > 1 {
			currentTime = currentTime.Add(bootstrapNormalAttackCadenceWindow)
		}
		killOut, err = killerFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientAttack(combatproto.ClientAttackPacket{AttackType: combatproto.ClientAttackTypeNormal, TargetVID: targetVID})))
		if err != nil {
			t.Fatalf("unexpected reward identity attack error on hit %d: %v", hit, err)
		}
	}
	if len(killOut) != 5 {
		t.Fatalf("expected killing hit to return dead, clear target, damage, ground-add and ownership frames, got %d", len(killOut))
	}
	ground, err := itemproto.DecodeGroundAdd(decodeSingleFrame(t, killOut[3]))
	if err != nil {
		t.Fatalf("decode reward identity ground add: %v", err)
	}
	if ground.Vnum != dropVnum {
		t.Fatalf("expected reward identity drop vnum %d, got %+v", dropVnum, ground)
	}
	for _, flow := range flows {
		flushServerFrames(t, flow)
	}

	// The scenario only makes sense while the handle's item instance id is
	// derived from its ground VID.
	registered, ok := runtime.sharedWorld.groundItemsByVID[ground.VID]
	if !ok || registered.Item.ID != uint64(ground.VID) {
		t.Fatalf("expected reward handle %d to carry item id equal to its ground vid, got ok=%v item=%+v", ground.VID, ok, registered.Item)
	}
	return rewardIdentityRun{runtime: runtime, accounts: accounts, logins: logins, flows: flows, ground: ground}
}

func loadRewardIdentityCharacter(t *testing.T, accounts accountstore.Store, login string) loginticket.Character {
	t.Helper()
	account, err := accounts.Load(login)
	if err != nil {
		t.Fatalf("load %s account: %v", login, err)
	}
	if len(account.Characters) != 1 {
		t.Fatalf("expected one character in %s account, got %d", login, len(account.Characters))
	}
	return account.Characters[0]
}

func assertRewardIdentityUniqueItemIDs(t *testing.T, character loginticket.Character) {
	t.Helper()
	seen := map[uint64]string{}
	for _, item := range character.Inventory {
		if previous, ok := seen[item.ID]; ok {
			t.Fatalf("item id %d repeated in reloaded account: inventory slot %d and %s", item.ID, item.Slot, previous)
		}
		seen[item.ID] = fmt.Sprintf("inventory slot %d", item.Slot)
	}
	for _, item := range character.Equipment {
		if previous, ok := seen[item.ID]; ok {
			t.Fatalf("item id %d repeated in reloaded account: equipment %s and %s", item.ID, item.EquipSlot.String(), previous)
		}
		seen[item.ID] = "equipment " + item.EquipSlot.String()
	}
}

// assertRewardIdentityPickupFrames checks the ordinary self pickup shape and
// returns the position carried by the inventory frame.
func assertRewardIdentityPickupFrames(t *testing.T, out [][]byte, groundVID uint32, dropVnum uint32, merged bool) itemproto.Position {
	t.Helper()
	if len(out) != 3 {
		detail := ""
		if len(out) == 1 {
			if notice, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0])); err == nil {
				detail = fmt.Sprintf(" (the single frame is chat type %d %q)", notice.Type, notice.Message)
			}
		}
		t.Fatalf("expected GROUND_DEL, inventory frame and ITEM_GET, got %d frames%s", len(out), detail)
	}
	del, err := itemproto.DecodeGroundDel(decodeSingleFrame(t, out[0]))
	if err != nil || del.VID != groundVID {
		t.Fatalf("expected leading GROUND_DEL for vid %d, got %+v err=%v", groundVID, del, err)
	}
	var position itemproto.Position
	if merged {
		update, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[1]))
		if err != nil {
			t.Fatalf("expected merged pickup to emit ITEM_UPDATE, got decode error: %v", err)
		}
		position = update.Position
	} else {
		set, err := itemproto.DecodeSet(decodeSingleFrame(t, out[1]))
		if err != nil || set.Vnum != dropVnum || set.Count != 1 {
			t.Fatalf("expected placed pickup to emit ITEM_SET for vnum %d count 1, got %+v err=%v", dropVnum, set, err)
		}
		position = set.Position
	}
	get, err := itemproto.DecodeGet(decodeSingleFrame(t, out[2]))
	if err != nil || get.Vnum != dropVnum || get.Count != 1 || get.Arg != itemproto.GetArgNormal || get.FromName != "" {
		t.Fatalf("expected ordinary ITEM_GET for vnum %d, got %+v err=%v", dropVnum, get, err)
	}
	return position
}

func TestGameRuntimeRewardPickupMergesIntoStackAlreadyUsingGroundVID(t *testing.T) {
	killer := peerVisibilityCharacter("RewardIdentityMerge", 0x01030a10, 0x02040a10, 1100, 2100, 0, 101, 201)
	wantVID := bootstrapRewardGroundItemVID(killer, rewardIdentityPotionVnum, 0)
	killer.Inventory = []inventory.ItemInstance{{ID: uint64(wantVID), Vnum: rewardIdentityPotionVnum, Count: 4, Slot: 3}}
	run := startRewardIdentityKill(t, "rid-merge", 0x01050a10, rewardIdentityPotionVnum, 0, []loginticket.Character{killer})
	if run.ground.VID != wantVID {
		t.Fatalf("expected reward ground vid %d, got %d", wantVID, run.ground.VID)
	}

	out := pickupGroundItem(t, run.flows[0], run.ground.VID)
	position := assertRewardIdentityPickupFrames(t, out, run.ground.VID, rewardIdentityPotionVnum, true)
	if position.Cell != 3 {
		t.Fatalf("expected the reward to merge into the stack at cell 3, got %+v", position)
	}
	if run.runtime.sharedWorld.GroundItemExists(run.ground.VID) {
		t.Fatal("expected completed pickup to remove the reward handle")
	}
	character := loadRewardIdentityCharacter(t, run.accounts, run.logins[0])
	want := []inventory.ItemInstance{{ID: uint64(wantVID), Vnum: rewardIdentityPotionVnum, Count: 5, Slot: 3}}
	if !reflect.DeepEqual(character.Inventory, want) {
		t.Fatalf("expected merged stack in reloaded account, got %#v want %#v", character.Inventory, want)
	}
	assertRewardIdentityUniqueItemIDs(t, character)
	if replay := pickupGroundItem(t, run.flows[0], run.ground.VID); len(replay) != 0 {
		t.Fatalf("expected replayed pickup of the same vid to fail closed with no frames, got %d", len(replay))
	}
}

func TestGameRuntimeRewardPickupFullStackPlacesFreshInstanceID(t *testing.T) {
	killer := peerVisibilityCharacter("RewardIdentityFull", 0x01030a20, 0x02040a20, 1100, 2100, 0, 101, 201)
	wantVID := bootstrapRewardGroundItemVID(killer, rewardIdentityPotionVnum, 0)
	killer.Inventory = []inventory.ItemInstance{{ID: uint64(wantVID), Vnum: rewardIdentityPotionVnum, Count: 200, Slot: 3}}
	run := startRewardIdentityKill(t, "rid-fullstack", 0x01050a20, rewardIdentityPotionVnum, 0, []loginticket.Character{killer})

	out := pickupGroundItem(t, run.flows[0], run.ground.VID)
	position := assertRewardIdentityPickupFrames(t, out, run.ground.VID, rewardIdentityPotionVnum, false)
	if position.Cell == 3 {
		t.Fatalf("expected the reward to take its own cell beside the full stack, got %+v", position)
	}
	if run.runtime.sharedWorld.GroundItemExists(run.ground.VID) {
		t.Fatal("expected completed pickup to remove the reward handle")
	}
	character := loadRewardIdentityCharacter(t, run.accounts, run.logins[0])
	if len(character.Inventory) != 2 {
		t.Fatalf("expected the full stack plus the new reward cell, got %#v", character.Inventory)
	}
	assertRewardIdentityUniqueItemIDs(t, character)
	var stack, fresh *inventory.ItemInstance
	for i := range character.Inventory {
		if character.Inventory[i].Slot == 3 {
			stack = &character.Inventory[i]
		} else {
			fresh = &character.Inventory[i]
		}
	}
	if stack == nil || fresh == nil {
		t.Fatalf("expected one existing stack and one new cell, got %#v", character.Inventory)
	}
	if stack.ID != uint64(wantVID) || stack.Count != 200 {
		t.Fatalf("expected the existing stack to keep its identity and count, got %+v", *stack)
	}
	if fresh.ID == 0 || fresh.ID == uint64(wantVID) || fresh.Vnum != rewardIdentityPotionVnum || fresh.Count != 1 || uint16(fresh.Slot) != position.Cell {
		t.Fatalf("expected the new cell to carry a fresh instance id for the reward, got %+v (frame cell %d)", *fresh, position.Cell)
	}
}

func TestGameRuntimeRewardPickupNonStackableTakesOwnCellWithFreshInstanceID(t *testing.T) {
	killer := peerVisibilityCharacter("RewardIdentityCharm", 0x01030a30, 0x02040a30, 1100, 2100, 0, 101, 201)
	wantVID := bootstrapRewardGroundItemVID(killer, rewardIdentityCharmVnum, 0)
	killer.Inventory = []inventory.ItemInstance{{ID: uint64(wantVID), Vnum: rewardIdentityTrinketVnum, Count: 1, Slot: 0}}
	run := startRewardIdentityKill(t, "rid-charm", 0x01050a30, rewardIdentityCharmVnum, 0, []loginticket.Character{killer})

	out := pickupGroundItem(t, run.flows[0], run.ground.VID)
	position := assertRewardIdentityPickupFrames(t, out, run.ground.VID, rewardIdentityCharmVnum, false)
	if position.Cell == 0 {
		t.Fatalf("expected the reward to take a cell other than the occupied cell 0, got %+v", position)
	}
	character := loadRewardIdentityCharacter(t, run.accounts, run.logins[0])
	if len(character.Inventory) != 2 {
		t.Fatalf("expected the trinket plus the reward, got %#v", character.Inventory)
	}
	assertRewardIdentityUniqueItemIDs(t, character)
	for _, item := range character.Inventory {
		if item.Vnum == rewardIdentityCharmVnum && (item.ID == 0 || item.ID == uint64(wantVID) || uint16(item.Slot) != position.Cell) {
			t.Fatalf("expected the reward cell to carry a fresh instance id, got %+v (frame cell %d)", item, position.Cell)
		}
		if item.Vnum == rewardIdentityTrinketVnum && (item.ID != uint64(wantVID) || item.Slot != 0) {
			t.Fatalf("expected the existing trinket to keep its identity, got %+v", item)
		}
	}
}

func TestGameRuntimeRewardPickupAvoidsEquipmentInstanceIDCollision(t *testing.T) {
	killer := peerVisibilityCharacter("RewardIdentityWorn", 0x01030a40, 0x02040a40, 1100, 2100, 0, 101, 201)
	wantVID := bootstrapRewardGroundItemVID(killer, rewardIdentityPotionVnum, 0)
	killer.Equipment = []inventory.ItemInstance{{ID: uint64(wantVID), Vnum: rewardIdentityArmorVnum, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotBody}}
	run := startRewardIdentityKill(t, "rid-worn", 0x01050a40, rewardIdentityPotionVnum, 0, []loginticket.Character{killer})

	out := pickupGroundItem(t, run.flows[0], run.ground.VID)
	assertRewardIdentityPickupFrames(t, out, run.ground.VID, rewardIdentityPotionVnum, false)
	character := loadRewardIdentityCharacter(t, run.accounts, run.logins[0])
	if len(character.Equipment) != 1 || character.Equipment[0].ID != uint64(wantVID) || !character.Equipment[0].Equipped {
		t.Fatalf("expected the worn item to keep its identity, got %#v", character.Equipment)
	}
	if len(character.Inventory) != 1 || character.Inventory[0].Vnum != rewardIdentityPotionVnum || character.Inventory[0].ID == 0 || character.Inventory[0].ID == uint64(wantVID) {
		t.Fatalf("expected the reward to carry a fresh instance id distinct from the worn item, got %#v", character.Inventory)
	}
	assertRewardIdentityUniqueItemIDs(t, character)
}

func TestGameRuntimeRewardPickupPartyOwnerMemberOwnPickupGetsFreshInstanceID(t *testing.T) {
	killer := peerVisibilityCharacter("ZuluIdentityKiller", 0x01030a50, 0x02040a50, 1100, 2100, 0, 101, 201)
	mate := peerVisibilityCharacter("AlphaIdentityMate", 0x01030a51, 0x02040a51, 1120, 2120, 1, 102, 202)
	if owner := killRewardPartyOwnerName([]string{killer.Name, mate.Name}, rewardIdentityPotionVnum, 0); owner != mate.Name {
		t.Fatalf("expected the implicit-party roll to pick the mate, got %q", owner)
	}
	wantVID := bootstrapRewardGroundItemVID(killer, rewardIdentityPotionVnum, 0)
	mate.Inventory = []inventory.ItemInstance{{ID: uint64(wantVID), Vnum: rewardIdentityPotionVnum, Count: 200, Slot: 2}}
	run := startRewardIdentityKill(t, "rid-party", 0x01050a50, rewardIdentityPotionVnum, 0, []loginticket.Character{killer, mate})

	if out := pickupGroundItem(t, run.flows[0], run.ground.VID); len(out) != 0 {
		t.Fatalf("expected exclusive mate ownership to reject the killer pickup, got %d frames", len(out))
	}
	out := pickupGroundItem(t, run.flows[1], run.ground.VID)
	assertRewardIdentityPickupFrames(t, out, run.ground.VID, rewardIdentityPotionVnum, false)
	if run.runtime.sharedWorld.GroundItemExists(run.ground.VID) {
		t.Fatal("expected the owner member's pickup to remove the reward handle")
	}
	mateCharacter := loadRewardIdentityCharacter(t, run.accounts, run.logins[1])
	if len(mateCharacter.Inventory) != 2 {
		t.Fatalf("expected the owner member to hold the full stack plus the reward, got %#v", mateCharacter.Inventory)
	}
	assertRewardIdentityUniqueItemIDs(t, mateCharacter)
	for _, item := range mateCharacter.Inventory {
		if item.Slot != 2 && (item.ID == 0 || item.ID == uint64(wantVID) || item.Vnum != rewardIdentityPotionVnum || item.Count != 1) {
			t.Fatalf("expected the reward cell to carry a fresh instance id, got %+v", item)
		}
	}
	if killerCharacter := loadRewardIdentityCharacter(t, run.accounts, run.logins[0]); len(killerCharacter.Inventory) != 0 {
		t.Fatalf("expected the killer inventory to stay empty, got %#v", killerCharacter.Inventory)
	}
}

func TestGameRuntimeRewardPickupFullInventoryKeepsNoticeAndHandle(t *testing.T) {
	killer := peerVisibilityCharacter("RewardIdentityPacked", 0x01030a60, 0x02040a60, 1100, 2100, 0, 101, 201)
	wantVID := bootstrapRewardGroundItemVID(killer, rewardIdentityCharmVnum, 0)
	for slot := inventory.SlotIndex(0); slot < inventory.CarriedInventorySlotCount; slot++ {
		id := uint64(9000) + uint64(slot)
		if slot == 0 {
			id = uint64(wantVID)
		}
		killer.Inventory = append(killer.Inventory, inventory.ItemInstance{ID: id, Vnum: rewardIdentityTrinketVnum, Count: 1, Slot: slot})
	}
	run := startRewardIdentityKill(t, "rid-packed", 0x01050a60, rewardIdentityCharmVnum, 0, []loginticket.Character{killer})
	before := loadRewardIdentityCharacter(t, run.accounts, run.logins[0])

	out := pickupGroundItem(t, run.flows[0], run.ground.VID)
	if len(out) != 1 {
		t.Fatalf("expected the really full inventory to emit only the notice, got %d frames", len(out))
	}
	notice, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
	if err != nil || notice.Type != chatproto.ChatTypeInfo || notice.VID != 0 || notice.Message != itemPickupInventoryFullInfoMessage {
		t.Fatalf("unexpected full-inventory notice %+v err=%v", notice, err)
	}
	if !run.runtime.sharedWorld.GroundItemExists(run.ground.VID) {
		t.Fatal("expected the full-inventory pickup to leave the reward handle on the ground")
	}
	after := loadRewardIdentityCharacter(t, run.accounts, run.logins[0])
	if !reflect.DeepEqual(after.Inventory, before.Inventory) || !reflect.DeepEqual(after.Equipment, before.Equipment) {
		t.Fatalf("expected the rejected pickup to leave the account unchanged, got %#v want %#v", after.Inventory, before.Inventory)
	}
}
