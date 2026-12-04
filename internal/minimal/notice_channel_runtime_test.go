package minimal

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MikelCalvo/go-metin2-server/internal/config"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	"github.com/MikelCalvo/go-metin2-server/internal/ops"
	chatproto "github.com/MikelCalvo/go-metin2-server/internal/proto/chat"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

func TestChannelNoticeEndToEnd(t *testing.T) {
	registry := newSharedWorldRegistryWithTopology(worldruntime.NewBootstrapTopology(7))
	runtime := &gameRuntime{sharedWorld: registry}
	live := peerVisibilityCharacter("Live", 0x01030110, 0x02040110, 1100, 2100, 0, 101, 201)
	other := peerVisibilityCharacter("Other", 0x01030111, 0x02040111, 1200, 2200, 0, 102, 202)
	other.MapIndex = 42
	dead := peerVisibilityCharacter("Dead", 0x01030112, 0x02040112, 1300, 2300, 0, 103, 203)
	gone := peerVisibilityCharacter("Gone", 0x01030113, 0x02040113, 1400, 2400, 0, 104, 204)
	a, b, d, g := newPendingServerFrames(), newPendingServerFrames(), newPendingServerFrames(), newPendingServerFrames()
	registry.Join(live, a, nil)
	registry.Join(other, b, nil)
	deadID, _ := registry.Join(dead, d, nil)
	goneID, _ := registry.Join(gone, g, nil)
	registry.Leave(goneID)
	dead.Points[bootstrapPlayerPointValueIndex] = 0
	registry.UpdateCharacter(deadID, dead)
	for _, q := range []*pendingServerFrames{a, b, d, g} {
		_ = q.flush()
	}
	mux := ops.NewPprofMuxWithLocalRuntimeIntrospectionAndScopedNotice("gamed", runtime.BroadcastNotice, nil, nil, nil, nil, nil, nil, runtime.BroadcastNoticeForMap, runtime.BroadcastNoticeForChannel)
	request := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("  hello channel  "))
		req.RemoteAddr = "127.0.0.1:1234"
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	if rec := request("/local/notice?channel_id=8"); rec.Code != 400 {
		t.Fatalf("nonlocal: %d", rec.Code)
	}
	for _, q := range []*pendingServerFrames{a, b, d, g} {
		if frames := q.flush(); len(frames) != 0 {
			t.Fatalf("nonlocal queued %d", len(frames))
		}
	}
	if rec := request("/local/notice?channel_id=7"); rec.Code != 200 || rec.Body.String() != "queued 2\n" {
		t.Fatalf("local: %d %q", rec.Code, rec.Body.String())
	}
	for _, q := range []*pendingServerFrames{a, b} {
		frames := q.flush()
		if len(frames) != 1 {
			t.Fatalf("recipient frames %d", len(frames))
		}
		packet, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, frames[0]))
		if err != nil || packet.Type != chatproto.ChatTypeNotice || packet.VID != 0 || packet.Empire != 0 || packet.Message != "hello channel" {
			t.Fatalf("packet %+v %v", packet, err)
		}
	}
	for _, q := range []*pendingServerFrames{d, g} {
		if frames := q.flush(); len(frames) != 0 {
			t.Fatalf("excluded frames %d", len(frames))
		}
	}
	if rec := request("/local/notice"); rec.Code != 200 || rec.Body.String() != "queued 2\n" {
		t.Fatalf("global: %d %q", rec.Code, rec.Body.String())
	}
}

func TestChannelNoticeGameSessions(t *testing.T) {
	store := loginticket.NewFileStore(t.TempDir())
	first := peerVisibilityCharacter("First", 0x01030101, 0x02040101, 1100, 2100, 0, 101, 201)
	second := peerVisibilityCharacter("Second", 0x01030102, 0x02040102, 1300, 2300, 0, 102, 202)
	second.MapIndex = 42
	issuePeerTicket(t, store, "first", 0x11111111, first)
	issuePeerTicket(t, store, "second", 0x22222222, second)
	runtime, err := newGameRuntimeWithAccountStore(config.Service{LegacyAddr: ":13000", PublicAddr: "127.0.0.1"}, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	one, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "first", 0x11111111)
	two, _ := enterGameWithLoginTicket(t, runtime.SessionFactory(), "second", 0x22222222)
	defer closeSessionFlow(t, one)
	defer closeSessionFlow(t, two)
	_ = flushServerFrames(t, one)
	_ = flushServerFrames(t, two)
	mux := ops.NewPprofMuxWithLocalRuntimeIntrospectionAndScopedNotice("gamed", runtime.BroadcastNotice, nil, nil, nil, nil, nil, nil, runtime.BroadcastNoticeForMap, runtime.BroadcastNoticeForChannel)
	req := httptest.NewRequest(http.MethodPost, "/local/notice?channel_id=1", strings.NewReader("  game notice  "))
	req.RemoteAddr = "127.0.0.1:1234"
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Body.String() != "queued 2\n" {
		t.Fatalf("response %d %q", rec.Code, rec.Body.String())
	}
	for _, frames := range [][][]byte{flushServerFrames(t, one), flushServerFrames(t, two)} {
		if len(frames) != 1 {
			t.Fatalf("frames %d", len(frames))
		}
		packet, err := chatproto.DecodeChatDelivery(decodeSingleFrame(t, frames[0]))
		if err != nil || packet.Type != chatproto.ChatTypeNotice || packet.VID != 0 || packet.Empire != 0 || packet.Message != "game notice" {
			t.Fatalf("packet %+v %v", packet, err)
		}
	}
}
