package audio

import "testing"

func TestRendererExited(t *testing.T) {
	s := &wasapiSink{done: make(chan struct{}), ring: newPCMRing(100)}
	close(s.done)
	if s.Write([]int16{1}) == nil {
		t.Fatal("dead renderer accepted audio")
	}
}
