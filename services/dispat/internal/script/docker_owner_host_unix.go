//go:build unix && !darwin

package script

import (
	"os"
	"runtime"
	"strings"
)

const (
	linuxTaskOS      = "linux"
	taskBootFile     = "/proc/sys/kernel/random/boot_id"
	taskPIDNamespace = "/proc/self/ns/pid"
)

func taskHost() (string, string) {
	if runtime.GOOS != linuxTaskOS {
		return "", ""
	}
	boot, err := os.ReadFile(taskBootFile)
	if err != nil {
		return "", ""
	}
	namespace, err := os.Readlink(taskPIDNamespace)
	if err != nil {
		return "", ""
	}
	return strings.TrimSpace(string(boot)), namespace
}
