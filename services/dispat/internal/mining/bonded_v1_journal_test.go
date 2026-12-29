//go:build !tinygo

package mining

import (
	"context"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/fsx"
	"github.com/yohimik/kit/pkg/clock"
)

func v1PrivateTestRoot(t *testing.T) string {
	t.Helper()
	path := t.TempDir()
	require.NoError(t, os.Chmod(path, 0700))
	return path
}

func v1JournalFixture(t *testing.T) (v1Journal, v1JobRef, Work, string) {
	t.Helper()
	journal := v1Journal{root: v1PrivateTestRoot(t), scheduler: clock.System{}}
	job := v1JobRef{ChainID: 146, Version: 1, Genesis: [32]byte{1}, Marketplace: [20]byte{2}, JobID: [32]byte{3}}
	work := newV1OfferedWork(job)
	key, err := v1OfferIdentity(job, work)
	require.NoError(t, err)
	var path string
	require.NoError(t, journal.withFile(t.Context(), key, func(base string) error { path = base; return nil }))
	return journal, job, work, path
}

type v1SignerProbe struct{ prepared int }

func (probe *v1SignerProbe) prepareV1Git(v1AttemptKey, v1GitStage, []byte) ([]byte, error) {
	probe.prepared++
	return []byte("signed"), nil
}

func (*v1SignerProbe) publishV1Git(context.Context, v1AttemptKey, v1GitStage, []byte) error {
	return nil
}

func (*v1SignerProbe) readV1Git(context.Context, v1AttemptKey, v1GitStage, string) ([]byte, []byte, error) {
	return nil, nil, errV1GitMissing
}

func TestBondedV1ResultKeyWritePrecedesOfferSigning(t *testing.T) {
	t.Run("unsafe root and lock refuse before any write", checkV1JournalAccess)
	t.Run("invalid or oversized record refuses", checkV1JournalRecords)
	t.Run("saved offer and recipient cannot change", checkV1JournalOfferIdentity)

	journal, job, work, base := v1JournalFixture(t)
	wire := &v1SignerProbe{}
	e := v1Exchange{journal: journal, wire: wire}
	require.NoError(t, os.Mkdir(base+".key", 0700))
	_, err := e.openOffer(t.Context(), job, work)
	require.ErrorIs(t, err, errV1ResultKey)
	require.Zero(t, wire.prepared)
	require.NoError(t, os.Remove(base+".key"))
	offer, err := e.openOffer(t.Context(), job, work)
	require.NoError(t, err)
	require.Equal(t, 1, wire.prepared)
	require.NotZero(t, offer.Work.Recipient)
	info, err := os.Stat(base + ".key")
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	dir, err := os.Stat(filepath.Dir(base))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0700), dir.Mode().Perm())
	_, err = e.openOffer(t.Context(), job, work)
	require.NoError(t, err)
	require.Equal(t, 1, wire.prepared)
}

func TestBondedV1ResultKeyIsRemovedAfterStorageExpiryOrRetirement(t *testing.T) {
	t.Run("invalid cleanup leaves evidence and permits retry", checkV1JournalCleanupFaults)
	t.Run("restart-inside-window", testV1RestartInsideDeliveryWindow)
	t.Run("expiry-while-waiting", testV1DeliveryExpiresWhileWaiting)

	t.Run("strictly qualified", func(t *testing.T) {
		journal, job, work, base := v1JournalFixture(t)
		offer, err := journal.prepareOffer(t.Context(), job, work)
		require.NoError(t, err)
		foreign := offer
		foreign.Work.Recipient[0] ^= 0xff
		_, err = journal.resultWindow(t.Context(), foreign, true)
		require.ErrorIs(t, err, errV1ResultKey)
		require.FileExists(t, base+".key")
		for _, edit := range []func(*v1JobRef, *Work){
			func(job *v1JobRef, _ *Work) { job.Marketplace[0]++ },
			func(job *v1JobRef, work *Work) { job.JobID[0]++; work.JobID = "0x" + hex.EncodeToString(job.JobID[:]) },
			func(_ *v1JobRef, work *Work) { work.ID = "other-offer" },
		} {
			otherJob, otherWork := job, offer.Work
			edit(&otherJob, &otherWork)
			_, err = journal.prepareOffer(t.Context(), otherJob, otherWork)
			require.ErrorIs(t, err, errV1ResultKey)
		}
		require.NoError(t, journal.retireOffer(t.Context(), offer.Key))
		require.NoFileExists(t, base+".key")
		_, err = journal.prepareOffer(t.Context(), job, work)
		require.ErrorIs(t, err, errV1ResultKey)
	})

	t.Run("expiry cleans corrupt key and exact temp", func(t *testing.T) {
		journal, job, work, base := v1JournalFixture(t)
		now := newV1TestClock()
		journal.scheduler = now
		offer, err := journal.prepareOffer(t.Context(), job, work)
		require.NoError(t, err)
		require.NoError(t, v1Write(base+".key", v1StoredResultKey{Offer: offer.Key, Secret: []byte{1, 2}}))
		pending := base + ".key.tmp-interrupted"
		unrelated := base + ".unrelated.tmp-interrupted"
		require.NoError(t, os.WriteFile(pending, []byte("interrupted"), 0600))
		require.NoError(t, os.WriteFile(unrelated, []byte("different"), 0600))
		_, err = journal.resultWindow(t.Context(), offer, true)
		require.NoError(t, err)
		_, err = journal.loadDeliveryKey(t.Context(), offer)
		require.ErrorIs(t, err, errV1ResultKey)
		require.FileExists(t, base+".key")
		now.Advance(graced(deliveryTimeout))
		_, err = journal.resultWindow(t.Context(), offer, false)
		require.ErrorIs(t, err, errV1DeliveryExpired)
		require.NoFileExists(t, pending)
		require.NoFileExists(t, base+".key")
		require.FileExists(t, unrelated)
	})

	t.Run("orphan key cannot recreate offer", func(t *testing.T) {
		journal, job, work, base := v1JournalFixture(t)
		offer, err := journal.prepareOffer(t.Context(), job, work)
		require.NoError(t, err)
		require.NoError(t, os.Remove(base+".offer"))
		_, err = journal.prepareOffer(t.Context(), job, work)
		require.ErrorIs(t, err, errV1ResultKey)
		require.NoError(t, journal.retireOffer(t.Context(), offer.Key))
		require.NoFileExists(t, base+".key")
	})

	t.Run("early cancellation keeps the original deadline", func(t *testing.T) {
		fixture := newV1ExchangeFixture(t, true)
		now := newV1TestClock()
		fixture.coordinator.journal.scheduler = now
		fixture.pay(t)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := fixture.coordinator.receive(ctx, fixture.spec)
		require.ErrorIs(t, err, context.Canceled)
		offer := fixture.spec.Offer
		deadline, err := fixture.coordinator.journal.resultWindow(t.Context(), offer, false)
		require.NoError(t, err)
		require.Equal(t, now.Now().Add(graced(deliveryTimeout)), deadline)
		_, err = fixture.coordinator.journal.loadDeliveryKey(t.Context(), offer)
		require.NoError(t, err)
		now.Set(deadline)
		_, err = fixture.coordinator.receive(t.Context(), fixture.spec)
		require.ErrorIs(t, err, errV1DeliveryExpired)
	})
}

func checkV1JournalAccess(t *testing.T) {
	ctx := t.Context()
	blocked := func(string) error {
		t.Fatal("an unsafe journal reached its write callback")
		return nil
	}
	insecure := t.TempDir()
	require.NoError(t, os.Chmod(insecure, 0755))
	for _, root := range []string{"", filepath.Join(t.TempDir(), "absent"), insecure} {
		journal := v1Journal{root: root, scheduler: clock.System{}}
		require.ErrorIs(t, journal.withFile(ctx, v1AttemptKey{}, blocked), errV1Journal)
	}

	journal, job, work, base := v1JournalFixture(t)
	key, err := v1OfferIdentity(job, work)
	require.NoError(t, err)
	dir := filepath.Dir(base)
	require.NoError(t, os.Chmod(dir, 0755))
	require.ErrorIs(t, journal.withFile(ctx, key, blocked), errV1Journal)
	require.NoError(t, os.Chmod(dir, 0700))

	require.ErrorIs(t, journal.withFile(ctx, make(chan string), blocked), errV1ExchangeMismatch)
	noClock := journal
	noClock.scheduler = nil
	require.ErrorIs(t, noClock.withFile(ctx, key, blocked), errV1Journal)

	lockName := base + ".lock"
	require.NoError(t, os.Remove(lockName))
	require.NoError(t, os.Mkdir(lockName, 0700))
	require.ErrorIs(t, journal.withFile(ctx, key, blocked), errV1Journal)
	require.NoError(t, os.Remove(lockName))

	lock, err := fsx.OpenLockFile(lockName, 0600)
	require.NoError(t, err)
	defer lock.Close()
	require.NoError(t, fsx.LockExclusive(ctx, clock.System{}, lock))
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	require.ErrorIs(t, journal.withFile(cancelled, key, blocked), context.Canceled)
	fsx.UnlockExclusive(lock)

	// A refused or cancelled acquisition must leave the exact lock reusable.
	require.NoError(t, journal.withFile(ctx, key, func(path string) error {
		require.Equal(t, base, path)
		return nil
	}))
}

func checkV1JournalRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	require.ErrorIs(t, v1Write(path, make(chan string)), errV1Journal)
	require.NoFileExists(t, path)
	missing := filepath.Join(path, "missing")
	require.ErrorIs(t, v1Write(missing, v1OfferKey{}), errV1Journal)
	require.ErrorIs(t, v1Sync(missing), errV1Journal)
	require.ErrorIs(t, v1ClearKeyTemps(filepath.Join(path, "offer")), errV1Journal)

	var got v1OfferKey
	require.NoError(t, os.WriteFile(path, []byte(`{}`), 0600))
	require.NoError(t, os.Chmod(path, 0644))
	found, err := v1Read(path, &got)
	require.ErrorIs(t, err, errV1Journal)
	require.False(t, found)
	require.NoError(t, os.Chmod(path, 0600))

	require.NoError(t, os.Truncate(path, maxV1JournalBytes+1))
	found, err = v1Read(path, &got)
	require.ErrorIs(t, err, errV1Journal)
	require.False(t, found)
	require.NoError(t, os.WriteFile(path, []byte(`{"Job":`), 0600))
	found, err = v1Read(path, &got)
	require.ErrorIs(t, err, errV1Journal)
	require.False(t, found)

	want := v1OfferKey{Offer: [32]byte{9}}
	require.NoError(t, v1Write(path, want))
	found, err = v1Read(path, &got)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, want, got)
}

func checkV1JournalOfferIdentity(t *testing.T) {
	journal, job, work, base := v1JournalFixture(t)
	ctx := t.Context()
	unqualified := work
	unqualified.Terms.IsBonded = false
	_, err := journal.prepareOffer(ctx, job, unqualified)
	require.ErrorIs(t, err, errV1ExchangeMismatch)
	require.NoFileExists(t, base+".offer")
	require.NoFileExists(t, base+".key")

	pending := base + ".key.tmp-occupied"
	require.NoError(t, os.Mkdir(pending, 0700))
	_, err = journal.prepareOffer(ctx, job, work)
	require.ErrorIs(t, err, errV1Journal)
	require.NoFileExists(t, base+".offer")
	require.NoFileExists(t, base+".key")
	require.DirExists(t, pending)
	require.NoError(t, os.Remove(pending))

	require.NoError(t, os.WriteFile(base+".offer", []byte(`{"Work":`), 0600))
	_, err = journal.prepareOffer(ctx, job, work)
	require.ErrorIs(t, err, errV1Journal)
	require.NoFileExists(t, base+".key")
	require.NoError(t, os.Remove(base+".offer"))
	offer, err := journal.prepareOffer(ctx, job, work)
	require.NoError(t, err)

	differentRecipient := offer.Work
	differentRecipient.Recipient[0] ^= 1
	_, err = journal.prepareOffer(ctx, job, differentRecipient)
	require.ErrorIs(t, err, errV1ExchangeMismatch)
	unchanged, err := journal.prepareOffer(ctx, job, offer.Work)
	require.NoError(t, err)
	require.Equal(t, offer, unchanged)

	secret, err := v1ReadResultKey(base+".key", offer)
	require.NoError(t, err)
	wrongKey := offer.Key
	wrongKey.Offer[0] ^= 1
	require.NoError(t, v1Write(base+".key", v1StoredResultKey{Offer: wrongKey, Secret: secret[:]}))
	_, err = journal.prepareOffer(ctx, job, work)
	require.ErrorIs(t, err, errV1ResultKey)

	zero := [32]byte{}
	require.NoError(t, v1Write(base+".key", v1StoredResultKey{Offer: offer.Key, Secret: zero[:]}))
	_, err = journal.prepareOffer(ctx, job, work)
	require.ErrorIs(t, err, errV1ResultKey)

	// Change an unclamped scalar bit so the stored secret still has the
	// expected shape but derives a different recipient.
	foreignSecret := secret
	foreignSecret[1] ^= 1
	require.NoError(t, v1Write(base+".key", v1StoredResultKey{Offer: offer.Key, Secret: foreignSecret[:]}))
	_, err = journal.prepareOffer(ctx, job, work)
	require.ErrorIs(t, err, errV1ResultKey)
}

func checkV1JournalCleanupFaults(t *testing.T) {
	journal, job, work, base := v1JournalFixture(t)
	now := newV1TestClock()
	journal.scheduler = now
	ctx := t.Context()
	offer, err := journal.prepareOffer(ctx, job, work)
	require.NoError(t, err)

	invalid := offer
	invalid.Work.Recipient = [32]byte{}
	_, err = journal.resultWindow(ctx, invalid, true)
	require.ErrorIs(t, err, errV1ExchangeMismatch)
	require.ErrorIs(t, journal.retireOffer(ctx, v1OfferKey{}), errV1ExchangeMismatch)
	require.FileExists(t, base+".key")

	require.NoError(t, os.Chmod(base+".offer", 0644))
	_, err = journal.resultWindow(ctx, offer, true)
	require.ErrorIs(t, err, errV1Journal)
	require.FileExists(t, base+".key")
	require.NoError(t, os.Chmod(base+".offer", 0600))

	pending := base + ".key.tmp-occupied"
	require.NoError(t, os.Mkdir(pending, 0700))
	_, err = journal.resultWindow(ctx, offer, true)
	require.ErrorIs(t, err, errV1Journal)
	require.ErrorIs(t, journal.retireOffer(ctx, offer.Key), errV1Journal)
	require.FileExists(t, base+".key")
	require.DirExists(t, pending)
	require.NoError(t, os.Remove(pending))

	_, err = journal.loadDeliveryKey(ctx, offer)
	require.ErrorIs(t, err, errV1DeliveryPending)
	deadline, err := journal.resultWindow(ctx, offer, true)
	require.NoError(t, err)
	require.ErrorIs(t, journal.retireOffer(ctx, offer.Key), errV1ExchangeMismatch)
	secret, err := journal.loadDeliveryKey(ctx, offer)
	require.NoError(t, err)
	require.NotZero(t, secret)

	keyBytes, err := os.ReadFile(base + ".key")
	require.NoError(t, err)
	require.NoError(t, os.Remove(base+".key"))
	require.NoError(t, os.Mkdir(base+".key", 0700))
	occupied := filepath.Join(base+".key", "occupied")
	require.NoError(t, os.WriteFile(occupied, keyBytes, 0600))
	secret, err = journal.loadDeliveryKey(ctx, offer)
	require.ErrorIs(t, err, errV1ResultKey)
	require.Zero(t, secret)
	now.Set(deadline)
	_, err = journal.resultWindow(ctx, offer, false)
	require.ErrorIs(t, err, errV1Journal)
	require.FileExists(t, occupied)
	require.FileExists(t, base+".offer")

	require.NoError(t, os.Remove(occupied))
	require.NoError(t, os.Remove(base+".key"))
	require.NoError(t, os.WriteFile(base+".key", keyBytes, 0600))
	_, err = journal.resultWindow(ctx, offer, true)
	require.ErrorIs(t, err, errV1DeliveryExpired)
	require.NoFileExists(t, base+".key")
	require.FileExists(t, base+".offer")
	require.NoError(t, journal.retireOffer(ctx, offer.Key))
}

func newV1TestClock() *clock.Mock {
	return clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Now().UTC()}})
}

func testV1RestartInsideDeliveryWindow(t *testing.T) {
	fixture := newV1ExchangeFixture(t, true)
	fixture.approve(t)
	run := func(context.Context, Work) (outcome, error) { return v1TestOutput(), nil }
	require.NoError(t, fixture.miner.activateAndRun(t.Context(), fixture.spec, fixture.inputs, run))
	fixture.pay(t)
	spec := fixture.spec
	first := fixture.coordinator
	now := newV1TestClock()
	first.journal.scheduler = now
	interrupted, stop := context.WithCancel(t.Context())
	t.Cleanup(stop)
	first.wire = v1FaultWire{v1Wire: first.wire, stage: v1GitResult, readFault: func(_, _ []byte, err error) ([]byte, []byte, error) {
		require.ErrorIs(t, err, errV1GitMissing)
		stop()
		return nil, nil, err
	}}
	_, err := first.receive(interrupted, spec)
	require.ErrorIs(t, err, context.Canceled)
	deadline, err := first.journal.resultWindow(t.Context(), spec.Offer, false)
	require.NoError(t, err)
	require.Equal(t, now.Now().Add(graced(deliveryTimeout)), deadline)

	restarted := fixture.coordinator
	advanced := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: now.Now().Add(graced(deliveryTimeout) / 2)}})
	restarted.journal.scheduler = advanced
	reopened, err := restarted.journal.resultWindow(t.Context(), spec.Offer, true)
	require.NoError(t, err)
	require.Equal(t, deadline, reopened)
	stale := spec
	stale.Attempt.Generation++
	_, err = restarted.receive(t.Context(), stale)
	require.ErrorIs(t, err, errV1Unavailable)
	require.NoError(t, fixture.miner.deliver(t.Context(), spec))

	damaged := restarted
	damaged.wire = v1FaultWire{v1Wire: restarted.wire, stage: v1GitResult, readFault: v1ChangedBody(t, func(ciphertext *[]byte) {
		*ciphertext = []byte("not authenticated ciphertext")
	})}
	_, err = damaged.receive(t.Context(), spec)
	require.ErrorIs(t, err, errV1Unavailable)
	path := v1TestStoredResultPath(restarted.journal.root, spec.Offer.Key)
	require.NoFileExists(t, path)
	withoutStore := restarted
	withoutStore.storeResult = nil
	_, err = withoutStore.receive(t.Context(), spec)
	require.ErrorIs(t, err, errV1ResultStore)

	// Refuse a real atomic rename into this occupied local path. Delivery must keep the original key.
	require.NoError(t, os.Mkdir(path, 0700))
	_, err = restarted.receive(t.Context(), spec)
	require.ErrorIs(t, err, errV1ResultStore)
	_, err = restarted.journal.loadDeliveryKey(t.Context(), spec.Offer)
	require.NoError(t, err)
	require.NoError(t, os.Remove(path))

	otherWork := newV1OfferedWork(spec.Offer.Key.Job)
	otherWork.ID = "different-local-offer"
	other, err := restarted.openOffer(t.Context(), spec.Offer.Key.Job, otherWork)
	require.NoError(t, err)
	result, err := restarted.receive(t.Context(), spec)
	require.NoError(t, err)
	var stored outcome
	found, err := v1Read(path, &stored)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, result, stored)
	require.Equal(t, v1TestOutput().Artifacts, result.Artifacts)
	_, err = restarted.journal.loadDeliveryKey(t.Context(), spec.Offer)
	require.ErrorIs(t, err, errV1ResultKey)
	_, err = restarted.journal.prepareOffer(t.Context(), other.Key.Job, other.Work)
	require.NoError(t, err)
}

func testV1DeliveryExpiresWhileWaiting(t *testing.T) {
	fixture := newV1ExchangeFixture(t, true)
	fixture.approve(t)
	fixture.pay(t)
	now := newV1TestClock()
	e := fixture.coordinator
	e.journal.scheduler = now
	deadline := now.Now().Add(graced(deliveryTimeout))
	e.wire = v1FaultWire{v1Wire: e.wire, stage: v1GitResult, readFault: func(_, _ []byte, err error) ([]byte, []byte, error) {
		require.ErrorIs(t, err, errV1GitMissing)
		now.Set(deadline)
		return nil, nil, err
	}}
	_, err := e.receive(t.Context(), fixture.spec)
	require.ErrorIs(t, err, errV1DeliveryExpired)
	_, err = e.journal.loadDeliveryKey(t.Context(), fixture.spec.Offer)
	require.ErrorIs(t, err, errV1DeliveryExpired)
	require.NoFileExists(t, v1TestStoredResultPath(e.journal.root, fixture.spec.Offer.Key))
}
