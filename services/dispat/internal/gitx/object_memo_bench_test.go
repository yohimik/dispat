// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"
)

// objectMemoBenchHistoryCount is the length of the ledger-like history each
// replay walks, and objectMemoBenchReplaysCount how many times a coordinating
// process walks it again, once per ancestry check or replay of a run.
//
// The memory the memo can hold is bounded by objectMemoMaxParentEntries per
// store: each entry is one 40-character key and its one or two 40-character
// parents with string and slice headers, about 200 bytes with the map's own
// overhead, so at most about 6.5 MB per store; a coordinating process keeps
// one store per mailbox it serves.
const (
	objectMemoBenchHistoryCount = 32
	objectMemoBenchReplaysCount = 16
)

// newObjectMemoBenchHistory is a repository whose history is a chain of
// objectMemoBenchHistoryCount commits, with its tip and root.
func newObjectMemoBenchHistory(b *testing.B) (*LocalGitx, string, string) {
	b.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		b.Skip("git not available")
	}
	root := b.TempDir()
	run := func(args ...string) string {
		b.Helper()
		out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput()
		if err != nil {
			b.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q")
	run("config", "user.email", "bench@example.com")
	run("config", "user.name", "Bench")
	for commit := range objectMemoBenchHistoryCount {
		run("commit", "-q", "--allow-empty", "-m", fmt.Sprintf("event %d", commit))
	}
	return &LocalGitx{Dir: root}, run("rev-parse", "HEAD"), run("rev-list", "--max-parents=0", "HEAD")
}

// BenchmarkCommitParentsMemo walks the same 32-commit first-parent history 16
// times, as a first node walks its ledger again for each check, with and
// without the immutable object memo, and reports the git processes started
// per walk and the commits the memo holds afterwards.
func BenchmarkCommitParentsMemo(b *testing.B) {
	for _, variant := range []struct {
		name          string
		isRemembering bool
	}{{"memo-off", false}, {"memo-on", true}} {
		b.Run(variant.name, func(b *testing.B) {
			git, tip, first := newObjectMemoBenchHistory(b)
			var processes uint64
			walks := 0
			for b.Loop() {
				git.memo = nil
				if variant.isRemembering {
					git.RememberImmutableObjects()
				}
				before := GitInvocations()
				for range objectMemoBenchReplaysCount {
					if _, err := git.FirstParentOIDs(b.Context(), tip, first); err != nil {
						b.Fatal(err)
					}
				}
				processes += GitInvocations() - before
				walks += objectMemoBenchReplaysCount
			}
			entries := 0
			if memo := git.objectMemo(); memo != nil {
				entries = len(memo.parents)
			}
			b.ReportMetric(float64(processes)/float64(walks), "gitProcesses/walk")
			b.ReportMetric(float64(entries), "memoEntries")
		})
	}
}
