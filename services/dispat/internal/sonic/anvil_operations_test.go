//go:build !tinygo && !windows

package sonic_test

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
)

const (
	withdrawalMilli    = 1000
	excessMilli        = 31000
	jobRewardMilli     = 10000
	initialBondMilli   = 88000
	raisedBondMilli    = 90000
	extraDepositMilli  = 170000
	firstAttempt       = 1
	requiredMatches    = 2
	maximumAssignments = 3
	firstMinerIndex    = 0
	otherMinerIndex    = 1
	tieBreakerIndex    = 2
	taskByte           = 2
	recipeByte         = 3
	policyByte         = 4
	paidByte           = 5
	otherByte          = 6
	evidenceByte       = 7
	saltOffset         = 1
	expirySeconds      = 4 * bondedWindowSeconds
	nextSecond         = 1
	expiredStatus      = "expired"
	firstRound         = 0
	appealRound        = 1
	jurySeatCount      = 5
	seedMethod         = "anvil_mine"
	seedBlocks         = "0x6"
	inputLocation      = "inputs/first"
	backupLocation     = "inputs/mirror"
)

func TestLocalEVMStakeWithdrawal(t *testing.T) {
	ctx := t.Context()
	chain := newBondedChain(t, ctx)
	miner, address := chain.staked()
	before := chain.stake(miner)
	_, err := miner.RequestStakeWithdrawal(ctx, milli(excessMilli))
	require.Error(t, err)
	amount := milli(withdrawalMilli)
	_, err = miner.RequestStakeWithdrawal(ctx, amount)
	require.NoError(t, err)
	pending := chain.stake(miner)
	require.Equal(t, amount, new(big.Int).Sub(before.FreeWei, pending.FreeWei))
	require.Equal(t, amount, new(big.Int).Sub(pending.UnbondingWei, before.UnbondingWei))
	require.Greater(t, pending.UnbondingAt, chain.now())
	require.Zero(t, pending.CreditWei.Sign())
	_, err = miner.WithdrawStake(ctx, address.Hex())
	require.Error(t, err)
	chain.pass(pending.UnbondingAt - chain.now() + nextSecond)
	balance, err := chain.rpc.BalanceAt(ctx, address, nil)
	require.NoError(t, err)
	_, err = miner.WithdrawStake(ctx, address.Hex())
	require.NoError(t, err)
	require.Zero(t, chain.stake(miner).UnbondingWei.Sign())
	after, err := chain.rpc.BalanceAt(ctx, address, nil)
	require.NoError(t, err)
	require.Positive(t, after.Cmp(balance))
}

func openUnbonded(chain *bondedChain, client *sonic.Client) common.Hash {
	chain.t.Helper()
	chain.runs++
	spec := sonic.JobSpec{Run: [32]byte{chain.runs}, Task: [32]byte{taskByte}, Recipe: [32]byte{recipeByte}, Policy: [32]byte{policyByte}, Attempt: firstAttempt, Timeout: bondedTimeoutSeconds, ExpiresAt: chain.now() + expirySeconds, Matches: requiredMatches, MaximumMiners: maximumAssignments, Reward: milli(jobRewardMilli)}
	raw, _, err := client.OpenJob(chain.ctx, spec)
	require.NoError(chain.t, err)
	return common.HexToHash(raw)
}

func TestLocalEVMUnbondedLifecycleEdges(t *testing.T) {
	ctx := t.Context()
	chain := newBondedChain(t, ctx)
	client, owner := chain.wallet()
	id := openUnbonded(chain, client)
	applicant, applicantAddress := chain.wallet()
	_, err := applicant.Claim(ctx, id)
	require.NoError(t, err)
	_, err = applicant.ReleaseClaim(ctx, id)
	require.NoError(t, err)
	missing, err := client.Assignment(ctx, id, applicantAddress.Hex())
	require.NoError(t, err)
	require.Equal(t, sonic.PhaseMissing, sonic.AssignmentPhase(missing.Phase))
	miner, address := chain.wallet()
	_, err = miner.Claim(ctx, id)
	require.NoError(t, err)
	_, err = client.Confirm(ctx, id, address.Hex())
	require.NoError(t, err)
	_, err = miner.ReleaseClaim(ctx, id)
	require.Error(t, err)
	_, err = client.TimeoutAssignment(ctx, id, address.Hex())
	require.Error(t, err)
	active, err := client.ActiveMiners(ctx, id)
	require.NoError(t, err)
	require.Equal(t, []string{address.Hex()}, active)
	chain.pass(bondedTimeoutSeconds + nextSecond)
	_, err = client.TimeoutAssignment(ctx, id, address.Hex())
	require.NoError(t, err)
	active, err = client.ActiveMiners(ctx, id)
	require.NoError(t, err)
	require.Empty(t, active)
	_, err = client.Expire(ctx, id)
	require.Error(t, err)
	credit := chain.credit(client, owner)
	chain.pass(expirySeconds)
	_, err = client.Expire(ctx, id)
	require.NoError(t, err)
	require.Equal(t, expiredStatus, chain.status(client, id))
	_, err = client.Refund(ctx, id.Hex())
	require.NoError(t, err)
	require.Positive(t, chain.credit(client, owner).Cmp(credit))
}

func TestLocalEVMDisagreementAndDispute(t *testing.T) {
	ctx := t.Context()
	chain := newBondedChain(t, ctx)
	client, _ := chain.wallet()
	id := openUnbonded(chain, client)
	var miners [maximumAssignments]*sonic.Client
	var addresses [maximumAssignments]common.Address
	var results [maximumAssignments]sonic.Result
	paid := [32]byte{paidByte}
	for i, digest := range [maximumAssignments][32]byte{paid, {otherByte}, paid} {
		miners[i], addresses[i] = chain.wallet()
		miner := miners[i]
		if i == tieBreakerIndex {
			_, err := miner.Claim(ctx, id)
			require.Error(t, err)
			_, err = miner.RecordDisagreement(ctx, id)
			require.Error(t, err)
			_, err = client.RecordDisagreement(ctx, id)
			require.NoError(t, err)
		}
		_, err := miner.Claim(ctx, id)
		require.NoError(t, err)
		_, err = client.Confirm(ctx, id, addresses[i].Hex())
		require.NoError(t, err)
		results[i] = sonic.Result{JobID: id, Digest: digest, Salt: [32]byte{byte(i + saltOffset)}}
		_, err = miner.CommitResult(ctx, results[i])
		require.NoError(t, err)
	}
	for _, i := range []int{tieBreakerIndex, otherMinerIndex, firstMinerIndex} {
		_, err := miners[i].Reveal(ctx, results[i])
		require.NoError(t, err)
	}
	_, err := client.Accept(ctx, id, paid)
	require.NoError(t, err)
	matching, err := client.MatchingMiners(ctx, id, paid)
	require.NoError(t, err)
	first := addresses[firstMinerIndex].Hex()
	require.Equal(t, []string{first, addresses[tieBreakerIndex].Hex()}, matching)
	before, err := client.Account(ctx, first)
	require.NoError(t, err)
	_, err = client.Dispute(ctx, id, first, [32]byte{})
	require.Error(t, err)
	evidence := [32]byte{evidenceByte}
	_, err = client.Dispute(ctx, id, first, evidence)
	require.NoError(t, err)
	after, err := client.Account(ctx, first)
	require.NoError(t, err)
	require.Less(t, after.MinerScore, before.MinerScore)
	_, err = client.Dispute(ctx, id, first, evidence)
	require.Error(t, err)
}

type localCourt struct {
	chain                     *bondedChain
	client, juror, challenger *sonic.Client
}

func (court localCourt) openChallenge() common.Hash {
	chain := court.chain
	t, ctx := chain.t, chain.ctx
	t.Helper()
	paid := [32]byte{paidByte}
	job := chain.job(court.client, paid, paid, firstMinerIndex, otherMinerIndex)
	_, err := court.client.AnnounceInputs(ctx, job.id, inputLocation)
	require.Error(t, err)
	_, err = court.client.Accept(ctx, job.id, paid)
	require.NoError(t, err)
	_, err = court.juror.AnnounceInputs(ctx, job.id, inputLocation)
	require.Error(t, err)
	_, err = court.client.AnnounceInputs(ctx, job.id, inputLocation)
	require.NoError(t, err)
	_, err = court.challenger.Challenge(ctx, job.id)
	require.NoError(t, err)
	chain.call(seedMethod, seedBlocks)
	_, err = court.juror.Draw(ctx, job.id)
	require.NoError(t, err)
	return job.id
}

func (court localCourt) rule(id common.Hash) sonic.RoundTurnout {
	chain := court.chain
	t, ctx := chain.t, chain.ctx
	t.Helper()
	current, err := court.client.Case(ctx, id)
	require.NoError(t, err)
	tickets, err := court.juror.BestTickets(ctx, id, firstRound, new(big.Int).Mul(current.Fee, big.NewInt(bondedSeatLock)), jurySeatCount)
	require.NoError(t, err)
	require.Len(t, tickets, jurySeatCount)
	for _, ticket := range tickets {
		_, err = court.juror.ClaimSeat(ctx, id, ticket)
		require.NoError(t, err)
	}
	_, err = court.client.SeatJury(ctx, id)
	require.Error(t, err)
	chain.pass(bondedClaimSeconds)
	_, err = court.client.SeatJury(ctx, id)
	require.NoError(t, err)
	current, err = court.client.Case(ctx, id)
	require.NoError(t, err)
	require.Equal(t, sonic.CaseVoting, sonic.CasePhase(current.Phase))
	round, err := court.client.JuryRound(ctx, id, firstRound)
	require.NoError(t, err)
	_, err = court.juror.CommitVote(ctx, id, firstRound, [32]byte{otherByte})
	require.NoError(t, err)
	chain.pass(round.CommitEnd - chain.now())
	_, err = court.juror.RevealVote(ctx, id)
	require.NoError(t, err)
	chain.pass(round.RevealEnd - chain.now())
	_, err = court.client.Rule(ctx, id)
	require.NoError(t, err)
	return sonic.RoundTurnout{JobID: id, Round: firstRound, Seats: jurySeatCount, Voted: jurySeatCount, RevealEnd: round.RevealEnd}
}

func (court localCourt) checkScans(start uint64, expected []sonic.Seeded) {
	t, ctx := court.chain.t, court.chain.ctx
	t.Helper()
	head, err := court.client.Head(ctx)
	require.NoError(t, err)
	opened, err := court.client.OpenedCases(ctx, start, head)
	require.NoError(t, err)
	require.Equal(t, expected, opened)
	seeded, err := court.client.SeededCases(ctx, start, head)
	require.NoError(t, err)
	require.Equal(t, expected, seeded)
}

func TestLocalEVMBondedCourtEdgesAndLogScans(t *testing.T) {
	ctx := t.Context()
	chain := newBondedChain(t, ctx)
	client, _ := chain.wallet()
	juror, address := chain.staked()
	challenger, appellant := chain.wallet()
	court := localCourt{chain: chain, client: client, juror: juror, challenger: challenger}
	start, err := client.Head(ctx)
	require.NoError(t, err)
	_, err = juror.DepositStake(ctx, milli(extraDepositMilli))
	require.NoError(t, err)
	for _, amount := range []int64{initialBondMilli, raisedBondMilli} {
		_, err = juror.SetJurorBond(ctx, milli(amount))
		require.NoError(t, err)
		pool, err := client.JurorPool(ctx)
		require.NoError(t, err)
		require.Equal(t, map[string]*big.Int{address.Hex(): milli(amount)}, pool)
	}
	chain.pass(nextSecond)
	id := court.openChallenge()
	events := []sonic.Seeded{{JobID: id, Round: firstRound}}
	court.checkScans(start, events)
	head, err := client.Head(ctx)
	require.NoError(t, err)
	locations, err := client.Announcements(ctx, id, start, head)
	require.NoError(t, err)
	require.Equal(t, []string{inputLocation}, locations)
	_, err = client.AnnounceInputs(ctx, id, backupLocation)
	require.NoError(t, err)
	first := court.rule(id)
	turnout, err := client.Turnout(ctx)
	require.NoError(t, err)
	require.Equal(t, []sonic.RoundTurnout{first}, turnout)
	_, err = juror.Appeal(ctx, id)
	require.Error(t, err)
	_, err = challenger.Appeal(ctx, id)
	require.NoError(t, err)
	current, err := client.Case(ctx, id)
	require.NoError(t, err)
	require.Equal(t, uint8(appealRound), current.Round)
	require.Equal(t, appellant, current.Appellant)
	chain.call(seedMethod, seedBlocks)
	_, err = client.Draw(ctx, id)
	require.NoError(t, err)
	chain.pass(bondedClaimSeconds)
	_, err = client.SeatJury(ctx, id)
	require.NoError(t, err)
	round, err := client.JuryRound(ctx, id, appealRound)
	require.NoError(t, err)
	require.True(t, round.IsUnseated)
	events = append(events, sonic.Seeded{JobID: id, Round: appealRound})
	court.checkScans(start, events)
	current, err = client.Case(ctx, id)
	require.NoError(t, err)
	require.Equal(t, sonic.CaseFinal, sonic.CasePhase(current.Phase))
	_, err = client.Resolve(ctx, id)
	require.NoError(t, err)
	next := court.openChallenge()
	second := court.rule(next)
	chain.pass(bondedAppealSeconds)
	_, err = challenger.Appeal(ctx, next)
	require.Error(t, err)
	turnout, err = client.Turnout(ctx)
	require.NoError(t, err)
	require.Equal(t, []sonic.RoundTurnout{first, second}, turnout)
	court.checkScans(start, append(events, sonic.Seeded{JobID: next, Round: firstRound}))
	head, err = client.Head(ctx)
	require.NoError(t, err)
	votes, err := client.RevealedVotes(ctx, id, start, head)
	require.NoError(t, err)
	require.Equal(t, map[uint8]map[string][32]byte{firstRound: {address.Hex(): {otherByte}}}, votes)
	locations, err = client.Announcements(ctx, id, start, head)
	require.NoError(t, err)
	require.Equal(t, []string{inputLocation, backupLocation}, locations)
	now := chain.now()
	at, err := client.BlockAt(ctx, now, head)
	require.NoError(t, err)
	require.Equal(t, head, at)
	earlier, err := client.BlockAt(ctx, now-nextSecond, head)
	require.NoError(t, err)
	require.Less(t, earlier, head)
	stamp, err := client.BlockTime(ctx, earlier)
	require.NoError(t, err)
	require.Less(t, stamp, now)
}
