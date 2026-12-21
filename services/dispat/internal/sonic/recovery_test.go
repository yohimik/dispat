//go:build !tinygo && !windows

package sonic

import (
	"context"
	"encoding/json"
	"math/big"
	"os"
	"path/filepath"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
)

func pendingFile(t *testing.T, client *Client) string {
	t.Helper()
	address, err := client.wallet("")
	require.NoError(t, err)
	path, err := client.journalPath(address.Hex() + ".pending")
	require.NoError(t, err)
	return path
}

func TestAmbiguousPaymentChecksMempoolBeforeRebroadcast(t *testing.T) {
	for _, tc := range []struct {
		name    string
		dropped bool
		sends   int32
	}{
		{"still pending", false, 1},
		{"dropped", true, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, node := setupClient(t)
			path := pendingFile(t, c)
			ctx := WithBudget(t.Context(), "run", big.NewInt(32))
			pay := func() (string, error) { return c.Fund(ctx, jobHash.Hex(), big.NewInt(32)) }
			node.ambiguous.Store(true)
			hash, err := pay()
			require.ErrorContains(t, err, "unresolved")
			original, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, hash, crypto.Keccak256Hash(original).Hex())
			// A missing receipt with an unavailable mempool is inconclusive.
			node.missingReceipt.Store(true)
			node.reject.Store("eth_getTransactionByHash")
			again, err := pay()
			require.ErrorContains(t, err, "unresolved")
			require.Equal(t, hash, again)
			require.Equal(t, int32(1), node.submissions.Load())
			// A retry can only wait for or resend the original bytes and nonce.
			node.reject.Store("")
			node.dropped.Store(tc.dropped)
			node.missingReceipt.Store(true)
			again, err = pay()
			require.NoError(t, err)
			require.Equal(t, hash, again)
			require.Equal(t, tc.sends, node.submissions.Load())
			raw, err := node.lastTx.Load().MarshalBinary()
			require.NoError(t, err)
			require.Equal(t, original, raw)
			require.NoFileExists(t, path)
			_, err = pay()
			require.ErrorContains(t, err, "run budget")
			require.Equal(t, tc.sends, node.submissions.Load())
		})
	}
}

func TestCancelledReceiptWaitPreservesSignedIntent(t *testing.T) {
	c, node := setupClient(t)
	node.ambiguous.Store(true)
	original, err := c.Cancel(t.Context(), jobHash)
	require.ErrorContains(t, err, "unresolved")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	path := pendingFile(t, c)
	hash, err := c.waitReceipt(ctx, path, common.HexToHash(original))
	require.ErrorContains(t, err, "unresolved")
	require.Equal(t, original, hash)
	require.FileExists(t, path)
	_, err = c.Cancel(ctx, jobHash)
	require.ErrorIs(t, err, context.Canceled)
	hash, err = c.Cancel(t.Context(), jobHash)
	require.NoError(t, err)
	require.Equal(t, original, hash)
	require.NoFileExists(t, path)
	require.Equal(t, int32(1), node.submissions.Load())
}

func TestRefundRequiresMinedSuccessfulExpiry(t *testing.T) {
	c, node := setupClient(t)
	ctx := t.Context()
	node.ambiguous.Store(true)
	expiry, err := c.Expire(ctx, jobHash)
	require.ErrorContains(t, err, "unresolved")
	node.missingReceipt.Store(true)
	hash, err := c.Refund(ctx, jobHash.Hex())
	require.ErrorContains(t, err, "unresolved")
	require.Equal(t, expiry, hash)
	node.failed.Store(true)
	hash, err = c.Refund(ctx, jobHash.Hex())
	require.ErrorContains(t, err, "reverted")
	require.Equal(t, expiry, hash)
	require.NoFileExists(t, pendingFile(t, c))
	require.Equal(t, int32(1), node.submissions.Load())
}

func TestPendingJournalBindsSignerAndRejectsUnreadableState(t *testing.T) {
	c, node := setupClient(t)
	path := pendingFile(t, c)
	node.ambiguous.Store(true)
	_, err := c.Cancel(t.Context(), jobHash)
	require.ErrorContains(t, err, "unresolved")
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	t.Setenv(c.cfg.SignerEnv, common.Bytes2Hex(crypto.FromECDSA(key)))
	path = pendingFile(t, c)
	require.NoError(t, os.WriteFile(path, raw, 0600))
	_, err = c.Cancel(t.Context(), jobHash)
	require.ErrorContains(t, err, "invalid signed transaction")
	require.NoError(t, os.Remove(path))
	require.NoError(t, os.Mkdir(path, 0700))
	_, err = c.Cancel(t.Context(), jobHash)
	require.Error(t, err)
	require.NoError(t, os.Remove(path+".lock"))
	require.NoError(t, os.Mkdir(path+".lock", 0700))
	_, err = c.Cancel(t.Context(), jobHash)
	require.Error(t, err)
	t.Setenv(c.cfg.SignerEnv, "")
	_, err = c.Cancel(t.Context(), jobHash)
	require.ErrorContains(t, err, "signer")
	require.Equal(t, int32(1), node.submissions.Load())
}

func TestBudgetRetryAndCorruptionDoNotAuthorizeNewSpend(t *testing.T) {
	c, node := setupClient(t)
	ctx := WithBudget(t.Context(), "run", big.NewInt(32))
	path := pendingFile(t, c)
	charge := expenditure{Gas: big.NewInt(500000), Reward: big.NewInt(32), LastTransaction: jobHash}
	require.NoError(t, c.reserve(ctx, path, charge))
	require.NoError(t, c.reserve(ctx, path, charge))
	files, err := filepath.Glob(path + ".*.budget")
	require.NoError(t, err)
	require.Len(t, files, 1)
	data, err := os.ReadFile(files[0])
	require.NoError(t, err)
	var spent expenditure
	require.NoError(t, json.Unmarshal(data, &spent))
	require.Equal(t, charge, spent)
	for _, invalid := range []string{"broken", "{}", `{"Gas":0,"Reward":-1}`, `{"Gas":-1,"Reward":0}`} {
		require.NoError(t, os.WriteFile(files[0], []byte(invalid), 0600))
		_, err = c.Fund(ctx, jobHash.Hex(), big.NewInt(1))
		require.ErrorContains(t, err, "spending journal is invalid")
	}
	require.NoError(t, os.Remove(files[0]))
	require.NoError(t, os.Mkdir(files[0], 0700))
	_, err = c.Fund(ctx, jobHash.Hex(), big.NewInt(1))
	require.Error(t, err)
	require.Zero(t, node.submissions.Load())
}

func TestDiscoveryRejectsInvalidEventsAndUnreadableCheckpoints(t *testing.T) {
	c, node := setupClient(t)
	ctx := t.Context()
	path, err := c.journalPath(c.market.Hex() + ".events")
	require.NoError(t, err)
	node.removedEvent.Store(true)
	_, err = c.Jobs(ctx)
	require.ErrorContains(t, err, "cursor")
	require.NoFileExists(t, path)
	node.unknownJob.Store(true)
	_, err = c.Job(ctx, jobHash.Hex())
	require.ErrorContains(t, err, "unknown job")
	_, start, err := c.loadCursor(ctx, path, initialRangeBlocks+10)
	require.NoError(t, err)
	require.Equal(t, uint64(11), start)
	require.NoError(t, os.WriteFile(path, []byte(`{"Height":1}`), 0600))
	node.reject.Store("eth_getBlockByNumber")
	_, _, err = c.loadCursor(ctx, path, 512)
	require.ErrorContains(t, err, "cursor")
	_, _, err = c.loadCursor(ctx, c.cfg.JournalDir, 512)
	require.Error(t, err)
	cfg := c.cfg
	cfg.Marketplace = "invalid"
	_, err = NewClient(ctx, cfg)
	require.ErrorContains(t, err, "address")
}

// TestAMinedEarlierTransactionIsSetAsideForItsRetry: a process killed after
// it broadcast one operation's transaction leaves it journaled, and that
// operation may never be retried: a juror restarted after its commit goes on
// to reveal. Once the chain mined the journaled transaction, the next
// operation sets it aside and goes on, and a retry of the earlier operation
// still answers with its hash instead of sending it again. One the chain may
// still mine blocks every other operation.
func TestAMinedEarlierTransactionIsSetAsideForItsRetry(t *testing.T) {
	for _, tc := range []struct {
		name    string
		isMined bool
	}{
		{name: "mined", isMined: true},
		{name: "not yet mined"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, node := setupClient(t)
			path := pendingFile(t, c)
			node.ambiguous.Store(true)
			committed, err := c.Cancel(t.Context(), jobHash)
			require.ErrorContains(t, err, "unresolved")
			require.FileExists(t, path)
			node.missingReceipt.Store(!tc.isMined)
			revealed, err := c.Expire(t.Context(), jobHash)
			if !tc.isMined {
				require.ErrorContains(t, err, pendingTransactionError)
				require.Equal(t, committed, revealed)
				require.FileExists(t, path)
				require.Equal(t, int32(1), node.submissions.Load(), "no transaction of another nonce")
				return
			}
			require.NoError(t, err)
			require.NotEqual(t, committed, revealed)
			require.NoFileExists(t, path)
			require.Equal(t, int32(2), node.submissions.Load())
			again, err := c.Cancel(t.Context(), jobHash)
			require.NoError(t, err)
			require.Equal(t, committed, again, "the earlier operation's retry answers with its mined transaction")
			require.Equal(t, int32(2), node.submissions.Load(), "and sends nothing again")
			records, err := settledRecords(path)
			require.NoError(t, err)
			require.Empty(t, records)
		})
	}
}
