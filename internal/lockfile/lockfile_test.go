package lockfile

import (
	"path/filepath"
	"sync"
	"testing"
)

func TestWithSerialises(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x", "a.lock")
	var mu sync.Mutex
	inside, maxInside := 0, 0
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = With(path, func() error {
				mu.Lock()
				inside++
				maxInside = max(maxInside, inside)
				mu.Unlock()
				mu.Lock()
				inside--
				mu.Unlock()
				return nil
			})
		}()
	}
	wg.Wait()
	if maxInside != 1 {
		t.Fatalf("max holders = %d", maxInside)
	}
}
