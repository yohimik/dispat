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

const spendingBudgetSuffix = ".budget"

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
		if last.Nonce == record.nonce() && record.candidate(last.Anchor) != nil {
			return last
		}
		return nil
	}
	if candidate := record.candidate(total.LastTransaction); candidate != nil {
		return transactionCharge(candidate).LastNonce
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
	limit, err := c.signingScope(ctx)
	if err != nil {
		return err
	}
	return c.reserveSpending(path, charge, record, limit)
}

func budgetFilename(path string, scope common.Hash) string {
	return path + "." + scope.Hex() + spendingBudgetSuffix
}

func readSpendingBudget(filename string) (expenditure, error) {
	var total expenditure
	data, err := os.ReadFile(filename)
	if err != nil {
		return total, err
	}
	if json.Unmarshal(data, &total) != nil || !total.hasValidTotals() {
		return total, errors.New(invalidSpendingJournal)
	}
	return total, nil
}

func (c *Client) reserveSpending(path string, charge expenditure, record *pendingRecord, limit *spendingScope) error {
	if limit == nil {
		return nil
	}
	addsReward := charge.Reward.Sign() > 0
	filename := budgetFilename(path, limit.Budget)
	total, err := readSpendingBudget(filename)
	if err == nil {
		if candidate := record.candidate(limit.Transaction); candidate != nil &&
			(total.Gas.Cmp(gasCeiling(candidate)) < 0 || total.Reward.Cmp(candidate.Value()) < 0) {
			return errors.New(invalidSpendingJournal)
		}
		if total.LastTransaction == charge.LastTransaction {
			return nil
		}
		if prior := total.chargeAt(record); prior != nil {
			// Use a candidate already reserved in this scope to retain the ceilings if
			// the process exits before journaling the next signed bytes.
			if charge.LastNonce.Anchor == charge.LastTransaction {
				charge.LastNonce.Anchor = prior.Anchor
			}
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
	} else if limit.Transaction != (common.Hash{}) {
		return errors.New(invalidSpendingJournal)
	}
	if charge.Gas.Cmp(c.spendingGasCap(limit)) > 0 {
		return errors.New(gasCapError)
	}
	if addsReward && (limit.RewardWei == nil || charge.Reward.Cmp(limit.RewardWei) > 0) {
		return errors.New(fundingAboveBudgetError)
	}
	encoded, err := json.Marshal(charge)
	if err != nil {
		return err
	}
	if err := fsx.WriteFileAtomic(filename, encoded, 0600); err != nil {
		return err
	}
	return syncJournal(filename)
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
	data, err := os.ReadFile(budgetFilename(path, crypto.Keccak256Hash([]byte(scope))))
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
