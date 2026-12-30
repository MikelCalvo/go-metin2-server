package minimal

import (
	"bytes"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
)

func TestShoutChannelFanout(t *testing.T) {
	r := newSharedWorldRegistry()
	type peer struct {
		id uint64
		ch loginticket.Character
		q  *pendingServerFrames
	}
	join := func(name string, id uint32, empire uint8, mapIndex uint32) peer {
		c := peerVisibilityCharacter(name, id, id+100, 1000, 2000, 0, 101, 201)
		c.Empire, c.MapIndex = empire, mapIndex
		q := newPendingServerFrames()
		entity, _ := r.Join(c, q, nil)
		if entity == 0 {
			t.Fatalf("join %s", name)
		}
		return peer{entity, c, q}
	}
	sender := join("Sender", 1, 1, 1)
	same := join("Same", 2, 1, 1)
	remote := join("Remote", 3, 1, 1)
	enemy := join("Enemy", 4, 2, 1)
	missing := join("Missing", 5, 1, 1)
	otherMap := join("OtherMap", 8, 1, 3)
	alias := join("Alias", 9, 1, 0)
	disconnected := join("Disconnected", 10, 1, 1)
	zero := join("Zero", 6, 0, 1)
	dead := join("Dead", 7, 1, 1)
	dead.ch.Points[bootstrapPlayerPointValueIndex] = 0
	r.UpdateCharacter(dead.id, dead.ch)
	r.Leave(disconnected.id)
	for _, p := range []peer{sender, same, remote, enemy, missing, zero, dead, otherMap, alias, disconnected} {
		p.q.flush()
	}
	// Synthetic remote session exercises the isolation guard: production admission rejects it.
	r.sessionChannels[remote.id] = 2
	delete(r.sessionChannels, missing.id)
	frame := []byte("shout")
	r.EnqueueToOtherSessionsInEmpire(sender.id, sender.ch, [][]byte{frame})
	for _, tc := range []struct {
		p    peer
		want bool
	}{{sender, false}, {same, true}, {remote, false}, {enemy, false}, {missing, true}, {zero, false}, {dead, false}, {otherMap, false}, {alias, true}, {disconnected, false}} {
		got := tc.p.q.flush()
		if tc.want {
			if len(got) != 1 || !bytes.Equal(got[0], frame) {
				t.Errorf("%s: frames %q", tc.p.ch.Name, got)
			}
		} else if len(got) != 0 {
			t.Errorf("%s: unexpected frames %q", tc.p.ch.Name, got)
		}
	}
	r.sessionChannels[sender.id] = 2
	r.EnqueueToOtherSessionsInEmpire(sender.id, sender.ch, [][]byte{frame})
	for _, p := range []peer{sender, same, remote, enemy, missing, zero, dead, otherMap, alias, disconnected} {
		if got := p.q.flush(); len(got) != 0 {
			t.Errorf("remote origin reached %s: %q", p.ch.Name, got)
		}
	}
}
