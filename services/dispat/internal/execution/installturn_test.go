// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// Two installs into one checkout, ordered by the test rather than by luck:
// each install's renames go through the test, and the log line of an install
// that waits for its turn says when the other one may go on.

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

// eventSignal is closed once, by whichever goroutine sees the event first.
type eventSignal struct {
	once sync.Once
	seen chan struct{}
}

func newEventSignal() *eventSignal { return &eventSignal{seen: make(chan struct{})} }

func (s *eventSignal) raise() { s.once.Do(func() { close(s.seen) }) }

// turnWaitLog is a logger that raises the signal when an install writes that
// it waits for its turn.
type turnWaitLog struct{ waiting *eventSignal }

func (w turnWaitLog) Write(line []byte) (int, error) {
	if strings.Contains(string(line), installTurnWaitingLogText) {
		w.waiting.raise()
	}
	return len(line), nil
}

// rivalInstalls is two installs of one path into one checkout, each with its
// staged file, over a checkout that holds an older one.
type rivalInstalls struct {
	into          string
	first, second InstallRequest
	waiting       *eventSignal
}

func newRivalInstalls(t *testing.T) *rivalInstalls {
	t.Helper()
	rivals := &rivalInstalls{into: t.TempDir(), waiting: newEventSignal()}
	rivals.write(t, rivals.into, "old\n")
	turn := &installTurn{}
	request := func(content string) InstallRequest {
		staging := t.TempDir()
		rivals.write(t, staging, content)
		return InstallRequest{Dir: rivals.into, Staging: staging, turn: turn,
			Log: zerolog.New(turnWaitLog{rivals.waiting}).Level(zerolog.TraceLevel),
			Manifest: &OutputManifest{Package: "core", Roots: []string{"dist"},
				Entries: []ManifestEntry{{Path: "dist/value.txt", Type: EntryFile, Mode: EntryModeFile}}}}
	}
	rivals.first, rivals.second = request("first\n"), request("second\n")
	return rivals
}

func (r *rivalInstalls) write(t *testing.T, dir, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "dist"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "dist", "value.txt"), []byte(content), 0o644))
}

// TestInstallsIntoOneRootNeverInterleave: the second install starts once the
// first has seen the previous output and before it moves it aside. It used to
// move that output aside itself, and the first then failed with "moving the
// previous build output root aside: no such file or directory". Now it waits,
// both succeed, and the later one is what the checkout holds.
func TestInstallsIntoOneRootNeverInterleave(t *testing.T) {
	for name, install := range map[string]func(context.Context, InstallRequest) error{
		"replacing a root": replaceOutputRoots,
		"merging a file":   mergeStagedEntries,
	} {
		t.Run(name, func(t *testing.T) {
			rivals := newRivalInstalls(t)
			firstMoved, secondMoved := newEventSignal(), newEventSignal()
			finished := make(chan error, 1)
			rivals.second.rename = func(from, to string) error {
				err := os.Rename(from, to)
				secondMoved.raise()
				<-firstMoved.seen
				return err
			}
			var start sync.Once
			rivals.first.rename = func(from, to string) error {
				start.Do(func() {
					go func() { finished <- install(context.Background(), rivals.second) }()
					select {
					case <-rivals.waiting.seen:
					case <-secondMoved.seen:
					}
				})
				defer firstMoved.raise()
				return os.Rename(from, to)
			}

			firstErr := install(t.Context(), rivals.first)

			require.NoError(t, firstErr)
			require.NoError(t, <-finished)
			assert.Equal(t, "second\n", readInstalled(t, rivals.into, "dist/value.txt"))
			assert.Empty(t, asideLeftovers(t, rivals.into))
			assert.Empty(t, asideLeftovers(t, filepath.Join(rivals.into, "dist")))
		})
	}
}

// TestInstallRollbackNeverTakesBackAnotherInstall: the first install fails
// after its first root is in place, and the second arrives before the first
// has rolled back. The rollback used to remove the root the second had just
// installed and put the oldest one back.
func TestInstallRollbackNeverTakesBackAnotherInstall(t *testing.T) {
	rivals := newRivalInstalls(t)
	rivals.first.Manifest.Roots = []string{"dist", "never-staged"}
	secondDone := newEventSignal()
	finished := make(chan error, 1)
	var start sync.Once
	rivals.first.rename = func(from, to string) error {
		err := os.Rename(from, to)
		if to != filepath.Join(rivals.into, "dist") {
			return err
		}
		start.Do(func() {
			go func() {
				finished <- replaceOutputRoots(context.Background(), rivals.second)
				secondDone.raise()
			}()
			select {
			case <-rivals.waiting.seen:
			case <-secondDone.seen:
			}
		})
		return err
	}

	err := replaceOutputRoots(t.Context(), rivals.first)

	require.ErrorContains(t, err, "never-staged")
	require.NoError(t, <-finished)
	assert.Equal(t, "second\n", readInstalled(t, rivals.into, "dist/value.txt"))
	assert.Empty(t, asideLeftovers(t, rivals.into))
}

// TestInstallRollbackRemovesNothingInsideItsTurn: the output a failed install
// had put in place can hold gigabytes, so the turn only renames it. It is
// still there, under a name of its own, when the turn's moves are over, and
// the caller removes it after the turn.
func TestInstallRollbackRemovesNothingInsideItsTurn(t *testing.T) {
	for name, row := range map[string]struct {
		breakIt func(*InstallRequest)
		moves   func(InstallRequest) ([]string, error)
		install func(context.Context, InstallRequest) error
		kept    string
	}{
		"replacing a root": {func(r *InstallRequest) { r.Manifest.Roots = []string{"dist", "never-staged"} },
			moveOutputRoots, replaceOutputRoots, "value.txt"},
		"merging a file": {func(r *InstallRequest) {
			r.Manifest.Entries = append(r.Manifest.Entries, ManifestEntry{Path: "never-staged", Type: EntryFile, Mode: EntryModeFile})
		}, moveStagedEntries, mergeStagedEntries, ""},
	} {
		t.Run(name, func(t *testing.T) {
			rivals := newRivalInstalls(t)
			row.breakIt(&rivals.first)

			asides, err := row.moves(rivals.first)

			require.ErrorContains(t, err, "never-staged")
			require.Len(t, asides, 1)
			content, err := os.ReadFile(filepath.Join(asides[0], row.kept))
			require.NoError(t, err)
			assert.Equal(t, "first\n", string(content), "what the install had put in place is not removed yet")
			assert.Equal(t, "old\n", readInstalled(t, rivals.into, "dist/value.txt"))

			row.breakIt(&rivals.second)
			require.ErrorContains(t, row.install(t.Context(), rivals.second), "never-staged")
			assert.Equal(t, []string{filepath.Base(asides[0])},
				append(asideLeftovers(t, rivals.into), asideLeftovers(t, filepath.Join(rivals.into, "dist"))...),
				"the whole install leaves nothing of its own aside")
			assert.Equal(t, "old\n", readInstalled(t, rivals.into, "dist/value.txt"))
		})
	}
}

// TestInterruptedAdmissionRejectsNothing: a run cancelled while a valid set is
// checked, staged or waiting for its turn reports the cancellation. It used to
// report the set as rejected, with the integrity code and no reason. A set
// that breaks a rule is still rejected, whatever became of the run.
func TestInterruptedAdmissionRejectsNothing(t *testing.T) {
	for name, interrupt := range map[string]func(*stageAdmissions, context.CancelFunc){
		"while the set is checked": func(_ *stageAdmissions, cancel context.CancelFunc) { cancel() },
		"while the set is staged": func(a *stageAdmissions, cancel context.CancelFunc) {
			a.git.Log = zerolog.New(cancelOnLog{text: "object reader opened", cancel: cancel})
		},
		"at the turn": func(a *stageAdmissions, cancel context.CancelFunc) {
			a.coordinator.installs.mu.Lock()
			go func() {
				<-a.waiting.seen
				cancel()
				a.coordinator.installs.mu.Unlock()
			}()
		},
	} {
		t.Run(name, func(t *testing.T) {
			admissions := newStageAdmissions(t)
			produced := admissions.produce(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			interrupt(admissions, cancel)

			outcome, err := admissions.coordinator.readTaskOutcome(ctx, "core:build", 1, release.StageOutcome{},
				Result{Header: Header{Node: "build-a"}, Status: StatusSucceeded, Outputs: produced.manifest}, produced.commit, "",
				admissions.request(StageBuild))

			require.ErrorIs(t, err, context.Canceled)
			assert.NotContains(t, err.Error(), "cannot be used")
			assert.NotContains(t, admissions.log.String(), "artifacts rejected")
			assert.NotContains(t, admissions.log.String(), CodeIntegrity)
			assert.True(t, outcome.OutputAdmissionRejected, "the signed settlement offers no consumer an unverified set")
			assert.Nil(t, admissions.coordinator.outputs.find("core"))
			assert.NoDirExists(t, filepath.Join(admissions.into, "dist"))
		})
	}
	t.Run("a set that breaks a rule", func(t *testing.T) {
		admissions := newStageAdmissions(t)
		produced := admissions.produce(t)
		produced.manifest.Digest = "forged"
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		err := admissions.admit(ctx, produced)

		assert.Equal(t, ReasonOutputDigest, OutputFaultReason(err))
		assert.Contains(t, admissions.log.String(), "artifacts rejected")
	})
}

// cancelOnLog cancels a context when a line with this text is written.
type cancelOnLog struct {
	text   string
	cancel context.CancelFunc
}

func (c cancelOnLog) Write(line []byte) (int, error) {
	if strings.Contains(string(line), c.text) {
		c.cancel()
	}
	return len(line), nil
}

// TestCancelledInstallMovesNothing: an install cancelled before its turn came
// answers the cancellation, leaves the checkout as it found it, and leaves
// the turn to the next install.
func TestCancelledInstallMovesNothing(t *testing.T) {
	rivals := newRivalInstalls(t)
	ctx, cancel := context.WithCancel(t.Context())
	finished := make(chan error, 1)
	rivals.first.turn.mu.Lock()
	go func() { finished <- replaceOutputRoots(ctx, rivals.first) }()
	<-rivals.waiting.seen
	cancel()
	rivals.first.turn.mu.Unlock()

	require.ErrorIs(t, <-finished, context.Canceled)
	assert.Equal(t, "old\n", readInstalled(t, rivals.into, "dist/value.txt"))
	assert.Empty(t, asideLeftovers(t, rivals.into))
	require.NoError(t, replaceOutputRoots(t.Context(), rivals.second), "the turn was given back")
	assert.Equal(t, "second\n", readInstalled(t, rivals.into, "dist/value.txt"))
}

// stageAdmissions is a coordinator that admits the output sets of one
// package into a checkout of their own.
type stageAdmissions struct {
	*outputFixture
	coordinator *Coordinator
	into        string
	waiting     *eventSignal
	log         *bytes.Buffer
}

func newStageAdmissions(t testing.TB) *stageAdmissions {
	t.Helper()
	fixture := newOutputFixture(t, "packages/core")
	signer, err := NewSigner("install-turn-secret")
	require.NoError(t, err)
	waiting, log := newEventSignal(), &bytes.Buffer{}
	return &stageAdmissions{outputFixture: fixture, into: t.TempDir(), waiting: waiting, log: log,
		coordinator: &Coordinator{Run: "run-1", PlanDigest: "digest", Generation: "generation",
			Local: LocalNode{Name: "first"}, Limits: testLimits, Signer: signer,
			outputs: newOutputRegistry(), sweepOutputs: newSweepOutputs(),
			Log: zerolog.New(zerolog.MultiLevelWriter(turnWaitLog{waiting}, log)).Level(zerolog.TraceLevel),
			dispatch: Dispatch{Store: fixture.git,
				Sources:        func(string) []Source { return []Source{{Path: ".", Dir: fixture.dir}} },
				OpenRepository: func(string) *gitx.LocalGitx { return fixture.git }}}}
}

func (a *stageAdmissions) request(stage string) release.StageRequest {
	return release.StageRequest{Stage: stage, Dir: a.into,
		Descriptor: release.Stage{Name: stage, IsProducingOutputs: stage == StageBuild},
		Release:    &plan.Release{Pkg: &model.Package{Name: "core", Space: &model.Space{BuildOutputs: []string{"dist"}}}}}
}

// produce captures the package's dist, holding one new file, as the signed
// result of its build.
func (a *stageAdmissions) produce(t *testing.T) producedOutputs {
	t.Helper()
	a.write(t, "dist/value.txt", "new\n", 0o644)
	manifest, err := CaptureOutputs(t.Context(), CaptureRequest{Git: a.git, Dir: a.pkgDir, PackagePath: a.pkgPath,
		Roots: []string{"dist"}, Limits: testLimits,
		Manifest: OutputManifest{Run: "run-1", PlanDigest: "digest", Task: "core:build", Attempt: 1,
			Generation: "generation", Node: "first", Package: "core", Version: "1.0.0",
			Platform: Platform{OS: "linux", Arch: "amd64", Dispat: "test"}}})
	require.NoError(t, err)
	commit, err := reportTestResult(t.Context(), a.coordinator, a.git, manifest)
	require.NoError(t, err)
	return producedOutputs{node: "first", store: a.git, commit: commit, manifest: manifest, attempt: 1}
}

func (a *stageAdmissions) admit(ctx context.Context, produced producedOutputs) error {
	return a.coordinator.admitOutputs(ctx, "core:build", produced, a.request(StageBuild))
}

// TestEveryInstallIntoTheRunsCheckoutTakesItsTurn: admission, a local
// publisher and a sweep's merge write into the same checkout, so each of them
// waits while another has the turn, and moves nothing until it is its own.
func TestEveryInstallIntoTheRunsCheckoutTakesItsTurn(t *testing.T) {
	for name, prepare := range map[string]func(*testing.T, *stageAdmissions) func(context.Context) error{
		"admission": func(t *testing.T, a *stageAdmissions) func(context.Context) error {
			produced := a.produce(t)
			return func(ctx context.Context) error { return a.admit(ctx, produced) }
		},
		"publisher": func(t *testing.T, a *stageAdmissions) func(context.Context) error {
			produced := a.produce(t)
			a.coordinator.outputs.remember("core", &admittedOutputs{store: a.git, commit: produced.commit,
				manifest: newAdmittedManifest(produced.manifest)})
			return func(ctx context.Context) error {
				return a.coordinator.prepareLocalPublishInputs(ctx, a.request(StagePublish))
			}
		},
		"sweep merge": func(t *testing.T, a *stageAdmissions) func(context.Context) error {
			a.writeAtRoot(t, "dist/value.txt", "new\n")
			manifest, err := a.captureSweep(t, []string{"dist"})
			require.NoError(t, err)
			require.NoError(t, os.RemoveAll(filepath.Join(a.dir, "dist")))
			a.into = a.dir
			a.coordinator.sweepOutputs.admit(&sweepSet{task: "core:run", packageName: "core",
				node: "build-a", repository: a.git, manifest: manifest})
			return a.coordinator.MergeSweepOutputs
		},
	} {
		t.Run(name, func(t *testing.T) {
			admissions := newStageAdmissions(t)
			install := prepare(t, admissions)
			finished := make(chan error, 1)
			admissions.coordinator.installs.mu.Lock()

			go func() { finished <- install(context.Background()) }()
			select {
			case <-admissions.waiting.seen:
			case err := <-finished:
				admissions.coordinator.installs.mu.Unlock()
				require.Fail(t, "the install did not wait for its turn", "%v", err)
			}
			assert.NoDirExists(t, filepath.Join(admissions.into, "dist"))
			admissions.coordinator.installs.mu.Unlock()

			require.NoError(t, <-finished)
			assert.Equal(t, "new\n", readInstalled(t, admissions.into, "dist/value.txt"))
		})
	}
}

// reportTestResult writes the signed result a consumer reads for a set
// captured in store, and answers the commit it sits at.
func reportTestResult(ctx context.Context, c *Coordinator, store *gitx.LocalGitx,
	manifest *OutputManifest) (string, error) {
	document, err := json.Marshal(Result{
		Header: Header{
			Protocol: ProtocolVersion, Kind: KindBuild, Run: c.Run,
			PlanDigest: c.PlanDigest, Task: manifest.Task, Attempt: manifest.Attempt,
			Generation: c.Generation, Node: c.Local.Name,
			IssuedAt: time.Now().UTC().Format(time.RFC3339),
		},
		Status:   StatusSucceeded,
		Platform: manifest.Platform,
		Outputs:  manifest,
	})
	if err != nil {
		return "", err
	}
	return formatMessageCommit(ctx, store, c.Signer, MessageResult, document, nil,
		carriedOutputs(manifest))
}
