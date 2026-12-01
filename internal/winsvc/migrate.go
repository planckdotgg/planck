package winsvc

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// HostFiles are the host's identity and pairings, which a service install
// carries over from the user's config directory so paired clients keep
// trusting it.
var HostFiles = []string{"host.json", "host-cert.pem", "host-key.pem", "paired-clients.json"}

// Migration is what MigrateConfig did with each of HostFiles.
type Migration struct {
	Copied, Kept, Missing []string
}

// MigrateConfig copies HostFiles from from to to, creating to with access
// for LocalSystem and Administrators only (Windows), as it holds the
// host's private key. A file to already has is kept, never overwritten,
// and from is left as it was, so the user's own host still works if the
// service is removed. A copied host.json whose certificate and key paths
// point into from points into to instead.
func MigrateConfig(from, to string) (Migration, error) {
	var m Migration
	if err := os.MkdirAll(to, 0o700); err != nil {
		return m, err
	}
	if err := lockConfigDir(to); err != nil {
		return m, fmt.Errorf("restrict %s: %w", to, err)
	}
	for _, name := range HostFiles {
		src, dst := filepath.Join(from, name), filepath.Join(to, name)
		data, err := os.ReadFile(src)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			m.Missing = append(m.Missing, name)
			continue
		case err != nil:
			return m, err
		}
		if name == "host.json" {
			if data, err = movePaths(data, from, to); err != nil {
				return m, fmt.Errorf("%s: %w", src, err)
			}
		}
		switch err := writeNew(dst, data); {
		case errors.Is(err, fs.ErrExist):
			m.Kept = append(m.Kept, name)
		case err != nil:
			return m, err
		default:
			m.Copied = append(m.Copied, name)
		}
	}
	return m, nil
}

// lockConfigDir is lockDir; tests that run unelevated swap it out, as the
// lock would shut them out of their own directory.
var lockConfigDir = lockDir

// writeNew writes data to a file that must not exist yet.
func writeNew(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, bytes.NewReader(data)); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(path)
		return err
	}
	return nil
}

// movePaths points host.json's certPath and keyPath at to where they name
// a file directly in from; any other field is kept as it is.
func movePaths(data []byte, from, to string) ([]byte, error) {
	var cfg map[string]json.RawMessage
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	changed := false
	for _, k := range []string{"certPath", "keyPath"} {
		raw, ok := cfg[k]
		if !ok {
			continue
		}
		var p string
		if json.Unmarshal(raw, &p) != nil || !sameDir(filepath.Dir(p), from) {
			continue
		}
		cfg[k], _ = json.Marshal(filepath.Join(to, filepath.Base(p)))
		changed = true
	}
	if !changed {
		return data, nil
	}
	return json.MarshalIndent(cfg, "", "  ")
}

func sameDir(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if filepath.Separator == '\\' {
		return strings.EqualFold(a, b)
	}
	return a == b
}
