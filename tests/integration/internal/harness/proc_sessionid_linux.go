package harness

import "syscall"

const unusedSessionCallArgument = 0

func processSessionID(pid int) (int, error) {
	sessionID, _, errno := syscall.Syscall(syscall.SYS_GETSID, uintptr(pid), unusedSessionCallArgument, unusedSessionCallArgument)
	if errno != 0 {
		return 0, errno
	}
	return int(sessionID), nil
}
