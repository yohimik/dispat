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
	"slices"
	"strings"
	"sync"
	"time"
)

// The code a `git worktree add` of this store may run that is neither git's
// nor dispat's. A checkout made before a claim is confirmed must run none of
// it, so the judgement below does not enumerate what git runs today: it
// declines on every condition under which git could run anything.
//
// What `git worktree add` can execute, git 2.30 to 2.54:
//   - a hook file of any name in the hooks folder (post-checkout,
//     reference-transaction, post-index-change, and whatever a later git
//     adds): any executable file there that is not a `.sample` declines, and
//     on Windows any file, `<name>.exe` included;
//   - a hook file found through a relative core.hooksPath, which each git
//     process resolves against its own directory, that is, inside the new
//     worktree's snapshot: any relative core.hooksPath declines;
//   - a hook git 2.54 reads from configuration (`hook.<name>.command`): any
//     `hook.*` setting declines;
//   - a smudge or long-running filter driver: any `filter.*.smudge` or
//     `filter.*.process` setting declines;
//   - a file-system monitor: core.fsmonitor set to anything but false or the
//     empty string declines;
//   - configuration the new worktree reads and this store does not: an
//     includeIf whose condition depends on the repository's git directory or
//     branch (`gitdir:`, `gitdir/i:`, `onbranch:`) declines, because the new
//     worktree has a git directory of its own; `hasconfig:` reads the same
//     configuration either way.

// checkoutConfiguredCodePattern names every setting the judgement reads.
const checkoutConfiguredCodePattern = `^(filter\..+\.(smudge|process)|core\.fsmonitor|core\.hookspath|hook\..+|includeif\..+\.path)$`

const (
	checkoutSettingFsmonitor       = "core.fsmonitor"
	checkoutSettingHooksPath       = "core.hookspath"
	checkoutSettingHookPrefix      = "hook."
	checkoutSettingFilterPrefix    = "filter."
	checkoutSettingIncludeIfPrefix = "includeif."
	checkoutIncludeIfHasConfig     = "hasconfig:"
	checkoutHookSampleSuffix       = ".sample"
	checkoutHomePrefix             = "~/"
	checkoutConfigFileName         = "config"
	checkoutConfiguredCodeLifetime = time.Minute
	checkoutConfigEntrySeparator   = "\x00"
	checkoutConfigValueSeparator   = "\n"
	checkoutConfigNoKeyExitStatus  = 1
	checkoutHookReasonFormat       = "the hook %s is present"
	checkoutConfigReasonFormat     = "%s is configured"
	// checkoutFilterReasonFormat names a filter driver, which git runs for
	// every file whose attributes name it. The lfs one is most often stated
	// by git lfs install for every repository of the user, which its reason
	// adds.
	checkoutFilterReasonFormat      = "%s is configured, a filter driver git could run while it checks files out"
	checkoutLFSFilterPrefix         = "filter.lfs."
	checkoutLFSFilterReasonSuffix   = " (git lfs install states it)"
	checkoutHooksPathReasonFormat   = "core.hooksPath %q is relative, so git resolves it inside the new worktree"
	checkoutIncludeIfReasonFormat   = "%s depends on the repository's git directory or branch, which a new worktree changes"
	checkoutConfigErrorFormat       = "gitx: reading the checkout's configured programs: %w"
	checkoutHookErrorFormat         = "gitx: locating the checkout hooks: %w"
	checkoutHookListErrorFormat     = "gitx: listing the hooks folder %s: %w"
	checkoutHookLocationErrorFormat = "%d paths where 2 were asked"
)

// CheckoutCodeJudge remembers what the configuration of one store says about
// the code a new worktree of it could run, until the store's configuration
// file changes or the judgement is a minute old: the configuration of other
// levels is read again at most once a minute, as the path mailbox's settings
// are. The hooks folder is listed at every judgement; listing it starts no
// process. The zero value is ready; it is safe for concurrent use.
type CheckoutCodeJudge struct {
	mu          sync.Mutex
	dir         string
	describedAt time.Time
	configPath  string
	stamp       localFileStamp
	// configReason is what the configuration alone declines for; hooksDir
	// is the folder git takes hook files from.
	configReason string
	hooksDir     string
}

// CheckoutConfiguredCode answers why a worktree added from this store could
// run configured code, or the empty string when nothing configured would run.
func (c *LocalGitx) CheckoutConfiguredCode(ctx context.Context) (string, error) {
	var judge CheckoutCodeJudge
	return judge.Judge(ctx, c)
}

// Judge answers why a worktree added from the store c could run configured
// code, or the empty string when nothing configured would run.
func (j *CheckoutCodeJudge) Judge(ctx context.Context, c *LocalGitx) (string, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.dir != c.Dir || j.configPath == "" || stampLocalFile(j.configPath) != j.stamp ||
		time.Since(j.describedAt) >= checkoutConfiguredCodeLifetime {
		if err := j.describe(ctx, c); err != nil {
			return "", err
		}
	}
	if j.configReason != "" {
		return j.configReason, nil
	}
	return judgeHooksFolder(j.hooksDir)
}

// describe reads the store's locations and the settings the judgement needs.
func (j *CheckoutCodeJudge) describe(ctx context.Context, c *LocalGitx) error {
	located, err := c.run(ctx, "rev-parse", "--path-format=absolute", "--git-common-dir", "--git-path", "hooks")
	if err != nil {
		return fmt.Errorf(checkoutHookErrorFormat, err)
	}
	paths := strings.Split(strings.TrimRight(located, "\n"), "\n")
	if len(paths) != 2 {
		return fmt.Errorf(checkoutHookErrorFormat, fmt.Errorf(checkoutHookLocationErrorFormat, len(paths)))
	}
	configPath := filepath.Join(paths[0], checkoutConfigFileName)
	stamp := stampLocalFile(configPath)
	listed, err := c.run(ctx, "config", "-z", "--get-regexp", checkoutConfiguredCodePattern)
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit) && exit.ExitCode() == checkoutConfigNoKeyExitStatus:
		// Exit status 1 is the answer "no such key".
		listed = ""
	default:
		return fmt.Errorf(checkoutConfigErrorFormat, err)
	}
	reason, hooksDir := judgeCheckoutSettings(listed, paths[1])
	j.dir, j.configPath, j.stamp, j.describedAt = c.Dir, configPath, stamp, time.Now()
	j.configReason, j.hooksDir = reason, hooksDir
	return nil
}

// judgeCheckoutSettings reads `git config -z --get-regexp` output and answers
// what it declines for, and the hooks folder git would use.
func judgeCheckoutSettings(listed, defaultHooks string) (string, string) {
	hooksDir, hooksPath, isHooksPathSet := defaultHooks, "", false
	fsmonitor, isFsmonitorSet := "", false
	var reasons []string
	for entry := range strings.SplitSeq(listed, checkoutConfigEntrySeparator) {
		if entry == "" {
			continue
		}
		key, value, _ := strings.Cut(entry, checkoutConfigValueSeparator)
		switch {
		case key == checkoutSettingFsmonitor:
			fsmonitor, isFsmonitorSet = value, true
		case key == checkoutSettingHooksPath:
			hooksPath, isHooksPathSet = value, true
		case strings.HasPrefix(key, checkoutSettingHookPrefix):
			reasons = append(reasons, fmt.Sprintf(checkoutConfigReasonFormat, key))
		case strings.HasPrefix(key, checkoutSettingFilterPrefix):
			reason := fmt.Sprintf(checkoutFilterReasonFormat, key)
			if strings.HasPrefix(key, checkoutLFSFilterPrefix) {
				reason += checkoutLFSFilterReasonSuffix
			}
			reasons = append(reasons, reason)
		case strings.HasPrefix(key, checkoutSettingIncludeIfPrefix):
			condition := strings.TrimPrefix(key, checkoutSettingIncludeIfPrefix)
			if !strings.HasPrefix(condition, checkoutIncludeIfHasConfig) {
				reasons = append(reasons, fmt.Sprintf(checkoutIncludeIfReasonFormat, key))
			}
		}
	}
	// The last value stated is the one git uses.
	if isFsmonitorSet && fsmonitor != "" && !slices.Contains(localRemoteFalseValues, strings.ToLower(fsmonitor)) {
		reasons = append(reasons, fmt.Sprintf(checkoutConfigReasonFormat, checkoutSettingFsmonitor))
	}
	if isHooksPathSet && hooksPath != "" {
		resolved := hooksPath
		if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(hooksPath, checkoutHomePrefix) {
			resolved = filepath.Join(home, strings.TrimPrefix(hooksPath, checkoutHomePrefix))
		}
		if !filepath.IsAbs(resolved) {
			reasons = append(reasons, fmt.Sprintf(checkoutHooksPathReasonFormat, hooksPath))
		}
		hooksDir = resolved
	}
	if len(reasons) == 0 {
		return "", hooksDir
	}
	slices.Sort(reasons)
	return reasons[0], hooksDir
}

// judgeHooksFolder declines for any file in the hooks folder git could run:
// any executable file that is not a sample, or on Windows any file that is
// not one.
func judgeHooksFolder(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf(checkoutHookListErrorFormat, dir, err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), checkoutHookSampleSuffix) {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			// A dangling link or a folder is nothing git runs.
			continue
		}
		if runtime.GOOS == "windows" || info.Mode().Perm()&0o111 != 0 {
			return fmt.Sprintf(checkoutHookReasonFormat, path), nil
		}
	}
	return "", nil
}
