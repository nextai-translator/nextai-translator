package sys

import (
	"testing"
	"time"
)

func TestSelectionDetector(t *testing.T) {
	t0 := time.Unix(1000, 0)
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }
	var d SelectionDetector

	// A first click is no selection.
	d.Press(at(0))
	if d.Release(at(80), 100, 100) {
		t.Fatal("single click selected")
	}
	// A drag held 400ms that ends 200 points away selects.
	d.Press(at(2000))
	if !d.Release(at(2400), 300, 100) {
		t.Fatal("drag not seen")
	}
	// A quick drag does not.
	d.Press(at(5000))
	if d.Release(at(5200), 600, 100) {
		t.Fatal("drag under 300ms selected")
	}
	// A long press that ends where the last click ended does not.
	d.Press(at(9000))
	if d.Release(at(9500), 605, 100) {
		t.Fatal("long press in place selected")
	}
	// A double click selects: two releases within 700ms and 10 points.
	d.Press(at(12000))
	d.Release(at(12060), 50, 50)
	d.Press(at(12200))
	if !d.Release(at(12260), 52, 51) {
		t.Fatal("double click not seen")
	}
	// Two clicks too far apart in time do not.
	d.Press(at(14000))
	if d.Release(at(14060), 52, 51) {
		t.Fatal("slow second click selected")
	}
}

func TestFrameNear(t *testing.T) {
	if !frameNear(0, 0, 0, 0, 5000, 5000, 40) {
		t.Fatal("an empty frame must pass")
	}
	if !frameNear(100, 100, 50, 20, 180, 150, 40) {
		t.Fatal("inside the margin")
	}
	if frameNear(100, 100, 50, 20, 191, 100, 40) {
		t.Fatal("outside the margin")
	}
}
