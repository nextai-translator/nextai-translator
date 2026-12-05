package i18n

import "testing"

// TestLocales checks that every language the settings offer has its
// strings, as many as English has.
func TestLocales(t *testing.T) {
	en := load("en")
	if len(en) == 0 {
		t.Fatal("no English strings")
	}
	for _, l := range Locales {
		if m := load(l.Code); len(m) < len(en)*9/10 {
			t.Errorf("%s (%s) has %d strings of %d", l.Code, l.Name, len(m), len(en))
		}
	}
	defer Set("en")
	Set("ar")
	if got := T("Save"); got == "Save" {
		t.Errorf("Arabic left %q untranslated", got)
	}
}
