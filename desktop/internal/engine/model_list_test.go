package engine

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/nextai-translator/nextai-translator/desktop/internal/settings"
)

func listResponse(status int, statusText, body string) *http.Response {
	return &http.Response{
		StatusCode: status, Status: strings.TrimSpace(strconv.Itoa(status) + " " + statusText),
		Body: io.NopCloser(strings.NewReader(body)),
	}
}

// Ported from src/common/engines/model-list.spec.ts.
func TestReadModelList(t *testing.T) {
	var list []map[string]any
	if err := readModelList(listResponse(200, "OK", `{"data":[{"id":"gpt-4o"}]}`), &list); err != nil ||
		!reflect.DeepEqual(list, []map[string]any{{"id": "gpt-4o"}}) {
		t.Fatalf("%v %v", list, err)
	}
	for _, c := range []struct {
		name   string
		resp   *http.Response
		errMsg string
	}{
		{"reports the server's error message", listResponse(401, "", `{"error":{"message":"Incorrect API key provided","type":"invalid_request_error"}}`), "Incorrect API key provided"},
		{"accepts a plain string error", listResponse(403, "", `{"error":"Forbidden"}`), "Forbidden"},
		{"uses a top-level message", listResponse(500, "", `{"message":"down"}`), "down"},
		{"falls back to the HTTP status", listResponse(404, "Not Found", ``), "Could not load the model list (HTTP 404 Not Found)"},
		{"rejects a successful response without a list", listResponse(200, "", `{"models":[]}`), "Could not load the model list (HTTP 200)"},
	} {
		var out []map[string]any
		err := readModelList(c.resp, &out)
		if err == nil || err.Error() != c.errMsg {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

// OpenAI's model list shows the server's reason; a fixed-URL provider keeps
// its short message.
func TestModelListErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		w.Write([]byte(`{"error":{"message":"Incorrect API key provided"}}`))
	}))
	defer srv.Close()
	_, err := newOpenAI(settings.Settings{APIURL: srv.URL, APIKeys: "sk"}, srv.Client()).ListModels(context.Background(), "")
	if err == nil || err.Error() != "Incorrect API key provided" {
		t.Fatalf("openai: %v", err)
	}
	_, err = newFixedURL(Moonshot, srv.URL, "sk", "m", settings.Settings{}, srv.Client()).ListModels(context.Background(), "")
	if err == nil || err.Error() != "Invalid API key" {
		t.Fatalf("moonshot: %v", err)
	}
}
