// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

// What a first node's distributed sweep prepares while its plan is computed.
//
// Between the fixed plan and the first probe the sweep used to start its
// return listener and then ask git, one process at a time, how this checkout
// and every mailbox are written: none of it reads anything the plan
// produces. So one goroutine asks git while the sources are captured and the
// plan is computed, and once the run's identity is durable it starts the
// authenticated return listener, which is still bound before any signed
// preflight because the probes are written only after the sweep takes it.
// Nothing is written ahead: the git answers are descriptions kept in memory,
// and the listener writes nothing. A sweep that stops before it takes the
// listener, for a plan that fails or an interrupt, stops the goroutine before
// it binds where it can, and closes what it bound when it returns.

import (
	"context"
	"fmt"
	"runtime/debug"
	"slices"

	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	firstRunDispatchPreparedMessage    = "the mailboxes were described and the return listener started while the plan was computed"
	firstRunDispatchUnpreparedMessage  = "the return listener was not started while the plan was computed: the run's identity was refused"
	firstRunDispatchStoppedMessage     = "the return listener was not started while the plan was computed: the sweep stopped"
	firstRunDispatchOpenFailedMessage  = "the return listener could not be started while the plan was computed"
	firstRunDispatchClosedMessage      = "the return listener started while the plan was computed is closed: the sweep stopped before using it"
	firstRunDispatchCloseFailedMessage = "the return listener started while the plan was computed could not be closed"
	firstRunDispatchPanicMessage       = "starting the return listener while the plan was computed stopped by an internal error"
	firstRunDispatchStackMessage       = "internal error stack"
	firstRunDispatchTookLogField       = "took"
	firstRunDispatchMailboxesLogField  = "mailboxes"
	firstRunDispatchEndpointLogField   = "endpoint"
	firstRunDispatchListenLogField     = "listen"
	firstRunDispatchStackLogField      = "stack"
	firstRunDispatchStoppedErrorFormat = "the return listener was not started: the sweep stopped first: %w"
	firstRunDispatchPanicErrorFormat   = "the return listener was not started: internal error: %v"
)

// firstRunDispatchAhead is the return channel of a distributed sweep being
// opened on a goroutine of its own, after the mailboxes were described. The
// sweep takes it when it needs it; until then close may end it.
type firstRunDispatchAhead struct {
	done    chan struct{}
	channel *runReturnChannel
	err     error
	// stop ends the goroutine's context: the git processes it waits for
	// end, and a listener it has not bound yet is not bound.
	stop context.CancelFunc
	// isTaken says the sweep took channel and closes it itself.
	isTaken bool
}

// firstRunIdentityAwaitable is the run identity the goroutine waits for
// before it binds anything.
type firstRunIdentityAwaitable interface {
	await() error
}

// firstRunDispatchAheadRequest is what the goroutine needs: the return
// address the sweep was given, the mailboxes it describes, the identity it
// awaits before binding, and how it describes and binds.
type firstRunDispatchAheadRequest struct {
	endpoint  string
	listen    string
	mailboxes []string
	identity  firstRunIdentityAwaitable
	describe  func(ctx context.Context, mailbox string)
	open      func(endpoint, listen string) (*runReturnChannel, error)
}

// newFirstRunDispatchAheadRequest is the request of the sweep given opts,
// whose identity is being made durable.
func (a *App) newFirstRunDispatchAheadRequest(opts RunOptions, identity firstRunIdentityAwaitable) firstRunDispatchAheadRequest {
	return firstRunDispatchAheadRequest{endpoint: opts.ReturnEndpoint, listen: opts.ReturnListen,
		mailboxes: a.listMailboxEndpoints(), identity: identity,
		describe: a.git.PrepareRemoteWrites, open: a.openRunReturnChannel}
}

// prepareFirstRunDispatchAhead starts the goroutine. ctx is the sweep's: an
// interrupt ends the git processes it waits for and keeps it from binding.
func (a *App) prepareFirstRunDispatchAhead(ctx context.Context, request firstRunDispatchAheadRequest) *firstRunDispatchAhead {
	aheadCtx, stop := context.WithCancel(ctx)
	ahead := &firstRunDispatchAhead{done: make(chan struct{}), stop: stop}
	started := a.clk.Now()
	go func() {
		defer close(ahead.done)
		defer a.containFirstRunDispatchPanic(ahead)
		for _, mailbox := range request.mailboxes {
			request.describe(aheadCtx, mailbox)
		}
		if request.identity.await() != nil {
			// The sweep reports the refusal; nothing may be bound.
			if log := appLogAt(a.log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
				log.Trace(firstRunDispatchUnpreparedMessage)
			}
			return
		}
		if err := aheadCtx.Err(); err != nil {
			ahead.err = fmt.Errorf(firstRunDispatchStoppedErrorFormat, err)
			if log := appLogAt(a.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
				log.Debug(firstRunDispatchStoppedMessage,
					logger.Err(err),
				)
			}
			return
		}
		ahead.channel, ahead.err = request.open(request.endpoint, request.listen)
		if ahead.err != nil {
			// The sweep reports it, at error level, when it takes the
			// listener; one that stopped before then has its own error.
			if log := appLogAt(a.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
				log.Debug(firstRunDispatchOpenFailedMessage,
					logger.Err(ahead.err),
					logger.Str(firstRunDispatchEndpointLogField, request.endpoint),
					logger.Str(firstRunDispatchListenLogField, request.listen),
				)
			}
			return
		}
		if log := appLogAt(a.log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
			log.Trace(firstRunDispatchPreparedMessage,
				logger.Int(firstRunDispatchMailboxesLogField, len(request.mailboxes)),
				logger.Duration(firstRunDispatchTookLogField, a.clk.Since(started)),
			)
		}
	}()
	return ahead
}

// containFirstRunDispatchPanic turns a panic on the goroutine into the
// error the sweep takes, as a preparation ahead does in the execution
// package, so the sweep still returns through its defers: a listener bound
// before the panic is closed there and the identity retired.
func (a *App) containFirstRunDispatchPanic(ahead *firstRunDispatchAhead) {
	recovered := recover()
	if recovered == nil {
		return
	}
	ahead.err = fmt.Errorf(firstRunDispatchPanicErrorFormat, recovered)
	logbridge.FromZerolog(a.log).Error(firstRunDispatchPanicMessage,
		logger.Err(ahead.err),
	)
	if log := appLogAt(a.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
		log.Debug(firstRunDispatchStackMessage,
			logger.Str(firstRunDispatchStackLogField, string(debug.Stack())),
		)
	}
}

// listMailboxEndpoints is every distinct mailbox the sweep's links name, in
// link order. A link that cannot be formatted is left out here and refused
// where the coordinator is made.
func (a *App) listMailboxEndpoints() []string {
	links, err := a.formatWorkerLinks(a.coordination)
	if err != nil {
		return nil
	}
	endpoints := make([]string, 0, len(links))
	for _, link := range links {
		if !slices.Contains(endpoints, link.Endpoint) {
			endpoints = append(endpoints, link.Endpoint)
		}
	}
	return endpoints
}

// take waits for the goroutine and hands the return channel to the sweep,
// which closes it from then on. A channel that comes with an error is not
// handed over: close closes it.
func (d *firstRunDispatchAhead) take() (*runReturnChannel, error) {
	<-d.done
	if d.err != nil {
		return nil, d.err
	}
	d.isTaken = true
	return d.channel, nil
}

// close stops the goroutine, waits for it and closes a return channel the
// sweep did not take. It runs on every return of the sweep.
func (a *App) closeFirstRunDispatchAhead(d *firstRunDispatchAhead) {
	d.stop()
	<-d.done
	if d.isTaken || d.channel == nil {
		return
	}
	if err := d.channel.close(); err != nil {
		logbridge.FromZerolog(a.log).Warn(firstRunDispatchCloseFailedMessage,
			logger.Err(err),
		)
		return
	}
	if log := appLogAt(a.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
		log.Debug(firstRunDispatchClosedMessage)
	}
}
