//go:build !windows

package harness

import (
	"errors"
	"os"
	"syscall"
	"testing"
)

const loopbackLockFileMode = 0o600

// loopbackPortLock is an advisory lock on one port's file. The kernel drops
// it when the holder exits, so a killed test leaves no port taken. The file
// itself stays: removing it while another process has it open would let two
// holders lock two different files under one name.
type loopbackPortLock struct {
	file *os.File
}

func lockLoopbackPort(t testing.TB, path string) (*loopbackPortLock, bool) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, loopbackLockFileMode)
	if err != nil {
		t.Fatalf("opening the loopback port lock %s: %v", path, err)
	}
	err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		_ = file.Close()
		return nil, false
	}
	if err != nil {
		_ = file.Close()
		t.Fatalf("locking the loopback port lock %s: %v", path, err)
	}
	return &loopbackPortLock{file: file}, true
}

// release closes the file, which drops the lock.
func (l *loopbackPortLock) release() {
	_ = l.file.Close()
}
