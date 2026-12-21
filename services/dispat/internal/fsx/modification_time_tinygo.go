//go:build tinygo

package fsx

import (
	"os"
	"syscall"
	"time"
)

// SetModificationTime sets path's access and modification times to modified.
// TinyGo's os.Chtimes answers "operation not implemented"; its syscall
// package sets the times itself.
func SetModificationTime(path string, modified time.Time) error {
	at := syscall.NsecToTimespec(modified.UnixNano())
	if err := syscall.UtimesNano(path, []syscall.Timespec{at, at}); err != nil {
		return &os.PathError{Op: "utimesnano", Path: path, Err: err}
	}
	return nil
}
