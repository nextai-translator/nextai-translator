package webdav

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
)

// The cases of src/common/webdav-sync.spec.ts.

func TestMain(m *testing.M) {
	// The format tests set the real work factor back.
	iterations = 1000
	os.Exit(m.Run())
}

var testConn = Connection{
	URL:        "https://dav.example.com/config.json",
	Username:   "alice",
	Password:   "dav-password",
	Passphrase: "sync passphrase",
}

// obj parses a JSON object, as a snapshot reads.
func obj(t testing.TB, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("%v: %s", err, s)
	}
	return m
}

func jsonString(v any) string {
	data, _ := marshal(v)
	return string(data)
}

func expectEqual(t testing.TB, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(normalize(got), normalize(want)) {
		t.Fatalf("got  %s\nwant %s", jsonString(got), jsonString(want))
	}
}

func expectCode(t testing.TB, err error, code string, status int) {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) || e.Code != code || status != 0 && e.Status != status {
		t.Fatalf("error = %v, want %s (%d)", err, code, status)
	}
}

func builtinList() []any {
	var out []any
	for _, mode := range builtinModes {
		out = append(out, normalize(builtinActions["mode:"+mode]))
	}
	return out
}

func withActions(actions ...any) map[string]any {
	list := builtinList()
	for _, a := range actions {
		list = append(list, normalize(a))
	}
	return map[string]any{"actionSettings": map[string]any{"actions": list, "defaultAction": defaultActionID}}
}

type call struct {
	method, url string
	header      http.Header
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func respond(status int, body string, header http.Header) *http.Response {
	if header == nil {
		header = http.Header{}
	}
	return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body))}
}

// server is createServer: one file, versioned by revision.
type server struct {
	t          testing.TB
	mu         sync.Mutex
	body       string
	revision   int
	formatETag func(int) string
	omitETag   bool
	rejected   int
	rejectGet  bool
	calls      []call
}

func newServer(t testing.TB, formatETag func(int) string) *server {
	if formatETag == nil {
		formatETag = func(r int) string { return `"` + itoa(r) + `"` }
	}
	return &server{t: t, formatETag: formatETag}
}

func itoa(n int) string { data, _ := json.Marshal(n); return string(data) }

func (s *server) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, call{r.Method, r.URL.String(), r.Header.Clone()})
	if r.Method != http.MethodPut {
		if s.rejectGet {
			return respond(401, "", nil), nil
		}
		if s.body == "" {
			return respond(404, "", nil), nil
		}
		h := http.Header{}
		if !s.omitETag {
			h.Set("ETag", s.formatETag(s.revision))
		}
		return respond(200, s.body, h), nil
	}
	valid := r.Header.Get("If-None-Match") == "*"
	if s.body != "" {
		valid = r.Header.Get("If-Match") == s.formatETag(s.revision)
	}
	if !valid || s.rejected != 0 {
		status := s.rejected
		if status == 0 {
			status = 412
		}
		return respond(status, "", nil), nil
	}
	data, _ := io.ReadAll(r.Body)
	s.body = string(data)
	s.revision++
	return respond(204, "", nil), nil
}

func (s *server) replace(settings map[string]any, passphrase string) {
	if passphrase == "" {
		passphrase = testConn.Passphrase
	}
	body, err := encryptSettings(settings, passphrase)
	if err != nil {
		s.t.Fatal(err)
	}
	s.mu.Lock()
	s.body = body
	s.revision++
	s.mu.Unlock()
}

func (s *server) count(method string) int {
	n := 0
	for _, c := range s.calls {
		if c.method == method {
			n++
		}
	}
	return n
}

// uploaded decrypts the file on the server.
func (s *server) uploaded() map[string]any {
	settings, err := decryptSettings(s.body, testConn.Passphrase)
	if err != nil {
		s.t.Fatal(err)
	}
	return settings
}

// device is a client with its settings in memory.
type device struct {
	t        testing.TB
	srv      http.RoundTripper
	local    map[string]any
	baseline *Baseline
	writes   []changes
}

func newDevice(t testing.TB, srv http.RoundTripper, initial map[string]any) *device {
	local := map[string]any{}
	for k, v := range initial {
		local[k] = normalize(v)
	}
	return &device{t: t, srv: srv, local: local}
}

func (d *device) write(c changes) error {
	d.writes = append(d.writes, c)
	for k, v := range c.values {
		d.local[k] = v
	}
	if a := c.actions; a != nil {
		existing, _ := d.local["actionSettings"].(map[string]any)
		def := a.defaultAction
		if isUndefined(def) {
			def = existing["defaultAction"]
		}
		d.local["actionSettings"] = normalize(map[string]any{"actions": a.actions, "defaultAction": def})
	}
	return nil
}

func (d *device) sync(opts ...func(*syncOptions)) (*Baseline, error) {
	o := syncOptions{
		conn:       testConn,
		client:     &http.Client{Transport: d.srv},
		readLocal:  func() (map[string]any, error) { return normalize(d.local).(map[string]any), nil },
		writeLocal: d.write,
		baseline:   d.baseline,
	}
	for _, opt := range opts {
		opt(&o)
	}
	b, err := synchronize(context.Background(), o)
	if err == nil {
		d.baseline = b
	}
	return b, err
}

func (d *device) mustSync(opts ...func(*syncOptions)) *Baseline {
	d.t.Helper()
	b, err := d.sync(opts...)
	if err != nil {
		d.t.Fatalf("sync: %v", err)
	}
	return b
}

func withConn(c Connection) func(*syncOptions) { return func(o *syncOptions) { o.conn = c } }

func withTransport(rt http.RoundTripper) func(*syncOptions) {
	return func(o *syncOptions) { o.client = &http.Client{Transport: rt} }
}

func resolve(preference string, snapshot Snapshot) func(*syncOptions) {
	return func(o *syncOptions) { o.resolution = &Resolution{Preference: preference, Snapshot: snapshot} }
}

// conflict syncs and expects a conflict.
func (d *device) conflict() *ConflictError {
	d.t.Helper()
	_, err := d.sync()
	var c *ConflictError
	if !errors.As(err, &c) {
		d.t.Fatalf("error = %v, want a conflict", err)
	}
	return c
}

func expectBasicAuth(t testing.TB, h http.Header) {
	t.Helper()
	auth := h.Get("Authorization")
	if !regexp.MustCompile(`^Basic [A-Za-z0-9+/=]+$`).MatchString(auth) {
		t.Fatalf("authorization %q", auth)
	}
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(auth, "Basic "))
	if string(raw) != testConn.Username+":"+testConn.Password {
		t.Fatalf("credentials %q", raw)
	}
}

func actionsOf(v any) []any {
	return v.(map[string]any)["actionSettings"].(map[string]any)["actions"].([]any)
}

func containsAction(list []any, a any) bool {
	return slices.ContainsFunc(list, func(x any) bool { return reflect.DeepEqual(x, normalize(a)) })
}

func TestEncryptAndRestore(t *testing.T) {
	srv := newServer(t, nil)
	settings := withActions(map[string]any{"syncId": "custom:device:1", "name": "Custom", "provider": "OpenAI", "apiModel": "model"})
	settings["actionSettings"].(map[string]any)["defaultAction"] = "custom:device:1"
	for k, v := range obj(t, `{"apiKeys":"test-api-key-汉字","automaticCheckForUpdates":false,"uiFontSize":0,"geminiAPIURL":""}`) {
		settings[k] = v
	}
	baseline := newDevice(t, srv, settings).mustSync()
	if regexp.MustCompile(`test-api-key|"Custom"|sync passphrase`).MatchString(jsonString(baseline)) {
		t.Fatalf("baseline leaks: %s", jsonString(baseline))
	}
	if !regexp.MustCompile(`^[\w+/]{43}=$`).MatchString(baseline.Fingerprints["apiKeys"]) {
		t.Fatalf("fingerprint %q", baseline.Fingerprints["apiKeys"])
	}
	if regexp.MustCompile(`test-api-key|dav-password|sync passphrase|apiKeys|actionSettings`).MatchString(srv.body) {
		t.Fatalf("file leaks: %s", srv.body)
	}
	expectBasicAuth(t, srv.calls[0].header)
	second := newDevice(t, srv, withActions())
	second.mustSync()
	expectEqual(t, second.local, settings)
	if n := srv.count("PUT"); n != 1 {
		t.Fatalf("%d PUTs", n)
	}
}

func TestMergeDifferentKeysAndClearedValue(t *testing.T) {
	srv := newServer(t, nil)
	first := newDevice(t, srv, obj(t, `{"fontSize":15,"apiKeys":"test-key"}`))
	second := newDevice(t, srv, nil)
	first.mustSync()
	second.mustSync()
	delete(first.local, "apiKeys")
	second.local["fontSize"] = 18.0
	first.mustSync()
	second.mustSync()
	expectEqual(t, second.local, obj(t, `{"fontSize":18,"apiKeys":null}`))
	first.mustSync()
	expectEqual(t, first.local, obj(t, `{"fontSize":18}`))
}

func TestOverlappingEditsNeedAChoice(t *testing.T) {
	srv := newServer(t, nil)
	first := newDevice(t, srv, obj(t, `{"fontSize":15}`))
	second := newDevice(t, srv, nil)
	first.mustSync()
	second.mustSync()
	first.local["fontSize"] = 16.0
	second.local["fontSize"] = 18.0
	second.local["autoCollect"] = false
	first.mustSync()
	saved := srv.body
	conflict := second.conflict()
	expectEqual(t, conflict.Items, []ConflictItem{{Key: "fontSize"}})
	if srv.body != saved || second.local["fontSize"] != 18.0 {
		t.Fatal("a conflict changed a side")
	}
	second.mustSync(resolve(PreferRemote, conflict.Snapshot))
	expectEqual(t, second.local, obj(t, `{"fontSize":16,"autoCollect":false}`))
	first.mustSync()
	if first.local["autoCollect"] != false {
		t.Fatalf("first = %v", first.local)
	}
}

func TestNewerValuesAndInvalidKeys(t *testing.T) {
	srv := newServer(t, nil)
	future := obj(t, `{"provider":"FutureProvider","futureField":{"keep":true},
		"actionSettings":{"actions":[{"syncId":"mode:new-action","name":"Future action"}],"defaultAction":"mode:new-action"},
		"fontSize":22}`)
	srv.replace(future, "")
	first := newDevice(t, srv, obj(t, `{"provider":"OpenAI","apiKeys":"valid","uiFontSize":"invalid"}`))
	first.mustSync()
	expectEqual(t, first.local, obj(t, `{"provider":"OpenAI","apiKeys":"valid","uiFontSize":"invalid","fontSize":22}`))
	second := newDevice(t, srv, obj(t, `{"provider":"Gemini"}`))
	second.mustSync()
	expectEqual(t, second.local, obj(t, `{"provider":"Gemini","apiKeys":"valid","fontSize":22}`))
	// The older clients never replace the unknown provider while writing
	// their other settings.
	future["apiKeys"] = "valid"
	expectEqual(t, srv.uploaded(), future)
}

func TestFutureActionsAndMetadata(t *testing.T) {
	srv := newServer(t, nil)
	futureProvider := obj(t, `{"syncId":"custom:future","name":"Future provider","provider":"FutureProvider"}`)
	futureBuiltin := obj(t, `{"syncId":"mode:future","mode":"future","name":"Future mode"}`)
	futureMetadata := obj(t, `{"syncId":"custom:metadata","name":"Future metadata","config":{"nested":true}}`)
	localVersion := obj(t, `{"syncId":"custom:future","name":"Locally supported version","provider":"OpenAI"}`)
	newLocal := obj(t, `{"syncId":"custom:new-local","name":"New local action"}`)
	newRemote := obj(t, `{"syncId":"custom:new-remote","name":"New remote action"}`)
	srv.replace(map[string]any{"actionSettings": map[string]any{
		"actions":       []any{builtinList()[0], futureProvider, newRemote, futureBuiltin, futureMetadata},
		"defaultAction": "custom:future", "metadataVersion": 2,
	}}, "")
	client := newDevice(t, srv, withActions(localVersion, newLocal))
	client.mustSync()

	remote := srv.uploaded()["actionSettings"].(map[string]any)
	if remote["defaultAction"] != "custom:future" || remote["metadataVersion"] != 2.0 {
		t.Fatalf("remote = %s", jsonString(remote))
	}
	list := remote["actions"].([]any)
	for _, a := range append([]any{futureProvider, futureBuiltin, futureMetadata, newLocal, newRemote}, builtinList()...) {
		if !containsAction(list, a) {
			t.Fatalf("remote lacks %s: %s", jsonString(a), jsonString(list))
		}
	}
	n := 0
	for _, a := range list {
		if id, _ := actionID(a); id == "custom:future" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d custom:future records", n)
	}

	applied := client.local["actionSettings"].(map[string]any)
	if applied["defaultAction"] != defaultActionID {
		t.Fatalf("default = %v", applied["defaultAction"])
	}
	actions := applied["actions"].([]any)
	for _, a := range []any{localVersion, newLocal, newRemote} {
		if !containsAction(actions, a) {
			t.Fatalf("local lacks %s", jsonString(a))
		}
	}
	for _, a := range []any{futureBuiltin, futureProvider, futureMetadata} {
		if containsAction(actions, a) {
			t.Fatalf("local has %s", jsonString(a))
		}
	}
	writes := srv.count("PUT")
	client.mustSync()
	if srv.count("PUT") != writes {
		t.Fatal("a second sync wrote again")
	}
}

func TestUnsupportedLocalRecord(t *testing.T) {
	srv := newServer(t, nil)
	invalid := obj(t, `{"syncId":"custom:opaque-local","name":"Opaque local record","provider":"FutureProvider"}`)
	other := obj(t, `{"syncId":"custom:remote","name":"Remote action"}`)
	srv.replace(withActions(other), "")
	client := newDevice(t, srv, withActions(invalid))
	client.mustSync()
	matched := slices.ContainsFunc(client.writes, func(c changes) bool {
		a := c.actions
		return len(c.values) == 0 && a != nil && len(a.deletedIDs) == 0 &&
			reflect.DeepEqual(normalize(a.actions), actionsOf(withActions(other))) &&
			reflect.DeepEqual(normalize(a.expected), actionsOf(withActions(invalid)))
	})
	if !matched {
		t.Fatalf("writes = %#v", client.writes)
	}
	expectEqual(t, srv.uploaded()["actionSettings"], withActions(other)["actionSettings"])
}

func TestDeviceSettingsStayLocal(t *testing.T) {
	srv := newServer(t, nil)
	local := obj(t, `{"hotkey":"Command+T","runAtStartup":false,"ollamaAPIURL":"http://localhost:11434"}`)
	srv.replace(obj(t, `{"fontSize":18,"proxy":{"server":"localhost","basicAuth":{"password":"old"}},
		"hotkey":"Alt+T","runAtStartup":true,"ollamaAPIURL":"http://localhost:8000"}`), "")
	first := newDevice(t, srv, local)
	first.mustSync()
	local["fontSize"] = 18.0
	expectEqual(t, first.local, local)
	expectEqual(t, srv.uploaded(), obj(t, `{"fontSize":18}`))
}

func TestPassphraseErrors(t *testing.T) {
	srv := newServer(t, nil)
	first := newDevice(t, srv, obj(t, `{"fontSize":15}`))
	short := testConn
	short.Passphrase = "short"
	_, err := first.sync(withConn(short))
	expectCode(t, err, CodePassphrase, 0)
	if len(srv.calls) != 0 {
		t.Fatal("a short passphrase reached the server")
	}
	srv.replace(obj(t, `{"fontSize":18}`), "another passphrase")
	_, err = first.sync()
	expectCode(t, err, CodeFile, 0)
	if len(first.writes) != 0 || len(srv.calls) != 1 {
		t.Fatalf("%d writes, %d requests", len(first.writes), len(srv.calls))
	}
}

func TestMissingFolderAndCredentials(t *testing.T) {
	srv := newServer(t, nil)
	first := newDevice(t, srv, obj(t, `{"fontSize":15}`))
	srv.rejected = 409
	_, err := first.sync()
	expectCode(t, err, CodeMissingFolder, 409)
	srv.rejected = 401
	_, err = first.sync()
	expectCode(t, err, CodeUnauthorized, 401)
	srv.rejectGet = true
	_, err = first.sync()
	expectCode(t, err, CodeUnauthorized, 401)
	if len(first.writes) != 0 {
		t.Fatal("wrote locally")
	}
}

func TestCombineActionsAndDeletions(t *testing.T) {
	srv := newServer(t, nil)
	actionA := obj(t, `{"syncId":"custom:a","name":"Action A"}`)
	actionB := obj(t, `{"syncId":"custom:b","name":"Action B"}`)
	edited := obj(t, `{"syncId":"custom:b","name":"Action B edited"}`)
	first := newDevice(t, srv, withActions(actionA))
	second := newDevice(t, srv, withActions(actionB))
	first.mustSync()
	second.mustSync()
	expectEqual(t, second.local, withActions(actionA, actionB))
	first.mustSync()
	first.local["actionSettings"] = withActions(actionB)["actionSettings"]
	second.local["actionSettings"] = withActions(actionA, edited)["actionSettings"]
	first.mustSync()
	second.mustSync()
	expectEqual(t, second.local, withActions(edited))
}

func TestFirstSyncConflict(t *testing.T) {
	srv := newServer(t, nil)
	srv.replace(obj(t, `{"fontSize":19,"apiKeys":"remote-key"}`), "")
	first := newDevice(t, srv, obj(t, `{"fontSize":16,"autoTranslate":true}`))
	conflict := first.conflict()
	expectEqual(t, conflict.Items, []ConflictItem{{Key: "fontSize"}})
	if len(first.writes) != 0 {
		t.Fatal("wrote locally")
	}
	first.mustSync(resolve(PreferLocal, conflict.Snapshot))
	expectEqual(t, first.local, obj(t, `{"fontSize":16,"autoTranslate":true,"apiKeys":"remote-key"}`))
}

func TestConflictingActionsAndChangedConflict(t *testing.T) {
	srv := newServer(t, nil)
	action := obj(t, `{"syncId":"custom:shared","name":"Original"}`)
	first := newDevice(t, srv, withActions(action))
	second := newDevice(t, srv, withActions())
	first.mustSync()
	second.mustSync()
	first.local["actionSettings"] = withActions(obj(t, `{"syncId":"custom:shared","name":"Remote edit"}`))["actionSettings"]
	local := obj(t, `{"syncId":"custom:shared","name":"Local edit"}`)
	second.local["actionSettings"] = withActions(local)["actionSettings"]
	first.mustSync()
	conflict := second.conflict()
	expectEqual(t, conflict.Items, []ConflictItem{{Key: "action:custom:shared", Action: "Local edit"}})
	first.local["fontSize"] = 30.0
	first.mustSync()
	_, err := second.sync(resolve(PreferRemote, conflict.Snapshot))
	expectCode(t, err, CodeConflictChanged, 0)
	updated := second.conflict()
	second.mustSync(resolve(PreferLocal, updated.Snapshot))
	want := withActions(local)
	want["fontSize"] = 30
	expectEqual(t, second.local, want)
}

var (
	nutstore    = Connection{URL: "https://dav.jianguoyun.com/dav/", Username: testConn.Username, Password: testConn.Password, Passphrase: testConn.Passphrase}
	nutstoreTag = "-test_Tag-0123456789AB"
)

func TestNutstoreETag(t *testing.T) {
	srv := newServer(t, func(int) string { return nutstoreTag })
	client := newDevice(t, srv, obj(t, `{"fontSize":17}`))
	client.mustSync(withConn(nutstore))
	client.local["fontSize"] = 23.0
	client.mustSync(withConn(nutstore))
	last := srv.calls[len(srv.calls)-1]
	if last.url != "https://dav.jianguoyun.com/dav/nextai-translator/nextai-settings.json" || last.header.Get("If-Match") != nutstoreTag {
		t.Fatalf("last request %s %v", last.url, last.header)
	}
	expectEqual(t, srv.uploaded(), obj(t, `{"fontSize":23}`))
}

func TestRefusedETags(t *testing.T) {
	other := nutstore
	other.URL = "https://dav.jianguoyun.com/other/"
	for _, c := range []struct {
		name   string
		target Connection
		etag   string
	}{
		{"another WebDAV host", testConn, nutstoreTag},
		{"another path on the Nutstore host", other, nutstoreTag},
		{"a weak Nutstore tag", nutstore, `W/"` + nutstoreTag + `"`},
		{"a wildcard", nutstore, "*"},
		{"a list of tags", nutstore, `"` + nutstoreTag + `", "unexpected"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := newServer(t, func(int) string { return c.etag })
			client := newDevice(t, srv, obj(t, `{"fontSize":17}`))
			client.mustSync(withConn(c.target))
			client.local["fontSize"] = 23.0
			_, err := client.sync(withConn(c.target))
			expectCode(t, err, CodeETag, 0)
			if n := srv.count("PUT"); n != 1 {
				t.Fatalf("%d PUTs", n)
			}
		})
	}
}

func TestStrongETagAndConcurrentWrite(t *testing.T) {
	srv := newServer(t, nil)
	first := newDevice(t, srv, obj(t, `{"fontSize":15}`))
	first.mustSync()
	first.local["fontSize"] = 18.0
	srv.omitETag = true
	_, err := first.sync()
	expectCode(t, err, CodeETag, 0)

	next := newServer(t, nil)
	next.replace(obj(t, `{"autoTranslate":false}`), "")
	second := newDevice(t, next, obj(t, `{"fontSize":15}`))
	next.rejected = 412
	_, err = second.sync()
	expectCode(t, err, CodeRemoteChanged, 0)
	if len(second.writes) != 0 {
		t.Fatal("wrote locally")
	}
}

func TestLocalEditDuringSync(t *testing.T) {
	srv := newServer(t, nil)
	srv.replace(obj(t, `{"fontSize":18}`), "")
	first := newDevice(t, srv, nil)
	reads := 0
	_, err := first.sync(func(o *syncOptions) {
		o.readLocal = func() (map[string]any, error) {
			reads++
			if reads == 1 {
				return map[string]any{}, nil
			}
			return map[string]any{"fontSize": 21.0}, nil
		}
	})
	expectCode(t, err, CodeLocalChanged, 0)
	if len(first.writes) != 0 {
		t.Fatal("wrote locally")
	}
}

func TestCreateAppFolder(t *testing.T) {
	srv := newServer(t, nil)
	directory := "https://dav.example.com/dav/nextai-translator/"
	file := directory + "nextai-settings.json"
	var requests [][3]string
	exists := false
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		cond := r.Header.Get("If-Match")
		if cond == "" {
			cond = r.Header.Get("If-None-Match")
		}
		requests = append(requests, [3]string{r.Method, r.URL.String(), cond})
		if r.Method == "MKCOL" {
			expectBasicAuth(t, r.Header)
			exists = true
			return respond(201, "", nil), nil
		}
		if !exists {
			return respond(409, "", nil), nil
		}
		return srv.RoundTrip(r)
	})
	client := newDevice(t, srv, obj(t, `{"fontSize":15}`))
	folder := testConn
	folder.URL = "https://dav.example.com/dav/"
	client.mustSync(withConn(folder), withTransport(rt))
	client.local["fontSize"] = 18.0
	client.mustSync(withConn(folder), withTransport(rt))
	expectEqual(t, requests, [][3]string{
		{"GET", file, ""},
		{"PUT", file, "*"},
		{"MKCOL", directory, ""},
		{"PUT", file, "*"},
		{"GET", file, ""},
		{"PUT", file, `"1"`},
	})
	expectEqual(t, srv.uploaded(), obj(t, `{"fontSize":18}`))
}

func TestMKCOLMissingBase(t *testing.T) {
	for _, status := range []int{404, 409} {
		var methods []string
		rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
			methods = append(methods, r.Method)
			if r.Method == "MKCOL" {
				return respond(status, "", nil), nil
			}
			return respond(409, "", nil), nil
		})
		client := newDevice(t, newServer(t, nil), obj(t, `{"fontSize":15}`))
		missing := testConn
		missing.URL = "https://dav.example.com/missing/"
		_, err := client.sync(withConn(missing), withTransport(rt))
		expectCode(t, err, CodeMissingFolder, status)
		expectEqual(t, methods, []string{"GET", "PUT", "MKCOL"})
	}
}

func TestConcurrentFolderCreation(t *testing.T) {
	var methods []string
	created := false
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		methods = append(methods, r.Method)
		switch r.Method {
		case "MKCOL":
			created = true
			return respond(405, "", nil), nil
		case "PUT":
			if r.Header.Get("If-None-Match") != "*" {
				t.Errorf("PUT without If-None-Match: %v", r.Header)
			}
		}
		if created {
			return respond(412, "", nil), nil
		}
		return respond(409, "", nil), nil
	})
	client := newDevice(t, newServer(t, nil), obj(t, `{"fontSize":15}`))
	folder := testConn
	folder.URL = "https://dav.example.com/dav/"
	_, err := client.sync(withConn(folder), withTransport(rt))
	expectCode(t, err, CodeRemoteChanged, 0)
	expectEqual(t, methods, []string{"GET", "PUT", "MKCOL", "PUT"})
}

func TestParseURL(t *testing.T) {
	must := func(s string) string {
		u, err := ParseURL(s)
		if err != nil {
			t.Fatalf("%s: %v", s, err)
		}
		return u.String()
	}
	for in, want := range map[string]string{
		"http://127.0.0.1:8080/local.json":          "http://127.0.0.1:8080/local.json",
		"http://[::1]:8080/local.json":              "http://[::1]:8080/local.json",
		"https://dav.example.com/dav":               "https://dav.example.com/dav/",
		"https://dav.example.com/dav/archive.json/": "https://dav.example.com/dav/archive.json/",
		"https://dav.example.com/dav/old.json":      "https://dav.example.com/dav/old.json",
		" https://DAV.example.com:443 ":             "https://dav.example.com/",
		"https://dav.example.com/a%20b":             "https://dav.example.com/a%20b/",
		"https://dav.jianguoyun.com/dav/我的坚果云":      "https://dav.jianguoyun.com/dav/%E6%88%91%E7%9A%84%E5%9D%9A%E6%9E%9C%E4%BA%91/",
		"http://localhost/dav/":                     "http://localhost/dav/",
		"https://dav.example.com/dav/Settings.JSON": "https://dav.example.com/dav/Settings.JSON",
		"https://:@dav.example.com/dav/":            "https://dav.example.com/dav/",
	} {
		if got := must(in); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
	for _, in := range []string{
		"http://dav.example.com/file.json",
		"https://user:pass@dav.example.com/file.json",
		"https://user@dav.example.com/file.json",
		"https://dav.example.com/dav/?token=secret",
		"https://dav.example.com/dav/#top",
		"ftp://dav.example.com/",
		"dav.example.com/dav/",
		"",
	} {
		_, err := ParseURL(in)
		expectCode(t, err, CodeURL, 0)
	}
}
