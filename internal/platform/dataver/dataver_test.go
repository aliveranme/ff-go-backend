package dataver

import (
	"sync"
	"testing"
)

func TestCounterMonotonicAndConcurrent(t *testing.T) {
	c := New(1)
	if got := c.Next(); got != 2 {
		t.Fatalf("first Next() = %d, want 2", got)
	}
	const workers = 50
	seen := make(chan int64, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() { seen <- c.Next() })
	}
	wg.Wait()
	close(seen)
	values := map[int64]struct{}{}
	for value := range seen {
		if _, dup := values[value]; dup {
			t.Fatalf("duplicate dataVer %d", value)
		}
		values[value] = struct{}{}
	}
	if len(values) != workers {
		t.Fatalf("unique values = %d, want %d", len(values), workers)
	}
}
