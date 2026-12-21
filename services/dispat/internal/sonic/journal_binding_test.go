//go:build !tinygo

package sonic

import (
	"context"
	"math/big"
	"os"
	"path/filepath"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
)

// recordPath names one job's record of this client's signer, for tests that write a record on disk themselves.
func (c *Client) recordPath(id [32]byte, suffix string) (path string, err error) {
	err = c.writeSignerJournal(context.Background(), func(journal signerJournal) error {
		path = journal.recordPath(id, suffix)
		return nil
	})
	return path, err
}

// dutyPath names this client's duty state, for tests that write it on disk themselves.
func (c *Client) dutyPath() (path string, err error) {
	err = c.writeMarketplaceJournal(context.Background(), dutyJournalSuffix, func(duty string) error {
		path = duty
		return nil
	})
	return path, err
}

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
	require.NoError(t, holder.RememberBonded(t.Context(), job, []byte(`{"stage":"paid"}`)))

	other := journalClient(t, dir, second)
	_, err = other.BondedJobs(t.Context())
	require.ErrorContains(t, err, "holds 1 job records (146-"+crypto.PubkeyToAddress(key.PublicKey).Hex()+"-"+job.Hex()+".bonded) and 0 unfinished jury cases of marketplace "+first.Hex())
	require.ErrorContains(t, err, "and this command uses marketplace "+second.Hex()+": let them finish or time out with that marketplace, or sign with another key")
	_, err = journalClient(t, dir, second).PendingReveals(t.Context())
	require.ErrorContains(t, err, "the Sonic journal "+dir+" holds 1 job records")
	_, err = journalClient(t, dir, second).ExposureLedger(t.Context())
	require.Error(t, err)

	jobs, err := journalClient(t, dir, first).BondedJobs(t.Context())
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	require.NoError(t, holder.ForgetBonded(t.Context(), job))

	moved := journalClient(t, dir, second)
	jobs, err = moved.BondedJobs(t.Context())
	require.NoError(t, err, "a journal that holds no job moves to the marketplace that uses it")
	require.Empty(t, jobs)
	_, err = journalClient(t, dir, first).BondedJobs(t.Context())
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
	first := journalClient(t, dir, common.HexToAddress("0xaa"))
	jobs, err := first.BondedJobs(t.Context())
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	jobs, err = journalClient(t, dir, common.HexToAddress("0xbb")).BondedJobs(t.Context())
	require.NoError(t, err, "a read binds nothing: until a marketplace writes, the earlier journal is every reader's")
	require.Len(t, jobs, 1)
	require.NoError(t, first.RememberBonded(t.Context(), common.HexToHash("0x9abc"), []byte(`{}`)))
	_, err = journalClient(t, dir, common.HexToAddress("0xbb")).BondedJobs(t.Context())
	require.Error(t, err, "the first write adopted it, the earlier record included")
}

// journalSigner sets a fresh signer key and returns its address and a private journal folder.
func newJournalSigner(t *testing.T) (common.Address, string) {
	t.Helper()
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	t.Setenv("JOURNAL_BINDING_KEY", hexutil.Encode(crypto.FromECDSA(key)))
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0o700))
	return crypto.PubkeyToAddress(key.PublicKey), dir
}

// A redeployed marketplace on the same chain: the juror's block cursor and the miner's exposure ledger of the old
// one hold nothing that can end, so they never keep the signer from the new one, which starts from its own state.
func TestRedeployedMarketplaceStartsFromItsOwnDutyAndExposure(t *testing.T) {
	_, dir := newJournalSigner(t)
	first, second := common.HexToAddress("0xaa"), common.HexToAddress("0xbb")
	old := journalClient(t, dir, first)
	require.NoError(t, old.SaveDutyState(t.Context(), DutyState{Next: 500}))
	require.NoError(t, old.SaveExposureLedger(t.Context(), []byte(`[{"client":"a"}]`)))

	redeployed := journalClient(t, dir, second)
	state, err := redeployed.DutyState(t.Context())
	require.NoError(t, err)
	require.Equal(t, DutyState{}, state)
	exposure, err := redeployed.ExposureLedger(t.Context())
	require.NoError(t, err)
	require.Nil(t, exposure)
}

// The exposure limit is a safety rule: hopping to another marketplace and back must not forget what the miner took on.
func TestReturningToAMarketplaceFindsItsDutyAndExposure(t *testing.T) {
	_, dir := newJournalSigner(t)
	first, second := common.HexToAddress("0xaa"), common.HexToAddress("0xbb")
	require.NoError(t, journalClient(t, dir, first).SaveDutyState(t.Context(), DutyState{Next: 500}))
	require.NoError(t, journalClient(t, dir, first).SaveExposureLedger(t.Context(), []byte(`[{"client":"a"}]`)))
	other := journalClient(t, dir, second)
	require.NoError(t, other.SaveDutyState(t.Context(), DutyState{Next: 9}))
	require.NoError(t, other.SaveExposureLedger(t.Context(), []byte(`[{"client":"b"}]`)))

	back := journalClient(t, dir, first)
	state, err := back.DutyState(t.Context())
	require.NoError(t, err)
	require.Equal(t, DutyState{Next: 500}, state)
	exposure, err := back.ExposureLedger(t.Context())
	require.NoError(t, err)
	require.JSONEq(t, `[{"client":"a"}]`, string(exposure))
}

// The unnamed duty state and exposure ledger of an earlier build belong to the marketplace the journal is bound to.
func TestLegacyDutyAndExposureAreAdoptedByTheBoundMarketplaceOnly(t *testing.T) {
	sender, dir := newJournalSigner(t)
	first, second := common.HexToAddress("0xaa"), common.HexToAddress("0xbb")
	prefix := filepath.Join(dir, "146-"+sender.Hex())
	require.NoError(t, os.WriteFile(prefix+marketplaceBindingSuffix, []byte(`"`+first.Hex()+`"`), 0o600))
	require.NoError(t, os.WriteFile(prefix+dutyJournalSuffix, []byte(`{"Next":77}`), 0o600))
	require.NoError(t, os.WriteFile(prefix+exposureJournalSuffix, []byte(`[{"client":"legacy"}]`), 0o600))

	other := journalClient(t, dir, second)
	state, err := other.DutyState(t.Context())
	require.NoError(t, err)
	require.Equal(t, DutyState{}, state, "another marketplace never reads the bound one's legacy state")
	exposure, err := other.ExposureLedger(t.Context())
	require.NoError(t, err)
	require.Nil(t, exposure)

	bound := journalClient(t, dir, first)
	state, err = bound.DutyState(t.Context())
	require.NoError(t, err)
	require.Equal(t, DutyState{Next: 77}, state)
	exposure, err = bound.ExposureLedger(t.Context())
	require.NoError(t, err)
	require.JSONEq(t, `[{"client":"legacy"}]`, string(exposure))
}

func TestUnfinishedJuryCaseOnAMarketplaceRefusesAnother(t *testing.T) {
	sender, dir := newJournalSigner(t)
	first, second := common.HexToAddress("0xaa"), common.HexToAddress("0xbb")
	require.NoError(t, journalClient(t, dir, first).SaveDutyState(t.Context(), DutyState{Next: 5, Cases: [][32]byte{common.HexToHash("0x99")}}))
	_, err := journalClient(t, dir, second).DutyState(t.Context())
	require.EqualError(t, err, "the Sonic journal "+dir+" holds 0 job records and 1 unfinished jury cases of marketplace "+first.Hex()+
		" for signer "+sender.Hex()+" on chain 146, and this command uses marketplace "+second.Hex()+
		": let them finish or time out with that marketplace, or sign with another key")
	require.NoError(t, journalClient(t, dir, first).SaveDutyState(t.Context(), DutyState{Next: 6}))
	_, err = journalClient(t, dir, second).DutyState(t.Context())
	require.NoError(t, err, "a finished case releases the journal")
}

// withMarketplace is the configuration of a client of that marketplace on chain 146, as a command starts with it.
func (cfg Config) withMarketplace(marketplace common.Address) Config {
	cfg.ChainID, cfg.Marketplace = 146, marketplace.Hex()
	return cfg
}
