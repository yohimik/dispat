//go:build !tinygo

package sonictest

import (
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

func batchSpec(partition uint32, attempt uint8) bindings.MarketTypesJobSpec {
	return bindings.MarketTypesJobSpec{Reward: Wei(1), Matches: 1, MaximumMiners: 1, Timeout: 60, Attempt: attempt, Partition: partition,
		ExpiresAt: uint64(time.Now().Add(time.Hour).Unix()), Run: common.HexToHash("0x7e"), Task: common.HexToHash("0x7a"),
		Recipe: common.HexToHash("0x7f"), Policy: common.HexToHash("0x70")}
}

func (n *Node) openBatch(client common.Address, value *big.Int, specs ...bindings.MarketTypesJobSpec) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.apply(call{from: client, to: MarketAddress, value: value, name: "openJobs", args: []any{specs}}, true)
}

// TestOpenJobsBatchesAreFundedExactlyAndFollowTheAttemptRule pins DispatMarketplace.openJobs: the value is
// exactly the batch's rewards, at most 32 jobs, and a partition's next attempt waits for the last to end even
// within one batch.
func TestOpenJobsBatchesAreFundedExactlyAndFollowTheAttemptRule(t *testing.T) {
	n := New()
	client := common.HexToAddress("0xc1")
	n.Fund(client, Wei(100))
	require.ErrorContains(t, n.openBatch(client, Wei(1), batchSpec(0, 1), batchSpec(1, 1)), unfunded)
	require.ErrorContains(t, n.openBatch(client, Wei(3), batchSpec(0, 1), batchSpec(1, 1)), invalidJob)
	require.ErrorContains(t, n.openBatch(client, Wei(2), batchSpec(0, 1), batchSpec(0, 2)), invalidJob)
	require.ErrorContains(t, n.openBatch(client, new(big.Int)), invalidJob)
	many := make([]bindings.MarketTypesJobSpec, maximumBatchSize+1)
	for i := range many {
		many[i] = batchSpec(uint32(i), 1)
	}
	require.ErrorContains(t, n.openBatch(client, Wei(maximumBatchSize+1), many...), invalidJob)
	require.NoError(t, n.openBatch(client, Wei(2), batchSpec(0, 1), batchSpec(1, 1)))
	require.Len(t, n.Jobs(), 2)
	for _, id := range n.Jobs() {
		require.True(t, n.job(id).isFunded(), "each job of a batch is funded in full by the client")
	}
	require.Equal(t, uint64(2), n.reputation.activityOf(client).FundedJobs)
}

// TestDisputeOfAMissingJobIsUnauthorized pins DispatMarketplace.dispute's first check: an empty job has no client.
func TestDisputeOfAMissingJobIsUnauthorized(t *testing.T) {
	n := New()
	n.mu.Lock()
	defer n.mu.Unlock()
	err := n.apply(call{from: common.HexToAddress("0xc1"), to: MarketAddress, value: new(big.Int), name: "dispute",
		args: []any{[32]byte(common.HexToHash("0x404")), common.HexToAddress("0x01"), [32]byte(common.HexToHash("0xe1"))}}, true)
	require.ErrorContains(t, err, unauthorized)
}
