//go:build !tinygo && !windows

package sonic

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// otherJob is a job other than jobHash: an operation on it leaves the settled records of jobHash in place.
var otherJob = common.HexToHash("0x0dd")

func pendingFile(t *testing.T, client *Client) string {
	t.Helper()
	address, err := client.wallet("")
	require.NoError(t, err)
	path, err := client.journalPath(address.Hex() + ".pending")
	require.NoError(t, err)
	return path
}

func mustSigner(t *testing.T, c *Client) *ecdsa.PrivateKey {
	t.Helper()
	key, err := c.signer()
	require.NoError(t, err)
	return key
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
	record, err := c.loadPending(path, crypto.PubkeyToAddress(mustSigner(t, c).PublicKey))
	require.NoError(t, err)
	outcome := c.awaitPending(ctx, record, payment{c.market, c.jobs.PackCancel(jobHash), new(big.Int)}, nil)
	require.ErrorContains(t, outcome.err, "unresolved")
	require.Equal(t, original, outcome.hash)
	require.FileExists(t, path)
	_, err = c.Cancel(ctx, jobHash)
	require.ErrorIs(t, err, context.Canceled)
	hash, err := c.Cancel(t.Context(), jobHash)
	require.NoError(t, err)
	require.Equal(t, original, hash)
	require.NoFileExists(t, path)
	require.Equal(t, int32(1), node.submissions.Load())
}

// TestARefundWaitsBehindAnUnminedExpiry: a refund is refused while the expiry it needs may still be mined, with no
// hash of its own and the expiry's named in the error; once the expiry is seen reverted it is dropped with a warning
// and the refund is signed, for the chain to judge.
func TestARefundWaitsBehindAnUnminedExpiry(t *testing.T) {
	c, node := setupClient(t)
	ctx := t.Context()
	node.ambiguous.Store(true)
	expiry, err := c.Expire(ctx, jobHash)
	require.ErrorContains(t, err, "unresolved")
	node.missingReceipt.Store(true)
	hash, err := c.Refund(ctx, jobHash.Hex())
	require.ErrorIs(t, err, ErrPendingTransaction)
	require.ErrorContains(t, err, expiry)
	require.Empty(t, hash, "nothing was signed for the refund")
	node.failed.Store(true)
	log := logTo(c)
	hash, err = c.Refund(ctx, jobHash.Hex())
	require.ErrorContains(t, err, "reverted")
	require.NotEqual(t, expiry, hash)
	require.Contains(t, log.String(), earlierTransactionRevertedMessage)
	require.NoFileExists(t, pendingFile(t, c))
	require.Equal(t, int32(2), node.submissions.Load())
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
	require.NoError(t, c.reserve(ctx, path, charge, nil))
	require.NoError(t, c.reserve(ctx, path, charge, nil))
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

// settledHashes lists the transaction hashes of the signer's settled records.
func settledHashes(t *testing.T, c *Client) []string {
	t.Helper()
	records, err := c.collectSettled(pendingFile(t, c))
	require.NoError(t, err)
	hashes := make([]string, 0, len(records))
	for _, record := range records {
		hashes = append(hashes, strings.TrimPrefix(filepath.Base(record.path), filepath.Base(pendingFile(t, c))+settledRecordMarker))
	}
	return hashes
}

// logTo sends the client's log to a buffer the test reads.
func logTo(c *Client) *bytes.Buffer {
	var log bytes.Buffer
	c.cfg.Log = zerolog.New(&log)
	return &log
}

// leaveUnread signs an operation whose response is lost, so its mined transaction stays journaled as pending.
func leaveUnread(t *testing.T, node *sonicNode, operation func() (string, error)) string {
	t.Helper()
	node.ambiguous.Store(true)
	hash, err := operation()
	require.ErrorContains(t, err, "unresolved")
	return hash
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
			cancelled := leaveUnread(t, node, func() (string, error) { return c.Cancel(t.Context(), jobHash) })
			require.FileExists(t, path)
			node.missingReceipt.Store(!tc.isMined)
			expired, err := c.Expire(t.Context(), otherJob)
			if !tc.isMined {
				require.ErrorIs(t, err, ErrPendingTransaction)
				require.ErrorContains(t, err, cancelled, "the error names the earlier transaction")
				require.Empty(t, expired, "and no hash answers an operation that signed nothing")
				require.FileExists(t, path)
				require.Equal(t, int32(1), node.submissions.Load(), "no transaction of another nonce")
				return
			}
			require.NoError(t, err)
			require.NotEqual(t, cancelled, expired)
			require.NoFileExists(t, path)
			require.Equal(t, int32(2), node.submissions.Load())
			log := logTo(c)
			again, err := c.Cancel(t.Context(), jobHash)
			require.NoError(t, err)
			require.Equal(t, cancelled, again, "the earlier operation's retry answers with its mined transaction")
			require.Equal(t, int32(2), node.submissions.Load(), "and sends nothing again")
			require.Contains(t, log.String(), settledAnswerMessage)
			require.Empty(t, settledHashes(t, c))
		})
	}
}

// TestASettledRecordAnswersOnlyWithinItsRetention: an identical operation
// within the retention is answered by the earlier transaction, and logged so;
// past it, the record is gone and the operation is sent.
func TestASettledRecordAnswersOnlyWithinItsRetention(t *testing.T) {
	c, node := setupClient(t)
	cancelled := leaveUnread(t, node, func() (string, error) { return c.Cancel(t.Context(), jobHash) })
	_, err := c.Expire(t.Context(), otherJob)
	require.NoError(t, err)
	require.Equal(t, []string{cancelled}, settledHashes(t, c))
	record := pendingFile(t, c) + settledRecordMarker + cancelled
	old := time.Now().Add(-(settledRecordRetentionHours + 1) * time.Hour)
	require.NoError(t, os.Chtimes(record, old, old))
	log := logTo(c)
	again, err := c.Cancel(t.Context(), jobHash)
	require.NoError(t, err)
	require.NotEqual(t, cancelled, again, "past the retention the identical operation is a new one")
	require.Equal(t, int32(3), node.submissions.Load())
	require.NoFileExists(t, record)
	require.Contains(t, log.String(), settledRecordExpiredMessage)
}

// TestFullSettledRecordsDropTheOldest: at the cap the oldest record is
// dropped with a warning and the next incident still proceeds.
func TestFullSettledRecordsDropTheOldest(t *testing.T) {
	c, node := setupClient(t)
	var hashes []string
	for i := range maximumSettledRecordCount {
		job := common.BigToHash(big.NewInt(int64(i + 1)))
		hashes = append(hashes, leaveUnread(t, node, func() (string, error) { return c.Cancel(t.Context(), job) }))
		_, err := c.Expire(t.Context(), otherJob)
		require.NoError(t, err)
		modified := time.Now().Add(time.Duration(i-maximumSettledRecordCount) * time.Minute)
		require.NoError(t, os.Chtimes(pendingFile(t, c)+settledRecordMarker+hashes[i], modified, modified))
	}
	require.Len(t, settledHashes(t, c), maximumSettledRecordCount)
	log := logTo(c)
	leaveUnread(t, node, func() (string, error) { return c.Cancel(t.Context(), jobHash) })
	_, err := c.Expire(t.Context(), otherJob)
	require.NoError(t, err, "a full set of records does not block the signer")
	remaining := settledHashes(t, c)
	require.Len(t, remaining, maximumSettledRecordCount)
	require.NotContains(t, remaining, hashes[0], "the oldest is dropped")
	require.Contains(t, log.String(), settledRecordEvictedMessage)
	require.Contains(t, log.String(), hashes[0])
}

// TestARevertedEarlierTransactionIsNotKept: a reverted transaction protects
// nothing, so it is dropped with a warning, the next operation proceeds, and
// a retry of the reverted operation is sent anew.
func TestARevertedEarlierTransactionIsNotKept(t *testing.T) {
	c, node := setupClient(t)
	cancelled := leaveUnread(t, node, func() (string, error) { return c.Cancel(t.Context(), jobHash) })
	node.failed.Store(true)
	log := logTo(c)
	_, err := c.Expire(t.Context(), jobHash)
	require.ErrorContains(t, err, "reverted", "the fake reverts every transaction while failing")
	require.Contains(t, log.String(), earlierTransactionRevertedMessage)
	require.Contains(t, log.String(), cancelled)
	require.Empty(t, settledHashes(t, c))
	require.NoFileExists(t, pendingFile(t, c))
	node.failed.Store(false)
	again, err := c.Cancel(t.Context(), jobHash)
	require.NoError(t, err)
	require.NotEqual(t, cancelled, again)
	require.Equal(t, int32(3), node.submissions.Load())
}

// TestTheMatchingSettledRecordAnswers: of two settled records, the one of
// the retried operation answers it and the other stays.
func TestTheMatchingSettledRecordAnswers(t *testing.T) {
	c, node := setupClient(t)
	other, third := common.HexToHash("0x9876"), common.HexToHash("0x9877")
	cancelled := leaveUnread(t, node, func() (string, error) { return c.Cancel(t.Context(), jobHash) })
	_, err := c.Cancel(t.Context(), other)
	require.NoError(t, err)
	expired := leaveUnread(t, node, func() (string, error) { return c.Expire(t.Context(), third) })
	_, err = c.Expire(t.Context(), other)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{cancelled, expired}, settledHashes(t, c))
	again, err := c.Expire(t.Context(), third)
	require.NoError(t, err)
	require.Equal(t, expired, again)
	require.Equal(t, []string{cancelled}, settledHashes(t, c))
	require.Equal(t, int32(4), node.submissions.Load())
}

// TestASettledRecordWithoutItsReceiptStaysSettled: where the node no longer
// answers the receipt, the retry is unresolved, the record stays settled and
// nothing is sent or made pending again.
func TestASettledRecordWithoutItsReceiptStaysSettled(t *testing.T) {
	c, node := setupClient(t)
	cancelled := leaveUnread(t, node, func() (string, error) { return c.Cancel(t.Context(), jobHash) })
	_, err := c.Expire(t.Context(), otherJob)
	require.NoError(t, err)
	node.missingReceipt.Store(true)
	again, err := c.Cancel(t.Context(), jobHash)
	require.ErrorContains(t, err, "unresolved")
	require.Equal(t, cancelled, again)
	require.Equal(t, []string{cancelled}, settledHashes(t, c))
	require.NoFileExists(t, pendingFile(t, c))
	require.Equal(t, int32(2), node.submissions.Load())
}

// TestAnUnreadableReceiptKeepsTheEarlierTransactionPending: an RPC error on
// the receipt read refuses the next operation as before and moves nothing.
func TestAnUnreadableReceiptKeepsTheEarlierTransactionPending(t *testing.T) {
	c, node := setupClient(t)
	leaveUnread(t, node, func() (string, error) { return c.Cancel(t.Context(), jobHash) })
	node.reject.Store("eth_getTransactionReceipt")
	log := logTo(c)
	_, err := c.Expire(t.Context(), jobHash)
	require.ErrorContains(t, err, pendingTransactionError)
	require.NotContains(t, log.String(), "RPC secret", "the endpoint's answer to a failed read stays out of the log")
	require.FileExists(t, pendingFile(t, c))
	require.Empty(t, settledHashes(t, c))
	require.Equal(t, int32(1), node.submissions.Load())
}

// TestALaterOperationOnTheJobEndsTheSettledAnswer pins C-F7: claim, release, claim are three intents. Once the
// release on the job is mined, the earlier claim's settled record no longer answers, so the second claim is sent.
func TestALaterOperationOnTheJobEndsTheSettledAnswer(t *testing.T) {
	c, node := setupClient(t)
	ctx := t.Context()
	first := leaveUnread(t, node, func() (string, error) { return c.Claim(ctx, jobHash) })
	log := logTo(c)
	_, err := c.ReleaseClaim(ctx, jobHash)
	require.NoError(t, err)
	require.Empty(t, settledHashes(t, c))
	require.Contains(t, log.String(), forgottenSettledMessage)
	second, err := c.Claim(ctx, jobHash)
	require.NoError(t, err)
	require.NotEqual(t, first, second)
	require.Equal(t, int32(3), node.submissions.Load(), "the second claim is sent")
}
