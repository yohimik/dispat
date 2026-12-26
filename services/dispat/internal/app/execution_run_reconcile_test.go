package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/kit/pkg/clock"
)

const (
	stoppedTaskBuild         = "beta:1:"
	stoppedTaskPublish       = "beta:2:"
	stoppedTaskLower         = "alpha:1:"
	stoppedTaskOtherPublish  = "alpha:2:"
	stoppedFirstPickupID     = "pickup-a"
	stoppedNextPickupID      = "pickup-b"
	stoppedBuildClause       = `, with an unsettled claim for task "beta:1:"`
	stoppedPublicationClause = `, with unknown destination outcome for publication task "beta:2:" (see E228)`
)

func TestRetainedReleaseNamesUnsettledClaims(t *testing.T) {
	tasks := []execution.ChoreographyTaskSpec{{Task: stoppedTaskLower, Kind: execution.KindBuild},
		{Task: stoppedTaskBuild, Kind: execution.KindBuild}, {Task: stoppedTaskPublish, Kind: execution.KindPublish},
		{Task: stoppedTaskOtherPublish, Kind: execution.KindPublish}}
	lowerBuild := execution.ChoreographyEvent{Kind: execution.ChoreographyClaimAccepted, Task: stoppedTaskLower}
	publish := execution.ChoreographyEvent{Kind: execution.ChoreographyClaimAccepted, Task: stoppedTaskPublish}
	otherPublish := execution.ChoreographyEvent{Kind: execution.ChoreographyClaimAccepted, Task: stoppedTaskOtherPublish}
	firstPickup := execution.ChoreographyEvent{Kind: execution.ChoreographyClaimAccepted, Task: stoppedTaskBuild, PickupID: stoppedFirstPickupID}
	nextPickup := execution.ChoreographyEvent{Kind: execution.ChoreographyClaimAccepted, Task: stoppedTaskBuild, PickupID: stoppedNextPickupID}
	contactLost := execution.ChoreographyEvent{Kind: execution.ChoreographyPickupContactLost, Task: stoppedTaskBuild, PickupID: stoppedFirstPickupID}
	pickupSettled := execution.ChoreographyEvent{Kind: execution.ChoreographyPickupSettled, Task: stoppedTaskBuild, PickupID: stoppedFirstPickupID}
	retryReady := execution.ChoreographyEvent{Kind: execution.ChoreographyRetryReady, Task: stoppedTaskBuild, PickupID: stoppedNextPickupID}
	terminal := execution.ChoreographyEvent{Kind: execution.ChoreographyTerminal, Task: stoppedTaskBuild, PickupID: stoppedNextPickupID}
	for _, row := range []struct {
		name   string
		events []execution.ChoreographyEvent
		want   string
	}{
		{name: "no claim"},
		{name: "publication claim without start evidence", events: []execution.ChoreographyEvent{publish}, want: stoppedPublicationClause},
		{name: "publication takes precedence over a lower build", events: []execution.ChoreographyEvent{lowerBuild, publish},
			want: stoppedPublicationClause},
		{name: "all publications in task order", events: []execution.ChoreographyEvent{publish, lowerBuild, otherPublish},
			want: `, with unknown destination outcomes for publication tasks "alpha:2:", "beta:2:" (see E228)`},
		{name: "a terminal publication leaves the lowest generic claim", events: []execution.ChoreographyEvent{
			publish, firstPickup, lowerBuild, {Kind: execution.ChoreographyTerminal, Task: stoppedTaskPublish}},
			want: `, with an unsettled claim for task "alpha:1:"`},
		{name: "an accepted result leaves its pickup unsettled", events: []execution.ChoreographyEvent{
			firstPickup, {Kind: execution.ChoreographyResultAccepted, Task: stoppedTaskBuild, PickupID: stoppedFirstPickupID}},
			want: stoppedBuildClause},
		{name: "contact loss alone leaves the pickup unsettled", events: []execution.ChoreographyEvent{firstPickup, contactLost},
			want: stoppedBuildClause},
		{name: "the successor terminal cannot settle a lost pickup", events: []execution.ChoreographyEvent{
			firstPickup, contactLost, nextPickup, terminal}, want: stoppedBuildClause},
		{name: "late pickup settlement clears the lost pickup after the successor terminal", events: []execution.ChoreographyEvent{
			firstPickup, contactLost, nextPickup, terminal, pickupSettled}},
		{name: "late pickup settlement cannot settle the live successor", events: []execution.ChoreographyEvent{
			firstPickup, contactLost, nextPickup, pickupSettled}, want: stoppedBuildClause},
		{name: "retry ready settles only the named pickup", events: []execution.ChoreographyEvent{
			firstPickup, contactLost, nextPickup, retryReady}, want: stoppedBuildClause},
		{name: "retry ready settles the last pickup", events: []execution.ChoreographyEvent{
			firstPickup, contactLost, nextPickup, pickupSettled, retryReady}},
	} {
		t.Run(row.name, func(t *testing.T) {
			claims := make(retainedReleaseClaims)
			for _, event := range row.events {
				claims.apply(event)
			}
			require.Equal(t, row.want, claims.diagnostic(tasks))
		})
	}
}

func TestInterruptedFirstRunBeforeRemoteEffectsRetiresExactLocator(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("distributed first-node journal requires durable directory replacement")
	}
	root := t.TempDir()
	fixtureGit(t, root, "init", "-q")
	settings := &config.File{Execution: &config.ExecutionConfig{
		Workers: []config.ExecutionWorkerConfig{{Name: "peer"}},
	}}
	first := newTestApp(root, settings, zerolog.Nop())
	first.startExecutionRun()
	require.NoError(t, first.prepareFirstRunIdentity(t.Context(), "https://127.0.0.1:43881", ""))
	prior := first.runID
	require.NoError(t, first.returnJournal.close())
	first.returnJournal = nil

	restarted := newTestApp(root, settings, zerolog.Nop())
	require.NoError(t, restarted.reconcilePriorFirstRun(t.Context()))
	gitDir, err := restarted.git.GitDir(t.Context())
	require.NoError(t, err)
	_, err = os.Stat(filepath.Join(gitDir, "dispat", "return-runs", "active-run"))
	require.ErrorIs(t, err, os.ErrNotExist)
	_, err = os.Stat(filepath.Join(gitDir, "dispat", "return-runs", prior, "identity.json"))
	require.NoError(t, err, "the protected identity remains for audit")
}

func TestInterruptedFirstRunRetainsPreparedLockBeforeReconciliation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("distributed first-node journal requires durable directory replacement")
	}
	root := t.TempDir()
	fixtureGit(t, root, "init", "-q")
	settings := &config.File{Execution: &config.ExecutionConfig{
		Workers: []config.ExecutionWorkerConfig{{Name: "peer"}},
	}}
	first := newTestApp(root, settings, zerolog.Nop())
	first.startExecutionRun()
	require.NoError(t, first.prepareFirstRunIdentity(t.Context(), "https://127.0.0.1:43881", ""))
	require.NoError(t, first.returnJournal.recordPreparedLock("", release.PreparedLockIdentity{
		Run: first.runID, Remote: "origin", LocalTag: "dispat-release-lock-attempt-a",
		Object: strings.Repeat("b", 40),
	}))
	require.NoError(t, first.returnJournal.close())
	first.returnJournal = nil

	restarted := newTestApp(root, settings, zerolog.Nop())
	require.ErrorContains(t, restarted.reconcilePriorFirstRun(t.Context()), "cannot be read")
	gitDir, err := restarted.git.GitDir(t.Context())
	require.NoError(t, err)
	active, err := readActiveRun(filepath.Join(gitDir, "dispat", "return-runs", "active-run"))
	require.NoError(t, err)
	require.Equal(t, first.runID, active)
}

func TestInterruptedFirstRunDeletesOnlyItsUnstartedRemoteLock(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("distributed first-node journal requires durable directory replacement")
	}
	for _, foreign := range []bool{false, true} {
		name := "owned"
		if foreign {
			name = "foreign-replaced"
		}
		t.Run(name, func(t *testing.T) {
			root, remote := t.TempDir(), t.TempDir()
			fixtureGit(t, root, "init", "-q")
			fixtureGit(t, root, "config", "user.name", "Test")
			fixtureGit(t, root, "config", "user.email", "test@example.com")
			require.NoError(t, os.WriteFile(filepath.Join(root, "README"), []byte("source\n"), 0o644))
			fixtureGit(t, root, "add", "README")
			fixtureGit(t, root, "commit", "-qm", "initial")
			fixtureGit(t, remote, "init", "--bare", "-q")
			settings := &config.File{Execution: &config.ExecutionConfig{
				Workers: []config.ExecutionWorkerConfig{{Name: "peer"}},
			}}
			first := newTestApp(root, settings, zerolog.Nop())
			first.startExecutionRun()
			require.NoError(t, first.prepareFirstRunIdentity(t.Context(), "https://127.0.0.1:43881", ""))
			lock := release.NewLock(clock.System{}, release.LockSettings{Git: first.git, Remote: remote, Run: first.runID, Log: zerolog.Nop(),
				OnPrepared: func(_ context.Context, prepared release.PreparedLockIdentity) error {
					return first.returnJournal.recordPreparedLock("", prepared)
				}})
			require.NoError(t, lock.Acquire(t.Context()))
			owned, err := first.git.RemoteTagObject(t.Context(), remote, release.LockTagName)
			require.NoError(t, err)
			require.NotEmpty(t, owned)
			if foreign {
				fixtureGit(t, root, "tag", "-a", "foreign-lock", "-m", "another run", "HEAD")
				fixtureGit(t, root, "push", "--force", remote,
					"refs/tags/foreign-lock:refs/tags/"+release.LockTagName)
			}
			require.NoError(t, first.returnJournal.close())
			first.returnJournal = nil
			restarted := newTestApp(root, settings, zerolog.Nop())
			err = restarted.reconcilePriorFirstRun(t.Context())
			current, readErr := restarted.git.RemoteTagObject(t.Context(), remote, release.LockTagName)
			require.NoError(t, readErr)
			if foreign {
				require.ErrorContains(t, err, "was replaced")
				require.NotEmpty(t, current)
				require.NotEqual(t, owned, current, "a foreign lock was deleted")
			} else {
				require.NoError(t, err)
				require.Empty(t, current, "the exact old lock was not released")
			}
		})
	}
}

type lostPreparedLockDeleteReply struct {
	object  string
	deletes int
}

func (f *lostPreparedLockDeleteReply) RemoteTagObject(context.Context, string, string) (string, error) {
	return f.object, nil
}

func (f *lostPreparedLockDeleteReply) DeleteRemoteTagLease(_ context.Context, _, _, expected string) error {
	if f.object != expected {
		return errors.New("another object holds the lock")
	}
	f.deletes++
	f.object = "" // The remote applied the delete, but its reply was lost.
	return errors.New("connection ended after push")
}

func TestInterruptedFirstRunSettlesLostPreparedLockDeleteReply(t *testing.T) {
	const oid = "0123456789abcdef0123456789abcdef01234567"
	remote := &lostPreparedLockDeleteReply{object: oid}
	identity := firstRunIdentity{Run: "run-one", PreparedLocks: map[string]release.PreparedLockIdentity{
		"": {Run: "run-one", Remote: "file:///remote", LocalTag: "dispat-release-lock-attempt-a", Object: oid},
	}}
	require.NoError(t, reconcileUnstartedReleaseLocksWithGit(t.Context(), identity, remote))
	require.Equal(t, 1, remote.deletes)
	require.Empty(t, remote.object)
}
