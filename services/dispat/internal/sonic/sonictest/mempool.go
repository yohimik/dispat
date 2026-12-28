//go:build !tinygo

package sonictest

import (
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// nonceTooLowFormat is what a node answers to a transaction whose nonce the sender already used: the next nonce,
// then the transaction's.
const nonceTooLowFormat = "nonce too low: next nonce %d, tx nonce %d"

// mempool holds the nonce and price rules of a real node that the fake skips unless a test turns them on.
type mempool struct {
	// isNonceChecked refuses a transaction whose nonce the sender already used on chain.
	isNonceChecked bool
	// mined is each sender's confirmed nonce: one past the highest nonce mined.
	mined map[common.Address]uint64
	// suggested is the gas price the node suggests; inclusion is the lowest price it mines. Nil means gasPriceWei
	// and no lowest price.
	suggested, inclusion *big.Int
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
		delete(n.txs, earlier.Hash())
		delete(n.mempool.waiting, slot)
		isReplacing = true
	}
	if n.mempool.inclusion != nil && tx.GasFeeCap().Cmp(n.mempool.inclusion) < 0 {
		n.mempool.waiting[slot] = tx
		n.txs[tx.Hash()] = tx
		return true, isReplacing, nil
	}
	return false, isReplacing, nil
}

// confirm records a mined transaction's nonce as used. The caller holds n.mu.
func (n *Node) confirm(from common.Address, tx *types.Transaction) {
	n.mempool.mined[from] = max(n.mempool.mined[from], tx.Nonce()+1)
}
