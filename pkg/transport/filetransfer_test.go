package transport

import (
	"testing"
	"time"

	"github.com/planckdotgg/planck/pkg/wire"
)

func TestFileTransferOlderHostClipboard(t *testing.T) {
	got := make(chan *wire.Clip, 1)
	p := newPair(t, pairOpts{
		server: func(c *ServerConfig) { c.Handlers.Clipboard = func(clip *wire.Clip) { got <- clip } },
		client: func(c *ClientConfig) {
			c.Handlers.FileControl = func(*Session, wire.Message) {}
			c.Handlers.Clipboard = func(*wire.Clip) {}
		},
	})
	if p.client.PeerFeatures()&(wire.FeatureFileTransfer|wire.FeatureFilesDisabled) != 0 {
		t.Fatal("unexpected host feature")
	}
	if err := p.client.SendControl(&wire.FileOffer{}); err == nil {
		t.Fatal("sent file offer to older host")
	}
	if err := p.client.SendClipboard(t.Context(), wire.NewClip(wire.ClipText, [16]byte{1}, []byte("text"))); err != nil {
		t.Fatal(err)
	}
	select {
	case clip := <-got:
		if string(clip.Data) != "text" {
			t.Fatal("clipboard data changed")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("clipboard timed out")
	}
}
