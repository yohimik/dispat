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

	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func prepareBoundaryRetirement(t *testing.T, f retirementStoreFixture) retirementProof {
	t.Helper()
	cut := errors.New("stop at durable proof boundary")
	path := filepath.Join(f.journal.dir, retirementProofFile)
	verify := func(context.Context) error {
		_, err := os.Stat(path)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		return cut
	}
	require.ErrorIs(t, f.app.finishRetirement(t.Context(), f.journal, f.identity, f.evidence, verify), cut)
	proof, err := readRetirementProof(f.journal)
	require.NoError(t, err)
	require.NotNil(t, proof)
	require.Equal(t, retirementPrepared, proof.Stage)
	assertBoundaryRetirementHeld(t, f)
	return *proof
}

func assertBoundaryRetirementHeld(t *testing.T, f retirementStoreFixture) {
	t.Helper()
	active, err := retirementActiveRun(f.journal)
	require.NoError(t, err)
	require.Equal(t, f.identity.Run, active)
	object, err := f.app.git.RemoteTagObject(t.Context(), f.remote, release.LockTagName)
	require.NoError(t, err)
	require.Equal(t, f.identity.PreparedLocks[""].Object, object)
}

func TestCheckoutRetirementBoundaryValidatesTheProtectedProof(t *testing.T) {
	f := newRetirementStoreFixture(t)
	proof := prepareBoundaryRetirement(t, f)
	path := filepath.Join(f.journal.dir, retirementProofFile)
	original, err := os.ReadFile(path)
	require.NoError(t, err)
	verify := func(context.Context) error {
		t.Error("invalid proof reached mutation verification")
		return nil
	}

	t.Run("public permissions", func(t *testing.T) {
		require.NoError(t, os.Chmod(path, 0o644))
		t.Cleanup(func() { require.NoError(t, os.Chmod(path, 0o600)) })
		require.ErrorContains(t, f.app.finishRetirement(t.Context(), f.journal, f.identity, f.evidence, verify), "private bounded file")
		assertBoundaryRetirementHeld(t, f)
	})

	for _, test := range []struct {
		name, diagnostic string
		data             func() []byte
	}{
		{name: "unknown field", diagnostic: "unknown field", data: func() []byte {
			return append([]byte(`{"unrecognized":true,`), original[1:]...)
		}},
		{name: "trailing document", diagnostic: "trailing content", data: func() []byte {
			return append(append([]byte(nil), original...), []byte(`{}`)...)
		}},
		{name: "changed stopped head", diagnostic: "differs from this retained checkout", data: func() []byte {
			changed := proof
			changed.Evidence.Head = runJournalErrorsOID("7")
			document, err := json.Marshal(changed)
			require.NoError(t, err)
			return document
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Cleanup(func() { require.NoError(t, os.WriteFile(path, original, 0o600)) })
			require.NoError(t, os.WriteFile(path, test.data(), 0o600))
			require.ErrorContains(t, f.app.finishRetirement(t.Context(), f.journal, f.identity, f.evidence, verify), test.diagnostic)
			assertBoundaryRetirementHeld(t, f)
		})
	}

	t.Run("bounded write", func(t *testing.T) {
		oversize := proof
		oversize.Evidence.Evidence = json.RawMessage(`"` + strings.Repeat("x", retirementProofLimit) + `"`)
		require.ErrorContains(t, writeRetirementProof(f.journal, oversize), "exceeds its write limit")
		stored, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, original, stored)
	})
}

func TestCheckoutRetirementBoundaryRequiresBothOriginalGates(t *testing.T) {
	f := newRetirementStoreFixture(t)
	proof := prepareBoundaryRetirement(t, f)
	base := filepath.Dir(f.journal.dir)
	gate := filepath.Join(base, firstRunJournalCheckoutLockFileName)
	originalGate := gate + ".previous"
	displace := func(context.Context) error {
		if err := os.Rename(gate, originalGate); err != nil {
			return err
		}
		return os.WriteFile(gate, nil, 0o600)
	}
	require.ErrorContains(t, f.app.finishRetirement(t.Context(), f.journal, f.identity, f.evidence, displace), "protected retirement gate was replaced")
	assertBoundaryRetirementHeld(t, f)
	require.NoError(t, os.Remove(gate))
	require.NoError(t, os.Rename(originalGate, gate))
	current, err := readRetirementProof(f.journal)
	require.NoError(t, err)
	require.NotNil(t, current)
	require.Equal(t, proof.Action, current.Action)

	another, err := openRetirementJournal(f.gitDir, f.identity.Run)
	require.ErrorContains(t, err, "checkout")
	require.Nil(t, another)
	require.NoError(t, f.journal.close())
	runGate, err := openPrivateRunLock(filepath.Join(f.journal.dir, firstRunJournalOwnerLockFileName))
	require.NoError(t, err)
	another, err = openRetirementJournal(f.gitDir, f.identity.Run)
	require.ErrorContains(t, err, "run")
	require.Nil(t, another)
	require.NoError(t, runGate.Close())
	reopened, err := openRetirementJournal(f.gitDir, f.identity.Run)
	require.NoError(t, err, "failure to take the run gate must release the checkout gate")
	defer reopened.close()
	require.NoError(t, f.app.finishRetirement(t.Context(), reopened, f.identity, f.evidence, func(context.Context) error { return nil }))
	require.NoFileExists(t, filepath.Join(base, firstRunJournalActiveLocatorFileName))
}

func TestCheckoutRetirementBoundaryRetriesFailedProofWrite(t *testing.T) {
	f := newRetirementStoreFixture(t)
	path := filepath.Join(f.journal.dir, retirementProofFile)
	blockWrite := func(context.Context) error { return os.Mkdir(path, 0o700) }
	require.ErrorContains(t, f.app.finishRetirement(t.Context(), f.journal, f.identity, f.evidence, blockWrite), "storing retirement proof")
	require.DirExists(t, path)
	assertBoundaryRetirementHeld(t, f)
	require.NoError(t, os.Remove(path))
	require.NoError(t, f.app.finishRetirement(t.Context(), f.journal, f.identity, f.evidence, func(context.Context) error { return nil }))
	proof, err := readRetirementProof(f.journal)
	require.NoError(t, err)
	require.NotNil(t, proof)
	require.Equal(t, retirementCompleted, proof.Stage)
}

type refusedRetirementBoundaryReturn struct {
	retirementLockTransport
	cause error
}

func (r refusedRetirementBoundaryReturn) ReturnRetirementLock(context.Context, string, string, string) error {
	return r.cause
}

func TestCheckoutRetirementBoundaryRetriesAnUnappliedLockReturn(t *testing.T) {
	f := newRetirementStoreFixture(t)
	proof := prepareBoundaryRetirement(t, f)
	targets, err := f.app.retirementTargets(t.Context(), f.identity)
	require.NoError(t, err)
	require.Len(t, targets, 1)
	refusal := errors.New("receive side refused the atomic lock update")
	targets[0].git = refusedRetirementBoundaryReturn{retirementLockTransport: targets[0].git, cause: refusal}
	verify := func(context.Context) error { return nil }
	err = f.app.returnRetirementLocks(t.Context(), f.journal, &proof, targets, verify)
	require.ErrorIs(t, err, refusal)
	require.ErrorContains(t, err, "exact lock return was not established")
	assertBoundaryRetirementHeld(t, f)
	lock, receipt, err := f.app.git.RetirementLockRefs(t.Context(), f.remote, retirementReceiptRef(proof, ""))
	require.NoError(t, err)
	require.Equal(t, f.identity.PreparedLocks[""].Object, lock)
	require.Empty(t, receipt)
	require.NoError(t, f.app.finishRetirement(t.Context(), f.journal, f.identity, f.evidence, verify))
	completed, err := readRetirementProof(f.journal)
	require.NoError(t, err)
	require.NotNil(t, completed)
	require.Equal(t, proof.Action, completed.Action)
	require.Equal(t, retirementCompleted, completed.Stage)
}

func TestCheckoutRetirementBoundaryKeepsPreparedProofOnConflictingRetry(t *testing.T) {
	f := newRetirementStoreFixture(t)
	proof := prepareBoundaryRetirement(t, f)
	wrongHead := f.evidence
	wrongHead.Head = runJournalErrorsOID("7")
	verify := func(context.Context) error {
		t.Error("conflicting retry reached mutation verification")
		return nil
	}
	require.ErrorContains(t, f.app.finishRetirement(t.Context(), f.journal, f.identity, wrongHead, verify), "differ from the durable proof")
	changed := f.identity
	changed.Generation = "a different generation"
	require.ErrorContains(t, f.app.finishRetirement(t.Context(), f.journal, changed, f.evidence, verify), "differs from the retained run identity")
	assertBoundaryRetirementHeld(t, f)
	path := filepath.Join(filepath.Dir(f.journal.dir), firstRunJournalActiveLocatorFileName)
	require.NoError(t, os.Remove(path))
	require.ErrorContains(t, f.app.finishRetirement(t.Context(), f.journal, f.identity, f.evidence, verify), "no completed retirement proof")
	retained, err := readRetirementProof(f.journal)
	require.NoError(t, err)
	require.NotNil(t, retained)
	require.Equal(t, proof.Action, retained.Action)
	require.Equal(t, retirementPrepared, retained.Stage)
	lock, err := f.app.git.RemoteTagObject(t.Context(), f.remote, release.LockTagName)
	require.NoError(t, err)
	require.Equal(t, f.identity.PreparedLocks[""].Object, lock)
	require.NoFileExists(t, path, "recovery must not invent a locator")
}
