package tts

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
)

// ErrUnsupported is what the local models return where sherpa-onnx has no
// build: windows/arm64, and what is not 64-bit.
var ErrUnsupported = errors.New("local TTS is not available on this platform")

// backend is a loaded model.
type backend interface {
	Generate(text string, sid int, speed float32) ([]float32, int, error)
}

type engine struct {
	mu sync.Mutex // generation is one at a time
	b  backend
}

var (
	loadMu    sync.Mutex // engines load one at a time, as LOAD_LOCK
	enginesMu sync.Mutex
	engines   = map[Kind]*engine{}
)

// Available reports whether the local models can run here: sherpa-onnx
// has a build for the platform and its libraries load. It does not
// download anything.
func Available() error { return loadLibrary() }

// Ensure loads the model k, downloading it first where it is missing, as
// ensure_engine does. The download goes on when ctx is done, as the Tauri
// app's does, for the next time; Ensure then returns ctx's error.
func Ensure(ctx context.Context, client *http.Client, k Kind) error {
	_, err := ensure(ctx, client, k)
	return err
}

func ensure(ctx context.Context, client *http.Client, k Kind) (*engine, error) {
	enginesMu.Lock()
	e := engines[k]
	enginesMu.Unlock()
	if e != nil {
		return e, nil
	}
	if err := loadLibrary(); err != nil {
		return nil, err
	}
	type result struct {
		e   *engine
		err error
	}
	done := make(chan result, 1)
	go func() {
		loadMu.Lock()
		defer loadMu.Unlock()
		enginesMu.Lock()
		e := engines[k]
		enginesMu.Unlock()
		if e != nil {
			done <- result{e, nil}
			return
		}
		root, err := Root()
		if err != nil {
			done <- result{nil, err}
			return
		}
		if !k.Present(root) {
			if err := download(context.Background(), client, k, root); err != nil {
				done <- result{nil, err}
				return
			}
		}
		b, err := newBackend(k, filepath.Join(root, k.Dir()))
		if err != nil {
			done <- result{nil, err}
			return
		}
		e = &engine{b: b}
		enginesMu.Lock()
		engines[k] = e
		enginesMu.Unlock()
		done <- result{e, nil}
	}()
	select {
	case r := <-done:
		return r.e, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Synthesize is synthesize_local_tts: text read in the app's language lang
// at rate (1 normal), as mono samples at the returned sample rate, peaks
// at 0.95 and the edges faded.
func Synthesize(ctx context.Context, client *http.Client, text, lang string, rate float64) ([]float32, int, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, 0, errors.New("no speakable text")
	}
	k, err := ModelFor(text, lang)
	if err != nil {
		return nil, 0, err
	}
	e, err := ensure(ctx, client, k)
	if err != nil {
		return nil, 0, err
	}
	speed := float32(min(max(rate, 0.1), 2))
	e.mu.Lock()
	samples, sr, err := e.b.Generate(text, 0, speed)
	e.mu.Unlock()
	if err != nil {
		return nil, 0, err
	}
	if len(samples) == 0 {
		return nil, 0, errors.New("TTS produced no audio")
	}
	normalizePeak(samples, 0.95)
	edgeFades(samples, sr)
	return samples, sr, nil
}

func normalizePeak(samples []float32, target float32) {
	var peak float32
	for _, s := range samples {
		peak = max(peak, float32(math.Abs(float64(s))))
	}
	if peak == 0 {
		return
	}
	gain := min(target/peak, 8)
	if gain >= 0.99 && gain <= 1.01 {
		return
	}
	for i := range samples {
		samples[i] *= gain
	}
}

func edgeFades(samples []float32, rate int) {
	fade := max(rate, 0) * 12 / 1000
	fade = min(fade, len(samples)/2)
	for i := 0; i < fade; i++ {
		g := float32(i) / float32(fade)
		samples[i] *= g
		samples[len(samples)-1-i] *= g
	}
}

func loadFailed(k Kind) error { return fmt.Errorf("failed to load %s TTS model", k.ID()) }
