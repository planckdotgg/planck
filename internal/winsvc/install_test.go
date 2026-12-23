package winsvc

import (
	"os"
	"path/filepath"
	"testing"
)

func TestServiceUpgradeIgnoresUserProfile(t *testing.T) {
	noLock(t)
	from, to := t.TempDir(), t.TempDir()
	writeFiles(t, from, map[string]string{"host.json": "invalid", "paired-clients.json": "other user"})
	writeFiles(t, to, map[string]string{"host.json": "existing"})
	if err := initConfig(from, to); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(to, "host.json")) != "existing" {
		t.Fatal("changed service identity")
	}
	if _, err := os.Stat(filepath.Join(to, "paired-clients.json")); !os.IsNotExist(err) {
		t.Fatal("imported pairings on upgrade")
	}
}
