package minimal

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	itemcatalog "github.com/MikelCalvo/go-metin2-server/internal/itemstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	"github.com/MikelCalvo/go-metin2-server/internal/player"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	"github.com/MikelCalvo/go-metin2-server/internal/safeboxstore"
	"github.com/MikelCalvo/go-metin2-server/internal/service"
)

const (
	reusedIdentityStorageSafebox = "safebox"
	reusedIdentityStorageMall    = "mall"
)

// reusedIdentityAccountStore wraps a real account store so a test can make the
// next account writes fail after the session has been set up.
type reusedIdentityAccountStore struct {
	accountstore.Store
	failSave bool
}

func (s *reusedIdentityAccountStore) Save(account accountstore.Account) error {
	if s.failSave {
		return errors.New("account save failed")
	}
	return s.Store.Save(account)
}

type reusedIdentitySafeboxStore struct{ safeboxstore.Store }

func (reusedIdentitySafeboxStore) Save(safeboxstore.Snapshot) error {
	return errors.New("safebox save failed")
}

type reusedIdentityMallStore struct{ safeboxstore.MallStore }

func (reusedIdentityMallStore) Save(safeboxstore.MallSnapshot) error {
	return errors.New("mall save failed")
}

type reusedIdentityRun struct {
	t        *testing.T
	storage  string
	runtime  *gameRuntime
	accounts *reusedIdentityAccountStore
	flow     service.SessionFlow
	login    string
	owner    loginticket.Character
	safebox  safeboxstore.Store
	mall     safeboxstore.MallStore
}

func newReusedIdentityRun(t *testing.T, storage string, seed uint32, carried []inventory.ItemInstance, worn []inventory.ItemInstance, cells map[uint8]inventory.ItemInstance) *reusedIdentityRun {
	t.Helper()
	owner := peerVisibilityCharacter("ReusedIdOwner", 0x01030c00+seed, 0x02040c00+seed, 1100, 2100, 0, 101, 201)
	owner.Inventory = append([]inventory.ItemInstance(nil), carried...)
	owner.Equipment = append([]inventory.ItemInstance(nil), worn...)
	login := fmt.Sprintf("reused-identity-%s-%d", storage, seed)
	loginKey := uint32(0x7b000000) + seed
	tickets := loginticket.NewFileStore(t.TempDir())
	issuePeerTicket(t, tickets, login, loginKey, owner)
	accounts := &reusedIdentityAccountStore{Store: accountstore.NewFileStore(t.TempDir())}
	if err := accounts.Save(accountstore.Account{Login: login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed account: %v", err)
	}
	templates := newItemTemplateStore(t, []itemcatalog.Template{
		{Vnum: 27001, Name: "Red", Stackable: true, MaxCount: 200},
		{Vnum: 27002, Name: "Blue", Stackable: true, MaxCount: 200},
		{Vnum: 11581, Name: "Armor", MaxCount: 1, EquipSlot: inventory.EquipmentSlotBody.String()},
	})
	cfg := config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", SafeboxStorePath: filepath.Join(t.TempDir(), "safebox.json")}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(cfg, tickets, accounts, nil, nil, templates, nil)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	run := &reusedIdentityRun{t: t, storage: storage, runtime: runtime, accounts: accounts, login: login, owner: owner, safebox: runtime.safeboxStore, mall: runtime.mallStore}
	if len(cells) > 0 {
		switch storage {
		case reusedIdentityStorageSafebox:
			snapshot, err := safeboxstore.ReplaceCharacterCells(safeboxstore.Snapshot{}, login, owner.ID, cells)
			if err != nil {
				t.Fatalf("seed safebox cells: %v", err)
			}
			if err := runtime.safeboxStore.Save(snapshot); err != nil {
				t.Fatalf("save safebox cells: %v", err)
			}
		case reusedIdentityStorageMall:
			runtime.SeedMallCellsForTest(login, owner.ID, cells)
		default:
			t.Fatalf("unknown storage %q", storage)
		}
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, loginKey)
	t.Cleanup(func() { closeSessionFlow(t, flow) })
	flushServerFrames(t, flow)
	run.flow = flow
	return run
}

func (r *reusedIdentityRun) chat(message string) [][]byte {
	r.t.Helper()
	out, err := r.flow.HandleClientFrame(decodeSingleFrame(r.t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: message})))
	if err != nil {
		r.t.Fatalf("chat %q: %v", message, err)
	}
	return out
}

func (r *reusedIdentityRun) open() [][]byte {
	r.t.Helper()
	if r.storage == reusedIdentityStorageMall {
		return r.chat("/open_mall")
	}
	return r.chat("/open_safebox")
}

func (r *reusedIdentityRun) checkout(cell uint8, destination uint16) [][]byte {
	r.t.Helper()
	var raw []byte
	if r.storage == reusedIdentityStorageMall {
		raw = itemproto.EncodeClientMallCheckout(itemproto.ClientMallCheckoutPacket{MallSlot: cell, Position: itemproto.InventoryPosition(destination)})
	} else {
		raw = itemproto.EncodeClientSafeboxCheckout(itemproto.ClientSafeboxCheckoutPacket{SafeSlot: cell, Position: itemproto.InventoryPosition(destination)})
	}
	out, err := r.flow.HandleClientFrame(decodeSingleFrame(r.t, raw))
	if err != nil {
		r.t.Fatalf("checkout: %v", err)
	}
	return out
}

func (r *reusedIdentityRun) cells() map[uint8]inventory.ItemInstance {
	r.t.Helper()
	if r.storage == reusedIdentityStorageMall {
		return r.runtime.mallCellsForCharacter(r.login, r.owner.ID)
	}
	snapshot, err := safeboxstore.LoadOrEmpty(r.safebox)
	if err != nil {
		r.t.Fatalf("load safebox: %v", err)
	}
	return safeboxstore.CharacterCells(snapshot, r.login, r.owner.ID)
}

func (r *reusedIdentityRun) character() loginticket.Character {
	r.t.Helper()
	return loadRewardIdentityCharacter(r.t, r.accounts, r.login)
}

func (r *reusedIdentityRun) live() []inventory.ItemInstance {
	r.t.Helper()
	snapshot, ok := r.runtime.InventorySnapshot(r.owner.Name)
	if !ok {
		r.t.Fatal("live inventory missing")
	}
	items := make([]inventory.ItemInstance, 0, len(snapshot.Inventory))
	for _, item := range snapshot.Inventory {
		items = append(items, inventory.ItemInstance{ID: item.ID, Vnum: item.Vnum, Count: item.Count, Slot: inventory.SlotIndex(item.Slot), Locked: item.Locked})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Slot < items[j].Slot })
	return items
}

func (r *reusedIdentityRun) failWrites(kind string) {
	switch kind {
	case "storage write":
		if r.storage == reusedIdentityStorageMall {
			r.runtime.mallStore = reusedIdentityMallStore{MallStore: r.mall}
		} else {
			r.runtime.safeboxStore = reusedIdentitySafeboxStore{Store: r.safebox}
		}
	case "account write":
		r.accounts.failSave = true
	default:
		r.t.Fatalf("unknown write failure %q", kind)
	}
}

func (r *reusedIdentityRun) restoreWrites() {
	r.runtime.safeboxStore = r.safebox
	r.runtime.mallStore = r.mall
	r.accounts.failSave = false
}

// assertCheckoutFrames checks the accepted shape: the storage cell removal then
// the inventory refresh for the destination.
func (r *reusedIdentityRun) assertCheckoutFrames(out [][]byte, cell uint8, destination uint16, vnum uint32, count uint8, merged bool) {
	r.t.Helper()
	if len(out) != 2 {
		detail := ""
		if len(out) == 1 {
			detail = " (single frame)"
		}
		r.t.Fatalf("expected storage delete and inventory refresh, got %d frames%s", len(out), detail)
	}
	var del itemproto.DelPacket
	var err error
	want := itemproto.Position{WindowType: itemproto.WindowSafebox, Cell: uint16(cell)}
	if r.storage == reusedIdentityStorageMall {
		want.WindowType = itemproto.WindowMall
		del, err = itemproto.DecodeMallDel(decodeSingleFrame(r.t, out[0]))
	} else {
		del, err = itemproto.DecodeSafeboxDel(decodeSingleFrame(r.t, out[0]))
	}
	if err != nil || del.Position != want {
		r.t.Fatalf("storage delete frame %+v err=%v want %+v", del.Position, err, want)
	}
	if merged {
		update, err := itemproto.DecodeUpdate(decodeSingleFrame(r.t, out[1]))
		if err != nil || update.Position != itemproto.InventoryPosition(destination) || update.Count != count {
			r.t.Fatalf("merge refresh %+v err=%v", update, err)
		}
		return
	}
	set, err := itemproto.DecodeSet(decodeSingleFrame(r.t, out[1]))
	if err != nil || set.Position != itemproto.InventoryPosition(destination) || set.Vnum != vnum || set.Count != count {
		r.t.Fatalf("placement frame %+v err=%v", set, err)
	}
}

func sameReusedIdentityCells(got map[uint8]inventory.ItemInstance, want map[uint8]inventory.ItemInstance) bool {
	if len(got) != len(want) {
		return false
	}
	for cell, item := range want {
		if other, ok := got[cell]; !ok || !reflect.DeepEqual(other, item) {
			return false
		}
	}
	return true
}

func sortReusedIdentityItems(items []inventory.ItemInstance) {
	sort.Slice(items, func(i, j int) bool { return items[i].Slot < items[j].Slot })
}

func TestGameRuntimeSafeboxCheckoutReusedIdentityVariants(t *testing.T) {
	sockets := inventory.SocketValues{11, 0, -3}
	attributes := inventory.AttributeValues{{Type: 4, Value: 55}}
	scenarios := []struct {
		name        string
		carried     []inventory.ItemInstance
		worn        []inventory.ItemInstance
		stored      inventory.ItemInstance
		others      map[uint8]inventory.ItemInstance
		destination inventory.SlotIndex
		wantID      uint64
		merged      bool
		rejected    bool
	}{
		{
			name:        "carried identity collision",
			carried:     []inventory.ItemInstance{{ID: 1, Vnum: 27002, Count: 1, Slot: 0}},
			stored:      inventory.ItemInstance{ID: 1, Vnum: 27001, Count: 2, Slot: 0},
			destination: 6,
			wantID:      2,
		},
		{
			name:        "worn identity collision",
			carried:     []inventory.ItemInstance{{ID: 3, Vnum: 27002, Count: 1, Slot: 0}},
			worn:        []inventory.ItemInstance{{ID: 7, Vnum: 11581, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotBody}},
			stored:      inventory.ItemInstance{ID: 7, Vnum: 27001, Count: 2, Slot: 0},
			destination: 6,
			wantID:      8,
		},
		{
			name:        "fresh identity stays above other open cells",
			carried:     []inventory.ItemInstance{{ID: 1, Vnum: 27002, Count: 1, Slot: 0}},
			stored:      inventory.ItemInstance{ID: 1, Vnum: 27001, Count: 2, Slot: 0},
			others:      map[uint8]inventory.ItemInstance{1: {ID: 40, Vnum: 27002, Count: 1, Slot: 1}},
			destination: 6,
			wantID:      41,
		},
		{
			name:        "collision keeps instance sockets and attributes",
			carried:     []inventory.ItemInstance{{ID: 1, Vnum: 27002, Count: 1, Slot: 0}},
			stored:      inventory.ItemInstance{ID: 1, Vnum: 27001, Count: 2, Slot: 0, Sockets: &sockets, Attributes: &attributes},
			destination: 6,
			wantID:      2,
		},
		{
			name:        "free identity is preserved",
			carried:     []inventory.ItemInstance{{ID: 2, Vnum: 27002, Count: 1, Slot: 0}},
			stored:      inventory.ItemInstance{ID: 9, Vnum: 27001, Count: 2, Slot: 0},
			destination: 6,
			wantID:      9,
		},
		{
			name:        "compatible merge stays count only",
			carried:     []inventory.ItemInstance{{ID: 1, Vnum: 27001, Count: 3, Slot: 6}},
			stored:      inventory.ItemInstance{ID: 1, Vnum: 27001, Count: 2, Slot: 0},
			destination: 6,
			wantID:      1,
			merged:      true,
		},
		{
			name:        "incompatible destination fails closed",
			carried:     []inventory.ItemInstance{{ID: 1, Vnum: 27002, Count: 1, Slot: 6}},
			stored:      inventory.ItemInstance{ID: 1, Vnum: 27001, Count: 2, Slot: 0},
			destination: 6,
			rejected:    true,
		},
		{
			name:        "locked destination fails closed",
			carried:     []inventory.ItemInstance{{ID: 1, Vnum: 27001, Count: 1, Slot: 6, Locked: true}},
			stored:      inventory.ItemInstance{ID: 1, Vnum: 27001, Count: 2, Slot: 0},
			destination: 6,
			rejected:    true,
		},
	}
	seed := uint32(0)
	for _, storage := range []string{reusedIdentityStorageSafebox, reusedIdentityStorageMall} {
		for _, scenario := range scenarios {
			storage, tc := storage, scenario
			seed++
			runSeed := seed
			t.Run(storage+" "+tc.name, func(t *testing.T) {
				cells := map[uint8]inventory.ItemInstance{0: tc.stored}
				wantCells := map[uint8]inventory.ItemInstance{}
				for cell, item := range tc.others {
					cells[cell] = item
					wantCells[cell] = item
				}
				run := newReusedIdentityRun(t, storage, runSeed, tc.carried, tc.worn, cells)
				run.open()
				beforeLive := run.live()
				beforeCells := run.cells()
				out := run.checkout(0, uint16(tc.destination))
				if tc.rejected {
					if len(out) != 0 {
						t.Fatalf("rejected checkout emitted %d frames", len(out))
					}
					assertExchangeAccountUnchanged(t, run.accounts, run.login, run.owner, "rejected checkout")
					if !sameExchangeInventory(run.live(), beforeLive) {
						t.Fatalf("rejected checkout mutated live inventory: %+v", run.live())
					}
					if !sameReusedIdentityCells(run.cells(), beforeCells) {
						t.Fatalf("rejected checkout changed cells: %+v", run.cells())
					}
					return
				}

				wantInventory := append([]inventory.ItemInstance(nil), tc.carried...)
				resultCount := tc.stored.Count
				if tc.merged {
					for i := range wantInventory {
						if wantInventory[i].Slot == tc.destination {
							wantInventory[i].Count += tc.stored.Count
							resultCount = wantInventory[i].Count
						}
					}
				} else {
					placed := tc.stored
					placed.ID = tc.wantID
					placed.Slot = tc.destination
					wantInventory = append(wantInventory, placed)
				}
				sortReusedIdentityItems(wantInventory)

				run.assertCheckoutFrames(out, 0, uint16(tc.destination), tc.stored.Vnum, uint8(resultCount), tc.merged)
				if queued := flushServerFrames(t, run.flow); len(queued) != 0 {
					t.Fatalf("checkout queued %d peer frames", len(queued))
				}
				after := run.character()
				assertRewardIdentityUniqueItemIDs(t, after)
				if !sameExchangeInventory(after.Inventory, wantInventory) {
					t.Fatalf("reloaded inventory %+v want %+v", after.Inventory, wantInventory)
				}
				if !sameExchangeInventory(after.Equipment, run.owner.Equipment) {
					t.Fatalf("worn items changed: %+v", after.Equipment)
				}
				if !tc.merged && len(after.Inventory) != len(tc.carried)+1 {
					t.Fatalf("expected two distinct stacks, got %+v", after.Inventory)
				}
				liveWant := make([]inventory.ItemInstance, 0, len(wantInventory))
				for _, item := range wantInventory {
					liveWant = append(liveWant, inventory.ItemInstance{ID: item.ID, Vnum: item.Vnum, Count: item.Count, Slot: item.Slot, Locked: item.Locked})
				}
				if !sameExchangeInventory(run.live(), liveWant) {
					t.Fatalf("live inventory %+v want %+v", run.live(), liveWant)
				}
				if !sameReusedIdentityCells(run.cells(), wantCells) {
					t.Fatalf("cells after checkout %+v want %+v", run.cells(), wantCells)
				}
				reopen := run.open()
				wantReopen := 1 + len(wantCells)
				if storage == reusedIdentityStorageSafebox {
					wantReopen = 2 + len(wantCells)
				}
				if len(reopen) != wantReopen {
					t.Fatalf("reopen emitted %d frames, want %d", len(reopen), wantReopen)
				}
				if again := run.checkout(0, 8); len(again) != 0 {
					t.Fatalf("deleted cell checked out again with %d frames", len(again))
				}
			})
		}
	}
}

func TestGameRuntimeSafeboxCheckoutAfterCheckinAndMailGrantReusesIdentity(t *testing.T) {
	run := newReusedIdentityRun(t, reusedIdentityStorageSafebox, 90, []inventory.ItemInstance{{ID: 1, Vnum: 27001, Count: 2, Slot: 5}}, nil, nil)
	run.open()
	checkin, err := run.flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientSafeboxCheckin(itemproto.ClientSafeboxCheckinPacket{SafeSlot: 0, Position: itemproto.InventoryPosition(5)})))
	if err != nil || len(checkin) < 2 {
		t.Fatalf("check-in frames=%d err=%v", len(checkin), err)
	}
	if grant := run.chat("/mail_grant 27001"); len(grant) == 0 {
		t.Fatal("mail grant emitted no frames")
	}
	granted := run.character()
	if len(granted.Inventory) != 1 || granted.Inventory[0].ID != 1 || granted.Inventory[0].Vnum != 27001 || granted.Inventory[0].Count != 1 {
		t.Fatalf("scenario needs the emptied inventory to reassign identity 1, got %+v", granted.Inventory)
	}
	if cells := run.cells(); len(cells) != 1 || cells[0].ID != 1 || cells[0].Count != 2 {
		t.Fatalf("scenario needs the stored stack in cell 0 with identity 1, got %+v", cells)
	}

	out := run.checkout(0, 6)
	run.assertCheckoutFrames(out, 0, 6, 27001, 2, false)
	after := run.character()
	assertRewardIdentityUniqueItemIDs(t, after)
	want := []inventory.ItemInstance{granted.Inventory[0], {ID: 2, Vnum: 27001, Count: 2, Slot: 6}}
	sortReusedIdentityItems(want)
	if !sameExchangeInventory(after.Inventory, want) {
		t.Fatalf("reloaded inventory %+v want %+v", after.Inventory, want)
	}
	if cells := run.cells(); len(cells) != 0 {
		t.Fatalf("checked-out cell still stored: %+v", cells)
	}
	if reopen := run.open(); len(reopen) != 2 {
		t.Fatalf("reopen emitted %d frames, want size and money only", len(reopen))
	}
}

func TestGameRuntimeSafeboxCheckoutReusedIdentityRestoresOnSaveFailure(t *testing.T) {
	seed := uint32(100)
	for _, storage := range []string{reusedIdentityStorageSafebox, reusedIdentityStorageMall} {
		for _, failure := range []string{"storage write", "account write"} {
			storage, failure := storage, failure
			seed++
			runSeed := seed
			t.Run(storage+" "+failure, func(t *testing.T) {
				carried := []inventory.ItemInstance{{ID: 1, Vnum: 27002, Count: 1, Slot: 0}}
				stored := inventory.ItemInstance{ID: 1, Vnum: 27001, Count: 2, Slot: 0}
				run := newReusedIdentityRun(t, storage, runSeed, carried, nil, map[uint8]inventory.ItemInstance{0: stored})
				run.open()
				beforeLive := run.live()
				beforeCells := run.cells()

				run.failWrites(failure)
				out := run.checkout(0, 6)
				run.restoreWrites()
				if len(out) != 0 {
					t.Fatalf("failed write emitted %d frames", len(out))
				}
				assertExchangeAccountUnchanged(t, run.accounts, run.login, run.owner, "failed checkout")
				if !sameExchangeInventory(run.live(), beforeLive) {
					t.Fatalf("failed write left live inventory %+v", run.live())
				}
				if !sameReusedIdentityCells(run.cells(), beforeCells) {
					t.Fatalf("failed write left cells %+v", run.cells())
				}

				retry := run.checkout(0, 6)
				run.assertCheckoutFrames(retry, 0, 6, 27001, 2, false)
				after := run.character()
				assertRewardIdentityUniqueItemIDs(t, after)
				want := []inventory.ItemInstance{carried[0], {ID: 2, Vnum: 27001, Count: 2, Slot: 6}}
				if !sameExchangeInventory(after.Inventory, want) {
					t.Fatalf("retry inventory %+v want %+v", after.Inventory, want)
				}
				if cells := run.cells(); len(cells) != 0 {
					t.Fatalf("retry left cells %+v", cells)
				}
			})
		}
	}
}

func TestSafeboxCheckoutPrimitiveStillRejectsDuplicateIdentity(t *testing.T) {
	character := peerVisibilityCharacter("CheckoutPrimitive", 0x01030cf1, 0x02040cf1, 1100, 2100, 0, 101, 201)
	character.Inventory = []inventory.ItemInstance{{ID: 1, Vnum: 27002, Count: 1, Slot: 0}}
	runtime := player.NewRuntime(character, player.SessionLink{})
	before := runtime.LiveCharacter()
	template := itemcatalog.Template{Vnum: 27001, Name: "Red", Stackable: true, MaxCount: 200}
	if result, ok := runtime.SafeboxCheckoutItem(6, inventory.ItemInstance{ID: 1, Vnum: 27001, Count: 1, Slot: 0}, template); ok {
		t.Fatalf("duplicate identity accepted: %+v", result)
	}
	if !reflect.DeepEqual(before, runtime.LiveCharacter()) {
		t.Fatal("duplicate identity mutated the character")
	}
}

func TestStorageCheckoutIdentityAllocatorAtMaximum(t *testing.T) {
	character := peerVisibilityCharacter("CheckoutMaximum", 0x01030cf2, 0x02040cf2, 1100, 2100, 0, 101, 201)
	character.Inventory = []inventory.ItemInstance{{ID: ^uint64(0), Vnum: 27002, Count: 1, Slot: 0}, {ID: 1, Vnum: 27002, Count: 1, Slot: 1}}
	runtime := player.NewRuntime(character, player.SessionLink{})
	stored := inventory.ItemInstance{ID: ^uint64(0), Vnum: 27001, Count: 1, Slot: 0}
	cells := map[uint8]inventory.ItemInstance{0: stored, 1: {ID: 2, Vnum: 27002, Count: 1, Slot: 1}}
	got := storageCheckoutItemForReceiver(runtime, 6, stored, cells)
	if got.ID != 3 {
		t.Fatalf("expected the lowest identity free everywhere (3), got %d", got.ID)
	}
	template := itemcatalog.Template{Vnum: 27001, Name: "Red", Stackable: true, MaxCount: 200}
	if _, ok := runtime.SafeboxCheckoutItem(6, got, template); !ok {
		t.Fatal("free identity rejected")
	}
	occupied := storageCheckoutItemForReceiver(runtime, 1, inventory.ItemInstance{ID: 1, Vnum: 27001, Count: 1, Slot: 0}, cells)
	if occupied.ID != 1 {
		t.Fatalf("occupied destination must keep the stored identity, got %d", occupied.ID)
	}
}
