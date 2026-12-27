package harness

import (
	"context"
	"errors"
	"os"
	"os/exec"
)

type processScope struct{}

func startScopedProcess(cmd *exec.Cmd) (processScope, error) {
	return processScope{}, cmd.Start()
}

func (processScope) close() {}

func (processScope) finish(_ context.Context) error { return nil }

// The Windows harness retains the direct-child termination path.
func (processScope) terminate(_ context.Context, process *os.Process) error {
	err := process.Kill()
	if errors.Is(err, os.ErrProcessDone) {
		return nil
	}
	return err
}
