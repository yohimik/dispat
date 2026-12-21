//go:build !tinygo

package sonic

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi/bind/v2"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"

	"github.com/yohimik/dispat/services/dispat/internal/fsx"
)

const (
	transactionTimeout                = 2 * time.Minute
	gasCapError                       = "Sonic requires a positive gas spending limit sufficient for this transaction"
	invalidAmountError                = "Sonic payment must be a positive uint256 amount in wei"
	uncertainTransactionError         = "Sonic transaction %s is unresolved. Retry the identical operation to reconcile the signed transaction"
	pendingTransactionError           = "a different pending Sonic transaction for this signer must be reconciled first"
	pendingJournalError               = "Sonic journal contains an invalid signed transaction"
	revertedTransactionError          = "Sonic transaction %s reverted"
	earlierTransactionSettledMessage  = "Set aside a mined Sonic transaction of an earlier operation for its retry"
	earlierTransactionRevertedMessage = "An earlier operation's Sonic transaction reverted; nothing is kept for a retry"
	settledRecordEvictedMessage       = "Dropped the oldest settled Sonic transaction: the settled records are full"
	settledRecordExpiredMessage       = "Dropped an expired settled Sonic transaction"
	settledAnswerMessage              = "Operation answered by its earlier mined Sonic transaction; nothing was sent"
	unreadReceiptMessage              = "The receipt of an earlier operation's Sonic transaction could not be read"
	settledRecordWriteErrorFormat     = "Sonic journal cannot set aside the mined transaction %s: %w"
	settledRecordReadErrorFormat      = "Sonic journal cannot read its settled transactions: %w"
	// settledRecordMarker separates the pending journal's name from a settled record's transaction hash.
	settledRecordMarker = ".settled-"
	// settledRecordRetentionHours is how long a settled record answers a retry of its operation, counted from
	// when its transaction was signed: past it, an identical operation is a new one and is sent.
	settledRecordRetentionHours = 24
	// maximumSettledRecordCount bounds the settled records: past it, the oldest is dropped.
	maximumSettledRecordCount = 16
	gasEstimationError        = "Sonic transaction rejected during estimation. Check funding and contract state"
	rejectedEstimateFormat    = "%w: %w"
)

type payment struct {
	to    common.Address
	input []byte
	value *big.Int
}

// ErrRejectedEstimate is a transaction the chain refuses to estimate: the contract state does not allow it yet, so
// nothing was signed or sent.
var ErrRejectedEstimate = errors.New(gasEstimationError)

func (c *Client) Fund(ctx context.Context, id string, amountWei *big.Int) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	if amountWei == nil || amountWei.Sign() <= 0 || amountWei.BitLen() > 256 {
		return "", errors.New(invalidAmountError)
	}
	sent, err := c.send(ctx, payment{c.escrow, c.rewards.PackFund(hash), amountWei})
	if errors.Is(err, ErrRejectedEstimate) {
		if refusal := c.explainRefusedFunding(ctx, hash); refusal != nil {
			return "", refusal
		}
	}
	return sent, err
}

func (c *Client) Withdraw(ctx context.Context, recipient string) (string, error) {
	address, err := c.wallet(recipient)
	if err != nil {
		return "", err
	}
	return c.send(ctx, payment{c.escrow, c.rewards.PackWithdraw(address), new(big.Int)})
}

func (c *Client) Refund(ctx context.Context, id string) (string, error) {
	hash, err := parseHash(id)
	if err != nil {
		return "", err
	}
	return c.send(ctx, payment{c.escrow, c.rewards.PackRefund(hash), new(big.Int)})
}

func (c *Client) send(ctx context.Context, p payment) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, transactionTimeout)
	defer cancel()
	if c.cfg.MaximumGasWei == nil || c.cfg.MaximumGasWei.Sign() <= 0 {
		return "", errors.New(gasCapError)
	}
	key, err := c.signer()
	if err != nil {
		return "", err
	}
	sender := crypto.PubkeyToAddress(key.PublicKey)
	path, err := c.journalPath(sender.Hex() + ".pending")
	if err != nil {
		return "", err
	}
	lock, err := fsx.OpenLockFile(path+".lock", 0600)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	if err = lockJournal(ctx, lock); err != nil {
		return "", err
	}
	settled, err := c.collectSettled(path)
	if err != nil {
		return "", err
	}
	pending, err := os.ReadFile(path)
	if err == nil {
		tx := new(types.Transaction)
		if tx.UnmarshalBinary(pending) != nil || tx.ChainId().Cmp(c.chainID) != 0 {
			return "", errors.New(pendingJournalError)
		}
		owner, err := types.Sender(types.LatestSignerForChainID(c.chainID), tx)
		if err != nil || owner != sender {
			return "", errors.New(pendingJournalError)
		}
		if tx.To() != nil && *tx.To() == p.to && tx.Value().Cmp(p.value) == 0 && bytes.Equal(tx.Data(), p.input) {
			return c.reconcile(ctx, path, tx)
		}
		// An expiry may already be visible in getJob after a lost response.
		// Consume its mined receipt only when this refund targets the same job.
		// Never rebroadcast a different pending operation.
		if !c.refundsExpiry(p, tx) {
			if settled, err = c.setEarlierAside(ctx, path, tx, settled); err != nil {
				return tx.Hash().Hex(), err
			}
		} else {
			receipt, err := c.rpc.TransactionReceipt(ctx, tx.Hash())
			if err != nil {
				return tx.Hash().Hex(), fmt.Errorf(uncertainTransactionError, tx.Hash().Hex())
			}
			if _, err = finishReceipt(path, tx.Hash(), receipt); err != nil {
				return tx.Hash().Hex(), err
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	record, err := findSettled(settled, p)
	if err != nil {
		return "", err
	}
	if record != nil {
		return c.answerFromSettled(ctx, *record)
	}
	opts := bind.NewKeyedTransactor(key, c.chainID)
	opts.Context = ctx
	opts.NoSend = true
	opts.Value = p.value
	contract := c.jobs.Instance(c.rpc, p.to)
	if p.to == c.escrow {
		contract = c.rewards.Instance(c.rpc, p.to)
	}
	tx, err := contract.RawTransact(opts, p.input)
	if err != nil {
		return "", fmt.Errorf(rejectedEstimateFormat, ErrRejectedEstimate, endpointCause(err))
	}
	ceiling := new(big.Int).Mul(tx.GasFeeCap(), new(big.Int).SetUint64(tx.Gas()))
	if ceiling.Cmp(c.cfg.MaximumGasWei) > 0 {
		return "", errors.New(gasCapError)
	}
	if err = c.reserve(ctx, path, expenditure{Gas: ceiling, Reward: tx.Value(), LastTransaction: tx.Hash()}); err != nil {
		return "", err
	}
	raw, err := tx.MarshalBinary()
	if err != nil {
		return "", err
	}
	if err = fsx.WriteFileAtomic(path, raw, 0600); err != nil {
		return "", err
	}
	if err = syncJournal(path); err != nil {
		return "", err
	}
	c.cfg.Log.Info().Str("transaction", tx.Hash().Hex()).Str("gasLimitWei", ceiling.String()).Msg("Submitting signed Sonic transaction")
	return c.broadcast(ctx, path, tx)
}

// settledRecord is a mined transaction of an earlier operation, set aside beside the pending journal.
type settledRecord struct {
	path     string
	modified time.Time
}

// collectSettled lists the settled records, oldest first, after it dropped those past their retention: one read of
// the journal folder for the whole send.
func (c *Client) collectSettled(path string) ([]settledRecord, error) {
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return nil, fmt.Errorf(settledRecordReadErrorFormat, err)
	}
	prefix := filepath.Base(path) + settledRecordMarker
	expiry := time.Now().Add(-settledRecordRetentionHours * time.Hour)
	var records []settledRecord
	for _, entry := range entries {
		hash, isRecord := strings.CutPrefix(entry.Name(), prefix)
		if !isRecord || !entry.Type().IsRegular() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, fmt.Errorf(settledRecordReadErrorFormat, err)
		}
		record := settledRecord{path: filepath.Join(filepath.Dir(path), entry.Name()), modified: info.ModTime()}
		if record.modified.Before(expiry) {
			if err := removeJournal(record.path); err != nil {
				return nil, fmt.Errorf(settledRecordReadErrorFormat, err)
			}
			c.cfg.Log.Debug().Str("transaction", hash).Msg(settledRecordExpiredMessage)
			continue
		}
		records = append(records, record)
	}
	slices.SortFunc(records, func(a, b settledRecord) int { return a.modified.Compare(b.modified) })
	return records, nil
}

// setEarlierAside moves the journaled transaction of another operation out of the way once the chain mined it: a
// process killed after it broadcast that transaction left it journaled, and the operation that owns it may never be
// retried, as a juror restarted after its commit goes on to reveal. A successful one is kept as a settled record,
// so a retry of its own operation within the retention answers with its hash rather than sending it again; a
// reverted one protects nothing and is dropped. One that is not mined may still be, so it blocks every other
// operation, as it always did.
func (c *Client) setEarlierAside(ctx context.Context, path string, tx *types.Transaction, settled []settledRecord) ([]settledRecord, error) {
	hash := tx.Hash()
	receipt, err := c.rpc.TransactionReceipt(ctx, hash)
	if err != nil {
		c.cfg.Log.Debug().Err(err).Str("transaction", hash.Hex()).Msg(unreadReceiptMessage)
		return settled, errors.New(pendingTransactionError)
	}
	if !isMinedReceipt(hash, receipt) {
		return settled, errors.New(pendingTransactionError)
	}
	if receipt.Status != types.ReceiptStatusSuccessful {
		if err := removeJournal(path); err != nil {
			return settled, fmt.Errorf(settledRecordWriteErrorFormat, hash.Hex(), err)
		}
		c.cfg.Log.Warn().Str("transaction", hash.Hex()).Msg(earlierTransactionRevertedMessage)
		return settled, nil
	}
	if len(settled) >= maximumSettledRecordCount {
		oldest := settled[0]
		if err := removeJournal(oldest.path); err != nil {
			return settled, fmt.Errorf(settledRecordWriteErrorFormat, hash.Hex(), err)
		}
		c.cfg.Log.Warn().Str("transaction", strings.TrimPrefix(filepath.Base(oldest.path), filepath.Base(path)+settledRecordMarker)).
			Msg(settledRecordEvictedMessage)
		settled = settled[1:]
	}
	record := settledRecord{path: path + settledRecordMarker + hash.Hex()}
	if info, err := os.Stat(path); err == nil {
		record.modified = info.ModTime()
	}
	if err := os.Rename(path, record.path); err != nil {
		return settled, fmt.Errorf(settledRecordWriteErrorFormat, hash.Hex(), err)
	}
	if err := syncJournal(path); err != nil {
		return settled, fmt.Errorf(settledRecordWriteErrorFormat, hash.Hex(), err)
	}
	c.cfg.Log.Info().Str("transaction", hash.Hex()).Msg(earlierTransactionSettledMessage)
	return append(settled, record), nil
}

// findSettled finds the settled record of this very operation, if there is one.
func findSettled(settled []settledRecord, p payment) (*settledRecord, error) {
	for i := range settled {
		raw, err := os.ReadFile(settled[i].path)
		if err != nil {
			return nil, fmt.Errorf(settledRecordReadErrorFormat, err)
		}
		tx := new(types.Transaction)
		if tx.UnmarshalBinary(raw) != nil {
			return nil, errors.New(pendingJournalError)
		}
		if tx.To() != nil && *tx.To() == p.to && tx.Value().Cmp(p.value) == 0 && bytes.Equal(tx.Data(), p.input) {
			return &settled[i], nil
		}
	}
	return nil, nil
}

// answerFromSettled reconciles a settled record in place: with its receipt the operation is answered by the earlier
// transaction and the record is consumed, so the next identical operation is sent; without one the record stays
// settled. Its nonce is spent, so it is never broadcast again.
func (c *Client) answerFromSettled(ctx context.Context, record settledRecord) (string, error) {
	raw, err := os.ReadFile(record.path)
	if err != nil {
		return "", fmt.Errorf(settledRecordReadErrorFormat, err)
	}
	tx := new(types.Transaction)
	if tx.UnmarshalBinary(raw) != nil {
		return "", errors.New(pendingJournalError)
	}
	hash := tx.Hash()
	receipt, err := c.rpc.TransactionReceipt(ctx, hash)
	if err != nil || !isMinedReceipt(hash, receipt) {
		return hash.Hex(), fmt.Errorf(uncertainTransactionError, hash.Hex())
	}
	if err := removeJournal(record.path); err != nil {
		return hash.Hex(), fmt.Errorf(settledRecordReadErrorFormat, err)
	}
	c.cfg.Log.Warn().Str("transaction", hash.Hex()).Msg(settledAnswerMessage)
	if receipt.Status != types.ReceiptStatusSuccessful {
		return hash.Hex(), fmt.Errorf(revertedTransactionError, hash.Hex())
	}
	return hash.Hex(), nil
}

// isMinedReceipt reports whether a receipt shows the transaction mined in a block.
func isMinedReceipt(hash common.Hash, receipt *types.Receipt) bool {
	return receipt != nil && receipt.TxHash == hash && receipt.BlockNumber != nil && receipt.BlockHash != (common.Hash{})
}

// removeJournal removes one journal file durably.
func removeJournal(path string) error {
	if err := os.Remove(path); err != nil {
		return err
	}
	return syncJournal(path)
}

func (c *Client) refundsExpiry(p payment, tx *types.Transaction) bool {
	const methodSelectorSize = 4
	if p.to != c.escrow || tx.To() == nil || *tx.To() != c.market || tx.Value().Sign() != 0 || len(p.input) != methodSelectorSize+common.HashLength {
		return false
	}
	id := common.BytesToHash(p.input[methodSelectorSize:])
	return bytes.Equal(p.input, c.rewards.PackRefund(id)) && bytes.Equal(tx.Data(), c.jobs.PackExpire(id))
}

func (c *Client) reconcile(ctx context.Context, path string, tx *types.Transaction) (string, error) {
	hash := tx.Hash()
	receipt, err := c.rpc.TransactionReceipt(ctx, hash)
	if err == nil {
		return finishReceipt(path, hash, receipt)
	}
	if !errors.Is(err, ethereum.NotFound) {
		return hash.Hex(), fmt.Errorf(uncertainTransactionError, hash.Hex())
	}
	_, _, err = c.rpc.TransactionByHash(ctx, hash)
	if errors.Is(err, ethereum.NotFound) {
		// Re-broadcast only the identical signed transaction with its original nonce.
		return c.broadcast(ctx, path, tx)
	}
	if err != nil {
		return hash.Hex(), fmt.Errorf(uncertainTransactionError, hash.Hex())
	}
	return c.waitReceipt(ctx, path, hash)
}

func (c *Client) broadcast(ctx context.Context, path string, tx *types.Transaction) (string, error) {
	if err := c.rpc.SendTransaction(ctx, tx); err != nil {
		return tx.Hash().Hex(), fmt.Errorf(uncertainTransactionError, tx.Hash().Hex())
	}
	return c.waitReceipt(ctx, path, tx.Hash())
}

func (c *Client) waitReceipt(ctx context.Context, path string, hash common.Hash) (string, error) {
	receipt, err := bind.WaitMined(ctx, c.rpc, hash)
	if err != nil {
		return hash.Hex(), fmt.Errorf(uncertainTransactionError, hash.Hex())
	}
	return finishReceipt(path, hash, receipt)
}

func finishReceipt(path string, hash common.Hash, receipt *types.Receipt) (string, error) {
	if !isMinedReceipt(hash, receipt) {
		return hash.Hex(), fmt.Errorf(uncertainTransactionError, hash.Hex())
	}
	if err := removeJournal(path); err != nil {
		return hash.Hex(), err
	}
	if receipt.Status != types.ReceiptStatusSuccessful {
		return hash.Hex(), fmt.Errorf(revertedTransactionError, hash.Hex())
	}
	return hash.Hex(), nil
}

func syncJournal(path string) error {
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
