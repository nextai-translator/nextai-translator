package analytics

import (
	"fmt"
	"syscall"
	"unsafe"
)

// osVersion asks ntdll, which tells the true version whatever the
// manifest says.
func osVersion() string {
	type osVersionInfo struct {
		size, major, minor, build, platform uint32
		csd                                 [128]uint16
	}
	proc := syscall.NewLazyDLL("ntdll.dll").NewProc("RtlGetVersion")
	if proc.Find() != nil {
		return ""
	}
	var v osVersionInfo
	v.size = uint32(unsafe.Sizeof(v))
	if r, _, _ := proc.Call(uintptr(unsafe.Pointer(&v))); r != 0 {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d", v.major, v.minor, v.build)
}

func linuxName() string { return "" }
