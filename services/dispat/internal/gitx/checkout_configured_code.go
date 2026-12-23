// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// The code a `git worktree add` of this store may run that is neither git's
// nor dispat's: the hooks it invokes, and the filter drivers and file-system
// monitor any configuration level names. A checkout made before a claim is
// confirmed must run none of it.

// checkoutHookNames are the hooks `git worktree add` invokes: the checkout's
// own, and the one every ref transaction calls, which writes the new
// worktree's HEAD.
var checkoutHookNames = []string{"post-checkout", "reference-transaction"}

// checkoutConfiguredCodePattern names the configuration that makes a checkout
// run a program: a smudge or long-running filter driver, and a file-system
// monitor command.
const checkoutConfiguredCodePattern = `^(filter\..+\.(smudge|process)|core\.fsmonitor)$`

const (
	checkoutHookReasonFormat    = "the %s hook %s is present"
	checkoutConfigReasonFormat  = "%s is configured"
	checkoutConfigErrorFormat   = "gitx: reading the checkout's configured programs: %w"
	checkoutHookErrorFormat     = "gitx: locating the checkout hooks: %w"
	checkoutHookStatErrorFormat = "gitx: reading the hook %s: %w"
)

// CheckoutConfiguredCode answers why a worktree added from this store could
// run configured code, or the empty string when nothing configured would run.
// It reads the configuration git reads, at every level, and the hooks where
// git looks for them, core.hooksPath included.
func (c *LocalGitx) CheckoutConfiguredCode(ctx context.Context) (string, error) {
	listed, err := c.run(ctx, "config", "-z", "--get-regexp", checkoutConfiguredCodePattern)
	var exit *exec.ExitError
	switch {
	case err == nil:
		key, _, _ := strings.Cut(listed, "\n")
		return fmt.Sprintf(checkoutConfigReasonFormat, strings.TrimRight(key, "\x00")), nil
	case errors.As(err, &exit) && exit.ExitCode() == 1:
		// Exit status 1 is the answer "no such key".
	default:
		return "", fmt.Errorf(checkoutConfigErrorFormat, err)
	}
	args := []string{"rev-parse"}
	for _, name := range checkoutHookNames {
		args = append(args, "--git-path", "hooks/"+name)
	}
	located, err := c.run(ctx, args...)
	if err != nil {
		return "", fmt.Errorf(checkoutHookErrorFormat, err)
	}
	paths := strings.Split(strings.TrimRight(located, "\n"), "\n")
	if len(paths) != len(checkoutHookNames) {
		return "", fmt.Errorf(checkoutHookErrorFormat, fmt.Errorf("%d paths for %d hooks", len(paths), len(checkoutHookNames)))
	}
	for index, path := range paths {
		if !filepath.IsAbs(path) {
			path = filepath.Join(c.Dir, path)
		}
		info, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf(checkoutHookStatErrorFormat, path, err)
		}
		// Git runs a hook file it may execute; on Windows that is any file.
		if !info.IsDir() && (runtime.GOOS == "windows" || info.Mode().Perm()&0o111 != 0) {
			return fmt.Sprintf(checkoutHookReasonFormat, checkoutHookNames[index], path), nil
		}
	}
	return "", nil
}
