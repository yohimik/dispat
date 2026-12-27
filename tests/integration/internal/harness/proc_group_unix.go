//go:build !windows

package harness

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	processScopeRoleEnv         = "DISPAT_IT_HARNESS_PROCESS_SCOPE"
	processScopeBootstrapRole   = "bootstrap"
	processScopeAnchorRole      = "anchor"
	processScopeSweeperRole     = "sweeper"
	processScopeRequestFD       = 3
	processScopeResponseFD      = 4
	processScopeReadyFD         = 5
	processScopeRequestName     = "process scope request"
	processScopeResponseName    = "process scope response"
	processScopeReadyName       = "process scope readiness"
	processScopeReadyMessage    = "ready\n"
	processScopeHelperExitCode  = 1
	processScopeAnchorDirectory = "/"

	processScopeStartErrorFormat      = "starting the process scope for %q: %w"
	processScopeStartupReplyError     = "process scope reported %q before exec"
	processScopeExecOperation         = "fork/exec"
	processScopeEmptyStatusError      = "process scope closed without confirming cleanup"
	processScopeResponseErrorFormat   = "process scope response after members %q: %w"
	processScopeUnexpectedExitError   = "sweeper returned without a SIGKILL status"
	processScopeDeadlineFormat        = "%d\n"
	processScopeIsolationErrorFormat  = "anchor group %d is not isolated in test session %d"
	processScopeWrongGroupErrorFormat = "joined process group %d, expected %d"
	processScopeGroupSweepErrorFormat = "stopping process group %d in session %d: %w"
	processScopeMembersErrorFormat    = "session %d still has running members (group, state, pid, command): %q: %w"
	processScopeListErrorFormat       = "listing members of session %d: %w"
	processScopeMemberSIDErrorFormat  = "checking the session of process %d: %w"
	processScopeMinimumGroupID        = 2
	processScopePollInterval          = 10 * time.Millisecond
	processScopePsBinary              = "/bin/ps"
	processScopePsWideFlag            = "-ww"
	processScopePsAllFlag             = "-ax"
	processScopePsFormatFlag          = "-o"
	processScopePsFormat              = "pgid=,stat=,pid=,command="
	processScopeLineSeparator         = "\n"
	processScopePsMinimumFields       = 3
	processScopePsGroupField          = 0
	processScopePsStateField          = 1
	processScopePsPIDField            = 2
	processScopePsZombieState         = "Z"
)

type processScope struct {
	requests, responses *os.File
}

func startScopedProcess(cmd *exec.Cmd) (_ processScope, err error) {
	if cmd.Err != nil {
		return processScope{}, cmd.Err
	}
	launcher, err := os.Executable()
	if err != nil {
		return processScope{}, err
	}
	requests, requestWriter, err := os.Pipe()
	if err != nil {
		return processScope{}, err
	}
	defer requests.Close()
	responseReader, responses, err := os.Pipe()
	if err != nil {
		_ = requestWriter.Close()
		return processScope{}, err
	}
	defer responses.Close()
	scope := processScope{requests: requestWriter, responses: responseReader}
	defer func() {
		if err != nil {
			scope.close()
		}
	}()

	readyReader, readyWriter, err := os.Pipe()
	if err != nil {
		return processScope{}, err
	}
	defer readyReader.Close()
	defer readyWriter.Close()

	target, args := cmd.Path, cmd.Args
	cmd.Path = launcher
	cmd.Args = append([]string{launcher, target}, args...)
	cmd.Env = append(cmd.Env, processScopeRoleEnv+"="+processScopeBootstrapRole)
	cmd.ExtraFiles = []*os.File{requests, responses, readyWriter}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	err = cmd.Start()
	cmd.Path, cmd.Args = target, args
	if err != nil {
		return processScope{}, err
	}
	_ = requests.Close()
	_ = responses.Close()
	_ = readyWriter.Close()
	if err = waitForScopeExec(readyReader, target); err != nil {
		scope.close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return processScope{}, fmt.Errorf(processScopeStartErrorFormat, target, err)
	}
	return scope, nil
}

func waitForScopeExec(ready *os.File, target string) error {
	if err := ready.SetReadDeadline(time.Now().Add(waitLimit)); err != nil {
		return err
	}
	reply, err := io.ReadAll(ready)
	if err != nil {
		return err
	}
	status := string(reply)
	if status == processScopeReadyMessage {
		return nil
	}
	if encodedErrno, ready := strings.CutPrefix(status, processScopeReadyMessage); ready {
		errno, err := strconv.Atoi(strings.TrimSpace(encodedErrno))
		if err == nil {
			return &os.PathError{Op: processScopeExecOperation, Path: target, Err: syscall.Errno(errno)}
		}
	}
	return fmt.Errorf(processScopeStartupReplyError, status)
}

func (scope processScope) close() {
	_ = scope.requests.Close()
	_ = scope.responses.Close()
}

func (scope processScope) finish(ctx context.Context) error {
	_ = scope.requests.Close()
	deadline, _ := ctx.Deadline()
	if err := scope.responses.SetReadDeadline(deadline); err != nil {
		return err
	}
	_, err := io.Copy(io.Discard, scope.responses)
	return err
}

type processScopeReport struct {
	Members []string
	Stopped bool
	Error   string
}

func (scope processScope) terminate(ctx context.Context, _ *os.Process) error {
	deadline, _ := ctx.Deadline()
	if err := scope.requests.SetWriteDeadline(deadline); err != nil {
		return err
	}
	if err := scope.responses.SetReadDeadline(deadline); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(scope.requests, processScopeDeadlineFormat, deadline.UnixNano()); err != nil {
		return err
	}
	_ = scope.requests.Close()
	replies := json.NewDecoder(scope.responses)
	var members []string
	var stopped bool
	for {
		var report processScopeReport
		if err := replies.Decode(&report); err != nil {
			if !errors.Is(err, io.EOF) {
				return fmt.Errorf(processScopeResponseErrorFormat, members, err)
			}
			break
		}
		switch {
		case report.Error != "":
			return errors.New(report.Error)
		case report.Stopped:
			stopped = true
		default:
			members = report.Members
		}
	}
	if !stopped {
		return errors.New(processScopeEmptyStatusError)
	}
	return nil
}

// The bootstrap execs dispat in the PID returned by Cmd.Start. The anchor
// stays in that session in its own group, even after Cmd.Wait reaps dispat.
func init() {
	switch os.Getenv(processScopeRoleEnv) {
	case processScopeBootstrapRole:
		ready := inheritedScopeFile(processScopeReadyFD, processScopeReadyName)
		if err := bootstrapProcessScope(ready); err != nil {
			_, _ = io.WriteString(ready, err.Error())
		}
	case processScopeAnchorRole:
		requests := inheritedScopeFile(processScopeRequestFD, processScopeRequestName)
		responses := inheritedScopeFile(processScopeResponseFD, processScopeResponseName)
		runProcessScopeAnchor(requests, responses)
		os.Exit(0)
	case processScopeSweeperRole:
		if err := sweepJoinedProcessGroup(); err != nil {
			_, _ = fmt.Fprintln(os.Stderr, err)
		}
	default:
		return
	}
	os.Exit(processScopeHelperExitCode)
}

func inheritedScopeFile(fd uintptr, name string) *os.File {
	syscall.CloseOnExec(int(fd))
	return os.NewFile(fd, name)
}

func bootstrapProcessScope(ready *os.File) error {
	requests := inheritedScopeFile(processScopeRequestFD, processScopeRequestName)
	responses := inheritedScopeFile(processScopeResponseFD, processScopeResponseName)
	anchor := exec.Command(os.Args[0])
	anchor.Dir = processScopeAnchorDirectory
	anchor.Env = append(os.Environ(), processScopeRoleEnv+"="+processScopeAnchorRole)
	anchor.ExtraFiles = []*os.File{requests, responses}
	anchor.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	err := anchor.Start()
	_ = requests.Close()
	_ = responses.Close()
	if err != nil {
		return err
	}
	_ = anchor.Process.Release()

	if err := os.Unsetenv(processScopeRoleEnv); err != nil {
		return err
	}
	if _, err := io.WriteString(ready, processScopeReadyMessage); err != nil {
		return err
	}
	err = syscall.Exec(os.Args[1], os.Args[2:], os.Environ())
	if errno, ok := err.(syscall.Errno); ok {
		_, _ = fmt.Fprintln(ready, int(errno))
		return nil
	}
	return err
}

func runProcessScopeAnchor(requests, responses *os.File) {
	var unixNano int64
	if _, err := fmt.Fscan(bufio.NewReader(requests), &unixNano); err != nil {
		return
	}
	deadline := time.Unix(0, unixNano)
	_ = responses.SetWriteDeadline(deadline)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	reports := json.NewEncoder(responses)
	if err := stopProcessScope(ctx, reports); err != nil {
		_ = reports.Encode(processScopeReport{Error: err.Error()})
		return
	}
	_ = reports.Encode(processScopeReport{Stopped: true})
}

type processScopeMember struct {
	groupID int
	line    string
}

func stopProcessScope(ctx context.Context, reports *json.Encoder) error {
	sessionID, err := processSessionID(0)
	if err != nil {
		return err
	}
	anchorGroup := syscall.Getpgrp()
	if sessionID < processScopeMinimumGroupID || anchorGroup == sessionID {
		return fmt.Errorf(processScopeIsolationErrorFormat, anchorGroup, sessionID)
	}
	poll := time.NewTicker(processScopePollInterval)
	defer poll.Stop()

	var currentLines []string
	for {
		members, err := liveProcessScopeMembers(ctx, sessionID, anchorGroup)
		if err != nil {
			if ctx.Err() != nil {
				return fmt.Errorf(processScopeMembersErrorFormat, sessionID, currentLines, ctx.Err())
			}
			return err
		}
		if len(members) == 0 {
			return nil
		}
		currentLines = currentLines[:0]
		var groups []int
		for _, member := range members {
			currentLines = append(currentLines, member.line)
			groups = append(groups, member.groupID)
		}
		if err := reports.Encode(processScopeReport{Members: currentLines}); err != nil {
			return err
		}
		slices.Sort(groups)
		for _, group := range slices.Compact(groups) {
			if err := startProcessGroupSweeper(ctx, group); err != nil {
				return fmt.Errorf(processScopeGroupSweepErrorFormat, group, sessionID, err)
			}
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf(processScopeMembersErrorFormat, sessionID, currentLines, ctx.Err())
		case <-poll.C:
		}
	}
}

func liveProcessScopeMembers(ctx context.Context, sessionID, anchorGroup int) ([]processScopeMember, error) {
	output, err := exec.CommandContext(ctx, processScopePsBinary, processScopePsWideFlag,
		processScopePsAllFlag, processScopePsFormatFlag, processScopePsFormat).Output()
	if err != nil {
		return nil, fmt.Errorf(processScopeListErrorFormat, sessionID, err)
	}
	var members []processScopeMember
	for line := range strings.SplitSeq(string(output), processScopeLineSeparator) {
		fields := strings.Fields(line)
		if len(fields) < processScopePsMinimumFields || strings.HasPrefix(fields[processScopePsStateField], processScopePsZombieState) {
			continue
		}
		groupID, groupErr := strconv.Atoi(fields[processScopePsGroupField])
		pid, pidErr := strconv.Atoi(fields[processScopePsPIDField])
		if groupErr != nil || pidErr != nil || groupID < processScopeMinimumGroupID || groupID == anchorGroup {
			continue
		}
		sid, err := processSessionID(pid)
		if errors.Is(err, syscall.ESRCH) || errors.Is(err, syscall.EPERM) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf(processScopeMemberSIDErrorFormat, pid, err)
		}
		if sid == sessionID {
			members = append(members, processScopeMember{groupID: groupID, line: strings.TrimSpace(line)})
		}
	}
	return members, nil
}

// Joining the group is checked by the kernel against the anchor's session.
// Sending a signal to the sweeper's own group then pins the group identity
// through delivery, even if a PID or group from the listing was recycled.
func startProcessGroupSweeper(ctx context.Context, groupID int) error {
	sweeper := exec.CommandContext(ctx, os.Args[0], strconv.Itoa(groupID))
	sweeper.Env = append(os.Environ(), processScopeRoleEnv+"="+processScopeSweeperRole)
	sweeper.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pgid: groupID}
	output, err := sweeper.CombinedOutput()
	if err == nil {
		return errors.New(processScopeUnexpectedExitError)
	}
	if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.ESRCH) {
		return nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		status := exitErr.Sys().(syscall.WaitStatus)
		if status.Signaled() && status.Signal() == syscall.SIGKILL {
			return nil
		}
	}
	return fmt.Errorf("%w: %s", err, output)
}

func sweepJoinedProcessGroup() error {
	expected, err := strconv.Atoi(os.Args[1])
	if err != nil {
		return err
	}
	if actual := syscall.Getpgrp(); actual != expected || expected < processScopeMinimumGroupID {
		return fmt.Errorf(processScopeWrongGroupErrorFormat, actual, expected)
	}
	return syscall.Kill(0, syscall.SIGKILL)
}
