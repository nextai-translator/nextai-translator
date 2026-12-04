package lang

import (
	"strings"
	"testing"
)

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

// Ported from src/common/lang/get-lang-config.spec.ts.
func TestGetUnknownCode(t *testing.T) {
	c := Get("foo")
	if c.Name != "Unknown" || c.Code != "foo" {
		t.Fatalf("Get(foo) = %+v", c)
	}
	if got := c.Command(Get("en")); !strings.Contains(got, "foo") {
		t.Fatalf("command %q does not name the code", got)
	}
	if got := c.Role(); got != "You are a professional translator." {
		t.Fatalf("role %q", got)
	}
	if got := Get("ja").Command(Get("en")); strings.Contains(got, "Unknown") {
		t.Fatalf("known code: %q", got)
	}
}

// Ported from the intoLangCode cases: names a JS object inherits, or other
// strings that are not codes, fall back to en; known codes stay.
func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"toString": "en", "constructor": "en", "__proto__": "en", "hasOwnProperty": "en",
		"": "en", "foo": "en", "ja": "ja", "zh-Hans": "zh-Hans",
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
		if Known(in) != (want == in) {
			t.Errorf("Known(%q) = %v", in, Known(in))
		}
	}
}
