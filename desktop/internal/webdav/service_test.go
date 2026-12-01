package webdav

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	xdav "golang.org/x/net/webdav"

	"github.com/nextai-translator/nextai-translator/desktop/internal/settings"
	"github.com/nextai-translator/nextai-translator/desktop/internal/store"
)

// fixture is testdata/ts-v0.6.62.json, written by gen-fixture.mjs with the
// Tauri app's own encryption and fingerprint code.
type fixture struct {
	Passphrase   string         `json:"passphrase"`
	File         string         `json:"file"`
	Snapshot     map[string]any `json:"snapshot"`
	Salt         string         `json:"salt"`
	Fingerprints []struct {
		Value       any    `json:"value"`
		Fingerprint string `json:"fingerprint"`
	} `json:"fingerprints"`
}

func loadFixture(t *testing.T) fixture {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "ts-v0.6.62.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f fixture
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// realIterations runs a test with the work factor the files use.
func realIterations(t *testing.T) {
	saved := iterations
	iterations = 600000
	t.Cleanup(func() { iterations = saved })
}

func TestTSFileFormat(t *testing.T) {
	realIterations(t)
	f := loadFixture(t)
	settings, err := decryptSettings(f.File, f.Passphrase)
	if err != nil {
		t.Fatal(err)
	}
	expectEqual(t, settings, f.Snapshot)
	_, err = decryptSettings(f.File, "another passphrase")
	expectCode(t, err, CodeFile, 0)

	fp, err := fingerprinter(f.Passphrase, f.Salt)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range f.Fingerprints {
		if got := fp(c.Value); got != c.Fingerprint {
			t.Errorf("fingerprint of %s = %s, want %s", jsonString(c.Value), got, c.Fingerprint)
		}
	}

	body, err := encryptSettings(f.Snapshot, f.Passphrase)
	if err != nil {
		t.Fatal(err)
	}
	shape := regexp.MustCompile(`^\{"version":1,"salt":"[A-Za-z0-9+/]{22}==","iv":"[A-Za-z0-9+/]{16}","data":"[A-Za-z0-9+/]+={0,2}"\}$`)
	if !shape.MatchString(body) {
		t.Fatalf("file = %s", body)
	}
	back, err := decryptSettings(body, f.Passphrase)
	if err != nil {
		t.Fatal(err)
	}
	expectEqual(t, back, f.Snapshot)
}

// davServer is golang.org/x/net/webdav behind basic auth, with the
// If-Match and If-None-Match checks real servers make on PUT.
type davServer struct {
	*httptest.Server
	fs       xdav.FileSystem
	password atomic.Value
	puts     atomic.Int32
}

func newDAVServer(t *testing.T) *davServer {
	d := &davServer{fs: xdav.NewMemFS()}
	d.password.Store(testConn.Password)
	h := &xdav.Handler{FileSystem: d.fs, LockSystem: xdav.NewMemLS()}
	var mu sync.Mutex
	d.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != testConn.Username || p != d.password.Load() {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if r.Method == http.MethodPut {
			d.puts.Add(1)
			get := httptest.NewRequest(http.MethodGet, r.URL.Path, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, get)
			exists, etag := rec.Code == http.StatusOK, rec.Header().Get("ETag")
			if m := r.Header.Get("If-Match"); m != "" && (!exists || m != etag) ||
				r.Header.Get("If-None-Match") == "*" && exists {
				w.WriteHeader(http.StatusPreconditionFailed)
				return
			}
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(d.Close)
	if err := d.fs.Mkdir(context.Background(), "/dav", 0o755); err != nil {
		t.Fatal(err)
	}
	return d
}

func (d *davServer) read(t *testing.T, name string) string {
	t.Helper()
	f, err := d.fs.OpenFile(context.Background(), name, os.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	data, _ := io.ReadAll(f)
	return string(data)
}

func (d *davServer) write(t *testing.T, name, body string) {
	t.Helper()
	f, err := d.fs.OpenFile(context.Background(), name, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := io.WriteString(f, body); err != nil {
		t.Fatal(err)
	}
}

const davFile = "/dav/nextai-translator/nextai-settings.json"

func newTestService(t *testing.T) (*Service, *settings.Store, *store.Store) {
	dir := t.TempDir()
	cfg, err := settings.Open(filepath.Join(dir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := store.Open(filepath.Join(dir, "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	return NewService(cfg, data), cfg, data
}

func findAction(t *testing.T, data *store.Store, name string) store.Action {
	t.Helper()
	for _, a := range data.Actions() {
		if a.Name == name {
			return a
		}
	}
	t.Fatalf("no action %q in %+v", name, data.Actions())
	return store.Action{}
}

// TestServiceReadsTSFile reads a file the Tauri app wrote from a WebDAV
// server, applies it to a new device, and writes changes back in the
// same format.
func TestServiceReadsTSFile(t *testing.T) {
	realIterations(t)
	f := loadFixture(t)
	dav := newDAVServer(t)
	if err := dav.fs.Mkdir(context.Background(), "/dav/nextai-translator", 0o755); err != nil {
		t.Fatal(err)
	}
	dav.write(t, davFile, f.File)
	svc, cfg, data := newTestService(t)
	conn := Connection{URL: dav.URL + "/dav", Username: testConn.Username, Password: testConn.Password, Passphrase: f.Passphrase}
	ctx := context.Background()

	if err := svc.Test(ctx, conn); err != nil {
		t.Fatal(err)
	}
	wrong := conn
	wrong.Passphrase = "another passphrase"
	expectCode(t, svc.Test(ctx, wrong), CodeFile, 0)
	wrong = conn
	wrong.Password = "wrong"
	expectCode(t, svc.Test(ctx, wrong), CodeUnauthorized, 401)

	// A new device's actions and default action are the built-in ones, so
	// the file's win without a conflict.
	if err := svc.Sync(ctx, conn, 0, nil); err != nil {
		t.Fatal(err)
	}

	raw := cfg.RawValues([]string{"apiKeys", "provider", "geminiAPIKey", "geminiAPIModel", "automaticCheckForUpdates",
		"fontSize", "uiFontSize", "geminiAPIURL", "themeType", "miniMaxAPIURL", "futureField"})
	expectEqual(t, raw, map[string]any{
		"apiKeys": "test-api-key-汉字", "provider": "Gemini", "geminiAPIKey": "gemini-key",
		"geminiAPIModel": "gemini-2.5-flash", "automaticCheckForUpdates": false, "fontSize": 17, "uiFontSize": 0,
		"geminiAPIURL": "", "themeType": "dark", "miniMaxAPIURL": "https://api.minimaxi.com", "futureField": nil,
	})
	if got := cfg.Get().MiniMaxAPIURL; got != settings.MiniMaxChinaAPIURL {
		t.Fatalf("MiniMaxAPIURL = %q", got)
	}
	pirate := findAction(t, data, "Pirate")
	thinking := pirate.Thinking != nil && *pirate.Thinking
	if pirate.SyncID != "custom:2f1e6c6a-3b9a-4c41-9f0e-6d2b8f1a7c55" || pirate.Icon != "GiPirateHat" ||
		pirate.RolePrompt != `You are a pirate </script> & "friends"` || pirate.CommandPrompt != "Say: ${text}\n\tnow" ||
		pirate.OutputRenderingFormat != "markdown" || !thinking || pirate.ThinkingLevel != "high" {
		t.Fatalf("pirate = %+v", pirate)
	}
	if tr := findAction(t, data, "Translate"); tr.Provider != "Gemini" || tr.APIModel != "gemini-2.5-pro" {
		t.Fatalf("translate = %+v", tr)
	}
	if mode := cfg.RawValues([]string{"defaultTranslateMode"})["defaultTranslateMode"]; mode != strconv.FormatInt(pirate.ID, 10) {
		t.Fatalf("defaultTranslateMode = %v, pirate %d", mode, pirate.ID)
	}

	// Taking the file's side leaves nothing to upload.
	if dav.puts.Load() != 0 || dav.read(t, davFile) != f.File {
		t.Fatal("the file was rewritten")
	}
	st := svc.Status()
	if st.URL != dav.URL+"/dav/" || st.Username != testConn.Username || st.Baseline == nil || st.LastSuccess == 0 || st.Schedule != nil {
		t.Fatalf("state = %+v", st)
	}
	if err := svc.Sync(ctx, conn, 0, nil); err != nil || dav.puts.Load() != 0 {
		t.Fatalf("an unchanged sync: %v, %d PUTs", err, dav.puts.Load())
	}

	// Edits here go back in the same format, keeping what this version
	// does not know.
	if err := cfg.SetRaw(map[string]any{"fontSize": 20}); err != nil {
		t.Fatal(err)
	}
	pirate.Name = "Pirate 2"
	if _, err := data.UpdateAction(pirate); err != nil {
		t.Fatal(err)
	}
	if err := svc.Sync(ctx, conn, 0, nil); err != nil {
		t.Fatal(err)
	}
	if dav.puts.Load() != 1 {
		t.Fatalf("%d PUTs", dav.puts.Load())
	}
	uploaded, err := decryptSettings(dav.read(t, davFile), f.Passphrase)
	if err != nil {
		t.Fatal(err)
	}
	want := normalize(f.Snapshot).(map[string]any)
	want["fontSize"] = 20.0
	want["actionSettings"].(map[string]any)["actions"].([]any)[5].(map[string]any)["name"] = "Pirate 2"
	expectEqual(t, uploaded, want)

	// Another device edits the same setting: the sync stops until a side
	// is chosen.
	other, otherCfg, _ := newTestService(t)
	if err := other.Sync(ctx, conn, 0, nil); err != nil {
		t.Fatal(err)
	}
	if err := otherCfg.SetRaw(map[string]any{"fontSize": 21}); err != nil {
		t.Fatal(err)
	}
	if err := other.Sync(ctx, conn, 0, nil); err != nil {
		t.Fatal(err)
	}
	if err := cfg.SetRaw(map[string]any{"fontSize": 22}); err != nil {
		t.Fatal(err)
	}
	var conflict *ConflictError
	if err := svc.Sync(ctx, conn, 0, nil); !errors.As(err, &conflict) {
		t.Fatalf("sync = %v, want a conflict", err)
	}
	expectEqual(t, conflict.Items, []ConflictItem{{Key: "fontSize"}})
	if err := svc.Sync(ctx, conn, 0, &Resolution{Preference: PreferLocal, Snapshot: conflict.Snapshot}); err != nil {
		t.Fatal(err)
	}
	if uploaded, err = decryptSettings(dav.read(t, davFile), f.Passphrase); err != nil || uploaded["fontSize"] != 22.0 {
		t.Fatalf("uploaded fontSize %v, %v", uploaded["fontSize"], err)
	}
}

// TestServiceSchedule runs the schedule as the Tauri app does, from an
// empty server: the folder is created, scheduled syncs run when due, and
// failures are kept until a sync succeeds or the schedule ends.
func TestServiceSchedule(t *testing.T) {
	dav := newDAVServer(t)
	svc, cfg, _ := newTestService(t)
	now := time.UnixMilli(1_800_000_000_000)
	var mu sync.Mutex
	svc.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	advance := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }
	changed := make(chan State, 16)
	svc.OnChange(func(st State) { changed <- st })
	conn := Connection{URL: dav.URL + "/dav/", Username: testConn.Username, Password: testConn.Password, Passphrase: testConn.Passphrase}
	ctx := context.Background()
	if err := cfg.SetRaw(map[string]any{"fontSize": 15}); err != nil {
		t.Fatal(err)
	}

	if err := svc.Sync(ctx, conn, 7, nil); err == nil {
		t.Fatal("an interval of 7 minutes was taken")
	}
	if err := svc.Sync(ctx, conn, 15, nil); err != nil {
		t.Fatal(err)
	}
	<-changed
	st := svc.Status()
	if st.Schedule == nil || st.Schedule.Interval != 15 || st.Schedule.NextRunAt != now.UnixMilli()+15*60_000 ||
		st.Schedule.Password != conn.Password || st.Schedule.Passphrase != conn.Passphrase || st.LastSuccess != now.UnixMilli() {
		t.Fatalf("state = %+v %+v", st, st.Schedule)
	}
	if _, err := decryptSettings(dav.read(t, davFile), conn.Passphrase); err != nil {
		t.Fatal(err)
	}
	var saved map[string]map[string]any
	_ = json.Unmarshal([]byte(`{"s":`+svc.data.GetItem(StateKey)+`}`), &saved)
	for _, k := range []string{"url", "username", "baseline", "schedule", "lastSuccess"} {
		if _, ok := saved["s"][k]; !ok {
			t.Fatalf("saved state lacks %q: %s", k, svc.data.GetItem(StateKey))
		}
	}

	// Not due yet.
	svc.runScheduled(ctx)
	if len(changed) != 0 {
		t.Fatal("a scheduled sync ran early")
	}
	advance(15 * time.Minute)
	svc.runScheduled(ctx)
	st = <-changed
	if st.LastSuccess != now.UnixMilli() || st.Failure != nil || st.Schedule.NextRunAt != now.UnixMilli()+15*60_000 {
		t.Fatalf("state = %+v", st)
	}

	// A failure is kept, and the schedule goes on.
	dav.password.Store("changed")
	last := st.LastSuccess
	advance(15 * time.Minute)
	svc.runScheduled(ctx)
	st = <-changed
	if st.Failure == nil || *st.Failure != (Failure{Code: CodeUnauthorized, Status: 401}) ||
		st.LastSuccess != last || st.Schedule.NextRunAt != now.UnixMilli()+15*60_000 {
		t.Fatalf("state = %+v", st)
	}

	// A manual sync must use the schedule's connection.
	other := conn
	other.Password = "changed"
	expectCode(t, svc.Sync(ctx, other, 0, nil), CodeLocalChanged, 0)

	if err := svc.SetInterval(30); err != nil {
		t.Fatal(err)
	}
	st = <-changed
	if st.Schedule.Interval != 30 || st.Schedule.NextRunAt != now.UnixMilli()+30*60_000 || st.Failure == nil {
		t.Fatalf("state = %+v", st)
	}
	if err := svc.SetInterval(0); err != nil {
		t.Fatal(err)
	}
	st = <-changed
	if st.Schedule != nil || st.Failure != nil || st.Baseline == nil {
		t.Fatalf("state = %+v", st)
	}

	// Start runs a due schedule at once; Stop waits for it.
	if err := svc.Sync(ctx, other, 3, nil); err != nil {
		t.Fatal(err)
	}
	<-changed
	if err := cfg.SetRaw(map[string]any{"fontSize": 19}); err != nil {
		t.Fatal(err)
	}
	advance(3 * time.Minute)
	svc.Start()
	defer svc.Stop()
	select {
	case st = <-changed:
	case <-time.After(30 * time.Second):
		t.Fatal("the schedule did not run")
	}
	svc.Stop()
	if st.Failure != nil || st.LastSuccess != now.UnixMilli() {
		t.Fatalf("state = %+v", st)
	}
	uploaded, err := decryptSettings(dav.read(t, davFile), conn.Passphrase)
	if err != nil || uploaded["fontSize"] != 19.0 {
		t.Fatalf("uploaded %v, %v", uploaded, err)
	}
}
