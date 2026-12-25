// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/rs/zerolog"
)

// benchGit runs one git command for a benchmark's setup and answers its
// trimmed output.
func benchGit(b *testing.B, dir, input string, args ...string) string {
	b.Helper()
	command := exec.Command("git", append([]string{"-C", dir}, args...)...)
	command.Stdin = strings.NewReader(input)
	out, err := command.CombinedOutput()
	if err != nil {
		b.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// countLooseObjects is the loose objects of a store, as git counts them.
func countLooseObjects(b *testing.B, store string) int {
	b.Helper()
	for line := range strings.Lines(benchGit(b, store, "", "count-objects", "-v")) {
		if value, isCount := strings.CutPrefix(strings.TrimSpace(line), "count: "); isCount {
			count, err := strconv.Atoi(value)
			if err != nil {
				b.Fatal(err)
			}
			return count
		}
	}
	b.Fatalf("git count-objects named no count in %s", store)
	return 0
}

// closureMemoBenchActivity is what a benchmark does in a mailbox between two
// writes, outside the timer.
type closureMemoBenchActivity struct {
	name string
	// isParentRefDeleted deletes the ref of the commit written before, so
	// that the memo alone stops the walk there.
	isParentRefDeleted bool
	// isMaintained runs git's automatic maintenance, which finds nothing to
	// do below gc.autoPackLimit packs and gc.auto loose objects.
	isMaintained bool
}

// BenchmarkLocalRemoteWriteOfAChild reports what one write of a message
// commit (a blob, a tree, a commit) on the commit the handle wrote before
// costs: its time, the git processes it starts, the objects it writes and
// the times the memo was emptied, in a mailbox that holds a number of packs.
// Writing only the message's own three objects is the closure memo at work.
func BenchmarkLocalRemoteWriteOfAChild(b *testing.B) {
	activities := []closureMemoBenchActivity{
		{name: "refs-kept"},
		{name: "parent-ref-deleted", isParentRefDeleted: true},
		{name: "parent-ref-deleted-maintained", isParentRefDeleted: true, isMaintained: true},
	}
	for _, activity := range activities {
		for _, packCount := range []int{0, 8, 64} {
			if activity.isMaintained && packCount >= 50 {
				continue
			}
			b.Run(fmt.Sprintf("%s/packs-%d", activity.name, packCount), func(b *testing.B) {
				benchmarkWriteOfAChild(b, packCount, activity)
			})
		}
	}
}

func benchmarkWriteOfAChild(b *testing.B, packCount int, activity closureMemoBenchActivity) {
	root, bare := filepath.Join(b.TempDir(), "root"), filepath.Join(b.TempDir(), "mailbox.git")
	benchGit(b, b.TempDir(), "", "init", "-q", root)
	benchGit(b, b.TempDir(), "", "init", "-q", "--bare", bare)
	for index := range packCount {
		blob := benchGit(b, bare, fmt.Sprintf("pack %d\n", index), "hash-object", "-w", "--stdin")
		benchGit(b, bare, blob+"\n", "pack-objects", "-q", filepath.Join("objects", "pack", "pack"))
	}
	benchGit(b, bare, "", "prune-packed")
	git := &LocalGitx{Dir: root}
	defer git.CloseLocalRemotes()
	parent := ""
	message := func(index int) string {
		b.Helper()
		blob := benchGit(b, root, "message "+strconv.Itoa(index)+"\n", "hash-object", "-w", "--stdin")
		tree := benchGit(b, root, "100644 blob "+blob+"\tmessage.json\n", "mktree")
		args := []string{"-c", "user.name=bench", "-c", "user.email=bench@example.invalid", "commit-tree", tree, "-m", "message"}
		if parent != "" {
			args = append(args, "-p", parent)
		}
		parent = benchGit(b, root, "", args...)
		return parent
	}
	parentRef := "dispat-first"
	if err := git.PushCreate(b.Context(), bare, message(-1), parentRef); err != nil {
		b.Fatal(err)
	}
	local, isLocal := git.resolveRemote(b.Context(), bare).(*localRepositoryRemote)
	if !isLocal {
		b.Fatal("the mailbox is not written through a local handle")
	}
	generation := func() uint64 {
		local.writtenClosures.mu.Lock()
		defer local.writtenClosures.mu.Unlock()
		return local.writtenClosures.generation
	}
	looseBefore, generationBefore := countLooseObjects(b, bare), generation()
	var invocations uint64
	b.ResetTimer()
	for index := range b.N {
		b.StopTimer()
		tip := message(index)
		if activity.isParentRefDeleted {
			benchGit(b, bare, "", "update-ref", "-d", "refs/heads/"+parentRef)
		}
		if activity.isMaintained {
			benchGit(b, bare, "", "-c", "gc.autoDetach=false", "maintenance", "run", "--auto")
		}
		before := GitInvocations()
		parentRef = "dispat-" + strconv.Itoa(index)
		b.StartTimer()
		if err := git.PushCreate(b.Context(), bare, tip, parentRef); err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
		invocations += GitInvocations() - before
		b.StartTimer()
	}
	b.StopTimer()
	b.ReportMetric(float64(invocations)/float64(b.N), "git-invocations/copy")
	b.ReportMetric(float64(countLooseObjects(b, bare)-looseBefore)/float64(b.N), "objects-written/copy")
	b.ReportMetric(float64(generation()-generationBefore)/float64(b.N), "memo-emptied/copy")
}

// BenchmarkLocalClosureMemoCheckPacks reports what checking the memo against
// a pack folder adds to each copy: one open, stat and listing of the folder,
// here of packs that each keep an index and a reverse index beside them.
func BenchmarkLocalClosureMemoCheckPacks(b *testing.B) {
	for _, packCount := range []int{0, 8, 64} {
		b.Run(fmt.Sprintf("packs-%d", packCount), func(b *testing.B) {
			folder := b.TempDir()
			for index := range packCount {
				for _, suffix := range []string{".pack", ".idx", ".rev"} {
					if err := os.WriteFile(filepath.Join(folder, fmt.Sprintf("pack-%040d%s", index, suffix)), nil, 0o444); err != nil {
						b.Fatal(err)
					}
				}
			}
			memo := &localClosureMemo{}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := memo.checkPacks(folder, zerolog.Nop()); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
