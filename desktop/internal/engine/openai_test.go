package engine

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/nextai-translator/nextai-translator/desktop/internal/settings"
)

// captured is one request an engine sent through a fake transport.
type captured struct {
	url    string
	header http.Header
	body   map[string]any
}

type fakeTransport struct {
	t      *testing.T
	events []string // SSE data lines to answer with
	reqs   []captured
}

func (f *fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	c := captured{url: r.URL.String(), header: r.Header.Clone()}
	if r.Body != nil {
		data, _ := io.ReadAll(r.Body)
		if len(data) > 0 {
			if err := json.Unmarshal(data, &c.body); err != nil {
				f.t.Errorf("body is not JSON: %s", data)
			}
		}
	}
	f.reqs = append(f.reqs, c)
	var b strings.Builder
	for _, ev := range f.events {
		b.WriteString("data: " + ev + "\n\n")
	}
	return &http.Response{
		StatusCode: 200, Status: "200 OK", Header: http.Header{"Content-Type": {"text/event-stream"}},
		Body: io.NopCloser(strings.NewReader(b.String())), Request: r,
	}, nil
}

func fake(t *testing.T, events ...string) (*fakeTransport, *http.Client) {
	f := &fakeTransport{t: t, events: events}
	return f, &http.Client{Transport: f}
}

var testReq = Request{RolePrompt: "You are a translator", CommandPrompt: "Translate hello to Chinese"}

func send(t *testing.T, e Engine, req Request) ([]string, string) {
	t.Helper()
	var texts []string
	reason, err := e.Send(context.Background(), req, func(s string) { texts = append(texts, s) })
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	return texts, reason
}

const (
	evCompleted = `{"type":"response.completed","response":{}}`
	evChatStop  = `{"choices":[{"delta":{},"finish_reason":"stop"}]}`
)

// openAIEngine is TestOpenAIEngine: OpenAI with a model, URL and path.
func openAIEngine(model, url, path string, thinking bool, client *http.Client) Engine {
	if url == "" {
		url = "https://api.openai.com"
	}
	if path == "" {
		path = "/v1/chat/completions"
	}
	return newOpenAI(settings.Settings{APIURL: url, APIURLPath: path, APIModel: model, APIKeys: "test-api-key", ThinkingEnabled: thinking}, nil).withClient(client)
}

func (e *compat) withClient(c *http.Client) *compat { e.client = c; return e }

// Ported from src/common/engines/abstract-openai.spec.ts.
func TestAbstractOpenAI(t *testing.T) {
	type want struct {
		url    string
		fields map[string]any // nil value: must be absent
	}
	absent := any(nil)
	cases := []struct {
		name     string
		model    string
		url      string
		thinking bool
		override string
		events   []string
		want     want
	}{
		{"routes GPT-5 to the Responses API", "gpt-5", "", false, "", []string{`{"type":"response.output_text.delta","delta":"你好"}`, evCompleted},
			want{"https://api.openai.com/v1/responses", map[string]any{"model": "gpt-5", "stream": true, "reasoning": map[string]any{"effort": "minimal"},
				"reasoning_effort": absent, "input": "Translate hello to Chinese", "instructions": "You are a translator", "messages": absent}}},
		{"keeps chat completions for GPT-4", "gpt-4", "", false, "", []string{`{"choices":[{"delta":{"content":"你好","role":"assistant"}}]}`, evChatStop},
			want{"https://api.openai.com/v1/chat/completions", map[string]any{"model": "gpt-4", "temperature": float64(0),
				"messages": []any{map[string]any{"role": "user", "content": "You are a translator\n\nTranslate hello to Chinese"}}}}},
		{"GPT-5 code models get no reasoning_effort", "gpt-5-code", "", false, "", []string{evCompleted},
			want{"https://api.openai.com/v1/responses", map[string]any{"stream": true, "reasoning_effort": absent, "reasoning": absent}}},
		{"GPT-5 mini code models get no reasoning_effort", "gpt-5-mini-code", "", false, "", []string{evCompleted},
			want{"https://api.openai.com/v1/responses", map[string]any{"reasoning_effort": absent, "reasoning": absent}}},
		{"GPT-5 pro gets low effort", "gpt-5-pro", "", false, "", []string{evCompleted},
			want{"https://api.openai.com/v1/responses", map[string]any{"reasoning": map[string]any{"effort": "low"}, "reasoning_effort": absent}}},
		{"GPT-5 mini pro gets low effort", "gpt-5-mini-pro", "", false, "", []string{evCompleted},
			want{"https://api.openai.com/v1/responses", map[string]any{"reasoning": map[string]any{"effort": "low"}, "reasoning_effort": absent}}},
		{"GPT-5 chat gets no reasoning_effort", "gpt-5-chat", "", false, "", []string{evCompleted},
			want{"https://api.openai.com/v1/responses", map[string]any{"reasoning_effort": absent, "reasoning": absent}}},
		{"GPT-5 nano gets minimal effort", "gpt-5-nano", "", false, "", []string{evCompleted},
			want{"https://api.openai.com/v1/responses", map[string]any{"reasoning": map[string]any{"effort": "minimal"}}}},
		{"gpt-5.6 gets no minimal effort", "gpt-5.6", "", true, "", []string{evCompleted},
			want{"https://api.openai.com/v1/responses", map[string]any{"reasoning_effort": absent, "reasoning": absent}}},
		{"gpt-5.10 gets no minimal effort", "gpt-5.10", "", true, "", []string{evCompleted},
			want{"https://api.openai.com/v1/responses", map[string]any{"reasoning_effort": absent, "reasoning": absent}}},
		{"gpt-5.0 gets no minimal effort", "gpt-5.0", "", true, "", []string{evCompleted},
			want{"https://api.openai.com/v1/responses", map[string]any{"reasoning_effort": absent, "reasoning": absent}}},
		{"uses modelOverride", "gpt-4o", "", false, "gpt-3.5-turbo", []string{`{"choices":[{"delta":{"content":"hi"},"finish_reason":null}]}`, evChatStop},
			want{"https://api.openai.com/v1/chat/completions", map[string]any{"model": "gpt-3.5-turbo"}}},
		{"applies the overridden model's params", "gpt-4o", "", false, "o1", []string{evCompleted},
			want{"https://api.openai.com/v1/responses", map[string]any{"model": "o1", "reasoning": map[string]any{"effort": "low"}, "reasoning_effort": absent, "temperature": absent}}},
		{"no reasoning_effort none for other providers", "deepseek-chat", "https://api.deepseek.com", false, "", []string{evChatStop},
			want{"https://api.deepseek.com/v1/chat/completions", map[string]any{"model": "deepseek-chat", "reasoning_effort": absent}}},
		{"reasoning_effort none for GPT-5.1+ with thinking off", "gpt-5.1", "https://example.com", false, "", []string{evChatStop},
			want{"https://example.com/v1/chat/completions", map[string]any{"model": "gpt-5.1", "reasoning_effort": "none"}}},
		{"gpt-6-luna turns reasoning off with thinking off (#1963)", "gpt-6-luna", "", false, "", []string{evCompleted},
			want{"https://api.openai.com/v1/responses", map[string]any{"model": "gpt-6-luna", "reasoning": map[string]any{"effort": "none"}, "reasoning_effort": absent, "temperature": absent}}},
		{"gpt-6.1-terra turns reasoning off with thinking off (#1963)", "gpt-6.1-terra", "", false, "", []string{evCompleted},
			want{"https://api.openai.com/v1/responses", map[string]any{"model": "gpt-6.1-terra", "reasoning": map[string]any{"effort": "none"}, "reasoning_effort": absent, "temperature": absent}}},
		{"gpt-6-luna keeps its default effort with thinking on", "gpt-6-luna", "", true, "", []string{evCompleted},
			want{"https://api.openai.com/v1/responses", map[string]any{"reasoning": absent, "reasoning_effort": absent}}},
		{"no reasoning_effort none for GPT-5.1+ with thinking on", "gpt-5.1", "https://example.com", true, "", []string{evChatStop},
			want{"https://example.com/v1/chat/completions", map[string]any{"reasoning_effort": absent}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, client := fake(t, c.events...)
			req := testReq
			req.ModelOverride = c.override
			_, reason := send(t, openAIEngine(c.model, c.url, "", c.thinking, client), req)
			if reason != "stop" {
				t.Errorf("reason = %q", reason)
			}
			if len(f.reqs) != 1 {
				t.Fatalf("%d requests", len(f.reqs))
			}
			got := f.reqs[0]
			if got.url != c.want.url {
				t.Errorf("url = %s, want %s", got.url, c.want.url)
			}
			for k, v := range c.want.fields {
				have, ok := got.body[k]
				if v == nil {
					if ok {
						t.Errorf("%s = %v, want absent", k, have)
					}
					continue
				}
				if !reflect.DeepEqual(have, v) {
					t.Errorf("%s = %#v, want %#v", k, have, v)
				}
			}
		})
	}
}

func TestOpenAITextSharesChunkWithFinishReason(t *testing.T) {
	_, client := fake(t, `{"choices":[{"delta":{"content":"最后一段","role":"assistant"},"finish_reason":"stop"}]}`)
	texts, reason := send(t, openAIEngine("gpt-4", "", "", false, client), testReq)
	if !reflect.DeepEqual(texts, []string{"最后一段"}) || reason != "stop" {
		t.Fatalf("%q %q", texts, reason)
	}
}

func TestResponsesDelta(t *testing.T) {
	_, client := fake(t, `{"type":"response.output_text.delta","delta":"你好"}`, evCompleted)
	texts, _ := send(t, openAIEngine("gpt-5", "", "", false, client), testReq)
	if !reflect.DeepEqual(texts, []string{"你好"}) {
		t.Fatalf("%q", texts)
	}
}

// The per-action model goes to Ollama instead of the saved one (#1953).
func TestOllamaHonorsModelOverride(t *testing.T) {
	f, client := fake(t, evChatStop)
	e := newOllama(settings.Settings{OllamaAPIURL: "http://localhost:11434", OllamaAPIModel: "llama2", OllamaModelLifetimeInMemory: "5m"}, nil).withClient(client)
	req := testReq
	req.ModelOverride = "qwen3"
	send(t, e, req)
	got := f.reqs[0]
	if got.url != "http://localhost:11434/v1/chat/completions" || got.body["model"] != "qwen3" || got.body["keep_alive"] != "5m" {
		t.Fatalf("%s %v", got.url, got.body)
	}
	// Ollama lets reasoning_effort none turn thinking off (#1881).
	if got.body["reasoning_effort"] != "none" {
		t.Fatalf("reasoning_effort = %v", got.body["reasoning_effort"])
	}
}

// Ported from src/common/openai-api-path.spec.ts.
func TestOpenAIAPIPath(t *testing.T) {
	for model, want := range map[string]bool{
		"gpt-5-nano": true, "gpt-6-luna": true, "gpt-6.1-terra": true, "gpt-60": false,
		"gpt-4o": true, "o3-mini": true, "gpt-4": false, "": false,
	} {
		if got := IsResponsesCapable(model); got != want {
			t.Errorf("IsResponsesCapable(%q) = %v", model, got)
		}
	}
	for model, want := range map[string]string{
		"gpt-5-nano": responsesPath, "gpt-6-luna": responsesPath, "gpt-4": chatCompletionsPath, "": chatCompletionsPath,
	} {
		if got := RecommendedOpenAIAPIPath(model); got != want {
			t.Errorf("RecommendedOpenAIAPIPath(%q) = %q", model, got)
		}
	}
}

func TestOpenAIOfflineModels(t *testing.T) {
	ms, err := newOpenAI(settings.Settings{NoModelsAPISupport: true}, nil).ListModels(context.Background(), "sk")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range ms {
		ids = append(ids, m.ID)
	}
	want := []string{"gpt-6-luna", "gpt-6.1-terra", "gpt-6.2-sol", "gpt-5.6", "gpt-5.1", "gpt-4.1", "gpt-4.1-mini", "gpt-4o", "gpt-4o-mini"}
	if !reflect.DeepEqual(ids, want) || ms[0].Name != "gpt-6-luna (recommended)" {
		t.Fatalf("%v %q", ids, ms[0].Name)
	}
}

// Ported from src/common/engines/deepseek.spec.ts.
func TestDeepSeekThinking(t *testing.T) {
	for _, c := range []struct {
		model    string
		thinking bool
		typ      string
	}{
		{"deepseek-flash", false, "disabled"},
		{"deepseek-flash", true, "enabled"},
		{"deepseek-v4-pro", false, "disabled"},
		{"deepseek-v4-pro", true, "enabled"},
	} {
		f, client := fake(t, evChatStop)
		e := newDeepSeek(settings.Settings{DeepSeekAPIKey: "test-api-key", DeepSeekAPIModel: c.model, ThinkingEnabled: c.thinking}, nil).withClient(client)
		send(t, e, testReq)
		got := f.reqs[0]
		want := map[string]any{
			"model": c.model, "stream": true, "thinking": map[string]any{"type": c.typ},
			"messages": []any{map[string]any{"role": "user", "content": "You are a translator\n\nTranslate hello to Chinese"}},
		}
		if got.url != "https://api.deepseek.com/v1/chat/completions" || !reflect.DeepEqual(got.body, want) {
			t.Errorf("%s thinking=%v: %s %v", c.model, c.thinking, got.url, got.body)
		}
	}

	// The per-action model override survives turning thinking off.
	f, client := fake(t, evChatStop)
	e := newDeepSeek(settings.Settings{DeepSeekAPIKey: "test-api-key", DeepSeekAPIModel: "deepseek-flash"}, nil).withClient(client)
	req := testReq
	req.ModelOverride = "deepseek-v4-pro"
	send(t, e, req)
	body := f.reqs[0].body
	if body["model"] != "deepseek-v4-pro" || !reflect.DeepEqual(body["thinking"], map[string]any{"type": "disabled"}) {
		t.Fatalf("%v", body)
	}
	if _, ok := body["reasoning_effort"]; ok {
		t.Fatalf("reasoning_effort sent: %v", body)
	}
}

// Ported from src/common/engines/minimax.spec.ts.
func TestMiniMaxEndpoint(t *testing.T) {
	for _, c := range []struct {
		setting, want string
	}{
		{"", "https://api.minimax.io/v1/chat/completions"},
		{"  ", "https://api.minimax.io/v1/chat/completions"},
		{"https://api.minimaxi.com", "https://api.minimaxi.com/v1/chat/completions"},
		{"https://api.minimaxi.com/", "https://api.minimaxi.com/v1/chat/completions"},
	} {
		f, client := fake(t, `{"choices":[{"delta":{"content":"你好","role":"assistant"},"finish_reason":"stop"}]}`)
		e := newMiniMax(settings.Settings{MiniMaxAPIKey: "test-api-key", MiniMaxAPIModel: "MiniMax-M3", MiniMaxAPIURL: c.setting}, nil).withClient(client)
		texts, _ := send(t, e, testReq)
		got := f.reqs[0]
		if got.url != c.want || got.header.Get("Authorization") != "Bearer test-api-key" || got.body["model"] != "MiniMax-M3" {
			t.Errorf("%q: %s %s %v", c.setting, got.url, got.header.Get("Authorization"), got.body["model"])
		}
		if !reflect.DeepEqual(texts, []string{"你好"}) {
			t.Errorf("%q: texts %q", c.setting, texts)
		}
	}
	if got := MiniMaxAPIURL(settings.Settings{MiniMaxAPIURL: "https://api.minimaxi.com/"}); got != "https://api.minimaxi.com" {
		t.Fatalf("MiniMaxAPIURL = %q", got)
	}
	ms, _ := newMiniMax(settings.Settings{MiniMaxAPIURL: settings.MiniMaxChinaAPIURL}, nil).ListModels(context.Background(), "test-api-key")
	found := false
	for _, m := range ms {
		found = found || m.ID == "MiniMax-M3"
	}
	if !found {
		t.Fatalf("models %v", ms)
	}
}

// Ported from the M4 cases of src/common/engines/minimax.spec.ts.
func TestMiniMaxM4ThinkingLevel(t *testing.T) {
	body := func(s settings.Settings, override string) map[string]any {
		t.Helper()
		f, client := fake(t, evChatStop)
		s.MiniMaxAPIKey = "test-api-key"
		req := testReq
		req.ModelOverride = override
		send(t, newMiniMax(s, nil).withClient(client), req)
		return f.reqs[0].body
	}
	for _, level := range settings.MiniMaxM4ThinkingLevels {
		// An action using M4, with thinking otherwise off.
		b := body(settings.Settings{MiniMaxAPIModel: "MiniMax-M3", MiniMaxM4ThinkingLevel: level}, "MiniMax-M4")
		if b["model"] != "MiniMax-M4" || b["reasoning_effort"] != level || b["stream"] != true {
			t.Errorf("%s: %v", level, b)
		}
	}
	for _, level := range []string{"", "auto", "bogus"} {
		b := body(settings.Settings{MiniMaxAPIModel: "MiniMax-M4", MiniMaxM4ThinkingLevel: level}, "")
		if _, ok := b["reasoning_effort"]; ok || b["model"] != "MiniMax-M4" {
			t.Errorf("%q: M4 should keep its default: %v", level, b)
		}
	}
	b := body(settings.Settings{MiniMaxAPIModel: "MiniMax-M4", MiniMaxM4ThinkingLevel: "max"}, "MiniMax-M3")
	if _, ok := b["reasoning_effort"]; ok || b["model"] != "MiniMax-M3" {
		t.Errorf("the M4 effort went to another model: %v", b)
	}
	ms, _ := newMiniMax(settings.Settings{}, nil).ListModels(context.Background(), "")
	var ids []string
	for _, m := range ms {
		ids = append(ids, m.ID)
	}
	if !reflect.DeepEqual(ids, []string{"MiniMax-M3", "MiniMax-M4", "MiniMax-M2.7", "MiniMax-M2.7-highspeed"}) {
		t.Errorf("models %v", ids)
	}
}

// Ported from the stream cases of src/common/engines/gemini.spec.ts.
func TestGeminiStreamFinish(t *testing.T) {
	for _, c := range []struct {
		name   string
		events []string
		texts  []string
		reason string
	}{
		{"keeps a STOP chunk that still carries text",
			[]string{`{"candidates":[{"content":{"parts":[{"text":"你好"}],"role":"model"},"finishReason":"STOP"}]}`},
			[]string{"你好"}, "stop"},
		{"emits the last text segment that shares a chunk with MAX_TOKENS",
			[]string{`{"candidates":[{"content":{"parts":[{"text":"你好"}],"role":"model"}}]}`,
				`{"candidates":[{"content":{"parts":[{"text":"世界"}],"role":"model"},"finishReason":"MAX_TOKENS"}]}`},
			[]string{"你好", "世界"}, "max_tokens"},
		{"finishes a STOP candidate with no content",
			[]string{`{"candidates":[{"content":{"parts":[{"text":"你好"}],"role":"model"}}]}`, `{"candidates":[{"finishReason":"STOP","index":0}]}`},
			[]string{"你好"}, "stop"},
	} {
		_, client := fake(t, c.events...)
		e := newGemini(settings.Settings{GeminiAPIURL: "https://generativelanguage.googleapis.com", GeminiAPIKey: "k"}, client)
		req := testReq
		req.ModelOverride = "gemini-2.5-flash"
		texts, reason := send(t, e, req)
		if !reflect.DeepEqual(texts, c.texts) || reason != c.reason {
			t.Errorf("%s: %q %q", c.name, texts, reason)
		}
	}
}
