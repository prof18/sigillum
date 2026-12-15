package lockfile

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestWithMakesConcurrentCallersWait(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.lock")
	const callers = 8
	var inside, overlaps, ran atomic.Int32
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range callers {
		wg.Go(func() {
			<-start
			err := With(path, func() error {
				if inside.Add(1) > 1 {
					overlaps.Add(1)
				}
				// Stay inside long enough for the other callers to arrive.
				time.Sleep(10 * time.Millisecond)
				inside.Add(-1)
				ran.Add(1)
				return nil
			})
			if err != nil {
				t.Errorf("With: %v", err)
			}
		})
	}
	close(start)
	wg.Wait()
	if n := overlaps.Load(); n != 0 {
		t.Errorf("%d callers entered while another held the lock", n)
	}
	if n := ran.Load(); n != callers {
		t.Errorf("%d of %d callers ran", n, callers)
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
