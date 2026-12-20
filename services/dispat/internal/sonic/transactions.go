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
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi/bind/v2"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"

	"github.com/yohimik/dispat/services/dispat/internal/fsx"
)

const (
	transactionTimeout        = 2 * time.Minute
	gasCapError               = "Sonic requires a positive gas spending limit sufficient for this transaction"
	invalidAmountError        = "Sonic payment must be a positive uint256 amount in wei"
	uncertainTransactionError = "Sonic transaction %s is unresolved. Retry the identical operation to reconcile the signed transaction"
	pendingTransactionError   = "a different pending Sonic transaction for this signer must be reconciled first"
	pendingJournalError       = "Sonic journal contains an invalid signed transaction"
	revertedTransactionError  = "Sonic transaction %s reverted"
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
			return tx.Hash().Hex(), errors.New(pendingTransactionError)
		}
		receipt, err := c.rpc.TransactionReceipt(ctx, tx.Hash())
		if err != nil {
			return tx.Hash().Hex(), fmt.Errorf(uncertainTransactionError, tx.Hash().Hex())
		}
		if _, err = finishReceipt(path, tx.Hash(), receipt); err != nil {
			return tx.Hash().Hex(), err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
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
	if receipt == nil || receipt.TxHash != hash || receipt.BlockNumber == nil || receipt.BlockHash == (common.Hash{}) {
		return hash.Hex(), fmt.Errorf(uncertainTransactionError, hash.Hex())
	}
	if err := os.Remove(path); err != nil {
		return hash.Hex(), err
	}
	if err := syncJournal(path); err != nil {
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
