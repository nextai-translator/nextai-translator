package gui

import (
	_ "embed"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
	"github.com/nextai-translator/nextai-translator/desktop/internal/sys"
)

// pageTheme is the theme setting where only the pages take it ("light" or
// "dark"); anything else follows the system.
var pageTheme atomic.Value

// uiFont is the family the Tauri app's Base Web controls are drawn in
// (system-ui) where it is not MyGo's default, as on a Chinese Windows; ""
// elsewhere. The windows of Base Web's controls take it, and their plain
// text webFont.
var uiFont = sys.UIFont()

// webFont is the family of the Tauri app's text outside Base Web's
// controls ("Inter", -apple-system, ... "Segoe UI") where uiFont is set;
// "" elsewhere, where both are the system's.
var webFont = func() string {
	if uiFont == "" {
		return ""
	}
	return "Segoe UI"
}()

// bodyFont is the family of text the Tauri app styles nowhere, as in
// Base Web's layers outside the page: WebView2's default, 16px.
var bodyFont = sys.BodyFont()

// pageSpacing is the Tauri page's letter spacing, -0.01em of its 14px,
// which its divs inherit and its buttons, inputs and popups do not. It is
// 0 while a modal draws (modal): Base Web's layers are outside the page.
var pageSpacing float32 = -.14

// plainText draws e in the Tauri app's page font and spacing rather than
// its controls'.
func plainText(e ui.Element) ui.Element {
	if webFont != "" {
		e.Font(webFont)
	}
	return e.LetterSpacing(pageSpacing)
}

// buttonFont is the family a webview draws a <button> in that sets none,
// which does not inherit the page's: Arial in WebView2, the system's in
// WebKit.
var buttonFont = func() string {
	if runtime.GOOS == "windows" {
		return "Arial"
	}
	return "system-ui"
}()

// webMono is the family the Tauri app's webview draws CSS monospace in:
// Consolas in WebView2, Menlo in WebKit on macOS; fontconfig's
// monospace, as MyGo's, in WebKitGTK.
var webMono = func() string {
	switch runtime.GOOS {
	case "windows":
		return "Consolas"
	case "darwin":
		return "Menlo"
	}
	return "monospace"
}()

// themed builds view in the theme setting's appearance where the system's
// differs from it, and in font, where not "".
func themed(view func(c *ui.Context), font string) func(c *ui.Context) {
	var made *ui.Theme
	return func(c *ui.Context) {
		sysTheme := c.Theme()
		t := *sysTheme
		want, _ := pageTheme.Load().(string)
		if dark := want == "dark"; (dark || want == "light") && t.Dark != dark {
			if dark {
				t = *ui.DarkTheme()
			} else {
				t = *ui.LightTheme()
			}
			if scale := c.Preferences().TextScale; scale > 0 {
				t.FontSize *= scale
			}
		}
		if font != "" && t.Font == "" {
			t.Font = font
		}
		// The Tauri app's tooltips are Base Web's StatefulTooltip, which
		// shows after the pointer rests 200ms (onMouseEnterDelay), stays
		// 200ms after it leaves (onMouseLeaveDelay), and always waits again
		// for the next one.
		t.TooltipDelay = bwTipDelay
		t.TooltipHideDelay = bwTipHideDelay
		t.TooltipWarm = -1
		if t != *sysTheme {
			// A theme stays the same one while it does not change.
			if made == nil || *made != t {
				made = &t
			}
			c.SetTheme(made)
		}
		view(c)
	}
}

// Tooltip delays: bwTipDelay is Base Web's onMouseEnterDelay default, and
// titleTipDelay that of a title attribute's tip in Chromium
// (kDefaultShowTooltipDelay) and GTK (gtk-tooltip-timeout).
const (
	bwTipDelay     = 200 * time.Millisecond
	bwTipHideDelay = 200 * time.Millisecond
	titleTipDelay  = 500 * time.Millisecond
)

// withTipDelay builds fn, whose tooltips show after the pointer rests d on
// their anchors instead of the window's delay. A title tip (d ==
// titleTipDelay) hides as soon as the pointer leaves, as the browser's do.
func withTipDelay(c *ui.Context, d time.Duration, fn func()) {
	old := c.Theme()
	hide := old.TooltipHideDelay
	if d == titleTipDelay {
		hide = 0
	}
	if old.TooltipDelay == d && old.TooltipHideDelay == hide {
		fn()
		return
	}
	t := *old
	t.TooltipDelay = d
	t.TooltipHideDelay = hide
	c.SetTheme(&t)
	defer c.SetTheme(old)
	fn()
}

// titleTip gives e the tip of a title attribute: text as the Tauri app's
// title, after titleTipDelay.
func titleTip(c *ui.Context, e ui.Element, text string) ui.Element {
	withTipDelay(c, titleTipDelay, func() { e.Tooltip(text) })
	return e
}

// palette holds the Tauri app's colors (Base Web's light and dark themes as
// the Tauri app sets them up), so the windows look the same.
type palette struct {
	dark bool

	bg      ui.Color // window
	header  ui.Color // translator header, over the page
	line    ui.Color // dividers
	control ui.Color // selects, inputs at rest
	input   ui.Color // inputs with the focus
	focus   ui.Color // focused input border

	text      ui.Color // contentPrimary
	body      ui.Color // translated text
	secondary ui.Color // contentSecondary
	tertiary  ui.Color // contentTertiary
	// placeholder is Base Web's inputPlaceholder, gray500 in both themes.
	placeholder ui.Color
	faint       ui.Color // "Powered by"

	primaryBg, primaryFg ui.Color // primary button
	secondaryBtn         ui.Color // secondary button
	pill                 ui.Color // backgroundTertiary
	hover                ui.Color // icon button hover
	menu                 ui.Color // popovers
	menuHover            ui.Color

	errText, errBg ui.Color
}

func pal(c *ui.Context) palette {
	if c.Theme().Dark {
		return palette{
			dark:         true,
			bg:           ui.RGB(20, 20, 20),
			header:       ui.RGBA(31, 31, 31, .65),
			line:         ui.RGBA(255, 255, 255, .06),
			control:      ui.RGB(41, 41, 41),
			input:        ui.RGB(51, 51, 51),
			focus:        ui.RGB(226, 226, 226),
			text:         ui.RGB(255, 255, 255),
			body:         ui.RGB(203, 203, 203),
			secondary:    ui.RGB(203, 203, 203),
			tertiary:     ui.RGB(175, 175, 175),
			placeholder:  ui.RGB(107, 107, 107),
			faint:        ui.RGB(84, 84, 84),
			primaryBg:    ui.RGB(226, 226, 226),
			primaryFg:    ui.RGB(0, 0, 0),
			secondaryBtn: ui.RGB(51, 51, 51),
			pill:         ui.RGB(51, 51, 51),
			hover:        ui.RGBA(255, 255, 255, .08),
			menu:         ui.RGB(31, 31, 31),
			menuHover:    ui.RGB(51, 51, 51),
			errText:      ui.RGB(252, 165, 165),
			errBg:        ui.RGBA(220, 38, 38, .1),
		}
	}
	return palette{
		bg:           ui.RGB(255, 255, 255),
		header:       ui.RGBA(255, 255, 255, .65),
		line:         ui.RGBA(0, 0, 0, .06),
		control:      ui.RGB(238, 238, 238),
		input:        ui.RGB(246, 246, 246),
		focus:        ui.RGB(0, 0, 0),
		text:         ui.RGB(0, 0, 0),
		body:         ui.RGB(0, 0, 0),
		secondary:    ui.RGB(84, 84, 84),
		tertiary:     ui.RGB(107, 107, 107),
		placeholder:  ui.RGB(107, 107, 107),
		faint:        ui.RGB(175, 175, 175),
		primaryBg:    ui.RGB(0, 0, 0),
		primaryFg:    ui.RGB(255, 255, 255),
		secondaryBtn: ui.RGB(238, 238, 238),
		pill:         ui.RGB(238, 238, 238),
		hover:        ui.RGBA(0, 0, 0, .05),
		menu:         ui.RGB(255, 255, 255),
		menuHover:    ui.RGB(246, 246, 246),
		errText:      ui.RGB(220, 38, 38),
		errBg:        ui.RGBA(220, 38, 38, .05),
	}
}

// frosted is CSS's backdrop-filter: blur(radius) under a background,
// tint: what is painted under the element shows through it blurred, the
// tint over it. It fills an element in place of its Background.
type frosted struct {
	radius float32
	tint   ui.Color
}

func (f frosted) PaintMaterial(p *ui.Painter, box ui.Rect, radii [4]float32) {
	glass.Blur{Radius: f.radius}.PaintMaterial(p, box, radii)
	if f.tint.A > 0 {
		p.FillRadii(box, radii, f.tint)
	}
}

// The Tauri pages scroll the document, with index.html's thin bar
// (scrollbar-color rgba(0,0,0,.15) on a transparent track). On Windows,
// WebView2 draws it in a 10 DIP gutter the page gives up while it
// overflows: a 6 DIP pill 2 DIPs in from either side, between an arrow at
// each end, in both themes, which turns solid grey while the pointer is
// over it or drags it. The other systems' web views lay their bars over
// the page, as MyGo does.
const pageGutterWidth = 10

var (
	pageBarColor = ui.RGBA(0, 0, 0, .15)
	pageBarHover = ui.RGB(90, 90, 90)
	pageArrowUp  = svg(`<svg viewBox="0 0 7 4.2" xmlns="http://www.w3.org/2000/svg"><path fill="currentColor" d="M3.5 0 7 4.2H0z"/></svg>`)
	pageArrowDn  = svg(`<svg viewBox="0 0 7 4.2" xmlns="http://www.w3.org/2000/svg"><path fill="currentColor" d="M0 0h7L3.5 4.2z"/></svg>`)
)

// pageSeeThrough is whether a Tauri page window shows the desktop through
// its scroll bar's gutter: the Tauri app made every window transparent and
// left the document's background transparent too, so on Windows,
// WebView2 painted nothing under the root's bar but its thumb and arrows.
// A window with such a page is Transparent here, and its page paints its
// background only up to the gutter, as pageBackdrop.
const pageSeeThrough = mygoGOOS == "windows"

// pageWindowClear is whether a page window is Transparent: where its page
// shows through (pageSeeThrough), and on macOS, where the system rounds
// the corners of the Tauri app's transparent windows a little tighter
// than an opaque window's.
const pageWindowClear = pageSeeThrough || mygoGOOS == "darwin"

// pageBackdrop paints a page's background, bg, but under its gutter g,
// into a parent that fills the window, in place of the root's, which
// would paint the theme's under the gutter too.
func pageBackdrop(c *ui.Context, bg ui.Color, g float32) {
	c.Root().Background(ui.Color{})
	ui.Box(c).Absolute().Top(0).Left(0).Bottom(0).Right(g).Background(bg).ZIndex(-1)
}

// pageGutter is how much of a page's width its scroll bar takes, as the
// last frame laid its content out.
func pageGutter(s *ui.ScrollState) float32 {
	if mygoGOOS != "windows" || s.MaxY < .5 {
		return 0
	}
	return pageGutterWidth
}

// pageScroll gives a page's scroll container the Tauri page's bar. Its
// content keeps pageGutter clear on its right.
func pageScroll(e ui.Element, s *ui.ScrollState) ui.Element {
	e.TrackScroll(s)
	if mygoGOOS != "windows" {
		return e
	}
	return e.KeepScrollbars(true).ScrollbarInsets(10, 0, 10, 0).
		ScrollbarStyle(ui.ScrollbarStyle{TrackWidth: pageGutterWidth, ThumbWidth: 6, Thumb: pageBarColor,
			Hover: pageBarHover, Active: pageBarHover, ThumbHover: true})
}

// pageArrows draws the arrows at the ends of the bar of the page's scroll
// container sc, into a parent at the window's origin.
func pageArrows(c *ui.Context, sc ui.Element, s *ui.ScrollState) {
	if pageGutter(s) == 0 {
		return
	}
	r := sc.LayoutBounds()
	x := r.X + r.W - pageGutterWidth + 1.5
	ui.Icon(c, pageArrowUp).Absolute().Left(x).Top(r.Y+3.2).Size(7, 4.2).TextColor(pageBarColor)
	ui.Icon(c, pageArrowDn).Absolute().Left(x).Top(r.Y+r.H-3.2-4.2).Size(7, 4.2).TextColor(pageBarColor)
}

// A textarea's bar on Windows is the browser's standard one, as wide as
// the system's and with its arrow buttons, in the page's thin bar's
// colors: the page's scrollbar-color reaches it, its scrollbar-width
// does not.
const areaGutterWidth = 15

var (
	areaArrowUp = svg(`<svg viewBox="0 0 9.2 6.8" xmlns="http://www.w3.org/2000/svg"><path fill="currentColor" d="M4.6 0 9.2 6.8H0z"/></svg>`)
	areaArrowDn = svg(`<svg viewBox="0 0 9.2 6.8" xmlns="http://www.w3.org/2000/svg"><path fill="currentColor" d="M0 0h9.2L4.6 6.8z"/></svg>`)
)

// areaScroll gives a textarea with a 2px border and padding v the bar
// of the Tauri app's textareas, which takes from the text's width when
// the text overflows. Its arrows are areaArrows'.
func areaScroll(e ui.Element, s *ui.ScrollState, v [4]float32) ui.Element {
	e.TrackScroll(s)
	if mygoGOOS != "windows" {
		return e
	}
	if s.MaxY >= .5 {
		v[1] += areaGutterWidth
	}
	return e.Padding(v[0], v[1], v[2], v[3]).KeepScrollbars(true).ScrollbarInsets(20, 2, 35, 0).
		ScrollbarStyle(ui.ScrollbarStyle{TrackWidth: areaGutterWidth, ThumbWidth: 8, Thumb: pageBarColor})
}

// areaArrows draws the arrow buttons of an areaScroll textarea's bar,
// into the textarea's parent, which the textarea fills.
func areaArrows(c *ui.Context, s *ui.ScrollState) {
	if mygoGOOS != "windows" || s.MaxY < .5 {
		return
	}
	ui.Icon(c, areaArrowUp).Absolute().Right(5).Top(6.4).Size(9.2, 6.8).TextColor(pageBarColor)
	ui.Icon(c, areaArrowDn).Absolute().Right(5).Bottom(21.6).Size(9.2, 6.8).TextColor(pageBarColor)
}

// The browser's standard scroll bar on Windows, as the Tauri app's modal
// layer and icon grid show it, in the page's bar colors, which reach it:
// a 15.2 DIP gutter it takes from the view, its thumb 8.8 wide and 18 from
// the ends of its track, between an arrow at each, and the corner where
// two meet left square. MyGo's bars float over the view; the content
// leaves them room.
const browserBarWidth = 15.2

var (
	browserBarStyle  = ui.ScrollbarStyle{TrackWidth: browserBarWidth, ThumbWidth: 8.8, Inset: 18, Corner: browserBarWidth, MinLength: 16.8, Thumb: pageBarColor}
	browserArrowLeft = svg(`<svg viewBox="0 0 6.8 9.2" xmlns="http://www.w3.org/2000/svg"><path fill="currentColor" d="M0 4.6 6.8 0v9.2z"/></svg>`)
	browserArrowRt   = svg(`<svg viewBox="0 0 6.8 9.2" xmlns="http://www.w3.org/2000/svg"><path fill="currentColor" d="M0 0l6.8 4.6L0 9.2z"/></svg>`)
)

// browserBars gives a scroll container the browser's bars. The browser's
// take their room from the view, so nothing scrolls under them; a bar here
// hides what is under it in the color behind the container, track, which
// may be transparent where nothing can go under the bars.
func browserBars(e ui.Element, track ui.Color) ui.Element {
	style := browserBarStyle
	style.Track = track
	return e.KeepScrollbars(true).ScrollbarStyle(style)
}

// browserBarArrows draws the arrows of a browserBars container's bars,
// into a parent the container fills: the vertical bar's, and the
// horizontal one's, which leave each other the corner when both show,
// filled with track.
func browserBarArrows(c *ui.Context, vertical, horizontal bool, track ui.Color) {
	corner := float32(0)
	if vertical && horizontal {
		corner = browserBarWidth
		ui.Box(c).Absolute().Right(0).Bottom(0).Size(corner, corner).Background(track)
	}
	if vertical {
		ui.Icon(c, areaArrowUp).Absolute().Right(3.2).Top(4.4).Size(9.2, 6.8).TextColor(pageBarColor)
		ui.Icon(c, areaArrowDn).Absolute().Right(3.2).Bottom(corner+4.4).Size(9.2, 6.8).TextColor(pageBarColor)
	}
	if horizontal {
		ui.Icon(c, browserArrowLeft).Absolute().Left(4.4).Bottom(3.2).Size(6.8, 9.2).TextColor(pageBarColor)
		ui.Icon(c, browserArrowRt).Absolute().Right(corner+4.4).Bottom(3.2).Size(6.8, 9.2).TextColor(pageBarColor)
	}
}

// secondaryHover and primaryHover are Base Web's buttonSecondaryHover and
// buttonPrimaryHover.
func secondaryHover(p palette) ui.Color {
	if p.dark {
		return ui.RGB(75, 75, 75)
	}
	return ui.RGB(226, 226, 226)
}

func primaryHover(p palette) ui.Color {
	if p.dark {
		return ui.RGB(238, 238, 238)
	}
	return ui.RGB(51, 51, 51)
}

// primaryActive is Base Web's buttonPrimaryActive: primary600 light,
// primary200 dark.
func primaryActive(p palette) ui.Color {
	if p.dark {
		return ui.RGB(226, 226, 226)
	}
	return ui.RGB(84, 84, 84)
}

// bwPrimary gives b, a Base Web primary button with p.primaryBg, its
// :hover (buttonPrimaryActive while loading) and :active fills, the
// background going over timing200 on linearCurve as Base Web's does.
func bwPrimary(b ui.Element, p palette, loading bool) ui.Element {
	b.Transition(ui.ElementTransition{Duration: 200 * time.Millisecond, Ease: ui.Linear, Colors: true})
	switch {
	case b.Pressed(), loading && b.Hovered():
		b.Background(primaryActive(p))
	case b.Hovered():
		b.Background(primaryHover(p))
	}
	return b
}

// quietPrimary is bwPrimary in the light theme. In the dark one it gives
// b the quiet fill of the translator's active buttons and the Save button
// (#1984): white at .2 over the page, .26 under the pointer and .32
// pressed, in contentPrimary, where Base Web fills it near-white.
func quietPrimary(b ui.Element, p palette) ui.Element {
	if !p.dark {
		return bwPrimary(b, p, false)
	}
	b.Transition(ui.ElementTransition{Duration: 200 * time.Millisecond, Ease: ui.Linear, Colors: true})
	alpha := float32(.2)
	switch {
	case b.Pressed():
		alpha = .32
	case b.Hovered():
		alpha = .26
	}
	return b.Background(ui.RGBA(255, 255, 255, alpha)).TextColor(p.text)
}

// bwMenuShadow is the shadow of a Base Web menu in its popover: the
// popover's body and the list in it each cast the same one.
func bwMenuShadow(e ui.Element) ui.Element {
	return e.Shadow(0, 4, 16, 0, ui.RGBA(0, 0, 0, .16)).Shadow(0, 4, 16, 0, ui.RGBA(0, 0, 0, .16))
}

// menuColors are a Base Web menu's fill, highlighted item and item text.
// Its dark menu sits a step lighter than its highlighted item.
func menuColors(p palette) (fill, highlight, text ui.Color) {
	if p.dark {
		return ui.RGB(41, 41, 41), ui.RGB(31, 31, 31), ui.RGB(107, 107, 107)
	}
	return p.menu, p.menuHover, p.secondary
}

//go:embed assets/icon.png
var logoPNG []byte

var logo = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(logoPNG)
	if err != nil {
		panic(err)
	}
	return b
}()

var (
	// Base Web's TriangleDown, the selects' caret.
	// iconGrip is the dots of Chromium's textarea resizer, measured on
	// WebView2 from the bottom right corner.
	iconGrip = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10" fill="currentColor"><rect x="5.4" y="0.2" width="1.2" height="1.2"/><rect x="2.8" y="2.8" width="1.2" height="1.2"/><rect x="5.4" y="2.8" width="1.2" height="1.2"/><rect x="0.2" y="5.4" width="1.2" height="1.2"/><rect x="2.8" y="5.4" width="1.2" height="1.2"/><rect x="5.4" y="5.4" width="1.2" height="1.2"/></svg>`)
	// iconGripWebKit is the dots of WebKit's textarea resizer on a Mac,
	// measured on WKWebView.
	iconGripWebKit = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10" fill="currentColor"><rect x="6" width="2" height="2"/><rect x="3" y="3" width="2" height="2"/><rect x="6" y="3" width="2" height="2"/><rect y="6" width="2" height="2"/><rect x="3" y="6" width="2" height="2"/><rect x="6" y="6" width="2" height="2"/></svg>`)
	iconCaret      = svg(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path fill="currentColor" d="M12.7071 15.2929L17.1464 10.8536C17.4614 10.5386 17.2383 10 16.7929 10L7.20711 10C6.76165 10 6.53857 10.5386 6.85355 10.8536L11.2929 15.2929C11.6834 15.6834 12.3166 15.6834 12.7071 15.2929Z"/></svg>`)
	// The title bar's pin, as the Tauri window draws it.
	iconPinned   = svg(`<svg xmlns="http://www.w3.org/2000/svg" width="28" height="28" viewBox="0 0 28 28"><path fill="currentColor" d="M16 9V4h1c.55 0 1-.45 1-1s-.45-1-1-1H7c-.55 0-1 .45-1 1s.45 1 1 1h1v5c0 1.66-1.34 3-3 3v2h5.97v7l1 1l1-1v-7H19v-2c-1.66 0-3-1.34-3-3z"/></svg>`)
	iconUnpinned = svg(`<svg xmlns="http://www.w3.org/2000/svg" width="28" height="28" viewBox="0 0 28 28"><path fill="currentColor" d="M14 4v5c0 1.12.37 2.16 1 3H9c.65-.86 1-1.9 1-3V4h4m3-2H7c-.55 0-1 .45-1 1s.45 1 1 1h1v5c0 1.66-1.34 3-3 3v2h5.97v7l1 1l1-1v-7H19v-2c-1.66 0-3-1.34-3-3V4h1c.55 0 1-.45 1-1s-.45-1-1-1z"/></svg>`)
)

// actionIcons are the icons the built-in modes name, drawn without
// reading the whole set.
var actionIcons = map[string]*ui.SVG{
	"MdOutlineGTranslate": riMdOutlineGTranslate,
	"MdPalette":           riMdPalette,
	"MdOutlineSummarize":  riMdOutlineSummarize,
	"MdOutlineAnalytics":  riMdOutlineAnalytics,
	"MdCode":              riMdCode,
	"MdGrade":             riMdGrade,
	"MdOutlineGrade":      riMdOutlineGrade,
	"MdHistory":           riMdHistory,
	"MdStar":              riMdStar,
	"MdStarBorder":        riMdStarBorder,
	"MdEdit":              riMdEdit,
	"MdOutlineEdit":       riMdOutlineEdit,
	"MdContentCopy":       riMdContentCopy,
	"MdOutlineSearch":     riMdOutlineSearch,
	"TbCsv":               riTbCsv,
	"IoIosRocket":         riIoIosRocket,
}

// actionIcon is the icon an action names: a react-icons Material Design
// icon, or another the built-in modes name.
func actionIcon(name string) *ui.SVG {
	if ic, ok := actionIcons[name]; ok {
		return ic
	}
	if ic := mdIcon(name); ic != nil {
		return ic
	}
	return riMdOutlineGrade
}

// ghostButton is a borderless icon button: size the box, pad the icon,
// round the corners, and, as the header's buttons do, grow by grow on a
// faint fill under the pointer, shrink to 2-grow pressed, and turn fg to
// contentPrimary.
func ghostButton(c *ui.Context, p palette, icon *ui.SVG, label string, box, iconSize, radius, grow float32, fg ui.Color) ui.Element {
	b := ui.Row(c).Size(box, box).Center().Radius(radius).Cursor(ui.CursorPointer).Label(label)
	hoverMotion(b, p, grow, 2-grow, fg)
	b.Children(func() { ui.Icon(c, icon).Size(iconSize, iconSize) })
	return b
}

// tipSide is where a Base Web tooltip asks to go by its anchor.
type tipSide int

const (
	tipBottom tipSide = iota
	tipTop
	tipRight
	tipLeft
	tipBottomStart // bottomLeft: under it, from its left edge
)

var (
	tipArrowUp    = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 12 6"><path fill="currentColor" d="M0 6L6 0L12 6Z"/></svg>`)
	tipArrowDown  = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 12 6"><path fill="currentColor" d="M0 0L6 6L12 0Z"/></svg>`)
	tipArrowLeft  = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 6 12"><path fill="currentColor" d="M6 0L0 6L6 12Z"/></svg>`)
	tipArrowRight = svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 6 12"><path fill="currentColor" d="M0 0L6 6L0 12Z"/></svg>`)
)

// bwTip is the Tauri app's Tooltip, Base Web's with showArrow: 12px text
// on Base Web's tooltip gray, padded 8 by 16, rounded 8, with a 6px
// arrow at the anchor, on the side asked for unless there is no room
// there. It names anchor to assistive technology, as Tooltip does.
func bwTip(c *ui.Context, p palette, anchor ui.Element, label string, side tipSide) ui.Element {
	if label == "" {
		return anchor
	}
	anchor.Description(label)
	bg, fg := ui.RGB(51, 51, 51), ui.RGB(255, 255, 255)
	if p.dark {
		bg, fg = ui.RGB(175, 175, 175), ui.RGB(0, 0, 0) // measured in the Tauri app
	}
	ui.TooltipBase(c, anchor, func(tip ui.Element) {
		// Popper rounds a tooltip half a pixel off up and left, where
		// painting would round it down and right: e is the hair that
		// tips it the same way.
		const e = .02
		switch side {
		case tipTop:
			tip.AttachTo(anchor, ui.AnchorTop, ui.AnchorBottom).Margin(0, e, 6+e, 0)
		case tipRight:
			tip.AttachTo(anchor, ui.AnchorRight, ui.AnchorLeft).Margin(0, 0, e, 6-e)
		case tipLeft:
			tip.AttachTo(anchor, ui.AnchorLeft, ui.AnchorRight).Margin(0, 6+e, e, 0)
		case tipBottomStart:
			tip.AttachTo(anchor, ui.AnchorBottomLeft, ui.AnchorTopLeft).Margin(6-e, 0, 0, e)
		default:
			tip.AttachTo(anchor, ui.AnchorBottom, ui.AnchorTop).Margin(6-e, e, 0, 0)
		}
		at, _ := tip.AttachedAnchors()
		tip.Padding(8, 16).Radius(8).Background(bg).TextColor(fg).
			Shadow(0, 2, 4, 0, ui.RGBA(0, 0, 0, .16))
		tip.Children(func() {
			// Its text is weight 500, which Segoe UI has not and WebView2
			// draws regular; a Mac's system font has it.
			weight := 400
			if mygoGOOS == "darwin" {
				weight = 500
			}
			ui.Text(c, label).FontSize(12).FontWeight(weight).LineHeight(16.0 / 12).SingleLine()
			switch at {
			case ui.AnchorTop:
				ui.Row(c).Absolute().Left(0).Right(0).Bottom(-6).Height(6).Center().TextColor(bg).
					Children(func() { ui.Icon(c, tipArrowDown).Size(12, 6) })
			case ui.AnchorRight:
				ui.Column(c).Absolute().Top(0).Bottom(0).Left(-6).Width(6).Center().TextColor(bg).
					Children(func() { ui.Icon(c, tipArrowLeft).Size(6, 12) })
			case ui.AnchorLeft:
				ui.Column(c).Absolute().Top(0).Bottom(0).Right(-6).Width(6).Center().TextColor(bg).
					Children(func() { ui.Icon(c, tipArrowRight).Size(6, 12) })
			case ui.AnchorBottomLeft, ui.AnchorTopLeft:
				// Popper points the arrow at the anchor's middle.
				arrow := ui.Row(c).Absolute().Left(anchor.LayoutBounds().W/2 - 6).Width(12).Height(6).TextColor(bg)
				if at == ui.AnchorTopLeft {
					arrow.Bottom(-6).Children(func() { ui.Icon(c, tipArrowDown).Size(12, 6) })
				} else {
					arrow.Top(-6).Children(func() { ui.Icon(c, tipArrowUp).Size(12, 6) })
				}
			default:
				ui.Row(c).Absolute().Left(0).Right(0).Top(-6).Height(6).Center().TextColor(bg).
					Children(func() { ui.Icon(c, tipArrowUp).Size(12, 6) })
			}
		})
	})
	return anchor
}

// bwAccent is Base Web's accent color, #276EF1, in both themes.
var bwAccent = ui.RGB(39, 110, 241)
