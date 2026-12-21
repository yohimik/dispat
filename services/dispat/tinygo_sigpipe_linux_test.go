//go:build tinygo && linux

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/fsx"
)

const (
	tinyGoLinuxProbeListenError        = "listen for closed-socket probe: %v"
	tinyGoLinuxProbeDialError          = "dial closed-socket probe: %v"
	tinyGoLinuxProbeAcceptError        = "accept closed-socket probe: %v"
	tinyGoLinuxProbeAcceptTimeoutError = "accept closed-socket probe timed out"
	tinyGoLinuxProbeLingerError        = "set closed-socket probe linger: %v"
	tinyGoLinuxProbeCloseError         = "close closed-socket probe peer: %v"
	tinyGoLinuxInheritedHelperEnv      = "DISPAT_TINYGO_INHERITED_LISTENER_HELPER"
	tinyGoLinuxInheritedHelperRun      = "-test.run=^TestTinyGoLinuxListenerStaysOutOfAChild$"
	tinyGoLinuxInheritedHelperError    = "the inherited-listener helper printed no address: %v %q"
	tinyGoLinuxInheritedRebindError    = "a child kept its exited parent's listener port %s: %v"
	// tinyGoLinuxInheritedChildSeconds outlives the rebind below.
	tinyGoLinuxInheritedChildSeconds = "5"
)

func TestTinyGoLinuxClosedSocketReturnsBrokenPipe(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf(tinyGoLinuxProbeListenError, err)
	}
	defer listener.Close()
	type acceptedConnection struct {
		conn net.Conn
		err  error
	}
	accepted := make(chan acceptedConnection)
	abort := make(chan struct{})
	defer close(abort)
	go func() {
		conn, acceptErr := listener.Accept()
		select {
		case accepted <- acceptedConnection{conn: conn, err: acceptErr}:
		case <-abort:
			if conn != nil {
				_ = conn.Close()
			}
		}
	}()
	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		_ = listener.Close()
		select {
		case result := <-accepted:
			if result.conn != nil {
				_ = result.conn.Close()
			}
		case <-time.After(time.Second):
		}
		t.Fatalf(tinyGoLinuxProbeDialError, err)
	}
	defer conn.Close()
	var server net.Conn
	select {
	case result := <-accepted:
		if result.err != nil {
			t.Fatalf(tinyGoLinuxProbeAcceptError, result.err)
		}
		server = result.conn
	case <-time.After(time.Second):
		t.Fatal(tinyGoLinuxProbeAcceptTimeoutError)
	}
	// The peer reset must wait for Dial; this test exercises the later write.
	tcp := server.(*net.TCPConn)
	if err := tcp.SetLinger(0); err != nil {
		_ = server.Close()
		t.Fatalf(tinyGoLinuxProbeLingerError, err)
	}
	if err := server.Close(); err != nil {
		t.Fatalf(tinyGoLinuxProbeCloseError, err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		_, err = conn.Write([]byte("closed peer"))
		if errors.Is(err, syscall.EPIPE) {
			select {
			case <-tinyGoLinuxBrokenPipeSignals:
				return
			case <-time.After(time.Second):
				t.Fatal("socket returned EPIPE but no SIGPIPE was caught")
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("closed socket did not return EPIPE: %v", err)
}

func TestTinyGoLinuxChildRetainsDefaultBrokenPipeDisposition(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", "kill -PIPE $$; echo unexpectedly-alive")
	output, err := cmd.CombinedOutput()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("child did not terminate by signal: error=%v output=%q", err, output)
	}
	status, ok := exitErr.ProcessState.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != syscall.SIGPIPE {
		t.Fatalf("child inherited altered SIGPIPE behavior: status=%v output=%q", exitErr.ProcessState.Sys(), output)
	}
}

// TestTinyGoLinuxListenerStaysOutOfAChild: TinyGo opens sockets without
// close-on-exec, so a task command that outlived a killed first node held its
// listener, and the restarted node could not bind the port. A helper copy of
// this test binary listens, marks its sockets, starts a child that outlives
// it and exits without closing anything; the port must be free at once.
func TestTinyGoLinuxListenerStaysOutOfAChild(t *testing.T) {
	if os.Getenv(tinyGoLinuxInheritedHelperEnv) != "" {
		serveTinyGoLinuxInheritedListener()
		return
	}
	helper := exec.Command(os.Args[0], tinyGoLinuxInheritedHelperRun)
	helper.Env = append(os.Environ(), tinyGoLinuxInheritedHelperEnv+"=1")
	output, err := helper.Output()
	address := strings.TrimSpace(string(output))
	if err != nil || address == "" {
		t.Fatalf(tinyGoLinuxInheritedHelperError, err, output)
	}
	again, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatalf(tinyGoLinuxInheritedRebindError, address, err)
	}
	_ = again.Close()
}

// serveTinyGoLinuxInheritedListener is the helper: it prints its listener's
// address and exits, leaving its child running for a few seconds.
func serveTinyGoLinuxInheritedListener() {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(1)
	}
	if fsx.MarkSocketsCloseOnExec() != nil {
		os.Exit(1)
	}
	child := exec.Command("sleep", tinyGoLinuxInheritedChildSeconds)
	if child.Start() != nil {
		os.Exit(1)
	}
	fmt.Println(listener.Addr().String())
	os.Exit(0)
}
