//go:build !tinygo && !windows

package sonic

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

const (
	stuckForkRPCEnv       = "STUCK_RPC_TIP_FORK"
	stuckForkWalletTokens = 100
	stuckForkStakeTokens  = 2
	stuckForkGasTokens    = 1
)

// Two local fake nodes model an endpoint switching to a branch without the observed deposit.
func TestStuckFollowupObservedReceiptCanDisappearAfterJournalClears(t *testing.T) {
	s := newStuckSigner(t)
	replacementBranch := sonictest.New()
	replacementBranch.Fund(s.address, sonictest.Wei(stuckForkWalletTokens))
	oldHandler, err := s.node.Handler()
	require.NoError(t, err)
	replacementHandler, err := replacementBranch.Handler()
	require.NoError(t, err)
	var canonicalReplaced atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if canonicalReplaced.Load() {
			replacementHandler.ServeHTTP(w, r)
			return
		}
		oldHandler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	t.Setenv(stuckForkRPCEnv, server.URL)
	c := s.machine(stuckForkRPCEnv, sonictest.Wei(stuckForkGasTokens))
	ctx := t.Context()
	stake := sonictest.Wei(stuckForkStakeTokens)

	deposit, err := c.DepositStake(ctx, stake)
	require.NoError(t, err)
	require.Empty(t, journal(t, c))
	receipt, err := c.rpc.TransactionReceipt(ctx, common.HexToHash(deposit))
	require.NoError(t, err)
	require.Equal(t, deposit, receipt.TxHash.Hex())
	require.Equal(t, stake, s.node.Stake(s.address).Free.ToInt())

	canonicalReplaced.Store(true)
	_, err = c.rpc.TransactionReceipt(ctx, common.HexToHash(deposit))
	require.ErrorIs(t, err, ethereum.NotFound)
	require.Empty(t, journal(t, c))
	require.Empty(t, replacementBranch.Methods())
	require.Zero(t, replacementBranch.Stake(s.address).Free.ToInt().Sign())

	replayed, err := c.DepositStake(ctx, stake)
	require.NoError(t, err)
	require.Equal(t, deposit, replayed)
	require.Equal(t, []string{"stake.deposit"}, replacementBranch.Methods())
	require.Equal(t, stake, replacementBranch.Stake(s.address).Free.ToInt())
}
