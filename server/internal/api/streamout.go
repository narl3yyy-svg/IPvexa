package api

import (
	"errors"
	"net/http"
	"time"
)

// streamWriteTimeout is how long one write to a streaming viewer may take. A viewer
// that stops reading without closing the connection (a phone that lost Wi-Fi, a
// frozen browser tab) would otherwise hold its handler, its ffmpeg process and its
// queued video until the operating system gives up on the connection, which can
// take a quarter of an hour.
var streamWriteTimeout = 20 * time.Second // a variable for tests

// streamOut writes a long response (live video, playback, event feeds) with a
// deadline on every write, and flushes each write to the viewer.
type streamOut struct {
	w  http.ResponseWriter
	rc *http.ResponseController
}

func newStreamOut(w http.ResponseWriter) *streamOut {
	return &streamOut{w: w, rc: http.NewResponseController(w)}
}

// Write sends p to the viewer at once. It fails if the viewer hasn't taken it
// within streamWriteTimeout.
func (s *streamOut) Write(p []byte) (int, error) {
	s.rc.SetWriteDeadline(time.Now().Add(streamWriteTimeout))
	n, err := s.w.Write(p)
	if err == nil {
		if ferr := s.rc.Flush(); ferr != nil && !errors.Is(ferr, http.ErrNotSupported) {
			err = ferr
		}
	}
	return n, err
}

// Done lifts the deadline, so a connection reused for another request isn't
// cut off by it.
func (s *streamOut) Done() { s.rc.SetWriteDeadline(time.Time{}) }
