package main

// The release experiments' half: reading what tests/experiments left in an
// artifacts folder, and rendering it.
//
// The harness writes two files per cell that anyone else has a use for.
// verdict.json is what the run decided: the protocol's steps with their exit
// codes, the expectations with whether they held, and the one boolean the
// exit code came from. observations.jsonl is what the run saw, one object per
// step, and the last of them is the state the fixture ended in. Everything
// below is those two files, read the way the site and a job summary both want
// them: one row per cell, one campaign per image.
//
// It is a reader rather than a re-implementation on purpose. The verdict is
// the harness's, taken as it stands: a report that recomputed whether a cell
// passed would be a second opinion about a run it did not perform, and the
// two would disagree the first time either changed.

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/yohimik/dispat/tools/internal/executionmeasurement"
)

// experimentsDirName is where a campaign's cells land under coverage/, beside
// the testlog and benchlog folders the suites and benchmarks leave.
const experimentsDirName = "experiments"

// baselineState is the state of a package the run never touched. It is
// dropped from a final state: a table column showing all six packages when a
// release moved four says nothing about the four.
const baselineState = "baseline"

// verdict is verdict.json as the harness writes it. Steps, Checks and Recovery
// decode straight into the report's own types, because the harness's field
// names are where those names came from.
type verdict struct {
	Experiment           string            `json:"experiment"`
	Tool                 string            `json:"tool"`
	Scenario             string            `json:"scenario"`
	Dispat               string            `json:"dispat"`
	Steps                []Step            `json:"steps"`
	Checks               []Check           `json:"checks"`
	Passed               bool              `json:"passed"`
	Recovery             *Recovery         `json:"recovery"`
	Timing               *Timing           `json:"timing"`
	Plan                 *verdictPlan      `json:"plan"`
	LLVM                 *LLVMBuild        `json:"llvm"`
	LinuxKernel          *LinuxKernelBuild `json:"linuxKernel"`
	Modes                *ModesResult      `json:"modes"`
	ExecutionMeasurement json.RawMessage   `json:"executionMeasurement"`
}

// observation is one line of observations.jsonl, reduced to the part a report
// carries. The file holds a great deal more (every tag, both sides' shas, the
// marks), which belongs in the artifact a failure is read from rather than in
// a page.
type observation struct {
	Label    string                     `json:"label"`
	Packages map[string]observedPackage `json:"packages"`
}

type observedPackage struct {
	Registry string `json:"registry"`
	State    string `json:"state"`
}

// readExperiments folds every cell in an artifacts folder into the report.
//
// An absent folder is a warning rather than an error, for the same reason an
// absent benchmark stream is: a run that measured nothing still has coverage
// and a suite to report, and the docs page renders what it has. A folder that
// is there and malformed is an error, because that is a run whose records
// cannot be trusted rather than a run that made none, and the error names
// every record refused rather than the first.
func readExperiments(dir string) (Experiments, error) {
	return readExperimentsNamed(dir, "")
}

// readExperimentsNamed reads only the cells whose folder starts with the
// prefix, for a campaign that shares its folder with others.
func readExperimentsNamed(dir, prefix string) (Experiments, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		logf(levelWarn, "no experiments in %s: the experiments section will be empty", dir)
		return Experiments{}, nil
	}
	if err != nil {
		return Experiments{}, err
	}
	var out Experiments
	var refused recordRefusals
	for _, entry := range entries {
		if !entry.IsDir() {
			// The campaign leaves a console log per cell and a rendered table
			// beside the folders; neither is a cell.
			logf(levelDebug, "experiments: skipping %s, not a cell folder", entry.Name())
			continue
		}
		if !strings.HasPrefix(entry.Name(), prefix) {
			logf(levelDebug, "experiments: skipping %s, not named %s*", entry.Name(), prefix)
			continue
		}
		cell, err := readCell(dir, entry.Name())
		if err != nil {
			refused.Records++
			refused.Problems = append(refused.Problems, problemsOf(err)...)
			continue
		}
		if cell == nil {
			continue
		}
		logf(levelDebug, "experiments: %s: %s %s, %d steps, %d/%d expectations, %s",
			cell.ID, cell.Tool, cell.Dispat, len(cell.Steps), held(cell.Checks), len(cell.Checks),
			cell.Final.Label)
		out.Cells = append(out.Cells, *cell)
	}
	if refused.Records > 0 {
		return Experiments{}, refused
	}
	if len(out.Cells) == 0 {
		logf(levelWarn, "no cells with a verdict in %s: the experiments section will be empty", dir)
		return out, nil
	}
	// ReadDir sorts by name already; sorting again states that the order is
	// the report's rather than the file system's.
	sort.Slice(out.Cells, func(i, j int) bool { return out.Cells[i].ID < out.Cells[j].ID })
	comparePlans(out.Cells)
	out.Version = commonVersion(out.Cells)
	logf(levelInfo, "experiments: %d cells on dispat %s, %d holding",
		len(out.Cells), or(out.Version, "(mixed)"), holding(out.Cells))
	return out, nil
}

// refusalListLimit bounds how many problems one refusal prints: a rule every
// record breaks would otherwise bury the log it is read in.
const refusalListLimit = 50

// recordRefusals is every problem found in a folder of records. A campaign
// takes hours to run again, so a report that named only the first refused
// record would cost a campaign for each one after it.
type recordRefusals struct {
	Records  int
	Problems []error
}

func (refused recordRefusals) Error() string {
	if len(refused.Problems) == 1 {
		return refused.Problems[0].Error()
	}
	var text strings.Builder
	fmt.Fprintf(&text, "%d problems in %d refused records:", len(refused.Problems), refused.Records)
	for index, problem := range refused.Problems {
		if index == refusalListLimit {
			fmt.Fprintf(&text, "\n  and %d more", len(refused.Problems)-refusalListLimit)
			break
		}
		fmt.Fprintf(&text, "\n  %v", problem)
	}
	return text.String()
}

// Unwrap keeps the problems visible to errors.Is and errors.As.
func (refused recordRefusals) Unwrap() []error { return refused.Problems }

// problemsOf is the problems errors.Join put together, or the one there is.
func problemsOf(err error) []error {
	joined, isJoined := err.(interface{ Unwrap() []error })
	if !isJoined {
		return []error{err}
	}
	var problems []error
	for _, problem := range joined.Unwrap() {
		problems = append(problems, problemsOf(problem)...)
	}
	return problems
}

// prefixProblems puts what a problem is about before each of them.
func prefixProblems(prefix string, err error) error {
	if err == nil {
		return nil
	}
	var problems []error
	for _, problem := range problemsOf(err) {
		problems = append(problems, fmt.Errorf("%s: %w", prefix, problem))
	}
	return errors.Join(problems...)
}

// readCell reads one cell's folder. A folder without a verdict is skipped
// with a warning: a cell that was cancelled or is still running has one, and
// refusing the whole report over it would lose the eleven that finished.
func readCell(dir, id string) (*Cell, error) {
	path := filepath.Join(dir, id, "verdict.json")
	body, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		logf(levelWarn, "%s has no verdict.json: skipped", filepath.Join(dir, id))
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var v verdict
	if err := json.Unmarshal(body, &v); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	// Every validator is asked, so a problem of one section never hides
	// another's. The modes one names each repetition it refuses; the others
	// name their first problem.
	problems := []error{
		validateRecovery(v.Recovery),
		validateTiming(v.Timing),
		validateLLVM(v.LLVM),
	}
	if v.LinuxKernel != nil && (v.LLVM != nil || v.Experiment != kernelExperimentName) || v.Experiment == kernelExperimentName && v.LinuxKernel == nil {
		problems = append(problems, errors.New("Linux kernel experiment requires its own linuxKernel result and no llvm result"))
	}
	problems = append(problems, validateLinuxKernel(v.LinuxKernel))
	if (v.Modes != nil) != (v.Experiment == modesExperimentName) || v.Modes != nil && (v.LLVM != nil || v.LinuxKernel != nil) {
		problems = append(problems, errors.New("a mode experiment requires its own modes result and no build result"))
	}
	problems = append(problems, validateModes(v.Modes, v.Tool, v.Passed))
	if len(v.ExecutionMeasurement) != 0 {
		problems = append(problems, executionmeasurement.Validate(v.ExecutionMeasurement))
	}
	if v.LLVM != nil && v.Passed != (v.LLVM.Status == buildCompletedStatus) {
		problems = append(problems, errors.New("LLVM completion status contradicts its verdict"))
	}
	if v.LinuxKernel != nil && v.Passed != (v.LinuxKernel.Status == buildCompletedStatus) {
		problems = append(problems, errors.New("Linux kernel completion status contradicts its verdict"))
	}
	last, err := readLastObservation(filepath.Join(dir, id, "observations.jsonl"))
	if refused := errors.Join(prefixProblems(path, errors.Join(problems...)), err); refused != nil {
		return nil, refused
	}
	version, platform := parseDispatVersion(v.Dispat)
	cell := &Cell{
		ID: id, Experiment: v.Experiment, Scenario: v.Scenario, Tool: v.Tool,
		Dispat: version, Platform: platform,
		Steps: v.Steps, Checks: v.Checks, Passed: v.Passed, Recovery: v.Recovery,
		Timing: v.Timing, Plan: newPlan(v.Plan), LLVM: v.LLVM, LinuxKernel: v.LinuxKernel, Modes: v.Modes,
		ExecutionMeasurement: v.ExecutionMeasurement,
	}
	if last == nil {
		logf(levelWarn, "%s recorded no observations: its final state will be empty", id)
		return cell, nil
	}
	cell.Final = finalState(last)
	return cell, nil
}

// readLastObservation reads the state a run ended in.
//
// A decoder loop rather than a read of the last line, because the file has
// been two shapes: one object per line as the harness writes it now, and
// pretty-printed objects back to back as it wrote them before. A decoder
// handles both, and handles the thing a brace-counting reader gets wrong,
// which is a brace inside a string. The last object wins, because the
// observations are appended in the order they were taken.
//
// An absent file is not an error: a cell that fell over before its first
// observation has one, and its verdict is still worth reporting.
func readLastObservation(path string) (*observation, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	dec := json.NewDecoder(bufio.NewReader(f))
	var last *observation
	for {
		var o observation
		if err := dec.Decode(&o); err == io.EOF {
			break
		} else if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		copied := o
		last = &copied
	}
	return last, nil
}

// validateRecovery refuses a catch-up summary no count could have produced: a
// negative number, or more runs than release commands, since every run starts
// at one. A record that says either is not a record of a catch-up, and the
// page would print it as one.
func validateRecovery(r *Recovery) error {
	if r == nil {
		return nil
	}
	if r.Runs < 0 || r.ReleaseCommands < 0 || r.ManualCommands < 0 {
		return fmt.Errorf("recovery counts a negative number: %+v", *r)
	}
	if r.Runs > r.ReleaseCommands {
		return fmt.Errorf("recovery counts %d runs from %d release commands", r.Runs, r.ReleaseCommands)
	}
	return nil
}

// finalState turns one observation into the state a table shows: the packages
// the run touched, by name, with the baseline dropped.
func finalState(o *observation) State {
	state := State{Label: o.Label}
	for name, p := range o.Packages {
		if p.State == baselineState {
			continue
		}
		state.Packages = append(state.Packages, PackageState{Name: name, Registry: p.Registry, State: p.State})
	}
	// By name, because a Go map's order is deliberately not one and a report
	// that reordered its own rows between two runs of the same input would be
	// unreadable as a diff.
	sort.Slice(state.Packages, func(i, j int) bool { return state.Packages[i].Name < state.Packages[j].Name })
	return state
}

// parseDispatVersion splits the binary's own version line into the release
// and the platform it was built for:
//
//	dispat 1.7.0 (linux_arm64)  ->  1.7.0, linux_arm64
//
// A line the binary did not print the way it usually does is returned whole
// as the version, with no platform. Guessing would be worse: the version is
// what names the image the whole page is about.
func parseDispatVersion(line string) (string, string) {
	fields := strings.Fields(line)
	if len(fields) > 0 && fields[0] == "dispat" {
		fields = fields[1:]
	}
	if len(fields) == 0 {
		return "", ""
	}
	version := fields[0]
	platform := ""
	if len(fields) > 1 {
		platform = strings.Trim(fields[1], "()")
	}
	return version, platform
}

// commonVersion is the release every cell ran against, or empty when they
// disagree.
//
// A campaign is about one image. Two versions in one folder means results
// from two runs were merged, and a page naming either of them would be naming
// the wrong one for half its rows, so it names neither and says so.
func commonVersion(cells []Cell) string {
	version := ""
	for _, cell := range cells {
		if cell.Dispat == "" {
			continue
		}
		if version == "" {
			version = cell.Dispat
			continue
		}
		if cell.Dispat != version {
			logf(levelWarn, "cells ran against more than one dispat (%s and %s): the campaign's version is left empty",
				version, cell.Dispat)
			return ""
		}
	}
	return version
}

// held counts the expectations that did.
func held(checks []Check) int {
	n := 0
	for _, c := range checks {
		if c.OK {
			n++
		}
	}
	return n
}

// holding counts the cells whose expectations all held.
func holding(cells []Cell) int {
	n := 0
	for _, cell := range cells {
		if !isBuildOrModeCell(cell) && cell.Passed {
			n++
		}
	}
	return n
}

// isBuildOrModeCell is a cell of the build or mode campaigns, which the
// release experiments' table and holding count leave to their own tables.
func isBuildOrModeCell(cell Cell) bool {
	return cell.LLVM != nil || cell.LinuxKernel != nil || cell.Modes != nil
}

// or is the fallback for a field that is legitimately empty.
func or(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

// stepsOf renders a cell's protocol as the one-line form the table carries:
// `release=0 status=0 rerun=0`.
func stepsOf(cell Cell) string {
	parts := make([]string, 0, len(cell.Steps))
	for _, s := range cell.Steps {
		parts = append(parts, fmt.Sprintf("%s=%d", s.Name, s.Exit))
	}
	return strings.Join(parts, " ")
}

// stateOf renders a cell's final state: `core=1.1.0/consistent cli=1.0.1/consistent`.
func stateOf(cell Cell) string { return strings.Join(stateEntries(cell.Final.Packages), " ") }

// catchUpOf renders what finishing the release took once the fault was gone,
// the way the site's Catch-up column shows it (packages/docs's catchup.ts
// writes the same strings):
//
//	not measured                  the protocol measured no catch-up
//	none needed                   the catch-up ran nothing and the release had converged
//	1 run, 1 command              one pass of the tool's own commands
//	2 runs, 3 commands, 1 manual  two passes and one step by hand between them
//
// and `, did not converge` after any of the counted forms whose release did
// not end settled. Commands are the release and manual steps together; a
// question asked of the tool is never one.
func catchUpOf(cell Cell) string {
	r := cell.Recovery
	if r == nil {
		return "not measured"
	}
	commands := r.ReleaseCommands + r.ManualCommands
	if commands == 0 && r.Converged {
		return "none needed"
	}
	parts := []string{counted(r.Runs, "run"), counted(commands, "command")}
	if r.ManualCommands > 0 {
		parts = append(parts, fmt.Sprintf("%d manual", r.ManualCommands))
	}
	if !r.Converged {
		parts = append(parts, "did not converge")
	}
	return strings.Join(parts, ", ")
}

// counted is a count and its noun, plural unless the count is one.
func counted(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// outcomeOf is the cell's verdict as a phrase: what held, or what did not.
func outcomeOf(cell Cell) string {
	if cell.Modes != nil {
		return modesOutcome(cell.Modes)
	}
	if cell.LinuxKernel != nil {
		return buildOutcome(&cell.LinuxKernel.DistributedBuild)
	}
	if cell.LLVM != nil {
		return llvmOutcome(cell.LLVM)
	}
	if cell.Passed {
		return "holds"
	}
	var failed []string
	for _, c := range cell.Checks {
		if !c.OK {
			failed = append(failed, c.Name)
		}
	}
	if len(failed) == 0 {
		// A verdict that failed with nothing to point at is the harness's
		// "no expectations were recorded" case reaching a reader.
		return "did not hold"
	}
	return strings.Join(failed, "; ")
}

// headline opens both renderings with what the campaign is: how many cells,
// on which release. The count is the records', never a number written down
// here: a campaign gains a cell whenever the harness's cell list does.
//
// The two degenerate cases are spelled out rather than formatted into the
// same sentence, because "0 cells on dispat " and "1 cells on dispat " are
// both sentences a reader would take as a claim about a release.
func headline(e Experiments) string {
	cells := fmt.Sprintf("%d cells", len(e.Cells))
	switch {
	case len(e.Cells) == 0:
		return "no cells recorded"
	case len(e.Cells) == 1:
		cells = "1 cell"
	}
	if e.Version == "" {
		return cells + ", on more than one dispat"
	}
	return cells + " on dispat " + e.Version
}

// writeExperimentsMarkdown renders the campaign as the table a job summary
// shows. Pipes in a check's own wording are escaped: an expectation is a
// sentence somebody wrote, and one of them containing a pipe would otherwise
// split a row into columns that do not exist.
func writeExperimentsMarkdown(w io.Writer, e Experiments) error {
	out := bufio.NewWriter(w)
	fmt.Fprintf(out, "%s\n\n", headline(e))
	fmt.Fprintln(out, "| cell | tool | dispat | steps | checks | catch-up | outcome | final state |")
	fmt.Fprintln(out, "|---|---|---|---|---|---|---|---|")
	for _, cell := range e.Cells {
		if isBuildOrModeCell(cell) {
			continue
		}
		fmt.Fprintf(out, "| %s | %s | %s | `%s` | %d/%d | %s | %s | `%s` |\n",
			escapePipes(cell.ID), escapePipes(cell.Tool), escapePipes(cell.Dispat),
			escapePipes(stepsOf(cell)), held(cell.Checks), len(cell.Checks),
			catchUpOf(cell), escapePipes(outcomeOf(cell)), escapePipes(stateOf(cell)))
	}
	writeTimingMarkdown(out, e)
	writeLLVMMarkdown(out, e)
	writeLinuxKernelMarkdown(out, e)
	writeModesMarkdown(out, e)
	writeMeasurementMarkdown(out, e)
	return out.Flush()
}

// writeTimingMarkdown renders the timing cells' figures, tasks and plans as
// further tables, when the campaign has any.
func writeTimingMarkdown(out *bufio.Writer, e Experiments) {
	cells := timingCells(e.Cells)
	if len(cells) == 0 {
		return
	}
	fmt.Fprintln(out)
	writeLegacyTimingNote(out, e)
	fmt.Fprintln(out, legacyTimingMarkdownHeader)
	fmt.Fprintln(out, "|---|---|---|---|---|---|---|---|---|---|---|---|")
	for _, cell := range cells {
		if t := cell.Timing; t != nil {
			fmt.Fprintf(out, "| %s | %s | %s | %s | %s | %s | %d | %s | %.2f | %s | %s | %s |\n", escapePipes(cell.ID),
				seconds(t.PlanningSeconds), seconds(t.MakespanSeconds), seconds(t.CriticalPath), observedChainOf(t), seconds(t.Work),
				t.Parallelism, seconds(t.Bound), t.Ratio, seconds(t.IdleSeconds), relationOf(t), escapePipes(violationsOf(t)))
		}
	}
	fmt.Fprintln(out)
	fmt.Fprintln(out, "| cell | builds | publications | npm publish | builds while planning |")
	fmt.Fprintln(out, "|---|---|---|---|---|")
	for _, cell := range cells {
		if t := cell.Timing; t != nil {
			fmt.Fprintf(out, "| %s | %s | %s | %s | %d |\n", escapePipes(cell.ID), statsOf(t.Tasks.Build),
				statsOf(t.Tasks.Publish), statsOf(t.Tasks.NPMPublish), t.PlanBuilds.Count)
		}
	}
	fmt.Fprintln(out)
	fmt.Fprintln(out, "| cell | told | plan |")
	fmt.Fprintln(out, "|---|---|---|")
	for _, cell := range cells {
		if cell.Plan != nil {
			fmt.Fprintf(out, "| %s | %s | %s |\n", escapePipes(cell.ID), escapePipes(cell.Plan.Told), escapePipes(planOf(cell)))
		}
	}
}

// writeExperimentsPlain renders the campaign for a terminal: the same facts
// without a table nobody can read at eighty columns.
func writeExperimentsPlain(w io.Writer, e Experiments) error {
	out := bufio.NewWriter(w)
	fmt.Fprintf(out, "%s\n", headline(e))
	for _, cell := range e.Cells {
		fmt.Fprintf(out, "\n%s\n", cell.ID)
		fmt.Fprintf(out, "  %s  %s\n", cell.Tool, strings.TrimSpace(cell.Dispat+" "+cell.Platform))
		if cell.LLVM != nil {
			fmt.Fprintf(out, "  LLVM: %s, %s, %s, %s\n", cell.LLVM.Profile, cell.LLVM.Mode, llvmSeconds(cell.LLVM), llvmOutcome(cell.LLVM))
			continue
		}
		if cell.Modes != nil {
			writeModesPlain(out, cell)
			continue
		}
		if result := cell.LinuxKernel; result != nil {
			fmt.Fprintf(out, "  Linux kernel %s: %s / %s, %s, %s, %s\n", result.KernelVersion, result.Profile, result.Configuration, result.Mode, buildSeconds(&result.DistributedBuild), buildOutcome(&result.DistributedBuild))
			continue
		}
		fmt.Fprintf(out, "  steps: %s\n", stepsOf(cell))
		fmt.Fprintf(out, "  checks: %d/%d  %s\n", held(cell.Checks), len(cell.Checks), outcomeOf(cell))
		fmt.Fprintf(out, "  catch-up: %s\n", catchUpOf(cell))
		fmt.Fprintf(out, "  state: %s\n", stateOf(cell))
		if cell.Timing != nil || cell.Plan != nil {
			fmt.Fprintf(out, "  timing: %s\n", timingOf(cell))
			fmt.Fprintf(out, "  tasks: %s\n", tasksOf(cell))
			fmt.Fprintf(out, "  plan: %s\n", planOf(cell))
		}
	}
	writeLegacyTimingNote(out, e)
	writeMeasurementPlain(out, e)
	return out.Flush()
}

func writeLegacyTimingNote(out *bufio.Writer, campaign Experiments) {
	for _, cell := range campaign.Cells {
		if cell.Timing != nil {
			fmt.Fprintln(out)
			fmt.Fprintln(out, legacyTimingDiagnosticNoteText)
			for _, measuredCell := range campaign.Cells {
				if len(measuredCell.ExecutionMeasurement) != measurementAbsentBytes {
					fmt.Fprintln(out, legacyTimingStructuredGuideText)
					break
				}
			}
			fmt.Fprintln(out)
			return
		}
	}
}

func escapePipes(s string) string { return strings.ReplaceAll(s, "|", `\|`) }

// experiments is the verb: the campaign's table, from an artifacts folder.
//
//	testreport experiments [-markdown] [-prefix name] [dir]
//
// It exists so the summary a job prints and the page a release publishes are
// one renderer over one set of records. A second implementation in shell or
// python is how the two came to say different things about the same run.
//
// The table goes to the writer the caller hands over, which is the process's
// stdout in production.
func experiments(args []string, w io.Writer) error {
	fs := flag.NewFlagSet("experiments", flag.ContinueOnError)
	markdown := fs.Bool("markdown", false, "render the table as markdown for a job summary")
	prefix := fs.String("prefix", "", "read only the cells whose folder name starts with this")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 1 {
		return fmt.Errorf("experiments takes one artifacts folder, got %d", fs.NArg())
	}
	dir := filepath.Join("coverage", experimentsDirName)
	if fs.NArg() == 1 {
		dir = fs.Arg(0)
	}
	campaign, err := readExperimentsNamed(dir, *prefix)
	if err != nil {
		return err
	}
	// Buffered, and flushed once: a table written a cell at a time to a pipe
	// that a job summary is reading is a table that arrives interleaved with
	// whatever else the step said.
	out := bufio.NewWriter(w)
	if *markdown {
		if err := writeExperimentsMarkdown(out, campaign); err != nil {
			return err
		}
	} else if err := writeExperimentsPlain(out, campaign); err != nil {
		return err
	}
	return out.Flush()
}
