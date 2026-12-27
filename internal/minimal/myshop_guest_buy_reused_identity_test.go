package minimal

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	itemcatalog "github.com/MikelCalvo/go-metin2-server/internal/itemstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	combatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/combat"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	shopproto "github.com/MikelCalvo/go-metin2-server/internal/proto/shop"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/service"
)

const (
	myShopIdentityPrice      uint32 = 1500
	myShopIdentityDisplayPos uint8  = 7
	myShopIdentityHostGold   uint64 = 5000
	myShopIdentityGuestGold  uint64 = 22222
	// The host bag identity sits above every guest identity used below, so a
	// fresh identity derived from the host side would be easy to notice.
	myShopIdentityHostBagID uint64 = 40
)

// myShopIdentityAccounts wraps a real account store so a test can make the
// saves of one login fail after both sessions have been set up.
type myShopIdentityAccounts struct {
	accountstore.Store
	failLogin string
}

func (s *myShopIdentityAccounts) Save(account accountstore.Account) error {
	if s.failLogin != "" && account.Login == s.failLogin {
		return errors.New("account save failed")
	}
	return s.Store.Save(account)
}

type myShopIdentityRun struct {
	t          *testing.T
	runtime    *gameRuntime
	accounts   *myShopIdentityAccounts
	host       loginticket.Character
	guest      loginticket.Character
	hostLogin  string
	guestLogin string
	hostFlow   service.SessionFlow
	guestFlow  service.SessionFlow
}

func myShopIdentityTemplates() []itemcatalog.Template {
	return []itemcatalog.Template{
		{Vnum: 27001, Name: "Red", Stackable: true, MaxCount: 200},
		{Vnum: 27002, Name: "Blue", Stackable: true, MaxCount: 200},
		{Vnum: 11581, Name: "Armor", MaxCount: 1, EquipSlot: inventory.EquipmentSlotBody.String()},
		{Vnum: myShopOpenSilkBagVnum, Name: "Silk Bag", Stackable: true, MaxCount: 200},
	}
}

// myShopIdentityCharacters builds a host holding the listed stack (plus an
// unlisted silk bag, which opens the shop without consuming anything) and a
// guest that has not bought anything yet.
func myShopIdentityCharacters(seed uint32, hostStack inventory.ItemInstance) (loginticket.Character, loginticket.Character) {
	host := peerVisibilityCharacter("MyShopIdHost", 0x01030d00+seed*2, 0x02040d00+seed*2, 1100, 2100, 0, 101, 201)
	host.Gold = myShopIdentityHostGold
	host.Inventory = []inventory.ItemInstance{
		{ID: myShopIdentityHostBagID, Vnum: myShopOpenSilkBagVnum, Count: 1, Slot: 3},
		hostStack,
	}
	guest := peerVisibilityCharacter("MyShopIdGuest", 0x01030d01+seed*2, 0x02040d01+seed*2, 1120, 2120, 0, 101, 201)
	guest.Gold = myShopIdentityGuestGold
	return host, guest
}

// newMyShopIdentityRun seeds both accounts, enters both sessions, lets the host
// open the private shop with the stack in cell 5 and lets the guest examine it.
func newMyShopIdentityRun(t *testing.T, seed uint32, host loginticket.Character, guest loginticket.Character) *myShopIdentityRun {
	t.Helper()
	hostLogin := fmt.Sprintf("myshop-identity-host-%d", seed)
	guestLogin := fmt.Sprintf("myshop-identity-guest-%d", seed)
	hostKey := 0x7d000000 + seed*2
	guestKey := hostKey + 1
	tickets := loginticket.NewFileStore(t.TempDir())
	issuePeerTicket(t, tickets, hostLogin, hostKey, host)
	issuePeerTicket(t, tickets, guestLogin, guestKey, guest)
	accounts := &myShopIdentityAccounts{Store: accountstore.NewFileStore(t.TempDir())}
	for _, account := range []accountstore.Account{
		{Login: hostLogin, Empire: host.Empire, Characters: cloneCharacters([]loginticket.Character{host})},
		{Login: guestLogin, Empire: guest.Empire, Characters: cloneCharacters([]loginticket.Character{guest})},
	} {
		if err := accounts.Save(account); err != nil {
			t.Fatalf("seed account %s: %v", account.Login, err)
		}
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, tickets, accounts, nil, nil, newItemTemplateStore(t, myShopIdentityTemplates()), nil)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	hostFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), hostLogin, hostKey)
	t.Cleanup(func() { closeSessionFlow(t, hostFlow) })
	guestFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), guestLogin, guestKey)
	t.Cleanup(func() { closeSessionFlow(t, guestFlow) })
	flushServerFrames(t, hostFlow)
	flushServerFrames(t, guestFlow)

	openOut, err := hostFlow.HandleClientFrame(decodeSingleFrame(t, shopproto.EncodeClientMyShop(shopproto.ClientMyShopPacket{
		Sign: "Private Shop",
		Items: []shopproto.ClientMyShopItem{{
			Vnum:       27001,
			Count:      3,
			Position:   itemproto.InventoryPosition(5),
			Price:      myShopIdentityPrice,
			DisplayPos: myShopIdentityDisplayPos,
		}},
	})))
	if err != nil {
		t.Fatalf("MYSHOP open: %v", err)
	}
	assertMyShopOpenSuccessSignOnly(t, openOut, host.VID, "reused identity host")
	flushServerFrames(t, guestFlow)

	browseOut, err := guestFlow.HandleClientFrame(decodeSingleFrame(t, combatproto.EncodeClientOnClick(combatproto.ClientOnClickPacket{VID: host.VID})))
	if err != nil || len(browseOut) != 1 {
		t.Fatalf("guest browse: frames=%d err=%v", len(browseOut), err)
	}
	if _, err := shopproto.DecodeServerStart(decodeSingleFrame(t, browseOut[0])); err != nil {
		t.Fatalf("decode guest SHOP START: %v", err)
	}
	flushServerFrames(t, hostFlow)
	return &myShopIdentityRun{t: t, runtime: runtime, accounts: accounts, host: host, guest: guest, hostLogin: hostLogin, guestLogin: guestLogin, hostFlow: hostFlow, guestFlow: guestFlow}
}

func (r *myShopIdentityRun) buy() [][]byte {
	r.t.Helper()
	out, err := r.guestFlow.HandleClientFrame(decodeSingleFrame(r.t, shopproto.EncodeClientBuy(shopproto.ClientBuyPacket{RawLeadingByte: 1, CatalogSlot: myShopIdentityDisplayPos})))
	if err != nil {
		r.t.Fatalf("guest SHOP BUY: %v", err)
	}
	return out
}

func (r *myShopIdentityRun) assertNothingQueued(context string) {
	r.t.Helper()
	if queued := flushServerFrames(r.t, r.hostFlow); len(queued) != 0 {
		r.t.Fatalf("%s queued %d host frames", context, len(queued))
	}
	if queued := flushServerFrames(r.t, r.guestFlow); len(queued) != 0 {
		r.t.Fatalf("%s queued %d guest frames", context, len(queued))
	}
}

// assertLive checks the live gold, carried cells and worn items of one
// character against the expected snapshot.
func (r *myShopIdentityRun) assertLive(want loginticket.Character, context string) {
	r.t.Helper()
	currency, ok := r.runtime.CurrencySnapshot(want.Name)
	if !ok || currency.Gold != want.Gold {
		r.t.Fatalf("%s live gold: got %+v ok=%v want %d", context, currency, ok, want.Gold)
	}
	carried, ok := r.runtime.InventorySnapshot(want.Name)
	if !ok {
		r.t.Fatalf("%s: no live inventory snapshot", context)
	}
	gotCells := map[uint16]string{}
	for _, item := range carried.Inventory {
		gotCells[item.Slot] = fmt.Sprintf("id=%d vnum=%d count=%d", item.ID, item.Vnum, item.Count)
	}
	wantCells := map[uint16]string{}
	for _, item := range want.Inventory {
		wantCells[uint16(item.Slot)] = fmt.Sprintf("id=%d vnum=%d count=%d", item.ID, item.Vnum, item.Count)
	}
	if !reflect.DeepEqual(gotCells, wantCells) {
		r.t.Fatalf("%s live carried cells: got %v want %v", context, gotCells, wantCells)
	}
	worn, ok := r.runtime.EquipmentSnapshot(want.Name)
	if !ok {
		r.t.Fatalf("%s: no live equipment snapshot", context)
	}
	gotWorn := map[string]string{}
	for _, item := range worn.Equipment {
		gotWorn[item.EquipSlot] = fmt.Sprintf("id=%d vnum=%d", item.ID, item.Vnum)
	}
	wantWorn := map[string]string{}
	for _, item := range want.Equipment {
		wantWorn[item.EquipSlot.String()] = fmt.Sprintf("id=%d vnum=%d", item.ID, item.Vnum)
	}
	if !reflect.DeepEqual(gotWorn, wantWorn) {
		r.t.Fatalf("%s live worn items: got %v want %v", context, gotWorn, wantWorn)
	}
}

// assertState checks the saved account and the live state of both characters.
func (r *myShopIdentityRun) assertState(wantHost loginticket.Character, wantGuest loginticket.Character, context string) {
	r.t.Helper()
	assertExchangeAccountUnchanged(r.t, r.accounts, r.hostLogin, wantHost, context+" host")
	assertExchangeAccountUnchanged(r.t, r.accounts, r.guestLogin, wantGuest, context+" guest")
	r.assertLive(wantHost, context+" host")
	r.assertLive(wantGuest, context+" guest")
}

// myShopIdentityFrame is one inventory frame the guest must receive.
type myShopIdentityFrame struct {
	update     bool
	cell       uint16
	vnum       uint32
	count      uint8
	sockets    *[itemproto.ItemSocketCount]int32
	attributes *[itemproto.ItemAttributeCount]itemproto.Attribute
}

// assertBought checks the accepted buy: the guest burst (inventory frames,
// gold debit, UPDATE_ITEM vnum 0), the queued host frames (ITEM_DEL and gold
// credit) and the saved plus live state of both characters, with no identity
// repeated in either reloaded account.
func (r *myShopIdentityRun) assertBought(out [][]byte, guestFrames []myShopIdentityFrame, wantHost loginticket.Character, wantGuest loginticket.Character) {
	r.t.Helper()
	if len(out) != len(guestFrames)+2 {
		r.t.Fatalf("expected %d guest frames, got %d", len(guestFrames)+2, len(out))
	}
	for index, want := range guestFrames {
		raw := decodeSingleFrame(r.t, out[index])
		if want.update {
			update, err := itemproto.DecodeUpdate(raw)
			if err != nil || update.Position != itemproto.InventoryPosition(want.cell) || update.Count != want.count {
				r.t.Fatalf("guest frame %d ITEM_UPDATE: %+v err=%v want cell %d count %d", index, update, err, want.cell, want.count)
			}
			continue
		}
		set, err := itemproto.DecodeSet(raw)
		if err != nil || set.Position != itemproto.InventoryPosition(want.cell) || set.Vnum != want.vnum || set.Count != want.count {
			r.t.Fatalf("guest frame %d ITEM_SET: %+v err=%v want cell %d vnum %d count %d", index, set, err, want.cell, want.vnum, want.count)
		}
		if want.sockets != nil && set.Sockets != *want.sockets {
			r.t.Fatalf("guest ITEM_SET sockets: got %v want %v", set.Sockets, *want.sockets)
		}
		if want.attributes != nil && set.Attributes != *want.attributes {
			r.t.Fatalf("guest ITEM_SET attributes: got %v want %v", set.Attributes, *want.attributes)
		}
	}
	point, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(r.t, out[len(guestFrames)]))
	if err != nil || point.VID != r.guest.VID || point.Type != bootstrapGoldPointType || point.Amount != -int32(myShopIdentityPrice) || uint64(point.Value) != myShopIdentityGuestGold-uint64(myShopIdentityPrice) {
		r.t.Fatalf("guest gold debit: %+v err=%v", point, err)
	}
	update, err := shopproto.DecodeServerUpdateItem(decodeSingleFrame(r.t, out[len(guestFrames)+1]))
	if err != nil || update.Position != myShopIdentityDisplayPos || update.Item.Vnum != 0 {
		r.t.Fatalf("guest UPDATE_ITEM for the sold display cell: %+v err=%v", update, err)
	}
	if queued := flushServerFrames(r.t, r.guestFlow); len(queued) != 0 {
		r.t.Fatalf("guest queued %d extra frames", len(queued))
	}

	hostQueued := flushServerFrames(r.t, r.hostFlow)
	if len(hostQueued) != 2 {
		r.t.Fatalf("expected host ITEM_DEL plus gold credit, got %d frames", len(hostQueued))
	}
	del, err := itemproto.DecodeDel(decodeSingleFrame(r.t, hostQueued[0]))
	if err != nil || del.Position != itemproto.InventoryPosition(5) {
		r.t.Fatalf("host ITEM_DEL: %+v err=%v", del, err)
	}
	credit, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(r.t, hostQueued[1]))
	if err != nil || credit.VID != r.host.VID || credit.Type != bootstrapGoldPointType || credit.Amount != int32(myShopIdentityPrice) || uint64(credit.Value) != myShopIdentityHostGold+uint64(myShopIdentityPrice) {
		r.t.Fatalf("host gold credit: %+v err=%v", credit, err)
	}

	r.assertState(wantHost, wantGuest, "accepted private-shop buy")
	assertRewardIdentityUniqueItemIDs(r.t, loadRewardIdentityCharacter(r.t, r.accounts, r.hostLogin))
	assertRewardIdentityUniqueItemIDs(r.t, loadRewardIdentityCharacter(r.t, r.accounts, r.guestLogin))
}

// myShopIdentityAfterBuy derives what the host and the guest must look like
// once the buy is complete.
func myShopIdentityAfterBuy(host loginticket.Character, guest loginticket.Character, guestInventory []inventory.ItemInstance) (loginticket.Character, loginticket.Character) {
	wantHost := host
	wantHost.Gold = myShopIdentityHostGold + uint64(myShopIdentityPrice)
	wantHost.Inventory = []inventory.ItemInstance{host.Inventory[0]}
	wantGuest := guest
	wantGuest.Gold = myShopIdentityGuestGold - uint64(myShopIdentityPrice)
	wantGuest.Inventory = guestInventory
	return wantHost, wantGuest
}

func TestGameRuntimeMyShopGuestBuyReusedIdentityVariants(t *testing.T) {
	worn := inventory.ItemInstance{ID: 3, Vnum: 11581, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotBody}
	hostSockets := inventory.SocketValues{7, 0, 9}
	hostAttributes := inventory.AttributeValues{{Type: 1, Value: 25}, {Type: 7, Value: -3}}
	wireSockets := [itemproto.ItemSocketCount]int32{7, 0, 9}
	wireAttributes := [itemproto.ItemAttributeCount]itemproto.Attribute{{Type: 1, Value: 25}, {Type: 7, Value: -3}}
	for index, tc := range []struct {
		name         string
		hostStack    inventory.ItemInstance
		guestCarried []inventory.ItemInstance
		guestWorn    []inventory.ItemInstance
		wantGuest    []inventory.ItemInstance
		wantFrames   []myShopIdentityFrame
	}{
		{
			name:         "without collision the stack keeps its identity",
			hostStack:    inventory.ItemInstance{ID: 1808, Vnum: 27001, Count: 3, Slot: 5},
			guestCarried: []inventory.ItemInstance{{ID: 1809, Vnum: 27002, Count: 1, Slot: 6}},
			wantGuest:    []inventory.ItemInstance{{ID: 1808, Vnum: 27001, Count: 3, Slot: 0}, {ID: 1809, Vnum: 27002, Count: 1, Slot: 6}},
			wantFrames:   []myShopIdentityFrame{{cell: 0, vnum: 27001, count: 3}},
		},
		{
			name:         "two characters holding their first item",
			hostStack:    inventory.ItemInstance{ID: 1, Vnum: 27001, Count: 3, Slot: 5},
			guestCarried: []inventory.ItemInstance{{ID: 1, Vnum: 27002, Count: 1, Slot: 6}},
			wantGuest:    []inventory.ItemInstance{{ID: 2, Vnum: 27001, Count: 3, Slot: 0}, {ID: 1, Vnum: 27002, Count: 1, Slot: 6}},
			wantFrames:   []myShopIdentityFrame{{cell: 0, vnum: 27001, count: 3}},
		},
		{
			name:         "fresh identity sits above the guest identities only",
			hostStack:    inventory.ItemInstance{ID: 5, Vnum: 27001, Count: 3, Slot: 5},
			guestCarried: []inventory.ItemInstance{{ID: 5, Vnum: 27002, Count: 1, Slot: 6}, {ID: 20, Vnum: 27002, Count: 2, Slot: 9}},
			wantGuest:    []inventory.ItemInstance{{ID: 21, Vnum: 27001, Count: 3, Slot: 0}, {ID: 5, Vnum: 27002, Count: 1, Slot: 6}, {ID: 20, Vnum: 27002, Count: 2, Slot: 9}},
			wantFrames:   []myShopIdentityFrame{{cell: 0, vnum: 27001, count: 3}},
		},
		{
			name:         "collision with a worn guest item",
			hostStack:    inventory.ItemInstance{ID: 3, Vnum: 27001, Count: 3, Slot: 5},
			guestCarried: []inventory.ItemInstance{{ID: 8, Vnum: 27002, Count: 1, Slot: 6}},
			guestWorn:    []inventory.ItemInstance{worn},
			wantGuest:    []inventory.ItemInstance{{ID: 9, Vnum: 27001, Count: 3, Slot: 0}, {ID: 8, Vnum: 27002, Count: 1, Slot: 6}},
			wantFrames:   []myShopIdentityFrame{{cell: 0, vnum: 27001, count: 3}},
		},
		{
			name:         "merge into a compatible stack with the same identity keeps the guest identity",
			hostStack:    inventory.ItemInstance{ID: 1, Vnum: 27001, Count: 3, Slot: 5},
			guestCarried: []inventory.ItemInstance{{ID: 1, Vnum: 27001, Count: 2, Slot: 6}},
			wantGuest:    []inventory.ItemInstance{{ID: 1, Vnum: 27001, Count: 5, Slot: 6}},
			wantFrames:   []myShopIdentityFrame{{update: true, cell: 6, count: 5}},
		},
		{
			name:         "merge without collision keeps the guest identity",
			hostStack:    inventory.ItemInstance{ID: 1808, Vnum: 27001, Count: 3, Slot: 5},
			guestCarried: []inventory.ItemInstance{{ID: 1809, Vnum: 27001, Count: 2, Slot: 6}},
			wantGuest:    []inventory.ItemInstance{{ID: 1809, Vnum: 27001, Count: 5, Slot: 6}},
			wantFrames:   []myShopIdentityFrame{{update: true, cell: 6, count: 5}},
		},
		{
			name:         "a partial merge places the remainder under a fresh identity",
			hostStack:    inventory.ItemInstance{ID: 1, Vnum: 27001, Count: 3, Slot: 5},
			guestCarried: []inventory.ItemInstance{{ID: 1, Vnum: 27001, Count: 199, Slot: 6}},
			wantGuest:    []inventory.ItemInstance{{ID: 2, Vnum: 27001, Count: 2, Slot: 0}, {ID: 1, Vnum: 27001, Count: 200, Slot: 6}},
			wantFrames:   []myShopIdentityFrame{{cell: 0, vnum: 27001, count: 2}, {update: true, cell: 6, count: 200}},
		},
		{
			name:         "a colliding stack keeps its sockets and attributes",
			hostStack:    inventory.ItemInstance{ID: 1, Vnum: 27001, Count: 3, Slot: 5, Sockets: &hostSockets, Attributes: &hostAttributes},
			guestCarried: []inventory.ItemInstance{{ID: 1, Vnum: 27002, Count: 1, Slot: 6}},
			wantGuest:    []inventory.ItemInstance{{ID: 2, Vnum: 27001, Count: 3, Slot: 0, Sockets: &hostSockets, Attributes: &hostAttributes}, {ID: 1, Vnum: 27002, Count: 1, Slot: 6}},
			wantFrames:   []myShopIdentityFrame{{cell: 0, vnum: 27001, count: 3, sockets: &wireSockets, attributes: &wireAttributes}},
		},
	} {
		tc := tc
		seed := uint32(index + 1)
		t.Run(tc.name, func(t *testing.T) {
			host, guest := myShopIdentityCharacters(seed, tc.hostStack)
			guest.Inventory = tc.guestCarried
			guest.Equipment = tc.guestWorn
			run := newMyShopIdentityRun(t, seed, host, guest)

			out := run.buy()

			wantHost, wantGuest := myShopIdentityAfterBuy(host, guest, tc.wantGuest)
			run.assertBought(out, tc.wantFrames, wantHost, wantGuest)
		})
	}
}

func TestGameRuntimeMyShopGuestBuyReusedIdentityFailsClosed(t *testing.T) {
	for index, tc := range []struct {
		name      string
		failLogin string // "host" or "guest"
	}{
		{name: "guest account save fails", failLogin: "guest"},
		{name: "host account save fails", failLogin: "host"},
	} {
		tc := tc
		seed := uint32(20 + index)
		t.Run(tc.name, func(t *testing.T) {
			host, guest := myShopIdentityCharacters(seed, inventory.ItemInstance{ID: 1, Vnum: 27001, Count: 3, Slot: 5})
			guest.Inventory = []inventory.ItemInstance{{ID: 1, Vnum: 27002, Count: 1, Slot: 6}}
			run := newMyShopIdentityRun(t, seed, host, guest)
			switch tc.failLogin {
			case "host":
				run.accounts.failLogin = run.hostLogin
			case "guest":
				run.accounts.failLogin = run.guestLogin
			}

			out := run.buy()
			if len(out) != 0 {
				t.Fatalf("failed private-shop buy emitted %d frames", len(out))
			}
			run.assertNothingQueued("failed private-shop buy")
			run.assertState(host, guest, "failed private-shop buy")

			// Once the store works again the same buy completes: the failed
			// attempt left the stack listed and no half-applied state behind.
			run.accounts.failLogin = ""
			retry := run.buy()
			wantHost, wantGuest := myShopIdentityAfterBuy(host, guest, []inventory.ItemInstance{{ID: 2, Vnum: 27001, Count: 3, Slot: 0}, {ID: 1, Vnum: 27002, Count: 1, Slot: 6}})
			run.assertBought(retry, []myShopIdentityFrame{{cell: 0, vnum: 27001, count: 3}}, wantHost, wantGuest)
		})
	}
}

func TestGameRuntimeMyShopGuestBuyReusedIdentityKeepsAnswers(t *testing.T) {
	collidingGuest := func(seed uint32) (loginticket.Character, loginticket.Character) {
		host, guest := myShopIdentityCharacters(seed, inventory.ItemInstance{ID: 1, Vnum: 27001, Count: 3, Slot: 5})
		guest.Inventory = []inventory.ItemInstance{{ID: 1, Vnum: 27002, Count: 1, Slot: 6}}
		return host, guest
	}

	t.Run("not enough gold", func(t *testing.T) {
		host, guest := collidingGuest(40)
		guest.Gold = uint64(myShopIdentityPrice) - 1
		run := newMyShopIdentityRun(t, 40, host, guest)

		out := run.buy()
		if len(out) != 1 {
			t.Fatalf("expected one NOT_ENOUGH_MONEY frame, got %d", len(out))
		}
		if err := shopproto.DecodeServerNotEnoughMoney(decodeSingleFrame(t, out[0])); err != nil {
			t.Fatalf("decode NOT_ENOUGH_MONEY: %v", err)
		}
		run.assertNothingQueued("not enough gold")
		run.assertState(host, guest, "not enough gold")
	})

	t.Run("inventory full", func(t *testing.T) {
		host, guest := collidingGuest(41)
		guest.Inventory = fullBootstrapInventoryExcept(27002, 1, 0)
		run := newMyShopIdentityRun(t, 41, host, guest)

		out := run.buy()
		if len(out) != 1 {
			t.Fatalf("expected one INVENTORY_FULL frame, got %d", len(out))
		}
		if err := shopproto.DecodeServerInventoryFull(decodeSingleFrame(t, out[0])); err != nil {
			t.Fatalf("decode INVENTORY_FULL: %v", err)
		}
		run.assertNothingQueued("inventory full")
		run.assertState(host, guest, "inventory full")
	})

	t.Run("sold stall", func(t *testing.T) {
		host, guest := collidingGuest(42)
		run := newMyShopIdentityRun(t, 42, host, guest)

		first := run.buy()
		wantHost, wantGuest := myShopIdentityAfterBuy(host, guest, []inventory.ItemInstance{{ID: 2, Vnum: 27001, Count: 3, Slot: 0}, {ID: 1, Vnum: 27002, Count: 1, Slot: 6}})
		run.assertBought(first, []myShopIdentityFrame{{cell: 0, vnum: 27001, count: 3}}, wantHost, wantGuest)

		second := run.buy()
		if len(second) != 1 {
			t.Fatalf("expected one answer for the sold display cell, got %d", len(second))
		}
		soldFrame := decodeSingleFrame(t, second[0])
		if shopproto.DecodeServerSoldOut(soldFrame) != nil && shopproto.DecodeServerSoldout(soldFrame) != nil && shopproto.DecodeServerInvalidPos(soldFrame) != nil {
			t.Fatalf("expected the sold-out or invalid-position answer for the sold display cell, got %x", second[0])
		}
		run.assertNothingQueued("second buy of the sold stall")
		run.assertState(wantHost, wantGuest, "second buy of the sold stall")
	})
}

func TestMyShopGuestBuyIdentityAllocatorBounds(t *testing.T) {
	guestWith := func(carried []inventory.ItemInstance, worn []inventory.ItemInstance) loginticket.Character {
		guest := peerVisibilityCharacter("AllocGuest", 0x01030f11, 0x02040f11, 1120, 2120, 0, 101, 201)
		guest.Inventory = carried
		guest.Equipment = worn
		return guest
	}

	t.Run("no collision keeps the identity", func(t *testing.T) {
		item := inventory.ItemInstance{ID: 7, Vnum: 27001, Count: 1, Slot: 5}
		got := myShopGuestBuyItemForGuest(guestWith([]inventory.ItemInstance{{ID: 8, Vnum: 27002, Count: 1, Slot: 6}}, nil), item)
		if got.ID != 7 {
			t.Fatalf("expected the identity to stay 7, got %d", got.ID)
		}
	})

	t.Run("a collision with a worn item takes the next identity above the guest", func(t *testing.T) {
		item := inventory.ItemInstance{ID: 3, Vnum: 27001, Count: 1, Slot: 5}
		worn := inventory.ItemInstance{ID: 3, Vnum: 11581, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotBody}
		got := myShopGuestBuyItemForGuest(guestWith([]inventory.ItemInstance{{ID: 8, Vnum: 27002, Count: 1, Slot: 6}}, []inventory.ItemInstance{worn}), item)
		if got.ID != 9 {
			t.Fatalf("expected identity 9 above the guest identities, got %d", got.ID)
		}
	})

	t.Run("largest identity falls back to the lowest free one", func(t *testing.T) {
		item := inventory.ItemInstance{ID: ^uint64(0), Vnum: 27001, Count: 1, Slot: 5}
		guest := guestWith([]inventory.ItemInstance{{ID: ^uint64(0), Vnum: 27002, Count: 1, Slot: 6}, {ID: 1, Vnum: 27002, Count: 1, Slot: 7}}, nil)
		got := myShopGuestBuyItemForGuest(guest, item)
		if got.ID != 2 {
			t.Fatalf("expected the lowest identity free for the guest (2), got %d", got.ID)
		}
	})

	t.Run("exhausted identities leave the item to be refused by the account save", func(t *testing.T) {
		item := inventory.ItemInstance{ID: 3, Vnum: 27001, Count: 1, Slot: 5}
		guest := guestWith([]inventory.ItemInstance{{ID: 3, Vnum: 27002, Count: 1, Slot: 6}, {ID: 2, Vnum: 27002, Count: 1, Slot: 7}, {ID: 1, Vnum: 27002, Count: 1, Slot: 8}}, nil)
		got := myShopGuestBuyItemWithIdentityLimit(guest, item, 3)
		if got.ID != 3 {
			t.Fatalf("expected the colliding identity to be left unchanged, got %d", got.ID)
		}

		// The unchanged identity is what the guest account save refuses, so the
		// buy cannot store two items under one identity.
		accounts := accountstore.NewFileStore(t.TempDir())
		placed := guest
		placed.Inventory = append(append([]inventory.ItemInstance(nil), guest.Inventory...), inventory.ItemInstance{ID: got.ID, Vnum: got.Vnum, Count: got.Count, Slot: 0})
		if err := accounts.Save(accountstore.Account{Login: "myshop-alloc-exhausted", Empire: guest.Empire, Characters: []loginticket.Character{placed}}); err == nil {
			t.Fatal("account save accepted a repeated identity")
		}
	})
}
