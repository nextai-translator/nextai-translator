package webdav

import (
	"slices"
	"testing"
)

// miniMaxM4ThinkingLevel syncs (webdav-merge.ts) with the values
// settings-schema.ts accepts.
func TestMiniMaxM4ThinkingLevelSyncs(t *testing.T) {
	if !slices.Contains(settingKeys, "miniMaxM4ThinkingLevel") || slices.Contains(deviceKeys, "miniMaxM4ThinkingLevel") {
		t.Fatal("miniMaxM4ThinkingLevel does not sync")
	}
	for _, v := range []any{"auto", "low", "medium", "high", "xhigh", "max", nil} {
		if !isSettingValue("miniMaxM4ThinkingLevel", v) {
			t.Errorf("%v refused", v)
		}
	}
	for _, v := range []any{"", "minimal", "Max", true, 1.0} {
		if isSettingValue("miniMaxM4ThinkingLevel", v) {
			t.Errorf("%v accepted", v)
		}
	}
}
