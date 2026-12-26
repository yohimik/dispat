// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/config"
)

const (
	// dispatchAheadWaitBound bounds every wait of these tests; a correct
	// run never comes near it.
	dispatchAheadWaitBound = time.Minute
	// dispatchAheadSlowDescriptionSeconds is how long the git on PATH of
	// a test waits before it describes a bare repository: far longer than
	// a plan that fails takes.
	dispatchAheadSlowDescriptionSeconds = "5"
	// dispatchAheadJudgedLocalText is the start of the line gitx logs
	// when it judges a mailbox to be a repository read in place.
	dispatchAheadJudgedLocalText = "the coordination remote is a local repository"
	dispatchAheadRemoteLogField  = "remote"
	dispatchAheadMessageLogField = "message"
	dispatchAheadErrorLogField   = "error"
	dispatchAheadLevelLogField   = "level"
	dispatchAheadBindErrorText   = "address already in use"
	dispatchAheadMailboxA        = "/mailbox/a"
	dispatchAheadMailboxB        = "/mailbox/b"
	dispatchAheadLoopbackAddress = "127.0.0.1:0"
	dispatchAheadEndpoint        = "https://127.0.0.1:8443"
	dispatchAheadPanicText       = "a describing panic"
)

// dispatchAheadFixture is a sweep with one worker link whose mailbox is a
// bare repository named by its path, and a free return address.
type dispatchAheadFixture struct {
	root, mailbox, endpoint, address string
}

// newDispatchAheadFixture writes the sweep's repository. With isShallow the
// checkout is a shallow clone of it, whose plan fails: no correct plan can be
// computed from a history it cannot traverse.
func newDispatchAheadFixture(t *testing.T, isShallow bool) dispatchAheadFixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("first-node durable journal refuses Windows before remote effects")
	}
	mailbox := t.TempDir()
	fixtureGit(t, mailbox, "init", "-q", "--bare")
	t.Setenv("APP_DISPATCH_AHEAD_TEST_SECRET", "a-secret-long-enough-for-the-test")
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "dispat.json"), []byte(`{"spaces":{"libs":{"path":["packages"]}},`+
		`"scripts":{"mark":"touch ran"},"execution":{"secretEnv":"APP_DISPATCH_AHEAD_TEST_SECRET",`+
		`"choreographers":[{"name":"peer","endpoint":"`+mailbox+`"}]}}`), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "packages", "core"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "packages", "core", "package.json"),
		[]byte(`{"name":"core","version":"0.0.0"}`), 0o644))
	fixtureGit(t, root, "init", "-q")
	fixtureGit(t, root, "config", "user.name", "Test")
	fixtureGit(t, root, "config", "user.email", "test@example.com")
	fixtureGit(t, root, "add", "-A")
	fixtureGit(t, root, "commit", "-qm", "fix(core): first")
	if isShallow {
		fixtureGit(t, root, "commit", "-q", "--allow-empty", "-m", "fix(core): second")
		clone := filepath.Join(t.TempDir(), "clone")
		fixtureGit(t, root, "clone", "-q", "--depth", "1", "file://"+root, clone)
		root = clone
	}
	listener, err := net.Listen("tcp", dispatchAheadLoopbackAddress)
	require.NoError(t, err)
	address := listener.Addr().String()
	require.NoError(t, listener.Close())
	return dispatchAheadFixture{root: root, mailbox: mailbox, endpoint: "https://" + address, address: address}
}

// newApp is the fixture's app, logging at trace level into log.
func (f dispatchAheadFixture) newApp(t *testing.T, log io.Writer) *App {
	t.Helper()
	loaded, err := config.Load(filepath.Join(f.root, "dispat.json"), nil)
	require.NoError(t, err)
	return newTestApp(f.root, loaded, zerolog.New(log).Level(zerolog.TraceLevel))
}

// requireNothingLeft says the sweep left no listener, no mailbox ref, no
// change in the checkout and no task output behind.
func (f dispatchAheadFixture) requireNothingLeft(t *testing.T) {
	t.Helper()
	requireNotListening(t, f.address)
	require.Empty(t, recordGit(t, f.mailbox, "for-each-ref"), "no mailbox ref")
	require.Empty(t, recordGit(t, f.root, "status", "--porcelain"), "no file in the checkout")
	require.NoFileExists(t, filepath.Join(f.root, "packages", "core", "ran"), "no task ran")
}

// requireNotListening says nothing accepts connections on address.
func requireNotListening(t *testing.T, address string) {
	t.Helper()
	connection, err := net.DialTimeout("tcp", address, time.Second)
	if err == nil {
		_ = connection.Close()
	}
	require.Error(t, err, "nothing listens on %s", address)
}

// slowMailboxDescriptionGit puts a git first on PATH that waits before it
// describes a bare repository, so a plan fails while the mailbox is still
// being described.
func slowMailboxDescriptionGit(t *testing.T) {
	t.Helper()
	installed, err := exec.LookPath("git")
	require.NoError(t, err)
	dir := t.TempDir()
	script := "#!/bin/sh\ncase \" $* \" in *\" --is-bare-repository \"*) sleep " + dispatchAheadSlowDescriptionSeconds +
		";; esac\nexec " + installed + " \"$@\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// cancelOnLine cancels a context once its log writes a line holding text,
// and keeps what the log held at that moment.
type cancelOnLine struct {
	aheadLog
	text     string
	cancel   context.CancelFunc
	once     sync.Once
	snapshot string
}

func (l *cancelOnLine) Write(p []byte) (int, error) {
	if strings.Contains(string(p), l.text) {
		l.once.Do(func() {
			l.snapshot = l.String()
			l.cancel()
		})
	}
	return l.aheadLog.Write(p)
}

// panicOnLine is a log that panics when it is written a line holding text.
type panicOnLine struct{ text string }

func (l panicOnLine) Write(p []byte) (int, error) {
	if strings.Contains(string(p), l.text) {
		panic(errors.New(dispatchAheadPanicText))
	}
	return len(p), nil
}

// orderRecord is the order in which the goroutine's steps ran.
type orderRecord struct {
	mu    sync.Mutex
	steps []string
}

func (r *orderRecord) add(step string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.steps = append(r.steps, step)
}

func (r *orderRecord) list() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.steps)
}

const (
	dispatchAheadAwaitedStep = "identity awaited"
	dispatchAheadOpenedStep  = "listener opened"
)

// heldIdentity is an identity the test makes durable when it chooses. With
// entered it says when the goroutine began to wait for it.
type heldIdentity struct {
	durable chan struct{}
	entered chan struct{}
	order   *orderRecord
}

func (i *heldIdentity) await() error {
	if i.entered != nil {
		close(i.entered)
	}
	<-i.durable
	if i.order != nil {
		i.order.add(dispatchAheadAwaitedStep)
	}
	return nil
}

// countAheadLogLevels counts, by level, the lines of log whose message or
// error holds text.
func countAheadLogLevels(log, text string) map[string]int {
	counts := make(map[string]int)
	for _, raw := range strings.Split(log, "\n") {
		var line map[string]any
		if json.Unmarshal([]byte(raw), &line) != nil {
			continue
		}
		message, _ := line[dispatchAheadMessageLogField].(string)
		lineErr, _ := line[dispatchAheadErrorLogField].(string)
		if !strings.Contains(message, text) && !strings.Contains(lineErr, text) {
			continue
		}
		level, _ := line[dispatchAheadLevelLogField].(string)
		counts[level]++
	}
	return counts
}

// requireClosedWithin fails unless done closes within the wait bound.
func requireClosedWithin(t *testing.T, done <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(dispatchAheadWaitBound):
		t.Fatalf("%s did not happen", what)
	}
}

// startTestReturnChannel is a real return channel on a free loopback port.
func startTestReturnChannel(t *testing.T) *runReturnChannel {
	t.Helper()
	cert, _, err := newRunReturnCertificate(dispatchAheadEndpoint)
	require.NoError(t, err)
	server, err := startRunReturnServer(dispatchAheadLoopbackAddress, cert, http.NotFoundHandler())
	require.NoError(t, err)
	return &runReturnChannel{endpoint: dispatchAheadEndpoint, server: server}
}

// TestAPlanFailureLeavesNoListenerStartedAhead: a plan that fails leaves no
// listener, no ref and no file, and a listener started ahead is closed.
func TestAPlanFailureLeavesNoListenerStartedAhead(t *testing.T) {
	f := newDispatchAheadFixture(t, true)
	log := &aheadLog{}
	a := f.newApp(t, log)

	err := a.RunScript(t.Context(), "mark", RunOptions{OnError: OnErrorContinue, ReturnEndpoint: f.endpoint})
	require.ErrorContains(t, err, "plan: ", "the plan failed")
	if strings.Contains(log.String(), firstRunDispatchPreparedMessage) {
		require.Contains(t, log.String(), firstRunDispatchClosedMessage, "the listener started ahead is closed:\n%s", log.String())
	}
	f.requireNothingLeft(t)
}

// TestAnInterruptWhileTheListenerStartsAheadEndsCleanly: an interrupt that
// arrives once the listener started ahead ends the sweep with nothing left.
func TestAnInterruptWhileTheListenerStartsAheadEndsCleanly(t *testing.T) {
	f := newDispatchAheadFixture(t, false)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	log := &cancelOnLine{text: firstRunDispatchPreparedMessage, cancel: cancel}
	a := f.newApp(t, log)

	done := make(chan error, 1)
	go func() {
		done <- a.RunScript(ctx, "mark", RunOptions{OnError: OnErrorContinue, ReturnEndpoint: f.endpoint})
	}()
	select {
	case err := <-done:
		require.Error(t, err)
	case <-time.After(dispatchAheadWaitBound):
		t.Fatal("the interrupted sweep did not return")
	}
	require.Contains(t, log.String(), firstRunDispatchPreparedMessage, "the interrupt came once the listener started")
	f.requireNothingLeft(t)
}

// TestABindFailureAheadFailsTheSweepWithIt: a return address another
// process holds fails the sweep with the bind error, and nothing says the
// listener started.
func TestABindFailureAheadFailsTheSweepWithIt(t *testing.T) {
	f := newDispatchAheadFixture(t, false)
	held, err := net.Listen("tcp", f.address)
	require.NoError(t, err)
	defer held.Close()
	log := &aheadLog{}
	a := f.newApp(t, log)
	ctx, cancel := context.WithTimeout(t.Context(), dispatchAheadWaitBound)
	defer cancel()

	err = a.RunScript(ctx, "mark", RunOptions{OnError: OnErrorContinue, ReturnEndpoint: f.endpoint})
	require.ErrorContains(t, err, "return channel could not listen")
	require.ErrorContains(t, err, f.address)
	require.NotContains(t, log.String(), firstRunDispatchPreparedMessage, "a listener that failed is not said to have started")
	require.Equal(t, map[string]int{"debug": 1}, countAheadLogLevels(log.String(), firstRunDispatchOpenFailedMessage),
		"the goroutine's line is a debug line:\n%s", log.String())
	require.Equal(t, 1, countAheadLogLevels(log.String(), f.address)["error"],
		"the bind error is reported once at error level:\n%s", log.String())
	require.Empty(t, recordGit(t, f.mailbox, "for-each-ref"), "no mailbox ref")
}

// TestABindFailureAheadOfAStoppedSweepIsNoError: a bind that fails in a
// sweep that stops before it takes the listener, which reports its own
// failure, is said at debug level only.
func TestABindFailureAheadOfAStoppedSweepIsNoError(t *testing.T) {
	log := &aheadLog{}
	a := newTestApp(t.TempDir(), &config.File{}, zerolog.New(log).Level(zerolog.TraceLevel))
	ahead := a.prepareFirstRunDispatchAhead(t.Context(), firstRunDispatchAheadRequest{
		identity: preparedFirstRunIdentity(), describe: func(context.Context, string) {},
		open: func(string, string) (*runReturnChannel, error) {
			return nil, errors.New(dispatchAheadBindErrorText)
		}})
	requireClosedWithin(t, ahead.done, "the bind")
	a.closeFirstRunDispatchAhead(ahead)
	require.Equal(t, map[string]int{"debug": 1}, countAheadLogLevels(log.String(), dispatchAheadBindErrorText), log.String())
}

// TestTheSweepDescribesItsMailboxAhead: the mailbox the sweep's link names
// is judged before the listener started ahead is reported, which is before
// the sweep can write to it.
func TestTheSweepDescribesItsMailboxAhead(t *testing.T) {
	f := newDispatchAheadFixture(t, false)
	ctx, cancel := context.WithTimeout(t.Context(), dispatchAheadWaitBound)
	defer cancel()
	log := &cancelOnLine{text: firstRunDispatchPreparedMessage, cancel: cancel}
	a := f.newApp(t, log)

	_ = a.RunScript(ctx, "mark", RunOptions{OnError: OnErrorContinue, ReturnEndpoint: f.endpoint})
	require.NotEmpty(t, log.snapshot, "the listener was started ahead")
	var judged []string
	for _, raw := range strings.Split(log.snapshot, "\n") {
		var line map[string]any
		if json.Unmarshal([]byte(raw), &line) != nil {
			continue
		}
		message, _ := line[dispatchAheadMessageLogField].(string)
		if !strings.HasPrefix(message, dispatchAheadJudgedLocalText) {
			continue
		}
		remote, _ := line[dispatchAheadRemoteLogField].(string)
		judged = append(judged, remote)
	}
	require.Equal(t, []string{f.mailbox}, judged, "the sweep's mailbox, and only it, was described ahead")
}

// TestAPlanFailureWhileTheMailboxIsDescribedBindsNothing: a plan that fails
// while the mailbox is still described stops the goroutine before it binds.
func TestAPlanFailureWhileTheMailboxIsDescribedBindsNothing(t *testing.T) {
	f := newDispatchAheadFixture(t, true)
	slowMailboxDescriptionGit(t)
	log := &aheadLog{}
	a := f.newApp(t, log)

	err := a.RunScript(t.Context(), "mark", RunOptions{OnError: OnErrorContinue, ReturnEndpoint: f.endpoint})
	require.ErrorContains(t, err, "plan: ", "the plan failed")
	require.NotContains(t, log.String(), firstRunDispatchPreparedMessage, "no listener was started after the plan failed")
	f.requireNothingLeft(t)
}

// TestTheDispatchAheadEndsOnlyAfterItsBind: the goroutine is done only once
// the bind returned, so a sweep that waits for it cannot return while it
// can still bind.
func TestTheDispatchAheadEndsOnlyAfterItsBind(t *testing.T) {
	a := newTestApp(t.TempDir(), &config.File{}, zerolog.Nop())
	entered, release := make(chan struct{}), make(chan struct{})
	ahead := a.prepareFirstRunDispatchAhead(t.Context(), firstRunDispatchAheadRequest{
		mailboxes: []string{dispatchAheadMailboxA}, identity: preparedFirstRunIdentity(),
		describe: func(context.Context, string) {},
		open: func(string, string) (*runReturnChannel, error) {
			close(entered)
			<-release
			return nil, nil
		}})
	requireClosedWithin(t, entered, "the bind")
	select {
	case <-ahead.done:
		close(release)
		t.Fatal("the goroutine was done while it was still binding")
	default:
	}
	close(release)
	a.closeFirstRunDispatchAhead(ahead)
}

// TestTheDispatchAheadBindsOnlyAfterTheIdentityIsAwaited: every mailbox is
// described, then the identity awaited, then the listener bound.
func TestTheDispatchAheadBindsOnlyAfterTheIdentityIsAwaited(t *testing.T) {
	a := newTestApp(t.TempDir(), &config.File{}, zerolog.Nop())
	order := &orderRecord{}
	var opened string
	identity := &heldIdentity{durable: make(chan struct{}), order: order}
	close(identity.durable)
	ahead := a.prepareFirstRunDispatchAhead(t.Context(), firstRunDispatchAheadRequest{
		endpoint: dispatchAheadEndpoint, mailboxes: []string{dispatchAheadMailboxA, dispatchAheadMailboxB},
		identity: identity,
		describe: func(_ context.Context, mailbox string) { order.add(mailbox) },
		open: func(endpoint, _ string) (*runReturnChannel, error) {
			order.add(dispatchAheadOpenedStep)
			opened = endpoint
			return nil, nil
		}})
	_, err := ahead.take()
	require.NoError(t, err)
	a.closeFirstRunDispatchAhead(ahead)
	require.Equal(t, []string{dispatchAheadMailboxA, dispatchAheadMailboxB, dispatchAheadAwaitedStep, dispatchAheadOpenedStep},
		order.list())
	require.Equal(t, dispatchAheadEndpoint, opened, "the listener is bound for the sweep's endpoint")
}

// TestTheSweepsDispatchAheadAwaitsItsOwnIdentity: the sweep hands the
// goroutine the identity it is making durable, its return address and the
// mailbox its link names.
func TestTheSweepsDispatchAheadAwaitsItsOwnIdentity(t *testing.T) {
	f := newDispatchAheadFixture(t, false)
	a := f.newApp(t, io.Discard)
	identity := &heldIdentity{durable: make(chan struct{})}
	request := a.newFirstRunDispatchAheadRequest(RunOptions{ReturnEndpoint: f.endpoint, ReturnListen: f.address}, identity)
	require.Same(t, identity, request.identity)
	require.Equal(t, f.endpoint, request.endpoint)
	require.Equal(t, f.address, request.listen)
	require.Equal(t, []string{f.mailbox}, request.mailboxes)
	require.NotNil(t, request.describe)
	require.NotNil(t, request.open)
}

// TestClosingTheDispatchAheadStopsItsDescription: the sweep's close ends a
// description still running, and nothing is bound after it.
func TestClosingTheDispatchAheadStopsItsDescription(t *testing.T) {
	a := newTestApp(t.TempDir(), &config.File{}, zerolog.Nop())
	describing := make(chan struct{})
	var isOpened bool
	ahead := a.prepareFirstRunDispatchAhead(t.Context(), firstRunDispatchAheadRequest{
		mailboxes: []string{dispatchAheadMailboxA}, identity: preparedFirstRunIdentity(),
		describe: func(ctx context.Context, _ string) {
			close(describing)
			<-ctx.Done()
		},
		open: func(string, string) (*runReturnChannel, error) {
			isOpened = true
			return nil, nil
		}})
	requireClosedWithin(t, describing, "the description")
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		a.closeFirstRunDispatchAhead(ahead)
	}()
	requireClosedWithin(t, closed, "the close of a sweep that stopped")
	require.False(t, isOpened, "nothing was bound after the sweep stopped")
}

// TestAnInterruptBeforeTheBindKeepsTheListenerUnbound: an interrupt while
// the identity is made durable keeps the goroutine from binding, and a
// sweep that still takes the listener is told why there is none.
func TestAnInterruptBeforeTheBindKeepsTheListenerUnbound(t *testing.T) {
	a := newTestApp(t.TempDir(), &config.File{}, zerolog.Nop())
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	identity := &heldIdentity{durable: make(chan struct{})}
	var isOpened bool
	ahead := a.prepareFirstRunDispatchAhead(ctx, firstRunDispatchAheadRequest{
		identity: identity, describe: func(context.Context, string) {},
		open: func(string, string) (*runReturnChannel, error) {
			isOpened = true
			return nil, nil
		}})
	cancel()
	close(identity.durable)
	channel, err := ahead.take()
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, channel)
	a.closeFirstRunDispatchAhead(ahead)
	require.False(t, isOpened, "nothing was bound after the interrupt")
}

// TestAnInterruptDuringTheIdentityWaitKeepsTheListenerUnbound: an
// interrupt, or the sweep's close, that lands while the goroutine waits for
// the identity keeps it from binding once the identity is durable.
func TestAnInterruptDuringTheIdentityWaitKeepsTheListenerUnbound(t *testing.T) {
	for _, stopping := range []string{"interrupt", "close"} {
		t.Run(stopping, func(t *testing.T) {
			a := newTestApp(t.TempDir(), &config.File{}, zerolog.Nop())
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			identity := &heldIdentity{durable: make(chan struct{}), entered: make(chan struct{})}
			described := make(chan context.Context, 1)
			var isOpened atomic.Bool
			ahead := a.prepareFirstRunDispatchAhead(ctx, firstRunDispatchAheadRequest{
				mailboxes: []string{dispatchAheadMailboxA}, identity: identity,
				describe: func(aheadCtx context.Context, _ string) { described <- aheadCtx },
				open: func(string, string) (*runReturnChannel, error) {
					isOpened.Store(true)
					return nil, nil
				}})
			requireClosedWithin(t, identity.entered, "the identity wait")
			if stopping == "interrupt" {
				cancel()
				close(identity.durable)
				channel, err := ahead.take()
				require.ErrorIs(t, err, context.Canceled)
				require.Nil(t, channel)
				a.closeFirstRunDispatchAhead(ahead)
			} else {
				closed := make(chan struct{})
				go func() {
					defer close(closed)
					a.closeFirstRunDispatchAhead(ahead)
				}()
				requireClosedWithin(t, (<-described).Done(), "the close's stop")
				close(identity.durable)
				requireClosedWithin(t, closed, "the close of a sweep that stopped")
			}
			require.False(t, isOpened.Load(), "nothing was bound after the sweep stopped")
		})
	}
}

// TestAPanicAheadFailsTheSweepItWouldServe: a panic on the goroutine is the
// error the sweep takes, said once at error level, and a listener bound
// before it is closed.
func TestAPanicAheadFailsTheSweepItWouldServe(t *testing.T) {
	log := &aheadLog{}
	a := newTestApp(t.TempDir(), &config.File{}, zerolog.New(log).Level(zerolog.TraceLevel))
	t.Run("while describing", func(t *testing.T) {
		ahead := a.prepareFirstRunDispatchAhead(t.Context(), firstRunDispatchAheadRequest{
			mailboxes: []string{dispatchAheadMailboxA}, identity: preparedFirstRunIdentity(),
			describe: func(context.Context, string) { panic(dispatchAheadPanicText) },
			open:     func(string, string) (*runReturnChannel, error) { return nil, nil }})
		channel, err := ahead.take()
		require.ErrorContains(t, err, dispatchAheadPanicText)
		require.Nil(t, channel)
		a.closeFirstRunDispatchAhead(ahead)
		require.Equal(t, map[string]int{"error": 1}, countAheadLogLevels(log.String(), firstRunDispatchPanicMessage),
			log.String())
	})
	t.Run("after the bind", func(t *testing.T) {
		panicking := newTestApp(t.TempDir(), &config.File{}, zerolog.New(panicOnLine{text: firstRunDispatchPreparedMessage}))
		var address string
		ahead := panicking.prepareFirstRunDispatchAhead(t.Context(), firstRunDispatchAheadRequest{
			identity: preparedFirstRunIdentity(), describe: func(context.Context, string) {},
			open: func(string, string) (*runReturnChannel, error) {
				channel := startTestReturnChannel(t)
				address = channel.server.address
				return channel, nil
			}})
		channel, err := ahead.take()
		require.ErrorContains(t, err, dispatchAheadPanicText)
		require.Nil(t, channel, "a listener that comes with an error is not handed over")
		panicking.closeFirstRunDispatchAhead(ahead)
		requireNotListening(t, address)
	})
}

// The sweep's close waits for the goroutine that opens the listener ahead,
// so a listener it opens after the sweep returned cannot be left open.
func TestClosingTheDispatchAheadWaitsForItsGoroutine(t *testing.T) {
	const stillRunning = 50 * time.Millisecond
	a := newTestApp(t.TempDir(), &config.File{}, zerolog.Nop())
	ahead := &firstRunDispatchAhead{done: make(chan struct{}), stop: func() {}}
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		a.closeFirstRunDispatchAhead(ahead)
	}()
	select {
	case <-closed:
		t.Fatal("the close returned while the goroutine could still open the listener")
	case <-time.After(stillRunning):
	}
	close(ahead.done)
	requireClosedWithin(t, closed, "the close once the goroutine ended")
}
