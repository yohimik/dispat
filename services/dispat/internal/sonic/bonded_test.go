//go:build !tinygo

package sonic

import (
	"math/big"
	"os"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
)

func TestStakeStatusAndBondedCallsSignTheRightContracts(t *testing.T) {
	c, node := setupClient(t)
	ctx := t.Context()
	status, err := c.StakeStatus(ctx, "")
	require.NoError(t, err)
	require.Equal(t, big.NewInt(4), status.FreeWei)
	require.Equal(t, big.NewInt(6), status.LockedWei)
	require.Equal(t, big.NewInt(9), status.UnbondingWei)
	require.Equal(t, big.NewInt(19), status.CreditWei)
	require.Equal(t, uint64(11), status.UnbondingAt)
	require.True(t, status.IsJuror)
	_, err = c.DepositStake(ctx, big.NewInt(0))
	require.ErrorContains(t, err, "positive")
	for _, call := range []struct {
		send  func() (string, error)
		to    common.Address
		value int64
	}{
		{func() (string, error) { return c.DepositStake(ctx, big.NewInt(3)) }, stakeAddress, 3},
		{func() (string, error) { return c.RequestStakeWithdrawal(ctx, big.NewInt(2)) }, stakeAddress, 0},
		{func() (string, error) { return c.WithdrawStake(ctx, "") }, stakeAddress, 0},
		{func() (string, error) { return c.OptInJuror(ctx) }, stakeAddress, 0},
		{func() (string, error) { return c.OptOutJuror(ctx) }, stakeAddress, 0},
		{func() (string, error) { return c.Challenge(ctx, jobHash) }, marketAddress, 500},
		{func() (string, error) { return c.Appeal(ctx, jobHash) }, juryAddress, 1100},
		{func() (string, error) { return c.Escalate(ctx, jobHash) }, marketAddress, 0},
		{func() (string, error) { return c.Finalize(ctx, jobHash) }, marketAddress, 0},
		{func() (string, error) { return c.Resolve(ctx, jobHash) }, marketAddress, 0},
		{func() (string, error) { return c.AnnounceInputs(ctx, jobHash, "dispat-offer:e30") }, marketAddress, 0},
		{func() (string, error) { return c.Draw(ctx, jobHash) }, juryAddress, 0},
		{func() (string, error) { return c.Rule(ctx, jobHash) }, juryAddress, 0},
		{func() (string, error) { return c.CloseCase(ctx, jobHash) }, juryAddress, 0},
	} {
		_, err := call.send()
		require.NoError(t, err)
		tx := node.lastTx.Load()
		require.Equal(t, call.to, *tx.To())
		require.Equal(t, big.NewInt(call.value), tx.Value(), "bonds are the seats times the juror fee")
	}
	end, err := c.ChallengeEnd(ctx, jobHash)
	require.NoError(t, err)
	require.Equal(t, uint64(len("disclosedAt")), end)
	seated, err := c.Jurors(ctx, jobHash, 0)
	require.NoError(t, err)
	require.Equal(t, []string{marketAddress.Hex()}, seated)
	current, err := c.Case(ctx, jobHash)
	require.NoError(t, err)
	require.Equal(t, uint8(CaseVoting), current.Phase)
}

func TestJurorVoteIsJournaledOnceAndRevealedAfterARestart(t *testing.T) {
	c, _ := setupClient(t)
	ctx := t.Context()
	digest := common.HexToHash("0xd1")
	_, err := c.CommitVote(ctx, jobHash, 0, [32]byte{})
	require.Error(t, err)
	_, err = c.CommitVote(ctx, jobHash, 0, digest)
	require.NoError(t, err)
	votes, err := c.PendingVotes()
	require.NoError(t, err)
	require.Len(t, votes, 1)
	salt := votes[0].Salt
	require.NotEqual(t, common.Hash{}, salt)
	restarted, err := NewClient(ctx, c.cfg)
	require.NoError(t, err)
	t.Cleanup(restarted.Close)
	_, err = restarted.CommitVote(ctx, jobHash, 0, digest)
	require.NoError(t, err, "a retried commitment reuses the journaled salt")
	votes, err = restarted.PendingVotes()
	require.NoError(t, err)
	require.Equal(t, salt, votes[0].Salt)
	_, err = restarted.CommitVote(ctx, jobHash, 0, common.HexToHash("0xd2"))
	require.ErrorContains(t, err, "another digest", "a juror never votes twice in one round")
	_, err = restarted.RevealVote(ctx, jobHash)
	require.NoError(t, err)
	_, err = restarted.CommitVote(ctx, jobHash, 1, common.HexToHash("0xd2"))
	require.NoError(t, err, "an appeal round is a fresh vote")
	votes, err = restarted.PendingVotes()
	require.NoError(t, err)
	require.Equal(t, uint8(1), votes[0].Round)
	require.NotEqual(t, salt, votes[0].Salt)
	require.NoError(t, restarted.ForgetVote(jobHash))
	_, err = restarted.RevealVote(ctx, jobHash)
	require.ErrorIs(t, err, os.ErrNotExist)
	path, err := c.recordPath(jobHash, voteRecordSuffix)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte("{}"), 0600))
	_, err = c.PendingVotes()
	require.ErrorContains(t, err, "invalid")
}

func TestBondedEventsSkipOtherEvents(t *testing.T) {
	c, _ := setupClient(t)
	ctx := t.Context()
	head, err := c.Head(ctx)
	require.NoError(t, err)
	locations, err := c.Announcements(ctx, jobHash, 1, head)
	require.NoError(t, err)
	require.Empty(t, locations, "a JobOpened log is not an announcement")
	cases, err := c.DrawnCases(ctx, 1, head)
	require.NoError(t, err)
	require.Empty(t, cases)
}
