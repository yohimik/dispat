//go:build !tinygo

package sonictest

import (
	"context"
	"errors"
	"math/big"
	"slices"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
)

const (
	// InsufficientFundsMessage is what a node answers to a rejected transaction: it was never mined.
	InsufficientFundsMessage = "insufficient funds for gas * price + value"
	// outOfGasReason is the reason a broken transaction's failed receipt reports: no state changed.
	outOfGasReason = "out of gas"
)

// Transaction is one signed transaction the node mined, applied or reverted, or one it holds.
type Transaction struct {
	Hash   common.Hash
	Block  uint64
	From   common.Address
	Method string
	// Jobs are the job ids the call names: its first bytes32 argument, or every id of a batch.
	Jobs       []common.Hash
	IsReverted bool
	// Reason is the revert reason of a reverted transaction, such as "InvalidJob()".
	Reason string
	// IsEstimate marks a held sender waiting at its estimate: nothing is signed yet.
	IsEstimate bool
}

// holdKey is a "contract.method" of one sender.
type holdKey struct {
	method string
	from   common.Address
}

// heldTransaction is a signed transaction the node accepted and keeps out of every block until released.
type heldTransaction struct {
	tx     *types.Transaction
	call   call
	record Transaction
}

// gate is a sender's estimate of a method waiting until released: the sender has not signed anything yet.
type gate struct {
	open    chan struct{}
	waiting []Transaction
}

// settlementControls are the holds and breaks a test puts on single transactions.
type settlementControls struct {
	// mined lists every signed transaction the node mined, oldest first.
	mined []Transaction
	// holdingTransactions keeps a sender's transactions of a method in the mempool; held are those it keeps.
	holdingTransactions map[holdKey]bool
	held                []heldTransaction
	// gates stop a sender's estimates of a method until released, before it signs.
	gates map[holdKey]*gate
	// rejecting answers a sender's next transaction of a method with InsufficientFundsMessage, unmined.
	rejecting map[holdKey]bool
	// reverting mines a sender's next transaction of a method with a failed receipt and no state change.
	reverting map[holdKey]bool
	// isFilling lands every transaction of a release in the one block the release opened.
	isFilling bool
	// clockBehind is how many seconds the chain's clock, every block timestamp and deadline check, runs behind
	// the wall clock.
	clockBehind uint64
	// logQueries counts the eth_getLogs requests answered.
	logQueries int
}

func newSettlementControls() settlementControls {
	return settlementControls{holdingTransactions: map[holdKey]bool{}, gates: map[holdKey]*gate{}, rejecting: map[holdKey]bool{}, reverting: map[holdKey]bool{}}
}

// jobsOf reads the job ids a call names.
func jobsOf(c call) []common.Hash {
	if len(c.args) == 0 {
		return nil
	}
	switch first := c.args[0].(type) {
	case [32]byte:
		return []common.Hash{first}
	case [][32]byte:
		ids := make([]common.Hash, len(first))
		for i, id := range first {
			ids[i] = id
		}
		return ids
	}
	return nil
}

func (n *Node) methodName(c call) string { return n.contractName(c.to) + "." + c.name }

// openBlock mines the block a transaction lands in, unless a release fills one block with several.
func (n *Node) openBlock() {
	if !n.controls.isFilling {
		n.advance()
	}
}

// HoldTransactions keeps every transaction of the "contract.method" from the sender out of the blocks until
// Release, as a mempool that has not included it yet: its hash is known, its receipt is not.
func (n *Node) HoldTransactions(method string, from common.Address) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.controls.holdingTransactions[holdKey{method, from}] = true
}

// HoldEstimates stops every estimate of the "contract.method" from the sender until Release, as a sender that
// stalls before it signs: once released, the estimate reads the chain as it is then.
func (n *Node) HoldEstimates(method string, from common.Address) {
	n.mu.Lock()
	defer n.mu.Unlock()
	key := holdKey{method, from}
	if n.controls.gates[key] == nil {
		n.controls.gates[key] = &gate{open: make(chan struct{})}
	}
}

// Held lists the transactions the node holds and the senders waiting at a held estimate.
func (n *Node) Held() []Transaction {
	n.mu.Lock()
	defer n.mu.Unlock()
	var held []Transaction
	for _, h := range n.controls.held {
		held = append(held, h.record)
	}
	for _, g := range n.controls.gates {
		held = append(held, g.waiting...)
	}
	return held
}

// Release ends every hold of the senders: their waiting estimates go on, and their held transactions land
// together in one new block, the senders' in the order given and each sender's in the order it sent them.
func (n *Node) Release(senders []common.Address) []Transaction {
	n.mu.Lock()
	defer n.mu.Unlock()
	for key, g := range n.controls.gates {
		if slices.Contains(senders, key.from) {
			close(g.open)
			delete(n.controls.gates, key)
		}
	}
	for key := range n.controls.holdingTransactions {
		if slices.Contains(senders, key.from) {
			delete(n.controls.holdingTransactions, key)
		}
	}
	var landing, kept []heldTransaction
	for _, h := range n.controls.held {
		if slices.Contains(senders, h.record.From) {
			landing = append(landing, h)
		} else {
			kept = append(kept, h)
		}
	}
	n.controls.held = kept
	if len(landing) == 0 {
		return nil
	}
	slices.SortStableFunc(landing, func(a, b heldTransaction) int {
		return slices.Index(senders, a.record.From) - slices.Index(senders, b.record.From)
	})
	n.advance()
	n.controls.isFilling = true
	defer func() { n.controls.isFilling = false }()
	var mined []Transaction
	for _, h := range landing {
		// A held transaction refused for another reason than a revert is dropped, as a mempool evicts it.
		if record, err := n.mine(h.tx, h.call, h.record); err == nil {
			mined = append(mined, record)
		}
	}
	return mined
}

// RejectNext answers the sender's next transaction of the "contract.method" with InsufficientFundsMessage: it is
// never mined and the job stays as it was.
func (n *Node) RejectNext(method string, from common.Address) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.controls.rejecting[holdKey{method, from}] = true
}

// RevertNext mines the sender's next transaction of the "contract.method" with a failed receipt, as one that ran
// out of gas: the job stays as it was.
func (n *Node) RevertNext(method string, from common.Address) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.controls.reverting[holdKey{method, from}] = true
}

// SettleAs accepts an open job with the digest and pays nobody, as a settlement of another result the clients
// under test did not see: every later accept of the job reverts.
func (n *Node) SettleAs(id, digest common.Hash) {
	n.mu.Lock()
	defer n.mu.Unlock()
	job := n.job(id)
	job.Status, job.Result, job.SettledAt = StatusAccepted, digest, n.now()
}

// SetClockBehind makes the chain's clock run the seconds behind the wall clock from now on, as a node whose own
// clock runs ahead of the chain's block timestamps sees it.
func (n *Node) SetClockBehind(seconds uint64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.controls.clockBehind = seconds
}

// LogQueries counts the eth_getLogs requests the node answered.
func (n *Node) LogQueries() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.controls.logQueries
}

// Transactions lists every signed transaction the node mined, applied or reverted, oldest first.
func (n *Node) Transactions() []Transaction {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]Transaction(nil), n.controls.mined...)
}

// awaitEstimate waits while the sender's estimate of the call is held; the caller holds n.mu, which is released
// while it waits and held again when this returns.
func (n *Node) awaitEstimate(ctx context.Context, c call) error {
	key := holdKey{n.methodName(c), c.from}
	g := n.controls.gates[key]
	if g == nil {
		return nil
	}
	waiting := Transaction{From: c.from, Method: key.method, Jobs: jobsOf(c), IsEstimate: true}
	g.waiting = append(g.waiting, waiting)
	n.mu.Unlock()
	var err error
	select {
	case <-g.open:
	case <-ctx.Done():
		err = ctx.Err()
	}
	n.mu.Lock()
	g.waiting = slices.DeleteFunc(g.waiting, func(t Transaction) bool { return t.From == waiting.From && t.Method == waiting.Method })
	return err
}

// submit takes a signed transaction: it rejects, holds or mines it. The caller holds n.mu.
func (n *Node) submit(tx *types.Transaction, c call) (common.Hash, error) {
	key := holdKey{n.methodName(c), c.from}
	if n.controls.rejecting[key] {
		delete(n.controls.rejecting, key)
		return common.Hash{}, errors.New(InsufficientFundsMessage)
	}
	isWaiting, isReplacing, err := n.admitTransaction(tx, c.from)
	if err != nil {
		return common.Hash{}, err
	}
	// A transaction that replaces one waiting in the mempool takes its nonce, which the pending count holds.
	count := func() {
		if !isReplacing {
			n.nonces[c.from]++
		}
	}
	record := Transaction{Hash: tx.Hash(), From: c.from, Method: key.method, Jobs: jobsOf(c)}
	if isWaiting {
		count()
		return record.Hash, nil
	}
	if n.controls.holdingTransactions[key] {
		count()
		n.txs[record.Hash] = tx
		n.controls.held = append(n.controls.held, heldTransaction{tx: tx, call: c, record: record})
		return record.Hash, nil
	}
	if _, err := n.mine(tx, c, record); err != nil {
		return common.Hash{}, err
	}
	count()
	return record.Hash, nil
}

// mine applies a signed transaction in a block, or mines it reverted when its execution reverts, and records it.
// Any other refusal, such as a balance short of the value, leaves it unmined.
func (n *Node) mine(tx *types.Transaction, c call, record Transaction) (Transaction, error) {
	status := types.ReceiptStatusSuccessful
	if err := n.applyMined(c, record.Method); err != nil {
		if !strings.HasPrefix(err.Error(), revertedPrefix) {
			return record, err
		}
		// A chain mines a transaction whose execution reverts, as one another sender's transaction overtook since
		// its estimate: its nonce is used and its receipt failed.
		status = types.ReceiptStatusFailed
		record.IsReverted, record.Reason = true, strings.TrimPrefix(err.Error(), revertedPrefix+": ")
		n.openBlock()
	}
	n.txs[record.Hash] = tx
	n.confirm(c.from, tx)
	record.Block = n.head
	n.controls.mined = append(n.controls.mined, record)
	block := new(big.Int).SetUint64(n.head)
	receipt := &types.Receipt{TxHash: record.Hash, Status: status, BlockNumber: block, BlockHash: crypto.Keccak256Hash(block.Bytes()), Logs: []*types.Log{}, Type: tx.Type()}
	if n.withholding != "" && status == types.ReceiptStatusSuccessful && n.sent[len(n.sent)-1].Method == n.withholding {
		n.withheld[record.Hash] = receipt
		return record, nil
	}
	n.receipts[record.Hash] = receipt
	return record, nil
}

// applyMined applies the call, unless the test broke the sender's next transaction of the method.
func (n *Node) applyMined(c call, method string) error {
	key := holdKey{method, c.from}
	if n.controls.reverting[key] {
		delete(n.controls.reverting, key)
		return reverted(outOfGasReason)
	}
	return n.apply(c, true)
}

func (s *adminService) HoldTransactions(method string, from common.Address) {
	s.n.HoldTransactions(method, from)
}

func (s *adminService) HoldEstimates(method string, from common.Address) {
	s.n.HoldEstimates(method, from)
}

func (s *adminService) Held() []Transaction { return s.n.Held() }

func (s *adminService) Release(senders []common.Address) []Transaction { return s.n.Release(senders) }

func (s *adminService) RejectNext(method string, from common.Address) { s.n.RejectNext(method, from) }

func (s *adminService) RevertNext(method string, from common.Address) { s.n.RevertNext(method, from) }

func (s *adminService) SettleAs(id, digest common.Hash) { s.n.SettleAs(id, digest) }

func (s *adminService) Transactions() []Transaction { return s.n.Transactions() }

func (s *adminService) SetClockBehind(seconds uint64) { s.n.SetClockBehind(seconds) }

func (s *adminService) LogQueries() int { return s.n.LogQueries() }
