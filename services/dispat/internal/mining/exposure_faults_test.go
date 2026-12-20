//go:build !tinygo && !windows

package mining

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

// TestAnUnreadExposureRefusesTheJob: the exposure bound decides whether a miner locks stake for a client, so a
// chain without the journal, or a dropped read of the head or of an entry's block time, refuses the job rather than
// counting the client's earlier rewards as none.
func TestAnUnreadExposureRefusesTheJob(t *testing.T) {
	f := newBondedFake(t)
	market, _ := f.minerMarket("MINER", false)
	ctx := t.Context()
	ledger := newExposureLedger(bondedCaps{exposureMultiple: defaultClientExposureMultiple}, zerolog.Nop())
	offer := bondedOffer("2 S")
	offer.ClientWallet, offer.DependableJurorBondWei = "0x00000000000000000000000000000000000000c1", sonictest.Wei(3520)
	require.EqualError(t, ledger.admit(ctx, &roundChain{}, "0x01", offer), exposureJournalError)
	require.EqualError(t, ledger.commit(ctx, &roundChain{}, "0x01"), exposureJournalError)

	first, second := common.BigToHash(big.NewInt(0x5001)).Hex(), common.BigToHash(big.NewInt(0x5002)).Hex()
	require.NoError(t, ledger.admit(ctx, market, first, offer))
	require.Positive(t, f.requireEveryDroppedCallFails("eth_getBlockByNumber", func() error { return ledger.commit(ctx, market, first) }))
	require.Positive(t, f.requireEveryDroppedCallFails("eth_getBlockByNumber", func() error {
		if err := ledger.admit(ctx, market, second, offer); err != nil {
			return err
		}
		ledger.release(second)
		return nil
	}), "the committed entry's block time is read to keep or prune it")
	require.Empty(t, ledger.pending)
}
