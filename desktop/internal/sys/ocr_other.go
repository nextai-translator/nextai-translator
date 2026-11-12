//go:build !darwin && !windows

package sys

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"strings"
	"time"
)

// The Tauri app read images with tesseract.js on every system. Here the
// tesseract command reads them, with the languages tesseract.js loaded
// (eng+chi_sim+chi_tra+jpn+rus+kor) that are installed.

// ocrTesseractLangs are tesseract.js's languages, in its order.
var ocrTesseractLangs = []string{"eng", "chi_sim", "chi_tra", "jpn", "rus", "kor"}

// errNoTesseract is RecognizeText's error while tesseract is not
// installed: it says what to install, and is ErrUnsupported.
type errNoTesseract struct{}

func (errNoTesseract) Error() string {
	return "OCR needs Tesseract: install tesseract-ocr, with tesseract-ocr-chi-sim, tesseract-ocr-chi-tra, tesseract-ocr-jpn, tesseract-ocr-rus and tesseract-ocr-kor for those languages"
}

func (errNoTesseract) Is(err error) bool { return err == ErrUnsupported }

// ocrTesseract is the tesseract command, "" while it is not installed.
func ocrTesseract() string {
	path, err := exec.LookPath("tesseract")
	if err != nil {
		return ""
	}
	return path
}

// ocrLangs returns the -l argument for the languages of want that the
// installed tesseract lists, "" when it lists none of them.
func ocrLangs(listed string, want []string) string {
	have := map[string]bool{}
	for _, l := range strings.Fields(listed) {
		have[l] = true
	}
	var langs []string
	for _, l := range want {
		if have[l] {
			langs = append(langs, l)
		}
	}
	return strings.Join(langs, "+")
}

// ocrTidy joins tesseract's lines as Windows OCR's are: without the spaces
// between CJK characters, without the blank lines and the form feed that
// end each page.
func ocrTidy(out string) string {
	lines := strings.Split(strings.ReplaceAll(out, "\f", ""), "\n")
	kept := lines[:0]
	for _, line := range lines {
		if line = strings.TrimSpace(ocrJoinCJKSpaces(line)); line != "" {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

// RecognizeText reads the text of img with the tesseract command.
func RecognizeText(img image.Image) (string, error) {
	if img.Bounds().Empty() {
		return "", nil
	}
	bin := ocrTesseract()
	if bin == "" {
		return "", errNoTesseract{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	listed, _ := exec.CommandContext(ctx, bin, "--list-langs").Output()
	f, err := os.CreateTemp("", "nextai-ocr-*.png")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	err = png.Encode(f, ocrOpaque(img, 0))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	args := []string{f.Name(), "stdout"}
	if langs := ocrLangs(string(listed), ocrTesseractLangs); langs != "" {
		args = append(args, "-l", langs)
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", fmt.Errorf("tesseract: %s", msg)
		}
		return "", fmt.Errorf("tesseract: %w", err)
	}
	return ocrTidy(stdout.String()), nil
}
