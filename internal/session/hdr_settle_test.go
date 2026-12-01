package session

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/planckdotgg/planck/pkg/capture"
	"github.com/planckdotgg/planck/pkg/encode"
	"github.com/planckdotgg/planck/pkg/gpu"
)

// flakyConvert is a toggleSource whose next failPQ conversions to PQ fail.
type flakyConvert struct {
	*toggleSource
	failPQ int
}

func (s *flakyConvert) Convert(f capture.Frame, pq bool) (capture.Frame, error) {
	if pq && s.failPQ > 0 {
		s.failPQ--
		return capture.Frame{}, errors.New("compute shader failed")
	}
	return s.toggleSource.Convert(f, pq)
}

// TestHDRSwitchPublishedOnlyWhenReady: when the desktop goes HDR, the
// stream switch reaches the client only after the frame was converted and
// the HDR10 encoder opened. A failed conversion or encoder open publishes
// nothing and leaves the switch to the next frame, whose keyframe starts
// the new stream.
func TestHDRSwitchPublishedOnlyWhenReady(t *testing.T) {
	src := &flakyConvert{toggleSource: newToggleSource(64, 32, 1000)}
	encs := &keyLog{}
	var events []string
	failOpen := 0
	streamHDR := false
	p := &sourcePipe{
		src:    src,
		params: VideoParams{Codec: encode.HEVC, Chroma: encode.P010, Width: 64, Height: 32, FPS: 1000, HDR10: true},
		openEnc: func(cfg encode.Config, d ...gpu.Device) (encode.Encoder, error) {
			if cfg.HDR10 && failOpen > 0 {
				failOpen--
				events = append(events, "open HDR10 failed")
				return nil, errors.New("encoder open failed")
			}
			events = append(events, fmt.Sprintf("open HDR10 %v", cfg.HDR10))
			return encs.open(cfg, d...)
		},
	}
	p.settleHDR(func(want bool, _ string) (bool, func() bool) {
		events = append(events, fmt.Sprintf("settle %v", want))
		if want == streamHDR {
			return want, nil
		}
		return want, func() bool {
			events = append(events, fmt.Sprintf("publish %v", want))
			streamHDR = want
			return true
		}
	})
	next := func() (encode.Packet, error) {
		pkt, _, err := p.Next(time.Second, false, make([]byte, 64))
		return pkt, err
	}
	if _, err := next(); err != nil {
		t.Fatal(err)
	}

	src.mu.Lock()
	src.hdr = true
	src.mu.Unlock()
	src.failPQ, failOpen = 1, 1
	events = nil
	if _, err := next(); err == nil {
		t.Fatal("a failed conversion encoded")
	}
	if _, err := next(); err == nil {
		t.Fatal("a failed encoder open encoded")
	}
	if slices.ContainsFunc(events, func(e string) bool { return e == "publish true" }) || streamHDR {
		t.Fatalf("the switch went out before the stream was ready: %q", events)
	}
	pkt, err := next()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"settle true", "settle true", "open HDR10 failed", "settle true", "open HDR10 true", "publish true"}
	if !slices.Equal(events, want) {
		t.Fatalf("events %q, want %q", events, want)
	}
	if !pkt.Keyframe {
		t.Error("the first picture of the HDR10 stream is not a keyframe")
	}
	events = nil
	if _, err := next(); err != nil || len(events) != 0 {
		t.Fatalf("a steady HDR frame did %q (%v)", events, err)
	}
	if cfgs, _ := encs.snapshot(); !cfgs[len(cfgs)-1].HDR10 {
		t.Errorf("last encoder %+v, want HDR10", cfgs[len(cfgs)-1])
	}
}
