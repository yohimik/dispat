//go:build !tinygo && !windows

package sonic

import (
	"context"
	"encoding/json"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

const (
	stuckSignerEnv  = "STUCK_KEY"
	stuckClientEnv  = "STUCK_CLIENT_KEY"
	stuckDirectEnv  = "STUCK_RPC_DIRECT"
	stuckFaultyEnv  = "STUCK_RPC_FAULTY"
	sendRawMethod   = "eth_sendRawTransaction"
	stuckGasLimit   = 60000
	stuckPriceWei   = 10
	spikedPriceWei  = 20
	shortSendWait   = 1500 * time.Millisecond
	stuckBudgetName = "run"
)

// stuckSigner is one key on the fake chain, reachable directly and through an endpoint that drops chosen calls, so
// two machines with one key, or one machine whose broadcast was lost, can be played.
type stuckSigner struct {
	t       *testing.T
	node    *sonictest.Node
	faults  *sonictest.Faults
	address common.Address
}

func newStuckSigner(t *testing.T) *stuckSigner {
	t.Helper()
	node := sonictest.New()
	direct, err := node.Serve()
	require.NoError(t, err)
	t.Cleanup(direct.Close)
	faulty, faults, err := node.ServeFaults()
	require.NoError(t, err)
	t.Cleanup(faulty.Close)
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	t.Setenv(stuckSignerEnv, hexutil.Encode(crypto.FromECDSA(key)))
	t.Setenv(stuckDirectEnv, direct.URL)
	t.Setenv(stuckFaultyEnv, faulty.URL)
	address := crypto.PubkeyToAddress(key.PublicKey)
	node.Fund(address, sonictest.Wei(100))
	return &stuckSigner{t: t, node: node, faults: faults, address: address}
}

// machine connects a client of the signer with a journal of its own through the endpoint named by rpcEnv.
func (s *stuckSigner) machine(rpcEnv string, maximumGasWei *big.Int) *Client {
	s.t.Helper()
	return s.machineAs(rpcEnv, stuckSignerEnv, maximumGasWei)
}

// machineAs is machine for the key in signerEnv.
func (s *stuckSigner) machineAs(rpcEnv, signerEnv string, maximumGasWei *big.Int) *Client {
	s.t.Helper()
	dir := s.t.TempDir()
	require.NoError(s.t, os.Chmod(dir, 0700))
	c, err := NewClient(s.t.Context(), Config{Marketplace: sonictest.MarketAddress.Hex(), ChainID: sonictest.ChainID, RPCEnv: rpcEnv, SignerEnv: signerEnv,
		JournalDir: dir, MaximumGasWei: maximumGasWei})
	require.NoError(s.t, err)
	s.t.Cleanup(c.Close)
	return c
}

// journal lists the signer's pending and replaced files.
func journal(t *testing.T, c *Client) []string {
	t.Helper()
	files, err := filepath.Glob(pendingFile(t, c) + "*")
	require.NoError(t, err)
	var names []string
	for _, file := range files {
		if filepath.Ext(file) != ".lock" && filepath.Ext(file) != ".budget" {
			names = append(names, filepath.Base(file))
		}
	}
	return names
}

func shortContext(t *testing.T, ctx context.Context) context.Context {
	t.Helper()
	short, cancel := context.WithTimeout(ctx, shortSendWait)
	t.Cleanup(cancel)
	return short
}

func readTransaction(t *testing.T, path string) *types.Transaction {
	t.Helper()
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	tx := new(types.Transaction)
	require.NoError(t, tx.UnmarshalBinary(raw))
	return tx
}

// TestAJournaledTransactionWhoseNonceAnotherMachineUsedIsDropped is sequence 1 of C-F2: one key on two machines.
// Machine B signs a deposit whose broadcast is lost; machine A uses the same nonce. B's journaled deposit can never
// be mined: B drops it with a warning, tells the caller, sends nothing by itself, and every operation goes on.
func TestAJournaledTransactionWhoseNonceAnotherMachineUsedIsDropped(t *testing.T) {
	s := newStuckSigner(t)
	s.node.CheckNonces()
	a := s.machine(stuckDirectEnv, sonictest.Wei(1))
	b := s.machine(stuckFaultyEnv, sonictest.Wei(1))
	ctx := t.Context()
	s.faults.Fail(sendRawMethod, 0)
	lost, err := b.DepositStake(ctx, sonictest.Wei(2))
	require.ErrorContains(t, err, "unresolved")
	require.NotEmpty(t, lost)
	_, err = a.DepositStake(ctx, sonictest.Wei(3))
	require.NoError(t, err, "machine A takes nonce 0")

	log := logTo(b)
	again, err := b.DepositStake(ctx, sonictest.Wei(2))
	require.ErrorIs(t, err, ErrTransactionDropped)
	require.ErrorContains(t, err, lost)
	require.Empty(t, again, "nothing of this deposit was mined")
	require.Contains(t, log.String(), droppedRecordMessage)
	require.Contains(t, log.String(), `"level":"warn"`)
	require.Contains(t, log.String(), lost)
	require.Contains(t, log.String(), `"nonce":0`)
	require.Empty(t, journal(t, b))

	_, err = b.SetJurorBond(ctx, sonictest.Wei(2))
	require.NoError(t, err, "the signer is no longer blocked")
	_, err = b.DepositStake(ctx, sonictest.Wei(2))
	require.NoError(t, err, "a deposit the caller asks for again is signed anew")
	require.Equal(t, []string{"stake.deposit", "stake.setJurorBond", "stake.deposit"}, s.node.Methods())
}

// TestAnotherOperationTakesTheNonceOfAnUnsentTransaction is sequence 2 of C-F2: the broadcast of a commitment
// fails after it was journaled and the retry carries a fresh salt. The retry is signed at the journaled nonce, so
// one commitment lands, the one whose salt is journaled, and the first bytes can never land after it.
func TestAnotherOperationTakesTheNonceOfAnUnsentTransaction(t *testing.T) {
	s := newStuckSigner(t)
	s.node.CheckNonces()
	clientKey, err := crypto.GenerateKey()
	require.NoError(t, err)
	t.Setenv(stuckClientEnv, hexutil.Encode(crypto.FromECDSA(clientKey)))
	s.node.Fund(crypto.PubkeyToAddress(clientKey.PublicKey), sonictest.Wei(100))
	client := s.machineAs(stuckDirectEnv, stuckClientEnv, sonictest.Wei(1))
	miner := s.machine(stuckFaultyEnv, sonictest.Wei(1))
	ctx := t.Context()
	spec := pinnedSpec(sonictest.Wei(10), 2, 2, 0, 1)
	opened, _, err := client.OpenJob(WithBudget(ctx, common.Hash(spec.Run).Hex(), sonictest.Wei(50)), spec)
	require.NoError(t, err)
	id := common.HexToHash(opened)
	_, err = miner.Claim(ctx, id)
	require.NoError(t, err)
	_, err = client.Confirm(WithBudget(ctx, common.Hash(spec.Run).Hex(), sonictest.Wei(50)), id, s.address.Hex())
	require.NoError(t, err)

	digest := common.HexToHash("0xd16e57")
	first, second := Result{JobID: id, Digest: digest, Salt: common.HexToHash("0x5a1")}, Result{JobID: id, Digest: digest, Salt: common.HexToHash("0x5a2")}
	s.faults.Fail(sendRawMethod, 0)
	_, err = miner.CommitResult(ctx, first)
	require.ErrorContains(t, err, "unresolved")
	firstBytes := readTransaction(t, pendingFile(t, miner))
	log := logTo(miner)
	_, err = miner.CommitResult(ctx, second)
	require.NoError(t, err, "the retry is not refused for the unsent commitment")
	require.Contains(t, log.String(), supersededRecordMessage)
	require.Contains(t, log.String(), firstBytes.Hash().Hex())
	require.Empty(t, journal(t, miner))

	_, err = s.node.Submit(firstBytes)
	require.ErrorContains(t, err, "nonce too low", "the first commitment can never land after the second")
	commits := 0
	for _, tx := range s.node.Transactions() {
		if tx.Method == "market.commitResult" {
			commits++
		}
	}
	require.Equal(t, 1, commits)
	reveals, err := miner.PendingReveals(ctx)
	require.NoError(t, err)
	require.Equal(t, []Result{second}, reveals)
	assignment, err := miner.Assignment(ctx, id, s.address.Hex())
	require.NoError(t, err)
	input := miner.jobs.PackComputeCommitment(id, s.address, second.Digest, second.Salt)
	landed := crypto.Keccak256Hash(common.BigToHash(miner.chainID).Bytes(), common.BytesToHash(miner.market.Bytes()).Bytes(), input[4:])
	require.Equal(t, landed, common.Hash(assignment.Commitment), "the landed commitment is the one whose salt is journaled")
}

// TestAnUnderPricedTransactionIsReplacedAndCountedOnce is sequence 3 of C-F2: a price spike leaves a journaled
// deposit below the price the node mines. The retry replaces it at the same nonce and the market price; the
// run's budget counts the deposit once, so a limit that holds one deposit still holds after the replacement.
func TestAnUnderPricedTransactionIsReplacedAndCountedOnce(t *testing.T) {
	s := newStuckSigner(t)
	c := s.machine(stuckDirectEnv, sonictest.Wei(1))
	ctx := WithBudget(t.Context(), stuckBudgetName, sonictest.Wei(3))
	s.node.SetInclusionPrice(big.NewInt(spikedPriceWei))
	waiting, err := c.DepositStake(shortContext(t, ctx), sonictest.Wei(2))
	require.ErrorContains(t, err, "unresolved")
	require.Empty(t, s.node.Methods(), "the deposit waits in the mempool")

	s.node.SetGasPrice(big.NewInt(spikedPriceWei))
	log := logTo(c)
	replacement, err := c.DepositStake(ctx, sonictest.Wei(2))
	require.NoError(t, err)
	require.NotEqual(t, waiting, replacement)
	require.Contains(t, log.String(), replacedRecordMessage)
	require.Contains(t, log.String(), waiting)
	require.Contains(t, log.String(), replacement)
	require.Equal(t, []string{"stake.deposit"}, s.node.Methods())
	require.Empty(t, journal(t, c))
	spent, err := c.RewardSpent(stuckBudgetName)
	require.NoError(t, err)
	require.Equal(t, sonictest.Wei(2).String(), spent.String(), "the replaced deposit is counted once")
	require.Equal(t, big.NewInt(stuckGasLimit*spikedPriceWei).String(), budgetGas(t, c).String(), "and its gas at the replacement's price")
}

func budgetGas(t *testing.T, c *Client) *big.Int {
	t.Helper()
	files, err := filepath.Glob(pendingFile(t, c) + ".*.budget")
	require.NoError(t, err)
	require.Len(t, files, 1)
	var total expenditure
	raw, err := os.ReadFile(files[0])
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &total))
	return total.Gas
}

// TestAReplacementNeverExceedsTheGasCap: when the cap leaves no valid bump, nothing is replaced, a warning says so
// and the deposit keeps waiting with its nonce.
func TestAReplacementNeverExceedsTheGasCap(t *testing.T) {
	s := newStuckSigner(t)
	ceiling := big.NewInt(stuckGasLimit * (stuckPriceWei + 1))
	c := s.machine(stuckDirectEnv, ceiling)
	ctx := t.Context()
	s.node.SetInclusionPrice(big.NewInt(spikedPriceWei))
	waiting, err := c.DepositStake(shortContext(t, ctx), sonictest.Wei(2))
	require.ErrorContains(t, err, "unresolved")
	s.node.SetGasPrice(big.NewInt(spikedPriceWei))
	log := logTo(c)
	again, err := c.DepositStake(shortContext(t, ctx), sonictest.Wei(2))
	require.ErrorContains(t, err, "unresolved")
	require.Equal(t, waiting, again)
	require.Contains(t, log.String(), unaffordableMessage)
	require.NotContains(t, log.String(), replacedRecordMessage)
	require.Equal(t, []string{filepath.Base(pendingFile(t, c))}, journal(t, c), "no replacement was journaled")
	require.Equal(t, waiting, readTransaction(t, pendingFile(t, c)).Hash().Hex())
	require.Empty(t, s.node.Methods())
}

// TestAReplacementTheBudgetRefusesIsNotSent: a scope whose reward limit cannot hold the replacement keeps the
// waiting deposit as it is.
func TestAReplacementTheBudgetRefusesIsNotSent(t *testing.T) {
	s := newStuckSigner(t)
	c := s.machine(stuckDirectEnv, sonictest.Wei(1))
	ctx := WithBudget(t.Context(), stuckBudgetName, sonictest.Wei(2))
	s.node.SetInclusionPrice(big.NewInt(spikedPriceWei))
	_, err := c.DepositStake(shortContext(t, ctx), sonictest.Wei(2))
	require.ErrorContains(t, err, "unresolved")
	// Another charge to the scope since: the waiting deposit is no longer its last, so a replacement is charged in
	// full and the scope's limit refuses it.
	require.NoError(t, c.reserve(ctx, pendingFile(t, c), expenditure{Gas: new(big.Int), Reward: new(big.Int), LastTransaction: common.HexToHash("0x01")}, nil))
	s.node.SetGasPrice(big.NewInt(spikedPriceWei))
	log := logTo(c)
	_, err = c.DepositStake(shortContext(t, ctx), sonictest.Wei(2))
	require.ErrorContains(t, err, "unresolved")
	require.Contains(t, log.String(), unaffordableMessage)
	require.Contains(t, log.String(), fundingAboveBudgetError)
	require.Len(t, journal(t, c), 1)
	require.Empty(t, s.node.Methods())
}

// TestACrashBetweenTheReplacementsWritesIsRecovered plays the crash points of a replacement: the replaced copy
// written and the record not yet overwritten, then the replacement journaled and never broadcast.
func TestACrashBetweenTheReplacementsWritesIsRecovered(t *testing.T) {
	s := newStuckSigner(t)
	c := s.machine(stuckFaultyEnv, sonictest.Wei(1))
	ctx := t.Context()
	s.node.SetInclusionPrice(big.NewInt(spikedPriceWei))
	waiting, err := c.DepositStake(shortContext(t, ctx), sonictest.Wei(2))
	require.ErrorContains(t, err, "unresolved")
	path := pendingFile(t, c)
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path+replacedRecordMarker+waiting, raw, 0600), "crash after the replaced copy")

	s.node.SetGasPrice(big.NewInt(spikedPriceWei))
	s.faults.Fail(sendRawMethod, 0)
	again, err := c.DepositStake(shortContext(t, ctx), sonictest.Wei(2))
	require.ErrorContains(t, err, "unresolved", "the replacement's broadcast is lost: a crash after it was journaled")
	replacement := readTransaction(t, path)
	require.Equal(t, replacement.Hash().Hex(), again)
	require.NotEqual(t, waiting, again)
	require.Equal(t, uint64(0), replacement.Nonce())
	require.Empty(t, s.node.Methods())

	log := logTo(c)
	done, err := c.DepositStake(ctx, sonictest.Wei(2))
	require.NoError(t, err)
	require.Equal(t, replacement.Hash().Hex(), done, "the journaled replacement is sent again as it is")
	require.Contains(t, log.String(), resentRecordMessage)
	require.Equal(t, []string{"stake.deposit"}, s.node.Methods())
	require.Empty(t, journal(t, c))
}

// TestASupersededTransactionThatSurfacesKeepsItsNonce: a deposit whose broadcast was lost is superseded by a bond
// at its nonce, and the bond's broadcast is lost too. The deposit then lands after all: the bond is dropped with a
// warning and its caller told; the deposit answers its own retry from the settled record.
func TestASupersededTransactionThatSurfacesKeepsItsNonce(t *testing.T) {
	s := newStuckSigner(t)
	s.node.Deposit(s.address, sonictest.Wei(5))
	c := s.machine(stuckFaultyEnv, sonictest.Wei(1))
	ctx := t.Context()
	s.faults.Fail(sendRawMethod, 0)
	deposit, err := c.DepositStake(ctx, sonictest.Wei(2))
	require.ErrorContains(t, err, "unresolved")
	path := pendingFile(t, c)
	depositBytes := readTransaction(t, path)
	s.faults.Fail(sendRawMethod, 0)
	bond, err := c.SetJurorBond(ctx, sonictest.Wei(2))
	require.ErrorContains(t, err, "unresolved")
	require.ElementsMatch(t, []string{filepath.Base(path), filepath.Base(path) + replacedRecordMarker + deposit}, journal(t, c),
		"crash with the bond journaled over the deposit")
	require.Equal(t, depositBytes.Nonce(), readTransaction(t, path).Nonce())

	_, err = s.node.Submit(depositBytes)
	require.NoError(t, err, "the deposit surfaces from another mempool")
	log := logTo(c)
	again, err := c.SetJurorBond(ctx, sonictest.Wei(2))
	require.ErrorIs(t, err, ErrTransactionDropped)
	require.ErrorContains(t, err, bond)
	require.Empty(t, again)
	require.Contains(t, log.String(), droppedRecordMessage)
	require.Contains(t, log.String(), bond)
	answered, err := c.DepositStake(ctx, sonictest.Wei(2))
	require.NoError(t, err)
	require.Equal(t, deposit, answered, "the deposit's retry answers with the landed deposit")
	require.Equal(t, []string{"stake.deposit"}, s.node.Methods())
}

// TestReplacedFilesLeftWithoutTheirJournalAreRemoved: an operator who removed the pending journal by hand leaves its
// replaced transactions behind; the next send removes them with a warning and goes on.
func TestReplacedFilesLeftWithoutTheirJournalAreRemoved(t *testing.T) {
	s := newStuckSigner(t)
	s.node.Deposit(s.address, sonictest.Wei(5))
	c := s.machine(stuckFaultyEnv, sonictest.Wei(1))
	ctx := t.Context()
	s.faults.Fail(sendRawMethod, 0)
	_, err := c.DepositStake(ctx, sonictest.Wei(2))
	require.ErrorContains(t, err, "unresolved")
	s.faults.Fail(sendRawMethod, 0)
	_, err = c.SetJurorBond(ctx, sonictest.Wei(2))
	require.ErrorContains(t, err, "unresolved")
	require.NoError(t, os.Remove(pendingFile(t, c)))
	log := logTo(c)
	_, err = c.SetJurorBond(ctx, sonictest.Wei(2))
	require.NoError(t, err)
	require.Contains(t, log.String(), orphanReplacedMessage)
	require.Empty(t, journal(t, c))
}

// TestATransportFailureIsNoRefusal pins C-F4 and C-F6: an endpoint that gives no answer while a transaction is
// prepared is ErrEndpointUnavailable, not a refusal by the contract, and neither it nor the code read quotes the
// endpoint's address.
func TestATransportFailureIsNoRefusal(t *testing.T) {
	s := newStuckSigner(t)
	server, err := s.node.Serve()
	require.NoError(t, err)
	const secret = "PROBE-SECRET-API-KEY"
	t.Setenv("STUCK_RPC_SECRET", server.URL+"/v1/"+secret)
	c := s.machine("STUCK_RPC_SECRET", sonictest.Wei(1))
	_, err = c.StakeStatus(t.Context(), "")
	require.NoError(t, err, "the stake contracts are read while the endpoint answers")
	server.Close()
	_, err = c.DepositStake(t.Context(), sonictest.Wei(1))
	require.ErrorIs(t, err, ErrEndpointUnavailable)
	require.NotErrorIs(t, err, ErrRejectedEstimate)
	require.NotContains(t, err.Error(), secret)
	_, err = c.VerifyDeployment(t.Context())
	require.Error(t, err)
	require.NotContains(t, err.Error(), secret)
}

// TestReplacementFeesBumpWithinTheCeiling pins the price arithmetic for legacy and dynamic-fee transactions.
func TestReplacementFeesBumpWithinTheCeiling(t *testing.T) {
	legacy := fees{big.NewInt(100), big.NewInt(100)}
	next, ok := replacementFees(legacy, fees{big.NewInt(50), big.NewInt(50)}, 1000, big.NewInt(1000000))
	require.True(t, ok)
	require.Equal(t, "111", next.feeCap.String(), "a tenth above the old price when the market is lower")
	next, ok = replacementFees(legacy, fees{big.NewInt(300), big.NewInt(300)}, 1000, big.NewInt(1000000))
	require.True(t, ok)
	require.Equal(t, "300", next.feeCap.String(), "the market's price when it is higher")
	next, ok = replacementFees(legacy, fees{big.NewInt(300), big.NewInt(300)}, 1000, big.NewInt(200000))
	require.True(t, ok)
	require.Equal(t, "200", next.feeCap.String(), "lowered to the ceiling while still a valid bump")
	_, ok = replacementFees(legacy, fees{big.NewInt(300), big.NewInt(300)}, 1000, big.NewInt(110000))
	require.False(t, ok, "no valid bump fits the ceiling")
	dynamic := fees{big.NewInt(200), big.NewInt(10)}
	next, ok = replacementFees(dynamic, fees{big.NewInt(150), big.NewInt(30)}, 1000, big.NewInt(1000000))
	require.True(t, ok)
	require.Equal(t, "221", next.feeCap.String())
	require.Equal(t, "30", next.tip.String())
	_, ok = replacementFees(dynamic, fees{big.NewInt(150), big.NewInt(5)}, 1000, big.NewInt(215000))
	require.False(t, ok)
}
