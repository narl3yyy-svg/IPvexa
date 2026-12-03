package api

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A viewer that stops reading without closing the connection must not hold the
// handler (and with it an ffmpeg process and queued video) for ever.
func TestStreamOutDropsStalledViewer(t *testing.T) {
	old := streamWriteTimeout
	streamWriteTimeout = 300 * time.Millisecond
	defer func() { streamWriteTimeout = old }()

	ended := make(chan error, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		out := newStreamOut(w)
		defer out.Done()
		chunk := make([]byte, 64*1024)
		for {
			if _, err := out.Write(chunk); err != nil {
				ended <- err
				return
			}
		}
	}))
	defer srv.Close()

	c, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.(*net.TCPConn).SetReadBuffer(4096)
	fmt.Fprintf(c, "GET / HTTP/1.1\r\nHost: x\r\n\r\n")
	// Never read.
	select {
	case err := <-ended:
		t.Logf("handler ended: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("handler is still writing to a viewer that stopped reading")
	}
}
