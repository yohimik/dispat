//go:build !tinygo

package sonic

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"os"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/yohimik/dispat/services/dispat/internal/fsx"
)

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
func (c *Client) reserve(ctx context.Context, path string, charge expenditure) error {
	limit, ok := ctx.Value(spendingKey{}).(spendingLimit)
	if !ok {
		return nil
	}
	if limit.scope == "" {
		return errors.New("Sonic spending requires a fixed run or job ID")
	}
	addsReward := charge.Reward.Sign() > 0
	filename := path + "." + crypto.Keccak256Hash([]byte(limit.scope)).Hex() + ".budget"
	data, err := os.ReadFile(filename)
	if err == nil {
		var total expenditure
		if json.Unmarshal(data, &total) != nil || total.Gas == nil || total.Reward == nil || total.Gas.Sign() < 0 || total.Reward.Sign() < 0 {
			return errors.New("Sonic spending journal is invalid")
		}
		if total.LastTransaction == charge.LastTransaction {
			return nil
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
		return errors.New("Sonic funding exceeds the authorized run budget")
	}
	encoded, err := json.Marshal(charge)
	if err != nil {
		return err
	}
	return fsx.WriteFileAtomic(filename, encoded, 0600)
}
