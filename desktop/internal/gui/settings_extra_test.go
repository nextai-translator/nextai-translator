package gui

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/nextai-translator/nextai-translator/desktop/internal/engine"
	"github.com/nextai-translator/nextai-translator/desktop/internal/store"
)

func TestPromoText(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   promoContent
		lang string
		want []promoSeg
	}{
		{"text", promoContent{Content: map[string]string{"en": "plain"}, Format: "text"}, "en", []promoSeg{{text: "plain"}}},
		{"fallback", promoContent{Content: map[string]string{"zh-Hans": "中文"}, Format: "text", Fallback: "zh-Hans"}, "en", []promoSeg{{text: "中文"}}},
		{"markdown", promoContent{Content: map[string]string{"en": "Try **this** [site](https://x.dev) now"}, Format: "markdown"}, "en",
			[]promoSeg{{text: "Try this "}, {text: "site", url: "https://x.dev"}, {text: " now"}}},
		{"html", promoContent{Content: map[string]string{"en": `<p>Go <a href="https://y.dev">here</a> &amp; more</p>`}, Format: "html"}, "en",
			[]promoSeg{{text: "Go "}, {text: "here", url: "https://y.dev"}, {text: " & more"}}},
	} {
		if got := promoText(tc.in, tc.lang); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %#v, want %#v", tc.name, got, tc.want)
		}
	}
}

func TestGeneralSettingsFields(t *testing.T) {
	a, _ := newApp(t)
	a.set.draft, a.set.loaded = a.Settings.Get(), true
	st := ui.NewTester(a.settingsView, 640, 4000)
	st.Frame()
	for _, s := range []string{T("UI font size"), T("Auto Translate"), T("Default Action")} {
		if !st.HasText(s) {
			t.Errorf("settings lacks %q: %q", s, st.Texts())
		}
	}
}

func TestAzureMaxTokens(t *testing.T) {
	a, _ := newApp(t)
	d := a.Settings.Get()
	d.Provider = engine.Azure
	a.set.draft, a.set.loaded = d, true
	st := ui.NewTester(a.settingsView, 640, 4000)
	st.Frame()
	if !st.HasText("Max Tokens") {
		t.Fatalf("no Max Tokens: %q", st.Texts())
	}
}

func TestActionFormClaudeThinking(t *testing.T) {
	a, _ := newApp(t)
	a.editAction(nil)
	a.act.draft.Provider = engine.OpenAI
	at := ui.NewTester(a.actionsView, 760, 1600)
	at.Frame()
	if at.HasText(T("Enable Extended Thinking")) {
		t.Fatal("thinking shown for OpenAI")
	}
	a.act.draft = store.Action{Provider: engine.Claude}
	at.Frame()
	if !at.HasText(T("Enable Extended Thinking")) || at.HasText(T("Thinking Level")) {
		t.Fatalf("claude, off: %q", at.Texts())
	}
	on := true
	a.act.draft.Thinking = &on
	at.Frame()
	if !at.HasText(T("Thinking Level")) || a.act.draft.ThinkingLevel != "medium" {
		t.Fatalf("claude, on: level %q, %q", a.act.draft.ThinkingLevel, at.Texts())
	}
}

// TestSettingsSnapshot writes the settings window's pages to PNGs in
// $SETTINGS_PNG, for checking the layout by eye against the Tauri app.
func TestSettingsSnapshot(t *testing.T) {
	dir := os.Getenv("SETTINGS_PNG")
	if dir == "" {
		t.Skip("SETTINGS_PNG not set")
	}
	a, _ := newApp(t)
	a.set.draft, a.set.loaded = a.Settings.Get(), true
	for _, dark := range []bool{false, true} {
		for tab := 0; tab < 2; tab++ {
			a.set.tab = tab
			st := ui.NewTester(a.settingsView, 720, 3200)
			st.SetDark(dark)
			st.Frame()
			name := filepath.Join(dir, fmt.Sprintf("settings-%d-dark=%v.png", tab, dark))
			f, err := os.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, st.Image()); err != nil {
				t.Fatal(err)
			}
			f.Close()
		}
	}
}

func TestPromotionsPersist(t *testing.T) {
	a, _ := newApp(t)
	defer func() {
		promos.header, promos.openai, promos.pickedHeader, promos.pickedOpenAI, promos.viewed = nil, nil, nil, nil, nil
	}()
	promos.header = []promoItem{{ID: "h1", CanNeverDis: true}}
	promos.openai = []promoItem{{ID: "o1"}}
	a.pickPromotions()
	if a.Store.GetItem("promotion:h1:showed") != "true" || a.Store.GetItem("promotion:last-show-timestamp") == "" {
		t.Fatal("the header promotion is not marked shown once picked")
	}
	if _, fresh := a.openAIPromo(); !fresh {
		t.Fatal("the OpenAI promotion is not new")
	}
	a.promotionEffects(engine.Claude)
	if a.Store.GetItem("promotion:o1:showed") != "" {
		t.Fatal("the OpenAI promotion is marked shown while another provider is set")
	}
	a.promotionEffects(engine.OpenAI)
	if _, fresh := a.openAIPromo(); fresh || a.Store.GetItem("promotion:o1:showed") != "true" {
		t.Fatal("the OpenAI promotion is not marked shown with OpenAI")
	}
	_ = a.Store.SetItem("promotion:h1:never_display", "true")
	if !a.promoNever(promos.pickedHeader) {
		t.Fatal("never display not read back")
	}
}
