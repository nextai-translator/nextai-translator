package gui

import (
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/nextai-translator/nextai-translator/desktop/internal/store"
)

func TestSplitLatex(t *testing.T) {
	txt := func(s string) latexPiece { return latexPiece{text: s} }
	in := func(s string) latexPiece { return latexPiece{text: s, math: true} }
	disp := func(s string) latexPiece { return latexPiece{text: s, math: true, display: true} }
	cases := []struct {
		in   string
		want []latexPiece
	}{
		{"plain text", []latexPiece{txt("plain text")}},
		{"area $\\pi r^2$ here", []latexPiece{txt("area "), in(`\pi r^2`), txt(" here")}},
		{"$$x=1$$", []latexPiece{disp("x=1")}},
		{`see \(a+b\) and \[c\]`, []latexPiece{txt("see "), in("a+b"), txt(" and "), disp("c")}},
		{"costs \\$5 and $x$", []latexPiece{txt("costs \\$5 and "), in("x")}},
		// Math still streaming in stays text.
		{"so $\\frac{1}{", []latexPiece{txt("so $\\frac{1}{")}},
		{"$$ $$ empty", []latexPiece{txt("$$ $$ empty")}},
	}
	for _, c := range cases {
		if got := splitLatex(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("splitLatex(%q) = %#v, want %#v", c.in, got, c.want)
		}
	}
}

// flat is the text of nodes, as a check of what they show.
func flat(nodes []*mnode) string {
	var b strings.Builder
	var one func(n *mnode)
	one = func(n *mnode) {
		if n == nil {
			return
		}
		switch n.kind {
		case mSym, mText:
			b.WriteString(n.text)
		case mGroup:
			for _, m := range n.list {
				one(m)
			}
		case mScript:
			one(n.base)
			if n.sub != nil {
				b.WriteString("_(")
				one(n.sub)
				b.WriteString(")")
			}
			if n.sup != nil {
				b.WriteString("^(")
				one(n.sup)
				b.WriteString(")")
			}
		case mFrac:
			b.WriteString("(")
			one(n.num)
			b.WriteString(")/(")
			one(n.den)
			b.WriteString(")")
		case mSqrt:
			b.WriteString("√(")
			one(n.base)
			b.WriteString(")")
		case mFenced:
			b.WriteString(n.text)
			for _, m := range n.list {
				one(m)
			}
			b.WriteString(n.right)
		case mAccent:
			one(n.base)
			b.WriteString(n.text)
		case mArray:
			b.WriteString(n.open + "[")
			for i, r := range n.rows {
				if i > 0 {
					b.WriteString("; ")
				}
				for j, c := range r {
					if j > 0 {
						b.WriteString(", ")
					}
					one(c)
				}
			}
			b.WriteString("]" + n.close)
		case mSpace:
			b.WriteString(" ")
		}
	}
	for _, n := range nodes {
		one(n)
	}
	return b.String()
}

func TestParseTeX(t *testing.T) {
	cases := map[string]string{
		`x^2 + y_i`:                  "x^(2)+y_(i)",
		`x_i^2`:                      "x_(i)^(2)",
		`e^{i\pi} = -1`:              "e^(iπ)=−1",
		`\frac{a+b}{2}`:              "(a+b)/(2)",
		`\sqrt{x^2+1}`:               "√(x^(2)+1)",
		`\sqrt[3]{8}`:                "√(8)",
		`\alpha \beta \Gamma \Omega`: "αβΓΩ",
		`a \times b \cdot c \leq d \neq e \to \infty`:                        "a×b⋅c≤d≠e→∞",
		`\text{if } x > 0`:                                                   "if x>0",
		`\sum_{i=1}^{n} i`:                                                   "∑_(i=1)^(n)i",
		`\int_0^1 f(x)\,dx`:                                                  "∫_(0)^(1)f(x) dx",
		`\lim_{x \to 0} \frac{\sin x}{x}`:                                    "lim_(x→0)(sinx)/(x)",
		`\left( \frac{1}{2} \right)`:                                         "((1)/(2))",
		`\begin{pmatrix} a & b \\ c & d \end{pmatrix}`:                       "([a, b; c, d])",
		`f(x) = \begin{cases} 1 & x > 0 \\ 0 & \text{otherwise} \end{cases}`: "f(x)={[1, x>0; 0, otherwise]",
		`\binom{n}{k}`:                                                       "((n)/(k))",
		`\mathbb{R}^n`:                                                       "ℝ^(n)",
		`\hat{x} + \vec{v}`:                                                  "x^+v→",
		`f'(x)`:                                                              "f^(′)(x)",
		`\unknowncmd{x}`:                                                     `\unknowncmdx`,
		`\mathrm{d}x`:                                                        "dx",
		`\operatorname{sgn} x`:                                               "sgnx",
		`a \quad b`:                                                          "a b",
		`\{1, 2\}`:                                                           "{1,2}",
		`x^`:                                                                 "x^()",
		`}{`:                                                                 "",
	}
	for in, want := range cases {
		if got := flat(parseTeX(in)); got != want {
			t.Errorf("parseTeX(%q) = %q, want %q", in, got, want)
		}
	}
	// Letters are italic, digits, operators and \text upright.
	n := parseTeX(`x2\sin\text{a}`)
	if !n[0].italic || n[1].italic || n[2].italic || n[3].italic {
		t.Errorf("italics: %v %v %v %v", n[0].italic, n[1].italic, n[2].italic, n[3].italic)
	}
	if g := parseTeX(`\Gamma\gamma`); g[0].italic || !g[1].italic {
		t.Error("lowercase Greek is italic, uppercase upright, as in TeX")
	}
}

// fakeMeasure sizes text as a monospace font of half an em, its lines
// 1.2 em.
func fakeMeasure(sp ui.Span) (float32, float32) {
	return .5 * sp.Size * float32(utf8.RuneCountInString(sp.Text)), 1.2 * sp.Size
}

func TestTeXLayout(t *testing.T) {
	box := func(tex string, display bool) mbox {
		return texMath(fakeMeasure, tex, 20, display, ui.Color{})
	}
	x := box("x", false)
	if x.w != 10 || x.h <= 0 || x.d <= 0 {
		t.Fatalf("x = %+v", x)
	}
	// A superscript raises the box and is smaller than its base.
	if sq := box("x^2", false); sq.h <= x.h || sq.w >= 2*x.w+2 {
		t.Errorf("x^2 = %+v, x = %+v", sq, x)
	}
	if sub := box("x_2", false); sub.d <= x.d || sub.h != x.h {
		t.Errorf("x_2 = %+v", sub)
	}
	// A fraction stands above and below the line, the taller in display.
	in, disp := box(`\frac{a}{b}`, false), box(`\frac{a}{b}`, true)
	if in.h <= x.h || in.d <= x.d || disp.h <= in.h || disp.w <= in.w {
		t.Errorf("frac inline %+v, display %+v", in, disp)
	}
	// Relations and binary operators get TeX's spaces; a leading minus is a sign.
	if eq := box("a=b", false); eq.w <= 30 {
		t.Errorf("a=b is %v wide, want more than its three glyphs", eq.w)
	}
	if neg, sub := box("-a", false), box("b-a", false); neg.w != 20 || sub.w <= 30 {
		t.Errorf("-a %v, b-a %v", neg.w, sub.w)
	}
	// Limits go over and under in display, to the side inline.
	sumIn, sumDisp := box(`\sum_{i=1}^n`, false), box(`\sum_{i=1}^n`, true)
	if sumDisp.h <= sumIn.h || sumDisp.d <= sumIn.d {
		t.Errorf("sum inline %+v, display %+v", sumIn, sumDisp)
	}
	// A matrix is as tall as its rows, its parentheses as tall as it.
	m := box(`\begin{pmatrix} a & b \\ c & d \\ e & f \end{pmatrix}`, true)
	if m.h+m.d < 3*20 {
		t.Errorf("3-row matrix %+v", m)
	}
	// A root is a little taller than what it covers.
	if r := box(`\sqrt{x}`, false); r.h <= x.h || r.w <= x.w {
		t.Errorf("sqrt %+v", r)
	}
	// Everything draws without a painter's help being needed in layout:
	// every box has a draw, or is only a space.
	for _, tex := range []string{`\frac{1}{\sqrt{2}}`, `\left[ x \right]`, `\hat a \overline{b}`, `\begin{aligned} a &= b \\ &= c \end{aligned}`} {
		if b := box(tex, true); b.draw == nil || b.w <= 0 {
			t.Errorf("%s: %+v", tex, b)
		}
	}
}

func TestLatexOutputView(t *testing.T) {
	a, main := newApp(t)
	act, err := a.Store.CreateAction(store.Action{Name: "Math", Mode: store.ModeTranslate, OutputRenderingFormat: "latex"})
	if err != nil {
		t.Fatal(err)
	}
	a.tr.actionID = act.ID
	a.Run = fakeRun("Euler: $e^{i\\pi}+1=0$, and\n$$\\int_0^1 x^2\\,dx = \\frac{1}{3}$$\n" +
		"A matrix $\\begin{pmatrix} a & b \\\\ c & d \\end{pmatrix}$ with \\(\\alpha \\leq \\beta\\).")
	tt := ui.NewTester(a.translatorView, 620, 760)
	a.SetInput("math", true)
	settle(t, a, main)
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasText("Euler: ") || !tt.HasText(" with ") {
		t.Errorf("text around the math is missing: %q", tt.Texts())
	}
	for _, raw := range []string{`\frac`, `\int`, `$$`, `\begin`} {
		for _, s := range tt.Texts() {
			if strings.Contains(s, raw) {
				t.Errorf("TeX source %q shows: %q", raw, s)
			}
		}
	}
	if dir := os.Getenv("NEXTAI_SHOTS"); dir != "" {
		for _, dark := range []bool{false, true} {
			tt.SetDark(dark)
			tt.Frame()
			tt.Advance(time.Second)
			name := "latex-light.png"
			if dark {
				name = "latex-dark.png"
			}
			f, err := os.Create(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
			f.Close()
		}
	}
}

func TestSplitMarkedAndSpokenRange(t *testing.T) {
	got := splitMarked("hello world", 0, [2]int{6, 11})
	want := []markedPart{{"hello ", false}, {"world", true}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("splitMarked = %#v", got)
	}
	// A piece 6 bytes into its line.
	got = splitMarked("world", 6, [2]int{6, 9})
	if want := []markedPart{{"wor", true}, {"ld", false}}; !reflect.DeepEqual(got, want) {
		t.Errorf("splitMarked at 6 = %#v", got)
	}
	if got := splitMarked("abc", 0, [2]int{}); !reflect.DeepEqual(got, []markedPart{{"abc", false}}) {
		t.Errorf("no mark: %#v", got)
	}
	a, _ := newApp(t)
	a.sp.speaking, a.sp.gen = "output", 3
	if r, ok := a.spokenRange("output", spokenWord{2, 5, 3}); !ok || r != [2]int{2, 5} {
		t.Errorf("spokenRange = %v %v", r, ok)
	}
	if _, ok := a.spokenRange("input", spokenWord{2, 5, 3}); ok {
		t.Error("another speaker's word")
	}
	if _, ok := a.spokenRange("output", spokenWord{2, 5, 2}); ok {
		t.Error("a word of reading stopped")
	}
}
