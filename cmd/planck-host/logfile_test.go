package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// TestOpenLogFile: the log appends, and once past logMaxBytes it starts
// over with the old one kept as .1.
func TestOpenLogFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "planck-host.log")
	for _, line := range []string{"one\n", "two\n"} {
		f, err := openLogFile(path)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString(line)
		f.Close()
	}
	if b, _ := os.ReadFile(path); string(b) != "one\ntwo\n" {
		t.Fatalf("log = %q", b)
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte{'x'}, logMaxBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := openLogFile(path)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("fresh\n")
	f.Close()
	if b, _ := os.ReadFile(path); string(b) != "fresh\n" {
		t.Fatalf("log after rotation = %q", b)
	}
	if fi, err := os.Stat(path + ".1"); err != nil || fi.Size() != logMaxBytes+1 {
		t.Fatalf("rotated log: %v", err)
	}
}
