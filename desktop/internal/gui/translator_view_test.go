package gui

import (
	"context"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/nextai-translator/nextai-translator/desktop/internal/engine"
	"github.com/nextai-translator/nextai-translator/desktop/internal/i18n"
	"github.com/nextai-translator/nextai-translator/desktop/internal/settings"
	"github.com/nextai-translator/nextai-translator/desktop/internal/store"
	"github.com/nextai-translator/nextai-translator/desktop/internal/translate"
)

// The translator's tests ask no real CDN where they are.
func init() { traceURL = "http://127.0.0.1:1/" }

// TestScreenshots saves the translator's states as PNGs in
// $NEXTAI_SHOTS, for looking at them next to the Tauri window.
func TestScreenshots(t *testing.T) {
	dir := os.Getenv("NEXTAI_SHOTS")
	if dir == "" {
		t.Skip("NEXTAI_SHOTS not set")
	}
	save := func(tt *ui.Tester, name string) {
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	for _, dark := range []bool{false, true} {
		suffix := "-light"
		if dark {
			suffix = "-dark"
		}
		a, main := newApp(t)
		a.Run = fakeRun("Bonjour le monde\n\nhello · /həˈloʊ/\n例句：How are you? (你好吗？)")
		tt := ui.NewTester(a.translatorView, 620, 760)
		tt.SetDark(dark)
		tt.Frame()
		save(tt, "empty"+suffix)
		a.SetInput("Hello world", true)
		settle(t, a, main)
		a.tr.input = "Hello world, again"
		a.tr.showWordbook = true
		tt.Frame()
		tt.Advance(time.Second)
		save(tt, "done"+suffix)
		a.Run = func(context.Context, translate.Query, settings.Settings, *http.Client, func(string)) (translate.Result, error) {
			return translate.Result{}, context.DeadlineExceeded
		}
		_ = a.Settings.Update(func(s *settings.Settings) { s.Provider = engine.ChatGPT })
		a.SetInput("Hello", true)
		settle(t, a, main)
		tt.Frame()
		tt.Advance(time.Second)
		save(tt, "error"+suffix)
		a.tr.ip = ipNoticeState{checkedFor: engine.ChatGPT + "\x00" + settings.Defaults().APIURL, done: true, loc: "CN"}
		a.openVocab("vocabulary")
		tt.Frame()
		tt.Advance(time.Second)
		save(tt, "vocab"+suffix)
	}

	// In Arabic the windows stay left to right, as the Tauri app's are,
	// and the translation takes the direction of the source language.
	a, main := newApp(t)
	_ = a.Settings.Update(func(s *settings.Settings) { s.I18n = "ar" })
	i18n.Set("ar")
	defer i18n.Set("en")
	a.set.draft, a.set.loaded = a.Settings.Get(), true
	st := ui.NewTester(a.settingsView, 640, 760)
	st.Frame()
	st.Advance(time.Second)
	save(st, "settings-ar")
	a.Run = fakeRun("Hello, world!")
	a.Detect = func(context.Context, *http.Client, string, string) string { return "ar" }
	tt := ui.NewTester(a.translatorView, 620, 760)
	tt.Frame()
	a.SetInput("مرحبا بالعالم، كيف حالك؟", true)
	settle(t, a, main)
	tt.Frame()
	tt.Advance(time.Second)
	save(tt, "translate-ar")

	// With the background blurred, the translation scrolls under the
	// header and the footer, fading out at both.
	a, main = newApp(t)
	_ = a.Settings.Update(func(s *settings.Settings) { s.EnableBackgroundBlur = true })
	a.Run = fakeRun(strings.Repeat("Bonjour le monde, comment allez-vous aujourd'hui ?\n\n", 14))
	tt = ui.NewTester(a.translatorView, 620, 760)
	tt.Frame()
	a.SetInput("Hello world", true)
	settle(t, a, main)
	tt.Frame()
	tt.Advance(time.Second)
	save(tt, "blur")

	// In Portuguese the tabs overflow a narrow window: the bar scrolls,
	// and Save shows on the Sync tab too. The segments wrap, stretched.
	for _, tab := range []int{0, syncTab} {
		a, _ = newApp(t)
		i18n.Set("pt-BR")
		_ = a.Settings.Update(func(s *settings.Settings) {
			s.I18n = "pt-BR"
			s.Provider = engine.MiniMax
			s.MiniMaxAPIModel = settings.MiniMaxM4Model
		})
		a.set.draft, a.set.base, a.set.loaded = a.Settings.Get(), a.Settings.Get(), true
		st = ui.NewTester(a.settingsView, 420, 900)
		st.Frame()
		if tab != 0 {
			// Scrolled to show part of the tab, which a click shows whole.
			end := a.set.tabScroll.MaxX
			if end <= 0 {
				t.Fatal("the tabs fit")
			}
			a.set.tabScroll.X = end - 30
			st.Frame()
			if err := st.Click(T("Sync")); err != nil {
				t.Fatal(err)
			}
			st.Frame()
			if a.set.tab != tab || a.set.tabScroll.X != end {
				t.Fatalf("tab %d, bar at %v of %v", a.set.tab, a.set.tabScroll.X, end)
			}
		}
		st.Advance(time.Second)
		save(st, "settings-pt-"+strconv.Itoa(tab))
	}
}

// The cases of src/common/components/PhoneticText.spec.ts.
func TestParsePhoneticSegments(t *testing.T) {
	seg := func(kind, text, speech string) phoneticSegment { return phoneticSegment{kind, text, speech} }
	cases := []struct {
		in   string
		want []phoneticSegment
	}{
		{"1. hello · /həˈloʊ/", []phoneticSegment{seg("text", "1. hello · ", ""), seg("phonetic", "/həˈloʊ/", "hello")}},
		{"hello\n[English]· /həˈloʊ/", []phoneticSegment{seg("text", "hello\n[English]· ", ""), seg("phonetic", "/həˈloʊ/", "hello")}},
		{"Open /usr/local/bin", []phoneticSegment{seg("text", "Open /usr/local/bin", "")}},
		{"例句：How are you? (你好吗？)", []phoneticSegment{seg("text", "例句：", ""), seg("example", "How are you?", "How are you?"), seg("text", " (你好吗？)", "")}},
		{"2. She said hi.（她打了招呼。）", []phoneticSegment{seg("text", "2. ", ""), seg("example", "She said hi.", "She said hi."), seg("text", "（她打了招呼。）", "")}},
		{"1 How are you?（你好吗？）", []phoneticSegment{seg("text", "1 ", ""), seg("example", "How are you?", "How are you?"), seg("text", "（你好吗？）", "")}},
		{"1. an expression of greeting", []phoneticSegment{seg("text", "1. an expression of greeting", "")}},
	}
	for _, c := range cases {
		if got := parsePhoneticSegments(c.in, ""); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q:\n got %+v\nwant %+v", c.in, got, c.want)
		}
	}
}

func TestSplitWords(t *testing.T) {
	got := splitWords("I'm well-known, 你好 ok")
	want := []wordPart{{"I'm", true}, {" ", false}, {"well-known", true}, {", 你好 ", false}, {"ok", true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestParseDictionary(t *testing.T) {
	body := `[{"word":"hello","phonetics":[{"text":""},{"text":"/həˈləʊ/"}],
	"meanings":[{"partOfSpeech":"noun","definitions":[{"definition":""},{"definition":"A greeting.","example":""},{"definition":"x","example":"Hello there"}]},
	{"partOfSpeech":"verb","definitions":[{"definition":"To greet."}]},
	{"partOfSpeech":"interjection","definitions":[{"definition":"third"}]}],
	"sourceUrls":["https://en.wiktionary.org/wiki/hello"]}]`
	p := parseDictionary([]byte(body), "Hello")
	if p == nil || p.word != "hello" || p.phonetic != "/həˈləʊ/" || p.sourceURL != "https://en.wiktionary.org/wiki/hello" {
		t.Fatalf("preview %+v", p)
	}
	want := []wordMeaning{{"noun", "A greeting.", "Hello there"}, {"verb", "To greet.", ""}}
	if !reflect.DeepEqual(p.meanings, want) {
		t.Fatalf("meanings %+v", p.meanings)
	}
	if parseDictionary([]byte(`[]`), "x") != nil || parseDictionary([]byte(`{`), "x") != nil {
		t.Fatal("empty or bad body gave a preview")
	}
}

func TestLookupWord(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/hello":
			_, _ = w.Write([]byte(`[{"word":"hello","meanings":[{"partOfSpeech":"noun","definitions":[{"definition":"A greeting."}]}]}]`))
		case "/boom":
			w.WriteHeader(500)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	p, err := lookupWord(ctx, srv.Client(), srv.URL+"/", "Hello")
	if err != nil || p == nil || p.word != "hello" {
		t.Fatalf("hello: %+v %v", p, err)
	}
	if p, err := lookupWord(ctx, srv.Client(), srv.URL+"/", "zzz"); err != nil || p != nil {
		t.Fatalf("404: %+v %v", p, err)
	}
	if _, err := lookupWord(ctx, srv.Client(), srv.URL+"/", "boom"); err == nil {
		t.Fatal("500 gave no error")
	}
}

// The card shows 220ms after the pointer rests on a word and hides 130ms
// after it leaves both the word and the card.
func TestWordCardTiming(t *testing.T) {
	var st wordCardState
	now := time.Unix(0, 0)
	st.hoverKey, st.hoverWord = "w1", "hello"
	if wait := st.step(now, true); wait != wordCardShowDelay || st.key != "" {
		t.Fatalf("first: wait %v key %q", wait, st.key)
	}
	st.step(now.Add(100*time.Millisecond), true)
	if st.key != "" {
		t.Fatal("shown too soon")
	}
	st.step(now.Add(wordCardShowDelay), true)
	if st.key != "w1" || st.word != "hello" {
		t.Fatalf("not shown: %+v", st)
	}
	st.beginFrame()
	left := now.Add(300 * time.Millisecond)
	if wait := st.step(left, true); wait != wordCardHideDelay || st.key == "" {
		t.Fatalf("leave: wait %v key %q", wait, st.key)
	}
	st.cardHovered = true
	st.step(left.Add(200*time.Millisecond), true)
	if st.key == "" {
		t.Fatal("hid while the card had the pointer")
	}
	st.cardHovered = false
	st.step(left.Add(250*time.Millisecond), true)
	st.step(left.Add(250*time.Millisecond+wordCardHideDelay), true)
	if st.key != "" {
		t.Fatal("never hid")
	}
	st.hoverKey = "w2"
	st.step(now, false)
	if st.key != "" || st.pendingKey != "" {
		t.Fatal("disabled card kept state")
	}
}

func TestIPNoticeHelpers(t *testing.T) {
	if got := parseTraceLoc("fl=1\nh=chat.openai.com\nloc=CN\nip=1.2.3.4\n"); got != "CN" {
		t.Fatalf("loc %q", got)
	}
	if parseTraceLoc("nothing") != "" {
		t.Fatal("loc from nothing")
	}
	d := settings.Defaults()
	if !usingOpenAIOfficial(d) {
		t.Fatal("defaults are OpenAI's")
	}
	s := d
	s.Provider = engine.ChatGPT
	if !usingOpenAIOfficial(s) {
		t.Fatal("ChatGPT on the default URL")
	}
	s.Provider = engine.Claude
	if usingOpenAIOfficial(s) {
		t.Fatal("Claude is not OpenAI")
	}
	s = d
	s.APIURL = "https://proxy.example"
	if usingOpenAIOfficial(s) {
		t.Fatal("a proxy is not OpenAI")
	}
	b, l, a := splitTransLink("Visit <0>the list</0> now")
	if b != "Visit " || l != "the list" || a != " now" {
		t.Fatalf("split %q %q %q", b, l, a)
	}
	if b, l, _ := splitTransLink("plain"); b != "plain" || l != "" {
		t.Fatal("plain split")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("loc=US\n"))
	}))
	defer srv.Close()
	if got := fetchTraceLoc(context.Background(), srv.Client(), srv.URL); got != "US" {
		t.Fatalf("fetch %q", got)
	}
}

func TestCheckImageFiles(t *testing.T) {
	if p, err := checkImageFiles([]string{"/a/B.PNG"}); err != nil || p != "/a/B.PNG" {
		t.Fatalf("png: %q %v", p, err)
	}
	if _, err := checkImageFiles([]string{"a.png", "b.png"}); err != errOneFile {
		t.Fatalf("two: %v", err)
	}
	if _, err := checkImageFiles([]string{"a.pdf"}); err != errFileType {
		t.Fatalf("pdf: %v", err)
	}
	big := filepath.Join(t.TempDir(), "big.png")
	if err := os.WriteFile(big, make([]byte, maxImageSize+1), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readImageFile(big); err != errImageSize {
		t.Fatalf("big: %v", err)
	}
}

func TestCountTokens(t *testing.T) {
	// As js-tiktoken counts them; the sentence as the Tauri editor showed.
	cases := map[string]int{"": 0, "hello world": 2, "Hi!": 2, "  ": 1,
		"Typing a sentence to count its tokens here": 9}
	for in, want := range cases {
		if got := countTokens(in); got != want {
			t.Errorf("%q: %d, want %d (pieces %q)", in, got, want, cl100kPieces(in))
		}
	}
	pieces := cl100kPieces("I'm here.\n\n  ok 12345")
	want := []string{"I", "'m", " here", ".\n\n", " ", " ok", " ", "123", "45"}
	if !slices.Equal(pieces, want) {
		t.Errorf("pieces %q, want %q", pieces, want)
	}
}

func TestHighlightRanges(t *testing.T) {
	got := highlightRanges("Apple pie, an apple a day", []string{"apple", " "})
	want := [][2]int{{0, 5}, {14, 19}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	if got := highlightRanges("我爱苹果", []string{"苹果"}); !reflect.DeepEqual(got, [][2]int{{2, 4}}) {
		t.Fatalf("runes: %v", got)
	}
}

func TestVocabHelpers(t *testing.T) {
	if got := csvName(time.UnixMilli(1700000000123)); got != "nextai-translator-collection-1700000000123.csv" {
		t.Fatal(got)
	}
	if !usedWord([]string{"Apple"}, " apple ") || usedWord([]string{"apple"}, "pie") {
		t.Fatal("usedWord")
	}
}

func TestStatusWords(t *testing.T) {
	a, _ := newApp(t)
	a.tr.ran = navEntry{actionID: 1, actionMode: store.ModeTranslate, source: "en", target: "zh-Hans"}
	if r, d := a.statusWords(); r != "Translating..." || d != "Translated" {
		t.Fatal(r, d)
	}
	a.tr.ran.target = "en"
	if r, d := a.statusWords(); r != "Polishing..." || d != "Polished" {
		t.Fatal(r, d)
	}
	a.tr.ran = navEntry{actionID: 99}
	if r, d := a.statusWords(); r != "Processing..." || d != "Processed" {
		t.Fatal(r, d)
	}
	a.tr.ran = navEntry{actionID: 1, actionMode: store.ModeExplainCode}
	if _, d := a.statusWords(); d != "Explained" {
		t.Fatal(d)
	}
	s := settings.Defaults()
	s.I18n = "zh-Hans"
	if got := docLink(s, "kimi"); !strings.HasSuffix(got, "/docs/kimi-cn.md") {
		t.Fatal(got)
	}
	s.I18n = "en"
	if got := docLink(s, "kimi"); !strings.HasSuffix(got, "/docs/kimi.md") {
		t.Fatal(got)
	}
}

// fakeRun answers every query with out.
func fakeRun(out string) func(context.Context, translate.Query, settings.Settings, *http.Client, func(string)) (translate.Result, error) {
	return func(_ context.Context, _ translate.Query, _ settings.Settings, _ *http.Client, onText func(string)) (translate.Result, error) {
		onText(out)
		return translate.Result{}, nil
	}
}

func TestTranslatorPillAndButtons(t *testing.T) {
	a, main := newApp(t)
	a.Run = fakeRun("Bonjour")
	tt := ui.NewTester(a.translatorView, 620, 600)
	a.SetInput("Hello", true)
	tt.Frame()
	settle(t, a, main)
	tt.Frame()
	if !tt.HasText("Translated") || !tt.HasText("👍") {
		t.Fatalf("pill: %q", tt.Texts())
	}
	for _, label := range []string{T("Upload an image for OCR translation"), T("Retry"), T("Copy to clipboard"), T("Clear input"), T("Go to Settings"), T("History")} {
		if _, ok := tt.Access(label); !ok {
			t.Errorf("no %q", label)
		}
	}
	// The word book's buttons show once it is toggled.
	if _, ok := tt.Access(T("Collection Review")); ok {
		t.Fatal("review shown before the toggle")
	}
	if err := tt.Click(T("words are collected", "0")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Access(T("Collection Review")); !ok {
		t.Fatal("review not shown after the toggle")
	}
	// Copying the output puts it on the clipboard.
	a.tr.showWordbook = false
	tt.Frame()
	// The submit row shows once the input differs from what was run.
	if tt.HasText(T("Submit")) {
		t.Fatal("submit shown for the text run")
	}
	a.tr.input = "Hello there"
	tt.Frame()
	if !tt.HasText(T("Submit")) || !tt.HasText("Press <Enter> to submit, <Shift+Enter> for a new line.") {
		t.Fatalf("submit row missing: %q", tt.Texts())
	}
}

func TestTranslatorErrorBox(t *testing.T) {
	a, main := newApp(t)
	_ = a.Settings.Update(func(s *settings.Settings) { s.Provider = engine.ChatGPT })
	a.Run = func(context.Context, translate.Query, settings.Settings, *http.Client, func(string)) (translate.Result, error) {
		return translate.Result{}, context.DeadlineExceeded
	}
	tt := ui.NewTester(a.translatorView, 620, 600)
	a.SetInput("Hello", true)
	settle(t, a, main)
	tt.Frame()
	if !tt.HasText("Error") || !tt.HasText("😢") || !tt.HasText("FAQ Page") {
		t.Fatalf("error box: %q", tt.Texts())
	}
}

func TestTranslatorNavAndInsertButtons(t *testing.T) {
	a, main := newApp(t)
	a.Run = fakeRun("A")
	tt := ui.NewTester(a.translatorView, 620, 600)
	a.SetInput("one", true)
	settle(t, a, main)
	a.SetInput("two", true)
	settle(t, a, main)
	tt.Frame()
	if _, ok := tt.Access(T("Back")); !ok {
		t.Fatalf("no back after two runs")
	}
	// Forward only looks disabled, as the Tauri div styled so: clicking it
	// goes nowhere.
	if _, ok := tt.Access(T("Forward")); !ok || a.tr.nav.canForward() {
		t.Fatalf("forward: shown %v, can go forward %v", ok, a.tr.nav.canForward())
	}
	found := false
	for _, n := range tt.AccessAll() {
		if strings.HasPrefix(n.Name, T("Insert into previous input")) {
			found = true
		}
	}
	if !found {
		t.Fatal("no insert button")
	}
}
