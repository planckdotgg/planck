package ui

import (
	"context"
	"strings"
	"testing"

	"github.com/planckdotgg/planck/pkg/config"
)

func TestHostIncomingFilesSwitch(t *testing.T) {
	f := newFake()
	_, tt := settingsAt(t, f, catHost)
	clickScrolled(t, tt, "Allow incoming file transfers")
	if !f.HostSettings().FileTransfer {
		t.Fatal("switch did not enable transfers")
	}
}

func TestPairAgainAction(t *testing.T) {
	f := newFake()
	f.hosts = sampleHosts()
	_, tt := newTester(t, f)
	click(t, tt, "Connect to bigboi")
	called := make(chan struct{})
	f.connectResult <- &PairAgainError{Mismatch: &config.PinMismatchError{HostID: "h-bigboi", Expected: "111111111111", Received: "222222222222"}, PairAgain: func(context.Context) error { close(called); return ErrPairingRequired }}
	eventually(t, tt, func() bool { return tt.HasText("Forget & pair again") })
	texts := strings.Join(tt.Texts(), " ")
	if !strings.Contains(texts, "111111111111") || !strings.Contains(texts, "222222222222") {
		t.Fatal(texts)
	}
	click(t, tt, "Forget & pair again")
	eventually(t, tt, func() bool {
		select {
		case <-called:
			return !tt.HasText("Forget & pair again")
		default:
			return false
		}
	})
}
