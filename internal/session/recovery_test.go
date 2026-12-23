package session

import (
	"crypto/sha256"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/planckdotgg/planck/pkg/audio"
	"github.com/planckdotgg/planck/pkg/clipboard"
	"github.com/planckdotgg/planck/pkg/transport"
	"github.com/planckdotgg/planck/pkg/wire"
)

type brokenOutput struct{ closed atomic.Bool }

func (*brokenOutput) Write([]int16) error { return audio.ErrClosed }
func (p *brokenOutput) Close() error      { p.closed.Store(true); return nil }

func TestAudioReopensAfterWriteFailure(t *testing.T) {
	h := startHost(t, t.TempDir(), "127.0.0.1:0", nil, "off").host
	r := newClient(t, t.TempDir(), h.PIN())
	bad := new(brokenOutput)
	var opens atomic.Int32
	var first time.Time
	r.client.cfg.OpenAudioPlayer = func() (audio.Player, error) {
		switch opens.Add(1) {
		case 1:
			first = time.Now()
			return bad, nil
		case 2:
			return nil, audio.ErrClosed
		}
		if !bad.closed.Load() || time.Since(first) < 750*time.Millisecond {
			t.Error("output reopened before close or backoff")
		}
		return r.player, nil
	}
	if err := connect(t, r, h.Addr().String()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(4 * time.Second)
	for r.player.frames.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if opens.Load() != 3 || r.player.frames.Load() == 0 {
		t.Fatalf("opens=%d frames=%d", opens.Load(), r.player.frames.Load())
	}
}

type busyBoard struct {
	memBoard
	busy bool
}

func (b *busyBoard) Write(it clipboard.Item) error {
	if b.busy {
		b.busy = false
		return errors.New("busy")
	}
	return b.memBoard.Write(it)
}

func TestClipboardRetriesApply(t *testing.T) {
	b := &busyBoard{busy: true}
	s, err := startClipSync(b, ClipboardConfig{Receive: true}, nil, nil, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	data := []byte("same")
	item := &wire.Clip{Format: wire.ClipFormat(clipboard.Text), Hash: sha256.Sum256(data), Data: data}
	s.incoming(item)
	s.incoming(item)
	s.incoming(item)
	if len(b.written()) != 1 {
		t.Fatal("retry not applied exactly once")
	}
}

func TestClipboardRetriesSend(t *testing.T) {
	b := new(memBoard)
	sess := new(transport.Session)
	var attempts atomic.Int32
	s, err := startClipSync(b, ClipboardConfig{Send: true}, func() *transport.Session { attempts.Add(1); return sess }, func() bool { return true }, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	s.connected(sess)
	data := []byte("same")
	b.copy(clipboard.Item{Format: clipboard.Text, Data: data})
	waitFor(t, "send", func() bool { return attempts.Load() > 0 })
	b.copy(clipboard.Item{Format: clipboard.Text, Data: data})
	waitFor(t, "second send", func() bool { return attempts.Load() > 1 })
	s.close()
	if _, ok := s.guard.Outgoing(data); !ok {
		t.Fatal("failed send suppressed retry")
	}
}

func TestClipboardEnableDuringSession(t *testing.T) {
	host, client := new(memBoard), new(memBoard)
	h := startHostWith(t, t.TempDir(), "127.0.0.1:0", nil, "off", func(h *Host) { h.cfg.OpenClipboard = func() (clipboard.Board, error) { return host, nil } }).host
	r := newClient(t, t.TempDir(), h.PIN())
	defer r.client.Close()
	r.client.cfg.OpenClipboard = func() (clipboard.Board, error) { return client, nil }
	r.client.cfg.Clipboard.Send = true
	if err := connect(t, r, h.Addr().String()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "stream", func() bool { return h.liveSession() != nil })
	h.SetClipboard(ClipboardConfig{Receive: true})
	if host.watch == nil {
		t.Fatal("watcher not opened")
	}
	waitFor(t, "receive enabled", func() bool { return r.client.liveSession().PeerState().ClipboardRecv })
	client.copy(clipboard.Item{Format: clipboard.Text, Data: []byte("live")})
	waitFor(t, "clipboard delivered", func() bool { return len(host.written()) == 1 })
}

func TestLiveFileNegotiation(t *testing.T) {
	h := startHost(t, t.TempDir(), "127.0.0.1:0", nil, "off").host
	for _, on := range []bool{true, false} {
		h.SetFileTransfer(on)
		r := newClient(t, t.TempDir(), h.PIN())
		if err := connect(t, r, h.Addr().String()); err != nil {
			t.Fatal(err)
		}
		if got := r.client.FileRefusal(); (got == "") != on {
			t.Fatalf("allowed=%v refusal=%q", on, got)
		}
		r.client.Disconnect()
	}
}
