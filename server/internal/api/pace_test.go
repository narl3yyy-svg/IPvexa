package api

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"testing"
	"time"
)

func box(kind string, body ...[]byte) []byte {
	b := make([]byte, 8)
	copy(b[4:], kind)
	for _, x := range body {
		b = append(b, x...)
	}
	binary.BigEndian.PutUint32(b, uint32(len(b)))
	return b
}

func testMoov(timescale uint32) []byte {
	mdhd := make([]byte, 24) // version 0
	binary.BigEndian.PutUint32(mdhd[12:], timescale)
	return box("moov", box("trak", box("mdia", box("mdhd", mdhd))))
}

func testFragment(dts uint64) []byte {
	tfdt := make([]byte, 12) // version 1
	tfdt[0] = 1
	binary.BigEndian.PutUint64(tfdt[4:], dts)
	return append(box("moof", box("traf", box("tfdt", tfdt))), box("mdat", []byte("frame"))...)
}

// timedWriter records when each write happened.
type timedWriter struct {
	start time.Time
	at    []time.Duration
	buf   bytes.Buffer
}

func (w *timedWriter) Write(p []byte) (int, error) {
	w.at = append(w.at, time.Since(w.start))
	return w.buf.Write(p)
}

func TestPaceFMP4(t *testing.T) {
	const ts = 1000
	var src bytes.Buffer
	src.Write(box("ftyp", []byte("isom")))
	src.Write(testMoov(ts))
	// Fragments every half second, from 100 s into the recording: 0 to 4 s.
	for i := 0; i <= 8; i++ {
		src.Write(testFragment(uint64(100*ts + i*ts/2)))
	}
	want := src.Bytes()

	w := &timedWriter{start: time.Now()}
	if err := paceFMP4(context.Background(), w, bytes.NewReader(want), 2); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(w.buf.Bytes(), want) {
		t.Fatal("paced output differs from the input")
	}
	// At 2×, 4 s of video is due over 2 s; the 3 s head start sends up to the
	// fragment at 3 s (1.5 s at 2×) at once.
	last := w.at[len(w.at)-1]
	if last < 400*time.Millisecond || last > 1500*time.Millisecond {
		t.Errorf("last fragment after %v, want about 0.5 s", last)
	}
	// Each fragment is two writes (moof, mdat); the one at 3 s is fifth from the end.
	if early := w.at[len(w.at)-5]; early > 200*time.Millisecond {
		t.Errorf("head start not sent at once: fragment at 3 s came after %v", early)
	}
}

func TestPaceFMP4StopsWithViewer(t *testing.T) {
	var src bytes.Buffer
	src.Write(testMoov(1000))
	src.Write(testFragment(0))
	src.Write(testFragment(60 * 1000)) // a minute later
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := paceFMP4(ctx, io.Discard, &src, 1); err == nil {
		t.Fatal("want an error when the viewer leaves")
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("took %v to stop", d)
	}
}
