// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
)

const choreographyTaskRefUnavailableErrorMessage = "execution: canonical task ref is unavailable"
const choreographyTaskRefReadErrorFormat = "execution: canonical task ref is unavailable: %w"
const choreographyTaskRootQueryErrorMessage = "execution: invalid choreography task root query"
const choreographyTaskRootAncestryErrorMessage = "execution: task ref misses pinned bootstrap ancestry"
const choreographyAbsentTaskRootIdentity = ""
const choreographyEmptyTaskRootHistoryCount = 0
const choreographyTaskRootHistoryFirstIndex = 0

type ChoreographyTaskRootQuery struct {
	Binding      ChoreographyRunBinding
	Task         string
	Kind         string
	BootstrapOID string
	MaxAttempts  int
}

// ReadChoreographyTaskRoot finds the one inert signed reservation below a
// task's retained canonical ref. A cold peer calls it after independently
// deriving Task/Kind and authenticating the run bootstrap and ledger roster.
// This is a one-time O(history) read, not a scan on each ready selection.
func (m *GitMailbox) ReadChoreographyTaskRoot(ctx context.Context,
	query ChoreographyTaskRootQuery) (string, error) {
	if m == nil || !query.isValid() {
		return choreographyAbsentTaskRootIdentity, fmt.Errorf(choreographyTaskRootQueryErrorMessage)
	}
	branch := FormatChoreographyTaskBranch(query.Binding.Run, query.Task)
	tip, err := m.readRemoteTip(ctx, branch)
	if err != nil {
		return choreographyAbsentTaskRootIdentity, fmt.Errorf(choreographyTaskRefReadErrorFormat, err)
	}
	if tip == choreographyAbsentTaskRootIdentity {
		return choreographyAbsentTaskRootIdentity, fmt.Errorf(choreographyTaskRefUnavailableErrorMessage)
	}
	if err := m.fetchRefs(ctx, []string{branch}); err != nil {
		return choreographyAbsentTaskRootIdentity, err
	}
	return m.verifyFetchedChoreographyTaskRoot(ctx, query, tip)
}

func (query ChoreographyTaskRootQuery) isValid() bool {
	return query.Binding.valid() && query.Task != choreographyAbsentTaskRootIdentity &&
		query.Kind != choreographyAbsentTaskRootIdentity && query.BootstrapOID != choreographyAbsentTaskRootIdentity
}

// verifyFetchedChoreographyTaskRoot finds and verifies the inert signed
// reservation below a task ref tip whose objects this store already fetched:
// the first commit after the bootstrap on the tip's first-parent history must
// be this task's exact reservation.
func (m *GitMailbox) verifyFetchedChoreographyTaskRoot(ctx context.Context,
	query ChoreographyTaskRootQuery, tip string) (string, error) {
	if m == nil || !query.isValid() || tip == choreographyAbsentTaskRootIdentity {
		return choreographyAbsentTaskRootIdentity, fmt.Errorf(choreographyTaskRootQueryErrorMessage)
	}
	branch := FormatChoreographyTaskBranch(query.Binding.Run, query.Task)
	history, err := m.plumbing.FirstParentOIDs(ctx, tip, query.BootstrapOID)
	if err != nil || len(history) == choreographyEmptyTaskRootHistoryCount {
		return choreographyAbsentTaskRootIdentity, fmt.Errorf(choreographyTaskRootAncestryErrorMessage)
	}
	rootOID := history[choreographyTaskRootHistoryFirstIndex]
	expected := Reservation{Header: Header{
		Protocol: ChoreographyProtocolVersion, Kind: query.Kind,
		Run: query.Binding.Run, Generation: query.Binding.Generation,
		PlanDigest: query.Binding.PlanDigest, Task: query.Task,
		Attempt: minimumCompiledAttempt, Branch: branch,
	}, BootstrapOID: query.BootstrapOID, MaxAttempts: query.MaxAttempts}
	if expected.MaxAttempts == choreographyAttemptPolicyLegacyUnspecified {
		expected.MaxAttempts = maxPlacementAttempts
	}
	if err := m.VerifyChoreographyReservation(ctx, rootOID, expected, returnReplyLimit); err != nil {
		return choreographyAbsentTaskRootIdentity, err
	}
	return rootOID, nil
}
