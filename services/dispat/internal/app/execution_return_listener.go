//go:build !tinygo

package app

import "net"

// markReturnListener leaves the standard build's listener as it is: its
// sockets are close-on-exec already.
func markReturnListener(listener net.Listener) (net.Listener, error) { return listener, nil }
