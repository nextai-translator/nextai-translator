package gui

import (
	"os"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// TestMain lays text out as the app does (main.go): in its element's
// direction.
func TestMain(m *testing.M) {
	ui.SetParagraphsFollowElement(true)
	setThemeSource = func(mygo.ThemeSource) {}
	os.Exit(m.Run())
}
