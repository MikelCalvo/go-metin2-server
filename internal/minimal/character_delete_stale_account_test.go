package minimal

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/queststate"
)

func TestCharacterDeleteStalePreservesCreatedSlot(t *testing.T) {
	f := newStaleCreateFixture(t)
	f.requireCreated(f.sessionA, 2, "FreshSura")
	before := f.durable(StubLogin).Characters[2]
	index, ok := deleteDurableCharacter(t, f.sessionB, 1, deleteDurableCode)
	if !ok || index != 1 {
		t.Fatalf("delete response: index=%d accepted=%v", index, ok)
	}
	f.requireSelectPhase("after deletion", f.sessionB)
	account := f.durable(StubLogin)
	if account.Characters[1].ID != 0 {
		t.Errorf("deleted slot remains populated: %+v", account.Characters[1])
	}
	if len(account.Characters) <= 2 {
		t.Fatalf("created character lost: roster has only %d slots", len(account.Characters))
	}
	if !reflect.DeepEqual(account.Characters[2], before) {
		t.Errorf("created character lost or changed: got %+v want %+v", account.Characters[2], before)
	}
}

func TestCharacterDeleteStaleReplacementKeepsDurableState(t *testing.T) {
	f := newDeleteDurableFixture(t, nil)
	if err := f.accounts.Save(accountstore.Account{Login: StubLogin, Empire: 2, Characters: stubCharacters()}); err != nil {
		t.Fatal(err)
	}
	if err := f.tickets.Issue(loginticket.Ticket{Login: StubLogin, LoginKey: staleCreateSecondKey, Empire: 2, Characters: stubCharacters()}); err != nil {
		t.Fatal(err)
	}
	a := f.login(f.runtime)
	defer closeSessionFlow(t, a)
	helper := &uniqueNameFixture{t: t}
	b := helper.login(f.runtime.SessionFactory(), StubLogin, staleCreateSecondKey)
	if index, ok := deleteDurableCharacter(t, a, 1, deleteDurableCode); !ok || index != 1 {
		t.Fatal("setup delete failed")
	}
	if id := createDeleteDurableCharacter(t, a, 1, "NewSura"); id != 2 {
		t.Fatalf("expected reused id 2, got %d", id)
	}
	f.seed()
	flags := f.loadQuestSnapshot()
	flags.Flags = append(flags.Flags, queststate.Flag{Character: "NewSura", QuestRef: "quest:first_steps", Name: "step", Value: 3})
	if err := queststate.NewFileStore(f.questPath).Save(flags); err != nil {
		t.Fatal(err)
	}
	oldState, newState := f.capture(StubLogin, 2, "MkmkSura"), f.capture(StubLogin, 2, "NewSura")
	if !oldState.hasQuest || !newState.hasQuest || !newState.hasSafebox || len(newState.mallCells) == 0 {
		t.Fatal("seed state missing")
	}
	accountBefore, err := f.accounts.Load(StubLogin)
	if err != nil {
		t.Fatal(err)
	}
	bytesBefore := f.stateBytes()
	if _, ok := deleteDurableCharacter(t, b, 1, deleteDurableCode); ok {
		t.Fatal("stale delete accepted replacement")
	}
	assertDeleteDurableBytesEqual(t, bytesBefore, f.stateBytes(), "rejected replacement")
	after, err := f.accounts.Load(StubLogin)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(after, accountBefore) {
		t.Fatal("stale delete changed account")
	}
	if !reflect.DeepEqual(oldState, f.capture(StubLogin, 2, "MkmkSura")) || !reflect.DeepEqual(newState, f.capture(StubLogin, 2, "NewSura")) {
		t.Fatal("stale delete changed durable states")
	}
	(&staleCreateFixture{uniqueNameFixture: helper}).requireSelectPhase("rejected replacement", b)
}

func TestCharacterDeleteStaleRejectsEmptyAndLoadFailure(t *testing.T) {
	for _, scenario := range []string{"empty_current", "unreadable", "empty_seen"} {
		t.Run(scenario, func(t *testing.T) {
			f := newStaleCreateFixture(t)
			index := uint8(1)
			if scenario == "empty_current" {
				if _, ok := deleteDurableCharacter(t, f.sessionA, index, deleteDurableCode); !ok {
					t.Fatal("setup delete failed")
				}
			}
			if scenario == "empty_seen" {
				index = 2
				f.requireCreated(f.sessionA, 2, "FreshSura")
			}
			before, files, saves := f.durable(StubLogin), f.accountFiles(), f.accounts.saveCalls.Load()
			if scenario == "unreadable" {
				f.store.loadErr = errors.New("injected load failure")
			}
			if _, ok := deleteDurableCharacter(t, f.sessionB, index, deleteDurableCode); ok {
				t.Fatal("invalid stale delete accepted")
			}
			f.requireNothingWritten(scenario, files, saves)
			f.store.loadErr = nil
			if !reflect.DeepEqual(before, f.durable(StubLogin)) {
				t.Fatal("rejected delete changed account")
			}
			f.requireSelectPhase(scenario, f.sessionB)
		})
	}
}

func TestCharacterDeleteCreateInterleavingSerialized(t *testing.T) {
	f := newStaleCreateFixture(t)
	entered, release := make(chan struct{}), make(chan struct{})
	f.accounts.afterList = func() { close(entered); <-release }
	type response struct {
		frames [][]byte
		err    error
	}
	created, deleted := make(chan response, 1), make(chan response, 1)
	go func() { out, err := f.createFrame(f.sessionA, 2, "FreshSura"); created <- response{out, err} }()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("create did not reach list")
	}
	raw, err := worldproto.EncodeCharacterDelete(worldproto.CharacterDeletePacket{Index: 1, PrivateCode: deleteDurableCode})
	if err != nil {
		close(release)
		t.Fatal(err)
	}
	frame := decodeSingleFrame(t, raw)
	started := make(chan struct{})
	go func() { close(started); out, err := f.sessionB.HandleClientFrame(frame); deleted <- response{out, err} }()
	<-started
	select {
	case result := <-deleted:
		close(release)
		t.Fatalf("delete crossed blocked create: %+v", result)
	case <-time.After(250 * time.Millisecond):
	}
	close(release)
	result := <-created
	if result.err != nil || !f.decodeCreate("interleaved create", result.frames).success {
		t.Fatalf("create failed: %+v", result)
	}
	result = <-deleted
	if result.err != nil || len(result.frames) != 1 {
		t.Fatalf("delete failed: %+v", result)
	}
	reply, err := worldproto.DecodePlayerDeleteSuccess(decodeSingleFrame(t, result.frames[0]))
	if err != nil || reply.Index != 1 {
		t.Fatalf("unexpected delete response: %+v %v", reply, err)
	}
	f.requireSelectPhase("create", f.sessionA)
	f.requireSelectPhase("delete", f.sessionB)
	f.requireSlot("interleaved create", 2, "FreshSura", 3)
	f.requireSlot("interleaved delete", 1, "", 0)
}
