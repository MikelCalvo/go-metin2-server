package player

import (
	"reflect"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
)

func TestWeaponItemUseBoundary(t *testing.T) {
	template := bootstrapConsumableTemplate(27001, 1, 1, 50, "consume")
	weapon := inventory.ItemInstance{ID: 1, Vnum: 27001, Count: 2, Equipped: true, EquipSlot: inventory.EquipmentSlotWeapon}
	for _, tc := range []struct {
		name      string
		equipment []inventory.ItemInstance
		reject    bool
	}{
		{"partial", []inventory.ItemInstance{weapon}, false},
		{"empty", nil, true},
		{"locked", []inventory.ItemInstance{{ID: 1, Vnum: 27001, Count: 2, Equipped: true, EquipSlot: inventory.EquipmentSlotWeapon, Locked: true}}, true},
		{"duplicate", []inventory.ItemInstance{weapon, {ID: 2, Vnum: 27001, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotWeapon}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := NewRuntime(loginticket.Character{Points: [255]int32{1: 700}, Equipment: tc.equipment}, SessionLink{})
			before := r.LiveCharacter()
			result, ok := r.UseItem(94, template)
			if ok == tc.reject {
				t.Fatalf("use accepted=%v result=%+v", ok, result)
			}
			if tc.reject {
				if !reflect.DeepEqual(before, r.LiveCharacter()) {
					t.Fatal("rejection mutated character")
				}
			} else if result.Slot != 94 || result.Item.Count != 1 || result.Item.EquipSlot != inventory.EquipmentSlotWeapon || result.PointValue != 750 {
				t.Fatalf("unexpected result: %+v", result)
			}
		})
	}
	r := NewRuntime(loginticket.Character{Points: [255]int32{1: 700}, Equipment: []inventory.ItemInstance{weapon}}, SessionLink{})
	template.EquipSlot = inventory.EquipmentSlotWeapon.String()
	before := r.LiveCharacter()
	if _, ok := r.UseItem(94, template); ok || !reflect.DeepEqual(before, r.LiveCharacter()) {
		t.Fatal("equippable template must fail closed")
	}
}
