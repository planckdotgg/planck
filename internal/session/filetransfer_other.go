//go:build !windows && !darwin

package session

import "os"

func markDownload(*os.Root, string, *os.File) {}
