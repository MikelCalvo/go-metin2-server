package minimal

import (
	"path/filepath"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	itemcatalog "github.com/MikelCalvo/go-metin2-server/internal/itemstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	loginproto "github.com/MikelCalvo/go-metin2-server/internal/proto/login"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/safeboxstore"
	"github.com/MikelCalvo/go-metin2-server/internal/service"
)

// enterGameAsCharacter logs in with the shared account ticket and selects the
// character at index, so two characters of one account can play in successive
// sessions.
func enterGameAsCharacter(t *testing.T, factory service.SessionFactory, login string, loginKey uint32, index uint8) service.SessionFlow {
	t.Helper()
	flow := factory()
	_ = mustCompleteSecureHandshake(t, flow)
	login2Raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: login, LoginKey: loginKey})
	if err != nil {
		t.Fatalf("encode login2: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, login2Raw)); err != nil {
		t.Fatalf("login: %v", err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: index}))); err != nil {
		t.Fatalf("character select %d: %v", index, err)
	}
	if _, err := flow.HandleClientFrame(decodeSingleFrame(t, worldproto.EncodeEnterGame())); err != nil {
		t.Fatalf("enter game as character %d: %v", index, err)
	}
	flushServerFrames(t, flow)
	return flow
}

func TestGameRuntimeSafeboxCheckinSameIdentityAcrossCharacters(t *testing.T) {
	first := peerVisibilityCharacter("CrossIdFirst", 0x01030d01, 0x02040d01, 1100, 2100, 0, 101, 201)
	second := peerVisibilityCharacter("CrossIdSecond", 0x01030d02, 0x02040d02, 1100, 2100, 0, 101, 201)
	first.Inventory = []inventory.ItemInstance{{ID: 1, Vnum: 27001, Count: 2, Slot: 5}}
	second.Inventory = []inventory.ItemInstance{{ID: 1, Vnum: 27001, Count: 3, Slot: 5}}
	const login = "cross-character-identity"
	const loginKey = uint32(0x7c000d01)

	tickets := loginticket.NewFileStore(t.TempDir())
	if err := tickets.Issue(loginticket.Ticket{Login: login, LoginKey: loginKey, Empire: first.Empire, Characters: []loginticket.Character{first, second}}); err != nil {
		t.Fatalf("issue two-character ticket: %v", err)
	}
	accounts := accountstore.NewFileStore(t.TempDir())
	if err := accounts.Save(accountstore.Account{Login: login, Empire: first.Empire, Characters: cloneCharacters([]loginticket.Character{first, second})}); err != nil {
		t.Fatalf("seed two-character account: %v", err)
	}
	templates := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 27001, Name: "Red", Stackable: true, MaxCount: 200}})
	safeboxPath := filepath.Join(t.TempDir(), "safebox", "safebox.json")
	cfg := config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1", SafeboxStorePath: safeboxPath}
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(cfg, tickets, accounts, nil, nil, templates, nil)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}

	for index, character := range []loginticket.Character{first, second} {
		flow := enterGameAsCharacter(t, runtime.SessionFactory(), login, loginKey, uint8(index))
		open, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/open_safebox"})))
		if err != nil || len(open) == 0 {
			t.Fatalf("character %d /open_safebox frames=%d err=%v", index, len(open), err)
		}
		out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientSafeboxCheckin(itemproto.ClientSafeboxCheckinPacket{SafeSlot: 0, Position: itemproto.InventoryPosition(5)})))
		if err != nil {
			t.Fatalf("character %d check-in: %v", index, err)
		}
		if len(out) < 2 {
			t.Fatalf("character %d (%s) check-in of identity 1 was rejected with %d frames", index, character.Name, len(out))
		}
		if del, err := itemproto.DecodeDel(decodeSingleFrame(t, out[0])); err != nil || del.Position != itemproto.InventoryPosition(5) {
			t.Fatalf("character %d check-in did not empty the carried cell: del=%+v err=%v", index, del, err)
		}
		snapshot, ok := runtime.InventorySnapshot(character.Name)
		if !ok {
			t.Fatalf("character %d live inventory missing", index)
		}
		for _, item := range snapshot.Inventory {
			if item.Slot == 5 {
				t.Fatalf("character %d still carries the checked-in stack: %+v", index, item)
			}
		}
		closeSessionFlow(t, flow)
	}

	reloaded, err := safeboxstore.NewFileStore(safeboxPath).Load()
	if err != nil {
		t.Fatalf("reload safebox file: %v", err)
	}
	want := map[uint32]inventory.ItemInstance{
		first.ID:  {ID: 1, Vnum: 27001, Count: 2, Slot: 0},
		second.ID: {ID: 1, Vnum: 27001, Count: 3, Slot: 0},
	}
	for characterID, stack := range want {
		cells := safeboxstore.CharacterCells(reloaded, login, characterID)
		if len(cells) != 1 {
			t.Fatalf("character %d reloaded cells = %+v, want one", characterID, cells)
		}
		if got := cells[0]; got.ID != stack.ID || got.Vnum != stack.Vnum || got.Count != stack.Count {
			t.Fatalf("character %d reloaded cell 0 = %+v, want %+v", characterID, got, stack)
		}
	}

	account, err := accounts.Load(login)
	if err != nil {
		t.Fatalf("reload account: %v", err)
	}
	for _, character := range account.Characters {
		for _, item := range character.Inventory {
			if item.Slot == 5 {
				t.Fatalf("character %s account still carries the stack at slot 5: %+v", character.Name, item)
			}
		}
	}
}
