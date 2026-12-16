// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const (
	preparationBenchmarkRepository     = "repo"
	preparationBenchmarkFolderFormat   = "packages/%s"
	preparationBenchmarkPackageFormat  = "p%03d"
	preparationBenchmarkTaskFormat     = "%s:%s"
	preparationBenchmarkVersionKind    = "version"
	preparationBenchmarkPublishKind    = "publish"
	preparationBenchmarkRecordKind     = "record"
	preparationBenchmarkTemplate       = "template"
	preparationBenchmarkInputs         = "inputs"
	preparationBenchmarkLedgerOID      = "ledger"
	preparationBenchmarkPeer           = "peer"
	preparationBenchmarkPeerCapacity   = 2
	preparationBenchmarkBuildBudget    = 4
	preparationBenchmarkCorePackage    = 0
	preparationBenchmarkFirstConsumer  = 1
	preparationBenchmarkNoRemaining    = 0
	preparationBenchmarkEventsMetric   = "events/op"
	preparationBenchmarkTasksMetric    = "task-evaluations/event"
	preparationBenchmarkWritersMetric  = "writer-checks/event"
	preparationBenchmarkPreparedMetric = "prepared-ahead/build"
	// preparationTestEvaluationBound is the most task evaluations a pass may
	// spend per event: the named task, its children and the tasks an ended
	// writer held back.
	preparationTestEvaluationBound = 8
)

// preparationBenchmarkFeed is the ledger feed in memory: the benchmark
// appends one event for every change it makes, as the broker does.
type preparationBenchmarkFeed struct {
	ChoreographyPersistable
	events []ChoreographyEvent
}

func (f *preparationBenchmarkFeed) ReadEvents(_ context.Context, cursor ChoreographyEventCursor,
	maxEvents int) (ChoreographyEventPage, error) {
	start := int(cursor.Sequence)
	end := min(start+maxEvents, len(f.events))
	return ChoreographyEventPage{Events: slices.Clone(f.events[start:end]),
		Cursor: ChoreographyEventCursor{OID: preparationBenchmarkLedgerOID, Sequence: uint64(end)},
		More:   end < len(f.events)}, nil
}

// preparationBenchmarkScopes: a package's build reads its own folder and the
// core's; each package's writers write its own folder.
type preparationBenchmarkScopes struct{ core string }

func (s preparationBenchmarkScopes) ResolveReadFolders(spec ChoreographyTaskSpec) ([]ChoreographyFolder, bool) {
	return []ChoreographyFolder{
		{Repository: preparationBenchmarkRepository, Path: fmt.Sprintf(preparationBenchmarkFolderFormat, spec.Package)},
		{Repository: preparationBenchmarkRepository, Path: fmt.Sprintf(preparationBenchmarkFolderFormat, s.core)}}, true
}

func (s preparationBenchmarkScopes) ResolveWriteFolders(spec ChoreographyTaskSpec) ([]ChoreographyFolder, bool) {
	return []ChoreographyFolder{
		{Repository: preparationBenchmarkRepository, Path: fmt.Sprintf(preparationBenchmarkFolderFormat, spec.Package)}}, true
}

// preparationBenchmarkRun is one release-shaped run: every package has a
// version, build, publication and record; every package but the core
// versions after the core's record.
type preparationBenchmarkRun struct {
	broker *FirstNodeBroker
	feed   *preparationBenchmarkFeed
	ready  []string
	builds int
}

func newPreparationBenchmarkRun(packages int) *preparationBenchmarkRun {
	tasks := make(map[string]*indexedChoreographyTask)
	add := func(name, pkg, kind string, isWriter bool) {
		spec := ChoreographyTaskSpec{Task: name, Package: pkg, Kind: kind, ExecutorOwned: isWriter,
			Budget: ChoreographyBudgetBuild}
		if !isWriter {
			spec.NeedsPreparedInput, spec.TemplateDigest = true, preparationBenchmarkTemplate
		}
		tasks[name] = &indexedChoreographyTask{spec: spec, attempt: 1, inputsDigest: preparationBenchmarkInputs}
	}
	link := func(before, after string) {
		tasks[before].children = append(tasks[before].children, after)
		tasks[after].spec.Predecessors = append(tasks[after].spec.Predecessors, before)
		tasks[after].remaining++
	}
	core := fmt.Sprintf(preparationBenchmarkPackageFormat, preparationBenchmarkCorePackage)
	stage := func(pkg, kind string) string { return fmt.Sprintf(preparationBenchmarkTaskFormat, pkg, kind) }
	for index := range packages {
		pkg := fmt.Sprintf(preparationBenchmarkPackageFormat, index)
		add(stage(pkg, preparationBenchmarkVersionKind), pkg, preparationBenchmarkVersionKind, true)
		add(stage(pkg, KindBuild), pkg, KindBuild, false)
		add(stage(pkg, preparationBenchmarkPublishKind), pkg, preparationBenchmarkPublishKind, true)
		add(stage(pkg, preparationBenchmarkRecordKind), pkg, preparationBenchmarkRecordKind, true)
		link(stage(pkg, preparationBenchmarkVersionKind), stage(pkg, KindBuild))
		link(stage(pkg, KindBuild), stage(pkg, preparationBenchmarkPublishKind))
		link(stage(pkg, preparationBenchmarkPublishKind), stage(pkg, preparationBenchmarkRecordKind))
	}
	for index := preparationBenchmarkFirstConsumer; index < packages; index++ {
		link(stage(core, preparationBenchmarkRecordKind),
			stage(fmt.Sprintf(preparationBenchmarkPackageFormat, index), preparationBenchmarkVersionKind))
	}
	feed := &preparationBenchmarkFeed{}
	broker := &FirstNodeBroker{log: zerolog.Nop(), tasks: tasks, persist: feed, executionStarted: true,
		members:  map[string]ChoreographyRuntimeNode{preparationBenchmarkPeer: {Name: preparationBenchmarkPeer}},
		nodeCaps: map[string]int{preparationBenchmarkPeer: preparationBenchmarkPeerCapacity},
		draining: map[string]bool{}, budgets: map[string]int{ChoreographyBudgetBuild: preparationBenchmarkBuildBudget},
		packageState: map[string]string{}}
	broker.preparation = newChoreographyReadyPreparation(tasks, preparationBenchmarkScopes{core: core})
	run := &preparationBenchmarkRun{broker: broker, feed: feed, builds: packages}
	for _, name := range broker.preparation.order {
		if tasks[name].remaining == preparationBenchmarkNoRemaining {
			run.ready = append(run.ready, name)
		}
	}
	return run
}

// pass is one preparer pass after an event: it prepares every task it may.
func (r *preparationBenchmarkRun) pass(ctx context.Context) {
	for {
		name, ok := r.broker.nextPreparationAfterEventsLocked(ctx)
		if !ok {
			return
		}
		r.broker.tasks[name].frameReady = true
		r.append(ChoreographyEvent{Kind: ChoreographyFrameReady, Task: name})
	}
}

func (r *preparationBenchmarkRun) append(event ChoreographyEvent) {
	r.feed.events = append(r.feed.events, event)
}

// finish runs the tasks in the order they became ready, a build as a claim
// and then its terminal, each with its own event and pass, and answers how
// many builds were prepared before their claim.
func (r *preparationBenchmarkRun) finish(ctx context.Context) int {
	prepared := 0
	r.pass(ctx)
	for len(r.ready) > preparationBenchmarkNoRemaining {
		name := r.ready[0]
		r.ready = r.ready[1:]
		task := r.broker.tasks[name]
		if !task.spec.ExecutorOwned {
			if task.frameReady {
				prepared++
			}
			task.claim = name
			r.append(ChoreographyEvent{Kind: ChoreographyClaimAccepted, Task: name})
			r.pass(ctx)
		}
		task.terminal = true
		for _, child := range task.children {
			r.broker.tasks[child].remaining--
			if r.broker.tasks[child].remaining == preparationBenchmarkNoRemaining {
				r.ready = append(r.ready, child)
			}
		}
		r.append(ChoreographyEvent{Kind: ChoreographyTerminal, Task: name})
		r.pass(ctx)
	}
	return prepared
}

// BenchmarkReadyPreparationPasses runs a release-shaped graph to its end with
// a preparer pass after every event, and reports the work those passes did
// per event: task evaluations and writer checks.
func BenchmarkReadyPreparationPasses(b *testing.B) {
	for _, packages := range []int{16, 128} {
		b.Run(fmt.Sprintf("tasks=%d", packages*4), func(b *testing.B) {
			events, evaluations, writerChecks, prepared, builds := 0, 0, 0, 0, 0
			for range b.N {
				run := newPreparationBenchmarkRun(packages)
				prepared += run.finish(b.Context())
				builds += run.builds
				events += len(run.feed.events)
				evaluations += run.broker.preparation.evaluations
				writerChecks += run.broker.preparation.writerChecks
			}
			b.ReportMetric(float64(events)/float64(b.N), preparationBenchmarkEventsMetric)
			b.ReportMetric(float64(evaluations)/float64(events), preparationBenchmarkTasksMetric)
			b.ReportMetric(float64(writerChecks)/float64(events), preparationBenchmarkWritersMetric)
			b.ReportMetric(float64(prepared)/float64(builds), preparationBenchmarkPreparedMetric)
		})
	}
}

// In a release-shaped run every build is prepared before its claim, while
// other packages' native writers are still to run, and a pass evaluates a
// handful of tasks per event however many tasks the run has.
func TestReadyPreparationPreparesEveryBuildOfAReleaseAhead(t *testing.T) {
	for _, packages := range []int{6, 64} {
		run := newPreparationBenchmarkRun(packages)
		require.Equal(t, packages, run.finish(t.Context()), "every build was prepared before its claim")
		evaluationsPerEvent := float64(run.broker.preparation.evaluations) / float64(len(run.feed.events))
		require.Less(t, evaluationsPerEvent, float64(preparationTestEvaluationBound),
			"a pass evaluates the tasks an event changed, not every task")
	}
}
