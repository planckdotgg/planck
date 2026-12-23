package main

import (
	"net/netip"
	"testing"

	"github.com/planckdotgg/planck/pkg/config"
	"github.com/planckdotgg/planck/pkg/tailscale"
)

func TestQuickPairedPeer(t *testing.T) {
	for _, addr := range []string{"100.64.0.1:49000", "", "100.64.0.2:49000"} {
		dir := t.TempDir()
		if err := config.UpdateClientConfig(dir, func(c *config.ClientConfig) error {
			return c.Pin(config.PinnedHost{HostID: "pinned", Name: "desk", LastAddr: "10.0.0.1:49000", LastTailscaleAddr: addr, CertFingerprint: testFP})
		}); err != nil {
			t.Fatal(err)
		}
		b, _ := newTestBackend(t, dir, nil)
		b.finder.mu.Lock()
		b.finder.status = &tailscale.Status{Peers: []tailscale.Node{{HostName: "desk", TailscaleIPs: []netip.Addr{netip.MustParseAddr("100.64.0.1")}}}}
		b.finder.mu.Unlock()
		id, err := b.quickConnect("desk")
		if addr == "100.64.0.2:49000" {
			if _, ok := err.(*ambiguousHostError); !ok {
				t.Fatal("distinct hosts merged", id, err)
			}
		} else if id != "pinned" || err != nil {
			t.Errorf("%q: %s %v", addr, id, err)
		}
	}
}
