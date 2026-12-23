package transport

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestHandshakeLimitPerIP(t *testing.T) {
	host, client := identities(t)
	sv := startServer(t, pinServerConfig(host))
	for range 4 {
		stallPeer(t, sv, ClientConfig{Certificate: client, VerifyHost: PinnedHost(CertFingerprint(host))})
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if _, err := sv.Accept(ctx); !errors.Is(err, ErrHandshakeBusy) {
		t.Fatalf("fourth handshake: %v", err)
	}
}
