//go:build !tinygo

package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/config"
)

const (
	journalTestChainID     = 146
	journalTestMarketplace = "0x00000000000000000000000000000000000a0001"
	journalTestHolder      = "0x00000000000000000000000000000000000a0099"
	journalTestSignerEnv   = "APP_JOURNAL_TEST_KEY"
	journalTestScript      = "verify"
)

// heldJournalApp is a project whose marketplace takes both runs and releases, with a webhook that counts what it
// hears, on a signer whose journal another marketplace on the chain still holds with one record.
func heldJournalApp(t *testing.T) (*App, *atomic.Int64, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	t.Setenv(journalTestSignerEnv, hexutil.Encode(crypto.FromECDSA(key)))
	journal := filepath.Join(home, "dispat", "sonic")
	require.NoError(t, os.MkdirAll(journal, 0o700))
	prefix := filepath.Join(journal, fmt.Sprintf("%d-%s", journalTestChainID, crypto.PubkeyToAddress(key.PublicKey).Hex()))
	require.NoError(t, os.WriteFile(prefix+".marketplace", []byte(`"`+journalTestHolder+`"`), 0o600))
	require.NoError(t, os.WriteFile(prefix+"-"+common.HexToHash("0x77").Hex()+".reveal", []byte(`{}`), 0o600))

	var heard atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { heard.Add(1) }))
	t.Cleanup(server.Close)
	cfg := &config.File{}
	cfg.Webhooks = []public.WebhookConfig{{URL: server.URL}}
	cfg.Scripts = map[string]public.Script{journalTestScript: {"true"}}
	cfg.Execution = &public.ExecutionConfig{Decentralized: &public.MarketplaceConfig{Enabled: true, Releases: true, Tasks: true,
		Sonic: &public.SonicConfig{ChainID: journalTestChainID, RPCEnv: "APP_JOURNAL_TEST_RPC", SignerEnv: journalTestSignerEnv, Marketplace: journalTestMarketplace}}}
	root := t.TempDir()
	return newTestApp(root, cfg, zerolog.Nop()), &heard, root
}

func requireNothingStarted(t *testing.T, err error, heard *atomic.Int64, root string) {
	t.Helper()
	require.ErrorContains(t, err, "holds 1 job records")
	require.ErrorContains(t, err, "of marketplace "+common.HexToAddress(journalTestHolder).Hex())
	require.Zero(t, heard.Load(), "no webhook event")
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	require.Empty(t, entries, "no lock, ref or state was written")
}

// A release refused by the journal is refused before its locks, refs and "release started" event: it announces
// nothing.
func TestAReleaseRefusedByTheJournalAnnouncesNothing(t *testing.T) {
	a, heard, root := heldJournalApp(t)
	_, err := a.Release(t.Context(), ReleaseOptions{})
	requireNothingStarted(t, err, heard, root)
}

// A run refused by the journal is refused before anything it does can be seen.
func TestARunRefusedByTheJournalDoesNothing(t *testing.T) {
	a, heard, root := heldJournalApp(t)
	requireNothingStarted(t, a.RunScript(t.Context(), journalTestScript, RunOptions{}), heard, root)
}
