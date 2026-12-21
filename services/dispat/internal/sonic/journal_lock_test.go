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
	require.NoError(t, err, "an idle journal moves")
	require.Equal(t, `"`+secondJournalMarketplace.Hex()+`"`, readJournalMarker(t, dir, sender), "the move is written")
	require.NoError(t, second.RememberBonded(t.Context(), secondJob, []byte(`{"of":"b"}`)))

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

// A failed adoption of an earlier build's journal is tried again by the next use.
func TestFailedAdoptionIsTriedAgain(t *testing.T) {
	sender, dir := newJournalSigner(t)
	prefix := filepath.Join(dir, "146-"+sender.Hex())
	require.NoError(t, os.WriteFile(prefix+marketplaceBindingSuffix, []byte(`"`+firstJournalMarketplace.Hex()+`"`), 0o600))
	require.NoError(t, os.WriteFile(prefix+dutyJournalSuffix, []byte(`{"Next":77}`), 0o600))
	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	client := journalClient(t, dir, firstJournalMarketplace)
	_, err := client.DutyState(t.Context())
	require.ErrorIs(t, err, os.ErrPermission)
	require.NoError(t, os.Chmod(dir, 0o700))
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
	state, err := journalClient(t, dir, firstJournalMarketplace).DutyState(t.Context())
	require.NoError(t, err)
	require.Equal(t, DutyState{Next: 500}, state)
}

// A miner starts its reveal resumption and its duty loop at once, each with its own client, on a journal an earlier
// build wrote: both start, and the unnamed journals end up named exactly once.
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
		group.Go(func() { <-start; _, errs[0] = reveals.PendingReveals(t.Context()) })
		group.Go(func() { <-start; _, errs[1] = duty.DutyState(t.Context()) })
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
	require.NoError(t, fsx.LockExclusive(t.Context(), holder))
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
