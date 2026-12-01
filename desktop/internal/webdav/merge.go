package webdav

import (
	"maps"
	"reflect"
	"slices"
	"strings"
)

// undefinedValue stands for JavaScript's undefined where it differs from
// null: a default action that is absent rather than cleared.
type undefinedValue struct{}

var undefined any = undefinedValue{}

func isUndefined(v any) bool { _, ok := v.(undefinedValue); return ok }

// equal is underscore's isEqual for values read from JSON.
func equal(a, b any) bool { return reflect.DeepEqual(a, b) }

// changes are what a sync applies to this device (SettingsChanges).
type changes struct {
	// values are the settings to save; nil saves null.
	values map[string]any
	// actions, when set, replace the actions.
	actions *actionChanges
}

func (c changes) empty() bool { return len(c.values) == 0 && c.actions == nil }

// actionChanges is ActionSyncChanges in webdav-action-settings.ts.
type actionChanges struct {
	actions []map[string]any
	// defaultAction is a sync id, "nop", nil for null, or undefined to
	// leave the default action as it is.
	defaultAction any
	expected      []any
	deletedIDs    []string
}

type mergeResult struct {
	merged       map[string]any
	changes      changes
	conflicts    []ConflictItem
	fingerprints map[string]string
	actionOrder  []string
}

// orderedSet is a JavaScript Set of strings: it iterates in insertion
// order.
type orderedSet struct {
	keys []string
	has  map[string]bool
}

func newSet(lists ...[]string) *orderedSet {
	s := &orderedSet{has: map[string]bool{}}
	for _, l := range lists {
		for _, k := range l {
			s.add(k)
		}
	}
	return s
}

func (s *orderedSet) add(k string) {
	if !s.has[k] {
		s.has[k] = true
		s.keys = append(s.keys, k)
	}
}

func (s *orderedSet) remove(k string) {
	if s.has[k] {
		delete(s.has, k)
		s.keys = slices.DeleteFunc(s.keys, func(x string) bool { return x == k })
	}
}

// actionMap is a JavaScript Map from sync id to action record.
type actionMap struct {
	*orderedSet
	values map[string]map[string]any
}

func newActionMap() actionMap { return actionMap{newSet(), map[string]map[string]any{}} }

func (m actionMap) set(k string, v map[string]any) { m.add(k); m.values[k] = v }

func (m actionMap) list() []any {
	out := make([]any, 0, len(m.keys))
	for _, k := range m.keys {
		out = append(out, m.values[k])
	}
	return out
}

type actionCollection struct {
	actions       []any
	defaultAction any // undefined when absent
}

func readActionCollection(v any, present bool) *actionCollection {
	m, ok := v.(map[string]any)
	if !present || !ok {
		return nil
	}
	list, ok := m["actions"].([]any)
	if !ok {
		return nil
	}
	def, ok := m["defaultAction"]
	if !ok {
		def = undefined
	}
	return &actionCollection{actions: list, defaultAction: def}
}

func actionID(v any) (string, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return "", false
	}
	id, ok := m["syncId"].(string)
	return id, ok
}

func indexActions(actions []any) (actionMap, *orderedSet) {
	supported, seen, unsupported := newActionMap(), newSet(), newSet()
	for _, a := range actions {
		id, ok := actionID(a)
		if !ok {
			continue
		}
		if seen.has[id] || !isSyncedAction(a) {
			unsupported.add(id)
			supported.remove(id)
			delete(supported.values, id)
		} else {
			supported.set(id, a.(map[string]any))
		}
		seen.add(id)
	}
	return supported, unsupported
}

// mergeSettings is mergeSettings in webdav-merge.ts: it merges the local
// and remote snapshots key by key and action by action against the last
// synced fingerprints, and lists the values both sides changed.
func mergeSettings(local, remote map[string]any, fp func(any) string, baseline *Baseline, preference string) mergeResult {
	merged := maps.Clone(remote)
	if merged == nil {
		merged = map[string]any{}
	}
	for _, k := range deviceKeys {
		delete(merged, k)
	}
	r := mergeResult{merged: merged, changes: changes{values: map[string]any{}}, fingerprints: map[string]string{}}
	previous := func(key string) (string, bool) {
		if baseline == nil {
			return "", false
		}
		v, ok := baseline.Fingerprints[key]
		return v, ok
	}
	choose := func(item ConflictItem, left, right, initial any) any {
		base, ok := previous(item.Key)
		if !ok {
			base = fp(initial)
		}
		if equal(left, right) || fp(left) == base {
			return right
		}
		if fp(right) == base {
			return left
		}
		r.conflicts = append(r.conflicts, item)
		if preference == PreferLocal {
			return left
		}
		return right
	}

	for _, key := range settingKeys {
		left := local[key] // a missing value reads as null
		right, has := remote[key]
		// Unknown remote values stay for the clients that can use them.
		if !isSettingValue(key, left) || has && !isSettingValue(key, right) {
			if prev, ok := previous(key); ok && prev != "" {
				r.fingerprints[key] = prev
			}
			continue
		}
		value := left
		if has {
			value = choose(ConflictItem{Key: key}, left, right, nil)
		}
		if value != nil || has {
			merged[key] = value
		}
		if !equal(left, value) {
			r.changes.values[key] = value
		}
		r.fingerprints[key] = fp(value)
	}

	if baseline != nil {
		r.actionOrder = baseline.ActionOrder
	}
	localSettings, localHas := local["actionSettings"]
	remoteSettings, remoteHas := remote["actionSettings"]
	left := readActionCollection(localSettings, localHas)
	right := readActionCollection(remoteSettings, remoteHas)
	if left != nil && (right != nil || !remoteHas) {
		r.mergeActions(left, right, remote, fp, choose, previous, preference)
	} else if baseline != nil {
		for k, v := range baseline.Fingerprints {
			if strings.HasPrefix(k, "action:") || k == "defaultAction" {
				r.fingerprints[k] = v
			}
		}
	}
	return r
}

func (r *mergeResult) mergeActions(
	localActions, remoteActions *actionCollection, remote map[string]any, fp func(any) string,
	choose func(ConflictItem, any, any, any) any, previous func(string) (string, bool), preference string,
) {
	leftByID, leftUnsupported := indexActions(localActions.actions)
	var remoteList0 []any
	if remoteActions != nil {
		remoteList0 = remoteActions.actions
	}
	rightByID, rightUnsupported := indexActions(remoteList0)
	blocked := newSet(leftUnsupported.keys, rightUnsupported.keys)
	remoteFirst := newSet(rightByID.keys, leftByID.keys)
	combined := newActionMap()
	var deletedIDs []string

	for _, id := range remoteFirst.keys {
		localAction, lok := leftByID.values[id]
		remoteAction, rok := rightByID.values[id]
		if blocked.has[id] {
			continue
		}
		var selected any
		_, builtin := builtinActions[id]
		if remoteActions == nil || builtin && (!lok || !rok) {
			if lok {
				selected = localAction
			} else {
				selected = remoteAction
			}
		} else {
			item := ConflictItem{Key: "action:" + id}
			if lok {
				item.Action, _ = localAction["name"].(string)
			} else {
				item.Action, _ = remoteAction["name"].(string)
			}
			var l, rt, initial any
			if lok {
				l = localAction
			}
			if rok {
				rt = remoteAction
			}
			if b, ok := builtinActions[id]; ok {
				initial = b
			}
			selected = choose(item, l, rt, initial)
		}
		if a, ok := selected.(map[string]any); ok && a != nil {
			combined.set(id, a)
			r.fingerprints["action:"+id] = fp(a)
		} else if mode, _ := localAction["mode"].(string); lok && mode == "" {
			deletedIDs = append(deletedIDs, id)
		}
	}
	for _, id := range blocked.keys {
		if prev, ok := previous("action:" + id); ok && prev != "" {
			r.fingerprints["action:"+id] = prev
		}
	}

	// Additions, deletions and opaque records cannot create an order
	// conflict on their own.
	shared := map[string]bool{}
	for _, id := range combined.keys {
		if leftByID.has[id] && rightByID.has[id] {
			shared[id] = true
		}
	}
	var previousOrder []string
	for _, id := range r.actionOrder {
		if shared[id] {
			previousOrder = append(previousOrder, id)
		}
	}
	inBaseline := newSet(previousOrder)
	filter := func(ids []string) []string {
		var out []string
		for _, id := range ids {
			if inBaseline.has[id] {
				out = append(out, id)
			}
		}
		return out
	}
	localOrder, remoteOrder := filter(leftByID.keys), filter(rightByID.keys)
	localReordered := !slices.Equal(localOrder, previousOrder)
	remoteReordered := !slices.Equal(remoteOrder, previousOrder)
	orderConflict := localReordered && remoteReordered && !slices.Equal(localOrder, remoteOrder)
	if orderConflict {
		r.conflicts = append(r.conflicts, ConflictItem{Key: "actionOrder"})
	}
	ordered := remoteFirst
	if localReordered && (!orderConflict || preference == PreferLocal) {
		ordered = newSet(leftByID.keys, rightByID.keys)
	}
	var supported []map[string]any
	for _, id := range ordered.keys {
		if a, ok := combined.values[id]; ok {
			supported = append(supported, a)
		}
	}
	r.actionOrder = make([]string, 0, len(supported))
	for _, a := range supported {
		r.actionOrder = append(r.actionOrder, a["syncId"].(string))
	}

	// Opaque remote entries and their metadata stay verbatim; only the
	// supported slots are replaced.
	queue := supported
	remoteList := []any{}
	for _, entry := range remoteList0 {
		id, ok := actionID(entry)
		if !ok || blocked.has[id] {
			remoteList = append(remoteList, entry)
			continue
		}
		if len(queue) > 0 {
			remoteList = append(remoteList, queue[0])
			queue = queue[1:]
		}
	}
	for _, a := range queue {
		remoteList = append(remoteList, a)
	}

	localList := []map[string]any{}
	for _, id := range ordered.keys {
		src := combined
		if blocked.has[id] {
			src = leftByID
		}
		if a, ok := src.values[id]; ok {
			localList = append(localList, a)
		}
	}
	localDefault, remoteDefault := localActions.defaultAction, undefined
	if remoteActions != nil {
		remoteDefault = remoteActions.defaultAction
	}
	// A newer client's default may point at an opaque entry: both
	// selections stay until both are supported.
	canSelect := func(v any) bool {
		if v == nil {
			return true
		}
		s, ok := v.(string)
		return ok && (s == "nop" || remoteFirst.has[s]) && !blocked.has[s]
	}
	var localFallback any
	if slices.ContainsFunc(localList, func(a map[string]any) bool { return a["syncId"] == defaultActionID }) {
		localFallback = defaultActionID
	}
	remoteSelection, localSelection := remoteDefault, undefined
	if canSelect(localDefault) && (isUndefined(remoteDefault) || canSelect(remoteDefault)) {
		selected := localDefault
		if !isUndefined(remoteDefault) {
			selected = choose(ConflictItem{Key: "defaultAction"}, localDefault, remoteDefault, defaultActionID)
		}
		if s, _ := selected.(string); s != "" && (s == "nop" || combined.has[s]) {
			remoteSelection, localSelection = s, s
		} else {
			remoteSelection = nil
			if slices.ContainsFunc(remoteList, func(e any) bool { id, _ := actionID(e); return id == defaultActionID }) {
				remoteSelection = defaultActionID
			}
			localSelection = localFallback
		}
		if equal(remoteSelection, localSelection) {
			r.fingerprints["defaultAction"] = fp(localSelection)
		}
	} else {
		if prev, ok := previous("defaultAction"); ok && prev != "" {
			r.fingerprints["defaultAction"] = prev
		}
		if s, ok := localDefault.(string); ok && slices.Contains(deletedIDs, s) {
			localSelection = localFallback
		}
	}

	settings := map[string]any{}
	if m, ok := remote["actionSettings"].(map[string]any); ok {
		settings = maps.Clone(m)
	}
	settings["actions"] = remoteList
	if !isUndefined(remoteSelection) {
		settings["defaultAction"] = remoteSelection
	}
	r.merged["actionSettings"] = settings

	localValues := make([]any, len(localList))
	for i, a := range localList {
		localValues[i] = a
	}
	if !equal(leftByID.list(), localValues) || !isUndefined(localSelection) && !equal(localSelection, localDefault) {
		r.changes.actions = &actionChanges{
			actions: localList, defaultAction: localSelection, expected: localActions.actions, deletedIDs: deletedIDs,
		}
	}
}
