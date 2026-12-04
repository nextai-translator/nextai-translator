package engine

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/nextai-translator/nextai-translator/desktop/internal/settings"
)

// chunkReader hands out its chunks one Read at a time, as a network body
// does, so a value can be split across reads or several share one.
type chunkReader struct{ chunks []string }

func (r *chunkReader) Read(p []byte) (int, error) {
	if len(r.chunks) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.chunks[0])
	if n < len(r.chunks[0]) {
		r.chunks[0] = r.chunks[0][n:]
	} else {
		r.chunks = r.chunks[1:]
	}
	return n, nil
}

func collectJSONStream(t *testing.T, chunks ...string) []map[string]any {
	t.Helper()
	var out []map[string]any
	err := readJSONStream(&chunkReader{chunks: chunks}, func(raw json.RawMessage) error {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			return err
		}
		out = append(out, m)
		return nil
	})
	if err != nil {
		t.Fatalf("readJSONStream: %v", err)
	}
	return out
}

// Ported from src/common/fetch-sse.spec.ts.
func TestReadJSONStream(t *testing.T) {
	a := `{"event_type":"text-generation","text":"foo"}`
	b := `{"event_type":"text-generation","text":"bar"}`
	c := `{"event_type":"stream-end","is_finished":true}`
	text := func(ms []map[string]any) []any {
		var out []any
		for _, m := range ms {
			out = append(out, m["text"])
		}
		return out
	}
	if got := collectJSONStream(t, a+"\n"+b+"\n", c+"\n"); len(got) != 3 || !reflect.DeepEqual(text(got), []any{"foo", "bar", nil}) {
		t.Errorf("several objects in one chunk: %v", got)
	}
	if got := collectJSONStream(t, a[:10], a[10:]+"\n"+b); !reflect.DeepEqual(text(got), []any{"foo", "bar"}) {
		t.Errorf("an object split across chunks: %v", got)
	}
	if got := collectJSONStream(t, a); !reflect.DeepEqual(text(got), []any{"foo"}) {
		t.Errorf("one object without a trailing newline: %v", got)
	}
}

// The SSE engines read lines, so chunk boundaries do not matter to them
// either: several events in one chunk, and one split in the middle.
func TestReadSSEChunks(t *testing.T) {
	var got []string
	err := readSSE(&chunkReader{chunks: []string{
		"data: {\"a\":1}\n\ndata: {\"b\"", ":2}\n\ndata: [DONE]\n\n",
	}}, func(_, data string) error {
		got = append(got, data)
		return nil
	})
	if err != nil || !reflect.DeepEqual(got, []string{`{"a":1}`, `{"b":2}`, "[DONE]"}) {
		t.Fatalf("%q %v", got, err)
	}
}

// Cohere is the engine that streams newline-delimited JSON.
func TestCohereStreamSeveralObjectsPerChunk(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Status: "200 OK", Request: r, Header: http.Header{},
			Body: io.NopCloser(&chunkReader{chunks: []string{
				`{"event_type":"stream-start"}` + "\n" + `{"event_type":"text-generation","text":"foo"}` + "\n" +
					`{"event_type":"text-generation","text":" b`,
				`ar"}` + "\n" + `{"event_type":"stream-end","is_finished":true}` + "\n",
			}})}, nil
	})}
	e := newCohere(settings.Settings{CohereAPIKey: "k", CohereAPIModel: "command-r"}, client)
	texts, reason := send(t, e, testReq)
	if strings.Join(texts, "") != "foo bar" || reason != "stop" {
		t.Fatalf("%q %q", texts, reason)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
