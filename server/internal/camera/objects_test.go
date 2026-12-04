package camera

import (
	"bufio"
	"strings"
	"testing"

	"ipvexa/internal/ai"
	"ipvexa/internal/motion"
)

// cellsIn returns the motion cells covering a box.
func cellsIn(b ai.Box) motion.Cells {
	var c motion.Cells
	for r := int(b.Y * motion.Rows); r <= min(int((b.Y+b.H)*motion.Rows), motion.Rows-1); r++ {
		for col := int(b.X * motion.Cols); col <= min(int((b.X+b.W)*motion.Cols), motion.Cols-1); col++ {
			c.Set(r*motion.Cols + col)
		}
	}
	return c
}

func testGate(want string) *objectGate {
	return &objectGate{want: WantedObjects(want), now: func() int64 { return 0 }}
}

func TestGateWantsMovingPerson(t *testing.T) {
	g := testGate("people")
	parked := ai.Object{Label: "car", Score: 0.9, Box: ai.Box{X: 0.6, Y: 0.6, W: 0.2, H: 0.2}}
	// The parked car is seen before anything moves, and again later: it stands still.
	g.evaluate([]ai.Object{parked}, 1000)
	g.evaluate([]ai.Object{parked}, 31000)

	g.begin()
	// Branches move over the parked car: no event.
	g.addMotion(40000, cellsIn(parked.Box))
	g.evaluate([]ai.Object{parked}, 40000)
	if g.isMatched() {
		t.Fatal("parked car under moving branches confirmed the event")
	}
	// A car drives through: seen, but people were asked for.
	moving := ai.Object{Label: "car", Score: 0.9, Box: ai.Box{X: 0.1, Y: 0.5, W: 0.2, H: 0.2}}
	g.addMotion(41000, cellsIn(moving.Box))
	g.evaluate([]ai.Object{parked, moving}, 41000)
	if g.isMatched() {
		t.Fatal("a car confirmed a people-only event")
	}
	// A standing person far from the motion doesn't count either.
	far := ai.Object{Label: "person", Score: 0.8, Box: ai.Box{X: 0.0, Y: 0.0, W: 0.05, H: 0.1}}
	g.evaluate([]ai.Object{far}, 41200)
	if g.isMatched() {
		t.Fatal("a person away from the motion confirmed the event")
	}
	// A person walks through.
	walker := ai.Object{Label: "person", Score: 0.8, Box: ai.Box{X: 0.4, Y: 0.3, W: 0.05, H: 0.2}}
	g.addMotion(42000, cellsIn(walker.Box))
	g.evaluate([]ai.Object{walker}, 42000)
	if !g.isMatched() {
		t.Fatal("a walking person didn't confirm the event")
	}
	if got := g.end(); got != "car,person" {
		t.Errorf("objects %q", got)
	}
}

func TestGateAnyMotionNotesObjects(t *testing.T) {
	g := testGate("")
	if g.filtering() {
		t.Fatal("any motion shouldn't wait for objects")
	}
	g.begin()
	dog := ai.Object{Label: "dog", Score: 0.7, Box: ai.Box{X: 0.5, Y: 0.5, W: 0.1, H: 0.1}}
	g.addMotion(1000, cellsIn(dog.Box))
	g.evaluate([]ai.Object{dog}, 1100)
	if got := g.end(); got != "dog" {
		t.Errorf("objects %q", got)
	}
	// Nil gates (no detector) are safe to use.
	var none *objectGate
	none.begin()
	none.addMotion(0, motion.Cells{})
	if none.filtering() || none.isMatched() || none.end() != "" {
		t.Error("nil gate")
	}
}

func TestGateVehicles(t *testing.T) {
	g := testGate("people_vehicles")
	g.begin()
	truck := ai.Object{Label: "truck", Score: 0.7, Box: ai.Box{X: 0.2, Y: 0.4, W: 0.4, H: 0.3}}
	g.addMotion(5000, cellsIn(truck.Box))
	g.evaluate([]ai.Object{truck}, 5200)
	if !g.isMatched() {
		t.Fatal("a moving truck didn't confirm a people-and-vehicles event")
	}
}

// At a front door everyone stands on the same doorstep. A visitor who waited
// there didn't make the next one "part of the scenery".
func TestGateFrontDoorVisitors(t *testing.T) {
	g := testGate("")
	door := ai.Box{X: 0.4, Y: 0.2, W: 0.2, H: 0.6}
	person := ai.Object{Label: "person", Score: 0.8, Box: door}
	// The first visitor waits at the door for half a minute.
	g.begin()
	for at := int64(0); at <= 30000; at += 1000 {
		g.addMotion(at, cellsIn(door))
		g.evaluate([]ai.Object{person}, at)
	}
	if got := g.end(); got != "person" {
		t.Fatalf("first visitor: %q", got)
	}
	// Gone: the detector looks now and then and sees nobody.
	g.evaluate(nil, 60000)
	g.evaluate(nil, 90000)
	g.evaluate(nil, 120000)
	// Two minutes later the next one stands in the same place.
	g.begin()
	g.addMotion(150000, cellsIn(door))
	g.evaluate([]ai.Object{person}, 150000)
	if got := g.end(); got != "person" {
		t.Fatalf("second visitor at the same door: %q", got)
	}
}

// Something the detector mistakes for a person stands by the door all day (a
// reflection, a coat). A real person in front of it still counts.
func TestGatePersonInFrontOfLookalike(t *testing.T) {
	g := testGate("people")
	fake := ai.Object{Label: "person", Score: 0.55, Box: ai.Box{X: 0.45, Y: 0.25, W: 0.12, H: 0.4}}
	for at := int64(0); at <= 600000; at += 30000 {
		g.evaluate([]ai.Object{fake}, at)
	}
	g.begin()
	// Wind moves the coat: not a person.
	g.addMotion(601000, cellsIn(fake.Box))
	g.evaluate([]ai.Object{fake}, 601000)
	if g.isMatched() {
		t.Fatal("the lookalike confirmed the event")
	}
	real := ai.Object{Label: "person", Score: 0.9, Box: ai.Box{X: 0.38, Y: 0.15, W: 0.22, H: 0.65}}
	g.addMotion(602000, cellsIn(real.Box))
	g.evaluate([]ai.Object{fake, real}, 602000)
	if !g.isMatched() {
		t.Fatal("a person at the door didn't confirm the event")
	}
}

// A parked car that someone walks in front of for a moment is still parked.
func TestGateParkedCarHiddenForAMoment(t *testing.T) {
	g := testGate("vehicles")
	parked := ai.Object{Label: "car", Score: 0.9, Box: ai.Box{X: 0.6, Y: 0.6, W: 0.2, H: 0.2}}
	g.evaluate([]ai.Object{parked}, 0)
	g.evaluate([]ai.Object{parked}, 30000)
	g.begin()
	walker := ai.Object{Label: "person", Score: 0.8, Box: ai.Box{X: 0.62, Y: 0.5, W: 0.08, H: 0.3}}
	for _, at := range []int64{40000, 40400, 40800} { // the car is hidden
		g.addMotion(at, cellsIn(walker.Box))
		g.evaluate([]ai.Object{walker}, at)
	}
	g.addMotion(41200, cellsIn(parked.Box))
	g.evaluate([]ai.Object{parked}, 41200)
	if g.isMatched() {
		t.Fatal("the parked car counted as moving after being hidden for a moment")
	}
	if got := g.end(); got != "person" {
		t.Errorf("objects %q", got)
	}
}

func TestReadPAM(t *testing.T) {
	pic := "P7\nWIDTH 2\nHEIGHT 1\nDEPTH 3\nMAXVAL 255\nTUPLTYPE RGB\nENDHDR\n" + "abcdef" +
		"P7\nWIDTH 1\nHEIGHT 1\nDEPTH 3\nMAXVAL 255\nTUPLTYPE RGB\nENDHDR\n" + "xyz"
	r := bufio.NewReader(strings.NewReader(pic))
	f, err := readPAM(r)
	if err != nil || f.W != 2 || f.H != 1 || string(f.RGB) != "abcdef" {
		t.Fatalf("first: %+v %v", f, err)
	}
	f, err = readPAM(r)
	if err != nil || string(f.RGB) != "xyz" {
		t.Fatalf("second: %+v %v", f, err)
	}
	if _, err := readPAM(r); err == nil {
		t.Fatal("expected end of stream")
	}
}
