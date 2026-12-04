package runtime

import (
	"sync"
	"testing"
)

func TestPermitsDoubleReleaseIsNoop(t *testing.T) {
	g, p := NewLimiter(2), NewLimiter(2)
	permits, ok := Acquire(g, p)
	if !ok {
		t.Fatal("acquire failed")
	}
	permits.Release()
	permits.Release()
	permits.Release()
	if g.InFlight() != 0 || p.InFlight() != 0 {
		t.Fatalf("double release corrupted counters: g=%d p=%d", g.InFlight(), p.InFlight())
	}
	// Capacity must still be exactly 2 (a double release must not create phantom capacity).
	a, _ := Acquire(g, p)
	b, _ := Acquire(g, p)
	if _, ok := Acquire(g, p); ok {
		t.Fatal("capacity exceeded after double release")
	}
	a.Release()
	b.Release()
}

func TestAcquireReturnsGlobalWhenProfileFull(t *testing.T) {
	g, p := NewLimiter(3), NewLimiter(1)
	held, ok := Acquire(g, p)
	if !ok {
		t.Fatal("first acquire failed")
	}
	for range 50 {
		if _, ok := Acquire(g, p); ok {
			t.Fatal("profile limit exceeded")
		}
	}
	if g.InFlight() != 1 {
		t.Fatalf("global permit leaked on profile failure: in flight=%d", g.InFlight())
	}
	held.Release()
	if g.InFlight() != 0 || p.InFlight() != 0 {
		t.Fatal("release did not return all permits")
	}
}

func TestLimiterConcurrentNeverExceedsCap(t *testing.T) {
	const cap = 4
	g, p := NewLimiter(cap), NewLimiter(cap)
	var mu sync.Mutex
	cur, peak := 0, 0
	var wg sync.WaitGroup
	for range 64 {
		wg.Go(func() {
			for range 500 {
				permits, ok := Acquire(g, p)
				if !ok {
					continue
				}
				mu.Lock()
				cur++
				peak = max(peak, cur)
				mu.Unlock()
				mu.Lock()
				cur--
				mu.Unlock()
				permits.Release()
			}
		})
	}
	wg.Wait()
	if peak > cap {
		t.Fatalf("observed %d concurrent holders, cap %d", peak, cap)
	}
	if g.InFlight() != 0 || p.InFlight() != 0 {
		t.Fatal("permits leaked")
	}
}
