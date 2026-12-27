//go:build !linux && !windows

package harness

import "syscall"

func processSessionID(pid int) (int, error) {
	return syscall.Getsid(pid)
}
