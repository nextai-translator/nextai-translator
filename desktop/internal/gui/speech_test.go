package gui

import (
	"context"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/nextai-translator/nextai-translator/desktop/internal/settings"
	"github.com/nextai-translator/nextai-translator/desktop/internal/sys"
	"github.com/nextai-translator/nextai-translator/desktop/internal/tts"
)

func TestTTSProviderChoice(t *testing.T) {
	old := localSpeech
	localSpeech = func() bool { return true }
	defer func() { localSpeech = old }()
	for _, c := range []struct {
		provider, lang string
		local          bool
	}{
		{"", "en", true},
		{"LocalTTS", "zh-Hans", true},
		{"EdgeTTS", "zh-Hant", true},
		{"LocalTTS", "fr", false},
		{"WebSpeech", "en", false},
	} {
		s := settings.Settings{TTS: settings.TTS{Provider: c.provider}}
		if got := usesLocal(ttsProvider(s), c.lang); got != c.local {
			t.Errorf("%q %q: local %v", c.provider, c.lang, got)
		}
	}
	localSpeech = func() bool { return false }
	if usesLocal(providerLocal, "en") {
		t.Fatal("a build without sherpa-onnx reads with the system")
	}
}

func TestVoicesFor(t *testing.T) {
	vs := []sys.Voice{
		{ID: "a", Name: "Alex", Lang: "en-US"},
		{ID: "a2", Name: "Alex", Lang: "en-GB"},
		{ID: "d", Name: "Daniel", Lang: "en_GB"},
		{ID: "t", Name: "Ting-Ting", Lang: "zh-CN"},
		{ID: "x", Name: "Upper", Lang: "EN-US"},
	}
	var names []string
	for _, v := range voicesFor(vs, "en") {
		names = append(names, v.ID)
	}
	if !reflect.DeepEqual(names, []string{"a", "d"}) {
		t.Fatalf("en voices %v", names)
	}
	if got := voicesFor(vs, "zh-Hans"); len(got) != 1 || got[0].ID != "t" {
		t.Fatalf("zh-Hans voices %v", got)
	}
	local := voicesFor(localVoices(), "yue")
	if len(local) != 1 || local[0].ID != "melo-tts-zh-en" {
		t.Fatalf("yue local voices %v", local)
	}
}

func TestFormatDownloadSize(t *testing.T) {
	for in, want := range map[float64]string{
		0: "0 B", -1: "0 B", 512: "512 B", 1536: "1.5 KB",
		167006755: "159 MB", 12.34 * 1024 * 1024: "12.3 MB", 3 * 1024 * 1024 * 1024 * 1024: "3072 GB",
	} {
		if got := formatDownloadSize(in); got != want {
			t.Errorf("formatDownloadSize(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestTTSToasts(t *testing.T) {
	a, _ := newApp(t)
	now := time.Now()
	a.onTTSProgress(tts.Progress{Lang: "zh", Phase: "downloading", Downloaded: 1, Total: 10}, now)
	a.onTTSProgress(tts.Progress{Lang: "en", Phase: "downloading", Downloaded: 1, Total: 10}, now)
	if len(a.sp.toasts) != 2 || a.sp.toasts[0].lang != "en" {
		t.Fatalf("toasts %v", a.sp.toasts)
	}
	a.onTTSProgress(tts.Progress{Lang: "zh", Phase: "extracting", Downloaded: 10, Total: 10}, now)
	if len(a.sp.toasts) != 2 || a.sp.toasts[1].p.Phase != "extracting" || !a.sp.toasts[1].until.IsZero() {
		t.Fatal("a toast is updated where it is")
	}
	a.onTTSProgress(tts.Progress{Lang: "zh", Phase: "ready"}, now)
	if z := a.sp.toasts[1]; z.text != "MeloTTS Chinese voice is ready" || z.until != now.Add(1800*time.Millisecond) {
		t.Fatalf("ready %q %v", z.text, z.until.Sub(now))
	}
	a.onTTSProgress(tts.Progress{Lang: "en", Phase: "error", Message: "x"}, now)
	if e := a.sp.toasts[0]; e.text != "Failed to download Kokoro English voice" || e.until != now.Add(5*time.Second) {
		t.Fatalf("error %q", e.text)
	}
}

// run runs main-thread work until cond holds.
func run(t *testing.T, main chan func(), cond func() bool) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for !cond() {
		select {
		case fn := <-main:
			fn()
		case <-deadline:
			t.Fatal("timed out")
		}
	}
}

func TestSpeakLocalWords(t *testing.T) {
	oldSpeak, oldLocal := speakLocal, localSpeech
	defer func() { speakLocal, localSpeech = oldSpeak, oldLocal }()
	localSpeech = func() bool { return true }
	release := make(chan struct{})
	var got tts.Options
	speakLocal = func(ctx context.Context, o tts.Options) error {
		got = o
		o.OnStart()
		o.OnWord(0)
		o.OnWord(2)
		<-release
		return nil
	}
	a, main := newApp(t)
	a.Say = func(context.Context, string, string, string, float64, float64) error {
		t.Error("the system voice read local text")
		return nil
	}
	rate, vol := 15.0, 40.0
	s := settings.Settings{TTS: settings.TTS{Rate: &rate, Volume: &vol}}
	text := "Hello, 你好"
	var words []string
	a.speakWords("out", text, "en", s, func(start, end int) { words = append(words, text[start:end]) })
	if a.sp.speaking != "out" || a.sp.started {
		t.Fatal("loading")
	}
	run(t, main, func() bool { return len(words) == 2 })
	if !a.sp.started || !reflect.DeepEqual(words, []string{"Hello", "好"}) {
		t.Fatalf("started %v words %q", a.sp.started, words)
	}
	if got.Rate != 1.5 || got.Volume != .4 || got.Lang != "en" || got.Client == nil {
		t.Fatalf("options %+v", got)
	}
	close(release)
	run(t, main, func() bool { return a.sp.speaking == "" })
}

func TestSpeakSystemAndStop(t *testing.T) {
	oldLocal := localSpeech
	defer func() { localSpeech = oldLocal }()
	localSpeech = func() bool { return true }
	a, main := newApp(t)
	type call struct {
		lang, voice string
		rate, vol   float64
	}
	calls := make(chan call, 2)
	a.Say = func(ctx context.Context, text, l, voice string, rate, vol float64) error {
		calls <- call{l, voice, rate, vol}
		<-ctx.Done()
		return ctx.Err()
	}
	zero := 0.0
	s := settings.Settings{TTS: settings.TTS{Volume: &zero, Voices: []settings.TTSVoice{{Lang: "fr", Voice: "amelie"}}}}
	a.speak("k", "Bonjour", "fr", s)
	if c := <-calls; c != (call{"fr", "amelie", 1, 1}) {
		t.Fatalf("call %+v", c)
	}
	run(t, main, func() bool { return a.sp.started })
	a.speak("k", "Bonjour", "fr", s) // the same speaker again stops it
	if a.sp.speaking != "" || a.sp.cancel != nil {
		t.Fatal("not stopped")
	}
	// What the stopped speech posts after does not touch the next one.
	a.Say = func(context.Context, string, string, string, float64, float64) error { return errors.New("no voice") }
	a.speak("j", "Bonjour", "fr", s)
	run(t, main, func() bool { return a.sp.speaking == "" })
	if a.sp.speakErr != "no voice" {
		t.Fatalf("err %q", a.sp.speakErr)
	}
}

// shot saves tt's frame as name.png in $NEXTAI_SHOTS, for a look.
func shot(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("NEXTAI_SHOTS")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestTTSSettingsView(t *testing.T) {
	a, _ := newApp(t)
	d := a.Settings.Get()
	d.TTS.Voices = []settings.TTSVoice{{Lang: "zh-Hans", Voice: "melo-tts-zh-en"}, {Lang: "en"}}
	a.Voices = func() ([]sys.Voice, error) { t.Error("system voices listed for LocalTTS"); return nil, nil }
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Padding(20).Children(func() { a.ttsSettings(c, pal(c), &d) })
	}, 560, 760)
	tt.Frame()
	for _, s := range []string{"Provider", "Local TTS (MeloTTS / Kokoro)", "Rate", "Volume", "Voice",
		"MeloTTS Chinese + English", "Please select a voice", "Add"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	shot(t, tt, "tts-settings-local")
	if err := tt.Click("Add"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Please select a language") {
		t.Fatalf("no language select: %q", tt.Texts())
	}
	d.TTS.Provider = providerSystem
	a.Voices = func() ([]sys.Voice, error) { return nil, nil }
	a.sp.adding = false
	tt.Frame()
	if tt.HasText("MeloTTS Chinese + English") {
		t.Fatal("local voices listed for the system provider")
	}
	// As tauri-ref/settings-tts-light.png: System Default, no voices.
	d.TTS.Voices = nil
	a.sp.loaded, a.sp.loading = true, false
	ref := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Padding(0, 25).Grow(1).Background(pal(c).bg).Children(func() { a.ttsSettings(c, pal(c), &d) })
	}, 660, 560)
	ref.SetScale(2)
	ref.Frame()
	shot(t, ref, "tts-settings-system")
}

func TestTTSNotifierView(t *testing.T) {
	a, main := newApp(t)
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Grow(1).Background(pal(c).bg).Children(func() { a.ttsNotifier(c, pal(c)) })
	}, 420, 260)
	tt.Frame()
	now := tt.Now()
	a.onTTSProgress(tts.Progress{Lang: "en", Phase: "downloading", Downloaded: 120 << 20, Total: 305 << 20, BytesPerSecond: 3.4 * (1 << 20)}, now)
	a.onTTSProgress(tts.Progress{Lang: "zh", Phase: "extracting", Downloaded: 167006755, Total: 167006755}, now)
	tt.Frame()
	tt.Advance(time.Second)
	for _, s := range []string{"Downloading Kokoro English voice", "39%", "120 MB / 305 MB", "3.4 MB/s",
		"Installing MeloTTS Chinese voice", "100%", "Verifying and extracting…"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	shot(t, tt, "tts-toasts")
	a.onTTSProgress(tts.Progress{Lang: "zh", Phase: "ready"}, tt.Now())
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasText("MeloTTS Chinese voice is ready") {
		t.Fatalf("no ready line: %q", tt.Texts())
	}
	shot(t, tt, "tts-toast-ready")
	tt.Advance(2 * time.Second)
	if tt.HasText("MeloTTS Chinese voice is ready") || len(a.sp.toasts) != 1 {
		t.Fatalf("the ready line stays: %q", tt.Texts())
	}
	select {
	case <-main:
	default:
	}
}
