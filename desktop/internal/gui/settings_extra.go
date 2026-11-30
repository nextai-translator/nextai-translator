package gui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"math/rand/v2"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/nextai-translator/nextai-translator/desktop/internal/engine"
	"github.com/nextai-translator/nextai-translator/desktop/internal/settings"
	"github.com/nextai-translator/nextai-translator/desktop/internal/store"
)

// Parts of the Tauri settings form beyond its plain fields: the
// per-action model box, the proxy tester and the promotions.

// borderOpaque is Base Web's borderOpaque.
func borderOpaque(p palette) ui.Color {
	if p.dark {
		return ui.RGB(51, 51, 51)
	}
	return ui.RGB(226, 226, 226)
}

// perActionState is the per-action model box. The action picked stays
// picked across openings of the window, as in the Tauri app.
type perActionState struct {
	loadedFor  int64 // the action the fields below were read from; 0 for none
	useCustom  bool
	provider   string
	model      string
	customName bool
	thinking   bool
	level      string

	models  map[string][]string // the providers' models, as listed
	loading map[string]bool
	asked   map[string]bool
}

var lastPerAction int64

// smallLabel is the box's 12px gray label over a control.
func smallLabel(c *ui.Context, p palette, s string) {
	// A page div: the page's font, spacing and line height.
	plainText(ui.Text(c, s)).Margin(0, 0, 4, 0).FontSize(12).LineHeight(1.6).TextColor(p.secondary).Wrap()
}

// perActionModel is Settings.tsx's PerActionModelConfig: it picks an
// action and gives it a provider and model of its own, saving each change
// to the action at once.
func (a *App) perActionModel(c *ui.Context, p palette, d *settings.Settings) {
	st := &a.set.perAction
	actions := a.Store.Actions()
	var sel *store.Action
	for i := range actions {
		if actions[i].ID == lastPerAction {
			sel = &actions[i]
		}
	}
	if sel == nil && len(actions) > 0 {
		sel, lastPerAction = &actions[0], actions[0].ID
	}
	if sel != nil && st.loadedFor != sel.ID {
		st.loadedFor = sel.ID
		st.useCustom = sel.Provider != "" || sel.APIModel != ""
		st.provider = cmpOr(sel.Provider, d.Provider)
		st.model, st.customName = sel.APIModel, false
		st.thinking = sel.Thinking != nil && *sel.Thinking
		st.level = cmpOr(sel.ThinkingLevel, "medium")
	}
	save := func() {
		if sel == nil {
			return
		}
		act := *sel
		if st.useCustom {
			th := st.thinking
			act.Provider, act.APIModel, act.Thinking, act.ThinkingLevel = st.provider, st.model, &th, st.level
		} else {
			act.Provider, act.APIModel, act.Thinking, act.ThinkingLevel = "", "", nil, ""
		}
		if _, err := a.Store.UpdateAction(act); err != nil {
			a.set.saveErr = err.Error()
		}
	}
	ui.Column(c).Margin(0, 0, 16, 0).Padding(16).Radius(8).Border(1, borderOpaque(p)).Children(func() {
		plainText(ui.Text(c, T("Per-Action Model"))).Margin(0, 0, 12, 0).FontSize(14).FontWeight(600).LineHeight(1.6).TextColor(p.text)
		ui.Column(c).Margin(0, 0, 12, 0).Children(func() {
			smallLabel(c, p, T("Select an action to configure its model"))
			ids, names := make([]string, len(actions)), make([]string, len(actions))
			for i, act := range actions {
				ids[i], names[i] = itoa(act.ID), act.Name
				if act.Builtin() {
					names[i] = T(act.Name)
				}
			}
			cur := itoa(lastPerAction)
			if formSelect(c, p, "per-action", &cur, ids, names, nil, false) {
				for _, act := range actions {
					if itoa(act.ID) == cur {
						lastPerAction = act.ID
					}
				}
			}
		})
		if sel == nil {
			return
		}
		ui.Column(c).Margin(0, 0, 12, 0).Children(func() {
			if formCheckboxLabel(c, p, "per-action-on", &st.useCustom, T("Use custom model for this action"), 13) {
				save()
			}
		})
		if !st.useCustom {
			plainText(ui.Text(c, T("Using global settings"))).FontSize(12).LineHeight(1.6).Italic().TextColor(p.tertiary)
			return
		}
		ui.Column(c).Margin(0, 0, 8, 0).Children(func() {
			smallLabel(c, p, T("Action Provider"))
			if formSelect(c, p, "per-action-provider", &st.provider, menuProviders, providerLabels(),
				func(v string) { providerIcon(c, p, v) }, false) {
				st.model, st.customName = "", false
				save()
			}
		})
		provider := cmpOr(st.provider, d.Provider)
		ui.Column(c).Margin(0, 0, 8, 0).Children(func() {
			smallLabel(c, p, T("Action Model"))
			a.perActionModelSelect(c, p, d, provider, save)
		})
		if st.customName {
			ui.Column(c).Margin(0, 0, 8, 0).Children(func() {
				smallLabel(c, p, T("Custom Model Name"))
				in := ui.Column(c)
				in.Children(func() { formInput(c, p, "per-action-custom", &st.model, false, nil, "e.g. claude-sonnet-4-20250514") })
				if in.FocusLeft() {
					save()
				}
			})
		}
		if st.provider == engine.Claude {
			ui.Column(c).Margin(0, 0, 8, 0).Children(func() {
				if formCheckboxLabel(c, p, "per-action-thinking", &st.thinking, T("Enable Extended Thinking"), 13) {
					save()
				}
			})
			if st.thinking {
				ui.Column(c).Margin(0, 0, 8, 0).Children(func() {
					smallLabel(c, p, T("Thinking Level"))
					if formSelect(c, p, "per-action-level", &st.level, []string{"low", "medium", "high"},
						[]string{T("Low"), T("Medium"), T("High")}, nil, false) {
						save()
					}
				})
			}
		}
	})
}

// perActionModelSelect is the APIModelSelector of the box: the provider's
// models, listed with the keys typed in the form, and Custom when the
// provider takes a model name of its own.
func (a *App) perActionModelSelect(c *ui.Context, p palette, d *settings.Settings, provider string, save func()) {
	st := &a.set.perAction
	if st.models == nil {
		st.models, st.loading, st.asked = map[string][]string{}, map[string]bool{}, map[string]bool{}
	}
	if !st.asked[provider] {
		st.asked[provider] = true
		a.loadPerActionModels(*d, provider)
	}
	values := append([]string(nil), st.models[provider]...)
	if st.model != "" && !st.customName && !contains(values, st.model) {
		values = append([]string{st.model}, values...)
	}
	labels := append([]string(nil), values...)
	draft := *d
	if hasCustom(providerItems(&draft, provider)) {
		values, labels = append(values, settings.CustomModelID), append(labels, T("Custom"))
	}
	cur := st.model
	if st.customName {
		cur = settings.CustomModelID
	}
	ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Children(func() {
			if formSelect(c, p, "per-action-model", &cur, values, labels, nil, true) {
				if cur == settings.CustomModelID {
					st.customName, st.model = true, ""
				} else {
					st.customName, st.model = false, cur
					save()
				}
			}
		})
		b := ui.Row(c.Key("per-action-refresh")).Size(40, 36).Center().Radius(8).Background(p.control).
			Cursor(ui.CursorPointer).TextColor(p.text).Label(T("Refresh model list")).Tooltip(T("Refresh model list"))
		b.Children(func() {
			if st.loading[provider] {
				ui.Spinner(c).Size(14, 14)
			} else {
				ui.Icon(c, riIoRefreshSharp).Size(16, 16)
			}
		})
		if b.Clicked() && !st.loading[provider] {
			a.loadPerActionModels(*d, provider)
		}
	})
}

func (a *App) loadPerActionModels(d settings.Settings, provider string) {
	st := &a.set.perAction
	st.loading[provider] = true
	client := a.httpClient(d)
	go func() {
		var ids []string
		if e, err := engine.New(provider, d, client); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			models, _ := e.ListModels(ctx, "")
			cancel()
			for _, m := range models {
				ids = append(ids, m.ID)
			}
			sort.Strings(ids)
		}
		a.post(func() {
			st.loading[provider] = false
			st.models[provider] = ids
		})
	}()
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// proxyTest is ProxyTester.tsx's result.
type proxyTest struct {
	testing bool
	done    bool
	ok      bool
	err     string
	ip      string
	place   string // flag, country, city, organization
	took    time.Duration
	h       float32 // the notification's height, kept while a test runs
}

// proxyTester asks api.ip.sb through the proxy typed in the form, enabled
// or not, and shows where the requests come out.
func (a *App) proxyTester(c *ui.Context, p palette, d *settings.Settings) {
	t := &a.set.proxyTest
	ui.Column(c).Padding(10, 0).Children(func() {
		if t.testing && t.h > 0 {
			// The last result's room, so that the form, scrolled down to
			// the button, does not shrink and scroll back up under it.
			ui.Column(c.Key("result")).Margin(10, 0).Height(t.h)
		}
		if !t.testing && t.done {
			// Base Web's inline notification: notificationPositive or
			// notificationNegativeBackground (positive50 or negative50,
			// positive700 or negative700 when dark) under primaryA text in
			// font300, 16 of padding, 8 of radius.
			bg := ui.RGB(0xE6, 0xF2, 0xED)
			if !t.ok {
				bg = ui.RGB(0xFF, 0xEF, 0xED)
			}
			fg := ui.RGB(0, 0, 0)
			if p.dark {
				bg, fg = ui.RGB(0x10, 0x46, 0x2D), ui.RGB(0xE2, 0xE2, 0xE2)
				if !t.ok {
					bg = ui.RGB(0x5A, 0x0A, 0x00)
				}
			}
			note := ui.Column(c.Key("result")).Margin(10, 0).Padding(16).Radius(8).Background(bg).TextColor(fg)
			t.h = note.LayoutBounds().H
			note.Children(func() {
				line := func(s string) { ui.Text(c, s).FontSize(16).LineHeight(24.0 / 16).TextColor(fg).Wrap().Selectable() }
				if t.ok {
					line(T("Your proxy is working fine"))
					line("IP: " + t.ip)
					line(T("Location") + ": " + t.place)
					line(fmt.Sprintf("%s: %dms", T("Time consumed"), t.took.Milliseconds()))
				} else {
					line(T("Your proxy is not working"))
					if t.err != "" {
						line(t.err)
					}
				}
			})
		}
		ui.Row(c).Children(func() {
			b := ui.Row(c.Key("proxy-test")).Height(36).Padding(10, 12).Gap(8).Radius(8).AlignItems(ui.Center).
				Background(p.primaryBg).TextColor(p.primaryFg).Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton)
			b.Children(func() {
				if t.testing {
					ui.Spinner(c).Size(12, 12)
				} else {
					ui.Icon(c, riBsRocketTakeoff).Size(12, 12)
				}
				ui.Text(c, T("Test")).FontSize(14).FontWeight(500).LineHeight(16.0 / 14).SingleLine()
			})
			if b.Clicked() && !t.testing {
				a.testProxy(*d)
			}
		})
	})
}

func (a *App) testProxy(d settings.Settings) {
	t := &a.set.proxyTest
	t.testing, t.err = true, ""
	d.Proxy.Enabled = true // the tester ignores the switch, as Tauri's does
	client := engine.NewHTTPClient(d)
	go func() {
		start := time.Now()
		var res struct {
			IP          string `json:"ip"`
			Country     string `json:"country"`
			CountryCode string `json:"country_code"`
			City        string `json:"city"`
			Org         string `json:"asn_organization"`
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := func() error {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.ip.sb/geoip", nil)
			if err != nil {
				return err
			}
			// api.ip.sb refuses Go's default agent (403); the Tauri app's
			// fetch sends none.
			req.Header.Set("User-Agent", "")
			resp, err := client.Do(req)
			if err != nil {
				// Said as the Tauri app's HTTP client said it.
				return fmt.Errorf("error sending request for url (%s)", req.URL)
			}
			defer resp.Body.Close()
			if resp.StatusCode < 200 || resp.StatusCode > 299 {
				// A refusal is a page, not JSON: say what it was.
				return fmt.Errorf("https://api.ip.sb/geoip: %s", resp.Status)
			}
			return json.NewDecoder(resp.Body).Decode(&res)
		}()
		took := time.Since(start)
		a.post(func() {
			*t = proxyTest{done: true, ok: err == nil, took: took, h: t.h}
			if err != nil {
				t.err = err.Error()
				return
			}
			t.ip = res.IP
			t.place = strings.Join(strings.Fields(strings.Join([]string{flag(res.CountryCode), res.Country, res.City, res.Org}, " ")), " ")
		})
	}()
}

// flag is the emoji flag of a two-letter country code.
func flag(code string) string {
	if len(code) != 2 {
		return ""
	}
	var b strings.Builder
	for _, r := range strings.ToUpper(code) {
		if r < 'A' || r > 'Z' {
			return ""
		}
		b.WriteRune(0x1F1E6 + r - 'A')
	}
	return b.String()
}

var riBsRocketTakeoff = svg(`<svg xmlns="http://www.w3.org/2000/svg" fill="currentColor" viewBox="0 0 16 16"><path d="M9.752 6.193c.599.6 1.73.437 2.528-.362s.96-1.932.362-2.531c-.599-.6-1.73-.438-2.528.361-.798.8-.96 1.933-.362 2.532"/><path d="M15.811 3.312c-.363 1.534-1.334 3.626-3.64 6.218l-.24 2.408a2.56 2.56 0 0 1-.732 1.526L8.817 15.85a.51.51 0 0 1-.867-.434l.27-1.899c.04-.28-.013-.593-.131-.956a9 9 0 0 0-.249-.657l-.082-.202c-.815-.197-1.578-.662-2.191-1.277-.614-.615-1.079-1.379-1.275-2.195l-.203-.083a10 10 0 0 0-.655-.248c-.363-.119-.675-.172-.955-.132l-1.896.27A.51.51 0 0 1 .15 7.17l2.382-2.386c.41-.41.947-.67 1.524-.734h.006l2.4-.238C9.005 1.55 11.087.582 12.623.208c.89-.217 1.59-.232 2.08-.188.244.023.435.06.57.093q.1.026.16.045c.184.06.279.13.351.295l.029.073a3.5 3.5 0 0 1 .157.721c.055.485.051 1.178-.159 2.065m-4.828 7.475.04-.04-.107 1.081a1.54 1.54 0 0 1-.44.913l-1.298 1.3.054-.38c.072-.506-.034-.993-.172-1.418a9 9 0 0 0-.164-.45c.738-.065 1.462-.38 2.087-1.006M5.205 5c-.625.626-.94 1.351-1.004 2.09a9 9 0 0 0-.45-.164c-.424-.138-.91-.244-1.416-.172l-.38.054 1.3-1.3c.245-.246.566-.401.91-.44l1.08-.107zm9.406-3.961c-.38-.034-.967-.027-1.746.163-1.558.38-3.917 1.496-6.937 4.521-.62.62-.799 1.34-.687 2.051.107.676.483 1.362 1.048 1.928.564.565 1.25.941 1.924 1.049.71.112 1.429-.067 2.048-.688 3.079-3.083 4.192-5.444 4.556-6.987.183-.771.18-1.345.138-1.713a3 3 0 0 0-.045-.283 3 3 0 0 0-.3-.041Z"/><path d="M7.009 12.139a7.6 7.6 0 0 1-1.804-1.352A7.6 7.6 0 0 1 3.794 8.86c-1.102.992-1.965 5.054-1.839 5.18.125.126 3.936-.896 5.054-1.902Z"/></svg>`)

// Promotions, from the Tauri app's configs repository: a notice under the
// settings header and one under the OpenAI key. Their links open only
// after the user agrees to the promotion's disclaimer.

const promotionsURL = "https://raw.githubusercontent.com/nextai-translator/nextai-translator-configs/main/promotions.json"

type promoContent struct {
	Content  map[string]string `json:"content"`
	Format   string            `json:"format"` // markdown, html, text
	Fallback string            `json:"fallback_language"`
}

type promoItem struct {
	ID          string       `json:"id"`
	Promotion   promoContent `json:"promotion"`
	Disclaimer  promoContent `json:"disclaimer"`
	DocLink     string       `json:"configuration_doc_link"`
	StartedAt   string       `json:"started_at"`
	EndedAt     string       `json:"ended_at"`
	CanNeverDis bool         `json:"can_never_display"`
}

// promos holds the fetched promotions and the ones picked to show. Which
// were shown and which the user closed for good are kept in the store
// under the Tauri app's localStorage keys.
var promos struct {
	sync.Mutex
	loading        bool
	body           []byte // the last response, to pick again only when it changed
	header, openai []promoItem
	pickedHeader   *promoItem
	pickedOpenAI   *promoItem
	viewed         *promoItem // the OpenAI promotion whose view was tracked
}

const promoLastShowKey = "promotion:last-show-timestamp"

func promoShowedKey(id string) string { return "promotion:" + id + ":showed" }
func promoNeverKey(id string) string  { return "promotion:" + id + ":never_display" }

func (a *App) promoShowed(item *promoItem) bool {
	return item != nil && a.Store.GetItem(promoShowedKey(item.ID)) == "true"
}

// setPromoShowed marks item shown and, as promotion.ts does, when.
func (a *App) setPromoShowed(item *promoItem) {
	if item == nil {
		return
	}
	_ = a.Store.SetItem(promoShowedKey(item.ID), "true")
	_ = a.Store.SetItem(promoLastShowKey, time.Now().UTC().Format("2006-01-02T15:04:05.000Z"))
}

func (a *App) promoNever(item *promoItem) bool {
	return item != nil && a.Store.GetItem(promoNeverKey(item.ID)) == "true"
}

// watchPromotions fetches the promotions now, every 10 minutes and when
// the settings window takes the focus, which also picks them again, as
// Settings.tsx does while it is mounted.
func (a *App) watchPromotions(w *mygo.Window) {
	a.fetchPromotions()
	stop := make(chan struct{})
	w.OnClosed(func() { close(stop) })
	w.OnFocus(func() {
		a.pickPromotions()
		a.fetchPromotions()
	})
	go func() {
		t := time.NewTicker(10 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				a.post(a.fetchPromotions)
			}
		}
	}()
}

// fetchPromotions fetches the promotions, and picks one of each kind
// again when they changed.
func (a *App) fetchPromotions() {
	promos.Lock()
	if promos.loading {
		promos.Unlock()
		return
	}
	promos.loading = true
	promos.Unlock()
	client := a.httpClient(a.Settings.Get())
	go func() {
		raw := func() []byte {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s?ts=%d", promotionsURL, time.Now().UnixMilli()), nil)
			if err != nil {
				return nil
			}
			resp, err := client.Do(req)
			if err != nil {
				return nil
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return nil
			}
			b, err := io.ReadAll(resp.Body)
			if err != nil {
				return nil
			}
			return b
		}()
		var body struct {
			OpenAI []promoItem `json:"openai_api_key"`
			Header []promoItem `json:"settings_header"`
		}
		ok := raw != nil && json.Unmarshal(raw, &body) == nil
		a.post(func() {
			promos.Lock()
			promos.loading = false
			changed := ok && !bytes.Equal(raw, promos.body)
			if changed {
				promos.body, promos.header, promos.openai = raw, body.Header, body.OpenAI
			}
			promos.Unlock()
			if changed {
				a.pickPromotions()
			}
		})
	}()
}

// pickPromotions picks the header and OpenAI promotions; the header one
// counts as shown once picked.
func (a *App) pickPromotions() {
	promos.Lock()
	header := a.choosePromotion(promos.header)
	promos.pickedHeader, promos.pickedOpenAI = header, a.choosePromotion(promos.openai)
	promos.Unlock()
	a.setPromoShowed(header)
}

// choosePromotion is promotion.ts's choicePromotionItem: a random one of
// those running, preferring one not shown yet.
func (a *App) choosePromotion(items []promoItem) *promoItem {
	now := time.Now()
	var avail, fresh []*promoItem
	for i := range items {
		it := &items[i]
		if t, err := time.Parse(time.RFC3339, it.StartedAt); err == nil && t.After(now) {
			continue
		}
		if t, err := time.Parse(time.RFC3339, it.EndedAt); err == nil && t.Before(now) {
			continue
		}
		avail = append(avail, it)
		if !a.promoShowed(it) {
			fresh = append(fresh, it)
		}
	}
	if len(fresh) > 0 {
		return fresh[rand.IntN(len(fresh))]
	}
	if len(avail) > 0 {
		return avail[rand.IntN(len(avail))]
	}
	return nil
}

// openAIPromo is the OpenAI promotion picked, and whether it is new to the
// user, which puts a dot by the provider select and its OpenAI option.
func (a *App) openAIPromo() (*promoItem, bool) {
	promos.Lock()
	item := promos.pickedOpenAI
	promos.Unlock()
	return item, item != nil && !a.promoShowed(item)
}

// promotionEffects marks the OpenAI promotion shown, and tracks its view,
// while OpenAI is the provider.
func (a *App) promotionEffects(provider string) {
	item, _ := a.openAIPromo()
	var view *promoItem
	if provider == engine.OpenAI && item != nil {
		view = item
		if !a.promoShowed(item) {
			a.setPromoShowed(item)
		}
	}
	promos.Lock()
	track := view != nil && view != promos.viewed
	promos.viewed = view
	promos.Unlock()
	if track {
		a.track("promotion_view", map[string]any{"id": view.ID})
	}
}

// promoDot is the warning300 dot of a promotion not seen yet.
func promoDot(c *ui.Context) {
	ui.Row(c).Size(7.2, 7.2).Radius(3.6).Background(ui.RGB(0xFF, 0xCF, 0x70))
}

// promoSeg is a run of a promotion's text, a link when url is set.
type promoSeg struct{ text, url string }

var (
	mdLink   = regexp.MustCompile(`\[([^\]]+)\]\(([^)\s]+)\)`)
	htmlLink = regexp.MustCompile(`(?is)<a\b[^>]*\bhref=["']([^"']+)["'][^>]*>(.*?)</a>`)
	htmlTag  = regexp.MustCompile(`(?s)<[^>]+>`)
	mdMarks  = regexp.MustCompile("[*_`#>]+")
)

// promoText is the item's text in the user's language, cut into runs.
func promoText(item promoContent, lang string) []promoSeg {
	s := item.Content[lang]
	if s == "" {
		s = item.Content[item.Fallback]
	}
	var re *regexp.Regexp
	clean := func(t string) string { return t }
	textFirst := true
	switch item.Format {
	case "markdown":
		re, clean = mdLink, func(t string) string { return mdMarks.ReplaceAllString(t, "") }
	case "html":
		re, textFirst = htmlLink, false
		clean = func(t string) string { return html.UnescapeString(htmlTag.ReplaceAllString(t, "")) }
	default:
		return []promoSeg{{text: s}}
	}
	var out []promoSeg
	last := 0
	for _, m := range re.FindAllStringSubmatchIndex(s, -1) {
		if t := clean(s[last:m[0]]); t != "" {
			out = append(out, promoSeg{text: t})
		}
		text, url := s[m[2]:m[3]], s[m[4]:m[5]]
		if !textFirst {
			text, url = url, text
		}
		out = append(out, promoSeg{text: clean(text), url: url})
		last = m[1]
	}
	if t := clean(s[last:]); t != "" {
		out = append(out, promoSeg{text: t})
	}
	return out
}

// promoParagraph draws a promotion's text; its links ask for the
// disclaimer first.
func (a *App) promoParagraph(c *ui.Context, item *promoItem, content promoContent, lang string, color ui.Color, size float32) {
	ui.RichText(c).FontSize(size).LineHeight(1.6).TextColor(color).Wrap().Children(func() {
		for i, s := range promoText(content, lang) {
			if s.url == "" {
				ui.Text(c, s.text)
				continue
			}
			l := ui.Text(c.Key(i), s.text).Underline().Cursor(ui.CursorPointer)
			if l.Clicked() {
				if strings.HasPrefix(s.url, "http") && item != nil {
					a.set.disclaimer, a.set.agreeLink = item, s.url
					a.track("promotion_disclaimer_view", map[string]any{"id": item.ID})
				} else {
					_ = mygo.Shell.OpenExternal(s.url)
				}
			}
		}
	})
}

// headerPromotion is the notice under the settings header, Base Web's
// info notification (accent50, or accent700 when dark).
func (a *App) headerPromotion(c *ui.Context, p palette, lang string) {
	promos.Lock()
	item := promos.pickedHeader
	promos.Unlock()
	if item == nil || a.promoNever(item) {
		return
	}
	bg := ui.RGB(0xEF, 0xF3, 0xFE)
	if p.dark {
		bg = ui.RGB(0x10, 0x2C, 0x60)
	}
	ui.Row(c).Margin(10, 25, 0, 25).Padding(6, 8, 6, 14).Radius(8).Background(bg).AlignItems(ui.Start).Gap(8).Children(func() {
		ui.Column(c).Grow(1).Basis(0).Children(func() { a.promoParagraph(c, item, item.Promotion, lang, p.text, 12) })
		if item.CanNeverDis {
			b := ui.Row(c.Key("promo-close")).Size(18, 18).Center().Cursor(ui.CursorPointer).TextColor(p.text).Label(T("Close"))
			b.Children(func() { ui.Icon(c, iconModalClose).Size(16, 16) })
			if b.Clicked() {
				_ = a.Store.SetItem(promoNeverKey(item.ID), "true")
			}
		}
	})
}

// openAIPromotion is the box under the OpenAI key's caption, on warning100.
func (a *App) openAIPromotion(c *ui.Context, p palette, lang string) {
	item, _ := a.openAIPromo()
	if item == nil {
		return
	}
	fg := p.text
	if p.dark {
		fg = ui.RGB(0, 0, 0)
	}
	ui.Column(c).Margin(8, 0, 0, 0).Padding(10, 14).Gap(4).Radius(12).Background(ui.RGB(0xFF, 0xF2, 0xD9)).Children(func() {
		a.promoParagraph(c, item, item.Promotion, lang, fg, 12)
		if item.DocLink != "" {
			ui.Row(c).Gap(3).AlignItems(ui.Center).TextColor(fg).Children(func() {
				ui.Icon(c, riIoIosHelpCircleOutline).Size(12, 12)
				ui.Link(c, T("How to Use"), item.DocLink).FontSize(12).Underline().TextColor(fg)
			})
		}
	})
}

var riIoIosHelpCircleOutline = svg(`<svg xmlns="http://www.w3.org/2000/svg" fill="currentColor" viewBox="0 0 512 512"><path d="M256 76c48.1 0 93.3 18.7 127.3 52.7S436 207.9 436 256s-18.7 93.3-52.7 127.3S304.1 436 256 436c-48.1 0-93.3-18.7-127.3-52.7S76 304.1 76 256s18.7-93.3 52.7-127.3S207.9 76 256 76m0-28C141.1 48 48 141.1 48 256s93.1 208 208 208 208-93.1 208-208S370.9 48 256 48z"/><path d="M256.7 160c37.5 0 63.3 20.8 63.3 50.7 0 19.8-9.6 33.5-28.1 44.4-17.4 10.1-23.3 17.5-23.3 30.3v7.9h-34.7l-.3-8.6c-1.7-20.6 5.5-33.4 23.6-44 16.9-10.1 24-16.5 24-28.9s-12-21.5-26.9-21.5c-15.1 0-26 9.8-26.8 24.6H192c.7-32.2 24.5-54.9 64.7-54.9zm-26.3 171.4c0-11.5 9.6-20.6 21.4-20.6 11.9 0 21.5 9 21.5 20.6s-9.6 20.6-21.5 20.6-21.4-9-21.4-20.6z"/></svg>`)

// disclaimerDialog asks to agree before a promotion's link opens.
func (a *App) disclaimerDialog(c *ui.Context, p palette, lang string) {
	open := a.set.disclaimer != nil
	if !open {
		return
	}
	item := a.set.disclaimer
	modal(c, p, "disclaimer", &open, T("Disclaimer"), func() {
		a.promoParagraph(c, nil, item.Disclaimer, lang, p.text, 14)
		ui.Row(c).Margin(20, 0, 0, 0).Gap(12).Children(func() {
			ui.Spacer(c)
			no := ui.Row(c.Key("disagree")).Height(36).Padding(10, 12).Radius(8).AlignItems(ui.Center).
				Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton)
			no.Children(func() { ui.Text(c, T("Disagree")).FontSize(14).FontWeight(500).SingleLine() })
			if no.Clicked() {
				open = false
			}
			yes := ui.Row(c.Key("agree")).Height(36).Padding(10, 12).Radius(8).AlignItems(ui.Center).
				Background(p.primaryBg).TextColor(p.primaryFg).Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton)
			yes.Children(func() { ui.Text(c, T("Agree and continue")).FontSize(14).FontWeight(500).SingleLine() })
			if yes.Clicked() {
				id := ""
				if item, _ := a.openAIPromo(); item != nil {
					id = item.ID
				}
				a.track("promotion_clicked", map[string]any{"id": id})
				if a.set.agreeLink != "" {
					_ = mygo.Shell.OpenExternal(a.set.agreeLink)
				}
			}
		})
	})
	if !open {
		a.set.disclaimer = nil
	}
}
