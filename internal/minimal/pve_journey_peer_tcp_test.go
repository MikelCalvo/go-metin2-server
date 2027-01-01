package minimal

import (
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
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	combatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/combat"
	"github.com/MikelCalvo/go-metin2-server/internal/proto/frame"
	loginproto "github.com/MikelCalvo/go-metin2-server/internal/proto/login"
	worldproto "github.com/MikelCalvo/go-metin2-server/internal/proto/world"
	"github.com/MikelCalvo/go-metin2-server/internal/session"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

// TestPVEJourneyPeerTCP characterizes the documented practice mob, not group
// rewards or real-client rendering. Fixture tickets/accounts are temporary;
// game entry, targeting and attacks use two actual loopback TCP connections.
// A controlled clock holds death and the instant just before the authored 2s
// respawn. Both peers must see the same DEAD and ordered DEL/ADD/INFO/UPDATE.
func TestPVEJourneyPeerTCP(t *testing.T) {
	root := t.TempDir()
	path := func(name string) string { return filepath.Join(root, name, "snapshot.json") }
	cfg := config.Service{
		PprofAddr: "127.0.0.1:6060", LegacyAddr: "127.0.0.1:13000", PublicAddr: "127.0.0.1",
		LoginTicketStoreDir: filepath.Join(root, "tickets"), AccountStoreDir: filepath.Join(root, "accounts"),
		StaticActorStorePath: path("actors"), InteractionStorePath: path("interactions"),
		ItemTemplateStorePath: path("templates"), QuestStateStorePath: path("quests"),
		GroundItemStorePath: path("ground"), SafeboxStorePath: path("safebox"), CubeRecipeStorePath: path("cube"),
	}
	attacker := peerVisibilityCharacter("PeerAttacker", 0x01030161, 0x02040161, 469500, 964200, 0, 101, 201)
	observer := peerVisibilityCharacter("PeerObserver", 0x01030162, 0x02040162, 469500, 964220, 0, 101, 201)
	accounts := accountstore.NewFileStore(cfg.AccountStoreDir)
	tickets := loginticket.NewFileStore(cfg.LoginTicketStoreDir)
	for _, seed := range []struct {
		login string
		key   uint32
		hero  loginticket.Character
	}{{"peerattacker", 10101, attacker}, {"peerobserver", 10102, observer}} {
		chars := []loginticket.Character{seed.hero}
		if err := accounts.Save(accountstore.Account{Login: seed.login, Empire: seed.hero.Empire, Characters: chars}); err != nil {
			t.Fatalf("seed account %s: %v", seed.login, err)
		}
		if err := tickets.Issue(loginticket.Ticket{Login: seed.login, LoginKey: seed.key, Empire: seed.hero.Empire, Characters: chars}); err != nil {
			t.Fatalf("seed ticket %s: %v", seed.login, err)
		}
	}
	runtime, err := NewGameRuntime(cfg)
	if err != nil {
		t.Fatalf("construct runtime: %v", err)
	}
	base := time.Now().UTC()
	var elapsed atomic.Int64
	runtime.now = func() time.Time { return base.Add(time.Duration(elapsed.Load())) }
	runtime.sharedWorld.now = runtime.now
	const profile = "qa_pve_vertical_practice_mob"
	if !worldruntime.ValidStaticActorCombatProfile(profile) {
		t.Cleanup(func() { worldruntime.UnregisterStaticActorCombatProfileForTest(profile) })
	}
	if _, err := runtime.ImportContentBundle(loadBootstrapPveVerticalAuthoringBundle(t)); err != nil {
		t.Fatalf("import authored bundle: %v", err)
	}
	mob := pveJourneyActor(t, runtime, "QAPveVerticalMob")
	addr, stop := pveTCPListen(t, "peer game", runtime.SessionFactory())
	a, entryA := pvePeerEnter(t, addr, "attacker", "peerattacker", 10101, attacker)
	b, entryB := pvePeerEnter(t, addr, "observer", "peerobserver", 10102, observer)
	pveTCPCheckEntered(t, runtime, attacker, "attacker")
	pveTCPCheckEntered(t, runtime, observer, "observer")
	pvePeerFindAdd(t, "attacker initial mob", entryA, mob, 20350)
	pvePeerFindAdd(t, "observer initial mob", entryB, mob, 20350)
	pvePeerFindAdd(t, "observer sees attacker", entryB, attacker.VID, attacker.RaceNum)
	pvePeerAwaitAdd(t, a, "attacker sees observer", observer.VID, observer.RaceNum)

	selected := a.exchange(t, "select practice mob", combatproto.EncodeClientTarget(combatproto.ClientTargetPacket{TargetVID: mob}))
	target := pveJourneyOne(t, "select practice mob", selected, combatproto.DecodeServerTarget)
	if target.TargetVID != mob || target.HPPercent != 100 {
		t.Fatalf("select: got %+v, want VID %d at 100%%", target, mob)
	}
	attack := combatproto.EncodeClientAttack(combatproto.ClientAttackPacket{AttackType: combatproto.ClientAttackTypeNormal, TargetVID: mob})
	for i, hp := range []uint8{75, 50, 25} {
		stage := fmt.Sprintf("hit %d", i+1)
		out := a.exchange(t, stage, attack)
		got := pveJourneyOne(t, stage, out, combatproto.DecodeServerTarget)
		if got.TargetVID != mob || got.HPPercent != hp {
			t.Fatalf("%s: got %+v, want VID %d at %d%%", stage, got, mob, hp)
		}
		elapsed.Add(int64(bootstrapNormalAttackCadenceWindow))
	}
	kill := a.exchange(t, "killing hit", attack)
	dead := pveJourneyOne(t, "attacker DEAD", kill, worldproto.DecodeDead)
	if dead.VID != mob {
		t.Fatalf("attacker DEAD: got %d want %d", dead.VID, mob)
	}
	pvePeerAwaitDead(t, b, "observer DEAD", mob)
	deathTime := time.Duration(elapsed.Load())
	pvePeerNoRebuild(t, a, "attacker at death", mob)
	pvePeerNoRebuild(t, b, "observer at death", mob)
	elapsed.Store(int64(deathTime + 2*time.Second - time.Nanosecond))
	pvePeerNoRebuild(t, a, "attacker before deadline", mob)
	pvePeerNoRebuild(t, b, "observer before deadline", mob)
	elapsed.Store(int64(deathTime + 2*time.Second))
	pvePeerAwaitRebuild(t, a, "attacker at deadline", mob)
	pvePeerAwaitRebuild(t, b, "observer at deadline", mob)
	pveTCPDisconnect(t, a, runtime, attacker.Name, "attacker")
	pveTCPDisconnect(t, b, runtime, observer.Name, "observer")
	stop()
	t.Log("both TCP peers saw the same DEAD and ordered respawn at the authored deadline")
}

func pvePeerEnter(t *testing.T, addr, stage, login string, key uint32, hero loginticket.Character) (*pveTCPClient, [][]byte) {
	t.Helper()
	c := pveTCPDial(t, addr, stage, session.PhaseLogin)
	raw, err := loginproto.EncodeLogin2(loginproto.Login2Packet{Login: login, LoginKey: key})
	if err != nil {
		t.Fatalf("%s login encode: %v", stage, err)
	}
	c.write(t, stage+" login", raw)
	deadline := pveTCPDeadline()
	roster := pveTCPDecode(t, stage+" roster", c.read(t, stage, deadline), loginproto.DecodeLoginSuccess4)
	if roster.Players[0].ID != hero.ID || roster.Players[0].Name != hero.Name {
		t.Fatalf("%s roster: got %+v want %s/%d", stage, roster.Players[0], hero.Name, hero.ID)
	}
	empire := pveTCPDecode(t, stage+" empire", c.read(t, stage, deadline), loginproto.DecodeEmpire)
	if empire.Empire != hero.Empire {
		t.Fatalf("%s empire: got %d want %d", stage, empire.Empire, hero.Empire)
	}
	pveTCPPhase(t, stage, c.read(t, stage, deadline), session.PhaseSelect)
	c.write(t, stage+" select", worldproto.EncodeCharacterSelect(worldproto.CharacterSelectPacket{Index: 0}))
	deadline = pveTCPDeadline()
	pveTCPPhase(t, stage, c.read(t, stage, deadline), session.PhaseLoading)
	main := pveTCPDecode(t, stage+" main", c.read(t, stage, deadline), worldproto.DecodeMainCharacter)
	if main.VID != hero.VID || main.Name != hero.Name || main.X != hero.X || main.Y != hero.Y {
		t.Fatalf("%s main: got %+v", stage, main)
	}
	points := pveTCPDecode(t, stage+" points", c.read(t, stage, deadline), worldproto.DecodePlayerPoints)
	if points.Points[bootstrapPlayerPointValueIndex] <= 0 {
		t.Fatalf("%s points: character is not alive", stage)
	}
	entry := c.exchange(t, stage+" enter", worldproto.EncodeEnterGame())
	if len(entry) == 0 {
		t.Fatalf("%s: no entry frames", stage)
	}
	pveTCPPhase(t, stage+" enter", decodeSingleFrame(t, entry[0]), session.PhaseGame)
	return c, entry
}

func pvePeerFindAdd(t *testing.T, stage string, out [][]byte, vid uint32, race uint16) {
	t.Helper()
	for _, add := range pveJourneyDecode(t, out, worldproto.DecodeCharacterAdd) {
		if add.VID == vid && add.RaceNum == race {
			return
		}
	}
	t.Fatalf("%s: missing ADD for VID %d race %d", stage, vid, race)
}

func pvePeerAwaitAdd(t *testing.T, c *pveTCPClient, stage string, vid uint32, race uint16) {
	t.Helper()
	deadline := pveTCPDeadline()
	for i := 0; i < 256; i++ {
		f := c.read(t, stage, deadline)
		if f.Header == worldproto.HeaderCharacterAdd {
			add := pveTCPDecode(t, stage, f, worldproto.DecodeCharacterAdd)
			if add.VID == vid {
				if add.RaceNum != race {
					t.Fatalf("%s: got race %d want %d", stage, add.RaceNum, race)
				}
				return
			}
		}
	}
	t.Fatalf("%s: no ADD for VID %d within frame limit", stage, vid)
}

func pvePeerAwaitDead(t *testing.T, c *pveTCPClient, stage string, vid uint32) {
	t.Helper()
	deadline := pveTCPDeadline()
	for i := 0; i < 256; i++ {
		f := c.read(t, stage, deadline)
		if f.Header == worldproto.HeaderDead {
			dead := pveTCPDecode(t, stage, f, worldproto.DecodeDead)
			if dead.VID != vid {
				t.Fatalf("%s: DEAD VID=%d want %d", stage, dead.VID, vid)
			}
			return
		}
	}
	t.Fatalf("%s: no DEAD for VID %d within frame limit", stage, vid)
}

// pvePeerReadUntilQuiet reads complete encrypted frames, failing on a partial
// timed-out frame rather than silently losing cipher state. The interval exceeds
// the server's 250ms idle-flush period; the controlled game clock is stationary.
func pvePeerReadUntilQuiet(t *testing.T, c *pveTCPClient, stage string, until time.Time) (frame.Frame, bool) {
	t.Helper()
	if err := c.conn.SetReadDeadline(until); err != nil {
		t.Fatalf("%s: deadline: %v", stage, err)
	}
	h := make([]byte, frame.EnvelopeSize)
	n, err := io.ReadFull(c.conn, h)
	if err != nil {
		if ne, ok := err.(net.Error); ok && ne.Timeout() && n == 0 {
			return frame.Frame{}, false
		}
		t.Fatalf("%s: partial/failed header n=%d: %v", stage, n, err)
	}
	h, err = c.secure.DecryptIncoming(h)
	if err != nil {
		t.Fatalf("%s: decrypt header: %v", stage, err)
	}
	length := int(binary.LittleEndian.Uint16(h[2:]))
	if length < frame.EnvelopeSize || length > 8192 {
		t.Fatalf("%s: invalid frame length %d", stage, length)
	}
	if length > frame.EnvelopeSize {
		body := make([]byte, length-frame.EnvelopeSize)
		if _, err := io.ReadFull(c.conn, body); err != nil {
			t.Fatalf("%s: partial/failed body: %v", stage, err)
		}
		body, err = c.secure.DecryptIncoming(body)
		if err != nil {
			t.Fatalf("%s: decrypt body: %v", stage, err)
		}
		h = append(h, body...)
	}
	return decodeSingleFrame(t, h), true
}

func pvePeerRebuildVID(t *testing.T, stage string, f frame.Frame) (uint32, bool) {
	t.Helper()
	switch f.Header {
	case worldproto.HeaderCharacterDeleteNotice:
		return pveTCPDecode(t, stage, f, worldproto.DecodeCharacterDeleteNotice).VID, true
	case worldproto.HeaderCharacterAdd:
		return pveTCPDecode(t, stage, f, worldproto.DecodeCharacterAdd).VID, true
	case worldproto.HeaderCharacterAdditionalInfo:
		return pveTCPDecode(t, stage, f, worldproto.DecodeCharacterAdditionalInfo).VID, true
	case worldproto.HeaderCharacterUpdate:
		return pveTCPDecode(t, stage, f, worldproto.DecodeCharacterUpdate).VID, true
	}
	return 0, false
}

func pvePeerNoRebuild(t *testing.T, c *pveTCPClient, stage string, vid uint32) {
	t.Helper()
	until := time.Now().Add(400 * time.Millisecond)
	for i := 0; i < 256; i++ {
		f, ok := pvePeerReadUntilQuiet(t, c, stage, until)
		if !ok {
			return
		}
		if got, relevant := pvePeerRebuildVID(t, stage, f); relevant && got == vid {
			t.Fatalf("%s: unexpected early rebuild header 0x%04x for VID %d", stage, f.Header, vid)
		}
	}
	t.Fatalf("%s: frame limit before quiet interval", stage)
}

func pvePeerAwaitRebuild(t *testing.T, c *pveTCPClient, stage string, vid uint32) {
	t.Helper()
	want := []uint16{worldproto.HeaderCharacterDeleteNotice, worldproto.HeaderCharacterAdd, worldproto.HeaderCharacterAdditionalInfo, worldproto.HeaderCharacterUpdate}
	deadline := pveTCPDeadline()
	step := 0
	for i := 0; i < 256 && step < len(want); i++ {
		f := c.read(t, stage, deadline)
		got, relevant := pvePeerRebuildVID(t, stage, f)
		if !relevant || got != vid {
			continue
		}
		if f.Header != want[step] {
			t.Fatalf("%s transition %d: got header 0x%04x, want 0x%04x for VID %d", stage, step, f.Header, want[step], vid)
		}
		if f.Header == worldproto.HeaderCharacterAdd {
			add := pveTCPDecode(t, stage, f, worldproto.DecodeCharacterAdd)
			if add.RaceNum != 20350 {
				t.Fatalf("%s: ADD race=%d want 20350", stage, add.RaceNum)
			}
		}
		step++
	}
	if step != len(want) {
		t.Fatalf("%s: completed %d/%d rebuild transitions", stage, step, len(want))
	}
}
