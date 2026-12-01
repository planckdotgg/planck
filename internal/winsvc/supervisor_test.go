package winsvc

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

// fakeLauncher records starts and hands out workers the test controls.
type fakeLauncher struct {
	mu       sync.Mutex
	console  uint32
	none     bool
	failNext int
	starts   []uint32
	workers  []*fakeWorker
	started  chan *fakeWorker
}

func newFakeLauncher(console uint32) *fakeLauncher {
	return &fakeLauncher{console: console, started: make(chan *fakeWorker, 16)}
}

func (l *fakeLauncher) ConsoleSession() (uint32, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.console, !l.none
}

func (l *fakeLauncher) setConsole(sid uint32, none bool) {
	l.mu.Lock()
	l.console, l.none = sid, none
	l.mu.Unlock()
}

func (l *fakeLauncher) Start(sid uint32) (Worker, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.starts = append(l.starts, sid)
	if l.failNext > 0 {
		l.failNext--
		return nil, errors.New("CreateProcessAsUser: access denied")
	}
	w := &fakeWorker{session: sid, done: make(chan struct{})}
	l.workers = append(l.workers, w)
	l.started <- w
	return w, nil
}

func (l *fakeLauncher) startCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.starts)
}

type fakeWorker struct {
	session uint32
	once    sync.Once
	done    chan struct{}
	code    uint32
	mu      sync.Mutex
	stopped bool
	grace   time.Duration
	closes  int
}

func (w *fakeWorker) Done() <-chan struct{} { return w.done }
func (w *fakeWorker) ExitCode() uint32      { return w.code }
func (w *fakeWorker) exit(code uint32) {
	w.code = code
	w.once.Do(func() { close(w.done) })
}
func (w *fakeWorker) Stop(grace time.Duration) {
	w.mu.Lock()
	w.stopped, w.grace = true, grace
	w.mu.Unlock()
	w.exit(0)
}
func (w *fakeWorker) Close() {
	w.mu.Lock()
	w.closes++
	w.mu.Unlock()
}
func (w *fakeWorker) closeCount() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closes
}
func (w *fakeWorker) wasStopped() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.stopped
}

// fakeClock fires timers when the test advances it.
type fakeClock struct {
	mu     sync.Mutex
	t      time.Time
	timers []fakeTimer
	asked  chan time.Duration
}

type fakeTimer struct {
	at time.Time
	ch chan time.Time
	d  time.Duration
}

func newFakeClock() *fakeClock {
	return &fakeClock{t: time.Unix(1000, 0), asked: make(chan time.Duration, 16)}
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) after(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	ch := make(chan time.Time, 1)
	c.timers = append(c.timers, fakeTimer{at: c.t.Add(d), ch: ch, d: d})
	c.mu.Unlock()
	c.asked <- d
	return ch
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
	kept := c.timers[:0]
	for _, tm := range c.timers {
		if !tm.at.After(c.t) {
			tm.ch <- c.t
			continue
		}
		kept = append(kept, tm)
	}
	c.timers = kept
}

type harness struct {
	t      *testing.T
	l      *fakeLauncher
	clock  *fakeClock
	events chan Event
	cancel context.CancelFunc
	done   chan struct{}
	logs   chan string
}

func startHarness(t *testing.T, l *fakeLauncher) *harness {
	t.Helper()
	h := &harness{t: t, l: l, clock: newFakeClock(), events: make(chan Event), done: make(chan struct{}), logs: make(chan string, 64)}
	s := &Supervisor{Launcher: l, Grace: 5 * time.Second, MinBackoff: time.Second, MaxBackoff: 8 * time.Second,
		StableAfter: 30 * time.Second, NoConsolePoll: 2 * time.Second, now: h.clock.now, after: h.clock.after,
		Logf: func(f string, a ...any) {
			line := fmt.Sprintf(f, a...)
			t.Log(line)
			select {
			case h.logs <- line:
			default:
			}
		}}
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	go func() { s.Run(ctx, h.events); close(h.done) }()
	t.Cleanup(func() { cancel(); <-h.done })
	return h
}

func (h *harness) worker() *fakeWorker {
	h.t.Helper()
	select {
	case w := <-h.l.started:
		return w
	case <-time.After(5 * time.Second):
		h.t.Fatal("no worker started")
		return nil
	}
}

// timer waits for the supervisor to set a timer and returns its length.
func (h *harness) timer() time.Duration {
	h.t.Helper()
	select {
	case d := <-h.clock.asked:
		return d
	case <-time.After(5 * time.Second):
		h.t.Fatal("no timer set")
		return 0
	}
}

func (h *harness) noWorker() {
	h.t.Helper()
	select {
	case w := <-h.l.started:
		h.t.Fatalf("a worker started in session %d", w.session)
	case <-time.After(50 * time.Millisecond):
	}
}

// TestSupervisorRestartsWithBackoff: a worker that keeps exiting soon after
// it starts is restarted after 1, 2, 4, 8, 8 s; one that ran long enough
// is restarted after the minimum again.
func TestSupervisorRestartsWithBackoff(t *testing.T) {
	h := startHarness(t, newFakeLauncher(1))
	w := h.worker()
	for _, want := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 8 * time.Second} {
		w.exit(1)
		if d := h.timer(); d != want {
			t.Fatalf("restart after %v, want %v", d, want)
		}
		h.noWorker()
		h.clock.advance(want)
		w = h.worker()
		if w.session != 1 {
			t.Fatalf("worker in session %d", w.session)
		}
	}
	h.clock.advance(time.Minute)
	w.exit(1)
	if d := h.timer(); d != time.Second {
		t.Fatalf("restart after a stable run waits %v, want 1s", d)
	}
}

// TestSupervisorFollowsConsoleSession: when the console moves to another
// session (a user switch, or RDP taking it), the worker stops gracefully
// and a new one starts there; an event that leaves the session as it was
// changes nothing.
func TestSupervisorFollowsConsoleSession(t *testing.T) {
	l := newFakeLauncher(1)
	h := startHarness(t, l)
	w1 := h.worker()
	h.events <- SessionChanged
	h.noWorker()
	if w1.wasStopped() {
		t.Fatal("an event in the same session stopped the worker")
	}
	l.setConsole(2, false)
	h.events <- SessionChanged
	w2 := h.worker()
	if !w1.wasStopped() || w1.grace != 5*time.Second || w2.session != 2 {
		t.Fatalf("old stopped %v (grace %v), new in session %d", w1.wasStopped(), w1.grace, w2.session)
	}
}

// TestSupervisorWaitsForConsole: with no session at the console it polls,
// and starts the worker once one connects, at once on the event.
func TestSupervisorWaitsForConsole(t *testing.T) {
	l := newFakeLauncher(0)
	l.setConsole(0, true)
	h := startHarness(t, l)
	if d := h.timer(); d != 2*time.Second {
		t.Fatalf("polls every %v", d)
	}
	h.noWorker()
	h.clock.advance(2 * time.Second)
	h.timer()
	l.setConsole(3, false)
	h.events <- SessionChanged
	if w := h.worker(); w.session != 3 {
		t.Fatalf("worker in session %d", w.session)
	}
}

// TestSupervisorRetriesFailedStart: a start that fails is retried with
// backoff, not given up on.
func TestSupervisorRetriesFailedStart(t *testing.T) {
	l := newFakeLauncher(1)
	l.failNext = 2
	h := startHarness(t, l)
	if d := h.timer(); d != time.Second {
		t.Fatalf("first retry after %v", d)
	}
	h.clock.advance(time.Second)
	if d := h.timer(); d != 2*time.Second {
		t.Fatalf("second retry after %v", d)
	}
	h.clock.advance(2 * time.Second)
	h.worker()
	if n := l.startCount(); n != 3 {
		t.Fatalf("%d starts", n)
	}
}

// TestSupervisorStopsWorkerOnShutdown: stopping the service stops the
// worker gracefully before Run returns, and starts no other.
func TestSupervisorStopsWorkerOnShutdown(t *testing.T) {
	l := newFakeLauncher(1)
	h := startHarness(t, l)
	w := h.worker()
	h.cancel()
	select {
	case <-h.done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return")
	}
	if !w.wasStopped() {
		t.Fatal("the worker was not stopped")
	}
	if n := l.startCount(); n != 1 {
		t.Fatalf("%d starts", n)
	}
}

// TestSupervisorClosesEveryWorker: each worker is closed exactly once,
// whether it crashed, was moved to another session, or was stopped with the
// service, so no process, job or event handle outlives it.
func TestSupervisorClosesEveryWorker(t *testing.T) {
	l := newFakeLauncher(1)
	h := startHarness(t, l)
	var all []*fakeWorker
	w := h.worker()
	all = append(all, w)
	for _, d := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second} {
		w.exit(1)
		h.timer()
		h.clock.advance(d)
		w = h.worker()
		all = append(all, w)
	}
	l.setConsole(2, false)
	h.events <- SessionChanged
	w = h.worker()
	all = append(all, w)
	h.cancel()
	<-h.done
	for i, w := range all {
		if n := w.closeCount(); n != 1 {
			t.Fatalf("worker %d closed %d times, want 1", i, n)
		}
	}
}
