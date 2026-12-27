// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

func TestChoreographyCloseSeparatesARefusedFenceFromProbeCleanup(t *testing.T) {
	f, persist, _, task := newChoreographyLedgerFixture(t)
	ctx := t.Context()
	broker, err := RecoverFirstNodeBroker(ctx, choreographyFixtureBrokerOptions(persist))
	require.NoError(t, err)
	reader := f.second(t)
	const probe = branchPrefix + "node-a-close-failure"
	probeOID, err := assign(ctx, f.mailbox, probeAssignment("node-a", probe))
	require.NoError(t, err)
	_, err = reader.mailbox.Reread(ctx, probe)
	require.NoError(t, err)
	coordinator := &Coordinator{GraphRootOID: persist.opts.GraphRootOID, choreographyInitialized: true,
		choreographyBroker: broker, choreographyPersist: persist, canonicalMailbox: f.mailbox,
		mailboxes: map[string]*GitMailbox{"node-a": reader.mailbox},
		owned: map[string][]gitx.BranchLease{"node-a": {
			{Branch: task.Branch, ExpectedOld: task.ReservationOID},
			{Branch: probe, ExpectedOld: probeOID},
		}},
	}
	head, err := persist.LedgerHead(ctx)
	require.NoError(t, err)
	transportRef := gitx.TransportRefPrefix + probe
	readLocal := func() []string {
		return strings.Fields(runGitIn(t, reader.store, "for-each-ref", "--format=%(refname)", transportRef))
	}
	require.Equal(t, []string{transportRef}, readLocal())

	// A refused stop cannot make the run disposable.
	denied := errors.New("stop fence write refused")
	verifyFirst := persist.opts.VerifyFirst
	persist.opts.VerifyFirst = func(context.Context) error { return denied }
	err = coordinator.closeChoreography(ctx)
	require.ErrorIs(t, err, denied)
	require.NotErrorIs(t, err, ErrChoreographyProbeCleanup)
	require.Equal(t, head.OID, remoteChoreographyOID(t, f, persist.opts.Ledger.Branch))
	require.Equal(t, probeOID, remoteChoreographyOID(t, f, probe))
	require.Equal(t, []string{transportRef}, readLocal())
	persist.opts.VerifyFirst = verifyFirst

	// If only local cleanup fails, the remote probe may already be gone.
	lock := filepath.Join(reader.store, filepath.FromSlash(transportRef+".lock"))
	require.NoError(t, os.WriteFile(lock, nil, 0o600))
	err = coordinator.closeChoreography(ctx)
	require.ErrorIs(t, err, ErrChoreographyProbeCleanup)
	require.ErrorContains(t, err, "forgetting 1 fetched coordination branches")
	require.Empty(t, remoteChoreographyOID(t, f, probe))
	require.Equal(t, task.ReservationOID, remoteChoreographyOID(t, f, task.Branch))
	require.Equal(t, []string{transportRef}, readLocal())
	page, err := persist.ReadEvents(ctx, head, 2)
	require.NoError(t, err)
	require.Len(t, page.Events, 2)
	require.Equal(t, ChoreographyRunStopping, page.Events[0].Kind)
	require.Equal(t, ChoreographyRunSealed, page.Events[1].Kind)

	require.NoError(t, os.Remove(lock))
	require.NoError(t, coordinator.closeChoreography(ctx))
	require.Empty(t, readLocal())
	require.Equal(t, page.Head.OID, remoteChoreographyOID(t, f, persist.opts.Ledger.Branch))
}

func TestChoreographyClosePreservesAProbeMovedBeyondItsCleanupLease(t *testing.T) {
	f, persist, _, task := newChoreographyLedgerFixture(t)
	ctx := t.Context()
	broker, err := RecoverFirstNodeBroker(ctx, choreographyFixtureBrokerOptions(persist))
	require.NoError(t, err)
	const probe = branchPrefix + "node-a-advanced-probe"
	original, err := assign(ctx, f.mailbox, probeAssignment("node-a", probe))
	require.NoError(t, err)
	updated, err := f.mailbox.commitMessage(ctx, MessageClaim, []byte(`{}`), []string{original}, nil)
	require.NoError(t, err)
	require.NoError(t, f.git.PushAdvance(ctx, f.endpoint, updated, probe, original))
	coordinator := &Coordinator{GraphRootOID: persist.opts.GraphRootOID, choreographyInitialized: true,
		choreographyBroker: broker, choreographyPersist: persist, canonicalMailbox: f.mailbox,
		mailboxes: map[string]*GitMailbox{"node-a": f.mailbox},
		owned:     map[string][]gitx.BranchLease{"node-a": {{Branch: probe, ExpectedOld: original}}},
	}

	err = coordinator.closeChoreography(ctx)
	require.ErrorIs(t, err, ErrChoreographyProbeCleanup)
	require.ErrorContains(t, err, probe)
	require.Equal(t, updated, remoteChoreographyOID(t, f, probe))
	require.Equal(t, task.ReservationOID, remoteChoreographyOID(t, f, task.Branch))
	require.Equal(t, ChoreographyRunSealed, closeSealLastEvent(persist).Kind)
}

type cleanupExactListingFailure struct {
	transportx
	branch string
	err    error
}

func (tr *cleanupExactListingFailure) ListRemoteHeads(ctx context.Context, endpoint, pattern string) ([]gitx.RemoteHead, error) {
	if pattern == "refs/heads/"+tr.branch {
		return nil, tr.err
	}
	return tr.transportx.ListRemoteHeads(ctx, endpoint, pattern)
}

func TestCanonicalTaskCleanupRequiresAllExactTipsFromTheSealedLedger(t *testing.T) {
	f, persist, _, first := newChoreographyLedgerFixture(t, ChoreographyTaskSpec{Task: "build-a"},
		ChoreographyTaskSpec{Task: "build-b"})
	ctx := t.Context()
	second := persist.tasks["build-b"]
	require.NotEmpty(t, second.ReservationOID)
	leases, err := persist.CanonicalTaskLeases(ctx)
	require.EqualError(t, err, choreographyCloseUnsealedRefsError)
	require.Nil(t, leases)
	_, err = persist.StopClaims(ctx)
	require.NoError(t, err)
	seal, err := persist.SealRun(ctx, true)
	require.NoError(t, err)
	cold, err := NewGitChoreographyPersist(persist.opts)
	require.NoError(t, err)
	expected := []gitx.BranchLease{{Branch: first.Branch, ExpectedOld: first.ReservationOID},
		{Branch: second.Branch, ExpectedOld: second.ReservationOID}}
	leases, err = cold.CanonicalTaskLeases(ctx)
	require.NoError(t, err)
	require.Equal(t, expected, leases)

	tr := f.mailbox.remote
	failed := errors.New("second task ref cannot be read")
	f.mailbox.remote = &cleanupExactListingFailure{transportx: tr, branch: second.Branch, err: failed}
	leases, err = cold.CanonicalTaskLeases(ctx)
	f.mailbox.remote = tr
	require.ErrorIs(t, err, failed)
	require.Nil(t, leases, "an unreadable ref suppresses even the cleanup lease already collected")

	advanced, err := f.mailbox.commitMessage(ctx, MessageAssignment, []byte(`{}`), []string{second.ReservationOID}, nil)
	require.NoError(t, err)
	require.NoError(t, f.git.PushAdvance(ctx, f.endpoint, advanced, second.Branch, second.ReservationOID))
	leases, err = cold.CanonicalTaskLeases(ctx)
	require.ErrorContains(t, err, second.Branch)
	require.Nil(t, leases)
	require.Equal(t, advanced, remoteChoreographyOID(t, f, second.Branch))
	require.Equal(t, first.ReservationOID, remoteChoreographyOID(t, f, first.Branch))
	require.NoError(t, f.git.PushAtomicAdvances(ctx, f.endpoint, []gitx.BranchAdvance{
		{Branch: second.Branch, ExpectedOld: advanced, OID: second.ReservationOID},
	}))

	deleted, err := f.mailbox.Withdraw(ctx, first.Branch, first.ReservationOID)
	require.NoError(t, err)
	require.True(t, deleted)
	leases, err = cold.CanonicalTaskLeases(ctx)
	require.NoError(t, err)
	require.Equal(t, expected[1:], leases)
	require.Equal(t, seal.OID, remoteChoreographyOID(t, f, persist.opts.Ledger.Branch))
}
