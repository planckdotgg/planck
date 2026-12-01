package defaults

import "testing"

// TestResolveHDR10Allowed: HDR10 is allowed wherever the client and codec
// carry it, whatever the host desktop is now, so the stream can follow the
// desktop into HDR; it is on from the start only on an HDR desktop, and an
// allowed stream is 10-bit even where the encoder alone would pick 8.
func TestResolveHDR10Allowed(t *testing.T) {
	mac := m5Pro()
	mac.PresentHDR10 = true
	sdrClient := mac
	sdrClient.Display.HDR = false
	amfOnly := bigboi()
	amfOnly.Encoders = []EncoderCap{amfOnly.Encoders[2]}
	hdr2 := `\\.\DISPLAY2`
	cases := []struct {
		name           string
		host           HostCapabilities
		client         ClientCapabilities
		o              UserOverrides
		allowed, on    bool
		depth          int
		virtualDisplay bool
	}{
		{"HDR desktop", twoDisplays(), mac, UserOverrides{Display: hdr2}, true, true, 10, false},
		{"SDR desktop", twoDisplays(), mac, UserOverrides{Display: `\\.\DISPLAY1`, Codec: "hevc"}, true, false, 10, false},
		{"virtual display", bigboi(), mac, UserOverrides{}, true, false, 10, true},
		{"AMF picks 8-bit alone", amfOnly, mac, UserOverrides{VirtualDisplay: ToggleOff}, true, false, 10, false},
		{"SDR client display", twoDisplays(), sdrClient, UserOverrides{Display: hdr2}, false, false, 10, false},
		{"turned off", twoDisplays(), mac, UserOverrides{Display: hdr2, HDR10: ToggleOff}, false, false, 10, false},
		{"8-bit asked", twoDisplays(), mac, UserOverrides{Display: hdr2, BitDepth: "8"}, false, false, 8, false},
		{"H.264", twoDisplays(), mac, UserOverrides{Display: hdr2, Codec: "h264"}, false, false, 8, false},
	}
	for _, c := range cases {
		p := Resolve(c.host, c.client, lan, c.o)
		if p.HDR10Allowed != c.allowed || p.HDR10 != c.on {
			t.Errorf("%s: allowed %v on %v, want %v %v (%+v)", c.name, p.HDR10Allowed, p.HDR10, c.allowed, c.on, decision(p, "hdr10"))
		}
		if p.BitDepth != c.depth {
			t.Errorf("%s: %d-bit, want %d (%+v)", c.name, p.BitDepth, c.depth, decision(p, "bitDepth"))
		}
		if p.VirtualDisplay != c.virtualDisplay {
			t.Errorf("%s: virtual display %v", c.name, p.VirtualDisplay)
		}
		if p.HDR10 && !p.HDR10Allowed {
			t.Errorf("%s: HDR10 on but not allowed", c.name)
		}
	}
}
