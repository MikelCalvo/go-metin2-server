package contentbundle

import (
	"encoding/json"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/interactionstore"
)

func TestMerchantStockBundleValidationAndPreview(t *testing.T) {
	d := testMerchantCatalogDefinition()
	stock := uint32(2)
	d.Catalog[0].Stock = &stock
	delay := uint32(30)
	d.Catalog[0].RestockDelaySeconds = &delay
	bundle := Bundle{StaticActors: []StaticActor{}, ItemTemplates: testMerchantItemTemplates(), InteractionDefinitions: []interactionstore.Definition{d}}
	raw, err := json.Marshal(bundle)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Bundle
	if err = json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	normalized, err := Canonicalize(decoded)
	if err != nil {
		t.Fatal(err)
	}
	if got := normalized.InteractionDefinitions[0].Catalog[0].Stock; got == nil || *got != 2 {
		t.Fatalf("stock lost: %+v", normalized)
	}
	summary, err := Summarize(decoded)
	if err != nil {
		t.Fatal(err)
	}
	if got := summary.ShopCatalogs[0].Entries[0].Stock; got == nil || *got != 2 {
		t.Fatalf("summary stock lost: %+v", summary.ShopCatalogs)
	}
	if got := summary.ShopCatalogs[0].Entries[0].RestockDelaySeconds; got == nil || *got != 30 {
		t.Fatalf("summary delay lost: %+v", summary.ShopCatalogs)
	}
	previous := Bundle{ItemTemplates: testMerchantItemTemplates(), InteractionDefinitions: []interactionstore.Definition{testMerchantCatalogDefinition()}}
	preview, err := BuildImportPreview(previous, decoded)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Deltas.ShopCatalogs) != 1 {
		t.Fatalf("stock delta missing: %+v", preview.Deltas.ShopCatalogs)
	}
	changed := decoded
	changed.InteractionDefinitions = append([]interactionstore.Definition(nil), decoded.InteractionDefinitions...)
	changed.InteractionDefinitions[0].Catalog = append([]interactionstore.MerchantCatalogEntry(nil), decoded.InteractionDefinitions[0].Catalog...)
	otherDelay := uint32(60)
	changed.InteractionDefinitions[0].Catalog[0].RestockDelaySeconds = &otherDelay
	preview, err = BuildImportPreview(decoded, changed)
	if err != nil || len(preview.Deltas.ShopCatalogs) != 1 {
		t.Fatalf("delay-only delta missing: %+v %v", preview.Deltas.ShopCatalogs, err)
	}
	zero := uint32(0)
	decoded.InteractionDefinitions[0].Catalog[0].Stock = &zero
	if _, err := Canonicalize(decoded); err == nil {
		t.Fatal("zero stock accepted by import validation")
	}
}
