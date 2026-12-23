package gui

import (
	_ "embed"
	"encoding/json"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/nextai-translator/nextai-translator/desktop/internal/engine"
	"github.com/nextai-translator/nextai-translator/desktop/internal/i18n"
	"github.com/nextai-translator/nextai-translator/desktop/internal/lang"
	"github.com/nextai-translator/nextai-translator/desktop/internal/settings"
)

type settingsState struct {
	draft  settings.Settings
	base   settings.Settings // what draft started from
	loaded bool
	tab    int
	// tabScroll is how far the tab list is scrolled sideways.
	tabScroll ui.ScrollState

	pickers    map[string]*modelPicker // the model pickers, by key
	pathKey    string                  // the provider and model the OpenAI API path last followed
	pathSeen   bool                    // pathKey is set
	hotkeyErrs map[string]error
	saveErr    string
	scroll     ui.ScrollState // the window's page
	recorder   recorder       // the hotkey recorder recording

	reveal   map[string]bool // passwords shown
	fontText string          // the font size as typed
	uiText   string          // the UI font size as typed
	azText   string          // Azure's max tokens as typed
	coffee   bool            // the Buy me a coffee dialog
	pinned   bool

	perAction  perActionState
	sync       syncState
	proxyTest  proxyTest
	disclaimer *promoItem // the promotion whose disclaimer is open
	agreeLink  string     // where agreeing goes
}

// OpenSettings shows the settings window.
func (a *App) OpenSettings() {
	// The Tauri app centres a new window and keeps no size or position for
	// it; an open one comes to the front where it is (#1997).
	if a.settingsWin != nil && !a.settingsWin.IsDestroyed() {
		raiseWindow(a.settingsWin)
		a.noteSettingsScale()
		return
	}
	if !a.tr.settings { // the translator's form, when it shows its settings
		a.resetSettings()
	} else {
		a.set.scroll = ui.ScrollState{}
	}
	a.settingsWin = mygo.NewWindow(framed(mygo.WindowOptions{
		Title:       "NextAI Translator Settings",
		Content:     ui.View(themed(a.settingsView, uiFont)),
		Width:       660,
		Height:      800,
		MinWidth:    660,
		MinHeight:   600,
		SkipTaskbar: true,
		Transparent: pageWindowClear,
	}, 30))
	a.settingsWin.Center()
	a.noteSettingsScale()
	a.settingsWin.SetVisibleOnAllWorkspaces(true)
	a.track("screen_view", map[string]any{"name": "Settings"})
	a.watchPromotions(a.settingsWin)
}

// noteSettingsScale keeps the scale of the display the settings window
// is on, which its borders snap to.
func (a *App) noteSettingsScale() {
	b := a.settingsWin.Bounds()
	d := mygo.Screen.DisplayNearestPoint(mygo.Point{X: b.X + b.Width/2, Y: b.Y + b.Height/2})
	if d.ScaleFactor > 0 {
		settingsScale = float32(d.ScaleFactor)
	}
}

// resetSettings starts the settings form from the saved settings.
func (a *App) resetSettings() {
	cur := a.Settings.Get()
	a.set = settingsState{draft: cur, base: cur, loaded: true}
}

// item kinds of a provider's settings.
const (
	itemText = iota
	itemSecret
	itemModel  // the model select
	itemCustom // the custom model name, shown when the model is custom
	itemCheck
	itemSeg // a segmented control of seg
)

// item is one setting of a provider, as the Tauri form lays it out.
type item struct {
	kind     int
	label    string
	value    *string
	check    *bool
	required bool
	cap      *caption
	hint     string // placeholder
	seg      []segOpt
	def      string // what the segmented control shows while value is ""
}

func goTo(link, url, after string) *caption { return linked(T("Go to the"), link, url, T(after)) }

// providerItems lists what a provider needs, in the Tauri app's order.
func providerItems(s *settings.Settings, p string) []item {
	const keyCap = "to get your API Key."
	const keysCap = "to get your API Key. You can separate multiple API Keys with English commas to achieve quota doubling and load balancing."
	noNeed := plain(T("Generally, there is no need to modify this item."))
	key := func(label string, v *string, cap *caption) item {
		return item{kind: itemSecret, label: label, value: v, required: true, cap: cap}
	}
	model := func(v *string) item { return item{kind: itemModel, label: T("API Model"), value: v, required: true} }
	custom := func(v *string) item {
		return item{kind: itemCustom, label: T("Custom Model Name"), value: v, required: true}
	}
	url := func(v *string, cap *caption, hint string) item {
		return item{kind: itemText, label: T("API URL"), value: v, required: true, cap: cap, hint: hint}
	}
	path := func(v *string, cap *caption) item {
		return item{kind: itemText, label: T("API URL Path"), value: v, required: true, cap: cap}
	}
	tutorial := func(doc, after string) *caption {
		u := "https://github.com/nextai-translator/nextai-translator/blob/main/docs/" + doc
		if strings.Contains(strings.ToLower(s.I18n), "zh") {
			u += "-cn"
		}
		return goTo("Tutorial", u+".md", after)
	}
	switch p {
	case engine.OpenAI:
		return []item{
			key(T("API Key"), &s.APIKeys, goTo(T("OpenAI page"), "https://platform.openai.com/account/api-keys", keysCap)),
			{kind: itemCheck, label: T("No models API support"), check: &s.NoModelsAPISupport,
				cap: plain(T("Some providers claiming to be compatible with OpenAI's API do not actually support OpenAI's standard model API. Therefore, we have no choice but to offer this option. If you choose this option (and then need to click the save button), we will not attempt to dynamically fetch the latest model list from the model API, but will only use a fixed model list and custom models."))},
			model(&s.APIModel), custom(&s.CustomModelName),
			url(&s.APIURL, nil, "https://api.openai.com"), path(&s.APIURLPath, nil),
		}
	case engine.Azure:
		return []item{
			key(T("API Key"), &s.AzureAPIKeys, goTo(T("Azure OpenAI Service page"), "https://learn.microsoft.com/en-us/azure/cognitive-services/openai/chatgpt-quickstart?tabs=command-line&pivots=rest-api#retrieve-key-and-endpoint", keysCap)),
			model(&s.AzureAPIModel), url(&s.AzureAPIURL, nil, ""), path(&s.AzureAPIURLPath, nil),
		}
	case engine.MiniMax:
		page := "https://platform.minimax.io/user-center/basic-information/interface-key"
		if s.MiniMaxAPIURL == settings.MiniMaxChinaAPIURL {
			page = "https://platform.minimaxi.com/user-center/basic-information/interface-key"
		}
		items := []item{
			{kind: itemSeg, label: T("API URL"), value: &s.MiniMaxAPIURL, required: true, def: settings.MiniMaxGlobalAPIURL,
				seg: []segOpt{
					{id: settings.MiniMaxGlobalAPIURL, label: T("Global"), title: "api.minimax.io"},
					{id: settings.MiniMaxChinaAPIURL, label: T("Mainland China"), title: "api.minimaxi.com"},
				}},
			key("MiniMax API Key", &s.MiniMaxAPIKey, goTo(T("MiniMax page"), page, keyCap)),
			model(&s.MiniMaxAPIModel),
		}
		if s.MiniMaxAPIModel == settings.MiniMaxM4Model {
			// Its level, "Provider default" while none is picked (#2001).
			items = append(items, item{kind: itemSeg, label: T("Thinking Level"), value: &s.MiniMaxM4ThinkingLevel, def: "auto",
				seg: miniMaxM4LevelSegs(), cap: plain(T("MiniMax-M4 always thinks. Its default level is Maximum."))})
		}
		return items
	case engine.Gemini:
		return []item{
			url(&s.GeminiAPIURL, nil, ""),
			key("Gemini API Key", &s.GeminiAPIKey, goTo("Google AI Studio", "https://makersuite.google.com/app/apikey", keyCap)),
			model(&s.GeminiAPIModel),
		}
	case engine.Moonshot:
		return []item{key("Moonshot API Key", &s.MoonshotAPIKey, goTo("Moonshot Page", "https://www.moonshot.cn/", keyCap)), model(&s.MoonshotAPIModel)}
	case engine.DeepSeek:
		return []item{key("DeepSeek API Key", &s.DeepSeekAPIKey, goTo("DeepSeek Dashboard", "https://platform.deepseek.com/api_keys", keyCap)), model(&s.DeepSeekAPIModel)}
	case engine.Ollama:
		return []item{
			url(&s.OllamaAPIURL, noNeed, ""),
			{kind: itemText, label: T("The survival time of the Ollama model in memory"), value: &s.OllamaModelLifetimeInMemory, required: true},
			{kind: itemModel, label: T("API Model"), value: &s.OllamaAPIModel, required: true,
				cap: linked(T("Model needs to first use the `ollama pull` command to download locally, please view all models from this page:"), "Models", "https://ollama.com/library", "")},
			custom(&s.OllamaCustomModelName),
		}
	case engine.Groq:
		return []item{
			key("Groq API Key", &s.GroqAPIKey, goTo("GroqCloud", "https://console.groq.com/keys", keyCap)),
			model(&s.GroqAPIModel), custom(&s.GroqCustomModelName),
			url(&s.GroqAPIURL, noNeed, ""), path(&s.GroqAPIURLPath, noNeed),
		}
	case engine.Claude:
		items := []item{
			key("Claude API Key", &s.ClaudeAPIKey, goTo("Anthropic Console", "https://console.anthropic.com/settings/keys", keyCap)),
			model(&s.ClaudeAPIModel), custom(&s.ClaudeCustomModelName),
			{kind: itemCheck, label: T("Enable Extended Thinking"), check: &s.ClaudeThinking},
		}
		if s.ClaudeThinking {
			items = append(items, item{kind: itemSeg, label: T("Thinking Level"), value: &s.ClaudeThinkingLevel, def: "medium", seg: levelSegs()})
		}
		return append(items, url(&s.ClaudeAPIURL, noNeed, ""), path(&s.ClaudeAPIURLPath, noNeed))
	case engine.Cohere:
		return []item{key("Cohere API Key", &s.CohereAPIKey, goTo("Cohere Dashboard", "https://dashboard.cohere.com/api-keys", keyCap)), model(&s.CohereAPIModel)}
	case engine.Cerebras:
		return []item{key("Cerebras API Key", &s.CerebrasAPIKey, goTo("Cerebras Page", "https://cloud.cerebras.ai/", keyCap)), model(&s.CerebrasAPIModel)}
	case engine.TeamoRouter:
		return []item{key("TeamoRouter API Key", &s.TeamoRouterAPIKey, goTo("TeamoRouter Page", "https://teamorouter.com/?utm_source=nextai_translator&utm_medium=referral&utm_campaign=ai_directory", keyCap)), model(&s.TeamoRouterAPIModel)}
	case engine.OpenRouter:
		return []item{key("OpenRouter API Key", &s.OpenRouterAPIKey, goTo("OpenRouter Page", "https://openrouter.ai/settings/keys", keyCap)), model(&s.OpenRouterAPIModel)}
	case engine.LiteLLM:
		return []item{
			url(&s.LiteLLMAPIURL, plain("The base URL of your LiteLLM proxy server, e.g. http://localhost:4000"), ""),
			key("LiteLLM API Key", &s.LiteLLMAPIKey, plain("Your LiteLLM proxy virtual key or master key. Leave blank if your proxy has no authentication.")),
			model(&s.LiteLLMAPIModel),
		}
	case engine.Kimi:
		return []item{
			key("Kimi Refresh Token", &s.KimiRefreshToken, tutorial("kimi", "to get your refresh_token.")),
			key("Kimi Access Token", &s.KimiAccessToken, tutorial("kimi", "to get your access_token.")),
		}
	case engine.ChatGLM:
		return []item{
			key(T("ChatGLM")+" Refresh Token", &s.ChatGLMRefreshToken, tutorial("chatglm", "to get your refresh_token.")),
			key(T("ChatGLM")+" Token", &s.ChatGLMAccessToken, tutorial("chatglm", "to get your token.")),
		}
	case engine.ChatGPT:
		return []item{key("Access Token", &s.ChatGPTAccessToken, nil), model(&s.ChatGPTModel)}
	}
	return nil
}

// levelSegs are ThinkingLevelSelector's segments.
func levelSegs() []segOpt {
	return []segOpt{{id: "low", label: T("Low")}, {id: "medium", label: T("Medium")}, {id: "high", label: T("High")}}
}

// isMiniMaxM4 is whether the settings use MiniMax-M4, which always thinks
// at a level of its own.
func isMiniMaxM4(s settings.Settings) bool {
	return s.Provider == engine.MiniMax && s.MiniMaxAPIModel == settings.MiniMaxM4Model
}

// miniMaxM4LevelSegs are ThinkingLevelSelector's segments for
// MiniMax-M4: the provider's default, then its levels.
func miniMaxM4LevelSegs() []segOpt {
	labels := map[string]string{"low": T("Low"), "medium": T("Medium"), "high": T("High"), "xhigh": T("Extra high"), "max": T("Maximum")}
	segs := []segOpt{{id: "auto", label: T("Provider default")}}
	for _, l := range settings.MiniMaxM4ThinkingLevels {
		segs = append(segs, segOpt{id: l, label: labels[l]})
	}
	return segs
}

// keepRenewedTokens keeps the tokens an engine renewed while the settings
// were open, unless the user typed new ones: the old refresh token would no
// longer work.
func keepRenewedTokens(draft *settings.Settings, base, cur settings.Settings) {
	for _, f := range []func(*settings.Settings) *string{
		func(s *settings.Settings) *string { return &s.KimiAccessToken },
		func(s *settings.Settings) *string { return &s.KimiRefreshToken },
		func(s *settings.Settings) *string { return &s.ChatGLMAccessToken },
		func(s *settings.Settings) *string { return &s.ChatGLMRefreshToken },
	} {
		if *f(draft) == *f(&base) {
			*f(draft) = *f(&cur)
		}
	}
}

//go:embed assets/beams.jpg
var beamsJPG []byte

//go:embed assets/wechat.jpg
var wechatJPG []byte

//go:embed assets/alipay.jpg
var alipayJPG []byte

func mustBitmap(data []byte) *ui.Bitmap {
	b, err := ui.DecodeBitmap(data)
	if err != nil {
		panic(err)
	}
	return b
}

var (
	beams  = mustBitmap(beamsJPG)
	wechat = mustBitmap(wechatJPG)
	alipay = mustBitmap(alipayJPG)
)

func appVersion() string {
	if v := mygo.App.Version(); v != "" {
		return v
	}
	return "0.1.0"
}

// The settings window is the Tauri one: a header over the beams with the
// tabs, the form, and a translucent bar with Save over the bottom.
func (a *App) settingsView(c *ui.Context) {
	p := pal(c)
	if c.Shortcut(ui.Cmd, ui.KeyS) {
		a.saveSettings(false)
	}
	ui.Column(c).Fill().TextColor(p.text).CaretColor(p.text).Children(func() {
		// Only the form's box scrolls, so the document has no bar to leave
		// see-through.
		pageBackdrop(c, p.bg, 0)
		a.settingsPage(c, p, &a.set.scroll)
		a.settingsFooter(c, p, &a.set.scroll)
	})
	if overlayTitleBar {
		a.settingsPin(c, p)
	}
	a.settingsDialogs(c, p)
}

// settingsDialogs are what the settings page opens over itself.
func (a *App) settingsDialogs(c *ui.Context, p palette) {
	a.coffeeDialog(c, p)
	a.disclaimerDialog(c, p, a.set.draft.I18n)
	a.ttsNotifier(c, p)
}

// The settings header: the title row, 14 over it (32 on macOS, clear of
// the traffic lights) and 12 under it (#1987), round the h2's 36.03, the
// tabs' 48 and the highlight's bar's 5.
const (
	settingsTitleHeight = 36.03
	settingsTabsHeight  = 48 + 5
)

func settingsTitleTop() float32 {
	if overlayTitleBar {
		return 32
	}
	return 14
}

// settingsNavHeight is the settings header's height.
func settingsNavHeight() float32 {
	return settingsTitleTop() + settingsTitleHeight + 12 + settingsTabsHeight
}

// settingsPage is InnerSettings: the header with the tabs and the form
// under it, in the settings window or in place of the translator. On
// desktop only the form scrolls, in a box from the header's height,
// rounded up, to the window's bottom, so the header always spans the
// window (#1997). The box keeps its bar's gutter whether or not the form
// overflows (scrollbar-gutter: stable): on Windows the browser's standard
// bar, which the page's scrollbar-color reaches and its scrollbar-width
// does not.
func (a *App) settingsPage(c *ui.Context, p palette, s *ui.ScrollState) {
	d := &a.set.draft
	w, _ := c.Size()
	navH := settingsNavHeight()
	nav := ui.Column(c.Key("settings-nav")).ZIndex(2).Height(navH)
	// Base Web's shadow600 once the box is scrolled.
	if s.Y > 0 {
		nav.Shadow(0, 4, 16, 0, ui.RGBA(0, 0, 0, .16))
	}
	nav.Children(func() {
		a.settingsNav(c, p, w)
	})
	ui.Box(c).Height(float32(math.Ceil(float64(navH))) - navH)
	var g float32
	sc := ui.Scroll(c.Key("settings-body")).Grow(1).TrackScroll(s)
	if mygoGOOS == "windows" {
		g = browserBarWidth
		browserBars(sc, ui.Color{})
	}
	sc.Children(func() {
		ui.Column(c).Padding(9, g, 32, 0).Children(func() {
			a.promotionEffects(d.Provider)
			a.headerPromotion(c, p, d.I18n)
			// The form's 20 25.
			ui.Column(c).Padding(20, 25).Children(func() {
				// The Sync tab's fields are outside the form.
				if a.set.tab != syncTab {
					formBlur = a.formBlurred
					defer func() { formBlur = nil }()
				}
				switch a.set.tab {
				case 0:
					a.generalSettings(c, p, d)
				case 1:
					a.proxySettings(c, p, d)
				case 2:
					a.ttsSettings(c, p, d)
				case 3:
					a.writingSettings(c, p, d)
				case 4:
					a.hotkeySettings(c, p, d)
				case syncTab:
					a.syncSettings(c, p)
				}
			})
		})
	})
	// The arrows run to the window's bottom, under the footer.
	if g > 0 && s.MaxY >= .5 {
		r := sc.LayoutBounds()
		ui.Box(c).Absolute().Left(r.X).Top(r.Y).Size(r.W, r.H).Children(func() {
			browserBarArrows(c, true, false, ui.Color{})
		})
	}
}

func (a *App) settingsNav(c *ui.Context, p palette, w float32) {
	tabs := []struct {
		icon  *ui.SVG
		label string
	}{
		{riIoSettingsOutline, T("General")}, {riTbCloudNetwork, T("Proxy")}, {riRxSpeakerLoud, T("TTS")},
		{riPiTextbox, T("Writing")}, {riBsKeyboard, T("Shortcuts")}, {riIoSyncOutline, T("Sync")},
	}
	// The header's text and tabs: #333 and black on the beams, the
	// theme's text on them dimmed in dark mode.
	head, tabFg, hover, active := ui.RGB(51, 51, 51), ui.RGB(0, 0, 0), ui.RGBA(255, 255, 255, .35), ui.RGBA(255, 255, 255, .45)
	if p.dark {
		head, tabFg, hover, active = p.text, p.text, ui.RGBA(255, 255, 255, .08), ui.RGBA(255, 255, 255, .12)
	}
	// The beams in light mode; in dark mode the footer's neutral frosted
	// bar, rgba(31,31,31,.65) with a 20px backdrop blur.
	nav := ui.Column(c).Height(settingsNavHeight()).Clip()
	if p.dark {
		nav.Material(frosted{20, ui.RGBA(31, 31, 31, .65)})
	}
	nav.Children(func() {
		if !p.dark {
			bw, bh := ui.ImageSize(beams)
			ui.Image(c, beams).Absolute().Top(0).Left((w-bw)/2).Size(bw, bh)
		}
		top := settingsTitleTop()
		ui.Row(c).ZIndex(1).Height(top+settingsTitleHeight+12).Padding(top, 25, 12, 25).Gap(10).AlignItems(ui.Center).DragWindow().Children(func() {
			ui.Image(c, logo).Size(22, 22)
			title := ui.Row(c).Gap(6).AlignItems(ui.Center)
			if mygoGOOS == "windows" {
				// Chromium's baseline of the h2 sits 1.2 lower there.
				title.Padding(2.4, 0, 0, 0)
			}
			title.Children(func() {
				// The page's h2: 1.5em of its 13px.
				ui.Text(c, "NextAI Translator").FontSize(19.5).FontWeight(700).LetterSpacing(-.09).TextColor(head).SingleLine()
				// Its underline: 2 thick, 1.2 under the baseline.
				ui.Link(c, appVersion(), "https://github.com/nextai-translator/nextai-translator/releases").
					FontSize(19.5).FontWeight(700).LetterSpacing(-.14).TextColor(head).Underline().
					DecorationThickness(2).UnderlineOffset(1.2).Opacity(.8)
			})
			ui.Spacer(c)
			b := ui.Row(c.Key("coffee")).Height(28).Padding(6, 8).Radius(4).AlignItems(ui.Center).
				Background(p.secondaryBtn).Cursor(ui.CursorPointer)
			b.Children(func() {
				ui.Text(c, "❤️ "+T("Buy me a coffee")).FontSize(12).FontWeight(500).TextColor(p.text).SingleLine()
			})
			if b.Clicked() {
				a.set.coffee = true
				a.track("buy_me_a_coffee_clicked", nil)
			}
		})
		labels := make([]string, len(tabs))
		for i, t := range tabs {
			labels[i] = t.label
		}
		widths := settingsTabWidths(c, w-72, labels)
		bar, line := ui.RGB(226, 226, 226), ui.RGB(0, 0, 0)
		if p.dark {
			bar, line = ui.RGB(51, 51, 51), ui.RGB(226, 226, 226)
		}
		x, sum := x0(widths, a.set.tab), x0(widths, len(widths))
		// Base Web's tab list scrolls sideways, its bar hidden, when the
		// tabs are wider than the window, the highlight in its last 5,
		// over the border, which holds still under it.
		ui.Box(c).ZIndex(1).Height(48 + 5).Children(func() {
			ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(5).Background(bar)
			ui.Row(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Padding(0, 36).Children(func() {
				ui.ScrollHorizontal(c.Key("tabs")).Grow(1).Scrollbars(false).TrackScroll(&a.set.tabScroll).Children(func() {
					ui.Column(c).Width(sum).Children(func() {
						ui.Row(c).Height(48).Children(func() {
							for i, t := range tabs {
								tab := ui.Row(c.Key(i)).Height(48).Width(widths[i]).Gap(8).Center().Cursor(ui.CursorPointer).
									TextColor(tabFg).Role(ui.RoleTab).AccessSelected(a.set.tab == i).
									// Base Web's tab: its background in 200ms, linear.
									Transition(ui.ElementTransition{Duration: 200 * time.Millisecond, Ease: ui.Linear, Colors: true})
								switch {
								case tab.Pressed():
									tab.Background(active)
								case tab.Hovered():
									tab.Background(hover)
								default:
									tab.Background(ui.RGBA(255, 255, 255, 0))
								}
								tab.Children(func() {
									ui.Icon(c, t.icon).Size(14, 14)
									ui.Text(c, t.label).FontSize(14).FontWeight(500).SingleLine()
								})
								if tab.Clicked() {
									a.set.tab = i
									a.set.tabScroll.X = tabInView(a.set.tabScroll.X, w-72, x0(widths, i), widths[i])
								}
							}
						})
						ui.Box(c).Height(5).Children(func() {
							// The highlight follows the tab picked in 200ms, eased
							// out, in place of Base Web's 400ms easeInOutQuintic,
							// which trailed the click; at once with reduced motion
							// (#1997).
							move := 200 * time.Millisecond
							if c.Preferences().ReduceMotion {
								move = 0
							}
							ui.Box(c.Key("highlight")).Absolute().Top(0).Left(x).Size(widths[a.set.tab], 5).Background(line).
								Transition(ui.ElementTransition{Duration: move, Ease: ui.CubicBezier(.23, 1, .32, 1),
									Position: true, Size: true})
						})
					})
				})
			})
		})
	})
}

// x0 is where tab i starts in the tab list.
func x0(widths []float32, i int) float32 {
	var x float32
	for _, w := range widths[:i] {
		x += w
	}
	return x
}

// tabInView is how far a tab list as wide as view, scrolled to scroll,
// scrolls to show the tab at x, as wide as w, as scrollIntoView's
// nearest does when Base Web picks it: not at all when it shows.
func tabInView(scroll, view, x, w float32) float32 {
	switch {
	case x < scroll:
		return x
	case x+w > scroll+view:
		return x + w - view
	}
	return scroll
}

// settingsTabWidths lays the tabs out in width as Base Web's
// fill='intrinsic' with the tabs' flex 1 0 auto does: each is its icon
// and label in 16 of padding, and they share what is left equally.
func settingsTabWidths(c *ui.Context, width float32, labels []string) []float32 {
	widths := make([]float32, len(labels))
	var sum float32
	for i, l := range labels {
		tw, _ := c.MeasureText(0, ui.Span{Text: l, Size: 14, Weight: 500})
		widths[i] = 16 + 14 + 8 + tw + 16
		sum += widths[i]
	}
	if spare := width - sum; spare > 0 {
		for i := range widths {
			widths[i] += spare / float32(len(widths))
		}
	}
	return widths
}

func (a *App) settingsFooter(c *ui.Context, p palette, sc *ui.ScrollState) {
	// rgba(255,255,255,.65) or rgba(31,31,31,.65) over the page, with a
	// 20px backdrop blur.
	bg := ui.RGBA(255, 255, 255, .65)
	if p.dark {
		bg = ui.RGBA(31, 31, 31, .65)
	}
	line := ui.RGBA(0, 0, 0, .06)
	if p.dark {
		line = ui.RGBA(255, 255, 255, .06)
	}
	// The bar spans the window, over the end of the form's box and its
	// bar; the actions sit 7 over the window's bottom and 25 from its
	// right, apart from the bar.
	bar := ui.Row(c).Absolute().Left(0).Right(0).Bottom(0).Height(42).Padding(0, 25, 7, 25).Gap(10).AlignItems(ui.End).
		Material(frosted{20, bg}).BorderWidth(1, 0, 0, 0).BorderColor(line)
	// Base Web's shadow700, until the form's box is scrolled to within a
	// pixel of its end.
	if sc.Y < sc.MaxY-1 {
		bar.Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, .16))
	}
	bar.Children(func() {
		ui.Spacer(c)
		if a.set.saveErr != "" {
			ui.Text(c, a.set.saveErr).FontSize(12).TextColor(p.errText).SingleLine().AlignSelf(ui.Center)
		}
		// Save sits outside the form, which it names, so it shows on
		// every tab, the Sync tab's too (#1999).
		a.saveButton(c, p, false)
	})
}

// saveButton is the settings form's Save, Base Web's mini primary button.
func (a *App) saveButton(c *ui.Context, p palette, inline bool) ui.Element {
	// .actions makes it 30 tall, 10 in, radius 8, in the page's font at
	// 0.95em on a 1.25 line.
	b := ui.Row(c.Key("save")).Height(ctlSize).Padding(0, 10).Gap(12).Radius(8).AlignItems(ui.Center).
		Background(p.primaryBg).TextColor(p.primaryFg).Cursor(ui.CursorPointer).Role(ui.RoleButton).Label(T("Save"))
	quietPrimary(b, p)
	b.Children(func() {
		ui.Icon(c, riIoIosSave).Size(12, 12)
		t := ui.Text(c, T("Save")).FontSize(ctlFont).LineHeight(ctlLH).FontWeight(500)
		if webFont != "" {
			t.Font(webFont)
		}
	})
	if b.Clicked() {
		a.saveSettings(inline)
	}
	return b
}

// settingsPin keeps the settings window above the others.
func (a *App) settingsPin(c *ui.Context, p palette) {
	// SettingsWindow asks for the plain pin.
	if titlebarPin(c, p, a.set.pinned, true) {
		a.set.pinned = !a.set.pinned
		if a.settingsWin != nil {
			a.settingsWin.SetAlwaysOnTop(a.set.pinned)
		}
	}
}

func (a *App) coffeeDialog(c *ui.Context, p palette) {
	_, h := c.Size()
	ui.DialogBase(c.Key("coffee-dialog"), &a.set.coffee, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, .5))
		panel.Background(p.menu).Radius(8).Shadow(0, 4, 16, 0, ui.RGBA(0, 0, 0, .16)).TextColor(p.text)
		ui.Scroll(c.Key("coffee-body")).MaxHeight(max(h-80, 200)).Children(func() {
			ui.Column(c).Padding(24).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "❤️ "+T("Buy me a coffee")).FontSize(20).FontWeight(600)
				ui.Text(c, T("If you find this tool helpful, you can buy me a cup of coffee.")).FontSize(14)
				for _, img := range []*ui.Bitmap{wechat, alipay} {
					iw, ih := ui.ImageSize(img)
					ui.Image(c, img).Size(330, 330*ih/iw)
				}
			})
		})
	})
}

// saveSettings saves the form, and says so with a toast in the settings
// window, as the Tauri form's toast does. The Tauri translator window
// shows no toast for its settings (its toaster never draws there), so the
// inline form only tells of an error.
func (a *App) saveSettings(inline bool) {
	mode := a.set.base.DefaultTranslateMode
	a.saveForm(func(s settings.Settings, err error) {
		if err != nil {
			a.set.saveErr = err.Error()
			if inline {
				a.toast(err.Error(), "❌", 3*time.Second)
			}
			return
		}
		// The translator takes up the Default Action as it changes, as
		// the Tauri app's did.
		if s.DefaultTranslateMode != mode {
			if act, ok := defaultAction(a.Store, s.DefaultTranslateMode); ok {
				a.tr.actionID = act.ID
			}
		}
		ApplyAppearance(s)
		if a.OnSettingsSaved != nil {
			a.set.hotkeyErrs = a.OnSettingsSaved(s)
		}
		// The Tauri app toasts Saved, but its toaster, in the page, shows
		// nothing in either place.
		a.set.saveErr = ""
		a.track("save_settings", nil)
	})
}

// formBlurred is the form's onBlur: with API keys set, it saves what
// changed, quietly.
func (a *App) formBlurred() {
	if a.set.draft.APIKeys != "" && !reflect.DeepEqual(a.set.draft, a.set.base) {
		a.saveForm(func(settings.Settings, error) {})
	}
}

// saveForm is saveFormSettings: it writes only the fields the form
// changed, as a background sync may have pulled others since the form
// was opened, and while no sync runs. The form then holds what was
// saved, with the edits made while it saved; done gets the settings
// saved, on the main thread.
func (a *App) saveForm(done func(settings.Settings, error)) {
	submitted := a.set.draft
	keepRenewedTokens(&submitted, a.set.base, a.Settings.Get())
	changes, err := changedFields(submitted, a.set.base)
	if err != nil {
		done(settings.Settings{}, err)
		a.redraw()
		return
	}
	save := func() (settings.Settings, error) {
		if err := a.Settings.SetRaw(changes); err != nil {
			return settings.Settings{}, err
		}
		return a.Settings.Get(), nil
	}
	finish := func(saved settings.Settings, err error) {
		if err == nil {
			a.set.draft, err = withEdits(saved, submitted, a.set.draft)
			a.set.base = saved
		}
		done(saved, err)
	}
	// A sync holds the lock while it runs: wait for it off the main
	// thread.
	release, ok := a.holdSync(false)
	if ok {
		saved, err := save()
		release()
		finish(saved, err)
		a.redraw()
		return
	}
	go func() {
		release, _ := a.holdSync(true)
		saved, err := save()
		release()
		a.post(func() { finish(saved, err) })
	}()
}

// holdSync takes the lock a WebDAV sync holds as it runs, waiting for it
// if wait is set, and gives what lets it go.
func (a *App) holdSync(wait bool) (func(), bool) {
	if a.WebDAV == nil {
		return func() {}, true
	}
	return a.WebDAV.Hold(wait)
}

// changedFields is the stored form of the fields of s that differ from
// base.
func changedFields(s, base settings.Settings) (map[string]any, error) {
	now, err := fields(s)
	if err != nil {
		return nil, err
	}
	was, err := fields(base)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for k, v := range now {
		if string(v) != string(was[k]) {
			out[k] = v
		}
	}
	return out, nil
}

// withEdits is saved with the fields of now that differ from submitted:
// the edits made while the form saved.
func withEdits(saved, submitted, now settings.Settings) (settings.Settings, error) {
	edits, err := changedFields(now, submitted)
	if err != nil || len(edits) == 0 {
		return saved, err
	}
	m, err := fields(saved)
	if err != nil {
		return saved, err
	}
	for k, v := range edits {
		m[k] = v.(json.RawMessage)
	}
	data, err := json.Marshal(m)
	if err != nil {
		return saved, err
	}
	out := saved
	err = json.Unmarshal(data, &out)
	return out, err
}

func fields(s settings.Settings) (map[string]json.RawMessage, error) {
	data, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	var m map[string]json.RawMessage
	err = json.Unmarshal(data, &m)
	return m, err
}

// ApplyAppearance follows the theme and language settings. The windows,
// their title bars and buttons, and the menus keep the system's
// appearance, as the Tauri app's do, which never sets its windows' theme,
// and only the pages take the setting.
func ApplyAppearance(s settings.Settings) {
	i18n.Set(s.I18n)
	applyTheme(s)
}

// applyTheme gives the pages the theme of s.
func applyTheme(s settings.Settings) {
	source := mygo.ThemeSystem
	switch s.ThemeType {
	case "light":
		source = mygo.ThemeLight
	case "dark":
		source = mygo.ThemeDark
	}
	pageTheme.Store(string(source))
	setThemeSource(mygo.ThemeSystem)
}

// setThemeSource sets the windows' theme; tests, with no main loop to
// run it on, leave it alone.
var setThemeSource = mygo.Theme.SetSource

func (a *App) generalSettings(c *ui.Context, p palette, d *settings.Settings) {
	a.followOpenAIPath(d)
	codes, names := make([]string, len(i18n.Locales)), make([]string, len(i18n.Locales))
	for i, l := range i18n.Locales {
		codes[i], names[i] = l.Code, l.Name
	}
	settingsGroup(c, p, "appearance", T("Appearance"), func() {
		settingsRow(c, p, "i18n", T("i18n"), rowOpts{}, func() {
			rowSelect(c, p, "i18n", &d.I18n, codes, names, nil, selectLook{})
		})
		settingsRow(c, p, "theme", T("Theme"), rowOpts{}, func() {
			segmented(c, p, "theme", &d.ThemeType, []segOpt{
				{id: "followTheSystem", label: T("Follow the System")}, {id: "dark", label: T("Dark")}, {id: "light", label: T("Light")},
			}, T("Theme"))
		})
		settingsRow(c, p, "font", T("Font size"), rowOpts{compact: true,
			cap: plain(T("Controls the font size of the input box and the translation text."))}, func() {
			rowNumber(c, p, "font", &d.FontSize, 8, 40, &a.set.fontText, numberWidth)
		})
		settingsRow(c, p, "ui-font", T("UI font size"), rowOpts{compact: true,
			cap: plain(T("Controls the font size of the app interface (toolbar, menus, labels)."))}, func() {
			rowNumber(c, p, "ui-font", &d.UIFontSize, 8, 24, &a.set.uiText, numberWidth)
		})
	})
	settingsGroup(c, p, "provider", T("Translation provider"), func() {
		var provCap *caption
		if d.Provider == engine.Ollama {
			provCap = linked(T("Go to the"), "Ollama Homepage", "https://github.com/ollama/ollama#ollama", T("to learn how to install and setup."))
		}
		// A new OpenAI promotion puts a warning300 dot by the label and by
		// the OpenAI option, and colors the select's border, until OpenAI is
		// chosen.
		_, promo := a.openAIPromo()
		var dot func()
		look := selectLook{}
		if promo {
			dot = func() { promoDot(c) }
		}
		if promo && d.Provider != engine.OpenAI {
			warn := ui.RGB(0xFF, 0xCF, 0x70)
			look.border = &warn
			look.after = func(v string) {
				if v == engine.OpenAI {
					promoDot(c)
				}
			}
		}
		settingsRow(c, p, "provider", T("Default service provider"), rowOpts{required: true, cap: provCap, badge: dot}, func() {
			rowSelect(c, p, "provider", &d.Provider, menuProviders, providerLabels(),
				func(v string) { providerIcon(c, p, v) }, look)
		})
		a.providerSettings(c, p, d)
		// MiniMax-M4 always thinks (#2001).
		if !isMiniMaxM4(*d) {
			settingsRow(c, p, "thinking", T("Enable Thinking"), rowOpts{compact: true,
				cap: plain(T("Disable thinking for faster translations. Reasoning models think by default, which significantly slows down simple tasks."))}, func() {
				rowCheckbox(c, p, "thinking", &d.ThinkingEnabled)
			})
		} else {
			// The card's last child is then the hidden LiteLLM rows, so
			// the Thinking Level row over the card's end keeps its line.
			keepDivider()
		}
	})
	// Nop, then every action: a built-in one by its mode, another by its
	// id.
	modes, modeNames := []string{"nop"}, []string{T("Nop")}
	for _, act := range a.Store.Actions() {
		if act.Mode != "" {
			modes, modeNames = append(modes, act.Mode), append(modeNames, T(act.Name))
		} else {
			modes, modeNames = append(modes, strconv.FormatInt(act.ID, 10)), append(modeNames, act.Name)
		}
	}
	settingsGroup(c, p, "preferences", T("Translation preferences"), func() {
		settingsRow(c, p, "mode", T("Default Action"), rowOpts{}, func() {
			rowSelect(c, p, "mode", &d.DefaultTranslateMode, modes, modeNames, nil, selectLook{})
		})
		tc, tn := langOptions(lang.Targets(), "")
		settingsRow(c, p, "target", T("Default target language"), rowOpts{}, func() {
			rowSelect(c, p, "target", &d.DefaultTargetLanguage, tc[1:], tn[1:], nil, selectLook{searchable: true})
		})
		settingsRow(c, p, "detect", T("Language detection engine"), rowOpts{}, func() {
			segmented(c, p, "detect", &d.LanguageDetection, []segOpt{
				{id: "baidu", label: T("Baidu")}, {id: "google", label: T("Google")}, {id: "bing", label: T("Bing")}, {id: "local", label: T("Local")},
			}, T("Language detection engine"))
		})
		settingsRow(c, p, "icons", T("Show icon when text is selected"), rowOpts{compact: true,
			cap: transLink(T("It is highly recommended to disable this feature and use the Clip Extension"), "clipLink",
				"https://github.com/nextai-translator/nextai-translator/blob/main/CLIP-EXTENSIONS.md")}, func() {
			rowCheckbox(c, p, "icons", &d.AlwaysShowIcons)
		})
		settingsRow(c, p, "auto-translate", T("Auto Translate"), rowOpts{compact: true}, func() {
			rowCheckbox(c, p, "auto-translate", &d.AutoTranslate)
		})
		settingsRow(c, p, "select-input", T("Word selection in input"), rowOpts{compact: true}, func() {
			rowCheckbox(c, p, "select-input", &d.SelectInputElementsText)
		})
		settingsRow(c, p, "compact", T("Compact inline lookup mode"), rowOpts{compact: true,
			cap: plain(T("When enabled, text selection translation shows a compact popup with only the translated result"))}, func() {
			rowCheckbox(c, p, "compact", &d.UseCompactLookup)
		})
	})
	a.perActionModel(c, p, d)
	settingsGroup(c, p, "desktop", T("Desktop behavior"), func() {
		check := func(key, label string, v *bool, cap *caption) {
			settingsRow(c, p, key, label, rowOpts{compact: true, cap: cap}, func() { rowCheckbox(c, p, key, v) })
		}
		check("blur", T("Window background blur"), &d.EnableBackgroundBlur,
			plain(T("If the window background blur effect is enabled, please ensure to set the 'Theme' to 'Follow the System', as it is currently not possible to manually switch between light and dark themes when the window background blur is active.")))
		check("fixed", T("Fixed Position"), &d.RestorePreviousPosition, nil)
		check("startup", T("Run at startup"), &d.RunAtStartup, nil)
		dock := T("Hide the icon in the taskbar")
		if mygoGOOS == "darwin" {
			dock = T("Hide the icon in the Dock bar")
		}
		check("dock", dock, &d.HideTheIconInTheDock, nil)
		check("autohide", T("Auto hide window when out of focus"), &d.AutoHideWindowWhenOutOfFocus, nil)
		check("updates", T("Automatic check for updates"), &d.AutomaticCheckForUpdates, nil)
		check("no-stats", T("disable collecting statistics"), &d.DisableCollectingStatistics, nil)
	})
}

// numberWidth is how wide Chromium lays out the compact NumberInput.
const numberWidth = 87.8

// followOpenAIPath is Settings.tsx's onChange: with OpenAI, a change of
// provider or model (or of the custom name, with the custom model) sets the
// API path to the one OpenAI serves that model best on.
func (a *App) followOpenAIPath(d *settings.Settings) {
	model := d.APIModel
	if model == settings.CustomModelID {
		model = d.CustomModelName
	}
	key := d.Provider + "\x00" + d.APIModel + "\x00" + model
	if !a.set.pathSeen {
		a.set.pathSeen, a.set.pathKey = true, key
		return
	}
	if key == a.set.pathKey {
		return
	}
	a.set.pathKey = key
	if d.Provider != engine.OpenAI {
		return
	}
	d.APIURLPath = engine.RecommendedOpenAIAPIPath(model)
}

// providerKey is the key a provider's models are listed with.
func providerKey(d settings.Settings, provider string) string {
	for _, it := range providerItems(&d, provider) {
		if it.kind == itemSecret {
			return *it.value
		}
	}
	return ""
}

func (a *App) providerSettings(c *ui.Context, p palette, d *settings.Settings) {
	items := providerItems(d, d.Provider)
	var model *string
	for _, it := range items {
		if it.kind == itemModel {
			model = it.value
		}
	}
	if a.set.reveal == nil {
		a.set.reveal = map[string]bool{}
	}
	for _, it := range items {
		key := d.Provider + it.label
		o := rowOpts{required: it.required, cap: it.cap}
		switch it.kind {
		case itemCustom:
			if model == nil || *model != settings.CustomModelID {
				continue
			}
			settingsRow(c, p, key, it.label, o, func() { rowInput(c, p, key, it.value, false, nil, it.hint) })
		case itemModel:
			a.modelPickerRow(c, p, key, it.label, it.required, it.cap, d.Provider, providerKey(*d, d.Provider), *d, *it.value,
				func(v string) { *it.value = v })
		case itemSeg:
			settingsRow(c, p, key, it.label, o, func() {
				v := cmpOr(*it.value, it.def)
				if segmented(c, p, key, &v, it.seg, it.label) {
					*it.value = v
				}
			})
		case itemCheck:
			o.compact = true
			settingsRow(c, p, key, it.label, o, func() { rowCheckbox(c, p, key, it.check) })
		case itemText, itemSecret:
			secret := it.kind == itemSecret
			if secret && d.Provider == engine.OpenAI {
				cap := it.cap
				o.cap, o.capFn = nil, func() {
					ui.Column(c).Gap(3).Children(func() {
						captionRich(c, p, cap, 11.9)
						a.openAIPromotion(c, p, d.I18n)
					})
				}
			}
			settingsRow(c, p, key, it.label, o, func() {
				reveal := a.set.reveal[key]
				var r *bool
				if secret {
					r = &reveal
				}
				// No input takes the focus as it mounts: the key inputs'
				// autoFocus scrolled the page to them (#1987).
				rowInput(c, p, key, it.value, secret, r, it.hint)
				a.set.reveal[key] = reveal
			})
		}
	}
	if d.Provider == engine.Azure {
		settingsRow(c, p, "az-max", "Max Tokens", rowOpts{required: true, compact: true}, func() {
			v := float64(d.AzMaxWords)
			rowNumber(c, p, "az-max", &v, 0, 1<<31-1, &a.set.azText, numberWidth)
			d.AzMaxWords = int(v)
		})
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func (a *App) hotkeySettings(c *ui.Context, p palette, d *settings.Settings) {
	settingsGroup(c, p, "hotkeys", "", func() {
		a.hotkeyRow(c, p, T("Hotkey"), "hotkey", &d.Hotkey, "")
		a.hotkeyRow(c, p, T("Display window Hotkey"), "displayWindowHotkey", &d.DisplayWindowHotkey, "")
		if mygoGOOS != "linux" {
			a.hotkeyRow(c, p, T("OCR Hotkey"), "ocrHotkey", &d.OCRHotkey, "")
		}
		a.hotkeyRow(c, p, T("Quick Translator Hotkey"), "quickTranslatorHotkey", &d.QuickTranslatorHotkey,
			T("Open a non-activating panel that auto-detects the word or sentence you are reading."))
	})
}

// hotkeyRow is a row with the hotkey recorder, an optional caption, and
// the error registering it gave.
func (a *App) hotkeyRow(c *ui.Context, p palette, label, name string, v *string, caption string) {
	o := rowOpts{}
	if caption != "" {
		o.cap = plain(caption)
	}
	if err := a.set.hotkeyErrs[name]; err != nil {
		o.err = err.Error()
	}
	settingsRow(c, p, name, label, o, func() { rowHotkey(c, p, &a.set.recorder, name, v) })
}

func (a *App) proxySettings(c *ui.Context, p palette, d *settings.Settings) {
	if a.set.reveal == nil {
		a.set.reveal = map[string]bool{}
	}
	settingsGroup(c, p, "proxy", "", func() {
		settingsRow(c, p, "proxy-on", T("Enabled"), rowOpts{compact: true}, func() { rowCheckbox(c, p, "proxy-on", &d.Proxy.Enabled) })
		settingsRow(c, p, "proto", T("Protocol"), rowOpts{}, func() {
			v := cmpOr(d.Proxy.Protocol, "HTTP")
			if segmented(c, p, "proto", &v, []segOpt{{id: "HTTP", label: "HTTP"}, {id: "HTTPS", label: "HTTPS"}}, T("Protocol")) {
				d.Proxy.Protocol = v
			}
		})
		settingsRow(c, p, "server", T("Server"), rowOpts{}, func() { rowInput(c, p, "server", &d.Proxy.Server, false, nil, "") })
		settingsRow(c, p, "port", T("Port"), rowOpts{}, func() { rowPort(c, p, "port", &d.Proxy.Port) })
		settingsRow(c, p, "user", T("Username"), rowOpts{}, func() {
			rowInput(c, p, "user", &d.Proxy.BasicAuth.Username, false, nil, "")
		})
		settingsRow(c, p, "pass", T("Password"), rowOpts{}, func() {
			reveal := a.set.reveal["proxy-pass"]
			rowInput(c, p, "pass", &d.Proxy.BasicAuth.Password, true, &reveal, "")
			a.set.reveal["proxy-pass"] = reveal
		})
		settingsRow(c, p, "noproxy", T("No proxy"), rowOpts{}, func() { rowTextArea(c, p, "noproxy", &d.Proxy.NoProxy) })
		settingsRow(c, p, "tester", T("Proxy"), rowOpts{}, func() { a.proxyTester(c, p, d) })
	})
}
