package api

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"time"
)

// paceHeadStart is how much recorded video (at any speed) a browser gets at once before the
// rest comes at playing speed. A browser shows nothing until it has about a
// second and a half buffered, so video sent at exactly real time took that long
// to appear after every click on the timeline.
const paceHeadStart = 3 * time.Second

// paceFMP4 copies fragmented MP4 from src to dst at speed× real time, after a
// head start. Each fragment is sent when its time comes, by the decode time in
// its moof box. (ffmpeg's -readrate can do the pacing but not the head start:
// -readrate_initial_burst has no effect in current ffmpeg.)
func paceFMP4(ctx context.Context, dst io.Writer, src io.Reader, speed float64) error {
	var (
		timescale uint32 = 90000
		first     uint64
		started   time.Time
		haveFirst bool
		hdr       [16]byte
		buf       []byte
	)
	for {
		if _, err := io.ReadFull(src, hdr[:8]); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		size := uint64(binary.BigEndian.Uint32(hdr[:4]))
		kind := string(hdr[4:8])
		head := 8
		switch size {
		case 0: // to the end of the stream
			if _, err := dst.Write(hdr[:8]); err != nil {
				return err
			}
			_, err := io.Copy(dst, src)
			return err
		case 1: // 64-bit size follows
			if _, err := io.ReadFull(src, hdr[8:16]); err != nil {
				return err
			}
			size = binary.BigEndian.Uint64(hdr[8:16])
			head = 16
		}
		if size < uint64(head) || size > 1<<30 {
			return errors.New("bad MP4 box size")
		}
		if cap(buf) < int(size) {
			buf = make([]byte, size)
		}
		buf = buf[:size]
		copy(buf, hdr[:head])
		if _, err := io.ReadFull(src, buf[head:]); err != nil {
			return err
		}
		body := buf[head:]
		switch kind {
		case "moov":
			if ts, ok := findTimescale(body); ok {
				timescale = ts
			}
		case "moof":
			if dts, ok := findDecodeTime(body); ok {
				if !haveFirst {
					first, started, haveFirst = dts, time.Now(), true
				}
				// Due when the video before it has played, less the head start.
				ahead := float64(dts-first)/float64(timescale) - paceHeadStart.Seconds()
				if wait := time.Until(started.Add(time.Duration(ahead / speed * float64(time.Second)))); wait > 0 {
					t := time.NewTimer(wait)
					select {
					case <-ctx.Done():
						t.Stop()
						return ctx.Err()
					case <-t.C:
					}
				}
			}
		}
		if _, err := dst.Write(buf); err != nil {
			return err
		}
	}
}

// eachBox calls fn with the body of each box directly inside b.
func eachBox(b []byte, fn func(kind string, body []byte) bool) {
	for len(b) >= 8 {
		size := uint64(binary.BigEndian.Uint32(b))
		head := uint64(8)
		if size == 1 && len(b) >= 16 {
			size, head = binary.BigEndian.Uint64(b[8:]), 16
		} else if size == 0 {
			size = uint64(len(b))
		}
		if size < head || size > uint64(len(b)) {
			return
		}
		if !fn(string(b[4:8]), b[head:size]) {
			return
		}
		b = b[size:]
	}
}

// findTimescale reads the video track's timescale: moov/trak/mdia/mdhd.
func findTimescale(moov []byte) (ts uint32, ok bool) {
	eachBox(moov, func(k string, trak []byte) bool {
		if k != "trak" {
			return true
		}
		eachBox(trak, func(k string, mdia []byte) bool {
			if k != "mdia" {
				return true
			}
			eachBox(mdia, func(k string, mdhd []byte) bool {
				if k != "mdhd" || len(mdhd) < 4 {
					return true
				}
				off := 12 // version 0: flags, creation, modification
				if mdhd[0] == 1 {
					off = 20
				}
				if len(mdhd) >= off+4 {
					ts, ok = binary.BigEndian.Uint32(mdhd[off:]), true
				}
				return false
			})
			return !ok
		})
		return !ok
	})
	return ts, ok && ts > 0
}

// findDecodeTime reads a fragment's start: moof/traf/tfdt.
func findDecodeTime(moof []byte) (dts uint64, ok bool) {
	eachBox(moof, func(k string, traf []byte) bool {
		if k != "traf" {
			return true
		}
		eachBox(traf, func(k string, tfdt []byte) bool {
			if k != "tfdt" || len(tfdt) < 8 {
				return true
			}
			if tfdt[0] == 1 && len(tfdt) >= 12 {
				dts = binary.BigEndian.Uint64(tfdt[4:])
			} else {
				dts = uint64(binary.BigEndian.Uint32(tfdt[4:]))
			}
			ok = true
			return false
		})
		return !ok
	})
	return dts, ok
}
