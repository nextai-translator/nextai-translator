//go:build !((darwin && (amd64 || arm64)) || (linux && (amd64 || arm64)) || (windows && amd64))

package tts

// Supported reports whether sherpa-onnx has a build for this platform.
const Supported = false

func loadLibrary() error { return ErrUnsupported }

func newBackend(k Kind, dir string) (backend, error) { return nil, ErrUnsupported }
