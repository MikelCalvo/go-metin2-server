package minimal

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/safeboxstore"
	"github.com/MikelCalvo/go-metin2-server/internal/service"
)

// safeboxMoneyWriteFailureSafeboxStore keeps the wrapped store's Load and makes
// every Save fail, so a money command reaches the durable-write step and stops
// there.
type safeboxMoneyWriteFailureSafeboxStore struct{ safeboxstore.Store }

func (safeboxMoneyWriteFailureSafeboxStore) Save(safeboxstore.Snapshot) error {
	return errors.New("forced safebox money store write failure")
}

// safeboxMoneyWriteFailureRecordingStore forwards to the wrapped store and
// records the money of one character row at every successful Save, so a test
// can observe the write and its compensation instead of inferring them from
// the final state.
type safeboxMoneyWriteFailureRecordingStore struct {
	safeboxstore.Store
	login string
	id    uint32
	saved []int64
}

func (s *safeboxMoneyWriteFailureRecordingStore) Save(snapshot safeboxstore.Snapshot) error {
	if err := s.Store.Save(snapshot); err != nil {
		return err
	}
	s.saved = append(s.saved, safeboxstore.CharacterMoney(snapshot, s.login, s.id))
	return nil
}

// safeboxMoneyWriteFailureAccountStore wraps the file account store with a Save
// that can be switched to fail after the session entered the world.
type safeboxMoneyWriteFailureAccountStore struct {
	*accountstore.FileStore
	failSave atomic.Bool
}

func (s *safeboxMoneyWriteFailureAccountStore) Save(account accountstore.Account) error {
	if s.failSave.Load() {
		return errors.New("forced safebox money account write failure")
	}
	return s.FileStore.Save(account)
}

type safeboxMoneyWriteFailureRun struct {
	t           *testing.T
	runtime     *gameRuntime
	flow        service.SessionFlow
	accounts    *safeboxMoneyWriteFailureAccountStore
	healthy     safeboxstore.Store
	safeboxPath string
	login       string
	owner       loginticket.Character
}

// newSafeboxMoneyWriteFailureRun builds a file-backed runtime (temporary
// SafeboxStorePath and account directory), seeds the carried gold and the
// durable warehouse money, enters the world and opens the safebox.
func newSafeboxMoneyWriteFailureRun(t *testing.T, name string, id uint32, vid uint32, loginKey uint32, gold uint64, durableMoney int64) *safeboxMoneyWriteFailureRun {
	t.Helper()
	root := t.TempDir()
	ticketStore := loginticket.NewFileStore(filepath.Join(root, "tickets"))
	accounts := &safeboxMoneyWriteFailureAccountStore{FileStore: accountstore.NewFileStore(filepath.Join(root, "accounts"))}
	safeboxPath := filepath.Join(root, "state", "safebox.json")
	owner := peerVisibilityCharacter(name, id, vid, 1100, 2100, 0, 101, 201)
	owner.Gold = gold
	// LOGIN2 carries the login in a 31-byte field, so derive a short unique one.
	login := fmt.Sprintf("sbxmw-%08x", id)
	issuePeerTicket(t, ticketStore, login, loginKey, owner)
	if err := accounts.Save(accountstore.Account{Login: login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed account: %v", err)
	}
	if durableMoney != 0 {
		if err := safeboxstore.NewFileStore(safeboxPath).Save(safeboxstore.Snapshot{Characters: []safeboxstore.CharacterRow{{
			Login: login, CharacterID: owner.ID, Money: durableMoney,
		}}}); err != nil {
			t.Fatalf("seed durable warehouse money: %v", err)
		}
	}
	cfg := config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", SafeboxStorePath: safeboxPath}
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionStore(cfg, ticketStore, accounts, nil)
	if err != nil {
		t.Fatalf("new runtime: %v", err)
	}
	if runtime.safeboxStore == nil {
		t.Fatal("runtime has no safebox store with SafeboxStorePath set")
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, loginKey)
	t.Cleanup(func() { closeSessionFlow(t, flow) })
	_ = flushServerFrames(t, flow)

	run := &safeboxMoneyWriteFailureRun{
		t:           t,
		runtime:     runtime,
		flow:        flow,
		accounts:    accounts,
		healthy:     runtime.safeboxStore,
		safeboxPath: safeboxPath,
		login:       login,
		owner:       owner,
	}
	openOut := run.say("/open_safebox")
	if len(openOut) != 2 {
		t.Fatalf("expected SAFEBOX_SIZE + SAFEBOX_MONEY_CHANGE on open, got %d frames", len(openOut))
	}
	openMoney, err := itemproto.DecodeSafeboxMoneyChange(decodeSingleFrame(t, openOut[1]))
	if err != nil {
		t.Fatalf("decode open SAFEBOX_MONEY_CHANGE: %v", err)
	}
	if openMoney != (itemproto.SafeboxMoneyChangePacket{Money: int32(durableMoney)}) {
		t.Fatalf("open SAFEBOX_MONEY_CHANGE=%+v want money %d", openMoney, durableMoney)
	}
	_ = flushServerFrames(t, flow)
	return run
}

func (r *safeboxMoneyWriteFailureRun) say(message string) [][]byte {
	r.t.Helper()
	out, err := r.flow.HandleClientFrame(decodeSingleFrame(r.t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{
		Type:    chatproto.ChatTypeTalking,
		Message: message,
	})))
	if err != nil {
		r.t.Fatalf("unexpected error for %q: %v", message, err)
	}
	return out
}

func (r *safeboxMoneyWriteFailureRun) failSafeboxWrites() {
	r.runtime.safeboxStore = safeboxMoneyWriteFailureSafeboxStore{Store: r.healthy}
}

func (r *safeboxMoneyWriteFailureRun) restoreSafeboxWrites() {
	r.runtime.safeboxStore = r.healthy
}

// assertPersisted reads the files behind the runtime, not the live session, so
// it observes exactly what a restart would see.
func (r *safeboxMoneyWriteFailureRun) assertPersisted(label string, wantGold uint64, wantMoney int64) {
	r.t.Helper()
	account, err := r.accounts.Load(r.login)
	if err != nil {
		r.t.Fatalf("%s: load account: %v", label, err)
	}
	if got := account.Characters[0].Gold; got != wantGold {
		r.t.Fatalf("%s: persisted gold=%d want %d", label, got, wantGold)
	}
	snapshot, err := safeboxstore.LoadOrEmpty(safeboxstore.NewFileStore(r.safeboxPath))
	if err != nil {
		r.t.Fatalf("%s: load safebox: %v", label, err)
	}
	if got := safeboxstore.CharacterMoney(snapshot, r.login, r.owner.ID); got != wantMoney {
		r.t.Fatalf("%s: durable safebox money=%d want %d", label, got, wantMoney)
	}
}

func (r *safeboxMoneyWriteFailureRun) assertNoFrames(label string, out [][]byte) {
	r.t.Helper()
	if len(out) != 0 {
		r.t.Fatalf("%s: expected no frames from the failed command, got %d", label, len(out))
	}
	if queued := flushServerFrames(r.t, r.flow); len(queued) != 0 {
		r.t.Fatalf("%s: expected no queued frames after the failed command, got %d", label, len(queued))
	}
}

// assertAcceptedOnce checks the exact accepted burst: one gold PLAYER_POINT_CHANGE
// followed by one SAFEBOX_MONEY_CHANGE, and nothing queued behind it.
func (r *safeboxMoneyWriteFailureRun) assertAcceptedOnce(label string, out [][]byte, wantAmount int32, wantGold int32, wantMoney int32) {
	r.t.Helper()
	if len(out) != 2 {
		r.t.Fatalf("%s: expected exactly gold PLAYER_POINT_CHANGE + SAFEBOX_MONEY_CHANGE, got %d frames", label, len(out))
	}
	goldChange, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(r.t, out[0]))
	if err != nil {
		r.t.Fatalf("%s: decode gold PLAYER_POINT_CHANGE: %v", label, err)
	}
	if goldChange.VID != r.owner.VID || goldChange.Type != bootstrapGoldPointType || goldChange.Amount != wantAmount || goldChange.Value != wantGold {
		r.t.Fatalf("%s: unexpected gold PLAYER_POINT_CHANGE: %+v want amount %d value %d", label, goldChange, wantAmount, wantGold)
	}
	moneyChange, err := itemproto.DecodeSafeboxMoneyChange(decodeSingleFrame(r.t, out[1]))
	if err != nil {
		r.t.Fatalf("%s: decode SAFEBOX_MONEY_CHANGE: %v", label, err)
	}
	if moneyChange != (itemproto.SafeboxMoneyChangePacket{Money: wantMoney}) {
		r.t.Fatalf("%s: unexpected SAFEBOX_MONEY_CHANGE: %+v want money %d", label, moneyChange, wantMoney)
	}
	if queued := flushServerFrames(r.t, r.flow); len(queued) != 0 {
		r.t.Fatalf("%s: expected no extra queued frames after the accepted command, got %d", label, len(queued))
	}
}

func TestGameSessionFlowSafeboxMoneySaveSafeboxStoreWriteFailureFailsClosedThenRetries(t *testing.T) {
	run := newSafeboxMoneyWriteFailureRun(t, "SbxSaveStoreFail", 0x01030a31, 0x02040a31, 0x92929a31, 5000, 0)
	run.assertPersisted("before failure", 5000, 0)

	run.failSafeboxWrites()
	out := run.say("/safebox_money_save 1500")
	run.assertNoFrames("save with failing safebox store", out)
	run.assertPersisted("save with failing safebox store", 5000, 0)

	run.restoreSafeboxWrites()
	retry := run.say("/safebox_money_save 1500")
	run.assertAcceptedOnce("save retry after restore", retry, -1500, 3500, 1500)
	run.assertPersisted("save retry after restore", 3500, 1500)
}

func TestGameSessionFlowSafeboxMoneyWithdrawSafeboxStoreWriteFailureFailsClosedThenRetries(t *testing.T) {
	run := newSafeboxMoneyWriteFailureRun(t, "SbxWdrawStoreFail", 0x01030a32, 0x02040a32, 0x92929a32, 2000, 1000)
	run.assertPersisted("before failure", 2000, 1000)

	run.failSafeboxWrites()
	out := run.say("/safebox_money_withdraw 500")
	run.assertNoFrames("withdraw with failing safebox store", out)
	run.assertPersisted("withdraw with failing safebox store", 2000, 1000)

	run.restoreSafeboxWrites()
	retry := run.say("/safebox_money_withdraw 500")
	run.assertAcceptedOnce("withdraw retry after restore", retry, 500, 2500, 500)
	run.assertPersisted("withdraw retry after restore", 2500, 500)
}

func TestGameSessionFlowSafeboxMoneySaveAccountStoreWriteFailureCompensatesThenRetries(t *testing.T) {
	run := newSafeboxMoneyWriteFailureRun(t, "SbxSaveAcctFail", 0x01030a33, 0x02040a33, 0x92929a33, 5000, 0)
	run.assertPersisted("before failure", 5000, 0)

	recorder := &safeboxMoneyWriteFailureRecordingStore{Store: run.healthy, login: run.login, id: run.owner.ID}
	run.runtime.safeboxStore = recorder

	// The toggle is armed only after the session is in the world, so the safebox
	// money write succeeds and the later account write is the one that fails.
	run.accounts.failSave.Store(true)
	out := run.say("/safebox_money_save 1500")
	run.assertNoFrames("save with failing account store", out)
	run.accounts.failSave.Store(false)
	// The durable money was written to 1500 first and then put back to the
	// previous 0 by the compensation; both writes are observed, in that order.
	if len(recorder.saved) != 2 || recorder.saved[0] != 1500 || recorder.saved[1] != 0 {
		t.Fatalf("save with failing account store: safebox money writes=%v want [1500 0] (write, then compensation)", recorder.saved)
	}
	run.assertPersisted("save with failing account store", 5000, 0)

	retry := run.say("/safebox_money_save 1500")
	run.assertAcceptedOnce("save retry after account restore", retry, -1500, 3500, 1500)
	if len(recorder.saved) != 3 || recorder.saved[2] != 1500 {
		t.Fatalf("save retry after account restore: safebox money writes=%v want exactly one more write of 1500", recorder.saved)
	}
	run.assertPersisted("save retry after account restore", 3500, 1500)
}
