package main

import (
	"slices"
	"testing"
)

func TestClipBeforeWarp(t *testing.T) {
	var calls []string
	clip := func(r *winRect) bool {
		if r == nil {
			calls = append(calls, "unclip")
		} else {
			calls = append(calls, "clip")
		}
		return true
	}
	warp := func(spot) { calls = append(calls, "warp") }
	at := spot{x: 10, y: 10, set: true}
	r := winRect{0, 0, 100, 100}
	clipAndWarp(&r, at, clip, warp)
	clipAndWarp(nil, at, clip, warp)
	clipAndWarp(&r, spot{}, clip, warp)
	if clipAndWarp(&r, at, func(*winRect) bool { return false }, warp) {
		t.Fatal("failed clip accepted")
	}
	if !slices.Equal(calls, []string{"clip", "warp", "unclip", "warp", "clip"}) {
		t.Fatal(calls)
	}
}
