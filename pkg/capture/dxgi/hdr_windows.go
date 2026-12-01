//go:build windows

package dxgi

import (
	"fmt"
	"unsafe"

	"github.com/planckdotgg/planck/internal/win"
	"github.com/planckdotgg/planck/pkg/capture"
	"github.com/planckdotgg/planck/pkg/capture/hdrmath"
)

// convertHLSL follows pkg/capture/hdrmath: decode the input to linear
// BT.709 nits, then encode HDR10 or SDR. Encodings are hdrmath's.
const convertHLSL = `
cbuffer P : register(b0) {
	uint inEnc;
	uint outEnc;
	float sdrWhite;
	uint pad0;
	uint2 size;
	uint2 pad1;
};
Texture2D<float4> src : register(t0);
RWTexture2D<unorm float4> dst : register(u0);

static const float3x3 to2020 = float3x3(
	0.6274040, 0.3292820, 0.0433136,
	0.0690970, 0.9195400, 0.0113612,
	0.0163916, 0.0880132, 0.8955950);
static const float3x3 to709 = float3x3(
	1.6604910, -0.5876411, -0.0728499,
	-0.1245505, 1.1328999, -0.0083494,
	-0.0181508, -0.1005789, 1.1187297);

static const float m1 = 2610.0 / 16384.0;
static const float m2 = 2523.0 / 4096.0 * 128.0;
static const float c1 = 3424.0 / 4096.0;
static const float c2 = 2413.0 / 4096.0 * 32.0;
static const float c3 = 2392.0 / 4096.0 * 32.0;

float3 pqEncode(float3 nits) {
	float3 ym = pow(clamp(nits / 10000.0, 0.0, 1.0), m1);
	return pow((c1 + c2 * ym) / (1.0 + c3 * ym), m2);
}

float3 pqDecode(float3 v) {
	float3 vp = pow(max(v, 0.0), 1.0 / m2);
	return 10000.0 * pow(max(vp - c1, 0.0) / (c2 - c3 * vp), 1.0 / m1);
}

float3 srgbEncode(float3 l) {
	return l <= 0.0031308 ? 12.92 * l : 1.055 * pow(max(l, 0.0031308), 1.0 / 2.4) - 0.055;
}

float3 srgbDecode(float3 v) {
	return v <= 0.04045 ? v / 12.92 : pow((max(v, 0.04045) + 0.055) / 1.055, 2.4);
}

[numthreads(8, 8, 1)]
void main(uint3 id : SV_DispatchThreadID) {
	if (id.x >= size.x || id.y >= size.y) {
		return;
	}
	float3 c = src.Load(int3(id.xy, 0)).rgb;
	float3 nits;
	if (inEnc == 1) {
		nits = c * 80.0;
	} else if (inEnc == 2) {
		nits = srgbDecode(c) * sdrWhite;
	} else {
		nits = mul(to709, pqDecode(c));
	}
	float3 o;
	if (outEnc == 3) {
		o = pqEncode(mul(to2020, nits));
	} else {
		float3 rel = max(nits / sdrWhite, 0.0);
		float m = max(rel.r, max(rel.g, rel.b));
		if (m > 1.0) {
			rel /= m;
		}
		o = srgbEncode(rel);
	}
	dst[id.xy] = float4(o, 1.0);
}
`

// convertParams is the shader's constant buffer.
type convertParams struct {
	In, Out  uint32
	SDRWhite float32
	_        uint32
	W, H     uint32
	_        [2]uint32
}

// converter turns captured frames into what the encoder takes while the
// desktop is in HDR: BT.2020 PQ RGB10A2 for an HDR10 stream, or BT.709
// BGRA8 (RGB10A2 where the GPU cannot write BGRA8 from a shader) for an
// SDR one. It keeps one output texture; the pipe encodes each frame before
// it captures the next.
type converter struct {
	dev     win.Device
	ctx     win.Context
	shader  *win.Object
	cb      *win.Object
	params  *convertParams
	written convertParams
	bind    *win.CSBinding
	sdrFmt  capture.Format

	out       win.Texture
	outUAV    *win.Object
	outFormat capture.Format
	w, h      int

	// srvs views the duplication's textures, which it reuses, so a view is
	// made once per texture; each view holds its texture alive.
	srvs [4]srvEntry
	next int
}

type srvEntry struct {
	tex uintptr
	srv *win.Object
}

func newConverter(dev win.Device) (*converter, error) {
	code, err := win.CompileHLSL("hdr.hlsl", convertHLSL, "main")
	if err != nil {
		return nil, err
	}
	c := &converter{dev: dev, params: new(convertParams), bind: new(win.CSBinding), sdrFmt: capture.FormatRGB10A2}
	if c.shader, err = dev.CreateComputeShader(code); err != nil {
		return nil, err
	}
	if c.cb, err = dev.CreateConstantBuffer(int(unsafe.Sizeof(convertParams{}))); err != nil {
		c.close()
		return nil, err
	}
	if dev.CheckFormatSupport(win.DXGI_FORMAT_B8G8R8A8_UNORM)&win.FormatSupportTypedUAV != 0 {
		c.sdrFmt = capture.FormatBGRA8
	}
	c.ctx = dev.ImmediateContext()
	c.bind.Shader, c.bind.CB[0] = c.shader, c.cb
	return c, nil
}

func (c *converter) close() {
	if c == nil {
		return
	}
	c.dropViews()
	c.releaseOutput()
	for _, o := range []*win.Object{c.cb, c.shader, c.ctx.Object} {
		if o != nil {
			o.Release()
		}
	}
	c.cb, c.shader, c.ctx.Object = nil, nil, nil
}

// dropViews forgets the views of a duplication that is gone, letting its
// textures go.
func (c *converter) dropViews() {
	if c == nil {
		return
	}
	for i := range c.srvs {
		if c.srvs[i].srv != nil {
			c.srvs[i].srv.Release()
		}
		c.srvs[i] = srvEntry{}
	}
}

func (c *converter) releaseOutput() {
	if c.outUAV != nil {
		c.outUAV.Release()
		c.outUAV = nil
	}
	if c.out.Object != nil {
		c.out.Release()
		c.out.Object = nil
	}
}

// plan says how a frame becomes an encoder input: pass it as it is, or
// convert it from in to out (hdrmath encodings) into format.
func plan(f capture.Frame, pq bool, sdrFmt capture.Format) (in, out hdrmath.Encoding, format capture.Format, pass bool) {
	switch {
	case pq && f.HDR && f.Format == capture.FormatRGB10A2:
		return 0, 0, f.Format, true
	case !pq && !f.HDR && f.Format != capture.FormatRGBA16F:
		return 0, 0, f.Format, true
	case !pq && f.Format == sdrFmt && f.Format == capture.FormatBGRA8:
		// DWM already maps an HDR desktop to SDR for a BGRA8 duplication.
		return 0, 0, f.Format, true
	}
	switch {
	case f.Format == capture.FormatRGBA16F:
		in = hdrmath.ScRGB
	case f.Format == capture.FormatRGB10A2 && f.HDR:
		in = hdrmath.PQ
	default:
		in = hdrmath.SRGB
	}
	if pq {
		return in, hdrmath.PQ, capture.FormatRGB10A2, false
	}
	return in, hdrmath.SRGB, sdrFmt, false
}

// Convert returns f as an encoder input: BT.2020 PQ when pq is set, SDR
// BT.709 otherwise. A frame that already is one passes untouched; any
// other is converted on the GPU into a texture the source owns, valid
// until the next Convert. The output format stays the same while pq does,
// whichever format duplication delivers.
func (s *Source) Convert(f capture.Frame, pq bool) (capture.Frame, error) {
	sdrFmt := capture.FormatBGRA8
	if s.conv != nil {
		sdrFmt = s.conv.sdrFmt
	}
	in, out, format, pass := plan(f, pq, sdrFmt)
	if pass {
		return f, nil
	}
	if s.conv == nil {
		c, err := newConverter(s.device)
		if err != nil {
			return capture.Frame{}, fmt.Errorf("dxgi: HDR conversion: %w", err)
		}
		s.conv = c
		if in, out, format, pass = plan(f, pq, c.sdrFmt); pass {
			return f, nil
		}
	}
	white := s.white
	if white <= 0 {
		white = 80
	}
	surface, err := s.conv.run(f, in, out, format, white)
	if err != nil {
		return capture.Frame{}, err
	}
	f.Surface, f.Format = surface, format
	return f, nil
}

func (c *converter) run(f capture.Frame, in, out hdrmath.Encoding, format capture.Format, white float64) (uintptr, error) {
	if c.out.Object == nil || c.outFormat != format || c.w != f.Width || c.h != f.Height {
		if err := c.makeOutput(format, f.Width, f.Height); err != nil {
			return 0, err
		}
	}
	srv, err := c.view(f)
	if err != nil {
		return 0, err
	}
	p := convertParams{In: uint32(in), Out: uint32(out), SDRWhite: float32(white), W: uint32(f.Width), H: uint32(f.Height)}
	if p != c.written {
		*c.params = p
		c.ctx.UpdateSubresource(c.cb, unsafe.Pointer(c.params))
		c.written = p
	}
	c.bind.SRV[0], c.bind.UAV[0] = srv, c.outUAV
	c.ctx.Dispatch(c.bind, (f.Width+7)/8, (f.Height+7)/8)
	c.bind.SRV[0] = nil
	return uintptr(unsafe.Pointer(c.out.Object)), nil
}

func dxgiFormat(f capture.Format) uint32 {
	switch f {
	case capture.FormatRGBA16F:
		return win.DXGI_FORMAT_R16G16B16A16_FLOAT
	case capture.FormatRGB10A2:
		return win.DXGI_FORMAT_R10G10B10A2_UNORM
	}
	return win.DXGI_FORMAT_B8G8R8A8_UNORM
}

func (c *converter) makeOutput(format capture.Format, w, h int) error {
	c.releaseOutput()
	desc := win.Texture2DDesc{Width: uint32(w), Height: uint32(h), MipLevels: 1, ArraySize: 1, Format: dxgiFormat(format),
		SampleCount: 1, Usage: win.D3D11_USAGE_DEFAULT,
		BindFlags: win.D3D11_BIND_UNORDERED_ACCESS | win.D3D11_BIND_SHADER_RESOURCE | win.D3D11_BIND_RENDER_TARGET}
	t, err := c.dev.CreateTexture2D(&desc)
	if err != nil {
		return fmt.Errorf("dxgi: %s %dx%d conversion target: %w", format, w, h, err)
	}
	uav, err := c.dev.CreateTexture2DUAV(t.Object, desc.Format)
	if err != nil {
		t.Release()
		return fmt.Errorf("dxgi: %s conversion target: %w", format, err)
	}
	c.out, c.outUAV, c.outFormat, c.w, c.h = t, uav, format, w, h
	return nil
}

func (c *converter) view(f capture.Frame) (*win.Object, error) {
	for _, e := range c.srvs {
		if e.tex == f.Surface && e.srv != nil {
			return e.srv, nil
		}
	}
	srv, err := c.dev.CreateTexture2DSRV(win.ObjectAt(f.Surface), dxgiFormat(f.Format))
	if err != nil {
		return nil, fmt.Errorf("dxgi: view of a %s desktop image: %w", f.Format, err)
	}
	e := &c.srvs[c.next%len(c.srvs)]
	if e.srv != nil {
		e.srv.Release()
	}
	*e = srvEntry{tex: f.Surface, srv: srv}
	c.next++
	return srv, nil
}
