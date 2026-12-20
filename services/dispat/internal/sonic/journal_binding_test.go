//go:build !tinygo

package sonic

import (
	"math/big"
	"os"
	"path/filepath"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
)

// journalClient is a client of one marketplace on chain 146 whose journal lives in dir; the journal needs no RPC.
func journalClient(t *testing.T, dir string, marketplace common.Address) *Client {
	t.Helper()
	return &Client{cfg: Config{SignerEnv: "JOURNAL_BINDING_KEY", JournalDir: dir}, chainID: big.NewInt(146), market: marketplace}
}

// Two deployments on one chain share the journal's file names, so a signer's jobs on one must not be read, revealed,
// disputed or reported on the other.
func TestSignerJournalStaysWithTheMarketplaceThatHoldsItsJobs(t *testing.T) {
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	t.Setenv("JOURNAL_BINDING_KEY", hexutil.Encode(crypto.FromECDSA(key)))
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0o700))
	first, second := common.HexToAddress("0xaa"), common.HexToAddress("0xbb")
	job := common.HexToHash("0x1234")

	holder := journalClient(t, dir, first)
	require.NoError(t, holder.RememberBonded(job, []byte(`{"stage":"paid"}`)))

	other := journalClient(t, dir, second)
	_, err = other.BondedJobs()
	require.ErrorContains(t, err, "holds jobs of marketplace "+first.Hex()+", and this command uses marketplace "+second.Hex())
	_, err = journalClient(t, dir, second).PendingReveals()
	require.ErrorContains(t, err, "finish them with that marketplace or sign with another key")
	_, err = journalClient(t, dir, second).ExposureLedger()
	require.Error(t, err)

	jobs, err := journalClient(t, dir, first).BondedJobs()
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	require.NoError(t, holder.ForgetBonded(job))

	moved := journalClient(t, dir, second)
	jobs, err = moved.BondedJobs()
	require.NoError(t, err, "a journal that holds no job moves to the marketplace that uses it")
	require.Empty(t, jobs)
	_, err = journalClient(t, dir, first).BondedJobs()
	require.NoError(t, err)
}

func TestSignerJournalWrittenBeforeTheBindingIsAdopted(t *testing.T) {
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	t.Setenv("JOURNAL_BINDING_KEY", hexutil.Encode(crypto.FromECDSA(key)))
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0o700))
	sender := crypto.PubkeyToAddress(key.PublicKey)
	job := common.HexToHash("0x5678")
	legacy := filepath.Join(dir, "146-"+sender.Hex()+"-"+job.Hex()+bondedRecordSuffix)
	require.NoError(t, os.WriteFile(legacy, []byte(`{}`), 0o600))
	jobs, err := journalClient(t, dir, common.HexToAddress("0xaa")).BondedJobs()
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	_, err = journalClient(t, dir, common.HexToAddress("0xbb")).BondedJobs()
	require.Error(t, err)
}
