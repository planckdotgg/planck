package main

type winRect struct{ Left, Top, Right, Bottom int32 }

// SetCursorPos clamps to the current clip, which can be just one pixel.
func clipAndWarp(r *winRect, at spot, clip func(*winRect) bool, warp func(spot)) bool {
	if !clip(r) {
		return false
	}
	if at.set {
		warp(at)
	}
	return true
}
