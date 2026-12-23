package clipboard

import (
	"context"
	"github.com/ebitengine/purego/objc"
	"testing"
	"time"
)

func TestWatchDelayedPasteboardData(t *testing.T) {
	p := newTestBoard(t)
	ch := make(chan Item, 4)
	if err := p.Watch(context.Background(), func(it Item) { ch <- it }); err != nil {
		t.Fatal(err)
	}
	withPool(func() {
		pb := p.pb()
		pb.Send(sel("clearContents"))
		types := class("NSArray").Send(sel("arrayWithObject:"), nsString(typeText))
		pb.Send(sel("declareTypes:owner:"), types, objc.ID(0))
	})
	time.Sleep(2 * pollInterval)
	withPool(func() { p.pb().Send(sel("setString:forType:"), nsString("delayed"), nsString(typeText)) })
	select {
	case it := <-ch:
		if string(it.Data) != "delayed" {
			t.Fatalf("got %q", it.Data)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missed delayed content")
	}
}
