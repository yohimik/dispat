// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	captureRecoveryFile        = "packages/core/main.txt"
	captureRecoveryOutputPath  = "packages/core/generated"
	captureRecoveryOutputFile  = captureRecoveryOutputPath + "/out.txt"
	captureRecoveryWorkingText = "source changed during capture"
	captureRecoveryBaseline    = "previous admitted output"
	captureRecoveryNewOutput   = "unadmitted generated output"
	captureRecoverySnapshot    = "baseline-snapshot"
)

func TestTransportSourceCaptureRequiresTheBaselineBeforeExcludingOutputs(t *testing.T) {
	f := newTransportFixture(t)
	ctx := t.Context()
	writeCaptureRecoveryFile(t, f.root, captureRecoveryOutputFile, captureRecoveryBaseline)
	runGit(t, f.root, "add", "--", captureRecoveryOutputFile)
	runGit(t, f.root, "commit", "-m", captureRecoverySnapshot)
	baseline := strings.TrimSpace(runGit(t, f.root, "rev-parse", "HEAD^{tree}"))
	indexTree := strings.TrimSpace(runGit(t, f.root, "write-tree"))

	writeCaptureRecoveryFile(t, f.root, captureRecoveryFile, captureRecoveryWorkingText)
	writeCaptureRecoveryFile(t, f.root, captureRecoveryOutputFile, captureRecoveryNewOutput)
	scratchIndex := filepath.Join(t.TempDir(), "capture-index")
	plumbing := NewPlumbing(f.git)
	missing := strings.Repeat(carrierRecoveryMissingByte, len(f.first))
	captured := plumbing.WriteTreeExceptPaths(ctx, f.root, scratchIndex, missing, []string{captureRecoveryOutputPath})
	require.Empty(t, captured)
	require.ErrorContains(t, plumbing.Err(), "restoring original entries beneath declared outputs")
	require.Equal(t, indexTree, strings.TrimSpace(runGit(t, f.root, "write-tree")))

	plumbing = NewPlumbing(f.git)
	captured = plumbing.WriteTreeExceptPaths(ctx, f.root, scratchIndex, baseline, []string{captureRecoveryOutputPath})
	require.NoError(t, plumbing.Err())
	require.Equal(t, captureRecoveryWorkingText, runGit(t, f.root, "cat-file", "blob", captured+":"+captureRecoveryFile))
	require.Equal(t, captureRecoveryBaseline, runGit(t, f.root, "cat-file", "blob", captured+":"+captureRecoveryOutputFile))
	require.Equal(t, indexTree, strings.TrimSpace(runGit(t, f.root, "write-tree")))
}

func TestTransportSourceCaptureRefusesAnUnavailableKeptSnapshot(t *testing.T) {
	f := newTransportFixture(t)
	ctx := t.Context()
	writeCaptureRecoveryFile(t, f.root, captureRecoveryFile, captureRecoveryWorkingText)
	writeCaptureRecoveryFile(t, f.root, captureRecoveryOutputFile, captureRecoveryNewOutput)
	indexTree := strings.TrimSpace(runGit(t, f.root, "write-tree"))
	scratchIndex := filepath.Join(t.TempDir(), "capture-index")
	missing := strings.Repeat(carrierRecoveryMissingByte, len(f.first))
	keep := []TreeKeep{{Tree: missing, Paths: []string{captureRecoveryFile}}}
	plumbing := NewPlumbing(f.git)
	require.Empty(t, plumbing.WriteTreeKeepingPaths(ctx, f.root, scratchIndex, keep))
	require.ErrorContains(t, plumbing.Err(), "restoring kept paths")
	require.ErrorContains(t, plumbing.Err(), missing)
	require.Equal(t, indexTree, strings.TrimSpace(runGit(t, f.root, "write-tree")))

	keep[0].Tree = f.second
	plumbing = NewPlumbing(f.git)
	tree := plumbing.WriteTreeKeepingPaths(ctx, f.root, scratchIndex, keep)
	require.NoError(t, plumbing.Err())
	require.Equal(t, "original", runGit(t, f.root, "cat-file", "blob", tree+":"+captureRecoveryFile))
	require.Equal(t, captureRecoveryNewOutput, runGit(t, f.root, "cat-file", "blob", tree+":"+captureRecoveryOutputFile))
	require.Equal(t, indexTree, strings.TrimSpace(runGit(t, f.root, "write-tree")))
}

func writeCaptureRecoveryFile(t *testing.T, root, path, text string) {
	t.Helper()
	filename := filepath.Join(root, path)
	require.NoError(t, os.MkdirAll(filepath.Dir(filename), 0o755))
	require.NoError(t, os.WriteFile(filename, []byte(text), 0o644))
}

func TestTransportSourceCaptureRefusesAnExceptedFolderBehindASymlink(t *testing.T) {
	f := newTransportFixture(t)
	external := t.TempDir()
	ctx := t.Context()
	const (
		outer = "packages/core/dependency"
		inner = outer + "/nested"
	)
	writeCaptureRecoveryFile(t, external, "nested/file.txt", captureRecoveryNewOutput)
	require.NoError(t, os.Symlink(external, filepath.Join(f.root, outer)))
	indexTree := strings.TrimSpace(runGit(t, f.root, "write-tree"))
	scratchIndex := filepath.Join(t.TempDir(), "capture-index")
	plumbing := NewPlumbing(f.git)
	keep := []TreeKeep{{Tree: f.second, Paths: []string{"."}, Except: []string{inner}}}
	require.Empty(t, plumbing.WriteTreeKeepingPaths(ctx, f.root, scratchIndex, keep))
	require.ErrorContains(t, plumbing.Err(), "staging the excepted folder "+inner)
	require.Equal(t, indexTree, strings.TrimSpace(runGit(t, f.root, "write-tree")))

	require.NoError(t, os.Remove(filepath.Join(f.root, outer)))
	writeCaptureRecoveryFile(t, f.root, inner+"/file.txt", captureRecoveryWorkingText)
	plumbing = NewPlumbing(f.git)
	tree := plumbing.WriteTreeKeepingPaths(ctx, f.root, scratchIndex, keep)
	require.NoError(t, plumbing.Err())
	require.Equal(t, captureRecoveryWorkingText, runGit(t, f.root, "cat-file", "blob", tree+":"+inner+"/file.txt"))
	externalContent, err := os.ReadFile(filepath.Join(external, "nested", "file.txt"))
	require.NoError(t, err)
	require.Equal(t, captureRecoveryNewOutput, string(externalContent))
	require.Equal(t, indexTree, strings.TrimSpace(runGit(t, f.root, "write-tree")))
}
