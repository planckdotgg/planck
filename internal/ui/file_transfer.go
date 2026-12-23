package ui

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/internal/ui/theme"
)

func (a *App) SetFileDropActive(on bool) {
	o := &a.ovl
	if o.fileDrop == on {
		return
	}
	o.fileDrop = on
	if on {
		b, ok := a.backend.(fileBackend)
		switch {
		case !ok:
			o.dropTitle, o.dropHint = "File transfers unavailable", "Unsupported or disabled on this host"
		case b.FileRefusal() != "":
			o.dropTitle, o.dropHint = "File transfers unavailable", b.FileRefusal()
		case o.transfer.ID != 0 && !o.transfer.Done:
			o.dropTitle, o.dropHint = "Transfer in progress", "Wait or cancel before sending more files"
		default:
			host := a.backend.Telemetry().HostName
			if host == "" {
				host = "host"
			}
			o.dropTitle, o.dropHint = "Drop to send to "+host, "Saves to Downloads/Planck"
		}
	}
	a.ovlStep()
}

func (a *App) DropFiles(paths []string) {
	a.SetFileDropActive(false)
	c := a.ovlC
	b, ok := a.backend.(fileBackend)
	if c == nil || !ok || b.FileRefusal() != "" || a.ovl.transfer.ID != 0 && !a.ovl.transfer.Done {
		return
	}
	id, err := b.SendFiles(paths, func(st FileStatus) {
		c.Post(func() {
			if a.ovlC == c && a.ovl.transfer.ID == st.ID {
				a.setTransfer(st)
			}
		})
	})
	if err != nil {
		a.setTransfer(FileStatus{Done: true, Error: err.Error()})
		return
	}
	a.setTransfer(FileStatus{ID: id})
}

func (a *App) setTransfer(st FileStatus) {
	a.ovl.transfer = st
	a.ovlStep()
	if st.Done && st.Error == "" && a.ovlC != nil {
		a.ovlC.After(4*time.Second, func() {
			if a.ovl.transfer == st {
				a.setTransfer(FileStatus{})
			}
		})
	}
}

func (st FileStatus) percent() int {
	if st.Total == 0 {
		return 0
	}
	return int(min(st.Received, st.Total) * 100 / st.Total)
}

func (a *App) fileTransferView() {
	mui.Show(func() bool { return a.ovlTracks().fileDrop }, func() {
		mui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0), s.Background(theme.RoleGround.Alpha(.72)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			mui.Column().Style(s.Background(theme.RoleSurface), s.Radius(16), s.Padding(24), s.Gap(8), s.Align(s.Center), s.BorderColor(theme.RoleAccent), s.BorderWidth(1)).Children(func() {
				mui.Text(func() string { return a.ovlTracks().dropTitle }).Style(s.Font(theme.FontUI), s.FontSize(20), s.TextColor(theme.RoleText))
				mui.Text(func() string { return a.ovlTracks().dropHint }).Style(s.Font(theme.FontUI), s.FontSize(theme.TextBody), s.TextColor(theme.RoleText2))
			})
		})
	})
	mui.Show(func() bool { o := a.ovlTracks(); return !o.fileDrop && o.transfer.Visible() }, func() {
		mui.Column().Style(s.Position(s.Absolute), s.Right(16), s.Bottom(16), s.Background(theme.RoleSurface), s.BorderWidth(1), s.BorderColor(theme.RoleBorder), s.Padding(12), s.Radius(12), s.Gap(8)).Children(func() {
			mui.DynamicOn(func() bool { return a.ovlTracks().transfer.Done }, a.transferPill)
		})
	})
}

func (a *App) transferPill(done bool) {
	mui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
		if done {
			st := a.ovl.transfer
			if st.Error == "" {
				mui.Text("Sent to Downloads/Planck").Style(s.Font(theme.FontUI), s.TextColor(theme.RoleDirect))
				return
			}
			mui.Text(st.Error).Style(s.Font(theme.FontUI), s.TextColor(theme.RoleFault))
			mui.Button("Dismiss").OnClick(func() { a.setTransfer(FileStatus{}) })
			return
		}
		mui.Column().Style(s.Gap(6)).Children(func() {
			mui.Text(func() string {
				st := a.ovlTracks().transfer
				if st.Count == 0 {
					return "Preparing files…"
				}
				if st.Count == 1 {
					return "Sending 1 file"
				}
				return fmt.Sprintf("Sending %d files", st.Count)
			}).Style(s.Font(theme.FontUI), s.TextColor(theme.RoleText))
			mui.Text(func() string {
				st := a.ovlTracks().transfer
				return fmt.Sprintf("%d B / %d B  %d%%", st.Received, st.Total, st.percent())
			}).Style(s.Font(theme.FontMono), s.FontSize(theme.TextCaption), s.TextColor(theme.RoleText2))
			mui.Box().Style(s.Width(200), s.Height(4), s.Background(theme.RoleRaised)).Children(func() {
				mui.Box().Style(s.Height(4), s.Background(theme.RoleAccent), s.Dynamic(func() s.Attr { return s.Width(float32(a.ovlTracks().transfer.percent() * 2)) }))
			})
		})
		mui.Button("Cancel").OnClick(func() {
			if b, ok := a.backend.(fileBackend); ok {
				b.CancelFileTransfer(a.ovl.transfer.ID)
			}
		})
	})
}
