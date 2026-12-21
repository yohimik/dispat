//go:build !tinygo

package fsx

import (
	"os"
	"time"
)

// SetModificationTime sets path's access and modification times to modified.
func SetModificationTime(path string, modified time.Time) error {
	return os.Chtimes(path, modified, modified)
}
