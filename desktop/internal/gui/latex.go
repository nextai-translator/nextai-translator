package gui

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// The LaTeX output is the Tauri translator's <Latex> (react-latex-next):
// text with math between $…$, \(…\), $$…$$ and \[…\], which KaTeX draws.
// MyGo has no KaTeX, so this lays the common part of TeX out itself, as
// inline objects of the text: italic letters, upright digits and
// operators with TeX's spacing, sub- and superscripts, fractions,
// binomials, roots, big operators with limits, \left…\right delimiters,
// accents, \text and the font commands, and matrix-like environments.
// What it does not know shows as its name.

// A latexPiece is a piece of the output: text, or math inline or on its
// own line.
type latexPiece struct {
	text    string
	math    bool
	display bool
}

// latexDelims are react-latex-next's delimiters, in the order it tries
// them.
var latexDelims = []struct {
	left, right string
	display     bool
}{{"$$", "$$", true}, {`\(`, `\)`, false}, {"$", "$", false}, {`\[`, `\]`, true}}

// splitLatex splits s at its math, as react-latex-next does; math left
// open, as while it streams in, stays text.
func splitLatex(s string) []latexPiece {
	var out []latexPiece
	text := func(t string) {
		if t == "" {
			return
		}
		if n := len(out); n > 0 && !out[n-1].math {
			out[n-1].text += t
			return
		}
		out = append(out, latexPiece{text: t})
	}
	for s != "" {
		at, d := -1, -1
		for i, dl := range latexDelims {
			j := indexUnescaped(s, dl.left)
			if j >= 0 && (at < 0 || j < at) {
				at, d = j, i
			}
		}
		if at < 0 {
			text(s)
			break
		}
		dl := latexDelims[d]
		rest := s[at+len(dl.left):]
		end := indexUnescaped(rest, dl.right)
		if end < 0 || strings.TrimSpace(rest[:end]) == "" {
			text(s[:at+len(dl.left)])
			s = rest
			continue
		}
		text(s[:at])
		out = append(out, latexPiece{text: rest[:end], math: true, display: dl.display})
		s = rest[end+len(dl.right):]
	}
	return out
}

// indexUnescaped is the first sub in s that no backslash escapes, as
// \$ is a dollar.
func indexUnescaped(s, sub string) int {
	from := 0
	for {
		i := strings.Index(s[from:], sub)
		if i < 0 {
			return -1
		}
		i += from
		if sub[0] == '$' && i > 0 && s[i-1] == '\\' {
			from = i + 1
			continue
		}
		return i
	}
}

// The math parser makes a list of nodes of each TeX.

type mnodeKind int

const (
	mSym    mnodeKind = iota // a symbol: text in a class
	mGroup                   // a list in braces
	mScript                  // a base with sub- and superscripts
	mFrac                    // a fraction, or a binomial without its bar
	mSqrt                    // a root
	mFenced                  // \left … \right
	mAccent                  // a mark over its base
	mArray                   // an environment of rows and columns
	mSpace                   // a space of em
	mText                    // \text: upright text, its spaces kept
)

// Atom classes, for TeX's spacing between them.
const (
	cOrd = iota
	cOp
	cBin
	cRel
	cOpen
	cClose
	cPunct
)

type mnode struct {
	kind  mnodeKind
	text  string // mSym, mText: what shows; mAccent: the mark; mFenced: the left delimiter
	right string // mFenced: the right delimiter
	class int
	// italic is a letter of a variable; font is \mathbf's "bold", "roman"
	// for upright letters.
	italic bool
	bold   bool
	limits bool // a big operator or \lim, whose scripts go over and under in display
	big    bool // a big operator, larger in display
	em     float32

	list          []*mnode   // mGroup, mFenced: the body
	base          *mnode     // mScript, mAccent, mSqrt: the body
	sup, sub      *mnode     // mScript
	num, den      *mnode     // mFrac
	bar           bool       // mFrac: has a bar
	index         *mnode     // mSqrt: the root's degree
	rows          [][]*mnode // mArray
	align         string     // mArray: a column's l, c or r, repeated
	open, close   string     // mArray: its delimiters
	textstyleCell bool       // mArray: cells in text style, as cases
}

var greek = map[string]string{
	"alpha": "α", "beta": "β", "gamma": "γ", "delta": "δ", "epsilon": "ϵ", "varepsilon": "ε", "zeta": "ζ",
	"eta": "η", "theta": "θ", "vartheta": "ϑ", "iota": "ι", "kappa": "κ", "lambda": "λ", "mu": "μ", "nu": "ν",
	"xi": "ξ", "pi": "π", "varpi": "ϖ", "rho": "ρ", "varrho": "ϱ", "sigma": "σ", "varsigma": "ς", "tau": "τ",
	"upsilon": "υ", "phi": "ϕ", "varphi": "φ", "chi": "χ", "psi": "ψ", "omega": "ω",
	"Gamma": "Γ", "Delta": "Δ", "Theta": "Θ", "Lambda": "Λ", "Xi": "Ξ", "Pi": "Π", "Sigma": "Σ",
	"Upsilon": "Υ", "Phi": "Φ", "Psi": "Ψ", "Omega": "Ω",
}

// mathSymbols are the commands of symbols, with their class.
var mathSymbols = map[string]struct {
	text  string
	class int
}{
	"times": {"×", cBin}, "cdot": {"⋅", cBin}, "pm": {"±", cBin}, "mp": {"∓", cBin}, "div": {"÷", cBin},
	"ast": {"∗", cBin}, "star": {"⋆", cBin}, "circ": {"∘", cBin}, "bullet": {"∙", cBin}, "oplus": {"⊕", cBin},
	"otimes": {"⊗", cBin}, "cup": {"∪", cBin}, "cap": {"∩", cBin}, "setminus": {"∖", cBin}, "wedge": {"∧", cBin},
	"land": {"∧", cBin}, "vee": {"∨", cBin}, "lor": {"∨", cBin},
	"leq": {"≤", cRel}, "le": {"≤", cRel}, "geq": {"≥", cRel}, "ge": {"≥", cRel}, "neq": {"≠", cRel}, "ne": {"≠", cRel},
	"approx": {"≈", cRel}, "equiv": {"≡", cRel}, "sim": {"∼", cRel}, "simeq": {"≃", cRel}, "cong": {"≅", cRel},
	"propto": {"∝", cRel}, "ll": {"≪", cRel}, "gg": {"≫", cRel}, "in": {"∈", cRel}, "notin": {"∉", cRel},
	"ni": {"∋", cRel}, "subset": {"⊂", cRel}, "supset": {"⊃", cRel}, "subseteq": {"⊆", cRel}, "supseteq": {"⊇", cRel},
	"to": {"→", cRel}, "rightarrow": {"→", cRel}, "leftarrow": {"←", cRel}, "gets": {"←", cRel},
	"Rightarrow": {"⇒", cRel}, "Leftarrow": {"⇐", cRel}, "leftrightarrow": {"↔", cRel},
	"Leftrightarrow": {"⇔", cRel}, "iff": {"⟺", cRel}, "implies": {"⟹", cRel}, "mapsto": {"↦", cRel},
	"longrightarrow": {"⟶", cRel}, "perp": {"⊥", cRel}, "parallel": {"∥", cRel}, "mid": {"∣", cRel},
	"infty": {"∞", cOrd}, "partial": {"∂", cOrd}, "nabla": {"∇", cOrd}, "forall": {"∀", cOrd},
	"exists": {"∃", cOrd}, "emptyset": {"∅", cOrd}, "varnothing": {"∅", cOrd}, "angle": {"∠", cOrd},
	"triangle": {"△", cOrd}, "hbar": {"ℏ", cOrd}, "ell": {"ℓ", cOrd}, "Re": {"ℜ", cOrd}, "Im": {"ℑ", cOrd},
	"aleph": {"ℵ", cOrd}, "neg": {"¬", cOrd}, "lnot": {"¬", cOrd}, "prime": {"′", cOrd}, "degree": {"°", cOrd},
	"ldots": {"…", cOrd}, "dots": {"…", cOrd}, "cdots": {"⋯", cOrd}, "vdots": {"⋮", cOrd}, "ddots": {"⋱", cOrd},
	"therefore": {"∴", cRel}, "because": {"∵", cRel}, "top": {"⊤", cOrd}, "bot": {"⊥", cOrd},
	"langle": {"⟨", cOpen}, "rangle": {"⟩", cClose}, "lfloor": {"⌊", cOpen}, "rfloor": {"⌋", cClose},
	"lceil": {"⌈", cOpen}, "rceil": {"⌉", cClose}, "lbrace": {"{", cOpen}, "rbrace": {"}", cClose},
	"{": {"{", cOpen}, "}": {"}", cClose}, "|": {"‖", cOrd}, "vert": {"|", cOrd}, "Vert": {"‖", cOrd},
	"%": {"%", cOrd}, "$": {"$", cOrd}, "#": {"#", cOrd}, "&": {"&", cOrd}, "_": {"_", cOrd},
}

// bigOps are the big operators, with whether their scripts are limits.
var bigOps = map[string]struct {
	text   string
	limits bool
}{
	"sum": {"∑", true}, "prod": {"∏", true}, "coprod": {"∐", true}, "bigcup": {"⋃", true}, "bigcap": {"⋂", true},
	"bigoplus": {"⨁", true}, "bigotimes": {"⨂", true}, "int": {"∫", false}, "iint": {"∬", false},
	"iiint": {"∭", false}, "oint": {"∮", false},
}

// mathFuncs are the functions set upright, those of limits marked.
var mathFuncs = map[string]bool{
	"sin": false, "cos": false, "tan": false, "cot": false, "sec": false, "csc": false, "arcsin": false,
	"arccos": false, "arctan": false, "sinh": false, "cosh": false, "tanh": false, "log": false, "ln": false,
	"lg": false, "exp": false, "deg": false, "dim": false, "ker": false, "arg": false, "det": true, "gcd": true,
	"lim": true, "liminf": true, "limsup": true, "max": true, "min": true, "sup": true, "inf": true, "Pr": true,
}

var accents = map[string]string{
	"hat": "^", "widehat": "^", "bar": "‾", "overline": "‾", "vec": "→", "overrightarrow": "→",
	"dot": "˙", "ddot": "¨", "tilde": "~", "widetilde": "~", "underline": "_",
}

var mathSpaces = map[string]float32{
	",": 3.0 / 18, ":": 4.0 / 18, ">": 4.0 / 18, ";": 5.0 / 18, "!": -3.0 / 18, " ": .25,
	"quad": 1, "qquad": 2, "enspace": .5, "thinspace": 3.0 / 18,
}

// doubleStruck and calligraphic are \mathbb's and \mathcal's letters.
var doubleStruck = map[rune]string{'C': "ℂ", 'H': "ℍ", 'N': "ℕ", 'P': "ℙ", 'Q': "ℚ", 'R': "ℝ", 'Z': "ℤ"}

func styledLetter(font string, r rune) string {
	switch font {
	case "bb":
		if s, ok := doubleStruck[r]; ok {
			return s
		}
		if r >= 'A' && r <= 'Z' {
			return string(rune(0x1D538 + r - 'A'))
		}
		if r >= '1' && r <= '9' {
			return string(rune(0x1D7D8 + r - '0'))
		}
	case "cal":
		if r >= 'A' && r <= 'Z' {
			return string(rune(0x1D4D0 + r - 'A')) // bold script, which every font has the whole of
		}
	case "frak":
		if r >= 'A' && r <= 'Z' {
			return string(rune(0x1D56C + r - 'A'))
		}
		if r >= 'a' && r <= 'z' {
			return string(rune(0x1D586 + r - 'a'))
		}
	}
	return string(r)
}

type texParser struct {
	s   string
	pos int
}

// parseTeX parses tex into its nodes. It never fails: what it does not
// know shows as its source.
func parseTeX(tex string) []*mnode {
	p := &texParser{s: tex}
	return p.list("")
}

func (p *texParser) eof() bool { return p.pos >= len(p.s) }

func (p *texParser) peek() byte {
	if p.eof() {
		return 0
	}
	return p.s[p.pos]
}

func (p *texParser) skipSpace() {
	for !p.eof() && (p.s[p.pos] == ' ' || p.s[p.pos] == '\n' || p.s[p.pos] == '\t' || p.s[p.pos] == '\r') {
		p.pos++
	}
}

// command reads the name after a backslash.
func (p *texParser) command() string {
	start := p.pos
	for !p.eof() && isASCIILetter(p.s[p.pos]) {
		p.pos++
	}
	if p.pos == start && !p.eof() {
		_, n := utf8.DecodeRuneInString(p.s[p.pos:])
		p.pos += n
	}
	return p.s[start:p.pos]
}

func isASCIILetter(b byte) bool { return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' }

// list parses nodes up to stop: "}" for a group, "right" for \right,
// "end" for \end, "&" and "\\" ending cells, "" for the end.
func (p *texParser) list(stop string) []*mnode {
	var out []*mnode
	for {
		p.skipSpace()
		if p.eof() {
			return out
		}
		c := p.peek()
		if c == '}' {
			if stop == "}" {
				p.pos++
			} else if stop == "" {
				p.pos++ // a stray brace
				continue
			}
			return out
		}
		if stop == "cell" && (c == '&' || strings.HasPrefix(p.s[p.pos:], `\\`) || strings.HasPrefix(p.s[p.pos:], `\end`)) {
			return out
		}
		if stop == "right" && strings.HasPrefix(p.s[p.pos:], `\right`) {
			return out
		}
		if c == '^' || c == '_' {
			p.pos++
			var base *mnode
			if n := len(out); n > 0 {
				base = out[n-1]
				out = out[:n-1]
			}
			out = append(out, p.scripts(base, c))
			continue
		}
		if c == '\'' {
			// A prime is a superscript.
			p.pos++
			prime := &mnode{kind: mSym, text: "′", class: cOrd}
			var base *mnode
			if n := len(out); n > 0 {
				base = out[n-1]
				out = out[:n-1]
			}
			out = append(out, attachScript(base, '^', prime))
			continue
		}
		if n := p.atom(); n != nil {
			out = append(out, n)
		}
	}
}

// scripts attaches the script after c, and any other that follows.
func (p *texParser) scripts(base *mnode, c byte) *mnode {
	arg := p.arg()
	return attachScript(base, c, arg)
}

func attachScript(base *mnode, c byte, arg *mnode) *mnode {
	if base == nil {
		base = &mnode{kind: mGroup}
	}
	s := base
	if base.kind != mScript {
		s = &mnode{kind: mScript, base: base}
	}
	if c == '^' {
		if s.sup != nil && s.sup.kind == mSym && s.sup.text == "′" {
			s.sup = &mnode{kind: mGroup, list: []*mnode{s.sup, arg}}
		} else if s.sup != nil {
			s = &mnode{kind: mScript, base: s, sup: arg}
		} else {
			s.sup = arg
		}
	} else if s.sub != nil {
		s = &mnode{kind: mScript, base: s, sub: arg}
	} else {
		s.sub = arg
	}
	return s
}

// arg reads an argument: a group, a command or one character.
func (p *texParser) arg() *mnode {
	p.skipSpace()
	if p.eof() {
		return &mnode{kind: mGroup}
	}
	if p.peek() == '{' {
		p.pos++
		return &mnode{kind: mGroup, list: p.list("}")}
	}
	if n := p.atom(); n != nil {
		return n
	}
	return &mnode{kind: mGroup}
}

// rawArg reads a group's source, as \text's and \begin's.
func (p *texParser) rawArg() string {
	p.skipSpace()
	if p.peek() != '{' {
		if p.eof() {
			return ""
		}
		_, n := utf8.DecodeRuneInString(p.s[p.pos:])
		p.pos += n
		return p.s[p.pos-n : p.pos]
	}
	p.pos++
	depth, start := 1, p.pos
	for !p.eof() {
		switch p.s[p.pos] {
		case '\\':
			p.pos++
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				p.pos++
				return p.s[start : p.pos-1]
			}
		}
		p.pos++
	}
	return p.s[start:]
}

// optArg reads [an optional argument].
func (p *texParser) optArg() *mnode {
	p.skipSpace()
	if p.peek() != '[' {
		return nil
	}
	end := strings.IndexByte(p.s[p.pos:], ']')
	if end < 0 {
		return nil
	}
	inner := p.s[p.pos+1 : p.pos+end]
	p.pos += end + 1
	return &mnode{kind: mGroup, list: parseTeX(inner)}
}

// delimiter reads the delimiter after \left, \right or \big.
func (p *texParser) delimiter() string {
	p.skipSpace()
	if p.eof() {
		return ""
	}
	if p.peek() == '\\' {
		p.pos++
		name := p.command()
		if s, ok := mathSymbols[name]; ok {
			return s.text
		}
		return ""
	}
	_, n := utf8.DecodeRuneInString(p.s[p.pos:])
	p.pos += n
	d := p.s[p.pos-n : p.pos]
	if d == "." {
		return ""
	}
	return d
}

func (p *texParser) atom() *mnode {
	c := p.peek()
	switch {
	case c == '{':
		p.pos++
		return &mnode{kind: mGroup, list: p.list("}")}
	case c == '\\':
		p.pos++
		return p.cmd(p.command())
	case c == '&':
		p.pos++
		return nil
	case c == '~':
		p.pos++
		return &mnode{kind: mSpace, em: .25}
	}
	r, n := utf8.DecodeRuneInString(p.s[p.pos:])
	p.pos += n
	return charNode(r)
}

func charNode(r rune) *mnode {
	s := string(r)
	switch {
	case unicode.IsLetter(r) && r < 0x2000:
		return &mnode{kind: mSym, text: s, class: cOrd, italic: r < 0x370 || r >= 0x3B1 && r <= 0x3C9}
	case unicode.IsDigit(r) || r == '.':
		return &mnode{kind: mSym, text: s, class: cOrd}
	}
	switch r {
	case '+', '*':
		if r == '*' {
			s = "∗"
		}
		return &mnode{kind: mSym, text: s, class: cBin}
	case '-':
		return &mnode{kind: mSym, text: "−", class: cBin}
	case '=', '<', '>', ':':
		return &mnode{kind: mSym, text: s, class: cRel}
	case '(', '[':
		return &mnode{kind: mSym, text: s, class: cOpen}
	case ')', ']':
		return &mnode{kind: mSym, text: s, class: cClose}
	case ',', ';':
		return &mnode{kind: mSym, text: s, class: cPunct}
	}
	return &mnode{kind: mSym, text: s, class: cOrd}
}

func (p *texParser) cmd(name string) *mnode {
	if s, ok := greek[name]; ok {
		return &mnode{kind: mSym, text: s, class: cOrd, italic: name[0] >= 'a'}
	}
	if s, ok := mathSymbols[name]; ok {
		return &mnode{kind: mSym, text: s.text, class: s.class}
	}
	if em, ok := mathSpaces[name]; ok {
		return &mnode{kind: mSpace, em: em}
	}
	if op, ok := bigOps[name]; ok {
		return &mnode{kind: mSym, text: op.text, class: cOp, big: true, limits: op.limits}
	}
	if limits, ok := mathFuncs[name]; ok {
		return &mnode{kind: mSym, text: name, class: cOp, limits: limits}
	}
	if mark, ok := accents[name]; ok {
		return &mnode{kind: mAccent, text: mark, base: p.arg()}
	}
	switch name {
	case "frac", "dfrac", "tfrac", "cfrac":
		num := p.arg()
		return &mnode{kind: mFrac, num: num, den: p.arg(), bar: true}
	case "binom", "dbinom", "tbinom":
		num := p.arg()
		frac := &mnode{kind: mFrac, num: num, den: p.arg()}
		return &mnode{kind: mFenced, text: "(", right: ")", list: []*mnode{frac}}
	case "sqrt":
		idx := p.optArg()
		return &mnode{kind: mSqrt, index: idx, base: p.arg()}
	case "text", "textrm", "mbox", "textit", "textbf", "textnormal":
		return &mnode{kind: mText, text: p.rawArg(), italic: name == "textit", bold: name == "textbf"}
	case "mathrm", "operatorname", "mathup":
		n := p.arg()
		setUpright(n, false)
		if name == "operatorname" {
			return &mnode{kind: mGroup, list: []*mnode{n}, class: cOp}
		}
		return n
	case "mathbf", "boldsymbol", "bm":
		n := p.arg()
		setUpright(n, name == "mathbf")
		setBold(n)
		return n
	case "mathit":
		return p.arg()
	case "mathbb", "mathcal", "mathfrak", "mathscr":
		font := strings.TrimPrefix(name, "math")
		if font == "scr" {
			font = "cal"
		}
		src := p.rawArg()
		var b strings.Builder
		for _, r := range src {
			if r != ' ' {
				b.WriteString(styledLetter(font, r))
			}
		}
		return &mnode{kind: mSym, text: b.String(), class: cOrd}
	case "left":
		open := p.delimiter()
		body := p.list("right")
		closeD := ""
		if strings.HasPrefix(p.s[p.pos:], `\right`) {
			p.pos += len(`\right`)
			closeD = p.delimiter()
		}
		return &mnode{kind: mFenced, text: open, right: closeD, list: body}
	case "right":
		p.delimiter()
		return nil
	case "big", "Big", "bigg", "Bigg", "bigl", "bigr", "Bigl", "Bigr", "biggl", "biggr":
		d := p.delimiter()
		return &mnode{kind: mSym, text: d, class: cOrd}
	case "begin":
		return p.env(p.rawArg())
	case "end":
		p.rawArg()
		return nil
	case "displaystyle", "textstyle", "limits", "nolimits", "nonumber", "notag":
		return nil
	case "\\":
		return nil
	case "mathrel":
		n := p.arg()
		n.class = cRel
		return n
	case "not":
		n := p.arg()
		if n.kind == mSym {
			n.text += "̸"
		}
		return n
	case "overset", "stackrel":
		over := p.arg()
		base := p.arg()
		return &mnode{kind: mScript, base: base, sup: over, limits: true, class: cRel}
	case "underset":
		under := p.arg()
		base := p.arg()
		return &mnode{kind: mScript, base: base, sub: under, limits: true}
	}
	// What it does not know shows as its name, upright, as KaTeX's error
	// shows it in its color.
	return &mnode{kind: mSym, text: `\` + name, class: cOrd}
}

func setUpright(n *mnode, upright bool) {
	walk(n, func(m *mnode) { m.italic = false })
}

func setBold(n *mnode) { walk(n, func(m *mnode) { m.bold = true }) }

func walk(n *mnode, fn func(*mnode)) {
	if n == nil {
		return
	}
	fn(n)
	for _, m := range n.list {
		walk(m, fn)
	}
	for _, m := range []*mnode{n.base, n.sup, n.sub, n.num, n.den, n.index} {
		walk(m, fn)
	}
	for _, row := range n.rows {
		for _, m := range row {
			walk(m, fn)
		}
	}
}

// env parses the rows of an environment up to its \end.
func (p *texParser) env(name string) *mnode {
	n := &mnode{kind: mArray, align: "c"}
	switch strings.TrimSuffix(name, "*") {
	case "pmatrix":
		n.open, n.close = "(", ")"
	case "bmatrix":
		n.open, n.close = "[", "]"
	case "Bmatrix":
		n.open, n.close = "{", "}"
	case "vmatrix":
		n.open, n.close = "|", "|"
	case "Vmatrix":
		n.open, n.close = "‖", "‖"
	case "cases":
		n.open, n.align, n.textstyleCell = "{", "l", true
	case "aligned", "align", "split", "alignat", "gathered", "gather", "eqnarray":
		n.align = "rl"
		if strings.HasPrefix(name, "gather") {
			n.align = "c"
		}
	case "array":
		spec := p.rawArg()
		var b strings.Builder
		for _, r := range spec {
			if r == 'l' || r == 'c' || r == 'r' {
				b.WriteRune(r)
			}
		}
		if b.Len() > 0 {
			n.align = b.String()
		}
	}
	row := []*mnode{}
	for {
		cell := &mnode{kind: mGroup, list: p.list("cell")}
		row = append(row, cell)
		if p.eof() {
			break
		}
		if p.peek() == '&' {
			p.pos++
			continue
		}
		if strings.HasPrefix(p.s[p.pos:], `\\`) {
			p.pos += 2
			n.rows = append(n.rows, row)
			row = []*mnode{}
			continue
		}
		// \end
		p.pos += len(`\end`)
		p.rawArg()
		break
	}
	if len(row) > 1 || len(row) == 1 && len(row[0].list) > 0 {
		n.rows = append(n.rows, row)
	}
	return n
}

// The layout makes boxes of the nodes: a width, the height above the
// baseline and the depth below, and how to draw them.

type mbox struct {
	w, h, d float32
	draw    func(p *ui.Painter, x, base float32)
}

// texStyle is how a list is set: its font size, whether it is display
// math, and its color.
type texStyle struct {
	size    float32
	display bool
	color   ui.Color
	script  int // 0 for the text, 1 for scripts, 2 for scripts of scripts
}

// texLayout lays TeX out with measure, which gives the size of a span as
// the text lays it out.
type texLayout struct {
	measure func(ui.Span) (w, h float32)
}

// The font's metrics, as fractions of the size: the height of the
// baseline in the line box, the ascent and the depth of its glyphs, and
// the math axis, where fraction bars and minus signs are.
const (
	texAscent = .72
	texDepth  = .22
	texAxis   = .25
)

func (l *texLayout) span(text string, st texStyle, italic, bold bool) ui.Span {
	sp := ui.Span{Text: text, Size: st.size, Color: st.color, Font: "serif", Italic: italic}
	if bold {
		sp.Weight = 700
	}
	return sp
}

// textBox is text on the baseline.
func (l *texLayout) textBox(sp ui.Span) mbox {
	w, h := l.measure(sp)
	s := sp.Size
	// The line box centers the font's ascent and descent, 1.15 of its
	// size; the baseline is the ascent below their top.
	top := (h-1.15*s)/2 + .92*s
	return mbox{w: w, h: texAscent * s, d: texDepth * s, draw: func(p *ui.Painter, x, base float32) {
		p.RichText(x, base-top, 0, sp)
	}}
}

func (l *texLayout) layoutList(nodes []*mnode, st texStyle) mbox {
	var boxes []mbox
	prev := -1
	for i, n := range nodes {
		class := nodeClass(n)
		// A binary operator first, or after an operator, a relation or an
		// opening, is an ordinary symbol, as a sign.
		if class == cBin && (prev < 0 || prev == cBin || prev == cRel || prev == cOpen || prev == cOp || prev == cPunct) {
			class = cOrd
		}
		if class == cBin && (i == len(nodes)-1 || nodeClass(nodes[i+1]) == cRel || nodeClass(nodes[i+1]) == cClose) {
			class = cOrd
		}
		if prev >= 0 && st.script == 0 {
			if sp := atomSpace(prev, class) * st.size; sp != 0 {
				boxes = append(boxes, mbox{w: sp})
			}
		}
		boxes = append(boxes, l.layout(n, st))
		if n.kind != mSpace {
			prev = class
		}
	}
	return hbox(boxes)
}

// atomSpace is TeX's space between atoms of the classes, in em.
func atomSpace(left, right int) float32 {
	const thin, med, thick = 3.0 / 18, 4.0 / 18, 5.0 / 18
	switch {
	case left == cRel && right != cPunct && right != cClose, right == cRel && left != cOpen:
		return thick
	case left == cBin || right == cBin:
		return med
	case left == cOp && (right == cOrd || right == cOp), right == cOp && left == cOrd:
		return thin
	case left == cPunct:
		return thin
	case left == cClose && right == cOp:
		return thin
	}
	return 0
}

func nodeClass(n *mnode) int {
	switch n.kind {
	case mSym:
		return n.class
	case mScript:
		if n.class != 0 {
			return n.class
		}
		return nodeClass(n.base)
	case mFenced:
		return cOrd
	case mGroup:
		return n.class
	}
	return cOrd
}

// hbox sets boxes side by side.
func hbox(boxes []mbox) mbox {
	var b mbox
	for _, x := range boxes {
		b.w += x.w
		b.h = max(b.h, x.h)
		b.d = max(b.d, x.d)
	}
	b.draw = func(p *ui.Painter, x, base float32) {
		for _, c := range boxes {
			if c.draw != nil {
				c.draw(p, x, base)
			}
			x += c.w
		}
	}
	return b
}

// shifted draws b raised by dy and moved right by dx.
func shifted(b mbox, dx, dy float32) func(p *ui.Painter, x, base float32) {
	return func(p *ui.Painter, x, base float32) {
		if b.draw != nil {
			b.draw(p, x+dx, base-dy)
		}
	}
}

func scriptStyle(st texStyle) texStyle {
	s := st
	s.display = false
	s.script = min(st.script+1, 2)
	if st.script == 0 {
		s.size = st.size * .7
	} else {
		s.size = max(st.size*.72, st.size*.5/.7)
	}
	return s
}

// fracStyle is the style of a fraction's parts: as the text in display,
// a script's size within text.
func fracStyle(st texStyle) texStyle {
	if st.display {
		s := st
		s.display = false
		return s
	}
	return scriptStyle(st)
}

func (l *texLayout) layout(n *mnode, st texStyle) mbox {
	switch n.kind {
	case mSpace:
		return mbox{w: n.em * st.size}
	case mText:
		return l.textBox(ui.Span{Text: n.text, Size: st.size, Color: st.color, Italic: n.italic, Weight: map[bool]int{true: 700}[n.bold]})
	case mSym:
		text := n.text
		if n.class == cOp && !n.big {
			return l.textBox(l.span(text, st, false, n.bold))
		}
		if n.big {
			s := st
			if st.display && !n.limits {
				s.size *= 1.9 // integrals, which stand tall in display
			} else if st.display {
				s.size *= 1.45
			} else {
				s.size *= 1.1
			}
			b := l.textBox(l.span(text, s, false, false))
			// A big operator stands on the math axis.
			off := texAxis*st.size - (b.h-b.d)/2
			return mbox{w: b.w, h: b.h + off, d: max(b.d-off, 0), draw: shifted(b, 0, off)}
		}
		return l.textBox(l.span(text, st, n.italic, n.bold))
	case mGroup:
		return l.layoutList(n.list, st)
	case mScript:
		return l.scripts(n, st)
	case mFrac:
		return l.frac(n, st)
	case mSqrt:
		return l.sqrt(n, st)
	case mFenced:
		body := l.layoutList(n.list, st)
		return l.fence(n.text, n.right, body, st)
	case mAccent:
		return l.accent(n, st)
	case mArray:
		return l.array(n, st)
	}
	return mbox{}
}

func (l *texLayout) scripts(n *mnode, st texStyle) mbox {
	base := l.layout(n.base, st)
	ss := scriptStyle(st)
	limits := n.limits || n.base != nil && n.base.limits && st.display
	var sup, sub mbox
	if n.sup != nil {
		sup = l.layout(n.sup, ss)
	}
	if n.sub != nil {
		sub = l.layout(n.sub, ss)
	}
	if limits {
		// Over and under the base, centered.
		w := max(base.w, sup.w, sub.w)
		gap := .12 * st.size
		b := mbox{w: w, h: base.h, d: base.d}
		if n.sup != nil {
			b.h += gap + sup.h + sup.d
		}
		if n.sub != nil {
			b.d += gap + sub.h + sub.d
		}
		b.draw = func(p *ui.Painter, x, y float32) {
			base.draw(p, x+(w-base.w)/2, y)
			if n.sup != nil {
				shifted(sup, (w-sup.w)/2, base.h+gap+sup.d)(p, x, y)
			}
			if n.sub != nil {
				shifted(sub, (w-sub.w)/2, -(base.d+gap+sub.h))(p, x, y)
			}
		}
		return b
	}
	supUp := max(.4*st.size, base.h-.3*st.size)
	subDown := max(.15*st.size, base.d+.05*st.size)
	if n.sup != nil && n.sub != nil {
		subDown = max(subDown, .25*st.size)
		// Keep a gap between them.
		if gap := (supUp - sup.d) - (sub.h - subDown); gap < .15*st.size {
			supUp += .15*st.size - gap
		}
	}
	// An italic base's superscript sits a little right of it.
	kern := float32(0)
	if n.base != nil && n.base.kind == mSym && n.base.italic {
		kern = .05 * st.size
	}
	w := base.w + max(sup.w+kern, sub.w) + .05*st.size
	b := mbox{w: w, h: base.h, d: base.d}
	if n.sup != nil {
		b.h = max(b.h, supUp+sup.h)
	}
	if n.sub != nil {
		b.d = max(b.d, subDown+sub.d)
	}
	b.draw = func(p *ui.Painter, x, y float32) {
		if base.draw != nil {
			base.draw(p, x, y)
		}
		if n.sup != nil {
			shifted(sup, base.w+kern, supUp)(p, x, y)
		}
		if n.sub != nil {
			shifted(sub, base.w, -subDown)(p, x, y)
		}
	}
	return b
}

func (l *texLayout) frac(n *mnode, st texStyle) mbox {
	fs := fracStyle(st)
	num, den := l.layout(n.num, fs), l.layout(n.den, fs)
	pad := .12 * st.size
	w := max(num.w, den.w) + 2*pad
	axis := texAxis * st.size
	rule := max(.05*st.size, 1)
	gap := .15 * st.size
	if st.display {
		gap = .22 * st.size
	}
	numUp := axis + rule/2 + gap + num.d
	denDown := gap + rule/2 - axis + den.h
	color := st.color
	return mbox{w: w, h: numUp + num.h, d: denDown + den.d, draw: func(p *ui.Painter, x, y float32) {
		shifted(num, (w-num.w)/2, numUp)(p, x, y)
		shifted(den, (w-den.w)/2, -denDown)(p, x, y)
		if n.bar {
			p.Fill(ui.Rect{X: x + pad/2, Y: y - axis - rule/2, W: w - pad, H: rule}, color, 0)
		}
	}}
}

func (l *texLayout) sqrt(n *mnode, st texStyle) mbox {
	body := l.layout(n.base, st)
	gap := .12 * st.size
	rule := max(.05*st.size, 1)
	h, d := max(body.h, texAscent*st.size)+gap+rule, max(body.d, texDepth*st.size)
	sign := .62 * st.size
	var idx mbox
	idxW := float32(0)
	if n.index != nil {
		is := scriptStyle(scriptStyle(st))
		idx = l.layout(n.index, is)
		idxW = max(idx.w-.3*st.size, 0)
	}
	w := idxW + sign + body.w + .08*st.size
	color := st.color
	return mbox{w: w, h: h, d: d, draw: func(p *ui.Painter, x, y float32) {
		x0 := x + idxW
		top := y - h + rule/2
		bottom := y + d
		mid := y - (h-d)*.35
		p.StrokePolyline([][2]float32{
			{x0, mid + .06*st.size}, {x0 + .14*sign, mid}, {x0 + .42*sign, bottom},
			{x0 + .9*sign, top}, {x0 + sign + body.w + .04*st.size, top},
		}, rule, color)
		body.draw(p, x0+sign, y)
		if n.index != nil {
			idx.draw(p, x, mid-.1*st.size-idx.d)
		}
	}}
}

// fence sets body between delimiters as tall as it.
func (l *texLayout) fence(open, closeD string, body mbox, st texStyle) mbox {
	axis := texAxis * st.size
	// The delimiters reach as far above and below the axis as the body.
	half := max(body.h-axis, body.d+axis, .5*st.size)
	delim := func(s string) mbox {
		if s == "" {
			return mbox{w: .12 * st.size}
		}
		ds := st
		ds.size = max(st.size, 2*half/(texAscent+texDepth)*.92)
		b := l.textBox(l.span(s, ds, false, false))
		// Center it on the axis, and draw it thinner as it grows, as a
		// font's big delimiters are.
		off := axis - (b.h-b.d)/2
		return mbox{w: b.w, h: b.h + off, d: b.d - off, draw: shifted(b, 0, off)}
	}
	return hbox([]mbox{delim(open), body, delim(closeD)})
}

func (l *texLayout) accent(n *mnode, st texStyle) mbox {
	base := l.layout(n.base, st)
	color := st.color
	gap := .06 * st.size
	rule := max(.05*st.size, 1)
	switch n.text {
	case "‾", "_":
		under := n.text == "_"
		b := mbox{w: base.w, h: base.h, d: base.d}
		if under {
			b.d += gap + rule
		} else {
			b.h += gap + rule
		}
		b.draw = func(p *ui.Painter, x, y float32) {
			base.draw(p, x, y)
			if under {
				p.Fill(ui.Rect{X: x, Y: y + base.d + gap, W: base.w, H: rule}, color, 0)
			} else {
				p.Fill(ui.Rect{X: x, Y: y - base.h - gap - rule, W: base.w, H: rule}, color, 0)
			}
		}
		return b
	}
	as := st
	as.size = st.size * .8
	if n.text == "→" {
		as.size = st.size * .6
	}
	mark := l.textBox(l.span(n.text, as, false, false))
	up := base.h + gap - .35*as.size
	if n.text == "→" {
		up = base.h + gap
	}
	return mbox{w: base.w, h: max(base.h, up+mark.h), d: base.d, draw: func(p *ui.Painter, x, y float32) {
		base.draw(p, x, y)
		shifted(mark, (base.w-mark.w)/2+.05*st.size, up)(p, x, y)
	}}
}

func (l *texLayout) array(n *mnode, st texStyle) mbox {
	cs := st
	cs.display = !n.textstyleCell && st.display
	cols := 0
	for _, r := range n.rows {
		cols = max(cols, len(r))
	}
	cells := make([][]mbox, len(n.rows))
	colW := make([]float32, cols)
	rowH := make([]float32, len(n.rows))
	rowD := make([]float32, len(n.rows))
	for i, r := range n.rows {
		rowH[i], rowD[i] = texAscent*st.size, texDepth*st.size
		for j, c := range r {
			b := l.layout(c, cs)
			cells[i] = append(cells[i], b)
			colW[j] = max(colW[j], b.w)
			rowH[i], rowD[i] = max(rowH[i], b.h), max(rowD[i], b.d)
		}
	}
	colGap := st.size
	if n.align == "rl" {
		colGap = 0
	}
	rowGap := .3 * st.size
	var w, total float32
	for j, cw := range colW {
		w += cw
		if j > 0 {
			w += colGap
		}
	}
	for i := range n.rows {
		total += rowH[i] + rowD[i]
		if i > 0 {
			total += rowGap
		}
	}
	axis := texAxis * st.size
	body := mbox{w: w, h: total/2 + axis, d: total/2 - axis}
	body.draw = func(p *ui.Painter, x, y float32) {
		top := y - body.h
		for i, r := range cells {
			base := top + rowH[i]
			cx := x
			for j := range colW {
				if j < len(r) {
					a := n.align[j%len(n.align)]
					dx := (colW[j] - r[j].w) / 2
					switch a {
					case 'l':
						dx = 0
					case 'r':
						dx = colW[j] - r[j].w
					}
					if r[j].draw != nil {
						r[j].draw(p, cx+dx, base)
					}
				}
				cx += colW[j] + colGap
			}
			top = base + rowD[i] + rowGap
		}
	}
	if n.open == "" && n.close == "" {
		pad := mbox{w: .15 * st.size}
		return hbox([]mbox{pad, body, pad})
	}
	pad := mbox{w: .2 * st.size}
	return l.fence(n.open, n.close, hbox([]mbox{pad, body, pad}), st)
}

// texMath lays tex out as one box.
func texMath(measure func(ui.Span) (float32, float32), tex string, size float32, display bool, color ui.Color) mbox {
	l := &texLayout{measure: measure}
	return l.layoutList(parseTeX(tex), texStyle{size: size, display: display, color: color})
}

// latexOutput shows text with its math laid out, each line a paragraph,
// as the translator's other lines.
func latexOutput(c *ui.Context, key, text string, fs float32, color ui.Color) {
	measure := func(sp ui.Span) (float32, float32) { return c.MeasureText(0, sp) }
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		lk := key + "-" + strconv.Itoa(i)
		var spans []ui.Span
		objects := map[int]mbox{}
		runes := 0
		flush := func() {
			if len(spans) == 0 {
				return
			}
			obj := objects
			ui.RichText(c.Key(lk+"-"+strconv.Itoa(runes)), spans...).FontSize(fs).LineHeight(24 / fs).TextColor(color).Wrap().
				DrawObjects(func(p *ui.Painter, at int, r ui.Rect) {
					if b, ok := obj[at]; ok && b.draw != nil {
						b.draw(p, r.X, r.Y+b.h)
					}
				})
			spans, objects = nil, map[int]mbox{}
		}
		for _, pc := range splitLatex(line) {
			if !pc.math {
				spans = append(spans, ui.Span{Text: pc.text})
				runes += utf8.RuneCountInString(pc.text)
				continue
			}
			// KaTeX sets math at 1.21 em of the text.
			b := texMath(measure, pc.text, fs*1.21, pc.display, color)
			obj := ui.Span{Text: "￼", ObjectWidth: max(b.w, 1), ObjectHeight: b.h, ObjectDescent: b.d}
			if pc.display {
				// Display math stands alone, centered, as KaTeX's.
				flush()
				ui.Row(c.Key(lk+"-d"+strconv.Itoa(runes))).Justify(ui.Center).Padding(fs*.5, 0).Children(func() {
					ui.RichText(c.Key(lk+"-dm"+strconv.Itoa(runes)), obj).FontSize(fs).DrawObjects(func(p *ui.Painter, _ int, r ui.Rect) {
						b.draw(p, r.X, r.Y+b.h)
					})
				})
				runes++
				continue
			}
			objects[runes] = b
			spans = append(spans, obj)
			runes++
		}
		flush()
	}
}
