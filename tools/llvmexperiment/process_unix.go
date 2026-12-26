//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

const (
	processTerminationGrace  = 2 * time.Second
	processGroupPollInterval = 10 * time.Millisecond
)

func configureProcess(process *exec.Cmd) {
	process.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	process.Cancel = func() error {
		err := syscall.Kill(-process.Process.Pid, syscall.SIGTERM)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		if err != nil {
			return err
		}
		if awaitGroupExit(process.Process.Pid, processTerminationGrace) {
			return nil
		}
		// Keep cancellation pending until the entire group has received escalation.
		if err := syscall.Kill(-process.Process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			return err
		}
		return nil
	}
}

// awaitGroupExit waits up to grace for every process of the group to be gone,
// polling with signal 0, and reports whether it went. A group whose leader
// Wait has not reaped yet still answers, so a group that left in time is
// seen as gone once its leader is reaped.
func awaitGroupExit(group int, grace time.Duration) bool {
	deadline := time.Now().Add(grace)
	for {
		if errors.Is(syscall.Kill(-group, 0), syscall.ESRCH) {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(processGroupPollInterval)
	}
}
