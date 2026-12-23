package input

import (
	"testing"
	"testing/synctest"
	"time"
	"unsafe"
)

func TestRepeatScanCode(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var got []keybdInput
		s := &SendInputInjector{post: func(r *inputRecord) error { got = append(got, *(*keybdInput)(unsafe.Pointer(&r.mi))); return nil }}
		defer s.Close()
		for _, down := range []bool{true, false} {
			if err := s.Inject(Event{Type: TypeKey, Key: KeyEvent{Usage: KeyLeft, Pressed: down}}); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Second)
			synctest.Wait()
		}
		if len(got) < 3 || got[len(got)-1].flags&keyeventfKeyUp == 0 {
			t.Fatalf("missing repeat or release: %v", got)
		}
		for _, k := range got[:len(got)-1] {
			if k.scan != 0x4b || k.flags != keyeventfScanCode|keyeventfExtendedKey {
				t.Fatalf("unexpected repeat %+v", k)
			}
		}
	})
}
