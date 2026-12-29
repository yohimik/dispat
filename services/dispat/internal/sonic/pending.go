//go:build !tinygo

package sonic

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind/v2"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"

	"github.com/yohimik/dispat/services/dispat/internal/fsx"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

const (
	// replacedRecordMarker separates the pending journal's name from the hash of an earlier transaction at the same
	// nonce that the pending one replaced: either may still be mined, never both.
	replacedRecordMarker = ".replaced-"
	// replacementBumpPercent is how much a replacement raises the fees of the transaction it replaces at least: a
	// node refuses a replacement below a tenth more.
	replacementBumpPercent = 10
	percentBase            = 100
	// baseFeeHeadroomMultiplier is how many base fees a dynamic-fee replacement allows for, as go-ethereum's binding
	// does for a first signing.
	baseFeeHeadroomMultiplier = 2
	pendingTransactionFormat  = "%w: %s"
	droppedTransactionError   = "Sonic transaction dropped during recovery"
	droppedTransactionFormat  = "%w: transaction %s at nonce %d can never be mined because another transaction used its nonce. Read the chain and decide again"
	unverifiedDropFormat      = "%w: the endpoint reports that nonce %d was used but could not verify whether the earlier transaction took effect (%s). Check the chain before retrying"
	endpointUnavailableError  = "Sonic transaction not signed: the endpoint gave no answer while it was prepared"
	pendingRecordReadError    = "Sonic journal cannot read its replaced transactions: %w"
	pendingCheckMessage       = "Checked the pending Sonic transaction"
	pendingDecisionMessage    = "Decided on the pending Sonic transaction"
	droppedRecordMessage      = "Dropped a journaled Sonic transaction after its nonce was used"
	replacedRecordMessage     = "Replaced an under-priced Sonic transaction at the same nonce"
	supersededRecordMessage   = "Signed this operation at the nonce of a journaled Sonic transaction the node no longer holds"
	unaffordableMessage       = "An under-priced Sonic transaction cannot be outbid within the gas limits; it waits"
	orphanReplacedMessage     = "Removed a replaced Sonic transaction whose pending journal is gone"
	forgottenSettledMessage   = "Dropped a settled Sonic transaction: a later transaction on its job was mined"
	resentRecordMessage       = "Sent the journaled Sonic transaction again: the node no longer holds it"
)

// ErrPendingTransaction is another operation's transaction of this signer that may still be mined: nothing was
// signed for this operation.
var ErrPendingTransaction = errors.New(pendingTransactionError)

// ErrTransactionDropped means the client cleared this operation's journal because the nonce is used.
// If the endpoint could not identify the mined transaction, the earlier effect remains unverified.
// The client does not send the dropped transaction again by itself.
var ErrTransactionDropped = errors.New(droppedTransactionError)

// ErrEndpointUnavailable is a transaction that could not be prepared because the endpoint gave no answer: nothing
// was signed. A refusal by the node or the contract is ErrRejectedEstimate.
var ErrEndpointUnavailable = errors.New(endpointUnavailableError)

// journaledTransaction is one signed transaction of the pending journal and the file that holds it.
type journaledTransaction struct {
	path string
	tx   *types.Transaction
}

// pendingRecord is the signer's pending journal: the current transaction and the earlier ones it replaced, all at
// one nonce.
type pendingRecord struct {
	path     string
	current  journaledTransaction
	replaced []journaledTransaction
}

func (r *pendingRecord) all() []journaledTransaction {
	return append([]journaledTransaction{r.current}, r.replaced...)
}

func (r *pendingRecord) nonce() uint64 { return r.current.tx.Nonce() }

func (r *pendingRecord) candidate(hash common.Hash) *types.Transaction {
	if r != nil {
		for _, j := range r.all() {
			if j.tx.Hash() == hash {
				return j.tx
			}
		}
	}
	return nil
}

// owner is the journaled transaction of the operation, if any.
func (r *pendingRecord) owner(p payment) *journaledTransaction {
	for _, j := range r.all() {
		if isOperation(j.tx, p) {
			return &j
		}
	}
	return nil
}

// isOperation reports whether a transaction carries the operation.
func isOperation(tx *types.Transaction, p payment) bool {
	return tx.To() != nil && *tx.To() == p.to && tx.Value().Cmp(p.value) == 0 && string(tx.Data()) == string(p.input)
}

// pendingClass is what the chain shows of a pending record.
type pendingClass int

const (
	// pendingUnknown: a read failed; nothing is decided.
	pendingUnknown pendingClass = iota
	// pendingMined: one of the record's transactions has a receipt.
	pendingMined
	// pendingDropped: the nonce is used on chain and the node knows none of the record's transactions.
	pendingDropped
	// pendingInPool: the node holds the current transaction, or one of the record's mined without a receipt yet.
	pendingInPool
	// pendingUnderPriced: the node holds the current transaction below the price it would mine now.
	pendingUnderPriced
	// pendingNotInPool: the nonce is unused and the node does not know the current transaction.
	pendingNotInPool
)

var pendingClassNames = [...]string{"unknown", "mined", "dropped", "in pool", "under-priced", "not in pool"}

func (k pendingClass) String() string { return pendingClassNames[k] }

// pendingState is the class of a record and what proved it.
type pendingState struct {
	class            pendingClass
	confirmed        uint64
	mined            journaledTransaction
	receipt          *types.Receipt
	receiptHasStatus bool
}

// pendingOutcome ends a send with hash and err when isFinal; otherwise the send goes on to sign its operation,
// at the nonce of supersede when set.
type pendingOutcome struct {
	isFinal   bool
	hash      string
	err       error
	settled   []settledRecord
	supersede *pendingRecord
}

func final(hash string, err error) pendingOutcome {
	return pendingOutcome{isFinal: true, hash: hash, err: err}
}

func pendingError(tx *types.Transaction) error {
	return fmt.Errorf(pendingTransactionFormat, ErrPendingTransaction, tx.Hash().Hex())
}

func droppedError(tx *types.Transaction) error {
	return fmt.Errorf(droppedTransactionFormat, ErrTransactionDropped, tx.Hash().Hex(), tx.Nonce())
}

func unresolvedError(tx *types.Transaction) error {
	return fmt.Errorf(uncertainTransactionError, tx.Hash().Hex())
}

// loadPending reads the signer's pending journal, or nil when there is none. Every transaction in it must be of
// this chain and signer and carry one nonce. Replaced transactions left without a pending journal, as an operator
// who removed it by hand leaves them, are removed with a warning: nothing tracks them any more.
func (c *Client) loadPending(path string, sender common.Address) (*pendingRecord, error) {
	replacedPaths, err := replacedFiles(path)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		for _, orphan := range replacedPaths {
			if err := removeJournal(orphan); err != nil {
				return nil, fmt.Errorf(pendingRecordReadError, err)
			}
			c.cfg.Log.Warn().Str("file", filepath.Base(orphan)).Msg(orphanReplacedMessage)
		}
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	current, err := c.journaledTransaction(raw, sender)
	if err != nil {
		return nil, err
	}
	record := &pendingRecord{path: path, current: journaledTransaction{path, current}}
	for _, file := range replacedPaths {
		raw, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf(pendingRecordReadError, err)
		}
		tx, err := c.journaledTransaction(raw, sender)
		if err != nil || tx.Nonce() != current.Nonce() {
			return nil, errors.New(pendingJournalError)
		}
		record.replaced = append(record.replaced, journaledTransaction{file, tx})
	}
	return record, nil
}

// journaledTransaction decodes a journaled transaction and refuses one of another chain or signer.
func (c *Client) journaledTransaction(raw []byte, sender common.Address) (*types.Transaction, error) {
	tx := new(types.Transaction)
	if tx.UnmarshalBinary(raw) != nil || tx.ChainId().Cmp(c.chainID) != 0 {
		return nil, errors.New(pendingJournalError)
	}
	owner, err := types.Sender(types.LatestSignerForChainID(c.chainID), tx)
	if err != nil || owner != sender {
		return nil, errors.New(pendingJournalError)
	}
	return tx, nil
}

// replacedFiles lists the replaced transactions beside the pending journal.
func replacedFiles(path string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return nil, fmt.Errorf(pendingRecordReadError, err)
	}
	prefix := filepath.Base(path) + replacedRecordMarker
	var files []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), prefix) && entry.Type().IsRegular() {
			files = append(files, filepath.Join(filepath.Dir(path), entry.Name()))
		}
	}
	return files, nil
}

// classify reads the confirmed nonce before the receipts. When the nonce is used and the endpoint cannot identify
// any candidate, recovery clears the record without verifying which transaction took effect.
func (c *Client) classify(ctx context.Context, record *pendingRecord, sender common.Address) pendingState {
	log := c.cfg.Log
	confirmed, err := c.rpc.NonceAt(ctx, sender, nil)
	if err != nil {
		log.Trace().AnErr("cause", endpointCause(err)).Msg(pendingCheckMessage)
		return pendingState{class: pendingUnknown}
	}
	log.Trace().Uint64("confirmedNonce", confirmed).Uint64("nonce", record.nonce()).Msg(pendingCheckMessage)
	state := pendingState{confirmed: confirmed}
	for _, j := range record.all() {
		hash := j.tx.Hash()
		receipt, hasStatus, err := c.transactionReceiptWithStatus(ctx, hash)
		log.Trace().Str("transaction", hash.Hex()).Bool("receipt", err == nil).AnErr("cause", causeOf(err)).Msg(pendingCheckMessage)
		switch {
		case err == nil && isMinedReceipt(hash, receipt):
			state.class, state.mined, state.receipt, state.receiptHasStatus = pendingMined, j, receipt, hasStatus
			return state
		case err == nil || !errors.Is(err, ethereum.NotFound):
			state.class = pendingUnknown
			return state
		}
	}
	known := map[common.Hash]bool{}
	for _, j := range record.all() {
		hash := j.tx.Hash()
		_, _, err := c.rpc.TransactionByHash(ctx, hash)
		log.Trace().Str("transaction", hash.Hex()).Bool("known", err == nil).AnErr("cause", causeOf(err)).Msg(pendingCheckMessage)
		if err != nil && !errors.Is(err, ethereum.NotFound) {
			state.class = pendingUnknown
			return state
		}
		known[hash] = err == nil
	}
	isUsed := confirmed > record.nonce()
	switch {
	case isUsed && len(trueKeys(known)) == 0:
		state.class = pendingDropped
	case isUsed:
		state.class = pendingInPool
	case !known[record.current.tx.Hash()]:
		state.class = pendingNotInPool
	case c.isUnderPriced(ctx, record.current.tx):
		state.class = pendingUnderPriced
	default:
		state.class = pendingInPool
	}
	return state
}

func trueKeys(set map[common.Hash]bool) []common.Hash {
	var keys []common.Hash
	for key, value := range set {
		if value {
			keys = append(keys, key)
		}
	}
	return keys
}

// causeOf is an error as a log line may carry it: a node's answer, or that it gave none.
func causeOf(err error) error {
	if err == nil || errors.Is(err, ethereum.NotFound) {
		return err
	}
	return endpointCause(err)
}

// fees are a transaction's fee cap and tip; a legacy transaction's gas price is both.
type fees struct{ feeCap, tip *big.Int }

// marketFees are the fees the node would mine a transaction of tx's type at now.
func (c *Client) marketFees(ctx context.Context, tx *types.Transaction) (fees, error) {
	if tx.Type() == types.LegacyTxType {
		price, err := c.rpc.SuggestGasPrice(ctx)
		return fees{price, price}, err
	}
	head, err := c.rpc.HeaderByNumber(ctx, nil)
	if err != nil {
		return fees{}, err
	}
	tip, err := c.rpc.SuggestGasTipCap(ctx)
	if err != nil {
		return fees{}, err
	}
	if head.BaseFee == nil {
		return fees{tip, tip}, nil
	}
	return fees{new(big.Int).Add(head.BaseFee, tip), tip}, nil
}

// isUnderPriced reports whether the node would mine the transaction at its price now; an unread price counts as
// enough.
func (c *Client) isUnderPriced(ctx context.Context, tx *types.Transaction) bool {
	market, err := c.marketFees(ctx, tx)
	if err != nil {
		c.cfg.Log.Trace().AnErr("cause", endpointCause(err)).Msg(pendingCheckMessage)
		return false
	}
	isUnder := tx.GasFeeCap().Cmp(market.feeCap) < 0 ||
		(tx.Type() == types.DynamicFeeTxType && tx.GasTipCap().Cmp(market.tip) < 0)
	c.cfg.Log.Trace().Str("transaction", tx.Hash().Hex()).Str("feeCapWei", tx.GasFeeCap().String()).Str("marketWei", market.feeCap.String()).
		Bool("underPriced", isUnder).Msg(pendingCheckMessage)
	return isUnder
}

// bump is the least a replacement must offer over an old fee.
func bump(old *big.Int) *big.Int {
	raised := new(big.Int).Mul(old, big.NewInt(percentBase+replacementBumpPercent))
	raised.Quo(raised, big.NewInt(percentBase))
	return raised.Add(raised, common.Big1)
}

func maxBig(a, b *big.Int) *big.Int {
	if a.Cmp(b) >= 0 {
		return new(big.Int).Set(a)
	}
	return new(big.Int).Set(b)
}

// replacementFees prices a replacement: at least the market's fees and a valid bump over the old ones, lowered to
// what the per-transaction gas ceiling allows at the gas limit. It reports false when that ceiling leaves no valid
// bump.
func replacementFees(old, market fees, gas uint64, ceiling *big.Int) (fees, bool) {
	next := fees{maxBig(market.feeCap, bump(old.feeCap)), maxBig(market.tip, bump(old.tip))}
	next.feeCap = maxBig(next.feeCap, next.tip)
	if limit := new(big.Int).Quo(ceiling, new(big.Int).SetUint64(gas)); next.feeCap.Cmp(limit) > 0 {
		next.feeCap = limit
	}
	if next.tip.Cmp(next.feeCap) > 0 {
		next.tip = new(big.Int).Set(next.feeCap)
	}
	return next, next.feeCap.Cmp(bump(old.feeCap)) >= 0 && next.tip.Cmp(bump(old.tip)) >= 0
}

// reprice signs the transaction again at the same nonce, recipient, value, input and gas limit with fees that
// replace it, or returns nil when the gas ceiling leaves no valid replacement.
func (c *Client) reprice(ctx context.Context, old *types.Transaction, key *ecdsa.PrivateKey, ceiling *big.Int) (*types.Transaction, error) {
	market, err := c.marketFees(ctx, old)
	if err != nil {
		return nil, err
	}
	var data types.TxData
	switch old.Type() {
	case types.LegacyTxType:
		next, ok := replacementFees(fees{old.GasPrice(), old.GasPrice()}, market, old.Gas(), ceiling)
		if !ok {
			return nil, nil
		}
		data = &types.LegacyTx{Nonce: old.Nonce(), GasPrice: next.feeCap, Gas: old.Gas(), To: old.To(), Value: old.Value(), Data: old.Data()}
	case types.DynamicFeeTxType:
		if head, err := c.rpc.HeaderByNumber(ctx, nil); err == nil && head.BaseFee != nil {
			market.feeCap = new(big.Int).Add(new(big.Int).Mul(head.BaseFee, big.NewInt(baseFeeHeadroomMultiplier)), market.tip)
		}
		next, ok := replacementFees(fees{old.GasFeeCap(), old.GasTipCap()}, market, old.Gas(), ceiling)
		if !ok {
			return nil, nil
		}
		data = &types.DynamicFeeTx{ChainID: c.chainID, Nonce: old.Nonce(), GasTipCap: next.tip, GasFeeCap: next.feeCap, Gas: old.Gas(), To: old.To(),
			Value: old.Value(), Data: old.Data(), AccessList: old.AccessList()}
	default:
		return nil, nil
	}
	return types.SignNewTx(key, types.LatestSignerForChainID(c.chainID), data)
}

// recoverPending settles the signer's pending record before the operation p, by what the chain shows of it.
func (c *Client) recoverPending(ctx context.Context, record *pendingRecord, sender common.Address, key *ecdsa.PrivateKey, p payment, settled []settledRecord) pendingOutcome {
	state := c.classify(ctx, record, sender)
	own := record.owner(p)
	current := record.current.tx
	c.cfg.Log.Debug().Str("class", state.class.String()).Uint64("nonce", record.nonce()).Uint64("confirmedNonce", state.confirmed).
		Str("transaction", current.Hash().Hex()).Bool("ownOperation", own != nil).Msg(pendingDecisionMessage)
	switch state.class {
	case pendingMined:
		return c.settleMined(record, state, p, settled)
	case pendingDropped:
		if err := c.dropPending(record, state.confirmed, nil, false); err != nil {
			return final("", err)
		}
		if own != nil {
			return final("", fmt.Errorf(unverifiedDropFormat, ErrTransactionDropped, own.tx.Nonce(), own.tx.Hash().Hex()))
		}
		return pendingOutcome{settled: settled}
	case pendingUnknown:
		if own != nil {
			return final(current.Hash().Hex(), unresolvedError(current))
		}
		return final("", pendingError(current))
	case pendingUnderPriced:
		if err := c.replace(ctx, record, key); err != nil {
			return final("", err)
		}
	case pendingNotInPool:
		if isOperation(current, p) {
			c.cfg.Log.Debug().Str("transaction", current.Hash().Hex()).Uint64("nonce", current.Nonce()).Msg(resentRecordMessage)
			if err := c.rpc.SendTransaction(ctx, current); err != nil {
				c.cfg.Log.Debug().AnErr("cause", endpointCause(err)).Str("transaction", current.Hash().Hex()).Msg(resentRecordMessage)
				return final(current.Hash().Hex(), unresolvedError(current))
			}
			return c.awaitPending(ctx, record, p, settled)
		}
		return pendingOutcome{settled: settled, supersede: record}
	}
	if own != nil {
		return c.awaitPending(ctx, record, p, settled)
	}
	return final("", pendingError(record.current.tx))
}

// awaitPending waits for a receipt of any of the record's transactions until the send's deadline.
func (c *Client) awaitPending(ctx context.Context, record *pendingRecord, p payment, settled []settledRecord) pendingOutcome {
	ticker := time.NewTicker(c.miningTiming().ReceiptPollInterval)
	defer ticker.Stop()
	for {
		for _, j := range record.all() {
			hash := j.tx.Hash()
			receipt, hasStatus, err := c.transactionReceiptWithStatus(ctx, hash)
			c.cfg.Log.Trace().Str("transaction", hash.Hex()).Bool("receipt", err == nil).AnErr("cause", causeOf(err)).Msg(pendingCheckMessage)
			if err == nil && isMinedReceipt(hash, receipt) {
				outcome := c.settleMined(record, pendingState{class: pendingMined, mined: j, receipt: receipt, receiptHasStatus: hasStatus}, p, settled)
				if !outcome.isFinal {
					// Another operation's transaction took the nonce and this operation's was never journaled: the
					// caller decides again.
					return final("", droppedError(record.current.tx))
				}
				return outcome
			}
		}
		select {
		case <-ctx.Done():
			return final(record.current.tx.Hash().Hex(), unresolvedError(record.current.tx))
		case <-ticker.C:
		}
	}
}

// settleMined resolves a record one of whose transactions was mined: that one used the nonce, so the others can never
// be. A mined transaction of the operation answers it. Another operation's is set aside as before: kept as a settled
// record when it succeeded, so a retry of that operation answers with its hash, and dropped with a warning when it
// reverted. When the operation's own transaction lost the nonce, the operation is told so.
func (c *Client) settleMined(record *pendingRecord, state pendingState, p payment, settled []settledRecord) pendingOutcome {
	mined, receipt := state.mined, state.receipt
	hash := mined.tx.Hash()
	if isOperation(mined.tx, p) {
		if err := c.dropPending(record, state.confirmed, &mined, false); err != nil {
			return final(hash.Hex(), err)
		}
		c.cfg.Log.Debug().Str("transaction", hash.Hex()).Uint64("nonce", mined.tx.Nonce()).Msg(pendingDecisionMessage)
		if receipt.Status != types.ReceiptStatusSuccessful {
			return final(hash.Hex(), failedReceiptError(hash, receipt, state.receiptHasStatus))
		}
		c.forgetEarlierSettled(settled, mined.tx)
		return final(hash.Hex(), nil)
	}
	own := record.owner(p)
	if receipt.Status != types.ReceiptStatusSuccessful {
		if err := c.dropPending(record, state.confirmed, &mined, false); err != nil {
			return final("", fmt.Errorf(settledRecordWriteErrorFormat, hash.Hex(), err))
		}
		c.cfg.Log.Warn().Str("transaction", hash.Hex()).Uint64("nonce", mined.tx.Nonce()).Msg(earlierTransactionRevertedMessage)
	} else {
		var err error
		if settled, err = c.keepSettled(record, mined, settled); err != nil {
			return final("", err)
		}
		if err := c.dropPending(record, state.confirmed, &mined, true); err != nil {
			return final("", fmt.Errorf(settledRecordWriteErrorFormat, hash.Hex(), err))
		}
		settled = c.forgetEarlierSettled(settled, mined.tx)
	}
	if own != nil {
		return final("", droppedError(own.tx))
	}
	return pendingOutcome{settled: settled}
}

// dropPending removes the record's files, the replaced ones first, so a crash leaves no replaced file behind a
// pending journal that is gone unless the nonce is settled. mined, when set, is the transaction that used the nonce:
// its file stays when isKept, as a settled record, and every other transaction is logged as dropped, at warning level
// unless it carries the mined one's operation at another price.
func (c *Client) dropPending(record *pendingRecord, confirmed uint64, mined *journaledTransaction, isKept bool) error {
	for _, j := range append(append([]journaledTransaction(nil), record.replaced...), record.current) {
		if isKept && mined != nil && j.path == mined.path {
			continue
		}
		if err := removeJournal(j.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if mined != nil && j.tx.Hash() == mined.tx.Hash() {
			continue
		}
		event := c.cfg.Log.Warn()
		if mined != nil && sameOperation(j.tx, mined.tx) {
			event = c.cfg.Log.Debug()
		}
		event = event.Str("transaction", j.tx.Hash().Hex()).Uint64("nonce", j.tx.Nonce()).Uint64("confirmedNonce", confirmed)
		if mined != nil {
			event = event.Str("minedTransaction", mined.tx.Hash().Hex())
		}
		event.Msg(droppedRecordMessage)
	}
	c.discardSpendingScopes(record.path, nil)
	return nil
}

// sameOperation reports whether two transactions carry one operation, as a replacement at a higher price does.
func sameOperation(a, b *types.Transaction) bool {
	return a.To() != nil && b.To() != nil && *a.To() == *b.To() && a.Value().Cmp(b.Value()) == 0 && string(a.Data()) == string(b.Data())
}

// keepSettled moves a mined transaction of another operation to a settled record, dropping the oldest record when
// the records are full.
func (c *Client) keepSettled(record *pendingRecord, mined journaledTransaction, settled []settledRecord) ([]settledRecord, error) {
	hash := mined.tx.Hash()
	if len(settled) >= maximumSettledRecordCount {
		oldest := settled[0]
		if err := removeJournal(oldest.path); err != nil {
			return settled, fmt.Errorf(settledRecordWriteErrorFormat, hash.Hex(), err)
		}
		c.cfg.Log.Warn().Str("transaction", strings.TrimPrefix(filepath.Base(oldest.path), filepath.Base(record.path)+settledRecordMarker)).
			Msg(settledRecordEvictedMessage)
		settled = settled[1:]
	}
	kept := settledRecord{path: record.path + settledRecordMarker + hash.Hex()}
	if info, err := os.Stat(mined.path); err == nil {
		kept.modified = info.ModTime()
	}
	if err := os.Rename(mined.path, kept.path); err != nil {
		return settled, fmt.Errorf(settledRecordWriteErrorFormat, hash.Hex(), err)
	}
	if err := syncJournal(kept.path); err != nil {
		return settled, fmt.Errorf(settledRecordWriteErrorFormat, hash.Hex(), err)
	}
	c.cfg.Log.Info().Str("transaction", hash.Hex()).Msg(earlierTransactionSettledMessage)
	return append(settled, kept), nil
}

// replace sends the record's current transaction again at a higher price and the same nonce. The replaced one is
// journaled beside the record before the replacement becomes the record, so a crash at any point leaves both
// known. A replacement the gas ceiling or the budget refuses is not sent: the transaction waits.
func (c *Client) replace(ctx context.Context, record *pendingRecord, key *ecdsa.PrivateKey) error {
	old := record.current.tx
	scope, err := c.pendingSpendingScope(record, old)
	if err != nil {
		c.cfg.Log.Warn().Err(err).Str("transaction", old.Hash().Hex()).Uint64("nonce", old.Nonce()).Msg(unaffordableMessage)
		return nil
	}
	next, err := c.reprice(ctx, old, key, c.spendingGasCap(scope))
	if err != nil {
		// Without the market's price nothing is replaced: the transaction waits as it is.
		c.cfg.Log.Debug().AnErr("cause", endpointCause(err)).Str("transaction", old.Hash().Hex()).Msg(unaffordableMessage)
		return nil
	}
	if next == nil {
		c.cfg.Log.Warn().Str("transaction", old.Hash().Hex()).Uint64("nonce", old.Nonce()).Str("feeCapWei", old.GasFeeCap().String()).Msg(unaffordableMessage)
		return nil
	}
	nextScope := scope
	if previous := record.candidate(next.Hash()); previous != nil {
		nextScope, err = c.existingSpendingScope(record, previous, scope)
		if err != nil {
			c.cfg.Log.Warn().Err(err).Str("transaction", old.Hash().Hex()).Uint64("nonce", old.Nonce()).Msg(unaffordableMessage)
			return nil
		}
	}
	if err := writeSpendingScope(record.path, old.Hash(), scope); err != nil {
		return err
	}
	charge := transactionCharge(next)
	charge.LastNonce.Anchor = old.Hash()
	if err := c.reserveSpending(record.path, charge, record, scope); err != nil {
		c.cfg.Log.Warn().Err(err).Str("transaction", old.Hash().Hex()).Uint64("nonce", old.Nonce()).Msg(unaffordableMessage)
		return nil
	}
	if err := writeSpendingScope(record.path, next.Hash(), nextScope); err != nil {
		return err
	}
	if err := c.journalOver(record, next); err != nil {
		return err
	}
	if scope == nil {
		c.cfg.Log.Warn().Str("transaction", old.Hash().Hex()).Msg(unbudgetedReplacementMessage)
	}
	c.cfg.Log.Warn().Str("transaction", old.Hash().Hex()).Str("replacement", next.Hash().Hex()).Uint64("nonce", next.Nonce()).
		Str("feeCapWei", old.GasFeeCap().String()).Str("replacementFeeCapWei", next.GasFeeCap().String()).Msg(replacedRecordMessage)
	if err := c.rpc.SendTransaction(ctx, next); err != nil {
		// The replacement is journaled: a later send finds it not in the pool and sends it again.
		c.cfg.Log.Debug().AnErr("cause", endpointCause(err)).Str("transaction", next.Hash().Hex()).Msg(replacedRecordMessage)
	}
	return nil
}

// journalOver makes next the record's current transaction at the record's nonce: the current one is journaled as
// replaced first, each write synced, so a crash leaves either the old record alone, the old one twice, or both.
func (c *Client) journalOver(record *pendingRecord, next *types.Transaction) error {
	old := record.current
	raw, err := old.tx.MarshalBinary()
	if err != nil {
		return err
	}
	replacedPath := record.path + replacedRecordMarker + old.tx.Hash().Hex()
	if err := fsx.WriteFileAtomic(replacedPath, raw, 0600); err != nil {
		return err
	}
	if err := syncJournal(replacedPath); err != nil {
		return err
	}
	if raw, err = next.MarshalBinary(); err != nil {
		return err
	}
	if err := fsx.WriteFileAtomic(record.path, raw, 0600); err != nil {
		return err
	}
	if err := syncJournal(record.path); err != nil {
		return err
	}
	record.replaced = append(record.replaced, journaledTransaction{replacedPath, old.tx})
	record.current = journaledTransaction{record.path, next}
	return nil
}

// gasCeiling is the most a transaction can cost in gas.
func gasCeiling(tx *types.Transaction) *big.Int {
	return new(big.Int).Mul(tx.GasFeeCap(), new(big.Int).SetUint64(tx.Gas()))
}

// jobOf is the job a transaction acts on: its first argument when the bound method takes a bytes32 job id first.
func (c *Client) jobOf(tx *types.Transaction) (common.Hash, bool) {
	const methodSelectorSize = 4
	if tx.To() == nil || len(tx.Data()) < methodSelectorSize+common.HashLength {
		return common.Hash{}, false
	}
	metadata := map[common.Address]*bind.MetaData{c.market: &bindings.MarketplaceMetaData, c.escrow: &bindings.EscrowMetaData, c.stake: &bindings.StakeMetaData,
		c.jury: &bindings.JuryMetaData}[*tx.To()]
	if metadata == nil {
		return common.Hash{}, false
	}
	parsed, err := metadata.ParseABI()
	if err != nil {
		return common.Hash{}, false
	}
	method, err := parsed.MethodById(tx.Data())
	if err != nil || len(method.Inputs) == 0 || method.Inputs[0].Type.T != abi.FixedBytesTy || method.Inputs[0].Type.Size != common.HashLength {
		return common.Hash{}, false
	}
	return common.BytesToHash(tx.Data()[methodSelectorSize : methodSelectorSize+common.HashLength]), true
}

// forgetEarlierSettled removes earlier records for the job and returns the records still available to this send.
func (c *Client) forgetEarlierSettled(records []settledRecord, tx *types.Transaction) []settledRecord {
	job, isJob := c.jobOf(tx)
	if !isJob {
		return records
	}
	return slices.DeleteFunc(records, func(record settledRecord) bool {
		raw, err := os.ReadFile(record.path)
		if err != nil {
			return errors.Is(err, os.ErrNotExist)
		}
		earlier := new(types.Transaction)
		if earlier.UnmarshalBinary(raw) != nil || earlier.Nonce() >= tx.Nonce() {
			return false
		}
		if other, isJob := c.jobOf(earlier); !isJob || other != job {
			return false
		}
		if err := os.Remove(record.path); err != nil {
			c.cfg.Log.Warn().Err(err).Str("transaction", earlier.Hash().Hex()).Msg(forgottenSettledMessage)
			return errors.Is(err, os.ErrNotExist)
		}
		if err := syncJournal(record.path); err != nil {
			c.cfg.Log.Warn().Err(err).Str("transaction", earlier.Hash().Hex()).Msg(forgottenSettledMessage)
		}
		c.cfg.Log.Debug().Str("transaction", earlier.Hash().Hex()).Str("minedTransaction", tx.Hash().Hex()).Str("job", job.Hex()).Msg(forgottenSettledMessage)
		return true
	})
}
