//go:build unix

package script

import (
	"errors"
	"syscall"
)

const taskProbeSignal = syscall.Signal(0)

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
