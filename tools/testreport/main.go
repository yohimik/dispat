package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const usage = `usage:
  testreport test  <log-name> [--shards N] -- <go test args...> run go test -json, keep the log, print a summary
  testreport bench <log-name> -- <go test args...>              run go test -bench -json, keep the stream, summarise it
  testreport build  [-coverage dir] [-out file] [-commit sha] [-keep file] [-modules file]
                    [-experiments dir]                          build the report from a full test run
  testreport coverage [-coverage dir] -commit sha [-minimum-total pct] [-minimum-integration pct]
                    validate provenance and enforce separate coverage gates
  testreport render <log>                                       summarise one go test -json log
  testreport experiments [-markdown] [-prefix name] [dir]       summarise a release experiments campaign
  testreport testplan [-plan file] [-requirements file] [-minimum-mapped pct]
                    [-minimum-critical pct] [root]              check the test plan and the requirement matrix
  testreport fragments -mode collect|merge [-lane unit|integration|race|checks]
                    -commit <40-hex-sha> [-coverage coverage] [-input coverage-fragments]
                    -out <fresh-dir> [-full=true|false]          collect or merge verified CI evidence
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run is the verb dispatch, over the streams the caller hands it and with the
// exit code returned rather than taken.
//
// The process's own streams and its exit are `main`'s alone, so that what a
// verb printed and what the run is worth are both readable by whoever called
// it: the release gate in production, and a test everywhere else.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) < 1 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	var err error
	switch args[0] {
	case "test":
		// The exit code is the test run's own rather than a flat 1, so the
		// gates driving this stay transparent to what go test reported.
		code, err := goTest(args[1:], stdout)
		if err != nil {
			logf(levelError, "%v", err)
		}
		return code
	case "bench":
		code, err := goBench(args[1:], stdout)
		if err != nil {
			logf(levelError, "%v", err)
		}
		return code
	case "build":
		err = build(args[1:])
	case "coverage":
		err = coverageCheck(args[1:], stdout)
	case "render":
		err = render(args[1:], stdout)
	case "experiments":
		err = experiments(args[1:], stdout)
	case "testplan":
		err = testPlanCheck(args[1:], stdout)
	case fragmentVerb:
		err = fragments(args[1:])
	default:
		fmt.Fprint(stderr, usage)
		return 2
	}
	if err != nil {
		logf(levelError, "%v", err)
		return 1
	}
	return 0
}

func coverageCheck(args []string, w io.Writer) error {
	fs := flag.NewFlagSet("coverage", flag.ContinueOnError)
	dir := fs.String("coverage", "coverage", "folder holding coverage profiles")
	commit := fs.String("commit", "", "tested commit")
	minimumTotal := fs.Float64("minimum-total", 0, "minimum combined statement coverage")
	minimumIntegration := fs.Float64("minimum-integration", 0, "minimum integration-only statement coverage")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *commit == "" {
		return fmt.Errorf("coverage requires -commit")
	}
	if err := verifyCoverageStamps(*dir, *commit); err != nil {
		return err
	}
	cov, err := readCoverage(*dir)
	if err != nil {
		return err
	}
	// Every figure is printed under the revision it was measured at, because a
	// percentage with no commit beside it is a number somebody will quote later
	// about a tree it was never taken from. The stamps above have already been
	// checked against it, so the line is a statement of provenance rather than
	// a label.
	fmt.Fprintf(w, "commit %s\n", *commit)
	fmt.Fprintf(w, "combined %d %d %.1f%%\n", cov.Total.Covered, cov.Total.Statements, cov.Total.Percent)
	fmt.Fprintf(w, "integration %d %d %.1f%%\n", cov.Integration.Covered, cov.Integration.Statements, cov.Integration.Percent)
	fmt.Fprintf(w, "unit %d %d %.1f%%\n", cov.Unit.Covered, cov.Unit.Statements, cov.Unit.Percent)
	for _, module := range cov.IntegrationModules {
		fmt.Fprintf(w, "integration-module %s %d %d %.1f%%\n", module.Path, module.Covered, module.Statements, module.Percent)
	}
	// What the figures above leave out, beside them, so none of them can be
	// quoted as covering it, and the measure with everything counted, so they
	// stay comparable with figures taken before the exclusions.
	for _, exclusion := range cov.Excluded {
		fmt.Fprintf(w, "excluded %s %d statements: %s\n", exclusion.Prefix, exclusion.Total.Statements, exclusion.Reason)
	}
	fmt.Fprintf(w, "combined-with-everything %d %d %.1f%%\n",
		cov.TotalWithEverything.Covered, cov.TotalWithEverything.Statements, cov.TotalWithEverything.Percent)
	fmt.Fprintf(w, "integration-with-everything %d %d %.1f%%\n",
		cov.IntegrationWithEverything.Covered, cov.IntegrationWithEverything.Statements, cov.IntegrationWithEverything.Percent)
	if err := verifyProductionInventory(cov); err != nil {
		return err
	}
	if !IsMinimumMet(cov.Total, *minimumTotal) {
		return fmt.Errorf("combined coverage %d/%d (%.1f%%) is below %.1f%%", cov.Total.Covered, cov.Total.Statements, cov.Total.Percent, *minimumTotal)
	}
	if err := verifyIntegrationCoverage(cov, *minimumIntegration); err != nil {
		return err
	}
	return nil
}

func IsMinimumMet(stats Stats, minimum float64) bool {
	return minimum <= 0 || stats.Statements > 0 && float64(stats.Covered)*100 >= minimum*float64(stats.Statements)
}

// productionModules is the published inventory: the CLI and the six modules
// released from this workspace. It is written out rather than derived from
// go.work because it is the frozen statement of what a coverage figure is a
// figure *about*, and deriving it would let the denominator follow whatever
// the workspace happened to declare on the day.
//
// Every entry is a floor. A module leaving this list is a module leaving the
// release, so the list only ever grows, and
// TestProductionInventoryHoldsEveryReleasedModule keeps it agreeing with the
// workspace's own use list.
var productionModules = []string{
	"pkg/ccme", "pkg/config", "pkg/manifest", "pkg/models", "pkg/scanner", "pkg/writer", "services/dispat",
}

func IsProductionModule(path string) bool {
	for _, production := range productionModules {
		if path == production {
			return true
		}
	}
	return false
}

// verifyProductionInventory refuses a run whose merged profiles no longer hold
// every production module.
//
// verifyIntegrationCoverage below asks what the black-box and public-API suites
// reached; this asks what was measured at all. A profile that arrived empty, or
// a `-coverpkg` list a change quietly dropped a module from, would otherwise
// shrink the denominator every percentage above is computed against, and the
// gate would report a better number for measuring less.
func verifyProductionInventory(cov Coverage) error {
	measured := make(map[string]Module, len(cov.Modules))
	for _, module := range cov.Modules {
		measured[module.Path] = module
	}
	var missing []string
	for _, path := range productionModules {
		if measured[path].Statements == 0 {
			missing = append(missing, path)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("coverage inventory is missing production module %s: the denominator shrank",
			strings.Join(missing, ", "))
	}
	return nil
}

func verifyIntegrationCoverage(cov Coverage, minimum float64) error {
	byPath := make(map[string]Module, len(cov.IntegrationModules))
	for _, module := range cov.IntegrationModules {
		byPath[module.Path] = module
	}
	for _, path := range productionModules {
		if byPath[path].Statements == 0 {
			return fmt.Errorf("integration coverage is missing production module %s", path)
		}
	}
	if len(cov.IntegrationMissing) > 0 {
		var missing []string
		for _, pkg := range cov.IntegrationMissing {
			missing = append(missing, fmt.Sprintf("%s (%d statements)", pkg.Path, pkg.Statements))
		}
		return fmt.Errorf("integration denominator omits production packages or blocks: %s", strings.Join(missing, ", "))
	}
	if !IsMinimumMet(cov.Integration, minimum) {
		return fmt.Errorf("integration coverage %d/%d (%.1f%%) is below %.1f%%", cov.Integration.Covered, cov.Integration.Statements, cov.Integration.Percent, minimum)
	}
	return nil
}

// build assembles the report from what a full test run left in the coverage
// folder: one profile per package's `tests` script, and one `go test -json`
// log per invocation.
func build(args []string) error {
	fs := flag.NewFlagSet("build", flag.ExitOnError)
	dir := fs.String("coverage", "coverage", "folder holding the coverage profiles and testlog/")
	out := fs.String("out", filepath.Join("packages", "docs", "data", "report.json"), "where to write the report")
	commit := fs.String("commit", "", "the commit the run measured; discovered from git when empty")
	keep := fs.String("keep", "", "an earlier report whose measurements are carried over for the modules this run did not measure")
	modules := fs.String("modules", "", "where to list the modules this run benchmarked, one per line")
	requireFresh := fs.Bool("require-fresh", false, "require every coverage profile to carry the tested commit")
	experimentsDir := fs.String("experiments", "", "the release experiments' artifacts folder; <coverage>/experiments when empty")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *experimentsDir == "" {
		*experimentsDir = filepath.Join(*dir, experimentsDirName)
	}

	report := Report{GeneratedAt: time.Now().UTC().Truncate(time.Second), Commit: *commit}
	if report.Commit == "" {
		report.Commit = discoverCommit()
	}

	cov, err := readCoverage(*dir)
	if err != nil {
		return err
	}
	if *requireFresh {
		if report.Commit == "" {
			return fmt.Errorf("a tested commit is required with -require-fresh")
		}
		if err := verifyCoverageStamps(*dir, report.Commit); err != nil {
			return err
		}
	}
	report.Coverage = cov

	suite, err := readSuite(filepath.Join(*dir, "testlog"))
	if err != nil {
		return err
	}
	report.Suite = suite

	benchmarks, err := readBenchmarks(filepath.Join(*dir, benchDirName))
	if err != nil {
		return err
	}
	report.Benchmarks = benchmarks

	campaign, err := readExperiments(*experimentsDir)
	if err != nil {
		return err
	}
	report.Experiments = campaign
	if *keep != "" {
		// Benchmarks only, and deliberately: every release runs every cell, so
		// a campaign is either this run's or absent, and a page showing an
		// older run's cells beside this run's coverage would be claiming the
		// released binary was put through faults nobody put it through.
		carryForward(&report, *keep)
	}

	body, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(*out, append(body, '\n'), 0o644); err != nil {
		return err
	}
	if *modules != "" {
		if err := writeBenchModules(*modules, report.Benchmarks); err != nil {
			return err
		}
	}
	logf(levelInfo, "wrote %s: %.1f%% of %d statements, %d tests, %d fuzz targets, %d benchmarks, %d experiment cells, commit %s",
		*out, report.Coverage.Total.Percent, report.Coverage.Total.Statements,
		report.Suite.Totals.Tests, report.Suite.Totals.Fuzz, benchCount(report.Benchmarks),
		len(report.Experiments.Cells), short(report.Commit))
	return nil
}

func verifyCoverageStamps(dir, commit string) error {
	profiles, err := filepath.Glob(filepath.Join(dir, "*.out"))
	if err != nil {
		return err
	}
	want := map[string]bool{"ccme.out": true, "config.out": true, "manifest.out": true,
		"models.out": true, "scanner.out": true, "writer.out": true, "tools.out": true,
		"dispat.out": true, "integration.out": true}
	seen := map[string]bool{}
	var problems []error
	for _, profile := range profiles {
		if mergeOutputs[filepath.Base(profile)] {
			continue
		}
		name := filepath.Base(profile)
		if !want[name] {
			problems = append(problems, fmt.Errorf("unexpected coverage profile %s from a mixed run", name))
			continue
		}
		seen[name] = true
		stamp := strings.TrimSuffix(profile, ".out") + ".commit"
		body, err := os.ReadFile(stamp)
		if err != nil {
			problems = append(problems, fmt.Errorf("%s has no tested-commit stamp: %w", profile, err))
			continue
		}
		if got := strings.TrimSpace(string(body)); got != commit {
			problems = append(problems, fmt.Errorf("%s was measured at %s, want %s", profile, got, commit))
		}
	}
	for name := range want {
		if !seen[name] {
			problems = append(problems, fmt.Errorf("missing coverage profile %s: run the full suite", name))
		}
	}
	stamps, err := filepath.Glob(filepath.Join(dir, "*.commit"))
	if err != nil {
		problems = append(problems, err)
	}
	for _, stamp := range stamps {
		profile := strings.TrimSuffix(stamp, ".commit") + ".out"
		if _, err := os.Stat(profile); errors.Is(err, os.ErrNotExist) {
			problems = append(problems, fmt.Errorf("orphan coverage stamp %s has no profile: mixed or incomplete run", stamp))
		} else if err != nil {
			problems = append(problems, fmt.Errorf("checking profile for %s: %w", stamp, err))
		}
	}
	return errors.Join(problems...)
}

// carryForward folds an earlier report's benchmark groups in for the modules
// this run measured none of.
//
// It is the freshness rule stated once: a module this run benchmarked replaces
// whatever was there, and a module it did not keeps what it had. Benchmarks
// are the part of the report a run may legitimately skip — a release that
// rebuilt only the docs measured nothing — and a page that lost its numbers
// because a run had nothing to say about them would be worse than one showing
// the last measurement with the commit that took it.
//
// A missing or unreadable file is a warning, not a failure: there is usually
// no earlier report at all, which is the normal case rather than a mistake.
func carryForward(report *Report, path string) {
	body, err := os.ReadFile(path)
	if err != nil {
		logf(levelWarn, "no earlier report at %s: %v; this run's measurements stand alone", path, err)
		return
	}
	var previous Report
	if err := json.Unmarshal(body, &previous); err != nil {
		logf(levelWarn, "%s is not a report: %v; this run's measurements stand alone", path, err)
		return
	}
	fresh := map[string]bool{}
	for _, group := range report.Benchmarks.Groups {
		fresh[group.Path] = true
	}
	for _, group := range previous.Benchmarks.Groups {
		if fresh[group.Path] {
			logf(levelDebug, "benchmarks: %s measured by this run", group.Path)
			continue
		}
		logf(levelInfo, "benchmarks: %s carried over from %s (measured at commit %s)",
			group.Path, path, short(previous.Commit))
		report.Benchmarks.Groups = append(report.Benchmarks.Groups, group)
	}
	sort.Slice(report.Benchmarks.Groups, func(i, j int) bool {
		return report.Benchmarks.Groups[i].Path < report.Benchmarks.Groups[j].Path
	})
}

// writeBenchModules lists the modules the report carries measurements for,
// one per line.
//
// It exists so that the script driving a build can say which packages a run
// re-measured without parsing JSON in shell. The list is the freshness signal
// the release carries forward as an output, and a plain file is the one shape
// every caller already knows how to read.
func writeBenchModules(path string, b Benchmarks) error {
	var out strings.Builder
	for _, group := range b.Groups {
		out.WriteString(group.Path)
		out.WriteByte('\n')
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(out.String()), 0o644)
}

// benchCount is the measurements across every module, for the summary line.
func benchCount(b Benchmarks) int {
	n := 0
	for _, group := range b.Groups {
		n += len(group.Results)
	}
	return n
}

// mergeOutputs are the files scripts/coverage-badge.sh writes back into the
// same folder it reads. Folding a merge into itself would not change a
// block-keyed total, but it would list the badge's own working files as if a
// package had produced them.
var mergeOutputs = map[string]bool{"coverage.out": true, "coverage-unit.out": true}

// integrationProfile is the one profile that is not a module's own test
// binary: the black-box suite's instrumented dispat, converted from its
// GOCOVERDIR by `go tool covdata textfmt`.
const integrationProfile = "integration.out"

// readCoverage measures the three layers the docs report: the unit profiles on
// their own, the integration profile on its own, and everything merged.
//
// The layers overlap heavily — the CLI's own tests and the instrumented binary
// both cover services/dispat — so the total is neither their sum nor their
// average. It is the merge, which is why each layer is accumulated separately
// and the total accumulated again from all of them.
func readCoverage(dir string) (Coverage, error) {
	entries, err := filepath.Glob(filepath.Join(dir, "*.out"))
	if err != nil {
		return Coverage{}, err
	}
	unit, integration, total := newCoverage(), newCoverage(), newCoverage()
	var units []string
	haveIntegration := false
	for _, entry := range entries {
		name := filepath.Base(entry)
		if mergeOutputs[name] {
			logf(levelDebug, "skipping %s: a merge output, not a package's profile", name)
			continue
		}
		layer := unit
		if name == integrationProfile {
			layer, haveIntegration = integration, true
		} else {
			units = append(units, strings.TrimSuffix(name, ".out"))
		}
		if err := layer.addFile(entry); err != nil {
			return Coverage{}, err
		}
		if err := total.addFile(entry); err != nil {
			return Coverage{}, err
		}
		logf(levelDebug, "read %s", entry)
	}
	if len(units) == 0 {
		return Coverage{}, fmt.Errorf("no unit coverage profiles in %s: run the whole suite first (`dispat run tests --since all`)", dir)
	}
	sort.Strings(units)
	logf(levelInfo, "coverage: unit profiles %s", strings.Join(units, " "))
	if !haveIntegration {
		logf(levelWarn, "no %s in %s: the integration layer will read as zero", integrationProfile, dir)
	}
	// The exclusions apply to every figure and to the inventory alike, so an
	// excluded statement is neither counted nor required anywhere.
	countedUnit := unit.counted(coverageExclusions)
	countedIntegration := integration.counted(coverageExclusions)
	countedTotal := total.counted(coverageExclusions)
	cov := Coverage{
		Total:                     countedTotal.stats(),
		Unit:                      countedUnit.stats(),
		Integration:               countedIntegration.stats(),
		Modules:                   countedTotal.modules(),
		IntegrationModules:        countedIntegration.modules(),
		IntegrationMissing:        countedIntegration.missingProductionBlocks(countedUnit),
		Excluded:                  excluded(total, integration, coverageExclusions),
		TotalWithEverything:       total.stats(),
		IntegrationWithEverything: integration.stats(),
	}
	logf(levelDebug, "coverage: excluded packages %s", strings.Join(excludedPackages(total, coverageExclusions), " "))
	logf(levelInfo, "coverage: unit %.1f%% / integration %.1f%% / total %.1f%%",
		cov.Unit.Percent, cov.Integration.Percent, cov.Total.Percent)
	return cov, nil
}

// readSuite folds every `go test -json` log in the folder into the report. The
// log's file name is its id, which is what `testreport test` was given.
func readSuite(dir string) (Suite, error) {
	entries, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return Suite{}, err
	}
	if len(entries) == 0 {
		return Suite{}, fmt.Errorf("no test logs in %s: the `tests` scripts run through `testreport test`, which writes them", dir)
	}
	sort.Strings(entries)
	var suite Suite
	for _, entry := range entries {
		id := strings.TrimSuffix(filepath.Base(entry), ".json")
		log, err := readLogFile(id, entry)
		if err != nil {
			return Suite{}, err
		}
		if log.Failed > 0 || len(log.failedPackages) > 0 {
			// Not fatal: the report describes what happened, and the run that
			// produced a failure has already failed on its own exit code.
			logf(levelWarn, "%s: %d failed", id, log.Failed)
		}
		if log.Benchmarks > 0 {
			logf(levelWarn, "%s: %d benchmark functions ran in a test pass; `testreport bench` is what measures them",
				id, log.Benchmarks)
		}
		logf(levelDebug, "%s: %d tests, %d fuzz targets, %d subtests, %d packages, %.0fs",
			id, log.Tests, log.Fuzz, log.Subtests, log.Packages, log.Elapsed)
		suite.Groups = append(suite.Groups, log.group())
		// The race pass is the same tests again under a different detector, so
		// folding it into the totals would report the integration suite twice
		// and claim several hundred tests the repository does not have. It
		// keeps its own row instead, which is where the claim that the suite is
		// race-clean comes from.
		if !log.race {
			suite.Totals.add(log.Counts)
		}
	}
	// By module rather than by log name, which is the order the docs table
	// reads in: `pkg/ccme` before `services/dispat` before `tests/integration`,
	// with the race pass under the run it repeats.
	sort.Slice(suite.Groups, func(i, j int) bool {
		a, b := suite.Groups[i], suite.Groups[j]
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		return !a.Race && b.Race
	})
	logf(levelInfo, "suite: %d tests and %d fuzz targets across %d invocations, %s",
		suite.Totals.Tests, suite.Totals.Fuzz, len(suite.Groups), duration(suite.Totals.Elapsed))
	return suite, nil
}

// render summarises one `go test -json` log for a human, and prints the output
// of everything that failed.
//
// It is what makes the JSON stream acceptable as the only output of a test
// run: `go test -json` is unreadable, and a CI log that hides why a test
// failed is worse than a missing report.
func render(args []string, w io.Writer) error {
	fs := flag.NewFlagSet("render", flag.ExitOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("render takes one log file")
	}
	return summarise(fs.Arg(0), w)
}

// summarise is render's body, shared with `test`: the human summary of one
// log, with the output of everything that failed printed first.
func summarise(name string, w io.Writer) error {
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	log, err := readLog(strings.TrimSuffix(filepath.Base(name), ".json"), f)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}

	if log.Failed > 0 || len(log.failedPackages) > 0 {
		if _, err := f.Seek(0, 0); err != nil {
			return err
		}
		if err := log.writeFailures(f, w); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}

	summary := fmt.Sprintf("%s: %d tests", log.id, log.Tests)
	if log.Fuzz > 0 {
		summary += fmt.Sprintf(" and %d fuzz targets", log.Fuzz)
	}
	summary += fmt.Sprintf(" in %d packages, %s: %d passed", log.Packages, duration(log.Elapsed), log.Passed)
	if log.Skipped > 0 {
		summary += fmt.Sprintf(", %d skipped", log.Skipped)
	}
	if log.Failed > 0 {
		summary += fmt.Sprintf(", %d FAILED", log.Failed)
	}
	if len(log.failedPackages) > 0 && log.Failed == 0 {
		summary += fmt.Sprintf(", %d package(s) FAILED to build", len(log.failedPackages))
	}
	fmt.Fprintln(w, summary)
	return nil
}

// discoverCommit asks git which commit the run measured. Empty rather than
// fatal when there is no git and no CI variable: the stamp is there to expose
// a stale artifact, and a missing stamp is itself visible on the page.
func discoverCommit() string {
	if sha := os.Getenv("GITHUB_SHA"); sha != "" {
		return sha
	}
	out, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		logf(levelWarn, "no commit stamp: %v", err)
		return ""
	}
	return strings.TrimSpace(string(out))
}

// duration renders a run's seconds the way its length deserves: a unit suite
// finishes in a number of seconds worth a decimal, the integration suite in a
// number of minutes where one is noise.
func duration(seconds float64) string {
	if seconds < 60 {
		return fmt.Sprintf("%.1fs", seconds)
	}
	return fmt.Sprintf("%dm%ds", int(seconds)/60, int(seconds)%60)
}

func short(commit string) string {
	if len(commit) > 12 {
		return commit[:12]
	}
	return commit
}

type level string

const (
	levelDebug level = "debug"
	levelInfo  level = "info"
	levelWarn  level = "warn"
	levelError level = "error"
)

// logf writes progress and diagnostics to stderr, leaving stdout to `render`'s
// human output. Debug is off unless TESTREPORT_DEBUG is set: the per-file and
// per-log lines are what you want when a number looks wrong and noise
// otherwise.
func logf(l level, format string, args ...any) {
	if l == levelDebug && os.Getenv("TESTREPORT_DEBUG") == "" {
		return
	}
	fmt.Fprintf(os.Stderr, "testreport: %s: %s\n", l, fmt.Sprintf(format, args...))
}
