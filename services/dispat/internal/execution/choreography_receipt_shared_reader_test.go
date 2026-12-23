// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestReceiptLookupReadsParentsOnTheStoresSharedReader: a receipt lookup walks
// the task branch's history on the store's shared object reader and its
// memo, so a lookup made while that reader runs starts no reader process of
// its own. The checks that refuse a corrupt answer of that reader are
// gitx's (TestCommitParentsRepeatACorruptSharedAnswerOnAReaderOfTheirOwn).
func TestReceiptLookupReadsParentsOnTheStoresSharedReader(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the recording Git fixture uses a POSIX shell")
	}
	_, persist, binding, build := newChoreographyLedgerFixture(t, ChoreographyTaskSpec{Task: "build"})
	claim := ChoreographyClaimProposal{ChoreographyRunBinding: binding, Task: build.Task,
		Attempt: choreographyGitFirstAttempt, Node: "node-a", Branch: build.Branch,
		ExpectedOID: build.ReservationOID, InputsDigest: build.InputsDigest,
		PickupID: NewChoreographyPickupID(), ProposalID: "receipt-shared-reader"}
	completeChoreographyFixtureClaim(t, persist, &claim)
	receipt, err := persist.PersistClaim(t.Context(), claim)
	require.NoError(t, err)
	require.True(t, receipt.Accepted)
	query, err := FormatClaimReceiptQuery(claim)
	require.NoError(t, err)
	found, isFound, err := persist.LookupReceipt(t.Context(), query)
	require.NoError(t, err)
	require.True(t, isFound)
	require.Equal(t, receipt.OID, found.OID)

	realGit, err := exec.LookPath("git")
	require.NoError(t, err)
	shim := t.TempDir()
	readers := filepath.Join(shim, "readers")
	require.NoError(t, os.WriteFile(filepath.Join(shim, "git"), []byte(`#!/bin/sh
case "$*" in
*cat-file\ --batch*) printf '%s\n' "$*" >> "`+readers+`";;
esac
exec "`+realGit+`" "$@"
`), 0o755))
	t.Setenv("PATH", shim+string(os.PathListSeparator)+os.Getenv("PATH"))

	for range receiptLookupRepeatCount {
		again, isFound, err := persist.LookupReceipt(t.Context(), query)
		require.NoError(t, err)
		require.True(t, isFound)
		require.Equal(t, receipt.OID, again.OID)
	}
	started, err := os.ReadFile(readers)
	if !os.IsNotExist(err) {
		require.NoError(t, err)
	}
	require.Empty(t, strings.TrimSpace(string(started)),
		"no lookup started an object reader of its own")
}

const receiptLookupRepeatCount = 3
