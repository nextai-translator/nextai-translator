package gui

import (
	"context"
	"errors"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/nextai-translator/nextai-translator/desktop/internal/webdav"
)

// syncTab is the Sync tab's index.
const syncTab = 5

// syncState is WebDAVSettings' state.
type syncState struct {
	saved  webdav.State // the service's state, kept up by OnChange
	loaded bool         // saved is read, and the page follows the changes

	// draft holds what was typed over saved; has marks the fields typed.
	draft webdav.Connection
	has   struct{ url, username bool }

	loading  bool
	interval int // the interval of the sync under way, for a conflict's choice

	// The message: one of a failed sync, a conflict, or "synced".
	failed   *webdav.Error
	conflict *webdav.ConflictError
	synced   bool
}

// davWatch is the service the pages follow, so they subscribe once.
var davWatch *webdav.Service

// connection is the connection the page shows and syncs with: the saved
// URL and username unless typed over, and the schedule's password and
// passphrase while one is set, else those typed.
func (st *syncState) connection() webdav.Connection {
	conn := webdav.Connection{URL: st.saved.URL, Username: st.saved.Username}
	if st.has.url {
		conn.URL = st.draft.URL
	}
	if st.has.username {
		conn.Username = st.draft.Username
	}
	if sc := st.saved.Schedule; sc != nil {
		conn.Password, conn.Passphrase = sc.Password, sc.Passphrase
	} else {
		conn.Password, conn.Passphrase = st.draft.Password, st.draft.Passphrase
	}
	return conn
}

// syncMessage is the text of a failure, by its code.
func syncMessage(code string, status int) string {
	n := strconv.Itoa(webdav.MinPassphraseLength)
	switch code {
	case webdav.CodeURL:
		return T("Enter an HTTPS WebDAV directory URL.")
	case webdav.CodeCredentials:
		return T("Enter valid WebDAV credentials.")
	case webdav.CodePassphrase:
		return T("Use an encryption passphrase of at least {{length}} characters.", n)
	case webdav.CodeConflict:
		return T("Some settings changed on both devices. Choose which values to keep for the conflicting settings.")
	case webdav.CodeConflictChanged:
		return T("Settings changed after the conflict was shown. Sync again to review the new conflicts.")
	case webdav.CodeUnauthorized:
		return T("WebDAV rejected the credentials. Check the username and app password.")
	case webdav.CodeMissingFolder:
		return T("Use a WebDAV directory that exists and allows writing, then sync again.")
	case webdav.CodeCreateFolder:
		return T("Could not create the app folder on WebDAV (HTTP {{status}}).", statusText(status))
	case webdav.CodeETag:
		return T("This WebDAV server must return a strong ETag to update an existing settings file.")
	case webdav.CodeFile:
		return T("Unable to read the settings file. Verify the encryption passphrase and file format.")
	case webdav.CodeHTTP:
		return T("WebDAV returned HTTP {{status}}.", statusText(status))
	case webdav.CodeNetwork:
		return T("Unable to reach the WebDAV file. Check the URL and connection.")
	case webdav.CodeTimeout:
		return T("The WebDAV request timed out.")
	case webdav.CodeRemoteChanged:
		return T("The WebDAV file changed during sync. Sync again to load the latest version.")
	case webdav.CodeLocalChanged:
		return T("Local settings changed during sync. Sync again to include the latest changes.")
	case webdav.CodeSize:
		return T("The WebDAV settings file exceeds the size limit.")
	case webdav.CodeStorage:
		return T("Unable to save synced settings on this device.")
	}
	return ""
}

// statusText is how i18next writes an HTTP status: empty when there is
// none.
func statusText(status int) string {
	if status == 0 {
		return ""
	}
	return strconv.Itoa(status)
}

// watchSync reads the service's state and follows its changes. A sync
// that ran on its schedule brings the settings it synced into the form,
// unless the form has changes of its own.
func (a *App) watchSync() {
	st := &a.set.sync
	if st.loaded {
		return
	}
	st.saved, st.loaded = a.WebDAV.Status(), true
	if davWatch == a.WebDAV {
		return
	}
	davWatch = a.WebDAV
	svc := a.WebDAV
	svc.OnChange(func(s webdav.State) {
		a.post(func() {
			st := &a.set.sync
			last := st.saved.LastSuccess
			st.saved = s
			if s.LastSuccess != last && s.LastSuccess != 0 && !st.loading {
				a.syncedSettings()
			}
		})
	})
}

// syncedSettings takes up the settings a sync saved, as the Tauri form's
// applySyncedSettings does. A form with edits keeps them, and the
// language, but the page takes up the theme pulled.
func (a *App) syncedSettings() {
	s := a.Settings.Get()
	if !reflect.DeepEqual(a.set.draft, a.set.base) {
		applyTheme(s)
		return
	}
	a.set.draft, a.set.base = s, s
	ApplyAppearance(s)
	if a.OnSettingsSaved != nil {
		a.set.hotkeyErrs = a.OnSettingsSaved(s)
	}
}

// runSync runs op off the main thread, one at a time, as WebDAVSettings'
// run does; done gets its error on the main thread.
func (a *App) runSync(op func() error, done func()) {
	st := &a.set.sync
	if st.loading {
		return
	}
	st.loading = true
	st.failed, st.conflict, st.synced = nil, nil, false
	go func() {
		err := op()
		a.post(func() {
			st := &a.set.sync
			st.loading = false
			var syncErr *webdav.Error
			var conflict *webdav.ConflictError
			switch {
			case err == nil:
				if done != nil {
					done()
				}
			case errors.As(err, &conflict):
				st.conflict = conflict
			case errors.As(err, &syncErr):
				st.failed = syncErr
			default:
				st.failed = &webdav.Error{Code: webdav.CodeStorage}
			}
			st.saved = a.WebDAV.Status()
		})
	}()
}

// startSync is WebDAVSettings' sync: now, keeping one side of the
// conflict shown when preference is set, then every minutes when set.
func (a *App) startSync(preference string, minutes int) {
	st := &a.set.sync
	conn := st.connection()
	var res *webdav.Resolution
	if preference != "" && st.conflict != nil {
		res = &webdav.Resolution{Preference: preference, Snapshot: st.conflict.Snapshot}
	}
	active := st.saved.Schedule != nil
	svc := a.WebDAV
	a.runSync(func() error {
		return svc.Sync(context.Background(), conn, minutes, res)
	}, func() {
		st := &a.set.sync
		st.interval = minutes
		st.has.url, st.has.username = false, false
		st.draft = webdav.Connection{}
		if minutes == 0 && !active {
			st.draft.Password, st.draft.Passphrase = conn.Password, conn.Passphrase
		}
		st.synced = true
		a.syncedSettings()
	})
	st.interval = minutes
}

// changeSchedule is WebDAVSettings' changeSchedule.
func (a *App) changeSchedule(minutes int) {
	svc := a.WebDAV
	a.runSync(func() error { return svc.SetInterval(minutes) }, func() {
		st := &a.set.sync
		st.draft, st.has.url, st.has.username = webdav.Connection{}, false, false
	})
}

// syncSettings is WebDAVSettings: the connection, the interval, Sync now,
// and what the last sync said.
func (a *App) syncSettings(c *ui.Context, p palette) {
	if a.WebDAV == nil {
		return
	}
	a.watchSync()
	if a.set.reveal == nil {
		a.set.reveal = map[string]bool{}
	}
	st := &a.set.sync
	schedule := st.saved.Schedule
	conn := st.connection()
	formDirty := !reflect.DeepEqual(a.set.draft, a.set.base)
	inputsDisabled := st.loading || schedule != nil
	syncDisabled := formDirty

	field := func(key, label string, value string, secret bool, placeholder string, cap *caption, set func(string)) {
		settingsRow(c, p, key, label, rowOpts{cap: cap}, func() {
			v := value
			var r *bool
			reveal := a.set.reveal[key]
			if secret {
				r = &reveal
			}
			rowInputD(c, p, key, &v, secret, r, placeholder, inputsDisabled)
			a.set.reveal[key] = reveal
			if v != value {
				st.failed, st.conflict, st.synced = nil, nil, false
				set(v)
			}
		})
	}
	ui.Column(c.Key("webdav")).Label(T("WebDAV Sync")).Children(func() {
		settingsGroup(c, p, "webdav-connection", "", func() {
			field("webdav-url", T("WebDAV URL"), conn.URL, false, "https://dav.jianguoyun.com/dav/", nil, func(v string) {
				st.draft.URL, st.has.url = v, true
			})
			field("webdav-username", T("Username"), conn.Username, false, "", nil, func(v string) {
				st.draft.Username, st.has.username = v, true
			})
			field("webdav-password", T("Password"), conn.Password, true, "", nil, func(v string) {
				st.draft.Password = v
			})
			field("webdav-passphrase", T("Encryption passphrase"), conn.Passphrase, true, "",
				plain(T("Use the same passphrase of at least {{length}} characters on each device to protect API keys and settings.",
					strconv.Itoa(webdav.MinPassphraseLength))), func(v string) {
					st.draft.Passphrase = v
				})
		})
		settingsGroup(c, p, "webdav-schedule", "", func() {
			settingsRow(c, p, "webdav-interval", T("Automatic sync interval"), rowOpts{
				cap: plain(T("Automatic sync stores your WebDAV password and encryption passphrase in this device’s app or browser profile.")),
			}, func() {
				opts := []segOpt{{id: "", label: T("Off")}}
				for _, m := range webdav.Intervals {
					label := T("{{minutes}} min", strconv.Itoa(m))
					if m == 60 {
						label = T("1 hour")
					}
					opts = append(opts, segOpt{id: strconv.Itoa(m), label: label})
				}
				cur := ""
				if schedule != nil {
					cur = strconv.Itoa(schedule.Interval)
				}
				disabled := st.loading || (schedule == nil && syncDisabled)
				if segmentedD(c, p, "interval", &cur, opts, T("Automatic sync interval"), disabled) {
					m, _ := strconv.Atoi(cur)
					if schedule != nil {
						a.changeSchedule(m)
					} else {
						a.startSync("", m)
					}
				}
			})
		})
		a.syncFooter(c, p, schedule, formDirty, syncDisabled)
	})
}

// syncFooter is what follows the groups: the last sync and Sync now, then
// the paragraphs, whose 1em margins collapse as the page's do.
func (a *App) syncFooter(c *ui.Context, p palette, schedule *webdav.Schedule, formDirty, syncDisabled bool) {
	st := &a.set.sync
	// The .actions row: its text at .95em on a 1.25 line, the last sync
	// in a <p> at .85em of it, Sync now at its right.
	ui.Row(c.Key("webdav-actions")).Wrap().Justify(ui.SpaceBetween).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Column(c).Children(func() {
			if schedule != nil && st.saved.LastSuccess != 0 {
				const size = ctlFont * .85
				t := lastSyncTime(a.Languages(), time.UnixMilli(st.saved.LastSuccess).Local())
				plainText(ui.Text(c, T("Last successful sync: {{time}}", t))).Margin(size, 0).FontSize(size).
					LineHeight(ctlLH).TextColor(p.text).Wrap()
			}
		})
		if actionButton(c, p, "sync-now", T("Sync now"), syncDisabled || st.loading, st.loading).Clicked() {
			a.startSync("", 0)
		}
	})
	var status string
	switch {
	case st.conflict != nil:
		status = syncMessage(webdav.CodeConflict, 0)
	case st.failed != nil:
		status = syncMessage(st.failed.Code, st.failed.Status)
	case st.saved.Failure != nil && st.saved.Failure.Code == webdav.CodeConflict:
		status = T("Automatic sync found a conflict. Select Sync now to review it.")
	case st.saved.Failure != nil:
		status = syncMessage(st.saved.Failure.Code, st.saved.Failure.Status)
	case schedule == nil && st.synced:
		status = T("Settings synced.")
	}
	para := func(key, text string) ui.Element {
		return plainText(ui.Text(c.Key(key), text)).Margin(14, 0, 0, 0).FontSize(14).LineHeight(1.6).TextColor(p.text).Wrap()
	}
	if formDirty {
		para("webdav-dirty", T("Save your settings before syncing.")).TextColor(p.secondary)
	}
	if status != "" {
		para("webdav-status", status).Role(ui.RoleStatus)
	} else {
		// The empty <p role=status>, its margins collapsed into the others'.
		ui.Box(c.Key("webdav-status")).Role(ui.RoleStatus)
	}
	if st.conflict != nil {
		ui.Column(c.Key("webdav-conflicts")).Margin(14, 0, 0, 0).Children(func() {
			for _, it := range st.conflict.Items {
				text := it.Key
				if it.Action != "" {
					text = T("Action: {{name}} ({{key}})", it.Action, strings.TrimPrefix(it.Key, "action:"))
				}
				// A <li> of the <ul>: its disc 40 in, its text after it.
				ui.Row(c.Key(it.Key)).Padding(0, 0, 0, 40).Children(func() {
					plainText(ui.Text(c, "•")).Absolute().Left(24).FontSize(14).LineHeight(1.6).TextColor(p.text)
					plainText(ui.Text(c, text)).FontSize(14).LineHeight(1.6).TextColor(p.text).Wrap().Shrink(1).MinWidth(0)
				})
			}
		})
		ui.Row(c.Key("webdav-resolve")).Margin(14, 0, 0, 0).Wrap().Gap(8).Children(func() {
			off := formDirty || st.loading
			if actionButton(c, p, "keep-local", T("Keep local changes"), off, false).Clicked() {
				a.startSync(webdav.PreferLocal, st.interval)
			}
			if actionButton(c, p, "keep-remote", T("Keep WebDAV changes"), off, false).Clicked() {
				a.startSync(webdav.PreferRemote, st.interval)
			}
		})
		return
	}
	// The last <p>'s bottom margin, inside the div's padding.
	ui.Box(c).Height(14)
}

// actionButton is Base Web's compact primary button as .actions sizes it:
// 30 tall, 10 in, radius 8, at .95em on a 1.25 line. Loading, it keeps
// its width and shows a spinner in place of its label.
func actionButton(c *ui.Context, p palette, key, label string, disabled, loading bool) ui.Element {
	bg, fg := p.primaryBg, p.primaryFg
	if disabled {
		bg, fg = disabledFill(p), disabledText(p)
	}
	b := ui.Row(c.Key(key)).Height(ctlSize).Padding(0, 10).Radius(8).AlignItems(ui.Center).Justify(ui.Center).
		Background(bg).TextColor(fg).Role(ui.RoleButton).Label(label).Busy(loading)
	if disabled {
		b.Disabled(true).DimDisabled(false)
	} else {
		b.Cursor(ui.CursorPointer).Focusable()
		bwPrimary(b, p, loading)
	}
	b.Children(func() {
		if loading {
			w, _ := c.MeasureText(0, ui.Span{Text: label, Size: ctlFont, Weight: 500})
			ui.Row(c).Width(w).Height(ctlFont * ctlLH).Center().Children(func() {
				loadingSpinner(c, p)
			})
			return
		}
		plainText(ui.Text(c, label)).LetterSpacing(0).FontSize(ctlFont).FontWeight(500).LineHeight(ctlLH).SingleLine()
	})
	return b
}

// loadingSpinner is Base Web's button spinner: a 12 ring of 2, its top
// quarter contentStateDisabled and the rest borderOpaque, turning once
// in 0.7s, linear.
func loadingSpinner(c *ui.Context, p palette) {
	const period = 700
	turn := float32(c.Now().UnixMilli()%period) / period * 2 * math.Pi
	c.After(time.Second / 60)
	ring, top := borderOpaque(p), disabledText(p)
	ui.Box(c).Size(12, 12).Shrink(0).Draw(func(pt *ui.Painter, r ui.Rect) {
		cx, cy, rad := r.X+r.W/2, r.Y+r.H/2, r.W/2-1
		arc := func(from, to float32, col ui.Color) {
			var pts [][2]float32
			for i := 0; i <= 24; i++ {
				a := float64(turn + from + (to-from)*float32(i)/24)
				pts = append(pts, [2]float32{cx + rad*float32(math.Cos(a)), cy + rad*float32(math.Sin(a))})
			}
			pt.StrokePolyline(pts, 2, col)
		}
		arc(-math.Pi/4, 2*math.Pi-3*math.Pi/4, ring)
		arc(-3*math.Pi/4, -math.Pi/4, top)
	})
}
