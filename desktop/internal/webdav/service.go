// Package webdav syncs the settings and custom actions through a WebDAV
// server, in the format and by the rules of the Tauri app (v0.6.62) and
// the browser extension, so all of them can share one file.
//
// The file is <directory>/nextai-translator/nextai-settings.json (or a
// .json URL given in full), encrypted with AES-256-GCM under a PBKDF2 key
// from the passphrase. Each sync merges three ways against the last
// synced state (the Baseline): a value changed on one side wins, and one
// changed on both sides stops the sync with a *ConflictError until the
// user picks a side. Device settings such as hotkeys never leave the
// device.
//
// The API, for the settings screen and main:
//
//	svc := webdav.NewService(cfg, data)
//	err := svc.Test(ctx, conn)               // reach the server and read the file, change nothing
//	err := svc.Sync(ctx, conn, interval, res) // sync now; interval > 0 also schedules (3, 15, 30 or 60 minutes)
//	err := svc.SetInterval(minutes)          // change the schedule, 0 turns it off
//	st := svc.Status()                       // URL, schedule, last success, last scheduled failure
//	svc.OnChange(func(State) { … })          // after each change of Status
//	svc.Start()                              // run the schedule, checked every 30 seconds
//	svc.Stop()                               // stop it and wait for a sync under way
//
// Errors are *Error, with a Code constant and an HTTP Status, or
// *ConflictError; pass its Snapshot back in a Resolution to keep one side.
package webdav

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/nextai-translator/nextai-translator/desktop/internal/settings"
	"github.com/nextai-translator/nextai-translator/desktop/internal/store"
)

// Intervals are the minutes a schedule may run every.
var Intervals = []int{3, 15, 30, 60}

// StateKey is where the state is kept, the key the Tauri app keeps it under.
const StateKey = "nextai-translator.webdav"

const tick = 30 * time.Second

// State is the device's sync state (WebDAVSyncState in
// src/common/webdav-schedule.ts). Schedule holds the password and the
// passphrase the scheduled syncs use.
type State struct {
	URL         string    `json:"url"`
	Username    string    `json:"username"`
	Baseline    *Baseline `json:"baseline,omitempty"`
	Schedule    *Schedule `json:"schedule,omitempty"`
	LastSuccess int64     `json:"lastSuccess,omitempty"` // Unix ms
	Failure     *Failure  `json:"failure,omitempty"`     // of the last scheduled sync
}

// Schedule is an active schedule.
type Schedule struct {
	Interval   int    `json:"interval"` // minutes, one of Intervals
	Password   string `json:"password"`
	Passphrase string `json:"passphrase"`
	NextRunAt  int64  `json:"nextRunAt"` // Unix ms
}

// Failure is why the last scheduled sync failed: an Error code, or
// CodeConflict or CodeStorage.
type Failure struct {
	Code   string `json:"code"`
	Status int    `json:"status,omitempty"`
}

// Service runs the syncs of one device; one runs at a time.
type Service struct {
	cfg  *settings.Store
	data *store.Store
	// Client sends the requests; set it before the first sync.
	Client *http.Client
	now    func() time.Time

	lock sync.Mutex // held for a whole sync, as navigator.locks does

	mu        sync.Mutex
	listeners []func(State)
	cancel    context.CancelFunc
	done      chan struct{}
}

// NewService syncs the settings in cfg and the actions in data, and
// keeps its state in data.
func NewService(cfg *settings.Store, data *store.Store) *Service {
	return &Service{cfg: cfg, data: data, Client: &http.Client{}, now: time.Now}
}

// Hold takes the lock a sync holds while it runs, as the settings form's
// save does through withWebDAVLock, waiting for a sync running if wait is
// set, else failing; release lets it go.
func (s *Service) Hold(wait bool) (release func(), ok bool) {
	if wait {
		s.lock.Lock()
	} else if !s.lock.TryLock() {
		return nil, false
	}
	return s.lock.Unlock, true
}

// Status returns the saved state.
func (s *Service) Status() State {
	st, _ := s.load()
	return st
}

// OnChange calls fn with the state after each change.
func (s *Service) OnChange(fn func(State)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listeners = append(s.listeners, fn)
}

// load reads the state, checking it as the Tauri app's
// readLegacyWebDAVState does: a state without a URL and a username is
// none, and a malformed baseline, schedule or failure is left out.
func (s *Service) load() (State, bool) {
	var st State
	var saved map[string]json.RawMessage
	if json.Unmarshal([]byte(s.data.GetItem(StateKey)), &saved) != nil ||
		json.Unmarshal(saved["url"], &st.URL) != nil || json.Unmarshal(saved["username"], &st.Username) != nil {
		return State{}, false
	}
	var b Baseline
	if json.Unmarshal(saved["baseline"], &b) == nil && b.valid() {
		st.Baseline = &b
	}
	var sc Schedule
	if json.Unmarshal(saved["schedule"], &sc) == nil && slices.Contains(Intervals, sc.Interval) {
		st.Schedule = &sc
	}
	var last float64
	if json.Unmarshal(saved["lastSuccess"], &last) == nil {
		st.LastSuccess = int64(last)
	}
	var f Failure
	if json.Unmarshal(saved["failure"], &f) == nil && f.Code != "" {
		st.Failure = &f
	}
	return st, true
}

func (s *Service) save(st State) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := s.data.SetItem(StateKey, string(data)); err != nil {
		return err
	}
	s.mu.Lock()
	listeners := slices.Clone(s.listeners)
	s.mu.Unlock()
	for _, fn := range listeners {
		fn(st)
	}
	return nil
}

func (s *Service) nextRun(minutes int) int64 {
	return s.now().UnixMilli() + int64(minutes)*60_000
}

// Test reaches the server and reads the settings file, if there is one,
// with the passphrase; it changes nothing on either side. A missing file
// or app folder is fine: the first sync creates them.
func (s *Service) Test(ctx context.Context, conn Connection) error {
	address, err := validate(conn)
	if err != nil {
		return err
	}
	file, collection := fileURL(address)
	_, err = getRemote(ctx, request{client: s.Client, conn: conn}, file, collection)
	return err
}

// Sync syncs now with conn, and fails with an *Error or a
// *ConflictError. With an interval of 3, 15, 30 or 60 minutes it then
// schedules syncs with conn; with 0 a schedule stays as it is, and conn
// must then be the schedule's own (else CodeLocalChanged). res, from a
// *ConflictError, keeps one side of its conflicts.
func (s *Service) Sync(ctx context.Context, conn Connection, interval int, res *Resolution) error {
	if interval != 0 && !slices.Contains(Intervals, interval) {
		return errors.New("webdav: interval must be 0, 3, 15, 30 or 60 minutes")
	}
	address, err := validate(conn)
	if err != nil {
		return err
	}
	s.lock.Lock()
	defer s.lock.Unlock()
	current, _ := s.load()
	active := current.Schedule
	if active != nil && (current.URL != address.String() || current.Username != conn.Username ||
		active.Password != conn.Password || active.Passphrase != conn.Passphrase) {
		return &Error{Code: CodeLocalChanged}
	}
	baseline, err := s.sync(ctx, conn, current, res)
	if err != nil {
		var syncErr *Error
		var conflict *ConflictError
		if errors.As(err, &syncErr) || errors.As(err, &conflict) {
			return err
		}
		return &Error{Code: CodeStorage}
	}
	next := active
	if interval != 0 {
		next = &Schedule{Interval: interval, Password: conn.Password, Passphrase: conn.Passphrase, NextRunAt: s.nextRun(interval)}
	}
	if err := s.save(State{URL: address.String(), Username: conn.Username, Baseline: baseline, Schedule: next,
		LastSuccess: s.now().UnixMilli()}); err != nil {
		return &Error{Code: CodeStorage}
	}
	return nil
}

// SetInterval changes how often the schedule runs, or turns it off with
// 0, which also clears the last failure. Without a schedule it does
// nothing: Sync starts one.
func (s *Service) SetInterval(minutes int) error {
	if minutes != 0 && !slices.Contains(Intervals, minutes) {
		return errors.New("webdav: interval must be 0, 3, 15, 30 or 60 minutes")
	}
	s.lock.Lock()
	defer s.lock.Unlock()
	current, _ := s.load()
	if current.Schedule == nil {
		return nil
	}
	if minutes == 0 {
		current.Schedule, current.Failure = nil, nil
	} else {
		sc := *current.Schedule
		sc.Interval, sc.NextRunAt = minutes, s.nextRun(minutes)
		current.Schedule = &sc
	}
	return s.save(current)
}

// sync runs one sync with the baseline saved for the same address and
// user (syncWebDAV).
func (s *Service) sync(ctx context.Context, conn Connection, saved State, res *Resolution) (*Baseline, error) {
	address, err := validate(conn)
	if err != nil {
		return nil, err
	}
	var baseline *Baseline
	if saved.URL == address.String() && saved.Username == conn.Username {
		baseline = saved.Baseline
	}
	return synchronize(ctx, syncOptions{
		conn: conn, client: s.Client, baseline: baseline, resolution: res,
		readLocal: s.readLocal, writeLocal: s.writeLocal,
	})
}

// runScheduled runs the scheduled sync when it is due, unless a sync is
// already under way (runScheduledWebDAV).
func (s *Service) runScheduled(ctx context.Context) {
	if !s.lock.TryLock() {
		return
	}
	defer s.lock.Unlock()
	saved, _ := s.load()
	if saved.Schedule == nil || saved.Schedule.NextRunAt > s.now().UnixMilli() {
		return
	}
	sc := *saved.Schedule
	sc.NextRunAt = s.nextRun(sc.Interval)
	conn := Connection{URL: saved.URL, Username: saved.Username, Password: sc.Password, Passphrase: sc.Passphrase}
	result := saved
	result.Schedule = &sc
	baseline, err := s.sync(ctx, conn, saved, nil)
	if ctx.Err() != nil {
		return // stopped: the next start runs it again
	}
	var conflict *ConflictError
	var syncErr *Error
	switch {
	case err == nil:
		result.Baseline, result.LastSuccess, result.Failure = baseline, s.now().UnixMilli(), nil
	case errors.As(err, &conflict):
		result.Failure = &Failure{Code: CodeConflict}
	case errors.As(err, &syncErr):
		result.Failure = &Failure{Code: syncErr.Code, Status: syncErr.Status}
	default:
		result.Failure = &Failure{Code: CodeStorage}
	}
	_ = s.save(result)
}

// Start runs the scheduled syncs: now, and then every 30 seconds it syncs
// when the schedule is due. It does nothing while there is no schedule.
func (s *Service) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	s.cancel, s.done = cancel, done
	go func() {
		defer close(done)
		t := time.NewTicker(tick)
		defer t.Stop()
		for {
			s.runScheduled(ctx)
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

// Stop stops the schedule Start runs, cancelling a scheduled sync under
// way, and waits for it to end.
func (s *Service) Stop() {
	s.mu.Lock()
	cancel, done := s.cancel, s.done
	s.cancel, s.done = nil, nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

// readLocal is this device's snapshot: the synced settings as saved, and
// the actions as sync carries them.
func (s *Service) readLocal() (map[string]any, error) {
	values := s.cfg.RawValues(append(slices.Clone(settingKeys), "defaultTranslateMode"))
	mode := values["defaultTranslateMode"]
	delete(values, "defaultTranslateMode")
	local := map[string]any{}
	for k, v := range values {
		if v != nil {
			local[k] = v
		}
	}
	actions, def := s.data.SyncedActions(mode)
	local["actionSettings"] = map[string]any{"actions": actions, "defaultAction": def}
	snapshot, _ := normalize(local).(map[string]any)
	if snapshot == nil {
		return nil, errors.New("webdav: unreadable settings")
	}
	return snapshot, nil
}

// writeLocal applies a sync's changes (applyWebDAVChanges).
func (s *Service) writeLocal(c changes) error {
	values := c.values
	if a := c.actions; a != nil {
		sc := store.SyncChanges{Actions: a.actions, DeletedIDs: a.deletedIDs}
		for _, e := range a.expected {
			m, _ := e.(map[string]any)
			sc.Expected = append(sc.Expected, m)
		}
		if !isUndefined(a.defaultAction) {
			sc.HasDefault = true
			if id, ok := a.defaultAction.(string); ok {
				sc.DefaultAction = &id
			}
		}
		mode, set, err := s.data.ApplySyncedActions(sc)
		if errors.Is(err, store.ErrActionsChanged) {
			return &Error{Code: CodeLocalChanged}
		}
		if err != nil {
			return err
		}
		if set {
			values = maps.Clone(values)
			if values == nil {
				values = map[string]any{}
			}
			values["defaultTranslateMode"] = nil
			if mode != nil {
				values["defaultTranslateMode"] = *mode
			}
		}
	}
	if len(values) == 0 {
		return nil
	}
	return s.cfg.SetRaw(values)
}
