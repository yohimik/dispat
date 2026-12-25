// Package script executes package scripts through a configurable shell.
package script

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/kit/pkg/logger"

	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
)

// Runnerx executes a shell command inside a package folder. env entries
// ("KEY=value") are added on top of the parent process environment.
type Runnerx interface {
	Run(ctx context.Context, dir, command string, env []string, stdout, stderr io.Writer) error
}

// DefaultShell is the shell a runner falls back to when none is configured.
// It is a function rather than a slice so no caller can edit the default out
// from under the others.
func DefaultShell() []string { return []string{"/bin/sh", "-c"} }

// SetProcessGroup puts a command in a process group of its own, where the
// platform has them, so cancelling it signals the children it left behind
// rather than only the shell holding their output pipes.
//
// Exported for the one command outside this package that runs a shell string
// of its own: `dispat install --pipe` feeds the command it is given on the
// standard input, which no Runnerx does, and an interrupt reaching an unpacker
// halfway through a folder on PATH has to reach all of it.
func SetProcessGroup(cmd *exec.Cmd) { setSysProcAttr(cmd) }

// SetProcessGroupForce gives a command the same isolation but force-kills the
// group on cancellation. Authoring uses this for an interactive editor tree:
// a descendant that ignores TERM must not outlive a cancelled commit while
// retaining Git's output pipes.
func SetProcessGroupForce(cmd *exec.Cmd) { setSysProcAttrForce(cmd) }

// ShellRunner runs commands through a shell, like npm scripts do.
type ShellRunner struct {
	// CheckoutRoot is set by the coordinator when this shell belongs to an
	// isolated checkout. A Docker override must use the same materialization.
	CheckoutRoot string
	// Shell is the command prefix the script is appended to, e.g.
	// ["bash", "-c"] or ["cmd", "/C"]. Defaults to ["/bin/sh", "-c"].
	Shell []string
	// WaitDelay bounds how long Run keeps waiting for the script's output
	// pipes after its process exited or its context was cancelled (see
	// exec.Cmd.WaitDelay). Zero means the 5s default.
	WaitDelay time.Duration
	// RequireStoppedGroup is for commands whose completion permits a signed
	// task result or cancellation acknowledgement. The owned process group
	// must be gone before Run returns a settled outcome.
	RequireStoppedGroup bool
	// Log records execution metadata at trace level. The zero
	// Logger writes nowhere, which is what the callers that have none get.
	Log zerolog.Logger
	// log is the logger this package's own runtimes hand over, which Log is
	// converted to when they did not.
	log *logger.Logger
}

const (
	hostBuildCommandError            = "dispat:build requires a Docker build definition"
	strictProcessGroupUnsettledError = "script process group remains unsettled"
	strictProcessGroupStoppedError   = "script left a background process that was stopped"
	strictScriptWaitDelay            = 150 * time.Millisecond
)

var (
	// ErrProcessGroupUnsettled means Run could not prove that the owned process
	// group stopped. A caller must retain its physical task lease.
	ErrProcessGroupUnsettled = errors.New(strictProcessGroupUnsettledError)
	// ErrProcessGroupStopped means a shell exited while descendants remained;
	// strict execution stopped them, so the command cannot count as success.
	ErrProcessGroupStopped = errors.New(strictProcessGroupStoppedError)
)

// IsBuildCommand guards the reserved Buildx marker, including arguments a
// run or exec invocation appended to the last command.
func IsBuildCommand(command string) bool {
	rest, found := strings.CutPrefix(strings.TrimSpace(command), models.BuildCommand)
	return found && (rest == "" || strings.ContainsAny(rest[:1], " \t\n\r"))
}

var _ Runnerx = (*ShellRunner)(nil)

func (r *ShellRunner) Run(ctx context.Context, dir, command string, env []string, stdout, stderr io.Writer) error {
	if IsBuildCommand(command) {
		return errors.New(hostBuildCommandError)
	}
	shell := r.Shell
	if len(shell) == 0 {
		shell = DefaultShell()
	}
	args := append(append([]string{}, shell[1:]...), command)
	cmd := exec.CommandContext(ctx, shell[0], args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	// A script may leave children behind (a daemon, a background upload), and
	// they inherit the output pipes. Killing only the shell on cancellation
	// would leave those children holding the pipes and Wait blocked on them
	// indefinitely, so on unix the script runs in its own process group and
	// cancellation signals the whole group (script_unix.go). WaitDelay is the
	// backstop for anything that escapes the group: after it, Wait stops
	// waiting for the pipes. A script whose own process succeeded but whose
	// surviving children forced that timeout has still succeeded —
	// backgrounding a daemon is legitimate — so ErrWaitDelay maps to nil.
	setSysProcAttr(cmd)
	cmd.WaitDelay = r.WaitDelay
	if cmd.WaitDelay == 0 {
		cmd.WaitDelay = 5 * time.Second
	}
	if r.RequireStoppedGroup && cmd.WaitDelay > strictScriptWaitDelay {
		cmd.WaitDelay = strictScriptWaitDelay
	}
	// Record execution context and timing without copying a shell command
	// that may contain literal credentials into the log.
	started := time.Now()
	err := cmd.Run()
	if r.RequireStoppedGroup {
		err = settleOwnedProcessGroup(cmd, err)
	} else if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	if log := r.resolveLogger(); log.IsEnabled(logger.LevelTrace) {
		log.Trace("script finished",
			logger.Str("shell", shell[0]),
			logger.Str("dir", dir),
			logger.Int("commandBytes", len(command)),
			logger.Int("env", len(env)),
			logger.Duration("took", time.Since(started)),
			logger.Err(err))
	}
	return err
}

func (r *ShellRunner) resolveLogger() *logger.Logger {
	if r.log != nil {
		return r.log
	}
	return logbridge.FromZerolog(r.Log)
}
