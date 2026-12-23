package session

import (
	"os"
	"path/filepath"
	"testing"
)

func TestActiveTrustReadFailure(t *testing.T) {
	dir := t.TempDir()
	p, err := loadPairings(filepath.Join(dir, PairedClientsFile))
	if err != nil {
		t.Fatal(err)
	}
	fp := [32]byte{1}
	if err := p.add(fp, PairedClient{Method: "pin"}); err != nil {
		t.Fatal(err)
	}
	logged := false
	h := Host{pairs: p, logf: func(string, ...any) { logged = true }}
	if !h.activeTrusted(fp) {
		t.Fatal("valid peer lost")
	}
	file := p.path
	p.path = dir
	if !h.activeTrusted(fp) || !logged {
		t.Fatal("read error must log and keep session")
	}
	if _, ok := p.lookup(fp); ok {
		t.Fatal("admitted new connection on read error")
	}
	p.path = file
	if err := os.WriteFile(file, []byte(`{"clients":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if h.activeTrusted(fp) {
		t.Fatal("removed peer retained")
	}
}
