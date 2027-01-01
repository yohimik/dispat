// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// What a distributed run says about itself when it is over (CCME §28.9).
//
// The last paragraph of §28.9 is the whole specification of this file, and it
// is one sentence worth quoting: a completed task is not synonymous with a
// released package. A run that spread its work over several machines has four
// different things to report about each package and they can disagree in every
// combination. The computation may have completed and its outputs still have
// been refused. The outputs may have been admitted and the publication never
// authorized. The publication may have succeeded and the record have failed,
// which is the one state the next run cannot reason about. And the publication
// may have neither succeeded nor failed, which is a fifth thing and the reason
// the profile exists.
//
// So the summary keeps them apart, one column each, rather than folding them
// into a word like "ok". It also prints where each task ran, including the
// tasks this machine took itself, because the first question anybody asks of a
// distributed run is which machine to go and look at.
//
// The order is the plan's, never the order the answers arrived in (§17.2 by way
// of §28.9). A distributed run finishes its packages in whatever order the
// machines happened to be free, and a reader comparing two runs of the same
// plan must not have to reconstruct the plan from the log.

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/rs/zerolog"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/kit/pkg/logger"
)

// The words a delegated task's computation is reported with.
const (
	ComputationCompleted = "completed"
	ComputationFailed    = "failed"
	ComputationCancelled = "cancelled"
)

// The words an output set is reported with: verified and installed where its
// consumers need it; refused for breaking one of the rules of §28.5, or not
// admitted because the run ended while it was being checked, as the task's
// settlement records both; or never declared at all. The log tells the two
// kinds of rejected apart: a refusal is a warning, an interruption a debug
// line.
const (
	OutputsAdmitted = "admitted"
	OutputsRejected = "rejected"
	OutputsNone     = "none"
)

// The words an orchestrator publication is reported with. Delegated build
// and preparation tasks report `none`.
const (
	PublicationSucceeded = "succeeded"
	PublicationFailed    = "failed"
	PublicationNone      = "none"
)

// The words a native record is reported with. A record is the orchestrator's
// own transaction, so a delegated run reports it exactly as a local one does:
// what is new is only that the thing being recorded happened elsewhere.
const (
	RecordingRecorded = "recorded"
	RecordingFailed   = "failed"
	RecordingNone     = "none"
)

const summaryPackageTaskSeparator = ":"

// TaskRecord is what one task of a distributed run came to, in the vocabulary
// §28.9 requires the summary to distinguish.
//
// It is one flat value per task rather than a tree per package because that is
// what a reader scans: one line per task, in plan order, with the same columns
// on every line whatever kind of work it was.
type TaskRecord struct {
	// Package and Stage are the work as the plan names it, and Task is the
	// two joined, which is the name every message of the attempt carried.
	Package string
	Stage   string
	Task    string
	// Node is where the frame ran, including this machine when the run placed
	// the frame on itself: "where" is the first question a distributed run is
	// asked, and leaving this machine out would make the answer a guess.
	Node    string
	Attempt int
	// The four outcomes §28.9 requires to be told apart, plus the identities
	// of the work they belong to.
	Computation string
	Outputs     string
	Publication string
	Recording   string
	// Queued is how long the assignment waited before a node claimed it, and
	// Ran is how long the work took once one had. They are separate because
	// they are charged differently: queue time is somebody else's run, and the
	// task deadline measures only the second of them.
	Queued time.Duration
	Ran    time.Duration
	// Files and Bytes are what this task's admitted output set consists of,
	// zero for a task that declared none.
	Files int
	Bytes int64
	// Exports is how many values the task's scripts exported, which is what a
	// consumer of the package reads back in its own environment.
	Exports int
	// Segment is the hybrid partition a task belonged to, empty in the other
	// modes.
	Segment string
}

// BlockedTask is one package this run did not attempt because something it
// depended on did not finish: which package, and the reason in the words the
// skip itself printed.
//
// It is in the summary because §28.9 requires blocked dependents to be
// distinguished, and because a distributed run makes them common: a node that
// went away blocks everything downstream of the package it was building, and a
// summary that listed only what ran would leave a reader counting absences.
type BlockedTask struct {
	Package string
	Reason  string
}

// RunSummary is everything one distributed run has to say about itself: what
// each task came to, what was prepared without being released, what was never
// attempted, and what the whole thing cost.
type RunSummary struct {
	Run string
	// Local is what the machine that started the run calls itself, so that a
	// line can say a frame ran here rather than naming this node as though it
	// were somebody else (gate 7b: `node` is the writer, `worker` is another).
	Local string
	// Order is the plan's own package order, which the lines are sorted by:
	// output order is the semantic order and never the arrival order.
	Order []string
	Tasks []TaskRecord
	// Prepared are the providers this run built without releasing them. They
	// are a task of the run like any other and are reported as one, which is
	// the only place a reader learns that a package's `dist` was rebuilt
	// although no version of it was published.
	Prepared []PreparedRecord
	Blocked  []BlockedTask
	// Wall is the time the distributed part of the run took, and Invocations
	// is how many git subprocesses it cost. Both are measured rather than
	// derived, and neither is a claim about anything: §28.7 forbids calling a
	// number a speed-up without the comparison it demands.
	Wall        time.Duration
	Invocations uint64
	// DistributionMode is the signed mode the run executed in.
	DistributionMode string
}

// summaryNoSegment marks a task outside hybrid mode.
const summaryNoSegment = ""

// Summarize prints one line per task in plan order, the totals that tell the
// outcomes apart, and what the run cost.
//
// Nothing is printed for a run that delegated nothing: a release with no
// worker links has one machine, one order of events and a summary of its own,
// and adding empty columns to it would be charging every user for a profile
// they did not ask for.
func (s RunSummary) Summarize(log zerolog.Logger) {
	lines := s.formatLines()
	if len(lines) == 0 {
		return
	}
	if outputLog := executionLogger(log, logger.LevelInfo); outputLog.IsEnabled(logger.LevelInfo) {
		for _, line := range lines {
			fields := []logger.Field{
				logger.Str("run", s.Run), logger.Str("package", line.Package), logger.Str("stage", line.Stage),
				logger.Str("task", line.Task), logger.Int("attempt", line.Attempt),
				logger.Str("computation", line.Computation), logger.Str("artifacts", line.Outputs),
				logger.Str("publication", line.Publication), logger.Str("recording", line.Recording),
			}
			isHere := line.Node == "" || line.Node == s.Local
			if !isHere {
				fields = append(fields, logger.Str("worker", line.Node))
			}
			if line.Queued > 0 {
				fields = append(fields, logger.Duration("queued", line.Queued))
			}
			if line.Ran > 0 {
				fields = append(fields, logger.Duration("took", line.Ran))
			}
			if line.Files > 0 {
				fields = append(fields, logger.Int("files", line.Files), logger.Int64("bytes", line.Bytes))
			}
			if line.Exports > 0 {
				fields = append(fields, logger.Int("exports", line.Exports))
			}
			if line.Segment != summaryNoSegment {
				fields = append(fields, logger.Str(ChoreographySegmentLogField, line.Segment))
			}
			outputLog.Info("task outcome", append(fields, logger.Bool("here", isHere))...)
		}
	}
	for _, blocked := range s.orderedBlocked() {
		if outputLog := executionLogger(log, logger.LevelInfo); outputLog.IsEnabled(logger.LevelInfo) {
			outputLog.Info("task outcome",
				logger.Str("run", s.Run),
				logger.Str("package", blocked.Package),
				logger.Str("blockedBy", blocked.Reason),
				logger.Str("computation", "none"),
				logger.Str("artifacts", OutputsNone),
				logger.Str("publication", PublicationNone),
				logger.Str("recording", RecordingNone))
		}
	}
	s.reportTotals(log, lines)
	s.reportMetrics(log, lines)
}

// summaryLine is one printed row: a task record with the ordering already
// applied.
type summaryLine = TaskRecord

// formatLines is every task of the run in the order it is printed: the plan's
// package order, and within one package the stage order a release performs.
func (s RunSummary) formatLines() []summaryLine {
	lines := make([]summaryLine, 0, len(s.Tasks)+len(s.Prepared))
	lines = append(lines, s.Tasks...)
	for _, prepared := range s.Prepared {
		// A prepared provider completed its computation and had its outputs
		// admitted, and nothing of it was published or recorded: that is the
		// whole of what a preparation is, and saying it in the same columns is
		// what makes it comparable with the rest.
		lines = append(lines, summaryLine{
			Package: prepared.Package, Stage: KindPrepare, Task: prepared.Task,
			Node: prepared.Node, Attempt: 1, Computation: prepared.Computation,
			Outputs: prepared.Outputs, Publication: prepared.Publication,
			Recording: RecordingNone,
		})
	}
	order := map[string]int{}
	for index, name := range s.Order {
		order[name] = index
	}
	sort.SliceStable(lines, func(i, j int) bool {
		if lines[i].Package != lines[j].Package {
			return resolveOrderIndex(order, lines[i].Package) < resolveOrderIndex(order, lines[j].Package)
		}
		return resolveStageRank(lines[i].Stage) < resolveStageRank(lines[j].Stage)
	})
	return lines
}

// resolveOrderIndex is where one package sits in the plan's order, and past
// the end for a package the plan does not name, which is what a prepared
// provider is.
func resolveOrderIndex(order map[string]int, packageName string) int {
	if index, isPlanned := order[packageName]; isPlanned {
		return index
	}
	return len(order)
}

// resolveStageRank is the order a release performs one package's stages in, so
// that a package's preparation, build and publication read downwards.
func resolveStageRank(stage string) int {
	switch stage {
	case KindPrepare:
		return 0
	case KindBuild, KindRun:
		return 1
	case StagePublish:
		return 3
	default:
		return 2
	}
}

// orderedBlocked is the packages nothing was attempted for, in plan order.
func (s RunSummary) orderedBlocked() []BlockedTask {
	order := map[string]int{}
	for index, name := range s.Order {
		order[name] = index
	}
	blocked := append([]BlockedTask(nil), s.Blocked...)
	sort.SliceStable(blocked, func(i, j int) bool {
		return resolveOrderIndex(order, blocked[i].Package) < resolveOrderIndex(order, blocked[j].Package)
	})
	return blocked
}

// reportTotals is the line §28.9 asks for in so many words: completed
// computation, admitted outputs, successful publication, durable native
// recording and blocked dependents, each counted
// separately because a completed task is not a released package.
func (s RunSummary) reportTotals(log zerolog.Logger, lines []summaryLine) {
	computed, admitted, published, recorded := 0, 0, 0, 0
	for _, line := range lines {
		if line.Computation == ComputationCompleted {
			computed++
		}
		if line.Outputs == OutputsAdmitted {
			admitted++
		}
		if line.Publication == PublicationSucceeded {
			published++
		}
		if line.Recording == RecordingRecorded {
			recorded++
		}
	}
	if outputLog := executionLogger(log, logger.LevelInfo); outputLog.IsEnabled(logger.LevelInfo) {
		outputLog.Info("distributed execution summary",
			logger.Str("run", s.Run),
			logger.Int("tasks", len(lines)),
			logger.Int("computed", computed),
			logger.Int("admitted", admitted),
			logger.Int("published", published),
			logger.Int("recorded", recorded),
			logger.Int("blocked", len(s.Blocked)),
			logger.Str(ChoreographyModeLogField, s.DistributionMode))
	}
}

// reportMetrics is what the run cost, and nothing about what it saved.
//
// §28.7 is explicit that no performance claim may be made without a pinned
// fixture and a comparison, so this line carries measurements and no
// comparison at all: the phases that were actually timed, the work that was
// actually transferred, and the git invocations it took. A field nothing
// measured is left out rather than filled with a zero a reader would read as a
// measurement.
func (s RunSummary) reportMetrics(log zerolog.Logger, lines []summaryLine) {
	queued, ran := time.Duration(0), time.Duration(0)
	files, bytes, delegated := 0, int64(0), 0
	executions := map[string]int{}
	for _, line := range lines {
		queued += line.Queued
		ran += line.Ran
		files += line.Files
		bytes += line.Bytes
		executions[line.Package]++
		if line.Node != "" && line.Node != s.Local {
			delegated++
		}
	}
	if outputLog := executionLogger(log, logger.LevelInfo); outputLog.IsEnabled(logger.LevelInfo) {
		fields := []logger.Field{logger.Str("run", s.Run), logger.Duration("wall", s.Wall), logger.Duration("queue", queued),
			logger.Duration("execution", ran), logger.Int("files", files), logger.Int64("bytes", bytes),
			logger.Int("delegated", delegated), logger.Int("local", len(lines)-delegated),
			logger.Int("packages", len(executions)), logger.Str(ChoreographyModeLogField, s.DistributionMode)}
		if s.Invocations > 0 {
			fields = append(fields, logger.Uint64("gitInvocations", s.Invocations))
		}
		outputLog.Info("execution metrics", fields...)
	}
}

// rememberTaskOutcome records what one placed task came to, which is the one
// place every kind of work passes through: a build, a preparation and a
// publication are all placed, and all three are reported in the same columns.
func (c *Coordinator) rememberTaskOutcome(record TaskRecord) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if admitted := c.outputs.find(record.Package); admitted != nil {
		record.Outputs = OutputsAdmitted
		record.Files, record.Bytes = admitted.manifest.files, admitted.manifest.bytes
	}
	c.taskRecords = append(c.taskRecords, record)
}

// TaskRecords are what every task this run placed came to, in the order the
// run decided them. The summary sorts them; this answers them.
//
// A sweep task's outputs are read at this moment rather than when the task
// ended, because a sweep settles them only once every task has answered: a
// set admitted when its task finished is left out of the merge if a task that
// finished later wrote one of its paths with other bytes.
func (c *Coordinator) TaskRecords() []TaskRecord {
	c.mu.Lock()
	records := append([]TaskRecord(nil), c.taskRecords...)
	c.mu.Unlock()
	for index := range records {
		// A sweep summary prints the configured script as Stage (for example
		// run:tests), while the signed task identity remains package:run.
		// Use that exact kind-bearing identity so a custom release stage with
		// a similar display name cannot consume a sweep output verdict.
		id := records[index].Task
		pkg, _, leaf := SweepMember(ChoreographyTaskSpec{Task: id, Package: id, Kind: KindRun})
		if c.sweepOutputs == nil || id != records[index].Package+summaryPackageTaskSeparator+KindRun &&
			(!leaf || pkg != records[index].Package) {
			continue
		}
		outcome, manifest := c.sweepOutputs.resolveOutcome(records[index].Task)
		records[index].Outputs = outcome
		if manifest != nil && outcome == OutputsAdmitted {
			records[index].Files, records[index].Bytes = manifest.Files, manifest.Bytes
		}
	}
	return records
}

// resolveTaskOutcome is what one attempt's failure, or the absence of one,
// says about the two things a task can be reported against.
//
// An interrupted run cancels its work rather than failing it, which keeps a
// package out of the failure hooks. Other attempts complete or fail.
func (c *Coordinator) resolveTaskOutcome(task, stage string, err error) (computation, publication string) {
	if err == nil {
		return ComputationCompleted, resolvePublicationOf(stage, PublicationSucceeded)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return ComputationCancelled, resolvePublicationOf(stage, PublicationFailed)
	}
	return ComputationFailed, resolvePublicationOf(stage, PublicationFailed)
}

// resolvePublicationOf is what a task of one stage says about publication: a
// build and a preparation publish nothing at all, whatever became of them.
func resolvePublicationOf(stage, outcome string) string {
	if stage != StagePublish {
		return PublicationNone
	}
	return outcome
}

// GitInvocations is how many git subprocesses this process has started, which
// is the one cost of the transport that can be measured without instrumenting
// it.
//
// It is answered here rather than read from gitx by the caller so that the
// summary's fields all come from one place, and it is the process's total
// rather than the run's: a release is one process, and a counter scoped to the
// coordinator would be a second counter disagreeing with the first.
func (c *Coordinator) GitInvocations() uint64 { return gitx.GitInvocations() }
