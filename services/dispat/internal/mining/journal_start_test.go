//go:build !tinygo && !windows

package mining

import (
	"bytes"
	"context"
	"fmt"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

const journalStartTimeout = 5 * time.Second

var heldJournalMarketplace = common.HexToAddress("0x00000000000000000000000000000000000a0099")

// holdJournalForAnotherMarketplace leaves the signer's journal bound to another marketplace on the fake chain, with
// one reveal record of a job there, as a command of that marketplace would.
func holdJournalForAnotherMarketplace(t *testing.T, signer common.Address) string {
	t.Helper()
	dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "dispat", "sonic")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	prefix := filepath.Join(dir, fmt.Sprintf("%d-%s", sonictest.ChainID, signer.Hex()))
	require.NoError(t, os.WriteFile(prefix+".marketplace", []byte(`"`+heldJournalMarketplace.Hex()+`"`), 0o600))
	require.NoError(t, os.WriteFile(prefix+"-"+common.HexToHash("0x77").Hex()+".reveal", []byte(`{}`), 0o600))
	return dir
}

func requireJournalRefusal(t *testing.T, err error, dir string) {
	t.Helper()
	require.ErrorContains(t, err, "the Sonic journal "+dir+" holds 1 job records")
	require.ErrorContains(t, err, "of marketplace "+heldJournalMarketplace.Hex())
	require.ErrorContains(t, err, "and this command uses marketplace "+sonictest.MarketAddress.Hex())
	require.NotContains(t, err.Error(), "\n")
}

// A miner whose journal another marketplace on the chain still holds does not start: it would accept work and fail
// each job at its first record.
func TestMinerStartIsRefusedByAJournalAnotherMarketplaceHolds(t *testing.T) {
	f := newBondedFake(t)
	cfg, signer := f.minerConfig("HELD")
	dir := holdJournalForAnotherMarketplace(t, signer)
	cfg.Name = "bob"
	cfg.Repositories = &models.MinerRepositories{Include: []models.MinerRepository{{URL: "http://example.invalid/repo"}}}
	ctx, cancel := context.WithTimeout(t.Context(), journalStartTimeout)
	defer cancel()
	requireJournalRefusal(t, Serve(ctx, cfg, zerolog.Nop(), sonic.MarketplaceFactory{}), dir)
	require.Empty(t, f.node.Sent(), "nothing is signed")
}

// A run or release that opens marketplace jobs is refused at its start, and one that opens none keeps no journal.
func TestRunSessionStartIsRefusedByAJournalAnotherMarketplaceHolds(t *testing.T) {
	f := newBondedFake(t)
	env, signer := f.key("SESSION")
	dir := holdJournalForAnotherMarketplace(t, signer)
	network := f.sonicConfig()
	network.SignerEnv = env
	execution := &models.ExecutionConfig{Decentralized: &models.MarketplaceConfig{Enabled: true, Tasks: true, Sonic: network}}
	requireJournalRefusal(t, NewSession(t.TempDir(), execution, zerolog.Nop(), false, sonic.MarketplaceFactory{}).CheckJournal(t.Context()), dir)
	require.NoError(t, NewSession(t.TempDir(), execution, zerolog.Nop(), true).CheckJournal(t.Context()), "releases open no marketplace job")
}

// `dispat marketplace duty` serves nothing but the journal, so a held one stops it at its start.
func TestClientDutyStartIsRefusedByAJournalAnotherMarketplaceHolds(t *testing.T) {
	f := newBondedFake(t)
	env, signer := f.key("DUTY")
	dir := holdJournalForAnotherMarketplace(t, signer)
	network := f.sonicConfig()
	network.SignerEnv = env
	cfg := &models.MarketplaceConfig{Sonic: network, Rewards: &models.RewardConfig{MaximumGasPerRun: "1 S"}}
	ctx, cancel := context.WithTimeout(t.Context(), journalStartTimeout)
	defer cancel()
	err := ServeClientDuty(ctx, cfg, zerolog.Nop(), sonic.MarketplaceFactory{})
	if err != nil && strings.Contains(err.Error(), bondedModeRefusedError) {
		t.Skip(bondedModeRefusedError)
	}
	requireJournalRefusal(t, err, dir)
}

// Only the refusal stops a start: a run whose tasks stay local, or a miner, without a signer key, starts as before,
// and the first operation that journals reports the key.
func TestAStartWithoutASignerKeyIsNotRefusedByTheJournal(t *testing.T) {
	f := newBondedFake(t)
	network := f.sonicConfig()
	network.SignerEnv = "FAKE_SONIC_KEY_ABSENT"
	execution := &models.ExecutionConfig{Decentralized: &models.MarketplaceConfig{Enabled: true, Tasks: true, Sonic: network}}
	var logs bytes.Buffer
	require.NoError(t, NewSession(t.TempDir(), execution, zerolog.New(&logs).Level(zerolog.DebugLevel), false, sonic.MarketplaceFactory{}).CheckJournal(t.Context()))
	require.Contains(t, logs.String(), `"level":"debug"`)
	require.Contains(t, logs.String(), "Sonic journal not checked at start")
}

// A run whose tasks all stay local checks the journal at its start and leaves nothing behind: no journal folder
// where there was none, and another idle marketplace's binding where it was.
func TestARunStartLeavesTheJournalAsItFoundIt(t *testing.T) {
	f := newBondedFake(t)
	env, signer := f.key("LOCAL")
	network := f.sonicConfig()
	network.SignerEnv = env
	execution := &models.ExecutionConfig{Decentralized: &models.MarketplaceConfig{Enabled: true, Tasks: true, Sonic: network}}
	dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "dispat", "sonic")
	require.NoError(t, NewSession(t.TempDir(), execution, zerolog.Nop(), false, sonic.MarketplaceFactory{}).CheckJournal(t.Context()))
	require.NoDirExists(t, dir)

	require.NoError(t, os.MkdirAll(dir, 0o700))
	marker := filepath.Join(dir, fmt.Sprintf("%d-%s.marketplace", sonictest.ChainID, signer.Hex()))
	bound := []byte(`"` + heldJournalMarketplace.Hex() + `"`)
	require.NoError(t, os.WriteFile(marker, bound, 0o600))
	require.NoError(t, NewSession(t.TempDir(), execution, zerolog.Nop(), false, sonic.MarketplaceFactory{}).CheckJournal(t.Context()))
	data, err := os.ReadFile(marker)
	require.NoError(t, err)
	require.Equal(t, string(bound), string(data), "the binding stays with the idle marketplace")
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1, "no lock file is created")
}

// A run that opens marketplace jobs on a journal an earlier build wrote before the binding starts, and warns once
// that the first marketplace that writes to it takes its job records.
func TestARunStartWarnsOnceOfAnUnboundJournalsRecords(t *testing.T) {
	f := newBondedFake(t)
	env, signer := f.key("UNBOUND")
	network := f.sonicConfig()
	network.SignerEnv = env
	execution := &models.ExecutionConfig{Decentralized: &models.MarketplaceConfig{Enabled: true, Tasks: true, Sonic: network}}
	dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "dispat", "sonic")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	prefix := filepath.Join(dir, fmt.Sprintf("%d-%s", sonictest.ChainID, signer.Hex()))
	require.NoError(t, os.WriteFile(prefix+"-"+common.HexToHash("0x77").Hex()+".reveal", []byte(`{}`), 0o600))
	var logs bytes.Buffer
	require.NoError(t, NewSession(t.TempDir(), execution, zerolog.New(&logs), false, sonic.MarketplaceFactory{}).CheckJournal(t.Context()))
	message := "the Sonic journal " + dir + " holds 1 job records written before it was bound to a marketplace; " +
		"the first marketplace that writes to it takes them: finish those jobs with their marketplace first"
	require.Equal(t, 1, strings.Count(logs.String(), message), logs.String())
	require.Equal(t, 1, strings.Count(logs.String(), `"level":"warn"`))
	require.Contains(t, logs.String(), fmt.Sprintf(`"chainId":%d`, sonictest.ChainID))
	require.Contains(t, logs.String(), `"signer":"`+signer.Hex()+`"`)
	require.NoFileExists(t, prefix+".marketplace", "the check binds nothing")
}
