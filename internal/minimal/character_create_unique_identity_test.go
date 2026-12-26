package minimal

import (
	"fmt"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/service"
	"github.com/MikelCalvo/go-metin2-server/internal/session"
)

const (
	identityAlphaLogin = "identity-alpha"
	identityBravoLogin = "identity-bravo"
	identityHighLogin  = "identity-high"

	identityAlphaKey uint32 = 0x0c5f0c01
	identityBravoKey uint32 = 0x0c5f0c02
	identityHighKey  uint32 = 0x0c5f0c03
	identityMkmkKey  uint32 = 0x0c5f0c04

	// identityFirstVID is the vid of the first character ever created,
	// identityMkmkNextID and identityMkmkNextVID follow the stub roster
	// (MkmkWar 1 / 0x01020304, MkmkSura 2 / 0x01020305).
	identityFirstVID    uint32 = 0x01020304
	identityMkmkNextID  uint32 = 3
	identityMkmkNextVID uint32 = 0x01020306
)

// identityListlessAccounts shows only Load and Save of the wrapped store, so
// the runtime cannot list accounts, like a store without a List method.
type identityListlessAccounts struct {
	store accountstore.Store
}

func (s identityListlessAccounts) Load(login string) (accountstore.Account, error) {
	return s.store.Load(login)
}

func (s identityListlessAccounts) Save(account accountstore.Account) error {
	return s.store.Save(account)
}

type identityAccountSeed struct {
	login      string
	key        uint32
	characters []loginticket.Character
}

// identityFixture is the shared file account store and runtime of several
// accounts, each logged in and waiting in SELECT. It reuses the helpers of the
// name-uniqueness fixture.
type identityFixture struct {
	*uniqueNameFixture
	flows map[string]service.SessionFlow
}

// newIdentityFixture seeds the accounts in one file account store and issues
// their login tickets. With listing false the runtime is given a store that
// cannot list accounts.
func newIdentityFixture(t *testing.T, listing bool, seeds ...identityAccountSeed) *identityFixture {
	t.Helper()
	root := t.TempDir()
	accountsDir := filepath.Join(root, "accounts")
	accounts := &uniqueNameAccounts{FileStore: accountstore.NewFileStore(accountsDir)}
	tickets := loginticket.NewFileStore(filepath.Join(root, "tickets"))
	for _, seed := range seeds {
		if err := accounts.FileStore.Save(accountstore.Account{Login: seed.login, Empire: 2, Characters: cloneCharacters(seed.characters)}); err != nil {
			t.Fatalf("seed account %s: %v", seed.login, err)
		}
		if err := tickets.Issue(loginticket.Ticket{Login: seed.login, LoginKey: seed.key, Empire: 2, Characters: cloneCharacters(seed.characters)}); err != nil {
			t.Fatalf("issue login ticket for %s: %v", seed.login, err)
		}
	}
	var store accountstore.Store = accounts
	if !listing {
		store = identityListlessAccounts{store: accounts}
	}
	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, tickets, store)
	if err != nil {
		t.Fatalf("build game session factory: %v", err)
	}
	f := &identityFixture{
		uniqueNameFixture: &uniqueNameFixture{t: t, accountsDir: accountsDir, accounts: accounts},
		flows:             make(map[string]service.SessionFlow, len(seeds)),
	}
	for _, seed := range seeds {
		f.flows[seed.login] = f.login(factory, seed.login, seed.key)
	}
	return f
}

func (f *identityFixture) flow(login string) service.SessionFlow {
	f.t.Helper()
	flow, ok := f.flows[login]
	if !ok {
		f.t.Fatalf("no session for account %s", login)
	}
	return flow
}

// durableIdentity is the id and vid the account file holds in a slot, 0 and 0
// when the slot is empty or missing.
func (f *identityFixture) durableIdentity(login string, index uint8) (uint32, uint32) {
	f.t.Helper()
	account := f.durable(login)
	if int(index) >= len(account.Characters) {
		return 0, 0
	}
	return account.Characters[index].ID, account.Characters[index].VID
}

func (f *identityFixture) requireIdentity(label string, login string, index uint8, wantID uint32, wantVID uint32) {
	f.t.Helper()
	id, vid := f.durableIdentity(login, index)
	if id != wantID || vid != wantVID {
		f.t.Errorf("%s: durable account %s slot %d holds id %d vid %#x, want id %d vid %#x", label, login, index, id, vid, wantID, wantVID)
	}
}

// createOK sends CHARACTER_CREATE for the account and requires success.
func (f *identityFixture) createOK(login string, index uint8, name string) uniqueNameReply {
	f.t.Helper()
	reply := f.create(f.flow(login), index, name)
	if !reply.success || reply.index != index || reply.name != name {
		f.t.Fatalf("create of %q in slot %d of %s: %+v, want PLAYER_CREATE_SUCCESS in that slot", name, index, login, reply)
	}
	return reply
}

// enterGame selects the slot and sends ENTERGAME, returning the first error
// the session answers with.
func (f *identityFixture) enterGame(login string, index uint8) error {
	f.t.Helper()
	flow := f.flow(login)
	if _, err := flow.HandleClientFrame(decodeSingleFrame(f.t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: index}))); err != nil {
		return fmt.Errorf("select slot %d: %w", index, err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(f.t, worldproto.EncodeEnterGame())); err != nil {
		return fmt.Errorf("enter game from slot %d: %w", index, err)
	}
	return nil
}

func (f *identityFixture) requireInGame(login string) {
	f.t.Helper()
	phaseAware, ok := f.flow(login).(interface{ CurrentPhase() session.Phase })
	if !ok {
		f.t.Fatal("session flow does not expose CurrentPhase")
	}
	if got := phaseAware.CurrentPhase(); got != session.PhaseGame {
		f.t.Errorf("session of %s is in phase %q, want %q", login, got, session.PhaseGame)
	}
}

// selectedVID selects the slot and returns the vid of the MAIN_CHARACTER the
// client is sent.
func (f *identityFixture) selectedVID(login string, index uint8) uint32 {
	f.t.Helper()
	out, err := f.flow(login).HandleClientFrame(decodeSingleFrame(f.t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: index})))
	if err != nil {
		f.t.Fatalf("select slot %d of %s: %v", index, login, err)
	}
	for _, raw := range out {
		reply := decodeSingleFrame(f.t, raw)
		if reply.Header != worldproto.HeaderMainCharacter {
			continue
		}
		main, err := worldproto.DecodeMainCharacter(reply)
		if err != nil {
			f.t.Fatalf("decode main character: %v", err)
		}
		return main.VID
	}
	f.t.Fatalf("select slot %d of %s answered no MAIN_CHARACTER", index, login)
	return 0
}

func identityStubSeed() identityAccountSeed {
	return identityAccountSeed{login: StubLogin, key: identityMkmkKey, characters: stubCharacters()}
}

func identityEmptySeed(login string, key uint32) identityAccountSeed {
	return identityAccountSeed{login: login, key: key}
}

// identityHighSeed is an account whose only character, in slot 0, holds an id
// and a vid well above the stub roster.
func identityHighSeed() identityAccountSeed {
	high := stubCharacters()[0]
	high.ID = 9
	high.VID = 0x01020400
	high.Name = "HighWar"
	return identityAccountSeed{login: identityHighLogin, key: identityHighKey, characters: []loginticket.Character{high}}
}

func TestCharacterCreateIdentityExhaustion(t *testing.T) {
	for _, tc := range []struct {
		name string
		id   uint32
		vid  uint32
	}{
		{"id", ^uint32(0), identityFirstVID},
		{"vid", 1, ^uint32(0)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			high := stubCharacters()[0]
			high.ID, high.VID, high.Name = tc.id, tc.vid, "HighWar"
			f := newIdentityFixture(t, true,
				identityAccountSeed{login: identityHighLogin, key: identityHighKey, characters: []loginticket.Character{high}},
				identityEmptySeed(identityBravoLogin, identityBravoKey))
			filesBefore, savesBefore := f.accountFiles(), f.accounts.saveCalls.Load()
			if reply := f.create(f.flow(identityBravoLogin), 0, "FreshWar"); reply.success || reply.failureType != 0 {
				t.Errorf("exhausted %s create: %+v, want PLAYER_CREATE_FAILURE type 0", tc.name, reply)
			}
			f.requireNothingWritten("exhausted "+tc.name, filesBefore, savesBefore)
		})
	}
}

func TestCharacterCreateIdentityIsUniqueAcrossAccounts(t *testing.T) {
	t.Run("first_characters_of_two_empty_accounts_get_distinct_ids_and_vids_and_enter_game_together", func(t *testing.T) {
		f := newIdentityFixture(t, true, identityEmptySeed(identityAlphaLogin, identityAlphaKey), identityEmptySeed(identityBravoLogin, identityBravoKey))

		alpha := f.createOK(identityAlphaLogin, 0, "AlphaWar")
		bravo := f.createOK(identityBravoLogin, 0, "BravoSura")
		if alpha.id == bravo.id {
			t.Errorf("both first characters were given id %d", alpha.id)
		}
		f.requireIdentity("first account", identityAlphaLogin, 0, 1, identityFirstVID)
		f.requireIdentity("second account", identityBravoLogin, 0, 2, identityFirstVID+1)
		f.requireRosterExports("first characters of two empty accounts")

		if err := f.enterGame(identityAlphaLogin, 0); err != nil {
			t.Fatalf("first account: %v", err)
		}
		if err := f.enterGame(identityBravoLogin, 0); err != nil {
			t.Errorf("second account while the first one is in GAME: %v", err)
		}
		f.requireInGame(identityAlphaLogin)
		f.requireInGame(identityBravoLogin)
	})

	t.Run("new_character_gets_an_id_and_vid_above_every_account", func(t *testing.T) {
		f := newIdentityFixture(t, true, identityStubSeed(), identityEmptySeed(identityBravoLogin, identityBravoKey))
		before := f.durable(StubLogin)

		reply := f.createOK(identityBravoLogin, 0, "FreshSura")
		if reply.id != identityMkmkNextID {
			t.Errorf("PLAYER_CREATE_SUCCESS id = %d, want %d (MkmkWar 1 and MkmkSura 2 already exist in another account)", reply.id, identityMkmkNextID)
		}
		f.requireIdentity("new character", identityBravoLogin, 0, identityMkmkNextID, identityMkmkNextVID)
		if vid := f.selectedVID(identityBravoLogin, 0); vid != identityMkmkNextVID {
			t.Errorf("MAIN_CHARACTER vid after selecting the new character = %#x, want %#x", vid, identityMkmkNextVID)
		}
		if after := f.durable(StubLogin); !reflect.DeepEqual(after, before) {
			t.Errorf("creating in another account changed the stub account:\nbefore: %+v\n after: %+v", before, after)
		}
		f.requireRosterExports("character above every account")
	})

	t.Run("highest_identity_of_another_account_wins_over_the_own_roster", func(t *testing.T) {
		f := newIdentityFixture(t, true, identityStubSeed(), identityHighSeed())

		reply := f.createOK(StubLogin, 2, "FreshSura")
		if reply.id != 10 {
			t.Errorf("PLAYER_CREATE_SUCCESS id = %d, want 10 (another account holds id 9)", reply.id)
		}
		f.requireIdentity("slot 2 of the stub account", StubLogin, 2, 10, 0x01020401)
		f.requireRosterExports("identity above the highest of another account")
	})

	t.Run("one_account_still_fills_its_gap_with_the_next_id", func(t *testing.T) {
		f := newIdentityFixture(t, true, identityStubSeed(), identityEmptySeed(identityBravoLogin, identityBravoKey))

		reply := f.createOK(StubLogin, 2, "FreshSura")
		if reply.id != identityMkmkNextID {
			t.Errorf("PLAYER_CREATE_SUCCESS id = %d, want %d", reply.id, identityMkmkNextID)
		}
		f.requireIdentity("gap 2 of the stub account", StubLogin, 2, identityMkmkNextID, identityMkmkNextVID)

		// The other account continues above it.
		f.createOK(identityBravoLogin, 0, "BravoSura")
		f.requireIdentity("first character of the other account", identityBravoLogin, 0, identityMkmkNextID+1, identityMkmkNextVID+1)
		f.requireRosterExports("gap filled, then another account")
	})

	t.Run("slot_freed_by_delete_can_be_created_again", func(t *testing.T) {
		f := newIdentityFixture(t, true, identityStubSeed(), identityEmptySeed(identityBravoLogin, identityBravoKey))
		if !f.deleteSlot(f.flow(StubLogin), 0) {
			t.Fatal("delete of MkmkWar was refused")
		}

		reply := f.createOK(StubLogin, 0, "FreshWar")
		if reply.id == 0 || reply.id == 2 {
			t.Errorf("recreated slot 0 got id %d, which is 0 or the id of MkmkSura", reply.id)
		}
		if id, vid := f.durableIdentity(StubLogin, 0); id != reply.id || vid == 0 || vid == 0x01020305 {
			t.Errorf("durable slot 0 holds id %d vid %#x, want id %d and a vid other than MkmkSura's", id, vid, reply.id)
		}
		f.requireRosterExports("slot freed by delete and created again")
	})

	t.Run("rejected_creates_do_not_consume_an_id_or_a_vid", func(t *testing.T) {
		f := newIdentityFixture(t, true, identityStubSeed(), identityEmptySeed(identityBravoLogin, identityBravoKey))
		filesBefore := f.accountFiles()
		savesBefore := f.accounts.saveCalls.Load()

		// Name held by a character of another account.
		if reply := f.create(f.flow(identityBravoLogin), 0, "mkmkwar"); reply.success || reply.failureType != 1 {
			t.Fatalf("create of a held name: %+v, want PLAYER_CREATE_FAILURE type 1", reply)
		}
		f.requireNothingWritten("duplicate name", filesBefore, savesBefore)

		// Occupied slot.
		if reply := f.create(f.flow(StubLogin), 0, "FreshWar"); reply.success || reply.failureType != 0 {
			t.Fatalf("create in an occupied slot: %+v, want PLAYER_CREATE_FAILURE type 0", reply)
		}
		f.requireNothingWritten("occupied slot", filesBefore, savesBefore)

		// Account list that cannot be read.
		f.accounts.listErr = fmt.Errorf("injected account list failure")
		if reply := f.create(f.flow(identityBravoLogin), 0, "FreshSura"); reply.success || reply.failureType != 0 {
			t.Fatalf("create while the account list is unreadable: %+v, want PLAYER_CREATE_FAILURE type 0", reply)
		}
		f.requireNothingWritten("unreadable account list", filesBefore, savesBefore)
		f.accounts.listErr = nil

		// The next valid create receives what it would have without the rejections.
		reply := f.createOK(identityBravoLogin, 0, "FreshSura")
		if reply.id != identityMkmkNextID {
			t.Errorf("create after three rejected ones got id %d, want %d", reply.id, identityMkmkNextID)
		}
		f.requireIdentity("create after the rejections", identityBravoLogin, 0, identityMkmkNextID, identityMkmkNextVID)
		f.requireRosterExports("create after the rejections")
	})

	t.Run("store_without_list_keeps_the_per_account_allocation", func(t *testing.T) {
		f := newIdentityFixture(t, false, identityStubSeed(), identityEmptySeed(identityBravoLogin, identityBravoKey))

		f.createOK(StubLogin, 2, "FreshSura")
		f.requireIdentity("gap 2 of the stub account", StubLogin, 2, identityMkmkNextID, identityMkmkNextVID)
		// Nothing lists the other account, so its first character starts at 1.
		f.createOK(identityBravoLogin, 0, "BravoSura")
		f.requireIdentity("first character of the other account", identityBravoLogin, 0, 1, identityFirstVID)
	})

	t.Run("two_sessions_creating_at_once_never_share_an_id_or_a_vid", func(t *testing.T) {
		f := newIdentityFixture(t, true, identityEmptySeed(identityAlphaLogin, identityAlphaKey), identityEmptySeed(identityBravoLogin, identityBravoKey))

		// The first List to return waits (bounded) until a second List has
		// read its own snapshot. With the id taken outside the runtime-wide
		// step both sessions read an empty store and are given id 1; with the
		// listing, the id and the save as one step the second session is held
		// back, the wait times out and the first one saves.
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
		logins := []string{identityAlphaLogin, identityBravoLogin}
		names := []string{"AlphaWar", "BravoSura"}
		outcomes := make([]outcome, len(logins))
		var wg sync.WaitGroup
		for i := range logins {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				outcomes[i].out, outcomes[i].err = f.createFrame(f.flow(logins[i]), 0, names[i])
			}(i)
		}
		wg.Wait()

		for i, o := range outcomes {
			if o.err != nil {
				t.Fatalf("session %d: character create %q: %v", i, names[i], o.err)
			}
			if reply := f.decodeCreate(fmt.Sprintf("session %d", i), o.out); !reply.success {
				t.Fatalf("session %d: create of %q: %+v, want PLAYER_CREATE_SUCCESS", i, names[i], reply)
			}
		}
		alphaID, alphaVID := f.durableIdentity(identityAlphaLogin, 0)
		bravoID, bravoVID := f.durableIdentity(identityBravoLogin, 0)
		if alphaID == 0 || bravoID == 0 || alphaID == bravoID {
			t.Errorf("concurrent creates were given ids %d and %d, want two different ids", alphaID, bravoID)
		}
		if alphaVID == 0 || bravoVID == 0 || alphaVID == bravoVID {
			t.Errorf("concurrent creates were given vids %#x and %#x, want two different vids", alphaVID, bravoVID)
		}
		f.requireRosterExports("two concurrent creates")
	})
}
