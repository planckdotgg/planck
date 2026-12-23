// Package ui is Planck's desktop client interface, drawn with MyGo: the
// icon rail, the Hosts, Statistics and Settings screens, and the stream
// view with its overlay. It reads and drives a Backend and holds no networking
// of its own.
package ui

import (
	"context"
	"errors"
	"os"
	"reflect"
	"runtime"
	"sync"

	"github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/internal/ui/theme"
)

// Screen is a rail destination.
type Screen int

const (
	ScreenHosts Screen = iota
	ScreenStatistics
	ScreenSettings
)

// App is the client UI. Build it with NewApp and mount Content in a
// window. Its views are made once; what they show follows the backend
// through rev, which Notify and the app's own handlers move on. Notify and
// the backend's change callback may run on any goroutine.
type App struct {
	backend    Backend
	theme      *mui.Theme
	goos       string
	streamView func()
	window     WindowHook
	cursor     CursorHook
	sysKeys    SystemKeysHook
	// streamWin, when set, shows streams in a window of their own
	// (StreamContent), and the window Content is in keeps the launcher.
	streamWin StreamWindowHook
	// videoTheme is theme with a clear window background, for a stream
	// view whose video shows under the UI's layer.
	videoTheme *mui.Theme

	// rev moves on as the backend or the app's own state changes: every
	// binding that reads either reads it first. bump moves it on.
	rev                           *mui.Signal[uint64]
	telM                          *mui.Memo[Telemetry]
	hostsM                        *mui.Memo[[]HostInfo]
	pairM                         *mui.Memo[PairState]
	hostingM                      *mui.Memo[HostingState]
	settingsM                     *mui.Memo[Settings]
	quickConnect, pin, renameText *mui.Signal[string]

	// Main-thread state, written only by handlers, which bump rev.
	screen Screen
	// fpMatch is whether the user ticked that the fingerprints match.
	fpMatch   *mui.Signal[bool]
	streaming bool
	// ovl is the stream overlay.
	ovl overlay
	// ovlLive is set once the overlay began for the live stream.
	ovlLive bool
	// ovlRev counts the overlay's steps, which its bindings follow
	// (ovlTracks); ovlC is the window drawing it, and ovlCancel stops
	// the wake ovlStep waits for.
	ovlRev    *mui.Signal[uint64]
	ovlC      *mui.Context
	ovlCancel func()
	// streamFull is set while the window is full screen because the
	// stream's controls made it so, which the stream's end undoes;
	// streamFullSeen once the window was seen full screen since.
	streamFull, streamFullSeen bool
	// renaming is the HostID whose card shows the rename body; renameOpen
	// selects its text as it opens.
	renaming   string
	renameOpen bool
	renameErr  string
	// removing is the HostID whose card asks to confirm its removal.
	removing  string
	removeErr string
	// quickIn is the Quick connect field, which the empty grid's link
	// focuses.
	quickIn     *mui.TextInputElement
	machineName string
	// ovScope is whose stream format Settings edits; drafts are its
	// text fields.
	ovScope overrideScope
	drafts  drafts
	// set is the Settings page's own state: its category and search.
	set settingsState
	// cal is the Auto-tune window.
	cal calibrateUI
	// stats keeps the Statistics page's charts, a sample a second.
	stats statsHistory
	// statsGen moves on with each sample kept, for the charts.
	statsGen *mui.Signal[uint64]

	mu sync.Mutex
	// ctx is the launcher's context, to post changes to from other
	// goroutines; nil before its view is made.
	ctx        *mui.Context
	connecting string
	// connectTarget is what the connect under way dials, and connectGen
	// counts connects, so that one replaced by another drops its result.
	connectTarget string
	connectGen    int
	// abandoned is set when the user closed the stream's window while it
	// was connecting: a connect that succeeds anyway is dropped.
	abandoned   bool
	cancel      context.CancelFunc
	connectErr  error
	settingsErr string
	hostingBusy bool
	pairBusy    bool
	// overlayShown is whether the overlay draws over the stream: the
	// button, its tab, the menu, the metrics window or the toast; and
	// overlayRest its shapes while only the button rests. onOverlay hears
	// them change.
	overlayShown bool
	overlayRest  *OverlayRest
	onOverlay    func(OverlayState)
	// micErr is why the last unmute failed.
	micErr string
	// measureBusy is set while Settings → Host measures the encoders;
	// measureErr is why the last reading failed.
	measureBusy bool
	measureErr  string
}

// NewApp returns the UI driving backend, and subscribes to its changes.
func NewApp(backend Backend) *App {
	a := &App{backend: backend, theme: theme.Planck(), goos: runtime.GOOS}
	a.machineName, _ = os.Hostname()
	a.rev = mui.NewSignal[uint64](0)
	a.telM = memoOf(a, backend.Telemetry)
	a.hostsM = memoOf(a, backend.Hosts)
	a.pairM = memoOf(a, backend.Pairing)
	a.hostingM = memoOf(a, backend.Hosting)
	a.settingsM = memoOf(a, backend.Settings)
	a.quickConnect = mui.NewSignal("")
	a.pin = mui.NewSignal("")
	a.renameText = mui.NewSignal("")
	a.fpMatch = mui.NewSignal(false)
	a.statsGen = mui.NewSignal[uint64](0)
	a.ovlRev = mui.NewSignal[uint64](0)
	a.ovl.menuOpen = mui.NewSignal(false)
	a.initSettingsState()
	backend.Subscribe(a.Notify)
	return a
}

// memoOf follows read, a getter of the backend, as rev moves on: a
// binding reading it runs again only when what it returns changed.
func memoOf[T any](a *App, read func() T) *mui.Memo[T] {
	return mui.NewMemoFunc(func() T {
		a.rev.Get()
		return read()
	}, func(x, y T) bool { return reflect.DeepEqual(x, y) })
}

// bump tells the bindings that read the app's or the backend's state to
// read it again. Main thread, in a handler or a Watch's apply.
func (a *App) bump() { a.rev.Set(a.rev.Peek() + 1) }

// tracks has the binding running it follow rev.
func (a *App) tracks() { a.rev.Get() }

func (a *App) tel() Telemetry        { return a.telM.Get() }
func (a *App) hosts() []HostInfo     { return a.hostsM.Get() }
func (a *App) pairState() PairState  { return a.pairM.Get() }
func (a *App) hosting() HostingState { return a.hostingM.Get() }
func (a *App) settings() Settings    { return a.settingsM.Get() }

// locked returns what fn reads of the state other goroutines change,
// under a.mu, following rev.
func locked[T any](a *App, fn func() T) T {
	a.rev.Get()
	a.mu.Lock()
	defer a.mu.Unlock()
	return fn()
}

func (a *App) connectingName() string { return locked(a, func() string { return a.connecting }) }

// Content is the window content to give mygo.WindowOptions.Content.
func (a *App) Content() *mui.Content { return mui.View(a.View) }

// StreamContent is the content of the stream's own window, for an app
// that set SetStreamWindow.
func (a *App) StreamContent() *mui.Content { return mui.View(a.StreamView) }

// SetStreamWindow has streams show in a window of their own, which h opens
// and closes, while Content keeps Hosts, Statistics and Settings. Call it on
// the main thread before the first frame.
func (a *App) SetStreamWindow(h StreamWindowHook) { a.streamWin = h }

// SetStreamView sets what makes the video under the overlay, such as an
// element a GPU surface presents into. Without one the stream view shows
// the letterbox well. With one, a live stream paints no background at
// all, so that a surface beneath the window's UI layer shows through.
func (a *App) SetStreamView(build func()) {
	a.streamView = build
	t := *a.theme
	t.Background = style.Transparent
	a.videoTheme = &t
}

// Notify tells the views the backend changed. Safe from any goroutine.
func (a *App) Notify() {
	a.mu.Lock()
	c := a.ctx
	a.mu.Unlock()
	if c != nil {
		c.Post(a.bump)
	}
}

// post runs fn on the main thread as a handler, and bumps rev after it.
// Safe from any goroutine; without a window yet fn runs at once.
func (a *App) post(fn func()) {
	a.mu.Lock()
	c := a.ctx
	a.mu.Unlock()
	if c == nil {
		fn()
		return
	}
	c.Post(func() {
		fn()
		a.bump()
	})
}

// StreamWindowClosed tells the app the user closed the stream's window:
// the stream, or the connect under way, ends. Call it on the main thread.
func (a *App) StreamWindowClosed() {
	a.mu.Lock()
	if a.connecting != "" {
		a.abandoned = true
	}
	a.mu.Unlock()
	a.cancelConnect()
	if a.backend.Telemetry().Connected {
		a.disconnect()
	}
	a.bump()
}

// SetWindow gives the stream overlay the window, for its Fullscreen
// switch. Call it on the main thread.
func (a *App) SetWindow(w WindowHook) { a.window = w }

// SetCursor gives the stream overlay the mouse lock, for its shortcut and
// its switch. Call it on the main thread.
func (a *App) SetCursor(h CursorHook) { a.cursor = h }

// SetSystemKeys has the stream overlay say when immersive mode cannot
// capture the system's keys. Call it before Run.
func (a *App) SetSystemKeys(h SystemKeysHook) { a.sysKeys = h }

// OnOverlayChange registers fn to hear each time what the overlay draws
// over the stream changes, so that a video path the window's UI cannot
// draw over makes way for it, or draws the resting button itself. fn runs
// on the main thread and must not block.
func (a *App) OnOverlayChange(fn func(OverlayState)) {
	a.mu.Lock()
	a.onOverlay = fn
	a.mu.Unlock()
}

// setScreen shows a rail destination. Handlers only.
func (a *App) setScreen(s Screen) {
	a.screen = s
	a.bump()
}

// openHostSettings shows Settings with a host's own stream format.
func (a *App) openHostSettings(h HostInfo) {
	a.ovScope = overrideScope{hostID: h.ID, name: h.Name}
	a.drafts.err = ""
	a.set.cat = catVideo
	a.set.query.Set("")
	a.setScreen(ScreenSettings)
}

// inStream reports whether a stream, or the connect to one, has the
// window that shows it.
func (a *App) inStream() bool {
	return a.tel().Connected || a.connectingName() != ""
}

// View makes the launcher. Without SetStreamWindow a stream takes its
// place; with it the stream shows in StreamView, and View keeps the
// launcher.
func (a *App) View() {
	c := mui.Current()
	a.mu.Lock()
	a.ctx = c
	a.mu.Unlock()
	mui.OnCleanup(func() {
		a.mu.Lock()
		if a.ctx == c {
			a.ctx = nil
		}
		a.mu.Unlock()
	})
	a.follow(c, false)
	a.sampleEverySecond(c)
	mui.DynamicOn(func() bool { return a.streamWin == nil && a.inStream() }, func(stream bool) {
		if stream {
			a.streamScreen(false)
			return
		}
		a.launcher()
	})
}

// launcher is the rail and the screen it shows.
func (a *App) launcher() {
	mui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(theme.RoleGround)).Children(func() {
		a.rail()
		mui.DynamicOn(func() Screen { a.tracks(); return a.screen }, func(s Screen) {
			if s == ScreenSettings {
				a.settingsScreen()
				return
			}
			mui.ScrollView().Style(style.Grow(1), style.Height(style.Fill)).Children(func() {
				mui.Column().Style(style.Width(style.Fill), style.Padding(pagePadTop, theme.Space7)).Children(func() {
					switch s {
					case ScreenHosts:
						a.hostsScreen()
					case ScreenStatistics:
						a.statisticsScreen()
					}
				})
			})
		})
		a.calibrationModal()
	})
}

// StreamView makes the stream's own window (SetStreamWindow): the connect
// under way, or the stream and its overlay. Switching hosts shows the
// connect, and a window closing after its stream shows the empty well.
func (a *App) StreamView() {
	c := mui.Current()
	a.follow(c, true)
	a.streamScreen(true)
}

// follow has a window's theme and the app's stream state follow the
// backend: stream says the window is the stream's own.
func (a *App) follow(c *mui.Context, stream bool) {
	mui.Watch(func() bool { return a.videoShown(stream) }, func(video, _ bool) {
		if video {
			c.SetTheme(a.videoTheme)
		} else {
			c.SetTheme(a.theme)
		}
	})
	mui.Watch(func() uint64 { return a.rev.Get() }, func(uint64, uint64) { a.step(c, stream) })
}

// videoShown reports whether the window shows a live stream through a
// stream view, which then paints no background.
func (a *App) videoShown(stream bool) bool {
	if a.streamView == nil {
		return false
	}
	tel, connecting := a.tel(), a.connectingName()
	if stream {
		return tel.Connected && connecting == ""
	}
	return a.streamWin == nil && tel.Connected
}

// step moves the app along the stream's start and end as the backend
// changes. stream says the window is the stream's own; it runs in a
// Watch's apply, so it may write.
func (a *App) step(c *mui.Context, stream bool) {
	split := a.streamWin != nil
	if stream {
		// The stream's window starts the overlay it draws.
		tel := a.backend.Telemetry()
		if tel.Connected && !a.ovlLive {
			a.beginOverlay(c)
		}
		a.SetReconnecting(tel.Reconnecting)
		return
	}
	a.mu.Lock()
	connecting, pairBusy := a.connecting, a.pairBusy
	a.mu.Unlock()
	now := c.Now()
	a.sampleStats(now)

	tel := a.backend.Telemetry()
	toHosts := false
	// A stream, even one started from another page, ends on Hosts.
	if a.streaming && !tel.Connected {
		toHosts = true
		a.noteOverlay(false, nil)
		if split {
			// The stream's window leaves full screen as it closes.
			a.streamFull, a.streamFullSeen = false, false
		} else {
			a.leaveStreamFullscreen()
		}
		if a.cursor != nil {
			a.cursor.StreamEnded()
		}
		a.ovlLive = false
	}
	if split && !a.streaming && tel.Connected {
		// A stream from the pairing panel, or one the backend started,
		// opens its window too; the launcher waits on Hosts.
		toHosts = true
		if !a.streamWin.StreamWindowOpen() {
			a.streamWin.OpenStreamWindow(tel.HostName)
		}
	}
	if !split && tel.Connected && !a.ovlLive {
		a.beginOverlay(c)
	}
	if !split || !tel.Connected {
		a.SetReconnecting(tel.Reconnecting)
	}
	if tel.Connected {
		a.watchStreamFullscreen()
	}
	changed := a.streaming != tel.Connected
	a.streaming = tel.Connected
	if toHosts {
		a.screen = ScreenHosts
		a.fpMatch.Set(false)
		a.pin.Set("")
	}
	if split && !tel.Connected && connecting == "" && !pairBusy && a.streamWin.StreamWindowOpen() {
		a.streamWin.CloseStreamWindow()
	}
	if changed || toHosts {
		a.bump()
	}
}

// beginOverlay starts the overlay for the live stream, in the window c
// that draws it.
func (a *App) beginOverlay(c *mui.Context) {
	sz := c.Size().Peek()
	a.ovl.begin(a.backend.OverlayLayout(), c.Now(), sz.Width, sz.Height)
	a.streamFull, a.streamFullSeen = false, false
	a.ovlLive = true
	a.bump()
}

// connect starts Backend.Connect off the main thread, opening the
// stream's window.
func (a *App) connect(target, name string) { a.startConnect(target, name, true) }

// startConnect starts Backend.Connect; window false leaves the stream's
// window to the stream, for a host that will most likely ask to pair
// first. A connect to another target replaces one under way, which the
// launcher may not show.
func (a *App) startConnect(target, name string, window bool) {
	a.runConnect(target, name, window, func(ctx context.Context) error { return a.backend.Connect(ctx, target) })
}

func (a *App) runConnect(target, name string, window bool, connect func(context.Context) error) {
	ctx, cancel := context.WithCancel(context.Background())
	a.mu.Lock()
	if a.connecting != "" {
		if a.connectTarget == target {
			a.mu.Unlock()
			cancel()
			return
		}
		a.cancel()
	}
	a.connectGen++
	gen := a.connectGen
	a.connecting, a.connectTarget, a.cancel, a.connectErr, a.abandoned = name, target, cancel, nil, false
	a.mu.Unlock()
	if a.streamWin != nil && window {
		a.streamWin.OpenStreamWindow(name)
	}
	a.bump()
	go func() {
		err := connect(ctx)
		a.mu.Lock()
		if a.connectGen != gen {
			a.mu.Unlock()
			cancel()
			return
		}
		abandoned := a.abandoned && err == nil
		a.connecting, a.connectTarget, a.cancel, a.abandoned = "", "", nil, false
		toPairing := errors.Is(err, ErrPairingRequired)
		if err != nil && !toPairing && !errors.Is(err, context.Canceled) {
			a.connectErr = err
		}
		a.mu.Unlock()
		cancel()
		if abandoned {
			a.backend.Disconnect()
		}
		a.post(func() {
			if toPairing {
				// Hosts, on the pairing request Connect asked for.
				a.screen = ScreenHosts
				a.fpMatch.Set(false)
				a.pin.Set("")
			}
		})
	}()
}

// resume brings back the stream from h: its window, or, without one, the
// stream view in place of the launcher.
func (a *App) resume(h HostInfo) {
	if a.streamWin != nil && a.streaming {
		a.streamWin.OpenStreamWindow(h.Name)
		return
	}
	a.connect(h.ID, h.Name)
}

func (a *App) cancelConnect() {
	a.mu.Lock()
	cancel := a.cancel
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// setStreamFullscreen turns full screen on or off from the stream's
// controls.
func (a *App) setStreamFullscreen(on bool) {
	if a.window == nil {
		return
	}
	a.window.SetFullscreen(on)
	a.streamFull, a.streamFullSeen = on, false
	a.bump()
}

// watchStreamFullscreen forgets full screen the stream turned on once the
// user left it some other way. The window may take a while to get there,
// so leaving counts only after it was seen full screen.
func (a *App) watchStreamFullscreen() {
	if !a.streamFull || a.window == nil {
		return
	}
	switch full := a.window.Fullscreen(); {
	case full:
		a.streamFullSeen = true
	case a.streamFullSeen:
		a.streamFull, a.streamFullSeen = false, false
	}
}

// leaveStreamFullscreen undoes, as the stream ends, full screen its
// controls turned on.
func (a *App) leaveStreamFullscreen() {
	on := a.streamFull
	a.streamFull, a.streamFullSeen = false, false
	if on && a.window != nil && a.window.Fullscreen() {
		a.window.SetFullscreen(false)
	}
}

func (a *App) disconnect() {
	a.ovl.menuOpen.Set(false)
	a.backend.Disconnect()
	a.bump()
}

func (a *App) setHosting(on bool) {
	a.mu.Lock()
	if a.hostingBusy {
		a.mu.Unlock()
		return
	}
	a.hostingBusy = true
	a.mu.Unlock()
	a.bump()
	go func() {
		// The backend reports failures through Hosting().Err.
		_ = a.backend.SetHosting(context.Background(), on)
		a.mu.Lock()
		a.hostingBusy = false
		a.mu.Unlock()
		a.Notify()
	}()
}

// pairing runs a pairing step off the main thread; the backend reports
// its outcome through Pairing().
func (a *App) pairing(step func(ctx context.Context) error) {
	a.mu.Lock()
	if a.pairBusy {
		a.mu.Unlock()
		return
	}
	a.pairBusy = true
	a.mu.Unlock()
	a.bump()
	go func() {
		err := step(context.Background())
		paired := a.backend.Pairing().Status == PairPaired
		a.mu.Lock()
		a.pairBusy = false
		toHosts := err != nil && paired
		if toHosts {
			// Paired, so the host's PIN has changed: the error belongs on
			// Hosts, where connecting again needs none.
			a.connectErr = err
		}
		a.mu.Unlock()
		a.post(func() {
			if toHosts {
				a.screen = ScreenHosts
				a.fpMatch.Set(false)
				a.pin.Set("")
			}
		})
	}()
}

// ToggleMic mutes or unmutes the microphone of a live stream, for the
// overlay's Microphone switch and its hotkey. Safe from any goroutine.
func (a *App) ToggleMic() {
	t := a.backend.Telemetry()
	if !t.Connected {
		return
	}
	msg := ""
	if err := a.backend.SetMicMuted(!t.MicMuted); err != nil {
		msg = err.Error()
	}
	a.mu.Lock()
	a.micErr = msg
	a.mu.Unlock()
	a.Notify()
}

// saveSettings stores s if the controls changed it, keeping the error to
// show at the top of Settings. Handlers only.
func (a *App) saveSettings(before, s Settings) {
	if s == before {
		return
	}
	msg := ""
	if err := a.backend.SaveSettings(s); err != nil {
		msg = err.Error()
	}
	a.mu.Lock()
	a.settingsErr = msg
	a.mu.Unlock()
	a.bump()
}

// updateSettings changes the backend's settings with fn and saves them.
// Handlers only.
func (a *App) updateSettings(fn func(s *Settings)) {
	before := a.backend.Settings()
	s := before
	fn(&s)
	a.saveSettings(before, s)
}
