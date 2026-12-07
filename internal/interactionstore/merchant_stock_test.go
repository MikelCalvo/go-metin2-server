package interactionstore

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestMerchantStockValidationAndIsolation(t *testing.T) {
	one, zero := uint32(1), uint32(0)
	base := Definition{Kind: KindShopPreview, Ref: "npc:stock", Title: "Stock", Catalog: []MerchantCatalogEntry{{Slot: 0, ItemVnum: 1, Price: 1, Count: 1, Stock: &one}}}
	store := NewMemoryStore()
	if err := store.Save(Snapshot{Definitions: []Definition{base}}); err != nil {
		t.Fatal(err)
	}
	one = 7
	saved, err := store.Load()
	if err != nil || *saved.Definitions[0].Catalog[0].Stock != 1 {
		t.Fatalf("stock alias or load: %+v %v", saved, err)
	}
	*saved.Definitions[0].Catalog[0].Stock = 9
	saved, _ = store.Load()
	if *saved.Definitions[0].Catalog[0].Stock != 1 {
		t.Fatal("load aliases stock")
	}
	if err := NewSQLStore(nil).Save(saved); !errors.Is(err, ErrInvalidSnapshot) {
		t.Fatalf("SQL stock: %v", err)
	}
	base.Catalog[0].Stock = &zero
	if ValidDefinition(base) {
		t.Fatal("zero stock accepted")
	}
	base.Catalog[0].Stock = &one
	base.Catalog = append(base.Catalog, MerchantCatalogEntry{Slot: 1, ItemVnum: 2, Price: 1, Count: 1, Stock: &one})
	if ValidDefinition(base) {
		t.Fatal("multiple finite entries accepted")
	}
	base.Catalog = base.Catalog[:1]
	base.Tabs = []MerchantCatalogTab{{Name: "Goods"}}
	if ValidDefinition(base) {
		t.Fatal("tabbed stock accepted")
	}
}

func TestMerchantStockJSONRejectsInvalid(t *testing.T) {
	for _, stock := range []string{"null", "-1", "4294967296", "1.5", "\"1\""} {
		var e MerchantCatalogEntry
		if err := json.Unmarshal([]byte(`{"slot":0,"item_vnum":1,"price":1,"count":1,"stock":`+stock+`}`), &e); err == nil {
			t.Errorf("accepted %s", stock)
		}
	}
	var e MerchantCatalogEntry
	if err := json.Unmarshal([]byte(`{"slot":0,"item_vnum":1,"price":1,"count":1,"typo":1}`), &e); err == nil {
		t.Fatal("accepted unknown field")
	}
}
