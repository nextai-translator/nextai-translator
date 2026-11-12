package analytics

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestIngestURL(t *testing.T) {
	if got := ingestURL(AppKey); got != "https://us.aptabase.com/api/v0/events" {
		t.Fatalf("ingestURL = %q", got)
	}
	if got := ingestURL("bad"); got != "" {
		t.Fatalf("bad key: %q", got)
	}
}

func TestTrackFlush(t *testing.T) {
	var mu sync.Mutex
	var got []map[string]any
	var key string
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		key = r.Header.Get("App-Key")
		var batch []map[string]any
		_ = json.NewDecoder(r.Body).Decode(&batch)
		if status == http.StatusOK {
			got = append(got, batch...)
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()
	enabled := true
	c := &Client{URL: srv.URL, AppVersion: "1.2.3", OSName: "macOS", Enabled: func() bool { return enabled },
		now: func() time.Time { return time.Unix(1700000000, 0) }}
	c.startOnce.Do(func() {}) // no background loop in the test
	c.Track("app_started", nil)
	c.Track("screen_view", map[string]any{"name": "Settings"})
	enabled = false
	c.Track("ignored", nil)
	status = http.StatusInternalServerError
	c.Flush(context.Background())
	if len(c.queue) != 2 {
		t.Fatalf("a server error should keep the events, queue = %d", len(c.queue))
	}
	status = http.StatusOK
	c.Flush(context.Background())
	if len(got) != 2 || key != AppKey {
		t.Fatalf("sent %d events with key %q", len(got), key)
	}
	if got[0]["eventName"] != "app_started" || got[1]["props"].(map[string]any)["name"] != "Settings" {
		t.Fatalf("events = %v", got)
	}
	sp := got[0]["systemProps"].(map[string]any)
	if sp["appVersion"] != "1.2.3" || sp["osName"] != "macOS" || got[0]["sessionId"] != got[1]["sessionId"] {
		t.Fatalf("systemProps = %v", got[0])
	}
	if len(c.queue) != 0 {
		t.Fatalf("queue left %d", len(c.queue))
	}
}
