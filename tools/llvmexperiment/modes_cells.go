package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"regexp"
	"slices"
	"time"
)

// The mode cells hold every task for a fixed time instead of compiling, so the
// coordination terms the three distribution modes differ in stay visible
// rather than buried under a compiler.
const (
	modesExperimentName            = "modes"
	modesCellDirectoryPrefix       = "modes-"
	wideCellName                   = "wide"
	chainCellName                  = "chain"
	releaseCellName                = "release"
	narrowCellName                 = "narrow"
	skewCellName                   = "skew"
	longCellName                   = "long"
	ladderCellName                 = "ladder"
	chainsCellName                 = "chains"
	independentShape               = "independent"
	chainShape                     = "chain"
	ladderShape                    = "ladder"
	chainsShape                    = "chains"
	serialMode                     = "serial"
	localMode                      = "local"
	roundRobinMode                 = "round-robin"
	bestSplitMode                  = "best-split"
	wavesMode                      = "waves"
	skewTaskCount                  = 16
	skewLongTaskCount              = 2
	skewLongHoldMilliseconds       = 4000
	skewShortHoldMilliseconds      = 100
	longTaskCount                  = 8
	longBuildHoldMilliseconds      = 2000
	ladderLevelCount               = 5
	ladderWidthCount               = 2
	ladderBuildHoldMilliseconds    = 1000
	chainsBuildHoldMilliseconds    = 750
	chainsShortHoldMilliseconds    = 250
	wideTaskCount                  = 16
	wideBuildHoldMilliseconds      = 250
	chainTaskCount                 = 12
	chainBuildHoldMilliseconds     = 100
	releaseTaskCount               = 6
	releaseBuildHoldMilliseconds   = 100
	releasePublishHoldMilliseconds = 100
	releaseSignHoldMilliseconds    = 0
	narrowBudgetCount              = 3
	slotsPerExecutorCount          = 1
	defaultModesRepetitionsCount   = 3
	maximumModesRepetitionsCount   = 20
	defaultModesRunTimeout         = 2 * time.Minute
	defaultModesCellTimeout        = 30 * time.Minute
	defaultModesReturnEndpoint     = "https://127.0.0.1:18443"
	modesTrialIdentityPattern      = `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`
	unknownModesCellErrorFormat    = "mode cell %q is unknown; expected wide, chain, release, narrow, skew, long, ladder or chains"
	unknownModesToolErrorFormat    = "mode cell tool %q is unknown; expected dispat, nx, lerna, turbo or changesets"
	invalidModesModeErrorFormat    = "dispat distribution mode %q is invalid for a mode cell"
	invalidModesSettingsErrorText  = "mode cell arguments require no positional values, 1..20 repetitions, positive timeouts and a safe trial identity"
	changesetsModesReason          = "Changesets has no build task executor or distributed build mode"
	releaseComparisonModesReason   = "has no distributed release executor that gates consumer builds on a provider's publication; no local substitute was run"
	invalidModesRunnerErrorFormat  = "task runner %q is not one %s runs a mode cell's tasks with"
	// A runner is what starts each held task: the hold command as the task's
	// own command line (dispat's script through `sh -c`, Nx's run-commands
	// executor), or `npm run build`, `bun run build` or `pnpm run build` of the
	// package script that holds it.
	directRunner = "direct"
	npmRunner    = "npm"
	bunRunner    = "bun"
	pnpmRunner   = "pnpm"
)

// runnersByTool is every runner a tool can start a held task with, its own
// default first: the one its rows recorded before runners were recorded.
// Nx and Lerna run the direct hold through Nx's run-commands executor.
var runnersByTool = map[string][]string{
	dispatTool: {directRunner, npmRunner},
	nxTool:     {npmRunner, directRunner},
	lernaTool:  {npmRunner, directRunner},
	turboTool:  {npmRunner, bunRunner, pnpmRunner},
}

// dispatPackageScriptModes is, per cell, the dispat modes the campaign also
// runs through `npm run build`, the command line every comparison tool runs:
// compilation in every cell the tools share, and the other two modes in
// wide, the shortest cell with every mode's coordination.
var dispatPackageScriptModes = map[string][]string{
	wideCellName:   {compilationMode, interpretationMode, hybridMode},
	chainCellName:  {compilationMode},
	skewCellName:   {compilationMode},
	longCellName:   {compilationMode},
	ladderCellName: {compilationMode},
	chainsCellName: {compilationMode},
}

// cheapestStartModes is, per cell, the comparison modes the campaign also
// runs through each tool's cheapest start: the static splits that were each
// tool's fastest. The other splits of a cell lost by more than a second, more
// than the package manager's starts on their critical executor.
var cheapestStartModes = map[string][]string{
	wideCellName:   {manualSplitMode, localMode},
	chainCellName:  {serialMode, localMode},
	skewCellName:   {roundRobinMode, bestSplitMode, localMode},
	longCellName:   {manualSplitMode, localMode},
	ladderCellName: {wavesMode, localMode},
	chainsCellName: {bestSplitMode, localMode},
}

// cheapestRunners is the cheapest way each comparison tool supports to start
// the same hold: Nx's run-commands executor, and bun, the package manager
// Turborepo starts a script with fastest. Lerna runs its tasks through Nx, so
// its rows would repeat Nx's; it runs the direct hold by hand.
var cheapestRunners = map[string]string{nxTool: directRunner, turboTool: bunRunner}

// modesRow is one row of a cell: a mode and the runner its tasks start with.
type modesRow struct {
	Mode   string
	Runner string
}

// defaultRunnerOf is the runner a tool's rows used before runners were
// recorded: dispat's direct script, every comparison tool's `npm run build`.
func defaultRunnerOf(tool string) string {
	if tool == dispatTool {
		return directRunner
	}
	return npmRunner
}

// runnersFor is the runners a cell runs one mode with: the one requested, or
// the tool's default and, where the campaign compares it, the other one:
// dispat's package script where dispatPackageScriptModes names the mode, a
// comparison tool's cheapest start where cheapestStartModes does.
func runnersFor(cell modesCell, tool, mode, requested string) []string {
	if requested != "" {
		return []string{requested}
	}
	runners := []string{defaultRunnerOf(tool)}
	if tool == dispatTool && slices.Contains(dispatPackageScriptModes[cell.Name], mode) {
		runners = append(runners, npmRunner)
	}
	if cheapest, isCompared := cheapestRunners[tool]; isCompared && slices.Contains(cheapestStartModes[cell.Name], mode) {
		runners = append(runners, cheapest)
	}
	return runners
}

// modesRowsFor is every row of a cell, each mode's runners in turn.
func modesRowsFor(cell modesCell, tool string, modes []string, requested string) []modesRow {
	rows := []modesRow{}
	for _, mode := range modes {
		for _, runner := range runnersFor(cell, tool, mode, requested) {
			rows = append(rows, modesRow{Mode: mode, Runner: runner})
		}
	}
	return rows
}

// rowName names a row's evidence: the mode alone for the tool's default
// runner, so earlier evidence keeps its names, and the mode and runner
// otherwise.
func rowName(tool string, row modesRow) string {
	if row.Runner == defaultRunnerOf(tool) {
		return row.Mode
	}
	return row.Mode + "-" + row.Runner
}

// modesCell is one fixture of the mode campaign. Every number in it is
// recorded with the cell, so a reader never has to know the defaults.
type modesCell struct {
	Name                    string `json:"name"`
	Shape                   string `json:"shape"`
	TaskCount               int    `json:"tasks"`
	BuildHoldMilliseconds   int    `json:"buildHoldMilliseconds"`
	BuildHoldsMilliseconds  []int  `json:"buildHoldsMilliseconds,omitempty"`
	ChainLengths            []int  `json:"chainLengths,omitempty"`
	PublishHoldMilliseconds int    `json:"publishHoldMilliseconds"`
	SignHoldMilliseconds    int    `json:"signHoldMilliseconds"`
	IsRelease               bool   `json:"release"`
	IsPublishGated          bool   `json:"publishGated"`
	HasFirstOnlyStep        bool   `json:"firstOnly"`
	Budget                  int    `json:"budget"`
	ExecutorCount           int    `json:"executors"`
	SlotsPerExecutor        int    `json:"slotsPerExecutor"`
}

// describeModesCell is the catalogue. The narrow cell is the wide fixture
// with a root budget below its task count, the shape in which a distributed
// `dispat run` can stall today; the campaign lists it only once that is fixed.
func describeModesCell(name string) (modesCell, error) {
	base := modesCell{Name: name, ExecutorCount: executorCount, SlotsPerExecutor: slotsPerExecutorCount}
	switch name {
	case wideCellName:
		base.Shape, base.TaskCount, base.BuildHoldMilliseconds, base.Budget = independentShape, wideTaskCount, wideBuildHoldMilliseconds, wideTaskCount
	case narrowCellName:
		base.Shape, base.TaskCount, base.BuildHoldMilliseconds, base.Budget = independentShape, wideTaskCount, wideBuildHoldMilliseconds, narrowBudgetCount
	case chainCellName:
		base.Shape, base.TaskCount, base.BuildHoldMilliseconds, base.Budget = chainShape, chainTaskCount, chainBuildHoldMilliseconds, chainTaskCount
	case skewCellName:
		base.Shape, base.TaskCount, base.BuildHoldMilliseconds, base.Budget = independentShape, skewTaskCount, skewShortHoldMilliseconds, skewTaskCount
		base.BuildHoldsMilliseconds = skewHolds()
	case longCellName:
		base.Shape, base.TaskCount, base.BuildHoldMilliseconds, base.Budget = independentShape, longTaskCount, longBuildHoldMilliseconds, longTaskCount
	case ladderCellName:
		base.Shape, base.TaskCount, base.BuildHoldMilliseconds = ladderShape, ladderLevelCount*ladderWidthCount, ladderBuildHoldMilliseconds
		base.Budget = base.TaskCount
	case chainsCellName:
		base.Shape, base.BuildHoldMilliseconds = chainsShape, chainsBuildHoldMilliseconds
		base.ChainLengths, base.BuildHoldsMilliseconds = chainsLayout()
		base.TaskCount = len(base.BuildHoldsMilliseconds)
		base.Budget = base.TaskCount
	case releaseCellName:
		base.Shape, base.TaskCount, base.BuildHoldMilliseconds, base.Budget = chainShape, releaseTaskCount, releaseBuildHoldMilliseconds, releaseTaskCount
		base.PublishHoldMilliseconds, base.SignHoldMilliseconds = releasePublishHoldMilliseconds, releaseSignHoldMilliseconds
		base.IsRelease, base.IsPublishGated, base.HasFirstOnlyStep = true, true, true
	default:
		return modesCell{}, fmt.Errorf(unknownModesCellErrorFormat, name)
	}
	return base, nil
}

// skewHolds is the skew cell's durations: the first packages are long and the
// rest short, so a split by package order puts the long ones together while
// a split by turns or by known durations separates them.
func skewHolds() []int {
	holds := make([]int, skewTaskCount)
	for index := range holds {
		holds[index] = skewShortHoldMilliseconds
		if index < skewLongTaskCount {
			holds[index] = skewLongHoldMilliseconds
		}
	}
	return holds
}

// chainsLayout is the chains cell: dependency chains of 1, 2, 4 and 8 builds
// of 750 ms beside 4 independent builds of 250 ms, in that package order.
// Every chain head is ready at once, so the order in which executors take
// them decides the run: the 8-build chain started late costs its whole length
// after everything else has finished.
func chainsLayout() ([]int, []int) {
	lengths := []int{1, 2, 4, 8, 1, 1, 1, 1}
	holds := []int{}
	for unit, length := range lengths {
		hold := chainsBuildHoldMilliseconds
		if unit >= 4 {
			hold = chainsShortHoldMilliseconds
		}
		for range length {
			holds = append(holds, hold)
		}
	}
	return lengths, holds
}

// chainUnitsOf is the cell's packages grouped into what a static split must
// keep on one executor: a whole chain of the chains cell, one package in
// every other independent cell.
func chainUnitsOf(cell modesCell) [][]int {
	units := [][]int{}
	if cell.Shape != chainsShape {
		for index := range cell.TaskCount {
			units = append(units, []int{index})
		}
		return units
	}
	next := 0
	for _, length := range cell.ChainLengths {
		unit := []int{}
		for range length {
			unit = append(unit, next)
			next++
		}
		units = append(units, unit)
	}
	return units
}

// buildHoldOf is how long one package's build holds: the cell's per-package
// duration where it has them, its single duration otherwise.
func buildHoldOf(cell modesCell, index int) int {
	if index < len(cell.BuildHoldsMilliseconds) {
		return cell.BuildHoldsMilliseconds[index]
	}
	return cell.BuildHoldMilliseconds
}

// isDependentShape reports whether a cell's packages depend on one another.
func isDependentShape(cell modesCell) bool {
	return cell.Shape == chainShape || cell.Shape == ladderShape || cell.Shape == chainsShape
}

// modesFor is the modes one tool runs in a cell, or the reason it runs none.
// Nx, Lerna and Turborepo have no distributed executor of their own, so their
// nearest honest equivalent is the harness's split of independent tasks over
// the two executors, or one executor in dependency order where the graph is a
// chain.
// Every tool that runs a cell also runs it locally: one machine, the tool's
// own scheduler, as many task slots as the two executors have together. That
// is the baseline a distributed run has to beat to be worth its coordination.
func modesFor(cell modesCell, tool, requested string) ([]string, string) {
	switch tool {
	case dispatTool:
		if requested != "" {
			return []string{requested}, ""
		}
		return []string{compilationMode, interpretationMode, hybridMode, localMode}, ""
	case changesetsTool:
		return nil, changesetsModesReason
	}
	if cell.IsRelease {
		return nil, tool + " " + releaseComparisonModesReason
	}
	switch {
	case cell.Shape == chainsShape:
		return []string{manualSplitMode, roundRobinMode, bestSplitMode, wavesMode, localMode}, ""
	case cell.Shape == ladderShape:
		return []string{wavesMode, serialMode, localMode}, ""
	case cell.Shape == chainShape:
		return []string{serialMode, localMode}, ""
	case len(cell.BuildHoldsMilliseconds) > 0:
		return []string{manualSplitMode, roundRobinMode, bestSplitMode, localMode}, ""
	}
	return []string{manualSplitMode, localMode}, ""
}

// countLocalSlots is the task capacity of a local run: the executors' slots
// together, and never more than the root budget allows a distributed run.
func countLocalSlots(cell modesCell) int {
	return min(cell.Budget, cell.ExecutorCount*cell.SlotsPerExecutor)
}

type modesOptions struct {
	Cell           modesCell
	Tool           string
	Mode           string
	Runner         string
	Repetitions    int
	Artifacts      string
	Tools          string
	Work           string
	Timeout        time.Duration
	RunTimeout     time.Duration
	ReturnEndpoint string
	TrialID        string
	Output         string
}

func parseModesOptions(args []string) (modesOptions, error) {
	var settings modesOptions
	var cellName string
	flags := flag.NewFlagSet("llvmexperiment modes", flag.ContinueOnError)
	flags.StringVar(&cellName, "cell", wideCellName, "wide, chain, release, narrow, skew, long, ladder or chains")
	flags.StringVar(&settings.Tool, "tool", dispatTool, "dispat, nx, lerna, turbo or changesets")
	flags.StringVar(&settings.Mode, "mode", "", "one dispat distribution mode, or local; all four when omitted")
	flags.StringVar(&settings.Runner, "runner", "", "one task runner the tool supports (direct, npm, bun, pnpm); the campaign's when omitted")
	flags.IntVar(&settings.Repetitions, "repetitions", defaultModesRepetitionsCount, "timed repetitions of every mode")
	flags.StringVar(&settings.Artifacts, "artifacts", defaultArtifactsPath, "campaign artifacts directory")
	flags.StringVar(&settings.Tools, "tools", defaultToolsPath, "installed pinned competitor node_modules directory")
	flags.StringVar(&settings.Work, "work", os.TempDir(), "parent for a fresh disposable workspace")
	flags.DurationVar(&settings.Timeout, "timeout", defaultModesCellTimeout, "maximum elapsed time for the whole cell")
	flags.DurationVar(&settings.RunTimeout, "run-timeout", defaultModesRunTimeout, "maximum elapsed time for one repetition")
	flags.StringVar(&settings.ReturnEndpoint, "return-endpoint", defaultModesReturnEndpoint, "the coordinator's HTTPS return endpoint")
	flags.StringVar(&settings.TrialID, "trial-id", "", "unique trial identity; generated when omitted")
	if err := flags.Parse(args); err != nil {
		return settings, err
	}
	if flags.NArg() != 0 || settings.Repetitions < 1 || settings.Repetitions > maximumModesRepetitionsCount ||
		settings.Timeout <= 0 || settings.RunTimeout <= 0 ||
		settings.TrialID != "" && !regexp.MustCompile(modesTrialIdentityPattern).MatchString(settings.TrialID) {
		return settings, errors.New(invalidModesSettingsErrorText)
	}
	cell, err := describeModesCell(cellName)
	if err != nil {
		return settings, err
	}
	settings.Cell = cell
	switch settings.Tool {
	case dispatTool, nxTool, lernaTool, turboTool, changesetsTool:
	default:
		return settings, fmt.Errorf(unknownModesToolErrorFormat, settings.Tool)
	}
	if settings.Mode != "" && (settings.Tool != dispatTool || !isDispatMode(settings.Mode)) {
		return settings, fmt.Errorf(invalidModesModeErrorFormat, settings.Mode)
	}
	if settings.Runner != "" && (!slices.Contains(runnersByTool[settings.Tool], settings.Runner) ||
		settings.Cell.IsRelease && settings.Runner != defaultRunnerOf(settings.Tool)) {
		return settings, fmt.Errorf(invalidModesRunnerErrorFormat, settings.Runner, settings.Tool)
	}
	return settings, nil
}

func isDispatMode(mode string) bool {
	return mode == compilationMode || mode == interpretationMode || mode == hybridMode || mode == localMode
}

// rotatedModes starts each repetition one row later, so no row always runs
// first on a cold host or last on a warm one.
func rotatedModes[Row any](rows []Row, repetition int) []Row {
	offset := (repetition - 1) % len(rows)
	return append(append([]Row{}, rows[offset:]...), rows[:offset]...)
}
