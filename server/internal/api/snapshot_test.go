package api

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSnapCacheSharesOneGrab(t *testing.T) {
	var c snapCache
	var grabs atomic.Int32
	release := make(chan struct{})
	grab := func(context.Context) ([]byte, error) {
		grabs.Add(1)
		<-release
		return []byte("jpeg"), nil
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			img, err := c.get(context.Background(), snapKey{1, "sub"}, grab)
			if err != nil || string(img) != "jpeg" {
				t.Errorf("got %q, %v", img, err)
			}
		}()
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	if n := grabs.Load(); n != 1 {
		t.Fatalf("20 requests at once made %d pictures, want 1", n)
	}
	// Still fresh: no new picture.
	c.get(context.Background(), snapKey{1, "sub"}, grab)
	if n := grabs.Load(); n != 1 {
		t.Fatalf("a fresh picture was made again (%d grabs)", n)
	}
	// Another camera or stream gets its own.
	c.get(context.Background(), snapKey{1, "main"}, grab)
	if n := grabs.Load(); n != 2 {
		t.Fatalf("another stream should make its own picture (%d grabs)", n)
	}
}

func TestSnapCacheRetriesErrorsAndHonoursCallerContext(t *testing.T) {
	var c snapCache
	var grabs atomic.Int32
	fail := func(context.Context) ([]byte, error) { grabs.Add(1); return nil, errors.New("no frame") }
	if _, err := c.get(context.Background(), snapKey{2, "sub"}, fail); err == nil {
		t.Fatal("want the error")
	}
	c.get(context.Background(), snapKey{2, "sub"}, fail)
	if n := grabs.Load(); n != 2 {
		t.Fatalf("a failed picture must not be reused (%d grabs)", n)
	}

	slow := func(ctx context.Context) ([]byte, error) { <-ctx.Done(); return nil, ctx.Err() }
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := c.get(ctx, snapKey{3, "sub"}, slow); err == nil {
		t.Fatal("want the caller's timeout")
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("caller waited %v, past its own deadline", d)
	}
}
