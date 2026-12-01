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
	"slices"
	"strings"
)

// HostFiles are the host's identity and pairings, which a service install
// carries over from the user's config directory so paired clients keep
// trusting it. The certificate and key go by these names unless host.json
// names others.
var HostFiles = []string{"host.json", "host-cert.pem", "host-key.pem", "paired-clients.json"}

// Migration is what MigrateConfig did with each host file.
type Migration struct {
	Copied, Kept, Missing []string
}

type hostFile struct {
	name string
	data []byte
	// needed files must exist: host.json points at them.
	needed bool
	found  bool
}

// MigrateConfig copies the host files from from to to, creating to with
// access for LocalSystem and Administrators only (Windows), as it holds
// the host's private key. A file to already has is kept, never
// overwritten, and from is left as it was, so the user's own host still
// works if the service is removed. A copied host.json whose certificate
// and key paths point into from points into to instead; the files it
// names are read before anything is written, and a missing one fails the
// migration with to untouched. host.json is written last, so it never
// names a file that is not there yet.
func MigrateConfig(from, to string) (Migration, error) {
	var m Migration
	files, err := readHostFiles(from, to)
	if err != nil {
		return m, err
	}
	if err := os.MkdirAll(to, 0o700); err != nil {
		return m, err
	}
	if err := lockConfigDir(to); err != nil {
		return m, fmt.Errorf("restrict %s: %w", to, err)
	}
	kept := map[string]bool{}
	for _, f := range slices.Concat(files[1:], files[:1]) {
		if !f.found {
			continue
		}
		switch err := writeNew(filepath.Join(to, f.name), f.data); {
		case errors.Is(err, fs.ErrExist):
			kept[f.name] = true
		case err != nil:
			return m, err
		}
	}
	for _, f := range files {
		switch {
		case !f.found:
			m.Missing = append(m.Missing, f.name)
		case kept[f.name]:
			m.Kept = append(m.Kept, f.name)
		default:
			m.Copied = append(m.Copied, f.name)
		}
	}
	return m, nil
}

// readHostFiles reads every host file in from: host.json (rewritten for
// to) first, then the identity files it names, then the pairings.
func readHostFiles(from, to string) ([]hostFile, error) {
	read := func(f *hostFile) error {
		data, err := os.ReadFile(filepath.Join(from, f.name))
		switch {
		case errors.Is(err, fs.ErrNotExist) && f.needed:
			return fmt.Errorf("%s names %s, which is missing", filepath.Join(from, "host.json"), filepath.Join(from, f.name))
		case errors.Is(err, fs.ErrNotExist):
			return nil
		case err != nil:
			return err
		}
		f.data, f.found = data, true
		return nil
	}
	cfg := hostFile{name: "host.json"}
	if err := read(&cfg); err != nil {
		return nil, err
	}
	files := []hostFile{cfg, {name: HostFiles[1]}, {name: HostFiles[2]}, {name: HostFiles[3]}}
	if cfg.found {
		data, names, err := movePaths(cfg.data, from, to)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Join(from, "host.json"), err)
		}
		files[0].data = data
		for i, n := range names {
			if n != "" {
				files[1+i] = hostFile{name: n, needed: true}
			}
		}
	}
	for i := 1; i < len(files); i++ {
		if err := read(&files[i]); err != nil {
			return nil, err
		}
	}
	return files, nil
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
// a file directly in from, and returns those files' names (or "" for a
// path left alone); any other field is kept as it is.
func movePaths(data []byte, from, to string) ([]byte, [2]string, error) {
	var names [2]string
	var cfg map[string]json.RawMessage
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, names, err
	}
	for i, k := range []string{"certPath", "keyPath"} {
		raw, ok := cfg[k]
		if !ok {
			continue
		}
		var p string
		if json.Unmarshal(raw, &p) != nil || p == "" || !sameDir(filepath.Dir(p), from) {
			continue
		}
		names[i] = filepath.Base(p)
		cfg[k], _ = json.Marshal(filepath.Join(to, names[i]))
	}
	if names == [2]string{} {
		return data, names, nil
	}
	out, err := json.MarshalIndent(cfg, "", "  ")
	return out, names, err
}

func sameDir(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if filepath.Separator == '\\' {
		return strings.EqualFold(a, b)
	}
	return a == b
}
