package gui

import (
	"context"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/nextai-translator/nextai-translator/desktop/internal/engine"
	"github.com/nextai-translator/nextai-translator/desktop/internal/settings"
)

// The settings form of SettingsRow.tsx: groups of rows in a card, each row
// a label and caption at the left and its control in the right 49%, or the
// control alone under its label when it is wide.

// settingsScale is the settings window's scale, which borders snap to as
// Chromium's do: a 1px border is as many whole device pixels as fit in it.
var settingsScale float32 = 1

// cssBorder is how wide Chromium draws a border of w CSS pixels.
func cssBorder(w float32) float32 {
	s := settingsScale
	return max(1, float32(math.Floor(float64(w*s)))) / s
}

// The control text of the rows: .control's 0.95em of 14 on its 1.25 line.
const (
	ctlFont = 13.3
	ctlLH   = 1.25
	ctlSize = 30
)

// surface is the card's --settings-surface: backgroundPrimary, or the
// page's own colour in dark mode, where with blur the page is the lighter
// window material.
func surface(p palette) ui.Color {
	if p.dark {
		return ui.RGBA(0, 0, 0, 0)
	}
	return p.bg
}

// segSelected is the selected segment's fill: lighter than its track in
// both themes.
func segSelected(p palette) ui.Color {
	if p.dark {
		return ui.RGBA(255, 255, 255, .16)
	}
	return p.bg
}

// negative is Base Web's contentNegative, the color of a row's error.
func negative(p palette) ui.Color {
	if p.dark {
		return ui.RGB(0xE8, 0x5C, 0x4A)
	}
	return ui.RGB(0xE1, 0x19, 0x00)
}

// cardState is the card being built: its last row, which takes the
// divider under it once another row follows.
type cardState struct {
	last ui.Element
	has  bool
	p    palette
}

var curCard *cardState

// settingsGroup is SettingsGroup: an optional heading over a card of rows.
func settingsGroup(c *ui.Context, p palette, key, title string, body func()) {
	ui.Column(c.Key(key)).Margin(0, 0, 18, 0).TextColor(p.text).Children(func() {
		if title != "" {
			plainText(ui.Text(c, title)).Margin(0, 0, 8, 0).Padding(0, 14).FontSize(12.04).FontWeight(600).
				LineHeight(1.4).TextColor(p.secondary).Wrap()
		}
		ui.Column(c).Radius(12).Border(cssBorder(1), borderOpaque(p)).Background(surface(p)).Children(func() {
			saved := curCard
			curCard = &cardState{p: p}
			body()
			curCard = saved
		})
	})
}

// rowOpts are SettingsRow's options.
type rowOpts struct {
	cap      *caption
	capFn    func() // a caption of its own, in place of cap
	required bool
	compact  bool // the control as wide as it is, at the right
	wide     bool // the control under the label, the row's width
	inline   bool // the control draws the label itself
	err      string
	badge    func() // after the label, 10 from it
}

// startRow gives the row before it the card's divider.
func startRow(row ui.Element) {
	cc := curCard
	if cc == nil {
		return
	}
	keepDivider()
	cc.last, cc.has = row, true
}

// keepDivider gives the card's last row the divider too, as a row that
// is not the last in the card's markup keeps it.
func keepDivider() {
	if cc := curCard; cc != nil && cc.has {
		cc.last.InsetShadow(0, -1, 0, 0, borderOpaque(cc.p))
	}
}

// rowLabel is the row's label: 14px, 600, on a 1.45 line, with " *" when
// required.
func rowLabel(c *ui.Context, p palette, label string, required bool, badge func()) {
	ui.Row(c).Gap(4).AlignItems(ui.Baseline).Children(func() {
		text := func() {
			plainText(ui.Text(c, label)).FontSize(14).FontWeight(600).LineHeight(1.45).TextColor(p.text).
				Wrap().Shrink(1).MinWidth(0)
		}
		if badge == nil {
			text()
		} else {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Shrink(1).MinWidth(0).Children(func() {
				text()
				badge()
			})
		}
		if required {
			plainText(ui.Text(c, "*")).FontSize(14).FontWeight(600).LineHeight(1.45).TextColor(p.text).Shrink(0)
		}
	})
}

// rowCaption is the gray caption under a label: 0.85em on a 1.45 line,
// 4 under it.
func rowCaption(c *ui.Context, p palette, cap *caption) {
	captionRich(c, p, cap, 11.9).Margin(4, 0, 0, 0)
}

// captionRich is a caption's text and link at size.
func captionRich(c *ui.Context, p palette, cap *caption, size float32) ui.Element {
	return plainText(ui.RichText(c)).FontSize(size).LineHeight(1.45).
		TextColor(p.secondary).Wrap().Children(func() {
		if cap.link == "" {
			ui.Text(c, cap.text)
			return
		}
		if cap.text != "" {
			if cap.noSpace {
				ui.Text(c, cap.text)
			} else {
				ui.Text(c, cap.text+" ")
			}
		}
		ui.Link(c, cap.link, cap.url).Underline().Opacity(.8).TextColor(p.secondary)
		if cap.after != "" {
			sep := " "
			if strings.HasPrefix(cap.after, ".") || strings.HasPrefix(cap.after, "。") || cap.noSpace {
				sep = ""
			}
			ui.Text(c, sep+cap.after)
		}
	})
}

// transLink cuts a Trans string at its <tag>…</tag>.
func transLink(s, tag, url string) *caption {
	open, end := "<"+tag+">", "</"+tag+">"
	i := strings.Index(s, open)
	j := strings.Index(s, end)
	if i < 0 || j < i {
		return plain(s)
	}
	return &caption{text: s[:i], link: s[i+len(open) : j], after: s[j+len(end):], noSpace: true, url: url}
}

// settingsRow is SettingsRow: the label and caption at the left, the
// control in the right 49%, or under them when wide.
func settingsRow(c *ui.Context, p palette, key, label string, o rowOpts, control func()) ui.Element {
	row := settingsRowIn(c, p, key, label, o, control)
	// The form's onBlur: its controls tell it as the focus leaves them.
	if formBlur != nil && row.FocusLeft() {
		formBlur()
	}
	return row
}

// formBlur, while a form is built, is what it does as the focus leaves
// one of its rows.
var formBlur func()

func settingsRowIn(c *ui.Context, p palette, key, label string, o rowOpts, control func()) ui.Element {
	errText := func() {
		if o.err != "" {
			plainText(ui.Text(c, o.err)).Margin(4, 0, 0, 0).FontSize(11.9).LineHeight(1.45).TextColor(negative(p)).Wrap()
		}
	}
	desc := func() {
		rowLabel(c, p, label, o.required, o.badge)
		switch {
		case o.capFn != nil:
			ui.Column(c).Margin(4, 0, 0, 0).Children(o.capFn)
		case o.cap != nil:
			rowCaption(c, p, o.cap)
		}
	}
	if o.wide || o.inline {
		row := ui.Column(c.Key(key)).MinHeight(54).Padding(10, 14).Gap(9).Justify(ui.Center)
		startRow(row)
		row.Children(func() {
			if !o.inline {
				ui.Column(c).MinWidth(0).Children(desc)
			}
			ui.Column(c).MinWidth(0).Children(func() {
				control()
				errText()
			})
		})
		return row
	}
	row := ui.Row(c.Key(key)).MinHeight(54).Padding(10, 14).Gap(18).AlignItems(ui.Center)
	startRow(row)
	row.Children(func() {
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(desc)
		ctl := ui.Column(c).WidthPercent(49).Shrink(0).MinWidth(0)
		if o.compact {
			ctl.AlignItems(ui.End)
		}
		ctl.Children(func() {
			control()
			errText()
		})
	})
	return row
}

// segOpt is a segment of a segmented control.
type segOpt struct{ id, label, title string }

// segmented is SegmentedControl: radio buttons drawn as segments in a
// pill, at the right of where it is.
func segmented(c *ui.Context, p palette, key string, value *string, opts []segOpt, label string) bool {
	return segmentedD(c, p, key, value, opts, label, false)
}

// segWrapped is which segmented controls, by key, wrapped onto more
// than one line.
var segWrapped = map[string]bool{}

// segmentedD is segmented, disabled when disabled: its segments at .65
// opacity, without hover.
func segmentedD(c *ui.Context, p palette, key string, value *string, opts []segOpt, label string, disabled bool) bool {
	changed := false
	cur := *value
	wrapped := segWrapped[key]
	g := ui.RadioGroup(c.Key(key), func() {
		for _, o := range opts {
			on := cur == o.id
			// flex 1 0 auto in a group as wide as they are: each as
			// wide as its label. (Grow's basis would be 0.)
			s := ui.RadioBase(c.Key(o.id), &cur, o.id).Shrink(0).MinHeight(ctlSize-4).Padding(3, 6).Radius(7).
				Center().Cursor(ui.CursorPointer).FocusRing(false)
			if wrapped {
				// On lines of their own, the segments share what each
				// line has left.
				tw, _ := c.MeasureText(0, ui.Span{Text: o.label, Font: webFont, Size: ctlFont})
				s.Basis(tw + pageSpacing*float32(utf8.RuneCountInString(o.label)) + 12).Grow(1)
			}
			col := p.secondary
			if on || (!disabled && s.Hovered()) {
				col = p.text
			}
			if disabled {
				s.Opacity(.65).Cursor(ui.CursorDefault)
			}
			if on {
				s.Background(segSelected(p)).Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, .22))
			}
			if o.title != "" {
				titleTip(c, s, o.title)
			}
			if s.FocusVisible() {
				s.DrawOver(func(pt *ui.Painter, r ui.Rect) { pt.Stroke(r, col, 7, 2) })
			}
			s.Children(func() {
				plainText(ui.Text(c, o.label)).FontSize(ctlFont).LineHeight(ctlLH).TextColor(col).TextAlign(ui.Center).Wrap()
			})
			if s.Changed() {
				changed = true
			}
		}
	}).Row().Wrap().Gap(2).Padding(2).Radius(9).Background(p.pill).MaxWidthPercent(100).AlignSelf(ui.End)
	// Laid out on more than one line last frame.
	if h := g.LayoutBounds().H; h > 0 && (h > ctlSize*1.5) != wrapped {
		segWrapped[key] = !wrapped
		c.After(0)
	}
	if disabled {
		g.Disabled(true).DimDisabled(false)
	}
	if label != "" {
		g.Label(label)
	}
	if changed {
		*value = cur
	}
	return changed
}

// rowSelect is a select of a row: 30 tall, its value and caret 14 in.
func rowSelect(c *ui.Context, p palette, key string, value *string, values, labels []string, icon func(v string), look selectLook) bool {
	look.height, look.fontSize, look.row = ctlSize, ctlFont, true
	return formSelectLook(c, p, key, value, values, labels, icon, look)
}

// rowInput is an input of a row: 30 tall, its text 14 in; a secret one
// has the eye 14 from its right.
func rowInput(c *ui.Context, p palette, key string, value *string, secret bool, reveal *bool, placeholder string) ui.Element {
	return rowInputD(c, p, key, value, secret, reveal, placeholder, false)
}

// disabledFill and disabledText are Base Web's backgroundStateDisabled
// and contentStateDisabled.
func disabledFill(p palette) ui.Color {
	if p.dark {
		return ui.RGB(41, 41, 41)
	}
	return ui.RGB(246, 246, 246)
}

func disabledText(p palette) ui.Color {
	if p.dark {
		return ui.RGB(84, 84, 84)
	}
	return ui.RGB(175, 175, 175)
}

// rowInputD is rowInput, disabled when disabled.
func rowInputD(c *ui.Context, p palette, key string, value *string, secret bool, reveal *bool, placeholder string, disabled bool) ui.Element {
	var in ui.Element
	row := ui.Row(c.Key(key)).Height(ctlSize).AlignItems(ui.Center)
	fieldBox(row, p, !disabled && row.FocusWithin())
	fg := p.text
	if disabled {
		fg = disabledText(p)
		row.Background(disabledFill(p)).BorderColor(disabledFill(p))
	}
	row.Children(func() {
		in = ui.TextInputBase(c.Key("in"), value).Grow(1).MinWidth(0).Padding(0, 14).FontSize(ctlFont).LineHeight(ctlLH).
			TextColor(fg).Placeholder(placeholder).PlaceholderColor(p.placeholder)
		if webFont != "" {
			in.Font(webFont)
		}
		if disabled {
			in.Disabled(true).DimDisabled(false)
		}
		if secret && (reveal == nil || !*reveal) {
			in.Password()
		}
		if secret && reveal != nil {
			// The eye stays as it is, and works, in a disabled input. Base
			// Web's mask toggle is a plain <button>: the default cursor.
			icon, tip := iconEye, T("Show password text")
			if *reveal {
				icon, tip = iconEyeOff, T("Hide password text")
			}
			b := ui.Row(c.Key("eye")).Size(36, 26).Margin(0, 14, 0, 0).Shrink(0).Center().Cursor(ui.CursorDefault).
				TextColor(p.text).Label(tip)
			b.Children(func() { ui.Icon(c, icon).Size(16, 16) })
			if b.Clicked() {
				*reveal = !*reveal
			}
		}
	})
	return in
}

// rowNumber is a compact number input of a row, as wide as Chromium lays
// out its input.
func rowNumber(c *ui.Context, p palette, key string, value *float64, lo, hi float64, text *string, width float32) {
	if *text == "" || parseNum(*text) != *value {
		*text = strconv.FormatFloat(*value, 'f', -1, 64)
	}
	row := ui.Row(c.Key(key)).Height(ctlSize).AlignItems(ui.Center)
	if width > 0 {
		row.Width(width)
	}
	fieldBox(row, p, row.FocusWithin()).Children(func() {
		in := ui.TextInputBase(c.Key("in"), text).Grow(1).MinWidth(0).Padding(0, 0, 0, 14).FontSize(ctlFont).LineHeight(ctlLH).TextColor(p.text)
		if webFont != "" {
			in.Font(webFont)
		}
		if in.Changed() {
			if v := parseNum(*text); v >= lo && v <= hi {
				*value = v
			}
		}
		spinButtons(c, p, row.Hovered() || row.FocusWithin(), 15.2, 10, 10, func(by int) {
			*value = min(max(*value+float64(by), lo), hi)
			*text = strconv.FormatFloat(*value, 'f', -1, 64)
		})
	})
}

// rowPort is the proxy port: a number input of a row, as wide as the
// control column.
func rowPort(c *ui.Context, p palette, key string, value *string) {
	row := ui.Row(c.Key(key)).Height(ctlSize).AlignItems(ui.Center)
	fieldBox(row, p, row.FocusWithin()).Children(func() {
		in := ui.TextInputBase(c.Key("in"), value).Grow(1).MinWidth(0).Padding(0, 0, 0, 14).FontSize(ctlFont).LineHeight(ctlLH).TextColor(p.text)
		if webFont != "" {
			in.Font(webFont)
		}
		spinButtons(c, p, row.Hovered() || row.FocusWithin(), 15.2, 10, 10, func(by int) {
			n, err := strconv.Atoi(strings.TrimSpace(*value))
			if err != nil {
				n = 0
			}
			*value = strconv.Itoa(min(max(n+by, 0), 65535))
		})
	})
}

// rowTextArea is a compact Textarea of a row: Chromium's three rows of
// the control's line, 6 above and below them.
func rowTextArea(c *ui.Context, p palette, key string, value *string) {
	ta := ui.TextAreaBase(c.Key(key), value).Height(3*ctlFont*ctlLH+12+4).Padding(6, 14).FontSize(ctlFont).LineHeight(ctlLH).TextColor(p.text)
	if webFont != "" {
		ta.Font(webFont)
	}
	fieldBox(ta, p, ta.Focused())
}

// rowCheckbox is a check box of a row: an 18px box in a 22px label.
func rowCheckbox(c *ui.Context, p palette, key string, value *bool) bool {
	cb := ui.CheckboxBase(c.Key(key), value).Size(22, 22).Cursor(ui.CursorPointer)
	cb.Children(func() { checkBoxSized(c, p, cb, *value, 18, 2, 5) })
	return cb.Changed()
}

// checkBoxSized is checkBox at another size: a box of size with a border
// of border and a radius, 2 in from its label.
func checkBoxSized(c *ui.Context, p palette, cb ui.Element, on bool, size, border, radius float32) {
	box := ui.Row(c).Size(size, size).Margin(2).Radius(radius).Center()
	if on {
		bg := ui.RGB(0, 0, 0)
		if p.dark {
			bg = ui.RGB(255, 255, 255)
		}
		switch {
		case cb.Pressed():
			bg = ui.RGB(84, 84, 84)
			if p.dark {
				bg = ui.RGB(238, 238, 238)
			}
		case cb.Hovered():
			bg = ui.RGB(51, 51, 51)
			if p.dark {
				bg = ui.RGB(246, 246, 246)
			}
		}
		box.Background(bg).TextColor(p.primaryFg).Children(func() { ui.Icon(c, iconCheck).Size(size*.7, size*.7*13.0/17) })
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
	box.Border(border, ui.RGB(107, 107, 107)).Background(bg[i])
}

// rowButton is a compact secondary button of a row.
func rowButton(c *ui.Context, p palette, key string, icon *ui.SVG, label string, loading bool) ui.Element {
	b := ui.Row(c.Key(key)).Height(ctlSize).Padding(0, 10).Gap(8).Radius(8).AlignItems(ui.Center).Justify(ui.Center).
		Background(p.secondaryBtn).TextColor(p.text).Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(label)
	if b.Hovered() {
		b.Background(secondaryHover(p))
	}
	b.Children(func() {
		if loading {
			ui.Spinner(c).Size(14, 14)
			return
		}
		if icon != nil {
			ui.Icon(c, icon).Size(12, 12)
		}
		if label != "" {
			plainText(ui.Text(c, label)).LetterSpacing(0).FontSize(ctlFont).FontWeight(500).LineHeight(ctlLH).SingleLine()
		}
	})
	return b
}

// rowHotkey is HotkeyRecorder in a row: the keys in a dashed box, a clear
// button at its right, and the hint under it.
func rowHotkey(c *ui.Context, p palette, rec *recorder, key string, value *string) bool {
	bg := ui.RGBA(0, 0, 0, .04)
	if p.dark {
		bg = ui.RGBA(255, 255, 255, .06)
	}
	recording := false
	ui.Column(c.Key(key + "-box")).Children(func() {
		box := ui.Row(c.Key(key)).Focusable().FocusRing(false).MinHeight(ctlSize).Padding(6, 28, 6, 10).Radius(8).
			Border(cssBorder(1), ui.RGBA(0, 0, 0, 0)).BorderStyle(ui.BorderDashed).AlignItems(ui.Center).
			Cursor(ui.CursorPointer).TextColor(p.text).Label(T("Hotkey"))
		if box.Clicked() {
			if rec.key == key {
				rec.key = ""
			} else {
				*rec = recorder{key: key, since: c.Now()}
			}
		}
		if rec.key == key && !box.Focused() {
			rec.key = ""
		}
		recording = rec.key == key
		if recording {
			t := float32(c.Now().Sub(rec.since)%(2*time.Second)) / float32(time.Second)
			if t > 1 {
				t = 2 - t
			}
			k := cssEase(t)
			box.Background(ui.RGBA(128, 128, 128, .12*k)).BorderColor(ui.RGBA(128, 128, 128, .4*k))
			c.AnimationFrame()
		} else {
			box.Background(bg)
		}
		box.HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind != ui.InputKeyDown || !recording {
				return false
			}
			if rec.record(ev.Mods, ev.Key) {
				*value = strings.Join(rec.keys, "+")
				c.Invalidate()
			}
			return true
		}).Children(func() {
			plainText(ui.Text(c, hotkeyShown(*value))).FontSize(ctlFont).LineHeight(ctlLH).Wrap().Grow(1).MinWidth(0)
			if *value != "" && !recording {
				b := ui.Row(c.Key("clear")).Absolute().Right(10).Top(0).Bottom(0).AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(T("Clear"))
				b.Children(func() { ui.Icon(c, riIoCloseCircle).Size(ctlFont, ctlFont) })
				if b.Clicked() {
					*value = ""
				}
			}
		})
		hint := T("Click above to set hotkeys.")
		if recording {
			hint = T("Please press the hotkey you want to set.")
		}
		plainText(ui.Text(c, hint)).Margin(4, 0, 0, 0).FontSize(11).LineHeight(ctlLH).TextColor(p.tertiary).Wrap()
	})
	return recording
}

// modelPicker is APIModelSelector's state: the list, its search and
// what it was loaded for.
type modelPicker struct {
	advanced bool
	query    string
	options  []modelOption
	descs    map[string]string
	loading  bool
	err      string
	notLogin bool
	gen      int
	provider string // the provider the list is for; "" until asked
	apiKey   string // the key it was asked with
}

func (a *App) picker(key string) *modelPicker {
	if a.set.pickers == nil {
		a.set.pickers = map[string]*modelPicker{}
	}
	pk := a.set.pickers[key]
	if pk == nil {
		pk = &modelPicker{}
		a.set.pickers[key] = pk
	}
	return pk
}

// loadPicker asks the provider for its models with the settings given.
func (a *App) loadPicker(pk *modelPicker, provider string, d settings.Settings) {
	pk.gen++
	gen := pk.gen
	pk.provider, pk.options, pk.descs, pk.err, pk.notLogin, pk.loading = provider, nil, nil, "", false, true
	client := a.httpClient(d)
	go func() {
		var models []engine.Model
		e, err := engine.New(provider, d, client)
		if err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			models, err = e.ListModels(ctx, "")
			cancel()
		}
		a.post(func() {
			if pk.gen != gen {
				return
			}
			pk.loading = false
			if err != nil {
				msg := err.Error()
				var ae *engine.APIError
				if errors.As(err, &ae) && ae.Message != "" {
					msg = ae.Message
				}
				pk.err = msg
				pk.notLogin = provider == engine.ChatGPT && (strings.Contains(msg, "not login") || strings.Contains(msg, "Forbidden"))
				return
			}
			pk.descs = map[string]string{}
			for _, m := range models {
				name := m.Name
				if name == "" {
					name = m.ID
				}
				pk.options = append(pk.options, modelOption{m.ID, name})
				pk.descs[m.ID] = m.Description
			}
		})
	}()
}

// modelPickerRow is a row of APIModelSelector: its label with the model
// chosen, a caption, the list's search and the models as chips.
func (a *App) modelPickerRow(c *ui.Context, p palette, key, label string, required bool, cap *caption,
	provider, apiKey string, d settings.Settings, value string, onChange func(string)) {
	pk := a.picker(key)
	if pk.provider != provider {
		pk.query = ""
	}
	if pk.provider != provider || pk.apiKey != apiKey {
		pk.apiKey = apiKey
		a.loadPicker(pk, provider, d)
	}
	// The first model, or OpenAI's preferred one, when none is chosen.
	if !pk.loading && len(pk.options) > 0 && value == "" {
		fallback := ""
		for _, o := range pk.options {
			if provider == engine.OpenAI && o.id == settings.DefaultOpenAIModel {
				fallback = o.id
			}
		}
		if fallback == "" {
			for _, o := range pk.options {
				if o.id != settings.CustomModelID {
					fallback = o.id
					break
				}
			}
		}
		if fallback != "" {
			value = fallback
			onChange(fallback)
		}
	}
	ordered := sortModelOptions(pk.options)
	var selected *modelOption
	for i := range ordered {
		if ordered[i].id == value {
			selected = &ordered[i]
		}
	}
	available := ordered
	var current *modelOption
	if value != "" && selected == nil {
		name := value
		if value == settings.CustomModelID {
			name = T("Custom Model Name")
		}
		current = &modelOption{value, name}
		available = sortModelOptions(append(slices.Clone(ordered), *current))
	}
	selectedName := ""
	if selected != nil {
		selectedName = selected.name
	} else if current != nil {
		selectedName = current.name
	}
	list := available
	if !pk.advanced {
		list = nil
		for _, o := range available {
			if !isDatedModel(o) {
				list = append(list, o)
			}
		}
	}
	visible := filterModelOptions(list, pk.query)
	custom := strings.TrimSpace(pk.query)
	canUseCustom := custom != "" && !slices.ContainsFunc(available, func(o modelOption) bool { return o.id == custom })
	choose := func(m string) {
		pk.query = ""
		onChange(m)
	}
	settingsRow(c, p, key, label, rowOpts{inline: true}, func() {
		ui.Column(c).Gap(9).MinWidth(0).Children(func() {
			ui.Row(c).Gap(12).AlignItems(ui.Baseline).Children(func() {
				ui.Column(c).MaxWidthPercent(55).Shrink(0).Children(func() { rowLabel(c, p, label, required, nil) })
				if selectedName != "" {
					titleTip(c, plainText(ui.Text(c, selectedName)).Grow(1).Basis(0).MinWidth(0).FontSize(ctlFont).LineHeight(ctlLH).
						TextColor(p.text).TextAlign(ui.End).SingleLine(), selectedName)
				}
			})
			if cap != nil {
				// .caption's 0.85em of the control's 0.95em, 4 under the
				// grid's gap.
				captionRich(c, p, cap, 11.305).Margin(4, 0, 0, 0)
			}
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				list := "basic"
				if pk.advanced {
					list = "advanced"
				}
				ui.Column(c).Shrink(0).Children(func() {
					if segmented(c, p, "list", &list, []segOpt{{id: "basic", label: T("Basic")}, {id: "advanced", label: T("Advanced")}}, T("Model list")) {
						pk.advanced = list == "advanced"
					}
				})
				box := ui.Row(c.Key("search")).Grow(1).Basis(0).MinWidth(0).Height(ctlSize).AlignItems(ui.Center)
				fieldBox(box, p, box.FocusWithin()).Children(func() {
					in := ui.TextInputBase(c.Key("in"), &pk.query).Grow(1).MinWidth(0).Padding(0, 14).FontSize(ctlFont).LineHeight(ctlLH).
						TextColor(p.text).Placeholder(T("Search or enter a model ID")).PlaceholderColor(p.placeholder).
						Label(T("Search or enter a model ID"))
					if webFont != "" {
						in.Font(webFont)
					}
					if in.Submitted() && !in.Composing() && custom != "" {
						if slices.ContainsFunc(visible, func(o modelOption) bool { return o.id == custom }) || (canUseCustom && len(visible) == 0) {
							choose(custom)
						}
					}
				})
				b := ui.Row(c.Key("refresh")).Size(ctlSize, ctlSize).Shrink(0).Center().Radius(8).Background(p.secondaryBtn).
					Cursor(ui.CursorPointer).TextColor(p.text).Focusable().Role(ui.RoleButton).Label(T("Refresh models"))
				titleTip(c, b, T("Refresh models"))
				if b.Hovered() {
					b.Background(secondaryHover(p))
				}
				b.Children(func() {
					if pk.loading {
						ui.Spinner(c).Size(14, 14)
					} else {
						ui.Icon(c, riIoRefreshSharp).Size(15, 15)
					}
				})
				if b.Clicked() && !pk.loading {
					a.loadPicker(pk, provider, d)
				}
			})
			if len(visible) > 0 {
				ui.Scroll(c.Key("options")).MaxHeight(228).Children(func() {
					cur := value
					ui.RadioGroup(c.Key("chips"), func() {
						for _, o := range visible {
							on := o.id == value
							r := ui.RadioBase(c.Key(o.id), &cur, o.id).MaxWidthPercent(100).MinHeight(ctlSize).Padding(4, 10).
								Radius(ctlSize/2).Border(cssBorder(1), borderOpaque(p)).Background(surface(p)).AlignItems(ui.Center).
								Cursor(ui.CursorPointer).FocusRing(false)
							tip := o.id
							if d := pk.descs[o.id]; d != "" {
								tip = d
							}
							titleTip(c, r, tip)
							weight := 400
							if r.Hovered() || on {
								r.Background(p.pill)
							}
							if on {
								r.BorderColor(p.text)
								weight = 600
							}
							if r.FocusVisible() {
								r.DrawOver(func(pt *ui.Painter, rc ui.Rect) {
									pt.Stroke(ui.Rect{X: rc.X - 3, Y: rc.Y - 3, W: rc.W + 6, H: rc.H + 6}, p.text, ctlSize/2+3, 2)
								})
							}
							r.Children(func() {
								plainText(ui.Text(c, o.name)).FontSize(ctlFont).FontWeight(weight).LineHeight(ctlLH).TextColor(p.text).Wrap()
							})
							if r.Changed() {
								choose(o.id)
							}
						}
					}).Row().Wrap().Gap(6).Padding(2).Label(T("API Model"))
				})
			}
			if canUseCustom {
				u := ui.Row(c.Key("use")).AlignSelf(ui.Start).MaxWidthPercent(100).MinHeight(ctlSize).Padding(4, 10).
					Radius(ctlSize/2).Border(cssBorder(1), borderOpaque(p)).Background(surface(p)).AlignItems(ui.Center).
					Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton)
				if u.Hovered() {
					u.Background(p.pill)
				}
				u.Children(func() {
					plainText(ui.Text(c, T("Use {{model}}", custom))).LetterSpacing(0).FontSize(ctlFont).LineHeight(ctlLH).TextColor(p.text).Wrap()
				})
				if u.Clicked() {
					choose(custom)
				}
			}
			if selected != nil && pk.descs[selected.id] != "" {
				plainText(ui.Text(c, pk.descs[selected.id])).FontSize(ctlFont).LineHeight(ctlLH).TextColor(p.secondary).Wrap()
			}
			if pk.err != "" {
				plainText(ui.Text(c, pk.err)).FontSize(ctlFont).LineHeight(ctlLH).TextColor(p.text).Wrap().Role(ui.RoleAlert)
			}
			if pk.notLogin {
				plainText(ui.RichText(c)).FontSize(ctlFont).LineHeight(ctlLH).TextColor(p.text).Wrap().Children(func() {
					ui.Text(c, T("Please login to ChatGPT Web")+" ")
					ui.Link(c, "Login", "https://chat.openai.com").Underline().Opacity(.8).TextColor(p.text)
				})
			}
		})
	})
}
