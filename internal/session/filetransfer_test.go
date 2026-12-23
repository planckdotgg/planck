package session

import (
	"bytes"
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/planckdotgg/planck/pkg/config"
	"github.com/planckdotgg/planck/pkg/wire"
)

func TestFileSafety(t *testing.T) {
	for _, name := range []string{"", ".", "..", "a/../b", "/a", "a/", "a//b", `a\b`, "a\x00b", "b\t", "C:/bad", `\\server\path`, "x:ads", "a/con", "NUL.txt", "COM1.a", "AUX", "prn", "LPT9", "x./b", "x /b", strings.Repeat("x/", 16) + "y"} {
		if validFilePath(name) {
			t.Errorf("accepted %q", name)
		}
	}
	dir := t.TempDir()
	link := filepath.Join(dir, "link")
	hasSymlink := true
	if err := os.Symlink(t.TempDir(), link); err != nil {
		if runtime.GOOS == "windows" {
			hasSymlink = false
			t.Logf("skipping symlink checks on Windows without symlink privilege: %v", err)
		} else {
			t.Fatal(err)
		}
	}
	if hasSymlink {
		if _, _, err := collectFiles(t.Context(), 1, []string{dir}); err == nil {
			t.Fatal("followed source symlink")
		}
	}
	digest := sha256.Sum256([]byte("abc"))
	body := append([]byte("abc"), digest[:]...)
	save := func(name string, data []byte) error {
		return saveFile(t.Context(), dir, wire.FileHeader{TransferID: 1, DeclaredSize: 3}, name, bytes.NewReader(data), func(uint64) {}, func(link func() error) error { return link() })
	}
	for _, bad := range [][]byte{append(body, 0), body[:3], make([]byte, len(body))} {
		if save("bad", bad) == nil {
			t.Fatal("invalid stream accepted")
		}
	}
	wantCount := 0
	if hasSymlink {
		if save("link/escape", body) == nil {
			t.Fatal("followed destination symlink")
		}
		wantCount = 1
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != wantCount {
		t.Fatal(files, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := save("a.txt", body); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"a.txt": "old", "a (1).txt": "abc"} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(got) != want {
			t.Fatal(string(got), err)
		}
	}
	for _, files := range [][]wire.FileOfferEntry{{{Path: "a", Size: wire.MaxFileBytes + 1}}, {{Path: "a", Size: wire.MaxFileBytes}, {Path: "b", Size: wire.MaxFileBytes}, {Path: "c", Size: 1}}, make([]wire.FileOfferEntry, 501)} {
		m := wire.FileOffer{TransferID: 1, Files: files}
		for _, f := range files {
			m.TotalBytes += f.Size
		}
		if validOffer(&m) {
			t.Fatal("oversize")
		}
	}
}

func TestFileQUIC(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, ".planck-part-44-1")
	if err := os.WriteFile(stale, nil, 0600); err != nil {
		t.Fatal(err)
	}
	h := startHostWith(t, t.TempDir(), "127.0.0.1:0", nil, "off", func(h *Host) { h.cfg.FileTransfer = true; h.cfg.FileTransferDir = dir }).host
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	r := newClient(t, t.TempDir(), h.PIN())
	if err := connect(t, r, h.Addr().String()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "live", func() bool { return h.liveSession() != nil })
	src := t.TempDir()
	folder := filepath.Join(src, "folder")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(src, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"one", "folder/a", "folder/b"} {
		write(p, []byte(p))
	}
	for i, p := range []string{"one", "folder", "cancel", "disconnect"} {
		if i >= 2 {
			write(p, make([]byte, 32<<20))
		}
		updates := make(chan FileStatus, 128)
		id, err := r.client.SendFiles([]string{filepath.Join(src, p)}, func(s FileStatus) { updates <- s })
		if err != nil {
			t.Fatal(err)
		}
		var last FileStatus
		progress := false
		for !last.Done {
			select {
			case last = <-updates:
			case <-time.After(5 * time.Second):
				t.Fatal("timeout")
			}
			if !last.Done && last.Received > 0 && !progress {
				progress = true
				if i == 2 {
					r.client.CancelFileTransfer(id)
				} else if i == 3 {
					r.client.Disconnect()
				}
			}
		}
		if !progress || (i >= 2) != (last.Error != "") {
			t.Fatal(last)
		}
		if i >= 2 {
			waitFor(t, "cleanup", func() bool { files, _ := filepath.Glob(filepath.Join(dir, ".planck-part-*")); return len(files) == 0 })
			if _, err := os.Stat(filepath.Join(dir, p)); !os.IsNotExist(err) {
				t.Fatal("published canceled file")
			}
		}
	}
	for _, p := range []string{"one", "folder/a", "folder/b"} {
		got, err := os.ReadFile(filepath.Join(dir, p))
		if err != nil || string(got) != p {
			t.Fatal(string(got), err)
		}
	}
}

func TestFilesNotNegotiated(t *testing.T) {
	h := startHost(t, t.TempDir(), "127.0.0.1:0", nil, "off").host
	r := newClient(t, t.TempDir(), h.PIN())
	if err := connect(t, r, h.Addr().String()); err != nil {
		t.Fatal(err)
	}
	if r.client.FileRefusal() != filesDisabled {
		t.Fatal("disabled host negotiated transfers")
	}
	if _, err := r.client.SendFiles(nil, nil); err == nil {
		t.Fatal("sent without negotiation")
	}
	if err := r.client.liveSession().SendControl(&wire.FileOffer{}); err == nil {
		t.Fatal("ungated control")
	}
	if err := r.client.liveSession().SendFileStream(context.Background(), wire.FileHeader{}, bytes.NewReader(nil)); err == nil {
		t.Fatal("ungated stream")
	}
}

func TestFileHostPolicy(t *testing.T) {
	dir := t.TempDir()
	cfg := config.DefaultHostConfig(dir)
	if !cfg.FileTransfer {
		t.Fatal("transfers not enabled by default")
	}
	cfg.FileTransfer = false
	if err := config.SaveHostConfig(dir, cfg); err != nil {
		t.Fatal(err)
	}
	options := DefaultHostConfig()
	options.ConfigDir = dir
	h, err := NewHost(options)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Stop()
	if h.cfg.FileTransfer {
		t.Fatal("stored opt-out ignored")
	}
}
