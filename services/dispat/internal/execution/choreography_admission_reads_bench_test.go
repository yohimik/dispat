// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// ledgerListingCounter counts the remote listings one mailbox makes, all of
// them and those that read a run's ledger branch.
type ledgerListingCounter struct {
	transportx
	listings atomic.Int64
	remote   atomic.Int64
}

func (c *ledgerListingCounter) ListRemoteHeads(ctx context.Context, remote, pattern string) ([]gitx.RemoteHead, error) {
	c.remote.Add(1)
	if strings.Contains(pattern, choreographyLedgerBranchPrefixForCount) {
		c.listings.Add(1)
	}
	return c.transportx.ListRemoteHeads(ctx, remote, pattern)
}

func (c *ledgerListingCounter) ListRemoteHeadsExact(ctx context.Context, remote string,
	branches []string) ([]gitx.RemoteHead, error) {
	c.remote.Add(1)
	for _, branch := range branches {
		if strings.Contains(branch, choreographyLedgerBranchPrefixForCount) {
			c.listings.Add(1)
			break
		}
	}
	return c.transportx.ListRemoteHeadsExact(ctx, remote, branches)
}

const choreographyLedgerBranchPrefixForCount = "dispat-ledger-"

// BenchmarkAcceptClaimRemoteReads measures one accepted claim admission on
// the first node: the git subprocesses it starts, its remote listings and
// the listings of the ledger branch among them.
func BenchmarkAcceptClaimRemoteReads(b *testing.B) {
	var invocations, listings, remoteListings int64
	for range b.N {
		b.StopTimer()
		remote, persist, binding, spec := newChoreographyLedgerFixture(b)
		broker, err := RecoverFirstNodeBroker(b.Context(), choreographyFixtureBrokerOptions(persist))
		if err != nil {
			b.Fatal(err)
		}
		claim := ChoreographyClaimProposal{ChoreographyRunBinding: binding,
			Task: spec.Task, Attempt: choreographyGitFirstAttempt, Node: workerPickupTestNode,
			Branch: spec.Branch, ExpectedOID: spec.ReservationOID,
			InputsDigest: spec.InputsDigest, PickupID: NewChoreographyPickupID(),
			ProposalID: workerPickupTestProposal}
		completeChoreographyFixtureClaim(b, persist, &claim)
		counter := &ledgerListingCounter{transportx: remote.mailbox.remote}
		remote.mailbox.remote = counter
		before := gitx.GitInvocations()
		b.StartTimer()
		receipt, err := broker.AcceptClaim(b.Context(), claim)
		b.StopTimer()
		if err != nil || !receipt.Accepted {
			b.Fatalf("the claim was not accepted: %v %+v", err, receipt)
		}
		invocations += int64(gitx.GitInvocations() - before)
		listings += counter.listings.Load()
		remoteListings += counter.remote.Load()
		b.StartTimer()
	}
	b.ReportMetric(float64(invocations)/float64(b.N), "git-invocations/claim")
	b.ReportMetric(float64(listings)/float64(b.N), "ledger-listings/claim")
	b.ReportMetric(float64(remoteListings)/float64(b.N), "remote-listings/claim")
}
