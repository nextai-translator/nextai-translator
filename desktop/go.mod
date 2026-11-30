module github.com/nextai-translator/nextai-translator/desktop

go 1.27.3

require (
	github.com/ebitengine/purego v0.11.1
	github.com/egoist/mygo v0.8.4-0.20261109194507-f4892b10bc5f
	github.com/go-text/typesetting v0.3.5
	golang.org/x/image v0.46.0
)

require (
	golang.org/x/net v0.59.0 // indirect
	golang.org/x/text v0.43.0 // indirect
)

tool github.com/egoist/mygo/cmd/mygo

// The fork carries what the app needs ahead of upstream: tray menu
// accelerators on Linux, highlighted text ranges, and Windows text,
// scrolling and window sizes that match Chromium and Tao.
replace github.com/egoist/mygo => github.com/nextai-translator/mygo v0.8.4-0.20261130182128-7fb4f45cf62a
