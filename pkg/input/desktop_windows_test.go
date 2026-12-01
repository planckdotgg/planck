//go:build windows

package input

import (
	"errors"
	"testing"

	"golang.org/x/sys/windows"
)

// TestSendRetriesOnInputDesktop: a SendInput that fails, as it does on a
// thread left on the old desktop when UAC's secure desktop comes up, moves
// the thread to the input desktop and posts once more. A resync that fails
// returns the first error; a send that works never resyncs.
func TestSendRetriesOnInputDesktop(t *testing.T) {
	denied := windows.ERROR_ACCESS_DENIED
	cases := []struct {
		name        string
		fails       int
		resyncErr   error
		wantPosts   int
		wantResyncs int
		wantErr     bool
	}{
		{"works", 0, nil, 1, 0, false},
		{"desktop switched", 1, nil, 2, 1, false},
		{"still blocked", 9, nil, 2, 1, true},
		{"cannot open the input desktop", 9, denied, 1, 1, true},
	}
	for _, c := range cases {
		posts, resyncs := 0, 0
		s := &SendInputInjector{
			post: func(*inputRecord) error {
				posts++
				if posts <= c.fails {
					return denied
				}
				return nil
			},
			resync: func() error { resyncs++; return c.resyncErr },
		}
		err := s.Inject(Event{Type: TypeMouseMoveRel, MouseRel: MouseMoveRel{DX: 1}})
		if posts != c.wantPosts || resyncs != c.wantResyncs || (err != nil) != c.wantErr {
			t.Errorf("%s: %d posts, %d resyncs, err %v; want %d, %d, error %v", c.name, posts, resyncs, err, c.wantPosts, c.wantResyncs, c.wantErr)
		}
		if err != nil && !errors.Is(err, denied) {
			t.Errorf("%s: %v, want the send's own error", c.name, err)
		}
	}
}

func TestSASAsUser(t *testing.T) {
	if sasAsUser(true) != 0 || sasAsUser(false) != 1 {
		t.Fatal("SendSAS must pass AsUser FALSE as LocalSystem and TRUE otherwise")
	}
	if isLocalSystem(windows.GetCurrentProcessToken()) {
		t.Log("the test runs as LocalSystem")
	}
}
