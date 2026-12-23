package wire

import (
	"bytes"
	"reflect"
	"testing"
)

func TestInputStateMessage(t *testing.T) {
	m := &InputState{Seq: 123, Keys: []uint16{4, 0xe1}, Buttons: 6, Detached: 0x8000}
	var buf bytes.Buffer
	if err := WriteMessage(&buf, m); err != nil {
		t.Fatal(err)
	}
	got, err := ReadMessage(&buf)
	if err != nil || !reflect.DeepEqual(got, m) {
		t.Fatal(got, err)
	}
	for _, bad := range []*InputState{{Keys: []uint16{256}}, {Keys: []uint16{1, 1}}, {Buttons: 1}} {
		buf.Reset()
		if err := WriteMessage(&buf, bad); err == nil {
			if _, err = ReadMessage(&buf); err == nil {
				t.Fatal("invalid snapshot accepted", bad)
			}
		}
	}
}
