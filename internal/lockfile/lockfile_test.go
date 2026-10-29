package lockfile

import (
	"os"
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

func TestTry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.lock")
	ran, err := Try(path, func() error { return nil })
	if !ran || err != nil {
		t.Fatalf("missing file: ran=%v err=%v", ran, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("Try created %s", path)
	}
	err = With(path, func() error {
		ran, err := Try(path, func() error { t.Fatal("ran while held"); return nil })
		if ran || err != nil {
			t.Fatalf("held: ran=%v err=%v", ran, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if ran, err := Try(path, func() error { return nil }); !ran || err != nil {
		t.Fatalf("released: ran=%v err=%v", ran, err)
	}
}
