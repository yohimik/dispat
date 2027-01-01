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
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

const cancelledStopDriver = "DISPAT_TEST_CANCELLED_STOP_DRIVER"

type cancelStopOnOutput struct {
	once   sync.Once
	cancel context.CancelFunc
}

func (w *cancelStopOnOutput) Write(data []byte) (int, error) {
	w.once.Do(w.cancel)
	return len(data), nil
}

func TestStrictStopDiagnosticNamesZombieAfterCallerCancellation(t *testing.T) {
	if os.Getenv(cancelledStopDriver) == "1" {
		checkCancelledStopDiagnostic(t)
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	driver := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStrictStopDiagnosticNamesZombieAfterCallerCancellation$")
	driver.Env = append(os.Environ(), cancelledStopDriver+"=1")
	output, err := driver.CombinedOutput()
	require.NoError(t, err, "%s", output)
}

func checkCancelledStopDiagnostic(t *testing.T) {
	require.NoError(t, unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dir := t.TempDir()
	var logs bytes.Buffer
	runner := ShellRunner{
		RequireStoppedGroup: true,
		Shell:               []string{os.Args[0], "-test.run=^TestStrictStopDiagnosticReportsZombieAndRetainsUnsettled$", "--"},
		Log:                 zerolog.New(&logs).Level(zerolog.ErrorLevel),
	}
	// The launcher writes the orphan PID before its test binary prints
	// PASS. That output cancels the caller before Cmd.Wait can finish.
	err := runner.Run(ctx, dir, diagnosticFixtureCommandSecret,
		[]string{diagnosticFixtureRole + "=launcher", "SECRET=" + diagnosticFixtureEnvSecret},
		&cancelStopOnOutput{cancel: cancel}, io.Discard)
	pidBytes, readErr := os.ReadFile(filepath.Join(dir, diagnosticFixturePID))
	require.NoError(t, readErr)
	pid, parseErr := strconv.Atoi(string(pidBytes))
	require.NoError(t, parseErr)
	t.Cleanup(func() {
		_ = unix.Kill(pid, unix.SIGKILL)
		_, _ = unix.Wait4(pid, nil, 0, nil)
	})

	require.ErrorIs(t, ctx.Err(), context.Canceled)
	require.ErrorIs(t, err, ErrProcessGroupUnsettled)
	require.Equal(t, strictProcessGroupUnsettledError, err.Error())
	require.NotContains(t, logs.String(), diagnosticFixtureCommandSecret)
	require.NotContains(t, logs.String(), diagnosticFixtureEnvSecret)
	process, ok := readStopProcState(filepath.Join("/proc", strconv.Itoa(pid), "stat"), pid)
	require.True(t, ok)
	require.Equal(t, "Z", process.state, "the unreaped orphan remains in the strict group")
	lines := logLines(t, &logs)
	require.Len(t, lines, 2, logs.String())
	require.Equal(t, "strict process group stop proof is unresolved", lines[0]["message"])
	require.Equal(t, float64(process.group), lines[0]["pgid"])
	require.Equal(t, "strict process group observation finished", lines[1]["message"])
	require.Equal(t, "unsettled", lines[1]["proof"])
	require.Equal(t, "zombie-only-observed", lines[1]["observation"], logs.String())
	require.Equal(t, []any{map[string]any{"pid": float64(pid), "state": "Z"}}, lines[1]["members"])
}
