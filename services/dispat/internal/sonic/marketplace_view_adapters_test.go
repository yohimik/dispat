// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo

package sonic

import (
	"context"
	"encoding/json"
	"math/big"
	"os"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

func TestMarketplaceViewAdaptersRejectInvalidJobBeforeTheUnderlyingRead(t *testing.T) {
	client := &runtimeClient{}
	ctx := t.Context()
	token := common.Hash{}.Hex()
	t.Run("assignment", func(t *testing.T) {
		assertMarketplaceTokenRefusal(t, func() (marketplace.AssignmentView, error) {
			return client.Assignment(ctx, token, common.HexToAddress("0x98").Hex())
		})
	})
	t.Run("case", func(t *testing.T) {
		assertMarketplaceTokenRefusal(t, func() (marketplace.CaseView, error) { return client.Case(ctx, token) })
	})
	t.Run("jury round", func(t *testing.T) {
		assertMarketplaceTokenRefusal(t, func() (marketplace.RoundView, error) { return client.JuryRound(ctx, token, 1) })
	})
	pending := marketplace.PendingResult{JobID: token, Digest: [32]byte{1}, Salt: [32]byte{2}}
	t.Run("commit result", func(t *testing.T) {
		assertMarketplaceTokenRefusal(t, func() (string, error) { return client.CommitResult(ctx, pending) })
	})
	t.Run("reveal", func(t *testing.T) {
		assertMarketplaceTokenRefusal(t, func() (string, error) { return client.Reveal(ctx, pending) })
	})
}

func TestMarketplaceViewAdaptersMapAssignmentsAndCasesAndRefuseUnknownPhases(t *testing.T) {
	node, url := fakeChain(t)
	legacy, wallet := fakeWallet(t, node, url, "VIEW_PHASE")
	client := &runtimeClient{Client: legacy}
	ctx := t.Context()
	job := common.HexToHash("0xa401")
	assignment := bindings.DispatVerificationAssignment{Phase: uint8(PhaseCommitted), Deadline: 51, Commitment: [32]byte{1}, Digest: [32]byte{2}}
	node.Answer(sonictest.MarketAddress, "getAssignment", assignment)
	gotAssignment, err := client.Assignment(ctx, job.Hex(), wallet.Hex())
	require.NoError(t, err)
	require.Equal(t, marketplace.AssignmentView{Phase: marketplace.PhaseCommitted, Deadline: 51, Commitment: [32]byte{1}, Digest: [32]byte{2}}, gotAssignment)
	const unsupportedPhase = 255
	assignment.Phase = unsupportedPhase
	node.Answer(sonictest.MarketAddress, "getAssignment", assignment)
	gotAssignment, err = client.Assignment(ctx, job.Hex(), wallet.Hex())
	require.EqualError(t, err, "unknown Sonic assignment phase 255")
	require.Equal(t, marketplace.AssignmentView{}, gotAssignment)

	rawCase := bindings.DispatJuryCase{Phase: uint8(CaseRuled), Round: 1, HasMajority: true, IsUpheld: true,
		FirstHasMajority: true, CreatedBlock: 73, AppealEnd: 84, VotingSeconds: 95, Fee: big.NewInt(20),
		Paid: [32]byte{3}, Verdict: [32]byte{4}, FirstVerdict: [32]byte{5}, Appellant: wallet}
	node.Answer(sonictest.JuryAddress, "getCase", rawCase)
	gotCase, err := client.Case(ctx, job.Hex())
	require.NoError(t, err)
	require.Equal(t, marketplace.CaseView{Phase: marketplace.CaseRuled, Round: 1, HasMajority: true, IsUpheld: true,
		FirstHasMajority: true, CreatedBlock: 73, AppealEnd: 84, VotingSeconds: 95, Fee: big.NewInt(20),
		Paid: [32]byte{3}, Verdict: [32]byte{4}, FirstVerdict: [32]byte{5}, Appellant: wallet.Hex()}, gotCase)
	rawCase.Phase = unsupportedPhase
	node.Answer(sonictest.JuryAddress, "getCase", rawCase)
	gotCase, err = client.Case(ctx, job.Hex())
	require.EqualError(t, err, "unknown Sonic case phase 255")
	require.Equal(t, marketplace.CaseView{}, gotCase)
	require.Empty(t, node.Methods())
}

func TestMarketplaceViewAdaptersPreserveDeploymentAndTreasuryResults(t *testing.T) {
	setBuildTreasury(t, sonictest.TreasuryAddress.Hex())
	node, url := fakeChain(t)
	legacy, _ := fakeWallet(t, node, url, "VIEW_DEPLOYMENT")
	client := &runtimeClient{Client: legacy}
	ctx := t.Context()

	node.Answer(sonictest.MarketAddress, "stake", common.Address{})
	checks, err := client.VerifyDeployment(ctx)
	require.EqualError(t, err, bondedContractsError)
	require.Nil(t, checks)

	node.Answer(sonictest.MarketAddress, "stake", sonictest.StakeAddress)
	checks, err = client.VerifyDeployment(ctx)
	require.NoError(t, err)
	names := make([]string, 0, len(checks))
	foundTreasury := false
	for _, check := range checks {
		names = append(names, check.Name)
		require.True(t, check.IsPassed, check.Name)
		require.Empty(t, check.Problem, check.Name)
		if check.Name == checkEscrowTreasury {
			require.Equal(t, sonictest.TreasuryAddress.Hex(), check.Found)
			foundTreasury = true
		}
	}
	require.ElementsMatch(t, everyDeploymentCheck, names)
	require.True(t, foundTreasury)
	require.True(t, IsRuntimeBuildTreasuryPaid(checks))
	require.Empty(t, node.Methods())

	setBuildTreasury(t, otherTreasury)
	require.False(t, IsRuntimeBuildTreasuryPaid(checks))
	require.False(t, IsRuntimeBuildTreasuryPaid(nil))
}

func TestMarketplaceViewAdaptersKeepCorruptJournalReadsEmpty(t *testing.T) {
	node, url := fakeChain(t)
	legacy, _ := fakeWallet(t, node, url, "VIEW_JOURNAL")
	client := &runtimeClient{Client: legacy}
	ctx := t.Context()
	job := common.HexToHash("0xa501")
	reveal := revealRecord{Digest: [32]byte{6}, Salt: [32]byte{7}}
	vote := voteRecord{Round: 1, Digest: [32]byte{8}, Salt: [32]byte{9}}
	bonded := json.RawMessage(`{"case":"pending"}`)

	require.NoError(t, legacy.writeJobRecord(ctx, job, revealRecordSuffix, reveal))
	require.NoError(t, legacy.writeJobRecord(ctx, job, voteRecordSuffix, vote))
	require.NoError(t, client.RememberBonded(ctx, job.Hex(), bonded))
	reveals, err := client.PendingReveals(ctx)
	require.NoError(t, err)
	require.Equal(t, []marketplace.PendingResult{{JobID: job.Hex(), Digest: reveal.Digest, Salt: reveal.Salt}}, reveals)
	votes, err := client.PendingVotes(ctx)
	require.NoError(t, err)
	require.Equal(t, []marketplace.VoteRecord{{JobID: job.Hex(), Round: vote.Round, Digest: vote.Digest}}, votes)
	jobs, err := client.BondedJobs(ctx)
	require.NoError(t, err)
	require.Equal(t, map[string]json.RawMessage{job.Hex(): bonded}, jobs)

	const brokenRecord = "{"
	require.NoError(t, legacy.writeSignerJournal(ctx, func(journal signerJournal) error {
		for _, suffix := range []string{revealRecordSuffix, voteRecordSuffix, bondedRecordSuffix} {
			if err := os.WriteFile(journal.recordPath(job, suffix), []byte(brokenRecord), 0600); err != nil {
				return err
			}
		}
		return nil
	}))
	reveals, err = client.PendingReveals(ctx)
	require.EqualError(t, err, invalidRevealRecord)
	require.Nil(t, reveals)
	votes, err = client.PendingVotes(ctx)
	require.EqualError(t, err, invalidVoteRecord)
	require.Nil(t, votes)
	jobs, err = client.BondedJobs(ctx)
	require.EqualError(t, err, invalidBondedRecord)
	require.Nil(t, jobs)

	require.NoError(t, legacy.bonded(ctx))
	turnout, err := client.Turnout(ctx)
	require.NoError(t, err)
	require.Empty(t, turnout)
	cursor, err := legacy.journalPath(legacy.jury.Hex() + ".turnout")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(cursor, []byte(brokenRecord), 0600))
	turnout, err = client.Turnout(ctx)
	require.EqualError(t, err, cursorUnavailableError)
	require.Nil(t, turnout)
	require.Empty(t, node.Methods())
}

func TestMarketplaceViewAdaptersRejectBadDutyCaseWithoutReplacingTheCursor(t *testing.T) {
	node, url := fakeChain(t)
	legacy, _ := fakeWallet(t, node, url, "VIEW_DUTY")
	client := &runtimeClient{Client: legacy}
	ctx := t.Context()
	good := common.HexToHash("0xa601").Hex()
	before := marketplace.DutyProgress{Next: 69, Cases: []string{good}}
	require.NoError(t, client.SaveDutyState(ctx, before))

	after := marketplace.DutyProgress{Next: 87, Cases: []string{common.HexToHash("0xa602").Hex(), "bad token"}}
	require.EqualError(t, client.SaveDutyState(ctx, after), invalidJobIDError)
	preserved, err := client.DutyState(ctx)
	require.NoError(t, err)
	require.Equal(t, before, preserved)
	require.Empty(t, node.Methods())
}

type marketplaceVoteLogQuery struct {
	Address   []common.Address
	Topics    [][]common.Hash
	FromBlock string
	ToBlock   string
}

type marketplaceVoteLogRPC struct {
	calls chan marketplaceVoteLogQuery
	log   types.Log
}

func (fixture *marketplaceVoteLogRPC) GetLogs(_ context.Context, query marketplaceVoteLogQuery) []types.Log {
	fixture.calls <- query
	return []types.Log{fixture.log}
}

func TestMarketplaceRevealedVoteTokenSelectsTheJobAndBlockRange(t *testing.T) {
	job := common.HexToHash("0xa701")
	juror := common.HexToAddress("0xa702")
	jury := common.HexToAddress("0xa703")
	tag := crypto.Keccak256Hash([]byte("VoteRevealed(bytes32,uint8,address,bytes32)"))
	digest := common.HexToHash("0xa704")
	const (
		round = 2
		first = 37
		last  = 41
	)
	fixture := &marketplaceVoteLogRPC{calls: make(chan marketplaceVoteLogQuery, 2), log: types.Log{
		Address: jury, Topics: []common.Hash{tag, job, common.BigToHash(big.NewInt(round)), common.BytesToHash(juror.Bytes())},
		Data: digest.Bytes(), BlockNumber: first, BlockHash: common.HexToHash("0xa705"), TxHash: common.HexToHash("0xa706"),
	}}
	server := rpc.NewServer()
	require.NoError(t, server.RegisterName("eth", fixture))
	t.Cleanup(server.Stop)
	raw := rpc.DialInProc(server)
	t.Cleanup(raw.Close)
	client := &runtimeClient{Client: &Client{rpc: ethclient.NewClient(raw), jury: jury,
		vault: bindings.NewStake(), court: bindings.NewJury()}}
	got, err := client.RevealedVotes(t.Context(), job.Hex(), first, last)
	require.NoError(t, err)
	require.Equal(t, map[uint8]map[string][32]byte{round: {juror.Hex(): digest}}, got)
	require.Len(t, fixture.calls, 1)
	require.Equal(t, marketplaceVoteLogQuery{Address: []common.Address{jury},
		Topics: [][]common.Hash{{tag}, {job}}, FromBlock: "0x25", ToBlock: "0x29"}, <-fixture.calls)
}
