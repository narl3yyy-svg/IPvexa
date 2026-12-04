package api

import (
	"slices"
	"strings"
	"testing"
)

func TestFmp4ArgsFastForward(t *testing.T) {
	if a := strings.Join(fmp4Args(true, true, 16), " "); !strings.Contains(a, "fps=2,") {
		t.Errorf("16× conversion keeps every frame: %s", a)
	}
	if a := strings.Join(fmp4Args(true, true, 1), " "); strings.Contains(a, "fps=") {
		t.Errorf("1× conversion drops frames: %s", a)
	}
	if a := strings.Join(fmp4Args(false, false, 16), " "); strings.Contains(a, "fps=") {
		t.Errorf("copied video is filtered: %s", a)
	}
}

func TestFmp4Args(t *testing.T) {
	has := func(a []string, seq ...string) bool {
		for i := 0; i+len(seq) <= len(a); i++ {
			if slices.Equal(a[i:i+len(seq)], seq) {
				return true
			}
		}
		return false
	}
	for _, c := range []struct {
		hevc, h264 bool
		want       [][]string
		not        []string
	}{
		{false, false, [][]string{{"-c:v", "copy"}}, []string{"hvc1", "libx264"}},
		{true, false, [][]string{{"-c:v", "copy"}, {"-tag:v", "hvc1"}}, []string{"libx264"}},
		{true, true, [][]string{{"-c:v", "libx264"}, {"-tag:v", "avc1"}}, []string{"hvc1", "copy"}},
	} {
		a := fmp4Args(c.hevc, c.h264, 1)
		// Short fragments, or the browser waits a whole keyframe interval for video.
		if !has(a, "-frag_duration", "100000") || !has(a, "-f", "mp4", "pipe:1") {
			t.Errorf("hevc=%v h264=%v: %v", c.hevc, c.h264, a)
		}
		for _, w := range c.want {
			if !has(a, w...) {
				t.Errorf("hevc=%v h264=%v: missing %v in %v", c.hevc, c.h264, w, a)
			}
		}
		for _, n := range c.not {
			if strings.Contains(strings.Join(a, " "), n) {
				t.Errorf("hevc=%v h264=%v: unexpected %q in %v", c.hevc, c.h264, n, a)
			}
		}
	}
}
