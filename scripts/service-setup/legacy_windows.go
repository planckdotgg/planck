package main

import (
	"encoding/binary"
	"encoding/xml"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func legacyHost(sys string) (string, error) {
	data, err := exec.Command(filepath.Join(sys, "schtasks.exe"), "/Query", "/TN", `\Planck Host`, "/XML").Output()
	if err != nil {
		return "", err
	}
	if len(data) >= 2 && (data[1] == 0 || data[0] == 0xff) {
		units := make([]uint16, len(data)/2)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(data[i*2:])
		}
		data = []byte(windows.UTF16ToString(units))
	}
	return taskHost(string(data))
}

func taskHost(text string) (string, error) {
	var task struct {
		Dir  string `xml:"Actions>Exec>WorkingDirectory"`
		Args string `xml:"Actions>Exec>Arguments"`
	}
	// Strip schtasks' UTF-16 declaration after decoding.
	i := strings.Index(text, "<Task")
	if i < 0 || xml.Unmarshal([]byte(text[i:]), &task) != nil || !filepath.IsAbs(task.Dir) || !strings.Contains(strings.ToLower(task.Args), strings.ToLower(`"`+filepath.Join(task.Dir, "run-host.cmd")+`"`)) {
		return "", errors.New("unrecognized Planck Host task")
	}
	return filepath.Join(task.Dir, "planck-host.exe"), nil
}

func stopLegacyHost(path string) error {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snap)
	var p windows.ProcessEntry32
	p.Size = uint32(unsafe.Sizeof(p))
	for err = windows.Process32First(snap, &p); err == nil; err = windows.Process32Next(snap, &p) {
		if !strings.EqualFold(windows.UTF16ToString(p.ExeFile[:]), filepath.Base(path)) {
			continue
		}
		h, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, p.ProcessID)
		if e != nil {
			continue
		}
		defer windows.CloseHandle(h)
		buf := make([]uint16, 32768)
		n := uint32(len(buf))
		if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) != nil || !strings.EqualFold(windows.UTF16ToString(buf[:n]), path) {
			continue
		}
		if e := windows.TerminateProcess(h, 0); e != nil && !errors.Is(e, windows.ERROR_ACCESS_DENIED) {
			return e
		}
		if result, e := windows.WaitForSingleObject(h, 5000); e != nil || result != windows.WAIT_OBJECT_0 {
			return errors.New("legacy host did not stop")
		}
	}
	if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil
	}
	return err
}
