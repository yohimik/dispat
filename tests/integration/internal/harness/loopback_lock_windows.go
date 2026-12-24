//go:build windows

package harness

import (
	"errors"
	"io/fs"
	"os"
	"testing"
)

const loopbackLockFileMode = 0o600

// loopbackPortLock is a port's file, created exclusively and removed on
// release. A test killed while holding one leaves that port skipped.
type loopbackPortLock struct {
	file *os.File
	path string
}

func lockLoopbackPort(t testing.TB, path string) (*loopbackPortLock, bool) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, loopbackLockFileMode)
	if errors.Is(err, fs.ErrExist) {
		return nil, false
	}
	if err != nil {
		t.Fatalf("creating the loopback port lock %s: %v", path, err)
	}
	return &loopbackPortLock{file: file, path: path}, true
}

// release closes and removes the file, which frees the port.
func (l *loopbackPortLock) release() {
	_ = l.file.Close()
	_ = os.Remove(l.path)
}
