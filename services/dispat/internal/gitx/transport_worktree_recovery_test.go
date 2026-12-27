// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	transportWorktreeSource       = "packages/core/main.txt"
	transportWorktreeOutput       = "generated.txt"
	transportWorktreeChanged      = "updated source"
	transportWorktreeRetained     = "retained output"
	transportWorktreeNewOutput    = "unadmitted output"
	transportWorktreeUnknownPath  = "absent.txt"
	transportWorktreeCaptureIndex = "capture-index"
	transportWorktreeObjectLimit  = 1 << 20
	transportWorktreeMissingDigit = "e"
)

func TestTransportCaptureRefusesALockedScratchIndexAndResumesWithTheBaseline(t *testing.T) {
	f := newTransportFixture(t)
	ctx := t.Context()
	write := func(t *testing.T, name, contents string) {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(f.root, name), []byte(contents), 0o600))
	}
	write(t, transportWorktreeOutput, transportWorktreeRetained)
	runGit(t, f.root, "add", "--", transportWorktreeOutput)
	runGit(t, f.root, "commit", "-qm", "chore: retain previous output")
	head := strings.TrimSpace(runGit(t, f.root, "rev-parse", "HEAD"))
	baseline := strings.TrimSpace(runGit(t, f.root, "write-tree"))

	for _, tc := range []struct {
		name, diagnostic string
		capture          func(*Plumbing, string) string
	}{
		{name: "excluded outputs", diagnostic: "staging source paths outside declared outputs",
			capture: func(p *Plumbing, scratchIndex string) string {
				return p.WriteTreeExceptPaths(ctx, f.root, scratchIndex, baseline, []string{transportWorktreeOutput})
			}},
		{name: "kept outputs", diagnostic: "staging source paths outside kept paths",
			capture: func(p *Plumbing, scratchIndex string) string {
				return p.WriteTreeKeepingPaths(ctx, f.root, scratchIndex,
					[]TreeKeep{{Tree: baseline, Paths: []string{transportWorktreeOutput}}})
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			index := filepath.Join(t.TempDir(), transportWorktreeCaptureIndex)
			initial := NewPlumbing(f.git)
			require.Equal(t, baseline, tc.capture(initial, index))
			require.NoError(t, initial.Err())
			before, err := os.ReadFile(index)
			require.NoError(t, err)
			write(t, transportWorktreeSource, transportWorktreeChanged)
			write(t, transportWorktreeOutput, transportWorktreeNewOutput)
			t.Cleanup(func() {
				write(t, transportWorktreeSource, "original")
				write(t, transportWorktreeOutput, transportWorktreeRetained)
			})

			lock := index + ".lock"
			lockContents := []byte("another capture owns this index")
			require.NoError(t, os.WriteFile(lock, lockContents, 0o600))
			refused := NewPlumbing(f.git)
			require.Empty(t, tc.capture(refused, index))
			require.ErrorContains(t, refused.Err(), tc.diagnostic)
			require.ErrorContains(t, refused.Err(), lock)
			after, err := os.ReadFile(index)
			require.NoError(t, err)
			require.Equal(t, before, after)
			heldLock, err := os.ReadFile(lock)
			require.NoError(t, err)
			require.Equal(t, lockContents, heldLock)

			require.NoError(t, os.Remove(lock))
			require.Empty(t, tc.capture(refused, index), "failed plumbing keeps its original error")
			retry := NewPlumbing(f.git)
			tree := tc.capture(retry, index)
			require.NoError(t, retry.Err())
			require.Equal(t, transportWorktreeChanged, runGit(t, f.root, "cat-file", "blob", tree+":"+transportWorktreeSource))
			require.Equal(t, transportWorktreeRetained, runGit(t, f.root, "cat-file", "blob", tree+":"+transportWorktreeOutput))
			require.Equal(t, baseline, strings.TrimSpace(runGit(t, f.root, "write-tree")))
			require.Equal(t, head, strings.TrimSpace(runGit(t, f.root, "rev-parse", "HEAD")))
			worktree, err := os.ReadFile(filepath.Join(f.root, transportWorktreeOutput))
			require.NoError(t, err)
			require.Equal(t, transportWorktreeNewOutput, string(worktree))
		})
	}
}

func TestTransportForcedCaptureRequiresEveryDeclaredFile(t *testing.T) {
	f := newTransportFixture(t)
	ctx := t.Context()
	index := filepath.Join(t.TempDir(), transportWorktreeCaptureIndex)
	paths := []string{transportWorktreeSource, transportWorktreeUnknownPath}
	refused := NewPlumbing(f.git)
	require.Empty(t, refused.WriteTreeFromPaths(ctx, f.root, index, paths, true))
	require.ErrorIs(t, refused.Err(), os.ErrNotExist)
	require.ErrorContains(t, refused.Err(), transportWorktreeUnknownPath)
	require.NoFileExists(t, index, "a missing declared input cannot partially populate the scratch index")

	require.NoError(t, os.WriteFile(filepath.Join(f.root, transportWorktreeUnknownPath), []byte(transportWorktreeChanged), 0o600))
	require.Empty(t, refused.WriteTreeFromPaths(ctx, f.root, index, paths, true))
	retry := NewPlumbing(f.git)
	tree := retry.WriteTreeFromPaths(ctx, f.root, index, paths, true)
	require.NoError(t, retry.Err())
	require.Equal(t, "original", runGit(t, f.root, "cat-file", "blob", tree+":"+transportWorktreeSource))
	require.Equal(t, transportWorktreeChanged, runGit(t, f.root, "cat-file", "blob", tree+":"+transportWorktreeUnknownPath))
}

type transportWorktreeUnavailableSink struct {
	err error
}

func (s transportWorktreeUnavailableSink) Write([]byte) (int, error) { return 0, s.err }

func TestTransportBlobReadKeepsTheFailureAndCanReopenTheExactObject(t *testing.T) {
	f := newTransportFixture(t)
	ctx := t.Context()
	blob := strings.TrimSpace(runGit(t, f.root, "rev-parse", f.first+":"+transportWorktreeSource))
	missing := strings.Repeat(transportWorktreeMissingDigit, len(blob))
	for _, tc := range []struct {
		name, oid, message string
		sink               io.Writer
	}{
		{name: "object missing during size read", oid: missing, message: "sizing the transport blob", sink: io.Discard},
		{name: "object available but sink failed", oid: blob, message: "reading the transport blob",
			sink: transportWorktreeUnavailableSink{err: errors.New("blob destination is unavailable")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := NewPlumbing(f.git)
			p.ReadBlob(ctx, tc.oid, tc.sink, transportWorktreeObjectLimit)
			require.ErrorContains(t, p.Err(), tc.message)
			require.ErrorContains(t, p.Err(), tc.oid)
			var ignored bytes.Buffer
			p.ReadBlob(ctx, blob, &ignored, transportWorktreeObjectLimit)
			require.Empty(t, ignored.Bytes())
			require.Empty(t, p.MakeTree(ctx, nil))
			require.Empty(t, p.CommitTreeCarried(ctx, blob, nil, "assignment"))
		})
	}
	retry := NewPlumbing(f.git)
	var read bytes.Buffer
	retry.ReadBlob(ctx, blob, &read, transportWorktreeObjectLimit)
	require.NoError(t, retry.Err())
	require.Equal(t, "original", read.String())
}
