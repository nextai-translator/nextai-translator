package sys

import (
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

var procSystemParametersInfo = user32.NewProc("SystemParametersInfoW")

const spiGetNonClientMetrics = 0x0029

// logFont is LOGFONTW.
type logFont struct {
	height, width, escapement, orientation, weight int32
	italic, underline, strikeOut, charSet          byte
	outPrecision, clipPrecision, quality, pitch    byte
	faceName                                       [32]uint16
}

// nonClientMetrics is NONCLIENTMETRICSW.
type nonClientMetrics struct {
	size                                   uint32
	borderWidth, scrollWidth, scrollHeight int32
	captionWidth, captionHeight            int32
	captionFont                            logFont
	smCaptionWidth, smCaptionHeight        int32
	smCaptionFont                          logFont
	menuWidth, menuHeight                  int32
	menuFont, statusFont, messageFont      logFont
	paddedBorderWidth                      int32
}

// UIFont returns the family of the menu font, which is what WebView2 draws
// CSS's system-ui in: Microsoft YaHei UI on a Chinese Windows, where
// DirectWrite's own choice is Segoe UI. "" if it cannot be read.
func UIFont() string {
	var m nonClientMetrics
	m.size = uint32(unsafe.Sizeof(m))
	if r, _, _ := procSystemParametersInfo.Call(spiGetNonClientMetrics, uintptr(m.size), uintptr(unsafe.Pointer(&m)), 0); r == 0 {
		return ""
	}
	return syscall.UTF16ToString(m.menuFont.faceName[:])
}

// BodyFont returns the family WebView2 draws text in where a page sets
// none, as in Base Web's layers: Noto Sans SC where Windows has it, as a
// Chinese Windows 11 does, and Microsoft YaHei otherwise, on a Windows
// whose UIFont is not Segoe UI; "" elsewhere.
func BodyFont() string {
	switch f := UIFont(); {
	case f == "" || f == "Segoe UI":
		return ""
	case fontInstalled("NotoSansSC-VF.ttf"):
		return "Noto Sans SC"
	default:
		return "Microsoft YaHei"
	}
}

// fontInstalled reports whether Windows' font folder has file.
func fontInstalled(file string) bool {
	dir := os.Getenv("WINDIR")
	if dir == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, "Fonts", file))
	return err == nil
}
