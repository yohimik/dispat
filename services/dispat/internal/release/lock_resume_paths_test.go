package release

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	adoptionRunID           = "recovered"
	adoptionObjectID        = "object-id"
	adoptionForeignText     = "foreign"
	adoptionEmptyText       = ""
	adoptionReadOperation   = "resolve"
	adoptionIncompleteText  = "incomplete prepared lock identity"
	adoptionReadErrorText   = "local prepared lock identity cannot be read"
	adoptionMismatchText    = "differs from journal"
	adoptionRemoteErrorText = "could not be verified"
)

func newRecoveryLock(git *fakeLockGit) (*Lock, PreparedLockIdentity) {
	lock := newLock(git, &bytes.Buffer{})
	lock.Run = adoptionRunID
	return lock, PreparedLockIdentity{Run: lock.Run, Remote: lock.Remote, LocalTag: gitx.LockAttemptTagPrefix + lock.Run, Object: adoptionObjectID}
}

func TestAdoptPreparedRefusesAnIncompleteOrForeignIdentity(t *testing.T) {
	git := &fakeLockGit{}
	lock, valid := newRecoveryLock(git)
	var missing *Lock
	require.ErrorContains(t, missing.AdoptPrepared(t.Context(), valid), adoptionIncompleteText)
	for _, change := range []func(*PreparedLockIdentity){
		func(p *PreparedLockIdentity) { p.Run = adoptionForeignText },
		func(p *PreparedLockIdentity) { p.Remote = adoptionForeignText },
		func(p *PreparedLockIdentity) { p.LocalTag = adoptionForeignText },
		func(p *PreparedLockIdentity) { p.Object = adoptionEmptyText },
	} {
		prepared := valid
		change(&prepared)
		require.ErrorContains(t, lock.AdoptPrepared(t.Context(), prepared), adoptionIncompleteText)
	}
	lock.held = releasePreparedLockHeldState
	require.ErrorContains(t, lock.AdoptPrepared(t.Context(), valid), adoptionIncompleteText)
	require.Empty(t, git.calls)
}

func TestAdoptPreparedRefusesAnUnreadableOrDifferentLocalTag(t *testing.T) {
	git := &fakeLockGit{failures: map[string]error{adoptionReadOperation: assert.AnError}}
	lock, prepared := newRecoveryLock(git)
	err := lock.AdoptPrepared(t.Context(), prepared)
	require.ErrorContains(t, err, adoptionReadErrorText)
	require.ErrorIs(t, err, assert.AnError)
	git.failures = nil
	prepared.Object = adoptionForeignText
	require.ErrorContains(t, lock.AdoptPrepared(t.Context(), prepared), adoptionMismatchText)
	require.False(t, lock.held)
}

func TestAdoptPreparedRefusesAnUnverifiableRemote(t *testing.T) {
	git := &fakeLockGit{}
	lock, prepared := newRecoveryLock(git)
	require.ErrorContains(t, lock.AdoptPrepared(t.Context(), prepared), adoptionRemoteErrorText)
	require.NoError(t, lock.Release(t.Context()))
	require.Equal(t, []string{adoptionReadOperation}, git.calls)
	require.Empty(t, git.deleteOID)
}
