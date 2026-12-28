//go:build !tinygo && !windows

package sonic

import (
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

func TestStuckFollowupRetiredClaimDoesNotBlockDifferentJob(t *testing.T) {
	c, node := setupClient(t)
	ctx := t.Context()
	claim := leaveUnread(t, node, func() (string, error) { return c.Claim(ctx, jobHash) })
	_, err := c.Claim(ctx, otherJob)
	require.NoError(t, err)
	require.Equal(t, []string{claim}, settledHashes(t, c))

	release := leaveUnread(t, node, func() (string, error) { return c.ReleaseClaim(ctx, jobHash) })
	newJob := common.HexToHash("0xbe01")
	sent, err := c.Claim(ctx, newJob)
	require.NoError(t, err)
	require.NotEmpty(t, sent)
	require.Equal(t, []string{release}, settledHashes(t, c))
	require.EqualValues(t, 4, node.submissions.Load())
}

func TestStuckFollowupUnknownNonceOccupantLeavesPreviousEffectUnverified(t *testing.T) {
	s := newStuckSigner(t)
	s.node.CheckNonces()
	first := s.machine(stuckFaultyEnv, sonictest.Wei(1))
	other := s.machine(stuckDirectEnv, sonictest.Wei(1))
	ctx := t.Context()
	s.faults.Fail(sendRawMethod, 0)
	original, err := first.DepositStake(ctx, sonictest.Wei(2))
	require.ErrorContains(t, err, "unresolved")
	_, err = other.DepositStake(ctx, sonictest.Wei(3))
	require.NoError(t, err)

	sent, err := first.DepositStake(ctx, sonictest.Wei(2))
	require.ErrorIs(t, err, ErrTransactionDropped)
	require.ErrorContains(t, err, original)
	require.ErrorContains(t, err, "could not verify whether the earlier transaction took effect")
	require.ErrorContains(t, err, "Check the chain before retrying")
	require.Empty(t, sent)
	require.Equal(t, []string{"stake.deposit"}, s.node.Methods())
}
