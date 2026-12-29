//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	installErrorsPackage  = "core"
	installErrorsRoot     = "dist"
	installErrorsPath     = "dist/app.bin"
	installErrorsOID      = "0123456789abcdef0123456789abcdef01234567"
	installErrorsReadOnly = 0o500
	installErrorsOpenMode = 0o700
	installErrorsDenied   = "permission denied"
)

func installErrorsEntry(path, sha string) ManifestEntry {
	return ManifestEntry{Path: path, Type: EntryFile, Mode: EntryModeFile, Size: 1, SHA256: sha}
}

// installErrorsRequest is one output set of the package with the given
// identity, inputs and entries, staged in a shared folder.
func installErrorsRequest(dir, digest string, inputs []string, entries ...ManifestEntry) InstallRequest {
	manifest := &OutputManifest{Package: installErrorsPackage, Roots: []string{installErrorsRoot},
		Entries: entries, Digest: digest}
	for _, input := range inputs {
		manifest.Inputs = append(manifest.Inputs, ManifestInput{Package: installErrorsPackage, Digest: input})
	}
	objects := make([]string, len(entries))
	for i := range objects {
		objects[i] = installErrorsOID
	}
	return InstallRequest{Manifest: manifest, Objects: objects, Dir: dir, Staging: filepath.Join(dir, stagingDirName)}
}

func TestInstallErrorsOutputSetsRefuseInconsistentSets(t *testing.T) {
	file := installErrorsEntry(installErrorsPath, "a")
	changed := installErrorsEntry(installErrorsPath, "b")
	tests := []struct {
		name     string
		requests func(dir string) []InstallRequest
		want     string
		reason   OutputReason
	}{
		{name: "first set without a manifest", want: "missing stage output manifest",
			requests: func(string) []InstallRequest { return []InstallRequest{{}} }},
		{name: "sets of another package", want: "incompatible output sets for one package",
			requests: func(dir string) []InstallRequest {
				other := installErrorsRequest(dir, "b", nil, file)
				other.Manifest.Package = "other"
				return []InstallRequest{installErrorsRequest(dir, "a", nil, file), other}
			}},
		{name: "two sets with one identity", want: "duplicate stage output identity", reason: ReasonOutputIdentity,
			requests: func(dir string) []InstallRequest {
				return []InstallRequest{installErrorsRequest(dir, "a", nil, file), installErrorsRequest(dir, "a", nil, file)}
			}},
		{name: "sets made from each other", want: "cyclic stage output provenance", reason: ReasonOutputIdentity,
			requests: func(dir string) []InstallRequest {
				return []InstallRequest{installErrorsRequest(dir, "a", []string{"b"}, file),
					installErrorsRequest(dir, "b", []string{"a"}, changed)}
			}},
		{name: "a successor deletes what a sibling keeps", want: "deletes an output another branch retains",
			reason: ReasonPathConflict,
			requests: func(dir string) []InstallRequest {
				return []InstallRequest{installErrorsRequest(dir, "ancestor", nil, file),
					installErrorsRequest(dir, "successor", []string{"ancestor"}),
					installErrorsRequest(dir, "sibling", nil, file)}
			}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()

			err := InstallOutputSets(t.Context(), test.requests(dir))

			require.ErrorContains(t, err, test.want)
			require.Equal(t, test.reason, OutputFaultReason(err))
			_, statErr := os.Lstat(filepath.Join(dir, stagingDirName))
			require.ErrorIs(t, statErr, os.ErrNotExist, "a refused merge stages nothing")
		})
	}
	require.NoError(t, InstallOutputSets(t.Context(), nil), "no sets is nothing to install")
}

func TestInstallErrorsStagingRefusesBeforeAnyByteIsRead(t *testing.T) {
	tests := []struct {
		name   string
		entry  ManifestEntry
		oid    string
		setup  func(t *testing.T, staging string)
		want   string
		reason OutputReason
	}{
		{name: "entry without its object", entry: installErrorsEntry(installErrorsPath, "a"),
			want: string(ReasonBytesMissing), reason: ReasonBytesMissing},
		{name: "a file where a folder belongs", entry: installErrorsEntry(installErrorsPath, "a"), oid: installErrorsOID,
			want: string(ReasonStagedComponent), reason: ReasonStagedComponent,
			setup: func(t *testing.T, staging string) {
				require.NoError(t, os.WriteFile(filepath.Join(staging, installErrorsRoot), nil, installErrorsOpenMode))
			}},
		{name: "staging folder is a file", entry: installErrorsEntry("dist/deep/app.bin", "a"), oid: installErrorsOID,
			want: "inspecting a staged folder",
			setup: func(t *testing.T, staging string) {
				require.NoError(t, os.Remove(staging))
				require.NoError(t, os.WriteFile(staging, nil, installErrorsOpenMode))
			}},
		{name: "folder of the output cannot be made", entry: installErrorsEntry(installErrorsPath, "a"), oid: installErrorsOID,
			want: "preparing the folder of a staged build artifact",
			setup: func(t *testing.T, staging string) {
				require.NoError(t, os.Chmod(staging, installErrorsReadOnly))
				t.Cleanup(func() { _ = os.Chmod(staging, installErrorsOpenMode) })
			}},
		{name: "output already staged", entry: installErrorsEntry("app.bin", "a"), oid: installErrorsOID,
			want: "writing a staged build artifact",
			setup: func(t *testing.T, staging string) {
				require.NoError(t, os.WriteFile(filepath.Join(staging, "app.bin"), nil, installErrorsOpenMode))
			}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			staging := filepath.Join(t.TempDir(), stagingDirName)
			require.NoError(t, os.Mkdir(staging, installErrorsOpenMode))
			if test.setup != nil {
				test.setup(t, staging)
			}

			err := stageOneFile(InstallRequest{Staging: staging}, nil, test.entry, test.oid)

			require.ErrorContains(t, err, test.want)
			require.Equal(t, test.reason, OutputFaultReason(err))
		})
	}
}

func TestInstallErrorsSymlinkStagingNamesTheFailedStep(t *testing.T) {
	link := ManifestEntry{Path: "dist/link", Type: EntrySymlink, Mode: EntryModeFile, Target: "app.bin"}
	tests := []struct {
		name   string
		setup  func(t *testing.T, staging string)
		want   string
		reason OutputReason
	}{
		{name: "a file where a folder belongs", want: string(ReasonStagedComponent), reason: ReasonStagedComponent,
			setup: func(t *testing.T, staging string) {
				require.NoError(t, os.WriteFile(filepath.Join(staging, installErrorsRoot), nil, installErrorsOpenMode))
			}},
		{name: "folder of the link cannot be made", want: "preparing the folder of a staged build artifact",
			setup: func(t *testing.T, staging string) {
				require.NoError(t, os.Chmod(staging, installErrorsReadOnly))
				t.Cleanup(func() { _ = os.Chmod(staging, installErrorsOpenMode) })
			}},
		{name: "link already staged", want: "writing a staged build artifact link",
			setup: func(t *testing.T, staging string) {
				require.NoError(t, os.MkdirAll(filepath.Join(staging, installErrorsRoot, "link"), installErrorsOpenMode))
			}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			staging := filepath.Join(t.TempDir(), stagingDirName)
			require.NoError(t, os.Mkdir(staging, installErrorsOpenMode))
			test.setup(t, staging)

			err := stageSymlinks(InstallRequest{Staging: staging,
				Manifest: &OutputManifest{Entries: []ManifestEntry{installErrorsEntry(installErrorsPath, "a"), link}}})

			require.ErrorContains(t, err, test.want)
			require.Equal(t, test.reason, OutputFaultReason(err))
		})
	}
}
