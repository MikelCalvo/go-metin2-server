package minimal

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	quickslotproto "github.com/MikelCalvo/go-metin2-server/internal/proto/quickslot"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/service"
)

// cubeMakeSaveFailureAccountStore wraps the account store the runtime persists
// through. It can be armed to fail exactly one Save, and it records every Save
// that went through afterwards so a test can observe how many durable writes a
// command made instead of inferring it from the final state.
type cubeMakeSaveFailureAccountStore struct {
	accountstore.Store
	mu       sync.Mutex
	armed    bool
	failures int
	saved    []accountstore.Account
}

func (s *cubeMakeSaveFailureAccountStore) failNextSave() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.armed = true
}

func (s *cubeMakeSaveFailureAccountStore) Save(account accountstore.Account) error {
	s.mu.Lock()
	if s.armed {
		s.armed = false
		s.failures++
		s.mu.Unlock()
		return errors.New("injected cube make account save failure")
	}
	s.mu.Unlock()
	if err := s.Store.Save(account); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	account.Characters = cloneCharacters(account.Characters)
	s.saved = append(s.saved, account)
	return nil
}

func (s *cubeMakeSaveFailureAccountStore) counters() (failures int, saves int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.failures, len(s.saved)
}

func cubeMakeSaveFailureSay(t *testing.T, flow service.SessionFlow, message string) [][]byte {
	t.Helper()
	out, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{
		Type:    chatproto.ChatTypeTalking,
		Message: message,
	})))
	if err != nil {
		t.Fatalf("unexpected error for %q: %v", message, err)
	}
	return out
}

type cubeMakeSaveFailureLiveState struct {
	currency   CharacterCurrencySnapshot
	inventory  CharacterInventorySnapshot
	quickslots CharacterQuickslotsSnapshot
}

func cubeMakeSaveFailureLive(t *testing.T, runtime *gameRuntime, name string, label string) cubeMakeSaveFailureLiveState {
	t.Helper()
	currency, ok := runtime.CurrencySnapshot(name)
	if !ok {
		t.Fatalf("%s: missing live currency snapshot", label)
	}
	carried, ok := runtime.InventorySnapshot(name)
	if !ok {
		t.Fatalf("%s: missing live inventory snapshot", label)
	}
	quickslots, ok := runtime.QuickslotsSnapshot(name)
	if !ok {
		t.Fatalf("%s: missing live quickslot snapshot", label)
	}
	return cubeMakeSaveFailureLiveState{currency: currency, inventory: carried, quickslots: quickslots}
}

func cubeMakeSaveFailureLoad(t *testing.T, accounts accountstore.Store, login string, label string) accountstore.Account {
	t.Helper()
	account, err := accounts.Load(login)
	if err != nil {
		t.Fatalf("%s: load persisted account: %v", label, err)
	}
	if len(account.Characters) != 1 {
		t.Fatalf("%s: expected one persisted character, got %d", label, len(account.Characters))
	}
	return account
}

// assertCubeMakeSaveFailureBurst checks the accepted /cube make burst, frame
// by frame, exactly as the percent=100 success case emits it, and returns the
// reward position so the caller can tie it to the persisted cell.
func assertCubeMakeSaveFailureBurst(t *testing.T, out [][]byte, ownerVID uint32, label string) itemproto.Position {
	t.Helper()
	if len(out) != 8 {
		t.Fatalf("%s: expected /cube make burst of 8 frames, got %d", label, len(out))
	}
	delA, err := itemproto.DecodeDel(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("%s: decode material A ITEM_DEL: %v", label, err)
	}
	if delA.Position.WindowType != itemproto.WindowInventory || delA.Position.Cell != 5 {
		t.Fatalf("%s: unexpected material A delete position: %+v", label, delA.Position)
	}
	delB, err := itemproto.DecodeDel(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("%s: decode material B ITEM_DEL: %v", label, err)
	}
	if delB.Position.WindowType != itemproto.WindowInventory || delB.Position.Cell != 6 {
		t.Fatalf("%s: unexpected material B delete position: %+v", label, delB.Position)
	}
	quickslotDelA, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("%s: decode material A QUICKSLOT_DEL: %v", label, err)
	}
	if quickslotDelA.Position != 2 {
		t.Fatalf("%s: unexpected material A quickslot delete position: %+v", label, quickslotDelA)
	}
	quickslotDelB, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("%s: decode material B QUICKSLOT_DEL: %v", label, err)
	}
	if quickslotDelB.Position != 4 {
		t.Fatalf("%s: unexpected material B quickslot delete position: %+v", label, quickslotDelB)
	}
	rewardSet, err := itemproto.DecodeSet(decodeSingleFrame(t, out[4]))
	if err != nil {
		t.Fatalf("%s: decode reward ITEM_SET: %v", label, err)
	}
	if rewardSet.Position.WindowType != itemproto.WindowInventory || rewardSet.Vnum != 27001 || rewardSet.Count != 1 {
		t.Fatalf("%s: unexpected reward ITEM_SET: %+v", label, rewardSet)
	}
	goldChange, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[5]))
	if err != nil {
		t.Fatalf("%s: decode gold PLAYER_POINT_CHANGE: %v", label, err)
	}
	if goldChange.VID != ownerVID || goldChange.Type != bootstrapGoldPointType || goldChange.Amount != -100 || goldChange.Value != 4142 {
		t.Fatalf("%s: unexpected gold point change: %+v", label, goldChange)
	}
	assertCubeCommandChatFrame(t, out[6], "cube success 27001 1", label+" cube make success")
	assertCubeCommandChatFrame(t, out[7], "cube info 0 0 0", label+" post-make cube info")
	return rewardSet.Position
}

func TestGameRuntimeCubeMakeAccountSaveFailureFailsClosedKeepsBindingsThenRetriesAndReenters(t *testing.T) {
	const (
		login    = "cube-make-save-failure"
		loginKey = uint32(0x707071e1)
		peerKey  = uint32(0x707071e2)
	)
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := &cubeMakeSaveFailureAccountStore{Store: accountstore.NewFileStore(t.TempDir())}

	owner := peerVisibilityCharacter("CubeMakeSaveOwner", 0x010308e1, 0x020408e1, 1100, 2100, 0, 101, 201)
	owner.Gold = 4242
	owner.Inventory = []inventory.ItemInstance{
		{ID: 1910, Vnum: 27002, Count: 1, Slot: 5},
		{ID: 1911, Vnum: 27002, Count: 1, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 6},
		{Position: 4, Type: quickslotproto.TypeItem, Slot: 6},
	}
	issuePeerTicket(t, ticketStore, login, loginKey, owner)
	if err := accounts.Store.Save(accountstore.Account{Login: login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed cube-make save-failure owner account: %v", err)
	}
	// A nearby second player observes whether the failed command leaks any
	// frame to peers.
	const peerLogin = "cube-make-save-peer"
	peer := peerVisibilityCharacter("CubeMakeSavePeer", 0x010308e2, 0x020408e2, 1110, 2100, 0, 101, 201)
	issuePeerTicket(t, ticketStore, peerLogin, peerKey, peer)
	if err := accounts.Store.Save(accountstore.Account{Login: peerLogin, Empire: peer.Empire, Characters: cloneCharacters([]loginticket.Character{peer})}); err != nil {
		t.Fatalf("seed cube-make save-failure peer account: %v", err)
	}

	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, cubeMakeItemTemplates(t), nil)
	if err != nil {
		t.Fatalf("unexpected cube-make save-failure runtime error: %v", err)
	}
	peerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), peerLogin, peerKey)
	defer closeSessionFlow(t, peerFlow)
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, loginKey)
	flowClosed := false
	closeOwner := func() {
		if !flowClosed {
			flowClosed = true
			closeSessionFlow(t, flow)
		}
	}
	defer closeOwner()
	_ = flushServerFrames(t, flow)
	_ = flushServerFrames(t, peerFlow)

	// Open the cube and bind both materials; the recipe is the default
	// percent=100 / gold 100 one of the reference success case.
	openOut := cubeMakeSaveFailureSay(t, flow, "/open_cube")
	if len(openOut) != 1 {
		t.Fatalf("expected /open_cube to emit one command chat frame, got %d", len(openOut))
	}
	assertCubeCommandChatFrame(t, openOut[0], "cube open 20022", "open before failed make")
	if out := cubeMakeSaveFailureSay(t, flow, "/cube add 0 5"); len(out) != 1 {
		t.Fatalf("expected /cube add 0 5 to emit one frame, got %d", len(out))
	}
	matchOut := cubeMakeSaveFailureSay(t, flow, "/cube add 1 6")
	if len(matchOut) != 1 {
		t.Fatalf("expected /cube add 1 6 to emit one frame, got %d", len(matchOut))
	}
	assertCubeCommandChatFrame(t, matchOut[0], "cube info 100 0 0", "matched before failed make")
	_ = flushServerFrames(t, flow)
	_ = flushServerFrames(t, peerFlow)

	// State before the injected failure: the seed, live and persisted.
	assertExchangeLiveStateUnchanged(t, runtime, owner, "before failed cube make")
	liveBefore := cubeMakeSaveFailureLive(t, runtime, owner.Name, "before failed cube make")
	persistedBefore := cubeMakeSaveFailureLoad(t, accounts, login, "before failed cube make")
	assertExchangeAccountUnchanged(t, accounts, login, owner, "before failed cube make")
	if failures, saves := accounts.counters(); failures != 0 || saves != 0 {
		t.Fatalf("unexpected account writes before the failed cube make: failures=%d saves=%d", failures, saves)
	}

	// First /cube make: the durable write fails once, so nothing is emitted,
	// nothing is queued and neither live nor persisted state moves.
	accounts.failNextSave()
	failedOut := cubeMakeSaveFailureSay(t, flow, "/cube make")
	if failures, saves := accounts.counters(); failures != 1 || saves != 0 {
		t.Fatalf("failed /cube make: account writes failures=%d saves=%d want exactly one failed write and none accepted", failures, saves)
	}
	if len(failedOut) != 0 {
		t.Fatalf("failed /cube make emitted %d frames, want none", len(failedOut))
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("failed /cube make queued %d frames to the owner", len(queued))
	}
	if queued := flushServerFrames(t, peerFlow); len(queued) != 0 {
		t.Fatalf("failed /cube make queued %d frames to a peer", len(queued))
	}
	if liveAfter := cubeMakeSaveFailureLive(t, runtime, owner.Name, "after failed cube make"); !reflect.DeepEqual(liveAfter, liveBefore) {
		t.Fatalf("failed /cube make changed live state:\nbefore %+v\nafter  %+v", liveBefore, liveAfter)
	}
	assertExchangeLiveStateUnchanged(t, runtime, owner, "after failed cube make")
	if persistedAfter := cubeMakeSaveFailureLoad(t, accounts, login, "after failed cube make"); !reflect.DeepEqual(persistedAfter, persistedBefore) {
		t.Fatalf("failed /cube make changed the persisted snapshot:\nbefore %+v\nafter  %+v", persistedBefore, persistedAfter)
	}
	assertExchangeAccountUnchanged(t, accounts, login, owner, "after failed cube make")

	// The store is healthy again. The bound cells survived the failure, so a
	// second /cube make (with no new /cube add) crafts exactly once.
	retryOut := cubeMakeSaveFailureSay(t, flow, "/cube make")
	rewardPosition := assertCubeMakeSaveFailureBurst(t, retryOut, owner.VID, "retry after restored store")
	if failures, saves := accounts.counters(); failures != 1 || saves != 1 {
		t.Fatalf("retry /cube make: account writes failures=%d saves=%d want the one earlier failure and exactly one accepted write", failures, saves)
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("retry /cube make queued %d frames to the owner", len(queued))
	}
	if queued := flushServerFrames(t, peerFlow); len(queued) != 0 {
		t.Fatalf("retry /cube make queued %d frames to a peer", len(queued))
	}

	wantQuickslots := []loginticket.Quickslot{{Position: 3, Type: quickslotproto.TypeSkill, Slot: 6}}
	persisted := cubeMakeSaveFailureLoad(t, accounts, login, "after retry").Characters[0]
	if persisted.Gold != 4142 {
		t.Fatalf("unexpected persisted gold after retry: %d want 4142", persisted.Gold)
	}
	if len(persisted.Inventory) != 1 {
		t.Fatalf("expected exactly one persisted item (the reward) after retry, got %+v", persisted.Inventory)
	}
	reward := persisted.Inventory[0]
	if reward.Vnum != 27001 || reward.Count != 1 || reward.ID == 0 || reward.ID == 1910 || reward.ID == 1911 || uint16(reward.Slot) != rewardPosition.Cell {
		t.Fatalf("unexpected persisted reward after retry: %+v (ITEM_SET cell %d)", reward, rewardPosition.Cell)
	}
	if !reflect.DeepEqual(persisted.Quickslots, wantQuickslots) {
		t.Fatalf("unexpected persisted quickslots after retry: %+v want %+v", persisted.Quickslots, wantQuickslots)
	}
	// The one accepted write is the one that reached the store.
	accounts.mu.Lock()
	acceptedWrites := append([]accountstore.Account(nil), accounts.saved...)
	accounts.mu.Unlock()
	if len(acceptedWrites) != 1 || !reflect.DeepEqual(acceptedWrites[0].Characters[0].Inventory, persisted.Inventory) || acceptedWrites[0].Characters[0].Gold != 4142 {
		t.Fatalf("accepted account writes do not match the persisted snapshot: %+v vs %+v", acceptedWrites, persisted)
	}
	wantLive := cubeMakeSaveFailureLive(t, runtime, owner.Name, "live after retry")
	if wantLive.currency.Gold != 4142 || len(wantLive.inventory.Inventory) != 1 ||
		wantLive.inventory.Inventory[0] != (InventoryItemSnapshot{ID: reward.ID, Vnum: 27001, Count: 1, Slot: uint16(reward.Slot)}) ||
		!reflect.DeepEqual(wantLive.quickslots.Quickslots, []QuickslotSnapshot{{Position: 3, Type: quickslotproto.TypeSkill, Slot: 6}}) {
		t.Fatalf("live state after retry does not match the persisted one: %+v persisted %+v", wantLive, persisted)
	}

	// Re-entry over the same account store materializes the persisted state:
	// one reward, no material, gold 4142, and nothing is spent a second time.
	closeOwner()
	_ = flushServerFrames(t, peerFlow)
	reentryFlow, reentryFrames := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, loginKey)
	defer closeSessionFlow(t, reentryFlow)
	rewardSets := 0
	for _, raw := range reentryFrames {
		set, err := itemproto.DecodeSet(decodeSingleFrame(t, raw))
		if err != nil {
			continue
		}
		if set.Vnum == 27002 {
			t.Fatalf("re-entry materialized a consumed material: %+v", set)
		}
		if set.Vnum == 27001 {
			rewardSets++
			if set.Count != 1 || set.Position.WindowType != itemproto.WindowInventory || set.Position.Cell != rewardPosition.Cell {
				t.Fatalf("re-entry reward ITEM_SET %+v does not match the persisted reward at cell %d", set, rewardPosition.Cell)
			}
		}
	}
	if rewardSets != 1 {
		t.Fatalf("re-entry materialized %d reward ITEM_SET frames, want exactly one", rewardSets)
	}
	if reentered := cubeMakeSaveFailureLive(t, runtime, owner.Name, "after re-entry"); !reflect.DeepEqual(reentered, wantLive) {
		t.Fatalf("re-entry did not rematerialize the persisted state:\nwant %+v\ngot  %+v", wantLive, reentered)
	}
	if out := cubeMakeSaveFailureSay(t, reentryFlow, "/cube make"); len(out) != 0 {
		t.Fatalf("/cube make after re-entry with a closed cube emitted %d frames, want none", len(out))
	}
	if reentered := cubeMakeSaveFailureLive(t, runtime, owner.Name, "after re-entry make"); !reflect.DeepEqual(reentered, wantLive) {
		t.Fatalf("/cube make after re-entry changed the rematerialized state:\nwant %+v\ngot  %+v", wantLive, reentered)
	}
	if after := cubeMakeSaveFailureLoad(t, accounts, login, "after re-entry make").Characters[0]; !reflect.DeepEqual(after, persisted) {
		t.Fatalf("persisted character moved after re-entry:\nwant %+v\ngot  %+v", persisted, after)
	}
}
