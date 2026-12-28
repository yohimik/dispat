//go:build !tinygo

package sonic

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"os"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/yohimik/dispat/services/dispat/internal/fsx"
)

const (
	unscopedSpendingError   = "Sonic spending requires a fixed run or job ID"
	fundingAboveBudgetError = "Sonic funding exceeds the authorized run budget"
)

// invalidSpendingJournal refuses a budget journal that cannot be read back.
const invalidSpendingJournal = "Sonic spending journal is invalid"

type spendingKey struct{}
type spendingLimit struct {
	scope     string
	rewardWei *big.Int
}

type expenditure struct {
	Gas, Reward     *big.Int
	LastTransaction common.Hash
}

// WithBudget bounds signing across the whole run for a client or job for a miner.
// A nil reward cap permits gas only.
func WithBudget(ctx context.Context, scope string, rewardWei *big.Int) context.Context {
	return context.WithValue(ctx, spendingKey{}, spendingLimit{scope: scope, rewardWei: rewardWei})
}

// reserve is called inside the signer's cross-process lock. Charge the worst
// case before broadcasting, retaining that ceiling after ambiguous failures.
// A transaction that replaces another at its nonce, of which at most one is
// mined, is charged instead of the replaced one when that was the scope's last
// charge, so the scope counts the nonce once.
func (c *Client) reserve(ctx context.Context, path string, charge expenditure, replaced *types.Transaction) error {
	limit, ok := ctx.Value(spendingKey{}).(spendingLimit)
	if !ok {
		return nil
	}
	if limit.scope == "" {
		return errors.New(unscopedSpendingError)
	}
	addsReward := charge.Reward.Sign() > 0
	filename := path + "." + crypto.Keccak256Hash([]byte(limit.scope)).Hex() + ".budget"
	data, err := os.ReadFile(filename)
	if err == nil {
		var total expenditure
		if json.Unmarshal(data, &total) != nil || total.Gas == nil || total.Reward == nil || total.Gas.Sign() < 0 || total.Reward.Sign() < 0 {
			return errors.New(invalidSpendingJournal)
		}
		if total.LastTransaction == charge.LastTransaction {
			return nil
		}
		if replaced != nil && total.LastTransaction == replaced.Hash() {
			total.Gas = maxBig(new(big.Int).Sub(total.Gas, gasCeiling(replaced)), new(big.Int))
			total.Reward = maxBig(new(big.Int).Sub(total.Reward, replaced.Value()), new(big.Int))
		}
		charge.Gas = new(big.Int).Add(charge.Gas, total.Gas)
		charge.Reward = new(big.Int).Add(charge.Reward, total.Reward)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if charge.Gas.Cmp(c.cfg.MaximumGasWei) > 0 {
		return errors.New(gasCapError)
	}
	if addsReward && (limit.rewardWei == nil || charge.Reward.Cmp(limit.rewardWei) > 0) {
		return errors.New(fundingAboveBudgetError)
	}
	encoded, err := json.Marshal(charge)
	if err != nil {
		return err
	}
	return fsx.WriteFileAtomic(filename, encoded, 0600)
}

// RewardSpent is what the signer has paid in rewards and bonds under a budget scope, as the spending journal
// counts it against the scope's limit.
func (c *Client) RewardSpent(scope string) (*big.Int, error) {
	sender, err := c.wallet("")
	if err != nil {
		return nil, err
	}
	path, err := c.journalPath(sender.Hex() + ".pending")
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path + "." + crypto.Keccak256Hash([]byte(scope)).Hex() + ".budget")
	if errors.Is(err, os.ErrNotExist) {
		return new(big.Int), nil
	}
	if err != nil {
		return nil, err
	}
	var total expenditure
	if json.Unmarshal(data, &total) != nil || total.Reward == nil || total.Reward.Sign() < 0 {
		return nil, errors.New(invalidSpendingJournal)
	}
	return total.Reward, nil
}
