package webdav

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// The error codes, as the Tauri app and the extension name them.
const (
	CodeURL             = "url"              // not an HTTPS (or loopback HTTP) URL without credentials, query or fragment
	CodePassphrase      = "passphrase"       // shorter than MinPassphraseLength
	CodeCredentials     = "credentials"      // a username with ":" or a password without a username
	CodeConflict        = "conflict"         // a scheduled sync met a conflict; see ConflictError
	CodeConflictChanged = "conflict-changed" // the settings changed after the conflict was shown
	CodeUnauthorized    = "unauthorized"     // HTTP 401
	CodeMissingFolder   = "missing-folder"   // the WebDAV directory does not exist or cannot be written
	CodeCreateFolder    = "create-folder"    // MKCOL of the app folder failed with Status
	CodeETag            = "etag"             // the server sent no strong ETag for the existing file
	CodeFile            = "file"             // the file cannot be read: wrong passphrase or format
	CodeHTTP            = "http"             // another HTTP Status
	CodeNetwork         = "network"          // the server cannot be reached
	CodeTimeout         = "timeout"          // a request took over 15 seconds
	CodeRemoteChanged   = "remote-changed"   // the file changed during the sync (HTTP 412)
	CodeLocalChanged    = "local-changed"    // the settings or actions changed during the sync
	CodeSize            = "size"             // the file is over 512 KiB
	CodeStorage         = "storage"          // this device's settings could not be read or saved
)

// Error is a failed sync: Code is one of the Code constants, Status the
// HTTP status where there is one.
type Error struct {
	Code   string
	Status int
}

func (e *Error) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("webdav: %s (HTTP %d)", e.Code, e.Status)
	}
	return "webdav: " + e.Code
}

// ConflictItem is a setting ("fontSize"), an action ("action:<syncId>",
// with its name in Action), "actionOrder" or "defaultAction" that changed
// on both sides since the last sync.
type ConflictItem struct {
	Key    string `json:"key"`
	Action string `json:"action,omitempty"`
}

// Snapshot fingerprints both sides as a conflict found them, so a choice
// is applied only to the same conflict.
type Snapshot struct {
	Salt   string `json:"salt"`
	Local  string `json:"local"`
	Remote string `json:"remote"`
}

// ConflictError is a sync stopped by conflicts: Sync again with a
// Resolution carrying Snapshot and the side to keep.
type ConflictError struct {
	Items    []ConflictItem
	Snapshot Snapshot
}

func (e *ConflictError) Error() string { return "webdav: conflict" }

// The sides a Resolution may keep.
const (
	PreferLocal  = "local"
	PreferRemote = "remote"
)

// Resolution settles the conflicts of a ConflictError.
type Resolution struct {
	Preference string // PreferLocal or PreferRemote
	Snapshot   Snapshot
}

// Connection is where and how to sync. URL is a WebDAV directory (the
// file goes in its "nextai-translator/" folder) or, as earlier versions
// took, a complete .json file URL.
type Connection struct {
	URL        string
	Username   string
	Password   string
	Passphrase string
}

// Baseline is what the last sync saw, by fingerprint, for three-way merges.
type Baseline struct {
	Salt         string            `json:"salt"`
	Fingerprints map[string]string `json:"fingerprints"`
	ActionOrder  []string          `json:"actionOrder,omitempty"`
}

// MinPassphraseLength is the shortest encryption passphrase, in
// characters after trimming.
const MinPassphraseLength = 12

const (
	maxFileBytes      = 512 * 1024
	requestTimeout    = 15 * time.Second
	settingsDirectory = "nextai-translator/"
	settingsFilename  = "nextai-settings.json"
)

var (
	reSalt        = regexp.MustCompile(`^[A-Za-z0-9+/]{22}==$`)
	reFingerprint = regexp.MustCompile(`^[A-Za-z0-9+/]{43}=$`)
	reNutstoreTag = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)
	reJSONPath    = regexp.MustCompile(`(?i)\.json$`)
)

func (b *Baseline) valid() bool {
	if b == nil || !reSalt.MatchString(b.Salt) || b.Fingerprints == nil {
		return false
	}
	for _, f := range b.Fingerprints {
		if !reFingerprint.MatchString(f) {
			return false
		}
	}
	return true
}

// ParseURL checks a WebDAV address and normalizes it as the Tauri app
// does: HTTPS, or HTTP on this machine only, with no credentials, query
// or fragment, and a directory path ending in "/".
func ParseURL(input string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(input))
	if err != nil || u.Host == "" || u.Opaque != "" {
		return nil, &Error{Code: CodeURL}
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	host := u.Hostname()
	loopback := host == "localhost" || host == "127.0.0.1" || host == "::1"
	if u.Scheme != "https" && !(loopback && u.Scheme == "http") ||
		u.User != nil && (u.User.Username() != "" || hasPassword(u.User)) ||
		u.RawQuery != "" || u.Fragment != "" {
		return nil, &Error{Code: CodeURL}
	}
	u.User, u.ForceQuery, u.RawFragment = nil, false, ""
	if p := u.Port(); u.Scheme == "https" && p == "443" || u.Scheme == "http" && p == "80" {
		u.Host = strings.TrimSuffix(u.Host, ":"+p)
	}
	if u.Path == "" {
		u.Path, u.RawPath = "/", ""
	}
	if path := u.EscapedPath(); !strings.HasSuffix(path, "/") && !reJSONPath.MatchString(path) {
		u.Path += "/"
		if u.RawPath != "" {
			u.RawPath += "/"
		}
	}
	return u, nil
}

func hasPassword(u *url.Userinfo) bool { p, _ := u.Password(); return p != "" }

func canUpdateWithETag(etag string, address *url.URL) bool {
	if etag == "" {
		return false
	}
	if strongETag(etag) {
		return true
	}
	// Nutstore sends an unquoted base64url tag and expects it verbatim in
	// If-Match.
	return address.Scheme == "https" && address.Host == "dav.jianguoyun.com" &&
		strings.HasPrefix(address.EscapedPath(), "/dav/") && reNutstoreTag.MatchString(etag)
}

// strongETag matches /^"[\x21\x23-\x7e\x80-\xff]*"$/ against the
// header's bytes, which fetch reads as Latin-1.
func strongETag(tag string) bool {
	if len(tag) < 2 || tag[0] != '"' || tag[len(tag)-1] != '"' {
		return false
	}
	for _, c := range []byte(tag[1 : len(tag)-1]) {
		if c != 0x21 && (c < 0x23 || c > 0x7e) && c < 0x80 {
			return false
		}
	}
	return true
}

// validate checks a connection before any request.
func validate(c Connection) (*url.URL, error) {
	address, err := ParseURL(c.URL)
	if err != nil {
		return nil, err
	}
	if utf8.RuneCountInString(strings.TrimSpace(c.Passphrase)) < MinPassphraseLength {
		return nil, &Error{Code: CodePassphrase}
	}
	if strings.Contains(c.Username, ":") || c.Username == "" && c.Password != "" {
		return nil, &Error{Code: CodeCredentials}
	}
	return address, nil
}

// fileURL is where the settings file is, and the folder to create for it
// when the address is a directory.
func fileURL(address *url.URL) (file, collection string) {
	href := address.String()
	if strings.HasSuffix(address.EscapedPath(), "/") {
		collection = href + settingsDirectory
		return collection + settingsFilename, collection
	}
	return href, ""
}

type request struct {
	client *http.Client
	conn   Connection
}

// do sends one request with the timeout and turns a failure to reach the
// server into a network or timeout Error; handle reads the response.
func (r request) do(ctx context.Context, method, target string, header http.Header, body []byte, handle func(*http.Response) error) error {
	ctx, cancel := context.WithTimeoutCause(ctx, requestTimeout, errTimeout)
	defer cancel()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return &Error{Code: CodeNetwork}
	}
	for k, v := range header {
		req.Header[k] = v
	}
	if r.conn.Username != "" {
		req.SetBasicAuth(r.conn.Username, r.conn.Password)
	}
	client := *r.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return errRedirect }
	resp, err := client.Do(req)
	if err == nil {
		defer resp.Body.Close()
		err = handle(resp)
	}
	var syncErr *Error
	switch {
	case err == nil:
		return nil
	case errors.As(err, &syncErr):
		return err
	case errors.Is(context.Cause(ctx), errTimeout):
		return &Error{Code: CodeTimeout}
	}
	return &Error{Code: CodeNetwork}
}

var (
	errTimeout  = errors.New("timeout")
	errRedirect = errors.New("redirect")
)

func readFile(resp *http.Response) (string, error) {
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxFileBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxFileBytes {
		return "", &Error{Code: CodeSize}
	}
	return strings.ToValidUTF8(string(data), "�"), nil
}

// syncOptions are synchronizeSettings' options in webdav-sync.ts.
type syncOptions struct {
	conn       Connection
	client     *http.Client
	readLocal  func() (map[string]any, error)
	writeLocal func(changes) error
	baseline   *Baseline
	resolution *Resolution
}

type remoteFile struct {
	settings map[string]any // nil when there is no file
	etag     *string
}

func getRemote(ctx context.Context, r request, file, collection string) (remoteFile, error) {
	var out remoteFile
	err := r.do(ctx, http.MethodGet, file, nil, nil, func(resp *http.Response) error {
		switch s := resp.StatusCode; {
		// Nutstore answers 409 while the app's folder does not exist.
		case s == 404 || s == 410 || collection != "" && s == 409:
			return nil
		case s == 409:
			return &Error{Code: CodeMissingFolder, Status: s}
		case s == 401:
			return &Error{Code: CodeUnauthorized, Status: s}
		case s != 200:
			return &Error{Code: CodeHTTP, Status: s}
		}
		body, err := readFile(resp)
		if err != nil {
			return err
		}
		if out.settings, err = decryptSettings(body, r.conn.Passphrase); err != nil {
			return err
		}
		if tags := resp.Header.Values("Etag"); len(tags) > 0 {
			tag := strings.Join(tags, ", ")
			out.etag = &tag
		}
		return nil
	})
	return out, err
}

// synchronize is synchronizeSettings in webdav-sync.ts: it reads the
// remote file, merges it with this device's settings, uploads the result
// when it differs, applies the changes here, and returns the new baseline.
func synchronize(ctx context.Context, o syncOptions) (*Baseline, error) {
	address, err := validate(o.conn)
	if err != nil {
		return nil, err
	}
	file, collection := fileURL(address)
	r := request{client: o.client, conn: o.conn}
	local, err := o.readLocal()
	if err != nil {
		return nil, err
	}
	remote, err := getRemote(ctx, r, file, collection)
	if err != nil {
		return nil, err
	}

	var salt string
	switch {
	case o.baseline != nil:
		salt = o.baseline.Salt
	case o.resolution != nil:
		salt = o.resolution.Snapshot.Salt
	default:
		salt = encodeBase64(randomBytes(16))
	}
	fp, err := fingerprinter(o.conn.Passphrase, salt)
	if err != nil {
		return nil, &Error{Code: CodeConflictChanged}
	}
	seen := map[string]any{"etag": nil}
	if remote.settings != nil {
		seen["remote"] = remote.settings
	}
	if remote.etag != nil {
		seen["etag"] = *remote.etag
	}
	snapshot := Snapshot{Salt: salt, Local: fp(local), Remote: fp(seen)}
	if o.resolution != nil && o.resolution.Snapshot != snapshot {
		return nil, &Error{Code: CodeConflictChanged}
	}
	preference := ""
	if o.resolution != nil {
		preference = o.resolution.Preference
	}
	m := mergeSettings(local, remote.settings, fp, o.baseline, preference)
	if len(m.conflicts) > 0 && o.resolution == nil {
		return nil, &ConflictError{Items: m.conflicts, Snapshot: snapshot}
	}

	localChanged := func() error {
		again, err := o.readLocal()
		if err != nil {
			return err
		}
		if !equal(local, again) {
			return &Error{Code: CodeLocalChanged}
		}
		return nil
	}
	if err := localChanged(); err != nil {
		return nil, err
	}
	if remote.settings == nil || !equal(remote.settings, m.merged) {
		if err := upload(ctx, r, address, file, collection, remote, m.merged); err != nil {
			return nil, err
		}
	}
	if !m.changes.empty() {
		if err := localChanged(); err != nil {
			return nil, err
		}
		if err := o.writeLocal(m.changes); err != nil {
			return nil, err
		}
	}
	return &Baseline{Salt: salt, Fingerprints: m.fingerprints, ActionOrder: m.actionOrder}, nil
}

func upload(ctx context.Context, r request, address *url.URL, file, collection string, remote remoteFile, merged map[string]any) error {
	etag := ""
	if remote.etag != nil {
		etag = *remote.etag
	}
	// An existing file may only be replaced with an exact version match.
	if remote.settings != nil && !canUpdateWithETag(etag, address) {
		return &Error{Code: CodeETag}
	}
	body, err := encryptSettings(merged, r.conn.Passphrase)
	if err != nil {
		return &Error{Code: CodeStorage}
	}
	if len(body) > maxFileBytes {
		return &Error{Code: CodeSize}
	}
	header := http.Header{"Content-Type": {"application/json"}}
	if etag != "" {
		header["If-Match"] = []string{etag}
	} else {
		header["If-None-Match"] = []string{"*"}
	}
	status := func(method, target string, h http.Header, body []byte) (int, error) {
		var code int
		err := r.do(ctx, method, target, h, body, func(resp *http.Response) error {
			code = resp.StatusCode
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxFileBytes))
			return nil
		})
		return code, err
	}
	code, err := status(http.MethodPut, file, header, []byte(body))
	if err != nil {
		return err
	}
	if remote.settings == nil && collection != "" && (code == 404 || code == 409) {
		created, err := status("MKCOL", collection, http.Header{}, nil)
		if err != nil {
			return err
		}
		if created == 401 {
			return &Error{Code: CodeUnauthorized, Status: created}
		}
		// A concurrent client may already have created the folder.
		if created != 201 && created != 200 && created != 204 && created != 405 {
			if created == 404 || created == 409 {
				return &Error{Code: CodeMissingFolder, Status: created}
			}
			return &Error{Code: CodeCreateFolder, Status: created}
		}
		if code, err = status(http.MethodPut, file, header, []byte(body)); err != nil {
			return err
		}
	}
	switch {
	case code == 401:
		return &Error{Code: CodeUnauthorized, Status: code}
	case code == 409 || collection != "" && code == 404:
		return &Error{Code: CodeMissingFolder, Status: code}
	case code == 412:
		return &Error{Code: CodeRemoteChanged, Status: code}
	case code != 200 && code != 201 && code != 204:
		return &Error{Code: CodeHTTP, Status: code}
	}
	return nil
}
