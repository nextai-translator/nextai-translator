package store

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strconv"
)

// SyncKey is the id settings sync gives the action (actionSyncId in
// src/common/webdav-action-settings.ts): "mode:<mode>" for a built-in,
// the action's SyncID, or "custom:<createdAt>:<id>" for one made before
// sync ids existed.
func (a Action) SyncKey() string {
	switch {
	case a.Mode != "":
		return "mode:" + a.Mode
	case a.SyncID != "":
		return a.SyncID
	}
	return "custom:" + a.CreatedAt + ":" + strconv.FormatInt(a.ID, 10)
}

func newCustomSyncID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("custom:%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// syncTextFields are the optional text fields a synced record may carry as
// an empty string.
var syncTextFields = []string{"icon", "rolePrompt", "commandPrompt", "apiModel"}

// SyncRecord is the action as settings sync carries it (getActionSettings):
// its fields without id, idx and the timestamps, and its SyncKey.
func (a Action) SyncRecord() map[string]any {
	r := map[string]any{"name": a.Name, "syncId": a.SyncKey()}
	text := map[string]string{
		"icon": a.Icon, "rolePrompt": a.RolePrompt, "commandPrompt": a.CommandPrompt, "apiModel": a.APIModel,
		"mode": a.Mode, "provider": a.Provider, "outputRenderingFormat": a.OutputRenderingFormat, "thinkingLevel": a.ThinkingLevel,
	}
	for k, v := range text {
		if v != "" || slices.Contains(a.SyncEmpty, k) && slices.Contains(syncTextFields, k) {
			r[k] = v
		}
	}
	if a.Thinking != nil {
		r["thinking"] = *a.Thinking
	}
	return r
}

// actionFromRecord reads a synced record the caller has validated.
func actionFromRecord(r map[string]any) Action {
	str := func(k string) string { v, _ := r[k].(string); return v }
	a := Action{
		Mode: str("mode"), Name: str("name"), Icon: str("icon"), RolePrompt: str("rolePrompt"),
		CommandPrompt: str("commandPrompt"), OutputRenderingFormat: str("outputRenderingFormat"),
		Provider: str("provider"), APIModel: str("apiModel"), ThinkingLevel: str("thinkingLevel"), SyncID: str("syncId"),
	}
	if v, ok := r["thinking"].(bool); ok {
		a.Thinking = &v
	}
	for _, k := range syncTextFields {
		if v, ok := r[k].(string); ok && v == "" {
			a.SyncEmpty = append(a.SyncEmpty, k)
		}
	}
	return a
}

// SyncedActions returns the actions as settings sync carries them, in
// display order, and the sync id of the default action, as
// getActionSettings does: defaultMode is the defaultTranslateMode setting
// as saved (a mode, an action id, "nop", or nil).
func (s *Store) SyncedActions(defaultMode any) ([]map[string]any, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return syncedActions(s.d.Actions, defaultMode)
}

func syncedActions(actions []Action, defaultMode any) ([]map[string]any, string) {
	out := make([]map[string]any, 0, len(actions))
	def := ""
	for _, a := range actions {
		out = append(out, a.SyncRecord())
		key := a.Mode
		if key == "" {
			key = strconv.FormatInt(a.ID, 10)
		}
		if mode, ok := defaultMode.(string); ok && def == "" && key == mode {
			def = a.SyncKey()
		}
	}
	if def == "" {
		if defaultMode == "nop" {
			def = "nop"
		} else {
			def = "mode:" + ModeTranslate
		}
	}
	return out, def
}

// ErrActionsChanged is ApplySyncedActions' answer when the actions are no
// longer the ones the sync read.
var ErrActionsChanged = errors.New("local actions changed during sync")

// SyncChanges is what settings sync merged into the actions
// (ActionSyncChanges in src/common/webdav-action-settings.ts).
type SyncChanges struct {
	// Actions are the validated synced records, in order, each with a
	// distinct syncId.
	Actions []map[string]any
	// DefaultAction is the default's sync id, "nop", or nil for null; it
	// is left as it is unless HasDefault.
	DefaultAction *string
	HasDefault    bool
	// Expected is what SyncedActions returned when the sync read them.
	Expected []map[string]any
	// DeletedIDs are the sync ids of custom actions deleted elsewhere.
	DeletedIDs []string
}

// ApplySyncedActions replaces the actions with the merged ones, as
// applySyncedActions in src/common/internal-services/action.ts does: the
// actions settings sync left out keep their places, synced ones keep their
// local id and creation time, and the custom actions deleted elsewhere go.
// It returns the defaultTranslateMode to save (a mode, an action id, "nop",
// or nil for null) and whether to save one at all.
func (s *Store) ApplySyncedActions(c SyncChanges) (*string, bool, error) {
	ids := map[string]bool{}
	for _, r := range c.Actions {
		id, _ := r["syncId"].(string)
		if id == "" || ids[id] {
			return nil, false, errors.New("invalid synced actions")
		}
		ids[id] = true
	}
	if c.HasDefault && c.DefaultAction != nil && *c.DefaultAction != "nop" && !ids[*c.DefaultAction] {
		return nil, false, errors.New("invalid synced actions")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, _ := syncedActions(s.d.Actions, nil)
	if !sameJSON(current, c.Expected) {
		return nil, false, ErrActionsChanged
	}
	existing := map[string]Action{}
	for _, a := range s.d.Actions {
		existing[a.SyncKey()] = a
	}
	deleted := map[string]bool{}
	for _, id := range c.DeletedIDs {
		deleted[id] = true
	}
	var kept []Action
	reserved := map[int]bool{}
	for _, a := range s.d.Actions {
		key := a.SyncKey()
		if a.Mode == "" && deleted[key] {
			continue
		}
		if !ids[key] {
			// Records sync could not read stay as they are, where they are.
			kept = append(kept, a)
			reserved[a.Idx] = true
		}
	}
	now := s.stamp()
	idx := 0
	synced := make([]Action, len(c.Actions))
	for i, r := range c.Actions {
		a := actionFromRecord(r)
		for reserved[idx] {
			idx++
		}
		a.Idx = idx
		idx++
		if prev, ok := existing[a.SyncKey()]; ok {
			a.ID, a.CreatedAt = prev.ID, prev.CreatedAt
		} else {
			a.ID, a.CreatedAt = s.id(), now
		}
		a.UpdatedAt = now
		synced[i] = a
	}
	all := append(kept, synced...)
	sort.SliceStable(all, func(i, j int) bool { return all[i].Idx < all[j].Idx })
	for i := range all {
		all[i].Idx = i
	}
	s.d.Actions = all
	s.seed()
	if err := s.commit(); err != nil {
		return nil, false, err
	}
	if !c.HasDefault {
		return nil, false, nil
	}
	for _, a := range synced {
		if c.DefaultAction != nil && a.SyncKey() == *c.DefaultAction {
			mode := a.Mode
			if mode == "" {
				mode = strconv.FormatInt(a.ID, 10)
			}
			return &mode, true, nil
		}
	}
	return c.DefaultAction, true, nil
}

// sameJSON compares values as their JSON reads back.
func sameJSON(a, b any) bool {
	norm := func(v any) any {
		data, err := json.Marshal(v)
		if err != nil {
			return nil
		}
		var out any
		_ = json.Unmarshal(data, &out)
		return out
	}
	return reflect.DeepEqual(norm(a), norm(b))
}
