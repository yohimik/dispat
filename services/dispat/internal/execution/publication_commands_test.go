// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const publicationCommandTestFolder = "pkg"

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

// TestCaptureBesideARunningPublicationReadsItsFolderAsChecked: while pkg's
// publication command runs, a capture reads pkg's folder as pkg's check
// accepted it, and everything outside it as it is; once the command ended,
// what it left is captured once and later captures read the folder again.
func TestCaptureBesideARunningPublicationReadsItsFolderAsChecked(t *testing.T) {
	coordinator, fixture := newPublicationCommandCoordinator(t)
	checked, err := coordinator.CaptureCurrentPreparedSnapshot(t.Context(), "pkg", "")
	require.NoError(t, err)
	command := PublicationCommand{Package: "pkg", Folder: publicationCommandTestFolder, Checked: checked}
	coordinator.MarkPublicationCommandStarted(command)
	fixture.write(t, filepath.Join(publicationCommandTestFolder, "publishing.tmp"), "transient\n")
	fixture.write(t, "elsewhere.txt", "outside\n")

	during, err := coordinator.CaptureCurrentPreparedSnapshot(t.Context(), "pkg", "")
	require.NoError(t, err)
	require.NoError(t, coordinator.CapturePublicationCommandOutput(t.Context(), command))
	after, err := coordinator.CaptureCurrentPreparedSnapshot(t.Context(), "pkg", "")
	require.NoError(t, err)

	assert.NotContains(t, fixture.listing(t, during), "pkg/publishing.tmp", "the running command's folder is read as checked")
	assert.Contains(t, fixture.listing(t, during), "elsewhere.txt", "a path outside it is read as it is")
	transitions := coordinator.FolderTransitions("")
	require.Len(t, transitions, 1)
	assert.Equal(t, checked, transitions[0].Before)
	assert.Equal(t, FolderWriterPublicationCommand, transitions[0].Writer)
	assert.Contains(t, fixture.listing(t, transitions[0].After), "pkg/publishing.tmp", "what the command left is captured")
	assert.Contains(t, fixture.listing(t, after), "pkg/publishing.tmp", "an ended command's folder is read again")
	assert.Empty(t, coordinator.FolderTransitions("another"), "transitions are per repository")
}

// TestPublicationWithoutACheckedCaptureMarksNothing: a command whose check
// accepted no capture has no state to read its folder as, so captures read
// it as it is and nothing is captured when it ends.
func TestPublicationWithoutACheckedCaptureMarksNothing(t *testing.T) {
	coordinator, fixture := newPublicationCommandCoordinator(t)
	command := PublicationCommand{Package: "pkg", Folder: publicationCommandTestFolder}
	coordinator.MarkPublicationCommandStarted(command)
	fixture.write(t, filepath.Join(publicationCommandTestFolder, "publishing.tmp"), "transient\n")

	during, err := coordinator.CaptureCurrentPreparedSnapshot(t.Context(), "pkg", "")
	require.NoError(t, err)
	require.NoError(t, coordinator.CapturePublicationCommandOutput(t.Context(), command))

	assert.Contains(t, fixture.listing(t, during), "pkg/publishing.tmp")
	assert.Empty(t, coordinator.FolderTransitions(""))
}

// BenchmarkPublicationCommandCaptures runs a publication command's start and
// end around a write into its folder. captures/publication counts the extra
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
	b.ReportMetric(float64(coordinator.folderWriters.capturedTransitions())/float64(publications), "captures/publication")
	b.ReportMetric(float64(gitx.GitInvocations()-before)/float64(publications), "git-invocations/publication")
}
