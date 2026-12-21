//go:build tinygo

package fsx

import (
	"os"
	"strconv"
	"syscall"
)

const openDescriptorsFolder = "/proc/self/fd"

// MarkSocketsCloseOnExec keeps this process's sockets out of the children it
// starts. TinyGo's net opens sockets without close-on-exec, so a child that
// outlives dispat held its listener's port, and there is no SyscallConn to
// reach one descriptor. No socket is meant to be inherited, which is the
// standard library's rule, so every socket descriptor is marked; a file a
// child is given is duplicated into it whatever this flag says.
func MarkSocketsCloseOnExec() error {
	entries, err := os.ReadDir(openDescriptorsFolder)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		descriptor, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		var stat syscall.Stat_t
		if syscall.Fstat(descriptor, &stat) != nil || stat.Mode&syscall.S_IFMT != syscall.S_IFSOCK {
			continue
		}
		syscall.CloseOnExec(descriptor)
	}
	return nil
}
