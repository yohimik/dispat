//go:build !tinygo && !windows

package sonic_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

// TestLocalEVMTheVoteCommitmentIsTheJurysOwn is review C-F3 against the compiled DispatJury: the commitment the
// client computes, and signs without asking the endpoint, equals the jury's voteCommitment for a table of votes.
func TestLocalEVMTheVoteCommitmentIsTheJurysOwn(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	chain := newBondedChain(t, ctx)
	client, _ := chain.wallet()
	market := common.HexToAddress(chain.conf.Marketplace)
	jobs, court := bindings.NewMarketplace(), bindings.NewJury()
	raw, err := chain.rpc.CallContract(ctx, ethereum.CallMsg{To: &market, Data: jobs.PackJury()}, nil)
	require.NoError(t, err)
	jury, err := jobs.UnpackJury(raw)
	require.NoError(t, err)
	ones := common.HexToHash("0x" + strings.Repeat("ff", common.HashLength))
	for _, vote := range []struct {
		id, digest, salt common.Hash
		round            uint8
		juror            common.Address
	}{
		{common.HexToHash("0x01"), common.HexToHash("0x900d"), common.HexToHash("0x5a17"), 0, common.HexToAddress("0x0a")},
		{common.HexToHash("0x0b0e"), sonic.NoInputs, common.HexToHash("0x01"), 1, common.HexToAddress("0xffffffffffffffffffffffffffffffffffffffff")},
		{ones, ones, ones, 255, common.HexToAddress("0x8000000000000000000000000000000000000001")},
	} {
		raw, err := chain.rpc.CallContract(ctx, ethereum.CallMsg{To: &jury, Data: court.PackVoteCommitment(vote.id, vote.round, vote.juror, vote.digest, vote.salt)}, nil)
		require.NoError(t, err)
		want, err := court.UnpackVoteCommitment(raw)
		require.NoError(t, err)
		got, err := sonic.VoteCommitment(ctx, client, vote.id, vote.round, vote.juror, vote.digest, vote.salt)
		require.NoError(t, err)
		require.Equal(t, want, got, "round %d juror %s", vote.round, vote.juror)
	}
}
