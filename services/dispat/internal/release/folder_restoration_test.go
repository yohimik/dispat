// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

// observerJournal is one ordered record of what the observer and the
// reverter were told, so a test can read the order across both.
type observerJournal struct {
	mu      sync.Mutex
	entries []string
}

func (j *observerJournal) note(entry string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.entries = append(j.entries, entry)
}

func (j *observerJournal) list() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]string(nil), j.entries...)
}

// journalingObserver writes every restoration it is told about into the
// journal.
type journalingObserver struct{ journal *observerJournal }

func (o journalingObserver) FolderRestorationStarted(_ context.Context, rel *plan.Release) {
	o.journal.note("started " + rel.Pkg.Dir)
}

func (o journalingObserver) FolderRestorationEnded(_ context.Context, rel *plan.Release) {
	o.journal.note("ended " + rel.Pkg.Dir)
}

// journalingReverter writes every folder it restores into the journal and
// fails with err.
type journalingReverter struct {
	journal *observerJournal
	err     error
}

func (r journalingReverter) RevertDir(_ context.Context, dir string) error {
	r.journal.note("restore " + dir)
	return r.err
}

// TestRunTellsTheObserverAroundEveryRestoration: a failed package's folder
// restored under revertOnFail and a skipped consumer's folder the run owns
// are each announced to the restoration observer right before the reverter
// runs and once it has, also when the restoration fails, and a run with no
// restoration tells it nothing.
func TestRunTellsTheObserverAroundEveryRestoration(t *testing.T) {
	for _, tc := range []struct {
		name       string
		failing    string
		revertErr  error
		isRevert   bool
		isOwned    bool
		restored   string
		isNoChange bool
	}{
		{name: "a failed package under revertOnFail", failing: "build a", isRevert: true, restored: "a"},
		{name: "a restoration that fails", failing: "build a", isRevert: true, restored: "a",
			revertErr: errors.New("restore refused")},
		{name: "a skipped consumer in a folder the run owns", failing: "publish a", isOwned: true, restored: "b"},
		{name: "no restoration", failing: "build a", isNoChange: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := mkPlan(planSpec{Deps: map[string][]string{"b": {"a"}}, Names: []string{"a", "b"}})
			p.Releases["a"].Pkg.Space.RevertOnFail = tc.isRevert
			journal := &observerJournal{}
			r := &fakeRunner{fail: map[string]bool{tc.failing: true}}
			ex := newExecutor(execSpec{Runner: r, Build: 4, Publish: 4})
			ex.Runner = &gatedRunner{fakeRunner: r, gated: "publish a", after: "build b", passed: make(chan struct{})}
			ex.Tagger, ex.Recorders = &fakeTagger{}, []ReleaseRecorderx{&fakeChangelog{}}
			ex.Reverter = journalingReverter{journal: journal, err: tc.revertErr}
			ex.IsRunOwnedFolder = func(rel *plan.Release) bool { return tc.isOwned && rel.Pkg.Name == "b" }
			ex.FolderRestorations = journalingObserver{journal: journal}

			res := ex.Run(context.Background(), p)

			require.Equal(t, StatusFailed, res["a"].Status)
			if tc.isNoChange {
				assert.Empty(t, journal.list())
				return
			}
			assert.Equal(t, []string{"started " + tc.restored, "restore " + tc.restored, "ended " + tc.restored},
				journal.list())
		})
	}
}

// journalingFrameObserver writes every sign and version frame it is told
// about into the journal, with whether the frame's guard was held.
type journalingFrameObserver struct {
	journal *observerJournal
	remote  *fakeRemote
}

func (o journalingFrameObserver) note(event, stage string) {
	o.remote.mu.Lock()
	held := o.remote.held
	o.remote.mu.Unlock()
	if held == 0 {
		event += " unguarded"
	}
	o.journal.note(event + " " + stage)
}

func (o journalingFrameObserver) PreparationFrameStarted(_ context.Context, _ *plan.Release, stage string) {
	o.note("started", stage)
}

func (o journalingFrameObserver) PreparationFrameEnded(_ context.Context, _ *plan.Release, stage string) {
	o.note("ended", stage)
}

// TestPreparationFramesAreToldInsideTheirGuard: the sign and version frames
// of a package, which write its own folder, are announced inside the guard
// they write under, and each has ended before the check that follows a
// native frame reads the checkout. The lock-file frame, which may write
// anywhere, is not announced.
func TestPreparationFramesAreToldInsideTheirGuard(t *testing.T) {
	root := t.TempDir()
	seedFile(t, root, "a/package.json", `{"name": "@acme/a", "version": "1.0.0"}`)
	p := avPlan(root, signedSpace(model.ScopeRoot, "locksync"), "a")
	fillUpdates(p)
	remote := &fakeRemote{}
	journal := &observerJournal{}
	executor := newExecutor(execSpec{Runner: &fakeRunner{}, Tagger: &fakeTagger{}, Build: 2, Publish: 2})
	executor.Remote = remote
	executor.PreparationFrames = journalingFrameObserver{journal: journal, remote: remote}
	executor.AfterNativeFrame = func(_ context.Context, check NativeFrameCheck) error {
		journal.note("checked " + check.Stage)
		return nil
	}

	results := executor.Run(context.Background(), p)

	require.Equal(t, StatusPublished, results["a"].Status, "%v", results["a"].Err)
	assert.Equal(t, []string{"started sign", "ended sign", "checked sign", "started version", "ended version",
		"checked version", "checked syncLock"}, journal.list())
}
