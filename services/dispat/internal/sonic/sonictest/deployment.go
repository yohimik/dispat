//go:build !tinygo

package sonictest

import (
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
)

func deployedWiring() map[string]common.Address {
	return map[string]common.Address{wiringMarketJury: JuryAddress, wiringStakeJury: JuryAddress, wiringStakeMarket: MarketAddress,
		wiringJuryStake: StakeAddress, wiringJuryMarket: MarketAddress, wiringEscrowMarket: MarketAddress, wiringReputationMarket: MarketAddress}
}

// deployedCodes is this build's runtime code at every address of the fake deployment, with the immutables and
// library links its constructors and linker would write, so the deployment check passes on it.
func deployedCodes() map[common.Address][]byte {
	return map[common.Address][]byte{
		MarketAddress:     filledCode(bindings.MarketplaceRuntime, bindings.MarketplaceCode, EscrowAddress, ReputationAddress, StakeAddress, JuryAddress),
		StakeAddress:      filledCode(bindings.StakeRuntime, bindings.StakeCode, MarketAddress),
		JuryAddress:       juryCode,
		EscrowAddress:     filledCode(bindings.EscrowRuntime, bindings.EscrowCode, MarketAddress, TreasuryAddress),
		ReputationAddress: filledCode(bindings.ReputationRuntime, bindings.ReputationCode, MarketAddress),
		SettlementAddress: filledCode(bindings.SettlementRuntime, bindings.SettlementCode, SettlementAddress),
	}
}

// filledCode writes one address into each immutable of a zeroed runtime code, in the order given, and the
// settlement library's address into every link.
func filledCode(runtime string, expected bindings.ExpectedCode, immutables ...common.Address) []byte {
	code := hexutil.MustDecode(runtime)
	for i, ranges := range expected.Immutables {
		for _, span := range ranges {
			copy(code[span.Start:span.Start+span.Length], common.LeftPadBytes(immutables[i].Bytes(), span.Length))
		}
	}
	for _, link := range expected.Links {
		for _, span := range link.Ranges {
			copy(code[span.Start:span.Start+span.Length], SettlementAddress.Bytes())
		}
	}
	return code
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

// Answer makes every read of method at address return values, for a deployment whose constants or wiring are
// not this build's.
func (n *Node) Answer(address common.Address, method string, values ...any) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.answers[answerKey(address, method)] = values
}

func answerKey(address common.Address, method string) string { return address.Hex() + "." + method }
