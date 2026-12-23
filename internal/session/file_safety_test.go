package session

import "testing"

func TestFileSafetyBidi(t *testing.T) {
	for _, r := range "\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069\u200e\u200f\u061c" {
		if validFilePath("photo" + string(r) + "gpj.exe") {
			t.Errorf("accepted %U", r)
		}
	}
}
