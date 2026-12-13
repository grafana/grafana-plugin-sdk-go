package ofrep

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{t: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func TestCache(t *testing.T) {
	key := cacheKey{flag: "flag", endpoint: "http://host", namespace: "stacks-1"}

	t.Run("a missing key asks for a refresh and reads false", func(t *testing.T) {
		c := newCache(newFakeClock().Now)
		value, refresh := c.lookup(key)
		require.False(t, value)
		require.True(t, refresh)
	})

	t.Run("only one caller is asked to refresh", func(t *testing.T) {
		c := newCache(newFakeClock().Now)
		_, first := c.lookup(key)
		_, second := c.lookup(key)
		require.True(t, first)
		require.False(t, second)
	})

	t.Run("a fresh entry is served without a refresh", func(t *testing.T) {
		clock := newFakeClock()
		c := newCache(clock.Now)
		c.lookup(key)
		c.store(key, true, time.Minute)

		clock.Advance(time.Minute - time.Nanosecond)
		value, refresh := c.lookup(key)
		require.True(t, value)
		require.False(t, refresh)
	})

	t.Run("an expired entry is served once more and refreshed once", func(t *testing.T) {
		clock := newFakeClock()
		c := newCache(clock.Now)
		c.lookup(key)
		c.store(key, true, time.Minute)

		clock.Advance(time.Minute)
		value, refresh := c.lookup(key)
		require.True(t, value)
		require.True(t, refresh)

		value, refresh = c.lookup(key)
		require.True(t, value)
		require.False(t, refresh)

		c.store(key, false, time.Minute)
		value, refresh = c.lookup(key)
		require.False(t, value)
		require.False(t, refresh)
	})

	t.Run("keys do not share entries", func(t *testing.T) {
		c := newCache(newFakeClock().Now)
		c.lookup(key)
		c.store(key, true, time.Minute)

		for _, other := range []cacheKey{
			{flag: "other", endpoint: key.endpoint, namespace: key.namespace},
			{flag: key.flag, endpoint: "http://other", namespace: key.namespace},
			{flag: key.flag, endpoint: key.endpoint, namespace: "stacks-2"},
		} {
			value, refresh := c.lookup(other)
			require.False(t, value, other)
			require.True(t, refresh, other)
		}
	})

	t.Run("concurrent lookups elect a single refresher", func(t *testing.T) {
		c := newCache(newFakeClock().Now)
		var refreshers atomic.Int32
		var wg sync.WaitGroup
		for range 100 {
			wg.Go(func() {
				if _, refresh := c.lookup(key); refresh {
					refreshers.Add(1)
				}
			})
		}
		wg.Wait()
		require.Equal(t, int32(1), refreshers.Load())
	})
}
