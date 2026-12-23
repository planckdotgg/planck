package session

import (
	"context"
	"encoding/hex"
	"errors"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/planckdotgg/planck/pkg/transport"
	"github.com/planckdotgg/planck/pkg/wire"
)

func TestPINBackoff(t *testing.T) {
	for _, fixed := range []string{"", "123456"} {
		t.Run("fixed="+fixed, func(t *testing.T) {
			h := newTestHost(t, HostConfig{PIN: fixed}, &logBuf{})
			now := time.Now()
			h.pinNow = func() time.Time { return now }
			pin := h.PIN()
			try := func(ip string, correct bool) error {
				_, err := h.authorize(t.Context(), transport.AuthInfo{Method: wire.AuthPIN, RemoteAddr: netip.MustParseAddrPort(ip), PINVerified: correct})
				return err
			}
			for range 3 {
				if try("127.0.0.1:1", false) == nil {
					t.Fatal("wrong PIN accepted")
				}
			}
			if try("127.0.0.1:2", true) == nil {
				t.Fatal("changing port bypassed cooldown")
			}
			now = now.Add(time.Second)
			try("127.0.0.1:1", false)
			now = now.Add(time.Second)
			if try("127.0.0.1:3", true) == nil {
				t.Fatal("fourth failure did not double cooldown")
			}
			now = now.Add(time.Second)
			try("127.0.0.1:4", false)
			if (pin == h.PIN()) != (fixed != "") {
				t.Fatal("incorrect PIN rotation")
			}
			now = now.Add(59 * time.Second)
			if try("127.0.0.2:5", true) == nil {
				t.Fatal("global lockout bypassed")
			}
			now = now.Add(time.Second)
			if err := try("127.0.0.2:6", true); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPINWireDenial(t *testing.T) {
	h := newTestHost(t, HostConfig{}, &logBuf{})
	startTestHost(t, h)
	for _, pin := range []string{"bad", "bad", "bad", h.PIN()} {
		if err := dialSecurity(t, h, pin, wire.CodecHEVC); !errors.Is(err, transport.ErrAuthDenied) {
			t.Fatalf("expected denial, got %v", err)
		}
	}
}

func TestFailedPairingWrite(t *testing.T) {
	h, _ := newTrustHost(t, nil)
	if err := os.Mkdir(h.pairs.path, 0700); err != nil {
		t.Fatal(err)
	}
	info := tailscaleAuth("100.100.100.1:1")
	if _, err := h.trust(t.Context(), info); err == nil {
		t.Fatal("expected disk error")
	}
	if len(h.pairs.clients) != 0 {
		t.Fatal("published an unsaved pairing")
	}
}

func activeHost(t *testing.T) (*Host, *Client) {
	h := newTestHost(t, HostConfig{}, &logBuf{})
	startTestHost(t, h)
	r := newClient(t, t.TempDir(), h.PIN())
	if err := connect(t, r, h.Addr().String()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "active client", func() bool { return h.ConnectedClient() != "" })
	return h, r.client
}

func TestFailedRevokeDisconnects(t *testing.T) {
	h, c := activeHost(t)
	fp := h.ConnectedClient()
	done := c.Done()
	path := h.pairs.path
	if err := os.Rename(path, path+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := h.RevokeClient(fp); err == nil {
		t.Fatal("missing persistence error")
	}
	if h.ConnectedClient() != "" {
		t.Fatal("revoked stream still active")
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("client still connected")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".saved", path); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.PairedClients()[fp]; ok {
		t.Fatal("reloaded revoked trust")
	}
}

func TestExternalRevocation(t *testing.T) {
	h, _ := activeHost(t)
	fp := h.ConnectedClient()
	if err := RevokePairedClients(h.dir, []string{fp}); err != nil {
		t.Fatal(err)
	}
	if err := h.pairs.add([32]byte{1}, PairedClient{Method: "pin"}); err != nil {
		t.Fatal(err)
	}
	clients, err := LoadPairedClients(h.dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := clients[fp]; ok {
		t.Fatal("overwrote external revoke")
	}
	waitFor(t, "external disconnect", func() bool { return h.ConnectedClient() == "" })
}

func TestTailnetRevocationNeedsPIN(t *testing.T) {
	h, who := newTrustHost(t, nil)
	info := tailscaleAuth("100.100.100.1:1")
	if _, err := h.trust(t.Context(), info); err != nil {
		t.Fatal(err)
	}
	fp := hex.EncodeToString(info.ClientFingerprint[:])
	if err := RevokePairedClients(h.dir, []string{fp}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.trust(t.Context(), info); err == nil {
		t.Error("running host trusted revoked peer")
	}
	other, err := NewHost(HostConfig{ConfigDir: h.dir, WhoIs: who})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.trust(t.Context(), info); err == nil {
		t.Fatal("auto-paired after restart")
	}
	info.Method = wire.AuthPIN
	info.PINVerified = true
	if _, err := other.trust(t.Context(), info); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.pairs.lookup(info.ClientFingerprint); !ok {
		t.Fatal("PIN pairing did not restore trust")
	}
}

func dialSecurity(t *testing.T, h *Host, pin string, codec wire.Codec) error {
	cert, err := transport.NewIdentity("replacement")
	if err != nil {
		t.Fatal(err)
	}
	s, err := transport.Dial(context.Background(), h.Addr().String(), transport.ClientConfig{Certificate: cert, Name: "replacement", VerifyHost: transport.PinnedHost(h.fp), Auth: wire.AuthPIN, PIN: pin, Session: wire.SessionConfig{Codec: codec, FPS: 60, Slices: 1}})
	if s != nil {
		t.Cleanup(func() { s.Close() })
	}
	return err
}

func TestTakeoverAfterValidation(t *testing.T) {
	h, c := activeHost(t)
	fp := h.ConnectedClient()
	done := c.Done()
	if err := dialSecurity(t, h, "bad", wire.CodecHEVC); !errors.Is(err, transport.ErrAuthDenied) || h.ConnectedClient() != fp {
		t.Fatalf("failed auth displaced client: %v", err)
	}
	if err := dialSecurity(t, h, h.PIN(), wire.CodecPyroWave); err == nil || !strings.Contains(err.Error(), "capabilities") || h.ConnectedClient() != fp {
		t.Fatalf("invalid config displaced client: %v", err)
	}
	select {
	case <-done:
		t.Fatal("original stream ended")
	default:
	}
}

func TestTakeoverReason(t *testing.T) {
	h, c := activeHost(t)
	done := c.Done()
	if err := dialSecurity(t, h, h.PIN(), wire.CodecHEVC); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("original client still connected")
	}
	if err := c.Err(); err == nil || !strings.Contains(err.Error(), "taken over by replacement") {
		t.Fatalf("missing takeover reason: %v", err)
	}
}

func TestPairingStageNotPublishedOnEncodeError(t *testing.T) {
	h, _ := newTrustHost(t, nil)
	invalid := PairedClient{Method: "pin", PairedAt: time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)}
	if err := h.pairs.add([32]byte{1}, invalid); err == nil {
		t.Fatal("invalid time encoded")
	}
	if len(h.pairs.clients) != 0 {
		t.Fatal("unsaved pairing published")
	}
}

func TestConcurrentPairingStores(t *testing.T) {
	h, _ := newTrustHost(t, nil)
	const writers = 6
	start := make(chan struct{})
	results := make(chan error, writers)
	for i := range writers {
		p, err := loadPairings(h.pairs.path)
		if err != nil {
			t.Fatal(err)
		}
		go func() { <-start; results <- p.add([32]byte{byte(i)}, PairedClient{Method: "pin"}) }()
	}
	close(start)
	for range writers {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	clients, err := LoadPairedClients(h.dir)
	if err != nil || len(clients) != writers {
		t.Fatalf("stored %d/%d clients: %v", len(clients), writers, err)
	}
}
