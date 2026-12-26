// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build unix

package gitx

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const refusalTestScriptMode = 0o755

// replaceUnpackObjects puts a git first on PATH that runs script in place of
// `git unpack-objects` and is the real git for every other command.
func replaceUnpackObjects(t *testing.T, script string) {
	t.Helper()
	realGit, err := exec.LookPath("git")
	require.NoError(t, err)
	folder := t.TempDir()
	body := "#!/bin/sh\ncase \" $* \" in *\" unpack-objects \"*) " + script + " ;; esac\nexec " + realGit + " \"$@\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(folder, "git"), []byte(body), refusalTestScriptMode))
	t.Setenv("PATH", folder+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// TestAGitThatDidNotWriteForTheStoreIsNoRefusal: a message write left to git
// in a healthy store, whose git was killed or terminated by a signal, ran out
// of file descriptors or could not read its configuration, fails without
// being the store's refusal: none of them says that the store refused the
// object. A git that says so is one.
func TestAGitThatDidNotWriteForTheStoreIsNoRefusal(t *testing.T) {
	for name, row := range map[string]struct {
		script    string
		isRefusal bool
	}{
		"killed, as the OOM killer does":    {script: "kill -KILL $$"},
		"terminated":                        {script: "kill -TERM $$"},
		"out of file descriptors":           {script: "echo 'fatal: unable to create temporary file: Too many open files' >&2; exit 128"},
		"unable to read its configuration":  {script: "echo \"fatal: unable to access '.git/config': Input/output error\" >&2; exit 128"},
		"refused by the store's disk":       {script: "echo 'error: unable to create temporary file: No space left on device' >&2; echo 'fatal: failed to write object' >&2; exit 128", isRefusal: true},
		"refused by the store's disk, kill": {script: "echo 'fatal: failed to write object' >&2; kill -KILL $$"},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newLooseObjectFixture(t, "sha1")
			runGit(t, fixture.root, "config", "core.fsync", "loose-object")
			replaceUnpackObjects(t, row.script)

			_, err := fixture.git.WriteTransportMessage(t.Context(), fixture.message())

			require.Error(t, err)
			assert.Equal(t, row.isRefusal, IsObjectStoreRefusal(err), "%v", err)
		})
	}
}

// TestClassifyMessageWriteRefusesNoSignalledGit: a git that a signal ended
// is never the store's refusal, whatever it wrote before.
func TestClassifyMessageWriteRefusesNoSignalledGit(t *testing.T) {
	store := &LocalGitx{Dir: t.TempDir()}
	for _, signal := range []string{"KILL", "TERM"} {
		t.Run(signal, func(t *testing.T) {
			var gitExit *exec.ExitError
			require.ErrorAs(t, exec.Command("sh", "-c", "kill -"+signal+" $$").Run(), &gitExit)
			require.False(t, gitExit.Exited())

			got := store.classifyMessageWrite(t.Context(), formatUnpackFailure(gitExit, "fatal: failed to write object"),
				refusalTestMessageObject)

			assert.False(t, IsObjectStoreRefusal(got), "%v", got)
		})
	}
}
