//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"errors"
	"os/exec"
)

// isEndedFetch reports whether a fetch that failed ran and was ended by this
// process: its caller's context ended while it ran. Windows has no signals; a
// stopped git is terminated and reports an exit status like any other, so the
// context is the one witness of the end. One that never started left nothing.
func isEndedFetch(ctx context.Context, err error) bool {
	var exitErr *exec.ExitError
	return errors.As(err, &exitErr) && ctx.Err() != nil
}
