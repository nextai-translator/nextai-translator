// Package sherpa binds the offline text-to-speech of sherpa-onnx 1.13.4
// (the version the Tauri app's sherpa-onnx crate links) through its C API,
// without cgo: the prebuilt libraries of k2-fsa/sherpa-onnx-go-* are named
// in mygo-plugin.json, which `mygo build` puts among the app's resources
// (signed with the app on macOS) and `go run`/`go test` download into the
// user's cache.
//
// libsherpa-onnx-c-api links onnxruntime by name (@rpath with @loader_path
// on macOS, $ORIGIN on Linux, the DLL search path on Windows), so the two
// load from one directory and onnxruntime first.
package sherpa

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ffi"
)

//go:embed mygo-plugin.json
var manifest []byte

var (
	onnx   = ffi.New("onnxruntime", manifest)
	sherpa = ffi.New("sherpa-onnx-c-api", manifest)
)

// The C structs of c-api.h, field for field: on the 64-bit platforms the
// libraries are built for, Go lays them out as C does.
type vitsConfig struct {
	Model, Lexicon, Tokens, DataDir *byte
	NoiseScale, NoiseScaleW         float32
	LengthScale                     float32
	DictDir                         *byte
}

type matchaConfig struct {
	AcousticModel, Vocoder, Lexicon, Tokens, DataDir *byte
	NoiseScale, LengthScale                          float32
	DictDir                                          *byte
}

type kokoroConfig struct {
	Model, Voices, Tokens, DataDir *byte
	LengthScale                    float32
	DictDir, Lexicon, Lang         *byte
}

type kittenConfig struct {
	Model, Voices, Tokens, DataDir *byte
	LengthScale                    float32
}

type zipvoiceConfig struct {
	Tokens, Encoder, Decoder, Vocoder, DataDir, Lexicon *byte
	FeatScale, TShift, TargetRMS, GuidanceScale         float32
}

type pocketConfig struct {
	LmFlow, LmMain, Encoder, Decoder, TextConditioner, VocabJSON, TokenScoresJSON *byte
	VoiceEmbeddingCacheCapacity                                                   int32
}

type supertonicConfig struct {
	DurationPredictor, TextEncoder, VectorEstimator, Vocoder, TTSJSON, UnicodeIndexer, VoiceStyle *byte
}

type modelConfig struct {
	Vits       vitsConfig
	NumThreads int32
	Debug      int32
	Provider   *byte
	Matcha     matchaConfig
	Kokoro     kokoroConfig
	Kitten     kittenConfig
	Zipvoice   zipvoiceConfig
	Pocket     pocketConfig
	Supertonic supertonicConfig
}

type ttsConfig struct {
	Model           modelConfig
	RuleFsts        *byte
	MaxNumSentences int32
	RuleFars        *byte
	SilenceScale    float32
}

type generationConfig struct {
	SilenceScale        float32
	Speed               float32
	Sid                 int32
	ReferenceAudio      *float32
	ReferenceAudioLen   int32
	ReferenceSampleRate int32
	ReferenceText       *byte
	NumSteps            int32
	Extra               *byte
}

type generatedAudio struct {
	Samples    *float32
	N          int32
	SampleRate int32
}

var fns struct {
	Create     func(cfg *ttsConfig) uintptr                                                          `ffi:"SherpaOnnxCreateOfflineTts"`
	Destroy    func(tts uintptr)                                                                     `ffi:"SherpaOnnxDestroyOfflineTts"`
	SampleRate func(tts uintptr) int32                                                               `ffi:"SherpaOnnxOfflineTtsSampleRate"`
	Generate   func(tts uintptr, text string, cfg *generationConfig, cb, arg uintptr) unsafe.Pointer `ffi:"SherpaOnnxOfflineTtsGenerateWithConfig"`
	FreeAudio  func(audio unsafe.Pointer)                                                            `ffi:"SherpaOnnxDestroyOfflineTtsGeneratedAudio"`
}

var loadOnce = sync.OnceValue(load)

// Load loads the libraries, once; later calls return the first one's
// error.
func Load() error { return loadOnce() }

func load() error {
	if err := colocate(); err != nil {
		return err
	}
	if err := onnx.Load(); err != nil {
		return err
	}
	return sherpa.Bind(&fns)
}

// colocate puts the two libraries in one directory when they are in two,
// as in the user's cache of programs that are not packaged apps, which
// keeps each published file under its own hash: the dynamic loader finds
// onnxruntime next to the library that links it.
func colocate() error {
	if os.Getenv(ffi.EnvVar(sherpa.Name())) != "" || mygo.App.IsPackaged() {
		return nil
	}
	op, err := onnx.Path()
	if err != nil {
		return err
	}
	sp, err := sherpa.Path()
	if err != nil {
		return err
	}
	if filepath.Dir(op) == filepath.Dir(sp) {
		return nil
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(cache, "nextai-translator", "sherpa-onnx-1.13.4-"+runtime.GOOS+"-"+runtime.GOARCH)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, f := range []struct {
		lib  *ffi.Library
		path string
	}{{onnx, op}, {sherpa, sp}} {
		to := filepath.Join(dir, filepath.Base(f.path))
		if err := copyIfChanged(f.path, to); err != nil {
			return fmt.Errorf("sherpa: %w", err)
		}
		os.Setenv(ffi.EnvVar(f.lib.Name()), to)
	}
	return nil
}

func copyIfChanged(from, to string) error {
	src, err := os.Stat(from)
	if err != nil {
		return err
	}
	if dst, err := os.Stat(to); err == nil && dst.Size() == src.Size() && !dst.ModTime().Before(src.ModTime()) {
		return nil
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(to), ".lib-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, in); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), to)
}

// cstr returns s as a C string the GC keeps while the returned slice
// lives, nil for "".
func cstr(keep *[][]byte, s string) *byte {
	if s == "" {
		return nil
	}
	b := append([]byte(s), 0)
	*keep = append(*keep, b)
	return &b[0]
}

// Vits is a VITS model, as MeloTTS.
type Vits struct {
	Model, Lexicon, Tokens, DataDir string
	NoiseScale, NoiseScaleW         float32
	LengthScale                     float32
}

// Kokoro is a Kokoro model.
type Kokoro struct {
	Model, Voices, Tokens, DataDir string
	LengthScale                    float32
}

// Config is what an engine loads: one of Vits and Kokoro.
type Config struct {
	Vits            *Vits
	Kokoro          *Kokoro
	NumThreads      int
	RuleFsts        string
	MaxNumSentences int
}

// TTS is a loaded engine. Its methods are not safe for concurrent use.
type TTS struct {
	h    uintptr
	rate int
}

// New loads an engine.
func New(cfg Config) (*TTS, error) {
	if err := Load(); err != nil {
		return nil, err
	}
	var keep [][]byte
	var c ttsConfig
	if v := cfg.Vits; v != nil {
		c.Model.Vits = vitsConfig{
			Model: cstr(&keep, v.Model), Lexicon: cstr(&keep, v.Lexicon), Tokens: cstr(&keep, v.Tokens), DataDir: cstr(&keep, v.DataDir),
			NoiseScale: v.NoiseScale, NoiseScaleW: v.NoiseScaleW, LengthScale: v.LengthScale,
		}
	}
	if k := cfg.Kokoro; k != nil {
		c.Model.Kokoro = kokoroConfig{
			Model: cstr(&keep, k.Model), Voices: cstr(&keep, k.Voices), Tokens: cstr(&keep, k.Tokens), DataDir: cstr(&keep, k.DataDir),
			LengthScale: k.LengthScale,
		}
	}
	c.Model.NumThreads = int32(cfg.NumThreads)
	c.Model.Provider = cstr(&keep, "cpu")
	c.RuleFsts = cstr(&keep, cfg.RuleFsts)
	c.MaxNumSentences = int32(cfg.MaxNumSentences)
	h := fns.Create(&c)
	runtime.KeepAlive(keep)
	runtime.KeepAlive(&c)
	if h == 0 {
		return nil, errors.New("sherpa-onnx could not load the model")
	}
	t := &TTS{h: h, rate: int(fns.SampleRate(h))}
	return t, nil
}

// SampleRate returns the engine's output rate.
func (t *TTS) SampleRate() int { return t.rate }

// Generate synthesizes text at speed (1 normal) with speaker sid, as mono
// samples in [-1, 1] at the returned rate.
func (t *TTS) Generate(text string, sid int, speed float32) ([]float32, int, error) {
	cfg := generationConfig{SilenceScale: 0.2, Speed: speed, Sid: int32(sid)}
	a := fns.Generate(t.h, text, &cfg, 0, 0)
	runtime.KeepAlive(&cfg)
	if a == nil {
		return nil, 0, errors.New("TTS produced no audio")
	}
	defer fns.FreeAudio(a)
	ga := (*generatedAudio)(a)
	if ga.N <= 0 || ga.Samples == nil {
		return nil, int(ga.SampleRate), nil
	}
	out := make([]float32, ga.N)
	copy(out, unsafe.Slice(ga.Samples, ga.N))
	return out, int(ga.SampleRate), nil
}

// Close frees the engine.
func (t *TTS) Close() {
	if t.h != 0 {
		fns.Destroy(t.h)
		t.h = 0
	}
}
