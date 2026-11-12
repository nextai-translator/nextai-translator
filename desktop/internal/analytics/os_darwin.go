package analytics

import (
	"os/exec"
	"strings"
)

func osVersion() string {
	out, err := exec.Command("/usr/bin/sw_vers", "-productVersion").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func linuxName() string { return "" }
