package winsvc

import (
	"errors"
	"os"
	"path/filepath"
)

// A repair may run as a different administrator. Never merge that user's
// pairings into a machine identity, even when its pairing list is empty.
func initConfig(from, to string) error {
	marker := filepath.Join(to, ".initialized")
	for _, path := range []string{marker, filepath.Join(to, "host.json")} {
		if _, err := os.Stat(path); err == nil {
			return lockConfigDir(to)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if from != "" {
		if _, err := MigrateConfig(from, to); err != nil {
			return err
		}
	}
	return writeNew(marker, nil)
}
