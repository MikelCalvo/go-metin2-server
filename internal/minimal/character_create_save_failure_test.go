package minimal

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	loginproto "github.com/MikelCalvo/go-metin2-server/internal/proto/login"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/service"
	"github.com/MikelCalvo/go-metin2-server/internal/worldentry"
)

const (
	createSaveFailureLoginKey uint32 = 0x0c5f0a11
	createSaveFailureSlot     uint8  = 2
	createSaveFailureName            = "FreshSura"
	createSaveFailureNewID    uint32 = 3
)

// createSaveFailureAccounts fails the next failSaves Save calls and counts
// every Save; Load always reaches the real file store.
type createSaveFailureAccounts struct {
	accountstore.Store
	failSaves int
	saveCalls int
}

func (s *createSaveFailureAccounts) Save(account accountstore.Account) error {
	s.saveCalls++
	if s.failSaves > 0 {
		s.failSaves--
		return errors.New("injected account save failure")
	}
	return s.Store.Save(account)
}

// createSaveFailureReply is the decoded answer to one CHARACTER_CREATE.
type createSaveFailureReply struct {
	success     bool
	failureType uint8
	index       uint8
	id          uint32
	name        string
}

type createSaveFailureFixture struct {
	t           *testing.T
	accountsDir string
	accounts    *createSaveFailureAccounts
	flow        service.SessionFlow
}

// newCreateSaveFailureFixture logs the stub account in over a file account
// store. Save calls are healthy until the test arms a failure.
func newCreateSaveFailureFixture(t *testing.T) *createSaveFailureFixture {
	t.Helper()
	root := t.TempDir()
	accountsDir := filepath.Join(root, "accounts")
	accounts := &createSaveFailureAccounts{Store: accountstore.NewFileStore(accountsDir)}
	tickets := loginticket.NewFileStore(filepath.Join(root, "tickets"))
	if err := tickets.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: createSaveFailureLoginKey, Empire: 2, Characters: stubCharacters()}); err != nil {
		t.Fatalf("issue login ticket: %v", err)
	}
	factory, err := newGameSessionFactoryWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, tickets, accounts)
	if err != nil {
		t.Fatalf("build game session factory: %v", err)
	}
	flow := factory()
	t.Cleanup(func() { closeSessionFlow(t, flow) })
	_ = mustCompleteSecureHandshake(t, flow)
	loginRaw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: createSaveFailureLoginKey})
	if err != nil {
		t.Fatalf("encode login2: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, loginRaw)); err != nil {
		t.Fatalf("login: %v", err)
	}
	return &createSaveFailureFixture{t: t, accountsDir: accountsDir, accounts: accounts, flow: flow}
}

// create sends CHARACTER_CREATE and decodes PLAYER_CREATE_SUCCESS or
// PLAYER_CREATE_FAILURE.
func (f *createSaveFailureFixture) create(index uint8, name string, race uint16) createSaveFailureReply {
	f.t.Helper()
	raw, err := worldproto.EncodeCharacterCreate(worldproto.CharacterCreatePacket{Index: index, Name: name, RaceNum: race, Shape: 1})
	if err != nil {
		f.t.Fatalf("encode character create: %v", err)
	}
	out, err := f.flow.HandleClientFrame(decodeSingleFrame(f.t, raw))
	if err != nil {
		f.t.Fatalf("character create %q in slot %d: %v", name, index, err)
	}
	if len(out) != 1 {
		f.t.Fatalf("character create %q in slot %d: got %d reply frames, want 1", name, index, len(out))
	}
	reply := decodeSingleFrame(f.t, out[0])
	if reply.Header == worldproto.HeaderPlayerCreateFailure {
		failure, err := worldproto.DecodePlayerCreateFailure(reply)
		if err != nil {
			f.t.Fatalf("decode player create failure: %v", err)
		}
		return createSaveFailureReply{failureType: failure.Type}
	}
	created, err := worldproto.DecodePlayerCreateSuccess(reply)
	if err != nil {
		f.t.Fatalf("decode player create success: %v", err)
	}
	return createSaveFailureReply{success: true, index: created.Index, id: created.Player.ID, name: created.Player.Name}
}

// selectAccepted sends CHARACTER_SELECT and reports whether the server took it.
func (f *createSaveFailureFixture) selectAccepted(index uint8) bool {
	f.t.Helper()
	_, err := f.flow.HandleClientFrame(decodeSingleFrame(f.t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: index})))
	if err == nil {
		return true
	}
	if !errors.Is(err, worldentry.ErrCharacterSelectRejected) {
		f.t.Fatalf("select slot %d: unexpected error %v", index, err)
	}
	return false
}

// durableAccount reads the account back through a store that only knows the
// account directory, so nothing the session holds in memory can leak in.
func (f *createSaveFailureFixture) durableAccount() accountstore.Account {
	f.t.Helper()
	account, err := accountstore.NewFileStore(f.accountsDir).Load(StubLogin)
	if err != nil {
		f.t.Fatalf("reload account from file: %v", err)
	}
	return account
}

func (f *createSaveFailureFixture) failNextSave() {
	f.accounts.failSaves = 1
}

func characterIDAt(account accountstore.Account, index uint8) uint32 {
	if int(index) >= len(account.Characters) {
		return 0
	}
	return account.Characters[index].ID
}

func countCharacterName(account accountstore.Account, name string) int {
	count := 0
	for _, character := range account.Characters {
		if character.ID != 0 && strings.EqualFold(character.Name, name) {
			count++
		}
	}
	return count
}

// createFailsOnSave arms one failing Save and proves the create is answered
// with PLAYER_CREATE_FAILURE type 0.
func (f *createSaveFailureFixture) createFailsOnSave() {
	f.t.Helper()
	f.failNextSave()
	reply := f.create(createSaveFailureSlot, createSaveFailureName, 2)
	if reply.success || reply.failureType != 0 {
		f.t.Fatalf("create with a failing account save: %+v, want PLAYER_CREATE_FAILURE type 0", reply)
	}
	if f.accounts.failSaves != 0 {
		f.t.Fatalf("scenario precondition: the create never reached the account store")
	}
}

func TestCharacterCreateSaveFailureLeavesSlotEmptyAndSessionUnchanged(t *testing.T) {
	t.Run("select_of_the_failed_slot_is_rejected_and_another_slot_leaves_it_empty", func(t *testing.T) {
		f := newCreateSaveFailureFixture(t)
		f.createFailsOnSave()

		if f.selectAccepted(createSaveFailureSlot) {
			t.Fatalf("CHARACTER_SELECT of slot %d was accepted although its create failed to save", createSaveFailureSlot)
		}

		other := f.create(3, "OtherSura", 2)
		if !other.success || other.index != 3 || other.name != "OtherSura" {
			t.Fatalf("create of another name in slot 3: %+v, want PLAYER_CREATE_SUCCESS", other)
		}
		if other.id != createSaveFailureNewID {
			t.Errorf("create in slot 3 got character id %d, want %d (the failed create must not consume an id)", other.id, createSaveFailureNewID)
		}
		durable := f.durableAccount()
		if id := characterIDAt(durable, createSaveFailureSlot); id != 0 {
			t.Errorf("durable slot %d holds character id %d after a failed create and a later save, want it empty (id 0)", createSaveFailureSlot, id)
		}
		if got := countCharacterName(durable, createSaveFailureName); got != 0 {
			t.Errorf("durable account stores %q %d times, want 0", createSaveFailureName, got)
		}
		if durable.Characters[3].Name != "OtherSura" {
			t.Errorf("durable slot 3 = %+v, want OtherSura", durable.Characters[3])
		}
	})

	t.Run("next_save_does_not_persist_the_failed_character", func(t *testing.T) {
		f := newCreateSaveFailureFixture(t)
		f.createFailsOnSave()

		if other := f.create(3, "OtherSura", 2); !other.success {
			t.Fatalf("create of another name in slot 3: %+v, want PLAYER_CREATE_SUCCESS", other)
		}
		durable := f.durableAccount()
		if id := characterIDAt(durable, createSaveFailureSlot); id != 0 {
			t.Errorf("the next save persisted the failed character: slot %d holds id %d, want 0", createSaveFailureSlot, id)
		}
		if got := countCharacterName(durable, createSaveFailureName); got != 0 {
			t.Errorf("durable account stores %q %d times after the next save, want 0", createSaveFailureName, got)
		}
	})

	t.Run("repeating_the_same_create_with_a_healthy_store_succeeds_once", func(t *testing.T) {
		f := newCreateSaveFailureFixture(t)
		f.createFailsOnSave()
		if id := characterIDAt(f.durableAccount(), createSaveFailureSlot); id != 0 {
			t.Fatalf("scenario precondition: durable slot %d holds id %d right after the failed save", createSaveFailureSlot, id)
		}

		retry := f.create(createSaveFailureSlot, createSaveFailureName, 2)
		if !retry.success {
			t.Fatalf("repeated create with a healthy store: PLAYER_CREATE_FAILURE type %d, want PLAYER_CREATE_SUCCESS", retry.failureType)
		}
		if retry.index != createSaveFailureSlot || retry.name != createSaveFailureName || retry.id != createSaveFailureNewID {
			t.Errorf("repeated create = %+v, want slot %d name %q id %d", retry, createSaveFailureSlot, createSaveFailureName, createSaveFailureNewID)
		}

		durable := f.durableAccount()
		if got := countCharacterName(durable, createSaveFailureName); got != 1 {
			t.Errorf("durable account stores %q %d times, want exactly 1", createSaveFailureName, got)
		}
		if len(durable.Characters) <= int(createSaveFailureSlot) {
			t.Fatalf("durable account has %d slots, want slot %d", len(durable.Characters), createSaveFailureSlot)
		}
		if got := durable.Characters[createSaveFailureSlot]; got.ID != createSaveFailureNewID || got.Name != createSaveFailureName {
			t.Errorf("durable slot %d = id %d name %q, want id %d name %q", createSaveFailureSlot, got.ID, got.Name, createSaveFailureNewID, createSaveFailureName)
		}
		inner, err := f.accounts.Store.Load(StubLogin)
		if err != nil {
			t.Fatalf("load account through the live store: %v", err)
		}
		if !reflect.DeepEqual(inner.Characters, durable.Characters) {
			t.Errorf("live store and reloaded account differ:\nlive:   %+v\nreload: %+v", inner.Characters, durable.Characters)
		}
	})
}

func TestCharacterCreateValidationRejectionsKeepFailureTypeAndSaveNothing(t *testing.T) {
	for _, tc := range []struct {
		name        string
		index       uint8
		charName    string
		race        uint16
		failureType uint8
	}{
		{name: "occupied_slot", index: 0, charName: "OtherSura", race: 2, failureType: 0},
		{name: "duplicate_name", index: createSaveFailureSlot, charName: "MkmkWar", race: 2, failureType: 1},
		{name: "invalid_race", index: createSaveFailureSlot, charName: createSaveFailureName, race: 8, failureType: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCreateSaveFailureFixture(t)
			before := f.durableAccount()
			savesBefore := f.accounts.saveCalls

			reply := f.create(tc.index, tc.charName, tc.race)
			if reply.success || reply.failureType != tc.failureType {
				t.Fatalf("create = %+v, want PLAYER_CREATE_FAILURE type %d", reply, tc.failureType)
			}
			if f.accounts.saveCalls != savesBefore {
				t.Errorf("rejected create called the account store %d times, want 0", f.accounts.saveCalls-savesBefore)
			}
			if after := f.durableAccount(); !reflect.DeepEqual(before, after) {
				t.Errorf("rejected create changed the durable account:\nbefore: %+v\n after: %+v", before, after)
			}

			// The session roster is unchanged: a valid create still gets the
			// first free id in the same free slot.
			next := f.create(createSaveFailureSlot, createSaveFailureName, 2)
			if !next.success || next.id != createSaveFailureNewID {
				t.Errorf("valid create after the rejection = %+v, want PLAYER_CREATE_SUCCESS with id %d", next, createSaveFailureNewID)
			}
		})
	}
}
