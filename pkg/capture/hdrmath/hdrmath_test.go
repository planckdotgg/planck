package hdrmath

import (
	"math"
	"testing"
)

// Published ST 2084 code values (ITU-R BT.2100 / BT.2408): 100 nits is
// 10-bit 520, 203 nits (HDR reference white) 594, 1000 nits 769.
func TestPQGolden(t *testing.T) {
	for _, c := range []struct {
		nits float64
		v    float64
		code uint32
	}{
		{0, 0, 0},
		{80, 0.48586, 497},
		{100, 0.50808, 520},
		{203, 0.58069, 594},
		{1000, 0.75183, 769},
		{10000, 1, 1023},
	} {
		v := PQEncode(c.nits)
		if math.Abs(v-c.v) > 5e-5 || Quantize(v, 10) != c.code {
			t.Errorf("PQEncode(%v) = %.5f (%d), want %.5f (%d)", c.nits, v, Quantize(v, 10), c.v, c.code)
		}
		if back := PQDecode(v); math.Abs(back-c.nits) > 1e-6*max(c.nits, 1) {
			t.Errorf("PQDecode(PQEncode(%v)) = %v", c.nits, back)
		}
	}
}

func TestSRGBGolden(t *testing.T) {
	if v := SRGBEncode(0.5); math.Abs(v-0.735357) > 1e-5 {
		t.Errorf("SRGBEncode(0.5) = %v", v)
	}
	if v := SRGBEncode(0.002); math.Abs(v-0.02584) > 1e-5 {
		t.Errorf("SRGBEncode(0.002) = %v, want the linear segment", v)
	}
	for _, x := range []float64{0, 0.001, 0.2, 0.5, 1} {
		if y := SRGBDecode(SRGBEncode(x)); math.Abs(y-x) > 1e-9 {
			t.Errorf("SRGBDecode(SRGBEncode(%v)) = %v", x, y)
		}
	}
}

func TestPrimariesRoundTrip(t *testing.T) {
	c := [3]float64{0.3, 0.6, 0.1}
	back := mul(Rec2020To709, mul(Rec709To2020, c))
	for i := range c {
		if math.Abs(back[i]-c[i]) > 1e-5 {
			t.Fatalf("709 -> 2020 -> 709 = %v, want %v", back, c)
		}
	}
	// White stays white.
	w := mul(Rec709To2020, [3]float64{1, 1, 1})
	for _, v := range w {
		if math.Abs(v-1) > 1e-5 {
			t.Fatalf("709 white in 2020 = %v", w)
		}
	}
}

func TestConvertGolden(t *testing.T) {
	type q [3]uint32
	cases := []struct {
		name     string
		in, out  Encoding
		c        [3]float64
		white    float64
		bits     int
		want     q
		tolCodes uint32
	}{
		// scRGB 1.0 is 80 nits on every channel.
		{"scRGB 80-nit white to PQ", ScRGB, PQ, [3]float64{1, 1, 1}, 80, 10, q{497, 497, 497}, 0},
		{"scRGB 1000-nit white to PQ", ScRGB, PQ, [3]float64{12.5, 12.5, 12.5}, 200, 10, q{769, 769, 769}, 0},
		// SDR white at the slider's 200 nits is 8-bit 255 exactly.
		{"scRGB SDR white to SDR", ScRGB, SRGB, [3]float64{2.5, 2.5, 2.5}, 200, 8, q{255, 255, 255}, 0},
		{"scRGB half SDR white to SDR", ScRGB, SRGB, [3]float64{1.25, 1.25, 1.25}, 200, 8, q{188, 188, 188}, 0},
		// 400/200/0 nits at 200-nit white: scaled to 1/0.5/0, keeping hue.
		{"scRGB highlight keeps hue", ScRGB, SRGB, [3]float64{5, 2.5, 0}, 200, 8, q{255, 188, 0}, 0},
		{"scRGB wide gamut clamps", ScRGB, SRGB, [3]float64{-0.2, 1.25, 1.25}, 200, 8, q{0, 188, 188}, 0},
		{"sRGB white to PQ at 203 nits", SRGB, PQ, [3]float64{1, 1, 1}, 203, 10, q{594, 594, 594}, 0},
		{"PQ 1000 nits to SDR", PQ, SRGB, [3]float64{0.75183, 0.75183, 0.75183}, 200, 8, q{255, 255, 255}, 0},
		{"PQ 100 nits to SDR at 200", PQ, SRGB, [3]float64{0.50808, 0.50808, 0.50808}, 200, 8, q{188, 188, 188}, 0},
		{"PQ round trip", PQ, PQ, [3]float64{0.5, 0.25, 0.75}, 200, 10, q{512, 256, 767}, 1},
	}
	for _, c := range cases {
		got := Convert(c.in, c.out, c.c, c.white)
		for i := range got {
			g := Quantize(got[i], c.bits)
			d := g - c.want[i]
			if g < c.want[i] {
				d = c.want[i] - g
			}
			if d > c.tolCodes {
				t.Errorf("%s: channel %d = %d (%.5f), want %d", c.name, i, g, got[i], c.want[i])
			}
		}
	}
}
