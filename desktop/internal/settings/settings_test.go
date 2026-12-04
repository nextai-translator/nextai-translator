package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func open(t *testing.T, saved map[string]any) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if saved != nil {
		data, err := json.Marshal(saved)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Ported from src/common/settings-default-model.spec.ts.
func TestDefaultOpenAIModel(t *testing.T) {
	cases := []struct {
		name  string
		saved map[string]any
		want  string
	}{
		{"defaults to gpt-6-luna when no model is saved", nil, "gpt-6-luna"},
		{"moves a saved gpt-5-nano on the OpenAI API", map[string]any{"provider": "OpenAI", "apiURL": "https://api.openai.com/", "apiModel": "gpt-5-nano"}, "gpt-6-luna"},
		{"moves gpt-5-nano when no provider or URL was ever saved", map[string]any{"apiModel": "gpt-5-nano"}, "gpt-6-luna"},
		{"moves gpt-5-nano when provider and URL are null", map[string]any{"provider": nil, "apiURL": nil, "apiModel": "gpt-5-nano"}, "gpt-6-luna"},
		{"keeps gpt-5-nano behind another API URL", map[string]any{"provider": "OpenAI", "apiURL": "https://proxy.example.com", "apiModel": "gpt-5-nano"}, "gpt-5-nano"},
		{"keeps gpt-5-nano for another provider", map[string]any{"provider": "Groq", "apiModel": "gpt-5-nano"}, "gpt-5-nano"},
		{"keeps other models people picked", map[string]any{"provider": "OpenAI", "apiModel": "gpt-5-mini"}, "gpt-5-mini"},
	}
	for _, c := range cases {
		if got := open(t, c.saved).Get().APIModel; got != c.want {
			t.Errorf("%s: apiModel = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestMiniMaxAPIURLDefault(t *testing.T) {
	if got := open(t, nil).Get().MiniMaxAPIURL; got != MiniMaxGlobalAPIURL {
		t.Fatalf("default = %q", got)
	}
	if got := open(t, map[string]any{"miniMaxAPIURL": ""}).Get().MiniMaxAPIURL; got != MiniMaxGlobalAPIURL {
		t.Fatalf("empty = %q", got)
	}
	if got := open(t, map[string]any{"miniMaxAPIURL": MiniMaxChinaAPIURL}).Get().MiniMaxAPIURL; got != MiniMaxChinaAPIURL {
		t.Fatalf("china = %q", got)
	}
}

func TestRawValuesAndSetRaw(t *testing.T) {
	s := open(t, map[string]any{"apiKeys": "sk-a", "fontSize": 15, "proxy": map[string]any{"enabled": true}, "other": "kept"})
	got := s.RawValues([]string{"apiKeys", "fontSize", "proxy", "missing"})
	want := map[string]any{"apiKeys": "sk-a", "fontSize": float64(15), "proxy": map[string]any{"enabled": true}, "missing": nil}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("RawValues = %#v", got)
	}
	var notified Settings
	s.OnChange(func(st Settings) { notified = st })
	if err := s.SetRaw(map[string]any{"apiKeys": nil, "fontSize": float64(18), "provider": "Groq"}); err != nil {
		t.Fatal(err)
	}
	if notified.Provider != "Groq" || notified.FontSize != 18 || notified.APIKeys != "" {
		t.Fatalf("notified %+v", notified)
	}
	data, err := os.ReadFile(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]any
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if v, ok := file["apiKeys"]; !ok || v != nil {
		t.Fatalf("apiKeys should be null in the file: %v %v", v, ok)
	}
	if file["other"] != "kept" || file["fontSize"] != float64(18) {
		t.Fatalf("file = %v", file)
	}
	again, err := Open(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	if st := again.Get(); st.Provider != "Groq" || st.FontSize != 18 {
		t.Fatalf("reopened %+v", st)
	}
}

// miniMaxM4ThinkingLevel is absent until chosen, as in the TS app, where it
// is undefined (the provider's default) and the schema refuses "".
func TestMiniMaxM4ThinkingLevel(t *testing.T) {
	s := open(t, nil)
	if got := s.Get().MiniMaxM4ThinkingLevel; got != "" {
		t.Fatalf("default %q", got)
	}
	if err := s.Save(s.Get()); err != nil {
		t.Fatal(err)
	}
	if v := s.RawValues([]string{"miniMaxM4ThinkingLevel"})["miniMaxM4ThinkingLevel"]; v != nil {
		t.Fatalf("saved %v before it was chosen", v)
	}
	if err := s.Update(func(st *Settings) { st.MiniMaxM4ThinkingLevel = "xhigh" }); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Get().MiniMaxM4ThinkingLevel; got != "xhigh" {
		t.Fatalf("reopened %q", got)
	}
}
