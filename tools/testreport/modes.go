package main

// The mode cells' half of the experiments: the records tools/llvmexperiment
// writes for a held-task fixture under each of dispat's distribution modes,
// held to what a measurement could have produced, and rendered. Every
// summary is recomputed from the repetitions it claims to summarize, and a
// failed or timed-out repetition never carries a duration.

import (
	"bufio"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const (
	modesExperimentName    = "modes"
	modesCompletedStatus   = "completed"
	modesFailedStatus      = "failed"
	modesTimeoutStatus     = "timeout"
	modesUnsupportedStatus = "unsupported"
	modesCoordinatorRole   = "coordinator"
	modesExecutorCount     = 2
	modesSpreadTolerance   = 1e-6
	modesMedianHalves      = 2
	modesNotMeasuredText   = "not measured"
	modesNotApplicableText = "n/a"
	modesSecondsFormat     = "%.3fs"
	modesCountFormat       = "%.0f"
	modesRatioFormat       = "%.1f"
	modesProposalFormat    = "%.2f"
	modesUnmeasuredColumns = 11
	modesMarkdownHeader    = "\n| mode cell | tool | mode | each task runs as | source and outputs | completed / trials | window, median [min–max] | first build start, each repetition | executors ready | hand-off per hop | Git processes per task, coordinator / executors | refs created | plans, coordinator / executors | preparation events signed | proposals per accepted claim | effect command bytes executors receive | first-node interpreted tasks | outcome |"
	modesMarkdownRule      = "|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|"
	modesRepetitionFormat  = "r%d %.3fs"
	modesRepetitionFailed  = "r%d %s"
	modesDirectRunner      = "direct"
	modesNpmRunner         = "npm"
	modesBunRunner         = "bun"
	modesPnpmRunner        = "pnpm"
	modesDispatTool        = "dispat"
	modesTurboTool         = "turbo"
	modesLocalMode         = "local"
	// A row's delivery is how its source reached the executors and their
	// outputs the first checkout; reading C is the remote-cache rows and
	// dispat's distributed rows.
	modesHarnessDelivery     = "harness"
	modesRemoteCacheDelivery = "remote-cache"
	modesMailboxDelivery     = "mailbox"
	modesNoDelivery          = "none"
)

var modesCells = map[string]bool{"wide": true, "chain": true, "release": true, "narrow": true, "skew": true, "long": true, "ladder": true, "chains": true}

var modesByTool = map[string][]string{
	"dispat": {"compilation", "interpretation", "hybrid", "local"},
	"nx":     {"manual-split", "round-robin", "best-split", "waves", "serial", "local"},
	"lerna":  {"manual-split", "round-robin", "best-split", "waves", "serial", "local"},
	"turbo":  {"manual-split", "round-robin", "best-split", "waves", "serial", "local"},
}

// modesRunnersByTool is every runner a tool's held tasks can start with, its
// default first: the one a record that names no runner used.
var modesRunnersByTool = map[string][]string{
	"dispat": {modesDirectRunner, modesNpmRunner},
	"nx":     {modesNpmRunner, modesDirectRunner},
	"lerna":  {modesNpmRunner, modesDirectRunner},
	"turbo":  {modesNpmRunner, modesBunRunner, modesPnpmRunner},
}

// ModesResult is one mode cell: one fixture, one tool, every mode that tool
// ran, every repetition of each.
type ModesResult struct {
	Cell               ModesCell         `json:"cell"`
	Status             string            `json:"status"`
	Reason             string            `json:"reason,omitempty"`
	RepetitionsPlanned int               `json:"repetitionsPlanned"`
	RunTimeoutSeconds  float64           `json:"runTimeoutSeconds"`
	Window             string            `json:"window"`
	Clock              string            `json:"clock"`
	Modes              []ModeRecord      `json:"modes"`
	ToolVersions       map[string]string `json:"toolVersions,omitempty"`
	BinaryID           string            `json:"binaryId,omitempty"`
	BinarySHA256       string            `json:"binarySha256,omitempty"`
}

// ModesCell is the fixture as the harness recorded it.
type ModesCell struct {
	Name                    string `json:"name"`
	Shape                   string `json:"shape"`
	TaskCount               int    `json:"tasks"`
	BuildHoldMilliseconds   int    `json:"buildHoldMilliseconds"`
	PublishHoldMilliseconds int    `json:"publishHoldMilliseconds"`
	SignHoldMilliseconds    int    `json:"signHoldMilliseconds"`
	IsRelease               bool   `json:"release"`
	IsPublishGated          bool   `json:"publishGated"`
	HasFirstOnlyStep        bool   `json:"firstOnly"`
	Budget                  int    `json:"budget"`
	ExecutorCount           int    `json:"executors"`
	SlotsPerExecutor        int    `json:"slotsPerExecutor"`
}

// ModeRecord is one mode's repetitions and their summary.
type ModeRecord struct {
	Mode     string    `json:"mode"`
	Runner   string    `json:"runner,omitempty"`
	Delivery string    `json:"delivery,omitempty"`
	Runs     []ModeRun `json:"runs"`
	// Evidence is the untimed repetitions run at debug level with Git
	// tracing after the timed ones; the counted columns are read from them
	// and no time figure is. Older records have none.
	Evidence []ModeRun   `json:"evidence,omitempty"`
	Summary  ModeSummary `json:"summary"`
}

// ModeRun is one repetition. Durations exist only on a completed one.
type ModeRun struct {
	Repetition            int         `json:"repetition"`
	Status                string      `json:"status"`
	Reason                string      `json:"reason,omitempty"`
	Exit                  int         `json:"exit"`
	Evidence              string      `json:"evidence"`
	WallSeconds           *float64    `json:"wallSeconds,omitempty"`
	FirstTaskStartSeconds *float64    `json:"firstTaskStartSeconds,omitempty"`
	ExecutorsReadySeconds *float64    `json:"executorsReadySeconds,omitempty"`
	ExecutorsReadyReason  string      `json:"executorsReadyReason,omitempty"`
	ClockReason           string      `json:"clockReason,omitempty"`
	HopSeconds            []float64   `json:"hopSeconds,omitempty"`
	OrderViolations       []string    `json:"orderViolations,omitempty"`
	PlanDigest            string      `json:"planDigest,omitempty"`
	Counts                *ModeCounts `json:"counts,omitempty"`
	Tasks                 []ModeTask  `json:"tasks"`
}

// ModeCounts are the columns that count work rather than time.
type ModeCounts struct {
	GitProcesses            map[string]int     `json:"gitProcesses"`
	GitProcessesPerTask     map[string]float64 `json:"gitProcessesPerTask"`
	RefsCreated             map[string]int     `json:"refsCreated"`
	PlansComputed           map[string]int     `json:"plansComputed"`
	PreparationEvents       *int               `json:"preparationEvents,omitempty"`
	ClaimsAccepted          *int               `json:"claimsAccepted,omitempty"`
	ClaimsRefusedRecorded   *int               `json:"claimsRefusedRecorded,omitempty"`
	ClaimProposals          *int               `json:"claimProposals,omitempty"`
	ContinuationProposals   *int               `json:"continuationProposals,omitempty"`
	ProposalsPerClaim       *float64           `json:"proposalsPerAcceptedClaim,omitempty"`
	EffectCommandBytes      *int               `json:"effectCommandBytes,omitempty"`
	ExecutorOwnedTasks      *int               `json:"executorOwnedTasks,omitempty"`
	InterpretedSegmentTasks *int               `json:"interpretedSegmentTasks,omitempty"`
	CarrierReason           string             `json:"carrierReason,omitempty"`
}

// ModeTask is one held task, its times after the window opened.
type ModeTask struct {
	Package      string  `json:"package"`
	Kind         string  `json:"kind"`
	Node         string  `json:"node"`
	StartSeconds float64 `json:"startSeconds"`
	EndSeconds   float64 `json:"endSeconds"`
}

// ModeSummary is every figure's median and range over the completed
// repetitions, with the count of those excluded.
type ModeSummary struct {
	Samples                 int     `json:"samples"`
	Excluded                int     `json:"excluded"`
	WallSeconds             *Spread `json:"wallSeconds,omitempty"`
	FirstTaskStartSeconds   *Spread `json:"firstTaskStartSeconds,omitempty"`
	ExecutorsReadySeconds   *Spread `json:"executorsReadySeconds,omitempty"`
	HopSeconds              *Spread `json:"hopSeconds,omitempty"`
	CoordinatorGitPerTask   *Spread `json:"coordinatorGitPerTask,omitempty"`
	ExecutorGitPerTask      *Spread `json:"executorGitPerTask,omitempty"`
	RefsCreated             *Spread `json:"refsCreated,omitempty"`
	CoordinatorPlans        *Spread `json:"coordinatorPlans,omitempty"`
	ExecutorPlans           *Spread `json:"executorPlans,omitempty"`
	EffectCommandBytes      *Spread `json:"effectCommandBytes,omitempty"`
	InterpretedSegmentTasks *Spread `json:"interpretedSegmentTasks,omitempty"`
	PreparationEvents       *Spread `json:"preparationEvents,omitempty"`
	ProposalsPerClaim       *Spread `json:"proposalsPerAcceptedClaim,omitempty"`
}

// Spread is a median with its range and sample count.
type Spread struct {
	Median  float64 `json:"median"`
	Min     float64 `json:"min"`
	Max     float64 `json:"max"`
	Samples int     `json:"samples"`
}

func newSpread(values []float64) *Spread {
	if len(values) == 0 {
		return nil
	}
	sorted := slices.Clone(values)
	sort.Float64s(sorted)
	middle := len(sorted) / modesMedianHalves
	median := sorted[middle]
	if len(sorted)%modesMedianHalves == 0 {
		median = (sorted[middle-1] + sorted[middle]) / modesMedianHalves
	}
	return &Spread{Median: median, Min: sorted[0], Max: sorted[len(sorted)-1], Samples: len(sorted)}
}

// validateModes refuses a mode cell no measurement could have produced.
func validateModes(result *ModesResult, tool string, isPassed bool) error {
	if result == nil {
		return nil
	}
	if !modesCells[result.Cell.Name] || result.Cell.TaskCount < 1 || result.Cell.ExecutorCount != modesExecutorCount || result.Cell.Budget < 1 {
		return fmt.Errorf("mode cell %q has no recognised fixture", result.Cell.Name)
	}
	if result.RepetitionsPlanned < 1 {
		return fmt.Errorf("mode cell %s planned %d repetitions", result.Cell.Name, result.RepetitionsPlanned)
	}
	switch result.Status {
	case modesUnsupportedStatus:
		if result.Reason == "" || len(result.Modes) > 0 || isPassed {
			return errors.New("an unsupported mode cell must explain itself, run no mode and not pass")
		}
		return nil
	case modesCompletedStatus, modesFailedStatus:
	default:
		return fmt.Errorf("mode cell status %q is invalid", result.Status)
	}
	if isPassed != (result.Status == modesCompletedStatus) {
		return errors.New("mode cell completion contradicts its verdict")
	}
	if result.Status == modesFailedStatus && result.Reason == "" {
		return errors.New("a failed mode cell must say what failed")
	}
	if len(result.Modes) == 0 {
		return errors.New("a measured mode cell recorded no mode")
	}
	var problems []error
	rows := map[string]bool{}
	for _, mode := range result.Modes {
		if !slices.Contains(modesByTool[tool], mode.Mode) {
			problems = append(problems, fmt.Errorf("%s does not run in mode %q", tool, mode.Mode))
			continue
		}
		runner := runnerOf(tool, mode)
		if !slices.Contains(modesRunnersByTool[tool], runner) {
			problems = append(problems, fmt.Errorf("%s does not start a task with runner %q", tool, mode.Runner))
			continue
		}
		delivery := deliveryOf(tool, mode)
		if !isDeliveryOf(tool, mode.Mode, delivery) {
			problems = append(problems, fmt.Errorf("%s does not deliver mode %s through %q", tool, mode.Mode, mode.Delivery))
			continue
		}
		if rows[mode.Mode+" "+runner+" "+delivery] {
			problems = append(problems, fmt.Errorf("mode %s with runner %s and delivery %s is recorded twice", mode.Mode, runner, delivery))
		}
		rows[mode.Mode+" "+runner+" "+delivery] = true
		name := mode.Mode
		if runner != modesRunnersByTool[tool][0] {
			name += " " + runner
		}
		if delivery == modesRemoteCacheDelivery {
			name += " " + delivery
		}
		problems = append(problems, prefixProblems("mode "+name, validateModeRecord(result, mode)))
	}
	return errors.Join(problems...)
}

func validateModeRecord(result *ModesResult, mode ModeRecord) error {
	repetitions := map[int]bool{}
	var problems []error
	for _, run := range mode.Runs {
		if run.Repetition < 1 || run.Repetition > result.RepetitionsPlanned || repetitions[run.Repetition] {
			problems = append(problems, fmt.Errorf("repetition %d is outside 1..%d or repeated", run.Repetition, result.RepetitionsPlanned))
		}
		repetitions[run.Repetition] = true
		problems = append(problems, prefixProblems(fmt.Sprintf("repetition %d", run.Repetition), validateModeRun(result.Cell, run)))
	}
	evidence := map[int]bool{}
	for _, run := range mode.Evidence {
		if run.Repetition < 1 || evidence[run.Repetition] {
			problems = append(problems, fmt.Errorf("evidence repetition %d is below 1 or repeated", run.Repetition))
		}
		evidence[run.Repetition] = true
		problems = append(problems, prefixProblems(fmt.Sprintf("evidence repetition %d", run.Repetition), validateModeRun(result.Cell, run)))
	}
	return errors.Join(append(problems, validateModeSummary(mode))...)
}

func validateModeRun(cell ModesCell, run ModeRun) error {
	switch run.Status {
	case modesCompletedStatus:
		if run.WallSeconds == nil || !isPositiveBuildDuration(*run.WallSeconds) {
			return errors.New("a completed repetition has no finite positive window")
		}
		for _, offset := range []*float64{run.FirstTaskStartSeconds, run.ExecutorsReadySeconds} {
			if offset != nil && (*offset < 0 || *offset > *run.WallSeconds || math.IsNaN(*offset)) {
				return fmt.Errorf("an offset of %v lies outside the window of %v", *offset, *run.WallSeconds)
			}
		}
		if len(run.Tasks) != cell.TaskCount*taskKindsOf(cell) {
			return fmt.Errorf("a completed repetition recorded %d tasks of %d", len(run.Tasks), cell.TaskCount*taskKindsOf(cell))
		}
	case modesFailedStatus, modesTimeoutStatus:
		if run.Reason == "" || run.WallSeconds != nil || run.FirstTaskStartSeconds != nil || run.ExecutorsReadySeconds != nil {
			return errors.New("a failed repetition must explain itself and carry no duration")
		}
	default:
		return fmt.Errorf("repetition status %q is invalid", run.Status)
	}
	for _, hop := range run.HopSeconds {
		if math.IsNaN(hop) || math.IsInf(hop, 0) {
			return errors.New("a hop is not finite")
		}
	}
	return validateModeCounts(run.Counts)
}

func taskKindsOf(cell ModesCell) int {
	if !cell.IsRelease {
		return 1
	}
	if cell.HasFirstOnlyStep {
		return 3
	}
	return 2
}

func validateModeCounts(counts *ModeCounts) error {
	if counts == nil {
		return nil
	}
	for _, values := range []map[string]int{counts.GitProcesses, counts.RefsCreated, counts.PlansComputed} {
		for name, value := range values {
			if value < 0 {
				return fmt.Errorf("count %s is negative", name)
			}
		}
	}
	if counts.ProposalsPerClaim != nil && (math.IsNaN(*counts.ProposalsPerClaim) || *counts.ProposalsPerClaim < 1) {
		return fmt.Errorf("fewer than one proposal per accepted claim: %v (%s proposals decided, %s of them continuations, over %s accepted claims)",
			*counts.ProposalsPerClaim, countText(counts.ClaimProposals), countText(counts.ContinuationProposals), countText(counts.ClaimsAccepted))
	}
	for _, value := range []*int{counts.EffectCommandBytes, counts.ExecutorOwnedTasks, counts.InterpretedSegmentTasks,
		counts.PreparationEvents, counts.ClaimsAccepted, counts.ClaimsRefusedRecorded, counts.ClaimProposals, counts.ContinuationProposals} {
		if value != nil && *value < 0 {
			return errors.New("a carrier count is negative")
		}
	}
	return nil
}

// countText is a count for an error message, which names a missing one.
func countText(value *int) string {
	if value == nil {
		return modesNotMeasuredText
	}
	return strconv.Itoa(*value)
}

// validateModeSummary recomputes the summary's sample counts and its window
// spread from the repetitions, so a summary can never describe trials that
// are not in the record. A completed repetition without a window is refused as
// itself, and leaves no spread to compare.
func validateModeSummary(mode ModeRecord) error {
	samples, excluded := 0, 0
	walls := []float64{}
	for _, run := range mode.Runs {
		if run.Status != modesCompletedStatus {
			excluded++
			continue
		}
		if run.WallSeconds == nil {
			return nil
		}
		samples++
		walls = append(walls, *run.WallSeconds)
	}
	if mode.Summary.Samples != samples || mode.Summary.Excluded != excluded {
		return fmt.Errorf("summary counts %d samples and %d excluded, the runs %d and %d", mode.Summary.Samples, mode.Summary.Excluded, samples, excluded)
	}
	expected := newSpread(walls)
	if !isSameSpread(expected, mode.Summary.WallSeconds) {
		return errors.New("summary window spread is not the completed repetitions'")
	}
	return nil
}

func isSameSpread(expected, actual *Spread) bool {
	if expected == nil || actual == nil {
		return expected == actual
	}
	return expected.Samples == actual.Samples && math.Abs(expected.Median-actual.Median) < modesSpreadTolerance &&
		math.Abs(expected.Min-actual.Min) < modesSpreadTolerance && math.Abs(expected.Max-actual.Max) < modesSpreadTolerance
}

func spreadSeconds(value *Spread) string {
	if value == nil {
		return modesNotMeasuredText
	}
	if value.Samples == 1 {
		return fmt.Sprintf(modesSecondsFormat+" (n=1)", value.Median)
	}
	return fmt.Sprintf(modesSecondsFormat+" [%.3f–%.3f] (n=%d)", value.Median, value.Min, value.Max, value.Samples)
}

func spreadCount(value *Spread, format string) string {
	if value == nil {
		return modesNotMeasuredText
	}
	if value.Min == value.Max {
		return fmt.Sprintf(format, value.Median)
	}
	return fmt.Sprintf(format+" [%s–%s]", value.Median, fmt.Sprintf(format, value.Min), fmt.Sprintf(format, value.Max))
}

// effectBytesOf is n/a in a sweep, which has no task that only the first
// node runs, rather than a zero that would read as hybrid's.
func effectBytesOf(result *ModesResult, summary ModeSummary) string {
	if !result.Cell.IsRelease {
		return modesNotApplicableText
	}
	return spreadCount(summary.EffectCommandBytes, modesCountFormat)
}

func interpretedOf(result *ModesResult, summary ModeSummary) string {
	if !result.Cell.IsRelease {
		return modesNotApplicableText
	}
	return spreadCount(summary.InterpretedSegmentTasks, modesCountFormat)
}

func hopsOf(result *ModesResult, summary ModeSummary) string {
	if result.Cell.Shape != "chain" && result.Cell.Shape != "ladder" && result.Cell.Shape != "chains" {
		return modesNotApplicableText
	}
	return spreadSeconds(summary.HopSeconds)
}

func pairOf(left, right *Spread, format string) string {
	return spreadCount(left, format) + " / " + spreadCount(right, format)
}

func modesOutcome(result *ModesResult) string {
	if result.Reason != "" {
		return result.Status + ": " + result.Reason
	}
	return result.Status
}

func trialsOf(result *ModesResult, mode ModeRecord) string {
	return fmt.Sprintf("%d / %d", mode.Summary.Samples, result.RepetitionsPlanned)
}

// writeModesMarkdown renders one row per cell, tool and mode, and one row
// for a cell that ran no mode.
func writeModesMarkdown(out *bufio.Writer, campaign Experiments) {
	printed := false
	for _, cell := range campaign.Cells {
		result := cell.Modes
		if result == nil {
			continue
		}
		if !printed {
			fmt.Fprintln(out, modesMarkdownHeader)
			fmt.Fprintln(out, modesMarkdownRule)
			printed = true
		}
		if len(result.Modes) == 0 {
			fmt.Fprintf(out, "| %s | %s | none | "+modesNotMeasuredText+" | "+modesNotMeasuredText+" | 0 / 0 |%s %s |\n", escapePipes(result.Cell.Name), escapePipes(cell.Tool),
				strings.Repeat(" "+modesNotMeasuredText+" |", modesUnmeasuredColumns), escapePipes(modesOutcome(result)))
			continue
		}
		for _, mode := range result.Modes {
			summary := mode.Summary
			fmt.Fprintf(out, "| %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s |\n",
				escapePipes(result.Cell.Name), escapePipes(cell.Tool), escapePipes(modeLabel(mode.Mode)),
				escapePipes(runnerLabel(cell.Tool, runnerOf(cell.Tool, mode), deliveryOf(cell.Tool, mode))),
				escapePipes(deliveryLabel(cell.Tool, deliveryOf(cell.Tool, mode), result.Cell.IsRelease)), trialsOf(result, mode),
				spreadSeconds(summary.WallSeconds), firstStartsOf(mode), spreadSeconds(summary.ExecutorsReadySeconds),
				hopsOf(result, summary), pairOf(summary.CoordinatorGitPerTask, summary.ExecutorGitPerTask, modesRatioFormat),
				spreadCount(summary.RefsCreated, modesCountFormat), pairOf(summary.CoordinatorPlans, summary.ExecutorPlans, modesCountFormat),
				spreadCount(summary.PreparationEvents, modesCountFormat), spreadCount(summary.ProposalsPerClaim, modesProposalFormat),
				effectBytesOf(result, summary), interpretedOf(result, summary), escapePipes(modesOutcome(result)))
		}
	}
}

// firstStartsOf lists every repetition's first build start rather than only
// a median: the start depends on queueing in the engine that can put it at
// either of two distant values, and a median of three hides which one each
// run drew.
func firstStartsOf(mode ModeRecord) string {
	if len(mode.Runs) == 0 {
		return modesNotMeasuredText
	}
	runs := slices.Clone(mode.Runs)
	sort.Slice(runs, func(i, j int) bool { return runs[i].Repetition < runs[j].Repetition })
	entries := []string{}
	for _, run := range runs {
		if run.FirstTaskStartSeconds == nil {
			entries = append(entries, fmt.Sprintf(modesRepetitionFailed, run.Repetition, modesNotMeasuredText))
			continue
		}
		entries = append(entries, fmt.Sprintf(modesRepetitionFormat, run.Repetition, *run.FirstTaskStartSeconds))
	}
	return strings.Join(entries, ", ")
}

func writeModesPlain(out *bufio.Writer, cell Cell) {
	result := cell.Modes
	fmt.Fprintf(out, "  mode cell %s: %s\n", result.Cell.Name, modesOutcome(result))
	for _, mode := range result.Modes {
		fmt.Fprintf(out, "  %s, each task through %s, source and outputs %s: %s trials, window %s, first build %s, executors ready %s\n", modeLabel(mode.Mode),
			runnerLabel(cell.Tool, runnerOf(cell.Tool, mode), deliveryOf(cell.Tool, mode)), deliveryLabel(cell.Tool, deliveryOf(cell.Tool, mode), result.Cell.IsRelease),
			trialsOf(result, mode), spreadSeconds(mode.Summary.WallSeconds), firstStartsOf(mode), spreadSeconds(mode.Summary.ExecutorsReadySeconds))
	}
}

// modeLabel says what a comparison mode is, so the harness's own assignment
// is never read as a scheduler competing with dispat's.
func modeLabel(mode string) string {
	switch mode {
	case "manual-split":
		return "manual-split (the harness's fixed assignment: no scheduling, transport or verification; a lower bound for this graph)"
	case "serial":
		return "serial (one executor in dependency order: no scheduling, transport or verification)"
	case "round-robin":
		return "round-robin (the harness deals packages to the executors in turn: no scheduling, transport or verification)"
	case "best-split":
		return "best-split (the harness splits by the known durations, longest first: the best static split, no scheduling, transport or verification)"
	case "waves":
		return "waves (the harness runs one level at a time, one package per executor, and waits for every executor between levels)"
	case "local":
		return "local (one machine, the tool's own scheduler, the executors' two slots together: no distribution)"
	}
	return mode
}

// runnerOf is the runner a mode record's tasks started with: the one it
// names, or the tool's default for a record written before runners were
// recorded.
func runnerOf(tool string, mode ModeRecord) string {
	if mode.Runner != "" {
		return mode.Runner
	}
	if runners := modesRunnersByTool[tool]; len(runners) > 0 {
		return runners[0]
	}
	return ""
}

// deliveryOf is how a mode record's source and outputs were delivered: the
// one it names, or for a record written before deliveries were recorded the
// one its tool and mode had then: none locally, dispat's mailbox, and the
// harness's copy for a comparison split.
func deliveryOf(tool string, mode ModeRecord) string {
	switch {
	case mode.Delivery != "":
		return mode.Delivery
	case mode.Mode == modesLocalMode:
		return modesNoDelivery
	case tool == modesDispatTool:
		return modesMailboxDelivery
	}
	return modesHarnessDelivery
}

// isDeliveryOf reports whether a tool can have delivered a mode so: the way
// it always did, or for a comparison split through the tool's remote cache.
func isDeliveryOf(tool, mode, delivery string) bool {
	if delivery == deliveryOf(tool, ModeRecord{Mode: mode}) {
		return true
	}
	return delivery == modesRemoteCacheDelivery && tool != modesDispatTool && mode != modesLocalMode
}

// deliveryLabel says how a row's source reached its executors and their
// outputs the first checkout, and names reading C, where every tool delivers
// both inside the window by its own documented means. The release compares
// no tool and its outputs are publications, so its mailbox rows name no
// reading.
func deliveryLabel(tool, delivery string, isRelease bool) string {
	if isRelease && delivery == modesMailboxDelivery {
		return "dispat's mailbox inside the window"
	}
	switch delivery {
	case modesHarnessDelivery:
		return "the harness: executors cloned before the window, outputs copied to the first checkout after it"
	case modesRemoteCacheDelivery:
		cache := "Nx's"
		if tool == modesTurboTool {
			cache = "Turborepo's"
		}
		return "each executor clones inside the window; outputs through " + cache + " remote cache, restored by a run on the first checkout (C)"
	case modesMailboxDelivery:
		return "dispat's mailbox inside the window; every output returned to the first node and verified (C)"
	case modesNoDelivery:
		return "one checkout: nothing to deliver"
	}
	return delivery
}

// runnerLabel says what starts each held task and which reading of the
// comparison the row belongs to: (A) every tool starts the task with the
// same command line, npm run build; (B) each tool starts the same hold the
// cheapest way it supports. pnpm belongs to neither: bun starts faster. A
// remote-cache row belongs to reading C whatever its runner, which its
// delivery says, so its runner is named without a reading.
func runnerLabel(tool, runner, delivery string) string {
	if delivery == modesRemoteCacheDelivery {
		return plainRunnerLabel(tool, runner)
	}
	switch runner {
	case modesNpmRunner:
		return "npm run build (A: the same command line for every tool)"
	case modesBunRunner:
		return "bun run build (B: Turborepo's cheapest start)"
	case modesPnpmRunner:
		return "pnpm run build"
	case modesDirectRunner:
		if tool == modesDispatTool {
			return "the hold command, through sh -c (B: dispat's cheapest start)"
		}
		return "the hold command, through Nx's nx:run-commands (B: the tool's cheapest start)"
	}
	return runner
}

// plainRunnerLabel is what starts each held task, without a reading.
func plainRunnerLabel(tool, runner string) string {
	switch runner {
	case modesNpmRunner, modesBunRunner, modesPnpmRunner:
		return runner + " run build"
	case modesDirectRunner:
		if tool == modesDispatTool {
			return "the hold command, through sh -c"
		}
		return "the hold command, through Nx's nx:run-commands"
	}
	return runner
}
