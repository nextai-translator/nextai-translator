package gui

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

// mdicons.txt.gz is react-icons 5.0.1's Material Design icons, those the
// Tauri app's actions named and its icon picker offered (`import * as
// mdIcons from 'react-icons/md'`): a line of each icon's name, a tab and
// its SVG's content, by name in code-unit order, as the module's keys go.
// scripts/mdicons.py makes it.
//
//go:embed mdicons.txt.gz
var mdIconsGz []byte

// mdIconTable is the names in order and the content of each.
var mdIconTable = sync.OnceValues(func() ([]string, map[string]string) {
	zr, err := gzip.NewReader(bytes.NewReader(mdIconsGz))
	if err != nil {
		panic(err)
	}
	data, err := io.ReadAll(zr)
	if err != nil {
		panic(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	names, content := make([]string, 0, len(lines)), make(map[string]string, len(lines))
	for _, l := range lines {
		name, svg, _ := strings.Cut(l, "\t")
		names = append(names, name)
		content[name] = svg
	}
	return names, content
})

var (
	mdIconMu    sync.Mutex
	mdIconCache = map[string]*ui.SVG{}
)

// mdIcon returns the react-icons Material Design icon of a name, as
// react-icons draws it, or nil for a name it has not.
func mdIcon(name string) *ui.SVG {
	mdIconMu.Lock()
	defer mdIconMu.Unlock()
	if ic, ok := mdIconCache[name]; ok {
		return ic
	}
	var ic *ui.SVG
	if _, content := mdIconTable(); content[name] != "" {
		ic, _ = ui.ParseSVG([]byte(`<svg viewBox="0 0 24 24" xmlns="http://www.w3.org/2000/svg" fill="currentColor" stroke="currentColor" stroke-width="0">` + content[name] + `</svg>`))
	}
	mdIconCache[name] = ic
	return ic
}

// mdIconNames are the names of the icons whose names hold search, any
// case, in order, as the icon picker lists them; all of them for "".
func mdIconNames(search string) []string {
	names, _ := mdIconTable()
	if search == "" {
		return names
	}
	search = strings.ToLower(search)
	var out []string
	for _, n := range names {
		if strings.Contains(strings.ToLower(n), search) {
			out = append(out, n)
		}
	}
	return out
}
