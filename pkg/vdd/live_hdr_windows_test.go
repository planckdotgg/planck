//go:build windows

package vdd

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/planckdotgg/planck/pkg/capture"
	"github.com/planckdotgg/planck/pkg/capture/dxgi"
)

// TestLiveHDRToggle adds a SudoVDA display, duplicates it, and turns
// Windows advanced color on and off on that display only, as a user does
// in Settings mid-stream. Each switch loses the duplication; Recover must
// bring it back within a second with the new HDR state and format, and
// the HDR frames must convert to PQ and to SDR. It never touches a
// physical monitor. A host streaming from SudoVDA sees its desktop layout
// change: run it with PLANCK_LIVE_HDR_TOGGLE=1 and no host running.
func TestLiveHDRToggle(t *testing.T) {
	if os.Getenv("PLANCK_LIVE_HDR_TOGGLE") != "1" {
		t.Skip("set PLANCK_LIVE_HDR_TOGGLE=1 to add a SudoVDA display and toggle its HDR")
	}
	t.Setenv("PLANCK_LIVE_VDD_TEST", "1")
	drv, a := liveDriver(t)
	v, err := drv.CreateDisplay(DisplaySpec{Width: 1920, Height: 1080, RefreshMilliHz: 60000, ID: MonitorID([]byte(t.Name())), RenderAdapter: a.LUID})
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	if v.HDR {
		t.Fatal("the display came up in HDR; SudoVDA displays start SDR")
	}
	src, err := dxgi.OpenDisplay(v.GDIName, dxgi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	captureAnimated(t, v)

	for _, on := range []bool{true, false} {
		c, err := queryActive()
		if err != nil {
			t.Fatal(err)
		}
		p := c.findPath(v.IddAdapter, v.TargetID)
		if p == nil {
			t.Fatal("the virtual display has no active path")
		}
		got, err := setHDR(p, on)
		if err != nil && on {
			t.Skipf("advanced color on the virtual display: %v", err)
		}
		if err != nil || got != on {
			t.Fatalf("HDR %v: got %v, %v", on, got, err)
		}
		start := time.Now()
		var f capture.Frame
		for {
			if time.Since(start) > 3*time.Second {
				t.Fatalf("HDR %v: no frame of the new mode after %v", on, time.Since(start))
			}
			f, err = src.Next(100 * time.Millisecond)
			if errors.Is(err, capture.ErrAccessLost) {
				if err := src.Recover(2*time.Second, 20*time.Millisecond); err != nil {
					t.Fatalf("HDR %v: recover: %v", on, err)
				}
				continue
			}
			if errors.Is(err, capture.ErrTimeout) {
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			if f.HDR == on {
				break
			}
			src.Release()
		}
		took := time.Since(start)
		t.Logf("HDR %v: frames back after %v as %s", on, took, f.Format)
		if took > time.Second {
			t.Errorf("HDR %v: %v to recover, want under 1 s", on, took)
		}
		for _, pq := range []bool{true, false} {
			out, err := src.Convert(f, pq)
			if err != nil {
				t.Fatalf("HDR %v: convert pq=%v: %v", on, pq, err)
			}
			// SDR output is RGB10A2 where the GPU cannot write BGRA8 from a
			// shader.
			if pq && out.Format != capture.FormatRGB10A2 || !pq && out.Format == capture.FormatRGBA16F {
				t.Errorf("HDR %v: convert pq=%v gave %s", on, pq, out.Format)
			}
		}
		src.Release()
	}
}
