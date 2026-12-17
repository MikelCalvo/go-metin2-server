package minimal

import (
	"reflect"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/interactionstore"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	itemcatalog "github.com/MikelCalvo/go-metin2-server/internal/itemstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	effectproto "github.com/MikelCalvo/go-metin2-server/internal/proto/effect"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	quickslotproto "github.com/MikelCalvo/go-metin2-server/internal/proto/quickslot"
	shopproto "github.com/MikelCalvo/go-metin2-server/internal/proto/shop"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
)

func TestGameSessionFlowItemUseRejectsAtBootstrapHPFloorWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseDead", 0x0103052e, 0x0204052e, 1100, 2100, 0, 101, 201)
	owner.Points[bootstrapPlayerPointValueIndex] = 0
	owner.Inventory = []inventory.ItemInstance{{ID: 205, Vnum: 27004, Count: 2, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "item-use-hp-floor", 0x5050502e, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-hp-floor", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed hp-floor item-use account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27004,
		Name:      "Floor Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected hp-floor item-use runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-hp-floor", 0x5050502e)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected hp-floor item-use packet error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected hp-floor ITEM_USE to emit no frames, got %d", len(out))
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no queued frames after hp-floor ITEM_USE rejection, got %d", len(queued))
	}
	persisted, err := accounts.Load("item-use-hp-floor")
	if err != nil {
		t.Fatalf("load persisted hp-floor item-use account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("hp-floor ITEM_USE mutated inventory: got %+v want %+v", persisted.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("hp-floor ITEM_USE mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("hp-floor ITEM_USE mutated point value: got %d want %d", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex], owner.Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameSessionFlowItemUseRejectsAntiGetTemplateWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseAntiGet", 0x0103053e, 0x0204053e, 1100, 2100, 0, 101, 201)
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	owner.Inventory = []inventory.ItemInstance{{ID: 206, Vnum: 27004, Count: 2, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "item-use-anti-get", 0x5050503e, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-anti-get", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed anti-get item-use account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27004,
		Name:      "Anti Get Potion",
		Stackable: true,
		MaxCount:  200,
		AntiGet:   true,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected anti-get item-use runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-anti-get", 0x5050503e)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected anti-get item-use packet error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected anti-get ITEM_USE to emit no frames, got %d", len(out))
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no queued frames after anti-get ITEM_USE rejection, got %d", len(queued))
	}
	persisted, err := accounts.Load("item-use-anti-get")
	if err != nil {
		t.Fatalf("load persisted anti-get item-use account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("anti-get ITEM_USE mutated inventory: got %+v want %+v", persisted.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("anti-get ITEM_USE mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("anti-get ITEM_USE mutated point value: got %d want %d", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex], owner.Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameSessionFlowItemUseAcceptsConfirmWhenUseTemplateLikeOrdinaryConsumable(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseConfirm", 0x0103053f, 0x0204053f, 1100, 2100, 0, 101, 201)
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	owner.Inventory = []inventory.ItemInstance{{ID: 206, Vnum: 27004, Count: 2, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "item-use-confirm", 0x5050503f, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-confirm", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed confirm-when-use item-use account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:           27004,
		Name:           "Confirm Potion",
		Stackable:      true,
		MaxCount:       200,
		ConfirmWhenUse: true,
		UseEffect:      &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "confirm:27004:+50"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected confirm-when-use item-use runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-confirm", 0x5050503f)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected confirm-when-use item-use packet error: %v", err)
	}
	if len(out) != 4 {
		t.Fatalf("expected confirm_when_use ITEM_USE to emit use echo, point change, item update, and info chat, got %d", len(out))
	}
	useEcho, err := itemproto.DecodeUse(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode confirm_when_use use echo: %v", err)
	}
	if useEcho.Position != itemproto.InventoryPosition(5) || useEcho.CharacterVID != owner.VID || useEcho.VictimVID != owner.VID || useEcho.Vnum != 27004 {
		t.Fatalf("unexpected confirm_when_use use echo: %+v", useEcho)
	}
	pointChange, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode confirm_when_use point change: %v", err)
	}
	if pointChange.VID != owner.VID || pointChange.Type != bootstrapPlayerPointType || pointChange.Amount != 50 || pointChange.Value != 75 {
		t.Fatalf("unexpected confirm_when_use point change: %+v", pointChange)
	}
	itemUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode confirm_when_use item update: %v", err)
	}
	if itemUpdate.Position != itemproto.InventoryPosition(5) || itemUpdate.Count != 1 {
		t.Fatalf("unexpected confirm_when_use item update: %+v", itemUpdate)
	}
	infoChat, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode confirm_when_use info chat: %v", err)
	}
	if infoChat.Type != chatproto.ChatTypeInfo || infoChat.VID != 0 || infoChat.Message != "confirm:27004:+50" {
		t.Fatalf("unexpected confirm_when_use info chat: %+v", infoChat)
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no queued frames after confirm_when_use ITEM_USE, got %d", len(queued))
	}
	persisted, err := accounts.Load("item-use-confirm")
	if err != nil {
		t.Fatalf("load persisted confirm-when-use item-use account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{{ID: 206, Vnum: 27004, Count: 1, Slot: 5}}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, wantInventory) {
		t.Fatalf("confirm_when_use ITEM_USE inventory: got %+v want %+v", persisted.Characters[0].Inventory, wantInventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("confirm_when_use ITEM_USE mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != 75 {
		t.Fatalf("confirm_when_use ITEM_USE point value: got %d want 75", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameSessionFlowItemUseRejectsQuestUseWithTemplateText(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseConfirmText", 0x01030540, 0x02040540, 1100, 2100, 0, 101, 201)
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	owner.Inventory = []inventory.ItemInstance{{ID: 209, Vnum: 27012, Count: 2, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "item-use-confirm-text", 0x50505040, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-confirm-text", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed quest-use text item-use account: %v", err)
	}
	template := itemcatalog.Template{
		Vnum:          27012,
		Name:          "Quest Text Potion",
		Stackable:     true,
		MaxCount:      200,
		QuestUse:      true,
		UseEffect:     &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume quest item"},
		UseRejectText: "You cannot use this quest item yet.",
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{template})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected quest-use text item-use runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-confirm-text", 0x50505040)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected quest-use text ITEM_USE packet error: %v", err)
	}
	if len(out) != 1 {
		t.Fatalf("expected quest_use ITEM_USE to emit one template-authored info-chat frame, got %d", len(out))
	}
	delivery, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode quest_use rejection info chat: %v", err)
	}
	if delivery.Type != chatproto.ChatTypeInfo || delivery.VID != 0 || delivery.Message != template.UseRejectText {
		t.Fatalf("unexpected quest_use rejection chat: %+v", delivery)
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no queued frames after quest_use rejection, got %d", len(queued))
	}
	persisted, err := accounts.Load("item-use-confirm-text")
	if err != nil {
		t.Fatalf("load persisted quest-use text item-use account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("quest_use text ITEM_USE mutated inventory: got %+v want %+v", persisted.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("quest_use text ITEM_USE mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("quest_use text ITEM_USE mutated point value: got %d want %d", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex], owner.Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameSessionFlowItemUseRejectTextClosesActiveMerchantWindowWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	login := "item-use-merchant-reject-text"
	owner := merchantBuyerCharacter("UseMerchantRejectText", 0x01030543, 0x02040543, 12345, []inventory.ItemInstance{{ID: 212, Vnum: 27015, Count: 2, Slot: 5}})
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, login, 0x50505043, owner)
	if err := accounts.Save(accountstore.Account{Login: login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed merchant item-use rejection account: %v", err)
	}
	template := itemcatalog.Template{
		Vnum:          27015,
		Name:          "Merchant Quest Text Potion",
		Stackable:     true,
		MaxCount:      200,
		QuestUse:      true,
		UseEffect:     &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume while shopping"},
		UseRejectText: "You must close the merchant window before using this item.",
	}
	templates := append(defaultMerchantItemTemplates(), template)
	interactionStore := newInteractionDefinitionStore(t, []interactionstore.Definition{defaultMerchantCatalogDefinition()})
	itemStore := newItemTemplateStore(t, templates)
	runtime, err := newGameRuntimeWithAccountStoreAndInteractionAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, interactionStore, itemStore)
	if err != nil {
		t.Fatalf("unexpected merchant item-use rejection runtime error: %v", err)
	}
	actor, ok := runtime.RegisterStaticActorWithInteraction("Merchant", bootstrapMapIndex, 1200, 2200, 20300, interactionstore.KindShopPreview, "npc:merchant")
	if !ok {
		t.Fatal("expected merchant static actor registration to succeed")
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x50505043)
	defer closeSessionFlow(t, flow)
	_ = flushServerFrames(t, flow)
	interactWithMerchantForBuy(t, flow, actor.EntityID)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected merchant item-use rejection packet error: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected item-use rejection to emit SHOP END plus template-authored info-chat frame, got %d", len(out))
	}
	if err := shopproto.DecodeServerEnd(decodeSingleFrame(t, out[0])); err != nil {
		t.Fatalf("decode merchant SHOP END before item-use rejection chat: %v", err)
	}
	delivery, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode merchant item-use rejection info chat: %v", err)
	}
	if delivery.Type != chatproto.ChatTypeInfo || delivery.VID != 0 || delivery.Message != template.UseRejectText {
		t.Fatalf("unexpected merchant item-use rejection chat: %+v", delivery)
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no queued frames after merchant item-use rejection, got %d", len(queued))
	}
	closeOut, err := flow.HandleClientFrame(decodeSingleFrame(t, shopproto.EncodeClientEnd()))
	if err != nil {
		t.Fatalf("unexpected post-item-use-reject merchant SHOP END error: %v", err)
	}
	if len(closeOut) != 0 {
		t.Fatalf("expected post-item-use-reject SHOP END to emit no frames after shell close, got %d", len(closeOut))
	}
	buyOut, err := flow.HandleClientFrame(decodeSingleFrame(t, shopproto.EncodeClientBuy(shopproto.ClientBuyPacket{RawLeadingByte: 1, CatalogSlot: 0})))
	if err != nil {
		t.Fatalf("unexpected post-item-use-reject merchant SHOP BUY error: %v", err)
	}
	if len(buyOut) != 0 {
		t.Fatalf("expected post-item-use-reject SHOP BUY to fail closed until reopen, got %d", len(buyOut))
	}
	persisted, err := accounts.Load(login)
	if err != nil {
		t.Fatalf("load merchant item-use rejection account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) || !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) || persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] || persisted.Characters[0].Gold != owner.Gold {
		t.Fatalf("merchant item-use rejection mutated persisted character:\n got: %+v\nwant: %+v", persisted.Characters[0], owner)
	}
}

func TestGameSessionFlowItemUseRejectTextClosesActiveExchangeShellWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	ownerLogin := "item-use-exchange-reject-owner"
	peerLogin := "item-use-exchange-reject-peer"
	owner := peerVisibilityCharacter("UseExchangeRejectOwner", 0x01030544, 0x02040544, 1100, 2100, 0, 101, 201)
	owner.Gold = 12345
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	owner.Inventory = []inventory.ItemInstance{{ID: 213, Vnum: 27016, Count: 2, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	peer := peerVisibilityCharacter("UseExchangeRejectPeer", 0x01030545, 0x02040545, 1120, 2120, 0, 101, 201)
	peer.Gold = 22222
	issuePeerTicket(t, ticketStore, ownerLogin, 0x50505044, owner)
	issuePeerTicket(t, ticketStore, peerLogin, 0x50505045, peer)
	if err := accounts.Save(accountstore.Account{Login: ownerLogin, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed exchange item-use rejection owner account: %v", err)
	}
	if err := accounts.Save(accountstore.Account{Login: peerLogin, Empire: peer.Empire, Characters: cloneCharacters([]loginticket.Character{peer})}); err != nil {
		t.Fatalf("seed exchange item-use rejection peer account: %v", err)
	}
	template := itemcatalog.Template{
		Vnum:          27016,
		Name:          "Exchange Quest Text Potion",
		Stackable:     true,
		MaxCount:      200,
		QuestUse:      true,
		UseEffect:     &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume while trading"},
		UseRejectText: "You cannot use this quest item while trading.",
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{template})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected exchange item-use rejection runtime error: %v", err)
	}
	ownerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), ownerLogin, 0x50505044)
	defer closeSessionFlow(t, ownerFlow)
	peerFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), peerLogin, 0x50505045)
	defer closeSessionFlow(t, peerFlow)
	_ = flushServerFrames(t, ownerFlow)
	_ = flushServerFrames(t, peerFlow)

	startOut, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientExchange(itemproto.ClientExchangePacket{Subheader: itemproto.ExchangeSubheaderStart, Arg1: peer.VID})))
	if err != nil {
		t.Fatalf("unexpected exchange item-use rejection start error: %v", err)
	}
	if len(startOut) != 1 {
		t.Fatalf("expected exchange item-use rejection start to emit one owner frame, got %d", len(startOut))
	}
	assertExchangeStartFrame(t, startOut[0], peer.VID, "exchange item-use rejection owner start")
	queuedStart := flushServerFrames(t, peerFlow)
	if len(queuedStart) != 1 {
		t.Fatalf("expected exchange item-use rejection peer start frame, got %d", len(queuedStart))
	}
	assertExchangeStartFrame(t, queuedStart[0], owner.VID, "exchange item-use rejection peer start")

	out, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected exchange item-use rejection packet error: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected item-use rejection to emit exchange END plus template-authored info-chat frame, got %d", len(out))
	}
	assertExchangeEndFrame(t, out[0], "exchange item-use rejection self close")
	delivery, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode exchange item-use rejection info chat: %v", err)
	}
	if delivery.Type != chatproto.ChatTypeInfo || delivery.VID != 0 || delivery.Message != template.UseRejectText {
		t.Fatalf("unexpected exchange item-use rejection chat: %+v", delivery)
	}
	queuedClose := flushServerFrames(t, peerFlow)
	if len(queuedClose) != 1 {
		t.Fatalf("expected item-use rejection to queue one exchange END for peer, got %d", len(queuedClose))
	}
	assertExchangeEndFrame(t, queuedClose[0], "exchange item-use rejection peer close")
	cancelOut, err := ownerFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientExchange(itemproto.ClientExchangePacket{Subheader: itemproto.ExchangeSubheaderCancel})))
	if err != nil {
		t.Fatalf("unexpected post-item-use-reject exchange cancel error: %v", err)
	}
	if len(cancelOut) != 0 {
		t.Fatalf("expected post-item-use-reject exchange cancel to emit no frames after shell close, got %d", len(cancelOut))
	}
	persisted, err := accounts.Load(ownerLogin)
	if err != nil {
		t.Fatalf("load exchange item-use rejection owner account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) || !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) || persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] || persisted.Characters[0].Gold != owner.Gold {
		t.Fatalf("exchange item-use rejection mutated persisted owner:\n got: %+v\nwant: %+v", persisted.Characters[0], owner)
	}
	assertExchangeAccountUnchanged(t, accounts, peerLogin, peer, "peer exchange item-use rejection")
}

func TestGameSessionFlowItemUseRejectTextSurvivesHypotheticalPointOverflow(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseConfirmOverflowText", 0x01030542, 0x02040542, 1100, 2100, 0, 101, 201)
	owner.Points[bootstrapPlayerPointValueIndex] = 1<<31 - 1
	owner.Inventory = []inventory.ItemInstance{{ID: 211, Vnum: 27014, Count: 2, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "item-use-confirm-overflow-text", 0x50505042, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-confirm-overflow-text", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed quest-use overflow text item-use account: %v", err)
	}
	template := itemcatalog.Template{
		Vnum:          27014,
		Name:          "Quest Overflow Text Potion",
		Stackable:     true,
		MaxCount:      200,
		QuestUse:      true,
		UseEffect:     &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not overflow when rejected"},
		UseRejectText: "You cannot use this quest item yet.",
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{template})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected quest-use overflow text item-use runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-confirm-overflow-text", 0x50505042)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected quest-use overflow text ITEM_USE packet error: %v", err)
	}
	if len(out) != 1 {
		t.Fatalf("expected quest_use overflow ITEM_USE to emit one template-authored info-chat frame, got %d", len(out))
	}
	delivery, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode quest_use overflow rejection info chat: %v", err)
	}
	if delivery.Type != chatproto.ChatTypeInfo || delivery.VID != 0 || delivery.Message != template.UseRejectText {
		t.Fatalf("unexpected quest_use overflow rejection chat: %+v", delivery)
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no queued frames after quest_use overflow rejection, got %d", len(queued))
	}
	persisted, err := accounts.Load("item-use-confirm-overflow-text")
	if err != nil {
		t.Fatalf("load persisted quest-use overflow text item-use account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("quest_use overflow text ITEM_USE mutated inventory: got %+v want %+v", persisted.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("quest_use overflow text ITEM_USE mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("quest_use overflow text ITEM_USE mutated point value: got %d want %d", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex], owner.Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameSessionFlowSlashUseItemRejectsQuestUseWithTemplateText(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("SlashUseConfirmText", 0x01030541, 0x02040541, 1100, 2100, 0, 101, 201)
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	owner.Inventory = []inventory.ItemInstance{{ID: 210, Vnum: 27013, Count: 2, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "slash-item-use-confirm-text", 0x50505041, owner)
	if err := accounts.Save(accountstore.Account{Login: "slash-item-use-confirm-text", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed slash quest-use text item-use account: %v", err)
	}
	template := itemcatalog.Template{
		Vnum:          27013,
		Name:          "Slash Quest Text Potion",
		Stackable:     true,
		MaxCount:      200,
		QuestUse:      true,
		UseEffect:     &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not slash-consume quest item"},
		UseRejectText: "Slash use rejection text.",
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{template})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected slash quest-use text item-use runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "slash-item-use-confirm-text", 0x50505041)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/use_item 5"})))
	if err != nil {
		t.Fatalf("unexpected slash quest-use item-use error: %v", err)
	}
	if len(out) != 1 {
		t.Fatalf("expected slash quest_use item use to emit one template-authored info-chat frame, got %d", len(out))
	}
	delivery, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode slash quest_use rejection info chat: %v", err)
	}
	if delivery.Type != chatproto.ChatTypeInfo || delivery.VID != 0 || delivery.Message != template.UseRejectText {
		t.Fatalf("unexpected slash quest_use rejection chat: %+v", delivery)
	}
	persisted, err := accounts.Load("slash-item-use-confirm-text")
	if err != nil {
		t.Fatalf("load persisted slash quest-use text item-use account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("slash quest_use text item-use mutated inventory: got %+v want %+v", persisted.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("slash quest_use text item-use mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("slash quest_use text item-use mutated point value: got %d want %d", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex], owner.Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameSessionFlowItemUseRejectsQuestUseTemplateFlagsWithoutMutation(t *testing.T) {
	cases := []struct {
		name   string
		login  string
		mutate func(*itemcatalog.Template)
	}{
		{
			name:  "quest_use",
			login: "item-use-quest-use",
			mutate: func(template *itemcatalog.Template) {
				template.QuestUse = true
			},
		},
		{
			name:  "quest_use_multiple",
			login: "item-use-quest-use-multiple",
			mutate: func(template *itemcatalog.Template) {
				template.QuestUseMultiple = true
			},
		},
		{
			name:  "applicable",
			login: "item-use-applicable",
			mutate: func(template *itemcatalog.Template) {
				template.Applicable = true
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("UseQuestFlag", 0x0103054f, 0x0204054f, 1100, 2100, 0, 101, 201)
			owner.Points[bootstrapPlayerPointValueIndex] = 25
			owner.Inventory = []inventory.ItemInstance{{ID: 207, Vnum: 27004, Count: 2, Slot: 5}}
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
			issuePeerTicket(t, ticketStore, tc.login, 0x5050504f, owner)
			if err := accounts.Save(accountstore.Account{Login: tc.login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed %s item-use account: %v", tc.name, err)
			}
			template := itemcatalog.Template{
				Vnum:      27004,
				Name:      "Quest Flag Potion",
				Stackable: true,
				MaxCount:  200,
				UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume quest/applicable"},
			}
			tc.mutate(&template)
			itemStore := newItemTemplateStore(t, []itemcatalog.Template{template})
			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected %s item-use runtime error: %v", tc.name, err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), tc.login, 0x5050504f)
			defer closeSessionFlow(t, flow)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
			if err != nil {
				t.Fatalf("unexpected %s item-use packet error: %v", tc.name, err)
			}
			if len(out) != 0 {
				t.Fatalf("expected %s ITEM_USE to emit no frames, got %d", tc.name, len(out))
			}
			if queued := flushServerFrames(t, flow); len(queued) != 0 {
				t.Fatalf("expected no queued frames after %s ITEM_USE rejection, got %d", tc.name, len(queued))
			}
			persisted, err := accounts.Load(tc.login)
			if err != nil {
				t.Fatalf("load persisted %s item-use account: %v", tc.name, err)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("%s ITEM_USE mutated inventory: got %+v want %+v", tc.name, persisted.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("%s ITEM_USE mutated quickslots: got %+v want %+v", tc.name, persisted.Characters[0].Quickslots, owner.Quickslots)
			}
			if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
				t.Fatalf("%s ITEM_USE mutated point value: got %d want %d", tc.name, persisted.Characters[0].Points[bootstrapPlayerPointValueIndex], owner.Points[bootstrapPlayerPointValueIndex])
			}
		})
	}
}

func TestGameSessionFlowItemUseRejectsQuestUseTemplateFlagsWithTemplateText(t *testing.T) {
	cases := []struct {
		name   string
		login  string
		mutate func(*itemcatalog.Template)
	}{
		{
			name:  "quest_use",
			login: "item-use-quest-text",
			mutate: func(template *itemcatalog.Template) {
				template.QuestUse = true
			},
		},
		{
			name:  "quest_use_multiple",
			login: "item-use-quse-m-text",
			mutate: func(template *itemcatalog.Template) {
				template.QuestUseMultiple = true
			},
		},
		{
			name:  "applicable",
			login: "item-use-appl-text",
			mutate: func(template *itemcatalog.Template) {
				template.Applicable = true
			},
		},
	}
	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("UseQuestFlagText", 0x01030560+uint32(index), 0x02040560+uint32(index), 1100, 2100, 0, 101, 201)
			owner.Points[bootstrapPlayerPointValueIndex] = 25
			owner.Inventory = []inventory.ItemInstance{{ID: 220 + uint64(index), Vnum: 27020, Count: 2, Slot: 5}}
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
			issuePeerTicket(t, ticketStore, tc.login, 0x50505060+uint32(index), owner)
			if err := accounts.Save(accountstore.Account{Login: tc.login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed %s item-use account: %v", tc.name, err)
			}
			template := itemcatalog.Template{
				Vnum:          27020,
				Name:          "Quest Flag Text Potion",
				Stackable:     true,
				MaxCount:      200,
				UseEffect:     &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume quest/applicable"},
				UseRejectText: "This quest item cannot be used yet.",
			}
			tc.mutate(&template)
			itemStore := newItemTemplateStore(t, []itemcatalog.Template{template})
			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected %s item-use runtime error: %v", tc.name, err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), tc.login, 0x50505060+uint32(index))
			defer closeSessionFlow(t, flow)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
			if err != nil {
				t.Fatalf("unexpected %s item-use packet error: %v", tc.name, err)
			}
			if len(out) != 1 {
				t.Fatalf("expected %s ITEM_USE to emit one template-authored info-chat frame, got %d", tc.name, len(out))
			}
			delivery, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
			if err != nil {
				t.Fatalf("decode %s rejection info chat: %v", tc.name, err)
			}
			if delivery.Type != chatproto.ChatTypeInfo || delivery.VID != 0 || delivery.Message != template.UseRejectText {
				t.Fatalf("unexpected %s rejection chat: %+v", tc.name, delivery)
			}
			if queued := flushServerFrames(t, flow); len(queued) != 0 {
				t.Fatalf("expected no queued frames after %s ITEM_USE rejection, got %d", tc.name, len(queued))
			}
			persisted, err := accounts.Load(tc.login)
			if err != nil {
				t.Fatalf("load persisted %s item-use account: %v", tc.name, err)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("%s ITEM_USE mutated inventory: got %+v want %+v", tc.name, persisted.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("%s ITEM_USE mutated quickslots: got %+v want %+v", tc.name, persisted.Characters[0].Quickslots, owner.Quickslots)
			}
			if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
				t.Fatalf("%s ITEM_USE mutated point value: got %d want %d", tc.name, persisted.Characters[0].Points[bootstrapPlayerPointValueIndex], owner.Points[bootstrapPlayerPointValueIndex])
			}
		})
	}
}

func TestGameSessionFlowProjectsTemplateHighlightOnSelectedCharacterItemSet(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseHighlight", 0x0103054e, 0x0204054e, 1100, 2100, 0, 101, 201)
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	owner.Inventory = []inventory.ItemInstance{{ID: 207, Vnum: 27004, Count: 2, Slot: 5}}
	issuePeerTicket(t, ticketStore, "item-use-highlight", 0x5050504e, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-highlight", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed highlighted item-use account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27004,
		Name:      "Highlighted Potion",
		Stackable: true,
		MaxCount:  200,
		Highlight: true,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "highlighted consume"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected highlighted item-use runtime error: %v", err)
	}
	flow, enterOut := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-highlight", 0x5050504e)
	defer closeSessionFlow(t, flow)

	var itemSet *itemproto.SetPacket
	for _, raw := range enterOut {
		set, err := itemproto.DecodeSet(decodeSingleFrame(t, raw))
		if err == nil && set.Position == itemproto.InventoryPosition(5) {
			itemSet = &set
			break
		}
	}
	if itemSet == nil {
		t.Fatalf("expected selected-character bootstrap to include highlighted inventory item set, got %d frames", len(enterOut))
	}
	if itemSet.Vnum != 27004 || itemSet.Count != 2 || itemSet.Highlight != 1 {
		t.Fatalf("unexpected highlighted bootstrap item set packet: %+v", *itemSet)
	}

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected highlighted item-use packet error: %v", err)
	}
	if len(out) < 3 {
		t.Fatalf("expected highlighted ITEM_USE to emit point and item refresh frames, got %d", len(out))
	}
	updated, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode highlighted item update frame: %v", err)
	}
	if updated.Position != itemproto.InventoryPosition(5) || updated.Count != 1 {
		t.Fatalf("unexpected highlighted item update packet: %+v", updated)
	}
}

func TestGameSessionFlowItemUseRefreshProjectsTemplateDisplaySocketsAndAttributes(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseDisplayAttrs", 0x0103055e, 0x0204055e, 1100, 2100, 0, 101, 201)
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	owner.Inventory = []inventory.ItemInstance{{ID: 208, Vnum: 27005, Count: 2, Slot: 5}}
	issuePeerTicket(t, ticketStore, "item-use-display-attrs", 0x5050505e, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-display-attrs", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed display-attrs item-use account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27005,
		Name:      "Socketed Display Potion",
		Stackable: true,
		MaxCount:  200,
		Sockets:   itemcatalog.SocketValues{101, 202, -303},
		Attributes: itemcatalog.AttributeValues{
			{Type: 3, Value: 44},
			{Type: 8, Value: -9},
		},
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "display attr consume"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected display-attrs item-use runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-display-attrs", 0x5050505e)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected display-attrs item-use packet error: %v", err)
	}
	if len(out) < 3 {
		t.Fatalf("expected display-attrs ITEM_USE to emit point and item refresh frames, got %d", len(out))
	}
	updated, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode display-attrs item update frame: %v", err)
	}
	if updated.Position != itemproto.InventoryPosition(5) || updated.Count != 1 {
		t.Fatalf("unexpected display-attrs item update packet: %+v", updated)
	}
	wantSockets := [itemproto.ItemSocketCount]int32{101, 202, -303}
	if updated.Sockets != wantSockets {
		t.Fatalf("expected template-authored update sockets %+v, got %+v", wantSockets, updated.Sockets)
	}
	wantAttributes := [itemproto.ItemAttributeCount]itemproto.Attribute{{Type: 3, Value: 44}, {Type: 8, Value: -9}}
	if updated.Attributes != wantAttributes {
		t.Fatalf("expected template-authored update attributes %+v, got %+v", wantAttributes, updated.Attributes)
	}
}

func TestGameSessionFlowItemUseToItemRejectsAtBootstrapHPFloorWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemDead", 0x0103052d, 0x0204052d, 1100, 2100, 0, 101, 201)
	owner.Points[bootstrapPlayerPointValueIndex] = 0
	owner.Inventory = []inventory.ItemInstance{
		{ID: 203, Vnum: 27001, Count: 2, Slot: 5},
		{ID: 204, Vnum: 27001, Count: 3, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "uit-hp-floor", 0x5050502d, owner)
	if err := accounts.Save(accountstore.Account{Login: "uit-hp-floor", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed hp-floor item-use-to-item account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 27001, Name: "Floor Potion", Stackable: true, MaxCount: 200}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected hp-floor item-use-to-item runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "uit-hp-floor", 0x5050502d)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected hp-floor item-use-to-item packet error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected hp-floor ITEM_USE_TO_ITEM to emit no frames, got %d", len(out))
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no queued frames after hp-floor ITEM_USE_TO_ITEM rejection, got %d", len(queued))
	}
	persisted, err := accounts.Load("uit-hp-floor")
	if err != nil {
		t.Fatalf("load persisted hp-floor item-use-to-item account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("hp-floor ITEM_USE_TO_ITEM mutated inventory: got %+v want %+v", persisted.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("hp-floor ITEM_USE_TO_ITEM mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
}

func TestGameSessionFlowItemUseToItemRejectsRuntimeWideMaxWithoutMutation(t *testing.T) {
	cases := []struct {
		name            string
		login           string
		inventory       []inventory.ItemInstance
		template        itemcatalog.Template
		runtimeTemplate *itemcatalog.Template
	}{
		{
			name:  "runtime max-count exceeds item refresh byte",
			login: "uit-wide-max",
			inventory: []inventory.ItemInstance{
				{ID: 195, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 196, Vnum: 27001, Count: 3, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Wide Max Store Potion", Stackable: true, MaxCount: 255},
			runtimeTemplate: &itemcatalog.Template{
				Vnum:      27001,
				Name:      "Wide Max Runtime Potion",
				Stackable: true,
				MaxCount:  256,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("UseToItemEdge", 0x0103051b, 0x0204051b, 1100, 2100, 0, 101, 201)
			owner.Inventory = append([]inventory.ItemInstance(nil), tc.inventory...)
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
			issuePeerTicket(t, ticketStore, tc.login, 0x5050501b, owner)
			if err := accounts.Save(accountstore.Account{Login: tc.login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed %s item-use-to-item account: %v", tc.name, err)
			}
			itemStore := newItemTemplateStore(t, []itemcatalog.Template{tc.template})
			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected %s item-use-to-item runtime error: %v", tc.name, err)
			}
			if tc.runtimeTemplate != nil {
				runtime.itemTemplates[tc.runtimeTemplate.Vnum] = *tc.runtimeTemplate
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), tc.login, 0x5050501b)
			defer closeSessionFlow(t, flow)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
			if err != nil {
				t.Fatalf("unexpected %s item-use-to-item packet error: %v", tc.name, err)
			}
			if len(out) != 0 {
				t.Fatalf("expected %s ITEM_USE_TO_ITEM to emit no frames, got %d", tc.name, len(out))
			}
			if queued := flushServerFrames(t, flow); len(queued) != 0 {
				t.Fatalf("expected no queued frames after %s ITEM_USE_TO_ITEM rejection, got %d", tc.name, len(queued))
			}
			persisted, err := accounts.Load(tc.login)
			if err != nil {
				t.Fatalf("load persisted %s item-use-to-item account: %v", tc.name, err)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("%s ITEM_USE_TO_ITEM mutated inventory: got %+v want %+v", tc.name, persisted.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("%s ITEM_USE_TO_ITEM mutated quickslots: got %+v want %+v", tc.name, persisted.Characters[0].Quickslots, owner.Quickslots)
			}
		})
	}
}

func TestGameSessionFlowItemUseToItemRejectsMissingAuthoredTemplateWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemMissing", 0x0103052b, 0x0204052b, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
		{ID: 202, Vnum: 27001, Count: 3, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "uit-missing-template", 0x5050506b, owner)
	if err := accounts.Save(accountstore.Account{Login: "uit-missing-template", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed missing-template item-use-to-item account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 27002, Name: "Other Potion", Stackable: true, MaxCount: 200}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected missing-template item-use-to-item runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "uit-missing-template", 0x5050506b)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected missing-template item-use-to-item packet error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected missing-template ITEM_USE_TO_ITEM to emit no frames, got %d", len(out))
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no queued frames after missing-template ITEM_USE_TO_ITEM rejection, got %d", len(queued))
	}
	persisted, err := accounts.Load("uit-missing-template")
	if err != nil {
		t.Fatalf("load persisted missing-template item-use-to-item account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("missing-template ITEM_USE_TO_ITEM mutated inventory: got %+v want %+v", persisted.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("missing-template ITEM_USE_TO_ITEM mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
}

func TestGameSessionFlowItemUseToItemRejectsLockedAndCountEdgesWithoutMutation(t *testing.T) {
	cases := []struct {
		name         string
		inventory    []inventory.ItemInstance
		template     itemcatalog.Template
		source       uint16
		target       uint16
		sourceWindow uint8
		targetWindow uint8
		level        uint8
		job          uint8
		raceNum      uint16
		empire       uint8
	}{
		{
			name: "locked source",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5, Locked: true},
				{ID: 202, Vnum: 27001, Count: 3, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Locked Source Potion", Stackable: true, MaxCount: 200},
		},
		{
			name: "locked target",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 3, Slot: 6, Locked: true},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Locked Target Potion", Stackable: true, MaxCount: 200},
		},
		{
			name: "non-stackable template",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 1, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 1, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Single Potion", Stackable: false, MaxCount: 1},
		},
		{
			name: "equippable template",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 1, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 1, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Equippable Stack", Stackable: false, MaxCount: 1, EquipSlot: inventory.EquipmentSlotBody.String()},
		},
		{
			name: "anti-stack template",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 3, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Anti Stack Potion", Stackable: true, MaxCount: 200, AntiStack: true},
		},
		{
			name: "anti-get template",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 3, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Anti Get Potion", Stackable: true, MaxCount: 200, AntiGet: true},
		},
		{
			name: "anti-drop template",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 3, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Anti Drop Potion", Stackable: true, MaxCount: 200, AntiDrop: true},
		},
		{
			name: "anti-give template",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 3, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Anti Give Potion", Stackable: true, MaxCount: 200, AntiGive: true},
		},
		{
			name: "anti-sell template",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 3, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Anti Sell Potion", Stackable: true, MaxCount: 200, AntiSell: true},
		},
		{
			name:      "same source and target cell",
			inventory: []inventory.ItemInstance{{ID: 201, Vnum: 27001, Count: 2, Slot: 5}},
			template:  itemcatalog.Template{Vnum: 27001, Name: "Same Cell Potion", Stackable: true, MaxCount: 200},
			source:    5,
			target:    5,
		},
		{
			name: "duplicate source slot occupancy",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 1, Slot: 5},
				{ID: 203, Vnum: 27001, Count: 3, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Duplicate Source Slot Potion", Stackable: true, MaxCount: 200},
		},
		{
			name: "duplicate target slot occupancy",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 1, Slot: 6},
				{ID: 203, Vnum: 27001, Count: 3, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Duplicate Target Slot Potion", Stackable: true, MaxCount: 200},
		},
		{
			name: "different target vnum",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27002, Count: 3, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Different Target Potion", Stackable: true, MaxCount: 200},
		},
		{
			name: "empty source slot",
			inventory: []inventory.ItemInstance{
				{ID: 202, Vnum: 27001, Count: 3, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Empty Source Potion", Stackable: true, MaxCount: 200},
		},
		{
			name: "empty target slot",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Empty Target Potion", Stackable: true, MaxCount: 200},
		},
		{
			name: "already full target",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 200, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Full Target Potion", Stackable: true, MaxCount: 200},
		},
		{
			name: "source count above template max",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 201, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 3, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Over Max Source Potion", Stackable: true, MaxCount: 200},
		},
		{
			name: "target count above template max",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 201, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Over Max Target Potion", Stackable: true, MaxCount: 200},
		},
		{
			name: "source position outside inventory window",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 3, Slot: 6},
			},
			template:     itemcatalog.Template{Vnum: 27001, Name: "Source Window Potion", Stackable: true, MaxCount: 200},
			sourceWindow: itemproto.WindowEquipment,
		},
		{
			name: "target position outside inventory window",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 3, Slot: 6},
			},
			template:     itemcatalog.Template{Vnum: 27001, Name: "Target Window Potion", Stackable: true, MaxCount: 200},
			targetWindow: itemproto.WindowEquipment,
		},
		{
			name: "source outside carried inventory range",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 3, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Out Of Range Source Potion", Stackable: true, MaxCount: 200},
			source:   uint16(inventory.CarriedInventorySlotCount),
			target:   6,
		},
		{
			name: "target outside carried inventory range",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 3, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Out Of Range Target Potion", Stackable: true, MaxCount: 200},
			source:   5,
			target:   uint16(inventory.CarriedInventorySlotCount),
		},
		{
			name: "anti warrior template",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 3, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Warrior Restricted Stack Potion", Stackable: true, MaxCount: 200, AntiWarrior: true},
			job:      0,
			raceNum:  0,
		},
		{
			name: "anti assassin template",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 3, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Assassin Restricted Stack Potion", Stackable: true, MaxCount: 200, AntiAssassin: true},
			job:      1,
			raceNum:  1,
		},
		{
			name: "anti sura template",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 3, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Sura Restricted Stack Potion", Stackable: true, MaxCount: 200, AntiSura: true},
			job:      2,
			raceNum:  2,
		},
		{
			name: "anti shaman template",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 3, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Shaman Restricted Stack Potion", Stackable: true, MaxCount: 200, AntiShaman: true},
			job:      3,
			raceNum:  3,
		},
		{
			name: "anti male template",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 3, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Male Restricted Stack Potion", Stackable: true, MaxCount: 200, AntiMale: true},
			job:      0,
			raceNum:  0,
		},
		{
			name: "anti female template",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 3, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Female Restricted Stack Potion", Stackable: true, MaxCount: 200, AntiFemale: true},
			job:      1,
			raceNum:  1,
		},
		{
			name: "anti empire a template",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 3, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Empire A Restricted Stack Potion", Stackable: true, MaxCount: 200, AntiEmpireA: true},
			empire:   1,
		},
		{
			name: "anti empire b template",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 3, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Empire B Restricted Stack Potion", Stackable: true, MaxCount: 200, AntiEmpireB: true},
			empire:   2,
		},
		{
			name: "anti empire c template",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 3, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Empire C Restricted Stack Potion", Stackable: true, MaxCount: 200, AntiEmpireC: true},
			empire:   3,
		},
		{
			name: "min-level template",
			inventory: []inventory.ItemInstance{
				{ID: 201, Vnum: 27001, Count: 2, Slot: 5},
				{ID: 202, Vnum: 27001, Count: 3, Slot: 6},
			},
			template: itemcatalog.Template{Vnum: 27001, Name: "Veteran Stack Potion", Stackable: true, MaxCount: 200, MinLevel: 10},
			level:    5,
		},
	}

	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("UseToItemGuard", 0x0103052c, 0x0204052c, 1100, 2100, tc.raceNum, 101, 201)
			owner.Job = tc.job
			owner.RaceNum = tc.raceNum
			if tc.empire != 0 {
				owner.Empire = tc.empire
			}
			if tc.level != 0 {
				owner.Level = tc.level
			}
			owner.Inventory = append([]inventory.ItemInstance(nil), tc.inventory...)
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
			login := "uitguard" + string(rune('a'+index))
			issuePeerTicketForRuntimeRecovery(t, ticketStore, login, 0x5050506c, owner)
			savePeerAccountForRuntimeRecovery(t, accounts, accountstore.Account{Login: login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})})
			itemStore := newItemTemplateStore(t, []itemcatalog.Template{tc.template})
			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected item-use-to-item guard runtime error: %v", err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x5050506c)
			defer closeSessionFlow(t, flow)

			source := tc.source
			if source == 0 {
				source = 5
			}
			target := tc.target
			if target == 0 {
				target = 6
			}
			sourceWindow := tc.sourceWindow
			if sourceWindow == 0 {
				sourceWindow = itemproto.WindowInventory
			}
			targetWindow := tc.targetWindow
			if targetWindow == 0 {
				targetWindow = itemproto.WindowInventory
			}
			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.Position{WindowType: sourceWindow, Cell: source}, Target: itemproto.Position{WindowType: targetWindow, Cell: target}})))
			if err != nil {
				t.Fatalf("unexpected item-use-to-item guard packet error: %v", err)
			}
			if len(out) != 0 {
				t.Fatalf("expected %s ITEM_USE_TO_ITEM guard to emit no frames, got %d", tc.name, len(out))
			}
			persisted, err := accounts.Load(login)
			if err != nil {
				t.Fatalf("load persisted item-use-to-item guard account: %v", err)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("%s ITEM_USE_TO_ITEM guard mutated inventory: got %+v want %+v", tc.name, persisted.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("%s ITEM_USE_TO_ITEM guard mutated quickslots: got %+v want %+v", tc.name, persisted.Characters[0].Quickslots, owner.Quickslots)
			}
		})
	}
}

func TestGameSessionFlowItemUseRejectsDuplicateSlotOccupancyWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseDuplicateSlot", 0x0103057e, 0x0204057e, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 351, Vnum: 27004, Count: 2, Slot: 5},
		{ID: 352, Vnum: 27004, Count: 3, Slot: 5},
	}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	issuePeerTicketForRuntimeRecovery(t, ticketStore, "item-use-duplicate-slot", 0x5050507e, owner)
	savePeerAccountForRuntimeRecovery(t, accounts, accountstore.Account{Login: "item-use-duplicate-slot", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})})
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27004,
		Name:      "Duplicate Slot Template Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected duplicate-slot item-use runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-duplicate-slot", 0x5050507e)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected duplicate-slot item-use packet error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected duplicate-slot item-use to emit no frames, got %d", len(out))
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no queued frames after duplicate-slot item-use rejection, got %d", len(queued))
	}
	persisted, err := accounts.Load("item-use-duplicate-slot")
	if err != nil {
		t.Fatalf("load persisted duplicate-slot item-use account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("duplicate-slot item-use mutated inventory: got %+v want %+v", persisted.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("duplicate-slot item-use mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("duplicate-slot item-use mutated point value: got %d want %d", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex], owner.Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameSessionFlowItemUseRejectsTransferGuardTemplatesWithoutMutation(t *testing.T) {
	cases := []struct {
		name     string
		login    string
		template itemcatalog.Template
	}{
		{
			name:     "anti-stack",
			login:    "item-use-anti-stack",
			template: itemcatalog.Template{Vnum: 27004, Name: "Anti Stack Template Potion", Stackable: true, MaxCount: 200, AntiStack: true, UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume"}},
		},
		{
			name:     "anti-drop",
			login:    "item-use-anti-drop",
			template: itemcatalog.Template{Vnum: 27004, Name: "Anti Drop Template Potion", Stackable: true, MaxCount: 200, AntiDrop: true, UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume"}},
		},
		{
			name:     "anti-give",
			login:    "item-use-anti-give",
			template: itemcatalog.Template{Vnum: 27004, Name: "Anti Give Template Potion", Stackable: true, MaxCount: 200, AntiGive: true, UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume"}},
		},
		{
			name:     "anti-sell",
			login:    "item-use-anti-sell",
			template: itemcatalog.Template{Vnum: 27004, Name: "Anti Sell Template Potion", Stackable: true, MaxCount: 200, AntiSell: true, UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume"}},
		},
	}

	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("UseTransferGuard", 0x0103059e+uint32(index), 0x0204059e+uint32(index), 1100, 2100, 0, 101, 201)
			owner.Inventory = []inventory.ItemInstance{{ID: uint64(451 + index), Vnum: 27004, Count: 2, Slot: 5}}
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
			owner.Points[bootstrapPlayerPointValueIndex] = 25
			issuePeerTicket(t, ticketStore, tc.login, 0x5050509e+uint32(index), owner)
			if err := accounts.Save(accountstore.Account{Login: tc.login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed %s item-use account: %v", tc.name, err)
			}
			itemStore := newItemTemplateStore(t, []itemcatalog.Template{tc.template})
			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected %s item-use runtime error: %v", tc.name, err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), tc.login, 0x5050509e+uint32(index))
			defer closeSessionFlow(t, flow)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
			if err != nil {
				t.Fatalf("unexpected %s item-use packet error: %v", tc.name, err)
			}
			if len(out) != 0 {
				t.Fatalf("expected %s item-use to emit no frames, got %d", tc.name, len(out))
			}
			if queued := flushServerFrames(t, flow); len(queued) != 0 {
				t.Fatalf("expected no queued frames after %s item-use rejection, got %d", tc.name, len(queued))
			}
			persisted, err := accounts.Load(tc.login)
			if err != nil {
				t.Fatalf("load persisted %s item-use account: %v", tc.name, err)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("%s item-use mutated inventory: got %+v want %+v", tc.name, persisted.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("%s item-use mutated quickslots: got %+v want %+v", tc.name, persisted.Characters[0].Quickslots, owner.Quickslots)
			}
			if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
				t.Fatalf("%s item-use mutated point value: got %d want %d", tc.name, persisted.Characters[0].Points[bootstrapPlayerPointValueIndex], owner.Points[bootstrapPlayerPointValueIndex])
			}
		})
	}
}

func TestGameSessionFlowItemUseRejectsTransferGuardTemplatesWithTemplateText(t *testing.T) {
	cases := []struct {
		name     string
		login    string
		template itemcatalog.Template
	}{
		{
			name:  "anti-stack",
			login: "item-use-anti-stack-text",
			template: itemcatalog.Template{
				Vnum: 27021, Name: "Anti Stack Text Potion", Stackable: true, MaxCount: 200, AntiStack: true,
				UseEffect:     &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume"},
				UseRejectText: "You cannot use a bound stackable item.",
			},
		},
		{
			name:  "anti-get",
			login: "item-use-anti-get-text",
			template: itemcatalog.Template{
				Vnum: 27021, Name: "Anti Get Text Potion", Stackable: true, MaxCount: 200, AntiGet: true,
				UseEffect:     &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume"},
				UseRejectText: "You cannot use an ungettable item.",
			},
		},
		{
			name:  "anti-drop",
			login: "item-use-anti-drop-text",
			template: itemcatalog.Template{
				Vnum: 27021, Name: "Anti Drop Text Potion", Stackable: true, MaxCount: 200, AntiDrop: true,
				UseEffect:     &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume"},
				UseRejectText: "You cannot use an undroppable item.",
			},
		},
		{
			name:  "anti-give",
			login: "item-use-anti-give-text",
			template: itemcatalog.Template{
				Vnum: 27021, Name: "Anti Give Text Potion", Stackable: true, MaxCount: 200, AntiGive: true,
				UseEffect:     &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume"},
				UseRejectText: "You cannot use an untradeable item.",
			},
		},
		{
			name:  "anti-sell",
			login: "item-use-anti-sell-text",
			template: itemcatalog.Template{
				Vnum: 27021, Name: "Anti Sell Text Potion", Stackable: true, MaxCount: 200, AntiSell: true,
				UseEffect:     &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume"},
				UseRejectText: "You cannot use an unsellable item.",
			},
		},
	}

	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("UseTransferGuardText", 0x0103061e+uint32(index), 0x0204061e+uint32(index), 1100, 2100, 0, 101, 201)
			owner.Inventory = []inventory.ItemInstance{{ID: uint64(551 + index), Vnum: 27021, Count: 2, Slot: 5}}
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
			owner.Points[bootstrapPlayerPointValueIndex] = 25
			issuePeerTicket(t, ticketStore, tc.login, 0x5050511e+uint32(index), owner)
			if err := accounts.Save(accountstore.Account{Login: tc.login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed %s item-use account: %v", tc.name, err)
			}
			itemStore := newItemTemplateStore(t, []itemcatalog.Template{tc.template})
			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected %s item-use runtime error: %v", tc.name, err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), tc.login, 0x5050511e+uint32(index))
			defer closeSessionFlow(t, flow)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
			if err != nil {
				t.Fatalf("unexpected %s item-use packet error: %v", tc.name, err)
			}
			if len(out) != 1 {
				t.Fatalf("expected %s item-use to emit one template-authored info-chat frame, got %d", tc.name, len(out))
			}
			delivery, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
			if err != nil {
				t.Fatalf("decode %s rejection info chat: %v", tc.name, err)
			}
			if delivery.Type != chatproto.ChatTypeInfo || delivery.VID != 0 || delivery.Message != tc.template.UseRejectText {
				t.Fatalf("unexpected %s rejection chat: %+v", tc.name, delivery)
			}
			if queued := flushServerFrames(t, flow); len(queued) != 0 {
				t.Fatalf("expected no queued frames after %s item-use rejection, got %d", tc.name, len(queued))
			}
			persisted, err := accounts.Load(tc.login)
			if err != nil {
				t.Fatalf("load persisted %s item-use account: %v", tc.name, err)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("%s item-use mutated inventory: got %+v want %+v", tc.name, persisted.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("%s item-use mutated quickslots: got %+v want %+v", tc.name, persisted.Characters[0].Quickslots, owner.Quickslots)
			}
			if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
				t.Fatalf("%s item-use mutated point value: got %d want %d", tc.name, persisted.Characters[0].Points[bootstrapPlayerPointValueIndex], owner.Points[bootstrapPlayerPointValueIndex])
			}
		})
	}
}

func TestGameSessionFlowItemUseRejectsMinLevelTemplateWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseLowLevel", 0x0103056c, 0x0204056c, 1100, 2100, 0, 101, 201)
	owner.Level = 5
	owner.Inventory = []inventory.ItemInstance{{ID: 351, Vnum: 27004, Count: 2, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	issuePeerTicket(t, ticketStore, "item-use-low-level", 0x5050507c, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-low-level", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed min-level item-use account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27004,
		Name:      "Veteran Template Potion",
		Stackable: true,
		MaxCount:  200,
		MinLevel:  10,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected min-level item-use runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-low-level", 0x5050507c)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected min-level item-use packet error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected min-level item-use to emit no frames, got %d", len(out))
	}
	persisted, err := accounts.Load("item-use-low-level")
	if err != nil {
		t.Fatalf("load persisted min-level item-use account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("min-level item-use mutated inventory: got %+v want %+v", persisted.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("min-level item-use mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("min-level item-use mutated point value: got %d want %d", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex], owner.Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameSessionFlowItemUseRejectsSelectedCharacterGuardsWithTemplateText(t *testing.T) {
	cases := []struct {
		name     string
		login    string
		job      uint8
		raceNum  uint16
		level    uint8
		empire   uint8
		template itemcatalog.Template
	}{
		{
			name:    "min-level",
			login:   "item-use-low-level-text",
			job:     0,
			raceNum: 0,
			level:   5,
			empire:  1,
			template: itemcatalog.Template{
				Vnum: 27022, Name: "Veteran Text Potion", Stackable: true, MaxCount: 200, MinLevel: 10,
				UseEffect:     &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume"},
				UseRejectText: "You are not high enough level to use this item.",
			},
		},
		{
			name:    "anti-warrior",
			login:   "item-use-anti-warrior-text",
			job:     0,
			raceNum: 0,
			level:   10,
			empire:  1,
			template: itemcatalog.Template{
				Vnum: 27022, Name: "Warrior Restricted Text Potion", Stackable: true, MaxCount: 200, AntiWarrior: true,
				UseEffect:     &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume"},
				UseRejectText: "Warriors cannot use this item.",
			},
		},
		{
			name:    "anti-male",
			login:   "item-use-anti-male-text",
			job:     0,
			raceNum: 0,
			level:   10,
			empire:  1,
			template: itemcatalog.Template{
				Vnum: 27022, Name: "Male Restricted Text Potion", Stackable: true, MaxCount: 200, AntiMale: true,
				UseEffect:     &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume"},
				UseRejectText: "Male characters cannot use this item.",
			},
		},
		{
			name:    "anti-empire-b",
			login:   "item-use-anti-empire-b-text",
			job:     0,
			raceNum: 0,
			level:   10,
			empire:  2,
			template: itemcatalog.Template{
				Vnum: 27022, Name: "Empire B Restricted Text Potion", Stackable: true, MaxCount: 200, AntiEmpireB: true,
				UseEffect:     &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume"},
				UseRejectText: "Your empire cannot use this item.",
			},
		},
	}

	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("UseSelectedGuardText", 0x0103062e+uint32(index), 0x0204062e+uint32(index), 1100, 2100, 0, 101, 201)
			owner.Job = tc.job
			owner.RaceNum = tc.raceNum
			owner.Level = tc.level
			owner.Empire = tc.empire
			owner.Inventory = []inventory.ItemInstance{{ID: uint64(651 + index), Vnum: 27022, Count: 2, Slot: 5}}
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
			owner.Points[bootstrapPlayerPointValueIndex] = 25
			issuePeerTicket(t, ticketStore, tc.login, 0x5050512e+uint32(index), owner)
			if err := accounts.Save(accountstore.Account{Login: tc.login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed %s item-use account: %v", tc.name, err)
			}
			itemStore := newItemTemplateStore(t, []itemcatalog.Template{tc.template})
			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected %s item-use runtime error: %v", tc.name, err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), tc.login, 0x5050512e+uint32(index))
			defer closeSessionFlow(t, flow)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
			if err != nil {
				t.Fatalf("unexpected %s item-use packet error: %v", tc.name, err)
			}
			if len(out) != 1 {
				t.Fatalf("expected %s item-use to emit one template-authored info-chat frame, got %d", tc.name, len(out))
			}
			delivery, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[0]))
			if err != nil {
				t.Fatalf("decode %s rejection info chat: %v", tc.name, err)
			}
			if delivery.Type != chatproto.ChatTypeInfo || delivery.VID != 0 || delivery.Message != tc.template.UseRejectText {
				t.Fatalf("unexpected %s rejection chat: %+v", tc.name, delivery)
			}
			if queued := flushServerFrames(t, flow); len(queued) != 0 {
				t.Fatalf("expected no queued frames after %s item-use rejection, got %d", tc.name, len(queued))
			}
			persisted, err := accounts.Load(tc.login)
			if err != nil {
				t.Fatalf("load persisted %s item-use account: %v", tc.name, err)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("%s item-use mutated inventory: got %+v want %+v", tc.name, persisted.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("%s item-use mutated quickslots: got %+v want %+v", tc.name, persisted.Characters[0].Quickslots, owner.Quickslots)
			}
			if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
				t.Fatalf("%s item-use mutated point value: got %d want %d", tc.name, persisted.Characters[0].Points[bootstrapPlayerPointValueIndex], owner.Points[bootstrapPlayerPointValueIndex])
			}
		})
	}
}

func TestGameSessionFlowItemUseRejectsPointOverflowWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseOverflow", 0x0103057c, 0x0204057c, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 451, Vnum: 27004, Count: 2, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	owner.Points[bootstrapPlayerPointValueIndex] = 1<<31 - 25
	issuePeerTicket(t, ticketStore, "item-use-overflow", 0x5050507d, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-overflow", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed overflow item-use account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27004,
		Name:      "Overflow Template Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected overflow item-use runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-overflow", 0x5050507d)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected overflow item-use packet error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected overflowing item-use to emit no frames, got %d", len(out))
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no queued frames after overflowing item-use rejection, got %d", len(queued))
	}
	persisted, err := accounts.Load("item-use-overflow")
	if err != nil {
		t.Fatalf("load persisted overflow item-use account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("overflow item-use mutated inventory: got %+v want %+v", persisted.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("overflow item-use mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("overflow item-use mutated point value: got %d want %d", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex], owner.Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameSessionFlowItemUseAppliesTemplateAuthoredNegativePointDelta(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseNegative", 0x0103057f, 0x0204057f, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 453, Vnum: 27006, Count: 2, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	owner.Points[bootstrapPlayerPointValueIndex] = 125
	issuePeerTicket(t, ticketStore, "item-use-negative", 0x5050507f, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-negative", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed negative item-use account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27006,
		Name:      "Cursed Template Elixir",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: -25, Message: "consume:27006:-25"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected negative item-use runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-negative", 0x5050507f)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected negative item-use packet error: %v", err)
	}
	if len(out) != 4 {
		t.Fatalf("expected negative item-use to emit use echo, point, item update, info chat; got %d", len(out))
	}
	if useEcho, err := itemproto.DecodeUse(decodeSingleFrame(t, out[0])); err != nil || useEcho.Position != itemproto.InventoryPosition(5) || useEcho.Vnum != 27006 {
		t.Fatalf("unexpected negative item-use echo: %+v err=%v", useEcho, err)
	}
	pointChange, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode negative item-use point-change: %v", err)
	}
	if pointChange.VID != owner.VID || pointChange.Type != bootstrapPlayerPointType || pointChange.Amount != -25 || pointChange.Value != 100 {
		t.Fatalf("unexpected negative item-use point-change: %+v", pointChange)
	}
	updated, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode negative item-use update: %v", err)
	}
	if updated.Position != itemproto.InventoryPosition(5) || updated.Count != 1 {
		t.Fatalf("unexpected negative item-use update: %+v", updated)
	}
	info, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode negative item-use info chat: %v", err)
	}
	if info.Type != chatproto.ChatTypeInfo || info.VID != 0 || info.Message != "consume:27006:-25" {
		t.Fatalf("unexpected negative item-use info chat: %+v", info)
	}
	persisted, err := accounts.Load("item-use-negative")
	if err != nil {
		t.Fatalf("load persisted negative item-use account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, []inventory.ItemInstance{{ID: 453, Vnum: 27006, Count: 1, Slot: 5}}) {
		t.Fatalf("negative item-use persisted unexpected inventory: %+v", persisted.Characters[0].Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("negative item-use mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != 100 {
		t.Fatalf("negative item-use persisted point value: got %d want 100", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameSessionFlowItemUseRejectsNegativePointUnderflowWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseUnderflow", 0x01030580, 0x02040580, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 454, Vnum: 27006, Count: 2, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	owner.Points[bootstrapPlayerPointValueIndex] = -1<<31 + 10
	issuePeerTicket(t, ticketStore, "item-use-underflow", 0x50505080, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-underflow", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed negative-underflow item-use account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27006,
		Name:      "Underflow Template Elixir",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: -25, Message: "must not underflow"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected negative-underflow item-use runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-underflow", 0x50505080)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected negative-underflow item-use packet error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected negative-underflow item-use to emit no frames, got %d", len(out))
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no queued frames after negative-underflow item-use rejection, got %d", len(queued))
	}
	persisted, err := accounts.Load("item-use-underflow")
	if err != nil {
		t.Fatalf("load persisted negative-underflow item-use account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("negative-underflow item-use mutated inventory: got %+v want %+v", persisted.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("negative-underflow item-use mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("negative-underflow item-use mutated point value: got %d want %d", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex], owner.Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameSessionFlowItemUseConsumesTemplateAuthoredCount(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseConsumeCount", 0x01030581, 0x02040581, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 455, Vnum: 27007, Count: 5, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	issuePeerTicket(t, ticketStore, "item-use-consume-count", 0x50505081, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-consume-count", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed consume-count item-use account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27007,
		Name:      "Triple Dose Template Elixir",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 75, ConsumeCount: 3, Message: "consume:27007:x3"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected consume-count item-use runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-consume-count", 0x50505081)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected consume-count item-use packet error: %v", err)
	}
	if len(out) != 4 {
		t.Fatalf("expected consume-count item-use to emit use echo, point, item update, info chat; got %d", len(out))
	}
	if useEcho, err := itemproto.DecodeUse(decodeSingleFrame(t, out[0])); err != nil || useEcho.Position != itemproto.InventoryPosition(5) || useEcho.Vnum != 27007 {
		t.Fatalf("unexpected consume-count item-use echo: %+v err=%v", useEcho, err)
	}
	pointChange, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode consume-count point-change: %v", err)
	}
	if pointChange.VID != owner.VID || pointChange.Type != bootstrapPlayerPointType || pointChange.Amount != 75 || pointChange.Value != 100 {
		t.Fatalf("unexpected consume-count point-change: %+v", pointChange)
	}
	updated, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode consume-count item update: %v", err)
	}
	if updated.Position != itemproto.InventoryPosition(5) || updated.Count != 2 {
		t.Fatalf("expected consume-count item update to decrement by three, got %+v", updated)
	}
	info, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode consume-count info chat: %v", err)
	}
	if info.Type != chatproto.ChatTypeInfo || info.VID != 0 || info.Message != "consume:27007:x3" {
		t.Fatalf("unexpected consume-count info chat: %+v", info)
	}
	persisted, err := accounts.Load("item-use-consume-count")
	if err != nil {
		t.Fatalf("load persisted consume-count item-use account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, []inventory.ItemInstance{{ID: 455, Vnum: 27007, Count: 2, Slot: 5}}) {
		t.Fatalf("consume-count item-use persisted unexpected inventory: %+v", persisted.Characters[0].Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("consume-count item-use mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != 100 {
		t.Fatalf("consume-count item-use persisted point value: got %d want 100", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameSessionFlowItemUseEmitsTemplateAuthoredSpecialEffectBeforeInfoChat(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseSpecialFX", 0x01030586, 0x02040586, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 460, Vnum: 27010, Count: 2, Slot: 5}}
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	issuePeerTicket(t, ticketStore, "item-use-special-effect", 0x50505086, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-special-effect", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed special-effect item-use account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27010,
		Name:      "Visual Template Elixir",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 25, Message: "effect:27010", InfoMessage: "You feel warmer.", SpecialEffectType: effectproto.SpecialEffectHPUpRed},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected special-effect item-use runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-special-effect", 0x50505086)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected special-effect item-use packet error: %v", err)
	}
	if len(out) != 5 {
		t.Fatalf("expected special-effect item-use to emit use echo, point, item update, special effect, and info chat; got %d", len(out))
	}
	special, err := effectproto.DecodeSpecial(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode item-use special effect: %v", err)
	}
	if special.Type != effectproto.SpecialEffectHPUpRed || special.VID != owner.VID {
		t.Fatalf("unexpected item-use special effect: %+v", special)
	}
	info, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[4]))
	if err != nil {
		t.Fatalf("decode special-effect item-use info chat: %v", err)
	}
	if info.Type != chatproto.ChatTypeInfo || info.VID != 0 || info.Message != "You feel warmer." {
		t.Fatalf("unexpected special-effect item-use info chat: %+v", info)
	}
	persisted, err := accounts.Load("item-use-special-effect")
	if err != nil {
		t.Fatalf("load persisted special-effect item-use account: %v", err)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != 50 {
		t.Fatalf("special-effect item-use persisted point value: got %d want 50", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameSessionFlowItemUseInfoChatUsesTemplateInfoMessage(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseInfoMessage", 0x01030584, 0x02040584, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 458, Vnum: 27008, Count: 2, Slot: 5}}
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	issuePeerTicket(t, ticketStore, "item-use-info-message", 0x50505084, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-info-message", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed info-message item-use account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27008,
		Name:      "Message Template Elixir",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 25, Message: "effect:27008", InfoMessage: "You feel steadier."},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected info-message item-use runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-info-message", 0x50505084)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected info-message item-use packet error: %v", err)
	}
	if len(out) != 4 {
		t.Fatalf("expected info-message item-use to emit use echo, point, item update, info chat; got %d", len(out))
	}
	info, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode info-message item-use chat: %v", err)
	}
	if info.Type != chatproto.ChatTypeInfo || info.VID != 0 || info.Message != "You feel steadier." {
		t.Fatalf("unexpected info-message item-use chat: %+v", info)
	}
	pointChange, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode info-message item-use point-change: %v", err)
	}
	if pointChange.VID != owner.VID || pointChange.Type != bootstrapPlayerPointType || pointChange.Amount != 25 || pointChange.Value != 50 {
		t.Fatalf("unexpected info-message item-use point-change: %+v", pointChange)
	}
	persisted, err := accounts.Load("item-use-info-message")
	if err != nil {
		t.Fatalf("load persisted info-message item-use account: %v", err)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != 50 {
		t.Fatalf("info-message item-use persisted point value: got %d want 50", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameSessionFlowItemUseConsumeCountRemovesExactStackAndQuickslot(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseConsumeExact", 0x01030583, 0x02040583, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 457, Vnum: 27007, Count: 3, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 4, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	issuePeerTicket(t, ticketStore, "item-use-consume-exact", 0x50505083, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-consume-exact", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed exact consume-count item-use account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27007,
		Name:      "Exact Triple Dose Template Elixir",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 75, ConsumeCount: 3, Message: "consume:27007:x3"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected exact consume-count item-use runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-consume-exact", 0x50505083)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected exact consume-count item-use packet error: %v", err)
	}
	if len(out) != 5 {
		t.Fatalf("expected exact consume-count item-use to emit use echo, point, item del, quickslot del, info chat; got %d", len(out))
	}
	itemDel, err := itemproto.DecodeDel(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode exact consume-count item del: %v", err)
	}
	if itemDel.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("unexpected exact consume-count item del: %+v", itemDel)
	}
	quickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode exact consume-count quickslot del: %v", err)
	}
	if quickslotDel.Position != 2 {
		t.Fatalf("expected exact consume-count to delete item quickslot position 2, got %+v", quickslotDel)
	}
	info, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[4]))
	if err != nil {
		t.Fatalf("decode exact consume-count info chat: %v", err)
	}
	if info.Type != chatproto.ChatTypeInfo || info.Message != "consume:27007:x3" {
		t.Fatalf("unexpected exact consume-count info chat: %+v", info)
	}
	persisted, err := accounts.Load("item-use-consume-exact")
	if err != nil {
		t.Fatalf("load persisted exact consume-count account: %v", err)
	}
	if len(persisted.Characters[0].Inventory) != 0 {
		t.Fatalf("expected exact consume-count inventory removal, got %+v", persisted.Characters[0].Inventory)
	}
	wantQuickslots := []loginticket.Quickslot{{Position: 4, Type: quickslotproto.TypeSkill, Slot: 5}}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, wantQuickslots) {
		t.Fatalf("unexpected exact consume-count persisted quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, wantQuickslots)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != 100 {
		t.Fatalf("exact consume-count item-use persisted point value: got %d want 100", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameSessionFlowItemUseRejectsOverdrawnTemplateAuthoredCountWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseOverdraw", 0x01030582, 0x02040582, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 456, Vnum: 27007, Count: 2, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	issuePeerTicket(t, ticketStore, "item-use-overdraw", 0x50505082, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-overdraw", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed overdrawn consume-count item-use account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27007,
		Name:      "Overdraw Template Elixir",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 75, ConsumeCount: 3, Message: "must not consume"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected overdrawn consume-count item-use runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-overdraw", 0x50505082)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected overdrawn consume-count item-use packet error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected overdrawn consume-count item-use to emit no frames, got %d", len(out))
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no queued frames after overdrawn consume-count rejection, got %d", len(queued))
	}
	persisted, err := accounts.Load("item-use-overdraw")
	if err != nil {
		t.Fatalf("load persisted overdrawn consume-count item-use account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("overdrawn consume-count item-use mutated inventory: got %+v want %+v", persisted.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("overdrawn consume-count item-use mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("overdrawn consume-count item-use mutated point value: got %d want %d", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex], owner.Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameSessionFlowItemUseRejectsOverUint8TemplateMaxWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseWideMax", 0x0103058f, 0x0204058f, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 452, Vnum: 27004, Count: 2, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	issuePeerTicket(t, ticketStore, "item-use-wide-max", 0x5050508f, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-wide-max", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed over-uint8 item-use account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27004,
		Name:      "Wide Max Template Potion",
		Stackable: true,
		MaxCount:  255,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected over-uint8 item-use runtime error: %v", err)
	}
	runtime.itemTemplates[27004] = itemcatalog.Template{
		Vnum:      27004,
		Name:      "Runtime Wide Max Template Potion",
		Stackable: true,
		MaxCount:  256,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume"},
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-wide-max", 0x5050508f)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected over-uint8 item-use packet error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected over-uint8 item-use to emit no frames, got %d", len(out))
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no queued frames after over-uint8 item-use rejection, got %d", len(queued))
	}
	persisted, err := accounts.Load("item-use-wide-max")
	if err != nil {
		t.Fatalf("load persisted over-uint8 item-use account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("over-uint8 item-use mutated inventory: got %+v want %+v", persisted.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("over-uint8 item-use mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("over-uint8 item-use mutated point value: got %d want %d", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex], owner.Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameSessionFlowItemUseRejectsLockedStackWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseLocked", 0x0103054c, 0x0204054c, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 301, Vnum: 27001, Count: 2, Slot: 5, Locked: true}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	issuePeerTicket(t, ticketStore, "item-use-locked", 0x5050508c, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-locked", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed locked item-use account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Locked Template Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "template consume"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected locked item-use runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-locked", 0x5050508c)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected locked item-use packet error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected locked item-use to emit no frames, got %d", len(out))
	}
	persisted, err := accounts.Load("item-use-locked")
	if err != nil {
		t.Fatalf("load persisted locked item-use account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("locked item-use mutated inventory: got %+v want %+v", persisted.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("locked item-use mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("locked item-use mutated point value: got %d want %d", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex], owner.Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameSessionFlowItemUseRejectsOverTemplateMaxStackWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseOverMax", 0x0103059d, 0x0204059d, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 501, Vnum: 27001, Count: 201, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	issuePeerTicket(t, ticketStore, "item-use-over-max", 0x505050bd, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-over-max", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed over-template-max item-use account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Over Max Template Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected over-template-max item-use runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-over-max", 0x505050bd)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected over-template-max item-use packet error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected over-template-max item-use to emit no frames, got %d", len(out))
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no queued frames after over-template-max item-use rejection, got %d", len(queued))
	}
	persisted, err := accounts.Load("item-use-over-max")
	if err != nil {
		t.Fatalf("load persisted over-template-max item-use account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("over-template-max item-use mutated inventory: got %+v want %+v", persisted.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("over-template-max item-use mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("over-template-max item-use mutated point value: got %d want %d", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex], owner.Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameSessionFlowItemUseRejectsJobAndSexAntiFlagTemplatesWithoutMutation(t *testing.T) {
	cases := []struct {
		name    string
		login   string
		job     uint8
		raceNum uint16
		mutate  func(*itemcatalog.Template)
	}{
		{name: "anti warrior", login: "item-use-anti-warrior", job: 0, raceNum: 0, mutate: func(template *itemcatalog.Template) { template.AntiWarrior = true }},
		{name: "anti assassin", login: "item-use-anti-assassin", job: 1, raceNum: 1, mutate: func(template *itemcatalog.Template) { template.AntiAssassin = true }},
		{name: "anti sura", login: "item-use-anti-sura", job: 2, raceNum: 2, mutate: func(template *itemcatalog.Template) { template.AntiSura = true }},
		{name: "anti shaman", login: "item-use-anti-shaman", job: 3, raceNum: 3, mutate: func(template *itemcatalog.Template) { template.AntiShaman = true }},
		{name: "anti male", login: "item-use-anti-male", job: 0, raceNum: 0, mutate: func(template *itemcatalog.Template) { template.AntiMale = true }},
		{name: "anti female", login: "item-use-anti-female", job: 1, raceNum: 1, mutate: func(template *itemcatalog.Template) { template.AntiFemale = true }},
		{name: "anti stack", login: "item-use-anti-stack", job: 0, raceNum: 0, mutate: func(template *itemcatalog.Template) { template.AntiStack = true }},
		{name: "anti drop", login: "item-use-anti-drop", job: 0, raceNum: 0, mutate: func(template *itemcatalog.Template) { template.AntiDrop = true }},
		{name: "anti give", login: "item-use-anti-give", job: 0, raceNum: 0, mutate: func(template *itemcatalog.Template) { template.AntiGive = true }},
		{name: "anti sell", login: "item-use-anti-sell", job: 0, raceNum: 0, mutate: func(template *itemcatalog.Template) { template.AntiSell = true }},
	}

	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("UseRestricted", 0x0103058c+uint32(index), 0x0204058c+uint32(index), 1100, 2100, tc.raceNum, 101, 201)
			owner.Job = tc.job
			owner.RaceNum = tc.raceNum
			owner.Inventory = []inventory.ItemInstance{{ID: 401, Vnum: 27001, Count: 2, Slot: 5}}
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
			owner.Points[bootstrapPlayerPointValueIndex] = 25
			issuePeerTicket(t, ticketStore, tc.login, 0x505050ac+uint32(index), owner)
			if err := accounts.Save(accountstore.Account{Login: tc.login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatalf("seed %s item-use anti-flag account: %v", tc.name, err)
			}
			template := itemcatalog.Template{
				Vnum:      27001,
				Name:      "Restricted Template Potion",
				Stackable: true,
				MaxCount:  200,
				UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume"},
			}
			tc.mutate(&template)
			itemStore := newItemTemplateStore(t, []itemcatalog.Template{template})
			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
			if err != nil {
				t.Fatalf("unexpected %s item-use anti-flag runtime error: %v", tc.name, err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), tc.login, 0x505050ac+uint32(index))
			defer closeSessionFlow(t, flow)

			out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
			if err != nil {
				t.Fatalf("unexpected %s item-use anti-flag packet error: %v", tc.name, err)
			}
			if len(out) != 0 {
				t.Fatalf("expected %s item-use anti-flag request to fail closed without frames, got %d", tc.name, len(out))
			}
			if queued := flushServerFrames(t, flow); len(queued) != 0 {
				t.Fatalf("expected no queued frames after %s item-use anti-flag rejection, got %d", tc.name, len(queued))
			}
			persisted, err := accounts.Load(tc.login)
			if err != nil {
				t.Fatalf("load persisted %s item-use anti-flag account: %v", tc.name, err)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
				t.Fatalf("%s item-use anti-flag rejection mutated inventory: got %+v want %+v", tc.name, persisted.Characters[0].Inventory, owner.Inventory)
			}
			if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
				t.Fatalf("%s item-use anti-flag rejection mutated quickslots: got %+v want %+v", tc.name, persisted.Characters[0].Quickslots, owner.Quickslots)
			}
			if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
				t.Fatalf("%s item-use anti-flag rejection mutated point value: got %d want %d", tc.name, persisted.Characters[0].Points[bootstrapPlayerPointValueIndex], owner.Points[bootstrapPlayerPointValueIndex])
			}
		})
	}
}

func TestGameSessionFlowItemUseToItemFullMergeDeletesOnlySourceItemQuickslotAndSkipsUseEffect(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemFull", 0x0103055c, 0x0204055c, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 201, Vnum: 27001, Count: 7, Slot: 5},
		{ID: 202, Vnum: 27001, Count: 8, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
		{Position: 4, Type: quickslotproto.TypeItem, Slot: 6},
	}
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	issuePeerTicket(t, ticketStore, "item-use-to-item-full", 0x5050509c, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-to-item-full", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed item-use-to-item full account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Template Potion",
		Stackable: true,
		MaxCount:  15,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not run"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected item-use-to-item full runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-to-item-full", 0x5050509c)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected item-use-to-item full packet error: %v", err)
	}
	if len(out) != 3 {
		t.Fatalf("expected full item-use-to-item to emit source delete, target update, and source quickslot delete only, got %d", len(out))
	}
	sourceDel, err := itemproto.DecodeDel(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode full item-use-to-item source delete: %v", err)
	}
	if sourceDel.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("unexpected full item-use-to-item source delete: %+v", sourceDel)
	}
	targetUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode full item-use-to-item target update: %v", err)
	}
	if targetUpdate.Position != itemproto.InventoryPosition(6) || targetUpdate.Count != 15 {
		t.Fatalf("unexpected full item-use-to-item target update: %+v", targetUpdate)
	}
	quickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode full item-use-to-item quickslot delete: %v", err)
	}
	if quickslotDel.Position != 2 {
		t.Fatalf("expected full item-use-to-item to delete only source item quickslot position 2, got %+v", quickslotDel)
	}
	persisted, err := accounts.Load("item-use-to-item-full")
	if err != nil {
		t.Fatalf("load persisted item-use-to-item full account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{{ID: 202, Vnum: 27001, Count: 15, Slot: 6}}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, wantInventory) {
		t.Fatalf("unexpected persisted full item-use-to-item inventory: got %+v want %+v", persisted.Characters[0].Inventory, wantInventory)
	}
	wantQuickslots := []loginticket.Quickslot{
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
		{Position: 4, Type: quickslotproto.TypeItem, Slot: 6},
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, wantQuickslots) {
		t.Fatalf("expected full item-use-to-item to delete only source item quickslot, got %+v", persisted.Characters[0].Quickslots)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("expected drag-to-item to skip use_effect point mutation, got %d want %d", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex], owner.Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameSessionFlowItemUseToItemFullMergeRefreshesOmittedDestinationWithTemplateFallback(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemFullUpdate", 0x0103056d, 0x0204056d, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 211, Vnum: 27031, Count: 7, Slot: 5},
		{ID: 212, Vnum: 27031, Count: 8, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
		{Position: 4, Type: quickslotproto.TypeItem, Slot: 6},
	}
	issuePeerTicket(t, ticketStore, "item-use-to-item-full-update", 0x5050506d, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-to-item-full-update", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed full-update item-use-to-item account: %v", err)
	}
	template := itemcatalog.Template{
		Vnum:      27031,
		Name:      "Socketed Merge Potion",
		Stackable: true,
		MaxCount:  15,
		Sockets:   itemcatalog.SocketValues{17, -29, 41},
		Attributes: itemcatalog.AttributeValues{
			{Type: 6, Value: 77},
			{Type: 12, Value: -13},
		},
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{template})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected full-update item-use-to-item runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-to-item-full-update", 0x5050506d)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected full-update item-use-to-item packet error: %v", err)
	}
	if len(out) != 3 {
		t.Fatalf("expected full item-use-to-item to emit source delete, target update, and source quickslot delete, got %d", len(out))
	}
	sourceDel, err := itemproto.DecodeDel(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode full-update item-use-to-item source delete: %v", err)
	}
	if sourceDel.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("unexpected full-update item-use-to-item source delete: %+v", sourceDel)
	}
	targetUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode full-update item-use-to-item target update: %v", err)
	}
	if targetUpdate.Position != itemproto.InventoryPosition(6) || targetUpdate.Count != 15 {
		t.Fatalf("unexpected full-update item-use-to-item target update: %+v", targetUpdate)
	}
	wantSockets := [itemproto.ItemSocketCount]int32{17, -29, 41}
	if targetUpdate.Sockets != wantSockets {
		t.Fatalf("expected omitted-destination full merge ITEM_UPDATE sockets to keep template fallback %+v, got %+v", wantSockets, targetUpdate.Sockets)
	}
	wantAttributes := [itemproto.ItemAttributeCount]itemproto.Attribute{{Type: 6, Value: 77}, {Type: 12, Value: -13}}
	if targetUpdate.Attributes != wantAttributes {
		t.Fatalf("expected omitted-destination full merge ITEM_UPDATE attributes to keep template fallback %+v, got %+v", wantAttributes, targetUpdate.Attributes)
	}
	quickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode full-update item-use-to-item quickslot delete: %v", err)
	}
	if quickslotDel.Position != 2 {
		t.Fatalf("expected full-update item-use-to-item to delete only source item quickslot position 2, got %+v", quickslotDel)
	}
	persisted, err := accounts.Load("item-use-to-item-full-update")
	if err != nil {
		t.Fatalf("load persisted full-update item-use-to-item account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{{ID: 212, Vnum: 27031, Count: 15, Slot: 6}}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, wantInventory) {
		t.Fatalf("unexpected persisted full-update item-use-to-item inventory: got %+v want %+v", persisted.Characters[0].Inventory, wantInventory)
	}
	wantQuickslots := []loginticket.Quickslot{
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
		{Position: 4, Type: quickslotproto.TypeItem, Slot: 6},
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, wantQuickslots) {
		t.Fatalf("expected full-update item-use-to-item to delete only source item quickslot, got %+v", persisted.Characters[0].Quickslots)
	}
}

func TestGameSessionFlowItemUseToItemPartialMergePreservesSourceAndTargetQuickslots(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemPartial", 0x0103053c, 0x0204053c, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 201, Vnum: 27001, Count: 7, Slot: 5},
		{ID: 202, Vnum: 27001, Count: 8, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 4, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 5, Type: quickslotproto.TypeSkill, Slot: 6},
	}
	issuePeerTicket(t, ticketStore, "item-use-to-item-partial", 0x5050507c, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-to-item-partial", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed item-use-to-item partial account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Template Potion",
		Stackable: true,
		MaxCount:  10,
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected item-use-to-item partial runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-to-item-partial", 0x5050507c)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected item-use-to-item partial packet error: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected partial item-use-to-item to emit source and target updates only, got %d", len(out))
	}
	sourceUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode partial item-use-to-item source update: %v", err)
	}
	if sourceUpdate.Position != itemproto.InventoryPosition(5) || sourceUpdate.Count != 5 {
		t.Fatalf("unexpected partial item-use-to-item source update: %+v", sourceUpdate)
	}
	targetUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode partial item-use-to-item target update: %v", err)
	}
	if targetUpdate.Position != itemproto.InventoryPosition(6) || targetUpdate.Count != 10 {
		t.Fatalf("unexpected partial item-use-to-item target update: %+v", targetUpdate)
	}
	persisted, err := accounts.Load("item-use-to-item-partial")
	if err != nil {
		t.Fatalf("load persisted item-use-to-item partial account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{
		{ID: 201, Vnum: 27001, Count: 5, Slot: 5},
		{ID: 202, Vnum: 27001, Count: 10, Slot: 6},
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, wantInventory) {
		t.Fatalf("unexpected persisted partial item-use-to-item inventory: got %+v want %+v", persisted.Characters[0].Inventory, wantInventory)
	}
	wantQuickslots := []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 4, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 5, Type: quickslotproto.TypeSkill, Slot: 6},
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, wantQuickslots) {
		t.Fatalf("expected partial item-use-to-item to preserve source and target quickslots, got %+v", persisted.Characters[0].Quickslots)
	}
}

func TestGameSessionFlowItemUseToItemRejectsOverUint8TemplateMaxWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemWideMax", 0x0103058e, 0x0204058e, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 211, Vnum: 27001, Count: 7, Slot: 5},
		{ID: 212, Vnum: 27001, Count: 8, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "uit-wide-max", 0x5050508e, owner)
	if err := accounts.Save(accountstore.Account{Login: "uit-wide-max", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed item-use-to-item over-uint8 template max account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Wide Max Template Potion",
		Stackable: true,
		MaxCount:  255,
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected item-use-to-item over-uint8 template max runtime error: %v", err)
	}
	runtime.itemTemplates[27001] = itemcatalog.Template{Vnum: 27001, Name: "Runtime Wide Max Template Potion", Stackable: true, MaxCount: 256}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "uit-wide-max", 0x5050508e)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected item-use-to-item over-uint8 template max packet error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected over-uint8 source template ITEM_USE_TO_ITEM to emit no frames, got %d", len(out))
	}
	persisted, err := accounts.Load("uit-wide-max")
	if err != nil {
		t.Fatalf("load persisted item-use-to-item over-uint8 template max account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("over-uint8 source template ITEM_USE_TO_ITEM mutated inventory: got %+v want %+v", persisted.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("over-uint8 source template ITEM_USE_TO_ITEM mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
}

func TestGameSessionFlowItemUseToItemRejectsMismatchedSourceTemplateWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemMismatch", 0x0103057d, 0x0204057d, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 201, Vnum: 27001, Count: 7, Slot: 5},
		{ID: 202, Vnum: 27001, Count: 8, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "uit-mismatched-template", 0x5050503d, owner)
	if err := accounts.Save(accountstore.Account{Login: "uit-mismatched-template", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed item-use-to-item mismatched-template account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Template Potion",
		Stackable: true,
		MaxCount:  10,
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected item-use-to-item mismatched-template runtime error: %v", err)
	}
	runtime.itemTemplates[27001] = itemcatalog.Template{Vnum: 27002, Name: "Mismatched Runtime Template Potion", Stackable: true, MaxCount: 10}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "uit-mismatched-template", 0x5050503d)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected item-use-to-item mismatched-template packet error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected mismatched source template ITEM_USE_TO_ITEM to emit no frames, got %d", len(out))
	}
	persisted, err := accounts.Load("uit-mismatched-template")
	if err != nil {
		t.Fatalf("load persisted item-use-to-item mismatched-template account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("mismatched source template ITEM_USE_TO_ITEM mutated inventory: got %+v want %+v", persisted.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("mismatched source template ITEM_USE_TO_ITEM mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
}

func TestGameSessionFlowItemUseToItemRejectsMissingSourceTemplateWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemMissingTemplate", 0x0103057c, 0x0204057c, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 201, Vnum: 27001, Count: 7, Slot: 5},
		{ID: 202, Vnum: 27001, Count: 8, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "uit-missing-template", 0x5050503c, owner)
	if err := accounts.Save(accountstore.Account{Login: "uit-missing-template", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed item-use-to-item missing-template account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27002,
		Name:      "Unrelated Template Potion",
		Stackable: true,
		MaxCount:  10,
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected item-use-to-item missing-template runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "uit-missing-template", 0x5050503c)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected item-use-to-item missing-template packet error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected missing source template ITEM_USE_TO_ITEM to emit no frames, got %d", len(out))
	}
	persisted, err := accounts.Load("uit-missing-template")
	if err != nil {
		t.Fatalf("load persisted item-use-to-item missing-template account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("missing source template ITEM_USE_TO_ITEM mutated inventory: got %+v want %+v", persisted.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("missing source template ITEM_USE_TO_ITEM mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
}

func TestGameSessionFlowItemUseToItemRejectsAuthoredAntiStackTemplateWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemAntiStack", 0x010305bd, 0x020405bd, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 201, Vnum: 27001, Count: 7, Slot: 5},
		{ID: 202, Vnum: 27001, Count: 8, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 4, Type: quickslotproto.TypeItem, Slot: 6},
	}
	issuePeerTicket(t, ticketStore, "uit-anti-stack", 0x505050bd, owner)
	if err := accounts.Save(accountstore.Account{Login: "uit-anti-stack", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed anti-stack item-use-to-item account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Anti Stack Potion",
		Stackable: true,
		MaxCount:  20,
		AntiStack: true,
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected anti-stack item-use-to-item runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "uit-anti-stack", 0x505050bd)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected anti-stack item-use-to-item packet error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected anti-stack ITEM_USE_TO_ITEM to emit no frames, got %d", len(out))
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no queued frames after anti-stack ITEM_USE_TO_ITEM rejection, got %d", len(queued))
	}
	persisted, err := accounts.Load("uit-anti-stack")
	if err != nil {
		t.Fatalf("load persisted anti-stack item-use-to-item account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("anti-stack ITEM_USE_TO_ITEM mutated inventory: got %+v want %+v", persisted.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("anti-stack ITEM_USE_TO_ITEM mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
}

func TestGameSessionFlowItemUseToItemPartialMergePreservesAllTargetItemQuickslots(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemPartialMultiQS", 0x010305ac, 0x020405ac, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 201, Vnum: 27001, Count: 7, Slot: 5},
		{ID: 202, Vnum: 27001, Count: 8, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 4, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 6, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 7, Type: quickslotproto.TypeSkill, Slot: 6},
	}
	issuePeerTicket(t, ticketStore, "uit-partial-multi", 0x505050ac, owner)
	if err := accounts.Save(accountstore.Account{Login: "uit-partial-multi", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed partial multi-quickslot item-use-to-item account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Template Potion",
		Stackable: true,
		MaxCount:  10,
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected partial multi-quickslot item-use-to-item runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "uit-partial-multi", 0x505050ac)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected partial multi-quickslot item-use-to-item packet error: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected partial merge to emit source and target updates only, got %d", len(out))
	}
	sourceUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode partial multi-quickslot source update: %v", err)
	}
	if sourceUpdate.Position != itemproto.InventoryPosition(5) || sourceUpdate.Count != 5 {
		t.Fatalf("unexpected partial multi-quickslot source update: %+v", sourceUpdate)
	}
	targetUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode partial multi-quickslot target update: %v", err)
	}
	if targetUpdate.Position != itemproto.InventoryPosition(6) || targetUpdate.Count != 10 {
		t.Fatalf("unexpected partial multi-quickslot target update: %+v", targetUpdate)
	}
	persisted, err := accounts.Load("uit-partial-multi")
	if err != nil {
		t.Fatalf("load partial multi-quickslot item-use-to-item account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{
		{ID: 201, Vnum: 27001, Count: 5, Slot: 5},
		{ID: 202, Vnum: 27001, Count: 10, Slot: 6},
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, wantInventory) {
		t.Fatalf("unexpected persisted partial multi-quickslot inventory: got %+v want %+v", persisted.Characters[0].Inventory, wantInventory)
	}
	wantQuickslots := []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 4, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 6, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 7, Type: quickslotproto.TypeSkill, Slot: 6},
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, wantQuickslots) {
		t.Fatalf("unexpected persisted partial multi-quickslot quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, wantQuickslots)
	}
}

func TestGameSessionFlowItemUseToItemFullMergeDeletesAllSourceItemQuickslots(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemMultiQS", 0x0103059c, 0x0204059c, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 201, Vnum: 27001, Count: 5, Slot: 5},
		{ID: 202, Vnum: 27001, Count: 10, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 4, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 5, Type: quickslotproto.TypeSkill, Slot: 5},
		{Position: 6, Type: quickslotproto.TypeItem, Slot: 6},
	}
	issuePeerTicket(t, ticketStore, "item-use-to-item-multi-qs", 0x5050509c, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-to-item-multi-qs", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed multi-quickslot item-use-to-item account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Template Potion",
		Stackable: true,
		MaxCount:  15,
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected multi-quickslot item-use-to-item runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-to-item-multi-qs", 0x5050509c)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected multi-quickslot item-use-to-item packet error: %v", err)
	}
	if len(out) != 4 {
		t.Fatalf("expected full item-use-to-item merge to emit source delete, target update, and two source quickslot deletes, got %d", len(out))
	}
	sourceDel, err := itemproto.DecodeDel(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode multi-quickslot item-use-to-item source delete: %v", err)
	}
	if sourceDel.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("unexpected multi-quickslot item-use-to-item source delete: %+v", sourceDel)
	}
	targetUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode multi-quickslot item-use-to-item target update: %v", err)
	}
	if targetUpdate.Position != itemproto.InventoryPosition(6) || targetUpdate.Count != 15 {
		t.Fatalf("unexpected multi-quickslot item-use-to-item target update: %+v", targetUpdate)
	}
	firstQuickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode first multi-quickslot item-use-to-item quickslot delete: %v", err)
	}
	secondQuickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode second multi-quickslot item-use-to-item quickslot delete: %v", err)
	}
	if firstQuickslotDel.Position != 2 || secondQuickslotDel.Position != 4 {
		t.Fatalf("expected source item quickslot positions 2 and 4 to be deleted in order, got %+v and %+v", firstQuickslotDel, secondQuickslotDel)
	}

	persisted, err := accounts.Load("item-use-to-item-multi-qs")
	if err != nil {
		t.Fatalf("load multi-quickslot item-use-to-item account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{{ID: 202, Vnum: 27001, Count: 15, Slot: 6}}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, wantInventory) {
		t.Fatalf("unexpected persisted multi-quickslot item-use-to-item inventory: got %+v want %+v", persisted.Characters[0].Inventory, wantInventory)
	}
	wantQuickslots := []loginticket.Quickslot{
		{Position: 5, Type: quickslotproto.TypeSkill, Slot: 5},
		{Position: 6, Type: quickslotproto.TypeItem, Slot: 6},
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, wantQuickslots) {
		t.Fatalf("unexpected persisted multi-quickslot item-use-to-item quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, wantQuickslots)
	}
}

func TestGameSessionFlowItemUseStaleAfterReclaimIsSelfLocalOnly(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseItemStale", 0x0103054d, 0x0204054d, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 203, Vnum: 27001, Count: 3, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	issuePeerTicket(t, ticketStore, "item-use-stale", 0x5050504d, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-stale", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed stale item-use account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Template Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "stale template consume", SpecialEffectType: effectproto.SpecialEffectHPUpRed},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected stale item-use runtime error: %v", err)
	}
	staleFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-stale", 0x5050504d)
	closeSessionFlow(t, staleFlow)

	issuePeerTicket(t, ticketStore, "item-use-stale", 0x5050504e, owner)
	replacementFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-stale", 0x5050504e)
	defer closeSessionFlow(t, replacementFlow)
	watcher := peerVisibilityCharacter("StaleFXWatcher", 0x0103094d, 0x0204094d, 1200, 2200, 0, 102, 202)
	watcherPending := newPendingServerFrames()
	watcherID, _ := runtime.sharedWorld.Join(watcher, watcherPending, nil)
	if watcherID == 0 {
		t.Fatal("could not join stale-use watcher")
	}
	defer runtime.sharedWorld.Leave(watcherID)
	_ = watcherPending.flush()

	staleOut, err := staleFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected stale item-use packet error: %v", err)
	}
	if len(staleOut) != 5 {
		t.Fatalf("expected stale item-use self-local burst with effect, got %d", len(staleOut))
	}
	if q := watcherPending.flush(); len(q) != 0 {
		t.Fatalf("stale item-use queued %d peer frames", len(q))
	}
	if special, err := effectproto.DecodeSpecial(decodeSingleFrame(t, staleOut[3])); err != nil || special.Type != effectproto.SpecialEffectHPUpRed || special.VID != owner.VID {
		t.Fatalf("unexpected stale self effect %+v: %v", special, err)
	}
	if useEcho, err := itemproto.DecodeUse(decodeSingleFrame(t, staleOut[0])); err != nil || useEcho.Position != itemproto.InventoryPosition(5) || useEcho.Vnum != 27001 {
		t.Fatalf("unexpected stale item-use echo: %+v err=%v", useEcho, err)
	}
	stalePointChange, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, staleOut[1]))
	if err != nil {
		t.Fatalf("decode stale item-use point change: %v", err)
	}
	if stalePointChange.VID != owner.VID || stalePointChange.Type != bootstrapPlayerPointType || stalePointChange.Amount != 50 || stalePointChange.Value != 75 {
		t.Fatalf("unexpected stale item-use point change: %+v", stalePointChange)
	}
	staleItemSet, err := itemproto.DecodeUpdate(decodeSingleFrame(t, staleOut[2]))
	if err != nil {
		t.Fatalf("decode stale item-use item update: %v", err)
	}
	if staleItemSet.Position != itemproto.InventoryPosition(5) || staleItemSet.Count != 2 {
		t.Fatalf("unexpected stale item-use item update: %+v", staleItemSet)
	}
	staleInfoChat, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, staleOut[4]))
	if err != nil {
		t.Fatalf("decode stale item-use info chat: %v", err)
	}
	if staleInfoChat.Type != chatproto.ChatTypeInfo || staleInfoChat.VID != 0 || staleInfoChat.Message != "stale template consume" {
		t.Fatalf("unexpected stale item-use info chat: %+v", staleInfoChat)
	}
	persisted, err := accounts.Load("item-use-stale")
	if err != nil {
		t.Fatalf("load stale item-use account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("expected stale item-use to leave authoritative inventory unchanged, got %+v", persisted.Characters[0].Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("expected stale item-use to leave authoritative quickslots unchanged, got %+v", persisted.Characters[0].Quickslots)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("expected stale item-use to leave authoritative points unchanged, got %d", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex])
	}

	replacementOut, err := replacementFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected replacement item-use packet error: %v", err)
	}
	if len(replacementOut) != 5 {
		t.Fatalf("expected replacement owner to still see original partial-stack item-use after stale local use, got %d frames", len(replacementOut))
	}
	if q := watcherPending.flush(); len(q) != 1 {
		t.Fatalf("replacement item-use queued %d peer frames", len(q))
	}
	replacementItemSet, err := itemproto.DecodeUpdate(decodeSingleFrame(t, replacementOut[2]))
	if err != nil {
		t.Fatalf("decode replacement item-use item update: %v", err)
	}
	if replacementItemSet.Position != itemproto.InventoryPosition(5) || replacementItemSet.Count != 2 {
		t.Fatalf("expected replacement owner to consume from unchanged authoritative stack, got %+v", replacementItemSet)
	}
}

func TestGameSessionFlowItemUseToItemStaleAfterReclaimIsSelfLocalOnly(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemStale", 0x0103054c, 0x0204054c, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 201, Vnum: 27001, Count: 5, Slot: 5},
		{ID: 202, Vnum: 27001, Count: 10, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "item-use-to-item-stale", 0x5050508c, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-to-item-stale", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed stale item-use-to-item account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Template Potion",
		Stackable: true,
		MaxCount:  15,
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected stale item-use-to-item runtime error: %v", err)
	}
	staleFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-to-item-stale", 0x5050508c)
	closeSessionFlow(t, staleFlow)

	issuePeerTicket(t, ticketStore, "item-use-to-item-stale", 0x5050508d, owner)
	replacementFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-to-item-stale", 0x5050508d)
	defer closeSessionFlow(t, replacementFlow)

	staleOut, err := staleFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected stale item-use-to-item packet error: %v", err)
	}
	if len(staleOut) != 3 {
		t.Fatalf("expected stale item-use-to-item to emit self-local source delete, target update, and source quickslot delete only, got %d", len(staleOut))
	}
	staleSourceDel, err := itemproto.DecodeDel(decodeSingleFrame(t, staleOut[0]))
	if err != nil {
		t.Fatalf("decode stale item-use-to-item source delete: %v", err)
	}
	if staleSourceDel.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("unexpected stale item-use-to-item source delete: %+v", staleSourceDel)
	}
	staleTargetUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, staleOut[1]))
	if err != nil {
		t.Fatalf("decode stale item-use-to-item target update: %v", err)
	}
	if staleTargetUpdate.Position != itemproto.InventoryPosition(6) || staleTargetUpdate.Count != 15 {
		t.Fatalf("unexpected stale item-use-to-item target update: %+v", staleTargetUpdate)
	}
	staleQuickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, staleOut[2]))
	if err != nil {
		t.Fatalf("decode stale item-use-to-item quickslot delete: %v", err)
	}
	if staleQuickslotDel.Position != 2 {
		t.Fatalf("expected stale item-use-to-item to delete only source item quickslot position 2 locally, got %+v", staleQuickslotDel)
	}
	persisted, err := accounts.Load("item-use-to-item-stale")
	if err != nil {
		t.Fatalf("load stale item-use-to-item account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("expected stale item-use-to-item to leave authoritative inventory unchanged, got %+v", persisted.Characters[0].Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("expected stale item-use-to-item to leave authoritative quickslots unchanged, got %+v", persisted.Characters[0].Quickslots)
	}

	replacementOut, err := replacementFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected replacement item-use-to-item packet error: %v", err)
	}
	if len(replacementOut) != 3 {
		t.Fatalf("expected replacement owner to still see the original full merge after stale local use, got %d frames", len(replacementOut))
	}
	replacementTargetUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, replacementOut[1]))
	if err != nil {
		t.Fatalf("decode replacement item-use-to-item target update: %v", err)
	}
	if replacementTargetUpdate.Position != itemproto.InventoryPosition(6) || replacementTargetUpdate.Count != 15 {
		t.Fatalf("expected replacement owner to merge from unchanged authoritative state, got %+v", replacementTargetUpdate)
	}
}

func TestGameSessionFlowItemUseToItemFullMergeDeletesOnlySourceItemQuickslots(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemFullQS", 0x0103054d, 0x0204054d, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 231, Vnum: 27001, Count: 4, Slot: 5},
		{ID: 232, Vnum: 27001, Count: 6, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
		{Position: 4, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 5, Type: quickslotproto.TypeItem, Slot: 5},
	}
	issuePeerTicket(t, ticketStore, "item-use-to-item-full-qs", 0x5050508e, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-to-item-full-qs", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed item-use-to-item full quickslot account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Template Potion",
		Stackable: true,
		MaxCount:  10,
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected item-use-to-item full quickslot runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-to-item-full-qs", 0x5050508e)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected item-use-to-item full quickslot packet error: %v", err)
	}
	if len(out) != 4 {
		t.Fatalf("expected full merge to emit source delete, target update, and two source item quickslot deletes, got %d", len(out))
	}
	sourceDel, err := itemproto.DecodeDel(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode full merge source delete: %v", err)
	}
	if sourceDel.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("unexpected full merge source delete: %+v", sourceDel)
	}
	targetUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode full merge target update: %v", err)
	}
	if targetUpdate.Position != itemproto.InventoryPosition(6) || targetUpdate.Count != 10 {
		t.Fatalf("unexpected full merge target update: %+v", targetUpdate)
	}
	quickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode first full merge quickslot delete: %v", err)
	}
	if quickslotDel.Position != 2 {
		t.Fatalf("expected source item quickslot position 2 deleted first, got %+v", quickslotDel)
	}
	quickslotDel, err = quickslotproto.DecodeDel(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode second full merge quickslot delete: %v", err)
	}
	if quickslotDel.Position != 5 {
		t.Fatalf("expected source item quickslot position 5 deleted second, got %+v", quickslotDel)
	}

	persisted, err := accounts.Load("item-use-to-item-full-qs")
	if err != nil {
		t.Fatalf("load persisted item-use-to-item full quickslot account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{{ID: 232, Vnum: 27001, Count: 10, Slot: 6}}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, wantInventory) {
		t.Fatalf("expected full merge inventory persisted, got %+v want %+v", persisted.Characters[0].Inventory, wantInventory)
	}
	wantQuickslots := []loginticket.Quickslot{
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
		{Position: 4, Type: quickslotproto.TypeItem, Slot: 6},
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, wantQuickslots) {
		t.Fatalf("expected full merge to delete only source item quickslots, got %+v want %+v", persisted.Characters[0].Quickslots, wantQuickslots)
	}
}

func TestGameSessionFlowItemUseToItemStalePartialMergeAfterReclaimIsSelfLocalOnly(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemStalePartial", 0x0103054b, 0x0204054b, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 211, Vnum: 27001, Count: 7, Slot: 5},
		{ID: 212, Vnum: 27001, Count: 8, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 4, Type: quickslotproto.TypeItem, Slot: 6},
	}
	issuePeerTicket(t, ticketStore, "item-use-to-item-stale-partial", 0x5050508b, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-to-item-stale-partial", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed stale partial item-use-to-item account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Template Potion",
		Stackable: true,
		MaxCount:  10,
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected stale partial item-use-to-item runtime error: %v", err)
	}
	staleFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-to-item-stale-partial", 0x5050508b)
	closeSessionFlow(t, staleFlow)

	issuePeerTicket(t, ticketStore, "item-use-to-item-stale-partial", 0x5050508a, owner)
	replacementFlow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-to-item-stale-partial", 0x5050508a)
	defer closeSessionFlow(t, replacementFlow)

	staleOut, err := staleFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected stale partial item-use-to-item packet error: %v", err)
	}
	if len(staleOut) != 2 {
		t.Fatalf("expected stale partial item-use-to-item to emit self-local source and target updates only, got %d", len(staleOut))
	}
	staleSourceUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, staleOut[0]))
	if err != nil {
		t.Fatalf("decode stale partial item-use-to-item source update: %v", err)
	}
	if staleSourceUpdate.Position != itemproto.InventoryPosition(5) || staleSourceUpdate.Count != 5 {
		t.Fatalf("unexpected stale partial item-use-to-item source update: %+v", staleSourceUpdate)
	}
	staleTargetUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, staleOut[1]))
	if err != nil {
		t.Fatalf("decode stale partial item-use-to-item target update: %v", err)
	}
	if staleTargetUpdate.Position != itemproto.InventoryPosition(6) || staleTargetUpdate.Count != 10 {
		t.Fatalf("unexpected stale partial item-use-to-item target update: %+v", staleTargetUpdate)
	}
	persisted, err := accounts.Load("item-use-to-item-stale-partial")
	if err != nil {
		t.Fatalf("load stale partial item-use-to-item account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("expected stale partial item-use-to-item to leave authoritative inventory unchanged, got %+v", persisted.Characters[0].Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("expected stale partial item-use-to-item to leave authoritative quickslots unchanged, got %+v", persisted.Characters[0].Quickslots)
	}

	replacementOut, err := replacementFlow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{Source: itemproto.InventoryPosition(5), Target: itemproto.InventoryPosition(6)})))
	if err != nil {
		t.Fatalf("unexpected replacement partial item-use-to-item packet error: %v", err)
	}
	if len(replacementOut) != 2 {
		t.Fatalf("expected replacement owner to still see the original partial merge after stale local use, got %d frames", len(replacementOut))
	}
	replacementSourceUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, replacementOut[0]))
	if err != nil {
		t.Fatalf("decode replacement partial item-use-to-item source update: %v", err)
	}
	if replacementSourceUpdate.Position != itemproto.InventoryPosition(5) || replacementSourceUpdate.Count != 5 {
		t.Fatalf("expected replacement owner source to merge from unchanged authoritative state, got %+v", replacementSourceUpdate)
	}
	replacementTargetUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, replacementOut[1]))
	if err != nil {
		t.Fatalf("decode replacement partial item-use-to-item target update: %v", err)
	}
	if replacementTargetUpdate.Position != itemproto.InventoryPosition(6) || replacementTargetUpdate.Count != 10 {
		t.Fatalf("expected replacement owner target to merge from unchanged authoritative state, got %+v", replacementTargetUpdate)
	}
}

func TestGameSessionFlowItemUsePartialStackEmitsUseEchoBeforePointAndItemUpdate(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseEchoPartial", 0x0103051f, 0x0204051f, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 108, Vnum: 27001, Count: 4, Slot: 5}}
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	issuePeerTicket(t, ticketStore, "item-use-echo-partial", 0x5050505f, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-echo-partial", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed item-use echo partial owner account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Template Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "template consume"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected item-use echo partial runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-echo-partial", 0x5050505f)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected item-use echo partial packet error: %v", err)
	}
	if len(out) != 4 {
		t.Fatalf("expected item-use partial stack to emit use echo, point change, item update, and info chat, got %d", len(out))
	}
	useEcho, err := itemproto.DecodeUse(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode item-use echo frame: %v", err)
	}
	if useEcho.Position != itemproto.InventoryPosition(5) || useEcho.CharacterVID != owner.VID || useEcho.VictimVID != owner.VID || useEcho.Vnum != 27001 {
		t.Fatalf("unexpected item-use echo packet: %+v", useEcho)
	}
	pointChange, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode item-use echo point change: %v", err)
	}
	if pointChange.VID != owner.VID || pointChange.Type != bootstrapPlayerPointType || pointChange.Amount != 50 || pointChange.Value != 75 {
		t.Fatalf("unexpected item-use echo point change: %+v", pointChange)
	}
	itemUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode item-use echo item update: %v", err)
	}
	if itemUpdate.Position != itemproto.InventoryPosition(5) || itemUpdate.Count != 3 {
		t.Fatalf("unexpected item-use echo item update: %+v", itemUpdate)
	}
	infoChat, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode item-use echo info chat: %v", err)
	}
	if infoChat.Type != chatproto.ChatTypeInfo || infoChat.VID != 0 || infoChat.Message != "template consume" {
		t.Fatalf("unexpected item-use echo info chat: %+v", infoChat)
	}
}

func TestGameSessionFlowItemUsePartialStackEmitsItemUpdateInsteadOfFullSet(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UsePartialUpdate", 0x0103051e, 0x0204051e, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 107, Vnum: 27001, Count: 4, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	issuePeerTicket(t, ticketStore, "item-use-partial-update", 0x5050505e, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-partial-update", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed item-use partial-update owner account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Template Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "template consume"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected item-use partial-update runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-partial-update", 0x5050505e)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected item-use partial-update packet error: %v", err)
	}
	if len(out) != 4 {
		t.Fatalf("expected item-use partial stack to emit use echo, point change, item update, and info chat only, got %d", len(out))
	}
	if useEcho, err := itemproto.DecodeUse(decodeSingleFrame(t, out[0])); err != nil || useEcho.Position != itemproto.InventoryPosition(5) || useEcho.Vnum != 27001 {
		t.Fatalf("unexpected item-use echo packet: %+v err=%v", useEcho, err)
	}
	pointChange, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode partial-update item-use point change: %v", err)
	}
	if pointChange.VID != owner.VID || pointChange.Type != bootstrapPlayerPointType || pointChange.Amount != 50 || pointChange.Value != 75 {
		t.Fatalf("unexpected partial-update item-use point change: %+v", pointChange)
	}
	itemUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode partial-update item-use item update: %v", err)
	}
	if itemUpdate.Position != itemproto.InventoryPosition(5) || itemUpdate.Count != 3 {
		t.Fatalf("unexpected partial-update item-use item update: %+v", itemUpdate)
	}
	infoChat, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode partial-update item-use info chat: %v", err)
	}
	if infoChat.Type != chatproto.ChatTypeInfo || infoChat.VID != 0 || infoChat.Message != "template consume" {
		t.Fatalf("unexpected partial-update item-use info chat: %+v", infoChat)
	}

	persisted, err := accounts.Load("item-use-partial-update")
	if err != nil {
		t.Fatalf("load persisted item-use partial-update account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{{ID: 107, Vnum: 27001, Count: 3, Slot: 5}}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, wantInventory) {
		t.Fatalf("expected consumed partial stack to persist decremented inventory, got %+v want %+v", persisted.Characters[0].Inventory, wantInventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("expected partial stack consume to preserve quickslots, got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
}

func TestGameSessionFlowItemUsePartialStackRefreshesItemAndPreservesQuickslot(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UsePartialStackQS", 0x0103051d, 0x0204051d, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 106, Vnum: 27001, Count: 3, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	issuePeerTicket(t, ticketStore, "item-use-partial-stack-qs", 0x5050505d, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-partial-stack-qs", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed item-use partial-stack owner account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Template Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "template consume"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected item-use partial-stack runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-partial-stack-qs", 0x5050505d)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected item-use partial-stack packet error: %v", err)
	}
	if len(out) != 4 {
		t.Fatalf("expected item-use partial stack to emit use echo, point change, item update, and info chat only, got %d", len(out))
	}
	if useEcho, err := itemproto.DecodeUse(decodeSingleFrame(t, out[0])); err != nil || useEcho.Position != itemproto.InventoryPosition(5) || useEcho.Vnum != 27001 {
		t.Fatalf("unexpected item-use echo packet: %+v err=%v", useEcho, err)
	}
	pointChange, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode partial-stack item-use point change: %v", err)
	}
	if pointChange.VID != owner.VID || pointChange.Type != bootstrapPlayerPointType || pointChange.Amount != 50 || pointChange.Value != 75 {
		t.Fatalf("unexpected partial-stack item-use point change: %+v", pointChange)
	}
	itemUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode partial-stack item-use item update: %v", err)
	}
	if itemUpdate.Position != itemproto.InventoryPosition(5) || itemUpdate.Count != 2 {
		t.Fatalf("unexpected partial-stack item-use item update: %+v", itemUpdate)
	}
	infoChat, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode partial-stack item-use info chat: %v", err)
	}
	if infoChat.Type != chatproto.ChatTypeInfo || infoChat.VID != 0 || infoChat.Message != "template consume" {
		t.Fatalf("unexpected partial-stack item-use info chat: %+v", infoChat)
	}

	persisted, err := accounts.Load("item-use-partial-stack-qs")
	if err != nil {
		t.Fatalf("load persisted item-use partial-stack account: %v", err)
	}
	wantInventory := []inventory.ItemInstance{{ID: 106, Vnum: 27001, Count: 2, Slot: 5}}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, wantInventory) {
		t.Fatalf("expected consumed partial stack to persist decremented inventory, got %+v want %+v", persisted.Characters[0].Inventory, wantInventory)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != 75 {
		t.Fatalf("expected persisted template-authored point value 75, got %d", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex])
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("expected partial stack consume to preserve quickslots, got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
}

func TestGameSessionFlowItemUseLastStackDeletesOnlyItemQuickslot(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseLastStackQS", 0x0103051c, 0x0204051c, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 105, Vnum: 27001, Count: 1, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
		{Position: 4, Type: quickslotproto.TypeItem, Slot: 5},
	}
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	issuePeerTicket(t, ticketStore, "item-use-last-stack-qs", 0x5050505c, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-last-stack-qs", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed item-use last-stack owner account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Template Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "template consume"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected item-use last-stack runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-last-stack-qs", 0x5050505c)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected item-use last-stack packet error: %v", err)
	}
	if len(out) != 6 {
		t.Fatalf("expected item-use last stack to emit use echo, point change, item delete, two quickslot deletes, and info chat, got %d", len(out))
	}
	if useEcho, err := itemproto.DecodeUse(decodeSingleFrame(t, out[0])); err != nil || useEcho.Position != itemproto.InventoryPosition(5) || useEcho.Vnum != 27001 {
		t.Fatalf("unexpected item-use last-stack echo: %+v err=%v", useEcho, err)
	}
	pointChange, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode item-use point change: %v", err)
	}
	if pointChange.VID != owner.VID || pointChange.Type != bootstrapPlayerPointType || pointChange.Amount != 50 || pointChange.Value != 75 {
		t.Fatalf("unexpected item-use point change: %+v", pointChange)
	}
	itemDel, err := itemproto.DecodeDel(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode item-use item del: %v", err)
	}
	if itemDel.Position != itemproto.InventoryPosition(5) {
		t.Fatalf("unexpected item-use item del: %+v", itemDel)
	}
	quickslotDel, err := quickslotproto.DecodeDel(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode first item-use quickslot del: %v", err)
	}
	if quickslotDel.Position != 2 {
		t.Fatalf("expected first item quickslot position 2 to be deleted, got %+v", quickslotDel)
	}
	quickslotDel, err = quickslotproto.DecodeDel(decodeSingleFrame(t, out[4]))
	if err != nil {
		t.Fatalf("decode second item-use quickslot del: %v", err)
	}
	if quickslotDel.Position != 4 {
		t.Fatalf("expected second item quickslot position 4 to be deleted, got %+v", quickslotDel)
	}
	infoChat, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[5]))
	if err != nil {
		t.Fatalf("decode item-use info chat: %v", err)
	}
	if infoChat.Type != chatproto.ChatTypeInfo || infoChat.VID != 0 || infoChat.Message != "template consume" {
		t.Fatalf("unexpected item-use info chat: %+v", infoChat)
	}

	persisted, err := accounts.Load("item-use-last-stack-qs")
	if err != nil {
		t.Fatalf("load persisted item-use last-stack account: %v", err)
	}
	if len(persisted.Characters[0].Inventory) != 0 {
		t.Fatalf("expected consumed last stack to clear persisted inventory, got %+v", persisted.Characters[0].Inventory)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != 75 {
		t.Fatalf("expected persisted template-authored point value 75, got %d", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex])
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, []loginticket.Quickslot{{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5}}) {
		t.Fatalf("expected consumed last stack to delete only item quickslots, got %+v", persisted.Characters[0].Quickslots)
	}
}

func TestGameSessionFlowItemUseSaveFailureRollsBackLiveMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseSaveFail", 0x010305f1, 0x020405f1, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{{ID: 901, Vnum: 27001, Count: 4, Slot: 5}}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	login := "item-use-save-fail"
	issuePeerTicket(t, ticketStore, login, 0x505050f1, owner)
	accounts := newDeferredFailingAccountStore(0, accountstore.Account{
		Login:      login,
		Empire:     owner.Empire,
		Characters: cloneCharacters([]loginticket.Character{owner}),
	})
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Save Fail Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected item-use save-fail runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x505050f1)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(5)})))
	if err != nil {
		t.Fatalf("unexpected item-use save-fail packet error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected save-failed ITEM_USE to emit no frames, got %d", len(out))
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected save-failed ITEM_USE to queue no frames, got %d", len(queued))
	}

	inventorySnapshot, ok := runtime.InventorySnapshot(owner.Name)
	if !ok {
		t.Fatal("expected inventory snapshot after save-failed ITEM_USE")
	}
	if len(inventorySnapshot.Inventory) != 1 || inventorySnapshot.Inventory[0] != (InventoryItemSnapshot{ID: 901, Vnum: 27001, Count: 4, Slot: 5}) {
		t.Fatalf("expected save-failed ITEM_USE to roll live inventory back, got %#v", inventorySnapshot.Inventory)
	}
	pointsSnapshot, ok := runtime.PointsSnapshot(owner.Name)
	if !ok {
		t.Fatal("expected points snapshot after save-failed ITEM_USE")
	}
	if pointsSnapshot.Points[bootstrapPlayerPointValueIndex] != 25 {
		t.Fatalf("expected save-failed ITEM_USE to roll live points back to 25, got %d", pointsSnapshot.Points[bootstrapPlayerPointValueIndex])
	}
	quickslotsSnapshot, ok := runtime.QuickslotsSnapshot(owner.Name)
	if !ok {
		t.Fatal("expected quickslots snapshot after save-failed ITEM_USE")
	}
	if len(quickslotsSnapshot.Quickslots) != 1 || quickslotsSnapshot.Quickslots[0] != (QuickslotSnapshot{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}) {
		t.Fatalf("expected save-failed ITEM_USE to keep live quickslots unchanged, got %#v", quickslotsSnapshot.Quickslots)
	}

	persisted, err := accounts.Load(login)
	if err != nil {
		t.Fatalf("load account after save-failed ITEM_USE: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("expected save-failed ITEM_USE to leave persisted inventory unchanged, got %#v", persisted.Characters[0].Inventory)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != 25 {
		t.Fatalf("expected save-failed ITEM_USE to leave persisted points unchanged, got %d", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex])
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("expected save-failed ITEM_USE to leave persisted quickslots unchanged, got %#v", persisted.Characters[0].Quickslots)
	}
}

func TestGameSessionFlowItemUseToItemSaveFailureRollsBackLiveMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemSaveFail", 0x010305f2, 0x020405f2, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 902, Vnum: 27001, Count: 2, Slot: 5},
		{ID: 903, Vnum: 27001, Count: 3, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 1, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 4, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	login := "item-use-to-item-save-fail"
	issuePeerTicket(t, ticketStore, login, 0x505050f2, owner)
	accounts := newDeferredFailingAccountStore(0, accountstore.Account{
		Login:      login,
		Empire:     owner.Empire,
		Characters: cloneCharacters([]loginticket.Character{owner}),
	})
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Save Fail Stack Potion",
		Stackable: true,
		MaxCount:  200,
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected use-to-item save-fail runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x505050f2)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{
		Source: itemproto.InventoryPosition(5),
		Target: itemproto.InventoryPosition(6),
	})))
	if err != nil {
		t.Fatalf("unexpected use-to-item save-fail packet error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected save-failed ITEM_USE_TO_ITEM to emit no frames, got %d", len(out))
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected save-failed ITEM_USE_TO_ITEM to queue no frames, got %d", len(queued))
	}

	inventorySnapshot, ok := runtime.InventorySnapshot(owner.Name)
	if !ok {
		t.Fatal("expected inventory snapshot after save-failed ITEM_USE_TO_ITEM")
	}
	wantInventory := []InventoryItemSnapshot{
		{ID: 902, Vnum: 27001, Count: 2, Slot: 5},
		{ID: 903, Vnum: 27001, Count: 3, Slot: 6},
	}
	if !reflect.DeepEqual(inventorySnapshot.Inventory, wantInventory) {
		t.Fatalf("expected save-failed ITEM_USE_TO_ITEM to roll live inventory back, got %#v", inventorySnapshot.Inventory)
	}
	quickslotsSnapshot, ok := runtime.QuickslotsSnapshot(owner.Name)
	if !ok {
		t.Fatal("expected quickslots snapshot after save-failed ITEM_USE_TO_ITEM")
	}
	wantQuickslots := []QuickslotSnapshot{
		{Position: 1, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 4, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	if !reflect.DeepEqual(quickslotsSnapshot.Quickslots, wantQuickslots) {
		t.Fatalf("expected save-failed ITEM_USE_TO_ITEM to keep live quickslots unchanged, got %#v", quickslotsSnapshot.Quickslots)
	}

	persisted, err := accounts.Load(login)
	if err != nil {
		t.Fatalf("load account after save-failed ITEM_USE_TO_ITEM: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("expected save-failed ITEM_USE_TO_ITEM to leave persisted inventory unchanged, got %#v", persisted.Characters[0].Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("expected save-failed ITEM_USE_TO_ITEM to leave persisted quickslots unchanged, got %#v", persisted.Characters[0].Quickslots)
	}
}

func TestGameSessionFlowItemUseToItemPartialMergeSaveFailureRollsBackLiveMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseToItemPartSave", 0x010305f3, 0x020405f3, 1100, 2100, 0, 101, 201)
	owner.Inventory = []inventory.ItemInstance{
		{ID: 904, Vnum: 27001, Count: 5, Slot: 5},
		{ID: 905, Vnum: 27001, Count: 198, Slot: 6},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 1, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 6},
	}
	login := "use-to-item-part-save-fail"
	issuePeerTicket(t, ticketStore, login, 0x505050f3, owner)
	accounts := newDeferredFailingAccountStore(0, accountstore.Account{
		Login:      login,
		Empire:     owner.Empire,
		Characters: cloneCharacters([]loginticket.Character{owner}),
	})
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Save Fail Partial Stack Potion",
		Stackable: true,
		MaxCount:  200,
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected partial use-to-item save-fail runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x505050f3)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUseToItem(itemproto.ClientUseToItemPacket{
		Source: itemproto.InventoryPosition(5),
		Target: itemproto.InventoryPosition(6),
	})))
	if err != nil {
		t.Fatalf("unexpected partial use-to-item save-fail packet error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected save-failed partial ITEM_USE_TO_ITEM to emit no frames, got %d", len(out))
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected save-failed partial ITEM_USE_TO_ITEM to queue no frames, got %d", len(queued))
	}

	inventorySnapshot, ok := runtime.InventorySnapshot(owner.Name)
	if !ok {
		t.Fatal("expected inventory snapshot after save-failed partial ITEM_USE_TO_ITEM")
	}
	wantInventory := []InventoryItemSnapshot{
		{ID: 904, Vnum: 27001, Count: 5, Slot: 5},
		{ID: 905, Vnum: 27001, Count: 198, Slot: 6},
	}
	if !reflect.DeepEqual(inventorySnapshot.Inventory, wantInventory) {
		t.Fatalf("expected save-failed partial ITEM_USE_TO_ITEM to roll live inventory back, got %#v", inventorySnapshot.Inventory)
	}
	quickslotsSnapshot, ok := runtime.QuickslotsSnapshot(owner.Name)
	if !ok {
		t.Fatal("expected quickslots snapshot after save-failed partial ITEM_USE_TO_ITEM")
	}
	wantQuickslots := []QuickslotSnapshot{
		{Position: 1, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 6},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 6},
	}
	if !reflect.DeepEqual(quickslotsSnapshot.Quickslots, wantQuickslots) {
		t.Fatalf("expected save-failed partial ITEM_USE_TO_ITEM to keep live quickslots unchanged, got %#v", quickslotsSnapshot.Quickslots)
	}

	persisted, err := accounts.Load(login)
	if err != nil {
		t.Fatalf("load account after save-failed partial ITEM_USE_TO_ITEM: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("expected save-failed partial ITEM_USE_TO_ITEM to leave persisted inventory unchanged, got %#v", persisted.Characters[0].Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("expected save-failed partial ITEM_USE_TO_ITEM to leave persisted quickslots unchanged, got %#v", persisted.Characters[0].Quickslots)
	}
}

func TestGameSessionFlowWeaponItemUsePacketAndSlash(t *testing.T) {
	for _, slash := range []bool{false, true} {
		t.Run(map[bool]string{false: "packet-partial", true: "slash-last"}[slash], func(t *testing.T) {
			ticketStore := loginticket.NewFileStore(t.TempDir())
			accounts := accountstore.NewFileStore(t.TempDir())
			owner := peerVisibilityCharacter("WeaponUse", 0x010305b0, 0x020405b0, 1100, 2100, 0, 101, 201)
			owner.Points[bootstrapPlayerPointValueIndex] = 25
			count := uint16(2)
			if slash {
				count = 1
			}
			owner.Equipment = []inventory.ItemInstance{
				{ID: 251, Vnum: 27001, Count: count, Equipped: true, EquipSlot: inventory.EquipmentSlotWeapon},
				{ID: 221, Vnum: 27001, Count: 2, Equipped: true, EquipSlot: inventory.EquipmentSlotUnique1},
				{ID: 231, Vnum: 27001, Count: 2, Equipped: true, EquipSlot: inventory.EquipmentSlotUnique2},
			}
			owner.Inventory = []inventory.ItemInstance{{ID: 108, Vnum: 27001, Count: 4, Slot: 5}}
			owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}, {Position: 3, Type: quickslotproto.TypeSkill, Slot: 5}}
			login := "weapon-use"
			issuePeerTicket(t, ticketStore, login, 0x505050b0, owner)
			if err := accounts.Save(accountstore.Account{Login: login, Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
				t.Fatal(err)
			}
			store := newItemTemplateStore(t, []itemcatalog.Template{{Vnum: 27001, Name: "Potion", Stackable: true, MaxCount: 200, UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "weapon consume"}}})
			runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, store, nil)
			if err != nil {
				t.Fatal(err)
			}
			flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), login, 0x505050b0)
			defer closeSessionFlow(t, flow)
			request := itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(94)})
			if slash {
				request = chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/use_item 94"})
			}
			out, err := flow.HandleClientFrame(decodeSingleFrame(t, request))
			if err != nil {
				t.Fatal(err)
			}
			wantFrames := 4
			if slash {
				wantFrames = 3
			}
			if len(out) != wantFrames {
				t.Fatalf("got %d frames, want %d", len(out), wantFrames)
			}
			i := 0
			if !slash {
				echo, err := itemproto.DecodeUse(decodeSingleFrame(t, out[i]))
				if err != nil || echo.Position != itemproto.InventoryPosition(94) || echo.CharacterVID != owner.VID || echo.VictimVID != owner.VID || echo.Vnum != 27001 {
					t.Fatalf("echo: %+v %v", echo, err)
				}
				i++
			}
			point, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[i]))
			if err != nil || point.VID != owner.VID || point.Amount != 50 || point.Value != 75 {
				t.Fatalf("point: %+v %v", point, err)
			}
			i++
			if slash {
				del, err := itemproto.DecodeDel(decodeSingleFrame(t, out[i]))
				if err != nil || del.Position != itemproto.InventoryPosition(94) {
					t.Fatalf("delete: %+v %v", del, err)
				}
			} else {
				update, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[i]))
				if err != nil || update.Position != itemproto.InventoryPosition(94) || update.Count != 1 {
					t.Fatalf("update: %+v %v", update, err)
				}
			}
			i++
			info, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[i]))
			if err != nil || info.Type != chatproto.ChatTypeInfo || info.Message != "weapon consume" {
				t.Fatalf("info: %+v %v", info, err)
			}
			if queued := flushServerFrames(t, flow); len(queued) != 0 {
				t.Fatalf("queued frames: %d", len(queued))
			}
			persisted, err := accounts.Load(login)
			if err != nil {
				t.Fatal(err)
			}
			wantEquipment := cloneCharacters([]loginticket.Character{owner})[0].Equipment
			if slash {
				wantEquipment = wantEquipment[1:]
			} else {
				wantEquipment[0].Count--
			}
			got := persisted.Characters[0]
			if !reflect.DeepEqual(got.Equipment, wantEquipment) || !reflect.DeepEqual(got.Inventory, owner.Inventory) || !reflect.DeepEqual(got.Quickslots, owner.Quickslots) || got.Points[bootstrapPlayerPointValueIndex] != 75 {
				t.Fatalf("unexpected persisted state: %+v", got)
			}
		})
	}
}

func TestGameSessionFlowItemUseConsumesUnique2WornCellAndPreservesUnique1(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseUniqueTwo", 0x010305a7, 0x020405a7, 1100, 2100, 0, 101, 201)
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	owner.Inventory = []inventory.ItemInstance{{ID: 108, Vnum: 27001, Count: 4, Slot: 5}}
	owner.Equipment = []inventory.ItemInstance{
		{ID: 221, Vnum: 27001, Count: 3, Equipped: true, EquipSlot: inventory.EquipmentSlotUnique1},
		{ID: 231, Vnum: 27001, Count: 3, Equipped: true, EquipSlot: inventory.EquipmentSlotUnique2},
	}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "item-use-unique2-partial", 0x505050a7, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-unique2-partial", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed unique2 item-use account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Template Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "template consume"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected unique2 item-use runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-unique2-partial", 0x505050a7)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(98)})))
	if err != nil {
		t.Fatalf("unexpected unique2 item-use packet error: %v", err)
	}
	if len(out) != 4 {
		t.Fatalf("expected unique2 ITEM_USE to emit use echo, point change, item update, and info chat, got %d", len(out))
	}
	useEcho, err := itemproto.DecodeUse(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode unique2 item-use echo frame: %v", err)
	}
	if useEcho.Position != itemproto.InventoryPosition(98) || useEcho.CharacterVID != owner.VID || useEcho.VictimVID != owner.VID || useEcho.Vnum != 27001 {
		t.Fatalf("unexpected unique2 item-use echo packet: %+v", useEcho)
	}
	pointChange, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode unique2 item-use point change: %v", err)
	}
	if pointChange.VID != owner.VID || pointChange.Type != bootstrapPlayerPointType || pointChange.Amount != 50 || pointChange.Value != 75 {
		t.Fatalf("unexpected unique2 item-use point change: %+v", pointChange)
	}
	itemUpdate, err := itemproto.DecodeUpdate(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode unique2 item-use item update: %v", err)
	}
	if itemUpdate.Position != itemproto.InventoryPosition(98) || itemUpdate.Count != 2 {
		t.Fatalf("unexpected unique2 item-use item update: %+v", itemUpdate)
	}
	infoChat, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[3]))
	if err != nil {
		t.Fatalf("decode unique2 item-use info chat: %v", err)
	}
	if infoChat.Type != chatproto.ChatTypeInfo || infoChat.VID != 0 || infoChat.Message != "template consume" {
		t.Fatalf("unexpected unique2 item-use info chat: %+v", infoChat)
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no queued frames after unique2 ITEM_USE, got %d", len(queued))
	}

	equipmentSnapshot, ok := runtime.EquipmentSnapshot(owner.Name)
	if !ok {
		t.Fatal("expected equipment snapshot after unique2 ITEM_USE")
	}
	wantLiveEquipment := []EquipmentItemSnapshot{
		{ID: 221, Vnum: 27001, Count: 3, EquipSlot: "unique1"},
		{ID: 231, Vnum: 27001, Count: 2, EquipSlot: "unique2"},
	}
	if !reflect.DeepEqual(equipmentSnapshot.Equipment, wantLiveEquipment) {
		t.Fatalf("unique2 ITEM_USE live equipment: got %+v want %+v", equipmentSnapshot.Equipment, wantLiveEquipment)
	}
	inventorySnapshot, ok := runtime.InventorySnapshot(owner.Name)
	if !ok {
		t.Fatal("expected inventory snapshot after unique2 ITEM_USE")
	}
	if !reflect.DeepEqual(inventorySnapshot.Inventory, []InventoryItemSnapshot{{ID: 108, Vnum: 27001, Count: 4, Slot: 5}}) {
		t.Fatalf("unique2 ITEM_USE mutated live inventory: %+v", inventorySnapshot.Inventory)
	}

	persisted, err := accounts.Load("item-use-unique2-partial")
	if err != nil {
		t.Fatalf("load persisted unique2 item-use account: %v", err)
	}
	wantEquipment := []inventory.ItemInstance{
		{ID: 221, Vnum: 27001, Count: 3, Equipped: true, EquipSlot: inventory.EquipmentSlotUnique1},
		{ID: 231, Vnum: 27001, Count: 2, Equipped: true, EquipSlot: inventory.EquipmentSlotUnique2},
	}
	if !reflect.DeepEqual(persisted.Characters[0].Equipment, wantEquipment) {
		t.Fatalf("unique2 ITEM_USE equipment: got %+v want %+v", persisted.Characters[0].Equipment, wantEquipment)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("unique2 ITEM_USE mutated carried inventory: got %+v want %+v", persisted.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("unique2 ITEM_USE mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != 75 {
		t.Fatalf("unique2 ITEM_USE point value: got %d want 75", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameSessionFlowSlashUseItemConsumesLastUnique2StackWithoutCarriedQuickslotCleanup(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("SlashUniqueTwo", 0x010305a8, 0x020405a8, 1100, 2100, 0, 101, 201)
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	owner.Inventory = []inventory.ItemInstance{{ID: 108, Vnum: 27001, Count: 4, Slot: 5}}
	owner.Equipment = []inventory.ItemInstance{
		{ID: 221, Vnum: 27001, Count: 2, Equipped: true, EquipSlot: inventory.EquipmentSlotUnique1},
		{ID: 231, Vnum: 27001, Count: 1, Equipped: true, EquipSlot: inventory.EquipmentSlotUnique2},
	}
	owner.Quickslots = []loginticket.Quickslot{
		{Position: 2, Type: quickslotproto.TypeItem, Slot: 5},
		{Position: 3, Type: quickslotproto.TypeSkill, Slot: 5},
	}
	issuePeerTicket(t, ticketStore, "slash-item-use-unique2-last", 0x505050a8, owner)
	if err := accounts.Save(accountstore.Account{Login: "slash-item-use-unique2-last", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed unique2 last-stack slash item-use account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Template Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "template consume"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected unique2 last-stack slash runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "slash-item-use-unique2-last", 0x505050a8)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeTalking, Message: "/use_item 98"})))
	if err != nil {
		t.Fatalf("unexpected unique2 last-stack slash error: %v", err)
	}
	if len(out) != 3 {
		t.Fatalf("expected unique2 last-stack slash to emit point change, item delete, and info chat, got %d", len(out))
	}
	pointChange, err := worldproto.DecodePlayerPointChange(decodeSingleFrame(t, out[0]))
	if err != nil {
		t.Fatalf("decode unique2 last-stack slash point change: %v", err)
	}
	if pointChange.VID != owner.VID || pointChange.Type != bootstrapPlayerPointType || pointChange.Amount != 50 || pointChange.Value != 75 {
		t.Fatalf("unexpected unique2 last-stack slash point change: %+v", pointChange)
	}
	itemDel, err := itemproto.DecodeDel(decodeSingleFrame(t, out[1]))
	if err != nil {
		t.Fatalf("decode unique2 last-stack slash item delete: %v", err)
	}
	if itemDel.Position != itemproto.InventoryPosition(98) {
		t.Fatalf("unexpected unique2 last-stack slash item delete: %+v", itemDel)
	}
	infoChat, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, out[2]))
	if err != nil {
		t.Fatalf("decode unique2 last-stack slash info chat: %v", err)
	}
	if infoChat.Type != chatproto.ChatTypeInfo || infoChat.VID != 0 || infoChat.Message != "template consume" {
		t.Fatalf("unexpected unique2 last-stack slash info chat: %+v", infoChat)
	}

	persisted, err := accounts.Load("slash-item-use-unique2-last")
	if err != nil {
		t.Fatalf("load persisted unique2 last-stack slash account: %v", err)
	}
	wantEquipment := []inventory.ItemInstance{
		{ID: 221, Vnum: 27001, Count: 2, Equipped: true, EquipSlot: inventory.EquipmentSlotUnique1},
	}
	if !reflect.DeepEqual(persisted.Characters[0].Equipment, wantEquipment) {
		t.Fatalf("unique2 last-stack slash equipment: got %+v want %+v", persisted.Characters[0].Equipment, wantEquipment)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("unique2 last-stack slash mutated carried inventory: got %+v want %+v", persisted.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("unique2 last-stack slash must not delete carried item quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != 75 {
		t.Fatalf("unique2 last-stack slash point value: got %d want 75", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameSessionFlowItemUseRejectsUnsupportedWornCellsWithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseOtherWorn", 0x010305a9, 0x020405a9, 1100, 2100, 0, 101, 201)
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	owner.Inventory = []inventory.ItemInstance{{ID: 108, Vnum: 27001, Count: 4, Slot: 5}}
	owner.Equipment = []inventory.ItemInstance{
		{ID: 251, Vnum: 27001, Count: 2, Equipped: true, EquipSlot: inventory.EquipmentSlotWeapon},
		{ID: 241, Vnum: 27001, Count: 2, Equipped: true, EquipSlot: inventory.EquipmentSlotShield},
		{ID: 221, Vnum: 27001, Count: 2, Equipped: true, EquipSlot: inventory.EquipmentSlotUnique1},
		{ID: 231, Vnum: 27001, Count: 2, Equipped: true, EquipSlot: inventory.EquipmentSlotUnique2},
	}
	owner.Quickslots = []loginticket.Quickslot{{Position: 2, Type: quickslotproto.TypeItem, Slot: 5}}
	issuePeerTicket(t, ticketStore, "item-use-other-worn", 0x505050a9, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-other-worn", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed other worn-cell item-use account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Template Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume worn weapon"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected other worn-cell item-use runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-other-worn", 0x505050a9)
	defer closeSessionFlow(t, flow)

	for _, cell := range []uint16{100, 101, 109} {
		out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(cell)})))
		if err != nil {
			t.Fatalf("unexpected worn cell %d ITEM_USE packet error: %v", cell, err)
		}
		if len(out) != 0 {
			t.Fatalf("expected worn cell %d ITEM_USE to emit no frames, got %d", cell, len(out))
		}
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no queued frames after other worn-cell ITEM_USE rejection, got %d", len(queued))
	}

	persisted, err := accounts.Load("item-use-other-worn")
	if err != nil {
		t.Fatalf("load persisted other worn-cell item-use account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Equipment, owner.Equipment) {
		t.Fatalf("other worn-cell ITEM_USE mutated equipment: got %+v want %+v", persisted.Characters[0].Equipment, owner.Equipment)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Inventory, owner.Inventory) {
		t.Fatalf("other worn-cell ITEM_USE mutated inventory: got %+v want %+v", persisted.Characters[0].Inventory, owner.Inventory)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Quickslots, owner.Quickslots) {
		t.Fatalf("other worn-cell ITEM_USE mutated quickslots: got %+v want %+v", persisted.Characters[0].Quickslots, owner.Quickslots)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("other worn-cell ITEM_USE mutated point value: got %d want %d", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex], owner.Points[bootstrapPlayerPointValueIndex])
	}
}

func TestGameSessionFlowItemUseRejectsEmptyUnique2WithoutMutation(t *testing.T) {
	ticketStore := loginticket.NewFileStore(t.TempDir())
	accounts := accountstore.NewFileStore(t.TempDir())
	owner := peerVisibilityCharacter("UseEmptyUniqueTwo", 0x010305aa, 0x020405aa, 1100, 2100, 0, 101, 201)
	owner.Points[bootstrapPlayerPointValueIndex] = 25
	owner.Inventory = []inventory.ItemInstance{{ID: 108, Vnum: 27001, Count: 4, Slot: 5}}
	owner.Equipment = []inventory.ItemInstance{
		{ID: 221, Vnum: 27001, Count: 2, Equipped: true, EquipSlot: inventory.EquipmentSlotUnique1},
	}
	issuePeerTicket(t, ticketStore, "item-use-empty-unique2", 0x505050aa, owner)
	if err := accounts.Save(accountstore.Account{Login: "item-use-empty-unique2", Empire: owner.Empire, Characters: cloneCharacters([]loginticket.Character{owner})}); err != nil {
		t.Fatalf("seed empty unique2 item-use account: %v", err)
	}
	itemStore := newItemTemplateStore(t, []itemcatalog.Template{{
		Vnum:      27001,
		Name:      "Template Potion",
		Stackable: true,
		MaxCount:  200,
		UseEffect: &itemcatalog.UseEffect{PointType: bootstrapPlayerPointType, PointIndex: bootstrapPlayerPointValueIndex, PointDelta: 50, Message: "must not consume empty unique2"},
	}})
	runtime, err := newGameRuntimeWithStoresAndTransferTriggersAndItemStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, ticketStore, accounts, nil, nil, itemStore, nil)
	if err != nil {
		t.Fatalf("unexpected empty unique2 item-use runtime error: %v", err)
	}
	flow, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "item-use-empty-unique2", 0x505050aa)
	defer closeSessionFlow(t, flow)

	out, err := flow.HandleClientFrame(decodeSingleFrame(t, itemproto.EncodeClientUse(itemproto.ClientUsePacket{Position: itemproto.InventoryPosition(98)})))
	if err != nil {
		t.Fatalf("unexpected empty unique2 ITEM_USE packet error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected empty unique2 ITEM_USE to emit no frames, got %d", len(out))
	}
	if queued := flushServerFrames(t, flow); len(queued) != 0 {
		t.Fatalf("expected no queued frames after empty unique2 ITEM_USE rejection, got %d", len(queued))
	}

	persisted, err := accounts.Load("item-use-empty-unique2")
	if err != nil {
		t.Fatalf("load persisted empty unique2 item-use account: %v", err)
	}
	if !reflect.DeepEqual(persisted.Characters[0].Equipment, owner.Equipment) {
		t.Fatalf("empty unique2 ITEM_USE mutated equipment: got %+v want %+v", persisted.Characters[0].Equipment, owner.Equipment)
	}
	if persisted.Characters[0].Points[bootstrapPlayerPointValueIndex] != owner.Points[bootstrapPlayerPointValueIndex] {
		t.Fatalf("empty unique2 ITEM_USE mutated point value: got %d want %d", persisted.Characters[0].Points[bootstrapPlayerPointValueIndex], owner.Points[bootstrapPlayerPointValueIndex])
	}
}
