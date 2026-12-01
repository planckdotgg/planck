//go:build !windows

package winsvc

// lockDir needs nothing off Windows: MkdirAll's 0700 already keeps the
// directory to its owner.
func lockDir(string) error { return nil }
