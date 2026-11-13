package sys

import (
	"image"
	"strings"
	"testing"
)

// #1902: with an English-first profile only the en-US engine ran, and
// Chinese text vanished. With every engine tried, the Chinese one wins on
// a mixed page even when English is listed first.
func TestOCREnglishFirstEngineListStillReadsChinese(t *testing.T) {
	f, cjk := ocrTestFont(t)
	if !cjk {
		t.Skip("no Chinese font")
	}
	img := ocrTestImage(t, f, "Hello World", "你好世界")
	englishOnly, err := ocrRecognizeWith(img, []string{"en-US"})
	if err != nil {
		t.Skip(err)
	}
	t.Logf("en-US only: %q", englishOnly)
	content, err := ocrRecognizeWith(img, []string{"en-US", "zh-Hans-CN"})
	if err != nil {
		t.Skip(err)
	}
	t.Logf("en-US + zh-Hans: %q", content)
	if strings.Contains(englishOnly, "你") {
		t.Errorf("en-US read Chinese? %q", englishOnly)
	}
	if !strings.Contains(content, "He") || !strings.Contains(content, "你好世界") {
		t.Errorf("unexpected content: %q", content)
	}
}

// A selection of the screen drawn tight around a line gives glyphs that
// touch the edges, in which the engines read nothing without a margin.
func TestOCRReadsTightCrop(t *testing.T) {
	f, _ := ocrTestFont(t)
	img := ocrTestImage(t, f, "Hello World")
	ink := image.Rectangle{}
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if r, _, _, _ := img.At(x, y).RGBA(); r < 0x8000 {
				ink = ink.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	text, err := RecognizeText(img.SubImage(ink))
	if err != nil {
		t.Skip(err)
	}
	if !strings.Contains(text, "World") {
		t.Errorf("tight crop %v read %q", ink, text)
	}
}
