//go:build darwin || windows

package input

import (
	"sync"
	"time"
)

// mu serializes all injection (including the shared Windows INPUT record),
// timer callbacks and Close. Stop alone cannot cancel a callback already waiting for mu.
type keyRepeat struct {
	mu              sync.Mutex
	closed          bool
	delay, interval time.Duration
	timer           *time.Timer
	key             KeyEvent
}

func (r *keyRepeat) stop() {
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
}

// inject runs with mu held. A failed release must still cancel repeat.
func (r *keyRepeat) inject(k KeyEvent, post func(KeyEvent, bool) error) error {
	err := post(k, false)
	r.key.Modifiers = k.Modifiers
	if k.Usage >= KeyLeftControl && k.Usage <= KeyRightGUI {
		return err
	}
	if !k.Pressed {
		if k.Usage == r.key.Usage {
			r.stop()
		}
		return err
	}
	r.stop()
	if err != nil {
		return err
	}
	r.key = k
	if r.delay <= 0 {
		r.delay = 500 * time.Millisecond
	}
	if r.interval <= 0 {
		r.interval = 33 * time.Millisecond
	}
	var timer *time.Timer
	timer = time.AfterFunc(r.delay, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.timer != timer {
			return
		}
		if post(r.key, true) != nil {
			r.stop()
			return
		}
		timer.Reset(r.interval)
	})
	r.timer = timer
	return nil
}
