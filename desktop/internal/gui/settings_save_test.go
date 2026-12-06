package gui

import (
	"testing"
	"time"

	"github.com/nextai-translator/nextai-translator/desktop/internal/settings"
	"github.com/nextai-translator/nextai-translator/desktop/internal/webdav"
)

// Saving the form writes only what it changed: a field a background sync
// pulled since the form opened stays as pulled (saveFormSettings).
func TestSaveKeepsSyncedFields(t *testing.T) {
	a, _ := newApp(t)
	a.set.draft, a.set.base, a.set.loaded = a.Settings.Get(), a.Settings.Get(), true
	a.set.draft.APIModel = "typed-model"
	if err := a.Settings.SetRaw(map[string]any{"themeType": "dark"}); err != nil {
		t.Fatal(err)
	}
	a.saveSettings(false)
	s := a.Settings.Get()
	if s.APIModel != "typed-model" || s.ThemeType != "dark" {
		t.Fatalf("saved model %q theme %q", s.APIModel, s.ThemeType)
	}
	if a.set.draft.ThemeType != "dark" || a.set.base.ThemeType != "dark" {
		t.Fatalf("form theme %q, base %q", a.set.draft.ThemeType, a.set.base.ThemeType)
	}
}

// While a sync runs, the save waits for it, off the main thread, and the
// form keeps what was typed while it waited.
func TestSaveWaitsForSync(t *testing.T) {
	a, main := newApp(t)
	a.WebDAV = webdav.NewService(a.Settings, a.Store)
	a.set.draft, a.set.base, a.set.loaded = a.Settings.Get(), a.Settings.Get(), true
	release, ok := a.WebDAV.Hold(false)
	if !ok {
		t.Fatal("lock held")
	}
	a.set.draft.APIModel = "typed-model"
	a.saveSettings(false)
	if a.Settings.Get().APIModel == "typed-model" {
		t.Fatal("saved while the sync ran")
	}
	a.set.draft.APIURL = "https://typed.example"
	if err := a.Settings.SetRaw(map[string]any{"themeType": "dark"}); err != nil {
		t.Fatal(err)
	}
	release()
	select {
	case fn := <-main:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("never saved")
	}
	s := a.Settings.Get()
	if s.APIModel != "typed-model" || s.ThemeType != "dark" || s.APIURL == "https://typed.example" {
		t.Fatalf("saved %q %q %q", s.APIModel, s.ThemeType, s.APIURL)
	}
	if a.set.draft.APIURL != "https://typed.example" || a.set.base.APIURL == "https://typed.example" {
		t.Fatalf("form URL %q, base %q", a.set.draft.APIURL, a.set.base.APIURL)
	}
	if a.set.draft.ThemeType != "dark" {
		t.Fatalf("form theme %q", a.set.draft.ThemeType)
	}
}

// The form's onBlur saves only with API keys set.
func TestFormBlurSaves(t *testing.T) {
	a, _ := newApp(t)
	a.set.draft, a.set.base, a.set.loaded = a.Settings.Get(), a.Settings.Get(), true
	a.set.draft.APIModel = "typed-model"
	a.formBlurred()
	if a.Settings.Get().APIModel == "typed-model" {
		t.Fatal("saved without API keys")
	}
	a.set.draft.APIKeys = "sk-test"
	a.formBlurred()
	if s := a.Settings.Get(); s.APIModel != "typed-model" || s.APIKeys != "sk-test" {
		t.Fatalf("saved %q %q", s.APIModel, s.APIKeys)
	}
}

func TestChangedFields(t *testing.T) {
	base := settings.Defaults()
	s := base
	s.APIModel = "m"
	got, err := changedFields(s, base)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["apiModel"] == nil {
		t.Fatalf("changes %v", got)
	}
}

func TestTabInView(t *testing.T) {
	for _, tc := range []struct{ scroll, x, w, want float32 }{
		{0, 10, 50, 0},     // shown
		{100, 40, 50, 40},  // off the left
		{0, 500, 120, 220}, // off the right of a 400 view
	} {
		if got := tabInView(tc.scroll, 400, tc.x, tc.w); got != tc.want {
			t.Errorf("tabInView(%v, 400, %v, %v) = %v, want %v", tc.scroll, tc.x, tc.w, got, tc.want)
		}
	}
}
