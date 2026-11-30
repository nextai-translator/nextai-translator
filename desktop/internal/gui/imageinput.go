package gui

import (
	"bytes"
	"errors"
	"image"
	_ "image/gif" // the formats the OCR input takes
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// maxImageSize is the largest image the translator reads, as the Tauri
// translator's 1MB.
const maxImageSize = 1 << 20

// imageExts are the files the OCR input takes.
var imageExts = []string{"jpg", "jpeg", "png", "gif"}

// imageInputState is the translator's OCR input: an image dropped on the
// editor, picked with the upload button or pasted, whose text becomes the
// input.
type imageInputState struct {
	ocring bool      // reading the image
	shown  bool      // the status bar shows
	doneAt time.Time // when the reading ended, for hiding the bar
	// dragOver is whether files are dragged over the editor, for the drop
	// area above it.
	dragOver bool
	// picking is whether the upload's file dialog shows. tipOff keeps the
	// upload's tip away from its opening until the pointer has left the
	// button: Chromium sends no mouseenter as the dialog closes over it, so
	// Base Web's tip waits for the pointer to come back. pickedAt is when
	// the dialog closed.
	picking, tipOff bool
	pickedAt        time.Time
}

// errImage are the alerts of the Tauri translator's image input.
var (
	errOneFile   = errors.New("Only one file can be uploaded at a time.")
	errFileType  = errors.New("invalid file type")
	errImageSize = errors.New("File size must be less than 1MB")
)

// checkImageFiles picks the one image of files dropped, as the Tauri
// translator's onDrop.
func checkImageFiles(files []string) (string, error) {
	if len(files) != 1 {
		return "", errOneFile
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(files[0])), ".")
	for _, e := range imageExts {
		if e == ext {
			return files[0], nil
		}
	}
	return "", errFileType
}

// readImageFile reads an image file of at most maxImageSize.
func readImageFile(path string) ([]byte, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if fi.Size() > maxImageSize {
		return nil, errImageSize
	}
	return os.ReadFile(path)
}

// alert shows msg as the Tauri translator's window.alert, off the main
// thread, which the dialog would hold.
func (a *App) alert(msg string) {
	parent := a.translator
	go func() {
		_, _ = mygo.Dialog.Message(mygo.MessageOptions{Parent: parent, Type: mygo.MessageWarning, Message: msg})
	}()
}

// dropImages takes the files dropped on the translator.
func (a *App) dropImages(files []string) {
	path, err := checkImageFiles(files)
	if err != nil {
		a.alert(T(err.Error()))
		return
	}
	go func() {
		data, err := readImageFile(path)
		a.post(func() {
			if err != nil {
				a.alert(T(err.Error()))
				return
			}
			a.ocrImage(data)
		})
	}()
}

// uploadImage asks for an image to read.
func (a *App) uploadImage() {
	parent := a.translator
	a.tr.img.picking, a.tr.img.tipOff = true, true
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: parent,
			Filters: []mygo.FileFilter{{Name: "Images", Extensions: imageExts}}})
		a.post(func() {
			a.tr.img.picking, a.tr.img.pickedAt = false, time.Now()
			if err == nil && len(paths) > 0 {
				a.dropImages(paths)
			}
		})
	}()
}

// pasteImage reads the image on the clipboard, when a paste held no text.
func (a *App) pasteImage() {
	go func() {
		data := mygo.Clipboard.ReadImage()
		if len(data) == 0 {
			return
		}
		a.post(func() {
			if len(data) > maxImageSize {
				a.alert(T(errImageSize.Error()))
				return
			}
			a.ocrImage(data)
		})
	}()
}

// ocrImage reads the text of the image data into the input, and
// translates it.
func (a *App) ocrImage(data []byte) {
	if a.tr.img.ocring {
		return
	}
	a.tr.img.ocring, a.tr.img.shown = true, true
	ocr := a.OCR
	go func() {
		text, err := "", error(nil)
		img, _, derr := image.Decode(bytes.NewReader(data))
		if derr != nil {
			err = derr
		} else {
			text, err = ocr(img)
		}
		a.post(func() {
			a.tr.img.ocring, a.tr.img.doneAt = false, time.Now()
			if err != nil {
				a.tr.img.shown = false
				a.toast(err.Error(), "❌", 3*time.Second)
				return
			}
			a.SetInput(strings.TrimSpace(text), true)
		})
	}()
}

// ocrStatus is the bar above the editor while an image is read, and for
// a moment after.
func (a *App) ocrStatus(c *ui.Context, p palette) {
	st := &a.tr.img
	if !st.shown {
		return
	}
	if !st.ocring {
		left := 1500*time.Millisecond - c.Now().Sub(st.doneAt)
		if left <= 0 {
			st.shown = false
			return
		}
		c.After(left)
	}
	// The Tauri translator says these in English, with a rocket or a
	// party popper 20 wide.
	text, emoji := "OCR Processing...", "🚀"
	if !st.ocring {
		text, emoji = "OCR Success", "🎉"
	}
	ui.Row(c.Key("ocr-status")).Height(26).Margin(0, 0, 10, 0).Gap(8).Justify(ui.Center).
		AlignItems(ui.Center).TextColor(p.secondary).Children(func() {
		ui.Text(c, text).FontSize(12).SingleLine()
		ui.Text(c, emoji).FontSize(17).LineHeight(1).SingleLine()
	})
}

// dropArea is the Tauri translator's "Drop file below" while a file is
// dragged over the window.
func dropArea(c *ui.Context, p palette) {
	border, bg := ui.RGBA(0, 0, 0, .1), ui.RGBA(0, 0, 0, .02)
	if p.dark {
		border, bg = ui.RGBA(255, 255, 255, .12), ui.RGBA(255, 255, 255, .03)
	}
	ui.Row(c.Key("drop")).Padding(16).Margin(0, 0, 10, 0).Radius(12).Justify(ui.Center).
		BorderStyle(ui.BorderDashed).Border(2, border).Background(bg).Children(func() {
		ui.Text(c, "Drop file below").FontSize(12).TextColor(p.secondary).SingleLine()
	})
}
