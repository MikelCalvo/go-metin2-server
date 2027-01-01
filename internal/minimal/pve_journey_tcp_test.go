package minimal

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/inventory"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	authproto "github.com/MikelCalvo/go-metin2-server/internal/proto/auth"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	combatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/combat"
	"github.com/MikelCalvo/go-metin2-server/internal/proto/control"
	"github.com/MikelCalvo/go-metin2-server/internal/proto/frame"
	interactproto "github.com/MikelCalvo/go-metin2-server/internal/proto/interact"
	itemproto "github.com/MikelCalvo/go-metin2-server/internal/proto/item"
	loginproto "github.com/MikelCalvo/go-metin2-server/internal/proto/login"
	shopproto "github.com/MikelCalvo/go-metin2-server/internal/proto/shop"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/securecipher"
	"github.com/MikelCalvo/go-metin2-server/internal/service"
	"github.com/MikelCalvo/go-metin2-server/internal/session"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

// TestPVEJourneyTCP characterizes the authored journey through real loopback
// listeners and the normal auth/game session factories. Stores are disposable;
// reconstruction after clean disconnect is not a crash-durability test.
func TestPVEJourneyTCP(t *testing.T) {
	const (
		initialGold, initialEXP = 40, 40
		killGold, killEXP       = 60, 75
		buyPrice, sellCredit    = 50, 2
		finalGold, finalEXP     = 127, 155
		potionVnum, swordVnum   = 27001, 11200
		weaponAppearance        = 11201
	)
	root := t.TempDir()
	path := func(store string) string { return filepath.Join(root, store, "snapshot.json") }
	cfg := config.Service{
		PprofAddr: "127.0.0.1:6060", LegacyAddr: "127.0.0.1:13000", PublicAddr: "127.0.0.1",
		LoginTicketStoreDir: filepath.Join(root, "tickets"), AccountStoreDir: filepath.Join(root, "accounts"),
		StaticActorStorePath: path("actors"), InteractionStorePath: path("interactions"),
		ItemTemplateStorePath: path("templates"), QuestStateStorePath: path("quests"),
		GroundItemStorePath: path("ground"), SafeboxStorePath: path("safebox"), CubeRecipeStorePath: path("cube"),
	}
	accounts := accountstore.NewFileStore(cfg.AccountStoreDir)
	ground := worldruntime.NewGroundItemFileStore(cfg.GroundItemStorePath)
	hero := peerVisibilityCharacter("PVEJourney", 0x01030160, 0x02040160, 469500, 964200, 0, 101, 201)
	hero.Gold = initialGold
	hero.Points[bootstrapExperiencePointType] = initialEXP
	if err := accounts.Save(accountstore.Account{Login: StubLogin, Empire: hero.Empire, Characters: []loginticket.Character{hero}}); err != nil {
		t.Fatalf("seed character: %v", err)
	}

	// Advance only combat cadence, not wall time or the respawn window. The
	// listener's session and its periodic flush also read this clock.
	base := time.Now().UTC()
	var elapsed atomic.Int64
	newRuntime := func(stage string) *gameRuntime {
		t.Helper()
		runtime, err := NewGameRuntime(cfg)
		if err != nil {
			t.Fatalf("%s: construct runtime: %v", stage, err)
		}
		runtime.now = func() time.Time { return base.Add(time.Duration(elapsed.Load())) }
		runtime.sharedWorld.now = runtime.now
		return runtime
	}
	runtime := newRuntime("initial")
	const profile = "qa_pve_vertical_practice_mob"
	profileWasRegistered := worldruntime.ValidStaticActorCombatProfile(profile)
	if !profileWasRegistered {
		t.Cleanup(func() { worldruntime.UnregisterStaticActorCombatProfileForTest(profile) })
	}
	if _, err := runtime.ImportContentBundle(loadBootstrapPveVerticalAuthoringBundle(t)); err != nil {
		t.Fatalf("import authored PvE bundle: %v", err)
	}
	guideVID := pveJourneyActor(t, runtime, "QuestGuide")
	mobVID := pveJourneyActor(t, runtime, "QAPveVerticalMob")
	hunterVID := pveJourneyActor(t, runtime, "QuestHunter")
	merchantVID := pveJourneyActor(t, runtime, "Merchant")

	authFactory, err := NewAuthSessionFactoryWithValidatedConfig(cfg)
	if err != nil {
		t.Fatalf("construct auth factory: %v", err)
	}
	authAddr, stopAuth := pveTCPListen(t, "auth", authFactory)
	auth := pveTCPDial(t, authAddr, "auth", session.PhaseAuth)
	login3, err := authproto.EncodeLogin3(authproto.Login3Packet{Login: StubLogin, Password: StubPassword})
	if err != nil {
		t.Fatal("encode fixture auth login")
	}
	auth.write(t, "auth login", login3)
	ticket := pveTCPDecode(t, "auth ticket", auth.read(t, "auth ticket", pveTCPDeadline()), authproto.DecodeAuthSuccess)
	if ticket.Result != 1 || ticket.LoginKey == 0 {
		t.Fatal("auth did not issue a successful nonzero ticket over TCP")
	}
	_ = auth.conn.Close()
	stopAuth()
	t.Log("auth TCP: issued fixture login ticket")

	interact := func(vid uint32) []byte {
		return interactproto.EncodeRequest(interactproto.RequestPacket{TargetVID: vid})
	}
	gameAddr, stopGame := pveTCPListen(t, "game", runtime.SessionFactory())
	game, entry := pveTCPEnter(t, gameAddr, "initial game", ticket.LoginKey, hero, initialEXP)
	pveTCPCheckEntered(t, runtime, hero, "initial game")
	visible := false
	for _, add := range pveJourneyDecode(t, entry, worldproto.DecodeCharacterAdd) {
		visible = visible || (add.VID == mobVID && add.RaceNum == 20350)
	}
	if !visible {
		t.Fatal("initial entry: practice mob not visible over TCP")
	}
	pveJourneyBalance(t, runtime, hero, initialGold, initialEXP, "initial entry")
	t.Log("game TCP: roster, selection, initial EXP, and practice mob observed")

	pveJourneyChat(t, "guide", game.exchange(t, "guide", interact(guideVID)), "Quest updated: first_steps.met_guide = 1.")
	target := func(stage string, out [][]byte, hp uint8) {
		t.Helper()
		got := pveJourneyOne(t, stage, out, combatproto.DecodeServerTarget)
		if got.TargetVID != mobVID || got.HPPercent != hp {
			t.Fatalf("%s: target=%+v, want mob %d at %d%%", stage, got, mobVID, hp)
		}
	}
	target("target mob", game.exchange(t, "target mob", combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: mobVID})), 100)
	attack := combatproto.EncodeClientAttack(combatproto.ClientAttackPacket{AttackType: combatproto.ClientAttackTypeNormal, TargetVID: mobVID})
	for hit, hp := range []uint8{75, 50, 25} {
		stage := fmt.Sprintf("nonlethal hit %d", hit+1)
		target(stage, game.exchange(t, stage, attack), hp)
		pveJourneyBalance(t, runtime, hero, initialGold, initialEXP, stage)
		elapsed.Add(int64(bootstrapNormalAttackCadenceWindow))
	}
	kill := game.exchange(t, "killing hit", attack)
	rewards := stripKillingHitDeathPrefix(t, kill, mobVID, 5, "TCP killing hit")
	pveJourneyPoint(t, "kill EXP", rewards, hero.VID, bootstrapExperiencePointType, killEXP, initialEXP+killEXP)
	pveJourneyPoint(t, "kill gold", rewards, hero.VID, bootstrapGoldPointType, killGold, initialGold+killGold)
	pveJourneyChat(t, "kill credit", rewards, "Quest updated: first_steps.killed_qa_mob = 1.")
	drop := pveJourneyOne(t, "kill drop", rewards, itemproto.DecodeGroundAdd)
	owner := pveJourneyOne(t, "kill ownership", rewards, itemproto.DecodeOwnership)
	if drop.VID == 0 || drop.Vnum != potionVnum || drop.X != hero.X || drop.Y != hero.Y || owner.VID != drop.VID || owner.OwnerName != hero.Name {
		t.Fatalf("kill: unexpected drop=%+v owner=%+v", drop, owner)
	}
	elapsed.Add(int64(bootstrapNormalAttackCadenceWindow))
	if out := game.exchange(t, "retry dead attack", attack); len(out) != 0 {
		t.Fatalf("retry dead attack emitted %d frames", len(out))
	}
	pveJourneyBalance(t, runtime, hero, initialGold+killGold, initialEXP+killEXP, "kill and retry")
	pending, err := ground.Load()
	if err != nil || len(pending.GroundItems) != 1 {
		t.Fatalf("kill and retry: want one persisted drop, got %d err=%v", len(pending.GroundItems), err)
	}
	row := pending.GroundItems[0]
	if row.VID != drop.VID || row.Vnum != potionVnum || row.ItemID == 0 || row.ItemCount == nil || *row.ItemCount != 1 || row.OwnerLogin != StubLogin || row.OwnerCharacterID != hero.ID {
		t.Fatal("kill and retry: wrong persisted drop identity, count or owner")
	}
	t.Log("combat TCP: four hits, +60 gold/+75 EXP, kill credit, one owned potion; no dead-attack reward")

	pickup := itemproto.EncodeClientPickup(itemproto.ClientPickupPacket{VID: drop.VID})
	slot := itemproto.InventoryPosition(0)
	loot := game.exchange(t, "pick up emitted VID", pickup)
	del := pveJourneyOne(t, "pickup ground delete", loot, itemproto.DecodeGroundDel)
	got := pveJourneyOne(t, "pickup item get", loot, itemproto.DecodeGet)
	if del.VID != drop.VID || got.Vnum != potionVnum || got.Count != 1 {
		t.Fatalf("pickup: ground delete=%+v item get=%+v", del, got)
	}
	pveJourneyItem(t, "picked-up potion", loot, slot, potionVnum)
	pveJourneyNoGround(t, runtime, ground, "pickup")
	carried, ok := runtime.InventorySnapshot(hero.Name)
	if !ok || len(carried.Inventory) != 1 || carried.Inventory[0].ID != row.ItemID || carried.Inventory[0].Vnum != potionVnum || carried.Inventory[0].Count != 1 {
		t.Fatal("pickup: inventory does not contain exactly the emitted potion")
	}
	t.Log("pickup TCP: emitted VID removed and the matching potion entered inventory")

	turnIn := game.exchange(t, "turn in loot", interact(hunterVID))
	pveJourneyChat(t, "turn in loot", turnIn, "Quest updated: first_steps.killed_qa_mob = 0.")
	pveJourneyItem(t, "quest sword", turnIn, slot, swordVnum)
	pveTCPItemDeleted(t, "turn-in potion consumed", turnIn, slot)
	wantTurnIn := []worldproto.PlayerPointChangePacket{
		{VID: hero.VID, Type: bootstrapGoldPointType, Amount: -25, Value: 75},
		{VID: hero.VID, Type: bootstrapExperiencePointType, Amount: -10, Value: 105},
		{VID: hero.VID, Type: bootstrapGoldPointType, Amount: 100, Value: 175},
		{VID: hero.VID, Type: bootstrapExperiencePointType, Amount: 50, Value: finalEXP},
	}
	if changes := pveJourneyDecode(t, turnIn, worldproto.DecodePlayerPointChange); len(changes) != len(wantTurnIn) {
		t.Fatalf("turn in: point changes=%+v, want %+v", changes, wantTurnIn)
	} else {
		for i, want := range wantTurnIn {
			if changes[i] != want {
				t.Fatalf("turn in: point change[%d]=%+v, want %+v", i, changes[i], want)
			}
		}
	}
	pveJourneyBalance(t, runtime, hero, 175, finalEXP, "turn in")
	carried, ok = runtime.InventorySnapshot(hero.Name)
	if !ok || len(carried.Inventory) != 1 || carried.Inventory[0].ID == 0 || carried.Inventory[0].ID == row.ItemID || carried.Inventory[0].Vnum != swordVnum || carried.Inventory[0].Count != 1 {
		t.Fatal("turn in: potion was not replaced by exactly one quest sword")
	}
	swordID := carried.Inventory[0].ID
	weapon := mustEquipmentPosition(t, 4)
	equip := game.exchange(t, "equip quest sword", itemproto.EncodeClientMove(itemproto.ClientMovePacket{Source: slot, Destination: weapon}))
	pveJourneyItem(t, "equipped sword", equip, weapon, swordVnum)
	pveTCPItemDeleted(t, "equip carried slot removed", equip, slot)
	appearance := pveJourneyOne(t, "equipped appearance", equip, worldproto.DecodeCharacterUpdate)
	if appearance.VID != hero.VID || appearance.Parts[1] != weaponAppearance {
		t.Fatalf("equip: wrong updated appearance: %+v", appearance)
	}
	t.Log("quest TCP: potion consumed, gold/EXP paid once, sword equipped with appearance 11201")

	shop := pveJourneyOne(t, "open merchant", game.exchange(t, "open merchant", interact(merchantVID)), shopproto.DecodeServerStart)
	if shop.OwnerVID != merchantVID || shop.Items[0].Vnum != potionVnum || shop.Items[0].Price != buyPrice || shop.Items[0].Count != 1 {
		t.Fatalf("wrong merchant offer: owner=%d slot 0=%+v", shop.OwnerVID, shop.Items[0])
	}
	buy := game.exchange(t, "buy potion", shopproto.EncodeClientBuy(shopproto.ClientBuyPacket{CatalogSlot: 0}))
	// This purchase emits the item refresh, not a gold point change. The
	// debit is visible in the live balance and in the subsequent sale total.
	if len(buy) != 1 {
		t.Fatalf("buy potion: got %d frames, want one item refresh", len(buy))
	}
	pveJourneyItem(t, "bought potion", buy, slot, potionVnum)
	pveJourneyBalance(t, runtime, hero, finalGold-sellCredit, finalEXP, "buy")
	sell := game.exchange(t, "sell potion", shopproto.EncodeClientSell(shopproto.ClientSellPacket{Slot: 0}))
	pveTCPItemDeleted(t, "sold potion", sell, slot)
	pveJourneyPoint(t, "sale credit", sell, hero.VID, bootstrapGoldPointType, sellCredit, finalGold)
	pveJourneyOne(t, "close merchant", game.exchange(t, "close merchant", shopproto.EncodeClientEnd()), func(in frame.Frame) (struct{}, error) {
		return struct{}{}, shopproto.DecodeServerEnd(in)
	})

	assertProgress := func(stage string, world *gameRuntime) {
		t.Helper()
		// Login's points packet projects EXP, not the separate Gold field.
		// The TCP point changes above establish the balance before disconnect;
		// check the live and file-backed balances again at each reentry.
		pveJourneyBalance(t, world, hero, finalGold, finalEXP, stage)
		pveJourneyNoGround(t, world, ground, stage)
		inv, invOK := world.InventorySnapshot(hero.Name)
		gear, gearOK := world.EquipmentSnapshot(hero.Name)
		if !invOK || !gearOK || len(inv.Inventory) != 0 || len(gear.Equipment) != 1 || gear.Equipment[0].ID != swordID || gear.Equipment[0].Vnum != swordVnum || gear.Equipment[0].Count != 1 || gear.Equipment[0].EquipSlot != inventory.EquipmentSlotWeapon.String() {
			t.Fatalf("%s: wrong live inventory/equipment: %+v / %+v", stage, inv, gear)
		}
		guide, present, err := world.QuestStateFlag(hero.Name, "quest:first_steps", "met_guide")
		if err != nil || !present || guide.Value != 1 {
			t.Fatalf("%s: guide unlock not retained: present=%t err=%v", stage, present, err)
		}
		if _, present, err := world.QuestStateFlag(hero.Name, "quest:first_steps", "killed_qa_mob"); err != nil || present {
			t.Fatalf("%s: kill credit not consumed: present=%t err=%v", stage, present, err)
		}
		stored, err := accounts.Load(StubLogin)
		if err != nil || len(stored.Characters) != 1 {
			t.Fatalf("%s: reread account: count=%d err=%v", stage, len(stored.Characters), err)
		}
		ch := stored.Characters[0]
		if ch.ID != hero.ID || ch.VID != hero.VID || ch.Name != hero.Name || ch.Gold != finalGold || ch.Points[bootstrapExperiencePointType] != finalEXP || len(ch.Inventory) != 0 || len(ch.Equipment) != 1 || ch.Equipment[0].ID != swordID || ch.Equipment[0].Vnum != swordVnum || ch.Equipment[0].Count != 1 || ch.Equipment[0].EquipSlot != inventory.EquipmentSlotWeapon {
			t.Fatalf("%s: wrong account state: gold=%d EXP=%d inventory=%+v equipment=%+v", stage, ch.Gold, ch.Points[bootstrapExperiencePointType], ch.Inventory, ch.Equipment)
		}
	}
	assertProgress("completed journey", runtime)
	t.Log("merchant TCP: bought and sold potion; ended with 127 gold, 155 EXP and the quest sword")
	pveTCPDisconnect(t, game, runtime, hero.Name, "initial game")

	assertReentry := func(stage, addr string, world *gameRuntime) {
		t.Helper()
		client, boot := pveTCPEnter(t, addr, stage, ticket.LoginKey, hero, finalEXP)
		pveTCPCheckEntered(t, world, hero, stage)
		pveJourneyItem(t, stage+" bootstrap sword", boot, weapon, swordVnum)
		var haveAppearance bool
		for _, info := range pveJourneyDecode(t, boot, worldproto.DecodeCharacterAdditionalInfo) {
			haveAppearance = haveAppearance || (info.VID == hero.VID && info.Name == hero.Name && info.Parts[1] == weaponAppearance)
		}
		if !haveAppearance || len(pveJourneyDecode(t, boot, itemproto.DecodeGroundAdd)) != 0 {
			t.Fatalf("%s: missing sword appearance or old loot visible in entry", stage)
		}
		assertProgress(stage, world)
		if out := client.exchange(t, stage+" retry pickup", pickup); len(out) != 0 {
			t.Fatalf("%s: old pickup emitted %d frames", stage, len(out))
		}
		retry := client.exchange(t, stage+" repeat turn-in", interact(pveJourneyActor(t, world, "QuestHunter")))
		pveJourneyChat(t, stage+" repeat turn-in", retry, questFlagInsufficientMaterialsInfoMessage)
		if len(retry) != 1 {
			t.Fatalf("%s: repeat turn-in emitted %d frames, want only refusal chat", stage, len(retry))
		}
		assertProgress(stage+" after retries", world)
		pveTCPDisconnect(t, client, world, hero.Name, stage)
		t.Logf("%s TCP: 127 gold, 155 EXP, same sword; old pickup silent and turn-in refused without another reward", stage)
	}
	assertReentry("same-runtime reconnect", gameAddr, runtime)
	stopGame()
	if !profileWasRegistered {
		worldruntime.UnregisterStaticActorCombatProfileForTest(profile)
	}
	reopened := newRuntime("reconstruction")
	addr, stopReopened := pveTCPListen(t, "reconstructed game", reopened.SessionFactory())
	assertReentry("reconstructed runtime", addr, reopened)
	stopReopened()
}

const pveTCPTimeout = 5 * time.Second

func pveTCPDeadline() time.Time { return time.Now().Add(pveTCPTimeout) }

func pveTCPListen(t *testing.T, stage string, factory service.SessionFactory) (string, func()) {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("%s: listen loopback: %v", stage, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- service.ServeLegacy(ctx, listener, nil, factory) }()
	stopped := false
	stop := func() {
		t.Helper()
		if stopped {
			return
		}
		stopped = true
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("%s: stop listener: %v", stage, err)
			}
		case <-time.After(pveTCPTimeout):
			t.Errorf("%s: listener did not stop", stage)
		}
	}
	t.Cleanup(stop)
	return listener.Addr().String(), stop
}

type pveTCPClient struct {
	conn   net.Conn
	secure *securecipher.ClientSession
	seq    int
}

func pveTCPDial(t *testing.T, addr, stage string, phase session.Phase) *pveTCPClient {
	t.Helper()
	conn, err := net.DialTimeout("tcp4", addr, pveTCPTimeout)
	if err != nil {
		t.Fatalf("%s: dial loopback: %v", stage, err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	c := &pveTCPClient{conn: conn}
	stage += " handshake"
	deadline := pveTCPDeadline()
	if phase == session.PhaseLogin {
		pveTCPPhase(t, stage, c.read(t, stage, deadline), session.PhaseHandshake)
	}
	challenge := pveTCPDecode(t, stage, c.read(t, stage, deadline), control.DecodeKeyChallenge)
	secure := securecipher.NewClientSession(securecipher.ClientConfig{Random: rand.Reader})
	response, err := secure.HandleKeyChallenge(challenge)
	if err != nil {
		t.Fatalf("%s: client rejected challenge", stage)
	}
	c.write(t, stage, control.EncodeKeyResponse(response))
	complete := pveTCPDecode(t, stage, c.read(t, stage, deadline), control.DecodeKeyComplete)
	if err := secure.HandleKeyComplete(complete); err != nil {
		t.Fatalf("%s: client rejected completion", stage)
	}
	c.secure = secure
	pveTCPPhase(t, stage, c.read(t, stage, deadline), phase)
	return c
}

func (c *pveTCPClient) write(t *testing.T, stage string, raw []byte) {
	t.Helper()
	if c.secure != nil {
		var err error
		raw, err = c.secure.EncryptOutgoing(raw)
		if err != nil {
			t.Fatalf("%s: could not encode secure transport frame", stage)
		}
	}
	writePlainTCPFrame(t, c.conn, raw)
}

func (c *pveTCPClient) read(t *testing.T, stage string, deadline time.Time) frame.Frame {
	t.Helper()
	if err := c.conn.SetReadDeadline(deadline); err != nil {
		t.Fatalf("%s: set TCP read deadline: %v", stage, err)
	}
	read := func(size int) []byte {
		t.Helper()
		buf := make([]byte, size)
		if _, err := io.ReadFull(c.conn, buf); err != nil {
			t.Fatalf("%s: read TCP frame (%d bytes): %v", stage, size, err)
		}
		if c.secure != nil {
			var err error
			buf, err = c.secure.DecryptIncoming(buf)
			if err != nil {
				t.Fatalf("%s: could not decode secure transport frame", stage)
			}
		}
		return buf
	}
	// Read exactly one frame: the key-complete and first encrypted phase can
	// arrive in one TCP segment, but use different transport modes.
	header := read(frame.EnvelopeSize)
	length := int(binary.LittleEndian.Uint16(header[2:]))
	if length < frame.EnvelopeSize || length > 8192 {
		t.Fatalf("%s: invalid TCP frame length %d", stage, length)
	}
	if length > frame.EnvelopeSize {
		header = append(header, read(length-frame.EnvelopeSize)...)
	}
	return decodeSingleFrame(t, header)
}

// exchange sends a unique, ordinary local chat after the request. The session
// handles these in TCP order, so its echo delimits synchronous request output,
// including silent refusals, without guessing how reads coalesce or waiting for
// a quiet socket. Periodic target-marker frames are separate from that output.
func (c *pveTCPClient) exchange(t *testing.T, stage string, request []byte) [][]byte {
	t.Helper()
	deadline := pveTCPDeadline()
	c.write(t, stage, request)
	c.seq++
	marker := fmt.Sprintf("qa pve tcp barrier %d", c.seq)
	c.write(t, stage, chatproto.EncodeClientChat(chatproto.ClientChatPacket{Type: chatproto.ChatTypeInfo, Message: marker}))
	var out [][]byte
	var headers []uint16
	for i := 0; i < 256; i++ {
		f := c.read(t, stage, deadline)
		if f.Header == chatproto.HeaderChat {
			msg := pveTCPDecode(t, stage, f, chatproto.DecodeChatDelivery)
			if msg.Type == chatproto.ChatTypeInfo && msg.Message == marker {
				return out
			}
		}
		if f.Header == combatproto.HeaderServerTargetCreateNew {
			continue
		}
		headers = append(headers, f.Header)
		out = append(out, frame.Encode(f.Header, f.Payload))
	}
	t.Fatalf("%s: no chat barrier after frame limit; got headers %x", stage, headers)
	return nil
}

func pveTCPDecode[T any](t *testing.T, stage string, f frame.Frame, decode func(frame.Frame) (T, error)) T {
	t.Helper()
	packet, err := decode(f)
	if err != nil {
		t.Fatalf("%s: unexpected TCP frame (header=0x%04x length=%d): %v", stage, f.Header, f.Length, err)
	}
	return packet
}

func pveTCPPhase(t *testing.T, stage string, f frame.Frame, want session.Phase) {
	t.Helper()
	if got := pveTCPDecode(t, stage, f, control.DecodePhase).Phase; got != want {
		t.Fatalf("%s: phase=%s, want %s", stage, got, want)
	}
}

func pveTCPEnter(t *testing.T, addr, stage string, key uint32, hero loginticket.Character, exp int32) (*pveTCPClient, [][]byte) {
	t.Helper()
	c := pveTCPDial(t, addr, stage, session.PhaseLogin)
	login, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: StubLogin, LoginKey: key})
	if err != nil {
		t.Fatalf("%s: encode fixture game login", stage)
	}
	loginStage := stage + " login"
	c.write(t, loginStage, login)
	deadline := pveTCPDeadline()
	roster := pveTCPDecode(t, loginStage, c.read(t, loginStage, deadline), loginproto.DecodeLoginSuccess4)
	if player := roster.Players[0]; player.ID != hero.ID || player.Name != hero.Name {
		t.Fatalf("%s: slot 0 does not identify the seeded character", loginStage)
	}
	if empire := pveTCPDecode(t, loginStage, c.read(t, loginStage, deadline), loginproto.DecodeEmpire); empire.Empire != hero.Empire {
		t.Fatalf("%s: empire=%d, want %d", loginStage, empire.Empire, hero.Empire)
	}
	pveTCPPhase(t, loginStage, c.read(t, loginStage, deadline), session.PhaseSelect)
	selectStage := stage + " select"
	c.write(t, selectStage, worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 0}))
	deadline = pveTCPDeadline()
	pveTCPPhase(t, selectStage, c.read(t, selectStage, deadline), session.PhaseLoading)
	main := pveTCPDecode(t, selectStage, c.read(t, selectStage, deadline), worldproto.DecodeMainCharacter)
	if main.VID != hero.VID || main.Name != hero.Name || main.X != hero.X || main.Y != hero.Y {
		t.Fatalf("%s: unexpected main character: %+v", selectStage, main)
	}
	points := pveTCPDecode(t, selectStage, c.read(t, selectStage, deadline), worldproto.DecodePlayerPoints)
	if got := points.Points[bootstrapExperiencePointType]; got != exp {
		t.Fatalf("%s: wire EXP=%d, want %d", selectStage, got, exp)
	}
	entry := c.exchange(t, stage+" enter", worldproto.EncodeEnterGame())
	if len(entry) == 0 {
		t.Fatalf("%s: no world-entry response", stage)
	}
	pveTCPPhase(t, stage+" enter", decodeSingleFrame(t, entry[0]), session.PhaseGame)
	return c, entry
}

func pveTCPCheckEntered(t *testing.T, runtime *gameRuntime, hero loginticket.Character, stage string) {
	t.Helper()
	connected, ok := runtime.ConnectedCharacterSnapshot(hero.Name)
	if !ok || connected.VID != hero.VID || connected.MapIndex != hero.MapIndex || connected.X != hero.X || connected.Y != hero.Y || connected.Dead {
		t.Fatalf("%s: wrong live character after entry: %+v", stage, connected)
	}
}

func pveTCPDisconnect(t *testing.T, c *pveTCPClient, runtime *gameRuntime, name, stage string) {
	t.Helper()
	if err := c.conn.Close(); err != nil {
		t.Fatalf("%s: close TCP client: %v", stage, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), pveTCPTimeout)
	defer cancel()
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		if _, connected := runtime.ConnectedCharacterSnapshot(name); !connected {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("%s: character remained connected after TCP close", stage)
		case <-tick.C:
		}
	}
}

func pveTCPItemDeleted(t *testing.T, stage string, out [][]byte, want itemproto.Position) {
	t.Helper()
	if del := pveJourneyOne(t, stage, out, itemproto.DecodeDel); del.Position != want {
		t.Fatalf("%s: deleted position=%+v, want %+v", stage, del.Position, want)
	}
}
