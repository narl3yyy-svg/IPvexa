package api

import (
	"context"
	"sync"
	"time"
)

// Live snapshots are shared. Each one costs an ffmpeg process that decodes from the
// last keyframe, and they come in bursts: every open web grid asks for every
// camera every few seconds, and a motion event asks for an event thumbnail and a
// phone alert picture at the same moment. Requests for the same camera within
// snapFresh get the same picture, and requests while one is being made wait for it.
const (
	snapFresh   = time.Second
	snapTimeout = 8 * time.Second
	snapForget  = time.Minute
)

type snapKey struct {
	cam    int64
	stream string
}

type snapEntry struct {
	done chan struct{} // closed when img/err are set
	img  []byte
	err  error
	at   time.Time
}

type snapCache struct {
	mu sync.Mutex
	m  map[snapKey]*snapEntry
}

// get returns a fresh picture for key, making one with grab if needed. grab runs
// on its own deadline, so a caller that gives up doesn't spoil it for the others.
func (c *snapCache) get(ctx context.Context, key snapKey, grab func(context.Context) ([]byte, error)) ([]byte, error) {
	c.mu.Lock()
	if c.m == nil {
		c.m = map[snapKey]*snapEntry{}
	}
	e := c.m[key]
	reuse := false
	if e != nil {
		select {
		case <-e.done:
			reuse = e.err == nil && time.Since(e.at) < snapFresh
		default:
			reuse = true // being made right now
		}
	}
	if !reuse {
		now := time.Now()
		for k, old := range c.m { // cameras that are no longer asked for (or deleted)
			select {
			case <-old.done:
				if now.Sub(old.at) > snapForget {
					delete(c.m, k)
				}
			default:
			}
		}
		e = &snapEntry{done: make(chan struct{})}
		c.m[key] = e
		go func() {
			gctx, cancel := context.WithTimeout(context.Background(), snapTimeout)
			defer cancel()
			img, err := grab(gctx)
			c.mu.Lock()
			e.img, e.err, e.at = img, err, time.Now()
			c.mu.Unlock()
			close(e.done)
		}()
	}
	c.mu.Unlock()
	select {
	case <-e.done:
		return e.img, e.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
