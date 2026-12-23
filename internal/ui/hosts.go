package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/internal/ui/theme"
	"github.com/planckdotgg/planck/pkg/discovery"
)

const (
	cardSize float32 = 256
	// hostsColumn fits four cards and their gaps.
	hostsColumn = 4*cardSize + 3*theme.Space4
	cardInner   = cardSize - 2*theme.Space3 - 2
	plateHeight = 120
)

// cardState is which of the design's states a host card is drawn in.
type cardState int

const (
	cardOnline cardState = iota
	cardUnpaired
	cardConnected
	cardOffline
)

func hostCardState(h HostInfo) cardState {
	switch {
	case h.Connected:
		return cardConnected
	case !h.Online:
		return cardOffline
	case !h.Paired:
		return cardUnpaired
	}
	return cardOnline
}

// sortHosts orders the grid: the active session, online paired hosts by
// round trip (unmeasured last), online unpaired, then offline.
func sortHosts(hosts []HostInfo) {
	rank := func(h HostInfo) int {
		switch hostCardState(h) {
		case cardConnected:
			return 0
		case cardOnline:
			return 1
		case cardUnpaired:
			return 2
		}
		return 3
	}
	rtt := func(h HostInfo) float64 {
		if h.RTTMs <= 0 {
			return 1e9
		}
		return h.RTTMs
	}
	slices.SortStableFunc(hosts, func(a, b HostInfo) int {
		if r := cmp.Compare(rank(a), rank(b)); r != 0 || rank(a) != 1 {
			return r
		}
		return cmp.Compare(rtt(a), rtt(b))
	})
}

func hostsSubtitle(hosts []HostInfo) string {
	online := 0
	for _, h := range hosts {
		if h.Online {
			online++
		}
	}
	switch {
	case len(hosts) == 0:
		return "Searching your network and tailnet"
	case online == 1:
		return "1 online on your network and tailnet"
	}
	return fmt.Sprintf("%d online on your network and tailnet", online)
}

// sortedHosts is the grid's hosts in their order. Bindings read it.
func (a *App) sortedHosts() []HostInfo {
	hosts := slices.Clone(a.hosts())
	sortHosts(hosts)
	return hosts
}

// hostByID is the host id as the backend has it now, and whether it is
// still there.
func (a *App) hostByID(id string) (HostInfo, bool) {
	hosts := a.hosts()
	if i := slices.IndexFunc(hosts, func(h HostInfo) bool { return h.ID == id }); i >= 0 {
		return hosts[i], true
	}
	return HostInfo{}, false
}

func (a *App) hostsScreen() {
	a.followPairing()
	// A card renamed or removed that goes away takes its editor with it.
	mui.WatchFunc(a.hosts, func(hosts []HostInfo, _ []HostInfo) {
		if a.renaming != "" && !slices.ContainsFunc(hosts, func(h HostInfo) bool { return h.ID == a.renaming }) {
			a.cancelRename()
		}
		if a.removing != "" && !slices.ContainsFunc(hosts, func(h HostInfo) bool { return h.ID == a.removing && canRemove(h) }) {
			a.cancelRemove()
		}
	}, nil)

	mui.Column().Style(style.Width(style.Fill), style.MaxWidth(hostsColumn), style.AlignSelf(style.Center), style.Gap(theme.Space5)).Children(func() {
		sub := func() string {
			s := hostsSubtitle(a.hosts())
			if a.pairingView().open() {
				s += " · 1 pairing now"
			}
			return s
		}
		pageHeader("Hosts", sub, func() {
			button(buttonSecondary, "Refresh", false).OnClick(a.backend.RefreshHosts)
		})
		a.quickConnectBar(func() bool { return !a.pairingView().panel() })
		type panelKey struct{ shown, tailnet bool }
		mui.DynamicOn(func() panelKey {
			v := a.pairingView()
			return panelKey{v.panel(), v.panel() && v.p.TailscaleSameUser}
		}, func(k panelKey) {
			if k.shown {
				a.pairingPanel(k.tailnet)
			}
		})
		connectErr := func() error { return locked(a, func() error { return a.connectErr }) }
		mui.Show(func() bool { return connectErr() != nil }, func() {
			mui.Column().Style(style.Width(style.Fill), style.Gap(theme.Space2), style.Padding(theme.Space3, theme.Space4), style.Radius(theme.RadiusSm), style.BorderWidth(1), style.BorderColor(theme.RoleFault)).Children(func() {
				label(func() string {
					if err := connectErr(); err != nil {
						return "Could not connect: " + err.Error()
					}
					return ""
				}).Style(style.Width(style.Fill), style.TextColor(theme.RoleFault))
				mui.DynamicOn(func() *PairAgainError { e, _ := connectErr().(*PairAgainError); return e }, func(e *PairAgainError) {
					if e != nil {
						button(buttonSecondary, "Forget & pair again", false).OnClick(func() { a.runConnect(e.Mismatch.HostID, e.Mismatch.HostID, false, e.PairAgain) })
					}
				})
			})
		})
		mui.Show(func() bool { return len(a.hosts()) == 0 }, a.hostsEmpty, a.hostsGrid)
		a.tailnetFooter()
	})
}

// quickConnectHint says what the field takes.
const quickConnectHint = "address · name · peer ID · planck.gg/j/… share link"

// quickConnectBar takes an address, a name, a peer fingerprint or a share
// link typed by hand. Its Connect is the page's ember unless the pairing
// panel holds it.
func (a *App) quickConnectBar(primary func() bool) {
	submit := func() {
		if target := strings.TrimSpace(a.quickConnect.Peek()); target != "" {
			a.connect(target, target)
		}
	}
	mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space2), style.Align(style.Center)).Children(func() {
		var in *mui.TextInputElement
		field := mui.Row().Style(style.Grow(1), style.Height(pageFirstRowH), style.PaddingX(14), style.Gap(10),
			style.Align(style.Center), style.Radius(theme.RadiusSm), style.Background(theme.RoleRaised),
			style.BorderWidth(1), style.BorderColor(theme.RoleControlEdge), style.FocusWithin(style.BorderColor(theme.RoleFocus)))
		field.Children(func() {
			mui.Icon(theme.IconPrompt).Style(style.Width(theme.SizeIcon), style.Height(theme.SizeIcon), style.TextColor(theme.RoleText3))
			in = mui.TextInputBase(a.quickConnect).OnSubmit(submit)
			in.Label("Quick connect").Style(style.Grow(1), style.Shrink(1), style.Height(style.Fill),
				style.Font(theme.FontMono), style.FontSize(14), style.FontWeight(500),
				style.TextColor(theme.RoleText), style.CaretColor(theme.RoleAccent))
			caption(quickConnectHint).Style(style.SingleLine(true), style.NoShrink(true))
		})
		a.quickIn = in
		mui.Show(primary,
			func() {
				button(buttonPrimary, "Connect", false).Style(style.Width(132), style.Height(pageFirstRowH), style.NoShrink(true)).OnClick(submit)
			},
			func() {
				button(buttonSecondary, "Connect", false).Style(style.Width(132), style.Height(pageFirstRowH), style.NoShrink(true)).OnClick(submit)
			})
	})
}

func (a *App) hostsEmpty() {
	mui.Column().Style(style.Width(style.Fill), style.Height(cardSize), style.Padding(theme.Space6), style.Align(style.Center),
		style.Justify(style.Center), style.Gap(theme.Space4), style.Background(theme.RoleSurface), style.BorderWidth(1),
		style.BorderColor(theme.RoleBorder), style.Radius(theme.RadiusMd)).Children(func() {
		sliceStack(120, fixed(sliceStyle{
			landed:   [3]style.Color{theme.RoleText3.Alpha(0.12), theme.RoleText3.Alpha(0.12), theme.RoleText3.Alpha(0.12)},
			flight:   44,
			flightOf: theme.RoleAccent,
			animate:  true,
		}))
		heading("Looking for hosts", theme.TextHeading)
		label("Start Planck on the computer you want to play from. It shows up here on its own, over your LAN or your tailnet.").
			Style(style.TextColor(theme.RoleText3), style.FixedLineHeight(theme.LeadingBody), style.TextAlign(style.Center), style.MaxWidth(360))
		mui.Row().Style(style.Gap(theme.Space1), style.Align(style.Baseline)).Children(func() {
			caption("Know the address?")
			b := mui.ButtonBase().Label("Use quick connect").Style(style.Cursor(style.CursorPointer))
			b.Children(func() {
				caption("Use quick connect").Style(style.TextColor(theme.RoleAccent), style.FontWeight(600), style.Underline(true))
			})
			b.OnClick(func() {
				if a.quickIn != nil {
					a.quickIn.Focus()
				}
			})
		})
	})
}

func (a *App) hostsGrid() {
	mui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(theme.Space4), style.AlignContent(style.Start)).Children(func() {
		mui.For(a.sortedHosts, func(h HostInfo) string { return h.ID }, func(h HostInfo) {
			a.hostCard(h.ID)
		})
	})
}

// canConnect: a host found now, or a paired one at its last address,
// which discovery may never find (a host typed in by address).
func canConnect(h HostInfo) bool { return h.Online || h.Paired && h.Address != "" }

// cardMode is what a host card's body shows.
type cardMode int

const (
	modeBody cardMode = iota
	modeTrust
	modeRename
	modeRemove
)

func (a *App) hostCard(id string) {
	hm := mui.NewMemo(func() HostInfo { h, _ := a.hostByID(id); return h })
	h := hm.Get
	st := func() cardState { return hostCardState(h()) }
	pairing := func() bool { return a.pairingView().waiting(id) }
	card := mui.Column().Key(id).Style(style.Width(cardSize), style.Height(cardSize), style.NoShrink(true),
		style.Radius(theme.RadiusMd), style.Overflow(style.Clip), style.BorderWidth(1))
	hover := hovered(card)
	card.Style(style.Dynamic(func() style.Attr {
		bg, edge := theme.RoleSurface, theme.RoleBorder
		switch {
		case st() == cardConnected:
			edge = theme.RoleBorder.Mix(theme.RoleAccent, 0.55)
		case hover.Get() && st() != cardOffline:
			bg, edge = theme.RoleRaised, theme.RoleBorderStrong
		}
		return style.Of(style.Background(bg), style.BorderColor(edge))
	}))
	card.DrawOver(func(p *mui.Painter, r mui.Rect) {
		if card.FocusWithin() && a.renaming != id {
			p.Border(r, theme.RoleFocus, 2, theme.RadiusMd)
		}
	})
	repaintOn(card, func() { card.FocusWithin(); a.tracks() })
	card.Children(func() {
		a.slicePlate(id, h, st, hover.Get, pairing)
		mui.DynamicOn(func() cardMode {
			a.tracks()
			switch {
			case a.pairingView().onCard(id):
				return modeTrust
			case a.renaming == id:
				return modeRename
			case a.removing == id:
				return modeRemove
			}
			return modeBody
		}, func(m cardMode) {
			switch m {
			case modeTrust:
				a.trustBody(func() string { return h().Name })
			case modeRename:
				a.renameBody(id, h)
			case modeRemove:
				a.removeBody(id, h)
			default:
				a.cardBody(id, h, st, hover.Get, pairing)
			}
		})
	})
}

// slicePlate is the card's top: status, the frame arriving in slices, and
// the route pill.
func (a *App) slicePlate(id string, h func() HostInfo, st func() cardState, hover, pairing func() bool) {
	plate := mui.Column().Style(style.Width(style.Fill), style.Height(plateHeight-1), style.Padding(theme.Space3),
		style.Justify(style.SpaceBetween), style.Background(theme.RoleWell),
		style.When(func() bool { return st() == cardOffline }, style.Background(theme.RoleSurface.Mix(theme.RoleWell, 0.6))))
	plate.Draw(func(p *mui.Painter, r mui.Rect) {
		if hostCardState(mui.Untrack(h)) == cardConnected {
			p.Fill(r, theme.RoleWell.Mix(theme.RoleAccent, 0.14), 0)
		}
	})
	repaintOn(plate, func() { st() })
	plate.Children(func() {
		mui.Row().Style(style.Width(style.Fill), style.Height(16), style.Gap(7), style.Align(style.Center)).Children(func() {
			statusDot(st, pairing)
			type look struct {
				text   string
				col    style.Color
				weight int
			}
			now := func() look {
				switch {
				case pairing():
					return look{"Pairing", theme.RoleText2, 500}
				case st() == cardConnected:
					return look{"Connected", theme.RoleAccent, 600}
				case st() == cardUnpaired:
					return look{"Not paired", theme.RoleText2, 500}
				case st() == cardOffline:
					return look{"Offline", theme.RoleText3, 500}
				}
				return look{"Online", theme.RoleText2, 500}
			}
			caption(func() string { return now().text }).Style(style.SingleLine(true), style.Dynamic(func() style.Attr {
				l := now()
				return style.Of(style.TextColor(l.col), style.FontWeight(style.Weight(l.weight)))
			}))
			mui.Spacer()
			mui.Show(func() bool { return h().Paired }, func() { a.streamSettingsButton(id, h, hover) })
			a.pencil(id, h, hover)
			mui.Show(func() bool { return canRemove(h()) }, func() { a.removeButton(id, h, hover) })
		})
		sliceStack(cardInner, func() sliceStyle { return plateSlices(h(), st()) })
		a.routePill(h, st)
	})
	mui.Box().Style(style.Width(style.Fill), style.Height(1), style.NoShrink(true), style.Background(theme.RoleBorder),
		style.When(func() bool { return st() == cardConnected }, style.Background(theme.RoleBorder.Mix(theme.RoleAccent, 0.4))))
}

func statusDot(st func() cardState, pairing func() bool) {
	el := mui.Box().Style(style.Width(6), style.Height(6), style.NoShrink(true))
	el.Draw(func(p *mui.Painter, r mui.Rect) {
		switch s := mui.Untrack(st); {
		case mui.Untrack(pairing):
			p.Border(r, theme.RoleText2, 1.5, 3)
		case s == cardOffline:
			p.Border(r, theme.RoleText3, 1.5, 3)
		case s == cardConnected:
			p.Fill(r, theme.RoleAccent, 3)
		default:
			p.Fill(r, theme.RoleDirect, 3)
		}
	})
	repaintOn(el, func() { st(); pairing() })
}

// plateButton is one of the plate's small icon buttons.
func plateButton(name func() string, icon *mui.SVG, fg func() style.Attr) mui.Element {
	b := mui.ButtonBase().Label(name).Group().Style(style.Width(theme.SizeTargetMin), style.Height(theme.SizeTargetMin),
		style.Margin(-4), style.NoShrink(true), style.Radius(theme.RadiusXs), style.Cursor(style.CursorPointer),
		style.Align(style.Center), style.Justify(style.Center))
	b.Children(func() {
		mui.Icon(icon).Style(style.Width(theme.SizeIcon), style.Height(theme.SizeIcon), style.Dynamic(fg))
	})
	return b
}

func (a *App) pencil(id string, h func() HostInfo, hover func() bool) {
	var b mui.Element
	b = plateButton(func() string { return "Rename " + h().Name }, theme.IconEdit, func() style.Attr {
		a.tracks()
		if hover() || a.renaming == id {
			return style.TextColor(theme.RoleText)
		}
		return style.Of(style.TextColor(theme.RoleText3), style.GroupHover(style.TextColor(theme.RoleText)))
	})
	b.OnClick(func() {
		if a.renaming == id {
			a.cancelRename()
			return
		}
		a.cancelRemove()
		hi, _ := a.hostByID(id)
		a.renaming, a.renameOpen, a.renameErr = id, true, ""
		a.renameText.Set(hi.Name)
		a.bump()
	})
}

// canRemove: a paired host, or one no longer found. An unpaired host that
// still announces itself would come straight back.
func canRemove(h HostInfo) bool { return !h.Connected && (h.Paired || !h.Online) }

// removeButton forgets h: at once for a host that is not paired, after a
// confirmation in the card for one that is, which needs its PIN again.
func (a *App) removeButton(id string, h func() HostInfo, hover func() bool) {
	b := plateButton(func() string { return "Remove " + h().Name }, theme.IconClose, func() style.Attr {
		a.tracks()
		switch {
		case a.removing == id:
			return style.TextColor(theme.RoleFault)
		case hover():
			return style.Of(style.TextColor(theme.RoleText), style.GroupHover(style.TextColor(theme.RoleFault)))
		}
		return style.Of(style.TextColor(theme.RoleText3), style.GroupHover(style.TextColor(theme.RoleFault)))
	})
	b.OnClick(func() {
		hi, _ := a.hostByID(id)
		switch {
		case a.removing == id:
			a.cancelRemove()
		case hi.Paired:
			a.cancelRename()
			a.removing, a.removeErr = id, ""
			a.bump()
		default:
			a.removeHost(hi)
		}
	})
}

// cardBox is a card's body, under the plate.
func cardBox(gap float32) mui.Element {
	return mui.Column().Style(style.Width(style.Fill), style.Height(cardSize-plateHeight), style.NoShrink(true),
		style.Padding(theme.Space3), style.Gap(gap))
}

// removeBody replaces a card's body while the user confirms forgetting a
// paired host.
func (a *App) removeBody(id string, h func() HostInfo) {
	cardBox(theme.Space1).Children(func() {
		heading(func() string { return "Remove " + h().Name + "?" }, theme.TextBody).Style(style.FixedLineHeight(theme.LeadingHeading),
			style.SingleLine(true), style.Width(style.Fill))
		errText := func() string { a.tracks(); return a.removeErr }
		caption(func() string {
			if e := errText(); e != "" {
				return e
			}
			return "Connecting again needs its PIN."
		}).Style(style.FixedLineHeight(14), style.SingleLine(true), style.Width(style.Fill), style.TextColor(theme.RoleText3),
			style.When(func() bool { return errText() != "" }, style.TextColor(theme.RoleFault)))
		mui.Spacer()
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space2)).Children(func() {
			cardButton(ctaDisconnect, "Remove", func() string { return "Confirm remove " + h().Name }, nil).Style(style.Grow(1)).
				OnClick(func() { a.removeHost(mui.Untrack(h)) })
			cardButton(ctaOutline, "Cancel", func() string { return "Keep " + h().Name }, nil).OnClick(a.cancelRemove)
		})
	})
}

func (a *App) removeHost(h HostInfo) {
	if err := a.backend.RemoveHost(h.ID); err != nil {
		a.removing, a.removeErr = h.ID, err.Error()
		a.bump()
		return
	}
	a.cancelRemove()
}

func (a *App) cancelRemove() {
	a.removing, a.removeErr = "", ""
	a.bump()
}

// streamSettingsButton opens Settings on the host's own stream format.
func (a *App) streamSettingsButton(id string, h func() HostInfo, hover func() bool) {
	plateButton(func() string { return "Stream settings for " + h().Name }, theme.IconSetting, func() style.Attr {
		if hover() {
			return style.TextColor(theme.RoleText)
		}
		return style.Of(style.TextColor(theme.RoleText3), style.GroupHover(style.TextColor(theme.RoleText)))
	}).OnClick(func() {
		hi, _ := a.hostByID(id)
		a.openHostSettings(hi)
	})
}

// sliceStyle is one look of the slice stack: three landed slices and the
// slice in flight, flight wide; a flight of 0 draws none.
type sliceStyle struct {
	landed   [3]style.Color
	flight   float32
	flightOf style.Color
	animate  bool
}

func plateSlices(h HostInfo, st cardState) sliceStyle {
	t3 := theme.RoleText3
	s := sliceStyle{landed: [3]style.Color{t3.Alpha(0.16), t3.Alpha(0.26), t3.Alpha(0.40)}}
	switch {
	case st == cardOffline:
		s.landed = [3]style.Color{t3.Alpha(0.10), t3.Alpha(0.10), t3.Alpha(0.10)}
	case st == cardConnected:
		s.landed = [3]style.Color{theme.SpectrumK4000.Alpha(0.30), theme.SpectrumK3000.Alpha(0.45), theme.SpectrumK2000.Alpha(0.60)}
		s.flight, s.flightOf, s.animate = 0.82*cardInner, theme.RoleAccent, true
	case h.PathKind == discovery.PathTailscaleDERP:
		s.flight, s.flightOf = 0.44*cardInner, theme.RoleRelay
	default:
		s.flight, s.flightOf = 0.68*cardInner, theme.RoleDirect
	}
	return s
}

// sliceLoop is how often the slice in flight arrives again; it grows over
// theme.DurBase and then holds.
const sliceLoop = time.Second

// sliceStack draws the frame arriving in slices: four 6 px bars, the last
// one the slice still in flight.
func sliceStack(w float32, look func() sliceStyle) mui.Element {
	const bar, gap = 6, 4
	el := mui.Box().Style(style.Width(w), style.Height(4*bar+3*gap), style.NoShrink(true))
	el.Draw(func(p *mui.Painter, r mui.Rect) {
		s := mui.Untrack(look)
		for i, col := range s.landed {
			p.Fill(mui.Rect{X: r.X, Y: r.Y + float32(i*(bar+gap)), W: r.W, H: bar}, col, 1)
		}
		if s.flight <= 0 {
			return
		}
		fw := s.flight
		if s.animate && !p.Preferences().ReduceMotion {
			grow := float32(time.Duration(theme.DurBase) * time.Millisecond)
			t := float32(p.Now().UnixNano() % int64(sliceLoop))
			if t < grow {
				k := t / grow
				fw *= 1 - (1-k)*(1-k)
				p.RepaintNext()
			} else {
				p.RepaintAfter(time.Duration(float32(sliceLoop) - t))
			}
		}
		p.Fill(mui.Rect{X: r.X, Y: r.Y + 3*(bar+gap), W: fw, H: bar}, s.flightOf, 1)
	})
	return repaintOn(el, func() { look() })
}

// routeShort is the route's name on a card's pill.
func routeShort(k discovery.PathKind) string {
	switch k {
	case discovery.PathLANDirect:
		return "LAN"
	case discovery.PathTailscaleDirect:
		return "TS"
	case discovery.PathTailscaleDERP:
		return "Relay"
	}
	return "Unknown"
}

// pillShape is which parts a route pill has.
type pillShape struct {
	offline, relay, rtt, both, fps bool
}

// routePill is the card's split pill: route, round trip, and +TS when the
// host answers on both LAN and Tailscale. A relay drops the round trip; a
// streaming card shows its frame rate; an offline card keeps only its last
// route, greyed.
func (a *App) routePill(h func() HostInfo, st func() cardState) {
	col := func() style.Color { return signalColor(h().PathKind) }
	fps := func() float64 {
		if st() != cardConnected {
			return 0
		}
		return a.tel().FPS
	}
	shape := func() pillShape {
		hi := h()
		s := pillShape{offline: st() == cardOffline, relay: hi.PathKind == discovery.PathTailscaleDERP}
		s.rtt = !s.offline && !s.relay && hi.RTTMs > 0
		s.both = !s.offline && hi.LANReachable && hi.TailscaleReachable
		s.fps = fps() > 0
		return s
	}
	mui.DynamicOn(shape, func(s pillShape) {
		edge, labelCol := theme.RoleBorder, theme.RoleText
		if s.relay && !s.offline {
			edge = theme.RoleRelay
		}
		switch {
		case s.offline:
			labelCol = theme.RoleText3
		case s.relay:
			labelCol = theme.RoleRelay
		}
		var parts []func()
		if s.rtt {
			parts = append(parts, func() {
				mui.Box().Style(style.PaddingX(9)).Children(func() {
					mono(func() string { return formatMs(h().RTTMs) + " ms" }).Style(style.FontSize(theme.TextCaption), style.TextColor(col))
				})
			})
		}
		if s.both {
			parts = append(parts, func() {
				mui.Box().Style(style.PaddingX(8)).Children(func() {
					mono("+TS").Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText3))
				})
			})
		}
		if s.fps {
			parts = append(parts, func() {
				mui.Box().Style(style.PaddingX(8)).Children(func() {
					mono(func() string { return fmt.Sprintf("%.0f fps", fps()) }).Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleAccent))
				})
			})
		}
		mui.Row().Style(style.Height(22), style.AlignSelf(style.Start), style.Align(style.Center), style.Radius(theme.RadiusPill),
			style.Background(theme.RoleRaised), style.BorderWidth(1), style.BorderColor(edge), style.Overflow(style.Clip)).Children(func() {
			mui.Row().Style(style.Gap(6), style.Align(style.Center), style.PaddingStart(10), style.PaddingEnd(8)).Children(func() {
				routeMeter(func() int {
					if s.offline {
						return 0
					}
					return pathBars(h().PathKind)
				}, col)
				mui.Text(func() string { return routeShort(h().PathKind) }).Style(style.Font(theme.FontUI), style.FontSize(theme.TextCaption),
					style.FontWeight(500), style.TextColor(labelCol), style.SingleLine(true))
			})
			for _, part := range parts {
				mui.Box().Style(style.Width(1), style.Height(style.Fill), style.Background(theme.RoleBorder))
				part()
			}
		})
	})
}

// routeMeter is the pill's 10 x 8 meter: three 2 px bars, filled from the
// top.
func routeMeter(filled func() int, col func() style.Color) {
	const barH, gap, w = 2, 1, 10
	el := mui.Box().Style(style.Width(w), style.Height(3*barH+2*gap), style.NoShrink(true))
	el.Draw(func(p *mui.Painter, r mui.Rect) {
		n, c := mui.Untrack(filled), mui.Untrack(col)
		for i := range 3 {
			bc := theme.RoleBorderStrong
			if i < n {
				bc = c
			}
			p.Fill(mui.Rect{X: r.X, Y: r.Y + float32(i*(barH+gap)), W: w, H: barH}, bc, 0)
		}
	})
	repaintOn(el, func() { filled(); col() })
}

// identityLine is the card's second line: the advertised name under a
// local alias, else the OS, else the last address.
func identityLine(h HostInfo) string {
	switch {
	case h.Alias != "":
		return "advertised: " + h.AdvertisedName
	case h.OS != "":
		return h.OS
	case h.Address != h.Name:
		return h.Address
	}
	return ""
}

// hardwareLine reads as "RTX 4080 · 1080p 60".
func hardwareLine(h HostInfo) string {
	var parts []string
	if h.GPU != "" {
		parts = append(parts, h.GPU)
	}
	switch {
	case h.Height > 0 && h.RefreshHz > 0:
		parts = append(parts, fmt.Sprintf("%dp %d", h.Height, h.RefreshHz))
	case h.Height > 0:
		parts = append(parts, fmt.Sprintf("%dp", h.Height))
	}
	return strings.Join(parts, " · ")
}

func (a *App) cardBody(id string, h func() HostInfo, st func() cardState, hover, pairing func() bool) {
	cardBox(0).Children(func() {
		heading(func() string { return h().Name }, theme.TextHeading).Style(style.FixedLineHeight(theme.LeadingHeading),
			style.LetterSpacing(-0.005*theme.TextHeading), style.TextColor(theme.RoleText), style.SingleLine(true), style.Width(style.Fill),
			style.When(func() bool { return st() == cardOffline }, style.TextColor(theme.RoleText2)))
		ident := func() string { return identityLine(h()) }
		mui.Show(func() bool { return ident() != "" }, func() {
			cardMeta(ident, theme.RoleText3).Style(style.Margin(2, 0, 0))
		})
		hw := func() string { return hardwareLine(h()) }
		mui.Show(func() bool { return hw() != "" }, func() {
			cardMeta(hw, theme.RoleText2)
		})
		mui.Spacer()
		mui.Show(func() bool { return !pairing() && h().Paired }, func() {
			a.calStatusLine(h, st)
			mui.Box().Style(style.Height(theme.Space2), style.NoShrink(true))
		})
		mui.Show(pairing, waitingRow, func() { a.cardActions(id, h, st, hover) })
	})
}

// waitingRow stands in for a card's button while its host's PIN is asked
// for in the panel above.
func waitingRow() {
	mui.Row().Style(style.Width(style.Fill), style.Height(theme.SizeControl), style.Gap(theme.Space2), style.Radius(theme.RadiusSm),
		style.BorderWidth(1), style.BorderColor(theme.RoleBorder), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		mui.Box().Style(style.Width(22), style.Height(10)).Draw(func(p *mui.Painter, r mui.Rect) {
			for i := range 3 {
				col := theme.RoleBorderStrong
				if i < 2 {
					col = theme.RoleText2
				}
				p.Fill(mui.Rect{X: r.X, Y: r.Y + float32(i*4), W: r.W, H: 2}, col, 0)
			}
		})
		label("Waiting for the code").Style(style.FontWeight(500), style.TextColor(theme.RoleText2), style.SingleLine(true))
	})
}

func cardMeta[V mui.StringValue](s V, col style.Color) mui.Element {
	return mui.Text(s).Style(style.Font(theme.FontMono), style.FontSize(theme.TextCaption), style.FixedLineHeight(14),
		style.TextColor(col), style.SingleLine(true), style.Width(style.Fill))
}

// actionsKey is which buttons a card offers.
type actionsKey struct {
	st      cardState
	connect bool
}

func (a *App) cardActions(id string, h func() HostInfo, st func() cardState, hover func() bool) {
	name := func(prefix string) func() string { return func() string { return prefix + h().Name } }
	now := func() HostInfo { hi, _ := a.hostByID(id); return hi }
	mui.DynamicOn(func() actionsKey { return actionsKey{st(), canConnect(h())} }, func(k actionsKey) {
		switch {
		case k.st == cardConnected:
			mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space2)).Children(func() {
				cardButton(ctaAccent, "Resume", name("Resume "), nil).Style(style.Grow(1)).OnClick(func() { a.resume(now()) })
				cardButton(ctaDisconnect, "Disconnect", name("Disconnect from "), nil).OnClick(a.disconnect)
			})
		case k.st == cardUnpaired:
			cardButton(ctaOutline, "Pair & Connect", name("Connect to "), nil).Style(style.Width(style.Fill)).
				OnClick(func() { hi := now(); a.startConnect(hi.ID, hi.Name, false) })
		case k.st == cardOffline && k.connect:
			cardButton(ctaMuted, "Reconnect", name("Connect to "), nil).Style(style.Width(style.Fill)).
				OnClick(func() { hi := now(); a.connect(hi.ID, hi.Name) })
		case k.st == cardOffline:
			mui.Box().Style(style.Width(style.Fill), style.Height(theme.SizeControl), style.Radius(theme.RadiusSm),
				style.BorderWidth(1), style.BorderColor(theme.RoleBorder), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				label("Offline").Style(style.FontWeight(600), style.TextColor(theme.RoleText3), style.SingleLine(true))
			})
		default:
			cardButton(ctaConnect, "Connect", name("Connect to "), hover).Style(style.Width(style.Fill)).
				OnClick(func() { hi := now(); a.connect(hi.ID, hi.Name) })
		}
	})
}

// ctaKind is a card button's look.
type ctaKind int

const (
	// ctaConnect is raised, and takes the ember while its card is hovered.
	ctaConnect ctaKind = iota
	ctaAccent
	// ctaOutline has no fill: Pair & Connect and Cancel.
	ctaOutline
	ctaMuted
	ctaDisconnect
)

// cardButton is a card's button; cardHover, unless nil, says the card is
// hovered, which lights a Connect.
func cardButton[V mui.StringValue](kind ctaKind, text string, name V, cardHover func() bool) mui.Element {
	b := mui.ButtonBase().Label(name).Group().Style(style.Height(theme.SizeControl), style.PaddingX(theme.Space3),
		style.Radius(theme.RadiusSm), style.Cursor(style.CursorPointer), style.Align(style.Center), style.Justify(style.Center),
		style.BorderWidth(1), style.BorderColor(style.Transparent))
	fg := style.Of(style.TextColor(theme.RoleText2))
	switch kind {
	case ctaConnect:
		lit := func() bool { return cardHover != nil && cardHover() }
		b.Style(style.Background(theme.RoleRaised), style.BorderColor(theme.RoleBorderStrong),
			style.Hover(style.Background(theme.RoleAccent), style.BorderColor(theme.RoleAccent)),
			style.When(lit, style.Background(theme.RoleAccent), style.BorderColor(theme.RoleAccent)))
		fg = style.Of(style.TextColor(theme.RoleText), style.GroupHover(style.TextColor(theme.RoleOnAccent)),
			style.When(lit, style.TextColor(theme.RoleOnAccent)))
	case ctaAccent:
		b.Style(style.Background(theme.RoleAccent), style.Hover(style.Background(theme.RoleAccentHover)),
			style.Pressed(style.Background(theme.RoleAccentPressed)))
		fg = style.TextColor(theme.RoleOnAccent)
	case ctaOutline:
		b.Style(style.BorderColor(theme.RoleBorderStrong), style.Hover(style.Background(theme.RoleHover)))
	case ctaMuted:
		b.Style(style.BorderColor(theme.RoleBorder), style.Hover(style.Background(theme.RoleHover)))
	case ctaDisconnect:
		b.Style(style.BorderColor(theme.RoleBorderStrong))
		fg = style.Of(style.TextColor(theme.RoleText2), style.GroupHover(style.TextColor(theme.RoleFault)))
	}
	b.Children(func() {
		mui.Text(text).Style(style.Font(theme.FontUI), style.FontSize(theme.TextBody), style.FontWeight(600), fg, style.SingleLine(true))
	})
	return b
}

// renameBody replaces a card's body while its host is renamed: a local
// alias that never leaves this client.
func (a *App) renameBody(id string, h func() HostInfo) {
	cardBox(theme.Space1).Children(func() {
		caption("Local name").Style(style.FixedLineHeight(14), style.FontWeight(500))
		in := mui.TextInput(a.renameText).OnSubmit(func() { a.saveRename(id, a.renameText.Peek()) })
		in.Label(func() string { return "Local name for " + h().AdvertisedName }).OnShortcut(0, mui.KeyEscape, a.cancelRename).
			Style(style.Width(cardInner), style.Height(theme.SizeControl), style.PaddingX(10), style.Radius(theme.RadiusSm),
				style.Background(theme.RoleRaised), style.BorderWidth(1), style.BorderColor(theme.RoleFocus),
				style.FontSize(theme.TextBody), style.FontWeight(500), style.CaretColor(theme.RoleAccent))
		if a.renameOpen {
			a.renameOpen = false
			in.AutoFocus()
			in.SetTextSelection(0, utf8.RuneCountInString(a.renameText.Peek()))
		}
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space2), style.Align(style.Center), style.Padding(2, 0, 0)).Children(func() {
			errText := func() string { a.tracks(); return a.renameErr }
			mui.Show(func() bool { return errText() != "" }, func() {
				caption(errText).Style(style.TextColor(theme.RoleFault), style.SingleLine(true), style.Grow(1), style.Shrink(1))
			}, func() {
				cardMeta(func() string { return "advertised: " + h().AdvertisedName }, theme.RoleText3).Style(style.Grow(1), style.Shrink(1))
			})
			mui.Show(func() bool { return h().Alias != "" }, func() {
				b := mui.ButtonBase().Label("Reset").Style(style.Cursor(style.CursorPointer), style.NoShrink(true))
				b.Children(func() {
					caption("Reset").Style(style.FontWeight(500), style.TextColor(theme.RoleText2), style.Underline(true))
				})
				b.OnClick(func() { a.saveRename(id, "") })
			})
		})
		mui.Spacer()
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space2)).Children(func() {
			cardButton(ctaAccent, "Save", "Save", nil).Style(style.Grow(1)).OnClick(func() { a.saveRename(id, a.renameText.Peek()) })
			cardButton(ctaOutline, "Cancel", "Cancel", nil).OnClick(a.cancelRename)
		})
	})
}

// saveRename stores alias for the host id; empty goes back to the
// advertised name. An unchanged name closes the editor without storing
// anything.
func (a *App) saveRename(id, alias string) {
	h, _ := a.hostByID(id)
	alias = strings.TrimSpace(alias)
	if alias != "" && alias == h.Name {
		a.cancelRename()
		return
	}
	if err := a.backend.RenameHost(id, alias); err != nil {
		a.renameErr = err.Error()
		a.bump()
		return
	}
	a.cancelRename()
}

func (a *App) cancelRename() {
	a.renaming, a.renameOpen, a.renameErr = "", false, ""
	a.renameText.Set("")
	a.bump()
}

func (a *App) tailnetFooter() {
	ts := func() TailnetStatus { a.tracks(); return a.backend.Tailnet() }
	offline := func() int {
		n := 0
		for _, h := range a.hosts() {
			if !h.Online {
				n++
			}
		}
		return n
	}
	mui.Column().Style(style.Width(style.Fill)).Children(func() {
		divider()
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space2), style.Align(style.Center), style.Padding(theme.Space4, 0, 0)).Children(func() {
			mui.DynamicOn(func() TailnetStatus { return ts() }, func(t TailnetStatus) {
				if t.Running {
					sliceMeter(fixed(3), 3, fixed(theme.RoleDirect))
					secondary("Tailscale connected")
					if t.User != "" {
						secondary("as")
						mono(t.User).Style(style.FontSize(theme.TextCaption + 1))
					}
				} else {
					sliceMeter(fixed(0), 3, fixed(theme.RoleText3))
					secondary("Tailscale is not running. LAN hosts still show here.")
				}
			})
			mui.Spacer()
			mui.Show(func() bool { return offline() > 0 }, func() {
				caption(func() string {
					if n := offline(); n > 1 {
						return fmt.Sprintf("%d remembered hosts offline", n)
					}
					return "1 remembered host offline"
				})
			})
		})
	})
}
