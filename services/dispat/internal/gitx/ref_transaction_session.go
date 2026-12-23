// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

// One `git update-ref --stdin` kept open on a local repository, which moves
// a set of refs as one transaction of the repository's own ref backend: the
// backend receive-pack moves them with, under the same locks, the same
// checks and the same reference-transaction hook.
//
// The outcome is read from the protocol's own acknowledgements, never from
// git's wording. Git prepares a transaction (takes every lock and checks
// every expected old value) before it commits it, and commits only when it
// is told to. So a transaction that did not answer `prepare: ok` moved
// nothing, and one told to commit that did not answer `commit: ok` may have
// moved everything: that one is unknown, as a push that lost its connection
// is. A process that loses its standard input before it was told to commit
// aborts, releasing its locks; that is how a cancelled or idle session ends.

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

const (
	refTransactionCommandName    = "update-ref"
	refTransactionStdinFlag      = "--stdin"
	refTransactionStartStep      = "start"
	refTransactionPrepareStep    = "prepare"
	refTransactionCommitStep     = "commit"
	refTransactionCommittedStep  = "committed"
	refTransactionAnswerSuffix   = ": ok"
	refTransactionLineTerminator = "\n"
	// refTransactionIdleTimeout ends a session nobody used for this long, so a
	// repository is not held open between the bursts of a run.
	refTransactionIdleTimeout = 2 * time.Second
	// refTransactionStopTimeout is how long a session that lost its standard
	// input is given to abort and release its locks before it is stopped.
	refTransactionStopTimeout = 10 * time.Second
	// refTransactionDescribeTimeout is how long a process that stopped
	// answering is given to exit before its failure is described without
	// its exit status.
	refTransactionDescribeTimeout = time.Second
	// refTransactionWaitDelay bounds Wait once the process is gone and only a
	// descendant holds its output open.
	refTransactionWaitDelay = 10 * time.Second
	// refTransactionAnswerBufferCount is how many answers the reader keeps
	// while nobody waits for them: a transaction has three.
	refTransactionAnswerBufferCount = 4
	// refTransactionErrorMaximumBytes bounds what is kept of the session's
	// standard error, which is only ever shown, never read.
	refTransactionErrorMaximumBytes = 4 << 10

	refTransactionOpenedMessage     = "ref transaction session opened"
	refTransactionClosedMessage     = "ref transaction session ended"
	refTransactionStoppedMessage    = "a ref transaction session was stopped before it ended; a ref lock it held may be left behind"
	refTransactionPIDField          = "pid"
	refTransactionDirField          = "dir"
	refTransactionEndedErrorText    = "the ref transaction session ended"
	refTransactionAnswerErrorFormat = "the ref transaction session answered %q to %s"
	refTransactionStartErrorFormat  = "gitx: starting a ref transaction session in %s: %w"
	refTransactionGateErrorFormat   = "%w: waiting for the ref transaction session: %w"
	refTransactionCauseErrorFormat  = "%w: %w"
	refTransactionStepErrorFormat   = "%s: %w"
	refTransactionWordsErrorFormat  = "%s: %w: %s"
)

// refTransactionOutcome is what became of one transaction.
type refTransactionOutcome int

const (
	// refTransactionCommitted is a transaction git acknowledged committing.
	refTransactionCommitted refTransactionOutcome = iota + 1
	// refTransactionNotPrepared is a transaction git never acknowledged
	// preparing: it moved nothing.
	refTransactionNotPrepared
	// refTransactionUnknown is a transaction told to commit that git did not
	// acknowledge, or one whose caller stopped waiting.
	refTransactionUnknown
)

// refTransactionResult is the outcome and why, in git's own redacted words.
type refTransactionResult struct {
	outcome refTransactionOutcome
	reason  error
}

// refTransactionSession owns at most one process at a time; the
// localRepositoryRemote it belongs to owns the session.
type refTransactionSession struct {
	repository  *LocalGitx
	log         zerolog.Logger
	idleTimeout time.Duration
	// onStep, when set, runs before a step is sent and after a commit was
	// acknowledged, with the session's process: the one way a test reaches
	// a step of a real git process, which no other seam can stop at.
	onStep func(step string, process *os.Process)

	// gate is held by the one caller that uses the process. It is a
	// channel rather than a mutex so that a caller waiting behind a slow
	// transaction stops waiting when its own context ends.
	gate    chan struct{}
	process *refTransactionProcess
	idle    *time.Timer
}

func newRefTransactionSession(repository *LocalGitx, log zerolog.Logger) *refTransactionSession {
	return &refTransactionSession{repository: repository, log: log, gate: make(chan struct{}, 1)}
}

// enter takes the gate, or answers why the caller stopped waiting for it.
func (s *refTransactionSession) enter(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case s.gate <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *refTransactionSession) leave() {
	<-s.gate
}

// refTransactionProcess is one running `git update-ref --stdin`.
type refTransactionProcess struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stop   context.CancelFunc
	stderr *boundedErrorText
	// answers carries each line of standard output; it is closed when the
	// process ended and every line was read.
	answers chan string
	// exited is closed after Wait returned.
	exited chan struct{}
	// waitErr is how the process ended, once exited is closed.
	waitErr error
}

// apply runs commands as one transaction. Each command is one line of the
// stdin protocol without its terminator.
func (s *refTransactionSession) apply(ctx context.Context, commands []string) refTransactionResult {
	if err := s.enter(ctx); err != nil {
		return refTransactionResult{outcome: refTransactionNotPrepared,
			reason: fmt.Errorf(refTransactionGateErrorFormat, errRefTransactionStepNotSent, err)}
	}
	defer s.leave()
	if s.idle != nil {
		s.idle.Stop()
	}
	defer s.armIdleLocked()
	process, err := s.beginLocked(ctx)
	if err != nil {
		return refTransactionResult{outcome: refTransactionNotPrepared, reason: err}
	}
	request := strings.Join(slices.Concat(commands, []string{refTransactionPrepareStep}), refTransactionLineTerminator) +
		refTransactionLineTerminator
	if err := s.exchangeLocked(ctx, process, refTransactionPrepareStep, request); err != nil {
		// Nothing told the process to commit, so it aborts once its input ends.
		s.endLocked()
		return refTransactionResult{outcome: refTransactionNotPrepared, reason: err}
	}
	if err := s.exchangeLocked(ctx, process, refTransactionCommitStep, refTransactionCommitStep+refTransactionLineTerminator); err != nil {
		s.endLocked()
		if errors.Is(err, errRefTransactionStepNotSent) {
			return refTransactionResult{outcome: refTransactionNotPrepared, reason: err}
		}
		return refTransactionResult{outcome: refTransactionUnknown, reason: err}
	}
	s.notifyLocked(refTransactionCommittedStep, process)
	return refTransactionResult{outcome: refTransactionCommitted}
}

// beginLocked opens a transaction, on the running process when it still
// answers and on a new one otherwise. A process that does not answer the
// start of a transaction was told nothing, so it is ended and replaced once.
func (s *refTransactionSession) beginLocked(ctx context.Context) (*refTransactionProcess, error) {
	isFresh := s.process == nil
	for {
		if s.process == nil {
			process, err := s.startLocked(ctx)
			if err != nil {
				return nil, err
			}
			s.process = process
		}
		err := s.exchangeLocked(ctx, s.process, refTransactionStartStep, refTransactionStartStep+refTransactionLineTerminator)
		if err == nil {
			return s.process, nil
		}
		s.endLocked()
		if isFresh || ctx.Err() != nil {
			return nil, err
		}
		isFresh = true
	}
}

func (s *refTransactionSession) startLocked(ctx context.Context) (*refTransactionProcess, error) {
	gitInvocations.Add(1)
	// The process outlives the request that started it; it is ended by the
	// idle timer, by a failure or by close, never by one caller's context.
	running, stop := context.WithCancel(context.WithoutCancel(ctx))
	cmd := s.repository.newCommand(running, refTransactionCommandName, refTransactionStdinFlag)
	cmd.Env = append(s.repository.formatEnvironment(), localRemoteLocaleVariables, localRemoteLanguageVariable)
	cmd.WaitDelay = refTransactionWaitDelay
	script.SetProcessGroup(cmd)
	stderr := &boundedErrorText{maxBytes: refTransactionErrorMaximumBytes}
	cmd.Stderr = stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		stop()
		return nil, fmt.Errorf(refTransactionStartErrorFormat, s.repository.Dir, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stop()
		return nil, fmt.Errorf(refTransactionStartErrorFormat, s.repository.Dir, err)
	}
	if err := cmd.Start(); err != nil {
		stop()
		return nil, fmt.Errorf(refTransactionStartErrorFormat, s.repository.Dir, err)
	}
	process := &refTransactionProcess{
		cmd: cmd, stdin: stdin, stop: stop, stderr: stderr,
		answers: make(chan string, refTransactionAnswerBufferCount),
		exited:  make(chan struct{}),
	}
	go process.readAnswers(stdout)
	s.log.Trace().Str(refTransactionDirField, s.repository.Dir).Int(refTransactionPIDField, cmd.Process.Pid).
		Msg(refTransactionOpenedMessage)
	return process, nil
}

// readAnswers hands on every line the process prints until it ends, then
// waits for it. Nothing ever stops reading, so the process never blocks on a
// full pipe, and the answers it keeps are bounded by the protocol: one per
// step sent.
func (p *refTransactionProcess) readAnswers(stdout io.Reader) {
	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		select {
		case p.answers <- scanner.Text():
		default:
			// An answer nobody asked for; the protocol never sends one.
		}
	}
	close(p.answers)
	p.waitErr = p.cmd.Wait()
	p.stop()
	close(p.exited)
}

// errRefTransactionStepNotSent is a step the caller stopped waiting for
// before it was sent: git never saw it.
var errRefTransactionStepNotSent = errors.New("gitx: the ref transaction step was not sent")

// exchangeLocked sends one step and waits for its acknowledgement.
func (s *refTransactionSession) exchangeLocked(ctx context.Context, process *refTransactionProcess, step, request string) error {
	s.notifyLocked(step, process)
	if err := ctx.Err(); err != nil {
		return fmt.Errorf(refTransactionCauseErrorFormat, errRefTransactionStepNotSent, err)
	}
	if _, err := io.WriteString(process.stdin, request); err != nil {
		return process.describeEnd(step, err)
	}
	select {
	case answer, isOpen := <-process.answers:
		if !isOpen {
			return process.describeEnd(step, errors.New(refTransactionEndedErrorText))
		}
		if answer != step+refTransactionAnswerSuffix {
			return fmt.Errorf(refTransactionAnswerErrorFormat, answer, step)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *refTransactionSession) notifyLocked(step string, process *refTransactionProcess) {
	if s.onStep != nil {
		s.onStep(step, process.cmd.Process)
	}
}

// describeEnd is why a process stopped answering: how it exited, once it
// has, and its own redacted words. The process is waited for no longer than
// its words take to arrive: a process that wrote nothing it could not write
// has exited or is about to.
func (p *refTransactionProcess) describeEnd(step string, err error) error {
	timer := time.NewTimer(refTransactionDescribeTimeout)
	defer timer.Stop()
	select {
	case <-p.exited:
		if p.waitErr != nil {
			err = fmt.Errorf(refTransactionCauseErrorFormat, err, p.waitErr)
		}
	case <-timer.C:
	}
	if text := strings.TrimSpace(redactGitOutput(p.stderr.String(), nil)); text != "" {
		return fmt.Errorf(refTransactionWordsErrorFormat, step, err, text)
	}
	return fmt.Errorf(refTransactionStepErrorFormat, step, err)
}

// endLocked ends the running process. Closing its input makes git abort any
// transaction it has open, remove its lock files and exit. One that does not
// within the stop timeout is sent SIGTERM with its process group, on which
// git still removes its lock files; only a process that ignores that is
// killed, after the wait delay, and may leave a lock behind.
func (s *refTransactionSession) endLocked() {
	process := s.process
	if process == nil {
		return
	}
	s.process = nil
	_ = process.stdin.Close()
	timer := time.NewTimer(refTransactionStopTimeout)
	defer timer.Stop()
	select {
	case <-process.exited:
	case <-timer.C:
		process.stop()
		<-process.exited
		s.log.Debug().Str(refTransactionDirField, s.repository.Dir).Int(refTransactionPIDField, process.cmd.Process.Pid).
			Msg(refTransactionStoppedMessage)
	}
	s.log.Trace().Str(refTransactionDirField, s.repository.Dir).Int(refTransactionPIDField, process.cmd.Process.Pid).
		Msg(refTransactionClosedMessage)
}

func (s *refTransactionSession) armIdleLocked() {
	if s.process == nil {
		return
	}
	timeout := s.idleTimeout
	if timeout <= 0 {
		timeout = refTransactionIdleTimeout
	}
	if s.idle == nil {
		s.idle = time.AfterFunc(timeout, s.close)
		return
	}
	s.idle.Reset(timeout)
}

// close ends the session's process, if one runs. The next transaction starts
// another.
func (s *refTransactionSession) close() {
	s.gate <- struct{}{}
	defer s.leave()
	if s.idle != nil {
		s.idle.Stop()
	}
	s.endLocked()
}

// boundedErrorText keeps the last bytes a process writes to its standard
// error, where git's reason for a failure is, and drops what came before, so
// a process that writes without end (a trace, say) costs a bounded amount of
// memory and its reason is still kept.
type boundedErrorText struct {
	mu       sync.Mutex
	maxBytes int
	text     []byte
}

func (b *boundedErrorText) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.text = append(b.text, p[max(0, len(p)-b.maxBytes):]...)
	if excess := len(b.text) - b.maxBytes; excess > 0 {
		b.text = append(b.text[:0], b.text[excess:]...)
	}
	return len(p), nil
}

func (b *boundedErrorText) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.text)
}
