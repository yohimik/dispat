//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	snapshotErrorsRoot        = "dist"
	snapshotErrorsContent     = "built bytes"
	snapshotErrorsLinkTarget  = "artifact.bin"
	snapshotErrorsClosedMode  = 0o000
	snapshotErrorsOpenDirMode = 0o755
	snapshotErrorsFileMode    = 0o644
	snapshotErrorsDenied      = "permission denied"
)

// snapshotErrorsClose takes every permission from a path for this test and
// gives them back afterwards so the temporary folder can be removed.
func snapshotErrorsClose(t *testing.T, path string, restore os.FileMode) {
	t.Helper()
	require.NoError(t, os.Chmod(path, snapshotErrorsClosedMode))
	t.Cleanup(func() { _ = os.Chmod(path, restore) })
}

func TestSnapshotErrorsScanFingerprintsFilesAndLinksUnderRoots(t *testing.T) {
	repo := t.TempDir()
	nested := filepath.Join(repo, snapshotErrorsRoot, "nested")
	require.NoError(t, os.MkdirAll(nested, snapshotErrorsOpenDirMode))
	require.NoError(t, os.WriteFile(filepath.Join(nested, snapshotErrorsLinkTarget), []byte(snapshotErrorsContent), snapshotErrorsFileMode))
	require.NoError(t, os.Symlink(snapshotErrorsLinkTarget, filepath.Join(nested, "link")))

	files, err := scanOutputRootFiles(repo, []string{snapshotErrorsRoot, "absent"})

	require.NoError(t, err)
	require.Len(t, files, 2)
	file := files[snapshotErrorsRoot+"/nested/"+snapshotErrorsLinkTarget]
	require.True(t, file.mode.IsRegular())
	require.Equal(t, sha256.Sum256([]byte(snapshotErrorsContent)), file.hash)
	link := files[snapshotErrorsRoot+"/nested/link"]
	require.NotZero(t, link.mode&os.ModeSymlink)
	require.Equal(t, sha256.Sum256([]byte(snapshotErrorsLinkTarget)), link.hash, "a link is fingerprinted by its target")
}

func TestSnapshotErrorsScanRefusesWhatItCannotFingerprint(t *testing.T) {
	tests := []struct {
		name  string
		root  string
		setup func(t *testing.T, root string)
		want  string
	}{
		{name: "root behind a closed folder", want: snapshotErrorsDenied, root: snapshotErrorsRoot + "/inner",
			setup: func(t *testing.T, root string) {
				require.NoError(t, os.MkdirAll(filepath.Join(root, "inner"), snapshotErrorsOpenDirMode))
				snapshotErrorsClose(t, root, snapshotErrorsOpenDirMode)
			}},
		{name: "unreadable folder under the root", want: snapshotErrorsDenied,
			setup: func(t *testing.T, root string) {
				inner := filepath.Join(root, "inner")
				require.NoError(t, os.MkdirAll(inner, snapshotErrorsOpenDirMode))
				snapshotErrorsClose(t, inner, snapshotErrorsOpenDirMode)
			}},
		{name: "unreadable file under the root", want: snapshotErrorsDenied,
			setup: func(t *testing.T, root string) {
				require.NoError(t, os.MkdirAll(root, snapshotErrorsOpenDirMode))
				path := filepath.Join(root, "secret")
				require.NoError(t, os.WriteFile(path, []byte(snapshotErrorsContent), snapshotErrorsFileMode))
				snapshotErrorsClose(t, path, snapshotErrorsFileMode)
			}},
		{name: "named pipe under the root", want: "unsupported output-root entry",
			setup: func(t *testing.T, root string) {
				require.NoError(t, os.MkdirAll(root, snapshotErrorsOpenDirMode))
				require.NoError(t, syscall.Mkfifo(filepath.Join(root, "pipe"), snapshotErrorsFileMode))
			}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repo := t.TempDir()
			test.setup(t, filepath.Join(repo, snapshotErrorsRoot))
			root := snapshotErrorsRoot
			if test.root != "" {
				root = test.root
			}

			files, err := scanOutputRootFiles(repo, []string{root})

			require.ErrorContains(t, err, test.want)
			require.Nil(t, files, "a failed scan returns no partial fingerprints")
		})
	}
}

func TestSnapshotErrorsIndexCopyNamesTheStepThatFailed(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, folder string) (string, string)
		want  string
	}{
		{name: "unreadable index", want: "reading the index",
			setup: func(t *testing.T, folder string) (string, string) {
				real := filepath.Join(folder, "index")
				require.NoError(t, os.WriteFile(real, []byte(snapshotErrorsContent), snapshotErrorsFileMode))
				snapshotErrorsClose(t, real, snapshotErrorsFileMode)
				return real, filepath.Join(folder, "copy")
			}},
		{name: "copy in a missing folder", want: "preparing a temporary index",
			setup: func(t *testing.T, folder string) (string, string) {
				real := filepath.Join(folder, "index")
				require.NoError(t, os.WriteFile(real, []byte(snapshotErrorsContent), snapshotErrorsFileMode))
				return real, filepath.Join(folder, "absent", "copy")
			}},
		{name: "index is a folder", want: "copying the index",
			setup: func(t *testing.T, folder string) (string, string) {
				real := filepath.Join(folder, "index")
				require.NoError(t, os.Mkdir(real, snapshotErrorsOpenDirMode))
				return real, filepath.Join(folder, "copy")
			}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			real, path := test.setup(t, t.TempDir())

			isChanged, err := copyIndexOnce(real, path, nil)

			require.ErrorContains(t, err, test.want)
			require.False(t, isChanged)
		})
	}
}
