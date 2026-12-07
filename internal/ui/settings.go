package ui

import (
	"reflect"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/internal/ui/theme"
	"github.com/planckdotgg/planck/internal/version"
	"github.com/planckdotgg/planck/pkg/defaults"
)

const minBitrateMbps = 5

// settingsCategory is one of Settings' seven pages.
type settingsCategory int

const (
	catGeneral settingsCategory = iota
	catHost
	catVideo
	catAudio
	catInput
	catGamepad
	catNetwork
	numCategories
)

var categoryNames = [numCategories]string{"General", "Host", "Video & Display", "Audio", "Input & Hotkeys", "Gamepad", "Network"}

// settingsState is Settings' own state, kept while other screens show.
type settingsState struct {
	cat settingsCategory
	// query is the search field.
	query *mui.Signal[string]
	// searchIn is the search field, which Cmd+F focuses.
	searchIn *mui.TextInputElement
	// advancedClosed folds the advanced encoder group; portsOpen unfolds
	// the ports, which are tested each time they come into view.
	advancedClosed bool
	portsOpen      bool
	// revoking is the fingerprint whose row asks to confirm its revoke,
	// "*" for every device.
	revoking  string
	revokeErr string
	// wantFixed shows the fixed code's field before a code was kept.
	wantFixed bool
	// keys is the chord capture on Input & Hotkeys.
	keys hotkeyEdit
	// appAdding opens the field and picks that add an app to leave out of
	// the sound; appDraft is the field.
	appAdding bool
	appDraft  *mui.Signal[string]
	// pad is the Gamepad page's pick and its last mapping message.
	pad gamepadEdit
}

func (a *App) initSettingsState() {
	a.set.query = mui.NewSignal("")
	a.set.appDraft = mui.NewSignal("")
}

// settingsFrame is what Settings' rows read and change: the backend's
// settings as they are now, and the edit of the stream overrides. query
// is the search the rows are made for, lower case.
type settingsFrame struct {
	a         *App
	e         *overrideEdit
	query     string
	searching bool
	// pads follows the controllers while a row that shows them is made:
	// asking keeps the backend reading them.
	pads *mui.Memo[[]GamepadInfo]
}

// newSettingsFrame is the frame of a page made for the search query.
func (a *App) newSettingsFrame(query string) *settingsFrame {
	f := &settingsFrame{a: a, query: query, searching: query != ""}
	f.e = a.editOverrides(a.settingsScope)
	f.e.policy = func() *defaults.UserOverrides {
		st := f.stats()
		if st.Live && st.HostID != "" && st.HostID == a.settingsScope().hostID {
			p := st.HostPolicy
			return &p
		}
		return nil
	}
	return f
}

// s is the client's settings now.
func (f *settingsFrame) s() Settings { return f.a.settings() }

// hs is the host's settings now; an unset knob in host.json is auto, and
// the dropdowns show it so.
func (f *settingsFrame) hs() HostSettings {
	f.a.tracks()
	hs := f.a.backend.HostSettings()
	hs.Policy = hs.Policy.Normalize()
	return hs
}

func (f *settingsFrame) gp() GamepadSettings {
	f.a.tracks()
	return f.a.backend.GamepadSettings()
}

func (f *settingsFrame) layout() OverlayLayout {
	f.a.tracks()
	return f.a.backend.OverlayLayout()
}

func (f *settingsFrame) hosting() HostingState { return f.a.hosting() }

func (f *settingsFrame) stats() SessionStats {
	f.a.tracks()
	return f.a.backend.SessionStats()
}

func (f *settingsFrame) audioDevices() AudioDevices {
	f.a.tracks()
	return f.a.backend.AudioDevices()
}

// setS changes the client's settings with fn and saves them. Handlers
// only.
func (f *settingsFrame) setS(fn func(s *Settings)) { f.a.updateSettings(fn) }

// setHS changes the host's settings with fn and saves them. Handlers only.
func (f *settingsFrame) setHS(fn func(hs *HostSettings)) {
	before := f.a.backend.HostSettings()
	before.Policy = before.Policy.Normalize()
	hs := before
	fn(&hs)
	if !reflect.DeepEqual(hs, before) {
		f.a.setSettingsErr(f.a.backend.SetHostSettings(hs))
	}
}

// setGP changes the gamepad settings with fn and saves them. Handlers
// only.
func (f *settingsFrame) setGP(fn func(gp *GamepadSettings)) {
	before := f.a.backend.GamepadSettings()
	gp := before
	fn(&gp)
	if !reflect.DeepEqual(gp, before) {
		f.a.setSettingsErr(f.a.backend.SetGamepadSettings(gp))
	}
}

// setLayout changes the overlay's layout with fn and saves it. Handlers
// only.
func (f *settingsFrame) setLayout(fn func(l *OverlayLayout)) {
	before := f.a.backend.OverlayLayout()
	l := before
	fn(&l)
	if l != before {
		f.a.setSettingsErr(f.a.backend.SaveOverlayLayout(l))
	}
}

// settingEntry is one searchable setting: its words and how it is made.
type settingEntry struct {
	id    string
	cat   settingsCategory
	title string
	help  string
	// aliases are more words that find it.
	aliases string
	build   func(a *App, f *settingsFrame)
}

// matches: the entry's title, help or aliases hold q, which is lower case.
func (s settingEntry) matches(q string) bool {
	return strings.Contains(strings.ToLower(s.title+" "+s.help+" "+s.aliases), q)
}

// entryByID indexes settingEntries.
var entryByID = func() map[string]*settingEntry {
	m := map[string]*settingEntry{}
	for i := range settingEntries {
		m[settingEntries[i].id] = &settingEntries[i]
	}
	return m
}()

// hits are the entries that match q, by category.
func hits(q string) [numCategories][]*settingEntry {
	var out [numCategories][]*settingEntry
	for i := range settingEntries {
		if e := &settingEntries[i]; e.matches(q) {
			out[e.cat] = append(out[e.cat], e)
		}
	}
	return out
}

// categoryPages lay out each category's entries in two columns.
var categoryPages = [numCategories]func(a *App, f *settingsFrame){
	catGeneral: (*App).generalPage,
	catHost:    (*App).hostPage,
	catVideo:   (*App).videoPage,
	catAudio:   (*App).audioPage,
	catInput:   (*App).inputPage,
	catGamepad: (*App).gamepadPage,
	catNetwork: (*App).networkPage,
}

// searchQuery is the search field's text, trimmed and lower case.
func (a *App) searchQuery() string {
	return strings.ToLower(strings.TrimSpace(a.set.query.Get()))
}

// setCategory shows cat and leaves the search. Handlers only.
func (a *App) setCategory(cat settingsCategory) {
	a.set.cat = cat
	a.set.query.Set("")
	a.bump()
}

// pageKey is what a Settings page is made for.
type pageKey struct {
	cat   settingsCategory
	query string
}

func (a *App) settingsScreen() {
	mui.Shortcut(mui.Cmd, mui.KeyF, func() {
		if a.set.searchIn != nil {
			a.set.searchIn.Focus()
		}
	})
	mui.Row().Style(style.Grow(1), style.Height(style.Fill)).Children(func() {
		a.settingsNav()
		mui.ScrollView().Style(style.Grow(1), style.Height(style.Fill)).Children(func() {
			mui.Column().Style(style.Width(style.Fill), style.MaxWidth(968), style.Padding(pagePadTop, theme.Space6, theme.Space5), style.Gap(18)).Children(func() {
				a.settingsError()
				mui.DynamicOn(func() pageKey {
					a.tracks()
					return pageKey{a.set.cat, a.searchQuery()}
				}, func(k pageKey) {
					f := a.newSettingsFrame(k.query)
					if f.searching {
						a.searchResults(f)
						return
					}
					categoryPages[k.cat](a, f)
				})
			})
		})
	})
}

func (a *App) setSettingsErr(err error) {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	a.mu.Lock()
	a.settingsErr = msg
	a.mu.Unlock()
	a.bump()
}

func (a *App) settingsError() {
	msg := func() string {
		if a.tracks(); a.drafts.err != "" {
			return a.drafts.err
		}
		return locked(a, func() string { return a.settingsErr })
	}
	mui.Show(func() bool { return msg() != "" }, func() {
		mui.Row().Style(style.Width(style.Fill), style.Padding(theme.Space3, theme.Space4), style.Radius(theme.RadiusSm),
			style.BorderWidth(1), style.BorderColor(theme.RoleFault)).Children(func() {
			label(func() string { return "Could not save settings: " + msg() }).Style(style.TextColor(theme.RoleFault))
		})
	})
}

// settingsNav is the search field and the seven categories, which turn
// into the search's result counts while it has text.
func (a *App) settingsNav() {
	mui.Column().Style(style.Width(theme.SizeSidebar), style.NoShrink(true), style.Height(style.Fill),
		style.BorderWidth(style.Pad(0, 1, 0, 0).Logical()), style.BorderColor(theme.RoleBorder),
		style.Padding(pageRowTop, theme.Space4, theme.Space5), style.Gap(theme.Space4)).Children(func() {
		a.searchField()
		mui.Column().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
			for cat := range numCategories {
				a.categoryRow(cat)
			}
		})
		mui.Spacer()
		mono("Planck "+version.String()).Style(style.FontSize(theme.TextMini), style.TextColor(theme.RoleText3), style.PaddingX(10))
	})
}

func (a *App) searchField() {
	field := mui.Row().Style(style.Width(style.Fill), style.Height(pageFirstRowH), style.PaddingStart(10), style.PaddingEnd(6),
		style.Gap(theme.Space2), style.Align(style.Center), style.Radius(theme.RadiusSm), style.Background(theme.RoleRaised),
		style.BorderWidth(1), style.BorderColor(theme.RoleControlEdge), style.FocusWithin(style.BorderColor(theme.RoleFocus)))
	field.Children(func() {
		mui.Icon(theme.IconSearch).Style(style.Width(14), style.Height(14), style.TextColor(theme.RoleText3))
		in := mui.TextInputBase(a.set.query).Placeholder("Search settings…").OnSubmit(func() {
			found := hits(strings.ToLower(strings.TrimSpace(a.set.query.Peek())))
			for cat := range numCategories {
				if len(found[cat]) > 0 {
					a.setCategory(cat)
					break
				}
			}
		})
		in.Label("Search settings").OnShortcut(0, mui.KeyEscape, func() { a.set.query.Set("") }).
			Style(style.Grow(1), style.Shrink(1), style.Height(style.Fill), style.PlaceholderColor(theme.RoleText3),
				style.FontSize(theme.TextBody), style.TextColor(theme.RoleText), style.CaretColor(theme.RoleAccent))
		a.set.searchIn = in
		key := "Ctrl F"
		if a.goos == "darwin" {
			key = "⌘F"
		}
		mui.Box().Style(style.Height(20), style.PaddingX(5), style.Align(style.Center), style.Justify(style.Center),
			style.Radius(theme.RadiusXs), style.Background(theme.RoleWell), style.BorderWidth(1), style.BorderColor(theme.RoleBorder)).Children(func() {
			mono(key).Style(style.FontSize(theme.TextMini), style.TextColor(theme.RoleText3))
		})
	})
}

func (a *App) categoryRow(cat settingsCategory) {
	name := categoryNames[cat]
	searching := func() bool { return a.searchQuery() != "" }
	n := func() int { return len(hits(a.searchQuery())[cat]) }
	active := func() bool { a.tracks(); return !searching() && a.set.cat == cat }
	empty := func() bool { return searching() && n() == 0 }
	b := mui.ButtonBase().Label(name).Selected(active).Disabled(empty).Style(style.Width(style.Fill), style.Height(34),
		style.PaddingX(10), style.Radius(theme.RadiusSm), style.Direction(style.Horizontal), style.Align(style.Center),
		style.Cursor(style.CursorPointer), style.Hover(style.Background(theme.RoleHover)),
		style.When(active, style.Background(theme.RoleRaised)))
	b.Children(func() {
		label(name).Style(style.Grow(1), style.FontWeight(500), style.TextColor(theme.RoleText2),
			style.When(empty, style.TextColor(theme.RoleText3)),
			style.When(active, style.FontWeight(600), style.TextColor(theme.RoleText)))
		mui.Show(func() bool { return searching() && n() > 0 }, func() {
			mui.Box().Style(style.Height(18), style.PaddingX(6), style.Align(style.Center), style.Justify(style.Center),
				style.Radius(theme.RadiusXs), style.Background(theme.RoleWell)).Children(func() {
				mono(func() string { return strconv.Itoa(n()) }).Style(style.FontSize(theme.TextMini), style.TextColor(theme.RoleText2))
			})
		})
	})
	b.OnClick(func() { a.setCategory(cat) })
}

// searchResults shows the rows that match, under their categories.
func (a *App) searchResults(f *settingsFrame) {
	found := hits(f.query)
	total := 0
	for _, h := range found {
		total += len(h)
	}
	settingsHeader("Search", strconv.Itoa(total)+" "+plural(total, "setting matches", "settings match")+" “"+strings.TrimSpace(a.set.query.Peek())+"”", nil)
	for cat, list := range found {
		if len(list) == 0 {
			continue
		}
		mui.Column().Style(style.Width(style.Fill), style.Gap(theme.Space2)).Children(func() {
			label(categoryNames[cat]).Style(style.FontWeight(600), style.TextColor(theme.RoleText2))
			setPanel("", nil, func() {
				for i, e := range list {
					if i > 0 {
						divider()
					}
					e.build(a, f)
				}
			})
		})
	}
}

// settingsHeader is a category's title, the scope it speaks for, and an
// optional control on the right.
func settingsHeader[V mui.StringValue](title string, sub V, trailing func()) {
	mui.Row().Style(style.Width(style.Fill), style.Align(style.End), style.Gap(theme.Space4), style.Margin(0, 0, pageRowGap-18)).Children(func() {
		mui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(pageHeaderGap)).Children(func() {
			pageTitle(title, sub)
		})
		if trailing != nil {
			trailing()
		}
	})
}

// columns lays a category out in two columns of panels.
func columns(left, right float32, l, r func()) {
	mui.Row().Style(style.Width(style.Fill), style.Gap(theme.Space4), style.Align(style.Start)).Children(func() {
		mui.Column().Style(style.Grow(left), style.Basis(0), style.MinWidth(0), style.Gap(14)).Children(l)
		mui.Column().Style(style.Grow(right), style.Basis(0), style.MinWidth(0), style.Gap(14)).Children(r)
	})
}

// setPanel is a Settings panel: a section label, an optional tag on its
// right, and its rows.
func setPanel(title string, tag func(), body func()) mui.Element {
	return mui.Column().Style(style.Width(style.Fill), style.Background(theme.RoleSurface), style.BorderWidth(1),
		style.BorderColor(theme.RoleBorder), style.Radius(theme.RadiusMd), style.Padding(theme.Space3, theme.Space4),
		style.Gap(theme.Space2)).Children(func() {
		if title != "" || tag != nil {
			mui.Row().Style(style.Width(style.Fill), style.MinHeight(20), style.Align(style.Center), style.Gap(theme.Space2)).Children(func() {
				if title != "" {
					sectionLabel(title)
				}
				mui.Spacer()
				if tag != nil {
					tag()
				}
			})
		}
		body()
	})
}

// entries makes the rows ids name, a rule between each.
func (a *App) entries(f *settingsFrame, ids ...string) {
	for i, id := range ids {
		if i > 0 {
			divider()
		}
		entryByID[id].build(a, f)
	}
}

// title makes a row's title, the search's match in full text against the
// rest.
func (f *settingsFrame) title(s string, col style.Color) {
	i := -1
	if f.searching {
		i = strings.Index(strings.ToLower(s), f.query)
	}
	if i < 0 {
		label(s).Style(style.FontWeight(500), style.TextColor(col))
		return
	}
	j := i + len(f.query)
	mui.Row().Style(style.Shrink(1)).Children(func() {
		for _, part := range []struct {
			s   string
			col style.Color
		}{{s[:i], theme.RoleText2}, {s[i:j], theme.RoleText}, {s[j:], theme.RoleText2}} {
			if part.s != "" {
				label(part.s).Style(style.FontWeight(500), style.TextColor(part.col), style.SingleLine(true))
			}
		}
	})
}

// helpText is a row's help under its title; an empty one shows nothing.
func helpText[V mui.StringValue](help V) {
	if s, ok := any(help).(string); ok {
		if s != "" {
			caption(s).Style(style.FixedLineHeight(theme.LeadingCaption))
		}
		return
	}
	caption(help).Style(style.FixedLineHeight(theme.LeadingCaption))
}

// row is a setting: title and help on the left, its control on the right.
func row[V mui.StringValue](f *settingsFrame, title string, help V, control func()) {
	mui.Row().Style(style.Width(style.Fill), style.MinHeight(36), style.Align(style.Center), style.Gap(theme.Space4)).Children(func() {
		mui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(2)).Children(func() {
			f.title(title, theme.RoleText)
			helpText(help)
		})
		control()
	})
}

// row is a setting with fixed help.
func (f *settingsFrame) row(title, help string, control func()) { row(f, title, help, control) }

// laneRow is a setting whose title keeps a fixed lane and whose control
// takes the rest.
func (f *settingsFrame) laneRow(title string, lane float32, control func()) {
	mui.Row().Style(style.Width(style.Fill), style.MinHeight(36), style.Align(style.Center), style.Gap(theme.Space3)).Children(func() {
		mui.Box().Style(style.Width(lane), style.NoShrink(true)).Children(func() { f.title(title, theme.RoleText) })
		mui.Row().Style(style.Grow(1), style.Shrink(1), style.Align(style.Center)).Children(control)
	})
}

// switchRow is a whole row that flips what get reads, through set: its
// title names the switch for assistive technology.
func (f *settingsFrame) switchRow(title, help string, get func() bool, set func(bool)) mui.Element {
	return switchRow(f, title, help, get, set)
}

func switchRow[V mui.StringValue](f *settingsFrame, title string, help V, get func() bool, set func(bool)) mui.Element {
	on := bound(get, set)
	r := mui.SwitchBase(on).Label(title).Style(style.Width(style.Fill), style.MinHeight(36), style.Direction(style.Horizontal),
		style.Align(style.Center), style.Gap(theme.Space4), style.Cursor(style.CursorPointer))
	r.Children(func() {
		mui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(2)).Children(func() {
			f.title(title, theme.RoleText)
			helpText(help)
		})
		settingsSwitch(on.Get, false)
	})
	return r
}

// unavailableRow is a switch this build cannot turn on yet, with why.
func (f *settingsFrame) unavailableRow(title, reason string) {
	mui.Row().Label(title).Disabled(true).Style(style.Width(style.Fill), style.MinHeight(36), style.Align(style.Center),
		style.Gap(theme.Space4)).Children(func() {
		mui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(2)).Children(func() {
			f.title(title, theme.RoleText3)
			caption(reason).Style(style.FixedLineHeight(theme.LeadingCaption))
		})
		settingsSwitch(fixed(false), true)
	})
}

// settingsSwitch draws the 34 x 20 switch: ember with an ink knob when on,
// a strong hairline when off, and the plain border when disabled.
func settingsSwitch(on func() bool, disabled bool) {
	el := mui.Box().Style(style.Width(34), style.Height(20), style.NoShrink(true))
	el.Draw(func(p *mui.Painter, r mui.Rect) {
		switch {
		case mui.Untrack(on):
			const knob = 14
			p.Fill(r, theme.RoleAccent, r.H/2)
			p.Fill(mui.Rect{X: r.X + r.W - knob - 3, Y: r.Y + 3, W: knob, H: knob}, theme.RoleOnAccent, knob/2)
		default:
			const knob = 12
			col := theme.RoleBorderStrong
			if disabled {
				col = theme.RoleBorder
			}
			p.Border(r, col, 1, r.H/2)
			p.Fill(mui.Rect{X: r.X + 4, Y: r.Y + 4, W: knob, H: knob}, col, knob/2)
		}
	})
	repaintOn(el, func() { on() })
}

// chip is a choice chip, checked while checked says so.
func chip(name, text string, checked func() bool, height float32) mui.Element {
	b := mui.ButtonBase().Label(name).Checked(checked).Style(style.Height(height), style.PaddingX(10), style.Gap(6),
		style.Direction(style.Horizontal), style.Align(style.Center), style.Radius(theme.RadiusXs), style.Cursor(style.CursorPointer),
		style.BorderWidth(1), style.BorderColor(theme.RoleBorder), style.Hover(style.Background(theme.RoleRaised)),
		style.When(checked, style.Background(theme.RoleHover), style.BorderColor(theme.RoleBorderStrong)))
	b.Children(func() {
		mui.Show(checked, func() { checkMark(11, theme.RoleText) })
		mono(text).Style(style.FontSize(theme.TextCaption), style.TextColor(theme.RoleText3),
			style.When(checked, style.TextColor(theme.RoleText)))
	})
	return b
}

// dropdown picks one of values, by labels: it shows get's and hands set
// the one picked.
func dropdown[T comparable](name string, get func() T, set func(T), values []T, labels []string, width float32) mui.Element {
	v := bound(get, set)
	sel := mui.SelectBase(v)
	cur := func() string {
		if i := indexOf(values, v.Get()); i >= 0 {
			return labels[i]
		}
		return ""
	}
	t := sel.Trigger.Label(name).Style(style.Height(theme.SizeControl), style.PaddingX(10), style.Gap(theme.Space2),
		style.Direction(style.Horizontal), style.Align(style.Center), style.Radius(theme.RadiusSm), style.Background(theme.RoleRaised),
		style.BorderWidth(1), style.BorderColor(theme.RoleBorderStrong), style.Cursor(style.CursorPointer))
	if width > 0 {
		t.Style(style.Width(width))
	} else {
		t.Style(style.Grow(1))
	}
	t.Children(func() {
		mono(cur).Style(style.FontSize(12), style.Grow(1), style.Shrink(1))
		mui.Icon(theme.IconChevron).Style(style.Width(12), style.Height(12), style.TextColor(theme.RoleText3))
	})
	sel.Popup(func(panel mui.Element) {
		// A list taller than the room beside the trigger scrolls.
		panel.Style(style.Padding(4), style.Radius(theme.RadiusSm), style.Background(theme.RoleRaised), style.BorderWidth(1),
			style.BorderColor(theme.RoleBorderStrong), style.Shadow(style.BoxShadow{Y: 16, Blur: 40, Color: theme.FloatShadow}),
			style.Overflow(style.Scroll))
		for i, val := range values {
			sel.Item(val).Label(labels[i]).Style(style.Height(28), style.NoShrink(true), style.PaddingX(10), style.Direction(style.Horizontal),
				style.Align(style.Center), style.Radius(theme.RadiusXs), style.Hover(style.Background(theme.RoleHover)),
				style.Focused(style.Background(theme.RoleHover))).
				Children(func() { mono(labels[i]).Style(style.FontSize(12)) })
		}
	})
	return t
}

// lockedControl stands in for a control the host's policy sets: the value,
// greyed, and a badge that says why.
func lockedControl(name, value, host string) {
	mui.Row().Label(name+": "+value+", set by host").Style(style.Grow(1), style.Height(theme.SizeControl), style.PaddingStart(10),
		style.PaddingEnd(4), style.Gap(theme.Space2), style.Align(style.Center), style.Radius(theme.RadiusSm),
		style.BorderWidth(1), style.BorderColor(theme.RoleBorder)).Children(func() {
		mono(value).Style(style.FontSize(12), style.TextColor(theme.RoleText3), style.Grow(1))
		badge := mui.Row().Style(style.Height(22), style.PaddingX(theme.Space2), style.Gap(5), style.Align(style.Center),
			style.Radius(theme.RadiusXs), style.Background(theme.RoleRaised), style.BorderWidth(1), style.BorderColor(theme.RoleBorderStrong))
		badge.Children(func() {
			mui.Icon(theme.IconLock).Style(style.Width(11), style.Height(11), style.TextColor(theme.RoleText2))
			label("Set by host").Style(style.FontSize(theme.TextCaption), style.FontWeight(500), style.TextColor(theme.RoleText2))
		})
		tip := host + " sets " + strings.ToLower(name) + " to " + value + " for every client."
		tooltip(badge, tip, func() {
			label(tip).Style(style.FontSize(12))
		})
	})
}

// infoWell is a well with the info glyph, for why a choice will not take.
func infoWell[V mui.StringValue](text V) {
	mui.Row().Style(style.Width(style.Fill), style.Padding(10, theme.Space3), style.Gap(10), style.Align(style.Start),
		style.Radius(theme.RadiusSm), style.Background(theme.RoleWell)).Children(func() {
		mui.Icon(theme.IconInfo).Style(style.Width(14), style.Height(14), style.TextColor(theme.RoleText2), style.Margin(1, 0, 0))
		caption(text).Style(style.TextColor(theme.RoleText2), style.Grow(1), style.Shrink(1))
	})
}

// warningLine is a fault in a row, such as a port another app holds.
func warningLine[V mui.StringValue](text V) {
	mui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Start)).Children(func() {
		mui.Icon(theme.IconWarning).Style(style.Width(12), style.Height(12), style.TextColor(theme.RoleFault), style.Margin(2, 0, 0))
		caption(text).Style(style.TextColor(theme.RoleFault), style.Grow(1), style.Shrink(1))
	})
}

// textLink is an underlined caption that acts.
func textLink(text string, col style.Color, onClick func()) mui.Element {
	b := mui.ButtonBase().Label(text).Style(style.Cursor(style.CursorPointer))
	b.Children(func() { caption(text).Style(style.TextColor(col), style.Underline(true)) })
	return b.OnClick(onClick)
}
