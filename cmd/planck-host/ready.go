package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// readyFile is in the config directory while planck-host run's listener
// serves, and holds the process's PID. The Windows installer waits for it
// before it retires the old way of starting the host.
const readyFile = "host.ready"

type readyMarker struct {
	path string
	pid  int
}

// clearReady removes a marker left by an earlier run that did not shut
// down cleanly, so the marker never stands for a host that has not bound.
func clearReady(dir string) (readyMarker, error) {
	r := readyMarker{path: filepath.Join(dir, readyFile), pid: os.Getpid()}
	if err := os.Remove(r.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return r, err
	}
	return r, nil
}

// set writes the marker whole, so a reader never sees half a PID.
func (r readyMarker) set() error {
	tmp := r.path + ".tmp"
	if err := os.WriteFile(tmp, []byte(strconv.Itoa(r.pid)+"\n"), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, r.path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// clear removes the marker if it is still this process's.
func (r readyMarker) clear() {
	b, err := os.ReadFile(r.path)
	if err == nil && strings.TrimSpace(string(b)) == strconv.Itoa(r.pid) {
		os.Remove(r.path)
	}
}
