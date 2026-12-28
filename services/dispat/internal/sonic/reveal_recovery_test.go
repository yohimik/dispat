//go:build !tinygo && !windows

package sonic

import (
	"os"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

const revealRecoveryNonceRead = "eth_getTransactionCount"

func TestRestartResolvesAnOlderCommitmentOpening(t *testing.T) {
	for _, interruption := range []string{"replacement broadcast lost", "already mined", "classification unavailable", "opening synced before signing"} {
		t.Run(interruption, func(t *testing.T) {
			s := newStuckSigner(t)
			s.node.CheckNonces()
			url := os.Getenv(stuckDirectEnv)
			client, _ := fakeWallet(t, s.node, url, "REVEAL_CLIENT")
			peer, peerAddress := fakeWallet(t, s.node, url, "REVEAL_PEER")
			miner := s.machine(stuckFaultyEnv, sonictest.Wei(1))
			ctx := t.Context()
			spec := pinnedSpec(sonictest.Wei(10), 2, 2, 0, 1)
			run := WithBudget(ctx, common.Hash(spec.Run).Hex(), sonictest.Wei(50))
			opened, _, err := client.OpenJob(run, spec)
			require.NoError(t, err)
			id := common.HexToHash(opened)
			for _, wallet := range []struct {
				client  *Client
				address common.Address
			}{{miner, s.address}, {peer, peerAddress}} {
				_, err := wallet.client.Claim(ctx, id)
				require.NoError(t, err)
				_, err = client.Confirm(run, id, wallet.address.Hex())
				require.NoError(t, err)
			}

			first := Result{JobID: id, Digest: common.HexToHash("0x10"), Salt: common.HexToHash("0x20")}
			second := Result{JobID: id, Digest: common.HexToHash("0x11"), Salt: common.HexToHash("0x21")}
			s.faults.Fail(sendRawMethod, 0)
			_, err = miner.CommitResult(ctx, first)
			require.ErrorContains(t, err, "unresolved")
			firstTransaction := readTransaction(t, pendingFile(t, miner))
			require.NoError(t, miner.ForgetUncommittedReveal(ctx, id))
			pending, err := miner.PendingReveals(ctx)
			require.NoError(t, err)
			require.Equal(t, []Result{first}, pending, "a still-executing assignment can have a signed commitment")

			if interruption == "already mined" {
				_, err := s.node.Submit(firstTransaction)
				require.NoError(t, err)
			}
			switch interruption {
			case "replacement broadcast lost":
				s.faults.Fail(sendRawMethod, 0)
				_, err := miner.CommitResult(ctx, second)
				require.ErrorContains(t, err, "unresolved")
				require.True(t, s.faults.IsFired())
				replacement := readTransaction(t, pendingFile(t, miner))
				require.Equal(t, firstTransaction.Nonce(), replacement.Nonce())
				require.NotEqual(t, firstTransaction.Hash(), replacement.Hash())
			case "already mined":
				_, err := miner.CommitResult(ctx, second)
				require.ErrorIs(t, err, ErrRejectedEstimate)
			case "classification unavailable":
				s.faults.Fail(revealRecoveryNonceRead, 0)
				_, err := miner.CommitResult(ctx, second)
				require.ErrorIs(t, err, ErrPendingTransaction)
				require.True(t, s.faults.IsFired())
			case "opening synced before signing":
				require.NoError(t, miner.rememberReveal(ctx, second))
			}

			restarted, err := NewClient(ctx, miner.cfg)
			require.NoError(t, err)
			t.Cleanup(restarted.Close)
			if interruption != "already mined" {
				reveals, err := restarted.PendingReveals(ctx)
				require.NoError(t, err)
				require.Empty(t, reveals, "a missing commitment cannot select an opening")
				_, err = s.node.Submit(firstTransaction)
				require.NoError(t, err)
			}
			require.NoError(t, restarted.ForgetUncommittedReveal(ctx, id))
			reveals, err := restarted.PendingReveals(ctx)
			require.NoError(t, err)
			require.Equal(t, []Result{first}, reveals)
			other := Result{JobID: common.HexToHash("0x30"), Digest: first.Digest, Salt: first.Salt}
			require.NoError(t, restarted.rememberReveal(ctx, other))
			s.faults.Fail(ethCall, 0)
			available, err := restarted.PendingReveals(ctx)
			require.NoError(t, err)
			require.True(t, s.faults.IsFired())
			require.Equal(t, []Result{other}, available, "one unreadable assignment does not block another job")
			require.NoError(t, restarted.ForgetReveal(ctx, other.JobID))

			_, err = peer.CommitResult(ctx, Result{JobID: id, Digest: first.Digest, Salt: common.HexToHash("0x22")})
			require.NoError(t, err)
			_, err = restarted.Reveal(ctx, reveals[0])
			require.NoError(t, err)
			assignment, err := restarted.Assignment(ctx, id, s.address.Hex())
			require.NoError(t, err)
			require.Equal(t, PhaseRevealed, AssignmentPhase(assignment.Phase))
			require.Equal(t, first.Digest, assignment.Digest)
		})
	}
}

func TestClosedJobDiscardsAmbiguousUncommittedOpenings(t *testing.T) {
	s := newStuckSigner(t)
	s.node.CheckNonces()
	client, _ := fakeWallet(t, s.node, os.Getenv(stuckDirectEnv), "REVEAL_CLIENT")
	miner := s.machine(stuckFaultyEnv, sonictest.Wei(1))
	ctx := t.Context()
	spec := pinnedSpec(sonictest.Wei(10), 2, 2, 0, 1)
	run := WithBudget(ctx, common.Hash(spec.Run).Hex(), sonictest.Wei(50))
	opened, _, err := client.OpenJob(run, spec)
	require.NoError(t, err)
	id := common.HexToHash(opened)

	for _, salt := range []string{"0x41", "0x42"} {
		_, err := miner.CommitResult(ctx, Result{JobID: id, Digest: common.HexToHash("0x40"), Salt: common.HexToHash(salt)})
		require.ErrorIs(t, err, ErrRejectedEstimate)
	}
	path, err := miner.recordPath(id, revealRecordSuffix)
	require.NoError(t, err)
	pending, err := miner.PendingReveals(ctx)
	require.NoError(t, err)
	require.Empty(t, pending)
	require.FileExists(t, path, "open jobs retain unresolved openings")

	_, err = client.Cancel(run, id)
	require.NoError(t, err)
	s.faults.Fail(ethCall, 1)
	pending, err = miner.PendingReveals(ctx)
	require.NoError(t, err)
	require.Empty(t, pending)
	require.True(t, s.faults.IsFired())
	require.FileExists(t, path, "an unavailable job status cannot authorize cleanup")

	s.faults.Fail(sendRawMethod, 0)
	_, err = miner.DepositStake(ctx, sonictest.Wei(2))
	require.ErrorContains(t, err, "unresolved")
	pending, err = miner.PendingReveals(ctx)
	require.NoError(t, err)
	require.Empty(t, pending)
	require.FileExists(t, path, "pending signed bytes defer cleanup")
	_, err = miner.DepositStake(ctx, sonictest.Wei(2))
	require.NoError(t, err)

	pending, err = miner.PendingReveals(ctx)
	require.NoError(t, err)
	require.Empty(t, pending)
	require.NoFileExists(t, path, "cancelled jobs with no commitment or pending bytes can be discarded")
}

func TestSilencedJobPreservesItsMatchingChallengeOpening(t *testing.T) {
	m := newBondedMarket(t)
	m.silence()
	ctx := t.Context()
	winner := Result{JobID: m.id, Digest: m.honest, Salt: common.HexToHash("0x5b")}
	other := Result{JobID: m.id, Digest: m.paid, Salt: common.HexToHash("0x41")}
	require.NoError(t, m.other.rememberReveal(ctx, other))

	pending, err := m.other.PendingReveals(ctx)
	require.NoError(t, err)
	require.Equal(t, []Result{winner}, pending)
	job, err := m.other.Job(ctx, common.Hash(m.id).Hex())
	require.NoError(t, err)
	require.NotEqual(t, job.Result, pending[0].Digest, "the newer opening would incorrectly waive this challenge")

	require.NoError(t, m.juror.rememberReveal(ctx, winner))
	require.NoError(t, m.juror.rememberReveal(ctx, other))
	pending, err = m.juror.PendingReveals(ctx)
	require.NoError(t, err)
	require.Empty(t, pending, "a silenced job without this signer's commitment cannot select an opening")
	path, err := m.juror.recordPath(m.id, revealRecordSuffix)
	require.NoError(t, err)
	require.FileExists(t, path, "silence cannot authorize cleanup")

	_, err = m.other.Challenge(ctx, m.id)
	require.NoError(t, err)
}
