// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	// receiptBenchCount is the receipts one release removes: the wide timing
	// fixture publishes about forty packages.
	receiptBenchCount       = 40
	receiptBenchVersion     = "0.1.0"
	receiptBenchTagFormat   = "pkg-%02d@" + receiptBenchVersion
	receiptBenchCountFile   = "pushes.log"
	receiptBenchHookMode    = 0o755
	receiptBenchHookFormat  = "#!/bin/sh\necho push >> %q\n"
	receiptBenchPushMetric  = "pushes/op"
	receiptBenchEmptyLog    = ""
	receiptBenchPushRefspec = "+" + ReceiptRefPrefix + "*:" + ReceiptRefPrefix + "*"
)

// BenchmarkReceiptCleanupPushes counts the pushes the remote receives while a
// release's receipts are removed after their tags landed: one atomic push for
// all of them (RemoveReceipts) against one push per receipt (DeleteReceipt,
// the path before and now the fallback). The remote's post-receive hook
// counts each push that reached it, so the figure is the round trips a hosted
// remote would see, not the processes this side started.
func BenchmarkReceiptCleanupPushes(b *testing.B) {
	for _, row := range []struct {
		name      string
		isBatched bool
	}{
		{name: "one listing and one push", isBatched: true},
		{name: "one receipt at a time"},
	} {
		b.Run(row.name, func(b *testing.B) {
			bench := newReceiptBench(b)
			ctx := context.Background()
			pushes := 0
			for range b.N {
				b.StopTimer()
				receipts := bench.publishReceipts(ctx)
				b.StartTimer()
				if row.isBatched {
					if err := bench.git.RemoveReceipts(ctx, "origin", receipts); err != nil {
						b.Fatal(err)
					}
				} else {
					for _, r := range receipts {
						if err := bench.git.DeleteReceipt(ctx, "origin", r); err != nil {
							b.Fatal(err)
						}
					}
				}
				b.StopTimer()
				pushes += bench.countPushes()
				b.StartTimer()
			}
			b.ReportMetric(float64(pushes)/float64(b.N), receiptBenchPushMetric)
		})
	}
}

// receiptBench is a checkout with one commit and a bare remote whose
// post-receive hook appends a line per push to counter.
type receiptBench struct {
	b       *testing.B
	root    string
	head    string
	counter string
	git     *LocalGitx
}

func newReceiptBench(b *testing.B) *receiptBench {
	b.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		b.Skip("git not available")
	}
	root, bare, marks := b.TempDir(), b.TempDir(), b.TempDir()
	bench := &receiptBench{b: b, root: root, counter: filepath.Join(marks, receiptBenchCountFile), git: &LocalGitx{Dir: root}}
	bench.run("", "init", "-q", "--bare", bare)
	hook := fmt.Sprintf(receiptBenchHookFormat, bench.counter)
	if err := os.WriteFile(filepath.Join(bare, "hooks", "post-receive"), []byte(hook), receiptBenchHookMode); err != nil {
		b.Fatal(err)
	}
	bench.run(root, "init", "-q")
	bench.run(root, "config", "user.email", "bench@example.com")
	bench.run(root, "config", "user.name", "Bench")
	bench.run(root, "commit", "-q", "--allow-empty", "-m", "chore: start")
	bench.run(root, "remote", "add", "origin", bare)
	bench.head = strings.TrimSpace(bench.run(root, "rev-parse", "HEAD"))
	return bench
}

func (r *receiptBench) run(dir string, args ...string) string {
	r.b.Helper()
	if dir != "" {
		args = append([]string{"-C", dir}, args...)
	}
	out, err := exec.Command("git", args...).CombinedOutput()
	if err != nil {
		r.b.Fatalf("git %v: %v: %s", args, err, out)
	}
	return string(out)
}

// publishReceipts writes the receipts of one release, puts them on the remote
// with one push, as the atomic release push leaves them when it could not
// delete them, and clears the push counter.
func (r *receiptBench) publishReceipts(ctx context.Context) []Receipt {
	r.b.Helper()
	receipts := make([]Receipt, 0, receiptBenchCount)
	for i := range receiptBenchCount {
		tag := fmt.Sprintf(receiptBenchTagFormat, i)
		receipt, err := r.git.WriteReceipt(ctx, Receipt{Tag: tag, Package: strings.TrimSuffix(tag, "@"+receiptBenchVersion),
			Version: receiptBenchVersion, Commit: r.head})
		if err != nil {
			r.b.Fatal(err)
		}
		receipts = append(receipts, receipt)
	}
	r.run(r.root, "push", "-q", "origin", receiptBenchPushRefspec)
	if err := os.WriteFile(r.counter, []byte(receiptBenchEmptyLog), receiptBenchHookMode); err != nil {
		r.b.Fatal(err)
	}
	return receipts
}

func (r *receiptBench) countPushes() int {
	r.b.Helper()
	data, err := os.ReadFile(r.counter)
	if err != nil {
		r.b.Fatal(err)
	}
	return strings.Count(string(data), "\n")
}
