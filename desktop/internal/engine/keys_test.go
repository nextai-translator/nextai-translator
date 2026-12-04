package engine

import (
	"context"
	"testing"

	"github.com/nextai-translator/nextai-translator/desktop/internal/settings"
)

// Ported from src/common/engines/api-keys.spec.ts: a trailing or doubled
// comma in the API Key field must never send an empty key.
func TestPickKeySkipsEmptyEntries(t *testing.T) {
	for _, keys := range []string{"sk-a,sk-b,", "sk-a,,sk-b", "sk-a, sk-b, ", ",sk-a,sk-b"} {
		for range 200 {
			if k := pickKey(keys); k != "sk-a" && k != "sk-b" {
				t.Fatalf("pickKey(%q) = %q", keys, k)
			}
		}
		if k := firstKey(keys); k != "sk-a" {
			t.Fatalf("firstKey(%q) = %q", keys, k)
		}
	}
	if k := pickKey(" sk-a "); k != "sk-a" {
		t.Fatalf("single key %q", k)
	}
	for _, keys := range []string{"", " ", ",", " , "} {
		if k := pickKey(keys); k != "" {
			t.Fatalf("pickKey(%q) = %q, want none", keys, k)
		}
		if k := firstKey(keys); k != "" {
			t.Fatalf("firstKey(%q) = %q, want none", keys, k)
		}
	}
}

func TestEnginesNeverSendAnEmptyKey(t *testing.T) {
	f, client := fake(t, evChatStop)
	openai := newOpenAI(settings.Settings{APIURL: "https://example.com", APIURLPath: chatCompletionsPath,
		APIModel: "gpt-4o", APIKeys: "sk-a,sk-b,"}, nil).withClient(client)
	azure := newAzure(settings.Settings{AzureAPIURL: "https://example.com", AzureAPIURLPath: chatCompletionsPath,
		AzureAPIModel: "gpt-4o", AzureAPIKeys: "az-a,az-b,"}, nil).withClient(client)
	for range 50 {
		if _, err := openai.Send(context.Background(), testReq, func(string) {}); err != nil {
			t.Fatal(err)
		}
		if _, err := azure.Send(context.Background(), testReq, func(string) {}); err != nil {
			t.Fatal(err)
		}
	}
	for i, r := range f.reqs {
		if i%2 == 0 {
			if a := r.header.Get("Authorization"); a != "Bearer sk-a" && a != "Bearer sk-b" {
				t.Fatalf("OpenAI sent Authorization %q", a)
			}
		} else if k := r.header.Get("api-key"); k != "az-a" && k != "az-b" {
			t.Fatalf("Azure sent api-key %q", k)
		}
	}
}
