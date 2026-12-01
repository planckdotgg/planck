//go:build windows

package dxgi

import (
	"encoding/binary"
	"errors"
	"math"
	"runtime"
	"testing"
	"unsafe"

	"github.com/planckdotgg/planck/internal/win"
	"github.com/planckdotgg/planck/pkg/capture"
	"github.com/planckdotgg/planck/pkg/capture/hdrmath"
	"github.com/planckdotgg/planck/pkg/gpu"
)

// TestDuplicateOutput1Primary: DuplicateOutput1 succeeds on the primary
// display, HDR or not. Without Per-Monitor-V2 DPI awareness on the calling
// thread it answers DXGI_ERROR_UNSUPPORTED (0x887a0004), which kept an HDR
// desktop from ever being captured. It only opens and releases a
// duplication; it changes no display setting.
func TestDuplicateOutput1Primary(t *testing.T) {
	out, adapter, err := findOutput("")
	if err != nil {
		t.Skipf("no display: %v", err)
	}
	defer out.Release()
	if adapter.Software || adapter.Vendor == gpu.VendorMicrosoft {
		// CI runners drive their display with Microsoft Basic Render
		// Driver, which is not flagged as software but makes no hardware
		// D3D11 device (DXGI_ERROR_UNSUPPORTED). The skip goes by vendor,
		// never by error: on a real GPU that error is the bug this test
		// is for.
		t.Skipf("primary display on %s (vendor 0x%04x, device 0x%04x), not a GPU", adapter.Name, uint32(adapter.Vendor), adapter.DeviceID)
	}
	o5, err := out.QueryInterface(&win.IID_IDXGIOutput5)
	if err != nil {
		t.Skipf("no IDXGIOutput5: %v", err)
	}
	o5.Release()
	dev, err := OpenDevice(adapter.LUID)
	if err != nil {
		t.Fatal(err)
	}
	defer dev.Close()

	runtime.LockOSThread()
	bare, bareErr := out.Duplicate(dev.D3D.Object, duplicateFormats)
	runtime.UnlockOSThread()
	if bareErr == nil {
		bare.Release()
	}
	t.Logf("DuplicateOutput1 from a DPI-unaware thread: %v", bareErr)

	dup, err := duplicateOutput(out, dev.D3D)
	if errors.Is(err, win.HRESULT(0x80070005)) {
		t.Skipf("the input desktop is not this session's (secure desktop or locked): %v", err)
	}
	if err != nil {
		t.Fatalf("DuplicateOutput1: %v", err)
	}
	d := dup.Desc()
	dup.Release()
	hdr := false
	if d1, err := out.Desc1(); err == nil {
		hdr = d1.ColorSpace == colorSpaceHDR10
	}
	t.Logf("primary display on %s: %dx%d format %d, HDR %v", adapter.Name, d.ModeDesc.Width, d.ModeDesc.Height, d.ModeDesc.Format, hdr)
	if hdr && d.ModeDesc.Format == win.DXGI_FORMAT_B8G8R8A8_UNORM {
		t.Errorf("an HDR desktop duplicated as BGRA8")
	}
}

// TestConvertMatchesReference runs the HDR conversion shader on a
// synthetic FP16 scRGB texture and compares each pixel with hdrmath. It
// touches no display.
func TestConvertMatchesReference(t *testing.T) {
	adapters, err := Adapters()
	if err != nil || len(adapters) == 0 {
		t.Skipf("no adapter: %v", err)
	}
	dev, err := OpenDevice(adapters[0].LUID)
	if err != nil {
		t.Skipf("no D3D11 device: %v", err)
	}
	defer dev.Close()

	// scRGB values: black, 80-nit white, SDR white at 200 nits, 1000-nit
	// white, a saturated highlight, a wide-gamut green, mid grey, a dim red.
	px := [][3]float64{
		{0, 0, 0}, {1, 1, 1}, {2.5, 2.5, 2.5}, {12.5, 12.5, 12.5},
		{5, 2.5, 0}, {-0.2, 1.5, 0.1}, {0.5, 0.5, 0.5}, {0.25, 0.05, 0.02},
	}
	const w, h, white = 64, 8, 200.0
	data := make([]byte, w*h*8)
	for y := range h {
		for x := range w {
			c := px[(x/8)%len(px)]
			o := (y*w + x) * 8
			for i := range 3 {
				binary.LittleEndian.PutUint16(data[o+2*i:], f16(float32(c[i])))
			}
			binary.LittleEndian.PutUint16(data[o+6:], f16(1))
		}
	}
	desc := win.Texture2DDesc{Width: w, Height: h, MipLevels: 1, ArraySize: 1, Format: win.DXGI_FORMAT_R16G16B16A16_FLOAT,
		SampleCount: 1, Usage: win.D3D11_USAGE_DEFAULT, BindFlags: win.D3D11_BIND_SHADER_RESOURCE | win.D3D11_BIND_RENDER_TARGET}
	tex, err := dev.D3D.CreateTexture2DInit(&desc, data, w*8)
	if err != nil {
		t.Fatal(err)
	}
	defer tex.Release()

	src := &Source{device: dev.D3D, white: white}
	defer src.conv.close()
	in := capture.Frame{Surface: uintptr(unsafe.Pointer(tex.Object)), Format: capture.FormatRGBA16F, Width: w, Height: h, HDR: true}
	for _, pq := range []bool{true, false} {
		f, err := src.Convert(in, pq)
		if err != nil {
			t.Fatal(err)
		}
		got := readBack(t, dev, f)
		for i, c := range px {
			want := hdrmath.Convert(hdrmath.ScRGB, hdrmath.SRGB, c, white)
			bits := 8
			if pq {
				want, bits = hdrmath.Convert(hdrmath.ScRGB, hdrmath.PQ, c, white), 10
			}
			g := got[i*8+3]
			for ch := range 3 {
				wq := hdrmath.Quantize(want[ch], bits)
				if diff := int(g[ch]) - int(wq); diff < -1 || diff > 1 {
					t.Errorf("pq=%v pixel %v channel %d: shader %d, reference %d", pq, c, ch, g[ch], wq)
				}
			}
		}
		t.Logf("pq=%v: %s output, SDR format %s", pq, f.Format, src.conv.sdrFmt)
	}
}

// readBack copies f to the CPU and returns each pixel of row 0 as RGB
// codes.
func readBack(t *testing.T, dev *Device, f capture.Frame) [][3]uint32 {
	t.Helper()
	desc := win.Texture2DDesc{Width: uint32(f.Width), Height: uint32(f.Height), MipLevels: 1, ArraySize: 1, Format: dxgiFormat(f.Format),
		SampleCount: 1, Usage: win.D3D11_USAGE_STAGING, CPUAccessFlags: win.D3D11_CPU_ACCESS_READ}
	st, err := dev.D3D.CreateTexture2D(&desc)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Release()
	dev.Context.CopyResource(st.Object, win.ObjectAt(f.Surface))
	var m win.MappedSubresource
	if err := dev.Context.Map(st.Object, win.D3D11_MAP_READ, &m); err != nil {
		t.Fatal(err)
	}
	defer dev.Context.Unmap(st.Object)
	row := unsafe.Slice((*uint32)(win.Ptr(m.Data)), f.Width)
	out := make([][3]uint32, f.Width)
	for x, v := range row {
		switch f.Format {
		case capture.FormatRGB10A2:
			out[x] = [3]uint32{v & 0x3ff, v >> 10 & 0x3ff, v >> 20 & 0x3ff}
		case capture.FormatBGRA8:
			out[x] = [3]uint32{v >> 16 & 0xff, v >> 8 & 0xff, v & 0xff}
		default:
			t.Fatalf("unexpected output format %s", f.Format)
		}
	}
	return out
}

// f16 is the IEEE half nearest v, for normal values and zero.
func f16(v float32) uint16 {
	b := math.Float32bits(v)
	sign := uint16(b>>16) & 0x8000
	exp := int(b>>23&0xff) - 127 + 15
	mant := b & 0x7fffff
	if v == 0 || exp <= 0 {
		return sign
	}
	m := uint16((mant + 0x1000) >> 13)
	if m == 0x400 {
		m, exp = 0, exp+1
	}
	return sign | uint16(exp)<<10 | m
}
