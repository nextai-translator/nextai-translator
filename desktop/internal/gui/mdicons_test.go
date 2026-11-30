package gui

import (
	"slices"
	"testing"
)

// Every icon of the set draws, they go in the picker's order, and the
// form's default is among them.
func TestMDIcons(t *testing.T) {
	names := mdIconNames("")
	if len(names) != 4341 {
		t.Fatalf("%d icons, want react-icons 5.0.1's 4341", len(names))
	}
	if !slices.IsSorted(names) {
		t.Fatal("the icons are not in their names' order")
	}
	for _, n := range names {
		if mdIcon(n) == nil {
			t.Errorf("%s does not draw", n)
		}
	}
	if got := mdIconNames("musicvideo"); !slices.Equal(got, []string{"MdMusicVideo", "MdOutlineMusicVideo"}) {
		t.Fatalf("search musicvideo found %v", got)
	}
	if mdIcon("MdNoSuchIcon") != nil {
		t.Fatal("an unknown name drew")
	}
}
