//go:build darwin

package script

import (
	"strings"
	"syscall"
)

const (
	taskBootSetting   = "kern.bootsessionuuid"
	taskHostNamespace = "host"
)

func taskHost() (string, string) {
	boot, err := syscall.Sysctl(taskBootSetting)
	if err != nil {
		return "", ""
	}
	return strings.TrimSpace(boot), taskHostNamespace
}
