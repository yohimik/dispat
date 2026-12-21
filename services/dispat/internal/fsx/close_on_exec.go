//go:build !tinygo

package fsx

// MarkSocketsCloseOnExec keeps this process's sockets out of the children it
// starts. The standard library opens every socket close-on-exec already.
func MarkSocketsCloseOnExec() error { return nil }
