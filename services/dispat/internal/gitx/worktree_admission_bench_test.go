// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"os/exec"
	"testing"

	"github.com/rs/zerolog"
)

// BenchmarkWorktreeAdmissionFetchTurn is what one fetch pays for its turn:
// in a repository, the in-process turn and the shared lock of the lock file;
// in a folder that is no repository, the in-process turn alone; and, for
// scale, a whole fetch that receives one new commit.
func BenchmarkWorktreeAdmissionFetchTurn(b *testing.B) {
	root, source := initBenchRepo(b), initBenchRepo(b)
	runBenchGit(b, source, "checkout", "-q", "-b", "dispat-admission")
	b.Run("repository", func(b *testing.B) {
		admission := newTestWorktreeAdmission()
		for b.Loop() {
			enterAdmission(admission, b.Context(), root, admissionFetch, zerolog.Nop())()
		}
	})
	b.Run("in-process", func(b *testing.B) {
		admission := newTestWorktreeAdmission()
		folder := b.TempDir()
		for b.Loop() {
			enterAdmission(admission, b.Context(), folder, admissionFetch, zerolog.Nop())()
		}
	})
	b.Run("fetch", func(b *testing.B) {
		git := &LocalGitx{Dir: root}
		for b.Loop() {
			b.StopTimer()
			runBenchGit(b, source, "commit", "-q", "--allow-empty", "-m", "next")
			b.StartTimer()
			if err := git.FetchRefs(b.Context(), source, []string{"dispat-admission"}); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// initBenchRepo is a repository with one empty commit.
func initBenchRepo(b *testing.B) string {
	b.Helper()
	root := b.TempDir()
	runBenchGit(b, root, "init", "-q")
	runBenchGit(b, root, "-c", "user.email=bench@example.com", "-c", "user.name=Bench",
		"commit", "-q", "--allow-empty", "-m", "first")
	return root
}

func runBenchGit(b *testing.B, dir string, args ...string) {
	b.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=bench@example.com",
		"-c", "user.name=Bench"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		b.Fatalf("git %v: %v: %s", args, err, out)
	}
}
