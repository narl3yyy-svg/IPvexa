package api

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Browser video for the web/phone view.
//
//	GET /api/cameras/{id}/mjpeg   multipart JPEG: works in every browser in an <img>
//	GET /api/cameras/{id}/fmp4    fragmented MP4 for <video>: full frame rate and
//	                              quality, no re-encoding (H.264 everywhere; H.265
//	                              only where the browser supports it). &h264=1
//	                              converts the video to H.264 for browsers that
//	                              can't play the camera's H.265.
//
// Both take ?t=<ms> for the recording from that moment (sent in real time);
// without it they stream live; &speed=<0.25-16> plays the recording slower or
// faster. mjpeg also takes &w=<width> and &fps=<1-25>.
func (s *Server) mjpeg(w http.ResponseWriter, r *http.Request) {
	width := min(max(queryInt(r, "w", 640), 160), 1920)
	fps := min(max(queryInt(r, "fps", 6), 1), 25)
	// A faster or slower recording (?speed=) keeps the same number of pictures a second.
	s.browserStream(w, r, "sub", []string{"-an", "-sn", "-threads", "1",
		"-vf", fmt.Sprintf("setpts=PTS/%s,fps=%d,scale='min(%d,iw)':-2", fmtSpeed(playSpeed(r)), fps, width),
		"-q:v", "4", "-f", "mpjpeg", "-boundary_tag", "ipvexa", "pipe:1"},
		"multipart/x-mixed-replace;boundary=ipvexa")
}

func (s *Server) fmp4(w http.ResponseWriter, r *http.Request) {
	stream := "main"
	if r.URL.Query().Get("stream") == "sub" {
		stream = "sub"
	}
	id, _ := pathID(r)
	st := s.Cams.Status(id)
	hevc := (stream == "main" && st.Main != nil && st.Main.Codec == "hevc") ||
		(stream == "sub" && st.Sub != nil && st.Sub.Codec == "hevc")
	s.browserStream(w, r, stream, fmp4Args(hevc, r.URL.Query().Get("h264") == "1", playSpeed(r)), "video/mp4")
}

// fmp4Args is ffmpeg's output for browser video. Fragments are cut every
// 100 ms as well as at each keyframe: cut only at keyframes, the browser gets
// nothing until the camera's next keyframe (often 2-8 s away) and then the
// video comes in bursts of a whole keyframe interval, which plays choppily.
func fmp4Args(hevc, toH264 bool, speed float64) []string {
	out := []string{"-map", "0:v:0", "-an", "-sn"}
	switch {
	case toH264:
		// Most browsers outside Apple's can't play H.265: convert it, quickly
		// and with a short keyframe interval so the picture starts at once.
		vf := "scale='min(1920,iw)':-2:flags=fast_bilinear,format=yuv420p"
		if speed > 1 {
			// A fast-forwarded recording needs no more than about 30 pictures a
			// second on screen; converting every frame at 16× can't keep up.
			vf = fmt.Sprintf("fps=%s,", fmtSpeed(max(2, 30/speed))) + vf
		}
		out = append(out, "-vf", vf,
			"-c:v", "libx264", "-preset", "veryfast", "-tune", "zerolatency", "-crf", "23",
			"-g", "30", "-profile:v", "high", "-tag:v", "avc1")
	case hevc:
		out = append(out, "-c:v", "copy", "-tag:v", "hvc1") // browsers want H.265 in MP4 tagged "hvc1"
	default:
		out = append(out, "-c:v", "copy")
	}
	return append(out, "-movflags", "frag_keyframe+empty_moov+default_base_moof",
		"-frag_duration", "100000", "-f", "mp4", "pipe:1")
}

// playSpeed is a recording's ?speed=, from ¼× to 16×.
func playSpeed(r *http.Request) float64 {
	v, err := strconv.ParseFloat(r.URL.Query().Get("speed"), 64)
	if err != nil || math.IsNaN(v) {
		return 1
	}
	return min(max(v, 0.25), 16)
}

func fmtSpeed(v float64) string { return strconv.FormatFloat(v, 'g', 4, 64) }

// browserStream runs ffmpeg on a camera's live hub (or its recording from ?t=)
// with the given output arguments and copies the result to the response.
func (s *Server) browserStream(w http.ResponseWriter, r *http.Request, stream string, out []string, contentType string) {
	id, _ := pathID(r)
	t := queryInt(r, "t", 0)
	// Its own context: ffmpeg is stopped as soon as the viewer stops taking video,
	// even while the connection is still open.
	ctx, stop := context.WithCancel(r.Context())
	defer stop()
	var cmd *exec.Cmd
	// Recorded browser video is paced here rather than by ffmpeg, so that it
	// can start with a few seconds at once (see paceFMP4).
	paced := t > 0 && contentType == "video/mp4"
	if t > 0 {
		if !currentUser(r).Effective().Playback {
			writeErr(w, 403, "your account is not allowed to view recordings")
			return
		}
		list, startWall, err := s.concatFrom(id, "main", t)
		if err != nil {
			writeErr(w, 404, err.Error())
			return
		}
		defer os.Remove(list)
		w.Header().Set("X-Ipvexa-Start", strconv.FormatInt(startWall, 10))
		// ?speed= plays recordings faster (2×, 4×…) or slower (½×, ¼×): they
		// are sent that much faster or slower than real time; the browser
		// changes the video's speed to match.
		args := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
		if !paced {
			args = append(args, "-readrate", fmtSpeed(playSpeed(r)))
		}
		args = append(append(args, "-f", "concat", "-safe", "0", "-i", list), out...)
		cmd = exec.CommandContext(ctx, s.FFmpeg, args...)
	} else {
		hub := s.Cams.Hub(id, stream)
		if hub == nil {
			writeErr(w, 404, "camera not running")
			return
		}
		sub := hub.Subscribe()
		defer sub.Close()
		// No "nobuffer" flag: it holds back the hub's opening burst (the latest
		// keyframe and what followed it) until seconds more live video arrives,
		// which delayed the first picture by about a keyframe interval.
		args := append([]string{"-hide_banner", "-loglevel", "error", "-nostdin", hubInput[0], hubInput[1], hubInput[2], hubInput[3],
			"-fflags", "+genpts+discardcorrupt", "-f", "mpegts", "-i", "pipe:0"}, out...)
		cmd = exec.CommandContext(ctx, s.FFmpeg, args...)
		stdin, err := cmd.StdinPipe()
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		go func() {
			defer stdin.Close()
			for {
				select {
				case <-ctx.Done():
					return
				case b, ok := <-sub.C:
					if !ok {
						return
					}
					if _, err := stdin.Write(b); err != nil {
						return
					}
				}
			}
		}()
	}
	cmd.WaitDelay = 2 * time.Second
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if err := cmd.Start(); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	viewer := newStreamOut(w)
	defer viewer.Done()
	if paced {
		paceFMP4(ctx, viewer, stdout, playSpeed(r))
	} else {
		io.CopyBuffer(viewer, stdout, make([]byte, 32*1024)) // until EOF or the viewer leaves or stalls
	}
	stop()
	cmd.Wait()
}

// concatFrom writes an ffconcat list of the continuous recording that starts at
// (or after) t, and returns its path and the wall time of its first frame.
func (s *Server) concatFrom(id int64, stream string, t int64) (string, int64, error) {
	segs, err := s.Store.Segments(id, stream, t, t+6*3600*1000)
	if err != nil {
		return "", 0, err
	}
	type part struct {
		path       string
		start, end int64
	}
	var run []part
	for _, g := range segs {
		if n := len(run); n > 0 && g.Start-run[n-1].end > gapTolerance {
			break
		}
		run = append(run, part{g.File(s.RecRoot), g.Start, g.End})
	}
	if p, start, ok := s.Cams.OpenSegment(id, stream); ok {
		n := len(run)
		if (n == 0 && start <= t+gapTolerance) || (n > 0 && start-run[n-1].end <= gapTolerance) || (n == 0 && start > t) {
			run = append(run, part{p, start, 0})
		}
	}
	if len(run) == 0 {
		return "", 0, fmt.Errorf("no recording at or after this time")
	}
	startWall := max(t, run[0].start)
	var list strings.Builder
	list.WriteString("ffconcat version 1.0\n")
	for i, p := range run {
		fmt.Fprintf(&list, "file '%s'\n", strings.ReplaceAll(p.path, "'", `'\''`))
		if i == 0 && startWall > p.start {
			fmt.Fprintf(&list, "inpoint %.3f\n", float64(startWall-p.start)/1000)
		}
		if p.end > 0 {
			fmt.Fprintf(&list, "duration %.3f\n", float64(p.end-p.start)/1000)
		}
	}
	tmp, err := os.CreateTemp("", "ipvexa-mjpeg-*.ffconcat")
	if err != nil {
		return "", 0, err
	}
	tmp.WriteString(list.String())
	tmp.Close()
	return tmp.Name(), startWall, nil
}
