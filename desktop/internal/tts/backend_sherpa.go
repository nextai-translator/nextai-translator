//go:build (darwin && (amd64 || arm64)) || (linux && (amd64 || arm64)) || (windows && amd64)

package tts

import (
	"path/filepath"
	"strings"

	"github.com/nextai-translator/nextai-translator/desktop/internal/tts/sherpa"
)

// Supported reports whether sherpa-onnx has a build for this platform.
const Supported = true

func loadLibrary() error { return sherpa.Load() }

// newBackend is create_engine.
func newBackend(k Kind, dir string) (backend, error) {
	cfg := sherpa.Config{NumThreads: 2, MaxNumSentences: 2}
	if k == Chinese {
		var fsts []string
		for _, f := range []string{"phone.fst", "date.fst", "number.fst"} {
			if p := filepath.Join(dir, f); nonEmpty(p) {
				fsts = append(fsts, p)
			}
		}
		cfg.RuleFsts = strings.Join(fsts, ",")
		cfg.Vits = &sherpa.Vits{
			Model:       filepath.Join(dir, "model.onnx"),
			Lexicon:     filepath.Join(dir, "lexicon.txt"),
			Tokens:      filepath.Join(dir, "tokens.txt"),
			NoiseScale:  0.667,
			NoiseScaleW: 0.8,
			LengthScale: 1,
		}
	} else {
		cfg.Kokoro = &sherpa.Kokoro{
			Model:       filepath.Join(dir, "model.onnx"),
			Voices:      filepath.Join(dir, "voices.bin"),
			Tokens:      filepath.Join(dir, "tokens.txt"),
			DataDir:     filepath.Join(dir, "espeak-ng-data"),
			LengthScale: 1,
		}
	}
	t, err := sherpa.New(cfg)
	if err != nil {
		return nil, loadFailed(k)
	}
	return t, nil
}
