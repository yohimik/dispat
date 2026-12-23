//go:build !tinygo && !windows

package sonic

import (
	"encoding/json"
	"math/big"
	"os"
	"testing"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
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
	require.Equal(t, big.NewInt(9), status.JurorBondWei)
	require.Equal(t, big.NewInt(10), status.SeatLockedWei)
	require.Equal(t, big.NewInt(13), status.ReleasingWei)
	require.Equal(t, uint64(9), status.ReleaseAt)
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
		{func() (string, error) { return c.SetJurorBond(ctx, big.NewInt(5)) }, stakeAddress, 0},
		{func() (string, error) { return c.SetJurorBond(ctx, big.NewInt(0)) }, stakeAddress, 0},
		{func() (string, error) { return c.ClaimSeat(ctx, jobHash, 3) }, juryAddress, 0},
		{func() (string, error) { return c.SeatJury(ctx, jobHash) }, juryAddress, 0},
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
	seated, err := c.Seats(ctx, jobHash, 0)
	require.NoError(t, err)
	require.Equal(t, []string{marketAddress.Hex(), marketAddress.Hex()}, seated, "a wallet may hold several seats")
	bond, err := c.BondBefore(ctx, "", 9)
	require.NoError(t, err)
	require.Equal(t, big.NewInt(3000), bond)
	best, err := c.BestTickets(ctx, jobHash, 0, big.NewInt(3), 2)
	require.NoError(t, err)
	require.Len(t, best, 2, "the lowest keys, at most one per seat")
	all, err := c.BestTickets(ctx, jobHash, 0, big.NewInt(3), 9)
	require.NoError(t, err)
	require.Len(t, all, 7, "one ticket per seat lock of the smaller of the frozen and the lockable bond: (9 bonded + 13 releasing) / 3")
	require.Equal(t, best, all[:2])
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
	votes, err := c.PendingVotes(t.Context())
	require.NoError(t, err)
	require.Len(t, votes, 1)
	salt := votes[0].Salt
	require.NotEqual(t, common.Hash{}, salt)
	restarted, err := NewClient(ctx, c.cfg)
	require.NoError(t, err)
	t.Cleanup(restarted.Close)
	_, err = restarted.CommitVote(ctx, jobHash, 0, digest)
	require.NoError(t, err, "a retried commitment reuses the journaled salt")
	votes, err = restarted.PendingVotes(t.Context())
	require.NoError(t, err)
	require.Equal(t, salt, votes[0].Salt)
	_, err = restarted.CommitVote(ctx, jobHash, 0, common.HexToHash("0xd2"))
	require.ErrorContains(t, err, "another digest", "a juror never votes twice in one round")
	_, err = restarted.RevealVote(ctx, jobHash)
	require.NoError(t, err)
	_, err = restarted.CommitVote(ctx, jobHash, 1, common.HexToHash("0xd2"))
	require.NoError(t, err, "an appeal round is a fresh vote")
	votes, err = restarted.PendingVotes(t.Context())
	require.NoError(t, err)
	require.Equal(t, uint8(1), votes[0].Round)
	require.NotEqual(t, salt, votes[0].Salt)
	require.NoError(t, restarted.ForgetVote(t.Context(), jobHash))
	_, err = restarted.RevealVote(ctx, jobHash)
	require.ErrorIs(t, err, os.ErrNotExist)
	path, err := c.recordPath(jobHash, voteRecordSuffix)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte("{}"), 0600))
	_, err = c.PendingVotes(t.Context())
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
	cases, err := c.SeededCases(ctx, 1, head)
	require.NoError(t, err)
	require.Empty(t, cases)
	turnout, err := c.Turnout(ctx)
	require.NoError(t, err)
	require.Empty(t, turnout, "no jury has sat")
	pool, err := c.JurorPool(ctx)
	require.NoError(t, err)
	require.Empty(t, pool)
	again, err := c.Turnout(ctx)
	require.NoError(t, err)
	require.Empty(t, again, "the cursor resumes")
}

func TestTicketKeysMatchTheJurysEncoding(t *testing.T) {
	bytes32, _ := abi.NewType("bytes32", "", nil)
	uint8Type, _ := abi.NewType("uint8", "", nil)
	address, _ := abi.NewType("address", "", nil)
	uint256, _ := abi.NewType("uint256", "", nil)
	arguments := abi.Arguments{{Type: bytes32}, {Type: bytes32}, {Type: uint8Type}, {Type: address}, {Type: uint256}}
	seed, juror := [32]byte{9, 8, 7}, common.HexToAddress("0x1234")
	encoded, err := arguments.Pack(seed, [32]byte(jobHash), uint8(1), juror, big.NewInt(300))
	require.NoError(t, err)
	require.Equal(t, crypto.Keccak256Hash(encoded), TicketKey(seed, jobHash, 1, juror, 300))
}

func TestBondedJobsAndTheDutyCursorSurviveARestart(t *testing.T) {
	c, _ := setupClient(t)
	state, err := c.DutyState(t.Context())
	next := state.Next
	require.NoError(t, err)
	require.Zero(t, next)
	require.NoError(t, c.SaveDutyState(t.Context(), DutyState{Next: 77, Cases: [][32]byte{{9}}}))
	require.Error(t, c.RememberBonded(t.Context(), jobHash, json.RawMessage("{")))
	require.NoError(t, c.RememberBonded(t.Context(), jobHash, json.RawMessage(`"dispat-offer:e30"`)))
	restarted, err := NewClient(t.Context(), c.cfg)
	require.NoError(t, err)
	t.Cleanup(restarted.Close)
	state, err = restarted.DutyState(t.Context())
	next = state.Next
	require.Equal(t, [][32]byte{{9}}, state.Cases)
	require.NoError(t, err)
	require.Equal(t, uint64(77), next)
	jobs, err := restarted.BondedJobs(t.Context())
	require.NoError(t, err)
	require.Equal(t, map[[32]byte]json.RawMessage{jobHash: json.RawMessage(`"dispat-offer:e30"`)}, jobs)
	require.NoError(t, restarted.ForgetBonded(t.Context(), jobHash))
	jobs, err = restarted.BondedJobs(t.Context())
	require.NoError(t, err)
	require.Empty(t, jobs)
	path, err := c.recordPath(jobHash, bondedRecordSuffix)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte("{"), 0600))
	_, err = c.BondedJobs(t.Context())
	require.ErrorContains(t, err, "bonded job record")
	duty, err := c.dutyPath()
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(duty, []byte("x"), 0600))
	_, err = c.DutyState(t.Context())
	require.Error(t, err)
}
