package session

import (
	"context"
	"math"
	"sync/atomic"
	"testing"
	"time"

	"github.com/planckdotgg/planck/pkg/audio"
)

func TestAudioDecoderRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	cc := conn{gain: new(atomic.Uint64), ctx: ctx, jb: audio.NewJitterBuffer(audio.JitterConfig{})}
	cc.jb.Push(1, []byte{0xff})
	cc.jb.Push(2, []byte{0xff})
	cc.gain.Store(math.Float64bits(1))
	enc, err := audio.NewEncoder(audio.EncoderConfig{FrameDuration: audio.DefaultFrameDuration})
	if err != nil {
		t.Fatal(err)
	}
	pcm := make([]int16, audio.FrameSamples(audio.DefaultFrameDuration)*audio.Channels)
	for i := range pcm {
		pcm[i] = int16(8000 * math.Sin(float64(i/2)*0.1))
	}
	packet := make([]byte, audio.MaxPacketSize)
	n, err := enc.Encode(pcm, packet)
	if err != nil {
		t.Fatal(err)
	}
	cc.jb.Push(3, packet[:n])
	p := new(fakePlayer)
	start := time.Now()
	cc.audioLoop(func() (audio.Player, error) { cancel(); return p, nil }, t.Logf)
	if elapsed := time.Since(start); elapsed < 750*time.Millisecond || p.frames.Load() != 1 || p.peak.Load() == 0 {
		t.Fatalf("recovery after %s: %d frames", elapsed, p.frames.Load())
	}
}
