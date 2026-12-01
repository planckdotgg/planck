// Package winsvc runs planck-host as a Windows service. The service runs in
// session 0 as LocalSystem, where nothing can be captured, so it only
// supervises: it starts a worker planck-host, also LocalSystem, in the
// session at the physical console, which can open the secure desktop that
// UAC prompts and the lock screen use. It restarts the worker when it
// exits and moves it when the console changes session.
//
// The supervisor is platform-neutral so it is tested everywhere; the
// Windows launcher and service glue are in the _windows files.
package winsvc

import (
	"context"
	"time"
)

// Launcher starts workers. The Windows one starts planck-host in a session
// with CreateProcessAsUser.
type Launcher interface {
	// ConsoleSession is the session at the physical console; false while
	// there is none (between a disconnect and the next connect).
	ConsoleSession() (uint32, bool)
	// Start starts a worker in session.
	Start(session uint32) (Worker, error)
}

// Worker is one running worker process.
type Worker interface {
	// Done is closed when the worker has exited.
	Done() <-chan struct{}
	// ExitCode is the worker's exit code once Done is closed.
	ExitCode() uint32
	// Stop asks the worker to stop, waits up to grace for it to exit, and
	// then terminates it. It returns once the worker has exited.
	Stop(grace time.Duration)
	// Close releases the worker's handles, terminating it if it still
	// runs. The supervisor calls it once for every worker it started.
	Close()
}

// Event is a change the service control manager reported.
type Event uint8

const (
	// SessionChanged: a session connected to or left the console, or a
	// user logged on or off.
	SessionChanged Event = iota + 1
)

// Supervisor keeps one worker running in the console session.
type Supervisor struct {
	Launcher Launcher
	Logf     func(format string, args ...any)
	// Grace is how long a stopping worker has to exit by itself.
	Grace time.Duration
	// MinBackoff and MaxBackoff bound the wait before restarting a worker
	// that exited or failed to start; it doubles while workers keep
	// failing within StableAfter of starting.
	MinBackoff, MaxBackoff time.Duration
	StableAfter            time.Duration
	// NoConsolePoll is how often the console is looked at while it has
	// no session.
	NoConsolePoll time.Duration
	// now and after stand in for the clock in tests.
	now   func() time.Time
	after func(time.Duration) <-chan time.Time
}

// NewSupervisor is a Supervisor with the service's timings.
func NewSupervisor(l Launcher, logf func(string, ...any)) *Supervisor {
	return &Supervisor{Launcher: l, Logf: logf, Grace: 5 * time.Second,
		MinBackoff: time.Second, MaxBackoff: 30 * time.Second, StableAfter: 30 * time.Second,
		NoConsolePoll: 2 * time.Second}
}

func (s *Supervisor) logf(format string, args ...any) {
	if s.Logf != nil {
		s.Logf(format, args...)
	}
}

// Run keeps a worker in the console session until ctx ends, then stops it
// and returns.
func (s *Supervisor) Run(ctx context.Context, events <-chan Event) {
	now, after := s.now, s.after
	if now == nil {
		now = time.Now
	}
	if after == nil {
		after = time.After
	}
	var (
		w        Worker
		session  uint32
		started  time.Time
		backoff  = s.MinBackoff
		retry    <-chan time.Time
		lastLost bool
	)
	start := func() {
		retry = nil
		sid, ok := s.Launcher.ConsoleSession()
		if !ok {
			if !lastLost {
				s.logf("planck-host service: no session at the console; waiting")
			}
			lastLost = true
			retry = after(s.NoConsolePoll)
			return
		}
		lastLost = false
		nw, err := s.Launcher.Start(sid)
		if err != nil {
			s.logf("planck-host service: start the host in session %d: %v; retrying in %v", sid, err, backoff)
			retry = after(backoff)
			backoff = min(backoff*2, s.MaxBackoff)
			return
		}
		w, session, started = nw, sid, now()
		s.logf("planck-host service: host started in session %d", sid)
	}
	stop := func(why string) {
		if w == nil {
			return
		}
		s.logf("planck-host service: stopping the host in session %d: %s", session, why)
		w.Stop(s.Grace)
		w.Close()
		w = nil
	}
	start()
	for {
		var done <-chan struct{}
		if w != nil {
			done = w.Done()
		}
		select {
		case <-ctx.Done():
			stop("the service is stopping")
			return
		case <-done:
			code := w.ExitCode()
			ran := now().Sub(started)
			w.Close()
			w = nil
			if ran >= s.StableAfter {
				backoff = s.MinBackoff
			}
			s.logf("planck-host service: the host in session %d exited with code %d after %v; restarting in %v", session, code, ran.Round(time.Second), backoff)
			retry = after(backoff)
			backoff = min(backoff*2, s.MaxBackoff)
		case ev := <-events:
			if ev != SessionChanged {
				continue
			}
			sid, ok := s.Launcher.ConsoleSession()
			if w != nil && ok && sid == session {
				continue
			}
			stop("the console changed session")
			backoff = s.MinBackoff
			start()
		case <-retry:
			start()
		}
	}
}
