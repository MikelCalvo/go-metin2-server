package minimal

import (
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	shopproto "github.com/MikelCalvo/go-metin2-server/internal/proto/shop"
)

func TestMerchantRestockDeadlineSharedReopen(t *testing.T) {
	first := merchantBuyerCharacter("RestockFirst", 0x0104012e, 0x0205012e, 500, nil)
	second := merchantBuyerCharacter("RestockSecond", 0x0104012f, 0x0205012f, 500, nil)
	d := defaultMerchantCatalogDefinition()
	stock, delay := uint32(1), uint32(10)
	d.Catalog[0].Stock, d.Catalog[0].RestockDelaySeconds = &stock, &delay
	tickets := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	runtime, _, flow1, actor, _ := setupMerchantBuySessionWithStoresAndCatalogDefinition(t, "restock-first", 0x2e2e2e2e, first, tickets, accounts, d)
	defer closeSessionFlow(t, flow1)
	issuePeerTicket(t, tickets, "restock-second", 0x2f2f2f2f, second)
	if err := accounts.Save(accountstore.Account{Login: "restock-second", Empire: second.Empire, Characters: []loginticket.Character{second}}); err != nil {
		t.Fatal(err)
	}
	flow2, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "restock-second", 0x2f2f2f2f)
	defer closeSessionFlow(t, flow2)
	now := time.Unix(100000, 0)
	runtime.now = func() time.Time { return now }
	interactWithMerchantForBuy(t, flow1, actor)
	interactWithMerchantForBuy(t, flow2, actor)
	request := decodeSingleFrame(t, shopproto.EncodeClientBuy(shopproto.ClientBuyPacket{CatalogSlot: 0}))
	buy := func() int {
		out, err := flow1.HandleClientFrame(request)
		if err != nil {
			t.Fatal(err)
		}
		return len(out)
	}
	if buy() == 0 {
		t.Fatal("initial purchase failed")
	}
	key := merchantStockKey{ref: d.Ref, slot: 0}
	deadline := runtime.merchantStock[key].deadline
	if !deadline.Equal(now.Add(10 * time.Second)) {
		t.Fatalf("deadline: %v", deadline)
	}
	if out, err := flow1.HandleClientFrame(decodeSingleFrame(t, shopproto.EncodeClientEnd())); err != nil || len(out) != 1 {
		t.Fatalf("close: %d %v", len(out), err)
	}
	now = deadline.Add(-time.Nanosecond)
	interactWithMerchantForBuy(t, flow1, actor)
	if buy() != 0 || !runtime.merchantStock[key].deadline.Equal(deadline) {
		t.Fatal("early purchase or reopening changed deadline")
	}
	now = deadline
	type result struct {
		n   int
		err error
	}
	results := make(chan result, 2)
	go func() { out, err := flow1.HandleClientFrame(request); results <- result{len(out), err} }()
	go func() { out, err := flow2.HandleClientFrame(request); results <- result{len(out), err} }()
	a, b := <-results, <-results
	if a.err != nil || b.err != nil || (a.n == 0) == (b.n == 0) {
		t.Fatalf("deadline race: %+v %+v", a, b)
	}
	state := runtime.merchantStock[key]
	if state.remaining != 0 || !state.deadline.Equal(now.Add(10*time.Second)) {
		t.Fatalf("new cycle: %+v", state)
	}
	if buy() != 0 {
		t.Fatal("replenished twice")
	}
	// A long idle interval creates only one refill, not accumulated periods.
	now = now.Add(time.Hour)
	if buy() == 0 || buy() != 0 {
		t.Fatal("idle interval did not give exactly one refill")
	}
	// A fresh runtime starts with full stock instead of retaining the deadline.
	fresh, _, freshFlow, freshActor, _ := setupMerchantBuySessionWithCatalogDefinition(t, "restock-fresh", 0x3e3e3e3e, first, d)
	defer closeSessionFlow(t, freshFlow)
	if len(fresh.merchantStock) != 0 {
		t.Fatal("fresh runtime retained stock state")
	}
	interactWithMerchantForBuy(t, freshFlow, freshActor)
	out, err := freshFlow.HandleClientFrame(request)
	if err != nil || len(out) == 0 {
		t.Fatalf("fresh runtime initial stock: %d %v", len(out), err)
	}
}

func TestMerchantRestockFailedSaveDoesNotStartDeadline(t *testing.T) {
	buyer := merchantBuyerCharacter("RestockFailure", 0x0104012e, 0x0205012e, 125, nil)
	d := defaultMerchantCatalogDefinition()
	stock, delay := uint32(1), uint32(10)
	d.Catalog[0].Stock, d.Catalog[0].RestockDelaySeconds = &stock, &delay
	accounts := &selectiveFailingAccountStore{}
	runtime, _, flow, actor, login := setupMerchantBuySessionWithStoresAndCatalogDefinition(t, "restock-failure", 0x2e2e2e2e, buyer, loginticket.NewFileStore(t.TempDir()), accounts, d)
	defer closeSessionFlow(t, flow)
	now := time.Unix(100000, 0)
	runtime.now = func() time.Time { return now }
	interactWithMerchantForBuy(t, flow, actor)
	request := decodeSingleFrame(t, shopproto.EncodeClientBuy(shopproto.ClientBuyPacket{CatalogSlot: 0}))
	accounts.failSaveLogin = login
	out, err := flow.HandleClientFrame(request)
	if err != nil || len(out) != 0 {
		t.Fatalf("failed save: %d %v", len(out), err)
	}
	key := merchantStockKey{ref: d.Ref, slot: 0}
	if state := runtime.merchantStock[key]; state.remaining != 1 || !state.deadline.IsZero() {
		t.Fatalf("failed save changed stock: %+v", state)
	}
	accounts.failSaveLogin = ""
	now = now.Add(time.Second)
	out, err = flow.HandleClientFrame(request)
	if err != nil || len(out) == 0 {
		t.Fatalf("retry: %d %v", len(out), err)
	}
	if state := runtime.merchantStock[key]; state.remaining != 0 || !state.deadline.Equal(now.Add(10*time.Second)) {
		t.Fatalf("retry deadline: %+v", state)
	}
}
