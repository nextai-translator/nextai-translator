package tts

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
)

// TestRealSpeech downloads the models where they are missing, and reads
// Chinese and English aloud through the system's output. It runs with
// NEXTAI_TTS_REAL=1, on a machine with speakers.
func TestRealSpeech(t *testing.T) {
	if os.Getenv("NEXTAI_TTS_REAL") == "" {
		t.Skip("set NEXTAI_TTS_REAL=1 to download the models and play them")
	}
	if !Supported {
		t.Skip("no sherpa-onnx build here")
	}
	if err := Available(); err != nil {
		t.Fatal("load sherpa-onnx:", err)
	}
	root, _ := Root()
	t.Log("models in", root)
	off := OnProgress(func(p Progress) {
		if p.Phase != "downloading" || p.Downloaded == p.Total {
			t.Logf("progress %s %s %d/%d %s", p.Lang, p.Phase, p.Downloaded, p.Total, p.Message)
		}
	})
	defer off()
	for _, c := range []struct{ lang, text string }{
		{"zh-Hans", "你好，欢迎使用 NextAI Translator。今天天气很好。"},
		{"en", "Hello, welcome to NextAI Translator. The weather is nice today."},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		start := time.Now()
		s, rate, err := Synthesize(ctx, nil, c.text, c.lang, 1)
		if err != nil {
			cancel()
			t.Fatalf("%s: %v", c.lang, err)
		}
		dur := time.Duration(float64(len(s)) / float64(rate) * float64(time.Second))
		t.Logf("%s: synthesized %v of audio at %d Hz in %v (with any download and load)", c.lang, dur, rate, time.Since(start))
		if dur < time.Second {
			t.Fatalf("%s: only %v", c.lang, dur)
		}
		var started time.Time
		words := 0
		start = time.Now()
		err = Speak(ctx, Options{Text: c.text, Lang: c.lang, Rate: 1, Volume: 1,
			OnStart: func() { started = time.Now() },
			OnWord:  func(int) { words++ },
		})
		cancel()
		if err != nil {
			t.Fatalf("%s: speak: %v", c.lang, err)
		}
		played := time.Since(start)
		t.Logf("%s: played in %v, first sound after %v, %d word events of %d, output error: %v",
			c.lang, played, started.Sub(start), words, len(Words(StripMarkdown(c.text))), audio.Err())
		if played < dur/2 {
			t.Fatalf("%s: played for %v only", c.lang, played)
		}
		if words == 0 {
			t.Fatalf("%s: no word events", c.lang)
		}
	}
}
