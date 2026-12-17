// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCaptureBesideARunningRestorationReadsItsFolderAsFound: while pkg's
// folder is restored, a capture reads it as the restoration found it, so it
// never sees the folder half restored; once the restoration ended, what it
// left is captured once, after the transition pkg's publication command
// left, and later captures read the folder again.
func TestCaptureBesideARunningRestorationReadsItsFolderAsFound(t *testing.T) {
	coordinator, fixture := newPublicationCommandCoordinator(t)
	edited := filepath.Join(publicationCommandTestFolder, "main.txt")
	fixture.write(t, edited, "edited\n")
	checked, err := coordinator.CaptureCurrentPreparedSnapshot(t.Context(), "pkg", "")
	require.NoError(t, err)
	command := PublicationCommand{Package: "pkg", Folder: publicationCommandTestFolder, Checked: checked}
	coordinator.MarkPublicationCommandStarted(command)
	require.NoError(t, coordinator.CapturePublicationCommandOutput(t.Context(), command))
	restoration := FolderRestoration{Package: "pkg", Folder: publicationCommandTestFolder}

	require.NoError(t, coordinator.MarkFolderRestorationStarted(t.Context(), restoration))
	fixture.write(t, edited, "main\n")
	during, err := coordinator.CaptureCurrentPreparedSnapshot(t.Context(), "pkg", "")
	require.NoError(t, err)
	require.NoError(t, coordinator.CaptureFolderRestorationOutput(t.Context(), restoration))
	after, err := coordinator.CaptureCurrentPreparedSnapshot(t.Context(), "pkg", "")
	require.NoError(t, err)

	assert.Equal(t, "edited", fixture.listing(t, during)["pkg/main.txt"], "the folder is read as the restoration found it")
	transitions := coordinator.FolderTransitions("")
	require.Len(t, transitions, 2, "the command's transition is kept beside the restoration's")
	assert.Equal(t, FolderWriterPublicationCommand, transitions[0].Writer)
	restored := transitions[1]
	assert.Equal(t, FolderWriterRestoration, restored.Writer)
	assert.Equal(t, publicationCommandTestFolder, restored.Folder)
	assert.Equal(t, "edited", fixture.listing(t, restored.Before)["pkg/main.txt"])
	assert.Equal(t, "main", fixture.listing(t, restored.After)["pkg/main.txt"])
	assert.Equal(t, "main", fixture.listing(t, after)["pkg/main.txt"], "an ended restoration's folder is read again")
}

// TestRestorationWithoutASourceMarksNothing: a restoration whose repository
// cannot be captured reports it and leaves the folder to be read as it is,
// so a later check reads the restoration's writes as changes.
func TestRestorationWithoutASourceMarksNothing(t *testing.T) {
	coordinator, fixture := newPublicationCommandCoordinator(t)
	restoration := FolderRestoration{Package: "pkg", Repository: "another", Folder: publicationCommandTestFolder}

	require.Error(t, coordinator.MarkFolderRestorationStarted(t.Context(), restoration))
	fixture.write(t, filepath.Join(publicationCommandTestFolder, "main.txt"), "restored\n")
	during, err := coordinator.CaptureCurrentPreparedSnapshot(t.Context(), "pkg", "")
	require.NoError(t, err)
	require.NoError(t, coordinator.CaptureFolderRestorationOutput(t.Context(), restoration))

	assert.Equal(t, "restored", fixture.listing(t, during)["pkg/main.txt"])
	assert.Empty(t, coordinator.FolderTransitions("another"))
}
