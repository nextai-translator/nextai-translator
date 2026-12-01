package gui

import (
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestInlinePosition(t *testing.T) {
	d := mygo.Rectangle{X: 0, Y: 0, Width: 1200, Height: 1200} // 1/6 at 200, 5/6 at 1000
	cases := []struct {
		name   string
		p      mygo.Point
		w, h   int
		wantXY [2]int
	}{
		{"below the pointer", mygo.Point{X: 100, Y: 300}, 240, 120, [2]int{100, 308}},
		{"kept on the display", mygo.Point{X: 1100, Y: 300}, 240, 120, [2]int{960, 308}},
		{"above past 5/6", mygo.Point{X: 100, Y: 950}, 240, 120, [2]int{100, 822}},
		{"not above 1/6", mygo.Point{X: 100, Y: 500}, 240, 600, [2]int{100, 200}},
	}
	for _, c := range cases {
		x, y := inlinePosition(c.p, d, c.w, c.h, inlineGap)
		if [2]int{x, y} != c.wantXY {
			t.Errorf("%s: got %d,%d want %v", c.name, x, y, c.wantXY)
		}
	}
}

func TestInlineView(t *testing.T) {
	a, _ := newApp(t)
	tt := ui.NewTester(a.inlineView, 240, 120)

	a.tr.running = true
	tt.Frame()
	if !tt.HasText("NextAI Translator") || tt.HasText("Bonjour") {
		t.Fatalf("loading: %q", tt.Texts())
	}

	a.tr.running, a.tr.output = false, "Bonjour"
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Bonjour") {
		t.Fatalf("result: %q", tt.Texts())
	}

	a.tr.output, a.tr.err = "", "boom"
	tt.Frame()
	if !tt.HasText("boom") {
		t.Fatalf("error: %q", tt.Texts())
	}
}

func TestInlineWidth(t *testing.T) {
	var short, header, long int
	tt := ui.NewTester(func(c *ui.Context) {
		short = inlineWidth(c, "Hi", "", 14)
		header = inlineWidth(c, "", "", 14)
		long = inlineWidth(c, "A rather long line of translated text that goes on and on and on, wider than the popup may be", "", 14)
	}, 300, 300)
	tt.Frame()
	// A short result takes the header's width (max-content), 180 at least.
	if short != max(header, inlineMinW) {
		t.Errorf("short text: %d, want %d", short, max(header, inlineMinW))
	}
	if long != inlineMaxW {
		t.Errorf("long text: %d, want %d", long, inlineMaxW)
	}
}
