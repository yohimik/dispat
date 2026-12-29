//go:build !tinygo

package sonic

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"

	"github.com/yohimik/dispat/services/dispat/internal/fsx"
)

const (
	spendingScopePrefix          = ".spending-"
	invalidSpendingScope         = "Sonic pending transaction has an invalid spending scope"
	ambiguousSpendingJournal     = "Sonic pending transaction has ambiguous spending reservations"
	unbudgetedReplacementMessage = "Repriced a Sonic transaction without a spending budget"
	spendingScopeCleanupMessage  = "Could not clean up Sonic pending spending scopes"
)

// A scope companion is keyed by signed bytes so the pending and replaced files
// stay readable even if a process exits between replacing the two files.
type spendingScope struct {
	Transaction       common.Hash
	Budget            common.Hash
	GasWei, RewardWei *big.Int
}

func (c *Client) signingScope(ctx context.Context) (*spendingScope, error) {
	limit, ok := ctx.Value(spendingKey{}).(spendingLimit)
	if !ok {
		return nil, nil
	}
	if limit.scope == "" {
		return nil, errors.New(unscopedSpendingError)
	}
	return &spendingScope{Budget: crypto.Keccak256Hash([]byte(limit.scope)), GasWei: c.cfg.MaximumGasWei, RewardWei: limit.rewardWei}, nil
}

func (c *Client) spendingGasCap(scope *spendingScope) *big.Int {
	if scope != nil && scope.GasWei.Cmp(c.cfg.MaximumGasWei) < 0 {
		return scope.GasWei
	}
	return c.cfg.MaximumGasWei
}

func scopeFilePrefix(path string) string {
	return filepath.Join(filepath.Dir(path), spendingScopePrefix+filepath.Base(path)+".")
}

func readSpendingScope(path string, hash common.Hash) (*spendingScope, error) {
	data, err := os.ReadFile(scopeFilePrefix(path) + hash.Hex())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var scope spendingScope
	if json.Unmarshal(data, &scope) != nil || scope.Transaction != hash || scope.Budget == (common.Hash{}) ||
		scope.GasWei == nil || scope.GasWei.Sign() <= 0 {
		return nil, errors.New(invalidSpendingScope)
	}
	return &scope, nil
}

// writeSpendingScope must finish before the signed bytes become the current
// record. A crash before that leaves only an orphan companion to clean up.
func writeSpendingScope(path string, hash common.Hash, scope *spendingScope) error {
	if scope == nil || scope.Transaction == hash {
		return nil
	}
	stored := *scope
	stored.Transaction = hash
	data, err := json.Marshal(stored)
	if err != nil {
		return err
	}
	file := scopeFilePrefix(path) + hash.Hex()
	if err := fsx.WriteFileAtomic(file, data, 0600); err != nil {
		return err
	}
	return syncJournal(file)
}

// discardSpendingScopes is run with the signer lock. Cleanup can be retried on
// the next send without changing the result of an already mined transaction.
func (c *Client) discardSpendingScopes(path string, record *pendingRecord) {
	prefix := filepath.Base(scopeFilePrefix(path))
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		c.cfg.Log.Warn().Err(err).Msg(spendingScopeCleanupMessage)
		return
	}
	for _, entry := range entries {
		name, isScope := strings.CutPrefix(entry.Name(), prefix)
		hash, _, isTemp := strings.Cut(name, ".tmp-")
		if !isScope || !isSpendingHash(hash) || !entry.Type().IsRegular() {
			continue
		}
		if !isTemp && record.candidate(common.HexToHash(hash)) != nil {
			continue
		}
		if err := removeJournal(filepath.Join(filepath.Dir(path), entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			c.cfg.Log.Warn().Err(err).Msg(spendingScopeCleanupMessage)
		}
	}
}

func isSpendingHash(text string) bool {
	return strings.EqualFold(common.HexToHash(text).Hex(), text)
}

// pendingSpendingScope reads the original scope or recovers a legacy
// reservation by exact hash, including earlier prices of this operation.
func (c *Client) pendingSpendingScope(record *pendingRecord, tx *types.Transaction) (*spendingScope, error) {
	scope, err := readSpendingScope(record.path, tx.Hash())
	if scope != nil || err != nil {
		return scope, err
	}
	entries, err := os.ReadDir(filepath.Dir(record.path))
	if err != nil {
		return nil, err
	}
	prefix := filepath.Base(record.path) + "."
	var hasUnverifiedAnchor bool
	for _, entry := range entries {
		name, matchesSigner := strings.CutPrefix(entry.Name(), prefix)
		budget, isBudget := strings.CutSuffix(name, spendingBudgetSuffix)
		if !matchesSigner || !isBudget || !isSpendingHash(budget) {
			continue
		}
		if !entry.Type().IsRegular() {
			return nil, errors.New(invalidSpendingJournal)
		}
		total, err := readSpendingBudget(filepath.Join(filepath.Dir(record.path), entry.Name()))
		if err != nil {
			return nil, err
		}
		candidate := record.candidate(total.LastTransaction)
		if candidate == nil {
			if last := total.LastNonce; last != nil && last.Nonce == tx.Nonce() {
				anchor := record.candidate(last.Anchor)
				// Older reservations could anchor a different payload at the
				// same nonce when the newer signed bytes had not reached disk.
				hasUnverifiedAnchor = hasUnverifiedAnchor || (anchor != nil && sameOperation(anchor, tx))
			}
			continue
		}
		if !sameOperation(candidate, tx) {
			continue
		}
		if total.Gas.Cmp(gasCeiling(candidate)) < 0 || total.Reward.Cmp(candidate.Value()) < 0 {
			return nil, errors.New(invalidSpendingJournal)
		}
		if scope != nil {
			return nil, errors.New(ambiguousSpendingJournal)
		}
		// No legacy file records a reward cap. Repricing keeps the value
		// unchanged and cannot spend more value than was already reserved.
		scope = &spendingScope{Budget: common.HexToHash(budget), GasWei: c.cfg.MaximumGasWei, RewardWei: total.Reward}
	}
	if scope == nil && hasUnverifiedAnchor {
		return nil, errors.New(ambiguousSpendingJournal)
	}
	return scope, nil
}

func sameSpendingScope(a, b *spendingScope) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Budget == b.Budget
}

// Signing can regenerate identical bytes for a candidate still in the history.
// Those bytes retain their original scope and authorization.
func (c *Client) existingSpendingScope(record *pendingRecord, tx *types.Transaction, scope *spendingScope) (*spendingScope, error) {
	existing, err := c.pendingSpendingScope(record, tx)
	if err != nil {
		return nil, err
	}
	if !sameSpendingScope(scope, existing) {
		return nil, errors.New(ambiguousSpendingJournal)
	}
	return existing, nil
}

// Supersession can overwrite the last legacy charge before the new bytes are
// journaled. Pin any ownership that write would otherwise erase.
func (c *Client) preserveLegacySpendingScope(record *pendingRecord, scope *spendingScope) error {
	if record == nil || scope == nil {
		return nil
	}
	total, err := readSpendingBudget(budgetFilename(record.path, scope.Budget))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	previous := record.candidate(total.LastTransaction)
	if previous == nil {
		return nil
	}
	origin, err := c.pendingSpendingScope(record, previous)
	if err != nil {
		return err
	}
	if origin != nil && origin.Budget == scope.Budget {
		return writeSpendingScope(record.path, previous.Hash(), origin)
	}
	return nil
}
