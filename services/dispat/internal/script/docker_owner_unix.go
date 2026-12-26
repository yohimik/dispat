//go:build unix

package script

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
)

const (
	linuxTaskOS         = "linux"
	darwinTaskOS        = "darwin"
	taskBootFile        = "/proc/sys/kernel/random/boot_id"
	taskPIDNamespace    = "/proc/self/ns/pid"
	taskSysctlPath      = "/usr/sbin/sysctl"
	taskSysctlValueFlag = "-n"
	taskBootSetting     = "kern.bootsessionuuid"
	taskHostNamespace   = "host"
	taskProbeSignal     = syscall.Signal(0)
)

func taskHost() (string, string) {
	switch runtime.GOOS {
	case linuxTaskOS:
		boot, err := os.ReadFile(taskBootFile)
		if err != nil {
			return "", ""
		}
		namespace, err := os.Readlink(taskPIDNamespace)
		if err != nil {
			return "", ""
		}
		return strings.TrimSpace(string(boot)), namespace
	case darwinTaskOS:
		ctx, cancel := context.WithTimeout(context.Background(), dockerWaitDelay)
		defer cancel()
		boot, err := exec.CommandContext(ctx, taskSysctlPath, taskSysctlValueFlag, taskBootSetting).Output()
		if err == nil {
			return strings.TrimSpace(string(boot)), taskHostNamespace
		}
	}
	return "", ""
}

func taskProcessState(pid int) string {
	// A reused PID is deliberately treated as live. Permission failures cannot prove death.
	err := syscall.Kill(pid, taskProbeSignal)
	if errors.Is(err, syscall.ESRCH) {
		return taskOwnerDead
	}
	if err != nil {
		return taskOwnerUnknown
	}
	return taskOwnerPresent
}
