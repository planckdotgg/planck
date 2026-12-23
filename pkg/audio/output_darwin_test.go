package audio

import (
	"testing"
	"time"
)

func TestQueueOutputStops(t *testing.T) {
	s := &aqSink{started: time.Now(), ring: newPCMRing(100)}
	if err := s.Write([]int16{1}); err != nil {
		t.Fatal(err)
	}
	s.started = s.started.Add(-time.Second)
	if err := s.Write([]int16{1}); err == nil {
		t.Fatal("queue stopped calling back but accepted audio")
	}
}

func TestQueueEnqueueFailed(t *testing.T) {
	s := &aqSink{started: time.Now(), ring: newPCMRing(100)}
	s.status.Store(-1)
	if s.Write(nil) == nil {
		t.Fatal("failed queue accepted audio")
	}
}
