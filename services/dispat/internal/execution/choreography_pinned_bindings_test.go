// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const pinnedBindingTestOutputRoot = "artifacts"

func runPinnedBindingGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
	return strings.TrimSpace(string(out))
}

// pinnedBindingCheckout is a first node's checkout with a committed file, an
// uncommitted edit and a declared output root, captured as the pinned run
// sources a bootstrap signs.
type pinnedBindingCheckout struct {
	dir         string
	sources     []Source
	coordinator *Coordinator
}

func newPinnedBindingCheckout(t *testing.T) pinnedBindingCheckout {
	t.Helper()
	dir := t.TempDir()
	runPinnedBindingGit(t, dir, "init", "-q")
	runPinnedBindingGit(t, dir, "config", "user.email", "unit@dispat.test")
	runPinnedBindingGit(t, dir, "config", "user.name", "dispat unit")
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(pinnedBindingTestOutputRoot+"/\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "input"), []byte("committed\n"), 0o644))
	runPinnedBindingGit(t, dir, "add", "-A")
	runPinnedBindingGit(t, dir, "commit", "-qm", "chore: baseline")
	head := runPinnedBindingGit(t, dir, "rev-parse", "HEAD")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "input"), []byte("uncommitted edit\n"), 0o644))
	git := &gitx.LocalGitx{Dir: dir, Log: zerolog.Nop()}
	open := func(string) *gitx.LocalGitx { return git }
	sources := []Source{{Path: ".", Dir: dir, Head: head}}
	pinned, err := CapturePinnedRunSources(t.Context(), PinnedSourceCaptureOptions{Sources: sources,
		OutputRoots: map[string][]string{dir: {pinnedBindingTestOutputRoot}}, OpenRepository: open, Store: git,
		Log: zerolog.Nop()})
	require.NoError(t, err)
	t.Cleanup(pinned.Close)
	coordinator := &Coordinator{PinnedSources: pinned,
		PinnedInputs: &PinnedRunInputs{Repositories: pinned.Repositories}}
	coordinator.snapshots = pinned.snapshots
	coordinator.dispatch = Dispatch{Sources: func(string) []Source { return sources },
		OpenRepository: open, Store: git}
	return pinnedBindingCheckout{dir: dir, sources: sources, coordinator: coordinator}
}

// TestPinnedBindingsEqualPreparedBindingsWhenCheckoutUnchanged is the safety
// premise of the pinned rule (§28.3): while nothing writes the first node's
// checkout outside the declared output roots, the source identity a fresh
// capture prepares for a task is exactly the pinned snapshot the bootstrap
// signed, uncommitted edits included, even after an output is installed
// under a declared root. Only a write outside the roots, which in a run
// without a native writer nothing in dispat makes, gives a different
// capture; the pinned rule then keeps the planned bytes.
func TestPinnedBindingsEqualPreparedBindingsWhenCheckoutUnchanged(t *testing.T) {
	checkout := newPinnedBindingCheckout(t)
	ctx := t.Context()
	pinned, err := checkout.coordinator.resolveSourceInputs(ctx, checkout.sources, true)
	require.NoError(t, err)
	prepared, err := checkout.coordinator.resolveSourceInputs(ctx, checkout.sources, false)
	require.NoError(t, err)
	require.Equal(t, pinned, prepared)

	require.NoError(t, os.MkdirAll(filepath.Join(checkout.dir, pinnedBindingTestOutputRoot, "p1"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(checkout.dir, pinnedBindingTestOutputRoot, "p1", "out"),
		[]byte("installed output\n"), 0o644))
	prepared, err = checkout.coordinator.resolveSourceInputs(ctx, checkout.sources, false)
	require.NoError(t, err)
	require.Equal(t, pinned, prepared)

	require.NoError(t, os.WriteFile(filepath.Join(checkout.dir, "input"), []byte("edited during the run\n"), 0o644))
	prepared, err = checkout.coordinator.resolveSourceInputs(ctx, checkout.sources, false)
	require.NoError(t, err)
	require.NotEqual(t, pinned[0].Snapshot, prepared[0].Snapshot)
	stillPinned, err := checkout.coordinator.resolveSourceInputs(ctx, checkout.sources, true)
	require.NoError(t, err)
	require.Equal(t, pinned, stillPinned)
}

// TestPinnedRepositoriesRefuseAClosureTheBootstrapDoesNotPin: a repository
// missing from the signed snapshots, or one whose path or planned head
// differs, is an error, never a capture.
func TestPinnedRepositoriesRefuseAClosureTheBootstrapDoesNotPin(t *testing.T) {
	pinned := []AssignmentRepository{{Name: "core", Path: "core", Snapshot: "snapshot", PlannedHead: "head"}}
	repositories, err := PinnedChoreographyRepositories(pinned, []Source{{Name: "core", Path: "core", Dir: "/x", Head: "head"}})
	require.NoError(t, err)
	require.Equal(t, pinned, repositories)
	_, err = PinnedChoreographyRepositories(pinned, []Source{{Name: "app", Path: "app", Head: "head"}})
	require.ErrorContains(t, err, "has no pinned snapshot")
	_, err = PinnedChoreographyRepositories(pinned, []Source{{Name: "core", Path: "elsewhere", Head: "head"}})
	require.ErrorContains(t, err, "differs from the pinned snapshot")
	_, err = PinnedChoreographyRepositories(pinned, []Source{{Name: "core", Path: "core", Head: "moved"}})
	require.ErrorContains(t, err, "differs from the pinned snapshot")
}

// TestInterpretedPinnedBindingsNeedNoPreparedCarrier: a node derives a
// pinned task's bindings from the signed snapshots alone, with no carrier
// read, and refuses a pinned task that names a prepared carrier.
func TestInterpretedPinnedBindingsNeedNoPreparedCarrier(t *testing.T) {
	fixture := newInterpretedBindingFixture(t)
	options := fixture.options
	options.IsPinned, options.PreparedOID = true, ""
	options.State.PreparedInputOID = ""
	options.PinnedRepositories = fixture.prepared.Bindings.Repositories
	written := &lockedBuffer{}
	options.Trace = NewReadyFrameStepTrace(zerolog.New(written).Level(zerolog.TraceLevel), "run", "core:build")
	bindings, err := ResolveInterpretedChoreographyBindings(t.Context(), options)
	require.NoError(t, err)
	require.Empty(t, bindings.PreparedInputOID)
	require.Equal(t, fixture.prepared.Bindings.Repositories, bindings.Repositories)
	require.Equal(t, options.Request.Env, bindings.Env)
	for _, line := range written.lines(t, readyFrameStepTraceMessage) {
		require.NotEqual(t, readyFrameStepCarrierRead, line[ChoreographyStepLogField])
	}
	digest, err := DigestChoreographyTaskBindings(bindings)
	require.NoError(t, err)
	prepared, err := ResolveInterpretedChoreographyBindings(t.Context(), fixture.options)
	require.NoError(t, err)
	prepared.PreparedInputOID = ""
	preparedDigest, err := DigestChoreographyTaskBindings(prepared)
	require.NoError(t, err)
	require.Equal(t, preparedDigest, digest, "pinned and prepared bindings of the same snapshot are the same bytes")

	named := options
	named.PreparedOID = fixture.options.PreparedOID
	named.State.PreparedInputOID = fixture.options.PreparedOID
	_, err = ResolveInterpretedChoreographyBindings(t.Context(), named)
	require.ErrorContains(t, err, missingChoreographyPreparedCarrierError)
	moved := options
	moved.PinnedRepositories = []AssignmentRepository{{Name: "repo", Path: ".", Snapshot: fixture.snapshot,
		PlannedHead: "another-head"}}
	_, err = ResolveInterpretedChoreographyBindings(t.Context(), moved)
	require.True(t, isInterpretedMismatch(err))
}
