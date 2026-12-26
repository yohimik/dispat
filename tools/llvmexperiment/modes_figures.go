package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// The figures of one repetition are read back from its evidence folder
// alone, so a reader holding the folder can recompute every one of them.
const (
	workerReadyMessage     = "worker ready"
	frameReadyEventKind    = "frame-ready"
	claimAcceptedEventKind = "claim-accepted"
	claimRefusedEventKind  = "claim-refused"
	// claimAcceptedMessage and claimRefusedMessage are the first node's debug
	// lines for each claim proposal it decided; proposalLogField names the
	// proposal, so one sent again after a lost reply counts once.
	claimAcceptedMessage      = "claim accepted"
	claimRefusedMessage       = "claim refused"
	proposalLogField          = "proposal"
	planFixedMessage          = "plan fixed"
	planReadyMessage          = "release plan ready"
	gitStartEvent             = "start"
	unknownGitSubcommand      = "(none)"
	gitProgramName            = "git"
	medianHalvesCount         = 2
	comparisonReadyReason     = "the harness starts each comparison executor with its tasks; the tool's own startup is inside the first task start"
	unsharedHostReason        = "the task records do not name one shared host, so their wall-clock times cannot be placed on the window"
	noGraphCarrierReason      = "the origin holds no graph carrier"
	checkCompletedFormat      = "%s: all %d repetitions completed, every task left one record and every build ran on a named executor"
	checkLocalCompletedFormat = "%s: all %d repetitions completed on one machine and every task left one record"
	checkPlanText             = "every run of every distributed mode fixed the same plan digest"
	checkHybridExposureText   = "hybrid carried no effect command bytes to the executors"
	checkAlternationText      = "every publication followed its own build and every consumer build followed its provider's publication"
	checkChainOrderText       = "every consumer build of the chain started after its provider's build ended"
	checkFirstOnlyText        = "every first-only sign step ran on the orchestrator"
	missingCheckReasonText    = "no expectations were recorded"

	// continuationAdmittedMessage and continuationRefusedMessage are the first
	// node's debug lines for a continuation, the claim proposal a node sends
	// with its Result. An admitted one is a claim-accepted event of the ledger
	// like any other, and is not logged as claimAcceptedMessage. The lines
	// name the claimed task and the node, never the proposal.
	continuationAdmittedMessage = "continuation admitted at the package settlement transaction's tip"
	continuationRefusedMessage  = "continuation refused"
	taskLogField                = "task"
	workerLogField              = "worker"
)

// gitValuedOptions are Git's global options that take their value as the
// next argument.
var gitValuedOptions = []string{"-c", "-C", "--git-dir", "--work-tree", "--namespace", "--exec-path", "--config-env"}

var refKindPattern = regexp.MustCompile(`^refs/heads/(dispat-[a-z]+)-`)

type modesResult struct {
	Cell               modesCell         `json:"cell"`
	Status             string            `json:"status"`
	Reason             string            `json:"reason,omitempty"`
	RepetitionsPlanned int               `json:"repetitionsPlanned"`
	RunTimeoutSeconds  float64           `json:"runTimeoutSeconds"`
	Window             string            `json:"window"`
	Clock              string            `json:"clock"`
	Modes              []modeRecord      `json:"modes"`
	ToolVersions       map[string]string `json:"toolVersions"`
	BinaryID           string            `json:"binaryId"`
	BinarySHA256       string            `json:"binarySha256,omitempty"`
}

type modeRecord struct {
	Mode     string    `json:"mode"`
	Runner   string    `json:"runner"`
	Delivery string    `json:"delivery"`
	Runs     []modeRun `json:"runs"`
	// Evidence is the untimed repetitions that run dispat at debug level with
	// Git tracing, after the timed ones: the counted columns that need those
	// lines or traces are read from them, and no time figure is.
	Evidence []modeRun   `json:"evidence,omitempty"`
	Summary  modeSummary `json:"summary"`
}

type modeRun struct {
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
	Counts                *modeCounts `json:"counts,omitempty"`
	Tasks                 []modeTask  `json:"tasks"`
}

type modeTask struct {
	Package      string  `json:"package"`
	Kind         string  `json:"kind"`
	Node         string  `json:"node"`
	StartSeconds float64 `json:"startSeconds"`
	EndSeconds   float64 `json:"endSeconds"`
}

// ledgerEvent is one event of the run's signed ledger, reduced to what the
// counted columns read.
type ledgerEvent struct {
	Kind string `json:"kind"`
	Task string `json:"task,omitempty"`
	Node string `json:"node,omitempty"`
}

// decodeLedgerBatch reads `git cat-file --batch` output of ledger commits'
// event files: a header line, the object, a newline, per commit. A commit
// without the file is the ledger's seed and is skipped.
func decodeLedgerBatch(content []byte) ([]ledgerEvent, error) {
	events := []ledgerEvent{}
	for len(content) > 0 {
		end := bytes.IndexByte(content, '\n')
		if end < 0 {
			return nil, errors.New("ledger batch ends inside a header")
		}
		header := strings.Fields(string(content[:end]))
		content = content[end+1:]
		if len(header) == 2 && header[1] == "missing" {
			continue
		}
		if len(header) != 3 {
			return nil, fmt.Errorf("ledger batch header %q is not an object header", strings.Join(header, " "))
		}
		size, err := strconv.Atoi(header[2])
		if err != nil || size+1 > len(content) {
			return nil, fmt.Errorf("ledger batch object size %q does not fit the batch", header[2])
		}
		var envelope struct {
			Event ledgerEvent `json:"event"`
		}
		if err := json.Unmarshal(content[:size], &envelope); err != nil {
			return nil, fmt.Errorf("ledger event is not readable JSON: %w", err)
		}
		if envelope.Event.Kind != "" {
			events = append(events, envelope.Event)
		}
		content = content[size+1:]
	}
	return events, nil
}

// modeCounts are the load-independent columns: they count work, not time.
type modeCounts struct {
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

type modeSummary struct {
	Samples                 int     `json:"samples"`
	Excluded                int     `json:"excluded"`
	WallSeconds             *spread `json:"wallSeconds,omitempty"`
	FirstTaskStartSeconds   *spread `json:"firstTaskStartSeconds,omitempty"`
	ExecutorsReadySeconds   *spread `json:"executorsReadySeconds,omitempty"`
	HopSeconds              *spread `json:"hopSeconds,omitempty"`
	CoordinatorGitPerTask   *spread `json:"coordinatorGitPerTask,omitempty"`
	ExecutorGitPerTask      *spread `json:"executorGitPerTask,omitempty"`
	RefsCreated             *spread `json:"refsCreated,omitempty"`
	CoordinatorPlans        *spread `json:"coordinatorPlans,omitempty"`
	ExecutorPlans           *spread `json:"executorPlans,omitempty"`
	EffectCommandBytes      *spread `json:"effectCommandBytes,omitempty"`
	InterpretedSegmentTasks *spread `json:"interpretedSegmentTasks,omitempty"`
	PreparationEvents       *spread `json:"preparationEvents,omitempty"`
	ProposalsPerClaim       *spread `json:"proposalsPerAcceptedClaim,omitempty"`
}

// spread is a median with its range over the completed repetitions; failed
// and timed-out repetitions are excluded and counted in the summary.
type spread struct {
	Median  float64 `json:"median"`
	Minimum float64 `json:"min"`
	Maximum float64 `json:"max"`
	Samples int     `json:"samples"`
}

func newSpread(values []float64) *spread {
	if len(values) == 0 {
		return nil
	}
	sorted := slices.Clone(values)
	sort.Float64s(sorted)
	middle := len(sorted) / medianHalvesCount
	median := sorted[middle]
	if len(sorted)%medianHalvesCount == 0 {
		median = (sorted[middle-1] + sorted[middle]) / medianHalvesCount
	}
	return &spread{Median: median, Minimum: sorted[0], Maximum: sorted[len(sorted)-1], Samples: len(sorted)}
}

func (result *modesResult) addRun(row modesRow, run modeRun) {
	for index := range result.Modes {
		if record := result.Modes[index]; record.Mode == row.Mode && record.Runner == row.Runner && record.Delivery == row.Delivery {
			result.Modes[index].Runs = append(result.Modes[index].Runs, run)
			return
		}
	}
}

// addEvidence keeps one row's untimed evidence repetition.
func (result *modesResult) addEvidence(row modesRow, run modeRun) {
	for index := range result.Modes {
		if record := result.Modes[index]; record.Mode == row.Mode && record.Runner == row.Runner && record.Delivery == row.Delivery {
			result.Modes[index].Evidence = append(result.Modes[index].Evidence, run)
			return
		}
	}
}

func (result *modesResult) summarize() {
	for index := range result.Modes {
		result.Modes[index].Summary = summarizeRecord(result.Modes[index])
	}
}

// summarizeRecord is a row's summary: every time figure from its timed
// repetitions alone, and every counted column from its evidence repetitions
// where it has any, from the timed ones otherwise (a record from before the
// evidence repetitions, or a tool that has none).
func summarizeRecord(record modeRecord) modeSummary {
	summary := summarizeRuns(record.Runs)
	if len(record.Evidence) == 0 {
		return summary
	}
	counted := summarizeRuns(record.Evidence)
	summary.CoordinatorGitPerTask, summary.ExecutorGitPerTask = counted.CoordinatorGitPerTask, counted.ExecutorGitPerTask
	summary.RefsCreated, summary.CoordinatorPlans, summary.ExecutorPlans = counted.RefsCreated, counted.CoordinatorPlans, counted.ExecutorPlans
	summary.EffectCommandBytes, summary.InterpretedSegmentTasks = counted.EffectCommandBytes, counted.InterpretedSegmentTasks
	summary.PreparationEvents, summary.ProposalsPerClaim = counted.PreparationEvents, counted.ProposalsPerClaim
	return summary
}

func summarizeRuns(runs []modeRun) modeSummary {
	var summary modeSummary
	var wall, first, ready, hops, coordinatorGit, executorGit, refs, coordinatorPlans, executorPlans, effect, interpreted, preparations, proposals []float64
	for _, run := range runs {
		if run.Status != completedStatus {
			summary.Excluded++
			continue
		}
		summary.Samples++
		wall = appendPresent(wall, run.WallSeconds)
		first = appendPresent(first, run.FirstTaskStartSeconds)
		ready = appendPresent(ready, run.ExecutorsReadySeconds)
		hops = append(hops, run.HopSeconds...)
		if run.Counts == nil {
			continue
		}
		counts := run.Counts
		if value, isPresent := counts.GitProcessesPerTask[coordinatorRole]; isPresent {
			coordinatorGit = append(coordinatorGit, value)
		}
		if executors := executorAverage(counts.GitProcessesPerTask); executors != nil {
			executorGit = append(executorGit, *executors)
		}
		refs = append(refs, float64(sumCounts(counts.RefsCreated)))
		coordinatorPlans = append(coordinatorPlans, float64(counts.PlansComputed[coordinatorRole]))
		executorPlans = append(executorPlans, float64(sumCounts(counts.PlansComputed)-counts.PlansComputed[coordinatorRole]))
		effect = appendPresentCount(effect, counts.EffectCommandBytes)
		interpreted = appendPresentCount(interpreted, counts.InterpretedSegmentTasks)
		preparations = appendPresentCount(preparations, counts.PreparationEvents)
		proposals = appendPresent(proposals, counts.ProposalsPerClaim)
	}
	summary.WallSeconds, summary.FirstTaskStartSeconds, summary.ExecutorsReadySeconds = newSpread(wall), newSpread(first), newSpread(ready)
	summary.HopSeconds, summary.CoordinatorGitPerTask, summary.ExecutorGitPerTask = newSpread(hops), newSpread(coordinatorGit), newSpread(executorGit)
	summary.RefsCreated, summary.CoordinatorPlans, summary.ExecutorPlans = newSpread(refs), newSpread(coordinatorPlans), newSpread(executorPlans)
	summary.EffectCommandBytes, summary.InterpretedSegmentTasks = newSpread(effect), newSpread(interpreted)
	summary.PreparationEvents, summary.ProposalsPerClaim = newSpread(preparations), newSpread(proposals)
	return summary
}

func appendPresent(values []float64, value *float64) []float64 {
	if value == nil {
		return values
	}
	return append(values, *value)
}

func appendPresentCount(values []float64, value *int) []float64 {
	if value == nil {
		return values
	}
	return append(values, float64(*value))
}

// executorAverage is the mean per-task Git process count of the executors,
// every role other than the coordinator.
func executorAverage(perTask map[string]float64) *float64 {
	total, count := 0.0, 0
	for role, value := range perTask {
		if role == coordinatorRole {
			continue
		}
		total += value
		count++
	}
	if count == 0 {
		return nil
	}
	average := total / float64(count)
	return &average
}

func sumCounts(counts map[string]int) int {
	total := 0
	for _, value := range counts {
		total += value
	}
	return total
}

type modesMeasurement struct {
	Directory  string
	Cell       modesCell
	Tool       string
	Run        modeRun
	Window     modesWindow
	IsEvidence bool
}

// measureModesRun turns one repetition's evidence into its figures. Only a
// completed repetition gets durations; a failed or timed-out one keeps its
// reason, its exit and whatever task records it left, and no duration.
func measureModesRun(request modesMeasurement) modeRun {
	run := request.Run
	run.Status, run.Reason, run.Exit = request.Window.Status, request.Window.Reason, request.Window.Exit
	records, err := readHoldRecords(filepath.Join(request.Directory, modesRecordsFileName))
	if err != nil {
		run.Status, run.Reason = failedStatus, strings.TrimSpace(run.Reason+" "+err.Error())
		return run
	}
	run.Tasks = relativeTasks(records, request.Window.StartedUnix)
	coordinatorLog := filepath.Join(request.Directory, coordinatorLogFileName)
	if request.Tool == dispatTool {
		run.PlanDigest = firstPlanDigest(coordinatorLog)
	}
	if run.Status != completedStatus {
		return run
	}
	run.WallSeconds = request.Window.Seconds
	run.OrderViolations = []string{}
	if isSharedHost(records) {
		run.FirstTaskStartSeconds = firstBuildStart(run.Tasks)
		run.HopSeconds = hopLatencies(request.Cell, run.Tasks)
		run.OrderViolations = orderViolations(request.Cell, run.Tasks)
	} else {
		run.ClockReason = unsharedHostReason
	}
	if request.Tool != dispatTool {
		run.ExecutorsReadyReason = comparisonReadyReason
		return run
	}
	run.ExecutorsReadySeconds = executorsReady(coordinatorLog, len(request.Window.Nodes))
	counts, err := readModeCounts(request.Directory, request.Window, len(records), request.IsEvidence)
	if err != nil {
		run.Status, run.Reason, run.WallSeconds = failedStatus, err.Error(), nil
		return run
	}
	run.Counts = counts
	return run
}

func readHoldRecords(path string) ([]holdRecord, error) {
	content, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return decodeHoldRecords(content)
}

func relativeTasks(records []holdRecord, origin float64) []modeTask {
	tasks := []modeTask{}
	for _, record := range records {
		tasks = append(tasks, modeTask{Package: record.Package, Kind: record.Kind, Node: record.Node,
			StartSeconds: record.Start - origin, EndSeconds: record.End - origin})
	}
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].StartSeconds < tasks[j].StartSeconds })
	return tasks
}

func isSharedHost(records []holdRecord) bool {
	if len(records) == 0 || records[0].Host == "" {
		return false
	}
	for _, record := range records {
		if record.Host != records[0].Host {
			return false
		}
	}
	return true
}

func firstBuildStart(tasks []modeTask) *float64 {
	for _, task := range tasks {
		if task.Kind == holdBuildKind {
			start := task.StartSeconds
			return &start
		}
	}
	return nil
}

func findTask(tasks []modeTask, kind, name string) (modeTask, bool) {
	for _, task := range tasks {
		if task.Kind == kind && task.Package == name {
			return task, true
		}
	}
	return modeTask{}, false
}

// hopLatencies is, for every consumer of a chain, the time from the end of
// what its build waits for to the start of its build: the provider's build in
// a sweep, the provider's publication in a publish-gated release.
func hopLatencies(cell modesCell, tasks []modeTask) []float64 {
	if !isDependentShape(cell) {
		return nil
	}
	gate := gateKindOf(cell)
	hops := []float64{}
	for index := range cell.TaskCount {
		providers := providersOf(cell, index)
		consumer, isConsumerPresent := findTask(tasks, holdBuildKind, modesPackageName(index))
		if len(providers) == 0 || !isConsumerPresent {
			continue
		}
		latest, isEveryProviderPresent := 0.0, true
		for _, provider := range providers {
			gateTask, isPresent := findTask(tasks, gate, provider)
			isEveryProviderPresent = isEveryProviderPresent && isPresent
			latest = math.Max(latest, gateTask.EndSeconds)
		}
		if isEveryProviderPresent {
			hops = append(hops, consumer.StartSeconds-latest)
		}
	}
	return hops
}

// gateKindOf is the task a consumer's build waits for: its provider's
// publication where the cell gates builds on publications, its build
// otherwise.
func gateKindOf(cell modesCell) string {
	if cell.IsPublishGated {
		return holdPublishKind
	}
	return holdBuildKind
}

// orderViolations names every edge the records contradict: in a release, a
// publication before its own build ended or a consumer build before its
// provider's publication ended; in a chain sweep, a consumer build before its
// provider's build ended. A chain whose edges the tool never saw would show
// here rather than as a fast run.
func orderViolations(cell modesCell, tasks []modeTask) []string {
	violations := []string{}
	if !isDependentShape(cell) {
		return violations
	}
	gate := gateKindOf(cell)
	for index := range cell.TaskCount {
		name := modesPackageName(index)
		build, isBuilt := findTask(tasks, holdBuildKind, name)
		publish, isPublished := findTask(tasks, holdPublishKind, name)
		if isBuilt && isPublished && publish.StartSeconds < build.EndSeconds {
			violations = append(violations, name+" "+holdPublishKind+" before "+name+" "+holdBuildKind)
		}
		if !isBuilt {
			continue
		}
		for _, provider := range providersOf(cell, index) {
			gateTask, isGated := findTask(tasks, gate, provider)
			if isGated && build.StartSeconds < gateTask.EndSeconds {
				violations = append(violations, name+" "+holdBuildKind+" before "+provider+" "+gate)
			}
		}
	}
	return violations
}

type stampedLine struct {
	Seconds float64
	Fields  map[string]any
}

func readStampedLog(path string) []stampedLine {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	lines := []stampedLine{}
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		stamp, text, isStamped := strings.Cut(scanner.Text(), "\t")
		if !isStamped {
			continue
		}
		seconds, err := strconv.ParseFloat(stamp, 64)
		if err != nil {
			continue
		}
		var fields map[string]any
		if json.Unmarshal([]byte(text), &fields) != nil {
			continue
		}
		lines = append(lines, stampedLine{Seconds: seconds, Fields: fields})
	}
	return lines
}

func messagesOf(lines []stampedLine, message string) []stampedLine {
	matches := []stampedLine{}
	for _, line := range lines {
		if line.Fields["message"] == message {
			matches = append(matches, line)
		}
	}
	return matches
}

// executorsReady is when the coordinator reported the last of the executors
// ready, by the harness's receive stamp: the end of executor startup,
// registration and preflight.
func executorsReady(path string, executors int) *float64 {
	ready := map[string]float64{}
	for _, line := range messagesOf(readStampedLog(path), workerReadyMessage) {
		worker, _ := line.Fields["worker"].(string)
		if _, isSeen := ready[worker]; !isSeen {
			ready[worker] = line.Seconds
		}
	}
	if len(ready) < executors || executors == 0 {
		return nil
	}
	latest := 0.0
	for _, seconds := range ready {
		latest = math.Max(latest, seconds)
	}
	return &latest
}

func firstPlanDigest(path string) string {
	for _, line := range messagesOf(readStampedLog(path), planFixedMessage) {
		if digest, isText := line.Fields["planDigest"].(string); isText {
			return digest
		}
	}
	return ""
}

// readModeCounts reads a dispat repetition's counted columns. A timed
// repetition runs without Git tracing, so it has no Git process counts; an
// evidence repetition must have them.
func readModeCounts(directory string, window modesWindow, taskRecords int, isEvidence bool) (*modeCounts, error) {
	counts := &modeCounts{GitProcesses: map[string]int{}, GitProcessesPerTask: map[string]float64{}, PlansComputed: map[string]int{}}
	roles := append([]string{coordinatorRole}, window.Nodes...)
	for _, role := range roles {
		name := coordinatorLogFileName
		if role != coordinatorRole {
			name = fmt.Sprintf(nodeLogFileFormat, role)
		}
		counts.PlansComputed[role] = len(messagesOf(readStampedLog(filepath.Join(directory, name)), planReadyMessage))
	}
	var processes map[string]gitProcessCount
	err := readJSON(filepath.Join(directory, gitProcessesFileName), &processes)
	if err != nil && (isEvidence || !errors.Is(err, os.ErrNotExist)) {
		return nil, fmt.Errorf("mode run has no readable Git process counts: %w", err)
	}
	for role, count := range processes {
		counts.GitProcesses[role] = count.Total
		if taskRecords > 0 {
			counts.GitProcessesPerTask[role] = float64(count.Total) / float64(taskRecords)
		}
	}
	created, err := refsCreated(filepath.Join(directory, refsBeforeFileName), filepath.Join(directory, refsAfterFileName))
	if err != nil {
		return nil, err
	}
	counts.RefsCreated = created
	if err := countLedgerEvents(filepath.Join(directory, ledgerEventsFileName), counts); err != nil {
		return nil, err
	}
	countClaimProposals(readStampedLog(filepath.Join(directory, coordinatorLogFileName)), counts)
	carrier, err := os.ReadFile(filepath.Join(directory, graphRootFileName))
	if errors.Is(err, os.ErrNotExist) {
		counts.CarrierReason = noGraphCarrierReason
		return counts, nil
	}
	if err != nil {
		return nil, err
	}
	exposure, err := measureCarrier(carrier)
	if err != nil {
		return nil, err
	}
	counts.EffectCommandBytes, counts.ExecutorOwnedTasks, counts.InterpretedSegmentTasks = &exposure.EffectCommandBytes, &exposure.ExecutorOwnedTasks, &exposure.InterpretedSegmentTasks
	return counts, nil
}

// countLedgerEvents counts the orchestrator's signed preparation events and
// the claims the ledger settled. A preparation event is not a proposal: since
// the first node prepares ready tasks ahead, most are signed before any node
// proposes, so they are reported as a figure of their own.
func countLedgerEvents(path string, counts *modeCounts) error {
	content, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	tally := map[string]int{}
	for _, line := range splitLines(content) {
		var event ledgerEvent
		if err := json.Unmarshal(line, &event); err != nil {
			return fmt.Errorf("ledger event record is not readable: %w", err)
		}
		tally[event.Kind]++
	}
	preparations, accepted, refused := tally[frameReadyEventKind], tally[claimAcceptedEventKind], tally[claimRefusedEventKind]
	counts.PreparationEvents, counts.ClaimsAccepted, counts.ClaimsRefusedRecorded = &preparations, &accepted, &refused
	return nil
}

// countClaimProposals counts the claim proposals the first node decided, from
// its own lines. An ordinary proposal of every mode reaches the first node,
// whether a peer sent it, the first node claimed locally or a pickup did, and
// each decided one is logged once as accepted or refused, a not-ready refusal
// included, which the ledger does not record. A proposal sent again with the
// same identity counts once. A continuation is decided on another path, with
// lines of its own, and counts as the one proposal it is, so the figure covers
// every way a claim enters the ledger. Proposals per accepted claim divides
// the sum by the ledger's accepted claims. A log without these lines (a run
// below debug, or a binary that predates them) yields no figure rather than a
// guess.
func countClaimProposals(lines []stampedLine, counts *modeCounts) {
	seen := map[string]bool{}
	continuations := countContinuationProposals(lines)
	proposals := continuations
	for _, line := range lines {
		message := line.Fields["message"]
		if message != claimAcceptedMessage && message != claimRefusedMessage {
			continue
		}
		identity, isNamed := line.Fields[proposalLogField].(string)
		if isNamed && identity != "" {
			if seen[identity] {
				continue
			}
			seen[identity] = true
		}
		proposals++
	}
	if proposals == 0 {
		return
	}
	counts.ClaimProposals, counts.ContinuationProposals = &proposals, &continuations
	if counts.ClaimsAccepted != nil && *counts.ClaimsAccepted > 0 {
		perClaim := float64(proposals) / float64(*counts.ClaimsAccepted)
		counts.ProposalsPerClaim = &perClaim
	}
}

// countContinuationProposals counts the continuations the first node decided.
// It logs an admission before it writes the settlement that carries the claim;
// where that write is refused, the refusal line of the same task and node
// follows, and the two are one proposal.
func countContinuationProposals(lines []stampedLine) int {
	type claimant struct{ task, worker any }
	admitted := map[claimant]bool{}
	continuations := 0
	for _, line := range lines {
		key := claimant{task: line.Fields[taskLogField], worker: line.Fields[workerLogField]}
		switch line.Fields["message"] {
		case continuationAdmittedMessage:
			admitted[key] = true
			continuations++
		case continuationRefusedMessage:
			if !admitted[key] {
				continuations++
			}
			delete(admitted, key)
		}
	}
	return continuations
}

func readJSON(path string, value any) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(content, value)
}

// refsCreated counts the origin refs a run added, by dispat ref kind.
func refsCreated(beforePath, afterPath string) (map[string]int, error) {
	before, err := os.ReadFile(beforePath)
	if err != nil {
		return nil, err
	}
	after, err := os.ReadFile(afterPath)
	if err != nil {
		return nil, err
	}
	existing := map[string]bool{}
	for _, name := range strings.Fields(string(before)) {
		existing[name] = true
	}
	created := map[string]int{}
	for _, name := range strings.Fields(string(after)) {
		if existing[name] {
			continue
		}
		created[refKind(name)]++
	}
	return created, nil
}

func refKind(name string) string {
	if match := refKindPattern.FindStringSubmatch(name); match != nil {
		return match[1]
	}
	parts := strings.Split(name, "/")
	if len(parts) > 1 {
		return parts[1]
	}
	return name
}

type carrierExposure struct {
	EffectCommandBytes      int
	ExecutorOwnedTasks      int
	InterpretedSegmentTasks int
}

type graphCarrier struct {
	Tasks []struct {
		Task          string `json:"Task"`
		ExecutorOwned bool   `json:"ExecutorOwned"`
		HybridSegment string `json:"hybridSegment"`
	} `json:"tasks"`
	Templates []struct {
		Task  string `json:"task"`
		Frame struct {
			Commands []string `json:"commands"`
		} `json:"frame"`
	} `json:"templates"`
}

// measureCarrier reads what every executor fetches: the signed graph root.
// The effect command bytes are the command text of the tasks only the first
// node runs, publish, record and first-only steps, as the carrier holds it.
func measureCarrier(content []byte) (carrierExposure, error) {
	var carrier graphCarrier
	var exposure carrierExposure
	if err := json.Unmarshal(content, &carrier); err != nil {
		return exposure, fmt.Errorf("graph carrier is not readable JSON: %w", err)
	}
	owned := map[string]bool{}
	for _, task := range carrier.Tasks {
		if task.ExecutorOwned {
			owned[task.Task] = true
			exposure.ExecutorOwnedTasks++
		}
		if task.HybridSegment == "interpreted" {
			exposure.InterpretedSegmentTasks++
		}
	}
	for _, template := range carrier.Templates {
		if !owned[template.Task] {
			continue
		}
		for _, commandText := range template.Frame.Commands {
			exposure.EffectCommandBytes += len(commandText)
		}
	}
	return exposure, nil
}

type gitProcessCount struct {
	Total        int            `json:"total"`
	BySubcommand map[string]int `json:"bySubcommand"`
}

// countGitProcesses counts the start events of a GIT_TRACE2_EVENT file: one
// per Git process, Git's own child processes included.
func countGitProcesses(content []byte) gitProcessCount {
	count := gitProcessCount{BySubcommand: map[string]int{}}
	for _, line := range splitLines(content) {
		var event struct {
			Event string   `json:"event"`
			Argv  []string `json:"argv"`
		}
		if json.Unmarshal(line, &event) != nil || event.Event != gitStartEvent {
			continue
		}
		count.Total++
		count.BySubcommand[gitSubcommand(event.Argv)]++
	}
	return count
}

// gitSubcommand is the command a Git process ran: the first argument that is
// neither an option nor an option's value, or the helper's own name when Git
// started one of its helpers, such as git-remote-https.
func gitSubcommand(argv []string) string {
	if len(argv) == 0 {
		return unknownGitSubcommand
	}
	if name := filepath.Base(argv[0]); name != gitProgramName {
		return name
	}
	for index := 1; index < len(argv); index++ {
		argument := argv[index]
		if slices.Contains(gitValuedOptions, argument) {
			index++
			continue
		}
		if strings.HasPrefix(argument, "-") {
			continue
		}
		return argument
	}
	return unknownGitSubcommand
}

func splitLines(content []byte) [][]byte {
	lines := [][]byte{}
	for _, line := range bytes.Split(content, []byte{'\n'}) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		lines = append(lines, line)
	}
	return lines
}

// modesChecks are the expectations a dispat cell is gated on. None of them
// is about time: a mode being slower is a record, never a failure.
func modesChecks(cell modesCell, tool string, result modesResult) []check {
	checks := []check{}
	nodes := map[string]bool{}
	for index := range cell.ExecutorCount {
		nodes[modesNodeNamePrefix+strconv.Itoa(index+1)] = true
	}
	for _, mode := range result.Modes {
		if mode.Mode == localMode {
			checks = append(checks, check{Name: fmt.Sprintf(checkLocalCompletedFormat, mode.Mode, result.RepetitionsPlanned),
				OK: len(mode.Runs) == result.RepetitionsPlanned && areRunsComplete(mode.Runs, nil) && areRunsComplete(mode.Evidence, nil)})
			continue
		}
		checks = append(checks, check{Name: fmt.Sprintf(checkCompletedFormat, mode.Mode, result.RepetitionsPlanned),
			OK: len(mode.Runs) == result.RepetitionsPlanned && areRunsComplete(mode.Runs, nodes) && areRunsComplete(mode.Evidence, nodes)})
	}
	if isDependentShape(cell) && !cell.IsRelease {
		checks = append(checks, check{Name: checkChainOrderText, OK: isOrderHonoured(result.Modes)})
	}
	if tool != dispatTool {
		return checks
	}
	checks = append(checks, check{Name: checkPlanText, OK: isPlanShared(result.Modes)})
	if !cell.IsRelease {
		return checks
	}
	checks = append(checks, check{Name: checkHybridExposureText, OK: isHybridUnexposed(result.Modes)},
		check{Name: checkAlternationText, OK: isOrderHonoured(result.Modes)},
		check{Name: checkFirstOnlyText, OK: areFirstOnlyStepsLocal(result.Modes, nodes)})
	return checks
}

// areRunsComplete holds every build to one of the named executors; a local
// run passes no executors, and its builds may run wherever its tool puts them.
func areRunsComplete(runs []modeRun, nodes map[string]bool) bool {
	for _, run := range runs {
		if run.Status != completedStatus || run.WallSeconds == nil {
			return false
		}
		for _, task := range run.Tasks {
			if nodes != nil && task.Kind == holdBuildKind && !nodes[task.Node] {
				return false
			}
		}
	}
	return true
}

// isPlanShared compares the distributed modes that ran one fixture, which
// fix a plan digest. A package-script fixture starts its builds with another
// command, so its plan is its own and is compared only with the other modes
// run through it. A local run fixes no distributed plan and is left out, so a
// cell that ran only locally has nothing to compare.
func isPlanShared(modes []modeRecord) bool {
	digests := map[string]string{}
	isDistributed := false
	for _, mode := range modes {
		if mode.Mode == localMode {
			continue
		}
		isDistributed = true
		for _, run := range mode.Runs {
			if run.PlanDigest == "" {
				return false
			}
			if digests[mode.Runner] == "" {
				digests[mode.Runner] = run.PlanDigest
			}
			if run.PlanDigest != digests[mode.Runner] {
				return false
			}
		}
	}
	return len(digests) > 0 || !isDistributed
}

func isHybridUnexposed(modes []modeRecord) bool {
	for _, mode := range modes {
		if mode.Mode != hybridMode {
			continue
		}
		for _, run := range mode.Runs {
			if run.Counts == nil || run.Counts.EffectCommandBytes == nil || *run.Counts.EffectCommandBytes != 0 {
				return false
			}
		}
		return len(mode.Runs) > 0
	}
	return true
}

func isOrderHonoured(modes []modeRecord) bool {
	for _, mode := range modes {
		for _, run := range mode.Runs {
			if run.Status != completedStatus || len(run.OrderViolations) > 0 {
				return false
			}
		}
	}
	return true
}

func areFirstOnlyStepsLocal(modes []modeRecord, nodes map[string]bool) bool {
	for _, mode := range modes {
		for _, run := range mode.Runs {
			for _, task := range run.Tasks {
				if task.Kind == holdSignKind && nodes[task.Node] {
					return false
				}
			}
		}
	}
	return true
}

func areChecksHeld(checks []check) bool {
	if len(checks) == 0 {
		return false
	}
	for _, item := range checks {
		if !item.OK {
			return false
		}
	}
	return true
}

func failedChecksReason(checks []check) string {
	failed := []string{}
	for _, item := range checks {
		if !item.OK {
			failed = append(failed, item.Name)
		}
	}
	if len(failed) == 0 {
		return missingCheckReasonText
	}
	return strings.Join(failed, "; ")
}
