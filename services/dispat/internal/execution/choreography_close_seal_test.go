// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const (
	closeSealExecutorOwnedTask = "app:0:"
	closeSealExecutorPackage   = "app"
	closeSealFirstNode         = "node-a"
	closeSealPackagedTask      = "core:test"
	closeSealPackage           = "core"
	closeSealIdleTask          = "core:lint"
	closeSealLastTask          = "core:zip"
	closeSealWarnLevel         = "warn"
	closeSealRefusalReads      = 16
	// closeSealErrorPrefixEnd ends the package prefix of an error text.
	closeSealErrorPrefixEnd = "execution: "
	closeSealDebugLevel     = "debug"
	// closeSealOtherPackage is the package of a second packaged task.
	closeSealOtherPackage = "web"
	// closeSealClaimPrefix and closeSealResultPrefix name a task's claim
	// proposal and Result in these tests.
	closeSealClaimPrefix  = "close-seal-claim-"
	closeSealResultPrefix = "close-seal-result-"
	// closeSealOwnershipLost is the test's own first-node ownership error.
	closeSealOwnershipLost = "close seal test: first-node ownership lost"
	// closeNormalSealLedgerListings is how often a close that seals normally
	// lists the ledger: once for the fence and once for the seal. A refused
	// normal seal costs a third (closeLedgerListings).
	closeNormalSealLedgerListings = 2
)

// closeSealLogLine is the part of a close's log line these tests read.
type closeSealLogLine struct {
	Level   string `json:"level"`
	Message string `json:"message"`
	Error   string `json:"error"`
	Aborted *bool  `json:"aborted"`
}

// closeSealLines decodes a close's JSON log lines.
func closeSealLines(t *testing.T, logs *bytes.Buffer) []closeSealLogLine {
	t.Helper()
	var lines []closeSealLogLine
	for _, raw := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		if raw == "" {
			continue
		}
		var line closeSealLogLine
		require.NoError(t, json.Unmarshal([]byte(raw), &line), raw)
		lines = append(lines, line)
	}
	return lines
}

// closeSealLastEvent is the ledger's last signed event.
func closeSealLastEvent(persist *GitChoreographyPersist) ChoreographyEvent {
	persist.mu.Lock()
	defer persist.mu.Unlock()
	return persist.events[len(persist.events)-1]
}

// closeSealVersionRun is a run of one first-only version task with a
// package, which the first node ran to its terminal: the terminal names its
// Result receipt and no package outcome, and no settlement follows it. The
// coordinator has not closed the run yet.
func closeSealVersionRun(t *testing.T) (*mailboxFixture, *GitChoreographyPersist, *Coordinator) {
	t.Helper()
	fixture, persist, binding, spec := newChoreographyLedgerFixture(t,
		ChoreographyTaskSpec{Task: closeSealExecutorOwnedTask, Package: closeSealExecutorPackage,
			Kind: "version", ExecutorOwned: true, EligibleNodes: []string{closeSealFirstNode}})
	opts := choreographyFixtureBrokerOptions(persist)
	opts.OutcomePolicy = preparedBrokerPolicy{}
	broker, err := RecoverFirstNodeBroker(t.Context(), opts)
	require.NoError(t, err)
	c := &Coordinator{Run: binding.Run, Generation: binding.Generation,
		PlanDigest: binding.PlanDigest, GraphDigest: binding.GraphDigest,
		BootstrapOID: persist.opts.BootstrapOID, GraphRootOID: persist.opts.GraphRootOID,
		Local:                   LocalNode{Name: closeSealFirstNode},
		Pool:                    NewPool(nil, nil, LocalNode{Name: closeSealFirstNode, Capacity: 1}, zerolog.Nop()),
		Links:                   []Link{{Name: closeSealFirstNode, Endpoint: fixture.endpoint}},
		mailboxes:               map[string]*GitMailbox{closeSealFirstNode: fixture.mailbox},
		canonicalMailbox:        fixture.mailbox,
		Limits:                  TransferLimits{MaxManifestBytes: 1 << 20, MaxPackBytes: 1 << 20},
		choreographyInitialized: true, choreographyPersist: persist, choreographyBroker: broker}
	releasePool, err := c.ReserveFirstLocalPool(t.Context(), spec.Task)
	require.NoError(t, err)
	intent := NodeSlotIntent{Run: binding.Run, Task: spec.Task, Attempt: 1, Weight: 1}
	ticket, err := c.BeginChoreographyLocalTask(t.Context(), spec.Task,
		NodeSlotLease{ID: nodeSlotLeaseID(intent), Intent: intent})
	require.NoError(t, err)
	require.NoError(t, ticket.Finish(t.Context(), true, ""))
	releasePool()
	terminal := closeSealLastEvent(persist)
	require.Equal(t, ChoreographyTerminal, terminal.Kind)
	require.NotEmpty(t, terminal.ResultReceiptOID)
	require.Equal(t, closeSealExecutorPackage, terminal.Package)
	require.Empty(t, terminal.PackageOutcome, "the executor settles a first-only task's outcome itself")
	return fixture, persist, c
}

// TestChoreographyExecutorOwnedTerminalSealsRunNormally: a first-only task
// with a package, as a consumer's version task, ends with a terminal that
// names its Result receipt and no package outcome, and no task package
// settlement follows it, because the broker and every replay discharge an
// executor-owned terminal at once. Close seals that run normally and says so
// at debug level, with no warning.
func TestChoreographyExecutorOwnedTerminalSealsRunNormally(t *testing.T) {
	fixture, persist, c := closeSealVersionRun(t)
	var logs bytes.Buffer
	c.Log = zerolog.New(&logs).Level(zerolog.TraceLevel)
	counter := &ledgerListingCounter{transportx: fixture.mailbox.remote}
	fixture.mailbox.remote = counter

	require.NoError(t, c.closeChoreography(t.Context()))

	sealed := closeSealLastEvent(persist)
	require.Equal(t, ChoreographyRunSealed, sealed.Kind)
	require.False(t, sealed.Aborted, "a run whose every task finished is sealed normally")
	sealedLines := 0
	for _, line := range closeSealLines(t, &logs) {
		require.NotEqual(t, closeSealWarnLevel, line.Level, "%+v", line)
		if line.Message == choreographyCloseSealedMessage {
			sealedLines++
			require.Equal(t, closeSealDebugLevel, line.Level)
			require.NotNil(t, line.Aborted)
			require.False(t, *line.Aborted)
		}
	}
	require.Equal(t, 1, sealedLines, "the seal decision is logged once:\n%s", logs.String())
	require.EqualValues(t, closeNormalSealLedgerListings, counter.listings.Load())
}

// TestChoreographyCloseWarnsWhenACompletedRunIsSealedAborted: every task
// of the run reached its terminal, but one that needs a task package
// settlement never got it, so the normal seal is refused. Close still seals
// the run, as aborted, and says at warning level which task kept it from a
// normal seal and which event it lacks. A run with a task that never
// finished is sealed aborted by design, also beside an unsettled terminal,
// and its close says so only at debug level.
func TestChoreographyCloseWarnsWhenACompletedRunIsSealedAborted(t *testing.T) {
	unfinished := strings.SplitN(choreographyLedgerUnfinishedTaskSealErr, closeSealErrorPrefixEnd, 2)[1]
	for _, row := range []struct {
		name           string
		finish         bool
		idle           bool
		level          string
		message        string
		reason         []string
		forbiddenLevel string
	}{
		{name: "a terminal lacks its package settlement", finish: true, level: closeSealWarnLevel,
			message: choreographyCloseDefectSealMessage,
			reason: []string{choreographyLedgerUnsettledTaskPackageSealErr, closeSealPackagedTask,
				string(ChoreographyTaskPackageSettled)}},
		{name: "a task never finished", level: closeSealDebugLevel, message: choreographyCloseAbortedSealMessage,
			reason: []string{unfinished, closeSealPackagedTask}, forbiddenLevel: closeSealWarnLevel},
		{name: "a task never finished beside an unsettled terminal", finish: true, idle: true,
			level: closeSealDebugLevel, message: choreographyCloseAbortedSealMessage,
			reason: []string{unfinished, closeSealIdleTask}, forbiddenLevel: closeSealWarnLevel},
	} {
		t.Run(row.name, func(t *testing.T) {
			specs := []ChoreographyTaskSpec{{Task: closeSealPackagedTask, Package: closeSealPackage}}
			if row.idle {
				specs = append(specs, ChoreographyTaskSpec{Task: closeSealIdleTask, Package: closeSealPackage})
			}
			fixture, persist, binding, spec := newChoreographyLedgerFixture(t, specs...)
			opts := choreographyFixtureBrokerOptions(persist)
			opts.OutcomePolicy = preparedBrokerPolicy{}
			broker, err := RecoverFirstNodeBroker(t.Context(), opts)
			require.NoError(t, err)
			if row.finish {
				closeSealUnsettledTerminal(t, fixture, persist, broker, binding, spec)
			}
			var logs bytes.Buffer
			c := &Coordinator{Run: binding.Run, GraphRootOID: persist.opts.GraphRootOID,
				Log:                zerolog.New(&logs).Level(zerolog.TraceLevel),
				choreographyBroker: broker, choreographyPersist: persist,
				canonicalMailbox: fixture.mailbox, choreographyInitialized: true}

			require.NoError(t, c.closeChoreography(t.Context()), "a run that cannot seal normally still ends")

			sealed := closeSealLastEvent(persist)
			require.Equal(t, ChoreographyRunSealed, sealed.Kind)
			require.True(t, sealed.Aborted)
			var found *closeSealLogLine
			lines := closeSealLines(t, &logs)
			for i := range lines {
				require.NotEqual(t, row.forbiddenLevel, lines[i].Level, "an unfinished run is no defect: %+v", lines[i])
				if lines[i].Message == row.message {
					found = &lines[i]
				}
			}
			require.NotNil(t, found, "the close logs why the normal seal was refused:\n%s", logs.String())
			require.Equal(t, row.level, found.Level)
			require.NotNil(t, found.Aborted, "the line says the seal was aborted")
			require.True(t, *found.Aborted)
			for _, part := range row.reason {
				require.Contains(t, found.Error, part)
			}
		})
	}
}

// TestChoreographySealRefusalNamesTheLowestTask: when several tasks keep a
// run from a normal seal, the refusal always names the one with the lowest
// name, so the same ledger gives the same reason on every read.
func TestChoreographySealRefusalNamesTheLowestTask(t *testing.T) {
	_, persist, _, _ := newChoreographyLedgerFixture(t,
		ChoreographyTaskSpec{Task: closeSealIdleTask}, ChoreographyTaskSpec{Task: closeSealLastTask},
		ChoreographyTaskSpec{Task: closeSealPackagedTask})
	broker, err := RecoverFirstNodeBroker(t.Context(), choreographyFixtureBrokerOptions(persist))
	require.NoError(t, err)
	_, err = broker.StopClaims(t.Context())
	require.NoError(t, err)
	for range closeSealRefusalReads {
		_, err = persist.SealRun(t.Context(), choreographyCloseNormalSeal)
		require.ErrorIs(t, err, errChoreographyUnfinishedTask)
		require.Contains(t, err.Error(), fmt.Sprintf("%q", closeSealIdleTask))
	}
}

// TestChoreographySealRefusalNamesTheLowestUnsettledTask: when several
// finished tasks still owe their package settlement, the refusal always names
// the one with the lowest name.
func TestChoreographySealRefusalNamesTheLowestUnsettledTask(t *testing.T) {
	fixture, persist, binding, _ := newChoreographyLedgerFixture(t,
		ChoreographyTaskSpec{Task: closeSealLastTask, Package: closeSealOtherPackage},
		ChoreographyTaskSpec{Task: closeSealPackagedTask, Package: closeSealPackage})
	opts := choreographyFixtureBrokerOptions(persist)
	opts.OutcomePolicy = preparedBrokerPolicy{}
	broker, err := RecoverFirstNodeBroker(t.Context(), opts)
	require.NoError(t, err)
	for _, task := range []string{closeSealLastTask, closeSealPackagedTask} {
		closeSealUnsettledTerminal(t, fixture, persist, broker, binding, persist.tasks[task])
	}
	_, err = broker.StopClaims(t.Context())
	require.NoError(t, err)
	for range closeSealRefusalReads {
		_, err = persist.SealRun(t.Context(), choreographyCloseNormalSeal)
		require.ErrorIs(t, err, errChoreographyUnsettledTaskPackage)
		require.Contains(t, err.Error(), fmt.Sprintf("%q", closeSealPackagedTask))
	}
}

// TestChoreographySealKeepsTheNormalRefusalWhenTheAbortedSealFails: when the
// normal seal is refused and the aborted seal fails as well, the close error
// names both: why the run could not be sealed normally and why the fallback
// failed.
func TestChoreographySealKeepsTheNormalRefusalWhenTheAbortedSealFails(t *testing.T) {
	fixture, persist, binding, _ := newChoreographyLedgerFixture(t, ChoreographyTaskSpec{Task: closeSealIdleTask})
	broker, err := RecoverFirstNodeBroker(t.Context(), choreographyFixtureBrokerOptions(persist))
	require.NoError(t, err)
	_, err = broker.StopClaims(t.Context())
	require.NoError(t, err)
	lost := errors.New(closeSealOwnershipLost)
	verified := 0
	persist.opts.VerifyFirst = func(context.Context) error {
		verified++
		if verified > 1 {
			return lost
		}
		return nil
	}
	c := &Coordinator{Run: binding.Run, Log: zerolog.Nop(), choreographyBroker: broker,
		choreographyPersist: persist, canonicalMailbox: fixture.mailbox, choreographyInitialized: true}

	err = c.sealChoreographyRun(t.Context())

	require.ErrorIs(t, err, errChoreographyUnfinishedTask, "the normal seal's refusal is kept")
	require.ErrorIs(t, err, lost, "the aborted seal's failure is kept")
	require.Contains(t, err.Error(), fmt.Sprintf("%q", closeSealIdleTask))
}

// closeSealUnsettledTerminal runs the packaged task spec to a successful
// terminal that still owes its task package settlement.
func closeSealUnsettledTerminal(t *testing.T, fixture *mailboxFixture, persist *GitChoreographyPersist,
	broker *FirstNodeBroker, binding ChoreographyRunBinding, spec ChoreographyTaskSpec) {
	t.Helper()
	claim := ChoreographyClaimProposal{ChoreographyRunBinding: binding,
		Task: spec.Task, Attempt: 1, Node: closeSealFirstNode, Branch: spec.Branch,
		ExpectedOID: spec.ReservationOID, InputsDigest: spec.InputsDigest,
		PickupID: NewChoreographyPickupID(), ProposalID: closeSealClaimPrefix + spec.Task}
	completeChoreographyFixtureClaim(t, persist, &claim)
	accepted, err := broker.AcceptClaim(t.Context(), claim)
	require.NoError(t, err)
	result := acceptPackageFixtureResult(t, fixture, broker, binding, spec,
		accepted, claim, closeSealResultPrefix+spec.Task, StatusSucceeded)
	require.NoError(t, broker.DecideAttempt(t.Context(), ChoreographyDecision{
		ChoreographyRunBinding: binding, Task: spec.Task, Branch: spec.Branch,
		Attempt: 1, Node: closeSealFirstNode, ResultOID: result.OID, Succeeded: true}))
	require.True(t, broker.tasks[spec.Task].pendingPackageSettlement)
}

// TestChoreographyAbortedSealOfCompletedRun: an aborted run seal counts as
// the seal of a completed run only when the events it closed allow a normal
// seal, as an older binary's seal of a run whose version task settled itself.
// An aborted seal over an unfinished task or over a terminal owing its package
// settlement, and a normal seal, never do.
func TestChoreographyAbortedSealOfCompletedRun(t *testing.T) {
	for _, row := range []struct {
		name      string
		run       func(t *testing.T) (*GitChoreographyPersist, *FirstNodeBroker)
		abort     bool
		completed bool
	}{
		{name: "a version task's terminal sealed aborted", run: closeSealVersionLedger,
			abort: choreographyCloseAbortedSeal, completed: true},
		{name: "a version task's terminal sealed normally", run: closeSealVersionLedger,
			abort: choreographyCloseNormalSeal},
		{name: "a task never finished", run: func(t *testing.T) (*GitChoreographyPersist, *FirstNodeBroker) {
			_, persist, _, _ := newChoreographyLedgerFixture(t, ChoreographyTaskSpec{Task: closeSealIdleTask})
			broker, err := RecoverFirstNodeBroker(t.Context(), choreographyFixtureBrokerOptions(persist))
			require.NoError(t, err)
			return persist, broker
		}, abort: choreographyCloseAbortedSeal},
		{name: "a terminal owes its package settlement", run: func(t *testing.T) (*GitChoreographyPersist, *FirstNodeBroker) {
			fixture, persist, binding, spec := newChoreographyLedgerFixture(t,
				ChoreographyTaskSpec{Task: closeSealPackagedTask, Package: closeSealPackage})
			opts := choreographyFixtureBrokerOptions(persist)
			opts.OutcomePolicy = preparedBrokerPolicy{}
			broker, err := RecoverFirstNodeBroker(t.Context(), opts)
			require.NoError(t, err)
			closeSealUnsettledTerminal(t, fixture, persist, broker, binding, spec)
			return persist, broker
		}, abort: choreographyCloseAbortedSeal},
	} {
		t.Run(row.name, func(t *testing.T) {
			persist, broker := row.run(t)
			_, err := broker.StopClaims(t.Context())
			require.NoError(t, err)
			_, err = persist.SealRun(t.Context(), row.abort)
			require.NoError(t, err)
			require.Equal(t, row.abort, closeSealLastEvent(persist).Aborted)

			completed, err := persist.AbortedSealOfCompletedRun(withLedgerReadStep(t.Context()))

			require.NoError(t, err)
			require.Equal(t, row.completed, completed)
		})
	}
}

// closeSealVersionLedger is closeSealVersionRun's ledger and broker.
func closeSealVersionLedger(t *testing.T) (*GitChoreographyPersist, *FirstNodeBroker) {
	t.Helper()
	_, persist, c := closeSealVersionRun(t)
	return persist, c.choreographyBroker
}
