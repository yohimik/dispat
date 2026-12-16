//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWarnHeldNodeCapacityNamesTheRecoveredLease: a lease left by an earlier
// run keeps its charge, and a claim this node cannot propose because of it
// says so at warn level, naming the held run, its task, its mailbox and what
// the operator can verify. The node's own live runs' leases say nothing.
func TestWarnHeldNodeCapacityNamesTheRecoveredLease(t *testing.T) {
	worker, out := newHeldCapacityWorker(t)
	binding := ChoreographyRunBinding{Run: "earlier"}
	warned := worker.warnHeldNodeCapacity(t.Context(), compiledClaimHeldCapacityNotWarned)
	again := worker.warnHeldNodeCapacity(t.Context(), warned)
	require.True(t, warned)
	assert.True(t, again)
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	require.Len(t, lines, 1, "one warning per selection pass")
	var event map[string]any
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &event))
	assert.Equal(t, "warn", event["level"])
	assert.Equal(t, "earlier", event[compiledClaimLogHeldRunField])
	assert.Equal(t, "p4:run", event[compiledClaimLogHeldTaskField])
	assert.Equal(t, "file:///gone/origin.git", event[compiledClaimLogHeldLedgerField])
	assert.Equal(t, compiledClaimHeldCapacityVerify, event[compiledClaimLogVerifyField])
	out.Reset()
	worker.compiledRuns[binding.Run] = &workerCompiledRun{}
	assert.False(t, worker.warnHeldNodeCapacity(t.Context(), compiledClaimHeldCapacityNotWarned),
		"a lease of a run this process serves is ordinary saturation")
	assert.Empty(t, out.String())
}

// newHeldCapacityWorker is a node whose only slot is held by a lease an
// earlier run left, logging into the answered buffer.
func newHeldCapacityWorker(t *testing.T) (*Worker, *bytes.Buffer) {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.Chmod(root, 0o700))
	authority, err := OpenNodeSlotAuthority(t.Context(), root, "node", 1)
	require.NoError(t, err)
	binding := ChoreographyRunBinding{Run: "earlier", Generation: "generation",
		PlanDigest: "plan", GraphDigest: "graph"}
	_, acquired, err := authority.TryReserve(t.Context(), NodeSlotIntent{Run: binding.Run,
		Task: "p4:run", Attempt: 1, Weight: 1,
		Recovery: &NodeSlotRecoveryLocator{Binding: binding,
			CanonicalEndpoint: "file:///gone/origin.git", BootstrapOID: strings.Repeat("a", 40),
			TaskBranch: FormatChoreographyTaskBranch(binding.Run, "p4:run"),
			Kind:       KindRun, AssignmentOID: strings.Repeat("b", 40),
			ExpectedLedgerOID: strings.Repeat("c", 40),
			ProposalDigest:    strings.Repeat("d", 64), Node: "node"}})
	require.NoError(t, err)
	require.True(t, acquired)
	out := &bytes.Buffer{}
	return &Worker{Node: "node", NodeSlots: authority, Log: zerolog.New(out),
		compiledRuns: map[string]*workerCompiledRun{}}, out
}

// TestHeldNodeCapacityWarnsOnceAcrossPassesAndLogsAnUnreadableJournal: a
// lease that stays held is one warning across selection passes, and a
// journal that cannot be read is said at debug instead of dropped.
func TestHeldNodeCapacityWarnsOnceAcrossPassesAndLogsAnUnreadableJournal(t *testing.T) {
	worker, out := newHeldCapacityWorker(t)
	for range repeatedWarningTestPolls {
		require.True(t, worker.warnHeldNodeCapacity(t.Context(), compiledClaimHeldCapacityNotWarned),
			"every pass still knows the capacity is held")
	}
	assert.Equal(t, 1, strings.Count(out.String(), compiledClaimHeldCapacityMessage), out.String())

	out.Reset()
	worker.Log = zerolog.New(out).Level(zerolog.DebugLevel)
	require.NoError(t, os.Remove(filepath.Join(worker.NodeSlots.dir, "slots.json")))
	worker.warnHeldNodeCapacity(t.Context(), compiledClaimHeldCapacityNotWarned)
	assert.Contains(t, out.String(), compiledClaimHeldUnreadableMessage)
	assert.Contains(t, out.String(), `"level":"debug"`)
}

// TestHeldNodeCapacityWarningsForgetLeasesNoLongerHeld: a long-lived node
// keeps a rate-limit entry only for the leases that still hold its capacity,
// so the entries never outnumber its slots however many runs it served.
func TestHeldNodeCapacityWarningsForgetLeasesNoLongerHeld(t *testing.T) {
	worker, _ := newHeldCapacityWorker(t)
	for lease := range repeatedWarningTestPolls {
		worker.heldCapacityWarnings.admit(strings.Repeat("e", lease+1), compiledClaimHeldCapacityMessage, time.Now())
	}
	require.True(t, worker.warnHeldNodeCapacity(t.Context(), compiledClaimHeldCapacityNotWarned))
	held, err := worker.NodeSlots.Held(t.Context())
	require.NoError(t, err)
	require.Len(t, held, 1)
	require.Len(t, worker.heldCapacityWarnings.entries, 1, "only the lease still held is remembered")
	assert.Contains(t, worker.heldCapacityWarnings.entries, held[0].ID)
}
