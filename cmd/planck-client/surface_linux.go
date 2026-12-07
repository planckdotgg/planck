//go:build linux && !android && (amd64 || arm64)

package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/gpusurface"
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"

	"github.com/planckdotgg/planck/internal/ui"
	"github.com/planckdotgg/planck/pkg/defaults"
	"github.com/planckdotgg/planck/pkg/encode/all"
	"github.com/planckdotgg/planck/pkg/gpu"
	"github.com/planckdotgg/planck/pkg/player"
)

// surfaceHost is a gpusurface on the window: a subsurface under the
// toplevel on Wayland, or the window's own content in picture mode, where
// the stream view draws the frames (picture).
type surfaceHost struct {
	surf *gpusurface.Surface
}

// newSurfaceHost runs on the main thread. It presents SDR only.
func newSurfaceHost(w *mygo.Window, _ bool) (*surfaceHost, error) {
	h := &surfaceHost{}
	surf, err := gpusurface.New(gpusurface.Options{
		Window: w.NativeHandle(),
		// Picture mode: a new frame goes into the bitmap on the main
		// thread, which repaints the images showing it.
		Redraw: func() {
			w.Update(func() {
				if h.surf != nil {
					h.surf.Refresh()
				}
			})
		},
	})
	if err != nil {
		return nil, err
	}
	h.surf = surf
	return h, nil
}

// fit has the surface read the content's new place. Main thread.
func (h *surfaceHost) fit() { h.surf.Layout() }

func (h *surfaceHost) resizeSurface(p *player.Player, _ *videoView) error { return p.Resize(0, 0) }

func (h *surfaceHost) close() { h.surf.Close() }

// picture draws the newest frame under the overlay, fitted, in picture
// mode; on Wayland the subsurface shows them and it draws nothing.
func (h *surfaceHost) picture() {
	b := h.surf.Bitmap()
	if b == nil {
		return
	}
	h.surf.Refresh()
	mui.Image(b).Fit(mui.Contain).IgnoreInput(true).
		Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Background(s.RGBA(0, 0, 0, 1)))
}

// localEncoders lists the GPUs with an encoder backend, by name.
func localEncoders() []ui.EncoderInfo {
	var out []ui.EncoderInfo
	seen := map[string]bool{}
	for _, d := range all.Devices() {
		api := defaults.APIVAAPI
		if d.Adapter.Vendor == gpu.VendorNVIDIA {
			api = defaults.APINVENC
		}
		if seen[d.Adapter.Name+api] {
			continue
		}
		seen[d.Adapter.Name+api] = true
		out = append(out, ui.EncoderInfo{GPU: d.Adapter.Name, API: api})
	}
	return out
}
