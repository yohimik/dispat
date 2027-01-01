// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package execution

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSweepSettlementReplaysSignedDecision(t *testing.T) {
	for _, tc := range []struct {
		name, mode           string
		one, two             uint64
		pass1, pass2, passed bool
		want                 []int
	}{
		{"all tie", "all", 4, 4, false, true, false, []int{0}},
		{"all earlier pass", "all", 5, 4, false, true, false, []int{0, 1}},
		{"any exhausted", "any", 5, 4, false, false, false, nil},
		{"any tie", "any", 4, 4, true, true, true, []int{0}},
		{"any failure first", "any", 4, 5, false, true, true, []int{1}},
		{"any before late", "any", 4, 0, true, false, true, []int{0}},
		{"race tie", "race", 4, 4, false, true, false, []int{0}},
		{"race later success", "race", 5, 4, true, false, false, []int{1}},
		{"race later failure", "race", 4, 5, true, false, true, []int{0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := "core:run"
			first, second := SettledSweepMemberID("core", 0, tc.mode), SettledSweepMemberID("core", 1, tc.mode)
			members := []string{first, second}
			c := &ChoreographyBindingCache{
				sweepMembers: map[string][]string{id: members},
				terminal: map[string]ChoreographyEvent{
					first:  {Sequence: tc.one, Succeeded: tc.pass1},
					second: {Sequence: tc.two, Succeeded: tc.pass2},
					id:     {Sequence: 6, Succeeded: tc.passed},
				},
			}
			var want []string
			for _, index := range tc.want {
				want = append(want, members[index])
			}
			got, err := c.admittedSweepMembers(id)
			require.NoError(t, err)
			require.Equal(t, want, got)
			c.terminal[id] = ChoreographyEvent{Sequence: 6, Succeeded: !tc.passed}
			_, err = c.admittedSweepMembers(id)
			require.Error(t, err)
		})
	}
}

func TestSweepSettlementDoesNotGuessMissingAttempts(t *testing.T) {
	id := "core:run"
	first, second := SettledSweepMemberID("core", 0, "any"), SettledSweepMemberID("core", 1, "any")
	c := &ChoreographyBindingCache{
		sweepMembers: map[string][]string{id: {first, second}},
		terminal: map[string]ChoreographyEvent{
			first: {Sequence: 3, Succeeded: true},
			id:    {Sequence: 5, Succeeded: false},
		},
		rejectedOutputs: map[string]bool{first: true},
	}
	_, err := c.admittedSweepMembers(id)
	require.Error(t, err)
	c.terminal[second] = ChoreographyEvent{Sequence: 6, Succeeded: true}
	_, err = c.admittedSweepMembers(id)
	require.Error(t, err)
	c.terminal[second] = ChoreographyEvent{Sequence: 4, Succeeded: true}
	c.terminal[id] = ChoreographyEvent{Sequence: 5, Succeeded: true}
	got, err := c.admittedSweepMembers(id)
	require.NoError(t, err)
	require.Equal(t, []string{second}, got)
	c.pendingTask = map[string]bool{first: true}
	_, err = c.admittedSweepMembers(id)
	require.Error(t, err)
}

func TestSweepSettlementMergesOnlyConfirmedGroupsAndOrdinaryTasks(t *testing.T) {
	f := newSweepMergeFixture(t)
	f.admitFiles(t, "plain:run", map[string]string{"plain": "ordinary"})
	winner := NewSweepGroupOrder("settled", 2, "any")
	winningTask := SettledSweepMemberID("settled", 0, "any")
	f.admitFiles(t, winningTask, map[string]string{"winner": "accepted"}).group = winner
	winner.Finish(winningTask, false)
	winner.Finish(SettledSweepMemberID("settled", 1, "any"), true)
	require.True(t, winner.IsDecided())
	require.False(t, winner.IsUnresolved())

	// Both manifests entered the sweep before receipt verification of
	// the second member failed. No decision exists for this group.
	incomplete := NewSweepGroupOrder("unknown", 2, "all")
	for i, name := range []string{"prior", "missing"} {
		id := SweepMemberID("unknown", i)
		f.admitFiles(t, id, map[string]string{name: "unsettled"}).group = incomplete
	}
	incomplete.RejectUnsettledPrefix()
	require.NoError(t, f.coordinator.MergeSweepOutputs(t.Context()))
	require.Equal(t, "ordinary", readInstalled(t, f.dir, "coverage/plain"))
	require.Equal(t, "accepted", readInstalled(t, f.dir, "coverage/winner"))
	for i, name := range []string{"prior", "missing"} {
		require.NoFileExists(t, filepath.Join(f.dir, "coverage", name))
		status, _ := f.coordinator.sweepOutputs.resolveOutcome(SweepMemberID("unknown", i))
		require.Equal(t, OutputsRejected, status)
	}
	f.requireNoStagingLeft(t)
}
