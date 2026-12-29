// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package marketplace_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

func fixtureDeployment() marketplace.DeploymentRef {
	return marketplace.DeploymentRef{Network: marketplace.NetworkRef{Backend: "memory", Token: "orchard/ledger"}, Token: "desk at the gate"}
}

func assetOnFixture() marketplace.AssetRef {
	return marketplace.AssetRef{Network: fixtureDeployment().Network, Token: "fruit credits"}
}

func amount(t *testing.T, asset marketplace.AssetRef, units string) marketplace.Amount {
	t.Helper()
	value, err := marketplace.NewAmount(asset, units)
	require.NoError(t, err)
	return value
}

func account(token string) marketplace.AccountRef {
	return marketplace.AccountRef{Deployment: fixtureDeployment(), Token: token}
}

func intent(token string) marketplace.IntentRef {
	return marketplace.IntentRef{Deployment: fixtureDeployment(), Token: token}
}

func accepted(t *testing.T, evidence marketplace.Evidence, err error) marketplace.Evidence {
	t.Helper()
	require.NoError(t, err)
	require.Equal(t, marketplace.OperationCommitted, evidence.Stage)
	require.Empty(t, evidence.Refusal)
	require.NotEmpty(t, evidence.Operation.Token)
	return evidence
}

func refused(t *testing.T, evidence marketplace.Evidence, err error) {
	t.Helper()
	require.NoError(t, err)
	require.Equal(t, marketplace.OperationRefused, evidence.Stage)
	require.NotEmpty(t, evidence.Refusal.Code)
	require.NotEmpty(t, evidence.Refusal.Message)
}

func openJob(t *testing.T, posting marketplace.Postingx, name string, mode marketplace.JobMode) marketplace.JobRef {
	t.Helper()
	request := marketplace.OpenRequest{Intent: intent(name), Sponsor: account("sponsor/cart"), Spec: marketplace.JobSpec{
		Mode: mode, Recipe: marketplace.Digest{1}, Reward: amount(t, assetOnFixture(), "5"),
		ExpiresAt: time.Unix(360, 0), ExecutionTimeout: time.Minute, Matches: 1, MaximumWorkers: 2,
	}}
	posted, err := posting.Open(t.Context(), request)
	accepted(t, posted.Evidence, err)
	replayed, err := posting.Open(t.Context(), request)
	require.NoError(t, err)
	require.Equal(t, posted, replayed)
	return posted.Job
}

func fundJob(t *testing.T, posting marketplace.Postingx, job marketplace.JobRef) {
	t.Helper()
	request := marketplace.FundRequest{
		JobIntent: marketplace.JobIntent{Intent: intent(job.Token + "/fund"), Job: job}, Sponsor: account("sponsor/cart"),
		Amount: amount(t, assetOnFixture(), "5"),
	}
	evidence, err := posting.Fund(t.Context(), request)
	accepted(t, evidence, err)
	again, err := posting.Fund(t.Context(), request)
	require.NoError(t, err)
	require.Equal(t, evidence, again)
	request.Amount = amount(t, assetOnFixture(), "4")
	_, err = posting.Fund(t.Context(), request)
	require.ErrorIs(t, err, errIntent)
}

func TestNonEVMPostingAssignmentAndSettlement(t *testing.T) {
	memory := newMemoryMarketplace(fixtureDeployment())
	var posting marketplace.Postingx = memory
	var assignments marketplace.Assignmentx = memory
	var settlement marketplace.Settlementx = memory
	var discovery marketplace.Discoveryx = memory
	ctx := t.Context()
	require.NoError(t, posting.CheckDeployment(ctx, fixtureDeployment()))
	require.ErrorIs(t, posting.CheckDeployment(ctx, marketplace.DeploymentRef{Network: fixtureDeployment().Network, Token: "another desk"}), errUnknown)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	require.ErrorIs(t, posting.CheckDeployment(cancelled, fixtureDeployment()), context.Canceled)

	job := openJob(t, posting, "post pinned work", marketplace.Pinned)
	snapshot, err := assignments.Inspect(ctx, job)
	require.NoError(t, err)
	require.Equal(t, marketplace.JobFunding, snapshot.Phase)
	worker := account("worker/fern")
	tooEarly, err := assignments.Claim(ctx, marketplace.ClaimRequest{JobIntent: marketplace.JobIntent{Intent: intent("too early"), Job: job}, Worker: worker})
	refused(t, tooEarly.Evidence, err)
	fundJob(t, posting, job)

	claim, err := assignments.Claim(ctx, marketplace.ClaimRequest{JobIntent: marketplace.JobIntent{Intent: intent("claim fern"), Job: job}, Worker: worker})
	accepted(t, claim.Evidence, err)
	activate := marketplace.AssignmentIntent{Intent: intent("activate fern"), Generation: claim.Generation}
	start, err := assignments.Activate(ctx, activate)
	require.NoError(t, err)
	require.Equal(t, marketplace.OperationSubmitted, start.Stage)

	result := marketplace.ResultRequest{AssignmentIntent: marketplace.AssignmentIntent{Intent: intent("commit too early"), Generation: claim.Generation}, Digest: marketplace.Digest{8}}
	evidence, err := assignments.Commit(ctx, result)
	refused(t, evidence, err)
	memory.recordActivation(claim.Generation, start, marketplace.OperationIncluded)
	included, err := discovery.Operation(ctx, start.Operation)
	require.NoError(t, err)
	require.Equal(t, marketplace.OperationIncluded, included.Stage)
	memory.recordActivation(claim.Generation, start, marketplace.OperationCommitted)
	committed, err := discovery.Operation(ctx, start.Operation)
	accepted(t, committed, err)
	require.Equal(t, included.Operation, committed.Operation)
	current, err := assignments.Assignment(ctx, claim.Generation)
	require.NoError(t, err)
	require.Equal(t, worker, current.Worker)
	require.Equal(t, committed, current.Activation)

	result.Intent = intent("commit finalized assignment")
	evidence, err = assignments.Commit(ctx, result)
	accepted(t, evidence, err)
	bad := result
	bad.Intent = intent("reveal wrong digest")
	bad.Digest = marketplace.Digest{9}
	evidence, err = assignments.Reveal(ctx, bad)
	refused(t, evidence, err)
	result.Intent = intent("reveal result")
	evidence, err = assignments.Reveal(ctx, result)
	accepted(t, evidence, err)
	evidence, err = assignments.Timeout(ctx, marketplace.AssignmentIntent{Intent: intent("timeout disclosed generation"), Generation: claim.Generation})
	refused(t, evidence, err)
	second, err := assignments.Claim(ctx, marketplace.ClaimRequest{JobIntent: marketplace.JobIntent{Intent: intent("claim never used"), Job: job}, Worker: account("worker/oak")})
	accepted(t, second.Evidence, err)
	evidence, err = assignments.Timeout(ctx, marketplace.AssignmentIntent{Intent: intent("remove expired generation"), Generation: second.Generation})
	accepted(t, evidence, err)
	_, err = assignments.Assignment(ctx, second.Generation)
	require.ErrorIs(t, err, errUnknown)

	request := marketplace.AcceptRequest{JobIntent: marketplace.JobIntent{Intent: intent("accept result"), Job: job}, Outcome: result.Digest}
	evidence, err = settlement.Accept(ctx, request)
	accepted(t, evidence, err)
	again, err := settlement.Accept(ctx, request)
	require.NoError(t, err)
	require.Equal(t, evidence, again)
	paid, err := settlement.Settlement(ctx, job)
	require.NoError(t, err)
	require.Equal(t, marketplace.JobSettled, paid.Phase)
	require.Equal(t, result.Digest, paid.Outcome)
	require.Equal(t, []marketplace.RankedPayment{{Recipient: worker, Amount: amount(t, assetOnFixture(), "5"), Rank: 1}}, paid.Payments)
	evidence, err = settlement.Dispute(ctx, marketplace.DisputeRequest{
		JobIntent: marketplace.JobIntent{Intent: intent("dispute payout"), Job: job}, Worker: worker, Evidence: marketplace.Digest{4},
	})
	accepted(t, evidence, err)
	disputed, err := settlement.Settlement(ctx, job)
	require.NoError(t, err)
	require.Equal(t, marketplace.JobDisputed, disputed.Phase)
	require.Equal(t, paid.Payments, disputed.Payments)
}

func TestNonEVMBondedJuryRoundAndAppeal(t *testing.T) {
	memory := newMemoryMarketplace(fixtureDeployment())
	var jury marketplace.Juryx = memory
	ctx := t.Context()
	job := openJob(t, memory, "bonded work", marketplace.Bonded)
	fundJob(t, memory, job)
	opened, err := jury.Challenge(ctx, marketplace.ChallengeRequest{
		JobIntent: marketplace.JobIntent{Intent: intent("challenge result"), Job: job}, Challenger: account("sponsor/cart"),
	})
	accepted(t, opened.Evidence, err)
	seat := marketplace.SeatRequest{JuryIntent: marketplace.JuryIntent{Intent: intent("claim seat"), Case: opened.Case, Round: 1}, Juror: account("juror/rain")}
	eligible, err := jury.IsEligible(ctx, seat)
	require.NoError(t, err)
	require.False(t, eligible)
	draw := seat.JuryIntent
	draw.Intent = intent("draw jurors")
	evidence, err := jury.Draw(ctx, draw)
	accepted(t, evidence, err)
	eligible, err = jury.IsEligible(ctx, seat)
	require.NoError(t, err)
	require.True(t, eligible)
	vote := marketplace.VoteRequest{SeatRequest: seat, Digest: marketplace.Digest{3}}
	vote.Intent = intent("vote without seat")
	evidence, err = jury.Vote(ctx, vote)
	refused(t, evidence, err)
	evidence, err = jury.ClaimSeat(ctx, seat)
	accepted(t, evidence, err)
	vote.Intent = intent("cast vote")
	evidence, err = jury.Vote(ctx, vote)
	accepted(t, evidence, err)
	resolve := draw
	resolve.Intent = intent("resolve result")
	evidence, err = jury.Resolve(ctx, resolve)
	accepted(t, evidence, err)
	decided, err := jury.Case(ctx, opened.Case)
	require.NoError(t, err)
	require.Equal(t, marketplace.JuryResolved, decided.Round.Phase)
	require.Equal(t, []marketplace.AccountRef{seat.Juror}, decided.Round.Roster)
	resolve.Intent = intent("appeal verdict")
	evidence, err = jury.Appeal(ctx, resolve)
	accepted(t, evidence, err)
	appealed, err := jury.Case(ctx, opened.Case)
	require.NoError(t, err)
	require.EqualValues(t, 2, appealed.Round.Number)
	require.Equal(t, marketplace.JuryAwaitingDraw, appealed.Round.Phase)
	require.Empty(t, appealed.Round.Roster)
}

func TestNonEVMDiscoveryPagesAndAnchors(t *testing.T) {
	memory := newMemoryMarketplace(fixtureDeployment())
	var discovery marketplace.Discoveryx = memory
	ctx := t.Context()
	first := openJob(t, memory, "first", marketplace.Pinned)
	second := openJob(t, memory, "second", marketplace.Bonded)
	query := marketplace.PageRequest{Deployment: fixtureDeployment(), Limit: 1}
	jobs, err := discovery.Jobs(ctx, query)
	require.NoError(t, err)
	require.Len(t, jobs.Jobs, 1)
	require.Equal(t, first, jobs.Jobs[0].Ref)
	require.False(t, jobs.Snapshot.IsHistoryComplete)
	require.NotEmpty(t, jobs.Next.Token)
	query.Anchor = jobs.Snapshot.Anchor
	query.After = jobs.Next
	page, err := discovery.Jobs(ctx, query)
	require.NoError(t, err)
	require.Len(t, page.Jobs, 1)
	require.Equal(t, second, page.Jobs[0].Ref)
	require.Empty(t, page.Next)
	_, err = discovery.Events(ctx, query)
	require.ErrorIs(t, err, errHistory)
	query.After = marketplace.CursorRef{}
	events, err := discovery.Events(ctx, query)
	require.NoError(t, err)
	require.Len(t, events.Events, 1)
	require.Equal(t, first, events.Events[0].Job)
	query.After = events.Next
	memory.anchor.Token = "checkpoint@replacement-view"
	_, err = discovery.Events(ctx, query)
	require.ErrorIs(t, err, errHistory)
	_, err = discovery.Operation(ctx, marketplace.OperationRef{Deployment: fixtureDeployment(), Token: "missing"})
	require.ErrorIs(t, err, errUnknown)
}

func TestNonEVMFundsUseAssetScopedPositionsAndConsumeRefundOnce(t *testing.T) {
	memory := newMemoryMarketplace(fixtureDeployment())
	var funds marketplace.Fundsx = memory
	var settlement marketplace.Settlementx = memory
	ctx := t.Context()
	owner := account("sponsor/cart")
	asset := assetOnFixture()
	key := marketplace.AssetAccount{Account: owner, Asset: asset}
	memory.funds[key] = fundedFixture(t, asset, "30")
	request := marketplace.FundsRequest{Account: key}
	initial := checkFixtureFunds(t, funds, request, "30", "0", "0", "0")
	deposit := marketplace.TransferRequest{Intent: intent("add stake"), Account: owner, Amount: amount(t, asset, "8")}
	evidence, err := funds.DepositStake(ctx, deposit)
	accepted(t, evidence, err)
	deposited := checkFixtureFunds(t, funds, request, "22", "8", "0", "0")
	require.NotEqual(t, initial.Anchor, deposited.Anchor)
	again, err := funds.DepositStake(ctx, deposit)
	require.NoError(t, err)
	require.Equal(t, evidence, again)
	require.Equal(t, deposited, checkFixtureFunds(t, funds, request, "22", "8", "0", "0"))
	bond := marketplace.TransferRequest{Intent: intent("set bond"), Account: owner, Amount: amount(t, asset, "6")}
	evidence, err = funds.SetBond(ctx, bond)
	accepted(t, evidence, err)
	bonded := checkFixtureFunds(t, funds, request, "22", "2", "6", "0")
	require.NotEqual(t, deposited.Anchor, bonded.Anchor)
	bond.Intent = intent("insufficient free stake")
	bond.Amount = amount(t, asset, "13")
	evidence, err = funds.SetBond(ctx, bond)
	refused(t, evidence, err)
	require.Equal(t, errFreeStake.Error(), evidence.Refusal.Message)
	require.Equal(t, bonded, checkFixtureFunds(t, funds, request, "22", "2", "6", "0"))
	otherAsset := marketplace.AssetRef{Network: asset.Network, Token: "gas credits"}
	_, err = funds.ReadFunds(ctx, marketplace.FundsRequest{Account: marketplace.AssetAccount{Account: owner, Asset: otherAsset}})
	require.ErrorIs(t, err, errUnknown)

	job := openJob(t, memory, "refund me", marketplace.Pinned)
	fundJob(t, memory, job)
	funded := checkFixtureFunds(t, funds, request, "17", "2", "6", "0")
	require.NotEqual(t, bonded.Anchor, funded.Anchor)
	evidence, err = settlement.Cancel(ctx, marketplace.JobIntent{Intent: intent("cancel before work"), Job: job})
	accepted(t, evidence, err)
	refund := marketplace.RefundRequest{JobIntent: marketplace.JobIntent{Intent: intent("refund sponsor"), Job: job}, Sponsor: owner, Asset: asset}
	evidence, err = funds.Refund(ctx, refund)
	accepted(t, evidence, err)
	credited := checkFixtureFunds(t, funds, request, "17", "2", "6", "5")
	require.NotEqual(t, funded.Anchor, credited.Anchor)
	refund.Intent = intent("second refund")
	evidence, err = funds.Refund(ctx, refund)
	refused(t, evidence, err)
	position := checkFixtureFunds(t, funds, request, "17", "2", "6", "5")
	require.Equal(t, credited, position)
	principal, err := position.FreeStake.Add(position.JurorBond)
	require.NoError(t, err)
	require.Equal(t, amount(t, asset, "8"), principal)
	withdraw := marketplace.TransferRequest{Intent: intent("withdraw credit"), Account: owner, Amount: amount(t, asset, "3")}
	evidence, err = funds.Withdraw(ctx, withdraw)
	accepted(t, evidence, err)
	withdrawn := checkFixtureFunds(t, funds, request, "20", "2", "6", "2")
	require.NotEqual(t, credited.Anchor, withdrawn.Anchor)
	withdraw.Intent = intent("excess withdrawal")
	evidence, err = funds.Withdraw(ctx, withdraw)
	refused(t, evidence, err)
	require.Equal(t, withdrawn, checkFixtureFunds(t, funds, request, "20", "2", "6", "2"))

	expired := openJob(t, memory, "expired work", marketplace.Bonded)
	evidence, err = settlement.Expire(ctx, marketplace.JobIntent{Intent: intent("expire pending funding"), Job: expired})
	accepted(t, evidence, err)
	current, err := settlement.Settlement(ctx, expired)
	require.NoError(t, err)
	require.Equal(t, marketplace.JobExpired, current.Phase)
}

func TestNonEVMIntentAndEvidenceSnapshotsResistCallerMutation(t *testing.T) {
	memory := newMemoryMarketplace(fixtureDeployment())
	ctx := t.Context()
	worker := account("worker/fern")
	post := marketplace.OpenRequest{Intent: intent("snapshot posting"), Sponsor: account("sponsor/cart"), Spec: marketplace.JobSpec{
		Mode: marketplace.Pinned, Reward: amount(t, assetOnFixture(), "5"), EligibleWorkers: []marketplace.AccountRef{worker},
	}}
	posted, err := memory.Open(ctx, post)
	accepted(t, posted.Evidence, err)
	post.Spec.EligibleWorkers[0] = account("different worker")
	_, err = memory.Open(ctx, post)
	require.ErrorIs(t, err, errIntent)

	read, err := memory.Inspect(ctx, posted.Job)
	require.NoError(t, err)
	require.Equal(t, []marketplace.AccountRef{worker}, read.Spec.EligibleWorkers)
	read.Spec.EligibleWorkers[0] = account("changed from inspect")
	page, err := memory.Jobs(ctx, marketplace.PageRequest{Deployment: fixtureDeployment(), Limit: 1})
	require.NoError(t, err)
	require.Len(t, page.Jobs, 1)
	require.Equal(t, []marketplace.AccountRef{worker}, page.Jobs[0].Spec.EligibleWorkers)
	page.Jobs[0].Spec.EligibleWorkers[0] = account("changed from discovery")
	read, err = memory.Inspect(ctx, posted.Job)
	require.NoError(t, err)
	require.Equal(t, []marketplace.AccountRef{worker}, read.Spec.EligibleWorkers)

	result := marketplace.ResultRequest{AssignmentIntent: marketplace.AssignmentIntent{
		Intent: intent("commit with unknown generation"), Generation: marketplace.GenerationRef{Deployment: fixtureDeployment(), Token: "unknown"},
	}, Digest: marketplace.Digest{5}}
	evidence, err := memory.Commit(ctx, result)
	refused(t, evidence, err)
	evidence.Refusal.Message = "rewritten by caller"
	durable, err := memory.Operation(ctx, evidence.Operation)
	refused(t, durable, err)
	require.Equal(t, errUnknown.Error(), durable.Refusal.Message)
	_, err = memory.Reveal(ctx, result)
	require.ErrorIs(t, err, errIntent)
}
