package wire

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func TestFileFrames(t *testing.T) {
	for _, m := range []Message{&FileOffer{1, []FileOfferEntry{{"a/b", 3}}, 3}, &FileDecision{1, true, "Downloads/Planck", ""}, &FileProgress{1, 3, 1, true, ""}, &FileCancel{1, "cancel"}} {
		b, err := AppendMessage(nil, m)
		if err != nil {
			t.Fatal(err)
		}
		got, err := ReadMessage(bytes.NewReader(b))
		if err != nil || !reflect.DeepEqual(m, got) {
			t.Fatal(got, err)
		}
	}
	m := &FileOffer{Files: make([]FileOfferEntry, MaxFiles)}
	for i := range m.Files {
		m.Files[i].Path = strings.Repeat("x", 140)
	}
	if _, err := AppendMessage(nil, m); err != ErrTooLarge {
		t.Fatal(err)
	}
}
