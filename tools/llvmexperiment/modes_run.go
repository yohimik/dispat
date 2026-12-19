package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	modesProtocolRevision        = "mode-cells/v1-held-tasks"
	modesRunDirectoryName        = "run"
	modesEvidenceDirectoryName   = "runs"
	modesEvidenceDirectoryFormat = "%s-r%d"
	coordinatorRole              = "coordinator"
	coordinatorLogFileName       = "coordinator.log"
	nodeLogFileFormat            = "%s.log"
	traceFileFormat              = "trace-%s.json"
	windowFileName               = "window.json"
	refsBeforeFileName           = "refs-before.txt"
	refsAfterFileName            = "refs-after.txt"
	graphRootFileName            = "graph-root.json"
	gitProcessesFileName         = "git-processes.json"
	graphRefPrefix               = "refs/heads/dispat-graph-"
	ledgerRefPrefix              = "refs/heads/dispat-ledger-"
	ledgerEventPath              = "dispat/choreography-ledger.json"
	ledgerEventsFileName         = "ledger-events.jsonl"
	graphRootPath                = "dispat/choreography-graph-root.json"
	modesTimeoutStatus           = "timeout"
	stampFormat                  = "%.6f\t%s\n"
	modesWindowBoundary          = "before the executors start through the coordinator's exit and the harness's check that every held task left its record; excludes fixture preparation and executor shutdown"
	modesClockDescription        = "task start and end are wall-clock readings of the one host every process of the cell runs on; the window and log stamps are the harness's monotonic clock"
	modesTrialOutputErrorText    = "mode cell output must be new; earlier trials are immutable"
	modesRunFailedErrorFormat    = "mode cell %s did not hold its expectations"
	modesRunTimeoutErrorFormat   = "the repetition did not finish within its %s limit: %w"
	nxSkipCacheFlag              = "--skip-nx-cache"
)

func runModesCampaign(parent context.Context, args []string) error {
	settings, err := parseModesOptions(args)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(parent, settings.Timeout)
	defer cancel()
	if settings.TrialID == "" {
		if settings.TrialID, err = newIdentity(); err != nil {
			return err
		}
	}
	cellID := modesCellDirectoryPrefix + strings.Join([]string{settings.Cell.Name, settings.Tool, settings.TrialID}, "-")
	settings.Output = filepath.Join(settings.Results, cellID)
	if err := os.MkdirAll(settings.Results, directoryMode); err != nil {
		return err
	}
	if err := os.Mkdir(settings.Output, directoryMode); err != nil {
		return fmt.Errorf("%s: %w", modesTrialOutputErrorText, err)
	}
	transcript, err := os.Create(filepath.Join(settings.Output, "transcript.txt"))
	if err != nil {
		return err
	}
	defer transcript.Close()
	result := newModesResult(ctx, settings)
	record := verdict{Experiment: modesExperimentName, Tool: settings.Tool, Scenario: settings.Cell.Name,
		Steps: []step{}, Checks: []check{}, Modes: &result}
	if version, versionErr := exec.CommandContext(ctx, dispatTool, "--version").Output(); versionErr == nil {
		record.Dispat = dispatVersionLine(string(version))
	}
	modes, reason := modesFor(settings.Cell, settings.Tool, settings.Mode)
	if reason != "" {
		result.Status, result.Reason = unsupportedStatus, reason
		fmt.Fprintln(transcript, reason)
		fmt.Fprintf(os.Stdout, "%s: %s: %s\n", cellID, unsupportedStatus, reason)
		return writeModesResult(settings.Output, record)
	}
	work, err := os.MkdirTemp(settings.Work, "dispat-modes-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	for _, mode := range modes {
		result.Modes = append(result.Modes, modeRecord{Mode: mode, Runs: []modeRun{}})
	}
	for repetition := 1; repetition <= settings.Repetitions; repetition++ {
		for _, mode := range rotatedModes(modes, repetition) {
			run := runModesRepetition(ctx, modesRepetition{Settings: settings, Mode: mode, Repetition: repetition, Work: work, Transcript: transcript})
			fmt.Fprintf(transcript, "%s r%d: %s %s\n", mode, repetition, run.Status, run.Reason)
			fmt.Fprintf(os.Stdout, "%s %s r%d: %s\n", cellID, mode, repetition, run.Status)
			result.addRun(mode, run)
			record.Steps = append(record.Steps, step{Name: fmt.Sprintf(modesEvidenceDirectoryFormat, mode, repetition), Exit: run.Exit, Seconds: valueOrZero(run.WallSeconds)})
		}
	}
	result.summarize()
	record.Checks = modesChecks(settings.Cell, settings.Tool, result)
	record.Passed = areChecksHeld(record.Checks)
	result.Status = completedStatus
	if !record.Passed {
		result.Status, result.Reason = failedStatus, failedChecksReason(record.Checks)
	}
	if err := writeModesResult(settings.Output, record); err != nil {
		return err
	}
	fmt.Fprintf(os.Stdout, "%s: %s\n", cellID, result.Status)
	if !record.Passed {
		return fmt.Errorf(modesRunFailedErrorFormat, cellID)
	}
	return nil
}

func newModesResult(ctx context.Context, settings modesOptions) modesResult {
	versions := captureToolVersions(ctx, options{Workload: llvmWorkload, Tools: settings.Tools})
	versions["llvmexperiment-protocol"] = modesProtocolRevision
	return modesResult{Cell: settings.Cell, Status: failedStatus, RepetitionsPlanned: settings.Repetitions,
		RunTimeoutSeconds: settings.RunTimeout.Seconds(), Window: modesWindowBoundary, Clock: modesClockDescription,
		Modes: []modeRecord{}, ToolVersions: versions, BinaryID: os.Getenv("EXPERIMENTS_DISPAT_BINARY_ID"),
		BinarySHA256: binaryDigest(dispatTool)}
}

func writeModesResult(output string, record verdict) error {
	if err := writeJSON(filepath.Join(output, "verdict.json"), record); err != nil {
		return err
	}
	return writeJSON(filepath.Join(output, "observations.jsonl"), struct {
		Label    string         `json:"label"`
		Packages map[string]any `json:"packages"`
	}{Label: record.Modes.Status, Packages: map[string]any{}})
}

type modesRepetition struct {
	Settings   modesOptions
	Mode       string
	Repetition int
	Work       string
	Transcript io.Writer
}

// runModesRepetition runs one cold repetition and returns its record. A
// failure is a record of that repetition, never an error of the campaign:
// the remaining repetitions still run, and the cell's checks decide.
func runModesRepetition(ctx context.Context, request modesRepetition) modeRun {
	evidence := filepath.Join(fmt.Sprintf(modesEvidenceDirectoryFormat, request.Mode, request.Repetition))
	run := modeRun{Repetition: request.Repetition, Status: failedStatus, Evidence: filepath.ToSlash(filepath.Join(modesEvidenceDirectoryName, evidence)), Tasks: []modeTask{}}
	directory := filepath.Join(request.Settings.Output, modesEvidenceDirectoryName, evidence)
	if err := os.MkdirAll(directory, directoryMode); err != nil {
		run.Reason = err.Error()
		return run
	}
	window, err := executeModesRepetition(ctx, request, directory)
	if err != nil {
		window.Reason = err.Error()
	}
	if writeErr := writeJSON(filepath.Join(directory, windowFileName), window); writeErr != nil && window.Reason == "" {
		window.Reason = writeErr.Error()
	}
	return measureModesRun(modesMeasurement{Directory: directory, Cell: request.Settings.Cell, Tool: request.Settings.Tool, Run: run, Window: window})
}

// modesWindow is what the harness itself observed about one repetition.
type modesWindow struct {
	StartedUnix float64  `json:"startedUnixSeconds"`
	Seconds     *float64 `json:"seconds,omitempty"`
	Exit        int      `json:"exit"`
	Status      string   `json:"status"`
	Reason      string   `json:"reason,omitempty"`
	Nodes       []string `json:"nodes"`
	Packages    []string `json:"packages"`
	Mode        string   `json:"mode"`
}

func executeModesRepetition(ctx context.Context, request modesRepetition, evidence string) (modesWindow, error) {
	settings := request.Settings
	window := modesWindow{Status: failedStatus, Mode: request.Mode, Nodes: []string{}}
	root := filepath.Join(request.Work, modesRunDirectoryName)
	fixture, err := prepareModesFixture(ctx, modesFixtureRequest{Root: root, Cell: settings.Cell, Tool: settings.Tool,
		Mode: request.Mode, Tools: settings.Tools, Output: request.Transcript})
	window.Packages = fixture.Packages
	for _, node := range fixture.Nodes {
		window.Nodes = append(window.Nodes, node.Name)
	}
	if err != nil {
		return window, err
	}
	if err := captureRefs(ctx, fixture.Origin, filepath.Join(evidence, refsBeforeFileName)); err != nil {
		return window, err
	}
	secret, err := newIdentity()
	if err != nil {
		return window, err
	}
	environment := modesEnvironment(fixture, settings.Cell, secret)
	runContext, cancel := context.WithTimeout(ctx, settings.RunTimeout)
	defer cancel()
	started := time.Now()
	window.StartedUnix = unixSeconds(started)
	seconds, exitCode, runErr := executeModesTool(runContext, modesExecution{Request: request, Fixture: fixture, Environment: environment, Evidence: evidence, Started: started})
	window.Exit = exitCode
	collected := collectModesEvidence(ctx, fixture, evidence)
	if runErr != nil {
		if errors.Is(runContext.Err(), context.DeadlineExceeded) {
			window.Status = modesTimeoutStatus
			runErr = fmt.Errorf(modesRunTimeoutErrorFormat, settings.RunTimeout, runErr)
		}
		return window, errors.Join(runErr, collected)
	}
	if collected != nil {
		return window, collected
	}
	window.Status, window.Seconds = completedStatus, &seconds
	return window, nil
}

func modesEnvironment(fixture modesFixture, cell modesCell, secret string) []string {
	return []string{secretEnvironmentName + "=" + secret, "DISPAT_UPDATE_CHECK=0",
		"XDG_CONFIG_HOME=" + filepath.Join(fixture.Root, "xdg-config"), "XDG_CACHE_HOME=" + filepath.Join(fixture.Root, "xdg-cache"),
		holdRecordsEnvironment + "=" + fixture.Records, holdPublishedEnvironment + "=" + fixture.Published,
		fmt.Sprintf(holdMillisecondsEnvironmentFormat, strings.ToUpper(holdBuildKind)) + "=" + strconv.Itoa(cell.BuildHoldMilliseconds),
		fmt.Sprintf(holdMillisecondsEnvironmentFormat, strings.ToUpper(holdPublishKind)) + "=" + strconv.Itoa(cell.PublishHoldMilliseconds),
		fmt.Sprintf(holdMillisecondsEnvironmentFormat, strings.ToUpper(holdSignKind)) + "=" + strconv.Itoa(cell.SignHoldMilliseconds),
		"NX_DAEMON=false", "NX_TUI=false", "NX_NO_CLOUD=true", "NX_SKIP_NX_CACHE=true", "NX_CLOUD_DISTRIBUTED_EXECUTION=false", "CI=true"}
}

type modesExecution struct {
	Request     modesRepetition
	Fixture     modesFixture
	Environment []string
	Evidence    string
	Started     time.Time
}

// executeModesTool is the timed part: the executors start inside it, and it
// ends once the coordinator, or every comparison executor, has exited and
// every held task has left its record. Executor shutdown follows the window.
func executeModesTool(ctx context.Context, execution modesExecution) (float64, int, error) {
	logs := newStampedLogs(execution.Started)
	defer logs.close()
	peers := &peerProcesses{Cancel: func() {}}
	defer func() { peers.stop() }()
	var err error
	if execution.Request.Settings.Tool == dispatTool {
		peers, err = executeDispatRepetition(ctx, execution, logs)
	} else {
		err = executeComparisonRepetition(ctx, execution, logs)
	}
	if err == nil {
		err = verifyHoldRecords(execution.Fixture, execution.Request.Settings.Cell)
	}
	return time.Since(execution.Started).Seconds(), exitCodeOf(err), err
}

func exitCodeOf(err error) int {
	if err == nil {
		return 0
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	return 1
}

// executeDispatRepetition starts both choreographers and runs the
// coordinator to its exit. The caller stops the choreographers after it has
// closed the window. A local run starts no choreographer.
func executeDispatRepetition(ctx context.Context, execution modesExecution, logs *stampedLogs) (*peerProcesses, error) {
	settings := execution.Request.Settings
	peerContext, cancel := context.WithCancel(ctx)
	peers := &peerProcesses{Cancel: cancel}
	for _, node := range executorsOf(execution) {
		output, err := logs.open(filepath.Join(execution.Evidence, fmt.Sprintf(nodeLogFileFormat, node.Name)))
		if err != nil {
			return peers, err
		}
		process := makeCommand(peerContext, command{Dir: node.Root, Name: dispatTool, Output: output,
			Env:  append(append([]string{}, execution.Environment...), traceEnvironment(execution.Fixture, node.Name)),
			Args: []string{"choreographer", "--state-dir", node.State, "--idle-timeout", strconv.Itoa(modesWorkerIdleTimeoutSeconds)}})
		if err := process.Start(); err != nil {
			return peers, fmt.Errorf("mode cell executor %s could not start: %w", node.Name, err)
		}
		peers.Wait.Go(func() { peers.recordError(process.Wait()) })
	}
	output, err := logs.open(filepath.Join(execution.Evidence, coordinatorLogFileName))
	if err != nil {
		return peers, err
	}
	args := []string{"run", buildScriptName, "--since", "all"}
	if settings.Cell.IsRelease {
		args = []string{"release"}
	}
	if execution.Request.Mode != localMode {
		args = append(args, "--distribution-mode", execution.Request.Mode, "--return-endpoint", settings.ReturnEndpoint)
	}
	// Debug, for the first node's line per claim decision that
	// proposals per accepted claim are counted from.
	args = append(args, "--log-format", "json", "--log-level", "debug")
	return peers, runCommand(ctx, command{Dir: execution.Fixture.Coordinator, Name: dispatTool, Output: output, Args: args,
		Env: append(append([]string{}, execution.Environment...), traceEnvironment(execution.Fixture, coordinatorRole))})
}

// executorsOf is the choreographers a repetition starts: none in a local run.
func executorsOf(execution modesExecution) []nodeFixture {
	if execution.Request.Mode == localMode {
		return nil
	}
	return execution.Fixture.Nodes
}

func traceEnvironment(fixture modesFixture, role string) string {
	return "GIT_TRACE2_EVENT=" + filepath.Join(fixture.Root, fmt.Sprintf(traceFileFormat, role))
}

// executeComparisonRepetition runs Nx or Lerna on the executors the harness
// assigned: half of the independent tasks each, or the whole chain on the
// first executor in dependency order.
func executeComparisonRepetition(ctx context.Context, execution modesExecution, logs *stampedLogs) error {
	assignments := comparisonAssignments(execution.Fixture, execution.Request.Settings.Cell, execution.Request.Mode)
	errorsByNode := make([]error, len(assignments))
	var group sync.WaitGroup
	for index, assignment := range assignments {
		output, err := logs.open(filepath.Join(execution.Evidence, fmt.Sprintf(nodeLogFileFormat, assignment.Node.Name)))
		if err != nil {
			return err
		}
		request := comparisonCommand(execution.Request.Settings.Tool, assignment)
		request.Output, request.Env = output, append(append([]string{}, execution.Environment...), "NX_AGENT_NAME="+assignment.Node.Name)
		group.Go(func() { errorsByNode[index] = runCommand(ctx, request) })
	}
	group.Wait()
	if err := errors.Join(errorsByNode...); err != nil {
		return err
	}
	return collectComparisonOutputs(execution.Fixture, assignments)
}

type comparisonAssignment struct {
	Node     nodeFixture
	Packages []string
	Slots    int
}

// comparisonAssignments is the harness's split for manual-split and serial,
// one slot per executor. A local run hands every package to one checkout and
// lets the tool's own scheduler use the executors' slots together.
func comparisonAssignments(fixture modesFixture, cell modesCell, mode string) []comparisonAssignment {
	if mode == localMode {
		return []comparisonAssignment{{Node: fixture.Nodes[0], Packages: fixture.Packages, Slots: countLocalSlots(cell)}}
	}
	if mode == serialMode {
		return []comparisonAssignment{{Node: fixture.Nodes[0], Packages: fixture.Packages, Slots: slotsPerExecutorCount}}
	}
	assignments := make([]comparisonAssignment, len(fixture.Nodes))
	share := (len(fixture.Packages) + len(fixture.Nodes) - 1) / len(fixture.Nodes)
	for index, node := range fixture.Nodes {
		first := min(index*share, len(fixture.Packages))
		last := min(first+share, len(fixture.Packages))
		assignments[index] = comparisonAssignment{Node: node, Packages: fixture.Packages[first:last], Slots: slotsPerExecutorCount}
	}
	return assignments
}

func comparisonCommand(tool string, assignment comparisonAssignment) command {
	if tool == nxTool {
		return command{Dir: assignment.Node.Root, Name: nxTool, Args: []string{"run-many", "-t", buildScriptName,
			"--projects=" + strings.Join(assignment.Packages, ","), "--parallel=" + strconv.Itoa(assignment.Slots), nxSkipCacheFlag, "--output-style=stream"}}
	}
	args := []string{"run", buildScriptName, "--concurrency=" + strconv.Itoa(assignment.Slots), "--stream"}
	for _, name := range assignment.Packages {
		args = append(args, "--scope", name)
	}
	return command{Dir: assignment.Node.Root, Name: lernaTool, Args: args}
}

// collectComparisonOutputs is the comparison tools' transport: a file copy
// into the coordinator's checkout, the same verification-free return the
// LLVM manual split uses.
func collectComparisonOutputs(fixture modesFixture, assignments []comparisonAssignment) error {
	for _, assignment := range assignments {
		for _, name := range assignment.Packages {
			source := filepath.Join(assignment.Node.Root, artifactsDirectory, name, holdOutputFileName)
			content, err := os.ReadFile(source)
			if err != nil {
				return fmt.Errorf("comparison executor %s returned no output for %s: %w", assignment.Node.Name, name, err)
			}
			destination := filepath.Join(fixture.Coordinator, artifactsDirectory, name)
			if err := os.MkdirAll(destination, directoryMode); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(destination, holdOutputFileName), content, fileMode); err != nil {
				return err
			}
		}
	}
	return nil
}

// verifyHoldRecords ends the window: the run counts as complete only when
// every task the fixture declares left exactly one record and every build's
// output reached the coordinator's checkout.
func verifyHoldRecords(fixture modesFixture, cell modesCell) error {
	content, err := os.ReadFile(fixture.Records)
	if err != nil {
		return fmt.Errorf("mode cell left no task records: %w", err)
	}
	records, err := decodeHoldRecords(content)
	if err != nil {
		return err
	}
	counts := map[string]int{}
	for _, record := range records {
		counts[record.Kind+" "+record.Package]++
	}
	for _, kind := range expectedHoldKinds(cell) {
		for _, name := range fixture.Packages {
			if counts[kind+" "+name] != 1 {
				return fmt.Errorf("mode cell recorded %s of %s %d times, expected once", kind, name, counts[kind+" "+name])
			}
		}
	}
	if cell.IsRelease {
		return nil
	}
	for _, name := range fixture.Packages {
		if _, err := os.Stat(filepath.Join(fixture.Coordinator, artifactsDirectory, name, holdOutputFileName)); err != nil {
			return fmt.Errorf("the output of %s did not reach the coordinator: %w", name, err)
		}
	}
	return nil
}

func expectedHoldKinds(cell modesCell) []string {
	if !cell.IsRelease {
		return []string{holdBuildKind}
	}
	kinds := []string{holdBuildKind, holdPublishKind}
	if cell.HasFirstOnlyStep {
		kinds = append(kinds, holdSignKind)
	}
	return kinds
}

// collectModesEvidence keeps, outside the window, what the counted columns
// are read from: the task records, the origin's refs, the graph carrier and
// the per-process Git counts. The raw trace files are reduced to counts by
// subcommand because a single run writes megabytes of them.
func collectModesEvidence(ctx context.Context, fixture modesFixture, evidence string) error {
	content, err := os.ReadFile(fixture.Records)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.WriteFile(filepath.Join(evidence, modesRecordsFileName), content, fileMode); err != nil {
		return err
	}
	if err := captureRefs(ctx, fixture.Origin, filepath.Join(evidence, refsAfterFileName)); err != nil {
		return err
	}
	if err := captureGraphRoot(ctx, fixture.Origin, filepath.Join(evidence, graphRootFileName)); err != nil {
		return err
	}
	if err := captureLedgerEvents(ctx, fixture.Origin, filepath.Join(evidence, ledgerEventsFileName)); err != nil {
		return err
	}
	return captureGitProcesses(fixture, filepath.Join(evidence, gitProcessesFileName))
}

func captureRefs(ctx context.Context, origin, path string) error {
	content, err := exec.CommandContext(ctx, "git", "-C", origin, "for-each-ref", "--format=%(refname)").Output()
	if err != nil {
		return fmt.Errorf("origin refs of %s cannot be listed: %w", origin, err)
	}
	return os.WriteFile(path, content, fileMode)
}

func captureGraphRoot(ctx context.Context, origin, path string) error {
	refs, err := exec.CommandContext(ctx, "git", "-C", origin, "for-each-ref", "--format=%(refname)", graphRefPrefix+"*").Output()
	if err != nil {
		return err
	}
	names := strings.Fields(string(refs))
	if len(names) != 1 {
		return nil
	}
	content, err := exec.CommandContext(ctx, "git", "-C", origin, "show", names[0]+":"+graphRootPath).Output()
	if err != nil {
		return fmt.Errorf("graph carrier %s has no %s: %w", names[0], graphRootPath, err)
	}
	return os.WriteFile(path, content, fileMode)
}

// captureLedgerEvents keeps the kind, task and node of every event the run's
// signed ledger recorded, oldest first, read in one cat-file batch.
func captureLedgerEvents(ctx context.Context, origin, path string) error {
	refs, err := exec.CommandContext(ctx, "git", "-C", origin, "for-each-ref", "--format=%(refname)", ledgerRefPrefix+"*").Output()
	if err != nil {
		return err
	}
	names := strings.Fields(string(refs))
	if len(names) != 1 {
		return nil
	}
	commits, err := exec.CommandContext(ctx, "git", "-C", origin, "rev-list", "--reverse", names[0]).Output()
	if err != nil {
		return fmt.Errorf("ledger %s cannot be listed: %w", names[0], err)
	}
	requests := strings.Builder{}
	for _, commit := range strings.Fields(string(commits)) {
		requests.WriteString(commit + ":" + ledgerEventPath + "\n")
	}
	batch := exec.CommandContext(ctx, "git", "-C", origin, "cat-file", "--batch")
	batch.Stdin = strings.NewReader(requests.String())
	content, err := batch.Output()
	if err != nil {
		return fmt.Errorf("ledger %s events cannot be read: %w", names[0], err)
	}
	events, err := decodeLedgerBatch(content)
	if err != nil {
		return err
	}
	output := []byte{}
	for _, event := range events {
		line, err := json.Marshal(event)
		if err != nil {
			return err
		}
		output = append(append(output, line...), '\n')
	}
	return os.WriteFile(path, output, fileMode)
}

func captureGitProcesses(fixture modesFixture, path string) error {
	roles := []string{coordinatorRole}
	for _, node := range fixture.Nodes {
		roles = append(roles, node.Name)
	}
	counts := map[string]gitProcessCount{}
	for _, role := range roles {
		trace := filepath.Join(fixture.Root, fmt.Sprintf(traceFileFormat, role))
		content, err := os.ReadFile(trace)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		counts[role] = countGitProcesses(content)
	}
	if len(counts) == 0 {
		return nil
	}
	return writeJSON(path, counts)
}

// stampedLogs prefixes every line a process prints with the harness's
// receive time, in seconds since the window opened, so a log line that
// carries only a one-second timestamp can still be placed on the window.
type stampedLogs struct {
	Origin time.Time
	Files  []*stampedLog
}

func newStampedLogs(origin time.Time) *stampedLogs {
	return &stampedLogs{Origin: origin}
}

func (logs *stampedLogs) open(path string) (*stampedLog, error) {
	file, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	log := &stampedLog{File: file, Origin: logs.Origin}
	logs.Files = append(logs.Files, log)
	return log, nil
}

func (logs *stampedLogs) close() {
	for _, log := range logs.Files {
		log.close()
	}
}

type stampedLog struct {
	Mutex   sync.Mutex
	File    *os.File
	Origin  time.Time
	Pending []byte
}

func (log *stampedLog) Write(content []byte) (int, error) {
	log.Mutex.Lock()
	defer log.Mutex.Unlock()
	log.Pending = append(log.Pending, content...)
	for {
		end := bytes.IndexByte(log.Pending, '\n')
		if end < 0 {
			return len(content), nil
		}
		if _, err := fmt.Fprintf(log.File, stampFormat, time.Since(log.Origin).Seconds(), log.Pending[:end]); err != nil {
			return 0, err
		}
		log.Pending = log.Pending[end+1:]
	}
}

func (log *stampedLog) close() {
	log.Mutex.Lock()
	defer log.Mutex.Unlock()
	if len(log.Pending) > 0 {
		fmt.Fprintf(log.File, stampFormat, time.Since(log.Origin).Seconds(), log.Pending)
		log.Pending = nil
	}
	log.File.Close()
}

func valueOrZero(value *float64) float64 {
	if value == nil {
		return 0
	}
	return *value
}
