//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"errors"
	"os/exec"
)

// isEndedFetch reports whether a fetch that failed was ended by a signal,
// which is how this process stops one and the one way git can leave a lock.
// A git that exited by itself removed its own locks first, so a lock found
// after it is some other writer's, whether or not the caller's context ended
// meanwhile. One that never started left nothing.
func isEndedFetch(_ context.Context, err error) bool {
	var exitErr *exec.ExitError
	return errors.As(err, &exitErr) && !exitErr.Exited()
}
