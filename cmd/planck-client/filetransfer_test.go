package main

import (
	mui "github.com/egoist/mygo/ui"
	"github.com/planckdotgg/planck/pkg/input"
	"testing"
)

func TestFileDragOwnership(t *testing.T) {
	clicks, drops := 0, 0
	f := &inputForwarder{send: func(e input.Event) {
		if e.Type == input.TypeMouseButton {
			clicks++
		}
	}}
	f.fileDrag = f.setOverlay
	f.fileDrop = func(paths []string) { drops++ }
	tt := mui.NewTester(f.view, 800, 400)
	p := mui.Point{X: 100, Y: 100}
	if !tt.DragFiles(p) || f.owner(true) != localOverlay {
		t.Fatal("drag not local")
	}
	f.observe(mui.InputEvent{Kind: mui.InputPointerDown, X: 100, Y: 100})
	tt.DragFilesOut()
	if f.owner(true) != gameAbsolute {
		t.Fatal("leave")
	}
	tt.DragFiles(p)
	if !tt.DropFiles(p, "/file") || f.owner(true) != gameAbsolute || drops != 1 || clicks != 0 {
		t.Fatal(f.owner(true), drops, clicks)
	}
}
