// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestReturnChannelCloseKeepsTheOriginalErrorWhileAnAcceptedRequestFinishes(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cert, _, err := newRunReturnCertificate("https://127.0.0.1:8443")
	require.NoError(t, err)
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	require.NoError(t, err)
	roots := x509.NewCertPool()
	roots.AddCert(leaf)

	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	server, err := startRunReturnServer("127.0.0.1:0", cert, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		<-release
		w.WriteHeader(http.StatusAccepted)
	}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = server.server.Close() })
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS13}}
	t.Cleanup(transport.CloseIdleConnections)
	client := &http.Client{Transport: transport}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+server.address, nil)
	require.NoError(t, err)
	type result struct {
		response *http.Response
		err      error
	}
	reply := make(chan result, 1)
	go func() {
		response, err := client.Do(req)
		reply <- result{response, err}
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(context.Cause(ctx))
	}

	stopped, stop := context.WithCancel(ctx)
	stop()
	require.ErrorIs(t, server.close(stopped), context.Canceled)
	select {
	case <-server.stoppingSignal():
	default:
		t.Fatal("shutdown has not signaled the accepted request")
	}
	unblock()
	done := <-reply
	require.NoError(t, done.err)
	require.Equal(t, http.StatusAccepted, done.response.StatusCode)
	require.NoError(t, done.response.Body.Close())
	require.ErrorIs(t, server.close(ctx), context.Canceled)
}

func TestDispatchAheadReportsAListenerThatExitedBeforeHandoff(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	require.NoError(t, listener.Close())
	server := &runReturnServer{server: &http.Server{}, done: make(chan error, 1), stopping: make(chan struct{})}
	// Serving an already closed listener gives the same error as a listener
	// that disappears before the sweep takes ownership.
	serveErr := server.server.Serve(listener)
	require.ErrorIs(t, serveErr, net.ErrClosed)
	server.done <- serveErr
	ctx, stop := context.WithCancel(t.Context())
	ahead := &firstRunDispatchAhead{
		done: make(chan struct{}), stop: stop,
		channel: &runReturnChannel{server: server, tempDir: t.TempDir()},
	}
	close(ahead.done)
	var output bytes.Buffer
	app := &App{log: zerolog.New(&output)}
	app.closeFirstRunDispatchAhead(ahead)
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	require.ErrorIs(t, server.close(t.Context()), net.ErrClosed)
	require.Contains(t, output.String(), firstRunDispatchCloseFailedMessage)
	require.NoDirExists(t, ahead.channel.tempDir)
}
