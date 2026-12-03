package camera

import (
	"bufio"
	"strings"
	"testing"

	"ipvexa/internal/ai"
)

func TestSetFrameRecyclesPictures(t *testing.T) {
	g := testGate("")
	a := ai.Frame{W: 2, H: 1, RGB: make([]byte, 6)}
	b := ai.Frame{W: 2, H: 1, RGB: make([]byte, 6)}
	if spare := g.setFrame(a); spare != nil {
		t.Fatal("first picture: nothing to give back")
	}
	if spare := g.setFrame(b); !sameBuffer(spare, a.RGB) {
		t.Fatal("the replaced picture should come back for reuse")
	}
	// While the detector reads b, b must not be handed out.
	g.using = b.RGB
	if spare := g.setFrame(a); spare != nil {
		t.Fatal("a picture the detector is reading was handed out for reuse")
	}
	g.using = nil
	if spare := g.setFrame(b); !sameBuffer(spare, a.RGB) {
		t.Fatal("want a back")
	}
	var nilGate *objectGate
	if nilGate.setFrame(a) != nil {
		t.Fatal("nil gate")
	}
}

func TestReadPAMIntoReusesMemory(t *testing.T) {
	pam := "P7\nWIDTH 2\nHEIGHT 1\nDEPTH 3\nMAXVAL 255\nTUPLTYPE RGB\nENDHDR\n" + "abcdef"
	buf := make([]byte, 64)
	f, err := readPAMInto(bufio.NewReader(strings.NewReader(pam)), buf)
	if err != nil || string(f.RGB) != "abcdef" || !sameBuffer(f.RGB, buf) {
		t.Fatalf("got %q, %v (reused: %v)", f.RGB, err, sameBuffer(f.RGB, buf))
	}
	f, err = readPAMInto(bufio.NewReader(strings.NewReader(pam)), make([]byte, 2))
	if err != nil || string(f.RGB) != "abcdef" {
		t.Fatalf("small buffer: got %q, %v", f.RGB, err)
	}
}
