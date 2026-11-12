package tts

import (
	"archive/tar"
	"compress/bzip2"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// Kind is a local model.
type Kind int

const (
	// Chinese is MeloTTS, which reads Chinese and the English in it.
	Chinese Kind = iota
	// English is Kokoro.
	English
)

// ID is the model's id in Progress.Lang: "zh" or "en".
func (k Kind) ID() string {
	if k == Chinese {
		return "zh"
	}
	return "en"
}

// Dir is the directory the model's archive unpacks to.
func (k Kind) Dir() string {
	if k == Chinese {
		return "vits-melo-tts-zh_en"
	}
	return "kokoro-en-v0_19"
}

func (k Kind) sha256() string {
	if k == Chinese {
		return "e58351ed7149f290a54534538badd4077cdbe6fddc964b24d0bee870415d1514"
	}
	return "912804855a04745fa77a30be545b3f9a5d15c4d66db00b88cbcd4921df605ac7"
}

// urls are the mirrors of the model's archive, tried in order.
func (k Kind) urls() []string {
	file := k.Dir() + ".tar.bz2"
	return []string{
		"https://release.yansu.app/sherpa/tts/" + file,
		"https://model-assets.yansu.app/sherpa/tts/" + file,
		"https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/" + file,
	}
}

// files are those a usable model has, besides model.onnx.
func (k Kind) files() []string {
	if k == Chinese {
		return []string{"model.onnx", "lexicon.txt", "tokens.txt"}
	}
	return []string{"model.onnx", "voices.bin", "tokens.txt"}
}

// ModelFor is model_for_text: the model that reads text in the app's
// language lang.
func ModelFor(text, lang string) (Kind, error) {
	if strings.ContainsFunc(text, isHan) {
		return Chinese, nil
	}
	switch lang {
	case "en":
		return English, nil
	case "zh-Hans", "zh-Hant", "yue", "lzh":
		return Chinese, nil
	}
	return 0, fmt.Errorf("local TTS does not support language: %s", lang)
}

// appIdentifier is the Tauri app's identifier, which names its data
// directory.
const appIdentifier = "xyz.yetone.apps.openai-translator"

// rootOverride replaces Root in tests.
var rootOverride string

// Root is where the models are: tts in the Tauri app's data directory
// (app_data_dir), so the models one app downloaded serve the other.
func Root() (string, error) {
	if rootOverride != "" {
		return rootOverride, nil
	}
	var base string
	switch runtime.GOOS {
	case "darwin", "windows":
		// ~/Library/Application Support, %APPDATA%.
		dir, err := os.UserConfigDir()
		if err != nil {
			return "", fmt.Errorf("resolve app data directory: %w", err)
		}
		base = dir
	default:
		if dir := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(dir) {
			base = dir
		} else {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", fmt.Errorf("resolve app data directory: %w", err)
			}
			base = filepath.Join(home, ".local", "share")
		}
	}
	return filepath.Join(base, appIdentifier, "tts"), nil
}

func nonEmpty(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular() && fi.Size() > 0
}

// Present reports whether the model is downloaded into root.
func (k Kind) Present(root string) bool {
	for _, f := range k.files() {
		if !nonEmpty(filepath.Join(root, k.Dir(), f)) {
			return false
		}
	}
	return true
}

// Progress is a model download's state, as tts-download-progress's
// payload: Phase is "downloading", "extracting", "ready" or "error", with
// Message then.
type Progress struct {
	Lang           string  `json:"lang"`
	Downloaded     int64   `json:"downloaded"`
	Total          int64   `json:"total"`
	BytesPerSecond float64 `json:"bytesPerSecond"`
	Phase          string  `json:"phase"`
	Message        string  `json:"message,omitempty"`
}

var (
	listenMu  sync.Mutex
	listeners = map[int]func(Progress){}
	nextID    int
)

// OnProgress calls fn, on the downloading goroutine, as models download.
// off removes it.
func OnProgress(fn func(Progress)) (off func()) {
	listenMu.Lock()
	defer listenMu.Unlock()
	nextID++
	id := nextID
	listeners[id] = fn
	return func() {
		listenMu.Lock()
		defer listenMu.Unlock()
		delete(listeners, id)
	}
}

func emit(p Progress) {
	listenMu.Lock()
	fns := make([]func(Progress), 0, len(listeners))
	ids := make([]int, 0, len(listeners))
	for id := range listeners {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		fns = append(fns, listeners[id])
	}
	listenMu.Unlock()
	for _, fn := range fns {
		fn(p)
	}
}

// download is download_model: the model's archive from the first mirror
// that serves it whole, checked against its hash and unpacked into root.
func download(ctx context.Context, client *http.Client, k Kind, root string) error {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return fmt.Errorf("create TTS model directory: %w", err)
	}
	if client == nil {
		client = http.DefaultClient
	}
	archive := filepath.Join(root, k.Dir()+".tar.bz2.part")
	last := "no model mirror was available"
	for _, url := range k.urls() {
		err := fetch(ctx, client, k, root, url, archive)
		os.Remove(archive)
		if err == nil {
			return nil
		}
		last = url + ": " + err.Error()
	}
	msg := fmt.Sprintf("download %s TTS model: %s", k.ID(), last)
	emit(Progress{Lang: k.ID(), Phase: "error", Message: msg})
	return errors.New(msg)
}

func fetch(ctx context.Context, client *http.Client, k Kind, root, url, archive string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("server returned an error: HTTP status %s for url (%s)", resp.Status, url)
	}
	total := max(resp.ContentLength, 0)
	out, err := os.Create(archive)
	if err != nil {
		return fmt.Errorf("create model archive: %w", err)
	}
	defer out.Close()
	h := sha256.New()
	var got, reported int64
	reportedAt := time.Now()
	report := func() {
		elapsed := max(time.Since(reportedAt).Seconds(), 0.001)
		emit(Progress{Lang: k.ID(), Downloaded: got, Total: total, BytesPerSecond: float64(got-reported) / elapsed, Phase: "downloading"})
		reported, reportedAt = got, time.Now()
	}
	emit(Progress{Lang: k.ID(), Total: total, Phase: "downloading"})
	buf := make([]byte, 64<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := out.Write(buf[:n]); err != nil {
				return fmt.Errorf("write model archive: %w", err)
			}
			h.Write(buf[:n])
			got += int64(n)
			if time.Since(reportedAt) >= 200*time.Millisecond || total > 0 && got >= total {
				report()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return fmt.Errorf("download model archive: %w", rerr)
		}
	}
	if got != reported {
		report()
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("flush model archive: %w", err)
	}
	if sum := hex.EncodeToString(h.Sum(nil)); sum != k.sha256() {
		return fmt.Errorf("model archive checksum mismatch: expected %s, got %s", k.sha256(), sum)
	}
	emit(Progress{Lang: k.ID(), Downloaded: got, Total: total, Phase: "extracting"})
	dir := filepath.Join(root, k.Dir())
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("replace old TTS model: %w", err)
	}
	if err := extract(archive, root); err != nil {
		return err
	}
	if !k.Present(root) {
		return errors.New("model files are missing after extraction")
	}
	emit(Progress{Lang: k.ID(), Downloaded: got, Total: total, Phase: "ready"})
	return nil
}

// extract unpacks the tar.bz2 archive into root, as unpack_in does: what
// would land outside root is skipped. Links become copies of what they
// link to, where that is a file in root, which Windows needs no privilege
// for.
func extract(archive, root string) error {
	f, err := os.Open(archive)
	if err != nil {
		return fmt.Errorf("open model archive: %w", err)
	}
	defer f.Close()
	type link struct{ to, from string }
	var links []link
	tr := tar.NewReader(bzip2.NewReader(f))
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read model archive entry: %w", err)
		}
		dst, ok := inside(root, hdr.Name)
		if !ok {
			continue
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return fmt.Errorf("extract model archive: %w", err)
			}
		case tar.TypeReg:
			if err := writeFile(dst, tr, hdr.FileInfo().Mode().Perm()); err != nil {
				return fmt.Errorf("extract model archive: %w", err)
			}
		case tar.TypeSymlink:
			if filepath.IsAbs(hdr.Linkname) || strings.HasPrefix(hdr.Linkname, "/") {
				continue
			}
			if from, ok := inside(root, filepath.Join(filepath.Dir(hdr.Name), hdr.Linkname)); ok {
				links = append(links, link{dst, from})
			}
		case tar.TypeLink:
			if from, ok := inside(root, hdr.Linkname); ok {
				links = append(links, link{dst, from})
			}
		}
	}
	for _, l := range links {
		in, err := os.Open(l.from)
		if err != nil {
			continue
		}
		fi, err := in.Stat()
		if err == nil && fi.Mode().IsRegular() {
			err = writeFile(l.to, in, fi.Mode().Perm())
		}
		in.Close()
		if err != nil {
			return fmt.Errorf("extract model archive: %w", err)
		}
	}
	return nil
}

// inside returns where the archive's path name lands in root, and false
// for one outside it.
func inside(root, name string) (string, bool) {
	name = filepath.FromSlash(strings.ReplaceAll(name, "\\", "/"))
	if filepath.IsAbs(name) || filepath.VolumeName(name) != "" {
		return "", false
	}
	clean := filepath.Clean(name)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.Join(root, clean), true
}

func writeFile(dst string, r io.Reader, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm|0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, r); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
