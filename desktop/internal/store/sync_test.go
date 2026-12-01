package store

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestSyncedActionsSnapshot(t *testing.T) {
	s, _ := open(t)
	pirate, err := s.CreateAction(Action{Name: "Pirate", RolePrompt: "Arr", OutputRenderingFormat: "markdown"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(pirate.SyncID, "custom:") || len(pirate.SyncID) != len("custom:")+36 {
		t.Fatalf("sync id %q", pirate.SyncID)
	}
	// An edit keeps the sync id.
	pirate.SyncID = ""
	pirate.CommandPrompt = "Say ${text}"
	if pirate, err = s.UpdateAction(pirate); err != nil || pirate.SyncID == "" {
		t.Fatalf("%+v %v", pirate, err)
	}

	recs, def := s.SyncedActions(strconv.FormatInt(pirate.ID, 10))
	if def != pirate.SyncID || len(recs) != len(BuiltinActions)+1 {
		t.Fatalf("default %q, %d records", def, len(recs))
	}
	if want := map[string]any{"name": "Translate", "mode": "translate", "icon": "MdOutlineGTranslate", "syncId": "mode:translate"}; !reflect.DeepEqual(recs[0], want) {
		t.Fatalf("translate = %v", recs[0])
	}
	want := map[string]any{"name": "Pirate", "rolePrompt": "Arr", "commandPrompt": "Say ${text}", "outputRenderingFormat": "markdown", "syncId": pirate.SyncID}
	if !reflect.DeepEqual(recs[len(recs)-1], want) {
		t.Fatalf("pirate = %v", recs[len(recs)-1])
	}
	for mode, want := range map[any]string{"summarize": "mode:summarize", "nop": "nop", nil: "mode:translate", "999": "mode:translate"} {
		if _, got := s.SyncedActions(mode); got != want {
			t.Errorf("default for %v = %q, want %q", mode, got, want)
		}
	}
	// An action made before sync ids existed gets one from its creation.
	a := Action{ID: 7, CreatedAt: "1690000000000", Name: "Old"}
	if a.SyncKey() != "custom:1690000000000:7" {
		t.Fatalf("%q", a.SyncKey())
	}
}

func TestApplySyncedActions(t *testing.T) {
	s, _ := open(t)
	gone, _ := s.CreateAction(Action{Name: "Gone"})
	stay, _ := s.CreateAction(Action{Name: "Stay"})
	before := s.Actions()
	expected, _ := s.SyncedActions(nil)

	tr := map[string]any{"name": "Translate", "mode": "translate", "icon": "MdOutlineGTranslate", "syncId": "mode:translate", "provider": "Gemini"}
	remote := map[string]any{"name": "Remote", "syncId": "custom:remote", "rolePrompt": "", "thinking": false}
	var builtins []map[string]any
	for _, r := range expected[1:len(BuiltinActions)] {
		builtins = append(builtins, r)
	}
	stayRec := stay.SyncRecord()
	changes := SyncChanges{
		Actions:  append(append([]map[string]any{remote, tr}, builtins...), stayRec),
		Expected: expected, DeletedIDs: []string{gone.SyncID},
	}
	def := "custom:remote"
	changes.DefaultAction, changes.HasDefault = &def, true

	var notified int
	s.OnChange(func() { notified++ })
	mode, set, err := s.ApplySyncedActions(changes)
	if err != nil || !set || mode == nil {
		t.Fatalf("%v %v %v", mode, set, err)
	}
	acts := s.Actions()
	if len(acts) != len(BuiltinActions)+2 || notified != 1 {
		t.Fatalf("%d actions, %d notifications", len(acts), notified)
	}
	if acts[0].Name != "Remote" || acts[1].Mode != ModeTranslate || acts[1].Provider != "Gemini" || acts[len(acts)-1].Name != "Stay" {
		t.Fatalf("order %+v", acts)
	}
	if *mode != strconv.FormatInt(acts[0].ID, 10) {
		t.Fatalf("mode %q, remote id %d", *mode, acts[0].ID)
	}
	// Synced actions keep their local id and creation time.
	if acts[1].ID != before[0].ID || acts[1].CreatedAt != before[0].CreatedAt || acts[len(acts)-1].ID != stay.ID {
		t.Fatalf("ids changed: %+v", acts)
	}
	for i, a := range acts {
		if a.Idx != i || a.Name == "Gone" {
			t.Fatalf("action %d: %+v", i, a)
		}
	}
	// The record reads back exactly as synced, empty prompt included.
	recs, _ := s.SyncedActions(nil)
	if !reflect.DeepEqual(recs[0], remote) {
		t.Fatalf("remote read back as %v", recs[0])
	}
	// The same changes again no longer match the actions.
	if _, _, err := s.ApplySyncedActions(changes); !errors.Is(err, ErrActionsChanged) {
		t.Fatalf("stale apply: %v", err)
	}
}

func TestApplySyncedActionsKeepsUnsyncedPlaces(t *testing.T) {
	s, _ := open(t)
	odd, _ := s.CreateAction(Action{Name: "Odd"})
	if err := s.MoveAction(odd.ID, 1); err != nil {
		t.Fatal(err)
	}
	expected, def := s.SyncedActions(nil)
	var without []map[string]any
	for _, r := range expected {
		if r["syncId"] != odd.SyncID {
			without = append(without, r)
		}
	}
	// A nil default selection is null; an absent one leaves the setting.
	mode, set, err := s.ApplySyncedActions(SyncChanges{Actions: without, Expected: expected})
	if err != nil || set || mode != nil {
		t.Fatalf("%v %v %v", mode, set, err)
	}
	if acts := s.Actions(); acts[1].ID != odd.ID || len(acts) != len(BuiltinActions)+1 {
		t.Fatalf("odd moved: %+v", acts)
	}
	_ = def
	expected, _ = s.SyncedActions(nil)
	mode, set, err = s.ApplySyncedActions(SyncChanges{Actions: expected, Expected: expected, HasDefault: true})
	if err != nil || !set || mode != nil {
		t.Fatalf("null default: %v %v %v", mode, set, err)
	}
	nop := "nop"
	if mode, _, _ := s.ApplySyncedActions(SyncChanges{Actions: expected, Expected: expected, HasDefault: true, DefaultAction: &nop}); mode == nil || *mode != "nop" {
		t.Fatalf("nop default: %v", mode)
	}
	bad := "custom:none"
	if _, _, err := s.ApplySyncedActions(SyncChanges{Actions: expected, Expected: expected, HasDefault: true, DefaultAction: &bad}); err == nil {
		t.Fatal("unknown default accepted")
	}
}

// Actions imported from the Tauri app keep the sync ids it synced them
// under, also when they were imported before sync ids existed.
func TestImportTauriSyncIDs(t *testing.T) {
	s, path := open(t)
	export := filepath.Join(filepath.Dir(path), TauriExportFile)
	sample := strings.Replace(tauriExportSample, `{"id":9,"idx":2,`, `{"id":10,"idx":3,"name":"Synced","syncId":"custom:abc","createdAt":"5","updatedAt":"5"},{"id":9,"idx":2,`, 1)
	if err := os.WriteFile(export, []byte(sample), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ImportTauri(export); err != nil {
		t.Fatal(err)
	}
	keys := map[string]string{}
	for _, a := range s.Actions() {
		keys[a.Name] = a.SyncKey()
	}
	if keys["Pirate"] != "custom:1690000000000:9" || keys["Synced"] != "custom:abc" {
		t.Fatalf("%v", keys)
	}

	// An earlier import left the ids out: the next start adopts them.
	s2, path2 := open(t)
	if _, err := s2.CreateAction(Action{Name: "Pirate", RolePrompt: "You are a pirate", CommandPrompt: "Say: ${text}"}); err != nil {
		t.Fatal(err)
	}
	s2.mu.Lock()
	for i := range s2.d.Actions {
		s2.d.Actions[i].SyncID = ""
	}
	s2.d.TauriImport = 1700000000000
	s2.mu.Unlock()
	export2 := filepath.Join(filepath.Dir(path2), TauriExportFile)
	if err := os.WriteFile(export2, []byte(tauriExportSample), 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, err := s2.ImportTauri(export2); ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
	acts := s2.Actions()
	if got := acts[len(acts)-1].SyncKey(); got != "custom:1690000000000:9" {
		t.Fatalf("adopted %q", got)
	}
}
