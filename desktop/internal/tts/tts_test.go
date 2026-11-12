package tts

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

func TestIsLanguage(t *testing.T) {
	if !IsLanguage("en") || !IsLanguage("zh-Hans") || IsLanguage("fr") {
		t.Fatal("languages differ from LOCAL_TTS_LANGUAGES")
	}
}

func TestSplitText(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []string
	}{
		{"## Title\nRead [the guide](https://example.com).\n```ts\nconst hidden = true\n```", []string{"Title", "Read the guide."}},
		{"Version 1.25 is ready. Continue?", []string{"Version 1.25 is ready.", "Continue?"}},
		{"One. Two. Three. Four.", []string{"One.", "Two.", "Three.", "Four."}},
		{"**Bold** 🎉 → ok", []string{"Bold ok"}},
		{"   ", nil},
	} {
		if got := SplitText(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("SplitText(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	chunks := SplitText(strings.Repeat("这是一段用于测试本地语音合成分块行为的中文内容，", 12))
	if len(chunks) < 2 {
		t.Fatalf("got %d chunks", len(chunks))
	}
	for _, c := range chunks {
		if utf8.RuneCountInString(c) > 30 {
			t.Fatalf("chunk %q is over 30", c)
		}
	}
	// English cuts after a space in the second half.
	long := strings.Repeat("word ", 30)
	for _, c := range SplitText(long) {
		if utf8.RuneCountInString(c) > 80 || strings.HasSuffix(c, " ") {
			t.Fatalf("chunk %q", c)
		}
	}
}

func TestSegment(t *testing.T) {
	text := "Hello, nice to meet you."
	parts := Segment(text)
	var all strings.Builder
	var words []string
	for i, p := range parts {
		all.WriteString(p.Text)
		if text[p.Start:p.End] != p.Text {
			t.Fatalf("part %d offsets", i)
		}
		if p.IsWord {
			if p.WordIndex != len(words) {
				t.Fatalf("word %q index %d", p.Text, p.WordIndex)
			}
			words = append(words, p.Text)
		}
	}
	if all.String() != text {
		t.Fatalf("parts join to %q", all.String())
	}
	if !reflect.DeepEqual(words, []string{"Hello", "nice", "to", "meet", "you"}) {
		t.Fatalf("words %q", words)
	}
	zh := Words("你好！很高兴见到你。")
	if len(zh) != 8 || zh[0].Text != "你" {
		t.Fatalf("Chinese words %v", zh)
	}
	if w := Words("don't stop"); len(w) != 2 || w[0].Text != "don't" {
		t.Fatalf("apostrophe %v", w)
	}
	if w := Words("abc中文"); len(w) != 1 {
		t.Fatalf("a letter run takes the Han after it, as in JavaScript: %v", w)
	}
}

func TestWordStarts(t *testing.T) {
	s := WordStarts("Hello, nice to meet you.")
	if s[0] != 0 || s[len(s)-1] >= 1 {
		t.Fatalf("starts %v", s)
	}
	for i := 1; i < len(s); i++ {
		if s[i] <= s[i-1] {
			t.Fatalf("starts not ordered %v", s)
		}
	}
	if FindWordIndex("Hello, nice to meet you.", 7) != 1 {
		t.Fatal("FindWordIndex")
	}
	if WordStarts("Hello, world")[1] <= WordStarts("Hello world")[1] {
		t.Fatal("comma pause")
	}
	m := WordStarts("a mysterious egg")
	if m[2]-m[1] <= (m[1]-m[0])*2 {
		t.Fatalf("syllables %v", m)
	}
}

func TestModelFor(t *testing.T) {
	for _, c := range []struct {
		text, lang string
		want       Kind
		err        bool
	}{
		{"你好 world", "en", Chinese, false},
		{"hello", "en", English, false},
		{"hello", "zh-Hant", Chinese, false},
		{"hello", "lzh", Chinese, false},
		{"bonjour", "fr", 0, true},
	} {
		k, err := ModelFor(c.text, c.lang)
		if (err != nil) != c.err || err == nil && k != c.want {
			t.Errorf("ModelFor(%q, %q) = %v, %v", c.text, c.lang, k, err)
		}
	}
	if _, err := ModelFor("x", "fr"); err.Error() != "local TTS does not support language: fr" {
		t.Fatal(err)
	}
}

func TestRoot(t *testing.T) {
	r, err := Root()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(r) != "tts" || filepath.Base(filepath.Dir(r)) != appIdentifier {
		t.Fatalf("root %s", r)
	}
}

func TestNormalizeAndFades(t *testing.T) {
	s := []float32{0.1, -0.5, 0.25}
	normalizePeak(s, 0.95)
	if s[1] != -0.95 {
		t.Fatalf("peak %v", s)
	}
	q := []float32{0.001, 0}
	normalizePeak(q, 0.95)
	if q[0] != 0.008 {
		t.Fatalf("gain is capped at 8: %v", q)
	}
	f := make([]float32, 1000)
	for i := range f {
		f[i] = 1
	}
	edgeFades(f, 24000) // 288 frames
	if f[0] != 0 || f[999] != 0 || f[144] != 0.5 || f[500] != 1 {
		t.Fatalf("fades %v %v %v %v", f[0], f[999], f[144], f[500])
	}
	if got := resample([]float32{0, 1, 0, 1}, 2, 4); len(got) != 8 || got[1] != 0.5 {
		t.Fatalf("resample %v", got)
	}
}

func tarBz2(t *testing.T, write func(tw *tar.Writer)) string {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	write(tw)
	tw.Close()
	// compress/bzip2 only decodes: use the system's bzip2 to encode.
	dir := t.TempDir()
	p := filepath.Join(dir, "a.tar")
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runBzip2(p); err != nil {
		t.Skip("no bzip2:", err)
	}
	return p + ".bz2"
}

func TestExtractStaysInRoot(t *testing.T) {
	add := func(tw *tar.Writer, name, body string) {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write([]byte(body))
	}
	archive := tarBz2(t, func(tw *tar.Writer) {
		tw.WriteHeader(&tar.Header{Name: "m/", Mode: 0o755, Typeflag: tar.TypeDir})
		add(tw, "m/model.onnx", "model")
		add(tw, "../evil", "x")
		add(tw, "/abs", "x")
		tw.WriteHeader(&tar.Header{Name: "m/link", Linkname: "model.onnx", Typeflag: tar.TypeSymlink})
		tw.WriteHeader(&tar.Header{Name: "m/out", Linkname: "../../etc/passwd", Typeflag: tar.TypeSymlink})
	})
	root := filepath.Join(t.TempDir(), "root")
	if err := extract(archive, root); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "m", "link")); string(b) != "model" {
		t.Fatalf("link copied as %q", b)
	}
	for _, p := range []string{filepath.Join(root, "..", "evil"), filepath.Join(root, "m", "out")} {
		if _, err := os.Lstat(p); err == nil {
			t.Fatalf("%s extracted", p)
		}
	}
}

func TestDownloadTriesMirrors(t *testing.T) {
	root := t.TempDir()
	var urls []string
	var mu sync.Mutex
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		urls = append(urls, r.URL.String())
		mu.Unlock()
		return &http.Response{StatusCode: 200, Body: ioNop("not the model"), ContentLength: 13, Request: r}, nil
	})}
	var phases []string
	off := OnProgress(func(p Progress) { phases = append(phases, p.Phase) })
	defer off()
	err := download(context.Background(), client, English, root)
	if err == nil || !strings.HasPrefix(err.Error(), "download en TTS model: https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/kokoro-en-v0_19.tar.bz2: model archive checksum mismatch") {
		t.Fatalf("err %v", err)
	}
	if len(urls) != 3 || !strings.HasPrefix(urls[0], "https://release.yansu.app/") {
		t.Fatalf("urls %v", urls)
	}
	if phases[0] != "downloading" || phases[len(phases)-1] != "error" {
		t.Fatalf("phases %v", phases)
	}
	if _, err := os.Stat(filepath.Join(root, "kokoro-en-v0_19.tar.bz2.part")); err == nil {
		t.Fatal("the .part file is left")
	}
}

func TestSpeakSkipsFailedPieces(t *testing.T) {
	var calls []string
	var n atomic.Int32
	synthesize = func(ctx context.Context, _ *http.Client, text, lang string, rate float64) ([]float32, int, error) {
		calls = append(calls, text)
		if n.Add(1) == 1 {
			return nil, 0, errors.New("one bad chunk")
		}
		s := make([]float32, 2400)
		for i := range s {
			s[i] = 0.5
		}
		return s, 24000, nil
	}
	defer func() { synthesize = Synthesize }()
	started := 0
	var words []int
	var wmu sync.Mutex
	err := Speak(context.Background(), Options{Text: "One. Two. Three. Four.", Lang: "en", Rate: 1, Volume: 1,
		OnStart: func() { started++ },
		OnWord:  func(i int) { wmu.Lock(); words = append(words, i); wmu.Unlock() },
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(calls, []string{"One.", "Two.", "Three.", "Four."}) || started != 1 {
		t.Fatalf("calls %v started %d", calls, started)
	}
	if !reflect.DeepEqual(words, []int{1, 2, 3}) {
		t.Fatalf("words %v", words)
	}
}

func TestSpeakAllFail(t *testing.T) {
	synthesize = func(context.Context, *http.Client, string, string, float64) ([]float32, int, error) {
		return nil, 0, errors.New("bad")
	}
	defer func() { synthesize = Synthesize }()
	if err := Speak(context.Background(), Options{Text: "One. Two.", Lang: "en"}); err == nil || err.Error() != "bad" {
		t.Fatal(err)
	}
}

func TestSpeakStops(t *testing.T) {
	synthesize = func(context.Context, *http.Client, string, string, float64) ([]float32, int, error) {
		return make([]float32, 240000), 24000, nil
	}
	defer func() { synthesize = Synthesize }()
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(100 * time.Millisecond); cancel() }()
	start := time.Now()
	if err := Speak(ctx, Options{Text: "One.", Lang: "en"}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("did not stop")
	}
}
