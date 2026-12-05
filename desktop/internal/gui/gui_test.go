package gui

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/nextai-translator/nextai-translator/desktop/internal/settings"
	"github.com/nextai-translator/nextai-translator/desktop/internal/store"
	"github.com/nextai-translator/nextai-translator/desktop/internal/translate"
)

// newApp makes an App whose main-thread work queues up for the test to run.
func newApp(t *testing.T) (*App, chan func()) {
	t.Helper()
	dir := t.TempDir()
	st, err := settings.Open(filepath.Join(dir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := store.Open(filepath.Join(dir, "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	a := New(st, data)
	main := make(chan func(), 64)
	a.onMain = func(fn func()) { main <- fn }
	a.Languages = func() []string { return []string{"en-US"} }
	a.Detect = func(context.Context, *http.Client, string, string) string { return "en" }
	return a, main
}

// settle runs main-thread work until the translation ends.
func settle(t *testing.T, a *App, main chan func()) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for a.tr.running {
		select {
		case fn := <-main:
			fn()
		case <-deadline:
			t.Fatal("translation never finished")
		}
	}
}

func TestTranslateStreamsAndRecords(t *testing.T) {
	a, main := newApp(t)
	var got translate.Query
	a.Run = func(_ context.Context, q translate.Query, _ settings.Settings, _ *http.Client, onText func(string)) (translate.Result, error) {
		got = q
		onText("Bon")
		onText("jour")
		return translate.Result{Provider: "OpenAI", Model: "m"}, nil
	}
	tt := ui.NewTester(a.translatorView, 620, 600)
	a.SetInput("Hello", true)
	tt.Frame()
	settle(t, a, main)
	tt.Frame()
	if got.Text != "Hello" || got.Source != "en" || got.Target == "" || got.Target == "en" {
		t.Fatalf("query %+v", got)
	}
	if !tt.HasText("Bonjour") {
		t.Fatalf("output not shown: %q", tt.Texts())
	}
	h := a.Store.History(store.HistoryQuery{})
	if len(h) != 1 || h[0].TranslatedText != "Bonjour" || h[0].SourceLang != "en" {
		t.Fatalf("history %+v", h)
	}

	ht := ui.NewTester(a.historyView, 600, 500)
	ht.Frame()
	if !ht.HasText("Bonjour") {
		t.Fatalf("history view: %q", ht.Texts())
	}
}

func TestTranslateShowsError(t *testing.T) {
	a, main := newApp(t)
	a.Run = func(context.Context, translate.Query, settings.Settings, *http.Client, func(string)) (translate.Result, error) {
		return translate.Result{}, context.DeadlineExceeded
	}
	tt := ui.NewTester(a.translatorView, 620, 600)
	a.SetInput("Hello", true)
	settle(t, a, main)
	tt.Frame()
	if !tt.HasText(context.DeadlineExceeded.Error()) {
		t.Fatalf("error not shown: %q", tt.Texts())
	}
	if len(a.Store.History(store.HistoryQuery{})) != 0 {
		t.Fatal("failed run recorded")
	}
}

func TestStaleRunDropped(t *testing.T) {
	a, main := newApp(t)
	release := make(chan struct{})
	a.Run = func(ctx context.Context, q translate.Query, _ settings.Settings, _ *http.Client, onText func(string)) (translate.Result, error) {
		if q.Text == "first" {
			<-release
			onText("stale")
			return translate.Result{}, nil
		}
		onText("fresh")
		return translate.Result{}, nil
	}
	a.SetInput("first", true)
	a.SetInput("second", true)
	close(release)
	settle(t, a, main)
	// Let the first run's late posts arrive too.
	for {
		select {
		case fn := <-main:
			fn()
			continue
		case <-time.After(200 * time.Millisecond):
		}
		break
	}
	if a.tr.output != "fresh" {
		t.Fatalf("output %q", a.tr.output)
	}
}

func TestSettingsAndActionsRender(t *testing.T) {
	a, _ := newApp(t)
	a.set.draft, a.set.loaded = a.Settings.Get(), true
	st := ui.NewTester(a.settingsView, 640, 620)
	st.Frame()
	if !st.HasText(T("Save")) {
		t.Fatalf("settings: %q", st.Texts())
	}
	at := ui.NewTester(a.actionsView, 760, 560)
	at.Frame()
	if len(at.Texts()) == 0 {
		t.Fatal("actions view empty")
	}
}

func TestKeepRenewedTokens(t *testing.T) {
	base := settings.Settings{KimiAccessToken: "a1", KimiRefreshToken: "r1", ChatGLMAccessToken: "g1"}
	cur := settings.Settings{KimiAccessToken: "a2", KimiRefreshToken: "r2", ChatGLMAccessToken: "g2"}
	draft := base
	draft.ChatGLMAccessToken = "typed"
	keepRenewedTokens(&draft, base, cur)
	if draft.KimiAccessToken != "a2" || draft.KimiRefreshToken != "r2" || draft.ChatGLMAccessToken != "typed" {
		t.Fatalf("%+v", draft)
	}
}

// TestLastSyncTime checks the last sync against Node 22's
// new Date(...).toLocaleString(locale, {timeZone: "UTC"}), which writes
// it as Chromium's does (ICU 78.3, CLDR 48), in each of the app's
// languages: Chinese in Taiwan and Hong Kong puts a thin space before the
// time.
func TestLastSyncTime(t *testing.T) {
	times := []time.Time{
		time.Date(2026, 12, 2, 14, 3, 5, 0, time.UTC),
		time.Date(2026, 1, 5, 9, 7, 9, 0, time.UTC),
		time.Date(2026, 1, 5, 0, 7, 9, 0, time.UTC),
	}
	for _, tc := range []struct {
		locale string
		want   [3]string
	}{
		{"", [3]string{"12/2/2026, 2:03:05 PM", "1/5/2026, 9:07:09 AM", "1/5/2026, 12:07:09 AM"}},
		{"en-US", [3]string{"12/2/2026, 2:03:05 PM", "1/5/2026, 9:07:09 AM", "1/5/2026, 12:07:09 AM"}},
		{"en-GB", [3]string{"02/12/2026, 14:03:05", "05/01/2026, 09:07:09", "05/01/2026, 00:07:09"}},
		{"zh-CN", [3]string{"2026/12/2 14:03:05", "2026/1/5 09:07:09", "2026/1/5 00:07:09"}},
		{"zh-Hans-CN", [3]string{"2026/12/2 14:03:05", "2026/1/5 09:07:09", "2026/1/5 00:07:09"}},
		{"zh-TW", [3]string{"2026/12/2\u2009下午2:03:05", "2026/1/5\u2009上午9:07:09", "2026/1/5\u2009上午12:07:09"}},
		{"zh-Hant-TW", [3]string{"2026/12/2\u2009下午2:03:05", "2026/1/5\u2009上午9:07:09", "2026/1/5\u2009上午12:07:09"}},
		{"zh-HK", [3]string{"2/12/2026\u2009下午2:03:05", "5/1/2026\u2009上午9:07:09", "5/1/2026\u2009上午12:07:09"}},
		{"ja-JP", [3]string{"2026/12/2 14:03:05", "2026/1/5 9:07:09", "2026/1/5 0:07:09"}},
		{"ko-KR", [3]string{"2026. 12. 2. 오후 2:03:05", "2026. 1. 5. 오전 9:07:09", "2026. 1. 5. 오전 12:07:09"}},
		{"pt-BR", [3]string{"02/12/2026, 14:03:05", "05/01/2026, 09:07:09", "05/01/2026, 00:07:09"}},
		{"th-TH", [3]string{"2/12/2569 14:03:05", "5/1/2569 09:07:09", "5/1/2569 00:07:09"}},
		{"tr-TR", [3]string{"02.12.2026 14:03:05", "05.01.2026 09:07:09", "05.01.2026 00:07:09"}},
		// Arabic, with its right-to-left marks; Egypt and Saudi Arabia
		// write Arabic-Indic digits.
		{"ar", [3]string{"2\u200f/12\u200f/2026، 2:03:05 م", "5\u200f/1\u200f/2026، 9:07:09 ص", "5\u200f/1\u200f/2026، 12:07:09 ص"}},
		{"ar-AE", [3]string{"2\u200f/12\u200f/2026، 2:03:05 م", "5\u200f/1\u200f/2026، 9:07:09 ص", "5\u200f/1\u200f/2026، 12:07:09 ص"}},
		{"ar-MA", [3]string{"2\u200f/12\u200f/2026، 14:03:05", "5\u200f/1\u200f/2026، 09:07:09", "5\u200f/1\u200f/2026، 00:07:09"}},
		{"ar-EG", [3]string{"٢\u200f/١٢\u200f/٢٠٢٦، ٢:٠٣:٠٥ م", "٥\u200f/١\u200f/٢٠٢٦، ٩:٠٧:٠٩ ص", "٥\u200f/١\u200f/٢٠٢٦، ١٢:٠٧:٠٩ ص"}},
		{"ar-SA", [3]string{"٢\u200f/١٢\u200f/٢٠٢٦، ٢:٠٣:٠٥ م", "٥\u200f/١\u200f/٢٠٢٦، ٩:٠٧:٠٩ ص", "٥\u200f/١\u200f/٢٠٢٦، ١٢:٠٧:٠٩ ص"}},
	} {
		var langs []string
		if tc.locale != "" {
			langs = []string{tc.locale}
		}
		for i, tm := range times {
			if got := lastSyncTime(langs, tm); got != tc.want[i] {
				t.Errorf("lastSyncTime(%q, %v) = %q, want %q", tc.locale, tm, got, tc.want[i])
			}
		}
	}
}
