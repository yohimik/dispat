//go:build linux

package script

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

const (
	diagnosticFixtureRole          = "DISPAT_TEST_STOP_DIAGNOSTIC_ROLE"
	diagnosticFixturePID           = "orphan.pid"
	diagnosticFixtureCommandSecret = "private-zombie-command-marker"
	diagnosticFixtureEnvSecret     = "private-zombie-environment-marker"
)

func TestStrictStopDiagnosticReportsZombieAndRetainsUnsettled(t *testing.T) {
	switch os.Getenv(diagnosticFixtureRole) {
	case "zombie":
		os.Exit(0)
	case "launcher":
		child := exec.Command(os.Args[0], "-test.run=^TestStrictStopDiagnosticReportsZombieAndRetainsUnsettled$")
		child.Env = append(os.Environ(), diagnosticFixtureRole+"=zombie")
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		// Leave the child unwaited. The isolated driver adopts it just as
		// the container supervisor in the W1 fixture adopted its orphan.
		require.NoError(t, os.WriteFile(diagnosticFixturePID, []byte(strconv.Itoa(child.Process.Pid)), 0600))
		return
	case "driver":
		checkZombieStopDiagnostic(t)
		return
	}

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	driver := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStrictStopDiagnosticReportsZombieAndRetainsUnsettled$")
	driver.Env = append(os.Environ(), diagnosticFixtureRole+"=driver")
	output, err := driver.CombinedOutput()
	require.NoError(t, err, "%s", output)
}

func checkZombieStopDiagnostic(t *testing.T) {
	require.NoError(t, unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0))
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	var logs bytes.Buffer
	runner := ShellRunner{
		RequireStoppedGroup: true,
		Shell:               []string{os.Args[0], "-test.run=^TestStrictStopDiagnosticReportsZombieAndRetainsUnsettled$", "--"},
		Log:                 zerolog.New(&logs).Level(zerolog.ErrorLevel).With().Str("task", "fixture-task").Logger(),
	}
	err := runner.Run(ctx, dir, diagnosticFixtureCommandSecret,
		[]string{diagnosticFixtureRole + "=launcher", "SECRET=" + diagnosticFixtureEnvSecret}, io.Discard, io.Discard)
	pidBytes, readErr := os.ReadFile(filepath.Join(dir, diagnosticFixturePID))
	require.NoError(t, readErr)
	pid, parseErr := strconv.Atoi(string(pidBytes))
	require.NoError(t, parseErr)
	t.Cleanup(func() {
		_ = unix.Kill(pid, unix.SIGKILL)
		_, _ = unix.Wait4(pid, nil, 0, nil)
	})
	stat, statErr := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	require.NoError(t, statErr)
	after, found := strings.CutPrefix(string(stat[strings.LastIndexByte(string(stat), ')')+1:]), " ")
	require.True(t, found, "expected the fixture to leave a proc state")
	fields := strings.Fields(after)
	require.GreaterOrEqual(t, len(fields), 3)
	require.Equal(t, "Z", fields[0])
	require.Equal(t, strconv.Itoa(os.Getpid()), fields[1], "the driver must own the orphan")
	group, groupErr := strconv.Atoi(fields[2])
	require.NoError(t, groupErr)

	require.ErrorIs(t, err, ErrProcessGroupUnsettled, "the snapshot may not settle the pickup")
	require.Equal(t, strictProcessGroupUnsettledError, err.Error(), "the existing verdict is unchanged")
	require.NotContains(t, logs.String(), diagnosticFixtureCommandSecret)
	require.NotContains(t, logs.String(), diagnosticFixtureEnvSecret)
	lines := logLines(t, &logs)
	var started, observed map[string]any
	for _, line := range lines {
		switch line["message"] {
		case "strict process group stop proof is unresolved":
			started = line
		case "strict process group observation finished":
			observed = line
		}
	}
	require.NotNil(t, started, "missing immediate unsettled diagnostic: %s", &logs)
	require.Equal(t, "process-group-unsettled", started["reason"])
	require.Equal(t, "fixture-task", started["task"])
	require.Equal(t, float64(group), started["pgid"])
	require.NotNil(t, observed)
	require.Equal(t, "zombie-only-observed", observed["observation"])
	require.Equal(t, "unsettled", observed["proof"])
	require.Equal(t, "keep this pickup until exact settlement", observed["action"])
	require.Equal(t, []any{map[string]any{"pid": float64(pid), "state": "Z"}}, observed["members"])
}

func TestStrictStopDiagnosticSilentAfterOrdinaryExit(t *testing.T) {
	var logs bytes.Buffer
	runner := ShellRunner{RequireStoppedGroup: true, Log: zerolog.New(&logs).Level(zerolog.WarnLevel)}
	require.NoError(t, runner.Run(t.Context(), t.TempDir(), "true", nil, io.Discard, io.Discard))
	require.Empty(t, logs.String())
}
