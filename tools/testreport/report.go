// Command testreport turns what a full test run left behind — the coverage
// profiles, the `go test -json` logs and the benchmark streams — into one JSON
// document the documentation site renders.
//
// It exists because the numbers were written by hand in four places and had
// already drifted apart: the coverage page, the CLI README and the integration
// suite's results file each claimed a different total. A release measures all
// of them for real; this turns that measurement into the only copy.
//
// The document is a release artifact, never committed: the release workflow
// builds it in the job that runs the full suite and hands it to the job that
// builds the site. A site built without one renders the same pages with the
// numbers left out.
package main

import (
	"encoding/json"
	"time"
)

// Report is the whole document. Field order here is the order it serialises
// in, which is the order a human reading the artifact wants.
type Report struct {
	// GeneratedAt and Commit are what make a stale artifact visible: the docs
	// page prints both, so numbers from another commit cannot pass silently
	// for this one.
	GeneratedAt time.Time   `json:"generatedAt"`
	Commit      string      `json:"commit"`
	Coverage    Coverage    `json:"coverage"`
	Suite       Suite       `json:"suite"`
	Benchmarks  Benchmarks  `json:"benchmarks"`
	Experiments Experiments `json:"experiments"`
}

// Coverage is the statement coverage of the workspace, by layer and by
// package.
type Coverage struct {
	// Total is every profile merged, without the packages Excluded names: the
	// number the README badge carries and the stable gate reads.
	Total Stats `json:"total"`
	// Unit is the modules' own test binaries, Integration the instrumented
	// dispat binary the black-box suite drives. They overlap, which is the
	// point — Total is not their sum.
	Unit        Stats    `json:"unit"`
	Integration Stats    `json:"integration"`
	Modules     []Module `json:"modules"`
	// IntegrationModules keeps the black-box layer attributable. A high
	// aggregate cannot hide a first-party module that was absent from the
	// instrumented binary or was barely exercised.
	IntegrationModules []Module `json:"integrationModules"`
	// IntegrationMissing names production packages present in the unit
	// inventory but absent from the integration denominator. Their statements
	// are missing, not uncovered, so the integration gate must reject them.
	IntegrationMissing []Package `json:"integrationMissing"`
	// Excluded is what none of the figures above count: generated code, test
	// doubles and tooling, each with its prefix, its reason and how many
	// statements it took out. Listed so a figure cannot be read as covering
	// them.
	Excluded []Exclusion `json:"excluded"`
	// TotalWithEverything and IntegrationWithEverything are Total and
	// Integration with the excluded packages counted again: the measure as it
	// was before the exclusions, so a figure stays comparable with the ones
	// published under it.
	TotalWithEverything       Stats `json:"totalWithEverything"`
	IntegrationWithEverything Stats `json:"integrationWithEverything"`
}

// Exclusion is one package path prefix the coverage figures leave out, and
// what leaving it out removed from the merged and the integration layers.
type Exclusion struct {
	Prefix      string `json:"prefix"`
	Reason      string `json:"reason"`
	Total       Stats  `json:"total"`
	Integration Stats  `json:"integration"`
}

// Stats is one statement-coverage measurement.
type Stats struct {
	Statements int     `json:"statements"`
	Covered    int     `json:"covered"`
	Percent    float64 `json:"percent"`
}

// Module is one Go module of the workspace with the packages inside it. The
// module's own numbers are its packages' totals, so the docs table can render
// a module row and indent its packages under it.
type Module struct {
	Path string `json:"path"`
	Stats
	Packages []Package `json:"packages"`
}

// Package is one Go package's coverage, keyed by its workspace-relative path.
type Package struct {
	Path string `json:"path"`
	Stats
}

// Suite is what the test run itself did, one entry per `go test` invocation.
type Suite struct {
	Totals Counts  `json:"totals"`
	Groups []Group `json:"groups"`
}

// Group is one invocation: the `tests` script of one package, or one of the
// integration suite's two passes.
type Group struct {
	// ID is the log's name, chosen by whoever called `testreport test`.
	ID string `json:"id"`
	// Path is the module the invocation tested, derived from the import paths
	// in the log rather than from the ID.
	Path string `json:"path"`
	// Race marks the pass that ran under the race detector, by the `-race`
	// suffix `testreport test` documents.
	Race bool `json:"race"`
	Counts
	// FuzzTargets are the fuzz functions this invocation ran, each with the
	// number of corpus entries it was executed against. A fuzz target under a
	// plain `go test` runs its seed corpus, so the entry count is what the run
	// actually exercised rather than a promise about a fuzzing session nobody
	// ran here.
	FuzzTargets []FuzzTarget `json:"fuzzTargets"`
}

// FuzzTarget is one fuzz function and what the run put through it.
type FuzzTarget struct {
	Name string `json:"name"`
	// Package is the import path, so two targets of one name in two packages
	// stay apart.
	Package string `json:"package"`
	// Seeds is the corpus entries executed: the f.Add seeds, plus whatever
	// testdata/fuzz holds for the target.
	Seeds int `json:"seeds"`
}

// Benchmarks is what the benchmark pass measured, one group per invocation.
//
// It is a section of its own rather than part of Suite because a benchmark run
// is a different run: the suite proves the code is right, and this says what it
// costs. Folding a measurement into a tally would make neither readable.
type Benchmarks struct {
	Groups []BenchGroup `json:"groups"`
}

// BenchGroup is one `testreport bench` invocation, with the machine it ran on.
// The machine is part of the measurement: a nanosecond figure without the CPU
// that produced it is a number nobody can compare anything to.
type BenchGroup struct {
	ID      string      `json:"id"`
	Path    string      `json:"path"`
	Goos    string      `json:"goos"`
	Goarch  string      `json:"goarch"`
	CPU     string      `json:"cpu"`
	Results []Benchmark `json:"results"`
}

// Benchmark is one benchmark's result, as `go test -bench -benchmem` reports
// it. Zero is "the benchmark did not report this": a run without -benchmem
// leaves the two allocation figures at nought, and only a benchmark calling
// SetBytes reports a throughput.
type Benchmark struct {
	Name    string `json:"name"`
	Package string `json:"package"`
	// Procs is the GOMAXPROCS the name carried as its -N suffix.
	Procs int `json:"procs"`
	// Runs is the iteration count the timing was averaged over, which is what
	// says how much to trust it.
	Runs        int     `json:"runs"`
	NsPerOp     float64 `json:"nsPerOp"`
	BytesPerOp  int     `json:"bytesPerOp"`
	AllocsPerOp int     `json:"allocsPerOp"`
	MBPerSec    float64 `json:"mbPerSec"`
}

// Experiments is what the release experiments recorded: one campaign of cells
// against one published image.
//
// It is a section of its own for the same reason the benchmarks are. The
// suite says the code is right and the benchmarks say what it costs; this
// says what the released binary does when a registry refuses an upload
// halfway through or somebody else pushes while it runs. Neither of the other
// two can answer that, because neither runs the shipped bytes against a
// registry that is allowed to break.
type Experiments struct {
	// Version is the dispat every cell ran against, read out of the binary's
	// own --version line inside the container rather than from whatever asked
	// for the run. Empty when the cells disagree, which is the only honest
	// answer to "which release is this page about".
	Version string `json:"version"`
	Cells   []Cell `json:"cells"`
}

// Cell is one run of one protocol against one tool: the unit the harness
// executes, records and names its artifacts folder after.
type Cell struct {
	// ID is that folder's name, which is also how a cell is named on a
	// command line: `midrelease-conflict-dispat`.
	ID         string `json:"id"`
	Experiment string `json:"experiment"`
	// Scenario is empty for an experiment that has only one, which is a fact
	// about the experiment rather than a field the harness forgot.
	Scenario string `json:"scenario"`
	Tool     string `json:"tool"`
	// Dispat and Platform are the two halves of the version line the binary
	// printed. The platform is part of the measurement: a release runner
	// records linux_amd64 and a laptop does not, and a reading of one is not
	// a reading of the other.
	Dispat   string  `json:"dispat"`
	Platform string  `json:"platform"`
	Steps    []Step  `json:"steps"`
	Checks   []Check `json:"checks"`
	// Passed is the harness's own verdict, which gates the run only for the
	// tool the expectations are about. A compared tool's cell is a record:
	// `false` there describes that tool rather than a failure of the run.
	Passed bool `json:"passed"`
	// Final is the state the run ended in, from the last observation it took.
	Final State `json:"final"`
	// Recovery is what finishing the release took once the fault was gone.
	// Nil for a protocol that measures no catch-up, and for every record
	// written before the harness measured one.
	Recovery *Recovery `json:"recovery,omitempty"`
	// Timing and Plan are a timing cell's figures and the plan its tool's own
	// plan command printed. Nil in every other cell.
	Timing               *Timing           `json:"timing,omitempty"`
	Plan                 *Plan             `json:"plan,omitempty"`
	LLVM                 *LLVMBuild        `json:"llvm,omitempty"`
	LinuxKernel          *LinuxKernelBuild `json:"linuxKernel,omitempty"`
	Modes                *ModesResult      `json:"modes,omitempty"`
	ExecutionMeasurement json.RawMessage   `json:"executionMeasurement,omitempty"`
}

// Timing is one release's figures in the vocabulary of the dispat theorem
// (CCME SPEC.md §13.11), as the harness's lib/timing.py computes them from
// the fixture's own records of every build and upload.
type Timing struct {
	// Relation is what a consumer's build waits for in the precedence the
	// release is measured under, as the tool's configuration declares it:
	// `publish`, `build` or `none` (§19.2a).
	Relation string `json:"relation"`
	// ObservedRelation is the strongest relation every consumer build in the
	// records honoured. Empty where no consumer built.
	ObservedRelation string         `json:"observedRelation,omitempty"`
	ConsumerBuilds   ConsumerBuilds `json:"consumerBuilds"`
	// Violations is every edge of the declared precedence the records
	// contradict: a task that started before one it follows had ended.
	Violations      []Edge     `json:"violations"`
	PlanningSeconds float64    `json:"planningSeconds"`
	PlanBuilds      PlanBuilds `json:"planBuilds"`
	MakespanSeconds float64    `json:"makespanSeconds"`
	// IdleSeconds is the part of the makespan no task was running in.
	IdleSeconds float64 `json:"idleSeconds"`
	// Work is Wk, the summed duration of the release's builds and uploads.
	Work float64 `json:"work"`
	// CriticalPath is Lk, the duration of the longest precedence chain.
	CriticalPath float64 `json:"criticalPath"`
	// Parallelism is s as the release was seen to use it: the most tasks
	// running at one instant, not the theorem's count of slots.
	Parallelism int `json:"parallelism"`
	// Bound is max(Lk, Wk / s).
	Bound float64 `json:"bound"`
	// Ratio is the makespan over the bound.
	Ratio float64 `json:"ratio"`
	// CriticalChain names the tasks on the longest chain, the first first.
	CriticalChain []string `json:"criticalChain"`
	// ObservedCriticalPath and ObservedCriticalChain are Lk and its chain
	// under the observed relation, recorded only where that differs from the
	// declared one: the graph the tool ran, beside the graph it declared.
	ObservedCriticalPath  *float64   `json:"observedCriticalPath,omitempty"`
	ObservedCriticalChain []string   `json:"observedCriticalChain,omitempty"`
	Tasks                 TaskKinds  `json:"tasks"`
	TaskTimes             []TaskTime `json:"taskTimes"`
	// Untimed, Unknown and Straddling are what the records failed to cover:
	// shipped packages without a build or an accepted upload, packages
	// outside the graph, and records crossing the release's edge. A record
	// with any of them is refused.
	Untimed    []string `json:"untimed"`
	Unknown    []string `json:"unknown"`
	Straddling int      `json:"straddling"`
}

// ConsumerBuilds counts the provider-to-consumer pairs that both built, and
// how many of the consumer builds started after the provider's build and
// after its publication.
type ConsumerBuilds struct {
	Edges        int `json:"edges"`
	AfterBuild   int `json:"afterBuild"`
	AfterPublish int `json:"afterPublish"`
}

// Edge is one precedence edge, `core build` before `ui build`.
type Edge struct {
	Before string `json:"before"`
	After  string `json:"after"`
}

// PlanBuilds is the builds the plan command ran, inside its own duration.
type PlanBuilds struct {
	Count   int     `json:"count"`
	Seconds float64 `json:"seconds"`
}

// TaskKinds is the release's tasks by kind: the builds and the uploads that
// Wk is made of, and beside them the `npm publish` processes where the tool
// ran them, which are no part of Wk.
type TaskKinds struct {
	Build      TaskStats `json:"build"`
	Publish    TaskStats `json:"publish"`
	NPMPublish TaskStats `json:"npmPublish"`
}

// TaskStats is one kind's tasks: how many, their summed, median and longest
// durations, and how many were refused or exited non-zero.
type TaskStats struct {
	Count   int     `json:"count"`
	Seconds float64 `json:"seconds"`
	Median  float64 `json:"median"`
	Max     float64 `json:"max"`
	Failed  int     `json:"failed"`
}

// TaskTime is one task: its package, its kind, when it started after the
// release did, and how long it ran.
type TaskTime struct {
	Package string  `json:"package"`
	Task    string  `json:"task"`
	Start   float64 `json:"start"`
	Seconds float64 `json:"seconds"`
}

// Plan is what a tool's own plan command said it would release, and how that
// reads beside dispat's plan of the same scenario. The comparison is data:
// which packages and versions differ, never which tool is right.
type Plan struct {
	Packages []PlannedPackage `json:"packages"`
	// Told is what the tool read of the pending change: the commit subject,
	// or the pending changesets for changesets.
	Told string `json:"told"`
	// Reference is the dispat cell this plan was compared with. Empty for
	// dispat's own cell and where no dispat cell recorded a plan.
	Reference string `json:"reference,omitempty"`
	// Agrees is nil when there was nothing to compare with.
	Agrees      *bool            `json:"agrees,omitempty"`
	Differences []PlanDifference `json:"differences,omitempty"`
}

// PlannedPackage is one package of a plan at the version planned for it.
type PlannedPackage struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// PlanDifference is one package two plans disagree about. Either version is
// empty where that plan releases no version of the package.
type PlanDifference struct {
	Package   string `json:"package"`
	Version   string `json:"version"`
	Reference string `json:"reference"`
}

// Step is one step of a protocol and the code it exited with. The field names
// are the harness's own, so steps.jsonl decodes into this directly.
type Step struct {
	Name string `json:"step"`
	Exit int    `json:"exit"`
	// Kind is `release` for one of the tool's own release commands, `manual`
	// for anything done by hand, and `query` for a read-only question. Empty
	// in a record written before the harness typed its steps.
	Kind string `json:"kind,omitempty"`
	// Phase is `initial` for the run the fault was injected into and anything
	// done before the fault was removed, and `catch-up` for what finishing the
	// release took afterwards.
	Phase string `json:"phase,omitempty"`
}

// Recovery is a cell's catch-up phase in four numbers, as the harness's
// lib/recovery.jq counts them.
type Recovery struct {
	// Runs is the uninterrupted passes of the tool's own commands: a pass
	// starts at a release command and ends at a manual step or at a release
	// command that failed.
	Runs int `json:"runs"`
	// ReleaseCommands and ManualCommands count the catch-up's steps by kind.
	// A query is never counted.
	ReleaseCommands int `json:"releaseCommands"`
	ManualCommands  int `json:"manualCommands"`
	// Converged is whether the release ended settled: every package
	// consistent or at its baseline, the clone clean and level with its
	// origin, and the tool's own next plan empty.
	Converged bool `json:"converged"`
}

// Check is one expectation about the state, and whether it held.
type Check struct {
	Name string `json:"check"`
	OK   bool   `json:"ok"`
}

// State is one observation of the fixture: the clone, the origin and the
// registry joined into one answer per package.
type State struct {
	// Label is the point in the protocol the observation was taken at
	// (`after-recovery`), which is what makes a final state attributable.
	Label    string         `json:"label"`
	Packages []PackageState `json:"packages"`
}

// PackageState is one package's answer: what the registry serves, and how the
// three places a release writes agree about it.
type PackageState struct {
	Name string `json:"name"`
	// Registry is the version the registry serves, `absent`, or `error` when
	// the registry itself answered with one. The last is not a state of the
	// package and is deliberately distinguishable from the second.
	Registry string `json:"registry"`
	// State is the harness's vocabulary: consistent, orphan, unpushed,
	// dangling, unrecorded. `baseline` never reaches here, because a package
	// the run never touched is not part of what the run did.
	State string `json:"state"`
}

// Counts is the tally of one invocation, or of the whole run.
//
// Tests and Fuzz split the top-level functions by kind; Passed, Failed and
// Skipped tally the same set, so Passed+Failed+Skipped == Tests+Fuzz.
// Subtests are counted but kept apart: a suite reporting its subtests as
// "tests" inflates the number several-fold, which is exactly the kind of
// unearned claim this tool exists to stop.
type Counts struct {
	Packages int `json:"packages"`
	Tests    int `json:"tests"`
	Fuzz     int `json:"fuzz"`
	// Benchmarks counts the benchmark functions that ran in this invocation,
	// which is nought for every suite: benchmarks run in a pass of their own
	// and are measured rather than tallied. The field exists so that a suite
	// run with -bench cannot quietly report them as tests.
	Benchmarks int     `json:"benchmarks"`
	Subtests   int     `json:"subtests"`
	Passed     int     `json:"passed"`
	Failed     int     `json:"failed"`
	Skipped    int     `json:"skipped"`
	Elapsed    float64 `json:"elapsed"`
}

// add folds one invocation's tally into a running total.
func (c *Counts) add(o Counts) {
	c.Packages += o.Packages
	c.Tests += o.Tests
	c.Fuzz += o.Fuzz
	c.Benchmarks += o.Benchmarks
	c.Subtests += o.Subtests
	c.Passed += o.Passed
	c.Failed += o.Failed
	c.Skipped += o.Skipped
	c.Elapsed += o.Elapsed
}
