//go:build windows

// Package dxgi captures a Windows display with DXGI Desktop Duplication. The
// frame stays on the GPU that owns the output; nothing is copied to memory.
package dxgi

import (
	"errors"
	"fmt"
	"runtime"
	"time"
	"unsafe"

	"github.com/planckdotgg/planck/internal/clock"
	"github.com/planckdotgg/planck/internal/win"
	"github.com/planckdotgg/planck/pkg/capture"
	"github.com/planckdotgg/planck/pkg/gpu"
)

type Source struct {
	dup     win.Duplication
	device  win.Device
	output  win.Output
	owned   *Device
	adapter gpu.Adapter
	// name is the output's GDI device name, by which Recover finds it again.
	name    string
	format  capture.Format
	width   int
	height  int
	refresh float64
	// hdr is whether the desktop was in HDR10 when duplication last
	// started; white is then the nits Windows composes SDR white at.
	hdr   bool
	white float64
	conv  *converter

	// Out parameters of the per-frame COM calls live on the heap so the
	// calls do not allocate.
	info *win.OutduplFrameInfo
	res  **win.Object
	tex  **win.Object
	held bool
}

// Options configure OpenDisplay.
type Options struct{}

// duplicateFormats are the surfaces asked of DuplicateOutput1, in order of
// preference: an HDR desktop comes as scRGB FP16, an SDR one as BGRA8.
var duplicateFormats = []uint32{win.DXGI_FORMAT_R16G16B16A16_FLOAT, win.DXGI_FORMAT_R10G10B10A2_UNORM, win.DXGI_FORMAT_B8G8R8A8_UNORM}

// OpenDisplay duplicates the display with this ID (`\\.\DISPLAY1`; empty
// for the primary display) on a new D3D11 device of the adapter that drives
// it. The source owns the device; encoders take it from Device.
func OpenDisplay(id string, _ Options) (*Source, error) {
	out, adapter, err := findOutput(id)
	if err != nil {
		return nil, err
	}
	defer out.Release()
	dev, err := OpenDevice(adapter.LUID)
	if err != nil {
		return nil, err
	}
	s, err := Open(dev.D3D, dev.Info, out)
	if err != nil {
		dev.Close()
		return nil, err
	}
	s.owned = dev
	return s, nil
}

// Open duplicates output on device, which must be a D3D11 device of the
// adapter that owns the output. Frames say whether the desktop is in HDR,
// which is read again each time duplication starts.
func Open(device win.Device, adapter gpu.Adapter, output win.Output) (*Source, error) {
	s := &Source{
		device: device, output: output, adapter: adapter,
		info: new(win.OutduplFrameInfo), res: new(*win.Object), tex: new(*win.Object),
	}
	if d, err := output.Desc(); err == nil {
		s.name = d.Name()
	}
	if err := s.duplicate(); err != nil {
		return nil, err
	}
	addRef(output.Object)
	return s, nil
}

// duplicate starts duplication and reads the desktop's mode and HDR state.
func (s *Source) duplicate() error {
	dup, err := duplicateOutput(s.output, s.device)
	if err != nil {
		return fmt.Errorf("dxgi: duplicate output on %s: %w", s.adapter.Name, err)
	}
	d := dup.Desc()
	s.dup = dup
	s.width, s.height = int(d.ModeDesc.Width), int(d.ModeDesc.Height)
	s.refresh = 0
	if d.ModeDesc.RefreshDen != 0 {
		s.refresh = float64(d.ModeDesc.RefreshNum) / float64(d.ModeDesc.RefreshDen)
	}
	switch d.ModeDesc.Format {
	case win.DXGI_FORMAT_R10G10B10A2_UNORM:
		s.format = capture.FormatRGB10A2
	case win.DXGI_FORMAT_R16G16B16A16_FLOAT:
		s.format = capture.FormatRGBA16F
	default:
		s.format = capture.FormatBGRA8
	}
	s.hdr = false
	if d1, err := s.output.Desc1(); err == nil {
		s.hdr = d1.ColorSpace == colorSpaceHDR10
	}
	s.white = 80
	if s.hdr && s.name != "" {
		if w, err := win.SDRWhiteNits(s.name); err == nil {
			s.white = w
		}
	}
	return nil
}

// duplicateOutput duplicates output from a thread moved onto the input
// desktop and made Per-Monitor-V2 DPI aware, which DuplicateOutput1 needs.
// UAC's secure desktop and the lock screen are Winlogon, which only a
// LocalSystem process can open; any other gets E_ACCESSDENIED until the
// user returns to Default.
func duplicateOutput(output win.Output, device win.Device) (win.Duplication, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	_ = win.SyncThreadDesktop()
	restore, _ := win.PerMonitorDPI()
	defer restore()
	return output.Duplicate(device.Object, duplicateFormats)
}

// HDR reports whether the desktop was in HDR10 when duplication last
// started.
func (s *Source) HDR() bool { return s.hdr }

// LiveHDR says frames carry the desktop's HDR state as duplication saw it.
func (s *Source) LiveHDR() bool { return true }

func (s *Source) Size() (int, int)       { return s.width, s.height }
func (s *Source) Refresh() float64       { return s.refresh }
func (s *Source) Format() capture.Format { return s.format }
func (s *Source) Adapter() gpu.Adapter   { return s.adapter }

// Device is the device OpenDisplay made, or nil for a source made by Open.
func (s *Source) Device() *Device { return s.owned }

// Next waits up to timeout for the compositor's next desktop image. Updates
// that move only the cursor are skipped. Presented is the compositor's
// present time and Acquired the time Next got the frame, both on the QPC
// clock (internal/clock).
func (s *Source) Next(timeout time.Duration) (capture.Frame, error) {
	if s.held {
		if err := s.Release(); err != nil {
			return capture.Frame{}, err
		}
	}
	deadline := clock.Now() + timeout
	for {
		left := deadline - clock.Now()
		if left < 0 {
			left = 0
		}
		r := vcall(s.dup.Object, 8, uintptr(left/time.Millisecond), uintptr(unsafe.Pointer(s.info)), uintptr(unsafe.Pointer(s.res)))
		acquired := clock.Now()
		if err := acquireErr(win.HRESULT(r)); err != nil {
			return capture.Frame{}, err
		}
		s.held = true
		if s.info.LastPresentTime == 0 {
			// Cursor only: no new desktop image.
			if err := s.Release(); err != nil {
				return capture.Frame{}, err
			}
			if acquired >= deadline {
				return capture.Frame{}, capture.ErrTimeout
			}
			continue
		}
		if hr := win.HRESULT(vcall(*s.res, 0, uintptr(unsafe.Pointer(&win.IID_ID3D11Texture2D)), uintptr(unsafe.Pointer(s.tex)), 0)); hr.Failed() {
			return capture.Frame{}, fmt.Errorf("dxgi: desktop image is not a texture: %w", hr)
		}
		return capture.Frame{
			Surface:   uintptr(unsafe.Pointer(*s.tex)),
			Adapter:   s.adapter.LUID,
			Format:    s.format,
			Width:     s.width,
			Height:    s.height,
			HDR:       s.hdr,
			Presented: clock.ToDuration(s.info.LastPresentTime),
			Acquired:  acquired,
		}, nil
	}
}

// acquireErr maps AcquireNextFrame's result. A full-screen game switching
// the display's mode can leave the duplication answering
// DXGI_ERROR_INVALID_CALL instead of ACCESS_LOST (seen on a SudoVDA
// display on bigboi); either way only a new duplication recovers.
func acquireErr(hr win.HRESULT) error {
	switch {
	case hr == win.DXGI_ERROR_WAIT_TIMEOUT:
		return capture.ErrTimeout
	case hr == win.DXGI_ERROR_ACCESS_LOST, hr == win.DXGI_ERROR_INVALID_CALL:
		return fmt.Errorf("%w: dxgi: acquire: %w", capture.ErrAccessLost, hr)
	case hr.Failed():
		return fmt.Errorf("dxgi: acquire: %w", hr)
	}
	return nil
}

// AccumulatedFrames is how many desktop presents the last frame folded in.
func (s *Source) AccumulatedFrames() int { return int(s.info.AccumulatedFrames) }

func (s *Source) Release() error {
	if !s.held {
		return nil
	}
	if *s.tex != nil {
		(*s.tex).Release()
		*s.tex = nil
	}
	(*s.res).Release()
	*s.res = nil
	s.held = false
	return releaseErr(s.dup.ReleaseFrame())
}

// releaseErr maps ReleaseFrame's result: a lost duplication has no frame
// to release (INVALID_CALL), and ACCESS_LOST needs a new duplication.
func releaseErr(err error) error {
	switch {
	case errors.Is(err, win.DXGI_ERROR_INVALID_CALL):
		return nil
	case errors.Is(err, win.DXGI_ERROR_ACCESS_LOST):
		return fmt.Errorf("%w: dxgi: release: %w", capture.ErrAccessLost, err)
	}
	return err
}

// Recover reopens duplication after Next returned capture.ErrAccessLost: a
// mode change, a full-screen switch, HDR turned on or off, or the secure
// desktop (UAC, lock screen), during which duplication fails until the user
// returns. It retries every interval until it succeeds or timeout passes.
// Each try finds the output again from a new DXGI factory: an output kept
// from before an HDR switch reports the old colour space. Size, Format,
// Refresh and HDR reflect the new mode afterwards.
func (s *Source) Recover(timeout, interval time.Duration) error {
	s.Release()
	if s.dup.Object != nil {
		s.dup.Release()
		s.dup.Object = nil
	}
	s.conv.dropViews()
	deadline := time.Now().Add(timeout)
	for {
		err := s.refreshOutput()
		if err == nil {
			err = s.duplicate()
		}
		if err == nil {
			return nil
		}
		if !retryable(err) || time.Now().Add(interval).After(deadline) {
			return fmt.Errorf("%w: %w", capture.ErrAccessLost, err)
		}
		time.Sleep(interval)
	}
}

var errOutputMoved = errors.New("dxgi: the display moved to another GPU")

// refreshOutput replaces the output with the one of the same GDI name on a
// new factory. A display that went away for the moment (a mode switch) is
// retryable; one now driven by another adapter is not, as the device is
// this adapter's.
func (s *Source) refreshOutput() error {
	if s.name == "" {
		return nil
	}
	out, adapter, err := findOutput(s.name)
	if err != nil {
		return fmt.Errorf("%w: %w", err, win.DXGI_ERROR_NOT_CURRENTLY_AVAILABLE)
	}
	if adapter.LUID != s.adapter.LUID {
		out.Release()
		return fmt.Errorf("%w: %s", errOutputMoved, adapter.Name)
	}
	if s.output.Object != nil {
		s.output.Release()
	}
	s.output = out
	return nil
}

// retryable reports the duplication errors that clear by themselves: the
// secure desktop (E_ACCESSDENIED), a mode change in progress, or too many
// duplications of this output at once.
func retryable(err error) bool {
	var hr win.HRESULT
	if !errors.As(err, &hr) {
		return false
	}
	switch hr {
	case win.DXGI_ERROR_ACCESS_LOST, win.DXGI_ERROR_UNSUPPORTED, win.DXGI_ERROR_NOT_CURRENTLY_AVAILABLE,
		eAccessDenied, dxgiErrorSessionDisconnected:
		return true
	}
	return false
}

const (
	eAccessDenied                win.HRESULT = 0x80070005
	dxgiErrorSessionDisconnected win.HRESULT = 0x887a0028
)

func (s *Source) Close() error {
	s.Release()
	if s.dup.Object != nil {
		s.dup.Release()
		s.dup.Object = nil
	}
	if s.output.Object != nil {
		s.output.Release()
		s.output.Object = nil
	}
	s.conv.close()
	s.conv = nil
	s.owned.Close()
	return nil
}

var _ capture.Source = (*Source)(nil)
