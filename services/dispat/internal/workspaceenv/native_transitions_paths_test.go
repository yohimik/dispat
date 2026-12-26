package workspaceenv

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	transitionPriorID         = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	transitionNextID          = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	transitionBadValue        = "invalid"
	transitionBlankValue      = ""
	transitionPaddedValue     = " bad "
	transitionForeignOwner    = "foreign"
	transitionFirstIndex      = 0
	transitionRecordMode      = 0o600
	transitionMaxBytes        = 64 << 10
	transitionExtraByte       = 1
	transitionEventBytes      = int64(32)
	transitionUnknownKindText = "unknown native transition kind"
	transitionSettlementText  = "cannot request release tags"
	transitionMetadataText    = "invalid package, version or prior head"
	transitionPendingText     = "unfinished native transition"
	transitionEffectsText     = "lacks its requested Git effects"
	transitionTagText         = "invalid exact tag"
	transitionStateText       = "unknown native transition state"
	transitionIdentityText    = "identity does not match"
	transitionLimitText       = "exceeds its size limit"
	transitionEntryText       = "malformed native transition entry"
	transitionOwnerText       = "not a participating repository"
	transitionClosedText      = "live pin context is closed"
	transitionTokenText       = "invalid native transition token"
	transitionMismatchText    = "does not match its pending intent"
	transitionTerminalText    = "no longer pending"
	transitionDirectoryText   = "not a directory"
	transitionPublicationText = "publishing native transition"
	transitionDirectoryMode   = 0o700
	transitionTargetCount     = 1
	transitionPushMissing     = false
)

func TestNativeRecordValidationRefusesEachDamagedField(t *testing.T) {
	scope, store := nativeTransitionFixture(t)
	intent := nativeTransitionIntent(transitionPriorID)
	token, err := BeginNativeTransition(scope, intent)
	require.NoError(t, err)
	path := filepath.Join(store.dir, nativeRecordName(intent.Owner, token))
	for _, test := range []struct {
		change func(*NativeTransitionRecord)
		detail string
	}{
		{func(r *NativeTransitionRecord) { r.Kind = transitionBadValue }, transitionUnknownKindText},
		{func(r *NativeTransitionRecord) { r.Kind = NativeTransitionLinkSettlement }, transitionSettlementText},
		{func(r *NativeTransitionRecord) { r.Package = transitionBlankValue }, transitionMetadataText},
		{func(r *NativeTransitionRecord) { r.Package = transitionPaddedValue }, transitionMetadataText},
		{func(r *NativeTransitionRecord) { r.Version = transitionBlankValue }, transitionMetadataText},
		{func(r *NativeTransitionRecord) { r.Version = transitionPaddedValue }, transitionMetadataText},
		{func(r *NativeTransitionRecord) { r.PriorHead = transitionBadValue }, transitionMetadataText},
		{func(r *NativeTransitionRecord) { r.State = NativeTransitionPending }, transitionPendingText},
		{func(r *NativeTransitionRecord) { r.PushComplete = transitionPushMissing }, transitionEffectsText},
		{func(r *NativeTransitionRecord) { r.Tags = nil }, transitionEffectsText},
		{func(r *NativeTransitionRecord) { r.Tags[transitionFirstIndex].Name = transitionPaddedValue }, transitionTagText},
		{func(r *NativeTransitionRecord) { r.Tags[transitionFirstIndex].Commit = transitionPriorID }, transitionTagText},
		{func(r *NativeTransitionRecord) { r.Tags = append(r.Tags, r.Tags[transitionFirstIndex]) }, transitionTagText},
		{func(r *NativeTransitionRecord) { r.State = transitionBadValue }, transitionStateText},
		{func(r *NativeTransitionRecord) { r.Owner = transitionForeignOwner }, transitionIdentityText},
	} {
		record := NativeTransitionRecord{Token: token, State: NativeTransitionCompleted, NativeTransition: completeNativeTransition(intent, transitionNextID)}
		test.change(&record)
		payload, err := json.Marshal(record)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(path, payload, transitionRecordMode))
		records, err := store.NativeTransitions(intent.Owner)
		require.ErrorContains(t, err, test.detail)
		require.Empty(t, records)
	}
	require.NoError(t, os.WriteFile(path, make([]byte, transitionMaxBytes+transitionExtraByte), transitionRecordMode))
	_, err = store.NativeTransitions(intent.Owner)
	require.ErrorContains(t, err, transitionLimitText)
	require.NoError(t, os.Rename(path, filepath.Join(store.dir, nativeOwnerPrefix(intent.Owner)+transitionBadValue)))
	_, err = store.NativeTransitions(intent.Owner)
	require.ErrorContains(t, err, transitionEntryText)
}

func TestNativeRefusalsPreservePendingIntentUntilFailure(t *testing.T) {
	scope, store := nativeTransitionFixture(t)
	intent := nativeTransitionIntent(transitionPriorID)
	token, err := BeginNativeTransition(scope, intent)
	require.NoError(t, err)
	before, err := store.NativeJournalRevision(intent.Owner)
	require.NoError(t, err)
	complete := completeNativeTransition(intent, transitionNextID)
	require.ErrorContains(t, CompleteNativeTransition(scope, transitionBadValue, complete), transitionTokenText)
	require.ErrorContains(t, FailNativeTransition(scope, transitionBadValue, intent.Owner), transitionTokenText)
	complete.Version = transitionBadValue
	require.ErrorContains(t, CompleteNativeTransition(scope, token, complete), transitionMismatchText)
	record, found, err := store.NativeTransition(intent.Owner, token)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, NativeTransitionPending, record.State)
	require.Equal(t, intent, record.NativeTransition)
	require.NoError(t, FailNativeTransition(scope, token, intent.Owner))
	require.ErrorContains(t, FailNativeTransition(scope, token, intent.Owner), transitionTerminalText)
	require.ErrorContains(t, CompleteNativeTransition(scope, token, complete), transitionTerminalText)
	after, err := store.NativeJournalRevision(intent.Owner)
	require.NoError(t, err)
	require.Equal(t, before.Size+transitionEventBytes, after.Size)
	record, found, err = store.NativeTransition(intent.Owner, token)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, NativeTransitionFailed, record.State)
}

func TestNativeReaderRejectsForeignAndClosedOwners(t *testing.T) {
	scope, store := nativeTransitionFixture(t)
	reader, err := OpenLivePins(scope.Root, scope.ConfigPath, scope.Environment)
	require.NoError(t, err)
	_, err = reader.NativeTransitions(transitionForeignOwner)
	require.ErrorContains(t, err, transitionOwnerText)
	_, err = store.NativeJournalRevision(transitionForeignOwner)
	require.ErrorContains(t, err, transitionOwnerText)
	_, _, err = store.NativeTransition(transitionForeignOwner, transitionBadValue)
	require.ErrorContains(t, err, transitionOwnerText)
	require.NoError(t, store.Close())
	_, err = store.NativeTransitions(transitionForeignOwner)
	require.ErrorContains(t, err, transitionClosedText)
	_, err = store.NativeJournalRevision(transitionForeignOwner)
	require.ErrorContains(t, err, transitionClosedText)
	_, _, err = store.NativeTransition(transitionForeignOwner, transitionBadValue)
	require.ErrorContains(t, err, transitionClosedText)
}

func TestNativeJournalRejectsASubstitutedDirectory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, transitionBadValue)
	require.NoError(t, os.WriteFile(path, nil, transitionRecordMode))
	owner := nativeTransitionIntent(transitionPriorID).Owner
	require.ErrorContains(t, appendNativeEvent(path, owner), transitionDirectoryText)
	_, err := readNativeRevision(path, owner)
	require.ErrorContains(t, err, transitionDirectoryText)
	_, err = readNativeTransitions(path, owner, nil)
	require.ErrorContains(t, err, transitionDirectoryText)
}

func TestNativeRecordPublicationRefusesDirectoryTarget(t *testing.T) {
	scope, _ := nativeTransitionFixture(t)
	intent := nativeTransitionIntent(transitionPriorID)
	token, err := BeginNativeTransition(scope, intent)
	require.NoError(t, err)
	record := NativeTransitionRecord{Token: token, State: NativeTransitionCompleted, NativeTransition: completeNativeTransition(intent, transitionNextID)}
	dir := t.TempDir()
	target := filepath.Join(dir, nativeRecordName(intent.Owner, token))
	require.NoError(t, os.Mkdir(target, transitionDirectoryMode))
	require.ErrorContains(t, writeNativeRecord(dir, record), transitionPublicationText)
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, transitionTargetCount)
	require.True(t, entries[transitionFirstIndex].IsDir())
}

func TestAbsentNativeReaderAndEmptyRevisionHaveDifferentEvidence(t *testing.T) {
	var store *LivePinStore
	var reader *LivePinReader
	records, err := store.NativeTransitions(transitionForeignOwner)
	require.NoError(t, err)
	require.Nil(t, records)
	records, err = reader.NativeTransitions(transitionForeignOwner)
	require.NoError(t, err)
	require.Nil(t, records)
	record, found, err := store.NativeTransition(transitionForeignOwner, transitionBadValue)
	require.NoError(t, err)
	require.False(t, found)
	require.Zero(t, record)
	revision, err := store.NativeJournalRevision(transitionForeignOwner)
	require.NoError(t, err)
	require.Zero(t, revision)
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, nativeRevisionName(transitionForeignOwner)), nil, transitionRecordMode))
	revision, err = readNativeRevision(dir, transitionForeignOwner)
	require.NoError(t, err)
	require.Equal(t, NativeJournalRevision{Exists: true}, revision)
}

func TestNativeTokenRefusalPrecedesRecordAccess(t *testing.T) {
	const invalidToken = "Xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const validToken = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	dir := t.TempDir()
	record := NativeTransitionRecord{Token: invalidToken}
	require.ErrorContains(t, validateNativeRecord(record, nil), transitionTokenText)
	require.ErrorContains(t, writeNativeRecord(dir, record), transitionTokenText)
	_, err := readNativeRecord(nativeRecordLookup{dir: dir, token: invalidToken})
	require.ErrorContains(t, err, transitionTokenText)
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Empty(t, entries)
	missing := filepath.Join(dir, transitionBadValue)
	_, err = readNativeRecord(nativeRecordLookup{dir: missing, token: validToken})
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestNativeCompletionAndFailureRequireTheOriginalWorkspace(t *testing.T) {
	const mismatch = "does not match this workspace"
	scope, store := nativeTransitionFixture(t)
	intent := nativeTransitionIntent(transitionPriorID)
	token, err := BeginNativeTransition(scope, intent)
	require.NoError(t, err)
	scope.Root = t.TempDir()
	require.ErrorContains(t, CompleteNativeTransition(scope, token, completeNativeTransition(intent, transitionNextID)), mismatch)
	require.ErrorContains(t, FailNativeTransition(scope, token, intent.Owner), mismatch)
	record, found, err := store.NativeTransition(intent.Owner, token)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, NativeTransitionPending, record.State)
}

func TestNativeBeginSurfacesAnUnwritableRevision(t *testing.T) {
	const malformed = "revision is malformed"
	scope, store := nativeTransitionFixture(t)
	intent := nativeTransitionIntent(transitionPriorID)
	path := filepath.Join(store.dir, nativeRevisionName(intent.Owner))
	require.NoError(t, os.WriteFile(path, []byte(transitionBadValue), transitionRecordMode))
	token, err := BeginNativeTransition(scope, intent)
	require.ErrorContains(t, err, malformed)
	require.Empty(t, token)
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, transitionBadValue, string(got))
}
