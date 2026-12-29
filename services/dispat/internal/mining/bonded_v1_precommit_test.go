//go:build !tinygo && !windows

package mining

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

var errV1PrecommitTestWrongOpening = errors.New("test observed a different opening")

type v1PrecommitTestChain struct {
	quote               v1PrecommitQuote
	commitProof         v1PrecommitEvidence
	revealProof         v1RevealEvidence
	gate                v1DisclosureEvidence
	commitRequest       *v1PrecommitRequest
	commitErr           error
	gateErr             error
	revealErr           error
	revealVerifyErr     error
	isCommitHashLost    bool
	isRevealHashLost    bool
	commitSends         int
	commitRequests      int
	revealSends         int
	revealVerifications int
	onQuote             func()
	onCommit            func(v1PrecommitRequest)
	onReveal            func()
}

func (c *v1PrecommitTestChain) checkPrecommit(_ context.Context, req v1PrecommitRequest) (v1PrecommitQuote, error) {
	if c.onQuote != nil {
		c.onQuote()
	}
	var err error
	c.quote.Commitment, err = c.commitment(req)
	c.commitProof.Commitment = c.quote.Commitment
	return c.quote, err
}

func (*v1PrecommitTestChain) commitment(req v1PrecommitRequest) ([32]byte, error) {
	opening := req
	opening.Tx = [32]byte{}
	return v1Hash("dispat/mining/test/opening", opening)
}

func (c *v1PrecommitTestChain) commitPrecommit(_ context.Context, req v1PrecommitRequest) (v1PrecommitEvidence, error) {
	c.commitRequests++
	if c.onCommit != nil {
		c.onCommit(req)
	}
	commitment, err := c.commitment(req)
	if err != nil || commitment != c.quote.Commitment || !v1SameTransaction(req.Tx, c.commitProof.Tx) {
		return v1PrecommitEvidence{}, errV1PrecommitTestWrongOpening
	}
	if c.commitRequest == nil {
		c.commitSends++
		c.commitRequest = &req
	}
	if c.commitErr != nil {
		if c.isCommitHashLost {
			return v1PrecommitEvidence{}, c.commitErr
		}
		return v1PrecommitEvidence{Tx: c.commitProof.Tx}, c.commitErr
	}
	return c.commitProof, nil
}

func (c *v1PrecommitTestChain) verifyPrecommit(_ context.Context, req v1PrecommitRequest) (v1PrecommitEvidence, error) {
	commitment, err := c.commitment(req)
	if err != nil || c.commitRequest == nil || commitment != c.quote.Commitment {
		return v1PrecommitEvidence{}, errV1PrecommitTestWrongOpening
	}
	return c.commitProof, nil
}

func (c *v1PrecommitTestChain) verifyDisclosure(context.Context, v1PrecommitRequest) (v1DisclosureEvidence, error) {
	return c.gate, c.gateErr
}

func (c *v1PrecommitTestChain) revealPrecommit(_ context.Context, req v1PrecommitRequest, known [32]byte) (v1RevealEvidence, error) {
	if !v1SameTransaction(known, c.revealProof.Tx) || req.Tx != c.commitProof.Tx {
		return v1RevealEvidence{}, errV1PrecommitTestWrongOpening
	}
	if c.onReveal != nil {
		c.onReveal()
	}
	c.revealSends++
	c.revealProof.Digest = req.Digest
	if c.revealErr != nil {
		if c.isRevealHashLost {
			return v1RevealEvidence{}, c.revealErr
		}
		return v1RevealEvidence{Tx: c.revealProof.Tx}, c.revealErr
	}
	return c.revealProof, nil
}

func (c *v1PrecommitTestChain) verifyPrecommitReveal(context.Context, v1PrecommitRequest, [32]byte) (v1RevealEvidence, error) {
	c.revealVerifications++
	return c.revealProof, c.revealVerifyErr
}

type v1PrecommitTestFixture struct {
	v1ExchangeFixture
	client       v1Precommit
	adapter      v1PrecommitTestChain
	publications []v1DisclosedDigest
	path         string
	commandRuns  int
}

func newV1PrecommitTestFixture(t *testing.T) *v1PrecommitTestFixture {
	t.Helper()
	fixture := &v1PrecommitTestFixture{v1ExchangeFixture: newV1ExchangeFixture(t, false)}
	fixture.approve(t)
	require.NoError(t, fixture.miner.activateAndRun(t.Context(), fixture.spec, fixture.inputs, func(context.Context, Work) (outcome, error) {
		fixture.commandRuns++
		return v1TestOutput(), nil
	}))
	require.NoError(t, fixture.miner.journal.withFile(t.Context(), v1PrecommitJournalKey{Precommit: fixture.spec.Attempt}, func(base string) error {
		fixture.path = base + v1PrecommitJournalSuffix
		return nil
	}))
	fixture.adapter = v1PrecommitTestChain{
		quote: v1PrecommitQuote{Head: v1Checkpoint{Number: 10, Hash: [32]byte{10}, Time: 102}, Deadline: 136},
		commitProof: v1PrecommitEvidence{Tx: [32]byte{12}, Head: v1Checkpoint{Number: 14, Hash: [32]byte{14}, Time: 112},
			Inclusion: v1Inclusion{Number: 12, Block: [32]byte{12}, Tx: [32]byte{12}}},
		gate: v1DisclosureEvidence{Head: v1Checkpoint{Number: 15, Hash: [32]byte{15}, Time: 115}, QuorumAt: 114, Cutoff: 130},
		revealProof: v1RevealEvidence{Tx: [32]byte{16}, Head: v1Checkpoint{Number: 18, Hash: [32]byte{18}, Time: 120},
			Inclusion: v1Inclusion{Number: 16, Block: [32]byte{16}, Tx: [32]byte{16}}},
	}
	fixture.client = v1Precommit{exchange: fixture.miner, chain: &fixture.adapter, publishDigest: func(_ context.Context, digest v1DisclosedDigest) error {
		fixture.publications = append(fixture.publications, digest)
		return nil
	}}
	return fixture
}

func (f *v1PrecommitTestFixture) readRecord(t *testing.T) v1PrecommitRecord {
	t.Helper()
	var r v1PrecommitRecord
	present, err := v1Read(f.path, &r)
	require.NoError(t, err)
	require.True(t, present)
	return r
}

func TestBondedV1PrecommitJournalPrecedesTheSend(t *testing.T) {
	fixture := newV1PrecommitTestFixture(t)
	fixture.adapter.onQuote = func() { require.NoError(t, os.Mkdir(fixture.path, 0700)) }
	require.ErrorIs(t, fixture.client.commit(t.Context(), fixture.spec), errV1Journal)
	require.Zero(t, fixture.adapter.commitRequests)
	require.NoError(t, os.Remove(fixture.path))
	fixture.adapter.onQuote = nil
	fixture.adapter.onCommit = func(req v1PrecommitRequest) {
		record := fixture.readRecord(t)
		require.Equal(t, req, record.Request)
		require.Equal(t, fixture.adapter.quote.Commitment, record.Commitment)
		require.NotEqual(t, [32]byte{}, req.DeliveryRef)
		require.NotEqual(t, [32]byte{}, req.Salt)
	}
	require.NoError(t, fixture.client.commit(t.Context(), fixture.spec))
	require.Equal(t, fixture.adapter.commitProof.Inclusion, fixture.readRecord(t).Commit)
	require.Equal(t, 1, fixture.adapter.commitSends)
}

func TestBondedV1PrecommitResumesTheExactOpeningAfterAnAmbiguousSend(t *testing.T) {
	for _, row := range []struct {
		name       string
		isHashLost bool
	}{
		{name: "known hash"},
		{name: "lost hash", isHashLost: true},
	} {
		t.Run(row.name, func(t *testing.T) {
			fixture := newV1PrecommitTestFixture(t)
			fixture.adapter.isCommitHashLost = row.isHashLost
			fixture.adapter.commitErr = errV1TestLostResponse
			require.ErrorIs(t, fixture.client.commit(t.Context(), fixture.spec), errV1TestLostResponse)
			before := fixture.readRecord(t)
			require.Empty(t, before.Commit)
			if row.isHashLost {
				require.Empty(t, before.Request.Tx)
			} else {
				require.Equal(t, fixture.adapter.commitProof.Tx, before.Request.Tx)
			}

			reopened := v1Precommit{exchange: fixture.miner, chain: &fixture.adapter}
			fixture.adapter.commitErr = nil
			fixture.adapter.onCommit = func(req v1PrecommitRequest) { require.Equal(t, before.Request, req) }
			require.NoError(t, reopened.commit(t.Context(), fixture.spec))
			after := fixture.readRecord(t)
			require.Equal(t, before.Commitment, after.Commitment)
			require.Equal(t, fixture.adapter.commitProof.Inclusion, after.Commit)
			require.Equal(t, after.Commit.Tx, after.Request.Tx)
			require.Equal(t, 1, fixture.adapter.commitSends)
			require.Equal(t, 2, fixture.adapter.commitRequests)
			require.NoError(t, reopened.commit(t.Context(), fixture.spec))
			require.Equal(t, 2, fixture.adapter.commitRequests)
			require.Equal(t, 1, fixture.commandRuns)
		})
	}
}

func TestBondedV1PrecommitRejectsAnUnusableQuoteBeforeSigning(t *testing.T) {
	fixture := newV1PrecommitTestFixture(t)
	for _, row := range []struct {
		name string
		edit func(*v1PrecommitQuote)
	}{
		{name: "deadline", edit: func(q *v1PrecommitQuote) { q.Head.Time = q.Deadline }},
		{name: "insufficient margin", edit: func(q *v1PrecommitQuote) { q.Head.Time = q.Deadline - 5 }},
		{name: "different deadline", edit: func(q *v1PrecommitQuote) { q.Deadline++ }},
		{name: "foreign activation checkpoint", edit: func(q *v1PrecommitQuote) { q.Head.Number-- }},
	} {
		t.Run(row.name, func(t *testing.T) {
			before := fixture.adapter.quote
			row.edit(&fixture.adapter.quote)
			defer func() { fixture.adapter.quote = before }()
			require.ErrorIs(t, fixture.client.commit(t.Context(), fixture.spec), errV1ExecutionWindow)
			require.NoFileExists(t, fixture.path)
			require.Zero(t, fixture.adapter.commitRequests)
		})
	}
}

func TestBondedV1DisclosureRequiresCanonicalCommitAndOpenWindow(t *testing.T) {
	fixture := newV1PrecommitTestFixture(t)
	ctx := t.Context()
	require.NoError(t, fixture.client.commit(ctx, fixture.spec))
	confirmed := fixture.adapter.commitProof
	fixture.adapter.commitProof.Inclusion.Block = [32]byte{30}
	require.ErrorIs(t, fixture.client.disclose(ctx, fixture.spec), errV1ExchangeMismatch)
	fixture.adapter.commitProof = confirmed

	approved := fixture.adapter.gate
	for _, row := range []struct {
		name string
		edit func(*v1DisclosureEvidence)
	}{
		{name: "exclusive cutoff", edit: func(g *v1DisclosureEvidence) { g.Head.Time = g.Cutoff }},
		{name: "unknown quorum time", edit: func(g *v1DisclosureEvidence) { g.QuorumAt = 0 }},
		{name: "quorum after checkpoint", edit: func(g *v1DisclosureEvidence) { g.QuorumAt = g.Head.Time + 1 }},
		{name: "checkpoint predates commitment", edit: func(g *v1DisclosureEvidence) { g.Head.Number = 11 }},
	} {
		t.Run(row.name, func(t *testing.T) {
			fixture.adapter.gate = approved
			row.edit(&fixture.adapter.gate)
			require.ErrorIs(t, fixture.client.disclose(t.Context(), fixture.spec), errV1Unavailable)
		})
	}
	fixture.adapter.gate = approved
	fixture.adapter.gateErr = errV1Unavailable // The chain adapter has not proved a full, unique roster.
	require.ErrorIs(t, fixture.client.disclose(ctx, fixture.spec), errV1Unavailable)
	require.Empty(t, fixture.publications)
	require.Zero(t, fixture.adapter.revealSends)
	require.False(t, fixture.readRecord(t).DigestPublished)

	fixture.adapter.gateErr = nil
	fixture.adapter.onReveal = func() {
		r := fixture.readRecord(t)
		require.True(t, r.DigestPublished)
		require.Equal(t, []v1DisclosedDigest{{Attempt: fixture.spec.Attempt, Digest: r.Request.Digest,
			Commitment: r.Commitment, Commit: r.Commit}}, fixture.publications)
	}
	require.NoError(t, fixture.client.disclose(ctx, fixture.spec))
	require.Equal(t, fixture.adapter.revealProof.Inclusion, fixture.readRecord(t).Reveal)
	require.NoError(t, fixture.client.disclose(ctx, fixture.spec))
	require.Equal(t, 1, fixture.adapter.revealSends)
	require.Len(t, fixture.publications, 1)
}

func TestBondedV1RevealResolvesAfterCutoffWithoutAnotherSend(t *testing.T) {
	for _, row := range []struct {
		name       string
		isHashLost bool
	}{
		{name: "known hash"},
		{name: "lost hash", isHashLost: true},
	} {
		t.Run(row.name, func(t *testing.T) {
			fixture := newV1PrecommitTestFixture(t)
			ctx := t.Context()
			require.NoError(t, fixture.client.commit(ctx, fixture.spec))
			fixture.adapter.isRevealHashLost = row.isHashLost
			fixture.adapter.revealErr = errV1TestLostResponse
			require.ErrorIs(t, fixture.client.disclose(ctx, fixture.spec), errV1TestLostResponse)
			before := fixture.readRecord(t)
			if row.isHashLost {
				require.Empty(t, before.RevealTx)
			} else {
				require.Equal(t, fixture.adapter.revealProof.Tx, before.RevealTx)
			}
			require.Empty(t, before.Reveal)

			reopened := v1Precommit{exchange: fixture.miner, chain: &fixture.adapter}
			fixture.adapter.gate.Head.Time = fixture.adapter.gate.Cutoff
			fixture.adapter.revealVerifyErr = errV1PrecommitUnconfirmed
			require.ErrorIs(t, reopened.disclose(ctx, fixture.spec), errV1Unavailable)
			before.RevealTx = fixture.adapter.revealProof.Tx
			require.Equal(t, before, fixture.readRecord(t))
			require.Equal(t, 1, fixture.adapter.revealSends)

			fixture.adapter.revealVerifyErr = nil
			require.NoError(t, reopened.disclose(ctx, fixture.spec))
			require.Equal(t, fixture.adapter.revealProof.Inclusion, fixture.readRecord(t).Reveal)
			require.Equal(t, 1, fixture.adapter.revealSends)
			require.Len(t, fixture.publications, 1)
		})
	}
}

func TestBondedV1PrecommitDeliveryRequiresMatchingPaymentAndReveal(t *testing.T) {
	fixture := newV1PrecommitTestFixture(t)
	ctx := t.Context()
	require.NoError(t, fixture.client.commit(ctx, fixture.spec))
	fixture.pay(t)
	paid := fixture.chain.paymentProof
	paid.Head = fixture.adapter.revealProof.Head
	fixture.chain.paymentProof = paid
	require.ErrorIs(t, fixture.client.deliver(ctx, fixture.spec), errV1DeliveryPending)
	require.NoError(t, fixture.client.disclose(ctx, fixture.spec))
	for _, row := range []struct {
		name string
		edit func(*v1Payment)
	}{
		{name: "unpaid", edit: func(p *v1Payment) { p.Paid = false }},
		{name: "wrong generation", edit: func(p *v1Payment) { p.Generation++ }},
		{name: "wrong digest", edit: func(p *v1Payment) { p.Digest = [32]byte{99} }},
		{name: "different checkpoint", edit: func(p *v1Payment) { p.Head.Hash = [32]byte{99} }},
	} {
		t.Run(row.name, func(t *testing.T) {
			fixture.chain.paymentProof = paid
			row.edit(&fixture.chain.paymentProof)
			require.ErrorIs(t, fixture.client.deliver(t.Context(), fixture.spec), errV1ExchangeMismatch)
			_, _, err := fixture.miner.wire.readV1Git(t.Context(), fixture.spec.Attempt, v1GitResult, fixture.spec.MinerKey)
			require.ErrorIs(t, err, errV1GitMissing)
		})
	}
	fixture.chain.paymentProof = paid
	confirmed := fixture.adapter.revealProof
	fixture.adapter.revealProof.Inclusion.Block = [32]byte{30}
	require.ErrorIs(t, fixture.client.deliver(ctx, fixture.spec), errV1ExchangeMismatch)
	fixture.adapter.revealProof = confirmed

	require.NoError(t, fixture.client.deliver(ctx, fixture.spec))
	packet, _, err := fixture.miner.wire.readV1Git(ctx, fixture.spec.Attempt, v1GitResult, fixture.spec.MinerKey)
	require.NoError(t, err)
	require.NoError(t, fixture.client.deliver(ctx, fixture.spec))
	retry, _, err := fixture.miner.wire.readV1Git(ctx, fixture.spec.Attempt, v1GitResult, fixture.spec.MinerKey)
	require.NoError(t, err)
	require.Equal(t, packet, retry)
	out, err := fixture.coordinator.receive(ctx, fixture.spec)
	require.NoError(t, err)
	require.Equal(t, v1TestOutput().Artifacts, out.Artifacts)
	require.Equal(t, 1, fixture.commandRuns)
}
