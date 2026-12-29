//go:build !tinygo && !windows

package mining

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func interruptV1PrecommitWrite(t *testing.T, path string) func() {
	t.Helper()
	saved := path + ".saved"
	require.NoError(t, os.Rename(path, saved))
	require.NoError(t, os.Mkdir(path, 0700))
	return func() {
		t.Helper()
		require.NoError(t, os.Remove(path))
		require.NoError(t, os.Rename(saved, path))
	}
}

func TestBondedV1PrecommitResumesAfterCommitReceiptWriteFails(t *testing.T) {
	f := newV1PrecommitTestFixture(t)
	ctx := t.Context()
	var restore func()
	var opening v1PrecommitRecord
	f.adapter.onCommit = func(req v1PrecommitRequest) {
		opening = f.readRecord(t)
		require.Equal(t, opening.Request, req)
		restore = interruptV1PrecommitWrite(t, f.path)
	}
	require.ErrorIs(t, f.client.commit(ctx, f.spec), errV1Journal)
	require.Equal(t, 1, f.adapter.commitSends)
	restore()
	require.Equal(t, opening, f.readRecord(t))
	require.ErrorIs(t, f.client.disclose(ctx, f.spec), errV1Unavailable)
	require.Empty(t, f.publications)
	require.Zero(t, f.adapter.revealSends)

	f.adapter.onCommit = nil
	resumed := f.client
	require.NoError(t, resumed.commit(ctx, f.spec))
	confirmed := f.readRecord(t)
	opening.Request.Tx = f.adapter.commitProof.Tx
	opening.Commit = f.adapter.commitProof.Inclusion
	require.Equal(t, opening, confirmed)
	require.Equal(t, 1, f.adapter.commitSends)
	require.Equal(t, 1, f.commandRuns)
}

func TestBondedV1PrecommitRefusesCorruptJournalBeforeEffects(t *testing.T) {
	f := newV1PrecommitTestFixture(t)
	require.NoError(t, f.client.commit(t.Context(), f.spec))
	valid := f.readRecord(t)
	for _, row := range []struct {
		name string
		edit func(*testing.T)
		want error
	}{
		{
			name: "invalid encoding",
			edit: func(t *testing.T) {
				require.NoError(t, os.WriteFile(f.path, []byte("{"), 0600))
			},
			want: errV1Journal,
		},
		{
			name: "unsafe mode",
			edit: func(t *testing.T) {
				require.NoError(t, os.Chmod(f.path, 0644))
			},
			want: errV1Journal,
		},
		{
			name: "different ciphertext reference",
			edit: func(t *testing.T) {
				record := valid
				record.Request.DeliveryRef[0] ^= 1
				require.NoError(t, v1Write(f.path, record))
			},
			want: errV1ExchangeMismatch,
		},
		{
			name: "reveal hash without disclosure",
			edit: func(t *testing.T) {
				record := valid
				record.RevealTx = f.adapter.revealProof.Tx
				require.NoError(t, v1Write(f.path, record))
			},
			want: errV1ExchangeMismatch,
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			require.NoError(t, v1Write(f.path, valid))
			row.edit(t)
			before, err := os.ReadFile(f.path)
			require.NoError(t, err)
			require.ErrorIs(t, f.client.commit(t.Context(), f.spec), row.want)
			require.ErrorIs(t, f.client.disclose(t.Context(), f.spec), row.want)
			require.ErrorIs(t, f.client.deliver(t.Context(), f.spec), row.want)
			after, err := os.ReadFile(f.path)
			require.NoError(t, err)
			require.Equal(t, before, after)
			require.Equal(t, 1, f.adapter.commitRequests)
			require.Empty(t, f.publications)
			require.Zero(t, f.adapter.revealSends)
		})
	}
}

func TestBondedV1DisclosureReplaysExactDigestAfterMarkerWriteFails(t *testing.T) {
	f := newV1PrecommitTestFixture(t)
	ctx := t.Context()
	require.NoError(t, f.client.commit(ctx, f.spec))
	committed := f.readRecord(t)
	resumed := f.client
	resumed.publishDigest = nil
	require.ErrorIs(t, resumed.disclose(ctx, f.spec), errV1Unavailable)
	resumed.publishDigest = func(context.Context, v1DisclosedDigest) error {
		return errV1TestLostResponse
	}
	require.ErrorIs(t, resumed.disclose(ctx, f.spec), errV1TestLostResponse)
	require.Equal(t, committed, f.readRecord(t))
	require.Zero(t, f.adapter.revealSends)

	var restore func()
	publishCalls := 0
	expected := v1DisclosedDigest{
		Attempt: f.spec.Attempt, Digest: committed.Request.Digest,
		Commitment: committed.Commitment, Commit: committed.Commit,
	}
	resumed.publishDigest = func(_ context.Context, digest v1DisclosedDigest) error {
		publishCalls++
		require.Equal(t, expected, digest)
		if len(f.publications) == 0 {
			f.publications = append(f.publications, digest)
			restore = interruptV1PrecommitWrite(t, f.path)
		}
		return nil
	}
	require.ErrorIs(t, resumed.disclose(ctx, f.spec), errV1Journal)
	require.Equal(t, 1, publishCalls)
	require.Equal(t, []v1DisclosedDigest{expected}, f.publications)
	require.Zero(t, f.adapter.revealSends)
	restore()
	require.Equal(t, committed, f.readRecord(t))

	f.adapter.onReveal = func() {
		require.True(t, f.readRecord(t).DigestPublished)
	}
	require.NoError(t, resumed.disclose(ctx, f.spec))
	require.Equal(t, 2, publishCalls)
	require.Equal(t, []v1DisclosedDigest{expected}, f.publications)
	require.Equal(t, 1, f.adapter.revealSends)
	require.Equal(t, f.adapter.revealProof.Inclusion, f.readRecord(t).Reveal)
}

func TestBondedV1DisclosureRefusesInvalidEvidenceForPendingReveal(t *testing.T) {
	f := newV1PrecommitTestFixture(t)
	ctx := t.Context()
	require.NoError(t, f.client.commit(ctx, f.spec))
	f.adapter.revealErr = errV1PrecommitUnconfirmed
	require.ErrorIs(t, f.client.disclose(ctx, f.spec), errV1PrecommitUnconfirmed)
	pending := f.readRecord(t)
	require.Equal(t, f.adapter.revealProof.Tx, pending.RevealTx)
	require.Zero(t, pending.Reveal)

	f.adapter.revealVerifyErr = errV1TestLostResponse
	require.ErrorIs(t, f.client.disclose(ctx, f.spec), errV1TestLostResponse)
	f.adapter.revealVerifyErr = nil

	proof := f.adapter.revealProof
	f.adapter.revealProof.Digest[0] ^= 1
	require.ErrorIs(t, f.client.disclose(ctx, f.spec), errV1ExchangeMismatch)
	f.adapter.revealProof = proof
	f.adapter.revealProof.Inclusion.Number = pending.Commit.Number - 1
	require.ErrorIs(t, f.client.disclose(ctx, f.spec), errV1ExchangeMismatch)
	require.Equal(t, pending, f.readRecord(t))
	require.Equal(t, 1, f.adapter.revealSends)
	require.Len(t, f.publications, 1)

	f.adapter.revealProof = proof
	require.NoError(t, f.client.disclose(ctx, f.spec))
	require.Equal(t, proof.Inclusion, f.readRecord(t).Reveal)
	require.Equal(t, 1, f.adapter.revealSends)
}

func TestBondedV1PrecommitWithholdsDeliveryUntilTerminalPaymentIsReadable(t *testing.T) {
	f := newV1PrecommitTestFixture(t)
	ctx := t.Context()
	require.NoError(t, f.client.commit(ctx, f.spec))
	require.NoError(t, f.client.disclose(ctx, f.spec))
	f.pay(t)
	f.chain.paymentProof.Head = f.adapter.revealProof.Head
	f.chain.paymentProof.Terminal = false
	require.ErrorIs(t, f.client.deliver(ctx, f.spec), errV1DeliveryPending)

	resumed := f.client
	resumed.exchange.chain = v1FaultChain{v1Chain: f.chain, failPayment: true}
	require.ErrorIs(t, resumed.deliver(ctx, f.spec), errV1TestLostResponse)
	_, _, err := f.miner.wire.readV1Git(ctx, f.spec.Attempt, v1GitResult, f.spec.MinerKey)
	require.ErrorIs(t, err, errV1GitMissing)

	f.chain.paymentProof.Terminal = true
	resumed.exchange.chain = f.chain
	require.NoError(t, resumed.deliver(ctx, f.spec))
	received, err := f.coordinator.receive(ctx, f.spec)
	require.NoError(t, err)
	require.Equal(t, v1TestOutput().Artifacts, received.Artifacts)
	require.Equal(t, 1, f.commandRuns)
}
