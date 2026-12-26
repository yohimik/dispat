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
	"sort"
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
	// An evidence repetition's folder: untimed, at debug level with Git
	// tracing, numbered after the timed repetitions it is not one of.
	modesUntimedDirectoryFormat = "%s-evidence%d"
	modesEvidenceRepetitions    = 1
	coordinatorRole             = "coordinator"
	coordinatorLogFileName      = "coordinator.log"
	nodeLogFileFormat           = "%s.log"
	traceFileFormat             = "trace-%s.json"
	windowFileName              = "window.json"
	refsBeforeFileName          = "refs-before.txt"
	refsAfterFileName           = "refs-after.txt"
	graphRootFileName           = "graph-root.json"
	gitProcessesFileName        = "git-processes.json"
	graphRefPrefix              = "refs/heads/dispat-graph-"
	ledgerRefPrefix             = "refs/heads/dispat-ledger-"
	ledgerEventPath             = "dispat/choreography-ledger.json"
	ledgerEventsFileName        = "ledger-events.jsonl"
	graphRootPath               = "dispat/choreography-graph-root.json"
	modesTimeoutStatus          = "timeout"
	stampFormat                 = "%.6f\t%s\n"
	modesWindowBoundary         = "before the executors start through the coordinator's exit and the harness's check that every held task left its record; excludes fixture preparation and executor shutdown"
	modesClockDescription       = "task start and end are wall-clock readings of the one host every process of the cell runs on; the window and log stamps are the harness's monotonic clock"
	modesTrialOutputErrorText   = "mode cell output must be new; earlier trials are immutable"
	modesRunFailedErrorFormat   = "mode cell %s did not hold its expectations"
	modesRunTimeoutErrorFormat  = "the repetition did not finish within its %s limit: %w"
	// A remote-cache row that timed out once is not run again in the cell:
	// a hung client or cache costs one run timeout per row, not one per
	// repetition, so the four of the gate scope cost at most four.
	modesSkippedAfterTimeoutReason = "not run: an earlier repetition of this remote-cache row timed out"
	nxSkipCacheFlag                = "--skip-nx-cache"
	turboFilterFlagPrefix          = "--filter="
	turboConcurrencyFlagPrefix     = "--concurrency="
	turboCacheDisabledFlag         = "--cache=local:,remote:"
	turboStreamInterfaceFlag       = "--ui=stream"
	turboStreamLogOrderFlag        = "--log-order=stream"
	turboUpdateNotifierFlag        = "--no-update-notifier"
	// Turborepo hands a task only the variables turbo.json names unless the
	// environment mode is loose. The held task reads its record file, its hold
	// and its executor's name from the environment, which Nx and Lerna pass
	// whole.
	turboLooseEnvironmentFlag = "--env-mode=loose"
	// turboTelemetryDisabledEnvironment keeps Turborepo from reporting usage
	// while it is measured.
	turboTelemetryDisabledEnvironment = "TURBO_TELEMETRY_DISABLED=1"
	// nxSkipCacheEnvironment keeps Nx and Lerna from reading or writing any
	// cache, except in a remote-cache row.
	nxSkipCacheEnvironment = "NX_SKIP_NX_CACHE=true"
	// nxDefaultParallelCount is Nx's documented default --parallel, which the
	// first checkout's restore run uses: the fixture's nx.json sets 1, the
	// executors' slot count, which a restore of cached outputs has no use for.
	nxDefaultParallelCount = 3
	// The variables a remote-cache row points each tool at its cache with,
	// as each tool's documentation names them: Turborepo's TURBO_API,
	// TURBO_TOKEN and TURBO_TEAM, Nx's NX_SELF_HOSTED_REMOTE_CACHE_SERVER
	// and NX_SELF_HOSTED_REMOTE_CACHE_ACCESS_TOKEN.
	turboAPIEnvironment       = "TURBO_API="
	turboTokenEnvironment     = "TURBO_TOKEN="
	turboTeamEnvironment      = "TURBO_TEAM=" + modesFixtureName
	nxCacheServerEnvironment  = "NX_SELF_HOSTED_REMOTE_CACHE_SERVER="
	nxCacheTokenEnvironment   = "NX_SELF_HOSTED_REMOTE_CACHE_ACCESS_TOKEN="
	homeEnvironment           = "HOME="
	xdgConfigEnvironment      = "XDG_CONFIG_HOME="
	xdgCacheEnvironment       = "XDG_CACHE_HOME="
	remoteCacheDirectoryName  = "remote-cache"
	harnessCloneStartedText   = "harness: git clone of the origin started"
	harnessCloneEndedText     = "harness: git clone of the origin ended"
	harnessRestoreStartedText = "harness: restore run started"
	cloneCommitErrorFormat    = "executor %s cloned %s, not the origin's %s"
	outputContentErrorFormat  = "the output of %s in the coordinator's checkout is %q, expected %q"
	restoreRebuildErrorFormat = "%w; in a remote-cache row a task the first checkout's restore run misses in the cache runs again and records twice"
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
	settings.Output = filepath.Join(settings.Artifacts, cellID)
	if err := os.MkdirAll(settings.Artifacts, directoryMode); err != nil {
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
	rows := modesRowsFor(modesRowsSelection{Cell: settings.Cell, Tool: settings.Tool, Modes: modes, Runner: settings.Runner, Delivery: settings.Delivery})
	for _, row := range rows {
		result.Modes = append(result.Modes, modeRecord{Mode: row.Mode, Runner: row.Runner, Delivery: row.Delivery, Runs: []modeRun{}})
	}
	timedOut := map[modesRow]bool{}
	for repetition := 1; repetition <= settings.Repetitions; repetition++ {
		for _, row := range rotatedModes(rows, repetition) {
			name := rowName(settings.Tool, row)
			run := skippedRun(row, repetition, timedOut)
			if run == nil {
				measured := runModesRepetition(ctx, modesRepetition{Settings: settings, Row: row, Repetition: repetition, Work: work, Transcript: transcript})
				run = &measured
			}
			timedOut[row] = timedOut[row] || run.Status == modesTimeoutStatus
			fmt.Fprintf(transcript, "%s r%d: %s %s\n", name, repetition, run.Status, run.Reason)
			fmt.Fprintf(os.Stdout, "%s %s r%d: %s\n", cellID, name, repetition, run.Status)
			result.addRun(row, *run)
			record.Steps = append(record.Steps, step{Name: fmt.Sprintf(modesEvidenceDirectoryFormat, name, repetition), Exit: run.Exit, Seconds: valueOrZero(run.WallSeconds)})
		}
	}
	for repetition := 1; repetition <= evidenceRepetitionsOf(settings.Tool); repetition++ {
		for _, row := range rows {
			name := rowName(settings.Tool, row)
			run := runModesRepetition(ctx, modesRepetition{Settings: settings, Row: row, Repetition: repetition, Work: work, Transcript: transcript, IsEvidence: true})
			fmt.Fprintf(transcript, "%s evidence %d: %s %s\n", name, repetition, run.Status, run.Reason)
			fmt.Fprintf(os.Stdout, "%s %s evidence %d: %s\n", cellID, name, repetition, run.Status)
			result.addEvidence(row, run)
			record.Steps = append(record.Steps, step{Name: fmt.Sprintf(modesUntimedDirectoryFormat, name, repetition), Exit: run.Exit})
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

// skippedRun is the record of a remote-cache row's repetition that is not
// run because an earlier one timed out, or nil when the repetition runs.
func skippedRun(row modesRow, repetition int, timedOut map[modesRow]bool) *modeRun {
	if row.Delivery != remoteCacheDelivery || !timedOut[row] {
		return nil
	}
	return &modeRun{Repetition: repetition, Status: failedStatus, Reason: modesSkippedAfterTimeoutReason, Tasks: []modeTask{}}
}

type modesRepetition struct {
	Settings   modesOptions
	Row        modesRow
	Repetition int
	Work       string
	Transcript io.Writer
	// IsEvidence marks an untimed repetition that runs dispat at debug level
	// with Git tracing; a timed one runs at dispat's default level, untraced,
	// as every other tool runs.
	IsEvidence bool
}

// evidenceRepetitionsOf is how many untimed evidence repetitions a tool's
// rows run after the timed ones: dispat's, whose counted columns need its
// debug lines and Git traces; none for a tool whose columns need neither.
func evidenceRepetitionsOf(tool string) int {
	if tool == dispatTool {
		return modesEvidenceRepetitions
	}
	return 0
}

// runModesRepetition runs one cold repetition and returns its record. A
// failure is a record of that repetition, never an error of the campaign:
// the remaining repetitions still run, and the cell's checks decide.
func runModesRepetition(ctx context.Context, request modesRepetition) modeRun {
	name := rowName(request.Settings.Tool, request.Row)
	evidence := fmt.Sprintf(modesEvidenceDirectoryFormat, name, request.Repetition)
	if request.IsEvidence {
		evidence = fmt.Sprintf(modesUntimedDirectoryFormat, name, request.Repetition)
	}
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
	return measureModesRun(modesMeasurement{Directory: directory, Cell: request.Settings.Cell, Tool: request.Settings.Tool, Run: run, Window: window, IsEvidence: request.IsEvidence})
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
	Runner      string   `json:"runner"`
	Delivery    string   `json:"delivery"`
}

func executeModesRepetition(ctx context.Context, request modesRepetition, evidence string) (modesWindow, error) {
	settings := request.Settings
	row := request.Row
	window := modesWindow{Status: failedStatus, Mode: row.Mode, Runner: row.Runner, Delivery: row.Delivery, Nodes: []string{}}
	root := filepath.Join(request.Work, modesRunDirectoryName)
	fixture, err := prepareModesFixture(ctx, modesFixtureRequest{Root: root, Cell: settings.Cell, Tool: settings.Tool,
		Mode: row.Mode, Runner: row.Runner, Delivery: row.Delivery, Tools: settings.Tools, Output: request.Transcript})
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
	environment := modesEnvironment(fixture, settings.Cell, secret, row.Delivery)
	cache, err := startRowCache(fixture, row, secret)
	if err != nil {
		return window, err
	}
	if cache != nil {
		environment = append(environment, remoteCacheEnvironment(settings.Tool, cache)...)
	}
	runContext, cancel := context.WithTimeout(ctx, settings.RunTimeout)
	defer cancel()
	started := time.Now()
	window.StartedUnix = unixSeconds(started)
	seconds, exitCode, runErr := executeModesTool(runContext, modesExecution{Request: request, Fixture: fixture, Environment: environment, Evidence: evidence, Started: started})
	window.Exit = exitCode
	collected := errors.Join(collectModesEvidence(ctx, fixture, evidence), closeRowCache(cache, window.StartedUnix, evidence))
	if runErr == nil && collected == nil && row.Delivery == remoteCacheDelivery {
		collected = errors.Join(verifyClonedCommits(ctx, fixture), verifyRemoteCacheHits(cache.recorded(), cache.isDropped(), len(fixture.Packages)))
	}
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

// startRowCache starts a remote-cache row's cache server before the window
// opens, empty, its artifacts kept under the fixture; other rows have none.
func startRowCache(fixture modesFixture, row modesRow, token string) (*remoteCacheServer, error) {
	if row.Delivery != remoteCacheDelivery {
		return nil, nil
	}
	return startRemoteCache(filepath.Join(fixture.Root, remoteCacheDirectoryName), token)
}

// closeRowCache stops the cache after the window has closed and keeps its
// request record with the evidence.
func closeRowCache(cache *remoteCacheServer, origin float64, evidence string) error {
	if cache == nil {
		return nil
	}
	closed := cache.close()
	return errors.Join(closed, writeRemoteCacheEvidence(cache, origin, filepath.Join(evidence, remoteCacheRequestsFileName)))
}

// remoteCacheEnvironment points a tool at the row's cache by the variables
// its documentation names, with the repetition's secret as the token. Lerna
// runs its tasks and its cache through Nx.
func remoteCacheEnvironment(tool string, cache *remoteCacheServer) []string {
	if tool == turboTool {
		return []string{turboAPIEnvironment + cache.URL(), turboTokenEnvironment + cache.Token, turboTeamEnvironment}
	}
	return []string{nxCacheServerEnvironment + cache.URL(), nxCacheTokenEnvironment + cache.Token}
}

// verifyClonedCommits checks, after the window, that every executor of a
// remote-cache row that cloned the source built the commit the origin holds.
func verifyClonedCommits(ctx context.Context, fixture modesFixture) error {
	expected, err := exec.CommandContext(ctx, "git", "-C", fixture.Origin, "rev-parse", "HEAD").Output()
	if err != nil {
		return fmt.Errorf("origin %s has no commit: %w", fixture.Origin, err)
	}
	for _, node := range fixture.Nodes {
		if _, err := os.Stat(node.Root); errors.Is(err, os.ErrNotExist) {
			continue
		}
		cloned, err := exec.CommandContext(ctx, "git", "-C", node.Root, "rev-parse", "HEAD").Output()
		if err != nil || string(cloned) != string(expected) {
			return errors.Join(fmt.Errorf(cloneCommitErrorFormat, node.Name, strings.TrimSpace(string(cloned)), strings.TrimSpace(string(expected))), err)
		}
	}
	return nil
}

// modesEnvironment is every tool's environment in a repetition. NX_NO_CLOUD
// keeps Nx off Nx Cloud. Nx's documentation says that with it "No remote
// cache will be used", yet Nx 24.2.1 still reads and writes the self-hosted
// cache a reading C row names; a later Nx that honours that sentence would
// build on the first checkout, record those tasks twice and fail every Nx and
// Lerna reading C row loudly, not pass it silently.
func modesEnvironment(fixture modesFixture, cell modesCell, secret, delivery string) []string {
	skipCache := []string{nxSkipCacheEnvironment}
	if delivery == remoteCacheDelivery {
		skipCache = nil
	}
	return append([]string{secretEnvironmentName + "=" + secret, "DISPAT_UPDATE_CHECK=0",
		"XDG_CONFIG_HOME=" + filepath.Join(fixture.Root, "xdg-config"), "XDG_CACHE_HOME=" + filepath.Join(fixture.Root, "xdg-cache"),
		holdRecordsEnvironment + "=" + fixture.Records, holdPublishedEnvironment + "=" + fixture.Published,
		fmt.Sprintf(holdMillisecondsEnvironmentFormat, strings.ToUpper(holdBuildKind)) + "=" + strconv.Itoa(cell.BuildHoldMilliseconds),
		fmt.Sprintf(holdMillisecondsEnvironmentFormat, strings.ToUpper(holdPublishKind)) + "=" + strconv.Itoa(cell.PublishHoldMilliseconds),
		fmt.Sprintf(holdMillisecondsEnvironmentFormat, strings.ToUpper(holdSignKind)) + "=" + strconv.Itoa(cell.SignHoldMilliseconds),
		"NX_DAEMON=false", "NX_TUI=false", "NX_NO_CLOUD=true", "NX_CLOUD_DISTRIBUTED_EXECUTION=false",
		turboTelemetryDisabledEnvironment, "CI=true"}, skipCache...)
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
		if err != nil && execution.Request.Row.Delivery == remoteCacheDelivery {
			err = fmt.Errorf(restoreRebuildErrorFormat, err)
		}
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
	peerContext, cancel := context.WithCancel(ctx)
	peers := &peerProcesses{Cancel: cancel}
	for _, node := range executorsOf(execution) {
		output, err := logs.open(filepath.Join(execution.Evidence, fmt.Sprintf(nodeLogFileFormat, node.Name)))
		if err != nil {
			return peers, err
		}
		process := makeCommand(peerContext, command{Dir: node.Root, Name: dispatTool, Output: output,
			Env:  append(append([]string{}, execution.Environment...), traceEnvironment(execution, node.Name)...),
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
	return peers, runCommand(ctx, command{Dir: execution.Fixture.Coordinator, Name: dispatTool, Output: output, Args: coordinatorArgs(execution),
		Env: append(append([]string{}, execution.Environment...), traceEnvironment(execution, coordinatorRole)...)})
}

// coordinatorArgs is the first node's command line: JSON at dispat's default
// level in a timed repetition, as every other tool runs at its own, and debug
// in an evidence repetition, for the first node's line per claim decision
// that proposals per accepted claim are counted from.
func coordinatorArgs(execution modesExecution) []string {
	settings := execution.Request.Settings
	args := []string{"run", buildScriptName, "--since", "all"}
	if settings.Cell.IsRelease {
		args = []string{"release"}
	}
	if execution.Request.Row.Mode != localMode {
		args = append(args, "--distribution-mode", execution.Request.Row.Mode, "--return-endpoint", settings.ReturnEndpoint)
	}
	args = append(args, "--log-format", "json")
	if execution.Request.IsEvidence {
		args = append(args, "--log-level", "debug")
	}
	return args
}

// executorsOf is the choreographers a repetition starts: none in a local run.
func executorsOf(execution modesExecution) []nodeFixture {
	if execution.Request.Row.Mode == localMode {
		return nil
	}
	return execution.Fixture.Nodes
}

// traceEnvironment traces every Git process of a role in an evidence
// repetition, where the Git counts are read; a timed repetition is untraced.
func traceEnvironment(execution modesExecution, role string) []string {
	if !execution.Request.IsEvidence {
		return nil
	}
	return []string{"GIT_TRACE2_EVENT=" + filepath.Join(execution.Fixture.Root, fmt.Sprintf(traceFileFormat, role))}
}

// executeComparisonRepetition runs Nx, Lerna or Turborepo on the executors the harness
// assigned, wave after wave: one wave for a split of independent tasks or a
// chain on one executor, one wave per level in waves, each starting only
// once every executor of the one before it has exited. A remote-cache row
// ends with the first checkout's restore run.
func executeComparisonRepetition(ctx context.Context, execution modesExecution, logs *stampedLogs) error {
	outputs := map[string]*stampedLog{}
	for _, node := range execution.Fixture.Nodes {
		output, err := logs.open(filepath.Join(execution.Evidence, fmt.Sprintf(nodeLogFileFormat, node.Name)))
		if err != nil {
			return err
		}
		outputs[node.Name] = output
	}
	cloned := map[string]bool{}
	for _, assignments := range comparisonWaves(execution.Fixture, execution.Request.Settings.Cell, execution.Request.Row.Mode) {
		if err := runComparisonWave(ctx, comparisonWave{Execution: execution, Assignments: assignments, Outputs: outputs, Cloned: cloned}); err != nil {
			return err
		}
	}
	if execution.Request.Row.Delivery != remoteCacheDelivery {
		return nil
	}
	return restoreFromRemoteCache(ctx, execution, logs)
}

// comparisonWave is one wave of a comparison run and what the run knows so
// far: which executors already hold their clone of the source.
type comparisonWave struct {
	Execution   modesExecution
	Assignments []comparisonAssignment
	Outputs     map[string]*stampedLog
	Cloned      map[string]bool
}

func runComparisonWave(ctx context.Context, wave comparisonWave) error {
	execution := wave.Execution
	isDelivered := execution.Request.Row.Delivery == remoteCacheDelivery
	errorsByNode := make([]error, len(wave.Assignments))
	var group sync.WaitGroup
	for index, assignment := range wave.Assignments {
		request := comparisonCommand(execution.Request.Settings.Tool, assignment, execution.Request.Row.Delivery)
		request.Output = wave.Outputs[assignment.Node.Name]
		request.Env = append(append([]string{}, execution.Environment...), "NX_AGENT_NAME="+assignment.Node.Name)
		if isDelivered {
			request.Env = append(request.Env, machineEnvironment(execution.Fixture, assignment.Node.Name)...)
		}
		isCloning := isDelivered && !wave.Cloned[assignment.Node.Name]
		group.Go(func() {
			if isCloning {
				if errorsByNode[index] = cloneSource(ctx, execution, assignment.Node, request.Output); errorsByNode[index] != nil {
					return
				}
			}
			errorsByNode[index] = runCommand(ctx, request)
		})
	}
	group.Wait()
	if err := errors.Join(errorsByNode...); err != nil {
		return err
	}
	if isDelivered {
		for _, assignment := range wave.Assignments {
			wave.Cloned[assignment.Node.Name] = true
		}
		return nil
	}
	return collectComparisonOutputs(execution.Fixture, wave.Assignments)
}

// machineEnvironment is the home of one machine of a remote-cache row, so no
// two machines share a tool's user-level cache or configuration.
func machineEnvironment(fixture modesFixture, machine string) []string {
	home := machineHomes(fixture)[machine]
	return []string{homeEnvironment + home, xdgConfigEnvironment + filepath.Join(home, ".config"), xdgCacheEnvironment + filepath.Join(home, ".cache")}
}

// cloneSource is a remote-cache executor's first step inside the window, as
// on a fresh CI machine: a clone of the origin into its empty folder, and
// the tools the image installed, as a machine that has run its install.
func cloneSource(ctx context.Context, execution modesExecution, node nodeFixture, output io.Writer) error {
	fmt.Fprintln(output, harnessCloneStartedText)
	err := runCommand(ctx, command{Dir: execution.Fixture.Root, Name: "git", Output: output,
		Args: []string{"clone", "-q", "--single-branch", "--no-tags", execution.Fixture.Origin, node.Root}})
	if err != nil {
		return err
	}
	fmt.Fprintln(output, harnessCloneEndedText)
	return os.Symlink(execution.Request.Settings.Tools, filepath.Join(node.Root, nodeModulesName))
}

// restoreFromRemoteCache is the first checkout's run of the tool over every
// package with the remote cache, which finds every task there and restores
// its outputs. A task it does not find runs again, which the record check
// that follows refuses.
func restoreFromRemoteCache(ctx context.Context, execution modesExecution, logs *stampedLogs) error {
	output, err := logs.open(filepath.Join(execution.Evidence, coordinatorLogFileName))
	if err != nil {
		return err
	}
	request := restoreCommand(execution.Request.Settings.Tool, execution.Fixture.Coordinator)
	request.Output = output
	request.Env = append(append(append([]string{}, execution.Environment...), "NX_AGENT_NAME="+coordinatorRole),
		machineEnvironment(execution.Fixture, coordinatorRole)...)
	fmt.Fprintln(output, harnessRestoreStartedText)
	return runCommand(ctx, request)
}

type comparisonAssignment struct {
	Node     nodeFixture
	Packages []string
	Slots    int
}

// comparisonWaves is the harness's static plan for Nx, Lerna and Turborepo, one slot per
// executor unless local. A local run hands every package to one checkout and
// lets the tool's own scheduler use the executors' slots together; serial runs
// them all on one executor in dependency order; waves runs a ladder level by
// level, one package of the level per executor. The splits of independent
// packages are the ones a user writes without a coordinator: manual-split by
// package order in halves, round-robin by turns, and best-split by the
// durations the harness knows, longest first onto the less loaded executor.
func comparisonWaves(fixture modesFixture, cell modesCell, mode string) [][]comparisonAssignment {
	switch mode {
	case localMode:
		return [][]comparisonAssignment{{{Node: fixture.Nodes[0], Packages: fixture.Packages, Slots: countLocalSlots(cell)}}}
	case serialMode:
		return [][]comparisonAssignment{{{Node: fixture.Nodes[0], Packages: fixture.Packages, Slots: slotsPerExecutorCount}}}
	case wavesMode:
		return levelWaves(fixture, cell)
	case roundRobinMode:
		return [][]comparisonAssignment{splitByUnit(fixture, cell, func(unit, _ int) int { return unit % len(fixture.Nodes) })}
	case bestSplitMode:
		return [][]comparisonAssignment{splitByDuration(fixture, cell)}
	}
	share := (len(fixture.Packages) + len(fixture.Nodes) - 1) / len(fixture.Nodes)
	return [][]comparisonAssignment{splitByUnit(fixture, cell, func(_, first int) int { return first / share })}
}

// splitByUnit gives every unit a split keeps together (a chain of the chains
// cell, one package otherwise) to the executor node(unit, first package)
// names, so no executor builds a provider another executor also builds.
func splitByUnit(fixture modesFixture, cell modesCell, node func(int, int) int) []comparisonAssignment {
	owners := make([]int, len(fixture.Packages))
	for unit, members := range chainUnitsOf(cell) {
		for _, index := range members {
			owners[index] = node(unit, members[0])
		}
	}
	return splitByIndex(fixture, func(index int) int { return owners[index] })
}

// splitByIndex gives package index to the executor node(index) names.
func splitByIndex(fixture modesFixture, node func(int) int) []comparisonAssignment {
	assignments := make([]comparisonAssignment, len(fixture.Nodes))
	for index := range fixture.Nodes {
		assignments[index] = comparisonAssignment{Node: fixture.Nodes[index], Packages: []string{}, Slots: slotsPerExecutorCount}
	}
	for index, name := range fixture.Packages {
		assignments[node(index)].Packages = append(assignments[node(index)].Packages, name)
	}
	return assignments
}

// splitByDuration is the longest-processing-time split: packages longest
// first, each onto the executor with the least work so far, ties to the
// first. It is the best a static split can do knowing every duration.
func splitByDuration(fixture modesFixture, cell modesCell) []comparisonAssignment {
	units := chainUnitsOf(cell)
	totals := make([]int, len(units))
	order := make([]int, len(units))
	for unit, members := range units {
		order[unit] = unit
		for _, index := range members {
			totals[unit] += buildHoldOf(cell, index)
		}
	}
	sort.SliceStable(order, func(left, right int) bool { return totals[order[left]] > totals[order[right]] })
	loads := make([]int, len(fixture.Nodes))
	owners := make([]int, len(units))
	for _, unit := range order {
		least := 0
		for node := range loads {
			if loads[node] < loads[least] {
				least = node
			}
		}
		owners[unit] = least
		loads[least] += totals[unit]
	}
	return splitByUnit(fixture, cell, func(unit, _ int) int { return owners[unit] })
}

// levelWaves is one wave per ladder level, its packages dealt to the
// executors in turn.
func levelWaves(fixture modesFixture, cell modesCell) [][]comparisonAssignment {
	waves := [][]comparisonAssignment{}
	for _, packages := range dependencyLevels(fixture, cell) {
		level := modesFixture{Nodes: fixture.Nodes, Packages: packages}
		wave := []comparisonAssignment{}
		for _, assignment := range splitByIndex(level, func(index int) int { return index % len(fixture.Nodes) }) {
			if len(assignment.Packages) > 0 {
				wave = append(wave, assignment)
			}
		}
		waves = append(waves, wave)
	}
	return waves
}

// dependencyLevels is the packages by depth, in package order: a package
// stands one level after the deepest of its providers.
func dependencyLevels(fixture modesFixture, cell modesCell) [][]string {
	depth := map[string]int{}
	levels := [][]string{}
	for index, name := range fixture.Packages {
		level := 0
		for _, provider := range providersOf(cell, index) {
			level = max(level, depth[provider]+1)
		}
		depth[name] = level
		for len(levels) <= level {
			levels = append(levels, []string{})
		}
		levels[level] = append(levels[level], name)
	}
	return levels
}

// comparisonCommand is one executor's run of its assignment: uncached, or in
// a remote-cache row with the tool's cache at its defaults, local and remote,
// read and written, so every task's outputs are uploaded.
func comparisonCommand(tool string, assignment comparisonAssignment, delivery string) command {
	isCached := delivery == remoteCacheDelivery
	switch tool {
	case nxTool:
		args := []string{"run-many", "-t", buildScriptName, "--projects=" + strings.Join(assignment.Packages, ","),
			"--parallel=" + strconv.Itoa(assignment.Slots)}
		if !isCached {
			args = append(args, nxSkipCacheFlag)
		}
		return command{Dir: assignment.Node.Root, Name: nxTool, Args: append(args, "--output-style=stream")}
	case turboTool:
		return turboCommand(assignment, isCached)
	}
	args := []string{"run", buildScriptName, "--concurrency=" + strconv.Itoa(assignment.Slots), "--stream"}
	for _, name := range assignment.Packages {
		args = append(args, "--scope", name)
	}
	return command{Dir: assignment.Node.Root, Name: lernaTool, Args: args}
}

// turboCommand runs the assignment's builds with Turborepo's own scheduler:
// no cache unless the row delivers through it, streamed logs in task order
// of output, and the environment passed whole as Nx and Lerna pass it.
func turboCommand(assignment comparisonAssignment, isCached bool) command {
	args := []string{"run", buildScriptName, turboConcurrencyFlagPrefix + strconv.Itoa(assignment.Slots)}
	if !isCached {
		args = append(args, turboCacheDisabledFlag)
	}
	args = append(args, turboLooseEnvironmentFlag, turboStreamInterfaceFlag, turboStreamLogOrderFlag, turboUpdateNotifierFlag)
	for _, name := range assignment.Packages {
		args = append(args, turboFilterFlagPrefix+name)
	}
	return command{Dir: assignment.Node.Root, Name: turboTool, Args: args}
}

// restoreCommand is the first checkout's run over every package with the
// cache at its defaults and each tool's default concurrency: Turborepo's and
// Lerna's own, and Nx's documented default in place of the fixture's slot.
func restoreCommand(tool, checkout string) command {
	switch tool {
	case nxTool:
		return command{Dir: checkout, Name: nxTool, Args: []string{"run-many", "-t", buildScriptName,
			"--parallel=" + strconv.Itoa(nxDefaultParallelCount), "--output-style=stream"}}
	case turboTool:
		return command{Dir: checkout, Name: turboTool, Args: []string{"run", buildScriptName, turboLooseEnvironmentFlag,
			turboStreamInterfaceFlag, turboStreamLogOrderFlag, turboUpdateNotifierFlag}}
	}
	return command{Dir: checkout, Name: lernaTool, Args: []string{"run", buildScriptName, "--stream"}}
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
	return verifyCoordinatorOutputs(fixture)
}

// verifyCoordinatorOutputs holds every row to one result: each package's
// build output in the coordinator's checkout, with the content its build
// wrote, whoever delivered it.
func verifyCoordinatorOutputs(fixture modesFixture) error {
	for _, name := range fixture.Packages {
		content, err := os.ReadFile(filepath.Join(fixture.Coordinator, artifactsDirectory, name, holdOutputFileName))
		if err != nil {
			return fmt.Errorf("the output of %s did not reach the coordinator: %w", name, err)
		}
		if expected := heldOutputContent(name); string(content) != expected {
			return fmt.Errorf(outputContentErrorFormat, name, content, expected)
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
