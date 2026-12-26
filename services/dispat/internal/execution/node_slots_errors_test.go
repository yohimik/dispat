//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	nodeSlotsErrorsNode          = "node"
	nodeSlotsErrorsCapacity      = 2
	nodeSlotsErrorsRun           = "run"
	nodeSlotsErrorsHeldTask      = "pkg:build"
	nodeSlotsErrorsOtherTask     = "pkg:test"
	nodeSlotsErrorsEvidenceOID   = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	nodeSlotsErrorsPublicMode    = 0o755
	nodeSlotsErrorsPublicFile    = 0o644
	nodeSlotsErrorsClosedMode    = 0o000
	nodeSlotsErrorsExists        = "file exists"
	nodeSlotsErrorsReadOnlyMode  = 0o500
	nodeSlotsErrorsNotADirectory = "not a directory"
	nodeSlotsErrorsDenied        = "permission denied"
	nodeSlotsErrorsBadName       = "not-a-lease.json"
	nodeSlotsErrorsGarbage       = "{not json"
	nodeSlotsErrorsUnknownKind   = "steal"
)

// nodeSlotsErrorsIntent is a plain local attempt of weight one.
func nodeSlotsErrorsIntent(task string) NodeSlotIntent {
	return NodeSlotIntent{Run: nodeSlotsErrorsRun, Task: task, Attempt: 1, Weight: 1}
}

func nodeSlotsErrorsLease(task string) NodeSlotLease {
	intent := nodeSlotsErrorsIntent(task)
	return NodeSlotLease{ID: nodeSlotLeaseID(intent), Intent: intent}
}

func nodeSlotsErrorsRoot(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "slots")
	require.NoError(t, os.Mkdir(root, nodeSlotPrivateDirectoryMode))
	return root
}

func nodeSlotsErrorsNodeDir(root string) string {
	sum := sha256.Sum256([]byte(nodeSlotsErrorsNode))
	return filepath.Join(root, hex.EncodeToString(sum[:]))
}

// nodeSlotsErrorsClose makes a path unreadable for this test and opens it
// again afterwards so the temporary folder can be removed.
func nodeSlotsErrorsClose(t *testing.T, path string) {
	t.Helper()
	require.NoError(t, os.Chmod(path, nodeSlotsErrorsClosedMode))
	t.Cleanup(func() { _ = os.Chmod(path, nodeSlotPrivateDirectoryMode) })
}

func nodeSlotsErrorsWrite(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte(content), mode))
	require.NoError(t, os.Chmod(path, mode))
}

// nodeSlotsErrorsHeld opens an authority of capacity two holding one lease.
func nodeSlotsErrorsHeld(t *testing.T) (string, *NodeSlotAuthority, NodeSlotLease) {
	t.Helper()
	root := nodeSlotsErrorsRoot(t)
	a, err := OpenNodeSlotAuthority(t.Context(), root, nodeSlotsErrorsNode, nodeSlotsErrorsCapacity)
	require.NoError(t, err)
	lease, ok, err := a.TryReserve(t.Context(), nodeSlotsErrorsIntent(nodeSlotsErrorsHeldTask))
	require.NoError(t, err)
	require.True(t, ok)
	return root, a, lease
}

func nodeSlotsErrorsSummary(t *testing.T, a *NodeSlotAuthority) nodeSlotSummary {
	t.Helper()
	summary, err := a.readSummary()
	require.NoError(t, err)
	return summary
}

func TestNodeSlotsErrorsFreshOpenRefusesUnsafeOrLeftoverState(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, root, dir string) string
		want  string
	}{
		{name: "relative root", want: nodeSlotInvalidIdentityCapacityErrorText,
			setup: func(*testing.T, string, string) string { return "relative" }},
		{name: "root is a file", want: "creating node slot root",
			setup: func(t *testing.T, root, _ string) string {
				path := filepath.Join(root, "file")
				nodeSlotsErrorsWrite(t, path, "", nodeSlotPrivateFileMode)
				return filepath.Join(path, "below")
			}},
		{name: "root readable by others", want: nodeSlotDirectoryNotPrivateErrorText,
			setup: func(t *testing.T, root, _ string) string {
				require.NoError(t, os.Chmod(root, nodeSlotsErrorsPublicMode))
				return root
			}},
		{name: "node folder is a file", want: "creating node slot directory",
			setup: func(t *testing.T, root, dir string) string {
				nodeSlotsErrorsWrite(t, dir, "", nodeSlotPrivateFileMode)
				return root
			}},
		{name: "node folder readable by others", want: nodeSlotDirectoryNotPrivateErrorText,
			setup: func(t *testing.T, root, dir string) string {
				require.NoError(t, os.Mkdir(dir, nodeSlotsErrorsPublicMode))
				require.NoError(t, os.Chmod(dir, nodeSlotsErrorsPublicMode))
				return root
			}},
		{name: "lease folder is a file", want: nodeSlotsErrorsNotADirectory,
			setup: func(t *testing.T, root, dir string) string {
				require.NoError(t, os.Mkdir(dir, nodeSlotPrivateDirectoryMode))
				nodeSlotsErrorsWrite(t, filepath.Join(dir, nodeSlotLeaseDirectoryName), "", nodeSlotPrivateFileMode)
				return root
			}},
		{name: "lease folder readable by others", want: nodeSlotDirectoryNotPrivateErrorText,
			setup: func(t *testing.T, root, dir string) string {
				require.NoError(t, os.MkdirAll(filepath.Join(dir, nodeSlotLeaseDirectoryName), nodeSlotPrivateDirectoryMode))
				require.NoError(t, os.Chmod(filepath.Join(dir, nodeSlotLeaseDirectoryName), nodeSlotsErrorsPublicMode))
				return root
			}},
		{name: "settlement folder is a file", want: nodeSlotsErrorsNotADirectory,
			setup: func(t *testing.T, root, dir string) string {
				require.NoError(t, os.MkdirAll(filepath.Join(dir, nodeSlotLeaseDirectoryName), nodeSlotPrivateDirectoryMode))
				nodeSlotsErrorsWrite(t, filepath.Join(dir, nodeSlotSettlementDirectoryName), "", nodeSlotPrivateFileMode)
				return root
			}},
		{name: "settlement folder readable by others", want: nodeSlotDirectoryNotPrivateErrorText,
			setup: func(t *testing.T, root, dir string) string {
				require.NoError(t, os.MkdirAll(filepath.Join(dir, nodeSlotSettlementDirectoryName), nodeSlotPrivateDirectoryMode))
				require.NoError(t, os.Chmod(filepath.Join(dir, nodeSlotSettlementDirectoryName), nodeSlotsErrorsPublicMode))
				return root
			}},
		{name: "lease left without a journal", want: nodeSlotRetainedLeaseMissingJournalErrorText,
			setup: func(t *testing.T, root, dir string) string {
				require.NoError(t, os.MkdirAll(filepath.Join(dir, nodeSlotLeaseDirectoryName), nodeSlotPrivateDirectoryMode))
				nodeSlotsErrorsWrite(t, filepath.Join(dir, nodeSlotLeaseDirectoryName, "a.json"), "", nodeSlotPrivateFileMode)
				return root
			}},
		{name: "settlement left without a journal", want: nodeSlotLocalSettlementMissingJournalErrorText,
			setup: func(t *testing.T, root, dir string) string {
				require.NoError(t, os.MkdirAll(filepath.Join(dir, nodeSlotSettlementDirectoryName), nodeSlotPrivateDirectoryMode))
				nodeSlotsErrorsWrite(t, filepath.Join(dir, nodeSlotSettlementDirectoryName, "a.json"), "", nodeSlotPrivateFileMode)
				return root
			}},
		{name: "lease folder unreadable", want: "retained node slot leases are unreadable",
			setup: func(t *testing.T, root, dir string) string {
				require.NoError(t, os.MkdirAll(filepath.Join(dir, nodeSlotLeaseDirectoryName), nodeSlotPrivateDirectoryMode))
				nodeSlotsErrorsClose(t, filepath.Join(dir, nodeSlotLeaseDirectoryName))
				return root
			}},
		{name: "settlement folder unreadable", want: "local node slot settlements are unreadable",
			setup: func(t *testing.T, root, dir string) string {
				require.NoError(t, os.MkdirAll(filepath.Join(dir, nodeSlotSettlementDirectoryName), nodeSlotPrivateDirectoryMode))
				nodeSlotsErrorsClose(t, filepath.Join(dir, nodeSlotSettlementDirectoryName))
				return root
			}},
		{name: "lock readable by others", want: nodeSlotUnsafeLockErrorText,
			setup: func(t *testing.T, root, dir string) string {
				require.NoError(t, os.Mkdir(dir, nodeSlotPrivateDirectoryMode))
				nodeSlotsErrorsWrite(t, filepath.Join(dir, nodeSlotLockFileName), "", nodeSlotsErrorsPublicFile)
				return root
			}},
		{name: "lock is a folder", want: nodeSlotUnsafeLockErrorText,
			setup: func(t *testing.T, root, dir string) string {
				require.NoError(t, os.MkdirAll(filepath.Join(dir, nodeSlotLockFileName), nodeSlotPrivateDirectoryMode))
				return root
			}},
		{name: "summary is not JSON", want: "invalid character",
			setup: func(t *testing.T, root, dir string) string {
				require.NoError(t, os.Mkdir(dir, nodeSlotPrivateDirectoryMode))
				nodeSlotsErrorsWrite(t, filepath.Join(dir, nodeSlotSummaryFileName), nodeSlotsErrorsGarbage, nodeSlotPrivateFileMode)
				return root
			}},
		{name: "summary has trailing data", want: nodeSlotDocumentTrailingDataErrorText,
			setup: func(t *testing.T, root, dir string) string {
				require.NoError(t, os.Mkdir(dir, nodeSlotPrivateDirectoryMode))
				nodeSlotsErrorsWrite(t, filepath.Join(dir, nodeSlotSummaryFileName), "{} {}", nodeSlotPrivateFileMode)
				return root
			}},
		{name: "summary has an unknown field", want: "unknown field",
			setup: func(t *testing.T, root, dir string) string {
				require.NoError(t, os.Mkdir(dir, nodeSlotPrivateDirectoryMode))
				nodeSlotsErrorsWrite(t, filepath.Join(dir, nodeSlotSummaryFileName), `{"extra":1}`, nodeSlotPrivateFileMode)
				return root
			}},
		{name: "summary readable by others", want: nodeSlotUnsafeDocumentErrorText,
			setup: func(t *testing.T, root, dir string) string {
				require.NoError(t, os.Mkdir(dir, nodeSlotPrivateDirectoryMode))
				nodeSlotsErrorsWrite(t, filepath.Join(dir, nodeSlotSummaryFileName), "{}", nodeSlotsErrorsPublicFile)
				return root
			}},
		{name: "summary beyond its bound", want: nodeSlotUnsafeDocumentErrorText,
			setup: func(t *testing.T, root, dir string) string {
				require.NoError(t, os.Mkdir(dir, nodeSlotPrivateDirectoryMode))
				nodeSlotsErrorsWrite(t, filepath.Join(dir, nodeSlotSummaryFileName),
					strings.Repeat(" ", nodeSlotDocumentLimitBytes+1), nodeSlotPrivateFileMode)
				return root
			}},
		{name: "summary is a link", want: nodeSlotUnsafeDocumentErrorText,
			setup: func(t *testing.T, root, dir string) string {
				require.NoError(t, os.Mkdir(dir, nodeSlotPrivateDirectoryMode))
				require.NoError(t, os.Symlink(filepath.Join(root, "elsewhere"), filepath.Join(dir, nodeSlotSummaryFileName)))
				return root
			}},
		{name: "summary uses more than its capacity", want: nodeSlotInvalidSummaryErrorText,
			setup: func(t *testing.T, root, dir string) string {
				require.NoError(t, os.Mkdir(dir, nodeSlotPrivateDirectoryMode))
				nodeSlotsErrorsWrite(t, filepath.Join(dir, nodeSlotSummaryFileName),
					`{"version":1,"node":"node","authorityId":"00112233445566778899aabbccddeeff","capacity":1,"used":2}`,
					nodeSlotPrivateFileMode)
				return root
			}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := nodeSlotsErrorsRoot(t)
			path := test.setup(t, root, nodeSlotsErrorsNodeDir(root))
			a, err := OpenNodeSlotAuthority(t.Context(), path, nodeSlotsErrorsNode, 1)
			require.ErrorContains(t, err, test.want)
			require.Nil(t, a)
		})
	}
}

func TestNodeSlotsErrorsReopenRefusesInconsistentJournal(t *testing.T) {
	held := nodeSlotsErrorsLease(nodeSlotsErrorsHeldTask)
	other := nodeSlotsErrorsLease(nodeSlotsErrorsOtherTask)
	heavier := held
	heavier.Intent.Weight = nodeSlotsErrorsCapacity
	pending := func(t *testing.T, a *NodeSlotAuthority, txn nodeSlotTransaction) {
		require.NoError(t, a.writeDocument(filepath.Join(a.dir, nodeSlotPendingTransactionFileName), txn))
	}
	terminal := func(lease NodeSlotLease) nodeSlotLocalTerminal {
		return nodeSlotLocalTerminal{Lease: lease, Completion: NodeSlotLocalCompletion{Run: lease.Intent.Run,
			Task: lease.Intent.Task, Attempt: lease.Intent.Attempt, Status: nodeSlotSucceededStatus}}
	}
	tests := []struct {
		name   string
		mutate func(t *testing.T, a *NodeSlotAuthority)
		want   string
	}{
		{name: "journal names another node", want: nodeSlotIdentityChangedErrorText,
			mutate: func(t *testing.T, a *NodeSlotAuthority) {
				summary := nodeSlotsErrorsSummary(t, a)
				summary.Node = "renamed"
				require.NoError(t, a.writeSummary(summary))
			}},
		{name: "summary counts no held lease", want: nodeSlotSummaryRetainedLeaseMismatchErrorText,
			mutate: func(t *testing.T, a *NodeSlotAuthority) {
				summary := nodeSlotsErrorsSummary(t, a)
				summary.Used = 0
				require.NoError(t, a.writeSummary(summary))
			}},
		{name: "lease entry with a foreign name", want: nodeSlotUnexpectedLeaseEntryErrorText,
			mutate: func(t *testing.T, a *NodeSlotAuthority) {
				nodeSlotsErrorsWrite(t, filepath.Join(a.leaseDir(), nodeSlotsErrorsBadName), "{}", nodeSlotPrivateFileMode)
			}},
		{name: "lease entry is a folder", want: nodeSlotUnexpectedLeaseEntryErrorText,
			mutate: func(t *testing.T, a *NodeSlotAuthority) {
				require.NoError(t, os.Mkdir(a.leasePath(other.ID), nodeSlotPrivateDirectoryMode))
			}},
		{name: "lease document names another lease", want: nodeSlotInvalidLeaseErrorText,
			mutate: func(t *testing.T, a *NodeSlotAuthority) {
				require.NoError(t, a.writeDocument(a.leasePath(held.ID), other))
			}},
		{name: "pending names a lease under another identity", want: nodeSlotInvalidTransactionErrorText,
			mutate: func(t *testing.T, a *NodeSlotAuthority) {
				pending(t, a, nodeSlotTransaction{Kind: nodeSlotReserveTransactionKind,
					Lease: NodeSlotLease{ID: held.ID, Intent: other.Intent}, Before: 1, After: 2})
			}},
		{name: "pending reserve carries evidence", want: nodeSlotInvalidReserveTransactionErrorText,
			mutate: func(t *testing.T, a *NodeSlotAuthority) {
				pending(t, a, nodeSlotTransaction{Kind: nodeSlotReserveTransactionKind, Lease: other,
					Before: 1, After: 2, Evidence: nodeSlotsErrorsEvidenceOID})
			}},
		{name: "pending release has no evidence", want: nodeSlotInvalidReleaseTransactionErrorText,
			mutate: func(t *testing.T, a *NodeSlotAuthority) {
				pending(t, a, nodeSlotTransaction{Kind: nodeSlotReleaseTransactionKind, Lease: held, Before: 1, After: 0})
			}},
		{name: "pending of an unknown kind", want: nodeSlotUnknownTransactionErrorText,
			mutate: func(t *testing.T, a *NodeSlotAuthority) {
				pending(t, a, nodeSlotTransaction{Kind: nodeSlotsErrorsUnknownKind, Lease: held, Before: 1, After: 1})
			}},
		{name: "pending reserve differs from its written lease", want: nodeSlotLeaseConflictErrorText,
			mutate: func(t *testing.T, a *NodeSlotAuthority) {
				require.NoError(t, a.writeDocument(a.leasePath(held.ID), heavier))
				pending(t, a, nodeSlotTransaction{Kind: nodeSlotReserveTransactionKind, Lease: held, Before: 0, After: 1})
			}},
		{name: "pending reserve over an unreadable lease", want: "retained node slot lease is unreadable",
			mutate: func(t *testing.T, a *NodeSlotAuthority) {
				nodeSlotsErrorsWrite(t, a.leasePath(held.ID), nodeSlotsErrorsGarbage, nodeSlotPrivateFileMode)
				pending(t, a, nodeSlotTransaction{Kind: nodeSlotReserveTransactionKind, Lease: held, Before: 0, After: 1})
			}},
		{name: "pending release differs from the held lease", want: nodeSlotReleaseConflictErrorText,
			mutate: func(t *testing.T, a *NodeSlotAuthority) {
				require.NoError(t, a.writeDocument(a.leasePath(held.ID), heavier))
				pending(t, a, nodeSlotTransaction{Kind: nodeSlotReleaseTransactionKind, Lease: held,
					Before: 1, After: 0, Evidence: nodeSlotsErrorsEvidenceOID})
			}},
		{name: "pending release over an unreadable lease", want: "invalid character",
			mutate: func(t *testing.T, a *NodeSlotAuthority) {
				nodeSlotsErrorsWrite(t, a.leasePath(held.ID), nodeSlotsErrorsGarbage, nodeSlotPrivateFileMode)
				pending(t, a, nodeSlotTransaction{Kind: nodeSlotReleaseTransactionKind, Lease: held,
					Before: 1, After: 0, Evidence: nodeSlotsErrorsEvidenceOID})
			}},
		{name: "settlement with a foreign name", want: nodeSlotUnexpectedLocalSettlementErrorText,
			mutate: func(t *testing.T, a *NodeSlotAuthority) {
				nodeSlotsErrorsWrite(t, filepath.Join(a.settlementDir(), nodeSlotsErrorsBadName), "{}", nodeSlotPrivateFileMode)
			}},
		{name: "settlement is not JSON", want: "local node slot settlement is unreadable",
			mutate: func(t *testing.T, a *NodeSlotAuthority) {
				nodeSlotsErrorsWrite(t, a.settlementPath(held.ID), nodeSlotsErrorsGarbage, nodeSlotPrivateFileMode)
			}},
		{name: "settlement filed under another lease", want: nodeSlotInvalidLocalSettlementErrorText,
			mutate: func(t *testing.T, a *NodeSlotAuthority) {
				require.NoError(t, a.writeNewDocument(a.settlementPath(other.ID), terminal(held)))
			}},
		{name: "settlement differs from the held lease", want: nodeSlotLocalSettlementLeaseMismatchErrorText,
			mutate: func(t *testing.T, a *NodeSlotAuthority) {
				require.NoError(t, a.writeDocument(a.leasePath(held.ID), heavier))
				require.NoError(t, a.writeNewDocument(a.settlementPath(held.ID), terminal(held)))
			}},
		{name: "settlement beside an unreadable lease", want: "retained node slot lease is unreadable",
			mutate: func(t *testing.T, a *NodeSlotAuthority) {
				nodeSlotsErrorsWrite(t, a.leasePath(held.ID), nodeSlotsErrorsGarbage, nodeSlotPrivateFileMode)
				require.NoError(t, a.writeNewDocument(a.settlementPath(held.ID), terminal(held)))
			}},
		{name: "consumed settlement beside a wrong summary", want: nodeSlotSummaryRetainedLeaseMismatchErrorText,
			mutate: func(t *testing.T, a *NodeSlotAuthority) {
				summary := nodeSlotsErrorsSummary(t, a)
				summary.Used = 0
				require.NoError(t, a.writeSummary(summary))
				require.NoError(t, a.writeNewDocument(a.settlementPath(other.ID), terminal(other)))
			}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root, a, _ := nodeSlotsErrorsHeld(t)
			test.mutate(t, a)
			reopened, err := OpenNodeSlotAuthority(t.Context(), root, nodeSlotsErrorsNode, nodeSlotsErrorsCapacity)
			require.ErrorContains(t, err, test.want)
			require.Nil(t, reopened)
		})
	}
}

func TestNodeSlotsErrorsReopenDropsAConsumedSettlement(t *testing.T) {
	root, a, lease := nodeSlotsErrorsHeld(t)
	other := nodeSlotsErrorsLease(nodeSlotsErrorsOtherTask)
	require.NoError(t, a.writeNewDocument(a.settlementPath(other.ID), nodeSlotLocalTerminal{Lease: other,
		Completion: NodeSlotLocalCompletion{Run: other.Intent.Run, Task: other.Intent.Task,
			Attempt: other.Intent.Attempt, Status: nodeSlotSucceededStatus}}))
	reopened, err := OpenNodeSlotAuthority(t.Context(), root, nodeSlotsErrorsNode, nodeSlotsErrorsCapacity)
	require.NoError(t, err)
	_, err = os.Lstat(a.settlementPath(other.ID))
	require.ErrorIs(t, err, os.ErrNotExist, "a settlement whose lease is gone was already applied")
	held, err := reopened.Held(t.Context())
	require.NoError(t, err)
	require.Equal(t, []NodeSlotLease{lease}, held)
}

func TestNodeSlotsErrorsOperationsRefuseBrokenJournal(t *testing.T) {
	other := nodeSlotsErrorsIntent(nodeSlotsErrorsOtherTask)
	completion := func(lease NodeSlotLease) NodeSlotLocalCompletion {
		return NodeSlotLocalCompletion{Run: lease.Intent.Run, Task: lease.Intent.Task,
			Attempt: lease.Intent.Attempt, Status: nodeSlotSucceededStatus}
	}
	tests := []struct {
		name    string
		vanish  bool
		mutate  func(t *testing.T, a *NodeSlotAuthority, lease NodeSlotLease)
		operate func(t *testing.T, a *NodeSlotAuthority, lease NodeSlotLease) error
		want    string
	}{
		{name: "held after the summary changed node", want: nodeSlotJournalChangedErrorText,
			mutate: func(t *testing.T, a *NodeSlotAuthority, _ NodeSlotLease) {
				summary := nodeSlotsErrorsSummary(t, a)
				summary.Node = "renamed"
				require.NoError(t, a.writeSummary(summary))
			},
			operate: func(t *testing.T, a *NodeSlotAuthority, _ NodeSlotLease) error {
				_, err := a.Held(t.Context())
				return err
			}},
		{name: "held over an unreadable summary", want: "node slot journal is unreadable",
			mutate: func(t *testing.T, a *NodeSlotAuthority, _ NodeSlotLease) {
				nodeSlotsErrorsWrite(t, filepath.Join(a.dir, nodeSlotSummaryFileName), nodeSlotsErrorsGarbage, nodeSlotPrivateFileMode)
			},
			operate: func(t *testing.T, a *NodeSlotAuthority, _ NodeSlotLease) error {
				_, err := a.Held(t.Context())
				return err
			}},
		{name: "held beside a foreign lease entry", want: nodeSlotUnexpectedLeaseEntryErrorText,
			mutate: func(t *testing.T, a *NodeSlotAuthority, _ NodeSlotLease) {
				nodeSlotsErrorsWrite(t, filepath.Join(a.leaseDir(), nodeSlotsErrorsBadName), "{}", nodeSlotPrivateFileMode)
			},
			operate: func(t *testing.T, a *NodeSlotAuthority, _ NodeSlotLease) error {
				_, err := a.Held(t.Context())
				return err
			}},
		{name: "held after a lease vanished", want: nodeSlotSummaryLeaseMismatchErrorText, vanish: true,
			mutate: func(t *testing.T, a *NodeSlotAuthority, lease NodeSlotLease) {
				require.NoError(t, os.Remove(a.leasePath(lease.ID)))
			},
			operate: func(t *testing.T, a *NodeSlotAuthority, _ NodeSlotLease) error {
				_, err := a.Held(t.Context())
				return err
			}},
		{name: "release without evidence", want: nodeSlotSettlementEvidenceRequiredErrorText,
			operate: func(t *testing.T, a *NodeSlotAuthority, lease NodeSlotLease) error {
				return a.ReleaseSettled(t.Context(), lease.ID, "not-an-oid")
			}},
		{name: "release over an unreadable summary", want: "node slot journal is unreadable",
			mutate: func(t *testing.T, a *NodeSlotAuthority, _ NodeSlotLease) {
				nodeSlotsErrorsWrite(t, filepath.Join(a.dir, nodeSlotSummaryFileName), nodeSlotsErrorsGarbage, nodeSlotPrivateFileMode)
			},
			operate: func(t *testing.T, a *NodeSlotAuthority, lease NodeSlotLease) error {
				return a.ReleaseSettled(t.Context(), lease.ID, nodeSlotsErrorsEvidenceOID)
			}},
		{name: "release of a lease never held", want: os.ErrNotExist.Error(),
			operate: func(t *testing.T, a *NodeSlotAuthority, _ NodeSlotLease) error {
				return a.ReleaseSettled(t.Context(), nodeSlotLeaseID(other), nodeSlotsErrorsEvidenceOID)
			}},
		{name: "local release with an unknown status", want: nodeSlotInvalidLocalCompletionErrorText,
			operate: func(t *testing.T, a *NodeSlotAuthority, lease NodeSlotLease) error {
				done := completion(lease)
				done.Status = "maybe"
				return a.ReleaseLocalSettled(t.Context(), lease.ID, done)
			}},
		{name: "local release without an attempt", want: nodeSlotInvalidLocalCompletionErrorText,
			operate: func(t *testing.T, a *NodeSlotAuthority, lease NodeSlotLease) error {
				done := completion(lease)
				done.Attempt = 0
				return a.ReleaseLocalSettled(t.Context(), lease.ID, done)
			}},
		{name: "local release over an unreadable summary", want: "node slot journal is unreadable",
			mutate: func(t *testing.T, a *NodeSlotAuthority, _ NodeSlotLease) {
				nodeSlotsErrorsWrite(t, filepath.Join(a.dir, nodeSlotSummaryFileName), nodeSlotsErrorsGarbage, nodeSlotPrivateFileMode)
			},
			operate: func(t *testing.T, a *NodeSlotAuthority, lease NodeSlotLease) error {
				return a.ReleaseLocalSettled(t.Context(), lease.ID, completion(lease))
			}},
		{name: "local release of a lease never held", want: os.ErrNotExist.Error(),
			operate: func(t *testing.T, a *NodeSlotAuthority, lease NodeSlotLease) error {
				return a.ReleaseLocalSettled(t.Context(), nodeSlotLeaseID(other), completion(lease))
			}},
		{name: "local release whose evidence already exists", want: nodeSlotsErrorsExists,
			mutate: func(t *testing.T, a *NodeSlotAuthority, lease NodeSlotLease) {
				nodeSlotsErrorsWrite(t, a.settlementPath(lease.ID), "{}", nodeSlotPrivateFileMode)
			},
			operate: func(t *testing.T, a *NodeSlotAuthority, lease NodeSlotLease) error {
				return a.ReleaseLocalSettled(t.Context(), lease.ID, completion(lease))
			}},
		{name: "reserve of an invalid intent", want: nodeSlotInvalidIntentErrorText,
			operate: func(t *testing.T, a *NodeSlotAuthority, _ NodeSlotLease) error {
				_, _, err := a.TryReserve(t.Context(), NodeSlotIntent{Run: nodeSlotsErrorsRun, Task: nodeSlotsErrorsOtherTask})
				return err
			}},
		{name: "reserve beside an unreadable lease folder", want: nodeSlotsErrorsDenied,
			mutate: func(t *testing.T, a *NodeSlotAuthority, _ NodeSlotLease) {
				nodeSlotsErrorsClose(t, a.leaseDir())
			},
			operate: func(t *testing.T, a *NodeSlotAuthority, _ NodeSlotLease) error {
				_, _, err := a.TryReserve(t.Context(), other)
				return err
			}},
		{name: "reserve whose journal entry cannot be written", want: nodeSlotsErrorsDenied,
			mutate: func(t *testing.T, a *NodeSlotAuthority, _ NodeSlotLease) {
				require.NoError(t, os.Chmod(a.dir, nodeSlotsErrorsReadOnlyMode))
				t.Cleanup(func() { _ = os.Chmod(a.dir, nodeSlotPrivateDirectoryMode) })
			},
			operate: func(t *testing.T, a *NodeSlotAuthority, _ NodeSlotLease) error {
				_, _, err := a.TryReserve(t.Context(), other)
				return err
			}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, a, lease := nodeSlotsErrorsHeld(t)
			if test.mutate != nil {
				test.mutate(t, a, lease)
			}
			require.ErrorContains(t, test.operate(t, a, lease), test.want)
			require.NoError(t, os.Chmod(a.leaseDir(), nodeSlotPrivateDirectoryMode))
			if !test.vanish {
				_, err := os.Lstat(a.leasePath(lease.ID))
				require.NoError(t, err, "a refused operation keeps the held lease")
			}
			_, err := os.Lstat(a.leasePath(nodeSlotLeaseID(other)))
			require.ErrorIs(t, err, os.ErrNotExist, "a refused operation reserves nothing")
		})
	}
}

func TestNodeSlotsErrorsMissingAuthorityAndOversizedDocuments(t *testing.T) {
	var missing *NodeSlotAuthority
	require.Empty(t, missing.AuthorityID())
	_, err := missing.Held(t.Context())
	require.ErrorContains(t, err, nodeSlotMissingAuthorityErrorText)
	_, err = missing.CountHandovers(t.Context())
	require.ErrorContains(t, err, nodeSlotMissingAuthorityErrorText)

	_, a, _ := nodeSlotsErrorsHeld(t)
	path := filepath.Join(a.dir, "document.json")
	oversized := strings.Repeat("x", nodeSlotDocumentLimitBytes)
	require.ErrorContains(t, a.writeDocument(path, oversized), nodeSlotDocumentLimitBytesErrorText)
	require.ErrorContains(t, a.writeNewDocument(path, oversized), nodeSlotLocalEvidenceLimitErrorText)
	require.ErrorContains(t, a.writeDocument(path, make(chan int)), "node slot document cannot be encoded")
	require.ErrorContains(t, a.writeNewDocument(path, make(chan int)), "local node slot evidence cannot be encoded")
	_, err = os.Lstat(path)
	require.ErrorIs(t, err, os.ErrNotExist, "a refused document is never written")
}

func TestNodeSlotsErrorsRecoveryReplayRefusesConflictingEvents(t *testing.T) {
	const (
		peer     = "peer"
		digest   = "proposal"
		assigned = "assignment-oid"
		claim    = "claim-oid"
		pickup   = "pickup"
	)
	lease := func(pickupID string) NodeSlotLease {
		intent := NodeSlotIntent{Run: nodeSlotsErrorsRun, Task: nodeSlotsErrorsHeldTask, Attempt: 1, Weight: 1,
			PickupID: pickupID, Recovery: &NodeSlotRecoveryLocator{Node: peer, ProposalDigest: digest, AssignmentOID: assigned}}
		return NodeSlotLease{ID: nodeSlotLeaseID(intent), Intent: intent}
	}
	event := func(kind ChoreographyEventKind) ChoreographyEvent {
		return ChoreographyEvent{Kind: kind, Task: nodeSlotsErrorsHeldTask, Attempt: 1, Node: peer}
	}
	tests := []struct {
		name  string
		slot  recoveredNodeSlot
		event func() ChoreographyEvent
		want  string
		check func(t *testing.T, slot recoveredNodeSlot)
	}{
		{name: "event of another node is ignored", slot: recoveredNodeSlot{lease: lease("")},
			event: func() ChoreographyEvent { e := event(ChoreographyClaimAccepted); e.Node = "other"; return e },
			check: func(t *testing.T, slot recoveredNodeSlot) { require.Empty(t, slot.claimOID) }},
		{name: "claim of another proposal is ignored", slot: recoveredNodeSlot{lease: lease("")},
			event: func() ChoreographyEvent { e := event(ChoreographyClaimAccepted); e.ProposalDigest = "other"; return e },
			check: func(t *testing.T, slot recoveredNodeSlot) { require.Empty(t, slot.claimOID) }},
		{name: "claim of another pickup", slot: recoveredNodeSlot{lease: lease("")}, want: nodeSlotClaimProposalMismatchErrorText,
			event: func() ChoreographyEvent {
				e := event(ChoreographyClaimAccepted)
				e.ProposalDigest, e.PickupID, e.PriorTaskOID, e.TaskOID = digest, pickup, assigned, claim
				return e
			}},
		{name: "result of another pickup is ignored", slot: recoveredNodeSlot{lease: lease(pickup), claimOID: claim},
			event: func() ChoreographyEvent { return event(ChoreographyResultAccepted) },
			check: func(t *testing.T, slot recoveredNodeSlot) { require.Empty(t, slot.effectOID) }},
		{name: "result before any claim is ignored", slot: recoveredNodeSlot{lease: lease("")},
			event: func() ChoreographyEvent { e := event(ChoreographyResultAccepted); e.TaskOID = "result"; return e },
			check: func(t *testing.T, slot recoveredNodeSlot) { require.Empty(t, slot.effectOID) }},
		{name: "result answering another claim", slot: recoveredNodeSlot{lease: lease(""), claimOID: claim},
			want: nodeSlotResultClaimMismatchErrorText,
			event: func() ChoreographyEvent {
				e := event(ChoreographyResultAccepted)
				e.TaskOID, e.PriorTaskOID = "result", "other-claim"
				return e
			}},
		{name: "pickup result answering another claim", slot: recoveredNodeSlot{lease: lease(pickup), claimOID: claim},
			want: nodeSlotResultClaimMismatchErrorText,
			event: func() ChoreographyEvent {
				e := event(ChoreographyResultAccepted)
				e.PickupID, e.TaskOID, e.ClaimOID, e.ResultReceiptOID = pickup, "result", "other-claim", "receipt"
				return e
			}},
		{name: "pickup ack answering another claim", slot: recoveredNodeSlot{lease: lease(pickup), claimOID: claim},
			want: nodeSlotResultClaimMismatchErrorText,
			event: func() ChoreographyEvent {
				e := event(ChoreographyAckAccepted)
				e.PickupID, e.TaskOID, e.ClaimOID = pickup, "ack", "other-claim"
				return e
			}},
		{name: "second effect differs from the first", slot: recoveredNodeSlot{lease: lease(""), claimOID: claim, effectOID: "first"},
			want: nodeSlotAcceptedEffectsConflictErrorText,
			event: func() ChoreographyEvent {
				e := event(ChoreographyResultAccepted)
				e.TaskOID, e.PriorTaskOID = "second", claim
				return e
			}},
		{name: "terminal before any claim is ignored", slot: recoveredNodeSlot{lease: lease("")},
			event: func() ChoreographyEvent { e := event(ChoreographyTerminal); e.TaskOID = "terminal"; return e },
			check: func(t *testing.T, slot recoveredNodeSlot) { require.Empty(t, slot.terminalOID) }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			slot := test.slot
			before := slot
			err := slot.apply(test.event())
			if test.want != "" {
				require.ErrorContains(t, err, test.want)
				require.Equal(t, before, slot, "a refused event changes no recovered state")
				return
			}
			require.NoError(t, err)
			test.check(t, slot)
		})
	}
}

func TestNodeSlotsErrorsNativeReplayRefusesForeignOrConflictingFinality(t *testing.T) {
	intent := NodeSlotIntent{Run: nodeSlotsErrorsRun, Task: nodeSlotsErrorsHeldTask, Attempt: 1, Weight: 1,
		NativeRecovery: &NodeSlotNativeRecoveryLocator{Node: nodeSlotsErrorsNode}}
	slot := recoveredNativeNodeSlot{lease: NodeSlotLease{ID: nodeSlotLeaseID(intent), Intent: intent}}
	terminal := ChoreographyEvent{Kind: ChoreographyTerminal, Task: intent.Task, Attempt: 1, Node: "other"}
	require.ErrorContains(t, slot.apply(terminal), nodeSlotNativeFinalityNodeMismatchErrorText)
	require.Nil(t, slot.finality)
	terminal.Node = nodeSlotsErrorsNode
	require.NoError(t, slot.apply(terminal))
	second := terminal
	second.TaskOID = "another-terminal"
	require.ErrorContains(t, slot.apply(second), nodeSlotNativeFinalityConflictErrorText)
	require.Equal(t, terminal, *slot.finality, "the first signed finality stays")
}

func TestNodeSlotsErrorsHandoverRecordsAreAuditedBeforeUse(t *testing.T) {
	held := nodeSlotsErrorsLease(nodeSlotsErrorsHeldTask)
	tests := []struct {
		name   string
		mutate func(t *testing.T, a *NodeSlotAuthority)
		want   string
	}{
		{name: "record with a foreign name", want: nodeSlotUnexpectedHandoverEntryErrorText,
			mutate: func(t *testing.T, a *NodeSlotAuthority) {
				nodeSlotsErrorsWrite(t, filepath.Join(a.handoverDir(), nodeSlotsErrorsBadName), "{}", nodeSlotPrivateFileMode)
			}},
		{name: "record is not JSON", want: "invalid character",
			mutate: func(t *testing.T, a *NodeSlotAuthority) {
				nodeSlotsErrorsWrite(t, a.handoverPath(held.ID), nodeSlotsErrorsGarbage, nodeSlotPrivateFileMode)
			}},
		{name: "record names no recovery", want: nodeSlotInvalidHandoverErrorText,
			mutate: func(t *testing.T, a *NodeSlotAuthority) {
				require.NoError(t, a.writeDocument(a.handoverPath(held.ID), nodeSlotHandover{Predecessor: held, Successor: held}))
			}},
		{name: "record folder unreadable", want: nodeSlotsErrorsDenied,
			mutate: func(t *testing.T, a *NodeSlotAuthority) {
				nodeSlotsErrorsClose(t, a.handoverDir())
			}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, a, _ := nodeSlotsErrorsHeld(t)
			require.NoError(t, os.Mkdir(a.handoverDir(), nodeSlotPrivateDirectoryMode))
			test.mutate(t, a)

			_, err := a.Held(t.Context())

			require.ErrorContains(t, err, test.want)
		})
	}
}

func TestNodeSlotsErrorsHandoverTransactionsNeedTheirRecord(t *testing.T) {
	held := nodeSlotsErrorsLease(nodeSlotsErrorsHeldTask)
	other := nodeSlotsErrorsLease(nodeSlotsErrorsOtherTask)
	for _, txn := range []nodeSlotTransaction{
		{Kind: nodeSlotHandoverTransactionKind, Lease: other, Before: 1, After: 2},
		{Kind: nodeSlotHandoverReleaseTransactionKind, Lease: held, Before: 1, After: 0, Evidence: nodeSlotsErrorsEvidenceOID},
	} {
		t.Run(txn.Kind, func(t *testing.T) {
			root, a, _ := nodeSlotsErrorsHeld(t)
			require.NoError(t, a.writeDocument(filepath.Join(a.dir, nodeSlotPendingTransactionFileName), txn))

			reopened, err := OpenNodeSlotAuthority(t.Context(), root, nodeSlotsErrorsNode, nodeSlotsErrorsCapacity)

			require.ErrorContains(t, err, nodeSlotInvalidHandoverTransactionText)
			require.Nil(t, reopened)
			_, err = os.Lstat(a.leasePath(other.ID))
			require.ErrorIs(t, err, os.ErrNotExist, "a refused hand-over writes no successor lease")
		})
	}
}
