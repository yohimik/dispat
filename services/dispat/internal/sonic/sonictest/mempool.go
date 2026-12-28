//go:build !tinygo

package sonictest

import (
	"errors"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// nonceTooLowFormat is what a node answers to a transaction whose nonce the sender already used: the next nonce,
// then the transaction's.
const nonceTooLowFormat = "nonce too low: next nonce %d, tx nonce %d"

const (
	dynamicReplacementUnderpriced = "replacement transaction underpriced"
	priceBumpPercent              = 10
	fullPricePercent              = 100
)

// mempool holds the nonce and price rules of a real node that the fake skips unless a test turns them on.
type mempool struct {
	// isNonceChecked refuses a transaction whose nonce the sender already used on chain.
	isNonceChecked bool
	// mined is each sender's confirmed nonce: one past the highest nonce mined.
	mined map[common.Address]uint64
	// suggested is the gas price the node suggests; inclusion is the lowest price it mines. Nil means gasPriceWei
	// and no lowest price.
	suggested, inclusion *big.Int
	// A base fee enables dynamic fees. The suggested tip is also the minimum tip that the fake mines.
	baseFee, suggestedTip *big.Int
	// waiting holds the signed transactions priced below inclusion, by sender and nonce, until a transaction of the
	// same sender and nonce priced at or above it replaces them.
	waiting map[nonceSlot]*types.Transaction
}

// nonceSlot is one nonce of one sender.
type nonceSlot struct {
	from  common.Address
	nonce uint64
}

func newMempool() mempool {
	return mempool{mined: map[common.Address]uint64{}, waiting: map[nonceSlot]*types.Transaction{}}
}

// CheckNonces makes the node refuse a transaction whose nonce the sender already used on chain, as a real node
// answers it "nonce too low", and never mine such a transaction again.
func (n *Node) CheckNonces() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.mempool.isNonceChecked = true
}

// SetGasPrice sets the gas price the node suggests from now on.
func (n *Node) SetGasPrice(wei *big.Int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.mempool.suggested = new(big.Int).Set(wei)
}

// SetInclusionPrice sets the lowest gas price the node mines from now on, as a price spike does: a transaction
// priced below it waits in the mempool, known by its hash and without a receipt, until a transaction of the same
// sender and nonce priced at or above it replaces it.
func (n *Node) SetInclusionPrice(wei *big.Int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.mempool.inclusion = new(big.Int).Set(wei)
}

// SetDynamicFees enables dynamic fees and sets the base fee and suggested tip for subsequent requests.
func (n *Node) SetDynamicFees(baseFeeWei, tipWei *big.Int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.mempool.baseFee = new(big.Int).Set(baseFeeWei)
	n.mempool.suggestedTip = new(big.Int).Set(tipWei)
}

// Submit hands a signed transaction to the node as another machine with the same key would.
func (n *Node) Submit(tx *types.Transaction) (common.Hash, error) {
	return (&ethService{n}).sendTransaction(tx)
}

// suggestedPrice is the gas price the node suggests. The caller holds n.mu.
func (n *Node) suggestedPrice() *big.Int {
	if n.mempool.suggested == nil {
		return big.NewInt(gasPriceWei)
	}
	return new(big.Int).Set(n.mempool.suggested)
}

// admitTransaction applies the nonce and price rules to a signed transaction before the node takes it. It reports
// whether the transaction waits in the mempool, and whether it replaces one that waited there, whose nonce the
// pending count already holds. The caller holds n.mu.
func (n *Node) admitTransaction(tx *types.Transaction, from common.Address) (isWaiting, isReplacing bool, err error) {
	if next := n.mempool.mined[from]; n.mempool.isNonceChecked && tx.Nonce() < next {
		return false, false, fmt.Errorf(nonceTooLowFormat, next, tx.Nonce())
	}
	slot := nonceSlot{from, tx.Nonce()}
	if earlier, isWaiting := n.mempool.waiting[slot]; isWaiting {
		if n.mempool.baseFee != nil && earlier.Type() == types.DynamicFeeTxType && tx.Hash() != earlier.Hash() &&
			(!isFeeBumped(earlier.GasFeeCap(), tx.GasFeeCap()) || !isFeeBumped(earlier.GasTipCap(), tx.GasTipCap())) {
			return false, false, errors.New(dynamicReplacementUnderpriced)
		}
		delete(n.txs, earlier.Hash())
		delete(n.mempool.waiting, slot)
		isReplacing = true
	}
	if n.mempool.isBelowInclusionPrice(tx) {
		n.mempool.waiting[slot] = tx
		n.txs[tx.Hash()] = tx
		return true, isReplacing, nil
	}
	return false, isReplacing, nil
}

// isFeeBumped requires a strictly higher fee and a bump of at least the node's percentage, rounded down.
func isFeeBumped(previous, next *big.Int) bool {
	threshold := new(big.Int).Mul(previous, big.NewInt(fullPricePercent+priceBumpPercent))
	threshold.Quo(threshold, big.NewInt(fullPricePercent))
	return next.Cmp(previous) > 0 && next.Cmp(threshold) >= 0
}

// isBelowInclusionPrice checks the offered price against the fake's mining threshold.
func (m *mempool) isBelowInclusionPrice(tx *types.Transaction) bool {
	price := tx.GasFeeCap()
	if m.baseFee != nil && tx.Type() == types.DynamicFeeTxType {
		tip, err := tx.EffectiveGasTip(m.baseFee)
		if err != nil || tip.Cmp(m.suggestedTip) < 0 {
			return true
		}
		price = new(big.Int).Add(m.baseFee, tip)
	}
	return m.inclusion != nil && price.Cmp(m.inclusion) < 0
}

// confirm records a mined transaction's nonce as used. The caller holds n.mu.
func (n *Node) confirm(from common.Address, tx *types.Transaction) {
	n.mempool.mined[from] = max(n.mempool.mined[from], tx.Nonce()+1)
}
