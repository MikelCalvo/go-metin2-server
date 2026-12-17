package player

import (
	"reflect"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
)

func TestWornBatchDirectUse(t *testing.T) {
	cases := []struct {
		name string
		cell inventory.SlotIndex
		slot inventory.EquipmentSlot
	}{
		{"shield", 100, inventory.EquipmentSlotShield}, {"body", 90, inventory.EquipmentSlotBody}, {"head", 91, inventory.EquipmentSlotHead}, {"shoes", 92, inventory.EquipmentSlotShoes}, {"wrist", 93, inventory.EquipmentSlotWrist}, {"neck", 95, inventory.EquipmentSlotNeck}, {"ear", 96, inventory.EquipmentSlotEar}, {"arrow", 99, inventory.EquipmentSlotArrow}, {"hair", 110, inventory.EquipmentSlotHair},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			item := inventory.ItemInstance{ID: 21, Vnum: 27001, Count: 2, Equipped: true, EquipSlot: tc.slot}
			base := loginticket.Character{ID: 101, VID: 102, Name: "Batch", Points: [255]int32{1: 700}, Equipment: []inventory.ItemInstance{item}, Quickslots: []loginticket.Quickslot{{Position: 2, Type: 1, Slot: uint8(tc.cell)}}}
			template := bootstrapConsumableTemplate(27001, 1, 1, 50, "use")
			r := NewRuntime(base, SessionLink{Login: "batch", CharacterIndex: 1})
			result, ok := r.UseItem(tc.cell, template)
			if !ok || result.Item.Count != 1 || result.Slot != tc.cell || result.PointValue != 750 {
				t.Fatalf("partial: %+v %v", result, ok)
			}
			result, ok = r.UseItem(tc.cell, template)
			if !ok || !result.ItemRemoved || result.PointValue != 800 {
				t.Fatalf("last: %+v %v", result, ok)
			}
			live := r.LiveCharacter()
			if len(live.Equipment) != 0 || !reflect.DeepEqual(live.Quickslots, base.Quickslots) {
				t.Fatalf("last state: %+v", live)
			}
			guards := []struct {
				name  string
				items []inventory.ItemInstance
				equip bool
			}{
				{name: "empty"}, {name: "locked", items: []inventory.ItemInstance{func() inventory.ItemInstance { x := item; x.Locked = true; return x }()}},
				{name: "duplicate", items: []inventory.ItemInstance{item, item}}, {name: "malformed", items: []inventory.ItemInstance{func() inventory.ItemInstance { x := item; x.ID = 0; return x }()}},
				{name: "equippable", items: []inventory.ItemInstance{item}, equip: true},
			}
			for _, g := range guards {
				t.Run(g.name, func(t *testing.T) {
					c := base
					c.Equipment = g.items
					r := NewRuntime(c, SessionLink{Login: "batch", CharacterIndex: 1})
					before := r.LiveCharacter()
					tmp := template
					if g.equip {
						tmp.EquipSlot = tc.slot.String()
					}
					if out, ok := r.UseItem(tc.cell, tmp); ok {
						t.Fatalf("guard accepted: %+v", out)
					}
					if !reflect.DeepEqual(before, r.LiveCharacter()) {
						t.Fatal("guard mutated state")
					}
				})
			}
		})
	}
}
