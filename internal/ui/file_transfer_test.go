package ui

import (
	"testing"
	"time"
)

type fileFake struct {
	*fakeBackend
	cancel uint64
}

func (f *fileFake) FileRefusal() string                                  { return "" }
func (f *fileFake) CancelFileTransfer(id uint64)                         { f.cancel = id }
func (f *fileFake) SendFiles([]string, func(FileStatus)) (uint64, error) { return 1, nil }
func TestFilePill(t *testing.T) {
	f := &fileFake{fakeBackend: streamFake()}
	a, tt, p := newStreamTester(t, f.fakeBackend)
	check := func(s string) {
		t.Helper()
		tt.Advance(time.Second / 30)
		if !tt.HasText(s) {
			t.Fatalf("missing %s", s)
		}
	}
	a.SetFileDropActive(true)
	check("File transfers unavailable")
	a.SetFileDropActive(false)
	a.backend = f
	a.SetFileDropActive(true)
	check("Saves to Downloads/Planck")
	a.DropFiles([]string{"a"})
	check("Preparing files…")
	a.setTransfer(FileStatus{ID: 1, Count: 2, Total: 200, Received: 100})
	check("100 B / 200 B  50%")
	if err := tt.Click("Cancel"); err != nil || f.cancel != 1 || p.presses != 0 {
		t.Fatal(err, f.cancel, p.presses)
	}
	a.setTransfer(FileStatus{ID: 1, Done: true, Error: "Failed"})
	check("Failed")
	if err := tt.Click("Dismiss"); err != nil || a.ovl.transfer.Visible() {
		t.Fatal(err)
	}
	a.setTransfer(FileStatus{ID: 2, Done: true})
	check("Sent to Downloads/Planck")
	tt.Advance(5 * time.Second)
	if a.ovl.transfer.Visible() {
		t.Fatal("not dismissed")
	}
}
