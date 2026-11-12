//go:build !darwin && !windows

package sys

import (
	"errors"
	"image"
	"testing"
)

func TestOCRLangs(t *testing.T) {
	listed := "List of available languages in \"/usr/share/tesseract-ocr/5/tessdata/\" (4):\nkor\neng\nosd\nchi_sim\n"
	if got := ocrLangs(listed, ocrTesseractLangs); got != "eng+chi_sim+kor" {
		t.Errorf("ocrLangs = %q", got)
	}
	if got := ocrLangs("osd\n", ocrTesseractLangs); got != "" {
		t.Errorf("ocrLangs without the languages = %q", got)
	}
}

func TestOCRTidy(t *testing.T) {
	if got := ocrTidy("Hello World\n\n你 好 世 界\n\f"); got != "Hello World\n你好世界" {
		t.Errorf("ocrTidy = %q", got)
	}
}

func TestOCRNoTesseract(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := RecognizeText(image.NewRGBA(image.Rect(0, 0, 10, 10)))
	if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("err = %v, want ErrUnsupported", err)
	}
	if want := (errNoTesseract{}).Error(); err.Error() != want {
		t.Errorf("err = %q", err)
	}
}
