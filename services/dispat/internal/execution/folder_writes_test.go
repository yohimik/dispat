// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	publicationCommandTestFolder = "pkg"
	// publicationStartWaitLimit is how long a start that must not wait may
	// take before the test gives up on it.
	publicationStartWaitLimit = 5 * time.Second
	// publicationStartHeldPause is how long a start that must wait is given
	// to show it does not.
	publicationStartHeldPause = 100 * time.Millisecond
)

// newPublicationCommandCoordinator is a coordinator over fixture whose one
// package publishes from the folder pkg.
func newPublicationCommandCoordinator(t testing.TB) (*Coordinator, *snapshotFixture) {
	t.Helper()
	fixture := newSnapshotFixture(t)
	require.NoError(t, os.MkdirAll(filepath.Join(fixture.dir, publicationCommandTestFolder), 0o755))
	fixture.write(t, filepath.Join(publicationCommandTestFolder, "main.txt"), "main\n")
	fixture.run(t, "add", "-A")
	fixture.run(t, "commit", "-q", "-m", "package")
	fixture.head = fixture.run(t, "rev-parse", "HEAD")[:40]
	coordinator := &Coordinator{Log: zerolog.Nop(), snapshots: newSnapshots()}
	coordinator.dispatch = Dispatch{
		Sources:        func(string) []Source { return []Source{fixture.source()} },
		OpenRepository: func(string) *gitx.LocalGitx { return fixture.git },
	}
	return coordinator, fixture
}

// TestPublicationWindowRecordsWhatItsCommandLeft: a publication command's
// window opens at the capture its check accepted; a capture while it runs
// keeps its folder as that capture holds it and reads everything else as it
// is; and once it has ended the window holds what it left, each event ordered
// on the run's clock after the check.
func TestPublicationWindowRecordsWhatItsCommandLeft(t *testing.T) {
	coordinator, fixture := newPublicationCommandCoordinator(t)
	checked, err := coordinator.CaptureCurrentPreparedSnapshot(t.Context(), "pkg", "")
	require.NoError(t, err)
	command := PublicationCommand{Package: "pkg", Folder: publicationCommandTestFolder, Checked: checked}
	coordinator.MarkPublicationCommandStarted(command)
	fixture.write(t, filepath.Join(publicationCommandTestFolder, "publishing.tmp"), "transient\n")
	fixture.write(t, "elsewhere.txt", "outside\n")

	during, err := coordinator.CaptureCurrentPreparedSnapshot(t.Context(), "pkg", "")
	require.NoError(t, err)
	running := coordinator.FolderWriteHistory("")
	require.NoError(t, coordinator.CapturePublicationCommandOutput(t.Context(), command))

	assert.NotContains(t, fixture.listing(t, during), "pkg/publishing.tmp",
		"a running command's folder is kept as its check read it, so its churn cannot fail a capture")
	assert.Contains(t, fixture.listing(t, during), "elsewhere.txt", "a path outside it is read as it is")
	require.Len(t, running.Windows, 1)
	assert.Zero(t, running.Windows[0].Ended, "the window is open while the command runs")
	windows := coordinator.FolderWriteHistory("").Windows
	require.Len(t, windows, 1)
	window := windows[0]
	assert.Equal(t, checked, window.Checked)
	assert.Contains(t, fixture.listing(t, window.Left), "pkg/publishing.tmp", "what the command left is captured")
	assert.Equal(t, coordinator.CaptureSequence(checked), window.CheckedAt)
	assert.Less(t, window.CheckedAt, window.Started)
	assert.Less(t, window.Started, coordinator.CaptureSequence(during))
	assert.Less(t, coordinator.CaptureSequence(during), window.Ended)
	assert.Empty(t, coordinator.FolderWriteHistory("another").Windows, "windows are per repository")
}

// markPublicationCommandStartedAsync starts command's window on its own
// goroutine and answers a channel closed once the window is open.
func markPublicationCommandStartedAsync(coordinator *Coordinator, command PublicationCommand) <-chan struct{} {
	started := make(chan struct{})
	go func() {
		defer close(started)
		coordinator.MarkPublicationCommandStarted(command)
	}()
	return started
}

// TestPublicationCommandStartsBetweenCapturesAndBesideFrames: a command's
// window opens while frames that write hold the snapshot guard, for it waits
// for no frame, but never while a capture that has read which commands run is
// still hashing the tree, so a folder that capture walked was not yet the
// command's.
func TestPublicationCommandStartsBetweenCapturesAndBesideFrames(t *testing.T) {
	coordinator, _ := newPublicationCommandCoordinator(t)
	checked, err := coordinator.CaptureCurrentPreparedSnapshot(t.Context(), "pkg", "")
	require.NoError(t, err)
	command := PublicationCommand{Package: "pkg", Folder: publicationCommandTestFolder, Checked: checked}

	coordinator.guard.RLock()
	select {
	case <-markPublicationCommandStartedAsync(coordinator, command):
	case <-time.After(publicationStartWaitLimit):
		t.Fatal("a command's start waited for a frame holding the snapshot guard")
	}
	coordinator.guard.RUnlock()
	require.NoError(t, coordinator.CapturePublicationCommandOutput(t.Context(), command))

	kept, release := coordinator.folderWrites.holdRunningKeeps("", folderWriteNoExceptedPackage)
	assert.Empty(t, kept, "no command runs")
	started := markPublicationCommandStartedAsync(coordinator, command)
	select {
	case <-started:
		t.Fatal("a command started during a capture that read no command running")
	case <-time.After(publicationStartHeldPause):
	}
	release()
	select {
	case <-started:
	case <-time.After(publicationStartWaitLimit):
		t.Fatal("a command did not start once the capture had ended")
	}
	_, isRunning := coordinator.folderWrites.runningWindow("pkg")
	assert.True(t, isRunning)
}

// TestPublicationWindowWhoseEndIsNotCapturedTakesNothing: where the capture
// at a command's end fails, the window still closes, with nothing left, so
// later checks take no path of its folder for the command's, and later
// captures read that folder as it is.
func TestPublicationWindowWhoseEndIsNotCapturedTakesNothing(t *testing.T) {
	coordinator, fixture := newPublicationCommandCoordinator(t)
	checked, err := coordinator.CaptureCurrentPreparedSnapshot(t.Context(), "pkg", "")
	require.NoError(t, err)
	command := PublicationCommand{Package: "pkg", Folder: publicationCommandTestFolder, Checked: checked}
	coordinator.MarkPublicationCommandStarted(command)
	fixture.write(t, filepath.Join(publicationCommandTestFolder, "published.txt"), "left\n")
	ended, cancel := context.WithCancel(t.Context())
	cancel()

	require.Error(t, coordinator.CapturePublicationCommandOutput(ended, command))
	after, err := coordinator.CaptureCurrentPreparedSnapshot(t.Context(), "pkg", "")
	require.NoError(t, err)

	windows := coordinator.FolderWriteHistory("").Windows
	require.Len(t, windows, 1)
	assert.NotZero(t, windows[0].Ended, "the window is closed")
	assert.Empty(t, windows[0].Left)
	assert.True(t, windows[0].IsEndUncaptured())
	assert.Contains(t, fixture.listing(t, after), "pkg/published.txt", "the folder is no longer kept")
	assert.False(t, PublicationWindow{Ended: windows[0].Ended, Left: checked}.IsEndUncaptured())
	assert.False(t, PublicationWindow{}.IsEndUncaptured(), "a running command has not ended")
}

// TestPublicationWithoutACheckedCaptureMarksNothing: a command whose check
// accepted no capture opens no window, so its writes are read as anybody's
// and nothing is captured when it ends.
func TestPublicationWithoutACheckedCaptureMarksNothing(t *testing.T) {
	coordinator, fixture := newPublicationCommandCoordinator(t)
	command := PublicationCommand{Package: "pkg", Folder: publicationCommandTestFolder}
	coordinator.MarkPublicationCommandStarted(command)
	fixture.write(t, filepath.Join(publicationCommandTestFolder, "publishing.tmp"), "transient\n")

	require.NoError(t, coordinator.CapturePublicationCommandOutput(t.Context(), command))

	assert.Empty(t, coordinator.FolderWriteHistory("").Windows)
}

// TestFolderRegistrationsKeepTheirOrderAndContents: a registration takes
// paths while it is open and none once it has ended; its opening, the marked
// write of a path and its end are ordered on the run's clock with the
// captures taken meanwhile, and a path never marked is written by its end.
func TestFolderRegistrationsKeepTheirOrderAndContents(t *testing.T) {
	coordinator, _ := newPublicationCommandCoordinator(t)
	request := FolderRegistrationRequest{Package: "pkg", Folder: publicationCommandTestFolder,
		Writer: FolderWriterRestoration}
	restored := map[string]FolderContent{"pkg/main.txt": {Mode: "100644", Object: "abc"}, "pkg/stray.txt": {}}

	first := coordinator.OpenFolderRegistration(request)
	require.NoError(t, coordinator.RegisterFolderContents(first, restored))
	coordinator.MarkFolderContentWritten(first, "pkg/main.txt")
	coordinator.MarkFolderContentWritten(first, "pkg/unregistered.txt")
	captured, err := coordinator.CaptureCurrentPreparedSnapshot(t.Context(), "pkg", "")
	require.NoError(t, err)
	coordinator.CloseFolderRegistration(first)
	second := coordinator.OpenFolderRegistration(FolderRegistrationRequest{Package: "pkg",
		Folder: publicationCommandTestFolder, Writer: FormatPreparationFrameWriter("version")})
	coordinator.CloseFolderRegistration(second)

	require.ErrorIs(t, coordinator.RegisterFolderContents(first, map[string]FolderContent{"pkg/late.txt": {}}),
		ErrFolderRegistrationClosed, "an ended registration takes nothing")
	registrations := coordinator.FolderWriteHistory("").Registrations
	require.Len(t, registrations, 2)
	assert.Equal(t, restored, registrations[0].Contents)
	assert.True(t, registrations[0].Contents["pkg/stray.txt"].IsAbsent(), "a removed file is registered as absent")
	at := coordinator.CaptureSequence(captured)
	assert.Less(t, registrations[0].Opened, at)
	assert.Less(t, registrations[0].Opened, registrations[0].Written["pkg/main.txt"])
	assert.Less(t, registrations[0].Written["pkg/main.txt"], at, "a write is marked when it is done")
	assert.Equal(t, registrations[0].Closed, registrations[0].Written["pkg/stray.txt"],
		"a path never marked is written by the end")
	assert.NotContains(t, registrations[0].Written, "pkg/unregistered.txt", "only a registered path is marked")
	assert.Less(t, at, registrations[0].Closed)
	assert.Less(t, registrations[0].Closed, registrations[1].Opened)
	assert.Less(t, registrations[1].Opened, registrations[1].Closed)
	assert.Equal(t, FolderWriter("version frame"), registrations[1].Writer)
}

// BenchmarkPublicationCommandCaptures runs a publication command's start and
// end around a write into its folder. captures/publication counts the
// repository captures the run takes per publication command to know what the
// command left; git-invocations/publication counts the processes they start.
func BenchmarkPublicationCommandCaptures(b *testing.B) {
	coordinator, fixture := newPublicationCommandCoordinator(b)
	checked, err := coordinator.CaptureCurrentPreparedSnapshot(context.Background(), "pkg", "")
	require.NoError(b, err)
	command := PublicationCommand{Package: "pkg", Folder: publicationCommandTestFolder, Checked: checked}
	before := gitx.GitInvocations()
	publications := 0
	for b.Loop() {
		coordinator.MarkPublicationCommandStarted(command)
		fixture.write(b, filepath.Join(publicationCommandTestFolder, "published.txt"), "left\n")
		require.NoError(b, coordinator.CapturePublicationCommandOutput(context.Background(), command))
		publications++
	}
	b.ReportMetric(float64(len(coordinator.FolderWriteHistory("").Windows))/float64(publications), "captures/publication")
	b.ReportMetric(float64(gitx.GitInvocations()-before)/float64(publications), "git-invocations/publication")
}

// TestRestoredRegistrationMarksItsUnmarkedPathsWritten: once a restoration's
// checkout has run, every path it registered that no write was marked for
// is marked written then, before the captures that follow and before its
// end; a path marked already keeps its mark, and a registration that has
// ended takes no mark.
func TestRestoredRegistrationMarksItsUnmarkedPathsWritten(t *testing.T) {
	coordinator, _ := newPublicationCommandCoordinator(t)
	id := coordinator.OpenFolderRegistration(FolderRegistrationRequest{Package: "pkg",
		Folder: publicationCommandTestFolder, Writer: FolderWriterRestoration})
	require.NoError(t, coordinator.RegisterFolderContents(id, map[string]FolderContent{
		"pkg/main.txt": {Mode: "100644", Object: "abc"}, "pkg/stray.txt": {}}))
	coordinator.MarkFolderContentWritten(id, "pkg/main.txt")

	coordinator.MarkFolderRegistrationWritten(id)
	captured, err := coordinator.CaptureCurrentPreparedSnapshot(t.Context(), "pkg", "")
	require.NoError(t, err)
	coordinator.CloseFolderRegistration(id)
	coordinator.MarkFolderRegistrationWritten(id)

	registration := coordinator.FolderWriteHistory("").Registrations[0]
	at := coordinator.CaptureSequence(captured)
	assert.Less(t, registration.Written["pkg/main.txt"], registration.Written["pkg/stray.txt"],
		"a path marked already keeps its mark")
	assert.Less(t, registration.Written["pkg/stray.txt"], at, "marked once restored, before the next capture")
	assert.Less(t, at, registration.Closed)
}

// TestRegisteringAPathAgainClearsItsWrittenMark: a path registered again
// is to be written again, so the mark of its earlier write goes: until the
// new write is marked, the registration's end is its time, as for a path
// never marked, and a check does not take the earlier write's time for it.
func TestRegisteringAPathAgainClearsItsWrittenMark(t *testing.T) {
	var writes folderWrites
	id := writes.open(FolderRegistrationRequest{Package: "pkg", Folder: publicationCommandTestFolder}, 1)
	path := publicationCommandTestFolder + "/package.json"
	require.True(t, writes.register(id, map[string]FolderContent{path: {Object: "first"}}))
	writes.markWritten(id, path, 2)
	require.True(t, writes.register(id, map[string]FolderContent{path: {Object: "second"}}))

	registration, isClosed := writes.close(id, 5)

	require.True(t, isClosed)
	assert.Equal(t, uint64(5), registration.Written[path], "the second write was never marked")
	assert.Equal(t, FolderContent{Object: "second"}, registration.Contents[path])
}
