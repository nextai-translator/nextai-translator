// Package analytics sends the app's usage events to Aptabase, as the Tauri
// app's tauri-plugin-aptabase did: the same app key, the same events, in
// batches of 25 a minute, and what is left when the app quits.
package analytics

import (
	"bytes"
	"context"
	"encoding/json"
	"math/rand/v2"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// AppKey is the Tauri app's.
const AppKey = "A-US-9856842764"

// sdkVersion names the client as the Tauri plugin named itself.
const sdkVersion = "tauri-plugin-aptabase@1.0.0"

const sessionTimeout = 4 * time.Hour

// Client queues events and sends them. Its zero value sends nothing; it is
// safe for concurrent use.
type Client struct {
	// Enabled reports whether events may be sent: the user did not turn
	// off collecting statistics.
	Enabled func() bool
	// HTTP sends the events; nil uses http.DefaultClient.
	HTTP func() *http.Client

	URL        string
	AppVersion string
	Locale     string
	OSName     string
	OSVersion  string
	Debug      bool

	mu        sync.Mutex
	queue     []map[string]any
	session   string
	touched   time.Time
	startOnce sync.Once
	now       func() time.Time
}

// New makes a client for the app key's region.
func New(appVersion, locale string, enabled func() bool, client func() *http.Client) *Client {
	name, version := osInfo()
	return &Client{
		Enabled: enabled, HTTP: client, URL: ingestURL(AppKey),
		AppVersion: appVersion, Locale: locale, OSName: name, OSVersion: version,
	}
}

// ingestURL is where events of the key's region go; "" for a bad key.
func ingestURL(key string) string {
	parts := strings.Split(key, "-")
	if len(parts) != 3 {
		return ""
	}
	switch parts[1] {
	case "US":
		return "https://us.aptabase.com/api/v0/events"
	case "EU":
		return "https://eu.aptabase.com/api/v0/events"
	}
	return ""
}

func (c *Client) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

func (c *Client) sessionID(now time.Time) string {
	if c.session == "" || now.Sub(c.touched) > sessionTimeout {
		c.session = strconv.FormatInt(now.Unix()*100_000_000+rand.Int64N(100_000_000), 10)
	}
	c.touched = now
	return c.session
}

// Track queues an event; props may be nil. Nothing is queued while
// collecting statistics is off.
func (c *Client) Track(name string, props map[string]any) {
	if c == nil || c.URL == "" || (c.Enabled != nil && !c.Enabled()) {
		return
	}
	c.startOnce.Do(func() { go c.loop() })
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.clock()
	ev := map[string]any{
		"timestamp": now.UTC().Format(time.RFC3339),
		"sessionId": c.sessionID(now),
		"eventName": name,
		"systemProps": map[string]any{
			"isDebug":       c.Debug,
			"osName":        c.OSName,
			"osVersion":     c.OSVersion,
			"locale":        c.Locale,
			"engineName":    "MyGo",
			"engineVersion": "",
			"appVersion":    c.AppVersion,
			"sdkVersion":    sdkVersion,
		},
		"props": props,
	}
	c.queue = append(c.queue, ev)
}

func (c *Client) loop() {
	for {
		time.Sleep(time.Minute)
		c.Flush(context.Background())
	}
}

// Flush sends the queued events, 25 at a time. Events a server error or a
// network failure turned back stay queued for the next flush.
func (c *Client) Flush(ctx context.Context) {
	if c == nil {
		return
	}
	var failed []map[string]any
	for {
		c.mu.Lock()
		n := min(len(c.queue), 25)
		batch := c.queue[:n:n]
		c.queue = c.queue[n:]
		c.mu.Unlock()
		if n == 0 {
			break
		}
		if retry := c.send(ctx, batch); retry {
			failed = append(failed, batch...)
		}
	}
	if len(failed) > 0 {
		c.mu.Lock()
		c.queue = append(failed, c.queue...)
		c.mu.Unlock()
	}
}

// send posts a batch and reports whether it should be sent again.
func (c *Client) send(ctx context.Context, batch []map[string]any) (retry bool) {
	body, err := json.Marshal(batch)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return false
	}
	req.Header.Set("App-Key", AppKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", c.OSName+"/"+c.OSVersion+" MyGo "+c.Locale)
	hc := http.DefaultClient
	if c.HTTP != nil {
		if h := c.HTTP(); h != nil {
			hc = h
		}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return true
	}
	resp.Body.Close()
	return resp.StatusCode >= 500
}

// osInfo names the system as os_info did for the Tauri plugin.
func osInfo() (name, version string) {
	switch runtime.GOOS {
	case "darwin":
		return "macOS", osVersion()
	case "windows":
		return "Windows", osVersion()
	}
	return linuxName(), osVersion()
}
