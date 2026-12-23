package session

import (
	"github.com/planckdotgg/planck/pkg/clipboard"
	"github.com/planckdotgg/planck/pkg/config"
	"testing"
	"time"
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
