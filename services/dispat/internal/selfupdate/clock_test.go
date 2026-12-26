package selfupdate

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"
)

// clockWaitBound is how long a test waits for the code under test to reach
// its clock. It is far longer than any of them needs, and far shorter than the
// package timeout, so a regression fails with a message instead of hanging.
const clockWaitBound = 5 * time.Second

// awaitTimers waits until mock holds n timers, and fails the test if the code
// under test has not set them within clockWaitBound.
func awaitTimers(t testing.TB, mock *clock.Mock, n int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), clockWaitBound)
	defer cancel()
	require.NoError(t, mock.AwaitTimers(ctx, n),
		"the code under test did not set %d timers on its clock within %s", n, clockWaitBound)
}

// TestReplaceDatesTheBackupOnItsClock: the backup's retention starts at the
// instant the clock reads when the swap commits, not at the outgoing binary's
// own modification time.
func TestReplaceDatesTheBackupOnItsClock(t *testing.T) {
	requireExec(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "dispat")
	incoming := filepath.Join(dir, "incoming")
	fakeBinary(t, exe, "1.0.0")
	fakeBinary(t, incoming, "1.1.0")
	swapped := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

	backup, err := Replace(clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: swapped}}), exe, incoming)
	require.NoError(t, err)
	info, err := os.Stat(backup)
	require.NoError(t, err)
	assert.True(t, info.ModTime().Equal(swapped), "the backup is dated %s, want %s", info.ModTime(), swapped)
}

// TestTypesBuiltWithoutAClockRefuseToWork: a Source, an Installer or a
// VersionValidator assembled as a literal, without its constructor, says so
// instead of reaching the network or running a binary.
func TestTypesBuiltWithoutAClockRefuseToWork(t *testing.T) {
	_, err := (&Source{APIURL: "http://127.0.0.1:1"}).Latest(context.Background())
	require.ErrorIs(t, err, errSourceWithoutClock)

	_, err = (&Installer{InstallerSettings: InstallerSettings{Exe: filepath.Join(t.TempDir(), "tool")}}).Fetch(context.Background(), Asset{}, t.TempDir(), "tool")
	require.ErrorIs(t, err, errInstallerWithoutClock)

	require.ErrorIs(t, VersionValidator{Want: "1.0.0"}.Validate(context.Background(), "missing"), errValidatorWithoutClock)
}

// TestNilClocksAreRefusedAtOnce: a constructor given no clock panics where
// the value is built, and a function given none answers a named error
// before it runs or moves anything.
func TestNilClocksAreRefusedAtOnce(t *testing.T) {
	assert.PanicsWithError(t, errSourceWithoutClock.Error(), func() { NewSource(nil, Source{}) })
	assert.PanicsWithError(t, errInstallerWithoutClock.Error(), func() { NewInstaller(nil, InstallerSettings{}) })
	assert.PanicsWithError(t, errValidatorWithoutClock.Error(), func() { NewVersionValidator(nil, VersionValidator{}) })

	dir := t.TempDir()
	exe := filepath.Join(dir, "tool")
	require.NoError(t, os.WriteFile(exe, []byte("current"), 0o755))
	require.NoError(t, os.WriteFile(BackupPath(exe), []byte("previous"), 0o755))
	_, err := BackupVersion(context.Background(), nil, exe)
	require.ErrorIs(t, err, errBackupVersionWithoutClock)
	_, _, err = Rollback(context.Background(), nil, exe)
	require.ErrorIs(t, err, errRollbackWithoutClock)
	_, err = Replace(nil, exe, BackupPath(exe))
	require.ErrorIs(t, err, errReplaceWithoutClock)
	require.ErrorIs(t, Restore(nil, exe), errRestoreWithoutClock)
	assert.Equal(t, []byte("current"), read(t, exe), "nothing was moved")
	assert.Equal(t, []byte("previous"), read(t, BackupPath(exe)), "nothing was moved")
}

// TestRollbackRunsBothBinariesOnItsClockAndContext: a rollback bounds the
// backup's version check and the narration of the binary it replaces at the
// smoke timeout on its own clock, ends either at once when its caller's
// context ends, and dates the backup it leaves at the clock's instant.
func TestRollbackRunsBothBinariesOnItsClockAndContext(t *testing.T) {
	requireExec(t)
	for name, c := range map[string]struct {
		backupHangs bool
		cancel      bool
	}{
		"a backup that never answers, on the clock":           {backupHangs: true},
		"a backup that never answers, on the context":         {backupHangs: true, cancel: true},
		"a current binary that never answers, on the clock":   {},
		"a current binary that never answers, on the context": {cancel: true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			exe := filepath.Join(dir, "dispat")
			// The binary that hangs says when it started, so the timer awaited
			// below is its own and not the one of the run before it.
			started := filepath.Join(dir, "started")
			hang := []byte("#!/bin/sh\ntouch '" + started + "'\nexec /bin/sleep 60\n")
			if c.backupHangs {
				require.NoError(t, os.WriteFile(BackupPath(exe), hang, 0o755))
				fakeBinary(t, exe, "1.1.0")
			} else {
				fakeBinary(t, BackupPath(exe), "1.0.0")
				require.NoError(t, os.WriteFile(exe, hang, 0o755))
			}
			start := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
			scheduler := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: start}})
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			type outcome struct {
				from, to string
				err      error
			}
			answered := make(chan outcome, 1)
			go func() {
				from, to, err := Rollback(ctx, scheduler, exe)
				answered <- outcome{from, to, err}
			}()
			require.Eventually(t, func() bool {
				_, err := os.Stat(started)
				return err == nil
			}, clockWaitBound, time.Millisecond, "the binary that hangs never started")
			awaitTimers(t, scheduler, 1)
			if c.cancel {
				cancel()
			} else {
				scheduler.Advance(smokeTimeout - time.Nanosecond)
				select {
				case <-answered:
					t.Fatal("the binary was stopped before its clock passed the smoke timeout")
				case <-time.After(100 * time.Millisecond):
				}
				scheduler.Advance(time.Nanosecond)
			}
			var got outcome
			select {
			case got = <-answered:
			case <-time.After(clockWaitBound):
				t.Fatal("the rollback outlived its bound")
			}
			if c.backupHangs {
				require.Error(t, got.err, "a backup that does not answer is not rolled back to")
				return
			}
			require.NoError(t, got.err)
			assert.Equal(t, "1.0.0", got.to)
			assertDatedAt(t, BackupPath(exe), scheduler.Now())
		})
	}
}

// TestInstallDatesTheBackupOnItsClock: the swap an installer commits dates
// the backup it keeps at the instant the installer's clock reads.
func TestInstallDatesTheBackupOnItsClock(t *testing.T) {
	requireExec(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "dispat")
	fakeBinary(t, exe, "1.0.0")
	asset, _ := assetServer(t, []byte("#!/bin/sh\necho \"dispat 1.1.0 (test)\"\n"))
	// The clock also decides whether a staged download is abandoned, so it
	// starts at the files' own instant: a reading years ahead would sweep the
	// download this install is about to move into place.
	installed := time.Now().Truncate(time.Second).Add(time.Minute)

	i := NewInstaller(clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: installed}}), InstallerSettings{Exe: exe})
	backup, err := i.Install(context.Background(), asset)
	require.NoError(t, err)
	assertDatedAt(t, backup, installed)
}

// TestAFirstInstallDatesTheBackupItKeepsOnItsClock: a backup that was
// already in place becomes the installed binary's rollback, and its
// retention starts at the instant the clock reads.
func TestAFirstInstallDatesTheBackupItKeepsOnItsClock(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "tool")
	require.NoError(t, os.WriteFile(BackupPath(exe), []byte("previous"), 0o755))
	incoming := filepath.Join(dir, "incoming")
	require.NoError(t, os.WriteFile(incoming, []byte("incoming"), 0o755))
	installed := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

	backup, err := Replace(clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: installed}}), exe, incoming)
	require.NoError(t, err)
	require.Equal(t, BackupPath(exe), backup)
	assertDatedAt(t, backup, installed)
}

// TestRunningABinaryIsBoundedOnItsClock: the version check of a download,
// the read of a backup's version and the version a rollback reports each stop
// a binary that never answers when their clock passes the smoke timeout, and
// not before.
func TestRunningABinaryIsBoundedOnItsClock(t *testing.T) {
	requireExec(t)
	path := filepath.Join(t.TempDir(), "dispat")
	require.NoError(t, os.WriteFile(BackupPath(path), []byte("#!/bin/sh\nexec /bin/sleep 60\n"), 0o755))
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\nexec /bin/sleep 60\n"), 0o755))
	for name, run := range map[string]func(clock.Schedulerx) error{
		"the version check": func(scheduler clock.Schedulerx) error {
			return NewVersionValidator(scheduler, VersionValidator{Want: "1.0.0"}).Validate(context.Background(), path)
		},
		"the backup's version": func(scheduler clock.Schedulerx) error {
			_, err := BackupVersion(context.Background(), scheduler, path)
			return err
		},
		"a binary's version": func(scheduler clock.Schedulerx) error {
			runVersion(context.Background(), scheduler, path)
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			scheduler := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)}})
			answered := make(chan error, 1)
			go func() { answered <- run(scheduler) }()
			awaitTimers(t, scheduler, 1)
			scheduler.Advance(smokeTimeout - time.Nanosecond)
			select {
			case <-answered:
				t.Fatal("the binary was stopped before its clock passed the smoke timeout")
			case <-time.After(100 * time.Millisecond):
			}
			scheduler.Advance(time.Nanosecond)
			select {
			case <-answered:
			case <-time.After(clockWaitBound):
				t.Fatal("the binary outlived the smoke timeout on its clock")
			}
		})
	}
}

// TestDownloadsAreBoundedOnTheirClock: the release listing and an asset
// download take their client's timeout as a deadline on their clock. The mock
// starts an hour in the past, so net/http adds no wall-clock timer of its
// own and only the mock decides when a request that gets no answer ends.
func TestDownloadsAreBoundedOnTheirClock(t *testing.T) {
	unblock := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-unblock }))
	defer srv.Close()
	defer close(unblock)
	for name, c := range map[string]struct {
		timeout time.Duration
		run     func(clock.Schedulerx) error
	}{
		"the release listing": {timeout: listTimeout, run: func(scheduler clock.Schedulerx) error {
			src := NewSource(scheduler, Source{APIURL: srv.URL, Owner: "o", Repo: "r"})
			_, err := src.Latest(context.Background())
			return err
		}},
		"an asset download": {timeout: downloadTimeout, run: func(scheduler clock.Schedulerx) error {
			i := NewInstaller(scheduler, InstallerSettings{Exe: filepath.Join(t.TempDir(), "tool")})
			_, err := i.Fetch(context.Background(), Asset{Name: "tool", URL: srv.URL + "/tool"}, t.TempDir(), "tool")
			return err
		}},
	} {
		t.Run(name, func(t *testing.T) {
			scheduler := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Now().Add(-time.Hour)}})
			answered := make(chan error, 1)
			go func() { answered <- c.run(scheduler) }()
			awaitTimers(t, scheduler, 1)
			scheduler.Advance(c.timeout - time.Nanosecond)
			select {
			case err := <-answered:
				t.Fatalf("the request ended before its clock passed the timeout: %v", err)
			case <-time.After(100 * time.Millisecond):
			}
			scheduler.Advance(time.Nanosecond)
			select {
			case err := <-answered:
				require.ErrorIs(t, err, context.DeadlineExceeded)
			case <-time.After(clockWaitBound):
				t.Fatal("the request outlived its timeout on its clock")
			}
		})
	}
}
