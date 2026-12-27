//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

type retirementStoreFixture struct {
	app      *App
	journal  *firstRunJournal
	identity firstRunIdentity
	evidence retirementEvidence
	gitDir   string
	remote   string
	foreign  string
}

func newRetirementStoreFixture(t *testing.T) retirementStoreFixture {
	t.Helper()
	ctx := t.Context()
	repo := deferredTagsErrorsFixture(t)
	dir, err := repo.app.git.GitDir(ctx)
	require.NoError(t, err)
	run := runJournalErrorsRun("a")
	j, err := openFirstRunJournal(dir, run)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, j.close()) })
	identity := runJournalErrorsIdentity(t, run)
	identity.BootstrapOID, identity.Generation = runJournalErrorsOID("d"), "generation"
	identity.LedgerRootOID = runJournalErrorsOID("e")
	local := gitx.LockAttemptTagPrefix + run
	fixtureGit(t, repo.app.root, "update-ref", "refs/tags/"+local, repo.object)
	remote, err := repo.app.git.RemotePushURL(ctx, deferredTagsErrorsRemote)
	require.NoError(t, err)
	require.NoError(t, repo.app.git.PushObjectToTag(ctx, remote, repo.object, release.LockTagName))
	identity.PreparedLocks = map[string]release.PreparedLockIdentity{"": {Run: run, Remote: remote, LocalTag: local, Object: repo.object}}
	require.NoError(t, j.write(identity))
	return retirementStoreFixture{app: repo.app, journal: j, identity: identity,
		evidence: retirementEvidence{Head: runJournalErrorsOID("f"), Evidence: []byte(`{"verified":"fixture"}`)},
		gitDir:   dir, remote: remote, foreign: repo.unpushed}
}

func TestRetirementStoreRequiresAnExactLockBeforeProof(t *testing.T) {
	ctx := t.Context()
	f := newRetirementStoreFixture(t)
	object := f.identity.PreparedLocks[""].Object
	require.NoError(t, f.app.git.DeleteRemoteTagLease(ctx, f.remote, release.LockTagName, object))
	verify := func(context.Context) error { return nil }
	require.ErrorContains(t, f.app.finishRetirement(ctx, f.journal, f.identity, f.evidence, verify), "absent without its exact return receipt")
	proof, err := readRetirementProof(f.journal)
	require.NoError(t, err)
	require.Nil(t, proof)
	active, err := readActiveRun(filepath.Join(filepath.Dir(f.journal.dir), firstRunJournalActiveLocatorFileName))
	require.NoError(t, err)
	require.Equal(t, f.identity.Run, active)

	require.NoError(t, f.app.git.PushObjectToTag(ctx, f.remote, f.foreign, release.LockTagName))
	require.ErrorContains(t, f.app.finishRetirement(ctx, f.journal, f.identity, f.evidence, verify), "was replaced")
	lock, err := f.app.git.RemoteTagObject(ctx, f.remote, release.LockTagName)
	require.NoError(t, err)
	require.Equal(t, f.foreign, lock)
}

func TestRetirementStoreRechecksProofAndResumesAfterLocatorCut(t *testing.T) {
	ctx := t.Context()
	f := newRetirementStoreFixture(t)
	cut := errors.New("simulated cut after preparing retirement")
	verification := 0
	verify := func(context.Context) error {
		verification++
		if verification == 2 {
			return cut
		}
		return nil
	}
	require.ErrorIs(t, f.app.finishRetirement(ctx, f.journal, f.identity, f.evidence, verify), cut)
	proof, err := readRetirementProof(f.journal)
	require.NoError(t, err)
	require.Equal(t, retirementPrepared, proof.Stage)
	proofPath := filepath.Join(f.journal.dir, retirementProofFile)
	original, err := os.ReadFile(proofPath)
	require.NoError(t, err)
	verify = func(context.Context) error { return os.Remove(proofPath) }
	require.ErrorContains(t, f.app.finishRetirement(ctx, f.journal, f.identity, f.evidence, verify), "durable retirement proof changed")
	lock, err := f.app.git.RemoteTagObject(ctx, f.remote, release.LockTagName)
	require.NoError(t, err)
	require.Equal(t, f.identity.PreparedLocks[""].Object, lock)
	require.NoError(t, os.WriteFile(proofPath, original, 0o600))

	require.NoError(t, f.app.finishRetirement(ctx, f.journal, f.identity, f.evidence, func(context.Context) error { return nil }))
	completed, err := readRetirementProof(f.journal)
	require.NoError(t, err)
	require.Equal(t, proof.Action, completed.Action)
	require.Equal(t, retirementCompleted, completed.Stage)
	lock, receipt, err := f.app.git.RetirementLockRefs(ctx, f.remote, retirementReceiptRef(*proof, ""))
	require.NoError(t, err)
	require.Empty(t, lock)
	require.Equal(t, f.identity.PreparedLocks[""].Object, receipt)
	activePath := filepath.Join(filepath.Dir(f.journal.dir), firstRunJournalActiveLocatorFileName)
	require.NoFileExists(t, activePath)

	// A cut after locator unlink leaves the ready proof. An intervening new
	// run can take the checkout without the older retry touching its locator.
	completed.Stage = retirementReady
	require.NoError(t, writeRetirementProof(f.journal, *completed))
	require.NoError(t, f.journal.close())
	next := runJournalErrorsRun("b")
	newRun, err := openFirstRunJournal(f.gitDir, next)
	require.NoError(t, err)
	require.NoError(t, newRun.close())
	retained, err := openRetirementJournal(f.gitDir, f.identity.Run)
	require.NoError(t, err)
	defer retained.close()
	require.NoError(t, f.app.finishRetirement(ctx, retained, f.identity, completed.Evidence, nil))
	active, err := readActiveRun(activePath)
	require.NoError(t, err)
	require.Equal(t, next, active)
	proof, err = readRetirementProof(retained)
	require.NoError(t, err)
	require.Equal(t, retirementCompleted, proof.Stage)
}

type retirementLostReply struct {
	retirementLockTransport
	writes int
}

func (r *retirementLostReply) ReturnRetirementLock(ctx context.Context, remote, ref, expected string) error {
	r.writes++
	if err := r.retirementLockTransport.ReturnRetirementLock(ctx, remote, ref, expected); err != nil {
		return err
	}
	return errors.New("remote transaction completed before the response was lost")
}

func TestRetirementStoreSettlesLostReplyAndPreservesReplacementBeforeLocator(t *testing.T) {
	ctx := t.Context()
	f := newRetirementStoreFixture(t)
	cut := errors.New("cut before the lock return")
	checks := 0
	err := f.app.finishRetirement(ctx, f.journal, f.identity, f.evidence, func(context.Context) error {
		checks++
		if checks == 2 {
			return cut
		}
		return nil
	})
	require.ErrorIs(t, err, cut)
	proof, err := readRetirementProof(f.journal)
	require.NoError(t, err)
	targets, err := f.app.retirementTargets(ctx, f.identity)
	require.NoError(t, err)
	require.Len(t, targets, 1)
	lost := &retirementLostReply{retirementLockTransport: targets[0].git}
	targets[0].git = lost
	checks = 0
	verify := func(ctx context.Context) error {
		checks++
		if checks == 2 {
			return f.app.git.PushObjectToTag(ctx, f.remote, f.foreign, release.LockTagName)
		}
		return nil
	}
	require.ErrorContains(t, f.app.returnRetirementLocks(ctx, f.journal, proof, targets, verify), "was replaced")
	require.Equal(t, 1, lost.writes)
	lock, receipt, err := f.app.git.RetirementLockRefs(ctx, f.remote, retirementReceiptRef(*proof, ""))
	require.NoError(t, err)
	require.Equal(t, f.foreign, lock)
	require.Equal(t, f.identity.PreparedLocks[""].Object, receipt, "the receipt proves the exact lost reply was settled")
	active, err := readActiveRun(filepath.Join(filepath.Dir(f.journal.dir), firstRunJournalActiveLocatorFileName))
	require.NoError(t, err)
	require.Equal(t, f.identity.Run, active)
	require.ErrorContains(t, f.app.finishRetirement(ctx, f.journal, f.identity, f.evidence, func(context.Context) error { return nil }), "was replaced")
}

func TestRetirementStoreBindsProofToOriginalCheckoutDirectory(t *testing.T) {
	ctx := t.Context()
	f := newRetirementStoreFixture(t)
	cut := errors.New("cut after the proof became durable")
	checks := 0
	err := f.app.finishRetirement(ctx, f.journal, f.identity, f.evidence, func(context.Context) error {
		checks++
		if checks == 2 {
			return cut
		}
		return nil
	})
	require.ErrorIs(t, err, cut)
	original, err := os.ReadFile(filepath.Join(f.journal.dir, retirementProofFile))
	require.NoError(t, err)
	require.NoError(t, f.journal.close())

	moved := f.gitDir + "-original"
	require.NoError(t, os.Rename(f.gitDir, moved))
	require.NoError(t, os.Mkdir(f.gitDir, 0o700))
	// Reuse the spelling and exact journal, but change the checkout inode.
	protected := filepath.Join(f.gitDir, firstRunJournalApplicationDirectoryName)
	require.NoError(t, os.Rename(filepath.Join(moved, firstRunJournalApplicationDirectoryName), protected))
	j, err := openRetirementJournal(f.gitDir, f.identity.Run)
	require.NoError(t, err)
	proof, err := readRetirementProof(j)
	require.ErrorContains(t, err, "differs from this retained checkout")
	require.Nil(t, proof)
	require.NoError(t, j.close())

	require.NoError(t, os.Rename(protected, filepath.Join(moved, firstRunJournalApplicationDirectoryName)))
	require.NoError(t, os.Remove(f.gitDir))
	require.NoError(t, os.Rename(moved, f.gitDir))
	j, err = openRetirementJournal(f.gitDir, f.identity.Run)
	require.NoError(t, err)
	defer j.close()
	proof, err = readRetirementProof(j)
	require.NoError(t, err)
	require.Equal(t, retirementPrepared, proof.Stage)
	observed, err := os.ReadFile(filepath.Join(j.dir, retirementProofFile))
	require.NoError(t, err)
	require.Equal(t, original, observed)
	lock, err := f.app.git.RemoteTagObject(ctx, f.remote, release.LockTagName)
	require.NoError(t, err)
	require.Equal(t, f.identity.PreparedLocks[""].Object, lock)
}

func TestRetirementStoreStopsLaterReturnWhenEarlierLockIsReplaced(t *testing.T) {
	ctx := t.Context()
	f := newRetirementStoreFixture(t)
	second := t.TempDir()
	fixtureGit(t, second, "init", "--bare", "-q")
	old := f.identity.PreparedLocks[""].Object
	require.NoError(t, f.app.git.PushObjectToTag(ctx, second, old, release.LockTagName))
	later := f.identity.PreparedLocks[""]
	later.Remote = second
	f.identity.PreparedLocks["source"] = later
	require.NoError(t, f.journal.write(f.identity))
	checkout, checkoutID, err := retirementCheckout(f.journal)
	require.NoError(t, err)
	targets := []retirementLockTarget{
		{retirementLock: retirementLock{Directory: f.gitDir, DestinationDigest: retirementHash([]byte(f.remote)),
			Ref: retirementReleaseRef, Object: old}, remote: f.remote, git: f.app.git},
		{retirementLock: retirementLock{Repository: "source", Directory: f.gitDir,
			DestinationDigest: retirementHash([]byte(second)), Ref: retirementReleaseRef, Object: old}, remote: second, git: f.app.git},
	}
	proof := retirementProof{Version: retirementProofVersion, Nonce: "fixture", Stage: retirementPrepared,
		Checkout: checkout, CheckoutID: checkoutID, Run: f.identity.Run, Generation: f.identity.Generation,
		BootstrapOID: f.identity.BootstrapOID, LedgerRootOID: f.identity.LedgerRootOID,
		IdentityDigest: retirementIdentityDigest(f.identity), Evidence: f.evidence,
		Locks: []retirementLock{targets[0].retirementLock, targets[1].retirementLock}}
	proof.Action = retirementAction(proof)
	require.NoError(t, writeRetirementProof(f.journal, proof))
	checks := 0
	verify := func(ctx context.Context) error {
		checks++
		if checks == 2 {
			return f.app.git.PushObjectToTag(ctx, f.remote, f.foreign, release.LockTagName)
		}
		return nil
	}
	require.ErrorContains(t, f.app.returnRetirementLocks(ctx, f.journal, &proof, targets, verify), "was replaced")
	lock, receipt, err := f.app.git.RetirementLockRefs(ctx, f.remote, retirementReceiptRef(proof, ""))
	require.NoError(t, err)
	require.Equal(t, f.foreign, lock)
	require.Equal(t, old, receipt)
	lock, receipt, err = f.app.git.RetirementLockRefs(ctx, second, retirementReceiptRef(proof, "source"))
	require.NoError(t, err)
	require.Equal(t, old, lock)
	require.Empty(t, receipt)
	require.FileExists(t, filepath.Join(filepath.Dir(f.journal.dir), firstRunJournalActiveLocatorFileName))
}
