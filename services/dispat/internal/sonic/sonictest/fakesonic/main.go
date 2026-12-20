//go:build !tinygo

// Command fakesonic serves a sonictest node on a loopback port for integration tests that drive the dispat
// binary. It prints the URL on its first line and stops when its standard input closes.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

const (
	readHeaderTimeout = 5 * time.Second
	chainIDFlag       = "chain-id"
	chainIDUsage      = "the chain id the node reports, for a second network beside the first"
)

func main() {
	if err := serve(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func serve() error {
	chainID := flag.Uint64(chainIDFlag, sonictest.ChainID, chainIDUsage)
	flag.Parse()
	handler, err := sonictest.NewOnChain(*chainID).Handler()
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: readHeaderTimeout}
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		_ = server.Close()
	}()
	fmt.Println("http://" + listener.Addr().String())
	if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
