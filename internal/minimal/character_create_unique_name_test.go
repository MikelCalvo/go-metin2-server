package minimal

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	"github.com/MikelCalvo/go-metin2-server/internal/proto/frame"
	loginproto "github.com/MikelCalvo/go-metin2-server/internal/proto/login"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/service"
	"github.com/MikelCalvo/go-metin2-server/internal/worldentry"
)

const (
	uniqueNameFirstLogin  = StubLogin
	uniqueNameSecondLogin = "second-account"

	uniqueNameFirstKey  uint32 = 0x0c5f0b01
	uniqueNameSecondKey uint32 = 0x0c5f0b02

	// uniqueNameTaken is the stub account's first character, slot 0, id 1.
	uniqueNameTaken = "MkmkWar"
	uniqueNameFree  = "FreshSura"
)

// uniqueNameAccounts is the one shared file account store of both sessions.
// It counts Save calls, can fail List (the call the name check relies on) and
// can run a hook after every successful List has read its snapshot.
type uniqueNameAccounts struct {
	*accountstore.FileStore
	saveCalls atomic.Int64
	listErr   error
	afterList func()
}

func (s *uniqueNameAccounts) Save(account accountstore.Account) error {
	s.saveCalls.Add(1)
	return s.FileStore.Save(account)
}

func (s *uniqueNameAccounts) List() ([]accountstore.Account, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	accounts, err := s.FileStore.List()
	if err == nil && s.afterList != nil {
		s.afterList()
	}
	return accounts, err
}

type uniqueNameReply struct {
	success     bool
	failureType uint8
	index       uint8
	id          uint32
	name        string
}

type uniqueNameFixture struct {
	t           *testing.T
	accountsDir string
	accounts    *uniqueNameAccounts
	first       service.SessionFlow
	second      service.SessionFlow
}

// newUniqueNameFixture seeds two accounts in one file store: mkmk keeps the
// stub roster (MkmkWar id 1, MkmkSura id 2) and second-account is empty. Both
// log in on the same runtime and stay in SELECT.
func newUniqueNameFixture(t *testing.T) *uniqueNameFixture {
	t.Helper()
	root := t.TempDir()
	accountsDir := filepath.Join(root, "accounts")
	accounts := &uniqueNameAccounts{FileStore: accountstore.NewFileStore(accountsDir)}
	if err := accounts.FileStore.Save(accountstore.Account{Login: uniqueNameFirstLogin, Empire: 2, Characters: stubCharacters()}); err != nil {
		t.Fatalf("seed first account: %v", err)
	}
	if err := accounts.FileStore.Save(accountstore.Account{Login: uniqueNameSecondLogin, Empire: 2}); err != nil {
		t.Fatalf("seed second account: %v", err)
	}
	tickets := loginticket.NewFileStore(filepath.Join(root, "tickets"))
	if err := tickets.Issue(loginticket.Ticket{Login: uniqueNameFirstLogin, LoginKey: uniqueNameFirstKey, Empire: 2, Characters: stubCharacters()}); err != nil {
		t.Fatalf("issue first login ticket: %v", err)
	}
	if err := tickets.Issue(loginticket.Ticket{Login: uniqueNameSecondLogin, LoginKey: uniqueNameSecondKey, Empire: 2}); err != nil {
		t.Fatalf("issue second login ticket: %v", err)
	}
	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, tickets, accounts)
	if err != nil {
		t.Fatalf("build game session factory: %v", err)
	}
	f := &uniqueNameFixture{t: t, accountsDir: accountsDir, accounts: accounts}
	f.first = f.login(factory, uniqueNameFirstLogin, uniqueNameFirstKey)
	f.second = f.login(factory, uniqueNameSecondLogin, uniqueNameSecondKey)
	return f
}

func (f *uniqueNameFixture) login(factory service.SessionFactory, login string, key uint32) service.SessionFlow {
	f.t.Helper()
	flow := factory()
	f.t.Cleanup(func() { closeSessionFlow(f.t, flow) })
	_ = mustCompleteSecureHandshake(f.t, flow)
	raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: login, LoginKey: key})
	if err != nil {
		f.t.Fatalf("encode login2 for %s: %v", login, err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(f.t, raw)); err != nil {
		f.t.Fatalf("login %s: %v", login, err)
	}
	return flow
}

// createFrame sends CHARACTER_CREATE and returns the raw reply frames. It never
// calls t.Fatalf, so it is safe to run from a goroutine.
func (f *uniqueNameFixture) createFrame(flow service.SessionFlow, index uint8, name string) ([][]byte, error) {
	raw, err := worldproto.EncodeCharacterCreate(worldproto.CharacterCreatePacket{Index: index, Name: name, RaceNum: 2, Shape: 1})
	if err != nil {
		return nil, err
	}
	var decoder = frame.NewDecoder(4096)
	frames, err := decoder.Feed(raw)
	if err != nil || len(frames) != 1 {
		return nil, fmt.Errorf("decode character create frame: %v (%d frames)", err, len(frames))
	}
	return flow.HandleClientFrame(frames[0])
}

// decodeCreate turns the reply frames of one CHARACTER_CREATE into a reply.
func (f *uniqueNameFixture) decodeCreate(label string, out [][]byte) uniqueNameReply {
	f.t.Helper()
	if len(out) != 1 {
		f.t.Fatalf("%s: got %d reply frames, want 1", label, len(out))
	}
	reply := decodeSingleFrame(f.t, out[0])
	if reply.Header == worldproto.HeaderPlayerCreateFailure {
		failure, err := worldproto.DecodePlayerCreateFailure(reply)
		if err != nil {
			f.t.Fatalf("%s: decode player create failure: %v", label, err)
		}
		return uniqueNameReply{failureType: failure.Type}
	}
	created, err := worldproto.DecodePlayerCreateSuccess(reply)
	if err != nil {
		f.t.Fatalf("%s: decode player create success: %v", label, err)
	}
	return uniqueNameReply{success: true, index: created.Index, id: created.Player.ID, name: created.Player.Name}
}

// create sends CHARACTER_CREATE and decodes PLAYER_CREATE_SUCCESS or
// PLAYER_CREATE_FAILURE.
func (f *uniqueNameFixture) create(flow service.SessionFlow, index uint8, name string) uniqueNameReply {
	f.t.Helper()
	label := fmt.Sprintf("character create %q in slot %d", name, index)
	out, err := f.createFrame(flow, index, name)
	if err != nil {
		f.t.Fatalf("%s: %v", label, err)
	}
	return f.decodeCreate(label, out)
}

// deleteSlot sends CHARACTER_DELETE and reports whether it was accepted.
func (f *uniqueNameFixture) deleteSlot(flow service.SessionFlow, index uint8) bool {
	f.t.Helper()
	raw, err := worldproto.EncodeCharacterDelete(worldproto.CharacterDeletePacket{Index: index, PrivateCode: "1234567"})
	if err != nil {
		f.t.Fatalf("encode character delete: %v", err)
	}
	out, err := flow.HandleClientFrame(decodeSingleFrame(f.t, raw))
	if err != nil {
		f.t.Fatalf("character delete slot %d: %v", index, err)
	}
	if len(out) != 1 {
		f.t.Fatalf("character delete slot %d: got %d reply frames, want 1", index, len(out))
	}
	reply := decodeSingleFrame(f.t, out[0])
	return reply.Header != worldproto.HeaderPlayerDeleteFailure
}

// selectAccepted sends CHARACTER_SELECT and reports whether the server took it.
func (f *uniqueNameFixture) selectAccepted(flow service.SessionFlow, index uint8) bool {
	f.t.Helper()
	_, err := flow.HandleClientFrame(decodeSingleFrame(f.t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: index})))
	if err == nil {
		return true
	}
	if !errors.Is(err, worldentry.ErrCharacterSelectRejected) {
		f.t.Fatalf("select slot %d: unexpected error %v", index, err)
	}
	return false
}

// durable reads one account back through a store that only knows the account
// directory, so nothing a session holds in memory can leak in.
func (f *uniqueNameFixture) durable(login string) accountstore.Account {
	f.t.Helper()
	account, err := accountstore.NewFileStore(f.accountsDir).Load(login)
	if err != nil {
		f.t.Fatalf("reload account %s from file: %v", login, err)
	}
	return account
}

// accountFiles captures every committed account file with its modification
// time, so a rewrite with identical content is also noticed.
func (f *uniqueNameFixture) accountFiles() map[string]string {
	f.t.Helper()
	entries, err := os.ReadDir(f.accountsDir)
	if err != nil {
		f.t.Fatalf("read account dir: %v", err)
	}
	files := make(map[string]string, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(f.accountsDir, entry.Name()))
		if err != nil {
			f.t.Fatalf("read account file %s: %v", entry.Name(), err)
		}
		info, err := entry.Info()
		if err != nil {
			f.t.Fatalf("stat account file %s: %v", entry.Name(), err)
		}
		files[entry.Name()] = info.ModTime().String() + "\x00" + string(raw)
	}
	return files
}

func (f *uniqueNameFixture) requireNothingWritten(label string, filesBefore map[string]string, savesBefore int64) {
	f.t.Helper()
	if saves := f.accounts.saveCalls.Load(); saves != savesBefore {
		f.t.Errorf("%s: the rejected create called the account store Save %d times, want 0", label, saves-savesBefore)
	}
	if after := f.accountFiles(); !reflect.DeepEqual(filesBefore, after) {
		f.t.Errorf("%s: the rejected create wrote or changed an account file", label)
	}
}

func (f *uniqueNameFixture) requireSlotEmpty(login string, index uint8) {
	f.t.Helper()
	account := f.durable(login)
	if int(index) < len(account.Characters) && account.Characters[index].ID != 0 {
		f.t.Errorf("durable account %s slot %d holds %q (id %d), want it empty", login, index, account.Characters[index].Name, account.Characters[index].ID)
	}
}

// requireRosterExports is the check that fails once two characters share a
// name or an id: the file store must still project onto the roster migration.
func (f *uniqueNameFixture) requireRosterExports(label string) {
	f.t.Helper()
	if _, err := accountstore.NewFileStore(f.accountsDir).ExportAccountCharacterRoster(); err != nil {
		f.t.Errorf("%s: ExportAccountCharacterRoster failed: %v", label, err)
	}
}

func TestCharacterCreateNameIsUniqueAcrossAccounts(t *testing.T) {
	t.Run("name_held_by_another_account_is_refused_ignoring_case", func(t *testing.T) {
		f := newUniqueNameFixture(t)
		for _, name := range []string{uniqueNameTaken, "mkmkwar", "MKMKWAR", "mKmKwAr"} {
			filesBefore := f.accountFiles()
			savesBefore := f.accounts.saveCalls.Load()

			reply := f.create(f.second, 0, name)
			if reply.success || reply.failureType != 1 {
				t.Fatalf("create of %q in slot 0 of the second account: %+v, want PLAYER_CREATE_FAILURE type 1 (the name belongs to a character of another account)", name, reply)
			}
			f.requireNothingWritten(name, filesBefore, savesBefore)
			f.requireSlotEmpty(uniqueNameSecondLogin, 0)
			f.requireRosterExports(name)
			if f.selectAccepted(f.second, 0) {
				t.Fatalf("CHARACTER_SELECT of slot 0 was accepted after the create of %q was refused", name)
			}
		}

		first := f.durable(uniqueNameFirstLogin)
		if len(first.Characters) == 0 || first.Characters[0].ID != 1 || first.Characters[0].Name != uniqueNameTaken {
			t.Errorf("first account slot 0 changed: %+v, want id 1 %q", first.Characters, uniqueNameTaken)
		}

		// The refused attempts left the session in SELECT with slot 0 free.
		ok := f.create(f.second, 0, uniqueNameFree)
		if !ok.success || ok.index != 0 || ok.name != uniqueNameFree {
			t.Errorf("create of a free name in the slot left empty by the refusals: %+v, want PLAYER_CREATE_SUCCESS in slot 0", ok)
		}
	})

	t.Run("free_name_is_created_in_the_second_account", func(t *testing.T) {
		f := newUniqueNameFixture(t)
		firstBefore := f.durable(uniqueNameFirstLogin)
		reply := f.create(f.second, 0, uniqueNameFree)
		if !reply.success || reply.index != 0 || reply.name != uniqueNameFree {
			t.Fatalf("create of a free name in the second account: %+v, want PLAYER_CREATE_SUCCESS in slot 0 with that name", reply)
		}
		second := f.durable(uniqueNameSecondLogin)
		if len(second.Characters) == 0 || second.Characters[0].ID == 0 || second.Characters[0].Name != uniqueNameFree {
			t.Errorf("durable second account = %+v, want %q in slot 0", second.Characters, uniqueNameFree)
		}
		if first := f.durable(uniqueNameFirstLogin); !reflect.DeepEqual(first, firstBefore) {
			t.Errorf("creating in the second account changed the first account:\nbefore: %+v\n after: %+v", firstBefore, first)
		}
		// No roster export check here on purpose: character ids are allocated
		// per account, so the new character and MkmkWar both hold id 1. That
		// is a separate id-allocation contract, not the name rule under test.
	})

	t.Run("duplicate_name_inside_the_same_account_still_answers_type_1", func(t *testing.T) {
		f := newUniqueNameFixture(t)
		if reply := f.create(f.second, 0, uniqueNameFree); !reply.success {
			t.Fatalf("first create of %q: %+v, want PLAYER_CREATE_SUCCESS", uniqueNameFree, reply)
		}
		filesBefore := f.accountFiles()
		savesBefore := f.accounts.saveCalls.Load()
		for _, name := range []string{uniqueNameFree, "freshsura"} {
			reply := f.create(f.second, 1, name)
			if reply.success || reply.failureType != 1 {
				t.Fatalf("second create of %q in the same account: %+v, want PLAYER_CREATE_FAILURE type 1", name, reply)
			}
		}
		f.requireNothingWritten("same-account duplicate", filesBefore, savesBefore)
		f.requireSlotEmpty(uniqueNameSecondLogin, 1)

		// The first account still refuses its own names too.
		reply := f.create(f.first, 2, "mkmkSURA")
		if reply.success || reply.failureType != 1 {
			t.Errorf("create of a name already in the first account's own roster: %+v, want PLAYER_CREATE_FAILURE type 1", reply)
		}
	})

	t.Run("name_is_free_for_another_account_after_its_owner_deletes_the_character", func(t *testing.T) {
		f := newUniqueNameFixture(t)
		if reply := f.create(f.second, 0, uniqueNameTaken); reply.success || reply.failureType != 1 {
			t.Fatalf("create of %q before the owner deleted it: %+v, want PLAYER_CREATE_FAILURE type 1", uniqueNameTaken, reply)
		}
		if !f.deleteSlot(f.first, 0) {
			t.Fatalf("delete of %q from the first account was refused", uniqueNameTaken)
		}

		reply := f.create(f.second, 0, "mkmkwar")
		if !reply.success || reply.index != 0 || reply.name != "mkmkwar" {
			t.Fatalf("create of the freed name in the second account: %+v, want PLAYER_CREATE_SUCCESS in slot 0", reply)
		}
		second := f.durable(uniqueNameSecondLogin)
		if len(second.Characters) == 0 || second.Characters[0].Name != "mkmkwar" || second.Characters[0].ID == 0 {
			t.Errorf("durable second account = %+v, want the freed name in slot 0", second.Characters)
		}
		first := f.durable(uniqueNameFirstLogin)
		if len(first.Characters) < 2 || first.Characters[0].ID != 0 || first.Characters[1].Name != "MkmkSura" {
			t.Errorf("durable first account = %+v, want slot 0 empty and MkmkSura kept in slot 1", first.Characters)
		}
		f.requireRosterExports("freed name reused by the second account")
	})

	t.Run("two_sessions_creating_the_same_name_at_once_cannot_both_succeed", func(t *testing.T) {
		f := newUniqueNameFixture(t)

		// The first List to return waits (bounded) until a second List has
		// read its own snapshot. With an unserialised check both sessions see
		// the name as free; with the check and the save as one step the second
		// session is held back, the wait times out and the first one saves.
		var lists atomic.Int32
		var secondListed sync.Once
		gate := make(chan struct{})
		f.accounts.afterList = func() {
			if lists.Add(1) == 1 {
				select {
				case <-gate:
				case <-time.After(750 * time.Millisecond):
				}
				return
			}
			secondListed.Do(func() { close(gate) })
		}

		type outcome struct {
			out [][]byte
			err error
		}
		sessions := []struct {
			flow  service.SessionFlow
			index uint8
		}{{f.first, 2}, {f.second, 0}}
		outcomes := make([]outcome, len(sessions))
		var wg sync.WaitGroup
		for i := range sessions {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				outcomes[i].out, outcomes[i].err = f.createFrame(sessions[i].flow, sessions[i].index, uniqueNameFree)
			}(i)
		}
		wg.Wait()

		successes, failures := 0, 0
		for i, o := range outcomes {
			if o.err != nil {
				t.Fatalf("session %d: character create %q: %v", i, uniqueNameFree, o.err)
			}
			reply := f.decodeCreate(fmt.Sprintf("session %d", i), o.out)
			switch {
			case reply.success:
				successes++
			case reply.failureType == 1:
				failures++
			default:
				t.Errorf("session %d: %+v, want PLAYER_CREATE_SUCCESS or PLAYER_CREATE_FAILURE type 1", i, reply)
			}
		}
		if successes != 1 || failures != 1 {
			t.Errorf("two concurrent creates of %q: %d successes and %d type 1 failures, want exactly 1 and 1", uniqueNameFree, successes, failures)
		}

		holders := 0
		for _, login := range []string{uniqueNameFirstLogin, uniqueNameSecondLogin} {
			for _, character := range f.durable(login).Characters {
				if character.ID != 0 && strings.EqualFold(character.Name, uniqueNameFree) {
					holders++
				}
			}
		}
		if holders != 1 {
			t.Errorf("%d durable characters are named %q across both accounts, want exactly 1", holders, uniqueNameFree)
		}
	})

	t.Run("unreadable_account_list_refuses_the_create_and_writes_nothing", func(t *testing.T) {
		f := newUniqueNameFixture(t)
		f.accounts.listErr = errors.New("injected account list failure")
		filesBefore := f.accountFiles()
		savesBefore := f.accounts.saveCalls.Load()

		reply := f.create(f.second, 0, uniqueNameFree)
		if reply.success || reply.failureType != 0 {
			t.Fatalf("create while the account list is unreadable: %+v, want PLAYER_CREATE_FAILURE type 0", reply)
		}
		f.requireNothingWritten("unreadable account list", filesBefore, savesBefore)
		f.requireSlotEmpty(uniqueNameSecondLogin, 0)

		f.accounts.listErr = nil
		retry := f.create(f.second, 0, uniqueNameFree)
		if !retry.success || retry.index != 0 || retry.name != uniqueNameFree {
			t.Errorf("repeated create once the account list is readable: %+v, want PLAYER_CREATE_SUCCESS in slot 0", retry)
		}
	})
}
