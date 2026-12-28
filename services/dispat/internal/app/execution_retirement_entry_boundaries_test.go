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

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func TestCheckoutRetirementBoundaryEntryRefusesNonowners(t *testing.T) {
	f := newRetirementStoreFixture(t)
	ctx := t.Context()
	f.app.returnJournal = f.journal
	require.ErrorContains(t, f.app.RetireRun(ctx, f.identity.Run), priorFirstRunAlreadyActiveError)
	f.app.returnJournal = nil
	require.NoError(t, f.journal.close())
	outside := newTestApp(filepath.Join(t.TempDir(), "missing-checkout"), &config.File{}, zerolog.Nop())
	_, lookupErr := outside.git.GitDir(ctx)
	require.Error(t, lookupErr)
	require.EqualError(t, outside.RetireRun(ctx, f.identity.Run), lookupErr.Error())
	require.ErrorContains(t, f.app.RetireRun(ctx, runJournalErrorsRun("b")), "unavailable in this checkout")
	require.ErrorContains(t, f.app.RetireRun(ctx, "not-a-run-id"), "invalid checkout retirement identity")
	require.ErrorContains(t, f.app.RetireRun(ctx, f.identity.Run), "no current signing secret reference")
	assertBoundaryRetirementHeld(t, f)
	require.NoFileExists(t, filepath.Join(f.journal.dir, retirementProofFile))
}

func TestCheckoutRetirementBoundaryEntryRefusesIncompleteOrDamagedProtectedRecords(t *testing.T) {
	f := newRetirementStoreFixture(t)
	ctx := t.Context()
	identityPath := filepath.Join(f.journal.dir, firstRunJournalIdentityFileName)
	proofPath := filepath.Join(f.journal.dir, retirementProofFile)
	activePath := filepath.Join(filepath.Dir(f.journal.dir), firstRunJournalActiveLocatorFileName)
	originalIdentity, err := os.ReadFile(identityPath)
	require.NoError(t, err)
	incomplete := f.identity
	incomplete.LedgerRootOID = ""
	require.NoError(t, f.journal.write(incomplete))
	require.NoError(t, f.journal.close())
	require.ErrorContains(t, f.app.RetireRun(ctx, f.identity.Run), "no complete retained release identity")
	require.NoError(t, os.WriteFile(identityPath, []byte(`{"run":`), 0o600))
	require.ErrorContains(t, f.app.RetireRun(ctx, f.identity.Run), "unexpected EOF")
	require.NoError(t, os.WriteFile(identityPath, originalIdentity, 0o600))
	require.NoError(t, os.WriteFile(proofPath, []byte(`{}`), 0o600))
	require.ErrorContains(t, f.app.RetireRun(ctx, f.identity.Run), "proof identity differs")
	require.NoError(t, os.Remove(proofPath))
	require.NoError(t, os.WriteFile(activePath, []byte("damaged locator"), 0o600))
	require.ErrorContains(t, f.app.RetireRun(ctx, f.identity.Run), "locator")
	require.NoError(t, os.Remove(activePath))
	require.ErrorContains(t, f.app.RetireRun(ctx, f.identity.Run), "not the active locator")
	require.NoFileExists(t, activePath)
	require.NoFileExists(t, proofPath)
	object, err := f.app.git.RemoteTagObject(ctx, f.remote, release.LockTagName)
	require.NoError(t, err)
	require.Equal(t, f.identity.PreparedLocks[""].Object, object)
}

func TestCheckoutRetirementBoundaryRerunsCompletedEntryWithoutTouchingTheNextRun(t *testing.T) {
	f := newRetirementStoreFixture(t)
	ctx := t.Context()
	require.NoError(t, f.app.finishRetirement(ctx, f.journal, f.identity, f.evidence, func(context.Context) error { return nil }))
	require.NoError(t, f.journal.close())
	next := runJournalErrorsRun("b")
	current, err := openFirstRunJournal(f.gitDir, next)
	require.NoError(t, err)
	require.NoError(t, current.write(runJournalErrorsIdentity(t, next)))
	require.NoError(t, current.close())
	require.NoError(t, f.app.RetireRun(ctx, f.identity.Run))
	active, err := retirementActiveRun(current)
	require.NoError(t, err)
	require.Equal(t, next, active)
	identity, err := current.read()
	require.NoError(t, err)
	require.Equal(t, next, identity.Run)
}

func TestCheckoutRetirementBoundaryRechecksJournalOwnershipBeforeDisposingSlots(t *testing.T) {
	f := newRetirementStoreFixture(t)
	ctx := t.Context()
	require.NoError(t, verifyRetirementJournal(f.journal, f.identity))
	var opened openedRetainedRelease
	query := retirementSlotQuery{journal: f.journal, identity: f.identity, opened: &opened}
	_, err := f.app.disposeRetirementSlots(ctx, query)
	require.ErrorContains(t, err, retainedFirstRosterMissingAuthorityError)

	opened.retained.Roster.Nodes = []execution.ChoreographyRuntimeNode{
		{Name: "first", First: true, AuthorityID: "original-authority", Capacity: 1},
	}
	activePath := filepath.Join(filepath.Dir(f.journal.dir), firstRunJournalActiveLocatorFileName)
	require.NoError(t, os.WriteFile(activePath, []byte("damaged"), 0o600))
	_, err = f.app.disposeRetirementSlots(ctx, query)
	require.ErrorContains(t, err, "locator")
	require.NoError(t, os.WriteFile(activePath, []byte(f.identity.Run), 0o600))
	changed := f.identity
	changed.Generation = "a newer generation"
	require.NoError(t, f.journal.write(changed))
	_, err = f.app.disposeRetirementSlots(ctx, query)
	require.ErrorContains(t, err, retainedReleaseOwnershipLostError)
	require.NoError(t, os.Remove(filepath.Join(f.journal.dir, firstRunJournalIdentityFileName)))
	_, err = f.app.disposeRetirementSlots(ctx, query)
	require.ErrorIs(t, err, os.ErrNotExist)
	assertBoundaryRetirementHeld(t, f)
}

type checkoutRetirementFaultedLedger struct {
	retirementLedgerFixture
	headErr, pageErr error
}

func (f checkoutRetirementFaultedLedger) LedgerHead(ctx context.Context) (execution.ChoreographyEventCursor, error) {
	if f.headErr != nil {
		return execution.ChoreographyEventCursor{}, f.headErr
	}
	return f.retirementLedgerFixture.LedgerHead(ctx)
}

func (f checkoutRetirementFaultedLedger) ReadEvents(ctx context.Context, cursor execution.ChoreographyEventCursor, limit int) (execution.ChoreographyEventPage, error) {
	if f.pageErr != nil {
		return execution.ChoreographyEventPage{}, f.pageErr
	}
	return f.retirementLedgerFixture.ReadEvents(ctx, cursor, limit)
}

func TestCheckoutRetirementBoundaryChecksBothLedgerReadsAndTheFinalCursor(t *testing.T) {
	cause := errors.New("retained feed read was interrupted")
	head := execution.ChoreographyEventCursor{OID: "head", Sequence: 1}
	stop := execution.ChoreographyEvent{Kind: execution.ChoreographyRunStopping, LedgerOID: "head"}
	feed := checkoutRetirementFaultedLedger{retirementLedgerFixture: retirementLedgerFixture{
		head: head, page: execution.ChoreographyEventPage{Head: head, Cursor: head, Events: []execution.ChoreographyEvent{stop}},
	}}
	feed.headErr = cause
	_, err := readRetirementLedger(t.Context(), feed, "run")
	require.ErrorIs(t, err, cause)
	feed.headErr, feed.pageErr = nil, cause
	_, err = readRetirementLedger(t.Context(), feed, "run")
	require.ErrorIs(t, err, cause)
	feed.pageErr = nil
	feed.page.Cursor.OID = "another cursor"
	_, err = readRetirementLedger(t.Context(), feed, "run")
	require.ErrorContains(t, err, retirementHeadChanged)
}
