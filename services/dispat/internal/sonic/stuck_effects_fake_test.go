//go:build !tinygo && !windows

package sonic

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

const (
	stuckReviewDepositTokens = 5
	stuckReviewBondTokens    = 2
	stuckReviewJobReward     = 10
	stuckReviewBudget        = 20
	stuckReviewClockOffset   = 3 * time.Hour
	stuckReviewExpiredBy     = time.Hour
	stuckReviewMiners        = 2
	stuckReviewAttempt       = 1
	stuckReviewExpireMethod  = "market.expire"
	stuckReviewRefundMethod  = "escrow.refund"
	stuckReviewPrunedRPCEnv  = "STUCK_RPC_PRUNED"
	stuckReviewByHashRPC     = "eth_getTransactionByHash"
	stuckReviewReceiptRPC    = "eth_getTransactionReceipt"
	stuckReviewDepositMethod = "stake.deposit"
	stuckReviewBondMethod    = "stake.setJurorBond"
)

func TestStuckEffectsJoblessDepositAnswersWithinRetentionThenAllowsRepeat(t *testing.T) {
	for name, expired := range map[string]bool{"retained": false, "expired": true} {
		t.Run(name, func(t *testing.T) {
			s := newStuckSigner(t)
			s.node.CheckNonces()
			c := s.machine(stuckFaultyEnv, sonictest.Wei(stuckReviewBondTokens))
			ctx := t.Context()
			amount := sonictest.Wei(stuckReviewDepositTokens)
			s.faults.Fail(sendRawMethod, 0)
			original, err := c.DepositStake(ctx, amount)
			require.ErrorContains(t, err, "unresolved")
			originalTx := readTransaction(t, pendingFile(t, c))
			_, err = s.node.Submit(originalTx)
			require.NoError(t, err)
			_, err = c.SetJurorBond(ctx, sonictest.Wei(stuckReviewBondTokens))
			require.NoError(t, err)
			settledPath := pendingFile(t, c) + settledRecordMarker + original
			require.FileExists(t, settledPath)
			firstStake := s.node.Stake(s.address).Free.ToInt().String()

			if expired {
				aged := time.Now().Add(-(settledRecordRetentionHours + 1) * time.Hour)
				require.NoError(t, os.Chtimes(settledPath, aged, aged))
			} else {
				answered, err := c.DepositStake(ctx, amount)
				require.NoError(t, err)
				require.Equal(t, original, answered)
				require.Equal(t, firstStake, s.node.Stake(s.address).Free.ToInt().String())
				require.Equal(t, []string{stuckReviewDepositMethod, stuckReviewBondMethod}, s.node.Methods())
			}

			repeat, err := c.DepositStake(ctx, amount)
			require.NoError(t, err)
			require.NotEqual(t, original, repeat)
			require.Equal(t, []string{stuckReviewDepositMethod, stuckReviewBondMethod, stuckReviewDepositMethod}, s.node.Methods())
			require.Equal(t, sonictest.Wei(2*stuckReviewDepositTokens-stuckReviewBondTokens), s.node.Stake(s.address).Free.ToInt())
			require.NoFileExists(t, settledPath)
		})
	}
}

func TestStuckEffectsHiddenExpiryCanWinWithoutDuplicatingRefund(t *testing.T) {
	s := newStuckSigner(t)
	s.node.CheckNonces()
	c := s.machine(stuckFaultyEnv, sonictest.Wei(stuckReviewBondTokens))
	reward := sonictest.Wei(stuckReviewJobReward)
	spec := pinnedSpec(reward, stuckReviewMiners, stuckReviewMiners, 0, stuckReviewAttempt)
	spec.ExpiresAt = uint64(time.Now().Add(-stuckReviewExpiredBy).Unix())
	ctx := WithBudget(t.Context(), common.Hash(spec.Run).Hex(), sonictest.Wei(stuckReviewBudget))
	s.node.SetClockBehind(uint64(stuckReviewClockOffset / time.Second))
	opened, _, err := c.OpenJob(ctx, spec)
	require.NoError(t, err)
	id := common.HexToHash(opened)
	s.node.SetClockBehind(0)

	s.faults.Fail(sendRawMethod, 0)
	expiry, err := c.Expire(ctx, id)
	require.ErrorContains(t, err, "unresolved")
	old := readTransaction(t, pendingFile(t, c))
	require.Equal(t, expiry, old.Hash().Hex())
	broadcasts := s.faults.Calls(sendRawMethod)

	hash, err := c.Refund(ctx, opened)
	require.ErrorIs(t, err, ErrRejectedEstimate)
	require.Empty(t, hash)
	require.Equal(t, broadcasts, s.faults.Calls(sendRawMethod))
	require.Equal(t, old.Hash(), readTransaction(t, pendingFile(t, c)).Hash())
	require.EqualValues(t, sonictest.StatusOpen, s.node.Job(id).Status)
	require.Zero(t, s.node.Stake(s.address).EscrowCredits.ToInt().Sign())

	mined, err := s.node.Submit(old)
	require.NoError(t, err)
	require.Equal(t, old.Hash(), mined)
	require.EqualValues(t, sonictest.StatusExpired, s.node.Job(id).Status)
	refund, err := c.Refund(ctx, opened)
	require.NoError(t, err)
	require.NotEmpty(t, refund)
	require.Equal(t, reward, s.node.Stake(s.address).EscrowCredits.ToInt())
	require.Zero(t, s.node.Job(id).Balance.Sign())

	hash, err = c.Refund(ctx, opened)
	require.ErrorIs(t, err, ErrRejectedEstimate)
	require.Empty(t, hash)
	require.Equal(t, reward, s.node.Stake(s.address).EscrowCredits.ToInt())
	require.Equal(t, []string{"market.openJob", stuckReviewExpireMethod, stuckReviewRefundMethod}, s.node.Methods())
}

// The endpoint still reports the used nonce and the applied stake, but returns no receipt or indexed transaction.
func TestStuckEffectsPrunedTransactionIndexDoesNotTriggerBlindDeposit(t *testing.T) {
	s := newStuckSigner(t)
	s.node.CheckNonces()
	var pruned atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "unreadable request", http.StatusBadRequest)
			return
		}
		var req struct {
			ID     json.RawMessage
			Method string
		}
		if pruned.Load() && json.Unmarshal(body, &req) == nil &&
			(req.Method == stuckReviewByHashRPC || req.Method == stuckReviewReceiptRPC) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": nil})
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		s.faults.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	t.Setenv(stuckReviewPrunedRPCEnv, server.URL)
	c := s.machine(stuckReviewPrunedRPCEnv, sonictest.Wei(stuckReviewBondTokens))
	ctx := t.Context()
	amount := sonictest.Wei(stuckReviewDepositTokens)
	s.faults.Fail(sendRawMethod, 0)
	original, err := c.DepositStake(ctx, amount)
	require.ErrorContains(t, err, "unresolved")
	old := readTransaction(t, pendingFile(t, c))
	mined, err := s.node.Submit(old)
	require.NoError(t, err)
	require.Equal(t, original, mined.Hex())
	receipt, err := c.rpc.TransactionReceipt(ctx, mined)
	require.NoError(t, err)
	require.Equal(t, mined, receipt.TxHash)

	broadcasts := s.faults.Calls(sendRawMethod)
	pruned.Store(true)
	hash, err := c.DepositStake(ctx, amount)
	require.ErrorIs(t, err, ErrTransactionDropped)
	require.Empty(t, hash)
	require.Equal(t, broadcasts, s.faults.Calls(sendRawMethod))
	require.Equal(t, []string{stuckReviewDepositMethod}, s.node.Methods())
	require.Equal(t, amount, s.node.Stake(s.address).Free.ToInt())
	require.Empty(t, journal(t, c))
}
