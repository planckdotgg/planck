package main

import (
	"os"

	"golang.org/x/sys/windows"
)

func setStdHandles(f *os.File) error {
	h := windows.Handle(f.Fd())
	if err := windows.SetStdHandle(windows.STD_OUTPUT_HANDLE, h); err != nil {
		return err
	}
	return windows.SetStdHandle(windows.STD_ERROR_HANDLE, h)
}
