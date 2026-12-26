package minimal

import (
	"errors"
	"fmt"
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
	"github.com/MikelCalvo/go-metin2-server/internal/service"
	"github.com/MikelCalvo/go-metin2-server/internal/session"
)

const (
	staleCreateFirstKey  uint32 = 0x0c5f0d01
	staleCreateSecondKey uint32 = 0x0c5f0d02
	staleCreateOtherKey  uint32 = 0x0c5f0d03

	// The stub account holds MkmkWar (slot 0, id 1) and MkmkSura (slot 1, id 2),
	// so slots 2 and 3 are free and the next identities are id 3 / 4 and vid
	// 0x01020306 / 0x01020307.
	staleCreateFirstSlot  uint8 = 2
	staleCreateSecondSlot uint8 = 3

	staleCreateName      = "FreshSura"
	staleCreateOtherName = "StaleWar"

	staleCreateFirstID  uint32 = 3
	staleCreateSecondID uint32 = 4
	staleCreateFirstVID uint32 = 0x01020306
)

// staleCreateAccounts is the one shared file account store of every session.
// On top of the counting and listing hooks of uniqueNameAccounts it can fail
// Load (the call that revalidates the current roster) and the next Save calls.
type staleCreateAccounts struct {
	*uniqueNameAccounts
	loadErr   error
	failSaves int
}

func (s *staleCreateAccounts) Load(login string) (accountstore.Account, error) {
	if s.loadErr != nil {
		return accountstore.Account{}, s.loadErr
	}
	return s.uniqueNameAccounts.Load(login)
}

func (s *staleCreateAccounts) Save(account accountstore.Account) error {
	if s.failSaves > 0 {
		s.failSaves--
		s.uniqueNameAccounts.saveCalls.Add(1)
		return errors.New("injected account save failure")
	}
	return s.uniqueNameAccounts.Save(account)
}

// staleCreateFixture logs two sessions of the stub account and one session of
// another account in before anything is created, so every session holds the
// roster of the time it logged in and waits in SELECT.
type staleCreateFixture struct {
	*uniqueNameFixture
	store    *staleCreateAccounts
	sessionA service.SessionFlow
	sessionB service.SessionFlow
	other    service.SessionFlow
}

func newStaleCreateFixture(t *testing.T) *staleCreateFixture {
	t.Helper()
	root := t.TempDir()
	accountsDir := filepath.Join(root, "accounts")
	store := &staleCreateAccounts{uniqueNameAccounts: &uniqueNameAccounts{FileStore: accountstore.NewFileStore(accountsDir)}}
	if err := store.uniqueNameAccounts.FileStore.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: stubCharacters()}); err != nil {
		t.Fatalf("seed stub account: %v", err)
	}
	if err := store.uniqueNameAccounts.FileStore.Save(accountstore.Account{Login: uniqueNameSecondLogin, Empire: 2}); err != nil {
		t.Fatalf("seed second account: %v", err)
	}
	tickets := loginticket.NewFileStore(filepath.Join(root, "tickets"))
	for _, ticket := range []loginticket.Ticket{
		{Login: StubLogin, LoginKey: staleCreateFirstKey, Empire: 2, Characters: stubCharacters()},
		{Login: StubLogin, LoginKey: staleCreateSecondKey, Empire: 2, Characters: stubCharacters()},
		{Login: uniqueNameSecondLogin, LoginKey: staleCreateOtherKey, Empire: 2},
	} {
		if err := tickets.Issue(ticket); err != nil {
			t.Fatalf("issue login ticket %#x: %v", ticket.LoginKey, err)
		}
	}
	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, tickets, store)
	if err != nil {
		t.Fatalf("build game session factory: %v", err)
	}
	f := &staleCreateFixture{
		uniqueNameFixture: &uniqueNameFixture{t: t, accountsDir: accountsDir, accounts: store.uniqueNameAccounts},
		store:             store,
	}
	f.sessionA = f.login(factory, StubLogin, staleCreateFirstKey)
	f.sessionB = f.login(factory, StubLogin, staleCreateSecondKey)
	f.other = f.login(factory, uniqueNameSecondLogin, staleCreateOtherKey)
	for label, flow := range map[string]service.SessionFlow{"first": f.sessionA, "second": f.sessionB, "other": f.other} {
		f.requireSelectPhase(label+" session after login", flow)
	}
	return f
}

func (f *staleCreateFixture) requireSelectPhase(label string, flow service.SessionFlow) {
	f.t.Helper()
	phaseAware, ok := flow.(interface{ CurrentPhase() session.Phase })
	if !ok {
		f.t.Fatal("session flow does not expose CurrentPhase")
	}
	if got := phaseAware.CurrentPhase(); got != session.PhaseSelect {
		f.t.Errorf("%s: session is in phase %q, want %q", label, got, session.PhaseSelect)
	}
}

// requireSlot checks the durable character of a slot of the stub account.
func (f *staleCreateFixture) requireSlot(label string, index uint8, wantName string, wantID uint32) {
	f.t.Helper()
	account := f.durable(StubLogin)
	if int(index) >= len(account.Characters) {
		if wantID != 0 {
			f.t.Errorf("%s: durable slot %d is missing, want %q id %d", label, index, wantName, wantID)
		}
		return
	}
	got := account.Characters[index]
	if got.ID != wantID || got.Name != wantName {
		f.t.Errorf("%s: durable slot %d holds %q id %d, want %q id %d", label, index, got.Name, got.ID, wantName, wantID)
	}
}

// requireStubRosterIntact checks that the two seeded characters are untouched.
func (f *staleCreateFixture) requireStubRosterIntact(label string) {
	f.t.Helper()
	f.requireSlot(label, 0, "MkmkWar", 1)
	f.requireSlot(label, 1, "MkmkSura", 2)
}

// requireDistinctIdentities checks that no two characters of the stub account
// share an id or a vid.
func (f *staleCreateFixture) requireDistinctIdentities(label string) {
	f.t.Helper()
	ids, vids := map[uint32]string{}, map[uint32]string{}
	for _, character := range f.durable(StubLogin).Characters {
		if character.ID == 0 {
			continue
		}
		if other, dup := ids[character.ID]; dup {
			f.t.Errorf("%s: %q and %q share id %d", label, other, character.Name, character.ID)
		}
		if other, dup := vids[character.VID]; dup {
			f.t.Errorf("%s: %q and %q share vid %#x", label, other, character.Name, character.VID)
		}
		ids[character.ID], vids[character.VID] = character.Name, character.Name
	}
}

func (f *staleCreateFixture) requireCreated(flow service.SessionFlow, index uint8, name string) uniqueNameReply {
	f.t.Helper()
	reply := f.create(flow, index, name)
	if !reply.success || reply.index != index || reply.name != name {
		f.t.Fatalf("create of %q in slot %d: %+v, want PLAYER_CREATE_SUCCESS in that slot", name, index, reply)
	}
	return reply
}

func (f *staleCreateFixture) requireRefused(label string, flow service.SessionFlow, index uint8, name string, wantType uint8) {
	f.t.Helper()
	reply := f.create(flow, index, name)
	if reply.success || reply.failureType != wantType {
		f.t.Fatalf("%s: create of %q in slot %d: %+v, want PLAYER_CREATE_FAILURE type %d", label, name, index, reply, wantType)
	}
}

func TestCharacterCreateSameAccountStaleSessions(t *testing.T) {
	t.Run("stale_session_cannot_repeat_a_name_in_another_slot_nor_erase_the_first_create", func(t *testing.T) {
		f := newStaleCreateFixture(t)
		f.requireCreated(f.sessionA, staleCreateFirstSlot, staleCreateName)
		durableBefore := f.durable(StubLogin)

		// The second session loaded its roster before FreshSura existed, so
		// from its own point of view FreshSura is free in slot 3.
		for _, name := range []string{staleCreateName, "freshsura", "FRESHSURA"} {
			filesBefore, savesBefore := f.accountFiles(), f.accounts.saveCalls.Load()
			f.requireRefused("stale session", f.sessionB, staleCreateSecondSlot, name, 1)
			f.requireNothingWritten(name, filesBefore, savesBefore)
			f.requireSelectPhase("stale session after the refused create of "+name, f.sessionB)
		}

		if after := f.durable(StubLogin); !reflect.DeepEqual(durableBefore, after) {
			t.Errorf("the refused creates changed the durable account:\nbefore: %+v\n after: %+v", durableBefore, after)
		}
		f.requireStubRosterIntact("after the refused creates")
		f.requireSlot("first create after the refused creates", staleCreateFirstSlot, staleCreateName, staleCreateFirstID)
		f.requireSlot("slot left empty by the refused creates", staleCreateSecondSlot, "", 0)
		f.requireRosterExports("stale duplicate name")
		if holders := staleCreateNameHolders(f.durable(StubLogin), staleCreateName); holders != 1 {
			t.Errorf("%d durable characters are named %q, want exactly 1", holders, staleCreateName)
		}
		if f.selectAccepted(f.sessionB, staleCreateSecondSlot) {
			t.Errorf("CHARACTER_SELECT of slot %d was accepted after its create was refused", staleCreateSecondSlot)
		}
	})

	t.Run("stale_sessions_creating_distinct_names_in_distinct_free_slots_keep_both_characters", func(t *testing.T) {
		f := newStaleCreateFixture(t)
		first := f.requireCreated(f.sessionA, staleCreateFirstSlot, staleCreateName)
		second := f.requireCreated(f.sessionB, staleCreateSecondSlot, staleCreateOtherName)
		if first.id == second.id {
			t.Errorf("both creates were given id %d", first.id)
		}

		// Read back through a store that only knows the account directory.
		f.requireStubRosterIntact("after both creates")
		f.requireSlot("first create", staleCreateFirstSlot, staleCreateName, staleCreateFirstID)
		f.requireSlot("second create", staleCreateSecondSlot, staleCreateOtherName, staleCreateSecondID)
		f.requireDistinctIdentities("after both creates")
		f.requireRosterExports("two stale sessions creating distinct names")
		if got := f.durable(StubLogin).Characters[staleCreateFirstSlot].VID; got != staleCreateFirstVID {
			t.Errorf("first create vid = %#x, want %#x", got, staleCreateFirstVID)
		}
		f.requireSelectPhase("second session after its create", f.sessionB)

		// The creating session adopts the current roster, so the character
		// the other session created is selectable from it too.
		if !f.selectAccepted(f.sessionB, staleCreateFirstSlot) {
			t.Errorf("CHARACTER_SELECT of slot %d was refused in the session that created the other character", staleCreateFirstSlot)
		}
	})

	t.Run("stale_session_cannot_overwrite_an_occupied_slot", func(t *testing.T) {
		f := newStaleCreateFixture(t)
		f.requireCreated(f.sessionA, staleCreateFirstSlot, staleCreateName)
		durableBefore := f.durable(StubLogin)
		filesBefore, savesBefore := f.accountFiles(), f.accounts.saveCalls.Load()

		// The second session still sees slot 2 as empty.
		f.requireRefused("occupied slot", f.sessionB, staleCreateFirstSlot, staleCreateOtherName, 0)
		f.requireNothingWritten("occupied slot", filesBefore, savesBefore)
		if after := f.durable(StubLogin); !reflect.DeepEqual(durableBefore, after) {
			t.Errorf("the refused create changed the durable account:\nbefore: %+v\n after: %+v", durableBefore, after)
		}
		f.requireSlot("occupied slot", staleCreateFirstSlot, staleCreateName, staleCreateFirstID)
		f.requireSelectPhase("stale session after the occupied slot", f.sessionB)

		// The refusal consumed no identity: the next valid create gets id 4.
		f.requireCreated(f.sessionB, staleCreateSecondSlot, staleCreateOtherName)
		f.requireSlot("create after the refusal", staleCreateSecondSlot, staleCreateOtherName, staleCreateSecondID)
		f.requireSlot("first create after the refusal", staleCreateFirstSlot, staleCreateName, staleCreateFirstID)
		f.requireDistinctIdentities("after the refusal")
	})

	t.Run("concurrent_stale_creates_are_serialized_and_never_overwrite_each_other", func(t *testing.T) {
		for _, tc := range []struct {
			name        string
			firstName   string
			secondName  string
			wantSuccess int
		}{
			{"distinct_names_both_succeed", staleCreateName, staleCreateOtherName, 2},
			{"same_name_exactly_one_succeeds", staleCreateName, "freshsura", 1},
		} {
			t.Run(tc.name, func(t *testing.T) {
				f := newStaleCreateFixture(t)

				// The first List to return waits (bounded) until a second
				// List has read a snapshot, so an unserialised create would
				// let both sessions work on the same stale view.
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
				requests := []struct {
					flow  service.SessionFlow
					index uint8
					name  string
				}{
					{f.sessionA, staleCreateFirstSlot, tc.firstName},
					{f.sessionB, staleCreateSecondSlot, tc.secondName},
				}
				outcomes := make([]outcome, len(requests))
				var wg sync.WaitGroup
				for i := range requests {
					wg.Add(1)
					go func(i int) {
						defer wg.Done()
						outcomes[i].out, outcomes[i].err = f.createFrame(requests[i].flow, requests[i].index, requests[i].name)
					}(i)
				}
				wg.Wait()

				successes := 0
				for i, o := range outcomes {
					if o.err != nil {
						t.Fatalf("session %d: character create %q: %v", i, requests[i].name, o.err)
					}
					reply := f.decodeCreate(fmt.Sprintf("session %d", i), o.out)
					switch {
					case reply.success:
						successes++
					case tc.wantSuccess == 1 && reply.failureType == 1:
					default:
						t.Errorf("session %d: %+v, want PLAYER_CREATE_SUCCESS or the expected type 1 refusal", i, reply)
					}
				}
				if successes != tc.wantSuccess {
					t.Errorf("%d creates succeeded, want %d", successes, tc.wantSuccess)
				}

				created := 0
				for _, character := range f.durable(StubLogin).Characters[staleCreateFirstSlot:] {
					if character.ID != 0 {
						created++
					}
				}
				if created != tc.wantSuccess {
					t.Errorf("%d durable characters in slots 2 and 3, want %d", created, tc.wantSuccess)
				}
				f.requireStubRosterIntact("after the concurrent creates")
				f.requireDistinctIdentities("after the concurrent creates")
				f.requireRosterExports("concurrent stale creates")
			})
		}
	})

	t.Run("single_session_creates_in_two_free_slots_keep_both_characters", func(t *testing.T) {
		f := newStaleCreateFixture(t)
		f.requireCreated(f.sessionA, staleCreateFirstSlot, staleCreateName)
		f.requireCreated(f.sessionA, staleCreateSecondSlot, staleCreateOtherName)
		f.requireStubRosterIntact("single session")
		f.requireSlot("single session first create", staleCreateFirstSlot, staleCreateName, staleCreateFirstID)
		f.requireSlot("single session second create", staleCreateSecondSlot, staleCreateOtherName, staleCreateSecondID)
		f.requireDistinctIdentities("single session")
		f.requireRosterExports("single session")

		filesBefore, savesBefore := f.accountFiles(), f.accounts.saveCalls.Load()
		f.requireRefused("single session duplicate", f.sessionA, staleCreateFirstSlot, "staleWAR", 1)
		f.requireNothingWritten("single session duplicate", filesBefore, savesBefore)
	})

	t.Run("stale_session_still_cannot_take_a_name_held_by_another_account", func(t *testing.T) {
		f := newStaleCreateFixture(t)
		f.requireCreated(f.other, 0, "OtherWar")
		filesBefore, savesBefore := f.accountFiles(), f.accounts.saveCalls.Load()
		f.requireRefused("name of another account", f.sessionA, staleCreateFirstSlot, "otherwar", 1)
		f.requireNothingWritten("name of another account", filesBefore, savesBefore)
		f.requireSlot("name of another account", staleCreateFirstSlot, "", 0)
		f.requireSelectPhase("session after the refused create", f.sessionA)

		f.requireCreated(f.sessionA, staleCreateFirstSlot, staleCreateName)
		f.requireDistinctIdentities("across accounts")
	})

	t.Run("current_account_that_cannot_be_loaded_refuses_the_create_and_writes_nothing", func(t *testing.T) {
		f := newStaleCreateFixture(t)
		f.requireCreated(f.sessionA, staleCreateFirstSlot, staleCreateName)
		durableBefore := f.durable(StubLogin)
		filesBefore, savesBefore := f.accountFiles(), f.accounts.saveCalls.Load()

		f.store.loadErr = errors.New("injected account load failure")
		f.requireRefused("unreadable account", f.sessionB, staleCreateSecondSlot, staleCreateOtherName, 0)
		f.requireNothingWritten("unreadable account", filesBefore, savesBefore)
		f.requireSelectPhase("session with an unreadable account", f.sessionB)

		f.store.loadErr = nil
		if after := f.durable(StubLogin); !reflect.DeepEqual(durableBefore, after) {
			t.Errorf("the refused create changed the durable account:\nbefore: %+v\n after: %+v", durableBefore, after)
		}
		f.requireCreated(f.sessionB, staleCreateSecondSlot, staleCreateOtherName)
		f.requireSlot("retry once the account loads", staleCreateSecondSlot, staleCreateOtherName, staleCreateSecondID)
		f.requireSlot("first create after the retry", staleCreateFirstSlot, staleCreateName, staleCreateFirstID)
	})

	t.Run("failed_save_refuses_the_create_and_keeps_the_durable_roster", func(t *testing.T) {
		f := newStaleCreateFixture(t)
		f.requireCreated(f.sessionA, staleCreateFirstSlot, staleCreateName)
		durableBefore := f.durable(StubLogin)
		filesBefore := f.accountFiles()

		f.store.failSaves = 1
		f.requireRefused("failed save", f.sessionB, staleCreateSecondSlot, staleCreateOtherName, 0)
		if after := f.accountFiles(); !reflect.DeepEqual(filesBefore, after) {
			t.Errorf("the create whose save failed wrote or changed an account file")
		}
		if after := f.durable(StubLogin); !reflect.DeepEqual(durableBefore, after) {
			t.Errorf("the create whose save failed changed the durable account:\nbefore: %+v\n after: %+v", durableBefore, after)
		}
		f.requireSelectPhase("session after the failed save", f.sessionB)
		if f.selectAccepted(f.sessionB, staleCreateSecondSlot) {
			t.Errorf("CHARACTER_SELECT of slot %d was accepted after its save failed", staleCreateSecondSlot)
		}

		f.requireCreated(f.sessionB, staleCreateSecondSlot, staleCreateOtherName)
		f.requireSlot("retry once the store works", staleCreateSecondSlot, staleCreateOtherName, staleCreateSecondID)
		f.requireSlot("first create after the retry", staleCreateFirstSlot, staleCreateName, staleCreateFirstID)
		f.requireDistinctIdentities("after the retry")
	})
}

// staleCreateNameHolders is a small guard for the helpers above: it counts the
// durable characters of the stub account that carry name, ignoring case.
func staleCreateNameHolders(account accountstore.Account, name string) int {
	holders := 0
	for _, character := range account.Characters {
		if character.ID != 0 && strings.EqualFold(character.Name, name) {
			holders++
		}
	}
	return holders
}
