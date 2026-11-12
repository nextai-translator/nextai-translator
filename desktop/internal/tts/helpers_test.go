package tts

import (
	"io"
	"net/http"
	"os/exec"
	"strings"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func ioNop(s string) io.ReadCloser { return io.NopCloser(strings.NewReader(s)) }

func runBzip2(path string) error { return exec.Command("bzip2", "-f", path).Run() }
