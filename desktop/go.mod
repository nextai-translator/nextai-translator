module github.com/nextai-translator/nextai-translator/desktop

go 1.27.3

require (
	github.com/ebitengine/purego v0.11.1
	github.com/egoist/mygo v0.8.4-0.20261109194507-f4892b10bc5f
	github.com/go-text/typesetting v0.3.5
	golang.org/x/image v0.46.0
	golang.org/x/net v0.59.0
)

require (
	github.com/ProtonMail/go-crypto v1.4.1 // indirect
	github.com/cloudflare/circl v1.6.2 // indirect
	github.com/klauspost/compress v1.18.6 // indirect
	github.com/ulikunitz/xz v0.5.15 // indirect
	go.digitalxero.dev/rpm v0.3.4 // indirect
	golang.org/x/crypto v0.57.0 // indirect
	golang.org/x/sys v0.48.0 // indirect
	golang.org/x/text v0.43.0 // indirect
)

tool github.com/egoist/mygo/cmd/mygo

// The fork carries what the app needs ahead of upstream: tray menu
// accelerators on Linux, highlighted text ranges, and Windows text,
// scrolling and window sizes that match Chromium and Tao.
replace github.com/egoist/mygo => github.com/nextai-translator/mygo v0.11.2-0.20261204214212-29d1f5faab1e
