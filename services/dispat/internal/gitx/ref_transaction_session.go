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
//
// A transaction that moved nothing is git's refusal only when git said so:
// the process exited on its own with an error status. A process that could
// not start, or was ended by a signal, answered nothing, and its transaction
// is unknown, as a push whose helper died is.
//
// The start of a transaction, its commands and its prepare step go to git in
// one write, and their answers are read in order; the commit step is sent
// only after `prepare: ok`.

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/services/dispat/internal/script"
	"github.com/yohimik/kit/pkg/logger"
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

	refTransactionOpenedMessage  = "ref transaction session opened"
	refTransactionClosedMessage  = "ref transaction session ended"
	refTransactionStoppedMessage = "a ref transaction session was stopped before it ended"
	// refTransactionReplacedMessage is a running process that did not answer
	// the start of a transaction; it was told nothing to commit.
	refTransactionReplacedMessage = "a ref transaction session did not answer; the transaction starts on a new one"
	// refTransactionLockLeftMessage is the stop of a session with a
	// transaction open: git removes its lock files on SIGTERM, but one killed
	// after ignoring it leaves them, and each fails every later write of its
	// ref until it is deleted. A file found may also be another writer's of
	// that instant, so the line says what may be left, never that it is.
	refTransactionLockLeftMessage = "a ref transaction session was stopped with a transaction open; a lock file " +
		"it held may be left behind, which fails every write of its ref until it is deleted: once no dispat or " +
		"git process uses the repository, delete a <ref>.lock or packed-refs.lock of these refs that is still there; " +
		"a serving node removes those of its own cache itself once no git can still hold them"
	refTransactionLocksField = "locks"
	// refTransactionGitFolderName is a checkout's git directory, where the
	// lock files of a session in a checkout are.
	refTransactionGitFolderName = ".git"
	// refTransactionRefFieldIndex is the field of a command line that names
	// its ref: `update <ref> ...`, `verify <ref> ...`, `delete <ref> ...`.
	refTransactionRefFieldIndex     = 1
	refTransactionPIDField          = "pid"
	refTransactionStepsField        = "steps"
	refTransactionDurationField     = "took"
	refTransactionExchangedMessage  = "ref transaction steps exchanged"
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
	// stopTimeout, when set, replaces refTransactionStopTimeout.
	stopTimeout time.Duration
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
	process, err := s.prepareLocked(ctx, commands)
	if err != nil {
		return refTransactionResult{outcome: classifyUnprepared(process, err), reason: err}
	}
	if _, err := s.exchangeLocked(ctx, process, []string{refTransactionCommitStep}); err != nil {
		s.endLocked(commands)
		if errors.Is(err, errRefTransactionStepNotSent) {
			return refTransactionResult{outcome: refTransactionNotPrepared, reason: err}
		}
		return refTransactionResult{outcome: refTransactionUnknown, reason: err}
	}
	s.notifyLocked(refTransactionCommittedStep, process)
	return refTransactionResult{outcome: refTransactionCommitted}
}

// prepareLocked opens a transaction and prepares it, on the running process
// when it still answers and on a new one otherwise. A process that does not
// answer the start of a transaction was told to commit nothing, so it is
// ended and replaced once. On a failure the process is ended, and answered
// with the failure for classifyUnprepared; nil is a process that never ran.
func (s *refTransactionSession) prepareLocked(ctx context.Context, commands []string) (*refTransactionProcess, error) {
	isFresh := s.process == nil
	steps := slices.Concat([]string{refTransactionStartStep}, commands, []string{refTransactionPrepareStep})
	for {
		if s.process == nil {
			process, err := s.startLocked(ctx)
			if err != nil {
				return nil, err
			}
			s.process = process
		}
		process := s.process
		answered, err := s.exchangeLocked(ctx, process, steps)
		if err == nil {
			return process, nil
		}
		// Nothing told the process to commit, so it aborts once its input ends.
		s.endLocked(commands)
		if answered > 0 || isFresh || ctx.Err() != nil {
			return process, err
		}
		if log := gitLogger(s.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(refTransactionReplacedMessage,
				logger.Err(err),
				logger.Str(refTransactionDirField, s.repository.Dir),
			)
		}
		isFresh = true
	}
}

// commandRefs are the refs the command lines of one transaction name.
func commandRefs(commands []string) []string {
	refs := make([]string, 0, len(commands))
	for _, command := range commands {
		if fields := strings.Fields(command); len(fields) > refTransactionRefFieldIndex {
			refs = append(refs, fields[refTransactionRefFieldIndex])
		}
	}
	return refs
}

// classifyUnprepared is the outcome of a transaction that was never
// acknowledged as prepared. Only git's own refusal, a process that exited
// with an error status, and a caller that stopped waiting before a step was
// sent are not prepared; a process that could not start or was ended by a
// signal is unknown.
func classifyUnprepared(process *refTransactionProcess, err error) refTransactionOutcome {
	if errors.Is(err, errRefTransactionStepNotSent) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return refTransactionNotPrepared
	}
	if process == nil {
		return refTransactionUnknown
	}
	select {
	case <-process.exited:
	default:
		return refTransactionUnknown
	}
	var exitErr *exec.ExitError
	if errors.As(process.waitErr, &exitErr) && exitErr.Exited() && exitErr.ExitCode() > 0 {
		return refTransactionNotPrepared
	}
	return refTransactionUnknown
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
	if log := gitLogger(s.log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
		log.Trace(refTransactionOpenedMessage,
			logger.Str(refTransactionDirField, s.repository.Dir),
			logger.Int(refTransactionPIDField, cmd.Process.Pid),
		)
	}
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

// exchangeLocked sends lines in one write and waits for the acknowledgement
// of each step among them, in order, answering how many were acknowledged.
// A line that is a command and not a step has no answer.
func (s *refTransactionSession) exchangeLocked(ctx context.Context, process *refTransactionProcess, lines []string) (
	answeredCount int, err error) {
	var steps []string
	for _, line := range lines {
		if isRefTransactionStep(line) {
			s.notifyLocked(line, process)
			steps = append(steps, line)
		}
	}
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf(refTransactionCauseErrorFormat, errRefTransactionStepNotSent, err)
	}
	request := strings.Join(lines, refTransactionLineTerminator) + refTransactionLineTerminator
	started := time.Now()
	defer func() {
		if log := gitLogger(s.log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
			log.Trace(refTransactionExchangedMessage,
				logger.Err(err),
				logger.Str(refTransactionDirField, s.repository.Dir),
				logger.Strs(refTransactionStepsField, steps),
				logger.Duration(refTransactionDurationField, time.Since(started)),
			)
		}
	}()
	if _, err := io.WriteString(process.stdin, request); err != nil {
		return 0, process.describeEnd(steps[0], err)
	}
	for answered, step := range steps {
		select {
		case answer, isOpen := <-process.answers:
			if !isOpen {
				return answered, process.describeEnd(step, errors.New(refTransactionEndedErrorText))
			}
			if answer != step+refTransactionAnswerSuffix {
				return answered, fmt.Errorf(refTransactionAnswerErrorFormat, answer, step)
			}
		case <-ctx.Done():
			return answered, ctx.Err()
		}
	}
	return len(steps), nil
}

func isRefTransactionStep(line string) bool {
	switch line {
	case refTransactionStartStep, refTransactionPrepareStep, refTransactionCommitStep:
		return true
	}
	return false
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
// killed, after the wait delay, and may leave a lock behind. open are the
// command lines of the transaction the caller has open, nil between
// transactions; they are passed rather than kept, so a write's commands stay
// the caller's.
func (s *refTransactionSession) endLocked(open []string) {
	process := s.process
	if process == nil {
		return
	}
	s.process = nil
	_ = process.stdin.Close()
	timeout := s.stopTimeout
	if timeout <= 0 {
		timeout = refTransactionStopTimeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-process.exited:
	case <-timer.C:
		process.stop()
		<-process.exited
		s.logStopped(process, open)
	}
	if log := gitLogger(s.log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
		log.Trace(refTransactionClosedMessage,
			logger.Str(refTransactionDirField, s.repository.Dir),
			logger.Int(refTransactionPIDField, process.cmd.Process.Pid),
		)
	}
}

// logStopped says that a process was stopped: a warning when a transaction
// was open, with its refs and the lock files of them found still there,
// since outside a serving node's cache only the operator can delete one git
// left; a debug line otherwise, as no lock is held between transactions. Not
// every lock is looked for (a linked worktree's, a reftable's), so a warning
// names the refs either way.
func (s *refTransactionSession) logStopped(process *refTransactionProcess, open []string) {
	if len(open) == 0 {
		if log := gitLogger(s.log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(refTransactionStoppedMessage,
				logger.Str(refTransactionDirField, s.repository.Dir),
				logger.Int(refTransactionPIDField, process.cmd.Process.Pid),
			)
		}
		return
	}
	refs := commandRefs(open)
	var lockField logger.Field
	if locks := findLeftLocks(s.repository.Dir, refs); len(locks) > 0 {
		lockField = logger.Strs(refTransactionLocksField, locks)
	}
	gitLogger(s.log, logger.LevelWarn).Warn(refTransactionLockLeftMessage,
		logger.Str(refTransactionDirField, s.repository.Dir),
		logger.Int(refTransactionPIDField, process.cmd.Process.Pid),
		logger.Strs(localRemoteRefsField, refs), lockField,
	)
}

// findLeftLocks answers the lock files of refs, and packed-refs.lock, that
// exist in the repository at dir: a bare repository's own, or those in a
// checkout's git directory.
func findLeftLocks(dir string, refs []string) []string {
	var locks []string
	for _, gitDir := range []string{dir, filepath.Join(dir, refTransactionGitFolderName)} {
		candidates := []string{filepath.Join(gitDir, packedRefsLockName)}
		for _, ref := range refs {
			candidates = append(candidates, joinRefLockPath(gitDir, ref))
		}
		for _, lock := range candidates {
			if _, err := os.Lstat(lock); err == nil {
				locks = append(locks, lock)
			}
		}
	}
	return locks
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
	s.endLocked(nil)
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
