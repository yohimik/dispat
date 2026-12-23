//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// The lease hand-over (SPEC §28): a node whose one slot is busy with the
// task it just finished sends that task's Result with a continuation whose
// lease intent takes over the finished task's lease weight. The scenarios
// read the node's durable slot journal under its own lock while the run
// goes, so every step is checked where the node keeps it. The durable
// node-slot backend and the crash points need a Unix system.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	leaseHandoverChainLength = 5
	// leaseHandoverTaskSuffix makes a chain package's task of the sweep.
	leaseHandoverTaskSuffix = ":run"
	leaseHandoverTaskScript = `sleep 0.2 && printf '%s %s %s\n' ran "$DISPAT_PACKAGE" "$(pwd)" >> "$DISPAT_IT_EXECUTION_LOG"`
	// leaseHandoverSpanScript also logs when a task's command starts, so the
	// log's order shows whether two commands ever ran at once.
	leaseHandoverSpanScript = `printf '%s %s\n' start "$DISPAT_PACKAGE" >> "$DISPAT_IT_EXECUTION_LOG" && ` +
		leaseHandoverTaskScript
	leaseHandoverSpanStart         = "start"
	leaseHandoverSpanEnd           = "ran"
	leaseHandoverSampleInterval    = 15 * time.Millisecond
	leaseHandoverTakenMessage      = "continuation takes over the finished task's slot"
	leaseHandoverAttachedText      = "continuation attached to the result"
	leaseHandoverContinuationField = "continuation"
	leaseHandoverVersion           = 2
	leaseHandoverOrdinaryKind      = 1
	leaseHandoverReleasedMessage   = "handed-over continuation was not admitted"
	// leaseHandoverUnsentMessage and leaseHandoverNotSentOutcome are what a
	// node logs when a Result it could not send leaves its continuation
	// unsent, and when its poll then releases that continuation.
	leaseHandoverUnsentMessage  = "result was not sent; its reserved continuation is released"
	leaseHandoverNotSentOutcome = `"outcome":"not sent"`
	// leaseHandoverResultPackPattern is the node's export of a Result's pack;
	// the chain's second one fails, after its continuation was reserved.
	leaseHandoverResultPackPattern = "*pack-objects --stdout --revs*"
	leaseHandoverFailedResultPack  = 2
	leaseHandoverRetryAttempts     = 2
	leaseHandoverUnsentSlots       = 2
	// leaseHandoverReconciliationText is what the first node says when it
	// leaves a run whose lost Result keeps a pickup unsettled.
	leaseHandoverReconciliationText = "remains active for exact reconciliation"
	// leaseHandoverAnswerHoldPast is longer than the first node holds a
	// Result's answer for its T2.
	leaseHandoverAnswerHoldPast   = time.Second
	leaseHandoverRecoveredMessage = "the node slot journal holds a lease hand-over left by an earlier process"
	// An earlier release refuses a journal whose summary has the hand-over
	// version as an invalid summary.
	leaseHandoverPreviousRefusalText = "invalid node slot summary"
	leaseHandoverPreviousRefusalWait = 30 * time.Second
	leaseHandoverPreviousServeWait   = 2 * time.Second
	leaseHandoverRunWait             = 60 * time.Second
	leaseHandoverPreviousServedText  = "worker started"
	// A Result that carries a continuation is the one whose first node looks
	// the continuation's claim and the Result up on two task branches in one
	// listing (choreography_continuation_broker.go); an ordinary Result reads
	// one. The first Result need not carry one: a node attaches a
	// continuation only where its feed already shows the next task, which a
	// TinyGo node on arm64 did not for the chain's first task. The first node
	// then prepares the consumer the settlement makes ready with write-tree
	// before it builds T2.
	leaseHandoverContinuationPattern = "*ls-remote --heads -- * refs/heads/dispat-task-* refs/heads/dispat-task-*"
	leaseHandoverPreparationPattern  = "*write-tree*"
	// leaseHandoverConcurrentCaptures is how many captures the first node
	// starts at once after it received that Result: the settlement
	// transaction's preparation of the next task and one beside it, in either
	// order, so both are held.
	leaseHandoverConcurrentCaptures = 2
)

// leaseHandoverChain is a chain of leaseHandoverChainLength packages, each
// consuming the one before it, all placed on the one worker node.
func leaseHandoverChain() []string {
	return packageNames(leaseHandoverChainLength, "step")
}

// newLeaseHandoverRig is a chain on one worker node of one slot.
func newLeaseHandoverRig(t *testing.T, script string, adjust ...func(*models.File)) *executionRig {
	t.Helper()
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	chain := leaseHandoverChain()
	cfg := libsConfig(echoBuild, 1)
	cfg.Scripts["tests"] = models.Script{script}
	for index := 1; index < len(chain); index++ {
		cfg.Dependencies = append(cfg.Dependencies, models.DependencyConfig{Consumer: chain[index], Provider: chain[index-1]})
	}
	cfg.LogLevel = "debug"
	cfg.Execution = &models.ExecutionConfig{SecretEnv: executionSecretEnv,
		Workers:  []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
		Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 30, Task: 10, Cancel: 3}}
	executionSweepPinnedToWorkers(&cfg)
	for _, change := range adjust {
		change(&cfg)
	}
	for _, name := range chain {
		repo.SeedPackage("packages", name)
	}
	repo.WriteFile(".gitignore", "/coverage/\n")
	repo.WriteConfigModel(cfg)
	repo.Commit("feat(" + strings.Join(chain, ",") + "): bootstrap the hand-over chain")
	return newExecutionRigOver(t, repo, mailbox)
}

// leaseHandoverNode is the chain's one-slot worker node.
func leaseHandoverNodeConfig(rig *executionRig) models.File {
	return executionWorkerConfig(rig.mailbox, func(settings *models.ExecutionConfig) {
		settings.Concurrency = models.Int(1)
	})
}

// leaseHandoverJournal is a node's durable slot journal as the test reads
// it: the folder under the node's configuration home.
type leaseHandoverJournal struct {
	dir string
}

func newLeaseHandoverJournal(worker *executionWorker, node string) leaseHandoverJournal {
	return newLeaseHandoverJournalIn(filepath.Join(worker.stateDir, "home"), node)
}

// newLeaseHandoverJournalIn is the journal of a node whose home is home.
func newLeaseHandoverJournalIn(home, node string) leaseHandoverJournal {
	sum := sha256.Sum256([]byte(node))
	return leaseHandoverJournal{dir: filepath.Join(home, "config", "dispat", "node-state", hex.EncodeToString(sum[:]))}
}

// leaseHandoverSample is one consistent read of the journal.
type leaseHandoverSample struct {
	Version, Used, Capacity, Leases, Weight, Shared, Handovers int
	at                                                         time.Time
}

type leaseHandoverLease struct {
	Intent struct {
		Weight int `json:"weight"`
	} `json:"intent"`
}

// read takes the journal's own lock, as every process of the node does, and
// reads the summary, the leases and the hand-over records together. A
// journal not created yet reads as absent.
func (j leaseHandoverJournal) read(t *testing.T) (leaseHandoverSample, bool) {
	t.Helper()
	lock, err := os.OpenFile(filepath.Join(j.dir, "slots.lock"), os.O_RDWR, 0)
	if os.IsNotExist(err) {
		return leaseHandoverSample{}, false
	}
	require.NoError(t, err)
	defer lock.Close()
	require.NoError(t, syscall.Flock(int(lock.Fd()), syscall.LOCK_EX))
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	var summary struct {
		Version  int `json:"version"`
		Capacity int `json:"capacity"`
		Used     int `json:"used"`
	}
	document, err := os.ReadFile(filepath.Join(j.dir, "slots.json"))
	if os.IsNotExist(err) {
		return leaseHandoverSample{}, false
	}
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(document, &summary))
	sample := leaseHandoverSample{Version: summary.Version, Used: summary.Used, Capacity: summary.Capacity}
	for _, path := range j.documents(t, "leases") {
		var lease leaseHandoverLease
		document, err := os.ReadFile(path)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(document, &lease))
		sample.Leases++
		sample.Weight += lease.Intent.Weight
	}
	for _, path := range j.documents(t, "handovers") {
		var record struct {
			Predecessor leaseHandoverLease `json:"predecessor"`
			Successor   leaseHandoverLease `json:"successor"`
		}
		document, err := os.ReadFile(path)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(document, &record))
		sample.Handovers++
		sample.Shared += min(record.Predecessor.Intent.Weight, record.Successor.Intent.Weight)
	}
	return sample, true
}

func (j leaseHandoverJournal) documents(t *testing.T, folder string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(j.dir, folder, "*.json"))
	require.NoError(t, err)
	return paths
}

// requireConsistent asserts what every count of the node's slots must
// agree on: the summary's used capacity is the leases' weight with the
// shared weight counted once, it never exceeds the capacity, and the
// summary carries the hand-over version exactly while a record exists.
func (s leaseHandoverSample) requireConsistent(t *testing.T) {
	t.Helper()
	require.Equal(t, s.Weight-s.Shared, s.Used, "%+v", s)
	require.LessOrEqual(t, s.Used, s.Capacity, "%+v", s)
	require.Equal(t, s.Handovers > 0, s.Version == leaseHandoverVersion, "%+v", s)
}

// leaseHandoverSampler reads the journal over and over while a run goes.
type leaseHandoverSampler struct {
	journal leaseHandoverJournal
	stop    chan struct{}
	done    sync.WaitGroup
	mu      sync.Mutex
	samples []leaseHandoverSample
}

func startLeaseHandoverSampler(t *testing.T, journal leaseHandoverJournal) *leaseHandoverSampler {
	s := &leaseHandoverSampler{journal: journal, stop: make(chan struct{})}
	s.done.Add(1)
	go func() {
		defer s.done.Done()
		for {
			if sample, ok := journal.read(t); ok {
				sample.at = time.Now()
				s.mu.Lock()
				s.samples = append(s.samples, sample)
				s.mu.Unlock()
			}
			select {
			case <-s.stop:
				return
			case <-time.After(leaseHandoverSampleInterval):
			}
		}
	}()
	return s
}

func (s *leaseHandoverSampler) finish() []leaseHandoverSample {
	close(s.stop)
	s.done.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.samples
}

// TestExecutionLeaseHandoverRunsAChainOnAOneSlotNodeThroughContinuations:
// on a node of one slot, every task of a chain after the first is claimed
// by the continuation its predecessor's Result carried, whose intent took
// over the predecessor's lease: the node proposes once in the ordinary way,
// and its journal, read under its lock all along, holds used capacity 1
// whenever a task is leased and counts the shared weight once. No two
// commands ever run on the shared weight: every command's end is logged
// before the next one's start.
func TestExecutionLeaseHandoverRunsAChainOnAOneSlotNodeThroughContinuations(t *testing.T) {
	rig := newLeaseHandoverRig(t, leaseHandoverSpanScript)
	node := rig.startWorker(leaseHandoverNodeConfig(rig), 0)
	sampler := startLeaseHandoverSampler(t, newLeaseHandoverJournal(node, executionNode))
	res := rig.sweep(nil, "--distribution-mode", "compilation")
	samples := sampler.finish()
	reply := stopAll(t, []*executionWorker{node})[0]
	log := reply.Stdout + reply.Stderr
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s\nnode:\n%s", res.Stdout, res.Stderr, log)
	handovers := strings.Count(log, leaseHandoverTakenMessage)
	granted := strings.Count(log, leaseHandoverGrantedOutcome)
	proposals := strings.Count(log, pinnedClaimProposedMessage)
	seenHandover := 0
	for _, sample := range samples {
		sample.requireConsistent(t)
		if sample.Handovers > 0 {
			seenHandover++
			require.Equal(t, 1, sample.Used, "%+v", sample)
		}
	}
	t.Logf("%d samples, %d with a hand-over; %d hand-overs, %d continuations granted, %d ordinary proposals; "+
		"longest hand-over held %s", len(samples), seenHandover, handovers, granted, proposals,
		leaseHandoverLongestHeld(samples))
	require.LessOrEqual(t, granted, handovers, "a continuation is granted only on a hand-over")
	require.LessOrEqual(t, handovers, leaseHandoverChainLength-1, "the first task is never handed over")
	// Where a settlement transaction lands after the answer hold, the
	// continuation is refused and its task proposed in the ordinary way.
	timing := harness.TimingBounds(t)
	require.Equal(timing, leaseHandoverChainLength-1, handovers, "every task after the first is handed over:\n%s", log)
	require.Equal(timing, leaseHandoverChainLength-1, granted)
	require.Equal(timing, leaseHandoverOrdinaryKind, proposals, "only the first task is proposed in the ordinary way")
	require.Positive(timing, seenHandover, "the journal was read while a hand-over was held")
	final, ok := newLeaseHandoverJournal(node, executionNode).read(t)
	require.True(t, ok)
	require.Equal(t, leaseHandoverSample{Version: 1, Capacity: 1}, final, "every lease settled")
	counts, _ := pinnedLedgerCounts(t, rig.mailbox)
	require.Equal(t, leaseHandoverChainLength, counts[pickupFailoverClaimKind])
	requireLeaseHandoverCommandsApart(t, rig)
}

// TestExecutionLeaseHandoverReleasesTheContinuationOfAResultNeverSent: a
// node of two slots runs a chain whose second Result's pack cannot be
// exported, after that Result's continuation was reserved on the node's
// other slot. The Result is never sent, so the continuation never left the
// node: the node releases its intent and its slot at its next poll. The
// finished task's attempt ends without its Result, its contact is lost and
// it is retried, and the node claims the retry on the slot the continuation
// gave back and runs the rest of the chain: every task runs. Before, the
// unsent continuation kept that slot and its task for as long as the first
// node answered, and with the failed attempt's own lease on the other slot
// the node could claim nothing, and the run stalled. That lease stays held
// while the node serves (a lease whose Result could not be returned is
// settled by the node's recovery when it starts again), its share of the
// run's budget too, so the run has a budget of two, and its pickup stays
// unsettled, so the first node leaves the run for exact reconciliation as
// for any lost Result.
func TestExecutionLeaseHandoverReleasesTheContinuationOfAResultNeverSent(t *testing.T) {
	rig := newLeaseHandoverRig(t, leaseHandoverTaskScript, func(cfg *models.File) {
		cfg.Execution.MaxAttempts = models.Int(leaseHandoverRetryAttempts)
		cfg.Execution.RetryAfterUncertainAttempt = true
		// The failed attempt, whose contact is lost, holds its share of the
		// run's budget until its signed release, as it holds its node slot:
		// the retry needs a second one of each.
		cfg.Concurrency = []int{leaseHandoverUnsentSlots}
	})
	fault := harness.NewGitFault(t, harness.GitFault{Pattern: leaseHandoverResultPackPattern,
		Nth: leaseHandoverFailedResultPack})
	cfg := executionWorkerConfig(rig.mailbox, func(settings *models.ExecutionConfig) {
		settings.Concurrency = models.Int(leaseHandoverUnsentSlots)
	})
	node := rig.startWorker(cfg, 0, fault.Env()...)
	journal := newLeaseHandoverJournal(node, executionNode)
	sampler := startLeaseHandoverSampler(t, journal)
	res := rig.sweep(nil, "--distribution-mode", "compilation")
	samples := sampler.finish()
	reply := stopAll(t, []*executionWorker{node})[0]
	log := reply.Stdout + reply.Stderr
	diagnostic := fmt.Sprintf("stdout:\n%s\nstderr:\n%s\nnode:\n%s\nfault:\n%s", res.Stdout, res.Stderr, log, fault.Record())
	require.GreaterOrEqual(t, fault.Matches(), leaseHandoverFailedResultPack, "the second Result's pack export was failed")
	for _, sample := range samples {
		sample.requireConsistent(t)
		require.LessOrEqual(t, sample.Used, leaseHandoverUnsentSlots, "%+v", sample)
	}
	unsent := strings.Count(log, leaseHandoverUnsentMessage)
	released := strings.Count(log, leaseHandoverNotSentOutcome)
	t.Logf("%d continuations left unsent, %d released as not sent", unsent, released)
	require.Equal(t, unsent, released, "every unsent continuation is released:\n%s", diagnostic)
	// Whether the failed Result carried a continuation is the node's choice
	// (its feed must show the next task); it does where the machine answers
	// promptly.
	require.Equal(harness.TimingBounds(t), 1, unsent, diagnostic)
	counts, _ := pinnedLedgerCounts(t, rig.mailbox)
	require.Equal(t, leaseHandoverChainLength+1, counts[pickupFailoverClaimKind],
		"every task is claimed, the failed one twice:\n%s", diagnostic)
	content, err := os.ReadFile(rig.builds)
	require.NoError(t, err)
	require.Equal(t, leaseHandoverChainLength+1, strings.Count(string(content), leaseHandoverSpanEnd+" "),
		"every task ran, the failed one twice:\n%s", content)
	// The attempt whose Result was lost keeps its pickup unsettled, so the
	// first node leaves the run for exact reconciliation, as for any lost
	// Result, and nothing else fails it.
	if res.Code != 0 {
		require.Contains(t, res.Stdout+res.Stderr, leaseHandoverReconciliationText, diagnostic)
	}
}

// requireLeaseHandoverCommandsApart reads the commands' start and end lines,
// appended in the order they happened, and requires each command to end
// before the next one starts.
func requireLeaseHandoverCommandsApart(t *testing.T, rig *executionRig) {
	t.Helper()
	content, err := os.ReadFile(rig.builds)
	require.NoError(t, err)
	var spans []string
	for _, line := range strings.Split(strings.TrimSpace(string(content)), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || (fields[0] != leaseHandoverSpanStart && fields[0] != leaseHandoverSpanEnd) {
			continue
		}
		spans = append(spans, fields[0]+" "+fields[1])
	}
	require.Len(t, spans, 2*leaseHandoverChainLength, "%s", content)
	for index := 0; index < len(spans); index += 2 {
		pkg := strings.TrimPrefix(spans[index], leaseHandoverSpanStart+" ")
		require.Equal(t, leaseHandoverSpanStart+" "+pkg, spans[index], "a command starts only after the last one ended:\n%s", content)
		require.Equal(t, leaseHandoverSpanEnd+" "+pkg, spans[index+1], "the command that started ends next:\n%s", content)
	}
}

// leaseHandoverLongestHeld is the longest stretch of samples during which
// a hand-over record existed: how long the finished task's lease waited for
// its finality while its continuation already held the weight.
func leaseHandoverLongestHeld(samples []leaseHandoverSample) time.Duration {
	var longest time.Duration
	var since time.Time
	for _, sample := range samples {
		if sample.Handovers == 0 {
			since = time.Time{}
			continue
		}
		if since.IsZero() {
			since = sample.at
		}
		longest = max(longest, sample.at.Sub(since))
	}
	return longest
}

// TestExecutionLeaseHandoverRefusedContinuationReturnsTheWeight: the first
// node's T2 push for the first task is held past the time it holds a
// Result's answer, so it refuses the continuation durably before it
// answers. The node releases the continuation's intent and nothing the
// finished task's lease holds, keeps used capacity 1 until that lease's
// finality, and proposes the next task in the ordinary way.
func TestExecutionLeaseHandoverRefusedContinuationReturnsTheWeight(t *testing.T) {
	rig := newLeaseHandoverRig(t, leaseHandoverTaskScript)
	node := rig.startWorker(leaseHandoverNodeConfig(rig), 0)
	journal := newLeaseHandoverJournal(node, executionNode)
	sampler := startLeaseHandoverSampler(t, journal)
	held := harness.NewGitFault(t, harness.GitFault{ArmAfter: leaseHandoverContinuationPattern,
		Pattern: leaseHandoverPreparationPattern, Nth: 1, Onward: true, Through: leaseHandoverConcurrentCaptures,
		Hold: true})
	first := rig.repo.StartReleaseEnv(append(rig.env(), held.Env()...), "run", "tests", "--since", "all",
		"--return-endpoint", rig.returnURL, "--distribution-mode", "compilation")
	deadline := time.After(settlementTransactionWait)
	for !held.IsHeld() {
		select {
		case <-deadline:
			held.Resume()
			result := first.Wait()
			t.Fatalf("the settlement push was not held; matches=%d\n%s\n%s", held.Matches(), held.Record(), result.Stderr)
		case <-time.After(settlementTransactionPoll):
		}
	}
	time.Sleep(leaseHandoverAnswerHoldPast)
	held.Resume()
	res := first.Wait()
	samples := sampler.finish()
	reply := stopAll(t, []*executionWorker{node})[0]
	log := reply.Stdout + reply.Stderr
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s\nnode:\n%s", res.Stdout, res.Stderr, log)
	for _, sample := range samples {
		sample.requireConsistent(t)
		require.LessOrEqual(t, sample.Used, 1, "%+v", sample)
	}
	taken := strings.Count(log, leaseHandoverTakenMessage)
	refused := strings.Count(log, leaseHandoverRefusedOutcome)
	granted := strings.Count(log, leaseHandoverGrantedOutcome)
	proposals := strings.Count(log, pinnedClaimProposedMessage)
	t.Logf("%d hand-overs, %d continuations granted, %d refused, %d ordinary proposals", taken, granted, refused, proposals)
	require.Positive(t, refused, "the continuation whose settlement was held is refused:\n%s\n%s", held.Record(), log)
	require.Equal(t, refused, strings.Count(log, leaseHandoverReleasedMessage), "each refusal is warned about once")
	require.LessOrEqual(t, granted+refused, taken, "a continuation is answered only on a hand-over")
	require.GreaterOrEqual(t, proposals, leaseHandoverOrdinaryKind+1, "the refused task is proposed in the ordinary way")
	// The held settlement is the one refusal the scenario forces; any other
	// comes from a settlement that landed after the answer hold. Which tasks
	// travel as continuations is the node's choice: the first Result carries
	// none where the node's feed does not show the next task yet, so the
	// counts are held to each other, not to the chain's length.
	timing := harness.TimingBounds(t)
	require.Equal(timing, 1, refused, log)
	require.Equal(timing, granted+refused, taken, "every hand-over is answered:\n%s", log)
	require.Equal(timing, leaseHandoverChainLength-granted, proposals,
		"every task no continuation took is proposed once in the ordinary way")
	final, ok := journal.read(t)
	require.True(t, ok)
	require.Equal(t, leaseHandoverSample{Version: 1, Capacity: 1}, final, "every lease settled")
	counts, _ := pinnedLedgerCounts(t, rig.mailbox)
	require.Equal(t, leaseHandoverChainLength, counts[pickupFailoverClaimKind])
}

// leaseHandoverCrash is a run whose node died while it held a hand-over:
// its Result and continuation were sent, the first node held the answer
// while its T2 preparation was held, and the node was killed.
type leaseHandoverCrash struct {
	rig     *executionRig
	cfg     models.File
	home    []string
	journal leaseHandoverJournal
	first   *harness.Proc
	held    *harness.GitFault
	// continuation is the task the killed node's held hand-over names, as
	// the node logged it: the first Result need not carry a continuation,
	// so it is not the chain's second task in every run.
	continuation string
}

// crashLeaseHandoverNode kills the node once its journal holds the
// hand-over. Where previous names an earlier release, that release's node
// serves first on the same home and creates the journal.
func crashLeaseHandoverNode(t *testing.T, previous string) *leaseHandoverCrash {
	t.Helper()
	rig := newLeaseHandoverRig(t, leaseHandoverTaskScript)
	cfg := leaseHandoverNodeConfig(rig)
	state := t.TempDir()
	crash := &leaseHandoverCrash{rig: rig, cfg: cfg, home: executionNodeHomeEnv(t, state),
		journal: newLeaseHandoverJournalIn(filepath.Join(state, "home"), executionNode)}
	if previous != "" {
		crash.servePrevious(t, previous)
		created, ok := crash.journal.read(t)
		require.True(t, ok, "the earlier release created the journal")
		require.Equal(t, leaseHandoverSample{Version: 1, Capacity: 1}, created)
	}
	node := rig.startWorker(cfg, 0, crash.home...)
	crash.held = harness.NewGitFault(t, harness.GitFault{ArmAfter: leaseHandoverContinuationPattern,
		Pattern: leaseHandoverPreparationPattern, Nth: 1, Onward: true, Through: leaseHandoverConcurrentCaptures,
		Hold: true})
	crash.first = rig.repo.StartReleaseEnv(append(rig.env(), crash.held.Env()...), "run", "tests", "--since", "all",
		"--return-endpoint", rig.returnURL, "--distribution-mode", "compilation")
	deadline := time.After(settlementTransactionWait)
	for {
		sample, ok := crash.journal.read(t)
		if crash.held.IsHeld() && ok && sample.Handovers == 1 {
			sample.requireConsistent(t)
			require.Equal(t, 1, sample.Used)
			break
		}
		select {
		case <-deadline:
			crash.held.Resume()
			result := crash.first.Wait()
			t.Fatalf("the hand-over was not held; matches=%d\n%s\n%s", crash.held.Matches(), crash.held.Record(), result.Stderr)
		case <-time.After(settlementTransactionPoll):
		}
	}
	node.proc.Signal(syscall.SIGKILL)
	killed := node.proc.Wait()
	for _, event := range harness.ParseEvents(killed.Stdout + "\n" + killed.Stderr) {
		if event.Str("message") == leaseHandoverTakenMessage {
			crash.continuation = event.Str(leaseHandoverContinuationField)
		}
	}
	require.NotEmpty(t, crash.continuation, "the killed node logged the hand-over it held:\n%s", killed.Stdout)
	return crash
}

// restartNode starts this release's node again on the same slot journal.
func (c *leaseHandoverCrash) restartNode(t *testing.T) *executionWorker {
	t.Helper()
	return c.rig.startWorker(c.cfg, 0, c.home...)
}

// awaitRecovered waits until the restarted node's recovery settled the
// finished task's lease from its signed finality: the record is gone. The
// killed node's request ended while the first node held its answer, so the
// first node refused the continuation durably (SPEC vector 62), and the
// continuation's intent is released as soon as the node reads that refusal:
// the one slot is never counted twice, and is used once at most.
func (c *leaseHandoverCrash) awaitRecovered(t *testing.T) leaseHandoverSample {
	t.Helper()
	deadline := time.After(settlementTransactionWait)
	for {
		sample, ok := c.journal.read(t)
		require.True(t, ok)
		sample.requireConsistent(t)
		require.LessOrEqual(t, sample.Used, 1, "%+v", sample)
		if sample.Handovers == 0 {
			return sample
		}
		select {
		case <-deadline:
			t.Fatalf("the restarted node did not settle the finished task's lease: %+v", sample)
		case <-time.After(settlementTransactionPoll):
		}
	}
}

// finish lets the first node go on and waits for the run. The continuation
// whose answer the killed node never read is decided by the first node
// alone; an accepted claim whose node died is an unknown outcome (SPEC
// vector 14), so the run may end at the task deadline. Whatever it decides,
// no command runs twice and the journal counts every lease once.
func (c *leaseHandoverCrash) finish(t *testing.T, node *executionWorker) string {
	t.Helper()
	c.held.Resume()
	res := c.first.WaitFor(leaseHandoverRunWait)
	reply := stopAll(t, []*executionWorker{node})[0]
	log := reply.Stdout + reply.Stderr
	t.Logf("run exit %d", res.Code)
	sample, ok := c.journal.read(t)
	require.True(t, ok)
	sample.requireConsistent(t)
	require.Zero(t, sample.Handovers)
	content, err := os.ReadFile(c.rig.builds)
	require.NoError(t, err)
	for _, name := range leaseHandoverChain() {
		require.LessOrEqual(t, strings.Count(string(content), " "+name+" "), 1, "%s ran once at most:\n%s", name, content)
	}
	return log
}

// TestExecutionLeaseHandoverNodeRestartsWithAHandoverRecord: a node killed
// after it handed its finished task's lease over to a continuation and
// while the first node held the answer restarts on a journal that holds the
// hand-over: it opens it with the shared weight counted once, warns that it
// recovers a hand-over, settles the finished task's lease from its signed
// finality, used capacity 1 at most at every read. The first node refused
// the continuation durably when the killed node's request ended, so the
// package settlement transaction does not admit it for a node that never
// read an answer; no command runs twice.
func TestExecutionLeaseHandoverNodeRestartsWithAHandoverRecord(t *testing.T) {
	crash := crashLeaseHandoverNode(t, "")
	node := crash.restartNode(t)
	recovered := crash.awaitRecovered(t)
	require.Equal(t, recovered.Used, recovered.Weight, "%+v", recovered)
	log := crash.finish(t, node)
	require.Contains(t, log, leaseHandoverRecoveredMessage)
	refused, named, others := 0, 0, 0
	for _, event := range executionLateJoinLedgerEvents(t, crash.rig.mailbox) {
		if event.Node != executionNode {
			continue
		}
		if event.Task != crash.continuation {
			if event.Kind == pinnedClaimRefusedKind {
				others++
			}
			continue
		}
		if event.Kind == pinnedClaimRefusedKind {
			refused++
		}
		if event.Kind == pickupFailoverClaimKind && event.SettlementLedgerOID != "" {
			named++
		}
	}
	require.Equal(t, 1, refused, "the refusal of %s is durable although the node never read it", crash.continuation)
	require.Zero(t, named, "no package settlement transaction admits %s", crash.continuation)
	// A later continuation may be refused where its settlement lands after the first node's answer hold.
	require.Zero(harness.TimingBounds(t), others, "no other continuation of the chain is refused")
}

// leaseHandoverJournalBytes is every document of the journal folder, by
// path, for a check that a process changed nothing.
func leaseHandoverJournalBytes(t *testing.T, journal leaseHandoverJournal) map[string]string {
	t.Helper()
	files := map[string]string{}
	require.NoError(t, filepath.WalkDir(journal.dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		files[path] = string(content)
		return err
	}))
	return files
}

// startPreviousNode starts the earlier release's node on the same slot
// journal, with a state folder of its own.
func (c *leaseHandoverCrash) startPreviousNode(t *testing.T, previous string) *harness.Proc {
	t.Helper()
	root := writeNodeConfig(t, c.cfg)
	env := append([]string{executionSecretEnv + "=" + executionSecret}, c.home...)
	return c.rig.repo.StartCommandBinEnv(previous, env, "choreographer", "--root", root,
		"--state-dir", t.TempDir(), "--idle-timeout", "60")
}

// TestExecutionLeaseHandoverJournalFailsClosedForAPreviousRelease: an
// earlier release that does not know the lease hand-over refuses to serve
// on a slot journal that holds one, before it runs or counts anything, and
// leaves every byte of the journal as it was; once this release's node
// settled the hand-over, the journal is the format the earlier release
// reads, with any lease still held counted as it is, and it serves on it.
// The earlier release also created the journal this release then used.
// It needs the earlier binary in DISPAT_IT_PREVIOUS_BINARY.
func TestExecutionLeaseHandoverJournalFailsClosedForAPreviousRelease(t *testing.T) {
	previous := executionClaimBindingPreviousBinary(t)
	crash := crashLeaseHandoverNode(t, previous)
	before := leaseHandoverJournalBytes(t, crash.journal)
	refused := crash.startPreviousNode(t, previous).WaitFor(leaseHandoverPreviousRefusalWait)
	require.NotEqual(t, 0, refused.Code, "stdout:\n%s\nstderr:\n%s", refused.Stdout, refused.Stderr)
	require.Contains(t, refused.Stdout+refused.Stderr, leaseHandoverPreviousRefusalText)
	require.Equal(t, before, leaseHandoverJournalBytes(t, crash.journal), "the earlier release changed nothing")
	node := crash.restartNode(t)
	crash.awaitRecovered(t)
	crash.finish(t, node)
	settled, ok := crash.journal.read(t)
	require.True(t, ok)
	crash.servePrevious(t, previous)
	sample, ok := crash.journal.read(t)
	require.True(t, ok)
	sample.requireConsistent(t)
	require.Equal(t, settled.Used, sample.Used, "the earlier release counts the held leases as they are")
}

// servePrevious runs the earlier release's node on the journal for a moment
// and asserts that it served and refused nothing.
func (c *leaseHandoverCrash) servePrevious(t *testing.T, previous string) {
	t.Helper()
	serving := c.startPreviousNode(t, previous)
	time.Sleep(leaseHandoverPreviousServeWait)
	serving.Signal(syscall.SIGINT)
	served := serving.WaitFor(leaseHandoverPreviousRefusalWait)
	require.NotContains(t, served.Stdout+served.Stderr, leaseHandoverPreviousRefusalText,
		"stdout:\n%s\nstderr:\n%s", served.Stdout, served.Stderr)
	require.Contains(t, served.Stdout+served.Stderr, leaseHandoverPreviousServedText)
}
