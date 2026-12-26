// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

const joinReplayVerifyErrorsNode = "late"

// TestJoinReplayVerifyErrorsRefusesUnprovenMembership replays one membership
// event per row whose signed carrier fails one rule; the join and the drain
// verifiers refuse it alike.
func TestJoinReplayVerifyErrorsRefusesUnprovenMembership(t *testing.T) {
	_, persist, _, _ := newChoreographyLedgerFixture(t)
	root := persist.opts.GraphRootOID
	member := &ChoreographyRuntimeNode{Name: joinReplayVerifyErrorsNode, Capacity: 1}
	orphan := blockedVerifyErrorsCommit(t, persist, choreographyMemberKind, []byte(`{}`))
	type verifier func(*GitChoreographyPersist, ChoreographyEvent) error
	joined := func(g *GitChoreographyPersist, event ChoreographyEvent) error {
		event.Kind = ChoreographyMemberJoined
		return g.verifyJoinedMemberEvent(t.Context(), event, persist.opts.Ledger.OID)
	}
	draining := func(g *GitChoreographyPersist, event ChoreographyEvent) error {
		event.Kind = ChoreographyMemberDraining
		return g.verifyDrainingMemberEvent(t.Context(), event, persist.opts.Ledger.OID)
	}
	rows := []struct {
		name   string
		verify verifier
		kind   MessageKind
		event  func() ChoreographyEvent
		want   string
	}{
		{name: "join without member", verify: joined, want: choreographyJoinReplayIdentityError,
			event: func() ChoreographyEvent { return ChoreographyEvent{GraphRootOID: root} }},
		{name: "join carrier missing", verify: joined,
			event: func() ChoreographyEvent {
				return ChoreographyEvent{GraphRootOID: root, Member: member, TaskOID: blockedVerifyErrorsMissingOID}
			}},
		{name: "join carrier without graph parent", verify: joined, want: choreographyJoinReplayIdentityError,
			event: func() ChoreographyEvent {
				return ChoreographyEvent{GraphRootOID: root, Member: member, TaskOID: orphan}
			}},
		{name: "join carrier of another kind", verify: joined, want: choreographyJoinReplayIdentityError,
			event: func() ChoreographyEvent {
				oid := blockedVerifyErrorsCommit(t, persist, choreographyMemberDrainKind, []byte(`{}`), root)
				return ChoreographyEvent{GraphRootOID: root, Member: member, TaskOID: oid}
			}},
		{name: "join carrier with unknown fields", verify: joined, want: "unknown field",
			event: func() ChoreographyEvent {
				oid := blockedVerifyErrorsCommit(t, persist, choreographyMemberKind, []byte(`{"unknown":true}`), root)
				return ChoreographyEvent{GraphRootOID: root, Member: member, TaskOID: oid}
			}},
		{name: "join proposal without identity", verify: joined, want: joinProposalIncompleteErrorMessage,
			event: func() ChoreographyEvent {
				oid := blockedVerifyErrorsCommit(t, persist, choreographyMemberKind,
					ChoreographyJoinProposal{Node: joinReplayVerifyErrorsNode}, root)
				return ChoreographyEvent{GraphRootOID: root, Member: member, TaskOID: oid, Node: joinReplayVerifyErrorsNode}
			}},
		{name: "drain without member", verify: draining, want: choreographyJoinReplayIdentityError,
			event: func() ChoreographyEvent {
				return ChoreographyEvent{GraphRootOID: root, Node: joinReplayVerifyErrorsNode}
			}},
		{name: "drain carrier missing", verify: draining,
			event: func() ChoreographyEvent {
				return ChoreographyEvent{GraphRootOID: root, Member: member, Node: joinReplayVerifyErrorsNode,
					TaskOID: blockedVerifyErrorsMissingOID}
			}},
		{name: "drain carrier without graph parent", verify: draining, want: choreographyJoinReplayIdentityError,
			event: func() ChoreographyEvent {
				return ChoreographyEvent{GraphRootOID: root, Member: member, Node: joinReplayVerifyErrorsNode, TaskOID: orphan}
			}},
		{name: "drain carrier of another kind", verify: draining, want: choreographyJoinReplayIdentityError,
			event: func() ChoreographyEvent {
				oid := blockedVerifyErrorsCommit(t, persist, choreographyMemberKind, []byte(`{}`), root)
				return ChoreographyEvent{GraphRootOID: root, Member: member, Node: joinReplayVerifyErrorsNode, TaskOID: oid}
			}},
		{name: "drain carrier with unknown fields", verify: draining, want: "unknown field",
			event: func() ChoreographyEvent {
				oid := blockedVerifyErrorsCommit(t, persist, choreographyMemberDrainKind, []byte(`{"unknown":true}`), root)
				return ChoreographyEvent{GraphRootOID: root, Member: member, Node: joinReplayVerifyErrorsNode, TaskOID: oid}
			}},
		{name: "drain proposal without identity", verify: draining, want: choreographyDrainInvalidError,
			event: func() ChoreographyEvent {
				oid := blockedVerifyErrorsCommit(t, persist, choreographyMemberDrainKind,
					ChoreographyDrainProposal{Node: joinReplayVerifyErrorsNode}, root)
				return ChoreographyEvent{GraphRootOID: root, Member: member, Node: joinReplayVerifyErrorsNode, TaskOID: oid}
			}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			before := len(persist.events)
			err := row.verify(persist, row.event())
			if row.want == "" {
				require.Error(t, err)
			} else {
				require.ErrorContains(t, err, row.want)
			}
			require.Len(t, persist.events, before, "a refused replay indexes no event")
		})
	}
}
