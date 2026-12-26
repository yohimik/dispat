// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOutcomeHookReusesNoFirstNodeSlot(t *testing.T) {
	binding := ChoreographyRunBinding{Run: "run", Generation: "generation",
		PlanDigest: "plan", GraphDigest: "graph"}
	root := t.TempDir()
	require.NoError(t, os.Chmod(root, 0o700))
	slots, err := OpenNodeSlotAuthority(t.Context(), root, "first", 1)
	require.NoError(t, err)
	intent := NodeSlotIntent{Run: binding.Run, Task: "api:build", Attempt: 1, Weight: 1,
		Recovery: &NodeSlotRecoveryLocator{Binding: binding, Node: "first",
			CanonicalEndpoint: "file:///canonical", BootstrapOID: strings.Repeat("b", 40),
			TaskBranch: FormatChoreographyTaskBranch(binding.Run, "api:build"),
			Kind:       KindBuild, AssignmentOID: strings.Repeat("a", 40),
			ExpectedLedgerOID: strings.Repeat("c", 40),
			ProposalDigest:    strings.Repeat("d", 64)}}
	_, acquired, err := slots.TryReserve(t.Context(), intent)
	require.NoError(t, err)
	require.True(t, acquired)
	c := &Coordinator{Local: LocalNode{Name: "first"},
		choreographyBroker: &FirstNodeBroker{binding: binding}}
	pending := &choreographyPendingDecision{packageName: "api",
		decision: ChoreographyDecision{Task: intent.Task, Attempt: 1, Node: "first",
			ResultOID: strings.Repeat("e", 40)}}
	c.choreographyPending.Store(intent.Task, pending)
	for _, accepted := range []struct {
		name        string
		result, ack bool
	}{{"an accepted result", true, false}, {"an accepted stop acknowledgement", false, true}} {
		pending.resultAccepted, pending.ackAccepted = accepted.result, accepted.ack
		reusable, err := c.HasStoppedFirstLocalStage(t.Context(), "api", 1, slots)
		require.NoError(t, err)
		require.Falsef(t, reusable, "%s of a compiled task leaves no slot for the outcome hook, "+
			"even with a slot of the same task held on the first node", accepted.name)
	}
	_, err = c.HasStoppedFirstLocalStage(t.Context(), "", 1, slots)
	require.Error(t, err, "a check that names no package is refused")
}
