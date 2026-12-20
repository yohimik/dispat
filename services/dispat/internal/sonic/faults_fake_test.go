//go:build !tinygo

package sonic

import (
	"context"
	"fmt"
	"math/big"
	"os"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

const (
	faultRPCEnv    = "FAULT_RPC"
	faultSignerEnv = "FAULT_KEY"
	challengerEnv  = "FAULT_CHALLENGER_KEY"
	ethCall        = "eth_call"
	ethGetLogs     = "eth_getLogs"
	ethGetBlock    = "eth_getBlockByNumber"
	ethChainID     = "eth_chainId"
)

// faultyWallet is a signer whose every client reaches the fake chain through an endpoint that drops chosen calls.
type faultyWallet struct {
	t       *testing.T
	node    *sonictest.Node
	faults  *sonictest.Faults
	address common.Address
}

func newFaultyWallet(t *testing.T) *faultyWallet {
	t.Helper()
	node := sonictest.New()
	server, faults, err := node.ServeFaults()
	require.NoError(t, err)
	t.Cleanup(server.Close)
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	t.Setenv(faultRPCEnv, server.URL)
	t.Setenv(faultSignerEnv, hexutil.Encode(crypto.FromECDSA(key)))
	address := crypto.PubkeyToAddress(key.PublicKey)
	node.Fund(address, sonictest.Wei(100))
	return &faultyWallet{t: t, node: node, faults: faults, address: address}
}

// open connects a fresh client with an empty journal, so no read is answered from a cache or a cursor.
func (w *faultyWallet) open(ctx context.Context) (*Client, error) {
	return w.openSigner(ctx, faultSignerEnv)
}

func (w *faultyWallet) openSigner(ctx context.Context, signerEnv string) (*Client, error) {
	dir := w.t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		return nil, err
	}
	return NewClient(ctx, Config{Marketplace: sonictest.MarketAddress.Hex(), ChainID: sonictest.ChainID, RPCEnv: faultRPCEnv, SignerEnv: signerEnv, JournalDir: dir, MaximumGasWei: sonictest.Wei(1)})
}

// read opens a fresh client and runs one read with it.
func (w *faultyWallet) read(read func(ctx context.Context, c *Client) error) func() error {
	return func() error {
		ctx := w.t.Context()
		c, err := w.open(ctx)
		if err != nil {
			return err
		}
		defer c.Close()
		return read(ctx, c)
	}
}

// requireEveryDroppedCallFails drops each call of the JSON-RPC method the action makes, one run at a time, and
// requires every run to fail with the endpoint's fault rather than read a missing answer as zero or empty. It
// returns how many calls of the method the action makes.
func (w *faultyWallet) requireEveryDroppedCallFails(t *testing.T, method string, action func() error) int {
	t.Helper()
	for skip := 0; ; skip++ {
		w.faults.Fail(method, skip)
		err := action()
		if !w.faults.IsFired() {
			w.faults.Clear()
			require.NoError(t, err, "%s with no dropped call", method)
			return skip
		}
		require.ErrorContains(t, err, sonictest.FaultMessage, "dropped %s call %d", method, skip)
	}
}

func TestAReadOrEstimateFailureKeepsTheEndpointsCause(t *testing.T) {
	w := newFaultyWallet(t)
	ctx := t.Context()
	w.faults.Fail(ethChainID, 0)
	_, err := w.open(ctx)
	require.EqualError(t, err, rpcConnectionError+": "+sonictest.FaultMessage)
	w.faults.Fail(ethCall, 0)
	_, err = w.open(ctx)
	require.EqualError(t, err, fmt.Sprintf("%s: Sonic contract read failed at %s: %s", invalidContractError, sonictest.MarketAddress.Hex(), sonictest.FaultMessage))
	_, err = NewClient(ctx, Config{Marketplace: sonictest.MarketAddress.Hex(), ChainID: sonictest.ChainID + 1, RPCEnv: faultRPCEnv})
	require.EqualError(t, err, fmt.Sprintf("%s: the endpoint reports chain %d", rpcConnectionError, sonictest.ChainID))
	c, err := w.open(ctx)
	require.NoError(t, err)
	defer c.Close()
	w.faults.Fail(ethCall, 0)
	_, err = c.Account(ctx, "")
	require.ErrorContains(t, err, "Sonic contract read failed at ")
	require.ErrorContains(t, err, sonictest.FaultMessage)
	w.node.Fail("stake.deposit")
	_, err = c.DepositStake(ctx, sonictest.Wei(1))
	require.ErrorIs(t, err, ErrRejectedEstimate)
	require.ErrorContains(t, err, "NotReady()", "the revert reason names what the contract refused")
	require.Empty(t, w.node.Methods())
	t.Setenv(faultRPCEnv, closedEndpoint(t))
	_, err = w.open(ctx)
	require.EqualError(t, err, rpcConnectionError+": "+unansweredEndpointError, "a transport failure is not quoted: its text names the endpoint")
}

// closedEndpoint is the address of a loopback server that no longer listens.
func closedEndpoint(t *testing.T) string {
	t.Helper()
	server, err := sonictest.New().Serve()
	require.NoError(t, err)
	server.Close()
	return server.URL
}

// TestNoDroppedReadIsTakenForAnAnswer runs every read a duty or a command decides on through an endpoint that
// drops each of its calls in turn: a pool, a stake, a case or a turnout read from a missing answer would stake,
// claim, vote or refund on numbers the chain never gave.
func TestNoDroppedReadIsTakenForAnAnswer(t *testing.T) {
	w := newFaultyWallet(t)
	id := common.HexToHash("0x0b0e")
	created := w.ruledCase(id)
	lock := sonictest.Wei(1)
	reads := []struct {
		name    string
		methods []string
		read    func(ctx context.Context, c *Client) error
	}{
		{"stake status", []string{ethCall}, func(ctx context.Context, c *Client) error {
			_, err := c.StakeStatus(ctx, "")
			return err
		}},
		{"juror pool", []string{ethCall, ethGetLogs, ethGetBlock}, func(ctx context.Context, c *Client) error {
			_, err := c.JurorPool(ctx)
			return err
		}},
		{"turnout", []string{ethCall, ethGetLogs, ethGetBlock}, func(ctx context.Context, c *Client) error {
			_, err := c.Turnout(ctx)
			return err
		}},
		{"seats", []string{ethCall}, func(ctx context.Context, c *Client) error {
			_, err := c.Seats(ctx, id, 0)
			return err
		}},
		{"fresh tickets", []string{ethCall}, func(ctx context.Context, c *Client) error {
			_, err := c.FreshTickets(ctx, id, 1, w.address.Hex(), big.NewInt(1))
			return err
		}},
		{"best tickets", []string{ethCall}, func(ctx context.Context, c *Client) error {
			_, err := c.BestTickets(ctx, id, 0, lock, 1)
			return err
		}},
		{"pool capacity", []string{ethCall}, func(ctx context.Context, c *Client) error {
			_, err := c.PoolCapacity(ctx, CapacityRequest{FeeWei: lock, CreatedBlock: created})
			return err
		}},
		{"releasable bond", []string{ethCall}, func(ctx context.Context, c *Client) error {
			_, err := c.ReleasableBond(ctx)
			return err
		}},
		{"reservation", []string{ethCall}, func(ctx context.Context, c *Client) error {
			_, err := c.Reservation(ctx, id)
			return err
		}},
		{"lockable bond", []string{ethCall}, func(ctx context.Context, c *Client) error {
			_, err := c.LockableBond(ctx, "")
			return err
		}},
		{"bond before", []string{ethCall}, func(ctx context.Context, c *Client) error {
			_, err := c.BondBefore(ctx, "", created)
			return err
		}},
		{"opened cases", []string{ethGetLogs}, func(ctx context.Context, c *Client) error {
			_, err := c.OpenedCases(ctx, 0, created+100)
			return err
		}},
		{"seeded cases", []string{ethGetLogs}, func(ctx context.Context, c *Client) error {
			_, err := c.SeededCases(ctx, 0, created+100)
			return err
		}},
		{"announcements", []string{ethGetLogs}, func(ctx context.Context, c *Client) error {
			_, err := c.Announcements(ctx, id, 0, created+100)
			return err
		}},
		{"revealed votes", []string{ethGetLogs}, func(ctx context.Context, c *Client) error {
			_, err := c.RevealedVotes(ctx, id, 0, created+100)
			return err
		}},
		{"block time and block at", []string{ethGetBlock}, func(ctx context.Context, c *Client) error {
			at, err := c.BlockTime(ctx, created)
			if err != nil {
				return err
			}
			_, err = c.BlockAt(ctx, at, created)
			return err
		}},
		{"balance", []string{"eth_getBalance"}, func(ctx context.Context, c *Client) error {
			_, err := c.Balance(ctx)
			return err
		}},
		{"challenge end and stake for", []string{ethCall}, func(ctx context.Context, c *Client) error {
			if _, err := c.ChallengeEnd(ctx, id); err != nil {
				return err
			}
			_, err := c.StakeFor(ctx, id, 0)
			return err
		}},
		{"commitments and contribution", []string{ethCall}, func(ctx context.Context, c *Client) error {
			if _, err := c.Commitments(ctx, id); err != nil {
				return err
			}
			if _, err := c.ActiveMiners(ctx, id); err != nil {
				return err
			}
			_, err := c.Contribution(ctx, id)
			return err
		}},
	}
	for _, read := range reads {
		t.Run(read.name, func(t *testing.T) {
			for _, method := range read.methods {
				require.Positive(t, w.requireEveryDroppedCallFails(t, method, w.read(read.read)), "%s makes %s calls", read.name, method)
			}
		})
	}
}

// ruledCase places a challenged bonded job of the wallet whose first jury, the wallet itself, has ruled, and
// returns the block the job was created in.
func (w *faultyWallet) ruledCase(id common.Hash) uint64 {
	t := w.t
	ctx := t.Context()
	c, err := w.open(ctx)
	require.NoError(t, err)
	defer c.Close()
	w.node.Bond(w.address, sonictest.Wei(6))
	miners := []common.Address{common.HexToAddress("0x01"), common.HexToAddress("0x02")}
	for _, miner := range miners {
		w.node.Deposit(miner, sonictest.Wei(100))
	}
	w.node.AddJob(sonictest.JobOptions{ID: id, Client: common.HexToAddress("0xc1"), Miners: miners, Reward: (*hexutil.Big)(sonictest.Wei(2)), Status: sonictest.StatusChallengeable, Result: common.HexToHash("0xbad"), DisclosedAgo: 60})
	created, err := c.CreatedBlock(ctx, id)
	require.NoError(t, err)
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	t.Setenv(challengerEnv, hexutil.Encode(crypto.FromECDSA(key)))
	w.node.Fund(crypto.PubkeyToAddress(key.PublicKey), sonictest.Wei(100))
	challenger, err := w.openSigner(ctx, challengerEnv)
	require.NoError(t, err)
	defer challenger.Close()
	_, err = challenger.Challenge(ctx, id)
	require.NoError(t, err)
	w.node.Mine(6)
	_, err = c.Draw(ctx, id)
	require.NoError(t, err)
	current, err := c.Case(ctx, id)
	require.NoError(t, err)
	tickets, err := c.BestTickets(ctx, id, 0, new(big.Int).Mul(current.Fee, big.NewInt(11)), 5)
	require.NoError(t, err)
	for _, ticket := range tickets {
		_, err = c.ClaimSeat(ctx, id, ticket)
		require.NoError(t, err)
	}
	w.node.Rewind(3601)
	_, err = c.SeatJury(ctx, id)
	require.NoError(t, err)
	_, err = c.CommitVote(ctx, id, 0, common.HexToHash("0x900d"))
	require.NoError(t, err)
	w.node.Rewind(3661)
	_, err = c.RevealVote(ctx, id)
	require.NoError(t, err)
	w.node.Rewind(3601)
	_, err = c.Rule(ctx, id)
	require.NoError(t, err)
	return created
}
