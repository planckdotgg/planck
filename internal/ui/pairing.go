package ui

import (
	"context"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/internal/ui/theme"
)

const pinLength = 6

// cleanPIN keeps the first six digits of what was typed or pasted.
func cleanPIN(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' && b.Len() < pinLength {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// fingerprintLines splits a hex SHA-256 into upper-case groups of four,
// eight groups a line, for reading against the host's screen.
func fingerprintLines(fp string) []string {
	fp = strings.ToUpper(strings.ReplaceAll(fp, ":", ""))
	var groups []string
	for len(fp) > 0 {
		n := min(4, len(fp))
		groups = append(groups, fp[:n])
		fp = fp[n:]
	}
	var lines []string
	for len(groups) > 0 {
		n := min(8, len(groups))
		lines = append(lines, strings.Join(groups[:n], " "))
		groups = groups[n:]
	}
	return lines
}

// shortFingerprint is a fingerprint's first and last four, as "7B4D…C219".
func shortFingerprint(fp string) string {
	fp = strings.ToUpper(strings.ReplaceAll(fp, ":", ""))
	if len(fp) <= 8 {
		return fp
	}
	return fp[:4] + "…" + fp[len(fp)-4:]
}

// pairView is where Hosts shows the pairing request: the panel under
// Quick connect for a PIN, or the host's card for a tailnet peer.
type pairView struct {
	p    PairState
	busy bool
	// hostID is the card of the host being paired, if one shows.
	hostID string
}

// open: a request still waiting on the user or the host. A paired one has
// started its stream, and the panel collapses.
func (v pairView) open() bool {
	switch v.p.Status {
	case PairPending, PairVerifying, PairFailed:
		return true
	}
	return false
}

// panel: the request shows under Quick connect, for a PIN, or for a
// tailnet peer whose card is not on the page.
func (v pairView) panel() bool { return v.open() && (!v.p.TailscaleSameUser || v.hostID == "") }

// onCard: a tailnet peer's request swaps its card's body.
func (v pairView) onCard(id string) bool {
	return v.open() && v.p.TailscaleSameUser && v.hostID == id
}

// waiting: the card of a host whose PIN the panel asks for.
func (v pairView) waiting(id string) bool {
	return v.open() && !v.p.TailscaleSameUser && v.hostID == id
}

// pairingView is where the request shows now. Bindings read it.
func (a *App) pairingView() pairView {
	v := pairView{p: a.pairState(), busy: locked(a, func() bool { return a.pairBusy })}
	if !v.open() {
		return v
	}
	hosts := a.hosts()
	if i := slices.IndexFunc(hosts, func(h HostInfo) bool { return pairsWith(h, v.p) }); i >= 0 {
		v.hostID = hosts[i].ID
	}
	return v
}

// followPairing keeps the PIN field to six digits, and clears it once as
// a request fails.
func (a *App) followPairing() {
	mui.Watch(a.pin.Get, func(v, _ string) {
		if c := cleanPIN(v); c != v {
			a.pin.Set(c)
		}
	})
	mui.Watch(func() bool { return a.pairState().Status == PairFailed }, func(failed, was bool) {
		if failed && !was {
			a.pin.Set("")
		}
	})
}

// pairsWith: h is the host the request is for, by address or name.
func pairsWith(h HostInfo, p PairState) bool {
	if p.Address != "" {
		for _, addr := range []string{h.Address, h.LANAddress, h.TailscaleAddress} {
			if addr == p.Address {
				return true
			}
		}
	}
	return p.HostName != "" && (h.Name == p.HostName || h.AdvertisedName == p.HostName)
}

func (a *App) cancelPairing() {
	a.pin.Set("")
	a.fpMatch.Set(false)
	a.backend.CancelPairing()
	a.bump()
}

// sectionLabel is a panel's head: mono 10 in caps, tracked out.
func sectionLabel(s string) mui.Element {
	return mui.Text(strings.ToUpper(s)).Style(style.Font(theme.FontMono), style.FontSize(theme.TextMini),
		style.LetterSpacing(0.08*theme.TextMini), style.TextColor(theme.RoleText3), style.SingleLine(true))
}

// pairingPanel opens under Quick connect while a host waits for its PIN.
// It is made anew for each request: v is the request as it opened, and
// what changes while it is open is read from the backend.
func (a *App) pairingPanel(tailnet bool) {
	p := a.pairState
	mui.Row().Label(func() string { return "Pairing with " + p().HostName }).Style(style.Width(style.Fill),
		style.Background(theme.RoleSurface), style.BorderWidth(1), style.BorderColor(theme.RoleBorderStrong),
		style.Radius(theme.RadiusMd), style.Overflow(style.Clip), style.Align(style.Stretch)).Children(func() {
		mui.Box().Style(style.Position(style.Absolute), style.Left(theme.Space5), style.Top(0), style.Width(28),
			style.Height(2), style.Background(theme.RoleAccent))
		if tailnet {
			a.tailnetPairColumn()
			return
		}
		a.pinColumn()
		mui.DynamicOn(func() string { return p().Fingerprint }, func(fp string) {
			if lines := fingerprintLines(fp); len(lines) > 0 {
				mui.Box().Style(style.Width(1), style.Background(theme.RoleBorder))
				a.fingerprintColumn(lines)
			}
		})
	})
}

// pairNote is the line under a request: checking, or why it failed.
func (a *App) pairNote() {
	note := func() (string, bool) {
		v := a.pairingView()
		switch {
		case v.busy || v.p.Status == PairVerifying:
			return "Checking with " + v.p.HostName + "…", false
		case v.p.Status == PairFailed && v.p.Error != "":
			return v.p.Error, true
		}
		return "", false
	}
	mui.Show(func() bool { s, _ := note(); return s != "" }, func() {
		caption(func() string { s, _ := note(); return s }).Style(style.Dynamic(func() style.Attr {
			if _, fault := note(); fault {
				return style.TextColor(theme.RoleFault)
			}
			return style.TextColor(theme.RoleText2)
		}))
	})
}

// pinReady: six digits, the fingerprints ticked as matching where there
// is one, and no request on the way.
func (a *App) pinReady() bool {
	v := a.pairingView()
	return len(a.pin.Get()) == pinLength && (v.p.Fingerprint == "" || a.fpMatch.Get()) && !v.busy
}

func (a *App) pinColumn() {
	host := func() string { return a.pairState().HostName }
	mui.Column().Style(style.Grow(1), style.Basis(0), style.Padding(20, theme.Space5), style.Gap(theme.Space4)).Children(func() {
		a.pairStatusRow()
		mui.Column().Style(style.Gap(2)).Children(func() {
			label(func() string { return "Enter the six digits on " + host() + "’s screen" }).Style(style.FontSize(theme.TextTitle),
				style.FixedLineHeight(theme.LeadingTitle), style.FontWeight(600))
			caption(func() string { return host() + " shows the code in Settings → Host while it hosts." }).Style(style.FontSize(12))
		})
		mui.Row().Style(style.Width(style.Fill), style.Align(style.End), style.Gap(theme.Space4)).Children(func() {
			a.pinCells()
		})
		a.pairNote()
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space2), style.Align(style.Center)).Children(func() {
			button(buttonPrimary, "Pair & connect", false).Disabled(func() bool { return !a.pinReady() }).
				Style(style.Width(168), style.Height(theme.SizeControlLg)).
				OnClick(func() {
					if a.pinReady() {
						a.submitPIN()
					}
				})
			button(buttonSecondary, "Cancel", false).Style(style.Width(92), style.Height(theme.SizeControlLg)).OnClick(a.cancelPairing)
			mui.Spacer()
			paste := "Ctrl+V"
			if a.goos == "darwin" {
				paste = "⌘V"
			}
			caption("Esc cancels. Paste a code with " + paste + " to fill all six cells.").Style(style.MaxWidth(188))
		})
	})
}

func (a *App) submitPIN() {
	pin := a.pin.Peek()
	a.pairing(func(ctx context.Context) error { return a.backend.SubmitPIN(ctx, pin) })
}

// pairStatusRow names the host and the route to it.
func (a *App) pairStatusRow() {
	p := a.pairState
	mui.Row().Style(style.Width(style.Fill), style.Height(20), style.Gap(theme.Space3), style.Align(style.Center)).Children(func() {
		mui.Box().Style(style.PaddingX(6), style.Height(18), style.Align(style.Center), style.Justify(style.Center),
			style.Radius(theme.RadiusXs), style.BorderWidth(1), style.BorderColor(theme.RoleBorderStrong)).Children(func() {
			mono("PAIRING").Style(style.FontSize(theme.TextMini), style.LetterSpacing(0.08*theme.TextMini), style.TextColor(theme.RoleText2))
		})
		mono(func() string {
			who := p().HostName
			if a := p().Address; a != "" && a != who {
				who += " · " + a
			}
			return who
		}).Style(style.FontSize(12), style.TextColor(theme.RoleText2), style.Shrink(1))
		mui.Spacer()
		// Discovery measured the route only when it timed the round trip.
		mui.Show(func() bool { return p().RTTMs > 0 }, func() {
			col := func() style.Color { return signalColor(p().PathKind) }
			sliceMeter(func() int { return pathBars(p().PathKind) }, 3, col)
			mono(func() string { return pathLabel(p().PathKind) + " · " + formatMs(p().RTTMs) + " ms" }).
				Style(style.FontSize(12), style.TextColor(col))
		})
	})
}

// pinCells draws six cells over one field that takes the digits, typed or
// pasted.
func (a *App) pinCells() {
	const cellW, cellH, gap = 56, 60, 10
	mui.Box().Style(style.Width(6*cellW+5*gap), style.Height(cellH), style.NoShrink(true)).Children(func() {
		in := mui.TextInputBase(a.pin).OnSubmit(func() {
			if a.pinReady() {
				a.submitPIN()
			}
		})
		in.Label("PIN").OnShortcut(0, mui.KeyEscape, a.cancelPairing).Style(style.Position(style.Absolute),
			style.Left(0), style.Top(0), style.Width(6*cellW+5*gap), style.Height(cellH),
			style.TextColor(style.Transparent), style.CaretColor(style.Transparent))
		mui.Row().IgnoreInput(true).Style(style.Gap(gap)).Children(func() {
			for i := range pinLength {
				digit := func() string {
					if p := a.pin.Get(); i < len(p) {
						return p[i : i+1]
					}
					return ""
				}
				caret := func() bool { return in.Focused() && i == len(a.pin.Get()) }
				mui.Box().Style(style.Width(cellW), style.Height(cellH), style.Radius(theme.RadiusSm),
					style.Background(theme.RoleWell), style.Align(style.Center), style.Justify(style.Center),
					style.BorderWidth(1), style.BorderColor(theme.RoleBorder),
					style.When(caret, style.BorderColor(theme.RoleBorderStrong))).Children(func() {
					mui.Text(digit).Style(style.Font(theme.FontMono), style.FontSize(28), style.FixedLineHeight(32),
						style.FontWeight(500), style.TextColor(theme.RoleText))
					mui.Show(caret, func() {
						mui.Box().Style(style.Width(2), style.Height(30), style.Background(theme.RoleAccent))
					})
				})
			}
		})
	})
}

func (a *App) fingerprintColumn(lines []string) {
	mui.Column().Style(style.Width(404), style.NoShrink(true), style.Padding(20, theme.Space5), style.Gap(theme.Space3)).Children(func() {
		sectionLabel("Host fingerprint · SHA-256")
		mui.Column().Label("Host fingerprint").Style(style.Width(style.Fill), style.Padding(10, theme.Space3),
			style.Background(theme.RoleWell), style.BorderWidth(1), style.BorderColor(theme.RoleBorder),
			style.Radius(theme.RadiusSm), style.Gap(0)).Children(func() {
			for _, l := range lines {
				mono(l).Style(style.FontSize(theme.TextCaption+1), style.FixedLineHeight(theme.LeadingBody), style.LetterSpacing(0.04*12))
			}
		})
		caption(func() string {
			return a.pairState().HostName + " shows the same characters. If they differ, cancel — something is sitting between you."
		}).Style(style.FontSize(12), style.FixedLineHeight(18))
		a.matchCheck()
		divider()
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space2), style.Align(style.Start)).Children(func() {
			sliceMeter(fixed(3), 3, fixed(theme.RoleDirect)).Style(style.Margin(3, 0, 0))
			caption("Devices on your own tailnet skip the code: Planck checks the Tailscale identity instead.").
				Style(style.Grow(1), style.Shrink(1))
		})
	})
}

// matchCheck is the tick that the fingerprints match, which a PIN pairing
// needs before it can go.
func (a *App) matchCheck() {
	cb := mui.CheckboxBase(a.fpMatch).Label("They match on both screens").Style(style.Direction(style.Horizontal),
		style.Gap(10), style.Align(style.Center), style.Cursor(style.CursorPointer))
	cb.Children(func() {
		box := mui.Box().Style(style.Width(18), style.Height(18), style.NoShrink(true))
		box.Draw(func(p *mui.Painter, r mui.Rect) {
			p.Border(r, theme.RoleDirect, 1.5, theme.RadiusXs)
			if a.fpMatch.Peek() {
				p.StrokePolyline([][2]float32{{r.X + 4.5, r.Y + 9.5}, {r.X + 7.5, r.Y + 12.5}, {r.X + 13.5, r.Y + 5.5}}, 1.5, theme.RoleDirect)
			}
		})
		repaintOn(box, func() { a.fpMatch.Get() })
		label("They match on both screens").Style(style.FontWeight(500))
	})
}

// tailnetPairColumn is the panel's body for a tailnet peer with no card.
func (a *App) tailnetPairColumn() {
	mui.Column().Style(style.Grow(1), style.Padding(20, theme.Space5), style.Gap(theme.Space3)).Children(func() {
		a.pairStatusRow()
		trustLine()
		a.trustMeta()
		a.pairNote()
		mui.Row().Style(style.Gap(theme.Space2)).Children(func() {
			a.trustActions(style.Width(168))
		})
	})
}

// trustBody swaps a tailnet peer's card body: its name, the identity that
// lets it pair with no code, and the choice.
func (a *App) trustBody(name func() string) {
	mui.Column().Style(style.Width(style.Fill), style.Height(cardSize-plateHeight), style.NoShrink(true),
		style.Padding(theme.Space3), style.Gap(2)).Children(func() {
		heading(name, theme.TextHeading).Style(style.FixedLineHeight(theme.LeadingHeading), style.SingleLine(true), style.Width(style.Fill))
		trustLine()
		a.trustMeta()
		mui.Spacer()
		a.pairNote()
		mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space2)).Children(func() {
			a.trustActions(style.Grow(1))
		})
	})
}

func trustLine() {
	mui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
		mui.Icon(theme.IconShieldCheck).Style(style.Width(18), style.Height(18), style.TextColor(theme.RoleDirect))
		mono("your tailnet · no code").Style(style.FontSize(theme.TextCaption), style.FontWeight(500), style.TextColor(theme.RoleDirect))
	})
}

func (a *App) trustMeta() {
	meta := func() string {
		a.tracks()
		var parts []string
		if u := a.backend.Tailnet().User; u != "" {
			parts = append(parts, u)
		}
		if fp := a.pairState().Fingerprint; fp != "" {
			parts = append(parts, "fp "+shortFingerprint(fp))
		}
		return strings.Join(parts, " · ")
	}
	mui.Show(func() bool { return meta() != "" }, func() {
		cardMeta(meta, theme.RoleText3)
	})
}

// trustActions are Trust & connect, the page's one ember while no PIN
// panel is open, and Not now; size sizes Trust & connect.
func (a *App) trustActions(size style.Attr) {
	name := func() string { return "Trust " + a.pairState().HostName }
	cardButton(ctaAccent, "Trust & connect", name, nil).Style(size).OnClick(func() {
		if !a.pairingView().busy {
			a.pairing(a.backend.TrustTailscalePeer)
		}
	})
	cardButton(ctaOutline, "Not now", "Not now", nil).Style(style.Width(72)).OnClick(a.cancelPairing)
}
