//go:build !tinygo

package sonictest

import (
	"slices"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

// The wiring each contract reports, as the deploy script checks it.
const (
	wiringMarketJury       = "marketplace.jury"
	wiringStakeJury        = "stake.jury"
	wiringStakeMarket      = "stake.marketplace"
	wiringJuryStake        = "jury.stake"
	wiringJuryMarket       = "jury.marketplace"
	wiringEscrowMarket     = "escrow.marketplace"
	wiringReputationMarket = "reputation.marketplace"
	addressWordBytes       = 32
)

func deployedWiring() map[string]common.Address {
	return map[string]common.Address{wiringMarketJury: JuryAddress, wiringStakeJury: JuryAddress, wiringStakeMarket: MarketAddress,
		wiringJuryStake: StakeAddress, wiringJuryMarket: MarketAddress, wiringEscrowMarket: MarketAddress, wiringReputationMarket: MarketAddress}
}

// deployedCodes is a marketplace linked to this build's DispatBondedSettlement and a jury whose hash the vault pins.
func deployedCodes() map[common.Address][]byte {
	settlement := hexutil.MustDecode(bindings.SettlementRuntime)
	copy(settlement[bindings.SettlementAddressOffset+addressWordBytes-common.AddressLength:], SettlementAddress.Bytes())
	market := make([]byte, slices.Max(bindings.SettlementLinkOffsets)+common.AddressLength)
	for _, offset := range bindings.SettlementLinkOffsets {
		copy(market[offset:], SettlementAddress.Bytes())
	}
	return map[common.Address][]byte{MarketAddress: market, SettlementAddress: settlement, JuryAddress: juryCode}
}

// Rewire makes one contract report another address for a peer ("stake.jury", "jury.marketplace", ...), for a
// deployment whose wiring is wrong.
func (n *Node) Rewire(link string, address common.Address) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.wiring[link] = address
}

// SetCode replaces an address's runtime code, for a jury or a library that is not the one this build pins.
func (n *Node) SetCode(address common.Address, code []byte) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.codes[address] = code
}
