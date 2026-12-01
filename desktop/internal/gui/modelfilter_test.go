package gui

import (
	"fmt"
	"reflect"
	"testing"
)

// The cases of src/common/components/model-option-filter.spec.tsx.

func specOptions() []modelOption {
	var o []modelOption
	for i := range 40 {
		o = append(o, modelOption{fmt.Sprintf("vendor/model-%d", i), fmt.Sprintf("Model %d", i)})
	}
	return append(o,
		modelOption{"bytedance-seed/seed-2-1-turbo", "Seed 2.1 Turbo"},
		modelOption{"bytedance-seed/seed-2.0-code", "Seed 2.0 Code"},
		modelOption{"bytedance-seed/seed-2.0-lite", "Seed 2.0 Lite"},
	)
}

func optionIDs(o []modelOption) []string {
	ids := []string{}
	for _, m := range o {
		ids = append(ids, m.id)
	}
	return ids
}

func TestFilterModelOptions(t *testing.T) {
	opts := specOptions()
	for _, q := range []string{"", "   "} {
		if n := len(filterModelOptions(opts, q)); n != len(opts) {
			t.Errorf("filter(%q) = %d options, want %d", q, n, len(opts))
		}
	}
	cases := map[string][]string{
		"seed":          {"bytedance-seed/seed-2-1-turbo", "bytedance-seed/seed-2.0-code", "bytedance-seed/seed-2.0-lite"},
		"SEED 2.0 Lite": {"bytedance-seed/seed-2.0-lite"},
		"no-such-model": {},
	}
	for q, want := range cases {
		if got := optionIDs(filterModelOptions(opts, q)); !reflect.DeepEqual(got, want) {
			t.Errorf("filter(%q) = %v, want %v", q, got, want)
		}
	}
}

func TestSortModelOptions(t *testing.T) {
	ids := []string{
		"gpt-5.6-luna", "gpt-6.2-sol", "other-latest", "gpt-audio-mini-2025-12-15", "gpt-6.10",
		"gpt-6-luna", "gpt-6.2-astra", "gpt-6.1-terra-2026-10-01", "gpt-4o", "llama-3.3-70b",
	}
	var models []modelOption
	for _, id := range ids {
		models = append(models, modelOption{id, id})
	}
	want := []string{
		"gpt-6.10", "gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.1-terra-2026-10-01", "gpt-6-luna",
		"gpt-5.6-luna", "gpt-4o", "llama-3.3-70b", "other-latest", "gpt-audio-mini-2025-12-15",
	}
	if got := optionIDs(sortModelOptions(models)); !reflect.DeepEqual(got, want) {
		t.Errorf("sort = %v, want %v", got, want)
	}
	if got := optionIDs(models); !reflect.DeepEqual(got, ids) {
		t.Errorf("sort changed its input: %v", got)
	}
}

func TestModelGeneration(t *testing.T) {
	for id, want := range map[string][]int{
		"llama-3.3-70b":             {3, 3},
		"gpt-4o":                    {4},
		"gpt-6.1-terra-2026-10-01":  {6, 1},
		"gpt-audio-mini-2025-12-15": nil,
		"vendor/claude-v2.1":        {2, 1},
	} {
		if got := modelGeneration(id); !reflect.DeepEqual(got, want) {
			t.Errorf("generation(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestIsDatedModel(t *testing.T) {
	for _, id := range []string{
		"gpt-5.5-2026-04-23",
		"anthropic/claude-sonnet-4-20250514",
		"google/gemini-2.5-flash-preview-09-2025:free",
		"gemini-2.5-pro-preview-05-06",
		"gpt-4-0613",
	} {
		if !isDatedModel(modelOption{id, id}) {
			t.Errorf("isDatedModel(%q) = false, want true", id)
		}
	}
	for _, id := range []string{"gpt-6.2-sol", "claude-sonnet-4-5", "gpt-4-32k", "qwen2.5-72b"} {
		if isDatedModel(modelOption{id, id}) {
			t.Errorf("isDatedModel(%q) = true, want false", id)
		}
	}
}
