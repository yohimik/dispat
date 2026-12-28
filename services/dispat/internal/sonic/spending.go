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
	LastNonce       *nonceCharge `json:",omitempty"`
}

type nonceCharge struct {
	Nonce       uint64
	Anchor      common.Hash
	Gas, Reward *big.Int
}

func transactionCharge(tx *types.Transaction) expenditure {
	gas, reward := gasCeiling(tx), tx.Value()
	return expenditure{
		Gas: gas, Reward: reward, LastTransaction: tx.Hash(),
		LastNonce: &nonceCharge{Nonce: tx.Nonce(), Anchor: tx.Hash(), Gas: gas, Reward: reward},
	}
}

// chargeAt finds the portion already assigned to this nonce in this scope.
// Older journals identify the last charged transaction by hash alone.
func (total expenditure) chargeAt(record *pendingRecord) *nonceCharge {
	if record == nil {
		return nil
	}
	if last := total.LastNonce; last != nil {
		if last.Nonce == record.nonce() {
			for _, candidate := range record.all() {
				if candidate.tx.Hash() == last.Anchor {
					return last
				}
			}
		}
		return nil
	}
	for _, candidate := range record.all() {
		if candidate.tx.Hash() == total.LastTransaction {
			return transactionCharge(candidate.tx).LastNonce
		}
	}
	return nil
}

func (total expenditure) hasValidTotals() bool {
	if total.Gas == nil || total.Reward == nil || total.Gas.Sign() < 0 || total.Reward.Sign() < 0 {
		return false
	}
	last := total.LastNonce
	return last == nil || (last.Gas != nil && last.Reward != nil &&
		last.Gas.Sign() >= 0 && last.Reward.Sign() >= 0 &&
		last.Gas.Cmp(total.Gas) <= 0 && last.Reward.Cmp(total.Reward) <= 0)
}

// WithBudget bounds signing across the whole run for a client or job for a miner.
// A nil reward cap permits gas only.
func WithBudget(ctx context.Context, scope string, rewardWei *big.Int) context.Context {
	return context.WithValue(ctx, spendingKey{}, spendingLimit{scope: scope, rewardWei: rewardWei})
}

// reserve is called inside the signer's cross-process lock. Charge the worst
// case before broadcasting, retaining that ceiling after ambiguous failures.
// Only one transaction at a nonce can mine. While the nonce is pending, retain
// the highest gas and reward ceilings reserved at that nonce in this scope.
// Keep those ceilings in the budget file because it is written before the
// pending journal and can survive a crash that leaves older signed bytes there.
func (c *Client) reserve(ctx context.Context, path string, charge expenditure, record *pendingRecord) error {
	limit, ok := ctx.Value(spendingKey{}).(spendingLimit)
	if !ok {
		return nil
	}
	if limit.scope == "" {
		return errors.New(unscopedSpendingError)
	}
	addsReward := charge.Reward.Sign() > 0
	if record != nil {
		// The current bytes bind the charge to this pending history even if
		// signing succeeds and the process exits before journaling the replacement.
		charge.LastNonce.Anchor = record.current.tx.Hash()
	}
	filename := path + "." + crypto.Keccak256Hash([]byte(limit.scope)).Hex() + ".budget"
	data, err := os.ReadFile(filename)
	if err == nil {
		var total expenditure
		if json.Unmarshal(data, &total) != nil || !total.hasValidTotals() {
			return errors.New(invalidSpendingJournal)
		}
		if total.LastTransaction == charge.LastTransaction {
			return nil
		}
		if prior := total.chargeAt(record); prior != nil {
			charge.LastNonce.Gas = maxBig(charge.Gas, prior.Gas)
			charge.LastNonce.Reward = maxBig(charge.Reward, prior.Reward)
			total.Gas = maxBig(new(big.Int).Sub(total.Gas, prior.Gas), new(big.Int))
			total.Reward = maxBig(new(big.Int).Sub(total.Reward, prior.Reward), new(big.Int))
			charge.Gas = charge.LastNonce.Gas
			charge.Reward = charge.LastNonce.Reward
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
