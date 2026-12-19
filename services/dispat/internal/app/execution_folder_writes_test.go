// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

const (
	folderWriteTestPath   = "packages/ui/package.json"
	folderWriteTestFolder = "packages/ui"
	folderWriteTestReadAt = uint64(10)
)

var (
	readContent       = execution.FolderContent{Mode: "100644", Object: "read"}
	registeredContent = execution.FolderContent{Mode: "100644", Object: "registered"}
	foreignContent    = execution.FolderContent{Mode: "100644", Object: "foreign"}
	checkedContent    = execution.FolderContent{Mode: "100644", Object: "checked"}
	leftContent       = execution.FolderContent{Mode: "100644", Object: "left"}
	commandContent    = execution.FolderContent{Mode: "100644", Object: "command"}
)

// registrationOf is one registered writer of folderWriteTestPath.
func registrationOf(content execution.FolderContent, opened, closed uint64) execution.FolderRegistration {
	return execution.FolderRegistration{Folder: folderWriteTestFolder, Writer: execution.FolderWriterRestoration,
		Contents: map[string]execution.FolderContent{folderWriteTestPath: content},
		Written:  map[string]uint64{folderWriteTestPath: opened}, Opened: opened, Closed: closed}
}

// windowOf is one publication command of folderWriteTestFolder, what it
// left captured once it has ended.
func windowOf(checkedAt, ended uint64) execution.PublicationWindow {
	window := execution.PublicationWindow{Package: "ui", Folder: folderWriteTestFolder, Checked: "checked",
		CheckedAt: checkedAt, Started: checkedAt + 1, Ended: ended}
	if ended != folderWriteNoClock {
		window.Left = "left"
	}
	return window
}

// outerWindowOf is window as the command of a package at the repository
// root, whose folder holds folderWriteTestFolder, another package's.
func outerWindowOf(window execution.PublicationWindow) execution.PublicationWindow {
	window.Package, window.Folder, window.Nested = "root", ".", []string{folderWriteTestFolder}
	return window
}

// TestRegisteredWritesAreTheWritersOwnAndNothingElse: what a registered
// writer, a restoration or a frame's native step, wrote after the reader read
// a path is its own once the path holds the registered content, and any other
// content is a change by something else, one that landed while the writer
// ran included; a foreign write the writer then overwrote leaves nothing.
// While the registration is open, a check takes either the content expected
// before it or the registered one; a mode registered is compared too.
func TestRegisteredWritesAreTheWritersOwnAndNothingElse(t *testing.T) {
	// Both open when the reader read: one wrote the path before the read
	// (the frame's write, then a foreign one the build read, checker C's
	// case), one after it.
	writtenBeforeTheRead := registrationOf(registeredContent, 8, 13)
	writtenBeforeTheRead.Written[folderWriteTestPath] = 9
	writtenAfterTheRead := registrationOf(registeredContent, 8, 13)
	writtenAfterTheRead.Written[folderWriteTestPath] = 12
	for _, tc := range []struct {
		name          string
		registrations []execution.FolderRegistration
		read          execution.FolderContent
		current       execution.FolderContent
		isForeign     bool
	}{
		{name: "written after the read, as registered",
			registrations: []execution.FolderRegistration{registrationOf(registeredContent, 11, 13)},
			current:       registeredContent},
		{name: "written after the read, then by something else (while it ran or after)",
			registrations: []execution.FolderRegistration{registrationOf(registeredContent, 11, 13)},
			current:       foreignContent, isForeign: true},
		{name: "written after the read, then put back by something else",
			registrations: []execution.FolderRegistration{registrationOf(registeredContent, 11, 13)},
			current:       readContent, isForeign: true},
		{name: "a check while it is open takes the registered content",
			registrations: []execution.FolderRegistration{registrationOf(registeredContent, 11, 0)},
			current:       registeredContent},
		{name: "a check while it is open takes what it expected before",
			registrations: []execution.FolderRegistration{registrationOf(registeredContent, 11, 0)},
			current:       readContent},
		{name: "a check while it is open takes no other content",
			registrations: []execution.FolderRegistration{registrationOf(registeredContent, 11, 0)},
			current:       foreignContent, isForeign: true},
		{name: "open when the reader read, written after it, as registered",
			registrations: []execution.FolderRegistration{writtenAfterTheRead}, current: registeredContent},
		{name: "open when the reader read, written after it, put back",
			registrations: []execution.FolderRegistration{writtenAfterTheRead}, current: readContent, isForeign: true},
		{name: "a frame's step, then the restoration that took it back",
			registrations: []execution.FolderRegistration{registrationOf(registeredContent, 11, 13),
				registrationOf(readContent, 14, 16)},
			current: readContent},
		{name: "a frame's step, then a restoration, then the frame's content again",
			registrations: []execution.FolderRegistration{registrationOf(registeredContent, 11, 13),
				registrationOf(readContent, 14, 16)},
			current: registeredContent, isForeign: true},
		{name: "registered with its mode, then given another by something else",
			registrations: []execution.FolderRegistration{registrationOf(registeredContent, 11, 13)},
			current:       execution.FolderContent{Mode: "100755", Object: "registered"}, isForeign: true},
		{name: "bytes registered with no mode hold under the repository's mode",
			registrations: []execution.FolderRegistration{registrationOf(
				execution.FolderContent{Object: "registered"}, 11, 13)},
			current: execution.FolderContent{Mode: "100755", Object: "registered"}},
		{name: "written before the read, read as something else, put back after the end by something else",
			registrations: []execution.FolderRegistration{writtenBeforeTheRead}, read: foreignContent,
			current: registeredContent, isForeign: true},
		{name: "written before the read, read as written, unchanged after the end",
			registrations: []execution.FolderRegistration{writtenBeforeTheRead}, read: registeredContent,
			current: registeredContent},
		{name: "written before the read, read as something else, unchanged after the end",
			registrations: []execution.FolderRegistration{writtenBeforeTheRead}, read: foreignContent,
			current: foreignContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			read := readContent
			if tc.read != (execution.FolderContent{}) {
				read = tc.read
			}
			facts := folderPathFacts{read: read, current: tc.current}

			isForeign := isForeignFolderChange(folderWriteTestPath, folderWriteTestReadAt, facts,
				folderWriters{registrations: tc.registrations}, unreadLive(t))

			assert.Equal(t, tc.isForeign, isForeign)
		})
	}
}

// TestPublicationCommandWindowsTakeOnlyTheirOwnWrites: while a publication
// command runs, a capture keeps its folder as the command's revalidation read
// it, and a path of that folder that would be reported is the command's where
// the working tree now holds something else there, or cannot be read as a
// file, and every path is where the reader read the folder after that
// revalidation; a path the command has not changed is compared as before, so
// a write that landed before the revalidation is reported. Once the command
// has ended, the paths it took are expected to hold what it left. A path of
// a package folder nested in the command's is that package's, and the
// command takes it neither running nor ended.
func TestPublicationCommandWindowsTakeOnlyTheirOwnWrites(t *testing.T) {
	errVanished := errors.New("vanished while read")
	for _, tc := range []struct {
		name      string
		window    execution.PublicationWindow
		checked   execution.FolderContent
		left      execution.FolderContent
		current   execution.FolderContent
		live      execution.FolderContent
		liveErr   error
		isLive    bool
		isForeign bool
	}{
		{name: "running, written before its revalidation, changed by it since", window: windowOf(11, 0),
			checked: foreignContent, current: foreignContent, isLive: true, live: commandContent},
		{name: "running, written before its revalidation, not changed by it", window: windowOf(11, 0),
			checked: foreignContent, current: foreignContent, isLive: true, live: foreignContent, isForeign: true},
		{name: "running, a path it is rewriting", window: windowOf(11, 0),
			checked: foreignContent, current: foreignContent, isLive: true, liveErr: errVanished},
		{name: "running, a reader that read after its revalidation", window: windowOf(8, 0),
			checked: foreignContent, current: foreignContent},
		{name: "running, a path that holds what was read", window: windowOf(11, 0),
			checked: readContent, current: readContent},
		{name: "ended, as it left the path", window: windowOf(11, 14), checked: readContent, left: leftContent,
			current: leftContent},
		{name: "ended, then written by something else", window: windowOf(11, 14), checked: readContent,
			left: leftContent, current: foreignContent, isForeign: true},
		{name: "ended, a path it did not change, written after", window: windowOf(11, 14),
			checked: readContent, left: readContent, current: foreignContent, isForeign: true},
		{name: "ended, the reader read after its revalidation", window: windowOf(8, 14),
			checked: readContent, left: commandContent, current: commandContent},
		{name: "ended, the reader read after its revalidation, then written", window: windowOf(8, 14),
			checked: readContent, left: commandContent, current: readContent, isForeign: true},
		{name: "ended, a path of a package nested in its folder", window: outerWindowOf(windowOf(8, 14)),
			checked: readContent, left: commandContent, current: commandContent, isForeign: true},
		{name: "running, a path of a package nested in its folder", window: outerWindowOf(windowOf(11, 0)),
			checked: foreignContent, current: foreignContent, isForeign: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			facts := folderPathFacts{read: readContent, current: tc.current,
				checked: map[int]execution.FolderContent{0: tc.checked},
				left:    map[int]execution.FolderContent{0: tc.left}}
			readLive := unreadLive(t)
			if tc.isLive {
				readLive = func() (execution.FolderContent, error) { return tc.live, tc.liveErr }
			}

			isForeign := isForeignFolderChange(folderWriteTestPath, folderWriteTestReadAt, facts,
				folderWriters{windows: []execution.PublicationWindow{tc.window}}, readLive)

			assert.Equal(t, tc.isForeign, isForeign)
		})
	}
}

// unreadLive is a reading of the working tree a case must not need.
func unreadLive(t *testing.T) func() (execution.FolderContent, error) {
	return func() (execution.FolderContent, error) {
		t.Errorf("the working tree was read for a path the window does not decide")
		return execution.FolderContent{}, nil
	}
}

// TestFolderWritersAreThoseTheReaderDidNotRead: a check takes the writers
// of the folders it compares that had not ended when its reader read them,
// a registration or a window still open included, and no other; a command
// whose end was not captured is no writer at all, so its folder is compared
// as anybody's.
func TestFolderWritersAreThoseTheReaderDidNotRead(t *testing.T) {
	elsewhere := registrationOf(registeredContent, 11, 13)
	elsewhere.Folder = "packages/docs"
	uncaptured := windowOf(11, 15)
	uncaptured.Left = ""
	history := execution.FolderWriteHistory{
		Registrations: []execution.FolderRegistration{registrationOf(registeredContent, 1, 3),
			registrationOf(registeredContent, 8, 0), registrationOf(registeredContent, 11, 13), elsewhere},
		Windows: []execution.PublicationWindow{windowOf(1, 4), windowOf(8, 0), windowOf(11, 14), uncaptured},
	}

	writers := resolveFolderWriters(history, trustedFolderWriteCheck{ReadAt: folderWriteTestReadAt,
		Folders: []string{"packages/core", folderWriteTestFolder}})

	assert.Equal(t, []execution.FolderRegistration{history.Registrations[1], history.Registrations[2]},
		writers.registrations)
	assert.Equal(t, []execution.PublicationWindow{history.Windows[1], history.Windows[2]}, writers.windows)
}

// TestALiveReaderComparesAFolderStrictlyAfterAnUncapturedEnd: a build that
// ran in the checkout itself read no capture, so its check reads at no clock
// reading, against the planned head. Where the command whose folder it read
// ended without its end captured, the window takes nothing and the folder is
// compared strictly, as for a read of the command's revalidation capture
// (§28.3); where the end was captured, what the command left is its own.
func TestALiveReaderComparesAFolderStrictlyAfterAnUncapturedEnd(t *testing.T) {
	uncaptured := windowOf(5, 9)
	uncaptured.Left = ""
	check := trustedFolderWriteCheck{ReadAt: folderWriteNoClock, Folders: []string{folderWriteTestFolder}}
	facts := folderPathFacts{read: readContent, current: leftContent,
		checked: map[int]execution.FolderContent{0: readContent}, left: map[int]execution.FolderContent{0: leftContent}}

	strict := resolveFolderWriters(execution.FolderWriteHistory{Windows: []execution.PublicationWindow{uncaptured}}, check)
	captured := resolveFolderWriters(execution.FolderWriteHistory{
		Windows: []execution.PublicationWindow{windowOf(5, 9)}}, check)

	assert.True(t, isForeignFolderChange(folderWriteTestPath, folderWriteNoClock, facts, strict, unreadLive(t)),
		"what the command left is reported once its end was not captured")
	assert.False(t, isForeignFolderChange(folderWriteTestPath, folderWriteNoClock, facts, captured, unreadLive(t)))
}

// TestFolderRestoredMarksTheRestorationsPathsWritten: told that a package's
// folder has been restored, the check marks every path the restoration
// registered written there and then, before the restoration ends.
func TestFolderRestoredMarksTheRestorationsPathsWritten(t *testing.T) {
	coordinator := &execution.Coordinator{}
	rel := &plan.Release{Pkg: &model.Package{Name: "ui"}}
	inputs := (&App{}).newRelevantInputs(&plan.Plan{}, nil, coordinator)
	id := coordinator.OpenFolderRegistration(execution.FolderRegistrationRequest{Package: "ui",
		Folder: folderWriteTestFolder, Writer: execution.FolderWriterRestoration})
	assert.NoError(t, coordinator.RegisterFolderContents(id,
		map[string]execution.FolderContent{folderWriteTestPath: registeredContent}))
	inputs.restorations["ui"] = id

	inputs.FolderRestored(t.Context(), rel)

	registration := coordinator.FolderWriteHistory("").Registrations[0]
	assert.Contains(t, registration.Written, folderWriteTestPath, "marked written before the end")
	assert.Zero(t, registration.Closed, "the restoration has not ended")
}
