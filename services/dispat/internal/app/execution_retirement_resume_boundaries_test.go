//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

func TestCheckoutRetirementResumeBoundaryCutAfterTheReturnBeforeReady(t *testing.T) {
	f := newRetirementStoreFixture(t)
	proof := prepareBoundaryRetirement(t, f)
	ctx := t.Context()
	cut := errors.New("stop after exact lock return before recording ready")
	ref := retirementReceiptRef(proof, "")
	verify := func(ctx context.Context) error {
		lock, receipt, err := f.app.git.RetirementLockRefs(ctx, f.remote, ref)
		if err != nil {
			return err
		}
		if lock == "" && receipt == f.identity.PreparedLocks[""].Object {
			return cut
		}
		return nil
	}
	require.ErrorIs(t, f.app.finishRetirement(ctx, f.journal, f.identity, f.evidence, verify), cut)
	stored, err := readRetirementProof(f.journal)
	require.NoError(t, err)
	require.NotNil(t, stored)
	require.Equal(t, retirementPrepared, stored.Stage)
	require.Equal(t, proof.Action, stored.Action)
	active, err := retirementActiveRun(f.journal)
	require.NoError(t, err)
	require.Equal(t, f.identity.Run, active)
	require.NoError(t, f.app.finishRetirement(ctx, f.journal, f.identity, f.evidence, func(context.Context) error { return nil }))
	stored, err = readRetirementProof(f.journal)
	require.NoError(t, err)
	require.Equal(t, proof.Action, stored.Action)
	require.Equal(t, retirementCompleted, stored.Stage)
}

func TestCheckoutRetirementResumeBoundaryChecksReadyProofAndReceiptBeforeClearing(t *testing.T) {
	for _, test := range []struct {
		name, diagnostic string
		boundary         func(*testing.T, retirementStoreFixture, retirementProof) func()
	}{
		{name: "lost exact receipt", diagnostic: "absent without its exact return receipt",
			boundary: func(t *testing.T, f retirementStoreFixture, ready retirementProof) func() {
				ref := retirementReceiptRef(ready, "")
				require.True(t, filepath.IsAbs(f.remote), "the fixture uses a local bare destination")
				fixtureGit(t, f.remote, "update-ref", "-d", ref)
				return func() { fixtureGit(t, f.remote, "update-ref", ref, f.identity.PreparedLocks[""].Object) }
			}},
		{name: "damaged ready proof", diagnostic: "unexpected EOF",
			boundary: func(t *testing.T, f retirementStoreFixture, ready retirementProof) func() {
				path := filepath.Join(f.journal.dir, retirementProofFile)
				require.NoError(t, os.WriteFile(path, []byte(`{"version":`), 0o600))
				return func() { require.NoError(t, writeRetirementProof(f.journal, ready)) }
			}},
		{name: "damaged active locator", diagnostic: "unsafe active first-node locator",
			boundary: func(t *testing.T, f retirementStoreFixture, _ retirementProof) func() {
				path := filepath.Join(filepath.Dir(f.journal.dir), firstRunJournalActiveLocatorFileName)
				require.NoError(t, os.WriteFile(path, []byte("damaged"), 0o600))
				return func() { require.NoError(t, os.WriteFile(path, []byte(f.identity.Run), 0o600)) }
			}},
		{name: "changed retained identity", diagnostic: "retained run ownership changed",
			boundary: func(t *testing.T, f retirementStoreFixture, _ retirementProof) func() {
				changed := f.identity
				changed.Generation = "replacement-generation"
				require.NoError(t, f.journal.write(changed))
				return func() { require.NoError(t, f.journal.write(f.identity)) }
			}},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newRetirementStoreFixture(t)
			proof := prepareBoundaryRetirement(t, f)
			ctx := t.Context()
			var restore func()
			verify := func(context.Context) error {
				stored, err := readRetirementProof(f.journal)
				if err != nil {
					return err
				}
				if stored != nil && stored.Stage == retirementReady {
					require.Nil(t, restore, "the ready boundary was reached more than once")
					restore = test.boundary(t, f, *stored)
				}
				return nil
			}
			require.ErrorContains(t, f.app.finishRetirement(ctx, f.journal, f.identity, f.evidence, verify), test.diagnostic)
			require.NotNil(t, restore, "the fault must occur after the ready proof is durable")
			require.FileExists(t, filepath.Join(filepath.Dir(f.journal.dir), firstRunJournalActiveLocatorFileName))
			restore()
			stored, err := readRetirementProof(f.journal)
			require.NoError(t, err)
			require.Equal(t, retirementReady, stored.Stage)
			require.Equal(t, proof.Action, stored.Action)
			require.NoError(t, f.app.finishRetirement(ctx, f.journal, f.identity, f.evidence, func(context.Context) error { return nil }))
			active, err := retirementActiveRun(f.journal)
			require.NoError(t, err)
			require.Empty(t, active)
		})
	}
}

func TestCheckoutRetirementResumeBoundaryProtectsTheCompleteFleetLockSet(t *testing.T) {
	f := newRetirementStoreFixture(t)
	ctx := t.Context()
	second := filepath.Join(t.TempDir(), "source")
	old := f.identity.PreparedLocks[""]
	f.identity.PreparedLocks["source"] = old
	_, err := f.app.retirementTargets(ctx, f.identity)
	require.ErrorContains(t, err, `repository "source" is absent from the checkout`)
	f.app.workspace = &config.Workspace{Repositories: []config.Repository{
		{Name: "", Root: f.app.root}, {Name: "source", Root: second},
	}}
	_, err = f.app.retirementTargets(ctx, f.identity)
	require.ErrorContains(t, err, `locating retirement repository "source"`)

	require.NoError(t, os.Mkdir(second, 0o700))
	fixtureGit(t, second, "init", "-q")
	_, err = f.app.retirementTargets(ctx, f.identity)
	require.ErrorContains(t, err, "share a lock destination")

	fixtureGit(t, second, "remote", "add", "ambiguous", f.remote)
	fixtureGit(t, second, "config", "--add", "remote.ambiguous.pushurl", f.remote)
	fixtureGit(t, second, "config", "--add", "remote.ambiguous.pushurl", filepath.Join(t.TempDir(), "second-remote"))
	old.Remote = "ambiguous"
	f.identity.PreparedLocks["source"] = old
	_, err = f.app.retirementTargets(ctx, f.identity)
	require.ErrorContains(t, err, `resolving retirement lock destination for "source"`)
	assertBoundaryRetirementHeld(t, f)
}

func TestCheckoutRetirementResumeBoundaryConflictingOrUnreadableReceiptKeepsLocator(t *testing.T) {
	f := newRetirementStoreFixture(t)
	proof := prepareBoundaryRetirement(t, f)
	ctx := t.Context()
	require.True(t, filepath.IsAbs(f.remote))
	ref := retirementReceiptRef(proof, "")
	fixtureGit(t, f.app.root, "push", "-q", f.remote, f.foreign+":"+ref)
	verify := func(context.Context) error { return nil }
	require.ErrorContains(t, f.app.finishRetirement(ctx, f.journal, f.identity, f.evidence, verify), "conflicts with its return receipt")
	assertBoundaryRetirementHeld(t, f)
	fixtureGit(t, f.remote, "update-ref", "-d", ref)
	displaced := f.remote + "-unavailable"
	require.NoError(t, os.Rename(f.remote, displaced))
	t.Cleanup(func() { require.NoError(t, os.Rename(displaced, f.remote)) })
	require.ErrorContains(t, f.app.finishRetirement(ctx, f.journal, f.identity, f.evidence, verify), "reading retirement lock")
	active, err := retirementActiveRun(f.journal)
	require.NoError(t, err)
	require.Equal(t, f.identity.Run, active)
	retained, err := readRetirementProof(f.journal)
	require.NoError(t, err)
	require.Equal(t, proof.Action, retained.Action)
	require.Equal(t, retirementPrepared, retained.Stage)
}

func TestCheckoutRetirementResumeBoundaryCannotUseAnUnlockedProofOrInvalidEvidence(t *testing.T) {
	f := newRetirementStoreFixture(t)
	verify := func(context.Context) error {
		t.Error("invalid evidence reached mutation verification")
		return nil
	}
	invalid := f.evidence
	invalid.Evidence = json.RawMessage(`{"proof":`)
	require.ErrorContains(t, f.app.finishRetirement(t.Context(), f.journal, f.identity, invalid, verify), "requires the authenticated stopped head and evidence")
	require.NoFileExists(t, filepath.Join(f.journal.dir, retirementProofFile))
	proof := prepareBoundaryRetirement(t, f)
	invalidProof := proof
	invalidProof.Evidence = invalid
	require.Error(t, writeRetirementProof(f.journal, invalidProof))
	unchanged, err := readRetirementProof(f.journal)
	require.NoError(t, err)
	require.Equal(t, proof.Action, unchanged.Action)
	require.NoError(t, f.journal.close())
	_, err = readRetirementProof(f.journal)
	require.ErrorContains(t, err, "requires the checkout and retained run gates")
	missing := filepath.Join(t.TempDir(), "missing-git-dir")
	_, err = openRetirementJournal(missing, f.identity.Run)
	require.ErrorIs(t, err, os.ErrNotExist)
	require.NoDirExists(t, missing)
}

func TestCheckoutRetirementResumeBoundaryRefusesUnreadableOriginalCapacityEvidence(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	require.NoError(t, os.Chmod(root, 0o700))
	nodeName := "original-node"
	authority, err := execution.OpenNodeSlotAuthority(ctx, root, nodeName, 1)
	require.NoError(t, err)
	proof := retirementSlotProof{run: "old-run", Authority: authority.AuthorityID(), original: authority}
	lease, acquired, err := authority.TryReserve(ctx, execution.NodeSlotIntent{Run: proof.run, Task: "old-record", Attempt: 1, Weight: 1})
	require.NoError(t, err)
	require.True(t, acquired)
	require.NoError(t, authority.DisposeRetirementLease(ctx, execution.NodeSlotRetirementDisposition{
		Lease: lease, Evidence: strings.Repeat("a", 40),
	}))
	proof.Dispositions, err = authority.RetirementDispositions(ctx, proof.run)
	require.NoError(t, err)
	require.NoError(t, verifyRetirementSlots(ctx, proof))
	dir := filepath.Join(root, retirementHash([]byte(nodeName)))
	summary := filepath.Join(dir, "slots.json")
	original, err := os.ReadFile(summary)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(summary, []byte(`{"authorityId":`), 0o600))
	require.ErrorContains(t, verifyRetirementSlots(ctx, proof), "first-node capacity cannot be inspected")
	require.NoError(t, os.WriteFile(summary, original, 0o600))
	disposition := filepath.Join(dir, "retired-leases", retirementHash([]byte(proof.run)), lease.ID+".json")
	signed, err := os.ReadFile(disposition)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(disposition, []byte(`{"lease":`), 0o600))
	require.ErrorContains(t, verifyRetirementSlots(ctx, proof), "unexpected EOF")
	require.NoError(t, os.WriteFile(disposition, signed, 0o600))
	require.NoError(t, verifyRetirementSlots(ctx, proof))
}

func TestCheckoutRetirementResumeBoundaryReadOnlyReplayDoesNotCreateAnAdmissionFence(t *testing.T) {
	cursor, err := (retirementReplay{}).StopClaims(t.Context())
	require.ErrorContains(t, err, retirementFeedWriteRefused)
	require.Empty(t, cursor)
}
