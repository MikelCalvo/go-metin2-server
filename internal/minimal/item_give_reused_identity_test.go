package minimal

import (
	"errors"
	"fmt"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	itemcatalog "github.com/MikelCalvo/go-metin2-server/internal/itemstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	"github.com/MikelCalvo/go-metin2-server/internal/player"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	quickslotproto "github.com/MikelCalvo/go-metin2-server/internal/proto/quickslot"
	"github.com/MikelCalvo/go-metin2-server/internal/service"
)

const giveIdentityRejectText = "You cannot give this item."

// giveIdentityAccountStore wraps a real account store so a test can make the
// saves of one login fail after both sessions have been set up.
type giveIdentityAccountStore struct {
	accountstore.Store
	failLogin string
}

func (s *giveIdentityAccountStore) Save(account accountstore.Account) error {
	if s.failLogin != "" && account.Login == s.failLogin {
		return errors.New("account save failed")
	}
	return s.Store.Save(account)
}

type giveIdentityRun struct {
	t          *testing.T
	runtime    *gameRuntime
	accounts   *giveIdentityAccountStore
	owner      loginticket.Character
	peer       loginticket.Character
	ownerLogin string
	peerLogin  string
	ownerFlow  service.SessionFlow
	peerFlow   service.SessionFlow
}

func giveIdentityTemplates() []itemcatalog.Template {
	return []itemcatalog.Template{
		{Vnum: 27001, Name: "Red", Stackable: true, MaxCount: 200},
		{Vnum: 27002, Name: "Blue", Stackable: true, MaxCount: 200},
		{Vnum: 11581, Name: "Armor", MaxCount: 1, EquipSlot: inventory.EquipmentSlotBody.String()},
	}
}

func giveIdentityCharacters(seed uint32) (loginticket.Character, loginticket.Character) {
	owner := peerVisibilityCharacter("GiveIdOwner", 0x01030e00+seed*2, 0x02040e00+seed*2, 1100, 2100, 0, 101, 201)
	peer := peerVisibilityCharacter("GiveIdPeer", 0x01030e01+seed*2, 0x02040e01+seed*2, 1120, 2120, 0, 101, 201)
	return owner, peer
}

func newGiveIdentityRun(t *testing.T, seed uint32, owner loginticket.Character, peer loginticket.Character, templates []itemcatalog.Template) *giveIdentityRun {
	t.Helper()
	ownerLogin := fmt.Sprintf("give-identity-owner-%d", seed)
	peerLogin := fmt.Sprintf("give-identity-peer-%d", seed)
	ownerKey := 0x7c000000 + seed*2
	peerKey := ownerKey + 1
	tickets := loginticket.NewFileStore(t.TempDir())
	issuePeerTicket(t, tickets, ownerLogin, ownerKey, owner)
	issuePeerTicket(t, tickets, peerLogin, peerKey, peer)
	accounts := &giveIdentityAccountStore{Store: accountstore.NewFileStore(t.TempDir())}
	for _, account := range []accountstore.Account{
		{Login: ownerLogin, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})},
		{Login: peerLogin, Empire: peer.Empire, Characters: cloneCharacters([]loginticket.Character{peer})},
	} {
		if err := accounts.Save(account); err != nil {
			t.Fatalf("seed account %s: %v", account.Login, err)
		}
	}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, tickets, accounts, nil, nil, newItemTemplateStore(t, templates), nil)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), ownerLogin, ownerKey)
	t.Cleanup(func() { closeSessionFlow(t, ownerFlow) })
	peerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), peerLogin, peerKey)
	t.Cleanup(func() { closeSessionFlow(t, peerFlow) })
	flushServerFrames(t, ownerFlow)
	flushServerFrames(t, peerFlow)
	return &giveIdentityRun{t: t, runtime: runtime, accounts: accounts, owner: owner, peer: peer, ownerLogin: ownerLogin, peerLogin: peerLogin, ownerFlow: ownerFlow, peerFlow: peerFlow}
}

func (r *giveIdentityRun) give(targetVID uint32, cell uint16, count uint8) [][]byte {
	r.t.Helper()
	out, err := r.ownerFlow.HandleClientFrame(decodeSingleFrame(r.t, itemproto.EncodeClientGive(itemproto.ClientGivePacket{TargetVID: targetVID, Position: itemproto.InventoryPosition(cell), Count: count})))
	if err != nil {
		r.t.Fatalf("ITEM_GIVE: %v", err)
	}
	return out
}

func (r *giveIdentityRun) assertNothingQueued(context string) {
	r.t.Helper()
	if queued := flushServerFrames(r.t, r.ownerFlow); len(queued) != 0 {
		r.t.Fatalf("%s queued %d owner frames", context, len(queued))
	}
	if queued := flushServerFrames(r.t, r.peerFlow); len(queued) != 0 {
		r.t.Fatalf("%s queued %d peer frames", context, len(queued))
	}
}

// assertUnchanged checks that neither the saved accounts nor the live state of
// either character moved away from the given snapshots.
func (r *giveIdentityRun) assertUnchanged(owner loginticket.Character, peer loginticket.Character, context string) {
	r.t.Helper()
	assertExchangeAccountUnchanged(r.t, r.accounts, r.ownerLogin, owner, context+" owner")
	assertExchangeAccountUnchanged(r.t, r.accounts, r.peerLogin, peer, context+" peer")
	assertExchangeLiveStateUnchanged(r.t, r.runtime, owner, context+" live owner")
	assertExchangeLiveStateUnchanged(r.t, r.runtime, peer, context+" live peer")
}

// assertWholeStackGiven checks the accepted whole-stack shape: the giver frames
// (ITEM_DEL plus the optional QUICKSLOT_DEL), the queued recipient frames
// (ITEM_SET or the merge ITEM_UPDATE, then ITEM_GET) and the saved plus live
// state of both characters.
func (r *giveIdentityRun) assertWholeStackGiven(out [][]byte, cell uint16, vnum uint32, count uint8, quickslot bool, merged bool, mergedCell uint16, mergedCount uint8, wantOwner loginticket.Character, wantPeer loginticket.Character) {
	r.t.Helper()
	wantOut := 1
	if quickslot {
		wantOut = 2
	}
	if len(out) != wantOut {
		r.t.Fatalf("expected %d giver frames, got %d", wantOut, len(out))
	}
	del, err := itemproto.DecodeDel(decodeSingleFrame(r.t, out[0]))
	if err != nil || del.Position != itemproto.InventoryPosition(cell) {
		r.t.Fatalf("giver ITEM_DEL: %+v err=%v", del, err)
	}
	if quickslot {
		quickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(r.t, out[1]))
		if err != nil || quickslotDel.Position != 2 {
			r.t.Fatalf("giver QUICKSLOT_DEL: %+v err=%v", quickslotDel, err)
		}
	}
	if queued := flushServerFrames(r.t, r.ownerFlow); len(queued) != 0 {
		r.t.Fatalf("giver queued %d extra frames", len(queued))
	}
	queued := flushServerFrames(r.t, r.peerFlow)
	if len(queued) != 2 {
		r.t.Fatalf("expected recipient inventory frame plus ITEM_GET, got %d frames", len(queued))
	}
	if merged {
		update, err := itemproto.DecodeUpdate(decodeSingleFrame(r.t, queued[0]))
		if err != nil || update.Position != itemproto.InventoryPosition(mergedCell) || update.Count != mergedCount {
			r.t.Fatalf("recipient merge ITEM_UPDATE: %+v err=%v", update, err)
		}
	} else {
		set, err := itemproto.DecodeSet(decodeSingleFrame(r.t, queued[0]))
		if err != nil || set.Position != itemproto.InventoryPosition(cell) || set.Vnum != vnum || set.Count != count {
			r.t.Fatalf("recipient ITEM_SET: %+v err=%v", set, err)
		}
	}
	got, err := itemproto.DecodeGet(decodeSingleFrame(r.t, queued[1]))
	if err != nil || got.Vnum != vnum || got.Count != count || got.Arg != itemproto.GetArgNormal || got.FromName != "" {
		r.t.Fatalf("recipient ITEM_GET: %+v err=%v", got, err)
	}
	r.assertUnchanged(wantOwner, wantPeer, "accepted whole-stack ITEM_GIVE")
	assertRewardIdentityUniqueItemIDs(r.t, loadRewardIdentityCharacter(r.t, r.accounts, r.ownerLogin))
	assertRewardIdentityUniqueItemIDs(r.t, loadRewardIdentityCharacter(r.t, r.accounts, r.peerLogin))
}

func TestGameRuntimeItemGiveWholeStackReusedIdentityVariants(t *testing.T) {
	worn := inventory.ItemInstance{ID: 3, Vnum: 11581, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotBody}
	for index, tc := range []struct {
		name        string
		giver       []inventory.ItemInstance
		quickslot   bool
		peerCarried []inventory.ItemInstance
		peerWorn    []inventory.ItemInstance
		wantGiver   []inventory.ItemInstance
		wantPeer    []inventory.ItemInstance
		merged      bool
		mergedCell  uint16
		mergedCount uint8
	}{
		{
			name:        "without collision the whole stack keeps its identity",
			giver:       []inventory.ItemInstance{{ID: 1808, Vnum: 27001, Count: 3, Slot: 5}},
			quickslot:   true,
			peerCarried: []inventory.ItemInstance{{ID: 1809, Vnum: 27002, Count: 1, Slot: 6}},
			wantPeer:    []inventory.ItemInstance{{ID: 1808, Vnum: 27001, Count: 3, Slot: 5}, {ID: 1809, Vnum: 27002, Count: 1, Slot: 6}},
		},
		{
			name:        "two characters holding their first item",
			giver:       []inventory.ItemInstance{{ID: 1, Vnum: 27001, Count: 3, Slot: 5}},
			quickslot:   true,
			peerCarried: []inventory.ItemInstance{{ID: 1, Vnum: 27002, Count: 1, Slot: 6}},
			wantPeer:    []inventory.ItemInstance{{ID: 2, Vnum: 27001, Count: 3, Slot: 5}, {ID: 1, Vnum: 27002, Count: 1, Slot: 6}},
		},
		{
			name:        "fresh identity sits above giver and recipient",
			giver:       []inventory.ItemInstance{{ID: 5, Vnum: 27001, Count: 3, Slot: 5}, {ID: 20, Vnum: 27002, Count: 2, Slot: 9}},
			peerCarried: []inventory.ItemInstance{{ID: 5, Vnum: 27002, Count: 1, Slot: 6}, {ID: 9, Vnum: 27002, Count: 1, Slot: 7}},
			wantGiver:   []inventory.ItemInstance{{ID: 20, Vnum: 27002, Count: 2, Slot: 9}},
			wantPeer:    []inventory.ItemInstance{{ID: 21, Vnum: 27001, Count: 3, Slot: 5}, {ID: 5, Vnum: 27002, Count: 1, Slot: 6}, {ID: 9, Vnum: 27002, Count: 1, Slot: 7}},
		},
		{
			name:        "collision with a worn recipient item",
			giver:       []inventory.ItemInstance{{ID: 3, Vnum: 27001, Count: 3, Slot: 5}},
			peerCarried: []inventory.ItemInstance{{ID: 8, Vnum: 27002, Count: 1, Slot: 6}},
			peerWorn:    []inventory.ItemInstance{worn},
			wantPeer:    []inventory.ItemInstance{{ID: 9, Vnum: 27001, Count: 3, Slot: 5}, {ID: 8, Vnum: 27002, Count: 1, Slot: 6}},
		},
		{
			name:        "merge into a compatible stack with the same identity keeps the recipient identity",
			giver:       []inventory.ItemInstance{{ID: 1, Vnum: 27001, Count: 3, Slot: 5}},
			peerCarried: []inventory.ItemInstance{{ID: 1, Vnum: 27001, Count: 2, Slot: 6}},
			wantPeer:    []inventory.ItemInstance{{ID: 1, Vnum: 27001, Count: 5, Slot: 6}},
			merged:      true, mergedCell: 6, mergedCount: 5,
		},
		{
			name:        "merge without collision keeps the recipient identity",
			giver:       []inventory.ItemInstance{{ID: 1808, Vnum: 27001, Count: 3, Slot: 5}},
			peerCarried: []inventory.ItemInstance{{ID: 1809, Vnum: 27001, Count: 2, Slot: 6}},
			wantPeer:    []inventory.ItemInstance{{ID: 1809, Vnum: 27001, Count: 5, Slot: 6}},
			merged:      true, mergedCell: 6, mergedCount: 5,
		},
	} {
		tc := tc
		seed := uint32(index + 1)
		t.Run(tc.name, func(t *testing.T) {
			owner, peer := giveIdentityCharacters(seed)
			owner.Inventory = tc.giver
			if tc.quickslot {
				owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
			}
			peer.Inventory = tc.peerCarried
			peer.Equipment = tc.peerWorn
			run := newGiveIdentityRun(t, seed, owner, peer, giveIdentityTemplates())

			out := run.give(peer.VID, 5, 3)

			wantOwner := owner
			wantOwner.Inventory = tc.wantGiver
			wantOwner.Quickslots = nil
			wantPeer := peer
			wantPeer.Inventory = tc.wantPeer
			run.assertWholeStackGiven(out, 5, 27001, 3, tc.quickslot, tc.merged, tc.mergedCell, tc.mergedCount, wantOwner, wantPeer)
		})
	}
}

func TestGiveWholeStackIdentityAllocatorBounds(t *testing.T) {
	template := itemcatalog.Template{Vnum: 27001, Name: "Red", Stackable: true, MaxCount: 200}
	giverCharacter := func(items ...inventory.ItemInstance) *player.Runtime {
		giver := peerVisibilityCharacter("AllocGiver", 0x01030f01, 0x02040f01, 1100, 2100, 0, 101, 201)
		giver.Inventory = items
		return player.NewRuntime(giver, player.SessionLink{})
	}
	peerCharacter := func(items ...inventory.ItemInstance) loginticket.Character {
		peer := peerVisibilityCharacter("AllocPeer", 0x01030f02, 0x02040f02, 1120, 2120, 0, 101, 201)
		peer.Inventory = items
		return peer
	}

	t.Run("no collision keeps the identity", func(t *testing.T) {
		item := inventory.ItemInstance{ID: 7, Vnum: 27001, Count: 1, Slot: 5}
		giver := giverCharacter(item)
		got := giveWholeStackItemForReceiver(giver, peerCharacter(inventory.ItemInstance{ID: 8, Vnum: 27002, Count: 1, Slot: 6}), item)
		if got.ID != 7 {
			t.Fatalf("expected the identity to stay 7, got %d", got.ID)
		}
	})

	t.Run("largest identity falls back to the lowest free one", func(t *testing.T) {
		item := inventory.ItemInstance{ID: ^uint64(0), Vnum: 27001, Count: 1, Slot: 5}
		giver := giverCharacter(item)
		peer := peerCharacter(inventory.ItemInstance{ID: ^uint64(0), Vnum: 27002, Count: 1, Slot: 6}, inventory.ItemInstance{ID: 1, Vnum: 27002, Count: 1, Slot: 7})
		got := giveWholeStackItemForReceiver(giver, peer, item)
		if got.ID != 2 {
			t.Fatalf("expected the lowest identity free everywhere (2), got %d", got.ID)
		}
		recipient := player.NewRuntime(peer, player.SessionLink{})
		if _, ok := recipient.PickupGroundItem(got, got.Slot, template.MaxCount); !ok {
			t.Fatal("free identity rejected by the placement primitive")
		}
	})

	t.Run("exhausted identities leave the item to be rejected", func(t *testing.T) {
		item := inventory.ItemInstance{ID: 3, Vnum: 27001, Count: 1, Slot: 5}
		giver := giverCharacter(item)
		peer := peerCharacter(inventory.ItemInstance{ID: 3, Vnum: 27002, Count: 1, Slot: 6}, inventory.ItemInstance{ID: 2, Vnum: 27002, Count: 1, Slot: 7}, inventory.ItemInstance{ID: 1, Vnum: 27002, Count: 1, Slot: 8})
		got := giveWholeStackItemWithIdentityLimit(giver, peer, item, 3)
		if got.ID != 3 {
			t.Fatalf("expected the colliding identity to be left unchanged, got %d", got.ID)
		}
		recipient := player.NewRuntime(peer, player.SessionLink{})
		before := recipient.LiveCharacter()
		if _, ok := recipient.PickupGroundItem(got, got.Slot, template.MaxCount); ok {
			t.Fatal("duplicate identity accepted by the placement primitive")
		}
		if !sameExchangeInventory(recipient.LiveInventory(), before.Inventory) {
			t.Fatal("rejected duplicate mutated the recipient")
		}
	})
}

func TestGameRuntimeItemGiveWholeStackReusedIdentityFailsClosed(t *testing.T) {
	for index, tc := range []struct {
		name      string
		fullPeer  bool
		failLogin string // "owner" or "peer"
	}{
		{name: "recipient inventory full", fullPeer: true},
		{name: "giver account save fails", failLogin: "owner"},
		{name: "recipient account save fails", failLogin: "peer"},
	} {
		tc := tc
		seed := uint32(20 + index)
		t.Run(tc.name, func(t *testing.T) {
			owner, peer := giveIdentityCharacters(seed)
			owner.Inventory = []inventory.ItemInstance{{ID: 1, Vnum: 27001, Count: 3, Slot: 5}}
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
			peer.Inventory = []inventory.ItemInstance{{ID: 1, Vnum: 27002, Count: 1, Slot: 6}}
			if tc.fullPeer {
				peer.Inventory = fullBootstrapInventoryExcept(27002, 1, 1)
				peer.Inventory[0].ID = 1
			}
			run := newGiveIdentityRun(t, seed, owner, peer, giveIdentityTemplates())
			switch tc.failLogin {
			case "owner":
				run.accounts.failLogin = run.ownerLogin
			case "peer":
				run.accounts.failLogin = run.peerLogin
			}

			out := run.give(peer.VID, 5, 3)
			if len(out) != 0 {
				t.Fatalf("failed whole-stack ITEM_GIVE emitted %d frames", len(out))
			}
			run.assertNothingQueued("failed whole-stack ITEM_GIVE")
			run.assertUnchanged(owner, peer, "failed whole-stack ITEM_GIVE")
			if tc.failLogin == "" {
				return
			}

			// Once the store works again the same request completes: the failed
			// attempt left no half-applied state behind.
			run.accounts.failLogin = ""
			retry := run.give(peer.VID, 5, 3)
			wantOwner := owner
			wantOwner.Inventory = nil
			wantOwner.Quickslots = nil
			wantPeer := peer
			wantPeer.Inventory = []inventory.ItemInstance{{ID: 2, Vnum: 27001, Count: 3, Slot: 5}, {ID: 1, Vnum: 27002, Count: 1, Slot: 6}}
			run.assertWholeStackGiven(retry, 5, 27001, 3, true, false, 0, 0, wantOwner, wantPeer)
		})
	}
}

func TestGameRuntimeItemGiveWholeStackReusedIdentityKeepsGuards(t *testing.T) {
	collidingFixture := func(seed uint32) (loginticket.Character, loginticket.Character) {
		owner, peer := giveIdentityCharacters(seed)
		owner.Inventory = []inventory.ItemInstance{{ID: 1, Vnum: 27001, Count: 3, Slot: 5}}
		owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
		peer.Inventory = []inventory.ItemInstance{{ID: 1, Vnum: 27002, Count: 1, Slot: 6}}
		return owner, peer
	}

	t.Run("anti_give keeps its authored rejection", func(t *testing.T) {
		owner, peer := collidingFixture(40)
		templates := giveIdentityTemplates()
		templates[0].AntiGive = true
		templates[0].GiveRejectText = giveIdentityRejectText
		run := newGiveIdentityRun(t, 40, owner, peer, templates)

		out := run.give(peer.VID, 5, 3)
		if len(out) != 1 {
			t.Fatalf("expected one anti_give info-chat frame, got %d", len(out))
		}
		delivery, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
		if err != nil || delivery.Type != chatproto.ChatTypeInfo || delivery.VID != 0 || delivery.Message != giveIdentityRejectText {
			t.Fatalf("anti_give chat: %+v err=%v", delivery, err)
		}
		run.assertNothingQueued("anti_give ITEM_GIVE")
		run.assertUnchanged(owner, peer, "anti_give ITEM_GIVE")
	})

	for _, display := range []bool{true, false} {
		display := display
		name := "open exchange keeps the busy companion"
		seed := uint32(41)
		if display {
			name += " with the source displayed"
			seed = 42
		}
		t.Run(name, func(t *testing.T) {
			owner, peer := collidingFixture(seed)
			run := newGiveIdentityRun(t, seed, owner, peer, giveIdentityTemplates())

			start, err := run.ownerFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientExchange(itemproto.ClientExchangePacket{Subheader: itemproto.ExchangeSubheaderStart, Arg1: peer.VID})))
			if err != nil || len(start) != 1 {
				t.Fatalf("exchange start frames=%d err=%v", len(start), err)
			}
			assertExchangeStartFrame(t, start[0], peer.VID, "colliding give owner start")
			if queued := flushServerFrames(t, run.peerFlow); len(queued) != 1 {
				t.Fatalf("peer exchange start frames=%d", len(queued))
			}
			if display {
				add, err := run.ownerFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientExchange(itemproto.ClientExchangePacket{Subheader: itemproto.ExchangeSubheaderItemAdd, Arg2: 7, Position: itemproto.InventoryPosition(5)})))
				if err != nil || len(add) != 1 {
					t.Fatalf("exchange item add frames=%d err=%v", len(add), err)
				}
				if queued := flushServerFrames(t, run.peerFlow); len(queued) != 1 {
					t.Fatalf("peer exchange item add frames=%d", len(queued))
				}
			}

			out := run.give(peer.VID, 5, 3)
			if len(out) != 1 {
				t.Fatalf("expected one busy-window info-chat frame, got %d", len(out))
			}
			delivery, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
			if err != nil || delivery.Type != chatproto.ChatTypeInfo || delivery.VID != 0 || delivery.Message != exchangeRequesterMerchantBusyInfoMessage {
				t.Fatalf("busy-window chat: %+v err=%v", delivery, err)
			}
			run.assertNothingQueued("open-exchange ITEM_GIVE")
			run.assertUnchanged(owner, peer, "open-exchange ITEM_GIVE")

			cancel, err := run.ownerFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientExchange(itemproto.ClientExchangePacket{Subheader: itemproto.ExchangeSubheaderCancel})))
			if err != nil || len(cancel) != 1 {
				t.Fatalf("exchange shell not cancellable after the busy give: frames=%d err=%v", len(cancel), err)
			}
			assertExchangeEndFrame(t, cancel[0], "colliding give owner cancel")
			queued := flushServerFrames(t, run.peerFlow)
			if len(queued) != 1 {
				t.Fatalf("peer cancel frames=%d", len(queued))
			}
			assertExchangeEndFrame(t, queued[0], "colliding give peer cancel")
		})
	}

	t.Run("target that is not visible", func(t *testing.T) {
		owner, peer := collidingFixture(43)
		run := newGiveIdentityRun(t, 43, owner, peer, giveIdentityTemplates())

		if out := run.give(0x02049999, 5, 3); len(out) != 0 {
			t.Fatalf("unknown target emitted %d frames", len(out))
		}
		run.assertNothingQueued("unknown-target ITEM_GIVE")
		run.assertUnchanged(owner, peer, "unknown-target ITEM_GIVE")
	})

	t.Run("target on another map is not visible", func(t *testing.T) {
		owner, peer := collidingFixture(44)
		peer.MapIndex = bootstrapMapIndex + 1
		run := newGiveIdentityRun(t, 44, owner, peer, giveIdentityTemplates())

		if out := run.give(peer.VID, 5, 3); len(out) != 0 {
			t.Fatalf("target on another map emitted %d frames", len(out))
		}
		run.assertNothingQueued("other-map-target ITEM_GIVE")
		run.assertUnchanged(owner, peer, "other-map-target ITEM_GIVE")
	})
}
