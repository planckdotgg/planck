//go:build darwin || linux || windows

package audio

import (
	"testing"

	"github.com/ebitengine/oto/v3"
)

func TestRetryOtoContext(t *testing.T) {
	var cache otoCache
	calls := 0
	create := func() (*oto.Context, error) {
		calls++
		if calls == 1 {
			return nil, ErrClosed
		}
		return new(oto.Context), nil
	}
	if _, err := cache.get(create); err == nil {
		t.Fatal("missing context error")
	}
	ctx, err := cache.get(create)
	if err != nil || ctx == nil || calls != 2 {
		t.Fatal("failed to retry", err, calls)
	}
	if cached, _ := cache.get(create); cached != ctx {
		t.Fatal("healthy context replaced")
	}
	cache.invalidate(ctx)
	next, _ := cache.get(create)
	cache.invalidate(ctx)
	if cached, _ := cache.get(create); next == nil || next == ctx || cached != next {
		t.Fatal("stale player invalidated new output")
	}
}
