package main

import "testing"

func TestTaskHost(t *testing.T) {
	const prefix = `<?xml version="1.0" encoding="UTF-16"?><Task xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task"><Actions><Exec><Arguments>--headless cmd.exe /d /c &quot;C:\My Apps\Planck\run-host.cmd&quot;</Arguments><WorkingDirectory>`
	const suffix = `</WorkingDirectory></Exec></Actions></Task>`
	got, err := taskHost(prefix + `C:\My Apps\Planck` + suffix)
	if err != nil || got != `C:\My Apps\Planck\planck-host.exe` {
		t.Fatalf("got %q: %v", got, err)
	}
	for _, dir := range []string{"", `..\Planck`, `C:\Program Files\Planck`} {
		if _, err := taskHost(prefix + dir + suffix); err == nil {
			t.Errorf("accepted unrelated directory %q", dir)
		}
	}
}
