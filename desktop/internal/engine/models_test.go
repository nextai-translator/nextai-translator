package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/nextai-translator/nextai-translator/desktop/internal/settings"
)

// The settings window asks for the models with no key of its own: the
// engine lists them with the keys it was built from.
func TestListModelsUsesSettingsKey(t *testing.T) {
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		w.Write([]byte(`{"data":[{"id":"gpt-x"},{"id":"tts-1"}]}`))
	}))
	defer srv.Close()
	e := newOpenAI(settings.Settings{APIURL: srv.URL, APIKeys: "sk-a"}, srv.Client())
	ms, err := e.ListModels(context.Background(), "")
	if err != nil || len(ms) != 1 || ms[0].ID != "gpt-x" || auth != "Bearer sk-a" {
		t.Fatalf("%+v %v auth=%q", ms, err, auth)
	}
	ms, err = newOpenAI(settings.Settings{APIURL: srv.URL}, srv.Client()).ListModels(context.Background(), "")
	if err != nil || ms != nil {
		t.Fatalf("no key: %+v %v", ms, err)
	}
}
