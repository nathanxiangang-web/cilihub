package filmcatalog

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Only public, already validated redirects are cached. The source changes
// whenever an administrator replaces the OpenList connection.
type linkKey struct {
	src            source
	file           int64
	path, host, ua string
}
type preparedLink struct {
	ready chan struct{}
	until time.Time
	url   string
	err   error
}
type videoLinks struct {
	mu      sync.Mutex
	entries map[linkKey]*preparedLink
}

func (k linkKey) fetch(ctx context.Context) (string, error) {
	item, err := k.src.link(ctx, k.path, k.ua)
	if err != nil {
		return "", err
	}
	u, err := directURL(k.host, item)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

// A click can arrive while a HEAD preparation is still in flight.
func (c *videoLinks) resolve(ctx context.Context, k linkKey, fresh bool) (string, error) {
	now := time.Now()
	c.mu.Lock()
	if c.entries == nil {
		c.entries = make(map[linkKey]*preparedLink)
	}
	if v := c.entries[k]; v != nil && !fresh && now.Before(v.until) {
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-v.ready:
			if ctx.Err() == nil && (errors.Is(v.err, context.Canceled) || errors.Is(v.err, context.DeadlineExceeded)) {
				return c.resolve(ctx, k, false)
			}
			return v.url, v.err
		}
	}
	if len(c.entries) >= 128 {
		for id, v := range c.entries {
			if !now.Before(v.until) {
				delete(c.entries, id)
			}
		}
		if len(c.entries) >= 128 {
			delete(c.entries, k)
			c.mu.Unlock()
			return k.fetch(ctx)
		}
	}
	v := &preparedLink{ready: make(chan struct{}), until: now.Add(30 * time.Second)}
	c.entries[k] = v
	c.mu.Unlock()
	v.url, v.err = k.fetch(ctx)
	c.mu.Lock()
	if v.err != nil && c.entries[k] == v {
		delete(c.entries, k)
	}
	close(v.ready)
	c.mu.Unlock()
	return v.url, v.err
}
