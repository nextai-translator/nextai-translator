package gui

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/nextai-translator/nextai-translator/desktop/internal/engine"
	"github.com/nextai-translator/nextai-translator/desktop/internal/store"
)

// The action manager, drawn as the Tauri one: a list of the actions under
// a fixed header, each row showing its Update and Delete buttons on hover,
// and the action form in a modal.

type actionsState struct {
	draft    store.Action
	editing  int64 // the action draft was loaded from; -1 for a new one
	form     bool  // the action form is open
	picker   bool  // the form's icon picker is open
	deleting store.Action
	confirm  bool // the delete confirmation is open
	pinned   bool
	err      string

	// iconInput is what the picker's search field holds, iconSearch what
	// it searched for, and iconScroll how far its grid is scrolled.
	iconInput, iconSearch string
	iconScroll            ui.ScrollState
	iconPicked            bool // an icon was just picked from the grid

	move actionMove
	// fromCreate is whether Create opened the form, wasOpen whether it was
	// open in the last frame: Base Web's modal gives the focus back to
	// what opened it as it closes.
	fromCreate, wasOpen bool
	createRing          bool // Create has the focus given back by Escape
	// overButton is the action whose row's button the pointer was over,
	// overNext the one it is over in this frame, and buttonPress the one
	// whose button a press started on.
	overButton, overNext, buttonPress int64
	scroll                            ui.ScrollState // the list's
}

// actionMove is a row being dragged to a new place in the list, as
// react-movable, which Base Web's list is, drags one: the row is hidden
// where it was and a copy of it, the ghost, follows the pointer, while the
// rows between its place and the one it would drop into make room, 300 ms
// each. Let go, the ghost glides into that place and the list is
// reordered.
type actionMove struct {
	idx        int       // the row dragged, -1 for none
	id         int64     // its action
	rect       ui.Rect   // its box as the drag began
	dx, dy     float32   // how far the ghost has gone from there
	tops, offs []float32 // the rows' tops and heights as the drag began
	after      int       // the place it would drop into, as react-movable's afterIndex
	dropAt     time.Time // when it was let go, zero while dragged
	fromX      float32   // where the ghost was let go
	fromY, toY float32   // and where it glides to
	gen        int       // tells the rows' shifts of each drag apart
	rects      []ui.Rect // each row's box in the last frame
}

// rowShift is how far row i makes room for the row dragged, as
// react-movable's animateItems moves it.
func (m *actionMove) rowShift(i int) float32 {
	if m.idx < 0 {
		return 0
	}
	needle := max(m.after, 0)
	off := m.offs[m.idx]
	switch {
	case m.idx < needle && i > m.idx && i <= needle:
		return -off
	case i < m.idx && m.idx > needle && i >= needle:
		return off
	}
	return 0
}

// afterIndex is react-movable's binarySearch: the slot of the tops that y
// falls in, -1 before the first.
func afterIndex(tops []float32, y float32) int {
	lo, hi := 0, len(tops)-1
	for lo <= hi {
		g := (lo + hi) / 2
		if g+1 >= len(tops) || tops[g] <= y && tops[g+1] >= y {
			return g
		} else if tops[g] < y && tops[g+1] < y {
			lo = g + 1
		} else {
			hi = g - 1
		}
	}
	return -1
}

// dropOffset is how far the ghost goes to rest in its new place, as
// react-movable's onEnd moves it.
func (m *actionMove) dropOffset() float32 {
	if m.after < 1 && m.idx == 0 {
		return 0
	}
	var sum float32
	if m.idx < m.after {
		for _, o := range m.offs[m.idx+1 : m.after+1] {
			sum += o
		}
		return sum
	}
	for _, o := range m.offs[max(m.after, 0):m.idx] {
		sum += o
	}
	return -sum
}

// OpenActions shows the action manager.
func (a *App) OpenActions() {
	// The Tauri app centered the window each time it showed it and
	// kept no size or position for it.
	if a.actionsWin != nil && !a.actionsWin.IsDestroyed() {
		a.actionsWin.Center()
		a.actionsWin.Show()
		focusWindow(a.actionsWin)
		return
	}
	a.actionsWin = mygo.NewWindow(framed(mygo.WindowOptions{
		Title:       "NextAI Translator Action Manager",
		Content:     ui.View(themed(a.actionsView, uiFont)),
		Width:       700,
		Height:      700,
		MinWidth:    660,
		MinHeight:   600,
		SkipTaskbar: true,
		Transparent: pageWindowClear,
	}, 30))
	a.actionsWin.Center()
	a.actionsWin.SetVisibleOnAllWorkspaces(true)
	a.track("screen_view", map[string]any{"name": "ActionManager"})
}

// editAction opens the form on act, or on a new action when act is nil.
func (a *App) editAction(act *store.Action) {
	a.act.err, a.act.picker, a.act.form = "", false, true
	a.act.iconInput, a.act.iconSearch, a.act.iconScroll = "", "", ui.ScrollState{}
	clear(textAreaHeights)
	a.act.fromCreate = false
	if act == nil {
		a.act.editing = -1
		// The Tauri picker's icon when the action names none.
		a.act.draft = store.Action{Icon: "MdMusicVideo", OutputRenderingFormat: "markdown"}
		return
	}
	a.act.editing, a.act.draft = act.ID, *act
}

func (a *App) actionsView(c *ui.Context) {
	p := pal(c)
	acts := a.Store.Actions()
	m := &a.act.move
	// The row whose button the pointer was over, as the rows' presses
	// are seen before their buttons are built.
	a.act.overButton, a.act.overNext = a.act.overNext, 0
	if m.idx >= len(acts) || m.idx >= 0 && acts[m.idx].ID != m.id {
		m.idx = -1
	}
	if len(m.rects) != len(acts) {
		m.rects = make([]ui.Rect, len(acts))
	}
	// The list scrolls the Tauri page, which gives its bar's gutter up,
	// but while a modal is open: Base Web's modal locks the page's scroll
	// and the page takes the gutter back.
	g, locked := pageGutter(&a.act.scroll), a.act.form || a.act.confirm
	if locked {
		g = 0
	}
	ui.Column(c).Fill().TextColor(p.text).CaretColor(p.text).Children(func() {
		pageBackdrop(c, p.bg, g)
		sc := pageScroll(ui.Scroll(c.Key("action-list")).Grow(1), &a.act.scroll)
		if locked {
			sc.Scrollbars(false)
		}
		sc.Children(func() {
			ui.Column(c).Padding(124, 20+g, 34, 20).Children(func() {
				for i, act := range acts {
					a.actionRow(c, p, i, act)
				}
			})
		})
		if !locked {
			pageArrows(c, sc, &a.act.scroll)
		}
		a.actionGhost(c, p, acts)
	})
	a.actionsHeader(c, p, g)
	if overlayTitleBar {
		a.actionsPin(c, p)
	}
	a.actionForm(c, p)
	a.deleteActionDialog(c, p)
}

func (a *App) actionsHeader(c *ui.Context, p palette, g float32) {
	bg := ui.RGBA(255, 255, 255, .65)
	if p.dark {
		bg = ui.RGBA(31, 31, 31, .65)
	}
	title := p.text
	if p.dark {
		title = p.secondary
	}
	ui.Row(c).Absolute().Top(0).Left(0).Right(g).Height(89).Padding(40, 24, 20, 24).Gap(12).
		AlignItems(ui.Start).Material(frosted{20, bg}).BorderWidth(0, 0, 1, 0).BorderColor(p.line).DragWindow().Children(func() {
		ui.Row(c).Height(22.4).Margin(2.8, 0, 0, 0).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Image(c, logo).Size(16, 16)
			// The page's font, as the header is a plain div.
			plainText(ui.Text(c, T("Action Manager"))).FontSize(14).FontWeight(600).LineHeight(22.4 / 14).
				TextColor(title).SingleLine()
		})
		ui.Spacer(c)
		create := miniButton(c, p, "create", nil, T("Create"))
		if a.act.wasOpen && !a.act.form && a.act.fromCreate {
			// The browser shows the focus given back when Escape closed the
			// modal and the keyboard was in use before it (:focus-visible):
			// after Tab or Enter, not after a click on Create.
			create.Focus()
			a.act.createRing = c.KeyDown(ui.KeyEscape) && create.FocusVisible()
		}
		if !create.Focused() {
			a.act.createRing = false
		} else if a.act.createRing {
			create.InsetShadow(0, 0, 0, 3, bwAccent)
		}
		a.act.wasOpen = a.act.form
		if create.Clicked() {
			a.editAction(nil)
			a.act.fromCreate = true
		}
	})
}

func (a *App) actionsPin(c *ui.Context, p palette) {
	windowPin(c, p, &a.act.pinned, a.actionsWin)
}

// miniButton is Base Web's mini primary button, with an optional 12px
// icon before its label.
func miniButton(c *ui.Context, p palette, key string, icon *ui.SVG, label string) ui.Element {
	b := ui.Row(c.Key(key)).Height(28).Padding(6, 8).Gap(12).Radius(4).AlignItems(ui.Center).
		Background(p.primaryBg).TextColor(p.primaryFg).Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(label).
		FocusRing(false)
	bwPrimary(b, p, false)
	if b.FocusVisible() {
		// Base Web's ring of a button focused from the keyboard: 3px of
		// the accent inside it, as on Create as a modal closes by Escape.
		b.InsetShadow(0, 0, 0, 3, bwAccent)
	}
	b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(12, 12)
		}
		ui.Text(c, label).FontSize(12).FontWeight(500).LineHeight(16.0 / 12).SingleLine()
	})
	return b
}

// disabledMiniButton is a mini button that takes no clicks.
func disabledMiniButton(c *ui.Context, p palette, key string, icon *ui.SVG, label string) ui.Element {
	bg, fg := ui.RGB(243, 243, 243), ui.RGB(166, 166, 166)
	if p.dark {
		bg, fg = ui.RGB(41, 41, 41), ui.RGB(84, 84, 84)
	}
	return ui.Row(c.Key(key)).Height(28).Padding(6, 8).Gap(12).Radius(4).AlignItems(ui.Center).
		Background(bg).TextColor(fg).Cursor(ui.CursorNotAllowed).Label(label).Children(func() {
		ui.Icon(c, icon).Size(12, 12)
		ui.Text(c, label).FontSize(12).FontWeight(500).LineHeight(16.0 / 12).SingleLine()
	})
}

func (a *App) actionRow(c *ui.Context, p palette, i int, act store.Action) {
	m := &a.act.move
	row := ui.Row(c.Key(act.ID)).Padding(16).Border(2, ui.RGBA(0, 0, 0, 0)).AlignItems(ui.Center).Cursor(ui.CursorGrab)
	m.rects[i] = row.LayoutBounds()
	dx, dy, pressed := row.Dragged()
	// react-movable lifts the row as it is pressed, anywhere but on its
	// buttons, disabled ones too: a press that starts on one is theirs
	// until it ends.
	if pressed && m.idx < 0 && a.act.overButton == act.ID {
		a.act.buttonPress = act.ID
	} else if !pressed && a.act.buttonPress == act.ID {
		a.act.buttonPress = 0
	}
	if pressed && m.idx < 0 && a.act.buttonPress != act.ID {
		m.idx, m.id, m.rect, m.dx, m.dy, m.dropAt = i, act.ID, m.rects[i], 0, 0, time.Time{}
		m.tops, m.offs = make([]float32, len(m.rects)), make([]float32, len(m.rects))
		for k, r := range m.rects {
			m.tops[k], m.offs[k] = r.Y, r.H
		}
		m.after, m.gen = i, m.gen+1
	}
	if m.idx == i && m.dropAt.IsZero() {
		if pressed {
			m.dx, m.dy = m.dx+dx, m.dy+dy
			m.after = afterIndex(m.tops, m.rect.Y+m.dy+m.rect.H/2)
		} else {
			m.dropAt, m.fromX, m.fromY, m.toY = c.Now(), m.dx, m.dy, m.dropOffset()
		}
	}
	// The rows between make room, as react-movable's transition on
	// transform does, in CSS's ease; a new drag's start where they are.
	shift := row.AnimateWith(m.gen, m.rowShift(i), 300*time.Millisecond, cssEase)
	if shift != 0 {
		row.Translate(0, shift)
	}
	// Base Web's item borders on hover alone, and the row's buttons show
	// only then: the focus coming back to Update as a modal closes shows
	// neither, as the browser cannot focus a button not displayed.
	hot := row.Hovered() && m.idx < 0
	if hot {
		row.BorderColor(p.text)
	}
	if m.idx == i {
		// Hidden while its ghost moves, the list's cursor grabbing.
		row.Opacity(0).Cursor(ui.CursorGrabbing)
	}
	row.Children(func() { a.actionRowContent(c, p, act, hot) })
}

// actionRowContent is what a row of the list shows: its grip, the action,
// and its Update and Delete buttons while hot.
func (a *App) actionRowContent(c *ui.Context, p palette, act store.Action, hot bool) {
	ui.Icon(c, iconGrab).Size(24, 24).Margin(0, 16, 0, 0).TextColor(ui.RGB(204, 204, 204))
	ui.Row(c).Grow(1).Basis(0).Gap(20).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Basis(0).Gap(2).Children(func() { a.actionContent(c, p, act) })
		if !hot {
			return
		}
		ui.Row(c).Gap(10).Children(func() {
			up := miniButton(c, p, "update", iconFiEdit, T("Update"))
			if up.Clicked() {
				a.editAction(&act)
			}
			var del ui.Element
			if act.Builtin() {
				del = disabledMiniButton(c, p, "delete", iconRiDeleteBin, T("Delete"))
			} else if del = miniButton(c, p, "delete", iconRiDeleteBin, T("Delete")); del.Clicked() {
				a.act.deleting, a.act.confirm = act, true
			}
			if up.Hovered() || del.Hovered() {
				a.act.overNext = act.ID
			}
		})
	})
}

// actionGhost draws the row dragged where the pointer has taken it, as
// Base Web's dragged item: its border in the primary color, a shadow
// under it, and its background, overridden in the Tauri app, clear. Let
// go, it glides into its new place along react-movable's curve, and the
// list takes its new order as it gets there.
func (a *App) actionGhost(c *ui.Context, p palette, acts []store.Action) {
	m := &a.act.move
	if m.idx < 0 {
		return
	}
	x, y := m.dx, m.dy
	if !m.dropAt.IsZero() {
		t := float32(c.Now().Sub(m.dropAt)) / float32(300*time.Millisecond)
		if t >= 1 {
			if to := max(m.after, 0); to != m.idx {
				_ = a.Store.MoveAction(m.id, to)
			}
			m.idx, m.gen = -1, m.gen+1
			return
		}
		e := dropEase(t)
		x, y = m.fromX*(1-e), m.fromY+(m.toY-m.fromY)*e
		c.AnimationFrame()
	}
	r := m.rect
	ui.Row(c.Key("ghost")).Absolute().Left(r.X+x).Top(r.Y+y).Width(r.W).Height(r.H).Padding(16).
		Border(2, p.text).AlignItems(ui.Center).Shadow(0, 2, 6, 0, ui.RGBA(0, 0, 0, .32)).Cursor(ui.CursorGrabbing).
		Children(func() { a.actionRowContent(c, p, acts[m.idx], false) })
}

// dropEase is react-movable's drop.
var dropEase = ui.CubicBezier(.2, 1, .1, 1)

// actionContent is the action's name, prompts and stamps: divs in Base
// Web's List, in its font, with the page's letter spacing.
func (a *App) actionContent(c *ui.Context, p palette, act store.Action) {
	ui.Row(c).Height(26).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, actionIcon(act.Icon)).Size(16, 16)
		ui.Text(c, actionLabel(act)).LetterSpacing(pageSpacing).FontSize(16).LineHeight(24.0 / 16).SingleLine()
		if act.Builtin() {
			ui.Row(c).Height(26).Padding(1, 4).Radius(2).Background(p.pill).Children(func() {
				ui.Text(c, T("built-in")).LetterSpacing(pageSpacing).FontSize(12).LineHeight(2).SingleLine()
			})
		}
	})
	ui.Column(c).Gap(3).TextColor(p.secondary).Children(func() {
		for _, s := range []string{act.RolePrompt, act.CommandPrompt} {
			if s == "" {
				ui.Column(c)
				continue
			}
			// -webkit-line-clamp: 2 in a 400px column.
			ui.Text(c, s).LetterSpacing(pageSpacing).FontSize(12).LineHeight(1.5).MaxWidth(400).MaxLines(2)
		}
	})
	if act.Provider != "" {
		label := act.Provider
		if act.APIModel != "" {
			label += " / " + act.APIModel
		}
		ui.Row(c).Margin(2, 0, 0, 0).Padding(1, 6).Radius(6).Background(p.pill).AlignSelf(ui.Start).Children(func() {
			ui.Text(c, label).LetterSpacing(pageSpacing).FontSize(11).TextColor(p.secondary).SingleLine()
		})
	}
	ui.Text(c, T("Created at")+" "+formatStamp(act.CreatedAt)).LetterSpacing(pageSpacing).FontSize(12).LineHeight(2).TextColor(p.secondary).SingleLine()
}

// formatStamp spells a stamp in milliseconds as the Tauri app does.
func formatStamp(ms string) string {
	n, err := strconv.ParseInt(ms, 10, 64)
	if err != nil {
		return ms
	}
	return time.UnixMilli(n).Format("2006-01-02 15:04:05")
}

// modal is Base Web's default modal: 500 wide, in the middle of the window
// and 16 from its edges at most, its content scrolling, with a close button
// at its corner.
func modal(c *ui.Context, p palette, key string, open *bool, title string, body func()) {
	// Base Web's modalCloseColor and modalCloseColorHover.
	bg, closeCol, closeHot := p.bg, p.text, ui.RGB(84, 84, 84)
	if p.dark {
		closeCol, closeHot = ui.RGB(107, 107, 107), ui.RGB(84, 84, 84)
	}
	modalLayer(c, p, key, open, func(float32) ui.Element {
		return modalCard(c, bg, closeCol, closeHot, open, title, body)
	})
}

// modalLayer is Base Web's modal without its card: card builds the card,
// at most maxWidth wide, which it centers.
func modalLayer(c *ui.Context, p palette, key string, open *bool, card func(maxWidth float32) ui.Element) {
	w, h := c.Size()
	if !*open {
		delete(modalScrolls, key)
		return
	}
	st := modalScrolls[key]
	if st == nil {
		st = new(ui.ScrollState)
		modalScrolls[key] = st
	}
	ui.DialogBase(c.Key(key), open, func(backdrop, panel ui.Element) {
		// Base Web's layers are outside the page's div, with no letter
		// spacing.
		kept := pageSpacing
		pageSpacing = 0
		defer func() { pageSpacing = kept }()
		// Base Web's modal is a layer over the window that scrolls, with
		// the browser's bar at its right while the card is taller than
		// the window, and in it the dimmed container that centers the
		// card, 16 from its top and bottom when taller. A press on the
		// container, outside the card, closes it.
		gutter := modalGutter(st)
		// The browser composites the layer on its own, and draws its text
		// in grayscale.
		panel.Width(w).Height(h).TextColor(p.text).CaretColor(p.text).GrayscaleText()
		sc := ui.Scroll(c.Key("body")).Width(w).Height(h).TrackScroll(st)
		if gutter > 0 {
			browserBars(sc, ui.Color{})
		}
		sc.Children(func() {
			// The bar is outside the layer's content: the card's shadow
			// stops short of it.
			dim := ui.Column(c.Key("dim")).Width(w - gutter).MinHeight(h).Justify(ui.Center).AlignItems(ui.Center).
				Background(ui.RGBA(0, 0, 0, .5)).ClipX()
			dim.Children(func() {
				card := card(max(0, w-gutter-32))
				if dim.PressedInside() && !card.PressedInside() {
					*open = false
				}
			})
		})
		if gutter > 0 {
			browserBarArrows(c, true, false, ui.Color{})
		}
	})
}

// modalScrolls are how far each modal is scrolled, from its top as it
// opens.
var modalScrolls = map[string]*ui.ScrollState{}

// modalGutter is how much of the window's width the modal layer's bar
// takes, which the dim leaves clear.
func modalGutter(s *ui.ScrollState) float32 {
	if mygoGOOS != "windows" || s.MaxY < .5 {
		return 0
	}
	return browserBarWidth
}

// modalCard is the modal's card: its title, body and close button, a 10px
// cross in a 24px button 12 from the corner.
func modalCard(c *ui.Context, bg, closeCol, closeHot ui.Color, open *bool, title string, body func()) ui.Element {
	card := ui.Column(c.Key("card")).Width(500).Margin(16).Background(bg).Radius(16)
	card.Children(func() {
		ui.Text(c, title).Margin(32, 32, 16, 24).FontSize(20).FontWeight(700).LineHeight(1.4).LetterSpacing(pageSpacing).Wrap()
		ui.Column(c).Margin(0, 24, 20, 24).Children(body)
		b := ui.Row(c.Key("close")).Absolute().Top(12).Right(12).Size(24, 24).Center().
			Cursor(ui.CursorPointer).TextColor(closeCol).Label(T("Close"))
		if b.Hovered() {
			b.TextColor(closeHot)
		}
		b.Children(func() { ui.Icon(c, iconModalClose).Size(10, 10) })
		if b.Clicked() {
			*open = false
		}
	})
	return card
}

func (a *App) actionForm(c *ui.Context, p palette) {
	title := T("Create sth", T("Action"))
	if a.act.editing > 0 {
		title = T("Update sth", T("Action"))
	}
	key := "action-form" + itoa(a.act.editing)
	modal(c, p, key, &a.act.form, title, func() {
		d := &a.act.draft
		if !d.Builtin() {
			formItem(c, p, T("Name"), true, nil, func() { formInput(c, p, "name", &d.Name, false, nil, "") })
			formItem(c, p, T("Icon"), true, nil, func() { a.iconPicker(c, p, &d.Icon) })
			formItem(c, p, T("Role Prompt")+" (Optional)", false, nil, func() {
				formTextAreaResizable(c, p, "role", &d.RolePrompt, 96)
				promptCaption(c, p, []string{
					T("Role prompt indicates what role the action represents."),
					T("Role prompt example: You are a translator."),
				}, false)
			})
			formItem(c, p, T("Command Prompt"), true, nil, func() {
				formTextAreaResizable(c, p, "command", &d.CommandPrompt, 96)
				promptCaption(c, p, []string{
					T("Command prompt indicates what command should be issued to the role represented by the action when the action is executed."),
					T("Command prompt example: Please translate the following text from ${sourceLang} to ${targetLang}."),
				}, true)
			})
			formItem(c, p, T("Output rendering format"), false, nil, func() {
				// Base Web's clear button shows, but the Tauri app took only
				// a chosen format, so clearing kept it.
				kept := d.OutputRenderingFormat
				formSelectLook(c, p, "format", &d.OutputRenderingFormat, []string{"text", "markdown", "latex"},
					[]string{"Text", "Markdown", "LaTeX"}, nil, selectLook{height: 48, fontSize: 16, clearable: true, searchable: true})
				if d.OutputRenderingFormat == "" {
					d.OutputRenderingFormat = kept
				}
			})
		}
		formItem(c, p, T("Action Provider")+" (Optional)", false, nil, func() {
			formSelectLook(c, p, "provider", &d.Provider, menuProviders, providerLabels(),
				func(v string) { providerIcon(c, p, v) }, selectLook{height: 36, fontSize: 14, placeholder: T("Select...")})
		})
		if d.Provider != "" {
			formItem(c, p, T("Action Model")+" (Optional)", false, nil, func() {
				formInput(c, p, "model", &d.APIModel, false, nil, "e.g. claude-sonnet-4-20250514")
			})
		}
		if d.Provider == engine.Claude {
			on := d.Thinking != nil && *d.Thinking
			formItem(c, p, T("Enable Extended Thinking"), false, nil, func() {
				if formCheckboxLabel(c, p, "thinking", &on, T("Enable"), 13) {
					d.Thinking = &on
				}
			})
			if on {
				if d.ThinkingLevel == "" {
					d.ThinkingLevel = "medium"
				}
				formItem(c, p, T("Thinking Level"), false, nil, func() {
					formSelect(c, p, "thinking-level", &d.ThinkingLevel, []string{"low", "medium", "high"},
						[]string{T("Low"), T("Medium"), T("High")}, nil, false)
				})
			}
		}
		if a.act.err != "" {
			ui.Text(c, a.act.err).Margin(0, 0, 12, 0).FontSize(14).TextColor(p.errText).Wrap()
		}
		ui.Row(c).Children(func() {
			ui.Spacer(c)
			b := ui.Row(c.Key("submit")).Height(36).Padding(10, 12).Radius(8).AlignItems(ui.Center).
				Background(p.primaryBg).TextColor(p.primaryFg).Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton)
			bwPrimary(b, p, false)
			b.Children(func() {
				ui.Text(c, T("Submit")).FontSize(14).FontWeight(500).LineHeight(16.0 / 14).SingleLine()
			})
			if b.Clicked() {
				a.saveAction()
			}
		})
	})
}

// promptCaption is the help under a prompt: its lines, then its
// placeholders, each in a square-bulleted list.
func promptCaption(c *ui.Context, p palette, lines []string, withText bool) {
	green := ui.RGB(3, 112, 60)
	if p.dark {
		green = ui.RGB(4, 136, 72)
	}
	holders := [][2]string{
		{"${sourceLang}", T("represents the source language")},
		{"${targetLang}", T("represents the target language")},
	}
	if withText {
		holders = append(holders, [2]string{"${text}", T("represents the original text, which is usually not needed inside the prompt because it is automatically injected")})
	}
	ui.Column(c).Margin(8, 0, 0, 0).TextColor(p.secondary).Children(func() {
		for _, l := range append(lines, T("Placeholders")+":") {
			// A word joiner keeps "${" together as the browser does.
			ui.Text(c, strings.ReplaceAll(l, "${", "$\u2060{")).FontSize(12).LineHeight(1.8).Wrap()
		}
		ui.Column(c).Margin(10, 0, 0, 0).Children(func() {
			for _, h := range holders {
				ui.Row(c).AlignItems(ui.Start).Children(func() {
					ui.Row(c).Width(20).Height(21.6).AlignItems(ui.Center).Children(func() {
						ui.Column(c).Margin(0, 0, 0, 5).Size(4.5, 4.5).Background(p.secondary)
					})
					ui.RichText(c).Grow(1).Basis(0).FontSize(12).LineHeight(1.8).Wrap().Children(func() {
						ui.Text(c, h[0]).TextColor(green)
						ui.Text(c, " "+h[1])
					})
				})
			}
		})
	})
}

// iconPicker is the form's icon: a mini button showing it, opening a grid
// of the icons to pick from.
func (a *App) iconPicker(c *ui.Context, p palette, value *string) {
	b := ui.Row(c.Key("icon")).Size(32, 28).Radius(4).Center().AlignSelf(ui.Start).
		Background(p.primaryBg).TextColor(p.primaryFg).Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(T("Icon"))
	bwPrimary(b, p, false)
	b.Children(func() { ui.Icon(c, actionIcon(*value)).Size(16, 16) })
	if a.act.iconPicked {
		// The cell picked went with the grid, and the focus with it, which
		// leaves the form's name field unfocused, as in the browser.
		a.act.iconPicked = false
		b.Focus()
	}
	if b.Clicked() {
		a.act.picker = !a.act.picker
	}
	if !a.act.picker {
		return
	}
	// The Tauri picker: a search field and button over a 400×250 grid of
	// every icon, ten to a row in 40 DIP cells, each a mini button,
	// secondary or primary for the one picked.
	ui.Column(c).Padding(20, 5).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Margin(0, 0, 10, 0).Children(func() {
			row := ui.Row(c.Key("icon-search")).Width(200).Height(32).AlignItems(ui.Center).Radius(4)
			fieldBox(row, p, row.FocusWithin()).Radius(4).Children(func() {
				in := ui.TextInputBase(c.Key("in"), &a.act.iconInput).Grow(1).Padding(4, 14).FontSize(12).LineHeight(20.0 / 12).
					TextColor(p.text).Placeholder("Search Icon").PlaceholderColor(p.placeholder)
				if in.Submitted() {
					a.act.iconSearch = a.act.iconInput
				}
			})
			b := ui.Row(c.Key("icon-search-go")).Height(28).Padding(6, 8).Radius(4).AlignItems(ui.Center).
				Background(p.secondaryBtn).TextColor(p.text).Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton)
			if b.Hovered() {
				b.Background(secondaryHover(p))
			}
			b.Children(func() {
				ui.Text(c, T("Search")).FontSize(12).FontWeight(500).LineHeight(16.0 / 12).SingleLine()
			})
			if b.Clicked() {
				a.act.iconSearch = a.act.iconInput
			}
		})
		a.iconGrid(c, p, value)
	})
}

// iconGrid is the picker's grid: react-window's, as many rows as the
// icons' count over ten rounds to, which only draws the rows in view, in
// the browser's bars.
func (a *App) iconGrid(c *ui.Context, p palette, value *string) {
	const cell, cols, w, h = 40, 10, 400, 250
	names := mdIconNames(a.act.iconSearch)
	rows := int(math.Round(float64(len(names)) / cols))
	cw, ch := float32(cols*cell), float32(rows*cell)
	bars := ch > h
	if bars {
		// The bars take from the view, as the browser's do, which MyGo's
		// float over.
		cw, ch = cw+browserBarWidth, ch+browserBarWidth
	}
	st := &a.act.iconScroll
	ui.Box(c).Size(w, h).Children(func() {
		sc := ui.ScrollBoth(c.Key("icons")).Size(w, h).TrackScroll(st)
		if bars {
			browserBars(sc, p.bg)
		}
		sc.Children(func() {
			ui.Box(c).Size(cw, ch).Children(func() {
				from := max(int(st.Y/cell)-1, 0)
				to := min(int((st.Y+h)/cell)+1, rows-1)
				for r := from; r <= to; r++ {
					for col := range cols {
						i := r*cols + col
						if i >= len(names) {
							break
						}
						name := names[i]
						ib := ui.Row(c.Key(name)).Absolute().Left(float32(col*cell)).Top(float32(r*cell)).Size(32, 28).Radius(4).Center().
							Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(name)
						bg, fg, hover := p.secondaryBtn, p.text, secondaryHover(p)
						if name == *value {
							bg, fg, hover = p.primaryBg, p.primaryFg, primaryHover(p)
						}
						ib.Background(bg).TextColor(fg)
						if ib.Hovered() {
							ib.Background(hover)
						}
						ib.Children(func() { ui.Icon(c, actionIcon(name)).Size(16, 16) })
						if ib.Clicked() {
							*value, a.act.picker, a.act.iconPicked = name, false, true
						}
					}
				}
			})
		})
		if bars {
			browserBarArrows(c, true, true, p.bg)
		}
	})
}

func (a *App) deleteActionDialog(c *ui.Context, p palette) {
	modal(c, p, "delete-action", &a.act.confirm, T("Delete sth", T("Action")), func() {
		ui.Text(c, T("Are you sure to delete sth?", T("Action")+" "+a.act.deleting.Name)).
			FontSize(14).LineHeight(20.0 / 14).TextColor(p.secondary).Wrap()
		// ModalFooter: 20 over it, shared with ModalBody's under, and 12
		// of padding over and under its buttons, the card's 20 under the
		// body replaced.
		ui.Row(c).Margin(32, 0, -8, 0).Gap(12).Children(func() {
			ui.Spacer(c)
			cancel := ui.Row(c.Key("cancel")).Height(36).Padding(10, 12).Radius(8).AlignItems(ui.Center).
				Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton)
			if cancel.Hovered() {
				cancel.Background(p.secondaryBtn)
			}
			cancel.Children(func() { ui.Text(c, T("Cancel")).FontSize(14).FontWeight(500).SingleLine() })
			if cancel.Clicked() {
				a.act.confirm = false
			}
			ok := ui.Row(c.Key("ok")).Height(36).Padding(10, 12).Radius(8).AlignItems(ui.Center).
				Background(p.primaryBg).TextColor(p.primaryFg).Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton)
			bwPrimary(ok, p, false)
			ok.Children(func() { ui.Text(c, T("Ok")).FontSize(14).FontWeight(500).SingleLine() })
			if ok.Clicked() {
				_ = a.Store.DeleteAction(a.act.deleting.ID)
				a.act.confirm = false
			}
		})
	})
}

func (a *App) saveAction() {
	d := a.act.draft
	if !d.Builtin() && (strings.TrimSpace(d.Name) == "" || strings.TrimSpace(d.CommandPrompt) == "") {
		a.act.err = T("Name") + ", " + T("Command Prompt") + ": " + T("Required")
		return
	}
	var err error
	if a.act.editing < 0 {
		_, err = a.Store.CreateAction(d)
	} else {
		_, err = a.Store.UpdateAction(d)
	}
	if err != nil {
		a.act.err = err.Error()
		return
	}
	a.act.form, a.act.err = false, ""
}

var (
	// Base Web's Grab, the list's drag handle.
	iconGrab = svg(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><rect fill="currentColor" x="4" y="8" width="16" height="2" rx="1"/><rect fill="currentColor" x="4" y="14" width="16" height="2" rx="1"/></svg>`)
	// The modal's close button.
	iconModalClose  = svg(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10" viewBox="0 0 10 10"><path fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" d="M9 1L5 5M1 9L5 5M5 5L1 1M5 5L9 9"/></svg>`)
	iconFiEdit      = svg(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M11 4H4a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"/><path d="M18.5 2.5a2.121 2.121 0 0 1 3 3L12 15l-4 1 1-4 9.5-9.5z"/></svg>`)
	iconRiDeleteBin = svg(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path fill="currentColor" d="M17 6h5v2h-2v13a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V8H2V6h5V3a1 1 0 0 1 1-1h8a1 1 0 0 1 1 1v3Zm1 2H6v12h12V8Zm-9 3h2v6H9v-6Zm4 0h2v6h-2v-6ZM9 4v2h6V4H9Z"/></svg>`)
)
