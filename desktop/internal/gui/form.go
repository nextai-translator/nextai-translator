package gui

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// The settings form, drawn as the Tauri app's Base Web form: a bold label,
// the control 8 below it, an optional caption, and 16 to the next item.

// caption is the gray text under a control, which may hold a link.
type caption struct {
	text       string
	link, url  string // a link after text
	after      string // text after the link
	spaceAfter bool
	noSpace    bool // text, link and after run on as given, as a Trans string's
}

func plain(s string) *caption { return &caption{text: s} }

func linked(before, link, url, after string) *caption {
	return &caption{text: before, link: link, url: url, after: after}
}

func formItem(c *ui.Context, p palette, label string, required bool, cap *caption, control func()) {
	formItemBadge(c, p, label, nil, required, cap, control)
}

// formItemBadge is formItem with badge, when set, drawn 10 after the label.
func formItemBadge(c *ui.Context, p palette, label string, badge func(), required bool, cap *caption, control func()) {
	ui.Column(c).Margin(0, 0, 16, 0).Children(func() {
		ui.Row(c).Height(24.4).AlignItems(ui.Center).Gap(4).Children(func() {
			if required {
				ui.Text(c, "*").FontSize(14).FontWeight(500).LetterSpacing(pageSpacing).TextColor(p.text)
			}
			// Base Web's label and caption take the page's letter spacing,
			// as its select's value does: only form controls reset it.
			if badge == nil {
				ui.Text(c, label).FontSize(16.8).FontWeight(600).LetterSpacing(pageSpacing).TextColor(p.text).SingleLine()
				return
			}
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, label).FontSize(16.8).FontWeight(600).LetterSpacing(pageSpacing).TextColor(p.text).SingleLine()
				badge()
			})
		})
		ui.Column(c).Margin(8, 0, 0, 0).Children(control)
		if cap != nil {
			captionText(c, p, cap, 8)
		}
	})
}

func captionText(c *ui.Context, p palette, cap *caption, top float32) {
	ui.RichText(c).Margin(top, 0, 0, 0).FontSize(12).LineHeight(20.0 / 12).LetterSpacing(pageSpacing).TextColor(p.secondary).Wrap().Children(func() {
		if cap.link == "" {
			ui.Text(c, cap.text)
			return
		}
		if cap.text != "" {
			ui.Text(c, cap.text+" ")
		}
		ui.Link(c, cap.link, cap.url).Underline().Opacity(.8).TextColor(p.secondary)
		if cap.after != "" {
			ui.Text(c, " "+cap.after)
		}
	})
}

// fieldBox is the look of the selects and inputs: the control color at
// rest, the input color and a dark border with the focus.
func fieldBox(e ui.Element, p palette, focused bool) ui.Element {
	e.Radius(8).Border(2, p.control).Background(p.control)
	if focused {
		e.Background(p.input).BorderColor(p.focus)
	}
	return e
}

// formSelect is a full-width select of labels for *value; icon, when set,
// draws a value's icon before its label.
func formSelect(c *ui.Context, p palette, key string, value *string, values, labels []string, icon func(v string), chevron bool) bool {
	return formSelectLook(c, p, key, value, values, labels, icon, selectLook{height: 36, fontSize: 14, chevron: chevron})
}

// selectLook is how big a select is drawn: Base Web's compact selects are
// 36 tall with 14px text, its default ones 48 with 16px.
type selectLook struct {
	height, fontSize float32
	chevron          bool           // a chevron for the caret
	searchable       bool           // Base Web's default, which sets the value 2 nearer the border
	autoFocus        bool           // takes the focus as it appears
	placeholder      string         // shown while *value is ""
	clearable        bool           // a clear button while *value is set
	border           *ui.Color      // a border color kept with the focus too
	after            func(v string) // draws after an option's label
	row              bool           // a settings row's: the page's font on a 1.25 line, its value 14 in
}

func formSelectLook(c *ui.Context, p palette, key string, value *string, values, labels []string, icon func(v string), look selectLook) bool {
	cur := ""
	for i, v := range values {
		if v == *value {
			cur = labels[i]
		}
	}
	if cur == "" && *value != "" {
		cur = *value
	}
	lh := 20 / look.fontSize
	if look.fontSize >= 16 {
		lh = 24 / look.fontSize
	}
	if look.row {
		lh = ctlLH
	}
	sel := ui.SelectBase(c.Key(key), value)
	t := sel.Trigger.Row()
	if look.autoFocus {
		t.AutoFocus()
	}
	fieldBox(t, p, t.Focused())
	if look.border != nil {
		t.BorderColor(*look.border)
	}
	// Base Web's value container is 12 from the border, as are its icons,
	// as the Tauri app draws it; a searchable select's is 10 in WebView2,
	// and 12 as well in WebKit.
	left := float32(12)
	if look.searchable && mygoGOOS != "darwin" && !look.row {
		left = 10
	}
	t.Height(look.height).Padding(0, 12, 0, left).Gap(8).
		AlignItems(ui.Center).Cursor(ui.CursorPointer).TextColor(p.text)
	cleared := false
	t.Children(func() {
		if icon != nil && *value != "" {
			icon(*value)
		}
		var v ui.Element
		if cur == "" && look.placeholder != "" {
			v = ui.Text(c, look.placeholder).FontSize(look.fontSize).LineHeight(lh).LetterSpacing(pageSpacing).TextColor(p.placeholder).SingleLine().Grow(1)
		} else {
			v = ui.Text(c, cur).FontSize(look.fontSize).LineHeight(lh).LetterSpacing(pageSpacing).SingleLine().Grow(1)
		}
		if look.row {
			plainText(v).MinWidth(0)
		}
		if look.clearable && *value != "" {
			b := ui.Row(c.Key("clear")).Size(16, 16).Center().Cursor(ui.CursorPointer).Label(T("Clear"))
			b.Children(func() { ui.Icon(c, riIoCloseCircle).Size(16, 16) })
			if b.Clicked() {
				*value, cleared = "", true
			}
		}
		if look.chevron {
			ui.Icon(c, iconDown).Size(16, 16)
		} else {
			ui.Icon(c, iconCaret).Size(16, 16)
		}
	})
	// Base Web's menu opens on its first option when none is chosen.
	if was := ui.Local(t, "was-open", func() bool { return false }); sel.Open() != *was {
		*was = !*was
		if *was && len(values) > 0 && !slices.Contains(values, *value) {
			sel.Highlight(values[0])
		}
	}
	sel.Popup(func(panel ui.Element) {
		menuBg, hiBg, dim := menuColors(p)
		bwMenuShadow(panel.Background(menuBg).Radius(8).Clip())
		// As wide as the field, as Base Web's menu: a window-wide menu
		// under a narrow field had to be pushed back from the window's
		// edge, away from its field.
		// A list taller than the menu gives up the browser's bar on
		// Windows, as the WebView2 one did, its items stopping short of it.
		st := ui.Local(panel, "scroll", func() ui.ScrollState { return ui.ScrollState{} })
		bars := mygoGOOS == "windows" && st.MaxY >= .5
		gutter := float32(0)
		if bars {
			gutter = browserBarWidth
		}
		sc := ui.Scroll(c.Key("options")).MaxHeight(336).Width(max(t.LayoutBounds().W, 100)).TrackScroll(st)
		if bars {
			browserBars(sc, ui.Color{})
		}
		defer func() {
			if bars {
				browserBarArrows(c, true, false, ui.Color{})
			}
		}()
		sc.Children(func() {
			ui.Column(c).Padding(8, gutter, 8, 0).Children(func() {
				for i, v := range values {
					it := sel.Item(v).Padding(8, 16).Gap(8).AlignItems(ui.Center)
					col, weight := dim, 400
					if v == *value {
						col, weight = p.text, 600
					}
					if it.Highlighted() || v == *value {
						it.Background(hiBg)
						col = p.text
					}
					it.TextColor(col)
					it.Children(func() {
						if icon != nil {
							icon(v)
						}
						if look.after == nil {
							ui.Text(c, labels[i]).FontSize(14).LineHeight(20.0 / 14).FontWeight(weight).TextColor(col).Wrap()
							return
						}
						ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
							ui.Text(c, labels[i]).FontSize(14).LineHeight(20.0 / 14).FontWeight(weight).TextColor(col).Wrap()
							look.after(v)
						})
					})
				}
			})
		})
	})
	return t.Changed() || cleared
}

// formInput is a text input; a secret one hides its text behind dots until
// its eye is clicked, which reveal keeps.
func formInput(c *ui.Context, p palette, key string, value *string, secret bool, reveal *bool, placeholder string) ui.Element {
	var in ui.Element
	row := ui.Row(c.Key(key)).Height(36).AlignItems(ui.Center)
	fieldBox(row, p, row.FocusWithin()).Children(func() {
		in = ui.TextInputBase(c.Key("in"), value).Grow(1).Padding(6, 14).FontSize(14).LineHeight(20.0 / 14).
			TextColor(p.text).Placeholder(placeholder).PlaceholderColor(p.placeholder)
		if secret && (reveal == nil || !*reveal) {
			in.Password()
		}
		if secret && reveal != nil {
			icon := iconEye
			if *reveal {
				icon = iconEyeOff
			}
			b := ui.Row(c.Key("eye")).Size(40, 32).Margin(0, 12, 0, 0).Center().Cursor(ui.CursorDefault).TextColor(p.text).Label(T("Show"))
			b.Children(func() { ui.Icon(c, icon).Size(16, 16) })
			if b.Clicked() {
				*reveal = !*reveal
			}
		}
	})
	return in
}

// formPort is a number input as the browser draws one: its steppers in a
// small column at the right.
func formPort(c *ui.Context, p palette, key string, value *string) {
	row := ui.Row(c.Key(key)).Height(36).AlignItems(ui.Center)
	fieldBox(row, p, row.FocusWithin()).Children(func() {
		ui.TextInputBase(c.Key("in"), value).Grow(1).Padding(6, 14).FontSize(14).LineHeight(20.0 / 14).
			TextColor(p.text)
		spinButtons(c, p, row.Hovered() || row.FocusWithin(), 15, 9, 10, func(by int) {
			n, err := strconv.Atoi(strings.TrimSpace(*value))
			if err != nil {
				n = 0
			}
			*value = strconv.Itoa(min(max(n+by, 0), 65535))
		})
	})
}

var (
	spinUp   = svg(`<svg viewBox="0 0 8 5.6" xmlns="http://www.w3.org/2000/svg"><path fill="currentColor" stroke="currentColor" stroke-width=".8" stroke-linejoin="round" d="M4 .4 7.6 5.2H.4z"/></svg>`)
	spinDown = svg(`<svg viewBox="0 0 8 5.6" xmlns="http://www.w3.org/2000/svg"><path fill="currentColor" stroke="currentColor" stroke-width=".8" stroke-linejoin="round" d="M.4 .4h7.2L4 5.2z"/></svg>`)
)

// spinButtons are a number input's steppers, w by h each. WebView2 draws
// Chromium's, in its light look whatever the theme: a light box with two
// gray triangles, shown while the input is hovered or focused.
func spinButtons(c *ui.Context, p palette, show bool, w, h, icon float32, step func(by int)) {
	if mygoGOOS == "darwin" {
		// WebKit draws its stepper in the light appearance whatever the
		// theme: a rounded box, 14 by 16 by 14px text, a line across its
		// middle, and black chevrons at half strength, always shown.
		bw, bh := icon+4, icon+6
		box := ui.Column(c.Key("spin")).Margin(0, 14.5, 0, 0).Size(bw, bh).Radius(3).
			Background(ui.RGBA(0, 0, 0, .05)).TextColor(ui.RGBA(0, 0, 0, .5))
		box.Children(func() {
			ui.Box(c).Absolute().Left(2).Right(2).Top(bh/2 - 1).Height(2).Background(ui.RGBA(0, 0, 0, .05))
			for _, d := range []struct {
				icon *ui.SVG
				by   int
			}{{iconUp, 1}, {iconDown, -1}} {
				b := ui.Row(c.Key(d.by)).Size(bw, bh/2).Center().Cursor(ui.CursorPointer)
				b.Children(func() { ui.Icon(c, d.icon).Size(icon, icon) })
				if b.Clicked() {
					step(d.by)
				}
			}
		})
		return
	}
	if mygoGOOS != "windows" {
		ui.Column(c).Margin(0, 14, 0, 0).Width(w).TextColor(p.text).Children(func() {
			for _, d := range []struct {
				icon *ui.SVG
				by   int
			}{{iconUp, 1}, {iconDown, -1}} {
				b := ui.Row(c.Key(d.by)).Size(w, h).Center().Cursor(ui.CursorPointer)
				b.Children(func() { ui.Icon(c, d.icon).Size(icon, icon) })
				if b.Clicked() {
					step(d.by)
				}
			}
		})
		return
	}
	box := ui.Column(c.Key("spin")).Margin(0, 14, 0, 0).Size(15.2, 20)
	if !show {
		return
	}
	box.Background(ui.RGB(252, 252, 252)).TextColor(ui.RGB(139, 139, 139)).Children(func() {
		for _, d := range []struct {
			icon *ui.SVG
			by   int
			top  float32
		}{{spinUp, 1, 1}, {spinDown, -1, 3}} {
			b := ui.Column(c.Key(d.by)).Size(15.2, 10).AlignItems(ui.Center).Padding(d.top, 0, 0, 0)
			b.Children(func() { ui.Icon(c, d.icon).Size(8, 5.6) })
			if b.Clicked() {
				step(d.by)
			}
		}
	})
}

// formTextArea is a few lines of text.
func formTextArea(c *ui.Context, p palette, key string, value *string) {
	formTextAreaHeight(c, p, key, value, 76)
}

func formTextAreaHeight(c *ui.Context, p palette, key string, value *string, h float32) {
	ta := ui.TextAreaBase(c.Key(key), value).Height(h).Padding(6, 14).FontSize(14).LineHeight(20.0 / 14).TextColor(p.text)
	fieldBox(ta, p, ta.Focused())
}

// formTextAreaResizable is a textarea the user can make taller or
// shorter, as Base Web's with resize vertical: by the browser's grip at
// its bottom right, a triangle of six dots, which keeps the height it was
// dragged to in textAreaHeights while the form shows.
func formTextAreaResizable(c *ui.Context, p palette, key string, value *string, h float32) {
	if got, ok := textAreaHeights[key]; ok {
		h = got
	}
	ui.Column(c.Key(key + "-box")).Children(func() {
		ta := ui.TextAreaBase(c.Key(key), value).Height(h).Padding(6, 14).FontSize(14).LineHeight(20.0 / 14).TextColor(p.text)
		fieldBox(ta, p, ta.Focused())
		// The grip is the bar's width square in the corner inside the
		// border, its dots 1.2 in from the corner of that.
		g := ui.Box(c.Key("grip")).Absolute().Right(2).Bottom(2).Size(browserBarWidth, browserBarWidth).Cursor(ui.CursorResizeNS)
		g.Children(func() {
			ui.Icon(c, textAreaGrip).Absolute().Right(1.2).Bottom(1.2).Size(6.4, 6.4).TextColor(gripColor(p))
		})
		if _, dy, ok := g.Dragged(); ok && dy != 0 {
			// Chromium resizes down to 15 at least.
			textAreaHeights[key] = max(h+dy, 15)
		}
	})
}

// textAreaHeights are the heights the textareas of the open form were
// dragged to, by key.
var textAreaHeights = map[string]float32{}

var textAreaGrip = svg(`<svg viewBox="0 0 16 16" xmlns="http://www.w3.org/2000/svg"><path fill="currentColor" d="M12 0h4v4h-4zM6 6h4v4H6zM12 6h4v4h-4zM0 12h4v4H0zM6 12h4v4H6zM12 12h4v4h-4z"/></svg>`)

// gripColor is the color of the dots of WebView2's textarea grip.
func gripColor(p palette) ui.Color {
	if p.dark {
		return ui.RGB(158, 158, 158)
	}
	return ui.RGB(158, 158, 158)
}

// formCheckbox is Base Web's check box: a 20px box with a thick border, a
// filled one with a check mark when checked.
func formCheckbox(c *ui.Context, p palette, key string, value *bool) bool {
	return formCheckboxLabel(c, p, key, value, "", 0)
}

// formCheckboxLabel is a checkbox with its label at its right, 8 from the
// box as Base Web sets it. The label is a span of size in Base Web's
// 14px, 24px-high label line, whose strut sits the span's baseline
// lower and the line taller by half the font's ascent less its descent
// for each pixel the span is smaller.
func formCheckboxLabel(c *ui.Context, p palette, key string, value *bool, label string, size float32) bool {
	cb := ui.CheckboxBase(c.Key(key), value).AlignItems(ui.Start).Cursor(ui.CursorPointer)
	if label == "" {
		cb.Height(24)
	} else {
		cb.Label(label)
	}
	cb.Children(func() {
		checkBox(c, p, cb, *value)
		if label != "" {
			strut := max(0, (14-size)*uiFontAscentLessDescent/2)
			ui.Text(c, label).Margin(strut, 0, 0, 8).FontSize(size).LineHeight(24 / size).
				LetterSpacing(pageSpacing).TextColor(p.text).Wrap()
		}
	})
	return cb.Changed()
}

// uiFontAscentLessDescent is Microsoft YaHei UI's ascent less its descent,
// in ems, as Chromium lays out lines of it on Windows.
const uiFontAscentLessDescent = 1.015625 - 0.2544

// checkBox is Base Web's box in cb: tickBorder (gray500) around
// tickFill, the page's color in light and black in dark, a shade darker
// or lighter hovered and pressed; filled primary with a check mark when
// checked.
func checkBox(c *ui.Context, p palette, cb ui.Element, on bool) {
	box := ui.Row(c).Size(20, 20).Margin(2).Center()
	if on {
		bg := ui.RGB(0, 0, 0) // tickFillSelected, the theme's primary
		if p.dark {
			bg = ui.RGB(255, 255, 255)
		}
		switch {
		case cb.Pressed():
			bg = ui.RGB(84, 84, 84) // primary600
			if p.dark {
				bg = ui.RGB(238, 238, 238) // primary100
			}
		case cb.Hovered():
			bg = ui.RGB(51, 51, 51) // primary700
			if p.dark {
				bg = ui.RGB(246, 246, 246) // primary50
			}
		}
		box.Background(bg).TextColor(p.primaryFg).Children(func() { ui.Icon(c, iconCheck).Size(14, 14*13.0/17) })
		return
	}
	bg := [3]ui.Color{ui.RGB(255, 255, 255), ui.RGB(246, 246, 246), ui.RGB(238, 238, 238)}
	if p.dark {
		bg = [3]ui.Color{ui.RGB(0, 0, 0), ui.RGB(31, 31, 31), ui.RGB(41, 41, 41)}
	}
	i := 0
	switch {
	case cb.Pressed():
		i = 2
	case cb.Hovered():
		i = 1
	}
	box.Border(3, ui.RGB(107, 107, 107)).Background(bg[i])
}

// formNumber is a number input with steppers at its right, Base Web's
// default size: 16/24 text between 10 of padding, 48 tall.
func formNumber(c *ui.Context, p palette, key string, value *float64, lo, hi float64, text *string) {
	formNumberSize(c, p, key, value, lo, hi, text, false)
}

// formNumberSize is formNumber, or with compact its compact size: 14/20
// text between 6 of padding, 36 tall.
func formNumberSize(c *ui.Context, p palette, key string, value *float64, lo, hi float64, text *string, compact bool) {
	if *text == "" || parseNum(*text) != *value {
		*text = strconv.FormatFloat(*value, 'f', -1, 64)
	}
	h, size, lh, pad := float32(48), float32(16), float32(24), float32(10)
	if compact {
		h, size, lh, pad = 36, 14, 20, 6
	}
	row := ui.Row(c.Key(key)).Height(h).AlignItems(ui.Center)
	fieldBox(row, p, row.FocusWithin()).Children(func() {
		in := ui.TextInputBase(c.Key("in"), text).Grow(1).Padding(pad, 14).FontSize(size).LineHeight(lh / size).TextColor(p.text)
		if in.Changed() {
			if v := parseNum(*text); v >= lo && v <= hi {
				*value = v
			}
		}
		spinButtons(c, p, row.Hovered() || row.FocusWithin(), 16, 14, 12, func(by int) {
			*value = min(max(*value+float64(by), lo), hi)
			*text = strconv.FormatFloat(*value, 'f', -1, 64)
		})
	})
}

func parseNum(s string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return -1
	}
	return v
}

// hotkeyShown spells a hotkey as the Tauri recorder shows it: its parts,
// split at "+" (or at "-" in an old hotkey with no "+"), between " + ".
// sys.NormalizeHotkey's rule, so the minus key of "ctrl+-" stays.
func hotkeyShown(hk string) string {
	if !strings.Contains(hk, "+") {
		hk = strings.ReplaceAll(hk, "-", "+")
	}
	var parts []string
	for _, s := range strings.Split(hk, "+") {
		if s = strings.TrimSpace(s); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, " + ")
}

var (
	// Base Web's Show and Hide, the password's eye.
	iconEye    = svg(`<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20" viewBox="0 0 20 20"><path fill="currentColor" d="M.2 10a11 11 0 0119.6 0A11 11 0 01.2 10zm9.8 4a4 4 0 100-8 4 4 0 000 8zm0-2a2 2 0 110-4 2 2 0 010 4z"/></svg>`)
	iconEyeOff = svg(`<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20" viewBox="0 0 20 20"><path fill="currentColor" d="M12.81 4.36l-1.77 1.78a4 4 0 00-4.9 4.9l-2.76 2.75C2.06 12.79.96 11.49.2 10a11 11 0 0112.6-5.64zm3.8 1.85c1.33 1 2.43 2.3 3.2 3.79a11 11 0 01-12.62 5.64l1.77-1.78a4 4 0 004.9-4.9l2.76-2.75zm-.25-3.99l1.42 1.42L3.64 17.78l-1.42-1.42L16.36 2.22z"/></svg>`)
	// Base Web's check box tick, drawn contained in the box's 14 inside.
	iconCheck = svg(`<svg xmlns="http://www.w3.org/2000/svg" width="17" height="13" viewBox="0 0 17 13"><path fill="currentColor" d="M6.50002 12.6L0.400024 6.60002L2.60002 4.40002L6.50002 8.40002L13.9 0.900024L16.1 3.10002L6.50002 12.6Z"/></svg>`)
)
