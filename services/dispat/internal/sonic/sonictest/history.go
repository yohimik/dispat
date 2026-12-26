//go:build !tinygo

package sonictest

import (
	"errors"

	"github.com/ethereum/go-ethereum/common/hexutil"
)

// prunedStateError is what a node that keeps no archive answers for state at an earlier block.
const prunedStateError = "missing trie node: historical state not available"

// pastState is how the node answers state read at an earlier block than its head.
type pastState struct {
	// deployedAt is the block the contracts were created in: their code read at an earlier block is empty.
	deployedAt uint64
	// isPruned refuses every state read at an earlier block, as a node that keeps no archive.
	isPruned bool
}

// SetDeployedAt makes the contracts appear in the block: their code read at an earlier block is empty.
func (n *Node) SetDeployedAt(block uint64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.history.deployedAt = block
}

// PrunePastState makes the node refuse, or again serve, state read at an earlier block than its head.
func (n *Node) PrunePastState(isPruned bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.history.isPruned = isPruned
}

// codeAt answers eth_getCode at a block tag, under the lock.
func (n *Node) codeAt(code hexutil.Bytes, tag string) (hexutil.Bytes, error) {
	number, err := parseBlock(tag, n.head)
	switch {
	case err != nil:
		return nil, err
	case number < n.head && n.history.isPruned:
		return nil, errors.New(prunedStateError)
	case number < n.history.deployedAt:
		return hexutil.Bytes{}, nil
	}
	return code, nil
}
