//go:build windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import "errors"

// selfUpdateNoNamedPipe is why Windows makes no named pipe on a file path;
// the scenarios that place one skip on Windows before they call this.
const selfUpdateNoNamedPipe = "a named pipe is not a file on Windows"

// makeSelfUpdateNamedPipe refuses: Windows named pipes live outside the
// file system.
func makeSelfUpdateNamedPipe(string) error {
	return errors.New(selfUpdateNoNamedPipe)
}
