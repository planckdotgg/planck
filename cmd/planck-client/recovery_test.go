package main

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"testing"

	"github.com/planckdotgg/planck/internal/ui"
	"github.com/planckdotgg/planck/pkg/config"
	"github.com/planckdotgg/planck/pkg/tailscale"
)

func TestQuickDuplicateNames(t *testing.T) {
	dir := t.TempDir()
	if err := config.UpdateClientConfig(dir, func(c *config.ClientConfig) error {
		for i := 1; i <= 2; i++ {
			if err := c.Pin(config.PinnedHost{HostID: fmt.Sprint(i), Name: "desk", CertFingerprint: strings.Repeat(fmt.Sprint(i), 64), LastAddr: fmt.Sprintf("10.0.0.%d:41001", i)}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	b, _ := newTestBackend(t, dir, nil)
	id, err := b.quickConnect("DESK")
	var ambiguity *ambiguousHostError
	if !errors.As(err, &ambiguity) || !strings.Contains(err.Error(), "10.0.0.1") || !strings.Contains(err.Error(), "10.0.0.2") || !strings.Contains(err.Error(), "lan-direct") {
		t.Fatalf("id=%q err=%v", id, err)
	}
}

func TestChangedCertificateRecovery(t *testing.T) {
	h := startFakeHost(t, "off")
	addr := h.Addr().String()
	dir := t.TempDir()
	id := "addr:" + addr
	if err := config.UpdateClientConfig(dir, func(c *config.ClientConfig) error {
		return c.Pin(config.PinnedHost{HostID: id, CertFingerprint: testFP, LastAddr: addr})
	}); err != nil {
		t.Fatal(err)
	}
	b, _ := newTestBackend(t, dir, nil)
	err := b.Connect(t.Context(), id)
	if !errors.Is(err, config.ErrFingerprintMismatch) || !strings.Contains(err.Error(), testFP[:12]) || !strings.Contains(err.Error(), h.Fingerprint()[:12]) {
		t.Fatalf("mismatch: %v", err)
	}
	if b.Pairing().Status == ui.PairPending {
		t.Fatal("unrequested pairing")
	}
	var mismatch *config.PinMismatchError
	var recover *ui.PairAgainError
	if !errors.As(err, &mismatch) || !errors.As(err, &recover) || mismatch.Expected != testFP || mismatch.Received != h.Fingerprint() {
		t.Fatal(err)
	}
	if err := recover.PairAgain(t.Context()); !errors.Is(err, ui.ErrPairingRequired) {
		t.Fatal(err)
	}
	if p := b.Pairing(); p.Status != ui.PairPending || p.Fingerprint != h.Fingerprint() {
		t.Fatal(p)
	}
	if err := b.SubmitPIN(t.Context(), "246810"); err != nil {
		t.Fatal(err)
	}
	if err := recover.PairAgain(t.Context()); err == nil {
		t.Fatal("stale recovery deleted replacement pin")
	}
}

func TestLiveFileSettings(t *testing.T) {
	b, _ := newTestBackend(t, t.TempDir(), nil)
	s := b.HostSettings()
	if !s.FileTransfer {
		t.Fatal("missing default")
	}
	if err := b.SetHosting(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	h := b.host
	for _, on := range []bool{false, true} {
		s.FileTransfer = on
		if err := b.SetHostSettings(s); err != nil {
			t.Fatal(err)
		}
		stored, err := config.LoadHostConfig(b.dir)
		if err != nil || stored.FileTransfer != on || b.HostSettings().FileTransfer != on || b.host != h {
			t.Fatalf("setting %t not applied live: %v", on, err)
		}
	}
}

func TestDuplicateTailnetLabels(t *testing.T) {
	b, _ := newTestBackend(t, t.TempDir(), nil)
	b.finder.mu.Lock()
	b.finder.status = &tailscale.Status{Peers: []tailscale.Node{
		{DNSName: "desk.one.", TailscaleIPs: []netip.Addr{netip.MustParseAddr("100.64.0.1")}},
		{HostName: "desk", TailscaleIPs: []netip.Addr{netip.MustParseAddr("100.64.0.2")}},
	}}
	b.finder.mu.Unlock()
	_, err := b.quickConnect("desk")
	var ambiguity *ambiguousHostError
	if !errors.As(err, &ambiguity) || len(ambiguity.matches) != 2 {
		t.Fatal(err)
	}
	if id, err := b.quickConnect("desk.one"); err != nil || id != "100.64.0.1:41001" {
		t.Fatal(id, err)
	}
}
