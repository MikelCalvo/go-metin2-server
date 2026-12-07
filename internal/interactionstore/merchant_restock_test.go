package interactionstore

import (
	"encoding/json"
	"testing"
)

func TestMerchantRestockValidation(t *testing.T) {
	one, zero := uint32(1), uint32(0)
	d := Definition{Kind: KindShopPreview, Ref: "npc:restock", Title: "Shop", Catalog: []MerchantCatalogEntry{{ItemVnum: 1, Price: 1, Count: 1, RestockDelaySeconds: &one}}}
	if ValidDefinition(d) {
		t.Fatal("delay without stock")
	}
	d.Catalog[0].Stock = &one
	if !ValidDefinition(d) {
		t.Fatal("valid restock rejected")
	}
	store := NewMemoryStore()
	if err := store.Save(Snapshot{Definitions: []Definition{d}}); err != nil {
		t.Fatal(err)
	}
	one = 2
	saved, err := store.Load()
	if err != nil || *saved.Definitions[0].Catalog[0].RestockDelaySeconds != 1 {
		t.Fatalf("delay save alias: %+v %v", saved, err)
	}
	*saved.Definitions[0].Catalog[0].RestockDelaySeconds = 3
	saved, err = store.Load()
	if err != nil || *saved.Definitions[0].Catalog[0].RestockDelaySeconds != 1 {
		t.Fatalf("delay load alias: %+v %v", saved, err)
	}
	d.Catalog[0].RestockDelaySeconds = &zero
	if ValidDefinition(d) {
		t.Fatal("zero delay accepted")
	}
	for _, value := range []string{"null", "-1", "4294967296", "1.5", `"1"`} {
		var entry MerchantCatalogEntry
		if json.Unmarshal([]byte(`{"restock_delay_seconds":`+value+`}`), &entry) == nil {
			t.Errorf("accepted %s", value)
		}
	}
}
