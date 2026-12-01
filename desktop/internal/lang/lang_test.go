package lang

import "testing"

// Ported from src/common/lang/pickTranslateAutoTargetLang.spec.ts.
func TestPickAutoTarget(t *testing.T) {
	cases := []struct {
		source, def, writing, want string
	}{
		// Chinese input honors a non-Chinese default target.
		{"zh-Hans", "ko", "ja", "ko"},
		{"zh-Hant", "ko", "ja", "ko"},
		// Chinese input with a Chinese default goes to English.
		{"zh-Hans", "zh-Hans", "ja", "en"},
		{"zh-Hant", "zh-Hans", "ja", "en"},
		{"zh-Hans", "zh-Hant", "ja", "en"},
		{"zh-Hant", "zh-Hant", "ja", "en"},
		{"en", "ja", "en", "ja"},
		{"ja", "ja", "en", "en"},
		{"ja", "ja", "ja", "en"},
		{"en", "", "", "en"},
	}
	for _, c := range cases {
		if got := PickAutoTarget(c.source, c.def, c.writing); got != c.want {
			t.Errorf("PickAutoTarget(%q, %q, %q) = %q, want %q", c.source, c.def, c.writing, got, c.want)
		}
	}
}
