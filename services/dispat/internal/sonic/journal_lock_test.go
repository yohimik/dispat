//go:build !tinygo

package sonic

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/fsx"
	"github.com/yohimik/kit/pkg/clock"
)

const journalRaceRoundCount = 500

var (
	firstJournalMarketplace  = common.HexToAddress("0xaa")
	secondJournalMarketplace = common.HexToAddress("0xbb")
)

// journalFilesNaming lists the journal's files whose names contain part.
func journalFilesNaming(t *testing.T, dir, part string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	var names []string
	for _, entry := range entries {
		if strings.Contains(entry.Name(), part) {
			names = append(names, entry.Name())
		}
	}
	return names
}

func readJournalMarker(t *testing.T, dir string, sender common.Address) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "146-"+sender.Hex()+marketplaceBindingSuffix))
	require.NoError(t, err)
	return string(data)
}

func clearJournal(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	for _, entry := range entries {
		require.NoError(t, os.RemoveAll(filepath.Join(dir, entry.Name())))
	}
}

// Long-lived clients (a miner's duty loop, a run's session) outlive another marketplace's start: the binding is read
// again before every write, so a client never writes a record for a marketplace the binding no longer names.
func TestLiveClientsOfTwoMarketplacesNeverShareTheJournal(t *testing.T) {
	sender, dir := newJournalSigner(t)
	first, second := journalClient(t, dir, firstJournalMarketplace), journalClient(t, dir, secondJournalMarketplace)
	firstJob, secondJob := common.HexToHash("0xa1"), common.HexToHash("0xb2")
	_, err := first.BondedJobs(t.Context())
	require.NoError(t, err)
	_, err = second.BondedJobs(t.Context())
	require.NoError(t, err, "an idle journal is read by another marketplace")
	require.NoError(t, second.RememberBonded(t.Context(), secondJob, []byte(`{"of":"b"}`)))
	require.Equal(t, `"`+secondJournalMarketplace.Hex()+`"`, readJournalMarker(t, dir, sender), "a write moves an idle journal")

	err = first.RememberBonded(t.Context(), firstJob, []byte(`{"of":"a"}`))
	require.ErrorContains(t, err, "holds 1 job records (146-"+sender.Hex()+"-"+secondJob.Hex()+".bonded)")
	require.ErrorContains(t, err, "of marketplace "+secondJournalMarketplace.Hex())
	require.Empty(t, journalFilesNaming(t, dir, firstJob.Hex()), "no record of the refused marketplace is on disk")
	_, err = first.PendingReveals(t.Context())
	require.Error(t, err)

	require.NoError(t, second.ForgetBonded(t.Context(), secondJob))
	require.NoError(t, first.RememberBonded(t.Context(), firstJob, []byte(`{"of":"a"}`)), "an emptied journal moves back")
	err = second.RememberBonded(t.Context(), secondJob, []byte(`{"of":"b"}`))
	require.ErrorContains(t, err, "holds 1 job records (146-"+sender.Hex()+"-"+firstJob.Hex()+".bonded)")
	require.Empty(t, journalFilesNaming(t, dir, secondJob.Hex()))
	jobs, err := first.BondedJobs(t.Context())
	require.NoError(t, err)
	require.Len(t, jobs, 1)
}

// Two marketplaces racing for an empty journal: exactly one writes its record, and every record on disk belongs to
// the marketplace the binding names.
func TestSimultaneousFirstRecordsOfTwoMarketplacesBindOneOfThem(t *testing.T) {
	sender, dir := newJournalSigner(t)
	job := map[common.Address]common.Hash{firstJournalMarketplace: common.HexToHash("0xa1"), secondJournalMarketplace: common.HexToHash("0xb2")}
	for range journalRaceRoundCount {
		clearJournal(t, dir)
		errs := map[common.Address]error{}
		var mutex sync.Mutex
		var group sync.WaitGroup
		start := make(chan struct{})
		for marketplace, id := range job {
			client := journalClient(t, dir, marketplace)
			group.Go(func() {
				<-start
				err := client.RememberBonded(t.Context(), id, []byte(`{}`))
				mutex.Lock()
				errs[marketplace] = err
				mutex.Unlock()
			})
		}
		close(start)
		group.Wait()
		require.True(t, (errs[firstJournalMarketplace] == nil) != (errs[secondJournalMarketplace] == nil), "exactly one wins: %v", errs)
		winner := firstJournalMarketplace
		if errs[firstJournalMarketplace] != nil {
			winner = secondJournalMarketplace
		}
		require.Equal(t, `"`+winner.Hex()+`"`, readJournalMarker(t, dir, sender))
		for marketplace, id := range job {
			require.Equal(t, marketplace == winner, len(journalFilesNaming(t, dir, id.Hex())) == 1)
		}
	}
}

// A killed atomic write leaves "<record>.tmp-<n>" behind; it is no record and must not hold the journal for ever.
func TestStrayTemporaryRecordDoesNotHoldTheJournal(t *testing.T) {
	sender, dir := newJournalSigner(t)
	job := common.HexToHash("0x1234")
	holder := journalClient(t, dir, firstJournalMarketplace)
	require.NoError(t, holder.RememberBonded(t.Context(), job, []byte(`{}`)))
	require.NoError(t, holder.ForgetBonded(t.Context(), job))
	stray := filepath.Join(dir, "146-"+sender.Hex()+"-"+job.Hex()+bondedRecordSuffix+".tmp-123456")
	require.NoError(t, os.WriteFile(stray, []byte(`{`), 0o600))
	jobs, err := journalClient(t, dir, firstJournalMarketplace).BondedJobs(t.Context())
	require.NoError(t, err)
	require.Empty(t, jobs)
	_, err = journalClient(t, dir, secondJournalMarketplace).BondedJobs(t.Context())
	require.NoError(t, err, "a stray temporary file holds nothing")
}

// Only regular files are records: a folder with a record's name holds nothing.
func TestFolderNamedLikeARecordDoesNotHoldTheJournal(t *testing.T) {
	sender, dir := newJournalSigner(t)
	_, err := journalClient(t, dir, firstJournalMarketplace).BondedJobs(t.Context())
	require.NoError(t, err)
	require.NoError(t, os.Mkdir(filepath.Join(dir, "146-"+sender.Hex()+"-"+common.HexToHash("0x12").Hex()+bondedRecordSuffix), 0o700))
	_, err = journalClient(t, dir, secondJournalMarketplace).BondedJobs(t.Context())
	require.NoError(t, err)
}

// The refusal names the files that hold the journal, three at most, on one line.
func TestRefusalNamesTheRecordsThatHoldTheJournal(t *testing.T) {
	sender, dir := newJournalSigner(t)
	holder := journalClient(t, dir, firstJournalMarketplace)
	var names []string
	for _, raw := range []string{"0x11", "0x12", "0x13", "0x14", "0x15"} {
		id := common.HexToHash(raw)
		require.NoError(t, holder.RememberBonded(t.Context(), id, []byte(`{}`)))
		names = append(names, "146-"+sender.Hex()+"-"+id.Hex()+bondedRecordSuffix)
	}
	_, err := journalClient(t, dir, secondJournalMarketplace).BondedJobs(t.Context())
	require.ErrorContains(t, err, "the Sonic journal "+dir+" holds 5 job records ("+strings.Join(names[:3], ", ")+" and 2 more) and 0 unfinished jury cases")
	require.NotContains(t, err.Error(), "\n")
}

// An unreadable binding fails that use only: the next use of the same client reads it again.
func TestTransientJournalErrorFailsThatUseOnly(t *testing.T) {
	sender, dir := newJournalSigner(t)
	marker := filepath.Join(dir, "146-"+sender.Hex()+marketplaceBindingSuffix)
	require.NoError(t, os.WriteFile(marker, []byte(`"`+firstJournalMarketplace.Hex()+`"`), 0o000))
	client := journalClient(t, dir, firstJournalMarketplace)
	_, err := client.BondedJobs(t.Context())
	require.ErrorIs(t, err, os.ErrPermission)
	require.NoError(t, os.Chmod(marker, 0o600))
	_, err = client.BondedJobs(t.Context())
	require.NoError(t, err)
}

// A failed adoption of an earlier build's journal is tried again by the next write.
func TestFailedAdoptionIsTriedAgain(t *testing.T) {
	sender, dir := newJournalSigner(t)
	prefix := filepath.Join(dir, "146-"+sender.Hex())
	client := journalClient(t, dir, firstJournalMarketplace)
	require.NoError(t, client.ForgetBonded(t.Context(), common.HexToHash("0x11")), "binds the journal and makes its lock file")
	client = journalClient(t, dir, firstJournalMarketplace)
	require.NoError(t, os.WriteFile(prefix+dutyJournalSuffix, []byte(`{"Next":77}`), 0o600))
	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	require.ErrorIs(t, client.ForgetBonded(t.Context(), common.HexToHash("0x11")), os.ErrPermission)
	require.NoError(t, os.Chmod(dir, 0o700))
	require.NoError(t, client.ForgetBonded(t.Context(), common.HexToHash("0x11")))
	require.NoFileExists(t, prefix+dutyJournalSuffix)
	state, err := client.DutyState(t.Context())
	require.NoError(t, err)
	require.Equal(t, DutyState{Next: 77}, state)
}

// A bound journal is listed in a folder this process cannot write: the binding is not rewritten when it already
// names this marketplace, and the lock is not needed where no record can be written.
func TestBoundJournalIsListedInAReadOnlyFolder(t *testing.T) {
	sender, dir := newJournalSigner(t)
	job := common.HexToHash("0x1234")
	require.NoError(t, journalClient(t, dir, firstJournalMarketplace).RememberBonded(t.Context(), job, []byte(`{}`)))
	require.NoError(t, os.Remove(filepath.Join(dir, "146-"+sender.Hex()+signerJournalLockSuffix)))
	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	client := journalClient(t, dir, firstJournalMarketplace)
	jobs, err := client.BondedJobs(t.Context())
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	require.ErrorIs(t, client.RememberBonded(t.Context(), common.HexToHash("0x99"), []byte(`{}`)), os.ErrPermission)
}

// A named duty state is never replaced by the unnamed one an earlier build left.
func TestAdoptionKeepsAnExistingNamedJournal(t *testing.T) {
	sender, dir := newJournalSigner(t)
	prefix := filepath.Join(dir, "146-"+sender.Hex())
	require.NoError(t, os.WriteFile(prefix+marketplaceBindingSuffix, []byte(`"`+firstJournalMarketplace.Hex()+`"`), 0o600))
	require.NoError(t, os.WriteFile(prefix+"."+firstJournalMarketplace.Hex()+dutyJournalSuffix, []byte(`{"Next":500}`), 0o600))
	require.NoError(t, os.WriteFile(prefix+dutyJournalSuffix, []byte(`{"Next":77}`), 0o600))
	client := journalClient(t, dir, firstJournalMarketplace)
	require.NoError(t, client.ForgetBonded(t.Context(), common.HexToHash("0x11")), "a write adopts")
	state, err := client.DutyState(t.Context())
	require.NoError(t, err)
	require.Equal(t, DutyState{Next: 500}, state)
}

// A miner's reveal resumption and its duty loop write at once, each with its own client, on a journal an earlier
// build wrote: both succeed, and the unnamed journals end up named exactly once.
func TestSimultaneousStartsOnAnEarlierJournalAllSucceed(t *testing.T) {
	sender, dir := newJournalSigner(t)
	prefix := filepath.Join(dir, "146-"+sender.Hex())
	for range journalRaceRoundCount {
		clearJournal(t, dir)
		require.NoError(t, os.WriteFile(prefix+dutyJournalSuffix, []byte(`{"Next":77}`), 0o600))
		require.NoError(t, os.WriteFile(prefix+exposureJournalSuffix, []byte(`[]`), 0o600))
		reveals, duty := journalClient(t, dir, firstJournalMarketplace), journalClient(t, dir, firstJournalMarketplace)
		var group sync.WaitGroup
		errs := make([]error, 2)
		start := make(chan struct{})
		group.Go(func() { <-start; errs[0] = reveals.ForgetReveal(t.Context(), common.HexToHash("0x11")) })
		group.Go(func() { <-start; errs[1] = duty.ForgetVote(t.Context(), common.HexToHash("0x11")) })
		close(start)
		group.Wait()
		require.NoError(t, errs[0])
		require.NoError(t, errs[1])
		state, err := duty.DutyState(t.Context())
		require.NoError(t, err)
		require.Equal(t, DutyState{Next: 77}, state)
		require.NoFileExists(t, prefix+dutyJournalSuffix)
	}
}

// An earlier build takes no journal lock, so adoption itself must not fail when another process renamed the
// unnamed journal first.
func TestAdoptionRacingAProcessWithoutTheLockSucceeds(t *testing.T) {
	sender, dir := newJournalSigner(t)
	prefix := filepath.Join(dir, "146-"+sender.Hex())
	for range journalRaceRoundCount {
		clearJournal(t, dir)
		require.NoError(t, os.WriteFile(prefix+dutyJournalSuffix, []byte(`{"Next":77}`), 0o600))
		require.NoError(t, os.WriteFile(prefix+exposureJournalSuffix, []byte(`[]`), 0o600))
		var group sync.WaitGroup
		errs := make([]error, 2)
		start := make(chan struct{})
		for i := range errs {
			journal := signerJournal{client: journalClient(t, dir, firstJournalMarketplace), dir: dir, sender: sender}
			group.Go(func() { <-start; errs[i] = journal.adoptUnnamedJournals(firstJournalMarketplace) })
		}
		close(start)
		group.Wait()
		require.NoError(t, errs[0])
		require.NoError(t, errs[1])
		require.FileExists(t, prefix+"."+firstJournalMarketplace.Hex()+dutyJournalSuffix)
	}
}

const (
	journalLockTestBound    = 200 * time.Millisecond
	journalLockTestDeadline = 5 * time.Second
	journalLockTestInterval = 50 * time.Millisecond
)

// holdSignerJournalLock takes the signer's journal lock as another process would and keeps it for the test.
func holdSignerJournalLock(t *testing.T, dir string, sender common.Address) string {
	t.Helper()
	path := filepath.Join(dir, "146-"+sender.Hex()+signerJournalLockSuffix)
	holder, err := fsx.OpenLockFile(path, 0o600)
	require.NoError(t, err)
	t.Cleanup(func() { _ = holder.Close() })
	require.NoError(t, fsx.LockExclusive(t.Context(), clock.System{}, holder))
	return path
}

// rememberWithin runs a journal write and fails the test when it does not end within the deadline.
func rememberWithin(t *testing.T, ctx context.Context, client *Client) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- client.RememberBonded(ctx, common.HexToHash("0x1234"), []byte(`{}`)) }()
	select {
	case err := <-done:
		return err
	case <-time.After(journalLockTestDeadline):
		t.Fatal("the journal write still waits for the lock")
		return nil
	}
}

// A holder that never lets go ends the wait at the bound, with the lock file named.
func TestJournalLockWaitEndsAtItsBound(t *testing.T) {
	sender, dir := newJournalSigner(t)
	previous := signerJournalLockWait
	signerJournalLockWait = journalLockTestBound
	t.Cleanup(func() { signerJournalLockWait = previous })
	path := holdSignerJournalLock(t, dir, sender)
	err := rememberWithin(t, t.Context(), journalClient(t, dir, firstJournalMarketplace))
	require.EqualError(t, err, "the Sonic journal lock "+path+" was not taken: context deadline exceeded")
}

// An interrupt ends the wait at once, long before the bound.
func TestJournalLockWaitEndsWhenTheCallerIsInterrupted(t *testing.T) {
	sender, dir := newJournalSigner(t)
	holdSignerJournalLock(t, dir, sender)
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(journalLockTestInterval, cancel)
	err := rememberWithin(t, ctx, journalClient(t, dir, firstJournalMarketplace))
	require.ErrorIs(t, err, context.Canceled)
}

const journalPollCount = 40

// requireSameMarker fails when the binding was rewritten since before was taken.
func requireSameMarker(t *testing.T, marker string, before os.FileInfo, content []byte) {
	t.Helper()
	after, err := os.Stat(marker)
	require.NoError(t, err)
	require.True(t, os.SameFile(before, after), "the binding was rewritten")
	data, err := os.ReadFile(marker)
	require.NoError(t, err)
	require.Equal(t, string(content), string(data))
}

// A lock file this process cannot open in a folder it can write is another holder's: a write returns the lock's
// error and writes nothing, and a read does not go around it either.
func TestALockFileThatCannotBeOpenedRefusesAWriteInAWritableFolder(t *testing.T) {
	sender, dir := newJournalSigner(t)
	client := journalClient(t, dir, firstJournalMarketplace)
	require.NoError(t, client.RememberBonded(t.Context(), common.HexToHash("0x11"), []byte(`{}`)))
	lock := filepath.Join(dir, "146-"+sender.Hex()+signerJournalLockSuffix)
	marker := filepath.Join(dir, "146-"+sender.Hex()+marketplaceBindingSuffix)
	before, err := os.Stat(marker)
	require.NoError(t, err)
	content, err := os.ReadFile(marker)
	require.NoError(t, err)
	require.NoError(t, os.Chmod(lock, 0o000))
	t.Cleanup(func() { _ = os.Chmod(lock, 0o600) })

	job := common.HexToHash("0x12")
	err = client.RememberBonded(t.Context(), job, []byte(`{}`))
	require.ErrorContains(t, err, "the Sonic journal lock "+lock+" was not taken: ")
	require.NotContains(t, err.Error(), "\n")
	require.Empty(t, journalFilesNaming(t, dir, job.Hex()), "nothing is written without the lock")
	requireSameMarker(t, marker, before, content)
	_, err = client.BondedJobs(t.Context())
	require.ErrorContains(t, err, "the Sonic journal lock "+lock+" was not taken: ")
	require.Empty(t, journalFilesNaming(t, dir, "probe"), "the write probe leaves nothing behind")
}

// In a folder that refuses every write a lock file nobody can open guards nothing, so a read goes on without it.
func TestAReadOnlyFolderIsReadPastALockFileThatCannotBeOpened(t *testing.T) {
	sender, dir := newJournalSigner(t)
	require.NoError(t, journalClient(t, dir, firstJournalMarketplace).RememberBonded(t.Context(), common.HexToHash("0x11"), []byte(`{}`)))
	lock := filepath.Join(dir, "146-"+sender.Hex()+signerJournalLockSuffix)
	require.NoError(t, os.Chmod(lock, 0o000))
	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700); _ = os.Chmod(lock, 0o600) })
	jobs, err := journalClient(t, dir, firstJournalMarketplace).BondedJobs(t.Context())
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 3, "the probe leaves nothing behind: lock, binding and the record")
}

// Reads never bind: two idle clients of two marketplaces polling the journal leave the binding as it was.
func TestReadsOfTwoIdleMarketplacesNeverRewriteTheBinding(t *testing.T) {
	sender, dir := newJournalSigner(t)
	first, second := journalClient(t, dir, firstJournalMarketplace), journalClient(t, dir, secondJournalMarketplace)
	job := common.HexToHash("0x11")
	require.NoError(t, first.RememberBonded(t.Context(), job, []byte(`{}`)))
	require.NoError(t, first.ForgetBonded(t.Context(), job))
	marker := filepath.Join(dir, "146-"+sender.Hex()+marketplaceBindingSuffix)
	before, err := os.Stat(marker)
	require.NoError(t, err)
	content, err := os.ReadFile(marker)
	require.NoError(t, err)
	for range journalPollCount {
		for _, client := range []*Client{first, second} {
			_, err := client.BondedJobs(t.Context())
			require.NoError(t, err)
			_, err = client.DutyState(t.Context())
			require.NoError(t, err)
			_, err = client.ExposureLedger(t.Context())
			require.NoError(t, err)
		}
	}
	requireSameMarker(t, marker, before, content)
}

// A read of a journal nobody wrote yet creates nothing: no folder, no lock file, no binding.
func TestAReadOfAnAbsentJournalCreatesNothing(t *testing.T) {
	_, parent := newJournalSigner(t)
	dir := filepath.Join(parent, "sonic")
	client := journalClient(t, dir, firstJournalMarketplace)
	jobs, err := client.BondedJobs(t.Context())
	require.NoError(t, err)
	require.Empty(t, jobs)
	state, err := client.DutyState(t.Context())
	require.NoError(t, err)
	require.Equal(t, DutyState{}, state)
	_, err = CheckJournal(t.Context(), client.cfg.withMarketplace(firstJournalMarketplace))
	require.NoError(t, err)
	require.NoDirExists(t, dir)
}

// The first read after an upgrade sees the duty state and exposure ledger an earlier build kept, as the adoption at
// the first write will give them to this marketplace, and adopts nothing itself.
func TestTheFirstReadAfterAnUpgradeSeesTheEarlierBuildsState(t *testing.T) {
	sender, dir := newJournalSigner(t)
	prefix := filepath.Join(dir, "146-"+sender.Hex())
	require.NoError(t, os.WriteFile(prefix+dutyJournalSuffix, []byte(`{"Next":77}`), 0o600))
	require.NoError(t, os.WriteFile(prefix+exposureJournalSuffix, []byte(`[{"client":"legacy"}]`), 0o600))
	client := journalClient(t, dir, firstJournalMarketplace)
	state, err := client.DutyState(t.Context())
	require.NoError(t, err)
	require.Equal(t, DutyState{Next: 77}, state)
	exposure, err := client.ExposureLedger(t.Context())
	require.NoError(t, err)
	require.JSONEq(t, `[{"client":"legacy"}]`, string(exposure))
	require.NoFileExists(t, prefix+marketplaceBindingSuffix, "a read binds nothing")
	require.FileExists(t, prefix+dutyJournalSuffix, "a read adopts nothing")

	require.NoError(t, client.ForgetBonded(t.Context(), common.HexToHash("0x11")))
	require.NoFileExists(t, prefix+dutyJournalSuffix, "the first write adopts")
	state, err = client.DutyState(t.Context())
	require.NoError(t, err)
	require.Equal(t, DutyState{Next: 77}, state)
}

// The start-up check only reads: it leaves another idle marketplace's binding where it is and is still refused
// where that marketplace holds a record.
func TestTheStartUpCheckLeavesAnotherIdleMarketplacesBinding(t *testing.T) {
	sender, dir := newJournalSigner(t)
	holder := journalClient(t, dir, firstJournalMarketplace)
	job := common.HexToHash("0x11")
	require.NoError(t, holder.RememberBonded(t.Context(), job, []byte(`{}`)))
	require.NoError(t, holder.ForgetBonded(t.Context(), job))
	marker := filepath.Join(dir, "146-"+sender.Hex()+marketplaceBindingSuffix)
	before, err := os.Stat(marker)
	require.NoError(t, err)
	content, err := os.ReadFile(marker)
	require.NoError(t, err)
	other := journalClient(t, dir, secondJournalMarketplace).cfg.withMarketplace(secondJournalMarketplace)
	_, err = CheckJournal(t.Context(), other)
	require.NoError(t, err)
	requireSameMarker(t, marker, before, content)
	require.NoError(t, holder.RememberBonded(t.Context(), job, []byte(`{}`)))
	var refusal *ForeignJournalError
	_, err = CheckJournal(t.Context(), other)
	require.ErrorAs(t, err, &refusal)
}

// The start-up check of a journal an earlier build wrote before the binding passes and reports its job records,
// which the first marketplace that writes to it takes, and binds nothing.
func TestTheStartUpCheckReportsTheRecordsOfAnUnboundJournal(t *testing.T) {
	sender, dir := newJournalSigner(t)
	prefix := filepath.Join(dir, "146-"+sender.Hex())
	require.NoError(t, os.WriteFile(prefix+recordSeparator+common.HexToHash("0x11").Hex()+bondedRecordSuffix, []byte(`{}`), 0o600))
	cfg := journalClient(t, dir, firstJournalMarketplace).cfg.withMarketplace(firstJournalMarketplace)
	unbound, err := CheckJournal(t.Context(), cfg)
	require.NoError(t, err)
	require.Equal(t, UnboundJournal{Dir: dir, Signer: sender, Records: 1}, unbound)
	require.NoFileExists(t, prefix+marketplaceBindingSuffix, "the check binds nothing")
}

// A bound journal's records belong to its marketplace: the start-up check reports none.
func TestTheStartUpCheckReportsNoRecordsOfABoundJournal(t *testing.T) {
	_, dir := newJournalSigner(t)
	client := journalClient(t, dir, firstJournalMarketplace)
	require.NoError(t, client.RememberBonded(t.Context(), common.HexToHash("0x11"), []byte(`{}`)))
	unbound, err := CheckJournal(t.Context(), client.cfg.withMarketplace(firstJournalMarketplace))
	require.NoError(t, err)
	require.Zero(t, unbound.Records)
}

// The start-up check of a journal nobody wrote yet reports no records and creates nothing.
func TestTheStartUpCheckOfAnAbsentJournalReportsNothing(t *testing.T) {
	_, parent := newJournalSigner(t)
	dir := filepath.Join(parent, "sonic")
	client := journalClient(t, dir, firstJournalMarketplace)
	unbound, err := CheckJournal(t.Context(), client.cfg.withMarketplace(firstJournalMarketplace))
	require.NoError(t, err)
	require.Zero(t, unbound.Records)
	require.NoDirExists(t, dir)
}
