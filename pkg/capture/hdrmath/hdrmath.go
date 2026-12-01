// Package hdrmath is the reference for the colour conversions a host runs on
// the GPU when its desktop is in HDR: scRGB or HDR10 in, HDR10 (BT.2020 PQ)
// or SDR (BT.709 sRGB) out. The shaders in pkg/capture/dxgi follow it, and
// their tests compare against it.
package hdrmath

import "math"

// Encoding is how a pixel's values map to light.
type Encoding uint8

const (
	// ScRGB is linear BT.709 where 1.0 is 80 nits (FP16 desktop surfaces).
	ScRGB Encoding = iota + 1
	// SRGB is BT.709 with the sRGB curve, where 1.0 is SDR white.
	SRGB
	// PQ is BT.2020 with the SMPTE ST 2084 curve, where 1.0 is 10,000 nits.
	PQ
)

const (
	scRGBNits = 80.0
	pqMaxNits = 10000.0

	pqM1 = 2610.0 / 16384
	pqM2 = 2523.0 / 4096 * 128
	pqC1 = 3424.0 / 4096
	pqC2 = 2413.0 / 4096 * 32
	pqC3 = 2392.0 / 4096 * 32
)

// Rec709To2020 and Rec2020To709 convert linear RGB between primaries
// (ITU-R BT.2087).
var (
	Rec709To2020 = [3][3]float64{
		{0.6274040, 0.3292820, 0.0433136},
		{0.0690970, 0.9195400, 0.0113612},
		{0.0163916, 0.0880132, 0.8955950},
	}
	Rec2020To709 = [3][3]float64{
		{1.6604910, -0.5876411, -0.0728499},
		{-0.1245505, 1.1328999, -0.0083494},
		{-0.0181508, -0.1005789, 1.1187297},
	}
)

// PQEncode is the ST 2084 inverse EOTF of nits.
func PQEncode(nits float64) float64 {
	y := math.Max(nits, 0) / pqMaxNits
	ym := math.Pow(y, pqM1)
	return math.Pow((pqC1+pqC2*ym)/(1+pqC3*ym), pqM2)
}

// PQDecode is the ST 2084 EOTF: a PQ value to nits.
func PQDecode(v float64) float64 {
	vp := math.Pow(math.Max(v, 0), 1/pqM2)
	return pqMaxNits * math.Pow(math.Max(vp-pqC1, 0)/(pqC2-pqC3*vp), 1/pqM1)
}

// SRGBEncode is the sRGB curve of linear l in [0, 1].
func SRGBEncode(l float64) float64 {
	if l <= 0.0031308 {
		return 12.92 * l
	}
	return 1.055*math.Pow(l, 1/2.4) - 0.055
}

// SRGBDecode is the inverse of SRGBEncode.
func SRGBDecode(v float64) float64 {
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func mul(m [3][3]float64, c [3]float64) [3]float64 {
	return [3]float64{
		m[0][0]*c[0] + m[0][1]*c[1] + m[0][2]*c[2],
		m[1][0]*c[0] + m[1][1]*c[1] + m[1][2]*c[2],
		m[2][0]*c[0] + m[2][1]*c[1] + m[2][2]*c[2],
	}
}

// ToNits is c's light as linear BT.709 in nits. sdrWhite is the nits SDR
// white is composed at.
func ToNits(in Encoding, c [3]float64, sdrWhite float64) [3]float64 {
	switch in {
	case ScRGB:
		return [3]float64{c[0] * scRGBNits, c[1] * scRGBNits, c[2] * scRGBNits}
	case SRGB:
		return [3]float64{SRGBDecode(c[0]) * sdrWhite, SRGBDecode(c[1]) * sdrWhite, SRGBDecode(c[2]) * sdrWhite}
	}
	return mul(Rec2020To709, [3]float64{PQDecode(c[0]), PQDecode(c[1]), PQDecode(c[2])})
}

// FromNits encodes linear BT.709 nits as out (PQ or SRGB), each value in
// [0, 1]. SDR keeps sdrWhite as white and hue: a colour brighter than
// white is scaled down as a whole, not clipped per channel.
func FromNits(out Encoding, n [3]float64, sdrWhite float64) [3]float64 {
	if out == PQ {
		c := mul(Rec709To2020, n)
		for i := range c {
			c[i] = PQEncode(math.Min(c[i], pqMaxNits))
		}
		return c
	}
	var c [3]float64
	m := 0.0
	for i := range c {
		c[i] = math.Max(n[i]/sdrWhite, 0)
		m = math.Max(m, c[i])
	}
	if m > 1 {
		for i := range c {
			c[i] /= m
		}
	}
	for i := range c {
		c[i] = SRGBEncode(c[i])
	}
	return c
}

// Convert takes c from encoding in to encoding out.
func Convert(in, out Encoding, c [3]float64, sdrWhite float64) [3]float64 {
	return FromNits(out, ToNits(in, c, sdrWhite), sdrWhite)
}

// Quantize rounds v in [0, 1] to an unsigned normalized integer of bits.
func Quantize(v float64, bits int) uint32 {
	top := float64(uint32(1)<<bits - 1)
	return uint32(math.Round(math.Min(math.Max(v, 0), 1) * top))
}
