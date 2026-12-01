package main

import (
	"context"
	"errors"
	"testing"

	"github.com/planckdotgg/planck/internal/session"
	"github.com/planckdotgg/planck/internal/ui"
	"github.com/planckdotgg/planck/internal/winsvc"
)

// TestHostingDefersToService: while the PlanckHost Windows service runs,
// the Hosting toggle starts no second host on its ports and identity, and
// says why; an installed but stopped service, or one that cannot be
// queried, leaves the toggle as it was.
func TestHostingDefersToService(t *testing.T) {
	var state winsvc.State
	var queryErr error
	started := 0
	b, err := newBackend(backendConfig{
		dir: t.TempDir(), name: "test-client", finder: newFinder("", nil, nil, t.Logf), tailscale: noTailnet{}, logf: t.Logf,
		hostService: func() (winsvc.State, error) { return state, queryErr },
		hostConfig: func(ui.Settings) session.HostConfig {
			started++
			return session.HostConfig{ConfigDir: t.TempDir(), Name: "hosting", ListenAddr: "127.0.0.1:0", DiscoveryAddr: "off", NoTailscale: true, NoAudio: true, Logf: t.Logf}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()

	state = winsvc.State{Installed: true, Running: true}
	if err := b.SetHosting(context.Background(), true); !errors.Is(err, errHostService) {
		t.Fatalf("hosting beside the service: %v", err)
	}
	if h := b.Hosting(); h.On || h.Err != errHostService.Error() || started != 0 {
		t.Fatalf("hosting state %+v, %d hosts started", h, started)
	}

	for _, c := range []struct {
		name  string
		state winsvc.State
		err   error
	}{
		{"stopped service", winsvc.State{Installed: true}, nil},
		{"query failed", winsvc.State{}, errors.New("access denied")},
	} {
		state, queryErr = c.state, c.err
		if err := b.SetHosting(context.Background(), true); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if h := b.Hosting(); !h.On {
			t.Fatalf("%s: hosting state %+v", c.name, h)
		}
		if err := b.SetHosting(context.Background(), false); err != nil {
			t.Fatal(err)
		}
	}
	if started != 2 {
		t.Errorf("%d hosts started, want 2", started)
	}
}
