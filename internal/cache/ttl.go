// Package cache provides small in-process caches shared across WeKnora modules.
package cache

import (
	"sync"
	"time"
)

// TTL is a concurrency-safe in-memory cache with a fixed entry lifetime.
// A non-positive TTL disables expiration; MaxEntries <= 0 means unlimited.
// The zero value is usable and behaves like NewTTL(0).
type TTL[V any] struct {
	mu         sync.Mutex
	ttl        time.Duration
	maxEntries int
	now        func() time.Time
	entries    map[string]ttlEntry[V]
}

type ttlEntry[V any] struct {
	value     V
	expiresAt time.Time
}

// Option customizes a TTL cache.
type Option func(*options)

type options struct {
	maxEntries int
	now        func() time.Time
}

// WithMaxEntries bounds the cache so an unbounded stream of unique keys cannot
// grow memory without limit. When full, expired entries are dropped first; if
// that is not enough, one arbitrary entry is evicted.
func WithMaxEntries(maxEntries int) Option {
	return func(o *options) {
		o.maxEntries = maxEntries
	}
}

// WithClock replaces time.Now, mainly for deterministic expiration tests.
func WithClock(now func() time.Time) Option {
	return func(o *options) {
		if now != nil {
			o.now = now
		}
	}
}

// NewTTL creates an empty TTL cache. A non-positive ttl means entries never
// expire.
func NewTTL[V any](ttl time.Duration, opts ...Option) *TTL[V] {
	o := options{now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	return &TTL[V]{
		ttl:        ttl,
		maxEntries: o.maxEntries,
		now:        o.now,
		entries:    make(map[string]ttlEntry[V]),
	}
}

// Get returns the value stored for key. Expired entries are removed on access.
func (c *TTL[V]) Get(key string) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	entry, ok := c.entries[key]
	if !ok {
		var zero V
		return zero, false
	}
	if c.expired(entry, c.now()) {
		delete(c.entries, key)
		var zero V
		return zero, false
	}
	return entry.value, true
}

// Set stores value under key, replacing any previous entry.
func (c *TTL[V]) Set(key string, value V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	now := c.now()
	c.pruneExpiredLocked(now)
	if c.maxEntries > 0 && len(c.entries) >= c.maxEntries {
		if _, exists := c.entries[key]; !exists {
			for k := range c.entries {
				delete(c.entries, k)
				break
			}
		}
	}

	entry := ttlEntry[V]{value: value}
	if c.ttl > 0 {
		entry.expiresAt = now.Add(c.ttl)
	}
	c.entries[key] = entry
}

// Delete removes key from the cache.
func (c *TTL[V]) Delete(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	delete(c.entries, key)
}

// Clear removes all entries from the cache.
func (c *TTL[V]) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	c.entries = make(map[string]ttlEntry[V])
}

// Len returns the number of live entries. Expired entries are not counted.
func (c *TTL[V]) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	c.pruneExpiredLocked(c.now())
	return len(c.entries)
}

func (c *TTL[V]) initLocked() {
	if c.entries == nil {
		c.entries = make(map[string]ttlEntry[V])
	}
	if c.now == nil {
		c.now = time.Now
	}
}

func (c *TTL[V]) expired(entry ttlEntry[V], now time.Time) bool {
	return !entry.expiresAt.IsZero() && !now.Before(entry.expiresAt)
}

func (c *TTL[V]) pruneExpiredLocked(now time.Time) {
	for key, entry := range c.entries {
		if c.expired(entry, now) {
			delete(c.entries, key)
		}
	}
}
