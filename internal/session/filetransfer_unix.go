//go:build !windows

package session

import (
	"os"
	"path/filepath"
)

func isLink(info os.FileInfo) bool { return info.Mode()&os.ModeSymlink != 0 }

func withDestination(dir string, fn func(string) error) error {
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		dir = filepath.Join(home, fileDestination)
		if !filepath.IsAbs(home) {
			return errInvalidFile
		}

	}
	return fn(dir)
}

func unsupportedLink(error) bool { return false }
