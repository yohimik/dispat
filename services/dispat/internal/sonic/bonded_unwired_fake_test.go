//go:build !tinygo

package sonic

import (
	"context"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

// A marketplace deployed without its stake vault and jury (a pinned-only deployment) has no vault or jury operation:
// each is refused by name before anything is read from or sent to the missing contracts. The marketplace's own
// bonded entry points are left to the marketplace to refuse.
func TestEveryBondedOperationRefusesAMarketplaceWithoutBondedContracts(t *testing.T) {
	node, url := fakeChain(t)
	node.Rewire("marketplace.jury", common.Address{})
	client, _ := fakeWallet(t, node, url, "PINNED")
	ctx := WithBudget(t.Context(), common.Hash{7}.Hex(), sonictest.Wei(50))
	id, wallet, one := [32]byte{1}, common.Address{9}.Hex(), big.NewInt(1)
	operations := map[string]func(context.Context) error{
		"StakeStatus":            func(ctx context.Context) error { _, err := client.StakeStatus(ctx, wallet); return err },
		"DepositStake":           func(ctx context.Context) error { _, err := client.DepositStake(ctx, one); return err },
		"RequestStakeWithdrawal": func(ctx context.Context) error { _, err := client.RequestStakeWithdrawal(ctx, one); return err },
		"WithdrawStake":          func(ctx context.Context) error { _, err := client.WithdrawStake(ctx, wallet); return err },
		"SetJurorBond":           func(ctx context.Context) error { _, err := client.SetJurorBond(ctx, one); return err },
		"ReleaseJurorBond":       func(ctx context.Context) error { _, err := client.ReleaseJurorBond(ctx); return err },
		"TotalBondedBefore":      func(ctx context.Context) error { _, err := client.TotalBondedBefore(ctx, 1); return err },
		"LockableBond":           func(ctx context.Context) error { _, err := client.LockableBond(ctx, wallet); return err },
		"BondBefore":             func(ctx context.Context) error { _, err := client.BondBefore(ctx, wallet, 1); return err },
		"Challenge":              func(ctx context.Context) error { _, err := client.Challenge(ctx, id); return err },
		"Appeal":                 func(ctx context.Context) error { _, err := client.Appeal(ctx, id); return err },
		"Draw":                   func(ctx context.Context) error { _, err := client.Draw(ctx, id); return err },
		"Rule":                   func(ctx context.Context) error { _, err := client.Rule(ctx, id); return err },
		"CloseCase":              func(ctx context.Context) error { _, err := client.CloseCase(ctx, id); return err },
		"Case":                   func(ctx context.Context) error { _, err := client.Case(ctx, id); return err },
		"JuryRound":              func(ctx context.Context) error { _, err := client.JuryRound(ctx, id, 0); return err },
		"Seats":                  func(ctx context.Context) error { _, err := client.Seats(ctx, id, 0); return err },
		"BestTickets":            func(ctx context.Context) error { _, err := client.BestTickets(ctx, id, 0, one, 5); return err },
		"ClaimSeat":              func(ctx context.Context) error { _, err := client.ClaimSeat(ctx, id, 0); return err },
		"SeatJury":               func(ctx context.Context) error { _, err := client.SeatJury(ctx, id); return err },
		"CommitVote":             func(ctx context.Context) error { _, err := client.CommitVote(ctx, id, 0, [32]byte{2}); return err },
		"SeededCases":            func(ctx context.Context) error { _, err := client.SeededCases(ctx, 0, 1); return err },
		"OpenedCases":            func(ctx context.Context) error { _, err := client.OpenedCases(ctx, 0, 1); return err },
		"RevealedVotes":          func(ctx context.Context) error { _, err := client.RevealedVotes(ctx, id, 0, 1); return err },
		"JurorPool":              func(ctx context.Context) error { _, err := client.JurorPool(ctx); return err },
		"Turnout":                func(ctx context.Context) error { _, err := client.Turnout(ctx); return err },
	}
	for name, operation := range operations {
		require.EqualError(t, operation(ctx), bondedContractsError, name)
	}
	require.Empty(t, node.Methods(), "nothing was sent")
}
