//go:build tinygo

package app

import (
	"net"

	"github.com/yohimik/dispat/services/dispat/internal/fsx"
)

// markReturnListener keeps the return listener and every connection it
// accepts out of the task commands dispat starts: a child that outlived the
// first node held the port, and its restart could not bind it again.
func markReturnListener(listener net.Listener) (net.Listener, error) {
	return closeOnExecListener{Listener: listener}, fsx.MarkSocketsCloseOnExec()
}

type closeOnExecListener struct {
	net.Listener
}

func (l closeOnExecListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err == nil {
		_ = fsx.MarkSocketsCloseOnExec()
	}
	return conn, err
}
