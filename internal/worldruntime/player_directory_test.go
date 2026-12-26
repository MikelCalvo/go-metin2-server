package worldruntime

import (
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
)

// Snapshots detach optional sockets and attributes independently per item, retaining
// explicit zero and nil; only Register or Update may publish caller changes.
func TestPlayerItemSnapshotIsolation(t *testing.T) {
	for _, store := range []string{"directory", "map"} {
		for _, stage := range []string{"register", "update"} {
			for _, source := range []string{"input", "entity", "vid", "name", "characters"} {
				if store == "map" && source != "input" && source != "characters" {
					continue
				}
				t.Run(store+"/"+stage+"/"+source, func(t *testing.T) {
					player := newPlayerEntity(1, entityRegistryCharacter("Alpha", 0x02040101, 1, 1100, 2100))
					directory := NewPlayerDirectory()
					index := NewMapIndex(NewBootstrapTopology(0))
					register, update := directory.Register, directory.Update
					if store == "map" {
						register, update = index.Register, index.Update
					}
					makeItems := func(value int32) {
						sockets := inventory.SocketValues{value, 2, 3}
						attrs := inventory.AttributeValues{{Type: 1, Value: int16(value)}}
						zeros := inventory.SocketValues{}
						zeroAttrs := inventory.AttributeValues{}
						items := []inventory.ItemInstance{
							{ID: 1, Vnum: 100, Count: 1, Sockets: &sockets, Attributes: &attrs},
							{ID: 2, Vnum: 200, Count: 2, Sockets: &zeros, Attributes: &zeroAttrs},
							{ID: 3, Vnum: 300, Count: 3},
						}
						// Inputs intentionally share pointers between inventory and equipment.
						player.Character.Inventory = append([]inventory.ItemInstance(nil), items...)
						player.Character.Equipment = append([]inventory.ItemInstance(nil), items...)
						player.Character.Quickslots = []loginticket.Quickslot{{Type: 1, Position: 2}}
					}
					makeItems(10)
					if !register(player) {
						t.Fatal("register failed")
					}
					if stage == "update" {
						makeItems(20)
						player.Character.Quickslots[0].Position = 3
						if !update(player) {
							t.Fatal("update failed")
						}
					}
					wantValue, wantQuickslot := int32(10), uint8(2)
					if stage == "update" {
						wantValue, wantQuickslot = 20, 3
					}
					read := func(kind string) loginticket.Character {
						var p PlayerEntity
						var ok bool
						switch kind {
						case "entity":
							p, ok = directory.ByEntityID(player.Entity.ID)
						case "vid":
							p, ok = directory.ByVID(player.Entity.VID)
						case "name":
							p, ok = directory.ByName(player.Entity.Name)
						case "characters":
							var chars []loginticket.Character
							if store == "map" {
								chars = index.PlayerCharacters(1)
							} else {
								chars = directory.PlayerCharacters()
							}
							if len(chars) != 1 {
								t.Fatalf("characters: %d", len(chars))
							}
							return chars[0]
						default:
							t.Fatalf("unknown read %s", kind)
						}
						if !ok {
							t.Fatalf("lookup %s failed", kind)
						}
						return p.Character
					}
					check := func(c loginticket.Character) {
						t.Helper()
						for _, items := range [][]inventory.ItemInstance{c.Inventory, c.Equipment} {
							if len(items) != 3 || items[0].Vnum != 100 || items[0].Count != 1 || items[0].Sockets == nil || items[0].Attributes == nil || (*items[0].Sockets)[0] != wantValue || (*items[0].Attributes)[0] != (inventory.Attribute{Type: 1, Value: int16(wantValue)}) || items[1].Sockets == nil || *items[1].Sockets != (inventory.SocketValues{}) || items[1].Attributes == nil || *items[1].Attributes != (inventory.AttributeValues{}) || items[2].Sockets != nil || items[2].Attributes != nil {
								t.Fatalf("item snapshot changed: %+v", items)
							}
						}
						if len(c.Quickslots) != 1 || c.Quickslots[0] != (loginticket.Quickslot{Type: 1, Position: wantQuickslot}) {
							t.Fatalf("quickslots: %+v", c.Quickslots)
						}
					}
					check(read("characters"))
					// A single returned snapshot also owns separate copies per object,
					// even when its input pointers were shared.
					isolated := read("characters")
					(*isolated.Inventory[0].Sockets)[0] = 77
					(*isolated.Inventory[0].Attributes)[0].Value = 77
					if (*isolated.Equipment[0].Sockets)[0] != wantValue || (*isolated.Equipment[0].Attributes)[0].Value != int16(wantValue) {
						t.Fatal("items within one snapshot share pointers")
					}
					c := player.Character
					if source != "input" {
						c = read(source)
					}
					for _, items := range [][]inventory.ItemInstance{c.Inventory, c.Equipment} {
						(*items[0].Sockets)[0] = 99
						(*items[0].Attributes)[0].Value = 99
						(*items[1].Sockets)[0] = 99
						(*items[1].Attributes)[0].Value = 99
						items[0].Vnum = 999
					}
					c.Quickslots[0].Position = 99
					check(read("characters"))
					if store == "directory" {
						for _, kind := range []string{"entity", "vid", "name"} {
							check(read(kind))
						}
					}
				})
			}
		}
	}
}

func TestPlayerDirectoryLooksUpPlayersByEntityID(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 1, 1100, 2100))
	bravo := registry.RegisterPlayer(entityRegistryCharacter("Bravo", 0x02040102, 42, 1300, 2300))

	directory := NewPlayerDirectory()
	if !directory.Register(alpha) || !directory.Register(bravo) {
		t.Fatal("expected player directory registration to succeed")
	}

	lookup, ok := directory.ByEntityID(alpha.Entity.ID)
	if !ok || lookup.Entity.ID != alpha.Entity.ID || lookup.Entity.Name != "Alpha" {
		t.Fatalf("expected entity-id lookup to return Alpha, got entity=%+v ok=%v", lookup, ok)
	}
}

func TestPlayerDirectoryLooksUpPlayersByVIDAndExactName(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 1, 1100, 2100))
	bravo := registry.RegisterPlayer(entityRegistryCharacter("Bravo", 0x02040102, 42, 1300, 2300))

	directory := NewPlayerDirectory()
	if !directory.Register(alpha) || !directory.Register(bravo) {
		t.Fatal("expected player directory registration to succeed")
	}

	byVID, ok := directory.ByVID(bravo.Entity.VID)
	if !ok || byVID.Entity.ID != bravo.Entity.ID || byVID.Entity.Name != "Bravo" {
		t.Fatalf("expected VID lookup to return Bravo, got entity=%+v ok=%v", byVID, ok)
	}

	byName, ok := directory.ByName(alpha.Entity.Name)
	if !ok || byName.Entity.ID != alpha.Entity.ID || byName.Entity.VID != alpha.Entity.VID {
		t.Fatalf("expected exact-name lookup to return Alpha, got entity=%+v ok=%v", byName, ok)
	}
}

func TestPlayerDirectoryRejectsMalformedPlayerNames(t *testing.T) {
	directory := NewPlayerDirectory()
	cases := []struct {
		name       string
		playerName string
	}{
		{name: "whitespace only", playerName: "   "},
		{name: "leading and trailing whitespace", playerName: " Alpha "},
		{name: "embedded NUL", playerName: "Alpha\x00Shadow"},
		{name: "invalid utf8", playerName: string([]byte{'B', 'a', 'd', 0xff})},
	}

	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			player := newPlayerEntity(uint64(index+1), entityRegistryCharacter(tc.playerName, uint32(0x02040101+index), 1, 1100, 2100))
			if directory.Register(player) {
				t.Fatalf("expected malformed player name %q to be rejected", tc.playerName)
			}
			if characters := directory.PlayerCharacters(); len(characters) != 0 {
				t.Fatalf("expected rejected malformed player name not to enter directory snapshots, got %+v", characters)
			}
		})
	}
}

func TestPlayerDirectoryRejectsMismatchedEntityAndCharacterVID(t *testing.T) {
	directory := NewPlayerDirectory()
	player := newPlayerEntity(1, entityRegistryCharacter("Alpha", 0x02040101, 1, 1100, 2100))
	player.Entity.VID = 0x02040999

	if directory.Register(player) {
		t.Fatal("expected player directory to reject mismatched entity and character VIDs")
	}
	if _, ok := directory.ByVID(player.Entity.VID); ok {
		t.Fatal("expected mismatched player entity VID not to be indexed")
	}
	if characters := directory.PlayerCharacters(); len(characters) != 0 {
		t.Fatalf("expected mismatched player not to enter directory snapshots, got %+v", characters)
	}
}

func TestPlayerDirectoryUpdateRejectsMismatchedEntityAndCharacterVID(t *testing.T) {
	directory := NewPlayerDirectory()
	player := newPlayerEntity(1, entityRegistryCharacter("Alpha", 0x02040101, 1, 1100, 2100))
	if !directory.Register(player) {
		t.Fatal("expected initial player directory registration to succeed")
	}

	updated := player
	updated.Entity.VID = 0x02040999
	updated.Character.X = 1900
	if directory.Update(updated) {
		t.Fatal("expected player directory update to reject mismatched entity and character VIDs")
	}
	lookup, ok := directory.ByVID(player.Entity.VID)
	if !ok || lookup.Character.X != 1100 || lookup.Entity.VID != player.Entity.VID || lookup.Character.VID != player.Character.VID {
		t.Fatalf("expected original player to remain after rejected VID mismatch, got player=%+v ok=%v", lookup, ok)
	}
	if _, ok := directory.ByVID(updated.Entity.VID); ok {
		t.Fatal("expected mismatched update VID not to be indexed")
	}
}

func TestPlayerDirectoryAllowsInternalWhitespaceInPlayerNames(t *testing.T) {
	directory := NewPlayerDirectory()
	player := newPlayerEntity(1, entityRegistryCharacter("Invalid Owner", 0x02040101, 1, 1100, 2100))

	if !directory.Register(player) {
		t.Fatal("expected internal whitespace to stay accepted by the bootstrap runtime name validator")
	}
	lookup, ok := directory.ByName("Invalid Owner")
	if !ok || lookup.Entity.ID != player.Entity.ID {
		t.Fatalf("expected exact-name lookup for internal-whitespace player, got player=%+v ok=%v", lookup, ok)
	}
}

func TestPlayerDirectoryUpdatesVIDAndExactNameIndexes(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 1, 1100, 2100))

	directory := NewPlayerDirectory()
	if !directory.Register(alpha) {
		t.Fatal("expected player directory registration to succeed")
	}

	updated := alpha
	updated.Entity.VID = 0x02040111
	updated.Entity.Name = "AlphaPrime"
	updated.Character.VID = 0x02040111
	updated.Character.Name = "AlphaPrime"
	updated.Character.MapIndex = 42
	if !directory.Update(updated) {
		t.Fatal("expected player directory update to succeed")
	}

	if _, ok := directory.ByVID(alpha.Entity.VID); ok {
		t.Fatal("expected old VID index to be cleared after update")
	}
	if _, ok := directory.ByName(alpha.Entity.Name); ok {
		t.Fatal("expected old exact-name index to be cleared after update")
	}
	byVID, ok := directory.ByVID(updated.Entity.VID)
	if !ok || byVID.Entity.Name != "AlphaPrime" || byVID.Character.MapIndex != 42 {
		t.Fatalf("expected updated VID lookup to return AlphaPrime, got entity=%+v ok=%v", byVID, ok)
	}
	byName, ok := directory.ByName(updated.Entity.Name)
	if !ok || byName.Entity.ID != updated.Entity.ID || byName.Entity.VID != updated.Entity.VID {
		t.Fatalf("expected updated exact-name lookup to return AlphaPrime, got entity=%+v ok=%v", byName, ok)
	}
}

func TestPlayerDirectoryRemoveClearsEntityIDVIDAndNameIndexes(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 1, 1100, 2100))

	directory := NewPlayerDirectory()
	if !directory.Register(alpha) {
		t.Fatal("expected player directory registration to succeed")
	}

	removed, ok := directory.Remove(alpha.Entity.ID)
	if !ok || removed.Entity.ID != alpha.Entity.ID {
		t.Fatalf("expected remove to return Alpha, got entity=%+v ok=%v", removed, ok)
	}
	if _, ok := directory.ByEntityID(alpha.Entity.ID); ok {
		t.Fatal("expected entity-id lookup to be cleared after removal")
	}
	if _, ok := directory.ByVID(alpha.Entity.VID); ok {
		t.Fatal("expected VID lookup to be cleared after removal")
	}
	if _, ok := directory.ByName(alpha.Entity.Name); ok {
		t.Fatal("expected exact-name lookup to be cleared after removal")
	}
}

func TestPlayerDirectoryRegisterReclaimsStaleVIDAndNameIndexes(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 1, 1100, 2100))
	bravo := newPlayerEntity(alpha.Entity.ID+1, entityRegistryCharacter(alpha.Entity.Name, alpha.Entity.VID, 42, 1300, 2300))

	directory := NewPlayerDirectory()
	directory.entityIDByVID[alpha.Entity.VID] = alpha.Entity.ID
	directory.entityIDByName[alpha.Entity.Name] = alpha.Entity.ID

	if !directory.Register(bravo) {
		t.Fatal("expected stale secondary indexes without entity ownership to be reclaimed during register")
	}
	byVID, ok := directory.ByVID(alpha.Entity.VID)
	if !ok || byVID.Entity.ID != bravo.Entity.ID {
		t.Fatalf("expected VID lookup to resolve registered replacement, got entity=%+v ok=%v", byVID, ok)
	}
	byName, ok := directory.ByName(alpha.Entity.Name)
	if !ok || byName.Entity.ID != bravo.Entity.ID {
		t.Fatalf("expected exact-name lookup to resolve registered replacement, got entity=%+v ok=%v", byName, ok)
	}
}

func TestPlayerDirectoryLookupPrunesStaleVIDAndNameIndexes(t *testing.T) {
	directory := NewPlayerDirectory()
	directory.entityIDByVID[0x02040101] = 99
	directory.entityIDByName["Ghost"] = 99

	if player, ok := directory.ByVID(0x02040101); ok {
		t.Fatalf("expected stale VID lookup to fail, got %+v", player)
	}
	if _, exists := directory.entityIDByVID[0x02040101]; exists {
		t.Fatal("expected stale VID index to be pruned after lookup")
	}
	if player, ok := directory.ByName("Ghost"); ok {
		t.Fatalf("expected stale exact-name lookup to fail, got %+v", player)
	}
	if _, exists := directory.entityIDByName["Ghost"]; exists {
		t.Fatal("expected stale exact-name index to be pruned after lookup")
	}
}

func TestPlayerDirectoryLookupPrunesStaleAliasesForSurvivingEntity(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 1, 1100, 2100))
	directory := NewPlayerDirectory()
	if !directory.Register(alpha) {
		t.Fatal("expected player directory registration to succeed")
	}
	directory.entityIDByVID[0x02040999] = alpha.Entity.ID
	directory.entityIDByName["GhostAlpha"] = alpha.Entity.ID

	if player, ok := directory.ByVID(0x02040999); ok {
		t.Fatalf("expected stale VID alias for surviving entity to fail, got %+v", player)
	}
	if _, exists := directory.entityIDByVID[0x02040999]; exists {
		t.Fatal("expected stale VID alias for surviving entity to be pruned after lookup")
	}
	if player, ok := directory.ByName("GhostAlpha"); ok {
		t.Fatalf("expected stale name alias for surviving entity to fail, got %+v", player)
	}
	if _, exists := directory.entityIDByName["GhostAlpha"]; exists {
		t.Fatal("expected stale name alias for surviving entity to be pruned after lookup")
	}
	if player, ok := directory.ByVID(alpha.Entity.VID); !ok || player.Entity.ID != alpha.Entity.ID {
		t.Fatalf("expected current VID lookup to remain intact, got player=%+v ok=%v", player, ok)
	}
	if player, ok := directory.ByName(alpha.Entity.Name); !ok || player.Entity.ID != alpha.Entity.ID {
		t.Fatalf("expected current exact-name lookup to remain intact, got player=%+v ok=%v", player, ok)
	}
}

func TestPlayerDirectoryRegisterPrunesStaleAliasesForSameEntityID(t *testing.T) {
	directory := NewPlayerDirectory()
	player := newPlayerEntity(17, entityRegistryCharacter("Alpha", 0x02040101, 1, 1100, 2100))
	directory.entityIDByVID[0x02040999] = player.Entity.ID
	directory.entityIDByName["GhostAlpha"] = player.Entity.ID

	if !directory.Register(player) {
		t.Fatal("expected player registration to prune stale aliases for the same entity ID")
	}
	if _, ok := directory.ByVID(0x02040999); ok {
		t.Fatal("expected stale VID alias to be absent after registration")
	}
	if _, ok := directory.ByName("GhostAlpha"); ok {
		t.Fatal("expected stale exact-name alias to be absent after registration")
	}
	if lookup, ok := directory.ByVID(player.Entity.VID); !ok || lookup.Entity.ID != player.Entity.ID {
		t.Fatalf("expected current VID lookup after registration, got player=%+v ok=%v", lookup, ok)
	}
	if lookup, ok := directory.ByName(player.Entity.Name); !ok || lookup.Entity.ID != player.Entity.ID {
		t.Fatalf("expected current exact-name lookup after registration, got player=%+v ok=%v", lookup, ok)
	}
}

func TestPlayerDirectoryRegisterPrunesNonCanonicalAliasesForSurvivingPlayer(t *testing.T) {
	directory := NewPlayerDirectory()
	alpha := newPlayerEntity(17, entityRegistryCharacter("AlphaPrime", 0x02040111, 1, 1100, 2100))
	if !directory.Register(alpha) {
		t.Fatal("expected current AlphaPrime registration to succeed")
	}
	directory.entityIDByVID[0x02040101] = alpha.Entity.ID
	directory.entityIDByName["Alpha"] = alpha.Entity.ID

	bravo := newPlayerEntity(18, entityRegistryCharacter("Alpha", 0x02040101, 42, 1300, 2300))
	if !directory.Register(bravo) {
		t.Fatal("expected player registration to reclaim stale non-canonical aliases from surviving player")
	}
	byOldVID, ok := directory.ByVID(bravo.Entity.VID)
	if !ok || byOldVID.Entity.ID != bravo.Entity.ID || byOldVID.Entity.Name != "Alpha" {
		t.Fatalf("expected old VID to resolve to new Alpha owner, got player=%+v ok=%v", byOldVID, ok)
	}
	byOldName, ok := directory.ByName(bravo.Entity.Name)
	if !ok || byOldName.Entity.ID != bravo.Entity.ID || byOldName.Entity.VID != bravo.Entity.VID {
		t.Fatalf("expected old exact name to resolve to new Alpha owner, got player=%+v ok=%v", byOldName, ok)
	}
	byCurrentVID, ok := directory.ByVID(alpha.Entity.VID)
	if !ok || byCurrentVID.Entity.ID != alpha.Entity.ID || byCurrentVID.Entity.Name != "AlphaPrime" {
		t.Fatalf("expected AlphaPrime canonical VID to remain intact, got player=%+v ok=%v", byCurrentVID, ok)
	}
	byCurrentName, ok := directory.ByName(alpha.Entity.Name)
	if !ok || byCurrentName.Entity.ID != alpha.Entity.ID || byCurrentName.Entity.VID != alpha.Entity.VID {
		t.Fatalf("expected AlphaPrime canonical name to remain intact, got player=%+v ok=%v", byCurrentName, ok)
	}
}

func TestPlayerDirectoryUpdatePrunesStaleAliasesForSameEntityID(t *testing.T) {
	registry := NewEntityRegistry()
	alpha := registry.RegisterPlayer(entityRegistryCharacter("Alpha", 0x02040101, 1, 1100, 2100))
	directory := NewPlayerDirectory()
	if !directory.Register(alpha) {
		t.Fatal("expected player directory registration to succeed")
	}
	directory.entityIDByVID[0x02040999] = alpha.Entity.ID
	directory.entityIDByName["GhostAlpha"] = alpha.Entity.ID

	updated := alpha
	updated.Entity.VID = 0x02040111
	updated.Entity.Name = "AlphaPrime"
	updated.Character.VID = 0x02040111
	updated.Character.Name = "AlphaPrime"
	if !directory.Update(updated) {
		t.Fatal("expected player directory update to succeed")
	}
	if _, ok := directory.ByVID(alpha.Entity.VID); ok {
		t.Fatal("expected previous VID lookup to be cleared after update")
	}
	if _, ok := directory.ByName(alpha.Entity.Name); ok {
		t.Fatal("expected previous exact-name lookup to be cleared after update")
	}
	if _, ok := directory.ByVID(0x02040999); ok {
		t.Fatal("expected stale VID alias to be absent after update")
	}
	if _, ok := directory.ByName("GhostAlpha"); ok {
		t.Fatal("expected stale exact-name alias to be absent after update")
	}
	if lookup, ok := directory.ByVID(updated.Entity.VID); !ok || lookup.Entity.ID != updated.Entity.ID || lookup.Entity.Name != "AlphaPrime" {
		t.Fatalf("expected current VID lookup after update, got player=%+v ok=%v", lookup, ok)
	}
	if lookup, ok := directory.ByName(updated.Entity.Name); !ok || lookup.Entity.ID != updated.Entity.ID || lookup.Entity.VID != updated.Entity.VID {
		t.Fatalf("expected current exact-name lookup after update, got player=%+v ok=%v", lookup, ok)
	}
}

func TestPlayerDirectoryUpdatePrunesNonCanonicalAliasesForSurvivingPlayer(t *testing.T) {
	directory := NewPlayerDirectory()
	alpha := newPlayerEntity(17, entityRegistryCharacter("AlphaPrime", 0x02040111, 1, 1100, 2100))
	bravo := newPlayerEntity(18, entityRegistryCharacter("Bravo", 0x02040102, 42, 1300, 2300))
	if !directory.Register(alpha) || !directory.Register(bravo) {
		t.Fatal("expected initial player registrations to succeed")
	}
	directory.entityIDByVID[0x02040101] = alpha.Entity.ID
	directory.entityIDByName["Alpha"] = alpha.Entity.ID

	updatedBravo := bravo
	updatedBravo.Entity.VID = 0x02040101
	updatedBravo.Entity.Name = "Alpha"
	updatedBravo.Character.VID = updatedBravo.Entity.VID
	updatedBravo.Character.Name = updatedBravo.Entity.Name
	if !directory.Update(updatedBravo) {
		t.Fatal("expected player update to reclaim stale non-canonical aliases from surviving player")
	}
	byOldVID, ok := directory.ByVID(updatedBravo.Entity.VID)
	if !ok || byOldVID.Entity.ID != updatedBravo.Entity.ID || byOldVID.Entity.Name != "Alpha" {
		t.Fatalf("expected old VID to resolve to updated Bravo/Alpha owner, got player=%+v ok=%v", byOldVID, ok)
	}
	byOldName, ok := directory.ByName(updatedBravo.Entity.Name)
	if !ok || byOldName.Entity.ID != updatedBravo.Entity.ID || byOldName.Entity.VID != updatedBravo.Entity.VID {
		t.Fatalf("expected old exact name to resolve to updated Bravo/Alpha owner, got player=%+v ok=%v", byOldName, ok)
	}
	byCurrentVID, ok := directory.ByVID(alpha.Entity.VID)
	if !ok || byCurrentVID.Entity.ID != alpha.Entity.ID || byCurrentVID.Entity.Name != "AlphaPrime" {
		t.Fatalf("expected AlphaPrime canonical VID to remain intact, got player=%+v ok=%v", byCurrentVID, ok)
	}
	byCurrentName, ok := directory.ByName(alpha.Entity.Name)
	if !ok || byCurrentName.Entity.ID != alpha.Entity.ID || byCurrentName.Entity.VID != alpha.Entity.VID {
		t.Fatalf("expected AlphaPrime canonical name to remain intact, got player=%+v ok=%v", byCurrentName, ok)
	}
}

func TestPlayerDirectoryRemovePrunesStaleVIDAndNameIndexes(t *testing.T) {
	directory := NewPlayerDirectory()
	directory.entityIDByVID[0x02040101] = 99
	directory.entityIDByName["Ghost"] = 99

	if player, ok := directory.Remove(99); ok {
		t.Fatalf("expected remove to report missing player entry, got %+v", player)
	}
	if _, exists := directory.entityIDByVID[0x02040101]; exists {
		t.Fatal("expected stale VID index to be pruned during remove")
	}
	if _, exists := directory.entityIDByName["Ghost"]; exists {
		t.Fatal("expected stale exact-name index to be pruned during remove")
	}
}

func TestPlayerDirectoryLookupsDeepCloneItemState(t *testing.T) {
	registry := NewEntityRegistry()
	alphaCharacter := entityRegistryCharacter("Alpha", 0x02040101, 1, 1100, 2100)
	alphaCharacter.Inventory = append(alphaCharacter.Inventory, inventory.ItemInstance{ID: 101, Vnum: 27001, Count: 1})
	alphaCharacter.Equipment = append(alphaCharacter.Equipment, inventory.ItemInstance{ID: 201, Vnum: 11299, Count: 1})
	alphaCharacter.Quickslots = append(alphaCharacter.Quickslots, loginticket.Quickslot{Type: 1, Position: 2})
	alpha := registry.RegisterPlayer(alphaCharacter)

	directory := NewPlayerDirectory()
	if !directory.Register(alpha) {
		t.Fatal("expected player directory registration to succeed")
	}

	byEntityID, ok := directory.ByEntityID(alpha.Entity.ID)
	if !ok {
		t.Fatal("expected entity-id lookup to succeed")
	}
	byEntityID.Character.Inventory[0].Vnum = 11111
	byEntityID.Character.Equipment[0].Vnum = 22222
	byEntityID.Character.Quickslots[0].Position = 9

	byVID, ok := directory.ByVID(alpha.Entity.VID)
	if !ok {
		t.Fatal("expected VID lookup to succeed")
	}
	byVID.Character.Inventory[0].Count = 7

	byName, ok := directory.ByName(alpha.Entity.Name)
	if !ok {
		t.Fatal("expected exact-name lookup to succeed")
	}
	byName.Character.Equipment[0].Count = 8

	characters := directory.PlayerCharacters()
	characters[0].Inventory[0].Vnum = 33333

	stored, ok := directory.ByEntityID(alpha.Entity.ID)
	if !ok {
		t.Fatal("expected stored player to remain present")
	}
	if stored.Character.Inventory[0].Vnum != 27001 || stored.Character.Inventory[0].Count != 1 {
		t.Fatalf("expected stored inventory to stay cloned, got %+v", stored.Character.Inventory)
	}
	if stored.Character.Equipment[0].Vnum != 11299 || stored.Character.Equipment[0].Count != 1 {
		t.Fatalf("expected stored equipment to stay cloned, got %+v", stored.Character.Equipment)
	}
	if stored.Character.Quickslots[0].Position != 2 {
		t.Fatalf("expected stored quickslots to stay cloned, got %+v", stored.Character.Quickslots)
	}
}
