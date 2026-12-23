package session

import (
	"crypto/sha256"
	"testing"
	"testing/synctest"
	"time"

	"github.com/planckdotgg/planck/pkg/clipboard"
	"github.com/planckdotgg/planck/pkg/config"
	"github.com/planckdotgg/planck/pkg/transport"
	"github.com/planckdotgg/planck/pkg/wire"
)

func TestPendingClipboard(t *testing.T) {
	d := startDuplex(t, false)
	d.client.SetClipboard(ClipboardConfig{})
	waitFor(t, "client not receiving", func() bool { return !d.host.liveSession().PeerState().ClipboardRecv })
	for _, text := range []string{"old", "latest"} {
		d.hostBoard.copy(clipboard.Item{Format: clipboard.Text, Data: []byte(text)})
	}
	time.Sleep(100 * time.Millisecond)
	d.host.SetClipboard(ClipboardConfig{})
	d.client.SetClipboard(ClipboardConfig{Receive: true})
	waitFor(t, "client receiving", func() bool { return d.host.liveSession().PeerState().ClipboardRecv })
	if len(d.clientBoad.written()) != 0 {
		t.Fatal("sent while disabled")
	}
	d.host.SetClipboard(ClipboardConfig{Send: true})
	waitFor(t, "pending clipboard", func() bool { return len(d.clientBoad.written()) > 0 })
	if got := d.clientBoad.written(); len(got) != 1 || string(got[0].Data) != "latest" {
		t.Fatalf("unexpected writes: %v", got)
	}
	d.host.SetClipboard(ClipboardConfig{Send: true, Receive: false})
	d.client.SetClipboard(ClipboardConfig{Send: true, Receive: true})
	d.clientBoad.copy(clipboard.Item{Format: clipboard.Text, Data: []byte("reverse")})
	time.Sleep(100 * time.Millisecond)
	d.host.SetClipboard(ClipboardConfig{Receive: true})
	waitFor(t, "peer wake", func() bool { return len(d.hostBoard.written()) == 1 })
}

func TestHostStoredClipboard(t *testing.T) {
	dir := t.TempDir()
	stored := config.DefaultHostConfig(dir)
	stored.Clipboard = config.ClipboardClientToHost
	if err := config.SaveHostConfig(dir, stored); err != nil {
		t.Fatal(err)
	}
	cfg := DefaultHostConfig()
	cfg.ConfigDir = dir
	h, err := NewHost(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Stop()
	if h.cfg.Clipboard != (ClipboardConfig{Receive: true}) {
		t.Fatalf("stored clipboard ignored: %+v", h.cfg.Clipboard)
	}
}

// Windows doesn't notify the watcher about our own clipboard writes.
type quietBoard struct{ memBoard }

func (*quietBoard) Write(clipboard.Item) error { return nil }

func TestClipboardPeerScope(t *testing.T) {
	b := new(quietBoard)
	s, err := startClipSync(b, ClipboardConfig{Send: true, Receive: true}, func() *transport.Session { return nil }, nil, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	item := clipboard.Item{Format: clipboard.Text, Data: []byte("local")}
	b.copy(item)
	if s.pending.Load() != nil {
		t.Fatal("queued before first connection")
	}
	sess := new(transport.Session)
	s.connected(sess)
	s.disconnected(true)
	b.copy(item)
	s.connected(sess)
	if s.pending.Load() == nil {
		t.Fatal("lost pending across reconnect")
	}
	data := []byte("newer")
	s.incoming(&wire.Clip{Format: wire.ClipFormat(clipboard.Text), Hash: sha256.Sum256(data), Data: data})
	if s.pending.Load() != nil {
		t.Fatal("kept stale pending after remote write")
	}
	b.copy(item)
	s.disconnected(false)
	b.copy(item)
	if s.pending.Load() != nil {
		t.Fatal("queued after explicit disconnect")
	}
}

func TestClipboardReconnectExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &clipSync{}
		s.connected(new(transport.Session))
		s.pending.Store(&pendingCopy{peer: s.peer})
		s.disconnected(true)
		time.Sleep(11 * time.Second)
		synctest.Wait()
		if s.pending.Load() != nil || s.peer != nil {
			t.Fatal("retained disconnected clipboard")
		}
	})
}
