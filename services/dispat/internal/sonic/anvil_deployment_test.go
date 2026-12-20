//go:build !tinygo && !windows

package sonic_test

import (
	"context"
	"encoding/json"
	"math/big"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind/v2"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

// deploymentChain deploys genuine and rogue bonded markets on one disposable Anvil, all from one plain account,
// and runs the deployment check against each.
type deploymentChain struct {
	t        *testing.T
	ctx      context.Context
	rpc      *ethclient.Client
	opts     *bind.TransactOpts
	treasury common.Address
	fixtures map[string]string
}

func newDeploymentChain(t *testing.T, ctx context.Context) *deploymentChain {
	t.Helper()
	rpc := localChain(t, ctx)
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	c := &deploymentChain{t: t, ctx: ctx, rpc: rpc, opts: bind.NewKeyedTransactor(key, big.NewInt(31337)), treasury: common.HexToAddress("0x5500")}
	c.opts.Context = ctx
	c.fund(c.opts.From)
	raw, err := os.ReadFile("testdata/rogue/fixtures.json")
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &c.fixtures))
	return c
}

func (c *deploymentChain) fund(account common.Address) {
	var response any
	require.NoError(c.t, c.rpc.Client().CallContext(c.ctx, &response, "anvil_setBalance", account, "0x56bc75e2d63100000"))
}

// failed runs verify-deployment's check against marketplace and returns the names of the checks that failed.
func (c *deploymentChain) failed(marketplace common.Address) []string {
	c.t.Helper()
	dir := c.t.TempDir()
	require.NoError(c.t, os.Chmod(dir, 0700))
	client, err := sonic.NewClient(c.ctx, sonic.Config{ChainID: 31337, RPCEnv: "SONIC_LOCAL_RPC", Marketplace: marketplace.Hex(), JournalDir: dir, MaximumGasWei: big.NewInt(1e18)})
	require.NoError(c.t, err)
	defer client.Close()
	checks, err := client.VerifyDeployment(c.ctx)
	require.NoError(c.t, err)
	var failed []string
	for _, check := range checks {
		if !check.IsPassed {
			c.t.Logf("%s: expected %s, found %s: %s", check.Name, check.Expected, check.Found, check.Problem)
			failed = append(failed, check.Name)
		}
	}
	return failed
}

func (c *deploymentChain) creation(name string) []byte {
	c.t.Helper()
	raw, err := os.ReadFile("../../../../contracts/sonic/out/" + name + ".sol/" + name + ".json")
	require.NoError(c.t, err)
	var artifact struct{ Bytecode struct{ Object string } }
	require.NoError(c.t, json.Unmarshal(raw, &artifact))
	return hexutil.MustDecode(artifact.Bytecode.Object)
}

func (c *deploymentChain) fixture(name string) []byte { return hexutil.MustDecode(c.fixtures[name]) }

func (c *deploymentChain) deploy(creation []byte, arguments []byte) common.Address {
	c.t.Helper()
	address, tx, err := bind.DeployContract(c.opts, creation, c.rpc, arguments)
	require.NoError(c.t, err)
	c.mined(tx)
	return address
}

func (c *deploymentChain) mined(tx *types.Transaction) {
	c.t.Helper()
	receipt, err := bind.WaitMined(c.ctx, c.rpc, tx.Hash())
	require.NoError(c.t, err)
	require.Equal(c.t, types.ReceiptStatusSuccessful, receipt.Status)
}

func (c *deploymentChain) read(contract common.Address, input []byte) []byte {
	c.t.Helper()
	output, err := c.rpc.CallContract(c.ctx, ethereum.CallMsg{To: &contract, Data: input}, nil)
	require.NoError(c.t, err)
	return output
}

func (c *deploymentChain) address(contract common.Address, input []byte) common.Address {
	return common.BytesToAddress(c.read(contract, input))
}

func (c *deploymentChain) code(address common.Address) []byte {
	c.t.Helper()
	code, err := c.rpc.CodeAt(c.ctx, address, nil)
	require.NoError(c.t, err)
	return code
}

// genuine deploys in script/DeployBondedMarket.s.sol's order: library, jury, marketplace.
func (c *deploymentChain) genuine() common.Address {
	return deployMarketplace(c.t, c.ctx, c.opts, c.rpc, c.treasury)
}

// installed deploys the reviewer's installer: a fresh genuine jury and a marketplace whose runtime code is
// reference's, wired to the escrow, reputation and vault created from creations.
func (c *deploymentChain) installed(reference common.Address, creations [3][]byte) common.Address {
	c.t.Helper()
	market := bindings.NewMarketplace()
	genuine := [4]common.Address{
		c.address(reference, market.PackEscrow()), c.address(reference, market.PackReputation()),
		c.address(reference, market.PackStake()), c.address(reference, market.PackJury()),
	}
	jury := deployArtifact(c.t, c.ctx, c.opts, c.rpc, "DispatJury", common.Address{})
	kinds := []string{"address", "bytes[3]", "bytes", "address[4]"}
	arguments := abi.Arguments{}
	for _, name := range kinds {
		kind, err := abi.NewType(name, "", nil)
		require.NoError(c.t, err)
		arguments = append(arguments, abi.Argument{Type: kind})
	}
	packed, err := arguments.Pack(jury, creations, c.code(reference), genuine)
	require.NoError(c.t, err)
	return c.deploy(c.fixture("Installer"), packed)
}

func word(address common.Address) []byte {
	return common.LeftPadBytes(address.Bytes(), common.HashLength)
}

// proxyCreation is an EIP-1167 clone of target: a stub whose code differs from target's and that runs target's.
func proxyCreation(target common.Address) []byte {
	creation := hexutil.MustDecode("0x3d602d80600a3d3981f3363d3d373d3d3d363d73")
	creation = append(creation, target.Bytes()...)
	return append(creation, hexutil.MustDecode("0x5af43d82803e903d91602b57fd5bf3")...)
}

func TestLocalEVMDeploymentCheckComparesEveryContractsCode(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	c := newDeploymentChain(t, ctx)
	reference := c.genuine()
	require.Empty(t, c.failed(reference), "the deploy script's order passes every check")
	escrow := append(c.creation("DispatEscrow"), word(c.treasury)...)
	reputation, stake := c.creation("DispatReputation"), c.creation("DispatStake")

	t.Run("InstallerWithGenuinePartsPasses", func(t *testing.T) {
		c.t = t
		require.Empty(t, c.failed(c.installed(reference, [3][]byte{escrow, reputation, stake})), "the installer itself leaves no trace")
	})

	t.Run("SweepableVaultUnderTheBuildsMarketplaceCode", func(t *testing.T) {
		c.t = t
		pin := c.read(c.address(reference, bindings.NewMarketplace().PackStake()), bindings.NewStake().PackJURYCODEHASH())
		vault := append(c.fixture("SweepableVault"), append(pin, word(c.opts.From)...)...)
		fake := c.installed(reference, [3][]byte{escrow, reputation, vault})
		require.ElementsMatch(t, []string{"stake code hash", "stake.marketplace immutable"}, c.failed(fake))
		c.sweep(c.address(fake, bindings.NewMarketplace().PackStake()))
	})

	t.Run("ConstructorCreatesAnotherEscrow", func(t *testing.T) {
		c.t = t
		rogue := append(c.fixture("RogueEscrow"), word(c.treasury)...)
		failed := c.failed(c.installed(reference, [3][]byte{rogue, reputation, stake}))
		require.ElementsMatch(t, []string{"escrow code hash", "escrow.marketplace immutable", "escrow.treasury", "escrow.COMMISSION_BPS"}, failed)
	})

	t.Run("ReputationReplacedByAProxy", func(t *testing.T) {
		c.t = t
		genuine := c.address(reference, bindings.NewMarketplace().PackReputation())
		failed := c.failed(c.installed(reference, [3][]byte{escrow, proxyCreation(genuine), stake}))
		require.ElementsMatch(t, []string{"reputation code hash", "reputation.marketplace", "reputation.marketplace immutable"}, failed)
	})

	t.Run("JuryWithOtherCodeTheVaultNames", func(t *testing.T) {
		c.t = t
		market := c.genuine()
		jury := c.address(market, bindings.NewMarketplace().PackJury())
		code := c.code(jury)
		code[len(code)-1] ^= 0xff
		var response any
		require.NoError(t, c.rpc.Client().CallContext(ctx, &response, "anvil_setCode", jury, hexutil.Encode(code)))
		require.Equal(t, []string{"jury code hash"}, c.failed(market))
	})

	t.Run("GenuineSetWiredToAnotherLibrary", func(t *testing.T) {
		c.t = t
		rogue := c.deploy(c.fixture("RogueSettlement"), nil)
		jury := deployArtifact(t, ctx, c.opts, c.rpc, "DispatJury", common.Address{})
		market := deployArtifact(t, ctx, c.opts, c.rpc, "DispatMarketplace", rogue, word(c.treasury), word(jury))
		require.ElementsMatch(t, []string{"settlement library", "settlement.address"}, c.failed(market))
	})

	t.Run("SecondCopyOfTheGenuineLibraryPasses", func(t *testing.T) {
		c.t = t
		require.Empty(t, c.failed(c.genuine()), "a genuine library at another address runs the same code on the marketplace's storage")
	})
}

// sweep shows what the check prevents: a staker's deposit into the rogue vault is taken by its deployer.
func (c *deploymentChain) sweep(vault common.Address) {
	c.t.Helper()
	key, err := crypto.GenerateKey()
	require.NoError(c.t, err)
	staker := bind.NewKeyedTransactor(key, big.NewInt(31337))
	staker.Context = c.ctx
	c.fund(staker.From)
	contract, err := abi.JSON(strings.NewReader(`[{"type":"function","name":"deposit","stateMutability":"payable","inputs":[],"outputs":[]},{"type":"function","name":"sweep","stateMutability":"nonpayable","inputs":[],"outputs":[]}]`))
	require.NoError(c.t, err)
	bound := bind.NewBoundContract(vault, contract, c.rpc, c.rpc, c.rpc)
	staker.Value = new(big.Int).Mul(big.NewInt(50), big.NewInt(1e18))
	tx, err := bound.Transact(staker, "deposit")
	require.NoError(c.t, err)
	c.mined(tx)
	tx, err = bound.Transact(c.opts, "sweep")
	require.NoError(c.t, err)
	c.mined(tx)
	balance, err := c.rpc.BalanceAt(c.ctx, vault, nil)
	require.NoError(c.t, err)
	require.Zero(c.t, balance.Sign(), "the deployer took the staker's 50 S")
}
