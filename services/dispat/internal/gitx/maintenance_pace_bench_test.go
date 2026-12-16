// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	// benchmarkUnreachableLooseObjects is more loose objects than the
	// benchmark's gc.auto, all unreachable, as a coordinating checkout holds
	// the objects it pushed.
	benchmarkUnreachableLooseObjects = 3000
	benchmarkGCAutoThreshold         = "100"
)

// countAttachedMaintenanceRuns counts the `git maintenance run` children a
// trace2 event file records.
func countAttachedMaintenanceRuns(t testing.TB, trace string) int {
	t.Helper()
	return countTracedChildren(t, trace, "maintenance", "run")
}

// countTracedChildren counts the git children whose arguments begin with
// command that a trace2 event file records.
func countTracedChildren(t testing.TB, trace string, command ...string) int {
	t.Helper()
	data, err := os.ReadFile(trace)
	if os.IsNotExist(err) {
		return 0
	}
	require.NoError(t, err)
	runs := 0
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var event struct {
			Event string   `json:"event"`
			Argv  []string `json:"argv"`
		}
		if json.Unmarshal([]byte(line), &event) != nil || event.Event != "child_start" {
			continue
		}
		if len(event.Argv) > len(command) && slices.Equal(event.Argv[1:len(command)+1], command) {
			runs++
		}
	}
	return runs
}

// BenchmarkFetchAutomaticMaintenance fetches one coordination ref repeatedly
// into a repository whose unreachable loose objects exceed gc.auto, and
// reports how many automatic maintenance runs and gc runs each fetch starts.
func BenchmarkFetchAutomaticMaintenance(b *testing.B) {
	root := b.TempDir()
	run := func(dir string, args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		require.NoError(b, err, "git %v: %s", args, out)
		return strings.TrimSpace(string(out))
	}
	work := filepath.Join(root, "work")
	bare := filepath.Join(root, "mailbox.git")
	run(root, "init", "-q", work)
	run(root, "init", "-q", "--bare", bare)
	run(work, "-c", "user.name=b", "-c", "user.email=b@example.invalid", "commit", "-q", "--allow-empty", "-m", "base")
	run(work, "push", "-q", bare, "HEAD:refs/heads/dispat-worker-bench")
	run(work, "config", "gc.auto", benchmarkGCAutoThreshold)
	run(work, "config", "maintenance.auto", "true")
	var blobs strings.Builder
	for i := range benchmarkUnreachableLooseObjects {
		path := filepath.Join(root, fmt.Sprintf("blob-%d", i))
		require.NoError(b, os.WriteFile(path, []byte(fmt.Sprintf("unreachable %d\n", i)), 0o600))
		blobs.WriteString(path + "\n")
	}
	hash := exec.Command("git", "-C", work, "hash-object", "-w", "--stdin-paths")
	hash.Stdin = strings.NewReader(blobs.String())
	out, err := hash.CombinedOutput()
	require.NoError(b, err, "%s", out)
	git := &LocalGitx{Dir: work}
	trace := filepath.Join(root, "git-trace.json")
	b.Setenv("GIT_TRACE2_EVENT", trace)
	b.ResetTimer()
	for range b.N {
		require.NoError(b, git.FetchRefs(b.Context(), bare, []string{"dispat-worker-bench"}))
	}
	b.StopTimer()
	b.ReportMetric(float64(countAttachedMaintenanceRuns(b, trace))/float64(b.N), "maintenance-runs/fetch")
	b.ReportMetric(float64(countTracedChildren(b, trace, "gc"))/float64(b.N), "gc-runs/fetch")
}
