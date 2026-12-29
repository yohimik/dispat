//go:build !tinygo

package sonic

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/json"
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
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/rpc"

	"github.com/yohimik/dispat/services/dispat/internal/fsx"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

const (
	transactionTimeout                = 2 * time.Minute
	gasCapError                       = "Sonic requires a positive gas spending limit sufficient for this transaction"
	invalidAmountError                = "Sonic payment must be a positive uint256 amount in wei"
	uncertainTransactionError         = "Sonic transaction %s is unresolved. Retry the identical operation to reconcile the signed transaction"
	pendingTransactionError           = "a different pending Sonic transaction for this signer must be reconciled first"
	unsentTransactionMessage          = "The node did not take the signed Sonic transaction; it stays journaled"
	pendingJournalError               = "Sonic journal contains an invalid signed transaction"
	revertedTransactionError          = "Sonic transaction %s reverted"
	earlierTransactionSettledMessage  = "Set aside a mined Sonic transaction of an earlier operation for its retry"
	earlierTransactionRevertedMessage = "An earlier operation's Sonic transaction reverted; nothing is kept for a retry"
	settledRecordEvictedMessage       = "Dropped the oldest settled Sonic transaction: the settled records are full"
	settledRecordExpiredMessage       = "Dropped an expired settled Sonic transaction"
	settledAnswerMessage              = "Operation answered by its earlier mined Sonic transaction; nothing was sent"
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
	record, err := c.loadPending(path, sender)
	if err != nil {
		return "", err
	}
	c.discardSpendingScopes(path, record)
	var over *pendingRecord
	if record != nil {
		outcome := c.recoverPending(ctx, record, sender, key, p, settled)
		if outcome.isFinal {
			return outcome.hash, outcome.err
		}
		settled, over = outcome.settled, outcome.supersede
	}
	found, err := findSettled(settled, p)
	if err != nil {
		return "", err
	}
	if found != nil {
		return c.answerFromSettled(ctx, *found)
	}
	return c.signAndSend(ctx, signing{path: path, key: key, p: p, over: over, settled: settled})
}

// signing is one operation to sign and send; over, when set, is a pending record the node no longer holds, whose
// nonce the operation takes so that at most one of them is ever mined.
type signing struct {
	path    string
	key     *ecdsa.PrivateKey
	p       payment
	over    *pendingRecord
	settled []settledRecord
}

func (c *Client) signAndSend(ctx context.Context, s signing) (string, error) {
	opts := bind.NewKeyedTransactor(s.key, c.chainID)
	opts.Context = ctx
	opts.NoSend = true
	opts.Value = s.p.value
	var replaced *types.Transaction
	if s.over != nil {
		replaced = s.over.current.tx
		opts.Nonce = new(big.Int).SetUint64(s.over.nonce())
	}
	backend := revertAwareEstimator{c.rpc}
	contract := c.jobs.Instance(backend, s.p.to)
	if s.p.to == c.escrow {
		contract = c.rewards.Instance(backend, s.p.to)
	}
	tx, err := contract.RawTransact(opts, s.p.input)
	if err != nil {
		return "", preparationError(err)
	}
	ceiling := gasCeiling(tx)
	if ceiling.Cmp(c.cfg.MaximumGasWei) > 0 {
		return "", errors.New(gasCapError)
	}
	scope, err := c.signingScope(ctx)
	if err != nil {
		return "", err
	}
	if previous := s.over.candidate(tx.Hash()); previous != nil {
		scope, err = c.existingSpendingScope(s.over, previous, scope)
		if err != nil {
			return "", err
		}
	}
	if err := c.preserveLegacySpendingScope(s.over, scope); err != nil {
		return "", err
	}
	if err := c.reserveSpending(s.path, transactionCharge(tx), s.over, scope); err != nil {
		return "", err
	}
	if err := writeSpendingScope(s.path, tx.Hash(), scope); err != nil {
		return "", err
	}
	record := s.over
	if record != nil {
		if err = c.journalOver(record, tx); err != nil {
			return "", err
		}
		c.cfg.Log.Warn().Str("transaction", replaced.Hash().Hex()).Str("replacement", tx.Hash().Hex()).Uint64("nonce", tx.Nonce()).Msg(supersededRecordMessage)
	} else {
		raw, err := tx.MarshalBinary()
		if err != nil {
			return "", err
		}
		if err = fsx.WriteFileAtomic(s.path, raw, 0600); err != nil {
			return "", err
		}
		if err = syncJournal(s.path); err != nil {
			return "", err
		}
		record = &pendingRecord{path: s.path, current: journaledTransaction{s.path, tx}}
	}
	c.cfg.Log.Info().Str("transaction", tx.Hash().Hex()).Str("gasLimitWei", ceiling.String()).Msg("Submitting signed Sonic transaction")
	if err := c.rpc.SendTransaction(ctx, tx); err != nil {
		c.cfg.Log.Debug().AnErr("cause", endpointCause(err)).Str("transaction", tx.Hash().Hex()).Msg(unsentTransactionMessage)
		return tx.Hash().Hex(), unresolvedError(tx)
	}
	outcome := c.awaitPending(ctx, record, s.p, s.settled)
	return outcome.hash, outcome.err
}

// revertAwareEstimator classifies reverts only from gas estimation, since
// RawTransact also reads fees, pending code and the nonce.
type revertAwareEstimator struct{ bind.ContractBackend }

func (backend revertAwareEstimator) EstimateGas(ctx context.Context, call ethereum.CallMsg) (uint64, error) {
	gas, err := backend.ContractBackend.EstimateGas(ctx, call)
	if _, isRevert := ethclient.RevertErrorData(err); isRevert {
		err = runtimeError{err, marketplace.ErrContractReverted}
	}
	return gas, err
}

func failedReceiptError(hash common.Hash, receipt *types.Receipt, hasStatus bool) error {
	err := fmt.Errorf(revertedTransactionError, hash.Hex())
	if hasStatus && receipt.Status == types.ReceiptStatusFailed && len(receipt.PostState) == 0 {
		return runtimeError{err, marketplace.ErrContractReverted}
	}
	return err
}

// preparationError tells a refusal by the node or the contract, ErrRejectedEstimate, from an endpoint that gave no
// answer, ErrEndpointUnavailable: nothing was signed either way.
func preparationError(err error) error {
	var answer rpc.Error
	if errors.As(err, &answer) {
		return fmt.Errorf(rejectedEstimateFormat, ErrRejectedEstimate, err)
	}
	if errors.Is(err, bind.ErrNoCode) {
		return fmt.Errorf(rejectedEstimateFormat, ErrRejectedEstimate, bind.ErrNoCode)
	}
	return ErrEndpointUnavailable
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
	receipt, hasStatus, err := c.transactionReceiptWithStatus(ctx, hash)
	if err != nil || !isMinedReceipt(hash, receipt) {
		return hash.Hex(), fmt.Errorf(uncertainTransactionError, hash.Hex())
	}
	if err := removeJournal(record.path); err != nil {
		return hash.Hex(), fmt.Errorf(settledRecordReadErrorFormat, err)
	}
	c.cfg.Log.Warn().Str("transaction", hash.Hex()).Msg(settledAnswerMessage)
	if receipt.Status != types.ReceiptStatusSuccessful {
		return hash.Hex(), failedReceiptError(hash, receipt, hasStatus)
	}
	return hash.Hex(), nil
}

// transactionReceiptWithStatus preserves whether the node supplied a status.
// Receipt alone decodes an absent status as zero, which cannot prove a revert.
func (c *Client) transactionReceiptWithStatus(ctx context.Context, hash common.Hash) (*types.Receipt, bool, error) {
	var raw *json.RawMessage
	if err := c.rpc.Client().CallContext(ctx, &raw, "eth_getTransactionReceipt", hash); err != nil {
		return nil, false, err
	}
	if raw == nil {
		return nil, false, ethereum.NotFound
	}
	var receipt types.Receipt
	if err := json.Unmarshal(*raw, &receipt); err != nil {
		return nil, false, err
	}
	if receipt.Status != types.ReceiptStatusFailed || len(receipt.PostState) != 0 {
		return &receipt, false, nil
	}
	var status struct {
		Status *hexutil.Uint64 `json:"status"`
	}
	if err := json.Unmarshal(*raw, &status); err != nil {
		return nil, false, err
	}
	return &receipt, status.Status != nil, nil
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

func syncJournal(path string) error {
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
