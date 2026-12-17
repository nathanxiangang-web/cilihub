package filmcatalog

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type countingSource struct {
	testSource
	calls atomic.Int32
	bad   bool
}

func (s *countingSource) link(ctx context.Context, path, ua string) (link, error) {
	s.calls.Add(1)
	val, err := s.testSource.link(ctx, path, ua)
	if s.bad {
		val.URL = "http://example.invalid"
	}
	return val, err
}
func TestPreparedLink(t *testing.T) {
	var c videoLinks
	s := &countingSource{}
	k := linkKey{src: s, path: "/a.mp4", file: 1, ua: "A", host: "cdn.example.org"}
	check := func(k linkKey, fresh bool) {
		t.Helper()
		if _, err := c.resolve(context.Background(), k, fresh); err != nil {
			t.Error(err)
		}
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); check(k, false) }()
	}
	wg.Wait()
	if s.calls.Load() != 1 {
		t.Fatal("duplicate calls", s.calls.Load())
	}
	check(k, true)
	c.entries[k].until = time.Now().Add(-time.Minute)
	check(k, false)
	k.ua = "B"
	check(k, false)
	k.path = "/new.mp4"
	check(k, false)
	if s.calls.Load() != 5 {
		t.Fatal("stale or cross-UA cache", s.calls.Load())
	}
	s.bad = true
	for i := 0; i < 2; i++ {
		if _, err := c.resolve(context.Background(), k, true); err == nil {
			t.Fatal("invalid redirect")
		}
	}
	s.bad = false
	check(k, false)
	if s.calls.Load() != 8 {
		t.Fatal("error cached")
	}
}
