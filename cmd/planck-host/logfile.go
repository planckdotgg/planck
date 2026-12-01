package main

import (
	"log"
	"os"
	"path/filepath"
)

const logMaxBytes = 16 << 20

// openLogFile opens path for appending, starting it over once it passes
// logMaxBytes (the old one is kept as path.1).
func openLogFile(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if fi, err := os.Stat(path); err == nil && fi.Size() > logMaxBytes {
		_ = os.Rename(path, path+".1")
	}
	return os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
}

// redirectOutput sends stdout, stderr and the log package to path. On
// Windows it also sets the process's standard handles, so a panic lands
// there too.
func redirectOutput(path string) error {
	f, err := openLogFile(path)
	if err != nil {
		return err
	}
	if err := setStdHandles(f); err != nil {
		f.Close()
		return err
	}
	os.Stdout, os.Stderr = f, f
	log.SetOutput(f)
	return nil
}
