//go:build !tinygo

package sonic

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

// The package's view of the Solidity package: the Forge artifacts exist after a build (the chain job copies them
// in), the sources in a checkout of the repository.
const (
	contractsFolder = "../../../../contracts/sonic"
	artifactsFolder = contractsFolder + "/out"
)

var everyDeploymentCheck = []string{
	"stake.marketplace", "stake.jury", "jury.marketplace", "jury.stake", "escrow.marketplace", "reputation.marketplace",
	"escrow.treasury",
	"marketplace code hash", "stake code hash", "jury code hash", "escrow code hash", "reputation code hash", "settlement library",
	"marketplace.escrow immutable", "marketplace.reputation immutable", "marketplace.stake immutable", "marketplace.jury immutable",
	"stake.marketplace immutable", "escrow.marketplace immutable", "reputation.marketplace immutable",
	"marketplace.settlement", "settlement.address", "deployment addresses",
	"stake.JURY_CODE_HASH", "escrow.COMMISSION_BPS", "jury.NO_INPUTS",
}

func expectedCodes() []bindings.ExpectedCode {
	return []bindings.ExpectedCode{bindings.MarketplaceCode, bindings.StakeCode, bindings.JuryCode, bindings.EscrowCode, bindings.ReputationCode, bindings.SettlementCode}
}

func zeroedRuntimes() map[string]string {
	return map[string]string{
		"DispatMarketplace": bindings.MarketplaceRuntime, "DispatStake": bindings.StakeRuntime, "DispatJury": bindings.JuryRuntime,
		"DispatEscrow": bindings.EscrowRuntime, "DispatReputation": bindings.ReputationRuntime, "DispatBondedSettlement": bindings.SettlementRuntime,
	}
}

func failedChecks(t *testing.T, checks []DeploymentCheck) []string {
	t.Helper()
	var failed []string
	for _, check := range checks {
		if check.IsPassed {
			require.Empty(t, check.Problem, check.Name)
			continue
		}
		require.NotEmpty(t, check.Problem, "a failed check says what is wrong: %s", check.Name)
		failed = append(failed, check.Name)
	}
	return failed
}

func checkNames(checks []DeploymentCheck) []string {
	names := make([]string, 0, len(checks))
	for _, check := range checks {
		names = append(names, check.Name)
	}
	return names
}

func TestAGenuineDeploymentPassesEveryNamedCheck(t *testing.T) {
	node, url := fakeChain(t)
	client, _ := fakeWallet(t, node, url, "GENUINE")
	checks, err := client.VerifyDeployment(t.Context())
	require.NoError(t, err)
	require.Equal(t, everyDeploymentCheck, checkNames(checks))
	require.Empty(t, failedChecks(t, checks))
}

// codeWith returns the fake deployment's code at address with one change applied.
func codeWith(t *testing.T, url string, address common.Address, change func([]byte)) []byte {
	t.Helper()
	rpc, err := ethclient.DialContext(t.Context(), url)
	require.NoError(t, err)
	defer rpc.Close()
	code, err := rpc.CodeAt(t.Context(), address, nil)
	require.NoError(t, err)
	change(code)
	return code
}

func flipByte(offset int) func([]byte) { return func(code []byte) { code[offset] ^= 0xff } }

// outsideRanges is an offset that no immutable or link of expected covers, from the middle of the code.
func outsideRanges(expected bindings.ExpectedCode) int {
	covered := coveredOffsets(expected)
	for offset := expected.Bytes / 2; ; offset++ {
		if !covered[offset] {
			return offset
		}
	}
}

func coveredOffsets(expected bindings.ExpectedCode) map[int]bool {
	covered := map[int]bool{}
	spans := []bindings.CodeRange{}
	for _, ranges := range expected.Immutables {
		spans = append(spans, ranges...)
	}
	for _, link := range expected.Links {
		spans = append(spans, link.Ranges...)
	}
	for _, span := range spans {
		for offset := span.Start; offset < span.Start+span.Length; offset++ {
			covered[offset] = true
		}
	}
	return covered
}

func TestEachDeploymentCheckFailsAlone(t *testing.T) {
	other := common.HexToAddress("0x0bad")
	marketImmutable := bindings.MarketplaceCode.Immutables[0]
	escrowTreasury := bindings.EscrowCode.Immutables[1][0]
	links := bindings.MarketplaceCode.Links[0].Ranges
	cases := []struct {
		name   string
		change func(t *testing.T, node *sonictest.Node, url string)
		failed []string
	}{
		{"MarketplaceCode", func(t *testing.T, node *sonictest.Node, url string) {
			node.SetCode(sonictest.MarketAddress, codeWith(t, url, sonictest.MarketAddress, flipByte(outsideRanges(bindings.MarketplaceCode))))
		}, []string{"marketplace code hash"}},
		{"StakeCode", func(t *testing.T, node *sonictest.Node, url string) {
			node.SetCode(sonictest.StakeAddress, codeWith(t, url, sonictest.StakeAddress, flipByte(outsideRanges(bindings.StakeCode))))
		}, []string{"stake code hash"}},
		{"JuryCode", func(t *testing.T, node *sonictest.Node, url string) {
			node.SetCode(sonictest.JuryAddress, codeWith(t, url, sonictest.JuryAddress, flipByte(outsideRanges(bindings.JuryCode))))
		}, []string{"jury code hash"}},
		{"EscrowCode", func(t *testing.T, node *sonictest.Node, url string) {
			node.SetCode(sonictest.EscrowAddress, codeWith(t, url, sonictest.EscrowAddress, flipByte(outsideRanges(bindings.EscrowCode))))
		}, []string{"escrow code hash"}},
		{"ReputationCode", func(t *testing.T, node *sonictest.Node, url string) {
			node.SetCode(sonictest.ReputationAddress, codeWith(t, url, sonictest.ReputationAddress, flipByte(outsideRanges(bindings.ReputationCode))))
		}, []string{"reputation code hash"}},
		{"SettlementCode", func(t *testing.T, node *sonictest.Node, url string) {
			node.SetCode(sonictest.SettlementAddress, codeWith(t, url, sonictest.SettlementAddress, flipByte(outsideRanges(bindings.SettlementCode))))
		}, []string{"settlement library"}},
		{"ProxyLikeEscrow", func(t *testing.T, node *sonictest.Node, _ string) {
			node.SetCode(sonictest.EscrowAddress, minimalProxy(sonictest.EscrowAddress))
		}, []string{"escrow code hash", "escrow.treasury", "escrow.marketplace immutable"}},
		{"NoReputation", func(t *testing.T, node *sonictest.Node, _ string) {
			node.SetCode(sonictest.ReputationAddress, []byte{})
		}, []string{"reputation code hash", "reputation.marketplace immutable"}},
		{"SplitMarketplaceImmutable", func(t *testing.T, node *sonictest.Node, url string) {
			node.SetCode(sonictest.MarketAddress, codeWith(t, url, sonictest.MarketAddress, func(code []byte) {
				copy(code[marketImmutable[1].Start:], common.LeftPadBytes(other.Bytes(), marketImmutable[1].Length))
			}))
		}, []string{"marketplace.escrow immutable", "marketplace.reputation immutable", "marketplace.stake immutable", "marketplace.jury immutable"}},
		{"TreasuryInsideTheMarket", func(t *testing.T, node *sonictest.Node, url string) {
			node.SetCode(sonictest.EscrowAddress, codeWith(t, url, sonictest.EscrowAddress, func(code []byte) {
				for _, span := range bindings.EscrowCode.Immutables[1] {
					copy(code[span.Start:], common.LeftPadBytes(sonictest.MarketAddress.Bytes(), escrowTreasury.Length))
				}
			}))
			node.Answer(sonictest.EscrowAddress, "treasury", sonictest.MarketAddress)
		}, []string{"escrow.treasury", "escrow.marketplace immutable"}},
		{"TreasuryUnread", func(t *testing.T, node *sonictest.Node, _ string) {
			node.Answer(sonictest.EscrowAddress, "treasury")
		}, []string{"escrow.treasury"}},
		{"SplitLink", func(t *testing.T, node *sonictest.Node, url string) {
			node.SetCode(sonictest.MarketAddress, codeWith(t, url, sonictest.MarketAddress, func(code []byte) { copy(code[links[1].Start:], other.Bytes()) }))
		}, []string{"settlement library", "marketplace.settlement", "settlement.address", "deployment addresses"}},
		{"AnotherGenuineLibraryCopyWithoutItsOwnAddress", func(t *testing.T, node *sonictest.Node, url string) {
			node.SetCode(sonictest.SettlementAddress, codeWith(t, url, sonictest.SettlementAddress, func(code []byte) {
				copy(code[bindings.SettlementCode.Immutables[0][0].Start:], common.LeftPadBytes(other.Bytes(), 32))
			}))
		}, []string{"settlement.address"}},
		{"VaultNamesAnotherJury", func(t *testing.T, node *sonictest.Node, _ string) {
			node.Rewire("stake.jury", other)
		}, []string{"stake.jury"}},
		{"VaultNamesAnotherMarketplace", func(t *testing.T, node *sonictest.Node, _ string) {
			node.Rewire("stake.marketplace", other)
		}, []string{"stake.marketplace"}},
		{"JuryNamesAnotherMarketplace", func(t *testing.T, node *sonictest.Node, _ string) {
			node.Rewire("jury.marketplace", other)
		}, []string{"jury.marketplace"}},
		{"JuryNamesAnotherVault", func(t *testing.T, node *sonictest.Node, _ string) {
			node.Rewire("jury.stake", other)
		}, []string{"jury.stake"}},
		{"EscrowNamesAnotherMarketplace", func(t *testing.T, node *sonictest.Node, _ string) {
			node.Rewire("escrow.marketplace", other)
		}, []string{"escrow.marketplace"}},
		{"ReputationNamesAnotherMarketplace", func(t *testing.T, node *sonictest.Node, _ string) {
			node.Rewire("reputation.marketplace", other)
		}, []string{"reputation.marketplace"}},
		{"ReputationAnswersNothing", func(t *testing.T, node *sonictest.Node, _ string) {
			node.Answer(sonictest.ReputationAddress, "marketplace")
		}, []string{"reputation.marketplace"}},
		{"VaultPinsAnotherJury", func(t *testing.T, node *sonictest.Node, _ string) {
			node.Answer(sonictest.StakeAddress, "JURY_CODE_HASH", [32]byte{1})
		}, []string{"stake.JURY_CODE_HASH"}},
		{"VaultPinUnread", func(t *testing.T, node *sonictest.Node, _ string) {
			node.Answer(sonictest.StakeAddress, "JURY_CODE_HASH")
		}, []string{"stake.JURY_CODE_HASH"}},
		{"AnotherCommission", func(t *testing.T, node *sonictest.Node, _ string) {
			node.Answer(sonictest.EscrowAddress, "COMMISSION_BPS", sonictest.Wei(0))
		}, []string{"escrow.COMMISSION_BPS"}},
		{"AnotherNoInputsVote", func(t *testing.T, node *sonictest.Node, _ string) {
			node.Answer(sonictest.JuryAddress, "NO_INPUTS", [32]byte{2})
		}, []string{"jury.NO_INPUTS"}},
		{"NoInputsUnread", func(t *testing.T, node *sonictest.Node, _ string) {
			node.Answer(sonictest.JuryAddress, "NO_INPUTS")
		}, []string{"jury.NO_INPUTS"}},
		{"CommissionUnread", func(t *testing.T, node *sonictest.Node, _ string) {
			node.Answer(sonictest.EscrowAddress, "COMMISSION_BPS")
		}, []string{"escrow.COMMISSION_BPS"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			node, url := fakeChain(t)
			client, _ := fakeWallet(t, node, url, "CHECKER")
			tc.change(t, node, url)
			checks, err := client.VerifyDeployment(t.Context())
			require.NoError(t, err)
			require.Equal(t, everyDeploymentCheck, checkNames(checks), "every check runs whatever fails")
			require.ElementsMatch(t, tc.failed, failedChecks(t, checks))
			require.ErrorContains(t, client.CheckDeployment(t.Context()), tc.failed[0], "staking is refused")
		})
	}
}

// minimalProxy is an EIP-1167 clone's runtime code that delegates every call to target.
func minimalProxy(target common.Address) []byte {
	code := hexutil.MustDecode("0x363d3d373d3d3d363d73")
	code = append(code, target.Bytes()...)
	return append(code, hexutil.MustDecode("0x5af43d82803e903d91602b57fd5bf3")...)
}

func TestAnUnreadableContractCodeIsAnError(t *testing.T) {
	node := sonictest.New()
	server, err := node.Serve()
	require.NoError(t, err)
	client, _ := fakeWallet(t, node, server.URL, "OFFLINE")
	_, err = client.VerifyDeployment(t.Context())
	require.NoError(t, err)
	server.Close()
	_, err = client.VerifyDeployment(t.Context())
	require.ErrorContains(t, err, "Sonic contract code unavailable at "+sonictest.MarketAddress.Hex())
}

func TestACancelledCheckIsAnError(t *testing.T) {
	node, url := fakeChain(t)
	client, _ := fakeWallet(t, node, url, "CANCELLED")
	_, err := client.VerifyDeployment(t.Context())
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = client.VerifyDeployment(ctx)
	require.ErrorIs(t, err, context.Canceled)
}

// A check journaled by a build that expected other code is not taken as passed.
func TestAPassedCheckIsJournaledPerBuild(t *testing.T) {
	node, url := fakeChain(t)
	client, _ := fakeWallet(t, node, url, "JOURNAL")
	stale, err := client.journalPath(deploymentRecordPrefix + client.chainID.String() + "-" + client.market.Hex())
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(stale, []byte("[]"), 0600))
	genuine := codeWith(t, url, sonictest.StakeAddress, func([]byte) {})
	node.SetCode(sonictest.StakeAddress, []byte{1})
	require.ErrorContains(t, client.CheckDeployment(t.Context()), "stake code hash", "an older build's record does not pass a vault it never compared")
	node.SetCode(sonictest.StakeAddress, genuine)
	require.NoError(t, client.CheckDeployment(t.Context()))
	node.SetCode(sonictest.StakeAddress, []byte{1})
	require.NoError(t, client.CheckDeployment(t.Context()), "a deployed contract's code cannot change, so the record stands")
	entries, err := os.ReadDir(filepath.Dir(stale))
	require.NoError(t, err)
	require.Len(t, entries, 2)
}

func TestMaskingZeroesOnlyTheWordsADeploymentWrites(t *testing.T) {
	runtimes := zeroedRuntimes()
	for _, expected := range expectedCodes() {
		code := hexutil.MustDecode(runtimes[expected.Contract])
		contract := deployedCode{role: expected.Contract, expected: expected, code: code}
		hash, err := contract.maskedHash()
		require.NoError(t, err)
		require.Equal(t, expected.MaskedHash, hash.Hex(), "%s: the generated hash is the zeroed code's", expected.Contract)
		again, err := contract.maskedHash()
		require.NoError(t, err)
		require.Equal(t, hash, again, "masking is deterministic")
		covered := coveredOffsets(expected)
		for offset := range code {
			changed := bytes.Clone(code)
			changed[offset] ^= 0x5a
			hash, err := deployedCode{expected: expected, code: changed}.maskedHash()
			require.NoError(t, err)
			require.Equal(t, covered[offset], hash.Hex() == expected.MaskedHash, "%s: byte %d", expected.Contract, offset)
		}
		_, err = deployedCode{expected: expected, code: append(bytes.Clone(code), 0)}.maskedHash()
		require.ErrorContains(t, err, "bytes, this build's is")
	}
}

func TestTheJurysExpectedCodeIsTheOneTheVaultPins(t *testing.T) {
	source, err := os.ReadFile(filepath.Join(contractsFolder, "src", "DispatStake.sol"))
	if os.IsNotExist(err) {
		t.Skip("the Solidity sources are not in this checkout")
	}
	require.NoError(t, err)
	pin := regexp.MustCompile(`JURY_CODE_HASH = (0x[0-9a-f]{64});`).FindSubmatch(source)
	require.NotNil(t, pin)
	require.Equal(t, string(pin[1]), bindings.JuryCode.MaskedHash)
	require.Empty(t, bindings.JuryCode.Immutables, "the jury's code is the same for every deployer")
	require.Equal(t, bindings.JuryCode.MaskedHash, crypto.Keccak256Hash(hexutil.MustDecode(bindings.JuryRuntime)).Hex())
}

// The generated expectations are stale when a source they were compiled from changed: run
// services/dispat/internal/sonic/bindings/generate.sh after building contracts/sonic.
func TestTheExpectedCodesAreGeneratedFromTheCurrentSources(t *testing.T) {
	if _, err := os.Stat(filepath.Join(contractsFolder, "src")); os.IsNotExist(err) {
		t.Skip("the Solidity sources are not in this checkout")
	}
	for _, source := range bindings.ContractSources {
		content, err := os.ReadFile(filepath.Join(contractsFolder, filepath.FromSlash(source.Path)))
		require.NoError(t, err, "%s was compiled into the expected codes and is gone: regenerate the bindings", source.Path)
		content = bytes.ReplaceAll(content, []byte("\r\n"), []byte("\n"))
		require.Equal(t, source.Keccak256, crypto.Keccak256Hash(content).Hex(), "%s changed since the expected codes were generated: build contracts/sonic and run internal/sonic/bindings/generate.sh", source.Path)
	}
}

// The generated codes are this build's: the Forge artifacts, masked by this package, give the same bytes.
func TestTheExpectedCodesAreTheForgeArtifacts(t *testing.T) {
	runtimes := zeroedRuntimes()
	placeholder := regexp.MustCompile(`__\$[0-9a-f]{34}\$__`)
	for _, expected := range expectedCodes() {
		raw, err := os.ReadFile(filepath.Join(artifactsFolder, expected.Contract+".sol", expected.Contract+".json"))
		if os.IsNotExist(err) {
			t.Skip("contracts/sonic has not been built")
		}
		require.NoError(t, err)
		var artifact struct {
			DeployedBytecode struct{ Object string }
			Metadata         struct {
				Settings struct{ Metadata struct{ BytecodeHash string } }
			}
		}
		require.NoError(t, json.Unmarshal(raw, &artifact))
		require.Equal(t, "none", artifact.Metadata.Settings.Metadata.BytecodeHash, "the metadata tail must not depend on the sources' paths or comments")
		code := hexutil.MustDecode(placeholder.ReplaceAllString(artifact.DeployedBytecode.Object, strings.Repeat("0", 2*common.AddressLength)))
		masked, err := deployedCode{expected: expected, code: code}.masked()
		require.NoError(t, err, "%s: regenerate the bindings", expected.Contract)
		require.Equal(t, runtimes[expected.Contract], hexutil.Encode(masked), "%s changed since the expected codes were generated: run internal/sonic/bindings/generate.sh", expected.Contract)
	}
}

func TestEveryExpectedCodeKeepsItsRangesInsideTheCode(t *testing.T) {
	for _, expected := range expectedCodes() {
		for offset := range coveredOffsets(expected) {
			require.Less(t, offset, expected.Bytes, expected.Contract)
		}
		for _, ranges := range expected.Immutables {
			require.NotEmpty(t, ranges, expected.Contract)
		}
	}
	link, err := deployedCode{expected: bindings.StakeCode, code: hexutil.MustDecode(bindings.StakeRuntime)}.link(bindings.SettlementCode.Contract)
	require.NoError(t, err)
	require.Equal(t, common.Address{}, link, "a contract that links no library names none")
	_, err = deployedCode{expected: bindings.MarketplaceCode}.link(bindings.SettlementCode.Contract)
	require.Error(t, err)
}

func TestAMarketplaceWithoutBondedContractsHasNoDeploymentToCheck(t *testing.T) {
	node, url := fakeChain(t)
	node.Rewire("marketplace.jury", common.Address{})
	client, _ := fakeWallet(t, node, url, "UNWIRED")
	require.Equal(t, sonictest.MarketAddress.Hex(), client.Marketplace())
	_, err := client.VerifyDeployment(t.Context())
	require.EqualError(t, err, bondedContractsError)
	require.EqualError(t, client.CheckDeployment(t.Context()), bondedContractsError)
}

func TestALinkIsReadForTheNamedLibraryOnly(t *testing.T) {
	expected := bindings.ExpectedCode{Contract: "Linked", Bytes: 2 * common.AddressLength, Links: []bindings.LibraryLink{
		{Library: "Other", Ranges: []bindings.CodeRange{{Start: 0, Length: common.AddressLength}}},
		{Library: "Named", Ranges: []bindings.CodeRange{{Start: common.AddressLength, Length: common.AddressLength}}},
	}}
	code := append(common.HexToAddress("0x01").Bytes(), common.HexToAddress("0x02").Bytes()...)
	link, err := deployedCode{expected: expected, code: code}.link("Named")
	require.NoError(t, err)
	require.Equal(t, common.HexToAddress("0x02"), link)
}
