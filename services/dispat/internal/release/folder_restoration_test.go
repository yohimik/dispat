// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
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

func (o journalingObserver) FolderRestored(_ context.Context, rel *plan.Release) {
	o.journal.note("restored " + rel.Pkg.Dir)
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
// runs, once the folder is restored, which a failed restoration never is,
// and at the end, also when the restoration fails; a run with no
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
			want := []string{"started " + tc.restored, "restore " + tc.restored, "restored " + tc.restored,
				"ended " + tc.restored}
			if tc.revertErr != nil {
				want = []string{"started " + tc.restored, "restore " + tc.restored, "ended " + tc.restored}
			}
			assert.Equal(t, want, journal.list())
		})
	}
}

// journalingFrameObserver opens a journaling registration for the native
// step of every sign and version frame it is told about, noting whether the
// frame's guard was held.
type journalingFrameObserver struct {
	journal *observerJournal
	remote  *fakeRemote
	// written is what each registered path was registered with, by path.
	written map[string][]byte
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

func (o journalingFrameObserver) NativeStepStarted(_ context.Context, _ *plan.Release, stage string) NativeWriteRegistrarx {
	o.note("started", stage)
	return journalingRegistrar{observer: o, stage: stage}
}

// journalingRegistrar notes every write it registers, and whether the file
// still held its old bytes when it was registered.
type journalingRegistrar struct {
	observer journalingFrameObserver
	stage    string
}

func (r journalingRegistrar) RegisterNativeWrite(_ context.Context, path string, data []byte, _ os.FileMode) {
	held, err := os.ReadFile(path)
	event := "registered " + filepath.Base(path)
	if err == nil && !bytes.Equal(held, data) {
		event += " before its write"
	}
	r.observer.journal.mu.Lock()
	r.observer.written[path] = append([]byte(nil), data...)
	r.observer.journal.mu.Unlock()
	r.observer.note(event, r.stage)
}

func (r journalingRegistrar) NativeWriteDone(context.Context, string) {}

func (r journalingRegistrar) EndNativeStep(context.Context) { r.observer.note("ended", r.stage) }

// TestNativeStepsRegisterTheirWritesInsideTheirGuard: the native step of the
// sign and version frames of a package, which write its own folder, register
// each file with the bytes it will hold before writing it, inside the guard
// they write under, and each has ended before the check that follows a
// native frame reads the checkout. The lock-file frame, which may write
// anywhere, registers nothing.
func TestNativeStepsRegisterTheirWritesInsideTheirGuard(t *testing.T) {
	root := t.TempDir()
	seedFile(t, root, "a/package.json", `{"name": "@acme/a", "version": "1.0.0"}`)
	p := avPlan(root, signedSpace(model.ScopeRoot, "locksync"), "a")
	fillUpdates(p)
	remote := &fakeRemote{}
	journal := &observerJournal{}
	observer := journalingFrameObserver{journal: journal, remote: remote, written: map[string][]byte{}}
	executor := newExecutor(execSpec{Runner: &fakeRunner{}, Tagger: &fakeTagger{}, Build: 2, Publish: 2})
	executor.Remote = remote
	executor.PreparationFrames = observer
	executor.AfterNativeFrame = func(_ context.Context, check NativeFrameCheck) error {
		journal.note("checked " + check.Stage)
		return nil
	}

	results := executor.Run(context.Background(), p)

	require.Equal(t, StatusPublished, results["a"].Status, "%v", results["a"].Err)
	assert.Equal(t, []string{"started sign", "registered package.json before its write sign", "ended sign",
		"checked sign", "started version", "ended version", "checked version", "checked syncLock"}, journal.list(),
		"the version step finds the version the sign step wrote, so it writes nothing")
	manifest := filepath.Join(root, "a", "package.json")
	written, err := os.ReadFile(manifest)
	require.NoError(t, err)
	assert.Equal(t, string(observer.written[manifest]), string(written), "the file holds what was registered")
}

// guardNotingObserver notes every restoration it is told about with whether
// the restoration's guard was held.
type guardNotingObserver struct {
	journal *observerJournal
	remote  *fakeRemote
}

func (o guardNotingObserver) note(event string) {
	o.remote.mu.Lock()
	held := o.remote.held
	o.remote.mu.Unlock()
	if held == 0 {
		event += " unguarded"
	}
	o.journal.note(event)
}

func (o guardNotingObserver) FolderRestorationStarted(context.Context, *plan.Release) {
	o.note("started")
}

func (o guardNotingObserver) FolderRestored(context.Context, *plan.Release) { o.note("restored") }

func (o guardNotingObserver) FolderRestorationEnded(context.Context, *plan.Release) { o.note("ended") }

// TestRestorationIsToldInsideItsGuard: in a run that guards its checkout, a
// restoration registers what it writes and ends inside the guard it writes
// under, so no capture runs between its registration and its end.
func TestRestorationIsToldInsideItsGuard(t *testing.T) {
	p := mkPlan(planSpec{Names: []string{"a"}})
	p.Releases["a"].Pkg.Space.RevertOnFail = true
	journal := &observerJournal{}
	remote := &fakeRemote{failBuild: "a", failPart: PartCommands}
	ex := newExecutor(execSpec{Runner: &fakeRunner{}, Build: 2, Publish: 2})
	ex.Remote = remote
	ex.Reverter = journalingReverter{journal: journal}
	ex.FolderRestorations = guardNotingObserver{journal: journal, remote: remote}

	res := ex.Run(context.Background(), p)

	require.Equal(t, StatusFailed, res["a"].Status)
	assert.Equal(t, []string{"started", "restore a", "restored", "ended"}, journal.list())
}
