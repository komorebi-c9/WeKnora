package cache

import (
	"testing"
	"time"
)

func TestTTLGetSetDelete(t *testing.T) {
	c := NewTTL[string](time.Minute)
	if _, ok := c.Get("missing"); ok {
		t.Fatal("missing key must not be returned")
	}

	c.Set("answer", "42")
	if got, ok := c.Get("answer"); !ok || got != "42" {
		t.Fatalf("Get(answer) = %q, %v; want 42, true", got, ok)
	}
	if n := c.Len(); n != 1 {
		t.Fatalf("Len() = %d, want 1", n)
	}

	c.Delete("answer")
	if _, ok := c.Get("answer"); ok {
		t.Fatal("deleted key must not be returned")
	}
	if n := c.Len(); n != 0 {
		t.Fatalf("Len() = %d, want 0", n)
	}
}

func TestTTLExpires(t *testing.T) {
	now := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	c := NewTTL[string](time.Minute, WithClock(func() time.Time { return now }))
	c.Set("key", "value")

	now = now.Add(time.Minute - time.Nanosecond)
	if got, ok := c.Get("key"); !ok || got != "value" {
		t.Fatalf("Get(key) before expiry = %q, %v; want value, true", got, ok)
	}

	now = now.Add(time.Nanosecond)
	if _, ok := c.Get("key"); ok {
		t.Fatal("expired key must not be returned")
	}
	if n := c.Len(); n != 0 {
		t.Fatalf("Len() = %d, want 0", n)
	}
}

func TestTTLMaxEntries(t *testing.T) {
	c := NewTTL[int](time.Minute, WithMaxEntries(2))
	c.Set("a", 1)
	c.Set("b", 2)

	c.Set("a", 3)
	if got, ok := c.Get("a"); !ok || got != 3 {
		t.Fatalf("Get(a) = %d, %v; want 3, true", got, ok)
	}
	if got, ok := c.Get("b"); !ok || got != 2 {
		t.Fatalf("overwriting a must not evict b: Get(b) = %d, %v", got, ok)
	}

	c.Set("c", 3)
	if n := c.Len(); n != 2 {
		t.Fatalf("Len() = %d, want 2", n)
	}
	found := 0
	for _, key := range []string{"a", "b", "c"} {
		if _, ok := c.Get(key); ok {
			found++
		}
	}
	if found != 2 {
		t.Fatalf("found %d live keys, want 2", found)
	}
}

func TestTTLZeroValueNeverExpires(t *testing.T) {
	var c TTL[string]
	if _, ok := c.Get("key"); ok {
		t.Fatal("zero-value cache must start empty")
	}

	c.Set("key", "value")
	if got, ok := c.Get("key"); !ok || got != "value" {
		t.Fatalf("Get(key) = %q, %v; want value, true", got, ok)
	}
}
