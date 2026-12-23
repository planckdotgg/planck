//go:build darwin || windows

package input

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestKeyRepeat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := keyRepeat{delay: 10 * time.Millisecond, interval: time.Millisecond}
		var got []KeyEvent
		inject := func(u uint16, down bool, mods uint8) {
			r.mu.Lock()
			defer r.mu.Unlock()
			err := r.inject(KeyEvent{Usage: u, Pressed: down, Modifiers: mods}, func(k KeyEvent, repeat bool) error {
				if repeat {
					got = append(got, k)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		wait := func(ms int) { time.Sleep(time.Duration(ms)*time.Millisecond + time.Microsecond); synctest.Wait() }
		inject(KeyLeftShift, true, ModLeftShift)
		wait(20)
		inject(KeyLeft, true, ModLeftShift)
		wait(10)
		inject(KeyLeftShift, false, 0)
		wait(1)
		inject(KeyA, true, 0)
		inject(KeyLeft, false, 0)
		wait(10)
		inject(KeyA, false, 0)
		wait(20)
		inject(KeyB, true, 0)
		r.mu.Lock()
		r.stop()
		r.mu.Unlock()
		wait(20)
		want := []KeyEvent{{Usage: KeyLeft, Pressed: true, Modifiers: ModLeftShift}, {Usage: KeyLeft, Pressed: true}, {Usage: KeyA, Pressed: true}}
		if !slices.Equal(got, want) {
			t.Fatalf("repeats %+v, want %+v", got, want)
		}
	})
}
