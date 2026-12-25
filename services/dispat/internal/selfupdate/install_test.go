package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"
)

// The install and rollback paths both run the binary they are about to trust,
// so these tests need files that really execute. A shell script is the
// cheapest thing that does, which also means they are Unix tests: Windows is
// covered by the integration suite, which builds real binaries.
func requireExec(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fixtures are shell scripts")
	}
}

// fakeBinary writes something that answers --version the way dispat does.
func fakeBinary(t *testing.T, path, version string) {
	t.Helper()
	script := fmt.Sprintf("#!/bin/sh\necho \"dispat %s (%s_%s)\"\n", version, runtime.GOOS, runtime.GOARCH)
	require.NoError(t, os.WriteFile(path, []byte(script), 0o755))
}

func TestVersionValidatorRequiresExactVersion(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture is a shell script")
	}
	path := filepath.Join(t.TempDir(), "dispat")
	for _, version := range []string{"1.2.30", "1.2.3-rc.1", "11.2.3"} {
		t.Run(version, func(t *testing.T) {
			fakeBinary(t, path, version)
			err := (NewVersionValidator(clock.System{}, VersionValidator{Want: "1.2.3"})).Validate(context.Background(), path)
			require.ErrorContains(t, err, "different version")
		})
	}
	fakeBinary(t, path, "1.2.3")
	require.NoError(t, (NewVersionValidator(clock.System{}, VersionValidator{Want: "1.2.3"})).Validate(context.Background(), path))
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\nprintf '  logo\\n\\ndispat 1.2.3 (linux_arm64)\\n'\n"), 0o755))
	require.NoError(t, (NewVersionValidator(clock.System{}, VersionValidator{Want: "1.2.3"})).Validate(context.Background(), path), "the version line may follow the CLI logo")
}

// brokenBinary writes a file that cannot run at all.
func brokenBinary(t *testing.T, path string) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte("\x00\x01not a program"), 0o755))
}

// assetServer serves body as the release asset, and reports how the asset
// should be described so the checks agree with what is on the wire.
func assetServer(t *testing.T, body []byte) (Asset, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		// The asset download must never carry credentials: it redirects to
		// object storage, which rejects a forwarded Authorization header.
		assert.Empty(t, req.Header.Get("Authorization"), "the asset download is unauthenticated")
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	sum := sha256.Sum256(body)
	return Asset{
		Name: AssetName(runtime.GOOS, runtime.GOARCH), URL: srv.URL + "/dl",
		Size: int64(len(body)), Digest: "sha256:" + hex.EncodeToString(sum[:]),
	}, srv
}

// TestInstallReplacesTheBinaryAndKeepsTheOldOne: the whole path, end to end.
// What was running is kept as the backup with its clock started now, what
// arrived is in its place, and the mode of the outgoing binary is carried
// over rather than reset to whatever the umask says.
func TestInstallReplacesTheBinaryAndKeepsTheOldOne(t *testing.T) {
	requireExec(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "dispat")
	fakeBinary(t, exe, "1.0.0")
	require.NoError(t, os.Chmod(exe, 0o750))

	newBinary := []byte("#!/bin/sh\necho \"dispat 1.1.0 (test)\"\n")
	asset, _ := assetServer(t, newBinary)

	i := NewInstaller(clock.System{}, InstallerSettings{Exe: exe, Validator: NewVersionValidator(clock.System{}, VersionValidator{Want: "1.1.0"})})
	backup, err := i.Install(context.Background(), asset)
	require.NoError(t, err)

	assert.Equal(t, filepath.Join(dir, "dispat.backup"), backup)
	assert.Equal(t, newBinary, read(t, exe), "the release is in place")
	assert.Contains(t, string(read(t, backup)), "1.0.0", "the outgoing binary is kept")

	info, err := os.Stat(exe)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o750), info.Mode().Perm(), "the mode is carried over, execute bits included")

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 2, "nothing is left behind: %v", names(entries))
}

// TestInstallRefusesWhatDoesNotMatchTheRelease: every check happens before the
// swap, so a download that is truncated, corrupt, or simply not the version
// that was asked for leaves the working binary exactly where it was.
func TestInstallRefusesWhatDoesNotMatchTheRelease(t *testing.T) {
	requireExec(t)
	body := []byte("#!/bin/sh\necho \"dispat 1.1.0 (test)\"\n")
	good, _ := assetServer(t, body)

	for name, tc := range map[string]struct {
		mutate func(*Asset)
		want   string
		want2  string
	}{
		"a digest that does not match": {
			mutate: func(a *Asset) { a.Digest = "sha256:" + hex.EncodeToString(make([]byte, 32)) },
			want:   "hashes to",
		},
		"a size that does not match": {
			mutate: func(a *Asset) { a.Size = 99999 },
			want:   "the download is incomplete",
		},
		"a version that does not match": {
			mutate: func(a *Asset) {}, want: "different version",
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			exe := filepath.Join(dir, "dispat")
			fakeBinary(t, exe, "1.0.0")

			asset := good
			tc.mutate(&asset)
			want := "1.1.0"
			if name == "a version that does not match" {
				want = "2.0.0"
			}

			i := NewInstaller(clock.System{}, InstallerSettings{Exe: exe, Validator: NewVersionValidator(clock.System{}, VersionValidator{Want: want})})
			_, err := i.Install(context.Background(), asset)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)

			assert.Contains(t, string(read(t, exe)), "1.0.0", "the working binary is untouched")
			assert.NoFileExists(t, BackupPath(exe), "nothing was moved, so there is no backup")
			entries, err := os.ReadDir(dir)
			require.NoError(t, err)
			assert.Len(t, entries, 1, "the failed download is cleaned up: %v", names(entries))
		})
	}
}

// TestInstallRefusesABinaryThatDoesNotRun: a file can arrive intact and still
// be the wrong thing entirely. Finding that out after the swap means finding
// it out with no dispat left.
func TestInstallRefusesABinaryThatDoesNotRun(t *testing.T) {
	requireExec(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "dispat")
	fakeBinary(t, exe, "1.0.0")

	asset, _ := assetServer(t, []byte("\x00\x01not a program"))
	i := NewInstaller(clock.System{}, InstallerSettings{Exe: exe, Validator: NewVersionValidator(clock.System{}, VersionValidator{Want: "1.1.0"})})
	_, err := i.Install(context.Background(), asset)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not run")
	assert.Contains(t, string(read(t, exe)), "1.0.0")
}

// TestInstallRefusesBeforeDownloadingWhenItCannotWrite: /usr/local/bin
// belongs to root on most machines. The refusal has to come before fifteen
// megabytes cross the network, and it has to say what to do about it.
func TestInstallRefusesBeforeDownloadingWhenItCannotWrite(t *testing.T) {
	requireExec(t)
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "dispat")
	fakeBinary(t, exe, "1.0.0")
	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits++ }))
	defer srv.Close()

	i := NewInstaller(clock.System{}, InstallerSettings{Exe: exe, Validator: NewVersionValidator(clock.System{}, VersionValidator{Want: "1.1.0"})})
	_, err := i.Install(context.Background(), Asset{Name: "dispat", URL: srv.URL})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not writable")
	assert.Contains(t, err.Error(), "re-run with the rights")
	assert.Zero(t, hits, "the refusal costs no download")
}

// TestInstallReportsADownloadThatFails: a release whose asset URL answers
// with anything but 200 is an error naming the status, not a silent no-op.
func TestInstallReportsADownloadThatFails(t *testing.T) {
	requireExec(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "dispat")
	fakeBinary(t, exe, "1.0.0")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	i := NewInstaller(clock.System{}, InstallerSettings{Exe: exe, Validator: NewVersionValidator(clock.System{}, VersionValidator{Want: "1.1.0"})})
	_, err := i.Install(context.Background(), Asset{Name: "dispat-x", URL: srv.URL})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "404")
}

// TestInstallAcceptsAReleaseWithoutADigest: GitHub Enterprise versions before
// asset digests existed send none. That is a check that cannot be made, not a
// reason to refuse an update, and the size and the smoke test still stand.
func TestInstallAcceptsAReleaseWithoutADigest(t *testing.T) {
	requireExec(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "dispat")
	fakeBinary(t, exe, "1.0.0")

	asset, _ := assetServer(t, []byte("#!/bin/sh\necho \"dispat 1.1.0 (test)\"\n"))
	asset.Digest = ""
	i := NewInstaller(clock.System{}, InstallerSettings{Exe: exe, Validator: NewVersionValidator(clock.System{}, VersionValidator{Want: "1.1.0"})})
	_, err := i.Install(context.Background(), asset)
	require.NoError(t, err)
	assert.Contains(t, string(read(t, exe)), "1.1.0")
}

// TestReplaceRestoresTheBinaryWhenTheSecondRenameFails: between the two
// renames there is no binary at exe. If the second one cannot happen, the old
// one goes back rather than leaving nothing to run.
func TestReplaceRestoresTheBinaryWhenTheSecondRenameFails(t *testing.T) {
	requireExec(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "dispat")
	fakeBinary(t, exe, "1.0.0")

	// A file that is not there when the second rename comes: the shape of
	// every way that rename can fail, and the only one a test can stage
	// without root.
	_, err := Replace(clock.System{}, exe, filepath.Join(dir, "vanished"))
	require.Error(t, err)
	assert.FileExists(t, exe, "the binary is back where it was")
	assert.Contains(t, string(read(t, exe)), "1.0.0")
}

// A failed second update must leave both recoverable versions at their
// original paths. Deleting the prior backup before the swap loses it even
// though the current executable is successfully restored.
func TestReplacePreservesPreviousBackupWhenIncomingRenameFails(t *testing.T) {
	for _, currentExists := range []bool{true, false} {
		t.Run(fmt.Sprint("current=", currentExists), func(t *testing.T) {
			dir := t.TempDir()
			exe := filepath.Join(dir, "dispat.exe")
			backup := BackupPath(exe)
			if currentExists {
				require.NoError(t, os.WriteFile(exe, []byte("current bytes"), 0o755))
			}
			require.NoError(t, os.WriteFile(backup, []byte("prior backup bytes"), 0o755))

			_, err := Replace(clock.System{}, exe, filepath.Join(dir, "vanished.exe"))
			require.Error(t, err)
			if currentExists {
				assert.Equal(t, "current bytes", string(read(t, exe)))
			} else {
				assert.NoFileExists(t, exe)
			}
			assert.Equal(t, "prior backup bytes", string(read(t, backup)))
			entries, err := os.ReadDir(dir)
			require.NoError(t, err)
			want := 1
			if currentExists {
				want = 2
			}
			assert.Len(t, entries, want, "failed install left no parked copy: %v", names(entries))
		})
	}
}

// TestReplaceOverwritesAnOlderBackup: a second update keeps only the binary
// it replaced, while an absent current executable leaves the older backup
// untouched and available. Both cases use raw files so Windows tests the
// rename and retention behavior too.
func TestReplaceOverwritesAnOlderBackup(t *testing.T) {
	for _, tc := range []struct {
		name           string
		currentPresent bool
		wantBackup     string
	}{
		{name: "current present", currentPresent: true, wantBackup: "current 1.1.0"},
		{name: "current absent", wantBackup: "ancient"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			exe := filepath.Join(dir, "dispat.exe")
			if tc.currentPresent {
				require.NoError(t, os.WriteFile(exe, []byte("current 1.1.0"), 0o755))
			}
			wantPath := BackupPath(exe)
			require.NoError(t, os.WriteFile(wantPath, []byte("ancient"), 0o755))
			old := time.Now().Add(-48 * time.Hour)
			require.NoError(t, os.Chtimes(wantPath, old, old))
			incoming := filepath.Join(dir, "incoming.exe")
			require.NoError(t, os.WriteFile(incoming, []byte("incoming 1.2.0"), 0o755))

			backup, err := Replace(clock.System{}, exe, incoming)
			require.NoError(t, err)
			assert.Equal(t, wantPath, backup)
			assert.Equal(t, "incoming 1.2.0", string(read(t, exe)))
			assert.Equal(t, tc.wantBackup, string(read(t, backup)))
			info, err := os.Stat(backup)
			require.NoError(t, err)
			assert.WithinDuration(t, time.Now(), info.ModTime(), time.Minute, "the retained backup starts a new retention period")
			entries, err := os.ReadDir(dir)
			require.NoError(t, err)
			assert.Len(t, entries, 2, "only the installed binary and its backup remain: %v", names(entries))
		})
	}
}

// TestInstallerDefaultsToTheRunningBinary: an installer nobody configured
// replaces the binary that is running, through a client that will wait out a
// large download on a slow link.
func TestInstallerDefaultsToTheRunningBinary(t *testing.T) {
	var i Installer
	exe, err := i.exe()
	require.NoError(t, err)
	running, err := Executable()
	require.NoError(t, err)
	assert.Equal(t, running, exe)
	assert.Equal(t, downloadTimeout, i.client().Timeout)

	// The same default on the rollback side, which finds no backup beside
	// the test binary and says so rather than touching anything.
	_, _, err = Rollback(context.Background(), clock.System{}, "")
	assert.ErrorIs(t, err, ErrNoBackup)
}

// TestReplaceReportsAFirstRenameThatFails: before the first rename nothing
// has moved, so the failure is simply reported. It is the case where there is
// nothing to undo, and the message has to name what it could not move.
func TestReplaceReportsAFirstRenameThatFails(t *testing.T) {
	requireExec(t)
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "dispat")
	incoming := filepath.Join(dir, "incoming")
	fakeBinary(t, exe, "1.0.0")
	fakeBinary(t, incoming, "1.1.0")
	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	_, err := Replace(clock.System{}, exe, incoming)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "moving "+exe+" aside")
	assert.FileExists(t, incoming, "and the file that would have replaced it is still there")
	assert.Contains(t, string(read(t, exe)), "1.0.0", "the binary it could not move is untouched")
}

// TestReplaceInstallsWhereNothingWasBefore: a path nothing occupies yet is a
// first install rather than a replacement. There is nothing to step aside, so
// the single rename is the whole of it and no backup is reported: `dispat
// install` puts a tool somewhere for the first time through exactly this.
func TestReplaceInstallsWhereNothingWasBefore(t *testing.T) {
	requireExec(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "tool")
	incoming := filepath.Join(dir, "incoming")
	fakeBinary(t, incoming, "1.1.0")

	backup, err := Replace(clock.System{}, exe, incoming)
	require.NoError(t, err)
	assert.Empty(t, backup, "there was nothing to keep")
	assert.Contains(t, string(read(t, exe)), "1.1.0")
	assert.NoFileExists(t, BackupPath(exe), "and none was invented")

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1, "nothing is left beside it: %v", names(entries))
}

// TestRestoreRotatesWithoutRunningAnything: the rotation the two restores
// share. It asks nothing of either file, which is what lets `dispat install`
// use it for a tool that answers no --version at all, and it rotates rather
// than moves, so a second call returns.
func TestRestoreRotatesWithoutRunningAnything(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "tool")
	require.NoError(t, os.WriteFile(exe, []byte("current"), 0o755))
	require.NoError(t, os.WriteFile(BackupPath(exe), []byte("previous"), 0o755))

	require.NoError(t, Restore(clock.System{}, exe))
	assert.Equal(t, "previous", string(read(t, exe)))
	assert.Equal(t, "current", string(read(t, BackupPath(exe))))

	require.NoError(t, Restore(clock.System{}, exe))
	assert.Equal(t, "current", string(read(t, exe)), "a second restore returns")
	assert.Equal(t, "previous", string(read(t, BackupPath(exe))))

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 2, "nothing is parked and forgotten between the renames: %v", names(entries))

	// The backup's clock starts at the rotation, so the week PruneBackup
	// counts is the week since it became one.
	info, err := os.Stat(BackupPath(exe))
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now(), info.ModTime(), time.Minute)

	assert.ErrorIs(t, Restore(clock.System{}, filepath.Join(dir, "absent")), ErrNoBackup)
}

// TestRestoreReportsTheOneLegItCanLose: the rotation is three renames, and the
// last of them only decides whether the restore is itself reversible. A
// failure there is named rather than described, because both callers have to
// tell "it did not happen" from "it happened and cannot be undone again", and
// deciding that by reading a message is how the distinction goes missing the
// day the message is reworded.
func TestRestoreReportsTheOneLegItCanLose(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("the scenario needs a directory the running user cannot write")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "tool")
	require.NoError(t, os.WriteFile(exe, []byte("current"), 0o755))
	require.NoError(t, os.WriteFile(BackupPath(exe), []byte("previous"), 0o755))
	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	err := Restore(clock.System{}, exe)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrNotWritable, "nothing moved, so nothing was restored")
	assert.Equal(t, "current", string(read(t, exe)))
}

// TestReplaceReportsAnUnremovableBackup: a path that cannot be a backup stops
// the swap before anything moves, including on Windows where a rename cannot
// replace an occupied destination.
func TestReplaceReportsAnUnremovableBackup(t *testing.T) {
	requireExec(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "dispat")
	fakeBinary(t, exe, "1.0.0")
	// A non-empty directory where the backup belongs is not a binary to park.
	require.NoError(t, os.Mkdir(BackupPath(exe), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(BackupPath(exe), "x"), nil, 0o644))

	_, err := Replace(clock.System{}, exe, filepath.Join(dir, "incoming"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), BackupPath(exe)+" is a folder where the previous binary is kept; "+
		"move or remove it, then re-run", "the message names what is in the way and the remedy")
	assert.FileExists(t, exe, "the working binary never moved")
	assert.DirExists(t, BackupPath(exe), "and what stood in the way is still there")
}

// TestInstallRefusesABlockedBackupBeforeDownloading: a replacement has to
// keep the outgoing binary where the backup belongs, so anything but a file
// standing there is refused before the first request, with the remedy, rather
// than after fifteen megabytes and a smoke test.
func TestInstallRefusesABlockedBackupBeforeDownloading(t *testing.T) {
	requireExec(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "dispat")
	fakeBinary(t, exe, "1.0.0")
	require.NoError(t, os.Mkdir(BackupPath(exe), 0o755))

	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits++ }))
	defer srv.Close()

	i := NewInstaller(clock.System{}, InstallerSettings{Exe: exe, Validator: NewVersionValidator(clock.System{}, VersionValidator{Want: "1.1.0"})})
	_, err := i.Install(context.Background(), Asset{Name: "dispat", URL: srv.URL})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "selfupdate: "+BackupPath(exe)+" is a folder")
	assert.Contains(t, err.Error(), "move or remove it, then re-run")
	assert.Zero(t, hits, "the refusal costs no download")
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 2, "nothing was staged beside the binary: %v", names(entries))

	// The same folder beside a path nothing occupies yet stops nothing: a
	// first install keeps no backup, so it never writes there.
	assert.NoError(t, CheckBackupSlot(filepath.Join(dir, "absent")))
}

// TestReplaceIgnoresABlockedBackupOnAFirstInstall: a first install is one
// rename onto a free path and writes nothing where a backup would go, so what
// stands there is neither refused nor reported as a rollback copy.
func TestReplaceIgnoresABlockedBackupOnAFirstInstall(t *testing.T) {
	requireExec(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "tool")
	require.NoError(t, os.Mkdir(BackupPath(exe), 0o755))
	incoming := filepath.Join(dir, "incoming")
	fakeBinary(t, incoming, "1.1.0")

	backup, err := Replace(clock.System{}, exe, incoming)
	require.NoError(t, err)
	assert.Empty(t, backup, "a folder is no rollback copy")
	assert.Contains(t, string(read(t, exe)), "1.1.0")
	assert.DirExists(t, BackupPath(exe), "and it is left as it was")
}

// TestRestoreRefusesABackupThatIsNotAFile: a restore renames the backup into
// the tool's place, so a folder standing where the backup belongs would end up
// on PATH. It is refused with the remedy, and nothing moves.
func TestRestoreRefusesABackupThatIsNotAFile(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "tool")
	require.NoError(t, os.WriteFile(exe, []byte("current"), 0o755))
	require.NoError(t, os.Mkdir(BackupPath(exe), 0o755))

	err := Restore(clock.System{}, exe)
	require.Error(t, err)
	assert.NotErrorIs(t, err, ErrNoBackup, "something is there, and it is named")
	assert.Contains(t, err.Error(), BackupPath(exe)+" is a folder where the previous binary is kept; "+
		"move or remove it, then re-run")
	assert.Equal(t, "current", string(read(t, exe)), "the tool never moved")
	assert.DirExists(t, BackupPath(exe))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 2, "nothing was parked: %v", names(entries))

	// The version a rollback checks first is refused the same way, rather
	// than by trying to run a folder.
	_, err = BackupVersion(context.Background(), clock.System{}, exe)
	assert.ErrorContains(t, err, "move or remove it, then re-run")
}

// TestRestoreFollowsALinkToAFile: an install that replaced a link on PATH
// keeps that link as its backup, so a restore puts the link back, while a link
// to anything but a file is refused like the thing it points at.
func TestRestoreFollowsALinkToAFile(t *testing.T) {
	requireExec(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "tool")
	require.NoError(t, os.WriteFile(exe, []byte("current"), 0o755))
	real := filepath.Join(dir, "real-tool")
	require.NoError(t, os.WriteFile(real, []byte("previous"), 0o755))
	require.NoError(t, os.Symlink(real, BackupPath(exe)))

	require.NoError(t, Restore(clock.System{}, exe))
	assert.Equal(t, "previous", string(read(t, exe)))
	assert.Equal(t, "current", string(read(t, BackupPath(exe))))

	folder := filepath.Join(dir, "folder")
	require.NoError(t, os.Mkdir(folder, 0o755))
	require.NoError(t, os.Remove(BackupPath(exe)))
	require.NoError(t, os.Symlink(folder, BackupPath(exe)))
	assert.ErrorContains(t, Restore(clock.System{}, exe), "is a link to something that is not a file")
}

// TestRollbackRefusesWhenItCannotWrite: the rotate needs somewhere to park the
// outgoing binary, so a directory that cannot be written to is refused before
// anything is renamed.
func TestRollbackRefusesWhenItCannotWrite(t *testing.T) {
	requireExec(t)
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "dispat")
	fakeBinary(t, exe, "1.1.0")
	fakeBinary(t, BackupPath(exe), "1.0.0")
	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	_, _, err := Rollback(context.Background(), clock.System{}, exe)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not writable")
}

// TestInstallerKeepsTheClientItWasGiven: the command hands its own client down
// so a test, or a proxy configuration, reaches the download too.
func TestInstallerKeepsTheClientItWasGiven(t *testing.T) {
	client := &http.Client{Timeout: time.Second}
	i := NewInstaller(clock.System{}, InstallerSettings{Client: client})
	assert.Same(t, client, i.client())
}

// TestAtReportsAnAnswerItCannotRead: an endpoint that is reachable and
// returns something other than a release is an error, not an absent version.
func TestAtReportsAnAnswerItCannotRead(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "<html>this is not the api</html>")
	}))
	defer srv.Close()

	s := &Source{scheduler: clock.System{}, APIURL: srv.URL, Owner: "o", Repo: "r"}
	_, err := s.At(context.Background(), "1.0.0")
	require.Error(t, err)
	assert.NotErrorIs(t, err, ErrNoRelease)
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return data
}

func names(entries []os.DirEntry) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

// TestInstallWithATokenDownloadsFromTheAPIEndpoint: a token moves the
// download to the asset's API endpoint with the octet-stream Accept, which is
// the address that answers for a repository the public URL will not serve,
// and the public URL is left alone.
func TestInstallWithATokenDownloadsFromTheAPIEndpoint(t *testing.T) {
	requireExec(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "dispat")
	fakeBinary(t, exe, "1.0.0")

	newBinary := []byte("#!/bin/sh\necho \"dispat 1.1.0 (test)\"\n")
	publicHits := 0
	public := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) { publicHits++ }))
	t.Cleanup(public.Close)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, "Bearer sesame", req.Header.Get("Authorization"))
		assert.Equal(t, "application/octet-stream", req.Header.Get("Accept"))
		w.Header().Set("Content-Length", fmt.Sprint(len(newBinary)))
		_, _ = w.Write(newBinary)
	}))
	t.Cleanup(api.Close)
	sum := sha256.Sum256(newBinary)
	a := Asset{
		Name: AssetName(runtime.GOOS, runtime.GOARCH), URL: public.URL + "/dl", APIURL: api.URL + "/assets/1",
		Size: int64(len(newBinary)), Digest: "sha256:" + hex.EncodeToString(sum[:]),
	}

	i := NewInstaller(clock.System{}, InstallerSettings{Exe: exe, Token: "sesame", Validator: NewVersionValidator(clock.System{}, VersionValidator{Want: "1.1.0"})})
	_, err := i.Install(context.Background(), a)
	require.NoError(t, err)
	assert.Zero(t, publicHits, "a token means the public URL is never asked")
}

// TestInstallWithoutATokenIgnoresTheAPIEndpoint: no token, no change. The
// public URL serves the bytes exactly as before, unauthenticated, even when
// the listing reported an API endpoint.
func TestInstallWithoutATokenIgnoresTheAPIEndpoint(t *testing.T) {
	requireExec(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "dispat")
	fakeBinary(t, exe, "1.0.0")

	newBinary := []byte("#!/bin/sh\necho \"dispat 1.1.0 (test)\"\n")
	a, _ := assetServer(t, newBinary)
	a.APIURL = "http://127.0.0.1:1/never-asked"

	i := NewInstaller(clock.System{}, InstallerSettings{Exe: exe, Validator: NewVersionValidator(clock.System{}, VersionValidator{Want: "1.1.0"})})
	_, err := i.Install(context.Background(), a)
	require.NoError(t, err)
}

// TestInstallWithATokenAndNoAPIEndpointUsesThePublicURL: an older GitHub
// Enterprise listing carries no per-asset "url", so there is no endpoint to
// authenticate against. The download then goes to the public URL exactly as
// it always did, and it carries no credentials: assetServer refuses an
// Authorization header, which is what proves the token stayed behind.
func TestInstallWithATokenAndNoAPIEndpointUsesThePublicURL(t *testing.T) {
	requireExec(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "dispat")
	fakeBinary(t, exe, "1.0.0")

	newBinary := []byte("#!/bin/sh\necho \"dispat 1.1.0 (test)\"\n")
	a, _ := assetServer(t, newBinary)
	require.Empty(t, a.APIURL, "the fixture stands in for a listing that named no endpoint")

	i := NewInstaller(clock.System{}, InstallerSettings{Exe: exe, Token: "sesame", Validator: NewVersionValidator(clock.System{}, VersionValidator{Want: "1.1.0"})})
	_, err := i.Install(context.Background(), a)
	require.NoError(t, err)
}

// TestInstallDropsTheTokenOnARedirectToAnotherHost: the API endpoint answers
// with a redirect to object storage, and the credential must not travel with
// it. Go decides that on the hostname alone, so the two servers here answer
// under names of their own rather than both being loopback; without that the
// header would be forwarded and the test would prove nothing. The bytes still
// arrive and are still verified.
func TestInstallDropsTheTokenOnARedirectToAnotherHost(t *testing.T) {
	requireExec(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "dispat")
	fakeBinary(t, exe, "1.0.0")

	newBinary := []byte("#!/bin/sh\necho \"dispat 1.1.0 (test)\"\n")
	storageSeen := 0
	storageAuth := "not asked"
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		storageSeen++
		storageAuth = req.Header.Get("Authorization")
		w.Header().Set("Content-Length", fmt.Sprint(len(newBinary)))
		_, _ = w.Write(newBinary)
	}))
	t.Cleanup(storage.Close)
	storageURL := atHost(t, storage.URL, "storage.test") + "/objects/1"

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		assert.Equal(t, "Bearer sesame", req.Header.Get("Authorization"),
			"the endpoint that issues the redirect is the one the token is for")
		http.Redirect(w, req, storageURL, http.StatusFound)
	}))
	t.Cleanup(api.Close)

	sum := sha256.Sum256(newBinary)
	a := Asset{
		Name: AssetName(runtime.GOOS, runtime.GOARCH), URL: "http://public.test/never-asked",
		APIURL: atHost(t, api.URL, "api.test") + "/assets/1",
		Size:   int64(len(newBinary)), Digest: "sha256:" + hex.EncodeToString(sum[:]),
	}

	i := NewInstaller(clock.System{}, InstallerSettings{Exe: exe, Token: "sesame", Client: loopbackClient(),
		Validator: NewVersionValidator(clock.System{}, VersionValidator{Want: "1.1.0"})})
	_, err := i.Install(context.Background(), a)
	require.NoError(t, err)
	assert.Equal(t, 1, storageSeen, "the redirect was followed")
	assert.Empty(t, storageAuth, "object storage is another host and never sees the credential")
}

// TestInstallReportsWhatTheAPIEndpointAnswered: a token that the repository
// does not accept, or an asset that is no longer there, comes back as a status
// rather than as a checksum complaint about an error page.
func TestInstallReportsWhatTheAPIEndpointAnswered(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "dispat")
	fakeBinary(t, exe, "1.0.0")

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"message":"Not Found"}`)
	}))
	t.Cleanup(api.Close)
	a := Asset{Name: AssetName(runtime.GOOS, runtime.GOARCH), URL: "http://public.test/never-asked", APIURL: api.URL + "/assets/1"}

	i := NewInstaller(clock.System{}, InstallerSettings{Exe: exe, Token: "sesame"})
	_, err := i.Install(context.Background(), a)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "404", "the refusal names the status the endpoint gave")
	assert.Contains(t, err.Error(), a.Name)
	entries, readErr := os.ReadDir(dir)
	require.NoError(t, readErr)
	assert.Equal(t, []string{"dispat"}, names(entries), "the staged download is removed")
}

// atHost rewrites a test server's URL to answer under a name of its own,
// keeping the port. Two httptest servers are both 127.0.0.1, and Go compares
// hostnames when it decides whether a redirect may carry the Authorization
// header, so a cross-host redirect cannot be expressed any other way.
func atHost(t *testing.T, server, host string) string {
	t.Helper()
	u, err := url.Parse(server)
	require.NoError(t, err)
	u.Host = net.JoinHostPort(host, u.Port())
	return u.String()
}

// loopbackClient resolves every hostname to the loopback interface, which is
// what makes the names atHost invents reachable.
func loopbackClient() *http.Client {
	var d net.Dialer
	return &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			_, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			return d.DialContext(ctx, network, net.JoinHostPort("127.0.0.1", port))
		},
	}}
}

// TestInstallFallsBackToThePublicURLWhenTheEndpointRefuses: a token that reads
// the listing and not the assets is a real shape, and before the asset
// endpoint existed that install simply worked. The endpoint is tried first and
// the public URL once after it, so the credential still buys a private
// repository and nobody loses an install they used to have.
func TestInstallFallsBackToThePublicURLWhenTheEndpointRefuses(t *testing.T) {
	requireExec(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "dispat")
	fakeBinary(t, exe, "1.0.0")

	newBinary := []byte("#!/bin/sh\necho \"dispat 1.1.0 (test)\"\n")
	apiHits := 0
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		apiHits++
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"message":"Resource not accessible by personal access token"}`)
	}))
	t.Cleanup(api.Close)
	a, _ := assetServer(t, newBinary)
	a.APIURL = api.URL + "/assets/1"

	i := NewInstaller(clock.System{}, InstallerSettings{Exe: exe, Token: "sesame", Validator: NewVersionValidator(clock.System{}, VersionValidator{Want: "1.1.0"})})
	_, err := i.Install(context.Background(), a)
	require.NoError(t, err, "the public URL served what the endpoint would not")
	assert.Equal(t, 1, apiHits, "and the endpoint was asked first, exactly once")
}

// TestInstallReportsBothAddressesWhenNeitherServes: the fallback must not bury
// the answer that matters. A private repository whose token is wrong fails on
// both, and the status the endpoint gave is what a reader has to act on, so it
// leads the refusal rather than being replaced by whatever the public URL said
// about a repository it cannot see.
func TestInstallReportsBothAddressesWhenNeitherServes(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "dispat")
	fakeBinary(t, exe, "1.0.0")

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(api.Close)
	public := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(public.Close)
	a := Asset{Name: AssetName(runtime.GOOS, runtime.GOARCH), URL: public.URL + "/dl", APIURL: api.URL + "/assets/1"}

	i := NewInstaller(clock.System{}, InstallerSettings{Exe: exe, Token: "sesame"})
	_, err := i.Install(context.Background(), a)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "401", "the endpoint's status is what the reader has to act on")
	assert.Contains(t, err.Error(), "404", "and the second attempt is named too")
	entries, readErr := os.ReadDir(dir)
	require.NoError(t, readErr)
	assert.Equal(t, []string{"dispat"}, names(entries), "the staged download is removed")
}

// TestInstallDoesNotFallBackOnAVerifiedFailure: a second address makes a bad
// status worth retrying and makes nothing else worth retrying. Bytes that do
// not match what the release published are the same bytes wherever they came
// from, and asking the public URL for them would only hide which address the
// tampering was on.
func TestInstallDoesNotFallBackOnAVerifiedFailure(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "dispat")
	fakeBinary(t, exe, "1.0.0")

	publicHits := 0
	public := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) { publicHits++ }))
	t.Cleanup(public.Close)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "not the release")
	}))
	t.Cleanup(api.Close)
	a := Asset{
		Name: AssetName(runtime.GOOS, runtime.GOARCH), URL: public.URL + "/dl", APIURL: api.URL + "/assets/1",
		Size: 4096, Digest: "sha256:" + strings.Repeat("0", 64),
	}

	i := NewInstaller(clock.System{}, InstallerSettings{Exe: exe, Token: "sesame"})
	_, err := i.Install(context.Background(), a)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "the download is incomplete")
	assert.Zero(t, publicHits, "a 200 that did not verify is not a reason to ask somewhere else")
}
