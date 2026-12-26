package main

import (
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const (
	recordedEvidenceDirectory = "testdata/modes"
	recordedHybridRun         = "release-hybrid-r1"
	recordedCompilationRun    = "release-compilation-r1"
	recordedEffectBytes       = 306
	recordedOwnedTasks        = 17
	recordedClaimsAccepted    = 23
)

func TestModesCatalogueRecordsEveryToolsNearestEquivalent(t *testing.T) {
	wide, _ := describeModesCell(wideCellName)
	chain, _ := describeModesCell(chainCellName)
	release, _ := describeModesCell(releaseCellName)
	narrow, _ := describeModesCell(narrowCellName)
	if narrow.Budget >= narrow.TaskCount || wide.Budget < wide.TaskCount || chain.Budget < chain.TaskCount {
		t.Fatal("only the narrow cell may run below its task count")
	}
	for _, expected := range []struct {
		cell   modesCell
		tool   string
		modes  []string
		reason string
	}{
		{wide, dispatTool, []string{compilationMode, interpretationMode, hybridMode, localMode}, ""},
		{wide, nxTool, []string{manualSplitMode, localMode}, ""},
		{chain, lernaTool, []string{serialMode, localMode}, ""},
		{release, nxTool, nil, "nx " + releaseComparisonModesReason},
		{wide, turboTool, []string{manualSplitMode, localMode}, ""},
		{chain, turboTool, []string{serialMode, localMode}, ""},
		{release, turboTool, nil, "turbo " + releaseComparisonModesReason},
		{wide, changesetsTool, nil, changesetsModesReason},
	} {
		modes, reason := modesFor(expected.cell, expected.tool, "")
		if !slices.Equal(modes, expected.modes) || reason != expected.reason {
			t.Errorf("%s %s: modes %v (%q), want %v (%q)", expected.cell.Name, expected.tool, modes, reason, expected.modes, expected.reason)
		}
	}
	if _, err := describeModesCell("faster"); err == nil {
		t.Fatal("an unknown cell was accepted")
	}
}

func TestRotatedModesStartEachRepetitionOneModeLater(t *testing.T) {
	modes := []string{compilationMode, interpretationMode, hybridMode}
	firsts := []string{}
	for repetition := 1; repetition <= len(modes); repetition++ {
		rotated := rotatedModes(modes, repetition)
		if len(rotated) != len(modes) {
			t.Fatalf("repetition %d lost a mode: %v", repetition, rotated)
		}
		firsts = append(firsts, rotated[0])
	}
	if !slices.Equal(firsts, modes) {
		t.Fatalf("every mode must open one repetition, got %v", firsts)
	}
}

func TestParseModesOptionsRefusesUnsafeSettings(t *testing.T) {
	for _, args := range [][]string{
		{"--repetitions", "0"}, {"--repetitions", "21"}, {"--run-timeout", "0s"}, {"--trial-id", "../escape"},
		{"--cell", "unknown"}, {"--tool", "make"}, {"--tool", "nx", "--mode", "hybrid"}, {"--tool", "turbo", "--mode", "compilation"},
		{"--cell", "ladder", "--tool", "nx", "--mode", "manual-split"}, {"--cell", "release", "--tool", "nx", "--mode", "serial"},
		{"--delivery", "remote-cache"}, {"--tool", "turbo", "--delivery", "mailbox"}, {"--tool", "nx", "--mode", "local", "--delivery", "remote-cache"},
		{"--cell", "release", "--tool", "turbo", "--delivery", "remote-cache"},
		{"--mode", "manual-split"}, {"extra"}, {"--runner", "bun"}, {"--tool", "turbo", "--runner", "direct"},
		{"--cell", "release", "--runner", "npm"}, {"--tool", "lerna", "--runner", "pnpm"},
	} {
		if _, err := parseModesOptions(args); err == nil {
			t.Errorf("mode cell options %v were accepted", args)
		}
	}
	settings, err := parseModesOptions([]string{"--cell", "release", "--tool", "dispat"})
	if err != nil || settings.Repetitions != defaultModesRepetitionsCount || !settings.Cell.IsRelease {
		t.Fatalf("defaults are not the documented ones: %+v %v", settings, err)
	}
}

func TestHoldTaskRecordsWallClockAndLeavesOutputs(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "repo", modesSpacePath, "p01")
	if err := os.MkdirAll(directory, directoryMode); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(directory, holdManifestFileName), heldManifest{Name: "p01", Version: "1.2.3"}); err != nil {
		t.Fatal(err)
	}
	records := filepath.Join(root, modesRecordsFileName)
	published := filepath.Join(root, modesPublishedDirectory)
	t.Setenv(holdRecordsEnvironment, records)
	t.Setenv(holdPublishedEnvironment, published)
	t.Setenv("EXPERIMENT_MODES_BUILD_HOLD_MS", "20")
	t.Setenv("DISPAT_EXECUTION_NODE", "modes-node-2")
	t.Setenv(holdPackageEnvironment, "")
	t.Chdir(directory)
	if err := holdTask(context.Background(), []string{holdBuildKind}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DISPAT_EXECUTION_NODE", "")
	t.Setenv("NX_AGENT_NAME", "")
	if err := holdTask(context.Background(), []string{holdPublishKind}); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(records)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeHoldRecords(content)
	if err != nil || len(decoded) != 2 {
		t.Fatalf("records %s: %v", content, err)
	}
	build, publish := decoded[0], decoded[1]
	if build.Kind != holdBuildKind || build.Node != "modes-node-2" || build.End-build.Start < 0.02 || build.Package != "p01" {
		t.Fatalf("build record does not describe a held build: %+v", build)
	}
	if publish.Node != holdOrchestratorNode || publish.Start < build.End || publish.Version != "1.2.3" {
		t.Fatalf("publish record does not follow its build on the orchestrator: %+v", publish)
	}
	if _, err := os.Stat(filepath.Join(root, "repo", artifactsDirectory, "p01", holdOutputFileName)); err != nil {
		t.Fatal("the build left no output where the tools expect it")
	}
	if _, err := os.Stat(filepath.Join(published, "p01@1.2.3")); err != nil {
		t.Fatal("the publish left no file in the destination")
	}
	t.Setenv("EXPERIMENT_MODES_SIGN_HOLD_MS", "-1")
	if holdTask(context.Background(), []string{holdSignKind}) == nil || holdTask(context.Background(), []string{"deploy"}) == nil {
		t.Fatal("a negative hold or an unknown kind was accepted")
	}
	t.Setenv(holdRecordsEnvironment, "")
	if holdTask(context.Background(), []string{holdBuildKind}) == nil {
		t.Fatal("a held task without a record file was accepted")
	}
}

// Every repetition must start from the same commits, or a plan digest that
// differs between modes could be the fixture's doing.
func TestModesFixtureIsIdenticalAcrossRepetitions(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	tools := t.TempDir()
	for _, expected := range []struct {
		cell string
		tool string
	}{{releaseCellName, dispatTool}, {chainCellName, dispatTool}, {wideCellName, nxTool}} {
		cell, _ := describeModesCell(expected.cell)
		root := filepath.Join(t.TempDir(), modesRunDirectoryName)
		heads := []string{}
		for range 2 {
			fixture, err := prepareModesFixture(context.Background(), modesFixtureRequest{Root: root, Cell: cell, Tool: expected.tool,
				Tools: tools, Output: io.Discard})
			if err != nil {
				t.Fatal(err)
			}
			head, err := exec.Command("git", "-C", fixture.Origin, "rev-parse", "main").Output()
			if err != nil {
				t.Fatal(err)
			}
			heads = append(heads, strings.TrimSpace(string(head)))
		}
		if heads[0] != heads[1] {
			t.Errorf("%s %s fixture changed between repetitions: %v", expected.cell, expected.tool, heads)
		}
	}
}

func readRecordedRun(t *testing.T, name string) modeRun {
	t.Helper()
	directory := filepath.Join(recordedEvidenceDirectory, name)
	var window modesWindow
	if err := readJSON(filepath.Join(directory, windowFileName), &window); err != nil {
		t.Fatal(err)
	}
	cell, _ := describeModesCell(releaseCellName)
	return measureModesRun(modesMeasurement{Directory: directory, Cell: cell, Tool: dispatTool, Run: modeRun{Repetition: 1}, Window: window})
}

func TestMeasureModesRunReadsRecordedReleaseEvidence(t *testing.T) {
	hybrid := readRecordedRun(t, recordedHybridRun)
	compilation := readRecordedRun(t, recordedCompilationRun)
	for _, run := range []modeRun{hybrid, compilation} {
		if run.Status != completedStatus || run.WallSeconds == nil || run.FirstTaskStartSeconds == nil || run.ExecutorsReadySeconds == nil {
			t.Fatalf("recorded run lost its figures: %+v", run)
		}
		if *run.ExecutorsReadySeconds <= 0 || *run.ExecutorsReadySeconds >= *run.FirstTaskStartSeconds || *run.FirstTaskStartSeconds >= *run.WallSeconds {
			t.Fatalf("executor startup, first task and window are out of order: %+v", run)
		}
		if len(run.HopSeconds) != releaseTaskCount-1 || len(run.OrderViolations) != 0 || len(run.Tasks) != releaseTaskCount*3 {
			t.Fatalf("recorded release lost its chain: hops %v, violations %v, %d tasks", run.HopSeconds, run.OrderViolations, len(run.Tasks))
		}
		if run.Counts == nil || run.Counts.PlansComputed[coordinatorRole] != 1 || sumCounts(run.Counts.RefsCreated) == 0 ||
			run.Counts.GitProcessesPerTask[coordinatorRole] <= 0 || *run.Counts.ExecutorOwnedTasks != recordedOwnedTasks {
			t.Fatalf("recorded counts are incomplete: %+v", run.Counts)
		}
	}
	if *hybrid.Counts.EffectCommandBytes != 0 || *hybrid.Counts.InterpretedSegmentTasks != recordedOwnedTasks {
		t.Fatalf("hybrid carrier exposed %d effect bytes over %d interpreted tasks", *hybrid.Counts.EffectCommandBytes, *hybrid.Counts.InterpretedSegmentTasks)
	}
	if *compilation.Counts.EffectCommandBytes != recordedEffectBytes || *compilation.Counts.InterpretedSegmentTasks != 0 {
		t.Fatalf("compilation carrier holds %d effect bytes, want %d", *compilation.Counts.EffectCommandBytes, recordedEffectBytes)
	}
	for _, run := range []modeRun{hybrid, compilation} {
		if *run.Counts.PreparationEvents != releaseTaskCount || *run.Counts.ClaimsAccepted != recordedClaimsAccepted {
			t.Fatalf("ledger counts lost the preparation events or claims: %+v", run.Counts)
		}
		if run.Counts.ClaimProposals != nil || run.Counts.ProposalsPerClaim != nil {
			t.Fatalf("a coordinator log without claim decisions yields no proposal figure, not a guess: %+v", run.Counts)
		}
	}
	if hybrid.PlanDigest == "" || hybrid.PlanDigest != compilation.PlanDigest {
		t.Fatal("the recorded modes did not fix the same plan")
	}
}

func completedRun(wall float64, digest string, effect int) modeRun {
	return modeRun{Repetition: 1, Status: completedStatus, WallSeconds: &wall, PlanDigest: digest,
		Counts: &modeCounts{EffectCommandBytes: &effect},
		Tasks:  []modeTask{{Package: "p01", Kind: holdBuildKind, Node: modesNodeNamePrefix + "1"}}}
}

func TestModesChecksNeverGateOnTime(t *testing.T) {
	release, _ := describeModesCell(releaseCellName)
	result := modesResult{RepetitionsPlanned: 1, Modes: []modeRecord{
		{Mode: compilationMode, Runs: []modeRun{completedRun(5, "plan", recordedEffectBytes)}},
		{Mode: interpretationMode, Runs: []modeRun{completedRun(500, "plan", recordedEffectBytes)}},
		{Mode: hybridMode, Runs: []modeRun{completedRun(5, "plan", 0)}},
	}}
	if checks := modesChecks(release, dispatTool, result); !areChecksHeld(checks) {
		t.Fatalf("a slower mode failed the cell: %+v", checks)
	}
	exposed := result
	exposed.Modes = slices.Clone(result.Modes)
	exposed.Modes[2] = modeRecord{Mode: hybridMode, Runs: []modeRun{completedRun(5, "plan", 1)}}
	if areChecksHeld(modesChecks(release, dispatTool, exposed)) {
		t.Fatal("hybrid exposing effect command bytes held")
	}
	replanned := result
	replanned.Modes = slices.Clone(result.Modes)
	replanned.Modes[1] = modeRecord{Mode: interpretationMode, Runs: []modeRun{completedRun(5, "other plan", recordedEffectBytes)}}
	if areChecksHeld(modesChecks(release, dispatTool, replanned)) {
		t.Fatal("different plans across modes held")
	}
	misplaced := completedRun(5, "plan", 0)
	misplaced.Tasks = append(misplaced.Tasks, modeTask{Package: "p01", Kind: holdSignKind, Node: modesNodeNamePrefix + "2"})
	moved := result
	moved.Modes = slices.Clone(result.Modes)
	moved.Modes[2] = modeRecord{Mode: hybridMode, Runs: []modeRun{misplaced}}
	if areChecksHeld(modesChecks(release, dispatTool, moved)) {
		t.Fatal("a first-only step on an executor held")
	}
}

// TestLocalModeIsTheSameFixtureOnOneMachine: the local baseline keeps the
// cell's packages, scripts and order, drops only the execution object and the
// placement, and gets the executors' slots together, so a distributed mode
// that loses to it loses to its own coordination and not to a larger budget.
func TestLocalModeIsTheSameFixtureOnOneMachine(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{wideCellName, narrowCellName, chainCellName, releaseCellName} {
		cell, _ := describeModesCell(name)
		fixture := newModesFixture(filepath.Join(root, name), cell)
		distributed := modesSweepConfiguration(fixture, cell)
		local := localModesConfiguration(modesSweepConfiguration(fixture, cell), cell)
		budget := any(executorCount * slotsPerExecutorCount)
		if cell.IsRelease {
			distributed = modesReleaseConfiguration(fixture, cell)
			local = localModesConfiguration(modesReleaseConfiguration(fixture, cell), cell)
			budget = []int{executorCount * slotsPerExecutorCount}
		}
		if _, isDistributed := local[modesExecutionKey]; isDistributed || local[modesPlacementKey] != nil {
			t.Errorf("%s: the local configuration still distributes: %v", name, local)
		}
		if fmt.Sprint(local[modesBudgetKey]) != fmt.Sprint(budget) {
			t.Errorf("%s: local budget %v, want the executors' %v slots", name, local[modesBudgetKey], budget)
		}
		packages := local[modesPackagesKey].(map[string]any)
		if len(packages) != len(distributed[modesPackagesKey].(map[string]any)) || len(packages) != cell.TaskCount {
			t.Errorf("%s: the local run has %d packages, the cell %d", name, len(packages), cell.TaskCount)
		}
		for packageName, entry := range packages {
			if entry.(map[string]any)[modesPlacementKey] != nil {
				t.Errorf("%s: package %s keeps a placement locally", name, packageName)
			}
		}
		assignments := comparisonWaves(fixture, cell, localMode)[0]
		if len(assignments) != 1 || len(assignments[0].Packages) != cell.TaskCount || assignments[0].Slots != executorCount*slotsPerExecutorCount {
			t.Errorf("%s: the comparison tools' local run is %+v", name, assignments)
		}
		if command := comparisonCommand(nxTool, assignments[0], noDelivery); !slices.Contains(command.Args, "--parallel=2") {
			t.Errorf("%s: nx runs locally with %v", name, command.Args)
		}
		if command := comparisonCommand(lernaTool, assignments[0], noDelivery); !slices.Contains(command.Args, "--concurrency=2") {
			t.Errorf("%s: lerna runs locally with %v", name, command.Args)
		}
		if command := comparisonCommand(turboTool, assignments[0], noDelivery); !slices.Contains(command.Args, "--concurrency=2") {
			t.Errorf("%s: turbo runs locally with %v", name, command.Args)
		}
	}
	wide, _ := describeModesCell(wideCellName)
	onOneMachine := completedRun(1, "", 0)
	onOneMachine.Tasks[0].Node = holdOrchestratorNode
	result := modesResult{RepetitionsPlanned: 1, Modes: []modeRecord{
		{Mode: compilationMode, Runs: []modeRun{completedRun(5, "plan", 0)}},
		{Mode: localMode, Runs: []modeRun{onOneMachine}},
	}}
	if checks := modesChecks(wide, dispatTool, result); !areChecksHeld(checks) {
		t.Fatalf("a local run on the first node failed the cell: %+v", checks)
	}
	offExecutor := result
	offExecutor.Modes = slices.Clone(result.Modes)
	offExecutor.Modes[0] = modeRecord{Mode: compilationMode, Runs: []modeRun{onOneMachine}}
	if areChecksHeld(modesChecks(wide, dispatTool, offExecutor)) {
		t.Fatal("a distributed build off the named executors held")
	}
}

func TestFailedRepetitionKeepsNoDurationAndIsExcluded(t *testing.T) {
	directory := t.TempDir()
	cell, _ := describeModesCell(wideCellName)
	window := modesWindow{Status: modesTimeoutStatus, Reason: "the repetition did not finish", Exit: 1, Nodes: []string{"modes-node-1", "modes-node-2"}}
	run := measureModesRun(modesMeasurement{Directory: directory, Cell: cell, Tool: dispatTool, Run: modeRun{Repetition: 2}, Window: window})
	if run.Status != modesTimeoutStatus || run.WallSeconds != nil || run.FirstTaskStartSeconds != nil || run.Reason == "" {
		t.Fatalf("a timed-out repetition carries a duration or lost its reason: %+v", run)
	}
	summary := summarizeRuns([]modeRun{completedRun(3, "plan", 0), run, completedRun(5, "plan", 0)})
	if summary.Samples != 2 || summary.Excluded != 1 || summary.WallSeconds.Median != 4 || summary.WallSeconds.Minimum != 3 || summary.WallSeconds.Maximum != 5 {
		t.Fatalf("summary did not exclude the failed repetition: %+v", summary)
	}
	result := modesResult{RepetitionsPlanned: 2, Modes: []modeRecord{{Mode: compilationMode, Runs: []modeRun{completedRun(3, "plan", 0), run}}}}
	if areChecksHeld(modesChecks(cell, dispatTool, result)) {
		t.Fatal("a cell with a timed-out repetition held")
	}
}

func TestOrderViolationsNameAChainTheToolDidNotSee(t *testing.T) {
	chain, _ := describeModesCell(chainCellName)
	tasks := []modeTask{}
	for index := range chain.TaskCount {
		tasks = append(tasks, modeTask{Package: modesPackageName(index), Kind: holdBuildKind, StartSeconds: 1, EndSeconds: 1.1})
	}
	if violations := orderViolations(chain, tasks); len(violations) != chain.TaskCount-1 {
		t.Fatalf("parallel builds of a chain were not reported: %v", violations)
	}
	wide, _ := describeModesCell(wideCellName)
	if violations := orderViolations(wide, tasks); len(violations) != 0 {
		t.Fatalf("independent builds were reported as violations: %v", violations)
	}
}

func TestLedgerBatchSkipsTheSeedAndReadsEveryEvent(t *testing.T) {
	event := `{"run":"r","event":{"kind":"frame-ready","task":"p01:run"}}`
	batch := "aaaa missing\n" + "bbbb blob " + strconv.Itoa(len(event)) + "\n" + event + "\n"
	events, err := decodeLedgerBatch([]byte(batch))
	if err != nil || len(events) != 1 || events[0].Kind != frameReadyEventKind || events[0].Task != "p01:run" {
		t.Fatalf("ledger batch read as %+v, %v", events, err)
	}
	if _, err := decodeLedgerBatch([]byte("bbbb blob 999\n{}\n")); err == nil {
		t.Fatal("a truncated batch was accepted")
	}
}

func TestCountGitProcessesNamesSubcommands(t *testing.T) {
	events := []map[string]any{
		{"event": "version"}, {"event": "start", "argv": []string{"git", "-c", "core.x=1", "-C", "/repo", "ls-remote", "origin"}},
		{"event": "start", "argv": []string{"/usr/lib/git-core/git-remote-https", "origin"}},
		{"event": "start", "argv": []string{"git", "--git-dir", "/repo/.git", "push"}}, {"event": "exit"},
	}
	content := []byte{}
	for _, event := range events {
		line, _ := json.Marshal(event)
		content = append(append(content, line...), '\n')
	}
	count := countGitProcesses(content)
	if count.Total != 3 || count.BySubcommand["ls-remote"] != 1 || count.BySubcommand["git-remote-https"] != 1 || count.BySubcommand["push"] != 1 {
		t.Fatalf("git processes were miscounted: %+v", count)
	}
}

// The campaign's enumeration is a script in the harness configuration; it
// must name only catalogued cells and tools, and run the narrow cell, the
// shape that used to stall, for dispat. Its gate scope, the candidate lanes',
// keeps every dispat line and drops only comparison cells.
func TestModeCampaignEnumeratesTheCatalogue(t *testing.T) {
	content, err := os.ReadFile(filepath.Join("..", "..", "tests", "experiments", "dispat.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var configuration struct {
		Scripts map[string]string `yaml:"scripts"`
	}
	if err := yaml.Unmarshal(content, &configuration); err != nil {
		t.Fatal(err)
	}
	script := configuration.Scripts["mode-cells"]
	seen := modeCampaignLines(t, script, "")
	if full := modeCampaignLines(t, script, "full"); len(full) != len(seen) {
		t.Fatalf("the full scope lists %d lines, the default %d", len(full), len(seen))
	}
	gate := modeCampaignLines(t, script, "gate")
	for line := range seen {
		fields := strings.Fields(line)
		isGated := fields[1] == dispatTool || fields[1] == changesetsTool || fields[0] == releaseCellName ||
			fields[0] == wideCellName || fields[0] == chainCellName
		if gate[line] != isGated {
			t.Errorf("the gate scope lists %q: %v, want %v", line, gate[line], isGated)
		}
	}
	if len(gate) > len(seen) {
		t.Errorf("the gate scope lists lines the full campaign does not")
	}
	if !strings.Contains(configuration.Scripts["candidate-modes"], "EXPERIMENTS_MODES_SCOPE=${EXPERIMENTS_MODES_SCOPE:-gate}") {
		t.Error("the candidate lanes' campaign must run the gate scope by default")
	}
	command := exec.Command("sh", "-c", script)
	command.Env = append(os.Environ(), "EXPERIMENTS_MODES_SCOPE=everything")
	if err := command.Run(); err == nil {
		t.Error("an unknown campaign scope was accepted")
	}
	for _, cell := range []string{wideCellName, chainCellName, releaseCellName} {
		for _, tool := range []string{dispatTool, nxTool, lernaTool, turboTool, changesetsTool} {
			if !seen[cell+" "+tool] {
				t.Errorf("the mode campaign leaves out %s %s", cell, tool)
			}
		}
	}
	if !seen[narrowCellName+" "+dispatTool] {
		t.Errorf("the mode campaign leaves out %s %s", narrowCellName, dispatTool)
	}
	image, err := os.ReadFile(filepath.Join("..", "..", "tests", "experiments", "Dockerfile.modes"))
	if err != nil || !strings.Contains(string(image), `ENTRYPOINT ["llvmexperiment", "modes"]`) {
		t.Fatal("the mode image must enter the harness's modes command")
	}
}

// modeCampaignLines runs the campaign's enumeration in one scope, the default
// where scope is empty, and answers its `<cell> <tool>` lines, each known to
// the harness and listed once.
func modeCampaignLines(t *testing.T, script, scope string) map[string]bool {
	t.Helper()
	command := exec.Command("sh", "-c", script)
	command.Env = append(os.Environ(), "EXPERIMENTS_MODES_SCOPE="+scope)
	output, err := command.Output()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			t.Fatalf("mode campaign line %q is not `<cell> <tool>`", line)
		}
		if _, err := parseModesOptions([]string{"--cell", fields[0], "--tool", fields[1]}); err != nil || seen[line] {
			t.Fatalf("mode campaign line %q is unknown or repeated: %v", line, err)
		}
		seen[line] = true
	}
	return seen
}

// decisionLine is one of the first node's claim decision lines.
func decisionLine(message, proposal string) stampedLine {
	return stampedLine{Fields: map[string]any{"message": message, proposalLogField: proposal}}
}

// TestClaimProposalsCountEveryDecidedProposalOnce: proposals per accepted
// claim count what the first node decided, a not-ready refusal the ledger
// does not record included and a proposal sent again counted once, and never
// count a preparation event. A run in which each task was prepared ahead and
// proposed once reports 1, whatever its preparation events.
func TestClaimProposalsCountEveryDecidedProposalOnce(t *testing.T) {
	accepted, preparations := 6, 6
	once := &modeCounts{ClaimsAccepted: &accepted, PreparationEvents: &preparations}
	lines := []stampedLine{}
	for task := range accepted {
		lines = append(lines, decisionLine(claimAcceptedMessage, fmt.Sprintf("p%d", task)))
	}
	countClaimProposals(lines, once)
	if *once.ClaimProposals != accepted || *once.ProposalsPerClaim != 1 {
		t.Fatalf("one proposal per claim reported as %d proposals, %v per claim", *once.ClaimProposals, *once.ProposalsPerClaim)
	}

	two := 2
	refusedFirst := &modeCounts{ClaimsAccepted: &two}
	countClaimProposals([]stampedLine{
		decisionLine(claimRefusedMessage, "not-ready"), decisionLine(claimAcceptedMessage, "second"),
		decisionLine(claimAcceptedMessage, "other"), decisionLine(claimAcceptedMessage, "other"),
		{Fields: map[string]any{"message": "plan fixed"}},
	}, refusedFirst)
	if *refusedFirst.ClaimProposals != 3 || *refusedFirst.ProposalsPerClaim != 1.5 {
		t.Fatalf("got %d proposals, %v per claim; want 3 and 1.5", *refusedFirst.ClaimProposals, *refusedFirst.ProposalsPerClaim)
	}
}

// continuationLine is one of the first node's continuation decision lines,
// which name the claimed task and its node and no proposal.
func continuationLine(message, task string) stampedLine {
	return stampedLine{Fields: map[string]any{"message": message, taskLogField: task, workerLogField: "node-1"}}
}

// TestClaimProposalsCountContinuations: a claim the first node granted as a
// continuation is one decided proposal. A chain whose first task is proposed
// and whose others are continuations reports 1 (it reported 1/12, which the
// report refuses), a refused continuation adds its proposal, and an admission
// whose settlement was not written, refused after it, is still one.
func TestClaimProposalsCountContinuations(t *testing.T) {
	chain := []stampedLine{decisionLine(claimAcceptedMessage, "first")}
	for task := 1; task < 12; task++ {
		chain = append(chain, continuationLine(continuationAdmittedMessage, fmt.Sprintf("p%d", task)))
	}
	refused := []stampedLine{
		decisionLine(claimAcceptedMessage, "first"), continuationLine(continuationRefusedMessage, "p1"),
		decisionLine(claimAcceptedMessage, "again"),
	}
	fellBack := []stampedLine{
		decisionLine(claimAcceptedMessage, "first"), continuationLine(continuationAdmittedMessage, "p1"),
		continuationLine(continuationRefusedMessage, "p1"), decisionLine(claimAcceptedMessage, "again"),
	}
	for _, row := range []struct {
		name                               string
		lines                              []stampedLine
		accepted, proposals, continuations int
	}{
		{"a chain of continuations", chain, 12, 12, 11},
		{"a refused continuation", refused, 2, 3, 1},
		{"an admission that was not written", fellBack, 2, 3, 1},
	} {
		t.Run(row.name, func(t *testing.T) {
			counts := &modeCounts{ClaimsAccepted: &row.accepted}
			countClaimProposals(row.lines, counts)
			if *counts.ClaimProposals != row.proposals || *counts.ContinuationProposals != row.continuations {
				t.Fatalf("got %d proposals, %d continuations; want %d and %d", *counts.ClaimProposals,
					*counts.ContinuationProposals, row.proposals, row.continuations)
			}
			if want := float64(row.proposals) / float64(row.accepted); *counts.ProposalsPerClaim != want {
				t.Fatalf("got %v proposals per claim, want %v", *counts.ProposalsPerClaim, want)
			}
		})
	}
}

// readProductText is the string constants a product source file declares, by
// name. The execution package is internal to its module, so the harness
// cannot import them.
func readProductText(t *testing.T, name string) map[string]string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", "..", "services", "dispat", "internal", "execution", name), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	constants := map[string]string{}
	ast.Inspect(file, func(node ast.Node) bool {
		declared, isValue := node.(*ast.ValueSpec)
		if !isValue || len(declared.Names) != len(declared.Values) {
			return true
		}
		for index, value := range declared.Values {
			literal, isLiteral := value.(*ast.BasicLit)
			if !isLiteral || literal.Kind != token.STRING {
				continue
			}
			if text, err := strconv.Unquote(literal.Value); err == nil {
				constants[declared.Names[index].Name] = text
			}
		}
		return true
	})
	return constants
}

// TestClaimDecisionLinesAreTheProducts holds the log text the harness counts
// proposals by to the product's own constants: a line reworded in the product
// alone would leave its proposals uncounted, which shows only as a figure
// below one proposal per accepted claim.
func TestClaimDecisionLinesAreTheProducts(t *testing.T) {
	log, continuation := readProductText(t, "choreography_log.go"), readProductText(t, "choreography_continuation_broker.go")
	for _, row := range []struct {
		constants     map[string]string
		product, want string
	}{
		{log, "choreographyClaimAcceptedMessage", claimAcceptedMessage},
		{log, "choreographyClaimRefusedMessage", claimRefusedMessage},
		{log, "ChoreographyProposalLogField", proposalLogField},
		{log, "ChoreographyTaskLogField", taskLogField},
		{log, "ChoreographyWorkerLogField", workerLogField},
		{continuation, "choreographyContinuationAdmittedMessage", continuationAdmittedMessage},
		{continuation, "choreographyContinuationDeclinedMessage", continuationRefusedMessage},
	} {
		if got, isDeclared := row.constants[row.product]; !isDeclared || got != row.want {
			t.Errorf("the harness counts %q, the product's %s is %q (declared: %v)", row.want, row.product, got, isDeclared)
		}
	}
}

// TestNewCellsGiveEachToolItsStaticSplits: the skew cell sets dispat's
// dynamic claiming beside the three splits a user writes without a
// coordinator, and the ladder beside level-by-level waves and one executor,
// so a cell dispat wins is never won against a split nobody would write.
func TestNewCellsGiveEachToolItsStaticSplits(t *testing.T) {
	skew, _ := describeModesCell(skewCellName)
	ladder, _ := describeModesCell(ladderCellName)
	long, _ := describeModesCell(longCellName)
	for _, expected := range []struct {
		cell  modesCell
		tool  string
		modes []string
	}{
		{skew, dispatTool, []string{compilationMode, interpretationMode, hybridMode, localMode}},
		{skew, nxTool, []string{manualSplitMode, bestSplitMode, localMode}},
		{long, lernaTool, []string{manualSplitMode, localMode}},
		{ladder, nxTool, []string{wavesMode, serialMode, localMode}},
	} {
		modes, reason := modesFor(expected.cell, expected.tool, "")
		if !slices.Equal(modes, expected.modes) || reason != "" {
			t.Errorf("%s %s: modes %v (%q), want %v", expected.cell.Name, expected.tool, modes, reason, expected.modes)
		}
	}
	fixture := newModesFixture(t.TempDir(), skew)
	loads := func(mode string) []int {
		totals := []int{}
		for _, assignment := range comparisonWaves(fixture, skew, mode)[0] {
			total := 0
			for _, name := range assignment.Packages {
				index := slices.Index(fixture.Packages, name)
				total += buildHoldOf(skew, index)
			}
			totals = append(totals, total)
		}
		return totals
	}
	if got := loads(manualSplitMode); !slices.Equal(got, []int{8600, 800}) {
		t.Errorf("the split by package order holds %v ms per executor", got)
	}
	if got := loads(roundRobinMode); !slices.Equal(got, []int{4700, 4700}) {
		t.Errorf("the split by turns holds %v ms per executor", got)
	}
	if got := loads(bestSplitMode); !slices.Equal(got, []int{4700, 4700}) {
		t.Errorf("the split by known durations holds %v ms per executor", got)
	}
	turns, durations := comparisonWaves(fixture, skew, roundRobinMode)[0], comparisonWaves(fixture, skew, bestSplitMode)[0]
	for index := range turns {
		if !slices.Equal(turns[index].Packages, durations[index].Packages) {
			t.Errorf("in skew round-robin gives executor %d %v and best-split %v, so the cell must run both", index+1, turns[index].Packages, durations[index].Packages)
		}
	}
	ladderFixture := newModesFixture(t.TempDir(), ladder)
	waves := comparisonWaves(ladderFixture, ladder, wavesMode)
	if len(waves) != ladderLevelCount {
		t.Fatalf("the ladder ran in %d waves, want one per level", len(waves))
	}
	for level, wave := range waves {
		if len(wave) != ladderWidthCount || len(wave[0].Packages) != 1 || wave[0].Node.Name == wave[1].Node.Name {
			t.Errorf("wave %d does not give one package to each executor: %+v", level, wave)
		}
	}
	if providers := providersOf(ladder, 2); !slices.Equal(providers, []string{"p01", "p02"}) {
		t.Errorf("a ladder package waits for %v, want the whole level before it", providers)
	}
	if modesTarget(modesFixtureRequest{Cell: ladder, Mode: wavesMode}).DependsOn != nil || modesTarget(modesFixtureRequest{Cell: ladder, Mode: serialMode}).DependsOn == nil {
		t.Error("only waves may leave the order to the harness")
	}
	early := []modeTask{{Package: "p02", Kind: holdBuildKind, StartSeconds: 0, EndSeconds: 1},
		{Package: "p03", Kind: holdBuildKind, StartSeconds: 0.5, EndSeconds: 1.5}}
	if violations := orderViolations(ladder, early); !slices.Contains(violations, "p03 build before p02 build") {
		t.Errorf("a ladder build before one of its providers ended passed: %v", violations)
	}
}

// TestHoldReadsAPackagesOwnDuration: a package that states its own build
// duration holds for it, whatever the cell's single duration says.
func TestHoldReadsAPackagesOwnDuration(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "repo", modesSpacePath, "p01")
	if err := os.MkdirAll(directory, directoryMode); err != nil {
		t.Fatal(err)
	}
	own := 60
	if err := writeJSON(filepath.Join(directory, holdManifestFileName), heldManifest{Name: "p01", Version: "1.0.0", BuildHoldMilliseconds: &own}); err != nil {
		t.Fatal(err)
	}
	records := filepath.Join(root, modesRecordsFileName)
	t.Setenv(holdRecordsEnvironment, records)
	t.Setenv("EXPERIMENT_MODES_BUILD_HOLD_MS", "0")
	t.Setenv(holdPackageEnvironment, "")
	t.Chdir(directory)
	if err := holdTask(context.Background(), []string{holdBuildKind}); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(records)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeHoldRecords(content)
	if err != nil || len(decoded) != 1 || decoded[0].End-decoded[0].Start < 0.06 {
		t.Fatalf("the build did not hold for its own 60 ms: %+v %v", decoded, err)
	}
}

// TestChainsCellKeepsEveryChainOnOneExecutor: a static split of the chains
// cell that cut a chain would make Nx build the provider again on the
// consumer's executor; the splits deal whole chains, and waves run one depth
// at a time.
func TestChainsCellKeepsEveryChainOnOneExecutor(t *testing.T) {
	chains, err := describeModesCell(chainsCellName)
	if err != nil || chains.TaskCount != 19 || !isDependentShape(chains) {
		t.Fatalf("chains cell %+v, %v", chains, err)
	}
	if providers := providersOf(chains, 7); providers != nil {
		t.Errorf("the head of the 8-build chain depends on %v", providers)
	}
	if providers := providersOf(chains, 14); !slices.Equal(providers, []string{"p14"}) {
		t.Errorf("the tail of the 8-build chain depends on %v", providers)
	}
	modes, _ := modesFor(chains, nxTool, "")
	if !slices.Equal(modes, []string{manualSplitMode, roundRobinMode, bestSplitMode, wavesMode, localMode}) {
		t.Errorf("chains modes %v", modes)
	}
	fixture := newModesFixture(t.TempDir(), chains)
	for mode, want := range map[string][]int{manualSplitMode: {11250, 1000}, roundRobinMode: {4250, 8000}, bestSplitMode: {6250, 6000}} {
		owner := map[string]int{}
		totals := []int{}
		for node, assignment := range comparisonWaves(fixture, chains, mode)[0] {
			total := 0
			for _, name := range assignment.Packages {
				owner[name] = node
				total += buildHoldOf(chains, slices.Index(fixture.Packages, name))
			}
			totals = append(totals, total)
		}
		if !slices.Equal(totals, want) {
			t.Errorf("%s holds %v ms per executor, want %v", mode, totals, want)
		}
		for index, name := range fixture.Packages {
			for _, provider := range providersOf(chains, index) {
				if owner[provider] != owner[name] {
					t.Errorf("%s splits %s from its provider %s", mode, name, provider)
				}
			}
		}
	}
	if waves := comparisonWaves(fixture, chains, wavesMode); len(waves) != 8 || len(waves[0]) != 2 {
		t.Errorf("chains ran in %d waves, want one per depth of the 8-build chain", len(waves))
	}
}

// TestTurboRunsEveryCellAsNxDoes: Turborepo has no distributed executor, so
// every cell gives it the static splits and the local run it gives Nx, and the
// release cell the same unsupported reason under its own name.
func TestTurboRunsEveryCellAsNxDoes(t *testing.T) {
	for _, name := range []string{wideCellName, chainCellName, releaseCellName, narrowCellName, skewCellName, longCellName, ladderCellName, chainsCellName} {
		cell, err := describeModesCell(name)
		if err != nil {
			t.Fatal(err)
		}
		nxModes, nxReason := modesFor(cell, nxTool, "")
		turboModes, turboReason := modesFor(cell, turboTool, "")
		if !slices.Equal(turboModes, nxModes) || strings.TrimPrefix(turboReason, turboTool) != strings.TrimPrefix(nxReason, nxTool) {
			t.Errorf("%s: turbo runs %v (%q), nx %v (%q)", name, turboModes, turboReason, nxModes, nxReason)
		}
	}
	if _, err := parseModesOptions([]string{"--cell", ladderCellName, "--tool", turboTool}); err != nil {
		t.Fatalf("a turbo cell was refused: %v", err)
	}
}

// TestTurboCommandRunsTheAssignmentUncached: one turbo run per executor
// checkout, a filter per assigned package, the executor's slots, no cache, and
// the environment passed whole so the held task finds its record file.
func TestTurboCommandRunsTheAssignmentUncached(t *testing.T) {
	node := nodeFixture{Name: modesNodeNamePrefix + "1", Root: "/work/run/" + modesNodeNamePrefix + "1"}
	command := comparisonCommand(turboTool, comparisonAssignment{Node: node, Packages: []string{"p01", "p03"}, Slots: slotsPerExecutorCount}, harnessDelivery)
	want := []string{"run", buildScriptName, "--concurrency=1", "--cache=local:,remote:", "--env-mode=loose", "--ui=stream",
		"--log-order=stream", "--no-update-notifier", "--filter=p01", "--filter=p03"}
	if command.Name != turboTool || command.Dir != node.Root || !slices.Equal(command.Args, want) {
		t.Fatalf("turbo runs %s %v in %s, want turbo %v in %s", command.Name, command.Args, command.Dir, want, node.Root)
	}
	if environment := modesEnvironment(modesFixture{}, modesCell{}, "secret", harnessDelivery); !slices.Contains(environment, "TURBO_TELEMETRY_DISABLED=1") {
		t.Fatalf("turbo runs with telemetry: %v", environment)
	}
}

// TestTurboFixtureWritesOnlyWhatTurborepoNeeds: the workspace manifest names
// its package manager and turbo.json holds one uncached build task that waits
// for its providers' builds, except in waves; no Nx or Lerna file is written,
// and the Nx fixture gains neither the field nor the file.
func TestTurboFixtureWritesOnlyWhatTurborepoNeeds(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	chain, _ := describeModesCell(chainCellName)
	ladder, _ := describeModesCell(ladderCellName)
	for _, row := range []struct {
		cell      modesCell
		mode      string
		dependsOn []string
	}{
		{chain, serialMode, []string{"^" + buildScriptName}},
		{ladder, wavesMode, nil},
	} {
		fixture, err := prepareModesFixture(context.Background(), modesFixtureRequest{Root: filepath.Join(t.TempDir(), modesRunDirectoryName),
			Cell: row.cell, Tool: turboTool, Mode: row.mode, Tools: t.TempDir(), Output: io.Discard})
		if err != nil {
			t.Fatal(err)
		}
		var root modesPackageManifest
		if err := readJSON(filepath.Join(fixture.Coordinator, holdManifestFileName), &root); err != nil || root.PackageManager != turboPackageManager {
			t.Errorf("%s: the workspace manifest names package manager %q: %v", row.cell.Name, root.PackageManager, err)
		}
		var configuration turboConfiguration
		if err := readJSON(filepath.Join(fixture.Coordinator, turboConfigurationFileName), &configuration); err != nil {
			t.Fatal(err)
		}
		task, isDeclared := configuration.Tasks[buildScriptName]
		if len(configuration.Tasks) != 1 || !isDeclared || task.Cache || !slices.Equal(task.DependsOn, row.dependsOn) {
			t.Errorf("%s %s: turbo.json tasks %+v, want one uncached build depending on %v", row.cell.Name, row.mode, configuration.Tasks, row.dependsOn)
		}
		for _, name := range []string{"nx.json", "lerna.json"} {
			if _, err := os.Stat(filepath.Join(fixture.Coordinator, name)); err == nil {
				t.Errorf("%s: the turbo fixture writes %s", row.cell.Name, name)
			}
		}
		var manifest modesPackageManifest
		if err := readJSON(filepath.Join(fixture.Coordinator, modesSpacePath, fixture.Packages[ladderWidthCount], holdManifestFileName), &manifest); err != nil {
			t.Fatal(err)
		}
		if manifest.NX != nil || manifest.Scripts[buildScriptName] != fmt.Sprintf(modesHoldCommandFormat, holdBuildKind) || len(manifest.Dependencies) == 0 {
			t.Errorf("%s: a turbo package manifest is %+v", row.cell.Name, manifest)
		}
		if _, err := os.Lstat(filepath.Join(fixture.Nodes[0].Root, "node_modules")); err != nil {
			t.Errorf("%s: the executor checkout has no tools: %v", row.cell.Name, err)
		}
	}
	nx, err := prepareModesFixture(context.Background(), modesFixtureRequest{Root: filepath.Join(t.TempDir(), modesRunDirectoryName),
		Cell: chain, Tool: nxTool, Mode: serialMode, Tools: t.TempDir(), Output: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(nx.Coordinator, holdManifestFileName))
	if err != nil || strings.Contains(string(content), "packageManager") {
		t.Errorf("the nx workspace manifest changed: %s %v", content, err)
	}
	if _, err := os.Stat(filepath.Join(nx.Coordinator, turboConfigurationFileName)); err == nil {
		t.Error("the nx fixture writes turbo.json")
	}
}

// TestModesFixtureNamesItsMailboxByPath: the coordinator's links and every
// node's configuration name the mailbox by its absolute path, which dispat
// reads and writes in place, rather than by a file:// URL, which it reaches
// through the Git transport.
func TestModesFixtureNamesItsMailboxByPath(t *testing.T) {
	cell, _ := describeModesCell(wideCellName)
	fixture := newModesFixture(t.TempDir(), cell)
	if !filepath.IsAbs(fixture.Origin) {
		t.Fatalf("the mailbox path %s is not absolute", fixture.Origin)
	}
	settings := modesExecutionSettings(fixture)
	for _, link := range settings["choreographers"].([]map[string]string) {
		if link["endpoint"] != fixture.Origin {
			t.Errorf("link %s reaches %s, not %s", link["name"], link["endpoint"], fixture.Origin)
		}
	}
	if err := writeModesNodeConfigurations(fixture); err != nil {
		t.Fatal(err)
	}
	for _, node := range fixture.Nodes {
		var configuration struct {
			Execution struct {
				Endpoint string `json:"endpoint"`
			} `json:"execution"`
		}
		if err := readJSON(filepath.Join(node.Root, modesConfigurationFileName), &configuration); err != nil {
			t.Fatal(err)
		}
		if configuration.Execution.Endpoint != fixture.Origin {
			t.Errorf("node %s reads %s, not %s", node.Name, configuration.Execution.Endpoint, fixture.Origin)
		}
	}
}

// TestEveryToolRunsTheSameCommandLineAndItsCheapestStart: every shared cell
// runs dispat's compilation through `npm run build` beside its direct script,
// and wide the other two modes too; every Nx and Turborepo split that was the
// tool's fastest, and its local run, run through `npm run build` and through
// the tool's cheapest start, and the slower splits through `npm run build`
// alone. Lerna, which runs its tasks through Nx, keeps `npm run build`. The
// release and the narrow cell keep each tool's default alone, and a requested
// runner is the only one.
func TestEveryToolRunsTheSameCommandLineAndItsCheapestStart(t *testing.T) {
	cellOf := func(name string) modesCell {
		cell, err := describeModesCell(name)
		if err != nil {
			t.Fatal(err)
		}
		return cell
	}
	allDispat := []string{compilationMode, interpretationMode, hybridMode, localMode}
	for _, expected := range []struct {
		cell, tool, requested string
		modes                 []string
		rows                  []modesRow
	}{
		{wideCellName, dispatTool, "", allDispat, []modesRow{{compilationMode, directRunner, mailboxDelivery}, {compilationMode, npmRunner, mailboxDelivery},
			{interpretationMode, directRunner, mailboxDelivery}, {interpretationMode, npmRunner, mailboxDelivery}, {hybridMode, directRunner, mailboxDelivery}, {hybridMode, npmRunner, mailboxDelivery}, {localMode, directRunner, noDelivery}}},
		{longCellName, dispatTool, "", allDispat, []modesRow{{compilationMode, directRunner, mailboxDelivery}, {compilationMode, npmRunner, mailboxDelivery},
			{interpretationMode, directRunner, mailboxDelivery}, {hybridMode, directRunner, mailboxDelivery}, {localMode, directRunner, noDelivery}}},
		{releaseCellName, dispatTool, "", allDispat, []modesRow{{compilationMode, directRunner, mailboxDelivery}, {interpretationMode, directRunner, mailboxDelivery},
			{hybridMode, directRunner, mailboxDelivery}, {localMode, directRunner, noDelivery}}},
		{narrowCellName, dispatTool, "", []string{compilationMode}, []modesRow{{compilationMode, directRunner, mailboxDelivery}}},
		{wideCellName, turboTool, "", []string{manualSplitMode, localMode}, []modesRow{{manualSplitMode, npmRunner, harnessDelivery}, {manualSplitMode, bunRunner, harnessDelivery},
			{localMode, npmRunner, noDelivery}, {localMode, bunRunner, noDelivery}, {manualSplitMode, bunRunner, remoteCacheDelivery}}},
		{chainCellName, nxTool, "", []string{serialMode, localMode}, []modesRow{{serialMode, npmRunner, harnessDelivery}, {serialMode, directRunner, harnessDelivery},
			{localMode, npmRunner, noDelivery}, {localMode, directRunner, noDelivery}, {serialMode, directRunner, remoteCacheDelivery}}},
		{ladderCellName, turboTool, "", []string{wavesMode, serialMode}, []modesRow{{wavesMode, npmRunner, harnessDelivery}, {wavesMode, bunRunner, harnessDelivery}, {serialMode, npmRunner, harnessDelivery},
			{wavesMode, bunRunner, remoteCacheDelivery}}},
		{ladderCellName, lernaTool, "", []string{wavesMode}, []modesRow{{wavesMode, npmRunner, harnessDelivery}}},
		{wideCellName, turboTool, pnpmRunner, []string{manualSplitMode, localMode}, []modesRow{{manualSplitMode, pnpmRunner, harnessDelivery}, {localMode, pnpmRunner, noDelivery}}},
	} {
		rows := modesRowsFor(modesRowsSelection{Cell: cellOf(expected.cell), Tool: expected.tool, Modes: expected.modes, Runner: expected.requested})
		if !slices.Equal(rows, expected.rows) {
			t.Errorf("%s %s %q: rows %v, want %v", expected.cell, expected.tool, expected.requested, rows, expected.rows)
		}
	}
	for _, cell := range []string{wideCellName, chainCellName, skewCellName, longCellName, ladderCellName, chainsCellName} {
		if !slices.Contains(runnersFor(cellOf(cell), dispatTool, compilationMode, ""), npmRunner) {
			t.Errorf("%s runs no dispat compilation through npm run build", cell)
		}
	}
	if rowName(dispatTool, modesRow{compilationMode, directRunner, mailboxDelivery}) != compilationMode ||
		rowName(turboTool, modesRow{manualSplitMode, npmRunner, harnessDelivery}) != manualSplitMode ||
		rowName(dispatTool, modesRow{compilationMode, npmRunner, mailboxDelivery}) != "compilation-npm" {
		t.Error("a default runner's evidence must keep the mode's own name and another runner's must name it")
	}
}

// TestPackageScriptFixturesRunTheSameCommandLine: dispat's package-script
// fixture starts every build with `npm run build` of the package script that
// holds it, below the same workspace manifest the Nx and Lerna fixtures
// write; its direct fixture writes neither. Turborepo's runners name their
// package manager, pnpm with its workspace file; Nx's and Lerna's direct
// fixture runs the hold through run-commands in the package's folder and
// keeps the script Lerna selects packages by.
func TestPackageScriptFixturesRunTheSameCommandLine(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	hold := fmt.Sprintf(modesHoldCommandFormat, holdBuildKind)
	wide, _ := describeModesCell(wideCellName)
	prepare := func(tool, mode, runner string) modesFixture {
		fixture, err := prepareModesFixture(context.Background(), modesFixtureRequest{Root: filepath.Join(t.TempDir(), modesRunDirectoryName),
			Cell: wide, Tool: tool, Mode: mode, Runner: runner, Tools: t.TempDir(), Output: io.Discard})
		if err != nil {
			t.Fatal(err)
		}
		return fixture
	}
	packageOf := func(fixture modesFixture) modesPackageManifest {
		var manifest modesPackageManifest
		if err := readJSON(filepath.Join(fixture.Coordinator, modesSpacePath, fixture.Packages[0], holdManifestFileName), &manifest); err != nil {
			t.Fatal(err)
		}
		return manifest
	}
	scriptsOf := func(fixture modesFixture) map[string]string {
		var configuration struct {
			Packages map[string]struct {
				Scripts map[string]string `json:"scripts"`
			} `json:"packages"`
		}
		if err := readJSON(filepath.Join(fixture.Coordinator, modesConfigurationFileName), &configuration); err != nil {
			t.Fatal(err)
		}
		return configuration.Packages[fixture.Packages[0]].Scripts
	}
	direct, script, nx := prepare(dispatTool, compilationMode, ""), prepare(dispatTool, compilationMode, npmRunner), prepare(nxTool, manualSplitMode, npmRunner)
	if scriptsOf(direct)[buildScriptName] != hold || packageOf(direct).Scripts != nil {
		t.Errorf("the direct dispat fixture runs %q with package scripts %v", scriptsOf(direct)[buildScriptName], packageOf(direct).Scripts)
	}
	if _, err := os.Stat(filepath.Join(direct.Coordinator, holdManifestFileName)); err == nil {
		t.Error("the direct dispat fixture writes a workspace manifest")
	}
	if scriptsOf(script)[buildScriptName] != "npm run build" || packageOf(script).Scripts[buildScriptName] != hold {
		t.Errorf("the package-script fixture runs %q over the package script %q", scriptsOf(script)[buildScriptName], packageOf(script).Scripts[buildScriptName])
	}
	scriptRoot, err := os.ReadFile(filepath.Join(script.Coordinator, holdManifestFileName))
	if err != nil {
		t.Fatal(err)
	}
	nxRoot, err := os.ReadFile(filepath.Join(nx.Coordinator, holdManifestFileName))
	if err != nil || string(scriptRoot) != string(nxRoot) {
		t.Errorf("the package-script workspace manifest %s is not Nx's %s: %v", scriptRoot, nxRoot, err)
	}
	if target := packageOf(nx).NX.Targets[buildScriptName]; target.Executor != "" || target.Options != nil {
		t.Errorf("the Nx package-script target changed: %+v", target)
	}
	for _, tool := range []string{nxTool, lernaTool} {
		manifest := packageOf(prepare(tool, manualSplitMode, directRunner))
		target := manifest.NX.Targets[buildScriptName]
		if target.Executor != "nx:run-commands" || target.Options["command"] != hold || target.Options["cwd"] != "{projectRoot}" ||
			manifest.Scripts[buildScriptName] != hold {
			t.Errorf("%s direct runs target %+v with scripts %v", tool, target, manifest.Scripts)
		}
	}
	for runner, packageManager := range map[string]string{npmRunner: turboPackageManager, bunRunner: turboBunPackageManager, pnpmRunner: turboPnpmPackageManager} {
		fixture := prepare(turboTool, manualSplitMode, runner)
		var root modesPackageManifest
		if err := readJSON(filepath.Join(fixture.Coordinator, holdManifestFileName), &root); err != nil || root.PackageManager != packageManager {
			t.Errorf("turbo %s names package manager %q: %v", runner, root.PackageManager, err)
		}
		_, err := os.Stat(filepath.Join(fixture.Coordinator, pnpmWorkspaceFileName))
		if (err == nil) != (runner == pnpmRunner) {
			t.Errorf("turbo %s: pnpm workspace file present %v", runner, err == nil)
		}
	}
}

// TestTurboPackageManagersAreTheImagesTools: the package manager versions a
// Turborepo fixture names are the ones the experiments image installs.
func TestTurboPackageManagersAreTheImagesTools(t *testing.T) {
	var tools struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	if err := readJSON(filepath.Join("..", "..", "tests", "experiments", "tools", holdManifestFileName), &tools); err != nil {
		t.Fatal(err)
	}
	for _, runner := range []string{bunRunner, pnpmRunner} {
		if want := runner + "@" + tools.Dependencies[runner]; turboPackageManagers[runner] != want {
			t.Errorf("turbo %s names %s, the image installs %s", runner, turboPackageManagers[runner], want)
		}
	}
}

// TestPlanDigestsAreComparedPerFixture: the package-script fixture starts its
// builds with another command and so fixes a plan of its own; the check holds
// the modes run through one fixture to one digest, never two fixtures to each
// other.
func TestPlanDigestsAreComparedPerFixture(t *testing.T) {
	record := func(mode, runner, digest string) modeRecord {
		return modeRecord{Mode: mode, Runner: runner, Runs: []modeRun{{PlanDigest: digest}}}
	}
	if !isPlanShared([]modeRecord{record(compilationMode, directRunner, "a"), record(hybridMode, directRunner, "a"),
		record(compilationMode, npmRunner, "b"), record(hybridMode, npmRunner, "b"), record(localMode, directRunner, "")}) {
		t.Error("two fixtures' own plans were held to each other")
	}
	if isPlanShared([]modeRecord{record(compilationMode, npmRunner, "b"), record(hybridMode, npmRunner, "c")}) {
		t.Error("two plans of one fixture passed")
	}
}
