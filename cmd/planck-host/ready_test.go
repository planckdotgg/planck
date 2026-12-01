package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestReadyMarker: a stale marker goes at start, set writes this PID, and
// clear removes only a marker that is still this process's.
func TestReadyMarker(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, readyFile)
	if err := os.WriteFile(path, []byte("999999\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := clearReady(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("stale marker kept: %v", err)
	}
	if err := r.set(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); strings.TrimSpace(string(b)) != strconv.Itoa(os.Getpid()) {
		t.Fatalf("marker holds %q, want PID %d", b, os.Getpid())
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Errorf("temp file left: %v", err)
	}
	other := readyMarker{path: path, pid: os.Getpid() + 1}
	other.clear()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("another process's clear removed the marker: %v", err)
	}
	r.clear()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("marker left after clear: %v", err)
	}
	if _, err := clearReady(filepath.Join(dir, "absent")); err != nil {
		t.Errorf("clearReady on a missing directory: %v", err)
	}
}

// TestRunWritesReadyMarker: run writes the marker once its listener serves
// and removes it when it shuts down; a run that fails to start leaves none,
// even where an earlier run left one.
func TestRunWritesReadyMarker(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, readyFile)
	o, err := parseOptions([]string{"-synth", "-no-input", "-no-audio", "-no-telemetry", "-stats", "0", "-fps", "30",
		"-listen", "127.0.0.1:0", "-media-port", "0", "-discovery-port", "0", "-config", dir}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- run(ctx, o) }()
	deadline := time.Now().Add(15 * time.Second)
	for {
		if b, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(b)) == strconv.Itoa(os.Getpid()) {
			break
		}
		select {
		case err := <-done:
			cancel()
			t.Fatalf("run returned before it was ready: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("no ready marker after 15 s")
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("marker left after shutdown: %v", err)
	}

	if err := os.WriteFile(path, []byte("999999\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "host.json"), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(context.Background(), o); err == nil {
		t.Fatal("run started on a broken host.json")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("stale marker survived a failed start: %v", err)
	}
}
